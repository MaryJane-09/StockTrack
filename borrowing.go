package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type CreateBorrowRecordRequest struct {
	PersonID string `json:"person_id"`
	StudentID string `json:"student_id,omitempty"` // Compatibility with earlier Stockra clients.
	ItemID   string `json:"item_id"`
	Quantity int    `json:"quantity"`
}

type ReturnBorrowRecordRequest struct {
	Quantity int `json:"quantity"`
}

type BorrowRecord struct {
	ID                  string    `json:"id"`
	PersonID            string    `json:"person_id"`
	PersonName          string    `json:"person_name"`
	ItemID              string    `json:"item_id"`
	ItemName            string    `json:"item_name"`
	Quantity            int       `json:"quantity"`
	ReturnedQuantity    int       `json:"returned_quantity"`
	OutstandingQuantity int       `json:"outstanding_quantity"`
	BorrowedAt          time.Time `json:"borrowed_at"`
	// Legacy JSON aliases are retained while older clients transition to people.
	StudentID   string `json:"student_id,omitempty"`
	StudentName string `json:"student_name,omitempty"`
}

func (app *App) borrowRecordsHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/borrow-records" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if r.Method == http.MethodPost {
		app.createBorrowRecord(w, r)
		return
	}
	app.listBorrowRecords(w, r)
}

func (app *App) createBorrowRecord(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	var input CreateBorrowRecordRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	input.PersonID = strings.TrimSpace(input.PersonID)
	if input.PersonID == "" {
		input.PersonID = strings.TrimSpace(input.StudentID)
	}
	input.ItemID = strings.TrimSpace(input.ItemID)
	if !isValidUUID(input.PersonID) || !isValidUUID(input.ItemID) {
		writeJSONError(w, http.StatusBadRequest, "Valid person_id and item_id UUIDs are required")
		return
	}
	if input.Quantity <= 0 {
		writeJSONError(w, http.StatusBadRequest, "Borrow quantity must be greater than zero")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start borrowing transaction")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var personName string
	err = tx.QueryRow(r.Context(), `
		SELECT name FROM people
		WHERE id = $1::uuid AND institution_id = $2::uuid
	`, input.PersonID, session.User.InstitutionID).Scan(&personName)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Person not found in this organisation")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not find person")
		return
	}

	var itemName, itemType string
	var available int
	err = tx.QueryRow(r.Context(), `
		SELECT name, item_type, available_quantity
		FROM items
		WHERE id = $1::uuid
		  AND institution_id = $2::uuid
		  AND archived = FALSE
		FOR UPDATE
	`, input.ItemID, session.User.InstitutionID).Scan(&itemName, &itemType, &available)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Active item not found in this organisation")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve item stock")
		return
	}
	if itemType != "asset" {
		writeJSONError(w, http.StatusConflict, "Consumable stock must be issued, not borrowed and returned")
		return
	}
	if input.Quantity > available {
		writeJSONError(w, http.StatusConflict, "Insufficient available assets")
		return
	}

	_, err = tx.Exec(r.Context(), `
		UPDATE items
		SET available_quantity = available_quantity - $1
		WHERE id = $2::uuid AND institution_id = $3::uuid
	`, input.Quantity, input.ItemID, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update item availability")
		return
	}

	var record BorrowRecord
	record.PersonID = input.PersonID
	record.PersonName = personName
	record.StudentID = input.PersonID
	record.StudentName = personName
	record.ItemID = input.ItemID
	record.ItemName = itemName
	record.Quantity = input.Quantity
	record.OutstandingQuantity = input.Quantity

	err = tx.QueryRow(r.Context(), `
		INSERT INTO borrow_records (institution_id, person_id, item_id, quantity)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4)
		RETURNING id::text, borrowed_at
	`, session.User.InstitutionID, input.PersonID, input.ItemID, input.Quantity).Scan(
		&record.ID,
		&record.BorrowedAt,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create borrowing record")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete borrowing transaction")
		return
	}
	writeJSON(w, http.StatusCreated, record)
}

func (app *App) listBorrowRecords(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "" {
		status = "all"
	}
	if status != "all" && status != "active" && status != "returned" {
		writeJSONError(w, http.StatusBadRequest, "Status must be all, active, or returned")
		return
	}

	rows, err := app.DB.Query(r.Context(), `
		SELECT br.id::text, br.person_id::text, p.name,
		       br.item_id::text, i.name, br.quantity,
		       br.returned_quantity, br.quantity - br.returned_quantity,
		       br.borrowed_at
		FROM borrow_records br
		JOIN people p
		  ON p.id = br.person_id AND p.institution_id = br.institution_id
		JOIN items i
		  ON i.id = br.item_id AND i.institution_id = br.institution_id
		WHERE br.institution_id = $2::uuid
		  AND ($1 = 'all'
		    OR ($1 = 'active' AND br.returned_quantity < br.quantity)
		    OR ($1 = 'returned' AND br.returned_quantity = br.quantity))
		ORDER BY br.borrowed_at DESC
	`, status, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve borrowing records")
		return
	}
	defer rows.Close()

	records := make([]BorrowRecord, 0)
	for rows.Next() {
		var record BorrowRecord
		if err := rows.Scan(
			&record.ID,
			&record.PersonID,
			&record.PersonName,
			&record.ItemID,
			&record.ItemName,
			&record.Quantity,
			&record.ReturnedQuantity,
			&record.OutstandingQuantity,
			&record.BorrowedAt,
		); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not read borrowing records")
			return
		}
		record.StudentID = record.PersonID
		record.StudentName = record.PersonName
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not read borrowing records")
		return
	}
	writeJSON(w, http.StatusOK, records)
}

func (app *App) returnBorrowRecordHandler(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	recordID := r.PathValue("id")
	if !isValidUUID(recordID) {
		writeJSONError(w, http.StatusBadRequest, "A valid borrowing record UUID is required")
		return
	}
	var input ReturnBorrowRecordRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	if input.Quantity <= 0 {
		writeJSONError(w, http.StatusBadRequest, "Return quantity must be greater than zero")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start return transaction")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var itemID string
	var borrowedQuantity, returnedQuantity int
	err = tx.QueryRow(r.Context(), `
		SELECT item_id::text, quantity, returned_quantity
		FROM borrow_records
		WHERE id = $1::uuid AND institution_id = $2::uuid
		FOR UPDATE
	`, recordID, session.User.InstitutionID).Scan(&itemID, &borrowedQuantity, &returnedQuantity)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Borrowing record not found")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve borrowing record")
		return
	}
	outstanding := borrowedQuantity - returnedQuantity
	if !canReturn(outstanding, input.Quantity) {
		writeJSONError(w, http.StatusConflict, "Return quantity exceeds the outstanding borrowed quantity")
		return
	}

	_, err = tx.Exec(r.Context(), `
		UPDATE items
		SET available_quantity = available_quantity + $1
		WHERE id = $2::uuid AND institution_id = $3::uuid
	`, input.Quantity, itemID, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update item availability")
		return
	}
	newReturnedQuantity := returnedQuantity + input.Quantity
	_, err = tx.Exec(r.Context(), `
		UPDATE borrow_records
		SET returned_quantity = $1
		WHERE id = $2::uuid AND institution_id = $3::uuid
	`, newReturnedQuantity, recordID, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update borrowing record")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete return transaction")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":                   recordID,
		"returned_quantity":    newReturnedQuantity,
		"outstanding_quantity": outstanding - input.Quantity,
	})
}
