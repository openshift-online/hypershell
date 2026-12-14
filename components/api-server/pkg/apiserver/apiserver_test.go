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
	"strings"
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

// SEC-AUD-01, SEC-RBAC-11: the exact broker route goes through the framework
// audit hook. A refused broker request (403) is recorded as one failure event
// with the method, path, status and source, and with no token from the body,
// header or response. A request that succeeds is not recorded, as for any
// other request that never reaches authorization.
//
// Verifies: SEC-RBAC-11.02
func TestExactRouteRefusalIsAudited(t *testing.T) {
	trex.Init(trex.Config{ServiceName: "hypershell", BasePath: "/api/hypershell/v1"})
	cfg := config.NewApplicationConfig()
	cfg.Auth.EnableJWT = true
	cfg.Auth.JwkCertFile = writeJWKSet(t)
	cfg.Auth.JwkCertURLs = nil
	cfg.Auth.JWTIssuer = "https://keycloak.test/realms/hypershell"
	cfg.Server.ACLFile = ""
	recorder := audit.NewMemoryRecorder()
	env := &environments.Env{Config: cfg, Audit: audit.New(config.NewAuditConfig(), recorder)}

	const secret = "eyJhbGciOiJSUzI1NiJ9.c2VjcmV0LWNpLXRva2Vu.c2lnbmF0dXJl"
	status := http.StatusForbidden
	broker := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"access_token":"` + secret + `"}`))
	})
	handler, err := NewHandler(env, []byte(`{}`), ExactRoute{Method: http.MethodPost, Path: brokerPath, Handler: broker})
	if err != nil {
		t.Fatal(err)
	}

	send := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, brokerPath+"?q="+secret,
			strings.NewReader(`{"subject_token":"`+secret+`"}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.RemoteAddr = "192.0.2.10:4711"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := send(); rec.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", rec.Code)
	}
	events := recorder.Events()
	if len(events) != 1 {
		t.Fatalf("got %d audit events for a refused broker request, want 1: %+v", len(events), events)
	}
	e := events[0]
	if e.Outcome != audit.OutcomeFailure || e.Action != "create" {
		t.Errorf("outcome %q action %q, want failure/create", e.Outcome, e.Action)
	}
	if e.HTTP.Method != http.MethodPost || e.HTTP.Path != brokerPath || e.HTTP.Status != http.StatusForbidden {
		t.Errorf("HTTP info %+v, want POST %s 403", e.HTTP, brokerPath)
	}
	if e.Source.IP != "192.0.2.10" {
		t.Errorf("source IP %q, want 192.0.2.10", e.Source.IP)
	}
	line, err := audit.MarshalLine(e)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(line), secret) || strings.Contains(string(line), "c2VjcmV0") {
		t.Errorf("the audit event carries the token: %s", line)
	}

	recorder.Reset()
	status = http.StatusOK
	if rec := send(); rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	if n := len(recorder.Events()); n != 0 {
		t.Errorf("got %d audit events for a successful broker request, want 0", n)
	}
}
