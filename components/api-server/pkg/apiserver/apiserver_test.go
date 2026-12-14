package apiserver

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/audit"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/trex"
)

const brokerPath = "/api/hypershell/v1/ci/token"

func writeJWKSet(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": "k1", "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "jwks.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// SEC-RBAC-11.01: with JWT validation on, only POST on the exact raw broker
// path reaches the broker without a bearer token. Every other request,
// including another method, a longer path, a dot segment, a trailing slash,
// and an encoded byte, gets 401 from the normal authentication.
//
// Verifies: SEC-RBAC-11.01
func TestOnlyTheExactBrokerRouteSkipsAuthentication(t *testing.T) {
	trex.Init(trex.Config{ServiceName: "hypershell", BasePath: "/api/hypershell/v1"})
	cfg := config.NewApplicationConfig()
	cfg.Auth.EnableJWT = true
	cfg.Auth.JwkCertFile = writeJWKSet(t)
	cfg.Auth.JwkCertURLs = nil
	cfg.Auth.JWTIssuer = "https://keycloak.test/realms/hypershell"
	cfg.Server.ACLFile = ""
	env := &environments.Env{Config: cfg, Audit: audit.New(nil, nil)}

	reached := 0
	broker := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached++
		w.WriteHeader(http.StatusTeapot)
	})
	handler, err := NewHandler(env, []byte(`{}`), ExactRoute{Method: http.MethodPost, Path: brokerPath, Handler: broker})
	if err != nil {
		t.Fatal(err)
	}

	for _, target := range []string{brokerPath, brokerPath + "?x=1"} {
		reached = 0
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, target, nil))
		if rec.Code != http.StatusTeapot || reached != 1 {
			t.Fatalf("POST %s: status %d, reached %d; want the broker", target, rec.Code, reached)
		}
	}

	for _, c := range []struct{ method, target string }{
		{http.MethodPost, brokerPath + "/x"},
		{http.MethodPost, "/api/hypershell/v1/ci/tokens"},
		{http.MethodPost, brokerPath + "/../x"},
		{http.MethodGet, brokerPath},
		{http.MethodPut, brokerPath},
		{http.MethodPost, brokerPath + "/"},
		{http.MethodPost, "/api/hypershell/v1/ci/%74oken"},
		{http.MethodPost, "//api/hypershell/v1/ci/token"},
		{http.MethodPost, "/api/hypershell/v1/ci/./token"},
	} {
		reached = 0
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(c.method, c.target, nil))
		if reached != 0 {
			t.Errorf("%s %s reached the broker", c.method, c.target)
		}
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: status %d, want 401", c.method, c.target, rec.Code)
		}
	}
}

func TestExactRouteMatches(t *testing.T) {
	route := ExactRoute{Method: http.MethodPost, Path: brokerPath}
	for target, want := range map[string]bool{
		brokerPath:                    true,
		brokerPath + "?a=b":           true,
		brokerPath + "/":              false,
		brokerPath + "x":              false,
		"/API/hypershell/v1/ci/token": false,
	} {
		if got := route.Matches(httptest.NewRequest(http.MethodPost, target, nil)); got != want {
			t.Errorf("%s: matches = %v, want %v", target, got, want)
		}
	}
	r := httptest.NewRequest(http.MethodPost, brokerPath, nil)
	r.RequestURI = ""
	if route.Matches(r) {
		t.Error("a request with no raw request URI matched")
	}
}
