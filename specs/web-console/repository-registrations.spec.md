# Repository Registrations Console Specification

**ID prefix:** WEB-REPO

**Date:** 2026-12-11
**Status:** Draft
**Applies to:** `components/web-console` (host routes, primary navigation, the repository registrations feature, API adapter, composition root, terminal command paths), `packages/gateway-management-ui` (shared resource table, status, and command components that this area reuses through the package's public exports)
**Parent:** `web-console/architecture.spec.md` -- console stack, routing, BFF, and SDK boundary
**Related:** `platform/data-model.spec.md` (PLAT-DATA-10 `Repository`, PLAT-DATA-38 verification states, PLAT-DATA-39 registration file, PLAT-DATA-40 pull request, PLAT-DATA-41 access, visible registrations, and challenge visibility, PLAT-DATA-43 verification request, PLAT-DATA-44 verification mode, PLAT-DATA-45 registration guidance); `platform/hsctl-repository-verification.spec.md` (CLI-RVER, the same guidance in `hsctl`); `web-console/platform-service-accounts.spec.md` (WEB-PSA-01 navigation precedent, WEB-PSA-06 collection states precedent); `web-console/platform-policy-admin.spec.md` (literal TSL search precedent); `web-console/gateway-list-detail.spec.md` (WEB-GLIS-01 primary navigation); `standards/ui/hexagonal-architecture.spec.md`, `standards/ui/domain-observability.spec.md`, `standards/ui/trust-performance.spec.md` (UIS-PERF-02), `standards/ui/content-localization.spec.md`, `standards/ui/accessibility.spec.md`, `standards/ui/patternfly.spec.md`; pattern library `specs/web-console/patterns/`
**Design reference:** none. No approved mockup exists for this area, so this specification is written from the work item text and the pattern library, and no mockup parity check applies. The story names below are the state vocabulary for this area.

- **Collection:** Default, Empty, Empty for a platform admin, Filtered empty, Loading, Load error, No access.
- **Detail:** Add the file, Add the file in observe, Change the file, Invalid file, No valid owner, Pull request open, Hidden, Not read yet, Repository problem, Disabled, Closed, Verified, Verification requested, Rate limited, Not checked yet, Last check failed, Forge credential rejected, Request not answered yet, Loading, Not found.

---

## Purpose

A `Repository` registration (PLAT-DATA-10) starts `Pending`. Only the repository
itself can verify it: a maintainer commits `.hypershell/registration.yaml` with this
instance, the recorded repository ID, and the challenge on the forge-reported default
branch (PLAT-DATA-38, PLAT-DATA-39). Every `CITrust` of an instance in the mode
`enforce` needs a `Verified` registration (PLAT-DATA-42). This specification defines
the web console area that shows registrations and guides a registration to
`Verified`: a primary navigation entry, a collection page, and a detail page with the
registration guidance of PLAT-DATA-45 and a request to verify now.

The area is a presentation and workflow layer over the `Repository` API. It adds no
authorization logic; the API server is authoritative. The API returns only the
registrations that are visible to the user: those that the user registered or owns,
and every registration for a platform admin (PLAT-DATA-41, "Visible registrations"). Registrations are created with
`hsctl apply` (CLI-RVER-01). The console does not create, change, or delete a
registration, and it makes no request to a forge: it builds the GitHub links from the
`Repository` representation (PLAT-DATA-45).

## Terminology

- **Registration** is the console name for a `Repository` record. The console SHALL
  use "repository" for the forge repository and "registration" for the record.
- **Registrant** is the user who created the registration (`registrant`).
- **Owner** is a user that the registration file lists (`owners`, PLAT-DATA-38).
- **Registration file** is `.hypershell/registration.yaml` (PLAT-DATA-39).
- **Verify now** is the verification request of PLAT-DATA-43.

## Data Sources

Every value, list, and count in this area comes from the `Repository` API (UIS-PERF-02).

| View element | Source | Page size |
| --- | --- | --- |
| Registration collection rows and total | `GET /api/hypershell/ext/repositories` (`page`, `size`, `search`, `orderBy`; `total`) | 20 by default; options 10, 20, 50, 100 |
| Registration detail, state, reason, mode, guidance inputs, pull request, last check (`last_checked_at`, `last_check_reason`, `last_check_message`), and the answer to a verification request (`verification_requested_at`, `verification_request_answered_at`) | `GET /api/hypershell/ext/repositories/{id}` | Not applicable |
| Owners | `owners` embedded in the detail response (at most 20, PLAT-DATA-39) | Not paged; bounded by the owner maximum |
| Verify now | `POST /api/hypershell/ext/repositories/{id}/verify` (`202`, `429` with `Retry-After`, `409`, `503`, `403`, `404`) | Not applicable |
| Navigation, access gate, the Empty state text, Verify now availability, and the owners fallback of PLAT-DATA-45 | Session realm roles (`gateway:creator`, `platform:admin`) and the session username | Not applicable |

## Requirements

### Requirement: WEB-REPO-01 -- Navigation Entry and Access Gate

The primary navigation SHALL show a Repositories entry to a signed-in user whose
session realm roles include `gateway:creator` or `platform:admin`, the roles that the
API requires to list and read registrations (PLAT-DATA-41). The entry SHALL appear
directly after the Platform service accounts entry and before Dashboard (WEB-GLIS-01,
WEB-PSA-01). It SHALL link to `/repositories` and SHALL be marked current on every
route under `/repositories`.

For a user with neither role, the entry SHALL be hidden, and a direct navigation to any
route under `/repositories` SHALL render the full-page access-denied state of the
permission gate pattern (`patterns/permission-gate.md`) in place of registration data.
The access-denied state SHALL explain who can see registrations, point to a platform
admin for help, and offer a link to the gateway list. While the session is loading, the
route SHALL show the permission gate's loading state. In no-auth development mode the
entry SHALL appear and the routes SHALL render, as for WEB-PSA-01.

Hiding the entry SHALL NOT be the authorization boundary: the console SHALL treat a
`403` as a denied operation (WEB-REPO-09).

#### Scenario: WEB-REPO-01.01 -- A gateway creator sees the entry

- GIVEN a signed-in user whose session roles include `gateway:creator`
- WHEN the console renders the primary navigation
- THEN a Repositories entry SHALL appear after Platform service accounts and before Dashboard
- AND opening `/repositories/{id}` SHALL mark that entry as current

#### Scenario: WEB-REPO-01.02 -- A user without either role is gated

- GIVEN a signed-in user whose session roles include neither `gateway:creator` nor `platform:admin`
- WHEN the console renders the primary navigation
- THEN the Repositories entry SHALL NOT appear
- AND a direct navigation to `/repositories` SHALL render the access-denied state with a link to the gateway list
- AND the console SHALL NOT request the registration list

---

### Requirement: WEB-REPO-02 -- Routes, Breadcrumbs, and URL State

The area SHALL have two routes, both in the shared browser and BFF route contract, so
that direct navigation and refresh work (`architecture.spec.md`, WEB-BFF-01):

| Route | Page |
| --- | --- |
| `/repositories` | Collection page (WEB-REPO-03) |
| `/repositories/:repositoryId` | Detail page (WEB-REPO-04 to WEB-REPO-07) |

The detail page SHALL show a breadcrumb with Repositories, which links to the collection
page, and the registration `name`. While the registration loads, or when it is not
found, the last breadcrumb item SHALL be a localized placeholder.

The collection page SHALL keep its table state in validated URL search parameters
(WEB-DATA-02, `patterns/url-state-persistence.md`):

| Parameter | Accepted values | Default |
| --- | --- | --- |
| `search` | Text of at most 50 characters | Empty |
| `state` | `Pending`, `Verified`, `Unverified`, `Superseded`, `Expired` | All states |
| `sort` | `name`, `created_at` | `created_at` |
| `order` | `asc`, `desc` | `desc` |
| `page` | Integer from 1 to 999999999 | `1` |
| `size` | `10`, `20`, `50`, `100` | `20` |

The console SHALL omit parameters that equal their default, and SHALL replace an invalid
value with the default. Typing in the search input SHALL replace the history entry
rather than add one per keystroke. A change to search or the state filter SHALL return
to page 1. No URL of the area SHALL contain a challenge.

#### Scenario: WEB-REPO-02.01 -- Invalid URL state falls back to defaults

- GIVEN a user opens `/repositories?state=Approved&size=7&sort=challenge`
- WHEN the collection page renders
- THEN it SHALL show all states, 20 rows per page, and the Created sort, descending
- AND the URL SHALL contain none of the invalid values

---

### Requirement: WEB-REPO-03 -- Collection Page

The collection page SHALL use the collection page layout (`patterns/collection-table.md`,
`foundations/page-layout.md`). Its intro text SHALL explain that a registration
connects a repository to HyperShell, that the repository proves control by committing a
registration file, and that registrations are created with `hsctl apply`. It SHALL also
say that the list shows the registrations that the user registered or owns, and that a
platform admin sees every registration (PLAT-DATA-41). The header
SHALL have a refresh control, with an accessible name that names the registrations, that
refetches the list.

The collection SHALL use the canonical shared resource table (compact variant) with
these columns, in this order:

| Column | Source | Missing value |
| --- | --- | --- |
| Name | `name`, as a link to the detail page | Not applicable (required) |
| Repository | `forge_full_name`; when it is empty, the path of `url` without the leading `/` | Not applicable |
| State | `verification_state`, through WEB-REPO-05 | Unknown status treatment |
| Reason | `verification_reason`, as its localized short label (WEB-REPO-05) | Unknown |
| Registrant | `registrant` | A localized "none" value, for a registration created before verification |
| Created | `created_at`, as a localized date | Unknown |

The table SHALL request one page of the list from the API, and SHALL render pagination
controls above and below the table with shared state. The rows and the total SHALL be
those of the API response, which has only the registrations visible to the user. The
console SHALL NOT hide, add, or count rows on the client.

**Search and filter.** The toolbar SHALL have, from start to end, a search input, a
state filter, and the top pagination control (`patterns/filter-toolbar.md`). The search
SHALL match the registration name or URL. The API adapter SHALL send it as the TSL
`search` `(name ilike '%<text>%' or url ilike '%<text>%')`, where `<text>` is the trimmed
input cut to 50 characters with `'` doubled and `\`, `%`, and `_` escaped with `\`, so
that the text is a literal (the gateways search of `platform-policy-admin.spec.md`). The
state filter SHALL be a single choice among all states and the five states of WEB-REPO-05,
sent as `verification_state = '<state>'`, joined to the search with `and`. The filter
matches the stored state (PLAT-DATA-38, "Searchable fields"): until the expiry sweep
stores `Expired`, the `Pending` filter can list a row whose State column shows `Expired`,
and the `Expired` filter does not list it yet. The console SHALL show the state of the
representation and SHALL NOT filter rows on the client. Search SHALL
coalesce input with a 300 millisecond debounce and SHALL cancel superseded requests.
Active filters SHALL show as removable chips with a control that clears all filters. No
search or sort SHALL name the `challenge` column (PLAT-DATA-41).

The Name and Created columns SHALL be sortable through `orderBy` (`name asc`, `name
desc`, `created_at asc`, `created_at desc`). The default sort SHALL be Created,
descending. The other columns SHALL NOT be sortable.

**States.** The page SHALL present these states (`foundations/state-coverage.md`,
`patterns/empty-state.md`, `patterns/error-recovery.md`), with the rules of WEB-PSA-06
for retained rows, focus after clearing filters, and a page after the last page:

| State | Condition | Presentation |
| --- | --- | --- |
| Loading | The first list request is in flight | A small empty state with a named spinner |
| Empty | The list is empty and no search or filter is active | A small empty state that says that a registration is created with `hsctl apply` and a `Repository` manifest. For a user without `platform:admin`, it SHALL say that the user has no registration that the user registered or owns, and that registrations of other users are not listed. For a `platform:admin`, and in no-auth development mode, it SHALL say that no repository is registered. |
| Filtered empty | The list is empty and a search or filter is active | A small empty state that says no registration matches, with a clear-all-filters action |
| Load error | The list request failed | An inline danger alert that says the registrations could not be loaded, with a retry action |
| Access denied | WEB-REPO-01 | The permission gate's access-denied state |

#### Scenario: WEB-REPO-03.01 -- The table shows the state of each registration

- GIVEN the `Pending` registration `app` for `acme/app` with `verification_reason` `RegistrationFileMissing`, and the `Verified` registration `tools` for `acme/tools`, both registered by user-a
- WHEN user-a, a gateway creator, opens the collection page
- THEN the row of `app` SHALL show the Pending state and the short label of `RegistrationFileMissing`
- AND the row of `tools` SHALL show the Verified state

#### Scenario: WEB-REPO-03.02 -- Search is a literal

- GIVEN the collection page is loaded
- WHEN the user types `my_app's%` in the search input
- THEN after the debounce the console SHALL issue one list request whose `search` is `(name ilike '%my\_app''s\%%' or url ilike '%my\_app''s\%%')`
- AND it SHALL NOT issue a request for each intermediate value

#### Scenario: WEB-REPO-03.03 -- A page after the last page and cleared filters

- GIVEN 25 registrations and the URL `/repositories?page=9`
- WHEN the collection page loads, and the API returns no rows for page 9
- THEN the page SHALL follow WEB-PSA-06: it SHALL replace the URL state with page 2, the last page that has rows, and SHALL NOT show the Empty state
- AND when the user clears all filters from the Filtered empty state, focus SHALL move to the search input, or to the page heading when the unfiltered result is the Empty state, as WEB-PSA-06 requires (resolved gap of the spec review of #1348, source `platform-service-accounts.spec.md`, WEB-PSA-06)

#### Scenario: WEB-REPO-03.04 -- A user sees only the user's own registrations

- GIVEN user-a registered the registration R1, and user-b is a gateway creator who registered no registration and owns none
- WHEN user-b opens the collection page, and the API returns no rows with `total` `0`
- THEN the page SHALL show the Empty state, which says that user-b has no registration that user-b registered or owns, and that registrations of other users are not listed
- AND the page SHALL NOT show R1
- AND when a platform admin opens the collection page, the table SHALL show R1, and an empty list SHALL give the Empty state that says no repository is registered (resolved gap of the spec review of #1420, source `patterns/empty-state.md`, "Explain why the state is empty when it is not obvious")

---

### Requirement: WEB-REPO-04 -- Detail Page

The detail page SHALL use the detail page layout (`patterns/detail-page.md`). The header
SHALL show the registration `name` as the page heading, its state through WEB-REPO-05,
and a refresh control that refetches the registration. The page SHALL have no tabs. It
SHALL show, in this order, the mode and state alert of WEB-REPO-06, a Verification
section (WEB-REPO-06, WEB-REPO-07), and a Details section.

The Details section SHALL be a description list with these items:

| Item | Source | Missing value |
| --- | --- | --- |
| Repository URL | `url`, as an external link that opens in a new tab | Not applicable |
| Forge repository | `forge_full_name` | Unknown, with the note that HyperShell has not read the repository yet |
| Default branch | `forge_default_branch` | Unknown |
| Provider | `provider` | Not applicable |
| Registrant | `registrant` | A localized "none" value |
| Owners | `owners`, one per line, in API order | A localized value that says the owners come from the registration file once it verifies |
| Created | `created_at`, as a localized date and time | Unknown |
| Verified | `verified_at`, as a localized date and time | A localized "never" value |
| Verified commit | The first 12 characters of `verified_commit_sha`, as selectable text with the full value as its accessible description | A localized "none" value |
| Import | Whether the registration imports (`import_allowed`), and from where: the verified commit, as before verification, or nothing (`import_source`) | Unknown |
| Expires | `pending_expires_at`, as a localized date and time, only for a `Pending` registration in the mode `enforce` | Not shown |
| Last verification request | `verification_requested_at`, as a localized date and time | A localized "none" value |
| Last check | `last_checked_at`, as a localized date and time, with the localized label of `last_check_reason` (WEB-REPO-05) | A localized value that says HyperShell has not checked the repository yet |

The external link SHALL have an accessible name that is its visible text, the `url`, which
names the repository, followed by the words that say it opens in a new tab, and SHALL use
`rel="noopener noreferrer"`. The console SHALL make
a link of `url` only when its scheme is `https`; otherwise it SHALL show it as text.

**Detail states.**

| State | Condition | Presentation |
| --- | --- | --- |
| Loading | The first detail request is in flight | The detail page loading state with a named spinner |
| Not found | `404` | A full-page empty state that says the registration does not exist, was deleted, or is not visible to the user, because only its registrant, its owners, and platform admins see it, with a link to the collection page. The text SHALL be the same for every `404` (PLAT-DATA-41). |
| Load error | Another failure | An inline danger alert with a retry action; the header stays visible |
| Access denied | `403`, or WEB-REPO-01 | The permission gate's access-denied state |

#### Scenario: WEB-REPO-04.01 -- A registration from before verification

- GIVEN the `Pending` registration R1 with an empty `registrant`, empty `owners`, and no forge identity
- WHEN a platform admin opens the detail page of R1
- THEN Registrant SHALL show the "none" value, Owners SHALL say that the owners come from the registration file, and Forge repository SHALL show Unknown
- AND no value SHALL be blank

#### Scenario: WEB-REPO-04.02 -- A registration of another user is not found

- GIVEN the `Pending` registration R1 of user-a
- WHEN user-b, a gateway creator who is not an owner of R1, opens `/repositories/{R1 id}`, and the API returns `404`
- THEN the page SHALL show the Not found state with a link to the collection page
- AND it SHALL show no registration data and no Verify now
- AND the text SHALL be the same as for an ID that names no registration

---

### Requirement: WEB-REPO-05 -- State and Reason Presentation

The console SHALL show `verification_state` with the shared production status component
(`foundations/status-vocabulary.md`, `foundations/icon-status-tokens.md`), as an icon
with adjacent visible text, mapped in one place:

| `verification_state` | Appearance |
| --- | --- |
| `Pending` | `pending` |
| `Verified` | `success` |
| `Unverified` | `warning` |
| `Superseded` | `inactive` |
| `Expired` | `inactive` |
| Any other value | `unknown`, with the raw value as text |

No state SHALL use the `danger` appearance, in either verification mode, because a
state that is not `Verified` is a step of the registration and not a failure of the
console.

The console SHALL show `verification_reason` as a localized short label in the table,
and as a localized short label and a one-sentence explanation in the detail page. It
SHALL have a label and an explanation for each reason of PLAT-DATA-38 ("Verification
fields"). An unknown reason SHALL show the raw value as text, with an explanation that
the console does not know the reason. The explanation of `RepositoryNotPublic` SHALL say
that the repository is not public or cannot be read anonymously.

The console SHALL also have a localized short label and a one-sentence explanation for
each `last_check_reason` of PLAT-DATA-38: `Observed` (HyperShell read the repository),
`ForgeUnavailable` (HyperShell could not read the repository from the forge), and `ForgeCredentialRejected` (the forge rejected the HyperShell forge
credential, HyperShell could not read the repository without it, and a platform
operator needs to replace the credential). An unknown `last_check_reason` SHALL show the
raw value as text, with the explanation that the console does not know the outcome, and
SHALL NOT be shown as a successful check. The mapping SHALL be in the same place as the
mapping of `verification_reason`.

#### Scenario: WEB-REPO-05.01 -- An unknown state is not shown as healthy

- GIVEN a registration whose `verification_state` is `Paused` and whose `verification_reason` is `SomethingNew`
- WHEN the detail page renders
- THEN the state SHALL use the unknown appearance with the text `Paused`
- AND the reason SHALL show `SomethingNew` with the explanation that the console does not know the reason

---

### Requirement: WEB-REPO-06 -- Verification Guidance

The Verification section SHALL show the registration guidance of PLAT-DATA-45 for the
registration. The console SHALL choose the guidance kind, build the file content, the
entry, the commit message, the new-file link, and the edit link with one application
function that implements PLAT-DATA-45 and has no React dependency. It SHALL take the
signed-in username for PLAT-DATA-45 ("Owners of the entry") from the session; in no-auth
development mode, which has no username, an entry that needs it SHALL get the guidance
kind Hidden.

**Mode and state alert.** Above the section the page SHALL show one inline alert
(PatternFly `Alert`, `isInline`):

- in the mode `observe`, for a registration that is not `Verified`: an `info` alert that
  says verification is not enforced on this instance, and lists each value of
  `enforce_would_block` as its localized meaning (for example that `enforce` would stop
  the import and refuse the CI trusts of this registration). It SHALL NOT use the
  `warning` or `danger` variant;
- in the mode `enforce`, for a `Pending` or `Unverified` registration: a `warning` alert
  that says what the state blocks (PLAT-DATA-45, "Mode"), with `pending_expires_at` for a
  `Pending` registration;
- for a `Superseded` or `Expired` registration in either mode: an `info` alert with the
  Closed explanation of PLAT-DATA-45;
- for a `Verified` registration: no alert.

**Last check.** At the top of the Verification section, for every guidance kind other
than Disabled and Closed, the section SHALL show the last check of PLAT-DATA-45 ("Last
check") as an inline status (`patterns/inline-status.md`):

| Condition | Presentation |
| --- | --- |
| `last_checked_at` is `null` | `pending` appearance, with text that HyperShell has not checked the repository yet |
| `last_check_reason` is `Observed` | Text with the localized time of `last_checked_at`, with no status icon |
| `last_check_reason` is `ForgeUnavailable` or `ForgeCredentialRejected` | `warning` appearance, with the label and the explanation of `last_check_reason` (WEB-REPO-05), the localized time of `last_checked_at`, `last_check_message` as text, text that says when HyperShell checks again (a verification request, the hourly re-check, or the end of a forge rate-limit wait), and text that the state and the reason above come from the last check that read the repository |
| Any other `last_check_reason` | `unknown` appearance, with the raw value as text and the localized time of `last_checked_at` |

A failed check SHALL use the `warning` appearance in both verification modes, and never
the `danger` appearance, because it is a fault of the read and not a state of the
registration (PLAT-DATA-45, "Last check"). It SHALL NOT replace the mode and state alert
above, and SHALL NOT change the guidance kind or the section content below. The console
SHALL render `last_check_message` only as React text.

**Section content by guidance kind.**

| Guidance kind (PLAT-DATA-45) | Content |
| --- | --- |
| Add the file | Ordered steps: (1) the file content in the shared read-only command block, with a copy action; (2) a link button that opens the new-file link in a new tab; (3) Verify now (WEB-REPO-07). The owners note of PLAT-DATA-45. For `AwaitingProof`, a collapsed expandable section for a repository that already has the file, with the entry in a command block with a copy action and a link that opens the edit link in a new tab. |
| Change the file | The reason explanation and the edit text of PLAT-DATA-45 ("Edit link"); the entry in the shared read-only command block, with a copy action; a link button that opens the edit link in a new tab; Verify now. For `InvalidRegistrationFile`, a collapsed expandable section with the file content as an example of a valid file. The owners note. |
| Hidden | Text that says only the registrant and the owners see the file content. No content and no link. Verify now when WEB-REPO-07 allows it. |
| Not read yet | Text that HyperShell has not read the repository yet, and Verify now. |
| Repository problem | The next step of PLAT-DATA-45 ("Next steps"). For `RepositoryUrlNotCanonical` with a `forge_full_name`, the current URL as an external link. Verify now. No file content and no GitHub link. |
| Disabled | Text that verification is disabled on this instance. No Verify now. |
| Closed | No content other than the alert above. No Verify now. |
| Verified | Text that the repository verified the registration, with the owners and the verified commit. No file content and no Verify now. |

The file content and the entry SHALL be shown as their exact lines (WEB-REPO-10), and
each copy action SHALL copy exactly the shown text.

**Pull request.** When `pull_request` is not `null`, the section SHALL show, above the
steps, an inline status (`patterns/inline-status.md`) that pull request `number` is open,
with an external link to `pull_request.url` that opens in a new tab, the `title` and the
`author` as text nodes, and the text that merging it into the default branch verifies the
registration at the next check. The console SHALL render `title` and `author` only as
React text, never as markup or Markdown, and SHALL build no link from them. When
`pull_request` is `null` or absent, the section SHALL show no pull request and no
placeholder.

#### Scenario: WEB-REPO-06.01 -- The registrant gets the file and the link

- GIVEN the registration R1 of PLAT-DATA-45.01 on an instance in the mode `enforce`
- WHEN user-a opens the detail page of R1
- THEN a `warning` alert SHALL say what the Pending state blocks, with the expiry time
- AND the command block SHALL show the file content of PLAT-DATA-45.01, and its copy action SHALL copy those exact bytes
- AND a link button SHALL open the new-file link of PLAT-DATA-45.01 in a new tab
- AND a collapsed section SHALL hold the entry and the edit link

#### Scenario: WEB-REPO-06.02 -- Observe is advisory

- GIVEN the registration R1 of PLAT-DATA-45.05 on an instance in the mode `observe`
- WHEN its registrant opens the detail page
- THEN an `info` alert SHALL say that verification is not enforced on this instance and that `enforce` would block the import and the CI trusts of R1
- AND the page SHALL show no `warning` or `danger` alert and no danger status

#### Scenario: WEB-REPO-06.03 -- A pull request title is text

- GIVEN the registration R1 of PLAT-DATA-45.06
- WHEN its registrant opens the detail page
- THEN the section SHALL say that pull request 42 is open, with a link to `https://github.com/acme/app/pull/42`
- AND the title SHALL appear as the literal text `Add <b>file</b>`, and the page SHALL contain no `b` element from it

#### Scenario: WEB-REPO-06.04 -- Another user sees no file

- GIVEN the registration R1 of PLAT-DATA-45.03
- WHEN a platform admin who is not the registrant opens the detail page
- THEN the section SHALL say that only the registrant and the owners see the file content
- AND the page SHALL show no command block and no GitHub link other than the Repository URL
- AND it SHALL show Verify now (WEB-REPO-07)

#### Scenario: WEB-REPO-06.05 -- A failed check is shown above the unchanged guidance

- GIVEN the registration R1 of PLAT-DATA-45.09 on an instance in the mode `observe`
- WHEN user-a opens the detail page of R1
- THEN the Verification section SHALL start with a `warning` inline status that says HyperShell could not read the repository at the time of `last_checked_at`, that the forge rejected the HyperShell forge credential and a platform operator needs to replace it, and shows `last_check_message` as text
- AND it SHALL say that the state and the reason come from the last check that read the repository
- AND the mode and state alert SHALL still be the `info` alert of `observe`, the page SHALL show no `danger` alert or status, and the section SHALL still show the Add the file guidance
- AND the Details section SHALL show Last check with the time of `last_checked_at`
- AND for the registration R2 with `last_checked_at` `null`, the section SHALL say that HyperShell has not checked the repository yet

---

### Requirement: WEB-REPO-07 -- Verify Now

The Verification section SHALL show a Verify now button for a `Pending` or `Unverified`
registration whose `instance_url` is not empty, when the signed-in user is the
`registrant`, is in `owners`, or has the `platform:admin` role (PLAT-DATA-41), or the
console runs in no-auth development mode. This includes the guidance kinds Hidden (for a
`platform:admin`) and Repository problem, so that a user can check again after the
repository became public. For any other user or state the button SHALL NOT be shown. Next to the
button the section SHALL say that, without a request, verification can take up to one
hour after the file is committed.

Selecting the button SHALL send the verification request (PLAT-DATA-43). While the
request is in flight the button SHALL show its loading state and SHALL NOT accept another
selection. The console SHALL handle the response as follows:

| Response | Result |
| --- | --- |
| `202 Accepted` | A success message in a live region that says the verification was requested and that the result appears on this page within seconds. The console SHALL refetch the registration every 5 seconds for at most 60 seconds, and SHALL stop earlier when the request is answered: `verification_request_answered_at` is not earlier than the `verification_requested_at` of the `202` response (PLAT-DATA-43). The button SHALL be disabled for 60 seconds. |
| `429 Too Many Requests` | The button SHALL be disabled for the number of seconds of the `Retry-After` header, or 60 seconds when the header is absent or not a non-negative integer. |
| `409 Conflict` (`repository_registration_closed`) | A message that the registration can no longer verify; the console SHALL refetch the registration. |
| `503 Service Unavailable` (`repository_verification_unavailable`) | A message that verification is disabled on this instance; the console SHALL refetch the registration. |
| `403 Forbidden` | A denied message that names who may request a verification. |
| Any other failure, including a `409` or `503` with another API error code | A danger message that the request failed, with the button enabled again for a retry. |

**Answer.** When the refetch finds the request answered, a live region SHALL announce
the outcome once: that the registration is verified, that the check read the repository
and the registration is not verified yet (with the label of `verification_reason`), or
that HyperShell could not read the repository (with the label of `last_check_reason`).
The section SHALL show the outcome through the last check above and the guidance. When
the refetch ends after 60 seconds and the request is still unanswered, the section
SHALL say that HyperShell has not answered the request yet and that the page shows the
result when it arrives; the detail query keeps its freshness rules (WEB-REPO-08). After
any answer, also a failed check, Verify now SHALL be available again when the 60-second
limit ends, as after every accepted request.

While the button is disabled after a `202` or a `429`, the section SHALL show when the
next check is possible, as whole seconds that count down, and the button SHALL be
focusable with that text as its accessible description. A live region SHALL announce the
wait when it starts and when the button is available again, and SHALL NOT announce each
second.

#### Scenario: WEB-REPO-07.01 -- A verification request refreshes the page

- GIVEN the `Pending` registration R1 of user-a, whose repository now has a matching entry
- WHEN user-a selects Verify now and the API returns `202 Accepted`
- THEN a live region SHALL say that the verification was requested
- AND the console SHALL refetch R1 every 5 seconds until R1 is `Verified`, and then stop
- AND the page SHALL show the Verified guidance kind and no Verify now

#### Scenario: WEB-REPO-07.02 -- A rate-limited request shows the wait

- GIVEN the `Unverified` registration R1, and an accepted verification request 20 seconds ago
- WHEN an owner of R1 selects Verify now and the API returns `429` with `Retry-After` `40`
- THEN the button SHALL be disabled, and the section SHALL say that the next check is possible in 40 seconds, counting down
- AND after 40 seconds the button SHALL be enabled again, and a live region SHALL say so

#### Scenario: WEB-REPO-07.03 -- Verify now is not offered to other users

- GIVEN the `Pending` registration R1 of user-a
- WHEN user-b, a `gateway:creator`, opens its detail page, and a `platform:admin` opens it
- THEN user-b SHALL see the Not found state (WEB-REPO-04.02) and no Verify now button
- AND the `platform:admin` SHALL see the Verify now button

#### Scenario: WEB-REPO-07.04 -- A 503 that is not the API server's refusal

- GIVEN the `Pending` registration R1 of user-a
- WHEN user-a selects Verify now and the BFF returns `503` with the code `session_store_unavailable`
- THEN the section SHALL show the danger message that the request failed
- AND it SHALL NOT say that verification is disabled on this instance
- AND the Verify now button SHALL be enabled again for a retry

#### Scenario: WEB-REPO-07.05 -- A request whose check fails is answered on the page

- GIVEN the `Pending` registration R1 of user-a with `verification_reason` `RegistrationFileMissing`, and the forge cannot be read for R1
- WHEN user-a selects Verify now, the API returns `202 Accepted` with `verification_requested_at` 20:53:27Z, and a refetch returns R1 with `verification_request_answered_at` 20:53:29Z and `last_check_reason` `ForgeUnavailable`
- THEN the console SHALL stop the refetch
- AND a live region SHALL announce once that HyperShell could not read the repository
- AND the section SHALL show the `warning` inline status of the failed check with the time 20:53:29Z, and the reason `RegistrationFileMissing` as the reason of the last check that read the repository
- AND Verify now SHALL be enabled again 60 seconds after the request

#### Scenario: WEB-REPO-07.06 -- A request that is not answered within a minute

- GIVEN the `Pending` registration R1 of user-a
- WHEN user-a selects Verify now, the API returns `202 Accepted`, and no refetch in 60 seconds returns R1 with the request answered
- THEN the console SHALL stop the refetch after 60 seconds
- AND the section SHALL say that HyperShell has not answered the request yet
- AND Verify now SHALL be enabled again

---

### Requirement: WEB-REPO-08 -- Server-State Freshness

The area SHALL load server state through the console's shared TanStack Query client,
with query keys that include the registration ID and every request parameter, and with
request cancellation through abort signals.

- The list query SHALL keep the previous rows while a new page, sort, search, or filter
  loads.
- The detail query SHALL have a 5-second stale time and SHALL refetch when the window
  gains focus.
- An accepted verification request SHALL invalidate the detail query and the list query,
  and SHALL start the refetch of WEB-REPO-07. Navigating away SHALL stop that refetch.
- A refresh control SHALL refetch only the queries of its own region.
- A failed query SHALL be retried at most once, and SHALL NOT be retried after `403` or
  `404`.
- The verification request SHALL NOT be retried automatically.

#### Scenario: WEB-REPO-08.01 -- Leaving the page stops the refetch

- GIVEN the console refetches R1 after an accepted verification request
- WHEN the user navigates to the collection page after 10 seconds
- THEN the console SHALL send no further detail request for R1 from that refetch

---

### Requirement: WEB-REPO-09 -- Hexagonal Boundary, Probes, Shared Components, and Security

The area's workflows SHALL be application-owned operations on an application port
named in domain language: `listRepositoryRegistrations`, `getRepositoryRegistration`,
and `requestRepositoryVerification`. The guidance function of WEB-REPO-06 SHALL be part
of the application core. React, TanStack Query, routing, the generated SDK, and the BFF
SHALL stay outside the application core (`standards/ui/hexagonal-architecture.spec.md`).

The host API adapter SHALL map the `Repository` endpoints to domain types, including
every field that PLAT-DATA-45 uses, `pull_request` with `number`, `url`, `title`, and
`author`, `last_checked_at`, `last_check_reason`, `last_check_message`, and
`verification_request_answered_at`. It SHALL map transport errors to typed operation errors: `403` to denied, `404`
to not found, `409` to conflicted with the API error code, `429` to rate limited with the
`Retry-After` seconds, and `503` to unavailable with the API error code.

Every operation SHALL run through the shared use-case executor, so that each invocation
publishes exactly one started fact and one terminal fact, and each API attempt publishes
its dependency facts, through the fan-out probe port
(`standards/ui/domain-observability.spec.md`). A `429` SHALL give a terminal fact that is
not `succeeded` and that carries the typed refusal `rate_limited`. New action values
SHALL be added to the action catalog and kept in agreement with the probe schema. No
probe, log, error, URL, browser storage entry, or query key SHALL contain a challenge,
the file content, the entry, the new-file link, a pull request title, or a pull request
author. No `console.*` call or vendor telemetry SHALL appear in production code.

The area SHALL reuse existing components in this order: canonical HyperShell
components, then PatternFly 6 components. It SHALL reuse the shared resource table, the
shared status component, and the shared read-only command block with its copy behavior
(`patterns/command-output.md`). When the area needs a shared component that
`packages/gateway-management-ui` does not export, the package SHALL export it rather than
the host copy it (WEB-PKG-04). Every external link SHALL open in a new tab with
`rel="noopener noreferrer"`. The area SHALL NOT use raw HTML injection (`make
check-forbidden-dom-injection`).

The web console's bounded terminal command paths SHALL include `verify repository`
(CLI-RVER-02, WEB-TERM-13).

#### Scenario: WEB-REPO-09.01 -- A rate-limited request publishes one terminal fact without secrets

- WHEN the verification request runs and the API returns `429` with `Retry-After` `40`
- THEN exactly one started fact and one terminal fact with the refusal `rate_limited` SHALL be published
- AND the adapter SHALL return a typed rate-limited error with 40 seconds
- AND no published fact SHALL contain the challenge

---

### Requirement: WEB-REPO-10 -- Localization, Accessibility, and Responsive Behavior

All user-visible text in the area, including the navigation entry, titles, intro text,
column headers, filter labels, state and reason labels and explanations, guidance text,
alerts, button labels, and empty, loading, and error states, SHALL be React Intl message
descriptors extracted into the web-console locale catalog
(`standards/ui/content-localization.spec.md`). Registration names, repository names, and
usernames SHALL be passed to messages as values. The file content, the entry, the commit
message, and the links are data of PLAT-DATA-45 and SHALL NOT be localized.

The area SHALL meet the accessibility baseline (`standards/ui/accessibility.spec.md`):

- The command blocks SHALL expose their full text to assistive technology and keep its
  line breaks. Each copy action SHALL have an accessible name that names what it copies
  (the file content or the entry), and copy success or failure SHALL be announced.
- Each link that opens in a new tab SHALL say so in its accessible name.
- The accessible name of each link SHALL start with its visible text (WCAG 2.5.3, label
  in name). A link whose visible text is a URL, such as the pull request link, SHALL use
  that URL as the start of its accessible name.
- A state SHALL never be shown by color or icon alone.
- The ordered steps of the guidance SHALL be an ordered list.
- The expandable sections SHALL be operable with the keyboard and SHALL expose their
  expanded state.

At narrow widths the steps, the command blocks, and the buttons SHALL stack. A command
block SHALL NOT insert characters or wrap a line in a way that changes the copied text;
when a line is wider than the block, the block SHALL scroll horizontally and its scroll
region SHALL be reachable with the keyboard.

#### Scenario: WEB-REPO-10.01 -- The file content is copied unchanged at a narrow width

- GIVEN the detail page of R1 of PLAT-DATA-45.01 at a viewport width of 320 CSS pixels
- WHEN the user copies the file content
- THEN the clipboard SHALL hold the exact file content of PLAT-DATA-45.01
- AND a live region SHALL announce that the file content was copied

---

### Requirement: WEB-REPO-11 -- Verification

The area SHALL have component and use-case tests, run against fake adapters, for:

- the navigation entry and the access gate for `gateway:creator`, `platform:admin`, a
  user with neither role, and no-auth development mode;
- the collection table, the state and reason mapping (including unknown values), the
  literal search, the state filter, sort, URL state with invalid values, and the empty,
  filtered empty, loading, and error states, including the Empty state of a user who
  sees no registration and of a platform admin (WEB-REPO-03.04);
- the guidance function against every shared golden case of PLAT-DATA-45 ("Golden
  cases"), byte for byte;
- the detail page for each guidance kind, in `observe` and in `enforce`, with and without
  `challenge`, and with and without `pull_request`, including a title with markup;
- the detail states (loading, not found, load error, access denied), including the Not
  found state for a registration of another user (WEB-REPO-04.02);
- each response row of Verify now, the countdown, the refetch and its stop conditions,
  the announced answer (verified, not verified, failed check), the unanswered request,
  and the availability of the button by user and state;
- the last check for each row of WEB-REPO-06 ("Last check"), in `observe` and in
  `enforce`, including an unknown `last_check_reason` and a `last_check_message` with
  markup, which SHALL appear as text; and
- probe emission, including the `429` refusal, and the absence of the challenge from
  probes, URLs, and query keys.

The host API adapter SHALL have contract tests for every endpoint, field, and error code
in this specification, and SHALL show that the longest search gives a request URL shorter
than 2 KiB (UIS-PERF-02 rule 1).

The collection page and the detail page SHALL have production Storybook stories for the
states named in the design reference, and SHALL pass the web-console checks, including
accessibility and `make check-forbidden-dom-injection`. The collection page SHALL have a
high-volume test with a fixture of 500 registrations that asserts one list request with
`size=20` on cold load, at most 20 rows transferred, and a longest request URL shorter
than 2 KiB.

#### Scenario: WEB-REPO-11.01 -- The collection page stays bounded with 500 registrations

- GIVEN 500 registrations
- WHEN the collection page cold-loads with the default page size
- THEN the console SHALL issue one list request with `size=20`
- AND it SHALL transfer at most 20 registrations
