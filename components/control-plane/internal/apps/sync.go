package apps

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Settings returns the application domain and discovery name to render for
// the gateway in namespace, or an error while the ingress is not configured.
func Settings(path, namespace string) (string, string, error) {
	domain, name, _, err := IngressSettings(path, namespace)
	return domain, name, err
}

// IngressSettings is Settings with the stable exposure reason code of an
// unmet gate: the gate's code, or application_ingress_not_configured when
// the document cannot be read or names no ingress for the gateway
// (OSG-SVCX-21).
func IngressSettings(path, namespace string) (string, string, string, error) {
	domain, name, err := settings(path, namespace)
	if err == nil {
		return domain, name, "", nil
	}
	var gate gateError
	if errors.As(err, &gate) {
		return "", "", string(gate), err
	}
	return "", "", ReasonIngressNotConfigured, err
}

// gateError is an unmet OSG-SVCX-21 gate.
type gateError string

func (g gateError) Error() string {
	return "application ingress gate not met: " + string(g)
}

func settings(path, namespace string) (string, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var cfg Config
	if err = json.Unmarshal(b, &cfg); err != nil {
		return "", "", err
	}
	// The gateway's service listener is rendered only once every ingress
	// gate is met; an unmet gate leaves the gateway unchanged (OSG-SVCX-21).
	if gate := IngressGate(cfg); gate != "" {
		return "", "", gateError(gate)
	}
	for _, g := range cfg.Gateways {
		if g.GatewayNamespace == namespace && g.Name != "" && cfg.Domain != "" {
			return cfg.Domain, g.Name, nil
		}
	}
	if cfg.ProxyImage != "" && cfg.Domain != "" {
		return cfg.Domain, namespace, nil
	}
	return "", "", errors.New("no configured ingress for gateway")
}

// Inventory sync sees setting changes before the route reconciler. Do not
// acknowledge a new generation with a result from the opposite transition.
func matchesSetting(desired *bool, state string) bool {
	if desired == nil {
		return true
	}
	switch state {
	case "enabled", "enabling":
		return *desired
	case "disabled", "disabling":
		return !*desired
	default:
		return true
	}
}

