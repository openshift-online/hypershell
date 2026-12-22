package keycloak

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestApplicationScopes(t *testing.T) {
	var reads, writes int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /admin/realms/test/client-scopes":
			reads++
			_, _ = w.Write([]byte(`[{"id":"p","name":"profile","protocol":"openid-connect"},{"id":"e","name":"email","protocol":"openid-connect"}]`))
		case "PUT /admin/realms/test/clients/owned/default-client-scopes/e":
			writes++
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	c := NewAppsClient(srv.URL, "test", "", "", srv.Client())
	c.token, c.tokenExpiry = "test", time.Now().Add(time.Minute)
	if err := c.ensureAppScopes(t.Context(), "owned", []string{"profile", "basic", "custom"}); err != nil {
		t.Fatal(err)
	}
	if err := c.ensureAppScopes(t.Context(), "owned", []string{"profile", "basic", "email"}); err != nil {
		t.Fatal(err)
	}
	if reads != 1 || writes != 1 {
		t.Fatalf("scope reads=%d writes=%d", reads, writes)
	}
	if err := c.ensureAppScopes(t.Context(), "owned", []string{"profile", "email"}); err == nil {
		t.Fatal("accepted missing basic scope")
	}
}
