package reconciler

import (
	"context"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/servicerouting"
)

// fakeChart is the chart the fake Helm surfaces record and render: the
// controller's chart is the deployed chart unless a test patches it.
func fakeChart() helm.ChartContent {
	return helm.ChartContent{
		Metadata:  map[string]interface{}{"apiVersion": "v2", "name": "openshell-gateway", "version": "0.1.12"},
		Templates: []helm.ChartFile{{Name: "templates/deployment.yaml", Data: []byte("kind: Deployment\n")}},
	}
}

const fakeManifest = "---\n# Source: openshell/templates/deployment.yaml\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: openshell-gateway\n"

func fakeBundle(revision int, values map[string]interface{}) *helm.ReleaseBundle {
	return &helm.ReleaseBundle{Revision: revision, Chart: fakeChart(), Config: values, Manifest: fakeManifest}
}

func (f *fakeRoutingHelm) ReleaseBundle(_ context.Context, _ string, revision int) (*helm.ReleaseBundle, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	var values map[string]interface{}
	if f.release != nil {
		values = f.release.Values
	}
	return fakeBundle(revision, values), nil
}

func (f *fakeRoutingHelm) RenderUpgrade(_ context.Context, _ string, values map[string]interface{}) (*helm.ReleaseBundle, error) {
	return fakeBundle(0, values), nil
}

func (f *fakeExposureHelm) ReleaseBundle(_ context.Context, _ string, revision int) (*helm.ReleaseBundle, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return fakeBundle(revision, f.release.Values), nil
}

func (f *fakeExposureHelm) RenderUpgrade(_ context.Context, _ string, values map[string]interface{}) (*helm.ReleaseBundle, error) {
	return fakeBundle(f.release.Revision+1, values), nil
}

// patchedChartHelm is a controller whose packaged chart carries a template
// patch on the same OpenShell tag: the name and version equal the deployed
// chart, the template content does not.
type patchedChartHelm struct {
	*fakeExposureHelm
}

func (p *patchedChartHelm) RenderUpgrade(ctx context.Context, ns string, values map[string]interface{}) (*helm.ReleaseBundle, error) {
	b, err := p.fakeExposureHelm.RenderUpgrade(ctx, ns, values)
	if err != nil {
		return nil, err
	}
	b.Chart.Templates[0].Data = []byte("kind: Deployment\nspec:\n  hostNetwork: true\n")
	return b, nil
}

// A controller chart with the deployed name and version but changed
// templates is never applied to an existing gateway by the exposure
// activation: the gateway is reported unsupported and no upgrade runs.
// Verifies: OSG-SVCX-03, OSG-SVCX-03.01
func TestExposureActivationNeverAppliesAPatchedChartOnTheSameVersion(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	h := &fakeExposureHelm{release: olderManagedRelease()}
	r, client := exposureReconciler(t, h, exposureGatewayDigest)
	r.serviceRoutingHelmOverride = &patchedChartHelm{h}
	event := runningGatewayEvent("gw-activate")
	mode, disabled := managedWorkspaceMode, servicerouting.RecordDisabled
	event.Resource.WorkspaceMode = &mode
	event.Resource.GatewayServiceRouting = &disabled
	event.Resource.ServiceDiscoveryEnabled = nil
	_ = r.Handle(context.Background(), event)
	if len(h.upgrades) != 0 || client.updates != 0 {
		t.Fatalf("patched chart applied: %d upgrades, %d gateway writes", len(h.upgrades), client.updates)
	}
	want := servicerouting.ExposureUnsupported + "/" + servicerouting.ReasonChartVersionMismatch
	if got := exposureReports(client); len(got) != 1 || got[0] != want {
		t.Fatalf("exposure reports %v, want [%s]", got, want)
	}
}
