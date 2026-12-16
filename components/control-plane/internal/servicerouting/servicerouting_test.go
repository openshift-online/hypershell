package servicerouting

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

func ptr(s string) *string { return &s }

var (
	gatewayDigest    = "sha256:" + strings.Repeat("a", 64)
	supervisorDigest = "sha256:" + strings.Repeat("b", 64)
	runtimeDigest    = "sha256:" + strings.Repeat("c", 64)
)

// legacyRelease is a deployed release of a gateway created before service
// exposure: an old chart, routing set explicitly on, and every effective
// image pinned by digest.
func legacyRelease(routing interface{}) *helm.DeployedRelease {
	values := map[string]interface{}{
		"gateway":    map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/gateway", "tag": "v0.1.9"}},
		"supervisor": map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/supervisor"}},
		"server":     map[string]interface{}{"drivers": map[string]interface{}{"kubernetes": map[string]interface{}{"workspaceMode": "managed"}}},
	}
	if routing != nil {
		helm.SetValue(values, routing, helm.GatewayServiceRoutingPath...)
	}
	return &helm.DeployedRelease{
		Name: helm.ReleaseName, Namespace: "openshell-0011223344556677", Chart: "openshell-gateway", ChartVersion: "0.1.9", Revision: 7, Status: "deployed",
		Values: values,
		Computed: map[string]interface{}{
			"gateway":        map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/gateway", "digest": gatewayDigest}},
			"supervisor":     map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/supervisor", "tag": "v0.1.9@" + supervisorDigest}},
			"sandboxRuntime": map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/runtime@" + runtimeDigest}},
		},
	}
}

