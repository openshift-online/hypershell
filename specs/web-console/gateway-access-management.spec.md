# Gateway Access Management Console Specification

**Date:** 2026-10-05 (platform service accounts added 2026-12-08)
**Status:** Draft
**Applies to:** `packages/gateway-management-ui` (gateway detail pages, application ports, probes), `components/web-console` (host routes, API adapter, composition root, BFF)
**Parent:** `web-console/architecture.spec.md` -- console stack and trust boundaries
**Related:** [Issue #976](https://github.com/openshift-online/hypershell/issues/976) - default-workspace UI feedback and opt-out; [Issue #1381](https://github.com/openshift-online/hypershell/issues/1381) - asynchronous default-workspace membership (GTW-ACC-19); [Issue #1517](https://github.com/openshift-online/hypershell/issues/1517) - the inline spinner and outcome toasts that report that membership in the table; [Issue #1253](https://github.com/openshift-online/hypershell/issues/1253) - platform service accounts in gateway access; [Issue #1317](https://github.com/openshift-online/hypershell/issues/1317) - keyboard and assistive technology access to the dialog typeahead pickers; `web-console/architecture.spec.md` (WEB-UIEX-09) -- the shared behavior of typeahead pickers in dialogs; `platform/gateway-access-management.spec.md` -- the access API, roles, directory search, client ID lookup (GTW-ACC-16), and last-owner protection this surface consumes; `platform/platform-service-accounts.spec.md` (PLAT-PSA-06, PLAT-PSA-09, PLAT-PSA-10) -- platform service account visibility, grants, and default-workspace membership; `web-console/platform-service-accounts.spec.md` (WEB-PSA) -- the platform service accounts area that account names link to; `platform/default-workspace-membership-bootstrap.spec.md` -- default-workspace membership and visibility; `standards/ui/hexagonal-architecture.spec.md`, `standards/ui/patternfly.spec.md`, `standards/ui/domain-observability.spec.md`, `standards/ui/interaction.spec.md`, `standards/ui/content-localization.spec.md`, `standards/ui/accessibility.spec.md`, `standards/ui/trust-performance.spec.md` (UIS-PERF-02)
**Design reference:** `specs/web-console/mockups/gateways/gateway-detail.stories.tsx` -- `UserAccess`, `UserAccessWorkspaceFilter`, and `AddUsers` (design intent, not a contract). The platform service account states are in this interactive mockup (design intent, not a contract):

```markdown
Mockup: specs/web-console/mockups/gateways/gateway-detail.stories.tsx
Mockup source: kdoberst/hypershell branch mockups/platform-service-accounts
```

Its story names are the state vocabulary for platform service accounts on this tab: User access service account filter, Grant access to service account, Grant access service account selected, Grant access pasted client ID, Grant access pasted client ID unavailable, Grant access client ID not found, Remove service account access, and Add users (the Grant access dialog with Person selected). The mockup shows the whole page; only the regions that WEB-ACC-02, WEB-ACC-03, WEB-ACC-04, WEB-ACC-06, WEB-ACC-12, and WEB-ACC-13 describe are part of this specification.

---

## Purpose

Define the **Manage access** tab on the gateway details page (labeled **User access**, WEB-GLIS-16): a console surface where a gateway's administrators see who has access to the gateway, change or revoke that access, and grant access to people from the Keycloak realm directory and to platform service accounts.

This surface is a presentation and workflow layer over the gateway access API (`platform/gateway-access-management.spec.md`). It introduces no new authorization logic; the server is authoritative. It is structurally a sibling of the existing Gateway service accounts tab and SHALL reuse the same ports, table, query, and dialog patterns rather than introducing new ones.

## Terminology

- **Person** is a human user from the Keycloak realm directory.
- **Platform service account** is the console name for a PlatformServiceAccount (`web-console/platform-service-accounts.spec.md`, Terminology). Its account user can hold a gateway role like a person (PLAT-PSA-09). On this tab the console SHALL call it a platform service account in prose. The compact row and "Created by" marker MAY read "Service account", because it sits next to a name and the type filter and the Grant access dialog name the full term.
- **Gateway service account** is an OpenShellGatewayServiceAccount, managed on the gateway's Gateway service accounts tab (WEB-GLIS-28). It never appears in the access list.
- **Subject** is the person or platform service account that a grant names.

## Data Sources

Every value, list, and count on this tab comes from the API (UIS-PERF-02). The console SHALL NOT compute a count from fetched rows and SHALL NOT issue a request per row.

| View element | Source | Page size |
| --- | --- | --- |
| Access table rows and total, including platform service account rows | `GET /api/hypershell/v1/gateways/{gateway_id}/access` (`page`, `size`, `search`, `role`, `type`, `workspace`, `sort`, `order`; `total`) (GTW-ACC-03) | 20 by default; options 10, 20, 50, 100 |
| Platform service account marker, client ID, and name link | `service_account_id`, `client_id`, and `can_view_service_account` on each access row (GTW-ACC-03) | Not applicable |
| Pending default-workspace membership of each `user` row (the inline spinner) and the toast for its observed outcome | `default_workspace` on each access row (GTW-ACC-03, GTW-ACC-19); the current page is refetched every 3 seconds while a row on it is `pending` (WEB-ACC-05) | Not applicable |
| Default-workspace state in the grant result | `default_workspace` in the grant response (GTW-ACC-04), then, only while it is `pending`, the access list searched by the grantee's username (WEB-ACC-05) | 10 |
| Person candidates in the Grant access dialog | `GET .../gateways/{gateway_id}/access/directory?search=` (GTW-ACC-09) | Server-capped result set |
| Platform service account options in the Grant access dialog | `GET /api/hypershell/v1/platform_service_accounts` (`search`, `sort=name`, `order=asc`, `size=20`): the accounts the caller can see under PLAT-PSA-06 | 20; no further pages are fetched |
| Found account, its status, and whether it already has access | `GET .../gateways/{gateway_id}/access/service_account?client_id=` (GTW-ACC-16) | One account |
| Access controls | `can_manage_access` and `can_manage_owners` capabilities of the access list (GTW-ACC-08) | Not applicable |

## Requirements

### Requirement: WEB-ACC-01 -- Manage Access Tab

The gateway details page SHALL present a **Manage access** tab adjacent to the **Connection** tab. The tab SHALL be available to any user with access to the gateway; management controls within it SHALL follow WEB-ACC-07.

The tab SHALL be registered in the gateway detail tab set and participate in the existing `?tab=` URL routing and the tab aria-label enumeration. The tab content SHALL mount when selected (consistent with other detail tabs) and SHALL gate its data loading on being active.

#### Scenario: WEB-ACC-01.01 -- Tab appears next to Connection

- GIVEN a user opens a gateway they can access
- WHEN the gateway details page renders
- THEN a **Manage access** tab SHALL appear next to **Connection**
- AND selecting it SHALL load the access list for that gateway

---

### Requirement: WEB-ACC-02 -- Access Table

The Manage access tab SHALL render the gateway's access grants in the canonical shared resource table (PatternFly 6; reuse `ResourceTable`, do not fork a new table).

Each row SHALL show:

| Column       | Source (GTW-ACC-03)                                                                |
| ------------ | ---------------------------------------------------------------------------------- |
| Name         | `name` (display name); for a platform service account row, the current account name followed by the service account marker |
| User ID      | `username`; for a platform service account row, `client_id`                        |
| Gateway role | `role` (`owner`, `admin`, or `user`), rendered as an inline control per WEB-ACC-05 |
| Workspaces   | `workspaces` for `user` rows, with `default` and an inline spinner while the row's default-workspace membership is `pending` (WEB-ACC-05); **All workspaces** for `owner` and `admin` rows |
| (row action) | Remove access per WEB-ACC-06                                                       |

A row is a **platform service account row** when it carries `service_account_id` (GTW-ACC-03). Such a row SHALL show:

- in **Name**, the account's current `name`, followed by a compact PatternFly `Label` with the text marker "Service account". The marker SHALL be text, not color or an icon alone, and SHALL be read by screen readers together with the name (`standards/ui/accessibility.spec.md`).
- the name as a link to the account's detail page, `/platform-service-accounts/{service_account_id}` (WEB-PSA-02), only when the row's `can_view_service_account` is `true` (the caller may read the account under PLAT-PSA-06, as GTW-ACC-03 defines). When it is `false` or absent, the name SHALL be plain text, so that the console never links to a page that would answer "not found".
- in **User ID**, the account's `client_id`. When `client_id` is absent, the column SHALL show the localized **Unknown** value (`patterns/foundations/content-and-data.md`); the console SHALL NOT build a client ID from `service_account_id`.

The **Gateway role**, **Workspaces**, the user workspace command (WEB-GLIS-16), and the **Remove access** action SHALL behave for a platform service account row exactly as for a person with the same role and the same caller capabilities, including the owner-tier and last-owner rules (WEB-ACC-07, WEB-ACC-08).

The workspace command needs the account's subject, which the realm directory does not hold. The console SHALL read the subject from the account record (PLAT-PSA-06) only when the row's `can_view_service_account` is `true`, with one request when the user opens the command. When it is `false` or absent, the command dialog SHALL show an informational inline alert saying that the command is not available for this account and that an owner of the account can find its subject on the account page. This follows how the console already reports a person whose subject cannot be resolved. A `user` grant to an account found by a pasted client ID SHALL show the same alert after its grant result (WEB-ACC-05), because the caller may not be able to read that account.

A row's role control and remove action SHALL be disabled with an accessible explanation when the server would reject the action (WEB-ACC-08): the user is the last remaining owner, or the current caller is not an owner and the row is an owner.

The table SHALL show localized empty, loading, no-results, and error states and SHALL expose a manual refresh consistent with other gateway resource tables.

For a `user` row, the **Workspaces** column SHALL show every gateway-scoped workspace name returned by GTW-ACC-03, regardless of the user's OpenShell workspace-level role. For `owner` and `admin` rows, the console SHALL show **All workspaces** and SHALL NOT list workspace memberships; admin-scope presentation takes precedence over user-scope membership.

When the access list reports `workspace_visibility.status` `unavailable` (`default-workspace-membership-bootstrap.spec.md`, GTW-BOOT-08.03), the table SHALL still render every row. `user` rows SHALL show **Unavailable** in the **Workspaces** column, except that a row whose default-workspace membership is `pending` shows `default` with the inline spinner (WEB-ACC-05), the workspace filter SHALL be hidden unless `access-workspace` selects a workspace (WEB-ACC-03), and an inline warning titled **Workspace memberships can't be shown right now** SHALL appear above the table with the server's reason (or a localized fallback) and a **Retry** action. It reuses the inline alert pattern of the table's error state.

#### Scenario: WEB-ACC-02.01 -- Access rows render user name, user ID, and role

- GIVEN the access list returns two owners, one admin, and one user
- WHEN the table renders
- THEN each row SHALL show the display name, username, and role (Owner/Admin/User)
- AND the user row SHALL show that user's workspace names
- AND the owner and admin rows SHALL show **All workspaces** in the **Workspaces** column

#### Scenario: WEB-ACC-02.02 -- Platform service account row shows the marker and client ID

- GIVEN the access list returns a row with `service_account_id`, `name` `fleet-bot`, `client_id` `hs-psa-35GtY7`, and `role` `admin`
- WHEN the table renders
- THEN the **Name** cell SHALL show `fleet-bot` followed by a compact "Service account" label
- AND the **User ID** cell SHALL show `hs-psa-35GtY7`
- AND the row SHALL offer the same role control and Remove access action as a person with the Admin role

#### Scenario: WEB-ACC-02.03 -- Account name links only when the caller can open the account

- GIVEN the access list returns `fleet-bot` with `can_view_service_account` `true` and `security-scanner` with `can_view_service_account` `false`
- WHEN the table renders
- THEN `fleet-bot` SHALL be a link to `/platform-service-accounts/{fleet-bot service_account_id}`
- AND `security-scanner` SHALL be plain text with its "Service account" label

#### Scenario: WEB-ACC-02.04 -- Workspace command for an account the caller cannot open

- GIVEN `security-scanner` is a `user` row with `can_view_service_account` `false`
- WHEN the user opens its workspace command
- THEN the console SHALL NOT request the account record
- AND the dialog SHALL show an informational alert that the command is not available for this account and that an owner of the account can find its subject on the account page

---

### Requirement: WEB-ACC-03 -- Search and Role Filter

The table toolbar SHALL provide a search input, a **gateway role** filter (All, Owner, Admin, User), a **subject type** filter, and a workspace filter when the gateway has more than one workspace. The search input's placeholder and accessible name SHALL say that it finds people or service accounts. The subject type filter SHALL be a PatternFly single `Select` placed in the filter group after the search input and the role filter and before the workspace filter. It SHALL offer All types (the default), People, and Platform service accounts, which map to omitting `type`, `type=user`, and `type=service_account` (GTW-ACC-03).

Search SHALL be debounced, SHALL cancel superseded in-flight requests, SHALL treat the entered text as a literal, and SHALL issue a bounded number of requests. Search, the gateway-role filter, the subject type filter, and the workspace filter SHALL be applied server-side via the access list query (GTW-ACC-03), so `total` and paging count only matching rows. Search SHALL match a name, a user ID, or a platform service account client ID, as the server defines. A change to search or a filter SHALL return to the first page. Filtering by a workspace SHALL include owner and admin rows because those gateway roles have gateway-wide access. A localized no-results state SHALL offer clearing the filters, and clearing SHALL reset the subject type filter to All types. The search input SHALL accept at most 128 characters.

The search text, the filters, the sort, the page, and the page size SHALL be kept in the `access-` prefixed URL search parameters of the gateway detail page (`gateway-list-detail.spec.md`, WEB-GLIS-34), through the shared URL-state module (`architecture.spec.md`, WEB-DATA-05), so a shared URL, a refresh, and browser Back and Forward restore the table state.

When `access-workspace` selects a workspace, for example from a shared URL, the workspace filter SHALL stay visible with that workspace selected, so the user can see and clear the active filter. This applies also when the gateway has one workspace or when workspace visibility is `unavailable` (WEB-ACC-02). The filter SHALL offer **All workspaces** and the workspaces that the access list returns; a selected workspace that the list does not return SHALL show as the selected value. When the user selects **All workspaces** or clears the filters, the filter SHALL follow the rule above again and hide when the gateway has one workspace or workspace visibility is `unavailable`.

The **Name**, **User ID**, and **Role** columns SHALL be sortable on the server through the access list `sort` values `name`, `username`, and `role` (GTW-ACC-03). The **Workspaces** column SHALL NOT be sortable, because the access list query has no sort for it. The default order, newest grant first (`granted_at`, descending), is not a column, so no column header shows an active sort until the user sorts one.

When the `access-page` value is past the last page of the matching rows, for example from a shared URL with a large `access-page` or after rows are removed, the table SHALL show its loading state and then replace the URL state with the last page, without adding a history entry. This follows the page-past-end rule of the platform service accounts list (`platform-service-accounts.spec.md`, WEB-PSA-06.05) for every collection of the shared URL-state module (WEB-DATA-05).

#### Scenario: WEB-ACC-03.01 -- Filtering narrows the list

- GIVEN the gateway has several grants
- WHEN the user types in the search input and selects gateway role **User**
- THEN the table SHALL show only user-tier grants matching the search text
- AND clearing the filters SHALL restore the full list

#### Scenario: WEB-ACC-03.02 -- Subject type filter runs on the server

- GIVEN gw-1 has grants for three people and two platform service accounts, and the page size is 20
- WHEN the user selects Platform service accounts in the subject type filter
- THEN the access list request SHALL include `type=service_account`
- AND the table SHALL show the two platform service account rows and a total of 2
- AND selecting People SHALL request `type=user` and show a total of 3
- AND selecting All types SHALL omit `type`

#### Scenario: WEB-ACC-03.03 -- Search by client ID

- GIVEN `fleet-bot` with client ID `hs-psa-35GtY7` has access to gw-1
- WHEN the user enters `hs-psa-35GtY7` in the search input
- THEN the access list request SHALL send that text as `search`
- AND the table SHALL show the `fleet-bot` row

#### Scenario: WEB-ACC-03.04 -- Sorting runs on the server

- GIVEN the User access tab of gw-1 shows the default order
- WHEN the user sorts the **Name** column ascending
- THEN the access list request SHALL send `sort=name` and `order=asc`
- AND the URL SHALL contain `access-sort=name` and `access-order=asc`
- AND the **Workspaces** column header SHALL NOT offer a sort control

#### Scenario: WEB-ACC-03.05 -- A page past the end moves to the last page

- GIVEN gw-1 has 25 grants and a user opens a shared URL with `tab=user-access` and `access-page=9`
- WHEN the access list response has no rows and a total of 25
- THEN the table SHALL show its loading state
- AND the URL SHALL be replaced with `access-page=2`, with no new history entry
- AND the table SHALL show the last 5 grants

#### Scenario: WEB-ACC-03.06 -- A workspace filter from the URL stays visible

- GIVEN the access list of gw-1 reports `workspace_visibility.status` `unavailable` and no workspaces
- WHEN a user opens a shared URL with `tab=user-access` and `access-workspace=team-a`
- THEN the access list request SHALL include `workspace=team-a`
- AND the workspace filter SHALL be visible with `team-a` selected
- AND selecting **All workspaces** SHALL remove `access-workspace` and hide the workspace filter

---

### Requirement: WEB-ACC-04 -- Grant Access Dialog and Directory Picker

The toolbar SHALL provide one **Grant access** action that opens the **Grant access** dialog. The dialog SHALL start with a subject choice, a PatternFly `ToggleGroup` with an accessible group name, offering **Person** (selected by default) and **Platform service account**. Changing the choice SHALL clear the subject selected under the other choice, its lookup result, and any error, and SHALL keep the dialog open.

With **Person** selected, the dialog SHALL show a searchable picker of people from the Keycloak realm directory (GTW-ACC-09). With **Platform service account** selected, it SHALL show the account finder of WEB-ACC-12.

The person picker SHALL be a PatternFly typeahead with its own search box: debounced input, cancellation, a loading sentinel, a localized no-results state, and an error state with retry. It SHALL list candidates by display name and username and SHALL allow selecting any realm user, including users who have never signed in to HyperShell.

The person picker and the account finder of WEB-ACC-12 are dialog typeahead pickers. Both SHALL meet `web-console/architecture.spec.md` WEB-UIEX-09: their options stay reachable by assistive technologies and are not cut off while the dialog is open and changes, and the user can move through the options with ArrowUp and ArrowDown, select one with Enter, and close the menu with Escape, with the focused option announced.

Selecting a person SHALL show the role assignment (WEB-ACC-05) for that person in the same dialog. The grant request for a person SHALL send `username` and SHALL NOT send `service_account_id`.

The person picker and the account finder SHALL each be marked as a required field (`isRequired`). The **Grant access** confirm action SHALL stay disabled until a grantable subject is selected, because the console knows the grant cannot succeed without one (`patterns/form-section.md`, disabled submit). While no subject is selected, the active subject field SHALL show visible helper text next to it that says what is missing: to select a person under **Person**, or to select or paste a platform service account under **Platform service account**. The text SHALL NOT be only a tooltip or only screen-reader text. When the account finder already shows a lookup result that explains why the entered account cannot be granted (WEB-ACC-12), that result is the visible reason. The helper text SHALL go away when a subject is selected.

#### Scenario: WEB-ACC-04.01 -- Grant access searches the realm directory

- GIVEN realm user `dana` has never signed in to HyperShell
- WHEN an administrator opens **Grant access**, keeps **Person** selected, and searches `da`
- THEN `dana` SHALL appear as a selectable candidate
- AND selecting `dana` SHALL show the role assignment for `dana`

#### Scenario: WEB-ACC-04.02 -- Switching the subject choice clears the other selection

- GIVEN an administrator selected `dana` under **Person**
- WHEN the administrator selects **Platform service account** and then **Person** again
- THEN no person SHALL be selected
- AND the confirm action SHALL be disabled until a subject is selected

#### Scenario: WEB-ACC-04.03 -- Select a person with the keyboard

- GIVEN an administrator opened **Grant access** with **Person** selected
- WHEN the administrator types `da` and the picker lists `dana`
- THEN `dana` SHALL be exposed to assistive technologies as an option, with no ancestor that has `aria-hidden="true"`
- WHEN the administrator presses ArrowDown
- THEN `dana` SHALL be the focused option and SHALL be announced with its username
- WHEN the administrator presses Enter
- THEN `dana` SHALL be selected and the role assignment for `dana` SHALL appear
- AND the dialog SHALL stay open and no grant request SHALL be sent

#### Scenario: WEB-ACC-04.04 -- The disabled Grant access action states what is missing

- GIVEN an administrator opened **Grant access** with **Person** selected
- AND no person is selected
- WHEN the dialog renders
- THEN the person picker SHALL be marked required
- AND the **Grant access** confirm action SHALL be disabled
- AND visible helper text next to the person picker SHALL say to select a person
- WHEN the administrator selects `dana`
- THEN the helper text SHALL go away and the confirm action SHALL be enabled

---

### Requirement: WEB-ACC-05 -- Role Assignment and Change

Assigning a role to a newly selected subject (a person, or a platform service account per WEB-ACC-12) SHALL use a **radio list** in the Grant access dialog of the roles the current caller may assign, each with a short localized description. The radio list SHALL appear only after a grantable subject is selected. Owners SHALL see **User**, **Admin**, and **Owner**; admins (non-owners) SHALL see only **User** and **Admin** (the Owner option SHALL be absent or disabled with an explanation, per GTW-ACC-08). Confirming SHALL grant the selected role (GTW-ACC-04), show the result state, and refresh the access list when the dialog closes.

When the selected role is **User**, the dialog SHALL show a checkbox labeled **Automatically add this user to the default workspace**; for a platform service account the label SHALL say "account" instead of "user", because a platform service account granted the user tier is added to the default workspace under the same rule as a person (PLAT-PSA-10). The checkbox SHALL default to checked and helper copy SHALL explain that the default workspace is shared with other gateway users. When unchecked, the grant request SHALL set `skip_default_workspace_bootstrap` to `true`. The checkbox SHALL be hidden for **Admin** and **Owner**.

**Default-workspace membership state.** HyperShell adds a `user` grantee to the default workspace after the grant commits, so a grant answers before the member is added (`platform/gateway-access-management.spec.md`, GTW-ACC-19). The grant response and each access row carry the state in `default_workspace` (`pending`, `ready`, or `failed`, with `reason` and `message` when `failed`; GTW-ACC-03). The console SHALL NOT say that the default workspace is usable while the state is `pending`. After a successful **User** grant, the result SHALL follow the state:

| `default_workspace` | Result |
| --- | --- |
| `pending` | **Access granted. Adding this person to the default workspace** and the shared-workspace note |
| `ready` | **Access granted. This user can now use the default workspace.** and the shared-workspace note |
| `failed` | **Access granted. HyperShell couldn't add this person to the default workspace yet.** followed by the server's `message` as the reason (or a localized fallback when there is none) and **HyperShell retries automatically.** The result SHALL NOT ask the user to act, because HyperShell retries a failed membership (GTW-ACC-19) |
| Absent (the gateway has no completed default-workspace bootstrap, or the API server predates GTW-ACC-19) | **Access granted.** with no claim about the default workspace |

While the state is `pending`, the dialog SHALL read the access list again every 3 seconds, with one request searched by the grantee's username (`size=10`, newest grant first), and SHALL update the result from the grantee's row. It SHALL stop reading when the row is `ready` or `failed`, when the row is not in the result, when the read fails, or when the dialog closes. After a successful **User** grant with the checkbox unchecked, the result SHALL state **Access granted without default-workspace access.** For a platform service account, the result SHALL name the account and say "account" instead of "user" in the same messages. The result SHALL keep the manual OpenShell workspace-member command in a secondary, collapsed advanced section and explain that the command is needed only when automatic membership was skipped or when adding the user to another workspace. A failed grant SHALL show the existing localized operation error and SHALL NOT present the grant as created. A grant does not fail because of the default workspace (GTW-ACC-19), so the dialog SHALL NOT offer a default-workspace retry.

**Membership in the table.** The **Workspaces** column shows workspace memberships, not a membership status. The console reports the outcome of a membership once, with a toast, and does not keep a ready or failed status in the row (`patterns/patterns/operation-result.md`, Asynchronous completion). In the **Workspaces** cell of a `user` row (WEB-ACC-02):

- While `default_workspace` is `pending`, the cell SHALL list `default` (the gateway's reserved default workspace, GTW-ACC-19) exactly once, also when the row's `workspaces` does not include it, followed by the other names in `workspaces`. An inline PatternFly `Spinner` (`isInline`) SHALL follow the `default` name in that cell. The spinner SHALL have an accessible name that says that HyperShell is adding the subject to the default workspace, so that the state does not depend on the animation alone. The cell SHALL show no status sentence below the workspace list.
- When the access list reports `workspace_visibility.status` `unavailable` (WEB-ACC-02), a `pending` row SHALL still list `default` with the spinner, in place of **Unavailable**, because the membership state comes from the database and not from OpenShell.
- When `default_workspace` is `ready` or `failed`, or is absent, the cell SHALL list only the names in the row's `workspaces`, or **Unavailable** when workspace visibility is `unavailable`. The console SHALL NOT add `default` to a `failed` row; a failed row lists `default` only when the server reports it in `workspaces`. The cell SHALL show no ready, failed, or other membership status.
- A `default_workspace` status the console does not know SHALL be treated as absent.
- `owner` and `admin` rows show **All workspaces** (WEB-ACC-02), with no spinner and no membership toast.

While any row on the current page is `pending`, the access list query SHALL refetch the current page every 3 seconds, and it SHALL stop when no row on the page is `pending` (TanStack Query `refetchInterval`). The state comes from the list response; the console SHALL NOT issue a request per row (UIS-PERF-02). A role change to **User** answers with a `pending` membership (GTW-ACC-05), so the refreshed row shows the spinner and the list follows it in the same way. A grant, a role change, or a removal does not wait for the membership (GTW-ACC-19).

**Membership outcome toasts.** When the tab observes a `user` row change from `pending` to `ready` or to `failed` (see the observation rules below), the console SHALL show one toast for that row:

| Observed change | Toast |
| --- | --- |
| `pending` to `ready` | A `success` toast. Its title names the subject (the display name, or the username when there is no display name; for a platform service account row, the account name) and says that it was added to the default workspace. It SHALL use past-tense completion copy without "successfully" (`patterns/foundations/voice-and-tone.md`). It SHALL time out after 3 seconds |
| `pending` to `failed` | A `danger` toast. Its title names the subject and says that HyperShell couldn't add it to the default workspace. Its body gives the server's `message` as the reason (or the localized fallback when there is none) and says that HyperShell retries automatically. It SHALL offer no retry action, because HyperShell retries a failed membership (GTW-ACC-19). It SHALL time out after 5 seconds |
| `pending` to absent (the row left the `user` tier) or the row is gone | No toast |

The toasts SHALL render in one screen-level PatternFly `AlertGroup` with `isToast` and `isLiveRegion`, which PatternFly places in the upper-right corner of the viewport, and never inside the table or the **Workspaces** cell. Each toast SHALL have an `AlertActionCloseButton` with an accessible name. The console SHALL NOT move focus to a toast and SHALL keep the PatternFly behavior that pauses the timeout while the pointer or keyboard focus is on the toast. Outcomes observed at the same time SHALL show one toast each, stacked in the group. A toast is removed when the user closes it, when it times out, or when the tab is no longer active.

**Observation rules.** The console SHALL show a toast only for a change that it observed during the current visit to the tab. It SHALL NOT create a toast for a change it did not observe:

1. The tab observes a row's state when it reads the access list from the server while the tab is active and the row is on the current page. Cached data that the tab shows before its first read after it becomes active is not an observation.
2. The first observation of a row is its baseline and shows no toast. A mount, a browser refresh, a return to the tab or to the gateway, or a page, search, or filter change that brings the row back therefore shows no toast for a row that is already `ready` or `failed`.
3. The console SHALL forget the observed state of every row when the tab becomes inactive or unmounts, and the observed state of a row when a read no longer returns that row on the current page.
4. One observed change from `pending` to `ready` or `failed` SHALL show one toast. Later reads that return the same terminal state SHALL show no toast. When a later read returns the row as `pending` again, for example after a role change from **Admin** to **User**, the next observed change to `ready` or `failed` SHALL show a new toast.

**Grant access dialog.** While the Grant access dialog shows the result of a `user` grant, that result follows the membership state (above) and reports its outcome. The tab SHALL NOT show a toast for the grantee's row while the dialog is open. When the dialog closes, the tab SHALL take the membership state that the dialog last showed for the grantee as the observed state of that row. So an outcome that the dialog showed does not show a toast as well, and a membership that was still `pending` in the dialog shows the toast for the outcome that the tab observes after the dialog closes.

Changing an existing grant's role SHALL use the inline role control in that row (WEB-ACC-02), offering the same role set the caller may assign. Selecting a different role SHALL change the user's access (GTW-ACC-05). The change SHALL reflect in the row on success.

When the caller changes **their own** role (the row's user is the signed-in user), the console SHALL require a confirmation modal before applying the change, warning that it alters the caller's own access, because self-demotion is easy to do by accident. The confirming button SHALL use the ordinary PatternFly `primary` variant, and the title SHALL have no warning icon, because the change is reversible by another owner (WEB-GLIS-20). Changing another user's role SHALL NOT require this confirmation. Self-recognition is a client-side convenience (the host supplies the caller's identity); the server remains authoritative for the change itself.

Role submissions SHALL disable their confirm/select control while in flight and SHALL surface a localized error (keeping the user's selection) on failure.

#### Scenario: WEB-ACC-05.01 -- Owner assigns the Owner role via the radio list

- GIVEN an owner selected `dana` from the directory picker
- WHEN the Grant access dialog shows **User**, **Admin**, and **Owner** radio options and the owner chooses **Owner** and confirms
- THEN `dana` SHALL be granted owner access
- AND the dialog SHALL close and the access list SHALL show `dana` as Owner

#### Scenario: WEB-ACC-05.06 -- User grant can opt out of the default workspace

- GIVEN an owner selected `dana` from the directory picker
- WHEN the Grant access dialog shows **User** and the owner unchecks **Automatically add this user to the default workspace**
- THEN the grant request SHALL include `skip_default_workspace_bootstrap: true`
- AND a successful result SHALL state **Access granted without default-workspace access.**

#### Scenario: WEB-ACC-05.08 -- A pending user row shows default with an inline spinner

- GIVEN the access list has `user` rows `dana` with `default_workspace` `pending` and `workspaces` `[]`, `ella` with `ready` and `workspaces` `["default", "billing"]`, and `finn` with `failed`, a `message`, and `workspaces` `["billing"]`
- WHEN the access list is shown for the first time
- THEN `dana`'s **Workspaces** cell SHALL list `default` once, followed by an inline PatternFly `Spinner` whose accessible name says that HyperShell is adding `dana` to the default workspace
- AND `ella`'s cell SHALL list `default` and `billing` with no spinner and no status text
- AND `finn`'s cell SHALL list only `billing`, with no spinner and no status text
- AND no cell SHALL show a membership status sentence below the workspace list
- AND no toast SHALL be shown, because these are the first observations of the rows

#### Scenario: WEB-ACC-05.09 -- The access list follows a pending membership until it settles

- GIVEN the access list shows `dana` with `default_workspace` `pending`
- WHEN a read 3 seconds later returns `dana` with `ready` and `workspaces` `["default"]`
- THEN the spinner SHALL be removed and the cell SHALL list only `default`
- AND one `success` toast SHALL name `dana` and say that `dana` was added to the default workspace
- AND the toast SHALL close by itself after 3 seconds, and its close button SHALL close it earlier
- AND the access list SHALL stop refetching because no row is `pending`

#### Scenario: WEB-ACC-05.10 -- The grant result follows the membership from pending to ready

- GIVEN an owner grants `dana` the **User** role with the default-workspace checkbox checked
- WHEN the grant answers with `default_workspace` `pending`
- THEN the result SHALL state **Access granted. Adding this person to the default workspace** and SHALL NOT say that `dana` can use the default workspace
- AND the dialog SHALL read the access list searched by `dana`
- AND when that read returns `ready`, the result SHALL state **Access granted. This person can now use the default workspace.**
- AND a grant that answers with `ready` SHALL show the ready result without that read

#### Scenario: WEB-ACC-05.11 -- A failed membership gives the reason and says HyperShell retries

- GIVEN an owner granted `dana` the **User** role and the grant answered `pending`
- WHEN the access list returns `dana` with `default_workspace` `failed` and a `message`
- THEN the result SHALL state that access was granted, that HyperShell couldn't add this user to the default workspace yet, the `message` as the reason, and **HyperShell retries automatically.**
- AND the dialog SHALL offer no retry action

#### Scenario: WEB-ACC-05.12 -- An untracked membership makes no default-workspace claim

- GIVEN a gateway without a completed default-workspace bootstrap
- WHEN an owner grants `dana` the **User** role and the grant answers without `default_workspace`
- THEN the result SHALL state **Access granted.** and SHALL NOT say that `dana` can use the default workspace

#### Scenario: WEB-ACC-05.13 -- A failed membership shows one danger toast

- GIVEN the access list shows `dana` with `default_workspace` `pending` and `workspaces` `[]`
- WHEN a read returns `dana` with `failed`, the `message` `gateway OIDC client is not ready`, and `workspaces` `[]`
- THEN the spinner SHALL be removed and the cell SHALL NOT list `default`
- AND one `danger` toast SHALL name `dana`, say that HyperShell couldn't add `dana` to the default workspace, give the message as the reason, and say that HyperShell retries automatically
- AND the toast SHALL offer no retry action and SHALL close by itself after 5 seconds
- AND later reads that return `dana` as `failed` SHALL show no further toast
- AND the access list SHALL stop refetching because no row is `pending`

#### Scenario: WEB-ACC-05.14 -- A refresh does not replay an outcome

- GIVEN the tab showed the `success` toast for `dana` and, on another row, the `danger` toast for `finn`
- WHEN the user refreshes the browser, or opens another tab of the gateway and returns to **User access**
- THEN no toast SHALL be shown for `dana` or `finn`
- AND `dana`'s cell SHALL list only the server-reported workspace names, with no status text such as "Added to the default workspace"

#### Scenario: WEB-ACC-05.15 -- Leaving and returning while a membership is pending

- GIVEN the tab shows `dana` with `default_workspace` `pending`
- WHEN the user opens another tab of the gateway and returns to **User access** while `dana` is still `pending`
- AND a later read returns `dana` with `ready`
- THEN one `success` toast SHALL be shown for `dana`
- AND GIVEN instead that `dana`'s membership becomes `ready` while the user is on another tab
- WHEN the user returns to **User access**
- THEN `dana`'s row SHALL list its workspaces and no toast SHALL be shown, because the tab did not observe the change

#### Scenario: WEB-ACC-05.16 -- The Grant access dialog and the table report one outcome

- GIVEN an owner grants `dana` the **User** role with the default-workspace checkbox checked, and the grant answers with `default_workspace` `pending`
- WHEN the membership becomes `ready` while the dialog is open
- THEN the dialog result SHALL state the ready result
- AND no toast SHALL be shown for `dana`, either while the dialog is open or after it closes
- AND GIVEN instead that the owner closes the dialog while its result is still pending
- WHEN the access list then reads `dana` with `ready`
- THEN one `success` toast SHALL be shown for `dana`

#### Scenario: WEB-ACC-05.17 -- A role change to User follows the same behavior

- GIVEN `erin` has the **Admin** role, so the row shows **All workspaces**
- WHEN an owner changes `erin`'s role to **User** and the change answers with `default_workspace` `pending`
- THEN `erin`'s cell SHALL list `default` with the inline spinner
- AND when a later read returns `erin` with `ready`, one `success` toast SHALL be shown for `erin`
- AND when `erin` is later changed to **Admin** and back to **User**, and the tab observes the new `pending` membership become `failed`, one new `danger` toast SHALL be shown for `erin`

#### Scenario: WEB-ACC-05.18 -- A pending row shows default when workspace visibility is unavailable

- GIVEN the access list reports `workspace_visibility.status` `unavailable`, `dana` is `pending`, and `ella` is `ready`
- WHEN the table renders
- THEN `dana`'s cell SHALL list `default` with the inline spinner
- AND `ella`'s cell SHALL show **Unavailable**

#### Scenario: WEB-ACC-05.19 -- Rows without a tracked membership show no spinner or toast

- GIVEN the access list has an owner row, an admin row, a `user` row granted with `skip_default_workspace_bootstrap` (no `default_workspace`), and a `user` row whose `default_workspace` status the console does not know
- WHEN the tab reads the access list several times
- THEN no row SHALL show the spinner and no toast SHALL be shown
- AND the owner and admin rows SHALL show **All workspaces**
- AND the access list SHALL NOT refetch on the 3-second interval, because no row is `pending`

#### Scenario: WEB-ACC-05.02 -- Admin does not see the Owner option

- GIVEN a non-owner admin opens the role radio list in the Grant access dialog or the inline role control
- THEN only **User** and **Admin** SHALL be selectable (no Owner option)

#### Scenario: WEB-ACC-05.03 -- Changing your own role requires confirmation

- GIVEN an owner is viewing the access list and there is more than one owner
- WHEN that owner selects a different role on their own row
- THEN a confirmation modal SHALL appear and the change SHALL NOT be applied until confirmed
- AND its confirming button SHALL use the ordinary `primary` variant with no warning icon (WEB-GLIS-20)
- AND confirming SHALL apply the change; cancelling SHALL leave the role unchanged

#### Scenario: WEB-ACC-05.04 -- Changing another user's role does not require confirmation

- GIVEN an owner selects a different role on another user's row
- THEN the change SHALL be applied without the self-change confirmation modal

#### Scenario: WEB-ACC-05.05 -- Change a role inline

- GIVEN `dana` currently has **Admin**
- WHEN an owner changes `dana`'s row role to **User**
- THEN `dana`'s access SHALL change to user
- AND the row SHALL show **User** on success

---

### Requirement: WEB-ACC-06 -- Remove Access

Each row the caller may manage SHALL offer a **Remove access** action that opens a confirmation modal (reusing the lifecycle-dialog pattern) and, on confirm, revokes the grant (GTW-ACC-06), then closes and refreshes the list. The action SHALL be disabled per WEB-ACC-07 (owner rows for non-owners) and WEB-ACC-08 (last owner). The confirmation SHALL follow the destructive-action pattern (`patterns/destructive-action.md`, WEB-GLIS-20): a warning icon beside the title from the shared `AlertModalHeader`, and a confirming button with the PatternFly `danger` variant, because the subject loses access at once.

The confirmation SHALL name the person or platform service account being removed. For a platform service account row, the confirmation SHALL say that the subject is a platform service account, that automation that uses it will no longer be able to manage or use this gateway, and that the account itself is not changed and keeps its access to other gateways. Revocation uses the row's `user_id`, the account user, as for a person (GTW-ACC-06, PLAT-PSA-09). Removing one's own access SHALL be permitted unless the caller is the last remaining owner (WEB-ACC-08). Removing an owner SHALL be offered only to owners.

#### Scenario: WEB-ACC-06.01 -- Remove a user's access with confirmation

- GIVEN `dana` has User access to the gateway
- WHEN an administrator chooses **Remove access** on the `dana` row
- THEN the confirmation SHALL show a warning icon beside its title and a `danger` confirming button
- WHEN the administrator confirms
- THEN `dana`'s access SHALL be revoked
- AND the access list SHALL no longer include `dana`

#### Scenario: WEB-ACC-06.02 -- Remove a platform service account's access

- GIVEN `fleet-bot` has Admin access to gw-1
- WHEN an administrator chooses **Remove access** on the `fleet-bot` row
- THEN the confirmation SHALL name `fleet-bot` as a platform service account
- AND it SHALL explain that automation that uses `fleet-bot` loses access to gw-1 and that the account keeps its access to other gateways
- AND confirming SHALL revoke the access of the `fleet-bot` account user and remove the row from the list

---

### Requirement: WEB-ACC-07 -- Management Controls Gated to Administrators

Access management controls (Grant access, the inline role control, and Remove access) SHALL be presented only to callers the server authorizes to manage access -- those for whom the access-list capabilities report `can_manage_access` (a gateway owner or admin, or a `platform:admin`; GTW-ACC-08). Viewers SHALL see the access list read-only, without those controls. The console SHALL drive these gates from the server-reported capabilities (`can_manage_access`, `can_manage_owners`), not from the caller's own listed role, so a `platform:admin` who is not on the access list still receives the full controls.

Controls that touch the **Owner tier** -- assigning the Owner role, or changing/removing a user who is an owner -- SHALL be offered only when the capabilities report `can_manage_owners` (a gateway owner, or a `platform:admin`); for non-owner admins these SHALL be absent or disabled with an accessible explanation.

The console SHALL rely on server authorization as the source of truth: it SHALL handle `403` and `409` responses with localized messaging and SHALL NOT present a management outcome the server rejected as if it succeeded.

#### Scenario: WEB-ACC-07.01 -- Viewer sees a read-only list

- GIVEN a viewer opens the Manage access tab
- WHEN the list renders
- THEN no Grant access, role-change, or Remove access controls SHALL be offered

#### Scenario: WEB-ACC-07.02 -- Admin cannot act on owner rows

- GIVEN a non-owner admin opens the Manage access tab
- WHEN the table renders
- THEN owner rows SHALL have their role control and Remove access action disabled with an accessible reason

---

### Requirement: WEB-ACC-08 -- Last-Owner Protection in the UI

When a user is the **last remaining owner**, that row's role control and Remove access action SHALL be disabled with an accessible explanation that a gateway must keep at least one owner (GTW-ACC-07). The explanation SHALL be surfaced as a tooltip on hover and focus over the disabled role control and Remove access action (the control stays focusable, e.g. aria-disabled, so the reason is announced), consistent with the disabled "Delete gateway" affordance (WEB-UIEX-03). The same disabled-with-tooltip treatment SHALL apply to owner rows a non-owner caller may not manage (WEB-ACC-07). This mirrors the server guarantee rather than replacing it; if the server rejects a mutation with `409`, the console SHALL surface a localized explanation. When more than one owner exists, owner rows SHALL be demotable/removable by owner callers.

#### Scenario: WEB-ACC-08.01 -- Sole owner controls are disabled

- GIVEN gw-1 has exactly one owner
- WHEN the table renders
- THEN that owner's role control and Remove access action SHALL be disabled with an accessible reason

#### Scenario: WEB-ACC-08.02 -- Owner rows become actionable once a second owner exists

- GIVEN gw-1 has two owners and the caller is an owner
- WHEN the table renders
- THEN each owner row's role control and Remove access action SHALL be enabled

---

### Requirement: WEB-ACC-09 -- Hexagonal Boundary and Domain Probes

Access-management workflows SHALL be expressed as application-owned operations on the existing gateway ports (`GatewayControlPlane` driven port and `GatewayOperations` driving port), named in domain language (for example `listGatewayAccess`, `grantGatewayAccess`, `changeGatewayAccessRole`, `revokeGatewayAccess`, `searchGatewayDirectory`, `findGrantablePlatformServiceAccounts`, `lookupGatewayAccessServiceAccount`), not as raw RoleBinding CRUD. The grant operation SHALL take a subject that is either a person (`username`) or a platform service account (`service_account_id`), never both. React, TanStack Query, the generated SDK, and the BFF SHALL remain outside the application core (`standards/ui/hexagonal-architecture.spec.md`).

Every access operation SHALL route through the shared use-case executor so that each invocation emits exactly one started probe and one terminal probe (succeeded, failed, cancelled, denied, or conflicted), and dependency attempts emit their own, through the existing fan-out probe port. New `action` values SHALL be added to the gateway action catalog and kept in agreement with the probe schema. No `console.*` or vendor telemetry SHALL appear in production code (`standards/ui/domain-observability.spec.md`). Correlation and trace context SHALL propagate through the invocation context on every call.

The API adapter SHALL map the access endpoints (GTW-ACC-03 through GTW-ACC-09, and GTW-ACC-16) and the platform service account list it uses (PLAT-PSA-06) to domain types, mapping transport errors to typed operation errors (including `403` -> denied, `404` -> not found, and `409` -> conflicted), and SHALL rely on the server-joined user fields (`name`, `service_account_id`, `client_id`, `can_view_service_account`) rather than issuing per-row user or account lookups.

#### Scenario: WEB-ACC-09.01 -- An access operation emits one started and one terminal probe

- WHEN a grant operation runs and the server returns `409` (last-owner protection)
- THEN exactly one started probe and one terminal `conflicted` probe SHALL be published
- AND no raw console or vendor telemetry SHALL be emitted

---

### Requirement: WEB-ACC-10 -- Server-State Freshness and Localization

The access list SHALL load through TanStack Query keyed by gateway id and the active search/role/type/workspace/sort/pagination parameters, with cancellation via request signals. Mutations (grant, change, revoke) SHALL invalidate the access list on success so the table reflects server state. The query SHALL only run while the tab is active. While a row on the current page has a `pending` default-workspace membership, the query SHALL refetch every 3 seconds and SHALL stop when none is `pending` (WEB-ACC-05). The platform service account options and the client ID lookup of WEB-ACC-12 SHALL be keyed by gateway id and the search text or client ID, SHALL run only while the Grant access dialog shows the Platform service account choice, and SHALL be discarded when the dialog closes, so a reopened dialog shows the current account status and access.

All user-visible strings (tab label, column headers, filter labels and options, the search placeholder, **Grant access**, the subject choice, the "Service account" marker, role names and descriptions, the default-workspace spinner's accessible name, membership outcome toasts, and grant results, account finder labels, helper text, and unavailable reasons, confirmations, and error/empty/no-results states) SHALL be defined with `defineMessages` and extracted into the web-console locale catalog. User-supplied display names used as fallbacks SHALL be passed through localized presentation helpers, not concatenated into English strings.

#### Scenario: WEB-ACC-10.01 -- Mutations refresh the list

- GIVEN the access list is displayed
- WHEN a grant, role change, or removal succeeds
- THEN the access list query SHALL be invalidated and the table SHALL reflect the change

---

### Requirement: WEB-ACC-11 -- Verification

The gateway management UI package SHALL include unit/component tests (running the use cases against in-memory/fake adapters) covering: table rendering, including the **Workspaces** column; sole-owner disabled controls; owner rows disabled for non-owner callers; search and role filtering across the three tiers; the directory typeahead including a never-signed-in candidate; the radio role list grant in the Grant access dialog, including the owner-only Owner option, user-only default-workspace checkbox, request payload, and result copy for each default-workspace state (`pending`, `ready`, `failed`, absent); the default-workspace membership of each row: the `default` name and inline spinner with its accessible name for a `pending` row (also when workspace visibility is `unavailable`), only the server-reported names for `ready` and `failed` rows, no `default` added to a `failed` row, and no spinner or toast for owner, admin, opted-out, and untracked rows; the `success` and `danger` toasts for an observed change (variant, title, reason and automatic-retry note, close button, 3-second and 5-second timeouts, and the `AlertGroup` with `isToast` and `isLiveRegion`), shown once per observed change and again after a new `pending` state; no toast after a browser refresh or a remount when the row is already `ready` or `failed`; leaving and returning to the tab while a row stays `pending`, and a change that happened while the tab was inactive; a role change from **Admin** to **User**; no second notification for a grant whose outcome the Grant access dialog showed; the 3-second refresh that stops when no row is `pending`; inline role change; remove-access confirmation; viewer read-only presentation; and probe emission (one started + one terminal per operation, including `denied`/`conflicted`).

The tests SHALL also cover platform service accounts: the row marker, client ID, and the name link shown only when `can_view_service_account` is `true`; the subject type filter request parameter; the Person and Platform service account choice and its reset; owned-account options, including disabled options with their reasons; a pasted client ID that is found, found but already has access, found but not grantable, and not found; the lookup on selecting an owned account; a grant that sends the looked-up `id` as `service_account_id` and no `username`; the account wording of the default-workspace checkbox and result; a `409` grant response; and the platform service account remove confirmation.

The tests SHALL cover the person picker and the account finder as WEB-UIEX-09 requires: options that stay exposed to assistive technologies after the dialog renders again with the menu open, ArrowUp and ArrowDown with `aria-activedescendant`, selection with Enter, status options that are skipped, unavailable accounts that are reached but not selected, Escape that closes the menu before the dialog, Tab that closes the menu without a selection change, and Enter that never submits the dialog.

The production API adapter SHALL have contract tests mapping the access endpoints, the client ID lookup, `default_workspace` (including an unknown status), and their error codes to domain types. Storybook/fixtures SHALL include an access list with two owners, an admin, a user, and two platform service accounts (one the caller can open and one it cannot), Grant access dialog stories for the platform service account states named in the design reference, one Grant access result story each for the `pending`, `ready`, and `failed` default-workspace states, and access list stories for a `pending` row with the inline spinner, the `success` toast, and the `danger` toast (WEB-ACC-05).

#### Scenario: WEB-ACC-11.01 -- CI exercises last-owner protection and probes in the UI

- WHEN the UI test suite runs
- THEN it SHALL assert the sole owner's controls are disabled
- AND assert that a server `409` on a last-owner mutation yields a localized message and a single terminal `conflicted` probe

---

### Requirement: WEB-ACC-12 -- Find a Platform Service Account to Grant

With **Platform service account** selected in the Grant access dialog (WEB-ACC-04), the dialog SHALL show one account finder: a PatternFly typeahead `Select` with a visible label that names the task of finding a platform service account and a placeholder that says the user can find by name or paste a client ID.

**Accounts the caller can see.** When the entered text is not in the client ID form defined below, the finder SHALL list platform service accounts from `GET /api/hypershell/v1/platform_service_accounts` with the entered text as `search`, `sort=name`, `order=asc`, and `size=20`. The API returns only the accounts the caller owns, or every account for a `platform:admin` (PLAT-PSA-06). Input SHALL be debounced, SHALL cancel superseded requests, SHALL treat the text as a literal, and SHALL issue a bounded number of requests. The finder SHALL show a loading sentinel, a localized no-results state, and an error state with retry. When `total` is greater than the number of options shown, the menu SHALL say that more accounts match and ask the user to refine the search. The helper text SHALL explain that the list shows the accounts the caller owns (every account, for a platform admin) and that another team's account is found by pasting its full client ID. The no-results state SHALL repeat the paste hint.

Each option SHALL show the account name with its `client_id` as the option description. An option whose `status` is `provisioning`, `disabled`, `deleting`, or `error` SHALL be a disabled option whose description gives the unavailable reason in place of the client ID, because the grant API refuses an account that is not ready or is disabled (PLAT-PSA-09). An option whose `status` is `ready` or `degraded` SHALL be selectable. With the keyboard, a disabled option is an unavailable option and the loading, no-results, and more-accounts entries are status options, as WEB-UIEX-09 defines them.

**Pasted client ID.** When the entered text, with surrounding white space removed, starts with `hs-psa-`, has at least one more character, and has no white space, the finder SHALL treat it as a client ID. It SHALL NOT search the account list, and its menu SHALL stay closed, also when the user presses ArrowDown or ArrowUp; the helper text gives the lookup result. It SHALL look the client ID up on this gateway with `GET .../gateways/{gateway_id}/access/service_account?client_id=` (GTW-ACC-16), debounced and with cancellation, one request per distinct value. This finds any platform service account, including one the caller does not own and cannot read.

**Selecting an owned account.** The account list does not report access on this gateway. When the user selects an option, with the pointer or with Enter, the console SHALL look up that option's `client_id` with the same request before it offers the grant, because a grant to an account that already has access changes its role (GTW-ACC-10).

**Lookup result.** While a lookup runs, the confirm action SHALL be disabled and the helper text SHALL say the account is being checked. Then:

| Lookup result | Finder state | Confirm action |
| --- | --- | --- |
| `200`, `has_access` `false`, `status` `ready` or `degraded` | The account is selected. Success helper text names the found account (for a pasted client ID) or shows its client ID (for a selected option). The role choice and default-workspace checkbox (WEB-ACC-05) appear | Enabled |
| `200`, `has_access` `true` | Warning status on the finder. Helper text names the account, says it already has access to this gateway with its current `role`, and points to the access list to change the role | Disabled |
| `200`, `status` `provisioning`, `disabled`, `deleting`, or `error` | Warning status on the finder. Helper text names the account and gives the same unavailable reason as a disabled option | Disabled |
| `404` | Danger status on the finder. Helper text says that no platform service account has that client ID and suggests checking the ID with the account's owner | Disabled |
| `403` | The denied treatment of WEB-ACC-07; the caller can no longer manage access | Disabled |
| Any other failure | Danger status with a retry action; the entered text is kept | Disabled |

When both apply, the already-has-access reason SHALL take precedence over a status reason. The role choice and checkbox SHALL be hidden in every state except the first row. Every state SHALL be identified in text, not by color alone, and the helper text SHALL be associated with the finder input so screen readers announce it (`standards/ui/accessibility.spec.md`).

The console SHALL NOT derive a PlatformServiceAccount ID from a client ID, for example by removing the `hs-psa-` prefix. The grant SHALL use the `id` that the lookup returned (WEB-ACC-13).

#### Scenario: WEB-ACC-12.01 -- Owned accounts are listed with their client IDs and unavailable reasons

- GIVEN the caller owns `release-pipeline` (ready), `payments-ci` (disabled), and `docs-preview-bot` (provisioning)
- WHEN the caller opens Grant access and selects **Platform service account**
- THEN the finder SHALL list the three accounts by name, sorted by name
- AND `release-pipeline` SHALL be selectable with its client ID as the description
- AND `payments-ci` and `docs-preview-bot` SHALL be disabled options whose descriptions explain that the account is disabled or still provisioning

#### Scenario: WEB-ACC-12.02 -- Pasted client ID finds another team's account

- GIVEN `ml-training-scheduler` is ready, is owned by another team, and has no role on gw-1
- WHEN an owner of gw-1 pastes the full client ID of `ml-training-scheduler` into the finder
- THEN the console SHALL request the lookup with that `client_id` and SHALL NOT search the account list
- AND the helper text SHALL say that `ml-training-scheduler` was found
- AND the role choice SHALL appear and the confirm action SHALL be enabled

#### Scenario: WEB-ACC-12.03 -- Pasted client ID of an account that already has access

- GIVEN `security-scanner` holds the User role on gw-1
- WHEN an owner pastes the client ID of `security-scanner`
- THEN the finder SHALL show a warning status and helper text saying that `security-scanner` already has access to this gateway as User and that its role is changed in the access list
- AND the role choice SHALL be hidden and the confirm action SHALL be disabled

#### Scenario: WEB-ACC-12.04 -- Client ID not found

- GIVEN no platform service account has the client ID `hs-psa-8Kq2WzRt5YbN`
- WHEN an owner pastes `hs-psa-8Kq2WzRt5YbN`
- THEN the lookup SHALL return `404`
- AND the finder SHALL show a danger status and helper text saying that no platform service account has that client ID
- AND the confirm action SHALL be disabled

#### Scenario: WEB-ACC-12.05 -- Selecting an owned account checks its access on this gateway

- GIVEN the caller owns `fleet-bot`, which is ready and already holds the Admin role on gw-1
- WHEN the caller selects `fleet-bot` from the finder options
- THEN the console SHALL look up the client ID of `fleet-bot` on gw-1
- AND the finder SHALL show that `fleet-bot` already has access as Admin and keep the confirm action disabled

#### Scenario: WEB-ACC-12.06 -- Owner tier follows the caller's capabilities

- GIVEN a non-owner admin of gw-1 selects a grantable platform service account
- WHEN the role choice appears
- THEN only **User** and **Admin** SHALL be selectable, as for a person (WEB-ACC-05, WEB-ACC-07)

#### Scenario: WEB-ACC-12.07 -- Find and select an account with the keyboard

- GIVEN the caller owns `release-pipeline` (ready) and `payments-ci` (disabled), and neither has access to gw-1
- WHEN the caller types in the finder, the finder lists both accounts, and the dialog renders again
- THEN both accounts SHALL be exposed to assistive technologies as options
- WHEN the caller presses ArrowDown until `payments-ci` is focused and presses Enter
- THEN `payments-ci` SHALL be announced as disabled with its unavailable reason, and SHALL NOT be selected
- WHEN the caller moves focus to `release-pipeline` and presses Enter
- THEN `release-pipeline` SHALL be selected and the console SHALL look up its client ID on gw-1, as for a pointer selection

---

### Requirement: WEB-ACC-13 -- Grant Access to a Platform Service Account

Confirming the Grant access dialog for a platform service account SHALL send `POST .../gateways/{gateway_id}/access` (GTW-ACC-04) with `service_account_id` set to the `id` from the lookup of WEB-ACC-12, the selected `role`, and `skip_default_workspace_bootstrap` per WEB-ACC-05. The request SHALL NOT contain `username` or `subject`. The confirm action SHALL be disabled while the request is in flight.

On success the dialog SHALL show the result of WEB-ACC-05 with the account wording, following the account's `default_workspace` state, and the access list SHALL be refreshed (WEB-ACC-10), so the account appears with its marker (WEB-ACC-02).

On failure the dialog SHALL stay open, keep the selected account and role, and SHALL NOT present the grant as created:

- `409` for an account that became not ready or disabled after the lookup (PLAT-PSA-09) SHALL show a localized error that says the account is not ready or is disabled and that an owner of the account must make it ready first.
- `404` for an account that no longer exists SHALL show a localized error that the account was not found.
- `403` SHALL use the denied treatment of WEB-ACC-07.

#### Scenario: WEB-ACC-13.01 -- Grant sends the looked-up ID

- GIVEN the lookup of the pasted client ID of `ml-training-scheduler` returned `id` `psa-8Tr5`
- WHEN the owner selects **User**, keeps the default-workspace checkbox checked, and confirms
- THEN the request body SHALL be `service_account_id` `psa-8Tr5`, `role` `user`, and `skip_default_workspace_bootstrap` `false`, with no `username`
- AND when the account's `default_workspace` is `ready`, the result SHALL say that access was granted and that the account can now use the default workspace
- AND the refreshed access list SHALL show `ml-training-scheduler` with the "Service account" label

#### Scenario: WEB-ACC-13.02 -- Account disabled after the lookup

- GIVEN the lookup found `release-pipeline` ready
- AND an owner of the account disables it before the grant
- WHEN the gateway owner confirms the grant
- THEN the API SHALL return `409`
- AND the dialog SHALL stay open with `release-pipeline` and the role still selected
- AND it SHALL show an error that the account is not ready or is disabled
