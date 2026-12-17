# Operational Dashboard

> **Dashboard-operator access (WEB-OPS-04, SEC-RBAC-37):** wherever this document uses `platform:admin` as the gate for a dashboard page, metric route, fleet-wide aggregate, navigation item, or badge, the gate SHALL admit a dashboard operator: a user with `dashboard:viewer` or `platform:admin` (`platform:admin` implies `dashboard:viewer`). Gateway-administration capabilities outside the dashboard keep requiring `platform:admin`.

**Status:** Active
**Version:** 0.6.0
**Applies to:** `packages/operational-dashboard-ui`, `components/web-console` SPA and BFF, `packages/gateway-management-ui` (display-status aggregation), `components/sdk-typescript` (gateway list client)

## Purpose

Provide a widgetized operational dashboard in the HyperShell web console where users can assess the health of resources they are authorized to operate. The dashboard composes summary and detail widgets in a customizable grid layout. Live data is loaded through a narrow application port (`DashboardControlPlane`) implemented by the web-console host; a widget whose source is unavailable renders a localized unavailable state rather than disappearing. The design reference is the `Mockups/Dashboards/Operational dashboard` Storybook story in `specs/web-console/mockups/dashboards/operational-dashboard.stories.tsx`, sourced from GitHub issue #808 and pull request #816 (design intent, not a contract).

This specification covers the reusable `operational-dashboard-ui` package, the host adapter that loads operational metrics from BFF Prometheus proxy routes and HyperShell REST where noted below, access-scoped dashboard data, SPA and BFF route surfaces, layout persistence, and the widget catalog. Platform inventory metrics (managed clusters and managed databases) are defined in `platform/platform-inventory.spec.md`. Prometheus gateway phase counts (`hypershell_gateways_total`, BFF `GET /api/metrics/gateways`) are defined in `platform/gateway-metrics-dashboard.spec.md` and consumed by this dashboard for `provisioned-gateways` and `gateway-status`. Gateway provision duration and provision outcomes are defined in `platform/gateway-provision-time.spec.md` and `platform/gateway-provision-outcomes.spec.md`. Gateway release adoption (`gateway-releases`, REST gateway-list aggregation grouped by observed `gateway_version`) is defined in `platform/gateway-release-distribution.spec.md` (WEB-OPS-25). The embeddable `GatewayMetricsDashboard` component remains a separate surface.

The sibling **reliability dashboard** (`/dashboard/reliability`) lives in the same package and is specified in `web-console/reliability-dashboard.spec.md`. API request rate, 5xx error rate, and median latency are defined in `platform/api-reliability-metrics.spec.md` and SHALL NOT appear on this operational overview. Both dashboards share PatternFly secondary horizontal navigation; the reliability dashboard's existing `platform:admin` access gate remains unchanged.

The current overview contains nine widgets: Resource summary, Gateway status, Sandbox status, Active sandboxes, Provisioning snapshot, Gateway releases, Attention required, Pod and sandbox readiness, and Certificate health. The standalone Provisioning dashboard is specified in `web-console/provisioning-dashboard.spec.md`.

**Data-source direction:** Aggregate operational dashboard widgets SHALL prefer Prometheus-backed BFF routes over direct HyperShell REST list pagination. The API server exposes fleet-wide gauges from database state on its `/metrics` scrape; the BFF queries Prometheus and returns JSON to the browser adapter. HyperShell REST List APIs remain authoritative for resource collection pages (for example, the gateway table) and for metrics explicitly defined on REST list aggregation (for example, `gateway-releases`) but are not the preferred source for dashboard totals otherwise.

### Relationship to gateway metrics

| Concern                | Operational dashboard (this spec)                                                           | Gateway metrics dashboard                                                    |
| ---------------------- | ------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| Primary route          | `/dashboard` and `dashboard.*` host root (`/`)                                              | `GatewayMetricsDashboard` component (embeddable)                             |
| Peer reliability route | `/dashboard/reliability` (`web-console/reliability-dashboard.spec.md`)                      | Out of scope                                                                 |
| Gateway counts source  | BFF `GET /api/metrics/gateways` (Prometheus `hypershell_gateways_total`)                    | Same BFF route                                                               |
| Scope                  | Resources authorized for the signed-in user; `platform:admin` sees all resources            | Fleet-wide database aggregate (dashboard-operator access only)               |
| Status model           | Display buckets: `healthy`, `provisioning`, `degraded`, `failed` (mapped from phase labels) | Lifecycle phases: `Pending`, `Provisioning`, `Running`, `Degraded`, `Failed` |

The two surfaces MAY coexist. They share the same Prometheus-backed gateway count route but present different widgets and layouts.

## Requirements

### Requirement: WEB-OPS-01 -- Reusable UI Package

The repository SHALL publish a private pnpm workspace package `@openshift-online/hypershell-operational-dashboard-ui` containing the operational dashboard presentation layer, application ports, default layout template, widget renderers, localization messages, Storybook fixtures, and a `check` script for static verification.

The package SHALL export at minimum:

- `OperationalDashboardPage` - the full dashboard page
- `DashboardUiProvider` and `useDashboardUi` - host service injection
- `createDashboardOperations` - application workflow entry port
- `DashboardControlPlane`, `DashboardOperations`, `OperationalDashboardMetrics`, `OperationalMetric`, and related types
- `operationalDashboardMetricsQueryKey` and `operationalDashboardRefreshMilliseconds`
- `dashboardMessages` - canonical `defineMessages` catalog for dashboard strings
- `mockOperationalDashboardMetrics` fixture (via `@openshift-online/hypershell-operational-dashboard-ui/fixtures`)

#### Scenario: WEB-OPS-01.01 -- Host imports the dashboard page

- GIVEN the web console depends on `@openshift-online/hypershell-operational-dashboard-ui`
- WHEN the host route module renders `OperationalDashboardPage` inside `DashboardUiProvider`
- THEN the dashboard SHALL mount without importing React Router, the SDK, or Fastify directly

---

### Requirement: WEB-OPS-02 -- Hexagonal Application Boundary

The operational dashboard package SHALL follow the narrow hexagonal UI boundary defined in `standards/ui/hexagonal-architecture.spec.md`.

- `DashboardControlPlane` SHALL be the application-owned **driven port** for loading `OperationalDashboardMetrics`.
- `DashboardOperations` SHALL be the application-owned **driving port** consumed by presentation hooks.
- `createDashboardOperations` SHALL accept a `DashboardControlPlane` adapter, an optional `DashboardWorkflowRuntime` (default: `crypto.randomUUID()` correlation IDs), and an optional `DashboardProbePublisher`.
- Presentation code SHALL call `dashboard.getOperationalMetrics(signal)` through `useDashboardUi()`; it SHALL NOT call `fetch`, the SDK, or BFF routes directly.

Workflow probes SHALL be published for `get-operational-metrics` with names `dashboard.workflow.started` and `dashboard.workflow.completed`, recording outcomes `started`, `succeeded`, `failed`, or `cancelled`. When one or more metric sources fail but at least one succeeds, a `dashboard.metrics.partial-failure` probe with outcome `failed` SHALL also be published (WEB-OPS-19).

#### Scenario: WEB-OPS-02.01 -- AbortSignal propagates to the adapter

- GIVEN a TanStack Query request is cancelled
- WHEN `getOperationalMetrics` is in flight
- THEN the `AbortSignal` SHALL be passed to `DashboardControlPlane.getOperationalMetrics`
- AND a `dashboard.workflow.completed` probe with outcome `cancelled` SHALL be published

---

### Requirement: WEB-OPS-03 -- Host Composition

The web console host SHALL wire dashboard operations in `components/web-console/app/composition/dashboard-composition.ts` by calling `createDashboardOperations` with `createDashboardControlPlaneAdapter(createApiClient)`.

The application shell SHALL wrap authenticated routes in `DashboardUiProvider`, supplying `dashboardOperations` and a `DashboardUiNavigation` contract (`collectionHref`, `navigate`).

#### Scenario: WEB-OPS-03.01 -- Production host uses the API adapter

- GIVEN the web console is running against the HyperShell API
- WHEN `OperationalDashboardPage` loads metrics
- THEN `createDashboardControlPlaneAdapter` SHALL be the active `DashboardControlPlane` implementation

---

### Requirement: WEB-OPS-04 -- Access Control and Resource Scope

Access to the operational dashboard at `/dashboard` SHALL require a signed-in user. Each signed-in user sees the dashboard over their own authorized resource scope (below); a user with no authorized resources sees zero counts (WEB-OPS-04.04). The legacy Keycloak realm role `hypershell-admins` SHALL NOT grant dashboard-operator access on its own.

The dashboard SHALL apply authorization scope before calculating or returning aggregate metrics. The browser SHALL NOT receive fleet aggregates and filter those aggregates locally.

Users with gateway- or sandbox-scoped access SHALL see only gateways and sandboxes authorized for the signed-in user. A dashboard operator SHALL see all gateways and sandboxes in the platform scope. A dashboard operator is a user with the `dashboard:viewer` realm role (`security/rbac-enforcement.spec.md` SEC-RBAC-37) or the `platform:admin` realm role; `platform:admin` implies `dashboard:viewer`. Every dashboard-operator gate (the platform-wide dashboard pages, the platform-only metric routes, fleet-wide aggregates, and dashboard navigation) SHALL use this one check. Holding only `dashboard:viewer` SHALL NOT grant any platform-administration capability outside the dashboard, such as the gateway list's search by creator. This resource-scope rule is independent of dashboard-navigation visibility: a non-admin sees the dashboard widgets populated from the resources they can access, while an admin sees the platform-wide resource totals and details.

The dashboard SHALL display an `Admin` badge in the resource-summary widget title when the signed-in user is a dashboard operator. The badge SHALL NOT appear for other users.

The SPA route modules for `/dashboard` and for the dashboard-host root (`/` on a host whose hostname starts with `dashboard.`) SHALL wrap the operational dashboard page in the shared route permission gate (WEB-AUTH-05), with these values:

| Route | Access rule | Area | Signed-out explanation | No-role explanation | Next action |
| --- | --- | --- | --- | --- | --- |
| `/dashboard` | Any signed-in user | The operational dashboard | A HyperShell account is needed to view this dashboard | Not applicable: every signed-in user is allowed | None |
| `/` on the dashboard host | Dashboard operator | The operational dashboard | The dashboard is available to platform administrators and dashboard viewers | The dashboard is available to platform administrators and dashboard viewers; ask a platform administrator for the `dashboard:viewer` role | None, because it is the only page on the dashboard host |

When OIDC is disabled (no-auth development mode), both routes SHALL render the operational dashboard. The SPA route module for `/dashboard/reliability` SHALL use the same gate with the dashboard-operator rule (REL-DASH-04).

When OIDC is enabled, the BFF SHALL enforce the same authenticated-access requirement for browser navigations to `/dashboard`, `/dashboard/reliability`, and for `/` on hosts whose hostname starts with `dashboard.`. When the SPA route still mounts for a user who does not meet the route's access rule, the shared route permission gate SHALL show its Signed out or No role state instead of dashboard data (WEB-AUTH-05). Reliability-route details are also specified in REL-OBS-GMD-04 / REL-OBS-GMD-05.

When OIDC is enabled, the BFF SHALL enforce authentication and resource authorization on every `GET /api/metrics/*` route consumed by the operational or reliability dashboard host adapters (`cluster-memory`, `cluster-cpu`, `cluster-pods`, `cluster-nodes`, `gateways`, `gateway-sandboxes`, `gateway-provision-duration`, `gateway-provision-outcomes`, `resource-readiness`, `certificate-health`, `platform-inventory`, `registered-users` per WEB-OPS-08, and `api-reliability` per OBS-REL-03). The BFF SHALL apply the signed-in user's resource scope before returning metrics. Unauthenticated callers SHALL receive HTTP `401` or the standard BFF re-authentication response. Authenticated callers without access to any resource represented by a route SHALL receive HTTP `403` or an empty authorized-scope response according to the route contract. When OIDC is disabled (no-auth dev mode), these routes SHALL remain open to unauthenticated callers, matching page behavior.

#### Scenario: WEB-OPS-04.01 -- Signed-out user is sent to log in from /dashboard

- GIVEN OIDC is enabled and the browser has no signed-in session
- WHEN the user navigates to `/dashboard`
- THEN the BFF SHALL redirect the browser to log in
- AND if the SPA route still mounts without a signed-in session, it SHALL render the gate's Signed out state with a Log in action that returns to `/dashboard` (WEB-AUTH-05)
- AND it SHALL NOT request dashboard metrics

#### Scenario: WEB-OPS-04.09 -- Dashboard host root without the dashboard-operator role

- GIVEN OIDC is enabled and the signed-in user has neither `dashboard:viewer` nor `platform:admin`
- WHEN the SPA renders `/` on the dashboard host
- THEN the gate SHALL show the No role state, which names platform administrators and dashboard viewers and tells the user to ask a platform administrator for the `dashboard:viewer` role
- AND the No role state SHALL offer no next-action link
- AND the console SHALL NOT request dashboard metrics

#### Scenario: WEB-OPS-04.02 -- Platform admin can open the dashboard

- GIVEN OIDC is enabled and the signed-in user has `platform:admin`
- WHEN the user navigates to `/dashboard`
- THEN the BFF SHALL serve `index.html` with HTTP `200`
- AND `OperationalDashboardPage` SHALL render

#### Scenario: WEB-OPS-04.08 -- Dashboard viewer can open the dashboard without platform:admin

- GIVEN OIDC is enabled and the signed-in user has `dashboard:viewer` and not `platform:admin`
- WHEN the user navigates to a platform-wide dashboard page or requests a platform-only metric route
- THEN the BFF SHALL serve the page or the fleet-wide metrics as for `platform:admin`
- AND the gateway list SHALL NOT offer the platform-admin search by creator

#### Scenario: WEB-OPS-04.03 -- User cannot fetch metrics outside the authorized scope

- GIVEN OIDC is enabled and the signed-in user is authorized for a subset of gateways
- WHEN the user sends `GET /api/metrics/gateways`
- THEN the BFF SHALL return aggregates calculated only from the authorized gateways

#### Scenario: WEB-OPS-04.04 -- Legacy hypershell-admins does not widen dashboard metrics scope

- GIVEN OIDC is enabled and the signed-in user has only `hypershell-admins` (no `platform:admin`)
- WHEN the user sends `GET /api/metrics/gateways`
- THEN the BFF SHALL respond with HTTP `200`
- AND the aggregates SHALL be calculated only from the gateways the user is authorized to see, the same as for any non-admin user (WEB-OPS-04.03)
- AND the BFF SHALL NOT return fleet-wide Prometheus counts
- AND a user with no authorized gateways SHALL receive zero counts (an empty authorized-scope response)

#### Scenario: WEB-OPS-04.05 -- Platform admin can fetch all dashboard metrics

- GIVEN OIDC is enabled and the signed-in user has `platform:admin`
- AND Prometheus returns successful instant-query results
- WHEN the user sends `GET /api/metrics/gateways`
- THEN the BFF SHALL respond with HTTP `200`

#### Scenario: WEB-OPS-04.06 -- Non-admin dashboard shows only authorized resources

- GIVEN OIDC is enabled and the signed-in user can view only a subset of gateways and sandboxes
- WHEN the user opens `/dashboard`
- THEN the dashboard SHALL render the Overview destination
- AND every summary, status, attention, release, and trend value SHALL be calculated only from the authorized gateways and sandboxes
- AND the user SHALL NOT see platform-wide totals for resources outside their scope

#### Scenario: WEB-OPS-04.07 -- Admin dashboard shows all platform resources

- GIVEN OIDC is enabled and the signed-in user has `platform:admin`
- WHEN the user opens `/dashboard`
- THEN every dashboard widget SHALL use the platform-wide authorized scope
- AND the summary, status, attention, release, and trend values SHALL include all platform gateways and sandboxes

---

### Requirement: WEB-OPS-05 -- SPA and BFF Route Surfaces

The web console SPA SHALL expose the operational dashboard at `/dashboard` via a React Router route module that renders `OperationalDashboardPage`.

When the browser hostname is `dashboard.hypershell.localhost`, the SPA root route (`/`) SHALL also render `OperationalDashboardPage` (dashboard-dedicated host entry point).

`route-contract.json` SHALL declare `"dashboard": "dashboard"`. The BFF SHALL treat `/dashboard` as a valid application route that returns `index.html` for direct navigation and refresh, alongside `/`, `/gateways`, `/login`, `/gateways/new`, and `/gateways/:gatewayId`.

The reliability dashboard route `/dashboard/reliability` is specified in REL-OBS-GMD-05. Both dashboard pages SHALL render the shared secondary horizontal navigation defined in WEB-OPS-26.

#### Scenario: WEB-OPS-05.01 -- Direct navigation to /dashboard

- GIVEN an authenticated dashboard administrator
- WHEN the browser requests `GET /dashboard`
- THEN the BFF SHALL respond with `index.html` and HTTP `200`
- AND the SPA SHALL render `OperationalDashboardPage`

#### Scenario: WEB-OPS-05.02 -- Dashboard host serves the dashboard at root

- GIVEN the browser hostname is `dashboard.hypershell.localhost`
- WHEN the user opens `/`
- THEN the SPA SHALL render `OperationalDashboardPage` instead of the gateways list

---

### Requirement: WEB-OPS-26 -- Secondary Horizontal Navigation to Reliability

`OperationalDashboardPage` SHALL render the shared PatternFly secondary horizontal navigation defined in `web-console/reliability-dashboard.spec.md` REL-OBS-GMD-06.

On `/dashboard`, the **Overview** item SHALL be selected and the **Reliability** item SHALL navigate to `/dashboard/reliability`.

This requirement exists so the operational overview participates in the same cross-dashboard chrome as the reliability page without hosting reliability metrics on this route.

#### Scenario: WEB-OPS-26.01 -- Operational page shows reliability as a peer destination

- GIVEN an authenticated dashboard administrator is viewing `/dashboard`
- WHEN the secondary horizontal navigation renders
- THEN **Overview** SHALL be selected
- AND activating **Reliability** SHALL navigate to `/dashboard/reliability`

### Requirement: WEB-OPS-31 -- Dashboard Availability by Role

The dashboard navigation SHALL expose exactly six implemented dashboard destinations:
**Overview**, **Provisioning**, **Inventory**, **Reliability**, **Usage**, and **Adoption**.

The navigation SHALL expose all six destinations to a user with the `platform:admin` role.

The navigation SHALL expose **Overview** and **Usage** to an authenticated user without the `platform:admin` role.

The navigation SHALL not expose an admin-only dashboard destination to a non-admin user as a disabled item or a hidden overflow item.

#### Scenario: WEB-OPS-31.01 -- Non-admin sees the restricted dashboard set

- GIVEN an authenticated user without the `platform:admin` role
- WHEN the user views any dashboard secondary navigation
- THEN the navigation SHALL show **Overview** and **Usage**
- AND the navigation SHALL NOT show **Provisioning**, **Inventory**, **Reliability**, or **Adoption**

#### Scenario: WEB-OPS-31.02 -- Administrator sees every dashboard

- GIVEN an authenticated user with the `platform:admin` role
- WHEN the user views any dashboard secondary navigation
- THEN the navigation SHALL show **Overview**, **Provisioning**, **Inventory**, **Reliability**, **Usage**, and **Adoption**

---

### Requirement: WEB-OPS-06 -- Gateway Sandbox Metrics Adapter

The host `DashboardControlPlane` adapter SHALL load `provisioned-sandboxes` from BFF `GET /api/metrics/gateway-sandboxes` in the `gateway-metrics` metric source (WEB-OPS-23).

The BFF route SHALL query Prometheus for `hypershell_gateways_active_sandboxes_total`, a gauge emitted by the API server metrics collector, and SHALL aggregate only the gateways in the signed-in user's authorized scope (see `openshell-gateway-sandbox-count.spec.md` for field semantics). The BFF SHALL deduplicate the replica copies of each gateway and then add every gateway, as in `platform/gateway-managed-cluster-attribution.spec.md` GTW-ATTR-04. The instant value and the trends (`platform/gateway-sandbox-active-trends.spec.md` OBS-SBXT-04, OBS-SBXT-05) SHALL use the same expression.