// Verifies: OSG-SVXT-01.01, OSG-SVXT-01.02, OSG-SVXT-01.03, OSG-SVXT-01.05, OSG-SVXT-03
func TestDecideFollowsTheRenderingTable(t *testing.T) {
	legacy, disabled := ptr(RecordLegacy), ptr(RecordDisabled)
	for _, tc := range []struct {
		name     string
		record   *string
		deployed helm.RoutingSetting
		want     Decision
	}{
		// A disabled record renders false whatever the deployment says:
		// no path turns gateway forwarding on again.
		{"disabled, deployed on", disabled, helm.RoutingOn, Decision{Action: ActionRender, Render: false}},
		{"disabled, deployed off", disabled, helm.RoutingOff, Decision{Action: ActionRender, Render: false}},
		{"disabled, unreadable", disabled, helm.RoutingUnknown, Decision{Action: ActionRender, Render: false}},
		// Legacy routing stays on through unrelated provisioning, rendered
		// explicitly so a newer chart default cannot change it.
		{"legacy, deployed on", legacy, helm.RoutingOn, Decision{Action: ActionRender, Render: true}},
		// An existing off setting is never turned on.
		{"legacy, deployed off", legacy, helm.RoutingOff, Decision{Action: ActionRender, Render: false, Report: RecordDisabled}},
		{"legacy, unreadable", legacy, helm.RoutingUnknown, Decision{Action: ActionDefer}},
		{"absent, deployed on", nil, helm.RoutingOn, Decision{Action: ActionEstablish, Report: RecordLegacy}},
		{"absent, deployed off", nil, helm.RoutingOff, Decision{Action: ActionEstablish, Report: RecordDisabled}},
		{"absent, unreadable", nil, helm.RoutingUnknown, Decision{Action: ActionDefer}},
		{"unknown record value", ptr("enabled"), helm.RoutingOn, Decision{Action: ActionDefer}},
	} {
		if got := Decide(tc.record, tc.deployed); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
	if NeedsDeployedValue(disabled) || !NeedsDeployedValue(legacy) || !NeedsDeployedValue(nil) {
		t.Fatal("only a disabled record is decided without reading the deployment")
	}
	for _, tc := range []struct {
		record   *string
		deployed helm.RoutingSetting
		render   bool
		ok       bool
	}{
		{legacy, helm.RoutingOn, true, true},
		{legacy, helm.RoutingOff, false, true},
		{disabled, helm.RoutingOn, false, true},
		{nil, helm.RoutingOn, false, false},
		{legacy, helm.RoutingUnknown, false, false},
	} {
		if render, ok := RenderForRecord(tc.record, tc.deployed); render != tc.render || ok != tc.ok {
			t.Errorf("RenderForRecord(%v, %v) = %v %v", tc.record, tc.deployed, render, ok)
		}
	}
}

// Verifies: OSG-SVXT-01.05
func TestEffectiveRoutingUsesTheDeployedChartDefault(t *testing.T) {
	implicitOld := legacyRelease(nil)
	if got := helm.EffectiveGatewayServiceRouting(implicitOld); got != helm.RoutingOn {
		t.Fatalf("chart 0.1.9 without the value: got %v, want on", got)
	}
	implicitNew := legacyRelease(nil)
	implicitNew.ChartVersion = "0.1.12"
	if got := helm.EffectiveGatewayServiceRouting(implicitNew); got != helm.RoutingOff {
		t.Fatalf("chart 0.1.12 without the value: got %v, want off", got)
	}
	unstamped := legacyRelease(nil)
	unstamped.ChartVersion = "0.0.0"
	if got := helm.EffectiveGatewayServiceRouting(unstamped); got != helm.RoutingUnknown {
		t.Fatalf("unstamped chart: got %v, want unknown", got)
	}
	if got := helm.EffectiveGatewayServiceRouting(legacyRelease("true")); got != helm.RoutingUnknown {
		t.Fatalf("non-boolean value: got %v, want unknown", got)
	}
	// The implicit old default decides legacy, and the pass renders true
	// explicitly.
	if d := Decide(ptr(RecordLegacy), helm.EffectiveGatewayServiceRouting(implicitOld)); !d.Render {
		t.Fatal("an implicit legacy value must render true explicitly")
	}
}

// fakeDeps records every effect of a cutover or opt-out step.
type fakeDeps struct {
	release      *helm.DeployedRelease
	releaseErr   error
	chartName    string
	chartVersion string
	podImageIDs  [][]string
	chartErr     error
	// ingress returns the replacement path check for the nth call (from 1).
	ingress      func(n int) string
	ingressCalls int
	// mutate, when set, runs on the second release read: a change between
	// the proof and its recheck.
	mutate func(*helm.DeployedRelease)
	reads  int
	// applyStatus, when set, is the release status the upgrade leaves.
	applyStatus string
	applied     []map[string]interface{}
	reports     []Report
	stored      Stored
	// bundleErr and renderErr fail the deployed bundle read and the dry-run
	// render; rendered, when set, changes the rendered bundle.
	bundleErr     error
	renderErr     error
	rendered      func(*helm.ReleaseBundle)
	bundleReads   []int
	renderedCalls []map[string]interface{}
}

// testChart is the chart every fake bundle carries unless a test changes it.
func testChart() helm.ChartContent {
	return helm.ChartContent{
		Metadata:  map[string]interface{}{"apiVersion": "v2", "name": "openshell-gateway", "version": "0.1.9"},
		Templates: []helm.ChartFile{{Name: "templates/deployment.yaml", Data: []byte("kind: Deployment\n")}},
		Values:    map[string]interface{}{"gateway": map[string]interface{}{"replicas": float64(1)}},
	}
}

const testManifest = "---\n# Source: openshell/templates/deployment.yaml\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: openshell-gateway\nspec:\n  replicas: 1\n"

// valuesAt returns the values of revision in the fake release history.
func (f *fakeDeps) valuesAt(revision int) map[string]interface{} {
	if f.release.LastDeployed != nil && f.release.LastDeployed.Revision == revision {
		return f.release.LastDeployed.Values
	}
	return f.release.Values
}

func (f *fakeDeps) DeployedBundle(_ context.Context, revision int) (*helm.ReleaseBundle, error) {
	f.bundleReads = append(f.bundleReads, revision)
	if f.bundleErr != nil {
		return nil, f.bundleErr
	}
	return &helm.ReleaseBundle{Revision: revision, Chart: testChart(), Config: f.valuesAt(revision), Manifest: testManifest}, nil
}

func (f *fakeDeps) RenderedBundle(_ context.Context, values map[string]interface{}) (*helm.ReleaseBundle, error) {
	f.renderedCalls = append(f.renderedCalls, values)
	if f.renderErr != nil {
		return nil, f.renderErr
	}
	b := &helm.ReleaseBundle{Revision: f.release.Revision + 1, Chart: testChart(), Config: values, Manifest: testManifest}
	if f.rendered != nil {
		f.rendered(b)
	}
	return b, nil
}

func newFakeDeps(rel *helm.DeployedRelease) *fakeDeps {
	return &fakeDeps{release: rel, chartName: rel.Chart, chartVersion: rel.ChartVersion, podImageIDs: [][]string{{"quay.io/openshell/gateway@" + gatewayDigest}}}
}

func (f *fakeDeps) Report(_ context.Context, r Report) (Stored, error) {
	f.reports = append(f.reports, r)
	if r.CutoverPhase == PhaseSwitching && f.stored.GatewayServiceRouting == nil {
		// The API commits disabled with switching in one write.
		f.stored = Stored{GatewayServiceRouting: ptr(RecordDisabled), CutoverPhase: PhaseSwitching}
	}
	if r.CutoverPhase != "" {
		f.stored.CutoverPhase = r.CutoverPhase
		f.stored.CutoverReason = r.CutoverReason
	}
	return f.stored, nil
}

func (f *fakeDeps) Release(context.Context) (*helm.DeployedRelease, error) {
	f.reads++
	if f.reads == 2 && f.mutate != nil {
		f.mutate(f.release)
	}
	if f.releaseErr != nil {
		return nil, f.releaseErr
	}
	// Each read is its own snapshot, as a real Helm read would be.
	snapshot := *f.release
	return &snapshot, nil
}

func (f *fakeDeps) Chart(context.Context) (string, string, error) {
	return f.chartName, f.chartVersion, f.chartErr
}

func (f *fakeDeps) GatewayPodImageIDs(context.Context) ([][]string, error) {
	return f.podImageIDs, nil
}

func (f *fakeDeps) IngressUnmet(context.Context) string {
	f.ingressCalls++
	if f.ingress == nil {
		return ""
	}
	return f.ingress(f.ingressCalls)
}

func (f *fakeDeps) ApplyRoutingOff(_ context.Context, values map[string]interface{}) error {
	f.applied = append(f.applied, values)
	// The upgrade bumps the revision and stores the new values.
	f.release.Values = values
	f.release.Revision++
	if f.applyStatus != "" {
		f.release.Status = f.applyStatus
	}
	return nil
}

func (f *fakeDeps) phases() []string {
	var out []string
	for _, r := range f.reports {
		if r.CutoverPhase != "" {
			out = append(out, r.CutoverPhase)
		}
	}
	return out
}

// Verifies: OSG-SVXT-02.01
func TestConfirmedCutoverSwitchesOnlyTheRoutingValue(t *testing.T) {
	rel := legacyRelease(true)
	before := legacyRelease(true)
	deps := newFakeDeps(rel)
	out, err := Step(t.Context(), Gateway{Record: ptr(RecordLegacy), Phase: PhaseRequested, ExposureReason: ReasonCutoverAvailable}, deps)
	if err != nil || !out.Done || !out.Applied {
		t.Fatalf("cutover: %+v %v", out, err)
	}
	if got := strings.Join(deps.phases(), ","); got != "switching,completed" {
		t.Fatalf("phases %q: switching must be committed before the change, then completed", got)
	}
	if len(deps.applied) != 1 {
		t.Fatalf("applied %d times", len(deps.applied))
	}
	applied := deps.applied[0]
	if v, _ := helm.LookupValue(applied, helm.GatewayServiceRoutingPath...); v != false {
		t.Fatalf("applied routing %v, want false", v)
	}
	// Only the routing value changed: images, workspace mode and every
	// other user-supplied value are the deployed ones.
	helm.SetValue(before.Values, false, helm.GatewayServiceRoutingPath...)
	if diff := diffPaths(before.Values, applied, ""); len(diff) != 0 {
		t.Fatalf("applied values differ from the deployed values beyond the routing key: %v", diff)
	}
	if rel.Chart != "openshell-gateway" || rel.ChartVersion != "0.1.9" {
		t.Fatalf("chart changed to %s %s", rel.Chart, rel.ChartVersion)
	}
}

// Verifies: OSG-SVXT-02.02
func TestMissingPrerequisiteBlocksTheCutover(t *testing.T) {
	for _, reason := range []string{"application_gateway_not_found", ReasonIngressNotReady} {
		deps := newFakeDeps(legacyRelease(true))
		deps.ingress = func(int) string { return reason }
		// A stale stored observation does not stand in for the fresh check.
		out, err := Step(t.Context(), Gateway{Record: ptr(RecordLegacy), Phase: PhaseRequested, ExposureReason: ReasonCutoverAvailable}, deps)
		if err != nil || !out.Done || out.Applied {
			t.Fatalf("%q: %+v %v", reason, out, err)
		}
		if len(deps.applied) != 0 || len(deps.reports) != 1 || deps.reports[0].CutoverPhase != PhaseBlocked {
			t.Fatalf("%q: applied %d, reports %+v", reason, len(deps.applied), deps.reports)
		}
		if deps.reports[0].CutoverReason != reason {
			t.Fatalf("blocked reason %q, want %q", deps.reports[0].CutoverReason, reason)
		}
		if deps.reports[0].GatewayServiceRouting != "" {
			t.Fatal("a blocked cutover must not change the routing record")
		}
	}
}

// Verifies: OSG-SVXT-02.02, OSG-SVXT-02.05
func TestProofFailureBeforeTheSwitchBlocksWithoutChange(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*helm.DeployedRelease)
		deps   func(*fakeDeps)
		want   string
	}{
		"mutable gateway image": {mutate: nil, deps: func(f *fakeDeps) {
			f.release.Computed["gateway"] = map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/gateway", "tag": "latest"}}
		}, want: ReasonImageEquivalenceUnverified},
		"running gateway has another digest": {deps: func(f *fakeDeps) {
			f.podImageIDs = [][]string{{"quay.io/openshell/gateway@sha256:" + strings.Repeat("d", 64)}}
		}, want: ReasonImageDigestChanged},
		"one gateway pod runs another digest": {deps: func(f *fakeDeps) {
			f.podImageIDs = append(f.podImageIDs, []string{"quay.io/openshell/gateway@sha256:" + strings.Repeat("d", 64)})
		}, want: ReasonImageDigestChanged},
		"release not settled":           {deps: func(f *fakeDeps) { f.release.Status = "pending-upgrade" }, want: ReasonReleaseChanged},
		"controller chart differs":      {deps: func(f *fakeDeps) { f.chartVersion = "0.1.12" }, want: ReasonChartVersionMismatch},
		"release changed between reads": {mutate: func(r *helm.DeployedRelease) { r.Revision++ }, want: ReasonReleaseChanged},
	} {
		deps := newFakeDeps(legacyRelease(true))
		deps.mutate = tc.mutate
		if tc.deps != nil {
			tc.deps(deps)
		}
		out, err := Step(t.Context(), Gateway{Record: ptr(RecordLegacy), Phase: PhaseRequested, ExposureReason: ReasonCutoverAvailable}, deps)
		if err != nil || out.Applied || len(deps.applied) != 0 {
			t.Fatalf("%s: %+v %v applied %d", name, out, err, len(deps.applied))
		}
		if got := strings.Join(deps.phases(), ","); got != PhaseBlocked || deps.reports[0].CutoverReason != tc.want {
			t.Fatalf("%s: phases %q reason %q, want blocked %q", name, got, deps.reports[0].CutoverReason, tc.want)
		}
	}
}

