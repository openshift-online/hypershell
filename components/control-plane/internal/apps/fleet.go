package apps

import (
	"context"
	"log/slog"
	"maps"
	"regexp"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"google.golang.org/grpc"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
)

func (c *controller) isEnabled(name string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return !c.managed || c.enabled[name]
}

var gatewayNamespace = regexp.MustCompile("^openshell-[0-9a-f]{16}$")

// fleetResync is the interval between fleet lists. Tests shorten it.
var fleetResync = 8 * time.Second

const fleetPageSize = 100

// listFleet pages through the gateways of this cluster. It returns every
// gateway read and whether the list is complete: every page was read, the
// total stayed the same on each page, no gateway appeared twice and the
// number read equals the total. Offset paging skips or repeats a gateway
// when the set changes between page reads; a partial list never justifies a
// withdrawal or deletion (OSG-SVCX-18).
func listFleet(ctx context.Context, client pb.GatewayServiceClient, clusterID string) ([]*pb.Gateway, bool) {
	var items []*pb.Gateway
	seen := map[string]bool{}
	consistent := true
	total := int32(-1)
	for page := int32(1); ctx.Err() == nil; page++ {
		call, cancel := context.WithTimeout(ctx, 8*time.Second)
		list, err := client.ListGateways(call, &pb.ListGatewaysRequest{Page: page, Size: fleetPageSize, ClusterId: &clusterID})
		cancel()
		if err != nil {
			slog.WarnContext(ctx, "List gateways for service exposure failed", "page", page, "error", err)
			return items, false
		}
		switch md := list.GetMetadata(); {
		case md == nil:
			consistent = false
		case total >= 0 && md.GetTotal() != total:
			consistent = false
		default:
			total = md.GetTotal()
		}
		for _, gw := range list.Items {
			key := gw.GetMetadata().GetId()
			if key == "" {
				key = gw.GetNamespace()
			}
			if seen[key] {
				consistent = false
				continue
			}
			seen[key] = true
			items = append(items, gw)
		}
		if len(list.Items) < fleetPageSize {
			complete := consistent && total >= 0 && int32(len(items)) == total
			if !complete {
				slog.WarnContext(ctx, "Gateway list changed while paging; it is treated as partial", "read", len(items), "total", total)
			}
			return items, complete
		}
	}
	return items, false
}

