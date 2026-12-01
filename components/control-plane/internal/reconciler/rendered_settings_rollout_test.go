package reconciler

import (
	"context"
	"errors"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// testOperatorSettings is the administrator-owned operator configuration under
// test. The allowlist is the OCE set: adding one of its labels to a running
// control plane is the change that must reach an existing gateway
// (OSG-OPWS-03.02).
func testOperatorSettings(labels ...string) *helm.OperatorWorkspaceConfig {
	return &helm.OperatorWorkspaceConfig{NamespaceLabelKey: "hypershell.io/gateway", AllowedPodLabels: labels}
}

// newSettingsReconciler builds a reconciler for a converged gateway whose
// workload recorded renderedHash, or recorded no hash at all when renderedHash
// is empty. The reconciler renders testOperatorSettings("openclaw.dev/*",
// "app.kubernetes.io/name") for an operator gateway and records the given
// deployment-wide allowlist for every mode. It starts from the policy-defaults
// fixture with current fleet defaults, so only the rendered-settings hash can
// reopen the generation gate.
func newSettingsReconciler(t *testing.T, gatewayID, renderedHash string, allowedPodLabels ...string) (*GatewayReconciler, *applyRecordingGatewayClient) {
	t.Helper()
	r, client := newRolloutReconciler(t, gatewayID, hashOf(t, "700m"), "700m")
	r.allowedPodLabels = allowedPodLabels
	r.operatorWorkspace = testOperatorSettings("openclaw.dev/*", "app.kubernetes.io/name")
	r.operatorNamespaceLabelKey = "hypershell.io/gateway"
	r.operatorSandboxRuntimeClass = "openshell-sandbox"
	if renderedHash == "" {
		return r, client
	}
	ctx := context.Background()
	deployment, err := r.kubeOverride.AppsV1().Deployments(rolloutNamespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if deployment.Spec.Template.Annotations == nil {
		deployment.Spec.Template.Annotations = map[string]string{}
	}
	deployment.Spec.Template.Annotations[helm.RenderedSettingsHashAnnotation] = renderedHash
	if _, err := r.kubeOverride.AppsV1().Deployments(rolloutNamespace).Update(ctx, deployment, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	return r, client
}

// gatewayEvent is a converged gateway event in the given workspace mode.
func gatewayEvent(gatewayID, workspaceMode string) watcher.Event[*pb.Gateway] {
	event := runningGatewayEvent(gatewayID)
	event.Resource.WorkspaceMode = &workspaceMode
	return event
}

// renderedSettingsHashFor is the hash the reconciler under test records when it
// renders now, without needing a reconciler.
func renderedSettingsHashFor(workspaceMode string, allowedPodLabels []string, operator *helm.OperatorWorkspaceConfig) string {
	return helm.RenderedSettingsFor(workspaceMode, allowedPodLabels, operator, "hypershell.io/gateway", "openshell-sandbox").Hash()
}

// Verifies: OSG-CORE-21.01, OSG-OPWS-03.02
func TestConvergedManagedGatewayReRendersWhenTheAllowlistChanges(t *testing.T) {
	r, client := newSettingsReconciler(t, "gw-labels-stale", renderedSettingsHashFor("managed", nil, nil))
	r.allowedPodLabels = []string{"openclaw.dev/*", "app.kubernetes.io/name"}
	err := r.Handle(context.Background(), gatewayEvent("gw-labels-stale", "managed"))
	if !errors.Is(err, errReachedApply) || client.updates != 1 {
		t.Fatalf("a converged managed gateway rendered without the allowlist must re-render, got err=%v applies=%d", err, client.updates)
	}
}

// Verifies: OSG-CORE-21.01
func TestConvergedManagedGatewayWithCurrentAllowlistIsLeftAlone(t *testing.T) {
	labels := []string{"openclaw.dev/*", "app.kubernetes.io/name"}
	r, client := newSettingsReconciler(t, "gw-labels-current", renderedSettingsHashFor("managed", labels, nil), labels...)
	if err := r.Handle(context.Background(), gatewayEvent("gw-labels-current", "managed")); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("an unchanged allowlist must not re-render a converged gateway, got %d applies", client.updates)
	}
}

// Verifies: OSG-CORE-21.01
func TestConvergedGatewayUnconfiguredDeploymentIsNotReRendered(t *testing.T) {
	// The default deployment configures nothing deployment-owned, so a gateway
	// rendered before the hash existed is already consistent with it: re-rendering
	// it would roll the whole fleet on a controller upgrade for no change.
	r, client := newSettingsReconciler(t, "gw-unconfigured", "")
	r.operatorWorkspace = nil
	if err := r.Handle(context.Background(), gatewayEvent("gw-unconfigured", "managed")); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("an unconfigured deployment must not re-render a converged gateway, got %d applies", client.updates)
	}
}

// Verifies: OSG-CORE-21.01
func TestConvergedGatewayWithAConfiguredAllowlistRecordsItOnce(t *testing.T) {
	// The deployment configures an allowlist and the gateway records nothing: its
	// rendered configuration may predate the setting, so it converges once.
	r, client := newSettingsReconciler(t, "gw-labels-unrecorded", "", "openclaw.dev/*")
	err := r.Handle(context.Background(), gatewayEvent("gw-labels-unrecorded", "managed"))
	if !errors.Is(err, errReachedApply) || client.updates != 1 {
		t.Fatalf("a gateway with no recorded settings hash must re-render once when the deployment configures one, got err=%v applies=%d", err, client.updates)
	}
}

// Verifies: OSG-OPWS-03.02
func TestConvergedOperatorGatewayReRendersWhenOperatorSettingsChange(t *testing.T) {
	// Rendered under an allowlist that lacks the labels the gateway now needs.
	r, client := newSettingsReconciler(t, "gw-opws-stale",
		renderedSettingsHashFor("operator", []string{"app.kubernetes.io/name"}, testOperatorSettings("app.kubernetes.io/name")))
	err := r.Handle(context.Background(), gatewayEvent("gw-opws-stale", "operator"))
	if !errors.Is(err, errReachedApply) || client.updates != 1 {
		t.Fatalf("an operator gateway rendered under other administrator settings must re-render, got err=%v applies=%d", err, client.updates)
	}
}

// Verifies: OSG-OPWS-03.02
func TestConvergedOperatorGatewayWithCurrentOperatorSettingsIsLeftAlone(t *testing.T) {
	operator := testOperatorSettings("openclaw.dev/*", "app.kubernetes.io/name")
	r, client := newSettingsReconciler(t, "gw-opws-current", renderedSettingsHashFor("operator", nil, operator))
	if err := r.Handle(context.Background(), gatewayEvent("gw-opws-current", "operator")); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("unchanged operator settings must not re-render a converged gateway, got %d applies", client.updates)
	}
}

