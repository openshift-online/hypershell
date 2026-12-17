# Adoption Dashboard

> **Dashboard-operator access (WEB-OPS-04, SEC-RBAC-37):** wherever this document uses `platform:admin` as the gate for a dashboard page, metric route, fleet-wide aggregate, navigation item, or badge, the gate SHALL admit a dashboard operator: a user with `dashboard:viewer` or `platform:admin` (`platform:admin` implies `dashboard:viewer`). Gateway-administration capabilities outside the dashboard keep requiring `platform:admin`.

**Status:** Active
**Version:** 0.3.0
**Created:** 2026-10-16
**Applies to:** `packages/operational-dashboard-ui`, `components/web-console` SPA and BFF
**Tracks:** [GitHub issue 550](https://github.com/openshift-online/hypershell/issues/550), [HYPERSHELL-283](https://redhat.atlassian.net/browse/HYPERSHELL-283), [HYPERSHELL-290](https://redhat.atlassian.net/browse/HYPERSHELL-290)

## Purpose

Provide an admin-only **Adoption dashboard** at `/dashboard/adoption` where platform administrators can assess HyperShell user adoption, activity, conversion, and retention from aggregate data. The dashboard shares the operational-dashboard architecture: browser presentation code calls an application-owned dashboard port, the host adapter calls a same-origin BFF route, and the BFF obtains aggregates server-side.

The approved visual reference is the `Mockups/Dashboards/Adoption dashboard` story in `specs/web-console/mockups/dashboards/adoption-dashboard.stories.tsx`. The page surface is `AdoptionDashboardPageSurface` in `specs/web-console/mockups/dashboards/adoption-dashboard.tsx`.

## Requirements

### Requirement: ADO-DASH-01 -- Route and Access Control

The web console SPA SHALL expose the Adoption dashboard at `/dashboard/adoption` only to users with `platform:admin`. Non-administrators SHALL NOT see the Adoption destination in dashboard navigation and SHALL NOT be able to render its page content.

The SPA route module SHALL wrap the Adoption dashboard page in the shared route permission gate (WEB-AUTH-05) with the dashboard-operator access rule (WEB-OPS-04). The gate values are:

- **Area:** the Adoption dashboard.
- **Signed-out explanation:** the dashboard is available to platform administrators and dashboard viewers.
- **No-role explanation:** the user doesn't have access to the Adoption dashboard; it is available to platform administrators and dashboard viewers; ask a platform administrator for the `dashboard:viewer` role.
- **Next action:** a link to the operational dashboard (`/dashboard`).

When OIDC is enabled, the BFF SHALL enforce the same role requirement for browser navigations to `/dashboard/adoption` and for `GET /api/metrics/adoption`. Authenticated non-administrators SHALL receive HTTP `403` on the metrics route. Unauthenticated callers SHALL receive HTTP `401` or the standard BFF re-authentication response. When OIDC is disabled in no-auth development mode, both routes SHALL remain open.

#### Scenario: ADO-DASH-01.01 -- Non-admin is turned away from the metrics route

- GIVEN OIDC is enabled
- AND an authenticated user does not have `platform:admin`
- WHEN the browser calls `GET /api/metrics/adoption`
- THEN the BFF SHALL return HTTP `403`
- AND the response SHALL NOT contain adoption metrics

#### Scenario: ADO-DASH-01.02 -- Direct navigation to the adoption dashboard

- GIVEN an authenticated platform administrator
- WHEN the browser requests `GET /dashboard/adoption`
- THEN the BFF SHALL return the SPA shell
- AND the SPA SHALL render the Adoption dashboard

#### Scenario: ADO-DASH-01.03 -- SPA gate without the dashboard-operator role

- GIVEN OIDC is enabled and the signed-in user has neither `dashboard:viewer` nor `platform:admin`
- WHEN the SPA route for `/dashboard/adoption` mounts
- THEN the gate SHALL show the No role state with a link to the operational dashboard
- AND the console SHALL NOT request `GET /api/metrics/adoption`

---

### Requirement: ADO-DASH-02 -- Time Ranges

The dashboard SHALL support 7-day and 30-day ranges. The selected range SHALL update registration and activity metrics and the displayed trend windows without a full page reload. The browser SHALL NOT add a dashboard-specific 90-day option or workaround.

The trend response SHALL retain one point per UTC calendar day for the trailing 30 days. The Adoption trends widget SHALL display only the trailing points for the selected range: 7 points for 7-day selection and 30 points for 30-day selection. Seven-day range selection SHALL also select the corresponding current-period summary values without truncating the 30-point response contract.

#### Scenario: ADO-DASH-02.01 -- Changing the selected range

- GIVEN the Adoption dashboard is loaded with a 7-day range
- WHEN the user selects 30 days
- THEN the SPA SHALL request adoption metrics for the 30-day range through its application port
- AND new registrations and activity values SHALL update without a full page reload
- AND the trend response SHALL continue to contain 30 daily points

---

### Requirement: ADO-DASH-03 -- Presentation and Application Boundary

The `@openshift-online/hypershell-operational-dashboard-ui` package SHALL host `AdoptionDashboardPage` and export it for the web console host. The page SHALL render these three widget areas:

1. Adoption summary
2. Registration to first resource
3. Adoption trends

The Adoption summary widget SHALL include the point-in-time registration, activity, inactive-user, and retention values. The Adoption trends widget SHALL render only two vertically stacked sparklines with visible localized titles for **New registrations** and **Active users**.

Presentation code SHALL NOT call `fetch`, the SDK, or a BFF route directly. The host SHALL inject an adoption metrics workflow through the existing dashboard provider boundary. The dashboard secondary navigation SHALL include Adoption for administrators and hide it for non-administrators.

#### Scenario: ADO-DASH-03.01 -- Host imports the adoption page

- GIVEN the web console route module renders `AdoptionDashboardPage`
- WHEN the page mounts inside `DashboardUiProvider`
- THEN the page SHALL load metrics only through the host-injected dashboard workflow

---

### Requirement: ADO-DASH-04 -- BFF Response Contract

The BFF SHALL expose an admin-only, same-origin `GET /api/metrics/adoption` route that returns snake_case JSON and supports the `range` query parameter with values `7` and `30`. The route SHALL accept only aggregate data sources and SHALL NOT return user-level records, usernames, identifiers, or personally identifiable information.

`registered_users` SHALL be required. Every other field SHALL be optional. An omitted optional field SHALL mean that the metric is unavailable. The route SHALL preserve successfully computed fields if another aggregate subquery fails, so the page can render the localized **Unknown** value in each affected summary row or a localized unavailable state in each affected whole widget without blanking the rest of the page.

The response SHALL use this contract:

```json
{
  "registered_users": 450,
  "created_last_7_days": 48,
  "created_last_30_days": 123,
  "unique_logins_last_7_days": 312,
  "unique_logins_last_30_days": 398,
  "inactive_users_last_30_days": 52,
  "users_with_gateway": 306,
  "gateway_conversion_percent": 68.0,
  "daily_created_users": [{ "date": "2026-10-01", "count": 18 }],
  "daily_unique_logins": [{ "date": "2026-10-01", "count": 42 }],
  "retention_7_days_percent": 78.0
}
```

#### Scenario: ADO-DASH-04.01 -- Partial metric-source failure

- GIVEN the registered-users aggregate succeeds
- AND the retention aggregate fails
- WHEN the browser calls `GET /api/metrics/adoption`
- THEN the BFF SHALL return `registered_users` and every other successfully computed field
- AND the response SHALL omit `retention_7_days_percent`
- AND the dashboard SHALL render dashes in affected summary rows and localized unavailable states in affected whole widgets

#### Scenario: ADO-DASH-04.02 -- Aggregate-only response shape

- GIVEN any successful adoption metrics response
- WHEN the BFF serializes the response
- THEN the response SHALL contain only the documented aggregate fields and nested daily points
- AND the response SHALL NOT contain user identifiers or user-level rows

---

### Requirement: ADO-DASH-05 -- Registration and Activity Definitions

All windows SHALL use UTC calendar days. Today means the current UTC calendar day and may be partial.

Qualifying activity SHALL be one or more authenticated HyperShell API requests by a non-deleted registered user on a UTC calendar day, as recorded in `user_daily_activities`.

The API server metrics collectors SHALL compute the source aggregates below from
the users, role bindings, and daily activity tables. The BFF SHALL query the
corresponding Prometheus gauges and map them into the adoption response:

- **Registered users:** count of non-deleted rows in `users`.
- **New registrations, 7 days:** count of non-deleted users whose `users.created_at` is within the rolling 7 by 24-hour UTC window.
- **New registrations, 30 days:** count of non-deleted users whose `users.created_at` is within the rolling 30 by 24-hour UTC window.
- **Daily active users:** distinct users with qualifying activity on the current UTC day-to-date.
- **Weekly active users:** distinct users with qualifying activity in the rolling 7 UTC calendar days inclusive of today.
- **Monthly active users:** distinct users with qualifying activity in the rolling 30 UTC calendar days inclusive of today.
- **Inactive users, 30+ days:** non-deleted users whose `created_at` is older than 30 UTC days and who have no `user_daily_activities` row in the trailing 30 UTC calendar days inclusive of today.
- **Daily registration trend:** one point per UTC calendar day for the trailing 30 days, where each point is the count of non-deleted users created on that day.

The response field `unique_logins_last_7_days` SHALL represent weekly active users. The response field `unique_logins_last_30_days` SHALL represent monthly active users. The response field `daily_unique_logins` SHALL represent daily active users by UTC day. These names remain in the BFF contract for compatibility with the existing operational metric model.

#### Scenario: ADO-DASH-05.01 -- Weekly active users

- GIVEN users performed qualifying activity on the current UTC day and each of the previous six UTC days
- WHEN the API server metrics collector computes weekly active users
- THEN it SHALL count each distinct non-deleted user once across all seven UTC calendar days

---

### Requirement: ADO-DASH-06 -- Conversion Definitions

The API server metrics collector SHALL compute **first-gateway conversion** as the count of distinct non-deleted users who have ever held a `gateway-owner` role binding. The calculation SHALL count all `role_bindings` rows whose role is `gateway-owner`, regardless of whether the binding or gateway has since been deleted, join those rows to non-deleted users, and count each user once.

The BFF SHALL compute first-gateway conversion percentage from the Prometheus values as `users_with_gateway / registered_users * 100`, rounded to one decimal place. If `registered_users` is zero, the route SHALL omit `gateway_conversion_percent` and the dashboard SHALL render the localized unavailable state.

First-sandbox conversion and median time to first resource are unavailable. The route SHALL omit their response fields and the page SHALL render the localized **Unknown** value for each summary-row value.

#### Scenario: ADO-DASH-06.01 -- Gateway-owner role was later removed

- GIVEN a non-deleted user held a deleted `gateway-owner` role binding
- WHEN the API server metrics collector computes first-gateway conversion
- THEN it SHALL count that user once

---

### Requirement: ADO-DASH-07 -- Retention Definitions

The API server metrics collector SHALL compute 7-day retention as `|A intersection B| / |B| * 100`, where `A` is the distinct users with qualifying activity in the current 7 UTC calendar days inclusive of today and `B` is the distinct users with qualifying activity in the immediately preceding 7 UTC calendar days. The BFF SHALL return the Prometheus gauge value.

If `B` is empty, the route SHALL omit `retention_7_days_percent` and the dashboard SHALL render the localized **Unknown** value in the 7-day-retention summary row. The route SHALL NOT substitute zero.

Thirty-day retention is unavailable because a true previous-30-day comparison requires 60 days of activity history while the current activity store retains only 30 days. The route SHALL omit that field and the page SHALL render the localized **Unknown** value in the 30-day-retention summary row with the data limitation documented in `DATA_SOURCES.md`.

#### Scenario: ADO-DASH-07.01 -- Previous active set is empty

- GIVEN no users had qualifying activity in the preceding 7 UTC calendar days
- WHEN the BFF builds the adoption response
- THEN the response SHALL omit `retention_7_days_percent`
- AND the UI SHALL render the localized **Unknown** value in the corresponding summary row

---

### Requirement: ADO-DASH-08 -- Adapter and Unavailable-State Behavior

The web console adapter SHALL map the adoption response into the existing `OperationalMetric` model and SHALL expose a distinct adoption metric source identifier for partial-failure reporting. The adapter SHALL propagate the selected 7-day or 30-day range.

When an optional response field is missing, its summary-row value SHALL render the localized **Unknown** value, never a bare hyphen (`patterns/foundations/content-and-data.md`). A missing whole-widget metric or chart SHALL render the shared `DashboardMetricUnavailable` state with the reason that `operational-dashboard.spec.md` WEB-OPS-08 assigns: `load-failed` when the adoption source is reported as failed, and `no-data` when the response succeeded without the field. The UI SHALL NOT substitute zero, invent data, or silently hide a metric.

The total initial-load error SHALL offer a Retry action, and the partial-load warning SHALL keep its existing Retry action, as WEB-OPS-35 defines.

#### Scenario: ADO-DASH-08.01 -- Optional field is omitted

- GIVEN the adoption response omits `users_with_gateway`
- WHEN the dashboard renders the conversion widget
- THEN the corresponding summary-row value SHALL show the localized **Unknown** value
- AND all unaffected metrics SHALL continue to render

---

### Requirement: ADO-DASH-09 -- Documentation and Fixtures

The repository SHALL document adoption metric sources, UTC windows, availability limitations, and response-field semantics in `packages/operational-dashboard-ui/DATA_SOURCES.md`. The operational dashboard package SHALL provide deterministic adoption fixtures and Storybook production coverage for the page's states: available data, the initial loading state, metrics unavailable, and the total initial-load failure with Retry (`patterns/foundations/state-coverage.md`).

#### Scenario: ADO-DASH-09.01 -- Storybook renders deterministic adoption data

- GIVEN the web console Storybook adoption story uses the deterministic dashboard control-plane adapter
- WHEN the story renders
- THEN it SHALL show aggregate fixture values without live network dependencies

#### Scenario: ADO-DASH-09.02 -- Storybook covers loading and load failure

- GIVEN the production adoption dashboard Storybook stories
- WHEN a reviewer opens them
- THEN a Loading story SHALL show the initial loading state
- AND a Load error story SHALL show the total initial-load failure alert with Retry

---

### Requirement: ADO-DASH-10 -- Tests

Tests SHALL cover:

- Admin-only page access
- BFF access control
- Aggregate metric query mapping
- Adapter response mapping
- Partial metric-source failures
- 7-day and 30-day range propagation
- Unavailable-state handling for omitted fields
- Aggregate-only response shape with no user identifiers

#### Scenario: ADO-DASH-10.01 -- Range propagates to the BFF

- GIVEN the Adoption dashboard is set to 30 days
- WHEN the host adapter loads metrics
- THEN it SHALL request `/api/metrics/adoption?range=30`
