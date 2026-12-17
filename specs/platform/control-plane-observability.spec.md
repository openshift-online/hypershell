# Control Plane Observability

**Status:** Draft
**Applies to:** `components/control-plane` reconciler spans, logs, gRPC watch stream lifecycle, outbound gRPC and Kubernetes API calls, reconcile metrics, and the local development observability workflow
**Jira:** HYPERSHELL-79

## Purpose

Give the HyperShell control plane distributed tracing and reconcile-level metrics through OpenTelemetry (OTel), so an operator can observe reconcile latency, gRPC watch health, Kubernetes API calls, and failures across the fleet. This specification is the control-plane counterpart to `platform/api-server-observability.spec.md` (HYPERSHELL-26) and `web-console/tracing.spec.md` (HYPERSHELL-27): the API server already produces server spans for inbound HTTP and gRPC requests, and this specification makes the control plane produce spans for the asynchronous reconciliation work that follows.

Correlating a reconcile trace back to the originating user request is defined by `platform/reconcile-trace-correlation.spec.md`, which adds span links from the reconcile root span to the originating request trace. That specification extends this one and `platform/api-server-observability.spec.md`.

This specification covers the control plane component only. API server instrumentation is defined by `platform/api-server-observability.spec.md`. Where `standards/security/security.spec.md` imposes a stricter rule on what may appear in telemetry, that rule governs.

## Requirements

### Requirement: OBS-CPL-01 -- OTel SDK Bootstrap and Configuration

The control plane SHALL initialize the OpenTelemetry SDK at startup, configuring a `TracerProvider` and a `MeterProvider` that export telemetry via OTLP to any OTel-compatible collector. Configuration SHALL be deployment configuration, separate from code, supplied through the standard OTel environment variables:

| Env Var | Default | Description |
|---------|---------|-------------|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | (unset -- telemetry disabled) | OTLP collector endpoint (for example `http://jaeger.hypershell-system.svc.cluster.local:4317`) |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | `grpc` | OTLP transport (`grpc` or `http/protobuf`); the control plane exports over OTLP/gRPC by default |
| `OTEL_TRACES_SAMPLER_ARG` | `1.0` | Root-trace sampling ratio (`0.0` to `1.0`) for the parent-based sampler |
| `OTEL_SERVICE_NAME` | `hypershell-controller` | Service name reported in spans and metrics |
| `OTEL_METRICS_EXPORTER` | (unset -- metrics enabled) | Set to `none` to export traces only and skip the OTLP metric exporter; use against a trace-only backend such as Jaeger |
| `OTEL_LOGS_EXPORTER` | (unset -- logs enabled) | Set to `none` to skip the OTLP log exporter of `OBS-CPL-11`; use against a backend without a logs service, such as Jaeger or the Kind collector |

The SDK SHALL use a parent-based trace-id-ratio sampler so a child span inherits the parent's sampling decision and only a root span is subject to the configured ratio. The SDK SHALL install a W3C Trace Context propagator, composed with baggage, as the global propagator.

Telemetry SHALL be opt-in by the presence of a collector endpoint. When `OTEL_EXPORTER_OTLP_ENDPOINT` is not set, the SDK SHALL NOT be initialized, no tracing or metrics instrumentation SHALL be active, and the control plane SHALL run with no observability overhead. When the endpoint is set but the collector is unreachable, the control plane SHALL continue reconciling normally; export failures SHALL be logged and SHALL NOT crash or degrade reconciliation. On termination the SDK SHALL flush buffered spans and metrics, bounded by a timeout so shutdown never blocks indefinitely.

The SDK initialization SHALL be called from `main()` before launching any goroutines. The returned shutdown function SHALL be called after the signal-driven context is cancelled, before the process exits.

**Verification:** Start the control plane with the endpoint set, absent, and set-but-unreachable; confirm export when configured, no initialization and no overhead when absent, and continued reconciliation with logged failures when unreachable. Send SIGTERM after reconciling traffic and confirm a bounded flush.

#### Scenario: OBS-CPL-01.01 -- Telemetry enabled with a collector endpoint

- GIVEN `OTEL_EXPORTER_OTLP_ENDPOINT` is set to `http://collector:4317`
- AND `OTEL_TRACES_SAMPLER_ARG` is set to `0.5`
- WHEN the control plane starts
- THEN the OTel SDK SHALL be initialized with an OTLP/gRPC exporter targeting `http://collector:4317`
- AND the sampler SHALL sample 50 percent of root traces
- AND spans and metrics SHALL be exported to the configured endpoint

#### Scenario: OBS-CPL-01.02 -- Telemetry disabled when no endpoint is configured

- GIVEN `OTEL_EXPORTER_OTLP_ENDPOINT` is not set
- WHEN the control plane starts
- THEN the OTel SDK SHALL NOT be initialized
- AND no tracing or metrics instrumentation SHALL be active
- AND the control plane SHALL operate with no observability overhead

#### Scenario: OBS-CPL-01.03 -- Collector unreachable at runtime

- GIVEN `OTEL_EXPORTER_OTLP_ENDPOINT` is set but the collector is unreachable
- WHEN the control plane reconciles resources
- THEN the control plane SHALL continue reconciling normally
- AND telemetry export failures SHALL be logged rather than surfaced to reconciler logic
- AND the control plane SHALL NOT crash or degrade reconciliation because of export errors

#### Scenario: OBS-CPL-01.04 -- Graceful shutdown flushes telemetry

- GIVEN the OTel SDK is initialized and the control plane has reconciled resources
- WHEN the control plane receives SIGTERM
- THEN the SDK SHALL flush buffered spans and metrics before the process exits
- AND the flush SHALL be bounded by a timeout so shutdown does not block indefinitely

### Requirement: OBS-CPL-02 -- Reconcile Spans

The control plane SHALL create one span per resource reconciliation, wrapping each `Handle()` invocation on an event-driven reconciler. The span SHALL be named by the resource kind and event type (for example `reconcile Gateway`, `delete Gateway`, `reconcile ManagedCluster`) so Jaeger groups spans by reconciler. A resource identifier SHALL NOT appear in the span name to keep cardinality bounded per `OBS-CPL-06`.

