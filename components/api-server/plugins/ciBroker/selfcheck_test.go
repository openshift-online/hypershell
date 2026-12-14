package ciBroker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

var needed = ResourceRule{Verbs: []string{"create"}, APIGroups: []string{""}, Resources: []string{"serviceaccounts/token"}}

// basicUser is the kind of cluster-wide self-review rule every identity has;
// it is not drift.
var basicUser = ResourceRule{Verbs: []string{"create"}, APIGroups: []string{"authorization.k8s.io"}, Resources: []string{"selfsubjectrulesreviews", "selfsubjectaccessreviews"}}

// PLAT-CITR-25: the evaluation of the SelfSubjectRulesReview rules.
func TestEvaluateRights(t *testing.T) {
	missingToken := []string{"create serviceaccounts/token"}
	for _, c := range []struct {
		name               string
		rules              []ResourceRule
		missing, forbidden []string
	}{
		{name: "needed right alone", rules: []ResourceRule{needed, basicUser}},
		{name: "cluster-wide reads are not drift", rules: []ResourceRule{needed, {Verbs: []string{"get", "list", "watch"}, APIGroups: []string{""}, Resources: []string{"namespaces", "serviceaccounts"}}}},
		{name: "no rules", missing: missingToken},
		{name: "needed right limited by resourceNames", rules: []ResourceRule{{Verbs: []string{"create"}, APIGroups: []string{""}, Resources: []string{"serviceaccounts/token"}, ResourceNames: []string{"hs-psa-a"}}}, missing: missingToken},
		{name: "subresource wildcard covers the needed right", rules: []ResourceRule{{Verbs: []string{"create"}, APIGroups: []string{""}, Resources: []string{"*/token"}}}},
		{name: "get secrets", rules: []ResourceRule{needed, {Verbs: []string{"get"}, APIGroups: []string{""}, Resources: []string{"secrets"}}}, forbidden: []string{"get secrets"}},
		{name: "forbidden right with resourceNames is still forbidden", rules: []ResourceRule{needed, {Verbs: []string{"patch"}, APIGroups: []string{""}, Resources: []string{"serviceaccounts"}, ResourceNames: []string{"x"}}}, forbidden: []string{"patch serviceaccounts"}},
		{name: "create rolebindings", rules: []ResourceRule{needed, {Verbs: []string{"create"}, APIGroups: []string{"rbac.authorization.k8s.io"}, Resources: []string{"rolebindings"}}}, forbidden: []string{"create rolebindings"}},
		{name: "roles in the core group are not RBAC roles", rules: []ResourceRule{needed, {Verbs: []string{"create"}, APIGroups: []string{""}, Resources: []string{"roles"}}}},
		{name: "wildcard everything", rules: []ResourceRule{{Verbs: []string{"*"}, APIGroups: []string{"*"}, Resources: []string{"*"}}}, forbidden: []string{
			"create pods", "create secrets", "create roles", "create rolebindings", "get secrets", "list secrets", "update serviceaccounts", "patch serviceaccounts",
		}},
		{name: "wildcard verb on secrets", rules: []ResourceRule{needed, {Verbs: []string{"*"}, APIGroups: []string{""}, Resources: []string{"secrets"}}}, forbidden: []string{"create secrets", "get secrets", "list secrets"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			missing, forbidden := EvaluateRights(c.rules)
			if !reflect.DeepEqual(missing, c.missing) || !reflect.DeepEqual(forbidden, c.forbidden) {
				t.Fatalf("missing %v forbidden %v, want %v and %v", missing, forbidden, c.missing, c.forbidden)
			}
		})
	}
}

type fakeReviewer struct {
	rules      []ResourceRule
	incomplete bool
	err        error
	calls      int
}

func (f *fakeReviewer) RulesReview(_ context.Context, ns string) ([]ResourceRule, bool, error) {
	f.calls++
	return f.rules, f.incomplete, f.err
}

