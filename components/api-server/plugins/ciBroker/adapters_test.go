package ciBroker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// The Keycloak adapter parses an OAuth error answer, so the public-client
// retry of PLAT-CITT-02 sees invalid_client.
func TestKeycloakClientErrors(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Errorf("content type %q", r.Header.Get("Content-Type"))
			}
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":"invalid_client","error_description":"Invalid client or Invalid client credentials"}`)
		}))
		_, err := NewKeycloakClient(srv.URL, srv.Client()).Token(context.Background(), url.Values{"client_id": {"ci-federation"}})
		srv.Close()
		var oe *OAuthError
		if !errors.As(err, &oe) || oe.Status != status || oe.Code != "invalid_client" {
			t.Fatalf("status %d: err = %v", status, err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"abc","expires_in":300}`)
	}))
	defer srv.Close()
	tok, err := NewKeycloakClient(srv.URL, srv.Client()).Token(context.Background(), url.Values{})
	if err != nil || tok.AccessToken != "abc" || tok.ExpiresIn != 300 {
		t.Fatalf("token = %+v, err = %v", tok, err)
	}
}

// PLAT-PSA-25: the TokenRequest names the account ServiceAccount, the realm
// issuer as the only audience, and 600 seconds.
func TestTokenRequestClient(t *testing.T) {
	credential := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(credential, []byte("api-server-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotPath, gotAuth string
	var gotBody tokenRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"status":{"token":"sa-token"}}`)
	}))
	defer srv.Close()
	c := &tokenRequestClient{baseURL: srv.URL, tokenFile: credential, client: srv.Client()}
	tok, err := c.CreateToken(context.Background(), "hs-accounts", "hs-psa-abc", []string{"https://kc/realms/r"}, 600)
	if err != nil || tok != "sa-token" {
		t.Fatalf("token = %q, err = %v", tok, err)
	}
	if gotPath != "/api/v1/namespaces/hs-accounts/serviceaccounts/hs-psa-abc/token" || gotAuth != "Bearer api-server-token" {
		t.Fatalf("path %q auth %q", gotPath, gotAuth)
	}
	if len(gotBody.Spec.Audiences) != 1 || gotBody.Spec.Audiences[0] != "https://kc/realms/r" || gotBody.Spec.ExpirationSeconds != 600 {
		t.Fatalf("spec = %+v", gotBody.Spec)
	}

	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer forbidden.Close()
	c = &tokenRequestClient{baseURL: forbidden.URL, tokenFile: credential, client: forbidden.Client()}
	if _, err := c.CreateToken(context.Background(), "hs-accounts", "hs-psa-abc", nil, 600); err == nil {
		t.Fatal("a 403 answer returned a token")
	}
}

// PLAT-CITR-19: the Keycloak adapter never follows a redirect, so the form
// (the CI token and the client assertion) is never sent to the target. The
// redirect answer is a failed request.
func TestKeycloakClientDoesNotFollowRedirects(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		targetHits := 0
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			targetHits++
			_, _ = io.WriteString(w, `{"access_token":"abc","expires_in":60}`)
		}))
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, status)
		}))
		_, err := NewKeycloakClient(srv.URL, srv.Client()).Token(context.Background(), url.Values{"subject_token": {"ci-token"}})
		srv.Close()
		target.Close()
		if err == nil {
			t.Fatalf("status %d: a redirect answer was accepted", status)
		}
		if targetHits != 0 {
			t.Fatalf("status %d: the redirect target got %d requests", status, targetHits)
		}
	}
}
