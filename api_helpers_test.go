package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStockStatus(t *testing.T) {
	tests := []struct {
		available int
		want      string
	}{
		{available: 0, want: "out_of_stock"},
		{available: 1, want: "low_stock"},
		{available: 3, want: "low_stock"},
		{available: 4, want: "in_stock"},
	}

	for _, test := range tests {
		if got := stockStatus(test.available); got != test.want {
			t.Errorf("stockStatus(%d) = %q, want %q", test.available, got, test.want)
		}
	}
}

func TestIsValidUUID(t *testing.T) {
	valid := "1c6c122b-6ea3-4bb5-8c58-54e310bfd2e2"
	invalid := []string{"", "not-a-uuid", "1c6c122b-6ea3-4bb5-8c58-54e310bfd2e", "1c6c122b6ea34bb58c5854e310bfd2e2"}

	if !isValidUUID(valid) {
		t.Fatalf("expected %q to be valid", valid)
	}
	for _, value := range invalid {
		if isValidUUID(value) {
			t.Errorf("expected %q to be invalid", value)
		}
	}
}

func TestBorrowReturnAndDamageRules(t *testing.T) {
	if !canBorrow(10, 7) {
		t.Error("borrowing 7 from 10 should leave the required 3 units")
	}
	if canBorrow(10, 8) {
		t.Error("borrowing 8 from 10 should be rejected because only 2 would remain")
	}
	if canBorrow(3, 1) {
		t.Error("borrowing from 3 should be rejected because the reserve would be broken")
	}
	if canBorrow(10, 0) || canBorrow(10, -1) {
		t.Error("non-positive borrow quantities should be rejected")
	}

	if !canReturn(3, 2) || canReturn(1, 2) || canReturn(3, 0) {
		t.Error("return validation did not enforce the outstanding quantity")
	}

	if !canRemoveDamaged(5, 5) || canRemoveDamaged(5, 6) || canRemoveDamaged(5, 0) {
		t.Error("damaged stock validation did not enforce available quantity")
	}
}

func TestDecodeJSONBody(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{name: "valid object", body: `{"name":"Laptop"}`},
		{name: "unknown field", body: `{"name":"Laptop","extra":true}`, wantErr: true},
		{name: "multiple JSON values", body: `{"name":"Laptop"} {"name":"Tablet"}`, wantErr: true},
		{name: "invalid JSON", body: `{"name":`, wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/", strings.NewReader(test.body))
			response := httptest.NewRecorder()
			var got payload

			err := decodeJSONBody(response, request, &got)
			if (err != nil) != test.wantErr {
				t.Fatalf("decodeJSONBody() error = %v, wantErr %v", err, test.wantErr)
			}
			if err == nil && got.Name != "Laptop" {
				t.Errorf("decoded name = %q, want Laptop", got.Name)
			}
		})
	}
}
