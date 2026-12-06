package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type Item struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	TotalQuantity     int    `json:"total_quantity"`
	AvailableQuantity int    `json:"available_quantity"`
	Archived          bool   `json:"archived"`
}

type CreateItemRequest struct {
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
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
	rows, err := app.DB.Query(r.Context(), `
		SELECT id::text, name, total_quantity,
		       available_quantity, archived
		FROM items
		WHERE archived = FALSE
		ORDER BY name
	`)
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
			&item.TotalQuantity,
			&item.AvailableQuantity,
			&item.Archived,
		); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not read items")
			return
		}

		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not read items")
		return
	}

	writeJSON(w, http.StatusOK, items)
}

func (app *App) createItem(w http.ResponseWriter, r *http.Request) {
	var input CreateItemRequest

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}

	// Reject a second JSON value or any non-whitespace content after the first.
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSONError(w, http.StatusBadRequest, "Request body must contain one JSON object")
		return
	}

	input.Name = strings.TrimSpace(input.Name)

	if input.Name == "" {
		writeJSONError(w, http.StatusBadRequest, "Item name is required")
		return
	}

	if input.Quantity < 0 {
		writeJSONError(w, http.StatusBadRequest, "Quantity cannot be negative")
		return
	}

	var item Item

	err := app.DB.QueryRow(r.Context(), `
		INSERT INTO items (name, total_quantity, available_quantity)
		VALUES ($1, $2, $2)
		RETURNING id::text, name, total_quantity,
		          available_quantity, archived
	`, input.Name, input.Quantity).Scan(
		&item.ID,
		&item.Name,
		&item.TotalQuantity,
		&item.AvailableQuantity,
		&item.Archived,
	)

	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create item")
		return
	}

	writeJSON(w, http.StatusCreated, item)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
	})
}
