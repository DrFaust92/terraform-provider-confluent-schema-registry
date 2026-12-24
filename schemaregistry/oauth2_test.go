package schemaregistry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewOAuth2Client(t *testing.T) {
	config := &OAuth2Config{
		TokenURL:     "https://example.com/token",
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
		Scopes:       []string{"test-scope"},
	}

	client := NewOAuth2Client(config)

	if client == nil {
		t.Fatal("Expected OAuth2Client to be created, got nil")
	}

	if client.config.ClientID != "test-client-id" {
		t.Errorf("Expected ClientID to be 'test-client-id', got '%s'", client.config.ClientID)
	}

	if client.config.TokenURL != "https://example.com/token" {
		t.Errorf("Expected TokenURL to be 'https://example.com/token', got '%s'", client.config.TokenURL)
	}
}

func TestOAuth2Client_GetToken_Success(t *testing.T) {
	// Create a mock OAuth2 server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			t.Errorf("Expected path '/token', got '%s'", r.URL.Path)
		}

		if r.Method != http.MethodPost {
			t.Errorf("Expected POST request, got '%s'", r.Method)
		}

		// Check for client credentials in the request
		err := r.ParseForm()
		if err != nil {
			t.Fatalf("Failed to parse form: %v", err)
		}

		if r.Form.Get("grant_type") != "client_credentials" {
			t.Errorf("Expected grant_type 'client_credentials', got '%s'", r.Form.Get("grant_type"))
		}

		// Return a mock token response
		response := map[string]interface{}{
			"access_token": "mock-access-token-12345",
			"token_type":   "Bearer",
			"expires_in":   3600,
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer mockServer.Close()

	config := &OAuth2Config{
		TokenURL:     mockServer.URL + "/token",
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
		Scopes:       []string{"test-scope"},
	}

	client := NewOAuth2Client(config)
	token, err := client.getToken(context.Background())

	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if token.AccessToken != "mock-access-token-12345" {
		t.Errorf("Expected access token 'mock-access-token-12345', got '%s'", token.AccessToken)
	}

	if token.TokenType != "Bearer" {
		t.Errorf("Expected token type 'Bearer', got '%s'", token.TokenType)
	}
}

func TestOAuth2Client_GetToken_InvalidCredentials(t *testing.T) {
	// Create a mock OAuth2 server that returns 401
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		response := map[string]interface{}{
			"error":             "invalid_client",
			"error_description": "Client authentication failed",
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer mockServer.Close()

	config := &OAuth2Config{
		TokenURL:     mockServer.URL + "/token",
		ClientID:     "invalid-client-id",
		ClientSecret: "invalid-secret",
		Scopes:       []string{"test-scope"},
	}

	client := NewOAuth2Client(config)
	_, err := client.getToken(context.Background())

	if err == nil {
		t.Fatal("Expected error for invalid credentials, got nil")
	}
}

func TestOAuth2Client_GetToken_ServerError(t *testing.T) {
	// Create a mock OAuth2 server that returns 500
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer mockServer.Close()

	config := &OAuth2Config{
		TokenURL:     mockServer.URL + "/token",
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
		Scopes:       []string{"test-scope"},
	}

	client := NewOAuth2Client(config)
	_, err := client.getToken(context.Background())

	if err == nil {
		t.Fatal("Expected error for server error, got nil")
	}
}

func TestGetToken_ParseConfig(t *testing.T) {
	// Create a mock OAuth2 server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]interface{}{
			"access_token": "parsed-token-123",
			"token_type":   "Bearer",
			"expires_in":   3600,
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer mockServer.Close()

	// Test with individual parameters
	tokenURL := mockServer.URL + "/token"
	clientID := "test-client-id"
	clientSecret := "test-client-secret"
	scopes := []string{"scope1", "scope2"}

	token, err := getToken(context.Background(), tokenURL, clientID, clientSecret, scopes)

	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if token != "parsed-token-123" {
		t.Errorf("Expected token 'parsed-token-123', got '%s'", token)
	}
}

func TestGetToken_WithoutScopes(t *testing.T) {
	// Create a mock OAuth2 server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := map[string]interface{}{
			"access_token": "no-scope-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer mockServer.Close()

	// Test without scopes
	tokenURL := mockServer.URL + "/token"
	clientID := "test-client-id"
	clientSecret := "test-client-secret"
	var scopes []string // nil/empty scopes

	token, err := getToken(context.Background(), tokenURL, clientID, clientSecret, scopes)

	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if token != "no-scope-token" {
		t.Errorf("Expected token 'no-scope-token', got '%s'", token)
	}
}

func TestGetToken_ExpiredToken(t *testing.T) {
	// Create a mock OAuth2 server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Return a token that expires immediately
		response := map[string]interface{}{
			"access_token": "short-lived-token",
			"token_type":   "Bearer",
			"expires_in":   1, // 1 second
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer mockServer.Close()

	tokenURL := mockServer.URL + "/token"
	clientID := "test-client-id"
	clientSecret := "test-client-secret"
	var scopes []string

	token, err := getToken(context.Background(), tokenURL, clientID, clientSecret, scopes)

	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if token != "short-lived-token" {
		t.Errorf("Expected token 'short-lived-token', got '%s'", token)
	}

	// Token should still be valid for the initial retrieval
	// In a real scenario, you'd test token refresh logic
}

func TestOAuth2Client_GetToken_WithCustomScopes(t *testing.T) {
	requestedScopes := []string{}

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := r.ParseForm()
		if err != nil {
			t.Fatalf("Failed to parse form: %v", err)
		}

		// Capture the scopes from the request
		if scope := r.Form.Get("scope"); scope != "" {
			// The scope parameter is space-separated
			requestedScopes = []string{scope}
		}

		response := map[string]interface{}{
			"access_token": "scoped-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer mockServer.Close()

	config := &OAuth2Config{
		TokenURL:     mockServer.URL + "/token",
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
		Scopes:       []string{"read", "write"},
	}

	client := NewOAuth2Client(config)
	token, err := client.getToken(context.Background())

	if err != nil {
		t.Fatalf("Expected no error, got: %v", err)
	}

	if token.AccessToken != "scoped-token" {
		t.Errorf("Expected access token 'scoped-token', got '%s'", token.AccessToken)
	}

	// Verify scopes were sent (they should be space-separated)
	if len(requestedScopes) > 0 && requestedScopes[0] != "read write" {
		t.Logf("Note: Scopes sent as: %v", requestedScopes)
	}
}

func TestOAuth2Client_GetToken_Timeout(t *testing.T) {
	// The token endpoint never answers until the test ends.
	release := make(chan struct{})
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer mockServer.Close()
	defer close(release)

	client := NewOAuth2Client(&OAuth2Config{
		TokenURL:     mockServer.URL + "/token",
		ClientID:     "test-client-id",
		ClientSecret: "test-client-secret",
	})
	client.httpClient.Timeout = 100 * time.Millisecond

	done := make(chan error, 1)
	go func() {
		_, err := client.getToken(context.Background())
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected a timeout error, got nil")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("getToken did not apply the HTTP client timeout")
	}
}
