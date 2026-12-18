package apps

import (
	"context"
	"log/slog"
	"maps"
	"reflect"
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
	var nextSweep time.Time
	go c.drift(ctx)
	go c.renewLeases(ctx, client, clusterID)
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
			ev := c.events(g.Name)
			c.mu.Lock()
			if c.records != nil {
				r := recordOf(gw)
				if !reflect.DeepEqual(c.records[g.Name], r) || ev.generation != gw.GetServiceExposureGeneration() {
					ev.generation = gw.GetServiceExposureGeneration()
					if children[ns] != nil {
						notify(ev.refresh)
					}
					c.records[g.Name] = r
					c.signalLocked(g.Name)
				}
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
					nextSweep = time.Time{}
					stop()
					delete(children, ns)
					c.mu.Lock()
					delete(c.pending, ns)
					c.mu.Unlock()
				}
			}
			if !time.Now().Before(nextSweep) {
				nextSweep = time.Now().Add(jitterDelay(driftInterval))
				// Withdraw the application Gateway objects of deleted gateways,
				// routes first, only after complete lists (OSG-SVCX-18).
				if in != nil {
					if err := in.cleanup(ctx, keep); err != nil {
						nextSweep = time.Time{}
						slog.WarnContext(ctx, "Could not clean up application routes", "error", err)
					}
				}
				if err := cleanupClients(ctx, c.kube, admin, cfg.SystemNamespace, keep); err != nil {
					nextSweep = time.Time{}
					slog.WarnContext(ctx, "Application client cleanup will retry", "error", err)
				}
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
	events := c.events(g.Name)
	resources := &provisioner{Interface: d}
	var watchStop context.CancelFunc
	var retryAt, expiry, idleAt, idleSince time.Time
	var failed int
	var held bool
	release := func() {
		if held {
			<-c.manageSlots
			held = false
		}
	}
	defer func() {
		release()
		if watchStop != nil {
			watchStop()
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.health, g.Name)
		delete(c.views, g.Name)
		delete(c.readyWorkspaces, g.Name)
		delete(c.verifiers, g.Name)
		delete(c.enabled, g.Name)
		delete(c.connected, g.Name)
		delete(c.disabled, g.Name)
		delete(c.syncExpiry, g.Name)
		delete(c.proxies, g.Name)
		delete(c.records, g.Name)
		c.readers.forget(g.Name)
		c.dropListenerChecksLocked(g.Name)
		c.reindexLocked(time.Now())
	}()
	// A timer is armed only for a specific outstanding deadline. A lease
	// renewal can extend expiry without re-running provisioning.
	initial := true
	for ctx.Err() == nil {
		release()
		if !initial {
			var wake <-chan time.Time
			var deadline time.Time
			for _, at := range []time.Time{retryAt, idleAt, expiry} {
				if !at.IsZero() && (deadline.IsZero() || at.Before(deadline)) {
					deadline = at
				}
			}
			if !deadline.IsZero() {
				wake = time.After(time.Until(deadline))
			}
			select {
			case <-ctx.Done():
				return
			case <-events.manage:
			case <-events.drift:
			case now := <-wake:
				if !expiry.IsZero() && !now.Before(expiry) && (retryAt.IsZero() || now.Before(retryAt)) && (idleAt.IsZero() || now.Before(idleAt)) {
					// Heartbeats refresh the in-memory lease only.
					next := c.demandExpiry(g.Name, now)
					if !next.IsZero() && c.allLeasesCurrent(g.Name, now) {
						expiry = next
						continue
					}
				}
			}
		}
		initial = false
		if c.manageSlots != nil {
			select {
			case <-ctx.Done():
				return
			case c.manageSlots <- struct{}{}:
				held = true
			}
		}
		now := time.Now()
		retryAt = time.Time{}
		retry := func() {
			if retryAt.IsZero() {
				failed++
				retryAt = time.Now().Add(retryDelay(failed))
			}
		}
		c.mu.Lock()
		enabled, disabled := c.enabled[g.Name], c.disabled[g.Name]
		desired := c.records[g.Name].desired
		_, ready := c.proxies[g.Name]
		expiry = c.demandExpiryLocked(g.Name, now)
		demand := enabled && !expiry.IsZero()
		idleAt = time.Time{}
		if demand || disabled {
			idleSince = time.Time{}
		} else if enabled {
			if idleSince.IsZero() {
				idleSince = now
			}
			idleAt = c.proxyCleanupDeadlineLocked(g.Name, idleSince)
		}
		cleanup := disabled || !idleAt.IsZero() && !now.Before(idleAt)
		if cleanup && ready {
			delete(c.proxies, g.Name)
			delete(c.verifiers, g.Name)
			c.reindexLocked(now)
			notify(events.routes)
		}
		c.mu.Unlock()
		if !enabled && watchStop != nil {
			watchStop()
			watchStop = nil
		}
		if disabled && desired != nil && !*desired {
			if err := revokeReader(ctx, c.kube, d, g.GatewayNamespace); err != nil {
				slog.WarnContext(ctx, "Could not revoke discovery reader", "gateway", g.Name, "error", redactError(err))
				retry()
			}
			c.readers.forget(g.Name)
		}
		if !enabled && !disabled {
			continue
		}
		if cleanup {
			idleAt = time.Time{}
			stillIdle := func() bool {
				c.mu.RLock()
				defer c.mu.RUnlock()
				if ctx.Err() != nil || c.pending[g.Name] != events {
					return false
				}
				now := time.Now()
				if c.disabled[g.Name] {
					return true
				}
				if c.enabled[g.Name] && !idleSince.IsZero() && c.demandExpiryLocked(g.Name, now).IsZero() &&
					!now.Before(c.proxyCleanupDeadlineLocked(g.Name, idleSince)) {
					return true
				}
				notify(events.manage)
				return false
			}
			if err := removeProxy(ctx, d, admin, g, stillIdle); err != nil {
				slog.WarnContext(ctx, "Could not remove service proxy", "gateway", g.Name, "error", redactError(err))
				retry()
			}
		}
		if enabled {
			if err := prepare(ctx, c.kube, resources, g); err != nil {
				c.prepared(g.Name, "service_preparation_failed")
				retry()
				cpotel.ServiceEvent(ctx, "preparation_error", 1)
				slog.WarnContext(ctx, "Could not prepare service discovery", "gateway", g.Name, "error", redactError(err))
				continue
			}
			if err := c.workspace(ctx, resources, g); err != nil {
				retry()
				cpotel.ServiceEvent(ctx, "workspace_error", 1)
				slog.WarnContext(ctx, "Could not prepare the discovery workspace", "gateway", g.Name, "error", redactError(err))
				if _, partial := err.(workspaceFailures); !partial {
					c.prepared(g.Name, "service_workspace_failed")
					continue
				}
			}
			c.prepared(g.Name, "")
			if watchStop == nil {
				watchStop = c.startDiscovery(ctx, g)
			}
		}
		if demand {
			prepared := g
			if err := c.proxy(ctx, resources, admin, cfg, &prepared); err != nil {
				slog.WarnContext(ctx, "Could not reconcile service proxy", "gateway", g.Name, "error", redactError(err))
				retry()
				continue
			}
			deploy, err := c.kube.AppsV1().Deployments(g.GatewayNamespace).Get(ctx, proxy, meta.GetOptions{})
			if err != nil {
				slog.WarnContext(ctx, "Could not read service proxy Deployment", "gateway", g.Name, "error", redactError(err))
				retry()
				continue
			}
			if deploy.Status.AvailableReplicas < 1 {
				retry()
				continue
			}
			c.mu.Lock()
			if !c.enabled[g.Name] {
				c.mu.Unlock()
				continue
			}
			prev, exists := c.proxies[g.Name]
			changed := !exists || prev.AuthIP != prepared.AuthIP || prev.InlineCA != prepared.InlineCA
			if changed {
				c.proxies[g.Name] = prepared
				c.verifiers[g.Name] = oidc.NewVerifier(cfg.Issuer, keys, &oidc.Config{ClientID: g.ClientID})
				c.reindexLocked(time.Now())
			}
			c.mu.Unlock()
			if changed {
				c.signalRoutes(g.Name)
			}
			ready = true
		}
		if ready && (demand || !idleAt.IsZero()) {
			if err := admin.ReconcileAppRedirects(ctx, g.ClientID, g.Name, callbackURLs(c.active(time.Now()), g.Name)); err != nil {
				cpotel.ServiceEvent(ctx, "callback_error", 1)
				slog.WarnContext(ctx, "Could not reconcile application redirects", "gateway", g.Name, "error", redactError(err))
				retry()
			}
		}
		if retryAt.IsZero() {
			failed = 0
		}
	}
}

