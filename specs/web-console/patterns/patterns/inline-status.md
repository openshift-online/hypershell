---
id: inline-status
title: Inline Resource Status
status: approved
story: Production/Gateways/Gateway list
tags: [status, inline, icons, progress]
components:
  - PatternFly Icon
  - PatternFly Spinner
  - GatewayStatus
---

# Inline Resource Status

## When to use

Use for status inside a table row, detail header, list item, or compact summary.

## When not to use

Use `status-summary` for aggregate condition and `status-chart` for
distribution across many resources. Use `operation-result` (Asynchronous
completion) for the progress and outcome of a background step of an accepted
operation, such as a default-workspace membership: an inline spinner while the
step runs and a toast for its outcome, not a persistent row status.

## HyperShell decision

Use the compact inline pattern: semantic icon or inline progress indicator
followed by visible plain text, with no label or chip container.

The shared bounded mapping recognizes:

- success: active, available, healthy, ready, running, succeeded;
- warning: degraded, warning;
- inactive: disabled, expired, revoked;
- pending: pending;
- progress: provisioning, reconciling, revoking, deleting, updating;
- danger: error, failed;
- unknown: every other value.

A resource whose status word means something other than the shared meaning
passes an appearance override for that one word to the shared status
component, and its owning spec records the override. It keeps the shared
mapping for every other word. For example, a platform service account
`degraded` means a change is still being applied, so it overrides that word to
progress (`web-console/platform-service-accounts.spec.md`, WEB-PSA-07).
When the resource labels a word outside its own status set as Unknown, it
also overrides that word to unknown, so the icon agrees with the label.

A value that classifies a resource, such as a policy mode or a finding outcome,
is not a lifecycle status and does not use this pattern. The owning spec
records how it is shown.

## Canonical example

`Production/Gateways/Gateway list`

## Required states

- Success.
- Warning.
- Danger.
- Pending.
- Progress.
- Inactive.
- Unknown.

## Accessibility

- Keep icon and visible text together.
- Hide the icon from assistive technology when the adjacent text carries the
  same meaning.
- Never use color alone.

## Responsive behavior

- Keep icon and label together.
- Do not replace the label with an icon at narrow widths.

## Do

- Use the shared status component and bounded status mapping.
- Respect an explicit caller label when it is more specific.
- Show `Attention required` for unhealthy values without a better label.

## Don't

- Create a route-local status mapper, or re-map words the shared mapping
  already covers.
- Show an unrecognized value as healthy.
- Add a chip or custom colored dot around the inline treatment.

## Related

- `status-vocabulary`
- `status-summary`
- `status-chart`
- `operation-result`

