---
id: operation-result
title: Operation Result Notification
status: approved
story: Production/Gateways/Gateway list
tags: [success, toast, notification, result, asynchronous]
components:
  - PatternFly AlertGroup
  - PatternFly Alert
  - PatternFly AlertActionCloseButton
  - PatternFly Spinner
---

# Operation Result Notification

## When to use

Use for a completed non-destructive operation or accepted destructive operation
that leaves the user on a useful page.

Also use for the outcome of an asynchronous step that HyperShell completes in
the background after it accepted an operation, when the page shows the
resource that the step changes. An example is the default-workspace membership
that HyperShell adds after a gateway access grant or a gateway service account
creation (`web-console/gateway-access-management.spec.md`, WEB-ACC-05;
`web-console/gateway-list-detail.spec.md`, WEB-GLIS-18).

## When not to use

Use an inline alert for a load error or an operation that failed before changing
state. Use a result banner for partial bulk-operation outcomes. Use
`inline-status` for a stable resource status that stays meaningful after a
refresh, such as a lifecycle status.

## HyperShell decision

Successful rename and deletion results use a live toast alert group. The alert
names the affected object, closes manually, and times out automatically. The
underlying page remains visible.

### Asynchronous completion

When an accepted operation leaves a step that HyperShell completes in the
background, the page reports the outcome of that step once, with a transient
toast. It does not keep a persistent ready or failed confirmation in a table
row, because the resulting data (for example, a workspace name in a list)
already shows the completed state.

- While the step runs, the affected value shows a PatternFly `Spinner` with
  `isInline` next to it. The spinner has an accessible name that names the
  step. The operation has no measurable percentage, so do not use a progress
  bar.
- When the page observes the step complete, it shows a `success` toast that
  names the object and the result in past tense, without "successfully".
- When the page observes the step fail, it shows a `danger` toast that names
  the object, gives the specific reason, and says what happens next (for
  example, that HyperShell retries automatically).
- The page shows a toast only for a change that it observed during the current
  visit: its first read of a resource after it mounts or becomes active is a
  baseline. A refresh, a remount, or a return to the page does not replay an
  outcome, and a toast is never created for a change the page did not observe.
  A new in-progress state re-arms the toast for that resource.
- When a dialog that is still open already reports the outcome of the same
  step, the page does not also show a toast for it.
- The owning spec states the toast timeouts, which give the user enough time to
  read the reason.

## Canonical example

`Production/Gateways/Gateway list`

## Required states

- Result shown.
- Asynchronous step in progress (inline spinner).
- Asynchronous step failed (`danger` toast).
- Result dismissed manually.
- Result dismissed by timeout.
- Multiple simultaneous results.
- Result after navigation back to the collection.

## Accessibility

- Use a live region for the toast group.
- Provide a named close action.
- Give an inline spinner an accessible name, so the in-progress state does not
  depend on the animation alone.
- Keep the timeout long enough to read the result.
- Do not move focus to the toast.

## Responsive behavior

- Keep the toast within the viewport.
- Stack the title and close action when needed.

## Do

- Name the object that changed.
- Report a background step's outcome once, from an observed change.
- Distinguish accepted asynchronous cleanup from completed cleanup.
- Clear navigation state after dismissal.

## Don't

- Use a success toast for a failed or partial operation.
- Keep a persistent "added" or "completed" confirmation in a table row after an
  asynchronous step completes.
- Replay an outcome toast after a refresh or a return to the page.
- Leave stale success state in browser history.
- Block page interaction while showing the result.

## Related

- `error-recovery`
- `inline-status`
- `destructive-action`
- `url-state-persistence`