// Verifies: OSG-OPWS-03.01
func TestConvergedManagedGatewayIgnoresOperatorSettings(t *testing.T) {
	// Operator settings are rendered for operator gateways only, so a managed
	// gateway whose settings are otherwise current must not roll because an
	// administrator changed them (OSG-OPWS-03.01).
	labels := []string{"openclaw.dev/*"}
	r, client := newSettingsReconciler(t, "gw-managed", renderedSettingsHashFor("managed", labels, nil), labels...)
	r.operatorSandboxRuntimeClass = "kata"
	if err := r.Handle(context.Background(), gatewayEvent("gw-managed", "managed")); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("operator settings must not re-render a managed gateway, got %d applies", client.updates)
	}
}

// Verifies: OSG-CORE-21.01
func TestRenderedSettingsNeedUpdateReadsTheWorkloadAnnotation(t *testing.T) {
	ctx := context.Background()
	labels := []string{"openclaw.dev/*"}
	r, _ := newSettingsReconciler(t, "gw-read", renderedSettingsHashFor("managed", nil, nil), labels...)
	changed, err := r.renderedSettingsNeedUpdate(ctx, gatewayEvent("gw-read", "managed").Resource)
	if err != nil || !changed {
		t.Fatalf("stale rendered settings must report drift, got changed=%t err=%v", changed, err)
	}
	// A converged gateway whose workload is gone records nothing, so a deployment
	// that configures something reports drift and the pass recreates it.
	r, _ = newSettingsReconciler(t, "gw-new", "", labels...)
	if err := r.kubeOverride.AppsV1().Deployments(rolloutNamespace).Delete(ctx, helm.ReleaseName, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	changed, err = r.renderedSettingsNeedUpdate(ctx, gatewayEvent("gw-new", "managed").Resource)
	if err != nil || !changed {
		t.Fatalf("a converged gateway with no workload must re-render, got changed=%t err=%v", changed, err)
	}
}
