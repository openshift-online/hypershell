package servicerouting

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

var testExposure = helm.ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: "openshell-0011223344556677"}

// disabledRelease is a deployed release of an older managed gateway whose
// routing is off by the chart default (0.1.12) and that has no service
// listener: values as Helm reads them back (JSON types), with an unrelated
// extra volume and a user setting that must survive the change.
func disabledRelease() *helm.DeployedRelease {
	rel := legacyRelease(nil)
	rel.ChartVersion = "0.1.12"
	helm.SetValue(rel.Values, []interface{}{map[string]interface{}{"name": "token", "secret": map[string]interface{}{"secretName": "tok"}}}, "server", "extraVolumes")
	helm.SetValue(rel.Values, "keep-me", "gatewayConfig", "openshell.gateway", "user_setting")
	return rel
}

// fakeExposureDeps records every effect of an exposure evaluation.
type fakeExposureDeps struct {
	*fakeDeps
	chartErr error
	idsErr   error
	applyErr error
	// applyStores is false when the upgrade does not store the values.
	applyStores bool
	compat      Compatibility
	compatErr   error
}

func newFakeExposureDeps(rel *helm.DeployedRelease) *fakeExposureDeps {
	return &fakeExposureDeps{fakeDeps: newFakeDeps(rel), applyStores: true, compat: Compatibility{Known: true, WatchServiceRoutes: true, SupervisorAppListener: true}}
}

func (f *fakeExposureDeps) Compatibility(context.Context, *helm.DeployedRelease) (Compatibility, error) {
	return f.compat, f.compatErr
}

func (f *fakeExposureDeps) Chart(ctx context.Context) (string, string, error) {
	if f.chartErr != nil {
		return "", "", f.chartErr
	}
	return f.fakeDeps.Chart(ctx)
}

func (f *fakeExposureDeps) GatewayPodImageIDs(ctx context.Context) ([][]string, error) {
	if f.idsErr != nil {
		return nil, f.idsErr
	}
	return f.fakeDeps.GatewayPodImageIDs(ctx)
}

func (f *fakeExposureDeps) ApplyExposure(_ context.Context, values map[string]interface{}) error {
	f.applied = append(f.applied, values)
	if f.applyErr != nil {
		return f.applyErr
	}
	if f.applyStores {
		f.release.Values = values
		f.release.Revision++
	}
	return nil
}

// stripApproved removes every approved exposure key, the routing value and
// the named discovery entries from a copy of values, and drops the sections
// that became empty, so equal results mean only approved keys differ.
func stripApproved(t *testing.T, values map[string]interface{}) map[string]interface{} {
	t.Helper()
	out, err := deepCopy(values)
	if err != nil {
		t.Fatal(err)
	}
	lists, entry := helm.ServiceExposureListPaths()
	for p := range lists {
		path := strings.Split(p, "/")
		if v, ok := helm.LookupValue(out, path...); ok {
			helm.SetValue(out, helm.WithoutNamedEntry(v, entry), path...)
			if l, _ := helm.LookupValue(out, path...); reflect.DeepEqual(l, []interface{}{}) {
				deletePath(out, path)
			}
		}
	}
	for _, p := range append(helm.ServiceExposureKeyPaths(), routingPath) {
		deletePath(out, strings.Split(p, "/"))
	}
	return out
}

// deletePath deletes the leaf at path and every section it leaves empty.
func deletePath(m map[string]interface{}, path []string) {
	if len(path) == 1 {
		delete(m, path[0])
		return
	}
	sub, ok := m[path[0]].(map[string]interface{})
	if !ok {
		return
	}
	deletePath(sub, path[1:])
	if len(sub) == 0 {
		delete(m, path[0])
	}
}

func sortedDiff(a, b map[string]interface{}) []string {
	d := diffPaths(a, b, "")
	sort.Strings(d)
	return d
}

