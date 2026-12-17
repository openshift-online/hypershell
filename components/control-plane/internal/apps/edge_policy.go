package apps

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
)

// The local gRPC server presents the verifier workload certificate. The
// Envoy client key stays in SDS and never enters the policy protocol.
func localPublication(src *authzSource) (authzPublication, error) {
	p, err := src.publication()
	if err != nil {
		return authzPublication{}, err
	}
	p.CA = ""
	for _, file := range []string{"ca.crt", "overlap.pem"} {
		b, err := os.ReadFile(filepath.Join(appsverifier.ClientDir, file))
		if file == "overlap.pem" && (errors.Is(err, os.ErrNotExist) || (err == nil && len(b) == 0)) {
			continue
		}
		if err != nil || !x509.NewCertPool().AppendCertsFromPEM(b) {
			return authzPublication{}, errors.New("missing or invalid verifier CA")
		}
		p.CA += string(b) + "\n"
	}
	return p, nil
}

func (c *controller) edgePolicy(ns string, snap *inspection, now time.Time) appsedge.Snapshot {
	out := appsedge.Snapshot{Installation: ns, IssuedAt: now}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if snap == nil || c.inspection == nil || c.inspection.latest.Load() != snap || c.verificationMode() != "enforce" {
		return out
	}
	for host, r := range c.index {
		if !c.routeVerifiedLocked(host, now) || !c.edgeSupervisorLocked(r, now) {
			continue
		}
		proof := c.listenerChecks[c.listenerKey(r)]
		until := now.Add(4 * time.Second)
		for _, deadline := range []time.Time{r.Until, c.syncExpiry[r.Gateway.Name], snap.until, proof.verifiedAt.Add(listenerCertificateOfflineMax), c.edgeSupervisorDeadlineLocked()} {
			if deadline.Before(until) {
				until = deadline
			}
		}
		if !now.Before(until) {
			continue
		}
		entry := appsedge.Route{Host: host, Gateway: r.Gateway.GatewayNamespace, Workspace: r.Workspace, Sandbox: r.Sandbox, Service: r.Service, Version: r.Version, Generation: r.Generation, PodUID: r.PodUID, SandboxID: r.SandboxID, IP: r.IP, Public: r.Version != "" && c.public[host] == r.Version, Until: until}
		if !entry.Public {
			entry.ProxyCA = []byte(r.Gateway.InlineCA)
		}
		out.Routes = append(out.Routes, entry)
	}
	return out
}

type policyPublisher interface {
	Publish(context.Context, string, appsverifier.Workload, appsverifier.Publication) error
}

type policyDelivery struct {
	client    policyPublisher
	withdrawn map[string]bool
}

func (d *policyDelivery) send(ctx context.Context, c *controller, snap *inspection, p appsverifier.Publication) error {
	// An inspection can finish while the snapshot is being assembled. Never
	// turn a superseded read into a withdrawal of every live stream.
	if snap == nil || len(snap.ready) == 0 || !time.Now().Before(snap.until) || c.inspection.latest.Load() != snap {
		return nil
	}
	empty := len(p.Snapshot.Routes) == 0
	if empty && d.withdrawn != nil && maps.Equal(d.withdrawn, snap.replicas) {
		return nil
	}
	d.withdrawn = nil
	batch, cancel := context.WithTimeout(ctx, 1400*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	failed := make(chan error, len(snap.ready))
	for _, pod := range snap.ready {
		wg.Go(func() {
			if err := d.client.Publish(batch, pod.Status.PodIP, workload(pod, "istio-proxy"), p); err != nil {
				failed <- err
			}
		})
	}
	wg.Wait()
	close(failed)
	if err := <-failed; err != nil {
		return err
	}
	if empty {
		d.withdrawn = maps.Clone(snap.replicas)
	}
	c.acknowledgePolicy(snap, p.Snapshot)
	return nil
}

// One bounded, non-overlapping batch per installation, independent of
// request and gateway count. Failure to renew never extends a deadline.
func (c *controller) publishPolicies(ctx context.Context, ns string, src *authzSource) {
	delivery := policyDelivery{client: appsverifier.NewClient(ns)}
	var warnAfter time.Time
	for ctx.Err() == nil {
		started := time.Now()
		snap := c.inspection.latest.Load()
		if snap != nil && started.Before(snap.until) {
			material, err := src.publication()
			if err == nil {
				err = delivery.send(ctx, c, snap, appsverifier.Publication{Snapshot: c.edgePolicy(ns, snap, started), ClientCert: material.ClientCert})
			}
			if err != nil && started.After(warnAfter) {
				slog.WarnContext(ctx, "Application policy renewal failed", "error", err)
				warnAfter = started.Add(30 * time.Second)
			}
		}
		// Limit change-driven bursts, even when the informer queue is saturated.
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(started.Add(jitterDelay(1600 * time.Millisecond)))):
		case <-c.edgeChanged:
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Until(started.Add(500 * time.Millisecond))):
			}
		}
	}
}

// Inventory reports the last mode accepted by every current replica. Never
// acknowledge a switch on publication intent or on a partial delivery.
func (c *controller) appliedPublicLocked(r route) bool {
	if c.edgeApplied == nil {
		return c.public[r.Host] == r.Version
	}
	return r.Generation != "" && c.edgeApplied[r.Host] == r.Generation
}

func (c *controller) acknowledgePolicy(snap *inspection, p appsedge.Snapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if snap != c.inspection.latest.Load() || !now.Before(snap.until) {
		return
	}
	for host, gen := range c.edgeApplied {
		if c.index[host].Generation != gen {
			delete(c.edgeApplied, host)
		}
	}
	for _, v := range p.Routes {
		r, ok := c.index[v.Host]
		if !ok || v.Generation != r.Generation || !now.Before(v.Until) || c.appliedPublicLocked(r) == v.Public {
			continue
		}
		if v.Public {
			c.edgeApplied[v.Host] = r.Generation
		} else {
			delete(c.edgeApplied, v.Host)
		}
		if ev := c.pending[r.Gateway.Name]; ev != nil {
			notify(ev.inventory)
		}
	}
}
