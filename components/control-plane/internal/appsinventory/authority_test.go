package appsinventory

import (
	"testing"

	v "github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

type inventoryFixture struct {
	ca                            *core.ConfigMap
	peer                          string
	input                         v.Resolve
	parent, workspace             *core.Namespace
	proxy, controller, supervisor *core.Pod
	policy                        *networking.NetworkPolicy
}

func newInventory(workspace string) *inventoryFixture {
	const instance, id = "hyp0", "0123456789abcdef"
	const parent = "openshell-" + id
	ns := parent + "-" + workspace
	ready := func(namespace, name, ip string, labels map[string]string) *core.Pod {
		return &core.Pod{
			ObjectMeta: meta.ObjectMeta{Namespace: namespace, Name: name, UID: types.UID(name + "-uid"), Labels: labels},
			Status: core.PodStatus{
				Phase: core.PodRunning, PodIP: ip,
				Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}},
				ContainerStatuses: []core.ContainerStatus{{Name: name, ContainerID: "cri-o://" + name, Ready: true,
					State: core.ContainerState{Running: &core.ContainerStateRunning{}}}},
			},
		}
	}
	p := ready("hypershell-apps", "istio-proxy", "10.0.0.2", map[string]string{gatewayLabel: "hypershell-apps"})
	p.Spec.ServiceAccountName = "hypershell-apps-openshift-default"
	c := ready(instance, "controller", "10.0.0.3", map[string]string{"app": "hypershell-controller"})
	c.Spec.ServiceAccountName = "hypershell-controller"
	s := ready(ns, "supervisor", "10.0.0.4", map[string]string{
		"openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": id,
		"openshell.ai/boundary-role": "supervisor", "openshell.ai/sandbox-id": "stable",
		"openshell.ai/sandbox-workspace": workspace,
	})
	s.OwnerReferences = []meta.OwnerReference{{Kind: "Sandbox", APIVersion: "agents.x-k8s.io/v1beta1", Name: "demo", UID: "owner"}}
	s.Spec.Containers = []core.Container{{Name: "supervisor", Env: []core.EnvVar{{Name: "OPENSHELL_APP_LISTENER_ENABLED", Value: "true"}}}}
	workload := func(p *core.Pod) v.Workload {
		return v.Workload{Name: p.Name, UID: string(p.UID), ContainerID: p.Status.ContainerStatuses[0].ContainerID}
	}
	namespace := func(name string, labels map[string]string) *core.Namespace {
		return &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: name, UID: types.UID(name + "-uid"), Labels: labels}, Status: core.NamespaceStatus{Phase: core.NamespaceActive}}
	}
	space := namespace(ns, map[string]string{"openshell.ai/managed-by": "openshell", "openshell.ai/gateway-id": id, "openshell.ai/sandbox-workspace": workspace})
	port, tcp := intstr.FromInt32(9443), core.ProtocolTCP
	return &inventoryFixture{
		peer: p.Status.PodIP, proxy: p, controller: c, supervisor: s, workspace: space,
		parent: namespace(parent, map[string]string{"hypershell.redhat.io/managed": "true", "hypershell.redhat.io/instance": instance}),
		input: v.Resolve{Source: c.Status.PodIP, Request: v.Request{Installation: instance, Replica: workload(p), Controller: workload(c), Target: &v.Target{
			Gateway: parent, Workspace: workspace, WorkspaceUID: string(space.UID), Sandbox: "demo", SandboxID: "stable", Service: "web", Revision: "generation-1",
			Supervisor: workload(s), Root: []byte("fixture CA"),
		}}},
		ca: &core.ConfigMap{
			ObjectMeta: meta.ObjectMeta{Name: "hsapp-ca", Namespace: parent, Labels: map[string]string{"hypershell.io/app-controller": instance, "hypershell.io/app-gateway": parent}},
			Data:       map[string]string{"ca.crt": "fixture CA"},
		},
		policy: &networking.NetworkPolicy{
			ObjectMeta: meta.ObjectMeta{Name: "hsapp-ingress", Namespace: ns, Labels: map[string]string{"hypershell.io/app-controller": instance, "hypershell.io/app-gateway": parent}},
			Spec: networking.NetworkPolicySpec{
				PolicyTypes: []networking.PolicyType{networking.PolicyTypeIngress},
				PodSelector: meta.LabelSelector{MatchLabels: map[string]string{"openshell.ai/boundary-role": "supervisor"}},
				Ingress: []networking.NetworkPolicyIngressRule{{
					From: []networking.NetworkPolicyPeer{{
						NamespaceSelector: &meta.LabelSelector{MatchLabels: map[string]string{"kubernetes.io/metadata.name": "hypershell-apps"}},
						PodSelector:       &meta.LabelSelector{MatchLabels: map[string]string{gatewayLabel: "hypershell-apps"}},
					}},
					Ports: []networking.NetworkPolicyPort{{Port: &port, Protocol: &tcp}},
				}},
			},
		},
	}
}

