# Gateway CI Trusts Console Specification

**ID prefix:** WEB-CIT

**Date:** 2026-12-14
**Status:** Draft
**Applies to:** `packages/gateway-management-ui` (the gateway detail page, its tab list, the CI trusts tab, the shared subject presentation, and the shared resource table, status, command, and dialog components that the tab reuses), `components/web-console` (API adapter, composition root, and action catalog)
**Parent:** `web-console/gateway-list-detail.spec.md` -- gateway detail page and tab structure (WEB-GLIS-07)
**Related:** `platform/data-model.spec.md` (PLAT-DATA-25 `CITrust` and its subject keys, event rule, and validation reasons; PLAT-DATA-42 registration state); `platform/ci-trust-ext-api.spec.md` (PLAT-CITR-03 tenancy and role bound, PLAT-CITR-05 delete, PLAT-CITR-06 status and workflow hint, PLAT-CITR-10 import, PLAT-CITR-26 event allowlist and required environment, PLAT-CITR-27 CI trust options of a gateway); `security/rbac-enforcement.spec.md` (SEC-RBAC-22 per-gateway tenancy); `web-console/platform-service-accounts.spec.md` (WEB-PSA-25, the same subject presentation for a federated credential); `web-console/repository-registrations.spec.md` (WEB-REPO-02 registration routes); `web-console/architecture.spec.md` (WEB-UIEX-10 repository source links); `web-console/gateway-list-detail.spec.md` (WEB-GLIS-18 expandable rows and OpenShell role vocabulary, WEB-GLIS-21 tab loading and refresh, WEB-GLIS-22 ports and probes, WEB-GLIS-23 freshness and localization, WEB-GLIS-24 polling); `standards/ui/hexagonal-architecture.spec.md`, `standards/ui/domain-observability.spec.md`, `standards/ui/trust-performance.spec.md` (UIS-PERF-02), `standards/ui/content-localization.spec.md`, `standards/ui/accessibility.spec.md`, `standards/ui/interaction.spec.md`, `standards/ui/patternfly.spec.md`; pattern library `specs/web-console/patterns/` (`detail-tab-section`, `collection-table`, `form-section`, `destructive-action`, `inline-status`, `command-output`, `empty-state`, `error-recovery`, `operation-result`)
**Design reference:** none. No approved mockup exists for this tab, so this specification is written from the work item text, the owning platform specs, and the pattern library, and no mockup parity check applies. The story names below are the state vocabulary for this tab.

- **Tab:** Default, Repository-managed, Repository-managed source file, Repository-managed without repository access, Not ready, Provider not ready, Repository not verified, Unknown provider, Empty, Empty read-only, Read-only, Broker unavailable, Loading, Load error, No access.
- **Create:** Create GitHub, Create GitHub with events, Create GitLab, Create Forgejo, No providers, Create validation error, Create event not allowed, Create repository not registered, Create API error.
- **Delete:** Delete, Delete error.

---

## Purpose

A `CITrust` (PLAT-DATA-25) lets CI runs of one repository get short-lived tokens for
one gateway from the HyperShell CI token broker, with no stored secret. A gateway owner
or admin decides which runs it accepts: the repository, and optionally a ref, a
protected ref, a workflow, a required environment, and, for GitHub, the events whose
runs it accepts (PLAT-CITR-26). This specification defines the CI trusts tab of the
gateway detail page. In the tab, every user who can read the gateway's CI trusts sees
them, and a gateway owner or admin creates and deletes them. The tab shows the
`events` and `environment` keys of each trust, including the line "requires
environment `<name>`", and the create dialog sets them.

The tab is a presentation and workflow layer over the `CITrust` API and the CI trust
options of a gateway (PLAT-CITR-27). It adds no authorization logic; the API server is
authoritative.

## Terminology

- **CI trust** is the console name for a `CITrust`. The console SHALL NOT call it a
  service account or a credential.
- **CI provider** is a `CIProvider`, a CI OIDC issuer that the platform registered
  (PLAT-DATA-24). Gateway users choose one; they do not manage them.
- **Subject** is the claim matcher of a CI trust (PLAT-DATA-25).
- **Required environment** is the `environment` subject key: the environment that the
  CI job must run in (PLAT-CITR-26).
- **Accepted events** are the GitHub events whose runs the trust accepts: its `events`
  list, or the default `push`, `schedule`, and `workflow_dispatch` when the list is not
  set (PLAT-DATA-25, "Event rule").
- **Repository-managed trust** is a CI trust that the `.hypershell` import of a
  `Repository` wrote (`repository_id` is set, PLAT-CITR-10).

