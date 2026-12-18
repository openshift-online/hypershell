package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cedar"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/policybundle"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watchframe"
)

// Rollout conditions written back into PlatformGatewayPolicy status
// (CTRL-CORE-22.03).
const (
	PolicyConditionApplied     = "Applied"
	PolicyConditionPending     = "Pending"
	PolicyConditionUnsupported = "Unsupported"

	// PolicyCanaryDisabledMessage marks the canary's status when the controller
	// setting disables it, so the short-mode e2e check reports skipped
	// (PLAT-PGP-20.02, E2E-CORE-49.03).
	PolicyCanaryDisabledMessage = "disabled: HYPERSHELL_POLICY_CANARY_ENABLED=false in this environment"

	sandboxPodLabel  = "agents.x-k8s.io/sandbox-name-hash"
	gatewayPageSize  = 500
	statusWriteLimit = 20 // non-compliant sandbox names sent per gateway, a sample; the count is not capped
	// statusBatchSize caps the rollout entries (written plus removed) in one
	// status write-back request (CTRL-CORE-22).
	statusBatchSize = 100
)

// AppliedRevisions records, per gateway, the bundle revision its interceptor
// sidecar last reported as applied (via ReportPolicyEvents). Safe for
// concurrent use.
type AppliedRevisions struct {
	mu   sync.RWMutex
	revs map[string]string
}

// NewAppliedRevisions returns an empty record.
func NewAppliedRevisions() *AppliedRevisions {
	return &AppliedRevisions{revs: map[string]string{}}
}

// Set records the applied revision and reports whether it changed.
func (a *AppliedRevisions) Set(gatewayID, revision string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.revs[gatewayID] == revision {
		return false
	}
	a.revs[gatewayID] = revision
	return true
}

// Get returns the last reported revision for the gateway.
func (a *AppliedRevisions) Get(gatewayID string) string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.revs[gatewayID]
}

// PolicyGateway is the subset of a gateway the bundle reconcile needs.
type PolicyGateway struct {
	ID        string
	Name      string
	Namespace string
	// Unsupported is true when the gateway's driver cannot honor sandbox
	// resource values (PLAT-PGP-18).
	Unsupported bool
}

// PolicyBundleReconciler distributes platform gateway policies to the
// interceptor sidecars of this cluster's gateways (CTRL-CORE-22): it builds a
// per-gateway bundle, writes it to the hypershell-policy-bundle ConfigMap in the
// gateway namespace with update-or-create (never through Helm, so a policy
// change never rolls the gateway), and writes each gateway's rollout entry
// (applied revision and condition) through the status-only write-back, sending
// only the entries that changed since it last wrote them.
type PolicyBundleReconciler struct {
	kube          kubernetes.Interface
	policies      pb.PlatformGatewayPolicyServiceClient
	settings      pb.PlatformPolicySettingsServiceClient
	gateways      pb.GatewayServiceClient
	clusterID     string
	defaults      *FleetDefaultsSource
	canaryEnabled bool
	resync        time.Duration
	applied       *AppliedRevisions
	written       *writtenStatuses
	nudge         chan struct{}
	now           func() time.Time
	// unsupported reports whether a gateway's driver cannot honor resource
	// values. Every gateway this control plane deploys runs the OpenShell
	// Kubernetes compute driver (the chart's server.drivers.kubernetes), which
	// honors spec.template.resources, so the default reports false.
	unsupported func(gw *pb.Gateway) bool
}

// NewPolicyBundleReconciler wires the reconciler to the api-server connection
// and the cluster's Kubernetes API.
func NewPolicyBundleReconciler(kube kubernetes.Interface, conn grpc.ClientConnInterface, clusterID string, defaults *FleetDefaultsSource, canaryEnabled bool, resync time.Duration, applied *AppliedRevisions) *PolicyBundleReconciler {
	if resync <= 0 {
		resync = 30 * time.Second
	}
	return &PolicyBundleReconciler{
		kube:          kube,
		policies:      pb.NewPlatformGatewayPolicyServiceClient(conn),
		settings:      pb.NewPlatformPolicySettingsServiceClient(conn),
		gateways:      pb.NewGatewayServiceClient(conn),
		clusterID:     clusterID,
		defaults:      defaults,
		canaryEnabled: canaryEnabled,
		resync:        resync,
		applied:       applied,
		written:       newWrittenStatuses(),
		nudge:         make(chan struct{}, 1),
		now:           time.Now,
		unsupported:   func(*pb.Gateway) bool { return false },
	}
}

