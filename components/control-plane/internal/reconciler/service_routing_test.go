package reconciler

import (
	"context"
	"errors"
	"fmt"
	"k8s.io/client-go/kubernetes/fake"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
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
	writeAppsConfig(t, configuredIngress)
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
	writeAppsConfig(t, configuredIngress)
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
	writeAppsConfig(t, configuredIngress)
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
	writeAppsConfig(t, configuredIngress)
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

// lostReplyGatewayClient loses the reply of every cutover report although
// the API may have committed it, and serves the API's current record.
type lostReplyGatewayClient struct {
	*applyRecordingGatewayClient
	current *pb.Gateway
	getErr  error
	gets    int
}

func (c *lostReplyGatewayClient) ReportServiceRouting(ctx context.Context, req *pb.ReportServiceRoutingRequest, opts ...grpc.CallOption) (*pb.ReportServiceRoutingResponse, error) {
	if req.GetCutoverPhase() != "" {
		c.routingReports = append(c.routingReports, req)
		return nil, status.Error(codes.DeadlineExceeded, "reply lost")
	}
	return c.applyRecordingGatewayClient.ReportServiceRouting(ctx, req, opts...)
}

func (c *lostReplyGatewayClient) GetGateway(context.Context, *pb.GetGatewayRequest, ...grpc.CallOption) (*pb.GetGatewayResponse, error) {
	c.gets++
	if c.getErr != nil {
		return nil, c.getErr
	}
	return &pb.GetGatewayResponse{Gateway: c.current}, nil
}

// A requested cutover whose switching reply was lost: the API may hold
// disabled with switching while the event still says legacy. The full
// provisioning pass re-reads the record and never renders true from the
// stale event; it renders false for a committed disabled record and defers
// while the outcome is unknown.
// Verifies: OSG-SVXT-01.02, OSG-SVXT-02.04
func TestLostCutoverReplyNeverRendersRoutingOn(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	legacy, disabled := servicerouting.RecordLegacy, servicerouting.RecordDisabled
	for _, tc := range []struct {
		name    string
		current *pb.Gateway
		getErr  error
		// want is the single decision expected; nil means deferred.
		want *bool
	}{
		{"API committed disabled with switching", &pb.Gateway{GatewayServiceRouting: &disabled, ServiceRoutingCutoverPhase: servicerouting.PhaseSwitching}, nil, ptrBool(false)},
		{"API still requested", &pb.Gateway{GatewayServiceRouting: &legacy, ServiceRoutingCutoverPhase: servicerouting.PhaseRequested}, nil, nil},
		{"API unreadable", nil, errors.New("api unavailable"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, recorder := newRolloutReconciler(t, "gw-lost", hashOf(t, "700m"), "700m")
			client := &lostReplyGatewayClient{applyRecordingGatewayClient: recorder, current: tc.current, getErr: tc.getErr}
			r.gatewayClientOverride = client
			h := &fakeRoutingHelm{release: deployedWithRouting(true)}
			r.serviceRoutingHelmOverride = h
			event := runningGatewayEvent("gw-lost")
			mode := managedWorkspaceMode
			event.Resource.WorkspaceMode = &mode
			event.Resource.GatewayServiceRouting = &legacy
			event.Resource.ServiceRoutingCutoverPhase = servicerouting.PhaseRequested
			event.Resource.Generation = 2
			err := r.Handle(context.Background(), event)
			for _, d := range h.decisions {
				if d.render {
					t.Fatalf("decisions %+v: rendered true after a lost cutover reply", h.decisions)
				}
			}
			if client.gets == 0 {
				t.Fatal("the record was not re-read before rendering")
			}
			if tc.want == nil {
				if err == nil || errors.Is(err, errReachedApply) || len(h.decisions) != 0 || h.upgrades != 0 {
					t.Fatalf("want a deferral, got err=%v decisions=%+v upgrades=%d", err, h.decisions, h.upgrades)
				}
				return
			}
			if !errors.Is(err, errReachedApply) || len(h.decisions) != 1 || h.decisions[0].render != *tc.want {
				t.Fatalf("err=%v decisions=%+v, want a single %v", err, h.decisions, *tc.want)
			}
		})
	}
}

func ptrBool(b bool) *bool { return &b }

// releaseWithStatus is a legacy gateway release whose newest revision has
// status and explicit routing value routing.
func releaseWithStatus(status string, routing bool) *helm.DeployedRelease {
	rel := deployedWithRouting(true)
	helm.SetValue(rel.Values, routing, helm.GatewayServiceRoutingPath...)
	rel.Status = status
	return rel
}

// The rendering table decides from the last deployed revision: a failed
// upgrade to false keeps the legacy gateway's deployed true, and a pending
// revision defers the change.
// Verifies: OSG-SVXT-01.01, OSG-SVXT-01.03
func TestRoutingDecisionUsesTheLastDeployedRevision(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	legacy := servicerouting.RecordLegacy
	failed := releaseWithStatus("failed", false)
	failed.LastDeployed = releaseWithStatus("deployed", true)
	for _, tc := range []struct {
		name   string
		rel    *helm.DeployedRelease
		render bool
		defers bool
	}{
		{"deployed", releaseWithStatus("deployed", true), true, false},
		{"failed after deployed on", failed, true, false},
		{"failed without deployed revision", releaseWithStatus("failed", false), false, true},
		{"pending-upgrade", releaseWithStatus("pending-upgrade", false), false, true},
		{"pending-install", releaseWithStatus("pending-install", true), false, true},
		{"pending-rollback", releaseWithStatus("pending-rollback", false), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, client := newRolloutReconciler(t, "gw-status", hashOf(t, "700m"), "700m")
			r.serviceRoutingHelmOverride = &fakeRoutingHelm{release: tc.rel}
			gw := runningGatewayEvent("gw-status").Resource
			gw.GatewayServiceRouting = &legacy
			render, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true)
			if tc.defers {
				if !errors.Is(err, errServiceRoutingUnknown) {
					t.Fatalf("render=%v err=%v, want a deferral", render, err)
				}
			} else if err != nil || render != tc.render {
				t.Fatalf("render=%v err=%v, want %v", render, err, tc.render)
			}
			for _, rep := range client.routingReports {
				if rep.GetGatewayServiceRouting() != "" {
					t.Fatalf("record changed from an unsettled revision: %+v", rep)
				}
			}
		})
	}
}

