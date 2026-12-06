package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	sessionCookieName = "stockra_session"
	csrfCookieName    = "stockra_csrf"
	sessionDuration   = 12 * time.Hour
	passwordRounds    = 600000
	passwordKeyLength = 32
	minPasswordLength = 12
	maxPasswordLength = 128
)

type authUser struct {
	ID              string `json:"id"`
	FullName        string `json:"full_name"`
	Email           string `json:"email"`
	Role            string `json:"role"`
	InstitutionID   string `json:"institution_id"`
	InstitutionName string `json:"institution_name"`
	InstitutionType string `json:"institution_type"`
}

type staffAccount struct {
	ID        string    `json:"id"`
	FullName  string    `json:"full_name"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
}

type authSession struct {
	User          authUser
	CSRFTokenHash []byte
}

type authContextKey struct{}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type createStaffRequest struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type updateStaffStatusRequest struct {
	IsActive *bool `json:"is_active"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func bootstrapAdmin(ctx context.Context, db *pgxpool.Pool) error {
	var adminCount int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&adminCount); err != nil {
		return fmt.Errorf("check for an existing administrator: %w", err)
	}
	if adminCount > 0 {
		return nil
	}

	fullName := strings.TrimSpace(os.Getenv("ADMIN_BOOTSTRAP_NAME"))
	rawEmail := strings.TrimSpace(os.Getenv("ADMIN_BOOTSTRAP_EMAIL"))
	password := os.Getenv("ADMIN_BOOTSTRAP_PASSWORD")
	if fullName == "" || rawEmail == "" || password == "" {
		return errors.New("no administrator exists; set ADMIN_BOOTSTRAP_NAME, ADMIN_BOOTSTRAP_EMAIL, and ADMIN_BOOTSTRAP_PASSWORD to create the first administrator")
	}
	if len(fullName) > 120 {
		return errors.New("ADMIN_BOOTSTRAP_NAME must be no more than 120 characters")
	}
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return fmt.Errorf("ADMIN_BOOTSTRAP_EMAIL is invalid: %w", err)
	}
	if err := validatePassword(password); err != nil {
		return fmt.Errorf("ADMIN_BOOTSTRAP_PASSWORD is invalid: %w", err)
	}

	passwordHash, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("hash bootstrap administrator password: %w", err)
	}

	var createdID string
	err = db.QueryRow(ctx, `
		INSERT INTO users (full_name, email, password_hash, role)
		VALUES ($1, $2, $3, 'admin')
		ON CONFLICT (email) DO NOTHING
		RETURNING id::text
	`, fullName, email, passwordHash).Scan(&createdID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("create bootstrap administrator: %w", err)
	}

	// Another server instance may have completed the bootstrap concurrently.
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&adminCount); err != nil {
		return fmt.Errorf("verify administrator bootstrap: %w", err)
	}
	if adminCount > 0 {
		return nil
	}
	return errors.New("the bootstrap email already belongs to a non-admin account")
}

func normalizeEmail(value string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(value))
	if email == "" {
		return "", errors.New("email is required")
	}
	if len(email) > 254 {
		return "", errors.New("email address must be no more than 254 characters")
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return "", errors.New("enter a valid email address")
	}
	return email, nil
}

func validatePassword(password string) error {
	if len(password) < minPasswordLength {
		return fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	if len(password) > maxPasswordLength {
		return fmt.Errorf("password must be no more than %d characters", maxPasswordLength)
	}
	return nil
}

func hashPassword(password string) (string, error) {
	if err := validatePassword(password); err != nil {
		return "", err
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	hash, err := pbkdf2.Key(sha256.New, password, salt, passwordRounds, passwordKeyLength)
	if err != nil {
		return "", fmt.Errorf("derive password hash: %w", err)
	}

	return "pbkdf2-sha256$" +
		strconv.Itoa(passwordRounds) + "$" +
		base64.RawURLEncoding.EncodeToString(salt) + "$" +
		base64.RawURLEncoding.EncodeToString(hash), nil
}

func verifyPassword(password, encodedHash string) bool {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}

	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 100000 || iterations > 1000000 {
		return false
	}
	salt, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(salt) != 16 {
		return false
	}
	expected, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || len(expected) != passwordKeyLength {
		return false
	}

	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func burnPasswordVerification(password string) {
	_, _ = pbkdf2.Key(
		sha256.New,
		password,
		[]byte("stockra-login-timing-salt"),
		passwordRounds,
		passwordKeyLength,
	)
}

func generateOpaqueToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func tokenHash(value string) [32]byte {
	return sha256.Sum256([]byte(value))
}

func setAuthCookies(w http.ResponseWriter, sessionToken, csrfToken string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionDuration.Seconds()),
		Expires:  time.Now().Add(sessionDuration),
	})
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    csrfToken,
		Path:     "/",
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionDuration.Seconds()),
		Expires:  time.Now().Add(sessionDuration),
	})
}

