package reconciler

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"google.golang.org/grpc"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const (
	defaultSandboxAttentionInterval = 2 * time.Minute
	oidcHealthInterval              = 30 * time.Second
	oidcHealthTimeout               = 25 * time.Second
	sandboxAttentionListTimeout     = 30 * time.Second
	sandboxAttentionRPCTimeout      = 10 * time.Second
)

// SandboxAttentionReconciler periodically derives cluster-local attention counts
// (orphaned, expiring-soon, idle) by observing active sandbox pods in managed
// gateway namespaces and their workspace namespaces, plus orphaned workspace
// namespaces, together with Sandbox CR lifecycle fields, then exports those
// counts as OTLP gauges for the platform metrics pipeline. It also exports the
// provisioned, ready, and lifetime sandbox metrics. Every observation resolves
// sandbox ownership through gateway.SandboxOwnership (OSG-SBX-08).
//
// See gateway-sandbox-attention-status.spec.md and
// control-plane-observability.spec.md OBS-CPL-13.
type SandboxAttentionReconciler struct {
	client          kubernetes.Interface
	dynamicClient   dynamic.Interface
	grpcConn        *grpc.ClientConn
	interval        time.Duration
	clusterID       string
	instance        string
	now             func() time.Time
	oidcInspector   oidcClientInspector
	oidcLastSuccess time.Time

	publish                        func(ctx context.Context, counts gateway.AttentionCounts)
	liveNamespaces                 func(ctx context.Context) (map[string]struct{}, error)
	listPods                       func(ctx context.Context) ([]*corev1.Pod, error)
	listSandboxes                  func(ctx context.Context) ([]*unstructured.Unstructured, error)
	listNamespaces                 func(ctx context.Context) ([]*corev1.Namespace, error)
	activeSandboxes                map[string]gateway.SandboxObservation
	publishedUsageNamespaces       map[string]struct{}
	publishUsage                   func(ctx context.Context, counts map[string]int)
	recordLifetime                 func(ctx context.Context, gatewayNamespace string, lifetime time.Duration)
	publishReadiness               func(ctx context.Context, ready int)
	publishReadinessUnavailable    func(ctx context.Context)
	publishCertificates            func(ctx context.Context, health certificateHealth)
	publishCertificatesUnavailable func(ctx context.Context)
	publishOIDC                    func(ctx context.Context, synced, expected int, connected bool)
	listCertificates               func(ctx context.Context, eligible map[string]struct{}) ([][]byte, error)
	listGateways                   func(ctx context.Context) ([]*pb.Gateway, error)
}

// NewSandboxAttentionReconciler builds a SandboxAttentionReconciler.
func NewSandboxAttentionReconciler(
	client kubernetes.Interface,
	dynamicClient dynamic.Interface,
	grpcConn *grpc.ClientConn,
	interval time.Duration,
	clusterID, instance string,
	oidcInspector oidcClientInspector,
) *SandboxAttentionReconciler {
	if interval <= 0 {
		interval = defaultSandboxAttentionInterval
	}
	r := &SandboxAttentionReconciler{
		client:                   client,
		dynamicClient:            dynamicClient,
		grpcConn:                 grpcConn,
		interval:                 interval,
		clusterID:                clusterID,
		instance:                 instance,
		now:                      time.Now,
		oidcInspector:            oidcInspector,
		publishedUsageNamespaces: make(map[string]struct{}),
	}
	r.publish = r.exportCounts
	r.liveNamespaces = r.grpcLiveNamespaces
	r.listPods = r.listSandboxPods
	r.listSandboxes = r.listSandboxCRs
	r.listNamespaces = r.listClusterNamespaces
	r.publishUsage = r.exportUsage
	r.recordLifetime = r.exportLifetime
	r.publishReadiness = r.exportReadiness
	r.publishReadinessUnavailable = r.exportReadinessUnavailable
	r.publishCertificates = r.exportCertificates
	r.publishCertificatesUnavailable = r.exportCertificatesUnavailable
	r.publishOIDC = r.exportOIDC
	r.listCertificates = r.listCertificateMaterials
	r.listGateways = r.grpcGateways
	return r
}

