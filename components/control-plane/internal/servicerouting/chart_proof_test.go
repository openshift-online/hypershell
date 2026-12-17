package servicerouting

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// provenInput is a proof input for rel whose every read agrees: the
// controller chart is the deployed chart, the bundle belongs to rel's
// revision and the controller chart reproduces the deployed manifest.
func provenInput(rel *helm.DeployedRelease) ProofInput {
	return ProofInput{
		Release: rel, Reread: rel, ChartName: rel.Chart, ChartVersion: rel.ChartVersion,
		GatewayPodImageIDs: [][]string{{"quay.io/openshell/gateway@" + gatewayDigest}},
		Deployed:           &helm.ReleaseBundle{Revision: rel.Revision, Chart: testChart(), Config: rel.Values, Manifest: testManifest},
		Rendered:           &helm.ReleaseBundle{Revision: rel.Revision + 1, Chart: testChart(), Config: rel.Values, Manifest: testManifest},
	}
}

// patchedTemplate is a HyperShell template patch on the same OpenShell tag:
// the chart name and version stay equal, the template content differs.
func patchedTemplate(b *helm.ReleaseBundle) {
	b.Chart.Templates[0].Data = []byte("kind: Deployment\nspec:\n  template:\n    spec:\n      hostNetwork: true\n")
}

// An equal chart name and version do not prove that the controller's chart
// is the deployed chart. The proof requires the deployed chart content and
// the deployed manifest to be reproduced exactly, and fails closed when
// either cannot be read.
// Verifies: OSG-SVCX-03, OSG-SVCX-03.01, OSG-SVXT-02.01
func TestProofRequiresTheDeployedChart(t *testing.T) {
	changes := []struct {
		name string
		rel  func() *helm.DeployedRelease
		ch   Change
	}{
		{"routing off", func() *helm.DeployedRelease { return legacyRelease(true) }, routingOff},
		{"exposure", disabledRelease, ExposureChange(testExposure)},
	}
	for _, c := range changes {
		for _, tc := range []struct {
			name   string
			mutate func(in *ProofInput)
			want   string
		}{
			{name: "same chart and manifest"},
			{"template patched on the same version", func(in *ProofInput) { patchedTemplate(in.Rendered) }, ReasonChartVersionMismatch},
			{"template added", func(in *ProofInput) {
				in.Rendered.Chart.Templates = append(in.Rendered.Chart.Templates, helm.ChartFile{Name: "templates/extra.yaml", Data: []byte("kind: ConfigMap\n")})
			}, ReasonChartVersionMismatch},
			{"chart default changed", func(in *ProofInput) {
				in.Rendered.Chart.Values = map[string]interface{}{"gateway": map[string]interface{}{"replicas": float64(2)}}
			}, ReasonChartVersionMismatch},
			{"chart file changed", func(in *ProofInput) {
				in.Rendered.Chart.Files = []helm.ChartFile{{Name: "files/supervisor.toml", Data: []byte("x")}}
			}, ReasonChartVersionMismatch},
			{"schema changed", func(in *ProofInput) { in.Rendered.Chart.Schema = []byte(`{"type":"object"}`) }, ReasonChartVersionMismatch},
			{"rendered manifest differs", func(in *ProofInput) {
				in.Rendered.Manifest = strings.Replace(testManifest, "replicas: 1", "replicas: 2", 1)
			}, c.ch.DiffReason},
			{"rendered manifest has an extra object", func(in *ProofInput) {
				in.Rendered.Manifest = testManifest + "---\napiVersion: v1\nkind: Secret\nmetadata:\n  name: kek\n"
			}, c.ch.DiffReason},
			{"rendered manifest unreadable", func(in *ProofInput) { in.Rendered.Manifest = "kind: [" }, c.ch.DiffReason},
			{"deployed bundle unread", func(in *ProofInput) { in.Deployed = nil }, ReasonChartUnreadable},
			{"render unread", func(in *ProofInput) { in.Rendered = nil }, ReasonChartUnreadable},
			{"bundle of another revision", func(in *ProofInput) { in.Deployed.Revision++ }, ReasonReleaseChanged},
			{"rendered with other values", func(in *ProofInput) {
				in.Rendered.Config = map[string]interface{}{"gateway": "other"}
			}, ReasonReleaseChanged},
			{"bundle values differ", func(in *ProofInput) { in.Deployed.Config = map[string]interface{}{} }, ReasonReleaseChanged},
		} {
			t.Run(c.name+"/"+tc.name, func(t *testing.T) {
				in := provenInput(c.rel())
				if tc.mutate != nil {
					tc.mutate(&in)
				}
				values, reason := ProveChange(in, c.ch)
				if reason != tc.want {
					t.Fatalf("reason %q, want %q", reason, tc.want)
				}
				if (values == nil) != (tc.want != "") {
					t.Fatalf("values %v with reason %q", values, reason)
				}
			})
		}
	}
}