Each reconcile span SHALL record at least the resource kind and event type as span attributes. The span status SHALL reflect the reconcile outcome: OK on success, Error with a description on failure. When a reconcile is skipped because of the phase gate or deduplication, no span SHALL be created for the skipped event.

The continuous reconcilers (health, namespace GC, sandbox count, sandbox attention, sandbox events) SHALL each create a span per tick wrapping the periodic reconcile cycle, named by reconciler (for example `reconcile gateway-health`, `reconcile namespace-gc`, `reconcile sandbox-count`, `reconcile sandbox-attention`, `reconcile sandbox-events`).

**Verification:** Trigger a gateway create, update, and delete event; confirm one span each named by kind and event type, with the outcome reflected in the span status. Confirm that a phase-gated skip produces no span. Confirm that the health reconciler produces a span per tick.

#### Scenario: OBS-CPL-02.01 -- Gateway reconcile produces a span

- GIVEN the OTel SDK is initialized
- WHEN a Gateway create event arrives from the watch stream
- THEN one span SHALL be created named `reconcile Gateway`
- AND the span SHALL record the resource kind and event type
- AND the span status SHALL be OK if reconciliation succeeds

#### Scenario: OBS-CPL-02.02 -- Failed reconcile records error status

- GIVEN the OTel SDK is initialized
- WHEN a Gateway reconciliation fails
- THEN the reconcile span status SHALL be Error
- AND the span SHALL record a description of the failure

#### Scenario: OBS-CPL-02.03 -- Phase-gated skip produces no span

- GIVEN the OTel SDK is initialized
- AND a Gateway has phase `Running`
- WHEN a Gateway update event arrives
- THEN no reconcile span SHALL be created for the skipped event

#### Scenario: OBS-CPL-02.04 -- Health reconciler produces periodic spans

- GIVEN the OTel SDK is initialized
- WHEN the gateway health reconciler completes a tick
- THEN one span SHALL be created named `reconcile gateway-health`

### Requirement: OBS-CPL-03 -- Outbound gRPC Client Spans

The control plane SHALL register OpenTelemetry gRPC client interceptors, both unary and streaming, on the shared gRPC client connection to the API server. The interceptors SHALL create a client span for each outbound RPC and inject W3C Trace Context into outbound gRPC metadata. The interceptors SHALL be registered once on the dial options so every gRPC service client created from the shared connection is instrumented without per-call changes.

Each client span SHALL be named by the fully qualified RPC method and SHALL follow the OpenTelemetry semantic conventions for RPC, recording at least the RPC system, service, method, and gRPC status code.

When the control plane issues a gRPC call during a reconcile (for example `UpdateGateway` to set the phase), the gRPC client span SHALL be a child of the active reconcile span, joining one trace from the reconcile through the outbound call to the API server.

**Verification:** Trigger a reconcile that updates gateway phase via gRPC; confirm a client span named by the full RPC method as a child of the reconcile span, with RPC semantic-convention attributes. Confirm the API server receives `traceparent` metadata.

#### Scenario: OBS-CPL-03.01 -- Outbound gRPC call produces a client span

- GIVEN the OTel SDK is initialized
- WHEN the control plane calls `UpdateGateway` during a reconcile
- THEN one client span SHALL be created named by the fully qualified RPC method
- AND the span SHALL be a child of the active reconcile span
- AND the span SHALL record the RPC system, service, method, and gRPC status code

#### Scenario: OBS-CPL-03.02 -- Trace context propagated to the API server

- GIVEN the OTel SDK is initialized
- WHEN the control plane makes a gRPC call to the API server
- THEN W3C Trace Context SHALL be injected into the outbound gRPC metadata
- AND the API server span SHALL be a child of the control plane client span

### Requirement: OBS-CPL-04 -- Watch Stream Lifecycle Spans

The control plane SHALL create a span for each watch stream connection attempt, wrapping the `connectAndRecv` cycle in `watchLoop`. The span SHALL be named by the resource kind (for example `watch Gateway`, `watch ManagedCluster`) and SHALL cover the lifetime of the stream from connection to disconnection. The span status SHALL reflect the stream outcome: OK on graceful EOF, Error on unexpected disconnection.

When a watch stream disconnects and reconnects, each connection attempt SHALL produce a new span. The reconnection backoff period SHALL NOT be included in the span duration; only the active stream lifetime SHALL be spanned.

**Verification:** Start the control plane with tracing enabled; confirm one span per watch connection named by kind. Disconnect the API server and confirm the span records an error status, and that the reconnection produces a new span.

#### Scenario: OBS-CPL-04.01 -- Watch stream produces a lifecycle span

- GIVEN the OTel SDK is initialized
- WHEN the control plane connects a Gateway watch stream
- THEN one span SHALL be created named `watch Gateway`
- AND the span SHALL cover the stream lifetime from connection to disconnection

#### Scenario: OBS-CPL-04.02 -- Watch reconnection produces a new span

- GIVEN the OTel SDK is initialized
- AND a Gateway watch stream disconnects
- WHEN the watcher reconnects after backoff
- THEN a new span SHALL be created for the new connection attempt
- AND the previous span SHALL have recorded an error status

### Requirement: OBS-CPL-05 -- Kubernetes API Client Spans

The control plane SHALL instrument its Kubernetes API client HTTP transport so that every outbound Kubernetes API call produces a client span. The instrumentation SHALL be applied once on the shared `rest.Config` transport before creating the typed clientset and dynamic client, so every Kubernetes API call is traced without per-call changes.

Each Kubernetes API client span SHALL follow the OpenTelemetry semantic conventions for HTTP and SHALL record at least the request method, URL path, and response status code. The URL path SHALL use the Kubernetes API path pattern (for example `/api/v1/namespaces/{namespace}/deployments/{name}`) to keep span-name cardinality bounded per `OBS-CPL-06`.

When the control plane makes a Kubernetes API call during a reconcile, the Kubernetes span SHALL be a child of the active reconcile span, joining one trace from the reconcile through the outbound call to the Kubernetes API server.