// Run drives the attention reconciliation loop until the context is cancelled.
func (r *SandboxAttentionReconciler) Run(ctx context.Context) error {
	// OIDC health must advance independently of sandbox/certificate API failures.
	healthCtx, stopHealth := context.WithCancel(ctx)
	healthDone := make(chan struct{})
	go func() {
		defer close(healthDone)
		r.runOIDCHealth(healthCtx)
	}()
	defer func() { stopHealth(); <-healthDone }()

	slog.InfoContext(ctx, "Sandbox attention reconciler started",
		"interval", r.interval,
		"cluster", r.clusterID,
		"instance", r.instance)
	r.reconcileOnce(ctx)
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			r.reconcileOnce(ctx)
		}
	}
}

func (r *SandboxAttentionReconciler) reconcileOnce(ctx context.Context) {
	ctx, endSpan := cpotel.StartReconcileSpan(ctx, "Gateway", "reconcile", "")
	var tickErr error
	defer func() {
		outcome, reason := cpotel.ClassifyReconcileOutcome(tickErr)
		endSpan(outcome, reason, tickErr)
	}()

	listCtx, cancel := context.WithTimeout(ctx, sandboxAttentionListTimeout)
	defer cancel()

	namespaces, err := r.listNamespaces(listCtx)
	if err != nil {
		tickErr = err
		slog.WarnContext(ctx, "Sandbox attention: list namespaces failed", "error", err)
		r.publishDashboardHealthUnavailable(ctx)
		r.publishZero(ctx)
		return
	}
	// One ownership rule for every sandbox observation below (OSG-SBX-08):
	// the managed gateway namespaces are the eligible set, and their workspace
	// namespaces are keyed to them.
	ownership := gateway.NewSandboxOwnership(namespaces, r.instance)
	eligible := ownership.ManagedGatewayNamespaces()

	pods, err := r.listPods(listCtx)
	if err != nil {
		tickErr = err
		slog.WarnContext(ctx, "Sandbox attention: list sandbox pods failed", "error", err)
		r.publishDashboardHealthUnavailable(ctx)
		r.publishZero(ctx)
		return
	}

	// Sandbox CR list failure must not block orphaned publication (OBS-SBXA-01 /
	// SC-003): orphaned counts need only pods + live gateway namespaces.
	// OBS-SBXA-05: on CR failure, treat expiring-soon and idle as zero for that tick
	// (do not apply the never-used idle heuristic from pod CreationTime alone).
	sandboxes, err := r.listSandboxes(listCtx)
	crListFailed := err != nil
	if crListFailed {
		slog.WarnContext(ctx, "Sandbox attention: list sandbox CRs failed (degrading to pod-only orphaned counts)", "error", err)
		sandboxes = nil
	}

	observations := gateway.BuildAttentionObservations(pods, gateway.IndexSandboxes(sandboxes), ownership)
	r.recordUsage(ctx, ownership, sandboxes, observations, crListFailed)
	if !crListFailed && r.publishReadiness != nil {
		r.publishReadiness(ctx, readySandboxCount(sandboxes, ownership))
	} else if crListFailed && r.publishReadinessUnavailable != nil {
		r.publishReadinessUnavailable(ctx)
	}
	if r.listCertificates != nil && r.publishCertificates != nil {
		materials, certErr := r.listCertificates(listCtx, eligible)
		if certErr != nil {
			slog.WarnContext(ctx, "Dashboard health: evaluate certificates failed", "error", certErr)
			if r.publishCertificatesUnavailable != nil {
				r.publishCertificatesUnavailable(ctx)
			}
		} else {
			r.publishCertificates(ctx, evaluateCertificateHealth(materials, r.now().UTC()))
		}
	}

	live, err := r.liveNamespaces(listCtx)
	if err != nil {
		tickErr = err
		slog.WarnContext(ctx, "Sandbox attention: list live gateway namespaces failed", "error", err)
		r.publishZero(ctx)
		return
	}

	counts := gateway.ClassifyAttentionCounts(r.now().UTC(), live, observations)
	if crListFailed {
		counts.Expiring = 0
		counts.Idle = 0
	}

	r.publish(ctx, counts)
	slog.InfoContext(ctx, "Sandbox attention exported",
		"counts", gateway.FormatAttentionCounts(counts),
		"eligible_ns", len(eligible),
		"observations", len(observations))
}