## Data Sources

Every value, list, and count in the tab comes from the API (UIS-PERF-02).

| View element | Source | Page size |
| --- | --- | --- |
| CI trust rows and total | `GET /api/hypershell/ext/ci_trusts` with `search` `gateway_id = '<gateway id>'`, `orderBy` `name asc`, `page`, and `size` (`total`) | 20 by default; options 10, 20, 50, 100 |
| Provider name and forge of each row, provider readiness, create choices, management capability, grantable roles, and broker availability | `GET /api/hypershell/ext/ci_trusts/options?gateway_id=<gateway id>` (PLAT-CITR-27) | Not paged; at most 100 providers, with `providers_total` |
| Source file links of an expanded repository-managed row (WEB-CIT-06, WEB-UIEX-10) | `source_path` and `source_commit_sha` of the row, and `GET /api/hypershell/ext/repositories/{repository_id}` through `getRepositoryLinkContext`, only while the row is expanded; one request for each `Repository`, shared by its rows | Not applicable |
| Create | `POST /api/hypershell/ext/ci_trusts` | Not applicable |
| Delete | `DELETE /api/hypershell/ext/ci_trusts/{id}` | Not applicable |

The console SHALL NOT call `GET /api/hypershell/ext/ci_providers`: that API needs
`ci-federation:admin` or `platform:admin` (SEC-RBAC-21), and the options endpoint
gives a gateway user the provider fields that the tab needs.

## Requirements

### Requirement: WEB-CIT-01 -- CI Trusts Tab

The gateway detail page SHALL show a sixth tab, CI trusts, after the Policies tab
(WEB-GLIS-07, WEB-GLIS-26), with the `?tab=` value `ci-trusts`. The tab SHALL be shown
to every user who can open the gateway detail page, in every gateway phase, because
CI trusts are records that the API serves in every phase.

The tab SHALL follow `patterns/detail-tab-section.md`: a section heading, a short
description, and a refresh button, then the notices, then the collection. The
description SHALL say that CI runs of a repository whose OIDC token matches a CI trust
get short-lived tokens for this gateway from the CI token broker, with no stored
secret. It SHALL also say that a GitHub trust with no event list accepts only push,
scheduled, and manually dispatched runs (`push`, `schedule`, `workflow_dispatch`), and
that `pull_request_target` runs never get a token (PLAT-DATA-25, "Event rule";
PLAT-CITR-17).

The tab SHALL mount on entry and unmount on exit, and SHALL request the trust list and
the options only while it is active (WEB-GLIS-21). Its refresh button SHALL refetch the
trust list and the options, and no query of another tab.

#### Scenario: WEB-CIT-01.01 -- The tab follows Policies and loads only when active

- GIVEN a user who holds `gateway:viewer` on gw-1
- WHEN the user opens the gateway detail page of gw-1 without a `?tab=` parameter
- THEN the tab list SHALL show CI trusts after Policies
- AND the console SHALL send no request to `/api/hypershell/ext/ci_trusts` until the user opens the CI trusts tab
- AND opening it SHALL set `?tab=ci-trusts` and send one list request with `size=20` and one options request for gw-1

---

### Requirement: WEB-CIT-02 -- CI Trust Table

The tab SHALL list the gateway's CI trusts in the shared resource table
(`patterns/collection-table.md`), ordered by `name` ascending on the server, with
pagination above and below the table and the page sizes of "Data Sources". The tab
keeps no table state in the URL other than `?tab=`. It has no search or filter, because
it lists the trusts of one gateway.

The table SHALL have these columns, in this order:

| Column | Value |
| --- | --- |
| Name | `name` as literal text |
| Provider | The provider `name` from the options, and the localized forge label (GitHub, GitLab, or Forgejo) |
| Subject | The subject presentation of WEB-CIT-03 |
| Role | The OpenShell role label of the service accounts table (WEB-GLIS-18) for `openshell-user` and `openshell-admin`; any other value as literal text |
| Status | The status of WEB-CIT-04 |
| Source | Repository-managed (WEB-CIT-06) or Created directly |

A row whose `ci_provider_id` is not in the options' `providers` (for example, when
`providers_total` is more than 100) SHALL show the provider ID as literal text and the
localized not-available fallback for the forge (`foundations/content-and-data.md`).

Each row SHALL be expandable with the PatternFly expandable row (WEB-GLIS-18). The
expanded row SHALL show:

- the workspace (`status.workspace`) and the exchange endpoint
  (`status.exchange_endpoint`) as literal text, or the localized not-available fallback
  when the control plane has not written them;
