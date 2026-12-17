package apps

import (
	"context"
	"errors"
	"io"
	"maps"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// Never extend this deadline on a partial observation. It covers the brief
// loss of pod streaming during a rolling API server replacement.
const inspectionLifetime = 150 * time.Second

type inspection struct {
	scope    [4]string
	through  uint64
	state    EnvoyState
	replicas map[string]bool
	until    time.Time
}

type activeConfirmer struct {
	kube   kubernetes.Interface
	config *rest.Config
	// Serialise inspections, including publication of a negative result. Readers
	// in the request path never wait on Kubernetes.
	mu        sync.Mutex
	latest    atomic.Pointer[inspection]
	requested atomic.Uint64
	read      func(context.Context, *core.Pod, Config) (EnvoyState, error)
}

func (i *activeConfirmer) inspectPod(ctx context.Context, p *core.Pod, cfg Config) (EnvoyState, error) {
	if i.read != nil {
		return i.read(ctx, p, cfg)
	}
	endpoint := i.kube.CoreV1().RESTClient().Post().Namespace(p.Namespace).Resource("pods").Name(p.Name).SubResource("portforward").URL()
	raw, err := activeEnvoyConfig(ctx, i.config, endpoint)
	if err != nil {
		return EnvoyState{}, err
	}
	return parseEnvoyDump(raw, cfg)
}

// Only a transport interruption qualifies. Rejected credentials, malformed
// data and a successful read showing absent controls always fail closed.
func inspectionInterrupted(err error) bool {
	var network net.Error
	return errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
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
		// A partial scale-up check may revoke existing controls but never
		// introduce a newly trusted backend.
		merged.Upstreams = intersectStates(merged, previous.state).Upstreams
		if err := i.verifyStarting(ctx, cfg, starting, ready); err != nil {
			return EnvoyState{}, err
		}
	}
	if !time.Now().Before(until) {
		return EnvoyState{}, errors.New("application ingress inspection expired")
	}
	merged.retained = retained
	result = &inspection{scope: scope, through: through, state: merged, replicas: replicas, until: until}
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
