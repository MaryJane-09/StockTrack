package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)
func TestPasswordHashing(t *testing.T) {
	password := "a-strong-demo-password"

	firstHash, err := hashPassword(password)
	if err != nil {
		t.Fatalf("hashPassword() error = %v", err)
	}
	secondHash, err := hashPassword(password)
	if err != nil {
		t.Fatalf("hashPassword() second call error = %v", err)
	}

	if firstHash == password {
		t.Fatal("password hash must not contain the plain-text password")
	}
	if firstHash == secondHash {
		t.Fatal("separate password hashes should use different random salts")
	}
	if !verifyPassword(password, firstHash) {
		t.Fatal("verifyPassword() rejected the correct password")
	}
	if verifyPassword("a-different-password", firstHash) {
		t.Fatal("verifyPassword() accepted an incorrect password")
	}
	if verifyPassword(password, "invalid-hash") {
		t.Fatal("verifyPassword() accepted a malformed hash")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := validatePassword("short"); err == nil {
		t.Fatal("expected short password to be rejected")
	}
	if err := validatePassword(strings.Repeat("a", maxPasswordLength+1)); err == nil {
		t.Fatal("expected overlong password to be rejected")
	}
	if err := validatePassword("a-valid-long-password"); err != nil {
		t.Fatalf("expected valid password to pass, got %v", err)
	}
}

func TestNormalizeEmail(t *testing.T) {
	got, err := normalizeEmail("  PERSON@Example.COM ")
	if err != nil {
		t.Fatalf("normalizeEmail() error = %v", err)
	}
	if got != "person@example.com" {
		t.Fatalf("normalizeEmail() = %q, want lower-case trimmed email", got)
	}
	if _, err := normalizeEmail("not-an-email"); err == nil {
		t.Fatal("expected malformed email to be rejected")
	}
}

func TestValidCSRFToken(t *testing.T) {
	token, err := generateOpaqueToken()
	if err != nil {
		t.Fatalf("generateOpaqueToken() error = %v", err)
	}
	hash := tokenHash(token)

	if !validCSRFToken(token, token, hash[:]) {
		t.Fatal("valid CSRF token was rejected")
	}
	if validCSRFToken(token, "different-token", hash[:]) {
		t.Fatal("mismatched CSRF header was accepted")
	}
	if validCSRFToken(token, token, make([]byte, 32)) {
		t.Fatal("CSRF token with a different stored hash was accepted")
	}
	if validCSRFToken("invalid", "invalid", hash[:]) {
		t.Fatal("malformed CSRF token was accepted")
	}
}

func TestAdminOnly(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	app := &App{}

	tests := []struct {
		name       string
		role       string
		withUser   bool
		wantStatus int
	}{
		{name: "missing user", wantStatus: http.StatusUnauthorized},
		{name: "staff user", role: "staff", withUser: true, wantStatus: http.StatusForbidden},
		{name: "admin user", role: "admin", withUser: true, wantStatus: http.StatusNoContent},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/items", nil)
			if test.withUser {
				session := authSession{User: authUser{ID: "user-id", Role: test.role}}
				request = request.WithContext(
					context.WithValue(request.Context(), authContextKey{}, session),
				)
			}
			response := httptest.NewRecorder()

			app.adminOnly(next).ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
		})
	}
}

func TestCookieSettings(t *testing.T) {
	response := httptest.NewRecorder()
	setAuthCookies(response, "session-token", "csrf-token", true)

	cookies := response.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("got %d cookies, want 2", len(cookies))
	}
	for _, cookie := range cookies {
		if !cookie.Secure {
			t.Errorf("%s cookie should be Secure", cookie.Name)
		}
		if cookie.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s cookie should use SameSite=Lax", cookie.Name)
		}
		if cookie.Name == sessionCookieName && !cookie.HttpOnly {
			t.Error("session cookie must be HttpOnly")
		}
		if cookie.Name == csrfCookieName && cookie.HttpOnly {
			t.Error("CSRF cookie must be readable by the frontend")
		}
	}
}

func TestSameOriginRequest(t *testing.T) {
	tests := []struct {
		name       string
		origin     string
		fetchSite  string
		wantResult bool
	}{
		{name: "same HTTPS origin", origin: "https://stockra.example.com", wantResult: true},
		{name: "different host", origin: "https://attacker.example", wantResult: false},
		{name: "cross-site fetch metadata", fetchSite: "cross-site", wantResult: false},
		{name: "no origin for non-browser client", wantResult: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "https://stockra.example.com/auth/login", nil)
			request.Header.Set("X-Forwarded-Proto", "https")
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if test.fetchSite != "" {
				request.Header.Set("Sec-Fetch-Site", test.fetchSite)
			}
			if got := sameOriginRequest(request); got != test.wantResult {
				t.Fatalf("sameOriginRequest() = %v, want %v", got, test.wantResult)
			}
		})
	}
}

