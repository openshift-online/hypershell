package reconciler

import (
	"context"
	"fmt"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// renderedSettings is the deployment-owned configuration this controller would
// render this gateway from, for the gateway's workspace mode.
func (r *GatewayReconciler) renderedSettings(gw *pb.Gateway) *helm.RenderedSettings {
	return helm.RenderedSettingsFor(gw.GetWorkspaceMode(), r.allowedPodLabels, r.operatorWorkspace, r.operatorNamespaceLabelKey, r.operatorSandboxRuntimeClass)
}

// renderedSettingsNeedUpdate reports whether a converged gateway was rendered
// from deployment settings other than this controller's current ones, so the
// generation gate lets it re-render (OSG-OPWS-03.02, OSG-CORE-21). Deployment
// settings reach a gateway only through the values builder, so an unchanged
// gateway compares equal and is left alone.
func (r *GatewayReconciler) renderedSettingsNeedUpdate(ctx context.Context, gw *pb.Gateway) (bool, error) {
	settings := r.renderedSettings(gw)
	if gw.GetNamespace() == "" {
		return false, fmt.Errorf("gateway namespace is required for the rendered settings check")
	}
	recorded, found, err := gateway.RenderedSettingsHash(ctx, r.driftKubeClient(), gw.GetNamespace())
	if err != nil {
		return false, fmt.Errorf("read rendered deployment settings: %w", err)
	}
	if !found {
		// A gateway provisioned before the hash existed records nothing. That is
		// drift only when the deployment configures something for this gateway:
		// with nothing configured, its existing render is already consistent with
		// the settings, and re-rendering every gateway on a controller upgrade
		// would roll the whole fleet for no change.
		return !settings.IsZero(), nil
	}
	return recorded != settings.Hash(), nil
}
