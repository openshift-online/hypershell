# Platform Service Accounts Console Specification

**ID prefix:** WEB-PSA

**Date:** 2026-12-08
**Status:** Draft
**Applies to:** `components/web-console` (host routes, primary navigation, the platform service accounts feature, API adapter, composition root, BFF runtime configuration), `packages/gateway-management-ui` (shared resource table, status, command, secret, and dialog typeahead components that this area reuses through the package's public exports)
**Parent:** `web-console/architecture.spec.md` -- console stack, routing, BFF, and SDK boundary
**Related:** `web-console/architecture.spec.md` (WEB-UIEX-10 repository source links); `platform/platform-service-accounts.spec.md` (PLAT-PSA) -- the PlatformServiceAccount API, owners, gateways, delete refusal, and cost center rules this surface consumes; `platform/openshell-gateway-service-accounts.spec.md` -- gateway-scoped service accounts, the comparison point for this area; `web-console/gateway-list-detail.spec.md` (WEB-GLIS-01 primary navigation, WEB-GLIS-21 tab loading); `web-console/gateway-access-management.spec.md` (WEB-ACC directory picker and self-change confirmation precedents); `web-console/architecture.spec.md` (WEB-UIEX-05 one-time credential handling, WEB-DATA-02 validated search parameters, WEB-DPLY-02 runtime configuration); `standards/ui/hexagonal-architecture.spec.md`, `standards/ui/domain-observability.spec.md`, `standards/ui/trust-performance.spec.md` (UIS-PERF-02), `standards/ui/content-localization.spec.md`, `standards/ui/accessibility.spec.md`, `standards/ui/interaction.spec.md`, `standards/ui/patternfly.spec.md`; pattern library `specs/web-console/patterns/`
**Design reference:** interactive mockup (design intent, not a contract). The story names below are the state vocabulary for this area.

```markdown
Mockup: specs/web-console/mockups/platform-service-accounts/platform-service-accounts.stories.tsx
Mockup: specs/web-console/mockups/platform-service-accounts/platform-service-account-detail.stories.tsx
Mockup source: kdoberst/hypershell branch mockups/platform-service-accounts
```

- **Collection:** Default, Platform admin, Empty, Filtered empty, Loading, Load error, No access, Create, Create validation error, Create API error, Secret after create, Edit, Edit validation error, Regenerate secret, Regenerated secret, Disable, Enabled, Delete, Delete with gateway access, Delete blocked, Deleted.
- **Detail:** Details, Owners, Gateways, Last owner, Add owner, Remove owner, Gateways empty, Disabled, Provisioning, Applying change, Loading, Not found, Delete blocked.
- **Detail, added without a mockup (WEB-PSA-25):** Repository-managed, Repository-managed disabled, Repository-managed unknown repository, Repository-managed source file, Repository-managed without a source file, Repository-managed without repository access. These states reuse the patterns of the existing detail states and the source links of WEB-UIEX-10; no mockup is required for them.
- **Collection, added without a mockup (WEB-PSA-25):** Repository-managed row actions.

---

## Purpose

Platform service accounts (`PlatformServiceAccount`, PLAT-PSA) are automation identities that belong to the HyperShell platform and not to one gateway. They exist in the API and `hsctl`. An account that a person creates holds a client secret. An account that a registered repository declares in `.hypershell` has no client secret; its federated credentials let that repository's own CI act as it (PLAT-PSA-23, PLAT-PSA-24, PLAT-PSA-27). The console shows such an account as managed by its repository. This specification defines the web console area where people create, list, and manage them: a primary navigation entry, a collection page, a detail page with Details, Owners, and Gateways tabs, and the create, edit, regenerate secret, disable, enable, and delete workflows.

The area is a presentation and workflow layer over the PlatformServiceAccount API. It adds no authorization logic; the API server is authoritative. It follows the structure of the gateway service account screens (`packages/gateway-management-ui/src/service-accounts/`) and the approved patterns in `specs/web-console/patterns/`, with the departures recorded in "Approved Departures".

## Terminology

- **Platform service account** is the console name for a PlatformServiceAccount. The console SHALL use it for this area and SHALL NOT shorten it to "service account" where a gateway service account could be meant.
- **Gateway service account** is an OpenShellGatewayServiceAccount, managed on a gateway's Gateway service accounts tab (WEB-GLIS-28). A platform service account gets a gateway role on that gateway's User access tab (WEB-ACC-12).
- **Owner** is a person who manages a platform service account (PLAT-PSA-05). Owning an account gives no access to the account's gateways.
- **Gateway role** is the account's role on a gateway, in the access list vocabulary: Owner, Admin, or User (PLAT-PSA-19).
- **Visible gateway** is a gateway the signed-in user can access. Other gateways appear only as a count (PLAT-PSA-19).

## Data Sources

Every value, list, and count in this area comes from the PlatformServiceAccount API (UIS-PERF-02). The console SHALL NOT compute a count by fetching fan-out rows.

| View element | Source | Page size |
| --- | --- | --- |
| Account collection rows and total | `GET /api/hypershell/v1/platform_service_accounts` (`page`, `size`, `search`, `status`, `cost_center`, `sort`, `order`; `total`) | 20 by default; options 10, 20, 50, 100 |
| Owners column (platform admin view) | `owners` array embedded in each list item (PLAT-PSA-20, at most 20) | Not paged; bounded by the owner maximum |
| Account detail, status, and connection values | `GET .../platform_service_accounts/{id}` (including `connection`) | Not applicable |
| Federated credentials and managing repository | `GET .../platform_service_accounts/{id}` (`federated_credentials`, `repository_id`, `repository_url`; PLAT-PSA-23, PLAT-PSA-24, PLAT-PSA-27) | Not paged; bounded by the maximum of 20 federated credentials |
| Row action availability for a repository-managed account | `repository_id` embedded in each list item | Not applicable |
| Source file links of a repository-managed account (WEB-PSA-25, WEB-UIEX-10) | `source_path` and `source_commit_sha` of the account detail, and `GET /api/hypershell/ext/repositories/{repository_id}` through `getRepositoryLinkContext`, on the detail page only | Not applicable |
| Owners tab rows | `GET .../platform_service_accounts/{id}/owners` (PLAT-PSA-20) | Not paged; bounded by the owner maximum (PLAT-PSA-05) |
| Owner candidates | `GET .../platform_service_accounts/{id}/owners/directory?search=` (PLAT-PSA-21) | Server-capped result set |
| Gateways tab rows, visible total, and hidden count | `GET .../platform_service_accounts/{id}/gateways` (`page`, `size`; `total`, `hidden_count`) | 20 by default; options 10, 20, 50, 100 |
| Sole-owner count (Gateways tab notice, delete refusal) | `GET .../platform_service_accounts/{id}/gateways?sole_owner=true` (`total`, `hidden_count`, `items`) | 20 |
| Delete warning gateways and counts | `GET .../platform_service_accounts/{id}/gateways` (`total`, `hidden_count`, `items`) | 20 |
| Delete refusal backstop | `409 service_account_sole_gateway_owner` body (`gateway_ids`, `hidden_count`, PLAT-PSA-13) | Not applicable |
| Cost center lookup link | Runtime configuration `cost_center_lookup_url` (WEB-PSA-10) | Not applicable |
| Navigation and access gate | Session realm roles (`gateway:creator`, `platform:admin`) | Not applicable |

## Approved Departures

The work item author approved these departures from the issue text and the pattern library. Each one is part of the contract below.

| Departure | Rule it departs from | Requirement |
| --- | --- | --- |
| The secret dialog uses an info alert. It has no acknowledgement checkbox and no leave confirmation. | `patterns/one-time-secret.md` (acknowledgement and leave guard) | WEB-PSA-11 |
| The API status `degraded` shows as a progress status labeled as a change being applied, not as a warning. | `foundations/status-vocabulary.md` (`degraded` is a warning) | WEB-PSA-07 |
| The API status `error` is not offered as a filter value. | Issue status list | WEB-PSA-05, WEB-PSA-07 |
| Cost center and Owners columns are not sortable, because the API sorts only by name, status, and creation time. | `patterns/collection-table.md` (sort every column) | WEB-PSA-05 |
| The Gateways tab columns are not sortable, because the API returns the account's gateways in one fixed order (gateway name, ascending) and accepts no sort parameter (PLAT-PSA-19). | `patterns/collection-table.md` (sort every column) | WEB-PSA-20 |
| The Owners tab keeps its sort in local component state, not in the URL. The owners list is loaded whole and is bounded by the owner maximum of 20 (PLAT-PSA-05), so the sort sends no request and a default order is enough for a shared link. | `patterns/url-state-persistence.md` (sort is encoded in the URL) | WEB-PSA-18 |
| Delete opens an explanatory dialog when the account solely owns a gateway, instead of a disabled menu item, because a menu item cannot show the list of gateways. | Issue text ("disabled up front"), `patterns/destructive-action.md` | WEB-PSA-15 |
| A failed Enable is reported with a danger toast, because Enable is a one-click row action with no dialog or inline result area. | `patterns/operation-result.md` and `patterns/error-recovery.md` (an operation that failed uses an inline alert, not a toast) | WEB-PSA-14 |

## Requirements

### Requirement: WEB-PSA-01 -- Navigation Entry and Access Gate

The primary navigation SHALL show a Platform service accounts entry to a signed-in user whose session realm roles include `gateway:creator` or `platform:admin`. The entry SHALL appear in the primary navigation list directly after the gateway destinations and before Dashboard (WEB-GLIS-01). It SHALL link to `/platform-service-accounts` and SHALL be marked current on every route under `/platform-service-accounts`.

For a user with neither role, the entry SHALL be hidden. Every route under `/platform-service-accounts` SHALL use the shared route permission gate (`web-console/architecture.spec.md` WEB-AUTH-05, `patterns/permission-gate.md`) in place of account data, with these values:

- **Access rule:** a signed-in user whose session realm roles include `gateway:creator` or `platform:admin`.
- **Area:** platform service accounts.
- **Signed-out explanation:** platform service accounts are available to gateway creators and platform administrators.
- **No-role explanation:** the user doesn't have access to platform service accounts; they are available to gateway creators and platform administrators; ask a platform administrator for access; for automation on one gateway, use that gateway's service accounts.
- **Next action:** a link to the gateway list.

While the session is loading, the route SHALL show the gate's Checking state. When the session request fails, the route SHALL show the gate's Access check failed state and SHALL NOT render account data.

In no-auth development mode the console has no session roles and needs no sign-in, so the entry SHALL appear and the routes SHALL render, as the dashboard routes do (WEB-AUTH-05, `features/docs/use-docs-session.ts`). The API server decides what the caller may do.

Hiding the entry SHALL NOT be the authorization boundary. The API server SHALL remain the enforcement point (PLAT-PSA-06), and the console SHALL treat a `403` as a denied operation (WEB-PSA-22).

#### Scenario: WEB-PSA-01.01 -- Gateway creator sees the entry

- GIVEN a signed-in user whose session roles include `gateway:creator`
- WHEN the console renders the primary navigation
- THEN a Platform service accounts entry SHALL appear after the gateway destinations and before Dashboard
- AND opening `/platform-service-accounts/{id}` SHALL mark that entry as current

#### Scenario: WEB-PSA-01.02 -- Platform admin sees the entry

- GIVEN a signed-in user whose session roles include `platform:admin` and not `gateway:creator`
- WHEN the console renders the primary navigation
- THEN the Platform service accounts entry SHALL appear

#### Scenario: WEB-PSA-01.03 -- User without either role is gated

- GIVEN a signed-in user whose session roles include neither `gateway:creator` nor `platform:admin`
- WHEN the console renders the primary navigation
- THEN the Platform service accounts entry SHALL NOT appear
- AND a direct navigation to `/platform-service-accounts` SHALL render the gate's No role state with a link to the gateway list
- AND the console SHALL NOT request the account list

#### Scenario: WEB-PSA-01.04 -- No-auth development mode

- GIVEN the console runs without authentication, so the session has no roles
- WHEN the console renders the primary navigation
- THEN the Platform service accounts entry SHALL appear
- AND `/platform-service-accounts` SHALL render the collection page

#### Scenario: WEB-PSA-01.05 -- Session request fails

- GIVEN a user opens `/platform-service-accounts`
- WHEN the session request fails
- THEN the gate SHALL show the Access check failed state with a Try again action
- AND the console SHALL NOT render the collection page or request the account list

---

### Requirement: WEB-PSA-02 -- Routes, Breadcrumbs, and URL State

The area SHALL have two routes:

| Route | Page |
| --- | --- |
| `/platform-service-accounts` | Collection page (WEB-PSA-03 to WEB-PSA-06) |
| `/platform-service-accounts/:accountId` | Detail page (WEB-PSA-16 to WEB-PSA-20) |

Both routes SHALL be in the shared browser and BFF route contract, so that direct navigation and refresh work (`architecture.spec.md`, WEB-BFF-01).

The collection page SHALL keep its table state in validated URL search parameters (WEB-DATA-02, `patterns/url-state-persistence.md`):

| Parameter | Accepted values | Default |
| --- | --- | --- |
| `search` | Text of at most 128 characters | Empty |
| `status` | `provisioning`, `ready`, `degraded`, `disabled`, `deleting` | All statuses |
| `cost_center` | A cost center in the PLAT-PSA format: 1 to 64 letters, digits, `.`, `_`, and `-` | Empty |
| `sort` | `name`, `status`, `created_at` | `created_at` |
| `order` | `asc`, `desc` | `desc` |
| `page` | Integer from 1 to 999999999 | `1` |
| `size` | `10`, `20`, `50`, `100` | `20` |

The console SHALL omit parameters that equal their default. It SHALL replace an invalid value with the default. A `cost_center` outside the cost center format can never match an account, so it is invalid. These limits keep every request URL that the collection sends shorter than 2 KiB (UIS-PERF-02 rule 1). Typing in a text filter SHALL replace the history entry rather than add one per keystroke. A change of the Status filter, the removal of a filter chip, and Clear all SHALL also replace the history entry, and a change of sort, page, or page size SHALL add one (WEB-DATA-05). A change to search or a filter SHALL return to page 1.

The collection page and the detail page SHALL read and write their URL state through the shared URL-state module (`architecture.spec.md`, WEB-DATA-05).

The detail page SHALL keep its selected tab and the Gateways tab paging in validated URL search parameters. The Gateways tab parameters SHALL use the `gateways-` prefix:

| Parameter | Accepted values | Default |
| --- | --- | --- |
| `tab` | `details`, `owners`, `gateways` | `details` |
| `gateways-page` | Integer from 1 to 999999999 | `1` |
| `gateways-size` | `10`, `20`, `50`, `100` | `20` |

A missing or invalid value SHALL select the default. Refresh and browser Back and Forward SHALL restore the selected tab and the Gateways tab page. A change of tab, page, or page size SHALL add a history entry (WEB-DATA-05).

The detail page breadcrumb SHALL have the collection page as its parent and the account name as the current item. While the account loads, and when it is not found, the current item SHALL name that state instead. When the account fails to load for any other reason, the current item SHALL be the generic "Platform service account" label, never the loading text.

#### Scenario: WEB-PSA-02.01 -- Collection state survives a shared URL

- GIVEN a user filters by status `disabled` and cost center `cc-1042`, sorts by name ascending, and opens page 2
- WHEN another user with access opens the copied URL
- THEN the table SHALL show the same status filter, cost center filter, sort, and page

#### Scenario: WEB-PSA-02.02 -- Invalid parameters fall back to defaults

- GIVEN the URL `/platform-service-accounts?sort=cost_center&size=7&status=error`
- WHEN the collection page loads
- THEN the table SHALL sort by creation time descending, show 20 rows per page, and apply no status filter

#### Scenario: WEB-PSA-02.03 -- Detail tab is addressable

- GIVEN a user opens `/platform-service-accounts/{id}?tab=owners`
- WHEN the page loads
- THEN the Owners tab SHALL be selected
- AND `?tab=unknown` SHALL select the Details tab

#### Scenario: WEB-PSA-02.04 -- Over-long and malformed parameters fall back to defaults

- GIVEN a shared link to `/platform-service-accounts` with a `search` of 3000 characters, `cost_center=cc 1042`, and a `page` of 20 digits
- WHEN the collection page loads
- THEN the console SHALL request the list with no search, no cost center filter, and page 1
- AND a `search` of 128 characters and a 64-character `cost_center` in the cost center format SHALL be kept

#### Scenario: WEB-PSA-02.05 -- Gateways tab page is addressable

- GIVEN `fleet-bot` holds roles on 45 gateways the user can view
- WHEN the user opens the Gateways tab, sets 10 rows per page, and opens page 3
- THEN the URL SHALL contain `tab=gateways`, `gateways-size=10`, and `gateways-page=3`
- AND reloading the page SHALL show page 3 with 10 rows per page
- AND browser Back SHALL show page 1 of the tab
- AND `gateways-size=7` SHALL show 20 rows per page

---

### Requirement: WEB-PSA-03 -- Collection Page Header

The collection page SHALL use the collection page layout: a header region with the page title and intro text on the default background, and the collection on the secondary background (`patterns/collection-table.md`, `foundations/page-layout.md`).

The intro text SHALL explain that these accounts belong to the platform and not to one gateway, that they can provision gateways and work on any gateway they are granted access to, and that automation for a single gateway uses that gateway's service accounts. The reference to gateway service accounts SHALL be a link to the gateway list, where each gateway's Gateway service accounts tab holds its gateway service accounts.

The header SHALL have a refresh control that refetches the account list. The control SHALL have an accessible name that names the platform service accounts.

#### Scenario: WEB-PSA-03.01 -- Intro links to gateway service accounts

- GIVEN a gateway creator opens the collection page
- WHEN the header renders
- THEN the intro text SHALL say that platform service accounts belong to the platform, not to one gateway
- AND it SHALL contain a link to the gateway list for gateway service accounts

---

### Requirement: WEB-PSA-04 -- Account Collection Table

The collection SHALL use the canonical shared resource table (`patterns/collection-table.md`, compact variant) with these columns, in this order:

| Column | Source | Missing value |
| --- | --- | --- |
| Name | `name`, as a link to the detail page | Not applicable (required) |
| Status | `status`, through the status presentation of WEB-PSA-07 | Unknown status treatment |
| Cost center | `cost_center` | A localized "not set" value |
| Owners (platform admin only) | `owners[]`: each owner's `name`, or `username` when `name` is `null` | Not applicable (an account has at least one owner) |
| Created | `created_at`, as a localized date | Unknown |
| (actions) | Row action menu (WEB-PSA-08) | Not applicable |

The Owners column SHALL appear only when the session roles include `platform:admin`, because a platform admin sees the accounts of every owner (PLAT-PSA-06). Other users see only accounts they own, so the column SHALL be absent for them.

The table SHALL request one page of the account list from the API. It SHALL render pagination controls above and below the table with shared state and the page sizes of WEB-PSA-02. Each row action menu SHALL have an accessible name that includes the account name.

The primary create action SHALL be in the table toolbar (WEB-PSA-05).

#### Scenario: WEB-PSA-04.01 -- Owner view columns

- GIVEN a gateway creator who owns three accounts and is not a platform admin
- WHEN the collection page renders
- THEN each row SHALL show the name, status, cost center, and created date
- AND the table SHALL NOT have an Owners column
- AND an account without a cost center SHALL show the "not set" value in the Cost center column

#### Scenario: WEB-PSA-04.02 -- Platform admin view adds owners

- GIVEN a platform admin and an account owned by user-a, whose record has a name, and user-b, whose record has no name
- WHEN the collection page renders
- THEN the table SHALL have an Owners column between Cost center and Created
- AND that row SHALL show user-a's name and user-b's username
- AND the console SHALL NOT issue an owners request per row

---

### Requirement: WEB-PSA-05 -- Search, Filters, and Sort

The table toolbar SHALL provide, from start to end: a search input, a status filter, a cost center filter, the create action, and the top pagination control (`patterns/filter-toolbar.md`).

- **Search** SHALL send the entered text as the API `search` parameter, which matches the account name, client ID, and subject (PLAT-PSA, "REST API Contract"). The search input's accessible name and placeholder SHALL describe what it matches. The input SHALL accept at most 128 characters, the account name maximum.
- **Status filter** SHALL be a single choice among all statuses, Ready, Provisioning, the change-being-applied status (`degraded`), Disabled, and Deleting, sent as the API `status` parameter. The labels SHALL match the status labels of WEB-PSA-07. The filter SHALL NOT offer `error` (WEB-PSA-07).
- **Cost center filter** SHALL be a text input sent as the API `cost_center` parameter, which matches the exact value. Its accessible name SHALL state that it matches the exact cost center. The input SHALL accept at most 64 characters and SHALL drop typed or pasted characters that a cost center cannot contain (anything other than letters, digits, `.`, `_`, and `-`, PLAT-PSA), because a value with them can never match.
- Active filters SHALL show as removable filter chips, with a control that clears all filters.

Search and the cost center filter SHALL coalesce input with a 250 millisecond debounce, SHALL cancel superseded requests, and SHALL send the text as a literal (UIS-PERF-02). Search, filters, sort, and paging SHALL run on the server. The API adapter SHALL apply the same search and cost center limits to every request it sends, so every request URL is shorter than 2 KiB for any input (UIS-PERF-02 rule 1).

The Name, Status, and Created columns SHALL be sortable through the API `sort` and `order` parameters. The default sort SHALL be Created, descending. Only the sorted column SHALL show its sort direction. The Cost center and Owners columns SHALL NOT be sortable, because the API does not sort by them.

#### Scenario: WEB-PSA-05.01 -- Filters run on the server

- GIVEN the collection page shows 40 accounts
- WHEN the user selects status Disabled and types `cc-1042` in the cost center filter
- THEN after the debounce the console SHALL request the list with `status=disabled` and `cost_center=cc-1042`
- AND the table SHALL show only the returned rows
- AND chips for both filters SHALL appear

#### Scenario: WEB-PSA-05.02 -- Rapid typing issues one request

- GIVEN the collection page is loaded
- WHEN the user types `fleet` in the search input within 200 milliseconds
- THEN the console SHALL issue one list request with `search=fleet` after the debounce
- AND it SHALL NOT issue a request for each intermediate value

#### Scenario: WEB-PSA-05.03 -- Sort by name

- GIVEN the collection page is sorted by Created, descending
- WHEN the user sorts by Name
- THEN the console SHALL request the list with `sort=name` and `order=asc`
- AND only the Name column SHALL show a sort direction

#### Scenario: WEB-PSA-05.04 -- Cost center filter keeps only cost center characters

- GIVEN the collection page is loaded
- WHEN the user types or pastes ` cc 10/42 ` in the cost center filter
- THEN the filter SHALL show `cc1042`
- AND after the debounce the console SHALL request the list with `cost_center=cc1042`

---

### Requirement: WEB-PSA-06 -- Collection Page States

The collection page SHALL present these states (`foundations/state-coverage.md`, `patterns/empty-state.md`, `patterns/error-recovery.md`):

| State | Condition | Presentation |
| --- | --- | --- |
| Loading | The first list request is in flight | A small empty state with a named spinner |
| Empty | The list is empty and no search or filter is active | A small empty state that explains when to create a platform service account (automation such as CI that provisions gateways or works across gateways, and keeps working when people change teams), with the create action |
| Filtered empty | The list is empty and a search or filter is active | A small empty state that says no accounts match, notes that the cost center matches the exact value, and offers to clear all filters; the toolbar stays visible |
| Load error | The list request failed | An inline danger alert that says the accounts could not be loaded and that the accounts are not affected, with a retry action; the header stays visible |
| Access gate | WEB-PSA-01 | The shared route permission gate's Checking, Access check failed, Signed out, or No role state (WEB-AUTH-05) |

Empty states SHALL use the small variant without an icon, to match the shared resource table. Retained rows SHALL stay visible while a later page, sort, or filter request is in flight.

The page SHALL choose the Empty state only from a settled, unfiltered response whose `total` is 0. Rows retained from an earlier request, and a search that is still waiting for its debounce, SHALL NOT switch the page to the Empty state, so the toolbar and the control that has focus stay in place. After clear-all-filters, focus SHALL move to the search input; when the unfiltered result is the Empty state, which has no toolbar, focus SHALL move to the page heading. While the next page of a non-empty collection loads behind an empty earlier page, the page SHALL show the Loading state.

When a page after the last page returns no rows and `total` is greater than 0 (for example after the last row of the last page is deleted, or from a shared URL with a large `page`), the page SHALL replace the URL state with the last page instead of showing an empty table.

#### Scenario: WEB-PSA-06.01 -- First-use empty state offers create

- GIVEN a gateway creator who owns no platform service accounts
- WHEN the collection page loads
- THEN the page SHALL show the empty state with an explanation and the create action

#### Scenario: WEB-PSA-06.02 -- Filtered empty state clears filters

- GIVEN a status filter returns no accounts
- WHEN the page renders
- THEN the filtered empty state SHALL appear with a clear-all-filters action
- AND choosing it SHALL remove every filter and show the full list

#### Scenario: WEB-PSA-06.03 -- Load error keeps the header and offers retry

- GIVEN the list request fails with a server error
- WHEN the page renders
- THEN an inline danger alert SHALL appear with a retry action
- AND choosing retry SHALL request the list again

#### Scenario: WEB-PSA-06.04 -- Clearing filters does not show the first-use state

- GIVEN a cost center filter returns no accounts and the user owns other accounts
- WHEN the user chooses clear all filters
- THEN the page SHALL keep the toolbar until the unfiltered list arrives
- AND it SHALL NOT show the first-use empty state

#### Scenario: WEB-PSA-06.05 -- A page after the last page moves to the last page

- GIVEN the user opens the collection page with `page=9` and the user has 20 accounts
- WHEN the API returns no rows and a `total` of 20
- THEN the page SHALL show page 1 with the 20 accounts

---

### Requirement: WEB-PSA-07 -- Status Presentation

The console SHALL show an account status with the shared production status component and its bounded status mapping (`patterns/inline-status.md`, `foundations/icon-status-tokens.md`), as an icon or spinner with adjacent visible text. The shared mapping SHALL give the appearance of every platform service account status word except `degraded`, which the console overrides to `progress` through the shared component's appearance override. A word outside the platform service account status set is shown as Unknown, so the console SHALL override it to `unknown`, even when the shared mapping gives that word another appearance for another resource (for example `active` or `failed`). The icon then agrees with its label. The console SHALL NOT keep a second mapping for the other words. The console supplies the localized label of each status. The resulting appearances are:

| API status | Appearance | Meaning shown to the user |
| --- | --- | --- |
| `provisioning` | `progress` | Provisioning |
| `ready` | `success` | Ready |
| `degraded` | `progress` | A disable or enable is still being applied |
| `disabled` | `inactive` | Disabled |
| `deleting` | `progress` | Deleting |
| `error` | `danger` | Failed |
| Any other value | `unknown` | Unknown |

For a platform service account, `degraded` only means that a requested disable or enable is not yet applied (PLAT-PSA-12). The console SHALL NOT present it as a warning. The pending change SHALL be derived from `disabled_at`: a disable is pending when `disabled_at` is set, and an enable is pending when it is `null`.

The API sets `error` only on a failed create and deletes the record at once, so the console does not normally receive it. When it does, the console SHALL show the danger appearance and SHALL NOT show the account as ready or unknown.

The status mapping of other resources SHALL NOT change: `degraded` stays a warning for gateways. The shared mapping gives `disabled` the `inactive` appearance for every resource.

While a page, tab, or table shows an account in `provisioning`, `degraded`, or `deleting`, the console SHALL refetch that query every 5 seconds while the document is visible, and SHALL stop when no shown account is in one of those statuses. This matches the gateway service account list.

#### Scenario: WEB-PSA-07.01 -- A pending disable shows as a change being applied

- GIVEN an account with status `degraded` and `disabled_at` set
- WHEN the account appears in the table and on its detail page
- THEN the status SHALL use the progress appearance with text that a change is being applied
- AND the detail page SHALL explain that a disable is still being applied (WEB-PSA-16)
- AND the console SHALL NOT use the warning appearance

#### Scenario: WEB-PSA-07.02 -- Disabled uses the inactive treatment

- GIVEN an account with status `disabled`
- WHEN the account appears in the table
- THEN its status SHALL use the inactive appearance and the visible text Disabled
- AND it SHALL NOT use the success or unknown appearance

#### Scenario: WEB-PSA-07.03 -- Transitional status is refreshed

- GIVEN the table shows an account in `provisioning`
- WHEN the account becomes `ready` on the server
- THEN the table SHALL show Ready within about 5 seconds without user action
- AND the console SHALL stop the periodic refetch when no row is transitional

#### Scenario: WEB-PSA-07.04 -- A status word from another resource shows as unknown

- GIVEN an account whose status is `active`, a word that the shared mapping shows as success for other resources
- WHEN the account appears in the table
- THEN its status SHALL use the unknown appearance and the visible text Unknown
- AND it SHALL NOT use the success, danger, or progress appearance

---

### Requirement: WEB-PSA-08 -- Account Actions

Each table row SHALL have a row action menu (`patterns/collection-table.md`), and the detail page header SHALL have an Actions menu (WEB-PSA-16). The menus SHALL offer these actions, with the destructive action last and separated:

| Action | Row menu | Detail menu | Available when | Otherwise |
| --- | --- | --- | --- | --- |
| Edit (WEB-PSA-12) | Yes | Yes | Any status except `deleting`, and the account is not repository-managed | Not available while `deleting`. Disabled with a reason for a repository-managed account (WEB-PSA-25) |
| Manage owners | Yes | No (Owners tab) | Always | Not applicable |
| Regenerate secret (WEB-PSA-13) | Yes | Yes | `ready`, `degraded`, `disabled` (PLAT-PSA-04), and the account is not repository-managed | Disabled with a reason, for example while provisioning. For a repository-managed account, disabled with the reason that the account has no client secret (WEB-PSA-25) |
| Disable or Enable (WEB-PSA-14) | Yes | Yes | `ready`, `degraded`, `disabled` (PLAT-PSA-12) | Disabled with a reason while `provisioning` |
| Delete (WEB-PSA-15) | Yes | Yes | Any status except `deleting`, and the account is not repository-managed | Not available while `deleting`. Disabled with a reason for a repository-managed account (WEB-PSA-25) |

The menu SHALL show Enable when the account is `disabled` or has a pending disable (WEB-PSA-07), and Disable otherwise. Enable on an account with a pending disable SHALL explain that it cancels the disable that is still being applied.

Manage owners SHALL open the account's detail page with the Owners tab selected.

A disabled menu item SHALL stay focusable (`aria-disabled`) and SHALL show its reason as visible item description text, so the reason is announced.

The menus SHALL be shown to every user who can see the account. The API returns an account only to its owners, platform admins, and the account itself (PLAT-PSA-06), and every visible account is manageable by an owner or a platform admin.

#### Scenario: WEB-PSA-08.01 -- Regenerate is not available while provisioning

- GIVEN an account with status `provisioning`
- WHEN the user opens its row action menu
- THEN Regenerate secret and Disable SHALL be disabled with a reason that they are available when provisioning finishes
- AND each disabled item SHALL remain focusable

#### Scenario: WEB-PSA-08.02 -- Disabled account offers Enable

- GIVEN an account with status `disabled`
- WHEN the user opens its row action menu
- THEN the menu SHALL offer Enable and not Disable

#### Scenario: WEB-PSA-08.03 -- Manage owners opens the Owners tab

- GIVEN the collection page
- WHEN the user chooses Manage owners for `fleet-bot`
- THEN the console SHALL open `/platform-service-accounts/{fleet-bot id}?tab=owners`

---

### Requirement: WEB-PSA-09 -- Create Platform Service Account

The create action SHALL open a medium modal (`patterns/create-flow.md`, `patterns/form-section.md`) with a description that the account belongs to the platform, not to one gateway. The form SHALL have these fields:

| Field | Required | Constraint shown before submission | Client validation |
| --- | --- | --- | --- |
| Name | Yes | Up to 128 characters; unique across platform service accounts, ignoring letter case | Not empty after trimming; at most 128 characters |
| Description | No | Up to 1024 characters | At most 1024 characters |
| Cost center | No | 1 to 64 characters: letters, digits, `.`, `_`, `-` (WEB-PSA-10 adds the lookup link) | Empty, or matches `^[A-Za-z0-9._-]{1,64}$` |

The form SHALL NOT have a role field or an expiry field: a platform service account does not expire, and its gateway roles come from gateway access grants (PLAT-PSA-02, PLAT-PSA-09).

Below the fields, the modal SHALL explain what the new account can do: it can provision gateways and owns the gateways it provisions; it cannot access an existing gateway until a gateway owner or admin grants it access; and the creator becomes its first owner; owners can manage the account but cannot access its gateways.

On submit, the console SHALL validate the fields. When a field is invalid, the modal SHALL show a danger alert that summarizes the invalid fields with links to them, SHALL mark each invalid field with its error text, and SHALL move focus to the first invalid field. It SHALL NOT send the request.

The submit action SHALL show progress while the request is in flight, and the modal SHALL NOT close while the request is in flight. The console SHALL map responses as follows:

| Response | Result |
| --- | --- |
| `201 Created` | Close the form and open the secret dialog for the new account (WEB-PSA-11); refresh the list |
| `409 service_account_name_exists` | Mark Name with an error that the name is already used, ignoring letter case; keep every entry |
| `400 Bad Request` | Show the API validation message on the matching field when the field can be identified, otherwise in the form alert; keep every entry |
| `403 Forbidden` | Show the denied-operation message; keep every entry |
| `503` or another server error | Show a danger alert that nothing was created and the entries are kept, with the submit action changed to a retry |
| No response (network failure or timeout) | Show a warning that the account may have been created without its secret being shown, tell the user to check the list, and explain that a created account's secret can be replaced with Regenerate secret |

#### Scenario: WEB-PSA-09.01 -- Create shows the secret once

- GIVEN a gateway creator opens the create modal
- WHEN the user enters the name `release-bot` and cost center `cc-2000` and submits
- THEN the console SHALL send a create request with those values
- AND on `201` the secret dialog SHALL open for `release-bot`
- AND the account list SHALL be refreshed

#### Scenario: WEB-PSA-09.02 -- Invalid cost center is caught before the request

- GIVEN the create modal is open
- WHEN the user enters the cost center `cc 1042/eu` and submits
- THEN the modal SHALL show a summary alert with a link to the Cost center field
- AND the Cost center field SHALL show an error that names the allowed characters
- AND focus SHALL move to the Cost center field
- AND the console SHALL NOT send a create request

#### Scenario: WEB-PSA-09.03 -- Duplicate name from the API

- GIVEN an account named `fleet-bot` exists
- WHEN the user submits the name `Fleet-Bot`
- AND the API returns `409 service_account_name_exists`
- THEN the Name field SHALL show that the name is already used, ignoring letter case
- AND the entered description and cost center SHALL be kept

#### Scenario: WEB-PSA-09.04 -- Identity provider unavailable

- GIVEN the create modal is open with valid entries
- WHEN the API returns `503`
- THEN the modal SHALL show a danger alert that nothing was created and the entries are kept
- AND the submit action SHALL become a retry

---

### Requirement: WEB-PSA-10 -- Cost Center Lookup Link

HyperShell checks only the format of a cost center, so a value can be valid and still wrong (PLAT-PSA, "Data Model"). The Cost center helper text in the create and edit modals SHALL explain that the cost center groups the costs of every gateway the account owns in cost reports, and SHALL state the format rule.

When the runtime configuration contains `cost_center_lookup_url`, the helper text SHALL also contain a link to that URL for finding a cost center. The link SHALL use the external-link treatment: it SHALL open in a new browser tab with `noopener` and `noreferrer`, show the external-link icon (`foundations/icon-status-tokens.md`, `ExternalLinkAltIcon`), and have an accessible name that says it opens in a new tab. When the value is absent, the helper text SHALL show without the link.

The URL SHALL come from the optional BFF setting `COST_CENTER_LOOKUP_URL`. Its value SHALL be an absolute `https` URL with a host, with no user information, whitespace, control characters, or backslashes. A query and a fragment are allowed. The BFF SHALL fail startup when the setting is set and invalid. It SHALL expose a valid value to the browser through the runtime configuration allowlist as `cost_center_lookup_url` (WEB-DPLY-02). The default is unset. The URL SHALL NOT be a literal in browser source.

#### Scenario: WEB-PSA-10.01 -- Configured lookup link

- GIVEN `COST_CENTER_LOOKUP_URL` is `https://finance.example.com/cost-centers`
- WHEN the user opens the create modal
- THEN the Cost center helper text SHALL contain a link to `https://finance.example.com/cost-centers`
- AND the link SHALL open in a new tab and show the external-link icon

#### Scenario: WEB-PSA-10.02 -- No lookup link without configuration

- GIVEN `COST_CENTER_LOOKUP_URL` is unset
- WHEN the user opens the create or edit modal
- THEN the Cost center helper text SHALL show the purpose and the format rule
- AND it SHALL contain no lookup link

#### Scenario: WEB-PSA-10.03 -- Invalid setting stops the BFF

- GIVEN `COST_CENTER_LOOKUP_URL` is `http://finance.example.com/cost-centers`
- WHEN the BFF starts
- THEN startup SHALL fail with an error that names `COST_CENTER_LOOKUP_URL`

---

### Requirement: WEB-PSA-11 -- One-Time Secret Dialog

After a successful create (WEB-PSA-09) or regenerate (WEB-PSA-13), the console SHALL show a large modal that hands over the client secret once:

- The title SHALL name the account and say that it was created, or that this is its new client secret.
- An info alert SHALL say to save the client secret before closing the dialog, that this is the only time HyperShell shows it, and that it is used with the client ID to log in. After a regenerate, the alert SHALL also say that the previous secret has stopped working and that anything still using it must be updated.
- The client ID SHALL be a read-only copyable value with visible copy feedback. It is an identifier, not a command, so it SHALL use PatternFly `ClipboardCopy` (identifier copy in `patterns/command-output.md`). Its copy control and its text SHALL each have a localized accessible name that names the account, for example "Copy client ID for fleet-bot" and "Client ID for fleet-bot".
- The client secret SHALL be hidden by default, SHALL have a named control to reveal and hide it, and SHALL have a named copy control. Copy success and copy failure SHALL be announced through a live region. A revealed secret SHALL NOT be truncated.
- An expandable section, expanded by default, SHALL show how to log in with `hsctl`: save the secret to a file only the user can read, then run `hsctl login --url <API URL> --client-id <client ID> --client-secret-file <file>` (PLAT-PSA-16). It SHALL state that `hsctl` refuses a secret on the command line.
- An expandable section, collapsed by default, SHALL show how to use the account in a CI job: set `HSCTL_URL`, `HSCTL_CLIENT_ID`, and `HSCTL_CLIENT_SECRET` from the CI secret store, then run `hsctl` commands (PLAT-PSA-16).
- The API URL in both commands SHALL be a clearly editable placeholder, because the console cannot supply the public API URL (WEB-UIEX-05). The commands SHALL contain the client ID and SHALL NOT contain the client secret.
- The only footer action SHALL be Done, which closes the dialog. Escape and the close control SHALL also close it.

**Approved departure.** The dialog SHALL NOT have an acknowledgement checkbox and SHALL NOT ask for confirmation when the user closes it or leaves the page. The info alert is the only reminder. This departs from `patterns/one-time-secret.md` by decision of the work item author.

The secret SHALL exist only in the dialog's local component state (WEB-UIEX-05). It SHALL NOT enter a TanStack Query query or mutation cache, the URL, navigation state, application context, browser storage, a domain probe, or a log. Closing the dialog SHALL discard it. The modal SHALL return focus to the control that started the workflow, or to the page heading when that control no longer exists.

#### Scenario: WEB-PSA-11.01 -- Secret is hidden until revealed

- GIVEN the secret dialog is open after a create
- WHEN the dialog renders
- THEN the client secret SHALL be masked
- AND choosing the reveal control SHALL show the full secret
- AND choosing copy SHALL copy the secret and announce success

#### Scenario: WEB-PSA-11.02 -- Closing needs no acknowledgement

- GIVEN the secret dialog is open
- WHEN the user chooses Done without copying the secret
- THEN the dialog SHALL close without a confirmation
- AND the secret SHALL no longer be available anywhere in the console

#### Scenario: WEB-PSA-11.03 -- Secret stays out of shared state

- GIVEN a create returns a client secret
- WHEN the secret dialog is open and after it closes
- THEN the query cache, mutation cache, URL, navigation state, browser storage, and published probes SHALL NOT contain the secret

#### Scenario: WEB-PSA-11.04 -- Regenerated secret says the old one stopped

- GIVEN a regenerate succeeds for `fleet-bot`
- WHEN the secret dialog opens
- THEN its title SHALL say that this is the new client secret for `fleet-bot`
- AND its alert SHALL say that the previous secret has stopped working

#### Scenario: WEB-PSA-11.05 -- Client ID copy names the account

- GIVEN the secret dialog is open after creating `fleet-bot`
- WHEN assistive technology reads the client ID
- THEN the client ID text SHALL have an accessible name that names the client ID and `fleet-bot`
- AND its copy control SHALL have an accessible name that names copying the client ID of `fleet-bot`

---

### Requirement: WEB-PSA-12 -- Edit Platform Service Account

Edit SHALL open a medium modal titled with the account name. It SHALL have the Name, Description, and Cost center fields of WEB-PSA-09, filled with the current values, with the same helper text, client validation, error summary, and focus behavior.

The modal SHALL show an info alert that a cost center change applies from then on and that costs already reported stay under the previous cost center (PLAT-PSA-14).

Save SHALL send only the changed fields as a `PATCH`. A cleared description or cost center SHALL be sent as an empty string, which clears it. The console SHALL map responses as follows: `200` closes the modal, shows a success toast that names the account, and refreshes the list and detail queries; `409 service_account_name_exists` marks Name as already used and states that nothing was changed; `400` shows the API validation message on the matching field; `403` shows the denied-operation message; `404` explains that the account no longer exists and refreshes the list. Every failure SHALL keep the entries.

#### Scenario: WEB-PSA-12.01 -- Rename to a used name

- GIVEN an account named `release-pipeline` exists
- WHEN the user edits `fleet-bot` and saves the name `Release-Pipeline`
- AND the API returns `409 service_account_name_exists`
- THEN the Name field SHALL show that the name is already used
- AND the modal SHALL state that nothing was changed

#### Scenario: WEB-PSA-12.02 -- Clear the cost center

- GIVEN `fleet-bot` has the cost center `cc-1042`
- WHEN the user clears the Cost center field and saves
- THEN the console SHALL send `cost_center` as an empty string
- AND after `200` the table SHALL show the "not set" value for `fleet-bot`

---

### Requirement: WEB-PSA-13 -- Regenerate Secret

Regenerate secret SHALL open a small confirmation modal with a warning icon beside its title (`patterns/destructive-action.md`). The title SHALL name the account. The body SHALL state that:

- the current secret stops working immediately, with no overlap period;
- anything that uses it, such as a CI job, fails until it is updated with the new secret; and
- the client ID, owners, and gateway access do not change, and access tokens issued earlier keep working until they expire.

The confirm action SHALL use the danger treatment and SHALL name the action. Cancel SHALL be the safe action. On `200`, the console SHALL open the secret dialog with the new secret (WEB-PSA-11) and SHALL refresh the account's detail query so that the secret generation time updates. On `409 service_account_not_mutable`, the modal SHALL explain that the account's current status does not allow a new secret and SHALL refresh the account. On `503`, the modal SHALL explain that the secret was not changed and offer a retry. On `403`, it SHALL show the denied-operation message. On `404`, it SHALL explain that the account no longer exists and SHALL refresh the list (source: the `404` handling of WEB-PSA-12 and WEB-PSA-15; the API returns `not_found` for every managed operation).

#### Scenario: WEB-PSA-13.01 -- Confirmation warns that the old secret stops at once

- GIVEN a ready account `fleet-bot`
- WHEN the user chooses Regenerate secret
- THEN the confirmation SHALL state that the current secret stops working immediately with no overlap period
- AND the confirm action SHALL use the danger treatment

#### Scenario: WEB-PSA-13.02 -- New secret is shown once

- GIVEN the regenerate confirmation for `fleet-bot` is open
- WHEN the user confirms and the API returns `200`
- THEN the secret dialog SHALL open with the new secret
- AND the secret generation time on the detail page SHALL update after the dialog closes

---

### Requirement: WEB-PSA-14 -- Disable and Enable

Disable SHALL open a small confirmation modal that names the account. It SHALL state that a disabled account cannot get new tokens, that tokens issued earlier keep working on gateways until they expire, that its gateways keep running, and that its owners, gateway access, and client secret stay unchanged so it can be enabled again without a new secret (PLAT-PSA-12). Disable is reversible, so the confirm action SHALL use the primary treatment, not the danger treatment, and SHALL name the action.

For a repository-managed account (WEB-PSA-25), the Disable modal SHALL replace the client secret statement: it SHALL state that CI runs of the declaring repository get no new tokens for the account, that its owners, gateway access, and federated credentials stay unchanged, and that the repository import does not enable it again, so only an owner or a platform admin can enable it (PLAT-PSA-12, PLAT-PSA-27).

Enable SHALL run without a confirmation. Each Enable SHALL report its own result, also when the user enables a second account before the first request completes.

For both operations, the console SHALL map responses as follows:

| Response | Result |
| --- | --- |
| `200` | A success toast that names the account and the result (disabled, or enabled with its existing client secret; for a repository-managed account, enabled so that CI runs that match its federated credentials can get tokens again); refresh the list and detail queries |
| `202 Accepted` | An info toast that the change was accepted and is still being applied; refresh the queries, which then show the change-being-applied status (WEB-PSA-07) and poll until it converges |
| `409 service_account_not_mutable` | A message that the account's current status does not allow the change; refresh the account |
| `403` | The denied-operation message |
| `404` | A message that the account no longer exists; refresh the list (source: the `404` handling of WEB-PSA-12 and WEB-PSA-15) |

The confirm control SHALL show progress and SHALL be disabled while the request is in flight.

The console SHALL present a failed change as follows:

- **Disable.** The failure message (the same messages) SHALL be an inline danger alert in the Disable modal, which stays open so the user can try again or cancel (`patterns/error-recovery.md`).
- **Enable (approved exception).** Enable is a one-click row action with no dialog and no inline result area next to the row. A failed Enable SHALL be reported with a danger toast, so the user gets immediate feedback and stays in the context of the row. The toast SHALL name the account and the operation in its title, SHALL carry the failure message as recovery guidance (the message the table above gives for the response, or a message to try again in a moment for any other failure), SHALL have a named close action, and SHALL close automatically after the same timeout as the other toasts of the area. It SHALL use the area's live toast group and SHALL NOT take focus (WEB-PSA-23).

This exception applies only to the result of a failed Enable. It does not allow a danger toast for a load error, a toast for a failure that a dialog can show, or a success toast for a failed or partial operation.

#### Scenario: WEB-PSA-14.01 -- Disable is accepted but still converging

- GIVEN a ready account `analytics-sync`
- WHEN the user confirms Disable and the API returns `202`
- THEN the console SHALL show that the change is still being applied
- AND the account SHALL show the change-being-applied status until it becomes `disabled`

#### Scenario: WEB-PSA-14.02 -- Enable without confirmation

- GIVEN a disabled account `payments-ci`
- WHEN the user chooses Enable and the API returns `200`
- THEN a success toast SHALL say that `payments-ci` is enabled and can get tokens again with its existing client secret
- AND the row SHALL show Ready

#### Scenario: WEB-PSA-14.03 -- Account deleted before the change

- GIVEN the disable confirmation for `analytics-sync` is open
- AND another owner deleted `analytics-sync`
- WHEN the user confirms and the API returns `404`
- THEN the console SHALL show that the account no longer exists
- AND the account list SHALL be refreshed

#### Scenario: WEB-PSA-14.04 -- Failed Enable is reported with a danger toast

- GIVEN a disabled account `payments-ci`
- WHEN the user chooses Enable in its row action menu and the API returns `500`
- THEN a danger toast SHALL say that `payments-ci` was not enabled and tell the user to try again
- AND the toast SHALL have a named close action and SHALL close after its timeout
- AND focus SHALL stay on the page, not move to the toast

#### Scenario: WEB-PSA-14.05 -- Failed Disable stays in the modal

- GIVEN the Disable confirmation for `analytics-sync` is open
- WHEN the user confirms and the API returns `500`
- THEN the modal SHALL stay open with an inline danger alert that tells the user to try again
- AND no toast SHALL be shown

---

### Requirement: WEB-PSA-15 -- Delete Platform Service Account

When the user chooses Delete, the console SHALL first load the account's sole-owner gateways (`GET .../gateways?sole_owner=true&size=20`). While this request is in flight, the console SHALL show a loading modal. Based on the result, it SHALL show one of three modals:

1. **Delete blocked.** When `total` plus `hidden_count` is greater than 0, the account is the only owner of at least one gateway (PLAT-PSA-13). The console SHALL show a medium modal with a warning icon. It SHALL say that the account cannot be deleted yet because it is the only owner of the stated number of gateways (`total` plus `hidden_count`), and that deleting it would leave them without an owner. It SHALL list the visible gateways in a table with each gateway's name and the account's role. When `total` is greater than the listed rows, it SHALL state the number of further visible gateways and link to the account's Gateways tab. When `hidden_count` is greater than 0, it SHALL state how many of the gateways the user cannot view. It SHALL give this guidance: add another owner to each gateway, or delete the gateway; for a gateway the user cannot view or does not own, ask a platform admin to add an owner. The only action SHALL close the modal. The modal SHALL NOT offer a delete action.
2. **Delete with gateway access.** Otherwise, the console SHALL load the account's gateways (`GET .../gateways?size=20`). When `total` plus `hidden_count` is greater than 0, the account has a role on at least one gateway. The console SHALL show a medium deletion modal (`patterns/destructive-action.md`) that says the deletion is permanent, removes the client secret, stops anything that uses the account, and cannot be undone. A warning alert SHALL state the number of gateways the account loses access to, and that the gateways and their other users are not affected. A table SHALL list the visible gateways with the account's role on each. The modal SHALL state the number of further visible gateways and the number of gateways the user cannot view, when either is greater than 0.
3. **Plain confirmation.** When the account has no gateway role, the console SHALL show a small deletion modal that says the deletion is permanent, removes the client secret, stops anything that uses the account, and cannot be undone.

The deletion modals SHALL have a warning icon beside the title, a confirm action with the danger treatment that names the action, and Cancel as the safe action. When a gateways request fails, the console SHALL show an error with a retry in the modal and SHALL NOT offer the delete action until the check succeeds.

On confirm, the console SHALL send the delete request and map the response:

| Response | Result |
| --- | --- |
| `204` | Close the modal, show a success toast that names the account and says its client secret and gateway access were removed, and refresh the list. On the detail page, go to the collection page and show the toast there |
| `202 Accepted` | Close the modal, show an info toast that the deletion is in progress, and refresh the list, which shows the Deleting status and polls (WEB-PSA-07) |
| `409 service_account_sole_gateway_owner` | Replace the modal content with the Delete blocked content, built from `gateway_ids` and `hidden_count` of the response; gateway names come from the rows already loaded, and an ID without a loaded row shows the gateway ID |
| `403` | The denied-operation message |
| `404` | Explain that the account no longer exists and refresh the list |
| `503` | Keep the modal open, show a danger alert that nothing was deleted, and change the confirm action to a retry (source: the `503` handling of WEB-PSA-13 and `patterns/error-recovery.md`) |

The `409` handling is a backstop for ownership changes between opening the modal and confirming.

#### Scenario: WEB-PSA-15.01 -- Sole owner of a gateway cannot be deleted

- GIVEN `fleet-bot` is the only owner of `gw-ci`, which the user can view, and of one gateway the user cannot view
- WHEN the user chooses Delete for `fleet-bot`
- THEN the console SHALL show the Delete blocked modal
- AND the modal SHALL say that `fleet-bot` is the only owner of 2 gateways
- AND it SHALL list `gw-ci` and state that 1 gateway is not viewable
- AND it SHALL give the guidance to add an owner or delete the gateway, and to ask a platform admin for a gateway the user cannot view or does not own
- AND it SHALL NOT offer a delete action

#### Scenario: WEB-PSA-15.02 -- Account with gateway roles warns before delete

- GIVEN `release-pipeline` is not the only owner of any gateway
- AND it holds User on `gw-team`, Admin on `payments-gateway`, and a role on 2 gateways the user cannot view
- WHEN the user chooses Delete for `release-pipeline`
- THEN the deletion modal SHALL say that `release-pipeline` loses access to 4 gateways
- AND it SHALL list `gw-team` with role User and `payments-gateway` with role Admin
- AND it SHALL state that 2 gateways are not viewable

#### Scenario: WEB-PSA-15.03 -- Account without gateway roles gets a plain confirmation

- GIVEN `nightly-eval-runner` has no gateway role
- WHEN the user chooses Delete and confirms
- AND the API returns `204`
- THEN a success toast SHALL name `nightly-eval-runner`
- AND the row SHALL no longer appear

#### Scenario: WEB-PSA-15.04 -- Ownership changed before confirm

- GIVEN the deletion modal for `release-pipeline` is open after the checks found no sole ownership
- AND another user then makes `release-pipeline` the only owner of `gw-team`
- WHEN the user confirms the deletion
- AND the API returns `409 service_account_sole_gateway_owner` with `gateway_ids` containing the ID of `gw-team`
- THEN the modal SHALL show the Delete blocked content that lists `gw-team`
- AND the account SHALL remain in the list

#### Scenario: WEB-PSA-15.05 -- Delete while the identity provider is unavailable

- GIVEN the deletion modal for `nightly-eval-runner` is open
- WHEN the user confirms and the API returns `503`
- THEN the modal SHALL stay open with a danger alert that nothing was deleted
- AND the confirm action SHALL become a retry

---

### Requirement: WEB-PSA-16 -- Detail Page Header and Status Alerts

The detail page SHALL follow the detail page pattern (`patterns/detail-page.md`). The header SHALL show the account name as the page heading, the status (WEB-PSA-07) next to it, a line that says this is a platform service account that belongs to the platform and not to one gateway, and the Actions menu (WEB-PSA-08) at the end.

Below the header and above the tabs, the page SHALL show an inline info alert for these statuses:

| Status | Alert content |
| --- | --- |
| `disabled` | The account is disabled and cannot get new tokens; its gateway access, owners, and client secret are kept, so enabling it needs no new secret. For a repository-managed account, the alert SHALL instead say that its gateway access, owners, and federated credentials are kept, and that the repository import does not enable it again. The alert SHALL offer Enable as an action |
| `provisioning` | HyperShell is setting up the account's identity, and connection details appear when it is ready. For a repository-managed account, the alert SHALL instead say that HyperShell is setting up the account's identity, and that CI runs that match its federated credentials can get tokens when it is ready; it SHALL NOT mention connection details or a client secret |
| `degraded` with a pending disable | The disable was accepted and is still being applied; until then the account may still get new tokens |
| `degraded` with a pending enable | The enable was accepted and is still being applied; until then the account may not get new tokens |

A repository-managed account SHALL also show the repository-managed info alert of WEB-PSA-25, below any status alert.

The tabs SHALL be Details, Owners, and Gateways, in that order (`patterns/detail-tab-section.md`). Each tab panel SHALL mount when selected and unmount when left. The Owners and Gateways tabs SHALL load their data only while selected (WEB-GLIS-21). On every tab, the tab content SHALL start one PatternFly medium spacer (`--pf-t--global--spacer--md`) below the bottom border of the tab bar, in every state of the tab, with its inline start edge aligned with the tab bar. This is the tab content spacing of `patterns/detail-tab-section.md`, which the gateway detail page (WEB-GLIS-07) and the platform policy detail view (WEB-PADM-18) also use.

The page SHALL present these states:

| State | Condition | Presentation |
| --- | --- | --- |
| Loading | The account request is in flight | A heading skeleton with a screen reader label, and a named spinner in the body |
| Not found | The account request returns `404` | A full-page empty state that says the account may have been deleted or the user may not be one of its owners, that only owners and platform admins can see a platform service account, and that offers a link back to the collection page |
| Denied | The account request returns `403` | A full-page state with the denied-operation message (WEB-PSA-22) and a link back to the collection page; no retry, because a `403` is not retried |
| Load error | The account request fails otherwise | An inline danger alert with a retry action |
| Access gate | WEB-PSA-01 | The shared route permission gate's Checking, Access check failed, Signed out, or No role state (WEB-AUTH-05) |

These full-page states apply only while no account data is loaded. When a background refetch fails after the account has loaded (for example the refetch after a regenerate, or the 5-second poll of a transitional account), the page SHALL keep the loaded account, its tabs, and any open dialog, and SHALL show an inline warning alert above the tabs: the not found text for a `404`, the denied-operation message without a retry for a `403`, or a retry action for any other failure. An open one-time secret dialog SHALL NOT close because of a refetch failure (WEB-PSA-11).

When a refetch returns `404` or `403`, the account is gone or no longer visible to the user, and asking again cannot change that. The console SHALL then stop the 5-second poll of WEB-PSA-07 and SHALL disable the Actions menu and the Enable action of the status alert, so the user cannot start an action on an account that no longer exists. A later successful refetch restores them.

#### Scenario: WEB-PSA-16.01 -- Disabled account alert offers Enable

- GIVEN `payments-ci` is disabled
- WHEN the user opens its detail page
- THEN an info alert SHALL say that `payments-ci` is disabled and its access, owners, and secret are kept
- AND the alert SHALL offer Enable

#### Scenario: WEB-PSA-16.02 -- Account not visible to the user

- GIVEN user-c is not an owner of `fleet-bot` and is not a platform admin
- WHEN user-c opens the detail URL of `fleet-bot`
- AND the API returns `404`
- THEN the page SHALL show the not found state with a link to the collection page
- AND it SHALL NOT reveal whether the account exists

#### Scenario: WEB-PSA-16.03 -- A failed refetch keeps the one-time secret dialog open

- GIVEN the user regenerated the secret of `fleet-bot` on its detail page and the secret dialog is open
- WHEN the detail refetch fails with `503`
- THEN the secret dialog SHALL stay open with the new secret
- AND the page SHALL show an inline warning that the account could not be refreshed, with a retry action

#### Scenario: WEB-PSA-16.04 -- A deleted account stops polling

- GIVEN the user has the detail page of `fleet-bot` open while its status is `deleting`
- WHEN the delete completes and the next refetch returns `404`
- THEN the page SHALL show the not found warning
- AND the console SHALL stop requesting the account every 5 seconds
- AND the Actions menu SHALL be disabled

#### Scenario: WEB-PSA-16.05 -- Tab content has space below the tab bar

- GIVEN a user opens the detail page of `fleet-bot`
- WHEN the user selects the Details, Owners, and Gateways tabs in turn
- THEN on each tab, the first element of the tab content SHALL start one PatternFly medium spacer below the bottom border of the tab bar
- AND the inline start edge of the tab content SHALL align with the start edge of the tab bar

---

### Requirement: WEB-PSA-17 -- Details Tab

The Details tab SHALL have two sections.

**About** SHALL be a description list with:

| Term | Source | Missing value |
| --- | --- | --- |
| Description | `description` | "Not set" |
| Cost center | `cost_center` | "Not set" |
| Status | `status` (WEB-PSA-07) | Unknown status treatment |
| Platform role | Fixed text: the account can provision gateways, and its gateway roles come from each gateway's access list (PLAT-PSA-02) | Not applicable |
| Created | `created_at` as a localized date and time with the time zone (WEB-I18N-01) | Unknown |
| Secret generated | `secret_generated_at` as a localized date and time with the time zone (WEB-I18N-01) | For a repository-managed account: the account has no client secret (WEB-PSA-25). While `provisioning`: available when provisioning finishes. Otherwise: Unknown |

For a repository-managed account, the Details tab SHALL show the Federated credentials section of WEB-PSA-25 in place of the Connection section.

**Connection** SHALL explain that these values are used with the client secret to get short-lived tokens, and that HyperShell never stores or shows the secret after it is handed over. It SHALL be a description list built from the `connection` object, with no secret:

| Term | Source | Presentation |
| --- | --- | --- |
| Client ID | `connection.client_id` | Read-only copyable value. While `provisioning`: available when provisioning finishes |
| Token endpoint | `connection.token_endpoint` | Read-only copyable value |
| Issuer | `connection.issuer` | Read-only copyable value |
| Management scope | `connection.management_scope` | Text |
| Token lifetime | `connection.access_token_lifetime_seconds` | Localized duration in minutes, with the seconds value |

A missing connection value SHALL show Unknown. Each copy control SHALL have a localized accessible name that names the value, and visible copy feedback.

When the account is not `provisioning` and the client ID is present, the section SHALL show the `hsctl login` command of WEB-PSA-11 as a copyable command block, with the API URL as an editable placeholder and a reference to the client secret file in place of the secret.

#### Scenario: WEB-PSA-17.01 -- Connection values without a secret

- GIVEN a ready account `fleet-bot`
- WHEN the user opens the Details tab
- THEN the Connection section SHALL show the client ID, token endpoint, issuer, management scope, and token lifetime
- AND the page SHALL contain no client secret

#### Scenario: WEB-PSA-17.02 -- Provisioning account

- GIVEN an account with status `provisioning` and no `secret_generated_at`
- WHEN the user opens the Details tab
- THEN Client ID and Secret generated SHALL say that they are available when provisioning finishes
- AND the `hsctl login` command SHALL NOT be shown

---

### Requirement: WEB-PSA-18 -- Owners Tab

The Owners tab SHALL have a section header with a description and a refresh control scoped to the owners query. The description SHALL say that owners can edit, regenerate the secret, disable, and delete the account; that owning it gives no access to its gateways; and that an account always keeps at least one owner. For a repository-managed account (WEB-PSA-25), the description SHALL instead say that the owners come from the repository declaration and change only there, that owners can disable and enable the account, and that owning it gives no access to its gateways, followed by the source file links of WEB-PSA-25.

The tab SHALL show the owners from `GET .../owners` in the shared resource table with these columns: Name (`name`, or `username` when `name` is `null`), User ID (`username`), Added (`created_at` as a localized date, or the localized **Unknown** value when it is missing or invalid; WEB-I18N-01), and a row action menu. The row of the signed-in user, recognized by matching `username` to the session's preferred username, SHALL mark the name as the user's own. The owners list is bounded by the owner maximum (PLAT-PSA-05), so the table SHALL show every owner with no pagination controls, and SHALL sort in the browser by Name, User ID, and Added, the only data columns. The default order SHALL be Name, ascending. The sort SHALL stay in local component state and SHALL NOT be written to the URL (see Approved Departures).

The toolbar SHALL have an Add owner action (WEB-PSA-19). Each row menu SHALL have a Remove owner action (WEB-PSA-19).

- **Last owner.** When the account has exactly one owner, the tab SHALL show an info alert that names the only owner and says to add another owner before removing them. Remove owner SHALL be disabled and focusable, with the reason that an account must keep at least one owner.
- **Owner maximum.** When the account has 20 or more owners, Add owner SHALL be disabled and focusable, with the reason that an account can have at most 20 owners.
- **Repository-managed.** For a repository-managed account, Add owner and every Remove owner action SHALL be disabled and focusable, with the reason that the owners come from the repository declaration (WEB-PSA-25). The last owner alert SHALL NOT be shown for such an account.

The tab SHALL show loading, load error with retry, and refresh states like the other detail tabs (WEB-GLIS-21). It SHALL NOT have an empty state, because an account always has an owner.

#### Scenario: WEB-PSA-18.01 -- Owner details

- GIVEN `fleet-bot` is owned by Ada Lovelace (`alovelace`), the signed-in user, and Lee Okafor (`lokafor`)
- WHEN the user opens the Owners tab
- THEN the table SHALL show both owners with name, user ID, and added date
- AND Ada Lovelace's row SHALL be marked as the user's own

#### Scenario: WEB-PSA-18.02 -- Last owner cannot be removed

- GIVEN `fleet-bot` has one owner
- WHEN the Owners tab renders
- THEN an info alert SHALL say that this person is the only owner
- AND that owner's Remove owner action SHALL be disabled, focusable, and explained

#### Scenario: WEB-PSA-18.03 -- Owner maximum

- GIVEN `fleet-bot` has 20 owners
- WHEN the Owners tab renders
- THEN Add owner SHALL be disabled, focusable, and explained

---

### Requirement: WEB-PSA-19 -- Add and Remove Owners

**Add owner** SHALL open a small modal titled with the account name. The modal SHALL have a required Person field: a PatternFly typeahead over the owner directory (`GET .../owners/directory?search=`, PLAT-PSA-21), modeled on the Add users picker (WEB-ACC-04). The typeahead SHALL debounce input by 250 milliseconds, cancel superseded requests, send the text as a literal, and show loading, no results, and error with retry states. It SHALL accept at most 128 characters, and the API adapter SHALL apply the same limit, so the directory request URL is shorter than 2 KiB (UIS-PERF-02 rule 1). It SHALL list candidates by name and username, including people who never signed in. The Person field is a dialog typeahead picker and SHALL meet `web-console/architecture.spec.md` WEB-UIEX-09, using the shared picker behavior of the gateway management UI package (WEB-PSA-23). Helper text SHALL say what owners can do, that owning gives no access to the gateways, and that service accounts cannot be owners. The submit action SHALL be disabled until a person is selected, because the console knows the request cannot succeed without one (`patterns/form-section.md`, disabled submit). While no person is selected, the Person field SHALL also show visible helper text next to it that says to select an owner. The text SHALL NOT be only a tooltip or only screen-reader text, and it SHALL go away when a person is selected.

On submit, the console SHALL send `POST .../owners` with `{"username": "<selected username>"}` (PLAT-PSA-22) and map the response:

| Response | Result |
| --- | --- |
| `201 Created` | Close the modal, show a success toast that names the person, and refresh the owners query and the list query |
| `200 OK` | Close the modal and show an info toast that the person is already an owner |
| `400 Bad Request` | Keep the modal open and show that service accounts cannot be owners, or the API message |
| `404 user_not_found` | Keep the modal open and show that the person must exist in the directory |
| `409 service_account_owner_limit` | Keep the modal open, show that an account can have at most 20 owners, and refresh the owners query |
| `503` | Keep the modal open and show that the directory is not available, with a retry |
| `403` | The denied-operation message |

**Remove owner** SHALL open a small confirmation modal that names the person and the account, says that the person will no longer be able to manage the account, and says that the account itself and its gateway access do not change. The confirm action SHALL name the action.

When the person is the signed-in user, the confirmation SHALL instead warn in its body that the user is removing their own ability to manage the account. When the user is not a platform admin, it SHALL also say that the account will no longer appear in their list. This follows the reversible self-change confirmation of WEB-ACC-05: the confirm button SHALL use the ordinary PatternFly `primary` variant and the title SHALL have no warning icon. After a successful self-removal by a user who is not a platform admin, the console SHALL go to the collection page and show a success toast.

On `204`, the console SHALL close the modal, show a success toast, and refresh the owners query and the list query. On `409 service_account_last_owner`, it SHALL show that an account must keep at least one owner and refresh the owners query. On `403`, it SHALL show the denied-operation message.

For Add owner and Remove owner, a `404` other than `user_not_found` means that the account no longer exists: the modal SHALL say so and the console SHALL refresh the list query (source: the `404` handling of WEB-PSA-12 and WEB-PSA-15). For Remove owner, the API also returns `404` when the person is no longer an owner (for example another session removed them), so the console SHALL also refresh the account and its owners query; the Owners table then drops the person, or the page shows the not found state of WEB-PSA-16. The modal text cannot tell the two cases apart until the API returns a distinct error code.

#### Scenario: WEB-PSA-19.01 -- Add a person who never signed in

- GIVEN realm user `dana` has never signed in to HyperShell
- WHEN an owner opens Add owner for `fleet-bot`, searches `da`, selects `dana`, and submits
- THEN the console SHALL send `{"username": "dana"}`
- AND on `201` the owners table SHALL include `dana`

#### Scenario: WEB-PSA-19.02 -- Remove yourself

- GIVEN the signed-in user is one of two owners of `fleet-bot` and is not a platform admin
- WHEN the user chooses Remove owner on their own row
- THEN the confirmation SHALL warn that the user removes their own ability to manage `fleet-bot` and that it will leave their list
- AND after confirming and a `204`, the console SHALL go to the collection page

#### Scenario: WEB-PSA-19.03 -- Last owner removal is refused by the server

- GIVEN the owners table was loaded when `fleet-bot` had two owners
- AND another owner was removed since then
- WHEN the user removes the remaining other owner and the API returns `409 service_account_last_owner`
- THEN the modal SHALL show that an account must keep at least one owner
- AND the owners query SHALL be refreshed

#### Scenario: WEB-PSA-19.04 -- Owner already removed elsewhere

- GIVEN the Owners table of `fleet-bot` lists `lokafor`
- AND another session removed `lokafor` since the table loaded
- WHEN the user removes `lokafor` and the API returns `404`
- THEN the console SHALL refresh the account, its owners, and the list
- AND the Owners table SHALL no longer list `lokafor`

#### Scenario: WEB-PSA-19.05 -- The disabled Add action states what is missing

- GIVEN an owner opened **Add owner** for `fleet-bot`
- AND no person is selected
- WHEN the modal renders
- THEN the submit action SHALL be disabled
- AND visible helper text next to the Person field SHALL say to select an owner
- WHEN the owner selects `dana`
- THEN that helper text SHALL go away and the submit action SHALL be enabled

---

### Requirement: WEB-PSA-20 -- Gateways Tab

The Gateways tab SHALL have a section header with a refresh control scoped to the tab's queries, and a description that this lists the gateways the account has a role on, and that access is granted or changed on each gateway's user access tab.

The tab SHALL show one page of `GET .../gateways` (PLAT-PSA-19) in the shared resource table, ordered by the API (gateway name, ascending). The columns SHALL be:

| Column | Source |
| --- | --- |
| Gateway | `items[].name`, as a link to the gateway detail page |
| Role | `items[].role`, as Owner, Admin, or User |
| Ownership | Only owner when `items[].sole_owner` is true; shared with other owners when the role is `owner` and `sole_owner` is false; not an owner otherwise |

The columns SHALL NOT be sortable, because the API does not sort this list (see Approved Departures). Pagination controls SHALL appear above and below the table, with page sizes 10, 20, 50, and 100 and a default of 20. The page and the page size SHALL be kept in the `gateways-page` and `gateways-size` URL parameters (WEB-PSA-02). When a response has no rows but a `total` above 0 (the selected page is now past the end, for example after roles were removed and the user refreshed), the tab SHALL show loading and replace the URL state with the last page, as the collection page does (source: WEB-PSA-06.05).

When `hidden_count` is greater than 0, the tab SHALL state below the table how many other gateways the account has access to that the user cannot view, and that a platform admin can give details. The text SHALL disclose nothing else about those gateways.

The tab SHALL also request `GET .../gateways?sole_owner=true&size=20`. When its `total` plus `hidden_count` is greater than 0, the tab SHALL show an info alert above the table that the account is the only owner of that number of gateways, that it cannot be deleted until each has another owner or is deleted, and how many of them the user cannot view.

When `total` is 0 and `hidden_count` is greater than 0, the tab SHALL NOT show the empty state. It SHALL show the hidden-count statement, which tells the user that a platform admin can give details (source: this requirement's empty-state condition and PLAT-PSA-19).

When the sole-owner request fails, the tab SHALL show an inline warning alert with a retry action that says the console could not check whether the account is the only owner of a gateway. It SHALL NOT treat the failure as "no sole ownership".

When `total` and `hidden_count` are both 0, the tab SHALL show a small empty state that says the account has no gateway access yet, that it can provision its own gateways, and that a gateway's owner or admin can grant it access to an existing gateway. The tab SHALL show loading, load error with retry, and refresh states like the other detail tabs.

#### Scenario: WEB-PSA-20.01 -- Visible gateways and a hidden count

- GIVEN `fleet-bot` holds roles on 4 gateways the user can view and 2 gateways the user cannot view
- WHEN the user opens the Gateways tab
- THEN the table SHALL list the 4 visible gateways with their roles and ownership
- AND the tab SHALL state that the account has access to 2 other gateways the user cannot view
- AND the page SHALL contain no name or ID of the 2 hidden gateways

#### Scenario: WEB-PSA-20.02 -- Sole ownership notice

- GIVEN `fleet-bot` is the only owner of `gw-ci` and of one gateway the user cannot view
- WHEN the user opens the Gateways tab
- THEN an info alert SHALL say that `fleet-bot` is the only owner of 2 gateways and cannot be deleted until each has another owner or is deleted
- AND the `gw-ci` row SHALL show Only owner

#### Scenario: WEB-PSA-20.03 -- No gateway access

- GIVEN a new account with no gateway role
- WHEN the user opens the Gateways tab
- THEN the tab SHALL show the empty state that the account has no gateway access yet

#### Scenario: WEB-PSA-20.04 -- Only hidden gateways

- GIVEN `fleet-bot` holds a role only on 2 gateways the user cannot view
- WHEN the user opens the Gateways tab
- THEN the tab SHALL NOT show the "no gateway access" empty state
- AND it SHALL state that the account has access to 2 gateways the user cannot view and that a platform admin can give details

#### Scenario: WEB-PSA-20.05 -- Sole-owner check failure is shown

- GIVEN the gateways request succeeds and the sole-owner request fails with `503`
- WHEN the user opens the Gateways tab
- THEN the tab SHALL show a warning that it could not check sole ownership, with a retry action

#### Scenario: WEB-PSA-20.06 -- A Gateways page after the last page moves to the last page

- GIVEN the user is on page 3 (20 per page) of the 45 gateways of `fleet-bot`
- AND roles on 5 of those gateways were removed since then
- WHEN the user selects the tab's refresh control and the API returns no rows with a `total` of 40
- THEN the tab SHALL show page 2 with its gateways
- AND it SHALL NOT show an empty table body

---

### Requirement: WEB-PSA-21 -- Server-State Freshness

The area SHALL load server state through the console's shared TanStack Query client, with query keys that include the account ID and every request parameter, and with request cancellation through abort signals.

- The list query SHALL keep the previous rows while a new page, sort, or filter loads.
- Each detail-tab query SHALL have a 5-second stale time and SHALL run only while its tab is selected (WEB-GLIS-21).
- A successful create, edit, regenerate, disable, enable, or delete SHALL invalidate the list query and the affected account's detail query.
- A successful owner add or remove SHALL invalidate the account's owners query and the list query, because list items carry owners (PLAT-PSA-20).
- A refresh control SHALL refetch only the queries of its own region.
- Transitional statuses SHALL poll as WEB-PSA-07 requires.
- A failed query SHALL be retried at most once, and SHALL NOT be retried after `403` or `404`.

#### Scenario: WEB-PSA-21.01 -- Mutation refreshes the views

- GIVEN the detail page of `fleet-bot` is open on the Owners tab
- WHEN the user adds an owner and the API returns `201`
- THEN the owners query and the account list query SHALL be invalidated
- AND the owners table SHALL show the new owner without a page reload

---

### Requirement: WEB-PSA-22 -- Hexagonal Boundary, Probes, and Shared Components

The area's workflows SHALL be application-owned operations on an application port named in domain language, for example `listPlatformServiceAccounts`, `getPlatformServiceAccount`, `createPlatformServiceAccount`, `updatePlatformServiceAccount`, `regeneratePlatformServiceAccountSecret`, `disablePlatformServiceAccount`, `enablePlatformServiceAccount`, `deletePlatformServiceAccount`, `listPlatformServiceAccountGateways`, `listPlatformServiceAccountOwners`, `searchPlatformServiceAccountOwnerDirectory`, `addPlatformServiceAccountOwner`, and `removePlatformServiceAccountOwner`. React, TanStack Query, routing, the generated SDK, and the BFF SHALL stay outside the application core (`standards/ui/hexagonal-architecture.spec.md`).

The host API adapter SHALL map the PlatformServiceAccount endpoints to domain types. It SHALL map transport errors to typed operation errors: `403` to denied, `404` to not found, `409` to conflicted with the API error code, and `400` to invalid with the API message. It SHALL map the `409 service_account_sole_gateway_owner` body to a typed value with the visible gateway IDs and the hidden count. It SHALL map `repository_id`, `repository_url`, `source_path`, `source_commit_sha`, and `federated_credentials` of each account, with every subject key including the list `events`, into the domain account type (WEB-PSA-25). The domain create and update inputs SHALL have no federated credential field, and the adapter SHALL never put `federated_credentials` into a request body, so no console path can send it (PLAT-PSA-24).

Every operation SHALL run through the shared use-case executor, so that each invocation publishes exactly one started fact and one terminal fact (succeeded, failed, cancelled, denied, or conflicted), and each API attempt publishes its dependency facts, through the fan-out probe port (`standards/ui/domain-observability.spec.md`). New action values SHALL be added to the action catalog and kept in agreement with the probe schema. No probe, log, or error SHALL contain a client secret. No `console.*` call or vendor telemetry SHALL appear in production code.

The area SHALL reuse existing components in this order: canonical HyperShell components, then PatternFly 6 components. It SHALL reuse the shared resource table, the shared status component, the editable command block, and the secret field and copy behavior of the gateway service account handoff. When the area needs a shared component that `packages/gateway-management-ui` does not export, the package SHALL export it rather than the host copy it (WEB-PKG-04). The area SHALL NOT use raw HTML injection (`make check-forbidden-dom-injection`).

#### Scenario: WEB-PSA-22.01 -- A refused delete publishes one conflicted fact

- WHEN a delete operation runs and the API returns `409 service_account_sole_gateway_owner`
- THEN exactly one started fact and one terminal conflicted fact SHALL be published
- AND the adapter SHALL return a typed refusal with the gateway IDs and the hidden count

---

### Requirement: WEB-PSA-23 -- Localization, Accessibility, and Responsive Behavior

All user-visible text in the area, including the navigation entry, titles, intro text, column headers, filter labels, status labels, action names, helper text, alerts, toasts, and empty, loading, and error states, SHALL be defined as React Intl message descriptors and extracted into the web-console locale catalog (`standards/ui/content-localization.spec.md`). Account names, gateway names, and person names SHALL be passed to messages as values, not concatenated into translated text. Counts SHALL use plural-aware messages.

The area SHALL meet the accessibility baseline (`standards/ui/accessibility.spec.md`):

- Every modal SHALL move focus into the modal when it opens and SHALL return focus to the control that opened it, or to the page heading when that control no longer exists. For a row action, the control that opened the modal is the row's action menu toggle. When a delete removes the row only after the list refetch completes, the console SHALL move focus to the page heading at that point.
- Every icon-only control SHALL have an accessible name. Every row action menu SHALL name its row.
- Status SHALL never be shown by color or icon alone.
- Toasts SHALL use a live region and SHALL NOT take focus.
- Form errors SHALL be associated with their fields, and the error summary SHALL link to the invalid fields.
- A typeahead inside a modal, such as the Person field of Add owner (WEB-PSA-19), SHALL meet the dialog typeahead picker behavior of `web-console/architecture.spec.md` WEB-UIEX-09. Its options SHALL stay reachable by assistive technologies and SHALL NOT be cut off while the modal is open and changes. The user SHALL be able to move through the options with ArrowUp and ArrowDown, select one with Enter, and close the menu with Escape without closing the modal, and a screen reader SHALL announce the focused option. The area SHALL use the shared picker hook or component and `modalMenuAppendTo` that the gateway management UI package exports.

At narrow widths, the tables SHALL use the responsive table treatment with each row's action menu kept available, and commands and copyable values SHALL remain usable without page-level horizontal overflow (`foundations/responsive-behavior.md`).

#### Scenario: WEB-PSA-23.01 -- Focus returns after a dialog

- GIVEN the user opens the row action menu of `fleet-bot` and chooses Edit
- WHEN the user cancels the modal
- THEN focus SHALL return to the row action menu toggle of `fleet-bot`

#### Scenario: WEB-PSA-23.02 -- Focus moves to the heading after a row delete

- GIVEN the user chooses Delete in the row action menu of `fleet-bot` on the collection page
- WHEN the user confirms, the API returns `204`, and the list refetch no longer returns `fleet-bot`
- THEN focus SHALL move to the page heading
- AND focus SHALL NOT be left on the document body

#### Scenario: WEB-PSA-23.03 -- Owner candidates are reachable by assistive technologies

- GIVEN the Add owner modal of `fleet-bot` is open
- WHEN the user searches the Person field for `da` and the directory returns `Dana Diaz`
- THEN `Dana Diaz` SHALL be exposed to assistive technologies as an option
- AND a screen reader SHALL be able to reach and select it

#### Scenario: WEB-PSA-23.04 -- Add an owner with the keyboard only

- GIVEN the Add owner modal of `fleet-bot` is open and focus is in the Person field
- WHEN the user types `da`, the directory returns `Dana Diaz`, and the user presses ArrowDown
- THEN `Dana Diaz` SHALL be the focused option and SHALL be announced with the username
- WHEN the user presses Enter
- THEN `Dana Diaz` SHALL be selected, the menu SHALL close, and the submit action SHALL be enabled
- AND the modal SHALL stay open, with no `POST .../owners` request sent
- WHEN the user opens the menu again and presses Escape
- THEN the menu SHALL close and the modal SHALL stay open with `Dana Diaz` selected

---

### Requirement: WEB-PSA-25 -- Repository-Managed Accounts

An account is repository-managed when `repository_id` is set: a registered `Repository` declared it in its `.hypershell` root, and the import wrote it (PLAT-PSA-27). A repository-managed account has no client secret, and its federated credentials let that repository's own CI act as it (PLAT-PSA-23, PLAT-PSA-24). Every account that the console creates is REST-created and has a client secret. The console SHALL decide this state from `repository_id` only. It SHALL NOT infer it from the account name, the status, or `federated_credentials`.

For a repository-managed account the console SHALL show:

- **Repository alert.** Below the header and any status alert, the detail page SHALL show an inline info alert. It SHALL say that the account is declared in a repository and is changed there, that its owners come from that declaration, that it has no client secret, and that its owners and platform admins can still disable and enable it. The alert SHALL show `repository_url` as an external link that opens in a new tab, with an accessible name that names the repository. When `repository_url` is `null`, the alert SHALL say that the repository is unknown and show no link (`foundations/content-and-data.md`).
- **Actions.** Edit, Delete, and Regenerate secret SHALL be disabled and focusable in the row and detail menus (WEB-PSA-08). Edit and Delete SHALL give the reason that the account is managed by its repository. Regenerate secret SHALL give the reason that the account has no client secret and CI uses its federated credentials. Add owner and Remove owner SHALL be disabled and focusable in the same way, with the reason that the owners come from the repository declaration (WEB-PSA-18). Disable, Enable, and Manage owners SHALL stay available.
- **Secret generated.** The Details tab SHALL show "Secret generated" as a statement that the account has no client secret, not as Unknown (WEB-PSA-17).
- **Federated credentials section.** The Details tab SHALL show a Federated credentials section in place of the Connection section. The section description SHALL say that CI runs of the declaring repository whose tokens match one of these credentials get short-lived tokens for the account from the HyperShell CI token broker, and that no client secret exists. It SHALL also say that a GitHub credential with no event list accepts only push, scheduled, and manually dispatched runs (`push`, `schedule`, `workflow_dispatch`), and that `pull_request_target` runs never get a token (`platform/data-model.spec.md`, PLAT-DATA-25 "Event rule"). The section SHALL list `federated_credentials` in the shared resource table, without paging and in API order, with these columns: Name (`name`), Provider (`provider`), and Subject (each key that `subject` sets, shown as its localized claim label and its value, one per line). The Subject keys are `repository`, `project_path`, `ref`, `environment`, `workflow_ref`, `ref_protected`, and `events` (`platform/data-model.spec.md`, PLAT-DATA-25), and the column SHALL show them in that order. The boolean `ref_protected` SHALL show as a localized yes or no value, never as the raw `true` or `false`. The `environment` line SHALL state, in localized text, that the credential requires the named environment, with the name as literal text (for example: requires environment `fullsend`), because the broker gives a token only to a job that runs in that environment (`platform/ci-trust-ext-api.spec.md`, PLAT-CITR-26). The `events` line SHALL show its localized claim label and the event names as literal text in API order, joined with the localized list separator. Event names SHALL NOT be translated. A key that `subject` does not set SHALL NOT appear. A key that the console does not know SHALL show with the key name as its label and its value as text, so that no part of the matcher is hidden. Values SHALL be text that the user can select; they SHALL NOT be links. The Subject column SHALL use the shared subject presentation component that the CI trusts tab of a gateway also uses (`web-console/gateway-ci-trusts.spec.md`, WEB-CIT-03). The section SHALL NOT show the `hsctl login` command.
- **No credentials.** The API returns 1 to 20 federated credentials for a repository-managed account. When the list is still empty, the section SHALL show an empty state that says no CI run can act as the account until the repository declaration lists a federated credential (`patterns/empty-state.md`).
- **Disable and enable.** The Disable modal, the Enable success toast, and the disabled status alert SHALL use the repository-managed content of WEB-PSA-14 and WEB-PSA-16. They SHALL NOT mention a client secret.
- **Provisioning alert.** The `provisioning` status alert SHALL use the repository-managed content of WEB-PSA-16. It SHALL NOT mention connection details or a client secret, because a repository-managed account has no Connection section.
- **Owners tab description.** The Owners tab SHALL use the repository-managed description of WEB-PSA-18.
- **API refusals.** When an Edit, Delete, or owner change still returns `409 service_account_managed_by_repository`, or a regenerate returns `409 service_account_federation_only`, the open dialog SHALL say that the account is managed by its repository and has no client secret, as applicable, and the console SHALL refresh the account.
- **Source file links.** Each place where the console tells the user to change the account in its repository SHALL show the source file links of WEB-UIEX-10 for the account (its `source_path` and `source_commit_sha`, and its `Repository`): the repository alert, after its text; the Owners tab description (WEB-PSA-18); the empty state of the Federated credentials section; and the alert of the `409 service_account_managed_by_repository` refusal in an open dialog. The links SHALL follow the states of WEB-UIEX-10, so a user who cannot read the `Repository` sees the text of each place without a path or links. The repository alert SHALL keep its link to `repository_url` in every state, because the account representation carries it (PLAT-DATA-41, "References from other resources"). The collection page SHALL NOT read the `Repository` of a row. The reason of a disabled action (Edit, Delete, Add owner, Remove owner) is the description of a disabled control and SHALL stay text without a link, because a tooltip cannot hold a control that the user can reach (`standards/ui/accessibility.spec.md`; WCAG 1.4.13); the repository alert on the same page has the links.

The console SHALL NOT create, edit, or remove federated credentials, and SHALL offer no control that sends `federated_credentials` to the API (PLAT-PSA-24). The create form SHALL keep creating REST-created accounts with a client secret (WEB-PSA-09).

All new text SHALL follow WEB-PSA-23. Each disabled action SHALL keep the focusable disabled item behavior of WEB-PSA-08.

Sources for the states that the work item does not show: the disabled menu item with a visible reason (WEB-PSA-08, `patterns/collection-table.md`), the inline info alert of WEB-PSA-16 (`patterns/inline-status.md`), the bounded owners table of WEB-PSA-18, the empty state pattern (`patterns/empty-state.md`), the missing-value rule (`foundations/content-and-data.md`), the disable and import rules of PLAT-PSA-12 and PLAT-PSA-27 for the Disable, Enable, and disabled alert content, the provisioning of an imported account as PLAT-PSA-01 defines (PLAT-PSA-27) and the Federated credentials section of this requirement for the provisioning alert content (WEB-PSA-17), the subject keys of PLAT-DATA-25 and the required environment of PLAT-CITR-26 for the Subject column, and the states of WEB-UIEX-10 for the source file links.

#### Scenario: WEB-PSA-25.01 -- Repository-managed account offers no secret action

- GIVEN `fullsend-hosted` has `repository_id` set and is `ready`
- WHEN the user opens its row action menu
- THEN Regenerate secret SHALL be disabled, focusable, and explained as the account having no client secret
- AND Edit and Delete SHALL be disabled, focusable, and explained as managed by its repository
- AND Disable SHALL be available

#### Scenario: WEB-PSA-25.02 -- Details tab lists federated credentials

- GIVEN `fullsend-hosted` has `repository_id` set and the credential `fullsend-main` for provider `github-actions` with the subject `repository`, `environment`, and `workflow_ref`
- WHEN the user opens the Details tab
- THEN a Federated credentials section SHALL list `fullsend-main` with its provider and the three subject values
- AND the page SHALL show no Connection section, no `hsctl login` command, and no client secret
- AND Secret generated SHALL say that the account has no client secret

#### Scenario: WEB-PSA-25.03 -- Repository alert and owners

- GIVEN `fullsend-hosted` has `repository_id` set and `repository_url` `https://github.com/openshift-online/hypershell`
- WHEN its owner opens the detail page
- THEN an info alert SHALL say that the account is managed by that repository, with an external link to it
- AND on the Owners tab, Add owner and Remove owner SHALL be disabled, focusable, and explained

#### Scenario: WEB-PSA-25.04 -- Unknown repository

- GIVEN `fullsend-hosted` has `repository_id` set and `repository_url` `null`
- WHEN its owner opens the detail page
- THEN the info alert SHALL say that the repository is unknown and show no link

#### Scenario: WEB-PSA-25.05 -- Managed refusal from the API

- GIVEN the user submits a change to `fullsend-hosted` from a page that has not refreshed the account yet
- WHEN the API returns `409 service_account_managed_by_repository`
- THEN the open dialog SHALL say that the account is managed by its repository
- AND the console SHALL refresh the account

#### Scenario: WEB-PSA-25.06 -- REST-created account is unchanged

- GIVEN `fleet-bot` has `repository_id` `null`
- WHEN the user opens its detail page
- THEN the page SHALL show the Connection section and no repository alert
- AND Edit, Delete, Regenerate secret, Add owner, and Remove owner SHALL follow their existing rules

#### Scenario: WEB-PSA-25.07 -- Disable and enable a repository-managed account

- GIVEN the ready repository-managed account `fullsend-hosted`
- WHEN its owner chooses Disable
- THEN the confirmation SHALL say that CI runs of the repository get no new tokens, that its federated credentials are kept, and that the repository import does not enable it again
- AND the confirmation SHALL NOT mention a client secret
- AND after the account becomes `disabled`, the detail page status alert SHALL say that its federated credentials are kept and SHALL offer Enable
- AND when the owner chooses Enable and the API returns `200`, the success toast SHALL say that matching CI runs can get tokens again and SHALL NOT mention a client secret

#### Scenario: WEB-PSA-25.08 -- Subject values of a federated credential

- GIVEN `fullsend-hosted` has the credential `gl-main` whose `subject` sets `project_path` `acme/app` and `ref_protected` `true`
- WHEN the user opens the Details tab
- THEN the Subject cell of `gl-main` SHALL show the project path `acme/app` and a localized yes value for the protected ref
- AND it SHALL show no line for `repository`, `ref`, `environment`, `workflow_ref`, or `events`

#### Scenario: WEB-PSA-25.09 -- Provisioning alert of a repository-managed account

- GIVEN the repository-managed account `fullsend-hosted` has the status `provisioning`
- WHEN the user opens its detail page
- THEN the status alert SHALL say that HyperShell is setting up the account's identity and that CI runs that match its federated credentials can get tokens when it is ready
- AND the alert SHALL NOT mention connection details or a client secret

#### Scenario: WEB-PSA-25.10 -- Required environment and listed events

- GIVEN `fullsend-hosted` has the credential `fullsend-main` whose `subject` sets `repository` `openshift-online/hypershell`, `environment` `fullsend`, and `events` `[issues, push, schedule, workflow_dispatch, workflow_run]`
- WHEN the user opens the Details tab
- THEN the Subject cell of `fullsend-main` SHALL show a line that says the credential requires the environment `fullsend`
- AND it SHALL show the events line with `issues`, `push`, `schedule`, `workflow_dispatch`, and `workflow_run` in that order, untranslated
- AND the console SHALL offer no control that changes either value

#### Scenario: WEB-PSA-25.11 -- Source file links of a repository-managed account

- GIVEN `fullsend-hosted` has `repository_id` R1, `source_path` `.hypershell/base/platform/fullsend-hosted-psa.yaml`, and `source_commit_sha` C1, and R1 has `forge_full_name` `openshift-online/hypershell` and `forge_default_branch` `main`
- AND the signed-in owner of `fullsend-hosted` is an owner of R1
- WHEN the owner opens the detail page of `fullsend-hosted`
- THEN the repository alert SHALL show `.hypershell/base/platform/fullsend-hosted-psa.yaml`, a link that views it at C1, and a link that edits it on `main` (WEB-UIEX-10.01)
- AND the Owners tab description SHALL show the same path and links
- AND the disabled Add owner action SHALL keep its reason as text without a link
- AND when the account has no federated credentials, the empty state of the Federated credentials section SHALL show the same path and links

#### Scenario: WEB-PSA-25.12 -- A repository-managed account without repository access

- GIVEN `fullsend-hosted` of WEB-PSA-25.11, and the signed-in owner of `fullsend-hosted` is not an owner or the registrant of R1 and is not a platform admin
- WHEN the owner opens the detail page, and the read of R1 returns `404`
- THEN the repository alert SHALL keep its text and its link to `repository_url`
- AND the page SHALL show no source path and no link to a file of R1
- AND the console SHALL NOT read R1 from the collection page

---

### Requirement: WEB-PSA-24 -- Verification

The area SHALL have component and use-case tests, run against fake adapters, for:

- the navigation entry and the access gate for `gateway:creator`, `platform:admin`, and a user with neither role;
- the collection table, including the platform admin Owners column, the status mapping (including `degraded` with each pending change, `disabled`, `error`, and an unknown value), server-side search and filters, sort, URL state with invalid values, and the empty, filtered empty, loading, and error states;
- action availability by status;
- create, including client validation, `409 service_account_name_exists`, `400`, `503`, and an unknown outcome;
- the cost center lookup link with and without `cost_center_lookup_url`;
- the secret dialog, including reveal, copy success and failure, regenerated text, and the absence of the secret from the query cache, URL, and probes;
- edit, regenerate, disable and enable with `200` and `202`, and the three delete outcomes with the `409 service_account_sole_gateway_owner` backstop;
- repository-managed accounts (WEB-PSA-25): action availability, the Federated credentials section with and without credentials, the Subject presentation including `ref_protected`, the required-environment line, the `events` list, the event list sentence of the section description, and an unknown key, the repository alert with and without `repository_url`, the source file links of each place of WEB-PSA-25 with a source path, without one, and for a user who cannot read the `Repository`, the repository-managed Disable modal, Enable toast, disabled and provisioning alerts, and Owners tab description, a REST-created account without change, the absence of any control that sends `federated_credentials`, and the `409 service_account_federation_only` and `409 service_account_managed_by_repository` responses;
- the detail page states and status alerts, the Details tab during provisioning, the Owners tab with the last owner, the owner maximum, add, and self-removal, and the Gateways tab with a hidden count, sole ownership, and no gateways;
- the Person field of Add owner as WEB-UIEX-09 requires: options that stay exposed to assistive technologies after the modal renders again with the menu open, ArrowUp and ArrowDown with `aria-activedescendant`, selection with Enter, skipped status options, Escape that closes the menu before the modal, Tab that closes the menu without a selection change, and Enter that never submits the modal; and
- probe emission: one started and one terminal fact per operation, including denied and conflicted.

The host API adapter SHALL have contract tests for every endpoint and error code in this specification. The BFF SHALL have configuration tests for `COST_CENTER_LOOKUP_URL` (unset, valid, and invalid values).

The collection page and the detail page SHALL have production Storybook stories for the states named in the design reference, and SHALL pass the web-console checks, including accessibility. The collection page and the Gateways tab SHALL each have a high-volume test with a fixture of at least 500 related items (500 accounts; an account with a role on 500 gateways) that asserts the cold-load request count, the rows transferred, and a longest request URL shorter than 2 KiB (UIS-PERF-02). The collection test SHALL use the longest search and cost center that the console accepts and SHALL measure the URL that the API adapter builds. The adapter contract tests SHALL show that over-long search, cost center, and owner directory input still gives a URL shorter than 2 KiB.

#### Scenario: WEB-PSA-24.01 -- High-volume Gateways tab stays bounded

- GIVEN an account holds a role on 500 gateways
- WHEN the Gateways tab cold-loads with the default page size
- THEN the console SHALL issue one gateways request and one sole-owner request, each with `size=20`
- AND it SHALL transfer at most 40 gateway rows
- AND every request URL SHALL be shorter than 2 KiB
