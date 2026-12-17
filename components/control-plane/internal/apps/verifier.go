package apps

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	v "github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	core "k8s.io/api/core/v1"
)

func workload(p *core.Pod, container string) v.Workload {
	w := v.Workload{Name: p.Name, UID: string(p.UID)}
	for _, s := range p.Status.ContainerStatuses {
		if s.Name == container && s.Ready && s.State.Running != nil {
			w.ContainerID = s.ContainerID
		}
	}
	return w
}

func configureVerifier(in *ingress, cfg Config) error {
	mode := os.Getenv("HYPERSHELL_APPS_VERIFIER_MODE")
	if mode == "" {
		return nil
	}
	if mode != "shadow" && mode != "enforce" {
		return errors.New("invalid application verifier mode")
	}
	confirm, ok := in.confirm.(*activeConfirmer)
	if !ok {
		return errors.New("missing verifier confirmer")
	}
	client := v.NewClient(cfg.SystemNamespace)
	confirm.mode = mode
	confirm.sidecar = client
	confirm.verifier = func(ctx context.Context, p *core.Pod, s v.EnvoyScope) (v.EnvoyEvidence, error) {
		return client.Inspect(ctx, p.Status.PodIP, workload(p, "istio-proxy"), s)
	}
	return nil
}
func (c *controller) verificationMode() string {
	if c.inspection != nil {
		return c.inspection.mode
	}
	return ""
}

var errVerificationDenied = errors.New("verification evidence rejected")

// Reuse the fully inspected snapshot. Reject removal during a handshake.
func (c *controller) verifySupervisor(ctx context.Context, p *core.Pod, sni string, pool *x509.CertPool, root []byte) ([]*x509.Certificate, error) {
	c.mu.RLock()
	r, ok := c.index[sni]
	c.mu.RUnlock()
	if !ok || r.Generation == "" || r.PodName != p.Name || r.PodUID != string(p.UID) || r.IP != p.Status.PodIP || r.Gateway.Namespace != p.Namespace || !time.Now().Before(r.Until) {
		return nil, errVerificationDenied
	}
	t := v.Target{Gateway: r.Gateway.GatewayNamespace, Workspace: r.Workspace, WorkspaceUID: string(r.workspaceUID), Sandbox: r.Sandbox, SandboxID: r.SandboxID, Service: r.Service, Revision: r.Generation, Supervisor: workload(p, "supervisor"), Root: root}
	if !t.Valid() || t.Host(c.domain) != sni {
		return nil, errVerificationDenied
	}
	snap := c.inspection.latest.Load()
	if snap == nil || !snap.state.Client || snap.state.retained || !time.Now().Before(snap.until) || len(snap.ready) == 0 {
		return nil, errListenerStream
	}
	pod := snap.ready[c.inspection.cursor.Add(1)%uint64(len(snap.ready))]
	chain, err := c.inspection.sidecar.Probe(ctx, pod.Status.PodIP, workload(pod, "istio-proxy"), t, sni, pool)
	c.mu.RLock()
	current := c.index[sni]
	c.mu.RUnlock()
	now := time.Now()
	latest := c.inspection.latest.Load()
	if latest == nil || !latest.state.Client || latest.state.retained || !now.Before(latest.until) || !latest.replicas[replica(pod)] || !now.Before(current.Until) || current.Generation != r.Generation || current.workspaceUID != r.workspaceUID {
		return nil, errVerificationDenied
	}
	switch {
	case err == nil:
		return chain, nil
	case errors.Is(err, v.ErrInvalid):
		return nil, errListenerVerification
	case errors.Is(err, v.ErrUnreachable):
		return nil, err
	case errors.Is(err, v.ErrInterrupted):
		return nil, errListenerStream
	default:
		return nil, errVerificationDenied
	}
}

func (c *controller) listenerHandshake(ctx context.Context, p *core.Pod, g Gateway, sni string, pool *x509.CertPool, root []byte) ([]*x509.Certificate, error) {
	switch c.verificationMode() {
	case "":
		return c.listenerProbe(ctx, p, sni, pool)
	case "enforce":
		return c.verifySupervisor(ctx, p, sni, pool, root)
	case "shadow":
		var wg sync.WaitGroup
		var chain []*x509.Certificate
		var err error
		wg.Go(func() { chain, err = c.verifySupervisor(ctx, p, sni, pool, root) })
		legacy, oldErr := c.listenerProbe(ctx, p, sni, pool)
		wg.Wait()
		event := "listener_shadow_match"
		switch {
		case errors.Is(err, errListenerVerification) && errors.Is(oldErr, errListenerVerification):
			event = "listener_shadow_invalid"
		case err != nil || oldErr != nil || len(chain) == 0 || len(legacy) == 0:
			event = "listener_shadow_error"
		case !chain[0].Equal(legacy[0]):
			event = "listener_shadow_mismatch"
		}
		cpotel.ServiceEvent(ctx, event, 1)
		slog.InfoContext(ctx, "Supervisor verifier comparison", "event", event, "gateway", g.Name, "pod", p.Name)
		return legacy, oldErr
	default:
		return nil, errVerificationDenied
	}
}
