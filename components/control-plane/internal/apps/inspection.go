package apps

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// Never extend this deadline on a partial observation. It covers the brief
// loss of pod streaming during a rolling API server replacement.
const inspectionLifetime = 150 * time.Second

type inspection struct {
	ready    []*core.Pod
	scope    [4]string
	through  uint64
	state    EnvoyState
	replicas map[string]bool
	until    time.Time
}

type activeConfirmer struct {
	sidecar interface {
		Probe(context.Context, string, appsverifier.Workload, appsverifier.Target, string, *x509.CertPool) ([]*x509.Certificate, error)
	}
	cursor   atomic.Uint64
	kube     kubernetes.Interface
	config   *rest.Config
	verifier func(context.Context, *core.Pod, appsverifier.EnvoyScope) (appsverifier.EnvoyEvidence, error)
	mode     string
	shadowMu sync.Mutex
	reported map[string]shadowMatch
	// Serialise inspections, including publication of a negative result. Readers
	// in the request path never wait on Kubernetes.
	mu        sync.Mutex
	latest    atomic.Pointer[inspection]
	requested atomic.Uint64
	read      func(context.Context, *core.Pod, Config) (EnvoyState, error)
}

func envoyScope(cfg Config) appsverifier.EnvoyScope {
	return appsverifier.EnvoyScope{LocalAuthorization: cfg.LocalAuthorization, SystemNamespace: cfg.SystemNamespace, GatewayNamespace: cfg.GatewayNamespace, Domain: cfg.Domain}
}

func checkedEnvoy(scope appsverifier.EnvoyScope, e appsverifier.EnvoyEvidence) (EnvoyState, error) {
	if err := appsverifier.ValidateEnvoyEvidence(scope, e); err != nil {
		return EnvoyState{}, err
	}
	state := EnvoyState{Client: e.Client, Routes: map[string]bool{}, Upstreams: map[string]bool{}}
	for _, h := range e.Routes {
		state.Routes[h] = true
	}
	for _, name := range e.Upstreams {
		state.Upstreams[name] = true
	}
	return state, nil
}

func (i *activeConfirmer) legacyPod(ctx context.Context, p *core.Pod, cfg Config) (EnvoyState, error) {
	if i.read != nil {
		return i.read(ctx, p, cfg)
	}
	endpoint := i.kube.CoreV1().RESTClient().Post().Namespace(p.Namespace).Resource("pods").Name(p.Name).SubResource("portforward").URL()
	scope := envoyScope(cfg)
	e, err := legacyEnvoy(ctx, i.config, endpoint, scope)
	if err != nil {
		return EnvoyState{}, err
	}
	return checkedEnvoy(scope, e)
}

func (i *activeConfirmer) verifierPod(ctx context.Context, p *core.Pod, cfg Config) (EnvoyState, error) {
	if i.verifier == nil {
		return EnvoyState{}, errors.New("missing application verifier")
	}
	scope := envoyScope(cfg)
	e, err := i.verifier(ctx, p, scope)
	if err != nil {
		// Only the authenticated transport can classify an interruption.
		// A malformed, stale or rejected response must invalidate evidence.
		if errors.Is(err, appsverifier.ErrInterrupted) {
			return EnvoyState{}, appsverifier.ErrInterrupted
		}
		return EnvoyState{}, errors.New("application verifier rejected or unavailable")
	}
	return checkedEnvoy(scope, e)
}

func (i *activeConfirmer) inspectPod(ctx context.Context, p *core.Pod, cfg Config) (EnvoyState, error) {
	switch i.mode {
	case "":
		return i.legacyPod(ctx, p, cfg)
	case "enforce":
		return i.verifierPod(ctx, p, cfg)
	case "shadow":
		// Run in parallel within the existing per-replica deadline. Join
		// before advancing to the next replica to retain the stream budget.
		started := time.Now()
		var shadow replicaResult
		var shadowElapsed time.Duration
		var wg sync.WaitGroup
		wg.Go(func() {
			shadow.state, shadow.err = i.verifierPod(ctx, p, cfg)
			shadowElapsed = time.Since(started)
		})
		old, err := i.legacyPod(ctx, p, cfg)
		oldElapsed := time.Since(started)
		wg.Wait()
		i.reportComparison(ctx, p, replicaResult{state: old, err: err}, shadow, oldElapsed, shadowElapsed)
		return old, err
	default:
		return EnvoyState{}, errors.New("unknown application verifier mode")
	}
}

