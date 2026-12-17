package otel

import (
	"context"
	"reflect"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func testMetricsReader(t *testing.T) *sdkmetric.ManualReader {
	t.Helper()
	previousProvider := otel.GetMeterProvider()
	previousReconcileDuration := reconcileDuration
	previousReconcileQueueDepth := reconcileQueueDepth
	previousReconcileQueueWaitDuration := reconcileQueueWaitDuration
	previousGatewaySandboxOrphaned := gatewaySandboxOrphaned
	previousGatewaySandboxExpiring := gatewaySandboxExpiring
	previousGatewaySandboxIdle := gatewaySandboxIdle
	previousGatewaySandboxTotal := gatewaySandboxTotal
	previousGatewaySandboxReady := gatewaySandboxReady
	previousGatewaySandboxReadySourceAvailable := gatewaySandboxReadySourceAvailable
	previousGatewaySandboxLifetime := gatewaySandboxLifetime
	previousGatewayCertificateValid := gatewayCertificateValid
	previousGatewayCertificateExpired := gatewayCertificateExpired
	previousGatewayCertificateUnavailable := gatewayCertificateUnavailable
	previousGatewayCertificateDaysToExpiryMin := gatewayCertificateDaysToExpiryMin
	previousGatewayCertificateSourceAvailable := gatewayCertificateSourceAvailable
	previousOIDCObserved := oidcClientObservedTimestamp
	previousOIDCSuccess := oidcClientSuccessTimestamp
	previousOIDCClientSynced := oidcClientSynced
	previousOIDCClientExpected := oidcClientExpected
	previousOIDCClientKeycloakConnected := oidcClientKeycloakConnected
	previousReconcileErrors := reconcileErrors
	previousReconciliationFailures := reconciliationFailures
	previousReconciliationRetries := reconciliationRetries
	previousReconciliationLag := reconciliationLag
	previousOldestUnconvergedGenerationAge := oldestUnconvergedGenerationAge
	previousStaleResourceStatusCount := staleResourceStatusCount
	previousReconciliationResourcesTotal := reconciliationResourcesTotal
	previousWatchReconnects := watchReconnects
	previousReconcileOutcomes := reconcileOutcomes
	previousReconcileFailed := reconcileFailed
	previousCapabilityInfo := capabilityInfo
	previousControlPlaneInfo := controlPlaneInfo
	previousServiceEvents := serviceEvents
	previousForgeReadFailures := forgeReadFailures

	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	otel.SetMeterProvider(provider)
	reconcileDuration = nil
	reconcileQueueDepth = nil
	reconcileQueueWaitDuration = nil
	gatewaySandboxOrphaned = nil
	gatewaySandboxExpiring = nil
	gatewaySandboxIdle = nil
	gatewaySandboxTotal = nil
	gatewaySandboxReady = nil
	gatewaySandboxReadySourceAvailable = nil
	gatewaySandboxLifetime = nil
	gatewayCertificateValid = nil
	gatewayCertificateExpired = nil
	gatewayCertificateUnavailable = nil
	gatewayCertificateDaysToExpiryMin = nil
	gatewayCertificateSourceAvailable = nil
	oidcClientObservedTimestamp = nil
	oidcClientSuccessTimestamp = nil
	oidcClientSynced = nil
	oidcClientExpected = nil
	oidcClientKeycloakConnected = nil
	reconcileErrors = nil
	reconciliationFailures = nil
	reconciliationRetries = nil
	reconciliationLag = nil
	oldestUnconvergedGenerationAge = nil
	staleResourceStatusCount = nil
	reconciliationResourcesTotal = nil
	gatewayPopulations.Lock()
	gatewayPopulations.byCluster = make(map[string]map[string]bool)
	gatewayPopulations.unconvergedSince = make(map[string]map[string]time.Time)
	gatewayPopulations.seeded = make(map[string]bool)
	gatewayPopulations.seeding = make(map[string]bool)
	gatewayPopulations.pending = make(map[string]map[string]*bool)
	gatewayPopulations.Unlock()
	reconciliationLagStamps.Lock()
	reconciliationLagStamps.byKey = make(map[string]*generationStamp)
	reconciliationLagStamps.Unlock()
	watchReconnects = nil
	reconcileOutcomes = nil
	reconcileFailed = nil
	capabilityInfo = nil
	controlPlaneInfo = nil
	forgeReadFailures = nil
	t.Cleanup(func() {
		otel.SetMeterProvider(previousProvider)
		reconcileDuration = previousReconcileDuration
		reconcileQueueDepth = previousReconcileQueueDepth
		reconcileQueueWaitDuration = previousReconcileQueueWaitDuration
		gatewaySandboxOrphaned = previousGatewaySandboxOrphaned
		gatewaySandboxExpiring = previousGatewaySandboxExpiring
		gatewaySandboxIdle = previousGatewaySandboxIdle
		gatewaySandboxTotal = previousGatewaySandboxTotal
		gatewaySandboxReady = previousGatewaySandboxReady
		gatewaySandboxReadySourceAvailable = previousGatewaySandboxReadySourceAvailable
		gatewaySandboxLifetime = previousGatewaySandboxLifetime
		gatewayCertificateValid = previousGatewayCertificateValid
		gatewayCertificateExpired = previousGatewayCertificateExpired
		gatewayCertificateUnavailable = previousGatewayCertificateUnavailable
		gatewayCertificateDaysToExpiryMin = previousGatewayCertificateDaysToExpiryMin
		gatewayCertificateSourceAvailable = previousGatewayCertificateSourceAvailable
		oidcClientObservedTimestamp = previousOIDCObserved
		oidcClientSuccessTimestamp = previousOIDCSuccess
		oidcClientSynced = previousOIDCClientSynced
		oidcClientExpected = previousOIDCClientExpected
		oidcClientKeycloakConnected = previousOIDCClientKeycloakConnected
		reconcileErrors = previousReconcileErrors
		reconciliationFailures = previousReconciliationFailures
		reconciliationRetries = previousReconciliationRetries
		reconciliationLag = previousReconciliationLag
		oldestUnconvergedGenerationAge = previousOldestUnconvergedGenerationAge
		staleResourceStatusCount = previousStaleResourceStatusCount
		reconciliationResourcesTotal = previousReconciliationResourcesTotal
		watchReconnects = previousWatchReconnects
		reconcileOutcomes = previousReconcileOutcomes
		reconcileFailed = previousReconcileFailed
		capabilityInfo = previousCapabilityInfo
		controlPlaneInfo = previousControlPlaneInfo
		serviceEvents = previousServiceEvents
		forgeReadFailures = previousForgeReadFailures
		_ = provider.Shutdown(context.Background())
	})

	if err := registerMetrics(); err != nil {
		t.Fatalf("registerMetrics() returned an error: %v", err)
	}
	return reader
}

func TestReconciliationMetrics(t *testing.T) {
	reader := testMetricsReader(t)
	RecordReconcileError(context.Background(), "Gateway")
	RecordReconciliationRetry(context.Background(), "Gateway", ReasonK8sConflict)
	NoteGenerationObserved("Gateway", "lag-one", 1)
	RecordReconciliationLagForStart(context.Background(), "Gateway", "lag-one", 1)
	observed := int64(0)
	ReplaceGatewayPopulation(context.Background(), "cluster-a", []GatewayPopulationState{{ResourceID: "one", Generation: 1, ObservedGeneration: &observed}})
	SetResourceStatusStale(context.Background(), "cluster-a", "Gateway", "one", true)
	SetResourceStatusStale(context.Background(), "cluster-a", "Gateway", "one", true)
	SetResourceStatusStale(context.Background(), "cluster-a", "Gateway", "two", true)
	SetResourceStatusStale(context.Background(), "cluster-a", "Gateway", "one", false)

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &collected); err != nil {
		t.Fatalf("Collect() returned an error: %v", err)
	}
	for _, scope := range collected.ScopeMetrics {
		for _, got := range scope.Metrics {
			switch got.Name {
			case "hypershell.reconciliation.failures":
				if _, ok := got.Data.(metricdata.Sum[int64]); !ok {
					t.Fatalf("failures type = %T", got.Data)
				}
			case "hypershell.reconciliation.retries":
				if _, ok := got.Data.(metricdata.Sum[int64]); !ok {
					t.Fatalf("retries type = %T", got.Data)
				}
			case "hypershell.reconciliation.lag":
				h := got.Data.(metricdata.Histogram[float64])
				want := []float64{0.001, 0.01, 0.1, 1, 5, 10, 30, 60, 300}
				if !reflect.DeepEqual(h.DataPoints[0].Bounds, want) {
					t.Fatalf("lag bounds = %v", h.DataPoints[0].Bounds)
				}
			case "hypershell.stale.resource.status.count":
				g := got.Data.(metricdata.Gauge[int64])
				found := false
				for _, point := range g.DataPoints {
					v, ok := point.Attributes.Value(attribute.Key("hypershell.cluster_id"))
					if ok && v.AsString() == "cluster-a" {
						found = true
						if point.Value != 1 {
							t.Fatalf("stale gauge = %d, want 1", point.Value)
						}
					}
				}
				if !found {
					t.Fatal("stale cluster label was not exported")
				}
			}
		}
	}
}