func clearAuthCookies(w http.ResponseWriter, secure bool) {
	for _, name := range []string{sessionCookieName, csrfCookieName} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: name == sessionCookieName,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
			Expires:  time.Unix(1, 0),
		})
	}
}

func (app *App) createSession(w http.ResponseWriter, r *http.Request, user authUser) error {
	sessionToken, err := generateOpaqueToken()
	if err != nil {
		return fmt.Errorf("generate session token: %w", err)
	}
	csrfToken, err := generateOpaqueToken()
	if err != nil {
		return fmt.Errorf("generate CSRF token: %w", err)
	}

	sessionHash := tokenHash(sessionToken)
	csrfHash := tokenHash(csrfToken)
	expiresAt := time.Now().Add(sessionDuration)

	_, err = app.DB.Exec(r.Context(), `
		INSERT INTO user_sessions (user_id, institution_id, token_hash, csrf_token_hash, expires_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5)
	`, user.ID, user.InstitutionID, sessionHash[:], csrfHash[:], expiresAt)
	if err != nil {
		return fmt.Errorf("save session: %w", err)
	}

	setAuthCookies(w, sessionToken, csrfToken, app.SecureCookies)
	return nil
}

func (app *App) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicRoute(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			app.unauthorized(w, r)
			return
		}

		sessionHash := tokenHash(cookie.Value)
		var session authSession
		err = app.DB.QueryRow(r.Context(), `
			SELECT u.id::text, u.full_name, u.email, m.role,
		       i.id::text, i.name, i.institution_type, s.csrf_token_hash
			FROM user_sessions s
			JOIN users u ON u.id = s.user_id
			JOIN institution_memberships m
			  ON m.user_id = u.id
			 AND m.institution_id = s.institution_id
			 AND m.is_active = TRUE
			JOIN institutions i ON i.id = s.institution_id
			WHERE s.token_hash = $1
			  AND s.expires_at > NOW()
			  AND u.is_active = TRUE
		`, sessionHash[:]).Scan(
			&session.User.ID,
			&session.User.FullName,
			&session.User.Email,
			&session.User.Role,
			&session.User.InstitutionID,
			&session.User.InstitutionName,
			&session.User.InstitutionType,
			&session.CSRFTokenHash,
		)
		if err != nil {
			clearAuthCookies(w, app.SecureCookies)
			app.unauthorized(w, r)
			return
		}

		if requiresCSRF(r.Method) {
			csrfCookie, cookieErr := r.Cookie(csrfCookieName)
			headerToken := r.Header.Get("X-CSRF-Token")
			if cookieErr != nil || !validCSRFToken(csrfCookie.Value, headerToken, session.CSRFTokenHash) {
				writeJSONError(w, http.StatusForbidden, "Your session security check failed. Refresh the page and try again.")
				return
			}
		}

		_, _ = app.DB.Exec(r.Context(), `
			UPDATE user_sessions SET last_seen_at = NOW()
			WHERE token_hash = $1
		`, sessionHash[:])

		ctx := context.WithValue(r.Context(), authContextKey{}, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isPublicRoute(path string) bool {
	return path == "/login" ||
		path == "/register" ||
		path == "/auth/login" ||
		path == "/auth/register" ||
		path == "/health" ||
		strings.HasPrefix(path, "/assets/")
}

func sameOriginRequest(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Host, r.Host) {
		return false
	}
	expectedScheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		expectedScheme = "https"
	}
	return strings.EqualFold(parsed.Scheme, expectedScheme)
}

