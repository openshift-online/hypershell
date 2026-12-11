package serviceaccountkeycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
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

// Verifies: GTW-ACC-18.03
func TestAdminTokenRefreshIsLoggedWithoutTheToken(t *testing.T) {
	var logs bytes.Buffer
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo})))
	defer slog.SetDefault(prior)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, "/protocol/openid-connect/token") {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"access_token":"admin-access-token","expires_in":300}`))
			return
		}
		writer.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	client := NewClient(server.URL, "realm", "provisioner", "admin-secret")

	for range 2 {
		token, err := client.ensureAdminToken(context.Background())
		if err != nil || token != "admin-access-token" {
			t.Fatalf("ensureAdminToken() = %q, %v", token, err)
		}
	}

	var refreshes []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line %q is not JSON: %v", line, err)
		}
		if record["msg"] == "Keycloak administrator token refresh" {
			refreshes = append(refreshes, record)
		}
	}
	if len(refreshes) != 1 {
		t.Fatalf("refresh records = %d, want 1: the second call reuses the token:\n%s", len(refreshes), logs.String())
	}
	record := refreshes[0]
	if record["level"] != "INFO" || record["outcome"] != "ok" {
		t.Fatalf("refresh record = %v, want an INFO record with outcome ok", record)
	}
	for _, key := range []string{"wait_ms", "refresh_ms"} {
		if value, ok := record[key].(float64); !ok || value < 0 {
			t.Fatalf("refresh record %s = %v, want a duration", key, record[key])
		}
	}
	for _, secret := range []string{"admin-access-token", "admin-secret"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("the logs contain %q:\n%s", secret, logs.String())
		}
	}
}

// Verifies: GTW-ACC-18.03
func TestAdminTokenLockWaitIsLoggedWhenTheDeadlineEndsIt(t *testing.T) {
	var logs bytes.Buffer
	prior := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo})))
	defer slog.SetDefault(prior)
	// The lock wait ends before any Keycloak request, so the server is never called.
	client := NewClient("https://keycloak.invalid", "realm", "provisioner", "admin-secret")
	// Another call holds the token lock while it refreshes the token.
	if err := client.mu.Lock(context.Background()); err != nil {
		t.Fatalf("take the token lock: %v", err)
	}
	defer client.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := client.ensureAdminToken(ctx); err == nil {
		t.Fatal("ensureAdminToken() error = nil, want the deadline error")
	}

	var record map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(logs.String())), &record); err != nil {
		t.Fatalf("log %q is not one JSON record: %v", logs.String(), err)
	}
	if record["msg"] != "Keycloak administrator token wait ended" || record["level"] != "INFO" || record["outcome"] != "deadline_exceeded" {
		t.Fatalf("record = %v, want an INFO token wait record with outcome deadline_exceeded", record)
	}
	if wait, ok := record["wait_ms"].(float64); !ok || wait < 50 {
		t.Fatalf("wait_ms = %v, want the time spent waiting for the lock", record["wait_ms"])
	}
}
