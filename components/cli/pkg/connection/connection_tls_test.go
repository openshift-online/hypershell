package connection

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Verifies: SEC-STD-05.02
func TestDefaultClientRejectsUntrustedCertificate(t *testing.T) {
	var reached atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	conn := New(newDefaultHTTPClient(false), newStaticTokenProvider("secret-token"), server.URL)
	defer conn.Close()

	resp, err := conn.Get("/api/hypershell/v1/gateways", nil)
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected a TLS verification error for a self-signed server certificate")
	}
	if reached.Load() {
		t.Fatal("the request reached the server, so credentials were sent to an untrusted server")
	}
}

// The insecure option is the only way to turn verification off.
func TestInsecureClientAcceptsUntrustedCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	conn := New(newDefaultHTTPClient(true), newStaticTokenProvider("secret-token"), server.URL)
	defer conn.Close()

	resp, err := conn.Get("/api/hypershell/v1/gateways", nil)
	if err != nil {
		t.Fatalf("insecure client: %v", err)
	}
	resp.Body.Close()
}