// Nudge requests a reconcile soon. Non-blocking; coalesces bursts.
func (r *PolicyBundleReconciler) Nudge() {
	select {
	case r.nudge <- struct{}{}:
	default:
	}
}

// Run reconciles on every policy or settings watch event, every sidecar
// revision report (through Nudge), and on the periodic resync, until ctx ends.
func (r *PolicyBundleReconciler) Run(ctx context.Context) error {
	go r.watchPolicies(ctx)
	go r.watchSettings(ctx)
	ticker := time.NewTicker(r.resync)
	defer ticker.Stop()
	r.Nudge()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-r.nudge:
		}
		if err := r.ReconcileOnce(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "policy bundle reconcile failed; retrying on the next event or resync", "error", err)
		}
	}
}

func (r *PolicyBundleReconciler) watchPolicies(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		stream, err := r.policies.WatchPlatformGatewayPolicies(watchframe.OptIn(ctx), &pb.WatchPlatformGatewayPoliciesRequest{})
		if err == nil {
			backoff = time.Second
			for {
				var event *pb.WatchPlatformGatewayPoliciesResponse
				if event, err = stream.Recv(); err != nil {
					break
				}
				// A heartbeat or an unknown frame does not trigger a bundle
				// reconcile (CTRL-WHB-07, CTRL-WHB-08).
				if !watchframe.Admit(ctx, nil, "PlatformGatewayPolicy", event.GetType(), event.GetResourceId()) {
					continue
				}
				r.Nudge()
			}
		}
		if ctx.Err() != nil {
			return
		}
		slog.WarnContext(ctx, "PlatformGatewayPolicy watch ended; reconnecting", "error", err, "backoff", backoff)
		sleepCtx(ctx, backoff)
		backoff = min(backoff*2, time.Minute)
		r.Nudge()
	}
}