func (c *controller) fleet(ctx context.Context, d dynamic.Interface, conn grpc.ClientConnInterface, clusterID string, admin *keycloak.Client, cfg Config, keys oidc.KeySet, in *ingress) {
	client := pb.NewGatewayServiceClient(conn)
	children := map[string]context.CancelFunc{}
	pinned := map[string]bool{}
	for _, g := range cfg.Gateways {
		pinned[g.GatewayNamespace] = true
	}
	tick := time.NewTicker(fleetResync)
	defer tick.Stop()
	// previous holds the gateways of the last complete list. A gateway is
	// treated as deleted only when two consecutive complete lists miss it:
	// offset paging skips an item when one is deleted from an earlier page
	// and another created between page reads, with an unchanged total.
	var previous map[string]bool
	for {
		live := map[string]bool{}
		gateways, complete := listFleet(ctx, client, clusterID)
		for _, gw := range gateways {
			ns := gw.GetNamespace()
			if gw.ClusterId != clusterID || pinned[ns] || gw.GetServiceExposureReason() == "cluster_not_enabled" {
				continue
			}
			g, ok := discoveryGateway(ns, gw.GetWorkspaceMode())
			if !ok {
				continue
			}
			live[ns] = true
			c.mu.Lock()
			if c.records != nil {
				c.records[g.Name] = recordOf(gw)
			}
			c.mu.Unlock()
			if children[ns] != nil {
				continue
			}
			child, stop := context.WithCancel(ctx)
			children[ns] = stop
			go c.sync(child, conn, g)
			go c.manage(child, d, admin, cfg, g, keys)
			if in != nil {
				go c.routes(child, in, g)
			}
		}
		if complete && previous != nil {
			keep := maps.Clone(live)
			maps.Copy(keep, previous)
			for ns, stop := range children {
				if !keep[ns] {
					stop()
					delete(children, ns)
				}
			}
			// Withdraw the application Gateway objects of deleted gateways,
			// routes first, only after complete lists (OSG-SVCX-18).
			if in != nil {
				if err := in.cleanup(ctx, keep); err != nil {
					slog.WarnContext(ctx, "Could not clean up application routes", "error", err)
				}
			}
			if err := cleanupClients(ctx, c.kube, admin, cfg.SystemNamespace, keep); err != nil {
				slog.WarnContext(ctx, "Application client cleanup will retry", "error", err)
			}
		}
		if complete {
			previous = live
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (c *controller) manage(ctx context.Context, d dynamic.Interface, admin *keycloak.Client, cfg Config, g Gateway, keys oidc.KeySet) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	var watchStop, proxyStop context.CancelFunc
	var refresh, prepareAt, revokeAt time.Time
	// Allow fresh snapshots to arrive after controller restarts.
	idleAt := time.Now().Add(30 * time.Second)
	var cleaned bool
	var prepareFailures int
	defer func() {
		if watchStop != nil {
			watchStop()
		}
		if proxyStop != nil {
			proxyStop()
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.health, g.Name)
		delete(c.views, g.Name)
		delete(c.verifiers, g.Name)
		delete(c.enabled, g.Name)
		delete(c.connected, g.Name)
		delete(c.disabled, g.Name)
		delete(c.syncExpiry, g.Name)
		delete(c.proxies, g.Name)
		delete(c.records, g.Name)
		c.dropListenerChecksLocked(g.Name)
		c.reindexLocked(time.Now())
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			c.mu.RLock()
			enabled, disabled := c.enabled[g.Name], c.disabled[g.Name]
			desired := c.records[g.Name].desired
			demand := false
			for _, r := range c.views[g.Name] {
				if now.Before(r.Until) {
					demand = true
					break
				}
			}
			c.mu.RUnlock()
			if !enabled && watchStop != nil {
				watchStop()
				watchStop = nil
				prepareAt = time.Time{}
			}
			if enabled {
				revokeAt = time.Time{}
			}
			if disabled && desired != nil && !*desired && !now.Before(revokeAt) {
				// Retry independently of proxy cleanup. An idle gateway may already
				// have no proxy when the user opts out.
				if err := revokeReader(ctx, c.kube, g.GatewayNamespace); err != nil {
					slog.WarnContext(ctx, "Could not revoke discovery reader", "gateway", g.Name, "error", err)
				} else {
					revokeAt = now.Add(30 * time.Second)
				}
			}
			if enabled && !now.Before(prepareAt) {
				if err := prepare(ctx, c.kube, d, g); err != nil {
					c.prepared(g.Name, "service_preparation_failed")
					prepareFailures++
					prepareAt = now.Add(retryDelay(prepareFailures))
					cpotel.ServiceEvent(ctx, "preparation_error", 1)
					slog.WarnContext(ctx, "Could not prepare service discovery", "gateway", g.Name, "error", redactError(err))
					continue
				}
				if err := c.workspace(ctx, d, g); err != nil {
					c.prepared(g.Name, "service_workspace_failed")
					prepareFailures++
					prepareAt = now.Add(retryDelay(prepareFailures))
					cpotel.ServiceEvent(ctx, "workspace_error", 1)
					slog.WarnContext(ctx, "Could not prepare the discovery workspace", "gateway", g.Name, "error", redactError(err))
					continue
				}
				c.prepared(g.Name, "")
				prepareFailures = 0
				prepareAt = now.Add(10 * time.Second)
				if watchStop == nil {
					watchStop = c.startDiscovery(ctx, g)
				}
			}
			if !enabled && !disabled {
				continue
			}
			if !demand || disabled {
				if cleaned || (!disabled && now.Before(idleAt)) {
					continue
				}
				if proxyStop != nil {
					proxyStop()
					proxyStop = nil
				}
				c.mu.Lock()
				delete(c.proxies, g.Name)
				delete(c.verifiers, g.Name)
				c.reindexLocked(now)
				c.mu.Unlock()
				if err := removeProxy(ctx, d, admin, g); err != nil {
					slog.WarnContext(ctx, "Could not remove service proxy", "gateway", g.Name, "error", redactError(err))
					continue
				}
				cleaned = true
				refresh = time.Time{}
				continue
			}
			cleaned = false
			idleAt = now.Add(20 * time.Second)
			if now.Before(refresh) {
				continue
			}
			ready := g
			if err := c.proxy(ctx, d, admin, cfg, &ready); err != nil {
				slog.WarnContext(ctx, "Could not reconcile service proxy", "gateway", g.Name, "error", err)
				continue
			}
			deploy, err := c.kube.AppsV1().Deployments(g.GatewayNamespace).Get(ctx, proxy, meta.GetOptions{})
			if err != nil {
				slog.WarnContext(ctx, "Could not read service proxy Deployment", "gateway", g.Name, "error", err)
				continue
			}
			if deploy.Status.AvailableReplicas < 1 {
				continue
			}
			c.mu.Lock()
			c.proxies[g.Name] = ready
			c.verifiers[g.Name] = oidc.NewVerifier(cfg.Issuer, keys, &oidc.Config{ClientID: g.ClientID})
			c.reindexLocked(time.Now())
			c.mu.Unlock()
			if proxyStop == nil {
				cb, stop := context.WithCancel(ctx)
				done := make(chan struct{})
				go func() { defer close(done); c.callbacks(cb, admin, []Gateway{g}) }()
				proxyStop = func() { stop(); <-done }
			}
			refresh = now.Add(10 * time.Second)
		}
	}
}

func (c *controller) discover(ctx context.Context, g Gateway) {
	failures := 0
	for ctx.Err() == nil {
		started := time.Now()
		if err := c.watch(ctx, g); err != nil && ctx.Err() == nil {
			c.mu.Lock()
			h := c.healthLocked(g.Name)
			h.disconnected = true
			if !h.last.Before(started) {
				failures = 0
			}
			c.mu.Unlock()
			cpotel.ServiceEvent(ctx, "discovery_error", 1)
			slog.WarnContext(ctx, "Service discovery disconnected", "gateway", g.Name, "error", redactError(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryDelay(failures + 1)):
			failures++
		}
	}
}

func discoveryGateway(ns, mode string) (Gateway, bool) {
	if mode != "managed" || !gatewayNamespace.MatchString(ns) {
		return Gateway{}, false
	}
	return Gateway{Name: ns, GatewayNamespace: ns, Workspace: "default", Namespace: ns + "-default", ClientID: "hypershell-services-" + ns, Endpoint: "openshell-gateway." + ns + ".svc:8080"}, true
}

// startDiscovery runs discovery until the returned function is called; the
// deferred cleanup in manage stops it on every exit path.
func (c *controller) startDiscovery(ctx context.Context, g Gateway) context.CancelFunc {
	watchCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); c.discover(watchCtx, g) }()
	return func() { stop(); <-done }
}
