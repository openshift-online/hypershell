package apps

import (
	"context"
	"testing"
	"time"
)

// Verifies: OSG-SVXT-02.02
func TestReadinessRechecksTheReplacementPath(t *testing.T) {
	now := time.Now()
	met := func(context.Context, time.Time) string { return "" }
	lost := func(context.Context, time.Time) string { return ReasonGatewayNotProgrammed }
	var none *Readiness
	if got := none.Unmet(t.Context(), now); got != ReasonIngressNotConfigured {
		t.Fatalf("nil readiness: %q", got)
	}
	r := NewReadiness()
	if got := r.Unmet(t.Context(), now); got != ReasonIngressNotConfigured {
		t.Fatalf("unpublished readiness: %q", got)
	}
	r.publish(nil, ReasonTLSNotApproved, now)
	if got := r.Unmet(t.Context(), now); got != ReasonTLSNotApproved {
		t.Fatalf("unmet configuration gate: %q", got)
	}
	r.publish(met, "", now)
	if got := r.Unmet(t.Context(), now.Add(time.Second)); got != "" {
		t.Fatalf("ready path: %q", got)
	}
	// The gates are read again on each check, so a Gateway lost since the
	// last evaluation is reported at once.
	r.publish(lost, "", now)
	if got := r.Unmet(t.Context(), now); got != ReasonGatewayNotProgrammed {
		t.Fatalf("lost gateway: %q", got)
	}
	// A stale confirmation of the cluster-level controls is not enough.
	r.publish(met, "", now)
	if got := r.Unmet(t.Context(), now.Add(maxReadinessAge+time.Second)); got != ReasonClientTLSUnconfirmed {
		t.Fatalf("stale controls: %q", got)
	}
}