// Verifies: OSG-SVXT-02.04
func TestInterruptedCutoverResumesFromSwitching(t *testing.T) {
	// The controller restarted after committing switching and before the
	// change: it continues from switching and renders only false.
	deps := newFakeDeps(legacyRelease(true))
	deps.stored = Stored{GatewayServiceRouting: ptr(RecordDisabled), CutoverPhase: PhaseSwitching}
	out, err := Step(t.Context(), Gateway{Record: ptr(RecordDisabled), Phase: PhaseSwitching}, deps)
	if err != nil || !out.Done || len(deps.applied) != 1 {
		t.Fatalf("resume: %+v %v applied %d", out, err, len(deps.applied))
	}
	if v, _ := helm.LookupValue(deps.applied[0], helm.GatewayServiceRoutingPath...); v != false {
		t.Fatalf("resumed cutover applied %v", v)
	}
	// A lost reply after the change: the deployed value is already off, so
	// the step completes without a second upgrade.
	deps.reports = nil
	out, err = Step(t.Context(), Gateway{Record: ptr(RecordDisabled), Phase: PhaseSwitching}, deps)
	if err != nil || !out.Done || len(deps.applied) != 1 || strings.Join(deps.phases(), ",") != PhaseCompleted {
		t.Fatalf("repeat: %+v %v applied %d phases %v", out, err, len(deps.applied), deps.phases())
	}
}

