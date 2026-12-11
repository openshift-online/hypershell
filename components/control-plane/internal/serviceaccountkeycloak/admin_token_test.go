package serviceaccountkeycloak

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// unansweredTokenKeycloak is a Keycloak whose token endpoint does not answer:
// each token request waits until its context ends (GTW-ACC-18 Verification).
func unansweredTokenKeycloak(t *testing.T) *httptest.Server {
	t.Helper()
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, "/protocol/openid-connect/token") {
			select {
			case <-request.Context().Done():
			case <-done:
			}
			return
		}
		writer.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(func() {
		close(done)
		server.Close()
	})
	return server
}

// Verifies: GTW-ACC-18
func TestAdminTokenRefreshEndsWithinItsBound(t *testing.T) {
	if adminTokenRefreshTimeout != 5*time.Second {
		t.Fatalf("adminTokenRefreshTimeout = %s, want 5s", adminTokenRefreshTimeout)
	}
	previous := adminTokenRefreshTimeout
	adminTokenRefreshTimeout = 200 * time.Millisecond
	defer func() { adminTokenRefreshTimeout = previous }()
	server := unansweredTokenKeycloak(t)
	client := NewClient(server.URL, "realm", "provisioner", "admin-secret")

	// Two calls share the refresh: the first refreshes, the second waits for
	// it. Neither waits longer than the refresh bound allows.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	started := time.Now()
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := client.GetManagedClient(context.Background(), "hs-bootstrap-gw", "gw", "bootstrap")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("calls ended after %s, want the 200ms refresh bound to end them", elapsed)
	}
	for err := range errs {
		if err == nil {
			t.Fatal("GetManagedClient() error = nil, want the authentication error")
		}
	}
}

// Verifies: GTW-ACC-18.02
func TestAdminTokenRefreshEndsAtTheIncomingDeadline(t *testing.T) {
	server := unansweredTokenKeycloak(t)
	client := NewClient(server.URL, "realm", "provisioner", "admin-secret")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := client.GetManagedClient(ctx, "hs-bootstrap-gw", "gw", "bootstrap"); err == nil {
		t.Fatal("GetManagedClient() error = nil, want the authentication error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("GetManagedClient() returned after %s, want it to end at the 200ms deadline", elapsed)
	}
}