**Verification:** Trigger a gateway reconcile that creates Kubernetes resources; confirm client spans for the Kubernetes API calls as children of the reconcile span, with HTTP semantic-convention attributes. Confirm span names use bounded path patterns.

#### Scenario: OBS-CPL-05.01 -- Kubernetes API call produces a client span

- GIVEN the OTel SDK is initialized
- WHEN the control plane creates a Deployment via the Kubernetes API during a reconcile
- THEN one client span SHALL be created for the Kubernetes API call
- AND the span SHALL be a child of the active reconcile span
- AND the span SHALL record the request method, URL path, and response status code

### Requirement: OBS-CPL-06 -- Telemetry Privacy and Cardinality

Trace spans, span events, and metric attributes SHALL NOT include sensitive data. Bearer tokens, OIDC client secrets, Keycloak credentials, kubeconfig contents, database connection strings, and secret references SHALL NOT appear in telemetry. Raw resource identifiers (KSUIDs, namespace names derived from KSUIDs) SHALL NOT become span-name segments; stable kind names and bounded enumerations SHALL replace raw values. This aligns with `standards/security/security.spec.md`.

Resource identifiers MAY appear as bounded span attributes (for example `hypershell.resource_id`) for per-trace debugging, but SHALL NOT be metric label values or span-name segments. The one exception is the `gateway_namespace` attribute on `gateway.sandbox.total` and `gateway.sandbox.lifetime` (OBS-CPL-13), whose values are bounded by the number of gateways on the cluster.

**Verification:** Run redaction checks with seeded secrets and OIDC credentials; confirm none appear in spans or metric attributes. Confirm span names use kind names with identifiers collapsed.

#### Scenario: OBS-CPL-06.01 -- OIDC credentials excluded from telemetry

- GIVEN the OTel SDK is initialized
- AND the control plane uses OIDC authentication for gRPC
- WHEN the control plane reconciles a resource
- THEN no span attribute or metric label SHALL contain OIDC client secrets, bearer tokens, or Keycloak credentials

#### Scenario: OBS-CPL-06.02 -- Resource identifiers excluded from span names

- GIVEN the OTel SDK is initialized
- WHEN the control plane reconciles Gateway `abc123`
- THEN the span name SHALL be `reconcile Gateway`, not `reconcile Gateway abc123`
- AND the concrete identifier MAY appear only as a bounded span attribute

### Requirement: OBS-CPL-07 -- Reconcile and Watch Metrics via OTLP

The control plane SHALL export OpenTelemetry metrics for reconciliation and watch stream health over OTLP alongside traces. Metrics SHALL be labeled with bounded attributes (resource kind, event type, outcome) and SHALL respect the cardinality bounds of `OBS-CPL-06`.

| Metric | Type | Unit | Description |
|--------|------|------|-------------|
| `reconcile.duration` | Histogram | `ms` | Latency of a single resource reconciliation |
| `reconcile.queue.depth` | Observable gauge | `{item}` | Ready resource keys that are waiting for a reconcile worker |
| `reconcile.queue.wait.duration` | Histogram | `s` | Time from when a resource key becomes ready until a worker starts reconciliation |
| `gateway.sandbox.orphaned` | Gauge | `{sandbox}` | Cluster-local orphaned active sandbox count |
| `gateway.sandbox.expiring` | Gauge | `{sandbox}` | Cluster-local expiring-soon active sandbox count |
| `gateway.sandbox.idle` | Gauge | `{sandbox}` | Cluster-local idle active sandbox count |
| `reconcile.errors` | Counter | `{error}` | Count of failed reconciliations |
| `watch.reconnects` | Counter | `{reconnect}` | Count of watch stream reconnections |
| `hypershell.forge.read.failures` | Counter | `{read}` | Failed forge reads of the `Repository` verification, the pull request search, and the import, with the one attribute `reason` (`credential_rejected`, `rate_limited`, `server_error`, `timeout`, `invalid_response`); exported to Prometheus as `hypershell_forge_read_failures_total` ([`control-plane.spec.md`](./control-plane.spec.md) CTRL-CORE-06, "Forge read health") |

The queue metrics SHALL have a `resource.kind` attribute. They SHALL NOT have a
resource identifier attribute. Queue depth SHALL include only keys in the ready
queue. It SHALL exclude work in progress and retries that are in a scheduled
backoff period.

The queue wait histogram SHALL record one observation when the queue calls
`Handle` for a resource key. It SHALL start when the key first becomes ready and
stop when a worker starts the call. Updates that coalesce into the same pending
key SHALL NOT add observations. A scheduled retry backoff SHALL NOT be part of
the queue wait duration.

Gateway provision duration and provision outcomes are no longer control-plane
OTLP metrics. They are owned by the API server as durable metrics derived from
persisted phase-transition timestamps and the convergence latch
(`platform/service-level-indicators.spec.md` OBS-SLI-04). The control plane SHALL
NOT keep an in-process one-per-gateway provision claim and SHALL NOT emit
`gateway.provision.duration` or `gateway.provision.outcomes`. The Prometheus
series `gateway_provision_duration_seconds` and
`gateway_provision_outcomes_total` keep the same names and semantics and are
emitted from the API server metrics endpoint; the operational dashboard
provision-time (`platform/gateway-provision-time.spec.md`) and
provision-reliability (`platform/gateway-provision-outcomes.spec.md`) features
consume them unchanged through the web-console BFF.

The control plane SHALL export `gateway.sandbox.orphaned`, `gateway.sandbox.expiring`, and `gateway.sandbox.idle` as gauges updated from the sandbox attention reconcile tick. Each gauge SHALL report the most recently derived non-negative cluster-local count and SHALL include a low-cardinality `hypershell.cluster_id` attribute (managed-cluster ID, or `default` in single-cluster mode). Derivation rules, pod-only degrade behavior, hard-failure zeroing, and dashboard consumption are owned by `platform/gateway-sandbox-attention-status.spec.md` (OBS-SBXA-05 / OBS-SBXA-06). The gauges SHALL NOT contain a sandbox, namespace, or Gateway identifier attribute. When OTLP metrics are disabled (OBS-CPL-01), the gauges SHALL NOT be exported.