// Verifies: OSG-SVCX-04.01, OSG-SVCX-03.01
func TestCompatibleOlderGatewayActivatesWithOnlyApprovedKeys(t *testing.T) {
	rel := disabledRelease()
	before, err := deepCopy(rel.Values)
	if err != nil {
		t.Fatal(err)
	}
	computed := rel.Computed
	deps := newFakeExposureDeps(rel)
	out, err := ActivateExposure(t.Context(), deps, testExposure)
	if err != nil || out.State != ExposureEnabled || !out.Applied || out.Retry {
		t.Fatalf("outcome %+v err %v, want enabled and applied", out, err)
	}
	if len(deps.applied) != 1 {
		t.Fatalf("applied %d times, want once", len(deps.applied))
	}
	applied := deps.applied[0]
	if len(sortedDiff(before, applied)) == 0 {
		t.Fatal("nothing changed")
	}
	if a, b := stripApproved(t, applied), stripApproved(t, before); !reflect.DeepEqual(a, b) {
		t.Fatalf("keys outside the approved set changed: %v", sortedDiff(b, a))
	}
	// Deployed images, chart and user settings are reused verbatim.
	for _, path := range [][]string{{"gateway", "image"}, {"supervisor", "image"}, {"gatewayConfig", "openshell.gateway", "user_setting"}, {"server", "drivers"}} {
		b, _ := helm.LookupValue(before, path...)
		a, _ := helm.LookupValue(applied, path...)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%v changed: %v -> %v", path, b, a)
		}
	}
	if !reflect.DeepEqual(rel.Computed, computed) || deps.release.Chart != "openshell-gateway" || deps.release.ChartVersion != "0.1.12" {
		t.Error("chart or effective images changed")
	}
	// The other extra volume survives; the discovery grant is added once.
	vols, _ := helm.LookupValue(applied, "server", "extraVolumes")
	if list, _ := vols.([]interface{}); len(list) != 2 {
		t.Fatalf("extra volumes %v, want token and service-discovery", vols)
	}
	// The effective routing value is unchanged: off, now stated explicitly.
	if got := helm.EffectiveGatewayServiceRouting(&helm.DeployedRelease{ChartVersion: "0.1.12", Values: applied}); got != helm.RoutingOff {
		t.Fatalf("routing %v after the change, want off", got)
	}
	// A second evaluation finds the configuration deployed and applies nothing.
	out, err = ActivateExposure(t.Context(), deps, testExposure)
	if err != nil || out.State != ExposureEnabled || out.Applied || len(deps.applied) != 1 {
		t.Fatalf("second evaluation %+v err %v applies %d, want enabled without apply", out, err, len(deps.applied))
	}
}

