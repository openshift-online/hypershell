---
id: voice-and-tone
title: Voice, Tone, and Grammar
status: approved
tags: [content, voice, tone, grammar, copy, localization]
---

# Voice, Tone, and Grammar

## When to use

Use this foundation in every UI-bearing change that adds or changes visible
text: labels, headings, buttons, helper text, tooltips, alerts, toasts, modals,
empty states, errors, and accessible names. It applies to production packages,
Storybook stories, and mockups, including copy that agents write.

## HyperShell decision

HyperShell follows [PatternFly content design](https://www.patternfly.org/content-design/overview)
for all web-console copy. PatternFly is the Red Hat UX writing standard and is
authoritative unless this document records an addition or override.

This document records only:

- a quick reference of the PatternFly rules that console copy most often
  misses, so agents can apply them without leaving the repository;
- HyperShell additions, where PatternFly has no opinion;
- HyperShell overrides, where a repository rule wins over PatternFly.

When PatternFly and this document disagree, this document wins. When neither
covers a case, follow PatternFly's
[best practices](https://www.patternfly.org/content-design/best-practices) and
record the decision here.

Product words belong in `terminology`. Dates, values, and missing data belong
in `content-and-data`. Status labels belong in `status-vocabulary`.

## PatternFly baseline

Read the linked PatternFly page for full guidance. The rules below are a
checklist, not a replacement.

### Voice and point of view

Sources: [Brand voice and tone](https://www.patternfly.org/content-design/brand-voice-and-tone),
[Sentence structure](https://www.patternfly.org/content-design/grammar/sentence-structure)

- Sound friendly, approachable, collaborative, and inventive: clear and
  concise, direct, inclusive, and confident without being clever.
- Address the reader as `you` and `your`. Avoid third person.
- Use `I` only when the user agrees to something, for example a checkbox
  label `I understand that this action can't be undone`.
- Use active voice. Use passive voice when the actor is unknown or
  irrelevant, or to avoid blaming the user: `The password is incorrect`, not
  `You entered the wrong password`.
- Lead with the benefit: `To view logs, open the Events tab`.
- Say what the user can do, not what is blocked: `To access this gateway, ask
  a gateway owner for a role`.
- Cut extra words: `Notify your administrator`, not `Make the decision to send
  a notification to your administrator`.
- Never belittle the user or make jokes at their expense.

### Tone by context

Voice stays constant. Tone shifts with the user's situation.

| Context | Tone | Example |
| --- | --- | --- |
| Getting started and empty states | Welcoming, supportive, no exclamation marks | `Provision your first gateway` |
| Informational | Neutral, informative | `Changes apply to new sessions only.` |
| Success | Confirmatory and brief, never `successfully` | `Gateway payments-gateway deleted` |
| Warning | Cautious, specific about the risk | `This gateway has active sessions.` |
| Error and failure | Professional, calm, actionable | See Errors below |
| Destructive confirmation | Serious, explicit about permanence | `Permanently delete payments-gateway?` |

### Grammar and mechanics

Sources: [Capitalization](https://www.patternfly.org/content-design/grammar/capitalization),
[Punctuation](https://www.patternfly.org/content-design/grammar/punctuation),
[Numerics](https://www.patternfly.org/content-design/grammar/numerics),
[Units and symbols](https://www.patternfly.org/content-design/grammar/units-and-symbols),
[Truncation](https://www.patternfly.org/content-design/grammar/truncation)

- Use sentence case for navigation, page titles, headings, tabs, buttons,
  column headings, and labels.
- Preserve the exact case of user-created resource names and API kinds, for
  example `ManagedCluster`. In body text, wrap API kinds in code formatting.
- No end punctuation on headings, titles, buttons, or labels. A confirmation
  title may end in a question mark.
- End complete sentences with a period. Leave fragments, such as toast titles,
  without one.
- Use the Oxford comma. Write `and`, not `&`.
- Use exclamation marks rarely, and only on short phrases.
- Don't end text with an ellipsis. See Ellipsis in the HyperShell overrides.
- Refer to UI labels in bold, not quotation marks: `Click **Provision
  gateway**`.
- Keep list items parallel: same part of speech, same structure.
- Use numerals: `3 gateways`, not `three gateways`.
- Spell out time units: `6 minutes`. Use symbols such as `ms`, `s`, `min`, and
  `hr` only where space is tight. Never abbreviate days, weeks, months, or
  years.
- Put a space between a number and its unit, except `%`. Don't mix units in a
  range.
- Use binary units for storage: `KiB`, `MiB`, `GiB`.
- Relative time: `Just now` under 1 minute, then round: `4 minutes ago`,
  `2 hours ago`, `3 days ago`.
- Truncate with the PatternFly `Truncate` component. Leave at least 4
  characters, give access to the full value, and never truncate column
  headings or navigation items.

### UI verbs and words

Source: [Terminology](https://www.patternfly.org/content-design/grammar/terminology)

| Use | For | Not |
| --- | --- | --- |
| Click | Buttons, links, radio buttons | Select |
| Select | Items in a list, menu, or group | Choose, click |
| Create | A brand-new object | Add, New |
| Add | An existing item into a container | Create |
| Delete | Permanent, destructive removal | Remove, erase |
| Remove | Taking an item out of a container without destroying it | Delete |
| Edit | Changing an existing object | Modify, change |
| Close | Dismissing a window or dialog with nothing to undo | Cancel |
| Cancel | Abandoning an in-progress action | Close |
| View | Opening a detail page or data | Show |
| Show and hide | Toggling visibility in place | View, expand |
| Copy | Copying a value to the clipboard | Duplicate |
| Log in (verb), login (adjective) | `Log in to the console`, `login page` | Log into, sign in |
| Set up (verb), setup (noun) | `Set up access`, `Complete setup` | |
| OK | Acknowledgment button | Okay, Ok |
| Use | Everywhere | Utilize, leverage |
| for example, in other words, and more | Prose | e.g., i.e., etc. |

- Never write `please`.
- Use the conscious-language terms from the
  [Red Hat supplementary style guide](https://redhat-documentation.github.io/supplementary-style-guide/):
  `allowlist` and `blocklist`; `primary` and `secondary`, or `source` and
  `replica`.

### Component copy

| Component | Rules | Source |
| --- | --- | --- |
| Button | Verb or verb phrase, 1 to 3 words, no articles (`Add source`), no punctuation, understandable out of context. Never `Submit`; name the outcome (`Create service account`). | [Button](https://www.patternfly.org/components/button/design-guidelines) |
| Modal | Title states the purpose, usually as a question, with consequence words such as `permanently`. Body is 3 lines or fewer. The confirming button reuses the title's verb: `Permanently delete database?` with `Delete` and `Cancel`. | [Modal](https://www.patternfly.org/components/modal/design-guidelines) |
| Alert and toast | Toasts use fragments that name the object type and name: `Gateway payments-gateway deleted`, not `Your gateway has been successfully deleted.` Inline errors say what happened and what to do. Order multiple errors by severity. Toast links say where they go. | [Alert](https://www.patternfly.org/components/alert/design-guidelines) |
| Empty state | Heading says what to do, not what is missing: `Provision a gateway`, not `You haven't provisioned any gateways`. Body explains why it's empty and the next step. Primary action is specific: `Provision gateway`, not `OK`. | [Empty state](https://www.patternfly.org/components/empty-state/design-guidelines) |
| Form | Labels under 5 words and unique. Placeholders show format: `Example, payments-gateway`. Critical format rules go in helper text because placeholders disappear. Empty required field error: `Required`. Other errors name the fix: `Name must be 63 characters or fewer`. | [Form](https://www.patternfly.org/components/forms/form/design-guidelines) |
| Tooltip | Icon tooltips are 1 to 2 words from the standard set: `Settings`, `Delete`, `Copy`, `Edit`, `Download`, `More options`. No critical information. Use a popover, not a tooltip, on help icons. | [Tooltips](https://www.patternfly.org/content-design/writing-guides/tooltips) |

### Errors

Source: [Error messages](https://www.patternfly.org/content-design/writing-guides/error-messages)

- Structure: what happened, why, and how to fix it. `Gateway not deleted. The
  cluster didn't respond. Try again, or check the cluster status.`
- Always give a next step. Never leave the user stuck.
- Don't blame the user. Prefer `Credentials weren't provided` over `You didn't
  provide credentials`.
- Don't lead with error codes, stack traces, or backend detail. Avoid both
  `An error occurred` and over-explaining internals.

### Accessibility and localization

Source: [Accessibility and localization](https://www.patternfly.org/content-design/accessibility-and-localization)

- Use plain language and short sentences.
- Never identify UI by color or position alone: `Click **Delete**`, not `Click
  the red button`.
- Link and button text must make sense out of context. Never `Click here` or
  `Learn more` alone; write `Learn more about gateway roles`.
- Accessible names start with the visible label and don't repeat the role:
  `Search`, not `Search button`.
- No all caps for emphasis. No leetspeak such as `a11y` or `k8s` in UI text.
- Avoid idioms, regional metaphors, slang, and wordplay. They don't translate.
- Don't give software human traits: `HyperShell checks the cluster`, not
  `HyperShell knows when the cluster is down`.
- Avoid vague words such as `stuff`, `things`, or `kind of`.
- Expect translated text to run up to 50% longer or shorter. Don't design
  layouts that only fit English.

## HyperShell additions and overrides

Each rule below is either an override (the repository rule wins over
PatternFly) or an addition (PatternFly has no opinion).

### Contractions (addition)

PatternFly recommends common contractions. HyperShell uses them in all UI copy.

- Use: `can't`, `couldn't`, `don't`, `doesn't`, `isn't`, `aren't`, `won't`,
  `wasn't`, `weren't`, `didn't`, `haven't`, `hasn't`, `shouldn't`,
  `wouldn't`, `it's`, `you're`, `you'll`, `you've`, `that's`, `there's`.
- Write `couldn't`, not `could not`, in titles, body text, and values:
  `Couldn't load gateways`, `Metric couldn't be determined`.
- Don't use contractions that are hard to read or translate: `'d`, `could've`,
  `should've`, `would've`, `ain't`, or noun contractions such as `the
  gateway's ready` (where `'s` means `is`).
- For emphasis in a destructive warning, you may spell out the negative:
  `This action cannot be undone.` Use this sparingly and consistently within
  a flow.

Red Hat product documentation avoids contractions. That rule applies to
documentation in `docs/`, not to UI copy.

### Dashes and special characters (override)

PatternFly uses em dashes for emphasis and en dashes for ranges. The
repository rejects em dashes (U+2014) in all text files and uses ASCII
hyphens.

- Don't use em dashes. Split the sentence, or use a colon or parentheses.
- Write ranges with `to`: `10 to 75 seconds`, `1 to 3 words`. Don't use an en
  dash.
- Use hyphens for compound modifiers: `up-to-date status`, `read-only field`.

### Ellipsis (override)

HyperShell doesn't end UI text with an ellipsis anywhere. This rule wins over
any PatternFly guidance or example that uses a trailing ellipsis, for example
on a menu item that opens a dialog, a placeholder, or progress text.

- Menu items and buttons that open a dialog: `Switch to Enforced`, not `Switch
  to Enforced...`. The dialog itself asks for confirmation.
- Placeholders: `Find people`, not `Find people...`.
- Loading and progress text: `Loading gateways`, not `Loading gateways...`.
  The spinner already shows activity.
- This rule covers the three-dot ellipsis (`...`) and the single ellipsis
  character (U+2026). It doesn't cover truncation, which uses the PatternFly
  `Truncate` component.

### First person and the product (addition)

- Don't refer to HyperShell or the team as `we` or `us`. Name the product, or
  use passive voice: `HyperShell couldn't reach the cluster`, `The gateway
  couldn't be reached`.
- Name the product only when it helps the user understand which system acted.
  Prefer the object the user cares about: the gateway or the cluster.

### People and roles (addition)

The word `user` is also a gateway role label (`Owner`, `Admin`, `User`), so
generic `users` reads like the role.

- Address the reader as `you`.
- Refer to other people by their role when the role matters: `Ask a gateway
  owner to grant you access`.
- When the role doesn't matter, say `people` or `members`, not `users`.
- Write role labels exactly as the role picker shows them, `Owner`, `Admin`,
  and `User`, in pickers, table cells, and badges. In sentences, write them
  lowercase with their scope: `gateway owner`, `gateway admin`, `gateway user`.
- Write `platform administrator` in full for the platform-level role. Don't
  write `platform admin`, `system admin`, `sysadmin`, `superuser`, or
  `HyperShell administrator`.
- Don't invent a role name for a narrower platform role. Name
  `platform-policy:admin` by its role ID, or describe it as platform
  administrator access: `Ask a platform administrator for the
  platform-policy:admin role`. Don't write `platform policy administrator`.
- Use `service account` for non-human identities. Don't call them users.
- Standard metric names are exempt from the `people` and `members` rule. Keep
  `Active users`, `Daily active users`, `Weekly active users`, and `Monthly
  active users` as metric labels. In prose around them, follow the rules
  above.

### Errors from APIs and infrastructure (addition)

This extends the PatternFly error structure for the `error-recovery` pattern.

- Write the alert title as the user-facing outcome. For a failed action on
  one object, name the object and the result: `Gateway not deleted`. For
  other failures, start with `Couldn't` and the action: `Couldn't load
  gateways`. Don't write `Gateways could not be loaded` or `Could not load
  gateways`.
- Don't use a generic message such as `An unexpected error occurred`. Name
  what failed and give a next step: `Couldn't load cost metrics. Refresh the
  page, or try again later.`
- Put raw API messages, request IDs, and status codes in an expandable details
  area, never in the title.
- For partial failure, state the count and what is incomplete: `2 of 5
  gateways weren't deleted`.
- For permission errors, say which role is needed and who can grant it:
  `Ask a gateway owner to make you a gateway admin`.
- Write the next step as an instruction, not an obligation: `Log in to run
  this step`, not `You must log in to run this step`.

### Destructive actions (addition)

This extends the `destructive-action` pattern.

- Title: `Permanently delete <object-name>?` for irreversible deletes, or
  `Delete <object-name>?` when the object can be recovered.
- Body: name what else is lost (sessions, credentials, access) in 3 lines or
  fewer.
- Confirming button: the title's verb only, `Delete` or `Revoke`, without
  the object name. Safe action: `Cancel`.
- Success toast: `<Object type> <object-name> deleted`, for example `Gateway
  payments-gateway deleted`.

### Success toasts (addition)

- A success toast is a fragment that names the object type and the object
  name, then the result: `Gateway payments-gateway deleted`, `Platform service
  account payments-ci created`, `Platform service account payments-ci
  updated`.
- Use the object type that the page shows for the object, in sentence case.
- Don't show the name alone (`payments-ci deleted`) or the type alone
  (`Gateway deleted`) when the name is known.

### Loading and progress (addition)

- Loading text names the object: `Loading gateways`, not `Loading`. Don't
  end it with an ellipsis (see Ellipsis); the spinner already shows activity.
- Long-running operations use present progressive and name the object:
  `Provisioning payments-gateway`.

## Canonical components

- PatternFly `Content`, `Title`, `Button`, `Alert`, `AlertGroup`, `Modal`,
  `EmptyState`, `FormGroup`, `FormHelperText`, `HelperText`, `Tooltip`,
  `Popover`, and `Truncate`.
- Message catalogs: `packages/gateway-management-ui/src/messages.ts` and the
  equivalent catalog in each UI package.

## Accessibility

- Apply the Accessibility and localization rules above to visible text and to
  accessible names, descriptions, and live-region announcements.
- Accessible names must match or begin with the visible text.
- Announced status changes use the same wording as the visible alert or toast.

## Do

- Start from the PatternFly rule, then check this document for an override.
- Write every new string in the package message catalog with a `description`
  that tells translators where it appears.
- Reuse existing strings for the same action and object across states.
- Read new copy aloud. If it sounds stiff, use contractions and shorter
  sentences.

## Don't

- Use `please`, `successfully`, `Submit`, `Click here`, `e.g.`, `i.e.`, or
  `etc.`
- Use em dashes, en dashes, `&`, or `+` for `and` in UI copy.
- End UI text with an ellipsis.
- Blame the user in errors, or show raw backend errors as the main message.
- Use `we` for the product or team.
- Use `users` for people when it could be confused with the `User` role.
- Restate PatternFly guidance here instead of linking to it, except in the
  quick-reference checklist.

## Related

- `terminology`
- `content-and-data`
- `status-vocabulary`
- `state-coverage`
- `error-recovery`
- `destructive-action`
- `empty-state`
- `form-section`