func TestRecordManagedClusterHealth(t *testing.T) {
	// OBS-CPL-12.01: the overall rollup and per-check conditions export as bounded
	// gauges labeled only by managed_cluster (and, per check, the bounded check
	// name); no raw identifier or message is a label.
	reader := testMetricsReader(t)
	RecordManagedClusterHealth(t.Context(), "mc1", 0, map[string]int64{
		"oidc-issuer-reachable": 0,
		"images-pullable":       1,
	})

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &collected); err != nil {
		t.Fatal(err)
	}

	var sawOverall bool
	checkStates := map[string]int64{}
	for _, scope := range collected.ScopeMetrics {
		for _, item := range scope.Metrics {
			switch item.Name {
			case "hypershell.managed_cluster.health":
				gauge := item.Data.(metricdata.Gauge[int64])
				if len(gauge.DataPoints) != 1 {
					t.Fatalf("overall gauge points = %d, want 1", len(gauge.DataPoints))
				}
				dp := gauge.DataPoints[0]
				if dp.Value != 0 {
					t.Fatalf("overall = %d, want 0 (failing)", dp.Value)
				}
				if dp.Attributes.Len() != 1 {
					t.Fatalf("overall attributes = %v, want only managed_cluster", dp.Attributes)
				}
				assertAttribute(t, dp.Attributes, "managed_cluster", "mc1")
				sawOverall = true
			case "hypershell.managed_cluster.health.check":
				gauge := item.Data.(metricdata.Gauge[int64])
				for _, dp := range gauge.DataPoints {
					if dp.Attributes.Len() != 2 {
						t.Fatalf("per-check attributes = %v, want managed_cluster and check", dp.Attributes)
					}
					assertAttribute(t, dp.Attributes, "managed_cluster", "mc1")
					checkStates[attributeString(t, dp.Attributes, "check")] = dp.Value
				}
			}
		}
	}
	if !sawOverall {
		t.Fatalf("overall health gauge not exported")
	}
	if checkStates["oidc-issuer-reachable"] != 0 || checkStates["images-pullable"] != 1 {
		t.Fatalf("per-check states = %v", checkStates)
	}
}