The adapter SHALL emit a `provisioned-sandboxes` metric whose `value` is the stringified `active_sandboxes` count from the BFF response. The value SHALL NOT be a non-finite number.

When BFF `hourly_active_sandboxes` and `daily_active_sandboxes` are present, the adapter SHALL also emit optional `hourlyTrend` and `trend` per `platform/gateway-sandbox-active-trends.spec.md` OBS-SBXT-06. When a historical field is absent, the adapter SHALL omit the corresponding trend field only.

The `provisioned-sandboxes` metric SHALL feed the Resource summary and Active sandboxes widgets.

A non-success BFF response for gateway sandboxes SHALL fail the entire `gateway-metrics` source (including `provisioned-gateways`, `provision-time`, and `provision-reliability`). Access control is enforced at the BFF route (dashboard-operator roles per WEB-OPS-04).

#### Scenario: WEB-OPS-06.01 -- Prometheus sandbox count populates provisioned-sandboxes

- GIVEN `GET /api/metrics/gateway-sandboxes` returns `{ "active_sandboxes": 5 }`
- WHEN `getOperationalMetrics` runs
- THEN the adapter SHALL emit `provisioned-sandboxes` with `value: "5"`
- AND the dashboard SHALL NOT display `NaN`

#### Scenario: WEB-OPS-06.02 -- Gateway sandboxes failure omits gateway-metrics source

- GIVEN `GET /api/metrics/gateway-sandboxes` fails
- WHEN the adapter processes the `gateway-metrics` source
- THEN the `gateway-metrics` source SHALL be treated as failed
- AND `provisioned-sandboxes`, `provisioned-gateways`, `provision-time`, and `provision-reliability` SHALL be omitted
- AND the dashboard SHALL NOT synthesize a zero sandbox count

---

### Requirement: WEB-OPS-23 -- Gateway Prometheus Metrics Adapter

The host `DashboardControlPlane` adapter SHALL load `provisioned-gateways` (see WEB-OPS-07), `provisioned-sandboxes` (WEB-OPS-06), and optionally `provision-time` and `provision-reliability` from BFF Prometheus proxy routes in the `gateway-metrics` metric source:

- `GET /api/metrics/gateways` - authorized-scope phase counts from `hypershell_gateways_total` (see `platform/gateway-metrics-dashboard.spec.md` OBS-GMD-05)
- `GET /api/metrics/gateway-sandboxes` - authorized-scope active sandbox sum from `hypershell_gateways_active_sandboxes_total` (WEB-OPS-06)
- `GET /api/metrics/gateway-provision-duration` - provision duration histogram (see `platform/gateway-provision-time.spec.md`)
- `GET /api/metrics/gateway-provision-outcomes` - current provision success/failure counts and daily success-rate series for the selected range (see `platform/gateway-provision-outcomes.spec.md`)

The adapter SHALL reuse the shared gateway-management-ui gateway-metrics data source for normalized phase counts and optional fleet totals. It SHALL NOT duplicate the BFF route fetch or phase normalization. A non-success BFF response for gateways or gateway sandboxes SHALL fail the entire `gateway-metrics` source.

`provision-time` SHALL be appended to the same source only when the provision-duration BFF route succeeds. When the route fails or returns no qualifying samples, `provision-time` SHALL be omitted while `provisioned-gateways` and `provisioned-sandboxes` MAY still be emitted.

`provision-reliability` SHALL be appended to the same source only when the provision-outcomes BFF route succeeds and `success_rate_percent` is non-null (OBS-GPO-05, OBS-GPO-07). When the route fails or returns `success_rate_percent: null`, `provision-reliability` SHALL be omitted while `provisioned-gateways`, `provisioned-sandboxes`, and `provision-time` MAY still be emitted.

The adapter SHALL fetch provision duration and provision outcomes concurrently. Failure of one route SHALL NOT prevent emission of the other when that route succeeds.

Gateway phase counts SHALL be calculated only from gateways in the signed-in user's authorized scope. A `platform:admin` user SHALL receive all platform gateways. Access control SHALL be enforced before aggregation at the BFF route (WEB-OPS-04).

#### Scenario: WEB-OPS-23.01 -- Prometheus gateway counts populate provisioned-gateways

- GIVEN `GET /api/metrics/gateways` returns `{ "counts": { "Running": 10, "Provisioning": 3, "Degraded": 1, "Failed": 4, "Pending": 2 } }`
- WHEN `getOperationalMetrics` runs
- THEN the adapter SHALL emit `provisioned-gateways` with `value: "20"`
- AND `status` SHALL map phases to display buckets per WEB-OPS-07

#### Scenario: WEB-OPS-23.02 -- Prometheus gateway failure omits gateway-derived Prometheus metrics

- GIVEN `GET /api/metrics/gateways` fails
- WHEN the adapter processes the `gateway-metrics` source
- THEN the `gateway-metrics` source SHALL be treated as failed
- AND `provisioned-gateways`, `provisioned-sandboxes`, `provision-time`, and `provision-reliability` SHALL be omitted

#### Scenario: WEB-OPS-23.03 -- Provision outcomes populate provision-reliability

- GIVEN `GET /api/metrics/gateway-provision-outcomes` returns current success/failure counts and daily success-rate points for the selected range
- WHEN `getOperationalMetrics` runs
- THEN the adapter SHALL emit `provision-reliability` with `value: "90.0"`
- AND `provisionOutcomes` SHALL include `successCount24h: "9"`, `failureCount24h: "1"`, and `successRatePercent: "90.0"`
- AND `successRateTrend.points` SHALL contain daily entries for the selected range

#### Scenario: WEB-OPS-23.04 -- Provision outcomes unavailable does not hide provision duration

- GIVEN `GET /api/metrics/gateway-provision-duration` succeeds
- AND `GET /api/metrics/gateway-provision-outcomes` fails
- WHEN `getOperationalMetrics` runs
- THEN `provision-time` SHALL still be emitted
- AND `provision-reliability` SHALL be omitted

---

### Requirement: WEB-OPS-07 -- Gateway Display Status Aggregation

Gateway status widgets SHALL present display buckets (`healthy`, `provisioning`, `degraded`, `failed`) aligned with the gateway list vocabulary. The host adapter SHALL map Prometheus phase counts to display buckets using `gatewayPhaseCountsToDisplayStatusCounts` from `@openshift-online/hypershell-gateway-management-ui`.

Phase-to-bucket mapping SHALL treat `Pending` and `Provisioning` as `provisioning`, `Running` as `healthy`, `Degraded` as `degraded`, and `Failed` as `failed`.

The `provisioned-gateways` metric SHALL include:

- `value` - total gateway count as a decimal string (sum of all phase counts)
- `status` - counts for `healthy`, `provisioning`, `degraded`, and `failed` display buckets

Display buckets SHALL NOT be confused with raw lifecycle `phase` values. Mapping logic SHALL remain owned by the gateway-management-ui package.

**Trade-off:** Prometheus exposes `phase` labels only. The gateway list combines `phase` and `status` (for example, `Running` with an unhealthy status resolves to `degraded`). Phase-only mapping MAY under-count `degraded` when phase is still `Running`. Finer-grained status alignment would require a Prometheus metric with both dimensions or a REST list aggregate.

#### Scenario: WEB-OPS-07.01 -- Gateway status widget reflects phase-mapped buckets

- GIVEN Prometheus returns phase counts equivalent to 10 healthy, 5 provisioning, 1 degraded, and 4 failed after mapping
- WHEN the gateway status widget renders
- THEN the donut chart SHALL show segments for healthy, provisioning, degraded, and failed with those counts
- AND the chart center title SHALL show `20`

---

### Requirement: WEB-OPS-08 -- Connected Metrics and Unavailable States

The host adapter SHALL provide the connected metrics documented in
`packages/operational-dashboard-ui/DATA_SOURCES.md`. The operational overview
SHALL use `provisioned-gateways`, `provisioned-sandboxes`, `provision-time`,
`provision-reliability`, `gateway-releases`, `pod-and-sandbox-readiness`, and
`certificate-health` across its nine widgets.

When a connected metric is missing because its source failed (WEB-OPS-19), the
affected widget SHALL render the localized "Metric unavailable" state instead
of failing the entire dashboard.

Summary rows that reference a missing metric SHALL render the localized **Unknown** value in place of the value instead of omitting the row, showing a blank cell, or showing a bare hyphen (`patterns/foundations/content-and-data.md`). Whole-widget unavailable states SHALL continue to render the localized metric-unavailable empty state.

The package SHALL provide one shared whole-widget unavailable state, `DashboardMetricUnavailable`, and every dashboard page in the package SHALL use it rather than a local copy (`patterns/metric-unavailable.md`). It SHALL take a required `reason` that says why the metric is missing, and the page SHALL choose the reason from what it knows about the metric's source:

| `reason` | When | Body |
| --- | --- | --- |
| `no-data` | The metric's source loaded, but the metric has no value yet | No data is available yet. |
| `not-configured` | The metric's source reports that the metric is not configured | This metric isn't configured. |
| `load-failed` | The metric's source failed (it is in the result's failed sources, WEB-OPS-19) while other dashboard data is still available | This metric couldn't be loaded. |

A metric that is missing from a successful source, with no failure reported for that source, SHALL use `no-data`. The state SHALL keep the widget title visible, SHALL stay a small centered EmptyState with a heading inside the widget, and SHALL NOT offer its own retry: retry stays at dashboard level, because one refresh reloads the source (WEB-OPS-35). A zero value is data and SHALL render as zero, not as unavailable.

The package SHALL maintain `DATA_SOURCES.md` documenting connected metrics,
source ownership, missing-value behavior, and the adapter update procedure.

#### Scenario: WEB-OPS-08.01 -- Failed source shows unavailable state

- GIVEN the adapter omits `gateway-releases` after its source fails
- WHEN the Gateway releases widget renders
- THEN it SHALL render the localized metric-unavailable empty state
- AND the rest of the dashboard SHALL remain interactive

