# Issue 1353 human review checklist: Storybook

Review PR [#1478](https://github.com/openshift-online/hypershell/pull/1478) for issue [#1353](https://github.com/openshift-online/hypershell/issues/1353).

## Setup

- [ ] Check out `implementer/spec-1353-foundations-pattern-audit`.
- [ ] Install dependencies with `pnpm install --frozen-lockfile`.
- [ ] Start production Storybook:

  ```sh
  pnpm --dir components/web-console storybook
  ```

- [ ] Open `http://127.0.0.1:6006`.
- [ ] Start mockup Storybook in a second terminal:

  ```sh
  pnpm --dir components/web-console storybook:mockups
  ```

- [ ] Open `http://127.0.0.1:6007`.

## Production stories

- [ ] **Production/Homepage → Default, NonAdministrator, Loading, GatewayHealthUnavailable, PartialPlatformData**
  - [ ] The page has exactly one visible `h1`.
  - [ ] The gray page background comes from the PatternFly secondary section; it is not an inline style.
  - [ ] Card titles are heading elements and the heading outline is logical.
  - [ ] Gateway and cluster statuses use the shared `GatewayStatus` treatment.
  - [ ] Unknown statuses are not rendered as success.
  - [ ] The unavailable cluster story shows a warning `Unavailable` status once, without redundant tooltip text.
- [ ] **Production/Gateways/Gateway list → Loaded, NonAdmin, Loading, Empty, LoadError, Denied**
  - [ ] Every state is understandable and recoverable.
  - [ ] No state shows a bare hyphen where `Unknown`, `None`, `Not applicable`, or an explicit error/empty treatment is required.
  - [ ] Status icons and labels match the shared status vocabulary.
- [ ] **Production/Gateways/Gateway detail → Details, Connection, UserAccess, ServiceAccounts, PoliciesAuditOnly, PoliciesEnforced, Loading, LoadError, Denied, NotFound**
  - [ ] Dates use the localized medium format; invalid dates show `Unknown`, never a raw API string.
  - [ ] Timestamps include time zones when time of day is shown.
  - [ ] Loading, error, denied, and not-found states use approved treatments and remain navigable.
  - [ ] Syntax highlighting is readable in both light and dark themes.
- [ ] **Production/Administration/Platform policies → all loaded, loading, error, not-found, and no-access stories**
  - [ ] State-specific actions are unavailable where authorization prevents them.
  - [ ] Invalid dates and empty values use the shared missing-value vocabulary.
- [ ] **Production/Dashboards**
  - [ ] **Provisioning → Default, Loading, PartialLoad, LoadError**
  - [ ] **Adoption → Default, UnavailableMetrics, Loading, LoadError**
  - [ ] **Platform inventory → Default, Last7Days, Loading, LoadError, PartialFailure**
  - [ ] **Operational, Reliability, Usage, and Cost → default, loading, partial-load, and error stories**
  - [ ] Success, warning, danger, informational, and neutral statuses use the approved icons and chart colors.
  - [ ] `Unavailable` maps to warning, `Pending` maps to info, and pod `Succeeded` maps to success.
  - [ ] Utilization levels use the saturated categorical fill and have a visible level label next to each donut.
  - [ ] Categorical chart series use saturated blue, purple, teal, or neutral colors; they do not use red, yellow, green, or pastel fills.
  - [ ] Summary rows use `Unknown` rather than a dash when the value is unavailable.
  - [ ] Chart legends, tooltips, and non-color text make status independently understandable.
- [ ] **Production/Docs → Home, Runbook, Install, and Refusal stories**
  - [ ] Article navigation uses breadcrumbs rather than a “back to docs” link.
  - [ ] Resource-limits status icons and labels match the shared status vocabulary.
  - [ ] Public signed-out and session-error states remain readable and navigable.

## Mockup stories

Review these under `http://127.0.0.1:6007`:

- [ ] **Mockups/Dashboards/Agent SDLC → Default, Loading, LoadError, Stale, EmptyEscalationLane**
- [ ] **Mockups/Dashboards/Adoption dashboard, Cost dashboard, My cost dashboard, Operational dashboard, Platform inventory, Provisioning, Reliability dashboard, and Usage dashboard → Default/Administrator, Loading, PartialLoad, LoadError**
- [ ] **Mockups/Glass/Delivery → InFlight and all other changed states**

Confirm:

- [ ] Status uses `HealthStatus` and PatternFly semantic tokens; there are no local hex status maps.
- [ ] Categorical chart series use saturated blue, purple, teal, or neutral colors; they do not use red, yellow, green, or pastel fills.
- [ ] In-flight work uses a spinner rather than `InProgressIcon`.
- [ ] Dashboard columns wrap or otherwise reflow without clipped content at narrow widths.
- [ ] Loading, partial-load, and error states are visible and distinguishable.

## Cross-cutting checks

Test representative production and mockup stories in light and dark themes, at approximately 1280px and 375px wide.

- [ ] Status is understandable without color alone.
- [ ] Text meets contrast requirements in both themes.
- [ ] Keyboard focus order and visible focus are logical.
- [ ] Screen-reader output identifies status once without duplicate labels.
- [ ] Pseudo-localized and RTL stories, where available, do not truncate or reverse semantic meaning.
- [ ] No changed story emits browser console errors.

## Review record

Record the following in the PR review:

- [ ] Storybook production server commit or branch reviewed.
- [ ] Story groups and stories actually reviewed.
- [ ] Browsers, themes, and viewport widths tested.
- [ ] Any blocking, major, or minor findings with story names and reproduction details.
- [ ] If no blocking or major finding exists, explicitly state that the human Storybook review passes.

## Completion

This checklist covers only the Storybook review. Do not remove
`agent/human-review-required` from issue 1353 or PR 1478 until this checklist
and `issue-1353-local-app-checklist.md` both pass.

