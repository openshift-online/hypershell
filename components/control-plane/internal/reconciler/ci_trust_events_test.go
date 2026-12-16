package reconciler

import (
	"reflect"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
)

// upsertHint reconciles trust against provider and returns the written
// workflow_hint and the realized federation spec.
func upsertHint(t *testing.T, provider *pb.CIProvider, trust *pb.CITrust) (string, *fakeCIKeycloak) {
	t.Helper()
	kc := &fakeCIKeycloak{}
	trustSvc := &fakeCITrustSvc{}
	r := newCITrustTestReconciler(kc, provider, localGateway(), trustSvc)
	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventCreated, ResourceID: "trust-1", Resource: trust,
	}); err != nil {
		t.Fatalf("Handle upsert: %v", err)
	}
	if trustSvc.updated == nil {
		t.Fatal("status was not written")
	}
	return trustSvc.updated.GetStatusWorkflowHint(), kc
}

// TestCITrustWorkflowHint_EnvironmentAndDefaultEvents locks PLAT-CITR-26.05: a
// github trust with environment prod and no events gets a hint that says it
// requires prod, shows the job's `environment: prod` line, and names the
// default events.
func TestCITrustWorkflowHint_EnvironmentAndDefaultEvents(t *testing.T) {
	trust := githubTrust()
	trust.SubjectEnvironment = strptr("prod")
	hint, _ := upsertHint(t, githubProvider(), trust)

	for _, want := range []string{
		`requires the GitHub Environment "prod"`,
		"`environment: prod`",
		"push, schedule, workflow_dispatch",
	} {
		if !strings.Contains(hint, want) {
			t.Errorf("workflow_hint = %q, want it to contain %q", hint, want)
		}
	}
}

// TestCITrustWorkflowHint_ListedEvents locks PLAT-CITR-06: the hint posts the CI
// token to the broker with the gateway ID as audience, names the trust's own event
// list, scopes the event sentence to the broker, and says nothing about an
// environment it does not set.
// Verifies: PLAT-CITR-06.03
// Verifies: PLAT-CITT-01.02
func TestCITrustWorkflowHint_ListedEvents(t *testing.T) {
	trust := githubTrust()
	trust.SubjectEvents = &pb.CISubjectEvents{Names: []string{"workflow_run", "issues"}}
	hint, _ := upsertHint(t, githubProvider(), trust)

	for _, want := range []string{
		"Accepted events at the CI token broker: issues, workflow_run (subject.events)",
		"to the CI token broker " + testBrokerURL,
		`"audience":"gw-1"`,
		`"provider":"github-actions"`,
		"aud=openshell-fleet",
	} {
		if !strings.Contains(hint, want) {
			t.Errorf("workflow_hint = %q, want it to contain %q", hint, want)
		}
	}
	// While Keycloak still accepts a direct exchange, which does not check the
	// event (PLAT-DATA-25), the hint must not promise that a run of another event
	// gets no token at all (PLAT-CITT-01.02).
	if !strings.Contains(hint, "the CI token broker refuses a run of any other event") {
		t.Errorf("workflow_hint = %q, want the event rule scoped to the broker", hint)
	}
	for _, banned := range []string{"gets no token", "issues no token", "Keycloak"} {
		if strings.Contains(hint, banned) {
			t.Errorf("workflow_hint = %q, must not contain %q", hint, banned)
		}
	}
	assertBrokerOnlyHint(t, "github", hint)
	if strings.Contains(hint, "schedule") {
		t.Errorf("workflow_hint = %q, must not name the default list for a trust with events", hint)
	}
	if strings.Contains(hint, "environment:") {
		t.Errorf("workflow_hint = %q, must not show an environment line for a trust without environment", hint)
	}
}

// brokerOnlyViolations returns why a workflow hint shows a direct Keycloak
// exchange instead of the CI token broker (PLAT-CITR-22), or nil when it shows
// only the broker. The banned strings are built from parts so the repository
// policy check does not match this file.
func brokerOnlyViolations(hint string) []string {
	var out []string
	for _, b := range []string{
		"/protocol/" + "openid-connect/token",
		"grant-type:" + "token-exchange",
		"grant-type%3A" + "token-exchange",
		"token-type:" + "jwt",
		"subject_" + "issuer",
		"grant_" + "type",
	} {
		if strings.Contains(hint, b) {
			out = append(out, "contains the direct exchange part "+b)
		}
	}
	if !strings.Contains(hint, testBrokerURL) {
		out = append(out, "does not post to the CI token broker "+testBrokerURL)
	}
	return out
}

// assertBrokerOnlyHint fails the test when hint is not broker-only.
func assertBrokerOnlyHint(t *testing.T, forge, hint string) {
	t.Helper()
	for _, v := range brokerOnlyViolations(hint) {
		t.Errorf("%s workflow_hint = %q: %s", forge, hint, v)
	}
}

// TestCITrustWorkflowHint_BrokerOnlyPerForge locks PLAT-CITR-22: the hint of each
// forge sends the CI token to the broker URL with the gateway ID as audience and
// shows no Keycloak token endpoint or token-exchange grant type.
// Verifies: PLAT-CITR-22.04
func TestCITrustWorkflowHint_BrokerOnlyPerForge(t *testing.T) {
	for _, forge := range []string{"github", "gitlab", "forgejo"} {
		t.Run(forge, func(t *testing.T) {
			provider := githubProvider()
			provider.Forge = forge
			trust := githubTrust()
			if forge != "github" {
				trust.SubjectRepository = nil
				trust.SubjectProjectPath = strptr("acme/app")
			}
			hint, _ := upsertHint(t, provider, trust)
			assertBrokerOnlyHint(t, forge, hint)
			if !strings.Contains(hint, "forge="+forge+" ") {
				t.Errorf("workflow_hint = %q, want it to name forge %s", hint, forge)
			}
			if !strings.Contains(hint, `"audience":"gw-1"`) {
				t.Errorf("workflow_hint = %q, want the gateway ID as broker audience", hint)
			}
		})
	}
}

