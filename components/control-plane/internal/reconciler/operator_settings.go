package reconciler

import (
	"context"
	"fmt"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// operatorSettingsHash is the hash of the operator settings this controller
// would render an operator-mode gateway from. It reports false when the control
// plane has no operator workspace configuration at all, so nothing
// administrator-owned beyond the settings every gateway gets reaches the
// rendered configuration.
func (r *GatewayReconciler) operatorSettingsHash() (string, bool) {
	settings := helm.OperatorSettingsFor(r.operatorWorkspace, r.operatorNamespaceLabelKey, r.operatorSandboxRuntimeClass)
	if settings == nil {
		return "", false
	}
	return settings.Hash(), true
}

// operatorSettingsNeedUpdate reports whether a converged operator-mode gateway
// was rendered from operator settings other than this controller's current
// ones, so the generation gate lets it re-render (OSG-OPWS-03.02). Settings
// reach a gateway only through the values builder, so an unchanged gateway
// compares equal and is left alone.
func (r *GatewayReconciler) operatorSettingsNeedUpdate(ctx context.Context, gw *pb.Gateway) (bool, error) {
	if gw.GetWorkspaceMode() != "operator" {
		// Only operator-mode gateways render operator settings; a managed gateway
		// carries no hash and must never be rolled for them.
		return false, nil
	}
	want, ok := r.operatorSettingsHash()
	if !ok {
		// Operator mode with no configuration fails closed at render time, so
		// there is no settings change to converge here.
		return false, nil
	}
	if gw.GetNamespace() == "" {
		return false, fmt.Errorf("gateway namespace is required for the operator settings check")
	}
	drift, err := gateway.OperatorSettingsHashNeedsUpdate(ctx, r.driftKubeClient(), gw.GetNamespace(), want)
	if err != nil {
		return false, fmt.Errorf("read rendered operator settings: %w", err)
	}
	return drift, nil
}