When the OTel SDK initializes with a non-empty instance namespace (`HYPERSHELL_NAMESPACE`), the resource SHALL include `k8s.namespace.name` so Prometheus series carry `k8s_namespace_name` for BFF instance scoping (same contract as provision-time metrics).

When exported to Prometheus, the gauges SHALL appear as `gateway_sandbox_orphaned`, `gateway_sandbox_expiring`, and `gateway_sandbox_idle`. The operational dashboard Sandbox status attention fields consume the fleet total through the web-console BFF as `sum(max by (hypershell_cluster_id) (...))` (OBS-CPL-13), read from the BFF metrics source for control-plane and gateway series (`platform/gateway-metrics-dashboard.spec.md` OBS-GMD-09).

Metrics SHALL complement any future Prometheus metrics endpoint and SHALL NOT prevent adding one later.

**Verification:** Trigger reconciliations and watch reconnections; confirm the duration histogram records reconcile latency, the error counter increments on failure, and the reconnect counter increments on watch stream reconnection, all labeled by resource kind.

#### Scenario: OBS-CPL-07.01 -- Reconcile duration metric recorded

- GIVEN the OTel SDK is initialized
- WHEN a Gateway reconciliation completes
- THEN `reconcile.duration` SHALL record the reconcile duration
- AND the sample SHALL be labeled with the resource kind and event type

#### Scenario: OBS-CPL-07.02 -- Reconcile error metric incremented

- GIVEN the OTel SDK is initialized
- WHEN a Gateway reconciliation fails
- THEN `reconcile.errors` SHALL be incremented
- AND the sample SHALL be labeled with the resource kind

#### Scenario: OBS-CPL-07.06 -- Sandbox attention gauges exported

- GIVEN the OTel SDK is initialized with metrics export enabled
- AND the control plane has derived orphaned `3`, expiring-soon `12`, and idle `7` for its managed clusters
- WHEN the sandbox attention reconcile tick completes
- THEN `gateway.sandbox.orphaned` SHALL report `3`
- AND `gateway.sandbox.expiring` SHALL report `12`
- AND `gateway.sandbox.idle` SHALL report `7`
- AND none of those gauges SHALL contain a sandbox, namespace, or Gateway identifier

#### Scenario: OBS-CPL-07.07 -- Gateway reconcile queue metrics recorded

- GIVEN all Gateway reconcile workers are busy
- AND another Gateway key is ready in the queue
- WHEN a worker starts reconciliation for that key
- THEN `reconcile.queue.depth` SHALL report the ready backlog while the key waits
- AND `reconcile.queue.wait.duration` SHALL record the time that the key waited
- AND both metrics SHALL use `resource.kind=Gateway`
- AND neither metric SHALL contain the Gateway identifier

#### Scenario: OBS-CPL-07.08 -- Retry backoff excluded from queue wait

- GIVEN a Gateway reconciliation failed
- AND the queue scheduled a retry after a backoff period
- WHEN the backoff period ends and a worker starts the retry
- THEN `reconcile.queue.wait.duration` SHALL measure from the end of the backoff
- AND it SHALL NOT include the scheduled backoff period

#### Scenario: OBS-CPL-07.09 -- Watch reconnect metric incremented

- GIVEN the OTel SDK is initialized
- WHEN a Gateway watch stream disconnects and reconnects
- THEN `watch.reconnects` SHALL be incremented
- AND the sample SHALL be labeled with the resource kind

### Requirement: OBS-CPL-10 -- Dashboard Health Gauges

The control plane SHALL export these low-cardinality OpenTelemetry gauges for dashboard health calculations:

| OTel instrument | Prometheus series | Meaning |
| --- | --- | --- |
| `gateway.sandbox.ready` | `gateway_sandbox_ready` | Provisioned sandboxes whose Kubernetes Ready condition is true |
| `gateway.certificate.valid` | `gateway_certificate_valid` | Evaluated gateway and console TLS certificates that are currently valid |
| `gateway.certificate.expired` | `gateway_certificate_expired` | Evaluated certificates whose `notAfter` is in the past |
| `gateway.certificate.unavailable` | `gateway_certificate_unavailable` | Missing or unreadable certificate status |
| `gateway.certificate.days_to_expiry_min` | `gateway_certificate_days_to_expiry_min` | Minimum whole or fractional days to expiry among valid evaluated certificates |
| `oidc.client.synced` | `oidc_client_synced` | Desired gateway OIDC clients present in Keycloak with matching managed state |
| `oidc.client.expected` | `oidc_client_expected` | Desired gateway OIDC client count from the API-server resource model |
| `oidc.client.keycloak_connected` | `oidc_client_keycloak_connected` | `1` when the Keycloak comparison completed, otherwise `0` |
| `oidc.client.health.observed_timestamp_seconds` | `oidc_client_health_observed_timestamp_seconds` | Producer Unix timestamp of the last completed comparison, successful or failed |
| `oidc.client.health.success_timestamp_seconds` | `oidc_client_health_success_timestamp_seconds` | Producer Unix timestamp of the last fully synchronized comparison; zero until first success |
| `hypershell.reconciliation.resources.total` | `hypershell_reconciliation_resources_total` | Non-deleted Gateways in the same watch population as the stale-resource gauge, per OBS-CRM-01 |

The sandbox-ready gauge SHALL use the same population and cluster scope as `gateway.sandbox.total`: the sandboxes in the gateway namespaces of this instance and in their workspace namespaces (OBS-CPL-13). Certificate gauges SHALL be derived from the gateway and console TLS secrets or routes that the control plane already reconciles. Missing data or a certificate parse failure SHALL increment unavailable; it SHALL NOT increment valid or expired. Certificate contents, private keys, subject names, and secret data SHALL NOT appear in metrics or logs.

Fleet certificate counts SHALL deduplicate control-plane replicas with
`max by (hypershell_cluster_id)` and then sum the per-cluster values. Fleet
`soonest_days_to_expiry` SHALL instead deduplicate replicas and take the minimum
across clusters:

