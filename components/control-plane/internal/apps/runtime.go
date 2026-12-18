package apps

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"

	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const (
	defaultAuthorizationTLSDir = "/etc/hypershell-service-authz"
	stateLegacyRouting         = "legacy_routing"
	routingLegacy              = "legacy"
	routingDisabled            = "disabled"
)

// routingRecord is the transitional routing record and cutover phase of a
// managed gateway (OSG-SVXT-01, OSG-SVXT-02).
type routingRecord struct {
	known   bool
	record  string
	phase   string
	desired *bool
	// activation is the gateway reconciler's evaluation of the
	// configuration-only exposure change, or nil (OSG-SVCX-03, OSG-SVCX-04).
	activation *Activation
}

func recordOf(gw *pb.Gateway) routingRecord {
	r := routingRecord{phase: gw.GetServiceRoutingCutoverPhase(), desired: gw.ServiceDiscoveryEnabled, activation: activationOf(gw.GetNamespace())}
	if gw.GatewayServiceRouting != nil {
		r.known, r.record = true, gw.GetGatewayServiceRouting()
	}
	return r
}

// directPath reports whether the gateway serves its services through the
// application Gateway: the record is disabled and no cutover step is in
// progress (OSG-SVXT-02).
func (r routingRecord) directPath() bool {
	return r.known && r.record == routingDisabled && r.phase != "requested" && r.phase != "switching"
}

// legacyObservation is the state of a legacy gateway: no application route,
// and cutover_available only when the replacement path is ready
// (OSG-SVXT-01, OSG-SVXT-02 precondition 3).
func legacyObservation(r routingRecord, unmet string) (string, string, bool) {
	if !r.known || r.record != routingLegacy || r.phase == "requested" || r.phase == "switching" {
		return "", "", false
	}
	if unmet != "" {
		return stateLegacyRouting, unmet, true
	}
	return stateLegacyRouting, ReasonCutoverAvailable, true
}

// observe returns the exposure state the controller reports for a gateway
// given its record and the first unmet cluster gate or control. ok is false
// when the controller has nothing new to report: the record is absent (the
// gateway reconciler establishes it first) or a cutover step owns the state.
func observe(r routingRecord, unmet string) (string, string, bool) {
	if state, reason, ok := legacyObservation(r, unmet); ok {
		return state, reason, true
	}
	if !r.directPath() {
		return "", "", false
	}
	desired := r.desired
	if a := r.activation; a != nil && (desired == nil || *desired) {
		switch {
		case a.State == stateEnabled:
			// An activated gateway without a recorded choice is wanted
			// (OSG-SVCX-04); the stored value stays absent.
			wanted := true
			desired = &wanted
		case unmet != "":
			return "unavailable", unmet, true
		default:
			return a.State, a.Reason, true
		}
	}
	state, reason := exposureObservation(desired, unmet)
	return state, reason, true
}

// serves reports whether the gateway reconciler's evaluation allows serving
// application routes: no evaluation (exposure stored on, the configuration
// rendered by provisioning) or a deployed exposure configuration.
func (r routingRecord) serves() bool {
	return r.activation == nil || r.activation.State == stateEnabled
}

