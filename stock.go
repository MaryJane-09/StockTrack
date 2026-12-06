package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

type QuantityRequest struct {
	Quantity int `json:"quantity"`
}

func (app *App) restockItemHandler(w http.ResponseWriter, r *http.Request) {
	app.adjustItemStock(w, r, "restock")
}

func (app *App) damageItemHandler(w http.ResponseWriter, r *http.Request) {
	app.adjustItemStock(w, r, "damage")
}

func (app *App) adjustItemStock(w http.ResponseWriter, r *http.Request, action string) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	itemID := r.PathValue("id")
	if !isValidUUID(itemID) {
		writeJSONError(w, http.StatusBadRequest, "A valid item UUID is required")
		return
	}
	var input QuantityRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	if input.Quantity <= 0 {
		writeJSONError(w, http.StatusBadRequest, "Quantity must be greater than zero")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start stock adjustment")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var total, available int
	var archived bool
	var itemType string
	err = tx.QueryRow(r.Context(), `
		SELECT total_quantity, available_quantity, archived, item_type
		FROM items
		WHERE id = $1::uuid AND institution_id = $2::uuid
		FOR UPDATE
	`, itemID, session.User.InstitutionID).Scan(&total, &available, &archived, &itemType)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Item not found")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve item")
		return
	}
	if archived {
		writeJSONError(w, http.StatusConflict, "Archived items cannot be adjusted")
		return
	}

	var query string
	if action == "restock" {
		query = `
			UPDATE items
			SET total_quantity = total_quantity + $1,
			    available_quantity = available_quantity + $1
			WHERE id = $2::uuid AND institution_id = $3::uuid
			RETURNING id::text, name, item_type, total_quantity,
			          available_quantity, archived
		`
	} else {
		if !canRemoveDamaged(available, input.Quantity) {
			writeJSONError(w, http.StatusConflict, "Damaged quantity cannot exceed available stock")
			return
		}
		query = `
			UPDATE items
			SET total_quantity = total_quantity - $1,
			    available_quantity = available_quantity - $1
			WHERE id = $2::uuid AND institution_id = $3::uuid
			RETURNING id::text, name, item_type, total_quantity,
			          available_quantity, archived
		`
	}

	var item Item
	err = tx.QueryRow(r.Context(), query, input.Quantity, itemID, session.User.InstitutionID).Scan(
		&item.ID,
		&item.Name,
		&item.ItemType,
		&item.TotalQuantity,
		&item.AvailableQuantity,
		&item.Archived,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not adjust item stock")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete stock adjustment")
		return
	}
	item.StockStatus = stockStatus(item.AvailableQuantity)
	writeJSON(w, http.StatusOK, item)
}

func (app *App) archiveItemHandler(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	itemID := r.PathValue("id")
	if !isValidUUID(itemID) {
		writeJSONError(w, http.StatusBadRequest, "A valid item UUID is required")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start archive operation")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var total, available int
	var archived bool
	err = tx.QueryRow(r.Context(), `
		SELECT total_quantity, available_quantity, archived
		FROM items
		WHERE id = $1::uuid AND institution_id = $2::uuid
		FOR UPDATE
	`, itemID, session.User.InstitutionID).Scan(&total, &available, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Item not found")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve item")
		return
	}
	if archived {
		writeJSONError(w, http.StatusConflict, "Item is already archived")
		return
	}
	if total != available {
		writeJSONError(w, http.StatusConflict, "An item can only be archived when all assigned or borrowed units have been returned")
		return
	}

	var item Item
	err = tx.QueryRow(r.Context(), `
		UPDATE items
		SET archived = TRUE
		WHERE id = $1::uuid AND institution_id = $2::uuid
		RETURNING id::text, name, item_type, total_quantity,
		          available_quantity, archived
	`, itemID, session.User.InstitutionID).Scan(
		&item.ID,
		&item.Name,
		&item.ItemType,
		&item.TotalQuantity,
		&item.AvailableQuantity,
		&item.Archived,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not archive item")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete archive operation")
		return
	}
	item.StockStatus = stockStatus(item.AvailableQuantity)
	writeJSON(w, http.StatusOK, item)
}