```promql
min(
  max by (hypershell_cluster_id) (
    gateway_certificate_days_to_expiry_min
  )
)
```

The BFF SHALL omit `soonest_days_to_expiry` when no cluster has a valid finite
sample. It SHALL NOT sum per-cluster minimums.

OIDC gauges SHALL compare the desired gateway client set with the clients returned by the Keycloak Admin API using the existing configured admin credentials. A failed or indeterminate Keycloak request SHALL report disconnected or unknown through the connectivity gauge and SHALL NOT synthesize a 100-percent result from an empty expected-client set.

OIDC health comparison SHALL run independently of sandbox and certificate
inspection every 30 seconds, with a 25-second overall timeout. Completion,
including an API/Keycloak error, advances the observation timestamp. Only a
completed comparison with synchronized count equal to expected count advances
the success timestamp. A successfully determined empty client set is a completed
comparison, while its dashboard percentage remains unknown as specified below.
Neither metric collection nor exporter retries may advance these timestamps.

Fleet **alerts** SHALL retain current Kubernetes pod identity and UID from OTel
resource enrichment. A failing pod must not be hidden by a healthy peer or by
retained metrics from an old pod. Missing/stale producer timestamps represent
unknown telemetry and require a separate alert. This differs from the BFF's
fleet-count aggregation below: pod identity is resource metadata, not a new
per-gateway metric attribute. Workload inventory and alert thresholds are defined
in the GitOps fleet-alerting runbook.

Every gauge SHALL include only the low-cardinality `hypershell.cluster_id` attribute where cluster scope applies. Fleet dashboard-count PromQL SHALL deduplicate replicas with `max by (hypershell_cluster_id)` before applying the metric's fleet operation: summation for counts and minimum for `gateway_certificate_days_to_expiry_min` (OBS-CPL-13). No gauge in this requirement SHALL contain Gateway, sandbox, certificate, namespace, user, or client identifiers.

#### Scenario: OBS-CPL-10.01 -- Unreadable certificate is unavailable

- GIVEN a TLS secret is missing certificate data or its certificate cannot be parsed
- WHEN certificate health gauges are refreshed
- THEN `gateway.certificate.unavailable` SHALL include that certificate
- AND valid and expired counts SHALL NOT include it

#### Scenario: OBS-CPL-10.02 -- Empty OIDC denominator is unknown

- GIVEN the expected OIDC client count is zero or cannot be determined
- WHEN OIDC sync accuracy is calculated
- THEN the dashboard contract SHALL report accuracy as unknown
- AND it SHALL NOT report 100 percent

#### Scenario: OBS-CPL-10.03 -- Gauge labels remain bounded

- GIVEN health gauges are exported from multiple control-plane replicas
- WHEN Prometheus aggregates fleet health
- THEN replica observations SHALL be deduplicated by cluster identity
- AND no resource identifier or secret-derived value SHALL appear as a label

#### Scenario: OBS-CPL-10.04 -- Fleet expiry uses the soonest cluster value

- GIVEN one cluster reports a minimum certificate expiry of 20 days
- AND another cluster reports a minimum certificate expiry of 5 days
- WHEN the BFF calculates fleet certificate health
- THEN `soonest_days_to_expiry` SHALL be 5 days
- AND it SHALL NOT sum the per-cluster minimums

### Requirement: OBS-CPL-08 -- Development Trace Export

When local development tracing is enabled (`KIND_JAEGER=true`), the control plane Deployment SHALL be configured with `OTEL_EXPORTER_OTLP_ENDPOINT` pointing at the in-cluster Jaeger OTLP/gRPC receiver on port `4317` and `OTEL_METRICS_EXPORTER` set to `none`, so a developer can view the control plane reconcile spans alongside the API server and web console spans in Jaeger. The Jaeger deployment, its ports, the `KIND_JAEGER` gate, and the UI hostname are defined by `platform/local-development.spec.md`; this requirement only binds the control plane to that endpoint.

When `KIND_JAEGER` is unset, the control plane Deployment SHALL NOT receive a collector endpoint and SHALL run without telemetry. When `KIND_JAEGER` is toggled off on a cluster that previously had it, the control plane Deployment SHALL have the endpoint removed, consistent with the reconcile-do-not-skip pattern used for the API server and web console.

**Verification:** Bring up the local cluster with `KIND_JAEGER=true`, trigger a reconcile, and confirm the control plane spans appear in Jaeger. Bring it up without `KIND_JAEGER` and confirm the control plane Deployment has no collector endpoint.

#### Scenario: OBS-CPL-08.01 -- Control plane spans reach the development Jaeger

- GIVEN the local cluster is running with `KIND_JAEGER=true`
- WHEN a gateway reconcile occurs
- THEN the control plane SHALL export its spans to the in-cluster Jaeger OTLP/gRPC endpoint on port `4317`
- AND the reconcile span and its child gRPC/Kubernetes spans SHALL appear in Jaeger

#### Scenario: OBS-CPL-08.02 -- No export when development tracing is disabled

- GIVEN `KIND_JAEGER` is unset
- WHEN a developer runs `make kind-up`
- THEN the control plane Deployment SHALL NOT be given a collector endpoint
- AND the control plane SHALL run without OTel instrumentation

### Requirement: OBS-CPL-09 -- Cluster Identity Info Metrics

When OTLP metrics are enabled (OBS-CPL-01), the control plane SHALL export two always-`1` observable gauges that describe its own managed cluster:

| Metric | Attributes | Description |
|--------|------------|-------------|
| `hypershell.managed_cluster.capability.info` | `managed_cluster`, `capability`, `capability_namespace`, `capability_value` | One series per configured capability |
| `hypershell.control_plane.info` | `managed_cluster`, `gateway_image` | One series naming the default gateway image |

`managed_cluster` SHALL be `HYPERSHELL_MANAGED_CLUSTER_NAME`. The capability set SHALL be `HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES`, the same set the control plane registers. `capability_namespace` and `capability_value` SHALL be the parts before and after the first `/`. `gateway_image` SHALL be the `GATEWAY_IMAGE` value exactly as configured, without parsing out a tag. The gauges SHALL carry no unit, so Prometheus shows them as `hypershell_managed_cluster_capability_info` and `hypershell_control_plane_info`. When the managed-cluster name is empty, the control plane SHALL NOT export either gauge.

