# Repository Registrations Console Specification

**ID prefix:** WEB-REPO

**Date:** 2026-12-15
**Status:** Draft
**Applies to:** `components/web-console` (host routes, primary navigation, the repository registrations feature, API adapter, composition root, terminal command paths), `packages/gateway-management-ui` (shared resource table, status, and command components that this area reuses through the package's public exports)
**Parent:** `web-console/architecture.spec.md` -- console stack, routing, BFF, and SDK boundary
**Related:** `platform/data-model.spec.md` (PLAT-DATA-10 `Repository` and its create, PLAT-DATA-37 create checks, PLAT-DATA-38 verification states and the pending limit, PLAT-DATA-39 registration file, PLAT-DATA-40 pull request, PLAT-DATA-41 access, visible registrations, and challenge visibility, PLAT-DATA-43 verification request, PLAT-DATA-44 verification mode, PLAT-DATA-45 registration guidance, PLAT-DATA-46 delete and imported resources); `platform/platform-service-accounts.spec.md` (PLAT-PSA-27, the import status format: "Reporting", "Import errors", and "Status format"); `platform/hsctl-extension-commands.spec.md` (CLI-EXT-03, the same import status in `hsctl get repository`); `platform/hsctl-repository-verification.spec.md` (CLI-RVER, the same guidance in `hsctl`, and `hsctl register repository`, CLI-RVER-06); `web-console/platform-service-accounts.spec.md` (WEB-PSA-01 navigation precedent, WEB-PSA-05 toolbar create action precedent, WEB-PSA-06 collection states precedent, WEB-PSA-08 disabled action precedent, WEB-PSA-09 create modal precedent, WEB-PSA-15 delete result precedent, WEB-PSA-23 focus after a delete precedent); `web-console/architecture.spec.md` (WEB-UIEX-03 gateway delete precedent, WEB-UIEX-10 repository source links); `web-console/platform-policy-admin.spec.md` (literal TSL search precedent); `web-console/gateway-list-detail.spec.md` (WEB-GLIS-01 primary navigation, WEB-GLIS-20 danger confirmation); `standards/ui/hexagonal-architecture.spec.md`, `standards/ui/domain-observability.spec.md`, `standards/ui/trust-performance.spec.md` (UIS-PERF-02), `standards/ui/content-localization.spec.md`, `standards/ui/accessibility.spec.md`, `standards/ui/patternfly.spec.md`; pattern library `specs/web-console/patterns/`
**Design reference:** none. No approved mockup exists for this area, so this specification is written from the work item text and the pattern library, and no mockup parity check applies. The story names below are the state vocabulary for this area.

- **Collection:** Default, Empty, Empty for a platform admin, Filtered empty, Loading, Load error, No access, Import problems.
- **Register:** Form, Validation error, Submitting, Not public, URL not canonical, Host not supported, Already verified, Already verified (not visible), Pending limit, Forge unavailable, Denied, Request failed, No response, Success.
- **Detail:** Add the file, Add the file manually, Add the file in observe, Change the file, Invalid file, No valid owner, Pull request open, Hidden, Not read yet, Repository problem, Disabled, Closed, Verified, Verification requested, Rate limited, Not checked yet, Last check failed, Forge credential rejected, Request not answered yet, Loading, Not found, Import no problems, Import not allowed, Import refusal, Import several problems, Import error, Import unknown line, Import long detail, Import unknown.
- **Delete:** Allowed, Not allowed, No imported resources, Imported resources, Imported resources without a source file, Linked CI trusts in observe, Linked CI trusts in enforce, Refused before confirm, Impact unknown, Impact loading, Impact load error, Deleting, In use, Denied, Already deleted, Incomplete, Request failed, No response, Deleted.

---

## Purpose

A `Repository` registration (PLAT-DATA-10) starts `Pending`. Only the repository
itself can verify it: a maintainer commits `.hypershell/registration.yaml` with this
instance, the recorded repository ID, and the challenge on the forge-reported default
branch (PLAT-DATA-38, PLAT-DATA-39). Every `CITrust` of an instance in the mode
`enforce` needs a `Verified` registration (PLAT-DATA-42). This specification defines
the web console area that shows registrations and guides a registration to
`Verified`: a primary navigation entry, a collection page, and a detail page with the
registration guidance of PLAT-DATA-45 and a request to verify now. It also lets a
user who may delete a registration delete it, after a confirmation that states what
the delete removes (WEB-REPO-14 to WEB-REPO-16): a wrong URL, a repository that moved
or was deleted, an expired or test registration, or an abusive registration that a
platform admin removes. A `Pending` registration keeps no other user from registering
the repository (PLAT-DATA-10), but its registrant can withdraw it.

The import of a registration can be refused or fail: a declared account breaks a
rule, a call of the import fails, or the import cannot read or render the content of
the repository (PLAT-PSA-27). The API carries these problems in the read-only
`status` of the registration, which `hsctl get repository` also shows (CLI-EXT-03).
The detail page shows each problem with its reason and its detail, and the
collection page shows in each row how many problems the registration has
(WEB-REPO-17, WEB-REPO-18), so that the people who fix the repository see the reason
where they manage the registration, and the console and the CLI show the same facts.

Registration is the entry point for all CI trust, so the area also starts a
registration: a register action on the collection page opens a short form, creates the
registration (PLAT-DATA-10), and opens its detail page, where the guidance is shown at
once (WEB-REPO-12, WEB-REPO-13). `hsctl register repository` (CLI-RVER-06) and `hsctl
apply` with a `Repository` manifest (CLI-RVER-01) create the same registration.

The area is a presentation and workflow layer over the `Repository` API. It adds no
authorization logic; the API server is authoritative, and the delete rule of
WEB-REPO-14 only decides which actions the console shows. The API returns only the
registrations that are visible to the user: those that the user registered or owns,
and every registration for a platform admin (PLAT-DATA-41, "Visible registrations").
The console does not change a registration other than with the delete of WEB-REPO-14
to WEB-REPO-16, and it makes no request to a forge: the API server makes the public
check of a create (PLAT-DATA-37), and the console builds the GitHub links from the
`Repository` representation (PLAT-DATA-45).

## Terminology

- **Registration** is the console name for a `Repository` record. The console SHALL
  use "repository" for the forge repository and "registration" for the record.
- **Registrant** is the user who created the registration (`registrant`).
- **Owner** is a user that the registration file lists (`owners`, PLAT-DATA-38).
- **Registration file** is `.hypershell/registration.yaml` (PLAT-DATA-39).
- **Verify now** is the verification request of PLAT-DATA-43.
- **Register** is the create of a registration (PLAT-DATA-10). The register action and
  the register form are the console surface for it (WEB-REPO-12).
- **Delete** is the delete of a registration (PLAT-DATA-41), which also removes the
  resources that the registration imported (PLAT-DATA-46).
- **Imported resource** is a resource whose `repository_id` names the registration
  (PLAT-DATA-11).
- **Import status** is the read-only `status` of the registration (PLAT-DATA-10,
  PLAT-PSA-27, "Status format").
- **Import problem** is one line of the import status (WEB-REPO-17, "Lines").

## Data Sources

Every value, list, and count in this area comes from the `Repository` API (UIS-PERF-02).

| View element | Source | Page size |
| --- | --- | --- |
| Registration collection rows and total | `GET /api/hypershell/ext/repositories` (`page`, `size`, `search`, `orderBy`; `total`) | 20 by default; options 10, 20, 50, 100 |
| Registration detail, state, reason, mode, guidance inputs, pull request, last check (`last_checked_at`, `last_check_reason`, `last_check_message`), and the answer to a verification request (`verification_requested_at`, `verification_request_answered_at`) | `GET /api/hypershell/ext/repositories/{id}` | Not applicable |
| Owners | `owners` embedded in the detail response (at most 20, PLAT-DATA-39) | Not paged; bounded by the owner maximum |
| Import status of the detail page (WEB-REPO-17) | `status` of `GET /api/hypershell/ext/repositories/{id}` | Not paged; one field of the response |
| Import problem count and severity of a row (WEB-REPO-18) | The lines of the `status` of that row in the list response, counted by the parser of WEB-REPO-17. The count describes one field of one row; it is not a tally of fetched rows (UIS-PERF-02 rule 5). | The rows of the page; no other request |
| Verify now | `POST /api/hypershell/ext/repositories/{id}/verify` (`202`, `429` with `Retry-After`, `409`, `503`, `403`, `404`) | Not applicable |
| Register | `POST /api/hypershell/ext/repositories` (`201` with the created `Repository`, `400`, `409`, `429`, `503`, `403`) | Not applicable |
| The `Verified` registration that a `409 repository_url_conflict` names, when it is visible to the user (WEB-REPO-13, PLAT-DATA-41) | `GET /api/hypershell/ext/repositories` with `search` `url ilike '<url>' and verification_state = 'Verified'` and `size=1` | 1 |
| What a delete removes: the imported resource total, the counts by Kind, the gateway and platform service account names with the source of each (`sources`), the linked CI trust count, and the refusal that a delete would get | `imported_resources` of `GET /api/hypershell/ext/repositories/{id}`, computed by the API server and carried only for a caller who may delete the registration (PLAT-DATA-46) | Not paged; at most 10 names for each named Kind, with the server counts for the rest |
| Delete | `DELETE /api/hypershell/ext/repositories/{id}` (`204`, `409` `repository_in_use`, `403`, `404`, `503` `repository_delete_incomplete`) | Not applicable |
| Navigation, access gate, the Empty state text, register action availability, Verify now availability, delete action availability, and the owners fallback of PLAT-DATA-45 | Session realm roles (`gateway:creator`, `platform:admin`), the session username, and `registrant` and `owners` of the registration | Not applicable |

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
The access-denied state SHALL explain who can see and register repositories (gateway
creators and platform admins), point to a platform admin for help, and offer a link to
the gateway list. While the session is loading, the route SHALL show the permission gate's loading state. In no-auth development mode the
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

The collection page SHALL keep its table state in validated URL search parameters,
read and written through the shared URL-state module (`architecture.spec.md`,
WEB-DATA-05; WEB-DATA-02, `patterns/url-state-persistence.md`):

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
rather than add one per keystroke. A change of the state filter, the removal of its chip,
and Clear all SHALL also replace the history entry, and a change of sort, page, or page
size SHALL add one (WEB-DATA-05). A change to search or the state filter SHALL return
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
registration file, and that a user registers a repository with the register action
(WEB-REPO-12) or with `hsctl register repository` (CLI-RVER-06). It SHALL also say that
the list shows the registrations that the user registered or owns, and that a platform
admin sees every registration (PLAT-DATA-41). The header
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
| Import problems | The number and the severity of the lines of `status` (WEB-REPO-18) | A localized "none" value, when `status` is empty or absent |
| Registrant | `registrant` | A localized "none" value, for a registration created before verification |
| Created | `created_at`, as a localized date | Unknown |

The table SHALL end with the unlabeled action column of WEB-REPO-14.

The table SHALL request one page of the list from the API, and SHALL render pagination
controls above and below the table with shared state. The rows and the total SHALL be
those of the API response, which has only the registrations visible to the user. The
console SHALL NOT hide, add, or count rows on the client.

**Search and filter.** The toolbar SHALL have, from start to end, a search input, a
state filter, the register action (WEB-REPO-12), and the top pagination control
(`patterns/filter-toolbar.md`, WEB-PSA-05). The search SHALL match the registration name or URL. The API adapter SHALL send it as the TSL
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
| Empty | The list is empty and no search or filter is active | A small empty state that explains that a registration is the first step to trust the CI of a repository, and has the register action (WEB-REPO-12) as its primary action; it has no toolbar (WEB-PSA-06). For a user without `platform:admin`, it SHALL say that the user has no registration that the user registered or owns, and that registrations of other users are not listed. For a `platform:admin`, and in no-auth development mode, it SHALL say that no repository is registered. |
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
a refresh control that refetches the registration, and the delete button of WEB-REPO-14
for a user who may delete the registration. The page SHALL have no tabs. It
SHALL show, in this order, the mode and state alert of WEB-REPO-06, a Verification
section (WEB-REPO-06, WEB-REPO-07), an Import section (WEB-REPO-17), and a Details
section.

The Details section SHALL be a description list with these items:

| Item | Source | Missing value |
| --- | --- | --- |
| Repository URL | `url`, as an external link that opens in a new tab | Not applicable |
| Forge repository | `forge_full_name` | Unknown, with the note that HyperShell has not read the repository yet |
| Default branch | `forge_default_branch` | Unknown |
| Provider | `provider` | Not applicable |
| Registrant | `registrant` | A localized "none" value |
| Owners | `owners`, one per line, in API order | A localized value that says the owners come from the registration file once it verifies |
| Created | `created_at`, as a localized date and time with the time zone (WEB-I18N-01) | Unknown |
| Verified | `verified_at`, as a localized date and time with the time zone (WEB-I18N-01) | A localized "never" value |
| Verified commit | The first 12 characters of `verified_commit_sha`, as selectable text with the full value as its accessible description | A localized "none" value |
| Import | Whether the registration imports (`import_allowed`), and from where: the verified commit, as before verification, or nothing (`import_source`) | Unknown |
| Expires | `pending_expires_at`, as a localized date and time with the time zone (WEB-I18N-01), only for a `Pending` registration in the mode `enforce` | Not shown |
| Last verification request | `verification_requested_at`, as a localized date and time with the time zone (WEB-I18N-01) | A localized "none" value |
| Last check | `last_checked_at`, as a localized date and time with the time zone (WEB-I18N-01), with the localized label of `last_check_reason` (WEB-REPO-05) | A localized value that says HyperShell has not checked the repository yet |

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
| Add the file | Two ordered steps (see "Steps" below): (1) create the registration file on GitHub: a link button, the primary action of the section, that opens the new-file link in a new tab, with helper text that says that GitHub opens with the file content filled in, that a user who cannot push to the repository proposes the change as a pull request from a fork, which verifies the registration only when it is merged, and the owners note of PLAT-DATA-45; (2) request a verification: Verify now (WEB-REPO-07) with its one-hour note. Below the steps, the manual alternative: a collapsed expandable section for a user who adds the file by hand, with the file content in the shared read-only command block, a copy action, and the owners note next to the content. For `AwaitingProof`, below the manual alternative, a collapsed expandable section for a repository that already has the file, with the entry in a command block with a copy action, a link that opens the view link in a new tab, and a link that opens the edit link in a new tab. |
| Change the file | The reason explanation and the edit text of PLAT-DATA-45 ("Edit link"); the entry in the shared read-only command block, with a copy action; a link button that opens the view link in a new tab; a link button that opens the edit link in a new tab; Verify now. For `InvalidRegistrationFile`, a collapsed expandable section with the file content as an example of a valid file. The owners note. |
| Hidden | Text that says only the registrant and the owners see the file content. No content and no link. Verify now when WEB-REPO-07 allows it. |
| Not read yet | Text that HyperShell has not read the repository yet, and Verify now. |
| Repository problem | The next step of PLAT-DATA-45 ("Next steps"). For `RepositoryUrlNotCanonical` with a `forge_full_name`, the current URL as an external link. For `RepositoryNotFound`, the delete action of WEB-REPO-14 for a user who may delete the registration. Verify now. No file content and no GitHub link. |
| Disabled | Text that verification is disabled on this instance. No Verify now. |
| Closed | No content other than the alert above. No Verify now. |
| Verified | Text that the repository verified the registration, with the owners and the verified commit; the path `.hypershell/registration.yaml` as text, a link that opens the view link at the verified commit in a new tab, and a link that opens the edit link in a new tab, with the text that the owners change in that file (PLAT-DATA-45, "View link"). Each link is shown only when PLAT-DATA-45 gives it. No file content and no Verify now. |

The file content and the entry SHALL be shown as their exact lines (WEB-REPO-10), and
each copy action SHALL copy exactly the shown text.

**Links of the registration file.** The guidance function SHALL take the new-file
link, the edit link, and the view link of PLAT-DATA-45 from the link function of
WEB-UIEX-10. Each of them SHALL use the external-link treatment of WEB-UIEX-10 (a new
tab, `noopener` and `noreferrer`, the external-link icon, and an accessible name that
names the action, the registration file, and the new tab). The view link SHALL come
before the edit link in the reading order and the focus order, and SHALL use the
`link` variant, so that the edit link button and the new-file link button keep the
variants of "Steps" below. The guidance SHALL show no view link for the reason
`RegistrationFileMissing` or for any guidance kind for which PLAT-DATA-45 gives none.

**Steps.** The ordered steps SHALL be a PatternFly ordered list (`List` with
`component="ol"`). Each step SHALL start with its title as text on the first line of
the list item, so that the list marker aligns with the first line of the step. The
button and the helper text of a step SHALL be stacked below the title, with the same
left edge as the title text and a uniform vertical gap from the PatternFly spacing
scale. In the guidance kinds without steps, the buttons, Verify now, and their helper
text SHALL have the same left edge as the text of the section. The new-file link
button SHALL use the PatternFly `primary` variant; Verify now and the edit link
button SHALL use the `secondary` variant. The layout SHALL hold in the light and the
dark theme.

**Alternatives.** Each expandable section of the guidance (the manual alternative, the
section for a repository that already has the file, and the example of a valid file)
SHALL start collapsed when the page loads, SHALL keep the expanded state that the user
chose while the page stays open, also when the registration refetches, and SHALL NOT
store that state in the URL. The expanded state SHALL belong to one registration: when
the user opens the detail page of another registration, each expandable section SHALL
start collapsed again (source: spec review of issue #1408, from this rule and the local
per-component state of the guidance).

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
- AND the ordered list SHALL have two steps: first the step to create the file on GitHub, whose primary link button opens the new-file link of PLAT-DATA-45.01 in a new tab, then the step to request a verification, with Verify now
- AND the helper text of the first step SHALL say that GitHub opens with the content filled in, that a user without push access gets a pull request from a fork that verifies only when it is merged, and that the users that the entry lists become the owners
- AND the manual alternative SHALL be collapsed, its toggle SHALL expose the collapsed state, and no file content SHALL be visible
- AND a second collapsed section SHALL hold the entry and the edit link

#### Scenario: WEB-REPO-06.02 -- Observe is advisory

- GIVEN the registration R1 of PLAT-DATA-45.05 on an instance in the mode `observe`
- WHEN its registrant opens the detail page
- THEN an `info` alert SHALL say that verification is not enforced on this instance and that `enforce` would block the import and the CI trusts of R1
- AND the mode and state alert and the Verification section SHALL show no `warning` or `danger` alert and no danger status; only the Import section shows import problems, with their own severity (WEB-REPO-17)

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
- AND the mode and state alert SHALL still be the `info` alert of `observe`, the mode and state alert and the Verification section SHALL show no `danger` alert or status, and the section SHALL still show the Add the file guidance
- AND the Details section SHALL show Last check with the time of `last_checked_at`
- AND for the registration R2 with `last_checked_at` `null`, the section SHALL say that HyperShell has not checked the repository yet

#### Scenario: WEB-REPO-06.06 -- The manual alternative holds the file content

- GIVEN the detail page of R1 of PLAT-DATA-45.01, opened by user-a
- WHEN user-a expands the manual alternative with the keyboard
- THEN its toggle SHALL expose the expanded state
- AND the command block SHALL show the file content of PLAT-DATA-45.01, and its copy action SHALL copy those exact bytes
- AND the owners note SHALL be next to the file content
- AND the two steps SHALL keep their order, and the new-file link button SHALL stay the primary action
- AND when R1 refetches, the manual alternative SHALL stay expanded

#### Scenario: WEB-REPO-06.07 -- Another registration starts collapsed

- GIVEN the detail page of R1 of PLAT-DATA-45.01, opened by user-a, with the manual alternative expanded
- AND a registration R2 in the state `Pending` with the reason `AwaitingProof`, registered by user-a
- WHEN user-a opens the detail page of R2 without reloading the console
- THEN the manual alternative of R2 SHALL be collapsed, and its toggle SHALL expose the collapsed state
- AND no file content SHALL be visible

#### Scenario: WEB-REPO-06.08 -- The guidance links to the registration file

- GIVEN the registration R1 of PLAT-DATA-45.02
- WHEN maint-1 opens the detail page of R1
- THEN the Change the file guidance SHALL show a link that opens `https://github.com/acme/app/blob/release/2.x/.hypershell/registration.yaml` in a new tab, before the edit link button that opens `https://github.com/acme/app/edit/release/2.x/.hypershell/registration.yaml`
- AND for the registration R1 of PLAT-DATA-45.10, the Verified guidance SHALL show `.hypershell/registration.yaml`, a link that opens it at C1, and the edit link, with the text that the owners change in that file
- AND for the registration R2 of PLAT-DATA-45.10, the guidance SHALL keep the new-file link button and SHALL show no view link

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
- A successful register (WEB-REPO-13) SHALL put the created registration from the `201`
  response in the detail query of its ID before it navigates, and SHALL invalidate the
  list query, so that the detail page shows the guidance without a loading state and
  the collection lists the new registration.
- The register request and the lookup of the conflicting registration (WEB-REPO-13)
  SHALL NOT be retried automatically.
- The delete request SHALL NOT be retried automatically.
- The delete confirmation SHALL read `imported_resources` from the detail query of the
  registration, with the stale time above, and SHALL load the detail when the query has
  no fresh data.
- A `204` or `404` result of a delete SHALL remove the detail query of the registration
  and SHALL invalidate the list queries (`repository-registration-query-keys.ts`), so
  that no page shows the deleted registration. On the detail page the console SHALL
  remove the detail query only after it navigates away, so that the page does not
  refetch the deleted registration.
- A `403`, `409` `repository_in_use`, `503` `repository_delete_incomplete`, or no
  response result SHALL refetch the detail query of the registration; a `403` and no
  response SHALL also invalidate the list queries.

#### Scenario: WEB-REPO-08.01 -- Leaving the page stops the refetch

- GIVEN the console refetches R1 after an accepted verification request
- WHEN the user navigates to the collection page after 10 seconds
- THEN the console SHALL send no further detail request for R1 from that refetch

#### Scenario: WEB-REPO-08.02 -- The new registration needs no second request

- GIVEN the register request for `https://github.com/acme/app` returns `201 Created` with the registration R1
- WHEN the console opens the detail page of R1
- THEN the page SHALL show the guidance of R1 from the `201` response without a loading state
- AND the list query SHALL be invalidated

---

### Requirement: WEB-REPO-09 -- Hexagonal Boundary, Probes, Shared Components, and Security

The area's workflows SHALL be application-owned operations on an application port
named in domain language: `listRepositoryRegistrations`, `getRepositoryRegistration`,
`requestRepositoryVerification`, `registerRepository`,
`findVerifiedRepositoryRegistration`, and `deleteRepositoryRegistration`. The guidance
function of WEB-REPO-06, the register form functions of WEB-REPO-12 (URL validation, URL
normalization, and the default name), the delete rule of WEB-REPO-14, the typed
confirmation match of WEB-REPO-15, and the import status parser and the reason mapping
of WEB-REPO-17 SHALL be part of the application core. React, TanStack
Query, routing, the generated SDK, and the BFF SHALL stay outside the application core
(`standards/ui/hexagonal-architecture.spec.md`).

The host API adapter SHALL map the `Repository` endpoints to domain types, including
every field that PLAT-DATA-45 uses, `pull_request` with `number`, `url`, `title`, and
`author`, `last_checked_at`, `last_check_reason`, `last_check_message`,
`verification_request_answered_at`, `status` as the import status, with an absent or
`null` value mapped to the empty string (WEB-REPO-17), and `imported_resources` with
each field of PLAT-DATA-46, or none when the response does not carry it. It SHALL map transport errors
to typed operation errors: `403` to denied, `404` to not found, `409` to conflicted with
the API error code, `429` to rate limited with the API error code and the `Retry-After`
seconds, `503` to unavailable with the API error code, and a `400` of a register request
to invalid with the API error code. The API error code is the prefix of `reason` before
the first `:` (for example `repository_not_public` or `repository_in_use`); a `400`
whose `reason` starts with `invalid url:` SHALL map to the code `invalid_url`. For
`repository_in_use` and `repository_delete_incomplete` the error SHALL also carry the
text of `reason` after the prefix, with leading whitespace removed, as its detail. For a
register request the adapter SHALL also take from `reason`:

- for `repository_url_conflict`, the conflicting URL: the text after the prefix, when it
  is an absolute `https` URL (PLAT-DATA-10, "Unique among Verified registrations");
- for `repository_url_not_canonical`, the canonical URL: the last whitespace-separated
  word of `reason`, when it is an absolute `https` URL with the host `github.com` and a
  path of two segments (PLAT-DATA-37, "Result by mode").

When `reason` does not have that form, the error SHALL carry no URL, and WEB-REPO-13
shows its message without one. `findVerifiedRepositoryRegistration` SHALL send the list
request of the Data Sources table with `size=1`, where `<url>` is the conflicting URL
with `'` doubled and `\`, `%`, and `_` escaped with `\`, so that the match is a literal
compared without letter case (PLAT-DATA-10, "Normalized URL"). It SHALL return the `id`
and `name` of the first row, or none. It SHALL send no request for a URL longer than
200 characters, so that the request URL stays shorter than 2 KiB (UIS-PERF-02 rule 1).

Every operation SHALL run through the shared use-case executor, so that each invocation
publishes exactly one started fact and one terminal fact, and each API attempt publishes
its dependency facts, through the fan-out probe port
(`standards/ui/domain-observability.spec.md`). A `429` SHALL give a terminal fact that is
not `succeeded` and that carries the typed refusal `rate_limited`. A refused register
request SHALL give a terminal fact that is not `succeeded` and that carries its API error
code from a bounded list (`invalid_url`, `repository_not_public`,
`repository_url_not_canonical`, `repository_host_not_supported`,
`repository_url_conflict`, `repository_pending_limit`, `forge_unavailable`), or `other`.

The delete workflow SHALL publish these facts through the same port:

- once for each opened delete confirmation, when its impact is known or its load fails
  (WEB-REPO-15), one `repository-registration.delete-requested` fact with the entry
  point (`row`, `detail`, or `guidance`) and the confirmation kind from the bounded list
  `single` (one confirm action), `typed` (the typed confirmation applies), `refused`
  (`delete_refusal` is present), and `unavailable` (the detail request failed);
- when the user confirms, the started fact of the `delete` operation; and
- for each delete operation, one terminal fact: `succeeded`; or not `succeeded` with a
  typed refusal from the bounded list `in_use` (`409` `repository_in_use`), `denied`
  (`403`), `already_deleted` (`404`), and `delete_incomplete` (`503`
  `repository_delete_incomplete`); or `failed` with its failure kind.

New action values, including `register`, `find-verified`, and `delete`, and the new
fact SHALL be added to the action catalog and the probe catalog, and kept in agreement
with the probe schema. No probe SHALL contain a repository URL, a registration name, a
canonical URL, a repository path, the typed entry, the name of an imported resource,
the text of an API `reason` or of `delete_refusal`, or the import status or a part of
it (an account name, a reason, a detail, or a line). No probe, log, error, URL, browser
storage entry, or query key SHALL contain a challenge, the file content, the entry, the
new-file link, a pull request title, or a pull request author. No `console.*` call or
vendor telemetry SHALL appear in production code.

The area SHALL reuse existing components in this order: canonical HyperShell
components, then PatternFly 6 components. It SHALL reuse the shared resource table, the
shared status component, and the shared read-only command block with its copy behavior
(`patterns/command-output.md`). When the area needs a shared component that
`packages/gateway-management-ui` does not export, the package SHALL export it rather than
the host copy it (WEB-PKG-04). Every external link SHALL open in a new tab with
`rel="noopener noreferrer"`. The area SHALL NOT use raw HTML injection (`make
check-forbidden-dom-injection`).

The web console's bounded terminal command paths SHALL include `verify repository`
(CLI-RVER-02) and `register repository` (CLI-RVER-06, WEB-TERM-13).

#### Scenario: WEB-REPO-09.01 -- A rate-limited request publishes one terminal fact without secrets

- WHEN the verification request runs and the API returns `429` with `Retry-After` `40`
- THEN exactly one started fact and one terminal fact with the refusal `rate_limited` SHALL be published
- AND the adapter SHALL return a typed rate-limited error with 40 seconds
- AND no published fact SHALL contain the challenge

#### Scenario: WEB-REPO-09.02 -- A conflict carries the URL, and the probe does not

- WHEN the register request runs and the API returns `409` whose `reason` is `repository_url_conflict: https://github.com/acme/app`
- THEN the adapter SHALL return a typed conflicted error with the code `repository_url_conflict` and the URL `https://github.com/acme/app`
- AND exactly one started fact and one terminal fact with the code `repository_url_conflict` SHALL be published
- AND no published fact SHALL contain `https://github.com/acme/app` or `acme/app`

---

### Requirement: WEB-REPO-10 -- Localization, Accessibility, and Responsive Behavior

All user-visible text in the area, including the navigation entry, titles, intro text,
column headers, filter labels, state and reason labels and explanations, guidance text,
alerts, button labels, the register form labels, helper text, and errors, the delete
confirmation, the Kind labels of its impact, its results and toasts, the Import section
text, the reason labels and explanations of WEB-REPO-17, the Import problems column and
its count, and empty, loading, and error states, SHALL be React Intl message descriptors extracted into the web-console
locale catalog (`standards/ui/content-localization.spec.md`). Registration names,
repository names, and usernames SHALL be passed to messages as values, and so SHALL the
repository URLs of the register form, and the counts, the names of imported resources,
and the repository path of the delete confirmation, and the import problem count of
WEB-REPO-18, with ICU plural forms for each count. The file content, the entry, the commit
message, and the links are data of PLAT-DATA-45 and SHALL NOT be localized. The parts of
an import problem (`<Kind>`, `<name>`, `<reason>`, `<detail>`, and an unrecognized line,
WEB-REPO-17) are API data: they SHALL be passed to messages as values and SHALL NOT be
localized.

The area SHALL meet the accessibility baseline (`standards/ui/accessibility.spec.md`):

- The command blocks SHALL expose their full text to assistive technology and keep its
  line breaks. Each copy action SHALL have an accessible name that names what it copies
  (the file content or the entry), and copy success or failure SHALL be announced.
- Each link that opens in a new tab SHALL say so in its accessible name.
- The accessible name of each link SHALL start with its visible text (WCAG 2.5.3, label
  in name). A link whose visible text is a URL, such as the pull request link, SHALL use
  that URL as the start of its accessible name.
- A state SHALL never be shown by color or icon alone.
- The ordered steps of the guidance SHALL be an ordered list, and each list marker SHALL
  align with the first line of its step (WEB-REPO-06, "Steps").
- The expandable sections SHALL be operable with the keyboard and SHALL expose their
  expanded state.
- In the register form, each field SHALL have a visible label that is associated with
  it, with its helper text and its error text as its accessible description. The URL
  field SHALL be marked required with the PatternFly required indicator and to
  assistive technology. An error SHALL NOT be shown by color alone. An error SHALL be identified in text, with the
  correction when it is known (the canonical URL). The form alert SHALL be announced
  when it appears.
- When the register form opens, focus SHALL move to the URL field. When it closes
  without a registration, focus SHALL return to the register action that opened it.
  After a registration, focus SHALL move to the heading of the new registration's
  detail page (UIS-A11Y-03).
- When the delete confirmation opens, focus SHALL move into the modal: to the text
  field of the typed confirmation when it applies, and otherwise to Cancel. When the
  modal closes without a delete, focus SHALL return to the control that opened it: the
  row action menu toggle, the detail page delete button, or the guidance delete action
  (`patterns/destructive-action.md`, WEB-PSA-23).
- After a delete from the collection page, focus SHALL move to the page heading when the
  list refetch removes the row (WEB-PSA-23). After a delete from the detail page, focus
  SHALL move to the heading of the collection page (UIS-A11Y-03).
- The text field of the typed confirmation SHALL have a visible label, and the
  repository path to type SHALL be part of its accessible description. The inline alert
  of a delete result SHALL be announced when it appears. A toast SHALL use a live region
  and SHALL NOT take focus.
- Each import problem alert SHALL state its severity in text to assistive technology, as
  the PatternFly `Alert` does for its variant, and SHALL have its title as a heading one
  level below the heading of the Import section. The alerts SHALL NOT be live regions,
  because they show the stored import status and not the result of a user action.
- The accessible name of the import problem link of a row SHALL start with its visible
  count text and SHALL name the registration (WEB-REPO-18).
- When the detail page opens with the fragment `#import`, focus SHALL move to the
  heading of the Import section once the registration renders (WEB-REPO-17).

At narrow widths the steps, the command blocks, the buttons, the register form fields
and buttons, and the actions of the delete confirmation SHALL stack, and the guidance
buttons and the helper text SHALL keep the left edge of their step text. The delete
confirmation SHALL stay inside the viewport, with a long repository path or resource
name wrapped, not cut off. The import problem alerts SHALL stay inside the viewport,
with a long `<detail>`, account name, or unrecognized line wrapped, not cut off, and with
no horizontal scroll (WEB-REPO-17). A command block SHALL NOT insert characters or wrap a line in
a way that changes the copied text;
when a line is wider than the block, the block SHALL scroll horizontally and its scroll
region SHALL be reachable with the keyboard.

#### Scenario: WEB-REPO-10.01 -- The file content is copied unchanged at a narrow width

- GIVEN the detail page of R1 of PLAT-DATA-45.01 at a viewport width of 320 CSS pixels
- WHEN the user expands the manual alternative and copies the file content
- THEN the clipboard SHALL hold the exact file content of PLAT-DATA-45.01
- AND a live region SHALL announce that the file content was copied

#### Scenario: WEB-REPO-10.02 -- The steps align in both themes

- GIVEN the detail page of R1 of PLAT-DATA-45.01, in the light theme and in the dark theme, at a desktop width and at a viewport width of 320 CSS pixels
- WHEN the guidance steps render
- THEN each list marker SHALL be on the first line of its step title
- AND the button and the helper text of each step SHALL start at the left edge of the step title text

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
- the view link and the edit link of the registration file for Change the file,
  `AwaitingProof`, and Verified, their order, and no view link for
  `RegistrationFileMissing` (WEB-REPO-06.08);
- the order of the Add the file steps, the primary new-file link, the collapsed default
  of each expandable section, also after opening another registration, and the expanded
  manual alternative;
- the detail states (loading, not found, load error, access denied), including the Not
  found state for a registration of another user (WEB-REPO-04.02);
- each response row of Verify now, the countdown, the refetch and its stop conditions,
  the announced answer (verified, not verified, failed check), the unanswered request,
  and the availability of the button by user and state;
- the last check for each row of WEB-REPO-06 ("Last check"), in `observe` and in
  `enforce`, including an unknown `last_check_reason` and a `last_check_message` with
  markup, which SHALL appear as text;
- the register action in the toolbar and in the Empty state, for `gateway:creator`,
  `platform:admin`, and no-auth development mode, and its absence for a user with
  neither role (WEB-REPO-12);
- the register form functions: every accepted and rejected URL form of PLAT-DATA-10.07
  and PLAT-DATA-10.08, the normalized URL, and the default name;
- the register form validation, the request body, each response row of WEB-REPO-13,
  the lookup of the conflicting registration with and without a result, the kept
  entries, the cache entry and navigation after `201`, and focus on open, close, error,
  and success;
- the delete rule of WEB-REPO-14 for an owner, a `platform:admin`, the registrant with
  and without owners, another user, a username that differs only in letter case, and
  no-auth development mode, and the delete action on the row, on the detail page, and in
  the `RepositoryNotFound` guidance;
- the delete confirmation for each row of the table "Impact" of WEB-REPO-15, including
  more names than shown, the source file links of each name with a source path,
  without one, and without a matching object in `sources` (WEB-REPO-15.07), both
  verification modes, a refusal before confirmation, the
  conditions of the typed confirmation, the typed confirmation match
  (letter case and surrounding whitespace), focus on open and close, and the submitting
  state;
- each response row of WEB-REPO-16, including the cache changes, the navigation and
  toast from the detail page, and focus after a delete;
- the import status parser of WEB-REPO-17: an empty value, one
  account line, a phase line, a content line, several lines in order, a line feed with
  a carriage return, empty and white-space lines, a `<detail>` that contains `: `, a
  reason that the console does not know, and lines that are not recognized (no
  subject, a subject with white space, an upper-case reason, an empty detail), each
  kept whole;
- the Import section for each row of WEB-REPO-17 ("Presentation"), the severity and
  the reason label and explanation of each reason, the subject of a content line, a
  detail with markup, which SHALL appear as text, and focus after the fragment
  `#import`;
- the Import problems column of WEB-REPO-18 for no line, one refusal, and lines with
  an `import_error`, and its link and accessible name; and
- probe emission, including the `429` refusal, the delete facts and refusals, the
  absence of the challenge from probes, URLs, and query keys, the absence of names,
  paths, and reason text from the delete facts, and the absence of the import status
  from probes and query keys.

The host API adapter SHALL have contract tests for every endpoint, field, and error code
in this specification, including `status` in the list and the detail response, an
absent `status`, and the URLs that it takes from a register `reason` and a
`reason` without them, and SHALL show that the longest search gives a request URL shorter
than 2 KiB (UIS-PERF-02 rule 1).

The collection page, the register form, the detail page, and the delete confirmation
SHALL have production Storybook stories for the states named in the design reference
(the Empty story shows the register action, and the Success story shows the detail page
of the new registration with its guidance), and SHALL pass the web-console checks, including
accessibility and `make check-forbidden-dom-injection`. The Import stories SHALL show:
an empty status (Import no problems); a refused import with a `repository_not_verified`
line (Import not allowed); one refusal (Import refusal); a phase line and two account
lines (Import several problems); a content line (Import error); a reason that the
console does not know and a line that is not recognized (Import unknown line); a
`<detail>` of 300 characters, also at a viewport width of 320 CSS pixels (Import long
detail); and an empty status with no `import_allowed` (Import unknown). The Import
problems story of the collection SHALL have rows with no line, with one refusal, and
with an `import_error` line. The Add the file manually story
SHALL show the manual alternative expanded. The stories with guidance steps or guidance
buttons SHALL be inspected in the light and the dark theme for the alignment of
WEB-REPO-10.02. The collection page SHALL have a
high-volume test with a fixture of 500 registrations that asserts one list request with
`size=20` on cold load, at most 20 rows transferred, and a longest request URL shorter
than 2 KiB. The browser end-to-end suite of the console SHALL have one test in which a
user who may delete a registration under WEB-REPO-14 deletes it from the collection page,
and the row disappears. The test MAY use the registrant of a registration that has no
owners, because a live environment cannot verify a repository that names owners. The
browser end-to-end suite with fulfilled API responses (`components/web-console/e2e`)
SHALL have one test in which the collection page shows a row whose `status` has an
`import_error` line and a refusal, with the `danger` count of 2, the user opens the
count link, and the detail page shows both alerts in order, with focus on the heading
of the Import section. A live environment cannot produce a chosen import status, so
this test uses fulfilled responses.

#### Scenario: WEB-REPO-11.01 -- The collection page stays bounded with 500 registrations

- GIVEN 500 registrations
- WHEN the collection page cold-loads with the default page size
- THEN the console SHALL issue one list request with `size=20`
- AND it SHALL transfer at most 20 registrations

---

### Requirement: WEB-REPO-12 -- Register Action and Register Form

The collection page SHALL have a primary register action that opens the register form.
The action SHALL be in the table toolbar, between the state filter and the top
pagination control, and in the Empty state, which has no toolbar (WEB-REPO-03,
WEB-PSA-05, WEB-PSA-06). The action SHALL NOT depend on the list request: it SHALL be
available whenever the toolbar or the Empty state is shown.

**Availability.** The API allows a create to every caller that has `gateway:creator` or
`platform:admin` (PLAT-DATA-41, SEC-RBAC-19). That is the rule of the access gate of
WEB-REPO-01. So every user who sees the collection page SHALL see the register action,
also in no-auth development mode, and a user with neither role SHALL see neither the page
nor the action: the access-denied state of WEB-REPO-01 is the explanation, and it says
who can register repositories. The console SHALL take the availability of the action and
the access gate from the same session-role function, so that the two rules cannot
differ. The console SHALL NOT show a disabled register action. Hiding the action SHALL
NOT be the authorization boundary: the console SHALL handle a `403` as WEB-REPO-13
requires (resolved gap of this spec change: the work item asks to hide the action, with
an explanation, for a user who cannot create; because the create rule is the gate rule,
the explanation is the access-denied state; source PLAT-DATA-41, WEB-REPO-01,
`patterns/permission-gate.md`).

**Form.** The action SHALL open a medium modal (`patterns/create-flow.md`,
`patterns/form-section.md`, the create modal of WEB-PSA-09). Its description SHALL say
that a registration connects the repository to HyperShell, that a maintainer of the
repository then verifies it by committing a registration file, which the next page
explains, and that only a public repository on `github.com` can verify (PLAT-DATA-37).
The form SHALL have these fields, in this order:

| Field | Required | Constraint shown before submission | Client validation |
| --- | --- | --- | --- |
| Repository URL | Yes | The URL of a public GitHub repository on `github.com`, with an example in the `https` form (`https://github.com/acme/app`); the Git form `git@github.com:acme/app.git` is also accepted | After trimming, one of the accepted URL forms of PLAT-DATA-10 ("Accepted URL forms") |
| Name | No | A name for the registration in HyperShell; when it is empty, the name is the repository path (for example `acme/app`) | None |

The form SHALL NOT have a field for `provider`, `secret_source_id`, `default_branch`, or
`import_path`. The register request SHALL send `name`, `url`, and `provider` `github`,
and SHALL omit the other fields, so that the API server and the import apply their
defaults (PLAT-DATA-10).

**Form functions.** One application function with no React dependency SHALL validate
the URL as PLAT-DATA-10 ("Accepted URL forms") does, and SHALL normalize it as
PLAT-DATA-10 ("Normalized URL") does. The register request SHALL send the normalized
URL. The console SHALL NOT reject a host other than `github.com` before it sends the
request, because the API server decides by the verification mode (PLAT-DATA-37,
"Accepted host"): in `enforce` it refuses the create, and in `observe` it creates a
registration with the reason `RepositoryHostNotSupported`. The name SHALL be the trimmed
Name field, or, when that is empty, the repository path of the normalized URL: its path
without the leading `/` (PLAT-DATA-10, "Normalized URL").

**Validation and submission.** On submit, the console SHALL validate the URL. When it is
not valid, the modal SHALL show a danger alert that summarizes the invalid field with a
link to it, SHALL mark the URL field with an error that names the accepted forms, SHALL
move focus to the URL field, and SHALL NOT send the request (WEB-PSA-09). The submit
action SHALL show its progress while the request is in flight, SHALL NOT accept another
submission, and the modal SHALL NOT close while the request is in flight. The modal
SHALL have a cancel action, which closes it and sends nothing.

#### Scenario: WEB-REPO-12.01 -- A gateway creator registers from the empty state

- GIVEN a signed-in user whose session roles include `gateway:creator`, and no registration
- WHEN the user opens the collection page
- THEN the Empty state SHALL show the register action as its primary action
- AND choosing it SHALL open the register form with focus in the URL field

#### Scenario: WEB-REPO-12.02 -- The toolbar has the action for every user who sees the page

- GIVEN registrations exist
- WHEN a `gateway:creator`, a `platform:admin`, and a user in no-auth development mode each open the collection page
- THEN the toolbar SHALL show the register action between the state filter and the top pagination control for each of them
- AND a user with neither role SHALL get the access-denied state of WEB-REPO-01, which says who can register repositories, and no register action

#### Scenario: WEB-REPO-12.03 -- An invalid URL is caught before the request

- GIVEN the register form is open
- WHEN the user enters `https://github.com/acme` and submits
- THEN the modal SHALL show a summary alert with a link to the URL field
- AND the URL field SHALL show an error that names the accepted forms, and SHALL have focus
- AND the console SHALL NOT send a register request

#### Scenario: WEB-REPO-12.04 -- The URL is normalized and the name defaults to the path

- GIVEN the register form is open
- WHEN the user enters ` git@GitHub.com:acme/app.git ` and an empty name, and submits
- THEN the console SHALL send a register request with `url` `https://github.com/acme/app`, `name` `acme/app`, and `provider` `github`
- AND the request SHALL NOT contain `secret_source_id`, `default_branch`, or `import_path`

---

### Requirement: WEB-REPO-13 -- Register Result and Errors

The console SHALL handle each response of the register request as follows. In every row
other than `201`, the modal SHALL stay open, SHALL keep every entry, and SHALL say that no
registration was created, unless the row says otherwise. An error of a row that names the
URL field SHALL be shown on that field, and focus SHALL move to the field; any other
error SHALL be shown in a form alert above the fields.

| Response | Result |
| --- | --- |
| `201 Created` | Close the modal, put the created registration in the detail query (WEB-REPO-08), and open `/repositories/{id}` of the new registration. The detail page SHALL show the mode and state alert and the Verification section of WEB-REPO-06 for it at once. |
| `400` `repository_not_public` | On the URL field: the repository is not public on GitHub, or cannot be read without signing in, and only a public repository can be registered on this instance. |
| `400` `repository_url_not_canonical` | On the URL field: the repository has moved, with the canonical URL from the error as text, and an action that puts the canonical URL in the URL field and sends nothing. When the error carries no canonical URL, the message SHALL say that the repository has moved, without a URL. |
| `400` `repository_host_not_supported` | On the URL field: only repositories on `github.com` can be registered on this instance. |
| `400` `invalid_url` | On the URL field: the error of WEB-REPO-12 that names the accepted forms. |
| Another `400` | In the form alert: the API `reason`, as text. |
| `409` `repository_url_conflict` | In the form alert: the repository already has a `Verified` registration, so it cannot be registered again, and a link to that registration when it is visible to the user (below). |
| `429` `repository_pending_limit` | In the form alert: the user already holds the most `Pending` registrations that are allowed (PLAT-DATA-38), and must delete one or verify it before registering another, with a link to the collection page filtered to `Pending`. |
| `503` `forge_unavailable` | In the form alert, as a danger alert: GitHub did not answer the check that the repository is public, so try again later. The submit action SHALL become a retry. |
| `403 Forbidden` | In the form alert: the denied-operation message, which says that gateway creators and platform admins register repositories. |
| `503` with another API error code, or with none, or another server error | In the form alert, as a danger alert: the request failed. The submit action SHALL become a retry. |
| No response (network failure or timeout) | In the form alert, as a warning: the registration may have been created, with a link to the collection page to check. The submit action SHALL stay available. |

The console SHALL render each API `reason` and URL only as React text, never as markup.

**The canonical URL action.** After the action of the `repository_url_not_canonical` row
puts the canonical URL in the URL field, focus SHALL stay on the URL field, or move to it
when it is elsewhere, and the field error SHALL be removed, because the entry changed.
The action SHALL send no request; the user submits the form again. Source: resolved gap
of the spec review of issue #1411, from UIS-A11Y-03 (keyboard and focus) and the field
error behavior of WEB-PSA-09.

**The conflicting registration.** The `409` body names only the URL of the request and
nothing of the existing registration, and that registration is visible only to its
registrant, its owners, and platform admins (PLAT-DATA-10.11, PLAT-DATA-41). After a
`409` `repository_url_conflict` with a conflicting URL, the console SHALL call
`findVerifiedRepositoryRegistration` once for that URL (WEB-REPO-09). The list returns
only visible registrations, so the lookup finds the registration only when the user can
already see it. When it returns a registration, the link SHALL open that registration's
detail page and SHALL name it. When it returns none, when the request fails, or when the
error carries no URL, the alert SHALL also say that only the registrant, the owners, and
platform admins see a registration, and the link SHALL open the collection page filtered
to `Verified`. A registration can conflict by its forge repository ID and not by its URL
(PLAT-DATA-10, "Unique among Verified registrations"); that case also uses the
collection page link. Source: reconciliation of this requirement with PLAT-DATA-41
("Visible registrations") and PLAT-DATA-10.11 when `main` added them (#1420).

A `Pending` registration of the same repository does not cause a `409`: the API server
creates the new registration (PLAT-DATA-10.09), and the first registration that the
repository verifies supersedes the other ones (PLAT-DATA-38.03). The console SHALL open
the new registration as for any `201`.

**Result by verification mode.** In the mode `observe` the API server creates a
registration for each request that it would refuse in `enforce`, with the reason in
`verification_reason` and in `enforce_would_block` (PLAT-DATA-37.11, PLAT-DATA-38.08).
The console SHALL open such a registration as for any `201`, and its detail page SHALL
show the guidance of its reason (WEB-REPO-06, for example the guidance kind Repository
problem). When verification is disabled on the instance (PLAT-DATA-37.08), the create
succeeds, and the detail page SHALL show the guidance kind Disabled.

#### Scenario: WEB-REPO-13.01 -- A gateway creator registers and lands on the guidance

- GIVEN an instance in the mode `enforce`, the signed-in user user-a with `gateway:creator`, and the public repository `acme/app`
- WHEN user-a registers `https://github.com/acme/app` from the register form, and the API returns `201 Created` with the `Pending` registration R1 with `verification_reason` `AwaitingProof` and `last_checked_at` `null`
- THEN the console SHALL open the detail page of R1, and focus SHALL move to its heading
- AND the page SHALL show the `warning` alert with the expiry time, and the guidance kind Add the file with the file content and the new-file link of R1 (WEB-REPO-06)
- AND the last check SHALL say that HyperShell has not checked the repository yet (WEB-REPO-06, "Last check")

#### Scenario: WEB-REPO-13.02 -- A moved repository offers its current URL

- GIVEN the register form with the URL `https://github.com/acme/old`
- WHEN the API returns `400` whose `reason` is `repository_url_not_canonical: https://github.com/acme/old: register the canonical url https://github.com/acme/new`
- THEN the URL field SHALL show that the repository has moved, with the text `https://github.com/acme/new`
- AND choosing the action SHALL put `https://github.com/acme/new` in the URL field and SHALL send no request
- AND focus SHALL be on the URL field, and the URL field SHALL show no error
- AND the entered name SHALL be kept

#### Scenario: WEB-REPO-13.03 -- A verified repository links to its registration

- GIVEN the `Verified` registration `tools` with the ID `r-7` for `https://github.com/acme/tools`
- WHEN a user registers `https://github.com/acme/tools`, and the API returns `409` whose `reason` is `repository_url_conflict: https://github.com/acme/tools`
- THEN the console SHALL send one list request whose `search` is `url ilike 'https://github.com/acme/tools' and verification_state = 'Verified'` with `size=1`
- AND when the user can see `tools`, the form alert SHALL say that the repository already has a verified registration, with a link named `tools` to `/repositories/r-7`
- AND when the list returns no row, because `tools` is not visible to the user (PLAT-DATA-41), or the list request fails, the form alert SHALL say that only the registrant, the owners, and platform admins see a registration, and the link SHALL open `/repositories?state=Verified`

#### Scenario: WEB-REPO-13.04 -- A private repository is refused in enforce

- GIVEN an instance in the mode `enforce`
- WHEN a user registers `https://github.com/acme/secret`, and the API returns `400` whose `reason` starts with `repository_not_public:`
- THEN the URL field SHALL say that the repository is not public on GitHub and that only a public repository can be registered
- AND no detail page SHALL open, and the entries SHALL be kept

#### Scenario: WEB-REPO-13.05 -- A forge outage can be retried

- GIVEN the register form with valid entries
- WHEN the API returns `503` whose `reason` starts with `forge_unavailable:`
- THEN the form alert SHALL say that GitHub did not answer and that no registration was created
- AND the submit action SHALL become a retry, and the entries SHALL be kept
- AND when the BFF returns `503` with the code `session_store_unavailable`, the form alert SHALL say that the request failed, and SHALL NOT say that GitHub did not answer

#### Scenario: WEB-REPO-13.06 -- Observe creates the registration and shows its problem

- GIVEN an instance in the mode `observe`, and the private repository `acme/secret`
- WHEN a user registers `https://github.com/acme/secret`, and the API returns `201 Created` with a `Pending` registration with `verification_reason` `RepositoryNotPublic`
- THEN the console SHALL open its detail page
- AND the page SHALL show the `info` alert of the mode `observe` and the guidance kind Repository problem (WEB-REPO-06)

---

### Requirement: WEB-REPO-14 -- Delete Action Availability and Placement

The area SHALL offer a delete action for a registration to a user who may delete it. The
console SHALL decide with one application function that has no React dependency and
that implements the delete rule of PLAT-DATA-41. The function returns true when:

- the console runs in no-auth development mode;
- the session realm roles include `platform:admin`;
- the session username is not empty and is in `owners` of the registration, compared
  exactly; or
- the session username is not empty, equals `registrant`, and `owners` is empty.

The access port of the area (WEB-REPO-09) SHALL provide the session facts to this
function. React components SHALL NOT compute the rule. The console SHALL take
`registrant` and `owners` from the registration representation of the list row or of
the detail.

**Hidden when not allowed.** For a user for whom the function returns false, the
console SHALL NOT show the delete action, in the same way as Verify now (WEB-REPO-07).
The API gives no per-registration delete capability, and the user cannot change the
rule from the console, so a disabled action would offer nothing. Hiding the action
SHALL NOT be the authorization boundary: the console SHALL show a `403` as a denied
result (WEB-REPO-16), and SHALL never hide it.

**Collection page.** The table SHALL end with an unlabeled action column
(`patterns/collection-table.md`). For a row whose registration the user may delete, the
cell SHALL hold a row action menu (PatternFly action cell with a kebab toggle) with one
item, Delete. The toggle SHALL have an accessible name that names the registration. For
a row whose registration the user may not delete, the cell SHALL be empty. The column
SHALL NOT be sortable.

**Detail page.** The header actions of the detail page (WEB-REPO-04) SHALL hold, after
the refresh control, a delete button with the PatternFly secondary danger treatment
(`variant="secondary"` with `isDanger`), only for a user who may delete the
registration. The danger primary treatment is kept for the confirm action of
WEB-REPO-15 (`patterns/destructive-action.md`). The button SHALL NOT show while the
detail is loading, not found, failed to load, or denied.

**RepositoryNotFound guidance.** For a registration whose `verification_reason` is
`RepositoryNotFound`, the next step of the guidance kind Repository problem (WEB-REPO-06,
PLAT-DATA-45 "Next steps") says to delete the registration and register the repository
again. For a user who may delete the registration, the next step SHALL include a delete
action, a link-styled button, that opens the confirmation of WEB-REPO-15. For any other
user it SHALL show the next step as text only.

Each entry point SHALL open the same confirmation (WEB-REPO-15) and SHALL give the same
results (WEB-REPO-16), as WEB-UIEX-03 requires for gateways.

The API allows a delete without `gateway:creator` (PLAT-DATA-41, "Delete without
`gateway:creator`"), but the area keeps the access gate of WEB-REPO-01. Thus an owner
who holds neither `gateway:creator` nor `platform:admin` does not see the area, and so
does not see the delete action.

#### Scenario: WEB-REPO-14.01 -- An owner sees the delete action on the row and the detail page

- GIVEN the `Verified` registration `tools` with `owners` `[maint-1]` and `registrant` `user-a`
- WHEN maint-1, who holds `gateway:creator`, opens the collection page and then the detail page of `tools`
- THEN the row of `tools` SHALL have a row action menu whose toggle names `tools`, with a Delete item
- AND the detail page header SHALL show the delete button after the refresh control

#### Scenario: WEB-REPO-14.02 -- A platform admin who is not an owner sees the delete action

- GIVEN the `Verified` registration `tools` with `owners` `[maint-1]`
- WHEN user-p, who holds `platform:admin` and is not in `owners`, opens the collection page and the detail page
- THEN the row of `tools` and the detail page SHALL show the delete action

#### Scenario: WEB-REPO-14.03 -- The registrant loses the action when the registration gets owners

- GIVEN the `Pending` registration R1 with `registrant` `user-a` and no `owners`
- WHEN user-a opens the collection page
- THEN the row of R1 SHALL show the delete action
- AND after R1 is `Verified` with `owners` `[maint-1]`, and user-a is not in `owners`, the row and the detail page of R1 SHALL show no delete action to user-a

#### Scenario: WEB-REPO-14.04 -- Any other user sees no delete action

- GIVEN the `Pending` registration R1 with `registrant` `user-a` and no `owners`, and the `Verified` registration `tools` with `owners` `[maint-1]`
- WHEN user-b, a `gateway:creator` who is neither a registrant nor an owner, opens the collection page and each detail page
- THEN the rows of R1 and `tools` SHALL have empty action cells
- AND neither detail page SHALL show a delete button

#### Scenario: WEB-REPO-14.05 -- The RepositoryNotFound guidance links to the delete action

- GIVEN the `Unverified` registration R1 with `verification_reason` `RepositoryNotFound` and `owners` `[maint-1]`
- WHEN maint-1 opens the detail page of R1
- THEN the next step SHALL say to delete the registration and register the repository again, with a delete action that opens the confirmation of WEB-REPO-15
- AND when user-b, who may not delete R1, opens the page, the next step SHALL be text with no delete action

---

### Requirement: WEB-REPO-15 -- Delete Confirmation

The delete action SHALL open a confirmation modal that follows the destructive action
pattern (`patterns/destructive-action.md`, WEB-GLIS-20): a small PatternFly `Modal` with
the shared `AlertModalHeader` of `packages/gateway-management-ui` (a warning icon to the
left of the title), a confirm action with the danger treatment that names the action,
and Cancel as the safe action with the link treatment. The console SHALL compose this
modal from these existing components, as the gateway and platform service account
deletes do (WEB-UIEX-03, WEB-PSA-15), and SHALL NOT add a new shared modal component.

**Content.** The title SHALL name the registration (`name`). The body SHALL show:

1. the repository: the value of the Repository column of WEB-REPO-03 (`forge_full_name`,
   or the path of `url` without the leading `/`), and the verification state through
   WEB-REPO-05;
2. that the delete cannot be undone, and that to use the repository again a user
   registers it again and the repository verifies the new registration;
3. what the delete removes, from `imported_resources` of the registration
   (PLAT-DATA-46), as the table "Impact" below states; and
4. for the typed confirmation, its instruction and its text field (below).

**Impact.** The console SHALL read `imported_resources` from the detail query of the
registration (WEB-REPO-08). When the modal opens from a row, the console SHALL load the
detail, or use it from the cache when it is fresh. The API server carries
`imported_resources` only for a caller who may delete the registration (PLAT-DATA-46,
"Visibility of what a delete removes"), so it can be absent when the registration that
the console holds is out of date, for example after its owners changed.

| Condition | Content |
| --- | --- |
| The detail is loading | A named spinner in place of the impact. The confirm action is disabled. |
| The detail request failed | An inline danger alert that says the console could not load what the delete removes, with a retry action. The confirm action is disabled. |
| `imported_resources` is absent from the detail | Text that says the console cannot tell which imported resources the delete removes. The typed confirmation applies. |
| `delete_refusal` is present | A warning alert that says the registration cannot be deleted now because it is in use, with the text of `delete_refusal` as its detail, and that says to remove those agent runtimes, or to give those gateways another owner, first. It is the same alert as the `409` `repository_in_use` result of WEB-REPO-16. The modal SHALL also show the other rows of this table that apply, SHALL have no text field, and the confirm action SHALL be disabled and focusable (`aria-disabled`), with the alert text as its accessible description. Source: a delete that is known to be blocked shows the block before the user confirms (`web-console/platform-service-accounts.spec.md`, WEB-PSA-15). |
| `total` is `0` | Text that says that no resource was imported from this repository, so the delete removes only the registration. |
| `total` is more than `0` | Text with `total` that says these resources imported from the repository are removed. A list of each Kind in `counts` with its count and its localized Kind label. The names in `gateways`, with the text that each gateway is removed from its cluster with its sandboxes. The names in `platform_service_accounts`, with the text that CI jobs that use these platform service accounts stop working. After each name, the source file links of WEB-UIEX-10, built from the matching object of `sources` and the registration that the detail query holds; a name with no matching object in `sources` shows no path or links. When a count is larger than the number of names, the text that says how many more there are. |
| `registered_ci_trusts` is more than `0` | In the mode `enforce`: text with the count that says that these CI trusts, which are linked to this registration, are refused and stop working. In the mode `observe`: text with the count that says these CI trusts keep working now and that the mode `enforce` would refuse them (PLAT-DATA-42, PLAT-DATA-46 "Other effects"). |

The impact SHALL be a list that assistive technology reads in full; the names SHALL be
text nodes.

**Typed confirmation.** The delete stops more than the registration when `total` is
more than `0`, when `imported_resources` is absent, or when the instance is in the mode
`enforce` and `registered_ci_trusts` is more than `0` (those CI trusts are refused).
In each of these cases, unless `delete_refusal` is present, the confirmation SHALL ask
the user to type the repository path, the value of item 1 above, before the confirm
action is enabled. The modal SHALL show the repository path as selectable text, and a text
field with a visible label that tells the user to type it. The entry matches when it
equals the repository path exactly, letter case included, after the console removes
leading and trailing whitespace. Until it matches, the confirm action SHALL be disabled
and SHALL stay focusable (`aria-disabled`), with the instruction as its accessible
description (WEB-PSA-08). The console SHALL NOT pre-fill the field. In every other
case without `delete_refusal` (`total` is `0`, and no linked CI trust is refused), the
modal SHALL have no text field, and the confirm action SHALL be enabled. Source: the
work item of this change prescribes the typed confirmation for a delete that removes
imported resources; a linked CI trust that the mode `enforce` refuses is a dependent
resource that also stops working. This extends `patterns/destructive-action.md`, which
explains "dependent resources or irreversible consequences" and keeps a specific
confirm action.

**Submitting.** While the delete request is in flight, the confirm action SHALL show its
loading state, the console SHALL NOT accept another submission, and the modal SHALL NOT
close (WEB-UIEX-03). Cancel and the close control SHALL be disabled during that time.

#### Scenario: WEB-REPO-15.01 -- A registration with imported resources needs the typed name

- GIVEN an instance in the mode `enforce`, and the `Verified` registration `hs` for `openshift-online/hypershell` with `imported_resources` `total` `3`, `counts` `{"CITrust": 1, "Gateway": 1, "PlatformServiceAccount": 1}`, `gateways` `["gw-a"]`, `platform_service_accounts` `["fullsend-hosted"]`, and `registered_ci_trusts` `0`
- WHEN an owner of `hs` opens its delete confirmation
- THEN the modal SHALL say that the 3 resources imported from this repository are removed, list 1 CI trust, 1 gateway, and 1 platform service account, name `gw-a` as removed with its sandboxes, and say that CI jobs that use `fullsend-hosted` stop working
- AND the confirm action SHALL be disabled until the user types `openshift-online/hypershell`
- AND typing `OpenShift-Online/HyperShell` SHALL NOT enable it

#### Scenario: WEB-REPO-15.02 -- A registration with no imported resources has one confirm action

- GIVEN the `Pending` registration R1 for `acme/app` with `imported_resources` `total` `0` and `registered_ci_trusts` `0`
- WHEN its registrant opens the delete confirmation
- THEN the modal SHALL name R1, show `acme/app` and the Pending state, and say that the delete removes only the registration
- AND the modal SHALL have no text field, and the confirm action SHALL be enabled

#### Scenario: WEB-REPO-15.03 -- The confirmation from a row loads the impact first

- GIVEN the collection page, and the registration R1 whose detail is not in the cache
- WHEN the user chooses Delete in the row action menu of R1
- THEN the modal SHALL show a named spinner in place of the impact, with the confirm action disabled, until the detail of R1 loads
- AND when the detail request fails, the modal SHALL show the danger alert with a retry action, and the confirm action SHALL stay disabled

#### Scenario: WEB-REPO-15.04 -- Linked CI trusts in observe

- GIVEN an instance in the mode `observe`, and the `Verified` registration R1 with `imported_resources` `total` `0` and `registered_ci_trusts` `2`
- WHEN an owner opens the delete confirmation of R1
- THEN the modal SHALL say that 2 CI trusts keep working now and that the mode `enforce` would refuse them
- AND the modal SHALL have no text field

#### Scenario: WEB-REPO-15.05 -- Linked CI trusts in enforce need the typed name

- GIVEN an instance in the mode `enforce`, and the `Verified` registration R1 for `acme/app` with `imported_resources` `total` `0` and `registered_ci_trusts` `2`
- WHEN an owner opens the delete confirmation of R1
- THEN the modal SHALL say that 2 CI trusts linked to this registration are refused and stop working
- AND the confirm action SHALL be disabled until the user types `acme/app`

#### Scenario: WEB-REPO-15.06 -- A delete that would be refused shows the refusal before confirmation

- GIVEN the registration R1 for `acme/app` with `imported_resources` `total` `1` and `delete_refusal` `R1 is referenced by agent runtimes reviewer (ar-1).`
- WHEN an owner of R1 opens its delete confirmation
- THEN the modal SHALL show a warning alert that says R1 cannot be deleted now because it is in use, with the text `R1 is referenced by agent runtimes reviewer (ar-1).`
- AND the modal SHALL have no text field, the confirm action SHALL be disabled and focusable, and Cancel SHALL close the modal
- AND the console SHALL send no delete request

#### Scenario: WEB-REPO-15.07 -- Each listed resource links to its file

- GIVEN the registration `hs` of WEB-REPO-15.01, with `forge_full_name` `openshift-online/hypershell` and `forge_default_branch` `main`, and `sources` with `gw-a` (`source_path` `.hypershell/gateway.yaml`, `source_commit_sha` C1) and `fullsend-hosted` (an empty `source_path`, `source_commit_sha` C1)
- WHEN an owner of `hs` opens its delete confirmation
- THEN `gw-a` SHALL be followed by `.hypershell/gateway.yaml`, a link that views it at C1, and a link that edits it on `main`
- AND `fullsend-hosted` SHALL be followed by the text that no file of the repository declares it, and a link that views `.hypershell` at C1
- AND the console SHALL send no request other than the detail request of `hs`
- AND the typed confirmation SHALL be unchanged

---

### Requirement: WEB-REPO-16 -- Delete Result

The console SHALL send the delete request (`DELETE /api/hypershell/ext/repositories/{id}`)
when the user chooses the enabled confirm action, and SHALL handle each response as
follows. In every row other than `204` and `404`, the modal SHALL stay open, SHALL keep
the typed entry, and SHALL show the result in an inline alert at the top of the modal
body.

| Response | Result |
| --- | --- |
| `204 No Content` | Close the modal. Remove the detail query of the registration and invalidate the list queries (WEB-REPO-08). Show a success toast that names the registration, and, when `imported_resources.total` was more than `0`, says that its imported resources were removed (`patterns/operation-result.md`). From the collection page, the row disappears after the list refetch. From the detail page, the console SHALL open the collection page and show the toast there. |
| `409` `repository_in_use` | A warning alert that says the registration was not deleted because it is in use, and that nothing changed. The alert SHALL show the text of the API `reason` after the prefix as its detail, which names each blocking agent runtime (by name and ID) or platform service account (PLAT-DATA-46), and SHALL say to remove those agent runtimes, or to give those gateways another owner, before the delete. The confirm action SHALL be disabled, and Cancel becomes the only action. The console SHALL refetch the registration. This result applies also when the impact had no `delete_refusal`, because the state changed after the read. |
| `403 Forbidden` | A danger alert with the denied message, which says that the owners of the registration and platform admins can delete it, and its registrant while it has no owners, and that nothing changed. The confirm action SHALL be disabled. The console SHALL refetch the registration and the list, so that the delete action follows the current owners. |
| `404 Not Found` | The registration no longer exists or is not visible to the user. Close the modal, remove the detail query, invalidate the list queries, and show an info toast that says the registration was already deleted. From the detail page, the console SHALL open the collection page and show the toast there. |
| `503` `repository_delete_incomplete` | A danger alert that says the registration was not deleted and that the delete possibly removed some of its imported resources, with the text of the API `reason` after the prefix as its detail. The confirm action SHALL become a retry. The console SHALL refetch the registration, so that the impact shows what remains. |
| Any other failure, including a `409` or `503` with another API error code or with none | A danger alert that says the request failed and that the registration was not deleted. The confirm action SHALL become a retry. |
| No response (network failure or timeout) | A warning alert that says the registration may have been deleted. The console SHALL refetch the registration and the list. The confirm action SHALL stay available; a retry of a delete that was applied gets the `404` row. |

The console SHALL render each API `reason`, and `delete_refusal`, only as React text,
never as markup, and SHALL build no link from them. The `204` and `404` toasts SHALL use
the live toast alert group of
the area, SHALL close manually, SHALL time out, and SHALL NOT take focus. The console
SHALL pass the toast to the collection page through navigation state, and SHALL clear
that state when the toast is dismissed (`patterns/operation-result.md`, WEB-PSA-15).

#### Scenario: WEB-REPO-16.01 -- An owner deletes a registration from the collection page

- GIVEN the `Verified` registration `tools` with `owners` `[maint-1]` and `imported_resources` `total` `0`
- WHEN maint-1 chooses Delete in the row action menu of `tools`, confirms, and the API returns `204 No Content`
- THEN the modal SHALL close, and a success toast SHALL name `tools`
- AND the list SHALL be refetched, and the row of `tools` SHALL disappear

#### Scenario: WEB-REPO-16.02 -- A delete from the detail page returns to the collection page

- GIVEN the detail page of the `Pending` registration R1 of user-a, which has no owners and no imported resource
- WHEN user-a confirms the delete, and the API returns `204 No Content`
- THEN the console SHALL open `/repositories` and show the success toast that names R1 there
- AND the console SHALL NOT request the detail of R1 again

#### Scenario: WEB-REPO-16.03 -- A registration in use is not deleted

- GIVEN the registration R1, and the `AgentRuntime` `reviewer` with the ID `ar-1` whose `repository_id` names R1
- WHEN an owner of R1 confirms the delete, and the API returns `409` whose `reason` is `repository_in_use: R1 is referenced by agent runtimes reviewer (ar-1).`
- THEN the modal SHALL stay open with a warning alert that says R1 was not deleted because it is in use, with the text `R1 is referenced by agent runtimes reviewer (ar-1).`
- AND the confirm action SHALL be disabled, and the row of R1 SHALL stay

#### Scenario: WEB-REPO-16.04 -- An already deleted registration refreshes the list

- GIVEN the collection page shows the registration R1, and another user deleted R1
- WHEN the registrant of R1 confirms its delete, and the API returns `404 Not Found`
- THEN the modal SHALL close, and an info toast SHALL say that R1 was already deleted
- AND the list SHALL be refetched

#### Scenario: WEB-REPO-16.05 -- An incomplete delete can be retried

- GIVEN the registration R1 with imported resources, and the typed repository path entered
- WHEN the user confirms, and the API returns `503` whose `reason` starts with `repository_delete_incomplete:`
- THEN the modal SHALL show a danger alert that says R1 was not deleted and that the delete possibly removed some imported resources, with the reason text
- AND the confirm action SHALL become a retry, the typed entry SHALL be kept, and the console SHALL refetch R1
- AND when the BFF returns `503` with the code `session_store_unavailable`, the alert SHALL say that the request failed, and SHALL NOT say that the delete possibly removed imported resources

#### Scenario: WEB-REPO-16.06 -- A reason with markup is text

- WHEN the delete returns `409` whose `reason` is `repository_in_use: R1 is referenced by agent runtimes <b>x</b> (ar-1).`
- THEN the alert SHALL show the literal text `<b>x</b>`, and the page SHALL contain no `b` element from it

---

### Requirement: WEB-REPO-17 -- Import Status on the Detail Page

The detail page SHALL show the import status of the registration in an Import section,
between the Verification section and the Details section (WEB-REPO-04). The import
status is the read-only `status` of the `Repository`. The `RepositoryReconciler` writes
in it one line for each import refusal and import error of the last import pass that
wrote it, or the one content line of a pass that could not read or render the content,
and the empty string when that pass found none (PLAT-PSA-27, "Status format" and "Import errors").
`hsctl get repository` shows the same value (CLI-EXT-03). The console SHALL treat an
absent or `null` `status` as the empty value, because the reconciler writes the value
only when it changes (PLAT-PSA-27). The section SHALL take the value from the detail
query (WEB-REPO-08) and SHALL make no other request.

**Lines.** One application function with no React dependency SHALL parse the value
(WEB-REPO-09):

1. Split the value at each line feed. Remove one carriage return at the end of a line.
   Skip a line that is empty or has only white space.
2. A line is recognized when it has the form `<subject>: <reason>: <detail>`.
   `<subject>` ends at the first `: ` of the line, and is `<Kind>` or `<Kind>/<name>`:
   `<Kind>` is an ASCII letter followed by ASCII letters and digits, and `<name>` is one
   or more characters other than white space, `:`, and `/`. `<reason>` ends at the next
   `: `, and is a lowercase ASCII letter followed by lowercase ASCII letters, digits,
   and `_`. `<detail>` is the rest of the line, and is not empty.
3. Every other line is unrecognized. The function SHALL keep it whole, as text.

The function SHALL return every line that step 1 does not skip, in the order of the
value. Every line form of PLAT-PSA-27 is recognized: an account line
(`PlatformServiceAccount/<name>`), a phase line (`PlatformServiceAccount`), and a content
line (`Repository`).

**Severity.** A recognized line whose `<reason>` is `import_error` SHALL have the
`danger` severity. Every other line SHALL have the `warning` severity, also a line with
a reason that the console does not know and an unrecognized line. Every line of the
value reports a problem (PLAT-PSA-27), so no line SHALL be shown as healthy or as
information (`foundations/status-vocabulary.md`).

**Reasons.** The console SHALL have a localized short label and a one-sentence
explanation for each reason of PLAT-PSA-27 ("Reporting" and "Import errors"), mapped in
one place:

| Reason | The explanation says |
| --- | --- |
| `invalid_manifest` | The manifest breaks the rules of PLAT-PSA-26, for example a required field is missing or a field is not defined. |
| `foreign_repository` | A federated credential trusts another repository, or a provider of another forge; a repository declares an identity only for its own CI. |
| `invalid_owner` | An entry of `spec.owners` is not a HyperShell user, or is the user of an account. |
| `name_taken` | An account with this name exists that this registration did not import, and HyperShell does not take it over. |
| `repository_not_verified` | This registration may not import, so HyperShell imports none of its accounts. |
| `invalid_content` | A declared field is not valid. |
| `field_not_supported_by_provider` | A federated credential uses a subject key that the forge of its provider does not define. |
| `event_not_allowed` | A federated credential lists an event that HyperShell does not allow. |
| `not_default_branch_root` | The declaration is not in the `.hypershell` directory of the default branch that the forge reports. |
| `prune_refused` | The declaration was removed, but the account is the only owner of a gateway, so HyperShell disabled the account and kept it. |
| `import_error`, subject `Repository` | HyperShell could not read or render the content of the repository, so the import pass imported and removed nothing; HyperShell reads the content again at the next import pass. |
| `import_error`, another subject | A call of the import failed; HyperShell tries again at the next import pass. |

A recognized line with another reason SHALL show the raw reason as its label, with an
explanation that the console does not know the reason (the precedent of WEB-REPO-05).

**Presentation.** The section SHALL have a heading at the level of the other sections of
the page and the element ID `import`, the target of WEB-REPO-18. Its content SHALL
depend on the lines and on `import_allowed` (PLAT-DATA-38):

| Lines | `import_allowed` | Content |
| --- | --- | --- |
| One or more | `true`, or absent | One alert for each line |
| One or more | `false` | The text of a refused import, then one alert for each line |
| None | `true` | Text that no import problem is reported |
| None | `false` | The text of a refused import |
| None | Absent | The `unknown` appearance of the shared status component, with text that the console cannot tell whether the registration imports (`foundations/content-and-data.md`) |

- **Alert.** Each line SHALL be one inline alert (PatternFly `Alert`, `isInline`), in the
  order of the lines, with the variant of its severity, and with no close action,
  because it shows stored server state. For a recognized line, the title SHALL name the
  subject (`<name>` when the subject has one, and `<Kind>` otherwise) and the short
  label of the reason. The body SHALL show the raw `<reason>` in a compact PatternFly
  `Label`, the explanation of the reason, and `<detail>`. For an unrecognized line, the
  title SHALL say that the console does not recognize the form of the line, and the body
  SHALL show the whole line.
- **Text of a refused import.** Text that the registration does not import now, and that
  the Verification section above says what it needs (PLAT-DATA-38, PLAT-DATA-44).
- **No problem.** The text SHALL say only that no import problem is reported. It SHALL
  NOT say that resources were imported, and SHALL name no commit: the value is also
  empty before the first import pass and for a repository that declares nothing, and
  the API carries no commit of the last import pass. The Details section shows the
  verified commit (WEB-REPO-04).

The console SHALL render each part of a line (`<Kind>`, `<name>`, `<reason>`,
`<detail>`) and each unrecognized line only as React text, never as markup, Markdown, or
a link. It SHALL show `<detail>` and an unrecognized line in full, with no truncation;
a long value SHALL wrap, also inside a word, so that the page has no horizontal scroll.

**Fragment.** When the detail page opens with the URL fragment `#import`, the page SHALL
scroll the Import section into view and move focus to its heading once, when the
registration first renders. A refetch SHALL NOT move focus again. In the loading, not
found, load error, and access denied states (WEB-REPO-04), the fragment SHALL have no
effect.

Sources for the states that the work item does not show: the missing-value rule
(`foundations/content-and-data.md`) for an absent `import_allowed`, the unknown and
severity rules of `foundations/status-vocabulary.md`, the unknown reason of WEB-REPO-05,
and the import gate of PLAT-DATA-38 and the refusal 5 of PLAT-PSA-27 for a refused
import.

**States and visibility.** The section SHALL render only when the detail page renders
the registration, and SHALL make no request of its own. In the loading, load error, not
found, and access denied states of WEB-REPO-04, the page SHALL show that state and no
Import section (resolved gap of the spec review of #1464, source WEB-REPO-04,
WEB-REPO-08). The import status SHALL come only from the list and detail responses,
which apply the `Repository` access rule, so only a caller who can read the
registration sees it (resolved gap of the spec review of #1464, source PLAT-DATA-41,
WEB-REPO-08).

#### Scenario: WEB-REPO-17.01 -- No problem is reported

- GIVEN the `Verified` registration R1 with `import_allowed` `true` and the `status` `""`, and the registration R2 with `import_allowed` `true` and no `status` in the response
- WHEN its registrant opens the detail page of R1 or of R2
- THEN the Import section SHALL say that no import problem is reported, and SHALL show no alert
- AND it SHALL NOT say that resources were imported, and SHALL name no commit

#### Scenario: WEB-REPO-17.02 -- One refusal

- GIVEN the registration R1 with the `status` `PlatformServiceAccount/ci-bot: invalid_owner: spec.owners entry "ghost" is not a user in the realm directory`
- WHEN an owner of R1 opens the detail page
- THEN the Import section SHALL show one `warning` alert whose title names `ci-bot` and the short label of `invalid_owner`
- AND its body SHALL show the label `invalid_owner`, the explanation of `invalid_owner`, and the text `spec.owners entry "ghost" is not a user in the realm directory`

#### Scenario: WEB-REPO-17.03 -- Several lines keep their order

- GIVEN the registration R1 with the `status` of two lines, `PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)` and `PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required`
- WHEN its registrant opens the detail page
- THEN the Import section SHALL show two alerts in this order: a `danger` alert whose title names `PlatformServiceAccount` and the short label of `import_error`, with the detail `list CI providers failed (DeadlineExceeded)`, and a `warning` alert for `ci-bot` and `invalid_manifest`

#### Scenario: WEB-REPO-17.04 -- Content that the import could not read

- GIVEN the registration R1 with `import_allowed` `true` and the `status` `Repository: import_error: fetch failed at 4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39: no files found under import path ".hypershell" in acme/app@[redacted]`
- WHEN its registrant opens the detail page
- THEN the Import section SHALL show one `danger` alert whose title names `Repository` and the short label of `import_error`
- AND its explanation SHALL say that HyperShell could not read or render the content of the repository and reads it again at the next import pass
- AND its detail SHALL be the text `fetch failed at 4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39: no files found under import path ".hypershell" in acme/app@[redacted]`

#### Scenario: WEB-REPO-17.05 -- Unknown lines are kept as text

- GIVEN the registration R1 with the `status` of two lines, `PlatformServiceAccount/ci-bot: quota_exceeded: too many accounts` and `import paused by an operator`
- WHEN its registrant opens the detail page
- THEN the first alert SHALL be a `warning` alert with the label `quota_exceeded` and the explanation that the console does not know the reason
- AND the second alert SHALL be a `warning` alert that says the console does not recognize the form of the line, with the text `import paused by an operator`
- AND no line SHALL be shown as healthy or left out

#### Scenario: WEB-REPO-17.06 -- A detail with markup is text

- GIVEN the registration R1 with the `status` `PlatformServiceAccount/ci-bot: invalid_content: <img src=x onerror=alert(1)> is not valid`
- WHEN its registrant opens the detail page
- THEN the alert SHALL show the literal text `<img src=x onerror=alert(1)> is not valid`
- AND the page SHALL contain no `img` element from it

#### Scenario: WEB-REPO-17.07 -- A long detail wraps at a narrow width

- GIVEN the registration R1 with one `import_error` line whose detail has 300 characters, among them a run of 120 characters with no space
- WHEN its registrant opens the detail page at a viewport width of 320 CSS pixels
- THEN the alert SHALL show the whole detail, wrapped inside the viewport
- AND the page SHALL have no horizontal scroll

#### Scenario: WEB-REPO-17.08 -- A refused import

- GIVEN the `Pending` registration R1 with `import_allowed` `false` and the `status` `PlatformServiceAccount/ci-bot: repository_not_verified: <detail>`
- WHEN its registrant opens the detail page
- THEN the Import section SHALL say that R1 does not import now and that the Verification section says what it needs, followed by one `warning` alert for `ci-bot` and `repository_not_verified`
- AND for the `Pending` registration R2 with `import_allowed` `false` and the `status` `""`, the section SHALL show only that text, and SHALL NOT say that no import problem is reported

#### Scenario: WEB-REPO-17.09 -- The section follows the states of the detail page

- GIVEN the registration R1 with a one-line `status`
- WHEN the detail request of R1 is pending, fails with `503`, or returns `404` because the user may not read R1 (PLAT-DATA-41)
- THEN the page SHALL show the loading, load error, or not found state of WEB-REPO-04, and no Import section and no part of the `status`
- AND when R1 renders, the console SHALL have made the detail request of R1 and no other request for its import status (resolved gap of the spec review of #1464, source WEB-REPO-04, WEB-REPO-08, PLAT-DATA-41)

---

### Requirement: WEB-REPO-18 -- Import Problems in the Collection

The collection table SHALL show the import problems of each row in the Import problems
column (WEB-REPO-03). The value is the number of lines that the parser of WEB-REPO-17
returns for the `status` of the row in the list response, so that it needs no other
request. It describes one field of one row; it is not a tally of fetched rows
(UIS-PERF-02 rule 5).

| Lines | Presentation |
| --- | --- |
| None | A localized "none" value as text, with no status icon |
| One or more | The shared status component, with the `danger` appearance when one of the lines has the `danger` severity of WEB-REPO-17 and the `warning` appearance otherwise (the highest severity, `foundations/status-vocabulary.md`), and the localized count, with an ICU plural form, as its visible text. The status SHALL be a link to the Import section of the detail page: `/repositories/{id}#import` (WEB-REPO-17, "Fragment"). |

The accessible name of the link SHALL start with its visible text and SHALL name the
registration (WEB-REPO-10). The column SHALL NOT be sortable (WEB-REPO-03), and the
console SHALL NOT filter rows by it, because the API has no search field for it.

The column SHALL add no state of its own: while the collection loads, is empty, or
fails, the page SHALL show the collection states of WEB-REPO-03 (resolved gap of the
spec review of #1464, source WEB-REPO-03, `patterns/collection-table.md`).

#### Scenario: WEB-REPO-18.01 -- The column counts the lines of each row

- GIVEN the registration `app` with the `status` `PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)` and `PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required`, the registration `tools` with the `status` `""`, and the registration `docs` with no `status` in the response
- WHEN their registrant opens the collection page
- THEN the row of `app` SHALL show the `danger` appearance with the count 2, as a link to `/repositories/{app id}#import` whose accessible name starts with the count text and names `app`
- AND the rows of `tools` and `docs` SHALL show the "none" value with no status icon

#### Scenario: WEB-REPO-18.02 -- A refusal only gives the warning appearance

- GIVEN the registration `app` with the one-line `status` `PlatformServiceAccount/ci-bot: name_taken: <detail>`
- WHEN its registrant opens the collection page
- THEN the row of `app` SHALL show the `warning` appearance with the count 1

#### Scenario: WEB-REPO-18.03 -- The count opens the Import section

- GIVEN the collection page with the row of `app` of WEB-REPO-18.01
- WHEN the user activates its count link with the keyboard
- THEN the console SHALL open the detail page of `app` with the fragment `#import`
- AND once `app` renders, the Import section SHALL be in view with focus on its heading, and SHALL show the two alerts of WEB-REPO-17.03

#### Scenario: WEB-REPO-18.04 -- The column adds no state of its own

- GIVEN the collection page
- WHEN the list request is pending, returns no registration, or fails
- THEN the page SHALL show the loading, empty, or load error state of WEB-REPO-03, with no Import problems cell and no count link
- AND the console SHALL make no request for the import problems of a row (resolved gap of the spec review of #1464, source WEB-REPO-03, `patterns/collection-table.md`)
