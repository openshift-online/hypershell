# Mockup conventions

> Staging material for the upcoming mockup-authoring skills. This is not part
> of the UI change flow or any Fullsend agent process. Moved from
> `skills/web-console/ui-change-flow/references/ui-conventions.md`.

These bullets applied only to the mockup workspace
(`specs/web-console/mockups/`). The product-wide conventions stay in
`ui-conventions.md`.

- New page mockups start with no page-specific CSS module. Admit CSS only for a
  spec-backed capability gap after component props, layouts, responsive props,
  and utilities are exhausted.
- Use the shared mockup shell and its PatternFly components for common page
  chrome. Duplicate the implementation into the mockup workspace only when
  production dependencies would make the mockup change automatically.
- Keep page-owned mockup content separate from shared shell chrome. Compose it
  inside the shared shell for `Mockups/...` design-review stories and render it
  without the shell for `Parity/...` implementation-comparison stories.
- Use the shared `HealthStatus` mockup component for recurring health and
  status treatments. Pass an explicit semantic appearance rather than
  choosing an icon in page-owned markup.
- Reuse shared mockup components for recurring actions such as
  `Provision gateway` instead of recreating their markup in each page.
