package ciBroker

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With none of the broker settings, Setup succeeds without a database or a
// Kubernetes client, and the handler answers 503 ci_broker_unavailable to
// every request before it reads the body.
// Verifies: PLAT-CITR-19.05
func TestSetupWithNoSettings(t *testing.T) {
	for _, name := range []string{EnvClientID, EnvAssertionTokenFile, EnvAccountNamespace, EnvTelemetryRepositories, EnvPublicClient} {
		t.Setenv(name, "")
	}
	configMu.Lock()
	previous := configured
	configured = nil
	configMu.Unlock()
	t.Cleanup(func() {
		configMu.Lock()
		configured = previous
		configMu.Unlock()
	})

	handler, err := Setup(t.Context(), nil)
	if err != nil {
		t.Fatalf("Setup with no settings: %v", err)
	}
	h, ok := handler.(*Handler)
	if !ok || h.Broker != nil {
		t.Fatalf("handler = %#v, want a disabled broker handler", handler)
	}
	for _, body := range []string{`{}`, `not json`, `{"provider":"github-actions","subject_token":"x","audience":"hypershell-api"}`} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body)))
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "ci_broker_unavailable") {
			t.Fatalf("body %q: status %d %s, want 503 ci_broker_unavailable", body, rec.Code, rec.Body.String())
		}
	}
}
