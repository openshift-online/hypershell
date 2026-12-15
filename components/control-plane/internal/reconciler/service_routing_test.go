package reconciler

import (
	"context"
	"errors"
	"k8s.io/client-go/kubernetes/fake"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/servicerouting"
)

type routingDecision struct {
	namespace string
	render    bool
}

// fakeRoutingHelm is the Helm surface of the routing record: a deployed
// release (or a read error) and every decision the reconciler sets.
type fakeRoutingHelm struct {
	release   *helm.DeployedRelease
	readErr   error
	decisions []routingDecision
	upgrades  int
}

func (f *fakeRoutingHelm) GetDeployedRelease(context.Context, string) (*helm.DeployedRelease, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.release, nil
}

func (f *fakeRoutingHelm) ChartMetadata(context.Context) (string, string, error) {
	return "openshell-gateway", "0.1.12", nil
}

func (f *fakeRoutingHelm) Upgrade(context.Context, string, map[string]interface{}) error {
	f.upgrades++
	return nil
}

func (f *fakeRoutingHelm) SetServiceRoutingDecision(namespace string, render bool) {
	f.decisions = append(f.decisions, routingDecision{namespace, render})
}

func (f *fakeRoutingHelm) ClearServiceRoutingDecision(string) {}

// deployedWithRouting is a gateway release from before service exposure:
// chart 0.1.9 with routing on, explicitly or by the chart default.
func deployedWithRouting(explicit bool) *helm.DeployedRelease {
	values := map[string]interface{}{}
	if explicit {
		helm.SetValue(values, true, helm.GatewayServiceRoutingPath...)
	}
	return &helm.DeployedRelease{Name: helm.ReleaseName, Namespace: rolloutNamespace, Chart: "openshell-gateway", ChartVersion: "0.1.9", Revision: 3, Status: "deployed", Values: values}
}

// Verifies: OSG-SVXT-01.01, OSG-SVXT-01.05, OSG-SVXT-03.01
func TestLegacyGatewayKeepsRoutingThroughUnrelatedProvisioning(t *testing.T) {
	legacy := servicerouting.RecordLegacy
	for _, tc := range []struct {
		name     string
		record   *string
		explicit bool
		reported string
	}{
		{"legacy record, explicit value", &legacy, true, ""},
		{"legacy record, implicit chart default", &legacy, false, ""},
		{"absent record is established as legacy", nil, true, servicerouting.RecordLegacy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, client := newRolloutReconciler(t, "gw-legacy", hashOf(t, "700m"), "700m")
			h := &fakeRoutingHelm{release: deployedWithRouting(tc.explicit)}
			r.serviceRoutingHelmOverride = h
			event := runningGatewayEvent("gw-legacy")
			mode := managedWorkspaceMode
			event.Resource.WorkspaceMode = &mode
			event.Resource.GatewayServiceRouting = tc.record
			// An unrelated desired change (for example a resource update) opens
			// a full provisioning pass before any cutover.
			event.Resource.Generation = 2
			err := r.Handle(context.Background(), event)
			if !errors.Is(err, errReachedApply) {
				t.Fatalf("the pass must proceed to apply, got %v", err)
			}
			if len(h.decisions) != 1 || h.decisions[0] != (routingDecision{rolloutNamespace, true}) {
				t.Fatalf("decisions %+v: a legacy gateway must render routing true explicitly", h.decisions)
			}
			if h.upgrades != 0 {
				t.Fatalf("no routing-only upgrade may run before a cutover, got %d", h.upgrades)
			}
			var reported []string
			for _, rep := range client.routingReports {
				if rep.GetGatewayServiceRouting() != "" {
					reported = append(reported, rep.GetGatewayServiceRouting())
				}
			}
			if tc.reported == "" && len(reported) != 0 || tc.reported != "" && (len(reported) != 1 || reported[0] != tc.reported) {
				t.Fatalf("reported records %v, want %q", reported, tc.reported)
			}
		})
	}
}

// Verifies: OSG-SVXT-01.03
func TestUnknownDeployedRoutingDefersTheChange(t *testing.T) {
	legacy := servicerouting.RecordLegacy
	for _, record := range []*string{&legacy, nil} {
		r, client := newRolloutReconciler(t, "gw-unknown", hashOf(t, "700m"), "700m")
		h := &fakeRoutingHelm{readErr: errors.New("helm storage unavailable")}
		r.serviceRoutingHelmOverride = h
		event := runningGatewayEvent("gw-unknown")
		mode := managedWorkspaceMode
		event.Resource.WorkspaceMode = &mode
		event.Resource.GatewayServiceRouting = record
		event.Resource.Generation = 2
		err := r.Handle(context.Background(), event)
		if err == nil || errors.Is(err, errReachedApply) {
			t.Fatalf("record %v: an unknown deployed value must defer the change with a retryable error, got %v", record, err)
		}
		if len(h.decisions) != 0 || h.upgrades != 0 {
			t.Fatalf("record %v: deferred change set %d decisions and ran %d upgrades", record, len(h.decisions), h.upgrades)
		}
		// The only write is the pending condition; observed_generation stays.
		for _, req := range client.requests {
			if req.ObservedGeneration != nil || len(req.GetProvisioningConditions()) == 0 {
				t.Fatalf("record %v: deferred change wrote more than its condition: %+v", record, req)
			}
		}
		var deferred bool
		for _, rep := range client.routingReports {
			if rep.GetGatewayServiceRouting() != "" {
				t.Fatalf("record %v: no record may be established from an unknown value: %+v", record, rep)
			}
			deferred = deferred || rep.GetExposureState() == servicerouting.ExposureUnavailable && rep.GetExposureReason() == servicerouting.ReasonStateUnknown
		}
		if !deferred {
			t.Fatalf("record %v: reports %+v, want unavailable/%s", record, client.routingReports, servicerouting.ReasonStateUnknown)
		}
	}
}

