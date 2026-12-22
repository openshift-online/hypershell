# Gateway List and Detail UI Redesign

**Date:** 2026-11-04
**Status:** Draft
**Applies to:** `packages/gateway-management-ui` (gateway list, detail pages, connection guidance, application shell), `components/web-console` (host routes, BFF, composition root)
**Parent:** `web-console/architecture.spec.md` -- console stack and trust boundaries
**Related:** [Issue #976](https://github.com/openshift-online/hypershell/issues/976) - default-workspace UI feedback and opt-out; [Issue #1517](https://github.com/openshift-online/hypershell/issues/1517) - the inline spinner and outcome toasts for default-workspace membership (WEB-GLIS-18); `web-console/gateway-access-management.spec.md` -- user access tab; `web-console/gateway-ci-trusts.spec.md` (WEB-CIT) -- CI trusts tab; `web-console/homepage.spec.md` -- attention continuity from homepage; `platform/openshell-gateway.spec.md` -- gateway provisioning states; `platform/openshell-gateway-service-accounts.spec.md` -- gateway service account lifecycle; `platform/platform-service-accounts.spec.md` (PLAT-PSA) and `web-console/platform-service-accounts.spec.md` (WEB-PSA) -- platform service accounts, the automation identities that span gateways; `platform/data-model.spec.md` (PLAT-DATA-36) -- gateway creator fields; `platform/default-workspace-membership-bootstrap.spec.md` -- default-workspace membership and visibility; `platform/sandbox-service-exposure.spec.md` (OSG-SVCX) and `web-console/user-documentation.spec.md` (WEB-UDOC-14) -- sandbox service authentication modes and their help article; `standards/ui/hexagonal-architecture.spec.md`, `standards/ui/patternfly.spec.md`, `standards/ui/domain-observability.spec.md`, `standards/ui/interaction.spec.md`, `standards/ui/content-localization.spec.md`, `standards/ui/accessibility.spec.md`
**Design reference:** `specs/web-console/mockups/gateways/gateway-list.stories.tsx`, `specs/web-console/mockups/gateways/gateway-detail.stories.tsx` (design intent, not a contract)

The platform service account changes (WEB-GLIS-02, WEB-GLIS-09, WEB-GLIS-12, WEB-GLIS-16, WEB-GLIS-28) are shown in this interactive mockup (design intent, not a contract). It shows whole pages; only the regions those requirements describe are part of this specification:

```markdown
Mockup: specs/web-console/mockups/gateways/gateway-detail.stories.tsx
Mockup: specs/web-console/mockups/gateways/gateway-list.stories.tsx
Mockup source: kdoberst/hypershell branch mockups/platform-service-accounts
```

State vocabulary: Gateway detail -- Details created by service account, Service accounts, Create service account; Gateway list -- Platform admin (`research-gateway` created by `fleet-bot`).
**Source design:** `specs/web-console/gateway-list-detail-visual-changes.md`, `specs/web-console/gateway-list-detail-behavior-data-changes.md`

---

## Purpose

Define the gateway list and detail page redesign: an improved application shell with persistent navigation, a rebalanced gateway list table with cluster type and state persistence, and a gateway detail experience with an overview card, guided connection setup, and clearer provisioning-state handling for user access and service accounts.

This redesign makes the gateway list easier to scan by rebalancing columns and preserving table state in the URL. It gives the detail page a real overview surface, moves connection guidance to a sequential task-oriented workflow, and makes attention states and provisioning availability clearer. The changes keep PatternFly components and patterns, reduce duplicate or low-value text, and make destructive actions visually distinct from reversible ones.

## Requirements

### Requirement: WEB-GLIS-01 -- Application Shell Navigation

The web console SHALL add persistent primary navigation to the application shell using PatternFly `PageSidebar`, `PageSidebarBody`, and `Nav`. The hamburger `PageToggleButton` SHALL use PatternFly's managed sidebar behavior for narrow viewports. The masthead SHALL remain global and unchanged; page-level actions SHALL NOT move into the sidebar.

The navigation SHALL always show these four primary destinations, in this order:

1. **Overview**: `/` (homepage)
2. **Gateways**: `/gateways` (gateway list)
3. **Dashboard**: `/dashboard` (operational dashboard)
4. **Documentation**: `/docs` (`user-documentation.spec.md`)

Role-gated entries that other specifications define appear between Gateways and
Dashboard, in this order: Platform service accounts (`platform-service-accounts.spec.md`,
WEB-PSA-01), then Repositories (`repository-registrations.spec.md`, WEB-REPO-01).
After the primary list, an **Administration** navigation group with the **Platform
policies** entry appears only for a user who may administer platform policies
(`platform-policy-admin.spec.md`, WEB-PADM-01). The navigation SHALL NOT show an entry
for a destination that the console does not have. The pattern
`patterns/application-shell.md` describes the whole shell.

The active destination SHALL be marked with PatternFly's current navigation-item state. The active item SHALL be derived from the current route: gateway list, create, and detail routes SHALL be treated as the **Gateways** section; all dashboard routes SHALL be treated as the **Dashboard** section; all docs routes SHALL be treated as the **Documentation** section.

On narrow viewports, the console SHALL use PatternFly's managed sidebar toggle rather than removing navigation.

#### Scenario: WEB-GLIS-01.01 -- Navigation shows the primary destinations

- GIVEN an authenticated user without a role-gated navigation entry opens the web console
- WHEN the page renders
- THEN the sidebar SHALL show Overview, Gateways, Dashboard, and Documentation, in this order
- AND it SHALL show no Platform service accounts entry, no Repositories entry, and no Administration group
- AND the active route SHALL mark the corresponding navigation item as current

#### Scenario: WEB-GLIS-01.02 -- Gateway routes mark Gateways as active

- GIVEN a user navigates to `/gateways`, `/gateways/new`, or `/gateways/:gatewayId`
- WHEN the navigation renders
- THEN the **Gateways** item SHALL be marked as current

#### Scenario: WEB-GLIS-01.03 -- Dashboard routes mark Dashboard as active

- GIVEN a user navigates to `/dashboard` or any dashboard subroute
- WHEN the navigation renders
- THEN the **Dashboard** item SHALL be marked as current

#### Scenario: WEB-GLIS-01.04 -- Narrow viewports use managed sidebar toggle

- GIVEN a user opens the console on a narrow viewport
- WHEN the page renders
- THEN the hamburger toggle SHALL be visible
- AND activating it SHALL show/hide the sidebar using PatternFly's managed behavior

---

### Requirement: WEB-GLIS-02 -- Gateway List Table Layout

The gateway list table SHALL use this column order:

1. **Gateway name**
2. **Sandboxes** (active sandbox count)
3. **Services** (exposed service count, WEB-GLIS-02.07)
4. **Status**
5. **Version**
6. **Connect** (CLI connection command copy action)
7. **Created** (creation date and time from `created_at`)
8. **Created by** (creator name from `created_by`)
9. **Cluster type** (derived placement category)
10. **Gateway endpoint** (copy action)
11. **Actions** (row action menu)

The console SHALL remove the raw cluster name column. It SHALL keep the **Version** column because it is operationally important and not redundant with other columns.

The **Sandboxes** column SHALL use each Gateway's `active_sandbox_count`. The definition SHALL be an active agent-sandbox pod in a Running or Pending phase. Terminated pods SHALL NOT count. Orphaned sandboxes (active sandbox resources in namespaces with no live Gateway) SHALL NOT be included in the count.

The **Created by** column SHALL be visible only to authenticated users with the `platform:admin` role. It SHALL display the API `created_by` value and use the localized **Unknown** value when `created_by` is absent. The value is a username for a human creator and the current PlatformServiceAccount name for a gateway that a PlatformServiceAccount created (`platform/data-model.spec.md`, PLAT-DATA-36). When the gateway carries `created_by_service_account_id`, the cell SHALL show the `created_by` name followed by the compact "Service account" marker of the access table (`web-console/gateway-access-management.spec.md`, WEB-ACC-02), as plain text. The marker SHALL be text that screen readers announce with the name. The console SHALL decide the marker only from `created_by_service_account_id`, never from the shape of the name. The gateway details page SHALL continue to show **Created by** to all users who can access that gateway (WEB-GLIS-09). Generic gateway-list search SHALL match the `created_by` value for platform admins.

The **Created** column SHALL show the gateway's creation date and time from the API `created_at` value, in the user's locale and the browser's local time zone. The console SHALL format the value with the shared date-and-time formatter with seconds (WEB-I18N-01): the localized medium date, the localized time to the second, and the time zone. In the `en-US` locale in the `America/New_York` time zone the value reads, for example, `Dec 16, 2026, 11:35:25 PM EST`. The locale, not a hard-coded pattern string, SHALL decide the order of the parts, the separators, the 12-hour or 24-hour clock, and the time-zone name. The value includes seconds because teams create several gateways on the same day, often within the same minute, and the user must be able to tell which gateway is newest (`patterns/foundations/content-and-data.md`, keep precision appropriate to the user decision). The value SHALL be in a `<time>` element whose `dateTime` attribute holds the API `created_at` value unchanged, so the full timestamp stays machine-readable. When `created_at` is absent or does not parse as a date, the cell SHALL show the localized **Unknown** value with no `<time>` element (WEB-I18N-01). The gateway list and the gateway details page (WEB-GLIS-09) SHALL use one shared presentation for this value, so both pages show the same text for the same gateway. The value SHALL NOT be truncated or clipped. When the column is narrow, the value MAY wrap between the date and the time.

Sorting by **Created** SHALL order the gateways on the server by the full `created_at` timestamp, through the list `orderBy` values `created_at asc` and `created_at desc`. Gateways with equal `created_at` values SHALL keep the stable secondary order by gateway identifier that the newest-first default uses, applied before pagination, in both directions (WEB-ARCH-02, WEB-API-01). The console SHALL NOT sort the rows by the displayed text. Gateways created on the same day therefore appear in the order of their creation times.

Column widths SHALL be rebalanced so long values do not crowd out short values. The console SHALL keep pagination at the top and add a bottom pagination control for long lists.

#### Scenario: WEB-GLIS-02.01 -- Table uses the approved column order

- GIVEN a platform admin opens the gateway list with several gateways
- WHEN the table is inspected
- THEN columns SHALL appear in the order: Gateway name, Sandboxes, Services, Status, Version, Connect, Created, Created by, Cluster type, Gateway endpoint, Actions
- AND the raw cluster name column SHALL NOT be present

#### Scenario: WEB-GLIS-02.02 -- Active sandboxes exclude orphaned pods

- GIVEN a gateway has 3 running agent-sandbox pods and 1 orphaned pod in a deleted gateway namespace
- WHEN the table renders
- THEN the **Sandboxes** column SHALL show 3

#### Scenario: WEB-GLIS-02.03 -- Bottom pagination is available

- GIVEN the gateway list spans multiple pages
- WHEN the table renders
- THEN pagination controls SHALL appear at both the top and bottom

#### Scenario: WEB-GLIS-02.04 -- Created by visibility follows the platform admin role

- GIVEN a user with the `platform:admin` role opens the gateway list
- WHEN the table renders
- THEN the **Created by** column SHALL appear and display each gateway's `created_by` value
- AND a gateway without `created_by` SHALL display the localized **Unknown** value

- GIVEN a user without the `platform:admin` role opens the gateway list
- WHEN the table renders
- THEN the **Created by** column SHALL NOT appear

#### Scenario: WEB-GLIS-02.05 -- Generic search matches gateway creators for admins

- GIVEN a platform admin is viewing the gateway list
- WHEN the admin enters a creator name in the generic gateway search
- THEN the list SHALL include gateways whose `created_by` value matches that search

#### Scenario: WEB-GLIS-02.06 -- Created by marks a platform service account creator

- GIVEN a `platform:admin` user views the gateway list
- AND `research-gateway` has `created_by` `fleet-bot` and a `created_by_service_account_id`
- AND `gw-a` has `created_by` `alice` and no `created_by_service_account_id`
- WHEN the table renders
- THEN the **Created by** cell of `research-gateway` SHALL show `fleet-bot` followed by a compact "Service account" label
- AND the **Created by** cell of `gw-a` SHALL show `alice` with no label

When no row on the current page grants service management or reports a
service count, omit the Services column. This includes older API versions
and deployments where no cluster has opted in. Keep the existing table
order and accessible column headers. The Services tab requires the server
capability even for a gateway owner. While the list is sorted by **Services**,
the console SHALL show the Services column on every page, even a page where
no row grants service management or reports a count; each such row then shows
**Not available**. The active sort column and its direction therefore stay
visible and operable on every page of the sorted result
(`patterns/patterns/collection-table.md`, keep sort state perceivable).

When the API omits a gateway's `exposed_service_count`, the **Services** cell
SHALL show the localized **Not available** value. This is a named value with a
recorded meaning under WEB-I18N-01 (`architecture.spec.md`): the API omits the
count both when the inventory is unknown and when the caller cannot manage the
gateway's services, so the console cannot tell missing data from a count
hidden by authorization. It SHALL NOT show **Unknown**, which would claim the
count is only missing. The **Sandboxes** cell keeps the **Unknown** value of
OSG-SBX-05, because that count is never hidden by authorization. (Source:
issue #1435, "What the user should be able to do", item 8, reconciled with the
missing-value table in `patterns/foundations/content-and-data.md`.)

The **Services** column SHALL be sortable, so a user can find the gateways with
the most exposed services or the gateways with none. Sorting by **Services**
SHALL order the gateways on the server by the same `exposed_service_count` that
the list response carries for the caller, through the list `orderBy` values
`exposed_service_count asc` and `exposed_service_count desc`
(`platform/sandbox-service-exposure.spec.md`, OSG-SVCX-16). The API SHALL order
the complete searched and filtered collection numerically before pagination,
so each page is part of one ordered result. Gateways whose count the API omits
for the caller, shown as **Not available**, SHALL come after every gateway with
a count, in both directions. Gateways with equal counts, and the gateways
without a count, SHALL be ordered by gateway identifier ascending, in both
directions. For example, gateways with the counts 10, 0, 2 and no count sort
ascending as 0, 2, 10, **Not available**, and descending as 10, 2, 0,
**Not available**. The console SHALL NOT sort the rows of a page itself or
sort by the displayed text. The column stays read-only: sorting changes only
the order of the rows.

The **Services** header SHALL use the same sortable column header as the other
sortable gateway list columns (`patterns/patterns/collection-table.md`): a
user can operate it with the keyboard, it shows the sort direction only while
it is the active sort, and it exposes the active sort state and direction to
assistive technology. Sorting by **Services** SHALL follow the existing list
behavior for search, the ownership filter, pagination and URL state
(WEB-GLIS-06). It SHALL add no request beyond the gateway list request for the
page: no service collection request per row and no polling. The default sort
stays **Created** descending.

When the gateway list request for a **Services** sort fails because the API
does not accept the `exposed_service_count` order, for example an older API
that returns `400`, the console SHALL show the existing recoverable error state
of the gateway list (WEB-GLIS-30, `patterns/error-recovery.md`). It SHALL keep
the `sort=exposedServices` URL state, SHALL NOT fall back to another sort or
sort the rows itself, and SHALL add no special fallback for this case.
(Source: spec review of issue #1530, Resolved gaps, from WEB-GLIS-30 and
`patterns/error-recovery.md`, which the gateway list already uses for a failed
list request.)

#### Scenario: WEB-GLIS-02.07 -- Count services on each gateway

- GIVEN a gateway list page with a service-management capability or a reported service count
- WHEN a user loads or refreshes the page
- THEN the **Services** cell SHALL show the server-computed `exposed_service_count` of each gateway (`platform/sandbox-service-exposure.spec.md`, OSG-SVCX-16): the unexpired services in either authentication mode from a fresh inventory, counting each service on a sandbox that has several
- AND a gateway whose fresh inventory is empty, or whose exposure is disabled, SHALL show `0`
- AND a gateway for which the API omits the count (unknown, stale, disconnected while enabled, unsupported, ineligible, or the caller cannot manage its services, including a platform administrator without a gateway role) SHALL show the localized **Not available** value, not `0`, **Unknown** or a bare hyphen
- AND the console SHALL take every count from the gateway list response for that page and SHALL NOT request a service collection per row
- AND the column SHALL be read-only, sortable (WEB-GLIS-02.12), placed immediately after **Sandboxes**, and kept in the same position in stacked rows on narrow screens
- AND the count SHALL agree with the gateway's Services tab (WEB-GLIS-33) for the same inventory

#### Scenario: WEB-GLIS-02.08 -- Created shows the local date and time to the second with the time zone

- GIVEN the browser locale is `en-US` and the browser time zone is `America/New_York`
- AND gateway `gw-a` has `created_at` `2026-12-17T04:35:25Z`
- WHEN the gateway list renders
- THEN the **Created** cell of `gw-a` SHALL show `Dec 16, 2026, 11:35:25 PM EST`
- AND the cell SHALL contain a `<time>` element whose `dateTime` attribute is `2026-12-17T04:35:25Z`
- AND the value SHALL be shown in full, not truncated

#### Scenario: WEB-GLIS-02.09 -- Created follows the user's locale

- GIVEN the browser locale is `de-DE` and the browser time zone is `Europe/Berlin`
- AND gateway `gw-a` has `created_at` `2026-12-17T04:35:25Z`
- WHEN the gateway list renders
- THEN the **Created** cell of `gw-a` SHALL show `17. Dez. 2026, 5:35:25 MEZ`: the German medium date, the time on a 24-hour clock, and the German short name of the time zone, as the shared date-and-time formatter with seconds gives them for `de-DE`

#### Scenario: WEB-GLIS-02.10 -- Missing or invalid creation time

- GIVEN gateway `gw-a` has no `created_at` value and gateway `gw-b` has the `created_at` value `not-a-date`
- WHEN the gateway list renders
- THEN the **Created** cells of `gw-a` and `gw-b` SHALL show the localized **Unknown** value
- AND neither cell SHALL contain a `<time>` element or the text `not-a-date`

#### Scenario: WEB-GLIS-02.11 -- Created sort orders same-day gateways by time

- GIVEN gateways `gw-early` with `created_at` `2026-12-16T09:00:00Z`, `gw-next` with `created_at` `2026-12-16T09:00:05Z`, and `gw-late` with `created_at` `2026-12-16T15:30:00Z`
- WHEN the user sorts the **Created** column ascending
- THEN the gateway list request SHALL send `orderBy` `created_at asc`
- AND the rows SHALL appear in the order `gw-early`, `gw-next`, `gw-late`
- WHEN the user sorts the **Created** column descending
- THEN the gateway list request SHALL send `orderBy` `created_at desc`
- AND the rows SHALL appear in the order `gw-late`, `gw-next`, `gw-early`

#### Scenario: WEB-GLIS-02.12 -- Services sort orders counts numerically with Not available last

- GIVEN a user who manages gateways `gw-ten`, `gw-zero` and `gw-two`, whose `exposed_service_count` values are 10, 0 and 2
- AND the API omits the count of gateway `gw-none`
- WHEN the user sorts the **Services** column ascending
- THEN the gateway list request SHALL send `orderBy` `exposed_service_count asc`
- AND the rows SHALL appear in the order `gw-zero`, `gw-two`, `gw-ten`, `gw-none`
- AND the **Services** cells SHALL show `0`, `2`, `10` and **Not available**
- WHEN the user sorts the **Services** column descending
- THEN the gateway list request SHALL send `orderBy` `exposed_service_count desc`
- AND the rows SHALL appear in the order `gw-ten`, `gw-two`, `gw-zero`, `gw-none`
- AND the console SHALL NOT request a service collection for any row

#### Scenario: WEB-GLIS-02.13 -- Equal counts keep one order across pages

- GIVEN 25 gateways that all have an `exposed_service_count` of 3 and a page size of 20
- WHEN the user sorts the **Services** column ascending and opens page 1 and then page 2
- THEN page 1 SHALL show the first 20 gateways by gateway identifier ascending
- AND page 2 SHALL show the remaining 5 gateways by gateway identifier ascending
- AND no gateway SHALL appear on both pages or on neither page
- AND sorting descending SHALL keep the same gateway identifier order among the equal counts

#### Scenario: WEB-GLIS-02.14 -- Hidden counts sort as Not available

- GIVEN a platform administrator who owns gateway `gw-own` with an `exposed_service_count` of 4
- AND the administrator has no gateway role on gateways `gw-a` and `gw-b`, which have 9 and 0 exposed services
- WHEN the administrator sorts the **Services** column descending
- THEN the rows SHALL appear in the order `gw-own`, `gw-a`, `gw-b`
- AND `gw-a` and `gw-b` SHALL show **Not available** and SHALL be ordered by gateway identifier, not by their hidden counts

#### Scenario: WEB-GLIS-02.15 -- The Services header is an accessible sort control

- GIVEN the gateway list shows the **Services** column
- WHEN a keyboard user moves focus to the **Services** header and activates it
- THEN the list SHALL sort by **Services**
- AND the header SHALL show the sort direction and expose the active sort state and direction to assistive technology
- AND activating the header again SHALL reverse the direction
- AND the previously sorted column SHALL no longer show a sort direction

#### Scenario: WEB-GLIS-02.16 -- The Services column stays while it is the sort

- GIVEN the gateway list is sorted by **Services** descending
- AND the last page contains only gateways for which the caller has no service-management capability and the API omits the count
- WHEN the user opens the last page
- THEN the page SHALL still show the **Services** column as the active sort column
- AND each row SHALL show **Not available** in the **Services** cell

#### Scenario: WEB-GLIS-02.17 -- An API that rejects the Services sort shows the recoverable error

- GIVEN the gateway list URL holds `sort=exposedServices`
- AND the API rejects the gateway list request with `orderBy` `exposed_service_count desc` with `400`
- WHEN the gateway list page renders
- THEN the page heading and the **Provision gateway** action SHALL be visible
- AND an inline danger alert titled "Couldn't load gateways" SHALL take the place of the table, with an enabled **Retry** action (WEB-GLIS-30)
- AND the console SHALL NOT request the gateway list with another sort

---

### Requirement: WEB-GLIS-03 -- Gateway List Status Display

The **Status** column SHALL use a warning icon with **Attention required** text for unhealthy states so the unhealthy state is not conveyed by text alone. The status SHALL meet WCAG 2.1 Level AA accessibility requirements and SHALL NOT rely solely on color to convey meaning.

#### Scenario: WEB-GLIS-03.01 -- Unhealthy status uses warning icon

- GIVEN a gateway has a degraded health status
- WHEN the table renders
- THEN the **Status** column SHALL show a warning icon beside **Attention required**
- AND the status SHALL be accessible without relying on color alone

---

### Requirement: WEB-GLIS-04 -- Cluster Type Display

The **Cluster type** column SHALL show a derived placement category, not the raw cluster name. The console SHALL support only these display values:

- `IBM Public`
- `AWS VPN`
- `IBM Public Kata`

These values reflect the current cluster categories. The console SHALL NOT model a general or open-ended cluster type.

The cluster type SHALL be derived server-side or in the BFF from placement metadata (provider, region, visibility, runtime). The console SHALL NOT infer cluster type from the cluster display name in the UI. The BFF SHALL return the derived value with the Gateway or Gateway placement response.

The console SHALL NOT add a Cluster type dropdown filter until the list API supports server-side filtering by the derived cluster type. Client-only filtering would be misleading with server-side pagination.

#### Scenario: WEB-GLIS-04.01 -- Cluster type is data-driven

- GIVEN a gateway is deployed on an IBM Cloud public cluster
- WHEN the table renders
- THEN the **Cluster type** column SHALL show `IBM Public`

#### Scenario: WEB-GLIS-04.02 -- Cluster type distinguishes Kata runtime

- GIVEN a gateway is deployed on an IBM cluster using the Kata runtime
- WHEN the table renders
- THEN the **Cluster type** column SHALL show `IBM Public Kata`

#### Scenario: WEB-GLIS-04.03 -- Cluster type is not inferred from cluster name

- GIVEN the server returns cluster type with the Gateway response
- WHEN the table renders
- THEN the **Cluster type** SHALL match the server value
- AND the console SHALL NOT parse or infer the type from the cluster display name

---

### Requirement: WEB-GLIS-05 -- Gateway List Copy Actions

The **Gateway endpoint** column SHALL show a copy action instead of printing the long gateway endpoint text in the table. The console SHALL use the standard PatternFly copy icon. Activating the copy action SHALL copy the exact gateway endpoint.

The **Connect** column SHALL show a code icon that opens a command modal with the CLI connection command. The modal SHALL use the approved Connection-tab `CommandBlock` treatment with its own copy action. The command SHALL include the gateway name and endpoint.

The two actions SHALL be separated in the column order so users do not see two identical icons side by side without context. Each action SHALL have a distinct visible tooltip and screen-reader label, such as **Copy endpoint for payments-gateway** and **View connection command for payments-gateway**.

#### Scenario: WEB-GLIS-05.01 -- Gateway endpoint copy action

- GIVEN a gateway named `payments-gateway` with endpoint `https://payments.example.com`
- WHEN the user activates the endpoint copy action
- THEN the exact endpoint `https://payments.example.com` SHALL be copied to the clipboard
- AND the tooltip SHALL read **Copy endpoint for payments-gateway**

#### Scenario: WEB-GLIS-05.02 -- CLI connection command modal

- GIVEN a gateway named `payments-gateway`
- WHEN the user activates the **Connect** code icon
- THEN a modal SHALL open with the full CLI connection command
- AND the modal SHALL use the approved `CommandBlock` component with a copy action
- AND the command SHALL include the gateway name and endpoint

#### Scenario: WEB-GLIS-05.03 -- Copy actions have distinct labels

- GIVEN the table renders
- WHEN the user hovers over or focuses on the endpoint and connection copy actions
- THEN each SHALL show a distinct tooltip identifying the gateway and action

---

### Requirement: WEB-GLIS-06 -- Gateway List Table State Persistence

The gateway list SHALL store search, sort column, sort direction, page, and page size in the URL using query parameters. The URL SHALL be the source of truth when a user loads, reloads, bookmarks, or shares the view. Query parameters SHALL be removed when they match the default state so common URLs stay readable.

The gateway list SHALL read and write these parameters through the shared URL-state module (`architecture.spec.md`, WEB-DATA-05):

| Parameter | Accepted values | Default |
| --- | --- | --- |
| `q` | Text of at most 32 characters | Empty |
| `owner` | `mine` (the "Show only my gateways" filter, WEB-UIEX-07) | All accessible gateways |
| `sort` | `name`, `activeSandboxes`, `exposedServices` (Services, WEB-GLIS-02), `status`, `version` (WEB-VER-01), `cluster`, `endpoint`, `created`, and `owner` (Created by, WEB-ARCH-02; the Created by column shows only for a platform admin) | `created` |
| `direction` | `asc`, `desc` | `desc` |
| `page` | Integer from 1 to 999999999 | `1` |
| `size` | `10`, `20`, `50`, `100` | `20` |

The search input SHALL accept at most 32 characters. The gateway list request repeats the escaped search in one `ilike` clause for each searched field, so this limit keeps the request URL for a search of escaped or multi-byte characters shorter than 2 KiB (`standards/ui/trust-performance.spec.md` UIS-PERF-02 rule 1). The console SHALL apply the default when a parameter is missing, unknown, malformed, or longer than its maximum. The defaults are:

- **Sort**: Created
- **Direction**: descending (newest first)
- **Page**: 1
- **Page size**: 20

The console SHALL use the dashboard-style subtle **Last refreshed** indicator rather than a prominent refresh treatment. The console SHALL keep the existing refresh affordance on the real page.

#### Scenario: WEB-GLIS-06.01 -- Table state persists in URL

- GIVEN a user filters by search term `team`, sorts by Created descending, and views page 2
- WHEN the user bookmarks or shares the URL
- THEN the URL SHALL contain the search, sort, direction, and page parameters
- AND reloading SHALL restore the filtered and sorted view

#### Scenario: WEB-GLIS-06.02 -- Default parameters are omitted

- GIVEN the user clears all filters and uses default sort and page size
- WHEN the URL is inspected
- THEN query parameters matching defaults SHALL be omitted for readability

#### Scenario: WEB-GLIS-06.03 -- Invalid parameters fall back to defaults

- GIVEN the URL contains an invalid sort column or page number
- WHEN the page renders
- THEN the console SHALL apply the default sort (Created descending) and page (1)

#### Scenario: WEB-GLIS-06.04 -- An over-long search falls back to no search

- GIVEN a shared link to `/gateways` with a `q` of 3000 characters
- WHEN the page renders
- THEN the console SHALL request the gateway list with no search and show an empty search input
- AND a `q` of 32 characters SHALL be kept
- AND the gateway list request for a `q` of 32 escaped or multi-byte characters SHALL have a URL shorter than 2 KiB

#### Scenario: WEB-GLIS-06.05 -- A Services sort survives reload and sharing

- GIVEN a user searches `team`, sorts by **Services** descending, and opens page 2
- WHEN the user reloads the page or opens the URL in another browser session
- THEN the URL SHALL contain `q=team`, `sort=exposedServices`, `direction=desc`, and `page=2`
- AND the gateway list request SHALL send the search, `orderBy` `exposed_service_count desc`, and page 2
- AND the **Services** header SHALL show the descending sort direction
- AND a URL with `sort=exposedServices` and no `direction` SHALL apply the default direction, descending

---

### Requirement: WEB-GLIS-07 -- Gateway Detail Page and Tab Structure

The gateway detail page SHALL show these tabs in order:

1. **Details** (default)
2. **Connection**
3. **Services** (WEB-GLIS-33; only when the gateway is `managed` and the caller can manage its services)
4. **User access**
5. **Gateway service accounts** (WEB-GLIS-28)
6. **Policies** (WEB-GLIS-26)
7. **CI trusts** (`web-console/gateway-ci-trusts.spec.md`, WEB-CIT-01)

The **Details** tab SHALL be the first and default tab. Tab navigation SHALL use the existing `?tab=` URL routing. The tab bar and tab content SHALL use white backgrounds. The console SHALL remove the divider between the page header and tabs, using white space to separate the regions and reduce horizontal gray lines.

On every tab, the tab content SHALL start one PatternFly medium spacer (`--pf-t--global--spacer--md`) below the bottom border of the tab bar, in every state of the tab, with its inline start edge aligned with the tab bar (`patterns/detail-tab-section.md`, tab content spacing). The platform policy detail view (`web-console/platform-policy-admin.spec.md`, WEB-PADM-18) and the platform service account detail page (`web-console/platform-service-accounts.spec.md`, WEB-PSA-16) use the same spacing.

The page header SHALL show the gateway name as the page heading and, below it, a one-sentence localized purpose line that says what the user can do on the page: connect to the gateway, manage who can use it, and review its configuration and policies. The purpose line SHALL use the tone and length of the other list and detail page descriptions (`patterns/foundations/voice-and-tone.md`, `patterns/detail-page.md`: the header holds the resource name, a concise purpose, and the primary action). It SHALL NOT repeat the gateway name or its status.

Each tab SHALL have a consistent heading, description, and plain refresh button. The refresh button SHALL represent the active tab's data; it SHALL NOT refresh every tab at once.

Each tab section SHALL keep its heading block (heading, description, and refresh button) in every state of the tab, as `patterns/detail-tab-section.md` requires: loaded, loading, load error, and empty. The loading state and the load error SHALL appear below the heading block, in place of the tab's content only. A load error SHALL be an inline danger alert with a **Retry** action that refetches the tab's query, like the User access tab (WEB-ACC-02). A tab SHALL NOT replace its whole section, including the heading block, with a bare spinner or empty state. A tab whose data the console cannot read at all (for example, a console adapter without the endpoint) SHALL keep its heading and description and show the unavailable message below them, with no refresh button.

At gateway-detail entry, provisioning timeline visibility SHALL follow the rules in WEB-GLIS-08. In particular, the timeline SHALL be hidden on a later entry to a gateway that is successfully provisioned and running without an error.

#### Scenario: WEB-GLIS-07.01 -- Details is the default tab

- GIVEN a user navigates to a gateway detail page without a `?tab=` parameter
- WHEN the page renders
- THEN the **Details** tab SHALL be active
- AND the overview card SHALL be visible

#### Scenario: WEB-GLIS-07.02 -- Tabs have consistent structure

- GIVEN a user opens any gateway detail tab
- WHEN the tab content renders
- THEN it SHALL show a heading, description, and refresh button
- AND the refresh button SHALL only refresh that tab's data

#### Scenario: WEB-GLIS-07.03 -- Provisioning timeline is hidden after success

- GIVEN a gateway is successfully provisioned and running
- WHEN the user opens the detail page
- THEN the provisioning timeline SHALL NOT be visible
- AND the Details tab SHALL be the default landing

#### Scenario: WEB-GLIS-07.04 -- The header states the page purpose

- GIVEN a user opens the detail page of gateway `team-a`
- WHEN the page header renders
- THEN it SHALL show `team-a` as the page heading
- AND it SHALL show a one-sentence purpose line below the heading that says what the user can do on the page

#### Scenario: WEB-GLIS-07.05 -- A tab keeps its heading block while loading and after a load error

- GIVEN a user opens the **Policies** tab
- WHEN the effective policies request has not settled
- THEN the tab heading, description, and refresh button SHALL be visible
- AND a spinner with a localized accessible label SHALL be shown below them
- WHEN the request fails
- THEN the tab heading, description, and refresh button SHALL stay visible
- AND an inline danger alert with an enabled **Retry** action SHALL be shown below them
- AND activating **Retry** SHALL refetch only the effective policies query

#### Scenario: WEB-GLIS-07.06 -- Tab content has space below the tab bar

- GIVEN a user opens a gateway detail page
- WHEN the user selects each tab in turn, including a tab that is loading or shows a load error
- THEN the first element of the tab content SHALL start one PatternFly medium spacer below the bottom border of the tab bar
- AND the inline start edge of the tab content SHALL align with the start edge of the tab bar

---

### Requirement: WEB-GLIS-08 -- Provisioning Timeline Continuity

After a user creates a gateway, the console SHALL land on that gateway's **Connection** tab (not Details) and show the existing provisioning progress timeline with its current behavior.

When the user later opens the gateway detail page (after navigating away and returning), the console SHALL land on the default **Details** tab. On that later entry, the console SHALL show the provisioning timeline only if the installation is still in progress or ended with an error. If the Gateway is already successfully installed at page load, the console SHALL NOT show the timeline.

Once an installation timeline is shown during a visit, it SHALL remain visible across tab navigation and after installation succeeds. The completed timeline SHALL remain available until the user leaves that gateway and returns, which SHALL start the entry rule above again.

#### Scenario: WEB-GLIS-08.01 -- Fresh creation lands on Connection tab with timeline

- GIVEN a user creates a new gateway
- WHEN the creation succeeds
- THEN the console SHALL navigate to the gateway's Connection tab
- AND the provisioning timeline SHALL be visible

#### Scenario: WEB-GLIS-08.02 -- Later entry to running gateway hides timeline

- GIVEN a gateway is successfully provisioned and running
- WHEN a user navigates to the detail page from the list
- THEN the console SHALL land on the Details tab
- AND the provisioning timeline SHALL NOT be visible

#### Scenario: WEB-GLIS-08.03 -- Timeline persists during a visit

- GIVEN a user is viewing a gateway with the timeline visible (provisioning in progress)
- WHEN the user switches tabs
- THEN the timeline SHALL remain visible
- AND it SHALL remain visible even after provisioning completes during the visit

#### Scenario: WEB-GLIS-08.04 -- Timeline is shown if provisioning is still in progress

- GIVEN a gateway is still provisioning
- WHEN a user opens the detail page
- THEN the timeline SHALL be visible on the Details tab

---

### Requirement: WEB-GLIS-09 -- Gateway Detail Overview Card

The **Details** tab SHALL show an **Overview** card as the primary landing card. The card SHALL include these fields:

- **Status**
- **Active sandboxes**
- **Cluster type**
- **Version**
- **Created** (creation date and time from `created_at`, with the same format, time zone, `<time>` element, and **Unknown** value as the gateway list **Created** column in WEB-GLIS-02)
- **Created by** (creator name from `created_by`; with the "Service account" marker when `created_by_service_account_id` is present, as in WEB-GLIS-02)
- **Gateway endpoint** (copy control)

**Cluster type** SHALL appear below **Active sandboxes**. **Created by** SHALL appear below **Created**. The console SHALL use a longer gateway endpoint copy control so the endpoint is less likely to be visually truncated. The **Open gateway console** button SHALL be bottom-aligned with the endpoint copy control to avoid odd vertical centering against the label and control.

The card SHALL use PatternFly vertical description lists, with the label above the value. Card titles SHALL be rendered in `CardHeader` and `CardTitle` using `Title headingLevel="h2" size="xl"` to match PatternFly dashboard examples.

#### Scenario: WEB-GLIS-09.01 -- Overview card shows required fields

- GIVEN a gateway detail page is loaded
- WHEN the Details tab renders
- THEN the Overview card SHALL show Status, Active sandboxes, Cluster type, Version, Created, Created by, and Gateway endpoint
- AND fields SHALL be arranged in the approved order

#### Scenario: WEB-GLIS-09.02 -- Gateway endpoint is not visually truncated

- GIVEN a gateway with a long endpoint URL
- WHEN the Overview card renders
- THEN the endpoint copy control SHALL be wide enough to show the full URL without truncation where practical

#### Scenario: WEB-GLIS-09.03 -- Open gateway console button is bottom-aligned

- GIVEN the Overview card renders
- WHEN the layout is inspected
- THEN the **Open gateway console** button SHALL be bottom-aligned with the endpoint copy control

#### Scenario: WEB-GLIS-09.04 -- Created by marks a platform service account creator

- GIVEN the platform service account `fleet-bot` created gw-1, so gw-1 has `created_by` `fleet-bot` and a `created_by_service_account_id`
- WHEN any user who can access gw-1 opens the Details tab
- THEN **Created by** SHALL show `fleet-bot` followed by a compact "Service account" label
- AND when `created_by` is absent, **Created by** SHALL show the localized **Unknown** value with no label

#### Scenario: WEB-GLIS-09.05 -- Created shows the same date, time, and time zone as the gateway list

- GIVEN the browser locale is `en-US` and the browser time zone is `America/New_York`
- AND gw-1 has `created_at` `2026-12-17T04:35:25Z`
- WHEN a user opens the Details tab of gw-1
- THEN **Created** SHALL show `Dec 16, 2026, 11:35:25 PM EST`, the same text as the **Created** cell of gw-1 in the gateway list
- AND the value SHALL be in a `<time>` element whose `dateTime` attribute is `2026-12-17T04:35:25Z`

---

### Requirement: WEB-GLIS-10 -- Gateway Detail Optional Fields

The **Overview** and **Connection** cards SHALL show **Region** only when the Gateway placement has a non-empty region. They SHALL show **Runtime** only when the Gateway uses a distinct runtime, such as Kata. Both rows SHALL be hidden when the data is absent. An absent optional value is a normal state, not a system failure; the console SHALL NOT show an ambiguous **Not available** state.

#### Scenario: WEB-GLIS-10.01 -- Region is shown when present

- GIVEN a gateway is deployed in `us-east-1`
- WHEN the card renders
- THEN the **Region** row SHALL show `us-east-1`

#### Scenario: WEB-GLIS-10.02 -- Region is hidden when absent

- GIVEN a gateway has no region value
- WHEN the card renders
- THEN the **Region** row SHALL NOT be rendered

#### Scenario: WEB-GLIS-10.03 -- Runtime is shown for Kata

- GIVEN a gateway uses the Kata runtime
- WHEN the card renders
- THEN the **Runtime** row SHALL show `Kata`

#### Scenario: WEB-GLIS-10.04 -- Runtime is hidden when not distinct

- GIVEN a gateway uses the default runtime
- WHEN the card renders
- THEN the **Runtime** row SHALL NOT be rendered

---

### Requirement: WEB-GLIS-11 -- Connection Tab Guided Setup

The **Connection** tab SHALL lead with the user outcome: connect a terminal to this gateway and start a Claude sandbox. The console SHALL mention that most setup can also be completed in the gateway console.

The console SHALL replace the wall of terminal commands with a bordered PatternFly accordion. Only one command SHALL be expanded at a time. Each step heading SHALL have a token-neutral outlined circular number. The console SHALL number the steps and mark only one-time steps with a compact outlined label; it SHALL leave every-time steps unmarked:

1. **Install the OpenShell CLI** (one-time)
2. **Add this gateway** (one-time)
3. **Download the Claude connection template** (one-time)
4. **Import the Claude connection template** (one-time)
5. **Connect this gateway to Claude**
6. **Create a Claude sandbox**
7. **Open the sandbox in your editor**

The console SHALL explain each command in user-focused language:

- A connection template is a small configuration file that tells OpenShell how to create a Google Vertex AI connection.
- Importing the template adds that configuration to the gateway.
- Connecting to Claude requires setting the `ANTHROPIC_VERTEX_PROJECT_ID` environment variable and creates a named gateway connection using existing Google credentials; the user does not paste an API key.
- Model selection happens when the sandbox launches Claude; the console SHALL NOT show a separate inference command.

Each command SHALL use the approved multiline `CommandBlock` with its own copy action. The console SHALL put compact PatternFill form controls above commands that have customizable values:

- **Provider name**
- **Sandbox name**
- **Claude model**

Commands SHALL be read-only. The console SHALL regenerate the displayed command from the control values so the copy button and manual text selection both copy exactly what is shown. The console SHALL link the final step to **OpenShell connection documentation**. It SHALL add **Copy all setup commands** for experienced users who want the full sequence at once.

**Copy all setup commands** SHALL keep its existing button and SHALL report its copy result as `command-steps` and `command-output` define. When the clipboard write succeeds, the button SHALL show visible success feedback that clears by itself. When the clipboard write is refused, or the browser offers no clipboard API, the button SHALL show the copy failure state (danger treatment and failure text) until the next attempt, and SHALL NOT show success feedback. A polite live region SHALL announce the success, and the failure with an instruction to copy each command manually or try again. The step command blocks SHALL stay visible so that the user can copy each command manually. Source: the `command-steps` required states ("Copy failure, including clipboard unavailable, as `command-output` defines"), the `command-output` accessibility rule "Announce copy success or failure", and the established failure handling of this action in `gateway-connection-steps.tsx` (spec review of #1358, resolved gap).

The console SHALL keep Claude as the single example for this iteration.

#### Scenario: WEB-GLIS-11.01 -- Connection tab shows seven setup steps

- GIVEN a user opens the Connection tab
- WHEN the page renders
- THEN seven setup steps SHALL be shown in an accordion
- AND steps 1-4 SHALL be marked as one-time

#### Scenario: WEB-GLIS-11.02 -- Only one step expands at a time

- GIVEN the user expands step 5
- WHEN step 6 is expanded
- THEN step 5 SHALL collapse
- AND only step 6 SHALL be expanded

#### Scenario: WEB-GLIS-11.03 -- Customizable commands update on input

- GIVEN the provider name control is set to `my-provider`
- WHEN the sandbox creation command is rendered
- THEN it SHALL include `--provider my-provider`
- AND both the copy button and text selection SHALL copy the updated command

#### Scenario: WEB-GLIS-11.04 -- Copy all setup commands includes full sequence

- GIVEN the user activates **Copy all setup commands**
- WHEN the copy action completes
- THEN all seven commands SHALL be copied in sequence

#### Scenario: WEB-GLIS-11.06 -- Copy all setup commands announces success

- GIVEN the Connection tab of a running gateway
- WHEN the user activates **Copy all setup commands** and the clipboard write succeeds
- THEN the button SHALL show success feedback that clears by itself
- AND a polite live region SHALL announce the success

#### Scenario: WEB-GLIS-11.07 -- Copy all setup commands reports a failed or unavailable clipboard

- GIVEN the Connection tab of a running gateway, and a clipboard write that is refused or a browser with no clipboard API
- WHEN the user activates **Copy all setup commands**
- THEN the button SHALL show the copy failure state and SHALL NOT show success feedback
- AND a polite live region SHALL announce the failure and tell the user to copy each command manually or try again
- AND every step command block SHALL stay available for a manual copy

#### Scenario: WEB-GLIS-11.05 -- User-facing explanations are clear

- GIVEN the Connection tab renders
- WHEN the user reads the connection template step
- THEN it SHALL explain that a connection template tells the CLI how to create a Google Vertex AI connection
- AND it SHALL NOT require prior knowledge of providers or profiles

---

### Requirement: WEB-GLIS-12 -- Connection Tab Automation Entry Point

The console SHALL move the service-account link out of the top of the Connection flow. It SHALL add a quiet **Automate this gateway** card at the bottom for CI/CD pipelines and bots. The card text SHALL say that CI/CD pipelines and bots should use gateway service accounts, and its action SHALL name and open the **Gateway service accounts** tab (WEB-GLIS-28).

#### Scenario: WEB-GLIS-12.01 -- Automation card links to Gateway service accounts

- GIVEN the Connection tab is rendered
- WHEN the user scrolls to the bottom
- THEN an **Automate this gateway** card SHALL be visible
- AND its text SHALL name gateway service accounts
- AND its action SHALL open the Gateway service accounts tab

---

### Requirement: WEB-GLIS-13 -- Connection Tab Card Layout

The **Connection** tab SHALL group details into **Overview**, **Identity**, and **Placement** cards. It SHALL use a two-column card grid on large screens. On smaller screens, the second column SHALL stack below the first. **Placement** SHALL stack below **Identity** on narrow screens instead of compressing both cards.

Card titles SHALL be in `CardHeader` and `CardTitle`. They SHALL be rendered with `Title headingLevel="h2" size="xl"` to match PatternFly dashboard examples.

#### Scenario: WEB-GLIS-13.01 -- Large screens use two-column grid

- GIVEN the Connection tab renders on a large screen
- WHEN the layout is inspected
- THEN the cards SHALL be arranged in two columns

#### Scenario: WEB-GLIS-13.02 -- Narrow screens stack cards

- GIVEN the Connection tab renders on a narrow screen
- WHEN the layout is inspected
- THEN the second column SHALL stack below the first
- AND Placement SHALL stack below Identity without compression

---

### Requirement: WEB-GLIS-14 -- Attention and Lifecycle Alerts

The **Details** tab SHALL replace the weak **Related activity** card with alerts that only appear when action is needed. The console SHALL use warning styling for:

- Gateway health is degraded
- Sandboxes expire soon
- Sandboxes are idle
- Gateway service accounts expire soon

The console SHALL continue the attention story from the homepage into the gateway detail page. The user SHALL NOT have to remember why they navigated here. The console SHALL show gateway service account expiration alerts on both the **Overview** (Details tab) and **Gateway service accounts** tabs.

For sandbox expiration and idle alerts, the console SHALL use **View all sandboxes** as the primary action. The action SHALL be role-aware:

- Gateway owners and admins mapped to `openshell-admin` SHALL link to `/sandboxes`.
- Gateway users mapped to `openshell-user` SHALL link to `/workspaces` or a user-scoped sandbox surface.

The action label SHALL match the destination, such as **View all sandboxes** or **View workspaces**.

The console SHALL keep orphaned sandboxes out of gateway detail. Orphaned sandboxes have no owning gateway, so the operational dashboard is the correct surface.

#### Scenario: WEB-GLIS-14.01 -- Degraded health shows alert

- GIVEN a gateway has degraded connection health
- WHEN the Details tab renders
- THEN a warning alert SHALL show on the Overview
- AND it SHALL include the affected active-sandbox count when known

#### Scenario: WEB-GLIS-14.02 -- Gateway service account expiration on Overview and Gateway service accounts tabs

- GIVEN a gateway has a gateway service account expiring within 7 days
- WHEN the user views the Details tab
- THEN a warning alert SHALL be shown on the Overview
- AND the alert SHALL call the expiring accounts gateway service accounts
- AND the same alert SHALL appear on the Gateway service accounts tab
- AND it SHALL link to the Gateway service accounts tab for rotation

#### Scenario: WEB-GLIS-14.03 -- Sandbox attention is role-aware

- GIVEN a gateway owner has expiring sandboxes
- WHEN the alert renders
- THEN the action SHALL read **View all sandboxes** and link to `/sandboxes`

- GIVEN a gateway user has idle sandboxes
- WHEN the alert renders
- THEN the action SHALL read **View workspaces** and link to `/workspaces`

#### Scenario: WEB-GLIS-14.04 -- Attention continuity from homepage

- GIVEN the homepage links to a gateway with `?attention=service-account-expiring`
- WHEN the gateway detail page loads
- THEN the appropriate gateway service account expiration alert SHALL be shown
- AND the URL context SHALL remain bookmarkable

#### Scenario: WEB-GLIS-14.05 -- Orphaned sandboxes are not shown

- GIVEN the operational dashboard reports orphaned sandboxes
- WHEN the gateway detail page renders
- THEN no orphaned sandbox alert SHALL appear
- AND orphaned sandboxes SHALL NOT be included in the active sandbox count

---

### Requirement: WEB-GLIS-15 -- User Access Tab During Provisioning

The **User access** tab SHALL remain available while a gateway is provisioning. The console SHALL show a standard inline info alert with:

- **Title**: **User access can be granted now**
- **Body**: **People you add will be able to sign in once gateway provisioning completes.**

User access is a HyperShell management-plane operation backed by RoleBindings and the Keycloak directory. It does not require the OpenShell Gateway to be healthy. The creator's `gateway:owner` RoleBinding is created in the same transaction as the Gateway. Newly added users can be granted now, but they cannot sign in to OpenShell until Gateway provisioning completes.

The **User access** tab SHALL keep search, role filtering, workspace filtering, sorting, and pagination server-side. The console SHALL add bottom pagination to the table. Refreshing SHALL only refresh the active User access query, not other tabs.

The console SHALL show a workspace filter only when the gateway has more than one workspace, or when `access-workspace` (WEB-GLIS-34) selects a workspace, so an active filter always has a visible control (`gateway-access-management.spec.md`, WEB-ACC-03). Filtering by a workspace SHALL include gateway roles with gateway-wide access, such as owners and gateway admins, as well as user rows attached to that workspace.

#### Scenario: WEB-GLIS-15.01 -- User access available during provisioning

- GIVEN a gateway is currently provisioning
- WHEN a user opens the User access tab
- THEN the tab SHALL be accessible
- AND an info alert SHALL explain that users can be granted now but cannot sign in until provisioning completes

#### Scenario: WEB-GLIS-15.02 -- Add user succeeds while provisioning

- GIVEN a gateway is provisioning
- WHEN an owner adds a user and assigns a role
- THEN the grant SHALL succeed
- AND the user SHALL appear in the access list

#### Scenario: WEB-GLIS-15.03 -- Bottom pagination is shown

- GIVEN the User access list spans multiple pages
- WHEN the table renders
- THEN pagination controls SHALL appear at the bottom

#### Scenario: WEB-GLIS-15.04 -- Workspace filter is server-side

- GIVEN a gateway has workspaces `default` and `billing`
- WHEN a user filters the User access table by `billing`
- THEN the access list request SHALL include the `workspace` filter
- AND the response total SHALL count only rows that have access to `billing`

---

### Requirement: WEB-GLIS-16 -- User Access Tab Naming and Layout

The **User access** tab SHALL rename **Manage access** to **User access**. It SHALL keep **Gateway service accounts** (WEB-GLIS-28) as a separate tab because they also control access, but they are a different object and workflow. **User access** SHALL be used for people selected from the LDAP-backed Keycloak directory and for platform service accounts (`web-console/gateway-access-management.spec.md`, WEB-ACC-02, WEB-ACC-12). The tab description SHALL say that it manages which people and platform service accounts can access the gateway and at what gateway role.

The console SHALL separate filter controls from the **Grant access** action with PatternFly toolbar groups. This makes the action look like a table-level action rather than part of the search and filters. The table's text filter SHALL say that it finds people or service accounts, and the filter group SHALL include the subject type filter (WEB-ACC-03). The console SHALL keep **Find people** only in the Person choice of the Grant access dialog.

The toolbar action and dialog title SHALL be **Grant access**, because the dialog grants one person or one platform service account at a time (WEB-ACC-04). In the dialog's Person choice, the console SHALL replace the visible field label with normal-weight guidance: **Search the identity directory for a user to add to the gateway.** It SHALL keep **Find people** as the input's accessible name and placeholder.

The console SHALL add a **Need automation access?** card after the table. The card SHALL explain that CI/CD pipelines and bots should use gateway service accounts and link to the Gateway service accounts tab.

The table SHALL add sorting to **Name**, **User ID**, **Role**, and **Granted**. It SHALL add a **Granted** column showing the timestamp when access was granted. The table SHALL add bottom pagination.

For owner and gateway-admin rows, the **Workspaces** column SHALL show **All workspaces** rather than listing workspace memberships. Gateway roles with gateway-wide access bypass OpenShell workspace membership.

The console SHALL use the same code icon as Gateway service accounts for the **User workspace command**. The icon SHALL open an **Add workspace access** modal with one copyable command.

#### Scenario: WEB-GLIS-16.01 -- Tab is named User access

- GIVEN the gateway detail page renders
- WHEN the tabs are inspected
- THEN the tab SHALL be labeled **User access**, not **Manage access**

#### Scenario: WEB-GLIS-16.02 -- Toolbar groups separate filter and action

- GIVEN the User access tab renders
- WHEN the toolbar is inspected
- THEN filter controls SHALL be in one toolbar group
- AND the **Grant access** action SHALL be in a separate group

#### Scenario: WEB-GLIS-16.03 -- Grant access Person choice has clear guidance

- GIVEN an owner opens the **Grant access** dialog with **Person** selected
- WHEN the dialog renders
- THEN guidance SHALL read **Search the identity directory for a user to add to the gateway.**
- AND **Find people** SHALL be the input's accessible name and placeholder

#### Scenario: WEB-GLIS-16.04 -- Need automation access card links to Gateway service accounts

- GIVEN the User access tab renders
- WHEN the user scrolls below the table
- THEN a **Need automation access?** card SHALL be visible
- AND it SHALL link to the Gateway service accounts tab

#### Scenario: WEB-GLIS-16.05 -- Table columns are sortable

- GIVEN the User access table renders
- WHEN the user inspects column headers
- THEN Name, User ID, Gateway role, and Granted SHALL be sortable

#### Scenario: WEB-GLIS-16.06 -- Granted column shows timestamp

- GIVEN the User access table renders with a user granted access yesterday
- WHEN the table renders
- THEN the **Granted** column SHALL show the grant timestamp

#### Scenario: WEB-GLIS-16.07 -- User workspace command opens modal

- GIVEN a user row with the User role
- WHEN the code icon is activated
- THEN an **Add workspace access** modal SHALL open
- AND it SHALL show one copyable workspace membership command
- AND the modal SHALL explain that the command is for adding the user to another workspace or replacing manually removed default-workspace access

---

### Requirement: WEB-GLIS-17 -- Gateway Service Accounts Tab During Provisioning

The **Gateway service accounts** tab SHALL remain visible while a gateway is provisioning. The console SHALL show an inline info alert explaining that gateway service accounts can be created after provisioning completes. It SHALL disable the **Create gateway service account** action while the gateway is provisioning.

Service-account creation requires the Gateway phase to be `Running`, status to be `Healthy`, and its OIDC issuer, client ID, and audience to be present. The create API returns `409 gateway_not_ready` while the Gateway is provisioning. The list and capabilities query do not themselves require a ready Gateway.

After the Gateway becomes ready, the console SHALL allow creation and role assignment in the create dialog. The completed provisioning timeline SHALL follow WEB-GLIS-08: it SHALL remain visible during the current visit, and SHALL be hidden after the user leaves that gateway and returns while it is running without an error.

#### Scenario: WEB-GLIS-17.01 -- Gateway service accounts tab visible during provisioning

- GIVEN a gateway is currently provisioning
- WHEN a user opens the Gateway service accounts tab
- THEN the tab SHALL be accessible
- AND an info alert SHALL explain that gateway service accounts can be created after provisioning completes

#### Scenario: WEB-GLIS-17.02 -- Create gateway service account disabled while provisioning

- GIVEN a gateway is provisioning
- WHEN the Gateway service accounts tab renders
- THEN the **Create gateway service account** action SHALL be disabled

#### Scenario: WEB-GLIS-17.03 -- Create enabled after provisioning completes

- GIVEN a gateway was provisioning and is now running and healthy
- WHEN the Gateway service accounts tab renders
- THEN the **Create gateway service account** action SHALL be enabled
- AND creation and role assignment SHALL succeed

---

### Requirement: WEB-GLIS-18 -- Gateway Service Accounts Tab Table Layout

The Gateway service accounts table SHALL keep **Name** as the default sort. It SHALL keep pagination at the top and add a bottom pagination control. The console SHALL replace the nested expandable section with the official PatternFly expandable table row. Expanded account details SHALL be shown in a details row spanning the visible table columns.

The console SHALL rename **Service account subject** to **Principal subject** to match the OpenShell console. It SHALL label the role column **OpenShell role** to distinguish it from HyperShell gateway roles used on User access.

The console SHALL add a **Workspaces** column after **OpenShell role**. For an `openshell-user` row, the column SHALL show every gateway-scoped workspace name returned by the service-account list API, regardless of the service account's OpenShell workspace-level role. For an `openshell-admin` row, the column SHALL show **All workspaces** and SHALL NOT list workspace memberships.

When the service-account list reports `workspace_visibility.status` `unavailable` (`platform/default-workspace-membership-bootstrap.spec.md`, GTW-BOOT-08.03), the table SHALL still render every row. `openshell-user` rows SHALL show **Unavailable** in the **Workspaces** column, except that a row whose default-workspace membership is `pending` shows `default` with the inline spinner (below), and `openshell-admin` rows SHALL still show **All workspaces**. An inline warning titled **Workspace memberships can't be shown right now** SHALL appear above the table with a **Retry** action. Its body SHALL be the server's `workspace_visibility.message`, or the localized fallback **The list is accurate, but the Workspaces column can't be filled in. Try again in a moment.** when the server gives none. This is the same treatment the User access tab uses (WEB-ACC-02). This state has no approved mockup.

An `openshell-user` row whose service-account representation carries `default_workspace` (`platform/default-workspace-membership-bootstrap.spec.md`, GTW-BOOT-04) SHALL present its default-workspace membership as the User access tab does (`web-console/gateway-access-management.spec.md`, WEB-ACC-05, "Membership in the table", "Membership outcome toasts", and "Observation rules"):

- While `default_workspace` is `pending`, the **Workspaces** cell SHALL list `default` exactly once, also when the row's `workspaces` does not include it, with the accessible inline PatternFly `Spinner` (`isInline`) after that name. The spinner's accessible name SHALL say that HyperShell is adding the account to the default workspace. The state comes from the database, so a `pending` row SHALL show `default` with the spinner in place of **Unavailable** when workspace visibility is `unavailable`.
- When `default_workspace` is `ready` or `failed`, or is absent, the cell SHALL list only the server-reported workspace names, or **Unavailable**. A `failed` row SHALL NOT list `default` unless the server reports it in `workspaces`. The cell SHALL show no membership status text.
- An `openshell-admin` row shows **All workspaces**. A row without `default_workspace` (created with `skip_default_workspace_bootstrap`, untracked, revoked, expired, being deleted, or in the `error` state, GTW-BOOT-04) and a row with a `default_workspace` status the console does not know SHALL show no spinner and no membership toast.
- When the tab observes a row change from `pending` to `ready`, it SHALL show one `success` toast that names the account, says that it was added to the default workspace, and times out after 3 seconds. When the tab observes a row change from `pending` to `failed`, it SHALL show one `danger` toast that names the account, gives the server's `message` as the reason (or the localized fallback), says that HyperShell retries automatically, offers no retry action, and times out after 5 seconds. Both toasts SHALL render in a screen-level PatternFly `AlertGroup` with `isToast` and `isLiveRegion`, never in the table, and SHALL have a close button with an accessible name.
- The tab SHALL follow the observation rules of WEB-ACC-05: the first read of a row after the tab becomes active is its baseline and shows no toast, so a browser refresh, a remount, or a return to the tab does not replay an outcome; the tab forgets observed states when it becomes inactive or when a row leaves the current page; one observed change shows one toast; and a new `pending` state re-arms the toast for that row.
- The setup modal that appears after account creation follows the created account's membership and reports its outcome (WEB-GLIS-19). While that modal is open, the tab SHALL NOT show a toast for the created account. When the modal closes, the tab SHALL take the membership state that the modal last showed as the observed state of that row, so an outcome the modal showed does not show a toast as well.
- A role update to `openshell-user` that answers with a `pending` membership (GTW-BOOT-04) SHALL be followed by the table and reported by a toast in the same way. Creation and role updates do not wait for the membership.

While any row on the page has a `pending` default-workspace membership, the table SHALL refetch the page every 3 seconds. While no row is `pending` but a row has a transitional status, the table SHALL refetch the page at the interval it uses for transitional statuses. It SHALL stop when no row is `pending` or transitional. The state comes from the list response; the console SHALL NOT issue a request per row (UIS-PERF-02). These states have no approved mockup.

The console SHALL add a **Setup** column between **Service account name** and **OpenShell role**. Each row SHALL use a code icon that opens that account's setup instructions. The icon SHALL have a tooltip and screen-reader label such as **Open setup instructions for ci-pipeline**.

#### Scenario: WEB-GLIS-18.01 -- Table uses PatternFly expandable rows

- GIVEN a service account row is collapsed
- WHEN the user expands it
- THEN a details row SHALL span the table columns
- AND it SHALL show the principal subject and creation time

#### Scenario: WEB-GLIS-18.02 -- Principal subject replaces Service account subject

- GIVEN the expanded row renders
- WHEN the details are inspected
- THEN the field SHALL be labeled **Principal subject**, not **Service account subject**

#### Scenario: WEB-GLIS-18.03 -- Role column is labeled OpenShell role

- GIVEN the Gateway service accounts table renders
- WHEN the column headers are inspected
- THEN the role column SHALL be labeled **OpenShell role**

#### Scenario: WEB-GLIS-18.06 -- Workspaces column reflects gateway scope

- GIVEN the service-account list contains an `openshell-user` attached to gateway workspaces `default` and `billing`
- WHEN the Gateway service accounts table renders
- THEN the **Workspaces** column SHALL show `default` and `billing`
- AND an `openshell-admin` row SHALL show **All workspaces**

#### Scenario: WEB-GLIS-18.07 -- Unavailable workspace data keeps the table usable

- GIVEN the service-account list returns rows with `workspace_visibility.status` `unavailable` and a message
- WHEN the Gateway service accounts table renders
- THEN every row SHALL be shown
- AND `openshell-user` rows SHALL show **Unavailable** in the **Workspaces** column
- AND an `openshell-admin` row SHALL still show **All workspaces**
- AND a warning titled **Workspace memberships can't be shown right now** SHALL show the server's message and a **Retry** action

#### Scenario: WEB-GLIS-18.04 -- Setup column opens setup instructions

- GIVEN a service account named `ci-pipeline`
- WHEN the user activates the **Setup** code icon
- THEN a modal SHALL open with setup instructions for `ci-pipeline`
- AND the tooltip SHALL read **Open setup instructions for ci-pipeline**

#### Scenario: WEB-GLIS-18.05 -- Bottom pagination is available

- GIVEN the service account list spans multiple pages
- WHEN the table renders
- THEN pagination controls SHALL appear at both the top and bottom

#### Scenario: WEB-GLIS-18.08 -- Rows show the default-workspace state

- GIVEN the service-account list contains `openshell-user` rows `ci-pipeline` with `default_workspace` `pending` and `workspaces` `[]`, `release-bot` with `ready` and `workspaces` `["default"]`, `scanner` with `failed` and `workspaces` `[]`, `nightly` without `default_workspace`, and an `openshell-admin` row
- WHEN the Gateway service accounts table renders for the first time
- THEN `ci-pipeline`'s **Workspaces** cell SHALL list `default` once, followed by an inline spinner whose accessible name says that HyperShell is adding `ci-pipeline` to the default workspace
- AND `release-bot`'s cell SHALL list only `default`, with no spinner and no status text
- AND `scanner`'s cell SHALL NOT list `default` and SHALL show no status text
- AND `nightly` SHALL show no spinner, and the `openshell-admin` row SHALL show **All workspaces**
- AND no toast SHALL be shown, because these are the first observations of the rows
- AND the table SHALL refetch the page every 3 seconds while `ci-pipeline` is `pending`

#### Scenario: WEB-GLIS-18.09 -- An observed ready membership shows one success toast

- GIVEN the table shows `ci-pipeline` with `default_workspace` `pending`
- WHEN a read returns `ci-pipeline` with `ready` and `workspaces` `["default"]`
- THEN the spinner SHALL be removed and the cell SHALL list only `default`
- AND one `success` toast SHALL name `ci-pipeline` and say that it was added to the default workspace, and SHALL close by itself after 3 seconds
- AND the table SHALL stop refetching when no row is `pending` or transitional

#### Scenario: WEB-GLIS-18.10 -- An observed failed membership shows one danger toast

- GIVEN the table shows `ci-pipeline` with `default_workspace` `pending`
- WHEN a read returns `ci-pipeline` with `failed`, a `message`, and `workspaces` `[]`
- THEN the cell SHALL NOT list `default`
- AND one `danger` toast SHALL name `ci-pipeline`, give the message as the reason, and say that HyperShell retries automatically, and SHALL close by itself after 5 seconds
- AND later reads that return `ci-pipeline` as `failed` SHALL show no further toast

#### Scenario: WEB-GLIS-18.11 -- A refresh or a return does not replay an outcome

- GIVEN the tab showed the `success` toast for `ci-pipeline`
- WHEN the user refreshes the browser, or opens another tab of the gateway and returns to **Gateway service accounts**
- THEN no toast SHALL be shown for `ci-pipeline`
- AND GIVEN instead that the user leaves the tab while `ci-pipeline` is `pending` and returns while it is still `pending`
- WHEN a later read returns `ci-pipeline` with `ready`
- THEN one `success` toast SHALL be shown

#### Scenario: WEB-GLIS-18.12 -- The setup modal and the table report one outcome

- GIVEN a user creates the `openshell-user` account `ci-pipeline` with the default-workspace checkbox checked, and creation answers with `default_workspace` `pending`
- WHEN the membership becomes `ready` while the setup modal is open
- THEN the setup modal SHALL state the ready result
- AND no toast SHALL be shown for `ci-pipeline`, either while the modal is open or after it closes
- AND GIVEN instead that the user closes the setup modal while its result is still pending
- WHEN the table then reads `ci-pipeline` with `failed`
- THEN one `danger` toast SHALL be shown for `ci-pipeline`

#### Scenario: WEB-GLIS-18.13 -- A role update to openshell-user follows the same behavior

- GIVEN `deploy-bot` has the `openshell-admin` role
- WHEN a user changes its role to `openshell-user` and the update answers with `default_workspace` `pending`
- THEN `deploy-bot`'s cell SHALL list `default` with the inline spinner
- AND when a later read returns `ready`, one `success` toast SHALL be shown for `deploy-bot`

#### Scenario: WEB-GLIS-18.14 -- A pending row shows default when workspace visibility is unavailable

- GIVEN the service-account list reports `workspace_visibility.status` `unavailable`, `ci-pipeline` is `pending`, and `release-bot` is `ready`
- WHEN the table renders
- THEN `ci-pipeline`'s cell SHALL list `default` with the inline spinner
- AND `release-bot`'s cell SHALL show **Unavailable**

---

### Requirement: WEB-GLIS-19 -- Service Account Setup Modal

The service-account create form SHALL show a checkbox labeled **Automatically add this service account to the default workspace** only when the selected role is `openshell-user`. The checkbox SHALL default to checked and helper copy SHALL explain that the default workspace is shared with other gateway users. When unchecked, the create request SHALL set `skip_default_workspace_bootstrap` to `true`. The checkbox SHALL be hidden for `openshell-admin`.

The Gateway service accounts setup modal SHALL use one concise warning for the one-time client secret. It SHALL present setup in a clear order:

1. **Save the client ID, client secret, and principal subject**
2. **Default workspace result** (when the account uses the `openshell-user` role)
3. **Request an access token**

The console SHALL use the same code icon and command-modal pattern as User access. It SHALL use the approved multiline `CommandBlock` treatment for workspace-access and access-token commands.

HyperShell adds a created `openshell-user` account to the default workspace after creation answers, and the service-account representation reports the state as `default_workspace` (`platform/default-workspace-membership-bootstrap.spec.md`, GTW-BOOT-04). The default-workspace result of the setup modal SHALL follow that state and SHALL NOT say that the account can use the default workspace before the state is `ready`:

| State | Result text |
|-------|-------------|
| `pending` | **Service account created. Adding it to the default workspace** and the shared-workspace note |
| `ready` | **Service account created. It can now use the default workspace.** and the shared-workspace note |
| `failed` | **Service account created. HyperShell couldn't add it to the default workspace yet. Reason: {reason}. HyperShell retries automatically.** The reason is the server's `default_workspace.message`, or the localized fallback |
| Opted out at creation | **Service account created without default-workspace access.** |
| Absent (not tracked) | **HyperShell does not track default-workspace access for this service account.** and the advanced-command note |

While the created account is `pending`, the setup modal SHALL read the account with the service-account get operation every 3 seconds and show the state it returns. It SHALL stop when the state is `ready` or `failed`, when a read fails, or when the modal closes. The one-time client secret SHALL stay in the creation result and SHALL NOT enter the read's cached data. The setup modal for an existing account SHALL show the result for the account's current state. These states have no approved mockup.

The setup modal SHALL keep the OpenShell workspace-member command in a secondary, collapsed advanced section and explain that the command is needed only when automatic membership was skipped or when adding the service account to another workspace.

A failed creation SHALL show the existing localized operation error and SHALL NOT present the service account as created or ready. Creation no longer fails because of the default workspace (GTW-BOOT-04), so the create form SHALL NOT show a default-workspace failure alert or offer a retry without the default workspace.

The console SHALL collapse **Request an access token** by default because it is an optional automation step. It SHALL explain that the JWT is a short-lived credential used by automation while the client secret remains protected in the caller's secret manager.

For an existing service account, the console SHALL show setup instructions without the one-time client secret. It SHALL show the secret only in the setup modal that appears immediately after account creation. The setup modal for an existing service account SHALL NOT show the **I saved the client secret** acknowledgement checkbox, and its primary action SHALL be **Close**, not **Finish setup**. That modal only presents setup information; it does not verify that the user saved the secret.

The setup modal that appears immediately after account creation hands over the client secret once and SHALL follow `patterns/one-time-secret.md` and the setup view rules of `platform/openshell-gateway-service-accounts.spec.md`: an acknowledgement checkbox that the user saved the client secret, a **Finish setup** action that is enabled only after that acknowledgement, and one leave confirmation that guards closing the modal, a tab change, an in-app route change, and browser navigation while the secret is unacknowledged.

#### Scenario: WEB-GLIS-19.01 -- Setup modal shows three sections

- GIVEN a user creates a service account with the `openshell-user` role
- WHEN the setup modal opens
- THEN it SHALL show sections for saving credentials, the default-workspace result, and requesting an access token
- AND the default-workspace result SHALL be visible because the role is `openshell-user`

#### Scenario: WEB-GLIS-19.02 -- Admin role skips workspace section

- GIVEN a user creates a service account with the `openshell-admin` role
- WHEN the setup modal opens
- THEN it SHALL show sections for saving credentials and requesting an access token
- AND the workspace section SHALL NOT be shown because `openshell-admin` bypasses workspace membership

#### Scenario: WEB-GLIS-19.03 -- Request access token is collapsed by default

- GIVEN the setup modal opens
- WHEN the user views the modal
- THEN **Request an access token** SHALL be collapsed
- AND it SHALL explain that the JWT is short-lived

#### Scenario: WEB-GLIS-19.04 -- Existing account hides client secret

- GIVEN a user opens setup instructions for an existing service account
- WHEN the modal renders
- THEN the client secret SHALL NOT be shown
- AND the modal SHALL show client ID, principal subject, workspace command (if applicable), and access token command

#### Scenario: WEB-GLIS-19.05 -- Fresh creation shows one-time secret

- GIVEN a user just created a service account
- WHEN the setup modal opens
- THEN the client secret SHALL be shown with a warning
- AND the warning SHALL explain it cannot be shown again

#### Scenario: WEB-GLIS-19.06 -- Modal uses Close instead of Finish setup

- GIVEN the setup modal renders for an existing service account
- WHEN the user inspects the actions
- THEN the primary action SHALL be **Close**, not **Finish setup**
- AND no acknowledgement checkbox SHALL be present

#### Scenario: WEB-GLIS-19.07 -- Workspace command defaults to default workspace

- GIVEN the setup modal shows a workspace membership command
- WHEN the command is rendered
- THEN it SHALL use `WORKSPACE_NAME=default` as the default

#### Scenario: WEB-GLIS-19.08 -- Service-account creation can opt out of the default workspace

- GIVEN a user creates a service account with the `openshell-user` role
- WHEN the user unchecks **Automatically add this service account to the default workspace**
- THEN the create request SHALL include `skip_default_workspace_bootstrap: true`
- AND a successful setup modal SHALL state **Service account created without default-workspace access.**

#### Scenario: WEB-GLIS-19.11 -- Setup result follows a pending membership until it is ready

- GIVEN a user creates an `openshell-user` service account with **Automatically add this service account to the default workspace** checked
- AND creation answers with `default_workspace.status` `pending`
- WHEN the setup modal opens
- THEN it SHALL state **Service account created. Adding it to the default workspace**
- AND it SHALL NOT say that the account can use the default workspace
- AND it SHALL read the account every 3 seconds
- AND when a read returns `ready` it SHALL state **Service account created. It can now use the default workspace.** and stop reading
- AND the one-time client secret SHALL still be shown and SHALL NOT be in cached query data

#### Scenario: WEB-GLIS-19.12 -- Failed membership shows the reason and the retry

- GIVEN a created `openshell-user` service account whose `default_workspace` is `failed` with the message `OpenShell is not reachable.`
- WHEN the setup modal shows the default-workspace result
- THEN it SHALL state **Service account created. HyperShell couldn't add it to the default workspace yet. Reason: OpenShell is not reachable. HyperShell retries automatically.**
- AND it SHALL NOT read the account again

#### Scenario: WEB-GLIS-19.13 -- Fresh creation guards the unacknowledged secret

- GIVEN the setup modal is open immediately after creating a service account, and the user has not acknowledged saving the client secret
- WHEN the user tries to close the modal, change the gateway detail tab, or follow an in-app link
- THEN the leave confirmation SHALL explain that the secret can't be shown again and that replacement is the only recovery path
- AND the leave confirmation SHALL use the destructive-action pattern with a warning icon beside the title and a `danger` **Leave setup** button
- AND when the user tries to reload or leave the page, the same guard SHALL make the browser ask for confirmation
- AND **Finish setup** SHALL stay disabled until the user checks the acknowledgement

---

### Requirement: WEB-GLIS-20 -- Dialog Treatments

The console SHALL confirm a destructive action with the destructive-action pattern (`patterns/destructive-action.md`): a warning icon beside the modal title, given by the shared `AlertModalHeader` with its warning variant, and a confirming button with the PatternFly `danger` variant. A destructive action deletes something, or removes access or credentials at once. Cancel SHALL be a link button and SHALL NOT use the danger treatment.

**Destructive actions** (warning icon beside the title, `danger` confirming button):

- **Delete gateway**
- **Revoke service account** (a gateway service account)
- **Delete service account** (a gateway service account)
- **Remove access** (user access, for a person or a platform service account). The subject loses access to the gateway at once (`web-console/gateway-access-management.spec.md`, WEB-ACC-06)
- **Leave setup** without saving a new service account's one-time client secret (`WEB-GLIS-19.13`)

**Change your own gateway role** SHALL use a confirming button with the ordinary PatternFly `primary` variant and no warning icon. The change may reduce the caller's own access at once, but it deletes nothing and another owner can reverse it (WEB-ACC-05).

The console SHALL block changing or removing the final owner before a confirmation modal is needed, with an explanatory disabled state. The **Edit service account** modal SHALL remove the distracting client-credential note, shorten the role-change alert, and add spacing between the alert and description field.

#### Scenario: WEB-GLIS-20.01 -- Delete gateway uses danger styling

- GIVEN a user opens the **Delete gateway** dialog
- WHEN the modal renders
- THEN the confirm button SHALL use danger styling
- AND a warning icon SHALL appear beside the modal title

#### Scenario: WEB-GLIS-20.02 -- Revoke service account uses danger styling

- GIVEN a user opens the **Revoke service account** dialog
- WHEN the modal renders
- THEN the confirm button SHALL use danger styling
- AND a warning icon SHALL appear in the title

#### Scenario: WEB-GLIS-20.03 -- Delete service account uses danger styling

- GIVEN a user opens the **Delete service account** dialog
- WHEN the modal renders
- THEN the confirm button SHALL use danger styling
- AND a warning icon SHALL appear in the title

#### Scenario: WEB-GLIS-20.04 -- Remove access uses danger styling and a warning icon

- GIVEN a user opens the **Remove access** dialog for a person or a platform service account
- WHEN the modal renders
- THEN the confirm button SHALL use the `danger` variant
- AND a warning icon SHALL appear beside the modal title

#### Scenario: WEB-GLIS-20.05 -- Change your own gateway role uses a primary button without a warning icon

- GIVEN an owner changes their own gateway role and a confirmation modal appears
- WHEN the modal renders
- THEN the confirm button SHALL use the ordinary `primary` variant
- AND the confirm button SHALL NOT use the `danger` variant
- AND no warning icon SHALL appear

#### Scenario: WEB-GLIS-20.06 -- Final owner controls are disabled

- GIVEN a gateway has exactly one owner
- WHEN the owner views their own access row
- THEN the role control and Remove access action SHALL be disabled
- AND an accessible explanation SHALL state that a gateway must keep at least one owner

---

### Requirement: WEB-GLIS-21 -- Tab Loading and Refresh

Tab panels SHALL mount on entry and unmount on exit. **Services**, **User access**, **Gateway service accounts**, and **CI trusts** SHALL fetch only while their tab is active. Each list query SHALL have a 5-second stale time. Returning to a tab SHALL show cached data and refetch automatically only if the cache is stale.

Each tab's refresh button SHALL scope its refresh to that tab's query:

- **Details** and **Connection**: Gateway details
- **Services**: the gateway's service inventory (WEB-GLIS-33)
- **User access**: access list
- **Gateway service accounts**: gateway service account list
- **CI trusts**: CI trust list and CI trust options (WEB-CIT-01)

The console SHALL keep the user informed with the dashboard-style last-refreshed treatment where the page already supports it.

#### Scenario: WEB-GLIS-21.01 -- Tabs mount on entry

- GIVEN a user opens the Gateway service accounts tab for the first time
- WHEN the tab activates
- THEN the tab panel SHALL mount
- AND the service-account query SHALL be initiated

#### Scenario: WEB-GLIS-21.02 -- Tabs unmount on exit

- GIVEN a user is viewing the User access tab
- WHEN the user switches to the Details tab
- THEN the User access tab panel SHALL unmount

#### Scenario: WEB-GLIS-21.03 -- Refresh button is scoped

- GIVEN a user is viewing the Gateway service accounts tab
- WHEN the user activates the refresh button
- THEN only the service-account query SHALL be refetched
- AND the gateway details query SHALL NOT be refetched

#### Scenario: WEB-GLIS-21.04 -- Stale cache triggers refetch

- GIVEN a user viewed the User access tab 10 seconds ago
- WHEN the user returns to the tab
- THEN cached data SHALL be shown immediately
- AND a background refetch SHALL occur because the cache is stale

---

### Requirement: WEB-GLIS-22 -- Hexagonal Boundary and Domain Probes

All gateway list and detail workflows SHALL be expressed as application-owned operations on the existing gateway ports (`GatewayControlPlane` driven port and `GatewayOperations` driving port), named in domain language. React, TanStack Query, the generated SDK, and the BFF SHALL remain outside the application core (`standards/ui/hexagonal-architecture.spec.md`).

Every operation SHALL route through the shared use-case executor so that each invocation emits exactly one started probe and one terminal probe (succeeded, failed, cancelled, denied, or conflicted), and dependency attempts emit their own, through the existing fan-out probe port. New `action` values SHALL be added to the gateway action catalog and kept in agreement with the probe schema. No `console.*` or vendor telemetry SHALL appear in production code (`standards/ui/domain-observability.spec.md`). Correlation and trace context SHALL propagate through the invocation context on every call.

The API adapter SHALL map the gateway endpoints to domain types, mapping transport errors to typed operation errors (including `403` -> denied and `409` -> conflicted).

#### Scenario: WEB-GLIS-22.01 -- Gateway operations emit started and terminal probes

- WHEN a gateway list query runs and succeeds
- THEN exactly one started probe and one terminal `succeeded` probe SHALL be published
- AND no raw console or vendor telemetry SHALL be emitted

#### Scenario: WEB-GLIS-22.02 -- Operations use domain language

- GIVEN the gateway list and detail workflows
- WHEN the application is inspected
- THEN operations SHALL be named in domain language (e.g., `listGateways`, `getGatewayDetails`, `copyGatewayEndpoint`)
- AND React, TanStack Query, and SDK SHALL remain outside the application core

---

### Requirement: WEB-GLIS-23 -- Server-State Freshness and Localization

The gateway list and detail queries SHALL load through TanStack Query keyed by gateway id and active parameters (search, role, pagination, tab), with cancellation via request signals. Mutations SHALL invalidate affected queries on success so tables reflect server state. Queries SHALL only run while their tab or page is active.

All user-visible strings (tab labels, column headers, filter labels, button text, alert and toast titles and messages, accessible names such as the default-workspace spinner's, confirmations, and error/empty/no-results states) SHALL be defined with `defineMessages` and extracted into the web-console locale catalog. User-supplied display names used as fallbacks SHALL be passed through localized presentation helpers, not concatenated into English strings.

#### Scenario: WEB-GLIS-23.01 -- Mutations refresh affected queries

- GIVEN the gateway list is displayed
- WHEN a gateway is created or deleted
- THEN the gateway list query SHALL be invalidated
- AND the table SHALL reflect the change

#### Scenario: WEB-GLIS-23.02 -- Queries are keyed by active parameters

- GIVEN the gateway list is filtered by search term `team` on page 2
- WHEN the query key is inspected
- THEN it SHALL include the search term and page number

#### Scenario: WEB-GLIS-23.03 -- All strings are localized

- GIVEN the gateway list and detail pages render
- WHEN the code is inspected
- THEN all user-visible strings SHALL be defined with `defineMessages`
- AND no hard-coded English strings SHALL be concatenated with user data

---

### Requirement: WEB-GLIS-24 -- Polling Behavior

Gateway detail polling SHALL run conditionally: it SHALL run while the Gateway still needs status updates and stop when that is no longer the case. Polling SHALL be disabled when the browser tab is in the background.

The console SHOULD increase the status poll interval to 15-30 seconds, or replace full-record polling with a lightweight status endpoint or server-sent events. The console SHALL keep background-tab pausing. It SHALL NOT refresh every detail tab on a header or gateway status poll. Each tab SHALL refresh only its own query.

#### Scenario: WEB-GLIS-24.01 -- Polling stops when gateway is stable

- GIVEN a gateway is successfully provisioned and healthy
- WHEN polling is evaluated
- THEN status polling SHALL stop

#### Scenario: WEB-GLIS-24.02 -- Polling is disabled in background tabs

- GIVEN the browser tab is in the background
- WHEN polling is evaluated
- THEN no polling requests SHALL be issued

#### Scenario: WEB-GLIS-24.03 -- Status poll does not refresh all tabs

- GIVEN the Details tab is active
- WHEN a status poll completes
- THEN only the Details tab query SHALL be refreshed
- AND the User access and Gateway service accounts queries SHALL NOT be refetched

---

### Requirement: WEB-GLIS-25 -- Verification

The gateway management UI package SHALL include unit/component tests (running the use cases against in-memory/fake adapters) covering:

- Application shell navigation rendering and active state
- Gateway list table column order, sorting, pagination, and state persistence
- The **Services** sort of WEB-GLIS-02: both directions, multi-digit counts, equal counts across pages, unavailable and permission-hidden counts last, the column kept while it is the sort, URL restoration, the recoverable error when the API rejects the sort, and the keyboard operation and assistive-technology sort state of the header
- Cluster type display and data derivation
- Copy actions for gateway endpoint and CLI connection command
- Gateway detail tab structure and default tab
- Provisioning timeline visibility rules
- Overview card field rendering and optional fields
- Connection tab accordion, customizable commands, and copy-all action
- The shared command block of WEB-GLIS-29: copy success, copy failure, clipboard unavailable, and preserved command text and highlighting; and its use by the workspace access command, the service-account setup commands, and the Policies tab fitting command
- User access tab availability during provisioning, filter and action separation, and workspace command modal
- Gateway service accounts tab availability during provisioning, expandable rows, and setup modal
- The Gateway service accounts naming of WEB-GLIS-28 in the tab label, heading, create action and dialog, intro link, and state messages
- The "Service account" marker on **Created by** in the gateway list and the Overview card, and its absence for a human creator
- Attention alerts and role-aware sandbox links
- Gateway service account **Workspaces** column rendering and the default-workspace opt-out checkbox
- The default-workspace membership of WEB-GLIS-18: the `default` name and accessible inline spinner of a `pending` row (also when workspace visibility is `unavailable`), only the server-reported names for `ready` and `failed` rows, no `default` added to a `failed` row, no spinner or toast for `openshell-admin`, opted-out, and untracked rows, the `success` and `danger` toasts shown once per observed change with their variants, close buttons, and timeouts, no toast after a refresh or a remount, leaving and returning while a row stays `pending`, a new `pending` state that re-arms the toast, no second notification for a created account whose outcome the setup modal showed, a role update to `openshell-user`, and the 3-second refresh that stops when no row is `pending` or transitional
- Dialog treatments (WEB-GLIS-20): the warning icon and `danger` confirming button of each destructive action, including Leave setup, and the `primary` button without a warning icon of Change your own gateway role
- The bulk Delete action shown only while a gateway is selected (WEB-UIEX-08)
- The gateway list and gateway detail URL state (WEB-GLIS-06, WEB-GLIS-34): defaults, invalid and over-long values, prefixes, and history entries
- Gateway list and detail load states (WEB-GLIS-30): loading, recoverable error, Retry, retry in progress, retry success, retry failure, denied, not found, and the detail back link
- The detail header purpose line, and each tab's heading block in its loading and load error states (WEB-GLIS-07)
- Initial-empty and filtered-empty table states with the permission-dependent empty-state actions (WEB-GLIS-31)
- The gateway delete result toast and its asynchronous-teardown body (WEB-GLIS-32)
- Tab loading, refresh scoping, and stale cache behavior
- Probe emission (one started + one terminal per operation)

The production API adapter SHALL have contract tests mapping the gateway endpoints and their error codes to domain types. Storybook/fixtures SHALL include gateway list and detail examples with all states (provisioning, running, degraded, attention), a gateway created by a platform service account in both the gateway list and the Details tab, and Gateway service accounts tab stories for a `pending` row with the inline spinner, the `success` toast, and the `danger` toast (WEB-GLIS-18). The production Storybook stories SHALL also cover every page-level state (`patterns/foundations/state-coverage.md`): for the gateway list, Loading, Recoverable error, Denied (WEB-GLIS-30), and Empty (WEB-GLIS-31); for the gateway detail, Loading, Recoverable error, Denied, and Not found (WEB-GLIS-30). The `Production/Gateways/Gateway detail` stories SHALL also have a Loading story and a Load error story for every tab of WEB-GLIS-07 (`patterns/detail-tab-section.md`, Required states). The **Details** and **Connection** tabs show the gateway record, so their Loading and Load error stories are the page-level Loading and Recoverable error stories; every other tab SHALL have its own Loading and Load error stories, with the load error showing the tab's heading block and its **Retry** action.

The production pages SHALL keep their established icon choices, descriptions, card hierarchy, spacing, responsive stacking, and PatternFly dark-mode chart text treatment. Changing them is a spec change.

#### Scenario: WEB-GLIS-25.01 -- CI exercises gateway list table state

- WHEN the UI test suite runs
- THEN it SHALL assert column order, sorting, pagination, and URL state persistence

#### Scenario: WEB-GLIS-25.02 -- CI exercises provisioning timeline visibility

- WHEN the UI test suite runs
- THEN it SHALL assert that fresh creation lands on Connection with timeline
- AND later entry to a running gateway lands on Details without timeline
- AND a timeline shown during a visit remains visible after provisioning
  succeeds during that same visit

#### Scenario: WEB-GLIS-25.03 -- CI exercises service account setup modal

- WHEN the UI test suite runs
- THEN it SHALL assert that fresh creation shows the client secret
- AND existing account setup hides the client secret
- AND `openshell-user` shows the default-workspace result and collapsed advanced workspace command while `openshell-admin` does not
- AND unchecking the default-workspace checkbox sends `skip_default_workspace_bootstrap: true`

#### Scenario: WEB-GLIS-25.04 -- CI exercises dialog treatments

- WHEN the UI test suite runs
- THEN it SHALL assert that Delete gateway, Revoke service account, Delete service account, and Remove access use a `danger` confirming button with a warning icon
- AND Change your own gateway role uses a `primary` confirming button without a warning icon

#### Scenario: WEB-GLIS-25.06 -- Every detail tab has loading and load error stories

- GIVEN the `Production/Gateways/Gateway detail` stories
- WHEN a reviewer opens them
- THEN the **Services**, **User access**, **Gateway service accounts**, **Policies**, and **CI trusts** tabs SHALL each have a Loading story and a Load error story
- AND the **Details** and **Connection** tabs SHALL be covered by the page-level Loading and Recoverable error stories

---

### Requirement: WEB-GLIS-26 -- Read-Only Policies Tab

The gateway detail page SHALL add a **Policies** tab, after **Gateway service accounts**
in the tab order defined in WEB-GLIS-07, readable at every access level (owner, admin, viewer). It SHALL be
read-only: a gateway user never authors, edits, or changes the mode of a policy
(policy authoring lives in the admin console, WEB-PADM). The tab SHALL read `GET
/gateways/{id}/effective_policies` (PLAT-PGP-19) and SHALL present, from that response:

- **Sandbox limits on this gateway**: the fleet defaults and the recognized bounds
  from every applicable policy, each bound attributed to its policy and marked
  **Enforced** or **Audit only** (PLAT-PGP-17);
- **Additional rules**: policies the renderer cannot summarize, shown with their
  `userMessage` and Cedar source;
- a copyable `openshell sandbox create` command that fits the limits (using the fleet
  defaults, not hard-coded values), shown in the shared command block (WEB-GLIS-29);
- a policy list with a detail drawer (message, documentation link, rendered rules, and
  why the policy is enforced or audit-only);
- **audit findings** for this gateway, with a "My operations / All operations" filter
  and an outcome filter.

Because the endpoint masks policy targets and exclusions from gateway users
(SEC-RBAC-31), the tab SHALL NOT display any other gateway's identity. The tab SHALL
NOT list built-in policies (`builtIn: true`, for example the e2e enforcement canary
of PLAT-PGP-20): they only exercise the release gate on sandboxes they name, so they
are not restrictions gateway users need to plan around. The platform policy admin
panel still lists them. Fleet default values SHALL appear in the limits table's
Default column without a per-value source label, because the column header names
their source. Cedar source SHALL render with the shared Cedar syntax highlighting
(WEB-PADM-05). The tab SHALL keep its heading block in every state (WEB-GLIS-07). The **Sandbox limits on this gateway** table and the policy list are small, fixed, read-only tables with no sorting, filtering, or pagination, so they SHALL use a plain PatternFly `Table`, not `ResourceTable` (`patterns/collection-table.md`, When not to use). The tab SHALL
follow the detail page's hexagonal boundary and domain probes (WEB-GLIS-22),
server-state freshness and localization (WEB-GLIS-23), and per-tab polling and refresh
(WEB-GLIS-21, WEB-GLIS-24). The Connection tab's guided `openshell sandbox create`
command (WEB-GLIS-11) SHALL use the fleet defaults in place of hard-coded
`--cpu`/`--memory` values. The design reference for the tab is the mockup
`specs/web-console/mockups/gateways/gateway-policies-tab.tsx` (stories
`PoliciesAuditOnly`, `PoliciesEnforced`, and `PolicyDetailsDrawer` of
`Mockups/Gateways/Gateway detail`); it is design intent, not a contract.

#### Scenario: WEB-GLIS-26.01 -- Viewer Sees Limits, Rules, and Findings Without Targets

- GIVEN a `gateway:viewer` opens the Policies tab
- WHEN the tab loads `GET /gateways/{id}/effective_policies`
- THEN it SHALL show the fleet defaults, the attributed Enforced and Audit-only bounds, the additional-rules list, and this gateway's findings
- AND it SHALL NOT show any policy's target or exclude set or any other gateway's identity

#### Scenario: WEB-GLIS-26.02 -- Copyable Command Uses Fleet Defaults

- GIVEN the Policies tab and the Connection tab for a gateway with fleet defaults in effect
- WHEN each renders its `openshell sandbox create` command
- THEN the command SHALL use the fleet default resource values, not hard-coded `--cpu 500m --memory 512Mi`

#### Scenario: WEB-GLIS-26.03 -- Findings Filter by Scope and Outcome

- GIVEN the Policies tab with audit findings for this gateway
- WHEN the user switches "My operations / All operations" and the outcome filter
- THEN the findings list SHALL update to match the selected scope and outcome

#### Scenario: WEB-GLIS-26.04 -- Built-in Policies Are Hidden

- GIVEN the effective policies for a gateway include the built-in `e2e-enforcement-canary` policy and a custom platform policy
- WHEN a gateway user opens the Policies tab
- THEN the limits table, additional rules, and policy list SHALL show the custom policy
- AND they SHALL NOT show the built-in policy

---

### Requirement: WEB-GLIS-27 -- Gateway Service Accounts Tab Without a Gateway Role

The service-account API answers `404` both when the gateway does not exist and when the caller holds no gateway role on it. A `platform:admin` without a gateway-scoped binding is in the second case: it can open the gateway and its User access tab, but it cannot list service accounts (`platform/openshell-gateway-service-accounts.spec.md`, Authorization Model).

When the gateway service account list returns `404`, the console SHALL check whether the signed-in user appears in the gateway's access list (`GET /gateways/{id}/access`, searched by the user's username). When the access list loads and does not include the user, the console SHALL show an inline info alert. The alert SHALL say that the user does not have access to the gateway's gateway service accounts, name the gateway roles that grant it, note that platform administrators also need a gateway role, and point to the User access tab. It SHALL NOT show the generic load error.

When the user appears in the access list, when the access check itself fails, or when the console has no signed-in username, the console SHALL keep the generic service-account load error with its retry action.

#### Scenario: WEB-GLIS-27.01 -- Caller without a gateway role sees an access explanation

- GIVEN a `platform:admin` with no binding on gw-1
- WHEN they open the Gateway service accounts tab and the list returns `404`
- AND the access list for gw-1 does not include them
- THEN the console SHALL show an info alert explaining that gateway service accounts require a gateway role
- AND it SHALL NOT show the generic load error

#### Scenario: WEB-GLIS-27.02 -- Caller with a gateway role keeps the load error

- GIVEN a user who holds a role on gw-1
- WHEN the service-account list returns `404`
- THEN the console SHALL show the generic gateway service account load error with a retry action

#### Scenario: WEB-GLIS-27.03 -- Failed access check keeps the load error

- GIVEN the service-account list returns `404`
- WHEN the access-list check fails or no signed-in username is available
- THEN the console SHALL show the generic gateway service account load error with a retry action

---

### Requirement: WEB-GLIS-28 -- Gateway Service Accounts Naming

The gateway detail tab for OpenShellGatewayServiceAccounts SHALL be named **Gateway service accounts**, so that people can tell these accounts from platform service accounts (`web-console/platform-service-accounts.spec.md`, Terminology). The tab label, the tab heading, the create action, and the create dialog title SHALL use that name; the create action and dialog title SHALL read **Create gateway service account**. The tab's URL value (`?tab=service-accounts`) SHALL stay unchanged, so existing links and bookmarks keep working.

Every message on the tab that names the kind of account SHALL call it a gateway service account: the refresh control's accessible name, the table's accessible name, the provisioning alert (WEB-GLIS-17), the empty state, the no-matches state, the load error, the no-access alert (WEB-GLIS-27), the create-denied message, the note that the list contains only the gateway service accounts the caller created, and the expiring alerts and their action (WEB-GLIS-14). Messages that name one account (for example the setup modal title, Revoke service account, and Delete service account) MAY keep their current wording, because the account name and the tab give the context.

The tab intro SHALL say that gateway service accounts are for automation on this gateway and that each one exchanges client credentials for short-lived tokens that work only with this gateway. It SHALL then say that automation that spans gateways uses a platform service account that is granted access on the User access tab. The words "platform service account" SHALL be a link to `/platform-service-accounts` (WEB-PSA-02). The link SHALL be shown to every user who can see the tab; a user without `gateway:creator` or `platform:admin` who follows it reaches the No role state of the WEB-PSA-01 route permission gate, which explains who can use platform service accounts.

#### Scenario: WEB-GLIS-28.01 -- Tab, heading, and create action use the gateway service account name

- GIVEN a gateway owner opens a running gateway
- WHEN the gateway detail tabs render and the owner opens the Gateway service accounts tab
- THEN the tab label and heading SHALL read **Gateway service accounts**
- AND the create action and the create dialog title SHALL read **Create gateway service account**

#### Scenario: WEB-GLIS-28.02 -- Intro points to platform service accounts

- GIVEN the Gateway service accounts tab renders
- WHEN the user reads the intro
- THEN it SHALL say that these accounts work only with this gateway
- AND it SHALL say that automation that spans gateways uses a platform service account granted access on the User access tab
- AND "platform service account" SHALL link to `/platform-service-accounts`

#### Scenario: WEB-GLIS-28.03 -- State messages use the gateway service account name

- GIVEN a running gateway with no gateway service accounts
- WHEN the Gateway service accounts tab renders
- THEN the empty state SHALL name gateway service accounts
- AND when the list fails to load, the load error SHALL name gateway service accounts

#### Scenario: WEB-GLIS-28.04 -- Existing tab links keep working

- GIVEN a bookmark to `/gateways/gw-1?tab=service-accounts`
- WHEN the user opens it
- THEN the Gateway service accounts tab SHALL be selected

---

### Requirement: WEB-GLIS-29 -- Copyable Commands Use the Shared Command Block

Every copyable command that the gateway management UI package shows SHALL use the package's shared `CommandBlock` (`patterns/command-output.md`). This covers the gateway connection command modal (WEB-GLIS-05), each Connection tab step (WEB-GLIS-11), the user workspace command (WEB-GLIS-16, WEB-ACC-02), the gateway service account setup commands (WEB-GLIS-19), and the Policies tab fitting sandbox command (WEB-GLIS-26). The package SHALL NOT define a second command component, and SHALL NOT show a command in PatternFly `ClipboardCopy`. Host surfaces that reuse `CommandBlock`, such as the docs pages and the platform service account dialogs, get the same behavior.

`CommandBlock` SHALL follow the `command-output` state contract:

- It SHALL show the command with shell syntax highlighting. Until the highlighting is ready, it SHALL show the same command as plain text. Both forms SHALL contain the same characters and line breaks.
- Its highlighting colors SHALL be PatternFly palette tokens (`--pf-t--color--*`), with one light-theme and one dark-theme token for each highlighter color, each chosen to meet AA contrast on the code block background of its theme. The stylesheet SHALL contain no hex color (RD-013).
- Its copy action SHALL copy exactly the command that is shown, with any edited value slots resolved.
- **Copy success:** the copy action SHALL show visible success feedback, and a polite live region SHALL announce it. The feedback SHALL clear by itself.
- **Copy failure:** when the clipboard write fails, an inline danger alert SHALL appear below the command and a live region SHALL announce it. The alert SHALL say that the copy failed and tell the user to select and copy the command manually or to try again. The command SHALL stay visible and selectable. The alert SHALL stay until the next copy attempt. A copy that does not succeed SHALL NOT show success feedback.
- **Clipboard unavailable:** when the browser offers no clipboard API, a copy attempt SHALL show the copy failure state. There is no separate visible state.

The copy action's accessible name SHALL name what it copies and the object it applies to:

| Command | Accessible name names |
|---------|-----------------------|
| Gateway connection command | The gateway (WEB-GLIS-05) |
| Connection tab step command | The step |
| User workspace command | The workspace access command |
| Service-account setup command | The command it copies (workspace access, OpenShell setup, or access token exchange) |
| Policies tab fitting sandbox command | The fitting sandbox command and the gateway |

When a command cannot be built, for example a setup command whose connection values are missing, the surface SHALL keep its existing warning alert in place of the command block and SHALL NOT show an incomplete command.

Copyable values that are not commands, such as the gateway endpoint (WEB-GLIS-05), a client ID, or a principal subject, are identifier copy, not command output, and MAY keep their existing copy controls. A read-only PatternFly `ClipboardCopy` used for such a value SHALL have a localized accessible name for its copy control and for its text that names the value and, when the same view can show that value for more than one object, the object it belongs to.

#### Scenario: WEB-GLIS-29.01 -- Copy success is shown and announced

- GIVEN the connection command modal for `payments-gateway` is open
- WHEN the user activates the copy action and the clipboard write succeeds
- THEN the clipboard SHALL hold exactly the shown command
- AND the copy action SHALL show success feedback
- AND a polite live region SHALL announce the success

#### Scenario: WEB-GLIS-29.02 -- Copy failure stays visible until the next attempt

- GIVEN a command block whose clipboard write is refused
- WHEN the user activates the copy action
- THEN an inline danger alert SHALL say that the copy failed and tell the user to copy the command manually or try again
- AND a live region SHALL announce the failure
- AND the copy action SHALL NOT show success feedback
- AND the command SHALL stay visible and selectable
- AND when a later copy attempt succeeds, the alert SHALL be removed

#### Scenario: WEB-GLIS-29.03 -- Clipboard unavailable shows the copy failure state

- GIVEN a browser context with no clipboard API
- WHEN the user activates a command block's copy action
- THEN the command block SHALL show the same inline danger alert as a copy failure
- AND it SHALL NOT show success feedback

#### Scenario: WEB-GLIS-29.04 -- Highlighting keeps the command text

- GIVEN a multi-line gateway service account setup command
- WHEN the command block renders before and after the highlighting is ready
- THEN both forms SHALL show the same characters and line breaks
- AND the copy action SHALL copy that same text

#### Scenario: WEB-GLIS-29.05 -- Workspace access command reports failures

- GIVEN the **Add workspace access** modal for a user row is open
- WHEN the user activates the copy action and the clipboard write is refused
- THEN the command SHALL be shown in the shared command block
- AND the copy action SHALL keep its workspace access command accessible name
- AND the command block SHALL show the copy failure state, not success feedback

#### Scenario: WEB-GLIS-29.06 -- Service-account setup commands use the shared command block

- GIVEN the setup modal of an `openshell-user` gateway service account is open
- WHEN the workspace access, OpenShell setup, and access token exchange commands render
- THEN each SHALL be shown in the shared command block with shell highlighting
- AND each copy action SHALL keep its accessible name that names the command

#### Scenario: WEB-GLIS-29.07 -- Policies tab fitting command names the gateway

- GIVEN the Policies tab for `payments-gateway`
- WHEN the fitting sandbox command renders
- THEN it SHALL be shown in the shared command block, not in PatternFly `ClipboardCopy`
- AND its copy action's accessible name SHALL name the fitting sandbox command and `payments-gateway`
---

### Requirement: WEB-GLIS-30 -- Gateway List and Detail Load States

The gateway list page and the gateway detail page SHALL follow `patterns/error-recovery.md` when the gateway list or the gateway record is not available. Both pages SHALL share one load-state component. The component SHALL choose its state from the typed `GatewayOperationError.kind` that the adapter maps (WEB-GLIS-22), never from the transport status or the error text. The states are:

| State | When | Presentation |
| --- | --- | --- |
| Loading | The first request for the list or record has not settled | A centered spinner with a localized accessible label |
| Recoverable error | The request failed with a kind other than `denied` and `not-found`. On the list page, `not-found` is also recoverable | An inline danger alert with a **Retry** action |
| Denied | The request failed with kind `denied` (`403`) | An inline danger alert with no retry |
| Not found | Detail page only: the request failed with kind `not-found` (`404`), or it succeeded without a gateway | An inline danger alert with no retry |

The approved copy for these states is:

| Page | State | Title | Body |
| --- | --- | --- | --- |
| List | Recoverable error | Couldn't load gateways | The gateways couldn't be loaded. Try again. |
| Detail | Recoverable error | Couldn't load the gateway | The gateway couldn't be loaded. Try again. |
| List | Denied | You can't view gateways | You do not have permission to do this. Ask a platform admin for help. |
| Detail | Denied | You can't view this gateway | You do not have permission to do this. Ask a platform admin for help. |
| Detail | Not found | Gateway not found | The gateway may have been deleted, or you may no longer have access to it. |

The **Retry** action SHALL call the failed query's `refetch`. While the refetch is in flight, Retry SHALL be disabled and SHALL show progress. When the refetch succeeds, the page SHALL render its loaded content. When it fails, the page SHALL stay in the state that the new failure selects. Denied and not found SHALL NOT be treated as recoverable load failures and SHALL NOT offer Retry, because repeating the request cannot change the result (`patterns/error-recovery.md`, distinguish temporary failure from permanent denial).

The load state SHALL replace only the region that could not load:

- On the list page, the page heading, its description, and the primary **Provision gateway** action SHALL stay visible in every load state. The alert SHALL take the place of the table.
- On the detail page, a **Go to gateways** link to `/gateways` SHALL be shown with the alert in the recoverable error, denied, and not found states, so the user can leave the state. The gateway name is unknown in these states, so the page SHALL NOT show a gateway heading, tabs, or gateway actions.

The alert SHALL use the alert role, and focus SHALL NOT move to it (`patterns/error-recovery.md`, Accessibility).

#### Scenario: WEB-GLIS-30.01 -- List load failure keeps the page header

- GIVEN the gateway list request fails with kind `unavailable`
- WHEN the gateway list page renders
- THEN the page heading and the **Provision gateway** action SHALL be visible
- AND an inline danger alert titled "Couldn't load gateways" SHALL take the place of the table
- AND the alert SHALL offer an enabled **Retry** action

#### Scenario: WEB-GLIS-30.02 -- Retry in progress, then success

- GIVEN the gateway list page shows the recoverable error
- WHEN the user activates **Retry**
- THEN the gateway list query SHALL be refetched
- AND **Retry** SHALL be disabled and show progress until the refetch settles
- AND when the refetch succeeds, the gateway table SHALL replace the alert

#### Scenario: WEB-GLIS-30.03 -- Retry failure stays in the error state

- GIVEN the gateway list page shows the recoverable error
- WHEN the user activates **Retry** and the refetch fails with kind `unavailable` again
- THEN the recoverable error alert SHALL stay visible with an enabled **Retry** action

#### Scenario: WEB-GLIS-30.04 -- Denied list has no retry

- GIVEN the gateway list request fails with kind `denied`
- WHEN the gateway list page renders
- THEN an inline danger alert titled "You can't view gateways" SHALL be shown
- AND no **Retry** action SHALL be offered

#### Scenario: WEB-GLIS-30.05 -- Detail load failure offers retry and a way back

- GIVEN the gateway record request for `gw-1` fails with kind `unknown`
- WHEN the gateway detail page renders
- THEN an inline danger alert titled "Couldn't load the gateway" SHALL be shown with an enabled **Retry** action
- AND a **Go to gateways** link to `/gateways` SHALL be shown

#### Scenario: WEB-GLIS-30.06 -- Detail distinguishes denied from not found

- GIVEN the gateway record request for `gw-1` fails with kind `denied`
- WHEN the gateway detail page renders
- THEN an inline danger alert titled "You can't view this gateway" SHALL be shown with no **Retry** action

- GIVEN the gateway record request for `gw-2` fails with kind `not-found`
- WHEN the gateway detail page renders
- THEN an inline danger alert titled "Gateway not found" SHALL be shown with no **Retry** action
- AND in both cases a **Go to gateways** link to `/gateways` SHALL be shown

#### Scenario: WEB-GLIS-30.07 -- Loading shows a labelled spinner

- GIVEN the first gateway list request has not settled
- WHEN the gateway list page renders
- THEN a spinner with a localized accessible label SHALL be shown in place of the table
- AND the page heading and the **Provision gateway** action SHALL be visible

#### Scenario: WEB-GLIS-30.08 -- Every load state has a story

- GIVEN the production gateway list and gateway detail Storybook stories
- WHEN a reviewer opens them
- THEN the gateway list SHALL have Loading, Recoverable error, Denied, and Empty stories
- AND the gateway detail SHALL have Loading, Recoverable error, Denied, and Not found stories

---

### Requirement: WEB-GLIS-31 -- Gateway Collection Empty States

The shared gateway resource table SHALL follow `patterns/empty-state.md`. It SHALL accept an optional empty-state action and SHALL render it only in the initial empty state: no rows, and no search or filter applied. The filtered empty state (no rows match the applied search or filters) SHALL show only the clear-filters action. The empty-state action SHALL be in addition to the table's toolbar primary action, not a replacement for it.

An empty-state action SHALL be shown only when the user can perform it (`patterns/empty-state.md`, Do and Don't). The tables in this package use it as follows:

| Table | Empty-state action | Shown when |
| --- | --- | --- |
| Gateway list | **Provision gateway**, the same link as the toolbar action, to `/gateways/new` | Always, as the toolbar action is |
| User access (WEB-GLIS-16) | **Grant access**, which opens the Grant access dialog | The access capabilities report `canManageAccess` |
| Gateway service accounts (WEB-GLIS-28) | **Create gateway service account**, which opens the create dialog | The service-account capabilities report `canCreate` and the toolbar create action is enabled (WEB-GLIS-17) |

Each table keeps its existing empty-state title and explanation. The gateway list's explanation says that provisioned gateways appear there.

When the user cannot perform the action, the initial empty state SHALL show its explanation with no action. The toolbar keeps its own treatment: a create action the user cannot use stays disabled with its explanation (`platform/openshell-gateway-service-accounts.spec.md`, OSG-SACC-11).

#### Scenario: WEB-GLIS-31.01 -- Empty gateway list offers to provision

- GIVEN a user with no gateways opens the gateway list with no search applied
- WHEN the table renders
- THEN the empty state SHALL explain that provisioned gateways appear there
- AND it SHALL offer a **Provision gateway** primary action that goes to `/gateways/new`
- AND the toolbar **Provision gateway** action SHALL still be visible

#### Scenario: WEB-GLIS-31.02 -- Filtered empty result offers only clear filters

- GIVEN the gateway list has gateways but none match the search `zzz`
- WHEN the table renders
- THEN the empty state SHALL say that no gateways match
- AND it SHALL offer a clear-filters action
- AND it SHALL NOT offer the **Provision gateway** empty-state action

#### Scenario: WEB-GLIS-31.03 -- Access empty state follows the manage capability

- GIVEN the User access list of `gw-1` is empty with no filter applied
- WHEN a user whose capabilities report `canManageAccess` views the tab
- THEN the empty state SHALL offer **Grant access**

- GIVEN the same empty list
- WHEN a user without `canManageAccess` views the tab
- THEN the empty state SHALL show its explanation with no action

#### Scenario: WEB-GLIS-31.04 -- Service account empty state follows the create capability

- GIVEN the Gateway service accounts list of a running gateway is empty with no filter applied
- WHEN a user whose capabilities report `canCreate` views the tab
- THEN the empty state SHALL offer **Create gateway service account**

- GIVEN the same empty list
- WHEN a user whose capabilities do not report `canCreate` views the tab
- THEN the empty state SHALL show its explanation with no action
- AND the toolbar create action SHALL stay disabled with its explanation

---

### Requirement: WEB-GLIS-32 -- Gateway Delete Result

A successful single-gateway delete SHALL be reported with the operation-result toast (`patterns/operation-result.md`). Gateway deletion is accepted at once and its teardown runs in the background (`platform/gateway-deletion-finalization.spec.md`), so the toast SHALL report an accepted asynchronous delete, not finished cleanup:

- **Title**: Gateway {name} deleted
- **Body**: The gateway is being removed from the platform. Its workload, database, and routing are being torn down in the background.

The toast SHALL name the gateway by the name the user confirmed. It SHALL be in a live alert group, SHALL NOT take focus, SHALL have a named close action, and SHALL close automatically after its timeout. A delete started from the detail page SHALL go to the gateway list and show the toast there. After the toast is closed, by the user or by its timeout, the console SHALL clear the delete result from the navigation state, so that browser history does not show it again.

The bulk-delete result banner (partial failure) is a separate pattern and is unchanged.

#### Scenario: WEB-GLIS-32.01 -- Delete toast says that teardown continues

- GIVEN a user deletes `gw-alpha` from the gateway list and the API accepts the delete
- WHEN the result is shown
- THEN a success toast titled "Gateway gw-alpha deleted" SHALL be shown
- AND its body SHALL say that the workload, database, and routing are being torn down in the background

#### Scenario: WEB-GLIS-32.02 -- Delete from detail shows the toast on the list

- GIVEN a user deletes `gw-alpha` from its detail page and the API accepts the delete
- WHEN the console goes to the gateway list
- THEN the delete toast for `gw-alpha` SHALL be shown on the gateway list

#### Scenario: WEB-GLIS-32.03 -- A closed toast is not replayed

- GIVEN the delete toast for `gw-alpha` is shown on the gateway list after a delete from the detail page
- WHEN the user closes the toast, or it times out, and then goes back and forward in browser history to the gateway list
- THEN the delete toast SHALL NOT be shown again

### Requirement: WEB-GLIS-33 -- Gateway Services Tab

The gateway detail page SHALL show a **Services** tab immediately after
**Connection** (WEB-GLIS-07) when the gateway's `workspace_mode` is `managed`
and the Gateway representation reports `can_manage_services` `true`
(`security/rbac-enforcement.spec.md`, SEC-RBAC-40). Its URL value SHALL be
`?tab=services`. Service management SHALL stay inside gateway details; the
console SHALL NOT add a global Services page or navigation item, a test sign-in
action, or a redirect-debugging panel. The tab SHALL use the
`detail-tab-section`, `collection-table`, `filter-toolbar`, `empty-state`,
`error-recovery`, `destructive-action`, `inline-status` and `permission-gate`
patterns in `specs/web-console/patterns/`, and PatternFly 6 components. Every
operation SHALL go through the gateway application ports and emit domain probes
(WEB-GLIS-22). Localized wording belongs in the message catalog; the
requirements below name the semantic action.

**Authentication mode names.** A service has one of two authentication modes
(`platform/sandbox-service-exposure.spec.md`, Terminology, OSG-SVCX-13 and
OSG-SVCX-14). The tab SHALL name them **HyperShell SSO** and
**Application-managed authentication** in every access label, action, dialog,
success and failure message and help text. These two names are a terminology
contract shared with the user documentation (WEB-UDOC-14). The tab SHALL NOT
call application-managed authentication "public", and SHALL NOT name HyperShell
SSO only as "sign-in required". Other wording stays in the message catalog.

**Visual source.** The five local console screenshots attached to issue #1435
(gateway list with service counts, Services tab with protected services and
the disable action, exposure disabled, restart review, and restart not allowed)
show the intended layout and states. They are static screenshots, not an
interactive mockup. This requirement and WEB-GLIS-02.07 capture what they show;
states that they do not show come from the patterns named above.

**Section heading.** The tab SHALL show a **Sandbox services** heading with a
description that services exposed through OpenShell use HyperShell SSO by
default, followed by a link to the service authentication article
(`/docs/services/authentication`, `user-documentation.spec.md`, WEB-UDOC-14)
that opens in the same browser tab.
While exposure is `enabled`, `enabling` or `unavailable`, the heading row SHALL
end with the disable-exposure action as an outlined (secondary) danger button;
on narrow screens it SHALL wrap below the heading.

**Data source.** The table SHALL read `GET
/api/hypershell/v1/gateways/{id}/services`, a server-paged collection
(`platform/sandbox-service-exposure.spec.md`, OSG-SVCX-16) with page size 20 by
default and at most 100. Search, sort and paging SHALL be server-side; search
SHALL debounce input for 250 milliseconds and cancel obsolete requests
(UIS-PERF-02). The query SHALL have the 5-second stale time of WEB-GLIS-21 and
SHALL poll under WEB-GLIS-24 only while the exposure change or a restart is
pending, every 15 seconds, paused while the browser tab is in the background.
The toolbar SHALL offer search, a refresh action and pagination at the top and
bottom. While the inventory loads or after it fails to load, the table and its
toolbar are not shown, so the heading row SHALL hold a plain refresh button for
the service list in their place (WEB-GLIS-07). The load error's **Retry** SHALL
keep the alert on screen, with Retry in progress, until the read settles.

**Columns.** Each row SHALL show the service name with its protocol, the
workspace and sandbox, the authentication mode in effect as a status label, the
HTTPS address as an external link with a copy action, the current status (for
example, applying), and the row action. Service, access and address SHALL be
sortable; service name ascending SHALL be the default order. Sorting by access
SHALL use the desired access policy of the API (OSG-SVCX-16).

**Mode in effect.** The access label SHALL show the mode in effect that
OSG-SVCX-16 defines: the desired mode when `applied` is `true`, and the other
mode when `applied` is `false`. The labels SHALL keep the existing status label
treatments: the treatment of the former sign-in-required label for HyperShell
SSO, and the treatment of the former public label for application-managed
authentication. While `applied` is `false`, the status SHALL say that the change
to the desired mode is being applied and SHALL name that mode. The row action
SHALL follow the desired mode: a service whose desired mode is HyperShell SSO
offers the switch-to-application-managed-authentication action, and a service
whose desired mode is application-managed authentication offers the
restore-HyperShell-SSO action, so that a pending switch can be reversed.

**States.** The tab SHALL distinguish, in text, these states: loading; exposure
disabled; exposure enabling; inventory unavailable, with the reason the API
returns and a retry action; unsupported, with the guidance to create a new
compatible gateway with service exposure enabled; no exposed services, with a
pointer to exposing a service with the OpenShell CLI; no search matches, with a
clear-search action; load error, with a retry action; and no permission, using
the `permission-gate` pattern when a deep link reaches the tab without
`can_manage_services`. After a failed refresh the console SHALL NOT allow a
change based on the older data.

**Gateways with legacy routing.** A gateway that still has gateway-mediated
routing from before service exposure reports the state `legacy_routing`. For
that state the tab SHALL follow
`platform/sandbox-service-exposure.transitional.spec.md` (OSG-SVXT-05): it shows
the cutover panel instead of the enable action of WEB-GLIS-33.04, keeps the
disable-exposure action in the section heading, and offers no access-policy
actions.

#### Scenario: WEB-GLIS-33.01 -- Switch one service to application-managed authentication

- GIVEN a gateway owner viewing a service whose desired mode is HyperShell SSO
- WHEN the owner chooses the switch-to-application-managed-authentication action on its row
- THEN a modal confirmation SHALL open with the treatment of the destructive-action pattern that the dialog uses today: a warning icon beside the title and a confirming button with the danger variant
- AND it SHALL name the service and its address
- AND before the confirming button it SHALL warn that anyone on the internet can reach the service, that the application can receive caller `Bearer` tokens if OpenShell bearer passthrough is enabled for the service, that anyone can use the application if it does not check credentials, and that the owner must confirm that the application protects its data and actions before continuing
- AND it SHALL say that bearer passthrough is a separate opt-in in the OpenShell declaration of the service (`--authorization-mode bearer-passthrough`, off by default), that HyperShell cannot verify it, and that `openshell service list <sandbox>` shows it in the `AUTHORIZATION` column. The console SHALL NOT claim that bearer passthrough is enabled or verified
- AND it SHALL say that the application stops receiving HyperShell identity headers, that clients must never send HyperShell, Red Hat SSO or gateway tokens to the service, and that the owner can restore HyperShell SSO at any time from the service row
- AND it SHALL link to the service authentication article (WEB-UDOC-14). The link SHALL open the article in a new browser tab so that the dialog stays open, and its accessible name SHALL say that it opens a new tab
- AND cancelling SHALL change nothing and return focus to the row action
- AND confirming SHALL send the access policy `public` with the reviewed service version and the confirmation, prevent a duplicate submission, refresh the row, and announce the result to assistive technology
- AND the success message SHALL name the address and say that application-managed authentication is in effect, or, when the API reports the change as not yet applied, that it is being applied
- AND a `409` stale-version response SHALL tell the user to refresh and SHALL NOT report success
- AND any other failure, for example `403`, `404` `service_not_found`, `409` `inventory_unavailable` or `503`, SHALL show the reason and the recovery step in the dialog and SHALL NOT report success

Source of the last clause: WEB-GLIS-33.09 and the `error-recovery` pattern
that WEB-GLIS-33 names; the API returns these errors
(`components/api-server/plugins/gateways/services.go`). Spec review of #1529,
resolved gap 1.

#### Scenario: WEB-GLIS-33.09 -- Restore HyperShell SSO

- GIVEN a gateway owner viewing a service whose desired mode is application-managed authentication
- WHEN the owner chooses the restore-HyperShell-SSO action on its row
- THEN the console SHALL send the access policy `authenticated` with the reviewed service version, without a confirmation dialog, and SHALL prevent a duplicate submission
- AND the success message SHALL name the address and say that HyperShell SSO is in effect, or, when the API reports the change as not yet applied, that it is being applied
- AND the result SHALL be announced to assistive technology
- AND a failure, including a `409` stale-version response, SHALL show the reason and the recovery and SHALL NOT report success

#### Scenario: WEB-GLIS-33.10 -- Mode in effect while a change is applied

- GIVEN a service with `access` `public` and `applied` `false`
- WHEN the Services tab lists it
- THEN the access label SHALL show HyperShell SSO
- AND the status SHALL say that the switch to application-managed authentication is being applied
- AND the row SHALL offer the restore-HyperShell-SSO action
- AND once the API reports `applied` `true`, the access label SHALL show application-managed authentication

#### Scenario: WEB-GLIS-33.11 -- Help for the authentication modes

- GIVEN a gateway owner on the Services tab
- WHEN the tab renders in any state that shows the section heading
- THEN the heading description SHALL link to the service authentication article (WEB-UDOC-14)
- AND the link SHALL be reachable by keyboard, with an accessible name that names the article

#### Scenario: WEB-GLIS-33.02 -- Inventory states

- GIVEN the Services tab
- WHEN the collection loads, fails, is empty, has no search matches, or the API reports the inventory as unavailable
- THEN the tab SHALL show the matching state from this requirement in text, with its recovery action
- AND rows and actions SHALL remain usable by keyboard and at narrow widths

#### Scenario: WEB-GLIS-33.03 -- Gateway scope and visibility

- GIVEN an authenticated console session
- WHEN a gateway owner or administrator opens a `managed` gateway
- THEN the **Services** tab SHALL appear immediately after **Connection**
- AND no global Services navigation item SHALL exist
- AND a `gateway:viewer`, or a `platform:admin` without a gateway role, SHALL see no Services tab, and a `?tab=services` deep link SHALL show the permission-gate state with no inventory request
- AND a gateway with any other workspace mode SHALL show no Services tab or service actions

#### Scenario: WEB-GLIS-33.04 -- Enable service exposure

- GIVEN a `managed` gateway whose exposure is disabled, or whose setting is absent and whose state is not `enabled`
- WHEN the owner opens the Services tab
- THEN the tab SHALL explain, before the action, that enabling restarts the gateway and that new services use HyperShell SSO by default
- AND the enable action SHALL be a primary button that sends `service_discovery_enabled: true`, prevents a duplicate submission, and shows the enabling state until the inventory reports `enabled`
- AND a failed request, or an `unavailable` or `unsupported` result, SHALL show the reason with a retry action where a retry can help
- AND a new service exposed with OpenShell SHALL then appear with HyperShell SSO without further configuration

#### Scenario: WEB-GLIS-33.05 -- Disable service exposure

- GIVEN the owner opens the Services tab while exposure is enabled or enabling
- WHEN the owner chooses the disable-exposure action in the section heading
- THEN a modal confirmation with the danger treatment SHALL explain that the gateway may restart and that every service on the gateway stops being reachable, in either authentication mode
- AND cancelling SHALL keep the setting and return focus to the action
- AND confirming SHALL send `service_discovery_enabled: false`, prevent a duplicate submission, and show the change as pending until the inventory reports `disabled`
- AND a failure SHALL show recovery without reporting success
- AND the disabled state SHALL offer the enable action of WEB-GLIS-33.04

#### Scenario: WEB-GLIS-33.06 -- Review the restart of a sandbox with an older supervisor

- GIVEN the inventory reports sandboxes whose supervisor lacks the application listener (OSG-SVCX-17)
- WHEN the owner opens the Services tab
- THEN an inline warning SHALL list each affected sandbox by name, with a review-restart action only for a sandbox whose restart is allowed
- AND the review dialog SHALL name the sandbox and explain that processes end, terminals disconnect, services in that sandbox go offline, scheduling and image download can take several minutes, persistent workspace files are kept, and unsaved or temporary data can be lost, so the user may need to start the application again
- AND cancelling SHALL send no request
- AND confirming SHALL send the reviewed version with the confirmation, and a version change during review SHALL disable confirmation and ask the user to review again
- AND only one restart per gateway SHALL be in progress; progress SHALL come from the inventory and survive a page reload
- AND success SHALL say that the supervisor is ready without promising that the application is ready
- AND failure SHALL tell the user to check the sandbox in OpenShell and start it if it is stopped

#### Scenario: WEB-GLIS-33.07 -- Restart not allowed

- GIVEN a sandbox whose supervisor lacks the listener and whose restart is not allowed because its image cannot be proven identical
- WHEN the Services tab lists it
- THEN the warning SHALL name the sandbox, show no restart action for it, and recommend creating a new gateway with service exposure enabled and running the workload there
- AND other sandboxes whose restart is allowed SHALL keep their own review actions

#### Scenario: WEB-GLIS-33.08 -- Restart to load a renewed service certificate

- GIVEN the inventory reports sandboxes with the `listener_certificate_renewed` or `listener_certificate_unverified` reason (OSG-SVCX-26)
- WHEN the owner opens the Services tab
- THEN a separate inline warning SHALL say that these supervisors still use an earlier or unverified service certificate and need a same-image restart before the earlier certificate expires, and that HyperShell does not restart sandboxes automatically
- AND it SHALL mark each sandbox with the `listener_certificate_unverified` reason with a "Services offline" label
- AND each sandbox whose restart is allowed SHALL offer the review-restart action and dialog of WEB-GLIS-33.06
- AND neither the warning nor the truncation notice SHALL say that these supervisors lack the service listener

#### Scenario: WEB-GLIS-33.12 -- Refresh while the inventory loads or fails

- GIVEN a user opens the Services tab of a gateway with service exposure enabled
- WHEN the service list request has not settled
- THEN the heading row SHALL show a plain refresh button for the service list, in progress
- WHEN the request fails
- THEN the heading row SHALL keep the refresh button, enabled, above the inline danger alert with **Retry**
- AND activating **Retry** SHALL keep the alert on screen, with Retry in progress, until the request settles
- WHEN the request succeeds
- THEN the table toolbar SHALL hold the refresh action and the heading row SHALL NOT repeat it

---

### Requirement: WEB-GLIS-34 -- Gateway Detail URL State

The gateway detail page SHALL keep its selected tab, its attention target, and the table state of its User access and Gateway service accounts collections in validated URL search parameters, read and written through the shared URL-state module (`architecture.spec.md`, WEB-DATA-05). The two collections SHALL use the prefixes `access-` and `sa-`, so their parameters never collide. A shared URL and a browser refresh SHALL restore each value.

| Parameter | Accepted values | Default |
| --- | --- | --- |
| `tab` | `details`, `connection`, `services`, `user-access`, `service-accounts`, `policies`, `ci-trusts` (WEB-GLIS-07; `services` only as WEB-GLIS-33 allows) | `details` |
| `attention` | `gateway-health`, `sandbox-expiring`, `sandbox-idle`, `service-account-expiring` (WEB-GLIS-14) | None |
| `access-search` | Text of at most 128 characters | Empty |
| `access-role` | `owner`, `admin`, `user` | All roles |
| `access-type` | `user`, `service_account` | All types |
| `access-workspace` | A workspace name: a DNS-1123 label of at most 63 characters | All workspaces |
| `access-sort` | `granted_at`, `name`, `username`, `role` | `granted_at` |
| `access-order` | `asc`, `desc` | `desc` |
| `access-page` | Integer from 1 to 999999999 | `1` |
| `access-size` | `10`, `20`, `50`, `100` | `20` |
| `sa-search` | Text of at most 128 characters | Empty |
| `sa-status` | `provisioning`, `ready`, `degraded`, `revoking`, `revoked`, `expired`, `deleting`, `error` | All statuses |
| `sa-sort` | `created_at`, `name`, `role`, `status`, `expires_at` | `created_at` |
| `sa-order` | `asc`, `desc` | `desc` |
| `sa-page` | Integer from 1 to 999999999 | `1` |
| `sa-size` | `10`, `20`, `50`, `100` | `20` |

The User access and Gateway service accounts search inputs SHALL accept at most 128 characters. A missing, unknown, malformed, or over-long value SHALL select the default. The `access-*` parameters are the User access table state that WEB-ACC-03 and WEB-GLIS-15 run on the server. An `access-workspace` value keeps the workspace filter visible while it is set (WEB-ACC-03). Dismissing an attention alert SHALL remove `attention` and replace the current history entry. Selecting a tab SHALL remove `attention` and add a history entry. The history rules of WEB-DATA-05 apply to both collections.

#### Scenario: WEB-GLIS-34.01 -- User access table state survives a shared URL

- GIVEN a user on the User access tab of `gw-alpha` filters by the Admin role, searches `dana`, sorts by Name ascending, and opens page 2
- WHEN another user with access to `gw-alpha` opens the copied URL
- THEN the URL SHALL contain `tab=user-access`, `access-role=admin`, `access-search=dana`, `access-sort=name`, `access-order=asc`, and `access-page=2`
- AND the User access table SHALL show the same filter, search, sort, and page

#### Scenario: WEB-GLIS-34.02 -- Invalid access and service account values fall back to defaults

- GIVEN a gateway detail URL with `access-size=7`, `access-role=viewer`, `sa-size=500`, and `sa-status=active`
- WHEN the page loads
- THEN the User access table SHALL show 20 rows per page with all roles
- AND the Gateway service accounts table SHALL show 20 rows per page with all statuses

---

## Non-Goals

- This specification does not add a Cluster type dropdown filter to the gateway list; that requires server-side filtering support.
- This specification does not add row-level sandbox details to HyperShell; gateway-scoped aggregate counts are sufficient.
- This specification does not surface orphaned sandboxes in gateway detail; they remain on the operational dashboard.
- This specification does not add connection providers beyond Claude; Claude is the single example for this iteration.
- This specification does not make the homepage or dashboard attention navigation use gateway detail deep links; attention context is bookmarkable but not enforced.
- This specification does not change the existing service account revocation or deletion authorization logic; it only clarifies the UI dialog treatments.
