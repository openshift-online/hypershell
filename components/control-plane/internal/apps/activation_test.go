package apps

import (
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// Verifies: OSG-SVCX-04.01, OSG-SVCX-04.02, OSG-SVCX-04.03, OSG-SVCX-02.03
func TestActivationDecidesTheExposureOfAGatewayWithoutAChoice(t *testing.T) {
	const ns = "openshell-aabbccddeeff0011"
	t.Cleanup(func() { ClearActivation(ns) })
	disabled := routingDisabled
	off := false
	on := true
	cases := []struct {
		name       string
		desired    *bool
		activation *Activation
		unmet      string
		state      string
		reason     string
		serves     bool
	}{
		{name: "absent, not evaluated", state: "not_evaluated", reason: ReasonEvaluationPending, serves: true},
		{name: "absent, activated", activation: &Activation{State: stateEnabled}, state: "enabling", reason: ReasonRoutesPending, serves: true},
		{name: "absent, activated, gate unmet", activation: &Activation{State: stateEnabled}, unmet: ReasonIngressNotConfigured, state: "unavailable", reason: ReasonIngressNotConfigured, serves: true},
		{name: "absent, ingress missing", activation: &Activation{State: "unavailable", Reason: ReasonIngressNotConfigured}, unmet: ReasonIngressNotConfigured, state: "unavailable", reason: ReasonIngressNotConfigured},
		{name: "absent, unsupported", activation: &Activation{State: "unsupported", Reason: "image_digest_changed"}, state: "unsupported", reason: "image_digest_changed"},
		{name: "stored true, unsupported", desired: &on, activation: &Activation{State: "unsupported", Reason: "rendered_diff_not_approved"}, state: "unsupported", reason: "rendered_diff_not_approved"},
		{name: "stored false keeps disabled", desired: &off, activation: &Activation{State: stateEnabled}, state: "disabled", serves: true},
	}
	for _, tc := range cases {
		ClearActivation(ns)
		if tc.activation != nil {
			RecordActivation(ns, *tc.activation)
		}
		rec := recordOf(&pb.Gateway{Namespace: ns, GatewayServiceRouting: &disabled, ServiceDiscoveryEnabled: tc.desired})
		state, reason, ok := observe(rec, tc.unmet)
		if !ok || state != tc.state || reason != tc.reason {
			t.Errorf("%s: observed %q %q %v, want %q %q", tc.name, state, reason, ok, tc.state, tc.reason)
		}
		if rec.serves() != tc.serves {
			t.Errorf("%s: serves %v, want %v", tc.name, rec.serves(), tc.serves)
		}
	}
	// A legacy gateway is never activated.
	ClearActivation(ns)
	legacy := routingLegacy
	if _, reason, _ := observe(recordOf(&pb.Gateway{Namespace: ns, GatewayServiceRouting: &legacy}), ""); reason != ReasonCutoverAvailable {
		t.Errorf("legacy gateway reason %q", reason)
	}
}
