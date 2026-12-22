# Platform Policy Admin Console - manage gateway policies and enforcement

**ID prefix:** WEB-PADM

**Date:** 2026-11-20
**Status:** Draft
**Design reference:** `specs/web-console/mockups/admin/` (`platform-policies.tsx`, `platform-policy-detail.tsx`, and `platform-policy-form.tsx`, with `Mockups/Administration/...` stories) and `specs/web-console/mockups/common/policy-rules.tsx` (shared rendered-rule presentation); design intent, not a contract. The mockup Cedar editor uses a monospace text area as a stand-in for the PatternFly code editor required by UIS-PFLY-11.
**Related:** [`../platform/platform-gateway-policy.spec.md`](../platform/platform-gateway-policy.spec.md) (policy behavior, validation, enforcement mode, defaults, denial text, the Cedar display renderer, the gateways sub-collection, and the enforcement impact summary PLAT-PGP-01..24), [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (`platform-policy:admin` SEC-RBAC-30, effective-policies and findings authorization SEC-RBAC-31), [`gateway-list-detail.spec.md`](./gateway-list-detail.spec.md) (read-only gateway Policies tab WEB-GLIS-26), [`../standards/ui/patternfly.spec.md`](../standards/ui/patternfly.spec.md) (code-editor admission UIS-PFLY-11), [`../standards/ui/hexagonal-architecture.spec.md`](../standards/ui/hexagonal-architecture.spec.md), [`../standards/ui/domain-observability.spec.md`](../standards/ui/domain-observability.spec.md), [`../standards/ui/content-localization.spec.md`](../standards/ui/content-localization.spec.md), [`../standards/ui/verification.spec.md`](../standards/ui/verification.spec.md), [`../standards/ui/trust-performance.spec.md`](../standards/ui/trust-performance.spec.md) (bounded requests and server-computed summaries UIS-PERF-02), [`architecture.spec.md`](./architecture.spec.md) (console shell, routing, BFF, SDK boundary), [`user-documentation.spec.md`](./user-documentation.spec.md) (resource limit help page WEB-UDOC-09), [`architecture.spec.md`](./architecture.spec.md) (shared typed URL state WEB-DATA-05), pattern library [`patterns/`](./patterns/) (`collection-table`, `url-state-persistence`, `inline-status`, `detail-page`, `detail-tab-section`, `form-section`, `error-recovery`)

## Purpose

The web console gives holders of `platform-policy:admin` a place to write, review, and
roll out `PlatformGatewayPolicy` records and to move the platform enforcement
toggle. The admin control panel is visible only to holders of `platform-policy:admin`
(or `platform:admin`). It presents the policy list, the global toggle with an impact
confirmation, a per-policy detail view with rollout and findings, and a Cedar policy
editor designed so an author knows exactly what the policy language can and cannot
express. All policy semantics (forbid-only, write-time validation, effective mode,
defaults, denial text, and the plain-words renderer) are defined in
[`../platform/platform-gateway-policy.spec.md`](../platform/platform-gateway-policy.spec.md);
this spec defines the console surface over that behavior.

## Approved Departures

These departures from the pattern library are part of the contract below. Each one
has a technical or semantic reason.

| Departure | Rule it departs from | Requirement |
| --- | --- | --- |
| The policies list does not sort the **Applies to** and **Rules** columns. **Rules** is a set of rule labels, and **Applies to** combines a target kind with a gateway count (all gateways, all except some, or selected gateways), so neither has one scalar order. | `patterns/collection-table.md` (sort every column) | WEB-PADM-02 |
| The policy **Gateways** tab does not sort the **Revision**, **Enforcement**, and **Detail** columns, because the gateways sub-collection orders only by `gateway_name`, `gateway_id`, `condition`, `would_reject_24h`, and `updated_at` (PLAT-PGP-23). Sorting one page in the browser would give a wrong order across pages. | `patterns/collection-table.md` (sort every column) | WEB-PADM-04 |
| The **Audit findings** tab sorts only the **Time** column, because the findings sub-collection accepts `occurred_at` as its only order field (PLAT-PGP-21). | `patterns/collection-table.md` (sort every column) | WEB-PADM-04 |
| The effective mode (**Enforced**, **Audit only**) and the finding outcome (**Would reject**, **Would add defaults**) show as compact labels, not as inline status. They classify a policy or a finding; they are not a lifecycle status. | `patterns/inline-status.md` (no chip around a status) | WEB-PADM-15 |
| The policy detail view reads the **Audit findings** sub-collection whichever tab is open, because the **Audit findings** tab title shows the findings count. A count in a tab title is standard in Red Hat product UIs and tells the admin, before they open the tab, whether the policy has findings to review. The **Gateways** tab still queries only while it is active. | `patterns/detail-tab-section.md` (query only when the tab is active; tabs mount only while active) | WEB-PADM-04 |

## Requirements

### Requirement: WEB-PADM-01 -- Admin Panel Visibility and Authorization

The console SHALL show the platform policy administration entry point only to a user
who holds `platform-policy:admin` or `platform:admin`; for every other user the
navigation entry SHALL be hidden and a direct route to an admin policy view SHALL
render the shared route permission gate (`web-console/architecture.spec.md`
WEB-AUTH-05) rather than policy data. Hiding the
navigation SHALL NOT be the authorization boundary: the API server remains the
enforcement point (SEC-RBAC-30), and the console SHALL treat a `403` from a policy
write as a denied operation, not an error to retry.

Every route under `/admin/platform-policies` (the list, a policy's detail, new
policy, and edit policy) SHALL use the gate with these values:

- **Access rule:** the policy access check (`GET
  /api/hypershell/ext/platform_policy_settings`) answers authorized. The check
  runs only for a signed-in user, or in no-auth development mode. A denial is the
  No role state. Any other failure of the check is the Access check failed state,
  and Try again repeats the check.
- **Area:** platform policies.
- **Signed-out explanation:** platform policies are available to platform
  administrators.
- **No-role explanation:** the user doesn't have access to platform policies; ask
  a platform administrator for the `platform-policy:admin` role.
- **Next action:** a link to the gateway list.

#### Scenario: WEB-PADM-01.01 -- Entry Hidden Without the Role

- GIVEN a signed-in user without `platform-policy:admin` or `platform:admin`
- WHEN the console renders the navigation
- THEN the platform policy administration entry SHALL NOT appear
- AND navigating directly to an admin policy route SHALL render the gate's No role state with a link to the gateway list, not policy data
- AND the console SHALL NOT request policy data

#### Scenario: WEB-PADM-01.02 -- Write Denial Surfaced as Denied

- GIVEN a user whose role was changed so a policy write now returns `403`
- WHEN the user submits a policy edit
- THEN the console SHALL present a denied-operation message
- AND SHALL NOT retry the write as if it were a transient error

---

### Requirement: WEB-PADM-02 -- Platform Policies List

The admin panel SHALL list every `PlatformGatewayPolicy` with, per row: name, target
(all gateways or a summarized selector), effective mode (**Enforced** or **Audit
only**), rollout status across targeted gateways (for example "Applied on 7 of 13"),
and a findings summary for the last 24 hours. The list SHALL open a policy's
detail view from its row. The effective mode SHALL show its reason in visible text
next to it: **By platform enforcement** while the global enforcement setting
(WEB-PADM-03) is `enforce`, and **Policy setting** otherwise.

The list SHALL use the shared `ResourceTable` (`patterns/collection-table.md`): the
compact table, a search input that matches the policy name, the result count while a
search is active, pagination above and below the table with page sizes 10, 20, 50, and
100 (default 20), the filtered and initial empty states, and the row action menu in the
final unlabeled column. These columns SHALL be sortable, and a sort SHALL return to
page 1:

| Column | Sort key | Ascending order |
| --- | --- | --- |
| Policy | Policy name | Locale order of the name |
| Enforcement | Effective mode | Audit only, then Enforced |
| Applied | The applied count of `status.rollout` | Fewest applied gateways first |
| Would reject | `status.findings_last_24h` would-reject count | Lowest count first. A row that shows the count as not applicable (the policy is enforced) sorts after every counted row, in both directions |

Rows with an equal sort key SHALL be ordered by policy name, ascending. The **Applies
to** and **Rules** columns SHALL NOT be sortable (see Approved Departures). The default
order SHALL be Policy, ascending.

The list reads every page of the policy list endpoint before it renders, because
policies are written by administrators and their number does not grow with the fleet.
Search, sort, and paging SHALL therefore run in the browser over the loaded list, and
SHALL send no request.

The list SHALL keep its table state in validated URL search parameters, read and
written through the shared URL-state module (`architecture.spec.md`, WEB-DATA-05):

| Parameter | Accepted values | Default |
| --- | --- | --- |
| `q` | Text of at most 128 characters | Empty |
| `sort` | `name`, `enforcement`, `applied`, `would_reject` | `name` |
| `order` | `asc`, `desc` | `asc` |
| `page` | Integer from 1 to 999999999 | `1` |
| `size` | `10`, `20`, `50`, `100` | `20` |

The search input SHALL accept at most 128 characters. When the selected page is past
the last page of the matching policies, for example after a delete or from a shared
URL with a large `page`, the list SHALL replace the URL state with the last page.

Data sources (UIS-PERF-02):

- The rows SHALL come from the policy list endpoint (PLAT-PGP-01). The rollout
  status SHALL use only the server-computed `status.rollout` counts, and the
  findings summary SHALL use only `status.findings_last_24h`.
- The page's fleet-wide findings summary (would-reject operations, would-add-defaults
  operations, and "gateways affected, of total") SHALL use the global enforcement
  impact summary (PLAT-PGP-24).
