package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDemoAuthMiddleware(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := demoAuthMiddleware("demo-user", "demo-password", next)

	tests := []struct {
		name       string
		username   string
		password   string
		setAuth    bool
		wantStatus int
	}{
		{
			name:       "missing credentials",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "incorrect password",
			username:   "demo-user",
			password:   "wrong-password",
			setAuth:    true,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "incorrect username",
			username:   "other-user",
			password:   "demo-password",
			setAuth:    true,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "valid credentials",
			username:   "demo-user",
			password:   "demo-password",
			setAuth:    true,
			wantStatus: http.StatusNoContent,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/", nil)
			if test.setAuth {
				request.SetBasicAuth(test.username, test.password)
			}
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
			if test.wantStatus == http.StatusUnauthorized &&
				response.Header().Get("WWW-Authenticate") == "" {
				t.Error("unauthorized response is missing the WWW-Authenticate challenge")
			}
		})
	}
}
