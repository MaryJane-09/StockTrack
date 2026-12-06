package main

import (
	"net/http"
	"strings"
)

type Student struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateStudentRequest struct {
	Name string `json:"name"`
}

func (app *App) studentsHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/students" {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		app.listStudents(w, r)
	case http.MethodPost:
		app.createStudent(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (app *App) listStudents(w http.ResponseWriter, r *http.Request) {
	rows, err := app.DB.Query(r.Context(), `
		SELECT id::text, name
		FROM students
		ORDER BY name
	`)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve students")
		return
	}
	defer rows.Close()

	students := make([]Student, 0)
	for rows.Next() {
		var student Student
		if err := rows.Scan(&student.ID, &student.Name); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not read students")
			return
		}
		students = append(students, student)
	}

	if err := rows.Err(); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not read students")
		return
	}

	writeJSON(w, http.StatusOK, students)
}

func (app *App) createStudent(w http.ResponseWriter, r *http.Request) {
	var input CreateStudentRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}

	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		writeJSONError(w, http.StatusBadRequest, "Student name is required")
		return
	}

	var student Student
	err := app.DB.QueryRow(r.Context(), `
		INSERT INTO students (name)
		VALUES ($1)
		RETURNING id::text, name
	`, input.Name).Scan(&student.ID, &student.Name)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create student")
		return
	}

	writeJSON(w, http.StatusCreated, student)
}