// Verifies: OSG-SVCX-03.02, OSG-SVCX-03.04, OSG-SVCX-04.03
func TestExposureProofFailureAppliesNothing(t *testing.T) {
	cases := map[string]struct {
		setup  func(*fakeExposureDeps)
		state  string
		reason string
	}{
		"equal tag, different running digest": {
			setup: func(f *fakeExposureDeps) {
				f.podImageIDs = [][]string{{"quay.io/openshell/gateway@sha256:" + strings.Repeat("d", 64)}}
			},
			state: ExposureUnsupported, reason: ReasonImageDigestChanged,
		},
		"mutable supervisor tag": {
			setup: func(f *fakeExposureDeps) {
				helm.SetValue(f.release.Computed, map[string]interface{}{"repository": "quay.io/openshell/supervisor", "tag": "v0.1.9"}, "supervisor", "image")
			},
			state: ExposureUnsupported, reason: ReasonImageEquivalenceUnverified,
		},
		"controller chart differs": {
			setup: func(f *fakeExposureDeps) { f.chartVersion = "0.1.13" },
			state: ExposureUnsupported, reason: ReasonChartVersionMismatch,
		},
		"release unreadable": {
			setup: func(f *fakeExposureDeps) { f.releaseErr = errors.New("helm storage unavailable") },
			state: ExposureUnavailable, reason: ReasonReleaseUnreadable,
		},
		"chart unreadable": {
			setup: func(f *fakeExposureDeps) { f.chartErr = errors.New("chart missing") },
			state: ExposureUnavailable, reason: ReasonChartUnreadable,
		},
		"gateway pods unreadable": {
			setup: func(f *fakeExposureDeps) { f.idsErr = errors.New("forbidden") },
			state: ExposureUnavailable, reason: ReasonGatewayPodsUnreadable,
		},
		"release changed between reads": {
			setup: func(f *fakeExposureDeps) { f.mutate = func(r *helm.DeployedRelease) { r.Revision++ } },
			state: ExposureUnavailable, reason: ReasonReleaseChanged,
		},
		"deployed routing still on": {
			setup: func(f *fakeExposureDeps) { helm.SetValue(f.release.Values, true, helm.GatewayServiceRoutingPath...) },
			state: ExposureUnavailable, reason: ReasonRoutingValueChanged,
		},
	}
	for name, tc := range cases {
		deps := newFakeExposureDeps(disabledRelease())
		tc.setup(deps)
		out, _ := ActivateExposure(t.Context(), deps, testExposure)
		if out.State != tc.state || out.Reason != tc.reason || out.Applied {
			t.Errorf("%s: outcome %+v, want %s %s", name, out, tc.state, tc.reason)
		}
		if out.Retry != (tc.state == ExposureUnavailable) {
			t.Errorf("%s: retry %v", name, out.Retry)
		}
		if len(deps.applied) != 0 {
			t.Errorf("%s: applied %d times, want none", name, len(deps.applied))
		}
	}
}

// Verifies: OSG-SVCX-03.03
func TestDriftRepairChangesOnlyApprovedKeys(t *testing.T) {
	rel := disabledRelease()
	deps := newFakeExposureDeps(rel)
	if out, err := ActivateExposure(t.Context(), deps, testExposure); err != nil || !out.Applied {
		t.Fatalf("activation %+v err %v", out, err)
	}
	configured, err := deepCopy(deps.release.Values)
	if err != nil {
		t.Fatal(err)
	}
	// The listener and the discovery mount drift away at an equal generation.
	helm.SetValue(deps.release.Values, false, "gatewayConfig", "openshell.supervisor.app_listener", "enabled")
	helm.SetValue(deps.release.Values, []interface{}{}, "server", "extraVolumeMounts")
	drifted, err := deepCopy(deps.release.Values)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ActivateExposure(t.Context(), deps, testExposure)
	if err != nil || out.State != ExposureEnabled || !out.Applied || len(deps.applied) != 2 {
		t.Fatalf("repair %+v err %v applies %d, want one more apply", out, err, len(deps.applied))
	}
	repaired := deps.applied[1]
	if got := sortedDiff(drifted, repaired); !reflect.DeepEqual(got, []string{"gatewayConfig/openshell.supervisor.app_listener/enabled", "server/extraVolumeMounts"}) {
		t.Fatalf("repair changed %v, want only the drifted approved keys", got)
	}
	if !reflect.DeepEqual(repaired, configured) {
		t.Fatal("repair did not restore the configured values")
	}
}

// Verifies: OSG-SVCX-03.01
func TestProofRejectsAChangeOutsideTheApprovedKeys(t *testing.T) {
	rel := disabledRelease()
	ch := ExposureChange(testExposure)
	apply := ch.Apply
	ch.Apply = func(v map[string]interface{}) {
		apply(v)
		// A controller default leaking into the old gateway.
		helm.SetValue(v, "v0.2.0", "supervisor", "image", "tag")
	}
	values, reason := ProveChange(ProofInput{Release: rel, Reread: rel, ChartName: rel.Chart, ChartVersion: rel.ChartVersion, GatewayPodImageIDs: [][]string{{"quay.io/openshell/gateway@" + gatewayDigest}}}, ch)
	if values != nil || reason != ReasonRenderedDiffNotApproved {
		t.Fatalf("reason %q, want %q", reason, ReasonRenderedDiffNotApproved)
	}
}

