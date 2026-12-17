# Gateway Metrics Dashboard

**Status:** Active
**Applies to:** `components/api-server` Prometheus metrics endpoint, `components/web-console` BFF (including its metrics sources and query aggregation) and SPA, `packages/gateway-management-ui` shared component library, `deploy/base` and `deploy/kind` Kubernetes manifests

## Purpose

Expose the live count of Gateway instances by phase - Pending, Provisioning, Running, Degraded, and Failed - as a Prometheus metric and a reusable React component, so operators can assess fleet-wide gateway health without querying Prometheus directly. The metric is collected by a custom Prometheus Collector in the API server that queries the database on each scrape; it is scraped by a Prometheus instance deployed alongside the platform; and it is surfaced to browser code through a BFF proxy route that shields the browser from direct Prometheus access.

This specification covers the metrics pipeline end to end: the API server collector, Prometheus deployment and scrape configuration, the BFF metrics route, the `GatewayMetricsDashboard` shared component, the `/metrics` SPA route, and the Kubernetes manifests required to deploy and operate the pipeline on any cluster.

### Relationship to the operational dashboard

The widgetized **operational dashboard** at `/dashboard` is specified separately in `web-console/operational-dashboard.spec.md`. That surface loads gateway phase counts from the same BFF route (`GET /api/metrics/gateways`) and maps phases to display-status buckets (`healthy`, `provisioning`, `degraded`, `failed`). The counts are scoped to the signed-in user (OBS-GMD-05, WEB-OPS-04): a `platform:admin` caller gets fleet-wide counts from Prometheus `hypershell_gateways_total`, and any other authenticated caller gets counts calculated only from the gateways they are authorized to see.

`GatewayMetricsDashboard` remains the canonical embeddable component for raw phase counts. The web console exposes Prometheus phase counts at `/metrics`. The operational dashboard and `GatewayMetricsDashboard` share the Prometheus pipeline but present different widgets and layouts.

## Requirements

### Requirement: OBS-GMD-01 -- Gateway Phase Metric

The API server SHALL expose a custom Prometheus Collector named `hypershell_gateways_total` with a `phase` label that reports the current count of Gateway instances in each known lifecycle phase. The canonical phase vocabulary SHALL be owned by `components/api-server/pkg/gatewayhealth` (single source of truth shared with the control plane); the web console mirrors it via `gatewayCanonicalPhaseStrings` in `@openshift-online/hypershell-gateway-management-ui`. See `platform/gateway-phase-vocabulary.spec.md`. The BFF metrics route and this collector SHALL emit every phase in that vocabulary on every scrape/response, even when a phase count is zero.

The Collector SHALL query the database once per scrape via `CountByPhase` - a single `SELECT phase, count(*) FROM gateways GROUP BY phase` - and emit one `GaugeValue` sample per phase. All five canonical phases SHALL be emitted on every scrape, even when a phase count is zero, so Prometheus never observes a gap in the series.

When the database query fails, the Collector SHALL emit a `prometheus.NewInvalidMetric` so the scrape registers as failed and the error is surfaced to Prometheus rather than silently dropped.

The Collector SHALL be registered exactly once using `sync.Once`; subsequent calls to `RegisterGatewayMetrics` SHALL be no-ops.

#### Scenario: OBS-GMD-01.01 -- All phases emitted on a healthy scrape

- GIVEN the API server is running with a reachable database
- WHEN Prometheus scrapes `GET :4433/metrics`
- THEN the response SHALL contain `hypershell_gateways_total{phase="Pending"}`, `hypershell_gateways_total{phase="Provisioning"}`, `hypershell_gateways_total{phase="Running"}`, `hypershell_gateways_total{phase="Degraded"}`, and `hypershell_gateways_total{phase="Failed"}`
- AND each value SHALL equal the current count of Gateways in that phase

#### Scenario: OBS-GMD-01.02 -- Zero-count phases still appear

- GIVEN no Gateways are in the `Failed` phase
- WHEN Prometheus scrapes the metrics endpoint
- THEN `hypershell_gateways_total{phase="Failed"}` SHALL be present with value `0`

#### Scenario: OBS-GMD-01.03 -- Database error surfaces as a scrape failure

- GIVEN the database is unreachable at scrape time
- WHEN Prometheus scrapes the metrics endpoint
- THEN the scrape SHALL record a failure rather than silently returning stale or absent data

---

### Requirement: OBS-GMD-02 -- Metrics Server Reachability