type shadowMatch struct {
	until             time.Time
	client            bool
	routes, upstreams int
}

// Count differences in both directions. Equal cardinality is not evidence
// that both observations contain the same routes or controls.
func differenceCount(a, b map[string]bool) int {
	n := 0
	for key, value := range a {
		if other, ok := b[key]; !ok || other != value {
			n++
		}
	}
	return n
}

// Compare each pair exactly once. Never retry away a disagreement. Timings
// measure both completions from the same start, including transport and
// inventory checks. They are not Envoy configuration versions.
func (i *activeConfirmer) reportComparison(ctx context.Context, p *core.Pod, legacy, verifier replicaResult, legacyElapsed, verifierElapsed time.Duration) {
	a, b := legacy.state, verifier.state
	event := "envoy_shadow_match"
	if legacy.err != nil || verifier.err != nil {
		event = "envoy_shadow_error"
	} else if a.Client != b.Client || !maps.Equal(a.Upstreams, b.Upstreams) || !maps.Equal(a.Routes, b.Routes) {
		event = "envoy_shadow_mismatch"
	}
	cpotel.ServiceEvent(ctx, event, 1)
	i.shadowMu.Lock()
	defer i.shadowMu.Unlock()
	key := replica(p)
	const message = "Application Gateway verifier comparison"
	if event != "envoy_shadow_match" {
		// Always report the first match after a mismatch or error. Recovery
		// cannot make the original observation pass qualification.
		delete(i.reported, key)
		if event == "envoy_shadow_error" {
			slog.WarnContext(ctx, message, "event", event, "replica", p.Name,
				"legacy_failed", legacy.err != nil, "verifier_failed", verifier.err != nil,
				"legacy_ms", legacyElapsed.Milliseconds(), "verifier_ms", verifierElapsed.Milliseconds())
			return
		}
		slog.WarnContext(ctx, message, "event", event, "replica", p.Name,
			"legacy_client", a.Client, "verifier_client", b.Client,
			"legacy_only_routes", differenceCount(a.Routes, b.Routes), "verifier_only_routes", differenceCount(b.Routes, a.Routes),
			"legacy_only_upstreams", differenceCount(a.Upstreams, b.Upstreams), "verifier_only_upstreams", differenceCount(b.Upstreams, a.Upstreams),
			"legacy_ms", legacyElapsed.Milliseconds(), "verifier_ms", verifierElapsed.Milliseconds())
		return
	}
	if i.reported == nil {
		i.reported = map[string]shadowMatch{}
	}
	now := time.Now()
	if prior := i.reported[key]; now.Before(prior.until) && a.Client == prior.client && len(a.Routes) == prior.routes && len(a.Upstreams) == prior.upstreams {
		return
	}
	maps.DeleteFunc(i.reported, func(_ string, state shadowMatch) bool { return !now.Before(state.until) })
	i.reported[key] = shadowMatch{now.Add(time.Minute), a.Client, len(a.Routes), len(a.Upstreams)}
	slog.InfoContext(ctx, message, "event", event, "replica", p.Name, "client", a.Client, "routes", len(a.Routes), "upstreams", len(a.Upstreams))
}

// Only a transport interruption qualifies. Rejected credentials, malformed
// data and a successful read showing absent controls always fail closed.
func inspectionInterrupted(err error) bool {
	var network net.Error
	return errors.Is(err, appsverifier.ErrInterrupted) || errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) ||
		strings.HasSuffix(err.Error(), "error dialing backend: EOF")
}