// Verifies: OSG-SVXT-01.02
func TestDisabledGatewayRendersRoutingOffWithoutReadingTheRelease(t *testing.T) {
	r, _ := newRolloutReconciler(t, "gw-disabled", hashOf(t, "700m"), "700m")
	h := &fakeRoutingHelm{readErr: errors.New("must not be needed for the render decision")}
	r.serviceRoutingHelmOverride = h
	r.routingConfirmedOff.Store(rolloutNamespace, struct{}{})
	event := runningGatewayEvent("gw-disabled")
	mode := managedWorkspaceMode
	disabled := servicerouting.RecordDisabled
	event.Resource.WorkspaceMode = &mode
	event.Resource.GatewayServiceRouting = &disabled
	event.Resource.Generation = 2
	if err := r.Handle(context.Background(), event); !errors.Is(err, errReachedApply) {
		t.Fatalf("Handle: %v", err)
	}
	if len(h.decisions) != 1 || h.decisions[0].render {
		t.Fatalf("decisions %+v, want a single false", h.decisions)
	}
}

// Verifies: OSG-SVXT-01.04
func TestOnlyDirectPathGatewaysGetApplicationListenerKeys(t *testing.T) {
	legacy, disabled := servicerouting.RecordLegacy, servicerouting.RecordDisabled
	for _, tc := range []struct {
		name   string
		record *string
		phase  string
		want   bool
	}{
		{"absent record", nil, "", false},
		{"legacy record with discovery on", &legacy, "", false},
		{"legacy record with a blocked cutover", &legacy, servicerouting.PhaseBlocked, false},
		{"cutover requested", &legacy, servicerouting.PhaseRequested, false},
		{"cutover switching", &disabled, servicerouting.PhaseSwitching, false},
		{"cutover completed", &disabled, servicerouting.PhaseCompleted, true},
		{"new managed gateway", &disabled, "", true},
	} {
		gw := &pb.Gateway{GatewayServiceRouting: tc.record, ServiceRoutingCutoverPhase: tc.phase}
		if got := servesApplicationRoutes(gw); got != tc.want {
			t.Errorf("%s: servesApplicationRoutes = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Verifies: OSG-SVXT-01.03
func TestRoutingReadRecoveryPreservesProvisioning(t *testing.T) {
	r, client := newRolloutReconciler(t, "gw-recovery", hashOf(t, "700m"), "700m")
	gw := runningGatewayEvent("gw-recovery").Resource
	original := &pb.ProvisioningCondition{Type: "GatewayDeployed", Message: "ready", ConditionStatus: pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE}
	gw.ProvisioningConditions = []*pb.ProvisioningCondition{original}
	for _, known := range []bool{false, false, true, true} {
		if err := r.routingCondition(t.Context(), "gw-recovery", gw, known); err != nil {
			t.Fatal(err)
		}
		if len(gw.ProvisioningConditions) != 2 || gw.ProvisioningConditions[0] != original || original.Message != "ready" {
			t.Fatal("changed deployment health")
		}
	}
	if len(client.requests) != 2 || gw.ProvisioningConditions[1].ConditionStatus != original.ConditionStatus {
		t.Fatal("routing condition failed to converge")
	}
}

// Verifies: OSG-SVXT-01.07
func TestInterruptedInstallRouting(t *testing.T) {
	legacy := servicerouting.RecordLegacy
	for _, record := range []*string{nil, &legacy} {
		r, _ := newRolloutReconciler(t, "gw-empty", hashOf(t, "700m"), "700m")
		gw := runningGatewayEvent("gw-empty").Resource
		gw.GatewayServiceRouting = record
		r.serviceRoutingHelmOverride = &fakeRoutingHelm{}
		if _, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); err == nil {
			t.Fatal("ignored surviving deployment")
		}
		r.policyKubeOverride = fake.NewSimpleClientset()
		if _, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, false); err == nil {
			t.Fatal("exposure alone must not choose an install value")
		}
		got, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true)
		if err != nil || got != (record != nil) {
			t.Fatalf("render=%v err=%v", got, err)
		}
	}
}
