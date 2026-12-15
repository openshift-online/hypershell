package apps

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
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

// The API only sees names and installation versions. Supervisor addresses,
// private trust roots and routing decisions remain in the managed cluster.
func (c *controller) sync(ctx context.Context, conn grpc.ClientConnInterface, g Gateway) {
	client := pb.NewGatewayServiceClient(conn)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	done := make(chan *pb.SupervisorRestart, 1)
	var result *pb.SupervisorRestart
	busy := false
	var nextRead time.Time
	var missing []*pb.SupervisorRestart
	var last *pb.SyncServicesResponse
	for {
		req := &pb.SyncServicesRequest{Namespace: g.GatewayNamespace, Domain: c.domain}
		if last != nil {
			// The application Gateway runtime reports the state its route
			// reconcile observed; nothing is reported before it has one.
			if state, reason, ok := c.observation(g.Name); ok {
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
		if !req.Connected || result != nil {
			nextRead = time.Time{}
			missing = nil
		}
		if req.Connected && c.restart != nil && time.Now().After(nextRead) {
			read, stop := context.WithTimeout(ctx, 3*time.Second)
			list, err := c.supervisors(read, g)
			stop()
			missing = nil
			nextRead = time.Now().Add(12 * time.Second)
			if err == nil {
				for _, s := range list {
					if !s.listener {
						missing = append(missing, &pb.SupervisorRestart{Sandbox: s.name, Version: s.id + ":" + s.version, RestartAllowed: s.restartAllowed})
					}
				}
			}
		}
		req.MissingListeners = missing
		call, cancel := context.WithTimeout(ctx, 4*time.Second)
		reply, err := client.SyncServices(call, req)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "Service inventory sync failed", "gateway", g.Name, "error", err)
		}
		// Discovery runs for a stored true; an absent setting waits for the
		// OSG-SVCX-04 evaluation and runs once it activated exposure.
		enabled := reply.GetServiceDiscoveryEnabled() || (err == nil && reply.ServiceDiscoveryEnabled == nil && activated(g.GatewayNamespace))
		if err == nil {
			last = reply
		}
		c.mu.Lock()
		c.enabled[g.Name] = enabled
		c.disabled[g.Name] = err == nil && !enabled
		if !enabled {
			delete(c.views, g.Name)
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
			if cmd := reply.GetRestart(); cmd != nil && !busy {
				busy = true
				go c.restartOne(ctx, g, cmd, done)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