// reportUnmet keeps every managed gateway informed while a gate or a
// cluster-level control is unmet, and withdraws every application route and
// control on the cluster, routes first (OSG-SVCX-21, OSG-SVCX-25).
func reportUnmet(ctx context.Context, conn grpc.ClientConnInterface, in *ingress, clusterID, unmet string) error {
	client := pb.NewGatewayServiceClient(conn)
	tick := time.NewTicker(8 * time.Second)
	defer tick.Stop()
	slog.InfoContext(ctx, "Sandbox service exposure unavailable", "reason", unmet)
	for {
		in.readiness.publish(nil, unmet, time.Now())
		if err := in.withdrawAll(ctx); err != nil {
			slog.WarnContext(ctx, "Could not withdraw application routes", "error", err)
		}
		forEachManaged(ctx, client, clusterID, func(gw *pb.Gateway) {
			state, reason, ok := observe(recordOf(gw), unmet)
			if !ok {
				return
			}
			if gw.GetServiceExposureState() == state && gw.GetServiceExposureReason() == reason && gw.GetObservedServiceExposureGeneration() == gw.GetServiceExposureGeneration() {
				return
			}
			req := &pb.SyncServicesRequest{Namespace: gw.GetNamespace(), ObservedExposureGeneration: gw.GetServiceExposureGeneration(), ExposureState: state, ExposureReason: reason}
			call, cancel := context.WithTimeout(ctx, 4*time.Second)
			_, err := client.SyncServices(call, req)
			cancel()
			if err != nil {
				slog.WarnContext(ctx, "Service exposure report failed", "namespace", gw.GetNamespace(), "error", err)
			}
		})
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// forEachManaged calls fn for each managed gateway of this cluster that was
// read. It returns false when the list is partial (see listFleet).
func forEachManaged(ctx context.Context, client pb.GatewayServiceClient, clusterID string, fn func(*pb.Gateway)) bool {
	gateways, complete := listFleet(ctx, client, clusterID)
	for _, gw := range gateways {
		if gw.GetClusterId() == clusterID && gw.GetWorkspaceMode() == "managed" && gw.GetServiceExposureReason() != "cluster_not_enabled" {
			fn(gw)
		}
	}
	return complete
}

// authzPublication is the authorization material the controller publishes to
// the application Gateway: the trust root that verifies the listener and the
// client certificate and key that Envoy presents to it (OSG-SVCX-24).
type authzPublication struct {
	CA         string
	ClientCert []byte
	ClientKey  []byte
}

// authzMaterial is the current certificate material of the authorization
// listener, read from one directory: tls.crt, tls.key and ca.crt of the
// serving certificate, and client/tls.crt, client/tls.key and client/ca.crt
// of Envoy's client certificate. client/ca.crt is the only root that client
// certificates are verified against, so a certificate that another CA issued
// is rejected.
type authzMaterial struct {
	server     tls.Certificate
	clientCAs  *x509.CertPool
	publishing authzPublication
}

func loadAuthzMaterial(dir string) (*authzMaterial, error) {
	if dir == "" {
		dir = defaultAuthorizationTLSDir
	}
	read := func(name string) ([]byte, error) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read authorization TLS file %s: %w", name, err)
		}
		if len(b) == 0 {
			return nil, fmt.Errorf("authorization TLS file %s is empty", name)
		}
		return b, nil
	}
	files := map[string][]byte{}
	for _, name := range []string{"tls.crt", "tls.key", "ca.crt", "client/tls.crt", "client/tls.key", "client/ca.crt"} {
		b, err := read(name)
		if err != nil {
			return nil, err
		}
		files[name] = b
	}
	server, err := tls.X509KeyPair(files["tls.crt"], files["tls.key"])
	if err != nil {
		return nil, fmt.Errorf("load authorization serving certificate: %w", err)
	}
	if _, err := tls.X509KeyPair(files["client/tls.crt"], files["client/tls.key"]); err != nil {
		return nil, fmt.Errorf("load application Gateway client certificate: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(files["client/ca.crt"]) {
		return nil, errors.New("authorization client CA has no certificate")
	}
	return &authzMaterial{server: server, clientCAs: clientCAs, publishing: authzPublication{
		CA: string(files["ca.crt"]), ClientCert: files["client/tls.crt"], ClientKey: files["client/tls.key"],
	}}, nil
}

// authzReloadInterval bounds how long a renewed certificate in the mounted
// Secrets waits before the listener and the published material use it.
const authzReloadInterval = 30 * time.Second

// authzSource reads the mounted authorization material again at most every
// authzReloadInterval, so cert-manager renewals reach the listener and the
// application Gateway without a controller restart. A failed reload keeps
// the last good material and is retried on the next use.
type authzSource struct {
	dir    string
	mu     sync.Mutex
	loaded time.Time
	cur    *authzMaterial
}

func (a *authzSource) material() (*authzMaterial, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != nil && time.Since(a.loaded) < authzReloadInterval {
		return a.cur, nil
	}
	m, err := loadAuthzMaterial(a.dir)
	if err != nil {
		if a.cur != nil {
			cpotel.ServiceEvent(context.Background(), "reload_failed", 1)
			slog.Warn("Could not reload authorization TLS material; keeping the loaded material", "error", err)
			a.loaded = time.Now()
			return a.cur, nil
		}
		return nil, err
	}
	if a.cur != nil && (!bytes.Equal(a.cur.server.Certificate[0], m.server.Certificate[0]) || !bytes.Equal(a.cur.publishing.ClientCert, m.publishing.ClientCert)) {
		cpotel.ServiceEvent(context.Background(), "certificate_reloaded", 1)
	}
	a.cur, a.loaded = m, time.Now()
	return m, nil
}

// publication returns the material that ensureCluster publishes.
func (a *authzSource) publication() (authzPublication, error) {
	m, err := a.material()
	if err != nil {
		return authzPublication{}, err
	}
	return m.publishing, nil
}

// authorizationTLS builds the TLS configuration of the controller's
// authorization listener. Every client must present a certificate that
// verifies against the application Gateway client CA (mutual TLS); the
// listener is otherwise reachable by any pod that the NetworkPolicy admits.
// Go code leaves curves and ciphers unset and verifies the hybrid key
// exchange (SEC-STD-05).
func authorizationTLS(dir string) (*tls.Config, *authzSource, error) {
	src := &authzSource{dir: dir}
	config := func(m *authzMaterial) *tls.Config {
		return &tls.Config{
			MinVersion:       tls.VersionTLS13,
			Certificates:     []tls.Certificate{m.server},
			ClientAuth:       tls.RequireAndVerifyClientCert,
			ClientCAs:        m.clientCAs,
			VerifyConnection: hybridtls.Verify,
		}
	}
	m, err := src.material()
	if err != nil {
		return nil, nil, err
	}
	tc := config(m)
	tc.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		m, err := src.material()
		if err != nil {
			return nil, fmt.Errorf("authorization TLS material: %w", err)
		}
		return config(m), nil
	}
	return tc, src, nil
}

