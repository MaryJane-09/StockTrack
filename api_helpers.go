package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
)

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func isValidUUID(value string) bool {
	return uuidPattern.MatchString(value)
}

func stockStatus(available int) string {
	switch {
	case available <= 0:
		return "out_of_stock"
	case available <= 3:
		return "low_stock"
	default:
		return "in_stock"
	}
}

func canBorrow(available, requested int) bool {
	return requested > 0 && requested <= available && available-requested >= 3
}

func canReturn(outstanding, returned int) bool {
	return returned > 0 && returned <= outstanding
}

func canRemoveDamaged(available, damaged int) bool {
	return damaged > 0 && damaged <= available
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		return err
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return errors.New("request body must contain exactly one JSON value")
		}
		return err
	}

	return nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
	})
}