#### Scenario: WEB-OPS-08.02 -- Failed source names a load failure

- GIVEN the result lists the `gateway-release-distribution` source as failed and other sources succeeded
- WHEN the Gateway releases widget renders
- THEN its unavailable state SHALL use the `load-failed` reason and say that the metric couldn't be loaded
- AND the widget title SHALL stay visible

#### Scenario: WEB-OPS-08.03 -- Loaded source without a value shows no data

- GIVEN every source succeeded and the result omits `certificate-health`
- WHEN the Certificate health widget renders
- THEN its unavailable state SHALL use the `no-data` reason and say that no data is available yet

#### Scenario: WEB-OPS-08.04 -- Unconfigured metric says so

- GIVEN a metric's source reports that the metric is not configured
- WHEN the widget for that metric renders
- THEN its unavailable state SHALL use the `not-configured` reason and say that the metric isn't configured

---

### Requirement: WEB-OPS-32 -- Operational Overview Summary

The operational overview SHALL include a **Resource summary** widget containing rows for Gateways, Sandboxes, Healthy resources, and Resources needing attention.

The summary SHALL calculate every row from the same authorized resource scope used by the dashboard metric routes.

The summary SHALL show an up or down trend indicator only for the Gateways and Sandboxes rows. The summary SHALL reserve the same value-column width for rows with and without an indicator so all numeric values align.

The Resources needing attention row SHALL show the shared danger status icon (WEB-OPS-36) when its value is greater than zero and SHALL show no danger icon when its value is zero.

When the signed-in user has `platform:admin`, the widget title SHALL display an `Admin` badge. The badge SHALL identify the scope of the displayed data and SHALL NOT change the underlying authorization behavior.

#### Scenario: WEB-OPS-32.01 -- Summary respects resource scope

- GIVEN the signed-in user can view two gateways and three sandboxes
- WHEN the operational overview renders
- THEN the summary counts SHALL include only those authorized resources

#### Scenario: WEB-OPS-32.02 -- Summary shows admin scope badge

- GIVEN the signed-in user has `platform:admin`
- WHEN the operational overview renders
- THEN the Resource summary title SHALL include an `Admin` badge

#### Scenario: WEB-OPS-32.03 -- Summary shows attention danger state

- GIVEN one or more authorized resources need attention
- WHEN the operational overview renders
- THEN the Resources needing attention row SHALL show a red danger icon

---

### Requirement: WEB-OPS-33 -- Pod and Sandbox Readiness

The operational overview SHALL include the admin-only `pod-and-sandbox-readiness` widget. The BFF SHALL expose `GET /api/metrics/resource-readiness` and return independently optional `pod_readiness_percent`, `sandbox_readiness_percent`, and `unready_resources` fields.

Pod readiness SHALL use `100 * sum(kube_pod_status_ready{condition="true"}) / count(kube_pod_info)`. Sandbox readiness SHALL use `100 * sum(max by (hypershell_cluster_id) (gateway_sandbox_ready)) / sum(max by (hypershell_cluster_id, gateway_namespace) (gateway_sandbox_total))`: the ready gauge is deduplicated by cluster, and the per-gateway total gauge by cluster and gateway namespace (`platform/control-plane-observability.spec.md` OBS-CPL-13). The sandbox readiness series SHALL be read from the metrics source for control-plane and gateway series (`platform/gateway-metrics-dashboard.spec.md` OBS-GMD-09). A missing source or zero denominator SHALL make only that field unavailable; the BFF and UI SHALL NOT substitute `0` or `100`.

`unready_resources` SHALL equal the sum of known unready pods and known unready sandboxes. If either contributing total or ready count is unavailable, `unready_resources` SHALL be unavailable rather than a partial total. This route SHALL require `platform:admin` when OIDC is enabled.

#### Scenario: WEB-OPS-33.01 -- One readiness source is unavailable

- GIVEN pod readiness is available and the sandbox denominator is missing
- WHEN the readiness widget renders
- THEN Pod readiness SHALL show its measured percentage
- AND Sandbox readiness SHALL show the localized unavailable value
- AND the dashboard SHALL preserve unrelated loaded metrics

### Requirement: WEB-OPS-34 -- Certificate Health

The operational overview SHALL include the admin-only `certificate-health` widget. The BFF SHALL expose `GET /api/metrics/certificate-health` and return `valid_certificates`, `total_certificates`, `expired_certificates`, `status_unavailable`, and nullable `soonest_days_to_expiry` fields derived from the OBS-CPL-10 certificate gauges.

The widget SHALL show Valid certificates as `x / y`, Days to expiry (soonest), Expired certificates, and Status unavailable. `total_certificates` SHALL equal valid plus expired plus unavailable certificates. Per OBS-CPL-10, `soonest_days_to_expiry` SHALL be the minimum of the replica-deduplicated per-cluster minimums and SHALL be unavailable when no valid finite sample exists; it SHALL NOT be their sum. This route SHALL require `platform:admin` when OIDC is enabled. If no certificate can be evaluated, the widget SHALL show the localized unavailable state. A missing or unreadable certificate SHALL contribute to status unavailable and SHALL NOT be treated as valid or expired.

#### Scenario: WEB-OPS-34.01 -- Certificate parse failures remain explicit

- GIVEN one certificate is valid and another certificate cannot be parsed
- WHEN certificate health is returned
- THEN the valid count SHALL be one
- AND status unavailable SHALL be one
- AND the parse failure SHALL NOT increase the expired count

#### Scenario: WEB-OPS-34.02 -- Fleet shows the soonest certificate expiry

- GIVEN replica-deduplicated cluster minima of 20 days and 5 days
- WHEN certificate health is returned
- THEN Days to expiry (soonest) SHALL show 5 days
- AND it SHALL NOT show 25 days

---

### Requirement: WEB-OPS-28 -- Overview Time Ranges

The operational overview SHALL allow the user to select **Last 7 days** or **Last 30 days**.

The selected range SHALL apply to every widget that displays historical trend data on the overview.

Instant status and inventory values SHALL remain current snapshots and SHALL NOT be replaced with historical totals when the user changes the range.

The overview SHALL NOT offer a 90-day range until the platform confirms the required historical retention and query performance.

When a selected range has insufficient historical data, the affected widget SHALL show the available data or its localized unavailable state; the dashboard SHALL remain usable.

#### Scenario: WEB-OPS-28.01 -- User selects a 30-day range

- GIVEN the overview is displaying the Last 7 days range
- WHEN the user selects Last 30 days
- THEN historical trend widgets SHALL request and display 30 days of data
- AND current status widgets SHALL continue to show current values

#### Scenario: WEB-OPS-28.02 -- User cannot select an unsupported range

- GIVEN the overview range control is rendered
- WHEN the user opens the range options
- THEN the available options SHALL be Last 7 days and Last 30 days
- AND Last 90 days SHALL NOT be offered

---

### Requirement: WEB-OPS-29 -- Active Sandboxes Widget

The overview SHALL include an **Active sandboxes** widget in place of a generic Recent activity widget.

The widget SHALL display the authorized active-sandbox count over the selected historical range using daily points.

The widget SHALL use the label **Active sandboxes** and SHALL NOT describe the series as generic activity, source freshness, or all-sources-current status.

The widget SHALL remain available when the active-sandbox metric is available even if another dashboard metric source fails.

---

### Requirement: WEB-OPS-30 -- Attention Required Widget

The overview SHALL include an **Attention required** widget below the Resource summary widget.

The widget SHALL show grouped counts for authorized resources requiring attention, including failed gateways, degraded gateways, expiring sandboxes, and a combined **Idle or orphaned sandboxes** row when those counts are available.

The widget SHALL show grouped counts rather than individual resource identities in the initial overview release. Individual resource rows are out of scope until the API exposes authorized resource identifiers and attention reasons.

The widget SHALL present grouped counts only. Resource-list navigation is out of scope for this overview release. The widget is the reference example of a count-only status summary, which `patterns/status-summary.md` allows while no filtered resource list exists.

The widget reads the `provisioned-gateways` metric (its `status.failed` and `status.degraded` counts) and the `provisioned-sandboxes` metric (its `expiringSandboxes`, `idleSandboxes`, and `orphanedSandboxes` counts). It SHALL NOT turn a missing metric or a missing count into `0`:

- When the `provisioned-gateways` or the `provisioned-sandboxes` metric is missing from the result, the widget body SHALL be the shared `DashboardMetricUnavailable` state (WEB-OPS-08). Its reason SHALL follow WEB-OPS-08 for the missing metric, using the gateway metric when both are missing.
- When both metrics are present, the widget SHALL show one row for each group whose count is greater than zero. A group whose count field is absent from a present metric SHALL show its row with the localized **Unknown** value (WEB-OPS-08). The combined **Idle or orphaned sandboxes** row SHALL show **Unknown** when either of its two counts is absent.
- The widget SHALL say that no resources need attention only when both metrics are present, every count is present, and every count is zero.

The widget header icon SHALL be the shared status icon (WEB-OPS-36) of the highest severity present, in the `patterns/status-summary.md` precedence. The first matching row applies:

| Header icon | When |
| --- | --- |
| Unknown | The widget body is the `DashboardMetricUnavailable` state, because the `provisioned-gateways` or the `provisioned-sandboxes` metric is missing, even when a known count in the other metric is greater than zero. |
| Danger | The failed-gateway count is greater than zero. |
| Warning | No gateway failed, and the degraded-gateway, expiring-sandbox, idle-sandbox, or orphaned-sandbox count is greater than zero. |
| Success (good) | Both metrics are present, every count is present, and every count is zero. |
| Unknown | Every other case: a metric or a count is missing and no known count is greater than zero. |

The header icon sits next to the widget title, and the body states the counts or the unavailable state in text, so the icon SHALL be hidden from assistive technology.

An unavailable body uses the unknown icon so that the icon never signals a severity that the body does not state in text. Sources: issue #1357 ("missing data is unknown"), the homepage rule that the Gateway health header icon is unknown while the card is unavailable (`homepage.spec.md`, WEB-HOME-06), and the `patterns/status-summary.md` accessibility rules "Keep summary label and icon together" and "Expose affected-resource counts and names in text" (spec review of PR #1505, resolved gap).

