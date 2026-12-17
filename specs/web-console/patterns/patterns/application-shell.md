---
id: application-shell
title: Application Shell
status: approved
story: HyperShell/Shell
tags: [shell, navigation, masthead, breadcrumb, sidebar]
components:
  - PatternFly Page
  - PatternFly Masthead
  - PatternFly PageSidebar
  - PatternFly Breadcrumb
  - PatternFly SkipToContent
---

# Application Shell

## When to use

Use for every authenticated web-console route.

## When not to use

Standalone login, print output, and embedded external consoles do not use this
shell.

## HyperShell decision

The shell owns the skip link, masthead, managed sidebar, route breadcrumbs, and
main content container. Pages own only their page header and body regions.

- The sidebar shows, in this order: Overview, Gateways, Platform service
  accounts, Repositories, Dashboard, and Documentation, then an Administration
  group with Platform policies. Platform service accounts and Repositories
  appear only for gateway creators and platform administrators
  (`web-console/platform-service-accounts.spec.md` WEB-PSA-01,
  `web-console/repository-registrations.spec.md` WEB-REPO-01). The
  Administration group appears only for platform policy administrators
  (`web-console/platform-policy-admin.spec.md` WEB-PADM-01). The other entries
  are always shown (`web-console/gateway-list-detail.spec.md` WEB-GLIS-01).
- The masthead toolbar shows the color-scheme toggle, the hsctl terminal
  trigger (`web-console/hsctl-browser-terminal.spec.md` WEB-TERM-01), and the
  user menu for a signed-in user. A signed-out reader of a public route sees a
  Log in action in place of the user menu
  (`web-console/user-documentation.spec.md` WEB-UDOC-03).
- Detail and sub-routes receive a breadcrumb whose first item links to the
  parent collection: gateway detail and gateway provisioning, platform policy
  detail, new, and edit, platform service account detail, and repository
  detail. The current item is the resource name, or a placeholder while the
  resource loads, when it is not found, or when it fails to load.
- The main container has the stable `main-content` id used by the skip link.

## Canonical example

`HyperShell/Shell`

## Required states

- Authenticated, with every role-conditioned entry.
- Authenticated without the roles that show role-conditioned entries.
- Signed out on a public route, with the Log in action.
- Route heading focus after navigation.
- Narrow viewport with managed sidebar.
- Loading, not found, and unavailable resource name for a detail breadcrumb.

## Accessibility

- Keep the skip link as the first meaningful shell control.
- Focus the route heading after navigation.
- Name the sidebar, breadcrumb, navigation toggle, color-scheme toggle,
  terminal trigger, and user menu.
- Do not duplicate global navigation inside a page surface.

## Responsive behavior

- Use PatternFly's managed sidebar at narrow widths.
- Keep masthead controls within the masthead toolbar.

## Do

- Keep breadcrumbs in the shell rather than each page.
- Derive active navigation from the current route.
- Use route-owned providers for domain navigation and operations.

## Don't

- Add a page-level secondary global navigation.
- Recreate the masthead, user menu, or sidebar in a page component.
- Show a navigation entry for a destination that production does not have.
- Remove the skip link or main content id.

## Related

- `page-layout`
- `detail-page`
- `dashboard-page`