// PLAT-CITR-25.01, PLAT-CITR-25.02, PLAT-CITR-25.03: the account path is
// unavailable before the first check and during drift, recovers on the next
// match with no restart, and a failed review keeps the last result. Each
// check publishes one fact and sets the gauge.
//
// Verifies: PLAT-CITR-25.01, PLAT-CITR-25.02, PLAT-CITR-25.03
func TestRightsCheckTransitions(t *testing.T) {
	logs := &bytes.Buffer{}
	reg := prometheus.NewRegistry()
	metrics, err := NewMetricsProbe(reg)
	if err != nil {
		t.Fatal(err)
	}
	reviewer := &fakeReviewer{rules: []ResourceRule{needed}}
	check := &RightsCheck{
		Namespace: "hypershell-psa", Reviewer: reviewer,
		Probe:  FanOut{LogProbe{Logger: slog.New(slog.NewJSONHandler(logs, nil))}, metrics},
		Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	gauge := func() float64 {
		m := &dto.Metric{}
		if err := metrics.drift.Write(m); err != nil {
			t.Fatal(err)
		}
		return m.GetGauge().GetValue()
	}
	lastFact := func() map[string]any {
		lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
		var rec map[string]any
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &rec); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	if check.Passing() {
		t.Fatal("passing before the first check")
	}
	steps := []struct {
		name    string
		set     func()
		result  string
		passing bool
		gauge   float64
		names   string
	}{
		{"25.01 the needed right alone", func() {}, RightsMatch, true, 0, ""},
		{"25.02 get secrets added", func() {
			reviewer.rules = []ResourceRule{needed, {Verbs: []string{"get"}, APIGroups: []string{""}, Resources: []string{"secrets"}}}
		}, RightsDrift, false, 1, "get secrets"},
		{"a timeout keeps drift", func() { reviewer.err = context.DeadlineExceeded }, RightsUnknown, false, 1, ""},
		{"25.02 right removed recovers", func() { reviewer.err = nil; reviewer.rules = []ResourceRule{needed} }, RightsMatch, true, 0, ""},
		{"a timeout keeps the match", func() { reviewer.err = errors.New("connection refused") }, RightsUnknown, true, 0, ""},
		{"25.03 Role deleted", func() { reviewer.err = nil; reviewer.rules = []ResourceRule{basicUser} }, RightsDrift, false, 1, "create serviceaccounts/token"},
		{"25.03 Role restored", func() { reviewer.rules = []ResourceRule{needed} }, RightsMatch, true, 0, ""},
		{"a Forbidden review is drift", func() { reviewer.err = ErrRulesReviewForbidden }, RightsDrift, false, 1, "create serviceaccounts/token"},
	}
	for _, s := range steps {
		s.set()
		if got := check.CheckOnce(context.Background()); got != s.result {
			t.Fatalf("%s: result %s, want %s", s.name, got, s.result)
		}
		if check.Passing() != s.passing || gauge() != s.gauge {
			t.Fatalf("%s: passing %v gauge %v, want %v and %v", s.name, check.Passing(), gauge(), s.passing, s.gauge)
		}
		fact := lastFact()
		if fact["event"] != NamespaceRightsEvent || fact["result"] != s.result || fact["namespace"] != "hypershell-psa" {
			t.Fatalf("%s: fact %v", s.name, fact)
		}
		if s.names != "" && !strings.Contains(logs.String(), s.names) {
			t.Fatalf("%s: the fact does not name %q", s.name, s.names)
		}
	}

	reviewer.err = nil
	reviewer.incomplete = true
	check.CheckOnce(context.Background())
	if fact := lastFact(); fact["incomplete"] != true || fact["result"] != RightsMatch {
		t.Fatalf("incomplete review fact = %v", fact)
	}
}

// PLAT-CITR-25: the account path answers 503 account_rights_drift before
// the CI token is verified while the check does not pass; the CITrust path
// does not depend on it.
//
// Verifies: PLAT-CITR-25.02, PLAT-CITR-25.04
func TestAccountPathWaitsForRights(t *testing.T) {
	h := newHarness(t)
	h.rights.passing.Store(false)
	rec := h.post(reqBody("github-actions", "not-even-a-jwt", AudienceManagement, "ci-bot"))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"ci_broker_unavailable"`) {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if f := h.lastFact(); f.Outcome != outcomeUnavailable || f.Reason != reasonAccountRightsDrift || f.Path != pathServiceAccount {
		t.Fatalf("fact = %+v", f)
	}
	if len(h.keycloak.forms) != 0 || len(h.k8s.calls) != 0 || h.used.count() != 0 {
		t.Fatal("a dependency was called")
	}
	if rec := h.post(reqBody("github-actions", h.token(githubClaims()), "gw-1", "")); rec.Code != http.StatusOK {
		t.Fatalf("CITrust path status = %d", rec.Code)
	}
	h.broker.Rights = nil
	if rec := h.post(reqBody("github-actions", h.token(githubClaims()), AudienceManagement, "ci-bot")); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no completed check: status = %d", rec.Code)
	}
	h.broker.Rights = h.rights
	h.rights.passing.Store(true)
	if rec := h.post(reqBody("github-actions", h.token(githubClaims()), AudienceManagement, "ci-bot")); rec.Code != http.StatusOK {
		t.Fatalf("after a match: status = %d", rec.Code)
	}
}

// PLAT-CITR-25: the SelfSubjectRulesReview request and the parsing of its
// answer; a 403 is ErrRulesReviewForbidden.
func TestRulesReviewClient(t *testing.T) {
	credential := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(credential, []byte("api-server-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotPath, gotAuth string
	var gotBody rulesReview
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"status":{"resourceRules":[{"verbs":["create"],"apiGroups":[""],"resources":["serviceaccounts/token"]}],"incomplete":true}}`)
	}))
	defer srv.Close()
	c := &tokenRequestClient{baseURL: srv.URL, tokenFile: credential, client: srv.Client()}
	rules, incomplete, err := c.RulesReview(context.Background(), "hypershell-psa")
	if err != nil || !incomplete || !reflect.DeepEqual(rules, []ResourceRule{needed}) {
		t.Fatalf("rules %+v incomplete %v err %v", rules, incomplete, err)
	}
	if gotPath != "/apis/authorization.k8s.io/v1/selfsubjectrulesreviews" || gotAuth != "Bearer api-server-token" ||
		gotBody.Kind != "SelfSubjectRulesReview" || gotBody.Spec.Namespace != "hypershell-psa" {
		t.Fatalf("path %q auth %q body %+v", gotPath, gotAuth, gotBody)
	}
	forbidden := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer forbidden.Close()
	c = &tokenRequestClient{baseURL: forbidden.URL, tokenFile: credential, client: forbidden.Client()}
	if _, _, err := c.RulesReview(context.Background(), "hypershell-psa"); !errors.Is(err, ErrRulesReviewForbidden) {
		t.Fatalf("err = %v, want ErrRulesReviewForbidden", err)
	}
}