// An opt-out is confirmed only by a deployed revision: a failed or pending
// revision whose values say false keeps the opt-out retrying.
// Verifies: OSG-SVXT-04.01
func TestOptOutIsConfirmedOnlyByADeployedRevision(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	disabled := servicerouting.RecordDisabled
	for _, status := range []string{"deployed", "failed", "pending-upgrade", "pending-install", "pending-rollback"} {
		t.Run(status, func(t *testing.T) {
			r, _ := newRolloutReconciler(t, "gw-optout", hashOf(t, "700m"), "700m")
			h := &fakeRoutingHelm{release: releaseWithStatus(status, false)}
			r.serviceRoutingHelmOverride = h
			r.policyKubeOverride = fake.NewSimpleClientset()
			gw := runningGatewayEvent("gw-optout").Resource
			mode := managedWorkspaceMode
			gw.WorkspaceMode = &mode
			gw.Namespace = rolloutNamespace
			gw.GatewayServiceRouting = &disabled
			err := r.reconcileServiceRoutingCutover(t.Context(), gw)
			_, confirmed := r.routingConfirmedOff.Load(rolloutNamespace)
			if status == "deployed" {
				if err != nil || !confirmed {
					t.Fatalf("deployed off: err=%v confirmed=%v", err, confirmed)
				}
				return
			}
			if err == nil || confirmed || h.upgrades != 0 {
				t.Fatalf("%s off: err=%v confirmed=%v upgrades=%d", status, err, confirmed, h.upgrades)
			}
		})
	}
}

// Verifies: OSG-SVCX-02.05
func TestInactiveServiceRolloutPreservesRoutingWithoutReports(t *testing.T) {
	for _, excluded := range []bool{false, true} {
		t.Setenv(appsConfigEnv, "")
		r, client := newRolloutReconciler(t, "gw-off", hashOf(t, "700m"), "700m")
		gw := runningGatewayEvent("gw-off").Resource
		mode := managedWorkspaceMode
		gw.WorkspaceMode = &mode
		if excluded {
			writeAppsConfig(t, configuredIngress)
			gw.ServiceExposureReason = "cluster_not_enabled"
		}
		h := &fakeRoutingHelm{release: deployedWithRouting(true)}
		r.serviceRoutingHelmOverride = h
		if err := r.establishServiceRouting(t.Context(), "gw-off", gw, rolloutNamespace); err != nil {
			t.Fatal(err)
		}
		for _, on := range []bool{true, false} {
			helm.SetValue(h.release.Values, on, helm.GatewayServiceRoutingPath...)
			got, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true)
			if err != nil || got != on {
				t.Fatalf("deployed=%v rendered=%v err=%v", on, got, err)
			}
		}
		h.release = nil
		r.policyKubeOverride = fake.NewSimpleClientset()
		if got, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); got || err != nil {
			t.Fatalf("fresh install: %v, %v", got, err)
		}
		if len(client.routingReports) != 0 || h.upgrades != 0 {
			t.Fatal("inactive rollout wrote service state")
		}
	}
}

