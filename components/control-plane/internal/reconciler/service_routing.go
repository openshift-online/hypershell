package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"github.com/openshift-online/hypershell/components/control-plane/internal/servicerouting"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const managedWorkspaceMode = "managed"

// serviceRoutingHelm is the Helm surface the routing record and cutover use
// (OSG-SVXT-01, OSG-SVXT-02). *helm.ShellClient implements it.
type serviceRoutingHelm interface {
	GetDeployedRelease(ctx context.Context, namespace string) (*helm.DeployedRelease, error)
	ChartMetadata(ctx context.Context) (string, string, error)
	ReleaseBundle(ctx context.Context, namespace string, revision int) (*helm.ReleaseBundle, error)
	RenderUpgrade(ctx context.Context, namespace string, values map[string]interface{}) (*helm.ReleaseBundle, error)
	Upgrade(ctx context.Context, namespace string, values map[string]interface{}) error
	SetServiceRoutingDecision(namespace string, render bool)
	ClearServiceRoutingDecision(namespace string)
}

// errServiceRoutingUnknown marks a change deferred because the effective
// deployed routing value could not be established (OSG-SVXT-01.03).
var errServiceRoutingUnknown = errors.New("gateway service routing state unknown; change deferred")

// serviceRoutingUnknownMessage is the condition message of a deferred change.
const serviceRoutingUnknownMessage = "Gateway service routing state is unknown: the deployed Helm release could not be read. The change is deferred and retried."

func (r *GatewayReconciler) routingHelm() serviceRoutingHelm {
	if r.serviceRoutingHelmOverride != nil {
		return r.serviceRoutingHelmOverride
	}
	if r.helmClient == nil {
		return nil
	}
	return r.helmClient
}

func (r *GatewayReconciler) routingKube() kubernetes.Interface {
	if r.policyKubeOverride != nil {
		return r.policyKubeOverride
	}
	if r.clientset == nil {
		return nil
	}
	return r.clientset
}

// readDeployedRouting reads the deployed release and the routing value the
// OSG-SVXT-01 rendering table decides from: the value of the last deployed
// revision. A missing or unreadable release, and a pending revision, are
// unknown; err is non-nil only when the release could not be read, so a nil
// release with a nil error is a release that does not exist.
func (r *GatewayReconciler) readDeployedRouting(ctx context.Context, namespace string) (*helm.DeployedRelease, helm.RoutingSetting, error) {
	h := r.routingHelm()
	if h == nil {
		return nil, helm.RoutingUnknown, fmt.Errorf("helm client not configured")
	}
	rel, err := h.GetDeployedRelease(ctx, namespace)
	if err != nil {
		slog.WarnContext(ctx, "Gateway service routing: deployed release unreadable", "namespace", namespace, "error", err)
		return nil, helm.RoutingUnknown, fmt.Errorf("read deployed release of %s: %w", namespace, err)
	}
	return rel, helm.DecisionGatewayServiceRouting(rel), nil
}

func (r *GatewayReconciler) reportServiceRouting(ctx context.Context, namespace string, rep servicerouting.Report) (servicerouting.Stored, error) {
	resp, err := r.gatewayServiceClient().ReportServiceRouting(ctx, &pb.ReportServiceRoutingRequest{
		Namespace:             namespace,
		GatewayServiceRouting: rep.GatewayServiceRouting,
		CutoverPhase:          rep.CutoverPhase,
		CutoverReason:         rep.CutoverReason,
		ExposureState:         rep.ExposureState,
		ExposureReason:        rep.ExposureReason,
	})
	if err != nil {
		return servicerouting.Stored{}, fmt.Errorf("report service routing for %s: %w", namespace, err)
	}
	return servicerouting.Stored{
		GatewayServiceRouting: resp.GatewayServiceRouting,
		CutoverPhase:          resp.GetCutoverPhase(),
		CutoverReason:         resp.GetCutoverReason(),
	}, nil
}

