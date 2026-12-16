package apps

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Namespace-scoped controller permissions (OSG-SVCX-27). The controller has
// no cluster-wide grant to write EndpointSlices or to open pod streams. It
// binds two fixed ClusterRoles, which the platform deployment provides, in
// the one namespace of one gateway that needs them, and only while that
// gateway serves application routes. The deployment grants bind on these two
// role names only, and admission rejects any other binding of them.
const (
	// EndpointSlice writes, including endpointslices/restricted, in a
	// gateway namespace (OSG-SVCX-09).
	EndpointGrantRole = "hypershell-services-endpoints"
	// pods/portforward in a managed workspace namespace, for the served
	// listener certificate check (OSG-SVCX-26).
	ProbeGrantRole = "hypershell-services-supervisor-probe"

	defaultControllerServiceAccount = "hypershell-controller"
)

var (
	gvrRoleBinding = schema.GroupVersionResource{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "rolebindings"}

	workspaceNamespacePattern = regexp.MustCompile(`^openshell-[0-9a-f]{16}-default$`)
)

// grantName is the RoleBinding name of a role for this controller instance.
// Two controllers on one cluster use different system namespaces.
func grantName(role, systemNamespace string) string {
	return role + "-" + systemNamespace
}

// grantNamespace returns the namespace that holds role's binding for g, and
// whether g is eligible for it.
func grantNamespace(role string, g Gateway) (string, bool) {
	switch role {
	case EndpointGrantRole:
		return g.GatewayNamespace, gatewayNamespace.MatchString(g.GatewayNamespace)
	case ProbeGrantRole:
		return g.Namespace, g.Namespace == g.GatewayNamespace+"-default" && workspaceNamespacePattern.MatchString(g.Namespace)
	}
	return "", false
}

// buildGrant binds role to the controller's own ServiceAccount in the
// gateway's namespace for that role.
func buildGrant(cfg Config, g Gateway, role string) (*unstructured.Unstructured, error) {
	ns, ok := grantNamespace(role, g)
	if !ok {
		return nil, fmt.Errorf("no %s grant for gateway namespace %q", role, g.GatewayNamespace)
	}
	sa := cfg.ServiceAccountName
	if sa == "" {
		sa = defaultControllerServiceAccount
	}
	return newObject("rbac.authorization.k8s.io/v1", "RoleBinding", ns, grantName(role, cfg.SystemNamespace), appLabels(g.GatewayNamespace, ""), map[string]any{
		"roleRef":  map[string]any{"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": role},
		"subjects": []any{map[string]any{"kind": "ServiceAccount", "name": sa, "namespace": cfg.SystemNamespace}},
	}), nil
}

// ensureGrant creates or repairs role's binding for g before the first
// write or pod stream that needs it.
func (in *ingress) ensureGrant(ctx context.Context, g Gateway, role string) error {
	if in.d == nil {
		return errors.New("no Kubernetes client")
	}
	o, err := buildGrant(in.cfg, g, role)
	if err != nil {
		return err
	}
	if _, err := in.apply(ctx, gvrRoleBinding, o); err != nil {
		return fmt.Errorf("grant %s: %w", role, err)
	}
	return nil
}

// removeGrant deletes role's binding for g. It never deletes a binding that
// another controller instance owns.
func (in *ingress) removeGrant(ctx context.Context, g Gateway, role string) error {
	if in.d == nil {
		return nil
	}
	ns, ok := grantNamespace(role, g)
	if !ok {
		return nil
	}
	return in.remove(ctx, gvrRoleBinding, ns, grantName(role, in.cfg.SystemNamespace))
}

// releaseEndpointGrant removes the EndpointSlice grant once the gateway
// namespace holds no EndpointSlice that this controller owns. A failed list
// keeps the grant, so a later pass can still delete what remains.
func (in *ingress) releaseEndpointGrant(ctx context.Context, g Gateway) error {
	slices, err := in.listOwned(ctx, gvrEndpointSlice, g.GatewayNamespace, labelAppIngress+"=true,"+labelAppGateway+"="+g.GatewayNamespace)
	if err != nil {
		return err
	}
	if len(slices) > 0 {
		return fmt.Errorf("%d EndpointSlices remain in %s", len(slices), g.GatewayNamespace)
	}
	return in.removeGrant(ctx, g, EndpointGrantRole)
}