// Verifies: OSG-SVXT-02.05
func TestFailedProofDuringSwitchingAppliesNothing(t *testing.T) {
	deps := newFakeDeps(legacyRelease(true))
	deps.stored = Stored{GatewayServiceRouting: ptr(RecordDisabled), CutoverPhase: PhaseSwitching}
	deps.podImageIDs = [][]string{{"quay.io/openshell/gateway@sha256:" + strings.Repeat("e", 64)}}
	out, err := Step(t.Context(), Gateway{Record: ptr(RecordDisabled), Phase: PhaseSwitching}, deps)
	if err != nil || !out.Retry || out.Done || len(deps.applied) != 0 {
		t.Fatalf("switching with a changed digest: %+v %v applied %d", out, err, len(deps.applied))
	}
	last := deps.reports[len(deps.reports)-1]
	if last.CutoverPhase != PhaseSwitching || last.CutoverReason != ReasonImageDigestChanged || last.GatewayServiceRouting != "" {
		t.Fatalf("stalled report %+v: must stay switching with the reason and never touch the record", last)
	}
}

// Verifies: OSG-SVXT-04.01
func TestOptOutTurnsLegacyRoutingOff(t *testing.T) {
	deps := newFakeDeps(legacyRelease(true))
	out, err := OptOut(t.Context(), deps)
	if err != nil || !out.Done || len(deps.applied) != 1 {
		t.Fatalf("opt-out: %+v %v applied %d", out, err, len(deps.applied))
	}
	if helm.EffectiveGatewayServiceRouting(deps.release) != helm.RoutingOff {
		t.Fatal("deployed routing still on after the opt-out")
	}
	if len(deps.reports) != 0 {
		t.Fatalf("a successful opt-out reports nothing extra: %+v", deps.reports)
	}
}

