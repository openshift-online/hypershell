package ciBroker

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
)

const (
	testIssuer      = "https://token.actions.githubusercontent.com"
	testGLIssuer    = "https://gitlab.example.com"
	testAudience    = "hypershell"
	testRealm       = "https://keycloak.example.com/realms/hypershell"
	testNamespace   = "hypershell-ci-accounts"
	testAccountID   = "2AbCdEfGh"
	testAccountKC   = "hs-psa-2abcdefgh"
	testWorkflowRef = "acme/app/.github/workflows/ci.yml@refs/heads/main"
	saTokenValue    = "kubernetes-sa-token-value"
	assertionValue  = "api-server-projected-token"
)

var testNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

// accessToken is a JWT-shaped Keycloak access token with the given payload.
// The broker reads its claims without verifying it (PLAT-CITR-24).
func accessToken(payload string) string {
	return "e30." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".sig"
}

// issuedToken is the Keycloak access token of a successful exchange: it
// lives 180 seconds.
var issuedToken = accessToken(fmt.Sprintf(`{"iat":%d,"exp":%d}`, testNow.Unix(), testNow.Unix()+180))

// okToken is a successful Keycloak answer within the 180 second cap.
func okToken() TokenResponse {
	return TokenResponse{AccessToken: issuedToken, ExpiresIn: 180, HasExpiresIn: true}
}

// jtiSeq makes every test token unique, as a forge does (PLAT-CITR-24).
var jtiSeq atomic.Int64

func nextJTI() string { return fmt.Sprintf("jti-%d", jtiSeq.Add(1)) }

func sp(v string) *string { return &v }
func bp(v bool) *bool     { return &v }

// --- JWKS and token signing ---

type testKeys struct {
	key      *rsa.PrivateKey
	stranger *rsa.PrivateKey
	server   *httptest.Server
	mu       sync.Mutex
	fetches  int
}

var (
	keyOnce                   sync.Once
	sharedKey, sharedStranger *rsa.PrivateKey
	keyErr                    error
)

func newTestKeys(t *testing.T) *testKeys {
	t.Helper()
	keyOnce.Do(func() {
		if sharedKey, keyErr = rsa.GenerateKey(rand.Reader, 2048); keyErr != nil {
			return
		}
		sharedStranger, keyErr = rsa.GenerateKey(rand.Reader, 2048)
	})
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	k := &testKeys{key: sharedKey, stranger: sharedStranger}
	pub := k.key.PublicKey
	jwks := fmt.Sprintf(`{"keys":[{"kty":"RSA","kid":"k1","use":"sig","alg":"RS256","n":%q,"e":%q}]}`,
		base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()))
	k.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		k.mu.Lock()
		k.fetches++
		k.mu.Unlock()
		_, _ = io.WriteString(w, jwks)
	}))
	t.Cleanup(k.server.Close)
	return k
}

func (k *testKeys) sign(t *testing.T, claims jwt.MapClaims, kid string, key *rsa.PrivateKey) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func githubClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"iss": testIssuer, "aud": testAudience, "sub": "repo:acme/app:environment:prod",
		"exp": testNow.Add(5 * time.Minute).Unix(), "nbf": testNow.Add(-10 * time.Second).Unix(),
		"repository": "acme/app", "repository_id": "111", "repository_owner_id": "222",
		"environment": "prod", "job_workflow_ref": testWorkflowRef, "ref_protected": "true",
		"jti": nextJTI(), "event_name": "push",
	}
}

func gitlabClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"iss": testGLIssuer, "aud": testAudience, "sub": "project_path:grp/proj:ref_type:branch:ref:main",
		"exp":          testNow.Add(5 * time.Minute).Unix(),
		"project_path": "grp/proj", "project_id": "31", "namespace_id": "41",
		"jti": nextJTI(),
	}
}

// --- fakes ---

type fakeStore struct {
	providers map[string]*Provider
	trusts    []Trust
	accounts  map[string]*Account
	gateways  map[string]string // gateway ID -> Keycloak client ID
	roles     map[string]bool   // userID|gatewayID
	// citrustReads counts CITrusts calls.
	citrustReads atomic.Int32
}

func (f *fakeStore) ProviderByName(_ context.Context, name string) (*Provider, error) {
	p, ok := f.providers[name]
	if !ok {
		return nil, nil
	}
	cp := *p
	return &cp, nil
}

func (f *fakeStore) CITrusts(_ context.Context, providerID, gatewayID string) ([]Trust, error) {
	f.citrustReads.Add(1)
	var out []Trust
	for _, t := range f.trusts {
		if t.GatewayID == "" || (gatewayID != "" && t.GatewayID != gatewayID) {
			continue
		}
		if providerID == "" {
			continue
		}
		out = append(out, t)
	}
	// Trusts carry their provider in the ID prefix in this fake.
	filtered := out[:0]
	for _, t := range out {
		if strings.HasPrefix(t.ID, providerID+"/") {
			filtered = append(filtered, t)
		}
	}
	return filtered, nil
}

func (f *fakeStore) AccountByName(_ context.Context, name string) (*Account, error) {
	a, ok := f.accounts[name]
	if !ok {
		return nil, nil
	}
	cp := *a
	return &cp, nil
}

func (f *fakeStore) GatewayClientID(_ context.Context, id string) (string, bool, error) {
	clientID, ok := f.gateways[id]
	return clientID, ok, nil
}

// fakeUsedTokens is an in-memory single-use record (PLAT-CITR-24).
type fakeUsedTokens struct {
	mu         sync.Mutex
	rows       map[string]time.Time
	acceptErr  error
	releaseErr error
	releases   int
	// onAccept runs inside Accept with the context the broker passed;
	// acceptCtxErr is that context's error after onAccept returns.
	onAccept     func()
	acceptCtxErr error
	// now is the store's clock for Purge; nil is testNow.
	now func() time.Time
}

func newFakeUsedTokens() *fakeUsedTokens { return &fakeUsedTokens{rows: map[string]time.Time{}} }

func (f *fakeUsedTokens) Accept(ctx context.Context, providerID, jti string, exp time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onAccept != nil {
		f.onAccept()
		f.acceptCtxErr = ctx.Err()
	}
	if f.acceptErr != nil {
		return false, f.acceptErr
	}
	key := providerID + "|" + jti
	if _, ok := f.rows[key]; ok {
		return true, nil
	}
	f.rows[key] = exp
	return false, nil
}

func (f *fakeUsedTokens) Release(_ context.Context, providerID, jti string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases++
	if f.releaseErr != nil {
		return f.releaseErr
	}
	delete(f.rows, providerID+"|"+jti)
	return nil
}

func (f *fakeUsedTokens) Purge(_ context.Context, skew time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := testNow
	if f.now != nil {
		now = f.now()
	}
	cutoff := now.Add(-skew)
	var n int64
	for k, exp := range f.rows {
		if exp.Before(cutoff) {
			delete(f.rows, k)
			n++
		}
	}
	return n, nil
}

func (f *fakeUsedTokens) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rows)
}

// fakeRights is the namespace self-check result.
type fakeRights struct{ passing atomic.Bool }

func (f *fakeRights) Passing() bool { return f.passing.Load() }

func (f *fakeStore) UserHasGatewayRole(_ context.Context, userID, gatewayID string) (bool, error) {
	return f.roles[userID+"|"+gatewayID], nil
}

type fakeKeycloak struct {
	mu        sync.Mutex
	forms     []url.Values
	responses []func(form url.Values) (TokenResponse, error)
}

func (f *fakeKeycloak) Token(_ context.Context, form url.Values) (TokenResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forms = append(f.forms, form)
	i := len(f.forms) - 1
	if i < len(f.responses) {
		return f.responses[i](form)
	}
	return okToken(), nil
}

type tokenCall struct {
	Namespace  string
	Name       string
	Audiences  []string
	Expiration int64
}

type fakeTokenRequests struct {
	calls []tokenCall
	err   error
}

func (f *fakeTokenRequests) CreateToken(_ context.Context, ns, name string, aud []string, exp int64) (string, error) {
	f.calls = append(f.calls, tokenCall{ns, name, aud, exp})
	if f.err != nil {
		return "", f.err
	}
	return saTokenValue, nil
}

type recordingProbe struct{ facts []Fact }

func (r *recordingProbe) Decision(_ context.Context, f Fact) { r.facts = append(r.facts, f) }

// --- harness ---

