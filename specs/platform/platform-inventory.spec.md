# Platform Inventory

**Status:** Active
**Applies to:** `components/api-server` managed cluster list API, `components/api-server/pkg/rbac`, `components/sdk-typescript`, `components/web-console` dashboard adapter, `packages/operational-dashboard-ui`

**Tracks:** [HYPERSHELL-278](https://redhat.atlassian.net/browse/HYPERSHELL-278)

## Purpose

Expose **platform inventory counts** - totals and breakdowns for HyperShell infrastructure resources registered in the API server - on the operational dashboard so administrators can assess platform footprint at a glance.

Version 1 sources operational dashboard inventory from Prometheus gauges emitted by API server inventory collectors and surfaced through BFF `GET /api/metrics/platform-inventory`. The underlying data still lives in the API server database; collectors query it on each Prometheus scrape.

HyperShell REST List APIs remain available for other consumers:

- `GET /api/hypershell/v1/managed_clusters` (gateway placement selection, bounded search)

This specification defines aggregation rules, dashboard-operator authorization, operational dashboard metric IDs, Prometheus collectors, the BFF proxy route, and the **Inventory summary** presentation. It does **not** add usage trend graphs.

### Relationship to other specifications

| Concern                      | Platform inventory (this spec)                                                          | Operational dashboard                                                                |
| ---------------------------- | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| Data source                  | Prometheus inventory gauges via BFF `GET /api/metrics/platform-inventory`               | Widget layout, refresh, access control                                               |
| Managed cluster placement UI | Gateway provisioning uses bounded REST list search (`web-console/architecture.spec.md`) | Inventory adapter loads Prometheus-backed aggregates                                 |
| Hub cluster nodes            | Unrelated (Prometheus kube-state-metrics; `platform/cluster-nodes.spec.md`)             | `nodes` widget counts hub-cluster Kubernetes nodes, not ManagedCluster registrations |
| Registered users             | Same Prometheus-first dashboard pattern (`platform/registered-users.spec.md`)           | Both appear on the operational overview                                              |

Prometheus gateway metrics (`platform/gateway-metrics-dashboard.spec.md`) cover gateway phase counts, not managed cluster inventory.

## Requirements

### Requirement: PLAT-INV-01 -- Inventory Resource Scope

Platform inventory version 1 SHALL cover:

| Resource       | List endpoint                             | Aggregated fields                                                                    |
| -------------- | ----------------------------------------- | ------------------------------------------------------------------------------------ |
| ManagedCluster | `GET /api/hypershell/v1/managed_clusters` | `total`, `status`, `created_at`, and the `provider/` and `region/` capability labels |

The provider and region of a managed cluster are the values of its `provider/` and `region/` capability labels (`managed-cluster-registration.spec.md`). A cluster without one of those labels counts as `unknown` for that dimension.

The adapter SHALL NOT invent counts from gateway `cluster_id` references. Only registered ManagedCluster records returned by the List API SHALL contribute to inventory metrics.

Historical trend series (`OperationalMetric.trend`) SHALL NOT be loaded in version 1.

#### Scenario: PLAT-INV-01.01 -- Inventory excludes gateway-only references

- GIVEN a gateway references a `cluster_id` that no longer exists as a ManagedCluster row
- WHEN platform inventory metrics load
- THEN the managed cluster total SHALL reflect only ManagedCluster list items
- AND the gateway reference SHALL NOT increment the count

---

### Requirement: PLAT-INV-02 -- Prometheus Inventory Metrics

The operational dashboard adapter SHALL load managed cluster inventory from BFF `GET /api/metrics/platform-inventory`, which queries Prometheus gauges emitted by API server inventory collectors on each scrape.

Managed cluster Prometheus series:

| Metric                                                                  | Meaning                                          |
| ----------------------------------------------------------------------- | ------------------------------------------------ |
| `hypershell_managed_clusters_total`                                     | Total registered managed clusters                |
| `hypershell_managed_clusters_created_last_7_days_total`                 | Clusters created in the last 7 × 24 hours (UTC)  |
| `hypershell_managed_clusters_created_last_30_days_total`                | Clusters created in the last 30 × 24 hours (UTC) |
| `hypershell_managed_clusters_inventory_total{status, provider, region}` | Cluster counts by inventory dimensions           |

The adapter SHALL map the BFF JSON response into the `managed-clusters` operational metric per PLAT-INV-04 and PLAT-INV-05. A non-success BFF response SHALL fail only the `platform-inventory` metric source (`web-console/operational-dashboard.spec.md` WEB-OPS-19).

The adapter SHALL NOT paginate HyperShell REST List APIs for dashboard inventory aggregates. REST List APIs remain authoritative for gateway placement selection and other collection workflows.

#### Scenario: PLAT-INV-02.01 -- Platform inventory BFF populates managed cluster total

- GIVEN `GET /api/metrics/platform-inventory` returns `managed_clusters.total: 150`
- WHEN `getOperationalMetrics` runs
- THEN the `managed-clusters` metric `value` SHALL be `"150"`

#### Scenario: PLAT-INV-02.02 -- Platform inventory BFF failure omits inventory metrics

- GIVEN `GET /api/metrics/platform-inventory` fails
- AND at least one other metric source succeeds
- WHEN the adapter processes the response
- THEN the `platform-inventory` source SHALL be treated as failed
- AND `managed-clusters` SHALL be omitted from the adapter response
- AND the dashboard SHALL NOT synthesize zero counts for those metrics
- AND the dashboard SHALL NOT enter the total load-error state

---

### Requirement: PLAT-INV-10 -- API Server Inventory Collectors and BFF Route

The API server SHALL register a Prometheus collector for managed cluster inventory. Each collector SHALL query the database once per scrape via an inventory snapshot DAO method and emit gauges matching PLAT-INV-02. When the database query fails, the collector SHALL emit `prometheus.NewInvalidMetric` so the scrape registers as failed.

The web-console BFF SHALL expose `GET /api/metrics/platform-inventory` as a same-origin proxy route that queries Prometheus instant vectors and scalars and returns structured JSON for managed clusters. The route SHALL use the same `PROMETHEUS_URL` and `PROMETHEUS_QUERY_TIMEOUT_MS` configuration as other `/api/metrics/*` routes.

When OIDC is enabled, the route SHALL require dashboard-operator authorization matching `web-console/operational-dashboard.spec.md` WEB-OPS-04. When Prometheus is unreachable or returns a non-success response, the BFF SHALL respond with HTTP `502` and `{ "error": "Metrics unavailable", "statusCode": 502 }`.

#### Scenario: PLAT-INV-10.01 -- Collector emits inventory gauges on scrape

- GIVEN 42 managed clusters exist with known status, provider, and region buckets
- WHEN Prometheus scrapes the API server `/metrics` endpoint
- THEN samples for `hypershell_managed_clusters_total`, `hypershell_managed_clusters_created_last_7_days_total`, `hypershell_managed_clusters_created_last_30_days_total`, and `hypershell_managed_clusters_inventory_total` SHALL be present

#### Scenario: PLAT-INV-10.02 -- BFF maps Prometheus inventory into JSON

- GIVEN Prometheus returns current inventory gauge values
- WHEN an authorized caller sends `GET /api/metrics/platform-inventory`
- THEN the BFF SHALL respond with HTTP `200` and JSON containing `managed_clusters` totals and breakdown maps

---

### Requirement: PLAT-INV-03 -- Dashboard-Operator Authorization

The managed cluster List endpoint SHALL be readable by **dashboard operators**, matching the operational dashboard audience (`web-console/operational-dashboard.spec.md` WEB-OPS-04) and registered user inventory (`platform/registered-users.spec.md` PLAT-USR-03):

- Caller holds an effective `platform:admin` RoleBinding (including JWT-synced `platform:admin` realm role), **or**
- Caller holds an effective `gateway:creator` RoleBinding (existing behavior)

Holding only the legacy Keycloak realm role `hypershell-admins` SHALL NOT grant dashboard-inventory List access when `platform:admin` is absent.

All other callers SHALL be denied List access with HTTP `403`.

The RBAC middleware SHALL treat `managed_clusters` collection List (`GET` with empty resource ID) with the same dashboard-inventory access helper used for `users`. Singleton Get authorization for this resource MAY retain the existing `gateway:creator` requirement.

#### Scenario: PLAT-INV-03.01 -- Platform admin without gateway:creator can list clusters

- GIVEN a caller with effective `platform:admin` and no `gateway:creator` binding
- WHEN the caller sends `GET /api/hypershell/v1/managed_clusters`
- THEN the API SHALL respond with HTTP `200`

#### Scenario: PLAT-INV-03.02 -- Legacy hypershell-admins role alone cannot list clusters

- GIVEN a caller presents a JWT with `hypershell-admins` and no `platform:admin` or `gateway:creator` binding
- WHEN the caller sends `GET /api/hypershell/v1/managed_clusters`
- THEN the API SHALL respond with HTTP `403`

#### Scenario: PLAT-INV-03.03 -- Gateway owner without creator cannot list clusters

- GIVEN a caller with only `gateway:owner` on one gateway
- WHEN the caller sends `GET /api/hypershell/v1/managed_clusters`
- THEN the API SHALL respond with HTTP `403`

---

### Requirement: PLAT-INV-04 -- Status and Dimension Mapping

Inventory breakdowns SHALL use **exact** API field values as bucket keys after trimming leading and trailing ASCII whitespace. Mapping SHALL NOT reinterpret lifecycle phases from other resources.

| Field                 | Bucket key when absent | Display label rule                                                                                                                                        |
| --------------------- | ---------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `status`              | `unknown`              | Localize `unknown` as **Unknown**; otherwise show the API value verbatim                                                                                  |
| `provider` (clusters) | `unknown`              | Show the API value verbatim (providers are operator-defined strings such as `aws`, `gcp`, `ibm`, `openshift`)                                             |
| `region` (clusters)   | `unknown`              | Placement donut keys SHALL be `{region} ({provider})` using PLAT-INV-04 bucket keys for each field (for example `us-east-1 (aws)`, `unknown (openshift)`) |

Status donut widgets SHALL render only buckets with count greater than zero. When more than five distinct non-zero status buckets exist for a resource kind, the status donut widget for that kind SHALL NOT render segments (the widget shell remains; the inventory summary still shows the total).

Provider breakdown SHALL appear in the `managed-cluster-providers` donut widget (PLAT-INV-07). Region breakdown SHALL appear in the `managed-cluster-regions` donut widget (PLAT-INV-07).

#### Scenario: PLAT-INV-04.01 -- Null status aggregates to unknown

- GIVEN two managed clusters where one has `status: "Ready"` and one omits `status`
- WHEN inventory metrics are computed
- THEN the `managed-clusters` metric `inventoryStatus` SHALL include buckets `Ready: 1` and `unknown: 1`
- AND the inventory summary total SHALL be `2`

---

### Requirement: PLAT-INV-05 -- Operational Dashboard Metrics

The host `DashboardControlPlane` adapter SHALL populate this connected metric:

| Metric ID          | `value`                                      | Additional fields                                                                                    |
| ------------------ | -------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| `managed-clusters` | Total managed cluster count (decimal string) | `inventoryStatus`, `createdLast7Days`, `createdLast30Days`, `inventoryProviders`, `inventoryRegions` |

Metrics SHALL NOT include `trend`, `unit`, `total`, or gateway-style `status` buckets (`healthy`, `provisioning`, `degraded`, `failed`) in version 1.

`OperationalMetric` SHALL gain optional fields:

- `inventoryStatus?: Record<string, number>` - per-status bucket counts keyed by PLAT-INV-04 bucket keys (for example `Ready`, `unknown`)
- `inventoryProviders?: Record<string, number>` - per-provider bucket counts keyed by PLAT-INV-04 bucket keys (for example `aws`, `kind`, `unknown`)
- `inventoryRegions?: Record<string, number>` - per-placement bucket counts keyed as `{region} ({provider})` using PLAT-INV-04 bucket keys (for example `us-east-1 (aws)`, `unknown (openshift)`)
- `createdLast7Days?: string` - managed clusters created within the 7-day PLAT-INV-02 lookback window
- `createdLast30Days?: string` - managed clusters created within the 30-day PLAT-INV-02 lookback window

Inventory presentation code SHALL read status breakdowns from `inventoryStatus`, not from `OperationalMetric.status`.

Provider donut widgets SHALL read breakdowns from `inventoryProviders`. Region donut widgets SHALL read breakdowns from `inventoryRegions`. Legend entries for dimension donuts SHALL be ordered by descending count then ascending `label`.

#### Scenario: PLAT-INV-05.01 -- Provider donut legend is ordered by count

- GIVEN managed clusters aggregate to `aws: 5`, `gcp: 5`, `ibm: 2`, `openshift: 1`
- WHEN the `managed-cluster-providers` widget renders
- THEN legend entries SHALL appear in order `aws: 5`, `gcp: 5`, `ibm: 2`, `openshift: 1`
- AND `inventoryProviders` on the metric SHALL include all four buckets

---

### Requirement: PLAT-INV-06 -- Inventory Summary Card and Dashboard Route

The operational dashboard and dedicated Platform inventory route SHALL render inventory summaries sourced from the `managed-clusters` metric. The operational dashboard uses the `InventorySummaryCard` presentation; `/dashboard/inventory` uses the Platform inventory dashboard page surface.

The dedicated Platform inventory summary SHALL include these rows:

| Row                            | Source                                                                                 |
| ------------------------------ | -------------------------------------------------------------------------------------- |
| Managed clusters               | `managed-clusters.value`                                                               |
| Recently added (`7d` or `30d`) | `createdLast7Days` or `createdLast30Days`, selected by the dashboard time-range filter |
| Healthy clusters               | the count of `inventoryStatus` buckets whose key is case-insensitive `Ready`           |
| Clusters needing attention     | `managed-clusters.value` minus the healthy-cluster count                               |

When the managed cluster metric exposes non-zero failure or warning `inventoryStatus` buckets, the summary SHALL show an exception row beneath the total using the same danger/warning icon semantics as gateway and node summary rows: any bucket whose label matches `/fail/i` uses the danger icon; any bucket whose label matches `/degrad/i` or `/pending/i` uses the warning icon. The icons SHALL be the shared status icons of the danger and warning appearances, and each icon SHALL have a localized accessible name that states its severity and count (`web-console/operational-dashboard.spec.md` WEB-OPS-36). The page SHALL NOT render a bare icon with no accessible name. Healthy-only inventories (no matching failure or warning buckets) SHALL omit the exception status row, including when multiple non-exception status buckets exist.

When a metric is absent from the adapter response, the corresponding inventory summary rows SHALL render the localized **Metric unavailable** empty-state message for that row group (not a silent zero).

The web console SHALL expose the dedicated route `/dashboard/inventory`. It SHALL use the existing operational metrics query, refresh policy, and 7/30-day time-range selector. The route SHALL be visible only to dashboard operators, callers holding `dashboard:viewer` or `platform:admin` (`web-console/operational-dashboard.spec.md` WEB-OPS-04); an authenticated caller who is not a dashboard operator SHALL be redirected to `/dashboard` by the SPA and away from the protected dashboard surface by the BFF, matching the provisioning dashboard rule. When authentication is enabled and the caller is not signed in, the SPA SHALL also redirect to `/dashboard`, whose route permission gate offers the login (`web-console/architecture.spec.md` WEB-AUTH-05).

This redirect is an approved exception to the `permission-gate` pattern, which otherwise replaces the route with a Signed out or No role state. The operational dashboard is the shared entry to every dashboard and is open to every signed-in user, so the redirect lands the caller on a dashboard they can use. The same exception is recorded for the provisioning dashboard (`web-console/provisioning-dashboard.spec.md` FR-002a) and in the audit file `specs/web-console/audits/pattern-conformance.md` (`permission-gate` column, dashboard row).

For its other states the route SHALL use the shared route permission gate: while the session is loading, it SHALL show the gate's Checking state for the Platform inventory dashboard, and when the session request fails, it SHALL show the gate's Access check failed state. It SHALL NOT render the dashboard page or request metrics until the caller is authorized; the metrics query SHALL start only after the access decision resolves to allowed.

#### Scenario: PLAT-INV-06.01 -- Inventory summary shows totals

- GIVEN inventory metrics loaded with `managed-clusters.value: "8"`, `createdLast7Days: "1"`, `createdLast30Days: "2"`, and `inventoryStatus: { Ready: 7, Failed: 1 }`
- WHEN the Platform inventory dashboard renders with the 7-day time range
- THEN the summary SHALL list `Managed clusters: 8`, `Recently added (7d): 1`, `Healthy clusters: 7`, and `Clusters needing attention: 1`
- WHEN the time range changes to 30 days and metrics reload
- THEN `Recently added (30d)` SHALL use `createdLast30Days`

#### Scenario: PLAT-INV-06.02 -- Non-operator cannot open the inventory route

- GIVEN an authenticated caller who is not a dashboard operator (without `dashboard:viewer` or `platform:admin`)
- WHEN the caller navigates to `/dashboard/inventory`
- THEN the SPA SHALL redirect the caller to `/dashboard`
- AND the console SHALL NOT request operational metrics for the inventory route

#### Scenario: PLAT-INV-06.03 -- No metrics request before the session resolves

- GIVEN the session request for a caller has not returned
- WHEN the caller navigates to `/dashboard/inventory`
- THEN the SPA SHALL show the gate's Checking state
- AND the console SHALL NOT request operational metrics
- WHEN the session resolves for a dashboard operator
- THEN the Platform inventory dashboard SHALL render and request its metrics

---

### Requirement: PLAT-INV-07 -- Optional Inventory Detail Widgets

The Platform inventory dashboard widget catalog SHALL provide these types:

| Widget type                 | Metric ID          | Default layout | Presentation                                                                                                             |
| --------------------------- | ------------------ | -------------- | ------------------------------------------------------------------------------------------------------------------------ |
| `managed-cluster-providers` | `managed-clusters` | Yes            | Provider donut from `inventoryProviders`; legend ordered by descending count (PLAT-INV-05)                               |
| `managed-cluster-regions`   | `managed-clusters` | Yes            | Placement donut from `inventoryRegions` (`{region} ({provider})` keys); legend ordered by descending count (PLAT-INV-05) |

The widget catalog SHALL NOT register standalone `managed-clusters` or
`managed-cluster-status` widget types. Cluster totals SHALL be presented through
`inventory-summary` (PLAT-INV-06); dimension breakdowns SHALL use the default
provider and region donut widgets above. No inventory status donut widget SHALL
exist.

Users MAY add optional widgets from the add-widgets drawer when not already on the grid. Status and provider donut widgets SHALL omit sparklines.

---

### Requirement: PLAT-INV-08 -- Refresh and Error Semantics

Platform inventory metrics SHALL load through the existing operational dashboard metrics query (`useGetMetricsData`) and SHALL inherit its refresh policy (`operationalDashboardRefreshMilliseconds`, currently 15 minutes) and manual refresh behavior (`web-console/operational-dashboard.spec.md` WEB-OPS-09).

A failed `GET /api/metrics/platform-inventory` request SHALL fail only the `platform-inventory` metric source (`managed-clusters`). The adapter SHALL NOT synthesize zero, empty, or placeholder values for failed inventory metrics. When at least one other metric source succeeds, the dashboard SHALL render available metrics and show inventory widgets in the localized metric-unavailable state (`web-console/operational-dashboard.spec.md` WEB-OPS-08, WEB-OPS-19).

`getOperationalMetrics` SHALL throw only when every metric source fails or when the request is aborted.

`AbortSignal` cancellation SHALL propagate to in-flight BFF requests.

The Platform inventory dashboard page SHALL show the dashboard load states that the other dashboard pages show (`web-console/operational-dashboard.spec.md` WEB-OPS-09, WEB-OPS-35, `patterns/dashboard-page.md`). The `/dashboard/inventory` route SHALL pass the metrics query's initial-load error state and its refetch to the page:

- **Total initial-load error.** When no metrics have loaded and the first fetch failed for every source, the page SHALL show a danger `Alert` whose localized title names the Platform inventory dashboard, with the localized load-error body and one **Retry** `AlertActionLink`. Retry SHALL refetch the metrics query and SHALL be disabled while the query is fetching. The page SHALL NOT render the empty widget grid under this alert. While the retry is in flight the alert SHALL stay; the initial-load spinner appears only on the first request.
- **Partial initial-load warning.** When the result lists the `platform-inventory` source as failed while other sources succeeded, the page SHALL show the shared partial-load warning `Alert` with one retry action (labeled **Refresh all data now**, WEB-OPS-35) above the grid, and the inventory widgets SHALL show the `load-failed` metric-unavailable state. A failed source that feeds no Platform inventory metric SHALL NOT raise the warning on this page.
- **Data age.** The page SHALL show the shared update label next to its refresh control (WEB-OPS-10), computed from the result's last successful refresh. Before the first successful load it SHALL show no update label.

#### Scenario: PLAT-INV-08.01 -- Unauthorized platform-inventory BFF call omits inventory metrics

- GIVEN the signed-in user lacks dashboard-operator BFF authorization
- AND at least one other metric source succeeds
- WHEN the host adapter calls `GET /api/metrics/platform-inventory`
- THEN the `platform-inventory` source SHALL be treated as failed
- AND inventory widgets SHALL render the localized metric-unavailable state
- AND a warning `Alert` SHALL explain that some metrics could not be loaded

#### Scenario: PLAT-INV-08.02 -- Total failure shows the danger alert with Retry

- GIVEN no metrics have loaded on `/dashboard/inventory`
- WHEN the first fetch fails for every metric source
- THEN the page SHALL show a danger `Alert` whose title names the Platform inventory dashboard, with one enabled **Retry** action
- AND the widget grid SHALL NOT render
- WHEN the user activates **Retry**
- THEN the metrics query SHALL be refetched and **Retry** SHALL be disabled until the refetch settles
- AND when the refetch succeeds, the alert SHALL go away and the inventory widgets SHALL render

#### Scenario: PLAT-INV-08.03 -- An unrelated source failure raises no warning

- GIVEN the first fetch succeeds for the `platform-inventory` source and fails for the `cluster-memory` source
- WHEN the Platform inventory dashboard renders
- THEN the inventory widgets SHALL render their loaded values
- AND the page SHALL NOT show the partial-load warning

#### Scenario: PLAT-INV-08.04 -- The page shows its data age

- GIVEN the metrics result reports a last successful refresh 3 minutes ago
- WHEN the Platform inventory dashboard renders
- THEN the update label next to the refresh control SHALL say that the data was updated 3 minutes ago

---

### Requirement: PLAT-INV-09 -- Documentation and Verification

`packages/operational-dashboard-ui/DATA_SOURCES.md` SHALL document the `managed-clusters` metric source, the BFF `platform-inventory` route, aggregation rules, and the inventory summary widget.

The web console SHALL include unit tests for the dashboard adapter that cover:

- BFF `platform-inventory` response mapping into operational metrics
- `unknown` bucketing for omitted `status`, `provider`, and `region`
- `created_last_30_days` passthrough from Prometheus gauges
- Provider and region bucket mapping into `inventoryProviders` and `inventoryRegions`
- Metric ID and field mapping into `OperationalDashboardMetrics`

The API server SHALL include RBAC tests for dashboard-operator List access to `managed_clusters`, and unit tests for the inventory snapshot DAO method used by the Prometheus collector.

The operational dashboard package SHALL extend `mockOperationalDashboardMetrics` with representative inventory fields and add Storybook coverage for the inventory summary widget.

The production Storybook stories for the Platform inventory dashboard SHALL cover loaded data for the 30-day and 7-day ranges, the initial loading state, the inventory load error with Retry (`patterns/error-recovery.md`), and a partial failure in which the inventory source fails while another metric source succeeds (PLAT-INV-08). Inventory provider and region donuts SHALL use the shared categorical chart colors, and an `unknown` bucket SHALL use the gray chart color (WEB-OPS-36).

#### Scenario: PLAT-INV-09.01 -- CI exercises adapter mapping

- GIVEN a `platform-inventory` BFF fixture with mixed inventory buckets
- WHEN dashboard adapter unit tests run
- THEN they SHALL assert the stringified total, `inventoryStatus` buckets, `createdLast7Days`, `createdLast30Days`, `inventoryProviders`, and `inventoryRegions` mapping

#### Scenario: PLAT-INV-09.02 -- Stories cover the load error and partial failure

- GIVEN the production Platform inventory dashboard Storybook stories
- WHEN a reviewer opens them
- THEN a Load error story SHALL show the danger inventory error alert with Retry and no widget grid
- AND a Partial failure story SHALL show the partial-load warning with its retry action and the inventory widgets in the `load-failed` metric-unavailable state
- AND the loaded stories SHALL show the update label