// Invalidate authorization and listener evidence at gate loss, before
// signaling the queue. A gateway may sleep through both loss and recovery.
// A pass that started before either transition cannot publish its result.
func (c *controller) publishGate(unmet string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clusterChecked && c.clusterReason == unmet {
		return false
	}
	c.clusterGeneration++
	c.clusterReason, c.clusterChecked = unmet, true
	if unmet != "" {
		clear(c.served)
		clear(c.servedBy)
		clear(c.listenerChecks)
	}
	return true
}

// clusterLoop evaluates the cluster gates and the cluster-level controls
// before each change and on each resync. While one is unmet it detaches
// every application route (OSG-SVCX-21, OSG-SVCX-25).
func (c *controller) clusterLoop(ctx context.Context, in *ingress) {
	var audit time.Time
	for {
		unmet := clusterGate(ctx, in.d, in.cfg, time.Now())
		if unmet == "" {
			reason, err := in.ensureCluster(ctx)
			if err != nil {
				slog.WarnContext(ctx, "Could not confirm application ingress controls", "reason", reason, "error", err)
			}
			unmet = reason
		}
		// Publish the evaluation and record it for the route loops before
		// detaching: a cutover then never starts on a stale ready result,
		// and no route loop attaches a route again on the previous result
		// while the detach runs.
		ready := unmet
		if unmet != "" {
			in.clusterControls = ""
		} else if in.retained {
			ready = ReasonClientTLSUnconfirmed
			slog.WarnContext(ctx, "Application inspection interrupted, retaining verified routes until expiry")
			cpotel.ServiceEvent(ctx, "inspection_interrupted", 1)
		}
		in.readiness.publish(func(ctx context.Context, now time.Time) string {
			return clusterGate(ctx, in.d, in.cfg, now)
		}, ready, time.Now())
		if c.publishGate(unmet) {
			c.signalAllRoutes()
			slog.InfoContext(ctx, "Application ingress evaluated", "reason", unmet)
		}
		if unmet == "" {
			now := time.Now()
			recheck := in.retained && !now.Before(audit)
			if recheck {
				audit = now.Add(30 * time.Second)
			} else if !in.retained {
				audit = time.Time{}
			}
			c.checkServed(now, recheck)
		}
		if unmet != "" {
			if _, err := in.detachRoutes(ctx, labelAppIngress+"=true", nil); err != nil {
				slog.WarnContext(ctx, "Could not detach application routes", "error", err)
			}
		}
		// Keep recovery and serving checks at their existing cadence.
		// Healthy idle controllers need only keep cutover evidence fresh.
		// Route attachment always inspects independently.
		for elapsed := time.Duration(0); elapsed < maxReadinessAge/2; {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			elapsed += 5 * time.Second
			c.mu.RLock()
			busy := len(c.index) != 0 || len(c.served) != 0
			c.mu.RUnlock()
			if busy || unmet != "" || in.retained {
				break
			}
		}
	}
}