The API server metrics HTTP server SHALL bind to `0.0.0.0:4433` so it is reachable from Prometheus running in a separate pod.

The default framework bind address (`localhost:4433`) restricts the metrics server to the pod's loopback interface and makes it unreachable from any other pod. The `--metrics-server-bindaddress=0.0.0.0:4433` flag SHALL be set in the API server Deployment manifest to override this default.

The `/metrics` path SHALL remain unauthenticated, consistent with the existing `auth-bypass-paths` configuration.

#### Scenario: OBS-GMD-02.01 -- Prometheus can reach the metrics endpoint

- GIVEN the API server Deployment includes `--metrics-server-bindaddress=0.0.0.0:4433`
- WHEN Prometheus sends `GET http://hypershell-api-server:4433/metrics` from another pod
- THEN the API server SHALL respond with HTTP 200 and the Prometheus text format

#### Scenario: OBS-GMD-02.02 -- Metrics endpoint requires no authentication

- GIVEN a request arrives at `/metrics` without an `Authorization` header
- WHEN the API server handles the request
- THEN it SHALL respond with HTTP 200 and SHALL NOT redirect to login or return 401

---

### Requirement: OBS-GMD-03 -- Prometheus Operator and Instance

Every cluster to which HyperShell is deployed SHALL include a Prometheus Operator and a Prometheus instance capable of scraping the `hypershell_gateways_total` metric without requiring cluster-specific manual configuration.

The pinned Prometheus Operator bundle SHALL be applied by `deploy/kind/infrastructure/kustomization.yaml` as a cluster-level infrastructure dependency before application manifests, in the same layer as cert-manager.

A `Prometheus` CR, a `ServiceAccount`, a `ClusterRole`, and a `ClusterRoleBinding` SHALL be declared in `deploy/base/prometheus/` and applied as application-level resources. The `Prometheus` CR SHALL:

- Use the `prometheus` `ServiceAccount`
- Set `runAsNonRoot: true` with a non-zero `runAsUser`
- Scope `serviceMonitorSelector` to `matchLabels: app: hypershell-api-server`
- Scope `serviceMonitorNamespaceSelector` to `hypershell-system`
- Retain data for `7d` (default; sufficient for operational dashboard Prometheus range trends including gateway fleet totals and hub cluster utilization; see `platform/gateway-fleet-total-trend.spec.md` OBS-GFT-01 and `platform/hub-cluster-utilization-trends.spec.md` OBS-HCUT-01)
- Request persistent storage via a `volumeClaimTemplate`

The `ClusterRole` SHALL grant `get`, `list`, and `watch` on `nodes`, `nodes/metrics`, `services`, `endpoints`, `pods`, `configmaps`, `ingresses`, and the monitoring CRDs (`servicemonitors`, `podmonitors`, `prometheusrules`), and `GET` on the `/metrics` non-resource URL.

#### Scenario: OBS-GMD-03.01 -- Fresh cluster receives a working Prometheus stack

- GIVEN a cluster with no pre-existing Prometheus installation
- WHEN `deploy/kind/infrastructure` and `deploy/base` are applied
- THEN the Prometheus Operator SHALL be running
- AND a Prometheus instance SHALL be running in `hypershell-system`
- AND it SHALL successfully scrape `hypershell_gateways_total` from the API server

---

### Requirement: OBS-GMD-04 -- ServiceMonitor Scrape Configuration

A `ServiceMonitor` resource named `hypershell-api-server` SHALL exist in `hypershell-system` and SHALL be included in the base kustomization so it is applied to every cluster. The `ServiceMonitor` SHALL:

- Select Services with label `app: hypershell-api-server`
- Scrape the named port `metrics` at path `/metrics` over plain HTTP
- Use a scrape interval of `30s`

The named port `metrics` on the `hypershell-api-server` Service SHALL map to port `4433` on the pod, matching `OBS-GMD-02`.

#### Scenario: OBS-GMD-04.01 -- ServiceMonitor is applied as part of base

- GIVEN `deploy/base/kustomization.yaml` references `servicemonitor.yaml`
- WHEN kustomize builds the base
- THEN the `ServiceMonitor` resource SHALL be included in the rendered manifests

#### Scenario: OBS-GMD-04.02 -- Prometheus discovers and scrapes the API server

- GIVEN the `ServiceMonitor` and `Prometheus` CR are both present
- WHEN 30 seconds elapse after deployment
- THEN Prometheus SHALL have a scrape target for `hypershell-api-server:4433/metrics`
- AND `hypershell_gateways_total` SHALL appear in Prometheus's TSDB

