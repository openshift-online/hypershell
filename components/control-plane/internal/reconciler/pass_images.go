package reconciler

import (
	"context"
	"fmt"
	"log/slog"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
)

// passImages are the container images one provisioning pass renders.
type passImages struct {
	Gateway        string
	Supervisor     string
	SandboxRuntime string
}

// settingsOnlyReRender reports whether changed administrator settings are the
// only reason a converged gateway reopens the generation gate, which is what
// makes a pass preserve the deployed images (OSG-CORE-21.05).
func settingsOnlyReRender(needsTrustUpdate, needsDefaultsUpdate, needsSettingsUpdate, lastPassFailed bool) bool {
	return needsSettingsUpdate && !needsTrustUpdate && !needsDefaultsUpdate && !lastPassFailed
}

// resolvePassImages selects the images a provisioning pass renders.
//
// A pass reopens the generation gate for four independent reasons: changed
// destination CA trust, changed fleet policy defaults, changed administrator
// settings, or a failed last pass. Only the last two are deployment
// configuration, and only the settings case must leave the images alone:
// settings and images are separate concerns, so editing GATEWAY_ALLOWED_POD_LABELS
// must not drag along a pending GATEWAY_IMAGE bump and roll the fleet onto an
// OpenShell release nobody chose to deploy (OSG-CORE-21.05). Every other reason
// resolves the images the normal way, so a Gateway change or a bundle rollout
// still upgrades them exactly as before.
//
// preserveDeployed keeps what the gateway already renders. A gateway with no
// rendered config, or a rendered config that does not pin one of the images,
// falls back to the deployment default for that image rather than dropping it.
func (r *GatewayReconciler) resolvePassImages(ctx context.Context, gw *pb.Gateway, namespace string, preserveDeployed bool) (passImages, error) {
	gatewayImage, err := r.selectGatewayImage(gw)
	if err != nil {
		return passImages{}, fmt.Errorf("select image for gateway %s: %w", gw.Name, err)
	}
	supervisorImage := selectSupervisorImage(gw)
	if supervisorImage == "" {
		return passImages{}, fmt.Errorf("supervisor image is not configured for gateway %s; set GATEWAY_SUPERVISOR_IMAGE or specify a supervisor_image", gw.Name)
	}
	images := passImages{
		Gateway:        gatewayImage,
		Supervisor:     supervisorImage,
		SandboxRuntime: (gateway.StaticImageDefaults{}).DefaultSandboxRuntimeImage(),
	}
	if !preserveDeployed {
		return images, nil
	}

	deployed, found, err := gateway.DeployedImagesFor(ctx, r.driftKubeClient(), namespace)
	if err != nil {
		return passImages{}, fmt.Errorf("read deployed images for gateway %s: %w", gw.Name, err)
	}
	if !found {
		// Nothing rendered yet, so there is no deployed image to preserve and the
		// pass installs with the deployment's current images.
		return images, nil
	}
	// The sandbox runtime keeps whatever the rendered config says, including
	// "unset" (the chart default applied then, and must keep applying): falling
	// back to the deployment default here would be the skew this guards against.
	images.SandboxRuntime = deployed.SandboxRuntime
	if deployed.Gateway != "" {
		images.Gateway = deployed.Gateway
	}
	if deployed.Supervisor != "" {
		images.Supervisor = deployed.Supervisor
	}
	slog.InfoContext(ctx, "Administrator settings changed; keeping the gateway's deployed images",
		"gateway_id", gw.GetMetadata().GetId(),
		"gateway_image", images.Gateway,
		"supervisor_image", images.Supervisor,
		"sandbox_runtime_image", images.SandboxRuntime)
	return images, nil
}
