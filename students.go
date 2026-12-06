package main

import (
	"net/http"
	"strings"
)

type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreatePersonRequest struct {
	Name string `json:"name"`
}

func (app *App) peopleHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/people" && r.URL.Path != "/api/students" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		app.listPeople(w, r)
	case http.MethodPost:
		app.createPerson(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (app *App) listPeople(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	rows, err := app.DB.Query(r.Context(), `
		SELECT id::text, name
		FROM people
		WHERE institution_id = $1::uuid
		ORDER BY name
	`, session.User.InstitutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve people")
		return
	}
	defer rows.Close()

	people := make([]Person, 0)
	for rows.Next() {
		var person Person
		if err := rows.Scan(&person.ID, &person.Name); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not read people")
			return
		}
		people = append(people, person)
	}
	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not read people")
		return
	}
	writeJSON(w, http.StatusOK, people)
}

func (app *App) createPerson(w http.ResponseWriter, r *http.Request) {
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	var input CreatePersonRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 120 {
		writeJSONError(w, http.StatusBadRequest, "A name is required and must be at most 120 characters")
		return
	}

	var person Person
	err := app.DB.QueryRow(r.Context(), `
		INSERT INTO people (institution_id, name)
		VALUES ($1::uuid, $2)
		RETURNING id::text, name
	`, session.User.InstitutionID, input.Name).Scan(&person.ID, &person.Name)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create person")
		return
	}
	writeJSON(w, http.StatusCreated, person)
}