---

### Requirement: OBS-GMD-05 -- BFF Metrics Proxy Route

The web-console BFF SHALL expose `GET /api/metrics/gateways` as a same-origin proxy route that queries Prometheus and returns the `hypershell_gateways_total` phase counts as JSON. The browser SHALL never contact Prometheus directly.

The BFF SHALL accept a `PROMETHEUS_URL` environment variable (validated as an HTTP or HTTPS origin, no credentials, no path) defaulting to `http://127.0.0.1:9090`. The BFF SHALL accept a `PROMETHEUS_QUERY_TIMEOUT_MS` environment variable (integer milliseconds, 100–120000) defaulting to `10000`. Every `/api/metrics/*` route SHALL query `GET {source}/api/v1/query` (and `query_range` where a trend is defined) with the configured timeout, where `{source}` is the metrics source assigned to each series by OBS-GMD-09. API-server series, including `hypershell_gateways_total`, are read from `PROMETHEUS_URL`.

The response SHALL be `{ "counts": { "Running": N, "Provisioning": N, "Degraded": N, "Failed": N } }` where each value is an integer. Phases absent from the Prometheus response SHALL NOT be omitted from the JSON; the client is responsible for defaulting absent phases to zero.

When daily fleet-total history is available, the same route MAY also return optional `daily_fleet_totals` (7 UTC calendar days of fleet gateway totals) per `platform/gateway-fleet-total-trend.spec.md` OBS-GFT-03. Clients that consume only instant phase counts (`GatewayMetricsDashboard`, existing adapter logic) SHALL ignore unknown fields.

When Prometheus is unreachable or returns a non-`200` status, or when the Prometheus response body has `status != "success"`, the BFF SHALL respond with HTTP `502` and `{ "error": "Metrics unavailable", "statusCode": 502 }`. The BFF SHALL NOT propagate raw Prometheus error messages to the browser.

The `/api/metrics/gateways` route SHALL be exempt from the general `/api/*` proxy handler. It does not require a Prometheus authentication header in its current form.

When OIDC is enabled, the route SHALL apply the signed-in user's resource scope before returning counts, as required by `web-console/operational-dashboard.spec.md` WEB-OPS-04:

- A caller with `platform:admin` SHALL receive fleet-wide phase counts from Prometheus `hypershell_gateways_total`.
- Any other authenticated caller SHALL receive HTTP `200` with counts calculated only from the gateways they are authorized to see. The BFF SHALL build these counts from the RBAC-scoped HyperShell REST gateway list (`GET /api/hypershell/v1/gateways`, all pages), forwarding the caller's bearer token. The legacy `hypershell-admins` role SHALL NOT widen this scope. A caller with no authorized gateways SHALL receive zero counts, not HTTP `403`.
- Unauthenticated callers SHALL receive HTTP `401` or the standard BFF re-authentication response.

When the scoped gateway list request fails, the BFF SHALL respond with HTTP `502` and `{ "error": "Metrics unavailable", "statusCode": 502 }`, the same as a Prometheus failure.

When OIDC is disabled, no session or role is required, and the route SHALL return fleet-wide phase counts from Prometheus.

The browser SHALL NOT receive fleet-wide counts and filter them locally. The operational dashboard gateway-status widget consumes this same route (`operational-dashboard.spec.md` WEB-OPS-23). Per-user gateway visibility for the gateway collection table remains on the RBAC-scoped HyperShell REST list API (`web-console/architecture.spec.md` WEB-DATA-01).

#### Scenario: OBS-GMD-05.01 -- Successful metrics fetch

- GIVEN Prometheus is reachable at `PROMETHEUS_URL` and returns `hypershell_gateways_total` samples
- WHEN the SPA calls `GET /api/metrics/gateways`
- THEN the BFF SHALL respond with HTTP `200` and `{ "counts": { "Running": N, "Provisioning": N, "Degraded": N, "Failed": N } }`

#### Scenario: OBS-GMD-05.02 -- Prometheus unreachable

- GIVEN the BFF cannot connect to Prometheus within the configured query timeout
- WHEN the SPA calls `GET /api/metrics/gateways`
- THEN the BFF SHALL respond with HTTP `502` and `{ "error": "Metrics unavailable", "statusCode": 502 }`
- AND no Prometheus error detail SHALL appear in the response body

#### Scenario: OBS-GMD-05.03 -- Prometheus returns a non-success status