func replica(p *core.Pod) string {
	if p.DeletionTimestamp != nil || p.UID == "" {
		return ""
	}
	ready := false
	for _, condition := range p.Status.Conditions {
		if condition.Type == core.PodReady {
			ready = condition.Status == core.ConditionTrue
			break
		}
	}
	if !ready {
		return ""
	}
	for _, s := range p.Status.ContainerStatuses {
		if s.Name == "istio-proxy" && s.Ready && s.State.Running != nil && s.ContainerID != "" {
			return string(p.UID) + "/" + s.ContainerID
		}
	}
	return ""
}

// Route removal needs the union. Security checks require agreement from
// every replica, including reachable replicas during a partial outage.
func intersectStates(a, b EnvoyState) EnvoyState {
	out := EnvoyState{Client: a.Client && b.Client, Upstreams: map[string]bool{}, Routes: map[string]bool{}}
	for name, ok := range a.Upstreams {
		if ok && b.Upstreams[name] {
			out.Upstreams[name] = true
		}
	}
	maps.Copy(out.Routes, a.Routes)
	maps.Copy(out.Routes, b.Routes)
	return out
}

// Confirm serializes fleet snapshots. Bound the number of simultaneous
// pod streams within each snapshot, and merge in stable order only after
// all workers have stopped.
const replicaReaders = 3

func (i *activeConfirmer) inspectReady(ctx context.Context, ready []*core.Pod, cfg Config) []replicaResult {
	results := make([]replicaResult, len(ready))
	workers := min(replicaReaders, len(ready))
	var wg sync.WaitGroup
	for start := range workers {
		wg.Go(func() {
			for n := start; n < len(ready); n += workers {
				if ctx.Err() != nil {
					results[n].err = ctx.Err()
					continue
				}
				call, cancel := context.WithTimeout(ctx, 5*time.Second)
				results[n].state, results[n].err = i.inspectPod(call, ready[n], cfg)
				cancel()
			}
		})
	}
	wg.Wait()
	return results
}

type replicaResult struct {
	state EnvoyState
	err   error
}

func (i *activeConfirmer) Confirm(ctx context.Context, cfg Config) (EnvoyState, error) {
	// A caller can share a completed inspection only if it was queued
	// before the first live read. Never reuse an earlier observation for
	// later work such as verifying withdrawal after deleting an HTTPRoute.
	ticket := i.requested.Add(1)
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return EnvoyState{}, err
	}
	scope := [4]string{cfg.GatewayNamespace, cfg.GatewayName, cfg.Domain, cfg.SystemNamespace}
	previous := i.latest.Load()
	if previous != nil && previous.scope != scope {
		previous = nil
	}
	if previous != nil && previous.through >= ticket && time.Now().Before(previous.until) {
		return previous.state, nil
	}
	through := i.requested.Load()
	started := time.Now()
	var result *inspection
	defer func() {
		// A disappearing gateway cancels its own work. Cancellation is
		// not negative evidence about the other gateways.
		if result != nil || ctx.Err() == nil {
			i.latest.Store(result)
		}
	}()
	pods, err := i.kube.CoreV1().Pods(cfg.GatewayNamespace).List(ctx, meta.ListOptions{LabelSelector: labelGatewayName + "=" + cfg.GatewayName})
	if err != nil {
		return EnvoyState{}, err
	}
	if len(pods.Items) == 0 {
		return EnvoyState{}, errors.New("no Envoy pod for the application Gateway")
	}
	replicas := make(map[string]bool, len(pods.Items))
	var starting, ready []*core.Pod
	for n := range pods.Items {
		p := &pods.Items[n]
		id := replica(p)
		if id == "" && previous != nil && startingReplica(p, previous.until.Add(-inspectionLifetime)) {
			starting = append(starting, p)
			continue
		}
		if id == "" || replicas[id] {
			return EnvoyState{}, errors.New("cannot identify ready Envoy replicas")
		}
		replicas[id] = true
		ready = append(ready, p)
	}
	if len(ready) == 0 {
		return EnvoyState{}, errors.New("no ready Envoy replicas")
	}
	var merged EnvoyState
	until := started.Add(inspectionLifetime)
	retained := false
	canRetain := previous != nil && previous.state.Client && started.Before(previous.until) && maps.Equal(replicas, previous.replicas)
	if len(starting) > 0 {
		if !canRetain {
			return EnvoyState{}, errors.New("unverified change in serving application replicas")
		}
		retained = true
		until = previous.until
	}
	for n, read := range i.inspectReady(ctx, ready, cfg) {
		state, err := read.state, read.err
		if err != nil {
			if len(starting) > 0 || ctx.Err() != nil || !inspectionInterrupted(err) || !canRetain {
				return EnvoyState{}, err
			}
			until = previous.until
			state = previous.state
			retained = true
		}
		if n == 0 {
			merged = state
		} else {
			merged = intersectStates(merged, state)
		}
	}
	if len(starting) > 0 {
		err := i.verifyStarting(ctx, cfg, starting, ready)
		switch {
		case err == nil:
			// A partial scale-up check may revoke existing controls but never
			// introduce a newly trusted backend.
			merged.Upstreams = intersectStates(merged, previous.state).Upstreams
		case errors.Is(err, errStarterPublished):
			// Do not serve under a partial observation once the newcomer is
			// published. Only a complete successful inspection can restore it.
			i.latest.Store(nil)
			if !merged.Client || !time.Now().Before(until) {
				return EnvoyState{}, err
			}
			promoted, err := i.completeScaleUp(ctx, cfg, pods.Items)
			if err != nil {
				return EnvoyState{}, err
			}
			for n, read := range i.inspectReady(ctx, promoted, cfg) {
				if read.err != nil {
					return EnvoyState{}, read.err
				}
				id := replica(promoted[n])
				if replicas[id] {
					return EnvoyState{}, errors.New("duplicate serving application replica")
				}
				merged = intersectStates(merged, read.state)
				replicas[id] = true
			}
			ready = append(ready, promoted...)
			retained = false
			until = started.Add(inspectionLifetime)
		default:
			return EnvoyState{}, err
		}
	}
	if !time.Now().Before(until) {
		return EnvoyState{}, errors.New("application ingress inspection expired")
	}
	merged.retained = retained
	result = &inspection{ready: ready, scope: scope, through: through, state: merged, replicas: replicas, until: until}
	return merged, nil
}