#### Scenario: WEB-OPS-30.01 -- Attention widget shows grouped counts

- GIVEN the authorized scope contains one failed gateway and four expiring sandboxes
- WHEN the overview renders
- THEN the Attention required widget SHALL show those grouped counts

#### Scenario: WEB-OPS-30.02 -- No resources need attention

- GIVEN every authorized gateway and sandbox is healthy or active
- WHEN the overview renders
- THEN the Attention required widget SHALL show zero attention items and no danger icon in the summary row
- AND the widget header icon SHALL be the shared success status icon

#### Scenario: WEB-OPS-30.03 -- A missing metric is unavailable, not zero

- GIVEN the `gateway-metrics` source failed while other sources succeeded, so the result omits `provisioned-gateways` and `provisioned-sandboxes`
- WHEN the overview renders
- THEN the Attention required widget SHALL show the `DashboardMetricUnavailable` state with the `load-failed` reason
- AND it SHALL NOT say that no resources need attention
- AND the widget header icon SHALL be the shared unknown status icon

#### Scenario: WEB-OPS-30.04 -- Header icon follows the highest severity

- GIVEN the authorized scope contains one failed gateway and two degraded gateways
- WHEN the overview renders
- THEN the Attention required widget header icon SHALL be the shared danger status icon
- GIVEN instead the authorized scope contains no failed gateway, two degraded gateways, and three idle sandboxes
- WHEN the overview renders
- THEN the widget header icon SHALL be the shared warning status icon

#### Scenario: WEB-OPS-30.05 -- A missing count shows Unknown

- GIVEN both metrics are present, the gateway status reports zero failed and zero degraded gateways, and the `provisioned-sandboxes` metric has no `expiringSandboxes` count
- WHEN the overview renders
- THEN the Expiring sandboxes row SHALL show the localized **Unknown** value
- AND the widget SHALL NOT say that no resources need attention
- AND the widget header icon SHALL be the shared unknown status icon

#### Scenario: WEB-OPS-30.06 -- An unavailable body keeps the unknown icon

- GIVEN the `provisioned-gateways` metric reports one failed gateway and the result has no `provisioned-sandboxes` metric
- WHEN the overview renders
- THEN the Attention required widget SHALL show the `DashboardMetricUnavailable` state
- AND the widget header icon SHALL be the shared unknown status icon, not the danger icon

---

### Requirement: WEB-OPS-09 -- Metrics Refresh Policy

`useGetMetricsData` SHALL load metrics through TanStack Query with:

- `queryKey` from `operationalDashboardMetricsQueryKey()` (`["operational-dashboard", "metrics"]`)
- `refetchInterval` and `staleTime` of `operationalDashboardRefreshMilliseconds` (`900_000` ms - 15 minutes)
- `enabled` controlled by the page (disabled when static `metrics` props are supplied for Storybook/tests)

The page SHALL expose a manual refresh control that calls `refetch()` on the query. While a refetch is in flight, the refresh button SHALL expose a localized refreshing state and SHALL remain in that state until every metric source fetch in the current invocation has settled (succeeded or failed).

#### Scenario: WEB-OPS-09.01 -- Total initial load failure blocks the grid

- GIVEN no metrics have ever loaded successfully
- WHEN every metric source fails on the first fetch
- THEN a danger `Alert` with localized title and body SHALL be shown
- AND the widget grid SHALL NOT render

#### Scenario: WEB-OPS-09.02 -- Partial initial load shows warning and available data

- GIVEN no metrics have ever loaded successfully
- WHEN at least one metric source succeeds and at least one metric source fails
- THEN a warning `Alert` with localized title and body SHALL be shown indicating that some metrics could not be loaded and the dashboard may be incomplete
- AND the widget grid SHALL render with every successfully loaded metric
- AND widgets for omitted metrics SHALL render the localized metric-unavailable state while summary rows render the localized **Unknown** value (WEB-OPS-08)

#### Scenario: WEB-OPS-09.03 -- Refresh with partial failure preserves last data for failed sources

- GIVEN metrics loaded successfully on a prior fetch
- WHEN a subsequent refetch completes with at least one metric source failure
- THEN a warning `Alert` SHALL be shown indicating that some metrics could not be refreshed and the dashboard may show stale or missing data
- AND the widget grid SHALL continue displaying the last successful value for each metric whose source failed on this fetch
- AND metrics whose sources succeeded on this fetch SHALL display the refreshed values

#### Scenario: WEB-OPS-09.04 -- Refresh with total failure preserves all last data

- GIVEN metrics loaded successfully on a prior fetch
- WHEN a subsequent refetch fails for every metric source
- THEN a warning `Alert` SHALL be shown
- AND the widget grid SHALL continue displaying the last successful metrics from the prior fetch

---

### Requirement: WEB-OPS-35 -- Dashboard Load Error Recovery

Every dashboard page in `packages/operational-dashboard-ui` SHALL offer recovery from a load failure (`patterns/error-recovery.md`, `patterns/metric-unavailable.md`):

- The **total initial-load error** (no data has ever loaded and every source failed, WEB-OPS-09.01) SHALL be a danger `Alert` whose title names that page's dashboard, with a **Retry** `AlertActionLink`.
- The **partial initial-load warning** (some sources failed on the first load, WEB-OPS-09.02) SHALL be a warning `Alert` with a **Retry** `AlertActionLink`.

On the partial initial-load warning, the retry action SHALL keep the label **Refresh all data now** that the adoption, reliability, usage, and cost pages already use for this warning, so the same warning has the same action on every dashboard. In the table below, "Retry" names the retry action, not its label.

Retry SHALL call the page's metrics query `refetch`, which reloads every source of the page. While the query is fetching, Retry SHALL be disabled. When the refetch succeeds, the alert SHALL go away and the grid SHALL render the loaded metrics. When it fails, the page SHALL show the state that the new result selects (WEB-OPS-09). Each alert SHALL have one Retry action; a page that already has one SHALL NOT get a second.

This applies to these pages and alerts:

| Page | Total initial-load error | Partial initial-load warning |
| --- | --- | --- |
| Operational (this spec) | Retry | Retry |
| Provisioning (`provisioning-dashboard.spec.md`, FR-020, FR-034) | Retry; the title names the provisioning dashboard, not the operational dashboard | Retry |
| Platform inventory (`platform/platform-inventory.spec.md`, PLAT-INV-08) | Retry; the title names the Platform inventory dashboard | Retry |
| Adoption (`adoption-dashboard.spec.md`, ADO-DASH-08) | Retry | Retry (existing) |
| Reliability (`reliability-dashboard.spec.md`, REL-DASH-09) | Retry | Retry (existing) |
| Usage (`usage-dashboard.spec.md`, WEB-USE-05) | Retry | Retry on the partial-source warning (existing) |
| Cost (`cost-dashboard.spec.md`, WEB-COST-06) | Retry | Retry on the partial-source warning (existing) |

The provisioning and Platform inventory pages show only some of the metrics that the shared metrics query loads. On those two pages the partial initial-load warning SHALL appear when the result lists a failed source that feeds a metric the page shows (`DASHBOARD_METRIC_SOURCE_METRIC_IDS`); a failed source whose metrics the page does not show SHALL NOT raise the warning there. The refresh-error warning that follows an earlier successful load (WEB-OPS-09.03, WEB-OPS-09.04) keeps the page's refresh control as its recovery.

#### Scenario: WEB-OPS-35.01 -- Total initial-load error offers retry

- GIVEN no operational metrics have loaded
- WHEN every metric source fails on the first fetch
- THEN a danger `Alert` titled for the operational dashboard SHALL be shown with an enabled **Retry** action
- AND activating **Retry** SHALL refetch the metrics query
- AND **Retry** SHALL be disabled while the refetch is in flight

#### Scenario: WEB-OPS-35.02 -- Retry after a total failure renders the grid

- GIVEN the operational dashboard shows the total initial-load error
- WHEN the user activates **Retry** and every source succeeds
- THEN the danger alert SHALL go away
- AND the widget grid SHALL render the loaded metrics

#### Scenario: WEB-OPS-35.03 -- Partial initial-load warning offers retry

- GIVEN no operational metrics have loaded
- WHEN at least one source succeeds and at least one fails on the first fetch
- THEN the partial-load warning `Alert` SHALL offer a **Retry** action
- AND the widgets for the failed sources SHALL show the `load-failed` unavailable state (WEB-OPS-08)

#### Scenario: WEB-OPS-35.04 -- Each dashboard names itself and has one retry

- GIVEN the provisioning, adoption, reliability, usage, and cost dashboards each fail every source on the first fetch
- WHEN each page renders
- THEN each danger `Alert` title SHALL name that page's dashboard
- AND each SHALL offer exactly one **Retry** action
- AND a page whose partial-load warning already had a Retry action SHALL still show exactly one Retry action on it

#### Scenario: WEB-OPS-35.05 -- Provisioning and inventory warnings are scoped to the page

- GIVEN the first fetch of the shared metrics query succeeds for some sources, and the `platform-inventory` source fails
- WHEN the Platform inventory dashboard renders
- THEN it SHALL show the partial initial-load warning with one Retry action
- WHEN instead only a source that feeds none of the Platform inventory metrics fails
- THEN the Platform inventory dashboard SHALL NOT show the partial initial-load warning
- AND the provisioning dashboard SHALL show the warning only when a failed source feeds one of its widgets

---

### Requirement: WEB-OPS-19 -- Independent Metric Sources and Partial Failure

The host `DashboardControlPlane` adapter SHALL load operational metrics from independent sources. A failure in one source SHALL NOT prevent other sources from contributing metrics to the same `getOperationalMetrics` invocation.

