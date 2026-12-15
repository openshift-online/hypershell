package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/apps"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/servicerouting"
)

// appsConfigEnv names the service-exposure configuration document
// (OSG-SVCX-21).
const appsConfigEnv = "HYPERSHELL_APPS_CONFIG"

// reconcileServiceExposureActivation activates or repairs the exposure
// configuration of a converged managed gateway only through a proven
// configuration-only change (OSG-SVCX-03, OSG-SVCX-04). It applies only to a
// gateway whose routing record is disabled with no cutover step in progress,
// and whose exposure is wanted: stored true, or absent (the OSG-SVCX-04
// evaluation). It never writes service_discovery_enabled, never starts a
// full provisioning pass, never touches observed_generation and never changes
// the effective routing value. A non-nil error asks for a retry with backoff.
func (r *GatewayReconciler) reconcileServiceExposureActivation(ctx context.Context, gw *pb.Gateway) error {
	namespace := gw.GetNamespace()
	if gw.GetWorkspaceMode() != managedWorkspaceMode || namespace == "" || r.routingHelm() == nil {
		return nil
	}
	path := os.Getenv(appsConfigEnv)
	if path == "" {
		// Service exposure is not deployed on this controller.
		return nil
	}
	record := gw.GatewayServiceRouting
	wanted := gw.ServiceDiscoveryEnabled == nil || gw.GetServiceDiscoveryEnabled()
	if record == nil || *record != servicerouting.RecordDisabled || servicerouting.Active(cutoverState(gw)) || !wanted {
		// Legacy and unknown records keep their deployed configuration until
		// cutover (OSG-SVXT-01); an opted-out gateway is withdrawn elsewhere.
		apps.ClearActivation(namespace)
		r.exposureReported.Delete(namespace)
		return nil
	}
	domain, name, gate, err := apps.IngressSettings(path, namespace)
	if err != nil {
		// Missing application ingress is not an incompatibility: apply
		// nothing, report the dependency and retry (OSG-SVCX-04.02).
		out := servicerouting.ExposureOutcome{State: servicerouting.ExposureUnavailable, Reason: gate, Retry: true}
		return r.finishExposure(ctx, namespace, out, fmt.Errorf("application ingress for %s: %w", namespace, err))
	}
	deps := &exposureDeps{routingDeps: routingDeps{r: r, namespace: namespace}}
	out, err := servicerouting.ActivateExposure(ctx, deps, helm.ServiceExposure{AppDomain: domain, DiscoveryName: name})
	if out.Applied {
		slog.InfoContext(ctx, "Service exposure configuration applied as a configuration-only change", "namespace", namespace, "state", out.State, "reason", out.Reason)
	}
	return r.finishExposure(ctx, namespace, out, err)
}

// finishExposure records the outcome for the application Gateway runtime,
// reports a changed outcome through the exposure reporting, and returns a
// retryable error when the evaluation must be retried.
func (r *GatewayReconciler) finishExposure(ctx context.Context, namespace string, out servicerouting.ExposureOutcome, cause error) error {
	apps.RecordActivation(namespace, apps.Activation{State: out.State, Reason: out.Reason})
	rep, report := exposureReport(out)
	if !report {
		// The application Gateway runtime reports the state from here on, so
		// a later outcome is compared with nothing stale.
		r.exposureReported.Delete(namespace)
	}
	if report {
		key := rep.ExposureState + "/" + rep.ExposureReason
		if last, ok := r.exposureReported.Load(namespace); !ok || last != key {
			if _, err := r.reportServiceRouting(ctx, namespace, rep); err != nil {
				cause = errors.Join(cause, err)
				out.Retry = true
			} else {
				r.exposureReported.Store(namespace, key)
			}
		}
	}
	if out.Retry {
		return errors.Join(fmt.Errorf("service exposure of %s not configured (%s %s)", namespace, out.State, out.Reason), cause)
	}
	if cause != nil {
		slog.WarnContext(ctx, "Service exposure evaluation", "namespace", namespace, "state", out.State, "reason", out.Reason, "error", cause)
	}
	return nil
}

// exposureReport is the report for an outcome. A deployed configuration is
// reported as enabling with routes pending only when this pass applied it:
// the application Gateway runtime reports enabled once the routes and their
// controls are confirmed (OSG-SVCX-25).
func exposureReport(out servicerouting.ExposureOutcome) (servicerouting.Report, bool) {
	switch {
	case out.State == servicerouting.ExposureEnabled && out.Applied:
		return servicerouting.Report{ExposureState: servicerouting.ExposureEnabling, ExposureReason: servicerouting.ReasonApplicationRoutesPending}, true
	case out.State == servicerouting.ExposureEnabled:
		return servicerouting.Report{}, false
	default:
		return servicerouting.Report{ExposureState: out.State, ExposureReason: out.Reason}, true
	}
}

// exposureDeps binds servicerouting.ExposureDeps to one gateway namespace.
type exposureDeps struct {
	routingDeps
}

// errCapabilitiesUnreported is the compatibility read result until the
// controller has a capability report it can read from a gateway before
// activation: discovery access is itself granted by the activation, and a
// version string is not proof (OSG-SVCX-01). Activation therefore fails
// closed and reports unavailable.
var errCapabilitiesUnreported = errors.New("the deployed gateway reports no capabilities the controller can read before activation")

// Compatibility reads the deployed gateway's capabilities and build identity
// (OSG-SVCX-01). The reconciler's compatibility override replaces it in
// tests and when a capability report is available.
func (d *exposureDeps) Compatibility(ctx context.Context) (servicerouting.Compatibility, error) {
	if d.r.exposureCompatibilityOverride != nil {
		return d.r.exposureCompatibilityOverride(ctx, d.namespace)
	}
	return servicerouting.Compatibility{}, errCapabilitiesUnreported
}

// ApplyExposure upgrades the release through the deployed chart with the
// deployed values plus only the approved exposure keys. The routing decision
// is false: the hook runs only for a disabled record (OSG-SVXT-01).
func (d *exposureDeps) ApplyExposure(ctx context.Context, values map[string]interface{}) error {
	h := d.r.routingHelm()
	if h == nil {
		return fmt.Errorf("helm client not configured")
	}
	h.SetServiceRoutingDecision(d.namespace, false)
	defer h.ClearServiceRoutingDecision(d.namespace)
	return h.Upgrade(ctx, d.namespace, values)
}

// keepsActivatedExposure reports whether a gateway without a recorded
// exposure choice already runs the exposure configuration for s that its
// configuration-only activation applied (OSG-SVCX-04), so a full
// provisioning pass renders it again instead of removing it. A release that
// cannot be read returns an error so the pass retries rather than strips the
// configuration.
func (r *GatewayReconciler) keepsActivatedExposure(ctx context.Context, gw *pb.Gateway, s helm.ServiceExposure) (bool, error) {
	h := r.routingHelm()
	if gw.ServiceDiscoveryEnabled != nil || h == nil {
		return false, nil
	}
	rel, err := h.GetDeployedRelease(ctx, gw.GetNamespace())
	if err != nil {
		return false, fmt.Errorf("read deployed release in %s: %w", gw.GetNamespace(), err)
	}
	if rel == nil {
		return false, nil
	}
	ok, err := servicerouting.ExposureConfigured(rel.Values, s)
	if err != nil {
		return false, fmt.Errorf("compare deployed exposure configuration in %s: %w", gw.GetNamespace(), err)
	}
	return ok, nil
}