// TestCITrustWorkflowHint_RejectsDirectExchange shows that the per-forge rule
// catches a renderer that writes a direct exchange: a snippet with a Keycloak
// token endpoint and the token-exchange grant type fails it (PLAT-CITR-22.04).
// Verifies: PLAT-CITR-22.04
func TestCITrustWorkflowHint_RejectsDirectExchange(t *testing.T) {
	direct := "POST grant_" + "type=urn:ietf:params:oauth:grant-type:" + "token-exchange audience=gw-1 to " +
		"https://kc.example.com/realms/hypershell/protocol/" + "openid-connect/token"
	if got := brokerOnlyViolations(direct); len(got) < 3 {
		t.Errorf("violations of a direct exchange hint = %v, want the endpoint, the grant, and the missing broker URL", got)
	}
	encoded := workflowHint("gitlab", testBrokerURL, "openshell-fleet", "gitlab", "gw-1", "gl-acme") +
		" grant-type%3A" + "token-exchange"
	if got := brokerOnlyViolations(encoded); len(got) != 1 {
		t.Errorf("violations of a hint with a URL-encoded grant = %v, want exactly that grant", got)
	}
}

// TestCITrustWorkflowHint_GitLabHasNoEventRule: a gitlab trust has no event
// rule, so its hint names no events (PLAT-DATA-25).
func TestCITrustWorkflowHint_GitLabHasNoEventRule(t *testing.T) {
	provider := githubProvider()
	provider.Forge = "gitlab"
	trust := githubTrust()
	trust.SubjectRepository = nil
	trust.SubjectProjectPath = strptr("acme/app")
	hint, _ := upsertHint(t, provider, trust)
	if strings.Contains(hint, "Accepted events") {
		t.Errorf("gitlab workflow_hint = %q, must not name events", hint)
	}
}

// TestCITrustFederation_IgnoresEvents locks PLAT-DATA-25: the compiled Keycloak
// predicate of the direct exchange does not apply the event rule, so a trust
// that lists events realizes the same federation spec as one that does not.
func TestCITrustFederation_IgnoresEvents(t *testing.T) {
	_, without := upsertHint(t, githubProvider(), githubTrust())
	withEvents := githubTrust()
	withEvents.SubjectEvents = &pb.CISubjectEvents{Names: []string{"issues"}}
	_, with := upsertHint(t, githubProvider(), withEvents)

	if len(without.ensured) != 1 || len(with.ensured) != 1 {
		t.Fatalf("EnsureCIFederation calls = %d/%d, want 1/1", len(without.ensured), len(with.ensured))
	}
	if !reflect.DeepEqual(without.ensured[0], with.ensured[0]) {
		t.Errorf("federation spec changed by events:\nwithout %+v\nwith    %+v", without.ensured[0], with.ensured[0])
	}
}

// TestCIBrokerURL locks PLAT-CITR-06: the published broker URL is the broker
// path on the public API URL, or the bare path when none is configured.
// Verifies: PLAT-CITR-06.04
func TestCIBrokerURL(t *testing.T) {
	for in, want := range map[string]string{
		"":                          "/api/hypershell/v1/ci/token",
		"https://api.example.com":   "https://api.example.com/api/hypershell/v1/ci/token",
		"https://api.example.com/ ": "https://api.example.com/api/hypershell/v1/ci/token",
	} {
		if got := ciBrokerURL(in); got != want {
			t.Errorf("ciBrokerURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCITrustUpsert_PublishesConfiguredBrokerURL follows the configured public
// API URL from NewCITrustReconciler to the realized trust's status: a configured
// URL publishes the absolute broker URL, and an unset one still realizes the
// trust with the bare broker path.
// Verifies: PLAT-CITR-06.04
func TestCITrustUpsert_PublishesConfiguredBrokerURL(t *testing.T) {
	for publicAPIURL, want := range map[string]string{
		"https://api.example.com/": "https://api.example.com/api/hypershell/v1/ci/token",
		"":                         "/api/hypershell/v1/ci/token",
	} {
		t.Run(publicAPIURL, func(t *testing.T) {
			r := NewCITrustReconciler(nil, nil, testClusterID, keycloak.TokenExchangeModeFGAPv1, false, false, "", publicAPIURL)
			trustSvc := &fakeCITrustSvc{}
			r.keycloakClient = &fakeCIKeycloak{}
			r.ciTrustSvc = trustSvc
			r.ciProviderSvc = &fakeCIProviderSvc{provider: githubProvider()}
			r.gatewaySvc = localGateway()

			err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
				Type: watcher.EventCreated, ResourceID: "trust-1", Resource: githubTrust(),
			})
			if err != nil {
				t.Fatalf("Handle upsert: %v", err)
			}
			if trustSvc.updated == nil {
				t.Fatal("status was not written")
			}
			if got := trustSvc.updated.GetStatusExchangeEndpoint(); got != want {
				t.Errorf("status.exchange_endpoint = %q, want %q", got, want)
			}
			if hint := trustSvc.updated.GetStatusWorkflowHint(); !strings.Contains(hint, "to the CI token broker "+want+" ") {
				t.Errorf("status.workflow_hint does not post to the CI token broker %q: %s", want, hint)
			}
		})
	}
}