| Source                                                                                                                                                                                                          | Metric IDs affected                                                                                              |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| BFF `gateway-metrics` fetch (`GET /api/metrics/gateways`, `GET /api/metrics/gateway-sandboxes`, optional `GET /api/metrics/gateway-provision-duration`, optional `GET /api/metrics/gateway-provision-outcomes`) | `provisioned-gateways`, `provisioned-sandboxes`, `provision-time` (optional), `provision-reliability` (optional) |
| BFF `GET /api/metrics/registered-users` (`registered-users`)                                                                                                                                                    | `registered-users`                                                                                               |
| BFF `GET /api/metrics/cluster-memory`                                                                                                                                                                           | `memory`                                                                                                         |
| BFF `GET /api/metrics/cluster-cpu`                                                                                                                                                                              | `cpu`                                                                                                            |
| BFF `GET /api/metrics/cluster-pods`                                                                                                                                                                             | `pods`                                                                                                           |
| BFF `GET /api/metrics/cluster-nodes`                                                                                                                                                                            | `nodes`                                                                                                          |
| BFF `GET /api/metrics/platform-inventory` (`platform-inventory`)                                                                                                                                                | `managed-clusters`                                                                                               |
| HyperShell API gateway list grouped by observed `gateway_version` (`gateway-release-distribution`)                                                                                                              | `gateway-releases`                                                                                               |
| BFF `GET /api/metrics/resource-readiness`                                                                                                                                                                      | `pod-and-sandbox-readiness`                                                                                      |
| BFF `GET /api/metrics/certificate-health`                                                                                                                                                                      | `certificate-health`                                                                                            |

The adapter SHALL fetch these sources concurrently. When a source fails (network error, non-success HTTP status, inconsistent pagination, or other adapter validation error for that source), the adapter SHALL:

- Omit every metric ID owned by that source from the returned `metrics` array
- NOT synthesize zero, empty, or placeholder values for failed metrics
- NOT throw from `getOperationalMetrics` solely because one or more sources failed

`getOperationalMetrics` SHALL throw only when every metric source fails or when the request is aborted.

When at least one source succeeds, the adapter SHALL return `OperationalDashboardMetrics` with:

- `lastSuccessfulRefresh` set to the current time
- `metrics` containing only the metrics from successful sources

Workflow probes for `get-operational-metrics` SHALL record outcome `succeeded` when at least one metric source succeeds and outcome `failed` only when every source fails or the invocation is aborted. When one or more sources fail but at least one succeeds, the adapter or application layer SHALL publish an additional probe (for example `dashboard.metrics.partial-failure`) with outcome `failed`, naming the failed source identifiers.

The dashboard page SHALL derive partial-failure warnings from the adapter result (omitted expected metrics and/or explicit failure metadata) rather than treating a partial response as a query error that blocks the grid.

#### Scenario: WEB-OPS-19.04 -- No qualifying provision-time samples omit only provision time

- GIVEN `GET /api/metrics/gateways` and `GET /api/metrics/gateway-sandboxes` succeed
- AND `GET /api/metrics/gateway-provision-duration` returns no qualifying histogram observations
- WHEN `getOperationalMetrics` runs
- THEN `provisioned-gateways` and `provisioned-sandboxes` SHALL still be emitted
- AND `provision-time` SHALL be omitted
- AND the Provisioning snapshot SHALL render the localized **Unknown** value for provision time
- AND the dashboard SHALL NOT enter the total load-error state

#### Scenario: WEB-OPS-19.05 -- No qualifying provision-outcomes omit only provision reliability

- GIVEN `GET /api/metrics/gateways` succeeds
- AND `GET /api/metrics/gateway-provision-outcomes` fails or returns `success_rate_percent: null`
- WHEN `getOperationalMetrics` runs
- THEN `provisioned-gateways` SHALL still be emitted
- AND `provision-reliability` SHALL be omitted
- AND the Provisioning snapshot SHALL render the localized **Unknown** value for provision reliability
- AND the dashboard SHALL NOT enter the total load-error state

#### Scenario: WEB-OPS-19.06 -- Gateway metrics failure does not hide release distribution

- GIVEN gateway list and gateway release list aggregation succeed
- AND the `gateway-metrics` Prometheus source fails
- WHEN the operator opens `/dashboard`
- THEN the Gateway releases widget SHALL display loaded release rows
- AND the Gateway status and Resource summary widgets SHALL render their localized unavailable values

#### Scenario: WEB-OPS-19.07 -- Gateway list failure omits only release distribution

- GIVEN every other metric source succeeds
- AND gateway list aggregation fails
- WHEN the operator opens `/dashboard`
- THEN the Gateway releases widget SHALL render the localized metric-unavailable state
- AND other connected widgets SHALL remain populated

---

### Requirement: WEB-OPS-10 -- Widgetized Grid Layout

The dashboard SHALL use PatternFly's `@patternfly/widgetized-dashboard` (`GridLayout`, `WidgetDrawer`, `AddWidgetsButton`) with a four-column grid on `xl`, `lg`, and `md` breakpoints and a single-column stack on `sm`.

The default overview layout template (`defaultDashboardLayoutTemplate`) SHALL place the compact overview widgets listed below. The overview SHALL NOT include the Provisioning dashboard widgets; those widgets belong on `/dashboard/provisioning`.

| Widget type             | Layout item `i`           | Default position (4-column) |
| ----------------------- | ------------------------- | --------------------------- |
| `resource-summary`      | `resource-summary#1`      | Columns 0-1, row 1          |
| `gateway-status`        | `gateway-status#1`        | Column 2, row 1             |
| `sandbox-status`        | `sandbox-status#1`        | Column 3, row 1             |
| `active-sandboxes`      | `active-sandboxes#1`      | Columns 0-1, row 2          |
| `provisioning-snapshot` | `provisioning-snapshot#1` | Column 2, row 2             |
| `gateway-releases`      | `gateway-releases#1`      | Column 3, row 2             |
| `attention-required`    | `attention-required#1`    | Columns 0-1, row 3          |
| `pod-and-sandbox-readiness` | `pod-and-sandbox-readiness#1` | Column 2, row 3       |
| `certificate-health`    | `certificate-health#1`    | Column 3, row 3             |

On `sm`, the nine overview widgets SHALL stack in the table order above. The dashboard SHALL retain widgetized-dashboard drag, resize, remove, add-widget, reset, and sanitized local persistence behavior at every supported breakpoint.

The dashboard SHALL place the manual refresh control and relative update label together beside the secondary navigation. The range selector and reset/add-widget controls SHALL appear above the grid, with reset and add-widget controls aligned to the right when space permits. The update label SHALL use `Updated under 1 minute ago`, `Updated 1 minute ago`, or `Updated X minutes ago` based on elapsed time since the last successful refresh.

Every dashboard page in the package, including the provisioning and Platform inventory pages, SHALL show this update label next to its refresh control in the shared `DashboardNavigation` (`patterns/dashboard-page.md`, data age). The elapsed time SHALL come from the `lastSuccessfulRefresh` time of the page's metrics result and SHALL update at least once a minute. Before the first successful load the page SHALL show no update label.

Widget titles in the layout template SHALL be localized via `localizeDashboardLayoutTemplate` using the package `messages` catalog.

Users SHALL be able to add widgets from the drawer, drag to rearrange, and remove widgets. The add-widgets button SHALL be hidden when every known widget type is already on the grid. A "Reset to default" link SHALL restore `defaultDashboardLayoutTemplate` and close the drawer.

#### Scenario: WEB-OPS-10.01 -- Reset restores the default layout

- GIVEN the user has rearranged widgets
- WHEN they activate reset to default
- THEN the grid SHALL return to `defaultDashboardLayoutTemplate`
- AND the updated layout SHALL be persisted (WEB-OPS-11)

---

### Requirement: WEB-OPS-11 -- Layout Persistence

The dashboard SHALL persist the sanitized layout template to `localStorage` under the key `hypershell.operational-dashboard.layout.v48`.

Each incompatible default-layout change SHALL bump the storage key. The current
`v48` key represents the nine-widget overview and its current widget heights.

On mount, a saved template SHALL be loaded when it parses as valid JSON and contains an array entry for every responsive variant (`xl`, `lg`, `md`, `sm`). Invalid or corrupt saved state SHALL fall back to the default template without surfacing an error to the user.

Saved layouts SHALL be passed through `stripRemovedWidgetTypes` before render
and persistence. The function SHALL remove the four entries in
`REMOVED_WIDGET_TYPES`: `provisioned-sandboxes`, `reconciliation-successes`,
`reconciliation-over-time`, and `managed-database-status`.

Duplicate layout item `i` values in a single variant SHALL be deduplicated on save (first occurrence wins). Duplicate metric `widgetType` entries (every type except `section-title`) SHALL also be deduplicated on save (first occurrence wins). Multiple `section-title` instances with distinct `i` values SHALL be preserved.

When persistence fails (for example, storage quota exceeded), the dashboard SHALL continue to function in memory and SHALL publish a `dashboard.layout.template.persistence-failed` probe with outcome `failed`.

#### Scenario: WEB-OPS-11.01 -- Saved layout survives reload

- GIVEN the user removed the `attention-required` widget and the layout was saved
- WHEN they reload the browser
- THEN the grid SHALL render without the `attention-required` widget

---

### Requirement: WEB-OPS-12 -- Gateway Status Widget

The `gateway-status` widget SHALL render a `GatewayStatusChart` donut using the shared `StatusDonutChart` primitive (`@patternfly/react-charts/victory` `ChartDonut`), driven by the `provisioned-gateways` metric's `status` and `value` fields.

The default layout template SHALL place `gateway-status` at `GATEWAY_STATUS_WIDGET_HEIGHT`. The sandbox-status widget SHALL use the same height. Gateway releases SHALL use its compact stat-panel height, currently equal to the status-widget height.

The chart SHALL:

- Include only buckets with count greater than zero
- Use the shared chart status colors (WEB-OPS-36): healthy uses the success color, provisioning the info color, degraded the warning color, and failed the danger color
- Resize with its container via `ResizeObserver`
- Expose localized `ariaTitle` and `ariaDesc` attributes
- Show the total gateway count as the chart title and a localized "Gateways" subtitle
- Use gateway-specific bucket labels (`Healthy`, `Provisioning`, `Degraded`, `Failed`)

When `status` is absent or all bucket counts are zero, the chart area SHALL render nothing (the widget shell remains).