// failingKubernetes is a KubernetesAPI whose rules review always fails.
type failingKubernetes struct{ fakeReviewer }

func (failingKubernetes) CreateToken(context.Context, string, string, []string, int64) (string, error) {
	return "", errors.New("not used")
}

// PLAT-CITR-25: the drift gauge is 1 from the start until a check reports a
// match. It stays 1 when the Kubernetes client cannot be built (and an
// unknown fact is published) and while every review fails, so an alert on
// drift fires although the account path never became available.
//
// Verifies: PLAT-CITR-25.04
func TestStartRightsCheckGaugeBeforeFirstMatch(t *testing.T) {
	newProbes := func(t *testing.T) (*MetricsProbe, *bytes.Buffer, FanOut, func() float64) {
		t.Helper()
		metrics, err := NewMetricsProbe(prometheus.NewRegistry())
		if err != nil {
			t.Fatal(err)
		}
		logs := &bytes.Buffer{}
		gauge := func() float64 {
			m := &dto.Metric{}
			if err := metrics.drift.Write(m); err != nil {
				t.Fatal(err)
			}
			return m.GetGauge().GetValue()
		}
		return metrics, logs, FanOut{LogProbe{Logger: slog.New(slog.NewJSONHandler(logs, nil))}, metrics}, gauge
	}

	t.Run("no Kubernetes client", func(t *testing.T) {
		metrics, logs, probes, gauge := newProbes(t)
		broker := &Broker{}
		startRightsCheck(t.Context(), "hypershell-psa", broker, probes, metrics, func() (KubernetesAPI, error) {
			return nil, errors.New("not in a cluster")
		})
		if gauge() != 1 {
			t.Fatalf("gauge = %v, want 1", gauge())
		}
		if broker.Rights != nil || broker.ServiceAccounts != nil {
			t.Fatal("the account path must stay unavailable without a Kubernetes client")
		}
		var fact map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &fact); err != nil {
			t.Fatalf("fact: %v (%q)", err, logs.String())
		}
		if fact["event"] != NamespaceRightsEvent || fact["result"] != RightsUnknown || fact["namespace"] != "hypershell-psa" {
			t.Fatalf("fact = %v", fact)
		}
	})

	t.Run("every review fails", func(t *testing.T) {
		metrics, _, probes, gauge := newProbes(t)
		broker := &Broker{}
		k8s := &failingKubernetes{fakeReviewer{err: errors.New("connection refused")}}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		check := &RightsCheck{Namespace: "hypershell-psa", Reviewer: k8s, Probe: probes, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
		metrics.RightsUnverified()
		if got := check.CheckOnce(ctx); got != RightsUnknown {
			t.Fatalf("result = %s, want unknown", got)
		}
		if gauge() != 1 || check.Passing() {
			t.Fatalf("gauge %v passing %v, want 1 and false", gauge(), check.Passing())
		}
		// startRightsCheck wires the check and sets the gauge to 1.
		startRightsCheck(ctx, "hypershell-psa", broker, probes, metrics, func() (KubernetesAPI, error) { return k8s, nil })
		if broker.Rights == nil || broker.Rights.Passing() || gauge() != 1 {
			t.Fatalf("after start: rights %v gauge %v, want a non-passing check and 1", broker.Rights, gauge())
		}
	})
}