- The list page SHALL send no gateway, gateway-name, or per-gateway rollout request
  of any kind. Its cold load SHALL send the policy list pages, the settings read,
  and the global enforcement impact read, whatever the number of gateways.

#### Scenario: WEB-PADM-02.01 -- Row Shows Mode, Rollout, and Findings

- GIVEN two policies, one audit-only and one enforced on a subset of gateways
- WHEN the admin opens the policies list
- THEN each row SHALL show its effective mode, its rollout counts from `status.rollout`, and its 24-hour findings summary
- AND selecting a row SHALL open that policy's detail view

#### Scenario: WEB-PADM-02.02 -- The List Loads on a Large Fleet Without Gateway Lookups

- GIVEN a fixture with 500 live gateways and a `target: all` policy
- WHEN the admin opens the policies list cold
- THEN the page SHALL render the policy's rollout counts and the fleet-wide findings summary
- AND it SHALL send no request to a gateway or rollout endpoint, and every request URL SHALL be shorter than 2 KiB

#### Scenario: WEB-PADM-02.03 -- Sorting and paging run on the loaded list

- GIVEN 25 policies, of which 5 are enforced
- WHEN the admin sorts the list by Would reject, descending, and sets the page size to 10
- THEN the first page SHALL show the 10 audit-only policies with the most would-reject findings
- AND the enforced policies SHALL appear after every audit-only policy
- AND the URL SHALL contain `sort=would_reject`, `order=desc`, and `size=10`
- AND the console SHALL send no request for the sort or the page change

#### Scenario: WEB-PADM-02.04 -- Unsortable columns and invalid URL values

- GIVEN the admin opens `/admin/platform-policies?sort=rules&size=7&q=` followed by 3000 characters
- WHEN the list renders
- THEN it SHALL sort by Policy, ascending, show 20 rows per page, and apply no search
- AND the Applies to and Rules column headers SHALL NOT offer a sort control

---

### Requirement: WEB-PADM-03 -- Global Enforcement Toggle With Impact Confirmation

The admin panel SHALL present the global enforcement toggle (`audit` or `enforce`,
PLAT-PGP-06) and SHALL require a confirmation in both directions before it changes.
The confirmation SHALL show the gateways the change affects and the last 24 hours of
findings for the affected scope, so the administrator sees impact before enforcing.
The confirmation SHALL take its counts and its list of at most 10 most affected
gateways from the global enforcement impact summary (PLAT-PGP-24); a policy mode
confirmation SHALL take them from that policy's enforcement impact summary. A
confirmation SHALL show the number of affected gateways, not one row per gateway in
the fleet, and SHALL show a gateway id where the summary omits the gateway name.
Raising the toggle to `enforce` SHALL be presented as a higher-consequence action
than lowering it, consistent with the material-consequence content rules
(UIS-CONT-03).