// Verifies: OSG-SVXT-04.02
func TestOptOutWithoutProofStartsNoUpgrade(t *testing.T) {
	deps := newFakeDeps(legacyRelease(true))
	deps.release.Computed["supervisor"] = map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/supervisor", "tag": "v0.1.9"}}
	out, err := OptOut(t.Context(), deps)
	if err != nil || !out.Retry || len(deps.applied) != 0 {
		t.Fatalf("opt-out without proof: %+v %v applied %d", out, err, len(deps.applied))
	}
	if len(deps.reports) != 1 || deps.reports[0].ExposureState != ExposureDisabling || deps.reports[0].ExposureReason != ReasonLegacyForwardingActive {
		t.Fatalf("reports %+v", deps.reports)
	}
	// The next provisioning pass for another change renders false.
	if d := Decide(ptr(RecordDisabled), helm.RoutingOn); d.Render {
		t.Fatal("a later pass must render false")
	}
}

// Verifies: OSG-SVXT-01.03
func TestUnreadableReleaseStallsWithoutApplying(t *testing.T) {
	deps := newFakeDeps(legacyRelease(true))
	deps.releaseErr = errors.New("helm unavailable")
	out, err := OptOut(t.Context(), deps)
	if !out.Retry || len(deps.applied) != 0 || err == nil {
		t.Fatalf("unreadable release: %+v %v applied %d", out, err, len(deps.applied))
	}
	if deps.reports[0].ExposureReason != ReasonLegacyForwardingActive {
		t.Fatalf("reports %+v", deps.reports)
	}
}

