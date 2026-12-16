# Reliability Dashboard

> **Dashboard-operator access (WEB-OPS-04, SEC-RBAC-37):** wherever this document uses `platform:admin` as the gate for a dashboard page, metric route, fleet-wide aggregate, navigation item, or badge, the gate SHALL admit a dashboard operator: a user with `dashboard:viewer` or `platform:admin` (`platform:admin` implies `dashboard:viewer`). Gateway-administration capabilities outside the dashboard keep requiring `platform:admin`.

**Status:** Active
**Version:** 0.6.0
**Created:** 2026-09-23
**Applies to:** `packages/operational-dashboard-ui`, `components/web-console` SPA and BFF
**Tracks:** [HYPERSHELL-286](https://redhat.atlassian.net/browse/HYPERSHELL-286), [HYPERSHELL-455](https://redhat.atlassian.net/browse/HYPERSHELL-455)

## Purpose

Provide a **widgetized reliability dashboard** in the HyperShell web console where administrators can assess API and control-plane reliability at a glance. This specification includes control-plane reconciliation health alongside the existing API reliability metrics.

The design reference is the `Mockups/Dashboards/Reliability dashboard` Storybook story in `specs/web-console/mockups/dashboards/reliability-dashboard.stories.tsx`, sourced from GitHub issue #808 and pull request #816 (design intent, not a contract).

The reliability dashboard lives in the same reusable package as the operational dashboard (`@openshift-online/hypershell-operational-dashboard-ui`) to share hexagonal ports, widgetized-dashboard infrastructure, localization patterns, and presentation helpers - while remaining a **separate route and layout** so reliability metrics do not clutter the operational overview.

Metric collection, PromQL, and BFF contracts are defined in `platform/api-reliability-metrics.spec.md` and `platform/control-plane-reconciliation-metrics.spec.md`. The browser SHALL obtain metrics only through same-origin BFF routes backed by Prometheus. The dashboard SHALL NOT read from or write to a database for metric collection or historical data.

Historical reconciliation data SHALL cover the rolling previous **24 hours** and SHALL use hourly samples. Prometheus metric types SHALL match the measurement: reconciliation lag SHALL use a histogram, reconciliation failures and retries SHALL use counters, and stale resource status SHALL use a gauge.

Authentication failure rate and login failure rate are out of scope for version 1.

The reliability dashboard shares the operational dashboard package, navigation,
refresh interval, widget framework, and application boundary. It keeps separate
route, metric workflow, layout template, and `localStorage` keys so reliability
customization does not affect the operational overview.

## Requirements

### Requirement: REL-DASH-01 -- Package Placement and Exports

The `@openshift-online/hypershell-operational-dashboard-ui` package SHALL host the reliability dashboard presentation layer alongside the operational dashboard.

The package SHALL export at minimum:

- `ReliabilityDashboardPage` - the full reliability dashboard page
- `createReliabilityDashboardOperations` (or an extended `createDashboardOperations` that also exposes reliability workflows) - application workflow entry for reliability metrics
- Types for reliability metrics payloads (MAY reuse `OperationalMetric` / trend shapes)
- A reliability metrics query key and the same refresh interval constant as the operational dashboard (`operationalDashboardRefreshMilliseconds`, 15 minutes)
- Reliability localization messages in the package `messages` catalog
- A `mockReliabilityDashboardMetrics` fixture for Storybook

Presentation code SHALL NOT call `fetch`, the SDK, or BFF routes directly. Reliability loading SHALL go through the host-injected application port.

#### Scenario: REL-DASH-01.01 -- Host imports the reliability page

- GIVEN the web console depends on `@openshift-online/hypershell-operational-dashboard-ui`
- WHEN the host route module renders `ReliabilityDashboardPage` inside `DashboardUiProvider`
- THEN the reliability dashboard SHALL mount without importing React Router, the SDK, or Fastify directly

---

### Requirement: REL-DASH-02 -- Hexagonal Application Boundary

The reliability dashboard SHALL follow the narrow hexagonal UI boundary defined in `standards/ui/hexagonal-architecture.spec.md`.

- The host-injected control plane SHALL expose `getReliabilityMetrics(signal)` as the driven-port method for reliability metrics.
- Presentation SHALL call that method through `useDashboardUi()` (or an equivalent reliability operations hook from the same provider).
- Workflow probes SHALL be published for reliability load with outcomes `started`, `succeeded`, `failed`, or `cancelled`, following the operational dashboard probe pattern (WEB-OPS-02).

#### Scenario: REL-DASH-02.01 -- AbortSignal propagates for reliability metrics

- GIVEN a TanStack Query request is cancelled
- WHEN `getReliabilityMetrics` is in flight
- THEN the `AbortSignal` SHALL be passed to the control-plane method
- AND a completed probe with outcome `cancelled` SHALL be published

---

### Requirement: REL-DASH-03 -- Host Composition

The web console host SHALL extend dashboard composition so `ReliabilityDashboardPage` receives a control-plane adapter that implements `getReliabilityMetrics` by calling BFF `GET /api/metrics/api-reliability`, `GET /api/metrics/control-plane-reconciliation`, and `GET /api/metrics/oidc-client-sync` (OBS-REL-03 / OBS-REL-04 and REL-DASH-12 through REL-DASH-16).

#### Scenario: REL-DASH-03.01 -- Production host uses the API adapter for reliability

- GIVEN the web console is running against the HyperShell API
- WHEN `ReliabilityDashboardPage` loads metrics
- THEN the host adapter SHALL fetch `GET /api/metrics/api-reliability` and map the response per OBS-REL-04

---

### Requirement: REL-DASH-04 -- Administrator Access Control

Access to the reliability dashboard SHALL use the **same** dashboard-admin gate as the operational dashboard (WEB-OPS-04): users with the `platform:admin` realm role (effective `platform:admin` RoleBinding, including JWT-synced `platform:admin` realm role). The legacy Keycloak realm role `hypershell-admins` SHALL NOT grant access on its own.

The SPA route module for `/dashboard/reliability` SHALL wrap `ReliabilityDashboardPage` in the shared route permission gate (WEB-AUTH-05) with the dashboard-operator access rule (WEB-OPS-04). The gate values are:

- **Area:** the Reliability dashboard.
- **Signed-out explanation:** the dashboard is available to platform administrators and dashboard viewers.
- **No-role explanation:** the user doesn't have access to the Reliability dashboard; it is available to platform administrators and dashboard viewers; ask a platform administrator for the `dashboard:viewer` role.
- **Next action:** a link to the operational dashboard (`/dashboard`).

When OIDC is enabled, the BFF SHALL enforce the same role requirement for browser navigations to `/dashboard/reliability` and for `GET /api/metrics/api-reliability`, `GET /api/metrics/control-plane-reconciliation`, and `GET /api/metrics/oidc-client-sync`. Authenticated non-admins SHALL receive HTTP `403` on these metrics routes. Unauthenticated callers SHALL receive HTTP `401` or the standard BFF re-authentication response. When OIDC is disabled (no-auth dev mode), page and metrics routes SHALL remain open, matching operational dashboard behavior.

#### Scenario: REL-DASH-04.01 -- Non-admin is turned away from /dashboard/reliability

- GIVEN OIDC is enabled and the signed-in user has only `hypershell-users`
- WHEN the user navigates to `/dashboard/reliability`
- THEN the BFF SHALL redirect away from the reliability route
- AND if the SPA route still mounts, the gate SHALL show the No role state with a link to the operational dashboard (WEB-AUTH-05)
- AND the console SHALL NOT request reliability metrics

#### Scenario: REL-DASH-04.02 -- Platform admin can open the reliability dashboard

- GIVEN OIDC is enabled and the signed-in user has `platform:admin`
- WHEN the user navigates to `/dashboard/reliability`
- THEN the BFF SHALL serve `index.html` with HTTP `200`
- AND `ReliabilityDashboardPage` SHALL render

#### Scenario: REL-DASH-04.03 -- Non-admin cannot fetch API reliability metrics

- GIVEN OIDC is enabled and the signed-in user has only `hypershell-users`
- WHEN the user sends `GET /api/metrics/api-reliability`
- THEN the BFF SHALL respond with HTTP `403`

---

### Requirement: REL-DASH-05 -- SPA and BFF Route Surfaces

The web console SPA SHALL expose the reliability dashboard at `/dashboard/reliability` via a React Router route module that renders `ReliabilityDashboardPage`.

`route-contract.json` SHALL declare a reliability dashboard path (for example `"dashboardReliability": "dashboard/reliability"`) and include `/dashboard/reliability` in `directNavigationExamples`. The BFF SHALL treat `/dashboard/reliability` as a valid application route that returns `index.html` for direct navigation and refresh.

The dashboard-dedicated host root (`/` on `dashboard.*` hosts) SHALL continue to render the **operational** dashboard (WEB-OPS-05). Reliability SHALL remain available via `/dashboard/reliability` on both console and dashboard hosts.

#### Scenario: REL-DASH-05.01 -- Direct navigation to /dashboard/reliability

- GIVEN an authenticated dashboard administrator
- WHEN the browser requests `GET /dashboard/reliability`
- THEN the BFF SHALL respond with `index.html` and HTTP `200`
- AND the SPA SHALL render `ReliabilityDashboardPage`

#### Scenario: REL-DASH-05.02 -- Dashboard host root stays operational

- GIVEN the browser hostname is `dashboard.hypershell.localhost`
- WHEN the user opens `/`
- THEN the SPA SHALL render `OperationalDashboardPage`
- AND reliability SHALL remain reachable at `/dashboard/reliability`

---

### Requirement: REL-DASH-06 -- Shared Dashboard Navigation

Every implemented dashboard page SHALL render the same shared PatternFly
**secondary horizontal navigation** and navigation chrome.

The navigation SHALL:

- Appear in the page header region beneath (or as part of) the shared dashboards chrome, consistent with PatternFly secondary horizontal navigation usage
- Expose **Overview** and **Usage** to every authenticated dashboard user
- Expose **Provisioning**, **Inventory**, **Reliability**, and **Adoption** only to users with `platform:admin`
- Apply the same shared visibility rules as the operational dashboard; destinations that require the platform-admin role SHALL be hidden from users without that role
- Mark the item matching the current route as selected
- Use distinct URLs for each item (not in-page Tabs that keep a single URL)
- Update the visible page title to reflect the selected item (for example, page title **Overview** or **Reliability**, or an equivalent localized pair under a shared dashboards heading)
- Be keyboard-accessible and expose an accessible name for the navigation region

The navigation SHALL show only destinations available to the signed-in user.
The route permission gate's states other than Allowed (WEB-AUTH-05) SHALL NOT
show the secondary navigation as an alternate entry path.

PatternFly Tabs SHALL NOT be used as the primary cross-dashboard switcher. Tabs remain appropriate inside a single page for local perspective changes; these are peer destinations with distinct routes.

#### Scenario: REL-DASH-06.01 -- Operator moves from operational to reliability

- GIVEN an authenticated dashboard administrator is on `/dashboard`
- WHEN they activate the **Reliability** secondary nav item
- THEN the SPA SHALL navigate to `/dashboard/reliability`
- AND `ReliabilityDashboardPage` SHALL render
- AND the **Reliability** nav item SHALL be selected

#### Scenario: REL-DASH-06.02 -- Operator moves from reliability to operational

- GIVEN an authenticated dashboard administrator is on `/dashboard/reliability`
- WHEN they activate the **Overview** secondary nav item
- THEN the SPA SHALL navigate to `/dashboard`
- AND `OperationalDashboardPage` SHALL render
- AND the **Overview** nav item SHALL be selected

#### Scenario: REL-DASH-06.03 -- Selected state matches the route on deep link

- GIVEN an authenticated dashboard administrator opens `/dashboard/reliability` directly
- WHEN the page renders
- THEN the **Reliability** secondary nav item SHALL be selected
- AND the **Overview** item SHALL not be selected

---

### Requirement: REL-DASH-07 -- Connected Metrics and Widgets

The dashboard SHALL connect the following metrics from the `api-reliability`, `control-plane-reconciliation`, and `oidc-client-sync` BFF sources (OBS-REL-04 / REL-DASH-12):

| Widget type                   | Metric ID                                                                                                                                                 | Presentation                                                                                                                                                                                                               |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `reliability-summary`         | Four API metrics plus reconciliation metrics, `oidc-client-sync`, and `state-accuracy` | Two-column summary card listing all eleven approved current values. When a metric's `hourlyTrend` has at least two points and `getMetricTrendChange` reports a change of at least 5%, the row SHALL show an up/down trend indicator. |
| `api-request-rate`            | `api-request-rate`                                                                                                                                        | Current rate plus 24-hour hourly usage trend graph when `hourlyTrend` has at least two points                                                                                                                              |
| `api-error-rate`              | `api-error-rate`                                                                                                                                          | Current 5xx error percent plus 24-hour hourly usage trend graph when `hourlyTrend` has at least two points                                                                                                                 |
| `api-latency`                 | `api-latency`                                                                                                                                             | Current median latency plus 24-hour hourly usage trend graph when `hourlyTrend` has at least two points                                                                                                                    |
| `api-p95-latency`             | `api-p95-latency`                                                                                                                                         | Current p95 latency in seconds, target `0.500 sec`, plus 24-hour hourly trend when available                                                                                                                               |
| `oidc-client-sync`            | `oidc-client-sync`                                                                                                                                        | Accuracy, synced/expected clients, expected clients, and Keycloak status summary                                                                                                                                           |
| `state-accuracy`              | `state-accuracy`                                                                                                                                          | Accuracy, observed-matching-desired, and stale-resource summary while preserving the raw stale widget                                                                                                                      |
| `reconciliation-failures`     | `reconciliation-failures`                                                                                                                                 | Previous 24-hour count plus 24-hour hourly trend graph                                                                                                                                                                     |
| `reconciliation-retries`      | `reconciliation-retries`                                                                                                                                  | Previous 24-hour count plus 24-hour hourly trend graph                                                                                                                                                                     |
| `reconciliation-lag`          | `reconciliation-lag`                                                                                                                                      | Current P50 lag plus 24-hour hourly trend graph                                                                                                                                                                            |
| `stale-resource-status-count` | `stale-resource-status-count`                                                                                                                             | Current stale-resource count plus 24-hour hourly trend graph                                                                                                                                                               |

The `reliability-summary` widget SHALL use two columns on sufficiently wide
layouts, with API metrics in the first column and reconciliation metrics in the
second. The columns SHALL stack when the summary becomes narrow. Reconciliation
count values SHALL display `failures`, `retries`, or `successes` as their unit
labels; lag values SHALL display `sec`; and the stale resource status value
SHALL display `count`. The summary column gap SHALL keep first-column values
visually separate from second-column labels.

Version 1 SHALL NOT provide provider, region, or time-range selectors. The
dashboard presents the BFF's current and rolling 24-hour values; any future
filtering or time-range support requires a corresponding metrics contract
change.

Widgets without a connected metric SHALL remain on the grid and render the localized metric-unavailable empty state (same pattern as OP-DASH unavailable widgets).

Trend graphs SHALL reuse the shared sparkline presentation used by the operational dashboard where practical (`TrendSparklineChart` or equivalent). Units on tooltips and summary rows SHALL use `requests/sec`, `%`, and `sec`.

#### Scenario: REL-DASH-07.01 -- Summary lists all eleven current values

- GIVEN the four API metrics, five reconciliation metrics, OIDC client sync, and state accuracy are present
- WHEN the `reliability-summary` widget renders
- THEN it SHALL show all eleven current values with their units

#### Scenario: REL-DASH-07.02 -- Summary shows trend arrows when hourly change meets threshold

- GIVEN `api-request-rate.hourlyTrend.points` has at least two entries whose first-to-last change is at least 5%
- WHEN the `reliability-summary` widget renders
- THEN the request-rate row SHALL show the localized increase or decrease trend indicator beside the current value
- AND rows whose hourly change is below 5% or that lack `hourlyTrend` SHALL omit the indicator

#### Scenario: REL-DASH-07.03 -- Request-rate widget shows hourly sparkline

- GIVEN `api-request-rate.hourlyTrend.points` has at least two entries
- WHEN the `api-request-rate` widget renders
- THEN it SHALL show the current value
- AND it SHALL show a usage trend sparkline for the 24-hour series

#### Scenario: REL-DASH-07.04 -- Missing trend omits sparkline only

- GIVEN `api-latency` has a current `value` and no `hourlyTrend`
- WHEN the `api-latency` widget renders
- THEN it SHALL show the current median latency
- AND it SHALL omit the sparkline rather than showing a synthetic flat series

---

### Requirement: REL-DASH-08 -- Default Layout and Widgetized Behavior

The reliability dashboard SHALL use PatternFly widgetized-dashboard (`GridLayout`, widget drawer, add/remove/rearrange) with a dedicated default layout template.

The default layout SHALL include:

| Widget type                   | Placement (xl default)                 |
| ----------------------------- | -------------------------------------- |
| `reliability-summary`         | Full-width or leading summary position |
| `api-request-rate`            | Trend graph tile                       |
| `api-error-rate`              | Trend graph tile                       |
| `api-latency`                 | Trend graph tile                       |
| `api-p95-latency`             | Trend graph tile                       |
| `oidc-client-sync`            | Summary-list tile                      |
| `state-accuracy`              | Summary-list tile                      |
| `reconciliation-failures`     | Trend graph tile                       |
| `reconciliation-retries`      | Trend graph tile                       |
| `reconciliation-lag`          | Trend graph tile                       |
| `stale-resource-status-count` | Trend graph tile                       |

The default SHALL place all listed metrics without requiring the widget drawer.

Users SHALL be able to add widgets from the drawer, drag to rearrange, remove widgets, and reset to the reliability default template. Layout persistence SHALL use the separate `localStorage` key `hypershell.reliability-dashboard.layout.v3` so the approved widget additions invalidate incompatible saved layouts without rewriting the operational dashboard.

The dashboard body SHALL include the shared navigation row with manual refresh
and last-refreshed status, followed by a body toolbar with reset-to-default and
add-widgets controls analogous to WEB-OPS-10. The body toolbar SHALL NOT
include provider, region, or time-range selectors in version 1.

#### Scenario: REL-DASH-08.01 -- Reset restores the reliability default layout

- GIVEN the user has rearranged reliability widgets
- WHEN they activate reset to default
- THEN the grid SHALL return to the reliability default layout template
- AND the updated layout SHALL be persisted under the reliability layout key

#### Scenario: REL-DASH-08.02 -- Operational layout is unaffected

- GIVEN the user customizes the reliability layout
- WHEN they navigate to `/dashboard`
- THEN the operational layout SHALL load from its own persistence key unchanged

---

### Requirement: REL-DASH-09 -- Metrics Refresh Policy

The reliability dashboard SHALL load metrics through TanStack Query with `reliabilityDashboardRefreshMilliseconds` equal to `operationalDashboardRefreshMilliseconds` (15 minutes).

Manual refresh SHALL re-fetch the `api-reliability` and `control-plane-reconciliation` sources immediately. Refresh-in-flight, partial-failure, and total-failure presentation SHALL follow the operational dashboard patterns (WEB-OPS-09): spinner on initial load only; warning alert with a Retry action on partial failure; danger alert with a Retry action on total initial-load failure (WEB-OPS-35); keep last successful values for failed sources on refresh when applicable. Widgets for failed sources SHALL use the reasons of WEB-OPS-08.

#### Scenario: REL-DASH-09.01 -- Manual refresh re-queries Prometheus via BFF

- GIVEN the reliability dashboard has loaded successfully
- WHEN the operator activates Refresh
- THEN the host adapter SHALL call `GET /api/metrics/api-reliability` again
- AND widgets SHALL update from the new payload when the request succeeds

---

### Requirement: REL-DASH-10 -- Localization and Accessibility

All user-visible reliability dashboard strings SHALL come from the package `react-intl` message catalog. Interactive controls and trend icons SHALL expose localized accessible names.

The secondary navigation region SHALL have an accessible name that distinguishes it from other navigation on the page.

#### Scenario: REL-DASH-10.01 -- Metric unavailable uses localized copy

- GIVEN `api-error-rate` is omitted from the metrics payload
- WHEN the `api-error-rate` widget renders
- THEN it SHALL show the localized metric-unavailable empty state

---

### Requirement: REL-DASH-11 -- Tests and Storybook

The repository SHALL include:

- Unit tests for secondary nav selection and route targets on both dashboard pages
- Unit tests for adapter mapping (covered jointly with OBS-REL-07)
- Unit or component tests for reliability summary and trend widgets (present value; sparkline when trend exists; the localized **Unknown** value in summary rows and a metric-unavailable empty state in whole widgets when metric omitted)
- Storybook stories for default, loading, partial-load-warning, and total-initial-load-error states using a mock reliability control plane

BFF and SPA access-control tests SHALL cover `/dashboard/reliability` and `GET /api/metrics/api-reliability` alongside existing operational dashboard admin tests.

#### Scenario: REL-DASH-11.01 -- Storybook shows sparklines with mock hourly trends

- GIVEN `mockReliabilityDashboardMetrics` includes `hourlyTrend` points on the reliability metrics
- WHEN the default reliability Storybook story renders
- THEN the trend widgets with at least two points SHALL show sparklines

---

### Requirement: REL-DASH-12 -- Control-Plane Reconciliation Data Flow

The control-plane reconciliation metrics SHALL flow through the following boundary:

`control-plane Prometheus metrics -> Prometheus query API -> web-console BFF -> dashboard adapter -> reliability dashboard`.

The BFF SHALL be the only browser-facing integration point for reconciliation metrics. The dashboard SHALL NOT connect directly to Prometheus, the control plane, or a database.

The BFF SHALL expose `GET /api/metrics/control-plane-reconciliation` and SHALL return current values plus independently optional 24-hour hourly trend arrays for failures, retries, successes, lag, and stale resource status count.

The BFF SHALL return HTTP `502` when a required current query fails. A failed historical query SHALL omit only that historical array while preserving successful current values and sibling historical arrays.

### Requirement: REL-DASH-13 -- 24-Hour Historical Series

The BFF SHALL query Prometheus over a rolling **24-hour** window ending at the current UTC time with a `3600s` step.

Historical arrays SHALL be ordered oldest to newest, use UTC hour labels in `YYYY-MM-DDTHH:00` format, and contain no synthetic zero values for missing or invalid samples.

The BFF SHALL derive the current failure, retry, and success counts from counter increases over the previous 24 hours, derive hourly failure, retry, and success counts from one-hour counter increases, derive reconciliation lag from the histogram, and SHALL query stale resource status count from the gauge series.

### Requirement: REL-DASH-14 -- Reconciliation Metric Presentation

The dashboard SHALL render these reconciliation metrics in the Reliability summary and dedicated widgets:

| Metric                      | Prometheus type | Current value                  | Unit    |
| --------------------------- | --------------- | ------------------------------ | ------- |
| Reconciliation failures     | Counter         | Previous 24-hour failure count | `count` |
| Reconciliation retries      | Counter         | Previous 24-hour retry count   | `count` |
| Reconciliation successes    | Counter         | Previous 24-hour success count | `count` |
| Reconciliation lag          | Histogram       | P50 lag                        | `sec`   |
| Stale resource status count | Gauge           | Current stale-resource count   | `count` |

The dashboard SHALL show reconciliation failures, retries, lag, and stale
resource status count in dedicated widgets. The dashboard SHALL show
reconciliation successes in the Reliability summary and BFF payload only;
version 1 SHALL NOT add a dedicated widget for successes.

The dashboard SHALL show a 24-hour hourly trend graph when the corresponding historical array contains at least two valid points. The dashboard SHALL omit the graph when the current value is unavailable or the historical array contains fewer than two points.

The dashboard SHALL NOT display zero as a substitute for an unavailable current value. When current reconciliation lag is unavailable, the lag metric and its trend graph SHALL be omitted while the other reconciliation metrics remain visible.

### Requirement: REL-DASH-15 -- OIDC Client Sync Accuracy

The BFF SHALL expose admin-only `GET /api/metrics/oidc-client-sync` and return independently nullable `accuracy_percent`, `synced_clients`, `expected_clients`, and `keycloak_status` (`connected`, `disconnected`, or `unknown`) fields derived from OBS-CPL-10 gauges.

Accuracy SHALL equal `100 * sum(oidc_client_synced) / sum(oidc_client_expected)` after replica deduplication. When the expected-client count is zero or unavailable, or Keycloak status cannot be determined, accuracy SHALL be unknown. The BFF and widget SHALL NOT report 100 percent from an empty denominator.

The `oidc-client-sync` widget SHALL show Accuracy, Synced clients as `x / y`, Expected clients, and Keycloak status. It SHALL use the approved admin-only reliability layout and localized labels.

#### Scenario: REL-DASH-15.01 -- Keycloak is unavailable

- GIVEN the desired client set exists and the Keycloak comparison cannot complete
- WHEN the reliability dashboard loads
- THEN Keycloak status SHALL show Disconnected or Unknown
- AND Accuracy SHALL show Unknown
- AND sibling reliability metrics SHALL remain available

### Requirement: REL-DASH-16 -- State Accuracy

The control-plane reconciliation response SHALL include independently optional `reconciliation_resources_total`, `state_accuracy_percent`, and `observed_matching_desired` fields per OBS-CRM-04. The total and stale values SHALL represent the identical population of non-deleted Gateways currently tracked by the control-plane Gateway watch. State accuracy SHALL equal `100 * (1 - stale / total)`, and observed matching desired SHALL equal `total - stale` only when `0 <= stale <= total` and `total > 0`.

The `state-accuracy` widget SHALL show Accuracy, Observed matching desired as `x / y`, and Stale resources. When the denominator is zero, unavailable, based on an incomplete seed, or inconsistent with the stale population, Accuracy and Observed matching desired SHALL show Unknown. The BFF SHALL NOT clamp an invalid value into the valid range. The existing `stale-resource-status-count` widget SHALL remain in the dashboard and continue showing the raw count.

#### Scenario: REL-DASH-16.01 -- Zero denominator preserves stale count

- GIVEN the reconciliation resource denominator is zero
- AND the stale-resource gauge is available
- WHEN the reliability dashboard renders
- THEN State accuracy SHALL show Unknown
- AND the raw Stale resource status widget SHALL remain visible

#### Scenario: REL-DASH-16.02 -- Population mismatch is unknown

- GIVEN the stale-resource count exceeds the reconciliation-resource total
- WHEN the reliability dashboard renders
- THEN State accuracy and Observed matching desired SHALL show Unknown
- AND the raw Stale resource status widget SHALL remain visible

## Non-Goals

- Authentication failure rate and login failure rate
- Embedding reliability widgets on `/dashboard`
- A separate pnpm package for reliability UI in version 1
- Changing the dashboard-host root (`/`) to the reliability page
- Per-route latency or error drill-down pages
- Using PatternFly Tabs as the cross-dashboard primary switcher
- Reading or writing metric data directly from a database
- Per-resource reconciliation drill-down or reconciliation-history export