#### Scenario: WEB-PADM-03.01 -- Switch to Enforced Shows Affected Gateways and Findings

- GIVEN the global toggle is `audit`
- WHEN the admin switches it to `enforce`
- THEN a confirmation SHALL show the affected-gateway counts, at most 10 most affected gateways, and the last 24 hours of findings from the global enforcement impact summary
- AND the change SHALL apply only after the admin confirms

---

### Requirement: WEB-PADM-04 -- Policy Detail View

The policy detail view SHALL show the policy's rendered rules in plain words
(PLAT-PGP-17) alongside the Cedar source, the `userMessage`, and the
`documentationUrl`. It SHALL show, per targeted gateway, the rollout state
(`Applied`, `Pending`, or `Unsupported`) and that gateway's findings, and SHALL show
the policy's audit findings with filters. A statement the renderer cannot summarize
SHALL be shown as its Cedar source with the policy message, never hidden.

Data sources (UIS-PERF-02):

- The overview's rollout status SHALL use the policy's `status.rollout` counts.
- The **Gateways** tab SHALL read the policy's gateways sub-collection
  (PLAT-PGP-23) one page at a time, with page-size options 10, 20, 50, and 100
  (default 20). Search by gateway name or id (debounced 250 milliseconds, at most
  50 characters), the condition filter, and column sort SHALL run on the server,
  and their state SHALL be part of the URL and of the query identity. Gateway names
  SHALL come from the sub-collection rows; a row without `gateway_name` SHALL show
  its gateway id.
- The **Audit findings** tab SHALL read the per-policy findings sub-collection
  (PLAT-PGP-21) one page at a time, with page-size options 10, 20, 50, and 100
  (default 20), and SHALL show each finding's server-joined `gateway_name`, or its
  gateway id when the name is omitted. Its gateway filter SHALL be a typeahead that
  searches the gateways sub-collection (page size 10, debounced 250 milliseconds),
  not a list of every targeted gateway.
- The detail view SHALL send no separate gateway or gateway-name lookup.

Both tabs SHALL use the shared `ResourceTable` (`patterns/collection-table.md`),
with pagination above and below the table, the filtered and initial empty states,
and the load states of the shared table.

- **Gateways tab.** The **Gateway**, **Applied** (condition), and **Would reject**
  columns SHALL be sortable, through the sub-collection's `orderBy` fields
  `gateway_name`, `condition`, and `would_reject_24h`. The default order SHALL be
  Gateway, ascending. The **Revision**, **Enforcement**, and **Detail** columns
  SHALL NOT be sortable (see Approved Departures).
- **Audit findings tab.** The tab SHALL have no search input, because the findings
  sub-collection declares no `search` field; its toolbar SHALL hold the gateway
  typeahead and the outcome filter. The **Time** column SHALL be sortable through
  `orderBy=occurred_at`, with the default `occurred_at desc` (newest first). The
  **Gateway**, **User**, **Outcome**, and **Detail** columns SHALL NOT be sortable
  (see Approved Departures).

Both tabs SHALL follow `patterns/detail-tab-section.md`. Each tab SHALL begin with
a section heading, a short description of what the tab lists for this policy, and a
refresh action that refetches only that tab's query. The heading block SHALL stay
visible in every state of the tab: loaded, loading, empty, filtered empty, and load
error. While a tab's first page loads, the shared table SHALL show a spinner with a
localized accessible label in place of its rows. When a tab's query fails, the tab
SHALL show an inline danger alert in place of its rows, with a **Retry** action that
refetches that tab's query, and SHALL keep its heading block and toolbar
(`patterns/error-recovery.md`). While the refetch is in flight, **Retry** SHALL be
disabled and show progress; when it fails again, the alert SHALL stay.

The detail view SHALL show the Loading, Not found, and Load error states of the
policy request that the WEB-PADM-17 table lists, chosen from the typed policy
failure kind, with the same presentation: Not found has no **Retry**, Load error
keeps its **Retry** disabled and in progress until the refetch settles, and both
link back to the platform policies list.

The **Audit findings** tab title SHALL show the findings count: the `total` that the
findings sub-collection reports for the tab's current gateway and outcome filters.
The count is a server-computed total (UIS-PERF-02), never a tally of loaded rows. To
show it, the detail view SHALL read the first findings page whichever tab is open,
while the **Gateways** tab sub-collection SHALL be read only while the **Gateways**
tab is active (see Approved Departures). While the findings count is not known, the
tab title SHALL show no count; it SHALL NOT show zero.

The detail view SHALL keep its selected tab and the state of both tabs in validated
URL search parameters, read and written through the shared URL-state module
(`architecture.spec.md`, WEB-DATA-05). The two collections SHALL use the prefixes
`gateways-` and `findings-`:

| Parameter | Accepted values | Default |
| --- | --- | --- |
| `tab` | `overview`, `gateways`, `findings` | `overview` |
| `gateways-search` | Text of at most 50 characters | Empty |
| `gateways-condition` | `applied`, `pending`, `unsupported` | All conditions |
| `gateways-sort` | `gateway_name`, `condition`, `would_reject_24h` | `gateway_name` |
| `gateways-order` | `asc`, `desc` | `asc` |
| `gateways-page` | Integer from 1 to 999999999 | `1` |
| `gateways-size` | `10`, `20`, `50`, `100` | `20` |
| `findings-gateway` | A gateway id: text of at most 64 characters | All gateways |
| `findings-outcome` | `would-reject`, `would-add-defaults` | All outcomes |
| `findings-order` | `asc`, `desc` (the Time sort) | `desc` |
| `findings-page` | Integer from 1 to 999999999 | `1` |
| `findings-size` | `10`, `20`, `50`, `100` | `20` |

A change to a search or a filter SHALL replace the current history entry. A change of
tab, sort, page, or page size SHALL add a history entry (WEB-DATA-05).