func requiresCSRF(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func validCSRFToken(cookieToken, headerToken string, expectedHash []byte) bool {
	if cookieToken == "" || headerToken == "" ||
		subtle.ConstantTimeCompare([]byte(cookieToken), []byte(headerToken)) != 1 {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(headerToken)
	if err != nil || len(decoded) != 32 || len(expectedHash) != 32 {
		return false
	}
	actualHash := tokenHash(headerToken)
	return subtle.ConstantTimeCompare(actualHash[:], expectedHash) == 1
}

func (app *App) unauthorized(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/auth/") {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func currentAuthSession(r *http.Request) (authSession, bool) {
	session, ok := r.Context().Value(authContextKey{}).(authSession)
	return session, ok
}

func (app *App) adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, ok := currentAuthSession(r)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		if session.User.Role != "admin" {
			writeJSONError(w, http.StatusForbidden, "Administrator permission is required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (app *App) loginPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, "web/login.html")
}

const (
	loginAttemptLimit   = 10
	loginIPAttemptLimit = 60
)

func emailAttemptDigest(email string) [32]byte {
	return sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
}

func requestClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		// Render routes public traffic through Cloudflare, which overwrites this
		// header with the visitor's address. Do not parse X-Forwarded-For: callers
		// can supply a spoofed leftmost value that Cloudflare appends to.
		clientIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))
		if parsed := net.ParseIP(clientIP); parsed != nil {
			return parsed.String()
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	if parsed := net.ParseIP(host); parsed != nil {
		return parsed.String()
	}
	if host == "" {
		return "unknown"
	}
	return host
}

// reserveLoginAttempt atomically applies both per-email/IP and per-IP limits.
// The transaction-scoped advisory lock serializes reservations from the same IP,
// so simultaneous requests cannot all pass the count check before they are recorded.
func (app *App) reserveLoginAttempt(ctx context.Context, email, clientIP string) (bool, error) {
	emailHash := emailAttemptDigest(email)
	ipHash := sha256.Sum256([]byte(clientIP))
	lockKey := int64(binary.BigEndian.Uint64(ipHash[:8]))

	tx, err := app.DB.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("start login attempt transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
		return false, fmt.Errorf("lock login attempt bucket: %w", err)
	}

	var emailIPAttempts, ipAttempts int
	err = tx.QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE email_hash = $1), COUNT(*)
		FROM auth_login_attempts
		WHERE client_ip_hash = $2
		  AND attempted_at > NOW() - INTERVAL '15 minutes'
	`, emailHash[:], ipHash[:]).Scan(&emailIPAttempts, &ipAttempts)
	if err != nil {
		return false, fmt.Errorf("count recent login attempts: %w", err)
	}

	if emailIPAttempts >= loginAttemptLimit || ipAttempts >= loginIPAttemptLimit {
		if err := tx.Commit(ctx); err != nil {
			return false, fmt.Errorf("finish limited login attempt: %w", err)
		}
		return true, nil
	}

	var attemptID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO auth_login_attempts (email_hash, client_ip_hash)
		VALUES ($1, $2)
		RETURNING id
	`, emailHash[:], ipHash[:]).Scan(&attemptID)
	if err != nil {
		return false, fmt.Errorf("record login attempt: %w", err)
	}

	// Periodically remove old events without running a cleanup delete on every request.
	if attemptID%100 == 0 {
		if _, err := tx.Exec(ctx, `
			DELETE FROM auth_login_attempts
			WHERE attempted_at < NOW() - INTERVAL '1 day'
		`); err != nil {
			return false, fmt.Errorf("clean old login attempts: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit login attempt: %w", err)
	}
	return false, nil
}