// recordUsage exports gateway.sandbox.total with one series per managed gateway
// namespace (zero-count gateways included, never a workspace namespace) and
// records gateway.sandbox.lifetime for sandboxes of the population that left
// the active set, each attributed to its owning gateway namespace (OBS-CPL-13).
func (r *SandboxAttentionReconciler) recordUsage(
	ctx context.Context,
	ownership gateway.SandboxOwnership,
	sandboxes []*unstructured.Unstructured,
	observations []gateway.SandboxObservation,
	crListFailed bool,
) {
	eligible := ownership.ManagedGatewayNamespaces()
	if !crListFailed && r.publishUsage != nil {
		counts := gateway.ProvisionedSandboxCounts(sandboxes, ownership)
		for namespace := range r.publishedUsageNamespaces {
			if _, ok := eligible[namespace]; !ok {
				counts[namespace] = 0
			}
		}
		r.publishUsage(ctx, counts)
		r.publishedUsageNamespaces = make(map[string]struct{}, len(eligible))
		for namespace := range eligible {
			r.publishedUsageNamespaces[namespace] = struct{}{}
		}
	}

	// Sandboxes in an orphaned workspace namespace are outside the population,
	// so they never record a lifetime.
	current, departed := gateway.ReconcileActiveSandboxes(r.activeSandboxes, gateway.SandboxPopulation(observations))
	r.activeSandboxes = current
	if r.recordLifetime == nil {
		return
	}
	now := r.now().UTC()
	for _, obs := range departed {
		lifetime, ok := gateway.SandboxLifetime(obs, now)
		if !ok {
			continue
		}
		r.recordLifetime(ctx, obs.GatewayNamespace, lifetime)
	}
}

func (r *SandboxAttentionReconciler) exportUsage(ctx context.Context, counts map[string]int) {
	for gatewayNamespace, count := range counts {
		cpotel.RecordSandboxTotal(ctx, r.clusterID, gatewayNamespace, count)
	}
}

func (r *SandboxAttentionReconciler) exportLifetime(ctx context.Context, gatewayNamespace string, lifetime time.Duration) {
	cpotel.RecordSandboxLifetime(ctx, r.clusterID, gatewayNamespace, lifetime)
}

func (r *SandboxAttentionReconciler) exportReadiness(ctx context.Context, ready int) {
	cpotel.RecordSandboxReady(ctx, r.clusterID, ready)
}

func (r *SandboxAttentionReconciler) exportReadinessUnavailable(ctx context.Context) {
	cpotel.RecordSandboxReadyUnavailable(ctx, r.clusterID)
}

func (r *SandboxAttentionReconciler) publishDashboardHealthUnavailable(ctx context.Context) {
	if r.publishReadinessUnavailable != nil {
		r.publishReadinessUnavailable(ctx)
	}
	if r.publishCertificatesUnavailable != nil {
		r.publishCertificatesUnavailable(ctx)
	}
}

func (r *SandboxAttentionReconciler) exportCertificates(ctx context.Context, health certificateHealth) {
	cpotel.RecordCertificateHealth(ctx, r.clusterID, health.Valid, health.Expired, health.Unavailable, health.DaysToExpiryMin)
}

func (r *SandboxAttentionReconciler) exportCertificatesUnavailable(ctx context.Context) {
	cpotel.RecordCertificateHealthUnavailable(ctx, r.clusterID)
}

func (r *SandboxAttentionReconciler) exportOIDC(ctx context.Context, synced, expected int, connected bool) {
	cpotel.RecordOIDCClientHealth(ctx, r.clusterID, synced, expected, connected)
}