// resolveServiceRouting applies the OSG-SVXT-01 rendering table to a managed
// gateway immediately before a pass that renders its values. It returns the
// value to render, or errServiceRoutingUnknown when the change must be
// deferred. It never substitutes a default for an unknown deployed value.
func (r *GatewayReconciler) resolveServiceRouting(ctx context.Context, gw *pb.Gateway, namespace string, provisioning bool) (bool, error) {
	record := gw.GatewayServiceRouting
	if !servicerouting.NeedsDeployedValue(record) {
		return false, nil
	}
	rel, deployed, readErr := r.readDeployedRouting(ctx, namespace)
	cutover := servicerouting.Active(cutoverState(gw))
	if !serviceExposureConfigured(gw) {
		// Do not depend on new RPCs during a routine rollout. Preserve the
		// deployed setting, but never restore legacy forwarding on a new install.
		// A recorded legacy decision cannot be rechecked here without the
		// new RPC, so only a gateway without a record installs fresh.
		if provisioning && readErr == nil && record == nil && rel == nil && r.installationAbsent(ctx, namespace) {
			return false, nil
		}
		// A failed or interrupted first install has no legacy routing to
		// keep. Render off so the install recovery runs (OSG-SVXT-01.08).
		if provisioning && readErr == nil && !cutover && r.neverDeployedOff(ctx, rel, record, namespace) {
			return false, nil
		}
		if deployed == helm.RoutingUnknown || cutover {
			return false, errors.Join(errServiceRoutingUnknown, readErr)
		}
		return deployed == helm.RoutingOn, nil
	}
	// A release whose every attempt rendered routing off runs no legacy
	// forwarding, whatever its workload state (OSG-SVXT-01.08).
	if provisioning && readErr == nil && !cutover && neverDeployedAttemptedOff(rel) {
		deployed = helm.RoutingOff
	}
	// An interrupted install can leave no release, or a release that never
	// reached deployed. Only a separately requested provisioning pass may
	// recover it. Exposure reconciliation alone must never install or
	// upgrade OpenShell.
	if provisioning && readErr == nil && (rel == nil || rel.NeverDeployed) && deployed == helm.RoutingUnknown && !cutover && r.installationAbsent(ctx, namespace) {
		if record == nil {
			deployed = helm.RoutingOff
		} else if *record == servicerouting.RecordLegacy {
			// Preserve the recorded decision only for an existing legacy gateway.
			// Recheck the API latch before restoring it.
			stored, err := r.reportServiceRouting(ctx, namespace, servicerouting.Report{GatewayServiceRouting: servicerouting.RecordLegacy})
			if err != nil || stored.GatewayServiceRouting == nil {
				return false, errors.Join(errServiceRoutingUnknown, err)
			}
			gw.GatewayServiceRouting = stored.GatewayServiceRouting
			return *stored.GatewayServiceRouting == servicerouting.RecordLegacy, nil
		}
	}
	d := servicerouting.Decide(record, deployed)
	switch d.Action {
	case servicerouting.ActionRender:
		if d.Report != "" {
			// A legacy record whose deployed value is off: never turn it on.
			if _, err := r.reportServiceRouting(ctx, namespace, servicerouting.Report{GatewayServiceRouting: d.Report}); err != nil {
				slog.WarnContext(ctx, "Gateway service routing: report disabled failed; rendering false", "namespace", namespace, "error", err)
			}
		}
		return d.Render, nil
	case servicerouting.ActionEstablish:
		stored, err := r.reportServiceRouting(ctx, namespace, servicerouting.Report{GatewayServiceRouting: d.Report})
		if err != nil {
			return false, errors.Join(errServiceRoutingUnknown, err)
		}
		gw.GatewayServiceRouting = stored.GatewayServiceRouting
		render, ok := servicerouting.RenderForRecord(stored.GatewayServiceRouting, deployed)
		if !ok {
			return false, errServiceRoutingUnknown
		}
		return render, nil
	default:
		return false, errServiceRoutingUnknown
	}
}