// Verifies: OSG-SVXT-02.05
func TestIngressLostBeforeTheSwitchStallsWithoutApplying(t *testing.T) {
	deps := newFakeDeps(legacyRelease(true))
	// Ready when the cutover is requested, lost immediately before the
	// mutation.
	deps.ingress = func(n int) string {
		if n == 1 {
			return ""
		}
		return "application_gateway_not_programmed"
	}
	out, err := Step(t.Context(), Gateway{Record: ptr(RecordLegacy), Phase: PhaseRequested}, deps)
	if err != nil || !out.Retry || out.Applied || len(deps.applied) != 0 {
		t.Fatalf("lost ingress: %+v %v applied %d", out, err, len(deps.applied))
	}
	if got := strings.Join(deps.phases(), ","); got != PhaseSwitching+","+PhaseSwitching {
		t.Fatalf("phases %q, want switching then a stalled switching report", got)
	}
	if last := deps.reports[len(deps.reports)-1]; last.CutoverReason != "application_gateway_not_programmed" {
		t.Fatalf("stalled reason %q", last.CutoverReason)
	}
	// The opt-out withdraws exposure and does not need the replacement path.
	optOut := newFakeDeps(legacyRelease(true))
	optOut.ingress = func(int) string { return "application_gateway_not_programmed" }
	if out, err := OptOut(t.Context(), optOut); err != nil || !out.Done || len(optOut.applied) != 1 {
		t.Fatalf("opt-out: %+v %v applied %d", out, err, len(optOut.applied))
	}
}

// Verifies: OSG-SVXT-02.02
func TestTransientReadFailureRetriesWithoutBlocking(t *testing.T) {
	for name, set := range map[string]func(*fakeDeps){
		"release unreadable": func(f *fakeDeps) { f.releaseErr = errors.New("helm unavailable") },
		"chart unreadable":   func(f *fakeDeps) { f.chartErr = errors.New("helm show chart failed") },
	} {
		deps := newFakeDeps(legacyRelease(true))
		set(deps)
		out, err := Step(t.Context(), Gateway{Record: ptr(RecordLegacy), Phase: PhaseRequested}, deps)
		if err == nil || !out.Retry || out.Done || len(deps.applied) != 0 {
			t.Fatalf("%s: %+v %v applied %d", name, out, err, len(deps.applied))
		}
		if len(deps.reports) != 0 {
			t.Fatalf("%s: a read failure must not block the cutover: %+v", name, deps.reports)
		}
	}
}

// unsettledStatuses are the Helm statuses whose revision values never
// confirm what the gateway runs.
var unsettledStatuses = []string{"failed", "pending-upgrade", "pending-install", "pending-rollback"}

// A failed or pending revision whose values already say false never
// completes a cutover or an opt-out: the step stalls with a retryable
// reason whose recovery text offers no action that renders true or upgrades
// the gateway. Only a deployed revision completes.
// Verifies: OSG-SVXT-02.04, OSG-SVXT-04.01
func TestOnlyADeployedRevisionCompletesTheRoutingChange(t *testing.T) {
	for _, status := range append([]string{"deployed"}, unsettledStatuses...) {
		for _, kind := range []string{"cutover", "opt-out"} {
			t.Run(kind+"/"+status, func(t *testing.T) {
				rel := legacyRelease(false)
				rel.Status = status
				deps := newFakeDeps(rel)
				deps.stored = Stored{GatewayServiceRouting: ptr(RecordDisabled), CutoverPhase: PhaseSwitching}
				var out Outcome
				var err error
				if kind == "cutover" {
					out, err = Step(t.Context(), Gateway{Record: ptr(RecordDisabled), Phase: PhaseSwitching}, deps)
				} else {
					out, err = OptOut(t.Context(), deps)
				}
				if status == "deployed" {
					if err != nil || !out.Done || out.Retry || len(deps.applied) != 0 {
						t.Fatalf("deployed off: %+v %v applied %d", out, err, len(deps.applied))
					}
					return
				}
				if err != nil || out.Done || !out.Retry || out.Reason != ReasonReleaseChanged || len(deps.applied) != 0 {
					t.Fatalf("%s off: %+v %v applied %d", status, out, err, len(deps.applied))
				}
				for _, r := range deps.reports {
					if r.CutoverPhase == PhaseCompleted || r.GatewayServiceRouting != "" {
						t.Fatalf("%s: reported %+v", status, r)
					}
				}
				if kind == "cutover" {
					if last := deps.reports[len(deps.reports)-1]; last.CutoverPhase != PhaseSwitching || last.CutoverReason != ReasonReleaseChanged {
						t.Fatalf("%s: stalled report %+v", status, last)
					}
				}
			})
		}
	}
}

