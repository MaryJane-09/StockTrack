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
	TrustProxy    bool
}

func (app *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", app.homeHandler)
	mux.HandleFunc("/login", app.loginPageHandler)
	mux.HandleFunc("/register", app.registrationPageHandler)
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("web/assets"))))
	mux.HandleFunc("/health", app.healthHandler)

	mux.HandleFunc("/auth/register", app.registerHandler)
	mux.HandleFunc("/auth/login", app.loginHandler)
	mux.HandleFunc("/auth/me", app.meHandler)
	mux.HandleFunc("/auth/logout", app.logoutHandler)
	mux.HandleFunc("/auth/password", app.changePasswordHandler)

	mux.HandleFunc("/api/items", app.itemsHandler)
	mux.Handle("POST /api/items", app.adminOnly(http.HandlerFunc(app.itemsHandler)))
	mux.Handle("POST /api/items/{id}/restock", app.adminOnly(http.HandlerFunc(app.restockItemHandler)))
	mux.Handle("POST /api/items/{id}/damage", app.adminOnly(http.HandlerFunc(app.damageItemHandler)))
	mux.Handle("POST /api/items/{id}/archive", app.adminOnly(http.HandlerFunc(app.archiveItemHandler)))
	mux.HandleFunc("/api/people", app.peopleHandler)
	mux.HandleFunc("/api/students", app.peopleHandler) // Compatibility alias for older clients.
	mux.HandleFunc("/api/stock-issues", app.stockIssuesHandler)
	mux.HandleFunc("/api/borrow-records", app.borrowRecordsHandler)
	mux.Handle("POST /api/borrow-records/{id}/return", http.HandlerFunc(app.returnBorrowRecordHandler))
	mux.HandleFunc("/api/dashboard", app.dashboardHandler)
	mux.Handle("/api/users", app.adminOnly(http.HandlerFunc(app.usersHandler)))
	mux.Handle("PATCH /api/users/{id}/status", app.adminOnly(http.HandlerFunc(app.updateStaffStatusHandler)))
	return app.authMiddleware(mux)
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
