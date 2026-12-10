package platformGatewayPolicies

import (
	"context"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// targetVisibility decides whether the caller may see policy targets and
// exclusions (SEC-RBAC-31): platform-policy:admin, fleet:reader, and
// platform:admin may; a gateway user may not, so the effective-policies read
// never discloses which other gateways a policy covers.
type targetVisibility struct {
	enforced bool
	bindings rbac.RoleBindingLookup
}

func (v targetVisibility) canSeeTargets(ctx context.Context) (bool, *errors.ServiceError) {
	if !v.enforced {
		return true, nil
	}
	userID := rbac.GetUserIDFromContext(ctx)
	if userID == "" {
		return false, nil
	}
	if v.bindings == nil {
		return false, errors.GeneralError("policy target authorization is unavailable")
	}
	bindings, err := v.bindings.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return false, errors.GeneralError("unable to resolve caller access: %s", err)
	}
	return rbac.CanSeePolicyTargets(bindings), nil
}

// gatewayNameScope returns the gateways whose names the caller may read under
// the gateway read rules (SEC-RBAC-30): every gateway for platform:admin and
// fleet:reader (and when RBAC is not enforced), otherwise the gateways the
// caller holds an owner, admin, or viewer binding on. It never widens gateway
// read authority.
func (v targetVisibility) gatewayNameScope(ctx context.Context) (GatewayNameScope, *errors.ServiceError) {
	if !v.enforced {
		return GatewayNameScope{All: true}, nil
	}
	userID := rbac.GetUserIDFromContext(ctx)
	if userID == "" {
		return GatewayNameScope{}, nil
	}
	if v.bindings == nil {
		return GatewayNameScope{}, errors.GeneralError("gateway read authorization is unavailable")
	}
	bindings, err := v.bindings.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return GatewayNameScope{}, errors.GeneralError("unable to resolve caller access: %s", err)
	}
	return nameScopeFromBindings(bindings), nil
}

func nameScopeFromBindings(bindings []rbac.BindingSummary) GatewayNameScope {
	if rbac.CanReadAllGateways(bindings) {
		return GatewayNameScope{All: true}
	}
	seen := map[string]bool{}
	scope := GatewayNameScope{IDs: []string{}}
	for _, b := range bindings {
		if b.GatewayID == nil || seen[*b.GatewayID] {
			continue
		}
		if rbac.CanReadGatewayResources(bindings, *b.GatewayID) {
			seen[*b.GatewayID] = true
			scope.IDs = append(scope.IDs, *b.GatewayID)
		}
	}
	return scope
}
