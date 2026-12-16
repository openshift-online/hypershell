# Web UI changes

Rules and flows for browser code: the web console, the `packages/*-ui`
packages, Storybook stories and mockups.

## Mandatory UI change flow

For every new or changed HyperShell web-console UI, read and execute
`skills/web-console/ui-change-flow/SKILL.md`. Classify the change, make the
spec decision, determine every applicable check, and validate to completion
before reporting the UI work.

Human UI review, when triggered by the canonical flow, blocks automatic merge
eligibility but not automated code review.

## Mockups

Mockups are helpful, optional inputs and never required deliverables. Create a
repository mockup only when the task explicitly asks for one.

When asked to create or change a web-console mockup, read and execute
`skills/web-console/mockup-builder/SKILL.md` before writing any mockup code.
The approved patterns in `specs/web-console/patterns/` are the source of truth
for what a page includes; the skill's pattern step is mandatory.

A mockup is design intent, not a spec; production is never compared against it
by screenshot.

## Browser security rule

Never use React's raw-HTML prop, DOM HTML properties or methods, or equivalent
HTML-injection helpers in browser source, Storybook stories, or mockups. Render
React elements or use an approved parser that returns React elements. Run
`make check-forbidden-dom-injection` before handing off browser UI changes.

## UI conventions

- **PatternFly 6**: reuse PatternFly and canonical shared components; do not
  create duplicate UI components.
- **Narrow hexagonal UI boundary**: put application workflows and external
  effects behind application-owned ports; keep React, TanStack Query, Fastify,
  generated SDKs, and infrastructure outside.
- **Domain probes for UI observability**: publish typed workflow and
  dependency facts through a fan-out port; no raw console or direct telemetry
  calls in production browser/BFF code.
- The full UI standards are in [specs/standards/ui/](../../specs/standards/ui/).

## UI commands

```shell
pnpm --filter @openshift-online/hypershell-gateway-management-ui check  # Verify reusable gateway UI
pnpm --filter @openshift-online/hypershell-operational-dashboard-ui check  # Verify operational dashboard UI
make e2e-console                               # Playwright e2e of web console + OpenShell console (needs port 443 from make kind-up)
pnpm test:e2e:all                              # Bring up Kind with Jaeger and run all three browser e2e suites
```
