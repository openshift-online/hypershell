package apps

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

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
	ev := c.events(g.Name)
	done := make(chan *pb.SupervisorRestart, 1)
	var result, command *pb.SupervisorRestart
	var missing []*pb.SupervisorRestart
	var acknowledged *pb.SyncServicesRequest
	var last *pb.SyncServicesResponse
	var retry, readRetry, expiry, restartRetry <-chan time.Time
	busy, readSupervisors := false, true
	failures := 0
	for ctx.Err() == nil {
		force := acknowledged == nil || failures > 0
		if failures > 0 {
			// Coalesce events through the retry deadline, even after a previous
			// successful report. Local withdrawals and hard expiry do not wait.
			select {
			case <-ctx.Done():
				return
			case <-retry:
			}
		}
		if !force {
			select {
			case <-ctx.Done():
				return
			case <-ev.inventory:
			case <-ev.supervisors:
				readSupervisors = true
			case <-readRetry:
				readSupervisors = true
			case <-ev.refresh:
				force = true
			case <-retry:
				force = true
			case <-expiry:
			case <-restartRetry:
				restartRetry = nil
				if !busy && command != nil {
					busy = true
					go c.restartOne(ctx, g, command, done)
				}
				continue
			case result = <-done:
				busy = false
				readSupervisors = true
			}
		}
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
				req.Services = append(req.Services, &pb.SandboxService{Host: r.Host, Workspace: r.Workspace, Sandbox: r.Sandbox, Name: r.Service, Version: r.Generation, ExpiresUnix: r.Until.Unix(), PublicAccess: c.appliedPublicLocked(r)})
			}
		}
		c.mu.RUnlock()
		req.Result = result
		if !req.Connected {
			missing = nil
			readRetry = nil
			readSupervisors = true
		}
		if req.Connected && c.restart != nil && readSupervisors {
			readSupervisors = false
			readRetry = nil
			read, stop := context.WithTimeout(ctx, 3*time.Second)
			list, err := c.supervisors(read, g)
			stop()
			missing = nil

			if err != nil {
				readRetry = time.After(retryDelay(2))
			} else {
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
		slices.SortFunc(req.Services, func(a, b *pb.SandboxService) int { return strings.Compare(a.Host, b.Host) })
		slices.SortFunc(req.MissingListeners, func(a, b *pb.SupervisorRestart) int { return strings.Compare(a.Sandbox, b.Sandbox) })
		started := time.Now()
		if !force && !snapshotChanged(acknowledged, req, started) {
			expiry = inventoryDeadline(acknowledged, started)
			continue
		}
		// Fence overlapping lease replies before sending an updated snapshot.
		c.mu.Lock()
		ev.lease = nil
		c.mu.Unlock()

		call, cancel := context.WithTimeout(ctx, 4*time.Second)
		reply, err := limitedSnapshot(call, client, req)
		cancel()
		if err != nil && ctx.Err() == nil {
			cpotel.ServiceEvent(ctx, "inventory_error", 1)
			slog.WarnContext(ctx, "Service inventory sync failed", "gateway", g.Name, "error", err)
		}
		if err != nil {
			failures++
			retry = time.After(retryDelay(failures))
			c.mu.RLock()
			deadline := c.syncExpiry[g.Name]
			c.mu.RUnlock()
			if transientSync(err) && time.Now().Before(deadline) {
				retry = time.After(jitterDelay(time.Second))
				continue
			}
		} else {
			failures = 0
			retry = nil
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
			acknowledged = req

			expiry = inventoryDeadline(acknowledged, time.Now())
			if pending || reply.GetLeaseRevision() == "" || reply.GetRestart() != nil {
				// Compatibility with older hubs, pending operations or an
				// unresolved activation. A retry never extends authorization.
				retry = time.After(jitterDelay(2 * time.Second))
			}
		}
		c.mu.Lock()
		if c.syncExpiry == nil {
			c.syncExpiry = map[string]time.Time{}
		}
		if c.pending[g.Name] != ev {
			c.mu.Unlock()
			return
		}
		if err == nil {
			c.syncExpiry[g.Name] = started.Add(syncLifetime)
			if revision := reply.GetLeaseRevision(); revision != "" && !pending && reply.GetRestart() == nil {
				ev.lease = &pb.ServiceLease{Namespace: g.GatewayNamespace, Revision: revision}
			}
		} else {
			delete(c.syncExpiry, g.Name)
			notify(c.edgeChanged)
		}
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
		notify(c.edgeChanged)
		for _, p := range reply.GetServices() {
			r, ok := c.index[p.Host]
			if ok && r.Gateway.Name == g.Name && r.Generation == p.Version && p.PublicAccess && time.Now().Before(r.Until) {
				c.public[r.Host] = r.Version
			}
		}
		c.mu.Unlock()
		if err == nil {
			// A changed applied policy, generation or activation needs an
			// immediate acknowledgement. The in-memory diff suppresses echoes.
			notify(ev.inventory)
			c.restartPhase(g.Name, reply.GetRestart().GetState(), time.Now())
			command = reply.GetRestart()
			if command != nil && !busy && restartRetry == nil {
				if result != nil && result.Operation == command.Operation && result.State == command.State {
					restartRetry = time.After(jitterDelay(2 * time.Second))
				} else {
					busy = true
					go c.restartOne(ctx, g, command, done)
				}
			}
			result = nil
		}
	}
}

// Upstream advances deadlines in five-second increments. Publish before
// the old deadline with room for a failed RPC and retry. A shorter deadline
// is a withdrawal of authority and must be sent immediately.
const inventoryRefreshMargin = 8 * time.Second

func snapshotChanged(previous, current *pb.SyncServicesRequest, now time.Time) bool {
	if previous == nil || current.Result != nil || current.Connected != previous.Connected ||
		current.ExposureState != previous.ExposureState || current.ExposureReason != previous.ExposureReason ||
		current.ObservedExposureGeneration != previous.ObservedExposureGeneration ||
		len(current.Services) != len(previous.Services) || len(current.MissingListeners) != len(previous.MissingListeners) {
		return true
	}
	for i, s := range current.Services {
		old := previous.Services[i]
		if s.Host != old.Host || s.Version != old.Version || s.Workspace != old.Workspace || s.Sandbox != old.Sandbox || s.Name != old.Name || s.PublicAccess != old.PublicAccess ||
			s.ExpiresUnix < old.ExpiresUnix || s.ExpiresUnix > old.ExpiresUnix && old.ExpiresUnix <= now.Add(inventoryRefreshMargin).Unix() {
			return true
		}
	}
	for i, s := range current.MissingListeners {
		if !proto.Equal(s, previous.MissingListeners[i]) {
			return true
		}
	}
	return false
}

func inventoryDeadline(previous *pb.SyncServicesRequest, now time.Time) <-chan time.Time {
	var next time.Time
	for _, item := range previous.GetServices() {
		at := time.Unix(item.ExpiresUnix, 0).Add(-inventoryRefreshMargin)
		if at.After(now) && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	if next.IsZero() {
		return nil
	}
	return time.After(next.Sub(now))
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