// routes reconciles the application Gateway objects of one gateway and
// records the exposure state that sync reports for it.
func (c *controller) routes(ctx context.Context, in *ingress, g Gateway) {
	defer func() {
		c.mu.Lock()
		delete(c.exposure, g.Name)
		// A removed gateway leaves no listener result behind. A check
		// still running finds no entry and records nothing.
		for uid, check := range c.listenerChecks {
			if check.gateway == g.Name {
				delete(c.listenerChecks, uid)
			}
		}
		c.mu.Unlock()
	}()
	ev := c.events(g.Name)
	notify(ev.routes)
	var retry, expiry, listenerDue <-chan time.Time
	failures := 0
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ev.routes:
		case <-retry:
		case <-listenerDue:
		case <-expiry:
			c.mu.Lock()
			c.reindexLocked(time.Now())
			c.mu.Unlock()
			expiry = c.routeExpiry(g.Name)
			continue
		}
		if c.routeSlots != nil {
			select {
			case c.routeSlots <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
		pending := c.reconcileRoutes(ctx, in, g, time.Now())
		if c.routeSlots != nil {
			<-c.routeSlots
		}
		expiry = c.routeExpiry(g.Name)
		listenerDue = nil
		if !pending {
			listenerDue = c.listenerDeadline(g.Name)
		}
		retry = nil
		if pending {
			failures++
			retry = time.After(retryDelay(failures))
		} else {
			failures = 0
		}
	}
}

// Keep controls only for a generation that was already served. The generation
// changes on a lease break, pod replacement, endpoint or inventory change.
// During recovery, a listener check can finish after selection but before this
// pass reaches cleanup. Its queued event must still run before reattachment.
func (c *controller) suspendedBackends(ev *gatewayEvents, candidates []route, gateLost bool, withheld map[string]string) []route {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ev == nil || len(ev.backends) == 0 {
		return nil
	}
	var suspended []route
	live := map[string]string{}
	for _, r := range candidates {
		if r.Generation == "" || ev.backends[r.Host] != r.Generation {
			continue
		}
		// A gate can fail during a pass that began while it was healthy.
		// Keep track of verified candidates even if that pass cannot attach.
		if !gateLost && withheld[r.Host] == "" {
			live[r.Host] = r.Generation
			continue
		}
		check := c.listenerChecks[c.listenerKey(r)]
		if gateLost || (withheld[r.Host] == ReasonListenerCertificate && check != nil && check.gateway == r.Gateway.Name && (check.running || check.state.serves())) {
			suspended = append(suspended, r)
			live[r.Host] = r.Generation
		}
	}
	ev.backends = live
	return suspended
}

