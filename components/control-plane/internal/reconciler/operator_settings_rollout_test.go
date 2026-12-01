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

// newOperatorSettingsReconciler builds a reconciler that renders
// testOperatorSettings("openclaw.dev/*", "app.kubernetes.io/name") for a
// converged gateway whose workload recorded renderedHash, or recorded no hash
// at all when renderedHash is empty. It starts from the policy-defaults fixture
// with current fleet defaults, so only the operator settings hash can reopen
// the generation gate.
func newOperatorSettingsReconciler(t *testing.T, gatewayID, renderedHash string) (*GatewayReconciler, *applyRecordingGatewayClient) {
	t.Helper()
	r, client := newRolloutReconciler(t, gatewayID, hashOf(t, "700m"), "700m")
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
	deployment.Spec.Template.Annotations[helm.OperatorSettingsHashAnnotation] = renderedHash
	if _, err := r.kubeOverride.AppsV1().Deployments(rolloutNamespace).Update(ctx, deployment, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	return r, client
}

// operatorGatewayEvent is a converged gateway event in the given workspace mode.
func operatorGatewayEvent(gatewayID, workspaceMode string) watcher.Event[*pb.Gateway] {
	event := runningGatewayEvent(gatewayID)
	event.Resource.WorkspaceMode = &workspaceMode
	return event
}

// renderedOperatorSettingsHash is the hash the reconciler under test records
// when it renders now.
func renderedOperatorSettingsHash(t *testing.T, labels ...string) string {
	t.Helper()
	hash, ok := (&GatewayReconciler{
		operatorWorkspace:           testOperatorSettings(labels...),
		operatorNamespaceLabelKey:   "hypershell.io/gateway",
		operatorSandboxRuntimeClass: "openshell-sandbox",
	}).operatorSettingsHash()
	if !ok {
		t.Fatal("operator settings must resolve to a hash")
	}
	return hash
}

// Verifies: OSG-OPWS-03.02
func TestConvergedOperatorGatewayReRendersWhenOperatorSettingsChange(t *testing.T) {
	// Rendered under an allowlist that lacks the labels the gateway now needs.
	r, client := newOperatorSettingsReconciler(t, "gw-opws-stale", renderedOperatorSettingsHash(t, "app.kubernetes.io/name"))
	err := r.Handle(context.Background(), operatorGatewayEvent("gw-opws-stale", "operator"))
	if !errors.Is(err, errReachedApply) || client.updates != 1 {
		t.Fatalf("an operator gateway rendered under other administrator settings must re-render, got err=%v applies=%d", err, client.updates)
	}
}

// Verifies: OSG-OPWS-03.02
func TestConvergedOperatorGatewayWithCurrentOperatorSettingsIsLeftAlone(t *testing.T) {
	r, client := newOperatorSettingsReconciler(t, "gw-opws-current",
		renderedOperatorSettingsHash(t, "openclaw.dev/*", "app.kubernetes.io/name"))
	if err := r.Handle(context.Background(), operatorGatewayEvent("gw-opws-current", "operator")); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("unchanged operator settings must not re-render a converged gateway, got %d applies", client.updates)
	}
}

// Verifies: OSG-OPWS-03.02
func TestConvergedOperatorGatewayWithoutRecordedSettingsReRenders(t *testing.T) {
	// A gateway rendered before the hash existed carries no annotation. Its
	// rendered configuration may predate the current administrator settings, so
	// it converges once instead of never.
	r, client := newOperatorSettingsReconciler(t, "gw-opws-unrecorded", "")
	err := r.Handle(context.Background(), operatorGatewayEvent("gw-opws-unrecorded", "operator"))
	if !errors.Is(err, errReachedApply) || client.updates != 1 {
		t.Fatalf("an operator gateway with no recorded settings hash must re-render, got err=%v applies=%d", err, client.updates)
	}
}

// Verifies: OSG-OPWS-03.02, OSG-OPWS-03.01
func TestConvergedManagedGatewayIgnoresOperatorSettings(t *testing.T) {
	// A managed gateway renders no operator settings, so it must neither carry
	// their hash nor be rolled for them: rolling it would be a needless outage
	// and, with no annotation to compare, an endless one.
	r, client := newOperatorSettingsReconciler(t, "gw-managed", "")
	if err := r.Handle(context.Background(), operatorGatewayEvent("gw-managed", "managed")); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("operator settings must not re-render a managed gateway, got %d applies", client.updates)
	}
}

// Verifies: OSG-OPWS-03.02
func TestOperatorSettingsNeedUpdateReadsTheWorkloadAnnotation(t *testing.T) {
	r, _ := newOperatorSettingsReconciler(t, "gw-opws-read", renderedOperatorSettingsHash(t, "app.kubernetes.io/name"))
	ctx := context.Background()
	changed, err := r.operatorSettingsNeedUpdate(ctx, operatorGatewayEvent("gw-opws-read", "operator").Resource)
	if err != nil || !changed {
		t.Fatalf("stale rendered settings must report drift, got changed=%t err=%v", changed, err)
	}
	// A gateway with no workload yet is not drift: provisioning renders it.
	r, _ = newOperatorSettingsReconciler(t, "gw-opws-new", "")
	if err := r.kubeOverride.AppsV1().Deployments(rolloutNamespace).Delete(ctx, helm.ReleaseName, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	changed, err = r.operatorSettingsNeedUpdate(ctx, operatorGatewayEvent("gw-opws-new", "operator").Resource)
	if err != nil || changed {
		t.Fatalf("a gateway with no workload yet is not drift, got changed=%t err=%v", changed, err)
	}
}
