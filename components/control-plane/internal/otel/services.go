package otel

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// ServiceEvent accepts only fixed event names. Gateway identifiers, user
// data, service hosts, errors and callback URLs never become metric labels.
func ServiceEvent(ctx context.Context, event string, count int64) {
	if count <= 0 || serviceEvents == nil {
		return
	}
	switch event {
	case "listener_shadow_invalid", "listener_shadow_match", "listener_shadow_error", "listener_shadow_mismatch", "envoy_shadow_match", "envoy_shadow_error", "envoy_shadow_mismatch",
		"callback_update", "preparation_error", "workspace_error", "discovery_error", "auth_failure", "authorization_rejected", "supervisor_tls_failure",
		"callback_error", "withdrawal", "reload_failed", "certificate_reloaded", "route_error", "inspection_interrupted", "inventory_error":
		serviceEvents.Add(ctx, count, metric.WithAttributes(attribute.String("event", event)))
	}
}
