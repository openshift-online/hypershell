package appsverifier

import (
	"context"
	"sync/atomic"
)

// ServiceCounts is the complete telemetry payload. No request material,
// caller-selected names, hosts or identity attributes cross this boundary.
type ServiceCounts struct {
	AuthFailure           int64
	AuthorizationRejected int64
}

type serviceCounters struct {
	authFailure, authorizationRejected atomic.Int64
	// Protected by localAuth.mu. Keep the last report until a later policy
	// acknowledges it. A lost publication response must not lose its counts.
	receipt int64
	pending ServiceCounts
}

func (c *serviceCounters) record(_ context.Context, name string, n int64) {
	if n <= 0 {
		return
	}
	switch name {
	case "auth_failure":
		c.authFailure.Add(n)
	case "authorization_rejected":
		c.authorizationRejected.Add(n)
	}
}

func (c *serviceCounters) report(receipt int64) ServiceCounts {
	if receipt != c.receipt {
		c.pending = ServiceCounts{}
		c.receipt = receipt
	}
	c.pending.AuthFailure += c.authFailure.Swap(0)
	c.pending.AuthorizationRejected += c.authorizationRejected.Swap(0)
	return c.pending
}
