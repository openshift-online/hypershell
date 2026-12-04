package gateway

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// renderedGatewayTOML is the shape the vendored chart renders (indentation,
// inline table, and nested sections included), with the three images set the
// way a gateway created on an older OpenShell build carries them.
const renderedGatewayTOML = `
    [openshell]

    [openshell.drivers.kubernetes]
    default_image = "nvcr.io/nvidia/base/ubuntu:24.04"
    sandbox_runtime = { boundary_port = 5500 }
    sandbox_runtime_image = "quay.io/opendatahub/odh-openshell-sandbox:v0.1.8-rhaiv.0"
    sandbox_runtime_image_pull_policy = "if_not_present"
    supervisor_image = "quay.io/opendatahub/odh-openshell-supervisor:v0.1.8-rhaiv.0"
    supervisor_image_pull_policy = "if_not_present"

    [openshell.drivers.kubernetes.managed_ssh_ingress]
    enabled = false

    [openshell.gateway]
    image = "quay.io/opendatahub/odh-openshell-gateway:v0.1.8-rhaiv.0"
    bind_address = "0.0.0.0:9443"

    [openshell.gateway.tls]
    image = "not-an-image-key-we-read"
`

func configMapWithTOML(namespace, config string) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName + gatewayConfigMapSuffix, Namespace: namespace},
		Data:       map[string]string{gatewayTOMLKey: config},
	}
}

// Verifies: OSG-CORE-21.05
func TestDeployedImagesForReadsAllThreeImagesFromTheRenderedConfig(t *testing.T) {
	client := fake.NewSimpleClientset(configMapWithTOML("openshell-abc", renderedGatewayTOML))
	images, found, err := DeployedImagesFor(context.Background(), client, "openshell-abc")
	if err != nil {
		t.Fatalf("DeployedImagesFor: %v", err)
	}
	if !found {
		t.Fatal("a rendered gateway config must be found")
	}
	want := DeployedImages{
		Gateway:        "quay.io/opendatahub/odh-openshell-gateway:v0.1.8-rhaiv.0",
		Supervisor:     "quay.io/opendatahub/odh-openshell-supervisor:v0.1.8-rhaiv.0",
		SandboxRuntime: "quay.io/opendatahub/odh-openshell-sandbox:v0.1.8-rhaiv.0",
	}
	if images != want {
		t.Errorf("DeployedImagesFor = %+v, want %+v", images, want)
	}
}

// Verifies: OSG-CORE-21.05
func TestDeployedImagesForWithoutAWorkloadReportsNothing(t *testing.T) {
	client := fake.NewSimpleClientset()
	if _, found, err := DeployedImagesFor(context.Background(), client, "openshell-abc"); err != nil || found {
		t.Fatalf("a namespace without a rendered config must report nothing, got found=%v err=%v", found, err)
	}
}

// Verifies: OSG-CORE-21.05
func TestDeployedImagesForWithoutGatewayTOMLReportsNothing(t *testing.T) {
	configMap := configMapWithTOML("openshell-abc", "")
	configMap.Data = map[string]string{"other": "x"}
	client := fake.NewSimpleClientset(configMap)
	if _, found, err := DeployedImagesFor(context.Background(), client, "openshell-abc"); err != nil || found {
		t.Fatalf("a ConfigMap without gateway.toml must report nothing, got found=%v err=%v", found, err)
	}
}

// Verifies: OSG-CORE-21.05
func TestDeployedImagesFromGatewayTOMLIgnoresOtherSectionsAndKeys(t *testing.T) {
	// The chart omits sandbox_runtime_image when the deployment sets no
	// override, leaving the chart default in force.
	config := `
    [openshell.drivers.kubernetes]
    supervisor_image = "quay.io/test/supervisor:v1"

    [openshell.gateway]
    bind_address = "0.0.0.0:9443"
`
	got := deployedImagesFromGatewayTOML(config)
	if got.Supervisor != "quay.io/test/supervisor:v1" {
		t.Errorf("Supervisor = %q, want the rendered value", got.Supervisor)
	}
	if got.Gateway != "" {
		t.Errorf("Gateway = %q, want empty when the section has no image key", got.Gateway)
	}
	if got.SandboxRuntime != "" {
		t.Errorf("SandboxRuntime = %q, want empty when the chart default applies", got.SandboxRuntime)
	}
}

// Verifies: OSG-CORE-21.05
func TestDeployedImagesRequireANamespace(t *testing.T) {
	if _, _, err := DeployedImagesFor(context.Background(), fake.NewSimpleClientset(), ""); err == nil {
		t.Fatal("an empty namespace must be rejected")
	}
}