These values are bounded deployment configuration, not resource identifiers, so they satisfy OBS-CPL-06. A consumer SHALL deduplicate control-plane replicas with `max by` or `group by`, not `sum`.

**Verification:** Start the control plane with a collector endpoint and a capability list; confirm Prometheus shows one capability series per entry and one control-plane series with the configured gateway image.

#### Scenario: OBS-CPL-09.01 -- Capabilities and gateway image exported

- GIVEN the OTel SDK is initialized with metrics export enabled
- AND the control plane is configured as managed cluster `hyp2-spoke1` with capabilities `provider/ibm,network/public`
- AND `GATEWAY_IMAGE` is `quay.io/opendatahub/odh-openshell-gateway:v0.1.5-rhaiv.2`
- WHEN metrics are collected
- THEN `hypershell.managed_cluster.capability.info` SHALL report `1` for each capability, labelled with `managed_cluster=hyp2-spoke1` and the capability's namespace and value
- AND `hypershell.control_plane.info` SHALL report `1` with `gateway_image` set to the configured image

#### Scenario: OBS-CPL-09.02 -- No identity metrics without a cluster name

- GIVEN the OTel SDK is initialized with metrics export enabled
- AND `HYPERSHELL_MANAGED_CLUSTER_NAME` is empty
- WHEN metrics are collected
- THEN neither identity gauge SHALL be exported

### Requirement: OBS-CPL-11 -- Trace-Correlated Logs

The control plane SHALL log only through the Go standard library `log/slog`. Code SHALL pass the reconcile or request context to the log call whenever one is in scope, use a constant message, and put variable data in snake_case attributes, with errors under the `error` key. The standard library `log` package SHALL NOT be used outside the logging setup, and a lint rule SHALL enforce this.

The level SHALL be `HYPERSHELL_LOG_LEVEL` (`debug`, `info`, `warn`, `error`; default `info`) and the format `HYPERSHELL_LOG_FORMAT` (`text` or `json`; default `text`). An unknown value SHALL fall back to the default with a warning and SHALL NOT stop the control plane.

`main()` SHALL install one default logger before anything else logs. That logger SHALL:

1. Write every record at or above the configured level to standard error. A record logged with a context that carries a valid span SHALL include `trace_id` and `span_id` attributes, so a log line can be joined to its trace.
2. When the OTel SDK is initialized (`OBS-CPL-01`) and `OTEL_LOGS_EXPORTER` is not `none`, also export every record at or above the configured level over OTLP through a `LoggerProvider` that shares the SDK resource (`service.name`, `k8s.namespace.name`). Exported records SHALL carry the trace and span identifiers of their context.

Log records SHALL follow the privacy rules of `OBS-CPL-06`: no secrets, tokens, passwords, keys, or certificate contents. Exporter errors SHALL be written to standard error and SHALL NOT be fed back into the log exporter. The log exporter SHALL be flushed with the trace and metric providers on shutdown.

**Verification:** Unit tests confirm `trace_id` and `span_id` on standard-error records logged with a span context, their absence without one, the level filter on both outputs, and that standard library `log` output does not reach the exporter. The lint rule fails on an import of `log` outside the logging package. With a collector that accepts OTLP logs, a reconcile's log records reach the collector with the trace identifier of the reconcile span.

#### Scenario: OBS-CPL-11.01 -- Log records carry the trace of the reconcile

- GIVEN the OTel SDK is initialized and `OTEL_LOGS_EXPORTER` is not `none`
- WHEN a reconciler logs with the context of its reconcile span
- THEN the standard-error record SHALL include the `trace_id` and `span_id` of that span
- AND the exported OTLP log record SHALL carry the same trace and span identifiers

#### Scenario: OBS-CPL-11.02 -- Level filter

- GIVEN `HYPERSHELL_LOG_LEVEL` is `warn`
- WHEN the control plane logs an info record and a warn record
- THEN only the warn record SHALL be written to standard error
- AND only the warn record SHALL be exported

#### Scenario: OBS-CPL-11.03 -- Log export disabled

- GIVEN `OTEL_EXPORTER_OTLP_ENDPOINT` is not set, or `OTEL_LOGS_EXPORTER` is `none`
- WHEN the control plane logs a record
- THEN the record SHALL be written to standard error only
- AND no OTLP log exporter SHALL be created

#### Scenario: OBS-CPL-11.04 -- Unknown level falls back to info

- GIVEN `HYPERSHELL_LOG_LEVEL` is `verbose`
- WHEN the control plane starts
- THEN it SHALL log at `info`
- AND it SHALL write a warning naming the ignored value

### Requirement: OBS-CPL-12 -- Managed Cluster Self-Check Health Gauges

When OTLP metrics are enabled (OBS-CPL-01), the control plane SHALL export the
on-cluster self-check verdict (`managed-cluster-self-healthcheck.spec.md`,
PLAT-HLTH-07) as OpenTelemetry gauges so operators can alert on degraded or
failing clusters:

| Metric | Attributes | Description |
|--------|------------|-------------|
| `hypershell.managed_cluster.health` | `managed_cluster` | The overall rollup encoded as a bounded numeric state (for example `2` healthy, `1` degraded, `0` failing) |
| `hypershell.managed_cluster.health.check` | `managed_cluster`, `check` | Per-check condition status encoded as a bounded numeric state (for example `1` pass, `0` fail), one series per check name |

`managed_cluster` SHALL be `HYPERSHELL_MANAGED_CLUSTER_NAME` and `check` SHALL be
a value from the bounded check-name enumeration (PLAT-HLTH-02). The gauges SHALL
carry only these low-cardinality attributes and SHALL respect the telemetry
privacy and cardinality rules of OBS-CPL-06: no raw resource identifier, secret,
endpoint, or free-text message SHALL appear as a label or metric value. A consumer
SHALL deduplicate control-plane replicas with `max by` or `group by`, not `sum`.
When the managed-cluster name is empty, the control plane SHALL NOT export either
gauge. When OTLP metrics are disabled, the gauges SHALL NOT be exported while the
self-check loop and its hub reporting still run (PLAT-HLTH-07).

