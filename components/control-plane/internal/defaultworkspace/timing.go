package defaultworkspace

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// notReached marks a hop that the call did not reach.
const notReached = int64(-1)

// callTiming records how long each hop of one access-facade call takes:
// finding the gateway bootstrap admin (a Kubernetes Secret read and a
// Keycloak client lookup), getting its access token, and the gateway call. The
// control plane logs the hops at INFO in one line when the call ends, so the
// logs show which hop is slow (GTW-ACC-18). It records no token, secret,
// subject, or other identity data.
type callTiming struct {
	call        string
	gatewayID   string
	started     time.Time
	budgetLeft  int64
	adminMs     int64
	tokenMs     int64
	tokenCached bool
	gatewayMs   int64
}

func startCallTiming(ctx context.Context, call, gatewayID string) *callTiming {
	timing := &callTiming{
		call: call, gatewayID: gatewayID, started: time.Now(),
		budgetLeft: notReached, adminMs: notReached, tokenMs: notReached, gatewayMs: notReached,
	}
	if deadline, ok := ctx.Deadline(); ok {
		timing.budgetLeft = deadline.Sub(timing.started).Milliseconds()
	}
	return timing
}

// since returns the milliseconds since start. It is safe on a nil timing.
func (t *callTiming) since(start time.Time) int64 {
	if t == nil {
		return notReached
	}
	return time.Since(start).Milliseconds()
}

func (t *callTiming) recordAdmin(start time.Time) {
	if t != nil {
		t.adminMs = t.since(start)
	}
}

func (t *callTiming) recordToken(start time.Time, cached bool) {
	if t != nil {
		t.tokenMs = t.since(start)
		t.tokenCached = cached
	}
}

func (t *callTiming) recordGateway(start time.Time) {
	if t != nil {
		t.gatewayMs = t.since(start)
	}
}

// log writes the hop durations of the call. err is the result of the call.
func (t *callTiming) log(ctx context.Context, err error) {
	if t == nil {
		return
	}
	outcome := "ok"
	reason := ""
	switch {
	case err == nil:
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		outcome = "deadline_exceeded"
	case errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled):
		outcome = "canceled"
	default:
		outcome = "error"
	}
	// A call that its deadline or its caller ended has no failure reason of
	// its own: the reason of the error would only say which hop it ended in.
	var bootstrapErr *BootstrapError
	if outcome == "error" && errors.As(err, &bootstrapErr) {
		reason = string(bootstrapErr.Reason)
	}
	slog.InfoContext(ctx, "Default-workspace gateway call",
		"call", t.call, "gateway_id", t.gatewayID,
		"total_ms", time.Since(t.started).Milliseconds(), "budget_left_ms", t.budgetLeft,
		"admin_ms", t.adminMs, "token_ms", t.tokenMs, "token_cached", t.tokenCached,
		"gateway_ms", t.gatewayMs, "outcome", outcome, "reason", reason)
}