func (r *PolicyBundleReconciler) watchSettings(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		stream, err := r.settings.WatchPlatformPolicySettings(ctx, &pb.WatchPlatformPolicySettingsRequest{})
		if err == nil {
			backoff = time.Second
			for {
				if _, err = stream.Recv(); err != nil {
					break
				}
				r.Nudge()
			}
		}
		if ctx.Err() != nil {
			return
		}
		slog.WarnContext(ctx, "PlatformPolicySettings watch ended; reconnecting", "error", err, "backoff", backoff)
		sleepCtx(ctx, backoff)
		backoff = min(backoff*2, time.Minute)
		r.Nudge()
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// ListPolicyGateways lists this cluster's live gateways that have a namespace.
func (r *PolicyBundleReconciler) ListPolicyGateways(ctx context.Context) ([]PolicyGateway, error) {
	var out []PolicyGateway
	cluster := r.clusterID
	for page := int32(1); ; page++ {
		resp, err := r.gateways.ListGateways(ctx, &pb.ListGatewaysRequest{Page: page, Size: gatewayPageSize, ClusterId: &cluster})
		if err != nil {
			return nil, fmt.Errorf("list gateways: %w", err)
		}
		for _, gw := range resp.GetItems() {
			if gw.GetNamespace() == "" || strings.EqualFold(gw.GetPhase(), "Deleting") {
				continue
			}
			out = append(out, PolicyGateway{
				ID:          gw.GetMetadata().GetId(),
				Name:        gw.GetName(),
				Namespace:   gw.GetNamespace(),
				Unsupported: r.unsupported(gw),
			})
		}
		if len(resp.GetItems()) < gatewayPageSize {
			return out, nil
		}
	}
}

// bundleInputs are the fleet-wide inputs every gateway's bundle is built from.
type bundleInputs struct {
	policies   []*pb.PlatformGatewayPolicy
	globalMode string
	defaults   FleetDefaults
}

// loadBundleInputs reads the policies and the settings from the api-server.
// Bundles validate against the fleet defaults the api-server accepted and
// distributes through the settings (PLAT-PGP-08). Without them no bundle can be
// built, so sidecars without a bundle fail closed (PLAT-PGP-12).
func (r *PolicyBundleReconciler) loadBundleInputs(ctx context.Context) (bundleInputs, error) {
	list, err := r.policies.ListPlatformGatewayPolicies(ctx, &pb.ListPlatformGatewayPoliciesRequest{})
	if err != nil {
		return bundleInputs{}, fmt.Errorf("list platform gateway policies: %w", err)
	}
	settings, err := r.settings.GetPlatformPolicySettings(ctx, &pb.GetPlatformPolicySettingsRequest{})
	if err != nil {
		return bundleInputs{}, fmt.Errorf("get platform policy settings: %w", err)
	}
	accepted, err := r.defaults.Update(settings.GetSettings())
	if err != nil {
		return bundleInputs{}, fmt.Errorf("fleet defaults: %w", err)
	}
	if refusal := settings.GetSettings().GetDefaultsRefusal(); refusal != "" {
		slog.WarnContext(ctx, "the api-server refused a fleet defaults change; applying the accepted defaults", "reason", refusal)
	}
	return bundleInputs{policies: list.GetItems(), globalMode: settings.GetSettings().GetMode(), defaults: accepted}, nil
}

func (r *PolicyBundleReconciler) buildBundle(gw PolicyGateway, in bundleInputs) (policybundle.Bundle, []policybundle.Skipped, error) {
	return policybundle.Build(policybundle.Input{
		GatewayID:         gw.ID,
		GlobalMode:        in.globalMode,
		Policies:          in.policies,
		Defaults:          in.defaults.Normalized,
		DefaultQuantities: in.defaults.BundleDefaults(),
		Unsupported:       gw.Unsupported,
		CanaryEnabled:     r.canaryEnabled,
	})
}

// EnsureGatewayBundle builds and writes (update-or-create) the current bundle
// for one gateway, with the same code as the periodic reconcile. The gateway
// reconciler calls it before the Helm install or upgrade of a gateway with the
// interceptor, so a new or rolled sidecar finds its bundle at startup
// (PLAT-PGP-12.03, CTRL-CORE-22.06). Any failure, including settings without
// fleet defaults or a namespace that does not exist yet, is an error so the
// gateway reconcile retries instead of deploying a sidecar that fails closed.
func (r *PolicyBundleReconciler) EnsureGatewayBundle(ctx context.Context, gw *pb.Gateway, namespace string) error {
	in, err := r.loadBundleInputs(ctx)
	if err != nil {
		return err
	}
	pg := PolicyGateway{ID: gw.GetMetadata().GetId(), Name: gw.GetName(), Namespace: namespace, Unsupported: r.unsupported(gw)}
	bundle, _, err := r.buildBundle(pg, in)
	if err != nil {
		return fmt.Errorf("build bundle for gateway %s: %w", pg.ID, err)
	}
	written, err := r.writeBundle(ctx, pg, bundle)
	if err != nil {
		return err
	}
	if !written {
		return fmt.Errorf("write policy bundle for gateway %s: namespace %s does not exist yet", pg.ID, namespace)
	}
	r.Nudge()
	return nil
}

// ReconcileOnce performs one full, idempotent reconcile (STD-RCON-02): an
// unchanged policy set converges to the same ConfigMaps without a revision
// bump, and status is written only when it changed.
func (r *PolicyBundleReconciler) ReconcileOnce(ctx context.Context) error {
	in, err := r.loadBundleInputs(ctx)
	if err != nil {
		return err
	}
	gateways, err := r.ListPolicyGateways(ctx)
	if err != nil {
		return err
	}
	policies := in.policies
	globalMode := in.globalMode

	pods, podsErr := r.listSandboxPods(ctx)
	if podsErr != nil {
		slog.WarnContext(ctx, "listing sandbox pods for policy compliance failed; non-compliant sandboxes are not reported this pass", "error", podsErr)
	}

	desired := map[string]map[string]GatewayPolicyStatus{} // policy id -> gateway id -> status
	// evaluated holds the gateways whose desired entries this pass computed; a
	// gateway whose bundle failed to build keeps its last written entries.
	evaluated := map[string]bool{}
	var errs []error
	for _, gw := range gateways {
		bundle, skipped, err := r.buildBundle(gw, in)
		if err != nil {
			errs = append(errs, fmt.Errorf("build bundle for gateway %s: %w", gw.ID, err))
			continue
		}
		evaluated[gw.ID] = true
		written, err := r.writeBundle(ctx, gw, bundle)
		if err != nil {
			errs = append(errs, err)
		}
		nonCompliant := r.nonCompliant(bundle, gw, pods)
		applied := r.applied.Get(gw.ID)
		skippedByID := map[string]policybundle.Skipped{}
		for _, s := range skipped {
			skippedByID[s.PolicyID] = s
		}
		for _, p := range policies {
			if !policybundle.Targets(p, gw.ID) {
				continue
			}
			id := p.GetMetadata().GetId()
			st := GatewayPolicyStatus{
				GatewayID:     gw.ID,
				Revision:      bundle.Revision,
				Applied:       applied,
				EffectiveMode: policybundle.EffectiveMode(globalMode, p.GetEnforcementMode()),
				Condition:     PolicyConditionPending,
			}
			present, enforced := bundle.Contains(p.GetName())
			switch {
			case gw.Unsupported:
				st.Condition = PolicyConditionUnsupported
				st.EffectiveMode = policybundle.ModeAudit
				st.Message = "the gateway's compute driver cannot honor sandbox resource values"
			case !present:
				if s, ok := skippedByID[id]; ok {
					if strings.HasPrefix(s.Reason, "disabled") {
						st.Message = PolicyCanaryDisabledMessage
					} else {
						st.Message = "not published: " + s.Reason
					}
				}
			case written && applied == bundle.Revision:
				st.Condition = PolicyConditionApplied
			default:
				st.Message = "waiting for the gateway's policy interceptor to apply revision " + bundle.Revision
			}
			if enforced {
				nc := nonCompliant[p.GetName()]
				st.NonCompliantCount = nc.Count
				st.NonCompliant = nc.Names
			}
			if desired[id] == nil {
				desired[id] = map[string]GatewayPolicyStatus{}
			}
			desired[id][gw.ID] = st
		}
	}

	own := map[string]bool{}
	for _, gw := range gateways {
		own[gw.ID] = true
	}
	if err := r.writeStatuses(ctx, policies, desired, own, evaluated); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// writeBundle update-or-creates the gateway's bundle ConfigMap. It reports
// whether the ConfigMap now holds this revision. A missing gateway namespace
// (not yet provisioned) is not an error: the next pass retries.
func (r *PolicyBundleReconciler) writeBundle(ctx context.Context, gw PolicyGateway, bundle policybundle.Bundle) (bool, error) {
	raw, err := bundle.Encode()
	if err != nil {
		return false, fmt.Errorf("encode bundle for gateway %s: %w", gw.ID, err)
	}
	labels := map[string]string{
		policybundle.LabelGatewayID:     gw.ID,
		policybundle.LabelSchemaVersion: policybundle.SchemaVersion,
		policybundle.LabelManagedBy:     policybundle.ManagedByValue,
	}
	cms := r.kube.CoreV1().ConfigMaps(gw.Namespace)
	existing, err := cms.Get(ctx, policybundle.ConfigMapName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		cm := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: policybundle.ConfigMapName, Namespace: gw.Namespace, Labels: labels},
			Data:       map[string]string{policybundle.DataKey: string(raw)},
		}
		if _, err := cms.Create(ctx, cm, metav1.CreateOptions{}); err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, fmt.Errorf("create policy bundle for gateway %s: %w", gw.ID, err)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("get policy bundle for gateway %s: %w", gw.ID, err)
	}
	if existing.Data[policybundle.DataKey] == string(raw) && labelsMatch(existing.Labels, labels) {
		return true, nil
	}
	updated := existing.DeepCopy()
	if updated.Labels == nil {
		updated.Labels = map[string]string{}
	}
	for k, v := range labels {
		updated.Labels[k] = v
	}
	updated.Data = map[string]string{policybundle.DataKey: string(raw)}
	if _, err := cms.Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
		return false, fmt.Errorf("update policy bundle for gateway %s: %w", gw.ID, err)
	}
	slog.InfoContext(ctx, "policy bundle written", "gateway_id", gw.ID, "namespace", gw.Namespace, "revision", bundle.Revision,
		"enforced", len(bundle.Enforced), "audit_only", len(bundle.AuditOnly))
	return true, nil
}

