package main

import (
	"errors"
	"log"
	"net/http"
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

	app := &App{DB: dbPool}

	server := &http.Server{
		Addr:              ":8080",
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Println("StockTrack running at http://localhost:8080")

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("HTTP server failed: ", err)
	}
}