// reconcileRoutes returns whether a retry is needed in the absence of an event.
func (c *controller) reconcileRoutes(ctx context.Context, in *ingress, g Gateway, now time.Time) bool {
	c.mu.RLock()
	rec, checked, unmet := c.records[g.Name], c.clusterChecked, c.clusterReason
	generation := c.clusterGeneration
	ev := c.pending[g.Name]
	enabled := c.enabled[g.Name]
	_, authReady := c.proxies[g.Name]
	var candidates []route
	for _, r := range c.index {
		if r.Gateway.Name == g.Name && now.Before(r.Until) {
			candidates = append(candidates, r)
		}
	}
	c.mu.RUnlock()
	if !checked {
		return false
	}
	// Read the latest evaluation, not the one of the last gateway list.
	rec.activation = activationOf(g.GatewayNamespace)
	wanted := rec.directPath() && enabled && rec.serves()
	serve := wanted && unmet == ""
	// Startup and the fleet sweep discover abandoned objects with shared
	// lists. Never spend per-gateway reads proving an empty gateway is empty.
	clean := ev != nil && !ev.owned.Swap(false)
	active := serve && len(candidates) > 0
	if active && ev != nil {
		ev.owned.Store(true)
	}
	set := func(state, reason string, ok bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.clusterGeneration != generation {
			return
		}
		// Whether an enabled report is ready also depends on served hosts.
		c.inventoryChangedLocked(g.Name)
		if ok {
			c.exposure[g.Name] = [2]string{state, reason}
		} else {
			delete(c.exposure, g.Name)
		}
	}
	if !active && clean {
		c.forgetListenerChecks(g, nil)
		if serve {
			set("enabled", "", true)
		} else {
			set(observe(rec, unmet))
		}
		return false
	}
	services, withheld, releaseErr := c.probeAndRelease(ctx, in, g, candidates, serve, now)
	if releaseErr != nil && ev != nil {
		ev.owned.Store(true)
	}
	if !serve {
		c.mu.Lock()
		for host, owner := range c.servedBy {
			if owner == g.Name {
				delete(c.served, host)
				delete(c.servedBy, host)
			}
		}
		c.mu.Unlock()
		// Legacy gateways, cutovers in progress, disabled exposure and
		// unmet gates serve no application route.
		var suspended []route
		if wanted && unmet == ReasonClientTLSUnconfirmed {
			suspended = c.suspendedBackends(ev, candidates, true, nil)
			if len(suspended) != 0 {
				ev.owned.Store(true)
			}
		} else if ev != nil {
			c.mu.Lock()
			ev.backends = nil
			c.mu.Unlock()
		}
		_, err := in.reconcileGatewayGrant(ctx, g, nil, false, releaseErr != nil, suspended, nil)
		if err != nil {
			if ev != nil {
				ev.owned.Store(true)
			}
			slog.WarnContext(ctx, "Could not withdraw application routes", "gateway", g.Name, "error", err)
		}
		set(observe(rec, unmet))
		return err != nil || releaseErr != nil
	}
	// probeAndRelease holds the grants while a candidate waits for its
	// listener check; keep them until no candidate remains.
	suspended := c.suspendedBackends(ev, candidates, false, withheld)
	currentGate := func() bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		return c.clusterGeneration == generation && c.clusterReason == ""
	}
	res, err := in.reconcileGatewayGrant(ctx, g, services, authReady, len(candidates) > 0 || releaseErr != nil, suspended, currentGate, candidates...)
	if err != nil {
		if ev != nil {
			ev.owned.Store(true)
		}
		cpotel.ServiceEvent(ctx, "route_error", 1)
		slog.WarnContext(ctx, "Application route reconcile incomplete", "gateway", g.Name, "error", err)
	}
	for host, reason := range withheld {
		if res.Withheld == nil {
			res.Withheld = map[string]string{}
		}
		res.Withheld[host] = reason
	}
	c.mu.Lock()
	if c.clusterGeneration != generation {
		c.mu.Unlock()
		// An apply may already have been in flight when the cluster-wide
		// detach ran. Revoke that write too, even if the gate has recovered.
		selector := labelAppIngress + "=true," + labelAppGateway + "=" + g.GatewayNamespace
		if _, err := in.detachRoutes(ctx, selector, nil); err != nil {
			slog.WarnContext(ctx, "Could not detach routes after gate transition", "gateway", g.Name, "error", err)
		}
		return true
	}
	for host := range c.served {
		if c.index[host].Gateway.Name == g.Name || c.servedBy[host] == g.Name {
			delete(c.served, host)
			delete(c.servedBy, host)
		}
	}
	// A snapshot or gate change can arrive during the apply. Never
	// authorize a replacement endpoint on the old route's result.
	for _, candidate := range candidates {
		current, ok := c.index[candidate.Host]
		if ok && res.Served[candidate.Host] && current.Generation == candidate.Generation && c.clusterReason == "" && c.enabled[g.Name] && c.records[g.Name].directPath() && time.Now().Before(current.Until) {
			c.served[candidate.Host] = true
			c.servedBy[candidate.Host] = g.Name
			if ev != nil {
				if ev.backends == nil {
					ev.backends = map[string]string{}
				}
				ev.backends[candidate.Host] = candidate.Generation
			}
		}
	}
	c.mu.Unlock()
	if len(services) > 0 && len(res.Served) == 0 {
		set("enabling", res.reason(), true)
		return true
	}
	set("enabled", res.reason(), true)
	return releaseErr != nil || err != nil || len(res.Withheld) > 0
}

