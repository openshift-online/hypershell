---
id: detail-tab-section
title: Detail Tab Section
status: approved
story: Production/Gateways/Gateway detail
tags: [tabs, section, collection, detail]
components:
  - PatternFly Tabs
  - PatternFly Title
  - ResourceTable
  - ResourceRefreshButton
---

# Detail Tab Section

## When to use

Use for a major section inside a resource detail page, especially a collection
related to the parent resource.

## When not to use

Use `detail-page` for the overall page and `collection-table` for a top-level
collection.

## HyperShell decision

A tab section begins with a section heading, concise description, and refresh
action. Permission notices, operation errors, load errors, and loading state
appear before the collection. The collection uses the shared `ResourceTable`.

Tabs mount only while active, preserving query behavior and transient state.
The active tab is represented in the URL.

Tab content starts one PatternFly medium spacer (`--pf-t--global--spacer--md`,
the same value as the default gutter) below the bottom border of the tab bar.
This is the top spacing of a PatternFly padded tab content body. Apply it once,
to the tab panel, on every tab and in every state: loaded, loading, empty, and
error. The first element of the panel, whether a section heading, an alert, a
toolbar, or a spinner, never touches the tab bar border. The panel adds no
inline padding, so the tab content stays aligned with the start edge of the tab
bar and the page header. Every detail page with tabs uses this same spacing.

## Canonical example

`Production/Gateways/Gateway detail`

## Required states

- Active tab.
- Inactive tab.
- Loading.
- Loaded.
- Permission limited.
- Action error.
- Load error with retry.
- Empty and filtered-empty collection.

## Accessibility

- Use PatternFly tab semantics and an accessible tab list label.
- Keep the section heading associated with its content.
- Return focus appropriately after closing a dialog opened from the section.
- Preserve collection control labels.

## Responsive behavior

- Wrap or scroll tabs according to PatternFly.
- Stack section heading, refresh, notices, and table.
- Keep the same space below the tab bar at every width.

## Do

- Query only when the tab is active.
- Keep parent-resource context in the section heading and actions.
- Use shared collection components.

## Don't

- Mount and query every tab simultaneously.
- Start tab content directly against the tab bar border, or space each tab's
  first element separately instead of the tab panel.
- Duplicate page-level headings inside each tab.
- Replace only the table on error while hiding the section controls.

## Related

- `detail-page`
- `collection-table`
- `filter-toolbar`

