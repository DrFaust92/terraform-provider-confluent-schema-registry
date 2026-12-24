package schemaregistry

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/riferrei/srclient"
)

// registryError returns the error srclient produces for a response with the
// given status and body.
func registryError(t *testing.T, status int, body string) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	_, err := srclient.CreateSchemaRegistryClient(srv.URL).GetLatestSchema("subject-404")
	if err == nil {
		t.Fatal("expected an error")
	}
	return err
}

func TestRegistryErrorCode(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		body         string
		wantCode     int
		wantNotFound bool
		wantIncompat bool
	}{
		{"subject not found", 404, `{"error_code":40401,"message":"Subject 'subject-404' not found."}`, 40401, true, false},
		{"soft deleted", 404, `{"error_code":40404,"message":"Subject 'subject-404' was soft deleted."}`, 40404, true, false},
		{"non-JSON 404", 404, `not found`, 404, true, false},
		{"incompatible", 409, `{"error_code":409,"message":"Schema being registered is incompatible"}`, 409, false, true},
		{"incompatible (Confluent Platform 8)", 409, `{"error_code":40901,"message":"Schema being registered is incompatible"}`, 40901, false, true},
		{"invalid schema", 422, `{"error_code":42201,"message":"Invalid schema"}`, 42201, false, true},
		// The message mentions "404" but the error is a server error.
		{"server error naming the subject", 500, `{"error_code":50001,"message":"Error in the backend data store for subject-404"}`, 50001, false, false},
		{"non-JSON 500", 500, `oops`, 500, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := registryError(t, tt.status, tt.body)
			if got := registryErrorCode(err); got != tt.wantCode {
				t.Errorf("registryErrorCode() = %d, want %d (error: %v)", got, tt.wantCode, err)
			}
			if got := isNotFound(err); got != tt.wantNotFound {
				t.Errorf("isNotFound() = %t, want %t (error: %v)", got, tt.wantNotFound, err)
			}
			if got := isIncompatible(err); got != tt.wantIncompat {
				t.Errorf("isIncompatible() = %t, want %t (error: %v)", got, tt.wantIncompat, err)
			}
		})
	}
}

func TestRedactURL(t *testing.T) {
	tests := map[string]string{
		"https://registry.example.com":                  "https://registry.example.com",
		"https://user:secret@registry.example.com:8081": "https://user:xxxxx@registry.example.com:8081",
		"://bad": "<unparseable URL>",
	}
	for in, want := range tests {
		if got := redactURL(in); got != want {
			t.Errorf("redactURL(%q) = %q, want %q", in, got, want)
		}
	}
}
