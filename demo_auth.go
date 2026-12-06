package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

func demoAuthMiddleware(username, password string, next http.Handler) http.Handler {
	expectedUsername := sha256.Sum256([]byte(username))
	expectedPassword := sha256.Sum256([]byte(password))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		suppliedUsername, suppliedPassword, ok := r.BasicAuth()
		if !ok {
			requireDemoAuthentication(w)
			return
		}

		actualUsername := sha256.Sum256([]byte(suppliedUsername))
		actualPassword := sha256.Sum256([]byte(suppliedPassword))

		usernameMatches := subtle.ConstantTimeCompare(actualUsername[:], expectedUsername[:])
		passwordMatches := subtle.ConstantTimeCompare(actualPassword[:], expectedPassword[:])
		if usernameMatches != 1 || passwordMatches != 1 {
			requireDemoAuthentication(w)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func requireDemoAuthentication(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Stockra Demo"`)
	http.Error(w, "Authentication required", http.StatusUnauthorized)
}