When the `gateways-page` or `findings-page` value is past the last page of its tab,
for example from a shared URL with a large page or after the matching rows change,
that tab SHALL show its loading state and then replace the URL state with the last
page, without adding a history entry. This is the page-past-end rule of the policies
list (WEB-PADM-02) and of the platform service accounts list
(`platform-service-accounts.spec.md`, WEB-PSA-06.05, WEB-PSA-20).

#### Scenario: WEB-PADM-04.01 -- Detail Shows Rendered Rules, Source, and Per-Gateway Rollout

- GIVEN an enforced policy targeting several gateways, one of which is `Unsupported`
- WHEN the admin opens the policy detail view
- THEN it SHALL show the rendered rules and the Cedar source
- AND it SHALL show each targeted gateway's rollout state including the `Unsupported` gateway, with that gateway's findings

#### Scenario: WEB-PADM-04.02 -- The Gateways Tab Pages on the Server

- GIVEN a fixture with a `target: all` policy and 500 live gateways
- WHEN the admin opens the policy's **Gateways** tab cold
- THEN the console SHALL request one page of `.../gateways` with `size=20` and show 20 rows and a total of 500
- AND a page change, a search, or a sort SHALL each request one new page, and every request URL SHALL be shorter than 2 KiB

#### Scenario: WEB-PADM-04.03 -- A Gateway Without a Readable Name Shows Its Id

- GIVEN a sub-collection row whose `gateway_name` the server omitted
- WHEN the **Gateways** tab renders the row
- THEN the row SHALL show the gateway id in the gateway column
- AND the console SHALL NOT send a request to resolve the name

#### Scenario: WEB-PADM-04.04 -- Findings sort by time on the server

- GIVEN a policy with 60 findings and the **Audit findings** tab open with the default order
- WHEN the admin sorts the **Time** column ascending
- THEN the console SHALL request one findings page with `orderBy=occurred_at asc`
- AND the URL SHALL contain `findings-order=asc`
- AND the **Gateway**, **User**, **Outcome**, and **Detail** column headers SHALL NOT offer a sort control

#### Scenario: WEB-PADM-04.05 -- Paging adds history and filtering replaces it

- GIVEN the admin is on page 1 of the policy **Gateways** tab
- WHEN the admin opens page 2 and then selects browser Back
- THEN the tab SHALL show page 1
- WHEN the admin types a gateway search
- THEN the URL SHALL contain `gateways-search` and the browser history SHALL contain no new entry

#### Scenario: WEB-PADM-04.06 -- A page past the end moves to the last page

- GIVEN a policy targets 45 gateways and the admin opens a shared URL with `tab=gateways` and `gateways-page=40`
- WHEN the gateways sub-collection response has no rows and a total of 45
- THEN the **Gateways** tab SHALL show its loading state
- AND the URL SHALL be replaced with `gateways-page=3`, with no new history entry
- AND the same SHALL hold for a `findings-page` past the last page of the **Audit findings** tab

#### Scenario: WEB-PADM-04.07 -- A tab load error keeps the section and offers Retry

- GIVEN the admin opens the **Gateways** tab of a policy
- WHEN the gateways sub-collection request fails
- THEN the tab heading, description, refresh action, and toolbar SHALL stay visible
- AND an inline danger alert with an enabled **Retry** action SHALL take the place of the rows
- WHEN the admin activates **Retry** and the request succeeds
- THEN the gateway rows SHALL replace the alert
- AND the same SHALL hold for a failed findings request on the **Audit findings** tab

#### Scenario: WEB-PADM-04.08 -- The findings count shows on every tab

- GIVEN a policy with 37 audit findings
- WHEN the admin opens the policy detail view on the **Overview** tab
- THEN the console SHALL request one findings page
- AND the **Audit findings** tab title SHALL show the count 37
- AND the console SHALL NOT request the gateways sub-collection until the **Gateways** tab is active

#### Scenario: WEB-PADM-04.09 -- A failed policy load offers Retry and a way back

- GIVEN the admin opens the detail view of a policy
- WHEN the policy request fails with a kind other than `not-found`
- THEN the view SHALL show the load error state with an enabled **Retry** action and a link back to the platform policies list
- WHEN the admin activates **Retry**
- THEN the load error state SHALL stay on screen, with **Retry** disabled and showing progress, until the refetch settles

---

### Requirement: WEB-PADM-05 -- Cedar Policy Editor and Live Validation

The create and edit experience SHALL provide a Cedar policy editor built on the
PatternFly code editor (`@patternfly/react-code-editor`, admitted per UIS-PFLY-11)
with line numbers and Cedar syntax highlighting. It SHALL validate the draft against
the HyperShell Cedar schema as the author edits and SHALL show diagnostics inline at
the offending line. A diagnostic SHALL name the line and suggest a fix, for example
that `context.cpuRequest` is not available and `context.cpuRequestMillis` (a `Long`
in millicores) should be used, or that `permit` is not allowed because platform
policies can only use `forbid` (PLAT-PGP-04). The editor SHALL NOT render
author-supplied policy text or diagnostics through any raw-HTML injection path; it
SHALL render React elements only.