- the workflow hint (`status.workflow_hint`) in the shared read-only command block with
  its copy action (`patterns/command-output.md`), because it is the CI snippet that the
  repository adds to its workflow (PLAT-CITR-06). When it is not set, the expanded row
  SHALL say that the snippet appears when the trust is ready;
- the registration explanation of WEB-CIT-05, when it applies; and
- for a repository-managed trust, the explanation of WEB-CIT-06.

#### Scenario: WEB-CIT-02.01 -- A row shows the trust and its workflow hint

- GIVEN gw-1 has the Ready CI trust `acme-app-ci` of the `github` provider `github-actions` with `subject.repository` `acme/app`, `role` `openshell-user`, and `status.workflow_hint` set
- WHEN a user who can read gw-1's trusts opens the CI trusts tab and expands the row
- THEN the row SHALL show `acme-app-ci`, `github-actions` with the GitHub label, the subject, the OpenShell user role, the Ready status, and Created directly
- AND the expanded row SHALL show the workflow hint in a command block whose copy action copies the exact hint

#### Scenario: WEB-CIT-02.02 -- A provider outside the options shows its ID

- GIVEN a CI trust whose `ci_provider_id` is `prov-9`, which is not in the options' `providers`
- WHEN the row renders
- THEN the Provider column SHALL show `prov-9` as literal text and the not-available fallback for the forge
- AND the Status column SHALL follow the unknown provider rule of WEB-CIT-04

---

### Requirement: WEB-CIT-03 -- Subject Presentation

The Subject column SHALL show each key that `subject` sets, as its localized claim
label and its value, one per line, in this order: `repository`, `project_path`, `ref`,
`environment`, `workflow_ref`, `ref_protected`, `events` (PLAT-DATA-25). It SHALL use
the same presentation rules as the Subject column of a federated credential
(`platform-service-accounts.spec.md`, WEB-PSA-25):

- `ref_protected` SHALL show as a localized yes or no value, never as the raw `true` or
  `false`.
- The `environment` line SHALL state, in localized text, that the trust requires the
  named environment, with the name as literal text (for example: requires environment
  `prod`), because the broker gives a token only to a job that runs in that environment
  (PLAT-CITR-26).
- The `events` line SHALL show its localized claim label and the event names as literal
  text in API order, joined with the localized list separator. Event names SHALL NOT be
  translated.
- A key that `subject` does not set SHALL NOT appear. The tab description names the
  default event list of a GitHub trust with no `events` (WEB-CIT-01). A key that the console does not know SHALL show with the key name as its
  label and its value as text, so that no part of the matcher is hidden.
- Values SHALL be text that the user can select; they SHALL NOT be links.

The CI trusts tab and the federated credentials section of WEB-PSA-25 SHALL use one
shared subject presentation component from `packages/gateway-management-ui`.

#### Scenario: WEB-CIT-03.01 -- Events and the required environment

- GIVEN a CI trust of a `github` provider whose `subject` sets `repository` `acme/app`, `environment` `prod`, and `events` `[issues, push]`
- WHEN the row renders
- THEN the Subject column SHALL show the repository line, a line that says the trust requires environment `prod`, and an events line with `issues` and `push`
- AND a trust whose `subject` sets only `repository` SHALL show only the repository line

---

### Requirement: WEB-CIT-04 -- Trust Status

The Status column SHALL use the shared status component with the treatments of
`foundations/status-vocabulary.md`, decided in one mapping function:

| Status | Condition | Treatment |
| --- | --- | --- |
| Ready | `status.exchange_endpoint` and `status.workspace` are set, and the provider in the options has `ready` `true` (PLAT-CITR-06) | Good |
| Setting up | `status.exchange_endpoint` or `status.workspace` is not set | Pending |
| Provider not ready | The status fields are set, and the provider in the options has `ready` `false` | Warning |
| Unknown | The status fields are set, and the provider is not in the options | Unknown |

The expanded row SHALL explain a status other than Ready: Setting up says that
HyperShell is setting up the trust and that CI cannot use it yet; Provider not ready
says that a platform administrator must finish the setup of the CI provider before CI
can use the trust; Unknown says that the console cannot read the provider's state.

#### Scenario: WEB-CIT-04.01 -- A new trust is Setting up until the control plane writes its status

- GIVEN a CI trust of gw-1 with no `status.exchange_endpoint` and no `status.workspace`
- WHEN the row renders
- THEN the Status column SHALL show Setting up with the pending treatment, not Ready
- AND after the control plane writes both fields and the list refetches, the row SHALL show Ready

