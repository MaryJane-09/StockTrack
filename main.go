package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

func main() {
	// Load local development settings. In deployment, DATABASE_URL
	// should be provided by the hosting platform's environment.
	_ = godotenv.Load()

	dbPool, err := connectDB()
	if err != nil {
		log.Fatal("Database connection failed: ", err)
	}
	defer dbPool.Close()

	isProduction := strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
	app := &App{
		DB:            dbPool,
		SecureCookies: isProduction,
		TrustProxy:    isProduction,
	}

	bootstrapCtx, cancelBootstrap := context.WithTimeout(context.Background(), 10*time.Second)
	if err := bootstrapAdmin(bootstrapCtx, dbPool); err != nil {
		cancelBootstrap()
		log.Fatal("Administrator bootstrap failed: ", err)
	}
	cancelBootstrap()

	handler := app.routes()

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}

	server := &http.Server{
		Addr:              "0.0.0.0:" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("Stockra running on port %s", port)

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("HTTP server failed: ", err)
	}
}