// A controller that ships a changed template on the same OpenShell tag
// never rolls it out through a cutover, an opt-out or an exposure
// activation: the proof fails and nothing is applied.
// Verifies: OSG-SVCX-03, OSG-SVXT-02.01, OSG-SVXT-04.01
func TestPatchedChartOnTheSameVersionIsNeverApplied(t *testing.T) {
	t.Run("cutover", func(t *testing.T) {
		deps := newFakeDeps(legacyRelease(true))
		deps.rendered = patchedTemplate
		out, err := Step(t.Context(), Gateway{Record: ptr(RecordLegacy), Phase: PhaseRequested, ExposureReason: ReasonCutoverAvailable}, deps)
		if err != nil || out.Reason != ReasonChartVersionMismatch || len(deps.applied) != 0 {
			t.Fatalf("cutover: %+v %v applied %d", out, err, len(deps.applied))
		}
		if got := strings.Join(deps.phases(), ","); got != PhaseBlocked {
			t.Fatalf("phases %q, want blocked", got)
		}
	})
	t.Run("opt-out", func(t *testing.T) {
		deps := newFakeDeps(legacyRelease(true))
		deps.rendered = patchedTemplate
		out, _ := OptOut(t.Context(), deps)
		if out.Done || out.Reason != ReasonChartVersionMismatch || len(deps.applied) != 0 {
			t.Fatalf("opt-out: %+v applied %d", out, len(deps.applied))
		}
	})
	t.Run("exposure", func(t *testing.T) {
		deps := newFakeExposureDeps(disabledRelease())
		deps.rendered = patchedTemplate
		out, _ := ActivateExposure(t.Context(), deps, testExposure)
		if out.State != ExposureUnsupported || out.Reason != ReasonChartVersionMismatch || len(deps.applied) != 0 {
			t.Fatalf("exposure: %+v applied %d", out, len(deps.applied))
		}
	})
}

// A bundle that cannot be read or rendered is a dependency to retry, never
// a proof that passes and never a blocked cutover.
// Verifies: OSG-SVCX-03, OSG-SVCX-03.04, OSG-SVXT-02.02
func TestUnreadableChartBundleDefersTheChange(t *testing.T) {
	for name, fail := range map[string]func(*fakeDeps){
		"deployed bundle": func(f *fakeDeps) { f.bundleErr = errors.New("helm status failed") },
		"dry-run render":  func(f *fakeDeps) { f.renderErr = errors.New("helm upgrade --dry-run failed") },
	} {
		t.Run(name, func(t *testing.T) {
			deps := newFakeExposureDeps(disabledRelease())
			fail(deps.fakeDeps)
			out, err := ActivateExposure(t.Context(), deps, testExposure)
			if err == nil || out.State != ExposureUnavailable || out.Reason != ReasonChartUnreadable || !out.Retry || len(deps.applied) != 0 {
				t.Fatalf("exposure: %+v %v applied %d", out, err, len(deps.applied))
			}
			cut := newFakeDeps(legacyRelease(true))
			fail(cut)
			res, err := Step(t.Context(), Gateway{Record: ptr(RecordLegacy), Phase: PhaseRequested}, cut)
			if err == nil || !res.Retry || len(cut.applied) != 0 || len(cut.phases()) != 0 {
				t.Fatalf("cutover: %+v %v applied %d phases %v", res, err, len(cut.applied), cut.phases())
			}
		})
	}
}

// The bundle is read for exactly the revision the proof inspects, and the
// controller chart renders that revision's values: the last deployed
// revision when a failed attempt of the same change is retried. A revision
// the proof rejects anyway is not rendered.
// Verifies: OSG-SVCX-03, OSG-SVXT-02.11
func TestChartBundleIsReadForTheProvenRevision(t *testing.T) {
	base := legacyRelease(true)
	rel := legacyRelease(false)
	rel.Revision, rel.Status, rel.LastDeployed = base.Revision+1, "failed", base
	deps := newFakeDeps(rel)
	deps.applyStatus = "deployed"
	deps.stored = Stored{GatewayServiceRouting: ptr(RecordDisabled), CutoverPhase: PhaseSwitching}
	out, err := OptOut(t.Context(), deps)
	if err != nil || !out.Done || len(deps.applied) != 1 {
		t.Fatalf("retry: %+v %v", out, err)
	}
	for _, r := range deps.bundleReads {
		if r != base.Revision {
			t.Fatalf("bundle read at revision %d, want %d", r, base.Revision)
		}
	}
	for _, v := range deps.renderedCalls {
		if !reflect.DeepEqual(v, base.Values) {
			t.Fatalf("rendered with %v, want the deployed values %v", v, base.Values)
		}
	}
	if len(deps.bundleReads) == 0 || len(deps.renderedCalls) == 0 {
		t.Fatal("proof did not read the chart bundle")
	}

	for name, mutate := range map[string]func(*fakeDeps){
		"pending revision": func(f *fakeDeps) { f.release.Status = "pending-upgrade" },
		"other version":    func(f *fakeDeps) { f.chartVersion = "0.1.10" },
	} {
		deps := newFakeDeps(legacyRelease(true))
		mutate(deps)
		if _, reason, err := prove(t.Context(), deps); err != nil || reason == "" {
			t.Fatalf("%s: reason %q err %v", name, reason, err)
		}
		if len(deps.bundleReads)+len(deps.renderedCalls) != 0 {
			t.Fatalf("%s: rendered an upgrade the proof rejects anyway", name)
		}
	}
}
