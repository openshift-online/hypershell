---
id: command-output
title: Command Output
status: approved
story: Production/Gateways/Gateway detail
tags: [command, cli, copy, code]
components:
  - PatternFly Modal
  - HyperShell CommandBlock
---

# Command Output

## When to use

Use when the UI gives the user a command to run outside the web console, such
as connecting to a gateway. This includes each copyable command in an
in-product documentation page or runbook article.

## When not to use

- Do not show a command when a safe in-product action can complete the task.
- Use ordinary code formatting for a static code example in prose that the user
  does not copy and run.
- Use `command-steps` when several commands must run in order.
- A single value that is not a command, such as a client ID, endpoint, or
  principal subject, is identifier copy, not command output. Use PatternFly
  `ClipboardCopy` in read-only mode (`content-and-data`). Give it a
  `copyAriaLabel` that names the value and its object, and a `textAriaLabel`
  that names the value and its object.

## HyperShell decision

`CommandBlock` (exported by `packages/gateway-management-ui`) is the only
component for a copyable command. Every surface uses it, directly or through a
thin wrapper that only adds a label (for example the docs `DocsCommand`).
PatternFly `ClipboardCopyButton`, `CodeBlock`, and `CodeBlockCode` are
implementation details of `CommandBlock`. A feature does not compose them into
its own command component.

Do not use PatternFly `ClipboardCopy` for a command. It cannot report the copy
failure and clipboard unavailable states that this pattern requires.

Keep the command read-only, copyable, and clearly scoped to the selected
object. Use a modal or a detail section, depending on whether the user needs
persistent context.

### Display and highlighting

- `CommandBlock` shows the command with shell syntax highlighting. Until the
  highlighting is ready, it shows the same command as plain text. The plain and
  highlighted forms contain the same characters and line breaks.
- The copy action copies exactly the command that is shown, with any edited
  value slots resolved.

### Copy result states

- **Copy success.** The copy action shows visible success feedback and a
  polite live region announces it. The success feedback clears by itself.
- **Copy failure.** When the clipboard write fails, an inline danger alert
  appears below the command and a live region announces it. The alert says that
  the copy failed and tells the user to select and copy the command manually or
  to try again. The command stays visible and selectable. The alert stays until
  the next copy attempt. A copy that does not succeed never shows success
  feedback.
- **Clipboard unavailable.** When the browser offers no clipboard API (for
  example, an insecure context), a copy attempt shows the same state as copy
  failure. There is no separate visible state.

Clipboard unavailable uses the copy failure state for three reasons. The user's
recovery is the same: copy the visible command manually. The browser does not
reliably tell apart a missing clipboard API from a refused write. And the
established one-time secret field (`SecretValueField`) and the gateway service
account setup commands already show one failure alert for both cases.

## Canonical example

`Production/Gateways/Gateway detail`. The Connection story shows the loaded
command blocks, long commands, and copy success. A story in the same title, in
which the clipboard write is refused, shows the copy failure state.

## Required states

- Loaded.
- Copy success.
- Copy failure.
- Clipboard unavailable (shown as copy failure).
- Long command or endpoint.

## Accessibility

- Expose the full command to assistive technology.
- Announce copy success or failure.
- Name the copy action, the command, and the object it applies to, for example
  the copy action of the fitting sandbox command for `payments-gateway`.
- Preserve line breaks needed to run the command.

## Responsive behavior

- Wrap long commands without changing their meaning.
- Keep copy action available.
- Avoid horizontal overflow in modal and detail contexts.

## Do

- Use the actual endpoint or deterministic realistic value.
- Explain where the user should run the command when it matters.
- Use `CommandBlock` for every copyable command.

## Don't

- Put a command in an image.
- Create a page-specific code component.
- Use PatternFly `ClipboardCopy` for a command.
- Show copy success before the clipboard write succeeds, or hide a copy
  failure.
- Copy a different value than the one displayed.

## Related

- `command-steps`
- `content-and-data`
- `detail-page`
- `collection-table`
