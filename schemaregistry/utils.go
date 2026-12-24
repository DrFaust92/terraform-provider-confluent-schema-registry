package schemaregistry

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/riferrei/srclient"
)

const IDSeparator = "___"

func formatSchemaVersionID(subject string) string {
	return subject
}

func extractSchemaVersionID(id string) string {
	return id
}

// errorDetail returns err's message, with a hint when Schema Registry
// rejected the request for missing SNI (Confluent Platform 8.0+, Jetty 12).
func errorDetail(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "Invalid SNI") {
		msg += "\n\nConfluent Platform 8.0+ Schema Registry requires TLS SNI on every request. " +
			"Go only sends SNI when schema_registry_url uses a hostname, not an IP address: " +
			"use the registry's DNS name, or set sni.host.check.enabled=false on the registry."
	}
	return msg
}

// Schema Registry error codes the provider acts on.
const (
	errCodeSubjectSoftDeleted = 40404 // subject was soft-deleted
	errCodeIncompatible       = 409   // schema is incompatible (Confluent Platform 8 sends 40901)
	errCodeInvalidSchema      = 42201 // schema is invalid
)

// registryErrorCode returns the error_code from a Schema Registry error
// response, or the HTTP status when the response had no JSON body, or 0.
func registryErrorCode(err error) int {
	var srErr srclient.Error
	if errors.As(err, &srErr) && srErr.Code != 0 {
		return srErr.Code
	}
	// srclient returns resp.Status ("404 Not Found") for non-JSON bodies.
	if code, _, ok := strings.Cut(err.Error(), " "); ok {
		if n, convErr := strconv.Atoi(code); convErr == nil && n >= 100 && n <= 599 {
			return n
		}
	}
	return 0
}

// isIncompatible reports whether err rejects a schema as incompatible (HTTP
// 409 or any 409xx error code) or invalid (42201).
func isIncompatible(err error) bool {
	code := registryErrorCode(err)
	return code == errCodeIncompatible || code/100 == errCodeIncompatible || code == errCodeInvalidSchema
}

// isNotFound reports whether err is a Schema Registry "not found" error
// (HTTP 404 or any 404xx error code).
func isNotFound(err error) bool {
	code := registryErrorCode(err)
	return code == http.StatusNotFound || code/100 == http.StatusNotFound
}

// redactURL returns rawURL with any password replaced, for logs and
// diagnostics. A URL that does not parse is replaced entirely.
func redactURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "<unparseable URL>"
	}
	return u.Redacted()
}
