package prober

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Result is the classification of a single probe (OBS-PRB-07): every probe is
// classified exactly once, as success or failure. A journey probe (OBS-PRB-13)
// can also be skipped.
type Result string

const (
	// ResultSuccess labels a good probe.
	ResultSuccess Result = "success"
	// ResultFailure labels a failed probe.
	ResultFailure Result = "failure"
	// ResultSkipped labels a journey probe whose canary gateway was deleted
	// after the prober listed it (OBS-PRB-13). Only journey probes use it.
	ResultSkipped Result = "skipped"
)

// journeyDurationBuckets are the journey duration histogram buckets, in
// seconds (OBS-PRB-13).
var journeyDurationBuckets = []float64{0.1, 0.25, 0.5, 1, 2, 5, 10}

// Metrics holds the Prometheus series the prober exports (OBS-PRB-07, OBS-PRB-12).
// Each counter is incremented exactly once per completed probe and a success is
// never synthesized when a probe did not complete.
type Metrics struct {
	registry *prometheus.Registry

	gatewayHealth *prometheus.CounterVec
	apiRead       *prometheus.CounterVec
	apiAuth       *prometheus.CounterVec

	// TLS posture (OBS-PRB-12).
	tlsHandshake   *prometheus.CounterVec
	tlsQuantumSafe *prometheus.GaugeVec
	tlsInfo        *prometheus.GaugeVec

	// Journey probes (OBS-PRB-13).
	journeyTotal    *prometheus.CounterVec
	journeyDuration *prometheus.HistogramVec
}

// NewMetrics builds the prober counters in a private registry so the metrics
// endpoint serves only the prober's own series (OBS-PRB-07).
//
// The gateway health counter carries one series per gateway, keyed by gateway_id
// and managed_cluster, so the downstream worst-gateways panel can rank
// individual gateways. The gateway_id label is the bounded exception to
// API-OBS-06 that OBS-PRB-07 permits: its cardinality is bounded by the
// eligible-gateway count, and no per-probe identifier or route address is added.
func NewMetrics() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		gatewayHealth: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hypershell_probe_gateway_health_total",
			Help: "Count of gateway health probes (OBS-PRB-03), by gateway, managed cluster, and result.",
		}, []string{"gateway_id", "managed_cluster", "result"}),
		apiRead: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hypershell_probe_api_read_total",
			Help: "Count of API availability probes (OBS-PRB-04), by production instance and result.",
		}, []string{"instance", "result"}),
		apiAuth: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "hypershell_probe_api_auth_total",
			Help: "Count of API authentication probes (OBS-PRB-05), by production instance and result.",
		}, []string{"instance", "result"}),
	}
	m.tlsHandshake = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hypershell_probe_tls_handshake_total",
		Help: "Count of TLS posture handshakes (OBS-PRB-12), by target kind, target, and result.",
	}, []string{"kind", "target", "result"})
	m.tlsQuantumSafe = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "hypershell_probe_tls_quantum_safe",
		Help: "1 when the last TLS posture handshake (OBS-PRB-12) negotiated an ML-KEM key exchange, 0 when it negotiated a classical one. Absent after a failed handshake.",
	}, []string{"kind", "target"})
	m.tlsInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "hypershell_probe_tls_info",
		Help: "Always 1. Labels describe what the last TLS posture handshake (OBS-PRB-12) negotiated: TLS version, key-exchange group, and leaf certificate key.",
	}, []string{"kind", "target", "tls_version", "key_exchange", "cert_key"})
	// The journey counter carries gateway_id under the same bounded exception as
	// the gateway health counter (OBS-PRB-07): each ManagedCluster has at most one
	// canary gateway, so its cardinality is bounded by the ManagedCluster count.
	m.journeyTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hypershell_probe_journey_total",
		Help: "Count of journey probes (OBS-PRB-13), by journey, result, managed cluster, and canary gateway.",
	}, []string{"journey", "result", "managed_cluster", "gateway_id"})
	m.journeyDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "hypershell_probe_journey_duration_seconds",
		Help:    "Duration of journey probe requests (OBS-PRB-13) that were sent and classified success or failure, by journey and managed cluster.",
		Buckets: journeyDurationBuckets,
	}, []string{"journey", "managed_cluster"})
	m.registry.MustRegister(m.gatewayHealth, m.apiRead, m.apiAuth, m.tlsHandshake, m.tlsQuantumSafe, m.tlsInfo, m.journeyTotal, m.journeyDuration)
	return m
}

// RecordGatewayHealth increments the per-gateway health counter once (OBS-PRB-03,
// OBS-PRB-07.01).
func (m *Metrics) RecordGatewayHealth(gatewayID, managedCluster string, result Result) {
	m.gatewayHealth.WithLabelValues(gatewayID, managedCluster, string(result)).Inc()
}

// DeleteGatewaySeries removes every gateway health series for a gateway that is no
// longer eligible, so the gateway_id cardinality stays bounded by the current
// eligible-gateway count (fleet size) rather than growing with cumulative churn
// over the prober's uptime (OBS-PRB-07, the bounded-cardinality exception to
// API-OBS-06). Counter resets from this deletion are handled correctly by rate().
func (m *Metrics) DeleteGatewaySeries(gatewayID string) {
	m.gatewayHealth.DeletePartialMatch(prometheus.Labels{"gateway_id": gatewayID})
}