type harness struct {
	t        *testing.T
	keys     *testKeys
	store    *fakeStore
	keycloak *fakeKeycloak
	k8s      *fakeTokenRequests
	used     *fakeUsedTokens
	rights   *fakeRights
	enforce  bool
	probe    *recordingProbe
	metrics  *MetricsProbe
	logs     *bytes.Buffer
	handler  *Handler
	broker   *Broker
	assert   string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	keys := newTestKeys(t)
	h := &harness{
		t: t, keys: keys, keycloak: &fakeKeycloak{}, k8s: &fakeTokenRequests{}, used: newFakeUsedTokens(),
		rights: &fakeRights{}, enforce: true, probe: &recordingProbe{}, logs: &bytes.Buffer{}, assert: assertionValue,
	}
	h.rights.passing.Store(true)
	ghRepo := &RepositoryRef{ID: "repo-gh", State: "Verified", ForgeRepositoryID: "111", ForgeOwnerID: "222"}
	glRepo := &RepositoryRef{ID: "repo-gl", State: "Verified", ForgeRepositoryID: "31", ForgeOwnerID: "41"}
	h.store = &fakeStore{
		providers: map[string]*Provider{
			"github-actions": {ID: "prov-gh", Name: "github-actions", Forge: "github", Issuer: testIssuer, JWKSURL: keys.server.URL, Audience: testAudience, IdpAlias: "github-actions"},
			"gitlab":         {ID: "prov-gl", Name: "gitlab", Forge: "gitlab", Issuer: testGLIssuer, JWKSURL: keys.server.URL, Audience: testAudience, IdpAlias: "gitlab"},
		},
		trusts: []Trust{
			{ID: "prov-gh/trust-1", GatewayID: "gw-1", Realized: true, Subject: cisubject.Subject{
				Repository: sp("acme/app"), Environment: sp("prod"), WorkflowRef: sp(testWorkflowRef), RefProtected: bp(true),
			}, Registered: ghRepo},
			{ID: "prov-gl/trust-gl", GatewayID: "gw-1", Realized: true, Subject: cisubject.Subject{ProjectPath: sp("grp/proj")},
				Registered: glRepo},
		},
		accounts: map[string]*Account{},
		gateways: map[string]string{"gw-1": "client-gw-1", "gw-2": "gw-2"},
		roles:    map[string]bool{"user-1|gw-1": true},
	}
	base := Account{
		ID: testAccountID, Name: "ci-bot", Status: "ready", Imported: true, IdentityReady: true,
		KeycloakClientID: testAccountKC, UserID: "user-1", RepositoryURL: "https://github.com/openshift-online/hypershell",
		Repository: ghRepo,
		Credentials: []Credential{
			{ID: "cred-1", CIProviderID: "prov-gh", Subject: h.store.trusts[0].Subject},
			{ID: "cred-gl", CIProviderID: "prov-gl", Subject: h.store.trusts[1].Subject},
		},
	}
	add := func(name string, mut func(a *Account)) {
		a := base
		a.Name = name
		mut(&a)
		h.store.accounts[name] = &a
	}
	add("ci-bot", func(*Account) {})
	add("gl-bot", func(a *Account) { a.Repository = glRepo })
	add("fleet-bot", func(a *Account) { a.Imported = false })
	add("disabled-bot", func(a *Account) { a.Disabled = true; a.Status = "disabled" })
	add("notready-bot", func(a *Account) { a.IdentityReady = false })
	add("outside-bot", func(a *Account) { a.RepositoryURL = "https://github.com/acme/app" })

	reg := prometheus.NewRegistry()
	metrics, err := NewMetricsProbe(reg)
	if err != nil {
		t.Fatal(err)
	}
	h.metrics = metrics
	h.broker = &Broker{
		Config: Config{
			ClientID: "ci-federation", AssertionTokenFile: "/var/run/secrets/tokens/keycloak",
			AccountNamespace: testNamespace, Issuer: testRealm, TokenEndpoint: testRealm + "/protocol/openid-connect/token",
			TelemetryRepositories: []string{"https://github.com/openshift-online/hypershell"},
		},
		Store:           h.store,
		Used:            h.used,
		Rights:          h.rights,
		Enforce:         func() bool { return h.enforce },
		Verifier:        NewVerifier(keys.server.Client(), func() time.Time { return testNow }),
		Keycloak:        h.keycloak,
		ServiceAccounts: h.k8s,
		ReadFile:        func(string) ([]byte, error) { return []byte(h.assert + "\n"), nil },
	}
	logger := slog.New(slog.NewJSONHandler(h.logs, nil))
	h.handler = &Handler{Broker: h.broker, Probe: FanOut{h.probe, LogProbe{Logger: logger}, metrics}, Logger: logger}
	return h
}

func (h *harness) token(claims jwt.MapClaims) string {
	return h.keys.sign(h.t, claims, "k1", h.keys.key)
}