If the metric includes `trend` data, a `TrendSparklineChart` SHALL render below the donut with caption **Last 7 days** (`platform/gateway-fleet-total-trend.spec.md` OBS-GFT-06); otherwise the sparkline SHALL be omitted.

#### Scenario: WEB-OPS-12.01 -- Degraded and failed counts appear in gateway status

- GIVEN the gateway status metric has 2 failed and 3 degraded gateways
- WHEN the Gateway status widget renders
- THEN failed and degraded segments SHALL appear with danger and warning colors respectively
- AND healthy-only fleets SHALL omit those zero-count segments

---

### Requirement: WEB-OPS-16 -- Status Donut Presentation

Gateway and node inventory metrics that expose `OperationalMetric.value` plus `OperationalMetric.status` SHALL share a common status-donut presentation stack in `packages/operational-dashboard-ui`:

| Layer                                            | Responsibility                                                                                 |
| ------------------------------------------------ | ---------------------------------------------------------------------------------------------- |
| `StatusDonutChart`                               | Shared `ChartDonut` shell: resize handling, padding, legend layout, and dark-mode label tokens |
| `buildStatusDonutData`                           | Shared series builder that omits zero-count buckets                                            |
| `buildGatewayStatusData` / `buildNodeStatusData` | Domain-specific bucket order, bucket appearances, and localized labels                         |
| `GatewayStatusChart` / `NodeStatusChart`         | Thin wrappers that map each metric to the shared chart                                         |

The package SHALL export `StatusDonutChart`, its data types, the Sandbox status bucket-to-appearance mapping, the Sandbox status builder (`buildSandboxStatusData`), and the localized status donut legend and data label helpers (`statusDonutLegendName`, `statusDonutDataLabel`) from its public entry point (`src/index.ts`), so the web console homepage donuts use the same chart, the same sandbox buckets and labels, and the same legend text (`homepage.spec.md` WEB-HOME-07).

`GatewayStatusChart` SHALL remain the presentation for the `gateway-status` widget (`provisioned-gateways` metric). `NodeStatusChart` SHALL be the presentation for the `nodes` widget and metric.

Each domain builder SHALL map its buckets to status appearances and SHALL take each bucket color from the shared chart status colors (WEB-OPS-36):

| Donut | Success | Warning | Danger | Info | Gray |
| --- | --- | --- | --- | --- | --- |
| Gateway status | Healthy | Degraded | Failed | Provisioning | - |
| Sandbox status | Active | Expiring | Orphaned | Idle | - |
| Node status | Ready | - | Not ready | - | - |

Node status donuts SHALL reuse the same `status.healthy` and `status.failed` keys as the adapter mapping in `platform/cluster-nodes.spec.md` OBS-NODE-05, but SHALL render localized **Ready** and **Not ready** labels instead of gateway vocabulary.

`NodeStatusCard` SHALL wrap `NodeStatusChart` with the same card shell used by `GatewayStatusCard`. The `nodes` widget SHALL appear on the Provisioning dashboard (`web-console/provisioning-dashboard.spec.md` FR-010). The operational overview default layout and add-widgets drawer SHALL NOT offer a `nodes` widget. The `nodes` widget SHALL NOT render a trend sparkline. `NodeStatusChart` SHALL use the compact `StatusDonutChart` size without a chart subtitle (the widget title already identifies the metric) and reduced card-body padding so the donut is not clipped.

When `status` is absent or all bucket counts are zero, status donut charts SHALL render nothing while their widget shell remains.

#### Scenario: WEB-OPS-16.01 -- Node status donut shows ready and not-ready segments

- GIVEN the `nodes` metric has `value: "8"` and `status: { healthy: 7, failed: 1 }`
- WHEN `NodeStatusChart` renders
- THEN the donut SHALL show a Ready segment of `7` and a Not ready segment of `1`
- AND the chart center title SHALL show `8`
- AND the widget title SHALL be localized "Nodes"
- AND the chart SHALL NOT render a donut subtitle

---

### Requirement: WEB-OPS-17 -- Pod Capacity Widget

The `pods` widget SHALL render `PodCapacityChart` when the metric includes `unit`, `total`, and `podPhases`. `PodCapacityCard` SHALL wrap `PodCapacityChart` with the same card shell used by `GatewayStatusCard` and `NodeStatusCard`.

`PodCapacityChart` SHALL use the compact `StatusDonutChart` size. When a donut subtitle is rendered, the chart SHALL use expanded compact height and padding so the subtitle and legend are not clipped. The chart center title SHALL show **used** pods (`value`). The chart subtitle SHALL read "of {total} pods". Segments SHALL include Running, Pending, Failed, Succeeded, Unknown (from `podPhases`), plus an **Unused** segment for `total - value` (available capacity). Segment colors SHALL come from the shared chart status colors (WEB-OPS-36): Running and Succeeded use the success color, because a succeeded pod completed normally; Pending uses the info color; Failed uses the danger color; Unknown and Unused use the gray color.

The `pods` widget SHALL appear on the Provisioning dashboard (`web-console/provisioning-dashboard.spec.md` FR-011). The operational overview default layout and add-widgets drawer SHALL NOT offer a `pods` widget.

The `pods` widget SHALL show current state only. It SHALL NOT render a trend sparkline, even when `pods.trend.points` is present (`web-console/provisioning-dashboard.spec.md` FR-011, WEB-OPS-08).

When `podPhases` is absent, `PodCapacityChart` SHALL render nothing while its widget shell remains.

#### Scenario: WEB-OPS-17.01 -- Pod capacity donut shows phase and unused segments

- GIVEN the `pods` metric has `value: "548"`, `total: "2000"`, `unit: "pods"`, and `podPhases: { running: 500, pending: 12, succeeded: 20, failed: 16, unknown: 0 }`
- WHEN `PodCapacityChart` renders
- THEN the donut SHALL show phase segments matching `podPhases` and an Unused segment of `1452`
- AND the chart center title SHALL show `548`
- AND the chart subtitle SHALL read "of 2000 pods"
- AND the widget title SHALL be localized "Pods"

#### Scenario: WEB-OPS-17.04 -- Succeeded pods use the success color

- GIVEN the `pods` metric has `podPhases: { running: 500, pending: 12, succeeded: 20, failed: 16, unknown: 3 }`
- WHEN `PodCapacityChart` renders
- THEN the Running and Succeeded segments SHALL use the shared success chart color
- AND the Pending segment SHALL use the info color, the Failed segment the danger color, and the Unknown and Unused segments the gray color
- AND no segment SHALL use the warning color

#### Scenario: WEB-OPS-17.03 -- Pods widget shows capacity donut without a trend sparkline

- GIVEN the `pods` metric has instant capacity and phase fields
- AND `trend.points` contains at least two daily used pod counts
- WHEN the Provisioning dashboard pods widget renders
- THEN a capacity donut SHALL appear
- AND no trend sparkline SHALL appear

---

### Requirement: WEB-OPS-13 -- Metric and Utilization Widgets

**Metric cards** (`MetricCard`) SHALL center a large heading with the metric value and an optional subtitle. When `trend.points` is present, a `TrendSparklineChart` SHALL render beneath the heading.

**Utilization widgets** (`cpu`, `memory`) SHALL render `UtilizationCard`, which wraps `UtilizationChart` when the metric includes both `unit` and `total`. Utilization percentage SHALL be `round((value / total) * 100)`. Status icons SHALL use thresholds: warning at `>= 60%`, danger at `>= 90%`, and success below `60%`. The icon for each level SHALL come from the shared status icons (WEB-OPS-36). The utilization donut SHALL color the used share with a categorical chart color and the unused share with the gray color (WEB-OPS-36); a page SHALL NOT pass its own color. Because the fill does not change with the level, `UtilizationChart` SHALL show the level next to the donut: the shared status icon of the level, hidden from assistive technology, followed by visible localized text that names the level and the percentage (`Normal utilization: 45%`, `High utilization: 63%`, `Critical utilization: 95%`). Every widget that renders `UtilizationChart`, including the operational dashboard CPU and memory widgets and the usage dashboard sandbox utilization widget, SHALL therefore show the level inside the widget.

When `trend.points` contains at least two entries, `UtilizationCard` SHALL render
a `TrendSparklineChart` below the utilization chart with a caption matching the
selected 7-day or 30-day range (`platform/hub-cluster-utilization-trends.spec.md`
OBS-HCUT-08).

The `pods` widget SHALL use `PodCapacityChart` (WEB-OPS-17), not
`UtilizationChart`. The pods widget SHALL NOT render a trend sparkline
(WEB-OPS-17). The Provisioning dashboard System summary pods row SHALL show
utilization percentage from the same `pods` metric and SHALL show a failed pod
count when `podPhases.failed` is non-zero.

#### Scenario: WEB-OPS-13.01 -- Utilization widget without capacity fields

- GIVEN the `memory` metric has `value` but no `unit` or `total`
- WHEN the memory widget renders
- THEN the utilization donut SHALL NOT render
- AND the widget SHALL show the raw value only

#### Scenario: WEB-OPS-13.02 -- Utilization level shows inside the widget

- GIVEN the usage dashboard sandbox utilization metric has `value` `323` and `total` `340`
- WHEN the sandbox utilization widget renders
- THEN the donut SHALL color the used share with a categorical chart color
- AND the widget SHALL show the shared danger status icon followed by the visible text `Critical utilization: 95%`
- AND a value below `60%` SHALL show the success icon with `Normal utilization`, and a value from `60%` to below `90%` SHALL show the warning icon with `High utilization`

---

### Requirement: WEB-OPS-14 -- Localization and Accessibility

All user-visible dashboard strings SHALL be declared with `defineMessages` in the operational-dashboard-ui package and rendered through `react-intl`. No literal user-facing string SHALL appear in JSX.

The web-console host SHALL extract dashboard message IDs into its `locales/en.json` catalog for production rendering.