func (app *App) loginHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	if !sameOriginRequest(r) {
		writeJSONError(w, http.StatusForbidden, "Sign-in request was not from this site")
		return
	}

	var input loginRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		clientIP := requestClientIP(r, app.TrustProxy)
		limited, reserveErr := app.reserveLoginAttempt(r.Context(), "", clientIP)
		if reserveErr != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not sign in")
			return
		}
		if limited {
			writeJSONError(w, http.StatusTooManyRequests, "Too many sign-in attempts. Try again in 15 minutes.")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "Invalid login request")
		return
	}
	email, emailErr := normalizeEmail(input.Email)
	attemptEmail := strings.ToLower(strings.TrimSpace(input.Email))
	if emailErr == nil {
		attemptEmail = email
	}
	clientIP := requestClientIP(r, app.TrustProxy)
	limited, err := app.reserveLoginAttempt(r.Context(), attemptEmail, clientIP)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not sign in")
		return
	}
	if limited {
		writeJSONError(w, http.StatusTooManyRequests, "Too many sign-in attempts. Try again in 15 minutes.")
		return
	}
	if emailErr != nil || len(input.Password) == 0 || len(input.Password) > maxPasswordLength {
		writeJSONError(w, http.StatusUnauthorized, "Email or password is incorrect")
		return
	}

	var user authUser
	var passwordHash string
	var isActive bool
	err = app.DB.QueryRow(r.Context(), `
		SELECT u.id::text, u.full_name, u.email, m.role,
		       i.id::text, i.name, i.institution_type,
		       u.password_hash, u.is_active
		FROM users u
		JOIN institution_memberships m
		  ON m.user_id = u.id AND m.is_active = TRUE
		JOIN institutions i ON i.id = m.institution_id
		WHERE u.email = $1 AND u.is_active = TRUE
		ORDER BY m.created_at ASC
		LIMIT 1
	`, email).Scan(
		&user.ID,
		&user.FullName,
		&user.Email,
		&user.Role,
		&user.InstitutionID,
		&user.InstitutionName,
		&user.InstitutionType,
		&passwordHash,
		&isActive,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		burnPasswordVerification("stockra-invalid-login-password")
		writeJSONError(w, http.StatusUnauthorized, "Email or password is incorrect")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not sign in")
		return
	}
	if !verifyPassword(input.Password, passwordHash) || !isActive {
		writeJSONError(w, http.StatusUnauthorized, "Email or password is incorrect")
		return
	}

	if err := app.createSession(w, r, user); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create a secure session")
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (app *App) meHandler(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, session.User)
}

func (app *App) logoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		hash := tokenHash(cookie.Value)
		if _, err := app.DB.Exec(r.Context(), `DELETE FROM user_sessions WHERE token_hash = $1`, hash[:]); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not sign out")
			return
		}
	}
	clearAuthCookies(w, app.SecureCookies)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Signed out"})
}

func (app *App) usersHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	if r.Method == http.MethodGet {
		rows, err := app.DB.Query(r.Context(), `
			SELECT u.id::text, u.full_name, u.email, m.role, m.is_active, u.created_at
			FROM institution_memberships m
			JOIN users u ON u.id = m.user_id
			WHERE m.institution_id = $1::uuid
			ORDER BY CASE m.role WHEN 'admin' THEN 0 ELSE 1 END, u.full_name
		`, session.User.InstitutionID)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not retrieve institution accounts")
			return
		}
		defer rows.Close()

		accounts := make([]staffAccount, 0)
		for rows.Next() {
			var account staffAccount
			if err := rows.Scan(
				&account.ID,
				&account.FullName,
				&account.Email,
				&account.Role,
				&account.IsActive,
				&account.CreatedAt,
			); err != nil {
				writeJSONError(w, http.StatusInternalServerError, "Could not read institution accounts")
				return
			}
			accounts = append(accounts, account)
		}
		if err := rows.Err(); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not read institution accounts")
			return
		}
		writeJSON(w, http.StatusOK, accounts)
		return
	}

	var input createStaffRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid account request")
		return
	}
	input.FullName = strings.TrimSpace(input.FullName)
	email, err := normalizeEmail(input.Email)
	if input.FullName == "" || len(input.FullName) > 120 || err != nil {
		writeJSONError(w, http.StatusBadRequest, "A full name and valid email address are required")
		return
	}
	if input.Role == "" {
		input.Role = "staff"
	}
	if input.Role != "admin" && input.Role != "staff" {
		writeJSONError(w, http.StatusBadRequest, "Account role must be admin or staff")
		return
	}
	if err := validatePassword(input.Password); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	passwordHash, err := hashPassword(input.Password)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not secure the new account password")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start account creation")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var account staffAccount
	err = tx.QueryRow(r.Context(), `
		INSERT INTO users (full_name, email, password_hash, role, is_active, created_by)
		VALUES ($1, $2, $3, $4, TRUE, $5::uuid)
		ON CONFLICT (email) DO NOTHING
		RETURNING id::text, full_name, email, created_at
	`, input.FullName, email, passwordHash, input.Role, session.User.ID).Scan(
		&account.ID,
		&account.FullName,
		&account.Email,
		&account.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusConflict, "An account with that email address already exists")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not create account")
		return
	}

	_, err = tx.Exec(r.Context(), `
		INSERT INTO institution_memberships (institution_id, user_id, role, created_by)
		VALUES ($1::uuid, $2::uuid, $3, $4::uuid)
	`, session.User.InstitutionID, account.ID, input.Role, session.User.ID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not assign account to this organisation")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete account creation")
		return
	}

	account.Role = input.Role
	account.IsActive = true
	writeJSON(w, http.StatusCreated, account)
}