// runOIDCHealth bounds every comparison and exports its completion time. A
// timeout records failure; a stalled/missing producer is detected by freshness.
func (r *SandboxAttentionReconciler) runOIDCHealth(ctx context.Context) {
	ticker := time.NewTicker(oidcHealthInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		checkCtx, cancel := context.WithTimeout(ctx, oidcHealthTimeout)
		r.observeOIDCHealth(checkCtx)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *SandboxAttentionReconciler) publishOIDCObservation(ctx context.Context, synced, expected int, connected bool) {
	now := r.now().UTC()
	if connected && synced == expected && expected >= 0 {
		r.oidcLastSuccess = now
	}
	cpotel.RecordOIDCClientFreshness(ctx, r.clusterID, now, r.oidcLastSuccess)
	r.publishOIDC(ctx, synced, expected, connected)
}

func (r *SandboxAttentionReconciler) observeOIDCHealth(ctx context.Context) {
	if r.publishOIDC == nil || r.listGateways == nil {
		return
	}
	gateways, err := r.listGateways(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Dashboard health: list desired OIDC clients failed", "error", err)
		r.publishOIDCObservation(ctx, 0, 0, false)
		return
	}
	clientIDs := desiredOIDCClientIDs(gateways)
	if r.oidcInspector == nil {
		r.publishOIDCObservation(ctx, 0, len(clientIDs), false)
		return
	}
	synced := 0
	for _, clientID := range clientIDs {
		inSync, inspectErr := r.oidcInspector.GatewayClientSynced(ctx, clientID)
		if inspectErr != nil {
			slog.WarnContext(ctx, "Dashboard health: compare desired OIDC clients failed", "error", inspectErr)
			r.publishOIDCObservation(ctx, synced, len(clientIDs), false)
			return
		}
		if inSync {
			synced++
		}
	}
	r.publishOIDCObservation(ctx, synced, len(clientIDs), true)
}

func (r *SandboxAttentionReconciler) listSandboxPods(ctx context.Context) ([]*corev1.Pod, error) {
	list, err := r.client.CoreV1().Pods("").List(ctx, metav1.ListOptions{
		LabelSelector: gateway.SandboxPodSelector,
	})
	if err != nil {
		return nil, fmt.Errorf("list sandbox pods: %w", err)
	}
	out := make([]*corev1.Pod, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, &list.Items[i])
	}
	return out, nil
}

func (r *SandboxAttentionReconciler) listSandboxCRs(ctx context.Context) ([]*unstructured.Unstructured, error) {
	list, err := r.dynamicClient.Resource(gateway.SandboxGVR).Namespace("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list sandboxes: %w", err)
	}
	out := make([]*unstructured.Unstructured, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, &list.Items[i])
	}
	return out, nil
}

// listClusterNamespaces lists every namespace on the cluster. The sandbox
// ownership rule needs the namespaces this instance manages and also whether a
// workspace namespace's gateway namespace exists at all: a gateway namespace of
// another instance owns its workspace namespaces (OSG-SBX-08.04), while an
// absent one makes them orphaned workspace namespaces (OBS-SBXA-01.04).
func (r *SandboxAttentionReconciler) listClusterNamespaces(ctx context.Context) ([]*corev1.Namespace, error) {
	if r.instance == "" {
		return nil, fmt.Errorf("instance identity is empty; refusing to resolve sandbox ownership")
	}
	list, err := r.client.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list namespaces: %w", err)
	}
	out := make([]*corev1.Namespace, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, &list.Items[i])
	}
	return out, nil
}

func (r *SandboxAttentionReconciler) grpcLiveNamespaces(ctx context.Context) (map[string]struct{}, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, sandboxAttentionRPCTimeout)
	defer cancel()
	client := pb.NewGatewayServiceClient(r.grpcConn)
	gateways, err := listAllGateways(rpcCtx, client, r.clusterID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(gateways))
	for _, gw := range gateways {
		if ns := gw.GetNamespace(); ns != "" {
			out[ns] = struct{}{}
		}
	}
	return out, nil
}

func (r *SandboxAttentionReconciler) grpcGateways(ctx context.Context) ([]*pb.Gateway, error) {
	rpcCtx, cancel := context.WithTimeout(ctx, sandboxAttentionRPCTimeout)
	defer cancel()
	return listAllGateways(rpcCtx, pb.NewGatewayServiceClient(r.grpcConn), r.clusterID)
}

func (r *SandboxAttentionReconciler) exportCounts(ctx context.Context, counts gateway.AttentionCounts) {
	cpotel.RecordSandboxAttentionCounts(ctx, r.clusterID, counts.Orphaned, counts.Expiring, counts.Idle)
}

// publishZero clears attention gauges so a failed tick cannot leave stale
// non-zero values exporting until the process stops (OBS-SBXA-06 freshness).
func (r *SandboxAttentionReconciler) publishZero(ctx context.Context) {
	r.publish(ctx, gateway.AttentionCounts{})
}