func labelsMatch(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

func (r *PolicyBundleReconciler) listSandboxPods(ctx context.Context) ([]corev1.Pod, error) {
	list, err := r.kube.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: sandboxPodLabel})
	if err != nil {
		return nil, err
	}
	return list.Items, nil
}

// nonCompliantSandboxes is the non-compliant sandbox report of one enforced
// policy on one gateway (PLAT-PGP-16): the true total count and a sample of at
// most statusWriteLimit names, the first names in sorted order.
type nonCompliantSandboxes struct {
	Count int32
	Names []string
}

// nonCompliant evaluates the enforced set against this gateway's running
// sandbox pods and returns, per policy name, the sandboxes it would reject
// (PLAT-PGP-16). It never stops a sandbox.
func (r *PolicyBundleReconciler) nonCompliant(bundle policybundle.Bundle, gw PolicyGateway, pods []corev1.Pod) map[string]nonCompliantSandboxes {
	out := map[string]nonCompliantSandboxes{}
	if len(bundle.Enforced) == 0 || len(pods) == 0 {
		return out
	}
	enforced, _, err := bundle.Evaluators()
	if err != nil {
		return out
	}
	matched := map[string][]string{}
	for i := range pods {
		pod := &pods[i]
		if pod.Status.Phase != corev1.PodRunning || gateway.SandboxGatewayNamespace(pod.Namespace) != gw.Namespace {
			continue
		}
		ctx := podContext(pod)
		decision := enforced.Evaluate(cedar.Request{GatewayID: gw.ID, GatewayName: gw.Name, Context: ctx})
		for _, name := range decision.MatchedPolicies() {
			matched[name] = append(matched[name], pod.Name)
		}
	}
	for name, names := range matched {
		// Sort before sampling so the sample is stable across passes and an
		// unchanged set of sandboxes does not cause a status write.
		sort.Strings(names)
		out[name] = nonCompliantSandboxes{
			Count: int32(len(names)),
			Names: slices.Clone(names[:min(len(names), statusWriteLimit)]),
		}
	}
	return out
}

