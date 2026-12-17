---
id: filter-toolbar
title: Filter and Bulk Action Toolbar
status: approved
story: Mockups/Gateways/Gateway list
tags: [toolbar, filters, search, bulk-actions]
components:
  - PatternFly Toolbar
  - PatternFly SearchInput
  - PatternFly MenuToggle
  - PatternFly Button
---

# Filter and Bulk Action Toolbar

## When to use

Use above a collection when users need to search, filter, compare, select, or
perform bulk operations.

## When not to use

- Use a page-level action area when there is no collection filtering.
- Use dashboard filters when the intent is to scope widgets rather than table
  rows.

## HyperShell decision

Use one PatternFly toolbar above the collection. Keep search, filters, result
count, and bulk controls in consistent groups.

Bulk controls are of two kinds:

- **Selection controls** (the header bulk-select control and the row
  checkboxes) stay visible whenever the collection shows selectable rows,
  including before anything is selected, so users can start a selection.
- **Bulk actions** (for example bulk Delete) and the clear-selection action
  appear only while at least one item is selected. They clearly identify the
  affected objects. With no selection, the toolbar shows no bulk action, not
  even a disabled one.

## Canonical example

`Mockups/Gateways/Gateway list`

## Required states

- No selection: selection controls visible, no bulk actions.
- Selection active: selected count and bulk actions visible.
- Bulk confirmation.
- Bulk partial failure.
- Filtered empty result.
- Filter error where filter state cannot be resolved.

## Accessibility

- Name every filter and action control.
- Announce selection count and affected result count.
- Keep focus on the control that opened a filter or bulk menu after it closes.
- Provide a clear way to clear filters and selections.

## Responsive behavior

- Collapse secondary filters and actions into approved menus.
- Keep search visible when it is the primary way to find resources.
- Keep the selected count and the primary bulk action available while a
  selection exists.

## Do

- Preserve filters while pagination changes.
- Show the active filter count or visible filter chips.
- While a selection exists, disable a bulk action that is unavailable for that
  selection or while a bulk operation is in flight, and give the reason.

## Don't

- Show bulk actions, enabled or disabled, before anything is selected.
- Hide the selection controls until something is selected.
- Use different filter terminology than the owning data model.
- Hide the selected count during a bulk operation.

## Related

- `collection-table`
- `destructive-action`
- `error-recovery`

