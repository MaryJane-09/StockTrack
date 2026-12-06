package main

import (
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

	app := &App{DB: dbPool}
	handler := app.routes()

	// Public demo deployments must use a shared access gate.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
		demoUsername := os.Getenv("DEMO_USERNAME")
		demoPassword := os.Getenv("DEMO_PASSWORD")
		if demoUsername == "" || demoPassword == "" {
			log.Fatal("DEMO_USERNAME and DEMO_PASSWORD must be set when APP_ENV=production")
		}
		handler = demoAuthMiddleware(demoUsername, demoPassword, handler)
	}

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