func TestRoutesRegisterWithoutPatternConflicts(t *testing.T) {
	app := &App{}
	handler := app.routes()
	if handler == nil {
		t.Fatal("routes() returned a nil handler")
	}
}

func TestRequestClientIP(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "https://stockra.example.com/auth/login", nil)
	request.RemoteAddr = "198.51.100.20:4567"
	request.Header.Set("X-Forwarded-For", "203.0.113.15, 198.51.100.20")

	if got := requestClientIP(request, false); got != "198.51.100.20" {
		t.Fatalf("without a trusted proxy, client IP = %q, want socket address", got)
	}
	if got := requestClientIP(request, true); got != "198.51.100.20" {
		t.Fatalf("spoofable X-Forwarded-For must not be trusted, got %q", got)
	}

	request.Header.Set("CF-Connecting-IP", "203.0.113.44")
	if got := requestClientIP(request, true); got != "203.0.113.44" {
		t.Fatalf("with a trusted Render proxy, client IP = %q, want CF-Connecting-IP", got)
	}
	if got := requestClientIP(request, false); got != "198.51.100.20" {
		t.Fatalf("without a trusted proxy, CF-Connecting-IP must be ignored, got %q", got)
	}

	request.Header.Set("CF-Connecting-IP", "not-an-ip")
	if got := requestClientIP(request, true); got != "198.51.100.20" {
		t.Fatalf("invalid CF-Connecting-IP should fall back to socket address, got %q", got)
	}
}

func newAuthRateLimitTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}

	ctx := context.Background()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to test PostgreSQL: %v", err)
	}

	schema := fmt.Sprintf("stockra_auth_test_%d", time.Now().UnixNano())
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		adminPool.Close()
		t.Fatalf("create isolated test schema: %v", err)
	}

	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("parse test database URL: %v", err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	testPool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("connect to isolated test schema: %v", err)
	}

	migration, err := os.ReadFile("migrations/003_auth.sql")
	if err != nil {
		testPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("read authentication migration: %v", err)
	}
	if _, err := testPool.Exec(ctx, string(migration)); err != nil {
		testPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
		t.Fatalf("apply authentication migration to test schema: %v", err)
	}

	t.Cleanup(func() {
		testPool.Close()
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		adminPool.Close()
	})
	return testPool
}

func TestReserveLoginAttemptLimitsConcurrentRequests(t *testing.T) {
	db := newAuthRateLimitTestDB(t)
	app := &App{DB: db}
	const requests = 100
	const ipLimit = loginIPAttemptLimit

	var wait sync.WaitGroup
	var mutex sync.Mutex
	allowed := 0
	limited := 0
	failures := make([]error, 0)

	for i := 0; i < requests; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			blocked, err := app.reserveLoginAttempt(
				context.Background(),
				fmt.Sprintf("staff-%d@example.test", index),
				"203.0.113.44",
			)
			mutex.Lock()
			defer mutex.Unlock()
			if err != nil {
				failures = append(failures, err)
			} else if blocked {
				limited++
			} else {
				allowed++
			}
		}(i)
	}
	wait.Wait()

	if len(failures) > 0 {
		t.Fatalf("reserveLoginAttempt() errors: %v", failures)
	}
	if allowed != ipLimit || limited != requests-ipLimit {
		t.Fatalf("concurrent reservations: allowed=%d limited=%d; want allowed=%d limited=%d",
			allowed, limited, ipLimit, requests-ipLimit)
	}
}

func TestReserveLoginAttemptLimitsEmailAndIPPair(t *testing.T) {
	db := newAuthRateLimitTestDB(t)
	app := &App{DB: db}

	for attempt := 1; attempt <= loginAttemptLimit+2; attempt++ {
		blocked, err := app.reserveLoginAttempt(
			context.Background(),
			"staff@example.test",
			"198.51.100.77",
		)
		if err != nil {
			t.Fatalf("attempt %d: reserveLoginAttempt() error = %v", attempt, err)
		}
		wantBlocked := attempt > loginAttemptLimit
		if blocked != wantBlocked {
			t.Fatalf("attempt %d: blocked=%v, want %v", attempt, blocked, wantBlocked)
		}
	}
}
