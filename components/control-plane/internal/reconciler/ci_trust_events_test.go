package reconciler

import (
	"reflect"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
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

// TestCITrustWorkflowHint_ListedEvents locks PLAT-CITR-06: the hint names the
// trust's own event list, and says nothing about an environment it does not set.
// Verifies: PLAT-CITR-06.03
func TestCITrustWorkflowHint_ListedEvents(t *testing.T) {
	trust := githubTrust()
	trust.SubjectEvents = &pb.CISubjectEvents{Names: []string{"workflow_run", "issues"}}
	hint, _ := upsertHint(t, githubProvider(), trust)

	if !strings.Contains(hint, "Accepted events at the CI token broker: issues, workflow_run (subject.events)") {
		t.Errorf("workflow_hint = %q, want it to name the listed events", hint)
	}
	// The direct Keycloak exchange does not apply the event rule (PLAT-DATA-25),
	// so the hint must not promise that a run of another event gets no token there.
	if !strings.Contains(hint, "The direct Keycloak token exchange does not check the event") {
		t.Errorf("workflow_hint = %q, want it to say that the direct exchange does not check events", hint)
	}
	if strings.Contains(hint, "a run of any other event gets no token") {
		t.Errorf("workflow_hint = %q, must not say that every exchange refuses other events", hint)
	}
	if strings.Contains(hint, "schedule") {
		t.Errorf("workflow_hint = %q, must not name the default list for a trust with events", hint)
	}
	if strings.Contains(hint, "environment:") {
		t.Errorf("workflow_hint = %q, must not show an environment line for a trust without environment", hint)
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
