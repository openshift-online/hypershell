package apps

import (
	"context"
	"sync"
	"time"
)

// maxReadinessAge bounds the age of the last confirmation of the
// cluster-level ingress controls that a cutover may rely on.
const maxReadinessAge = 30 * time.Second

// Readiness shares the application ingress evaluation of the running
// exposure controller with the gateway reconciler. The reconciler checks it
// again immediately before each cutover mutation (OSG-SVXT-02 precondition
// 3). A nil or never-published Readiness is not ready.
type Readiness struct {
	mu     sync.RWMutex
	gate   func(ctx context.Context, now time.Time) string
	reason string
	at     time.Time
	set    bool
}

// NewReadiness returns a Readiness that reports application ingress as not
// configured until the exposure controller publishes an evaluation.
func NewReadiness() *Readiness { return &Readiness{} }

// publish records the result of one evaluation of the cluster gates and the
// cluster-level controls, and the read-only gate check to repeat on demand.
func (r *Readiness) publish(gate func(ctx context.Context, now time.Time) string, reason string, now time.Time) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gate, r.reason, r.at, r.set = gate, reason, now, true
}

// Unmet returns "" only when application ingress is configured, every
// OSG-SVCX-21 gate is met on a fresh read, and the cluster-level controls
// were confirmed within maxReadinessAge (OSG-SVCX-22, OSG-SVCX-25).
// Otherwise it returns the stable reason code of the first unmet one.
func (r *Readiness) Unmet(ctx context.Context, now time.Time) string {
	if r == nil {
		return ReasonIngressNotConfigured
	}
	r.mu.RLock()
	gate, reason, at, set := r.gate, r.reason, r.at, r.set
	r.mu.RUnlock()
	switch {
	case !set:
		return ReasonIngressNotConfigured
	case reason != "":
		return reason
	case gate == nil:
		return ReasonGatewayUnverified
	}
	// The gates are read again now; the controls must have been confirmed
	// recently, because confirming them reads every Envoy replica.
	if unmet := gate(ctx, now); unmet != "" {
		return unmet
	}
	if now.Sub(at) > maxReadinessAge {
		return ReasonClientTLSUnconfirmed
	}
	return ""
}