// Keep existing credentials during discovery recovery, never permission to
// serve. Bound the grace independently of retries and reconnects (OSG-SVCX-11).
func (c *controller) proxyCleanupDeadlineLocked(name string, idleSince time.Time) time.Time {
	deadline := idleSince.Add(4 * time.Minute)
	if ev := c.pending[name]; c.connected[name] && ev != nil && !ev.emptySince.IsZero() {
		if confirmed := ev.emptySince.Add(20 * time.Second); confirmed.Before(deadline) {
			return confirmed
		}
	}
	return deadline
}

func (c *controller) demandExpiry(name string, now time.Time) time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.demandExpiryLocked(name, now)
}

func (c *controller) demandExpiryLocked(name string, now time.Time) time.Time {
	var expiry time.Time
	for _, r := range c.views[name] {
		if now.Before(r.Until) && (expiry.IsZero() || r.Until.Before(expiry)) {
			expiry = r.Until
		}
	}
	return expiry
}

func (c *controller) allLeasesCurrent(name string, now time.Time) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, r := range c.views[name] {
		if !now.Before(r.Until) {
			return false
		}
	}
	return true
}

func (c *controller) discover(ctx context.Context, g Gateway) {
	failures := 0
	for ctx.Err() == nil {
		started := time.Now()
		if err := c.watch(ctx, g); err != nil && ctx.Err() == nil {
			c.mu.Lock()
			h := c.healthLocked(g.Name)
			if !h.disconnected {
				c.inventoryChangedLocked(g.Name)
			}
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
	return Gateway{allWorkspaces: true, Name: ns, GatewayNamespace: ns, Workspace: "default", Namespace: ns + "-default", ClientID: "hypershell-services-" + ns, Endpoint: "openshell-gateway." + ns + ".svc:8080"}, true
}

// startDiscovery runs discovery until the returned function is called; the
// deferred cleanup in manage stops it on every exit path.
func (c *controller) startDiscovery(ctx context.Context, g Gateway) context.CancelFunc {
	watchCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); c.discover(watchCtx, g) }()
	return func() { stop(); <-done }
}
