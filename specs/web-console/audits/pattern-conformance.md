# Web Console Pattern Conformance Audit

This file records how each web console surface conforms to the UI pattern
library in `specs/web-console/patterns/`. It is reusable: a later audit
rechecks only the columns or rows that changed. Each cell links to the evidence,
the fix, or the owning-spec exception.

## How to run the audit

### Surfaces

Audit these surfaces. Each one is a row in the matrix.

| Surface | Source |
|---|---|
| shell | `components/web-console/app/features/shell/` |
| homepage | `components/web-console/app/features/homepage/` |
| gateways | `components/web-console/app/features/gateways/` |
| dashboard | `components/web-console/app/features/dashboard/` and the dashboard route modules in `components/web-console/app/routes/` (`dashboard*.tsx`, `metrics.tsx`, and `home.tsx` on the dashboard host) |
| platform policies | `components/web-console/app/features/platform-policies/` and `routes/admin-platform-polic*.tsx` |
| platform service accounts | `components/web-console/app/features/platform-service-accounts/` and `routes/platform-service-account*.tsx` |
| terminal | `components/web-console/app/features/terminal/` |
| docs | `components/web-console/app/features/docs/` |
| `packages/gateway-management-ui` | `packages/gateway-management-ui/src/` |
| `packages/operational-dashboard-ui` | `packages/operational-dashboard-ui/src/` |
| mockups | `specs/web-console/mockups/` |

`packages/fleet-dashboard-ui` and `packages/spec-viewer-ui` are out of scope
for now. To add one later, add a row to the Surfaces table and to every matrix
table, then fill that row.

### Sources of truth

- `specs/web-console/patterns/index.yaml` lists every foundation and pattern.
  Each entry is one matrix column. Read the entry's document and open its
  canonical `story` before you audit the column.
- The rules-and-design checks RD-001 to RD-019 in
  `skills/web-console/ui-change-flow/references/checks/rules-and-design.md`
  say how to apply the library and which checks a surface must pass.
- The owning feature spec of a surface records every approved exception. An
  exception that is not in the owning spec is a mismatch.

### Cell values

| Value | Meaning |
|---|---|
| `match` | The surface follows the pattern. |
| `mismatch` | The surface breaks a rule of the pattern, and no owning spec records an exception. |
| `exception` | The surface departs from the pattern, and the owning spec records the departure and its reason. |
| `n/a` | The pattern cannot apply to the surface. |

An empty cell has not been audited yet.

### Recording evidence

Give every `mismatch` and `exception` cell a footnote under its table. The
footnote states:

- the evidence: `file:line` or the file, and the Storybook story title;
- the pattern rule that is broken;
- a link to the fix (issue or pull request) or to the owning-spec exception.

A `match` or `n/a` cell needs no footnote. Fix a mismatch when the pattern is
right and the code drifted. Record an exception in the owning spec when the
surface has a real reason to differ. File a follow-up when the pattern itself is
wrong or is missing a case.

## Matrix

The matrix has one table for each pattern group. Each table has the surfaces as
rows and only that group's foundation and pattern IDs as columns.

### Foundations

| Surface | `page-layout` | `status-vocabulary` | `icon-status-tokens` | `state-coverage` | `responsive-behavior` | `content-and-data` | `terminology` | `voice-and-tone` |
|---|---|---|---|---|---|---|---|---|
| shell | match | match | match | match | match | match | match | match |
| homepage | match | match | match | match | match | match | match | match |
| gateways | match | match | match | match | match | match | match | match |
| dashboard | match | match | match | match | match | match | match | match |
| platform policies | match | match | match | match | match | match | match | match |
| platform service accounts | match | match | match | match | match | match | match | match |
| terminal | match | match | match | match | match | match | match | match |
| docs | match | match | match | match | match | match | match | match |
| `packages/gateway-management-ui` | match | match | match | match | match | match | match | match |
| `packages/operational-dashboard-ui` | match | match | match | match | match | match | match | match |
| mockups | match | match | exception [^icon-mockups] | match | exception [^responsive-mockups] | match | match | exception [^voice-mockups] |