// refreshCutoverRecord re-reads the routing record and cutover phase from
// the API before a full provisioning pass renders values while a cutover is
// requested or switching and the record is not known to be disabled. A lost
// reply after the API committed disabled with switching leaves the event's
// record legacy; rendering from it would turn routing back on
// (OSG-SVXT-01.02, OSG-SVXT-02.04). cutoverErr is the error of this
// reconcile's cutover step: while it failed and the API still shows no
// disabled record, the switching report may yet commit, so the pass is
// deferred. A failed re-read defers the pass as well.
func (r *GatewayReconciler) refreshCutoverRecord(ctx context.Context, gatewayID string, gw *pb.Gateway, cutoverErr error) error {
	if !servicerouting.Active(cutoverState(gw)) || recordDisabled(gw.GatewayServiceRouting) {
		return nil
	}
	resp, err := r.gatewayServiceClient().GetGateway(ctx, &pb.GetGatewayRequest{Id: gatewayID})
	if err != nil {
		return errors.Join(errServiceRoutingUnknown, fmt.Errorf("re-read routing record of gateway %s: %w", gatewayID, err))
	}
	fresh := resp.GetGateway()
	if fresh == nil {
		return fmt.Errorf("re-read routing record of gateway %s: %w", gatewayID, errServiceRoutingUnknown)
	}
	gw.GatewayServiceRouting = fresh.GatewayServiceRouting
	gw.ServiceRoutingCutoverPhase = fresh.GetServiceRoutingCutoverPhase()
	if recordDisabled(gw.GatewayServiceRouting) {
		return nil
	}
	if cutoverErr != nil && servicerouting.Active(cutoverState(gw)) {
		return errors.Join(errServiceRoutingUnknown, fmt.Errorf("cutover step of gateway %s did not complete: %w", gatewayID, cutoverErr))
	}
	return nil
}

func recordDisabled(record *string) bool {
	return record != nil && *record == servicerouting.RecordDisabled
}

// neverDeployedAttemptedOff reports whether rel never reached deployed and
// every revision attempted routing off.
func neverDeployedAttemptedOff(rel *helm.DeployedRelease) bool {
	return rel != nil && rel.NeverDeployed && rel.AttemptedRouting == helm.RoutingOff
}

// neverDeployedOff reports whether the release in namespace never reached
// deployed and has no legacy routing to keep: every revision attempted
// routing off, or the gateway has no routing record and the cluster
// confirms that no gateway workload survives. A recorded legacy decision is
// kept: a failed reinstall of an existing gateway also looks never
// deployed. A pass may then render off and let the Helm install recovery
// run (OSG-SVXT-01.08).
func (r *GatewayReconciler) neverDeployedOff(ctx context.Context, rel *helm.DeployedRelease, record *string, namespace string) bool {
	if rel == nil || !rel.NeverDeployed {
		return false
	}
	return rel.AttemptedRouting == helm.RoutingOff || (record == nil && r.installationAbsent(ctx, namespace))
}

// deferServiceRouting reports a deferred change: exposure unavailable with
// service_routing_state_unknown and a gateway condition. The caller returns
// the retryable error so the queue retries with bounded, jittered backoff;
// nothing is applied and observed_generation is not advanced. A controller
// without service exposure, or a gateway on a cluster that is not enabled,
// sends no exposure report: the API refuses it, and a routine rollout must
// not depend on the new RPC. The condition is still reported.
func (r *GatewayReconciler) deferServiceRouting(ctx context.Context, gatewayID string, gw *pb.Gateway, namespace string, cause error) error {
	if serviceExposureConfigured(gw) {
		if _, err := r.reportServiceRouting(ctx, namespace, servicerouting.Report{
			ExposureState:  servicerouting.ExposureUnavailable,
			ExposureReason: servicerouting.ReasonStateUnknown,
		}); err != nil {
			cause = errors.Join(cause, err)
		}
	}
	if err := r.routingCondition(ctx, gatewayID, gw, false); err != nil {
		cause = errors.Join(cause, err)
	}
	slog.InfoContext(ctx, "Gateway service routing unknown; deferring the change", "gateway_id", gatewayID, "namespace", namespace)
	return watcher.WithRetryableReason(watcher.PreservePayloadForRetry(fmt.Errorf("gateway %s: %w", gatewayID, cause)), cpotel.ReasonDependencyNotReady)
}