Read-only Cedar (policy detail, snippet preview, the gateway Policies tab, and the
editor's loading placeholder) SHALL use the same Cedar syntax highlighting: one
shared tokenizer whose keyword lists the editor's Monarch grammar reuses, rendered
as React elements, with token colors that follow the PatternFly code editor theme
and meet AA contrast. The token colors SHALL be PatternFly palette tokens
(`--pf-t--color--*`), one light-theme and one dark-theme token for each token
role, each chosen to meet AA contrast on the code block background of its theme.
The stylesheet SHALL contain no hex color (RD-013).

#### Scenario: WEB-PADM-05.01 -- Inline Diagnostic Names the Line and Suggests a Fix

- GIVEN an author types a statement that uses `permit` or an unknown attribute
- WHEN the editor validates the draft
- THEN it SHALL show a diagnostic at that line naming the problem and suggesting the fix
- AND the author SHALL NOT be able to save a draft that fails write-time validation (PLAT-PGP-04)

---

### Requirement: WEB-PADM-06 -- Add-A-Rule Snippets

The editor SHALL offer an **Add a rule** menu of snippets (at least CPU request
range, CPU limit maximum, memory request range, memory limit maximum, GPU maximum,
allowed image registries, and roles that may use GPUs). Each snippet SHALL open a
small form that accepts Kubernetes quantities (for example `250m`, `16Gi`), convert
them to the schema units, and insert Cedar the plain-words renderer recognizes
(PLAT-PGP-03, PLAT-PGP-17), so an author can build a recognized rule without writing
Cedar by hand.

#### Scenario: WEB-PADM-06.01 -- Snippet Inserts Recognized Cedar From a Quantity Form

- GIVEN the author picks the CPU request range snippet and enters `250m` and `4`
- WHEN the form inserts the rule
- THEN the editor SHALL insert Cedar using `context.cpuRequestMillis` with the converted bounds
- AND the inserted rule SHALL be one the renderer displays in plain words

---

### Requirement: WEB-PADM-07 -- Reference Panel

The editor SHALL include a reference panel that lists what the language offers:
actions, principal attributes, resource attributes, and context attributes with
type, unit, and an example; the allowed operators; and what is **not** available for
v1 (`permit`, policy templates, quotas over other sandboxes, time conditions, and
the `ip()` extension until egress rules ship). The reference panel SHALL stay
consistent with the Cedar schema version the bundle carries (PLAT-PGP-03).

#### Scenario: WEB-PADM-07.01 -- Reference Lists Available and Unavailable Constructs

- GIVEN an author opens the reference panel
- WHEN it renders
- THEN it SHALL list the context attributes with type, unit, and example and the allowed operators
- AND it SHALL list the constructs not available in v1, including `permit` and `ip()`

---

### Requirement: WEB-PADM-08 -- Test Panel

The editor SHALL include a test panel that evaluates a sample request (resources,
image, and user roles, with missing values taking the fleet defaults) against the
draft and shows whether the request is Allowed or the statements that reject it. The
test panel SHALL use the same evaluation semantics as enforcement (forbid-only,
defaults applied), so a result in the panel matches what a gateway would decide.

#### Scenario: WEB-PADM-08.01 -- Sample Request Shows Allowed or the Rejecting Statements

- GIVEN a draft that forbids a CPU request above `4`
- WHEN the author tests a sample request with a CPU request of `8`
- THEN the panel SHALL show the request rejected and name the rejecting statement
- AND a sample request within the bounds SHALL show Allowed

---

### Requirement: WEB-PADM-09 -- Preview, Defaults Check, and Secrets Warning

The editor SHALL show a live preview of what users will see: the rendered rules on
the gateway Policies tab (statements the renderer cannot summarize marked "Shown as
Cedar") and the exact denial text for an example request (PLAT-PGP-14). It SHALL
check the draft against the fleet defaults (the default-request check, PLAT-PGP-04)
and block saving when the draft would forbid the defaults. It SHALL warn the author
not to put secrets, credentials, or internal hostnames in `userMessage`, because
every user who hits the rule can read it, and the `userMessage` SHALL be
externalized and localizable (UIS-I18N-04).

#### Scenario: WEB-PADM-09.01 -- Preview Shows Denial Text and Blocks a Defaults-Forbidding Draft

- GIVEN a draft whose rule would forbid the fleet default request
- WHEN the author views the preview
- THEN the preview SHALL show the example denial text and the rendered rules
- AND saving SHALL be blocked because the draft forbids the defaults (PLAT-PGP-04)

#### Scenario: WEB-PADM-09.02 -- Secrets Warning on userMessage

- GIVEN the author edits `userMessage`
- WHEN the field is shown
- THEN the editor SHALL warn against putting secrets, credentials, or internal hostnames in it

---

### Requirement: WEB-PADM-10 -- Hexagonal Boundary and Domain Probes

The admin panel SHALL keep its application workflows and external effects behind
application-owned ports, with React, TanStack Query, the BFF, and the generated SDK
outside the boundary (UIS-HEX). The API adapter SHALL map the policy endpoints to
domain types and map transport errors to typed operation errors (`403` to denied,
`409` to conflicted). The panel SHALL publish typed, versioned domain facts for its
workflows (policy loaded, validation outcome, mode-change confirmed, policy saved,
save denied) through the fan-out probe port (UIS-OBS), with no raw console or direct
telemetry calls and no secret or policy-author credential in a probe payload.

#### Scenario: WEB-PADM-10.01 -- Workflows and Effects Cross a Typed Boundary

- GIVEN the admin saves a policy and the API returns `409`
- WHEN the adapter maps the response
- THEN the panel SHALL receive a typed conflicted operation error, not a raw transport error
- AND the save-outcome domain fact SHALL be published through the probe port without any secret payload

---

### Requirement: WEB-PADM-11 -- Server-State Freshness and Localization

The admin panel SHALL load policies, rollout status, and findings through the
console's server-state layer with explicit staleness, refetch, and invalidation: a
successful policy write or mode change SHALL invalidate the affected list, detail,
gateways sub-collection, findings, and enforcement impact queries so the view
reflects the new state without a full reload. All user-facing
copy SHALL be externalized and localizable (UIS-CONT, UIS-I18N); rendered rule text
and denial previews SHALL be composed from localizable messages rather than
concatenated fragments.

Policy times, such as the policy updated time and the audit finding time, SHALL
use the shared date-and-time formatter: the localized medium date and time with
the time zone, and the localized **Unknown** value for a missing or invalid time
(`architecture.spec.md` WEB-I18N-01). A cell whose value does not apply, such as
the Would reject count of an enforced policy or gateway, or the revision or
detail message of a gateway that has not reported one, SHALL show the localized
**Not applicable** value, not a bare hyphen. The gateway Policies tab uses the
same formatter and values.

#### Scenario: WEB-PADM-11.01 -- A Write Invalidates and Refreshes the View

- GIVEN the admin changes a policy's mode
- WHEN the write succeeds
- THEN the affected list and detail queries SHALL be invalidated and refetched
- AND the new effective mode SHALL appear without a full-page reload

---

### Requirement: WEB-PADM-12 -- Verification

The admin panel's production pages SHALL be covered by production Storybook
stories and SHALL pass the web-console checks, including accessibility. Tests SHALL
cover the list sort keys, paging, and URL state (WEB-PADM-02), the detail URL state
and history entries, the **Gateways** tab sort, and the **Audit findings** Time sort
(WEB-PADM-04), the tab heading blocks and load error Retry (WEB-PADM-04), the
policy form focus move (WEB-PADM-16), the edit route load states (WEB-PADM-17), and the
detail tab content spacing and **Overview** layout (WEB-PADM-18). The
policies list, the
enforcement-toggle confirmation, the policy detail, and the Cedar editor states
(default, validation problems, add-a-rule snippet, and test request) SHALL each have
a governing story state. The policies list and the policy detail SHALL also each
have stories for the Loading, Load error (with Retry), and No access states, and
the policy detail SHALL have a Not found story (`patterns/foundations/state-coverage.md`). The policy detail **Gateways** and **Audit findings** tabs SHALL each have a Loading story and a Load error story that show the tab heading block (WEB-PADM-04). The policy edit route SHALL have Loading, Load error, and Not found stories (WEB-PADM-17), and the policy form SHALL have a validation failure story (WEB-PADM-16). The production policy detail stories for the **Overview**, **Gateways**, and **Audit findings** tabs, and the matching `Mockups/Administration/Platform policy detail` stories, SHALL show the tab content spacing and the **Overview** layout of WEB-PADM-18. The list, the detail **Gateways** tab, the detail
**Audit findings** tab, and the enforcement confirmation SHALL each have a
high-volume test with a fixture of at least 500 gateways that asserts the cold-load
request count, the rows transferred, and a longest request URL shorter than 2 KiB
(UIS-PERF-02).

#### Scenario: WEB-PADM-12.01 -- Governed States Have Stories and Pass the Checks

- GIVEN the admin panel production pages
- WHEN the web-console checks run
- THEN each governed state (list, toggle confirmation, policy detail, and the editor states) SHALL have a story
- AND the production pages SHALL pass the web-console checks, including accessibility

#### Scenario: WEB-PADM-12.02 -- Load and access states have stories

- GIVEN the production Storybook stories for the policies list and the policy detail
- WHEN a reviewer opens them
- THEN each page SHALL have a Loading, a Load error, and a No access story
- AND the policy detail SHALL have a Not found story
- AND the policy detail **Gateways** and **Audit findings** tabs SHALL each have a Loading and a Load error story
- AND the policy edit route SHALL have a Loading, a Load error, and a Not found story

#### Scenario: WEB-PADM-12.03 -- Detail stories show the tab spacing and Overview layout

- GIVEN the production and mockup Storybook stories for the policy detail **Overview**, **Gateways**, and **Audit findings** tabs
- WHEN a reviewer opens them
- THEN each story SHALL show the tab content one PatternFly medium spacer below the tab bar (WEB-PADM-18)
- AND the **Overview** stories SHALL show the two aligned columns of section cards of WEB-PADM-18, each card with an `h2` section heading

---

### Requirement: WEB-PADM-13 -- Console Help Page Suggestion for the Documentation URL

When the draft has a non-empty name, contains a CPU or memory rule
(WEB-PADM-06), and its `documentationUrl` is empty, the editor SHALL offer a
one-click suggestion that
fills `documentationUrl` with the console resource limit help page:
`<console origin>/docs/refusals/resource-limits?policy=<policy name>`, with the
policy name URL-encoded (`user-documentation.spec.md` WEB-UDOC-09). The
suggestion SHALL NOT replace a value the author has entered, and the author MAY
edit or remove the suggested value before saving. A signed-out user can open the
page, so the link in a denial reason (PLAT-PGP-14) works from the OpenShell CLI
without a sign-in first (WEB-UDOC-02).

#### Scenario: WEB-PADM-13.01 -- Suggestion fills an empty documentation URL

- GIVEN a new draft named `sandbox-cpu-limit` with a CPU limit maximum rule and an empty `documentationUrl`
- WHEN the author accepts the suggestion
- THEN `documentationUrl` SHALL be `<console origin>/docs/refusals/resource-limits?policy=sandbox-cpu-limit`

#### Scenario: WEB-PADM-13.02 -- An entered URL is kept

- GIVEN a draft with a CPU rule whose `documentationUrl` is already `https://example.com/limits`
- WHEN the editor renders
- THEN the editor SHALL NOT offer to replace it
- AND `documentationUrl` SHALL stay `https://example.com/limits`

#### Scenario: WEB-PADM-13.03 -- No suggestion before the draft has a name

- GIVEN a new draft with a CPU limit maximum rule, an empty name, and an empty `documentationUrl`
- WHEN the editor renders
- THEN the editor SHALL NOT offer the suggestion, so a suggested link always names the policy

---

### Requirement: WEB-PADM-14 -- Policy Delete Result

A successful policy delete from the policy detail view SHALL go to the policies
list and report the result there with the operation-result toast
(`patterns/operation-result.md`), as the platform service account delete does
(`web-console/platform-service-accounts.spec.md`, WEB-PSA-15). The console SHALL
pass the result to the list through navigation state, not through the URL.

- The toast SHALL be a success toast titled **Policy {name} deleted**, with no end period
  (`patterns/foundations/voice-and-tone.md`), where
  `{name}` is the name of the policy as the detail view last loaded it.
- The toast SHALL be in a live alert group, SHALL NOT take focus, SHALL have a
  named close action, and SHALL close automatically after its timeout. The list
  SHALL stay usable while it is shown.
- After the toast is closed, by the user or by its timeout, the console SHALL
  clear the result from the navigation state, so that going back and forward in
  browser history does not show the toast again.
- A failed delete SHALL keep its existing handling: the console stays on the
  detail view and shows the write failure there (WEB-PADM-01.02 for a denial).

#### Scenario: WEB-PADM-14.01 -- Delete shows a toast on the list

- GIVEN the admin is on the detail view of the policy `no-large-sandboxes`
- WHEN the admin confirms Delete and the API accepts the delete
- THEN the console SHALL go to the policies list
- AND a success toast titled "Policy no-large-sandboxes deleted" SHALL be shown on the list
- AND focus SHALL NOT move to the toast

#### Scenario: WEB-PADM-14.02 -- A closed toast is not replayed

- GIVEN the delete toast for `no-large-sandboxes` is shown on the policies list
- WHEN the toast is closed by the user or by its timeout
- AND the admin goes back and forward in browser history to the policies list
- THEN the delete toast SHALL NOT be shown again

#### Scenario: WEB-PADM-14.03 -- A failed delete stays on the detail view

- GIVEN the admin is on the detail view of the policy `no-large-sandboxes`
- WHEN the admin confirms Delete and the API denies the delete
- THEN the console SHALL stay on the detail view and show the denied write failure
- AND no success toast SHALL be shown

---

### Requirement: WEB-PADM-15 -- Policy Classification Labels

The console SHALL show a policy's effective mode and a finding's outcome as compact
PatternFly labels with an icon or a distinct outline and visible text, not with the
inline status treatment (`patterns/inline-status.md`). These values classify a policy
or a finding: **Enforced** and **Audit only** say how a policy acts, and **Would
reject** and **Would add defaults** say what a finding found. They are not the
lifecycle status of a resource, so the shared status mapping does not apply to them.

- The labels SHALL come from the shared policy presentation of the gateway management
  UI package, so the admin panel and the gateway Policies tab
  (`gateway-list-detail.spec.md`, WEB-GLIS-26) show the same values the same way.
- Each label SHALL carry its meaning in visible text, never in color alone
  (`standards/ui/accessibility.spec.md`).
- The effective mode SHALL keep its visible reason next to the label (WEB-PADM-02).
- The rollout condition of a policy or of a gateway (**Applied**, **Pending**,
  **Unsupported**) is a status, and SHALL keep the shared inline status treatment.

#### Scenario: WEB-PADM-15.01 -- Mode and outcome use labels, rollout uses inline status

- GIVEN an enforced policy with a would-reject finding and one `Unsupported` gateway
- WHEN the admin opens the policy's **Gateways** and **Audit findings** tabs
- THEN the effective mode SHALL show as a compact label with the visible text Enforced
- AND the finding outcome SHALL show as a compact label with the visible text Would reject
- AND the `Unsupported` rollout condition SHALL use the inline status treatment with an icon and visible text

---

### Requirement: WEB-PADM-16 -- Policy Form Validation Focus

When the author submits the create or edit form and a required detail is missing, the
form SHALL NOT save. It SHALL mark each missing field with its error text, as it does
today, and SHALL move focus to the first invalid field in form order: **Name**, then
**User message**, then the gateway input of **Applies to** when the scope is selected
gateways and none is selected (`patterns/form-section.md`, Accessibility: move focus to
the first invalid field). Focus SHALL NOT move when the only reason the save is blocked
is the Cedar draft (invalid, still evaluating, or forbidding the defaults); that reason
keeps its visible text next to the save action (WEB-PADM-05, WEB-PADM-09). Entered
values SHALL be kept. When the Cedar draft blocks the save and a required detail is
missing at the same time, the save action SHALL stay disabled (`aria-disabled`) with the
Cedar reason next to it, so no submit occurs and focus does not move; the field errors
SHALL show when the author submits after the Cedar draft is valid (from WEB-PADM-05,
WEB-PADM-09, and the current `saveBlocked` order in `platform-policy-form-page.tsx`).

#### Scenario: WEB-PADM-16.01 -- Focus moves to the first missing field

- GIVEN an author on the new policy form entered a valid Cedar draft and a name
- AND left **User message** empty
- WHEN the author activates **Create policy**
- THEN no create request SHALL be sent
- AND **User message** SHALL show its error text
- AND focus SHALL move to the **User message** field

#### Scenario: WEB-PADM-16.02 -- The Cedar draft blocks without moving focus

- GIVEN an author's Cedar draft has a validation problem
- AND every detail field is filled
- WHEN the author views the form
- THEN the save action SHALL be disabled with the visible reason next to it
- AND focus SHALL stay where the author left it

#### Scenario: WEB-PADM-16.03 -- The Cedar draft blocks before the missing details

- GIVEN an author's Cedar draft has a validation problem
- AND left **Name** empty
- WHEN the author tries to submit the form
- THEN the save action SHALL be disabled with the Cedar reason next to it
- AND no request SHALL be sent, no field error SHALL show, and focus SHALL NOT move
- WHEN the author fixes the Cedar draft and activates **Create policy**
- THEN **Name** SHALL show its error text
- AND focus SHALL move to the **Name** field

---

### Requirement: WEB-PADM-17 -- Policy Edit Load States

The policy edit route SHALL follow the load states of the policy detail view
(`patterns/error-recovery.md`, `patterns/detail-page.md` Required states). It SHALL
choose the state from the typed policy failure kind that the adapter maps, never from
the transport status or the error text:

| State | When | Presentation |
| --- | --- | --- |
| Loading | The policy request has not settled | A spinner with a localized accessible label |
| Not found | The policy request failed with kind `not-found` (`404`) | A not found state that says the policy may have been deleted, with no **Retry** and a link back to the platform policies list |
| Load error | The policy request failed with any other kind | A load error state with a **Retry** action that refetches the policy, staying on screen with **Retry** disabled and showing progress until the refetch settles, and a link back to the platform policies list |

The not found and load error states SHALL use the titles and bodies of the policy
detail view's not found and load error states, so the two routes say the same thing.
The page SHALL NOT show the editor in these states. A user without
`platform-policy:admin` keeps the no-access state of WEB-PADM-01.

#### Scenario: WEB-PADM-17.01 -- A deleted policy shows not found with a way back

- GIVEN a policy was deleted
- WHEN an admin opens its edit route
- THEN the page SHALL show the not found state with no **Retry**
- AND it SHALL show a link to the platform policies list

#### Scenario: WEB-PADM-17.02 -- A failed load offers Retry and a way back

- GIVEN the policy request for the edit route fails with kind `unavailable`
- WHEN the page renders
- THEN it SHALL show the load error state with an enabled **Retry** action
- AND it SHALL show a link to the platform policies list
- WHEN the admin activates **Retry**
- THEN the load error state SHALL stay on screen, with **Retry** disabled and
  showing progress, until the request settles (error-recovery)
- WHEN the request succeeds
- THEN the editor SHALL render with the policy values

---

### Requirement: WEB-PADM-18 -- Policy Detail Tab Spacing and Overview Layout

**Tab content spacing.** On every tab of the policy detail view (**Overview**,
**Gateways**, and **Audit findings**), the tab content SHALL start below the bottom
border of the tab bar with the tab content spacing of
`patterns/detail-tab-section.md`: one PatternFly medium spacer
(`--pf-t--global--spacer--md`, the same value as the default gutter
`--pf-t--global--spacer--gutter--default`). This is the top spacing of a PatternFly
padded tab content body. The space SHALL apply once, to the tab panel, in every
state of the tab: loaded, loading, empty, filtered empty, and load error. The first
element of the panel (a section heading, an alert, a toolbar, or a spinner) SHALL
NOT touch the tab bar border. The inline start edge of the tab content SHALL stay
aligned with the start edge of the tab bar and the page header.

**Overview layout.** The **Overview** tab SHALL use a PatternFly `Grid` with the
default gutter. At the `lg` breakpoint and wider, it SHALL have two columns: a main
column of 7 of 12 grid columns and a summary column of 5 of 12 grid columns. Below
`lg`, the two columns SHALL stack in source order: the main column first, then the
summary column (`patterns/detail-page.md`, Responsive behavior).

Each column SHALL be a set of labeled sections, and each section SHALL be its own
PatternFly `Card` (`patterns/detail-page.md`: group information into stable,
labeled sections, and associate each section with its visible heading; the
canonical gateway detail page groups its Overview sections the same way). The card
border and padding separate the sections, so the Rules content and the Policy
summary never read as one block across the grid gutter:

| Column | Section | Content, in order |
| --- | --- | --- |
| Main | Rules | The rendered rules table (PLAT-PGP-17), or the no-recognized-rules text; then each statement that the renderer cannot summarize, as its Cedar source with the policy message (WEB-PADM-04); then the collapsed, expandable Cedar source |
| Main | Message for gateway members | The `userMessage` as a block quote; then the `documentationUrl` link, opening in a new browser tab, when the policy has one |
| Summary | Policy summary | A PatternFly `DescriptionList` (default vertical layout, term above description) with these groups: **Applies to** (the target summary); **Enforcement** (the effective mode and the reason, policy setting or platform setting); **Applied** (inline status of the rollout from the `status.rollout` counts, WEB-PADM-04); **Last updated** (the policy update time as a localized date and time; `Unknown` when the time is missing or invalid, `patterns/foundations/content-and-data.md`) |

Each card SHALL put its section heading in the `CardHeader` (inside `CardTitle`) and
its content in the `CardBody`, as on the gateway detail page. Every section heading
in both columns SHALL be an `h2` with the same PatternFly `Title` size as the section
headings of the **Gateways** and **Audit findings** tabs (WEB-PADM-04). The summary
card SHALL therefore have its own visible section heading; its description list
terms SHALL NOT act as the card's heading. Each card SHALL be a `section` labeled by
its heading.

Both columns SHALL start at the top of the tab panel. The first card of the main
column and the summary card SHALL share the same top edge. Each card SHALL keep the
height of its own content; the summary card SHALL NOT stretch to the height of the
main column.

The spacing SHALL be:

- Between a card heading and the card content: the PatternFly `Card` header and body
  spacing, the same in every card.
- Between the elements inside the **Rules** card body: one PatternFly medium spacer
  (`--pf-t--global--spacer--md`).
- Between consecutive cards of the main column: the PatternFly default gutter
  (`--pf-t--global--spacer--gutter--default`), the same space as between the two
  columns.

The **Overview** tab SHALL take its spacing from PatternFly layout props, layout
components, and spacer tokens, not from fixed pixel values
(`standards/ui/patternfly.spec.md`, UIS-PFLY-03).

The design reference mockup (`specs/web-console/mockups/admin/platform-policy-detail.tsx`)
SHALL show the same tab content spacing and **Overview** layout, so that the design
reference and production agree.

#### Scenario: WEB-PADM-18.01 -- Tab content has space below the tab bar on every tab

- GIVEN an admin opens the detail view of a policy
- WHEN the admin selects the **Overview**, the **Gateways**, and the **Audit findings** tab in turn
- THEN on each tab, the first element of the tab content SHALL start one PatternFly medium spacer below the bottom border of the tab bar
- AND the inline start edge of the tab content SHALL align with the start edge of the tab bar

#### Scenario: WEB-PADM-18.02 -- The spacing stays in the loading and load error states

- GIVEN an admin opens the **Gateways** tab of a policy
- WHEN the gateways sub-collection request has not settled, and later when it fails
- THEN the tab heading block SHALL start one PatternFly medium spacer below the bottom border of the tab bar in both states
- AND the same SHALL hold for the **Audit findings** tab

#### Scenario: WEB-PADM-18.03 -- The Overview columns line up

- GIVEN an admin opens the **Overview** tab of a policy in a viewport at the `lg` breakpoint or wider
- WHEN the tab renders
- THEN the main column SHALL show the Rules card and then the Message for gateway members card, each with an `h2` section heading in its card header
- AND the summary column SHALL show a Policy summary card with an `h2` section heading of the same size, followed by the **Applies to**, **Enforcement**, **Applied**, and **Last updated** groups
- AND the Rules card and the Policy summary card SHALL share the same top edge
- AND the two columns SHALL be separated by the card borders and one PatternFly default gutter

#### Scenario: WEB-PADM-18.04 -- The Overview columns stack at narrow widths

- GIVEN an admin opens the **Overview** tab of a policy in a viewport narrower than the `lg` breakpoint
- WHEN the tab renders
- THEN the main column cards SHALL show first and the Policy summary card SHALL show below them
- AND the page SHALL have no horizontal overflow

#### Scenario: WEB-PADM-18.05 -- A missing update time shows Unknown

- GIVEN a policy whose update time the API omitted
- WHEN the admin opens the **Overview** tab
- THEN the **Last updated** group SHALL show `Unknown`
- AND the summary column SHALL keep its other groups in the same order
