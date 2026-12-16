package apps

import (
	"context"
	"errors"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
)

// Verifies: OSG-SVCX-04.01, OSG-SVCX-04.02, OSG-SVCX-04.03, OSG-SVCX-02.03
func TestActivationDecidesTheExposureOfAGatewayWithoutAChoice(t *testing.T) {
	const ns = "openshell-aabbccddeeff0011"
	t.Cleanup(func() { ForgetActivation(ns) })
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

// restartActivations simulates a controller restart: nothing is cached, and
// resolve derives the activation from the deployed release.
func restartActivations(t *testing.T, ns string, resolve ActivationResolver) {
	t.Helper()
	ForgetActivation(ns)
	SetActivationResolver(resolve)
	t.Cleanup(func() {
		SetActivationResolver(nil)
		ForgetActivation(ns)
	})
}

// Verifies: OSG-SVCX-04, OSG-SVCX-03
func TestRestartedControllerResumesActivationFromTheDeployedRelease(t *testing.T) {
	const ns = "openshell-aabbccddeeff0022"
	ctx := context.Background()
	t.Run("deployed exposure keys resume as activated", func(t *testing.T) {
		reads := 0
		restartActivations(t, ns, func(context.Context, string) (bool, error) { reads++; return true, nil })
		if on, known := resumeActivation(ctx, ns); !on || !known {
			t.Fatalf("resumed %v known %v, want activated", on, known)
		}
		// The derived activation is cached; the release is read once.
		if on, known := resumeActivation(ctx, ns); !on || !known || reads != 1 {
			t.Fatalf("second read %v %v after %d reads", on, known, reads)
		}
		if a, ok := ActivationOf(ns); !ok || a.State != stateEnabled {
			t.Fatalf("recorded %+v %v, want enabled", a, ok)
		}
	})
	t.Run("no exposure keys resume as not activated", func(t *testing.T) {
		restartActivations(t, ns, func(context.Context, string) (bool, error) { return false, nil })
		if on, known := resumeActivation(ctx, ns); on || !known {
			t.Fatalf("resumed %v known %v, want not activated", on, known)
		}
		if _, ok := ActivationOf(ns); ok {
			t.Fatal("a not activated gateway must not look evaluated to the runtime")
		}
	})
	t.Run("unreadable release is neither served nor withdrawn", func(t *testing.T) {
		restartActivations(t, ns, func(context.Context, string) (bool, error) { return false, errors.New("helm storage unavailable") })
		if on, known := resumeActivation(ctx, ns); on || known {
			t.Fatalf("resumed %v known %v, want unknown", on, known)
		}
		if _, ok := activations.Load(ns); ok {
			t.Fatal("a failed read must not be cached")
		}
	})
	t.Run("the reconciler's evaluation wins over the durable read", func(t *testing.T) {
		restartActivations(t, ns, func(context.Context, string) (bool, error) {
			t.Fatal("an evaluated gateway must not be read back")
			return false, nil
		})
		ClearActivation(ns)
		if on, known := resumeActivation(ctx, ns); on || !known {
			t.Fatalf("cleared gateway resumed %v %v", on, known)
		}
		RecordActivation(ns, Activation{State: "unsupported", Reason: "image_digest_changed"})
		if on, known := resumeActivation(ctx, ns); on || !known {
			t.Fatalf("unsupported gateway resumed %v %v", on, known)
		}
	})
	t.Run("without a resolver an uncached gateway is not activated", func(t *testing.T) {
		restartActivations(t, ns, nil)
		if on, known := resumeActivation(ctx, ns); on || !known {
			t.Fatalf("resumed %v known %v", on, known)
		}
	})
}

// absentChoiceConn answers SyncServices with no recorded exposure choice and
// stops the sync loop after the first reply.
type absentChoiceConn struct {
	stop context.CancelFunc
}

func (a absentChoiceConn) Invoke(_ context.Context, method string, _, reply any, _ ...grpc.CallOption) error {
	if method != pb.GatewayService_SyncServices_FullMethodName {
		return errors.New("unexpected method " + method)
	}
	*reply.(*pb.SyncServicesResponse) = pb.SyncServicesResponse{}
	a.stop()
	return nil
}

func (absentChoiceConn) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("no streams")
}

// Verifies: OSG-SVCX-04, OSG-SVCX-05
func TestRestartedSyncNeitherServesNorWithdrawsAnUnresolvedActivation(t *testing.T) {
	const ns = "openshell-aabbccddeeff0033"
	for _, tc := range []struct {
		name              string
		resolve           ActivationResolver
		enabled, disabled bool
	}{
		{name: "activated", resolve: func(context.Context, string) (bool, error) { return true, nil }, enabled: true},
		{name: "not activated", resolve: func(context.Context, string) (bool, error) { return false, nil }, disabled: true},
		{name: "unreadable", resolve: func(context.Context, string) (bool, error) { return false, errors.New("helm storage unavailable") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restartActivations(t, ns, tc.resolve)
			c := &controller{enabled: map[string]bool{}, disabled: map[string]bool{}, connected: map[string]bool{}, public: map[string]string{}, index: map[string]route{}, views: map[string][]route{}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			g := Gateway{Name: "gw", GatewayNamespace: ns}
			c.sync(ctx, absentChoiceConn{stop: cancel}, g)
			if c.enabled[g.Name] != tc.enabled || c.disabled[g.Name] != tc.disabled {
				t.Fatalf("enabled %v disabled %v, want %v %v", c.enabled[g.Name], c.disabled[g.Name], tc.enabled, tc.disabled)
			}
		})
	}
}