// podContext reads the agent container's resources from a running sandbox
// pod into the Cedar context. The first container is the sandbox workload.
func podContext(pod *corev1.Pod) cedar.Context {
	c := cedar.Context{SandboxName: pod.Name}
	if len(pod.Spec.Containers) == 0 {
		return c
	}
	ctr := pod.Spec.Containers[0]
	c.Image = ctr.Image
	if q, ok := ctr.Resources.Requests[corev1.ResourceCPU]; ok {
		c.CPURequestMillis = q.MilliValue()
	}
	if q, ok := ctr.Resources.Limits[corev1.ResourceCPU]; ok {
		c.CPULimitMillis = q.MilliValue()
	}
	if q, ok := ctr.Resources.Requests[corev1.ResourceMemory]; ok {
		c.MemoryRequestBytes = q.Value()
	}
	if q, ok := ctr.Resources.Limits[corev1.ResourceMemory]; ok {
		c.MemoryLimitBytes = q.Value()
	}
	if q, ok := ctr.Resources.Limits["nvidia.com/gpu"]; ok {
		c.GPUCount = q.Value()
	}
	return c
}

// GatewayPolicyStatus is the desired rollout entry for one policy on one
// gateway.
type GatewayPolicyStatus struct {
	GatewayID     string
	Condition     string
	Revision      string
	Applied       string
	EffectiveMode string
	Message       string
	// NonCompliantCount is the true number of non-compliant running sandboxes;
	// NonCompliant is a sample of at most statusWriteLimit of their names.
	NonCompliantCount int32
	NonCompliant      []string
}