func TestRecordManagedClusterHealthSkipsEmptyClusterName(t *testing.T) {
	// OBS-CPL-12.02: no gauges when the managed-cluster name is empty.
	reader := testMetricsReader(t)
	RecordManagedClusterHealth(t.Context(), "", 2, map[string]int64{"images-pullable": 1})

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &collected); err != nil {
		t.Fatal(err)
	}
	for _, scope := range collected.ScopeMetrics {
		for _, item := range scope.Metrics {
			if item.Name == "hypershell.managed_cluster.health" || item.Name == "hypershell.managed_cluster.health.check" {
				t.Fatalf("health gauge %q exported for an empty cluster name", item.Name)
			}
		}
	}
}

func attributeString(t *testing.T, set attribute.Set, key string) string {
	t.Helper()
	v, ok := set.Value(attribute.Key(key))
	if !ok {
		t.Fatalf("missing attribute %q on %v", key, set)
	}
	return v.AsString()
}

func assertAttribute(t *testing.T, set attribute.Set, key, want string) {
	t.Helper()
	if got := attributeString(t, set, key); got != want {
		t.Fatalf("attribute %q = %q, want %q", key, got, want)
	}
}

// The broker-only exchange gauge has one series per CIProvider name, 1 when
// the check passes and 0 otherwise, and a deleted provider loses its series.
// Verifies: PLAT-CITR-21.06
func TestCIBrokerOnlyExchangeGauge(t *testing.T) {
	reader := testMetricsReader(t)
	t.Cleanup(func() {
		RemoveCIBrokerOnlyExchange("github-actions")
		RemoveCIBrokerOnlyExchange("gitlab")
	})

	collect := func() map[string]int64 {
		t.Helper()
		var collected metricdata.ResourceMetrics
		if err := reader.Collect(t.Context(), &collected); err != nil {
			t.Fatal(err)
		}
		out := map[string]int64{}
		for _, scope := range collected.ScopeMetrics {
			for _, item := range scope.Metrics {
				if item.Name != "hypershell.ci.broker_only_exchange" {
					continue
				}
				for _, dp := range item.Data.(metricdata.Gauge[int64]).DataPoints {
					if dp.Attributes.Len() != 1 {
						t.Fatalf("attributes = %v, want only provider", dp.Attributes)
					}
					out[attributeString(t, dp.Attributes, "provider")] = dp.Value
				}
			}
		}
		return out
	}

	RecordCIBrokerOnlyExchange("github-actions", true)
	RecordCIBrokerOnlyExchange("gitlab", false)
	if got := collect(); !reflect.DeepEqual(got, map[string]int64{"github-actions": 1, "gitlab": 0}) {
		t.Fatalf("gauge = %v", got)
	}

	RecordCIBrokerOnlyExchange("github-actions", false)
	RemoveCIBrokerOnlyExchange("gitlab")
	if got := collect(); !reflect.DeepEqual(got, map[string]int64{"github-actions": 0}) {
		t.Fatalf("gauge after change and delete = %v", got)
	}
}

