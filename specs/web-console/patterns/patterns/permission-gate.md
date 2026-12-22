---
id: permission-gate
title: Route Permission Gate
status: approved
story: Production/Shell/Permission gate
tags: [permissions, access, gate, empty-state]
components:
  - PermissionGate
  - SessionPermissionGate
  - PatternFly EmptyState
  - PatternFly Spinner
  - PatternFly PageSection
  - PatternFly Button
---

# Route Permission Gate

## When to use

Use when an entire route requires authentication or an administrative role
before any route content should load.

## When not to use

Use an inline info alert when only some controls or data are unavailable.

## HyperShell decision

Every gated route uses one shared gate component
(`web-console/architecture.spec.md` WEB-AUTH-05). The gate owns the states and
their presentation. The route supplies only its access rule, the name of the
protected area, its signed-out explanation, its no-role explanation, and an
optional next-action destination.

Every state except Allowed renders inside a filled `PageSection` as a full-size
`EmptyState` with an h1:

- **Checking:** a named spinner while the session, or the route's own access
  check, is resolving.
- **Access check failed:** the session request or the route's access check
  failed. A primary Try again action repeats the failed request.
- **Signed out:** authentication is enabled and the user is not signed in. A
  primary Log in action opens the BFF login and returns the user to the current
  path and query.
- **No role:** the user is signed in but does not meet the route's access rule.
  A lock icon, the route's explanation of who can use the area and how to get
  access, and an optional next-action link.
- **Allowed:** the route content.

The gate fails closed: it renders the route content only after the access
decision resolves to Allowed. Do not render partially authorized content behind
the gate.

## Content

Use this wording for the shared states. `{area}` is the route's area name, for
example `the Reliability dashboard` or `platform policies`.

| State | Wording |
|---|---|
| Checking (spinner accessible name) | Checking access to {area} |
| Access check failed | Title: `Couldn't check your access`. Body: `HyperShell couldn't confirm your access to {area}. Try again, or refresh the page if it keeps happening.` Action: `Try again` |
| Signed out | Title: `Log in to view {area}`. Body: the route's signed-out explanation. Action: `Log in` |
| No role | Title: `You don't have access to {area}`. Body: the route's no-role explanation, which names who can use the area and who can grant access. |

Use `Log in`, not `Sign in` (`foundations/voice-and-tone.md`).

## Canonical example

`Production/Shell/Permission gate`, with one story for each required state.

The shared gate is `PermissionGate` in
`components/web-console/app/features/shell/permission-gate.tsx`. It renders a
resolved access decision. Routes whose access rule the session's realm roles
answer use `SessionPermissionGate` in
`components/web-console/app/features/shell/session-permission-gate.tsx`, which
decides the state from the browser session. A route with its own access check,
such as the platform policy routes, combines the session decision with that
check and passes the result to `PermissionGate`.

## Required states

- Checking (session or access check loading).
- Allowed (authenticated and authorized, or no-auth development mode when the
  route's rule admits it).
- Signed out (authentication enabled, not signed in).
- No role (signed in without the required role).
- Access check failed (the session request or the access check failed).

## Accessibility

- Name the checking spinner with the area it checks.
- Use a page-level heading (h1) for every state except Allowed.
- Explain what the user can do next when an action exists.
- Give Try again, Log in, and the next-action link accessible names that match
  their visible text.

## Responsive behavior

- Center or fill the page without horizontal overflow.
- Keep the message and any next action within the viewport.

## Do

- Resolve authorization before fetching protected route data.
- Hide admin-only navigation when the user is unauthorized.
- Use the shared gate component, so every protected route has the same
  treatment.
- Show the Access check failed state when the session or access check errors.

## Don't

- Render protected content while authorization is pending or after the check
  failed.
- Expose role names as the only explanation.
- Use a generic error for an authorization decision.
- Offer Log in when authentication is disabled or the session store is
  unavailable.

## Exceptions

- `/dashboard/provisioning` and `/dashboard/inventory` redirect a signed-out
  user, or a user without the dashboard-operator role, to `/dashboard` instead
  of showing the Signed out or No role state. They still use the Checking and
  Access check failed states. Recorded in
  `web-console/provisioning-dashboard.spec.md` (FR-002a) and
  `platform/platform-inventory.spec.md` (PLAT-INV-06).

## Related

- `state-coverage`
- `empty-state`
- `error-recovery`
- `application-shell`
