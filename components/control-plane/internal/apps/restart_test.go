package apps

import (
	"context"
	"errors"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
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
	image := "registry.example/supervisor@sha256:" + strings.Repeat("a", 64)
	p.Spec.Containers[0].Image = "supervisor:v1"
	p.Status.ContainerStatuses = []core.ContainerStatus{{Name: "supervisor", Ready: true, ImageID: image}}
	reviewed := "stable:old:" + digestID(image)
	for _, tc := range []struct {
		image   string
		allowed bool
	}{{image, true}, {"supervisor:v1", false}, {"registry.example/supervisor@sha256:" + strings.Repeat("b", 64), false}, {"supervisor:v2", false}, {"", false}} {
		cm := &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: "openshell-gateway-config"}, Data: map[string]string{"gateway.toml": "[openshell.drivers.kubernetes]\nsupervisor_image = \"" + tc.image + "\""}}
		c := &controller{kube: fake.NewSimpleClientset(ns, p, cm), enabled: map[string]bool{g.Name: true}, connected: map[string]bool{g.Name: true}}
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
		c.restartOne(t.Context(), g, &pb.SupervisorRestart{Version: reviewed, Sandbox: "demo", Operation: "op", State: "restarting"}, make(chan *pb.SupervisorRestart, 1))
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
		c.restartOne(t.Context(), g, &pb.SupervisorRestart{Version: reviewed, Sandbox: "demo", Operation: "op", State: "restarting"}, done)
		if got := (<-done).State; got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
}

// Verifies: OSG-SVCX-17.04
func TestRestartRecoveryRejectsMovedImage(t *testing.T) {
	g, _ := discoveryGateway("openshell-deadbeefdeadbeef", "managed")
	ns := &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: g.Namespace, Labels: map[string]string{"openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": "deadbeefdeadbeef", "openshell.ai/sandbox-workspace": "default"}}}
	cm := &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: "openshell-gateway-config"}, Data: map[string]string{"gateway.toml": "[openshell.drivers.kubernetes]\nsupervisor_image = \"registry.example/supervisor@sha256:" + strings.Repeat("b", 64) + "\""}}
	c := &controller{kube: fake.NewSimpleClientset(ns, cm), restart: func(context.Context, string, string, string, string, string, bool) (string, error) {
		t.Fatal("start dispatched with changed image")
		return "", nil
	}}
	for _, v := range []string{"stable:old", "stable:old:" + digestID("supervisor@sha256:"+strings.Repeat("a", 64))} {
		done := make(chan *pb.SupervisorRestart, 1)
		c.restartOne(t.Context(), g, &pb.SupervisorRestart{Version: v, Sandbox: "demo", Operation: "op", State: "starting"}, done)
		if (<-done).State != "failed" {
			t.Fatal("unverified start did not fail")
		}
	}
}