func (i *activeConfirmer) permits(r route, now time.Time) bool {
	if i == nil {
		return true
	}
	s := i.latest.Load()
	ns := r.Gateway.GatewayNamespace
	return s != nil && now.Before(s.until) && s.state.Client && s.state.Upstreams[upstreamCluster(proxy, ns, 4443)] && s.state.Upstreams[upstreamCluster(serviceObjectName(r.Host), ns, supervisorPort)]
}

// Check the deadline at authorization time and on each heartbeat. Neither
// a stalled work queue nor a blocked API call can extend an existing stream.
func (c *controller) routeVerifiedLocked(host string, now time.Time) bool {
	if !c.served[host] {
		return false
	}
	if c.inspection == nil {
		return true
	}
	r, ok := c.index[host]
	if !ok || c.clusterReason != "" || !c.inspection.permits(r, now) {
		return false
	}
	if c.verificationMode() == "enforce" {
		proof := c.listenerChecks[c.listenerKey(r)]
		if proof == nil || proof.containerID == "" || !proof.state.serves() || !now.Before(proof.verifiedAt.Add(listenerCertificateOfflineMax)) {
			return false
		}
	}
	v, ok := c.ingress.proofs.Load(host)
	return ok && v.(routeProof).generation == r.Generation
}

// The shared cluster inspection replaces the former per-gateway poll.
// Recheck only served owners during an interruption. A confirmed upstream
// loss revokes access before any asynchronous repair.
func (c *controller) checkServed(now time.Time, audit bool) {
	if c.inspection == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for host, owner := range c.servedBy {
		r := c.index[host]
		allowed := c.inspection.permits(r, now)
		if !allowed {
			delete(c.served, host)
			delete(c.servedBy, host)
			c.ingress.proofs.Delete(host)
		}
		if !allowed || audit {
			if ev := c.pending[owner]; ev != nil {
				ev.owned.Store(true)
				notify(ev.routes)
			}
		}
	}
}