- GIVEN Prometheus is reachable but returns `{ "status": "error", ... }`
- WHEN the BFF processes the response
- THEN the BFF SHALL respond with HTTP `502` and `{ "error": "Metrics unavailable", "statusCode": 502 }`

#### Scenario: OBS-GMD-05.04 -- Authenticated non-admin receives counts for authorized gateways only

- GIVEN OIDC is enabled and the caller has only `hypershell-users`
- AND the caller is authorized for a subset of gateways
- WHEN the SPA calls `GET /api/metrics/gateways`
- THEN the BFF SHALL respond with HTTP `200`
- AND the phase counts SHALL be calculated only from the caller's authorized gateways (WEB-OPS-04.03)
- AND the BFF SHALL NOT query Prometheus for fleet-wide counts

#### Scenario: OBS-GMD-05.05 -- Dashboard administrator can fetch gateway phase counts

- GIVEN OIDC is enabled and the caller has `platform:admin`
- AND Prometheus returns successful `hypershell_gateways_total` samples
- WHEN the SPA calls `GET /api/metrics/gateways`
- THEN the BFF SHALL respond with HTTP `200`

---

### Requirement: OBS-GMD-06 -- Dashboard Component

The `gateway-management-ui` shared library SHALL export a `GatewayMetricsDashboard` React component that renders the `hypershell_gateways_total` phase counts as five PatternFly `Card` components inside a `Gallery`.

Each card SHALL display the phase name (localized via `react-intl`) in the PatternFly semantic status color for that phase, the numeric count in a large heading, and a pluralized gateway count label. The phase-to-color mapping SHALL be:

| Phase        | PatternFly token                                  |
| ------------ | ------------------------------------------------- |
| Pending      | `--pf-t--global--color--status--info--default`    |
| Running      | `--pf-t--global--color--status--success--default` |
| Provisioning | `--pf-t--global--color--status--info--default`    |
| Degraded     | `--pf-t--global--color--status--warning--default` |
| Failed       | `--pf-t--global--color--status--danger--default`  |

The component SHALL use TanStack Query with `queryKey: ["gateways", "metrics"]` and SHALL refetch every `30_000` ms to stay aligned with the Prometheus scrape interval.

While loading, the component SHALL render a PatternFly `Spinner` with a localized `aria-label`. When data is available, the component SHALL render all five phase cards, defaulting absent phases from the API response to `0`.

When the query has errored or produced no data, the component SHALL follow `web-console/patterns/patterns/error-recovery.md` with a danger PatternFly `EmptyState`, as the gateway Policies tab does (`web-console/gateway-list-detail.spec.md`, WEB-GLIS-26):

- The heading SHALL be the EmptyState `titleText`, not a heading inside the body: **Couldn't load metrics**.
- The body SHALL be **The metrics couldn't be loaded. Try again.** User-facing copy SHALL NOT name Prometheus or another backing service.
- A **Retry** action SHALL call the query's `refetch`. While the query is fetching, Retry SHALL be disabled and SHALL show progress.
- When a retry succeeds, the phase cards SHALL replace the error state. When it fails, the error state SHALL stay.

All user-visible strings SHALL be declared with `defineMessages` and rendered through `FormattedMessage` or `intl.formatMessage`. No literal string SHALL appear in JSX.

#### Scenario: OBS-GMD-06.01 -- Dashboard renders all five phase cards

- GIVEN `GET /api/metrics/gateways` returns `{ counts: { Running: 5, Provisioning: 2, Degraded: 1, Failed: 0 } }`
- WHEN `GatewayMetricsDashboard` mounts
- THEN five cards SHALL be rendered, one per canonical phase, each showing the correct count
- AND the `Pending` and `Failed` cards SHALL show `0`

#### Scenario: OBS-GMD-06.02 -- Loading state shows a spinner

- GIVEN the query has not yet resolved
- WHEN `GatewayMetricsDashboard` renders
- THEN a spinner with a localized `aria-label` SHALL be visible
- AND no phase cards SHALL be rendered

#### Scenario: OBS-GMD-06.03 -- Error state shows a titled danger empty state with retry

- GIVEN `GET /api/metrics/gateways` returns HTTP `502`
- WHEN `GatewayMetricsDashboard` renders after the error
- THEN a danger empty state SHALL be shown whose title is "Couldn't load metrics"
- AND it SHALL offer an enabled **Retry** action
- AND no phase cards SHALL be rendered
- AND the visible text SHALL NOT mention Prometheus