func (h *harness) post(body any) *httptest.ResponseRecorder {
	h.t.Helper()
	var data []byte
	switch b := body.(type) {
	case string:
		data = []byte(b)
	default:
		var err error
		if data, err = json.Marshal(b); err != nil {
			h.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/hypershell/v1/ci/token", bytes.NewReader(data))
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func (h *harness) lastFact() Fact {
	h.t.Helper()
	if len(h.probe.facts) == 0 {
		h.t.Fatal("no decision fact")
	}
	return h.probe.facts[len(h.probe.facts)-1]
}

func (h *harness) counter(outcome, provider, path string) float64 {
	m := &dto.Metric{}
	if err := h.metrics.counter.WithLabelValues(outcome, provider, path).Write(m); err != nil {
		h.t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

func reqBody(provider, token, audience, account string) map[string]string {
	b := map[string]string{"provider": provider, "subject_token": token, "audience": audience}
	if account != "" {
		b["service_account"] = account
	}
	return b
}

// rejectedBody is the one 403 body of every denial (PLAT-CITR-17 step 3).
const rejectedBody = `{"kind":"Error","code":"ci_token_rejected","reason":"The CI token was rejected."}` + "\n"

// PLAT-CITR-23, PLAT-CITR-23.01, PLAT-CITR-17.02, PLAT-CITR-17.03,
// PLAT-CITR-17.05, PLAT-CITR-17.06, PLAT-PSA-25.04, PLAT-PSA-25.05,
// PLAT-CITR-06.01, PLAT-CITR-06.02, PLAT-DATA-25: every denial on both paths
// is the same 403 body with no Keycloak and no Kubernetes call.
func TestEveryDenialLooksTheSame(t *testing.T) {
	type tc struct {
		name     string
		provider string
		claims   func() jwt.MapClaims
		sign     func(h *harness, c jwt.MapClaims) string
		setup    func(h *harness)
		audience string
		account  string
		reason   string
	}
	mod := func(base func() jwt.MapClaims, k string, v any) func() jwt.MapClaims {
		return func() jwt.MapClaims {
			c := base()
			if v == nil {
				delete(c, k)
			} else {
				c[k] = v
			}
			return c
		}
	}
	subjectCases := []struct {
		name     string
		provider string
		claims   func() jwt.MapClaims
		sign     func(h *harness, c jwt.MapClaims) string
		setup    func(h *harness)
		reason   string
	}{
		{name: "wrong repository", claims: mod(githubClaims, "repository", "other/repo"), reason: reasonNoMatch},
		{name: "environment differs", claims: mod(githubClaims, "environment", "staging"), reason: reasonNoMatch},
		// Verifies: PLAT-CITR-23, PLAT-CITR-26.01
		{name: "environment claim missing for a subject that sets environment", claims: mod(githubClaims, "environment", nil), reason: reasonNoMatch},
		// Verifies: PLAT-CITR-23, PLAT-DATA-25.11
		{name: "event_name not in the events list", claims: githubClaims, setup: func(h *harness) {
			setGitHubSubject(h, func(s *cisubject.Subject) { s.Events = eventList("issues") })
		}, reason: reasonEventNotListed},
		{name: "default events refuse issues", claims: mod(githubClaims, "event_name", "issues"), reason: reasonEventNotListed},
		{name: "default events refuse issue_comment", claims: mod(githubClaims, "event_name", "issue_comment"), reason: reasonEventNotListed},
		{name: "default events refuse pull_request", claims: mod(githubClaims, "event_name", "pull_request"), reason: reasonEventNotListed},
		{name: "default events refuse workflow_run", claims: mod(githubClaims, "event_name", "workflow_run"), reason: reasonEventNotListed},
		{name: "event_name compares case-sensitively", claims: mod(githubClaims, "event_name", "Push"), reason: reasonEventNotListed},
		{name: "event_name not a string", claims: mod(githubClaims, "event_name", 7), reason: reasonEventNotListed},
		{name: "event_name missing, subject without events", claims: mod(githubClaims, "event_name", nil), reason: reasonEventNotListed},
		{name: "event_name missing, subject with events", claims: mod(githubClaims, "event_name", nil), setup: func(h *harness) {
			setGitHubSubject(h, func(s *cisubject.Subject) { s.Events = eventList("issues", "push") })
		}, reason: reasonEventNotListed},
		// A key other than the event rule fails: no_match, not event_not_listed.
		{name: "wrong repository and unlisted event", claims: func() jwt.MapClaims {
			c := githubClaims()
			c["repository"] = "other/repo"
			c["event_name"] = "issues"
			return c
		}, reason: reasonNoMatch},
		// PLAT-CITR-18: a denial of a fully matched subject wins over
		// event_not_listed of another subject.
		{name: "forge identity mismatch wins over event_not_listed", claims: mod(githubClaims, "repository_id", "999"), setup: func(h *harness) {
			second := h.store.trusts[0]
			second.ID = "prov-gh/trust-issues"
			second.Subject.Events = eventList("issues")
			h.store.trusts = append([]Trust{second}, h.store.trusts...)
			a := h.store.accounts["ci-bot"]
			a.Credentials = append([]Credential{{ID: "cred-issues", CIProviderID: "prov-gh", Subject: second.Subject}}, a.Credentials...)
		}, reason: reasonForgeIdentityMismatch},
		{name: "job_workflow_ref differs", claims: mod(githubClaims, "job_workflow_ref", "acme/app/.github/workflows/other.yml@refs/heads/main"), reason: reasonNoMatch},
		{name: "ref_protected not true", claims: mod(githubClaims, "ref_protected", "false"), reason: reasonNoMatch},
		{name: "repository_id differs (reused name)", claims: mod(githubClaims, "repository_id", "999"), reason: reasonForgeIdentityMismatch},
		{name: "repository_owner_id differs", claims: mod(githubClaims, "repository_owner_id", "998"), reason: reasonForgeIdentityMismatch},
		{name: "expired token", claims: mod(githubClaims, "exp", testNow.Add(-2*time.Minute).Unix()), reason: reasonExpired},
		{name: "not yet valid token", claims: mod(githubClaims, "nbf", testNow.Add(2*time.Minute).Unix()), reason: reasonExpired},
		{name: "wrong token audience", claims: mod(githubClaims, "aud", "sts.amazonaws.com"), reason: reasonAudience},
		{name: "wrong issuer", claims: mod(githubClaims, "iss", "https://evil.example.com"), reason: reasonIssuer},
		{name: "key not in JWKS", claims: githubClaims, sign: func(h *harness, c jwt.MapClaims) string {
			return h.keys.sign(h.t, c, "k1", h.keys.stranger)
		}, reason: reasonSignature},
		{name: "unknown key ID", claims: githubClaims, sign: func(h *harness, c jwt.MapClaims) string {
			return h.keys.sign(h.t, c, "k-unknown", h.keys.stranger)
		}, reason: reasonSignature},
		{name: "HMAC algorithm", claims: githubClaims, sign: func(h *harness, c jwt.MapClaims) string {
			tok := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
			tok.Header["kid"] = "k1"
			s, err := tok.SignedString([]byte("shared"))
			if err != nil {
				h.t.Fatal(err)
			}
			return s
		}, reason: reasonSignature},
		{name: "malformed token", claims: githubClaims, sign: func(*harness, jwt.MapClaims) string { return "not-a-jwt" }, reason: reasonMalformedToken},
		{name: "unknown provider", provider: "bitbucket", claims: githubClaims, reason: reasonUnknownProvider},
		{name: "gitlab project_id differs", provider: "gitlab", claims: mod(gitlabClaims, "project_id", "99"), reason: reasonForgeIdentityMismatch},
		{name: "gitlab namespace_id differs", provider: "gitlab", claims: mod(gitlabClaims, "namespace_id", "99"), reason: reasonForgeIdentityMismatch},
		{name: "gitlab Repository without a recorded forge identity", provider: "gitlab", claims: gitlabClaims, setup: func(h *harness) {
			bare := &RepositoryRef{ID: "repo-gl", State: "Verified"}
			h.store.trusts[1].Registered = bare
			h.store.accounts["gl-bot"].Repository = bare
		}, reason: reasonForgeIdentityMismatch},
		{name: "repository_id claim missing", claims: mod(githubClaims, "repository_id", nil), reason: reasonForgeIdentityMismatch},
		{name: "repository_id claim not decimal", claims: mod(githubClaims, "repository_id", "11a"), reason: reasonForgeIdentityMismatch},
		{name: "repository_owner_id claim missing", claims: mod(githubClaims, "repository_owner_id", nil), reason: reasonForgeIdentityMismatch},
		{name: "gitlab namespace_id claim missing", provider: "gitlab", claims: mod(gitlabClaims, "namespace_id", nil), reason: reasonForgeIdentityMismatch},
		{name: "Repository not Verified", claims: githubClaims, setup: func(h *harness) {
			pending := &RepositoryRef{ID: "repo-gh", State: "Pending", ForgeRepositoryID: "111", ForgeOwnerID: "222"}
			h.store.trusts[0].Registered = pending
			h.store.accounts["ci-bot"].Repository = pending
		}, reason: reasonRepositoryNotVerified},
		{name: "Repository Unverified", claims: githubClaims, setup: func(h *harness) {
			unverified := &RepositoryRef{ID: "repo-gh", State: "Unverified", ForgeRepositoryID: "111", ForgeOwnerID: "222"}
			h.store.trusts[0].Registered = unverified
			h.store.accounts["ci-bot"].Repository = unverified
		}, reason: reasonRepositoryNotVerified},
		{name: "no registered Repository", claims: githubClaims, setup: func(h *harness) {
			h.store.trusts[0].Registered = nil
			h.store.accounts["ci-bot"].Repository = nil
		}, reason: reasonRepositoryNotVerified},
		{name: "pull_request_target run", claims: mod(githubClaims, "event_name", "pull_request_target"), reason: reasonEventNotAllowed},
		{name: "jti missing", claims: mod(githubClaims, "jti", nil), reason: reasonJTIMissing},
		{name: "jti empty", claims: mod(githubClaims, "jti", ""), reason: reasonJTIMissing},
		{name: "jti not a string", claims: mod(githubClaims, "jti", 7), reason: reasonJTIMissing},
		{name: "jti longer than 256 bytes", claims: mod(githubClaims, "jti", strings.Repeat("j", 257)), reason: reasonJTIMissing},
	}
	var cases []tc
	for _, s := range subjectCases {
		cases = append(cases,
			tc{name: "citrust/" + s.name, provider: s.provider, claims: s.claims, sign: s.sign, setup: s.setup, audience: "gw-1", reason: s.reason},
			tc{name: "service_account/" + s.name, provider: s.provider, claims: s.claims, sign: s.sign, setup: s.setup, audience: AudienceManagement, account: accountFor(s.provider), reason: s.reason},
		)
	}
	cases = append(cases,
		tc{name: "service_account/REST-created account", claims: githubClaims, audience: AudienceManagement, account: "fleet-bot", reason: reasonAccountNotImported},
		tc{name: "service_account/disabled account", claims: githubClaims, audience: AudienceManagement, account: "disabled-bot", reason: reasonAccountDisabled},
		tc{name: "service_account/no such account", claims: githubClaims, audience: AudienceManagement, account: "ghost-bot", reason: reasonAccountUnknown},
		tc{name: "service_account/IdentityReady not True", claims: githubClaims, audience: AudienceManagement, account: "notready-bot", reason: reasonIdentityNotReady},
		tc{name: "service_account/no role on gateway", claims: githubClaims, audience: "gw-2", account: "ci-bot", reason: reasonNoGatewayRole},
		tc{name: "service_account/unknown gateway", claims: githubClaims, audience: "gw-missing", account: "ci-bot", reason: reasonAudienceNotAllowed},
		tc{name: "service_account/telemetry outside allowlist", claims: githubClaims, audience: AudienceTelemetry, account: "outside-bot", reason: reasonTelemetryNotAllowed},
		tc{name: "citrust/management audience", claims: githubClaims, audience: AudienceManagement, reason: reasonAudienceNotAllowed},
		tc{name: "citrust/trust not Ready", claims: githubClaims, audience: "gw-1", setup: func(h *harness) { h.store.trusts[0].Realized = false }, reason: reasonTrustNotReady},
		tc{name: "citrust/provider without idp_alias", claims: githubClaims, audience: "gw-1", setup: func(h *harness) {
			h.store.providers["github-actions"].IdpAlias = ""
		}, reason: reasonTrustNotReady},
		tc{name: "citrust/no trust on gateway", claims: githubClaims, audience: "gw-2", reason: reasonNoMatch},
		// PLAT-CITR-18: the first reason in table order wins.
		tc{name: "citrust/not Verified wins over not Ready", claims: githubClaims, audience: "gw-1", setup: func(h *harness) {
			h.store.trusts[0].Realized = false
			h.store.trusts[0].Registered = &RepositoryRef{ID: "repo-gh", State: "Pending"}
		}, reason: reasonRepositoryNotVerified},
		tc{name: "citrust/not Ready wins over a forge identity mismatch", claims: mod(githubClaims, "repository_id", "999"), audience: "gw-1",
			setup: func(h *harness) { h.store.trusts[0].Realized = false }, reason: reasonTrustNotReady},
		tc{name: "citrust/event_not_allowed wins over no_match", claims: func() jwt.MapClaims {
			c := githubClaims()
			c["event_name"] = "pull_request_target"
			c["repository"] = "other/repo"
			return c
		}, audience: "gw-1", reason: reasonEventNotAllowed},
	)

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			if c.setup != nil {
				c.setup(h)
			}
			provider := c.provider
			if provider == "" {
				provider = "github-actions"
			}
			claims := c.claims()
			tok := ""
			if c.sign != nil {
				tok = c.sign(h, claims)
			} else {
				tok = h.token(claims)
			}
			rec := h.post(reqBody(provider, tok, c.audience, c.account))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403; body %s", rec.Code, rec.Body)
			}
			if rec.Body.String() != rejectedBody {
				t.Fatalf("body = %q, want %q", rec.Body.String(), rejectedBody)
			}
			if len(h.keycloak.forms) != 0 || len(h.k8s.calls) != 0 {
				t.Fatalf("keycloak calls = %d, kubernetes calls = %d, want 0 and 0", len(h.keycloak.forms), len(h.k8s.calls))
			}
			if len(h.probe.facts) != 1 {
				t.Fatalf("facts = %d, want exactly 1", len(h.probe.facts))
			}
			f := h.lastFact()
			wantPath := pathCITrust
			if c.account != "" {
				wantPath = pathServiceAccount
			}
			if f.Outcome != outcomeDenied || f.Reason != c.reason || f.Path != wantPath || f.MatchedKind != "" || f.MatchedID != "" {
				t.Fatalf("fact = %+v, want denied/%s/%s with no match", f, wantPath, c.reason)
			}
			if strings.Contains(h.logs.String(), tok) {
				t.Fatal("the CI token appears in the log")
			}
		})
	}
}

// PLAT-CITR-17 step 3, PLAT-CITR-17.04, PLAT-CITR-18: with no
// service_account, a management or telemetry audience is refused before the
// broker reads any CITrust, whether or not a trust would match, so that a
// caller cannot make it scan every trust of a provider.
func TestCITrustPathRefusesNonGatewayAudienceBeforeReadingTrusts(t *testing.T) {
	for _, audience := range []string{AudienceManagement, AudienceTelemetry} {
		for name, claims := range map[string]func() jwt.MapClaims{
			"matching subject": githubClaims,
			"no matching subject": func() jwt.MapClaims {
				c := githubClaims()
				c["repository"] = "other/repo"
				c["sub"] = "repo:other/repo:environment:prod"
				return c
			},
		} {
			t.Run(audience+"/"+name, func(t *testing.T) {
				h := newHarness(t)
				rec := h.post(reqBody("github-actions", h.token(claims()), audience, ""))
				if rec.Code != http.StatusForbidden || rec.Body.String() != rejectedBody {
					t.Fatalf("status = %d, body %q; want 403 %q", rec.Code, rec.Body, rejectedBody)
				}
				if n := h.store.citrustReads.Load(); n != 0 {
					t.Fatalf("CITrusts reads = %d, want 0", n)
				}
				if f := h.lastFact(); f.Outcome != outcomeDenied || f.Path != pathCITrust || f.Reason != reasonAudienceNotAllowed {
					t.Fatalf("fact = %+v, want denied/citrust/%s", f, reasonAudienceNotAllowed)
				}
				if len(h.keycloak.forms) != 0 || len(h.k8s.calls) != 0 {
					t.Fatal("a refused audience called Keycloak or Kubernetes")
				}
			})
		}
	}
}

// accountFor is the account whose credential matches the provider's token.
func accountFor(provider string) string {
	if provider == "gitlab" {
		return "gl-bot"
	}
	return "ci-bot"
}

// PLAT-CITR-17.01, PLAT-CITR-23: the exact token-exchange form of step 6.
// The request with the client assertion carries no client_id: Keycloak 26.6
// and later refuse a client_id that differs from the assertion sub
// (OBS-PRB-06).
func TestCITrustSuccess(t *testing.T) {
	h := newHarness(t)
	tok := h.token(githubClaims())
	rec := h.post(reqBody("github-actions", tok, "gw-1", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("headers = %v", rec.Header())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"access_token": issuedToken, "token_type": "Bearer", "expires_in": float64(180), "audience": "gw-1"}
	if !reflect.DeepEqual(resp, want) {
		t.Fatalf("response = %v, want %v", resp, want)
	}
	if len(h.keycloak.forms) != 1 || len(h.k8s.calls) != 0 {
		t.Fatalf("keycloak = %d, k8s = %d", len(h.keycloak.forms), len(h.k8s.calls))
	}
	wantForm := url.Values{
		"grant_type":            {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token":         {tok},
		"subject_token_type":    {"urn:ietf:params:oauth:token-type:jwt"},
		"subject_issuer":        {"github-actions"},
		"audience":              {"gw-1"},
		"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
		"client_assertion":      {assertionValue},
	}
	if !reflect.DeepEqual(h.keycloak.forms[0], wantForm) {
		t.Fatalf("form = %v, want %v", h.keycloak.forms[0], wantForm)
	}
	f := h.lastFact()
	if f.Outcome != outcomeAllowed || f.Path != pathCITrust || f.MatchedKind != "CITrust" || f.MatchedID != "prov-gh/trust-1" ||
		f.Repository != "acme/app" || f.AudienceKind != kindGateway || f.GatewayID != "gw-1" || f.Reason != "" {
		t.Fatalf("fact = %+v", f)
	}
}

// PLAT-CITR-19: the assertion file is re-read for every federation request.
func TestAssertionReReadPerRequest(t *testing.T) {
	h := newHarness(t)
	for _, a := range []string{"first-assertion", "rotated-assertion"} {
		h.assert = a
		if rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", "")); rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	if got := []string{h.keycloak.forms[0].Get("client_assertion"), h.keycloak.forms[1].Get("client_assertion")}; got[0] != "first-assertion" || got[1] != "rotated-assertion" {
		t.Fatalf("assertions = %v", got)
	}
}

// PLAT-PSA-25, PLAT-PSA-25.01, PLAT-PSA-25.03, PLAT-PSA-25.06, PLAT-PSA-25.10, PLAT-CITR-23:
// the exact TokenRequest and client_credentials form for each audience.
// PLAT-PSA-29.26: the TokenRequest has exactly the realm issuer as its
// audience, never none (the default API server audience), because Keycloak
// refuses a client assertion with another audience.
func TestServiceAccountSuccess(t *testing.T) {
	telemetryToken := accessToken(fmt.Sprintf(`{"aud":"hypershell-sdlc-telemetry","iat":%d,"exp":%d}`, testNow.Unix(), testNow.Unix()+180))
	cases := []struct {
		audience, scope, kind, gateway, token string
	}{
		{AudienceManagement, "hypershell-api-access", kindManagement, "", issuedToken},
		// The gateway scope is named from the gateway's Keycloak client ID
		// (PLAT-PSA-09), not from the gateway ID.
		{"gw-1", "hs-gw-client-gw-1", kindGateway, "gw-1", issuedToken},
		{AudienceTelemetry, "hypershell-sdlc-telemetry", kindTelemetry, "", telemetryToken},
	}
	for _, c := range cases {
		t.Run(c.audience, func(t *testing.T) {
			h := newHarness(t)
			h.keycloak.responses = []func(url.Values) (TokenResponse, error){
				func(url.Values) (TokenResponse, error) {
					return TokenResponse{AccessToken: c.token, ExpiresIn: 180, HasExpiresIn: true}, nil
				},
			}
			rec := h.post(reqBody("github-actions", h.token(githubClaims()), c.audience, "ci-bot"))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Pragma") != "no-cache" {
				t.Fatalf("headers = %v", rec.Header())
			}
			var resp map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &resp)
			if resp["access_token"] != c.token || resp["audience"] != c.audience || resp["token_type"] != "Bearer" {
				t.Fatalf("response = %v", resp)
			}
			if _, ok := resp["refresh_token"]; ok {
				t.Fatal("response has a refresh token")
			}
			if len(h.k8s.calls) == 1 && !reflect.DeepEqual(h.k8s.calls[0].Audiences, []string{testRealm}) {
				t.Fatalf("TokenRequest audiences = %q, want exactly the realm issuer %q (PLAT-PSA-29.26)", h.k8s.calls[0].Audiences, testRealm)
			}
			wantCall := tokenCall{Namespace: testNamespace, Name: "hs-psa-2abcdefgh", Audiences: []string{testRealm}, Expiration: 600}
			if len(h.k8s.calls) != 1 || !reflect.DeepEqual(h.k8s.calls[0], wantCall) {
				t.Fatalf("token requests = %+v, want %+v", h.k8s.calls, wantCall)
			}
			wantForm := url.Values{
				"grant_type":            {"client_credentials"},
				"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
				"client_assertion":      {saTokenValue},
				"scope":                 {c.scope},
			}
			if len(h.keycloak.forms) != 1 || !reflect.DeepEqual(h.keycloak.forms[0], wantForm) {
				t.Fatalf("forms = %v, want %v", h.keycloak.forms, wantForm)
			}
			f := h.lastFact()
			if f.Outcome != outcomeAllowed || f.Path != pathServiceAccount || f.MatchedKind != "PlatformServiceAccount" ||
				f.MatchedID != testAccountID || f.AudienceKind != c.kind || f.GatewayID != c.gateway {
				t.Fatalf("fact = %+v", f)
			}
		})
	}
}

// PLAT-PSA-25: a telemetry token that does not carry exactly the telemetry
// audience is refused with the same 403.
func TestTelemetryWrongAudienceRefused(t *testing.T) {
	h := newHarness(t)
	h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) {
		tok := accessToken(`{"aud":["hypershell-sdlc-telemetry","hypershell-api"],"iat":1,"exp":100}`)
		return TokenResponse{AccessToken: tok, ExpiresIn: 99, HasExpiresIn: true}, nil
	}}
	rec := h.post(reqBody("github-actions", h.token(githubClaims()), AudienceTelemetry, "ci-bot"))
	if rec.Code != http.StatusForbidden || rec.Body.String() != rejectedBody {
		t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
	}
	// The caller is on the allowlist, so the cause is a realm
	// misconfiguration. It is logged with the audiences, and not as an
	// ordinary allowlist denial with no cause.
	if f := h.lastFact(); f.Outcome != outcomeDenied || f.Reason != reasonTelemetryNotAllowed {
		t.Fatalf("fact = %+v", f)
	}
	logs := h.logs.String()
	if strings.Count(logs, "CI token broker request failed") != 1 || !strings.Contains(logs, "hypershell-api") ||
		!strings.Contains(logs, "telemetry client scope") {
		t.Fatalf("logs do not carry the audience mismatch once: %s", logs)
	}
}

