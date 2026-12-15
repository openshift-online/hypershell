package apps

import (
	"context"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

// Verifies: OSG-SVCX-17.02
func TestSupervisorIdentityAndReplacement(t *testing.T) {
	const id = "deadbeefdeadbeef"
	g, _ := discoveryGateway("openshell-"+id, "managed")
	ns := &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: g.Namespace, Labels: map[string]string{"openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": id, "openshell.ai/sandbox-workspace": "default"}}}
	p := &core.Pod{ObjectMeta: meta.ObjectMeta{Namespace: g.Namespace, Name: "supervisor", UID: "old", Labels: map[string]string{"openshell.ai/boundary-role": "supervisor", "openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": id, "openshell.ai/sandbox-id": "stable"}, OwnerReferences: []meta.OwnerReference{{Kind: "Sandbox", APIVersion: "agents.x-k8s.io/v1beta1", Name: "demo"}}}, Spec: core.PodSpec{Containers: []core.Container{{Name: "supervisor"}}}, Status: core.PodStatus{Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}}}
	s, ok := identifySupervisor(p, g)
	if !ok || s.listener || s.name != "demo" {
		t.Fatal("missing supervisor not detected")
	}
	// Verifies: OSG-SVCX-17.04
	p.Spec.Containers[0].Image = "supervisor:v1"
	for _, tc := range []struct {
		image   string
		allowed bool
	}{{"supervisor:v1", true}, {"supervisor:v2", false}, {"", false}} {
		cm := &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: "openshell-gateway-config"}, Data: map[string]string{"gateway.toml": "[openshell.drivers.kubernetes]\nsupervisor_image = \"" + tc.image + "\""}}
		c := &controller{kube: fake.NewSimpleClientset(ns, p, cm), enabled: map[string]bool{g.Name: true}}
		list, err := c.supervisors(t.Context(), g)
		if err != nil || len(list) != 1 || list[0].restartAllowed != tc.allowed {
			t.Fatalf("eligibility %q: %v %v", tc.image, list, err)
		}
		called := false
		c.restart = func(_ context.Context, _, _, _, _, _ string, mayStop bool) (string, error) {
			called = true
			if mayStop != tc.allowed {
				t.Fatal("image check bypassed")
			}
			return "failed", nil
		}
		c.restartOne(t.Context(), g, &pb.SupervisorRestart{Version: "stable:old", Sandbox: "demo", Operation: "op", State: "restarting"}, make(chan *pb.SupervisorRestart, 1))
		if !called {
			t.Fatal("expected observation")
		}
	}
	p.UID = "new"
	p.Spec.Containers[0].Env = []core.EnvVar{{Name: "OPENSHELL_APP_LISTENER_ENABLED", Value: "true"}}
	for _, want := range []string{"ready", "failed"} {
		if want == "failed" {
			p.Labels["openshell.ai/sandbox-id"] = "replacement"
		}
		c := &controller{kube: fake.NewSimpleClientset(ns, p), restart: func(context.Context, string, string, string, string, string, bool) (string, error) {
			t.Fatal("must not stop a replacement")
			return "", nil
		}}
		done := make(chan *pb.SupervisorRestart, 1)
		c.restartOne(t.Context(), g, &pb.SupervisorRestart{Version: "stable:old", Sandbox: "demo", Operation: "op", State: "restarting"}, done)
		if got := (<-done).State; got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
}