**Verification:** Start the control plane with a collector endpoint and drive the
self-check loop through a healthy and a failing verdict; confirm the overall gauge
and one per-check series track the verdict, labeled only by cluster name and the
bounded check name, with no identifier or message label.

#### Scenario: OBS-CPL-12.01 -- Verdict exported as bounded gauges

- GIVEN the OTel SDK is initialized with metrics export enabled
- AND the control plane computed a failing verdict with a failed OIDC check
- WHEN the self-check run completes
- THEN `hypershell.managed_cluster.health` SHALL report the failing rollup state labeled by `managed_cluster`
- AND `hypershell.managed_cluster.health.check` SHALL report the OIDC check state labeled by `managed_cluster` and `check`
- AND no raw resource identifier, secret, or message SHALL appear as a label

#### Scenario: OBS-CPL-12.02 -- No health gauges without metrics or a cluster name

- GIVEN the self-check loop runs
- WHEN OTLP metrics are disabled, or `HYPERSHELL_MANAGED_CLUSTER_NAME` is empty
- THEN neither health gauge SHALL be exported
- AND the self-check loop and its hub reporting SHALL still run

### Requirement: OBS-CPL-13 -- Gateway Sandbox Population and Fleet Aggregation

The control plane SHALL export these per-gateway sandbox metrics over OTLP
(OBS-CPL-01):

| OTel instrument | Prometheus series | Type | Attributes |
| --- | --- | --- | --- |
| `gateway.sandbox.total` | `gateway_sandbox_total` | Gauge | `gateway_namespace`, `hypershell.cluster_id` |
| `gateway.sandbox.lifetime` | `gateway_sandbox_lifetime_seconds` (`_bucket`, `_sum`, `_count`) | Histogram, unit `s` | `gateway_namespace`, `hypershell.cluster_id` |

**Sandbox population.** The sandbox population of a control plane is every
sandbox whose owning gateway namespace, resolved by the sandbox ownership rule
(`platform/openshell-gateway-sandbox-count.spec.md` OSG-SBX-08), is a gateway
namespace that this instance manages. The population includes the sandboxes in
gateway namespaces (`shared` mode) and in workspace namespaces
(`openshell-{id-suffix}-{workspace}`, `managed` mode). `gateway.sandbox.total`,
`gateway.sandbox.ready` (OBS-CPL-10), `gateway.sandbox.lifetime`, and the
attention gauges (OBS-CPL-07, `platform/gateway-sandbox-attention-status.spec.md`
OBS-SBXA-05) SHALL use this population.

- `gateway.sandbox.total` SHALL emit one series for each gateway namespace that
  this instance manages, including gateway namespaces with zero sandboxes. Its
  value SHALL be the number of provisioned Sandbox custom resources (active or
  not) whose owning gateway namespace is that namespace. The gauge SHALL NOT emit
  a series for a workspace namespace.
- `gateway.sandbox.lifetime` SHALL record each observation with the owning
  gateway namespace of the sandbox. Recording rules for the lifetime are in
  `web-console/usage-dashboard.spec.md` WEB-USE-08.
- Sandboxes in an orphaned workspace namespace (OSG-SBX-08) are not in the
  population. When they are active, they SHALL count in
  `gateway.sandbox.orphaned` (OBS-SBXA-01).

**Gateway namespace attribute.** The `gateway_namespace` attribute SHALL carry
the owning gateway namespace (`openshell-{id-suffix}`). The metrics SHALL NOT
carry a `namespace` attribute. The scrape target of a collector adds its own
`namespace` label; the `gateway_namespace` name does not collide with it, so the
gateway namespace keeps the same label name for every scrape configuration. It
is also the label name of the API-server per-gateway gauge
(`platform/gateway-managed-cluster-attribution.spec.md` GTW-ATTR-02). The number
of `gateway_namespace` values is bounded by the number of gateways on the
cluster. These two metrics are the only control-plane metrics with a per-gateway
attribute.

Series recorded before a control plane exported `gateway_namespace` carry the
earlier `namespace` label instead. Consumers SHALL NOT rewrite those series into
`gateway_namespace`; scoped queries do not match them, and fleet totals over
past days can read low, until they leave the retention window or the selected
range. Current values are correct once every control plane of the instance
exports `gateway_namespace`.

**Fleet aggregation.** A consumer that adds control-plane gauges across replicas
or clusters SHALL first deduplicate the replica copies of each entity with `max`
over the entity labels of the gauge, and then apply the fleet operation:

| Gauge class | Prometheus series | Entity labels | Fleet operation |
| --- | --- | --- | --- |
| Per-gateway count | `gateway_sandbox_total` | `hypershell_cluster_id`, `gateway_namespace` | `sum` |
| Per-cluster count | `gateway_sandbox_ready`, `gateway_sandbox_idle`, `gateway_sandbox_orphaned`, `gateway_sandbox_expiring`, `gateway_certificate_valid`, `gateway_certificate_expired`, `gateway_certificate_unavailable`, `oidc_client_synced`, `oidc_client_expected`, `hypershell_reconciliation_resources_total`, `hypershell_stale_resource_status_count` | `hypershell_cluster_id` | `sum` |
| Per-cluster minimum or flag | `gateway_certificate_days_to_expiry_min`, `oidc_client_keycloak_connected`, and the source-available flags (`*_source_available`) | `hypershell_cluster_id` | `min` |

For example, the fleet provisioned-sandbox count is:

```promql
sum(max by (hypershell_cluster_id, gateway_namespace) (gateway_sandbox_total{<selector>}))
```

`<selector>` holds the instance matcher of the metrics source
(`platform/gateway-metrics-dashboard.spec.md` OBS-GMD-09) and, for a scoped
caller, a `gateway_namespace` matcher for the caller's authorized gateways. A
consumer whose query covers more than one HyperShell instance (for example the
fleet dashboard) SHALL keep its instance label in both the inner and the outer
aggregation.

