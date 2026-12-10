package ciBroker

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
)

// FanOut sends each decision fact to every probe (UIS-OBS-03).
type FanOut []Probe

// Decision implements Probe.
func (f FanOut) Decision(ctx context.Context, fact Fact) {
	for _, p := range f {
		if p != nil {
			p.Decision(ctx, fact)
		}
	}
}

// LogProbe writes each decision fact as one structured log record. A fact
// has no token field, so no token can reach the log (PLAT-CITR-18).
type LogProbe struct{ Logger *slog.Logger }

// Decision implements Probe.
func (l LogProbe) Decision(ctx context.Context, fact Fact) {
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	attrs := []any{"outcome", fact.Outcome, "path", fact.Path}
	optional := []struct{ key, value string }{
		{"provider", fact.Provider}, {"repository", fact.Repository},
		{"audience_kind", fact.AudienceKind}, {"gateway_id", fact.GatewayID},
		{"matched_kind", fact.MatchedKind}, {"matched_id", fact.MatchedID},
		{"reason", fact.Reason},
	}
	for _, kv := range optional {
		if kv.value != "" {
			attrs = append(attrs, kv.key, kv.value)
		}
	}
	logger.InfoContext(ctx, "CI token broker decision", attrs...)
}

// MetricName is the broker decision counter (PLAT-CITR-18).
const MetricName = "hypershell_ci_token_exchange_total"

// MetricsProbe counts decisions by outcome, provider, and path only.
type MetricsProbe struct{ counter *prometheus.CounterVec }

// NewMetricsProbe registers the counter on reg.
func NewMetricsProbe(reg prometheus.Registerer) (*MetricsProbe, error) {
	counter := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: MetricName,
		Help: "CI token broker requests by outcome, requested CIProvider name, and path (PLAT-CITR-18).",
	}, []string{"outcome", "provider", "path"})
	if err := reg.Register(counter); err != nil {
		var are prometheus.AlreadyRegisteredError
		if ok := asAlreadyRegistered(err, &are); ok {
			if existing, ok := are.ExistingCollector.(*prometheus.CounterVec); ok {
				return &MetricsProbe{counter: existing}, nil
			}
		}
		return nil, err
	}
	return &MetricsProbe{counter: counter}, nil
}

func asAlreadyRegistered(err error, target *prometheus.AlreadyRegisteredError) bool {
	are, ok := err.(prometheus.AlreadyRegisteredError)
	if ok {
		*target = are
	}
	return ok
}

// Decision implements Probe. The endpoint has no authentication, so the
// provider label carries the requested name only when it names an existing
// CIProvider; an unknown name counts with an empty label. Otherwise any
// caller could create unbounded metric series.
func (m *MetricsProbe) Decision(_ context.Context, fact Fact) {
	provider := ""
	if fact.ProviderKnown {
		provider = fact.Provider
	}
	m.counter.WithLabelValues(fact.Outcome, provider, fact.Path).Inc()
}