#### Scenario: OBS-GMD-06.04 -- Dashboard auto-refetches

- GIVEN `GatewayMetricsDashboard` is mounted and has rendered successfully
- WHEN 30 seconds elapse
- THEN TanStack Query SHALL re-issue `GET /api/metrics/gateways`
- AND the displayed counts SHALL update to reflect the new response

#### Scenario: OBS-GMD-06.05 -- Retry in progress, then success

- GIVEN `GatewayMetricsDashboard` shows the error state
- WHEN the user activates **Retry**
- THEN `GET /api/metrics/gateways` SHALL be requested again
- AND **Retry** SHALL be disabled and show progress while the request is in flight
- AND when the request succeeds, the five phase cards SHALL replace the error state

#### Scenario: OBS-GMD-06.06 -- Failed retry keeps the error state

- GIVEN `GatewayMetricsDashboard` shows the error state
- WHEN the user activates **Retry** and `GET /api/metrics/gateways` returns HTTP `502` again
- THEN the error state SHALL stay visible with an enabled **Retry** action

---

### Requirement: OBS-GMD-07 -- BFF Metrics Route Registration

The BFF SHALL recognise `/dashboard` and `/metrics` as valid SPA shell routes (returning `index.html` for direct navigation and refresh) alongside `/`, `/gateways`, `/login`, `/gateways/new`, and `/gateways/:gatewayId`.

When OIDC is enabled, browser navigations to `/metrics` SHALL require dashboard-operator authorization (WEB-OPS-04). Non-admin users SHALL be redirected to `/`. The SPA route module for `/metrics` SHALL wrap `GatewayMetricsDashboard` in the shared route permission gate (`web-console/architecture.spec.md` WEB-AUTH-05) with the dashboard-operator access rule. The gate values are:

- **Area:** gateway metrics.
- **Signed-out explanation:** the same as the dashboard-operator dashboards (REL-DASH-04): the dashboard is available to platform administrators and dashboard viewers.
- **No-role explanation:** the user doesn't have access to gateway metrics; they are available to platform administrators and dashboard viewers; ask a platform administrator for the `dashboard:viewer` role.
- **Next action:** a link to the operational dashboard (`/dashboard`).

The `route-contract.json` file SHALL declare `"dashboard": "dashboard"` and `"metrics": "metrics"` so the BFF and SPA share a single source of truth for each path.

Which React component renders at `/dashboard` is defined by `web-console/operational-dashboard.spec.md` (currently `OperationalDashboardPage`). This spec requires `GatewayMetricsDashboard` at `/metrics`.

#### Scenario: OBS-GMD-07.01 -- Direct navigation to /dashboard serves the SPA shell

- GIVEN a user navigates directly to `https://console.hypershell.localhost/dashboard`
- WHEN the BFF handles the `GET /dashboard` request
- THEN it SHALL respond with `index.html` and HTTP `200`

#### Scenario: OBS-GMD-07.02 -- Direct navigation to /metrics serves GatewayMetricsDashboard

- GIVEN a user navigates directly to `https://console.hypershell.localhost/metrics`
- WHEN the BFF handles the `GET /metrics` request
- THEN it SHALL respond with `index.html` and HTTP `200`
- AND the SPA SHALL render `GatewayMetricsDashboard`

---

### Requirement: OBS-GMD-08 -- Kind Local Development Configuration

When running locally under Kind, the web-console Deployment SHALL be patched with `PROMETHEUS_URL` set to the in-cluster Prometheus service address (`http://prometheus-operated.hypershell-system.svc.cluster.local:9090`) so the BFF metrics route resolves without manual configuration.

This patch SHALL live in `deploy/kind/kustomization.yaml` alongside the existing web-console OIDC patch. It SHALL NOT appear in `deploy/base` because the Prometheus service address is environment-specific.

Kind runs one cluster, so its Prometheus already holds every control-plane and gateway series. The Kind configuration SHALL leave `FLEET_PROMETHEUS_URL` (OBS-GMD-09) unset.

#### Scenario: OBS-GMD-08.01 -- BFF resolves Prometheus in Kind

- GIVEN the Kind cluster is running with `make kind-up`
- WHEN the BFF handles `GET /api/metrics/gateways`
- THEN it SHALL forward the query to `http://prometheus-operated.hypershell-system.svc.cluster.local:9090`
- AND `GET /api/metrics/gateways` SHALL return live phase counts from Prometheus