---

### Requirement: WEB-CIT-05 -- Repository Registration

When the `repository_registration` of a CI trust is not `verified` (PLAT-DATA-42), the
Status column SHALL add a second line with the warning treatment: Repository not
verified (`repository_not_verified`) or Repository not registered
(`repository_not_registered`). An unknown value SHALL show with the unknown treatment
and the value as literal text. The expanded row SHALL say that, on an instance that
enforces repository verification, the CI token broker refuses this trust until the
repository's registration is verified, and SHALL link to the registration of
`registered_repository_id` (`/repositories/:repositoryId`) when it is set, or to the
registrations collection (`/repositories`) when it is not (WEB-REPO-02).

#### Scenario: WEB-CIT-05.01 -- An unverified repository is explained

- GIVEN a CI trust whose `repository_registration` is `repository_not_verified` and whose `registered_repository_id` is R1
- WHEN the row renders and the user expands it
- THEN the Status column SHALL show a Repository not verified line with the warning treatment
- AND the expanded row SHALL link to `/repositories/R1`

---

### Requirement: WEB-CIT-06 -- Repository-Managed Trusts

A CI trust with a non-null `repository_id` SHALL show Repository-managed in the Source
column. Its expanded row SHALL say that the `.hypershell` declaration of its repository
manages the trust, that a change belongs in that declaration, and that the next import
replaces a change made elsewhere (PLAT-CITR-10). After that text, the expanded row SHALL
show the source file links of WEB-UIEX-10 for the trust (its `source_path` and
`source_commit_sha`, and its `Repository`), in the states of WEB-UIEX-10. The tab SHALL
read a `Repository` only for an expanded row, and SHALL NOT read one on load or for a
collapsed row (UIS-PERF-02). A user who cannot read the `Repository` sees the text
without a path or links. The row SHALL offer no delete action.

#### Scenario: WEB-CIT-06.01 -- A repository-managed trust has no delete action

- GIVEN gw-1 has an imported CI trust with `repository_id` R1, and the user's options have `can_manage` `true`
- WHEN the row renders
- THEN the Source column SHALL show Repository-managed
- AND the row SHALL have no delete action

#### Scenario: WEB-CIT-06.02 -- An expanded repository-managed trust links to its file

- GIVEN gw-1 has the imported CI trust `ci-main` with `repository_id` R1, `source_path` `.hypershell/base/platform/ci-trust.yaml`, and `source_commit_sha` C1, and the user is an owner of R1
- WHEN the tab loads
- THEN the console SHALL send no `Repository` request
- WHEN the user expands the row of `ci-main`
- THEN the console SHALL read R1 once
- AND the expanded row SHALL keep its text and show `.hypershell/base/platform/ci-trust.yaml`, a link that views it at C1, and a link that edits it on the default branch of R1
- AND for a gateway viewer whose read of R1 returns `404`, the expanded row SHALL show the text without a path or links

---

### Requirement: WEB-CIT-07 -- Tab States

The tab SHALL cover these states (`foundations/state-coverage.md`):

- **Loading:** while the first list or options request is in flight, a named loading
  indicator in place of the table. The heading, description, and refresh button stay
  visible.
- **Load error:** when the list request or the options request fails with a status
  other than `404`, an inline danger alert with a retry action that repeats the failed
  request (`patterns/error-recovery.md`). The section controls stay visible.
- **No access:** when the options request returns `404`, an inline info alert that says
  the user cannot view the CI trusts of this gateway, and that gateway owners, admins,
  and viewers can (SEC-RBAC-22). The console SHALL NOT show the table or the create
  action.
- **Empty:** when the list is empty, the empty state (`patterns/empty-state.md`) SHALL
  say that no CI trusts exist for this gateway and what a CI trust does. For a user whose
  options have `can_manage` `true` and `broker_available` `true`, it SHALL offer the
  create action. For any other user, it SHALL offer no action.
- **Read-only:** when the options have `can_manage` `false`, an inline info alert
  before the table SHALL say that gateway owners and admins create and delete CI
  trusts. The create action SHALL be disabled with that reason, and rows SHALL have no
  delete action.
