package apps

import (
	"context"
	"time"

	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// discoveryHealth belongs to a fleet child and is guarded by controller.mu.
// Keep preparation and transport failures independent so a successful
// periodic prepare does not hide a failing watch.
type discoveryHealth struct {
	last         time.Time
	preparation  string
	disconnected bool
	restartPhase string
	restartSince time.Time
}

func (c *controller) healthLocked(name string) *discoveryHealth {
	if c.health == nil {
		c.health = make(map[string]*discoveryHealth)
	}
	if c.health[name] == nil {
		c.health[name] = &discoveryHealth{}
	}
	return c.health[name]
}

func (c *controller) prepared(name, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if h := c.healthLocked(name); h.preparation != reason {
		h.preparation = reason
		c.inventoryChangedLocked(name)
	}
}

func (c *controller) restartPhase(name, phase string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.healthLocked(name)
	if phase != h.restartPhase {
		h.restartPhase, h.restartSince = phase, now
	}
}

// Aggregate per process. Report zero on recovery and never assign a label
// from a gateway, a supervisor, or a caller-provided value.
func (c *controller) serviceLevels(now time.Time) map[string]int64 {
	levels := map[string]int64{
		"discovery_age_seconds":   0,
		"disconnected":            0,
		"preparation_failed":      0,
		"desired":                 0,
		"served":                  0,
		"public_desired":          0,
		"public_served":           0,
		"proxies":                 0,
		"listener_expiry_seconds": -1,
		"listener_renewed":        0,
		"restart_age_seconds":     0,
		"restarting":              0,
		"starting":                0,
		"verifying":               0,
		"queued":                  0,
		"ingress_blocked":         0,
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.clusterChecked && c.clusterReason != "" {
		levels["ingress_blocked"] = 1
	}
	levels["proxies"] = int64(len(c.proxies))
	for name, h := range c.health {
		switch h.restartPhase {
		case "restarting", "starting", "verifying", "queued":
			levels[h.restartPhase]++
			levels["restart_age_seconds"] = max(levels["restart_age_seconds"], int64(now.Sub(h.restartSince)/time.Second))
		}
		if !c.enabled[name] {
			continue
		}
		if h.preparation != "" {
			levels["preparation_failed"]++
		}
		if h.disconnected {
			levels["disconnected"]++
		}
		if !h.last.IsZero() {
			levels["discovery_age_seconds"] = max(levels["discovery_age_seconds"], int64(now.Sub(h.last)/time.Second))
		}
	}
	for name, rs := range c.views {
		if !c.enabled[name] {
			continue
		}
		for _, r := range rs {
			if !now.Before(r.Until) {
				continue
			}
			levels["desired"]++
			served := c.served[r.Host] && c.servedBy[r.Host] == name
			if served {
				levels["served"]++
			}
			if c.public[r.Host] == r.Version && r.Version != "" {
				levels["public_desired"]++
				if served {
					levels["public_served"]++
				}
			}
		}
	}
	for _, v := range c.listenerChecks {
		if v.state == listenerRenewed {
			levels["listener_renewed"]++
		}
		if len(v.chain) == 0 {
			continue
		}
		remain := max(int64(0), int64(v.chain[0].NotAfter.Sub(now)/time.Second))
		if levels["listener_expiry_seconds"] < 0 || remain < levels["listener_expiry_seconds"] {
			levels["listener_expiry_seconds"] = remain
		}
	}
	return levels
}

func (c *controller) reportServiceLevels(ctx context.Context) {
	gauge, err := otel.Meter(cpotel.TracerName).Int64Gauge("sandbox.service.state", metric.WithDescription("Cluster-local exposure counts and ages by signal"))
	if err != nil {
		return
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		for signal, value := range c.serviceLevels(time.Now()) {
			gauge.Record(ctx, value, metric.WithAttributes(attribute.String("signal", signal)))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
