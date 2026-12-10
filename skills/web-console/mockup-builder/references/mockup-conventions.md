# Mockup conventions

Conventions for the mockup workspace (`specs/web-console/mockups/`). Also
apply the product-wide conventions in
`skills/web-console/ui-change-flow/references/ui-conventions.md`.

- New page mockups start with no page-specific CSS module. Admit CSS only for a
  spec-backed capability gap after component props, layouts, responsive props,
  and utilities are exhausted.
- Mockups are self-contained. Never import from `components/` or `packages/`,
  and never let production code import a mockup. Copy what you need into the
  mockup workspace.
- Use the shared mockup shell (`shell/mockup-template.tsx`) for app chrome:
  masthead, navigation, breadcrumbs, and page header.
- Shared mockup components in `common/` are conveniences, not constraints. Use
  one when it saves work and fits the design; otherwise build the page from
  PatternFly directly. For example, `HealthStatus` gives the standard status
  icon and label treatment.
