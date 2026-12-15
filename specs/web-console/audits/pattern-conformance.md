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