Loading states SHALL use a `Spinner` with a localized `aria-label` on the initial load only (before any metrics are available). Empty, partial-failure, and total-failure states SHALL use PatternFly `EmptyState` or `Alert` with localized titles and bodies. Partial-failure warnings SHALL use the `warning` alert variant; total initial-load failure SHALL use the `danger` variant. The operational-dashboard-ui package SHALL declare localized `partialLoadWarningTitle` and `partialLoadWarningBody` messages (or equivalent IDs) for the warning shown when one or more metric sources fail but the grid still renders. Refresh-time partial failures MAY reuse the same warning copy or dedicated refresh-partial-failure messages; in all cases the alert SHALL state that some metrics could not be loaded or refreshed and that the dashboard may be incomplete or stale. Interactive trend and status icons SHALL expose localized `aria-label` values via `Tooltip` or button labels.

#### Scenario: WEB-OPS-14.01 -- Page description introduces the operational overview

- GIVEN the dashboard page loads
- WHEN the description paragraph renders
- THEN it SHALL describe the current operational questions: what needs attention, whether gateways and sandboxes are healthy, and whether provisioning or capacity changed enough to investigate
- AND the page controls SHALL provide a manual Refresh action and the selected historical range

---

### Requirement: WEB-OPS-36 -- Shared Status Colors and Icons

Every dashboard page, widget, and chart in `packages/operational-dashboard-ui` SHALL take status icons, status colors, and chart colors from the shared status module that `packages/gateway-management-ui` exports next to `GatewayStatus` (`patterns/foundations/icon-status-tokens.md`). The operational dashboard package SHALL declare that package as a workspace dependency and SHALL import only its public exports. The package SHALL NOT keep its own status-to-icon or status-to-color map, and SHALL NOT pick a status icon in page code.

- **Chart status colors.** A segment, bar, or line that shows a status SHALL use the chart status color of its appearance: success, warning, danger, info for pending and in-progress values, and the chart neutral color for unknown, inactive, unused, and neutral values. The colors are PatternFly tokens passed as CSS `var()` values.
- **Categorical colors.** A series that is a category and not a status, such as a provider, a region, or the CPU and memory utilization fill, SHALL use the shared saturated PatternFly chart color tokens in this fixed order: blue, purple, teal, then black/neutral. Categorical colors SHALL NOT use red, yellow, green, or other status-like hues. An unknown category bucket SHALL use the chart neutral color.
- **No hex values.** Production TypeScript and CSS in the package SHALL contain no hex color for a status, a category, or a chart, and no hex fallback.
- **Status icons.** An icon that shows a status, such as the utilization level, a summary-row gateway status count, the attention danger icon, or the inventory exception indicator, SHALL be the shared status icon of its appearance. An icon that sits next to visible text with the same meaning SHALL be hidden from assistive technology. An indicator with no visible status text SHALL expose a localized name that states the severity and count through its `Tooltip` and button label (WEB-OPS-14).
- **Legends.** Every colored series SHALL have a legend entry or label, so color is not the only carrier of meaning.

#### Scenario: WEB-OPS-36.01 -- Charts use token colors

- GIVEN the operational, provisioning, and platform inventory dashboards render with fixture metrics that include every status bucket
- WHEN the chart color scales are inspected
- THEN every status segment SHALL use the `var()` token of its appearance from the shared module
- AND no chart color SHALL be a hex value

#### Scenario: WEB-OPS-36.02 -- Inventory exception icons carry their meaning

- GIVEN the managed cluster metric has 1 failed and 2 degraded `inventoryStatus` buckets
- WHEN the Platform inventory exception row renders
- THEN it SHALL show the shared danger and warning status icons
- AND each icon SHALL have a localized accessible name that states its severity and count

#### Scenario: WEB-OPS-36.03 -- The package keeps no local status map

- GIVEN the package source
- WHEN it is searched for status colors and status icon choices
- THEN status icons and colors SHALL come only from the shared status module
- AND no production file SHALL contain a hex color

---

### Requirement: WEB-OPS-18 -- Non-Displayable Metric Values

The dashboard SHALL never render the literal strings `NaN`, `Infinity`, or `-Infinity` to users.

When an `OperationalMetric.value` (or utilization `total`) is not a finite decimal string - including when numeric coercion yields `NaN` or another non-finite number - presentation widgets SHALL display the localized message **Metric couldn't be determined** instead of the raw value.

This rule SHALL apply to metric cards, summary rows, utilization widgets, and status-donut center titles. Widgets that normally combine a value with a label or unit (for example `{value} {label}` or `{value} {unit}`) SHALL show only the fallback message when the value is non-displayable; they SHALL NOT append the metric label or unit after the fallback.

Utilization status icons and percentage calculations SHALL be omitted when `value` or `total` is non-displayable.

The fallback message SHALL be declared in the operational-dashboard-ui `messages` catalog and rendered through `react-intl`.

#### Scenario: WEB-OPS-18.01 -- Sandboxes widget hides NaN

- GIVEN the `provisioned-sandboxes` metric has `value: "NaN"`
- WHEN the Active sandboxes widget or Resource summary row renders
- THEN the user SHALL see the localized **Metric couldn't be determined** message
- AND the user SHALL NOT see `NaN`

#### Scenario: WEB-OPS-18.02 -- Utilization row omits percentage for non-displayable capacity

- GIVEN the `memory` metric has `value: "4"`, `unit: "GiB"`, and `total: "NaN"`
- WHEN the Provisioning dashboard System summary memory row renders
- THEN the user SHALL see the localized **Metric couldn't be determined** message
- AND no utilization status icon SHALL appear

---

### Requirement: WEB-OPS-15 -- Verification Fixtures

The operational-dashboard-ui package SHALL ship `mockOperationalDashboardMetrics` containing all widget metric IDs with representative fields matching production adapter output (`status`, `podPhases`, `unit`, `total`, and `trend` where applicable). Fixtures for hub-cluster `memory`, `cpu`, and `pods` SHALL include representative 7-day `trend.points` to match adapter output (`platform/hub-cluster-utilization-trends.spec.md` OBS-HCUT-10). The `memory` and `cpu` fixtures exercise usage trend sparklines. The `pods` fixture exercises the rule that the pods widget ignores `trend` (WEB-OPS-17).

The web console SHALL provide Storybook stories for default, loading, partial-load-warning, total-initial-load-error, and refresh-partial-failure states using mock or stub `DashboardControlPlane` adapters. The operational stories SHALL also show the Attention required widget in its metric-unavailable state (WEB-OPS-30), for example in the partial-load-warning story with the gateway source failed.

The host mock adapter (`createMockDashboardControlPlane`) MAY introduce an artificial delay for demo purposes; production adapters SHALL NOT.

#### Scenario: WEB-OPS-15.01 -- Storybook renders the full widget grid

- GIVEN `mockOperationalDashboardMetrics` is supplied to `OperationalDashboardPage`
- WHEN the default Storybook story renders
- THEN all default-layout widgets SHALL mount without calling the HyperShell API

---

### Requirement: WEB-OPS-25 -- Gateway Releases Widget

The operational dashboard SHALL include a `gateway-releases` widget that presents authorized-scope gateway counts grouped by each gateway's observed `gateway_version`. Aggregation rules, the `gateway-releases` metric contract, and dashboard authorization are defined in `platform/gateway-release-distribution.spec.md`.

The widget SHALL load from the independent `gateway-release-distribution` metric source (WEB-OPS-19). A failure in gateway list aggregation SHALL omit only `gateway-releases`; Prometheus gateway phase counts and sandbox totals SHALL NOT block release distribution when REST aggregation succeeds.

**Presentation:**

- Widget title SHALL be localized **Gateway releases** (`app.dashboard.widget.gatewayReleases`)
- The add-widgets drawer SHALL register `gateway-releases` with the same localized title and a `CodeBranchIcon` catalog icon (matching other metric widgets that expose title only)
- `GatewayReleasesChart` SHALL render a vertical `DashboardStatPanel` list (same presentation stack as the provision-time widget), not a donut chart
- `GatewayReleasesCard` SHALL reuse the provision-time card body class for compact stat-panel spacing
- Each row SHALL show a version label and gateway count
- Rows SHALL include every version in `releaseDistribution` with count greater than zero, sorted by descending count via `sortInventoryDimensionEntries` (no top-N cap)
- Version labels SHALL be localized through `inventoryDimensionLabel` (including the `unknown` bucket for gateways without `gateway_version`)
- The stat panel SHALL expose a localized accessible name via `app.dashboard.gatewayReleases.summaryAriaLabel` (**Gateways by release**)
- The widget SHALL NOT render a center fleet total or headline number
- The widget SHALL NOT render a trend sparkline
- When `releaseDistribution` is present but every bucket count is zero, the chart area SHALL render nothing while the widget shell remains

The default position and height SHALL follow the nine-widget layout in
WEB-OPS-10. The overview SHALL present sandbox totals through Resource summary, Sandbox
status, Active sandboxes, and Attention required.

`localizeDashboardLayoutTemplate` SHALL resolve `gateway-releases#1` through `WIDGET_TITLE_MESSAGE_BY_TYPE`. Partial-failure warnings SHALL label the source through `app.dashboard.metricSource.gatewayReleaseDistribution` (**Gateway releases**).

#### Scenario: WEB-OPS-25.01 -- Release list shows all versions by count

- GIVEN `gateway-releases` has `releaseDistribution: { "v1.0.0": 4, "v1.1.0": 2, "unknown": 1 }`
- WHEN the Gateway releases widget renders
- THEN three stat-panel rows SHALL appear ordered `v1.0.0` (4), `v1.1.0` (2), then the localized unknown label (1)
- AND the widget SHALL NOT render a donut or center total

#### Scenario: WEB-OPS-25.02 -- Missing release distribution renders empty chart area

- GIVEN the `gateway-releases` metric is absent from the adapter response
- WHEN the Gateway releases widget renders
- THEN the widget body SHALL show the localized metric-unavailable empty state (WEB-OPS-08)

#### Scenario: WEB-OPS-25.03 -- Default layout includes gateway releases

- GIVEN the default layout template is active
- WHEN the dashboard grid renders on a four-column breakpoint
- THEN `gateway-status#1` SHALL occupy column 2 on the top row
- AND `gateway-releases#1` SHALL occupy column 3 on the second row