func (f *inventoryFixture) client() *fake.Clientset {
	return fake.NewClientset(f.proxy, f.controller, f.parent, f.workspace, f.ca, f.policy, f.supervisor)
}

// Verifies: OSG-SVCX-31.02
func TestAuthorityUsesCurrentInventoryBeforeRouteAttachment(t *testing.T) {
	for _, workspace := range []string{"default", "team-a"} {
		t.Run(workspace, func(t *testing.T) {
			f := newInventory(workspace)
			k := f.client()
			resolve := Authority(k)
			ctx := t.Context()
			got, err := resolve(ctx, f.peer, f.input)
			if err != nil || got.IP != "10.0.0.4" {
				t.Fatalf("initial resolution: %#v, %v", got, err)
			}
			for _, action := range k.Actions() {
				if action.GetVerb() != "get" {
					t.Fatalf("expected read only, got %s", action.GetVerb())
				}
				switch action.GetResource().Resource {
				case "pods", "namespaces", "networkpolicies":
				case "configmaps":
					if action.GetNamespace() != f.parent.Name || action.(interface{ GetName() string }).GetName() != "hsapp-ca" {
						t.Fatal("unexpected ConfigMap lookup")
					}
				default:
					t.Fatalf("unexpected lookup %s", action.GetResource().Resource)
				}
			}
			f.supervisor.Status.PodIP = "10.0.0.5"
			pods := k.CoreV1().Pods(f.workspace.Name)
			if _, err := pods.UpdateStatus(ctx, f.supervisor, meta.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			if got, err := resolve(ctx, f.peer, f.input); err != nil || got.IP != "10.0.0.5" {
				t.Fatalf("stale inventory: %#v, %v", got, err)
			}
			f.supervisor.Status.ContainerStatuses[0].ContainerID = "cri-o://replacement"
			if _, err := pods.UpdateStatus(ctx, f.supervisor, meta.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			if got, err := resolve(ctx, f.peer, f.input); err == nil || got.IP != "" {
				t.Fatalf("accepted replaced container: %#v, %v", got, err)
			}
			f.input.Request.Target = nil
			if got, err := resolve(ctx, f.peer, f.input); err != nil || got.IP != "" {
				t.Fatalf("Envoy-only lookup returned a destination: %#v, %v", got, err)
			}
		})
	}
}

// Verifies: OSG-SVCX-31.02
func TestAuthorityDeniesUnverifiedDestinations(t *testing.T) {
	now := meta.Now()
	for name, mutate := range map[string]func(*inventoryFixture){
		"wrong gateway peer":       func(f *inventoryFixture) { f.peer = f.controller.Status.PodIP },
		"missing gateway peer":     func(f *inventoryFixture) { f.peer = "" },
		"restarted proxy":          func(f *inventoryFixture) { f.input.Request.Replica.ContainerID = "old" },
		"wrong gateway account":    func(f *inventoryFixture) { f.proxy.Spec.ServiceAccountName = "other" },
		"wrong gateway label":      func(f *inventoryFixture) { delete(f.proxy.Labels, gatewayLabel) },
		"wrong controller address": func(f *inventoryFixture) { f.input.Source = f.supervisor.Status.PodIP },
		"empty controller address": func(f *inventoryFixture) { f.input.Source = "" },
		"wrong installation":       func(f *inventoryFixture) { f.input.Request.Installation = "hyp0-spoke1" },
		"wrong controller account": func(f *inventoryFixture) { f.controller.Spec.ServiceAccountName = "default" },
		"wrong controller label":   func(f *inventoryFixture) { f.controller.Labels["app"] = "other" },
		"replaced controller":      func(f *inventoryFixture) { f.controller.UID = "other" },
		"draining controller":      func(f *inventoryFixture) { f.controller.DeletionTimestamp = &now },
		"forged root":              func(f *inventoryFixture) { f.input.Request.Target.Root = []byte("foreign CA") },
		"wrong trust owner":        func(f *inventoryFixture) { f.ca.Labels["hypershell.io/app-controller"] = "other" },
		"missing root":             func(f *inventoryFixture) { f.ca.Name = "other" },
		"root deleting":            func(f *inventoryFixture) { f.ca.DeletionTimestamp = &now },
		"policy extra expression": func(f *inventoryFixture) {
			f.policy.Spec.Ingress[0].From[0].PodSelector.MatchExpressions = []meta.LabelSelectorRequirement{{Key: "app", Operator: meta.LabelSelectorOpExists}}
		},
		"policy arbitrary sources": func(f *inventoryFixture) {
			f.policy.Spec.Ingress[0].From[0].IPBlock = &networking.IPBlock{CIDR: "0.0.0.0/0"}
		},
		"missing parent":      func(f *inventoryFixture) { f.parent.Name = "other" },
		"tenant mismatch":     func(f *inventoryFixture) { f.parent.Labels["hypershell.redhat.io/instance"] = "hyp0-spoke1" },
		"unmanaged parent":    func(f *inventoryFixture) { delete(f.parent.Labels, "hypershell.redhat.io/managed") },
		"terminating parent":  func(f *inventoryFixture) { f.parent.Status.Phase = core.NamespaceTerminating },
		"replaced workspace":  func(f *inventoryFixture) { f.workspace.UID = "other" },
		"wrong workspace":     func(f *inventoryFixture) { f.workspace.Labels["openshell.ai/sandbox-workspace"] = "default" },
		"wrong gateway":       func(f *inventoryFixture) { f.workspace.Labels["openshell.ai/gateway-id"] = "other" },
		"missing policy":      func(f *inventoryFixture) { f.policy.Name = "other" },
		"foreign policy":      func(f *inventoryFixture) { f.policy.Labels["hypershell.io/app-controller"] = "other" },
		"policy deleting":     func(f *inventoryFixture) { f.policy.DeletionTimestamp = &now },
		"policy wrong port":   func(f *inventoryFixture) { f.policy.Spec.Ingress[0].Ports[0].Port.IntVal = 15000 },
		"policy broad access": func(f *inventoryFixture) { f.policy.Spec.Ingress[0].From = nil },
		"policy wrong peer": func(f *inventoryFixture) {
			f.policy.Spec.Ingress[0].From[0].PodSelector.MatchLabels[gatewayLabel] = "other"
		},
		"policy excludes supervisor": func(f *inventoryFixture) { f.policy.Spec.PodSelector.MatchLabels["app"] = "other" },
		"egress only policy": func(f *inventoryFixture) {
			f.policy.Spec.PolicyTypes = []networking.PolicyType{networking.PolicyTypeEgress}
		},
		"missing supervisor":   func(f *inventoryFixture) { f.supervisor.Name = "other" },
		"wrong supervisor uid": func(f *inventoryFixture) { f.input.Request.Target.Supervisor.UID = "forged" },
		"forged sandbox":       func(f *inventoryFixture) { f.input.Request.Target.SandboxID = "other" },
		"wrong owner":          func(f *inventoryFixture) { f.supervisor.OwnerReferences[0].Name = "other" },
		"no listener":          func(f *inventoryFixture) { f.supervisor.Spec.Containers[0].Env = nil },
		"host network":         func(f *inventoryFixture) { f.supervisor.Spec.HostNetwork = true },
		"loopback":             func(f *inventoryFixture) { f.supervisor.Status.PodIP = "127.0.0.1" },
		"link local":           func(f *inventoryFixture) { f.supervisor.Status.PodIP = "169.254.169.254" },
		"ip and port":          func(f *inventoryFixture) { f.supervisor.Status.PodIP = "10.0.0.4:443" },
		"arbitrary host":       func(f *inventoryFixture) { f.input.Request.Target.Service = "bad.example.invalid" },
		"arbitrary path":       func(f *inventoryFixture) { f.input.Request.Target.Supervisor.Name = "../other" },
		"missing revision":     func(f *inventoryFixture) { f.input.Request.Target.Revision = "" },
		"not running":          func(f *inventoryFixture) { f.supervisor.Status.ContainerStatuses[0].State.Running = nil },
		"not ready":            func(f *inventoryFixture) { f.supervisor.Status.Conditions[0].Status = core.ConditionFalse },
	} {
		t.Run(name, func(t *testing.T) {
			f := newInventory("team-a")
			mutate(f)
			got, err := Authority(f.client())(t.Context(), f.peer, f.input)
			if err == nil || got.IP != "" {
				t.Fatalf("unexpected destination: %#v, %v", got, err)
			}
		})
	}
}
