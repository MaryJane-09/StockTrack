package main

import (
	"net/http"
)

type DashboardStats struct {
	ActiveItemTypes    int64 `json:"active_item_types"`
	AvailableUnits     int64 `json:"available_units"`
	BorrowedUnits      int64 `json:"borrowed_units"`
	LowStockItems      int64 `json:"low_stock_items"`
	ActiveBorrowRecords int64 `json:"active_borrow_records"`
}

func (app *App) dashboardHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/dashboard" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var stats DashboardStats
	err := app.DB.QueryRow(r.Context(), `
		SELECT
			COUNT(*)::bigint,
			COALESCE(SUM(available_quantity), 0)::bigint,
			COALESCE(SUM(total_quantity - available_quantity), 0)::bigint,
			COUNT(*) FILTER (WHERE available_quantity <= 3)::bigint,
			(SELECT COUNT(*)::bigint
			 FROM borrow_records
			 WHERE returned_quantity < quantity)
		FROM items
		WHERE archived = FALSE
	`).Scan(
		&stats.ActiveItemTypes,
		&stats.AvailableUnits,
		&stats.BorrowedUnits,
		&stats.LowStockItems,
		&stats.ActiveBorrowRecords,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve dashboard statistics")
		return
	}

	writeJSON(w, http.StatusOK, stats)
}