// The API keeps a pending restart after exposure is turned off. The
// controller finishes an issued stop by starting the same sandbox, never
// issues a stop that was not yet sent, and completes once the replacement
// supervisor is ready with the unchanged identity and image.
// Verifies: OSG-SVCX-17.04
func TestPendingRestartCompletesAfterExposureOff(t *testing.T) {
	const gid = "deadbeefdeadbeef"
	g, _ := discoveryGateway("openshell-"+gid, "managed")
	ns := &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: g.Namespace, Labels: map[string]string{"openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": gid, "openshell.ai/sandbox-workspace": "default"}}}
	image := "registry.example/supervisor@sha256:" + strings.Repeat("a", 64)
	moved := "registry.example/supervisor@sha256:" + strings.Repeat("b", 64)
	reviewed := "stable:old:" + digestID(image)
	pod := func(uid, sandboxID, imageID string) *core.Pod {
		return &core.Pod{ObjectMeta: meta.ObjectMeta{Namespace: g.Namespace, Name: "supervisor-" + uid, UID: types.UID(uid), Labels: map[string]string{"openshell.ai/boundary-role": "supervisor", "openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": gid, "openshell.ai/sandbox-id": sandboxID}, OwnerReferences: []meta.OwnerReference{{Kind: "Sandbox", APIVersion: "agents.x-k8s.io/v1beta1", Name: "demo"}}}, Spec: core.PodSpec{Containers: []core.Container{{Name: "supervisor"}}}, Status: core.PodStatus{Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}, ContainerStatuses: []core.ContainerStatus{{Name: "supervisor", Ready: true, ImageID: imageID}}}}
	}
	configFor := func(img string) *core.ConfigMap {
		return &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: "openshell-gateway-config"}, Data: map[string]string{"gateway.toml": "[openshell.drivers.kubernetes]\nsupervisor_image = \"" + img + "\""}}
	}
	type call struct {
		ns, sandbox, id, operation, phase string
		mayStop                           bool
	}
	for _, tc := range []struct {
		name     string
		objs     []runtime.Object
		state    string
		disabled bool
		reply    string
		want     string
		wantCall *call
	}{
		// The stop was never sent: the original, restartable supervisor
		// still runs. No stop is authorized and the observation fails the
		// restart.
		{name: "unsent stop fails", objs: []runtime.Object{ns, configFor(image), pod("old", "stable", image)}, state: "restarting", disabled: true, reply: "failed", want: "failed",
			wantCall: &call{g.GatewayNamespace, "demo", "stable", "op", "restarting", false}},
		// A stop that may have been sent resumes to start.
		{name: "sent stop resumes", objs: []runtime.Object{ns}, state: "restarting", disabled: true, reply: "starting", want: "starting",
			wantCall: &call{g.GatewayNamespace, "demo", "stable", "op", "restarting", false}},
		// An issued stop finishes by starting the same sandbox under the
		// same operation and reviewed image.
		{name: "issued stop starts same sandbox", objs: []runtime.Object{ns, configFor(image)}, state: "starting", disabled: true, reply: "verifying", want: "verifying",
			wantCall: &call{g.GatewayNamespace, "demo", "stable", "op", "starting", false}},
		{name: "moved image never starts", objs: []runtime.Object{ns, configFor(moved)}, state: "starting", disabled: true, want: "failed"},
		// Without exposure the restarted supervisor has no listener.
		{name: "replacement ready", objs: []runtime.Object{ns, pod("new", "stable", image)}, state: "verifying", disabled: true, want: "ready"},
		{name: "replacement with changed identity", objs: []runtime.Object{ns, pod("new", "other", image)}, state: "verifying", disabled: true, want: "failed"},
		{name: "replacement with changed image", objs: []runtime.Object{ns, pod("new", "stable", moved)}, state: "verifying", disabled: true, want: "failed"},
		// While exposure is on, a replacement without the listener fails.
		{name: "exposure on requires listener", objs: []runtime.Object{ns, pod("new", "stable", image)}, state: "verifying", want: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got *call
			c := &controller{kube: fake.NewSimpleClientset(tc.objs...), managed: true, enabled: map[string]bool{g.Name: !tc.disabled}, disabled: map[string]bool{g.Name: tc.disabled}, connected: map[string]bool{g.Name: !tc.disabled},
				restart: func(_ context.Context, ns, sandbox, id, operation, phase string, mayStop bool) (string, error) {
					got = &call{ns, sandbox, id, operation, phase, mayStop}
					return tc.reply, nil
				}}
			done := make(chan *pb.SupervisorRestart, 1)
			c.restartOne(t.Context(), g, &pb.SupervisorRestart{Version: reviewed, Sandbox: "demo", Operation: "op", State: tc.state}, done)
			out := <-done
			if out.State != tc.want || out.Operation != "op" || out.Sandbox != "demo" || out.Version != reviewed {
				t.Fatalf("result %+v, want state %s", out, tc.want)
			}
			if (got == nil) != (tc.wantCall == nil) || (got != nil && *got != *tc.wantCall) {
				t.Fatalf("restart call %+v, want %+v", got, tc.wantCall)
			}
		})
	}
}

// Verifies: OSG-SVCX-18.01
func TestRedactedErrorsKeepCauseWithoutResponseBody(t *testing.T) {
	cause := errors.New(`keycloak DELETE /clients/x returned 500: {"secret":"s3cr3t"}`)
	err := redactError(cause)
	if strings.Contains(err.Error(), "s3cr3t") || !strings.Contains(err.Error(), "returned 500") || !errors.Is(err, cause) {
		t.Fatalf("redaction %q", err)
	}
	if redactError(nil) != nil {
		t.Fatal("nil error redacted to non-nil")
	}
}
