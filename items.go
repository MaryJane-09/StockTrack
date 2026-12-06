package main

import (
	"net/http"
	"strings"
)

type Item struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	ItemType          string `json:"item_type"`
	TotalQuantity     int    `json:"total_quantity"`
	AvailableQuantity int    `json:"available_quantity"`
	Archived          bool   `json:"archived"`
	StockStatus       string `json:"stock_status"`
}

type CreateItemRequest struct {
	Name     string `json:"name"`
	ItemType string `json:"item_type"`
	Quantity int    `json:"quantity"`
}

func normalizeItemType(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "asset":
		return "asset", true
	case "stock":
		return "stock", true
	default:
		return "", false
	}
}

func (app *App) itemsHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/items" {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		app.listItems(w, r)
	case http.MethodPost:
		app.createItem(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (app *App) listItems(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))

	rows, err := app.DB.Query(r.Context(), `
		SELECT id::text, name, item_type, total_quantity,
		       available_quantity, archived
		FROM items
		WHERE institution_id = $2::uuid
		  AND archived = FALSE
		  AND ($1 = '' OR name ILIKE '%' || $1 || '%')
		ORDER BY name
	`, search, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve items")
		return
	}
	defer rows.Close()

	items := make([]Item, 0)
	for rows.Next() {
		var item Item
		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&item.ItemType,
			&item.TotalQuantity,
			&item.AvailableQuantity,
			&item.Archived,
		); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not read items")
			return
		}
		item.StockStatus = stockStatus(item.AvailableQuantity)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not read items")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (app *App) createItem(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	var input CreateItemRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	itemType, validType := normalizeItemType(input.ItemType)
	if input.Name == "" {
		writeJSONError(w, http.StatusBadRequest, "Item name is required")
		return
	}
	if !validType {
		writeJSONError(w, http.StatusBadRequest, "Item type must be asset or stock")
		return
	}
	if input.Quantity < 0 {
		writeJSONError(w, http.StatusBadRequest, "Quantity cannot be negative")
		return
	}

	var item Item
	err := app.DB.QueryRow(r.Context(), `
		INSERT INTO items (institution_id, name, item_type, total_quantity, available_quantity)
		VALUES ($1::uuid, $2, $3, $4, $4)
		RETURNING id::text, name, item_type, total_quantity,
		          available_quantity, archived
	`, session.User.InstitutionID, input.Name, itemType, input.Quantity).Scan(
		&item.ID,
		&item.Name,
		&item.ItemType,
		&item.TotalQuantity,
		&item.AvailableQuantity,
		&item.Archived,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create item")
		return
	}
	item.StockStatus = stockStatus(item.AvailableQuantity)
	writeJSON(w, http.StatusCreated, item)
}
