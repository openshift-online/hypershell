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
| shell |  |  |  |  |  |  |  | match |
| homepage |  |  |  |  |  |  |  | match |
| gateways |  |  |  |  |  |  |  | match |
| dashboard |  |  |  |  |  |  |  | match |
| platform policies |  |  |  |  |  |  |  | match |
| platform service accounts |  |  |  |  |  |  |  | match |
| terminal |  |  |  |  |  |  |  | match |
| docs |  |  |  |  |  |  |  | match |
| `packages/gateway-management-ui` |  |  |  |  |  |  |  | match |
| `packages/operational-dashboard-ui` |  |  |  |  |  |  |  | match |
| mockups |  |  |  |  |  |  |  | exception [^voice-mockups] |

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
| shell |  |  |  |  |  |  |  |
| homepage |  |  |  |  |  |  |  |
| gateways |  |  |  |  |  |  |  |
| dashboard |  |  |  |  |  |  |  |
| platform policies |  |  |  |  |  |  |  |
| platform service accounts |  |  |  |  |  |  |  |
| terminal |  |  |  |  |  |  |  |
| docs |  |  |  |  |  |  |  |
| `packages/gateway-management-ui` |  |  |  |  |  |  |  |
| `packages/operational-dashboard-ui` |  |  |  |  |  |  |  |
| mockups |  |  |  |  |  |  |  |

### Detail pages and forms

| Surface | `detail-page` | `detail-tab-section` | `create-flow` | `form-section` | `placement-choice` |
|---|---|---|---|---|---|
| shell |  |  |  |  |  |
| homepage |  |  |  |  |  |
| gateways |  |  |  |  |  |
| dashboard |  |  |  |  |  |
| platform policies |  |  |  |  |  |
| platform service accounts |  |  |  |  |  |
| terminal |  |  |  |  |  |
| docs |  |  |  |  |  |
| `packages/gateway-management-ui` |  |  |  |  |  |
| `packages/operational-dashboard-ui` |  |  |  |  |  |
| mockups |  |  |  |  |  |

### States and recovery

| Surface | `empty-state` | `error-recovery` | `permission-gate` | `metric-unavailable` | `operation-result` |
|---|---|---|---|---|---|
| shell |  |  | match |  |  |
| homepage |  |  | n/a |  |  |
| gateways |  |  | n/a |  |  |
| dashboard |  |  | exception [^pg-dashboard] |  |  |
| platform policies |  |  | match |  |  |
| platform service accounts |  |  | match |  |  |
| terminal |  |  | n/a |  |  |
| docs |  |  | n/a |  |  |
| `packages/gateway-management-ui` |  |  | n/a |  |  |
| `packages/operational-dashboard-ui` |  |  | n/a |  |  |
| mockups |  |  | n/a |  |  |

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

### Dashboards

| Surface | `dashboard-page` | `dashboard-section` | `status-summary` | `status-chart` |
|---|---|---|---|---|
| shell |  |  |  |  |
| homepage |  |  |  |  |
| gateways |  |  |  |  |
| dashboard |  |  |  |  |
| platform policies |  |  |  |  |
| platform service accounts |  |  |  |  |
| terminal |  |  |  |  |
| docs |  |  |  |  |
| `packages/gateway-management-ui` |  |  |  |  |
| `packages/operational-dashboard-ui` |  |  |  |  |
| mockups |  |  |  |  |

### Commands and secrets

| Surface | `command-output` | `command-steps` | `one-time-secret` | `provisioning-progress` |
|---|---|---|---|---|
| shell |  |  |  |  |
| homepage |  |  |  |  |
| gateways |  |  |  |  |
| dashboard |  |  |  |  |
| platform policies |  |  |  |  |
| platform service accounts |  |  |  |  |
| terminal |  |  |  |  |
| docs |  |  |  |  |
| `packages/gateway-management-ui` |  |  |  |  |
| `packages/operational-dashboard-ui` |  |  |  |  |
| mockups |  |  |  |  |

## When to rerun

- When a foundation or pattern is added or changed, re-audit only its column in
  every row. Add a column for a new entry to its group's table.
- When a surface changes, re-audit only its row in every table.
- When an owning spec adds or removes an exception, update the cells that link
  to it.
