package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type CreateStockIssueRequest struct {
	ItemID   string `json:"item_id"`
	PersonID string `json:"person_id"`
	Quantity int    `json:"quantity"`
	Notes    string `json:"notes"`
}

type StockIssue struct {
	ID         string    `json:"id"`
	ItemID     string    `json:"item_id"`
	ItemName   string    `json:"item_name"`
	PersonID   string    `json:"person_id,omitempty"`
	PersonName string    `json:"person_name,omitempty"`
	Quantity   int       `json:"quantity"`
	Notes      string    `json:"notes"`
	IssuedAt   time.Time `json:"issued_at"`
}

func (app *App) stockIssuesHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/stock-issues" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		app.listStockIssues(w, r)
	case http.MethodPost:
		app.createStockIssue(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (app *App) listStockIssues(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	rows, err := app.DB.Query(r.Context(), `
		SELECT si.id::text, si.item_id::text, i.name,
		       COALESCE(si.person_id::text, ''), COALESCE(p.name, ''),
		       si.quantity, si.notes, si.issued_at
		FROM stock_issues si
		JOIN items i
		  ON i.id = si.item_id AND i.institution_id = si.institution_id
		LEFT JOIN people p
		  ON p.id = si.person_id AND p.institution_id = si.institution_id
		WHERE si.institution_id = $1::uuid
		ORDER BY si.issued_at DESC
		LIMIT 200
	`, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve stock issues")
		return
	}
	defer rows.Close()

	issues := make([]StockIssue, 0)
	for rows.Next() {
		var issue StockIssue
		if err := rows.Scan(
			&issue.ID, &issue.ItemID, &issue.ItemName,
			&issue.PersonID, &issue.PersonName,
			&issue.Quantity, &issue.Notes, &issue.IssuedAt,
		); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not read stock issues")
			return
		}
		issues = append(issues, issue)
	}
	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not read stock issues")
		return
	}
	writeJSON(w, http.StatusOK, issues)
}

func (app *App) createStockIssue(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	var input CreateStockIssueRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	input.ItemID = strings.TrimSpace(input.ItemID)
	input.PersonID = strings.TrimSpace(input.PersonID)
	input.Notes = strings.TrimSpace(input.Notes)
	if !isValidUUID(input.ItemID) {
		writeJSONError(w, http.StatusBadRequest, "A valid item_id UUID is required")
		return
	}
	if input.PersonID != "" && !isValidUUID(input.PersonID) {
		writeJSONError(w, http.StatusBadRequest, "A valid person_id UUID is required")
		return
	}
	if input.Quantity <= 0 {
		writeJSONError(w, http.StatusBadRequest, "Issue quantity must be greater than zero")
		return
	}
	if len(input.Notes) > 500 {
		writeJSONError(w, http.StatusBadRequest, "Notes must be 500 characters or fewer")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start stock issue")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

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
	if err == pgx.ErrNoRows {
		writeJSONError(w, http.StatusNotFound, "Active item not found")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve stock item")
		return
	}
	if itemType != "stock" {
		writeJSONError(w, http.StatusConflict, "Reusable assets must be assigned and returned, not consumed as stock")
		return
	}
	if input.Quantity > available {
		writeJSONError(w, http.StatusConflict, "Issue quantity exceeds available stock")
		return
	}
	if input.PersonID != "" {
		var exists bool
		if err := tx.QueryRow(r.Context(), `
			SELECT EXISTS (
				SELECT 1 FROM people
				WHERE id = $1::uuid AND institution_id = $2::uuid
			)
		`, input.PersonID, session.User.InstitutionID).Scan(&exists); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not verify recipient")
			return
		}
		if !exists {
			writeJSONError(w, http.StatusNotFound, "Recipient not found in this organisation")
			return
		}
	}

	_, err = tx.Exec(r.Context(), `
		UPDATE items
		SET total_quantity = total_quantity - $1,
		    available_quantity = available_quantity - $1
		WHERE id = $2::uuid AND institution_id = $3::uuid
	`, input.Quantity, input.ItemID, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update stock quantity")
		return
	}

	var personName string
	if input.PersonID != "" {
		_ = tx.QueryRow(r.Context(), `
			SELECT name FROM people WHERE id = $1::uuid AND institution_id = $2::uuid
		`, input.PersonID, session.User.InstitutionID).Scan(&personName)
	}
	var issue StockIssue
	err = tx.QueryRow(r.Context(), `
		INSERT INTO stock_issues (institution_id, item_id, person_id, quantity, notes, issued_by)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, $5, $6::uuid)
		RETURNING id::text, issued_at
	`, session.User.InstitutionID, input.ItemID, input.PersonID, input.Quantity, input.Notes, session.User.ID).Scan(
		&issue.ID, &issue.IssuedAt)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not record stock issue")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete stock issue")
		return
	}
	issue.ItemID = input.ItemID
	issue.ItemName = itemName
	issue.PersonID = input.PersonID
	issue.PersonName = personName
	issue.Quantity = input.Quantity
	issue.Notes = input.Notes
	writeJSON(w, http.StatusCreated, issue)
}
