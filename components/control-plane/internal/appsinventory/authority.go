// Package appsinventory validates verifier operations against read-only
// Kubernetes inventory. It runs outside the application Gateway pod.
package appsinventory

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	v "github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const (
	gateway      = "hypershell-apps"
	controller   = "hypershell-controller"
	gatewayLabel = "gateway.networking.k8s.io/gateway-name"
)

var errDenied = errors.New("workload authorization failed")

func Run(ctx context.Context) error {
	config, err := rest.InClusterConfig()
	if err != nil {
		return fmt.Errorf("inventory configuration: %w", err)
	}
	config.QPS, config.Burst = 25, 40
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return fmt.Errorf("inventory client: %w", err)
	}
	return v.RunInventory(ctx, Authority(client))
}

func pod(ctx context.Context, k kubernetes.Interface, ns string, w v.Workload, ip, container string) (*core.Pod, error) {
	if w.UID == "" || len(validation.IsDNS1123Subdomain(w.Name)) != 0 {
		return nil, errDenied
	}
	p, err := k.CoreV1().Pods(ns).Get(ctx, w.Name, meta.GetOptions{})
	if err != nil || string(p.UID) != w.UID || p.DeletionTimestamp != nil || p.Spec.HostNetwork || p.Status.Phase != core.PodRunning {
		return nil, errDenied
	}
	a, err := netip.ParseAddr(p.Status.PodIP)
	if err != nil || !a.IsGlobalUnicast() || a.Zone() != "" || (ip != "" && p.Status.PodIP != ip) {
		return nil, errDenied
	}
	for _, cond := range p.Status.Conditions {
		if cond.Type != core.PodReady || cond.Status != core.ConditionTrue {
			continue
		}
		if container == "" {
			return p, nil
		}
		for _, st := range p.Status.ContainerStatuses {
			if st.Name == container && st.Ready && st.State.Running != nil && st.ContainerID != "" && st.ContainerID == w.ContainerID {
				return p, nil
			}
		}
	}
	return nil, errDenied
}

// Authority accepts only the source IP observed by the mTLS server. The
// supervisor destination is always derived here, never from a client URL.
func Authority(k kubernetes.Interface) v.Authority {
	return func(ctx context.Context, peer string, r v.Resolve) (v.Answer, error) {
		q := r.Request
		if peer == "" || r.Source == "" || len(validation.IsDNS1123Label(q.Installation)) != 0 {
			return v.Answer{}, errDenied
		}
		p, err := pod(ctx, k, gateway, q.Replica, peer, "istio-proxy")
		if err != nil || p.Labels[gatewayLabel] != gateway || p.Spec.ServiceAccountName != "hypershell-apps-openshift-default" {
			return v.Answer{}, errDenied
		}
		c, err := pod(ctx, k, q.Installation, q.Controller, r.Source, "")
		if err != nil || c.Labels["app"] != controller || c.Spec.ServiceAccountName != controller {
			return v.Answer{}, errDenied
		}
		if q.Target == nil {
			return v.Answer{}, nil
		}
		return destination(ctx, k, q.Installation, *q.Target)
	}
}

func destination(ctx context.Context, k kubernetes.Interface, instance string, t v.Target) (v.Answer, error) {
	if !t.Valid() {
		return v.Answer{}, errDenied
	}
	parent, err := k.CoreV1().Namespaces().Get(ctx, t.Gateway, meta.GetOptions{})
	if err != nil || parent.DeletionTimestamp != nil || parent.Status.Phase != core.NamespaceActive || parent.Labels["hypershell.redhat.io/managed"] != "true" || parent.Labels["hypershell.redhat.io/instance"] != instance {
		return v.Answer{}, errDenied
	}
	id := strings.TrimPrefix(t.Gateway, "openshell-")
	ns := t.Gateway + "-" + t.Workspace
	space, err := k.CoreV1().Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil || space.DeletionTimestamp != nil || space.Status.Phase != core.NamespaceActive || string(space.UID) != t.WorkspaceUID ||
		space.Labels["openshell.ai/managed-by"] != "openshell" || space.Labels["openshell.ai/gateway-id"] != id || space.Labels["openshell.ai/sandbox-workspace"] != t.Workspace {
		return v.Answer{}, errDenied
	}
	ca, err := k.CoreV1().ConfigMaps(t.Gateway).Get(ctx, "hsapp-ca", meta.GetOptions{})
	if err != nil || ca.DeletionTimestamp != nil || ca.Data["ca.crt"] != string(t.Root) || ca.Labels["hypershell.io/app-controller"] != instance || ca.Labels["hypershell.io/app-gateway"] != t.Gateway {
		return v.Answer{}, errDenied
	}
	policy, err := k.NetworkingV1().NetworkPolicies(ns).Get(ctx, "hsapp-ingress", meta.GetOptions{})
	if err != nil || !admitted(policy, t.Gateway, instance) {
		return v.Answer{}, errDenied
	}
	p, err := pod(ctx, k, ns, t.Supervisor, "", "supervisor")
	if err != nil || p.Labels["openshell.ai/managed-by"] != "openshell" || p.Labels["openshell.ai/gateway-id"] != id || p.Labels["openshell.ai/boundary-role"] != "supervisor" || p.Labels["openshell.ai/sandbox-id"] != t.SandboxID {
		return v.Answer{}, errDenied
	}
	if ws, ok := p.Labels["openshell.ai/sandbox-workspace"]; ok && ws != t.Workspace {
		return v.Answer{}, errDenied
	}
	owner, listener := false, false
	for _, ref := range p.OwnerReferences {
		if ref.Kind == "Sandbox" && strings.HasPrefix(ref.APIVersion, "agents.x-k8s.io/") && ref.Name == t.Sandbox && ref.UID != "" {
			owner = true
		}
	}
	for _, c := range p.Spec.Containers {
		if c.Name == "supervisor" {
			for _, env := range c.Env {
				if env.Name == "OPENSHELL_APP_LISTENER_ENABLED" && env.Value == "true" {
					listener = true
				}
			}
		}
	}
	if !owner || !listener {
		return v.Answer{}, errDenied
	}
	return v.Answer{IP: p.Status.PodIP}, nil
}

func admitted(p *networking.NetworkPolicy, gw, instance string) bool {
	if len(p.Spec.PolicyTypes) != 1 || p.Spec.PolicyTypes[0] != networking.PolicyTypeIngress || len(p.Spec.PodSelector.MatchLabels) != 1 || len(p.Spec.PodSelector.MatchExpressions) != 0 || p.DeletionTimestamp != nil || p.Labels["hypershell.io/app-controller"] != instance || p.Labels["hypershell.io/app-gateway"] != gw ||
		len(p.Spec.Ingress) != 1 || p.Spec.PodSelector.MatchLabels["openshell.ai/boundary-role"] != "supervisor" {
		return false
	}
	rule := p.Spec.Ingress[0]
	if len(rule.From) != 1 || len(rule.Ports) != 1 {
		return false
	}
	peer, port := rule.From[0], rule.Ports[0]
	return peer.IPBlock == nil && peer.NamespaceSelector != nil && len(peer.NamespaceSelector.MatchLabels) == 1 && len(peer.NamespaceSelector.MatchExpressions) == 0 && peer.NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] == gateway &&
		peer.PodSelector != nil && len(peer.PodSelector.MatchLabels) == 1 && len(peer.PodSelector.MatchExpressions) == 0 && peer.PodSelector.MatchLabels[gatewayLabel] == gateway &&
		port.Port != nil && port.Port.IntVal == 9443 && port.EndPort == nil && port.Protocol != nil && *port.Protocol == core.ProtocolTCP
}