// The API only sees names and installation versions. Supervisor addresses,
// private trust roots and routing decisions remain in the managed cluster.
func (c *controller) sync(ctx context.Context, conn grpc.ClientConnInterface, g Gateway) {
	client := pb.NewGatewayServiceClient(conn)
	var lastGood time.Time
	delay := 2 * time.Second
	done := make(chan *pb.SupervisorRestart, 1)
	var result *pb.SupervisorRestart
	busy := false
	var changes <-chan struct{}
	c.mu.RLock()
	if e := c.pending[g.Name]; e != nil {
		changes = e.supervisors
	}
	c.mu.RUnlock()
	var nextRead time.Time
	var missing []*pb.SupervisorRestart
	var last *pb.SyncServicesResponse
	for {
		req := &pb.SyncServicesRequest{Namespace: g.GatewayNamespace, Domain: c.domain}
		if last != nil {
			// The application Gateway runtime reports the state its route
			// reconcile observed; nothing is reported before it has one.
			if state, reason, ok := c.observation(g.Name); ok && matchesSetting(last.ServiceDiscoveryEnabled, state) {
				req.ExposureState, req.ExposureReason = state, reason
				req.ObservedExposureGeneration = last.GetServiceExposureGeneration()
			}
		}
		c.mu.RLock()
		req.Connected = c.connected[g.Name]
		for _, r := range c.index {
			if r.Gateway.Name == g.Name && time.Now().Before(r.Until) {
				req.Services = append(req.Services, &pb.SandboxService{Host: r.Host, Workspace: r.Workspace, Sandbox: r.Sandbox, Name: r.Service, Version: r.Generation, ExpiresUnix: r.Until.Unix(), PublicAccess: c.public[r.Host] == r.Version})
			}
		}
		c.mu.RUnlock()
		select {
		case result = <-done:
			busy = false
		default:
		}
		req.Result = result
		select {
		case <-changes:
			nextRead = time.Time{}
		default:
		}
		if !req.Connected || result != nil {
			nextRead = time.Time{}
			missing = nil
		}
		if req.Connected && c.restart != nil && time.Now().After(nextRead) {
			read, stop := context.WithTimeout(ctx, 3*time.Second)
			list, err := c.supervisors(read, g)
			stop()
			missing = nil
			nextRead = time.Now().Add(jitterDelay(driftInterval))
			if err != nil {
				nextRead = time.Now().Add(retryDelay(2))
			}
			if err == nil {
				for _, s := range list {
					if !s.listener || s.certificate != "" {
						item := &pb.SupervisorRestart{Sandbox: s.name, Version: s.reviewVersion(), RestartAllowed: s.restartAllowed, Reason: s.certificate}
						if !s.restartAllowed {
							item.Reason = "unsupported"
						}
						missing = append(missing, item)
					}
				}
			}
		}
		req.MissingListeners = missing
		started := time.Now()
		call, cancel := context.WithTimeout(ctx, 4*time.Second)
		reply, err := limitedSnapshot(call, client, req)
		cancel()
		if err != nil && ctx.Err() == nil {
			cpotel.ServiceEvent(ctx, "inventory_error", 1)
			slog.WarnContext(ctx, "Service inventory sync failed", "gateway", g.Name, "error", err)
		}
		if err != nil {
			delay = min(8*time.Second, delay*2)
			// Keep the last authorization for one transient failure. Never
			// renew its deadline with a failed heartbeat or a discovery update.
			if transientSync(err) && time.Since(lastGood) < syncLifetime {
				if !waitForSync(ctx, time.Second) {
					return
				}
				continue
			}
		} else {
			lastGood = started
			delay = 2 * time.Second
		}
		// Discovery runs for a stored true; an absent setting waits for the
		// OSG-SVCX-04 evaluation and runs once it activated exposure. After a
		// controller restart the activation is read back from the deployed
		// release; until it is known the gateway is neither served nor
		// withdrawn.
		enabled := reply.GetServiceDiscoveryEnabled()
		pending := false
		if err == nil && reply.ServiceDiscoveryEnabled == nil {
			on, known := resumeActivation(ctx, g.GatewayNamespace)
			enabled, pending = on, !known
		}
		if err == nil {
			last = reply
		}
		c.mu.Lock()
		if c.syncExpiry == nil {
			c.syncExpiry = map[string]time.Time{}
		}
		c.syncExpiry[g.Name] = lastGood.Add(syncLifetime)
		if c.enabled[g.Name] != enabled || c.disabled[g.Name] != (err == nil && !enabled && !pending) {
			c.signalLocked(g.Name)
		}
		c.enabled[g.Name] = enabled
		c.disabled[g.Name] = err == nil && !enabled && !pending
		if !enabled {
			delete(c.views, g.Name)
			delete(c.readyWorkspaces, g.Name)
			if h := c.health[g.Name]; h != nil {
				h.disconnected, h.last, h.preparation = false, time.Time{}, ""
			}
			delete(c.connected, g.Name)
			c.reindexLocked(time.Now())
		}
		for host, r := range c.index {
			if r.Gateway.Name != g.Name {
				continue
			}
			delete(c.public, host)
		}
		for _, p := range reply.GetServices() {
			r, ok := c.index[p.Host]
			if ok && r.Gateway.Name == g.Name && r.Generation == p.Version && p.PublicAccess && time.Now().Before(r.Until) {
				c.public[r.Host] = r.Version
			}
		}
		c.mu.Unlock()
		if err == nil {
			result = nil
			c.restartPhase(g.Name, reply.GetRestart().GetState(), time.Now())
			if cmd := reply.GetRestart(); cmd != nil && !busy {
				busy = true
				go c.restartOne(ctx, g, cmd, done)
			}
		}
		if !waitForSync(ctx, delay) {
			return
		}
	}
}