// PLAT-PSA-25: an account outside the telemetry allowlist is an ordinary
// denial, with no logged cause and no Keycloak call.
func TestTelemetryOutsideAllowlistHasNoCause(t *testing.T) {
	h := newHarness(t)
	rec := h.post(reqBody("github-actions", h.token(githubClaims()), AudienceTelemetry, "outside-bot"))
	if rec.Code != http.StatusForbidden || len(h.keycloak.forms) != 0 {
		t.Fatalf("status = %d, keycloak = %d", rec.Code, len(h.keycloak.forms))
	}
	if strings.Contains(h.logs.String(), "CI token broker request failed") {
		t.Fatalf("an allowlist denial logged a failure: %s", h.logs.String())
	}
}

func TestDescribeAudience(t *testing.T) {
	long := strings.Repeat("a", 100)
	for tok, want := range map[string]string{
		accessToken(`{"aud":"x"}`):                   `["x"]`,
		accessToken(`{"aud":["a","b"]}`):             `["a", "b"]`,
		accessToken(`{"aud":["1","2","3","4","5"]}`): `["1", "2", "3", "4", ...]`,
		accessToken(`{"aud":"` + long + `"}`):        `["` + long[:64] + `..."]`,
		accessToken(`{"sub":"s"}`):                   "missing",
		"not-a-jwt":                                  "unreadable (the token is not a JWT)",
	} {
		if got := describeAudience(tok); got != want {
			t.Errorf("describeAudience = %s, want %s", got, want)
		}
	}
}