// probeAndRelease checks the listener certificate of each candidate and
// returns the hosts that may be served. The controller holds the pod stream
// grant in the gateway's workspace namespace only while the gateway serves
// application routes and has a candidate to check (OSG-SVCX-27). Without the
// grant every candidate is withheld.
func (c *controller) probeAndRelease(ctx context.Context, in *ingress, g Gateway, candidates []route, serve bool, now time.Time) ([]appService, map[string]string, error) {
	withheld := map[string]string{}
	wanted := map[string]bool{}
	var valid []route
	var errs []error
	if serve && len(candidates) > 0 {
		parentErr := in.ensureGrant(ctx, g, EndpointGrantRole)
		if parentErr == nil && c.verificationMode() != "" {
			parentErr = in.prepareProbeRoot(ctx, g)
		}
		if parentErr != nil {
			errs = append(errs, parentErr)
		}
		checked := map[string]bool{}
		for _, r := range candidates {
			scoped := r.Gateway
			if scoped.Name != g.Name || scoped.GatewayNamespace != g.GatewayNamespace || (r.Workspace != "" && scoped.Workspace != r.Workspace) || parentErr != nil {
				withheld[r.Host] = ReasonListenerCertificate
				continue
			}
			if !checked[scoped.Namespace] {
				checked[scoped.Namespace] = true
				if c.liveWorkspace(ctx, scoped) {
					// Bootstrap the narrow policy before attachment.
					if c.verificationMode() != "" {
						if _, e := in.apply(ctx, gvrNetworkPolicy, buildNetworkPolicy(in.cfg, scoped)); e != nil {
							errs = append(errs, e)
							withheld[r.Host] = ReasonListenerCertificate
							continue
						}
					}
					if c.verificationMode() == "enforce" {
						wanted[scoped.Namespace] = true
					} else if err := in.ensureGrant(ctx, scoped, ProbeGrantRole); err != nil {
						errs = append(errs, err)
					} else {
						wanted[scoped.Namespace] = true
					}
				}
			}
			if wanted[scoped.Namespace] {
				valid = append(valid, r)
			} else {
				withheld[r.Host] = ReasonListenerCertificate
			}
		}
	}
	if c.verificationMode() == "enforce" {
		wanted = nil
	}
	if err := in.pruneWorkspaceObjects(ctx, g, gvrRoleBinding, grantName(ProbeGrantRole, in.cfg.SystemNamespace), wanted); err != nil {
		errs = append(errs, err)
	}
	services, pending := c.verifiedServices(ctx, g, valid, now)
	for host, reason := range pending {
		withheld[host] = reason
	}
	err := errors.Join(errs...)
	if err != nil {
		slog.WarnContext(ctx, "Could not reconcile supervisor probe grants", "gateway", g.Name, "error", err)
	}
	return services, withheld, err
}

// observation is the state sync reports for a gateway; ok is false while
// nothing new is known.
func (c *controller) observation(name string) (string, string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	o, ok := c.exposure[name]
	if h := c.health[name]; h != nil && c.enabled[name] && c.clusterReason == "" && ok && (o[0] == "enabled" || o[0] == "enabling") {
		if h.preparation != "" {
			return "unavailable", h.preparation, true
		}
		if h.disconnected {
			return "unavailable", "service_discovery_disconnected", true
		}
	}
	// Ingress can be ready while the gateway still sees the revoked reader
	// grant in its projected volume. Wait for a live discovery snapshot.
	if ok && o[0] == "enabled" && !c.discoveryReadyLocked(name, time.Now()) {
		return "enabling", ReasonRoutesPending, true
	}
	return o[0], o[1], ok
}

