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
	state    EnvoyState
	replicas map[string]bool
	until    time.Time
}

type activeConfirmer struct {
	kube   kubernetes.Interface
	config *rest.Config
	// Serialise inspections, including publication of a negative result. Readers
	// in the request path never wait on Kubernetes.
	mu     sync.Mutex
	latest atomic.Pointer[inspection]
	read   func(context.Context, *core.Pod, Config) (EnvoyState, error)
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
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) ||
		strings.HasSuffix(err.Error(), "error dialing backend: EOF")
}

func replica(p *core.Pod) string {
	if p.DeletionTimestamp != nil || p.UID == "" {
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

func (i *activeConfirmer) Confirm(ctx context.Context, cfg Config) (EnvoyState, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return EnvoyState{}, err
	}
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
	for n := range pods.Items {
		id := replica(&pods.Items[n])
		if id == "" || replicas[id] {
			return EnvoyState{}, errors.New("cannot identify ready Envoy replicas")
		}
		replicas[id] = true
	}
	previous := i.latest.Load()
	var merged EnvoyState
	until := started.Add(inspectionLifetime)
	retained := false
	for n := range pods.Items {
		call, cancel := context.WithTimeout(ctx, 5*time.Second)
		state, err := i.inspectPod(call, &pods.Items[n], cfg)
		cancel()
		if err != nil {
			if ctx.Err() != nil || !inspectionInterrupted(err) || previous == nil || !previous.state.Client || !started.Before(previous.until) || !maps.Equal(replicas, previous.replicas) {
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
	if !time.Now().Before(until) {
		return EnvoyState{}, errors.New("application ingress inspection expired")
	}
	merged.retained = retained
	result = &inspection{state: merged, replicas: replicas, until: until}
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
