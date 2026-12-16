# Issue 1353 human review checklist: local app

Review PR [#1478](https://github.com/openshift-online/hypershell/pull/1478) for issue [#1353](https://github.com/openshift-online/hypershell/issues/1353) against a running web console and API.

## Setup

- [ ] Check out `implementer/spec-1353-foundations-pattern-audit`.
- [ ] Install dependencies with `pnpm install --frozen-lockfile`.
- [ ] Start the API in no-auth development mode:

  ```sh
  cd components/api-server
  make run-no-auth
  ```

- [ ] Start the web console from the repository root:

  ```sh
  pnpm dev
  ```

- [ ] Open `http://127.0.0.1:5173`.
- [ ] Confirm the API and web console are both healthy before evaluating states.
- [ ] Populate or otherwise arrange representative gateway, service-account, repository, policy, and dashboard data where possible. Use the Storybook checklist for synthetic loading, error, denied, not-found, and partial-load states.

## Navigation and layout

- [ ] `/` has a single visible `h1`, a logical heading outline, and the approved gray section background.
- [ ] `/docs`, `/docs/cli/install-hsctl`, `/docs/refusals/resource-limits`, and a runbook use the breadcrumb navigation.
- [ ] `/docs/refusals/resource-limits` uses the shared status icons and labels.
- [ ] Navigation between `/`, dashboard, gateway, service-account, repository, and policy routes preserves the expected shell state.

## Homepage

- [ ] Gateway attention entries use the shared status vocabulary; unknown statuses are not success.
- [ ] A cluster that cannot be reached shows a warning `Unavailable` status exactly once.
- [ ] Retry actions, where offered, recover from a failed health request.
- [ ] No value uses a bare hyphen where `Unknown`, `None`, or `Not applicable` is required.

## Gateway pages

Routes: `/gateways` and `/gateways/:gatewayId`.

- [ ] Gateway list status icons and labels match the shared mapping.
- [ ] Gateway detail sections, including connection steps and policy/Cedar code, remain readable in light and dark themes.
- [ ] Dates show `Oct 5, 2026` in English; date-time values include a time zone.
- [ ] Invalid or missing dates show `Unknown`.
- [ ] Gateway metadata and service-account details use the approved missing-value vocabulary.
- [ ] Gateway metrics and dashboards use semantic chart colors, with unavailable as warning and pending as info.

## Service accounts and repositories

Routes: `/platform-service-accounts`, `/platform-service-accounts/:accountId`, `/repositories`, and `/repositories/:repositoryId`.

- [ ] Dates and date-time values follow the shared localized format.
- [ ] Missing, invalid, and non-applicable values use `Unknown`, `None`, or `Not applicable` as specified.
- [ ] Detail pages remain readable and navigable when optional data is absent.

## Platform policies

Routes: `/admin/platform-policies` and `/admin/platform-policies/:policyId`.

- [ ] List and detail statuses use the shared status vocabulary.
- [ ] Audit timestamps show time zones.
- [ ] Invalid dates show `Unknown` rather than the raw value.
- [ ] Cedar policy code is readable and uses the approved token colors in light and dark themes.

## Dashboards

Routes:

- `/dashboard`
- `/dashboard/provisioning`
- `/dashboard/inventory`
- `/dashboard/reliability`
- `/dashboard/usage`
- `/dashboard/adoption`
- `/dashboard/cost`

Check each route with representative data:

- [ ] Success, warning, danger, informational, and neutral statuses use the shared icons and chart colors.
- [ ] `Unavailable` is warning, `Pending` is info, and pod `Succeeded` is success.
- [ ] Utilization donuts use the saturated categorical fill and show a level label next to each donut, such as `High utilization: 63%`.
- [ ] Categorical chart series use saturated blue, purple, teal, or neutral colors; they do not use red, yellow, green, or pastel fills.
- [ ] Gateway, sandbox, node, pod, and provisioning buckets use the approved appearance mapping.
- [ ] Chart legends, tooltips, and surrounding text identify the status without relying on color alone.
- [ ] Unavailable summary values show `Unknown`, not `-`.

## Responsive and accessibility checks

Repeat the key routes at approximately 1280px and 375px wide.

- [ ] No content is clipped or creates unexpected horizontal scrolling.
- [ ] Tables, cards, charts, and dashboard columns reflow using approved responsive behavior.
- [ ] Keyboard navigation reaches all actionable controls with visible focus.
- [ ] Screen-reader output identifies status once and does not duplicate tooltip text.
- [ ] Light and dark themes both have readable text, icons, charts, and syntax highlighting.
- [ ] The browser console has no errors attributable to the changed UI.

## Review record

Record the following in the PR review:

- [ ] Commit or branch reviewed.
- [ ] API setup and data conditions used.
- [ ] Routes and route states actually reviewed.
- [ ] Browser, viewport widths, themes, and assistive technology tested.
- [ ] Any blocking, major, or minor findings with routes and reproduction details.
- [ ] If no blocking or major finding exists, explicitly state that the human local-app review passes.

## Completion

This checklist covers only the local-app review. Do not remove
`agent/human-review-required` from issue 1353 or PR 1478 until this checklist
and `issue-1353-storybook-checklist.md` both pass.