---

### Requirement: OBS-GMD-09 -- BFF Fleet Metrics Source

Each physical cluster runs its own Prometheus, which scrapes only the control
planes and gateways on that cluster. A HyperShell instance can have managed
clusters on several physical clusters. The API-server metrics come from the
database and cover every gateway of the instance, but the control-plane and
gateway-native series of an instance are spread across the Prometheus instances
of its physical clusters. The BFF SHALL support an optional **fleet metrics
source**: a Prometheus-compatible query endpoint that holds the control-plane and
gateway-native series of every physical cluster, with an instance label on each
series.

The BFF SHALL accept these settings:

| Setting | Required | Accepted values | Default and omission behavior |
| --- | --- | --- | --- |
| `FLEET_PROMETHEUS_URL` | No | HTTP or HTTPS origin, no credentials, no path (same validation as `PROMETHEUS_URL`) | When omitted, the BFF reads every series in the table below from `PROMETHEUS_URL`, scoped by `PROMETHEUS_NAMESPACE` when it is set |
| `FLEET_PROMETHEUS_TOKEN_FILE` | No | Path of a file that holds a bearer token | When omitted, the BFF sends no `Authorization` header to the fleet source |
| `FLEET_PROMETHEUS_CA_FILE` | No | Path of a file that holds a PEM CA bundle | When omitted, the BFF uses the default trust store |
| `FLEET_PROMETHEUS_INSTANCE_LABEL` | No | Prometheus label name (`[a-zA-Z_][a-zA-Z0-9_]*`) | `hypershell_instance` |
| `FLEET_PROMETHEUS_INSTANCE` | Yes, when `FLEET_PROMETHEUS_URL` is set | 1 to 63 characters, lowercase letters, digits, and `-`, starting and ending with a letter or digit (for example `hyp2`) | None. Setting `FLEET_PROMETHEUS_URL` without it is a configuration error |

The token and CA files follow the same rules as `CLUSTER_PROMETHEUS_TOKEN_FILE`
and `CLUSTER_PROMETHEUS_CA_FILE`: the BFF SHALL read them again for each request,
SHALL require an `https` `FLEET_PROMETHEUS_URL` when either file is set (else a
configuration error at startup), SHALL NOT follow redirects with the token, and
SHALL NOT log file paths, token values, or credential errors with their values.
`FLEET_PROMETHEUS_TOKEN_FILE`, `FLEET_PROMETHEUS_CA_FILE`,
`FLEET_PROMETHEUS_INSTANCE`, or `FLEET_PROMETHEUS_INSTANCE_LABEL` set without
`FLEET_PROMETHEUS_URL` SHALL be a configuration error that names the setting.

When `FLEET_PROMETHEUS_URL` is set, the BFF SHALL read these series from the
fleet source:

| Route | Series read from the fleet source |
| --- | --- |
| `GET /api/metrics/gateway-sandboxes` and `GET /api/homepage/platform-overview` | `gateway_sandbox_orphaned`, `gateway_sandbox_expiring`, `gateway_sandbox_idle` |
| `GET /api/metrics/certificate-health` | `gateway_certificate_*` |
| `GET /api/metrics/oidc-client-sync` | `oidc_client_*` |
| `GET /api/metrics/control-plane-reconciliation` | Every series of the route |
| `GET /api/metrics/resource-readiness` | `gateway_sandbox_ready`, `gateway_sandbox_ready_source_available`, `gateway_sandbox_total` |
| `GET /api/metrics/usage/gateways` | `openshell_server_grpc_requests_total`, `openshell_server_http_requests_total` |
| `GET /api/metrics/usage/sandboxes` | `gateway_sandbox_total` |
| `GET /api/metrics/usage/sandbox-lifetime` | `gateway_sandbox_lifetime_seconds_*` |
| Cost routes (`web-console/cost-dashboard.spec.md`) | The gateway request series used to find unused gateways |

This specification calls the source of the series in this table the **metrics
source for control-plane and gateway series**: the fleet source when
`FLEET_PROMETHEUS_URL` is set, and otherwise `PROMETHEUS_URL`.

When the BFF reads these series from `PROMETHEUS_URL` and `PROMETHEUS_NAMESPACE`
is set, it SHALL scope control-plane series with
`k8s_namespace_name="<PROMETHEUS_NAMESPACE>"`, the OTLP resource label every
control-plane series carries (`platform/control-plane-observability.spec.md`
OBS-CPL-07, `platform/gateway-sandbox-attention-status.spec.md` OBS-SBXA-06).
Gateway request series carry the gateway namespace, not the instance namespace,
so they take only the caller scoping of the route, as before this requirement.

