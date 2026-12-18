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

// A promoted controller may reach a cluster before its hub opts in.
func serviceExposureConfigured(gw *pb.Gateway) bool {
	return os.Getenv(appsConfigEnv) != "" && gw.GetServiceExposureReason() != "cluster_not_enabled"
}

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
	if !serviceExposureConfigured(gw) {
		// Service exposure is not deployed on this controller.
		return nil
	}
	record := gw.GatewayServiceRouting
	wanted := gw.ServiceDiscoveryEnabled == nil || gw.GetServiceDiscoveryEnabled()
	if record == nil || *record != servicerouting.RecordDisabled || servicerouting.Active(cutoverState(gw)) {
		// Legacy and unknown records keep their deployed configuration until
		// cutover (OSG-SVXT-01).
		apps.ClearActivation(namespace)
		r.exposureReported.Delete(namespace)
		return nil
	}
	if !wanted {
		// The application Gateway runtime withdraws routes and grants and
		// reports the state of an opted-out gateway (OSG-SVCX-05 steps 1-4);
		// here only the exposure keys are removed (step 5).
		apps.ClearActivation(namespace)
		r.exposureReported.Delete(namespace)
		return r.reconcileServiceExposureRemoval(ctx, namespace)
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

// reconcileServiceExposureRemoval removes the exposure-only keys from an
// opted-out gateway only through a proven configuration-only change
// (OSG-SVCX-03, OSG-SVCX-05 step 5). It needs no application ingress,
// compatibility or capability report. A failed proof leaves the listener
// configuration in place and unrouted and starts no Helm upgrade: a
// confirmed proof failure is logged and not retried, a failed read is
// retried with backoff. It reports nothing: the application Gateway runtime
// reports the disabled state independently of this removal (OSG-SVCX-05.01).
func (r *GatewayReconciler) reconcileServiceExposureRemoval(ctx context.Context, namespace string) error {
	deps := &exposureDeps{routingDeps: routingDeps{r: r, namespace: namespace}}
	out, err := servicerouting.DeactivateExposure(ctx, deps)
	if out.Applied {
		slog.InfoContext(ctx, "Service exposure configuration removed as a configuration-only change", "namespace", namespace, "state", out.State, "reason", out.Reason)
	}
	if out.Retry {
		return errors.Join(fmt.Errorf("service exposure configuration of %s not removed (%s %s)", namespace, out.State, out.Reason), err)
	}
	if out.State != servicerouting.ExposureDisabled {
		slog.WarnContext(ctx, "Service exposure configuration left in place, unrouted: removal is not provably configuration-only", "namespace", namespace, "state", out.State, "reason", out.Reason, "error", err)
		return nil
	}
	if err != nil {
		slog.WarnContext(ctx, "Service exposure removal", "namespace", namespace, "error", err)
	}
	return nil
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

// Compatibility probes the deployed gateway and checks the supervisor pinned
// in the same release used for the configuration-only proof.
func (d *exposureDeps) Compatibility(ctx context.Context, release *helm.DeployedRelease) (servicerouting.Compatibility, error) {
	if d.r.exposureCompatibilityOverride != nil {
		return d.r.exposureCompatibilityOverride(ctx, d.namespace)
	}
	if d.r.clientset == nil {
		return servicerouting.Compatibility{}, errors.New("gateway client unavailable")
	}
	watch, err := apps.AdvertisesDiscovery(ctx, d.r.clientset, d.namespace)
	if err != nil {
		return servicerouting.Compatibility{}, err
	}
	return servicerouting.Compatibility{Known: true, WatchServiceRoutes: watch, SupervisorAppListener: servicerouting.ListenerQualified(release)}, nil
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
	// The deployed values carry the reader form of the deployed chart
	// (OSG-SVXT-07); this pass renders the form of the controller's chart.
	// When the chart version cannot be read, either form counts, so a bad
	// version stamp never strips an activated exposure.
	forms := []helm.ServiceExposure{s}
	if d, err := servicerouting.DeployedExposure(rel, s); err == nil {
		forms[0] = d
	} else {
		legacy := s
		legacy.DiscoveryGrantFile = !s.DiscoveryGrantFile
		forms = append(forms, legacy)
		slog.WarnContext(ctx, "Deployed chart version is unreadable; matching either discovery reader form", "namespace", gw.GetNamespace(), "error", err)
	}
	for _, f := range forms {
		ok, err := servicerouting.ExposureConfigured(rel.Values, f)
		if err != nil {
			return false, fmt.Errorf("compare deployed exposure configuration in %s: %w", gw.GetNamespace(), err)
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// DeployedServiceExposureActivation derives from the deployed Helm release
// whether the configuration-only activation of the gateway in namespace was
// applied (OSG-SVCX-04): the exposure keys for the cluster's application
// ingress are deployed with gateway service routing effectively off. It is
// the apps.ActivationResolver a restarted controller uses before the gateway
// reconciler evaluates the gateway again, so the activation survives a
// restart without repeating the mutation. Missing application ingress means
// not activated; an unreadable release is an error.
func (r *GatewayReconciler) DeployedServiceExposureActivation(ctx context.Context, namespace string) (bool, error) {
	h := r.routingHelm()
	path := os.Getenv(appsConfigEnv)
	if h == nil || path == "" {
		return false, nil
	}
	domain, name, _, err := apps.IngressSettings(path, namespace)
	if err != nil {
		return false, nil
	}
	rel, err := h.GetDeployedRelease(ctx, namespace)
	if err != nil {
		return false, fmt.Errorf("read deployed release in %s: %w", namespace, err)
	}
	ok, err := servicerouting.ExposureActivated(rel, helm.ServiceExposure{AppDomain: domain, DiscoveryName: name})
	if err != nil {
		return false, fmt.Errorf("compare deployed exposure configuration in %s: %w", namespace, err)
	}
	return ok, nil
}

// forgetServiceExposure drops every per-namespace service exposure cache of
// a deleted gateway: the confirmed routing value, the last reported
// exposure outcome and the activation.
func (r *GatewayReconciler) forgetServiceExposure(namespace string) {
	r.routingConfirmedOff.Delete(namespace)
	r.exposureReported.Delete(namespace)
	apps.ForgetActivation(namespace)
}