func (app *App) updateStaffStatusHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		w.Header().Set("Allow", http.MethodPatch)
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	userID := r.PathValue("id")
	if !isValidUUID(userID) {
		writeJSONError(w, http.StatusBadRequest, "A valid account UUID is required")
		return
	}

	var input updateStaffStatusRequest
	if err := decodeJSONBody(w, r, &input); err != nil || input.IsActive == nil {
		writeJSONError(w, http.StatusBadRequest, "Provide an is_active value")
		return
	}
	if userID == session.User.ID && !*input.IsActive {
		writeJSONError(w, http.StatusConflict, "You cannot disable your own account while signed in")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start account update")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var accountRole string
	err = tx.QueryRow(r.Context(), `
		SELECT role FROM institution_memberships
		WHERE user_id = $1::uuid AND institution_id = $2::uuid
		FOR UPDATE
	`, userID, session.User.InstitutionID).Scan(&accountRole)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSONError(w, http.StatusNotFound, "Account not found in this organisation")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not retrieve account")
		return
	}

	if accountRole == "admin" && !*input.IsActive {
		var activeAdmins int
		if err := tx.QueryRow(r.Context(), `
			SELECT COUNT(*) FROM institution_memberships
			WHERE institution_id = $1::uuid AND role = 'admin' AND is_active = TRUE
		`, session.User.InstitutionID).Scan(&activeAdmins); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not verify administrator access")
			return
		}
		if activeAdmins <= 1 {
			writeJSONError(w, http.StatusConflict, "An organisation must keep at least one active administrator")
			return
		}
	}

	var account staffAccount
	err = tx.QueryRow(r.Context(), `
		UPDATE institution_memberships
		SET is_active = $1
		WHERE user_id = $2::uuid AND institution_id = $3::uuid
		RETURNING user_id::text, role, is_active, created_at
	`, *input.IsActive, userID, session.User.InstitutionID).Scan(
		&account.ID,
		&account.Role,
		&account.IsActive,
		&account.CreatedAt,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update account")
		return
	}
	if !*input.IsActive {
		if _, err := tx.Exec(r.Context(), `
			DELETE FROM user_sessions
			WHERE user_id = $1::uuid AND institution_id = $2::uuid
		`, userID, session.User.InstitutionID); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Could not revoke account sessions")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete account update")
		return
	}
	writeJSON(w, http.StatusOK, account)
}

func (app *App) changePasswordHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	session, ok := currentAuthSession(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	var input changePasswordRequest
	if err := decodeJSONBody(w, r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid password change request")
		return
	}
	if err := validatePassword(input.NewPassword); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if input.CurrentPassword == "" {
		writeJSONError(w, http.StatusBadRequest, "Current password is required")
		return
	}

	var currentHash string
	if err := app.DB.QueryRow(r.Context(), `
		SELECT password_hash FROM users WHERE id = $1::uuid AND is_active = TRUE
	`, session.User.ID).Scan(&currentHash); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not verify the current password")
		return
	}
	if !verifyPassword(input.CurrentPassword, currentHash) {
		writeJSONError(w, http.StatusBadRequest, "Current password is incorrect")
		return
	}
	if verifyPassword(input.NewPassword, currentHash) {
		writeJSONError(w, http.StatusBadRequest, "Choose a password different from your current password")
		return
	}

	newHash, err := hashPassword(input.NewPassword)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not secure the new password")
		return
	}

	tx, err := app.DB.Begin(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start password update")
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if _, err := tx.Exec(r.Context(), `
		UPDATE users SET password_hash = $1, updated_at = NOW()
		WHERE id = $2::uuid
	`, newHash, session.User.ID); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not update the password")
		return
	}
	if _, err := tx.Exec(r.Context(), `DELETE FROM user_sessions WHERE user_id = $1::uuid`, session.User.ID); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not revoke existing sessions")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not complete password update")
		return
	}

	clearAuthCookies(w, app.SecureCookies)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Password updated. Sign in again with your new password."})
}