// UpdateGateway replaces the entire condition list. A routing lookup is
// independent of workload health, so preserve every provisioning condition.
func (r *GatewayReconciler) routingCondition(ctx context.Context, id string, gw *pb.Gateway, known bool) error {
	const kind = "ServiceRoutingKnown"
	var conditions []*pb.ProvisioningCondition
	pending := false
	for _, condition := range gw.GetProvisioningConditions() {
		if condition.GetType() != kind {
			conditions = append(conditions, condition)
			continue
		}
		pending = condition.GetConditionStatus() == conditionStatusToProto(gateway.StatusPending)
	}
	if (known && !pending) || (!known && pending) {
		return nil
	}
	state, message := gateway.StatusPending, serviceRoutingUnknownMessage
	if known {
		state, message = gateway.StatusComplete, "The gateway service routing state is known."
	}
	conditions = append(conditions, &pb.ProvisioningCondition{Type: kind, ConditionStatus: conditionStatusToProto(state), Message: message})
	_, err := r.gatewayServiceClient().UpdateGateway(ctx, &pb.UpdateGatewayRequest{Id: id, ProvisioningConditions: conditions})
	if err != nil {
		return fmt.Errorf("report service routing condition: %w", err)
	}
	gw.ProvisioningConditions = conditions
	return nil
}

// establishServiceRouting reports the routing record of a converged managed
// gateway whose record is absent, or legacy with routing already off, without
// rendering anything (OSG-SVXT-01 "Establishing the record").
func (r *GatewayReconciler) establishServiceRouting(ctx context.Context, gatewayID string, gw *pb.Gateway, namespace string) error {
	if !serviceExposureConfigured(gw) {
		return nil
	}
	record := gw.GatewayServiceRouting
	if gw.GetWorkspaceMode() != managedWorkspaceMode || servicerouting.Active(cutoverState(gw)) {
		return nil
	}
	if servicerouting.NeedsDeployedValue(record) {
		if _, err := r.resolveServiceRouting(ctx, gw, namespace, false); err != nil {
			return r.deferServiceRouting(ctx, gatewayID, gw, namespace, err)
		}
	}
	return r.routingCondition(ctx, gatewayID, gw, true)
}

// servesApplicationRoutes reports whether a managed gateway serves its
// services through the application Gateway: its routing record is disabled
// and no cutover step is in progress (OSG-SVXT-01, OSG-SVXT-02).
func servesApplicationRoutes(gw *pb.Gateway) bool {
	record := gw.GatewayServiceRouting
	return record != nil && *record == servicerouting.RecordDisabled && !servicerouting.Active(cutoverState(gw))
}

func cutoverState(gw *pb.Gateway) servicerouting.Gateway {
	return servicerouting.Gateway{
		Record:         gw.GatewayServiceRouting,
		Phase:          gw.GetServiceRoutingCutoverPhase(),
		ExposureReason: gw.GetServiceExposureReason(),
	}
}