func (s GatewayPolicyStatus) equal(o GatewayPolicyStatus) bool {
	return s.GatewayID == o.GatewayID && s.Condition == o.Condition && s.Revision == o.Revision &&
		s.Applied == o.Applied && s.EffectiveMode == o.EffectiveMode && s.Message == o.Message &&
		s.NonCompliantCount == o.NonCompliantCount && slices.Equal(s.NonCompliant, o.NonCompliant)
}

func (s GatewayPolicyStatus) clone() GatewayPolicyStatus {
	s.NonCompliant = slices.Clone(s.NonCompliant)
	return s
}

func (s GatewayPolicyStatus) proto(observedAt *timestamppb.Timestamp) *pb.PlatformGatewayPolicyGatewayStatus {
	return &pb.PlatformGatewayPolicyGatewayStatus{
		GatewayId:                s.GatewayID,
		Condition:                s.Condition,
		Revision:                 s.Revision,
		AppliedRevision:          s.Applied,
		EffectiveMode:            s.EffectiveMode,
		Message:                  s.Message,
		NonCompliantSandboxes:    slices.Clone(s.NonCompliant),
		NonCompliantSandboxCount: s.NonCompliantCount,
		ObservedAt:               observedAt,
	}
}

// writtenStatuses remembers, per policy and gateway, the rollout entry content
// this control plane last wrote successfully (CTRL-CORE-22). The watched policy
// carries no rollout entries (PLAT-PGP-22), so this record is the only way to
// skip an unchanged entry. It is in memory: after a restart every entry is sent
// once. The record of a policy is also forgotten whenever the policy record
// changes (its updated_at): a target change makes the api-server delete the
// entries of gateways it no longer selects (PLAT-PGP-22.04), so a gateway
// excluded and re-included between two passes would otherwise never be written
// again. Safe for concurrent use.
type writtenStatuses struct {
	mu       sync.Mutex
	entries  map[string]map[string]GatewayPolicyStatus // policy id -> gateway id -> entry
	versions map[string]string                         // policy id -> policy updated_at the record was planned against
}

func newWrittenStatuses() *writtenStatuses {
	return &writtenStatuses{
		entries:  map[string]map[string]GatewayPolicyStatus{},
		versions: map[string]string{},
	}
}

// policyVersion identifies one version of the policy record. The status
// write-back never changes it, so only a policy edit (for example a target
// change) does.
func policyVersion(p *pb.PlatformGatewayPolicy) string {
	ts := p.GetMetadata().GetUpdatedAt()
	if ts == nil {
		return ""
	}
	return ts.AsTime().UTC().Format(time.RFC3339Nano)
}

// policyStatusWrite is one planned write-back for one policy: the changed
// entries and the gateways (still managed here) whose entries the policy no
// longer needs.
type policyStatusWrite struct {
	policyID   string
	policyName string
	entries    []GatewayPolicyStatus
	removed    []string
}