// Discovery sees services before the lazy proxy is ready. An empty
// routing index alone cannot distinguish that interval from an idle gateway.
// A withheld service must not hide its already served siblings.
func (c *controller) discoveryReadyLocked(name string, now time.Time) bool {
	if !c.connected[name] {
		return false
	}
	idle := true
	for _, r := range c.views[name] {
		if !now.Before(r.Until) {
			continue
		}
		idle = false
		if c.servedBy[r.Host] == name && c.served[r.Host] {
			return true
		}
	}
	return idle
}

// runManaged runs service exposure for a managed cluster: discovery, lazy
// authentication resources, the authorization listener and the application
// Gateway route renderer.
func runManaged(ctx context.Context, kube kubernetes.Interface, cfg Config, conn grpc.ClientConnInterface, in *ingress, clusterID string, restart RestartSandbox) error {
	// The confirmer is built before the gates: withdrawal while a gate is
	// unmet releases a filter only after every Envoy replica is confirmed to
	// have dropped the routes, and without a confirmer it fails closed.
	var confirmErr error
	if in.confirm == nil {
		in.confirm, confirmErr = newEnvoyConfirmer(kube)
		if confirmErr != nil {
			slog.WarnContext(ctx, "Application Gateway confirmation unavailable", "error", confirmErr)
		}
	}
	if err := configureVerifier(in, cfg); err != nil {
		return err
	}
	if gate := IngressGate(cfg); gate != "" {
		return reportUnmet(ctx, conn, in, clusterID, gate)
	}
	tc, authz, err := authorizationTLS(cfg.AuthorizationTLSDir)
	if err != nil || cfg.ProxyImage == "" || cfg.AdminID == "" || !strings.HasPrefix(cfg.Issuer, "https://") || kube == nil || in.d == nil || clusterID == "" {
		if err != nil {
			slog.WarnContext(ctx, "Authorization listener not configured", "error", err)
		}
		return reportUnmet(ctx, conn, in, clusterID, ReasonAuthorizationUnavailable)
	}
	in.authz = authz.publication
	if in.confirm == nil {
		return fmt.Errorf("application Gateway API transport: %w", confirmErr)
	}
	c, admin, keys, err := newController(ctx, kube, cfg, conn, restart)
	if err != nil {
		return err
	}
	c.inspection, _ = in.confirm.(*activeConfirmer)
	if cfg.LocalAuthorization {
		if c.inspection == nil || cfg.Issuer != appsverifier.Hyp0Issuer {
			return errors.New("unsupported local authorization installation")
		}
		c.edgeChanged = make(chan struct{}, 1)
		c.edgeApplied = map[string]string{}
		in.authz = func() (authzPublication, error) { return localPublication(authz) }
	}
	c.ingress = in
	c.appGateway = true
	c.routeSlots = make(chan struct{}, 4)
	c.manageSlots = make(chan struct{}, 4)
	in.observedOwner = c.controlObserved
	if err := c.watchResources(ctx, in); err != nil {
		return err
	}
	go c.reportServiceLevels(ctx)
	go c.clusterLoop(ctx, in)
	go c.fleet(ctx, in.d, conn, clusterID, admin, cfg, keys, in)
	if cfg.LocalAuthorization {
		c.publishPolicies(ctx, cfg.SystemNamespace, authz)
		return nil
	}
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", authzPort))
	if err != nil {
		return err
	}
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(tc)), grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 2 * time.Second, PermitWithoutStream: true}))
	auth.RegisterAuthorizationServer(server, c)
	ep.RegisterExternalProcessorServer(server, streamMonitor{c: c})
	defer server.Stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(l) }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-done:
		if errors.Is(err, grpc.ErrServerStopped) {
			return nil
		}
		return err
	}
}

// newEnvoyConfirmer builds the confirmer that reads the active configuration
// of every Envoy replica of the application Gateway. Tests replace it.
var newEnvoyConfirmer = func(kube kubernetes.Interface) (EnvoyConfirmer, error) {
	if kube == nil {
		return nil, errors.New("no Kubernetes client")
	}
	config, err := rest.InClusterConfig()
	if err != nil {
		return nil, err
	}
	return &activeConfirmer{kube: kube, config: config}, nil
}