// Verifies: OSG-SVCX-01.02, OSG-SVCX-04.03
func TestOnlyCompatibleGatewaysAreActivated(t *testing.T) {
	cases := []struct {
		name   string
		compat Compatibility
		err    error
		state  string
		reason string
	}{
		{name: "gateway lacks WatchServiceRoutes", compat: Compatibility{Known: true, SupervisorAppListener: true}, state: ExposureUnsupported, reason: ReasonGatewayIncompatible},
		{name: "supervisor lacks the application listener", compat: Compatibility{Known: true, WatchServiceRoutes: true}, state: ExposureUnsupported, reason: ReasonGatewayIncompatible},
		{name: "capabilities not reported", compat: Compatibility{}, state: ExposureUnavailable, reason: ReasonCapabilitiesUnverified},
		{name: "capability read failed", err: errors.New("gateway disconnected"), state: ExposureUnavailable, reason: ReasonCapabilitiesUnverified},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := newFakeExposureDeps(disabledRelease())
			deps.compat, deps.compatErr = tc.compat, tc.err
			out, _ := ActivateExposure(t.Context(), deps, testExposure)
			if out.State != tc.state || out.Reason != tc.reason || out.Applied {
				t.Fatalf("outcome %+v, want %s %s and nothing applied", out, tc.state, tc.reason)
			}
			if len(deps.applied) != 0 {
				t.Fatalf("applied %d upgrades to an unconfirmed gateway", len(deps.applied))
			}
			if out.Retry != (tc.state == ExposureUnavailable) {
				t.Fatalf("retry %v for %s", out.Retry, tc.state)
			}
		})
	}
}

// Verifies: OSG-SVCX-03.01
func TestExposureNeverOverwritesGatewayIdentityOrAccess(t *testing.T) {
	cases := []struct {
		name string
		set  func(v map[string]interface{})
	}{
		{name: "existing gateway name", set: func(v map[string]interface{}) {
			helm.SetValue(v, "another-name", "gatewayConfig", "openshell.gateway", "name")
		}},
		{name: "existing client CA secret", set: func(v map[string]interface{}) {
			helm.SetValue(v, "customer-ca", "server", "tls", "clientCaSecretName")
		}},
		{name: "existing mTLS authentication", set: func(v map[string]interface{}) {
			helm.SetValue(v, true, "gatewayConfig", "openshell.gateway.mtls_auth", "enabled")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rel := disabledRelease()
			tc.set(rel.Values)
			deps := newFakeExposureDeps(rel)
			out, _ := ActivateExposure(t.Context(), deps, testExposure)
			if out.State != ExposureUnsupported || out.Reason != ReasonRenderedDiffNotApproved || len(deps.applied) != 0 {
				t.Fatalf("outcome %+v with %d upgrades, want unsupported %s and nothing applied", out, len(deps.applied), ReasonRenderedDiffNotApproved)
			}
		})
	}
}

// Verifies: OSG-SVCX-01.02
func TestListenerQualification(t *testing.T) {
	rel := disabledRelease()
	if ListenerQualified(rel) {
		t.Fatal("unknown build accepted")
	}
	helm.SetValue(rel.Computed, "sha256:9eab502ad5f4c117f16d64682de1c69e647e7453d0080d1fe430234ce4457aa0", "supervisor", "image", "digest")
	if ListenerQualified(rel) {
		t.Fatal("unverified runtime accepted")
	}
	helm.SetValue(rel.Computed, "sha256:26ae56f3af00a79734d5f4212fc83f37bd37b4b9c30eaf847a6383e982ec215b", "sandboxRuntime", "image", "digest")
	if !ListenerQualified(rel) {
		t.Fatal("qualified pair rejected")
	}
	helm.SetValue(rel.Computed, "example.com/other:latest", "gatewayConfig", "openshell.drivers.kubernetes", "supervisor_image")
	if ListenerQualified(rel) {
		t.Fatal("driver override accepted")
	}
}