// RecordAPIRead increments the API availability counter once (OBS-PRB-04).
func (m *Metrics) RecordAPIRead(instance string, result Result) {
	m.apiRead.WithLabelValues(instance, string(result)).Inc()
}

// RecordAPIAuth increments the API authentication counter once (OBS-PRB-05).
func (m *Metrics) RecordAPIAuth(instance string, result Result) {
	m.apiAuth.WithLabelValues(instance, string(result)).Inc()
}

// RecordJourney increments the journey counter once for one journey probe
// (OBS-PRB-13).
func (m *Metrics) RecordJourney(journey, managedCluster, gatewayID string, result Result) {
	m.journeyTotal.WithLabelValues(journey, string(result), managedCluster, gatewayID).Inc()
}

// ObserveJourneyDuration records the duration of one journey request that was
// sent and classified success or failure (OBS-PRB-13).
func (m *Metrics) ObserveJourneyDuration(journey, managedCluster string, d time.Duration) {
	m.journeyDuration.WithLabelValues(journey, managedCluster).Observe(d.Seconds())
}

// DeleteJourneyCanarySeries removes every journey counter series of a gateway
// and ManagedCluster pair that is no longer a canary, so the series count stays
// bounded by the ManagedCluster count (OBS-PRB-13.03). Matching the pair also
// removes the old series when a canary's ManagedCluster is renamed.
func (m *Metrics) DeleteJourneyCanarySeries(gatewayID, managedCluster string) {
	m.journeyTotal.DeletePartialMatch(prometheus.Labels{"gateway_id": gatewayID, "managed_cluster": managedCluster})
}

// DeleteJourneyClusterSeries removes the journey duration series of a managed
// cluster that no longer has a canary gateway, so a removed ManagedCluster does
// not leave stale histogram series behind (OBS-PRB-07).
func (m *Metrics) DeleteJourneyClusterSeries(managedCluster string) {
	m.journeyDuration.DeletePartialMatch(prometheus.Labels{"managed_cluster": managedCluster})
}

// RecordTLSPosture records one successful TLS posture handshake (OBS-PRB-12).
// It replaces the target's info series so only the current negotiation is
// exported.
func (m *Metrics) RecordTLSPosture(kind, target string, posture TLSPosture) {
	m.tlsHandshake.WithLabelValues(kind, target, string(ResultSuccess)).Inc()
	m.tlsInfo.DeletePartialMatch(prometheus.Labels{"kind": kind, "target": target})
	m.tlsInfo.WithLabelValues(kind, target, posture.Version, posture.KeyExchange, posture.CertKey).Set(1)
	safe := 0.0
	if posture.QuantumSafe {
		safe = 1
	}
	m.tlsQuantumSafe.WithLabelValues(kind, target).Set(safe)
}

// RecordTLSFailure records one failed TLS posture handshake (OBS-PRB-12). It
// removes the target's posture series, so a stale "quantum safe" value never
// outlives a failed measurement.
func (m *Metrics) RecordTLSFailure(kind, target string) {
	m.tlsHandshake.WithLabelValues(kind, target, string(ResultFailure)).Inc()
	m.deleteTLSPosture(kind, target)
}

// DeleteTLSTarget removes every TLS posture series for a target that is no
// longer measured, so cardinality stays bounded (OBS-PRB-07, OBS-PRB-12).
func (m *Metrics) DeleteTLSTarget(kind, target string) {
	labels := prometheus.Labels{"kind": kind, "target": target}
	m.tlsHandshake.DeletePartialMatch(labels)
	m.deleteTLSPosture(kind, target)
}

func (m *Metrics) deleteTLSPosture(kind, target string) {
	labels := prometheus.Labels{"kind": kind, "target": target}
	m.tlsInfo.DeletePartialMatch(labels)
	m.tlsQuantumSafe.DeletePartialMatch(labels)
}

// Handler serves the prober counters in Prometheus exposition format
// (OBS-PRB-07.02).
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// Serve runs the metrics HTTP server until ctx is cancelled (OBS-PRB-07). The
// endpoint is the prober's readiness and liveness surface too (OBS-PRB-11): it
// answers as soon as the process is up, independent of the clusters it measures
// (OBS-PRB-01).
func (m *Metrics) Serve(ctx context.Context, addr, path string) error {
	mux := http.NewServeMux()
	mux.Handle(path, m.Handler())
	// A liveness/readiness endpoint that does not depend on any measured target,
	// so a total outage of a measured cluster never fails the prober's own probes
	// (OBS-PRB-01). Skip it when the operator pointed the metrics path at the same
	// route, since a duplicate ServeMux registration would panic the prober; the
	// metrics handler then doubles as the health surface.
	if path != "/healthz" {
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		})
	}

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.InfoContext(ctx, "Prober metrics endpoint listening", "addr", addr, "path", path)
		errCh <- server.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
