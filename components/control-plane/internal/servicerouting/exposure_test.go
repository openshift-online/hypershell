package servicerouting

import (
	"context"
	"errors"
	"reflect"
	"slices"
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
	lists, entry := helm.ServiceExposureRemovalListPaths()
	for p := range lists {
		path := strings.Split(p, "/")
		if v, ok := helm.LookupValue(out, path...); ok {
			helm.SetValue(out, helm.WithoutNamedEntry(v, entry), path...)
			if l, _ := helm.LookupValue(out, path...); reflect.DeepEqual(l, []interface{}{}) {
				deletePath(out, path)
			}
		}
	}
	// Both discovery reader forms (OSG-SVXT-07).
	keys := append(helm.ServiceExposureKeyPaths(helm.ServiceExposure{}), helm.ServiceExposureKeyPaths(helm.ServiceExposure{DiscoveryGrantFile: true})...)
	for _, p := range append(keys, routingPath) {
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
	values, reason := ProveChange(provenInput(rel), ch)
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
	// The controller deploys supervisor and runtime images by tag
	// (GATEWAY_SUPERVISOR_IMAGE): such a gateway is unverifiable, not
	// confirmed incompatible, and is never changed.
	tagged := func() *helm.DeployedRelease {
		rel := disabledRelease()
		helm.SetValue(rel.Computed, map[string]interface{}{"repository": "quay.io/opendatahub/odh-openshell-supervisor", "tag": "v0.1.11-rhaiv.1"}, "supervisor", "image")
		return rel
	}
	cases = append(cases, struct {
		name   string
		compat Compatibility
		err    error
		state  string
		reason string
	}{name: "supervisor referenced by tag", compat: Compatibility{Known: true, WatchServiceRoutes: true}, state: ExposureUnsupported, reason: ReasonImageEquivalenceUnverified})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rel := disabledRelease()
			if tc.reason == ReasonImageEquivalenceUnverified {
				rel = tagged()
			}
			deps := newFakeExposureDeps(rel)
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

// activatedRelease is disabledRelease after the configuration-only
// activation, deployed as revision 8.
func activatedRelease(t *testing.T) (*helm.DeployedRelease, map[string]interface{}) {
	t.Helper()
	rel := disabledRelease()
	before, err := deepCopy(rel.Values)
	if err != nil {
		t.Fatal(err)
	}
	deps := newFakeExposureDeps(rel)
	if out, err := ActivateExposure(t.Context(), deps, testExposure); err != nil || !out.Applied {
		t.Fatalf("activation %+v err %v", out, err)
	}
	return deps.release, before
}

// Verifies: OSG-SVCX-05, OSG-SVCX-03.03
func TestTurningExposureOffRemovesOnlyTheExposureKeys(t *testing.T) {
	rel, original := activatedRelease(t)
	activated, err := deepCopy(rel.Values)
	if err != nil {
		t.Fatal(err)
	}
	computed := rel.Computed
	deps := newFakeExposureDeps(rel)
	// Withdrawal does not depend on compatibility (OSG-SVCX-05).
	deps.compat = Compatibility{}
	out, err := DeactivateExposure(t.Context(), deps)
	if err != nil || out.State != ExposureDisabled || !out.Applied || out.Retry {
		t.Fatalf("outcome %+v err %v, want disabled and applied", out, err)
	}
	if len(deps.applied) != 1 {
		t.Fatalf("applied %d times, want one configuration-only upgrade", len(deps.applied))
	}
	removed := deps.applied[0]
	// Removed: the exposure-only leaves, the sections that held only them,
	// and the discovery entries of the owned lists.
	allowed := append(helm.ServiceExposureRemovableKeyPaths(),
		"gatewayConfig/openshell.supervisor.app_listener",
		"gatewayConfig/openshell.drivers.kubernetes.sandbox_runtime.app_listener",
		"gatewayConfig/openshell.gateway.auth",
		"server/extraVolumes", "server/extraVolumeMounts")
	for _, p := range sortedDiff(activated, removed) {
		if !slices.Contains(allowed, p) {
			t.Errorf("removal changed %s, outside the exposure-only keys", p)
		}
	}
	for _, p := range helm.ServiceExposureRemovableKeyPaths() {
		if _, ok := helm.LookupValue(removed, strings.Split(p, "/")...); ok {
			t.Errorf("%s still deployed after removal", p)
		}
	}
	// Gateway identity, client TLS, the user setting and the other volume
	// survive; the discovery mount and volume are gone.
	for _, path := range [][]string{
		{"gatewayConfig", "openshell.gateway", "name"}, {"server", "tls"}, {"certManager"},
		{"gatewayConfig", "openshell.gateway.mtls_auth"}, {"gatewayConfig", "openshell.gateway", "user_setting"},
		{"gateway", "image"}, {"supervisor", "image"}, {"server", "drivers"},
	} {
		b, _ := helm.LookupValue(activated, path...)
		a, _ := helm.LookupValue(removed, path...)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%v changed: %v -> %v", path, b, a)
		}
	}
	vols, _ := helm.LookupValue(removed, "server", "extraVolumes")
	if !reflect.DeepEqual(vols, []interface{}{map[string]interface{}{"name": "token", "secret": map[string]interface{}{"secretName": "tok"}}}) {
		t.Fatalf("extra volumes %v, want only token", vols)
	}
	if mounts, _ := helm.LookupValue(removed, "server", "extraVolumeMounts"); !reflect.DeepEqual(mounts, []interface{}{}) {
		t.Fatalf("extra volume mounts %v, want empty", mounts)
	}
	// Routing stays off, stated explicitly; chart and images are unchanged.
	if got := helm.EffectiveGatewayServiceRouting(&helm.DeployedRelease{ChartVersion: "0.1.12", Values: removed}); got != helm.RoutingOff {
		t.Fatalf("routing %v after removal, want off", got)
	}
	if v, _ := helm.LookupValue(removed, helm.GatewayServiceRoutingPath...); v != false {
		t.Fatalf("routing value %v, want explicit false", v)
	}
	if !reflect.DeepEqual(deps.release.Computed, computed) || deps.release.Chart != "openshell-gateway" || deps.release.ChartVersion != "0.1.12" {
		t.Error("chart or effective images changed")
	}
	// Only keys activation added differ from the never-activated gateway.
	if a, b := stripApproved(t, removed), stripApproved(t, original); !reflect.DeepEqual(a, b) {
		t.Fatalf("removal left keys outside the approved set changed: %v", sortedDiff(b, a))
	}
	// Idempotent: a second pass finds nothing to remove.
	out, err = DeactivateExposure(t.Context(), deps)
	if err != nil || out.State != ExposureDisabled || out.Applied || len(deps.applied) != 1 {
		t.Fatalf("second pass %+v err %v applies %d, want disabled without apply", out, err, len(deps.applied))
	}
	// Re-enabling needs a compatible gateway and a fresh proof, and adds the
	// keys back (OSG-SVCX-05).
	if out, _ := ActivateExposure(t.Context(), deps, testExposure); out.State != ExposureUnavailable || len(deps.applied) != 1 {
		t.Fatalf("re-enable without a capability report: %+v, %d applies", out, len(deps.applied))
	}
	deps.compat = Compatibility{Known: true, WatchServiceRoutes: true, SupervisorAppListener: true}
	out, err = ActivateExposure(t.Context(), deps, testExposure)
	if err != nil || out.State != ExposureEnabled || !out.Applied || len(deps.applied) != 2 {
		t.Fatalf("re-enable %+v err %v applies %d, want one more apply", out, err, len(deps.applied))
	}
	if !reflect.DeepEqual(deps.applied[1], activated) {
		t.Fatalf("re-enable changed %v, want the activated values back", sortedDiff(activated, deps.applied[1]))
	}
}

// Verifies: OSG-SVCX-05, OSG-SVCX-05.01
func TestFailedRemovalProofLeavesTheListenerUnrouted(t *testing.T) {
	cases := map[string]struct {
		setup  func(*fakeExposureDeps)
		state  string
		reason string
	}{
		"image equivalence no longer verifiable": {
			setup: func(f *fakeExposureDeps) {
				helm.SetValue(f.release.Computed, map[string]interface{}{"repository": "quay.io/openshell/supervisor", "tag": "v0.1.9"}, "supervisor", "image")
			},
			state: ExposureUnsupported, reason: ReasonImageEquivalenceUnverified,
		},
		"running digest differs": {
			setup: func(f *fakeExposureDeps) {
				f.podImageIDs = [][]string{{"quay.io/openshell/gateway@sha256:" + strings.Repeat("d", 64)}}
			},
			state: ExposureUnsupported, reason: ReasonImageDigestChanged,
		},
		"controller chart differs": {
			setup: func(f *fakeExposureDeps) { f.chartVersion = "0.1.13" },
			state: ExposureUnsupported, reason: ReasonChartVersionMismatch,
		},
		"release unreadable": {
			setup: func(f *fakeExposureDeps) { f.releaseErr = errors.New("helm storage unavailable") },
			state: ExposureUnavailable, reason: ReasonReleaseUnreadable,
		},
		"release changed between reads": {
			setup: func(f *fakeExposureDeps) { f.mutate = func(r *helm.DeployedRelease) { r.Revision++ } },
			state: ExposureUnavailable, reason: ReasonReleaseChanged,
		},
		"deployed routing on": {
			setup: func(f *fakeExposureDeps) { helm.SetValue(f.release.Values, true, helm.GatewayServiceRoutingPath...) },
			state: ExposureUnavailable, reason: ReasonRoutingValueChanged,
		},
		"an unexpected key in a removed section": {
			setup: func(f *fakeExposureDeps) {
				helm.SetValue(f.release.Values, "other", "gatewayConfig", "openshell.supervisor.app_listener", "extra")
			},
			state: ExposureEnabled, reason: "",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rel, _ := activatedRelease(t)
			deps := newFakeExposureDeps(rel)
			tc.setup(deps)
			out, _ := DeactivateExposure(t.Context(), deps)
			if tc.state == ExposureEnabled {
				// The section keeps its unknown key; only approved leaves go.
				if out.State != ExposureDisabled || len(deps.applied) != 1 {
					t.Fatalf("outcome %+v with %d applies, want the approved leaves removed", out, len(deps.applied))
				}
				if v, _ := helm.LookupValue(deps.applied[0], "gatewayConfig", "openshell.supervisor.app_listener"); !reflect.DeepEqual(v, map[string]interface{}{"extra": "other"}) {
					t.Fatalf("listener section %v, want only the unknown key", v)
				}
				return
			}
			if out.State != tc.state || out.Reason != tc.reason || out.Applied {
				t.Fatalf("outcome %+v, want %s %s", out, tc.state, tc.reason)
			}
			if out.Retry != (tc.state == ExposureUnavailable) {
				t.Fatalf("retry %v", out.Retry)
			}
			if len(deps.applied) != 0 {
				t.Fatalf("applied %d upgrades, want none: the listener stays in place, unrouted", len(deps.applied))
			}
		})
	}
}