- **Broker unavailable:** when the options have `broker_available` `false`, an inline
  info alert before the table SHALL say that the CI token broker is not available on
  this HyperShell instance, so CI trusts cannot be created here. The create action SHALL be
  disabled with that reason. Existing trusts SHALL still be listed (PLAT-CITR-26, "Ring
  safety").

#### Scenario: WEB-CIT-07.01 -- A viewer sees a read-only tab

- GIVEN a user who holds `gateway:viewer` on gw-1, and gw-1 has two CI trusts
- WHEN the user opens the CI trusts tab
- THEN the table SHALL list both trusts
- AND an info alert SHALL say that gateway owners and admins create and delete CI trusts
- AND the create action SHALL be disabled with that reason, and no row SHALL have a delete action

#### Scenario: WEB-CIT-07.02 -- An instance without the broker

- GIVEN an API server with none of the broker settings, and an owner of gw-1
- WHEN the owner opens the CI trusts tab
- THEN an info alert SHALL say that the CI token broker is not available on this instance
- AND the create action SHALL be disabled with that reason

---

### Requirement: WEB-CIT-08 -- Create CI Trust

When the options have `can_manage` `true` and `broker_available` `true`, the tab SHALL
show an enabled create action above the table. It SHALL open a modal form
(`patterns/form-section.md`) with these fields, in this order:

| Field | Shown for forge | Sends | Rule |
| --- | --- | --- | --- |
| CI provider | Every forge | `ci_provider_id` | Required. A select of the options' `providers`, each shown with its name and forge label. A provider with `ready` `false` SHALL be selectable, with helper text that the trust is not ready until a platform administrator finishes the provider setup |
| Name | Every forge | `name` | Optional. When it is empty, the request SHALL send no `name`, and the API derives one |
| Repository | `github`, `forgejo` | `subject.repository` | Required. `owner/name` |
| Project path | `gitlab` | `subject.project_path` | Required. `group/project` |
| Ref | Every forge | `subject.ref` | Optional, for example `refs/heads/main` |
| Require a protected ref | `github`, `gitlab` | `subject.ref_protected` | Optional check box. When it is checked, the request SHALL send `true`. When it is clear, the request SHALL send no `ref_protected` key |
| Workflow | `github` | `subject.workflow_ref` | Optional, the full `job_workflow_ref` value |
| Required environment | `github`, `gitlab` | `subject.environment` | Optional. Helper text SHALL say that the broker gives a token only to a job that runs in this environment, and that a GitHub Environment with required reviewers makes each run wait for approval (PLAT-CITR-26) |
| Accepted events | `github` | `subject.events` | WEB-CIT-09 |
| Role | Every forge | `role` | Required. A radio group of the options' `allowed_roles`, with the OpenShell role labels of WEB-GLIS-18. `openshell-user` SHALL be selected by default |

The request SHALL send `gateway_id` as the gateway of the page. The form SHALL show
only the fields of the selected provider's forge (PLAT-DATA-25 subject table), and the
request SHALL send only the subject keys of that forge that have a value. A field that
a change of provider hides SHALL be cleared. String values SHALL be sent without
leading or trailing white space. A required field that is empty SHALL block the submit
with an inline field error.

The form SHALL be disabled while the request is in flight, and the submit action SHALL
show progress. On success, the console SHALL close the modal, return focus to the create
action, announce the created trust in a success alert (`patterns/operation-result.md`)
that says CI can use the trust when it is ready and that the expanded row shows the
workflow snippet, and refetch the trust list.

When the options have no providers, the create action SHALL be disabled with a reason
that says no CI provider is registered on this instance and that a platform
administrator registers CI providers.

The console SHALL map an API refusal to the form, keep the form values, and keep the
modal open:

| API response | Form presentation |
| --- | --- |
| `400` whose `reason` starts with `event_not_allowed:` | Field error on Accepted events that says `pull_request_target` runs can never get a token |
| `400` whose `reason` starts with `field_not_supported_by_provider:` | Form alert that says the CI provider does not support the named subject key, with the key as literal text |
| `400` whose `reason` starts with `repository_not_registered:` | Form alert that says the repository must have a verified registration before a CI trust can name it, with a link to the registrations collection (`/repositories`) |
| Another `400` | Form alert with the API `reason` as literal text |
| `403` | Form alert that says the user can no longer create CI trusts on this gateway, or cannot grant the selected role. The console SHALL refetch the options |
| `409` | Field error on Name that says the name is already in use. When the Name field was empty, it SHALL also say that the default name for this provider and role is in use, so the user must enter a name. Source: WEB-PSA-09 (name already used on `409`, every entry kept) and WEB-GLIS-22 (`409` to conflicted) |
| Another failure | Form alert with a generic failure message and the submit action available again |

#### Scenario: WEB-CIT-08.01 -- Create a GitHub trust with a required environment and events

- GIVEN an owner of gw-1, the options of gw-1 with the `github` provider `github-actions` (ID `prov-1`), `can_manage` `true`, `broker_available` `true`, and `allowed_roles` `[openshell-user, openshell-admin]`
- WHEN the owner opens the create form, selects `github-actions`, enters `acme/app` as the repository and `prod` as the required environment, chooses the events `issues` and `workflow_run`, and submits
- THEN the console SHALL send `POST /api/hypershell/ext/ci_trusts` with `gateway_id` gw-1, `ci_provider_id` `prov-1`, `role` `openshell-user`, and `subject` with exactly `repository` `acme/app`, `environment` `prod`, and `events` `[issues, workflow_run]`
- AND on `201`, the modal SHALL close, a success alert SHALL name the trust, and the list SHALL refetch
- AND the new row SHALL show a line that says the trust requires environment `prod`

#### Scenario: WEB-CIT-08.02 -- The form follows the forge

- GIVEN the create form with the `github` provider selected and values in Workflow and Accepted events
- WHEN the user selects the `gitlab` provider `gitlab-cee`
- THEN the form SHALL show Project path in place of Repository, and SHALL hide and clear Workflow and Accepted events
- AND the request SHALL send no `workflow_ref` and no `events`

#### Scenario: WEB-CIT-08.03 -- A repository without a verified registration

- GIVEN an instance in the verification mode `enforce` and no `Verified` registration for `acme/app`
- WHEN the owner submits a create form for `acme/app`
- THEN the API SHALL return `400` with a `reason` that starts with `repository_not_registered:`
- AND the modal SHALL stay open with its values, and a form alert SHALL link to `/repositories`

#### Scenario: WEB-CIT-08.04 -- The trust name is already in use

- GIVEN an owner of gw-1, and a CI trust on gw-1 that has the default name for the provider `github-actions` and the role `openshell-user`
- WHEN the owner submits a create form for `github-actions` with an empty Name and the role `openshell-user`, and the API returns `409 Conflict`
- THEN the Name field SHALL show an error that says the name is already in use and that the default name for this provider and role is in use, so the user must enter a name
- AND the modal SHALL stay open with every value, and the create operation SHALL publish a terminal `conflicted` fact

---

### Requirement: WEB-CIT-09 -- Accepted Events Input

For a `github` provider, the Accepted events field SHALL be a radio group with two
choices:

- **Default events**, selected by default. The request SHALL send no `events` key, and
  the choice SHALL name `push`, `schedule`, and `workflow_dispatch`.
- **Choose events.** It SHALL show a multi-value text input
  (PatternFly 6 `TextInputGroup` with a `LabelGroup`) in which the user types an event
  name and adds it with Enter or a comma. A typed name that the user has not added yet
  SHALL be added when focus leaves the input, so a submit sends it and the user does not
  get an empty-list error for a name that is still in the input. Each added name SHALL
  show as a removable label whose remove control names the event in its accessible
  name. The request SHALL send the names as `subject.events` in the order that the user
  added them.

The console SHALL keep no list of GitHub events and SHALL offer no event suggestions,
because the API accepts every event name of the correct form (PLAT-DATA-25). Before it
sends the request, the console SHALL check the names against the rules of PLAT-DATA-25
and show an inline field error, without a request, when the chosen list is empty, has
more than 20 names, adds a name twice, has a name that is not 1 to 64 characters of
lowercase ASCII letters, digits, and `_` starting with a letter, or has
`pull_request_target`. The error for `pull_request_target` SHALL say that its runs can
never get a token. The API SHALL stay the authority: an API refusal maps to the form as
in WEB-CIT-08.

#### Scenario: WEB-CIT-09.01 -- pull_request_target is refused before the request

- GIVEN the create form of a `github` provider with Choose events selected
- WHEN the user adds `push` and `pull_request_target` and submits
- THEN the form SHALL show a field error on Accepted events that says `pull_request_target` runs can never get a token
- AND the console SHALL send no create request

#### Scenario: WEB-CIT-09.02 -- An event that HyperShell does not know is accepted

- GIVEN the create form of a `github` provider with Choose events selected
- WHEN the user adds `merge_group` and submits a valid form
- THEN the request SHALL send `subject.events` `[merge_group]`

#### Scenario: WEB-CIT-09.03 -- A typed name is sent without Enter

- GIVEN the create form of a `github` provider with Choose events selected and `issues` added
- WHEN the user types `workflow_run`, does not press Enter or a comma, and selects the create action
- THEN the request SHALL send `subject.events` `[issues, workflow_run]`

---

### Requirement: WEB-CIT-10 -- Delete CI Trust

For a CI trust with a null `repository_id`, when the options have `can_manage` `true`,
the row SHALL have a delete action in its actions menu. The action SHALL open the
destructive confirmation of `patterns/destructive-action.md`. The modal SHALL name the
trust and say that CI runs that match it stop getting tokens for this gateway when it
is deleted (PLAT-CITR-05). The confirming action SHALL name the delete of a CI trust.

On confirmation, the console SHALL send `DELETE /api/hypershell/ext/ci_trusts/{id}`.
On success, it SHALL close the modal, return focus to the table, announce the result,
and refetch the trust list. On `404`, it SHALL treat the trust as already deleted,
close the modal, and refetch the list. On `403`, it SHALL keep the modal open with an
alert that says the user can no longer delete CI trusts on this gateway, and SHALL
refetch the options. On another failure, it SHALL keep the modal open with an error
alert and the confirming action available again.

#### Scenario: WEB-CIT-10.01 -- Delete a trust

- GIVEN an owner of gw-1 and the CI trust `acme-app-ci` with a null `repository_id`
- WHEN the owner chooses delete on its row and confirms
- THEN the console SHALL send `DELETE /api/hypershell/ext/ci_trusts/{id}` for `acme-app-ci`
- AND on success the list SHALL refetch and no longer show `acme-app-ci`

---

### Requirement: WEB-CIT-11 -- Server-State Freshness

The tab SHALL load server state through the console's shared TanStack Query client,
with query keys that include the gateway ID and every request parameter, and with
request cancellation through abort signals.

- The list query and the options query SHALL each have a 5-second stale time
  (WEB-GLIS-21). The list query SHALL keep the previous rows while another page loads.
- While a visible row has the status Setting up, the list query SHALL refetch every 10
  seconds. It SHALL stop when no visible row is Setting up, when the tab is inactive, or
  when the browser tab is in the background (WEB-GLIS-24).
- A successful create or delete SHALL invalidate the list query.
- A failed query SHALL be retried at most once, and SHALL NOT be retried after `403` or
  `404`. Create and delete SHALL NOT be retried automatically.

#### Scenario: WEB-CIT-11.01 -- Refetch stops when the trust is ready

- GIVEN the CI trusts tab of gw-1 shows one row with the status Setting up
- WHEN the control plane writes the trust's status and the next refetch returns it
- THEN the row SHALL show Ready
- AND the console SHALL send no further timed list request while every visible row is Ready

---

### Requirement: WEB-CIT-12 -- Hexagonal Boundary, Probes, Shared Components, and Security

The tab's workflows SHALL be application-owned operations on the gateway ports of
WEB-GLIS-22, named in domain language: `listCiTrusts`, `getCiTrustOptions`,
`createCiTrust`, `deleteCiTrust`, and the `getRepositoryLinkContext` operation of
WEB-UIEX-10. The forge field rules of WEB-CIT-08, the event
checks of WEB-CIT-09, and the status mapping of WEB-CIT-04 SHALL be part of the
application core. React, TanStack Query, routing, the generated SDK, and the BFF SHALL
stay outside the application core (`standards/ui/hexagonal-architecture.spec.md`).

The API adapter SHALL map the `CITrust` endpoints and the options endpoint to domain
types, including every subject key of PLAT-DATA-25, `repository_id`, `source_path`,
`source_commit_sha`, `registered_repository_id`, `repository_registration`, and the three status fields. It
SHALL map transport errors to typed operation errors: `400` to invalid with the API
`reason`, `403` to denied, `404` to not found, and `409` to conflicted. A create that
gets `409` SHALL publish a terminal `conflicted` fact (WEB-GLIS-22).

Every operation SHALL run through the shared use-case executor, so that each invocation
publishes exactly one started fact and one terminal fact, and each API attempt publishes
its dependency facts, through the fan-out probe port
(`standards/ui/domain-observability.spec.md`). New action values SHALL be added to the
action catalog and kept in agreement with the probe schema. No probe, log, URL, or query
key SHALL contain a subject value, an event name, or the workflow hint. No `console.*`
call or vendor telemetry SHALL appear in production code.

The tab SHALL reuse existing components in this order: canonical HyperShell components,
then PatternFly 6 components. It SHALL reuse the shared resource table, the shared
status component, the shared read-only command block with its copy behavior, and the
shared destructive confirmation. The subject presentation SHALL be the shared component
of WEB-CIT-03. When the tab needs a shared component that `packages/gateway-management-ui`
does not export, the package SHALL export it (WEB-PKG-04). The tab SHALL NOT use raw
HTML injection (`make check-forbidden-dom-injection`); the workflow hint and every
subject value SHALL render as text.

#### Scenario: WEB-CIT-12.01 -- A create publishes one terminal fact without subject values

- WHEN the create operation runs and the API returns `400` with a `reason` that starts with `event_not_allowed:`
- THEN exactly one started fact and one terminal fact SHALL be published, and the terminal fact SHALL NOT be `succeeded`
- AND no published fact SHALL contain the repository name or an event name

---

### Requirement: WEB-CIT-13 -- Localization, Accessibility, and Responsive Behavior

All user-visible text of the tab, including the tab label, heading, description, column
headers, claim labels, status labels and explanations, field labels and helper text,
alerts, button labels, and the empty, loading, and error states, SHALL be React Intl
message descriptors extracted into the web-console locale catalog
(`standards/ui/content-localization.spec.md`). Trust names, provider names, subject
values, event names, roles that the console does not know, API reasons, and the
workflow hint are data and SHALL NOT be localized; they SHALL be passed to messages as
values.

The tab SHALL meet the accessibility baseline (`standards/ui/accessibility.spec.md`):

- Every form field SHALL have a visible label, and an inline field error SHALL be
  associated with its field and announced. On a failed submit, focus SHALL move to the
  first field with an error, or to the form alert.
- The accepted events input SHALL be operable with the keyboard alone: adding a name,
  moving to a label, and removing it. Each added or removed name SHALL be announced.
- The expandable rows SHALL expose their expanded state, and the toggle SHALL name the
  trust in its accessible name.
- The copy action of the workflow hint SHALL name what it copies, and its success or
  failure SHALL be announced.
- A status SHALL never be shown by color or icon alone.
- Each modal SHALL take focus on open and return focus to the control that opened it on
  close.

At narrow widths the table SHALL use the responsive treatment of the shared resource
table, the modal form fields SHALL stack, and the command block SHALL scroll
horizontally in a keyboard-reachable region without changing the copied text
(`foundations/responsive-behavior.md`).

#### Scenario: WEB-CIT-13.01 -- Add and remove events with the keyboard

- GIVEN the create form of a `github` provider with Choose events selected
- WHEN a keyboard user types `issues`, presses Enter, moves to the `issues` label, and activates its remove control
- THEN a live region SHALL announce that `issues` was added and then removed
- AND focus SHALL return to the events text input

---

### Requirement: WEB-CIT-14 -- Verification

The tab SHALL have component and use-case tests, run against fake adapters, for:

- the tab position, the `?tab=ci-trusts` value, and the absence of requests while the
  tab is inactive;
- the table columns, paging, the provider fallback, the subject presentation of every
  key (including `events`, the required environment line, and an unknown key), and the status and registration mapping of every row of WEB-CIT-04
  and WEB-CIT-05;
- every state of WEB-CIT-07, for an owner, an admin, a viewer, and a `platform:admin`;
- the create form for each forge, including the fields shown, the exact request body,
  the default role, an empty name, the event checks of WEB-CIT-09, and every row of the
  refusal mapping of WEB-CIT-08, including the `409` name conflict with a typed name and
  with an empty name;
- the delete flow, including a repository-managed trust without the action and the
  `404` and `403` responses;
- the source file links of an expanded repository-managed row with a source path,
  without one, and for a user who cannot read the `Repository`, and the absence of a
  `Repository` request on load and for collapsed rows (WEB-CIT-06, WEB-UIEX-10);
- the refetch of WEB-CIT-11 and its stop conditions; and
- probe emission, and the absence of subject values, event names, and the workflow hint
  from probes, URLs, and query keys.

The API adapter SHALL have contract tests for every endpoint, field, and error code in
this specification. The tab SHALL have a test with a fixture of 500 CI trusts on one
gateway that asserts one list request with `size=20` on cold load and at most 20 rows
transferred (UIS-PERF-02).

The tab SHALL have production Storybook stories for the states named in the design
reference, and SHALL pass the web-console checks, including accessibility and `make
check-forbidden-dom-injection`. The web console e2e suite SHALL show that an owner
creates a GitHub CI trust with `events` and `environment` on a gateway, sees the
required environment line and the events in the new row, and deletes it.

#### Scenario: WEB-CIT-14.01 -- The tab stays bounded with 500 trusts

- GIVEN gw-1 has 500 CI trusts
- WHEN the CI trusts tab cold-loads with the default page size
- THEN the console SHALL issue one list request with `size=20`
- AND it SHALL transfer at most 20 trusts