// PLAT-CITR-17 step 5, PLAT-CITR-23: Keycloak and TokenRequest failures are
// 502 ci_exchange_failed with no token.
func TestExchangeFailures(t *testing.T) {
	const failedBody = `{"kind":"Error","code":"ci_exchange_failed","reason":"The token exchange failed."}` + "\n"
	t.Run("TokenRequest fails", func(t *testing.T) {
		h := newHarness(t)
		h.k8s.err = errors.New("forbidden")
		rec := h.post(reqBody("github-actions", h.token(githubClaims()), AudienceManagement, "ci-bot"))
		if rec.Code != http.StatusBadGateway || rec.Body.String() != failedBody {
			t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
		}
		if len(h.keycloak.forms) != 0 {
			t.Fatal("keycloak was called after a failed TokenRequest")
		}
		if f := h.lastFact(); f.Outcome != outcomeFailed || f.Reason != reasonSATokenError || f.MatchedID != testAccountID {
			t.Fatalf("fact = %+v", f)
		}
		// The underlying error is logged once, never discarded.
		if logs := h.logs.String(); strings.Count(logs, "CI token broker request failed") != 1 || !strings.Contains(logs, "forbidden") {
			t.Fatalf("logs do not carry the TokenRequest error once: %s", logs)
		}
	})
	for _, path := range []string{pathCITrust, pathServiceAccount} {
		t.Run("Keycloak fails on "+path, func(t *testing.T) {
			h := newHarness(t)
			h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) {
				return TokenResponse{}, &OAuthError{Status: 400, Code: "invalid_grant"}
			}}
			body := reqBody("github-actions", h.token(githubClaims()), "gw-1", "")
			if path == pathServiceAccount {
				body = reqBody("github-actions", h.token(githubClaims()), AudienceManagement, "ci-bot")
			}
			rec := h.post(body)
			if rec.Code != http.StatusBadGateway || rec.Body.String() != failedBody {
				t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
			}
			if f := h.lastFact(); f.Outcome != outcomeFailed || f.Reason != reasonKeycloakError || f.MatchedKind == "" {
				t.Fatalf("fact = %+v", f)
			}
			if logs := h.logs.String(); !strings.Contains(logs, "invalid_grant") || strings.Contains(logs, h.token(githubClaims())) {
				t.Fatalf("logs do not carry the Keycloak error, or carry the token: %s", logs)
			}
		})
	}
}

// failingStore fails every provider lookup.
type failingStore struct{ *fakeStore }

func (failingStore) ProviderByName(context.Context, string) (*Provider, error) {
	return nil, errors.New("connection reset by peer")
}

// PLAT-CITR-17, PLAT-CITR-18.04: an unreachable JWKS and a failed database
// read answer 502 ci_exchange_failed, never 403, and log their error.
func TestBrokerDependencyFailures(t *testing.T) {
	const failedBody = `{"kind":"Error","code":"ci_exchange_failed","reason":"The token exchange failed."}` + "\n"
	check := func(t *testing.T, h *harness, reason, logged string) {
		t.Helper()
		tok := h.token(githubClaims())
		rec := h.post(reqBody("github-actions", tok, "gw-1", ""))
		if rec.Code != http.StatusBadGateway || rec.Body.String() != failedBody {
			t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
		}
		if f := h.lastFact(); f.Outcome != outcomeFailed || f.Reason != reason {
			t.Fatalf("fact = %+v", f)
		}
		if len(h.keycloak.forms) != 0 {
			t.Fatal("keycloak was called")
		}
		logs := h.logs.String()
		if !strings.Contains(logs, logged) || strings.Contains(logs, tok) {
			t.Fatalf("logs do not carry %q, or carry the token: %s", logged, logs)
		}
	}
	t.Run("JWKS unavailable", func(t *testing.T) {
		h := newHarness(t)
		down := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer down.Close()
		h.store.providers["github-actions"].JWKSURL = down.URL
		h.broker.Verifier = NewVerifier(down.Client(), func() time.Time { return testNow })
		check(t, h, reasonJWKSUnavailable, "503")
	})
	t.Run("store error", func(t *testing.T) {
		h := newHarness(t)
		h.broker.Store = failingStore{h.store}
		check(t, h, reasonStoreError, "connection reset by peer")
	})
}

// PLAT-CITR-19.01, PLAT-CITR-18.03: a disabled broker answers 503 before it
// reads the body and records an unavailable decision.
func TestBrokerDisabled(t *testing.T) {
	for name, handler := range map[string]*Handler{
		"no broker":           {},
		"disabled config":     {Broker: &Broker{Config: Config{AccountNamespace: testNamespace}}},
		"public client false": {Broker: &Broker{Config: Config{PublicClient: false}}},
	} {
		t.Run(name, func(t *testing.T) {
			probe := &recordingProbe{}
			reg := prometheus.NewRegistry()
			metrics, err := NewMetricsProbe(reg)
			if err != nil {
				t.Fatal(err)
			}
			handler.Probe = FanOut{probe, metrics}
			req := httptest.NewRequest(http.MethodPost, "/api/hypershell/v1/ci/token", failingReader{t})
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			want := `{"kind":"Error","code":"ci_broker_unavailable","reason":"The CI token broker is not available."}` + "\n"
			if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != want {
				t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
			}
			if len(probe.facts) != 1 || probe.facts[0] != (Fact{Outcome: outcomeUnavailable, Path: pathNone, Reason: reasonBrokerDisabled}) {
				t.Fatalf("facts = %+v", probe.facts)
			}
			m := &dto.Metric{}
			_ = metrics.counter.WithLabelValues("unavailable", "", "none").Write(m)
			if m.GetCounter().GetValue() != 1 {
				t.Fatalf("counter = %v, want 1", m.GetCounter().GetValue())
			}
		})
	}
}

type failingReader struct{ t *testing.T }

func (f failingReader) Read([]byte) (int, error) {
	f.t.Error("the body was read")
	return 0, io.EOF
}

