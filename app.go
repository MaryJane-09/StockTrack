package main

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type App struct {
	DB            *pgxpool.Pool
	SecureCookies bool
}

func (app *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", app.homeHandler)
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("web/assets"))))
	mux.HandleFunc("/health", app.healthHandler)
	mux.HandleFunc("/api/items", app.itemsHandler)
	mux.HandleFunc("POST /api/items/{id}/restock", app.restockItemHandler)
	mux.HandleFunc("POST /api/items/{id}/damage", app.damageItemHandler)
	mux.HandleFunc("POST /api/items/{id}/archive", app.archiveItemHandler)
	mux.HandleFunc("/api/students", app.studentsHandler)
	mux.HandleFunc("/api/borrow-records", app.borrowRecordsHandler)
	mux.HandleFunc("POST /api/borrow-records/{id}/return", app.returnBorrowRecordHandler)
	mux.HandleFunc("/api/dashboard", app.dashboardHandler)
	return mux
}

func (app *App) homeHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, "web/index.html")
}

func (app *App) healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/health" {
		http.NotFound(w, r)
		return
	}

	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := app.DB.Ping(ctx); err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Database is unavailable")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status":   "ok",
		"database": "connected",
	})
}