// reconcileServiceRoutingCutover runs the explicit cutover (OSG-SVXT-02) or
// the opt-out change (OSG-SVXT-04) of a managed gateway. It runs on every
// reconcile, also at an equal generation, and never touches
// observed_generation. A non-nil error asks for a retry with backoff.
func (r *GatewayReconciler) reconcileServiceRoutingCutover(ctx context.Context, gw *pb.Gateway) error {
	if !serviceExposureConfigured(gw) {
		return nil
	}
	if gw.GetWorkspaceMode() != managedWorkspaceMode || gw.GetNamespace() == "" || r.routingHelm() == nil {
		return nil
	}
	namespace := gw.GetNamespace()
	deps := &routingDeps{r: r, namespace: namespace}
	state := cutoverState(gw)
	if servicerouting.Active(state) {
		out, err := servicerouting.Step(ctx, state, deps)
		if deps.committedDisabled {
			disabled := servicerouting.RecordDisabled
			gw.GatewayServiceRouting = &disabled
		}
		if out.Done && out.Applied {
			r.routingConfirmedOff.Store(namespace, struct{}{})
		}
		if err != nil || out.Retry {
			return errors.Join(fmt.Errorf("gateway service routing cutover of %s not complete (%s)", namespace, out.Reason), err)
		}
		return nil
	}
	record := gw.GatewayServiceRouting
	if record == nil || *record != servicerouting.RecordDisabled {
		return nil
	}
	if _, ok := r.routingConfirmedOff.Load(namespace); ok {
		return nil
	}
	rel, _, err := r.readDeployedRouting(ctx, namespace)
	// Only a settled, deployed revision confirms the value: a failed or
	// pending revision whose values say off may not be what the gateway
	// runs, so it goes through OptOut, which reports and retries.
	deployed := helm.EffectiveGatewayServiceRouting(rel)
	switch {
	case err != nil:
		// Unreadable: an opt-out may still have legacy forwarding to turn
		// off, so retry with backoff until the value is known (OSG-SVXT-04).
		return fmt.Errorf("gateway service routing of %s not confirmed off: %w", namespace, err)
	case deployed == helm.RoutingOff:
		r.routingConfirmedOff.Store(namespace, struct{}{})
		return nil
	case rel == nil:
		// Not deployed yet: a new gateway's first install renders false.
		return nil
	case deployed == helm.RoutingUnknown && helm.ReleaseSettled(rel):
		return fmt.Errorf("gateway service routing of %s unknown after opt-out", namespace)
	}
	out, err := servicerouting.OptOut(ctx, deps)
	if out.Done {
		r.routingConfirmedOff.Store(namespace, struct{}{})
	}
	if err != nil || out.Retry {
		return errors.Join(fmt.Errorf("legacy forwarding of %s still active (%s)", namespace, out.Reason), err)
	}
	return nil
}

// routingDeps binds servicerouting.Deps to one gateway namespace.
type routingDeps struct {
	r                 *GatewayReconciler
	namespace         string
	committedDisabled bool
}

func (d *routingDeps) Report(ctx context.Context, rep servicerouting.Report) (servicerouting.Stored, error) {
	stored, err := d.r.reportServiceRouting(ctx, d.namespace, rep)
	if err == nil && stored.GatewayServiceRouting != nil && *stored.GatewayServiceRouting == servicerouting.RecordDisabled {
		d.committedDisabled = true
	}
	return stored, err
}

func (d *routingDeps) Release(ctx context.Context) (*helm.DeployedRelease, error) {
	h := d.r.routingHelm()
	if h == nil {
		return nil, fmt.Errorf("helm client not configured")
	}
	return h.GetDeployedRelease(ctx, d.namespace)
}

func (d *routingDeps) Chart(ctx context.Context) (string, string, error) {
	h := d.r.routingHelm()
	if h == nil {
		return "", "", fmt.Errorf("helm client not configured")
	}
	return h.ChartMetadata(ctx)
}

// DeployedBundle reads the chart and manifest recorded in exactly revision
// of the gateway release (OSG-SVCX-03).
func (d *routingDeps) DeployedBundle(ctx context.Context, revision int) (*helm.ReleaseBundle, error) {
	h := d.r.routingHelm()
	if h == nil {
		return nil, fmt.Errorf("helm client not configured")
	}
	return h.ReleaseBundle(ctx, d.namespace, revision)
}