// plan forgets the entries of deleted policies and of gateways this control
// plane no longer manages, and returns the writes needed to bring every policy's
// entries for the evaluated gateways to the desired content.
func (w *writtenStatuses) plan(policies []*pb.PlatformGatewayPolicy, desired map[string]map[string]GatewayPolicyStatus, own, evaluated map[string]bool) []policyStatusWrite {
	w.mu.Lock()
	defer w.mu.Unlock()
	live := map[string]bool{}
	var writes []policyStatusWrite
	for _, p := range policies {
		id := p.GetMetadata().GetId()
		live[id] = true
		if v := policyVersion(p); w.versions[id] != v {
			// The policy changed since the record was made: the api-server may
			// have pruned entries on a target change, so resend every entry.
			delete(w.entries, id)
			w.versions[id] = v
		}
		last := w.entries[id]
		for gwID := range last {
			if !own[gwID] {
				// Deleted or moved to another cluster: the api-server removes the
				// entries of a deleted gateway (GTW-DEL-11), and the managing
				// control plane writes a moved gateway's entries.
				delete(last, gwID)
			}
		}
		want := desired[id]
		sw := policyStatusWrite{policyID: id, policyName: p.GetName()}
		gwIDs := make([]string, 0, len(want))
		for gwID := range want {
			gwIDs = append(gwIDs, gwID)
		}
		sort.Strings(gwIDs)
		for _, gwID := range gwIDs {
			if prev, ok := last[gwID]; ok && prev.equal(want[gwID]) {
				continue
			}
			sw.entries = append(sw.entries, want[gwID])
		}
		for gwID := range last {
			if _, still := want[gwID]; !still && evaluated[gwID] {
				// Still managed here but no longer targeted. The api-server
				// already removes such entries on a target change (PLAT-PGP-22);
				// the removal is idempotent and keeps this record in step.
				sw.removed = append(sw.removed, gwID)
			}
		}
		sort.Strings(sw.removed)
		if len(last) == 0 {
			delete(w.entries, id)
		}
		if len(sw.entries) > 0 || len(sw.removed) > 0 {
			writes = append(writes, sw)
		}
	}
	for id := range w.entries {
		if !live[id] {
			delete(w.entries, id)
		}
	}
	for id := range w.versions {
		if !live[id] {
			delete(w.versions, id)
		}
	}
	return writes
}

// record stores the entries and removals of one successful request.
func (w *writtenStatuses) record(policyID string, entries []GatewayPolicyStatus, removed []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	last := w.entries[policyID]
	if last == nil {
		last = map[string]GatewayPolicyStatus{}
		w.entries[policyID] = last
	}
	for _, e := range entries {
		last[e.GatewayID] = e.clone()
	}
	for _, id := range removed {
		delete(last, id)
	}
	if len(last) == 0 {
		delete(w.entries, policyID)
	}
}

// writeStatuses sends, through the status-only write-back, only the rollout
// entries that differ from the entries this control plane last wrote, for the
// gateways it manages, in requests of at most statusBatchSize entries
// (CTRL-CORE-22, PLAT-PGP-22). Entries of other clusters' gateways are never
// touched. A failed request leaves its entries unrecorded, so the next pass
// sends them again; the other requests still go out.
func (r *PolicyBundleReconciler) writeStatuses(ctx context.Context, policies []*pb.PlatformGatewayPolicy, desired map[string]map[string]GatewayPolicyStatus, own, evaluated map[string]bool) error {
	var errs []error
	now := timestamppb.New(r.now())
	for _, sw := range r.written.plan(policies, desired, own, evaluated) {
		entries, removed := sw.entries, sw.removed
		for len(entries) > 0 || len(removed) > 0 {
			n := min(len(entries), statusBatchSize)
			batch := entries[:n]
			entries = entries[n:]
			m := min(len(removed), statusBatchSize-n)
			gone := removed[:m]
			removed = removed[m:]
			req := &pb.UpdatePlatformGatewayPolicyStatusRequest{Id: sw.policyID, RemovedGatewayIds: gone}
			for _, e := range batch {
				req.GatewayStatuses = append(req.GatewayStatuses, e.proto(now))
			}
			if _, err := r.policies.UpdatePlatformGatewayPolicyStatus(ctx, req); err != nil {
				errs = append(errs, fmt.Errorf("write status of policy %s: %w", sw.policyName, err))
				if ctx.Err() != nil {
					return errors.Join(errs...)
				}
				continue
			}
			r.written.record(sw.policyID, batch, gone)
		}
	}
	return errors.Join(errs...)
}