// neverDeployed is a first install that never reached deployed: the newest
// revision has status and every attempt rendered attempted.
func neverDeployed(status string, attempted helm.RoutingSetting) *helm.DeployedRelease {
	values := map[string]interface{}{}
	if attempted != helm.RoutingUnknown {
		helm.SetValue(values, attempted == helm.RoutingOn, helm.GatewayServiceRoutingPath...)
	}
	return &helm.DeployedRelease{Name: helm.ReleaseName, Namespace: rolloutNamespace, Chart: "openshell-gateway", ChartVersion: "0.1.12", Revision: 1, Status: status, Values: values, NeverDeployed: true, AttemptedRouting: attempted}
}

// A failed or interrupted first install resumes with routing off while
// service exposure is inactive; it never enables legacy routing and sends
// no exposure report. A surviving workload whose attempt rendered routing on
// is genuinely unknown and stays deferred.
// Verifies: OSG-SVXT-01.08, OSG-SVCX-02.05
func TestUnfinishedFirstInstallResumesWhileExposureInactive(t *testing.T) {
	for _, excluded := range []bool{false, true} {
		for _, status := range []string{"failed", "pending-install"} {
			t.Run(fmt.Sprintf("excluded=%v/%s", excluded, status), func(t *testing.T) {
				t.Setenv(appsConfigEnv, "")
				r, client := newRolloutReconciler(t, "gw-first", hashOf(t, "700m"), "700m")
				gw := runningGatewayEvent("gw-first").Resource
				mode := managedWorkspaceMode
				gw.WorkspaceMode = &mode
				if excluded {
					writeAppsConfig(t, configuredIngress)
					gw.ServiceExposureReason = "cluster_not_enabled"
				}
				// The workload of the attempt survives.
				h := &fakeRoutingHelm{release: neverDeployed(status, helm.RoutingOff)}
				r.serviceRoutingHelmOverride = h
				if got, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); got || err != nil {
					t.Fatalf("attempted off: render=%v err=%v, want false and no error", got, err)
				}
				h.release = neverDeployed(status, helm.RoutingOn)
				if _, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); !errors.Is(err, errServiceRoutingUnknown) {
					t.Fatalf("attempted on with a surviving workload must defer, got %v", err)
				}
				// Exposure reconciliation alone never recovers an install.
				h.release = neverDeployed(status, helm.RoutingOff)
				if _, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, false); err == nil {
					t.Fatal("a pass that is not provisioning chose an install value")
				}
				r.policyKubeOverride = fake.NewSimpleClientset()
				for _, attempted := range []helm.RoutingSetting{helm.RoutingOn, helm.RoutingUnknown} {
					h.release = neverDeployed(status, attempted)
					if got, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); got || err != nil {
						t.Fatalf("attempted %v without a workload: render=%v err=%v", attempted, got, err)
					}
				}
				// A recorded legacy decision cannot be rechecked while
				// exposure is inactive: a failed reinstall of an existing
				// gateway defers instead of dropping legacy routing.
				legacy := servicerouting.RecordLegacy
				gw.GatewayServiceRouting = &legacy
				for _, rel := range []*helm.DeployedRelease{neverDeployed(status, helm.RoutingOn), nil} {
					h.release = rel
					if _, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); !errors.Is(err, errServiceRoutingUnknown) {
						t.Fatalf("legacy record, release %v, no workload: must defer, got %v", rel != nil, err)
					}
				}
				if len(client.routingReports) != 0 || h.upgrades != 0 {
					t.Fatalf("inactive exposure sent %d reports and ran %d upgrades", len(client.routingReports), h.upgrades)
				}
			})
		}
	}
}

