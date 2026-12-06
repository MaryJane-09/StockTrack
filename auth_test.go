package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