The issue #1353 pull request
([#1478](https://github.com/openshift-online/hypershell/pull/1478)) fixed the
drift that this audit found in these columns. Each `match` cell above records
the state after that fix: the header and single `h1` on the homepage, breadcrumbs
on docs articles, the shared status mapping, icons, and chart color tokens in
the dashboards and mockups, the required Storybook states, localized dates with
the time zone, and `Unknown` or `Not applicable` instead of a bare hyphen.

The issue #1357 pull request
([#1505](https://github.com/openshift-online/hypershell/pull/1505)) fixed the
homepage `icon-status-tokens` cell (the Gateway health tone and donuts use the
shared status icons and chart status colors) and the
`packages/operational-dashboard-ui` `state-coverage` cell (the Platform
inventory dashboard error and partial-load alerts).

[^icon-mockups]: **Exception.** The delivery-pipeline mockup shows a static
    in-progress icon for a running stage instead of a Spinner. Evidence:
    `specs/web-console/mockups/dashboards/delivery-pipeline/delivery-pipeline-surface.tsx`,
    story `Mockups/Glass/Delivery`. Rule: `icon-status-tokens`
    uses a Spinner for work in progress. Exception recorded in
    [`fleet-dashboard-delivery-pipeline.spec.md` FLT-DLV-04](../../platform/fleet-dashboard-delivery-pipeline.spec.md).

[^responsive-mockups]: **Exception.** The delivery-pipeline mockup keeps the
    sideways-scrolling Changes on main strip. Evidence:
    `specs/web-console/mockups/dashboards/delivery-pipeline/delivery-pipeline.module.css`,
    story `Mockups/Glass/Delivery`. Rule: `responsive-behavior`
    lets content wrap instead of scrolling sideways. Exception recorded in
    [`fleet-dashboard-delivery-pipeline.spec.md` FLT-DLV-03](../../platform/fleet-dashboard-delivery-pipeline.spec.md).

[^voice-mockups]: **Exception.** The delivery-pipeline mockup keeps
    `Refreshing...` because it is the design reference for the fleet dashboard,
    which is outside this audit's scope, and FLT-DLV-01.03 requires that exact
    header text. Evidence:
    `specs/web-console/mockups/dashboards/delivery-pipeline/delivery-pipeline-surface.tsx:1077`.
    Rule: `voice-and-tone` HyperShell override banning trailing ellipses.
    Exception recorded in
    [`fleet-dashboard-delivery-pipeline.spec.md` FLT-DLV-01.03](../../platform/fleet-dashboard-delivery-pipeline.spec.md).

### Collections and actions

| Surface | `collection-table` | `filter-toolbar` | `destructive-action` | `url-state-persistence` | `inline-status` | `application-shell` | `landing-card-grid` |
|---|---|---|---|---|---|---|---|
| shell | n/a | n/a | n/a | n/a | n/a | match | n/a |
| homepage | n/a | n/a | n/a | n/a | match | n/a | match |
| gateways | match | match | match | match | exception [^is-policy-labels] | n/a | n/a |
| dashboard | n/a | n/a | n/a | n/a | n/a | n/a | n/a |
| platform policies | exception [^ct-policies] | match | match | match | exception [^is-policy-labels] | n/a | n/a |
| platform service accounts | exception [^ct-psa] | match | match | exception [^us-psa] | match | n/a | n/a |
| terminal | n/a | n/a | n/a | n/a | n/a | n/a | n/a |
| docs | n/a | n/a | n/a | match | n/a | n/a | n/a |
| `packages/gateway-management-ui` | match | match | match | match | exception [^is-policy-labels] | n/a | n/a |
| `packages/operational-dashboard-ui` | n/a | n/a | n/a | n/a | n/a | n/a | n/a |
| mockups | match | match | match | n/a | exception [^is-policy-labels] | match | match |

These columns were audited for #1354. The cells show the result after the #1354
pull request, which makes these changes:

- `collection-table`: the platform policies list and the policy Gateways and
  Audit findings tabs, and the platform service account Owners and Gateways
  tabs, use the shared `ResourceTable`. The policies mockup has sortable
  columns and pagination.
- `filter-toolbar`: the gateway list shows bulk Delete and Clear selection only
  while a gateway is selected, in production and in the canonical mockup
  (WEB-UIEX-08.10). The header selection control stays visible.
- `destructive-action`: Revoke and Delete service account, Remove access, and
  leaving setup without saving a one-time client secret use the warning icon
  with a `danger` button. Reversible self role changes and self-owner removal
  use the primary button without a warning icon. The gateway detail mockup's
  Remove access and self role change dialogs follow the same rules.
- `url-state-persistence`: every route reads and writes its collection and tab
  state through the shared typed module
  `components/web-console/app/lib/url-state.ts` (WEB-DATA-05). This adds the
  User access table (`access-` parameters), the platform service account
  Gateways tab (`gateways-page`, `gateways-size`), and the policy list and
  detail parameters, and limits every search text.
- `inline-status`: the platform service account status passes only the
  `degraded` override to the shared `GatewayStatus`; the override is recorded
  in WEB-PSA-07, as `patterns/inline-status.md` requires. The homepage gateway
  summary renders the shared `GatewayStatus` with no route-local status mapper,
  after the #1353 pull request
  ([#1478](https://github.com/openshift-online/hypershell/pull/1478)).
- `application-shell`: the mockup shell has no Gateway compare entry, lists
  Documentation, shows the hsctl terminal trigger in the masthead, and names
  its breadcrumb.

The dashboard, terminal, and `packages/operational-dashboard-ui` surfaces have
no resource collection, destructive action, URL state, or lifecycle status
outside the dashboard patterns (`dashboard-section`, `status-summary`,
`status-chart`), so these columns do not apply. The homepage gateway list is a
short list without columns to compare. The docs home task cards are an article
index inside the docs article layout, not a landing page; the docs install page
keeps its OS tab in the shared module, and the runbook `name` value only
prefills a form. Pages other than the shell own no shell regions; the mockups
row covers `MockupShell`. The mockups have no routing, so their URL state does
not apply.

[^is-policy-labels]: **Exception.** The effective policy mode (**Enforced**,
    **Audit only**) and the finding outcome (**Would reject**, **Would add
    defaults**) show as compact labels from the shared policy presentation, not
    as inline status, because they classify a policy or a finding and are not a
    lifecycle status. The rollout condition keeps the inline status treatment.
    Evidence:
    `packages/gateway-management-ui/src/policies/policy-presentation.tsx`
    (mode and outcome labels), used by the gateway Policies tab and the admin
    panel; stories `Production/Gateways/Gateway detail` and
    `Production/Administration/Platform policies`; mockup
    `specs/web-console/mockups/admin/platform-policies.tsx` (`ModeLabel`).
    Rule: `inline-status` (no chip around a status). Exception recorded in
    [`platform-policy-admin.spec.md` WEB-PADM-15](../platform-policy-admin.spec.md)
    and its Approved Departures.

[^ct-policies]: **Exception.** The policies list does not sort **Applies to**
    and **Rules**, which have no scalar order. The policy Gateways tab does not
    sort **Revision**, **Enforcement**, and **Detail**, and the Audit findings
    tab sorts only **Time**, because the sub-collections order only by the
    fields PLAT-PGP-23 and PLAT-PGP-21 declare. Evidence:
    `components/web-console/app/features/platform-policies/platform-policies-page.tsx`
    and `platform-policy-detail-page.tsx` (`sortable: false` columns); stories
    `Production/Administration/Platform policies` and
    `Production/Administration/Platform policy detail`.
    Rule: `collection-table` (sort every column). Exception recorded in
    [`platform-policy-admin.spec.md` WEB-PADM-02 and WEB-PADM-04](../platform-policy-admin.spec.md)
    and its Approved Departures.

[^ct-psa]: **Exception.** The Gateways tab columns do not sort, because the
    gateways list of a platform service account has a fixed order
    (PLAT-PSA-19). The Owners tab is unpaged, because an account has at most 20
    owners, and sorts in the browser. Evidence:
    `components/web-console/app/features/platform-service-accounts/platform-service-account-gateways-tab.tsx`
    and `platform-service-account-owners-tab.tsx`; story
    `Production/Platform service accounts/Detail`. Rule: `collection-table`
    (sort every column; pagination above and below). Exception recorded in
    [`platform-service-accounts.spec.md` WEB-PSA-18 and WEB-PSA-20](../platform-service-accounts.spec.md).

[^us-psa]: **Exception.** The Owners tab keeps its sort in component state, not
    in the URL, because the list is bounded and unpaged. The Gateways tab keeps
    its page and page size in the `gateways-page` and `gateways-size`
    parameters. Evidence:
    `components/web-console/app/features/platform-service-accounts/platform-service-account-owners-tab.tsx`;
    story `Production/Platform service accounts/Detail`. Rule:
    `url-state-persistence` (sort in the URL). Exception recorded in
    [`platform-service-accounts.spec.md` WEB-PSA-18](../platform-service-accounts.spec.md).

### Detail pages and forms

| Surface | `detail-page` | `detail-tab-section` | `create-flow` | `form-section` | `placement-choice` |
|---|---|---|---|---|---|
| shell | n/a | n/a | n/a | n/a | n/a |
| homepage | n/a | n/a | n/a | n/a | n/a |
| gateways | match | match | match | match | match |
| dashboard | n/a | n/a | n/a | n/a | n/a |
| platform policies | match | exception [^dts-findings-count] | match | match | n/a |
| platform service accounts | match | match | match | match | n/a |
| terminal | n/a | n/a | n/a | n/a | n/a |
| docs | n/a | n/a | n/a | match | n/a |
| `packages/gateway-management-ui` | match | match | match | match | match |
| `packages/operational-dashboard-ui` | n/a | n/a | n/a | n/a | n/a |
| mockups | match | match | match | match | match |

These columns were audited for #1355. The cells show the result after the #1355
pull request, which makes these changes:

- `detail-page`: the gateway detail header, in production and in the detail
  mockup, states what the user can do on the page. The platform policy edit route tells a missing policy apart from a
  failed load and links back to the policies list. The gateway detail and
  Provision gateway mockups show breadcrumbs, and the detail mockup has
  Loading, Not found, Denied, and Error stories.
- `detail-tab-section`: the gateway Policies tab and the platform policy
  Gateways and Audit findings tabs keep their heading, description, and
  refresh while they load or fail, and a failed load shows an inline danger
  alert with Retry. This also fixes the `error-recovery` mismatch of the two
  platform policy tabs, which showed a failed load as plain text.
  `Production/Gateways/Gateway detail` has a loading story and a load-error
  story for every tab. Once its table loads, the Services tab keeps its
  refresh in the collection toolbar (WEB-GLIS-33); while the inventory loads
  or after it fails to load, a plain refresh button in the heading block takes
  its place, and Retry keeps the alert on screen until the read settles. The
  limits and rules tables of the gateway Policies tab are small, fixed,
  read-only tables, which `collection-table` now exempts from `ResourceTable`.
- `create-flow` and `form-section`: Provision gateway keeps its submit button
  disabled while a required value is missing, and each missing field states
  the reason in visible helper text (WEB-PLC-06). The platform policy form
  moves focus to the first invalid field. A denied create shows a
  permission-limited alert; every other failure keeps the generic alert.
  Rename (empty or unchanged name), Grant access, PSA Add owner, and the
  gateway service account create dialog keep their submit button disabled and
  state the missing input in visible helper text next to the field, and the
  Grant access subject fields are marked required. The gateway detail mockup
  shows the same disabled Rename and Create service account states.
  `Production/Gateways/Create gateway` and `Mockups/Gateways/Provision gateway`
  show availability loading, availability error, validation failure (required
  helpers with the submit button disabled), submitting, API failure, and
  permission-denied API failure.
- `placement-choice`: while availability loads, Provision gateway shows
  skeleton placeholders in the shape of the choices instead of disabled
  radios. Disabled choices show their reason as visible text, also linked to
  the radio for assistive technology, in production and in the mockup. The
  recommendation card stacks below the form on narrow screens.

The gateway name has no rule beyond being required on the REST create
(`POST /api/hypershell/v1/gateways`) that the console calls. Only the gRPC
handler limits a name to 255 bytes
(`components/api-server/plugins/gateways/grpc_handler.go`,
`ValidateStringField`), so Provision gateway states no name constraint and
only reports a blank name.

The shell, homepage, dashboard, terminal, and
`packages/operational-dashboard-ui` surfaces have no resource detail page,
create flow, or form. The docs runbook gateway step is a form inside a runbook
cell: it keeps the name constraint visible before Run and keeps Run disabled,
with the reason in the name helper text, until the input is valid; it has no
detail page or create flow, and it shows placement as a status line, not as a
choice. Platform policies and platform service accounts have no placement
choice.

[^dts-findings-count]: **Exception.** The platform policy detail view reads
    the Audit findings sub-collection whichever tab is open, because the Audit
    findings tab title shows the findings count. The Gateways tab still queries
    only while it is active. Evidence:
    `components/web-console/app/routes/admin-platform-policy.tsx`
    (`usePlatformPolicyFindings` has no active-tab flag, unlike the Gateways
    query); story `Production/Administration/Platform policy detail`. Rule:
    `detail-tab-section` (query only when the tab is active). Exception
    recorded in
    [`platform-policy-admin.spec.md` WEB-PADM-04](../platform-policy-admin.spec.md)
    and its Approved Departures.

### States and recovery

| Surface | `empty-state` | `error-recovery` | `permission-gate` | `metric-unavailable` | `operation-result` |
|---|---|---|---|---|---|
| shell | n/a | match | match | n/a | n/a |
| homepage | n/a | exception [^er-homepage] | n/a | n/a | n/a |
| gateways | n/a | n/a | n/a | n/a | n/a |
| dashboard | n/a | match | exception [^pg-dashboard] | n/a | n/a |
| platform policies | mismatch [^es-policies] | match | match | n/a | match |
| platform service accounts | match | match | match | n/a | exception [^or-psa] |
| terminal | n/a | match | n/a | n/a | n/a |
| docs | n/a | mismatch [^er-docs] | n/a | n/a | n/a |
| `packages/gateway-management-ui` | match | match | n/a | n/a | mismatch [^or-gmui] |
| `packages/operational-dashboard-ui` | mismatch [^es-odui] | match | n/a | mismatch [^mu-odui] | n/a |
| mockups | match | mismatch [^er-mockups] | n/a | n/a | n/a |

[^pg-dashboard]: **Exception.** `/dashboard/provisioning` and
    `/dashboard/inventory` redirect a signed-out user, or a signed-in user
    without the dashboard-operator role, to `/dashboard` instead of showing the
    gate's Signed out or No role state. They still use the shared gate's
    Checking and Access check failed states, and they request no metrics before
    the user is authorized. Evidence:
    `components/web-console/app/features/dashboard/require-dashboard-admin.tsx:112`
    (`RedirectUnlessDashboardOperator`, redirect at line 122),
    `components/web-console/app/routes/dashboard-provisioning.tsx:40` and
    `components/web-console/app/routes/dashboard-inventory.tsx:39` (the gate),
    with the metrics query at line 19 of each file inside the content that
    mounts only when the user is allowed; story
    `Production/Shell/Permission gate`. The other dashboard routes use the
    shared gate without an exception
    (`require-dashboard-admin.tsx:43` and `:70`). Rule: `permission-gate` HyperShell
    decision (replace the route with the Signed out or No role state).
    Exception recorded in
    [`provisioning-dashboard.spec.md` FR-002a](../provisioning-dashboard.spec.md)
    and [`platform-inventory.spec.md` PLAT-INV-06](../../platform/platform-inventory.spec.md).

The `empty-state`, `error-recovery`, `metric-unavailable`, and
`operation-result` columns were audited for #1356. Line numbers in these
footnotes are from `main` at `19261e44`, before the #1356 fixes. The #1356 pull
request fixes the gateway load and empty states, the gateway metrics error, the
dashboard Retry actions and metric-unavailable reasons, the homepage Retry, the
gateway and platform policy delete toasts, and the gateway-list mockup stories.
The cells above show the result after those fixes.

[^er-homepage]: **Exception.** An unavailable homepage section shows a warning
    alert with Retry instead of the danger alert the pattern uses for API
    errors, because one unavailable section does not stop the user's task.
    Evidence: `components/web-console/app/features/homepage/homepage.tsx`
    (`UnavailableContent`); story `Production/Homepage`. Rule:
    `error-recovery` (danger inline alert for API errors). Exception recorded
    in [`homepage.spec.md` WEB-HOME-10](../homepage.spec.md).

[^es-policies]: **Mismatch.** An empty policy gateways list on the policy
    detail page renders plain text with no EmptyState. Evidence:
    `components/web-console/app/features/platform-policies/platform-policy-detail-page.tsx:425`.
    Rule: `empty-state` (EmptyState with a title and the next action). Fix:
    #1441.

[^or-psa]: **Exception.** A failed enable on the platform service account row
    shows a danger toast, because it is a one-click row action with no dialog
    to hold an inline alert. A failed disable shows an inline alert in its
    confirmation modal. Evidence:
    `components/web-console/app/features/platform-service-accounts/platform-service-account-dialogs.tsx:1277-1286`.
    Rule: `operation-result` (failures stay inline). Exception recorded in
    [`platform-service-accounts.spec.md` WEB-PSA-14](../platform-service-accounts.spec.md).

[^er-docs]: **Mismatch.** The runbook gateway step shows load failures as
    plain text with no Retry. Evidence:
    `components/web-console/app/features/docs/runbook-gateway-step.tsx:304-311`
    and `:402-410`. Rule: `error-recovery` (inline danger alert with Retry).
    Fix: #1441.

[^or-gmui]: **Mismatch.** Removing a service account or an access grant shows
    no success result, and a failed endpoint copy on a gateway row shows a
    danger toast instead of inline feedback. Evidence:
    `packages/gateway-management-ui/src/service-accounts/service-account-row-actions.tsx:67-72`,
    `packages/gateway-management-ui/src/access/access-row-actions.tsx:223-228`,
    and `packages/gateway-management-ui/src/gateways/gateway-row-actions.tsx:185-211`.
    Rule: `operation-result` (confirm success with a toast; keep failures
    inline). Fix: #1441.

[^es-odui]: **Mismatch.** The cost dashboard Top gateways and By billing owner
    widgets render an empty table instead of an empty state. Evidence:
    `packages/operational-dashboard-ui/src/pages/cost-dashboard-page.tsx`
    (Top gateways and By billing owner widgets); story
    `Production/Dashboards/Cost`. Rule: `empty-state` (EmptyState with a title
    and the reason). Fix: #1441.

[^mu-odui]: **Mismatch.** Some summary counts show `0` when the metric is
    missing, instead of the metric-unavailable treatment. Evidence:
    `ProvisioningSnapshotCard` and `getResourceSummaryCounts` (`?? 0`
    fallbacks) in `packages/operational-dashboard-ui/src/`. Rule:
    `metric-unavailable` (never show a missing value as zero). Fix: #1441.
    The #1357 pull request fixed `AttentionRequiredCard`, which now shows the
    metric-unavailable state (WEB-OPS-30.03).

[^er-mockups]: **Mismatch.** Two mockups other than the canonical gateway list
    still say to refresh the page and offer no Retry. Evidence:
    `specs/web-console/mockups/dashboards/delivery-pipeline/delivery-pipeline-surface.tsx:1175-1177`
    (story `Mockups/Glass/Delivery`, Error) and
    `specs/web-console/mockups/homepage/homepage.tsx:254-270`, `:376`, and
    `:529` (story `Mockups/Homepage`, PartialData). Rule: `error-recovery`
    (Retry instead of refresh guidance). Fix: #1441.

### Dashboards

| Surface | `dashboard-page` | `dashboard-section` | `status-summary` | `status-chart` |
|---|---|---|---|---|
| shell | n/a | n/a | n/a | n/a |
| homepage | n/a | n/a | match | match |
| gateways | n/a | n/a | n/a | n/a |
| dashboard | match | match | match | match |
| platform policies | n/a | n/a | n/a | n/a |
| platform service accounts | n/a | n/a | n/a | n/a |
| terminal | n/a | n/a | n/a | n/a |
| docs | n/a | n/a | n/a | n/a |
| `packages/gateway-management-ui` | n/a | n/a | n/a | n/a |
| `packages/operational-dashboard-ui` | match | match | match [^ss-odui] | match |
| mockups | match | match | match | match |

These columns were audited for #1357. The cells show the result after the
#1357 pull request
([#1505](https://github.com/openshift-online/hypershell/pull/1505)), which:

- adds the total-failure danger alert with Retry, the partial-load warning,
  and the data age to the Platform inventory dashboard
  ([PLAT-INV-08 and PLAT-INV-09](../../platform/platform-inventory.spec.md)),
  and the partial-load warning and data age to the Provisioning dashboard
  ([FR-034](../provisioning-dashboard.spec.md)), so every production
  dashboard follows `dashboard-page`;
- shows the metric-unavailable state in the Attention required card and
  derives its header icon from the highest severity present
  ([WEB-OPS-30](../operational-dashboard.spec.md));
- derives the homepage Gateway health tone from the shared status mapping,
  with an unknown state, and uses the shared status icon in its header
  ([WEB-HOME-06](../homepage.spec.md));
- draws the homepage donuts with the shared `StatusDonutChart` and chart
  status colors, with localized legend text and a sandbox legend whose counts
  add up to the center total ([WEB-HOME-07](../homepage.spec.md)), and makes
  the mockup `DashboardDonut`, the homepage mockup donuts, and the mockup
  updated labels mirror production.

The homepage is not a dashboard page: it uses `page-layout` and its own cards,
so `dashboard-page` and `dashboard-section` do not apply. The gateway pages and
`packages/gateway-management-ui` show status with the shared status component,
not with a summary card or a status chart.

[^ss-odui]: **Match, count-only example.** The Attention required card shows
    counts with no link to a filtered list, because no filtered list of
    resources that need attention exists yet. The `status-summary` pattern
    allows a count-only summary in that case. Evidence:
    `AttentionRequiredCard` in
    `packages/operational-dashboard-ui/src/pages/dashboard-widget.tsx`, story
    `Production/Dashboards/Operational`, `AttentionUnavailable`. Example
    recorded in
    [`operational-dashboard.spec.md` WEB-OPS-30](../operational-dashboard.spec.md).

### Commands and secrets

| Surface | `command-output` | `command-steps` | `one-time-secret` | `provisioning-progress` |
|---|---|---|---|---|
| shell | n/a | n/a | n/a | n/a |
| homepage | n/a | n/a | n/a | n/a |
| gateways | match | match | mismatch [^ots-pkg] | mismatch [^pp-pkg] |
| dashboard | n/a | n/a | n/a | n/a |
| platform policies | n/a | n/a | n/a | n/a |
| platform service accounts | mismatch [^co-psa] | n/a | exception [^ots-psa] | mismatch [^pp-psa] |
| terminal | n/a | n/a | n/a | n/a |
| docs | mismatch [^co-docs] | n/a | n/a | mismatch [^pp-docs] |
| `packages/gateway-management-ui` | match | match | mismatch [^ots-pkg] | mismatch [^pp-pkg] |
| `packages/operational-dashboard-ui` | n/a | n/a | n/a | n/a |
| mockups | mismatch [^co-mockups] | mismatch [^cs-mockups] | mismatch [^ots-mockups] | mismatch [^pp-mockups] |

The `gateways` row composes the package pages (`GatewayPage` in
`components/web-console/app/routes/gateway.tsx`), so its cells follow the
package and share its footnotes. Its route adds the `useBlocker` leave guard of
the service account secret handoff and passes the provisioning session state to
the stepper, and both match.

Platform policies show policy source and evaluation results, which are not
commands to run. Docs runbook articles are outside `command-steps` by its
`not_when` entry. The package's `command-output` and `command-steps` cells match
after [#1436](https://github.com/openshift-online/hypershell/pull/1436):
every command uses the shared `CommandBlock`, which reports copy failure, the
duplicate command components are gone, and the endpoint and subject identifier
copies name their value and object.

[^co-psa]: **Mismatch.** The secret dialog's client ID copy now names the
    account
    ([#1436](https://github.com/openshift-online/hypershell/pull/1436),
    WEB-PSA-11.05). The details tab does not: its
    `CopyableValue` sets `toggleAriaLabel`, which a non-expandable
    `ClipboardCopy` ignores, and no `copyAriaLabel`. The hsctl login and CI job
    command copy names don't name the account. Evidence:
    `components/web-console/app/features/platform-service-accounts/platform-service-account-details-tab.tsx:67`
    and `:105`, `platform-service-account-dialogs.tsx` (login and CI job
    `CommandBlock`); story `Production/Platform service accounts/Detail`.
    Rule: `command-output` Accessibility (name the object) and identifier copy
    `not_when`. Fix: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^ots-psa]: **Exception.** The secret dialog has no acknowledgement checkbox
    and no leave confirmation; the info alert is the only reminder. The secret
    is hidden by default, has named reveal and copy controls, announces copy
    success and failure, and stays in local state. Evidence:
    `components/web-console/app/features/platform-service-accounts/platform-service-account-dialogs.tsx:830`
    (`SecretDialog`, secret field at line 917); story
    `Production/Platform service accounts/List`. Rule: `one-time-secret`
    (acknowledgement and leave guard). Exception recorded in
    [`platform-service-accounts.spec.md` WEB-PSA-11](../platform-service-accounts.spec.md).

[^pp-psa]: **Mismatch.** While an account is `provisioning`, the detail page
    shows an info alert and refetches. It shows no condition-driven progress.
    Evidence:
    `components/web-console/app/features/platform-service-accounts/platform-service-account-detail-page.tsx:114`;
    story `Production/Platform service accounts/Detail`. Rule:
    `provisioning-progress` HyperShell decision. Needs a decision between an
    exception in WEB-PSA-16 and a `not_when` case in the pattern:
    [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^co-docs]: **Mismatch.** Docs commands use `CommandBlock` through
    `DocsCommand`, but the runbook copy name "Copy command: Select gateway"
    does not name the gateway. Evidence:
    `components/web-console/app/features/docs/runbook-page.tsx:97`; story
    `Production/Docs`. Rule: `command-output` Accessibility (name the object).
    Fix: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^pp-docs]: **Mismatch.** The runbook gateway step follows the new gateway's
    stage as text in an output pane, with no conditions. Evidence:
    `components/web-console/app/features/docs/runbook-gateway-step.tsx:76`;
    story `Production/Docs`. Rule: `provisioning-progress` HyperShell
    decision. Needs a decision between an exception in WEB-UDOC-06 and a
    `not_when` case in the pattern: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^ots-pkg]: **Mismatch.** Choosing Return to setup in the leave confirmation
    removes the focused button, and nothing moves focus afterwards. The other
    rules hold, including the acknowledgement and the leave guard. Evidence:
    `packages/gateway-management-ui/src/service-accounts/service-account-create-dialog.tsx:708`;
    story `Production/Gateways/Gateway detail`. Rule: `one-time-secret`
    Accessibility (return focus after the confirmation closes). Fix:
    [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^pp-pkg]: **Mismatch.** No `ProgressStep` names its state. A pending step
    has the same title as the current one, and failed and warning steps show
    their state only through the variant icon. Evidence:
    `packages/gateway-management-ui/src/gateways/gateway-provisioning-stepper.tsx:162`;
    story `Production/Gateways/Gateway detail`. Rule: `provisioning-progress`
    Accessibility (identify current, complete, pending, warning, and failed
    steps). Fix: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^co-mockups]: **Mismatch.** The mockup `CommandBlock` never writes to the
    clipboard and always shows success, and the policies mockup copies the
    fitting sandbox command with `ClipboardCopy`. Mockups cannot import the
    production `CommandBlock`. Evidence:
    `specs/web-console/mockups/gateways/gateway-mockup-support.tsx:116`,
    `specs/web-console/mockups/gateways/gateway-policies-tab.tsx:501`; stories
    `Mockups/Gateways/Gateway detail` and `Mockups/Gateways/Gateway list`.
    Rule: `command-output` copy success and failure states, and no
    `ClipboardCopy` for a command. Fix: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^cs-mockups]: **Mismatch.** Copy all commands shows Copied without waiting
    for the clipboard write, and the steps use the non-copying mockup
    `CommandBlock`. Evidence:
    `specs/web-console/mockups/gateways/gateway-detail.tsx:517`; story
    `Mockups/Gateways/Gateway detail`. Rule: `command-steps` copy failure
    state. Fix: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^ots-mockups]: **Mismatch.** The service account setup modal shows the
    client secret in plain `ClipboardCopy`, with no reveal control, no
    acknowledgement and no leave confirmation. Evidence:
    `specs/web-console/mockups/gateways/gateway-detail.tsx:1951`; story
    `Mockups/Gateways/Gateway detail`. Rule: `one-time-secret` HyperShell
    decision and required states. Fix: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

[^pp-mockups]: **Mismatch.** The mockup stepper has no warning variant and
    ignores the phase, so it cannot show Condition warning or Unknown phase.
    Evidence: `specs/web-console/mockups/gateways/gateway-mockup-support.tsx:210`;
    story `Mockups/Gateways/Gateway detail`. Rule: `provisioning-progress`
    required states. Fix: [#1439](https://github.com/openshift-online/hypershell/issues/1439).

## When to rerun

- When a foundation or pattern is added or changed, re-audit only its column in
  every row. Add a column for a new entry to its group's table.
- When a surface changes, re-audit only its row in every table.
- When an owning spec adds or removes an exception, update the cells that link
  to it.
