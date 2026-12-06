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
	StudentID string `json:"student_id"`
	ItemID    string `json:"item_id"`
	Quantity  int    `json:"quantity"`
}

type ReturnBorrowRecordRequest struct {
	Quantity int `json:"quantity"`
}

type BorrowRecord struct {
	ID                  string    `json:"id"`
	StudentID           string    `json:"student_id"`
	StudentName         string    `json:"student_name"`
	ItemID              string    `json:"item_id"`
	ItemName            string    `json:"item_name"`
	Quantity            int       `json:"quantity"`
	ReturnedQuantity    int       `json:"returned_quantity"`
	OutstandingQuantity int       `json:"outstanding_quantity"`
	BorrowedAt          time.Time `json:"borrowed_at"`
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
	var input CreateBorrowRecordRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}

	input.StudentID = strings.TrimSpace(input.StudentID)
	input.ItemID = strings.TrimSpace(input.ItemID)

	if !isValidUUID(input.StudentID) || !isValidUUID(input.ItemID) {
		writeJSONError(w, http.StatusBadRequest, "Valid student_id and item_id UUIDs are required")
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

	var studentName string
	err = tx.QueryRow(r.Context(), `
		SELECT name FROM students WHERE id = $1::uuid
	`, input.StudentID).Scan(&studentName)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Student not found")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not find student")
		return
	}

	var itemName string
	var available int
	err = tx.QueryRow(r.Context(), `
		SELECT name, available_quantity
		FROM items
		WHERE id = $1::uuid AND archived = FALSE
		FOR UPDATE
	`, input.ItemID).Scan(&itemName, &available)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Active item not found")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve item stock")
		return
	}

	if input.Quantity > available {
		writeJSONError(w, http.StatusConflict, "Insufficient available stock")
		return
	}
	if !canBorrow(available, input.Quantity) {
		writeJSONError(w, http.StatusConflict, "At least 3 units must remain available after borrowing")
		return
	}

	_, err = tx.Exec(r.Context(), `
		UPDATE items
		SET available_quantity = available_quantity - $1
		WHERE id = $2::uuid
	`, input.Quantity, input.ItemID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update item stock")
		return
	}

	var record BorrowRecord
	record.StudentID = input.StudentID
	record.StudentName = studentName
	record.ItemID = input.ItemID
	record.ItemName = itemName
	record.Quantity = input.Quantity
	record.OutstandingQuantity = input.Quantity

	err = tx.QueryRow(r.Context(), `
		INSERT INTO borrow_records (student_id, item_id, quantity)
		VALUES ($1::uuid, $2::uuid, $3)
		RETURNING id::text, borrowed_at
	`, input.StudentID, input.ItemID, input.Quantity).Scan(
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
	status := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	if status == "" {
		status = "all"
	}
	if status != "all" && status != "active" && status != "returned" {
		writeJSONError(w, http.StatusBadRequest, "Status must be all, active, or returned")
		return
	}

	rows, err := app.DB.Query(r.Context(), `
		SELECT br.id::text, br.student_id::text, s.name,
		       br.item_id::text, i.name, br.quantity,
		       br.returned_quantity, br.quantity - br.returned_quantity,
		       br.borrowed_at
		FROM borrow_records br
		JOIN students s ON s.id = br.student_id
		JOIN items i ON i.id = br.item_id
		WHERE ($1 = 'all'
		    OR ($1 = 'active' AND br.returned_quantity < br.quantity)
		    OR ($1 = 'returned' AND br.returned_quantity = br.quantity))
		ORDER BY br.borrowed_at DESC
	`, status)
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
			&record.StudentID,
			&record.StudentName,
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
		records = append(records, record)
	}

	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not read borrowing records")
		return
	}

	writeJSON(w, http.StatusOK, records)
}

func (app *App) returnBorrowRecordHandler(w http.ResponseWriter, r *http.Request) {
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
		WHERE id = $1::uuid
		FOR UPDATE
	`, recordID).Scan(&itemID, &borrowedQuantity, &returnedQuantity)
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
		WHERE id = $2::uuid
	`, input.Quantity, itemID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update item stock")
		return
	}

	newReturnedQuantity := returnedQuantity + input.Quantity
	_, err = tx.Exec(r.Context(), `
		UPDATE borrow_records
		SET returned_quantity = $1
		WHERE id = $2::uuid
	`, newReturnedQuantity, recordID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update borrowing record")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete return transaction")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":                  recordID,
		"returned_quantity":   newReturnedQuantity,
		"outstanding_quantity": outstanding - input.Quantity,
	})
}