// sendSnapshot publishes a single immutable inventory. Apply policy replies
// only after every page was acknowledged under the same exposure generation.
func sendSnapshot(ctx context.Context, client pb.GatewayServiceClient, req *pb.SyncServicesRequest) (*pb.SyncServicesResponse, error) {
	const size = 2000
	if len(req.Services) <= size {
		return client.SyncServices(ctx, req)
	}
	if len(req.Services) > 100*size {
		return nil, status.Error(codes.ResourceExhausted, "inventory exceeds snapshot limit")
	}
	id := rand.Text()
	var services []*pb.SandboxService
	var first *pb.SyncServicesResponse
	for start := 0; start < len(req.Services); start += size {
		end := min(start+size, len(req.Services))
		page := &pb.SyncServicesRequest{Namespace: req.Namespace, Domain: req.Domain, Connected: req.Connected, ExposureState: req.ExposureState, ExposureReason: req.ExposureReason,
			SnapshotId: id, PageCount: int32((len(req.Services) + size - 1) / size), PageIndex: int32(start / size), Services: req.Services[start:end]}
		if end == len(req.Services) {
			page.Result = req.Result
			page.MissingListeners = req.MissingListeners
			page.ObservedExposureGeneration = req.ObservedExposureGeneration
		}
		reply, err := client.SyncServices(ctx, page)
		if err != nil {
			return nil, err
		}
		if first == nil {
			first = reply
		}
		if first.GetServiceExposureGeneration() != reply.GetServiceExposureGeneration() || first.GetServiceDiscoveryEnabled() != reply.GetServiceDiscoveryEnabled() || (first.ServiceDiscoveryEnabled == nil) != (reply.ServiceDiscoveryEnabled == nil) {
			return nil, status.Error(codes.Aborted, "exposure changed during snapshot")
		}
		services = append(services, reply.Services...)
		if end == len(req.Services) {
			reply.Services = services
			return reply, nil
		}
	}
	return nil, status.Error(codes.Internal, "incomplete service snapshot")
}

const syncLifetime = 10 * time.Second

var syncSlots = make(chan struct{}, 16)

func limitedSnapshot(ctx context.Context, client pb.GatewayServiceClient, req *pb.SyncServicesRequest) (*pb.SyncServicesResponse, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case syncSlots <- struct{}{}:
		defer func() { <-syncSlots }()
		return sendSnapshot(ctx, client, req)
	}
}

func retryDelay(failures int) time.Duration {
	return jitterDelay(time.Second << min(max(1, failures), 5))
}

func jitterDelay(delay time.Duration) time.Duration {
	if offset, err := rand.Int(rand.Reader, big.NewInt(int64(delay/4))); err == nil {
		delay -= time.Duration(offset.Int64())
	}
	return delay
}
func waitForSync(ctx context.Context, delay time.Duration) bool {
	delay = jitterDelay(delay)
	select {
	case <-ctx.Done():
		return false
	case <-time.After(delay):
		return true
	}
}

func transientSync(err error) bool {
	switch status.Code(err) {
	case codes.DeadlineExceeded, codes.Unavailable, codes.Aborted:
		return true
	default:
		return errors.Is(err, context.DeadlineExceeded)
	}
}

// maxReportedField is the API's bound on a reported workspace, sandbox and
// service name (OSG-SVCX-07).
const maxReportedField = 253

// unreportableLogInterval bounds how often a gateway logs a dropped route
// whose names the API would reject.
const unreportableLogInterval = 10 * time.Minute

// logUnreportable records, at most once per gateway per interval, that a
// discovered route was dropped because the API would reject its names. The
// names are quoted and truncated because they failed validation.
func (c *controller) logUnreportable(ctx context.Context, gateway, workspace, sandbox string) {
	now := time.Now()
	c.unreportableMu.Lock()
	last, seen := c.unreportableLogged[gateway]
	if seen && now.Sub(last) < unreportableLogInterval {
		c.unreportableMu.Unlock()
		return
	}
	if c.unreportableLogged == nil {
		c.unreportableLogged = map[string]time.Time{}
	}
	c.unreportableLogged[gateway] = now
	c.unreportableMu.Unlock()
	slog.WarnContext(ctx, "Dropped a discovered service route whose names the API would reject",
		"gateway", gateway, "workspace", logSafeName(workspace), "sandbox", logSafeName(sandbox))
}

// logSafeName quotes a name and limits it to 64 bytes for a log line.
func logSafeName(v string) string {
	const limit = 64
	if len(v) > limit {
		v = v[:limit]
	}
	return strconv.Quote(v)
}

// reportableNames reports whether the API accepts the names of a discovered
// route. The API rejects a whole inventory snapshot that holds one
// out-of-bounds service, so such a route is dropped at discovery: it is
// neither routed nor listed, and the other services of the gateway stay
// manageable.
func reportableNames(names ...string) bool {
	for _, v := range names {
		if len(v) > maxReportedField || !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}