**Verification:** Control-plane unit tests SHALL cover the sandbox ownership
rule, `gateway.sandbox.total` and `gateway.sandbox.ready` for sandboxes in a
gateway namespace and in two workspace namespaces of the same gateway, and an
orphaned workspace namespace. A kind E2E test SHALL create one sandbox on a
`managed` mode gateway and assert that `gateway_sandbox_total` for that gateway
namespace is `1`.

#### Scenario: OBS-CPL-13.01 -- Workspace-namespace sandboxes count for the owning gateway

- GIVEN `shared` mode gateway namespace `openshell-ef4a6f126afad10a` has 3 Sandbox resources
- AND `managed` mode gateway namespace `openshell-e51b8e35dd7241ce` has 0 Sandbox resources
- AND its workspace namespaces `openshell-e51b8e35dd7241ce-default` and `openshell-e51b8e35dd7241ce-team` have 2 and 1 Sandbox resources
- AND all 6 sandboxes are Ready
- WHEN the control plane exports the sandbox metrics
- THEN `gateway_sandbox_total{gateway_namespace="openshell-ef4a6f126afad10a"}` SHALL be `3`
- AND `gateway_sandbox_total{gateway_namespace="openshell-e51b8e35dd7241ce"}` SHALL be `3`
- AND no `gateway_sandbox_total` series SHALL exist for either workspace namespace
- AND `gateway_sandbox_ready` SHALL be `6`

#### Scenario: OBS-CPL-13.02 -- Managed gateway with one Ready sandbox

- GIVEN a `managed` mode gateway has one Ready sandbox in its workspace namespace
- WHEN the control plane exports the sandbox metrics
- THEN `gateway_sandbox_total` for that gateway namespace SHALL be `1`
- AND that sandbox SHALL contribute `1` to `gateway_sandbox_ready`

#### Scenario: OBS-CPL-13.03 -- Orphaned workspace namespace

- GIVEN workspace namespace `openshell-0123456789abcdef-default` has 2 active sandboxes
- AND gateway namespace `openshell-0123456789abcdef` does not exist on the cluster
- WHEN the control plane exports the sandbox metrics
- THEN those sandboxes SHALL NOT contribute to `gateway_sandbox_total` or `gateway_sandbox_ready`
- AND they SHALL contribute `2` to `gateway_sandbox_orphaned`

#### Scenario: OBS-CPL-13.04 -- Replica copies are deduplicated before the sum

- GIVEN two control-plane replicas for `hypershell_cluster_id="cluster-a"` each export `gateway_sandbox_total` with value `3` for gateway namespace `A` and `1` for gateway namespace `B`
- AND a control plane for `hypershell_cluster_id="cluster-b"` exports `2` for gateway namespace `C`
- WHEN a consumer evaluates the fleet provisioned-sandbox count
- THEN the result SHALL be `6`

#### Scenario: OBS-CPL-13.05 -- Gateway namespace survives the collector scrape

- GIVEN Prometheus scrapes the OTel collector in namespace `hypershell-observability` without honoring exported labels
- WHEN the control plane exports `gateway_sandbox_total` for gateway namespace `openshell-ef4a6f126afad10a`
- THEN the Prometheus series SHALL carry `gateway_namespace="openshell-ef4a6f126afad10a"`

## Design Decisions

| Decision | Rationale |
| --- | --- |
| Same OTel environment variables as the API server | Consistency across the platform; operators configure both components the same way |
| Opt-in by collector-endpoint presence | Zero overhead when no collector is configured; no code change needed to enable in production |
| Parent-based trace-id-ratio sampler | Preserves upstream sampling decisions; only root spans are subject to the ratio |
| SDK init in main() before goroutines | The control plane has no framework plugin system; explicit init is the simplest correct approach |
| One span per reconcile Handle() | The reconciler is the unit of work; sub-spans for gRPC and K8s calls nest naturally as children |
| gRPC client interceptors on the shared connection | Every service client created from the connection inherits instrumentation without per-call changes |
| otelhttp transport wrapper for client-go | Instruments all Kubernetes API calls transparently without modifying reconciler code |
| Bounded span names by kind, not resource ID | Keeps Jaeger grouping useful and prevents cardinality explosion across large deployments |
| Resource ID as a span attribute, not a span name | Enables per-trace debugging without inflating the span-name namespace |
| Queue depth and wait use the shared reconcile queue | One bounded resource-kind label covers each shared reconcile queue without resource identifiers |
| OTLP/gRPC on port 4317 for the control plane | Matches the API server's transport; the development Jaeger exposes 4317 for OTLP/gRPC |
| `gateway_namespace` attribute on per-gateway sandbox metrics | A `namespace` attribute collides with the scrape-target `namespace` label. Without `honor_labels`, Prometheus renames it to `exported_namespace`, so queries would need a different label for each scrape configuration. A distinct name works for every scrape configuration and matches the API-server gauge. |
| Deduplicate by entity labels, then sum | Each replica exports a copy of every series. A plain `sum` counts the copies; a `max` over too few labels keeps only the largest entity. Deduplicating by exactly the labels that identify one entity removes only the copies. |
| Reconcile-trace to request-trace correlation via span links | Reconciliation is asynchronous; the correlation mechanism (span links, trace-context persistence) is defined in `platform/reconcile-trace-correlation.spec.md` |

## Primary Basis

- `platform/api-server-observability.spec.md` (HYPERSHELL-26)
- `web-console/tracing.spec.md` (HYPERSHELL-27)
- `platform/control-plane.spec.md`
- `standards/security/security.spec.md`
- `platform/local-development.spec.md` (development Jaeger, `KIND_JAEGER`)
- [OpenTelemetry Go](https://opentelemetry.io/docs/languages/go/)
- [OpenTelemetry semantic conventions](https://opentelemetry.io/docs/concepts/semantic-conventions/)
- [OpenTelemetry SDK environment variables](https://opentelemetry.io/docs/specs/otel/configuration/sdk-environment-variables/)
- [W3C Trace Context](https://www.w3.org/TR/trace-context/)