// Verifies: OSG-SVCX-05
func TestRemovalProofRejectsKeysOutsideTheExposureKeys(t *testing.T) {
	rel, _ := activatedRelease(t)
	for name, extra := range map[string]func(map[string]interface{}){
		"gateway identity": func(v map[string]interface{}) {
			helm.SetValue(v, map[string]interface{}{}, "gatewayConfig", "openshell.gateway")
		},
		"client TLS": func(v map[string]interface{}) { helm.SetValue(v, false, "server", "tls", "enableMtls") },
		"routing on": func(v map[string]interface{}) { helm.SetValue(v, true, helm.GatewayServiceRoutingPath...) },
		"image":      func(v map[string]interface{}) { helm.SetValue(v, "v0.2.0", "supervisor", "image", "tag") },
	} {
		t.Run(name, func(t *testing.T) {
			ch := ExposureRemoval(rel.Values)
			apply := ch.Apply
			ch.Apply = func(v map[string]interface{}) { apply(v); extra(v) }
			values, reason := ProveChange(provenInput(rel), ch)
			if values != nil || reason == "" {
				t.Fatalf("proof admitted %s with the removal", name)
			}
		})
	}
}

// Verifies: OSG-SVCX-04, OSG-SVCX-03
func TestExposureActivatedIsReadFromTheDeployedRelease(t *testing.T) {
	rel, _ := activatedRelease(t)
	if ok, err := ExposureActivated(rel, testExposure); err != nil || !ok {
		t.Fatalf("activated release: %v %v, want activated", ok, err)
	}
	if ok, err := ExposureActivated(disabledRelease(), testExposure); err != nil || ok {
		t.Fatalf("never activated release: %v %v, want not activated", ok, err)
	}
	if ok, err := ExposureActivated(nil, testExposure); err != nil || ok {
		t.Fatalf("no release: %v %v, want not activated", ok, err)
	}
	helm.SetValue(rel.Values, true, helm.GatewayServiceRoutingPath...)
	if ok, err := ExposureActivated(rel, testExposure); err != nil || ok {
		t.Fatalf("routing on: %v %v, want not activated", ok, err)
	}
}
