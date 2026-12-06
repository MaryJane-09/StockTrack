package main

import "net/http"

type DashboardStats struct {
	ActiveItemTypes     int64 `json:"active_item_types"`
	AvailableUnits      int64 `json:"available_units"`
	BorrowedUnits       int64 `json:"borrowed_units"`
	LowStockItems       int64 `json:"low_stock_items"`
	ActiveBorrowRecords int64 `json:"active_borrow_records"`
	StockIssueCount     int64 `json:"stock_issue_count"`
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
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	var stats DashboardStats
	err := app.DB.QueryRow(r.Context(), `
		SELECT
			COUNT(*)::bigint,
			COALESCE(SUM(available_quantity), 0)::bigint,
			COALESCE(SUM(
				CASE WHEN item_type = 'asset'
				     THEN total_quantity - available_quantity
				     ELSE 0 END
			), 0)::bigint,
			COUNT(*) FILTER (WHERE available_quantity <= 3)::bigint,
			(SELECT COUNT(*)::bigint
			 FROM borrow_records
			 WHERE institution_id = $1::uuid
			   AND returned_quantity < quantity),
			(SELECT COUNT(*)::bigint
			 FROM stock_issues
			 WHERE institution_id = $1::uuid)
		FROM items
		WHERE institution_id = $1::uuid
		  AND archived = FALSE
	`, session.User.InstitutionID).Scan(
		&stats.ActiveItemTypes,
		&stats.AvailableUnits,
		&stats.BorrowedUnits,
		&stats.LowStockItems,
		&stats.ActiveBorrowRecords,
		&stats.StockIssueCount,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve dashboard statistics")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}