// PLAT-CITR-19.03: the account path without the account namespace answers
// 503 before verifying the token; the CITrust path still works.
func TestAccountPathDisabled(t *testing.T) {
	h := newHarness(t)
	h.broker.Config.AccountNamespace = ""
	rec := h.post(reqBody("github-actions", "not-even-a-jwt", AudienceManagement, "fullsend-hosted"))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"ci_broker_unavailable"`) {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if len(h.keycloak.forms) != 0 || len(h.k8s.calls) != 0 {
		t.Fatal("keycloak or kubernetes was called")
	}
	if f := h.lastFact(); f.Outcome != outcomeUnavailable || f.Path != pathServiceAccount || f.Reason != reasonAccountPathDisabled || f.Repository != "" {
		t.Fatalf("fact = %+v", f)
	}
	if rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", "")); rec.Code != http.StatusOK {
		t.Fatalf("CITrust path status = %d", rec.Code)
	}
}

// PLAT-CITR-17: invalid bodies are 400 ci_token_request_invalid, path none.
// Keys match exactly and at most once; encoding/json alone would accept
// another case and a repeated key.
func TestInvalidRequests(t *testing.T) {
	big := strings.Repeat("a", maxSubjectTokenBytes+1)
	long := strings.Repeat("a", maxNameBytes+1)
	for name, body := range map[string]string{
		"array":             `[]`,
		"string":            `"x"`,
		"not JSON":          `provider=github`,
		"empty":             ``,
		"missing provider":  `{"subject_token":"t","audience":"gw-1"}`,
		"missing token":     `{"provider":"github-actions","audience":"gw-1"}`,
		"missing audience":  `{"provider":"github-actions","subject_token":"t"}`,
		"unknown field":     `{"provider":"github-actions","subject_token":"t","audience":"gw-1","scope":"x"}`,
		"wrong type":        `{"provider":"github-actions","subject_token":1,"audience":"gw-1"}`,
		"token too large":   `{"provider":"github-actions","subject_token":"` + big + `","audience":"gw-1"}`,
		"trailing data":     `{"provider":"github-actions","subject_token":"t","audience":"gw-1"}{}`,
		"empty account":     `{"provider":"github-actions","subject_token":"t","audience":"gw-1","service_account":""}`,
		"provider too long": `{"provider":"` + long + `","subject_token":"t","audience":"gw-1"}`,
		"audience too long": `{"provider":"github-actions","subject_token":"t","audience":"` + long + `"}`,
		"account too long":  `{"provider":"github-actions","subject_token":"t","audience":"gw-1","service_account":"` + long + `"}`,
		"upper-case keys":   `{"PROVIDER":"github-actions","Subject_Token":"t","Audience":"gw-1"}`,
		"one key not exact": `{"provider":"github-actions","subject_token":"t","Audience":"gw-1"}`,
		"duplicate key":     `{"provider":"github-actions","subject_token":"t","audience":"gw-1","audience":"gw-2"}`,
		"duplicate by case": `{"provider":"github-actions","subject_token":"t","audience":"gw-1","AUDIENCE":"gw-2"}`,
		"null account":      `{"provider":"github-actions","subject_token":"t","audience":"gw-1","service_account":null}`,
		"null provider":     `{"provider":null,"subject_token":"t","audience":"gw-1"}`,
		"object value":      `{"provider":"github-actions","subject_token":{},"audience":"gw-1"}`,
		"unclosed object":   `{"provider":"github-actions","subject_token":"t","audience":"gw-1"`,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			rec := h.post(body)
			want := `{"kind":"Error","code":"ci_token_request_invalid","reason":"The request body is not a valid CI token request."}` + "\n"
			if rec.Code != http.StatusBadRequest || rec.Body.String() != want {
				t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
			}
			if f := h.lastFact(); f != (Fact{Outcome: outcomeInvalid, Path: pathNone, Reason: reasonRequestInvalid}) {
				t.Fatalf("fact = %+v", f)
			}
		})
	}
}

// PLAT-CITR-18.01, PLAT-CITR-18.02, PLAT-CITR-23: decision facts, the
// counter, and no token in the log.
func TestDecisionFactsAndLogs(t *testing.T) {
	h := newHarness(t)
	other := githubClaims()
	other["repository"] = "other/repo"
	deniedTok := h.token(other)
	h.post(reqBody("github-actions", deniedTok, "gw-1", ""))
	f := h.lastFact()
	if f.Outcome != outcomeDenied || f.Path != pathCITrust || f.Provider != "github-actions" || f.Repository != "other/repo" || f.Reason != reasonNoMatch {
		t.Fatalf("fact = %+v", f)
	}
	if got := h.counter("denied", "github-actions", "citrust"); got != 1 {
		t.Fatalf("denied citrust counter = %v", got)
	}

	h.post(reqBody("github-actions", h.token(githubClaims()), AudienceManagement, "ghost-bot"))
	if f := h.lastFact(); f.Outcome != outcomeDenied || f.Path != pathServiceAccount || f.Reason != reasonAccountUnknown {
		t.Fatalf("fact = %+v", f)
	}
	if got := h.counter("denied", "github-actions", "service_account"); got != 1 {
		t.Fatalf("denied service_account counter = %v", got)
	}

	okCI := h.token(githubClaims())
	h.post(reqBody("github-actions", okCI, "gw-1", ""))
	okSA := h.token(githubClaims())
	h.post(reqBody("github-actions", okSA, AudienceManagement, "ci-bot"))
	if got := h.counter("allowed", "github-actions", "service_account"); got != 1 {
		t.Fatalf("allowed counter = %v", got)
	}

	logs := h.logs.String()
	for name, secret := range map[string]string{
		"denied CI token": deniedTok, "CI token": okCI, "account CI token": okSA,
		"issued token": issuedToken, "service-account token": saTokenValue, "client assertion": assertionValue,
	} {
		if strings.Contains(logs, secret) {
			t.Errorf("the %s appears in the log", name)
		}
	}
	lines := strings.Split(strings.TrimSpace(logs), "\n")
	if len(lines) != 4 {
		t.Fatalf("log lines = %d, want one decision per request (4)", len(lines))
	}
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"outcome": "denied", "path": "citrust", "provider": "github-actions", "repository": "other/repo", "reason": "no_match"} {
		if first[k] != v {
			t.Errorf("log %s = %v, want %s", k, first[k], v)
		}
	}
}

// PLAT-CITT-02.01, PLAT-CITT-02.02, PLAT-CITT-02.03: the public-client
// detection sends at most two Keycloak requests.
func TestPublicClient(t *testing.T) {
	invalidClient := func(url.Values) (TokenResponse, error) {
		return TokenResponse{}, &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_client"}
	}
	t.Run("02.01 public client answers the first request", func(t *testing.T) {
		h := newHarness(t)
		h.broker.Config.PublicClient = true
		h.broker.Config.AssertionTokenFile = ""
		if rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", "")); rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if len(h.keycloak.forms) != 1 || h.keycloak.forms[0].Has("client_assertion") || h.keycloak.forms[0].Has("client_assertion_type") ||
			h.keycloak.forms[0].Get("client_id") != "ci-federation" {
			t.Fatalf("forms = %v", h.keycloak.forms)
		}
		// A token that no trust matches still gets 403 with no call.
		other := githubClaims()
		other["repository"] = "other/repo"
		if rec := h.post(reqBody("github-actions", h.token(other), "gw-1", "")); rec.Code != http.StatusForbidden || len(h.keycloak.forms) != 1 {
			t.Fatalf("status = %d, forms = %d", rec.Code, len(h.keycloak.forms))
		}
	})
	t.Run("02.02 invalid_client is retried once with the assertion", func(t *testing.T) {
		h := newHarness(t)
		h.broker.Config.PublicClient = true
		h.keycloak.responses = []func(url.Values) (TokenResponse, error){invalidClient, func(url.Values) (TokenResponse, error) {
			return TokenResponse{AccessToken: issuedToken, ExpiresIn: 60, HasExpiresIn: true}, nil
		}}
		rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", ""))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), issuedToken) {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
		}
		if len(h.keycloak.forms) != 2 || h.keycloak.forms[0].Has("client_assertion") || h.keycloak.forms[1].Get("client_assertion") != assertionValue {
			t.Fatalf("forms = %v", h.keycloak.forms)
		}
		// Only the public attempt names the client; the assertion request
		// carries no client_id (OBS-PRB-06). The two requests are otherwise
		// the same exchange.
		if h.keycloak.forms[0].Get("client_id") != "ci-federation" || h.keycloak.forms[1].Has("client_id") {
			t.Fatalf("client_id: public %q, with assertion %v", h.keycloak.forms[0].Get("client_id"), h.keycloak.forms[1]["client_id"])
		}
		for _, k := range []string{"grant_type", "subject_token", "subject_token_type", "subject_issuer", "audience"} {
			if h.keycloak.forms[0].Get(k) != h.keycloak.forms[1].Get(k) {
				t.Fatalf("%s differs between the attempts: %q, %q", k, h.keycloak.forms[0].Get(k), h.keycloak.forms[1].Get(k))
			}
		}
	})
	t.Run("02.03 no assertion to retry with", func(t *testing.T) {
		h := newHarness(t)
		h.broker.Config.PublicClient = true
		h.broker.Config.AssertionTokenFile = ""
		h.keycloak.responses = []func(url.Values) (TokenResponse, error){invalidClient, invalidClient}
		rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", ""))
		if rec.Code != http.StatusBadGateway || len(h.keycloak.forms) != 1 {
			t.Fatalf("status = %d, forms = %d", rec.Code, len(h.keycloak.forms))
		}
	})
	t.Run("other errors are not retried", func(t *testing.T) {
		h := newHarness(t)
		h.broker.Config.PublicClient = true
		h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) {
			return TokenResponse{}, &OAuthError{Status: 400, Code: "invalid_grant"}
		}}
		if rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", "")); rec.Code != http.StatusBadGateway || len(h.keycloak.forms) != 1 {
			t.Fatalf("status = %d, forms = %d", rec.Code, len(h.keycloak.forms))
		}
	})
}

// PLAT-CITR-17: the JWKS is fetched again at most once every 60 seconds per
// provider for an unknown key ID.
func TestJWKSRefetchThrottle(t *testing.T) {
	keys := newTestKeys(t)
	now := testNow
	v := NewVerifier(keys.server.Client(), func() time.Time { return now })
	p := &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: keys.server.URL}
	good := keys.sign(t, githubClaims(), "k1", keys.key)
	unknown := keys.sign(t, githubClaims(), "k2", keys.stranger)
	if _, err := v.Verify(context.Background(), p, good); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := v.Verify(context.Background(), p, unknown); err == nil {
			t.Fatal("unknown key verified")
		}
	}
	if keys.fetches != 1 {
		t.Fatalf("fetches = %d, want 1 (no refetch within 60 seconds)", keys.fetches)
	}
	now = now.Add(61 * time.Second)
	for i := 0; i < 3; i++ {
		_, _ = v.Verify(context.Background(), p, unknown)
	}
	if keys.fetches != 2 {
		t.Fatalf("fetches after 61s = %d, want 2 (one refetch)", keys.fetches)
	}
	// A known key never triggers a fetch.
	if _, err := v.Verify(context.Background(), p, good); err != nil {
		t.Fatal(err)
	}
	if keys.fetches != 2 {
		t.Fatalf("fetches = %d after a known key, want 2", keys.fetches)
	}
}

// PLAT-CITR-18: the provider label is bounded to existing CIProviders, so an
// unauthenticated caller cannot create metric series with made-up names.
func TestMetricProviderLabelIsBounded(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics, err := NewMetricsProbe(reg)
	if err != nil {
		t.Fatal(err)
	}
	metrics.Decision(context.Background(), Fact{Outcome: outcomeDenied, Path: pathCITrust, Provider: "made-up", Reason: reasonUnknownProvider})
	metrics.Decision(context.Background(), Fact{Outcome: outcomeDenied, Path: pathCITrust, Provider: "github-actions", ProviderKnown: true, Reason: reasonNoMatch})
	for _, tc := range []struct{ provider string }{{""}, {"github-actions"}} {
		m := &dto.Metric{}
		_ = metrics.counter.WithLabelValues(outcomeDenied, tc.provider, pathCITrust).Write(m)
		if m.GetCounter().GetValue() != 1 {
			t.Fatalf("counter{provider=%q} = %v, want 1", tc.provider, m.GetCounter().GetValue())
		}
	}
	m := &dto.Metric{}
	_ = metrics.counter.WithLabelValues(outcomeDenied, "made-up", pathCITrust).Write(m)
	if m.GetCounter().GetValue() != 0 {
		t.Fatal("an unknown provider name became a label value")
	}
}

// --- event rule and required environment (PLAT-DATA-25, PLAT-CITR-26) ---

func eventList(names ...string) *[]string { return &names }

// setGitHubSubject changes the subject of the github CITrust on gw-1 and of
// the github federated credential of ci-bot, so that both paths see the same
// subject. The credential slice is copied: the harness accounts share it.
func setGitHubSubject(h *harness, mut func(s *cisubject.Subject)) {
	s := h.store.trusts[0].Subject
	mut(&s)
	h.store.trusts[0].Subject = s
	a := h.store.accounts["ci-bot"]
	creds := append([]Credential(nil), a.Credentials...)
	creds[0].Subject = s
	a.Credentials = creds
}

// bothPaths are the CITrust path (audience gw-1) and the account path
// (service_account ci-bot or gl-bot) of one provider.
func bothPaths(provider string) []struct{ name, audience, account string } {
	return []struct{ name, audience, account string }{
		{pathCITrust, "gw-1", ""},
		{pathServiceAccount, AudienceManagement, accountFor(provider)},
	}
}

// Verifies: PLAT-CITR-23, PLAT-DATA-25.11, PLAT-CITR-26
// On both paths: a subject with no events accepts exactly the default list,
// a subject whose events list issues accepts issues and refuses push, a
// subject that requires environment prod accepts a token in prod, and a
// gitlab subject has no event rule.
func TestEventRuleMatrix(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		subject  func(s *cisubject.Subject)
		claims   func() jwt.MapClaims
		allowed  bool
	}{
		{name: "no events/push", claims: withEvent("push"), allowed: true},
		{name: "no events/schedule", claims: withEvent("schedule"), allowed: true},
		{name: "no events/workflow_dispatch", claims: withEvent("workflow_dispatch"), allowed: true},
		{name: "no events/issues", claims: withEvent("issues")},
		{name: "no events/issue_comment", claims: withEvent("issue_comment")},
		{name: "no events/pull_request", claims: withEvent("pull_request")},
		{name: "no events/workflow_run", claims: withEvent("workflow_run")},
		{name: "no events/no event_name", claims: withEvent("")},
		{name: "events [issues]/issues", subject: func(s *cisubject.Subject) { s.Events = eventList("issues") }, claims: withEvent("issues"), allowed: true},
		{name: "events [issues]/push", subject: func(s *cisubject.Subject) { s.Events = eventList("issues") }, claims: withEvent("push")},
		{name: "events [issues]/no event_name", subject: func(s *cisubject.Subject) { s.Events = eventList("issues") }, claims: withEvent("")},
		{name: "environment prod/token in prod", subject: func(s *cisubject.Subject) {
			*s = cisubject.Subject{Repository: sp("acme/app"), Environment: sp("prod")}
		}, claims: withEvent("push"), allowed: true},
		{name: "gitlab/no event_name", provider: "gitlab", claims: gitlabClaims, allowed: true},
		{name: "gitlab/event_name issues", provider: "gitlab", claims: func() jwt.MapClaims {
			c := gitlabClaims()
			c["event_name"] = "issues"
			return c
		}, allowed: true},
	}
	for _, c := range cases {
		provider := c.provider
		if provider == "" {
			provider = "github-actions"
		}
		for _, path := range bothPaths(provider) {
			t.Run(c.name+"/"+path.name, func(t *testing.T) {
				h := newHarness(t)
				if c.subject != nil {
					setGitHubSubject(h, c.subject)
				}
				rec := h.post(reqBody(provider, h.token(c.claims()), path.audience, path.account))
				f := h.lastFact()
				if c.allowed {
					if rec.Code != http.StatusOK || f.Outcome != outcomeAllowed {
						t.Fatalf("status = %d, fact %+v; want 200 allowed; body %s", rec.Code, f, rec.Body)
					}
					return
				}
				if rec.Code != http.StatusForbidden || rec.Body.String() != rejectedBody {
					t.Fatalf("status = %d, body %q; want 403 %q", rec.Code, rec.Body, rejectedBody)
				}
				if len(h.keycloak.forms) != 0 || len(h.k8s.calls) != 0 {
					t.Fatalf("keycloak calls = %d, kubernetes calls = %d, want 0 and 0", len(h.keycloak.forms), len(h.k8s.calls))
				}
				if f.Outcome != outcomeDenied || f.Path != path.name || f.Reason != reasonEventNotListed {
					t.Fatalf("fact = %+v, want denied/%s/%s", f, path.name, reasonEventNotListed)
				}
			})
		}
	}
}

// withEvent returns githubClaims with event_name set to event, or without
// event_name when event is empty.
func withEvent(event string) func() jwt.MapClaims {
	return func() jwt.MapClaims {
		c := githubClaims()
		if event == "" {
			delete(c, "event_name")
		} else {
			c["event_name"] = event
		}
		return c
	}
}

// Verifies: PLAT-CITR-26.01, PLAT-CITR-26.02
func TestRequiredEnvironment(t *testing.T) {
	fullsend := func(h *harness) {
		setGitHubSubject(h, func(s *cisubject.Subject) {
			*s = cisubject.Subject{Repository: sp("acme/app"), Environment: sp("fullsend")}
		})
	}
	t.Run("PLAT-CITR-26.01 no environment or another one is refused", func(t *testing.T) {
		for name, env := range map[string]any{"no environment": nil, "environment staging": "staging"} {
			for _, path := range bothPaths("github-actions") {
				t.Run(name+"/"+path.name, func(t *testing.T) {
					h := newHarness(t)
					fullsend(h)
					c := githubClaims()
					if env == nil {
						delete(c, "environment")
					} else {
						c["environment"] = env
					}
					rec := h.post(reqBody("github-actions", h.token(c), path.audience, path.account))
					if rec.Code != http.StatusForbidden || rec.Body.String() != rejectedBody {
						t.Fatalf("status = %d, body %q; want 403 %q", rec.Code, rec.Body, rejectedBody)
					}
					if len(h.keycloak.forms) != 0 || len(h.k8s.calls) != 0 {
						t.Fatalf("keycloak calls = %d, kubernetes calls = %d, want 0 and 0", len(h.keycloak.forms), len(h.k8s.calls))
					}
					if f := h.lastFact(); f.Outcome != outcomeDenied || f.Reason != reasonNoMatch {
						t.Fatalf("fact = %+v, want denied/%s", f, reasonNoMatch)
					}
				})
			}
		}
	})
	t.Run("PLAT-CITR-26.02 an issues job in the environment gets an account token", func(t *testing.T) {
		h := newHarness(t)
		fullsend(h)
		a := h.store.accounts["ci-bot"]
		a.Credentials[0].Subject.Events = eventList("issues", "workflow_run", "push", "schedule", "workflow_dispatch")
		job := func() jwt.MapClaims {
			c := githubClaims()
			c["environment"] = "fullsend"
			c["event_name"] = "issues"
			return c
		}
		rec := h.post(reqBody("github-actions", h.token(job()), AudienceManagement, "ci-bot"))
		if rec.Code != http.StatusOK {
			t.Fatalf("service_account status = %d, want 200; body %s", rec.Code, rec.Body)
		}
		if f := h.lastFact(); f.Outcome != outcomeAllowed || f.MatchedKind != matchedAccount || f.MatchedID != testAccountID {
			t.Fatalf("fact = %+v", f)
		}
		// The CITrust does not list issues.
		rec = h.post(reqBody("github-actions", h.token(job()), "gw-1", ""))
		if rec.Code != http.StatusForbidden || rec.Body.String() != rejectedBody {
			t.Fatalf("citrust status = %d, body %q; want 403 %q", rec.Code, rec.Body, rejectedBody)
		}
		if f := h.lastFact(); f.Reason != reasonEventNotListed || f.Path != pathCITrust {
			t.Fatalf("fact = %+v, want citrust/%s", f, reasonEventNotListed)
		}
	})
}

// Verifies: PLAT-CITR-18.05, PLAT-CITR-23
// The decision fact carries event_name and the event_not_listed reason, the
// log record carries event_name, and no metric label carries it.
func TestDecisionFactEventName(t *testing.T) {
	h := newHarness(t)
	setGitHubSubject(h, func(s *cisubject.Subject) {
		*s = cisubject.Subject{Repository: sp("acme/app")}
	})
	rec := h.post(reqBody("github-actions", h.token(withEvent("issues")()), "gw-1", ""))
	if rec.Code != http.StatusForbidden || rec.Body.String() != rejectedBody {
		t.Fatalf("status = %d, body %q; want 403 %q", rec.Code, rec.Body, rejectedBody)
	}
	f := h.lastFact()
	if f.Outcome != outcomeDenied || f.Path != pathCITrust || f.EventName != "issues" || f.Reason != reasonEventNotListed {
		t.Fatalf("fact = %+v, want denied/citrust/event_name issues/%s", f, reasonEventNotListed)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(h.logs.String())), &record); err != nil {
		t.Fatal(err)
	}
	if record["event_name"] != "issues" || record["reason"] != reasonEventNotListed {
		t.Fatalf("log record = %v, want event_name issues and reason %s", record, reasonEventNotListed)
	}

	// The account path records the same reason.
	h.post(reqBody("github-actions", h.token(withEvent("issues")()), AudienceManagement, "ci-bot"))
	if f := h.lastFact(); f.Path != pathServiceAccount || f.EventName != "issues" || f.Reason != reasonEventNotListed {
		t.Fatalf("account fact = %+v, want service_account/event_name issues/%s", f, reasonEventNotListed)
	}

	// An allowed request carries event_name too.
	h.post(reqBody("github-actions", h.token(withEvent("push")()), "gw-1", ""))
	if f := h.lastFact(); f.Outcome != outcomeAllowed || f.EventName != "push" {
		t.Fatalf("allowed fact = %+v, want event_name push", f)
	}

	ch := make(chan prometheus.Metric, 16)
	h.metrics.counter.Collect(ch)
	close(ch)
	for m := range ch {
		var d dto.Metric
		if err := m.Write(&d); err != nil {
			t.Fatal(err)
		}
		for _, l := range d.GetLabel() {
			if strings.Contains(l.GetValue(), "issues") || strings.Contains(l.GetValue(), "push") {
				t.Fatalf("metric label %s = %q carries the event name", l.GetName(), l.GetValue())
			}
		}
	}
}

// Verifies: PLAT-CITR-18
// event_name is cut to at most its first 64 bytes on a rune boundary, and is
// absent when the claim is not a string or the token did not verify.
func TestDecisionFactEventNameBounds(t *testing.T) {
	long := strings.Repeat("e", 100)
	cases := []struct {
		name   string
		event  any
		sign   func(h *harness, c jwt.MapClaims) string
		want   string
		reason string
	}{
		{name: "longer than 64 bytes", event: long, want: long[:64], reason: reasonEventNotListed},
		{name: "exactly 64 bytes", event: long[:64], want: long[:64], reason: reasonEventNotListed},
		// 63 ASCII bytes then a 2-byte rune: the cut drops the whole rune.
		{name: "multibyte rune across the limit", event: long[:63] + "\u00e9x", want: long[:63], reason: reasonEventNotListed},
		{name: "not a string", event: 7, want: "", reason: reasonEventNotListed},
		{name: "token did not verify", event: "issues", sign: func(h *harness, c jwt.MapClaims) string {
			return h.keys.sign(h.t, c, "k1", h.keys.stranger)
		}, want: "", reason: reasonSignature},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			claims := githubClaims()
			claims["event_name"] = c.event
			tok := ""
			if c.sign != nil {
				tok = c.sign(h, claims)
			} else {
				tok = h.token(claims)
			}
			if rec := h.post(reqBody("github-actions", tok, "gw-1", "")); rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			if f := h.lastFact(); f.EventName != c.want || f.Reason != c.reason {
				t.Fatalf("fact = %+v, want event_name %q and reason %s", f, c.want, c.reason)
			}
		})
	}
}

func (h *harness) refusedCounter(code string) float64 {
	m := &dto.Metric{}
	if err := h.metrics.refused.WithLabelValues(code).Write(m); err != nil {
		h.t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

// refusalLogs returns the log records of the refusal event.
func (h *harness) refusalLogs() []map[string]any {
	h.t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(h.logs.String()), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			h.t.Fatalf("log line %q: %v", line, err)
		}
		if rec["event"] == AssertionRefusedEvent {
			out = append(out, rec)
		}
	}
	return out
}

// Verifies: PLAT-PSA-25.11
// PLAT-PSA-25 "Refused client assertion": Keycloak refuses the client
// assertion of the account path. The caller gets 502 ci_exchange_failed with
// no token, the broker publishes one typed refusal fact with a bounded error
// label and no token, assertion, or error_description, and the request
// counts once in the PLAT-CITR-18 counter.
func TestRefusedClientAssertionIsATypedFact(t *testing.T) {
	const failedBody = `{"kind":"Error","code":"ci_exchange_failed","reason":"The token exchange failed."}` + "\n"
	cases := []struct {
		name, audience, code, label string
		status                      int
	}{
		{"invalid_client", AudienceManagement, "invalid_client", AssertionErrorInvalidClient, http.StatusUnauthorized},
		{"unauthorized_client", "gw-1", "unauthorized_client", AssertionErrorUnauthorizedClient, http.StatusBadRequest},
		{"other code is bounded", AudienceManagement, "made_up_error", AssertionErrorOther, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) {
				return TokenResponse{}, &OAuthError{Status: c.status, Code: c.code}
			}}
			ciToken := h.token(githubClaims())
			rec := h.post(reqBody("github-actions", ciToken, c.audience, "ci-bot"))
			if rec.Code != http.StatusBadGateway || rec.Body.String() != failedBody {
				t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
			}
			if f := h.lastFact(); f.Outcome != outcomeFailed || f.Reason != reasonKeycloakError || f.MatchedID != testAccountID {
				t.Fatalf("decision fact = %+v", f)
			}
			if got := h.counter(outcomeFailed, "github-actions", pathServiceAccount); got != 1 {
				t.Fatalf("decision counter = %v, want the request counted once", got)
			}
			if got := h.refusedCounter(c.label); got != 1 {
				t.Fatalf("refusal counter{error=%q} = %v, want 1", c.label, got)
			}
			if c.label != c.code {
				if got := h.refusedCounter(c.code); got != 0 {
					t.Fatalf("an unbounded error code %q became a label value", c.code)
				}
			}
			recs := h.refusalLogs()
			if len(recs) != 1 {
				t.Fatalf("refusal records = %d, want 1: %s", len(recs), h.logs)
			}
			for k, v := range map[string]string{"account_id": testAccountID, "audience": c.audience, "error": c.code, "level": "WARN"} {
				if recs[0][k] != v {
					t.Errorf("refusal %s = %v, want %s", k, recs[0][k], v)
				}
			}
			logs := h.logs.String()
			for name, secret := range map[string]string{"CI token": ciToken, "service-account token": saTokenValue, "client assertion": assertionValue} {
				if strings.Contains(logs, secret) {
					t.Errorf("the %s appears in the log", name)
				}
			}
			// The broker has no port that writes IdentityReady; the account
			// it read is unchanged.
			if !h.store.accounts["ci-bot"].IdentityReady {
				t.Fatal("IdentityReady changed")
			}
		})
	}
}

// PLAT-PSA-25: a transport failure, a 5xx answer, and a refusal on the
// CITrust path are not refused client assertions of an account.
func TestNoRefusalFactWithoutAccountAssertionRefusal(t *testing.T) {
	cases := []struct {
		name    string
		account string
		err     error
	}{
		{"transport failure", "ci-bot", errors.New("connection refused")},
		{"server error", "ci-bot", &OAuthError{Status: http.StatusServiceUnavailable, Code: "temporarily_unavailable"}},
		{"CITrust path", "", &OAuthError{Status: http.StatusUnauthorized, Code: "invalid_client"}},
		{"scope refused", "ci-bot", &OAuthError{Status: http.StatusBadRequest, Code: "invalid_scope"}},
		{"form refused", "ci-bot", &OAuthError{Status: http.StatusBadRequest, Code: "invalid_request"}},
		{"rate limited", "ci-bot", &OAuthError{Status: http.StatusTooManyRequests, Code: "invalid_client"}},
		{"no OAuth error code", "ci-bot", &OAuthError{Status: http.StatusUnauthorized}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.keycloak.responses = []func(url.Values) (TokenResponse, error){func(url.Values) (TokenResponse, error) {
				return TokenResponse{}, c.err
			}}
			audience := AudienceManagement
			if c.account == "" {
				audience = "gw-1"
				// The CITrust path retries an invalid_client answer once
				// (PLAT-CITT-02); refuse both requests.
				h.keycloak.responses = append(h.keycloak.responses, h.keycloak.responses[0])
			}
			rec := h.post(reqBody("github-actions", h.token(githubClaims()), audience, c.account))
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("status = %d, body %q", rec.Code, rec.Body)
			}
			if recs := h.refusalLogs(); len(recs) != 0 {
				t.Fatalf("refusal records = %v", recs)
			}
			for _, code := range []string{AssertionErrorInvalidClient, AssertionErrorUnauthorizedClient, AssertionErrorOther} {
				if got := h.refusedCounter(code); got != 0 {
					t.Fatalf("refusal counter{error=%q} = %v", code, got)
				}
			}
		})
	}
}

func TestNewMetricsProbeReusesRegisteredCollectors(t *testing.T) {
	reg := prometheus.NewRegistry()
	first, err := NewMetricsProbe(reg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewMetricsProbe(reg)
	if err != nil {
		t.Fatal(err)
	}
	// Every label value exists at zero before the first refusal.
	if n := testutil.CollectAndCount(first.refused); n != 3 {
		t.Fatalf("refusal series = %d, want 3 (invalid_client, unauthorized_client, other)", n)
	}
	first.AssertionRefused(context.Background(), AssertionRefusal{Error: AssertionErrorInvalidClient})
	m := &dto.Metric{}
	_ = second.refused.WithLabelValues(AssertionErrorInvalidClient).Write(m)
	if m.GetCounter().GetValue() != 1 {
		t.Fatal("a second probe on the same registry does not share the refusal counter")
	}
}
