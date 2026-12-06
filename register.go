package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type registerInstitutionRequest struct {
	InstitutionName string `json:"institution_name"`
	InstitutionType string `json:"institution_type"`
	FullName        string `json:"full_name"`
	Email           string `json:"email"`
	Password        string `json:"password"`
}

func normalizeInstitutionType(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "school", "business", "healthcare", "warehouse", "nonprofit", "other":
		return value, nil
	default:
		return "", errors.New("choose a supported organisation type")
	}
}

func institutionSlug(name string) (string, error) {
	token, err := generateOpaqueToken()
	if err != nil {
		return "", fmt.Errorf("generate institution slug: %w", err)
	}
	var slug strings.Builder
	lastDash := false
	for _, character := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case character >= 'a' && character <= 'z', character >= '0' && character <= '9':
			slug.WriteRune(character)
			lastDash = false
		default:
			if !lastDash && slug.Len() > 0 {
				slug.WriteByte('-')
				lastDash = true
			}
		}
	}
	base := strings.Trim(slug.String(), "-")
	if base == "" {
		base = "organisation"
	}
	return base + "-" + token[:8], nil
}

func (app *App) registrationPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, "web/register.html")
}

func (app *App) registerHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !sameOriginRequest(r) {
		writeJSONError(w, http.StatusForbidden, "Registration request was not from this site")
		return
	}

	var input registerInstitutionRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid registration request")
		return
	}

	input.InstitutionName = strings.TrimSpace(input.InstitutionName)
	input.FullName = strings.TrimSpace(input.FullName)
	email, emailErr := normalizeEmail(input.Email)
	institutionType, typeErr := normalizeInstitutionType(input.InstitutionType)
	if input.InstitutionName == "" || len(input.InstitutionName) > 120 {
		writeJSONError(w, http.StatusBadRequest, "Organisation name is required and must be at most 120 characters")
		return
	}
	if input.FullName == "" || len(input.FullName) > 120 {
		writeJSONError(w, http.StatusBadRequest, "Your full name is required and must be at most 120 characters")
		return
	}
	if emailErr != nil {
		writeJSONError(w, http.StatusBadRequest, "Enter a valid email address")
		return
	}
	if typeErr != nil {
		writeJSONError(w, http.StatusBadRequest, typeErr.Error())
		return
	}
	if err := validatePassword(input.Password); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	clientIP := requestClientIP(r, app.TrustProxy)
	limited, err := app.reserveLoginAttempt(r.Context(), email, clientIP)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start registration")
		return
	}
	if limited {
		writeJSONError(w, http.StatusTooManyRequests, "Too many registration attempts. Try again in 15 minutes.")
		return
	}

	passwordHash, err := hashPassword(input.Password)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not secure your password")
		return
	}
	slug, err := institutionSlug(input.InstitutionName)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create your organisation")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start registration")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var institutionID string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO institutions (name, institution_type, slug)
		VALUES ($1, $2, $3)
		RETURNING id::text
	`, input.InstitutionName, institutionType, slug).Scan(&institutionID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create your organisation")
		return
	}

	// Tell the compatibility trigger which workspace owns this new user.
	// The setting is transaction-local and cannot leak to another request.
	if _, err := tx.Exec(r.Context(), `
		SELECT set_config('stockra.membership_institution_id', $1, TRUE)
	`, institutionID); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not assign your organisation")
		return
	}

	var userID string
	err = tx.QueryRow(r.Context(), `
		INSERT INTO users (full_name, email, password_hash, role, is_active)
		VALUES ($1, $2, $3, 'admin', TRUE)
		ON CONFLICT (email) DO NOTHING
		RETURNING id::text
	`, input.FullName, email, passwordHash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusConflict, "An account with this email already exists. Sign in instead.")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create your account")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete registration")
		return
	}

	user := authUser{
		ID:              userID,
		FullName:        input.FullName,
		Email:           email,
		Role:            "admin",
		InstitutionID:   institutionID,
		InstitutionName: input.InstitutionName,
		InstitutionType: institutionType,
	}
	if err := app.createSession(w, r, user); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Your account was created, but we could not start a secure session. Please sign in.")
		return
	}
	writeJSON(w, http.StatusCreated, user)
}
