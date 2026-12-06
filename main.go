package main

import (
	"fmt"
	"log"
	"net/http"
	"github.com/joho/godotenv"
)

func main() {
	mux := http.NewServeMux()

	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found; checking environment variables")
	}

	dbPool, err := connectDB()
	if err != nil {
		log.Fatal("Database connection failed: ", err)
	}
	defer dbPool.Close()

	mux.HandleFunc("/", homeHandler)
	mux.HandleFunc("/health", healthHandler)

	log.Println("StockTrack running at http://localhost:8080")

	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}

func homeHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	fmt.Fprintln(w, "Welcome to StockTrack")
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.WriteHeader(http.StatusOK)
	fmt.Fprintln(w, "OK")
}
