---
id: content-and-data
title: Content and Data Presentation
status: approved
tags: [content, data, dates, fixtures]
---

# Content and Data Presentation

## When to use

Use for visible values, dates, counts, identifiers, endpoints, commands, empty
copy, and fixture data.

## HyperShell decision

### Dates and times

- Format every date and time through `Intl` in the localization layer, so the
  pseudo-locale, right-to-left locales, and translated month names work. Do not
  build a date string by hand or hard-code an English pattern.
- Use `dateStyle: "medium"` for a date-only value. `day: "numeric"` with
  `month: "short"` and `year: "numeric"` is the same format. In English this is
  `Oct 5, 2026`.
- With a time of day, combine the localized medium date with localized time
  and show the time zone, for example `Oct 5, 2026, 9:35 PM UTC`. A time of
  day without its time zone is ambiguous. Use the explicit components
  `month: "short"`, `day: "numeric"`, `year: "numeric"`, `hour: "numeric"`,
  `minute: "2-digit"`, and `timeZoneName: "short"`; `Intl` does not accept
  `timeZoneName` together with `dateStyle` or `timeStyle`.
- Show a time of day to the minute. Add seconds only when the owning spec
  records that users must tell apart values within the same minute, and gives
  the reason. Use the shared formatter with seconds, which adds
  `second: "2-digit"` to the same components and keeps the time zone, for
  example `Oct 5, 2026, 9:35:25 PM UTC`. The gateway Created value
  (WEB-GLIS-02) uses it.
- An invalid or unparsable date is an unknown value. Show `Unknown`, never the
  raw API string.

### Missing and empty values

Use the value that says why there is nothing to show:

| Situation | Value |
|---|---|
| The value could exist but is missing, unread, invalid, or not recognized. | `Unknown` |
| The resource or its state cannot have this value. | `Not applicable` |
| A collection or list is empty. | `None` |
| The number zero is the real value. | `0` |
| A whole metric, widget, or data source is unavailable. | The `metric-unavailable` treatment (for example `DashboardMetricUnavailable`) with its reason. |
| A field is hidden because of authorization. | `Not available`, only where the owning spec records that meaning. |

- `Unavailable` is not a field value. Use the `metric-unavailable` treatment
  for a whole metric or source.
- A bare hyphen is not a value. Keep a hyphen only when it is literal content,
  such as an identifier, a command, or a range.
- An owning spec that needs a different word, for example `Not set` for an
  optional setting nobody entered, records it as a named value with its
  meaning.

#### How this relates to PatternFly

PatternFly's
[terminology list](https://www.patternfly.org/content-design/grammar/terminology/)
uses `N/A` for data that is not applicable, and `--` for data that exists but
cannot be shown right now, such as after a permission error or a failed fetch.
HyperShell uses the same split of meanings, with different words on purpose:

| PatternFly | HyperShell | Why |
|---|---|---|
| `N/A` | `Not applicable` | The full words are clear to every reader, screen readers say them correctly, and translators don't have to guess what an abbreviation means. Never write `N/A` or `NA` as a value. |
| `--` | `Unknown`, or the `metric-unavailable` treatment for a whole metric or source | A bare hyphen is read out badly or skipped by screen readers and gives no reason. |

### Data

- Use realistic deterministic data in stories and tests.
- Explain what a count or summary includes when access, filters, or time ranges
  affect it.

## Canonical components

- PatternFly `Content`, `DescriptionList`, `Table`, `ClipboardCopy`, and
  `Truncate` as appropriate.

## Required states

Define the empty, unknown, not-applicable, long-value, invalid-date, and
unavailable-value treatment from the table above. For commands and endpoints,
define copy behavior and failure behavior.

## Accessibility

- Associate long identifiers with an accessible full value when truncated.
- Avoid relying only on color to distinguish data categories.
- Use labels for units and time ranges.

## Do

- Use believable names, counts, dates, endpoints, and status values.
- Keep precision appropriate to the user decision.
- Explain counts that respect authorization or filters.

## Don't

- Use lorem ipsum, `foo`, `bar`, or unrealistic production names.
- Hide missing data as an empty string or a bare hyphen.
- Show the raw API string for a date that does not parse.
- Show a time of day without its time zone.
- Introduce a new date format for one page. Use the shared formatters,
  including the shared formatter with seconds.

## Related

- `terminology`
- `state-coverage`
- `command-output`
- `metric-unavailable`