// With exposure configured, an absent record on a failed or interrupted
// first install whose attempts rendered routing off is established as
// disabled and renders off.
// Verifies: OSG-SVXT-01.08
func TestUnfinishedFirstInstallEstablishesDisabled(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	for _, status := range []string{"failed", "pending-install"} {
		r, client := newRolloutReconciler(t, "gw-first", hashOf(t, "700m"), "700m")
		gw := runningGatewayEvent("gw-first").Resource
		mode := managedWorkspaceMode
		gw.WorkspaceMode = &mode
		r.serviceRoutingHelmOverride = &fakeRoutingHelm{release: neverDeployed(status, helm.RoutingOff)}
		got, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true)
		if got || err != nil {
			t.Fatalf("%s: render=%v err=%v", status, got, err)
		}
		var reported []string
		for _, rep := range client.routingReports {
			if rep.GetGatewayServiceRouting() != "" {
				reported = append(reported, rep.GetGatewayServiceRouting())
			}
		}
		if len(reported) != 1 || reported[0] != servicerouting.RecordDisabled {
			t.Fatalf("%s: reported %v, want disabled", status, reported)
		}
	}
}

// An upgrade or rollback of an existing gateway interrupted by a restart
// keeps the deployed value when it attempted the same value; otherwise the
// value is unknown and the change is deferred.
// Verifies: OSG-SVXT-01.08
func TestInterruptedUpgradeKeepsTheDeployedRouting(t *testing.T) {
	t.Setenv(appsConfigEnv, "")
	for _, status := range []string{"pending-upgrade", "pending-rollback"} {
		r, client := newRolloutReconciler(t, "gw-upgrade", hashOf(t, "700m"), "700m")
		gw := runningGatewayEvent("gw-upgrade").Resource
		pending := deployedWithRouting(true)
		pending.Revision, pending.Status = 4, status
		pending.LastDeployed = deployedWithRouting(true)
		h := &fakeRoutingHelm{release: pending}
		r.serviceRoutingHelmOverride = h
		if got, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); !got || err != nil {
			t.Fatalf("%s attempting the deployed value: render=%v err=%v", status, got, err)
		}
		helm.SetValue(pending.Values, false, helm.GatewayServiceRoutingPath...)
		if _, err := r.resolveServiceRouting(t.Context(), gw, rolloutNamespace, true); !errors.Is(err, errServiceRoutingUnknown) {
			t.Fatalf("%s attempting another value must defer, got %v", status, err)
		}
		if len(client.routingReports) != 0 {
			t.Fatalf("%s: inactive exposure sent %d reports", status, len(client.routingReports))
		}
	}
}

// A deferral reports the routing condition but sends no exposure report
// while exposure is inactive or the cluster is excluded; a configured
// controller reports the unknown state.
// Verifies: OSG-SVCX-02.05, OSG-SVXT-01.03
func TestDeferralReportsExposureOnlyWhenConfigured(t *testing.T) {
	for _, tc := range []struct {
		name     string
		apps     bool
		excluded bool
		reports  int
	}{
		{"exposure off", false, false, 0},
		{"cluster excluded", true, true, 0},
		{"exposure configured", true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(appsConfigEnv, "")
			if tc.apps {
				writeAppsConfig(t, configuredIngress)
			}
			r, client := newRolloutReconciler(t, "gw-defer", hashOf(t, "700m"), "700m")
			gw := runningGatewayEvent("gw-defer").Resource
			if tc.excluded {
				gw.ServiceExposureReason = "cluster_not_enabled"
			}
			gw.ProvisioningConditions = []*pb.ProvisioningCondition{{Type: "Ready", ConditionStatus: conditionStatusToProto(gateway.StatusPending)}}
			err := r.deferServiceRouting(t.Context(), "gw-defer", gw, rolloutNamespace, errServiceRoutingUnknown)
			if !errors.Is(err, errServiceRoutingUnknown) {
				t.Fatalf("deferral must return the retryable cause, got %v", err)
			}
			if len(client.routingReports) != tc.reports {
				t.Fatalf("sent %d exposure reports, want %d", len(client.routingReports), tc.reports)
			}
			if len(client.requests) != 1 {
				t.Fatalf("wrote %d condition updates, want 1", len(client.requests))
			}
			var kinds []string
			for _, c := range client.requests[0].GetProvisioningConditions() {
				kinds = append(kinds, c.GetType())
			}
			if len(kinds) != 2 || kinds[0] != "Ready" || kinds[1] != "ServiceRoutingKnown" {
				t.Fatalf("conditions %v: the deferral must keep the provisioning conditions", kinds)
			}
		})
	}
}