API-server series (for example `hypershell_gateways_total` and
`hypershell_gateways_active_sandboxes_total`) SHALL stay on `PROMETHEUS_URL`.
Cluster capacity series SHALL stay on `CLUSTER_PROMETHEUS_URL`, and cost
recording rules SHALL stay on `COST_PROMETHEUS_URL`.

**Instance scope.** The BFF SHALL add the matcher
`<FLEET_PROMETHEUS_INSTANCE_LABEL>="<FLEET_PROMETHEUS_INSTANCE>"` to every series
selector of every fleet query, including each operand of `or` and of binary
expressions, instant queries, and range queries. Request input from the browser
SHALL NOT change or remove this matcher. The instance matcher replaces the
`PROMETHEUS_NAMESPACE` scoping (`namespace` or `k8s_namespace_name`) for fleet
queries. Caller scoping (for example the `namespace` or `gateway_namespace`
matcher for a non-administrator's authorized gateways) SHALL still apply.

**Aggregation.** Fleet queries are scoped to one instance. Control-plane gauges
SHALL be deduplicated by their entity labels and then added across control planes
(`platform/control-plane-observability.spec.md` OBS-CPL-13). Gateway request
counters SHALL keep their existing `sum` and `count by (namespace)` forms over the
gateway namespace label; gateway namespaces are unique within an instance.

**Failure.** When `FLEET_PROMETHEUS_URL` is set and a fleet query fails, the
affected value SHALL be unavailable under the existing failure rules of its route.
The BFF SHALL NOT retry that query against `PROMETHEUS_URL`, because the result
would silently cover only part of the instance. The same applies when the fleet
source answers but holds no series for a query: the value SHALL follow the
absent-series rule of its route (unavailable, not zero, where the route defines
it so) and the BFF SHALL NOT query `PROMETHEUS_URL` for it.

#### Scenario: OBS-GMD-09.01 -- Control-plane series of every physical cluster are counted

- GIVEN `FLEET_PROMETHEUS_URL` is set and `FLEET_PROMETHEUS_INSTANCE=hyp2`
- AND the fleet source holds `gateway_sandbox_idle` with `hypershell_instance="hyp2"` from three control planes with distinct `hypershell_cluster_id` values (for `hyp2`, `hyp2-spoke1`, and `hyp2-spoke2`), with values `3`, `0`, and `5`
- AND it holds `gateway_sandbox_idle = 9` with `hypershell_instance="hyp0"`
- WHEN the BFF handles `GET /api/metrics/gateway-sandboxes`
- THEN `idle_sandboxes` SHALL be `8`

#### Scenario: OBS-GMD-09.02 -- Without a fleet source the BFF reads PROMETHEUS_URL

- GIVEN `FLEET_PROMETHEUS_URL` is not set
- WHEN the BFF handles any route in the fleet-source table
- THEN it SHALL read those series from `PROMETHEUS_URL`
- AND it SHALL scope them by `PROMETHEUS_NAMESPACE` when it is set, and by the caller scoping of the route

#### Scenario: OBS-GMD-09.03 -- Every fleet query carries the instance matcher

- GIVEN `FLEET_PROMETHEUS_URL` is set and `FLEET_PROMETHEUS_INSTANCE=hyp2`
- WHEN the BFF sends any query to the fleet source
- THEN every series selector in the query SHALL include `hypershell_instance="hyp2"`
- AND no query parameter from the browser SHALL change that matcher

#### Scenario: OBS-GMD-09.04 -- Missing instance is a configuration error

- GIVEN `FLEET_PROMETHEUS_URL` is set and `FLEET_PROMETHEUS_INSTANCE` is not set
- WHEN the BFF starts
- THEN configuration validation SHALL fail and name `FLEET_PROMETHEUS_INSTANCE`

#### Scenario: OBS-GMD-09.05 -- Token is not sent on a redirect

- GIVEN `FLEET_PROMETHEUS_URL` is an `https` origin and `FLEET_PROMETHEUS_TOKEN_FILE` is set
- WHEN the fleet source answers a query with an HTTP redirect
- THEN the BFF SHALL NOT send the token to the redirect target
- AND the affected value SHALL be unavailable

#### Scenario: OBS-GMD-09.06 -- A failed fleet query does not fall back

- GIVEN `FLEET_PROMETHEUS_URL` is set and the fleet source is unreachable
- WHEN the BFF handles `GET /api/metrics/certificate-health`
- THEN the route SHALL report certificate health as unavailable under its failure rules
- AND the BFF SHALL NOT send the certificate queries to `PROMETHEUS_URL`

#### Scenario: OBS-GMD-09.07 -- An absent fleet series is unavailable, not zero

Source: resolved gap from the spec review of this requirement; the absent-series
rules of each route (`platform/gateway-sandbox-attention-status.spec.md`
OBS-SBXA-07, `web-console/operational-dashboard.spec.md` WEB-OPS-33,
`web-console/reliability-dashboard.spec.md` REL-DASH-15) and the no-fallback
rule above.

- GIVEN `FLEET_PROMETHEUS_URL` is set and the fleet source is reachable
- AND it holds no `gateway_sandbox_idle`, `gateway_sandbox_ready`, or `oidc_client_*` series for the instance
- WHEN the BFF handles `GET /api/metrics/gateway-sandboxes`, `GET /api/metrics/resource-readiness`, and `GET /api/metrics/oidc-client-sync`
- THEN `idle_sandboxes` SHALL be omitted (OBS-SBXA-07)
- AND sandbox readiness SHALL be unavailable (WEB-OPS-33)
- AND OIDC client sync accuracy SHALL be unknown (REL-DASH-15)
- AND none of these values SHALL be reported as `0`
- AND the BFF SHALL NOT send these queries to `PROMETHEUS_URL`

#### Scenario: OBS-GMD-09.08 -- Instance label without a fleet source is a configuration error

Source: resolved gap from the spec review of this requirement; the rule above
for the other `FLEET_PROMETHEUS_*` settings.

- GIVEN `FLEET_PROMETHEUS_INSTANCE_LABEL` is set and `FLEET_PROMETHEUS_URL` is not set
- WHEN the BFF starts
- THEN configuration validation SHALL fail and name `FLEET_PROMETHEUS_INSTANCE_LABEL`

---

### Requirement: OBS-GMD-10 -- BFF Replica-Safe Aggregation

The BFF SHALL build every query that aggregates a per-entity gauge from one shared
aggregation module, with one typed helper for each gauge class:

- API-server gauges: the per-gateway, per-cluster phase, and instance scalar
  forms of `platform/gateway-managed-cluster-attribution.spec.md` GTW-ATTR-04.
- Control-plane gauges: the per-gateway, per-cluster count, and per-cluster
  minimum forms of `platform/control-plane-observability.spec.md` OBS-CPL-13.

No BFF metric module SHALL write its own deduplication expression or add replica
copies with a plain `sum`. The fleet-dashboard BFF SHALL likewise build its
aggregations from one Go helper (GTW-ATTR-05).

For one instance and the same Prometheus data, the homepage active-sandbox total
(WEB-HOME-07), the operational dashboard value and trends (WEB-OPS-06,
OBS-SBXT-04, OBS-SBXT-05), the usage dashboard active sandboxes for a platform
administrator (WEB-USE-08), and the fleet-dashboard instance total (GTW-ATTR-05)
SHALL be equal.

**Verification:** The BFF SHALL include a test for each helper that evaluates
its expression against fixture series and asserts the exact result. The fixtures
SHALL hold two replica copies of each series, two or more gateways on one managed
cluster, and two or more control planes. The BFF tests and the fleet-dashboard
tests SHALL evaluate one shared fixture and assert the same active-sandbox total.
The BFF SHALL include fleet-source tests for the instance matcher, the fallback to
`PROMETHEUS_URL` when the fleet source is not configured, and the redirect rule
(OBS-GMD-09).

#### Scenario: OBS-GMD-10.01 -- All active-sandbox surfaces agree

- GIVEN a fixture with two API-server replica copies of `hypershell_gateways_active_sandboxes_total` for gateways with `3` and `1` active sandboxes on `hyp2-spoke0` and `2` on `hyp2-spoke1`
- WHEN the homepage, the operational dashboard, the usage dashboard (platform administrator), and the fleet dashboard compute the active-sandbox total of the instance
- THEN each total SHALL be `6`

#### Scenario: OBS-GMD-10.02 -- Helpers are the only source of aggregation forms

- GIVEN a BFF metric module aggregates an API-server or control-plane gauge
- WHEN a reviewer reads the module
- THEN the module SHALL build the expression with a helper from the shared aggregation module
