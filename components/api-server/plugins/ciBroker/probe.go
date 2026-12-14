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

// AssertionRefused sends each refusal fact to every probe that takes it.
func (f FanOut) AssertionRefused(ctx context.Context, fact AssertionRefusal) {
	for _, p := range f {
		if ap, ok := p.(AssertionProbe); ok && ap != nil {
			ap.AssertionRefused(ctx, fact)
		}
	}
}

// NamespaceRights sends each self-check fact to every probe that takes it.
func (f FanOut) NamespaceRights(ctx context.Context, fact RightsFact) {
	for _, p := range f {
		if rp, ok := p.(RightsProbe); ok && rp != nil {
			rp.NamespaceRights(ctx, fact)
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

// NamespaceRightsEvent is the log event of the namespace self-check
// (PLAT-CITR-25).
const NamespaceRightsEvent = "ci_broker.namespace_rights"

// NamespaceRights writes one structured record for each self-check.
func (l LogProbe) NamespaceRights(ctx context.Context, fact RightsFact) {
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	level := slog.LevelInfo
	if fact.Result != RightsMatch {
		level = slog.LevelWarn
	}
	logger.Log(ctx, level, "CI token broker namespace self-check",
		"event", NamespaceRightsEvent, "namespace", fact.Namespace, "result", fact.Result,
		"missing", fact.Missing, "forbidden", fact.Forbidden, "incomplete", fact.Incomplete)
}

// AssertionRefusedEvent is the log event of a refused client assertion
// (PLAT-PSA-25).
const AssertionRefusedEvent = "psa.federated_assertion_refused"

// AssertionRefused writes one structured warning for each refusal fact.
func (l LogProbe) AssertionRefused(ctx context.Context, fact AssertionRefusal) {
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.WarnContext(ctx, "Keycloak refused the client assertion of a PlatformServiceAccount",
		"event", AssertionRefusedEvent, "account_id", fact.AccountID,
		"audience", fact.Audience, "error", fact.Error)
}

// MetricName is the broker decision counter (PLAT-CITR-18).
const MetricName = "hypershell_ci_token_exchange_total"

// AssertionRefusedMetricName is the refusal counter of PLAT-PSA-25.
const AssertionRefusedMetricName = "hypershell_psa_federated_assertion_refused_total"

// RightsDriftMetricName is the self-check gauge (PLAT-CITR-25).
const RightsDriftMetricName = "hypershell_ci_broker_namespace_rights_drift"

// MetricsProbe counts decisions by outcome, provider, and path only, and
// exports the self-check gauge.
type MetricsProbe struct {
	counter *prometheus.CounterVec
	drift   prometheus.Gauge
	refused *prometheus.CounterVec
}

// NewMetricsProbe registers the counter on reg.
func NewMetricsProbe(reg prometheus.Registerer) (*MetricsProbe, error) {
	counter := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: MetricName,
		Help: "CI token broker requests by outcome, requested CIProvider name, and path (PLAT-CITR-18).",
	}, []string{"outcome", "provider", "path"})
	if err := reg.Register(counter); err != nil {
		var are prometheus.AlreadyRegisteredError
		existing, ok := prometheus.Collector(nil), false
		if asAlreadyRegistered(err, &are) {
			existing = are.ExistingCollector
		}
		if counter, ok = existing.(*prometheus.CounterVec); !ok {
			return nil, err
		}
	}
	drift := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: RightsDriftMetricName,
		Help: "0 when the last CI token broker namespace self-check found a match, 1 for drift or before any check has matched (PLAT-CITR-25).",
	})
	if err := reg.Register(drift); err != nil {
		var are prometheus.AlreadyRegisteredError
		existing, ok := prometheus.Collector(nil), false
		if asAlreadyRegistered(err, &are) {
			existing = are.ExistingCollector
		}
		if drift, ok = existing.(prometheus.Gauge); !ok {
			return nil, err
		}
	}
	refused, err := registerCollector(reg, prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: AssertionRefusedMetricName,
		Help: "Client assertions of PlatformServiceAccount federated exchanges that Keycloak refused, by error code (PLAT-PSA-25).",
	}, []string{"error"}))
	if err != nil {
		return nil, err
	}
	return &MetricsProbe{counter: counter, drift: drift, refused: refused}, nil
}

// registerCollector registers c on reg, or returns the collector of the same
// type that is already registered under its name.
func registerCollector[T prometheus.Collector](reg prometheus.Registerer, c T) (T, error) {
	if err := reg.Register(c); err != nil {
		var are prometheus.AlreadyRegisteredError
		if asAlreadyRegistered(err, &are) {
			if existing, ok := are.ExistingCollector.(T); ok {
				return existing, nil
			}
		}
		return c, err
	}
	return c, nil
}

// AssertionRefused counts one refusal by its bounded error code
// (PLAT-PSA-25). The decision counter counts the same request once, as
// failed with reason keycloak_error.
func (m *MetricsProbe) AssertionRefused(_ context.Context, fact AssertionRefusal) {
	m.refused.WithLabelValues(fact.Error).Inc()
}

// RightsUnverified sets the gauge to 1 before the first self-check: the
// account path is unavailable until a check reports a match (PLAT-CITR-25),
// so an alert on drift fires when no check ever passes.
func (m *MetricsProbe) RightsUnverified() { m.drift.Set(1) }

// NamespaceRights sets the gauge; a failed review keeps its value.
func (m *MetricsProbe) NamespaceRights(_ context.Context, fact RightsFact) {
	switch fact.Result {
	case RightsMatch:
		m.drift.Set(0)
	case RightsDrift:
		m.drift.Set(1)
	}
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