// Each failed forge read increments hypershell_forge_read_failures_total with
// the one bounded attribute reason; an unknown reason is dropped.
// Verifies: CTRL-CORE-06.32
func TestRecordForgeReadFailure(t *testing.T) {
	reader := testMetricsReader(t)
	for i := 0; i < 30; i++ {
		RecordForgeReadFailure(t.Context(), "CREDENTIAL_REJECTED")
	}
	RecordForgeReadFailure(t.Context(), "RATE_LIMITED")
	RecordForgeReadFailure(t.Context(), "SERVER_ERROR")
	RecordForgeReadFailure(t.Context(), "TIMEOUT")
	RecordForgeReadFailure(t.Context(), "INVALID_RESPONSE")
	RecordForgeReadFailure(t.Context(), "https://github.com/acme/app")

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &collected); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, scope := range collected.ScopeMetrics {
		for _, item := range scope.Metrics {
			if item.Name != "hypershell.forge.read.failures" {
				continue
			}
			for _, dp := range item.Data.(metricdata.Sum[int64]).DataPoints {
				if dp.Attributes.Len() != 1 {
					t.Fatalf("attributes = %v, want only reason", dp.Attributes)
				}
				got[attributeString(t, dp.Attributes, "reason")] = dp.Value
			}
		}
	}
	want := map[string]int64{"credential_rejected": 30, "rate_limited": 1, "server_error": 1, "timeout": 1, "invalid_response": 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("counter = %v, want %v", got, want)
	}
}

// gateway.sandbox.total and gateway.sandbox.lifetime carry the owning gateway
// namespace as gateway_namespace, never as namespace.
// Verifies: OBS-CPL-13.05
func TestSandboxPopulationMetricsUseGatewayNamespaceAttribute(t *testing.T) {
	reader := testMetricsReader(t)
	ctx := context.Background()
	RecordSandboxTotal(ctx, "cluster-a", "openshell-ef4a6f126afad10a", 3)
	RecordSandboxLifetime(ctx, "cluster-a", "openshell-ef4a6f126afad10a", time.Hour)

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &collected); err != nil {
		t.Fatalf("Collect() returned an error: %v", err)
	}
	var sets []attribute.Set
	for _, scope := range collected.ScopeMetrics {
		for _, got := range scope.Metrics {
			switch got.Name {
			case "gateway.sandbox.total":
				for _, point := range got.Data.(metricdata.Gauge[int64]).DataPoints {
					if point.Value != 3 {
						t.Fatalf("gateway.sandbox.total = %d, want 3", point.Value)
					}
					sets = append(sets, point.Attributes)
				}
			case "gateway.sandbox.lifetime":
				for _, point := range got.Data.(metricdata.Histogram[float64]).DataPoints {
					sets = append(sets, point.Attributes)
				}
			}
		}
	}
	if len(sets) != 2 {
		t.Fatalf("collected %d sandbox population data points, want 2", len(sets))
	}
	for _, set := range sets {
		assertAttribute(t, set, "gateway_namespace", "openshell-ef4a6f126afad10a")
		assertAttribute(t, set, "hypershell.cluster_id", "cluster-a")
		if _, ok := set.Value(attribute.Key("namespace")); ok {
			t.Fatalf("sandbox population metric carries a namespace attribute: %v", set)
		}
		if set.Len() != 2 {
			t.Fatalf("sandbox population metric attributes = %v, want only gateway_namespace and hypershell.cluster_id", set)
		}
	}
}

func TestServiceEvents(t *testing.T) {
	reader := testMetricsReader(t)
	ServiceEvent(t.Context(), "withdrawal", 3)
	ServiceEvent(t.Context(), "untrusted.example", 1)
	var collected metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &collected); err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, scope := range collected.ScopeMetrics {
		for _, item := range scope.Metrics {
			if item.Name != "sandbox.service.events" {
				continue
			}
			for _, dp := range item.Data.(metricdata.Sum[int64]).DataPoints {
				if dp.Attributes.Len() != 1 {
					t.Fatalf("attributes = %v, want only event", dp.Attributes)
				}
				got[attributeString(t, dp.Attributes, "event")] = dp.Value
			}
		}
	}
	if !reflect.DeepEqual(got, map[string]int64{"withdrawal": 3}) {
		t.Fatal(got)
	}
}
