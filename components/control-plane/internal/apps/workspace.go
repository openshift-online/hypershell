package apps

import (
	"context"
	"errors"
	"strings"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// workspaceGateway derives a namespace from an already admitted managed
// gateway and a workspace name. Never take the namespace from discovery.
func workspaceGateway(g Gateway, workspace string) (Gateway, bool) {
	if !gatewayNamespace.MatchString(g.GatewayNamespace) || !workspaceName.MatchString(workspace) {
		return Gateway{}, false
	}
	g.Workspace = workspace
	g.Namespace = g.GatewayNamespace + "-" + workspace
	return g, true
}

func ownsWorkspace(g Gateway, ns *core.Namespace) bool {
	expected, ok := workspaceGateway(g, g.Workspace)
	return ok && ns != nil && ns.DeletionTimestamp == nil && ns.Status.Phase != core.NamespaceTerminating &&
		g.Namespace == expected.Namespace && ns.Name == expected.Namespace &&
		ns.Labels["openshell.ai/managed-by"] == "openshell" &&
		ns.Labels["openshell.ai/gateway-id"] == strings.TrimPrefix(g.GatewayNamespace, "openshell-") &&
		ns.Labels["openshell.ai/sandbox-workspace"] == g.Workspace
}

func (c *controller) liveWorkspace(ctx context.Context, g Gateway) bool {
	ns, err := c.kube.CoreV1().Namespaces().Get(ctx, g.Namespace, meta.GetOptions{})
	if err != nil || !ownsWorkspace(g, ns) {
		return false
	}
	if !c.managed || !g.allWorkspaces {
		return true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	uid, ok := c.readyWorkspaces[g.Name][g.Namespace]
	return ok && uid == ns.UID
}

// workspaceOwner parses only exact managed names. It selects which gateway
// to wake, never authorizes access or proves that the namespace is live.
func workspaceOwner(name string) string {
	const n = len("openshell-0123456789abcdef")
	if workspaceNamespacePattern.MatchString(name) {
		return name[:n]
	}
	return ""
}

func serviceWorkspace(g Gateway, s appService) (Gateway, bool) {
	workspace := s.Workspace
	if workspace == "" {
		workspace = g.Workspace
	}
	return workspaceGateway(g, workspace)
}

// List by controller and gateway for restart safety. Never follow a forged
// owner label into a different gateway's namespace.
func (in *ingress) pruneWorkspaceObjects(ctx context.Context, g Gateway, gvr schema.GroupVersionResource, name string, want map[string]bool) error {
	items, err := in.listOwned(ctx, gvr, "", labelAppIngress+"=true,"+labelAppGateway+"="+g.GatewayNamespace)
	if err != nil {
		return err
	}
	var errs []error
	for _, item := range items {
		ns := item.GetNamespace()
		if item.GetName() != name || want[ns] || workspaceOwner(ns) != g.GatewayNamespace {
			continue
		}
		if gvr == gvrRoleBinding {
			in.recordGrant(ns+"/"+ProbeGrantRole, false, false)
		}
		if err := in.remove(ctx, gvr, ns, name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