// RenderedBundle renders, without applying it, an upgrade of the gateway
// release through the controller's chart with exactly values (OSG-SVCX-03).
func (d *routingDeps) RenderedBundle(ctx context.Context, values map[string]interface{}) (*helm.ReleaseBundle, error) {
	h := d.r.routingHelm()
	if h == nil {
		return nil, fmt.Errorf("helm client not configured")
	}
	return h.RenderUpgrade(ctx, d.namespace, values)
}

// IngressUnmet repeats the application ingress readiness check of the
// exposure controller (OSG-SVXT-02 precondition 3). Without a check the
// replacement path is not ready.
func (d *routingDeps) IngressUnmet(ctx context.Context) string {
	if d.r.cutoverReadiness == nil {
		return servicerouting.ReasonIngressNotReady
	}
	return d.r.cutoverReadiness(ctx, time.Now())
}

// GatewayPodImageIDs returns the container imageIDs of each running gateway
// pod.
func (d *routingDeps) GatewayPodImageIDs(ctx context.Context) ([][]string, error) {
	kube := d.r.routingKube()
	if kube == nil {
		return nil, fmt.Errorf("kubernetes client not configured")
	}
	dep, err := kube.AppsV1().Deployments(d.namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
	var labels *metav1.LabelSelector
	switch {
	case apierrors.IsNotFound(err):
		sts, getErr := kube.AppsV1().StatefulSets(d.namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
		if getErr != nil {
			return nil, fmt.Errorf("get gateway stateful set: %w", getErr)
		}
		labels = sts.Spec.Selector
	case err != nil:
		return nil, fmt.Errorf("get gateway deployment: %w", err)
	default:
		labels = dep.Spec.Selector
	}
	if labels == nil {
		return nil, errors.New("gateway workload selector missing")
	}
	selector, err := metav1.LabelSelectorAsSelector(labels)
	if err != nil || selector.Empty() {
		return nil, fmt.Errorf("gateway workload selector unusable: %v", err)
	}
	pods, err := kube.CoreV1().Pods(d.namespace).List(ctx, metav1.ListOptions{LabelSelector: selector.String()})
	if err != nil {
		return nil, fmt.Errorf("list gateway pods: %w", err)
	}
	var ids [][]string
	for _, pod := range pods.Items {
		if pod.DeletionTimestamp != nil {
			continue
		}
		var podIDs []string
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.Name == "openshell-gateway" && cs.ImageID != "" {
				podIDs = append(podIDs, cs.ImageID)
			}
		}
		ids = append(ids, podIDs)
	}
	return ids, nil
}

// ApplyRoutingOff applies the configuration-only change: the deployed values
// with only the routing value set to false, through the deployed chart.
func (d *routingDeps) ApplyRoutingOff(ctx context.Context, values map[string]interface{}) error {
	h := d.r.routingHelm()
	if h == nil {
		return fmt.Errorf("helm client not configured")
	}
	h.SetServiceRoutingDecision(d.namespace, false)
	defer h.ClearServiceRoutingDecision(d.namespace)
	return h.Upgrade(ctx, d.namespace, values)
}

// Require positive evidence of absence. An API outage or a workload whose
// Helm history disappeared must never be mistaken for an empty namespace.
func (r *GatewayReconciler) installationAbsent(ctx context.Context, namespace string) bool {
	k := r.routingKube()
	if k == nil {
		return false
	}
	if _, err := k.AppsV1().Deployments(namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		return false
	}
	if _, err := k.AppsV1().StatefulSets(namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		return false
	}
	pods, err := k.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return false
	}
	for _, p := range pods.Items {
		for _, container := range p.Spec.Containers {
			if container.Name == "openshell-gateway" {
				return false
			}
		}
	}
	return true
}