// The configuration-only upgrade leaves a failed or pending revision: the
// switch is not confirmed, so the cutover and the opt-out stay incomplete
// with routing_not_confirmed_off and retry.
// Verifies: OSG-SVXT-02.04, OSG-SVXT-04.01
func TestUnsettledUpgradeDoesNotConfirmRoutingOff(t *testing.T) {
	for _, status := range append([]string{"deployed"}, unsettledStatuses...) {
		for _, kind := range []string{"cutover", "opt-out"} {
			t.Run(kind+"/"+status, func(t *testing.T) {
				deps := newFakeDeps(legacyRelease(true))
				deps.applyStatus = status
				deps.stored = Stored{GatewayServiceRouting: ptr(RecordDisabled), CutoverPhase: PhaseSwitching}
				var out Outcome
				var err error
				if kind == "cutover" {
					out, err = Step(t.Context(), Gateway{Record: ptr(RecordDisabled), Phase: PhaseSwitching}, deps)
				} else {
					out, err = OptOut(t.Context(), deps)
				}
				if len(deps.applied) != 1 {
					t.Fatalf("applied %d", len(deps.applied))
				}
				if status == "deployed" {
					if err != nil || !out.Done {
						t.Fatalf("deployed: %+v %v", out, err)
					}
					return
				}
				if out.Done || !out.Retry || out.Reason != ReasonRoutingNotConfirmedOff {
					t.Fatalf("%s: %+v %v", status, out, err)
				}
				if slices.Contains(deps.phases(), PhaseCompleted) {
					t.Fatalf("%s: completed %v", status, deps.phases())
				}
			})
		}
	}
}

// A failed attempt of the routing-off upgrade is retried from the last
// deployed revision, so the cutover and the opt-out do not stay switching for
// good. A failed revision that differs from that change in any other way
// stays unproven.
// Verifies: OSG-SVXT-02.11, OSG-SVXT-04.01
func TestFailedRoutingOffUpgradeIsRetried(t *testing.T) {
	failedAttempt := func() *helm.DeployedRelease {
		base := legacyRelease(true)
		rel := legacyRelease(false)
		rel.Revision, rel.Status, rel.LastDeployed = base.Revision+1, "failed", base
		return rel
	}
	for _, kind := range []string{"cutover", "opt-out"} {
		for _, tc := range []struct {
			name   string
			mutate func(*helm.DeployedRelease)
			retry  bool
		}{
			{name: "same change", retry: true},
			{name: "other value", mutate: func(r *helm.DeployedRelease) {
				helm.SetValue(r.Values, "v0.1.10", "gateway", "image", "tag")
			}},
			{name: "other chart", mutate: func(r *helm.DeployedRelease) { r.ChartVersion = "0.1.10" }},
			{name: "no deployed base", mutate: func(r *helm.DeployedRelease) { r.LastDeployed = nil }},
			{name: "base not deployed", mutate: func(r *helm.DeployedRelease) { r.LastDeployed.Status = "superseded" }},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				rel := failedAttempt()
				if tc.mutate != nil {
					tc.mutate(rel)
				}
				deps := newFakeDeps(rel)
				deps.chartVersion = "0.1.9"
				deps.applyStatus = "deployed"
				deps.stored = Stored{GatewayServiceRouting: ptr(RecordDisabled), CutoverPhase: PhaseSwitching}
				var out Outcome
				var err error
				if kind == "cutover" {
					out, err = Step(t.Context(), Gateway{Record: ptr(RecordDisabled), Phase: PhaseSwitching}, deps)
				} else {
					out, err = OptOut(t.Context(), deps)
				}
				if !tc.retry {
					if out.Done || len(deps.applied) != 0 {
						t.Fatalf("applied over an unproven failed revision: %+v %v", out, err)
					}
					return
				}
				if err != nil || !out.Done || len(deps.applied) != 1 {
					t.Fatalf("failed attempt not retried: %+v %v applied %d", out, err, len(deps.applied))
				}
				want, _ := render(legacyRelease(true).Values, routingOff)
				if !reflect.DeepEqual(deps.applied[0], want) {
					t.Fatalf("retry applied %v, want %v", deps.applied[0], want)
				}
			})
		}
	}
}
