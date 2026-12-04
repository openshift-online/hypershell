package reconciler

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// deployedGatewayTOML is the rendered gateway.toml of a gateway created while
// the control plane ran the v0.1.8 images.
const deployedGatewayTOML = `
    [openshell.drivers.kubernetes]
    sandbox_runtime_image = "quay.io/opendatahub/odh-openshell-sandbox:v0.1.8-rhaiv.0"
    supervisor_image = "quay.io/opendatahub/odh-openshell-supervisor:v0.1.8-rhaiv.0"

    [openshell.gateway]
    image = "quay.io/opendatahub/odh-openshell-gateway:v0.1.8-rhaiv.0"
`

const (
	v018Gateway    = "quay.io/opendatahub/odh-openshell-gateway:v0.1.8-rhaiv.0"
	v018Supervisor = "quay.io/opendatahub/odh-openshell-supervisor:v0.1.8-rhaiv.0"
	v018Runtime    = "quay.io/opendatahub/odh-openshell-sandbox:v0.1.8-rhaiv.0"
	v110Gateway    = "quay.io/opendatahub/odh-openshell-gateway:v0.1.10-rhaiv.0@sha256:aaaa"
	v110Supervisor = "quay.io/opendatahub/odh-openshell-supervisor:v0.1.10-rhaiv.0@sha256:bbbb"
	v110Runtime    = "quay.io/opendatahub/odh-openshell-sandbox:v0.1.10-rhaiv.0@sha256:cccc"
)

// imagesReconciler builds a reconciler whose control plane is deployed on the
// v0.1.10 images and whose gateway, when renderedTOML is non-empty, has a
// rendered gateway.toml from its v0.1.8 days.
func imagesReconciler(t *testing.T, renderedTOML string) *GatewayReconciler {
	t.Helper()
	t.Setenv("GATEWAY_IMAGE", v110Gateway)
	t.Setenv("GATEWAY_SUPERVISOR_IMAGE", v110Supervisor)
	t.Setenv("GATEWAY_SANDBOX_RUNTIME_IMAGE", v110Runtime)
	objects := []runtime.Object{}
	if renderedTOML != "" {
		objects = append(objects, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName + "-config", Namespace: rolloutNamespace},
			Data:       map[string]string{"gateway.toml": renderedTOML},
		})
	}
	return &GatewayReconciler{kubeOverride: fake.NewSimpleClientset(objects...)}
}

func unpinnedGateway() *pb.Gateway {
	return &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-images"}, Name: "my-gateway", Namespace: rolloutNamespace}
}

// Verifies: OSG-CORE-21.05
func TestSettingsOnlyReRenderKeepsTheDeployedImages(t *testing.T) {
	r := imagesReconciler(t, deployedGatewayTOML)
	images, err := r.resolvePassImages(context.Background(), unpinnedGateway(), rolloutNamespace, true)
	if err != nil {
		t.Fatalf("resolvePassImages: %v", err)
	}
	want := passImages{Gateway: v018Gateway, Supervisor: v018Supervisor, SandboxRuntime: v018Runtime}
	if images != want {
		t.Errorf("a settings-only pass must keep the deployed images: got %+v, want %+v", images, want)
	}
}

// Verifies: OSG-CORE-21.05
func TestAnyOtherPassAppliesTheDeploymentImages(t *testing.T) {
	r := imagesReconciler(t, deployedGatewayTOML)
	images, err := r.resolvePassImages(context.Background(), unpinnedGateway(), rolloutNamespace, false)
	if err != nil {
		t.Fatalf("resolvePassImages: %v", err)
	}
	want := passImages{Gateway: v110Gateway, Supervisor: v110Supervisor, SandboxRuntime: v110Runtime}
	if images != want {
		t.Errorf("a Gateway or bundle rollout must apply the current deployment images: got %+v, want %+v", images, want)
	}
}

// Verifies: OSG-CORE-21.05
func TestSettingsOnlyReRenderWithoutARenderedConfigUsesTheDeploymentImages(t *testing.T) {
	r := imagesReconciler(t, "")
	images, err := r.resolvePassImages(context.Background(), unpinnedGateway(), rolloutNamespace, true)
	if err != nil {
		t.Fatalf("resolvePassImages: %v", err)
	}
	want := passImages{Gateway: v110Gateway, Supervisor: v110Supervisor, SandboxRuntime: v110Runtime}
	if images != want {
		t.Errorf("with nothing deployed there is nothing to preserve: got %+v, want %+v", images, want)
	}
}

// Verifies: OSG-CORE-21.05
func TestSettingsOnlyReRenderKeepsAnUnsetSandboxRuntime(t *testing.T) {
	// The chart omits sandbox_runtime_image when the deployment sets no
	// override; preserving that means continuing to let the chart default apply,
	// not adopting the deployment's current value.
	r := imagesReconciler(t, `
    [openshell.drivers.kubernetes]
    supervisor_image = "`+v018Supervisor+`"

    [openshell.gateway]
    image = "`+v018Gateway+`"
`)
	images, err := r.resolvePassImages(context.Background(), unpinnedGateway(), rolloutNamespace, true)
	if err != nil {
		t.Fatalf("resolvePassImages: %v", err)
	}
	if images.SandboxRuntime != "" {
		t.Errorf("SandboxRuntime = %q, want it left to the chart default", images.SandboxRuntime)
	}
	if images.Gateway != v018Gateway || images.Supervisor != v018Supervisor {
		t.Errorf("images = %+v, want the deployed gateway and supervisor", images)
	}
}

// Verifies: OSG-CORE-21.05
func TestSettingsOnlyReRenderKeepsAGatewayPinnedImage(t *testing.T) {
	r := imagesReconciler(t, deployedGatewayTOML)
	gw := unpinnedGateway()
	pinned := v018Gateway
	gw.Image = &pinned
	images, err := r.resolvePassImages(context.Background(), gw, rolloutNamespace, true)
	if err != nil {
		t.Fatalf("resolvePassImages: %v", err)
	}
	if images.Gateway != v018Gateway {
		t.Errorf("Gateway = %q, want the gateway's own pinned image", images.Gateway)
	}
}

// Verifies: OSG-CORE-21.05
func TestSettingsOnlyReRenderIsOnlyWhenNothingElseChanged(t *testing.T) {
	tests := []struct {
		name                            string
		trust, defaults, settings, fail bool
		want                            bool
	}{
		{name: "settings alone", settings: true, want: true},
		{name: "settings and a failed pass", settings: true, fail: true},
		{name: "settings and trust", settings: true, trust: true},
		{name: "settings and fleet defaults", settings: true, defaults: true},
		{name: "trust alone", trust: true},
		{name: "fleet defaults alone", defaults: true},
		{name: "failed pass alone", fail: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := settingsOnlyReRender(tc.trust, tc.defaults, tc.settings, tc.fail); got != tc.want {
				t.Errorf("settingsOnlyReRender(%v, %v, %v, %v) = %v, want %v",
					tc.trust, tc.defaults, tc.settings, tc.fail, got, tc.want)
			}
		})
	}
}
