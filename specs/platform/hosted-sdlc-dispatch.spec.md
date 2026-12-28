# Hosted SDLC Dispatch

**Date:** 2026-12-08
**Status:** Draft
**ID prefix:** SDLC-HOST
**Related:** [Local SDLC dispatch](local-sdlc-dispatch.spec.md) (SDLC-LOC: the
interactive dispatcher this mirrors), [Fullsend lifecycle label hooks](../standards/sdlc/fullsend-lifecycle-label-hooks.spec.md)
(SDLC-HOOK: pre/post scripts, the code-state maintenance hook SDLC-HOOK-14),
[Jira/GitHub synchronization](../standards/sdlc/jira-github-sync.spec.md)
(SDLC-JIRA: the `agent/allowed` gate), [CI trust](ci-trust-ext-api.spec.md)
(PLAT-CITR: keyless GitHub Actions federation, PLAT-CITR-17 CI token broker),
[PlatformServiceAccounts](platform-service-accounts.spec.md) (PLAT-PSA-25 federated
tokens, PLAT-PSA-27 imported accounts)

## Purpose and scope

The repository's Fullsend agents SHALL run without a human-operated dispatcher.
GitHub events are the trigger points. A GitHub Actions workflow decides which
agents an event selects, creates a disposable OpenShell gateway, runs those
agents in sandboxes on it, and removes the gateway. The workflow executes the
same agent lifecycle as `make fullsend` (SDLC-LOC): the same harnesses, label
state machine, pre/post scripts, and code-state maintenance hook. Only the
scheduler differs. It replaces the polling watch loop with event triggers plus
a periodic sweep, and it replaces developer credentials with role-scoped GitHub
App identities and keyless cloud federation.

Hosted dispatch owns triggering, scope and authorization gating, serialization,
recovery, and credentials. It does not define agent responsibilities, label
transitions, or Jira authority rules. Those remain in SDLC-HOOK and SDLC-JIRA.

## Configuration

All settings are GitHub repository variables or secrets. No setting is passed
as a workflow input, except the manual-run inputs in SDLC-HOST-01.

| Name | Kind | Required | Default | Meaning |
|------|------|----------|---------|---------|
| `FULLSEND_SCOPE` | variable | no | `agent/scope/hyp0` | The one `agent/*` scope label this repository's hosted dispatcher serves |
| `FULLSEND_DRY_RUN` | variable | no | `false` | `true` decides, logs and summarizes, but no gateway is created and no agent runs |
| `FULLSEND_LIFECYCLE` | variable | no | `github-only` | `github-only` or `jira` (SDLC-HOST-10) |
| `FULLSEND_MAX_FAILURES` | variable | no | `3` | Consecutive failed attempts of one agent on one item before the item is blocked |
| `FULLSEND_VERTEX_PROJECT_ID` | variable | no | `hypershell-976970` | Google Cloud project serving Vertex inference (`ANTHROPIC_VERTEX_PROJECT_ID`) |
| `FULLSEND_VERTEX_REGION` | variable | no | `global` | Vertex region (`CLOUD_ML_REGION`) |
| `FULLSEND_AWS_ROLE_ARN` | variable | yes | - | AWS IAM role the workflow assumes through GitHub OIDC to read the credential secrets |
| `FULLSEND_AWS_REGION` | variable | no | `us-east-1` | Region of the credential secrets |
| `FULLSEND_AWS_SECRET_PREFIX` | variable | no | `hypershell/fullsend/github-app/` | Secrets Manager name prefix; the secret for a role is `<prefix><role>` |
| `FULLSEND_AWS_SECRET_ROOT` | variable | no | `hypershell/fullsend/` | Prefix of the `vertex` (SDLC-HOST-09) and `jira` (SDLC-HOST-10) secrets |
| `FULLSEND_OPENSHELL_VERSION` | variable | no | `v0.1.14-rhaiv.0` | OpenShell release whose CLI the workflow installs to drive the run's gateway; the default is the repository's pinned `OPENSHELL_TAG` (`OPENSHELL_VERSION` file) |
| `FULLSEND_API_URL` | variable | no | `https://api.hyp0.infra.hypershell.app` | HyperShell API server that creates and deletes the run's gateway and serves the CI token broker (SDLC-HOST-08) |
| `FULLSEND_SERVICE_ACCOUNT` | variable | no | `fullsend-hosted` | PlatformServiceAccount the run acts as through the CI token broker (SDLC-HOST-08) |
| `FULLSEND_CI_PROVIDER` | variable | no | `github-actions` | `CIProvider` name the workflow sends to the CI token broker |
| `FULLSEND_FLEET_AUDIENCE` | variable | no | `openshell-fleet` | Audience the workflow requests for the job's GitHub OIDC token; it equals the `CIProvider` audience |
| `FULLSEND_GATEWAY_PLACEMENT` | variable | no | `network/public,provider/ibm` | Comma-separated capability labels the gateway's cluster must advertise (placement selector, SDLC-HOST-08) |
| `FULLSEND_GATEWAY_EXCLUDED_PLACEMENT` | variable | no | `runtime/kata` | Comma-separated capability labels the gateway's cluster must not advertise (placement `excludedSelector`); `none` sends no exclusion |
| `FULLSEND_TELEMETRY_URL` | variable | no | `https://otlp.hyp0.infra.hypershell.app/v1/metrics` | OTLP/HTTP endpoint that receives the workflow's `sdlc_*` agent metrics (SDLC-AGT-18); `none` disables the push |

Each role in SDLC-HOST-07 (`triage`, `coder`, `review`, `dispatch`) has one
AWS Secrets Manager secret, `<prefix><role>`, holding a JSON object with
`app_id`, `client_id`, `slug` and `private_key`. The secret `<root>vertex` holds
a Google service-account key (JSON, `"type": "service_account"`), and the secret
`<root>jira` holds `email` and `api_token`. A missing required
setting fails the run before any gateway is created, and the error names the
missing setting.

## Requirements

### Requirement: SDLC-HOST-01 -- One event-driven workflow

Exactly one workflow, `.github/workflows/fullsend.yml`, SHALL dispatch hosted
Fullsend agents for this repository. It SHALL subscribe to:

| Trigger | Purpose |
|---------|---------|
| `issues`: `labeled`, `reopened` | Phase routing (SDLC-HOST-03) |
| `issues`: `unlabeled` | Human unblock (SDLC-HOST-14), then state routing (SDLC-HOST-03) |
| `workflow_run` of `Checks` and `Tests`: `completed` | Code-state convergence after CI (SDLC-HOST-04), then state routing (SDLC-HOST-03) |
| `push` to the default branch | Code-state convergence for conflicts caused by base movement (SDLC-HOST-04), then state routing (SDLC-HOST-03) |
| `schedule` | Sweep (SDLC-HOST-06) |
| `workflow_dispatch` (optional `issue_number`, optional `agent`) | Operator run: one item, or a sweep when `issue_number` is empty; `agent` forces one harness for that item, subject to every gate |

The workflow SHALL check out and execute only the default-branch revision of
the repository. It SHALL NOT check out or execute pull-request head code on the
runner. It SHALL NOT subscribe to `pull_request_target`: GitHub blocks that
trigger on public repositories by default, and pull-request updates converge
through `workflow_run` instead (CI runs on every pull-request push), merges
through the default-branch `push`, and abandoned pull requests through the
sweep. The workflow's own
`GITHUB_TOKEN` SHALL be limited to read access plus `id-token: write`. All
repository writes SHALL use the role identities in SDLC-HOST-07.

#### Scenario: SDLC-HOST-01.01 -- No second dispatcher

- GIVEN the repository's workflows
- WHEN they are searched for `fullsend run` or `fullsend dispatch`
- THEN only `.github/workflows/fullsend.yml` SHALL invoke them

#### Scenario: SDLC-HOST-01.02 -- Pull request head is never executed

- GIVEN a `workflow_run` event for CI on a pull request whose head modifies `.fullsend/scripts/`
- WHEN the workflow runs
- THEN every script and harness it executes SHALL come from the default branch

### Requirement: SDLC-HOST-02 -- Scope and authorization gate before any gateway

Before creating a gateway, and again immediately before each agent starts, the
workflow SHALL require that the work item:

1. is an open issue (not a pull request);
2. carries the `FULLSEND_SCOPE` label;
3. carries `agent/allowed`; and
4. had `agent/allowed` most recently applied by a human account whose effective
   repository permission is `admin`, `maintain`, or `write`. The permission is
   resolved through the collaborator permission API. Bot accounts never
   satisfy this condition.

An item that fails any condition SHALL be skipped and logged, with no gateway
created and nothing written. The harness pre-script SHALL continue to enforce
conditions 1-3 inside each run (SDLC-HOOK). This gate does not replace it.

#### Scenario: SDLC-HOST-02.01 -- Scoped but unauthorized item is inert

- GIVEN an open issue labeled `agent/scope/hyp0` without `agent/allowed`
- WHEN any trigger selects it
- THEN no gateway SHALL be created and no agent SHALL run
- AND the run summary SHALL report the item as skipped (unauthorized)

#### Scenario: SDLC-HOST-02.02 -- Authorization applied by a bot is rejected

- GIVEN an issue whose most recent `agent/allowed` label event was performed by a GitHub App
- WHEN the workflow evaluates it
- THEN the item SHALL be skipped as unauthorized

#### Scenario: SDLC-HOST-02.03 -- Different scope is ignored

- GIVEN `FULLSEND_SCOPE` unset and an issue labeled `agent/scope/jsell/fullsend` and `agent/allowed`
- WHEN it is labeled
- THEN the hosted dispatcher SHALL skip it, leaving it to that scope's local dispatcher

### Requirement: SDLC-HOST-03 -- Fullsend-owned, state-driven routing

`fullsend dispatch` SHALL select agents, applying Fullsend's dispatch
authorization gate before evaluating harness `trigger` expressions. The
workflow SHALL NOT reimplement harness matching or bypass the gate.

The run that executes for an item SHALL dispatch every agent that the item's
current labels require. The agent set SHALL depend only on the item's live
labels, read when the run selects its agents, and SHALL NOT depend on which
event started the run. A run that GitHub replaces while it is pending
(SDLC-HOST-05) therefore loses no work: the run that executes routes the same
labels.

- **State routing.** The workflow SHALL submit one normalized
  `label_changed`/`added` event per current `agent/*` label of the item, with
  the item's live label set as state. These match the events the local
  dispatcher builds (SDLC-LOC). The actor SHALL identify the hosted
  scheduler. The union of matched harnesses, excluding `ingest` and
  `reconcile` (scheduled separately, SDLC-HOST-10), less the agents held by
  failure backoff (SDLC-HOST-06) or by an attempt claim (SDLC-HOST-13), is the
  item's agent set.
- **Native label events.** For a native `issues.labeled` event, the workflow
  SHALL pass the native event to `fullsend dispatch` through its GitHub Actions
  event input driver, so Fullsend normalizes the actor, labels and transition
  itself. While the event's label is still on the item, the native route and
  the state route SHALL select the same agents for the same live labels: there
  is one routing rule. When the event's label is no longer on the item, the
  run SHALL use the state route. Failure backoff (SDLC-HOST-06) and attempt
  claims (SDLC-HOST-13) SHALL hold the native route's agents as they hold the
  state route's, so a label event queued behind a run that already attempted
  the agent does not start it again at once.
- **Sweeps, operator runs, human unblock events (SDLC-HOST-14), `reopened`
  events, CI completion and default-branch pushes** SHALL use the state route.
  For CI completion, default-branch pushes and sweeps, the run first converges
  the item's code state (SDLC-HOST-04) and then routes the labels that result.

For each selected review or implementation agent, the workflow SHALL resolve
the item's linked pull request with the local dispatcher's rule (SDLC-LOC: the
single linked, open PR) and pass it to `fullsend run` as `PR_NUMBER` and
`PR_URL`. An agent whose item has zero or several linked PRs SHALL be skipped
with the reason reported, as the local dispatcher does.

Labels written by the role identities SHALL start further workflow runs, so a
post-script's phase transition triggers the next phase without polling.

#### Scenario: SDLC-HOST-03.01 -- Phase chain advances by events

- GIVEN an authorized, scoped issue and triage adds `agent/workable` using the triage App identity
- WHEN GitHub delivers the resulting `issues.labeled` event
- THEN a new workflow run SHALL route it through `fullsend dispatch`
- AND `spec-implementation` SHALL be selected without waiting for the sweep

#### Scenario: SDLC-HOST-03.02 -- Unrelated label selects nothing

- GIVEN an authorized, scoped issue
- WHEN a human adds the label `bug`
- THEN `fullsend dispatch` SHALL match no harness
- AND no gateway SHALL be created

#### Scenario: SDLC-HOST-03.03 -- Superseded label event loses no agent

- GIVEN an authorized, scoped issue that has just been labeled `agent/code-conflicts`
- AND the pending run for that `issues.labeled` event is replaced by a run started by a CI completion or a default-branch push
- AND no attempt claim for `code-implementation` holds on the item (SDLC-HOST-13)
- WHEN the replacing run executes and the code state is current
- THEN that run SHALL select and start `code-implementation`
- AND the item SHALL NOT wait for the sweep

#### Scenario: SDLC-HOST-03.04 -- Native and state routes agree

- GIVEN an item whose live labels include the phase label of a native `issues.labeled` event
- WHEN the event is routed natively and the same live labels are routed by state
- THEN both routes SHALL select the same agents before failure backoff and attempt claims apply
- AND this SHALL hold for every phase label that a harness `trigger` matches

#### Scenario: SDLC-HOST-03.05 -- Stale label event routes the live labels

- GIVEN a pending run for an `issues.labeled` event of `agent/workable`
- AND a phase transition replaced `agent/workable` with `agent/reviewable-spec` before the run executes
- WHEN the run selects agents
- THEN it SHALL select the agents that `agent/reviewable-spec` requires

#### Scenario: SDLC-HOST-03.06 -- Queued label event does not repeat a failed attempt

- GIVEN a `refresh` run that labeled an item `agent/code-conflicts` and then started `code-implementation` in the same run
- AND that attempt failed and recorded its failure marker and outcome
- WHEN the run for the `agent/code-conflicts` label event executes within the backoff period
- THEN it SHALL NOT start `code-implementation`
- AND the summary SHALL name the failure backoff as the reason
- AND it SHALL NOT select `spec-implementation`

### Requirement: SDLC-HOST-04 -- Mechanical code-state convergence

For `Checks`/`Tests` completion, default-branch
pushes, and every sweep, the workflow SHALL run the shared maintenance hook
`.fullsend/scripts/refresh-code-state.py` (SDLC-HOOK-14). It SHALL run for each
affected authorized, scoped, open execution record that carries a code-stage
label (`agent/reviewable-code`, `agent/review-code-approved`,
`agent/review-code-rejected`, or `agent/code-conflicts`). This is the same set
of records the local dispatcher refreshes. No model is involved. PR resolution
SHALL use the SDLC-LOC linking rule: an explicit PR URL in the issue body, or
an exact closing reference in the PR body. An item with zero or multiple
linked PRs SHALL be reported and left unchanged. The hook SHALL write with the
`DISPATCH` identity. It SHALL run inside the item's serialized run
(SDLC-HOST-05), so it never overlaps an agent run on the same item.

After the hook, the same run SHALL route the item through SDLC-HOST-03. When
the hook changed the item's labels, the run SHALL re-read the item and
dispatch, in that run, the agents that the new labels require. It SHALL NOT
depend on the run started by the label event the hook produced, because GitHub
can replace that run while it is pending. When the code state is current, the
run SHALL dispatch the agents that the item's current labels require. With
`FULLSEND_LIFECYCLE=jira`, `reconcile` still runs before that phase
(SDLC-HOST-10). A later
run started by the hook's label event routes the item's live labels at that
time, so it converges without a duplicate attempt (SDLC-HOST-05,
SDLC-HOST-13).

#### Scenario: SDLC-HOST-04.01 -- Base movement surfaces a conflict

- GIVEN an approved agent PR and a push to `main` that makes it unmergeable
- WHEN the push event is processed
- THEN the hook SHALL converge the execution record onto `agent/code-conflicts`
- AND the same run SHALL select and start `code-implementation` through SDLC-HOST-03

#### Scenario: SDLC-HOST-04.02 -- CI completion after a deferred review

- GIVEN an approved review whose required checks were pending
- WHEN the `Tests` workflow completes green for the reviewed head
- THEN the hook SHALL converge the record exactly as SDLC-HOOK-14.01 specifies

#### Scenario: SDLC-HOST-04.03 -- Failed CI requests implementation in the same run

- GIVEN an item labeled `agent/reviewable-code` whose linked PR's required checks fail
- WHEN the `Tests` completion is processed
- THEN the hook SHALL converge the record onto `agent/review-code-rejected` (SDLC-HOOK-14)
- AND the same run SHALL select and start `code-implementation`

#### Scenario: SDLC-HOST-04.04 -- Converged state with no agent due

- GIVEN an item whose code state converges onto `agent/review-code-approved`
- WHEN the run routes the new labels
- THEN it SHALL select no agent and create no gateway
- AND the run summary SHALL give the reason

### Requirement: SDLC-HOST-05 -- One phase per item at a time

Agent runs for a work item SHALL be serialized: a GitHub Actions `concurrency`
group keyed by repository, scope and issue number, with
`cancel-in-progress: false`. An active run SHALL always finish. A later event
for the same item SHALL wait as the single pending run, and a newer event
SHALL replace an older pending one (Fullsend ADR 0106), whatever
`cancel-in-progress` says. Because every run routes the item's live labels
(SDLC-HOST-03), the replaced run's work is done by the run that executes. When
a run selects several harnesses for an item, they SHALL run sequentially in one
run. Each run SHALL act on the item's live state. An attempt claim
(SDLC-HOST-13) and the pre-script SHALL skip a phase that is already complete
or in flight, so a duplicate trigger converges without writing.

#### Scenario: SDLC-HOST-05.01 -- Burst of label events

- GIVEN an agent run active for issue 42
- WHEN three further label events for issue 42 arrive
- THEN at most one run for issue 42 SHALL be pending, and the active run SHALL NOT be canceled
- AND no two agent sandboxes SHALL operate on issue 42 at once

#### Scenario: SDLC-HOST-05.02 -- Event and sweep select the same phase

- GIVEN a label event and a sweep both select `code-review` for the same item and head
- WHEN both runs execute in turn
- THEN the second SHALL be skipped by the pre-script without a new review verdict

### Requirement: SDLC-HOST-06 -- Sweep and crash recovery

The sweep SHALL run every 30 minutes and on an operator run without an
`issue_number`. It SHALL discover every open issue carrying both
`FULLSEND_SCOPE` and `agent/allowed` (paginated, never truncated). It SHALL
apply SDLC-HOST-02 and SDLC-HOST-04 to each item and route each item through
SDLC-HOST-03. It SHALL dispatch each item that selects agents into that item's
serialized run (SDLC-HOST-05). A replaced pending run causes no delay
(SDLC-HOST-03). An event that GitHub never delivers, or a failed run, therefore
results in at most one sweep interval of delay.

When an agent attempt fails, the workflow SHALL record a machine-readable
failure marker on the item. The marker carries the agent name, attempt
outcome, run URL, and the item's phase labels at launch. A later attempt of
the same agent SHALL be held by every route (SDLC-HOST-03) for a backoff period, which
doubles with each consecutive failure starting at one sweep interval. When an
agent reaches `FULLSEND_MAX_FAILURES` consecutive failures on an item, with no
successful phase transition and no removal of `agent/blocked` since the first
of them, the workflow SHALL apply `agent/blocked` and post a comment that names
the failures and links their runs. A successful phase transition, or the most
recent removal of `agent/blocked` from the item, SHALL reset the count and end
the backoff. This is the counting rule SDLC-HOOK-12 uses for review
rejections, so a person who removes `agent/blocked` after fixing the cause gets
a new attempt at once (SDLC-HOST-14). Failure markers SHALL NOT count as review
rejections.

#### Scenario: SDLC-HOST-06.01 -- Crashed run is retried

- GIVEN a `spec-implementation` run that fails before its post-script
- WHEN the next sweep runs after the backoff period
- THEN it SHALL select `spec-implementation` again for that item

#### Scenario: SDLC-HOST-06.02 -- Repeated failure blocks the item

- GIVEN three consecutive failed `code-review` attempts on one item and `FULLSEND_MAX_FAILURES=3`
- WHEN the third failure is recorded
- THEN the item SHALL carry `agent/blocked`
- AND a comment SHALL link the three failed runs

#### Scenario: SDLC-HOST-06.03 -- Removing the block ends the backoff

- GIVEN an item that SDLC-HOST-06.02 blocked after three failed `code-review` attempts
- WHEN a person removes `agent/blocked` and a run routes the item
- THEN failure backoff SHALL NOT hold `code-review`
- AND the run SHALL start `code-review` when the item's labels require it
- AND a later failure SHALL count as the first consecutive failure

### Requirement: SDLC-HOST-07 -- Role-scoped GitHub App identities

Each harness `role` SHALL act through its own GitHub App. App private keys
SHALL be stored in AWS Secrets Manager, not in GitHub. The workflow obtains
short-lived AWS credentials by exchanging the job's GitHub OIDC token at AWS
STS for `FULLSEND_AWS_ROLE_ARN`. It then reads the role's secret and mints a
short-lived installation token scoped to this repository for the role of the
harness being run. The jobs that read credentials SHALL run in the `fullsend`
GitHub environment, whose deployment branches are limited to the default
branch. The AWS role SHALL trust only tokens that meet two conditions. The
subject must be this repository's `fullsend` environment, in the immutable
subject format the repository uses. The `job_workflow_ref` must be
`.github/workflows/fullsend.yml` on the default branch. As a result, a
workflow changed on any other branch, or any other workflow, cannot read the
keys. The role SHALL be allowed
only to read the secrets under `FULLSEND_AWS_SECRET_PREFIX`. The workflow
uses the installation token as the run's `GH_TOKEN`,
for both the host-side pre/post scripts and the sandbox's GitHub provider. A
role's token SHALL NOT be passed to a harness of a different role. Private keys
SHALL stay on the runner and the run's gateway (as refresh material) and SHALL
never enter a sandbox.

The role identity SHALL remain usable for the whole harness timeout, even
though an installation token expires after one hour. Before the current token
expires, the workflow SHALL mint a replacement for the token file named by
`FULLSEND_GH_TOKEN_FILE`. A running sandbox does not pick up a provider
credential that is overwritten later, so the sandbox's GitHub provider SHALL be
refreshed by the gateway itself: the run's `hypershell-github` provider
(`.fullsend/profiles/hypershell-github.yaml`) uses OpenShell's
`github-app-installation` refresh, with the role App's client ID, installation
ID, this repository's ID, and the App's permissions as material and the App
private key as secret material, given to `openshell` only through the
environment. Before each agent, the workflow SHALL configure that provider for
the agent's role and wait until the gateway reports the token refreshed. Hosted
runs SHALL use a copy of `.fullsend` whose harnesses use `hypershell-github`
instead of the built-in `github` provider; the canonical harnesses, and local
runs, keep the built-in provider. The pre/post scripts SHALL prefer a non-empty token
file over the `GH_TOKEN` they inherited. When the variable is unset (local
dispatch), the scripts SHALL use `GH_TOKEN` unchanged.

| App role | Harness roles served | Repository permissions |
|----------|----------------------|------------------------|
| `TRIAGE` | `triage` | issues: write; metadata: read |
| `CODER` | `coder` (spec-implementation, code-implementation, update-openshell, ingest, reconcile) | contents: write; pull requests: write; issues: write; metadata: read |
| `REVIEW` | `review` (spec-review, code-review, release-verification) | pull requests: write; issues: write; contents: read; checks: read; actions: read; metadata: read |
| `DISPATCH` | the workflow itself (SDLC-HOST-04, SDLC-HOST-06 markers and blocking, SDLC-HOST-13 attempt claims) | issues: write; pull requests: write; checks: read; actions: read; metadata: read |

No App SHALL hold the `workflows` or `administration` permission. Coder and
reviewer SHALL be distinct Apps, so a review verdict is never authored by the
pull request's author.

#### Scenario: SDLC-HOST-07.01 -- Review is a different identity from the author

- GIVEN a pull request opened by `code-implementation`
- WHEN `code-review` records its verdict
- THEN the verdict's author SHALL be the `REVIEW` App, not the `CODER` App

#### Scenario: SDLC-HOST-07.02 -- Least privilege per role

- GIVEN a `triage` run
- WHEN its token attempts to push a branch
- THEN GitHub SHALL refuse the push

#### Scenario: SDLC-HOST-07.03 -- Run longer than a token lifetime

- GIVEN a `code-implementation` run that lasts 90 minutes
- WHEN the agent pushes after 80 minutes and the post-script then applies `agent/reviewable-code`
- THEN both SHALL succeed with renewed `CODER` tokens

#### Scenario: SDLC-HOST-07.05 -- Gateway refresh for the sandbox's GitHub token

- GIVEN a hosted run of `code-implementation`
- WHEN the workflow prepares the run
- THEN the hosted harness copy SHALL use the `hypershell-github` provider and the canonical harness SHALL be unchanged
- AND `openshell provider refresh status hypershell-github` SHALL report `GH_TOKEN` with strategy `github_app_installation` and status `refreshed`
- AND neither the App private key nor an installation token SHALL appear on a command line

#### Scenario: SDLC-HOST-07.04 -- Keys are unreachable from other branches

- GIVEN a branch that adds a workflow assuming `FULLSEND_AWS_ROLE_ARN`
- WHEN that workflow runs
- THEN it SHALL be refused the `fullsend` environment or the STS role
- AND no App key SHALL be readable

### Requirement: SDLC-HOST-08 -- Disposable gateway per run

For each run with a non-empty agent set, the workflow SHALL act as the
imported PlatformServiceAccount named by `FULLSEND_SERVICE_ACCOUNT`
(default `fullsend-hosted`) and SHALL hold no stored secret. This repository
declares that account in its `.hypershell` root, with its owners in
`spec.owners` (PLAT-PSA-26, PLAT-PSA-27). Its one federated credential trusts
only this repository, the `fullsend` GitHub environment, and the default-branch
revision of `.github/workflows/fullsend.yml` (`workflow_ref`). It lists the
events `issues`, `workflow_run`, `push`, `schedule`, and `workflow_dispatch`,
because the broker accepts only the listed events (`data-model.spec.md`,
PLAT-DATA-25 "Event rule").

The workflow SHALL:

1. Obtain a management token from the CI token broker (PLAT-CITR-17): post the
   job's GitHub OIDC token with `provider` `FULLSEND_CI_PROVIDER`, `audience`
   `hypershell-api`, and `service_account` `FULLSEND_SERVICE_ACCOUNT`.
2. Apply a `Gateway` placed by the `FULLSEND_GATEWAY_PLACEMENT` capability
   selector and excluded from clusters that advertise any
   `FULLSEND_GATEWAY_EXCLUDED_PLACEMENT` label (default `runtime/kata`; a
   selector alone does not exclude clusters that carry extra labels,
   WEB-PLC-01). The account owns the gateway, so the gateway shows the account
   as its creator and is billed to it (PLAT-PSA-14, PLAT-DATA-36).
3. Obtain gateway tokens for that gateway from the broker, with the gateway ID
   as `audience` and the same `service_account` (PLAT-PSA-25), and renew them
   with a new broker request before they expire, for as long as the run uses the
   gateway. The workflow SHALL NOT mint a gateway service account: a
   PlatformServiceAccount cannot create one (PLAT-PSA-11).
4. Wait for the gateway to answer, and run the item's agents on it.

The workflow SHALL request deletion of the gateway whenever one was created,
regardless of agent outcome, with a management token from the broker. Gateway
names SHALL be unique per run. The gateway endpoint SHALL be given to Fullsend
as a remote OpenShell gateway, so the runner hosts no local sandbox runtime.
When the broker refuses a token request with `403`, the workflow SHALL fail
the run before it creates a gateway, and SHALL report that the account is
disabled or does not trust the run. The workflow SHALL NOT send a CI token to a
Keycloak token endpoint (PLAT-CITR-22).

Every token request the workflow makes for gateway creation and teardown (the
GitHub OIDC token and the exchange) SHALL retry transient failures (a network
error, HTTP 5xx, or HTTP 429) with exponential backoff, at most 5 attempts in
total, with a per-request timeout. Each attempt SHALL mint a new GitHub OIDC
token: the broker accepts a CI token once (#1294 Decision 23), so a retry SHALL
NOT resend a token that was already presented. A 4xx answer is a denial: the
workflow SHALL NOT retry it, and SHALL report the error code and description
without any token. Tokens the workflow obtains this way live at most 180 seconds
and have no refresh token, so the workflow SHALL repeat the exchange before a
token expires for as long as it needs one.

#### Scenario: SDLC-HOST-08.01 -- Gateway removed after failure

- GIVEN a run whose agent fails
- WHEN the job finishes
- THEN deletion of that run's gateway SHALL have been requested

#### Scenario: SDLC-HOST-08.02 -- No gateway without work

- GIVEN a sweep in which no item selects an agent
- WHEN it completes
- THEN no gateway SHALL have been created

#### Scenario: SDLC-HOST-08.03 -- Run acts as the hosted account

- GIVEN the imported account `fullsend-hosted` trusts this repository's `fullsend` environment on `fullsend.yml` at the default branch
- WHEN a run creates its gateway
- THEN the gateway SHALL show `fullsend-hosted` as its creator, marked as a service account
- AND the run SHALL have used no client secret and no gateway service account

#### Scenario: SDLC-HOST-08.04 -- Disabled account stops the next run

- GIVEN an owner disabled `fullsend-hosted`
- WHEN the next run requests its management token
- THEN the broker SHALL return `403 Forbidden`
- AND the run SHALL fail without creating a gateway

#### Scenario: SDLC-HOST-08.05 -- Long run renews its gateway token

- GIVEN a run whose agents use the gateway for longer than one gateway token lifetime
- WHEN the current gateway token nears expiry
- THEN the workflow SHALL obtain a new gateway token from the broker
- AND the agents SHALL keep working on the gateway

#### Scenario: SDLC-HOST-08.06 -- A retried exchange never resends a CI token

- GIVEN an exchange that fails with HTTP 503 twice and then succeeds
- WHEN the workflow retries it
- THEN each of the three attempts SHALL present a different GitHub OIDC token
- AND the workflow SHALL write the access token from the third attempt

### Requirement: SDLC-HOST-09 -- Vertex inference through a gateway provider

Model inference SHALL use Vertex AI through an OpenShell provider on the run's
gateway, so that no Google credential enters a sandbox. Every harness SHALL
attach the provider `hypershell-vertex` of type `google-cloud`, declared by
`.fullsend/profiles/google-cloud.yaml`, and SHALL NOT copy Google credential
files into the sandbox or set a credentials path there. Inside the sandbox,
Google client libraries (Claude Code with `CLAUDE_CODE_USE_VERTEX=1`) SHALL
obtain their token from the supervisor's GCE metadata emulator. The emulator
serves only a placeholder, and the supervisor proxy substitutes the real
access token on egress to Vertex. Harnesses SHALL use this provider for Vertex
instead of the bundled `vertex-ai` provider: its broad `*.googleapis.com`
endpoint overlaps the gateway provider and the package registry with conflicting
credential inspection settings. The gateway provider SHALL retain its scoped
Vertex endpoints and credential inspection policy.

Before the run's agents start, the workflow SHALL create or update that
provider on the gateway and load the service-account key from the
`<root>vertex` secret as its refresh material. When the provider does not yet
exist, the workflow SHALL create it with a non-secret seed value for its
credential key, passed by name (`--credential KEY`) with the value in the
environment variable `KEY` of the `openshell` process, never as an inline
`KEY=value` argument (AGT-EXT-01). The gateway replaces the seed on its first
refresh. The gateway itself SHALL mint
and refresh the access token from that material for the life of the run. The
key SHALL exist only in AWS Secrets Manager, on the runner, and on the gateway,
never in the repository, its GitHub secrets, logs, or a sandbox. The service
account SHALL hold only `roles/aiplatform.user` on the Vertex project.
Fullsend refuses to start a Vertex agent under GitHub Actions unless the
runner process names a credential file. The workflow SHALL therefore set
`GOOGLE_APPLICATION_CREDENTIALS`, for the `fullsend run` process only, to a
placeholder file that holds no credential (a JSON object with a `type` field
only). It SHALL NOT point that variable at the staged key, and no harness SHALL
reference that variable.

#### Scenario: SDLC-HOST-09.03 -- Sandbox holds only a placeholder

- GIVEN a hosted agent run on a gateway whose `hypershell-vertex` provider holds the service-account key
- WHEN Claude Code inside the sandbox obtains a Google access token
- THEN the token it receives SHALL be an OpenShell placeholder
- AND no Google credential file or key SHALL exist in the sandbox
- AND its Vertex requests SHALL succeed with the real token substituted on egress

#### Scenario: SDLC-HOST-09.04 -- Long run outlives one access token

- GIVEN an agent run that lasts longer than one Google access token's lifetime
- WHEN the token nears expiry
- THEN the gateway SHALL refresh it from its refresh material without the runner or the sandbox taking part

#### Scenario: SDLC-HOST-09.05 -- First run creates the provider with a named seed credential

- GIVEN a run's gateway that has no `hypershell-vertex` provider
- WHEN the workflow creates the provider before the agents start
- THEN the `openshell provider create` arguments SHALL contain `--credential` followed by the credential key alone
- AND the seed value SHALL reach the CLI only through the environment variable that has that key's name
- AND the creation SHALL succeed with the pinned OpenShell CLI

### Requirement: SDLC-HOST-10 -- Lifecycle mode and Jira credential

With `FULLSEND_LIFECYCLE=github-only`, the workflow SHALL run phase agents only
and SHALL NOT read or write Jira. With `FULLSEND_LIFECYCLE=jira`, the sweep
SHALL run `ingest` for the scope. After every successful phase transition, and
on each sweep for records whose inputs changed, the workflow SHALL run
`reconcile` for the execution record, before any further phase of that item.
This matches SDLC-LOC-06. Any other value SHALL fail validation.

The Jira credential is an Atlassian service account's scoped API token, stored
in the `<root>jira` secret. The lifecycle harnesses (`ingest`, `reconcile`)
SHALL attach the OpenShell provider `hypershell-jira`
(`.fullsend/profiles/hypershell-jira.yaml`), whose value the workflow supplies
from that secret. The sandbox SHALL receive `JIRA_API_TOKEN` only as a
placeholder, and `JIRA_API_BASE_URL` as the Atlassian API gateway address of the
site (`https://api.atlassian.com/ex/jira/<cloudId>`).
`.fullsend/scripts/jira-request.mjs` SHALL send the token as
`Authorization: Bearer`, and the supervisor proxy SHALL substitute the real
token on egress to `api.atlassian.com` only. The token SHALL NOT reach phase
agents or any sandbox.

#### Scenario: SDLC-HOST-10.01 -- GitHub-only mode never touches Jira

- GIVEN `FULLSEND_LIFECYCLE` unset
- WHEN an item advances through every phase
- THEN no request SHALL be made to the Jira tenant

#### Scenario: SDLC-HOST-10.02 -- Lifecycle agent calls Jira with a placeholder

- GIVEN `FULLSEND_LIFECYCLE=jira` and a stored service-account token
- WHEN `reconcile` calls `jira-request.mjs GET /rest/api/3/myself`
- THEN the sandbox's `JIRA_API_TOKEN` SHALL be a placeholder
- AND the request SHALL succeed with the real token substituted on egress

### Requirement: SDLC-HOST-11 -- Shared harnesses, dry run and run summary

Hosted dispatch SHALL use the same `.fullsend/` harnesses, prompts, schemas and
scripts as local dispatch, with no hosted-only copies. Like SDLC-LOC-03, it MAY
derive per-attempt overrides only for transport, credentials and scheduling.
Credential providers that a canonical harness attaches (SDLC-HOST-09,
SDLC-HOST-10) SHALL be shared by both schedulers; a scheduler MAY drop a
provider it supplies another way, as local dispatch does for Jira. With
`FULLSEND_DRY_RUN=true`, the workflow SHALL perform gating, routing and
code-state inspection read-only, report what it would run, and create no
gateway. Every run SHALL write a step summary listing each considered item,
the reason it was skipped or the agents selected, the gateway created (if
any), and each agent's outcome. For each item, the summary SHALL also show the
kind of trigger that started the item's run (`event` for a native label event,
`state` for a sweep, operator run or other issue event, including a human
unblock event (SDLC-HOST-14), `refresh` for a CI
completion or default-branch push), the item labels the run read when it
selected agents, and each agent it chose or the reason it chose none.
Credentials SHALL never appear in logs, summaries, matrix data or job outputs.

When a `refresh` run that is not a dry run dispatches an agent because of a
phase label that the run did not write itself, the workflow SHALL log `dispatched after superseded
trigger` with that label and the time since the label was most recently
applied, in the job log and the step summary.

#### Scenario: SDLC-HOST-11.01 -- Dry run is side-effect free

- GIVEN `FULLSEND_DRY_RUN=true` and an authorized item that selects `triage`
- WHEN the workflow runs
- THEN the summary SHALL state that `triage` would run
- AND no gateway, label, comment, failure marker or attempt claim SHALL be created

#### Scenario: SDLC-HOST-11.02 -- Summary shows what the run read

- GIVEN a `refresh` run for an item labeled `agent/review-code-approved` whose code state is current
- WHEN the run completes
- THEN the summary row for the item SHALL show `refresh`, the labels the run read, and the reason no agent was chosen

#### Scenario: SDLC-HOST-11.03 -- Superseded trigger is visible

- GIVEN `agent/code-conflicts` applied to an item 10 seconds before a `refresh` run for that item executes
- AND the run did not write that label
- WHEN the run starts `code-implementation`
- THEN the job log and summary SHALL contain `dispatched after superseded trigger` with `agent/code-conflicts` and an age of about 10 seconds

### Requirement: SDLC-HOST-12 -- Operator guide lists every optional variable

The operator guide, `docs/development/fullsend-hosted.md`, SHALL list each
optional repository variable that `.github/workflows/fullsend.yml` reads as
`vars.FULLSEND_*`, in one table with one row per variable. Each row SHALL name
one variable, give as its default the literal fallback of that variable's
`${{ vars.<name> || '<default>' }}` expression in the workflow, and state what
the variable controls. No row SHALL group several variables or stand for
unnamed variables. A required variable, such as `FULLSEND_AWS_ROLE_ARN`, has
no default; the guide SHALL describe it in its setup steps, not in this table.
When a change adds, removes, renames, or changes the default
of an optional variable, the same change SHALL update the guide's table.

#### Scenario: SDLC-HOST-12.01 -- Every optional variable has its own row

- GIVEN the workflow reads `vars.FULLSEND_AWS_REGION || 'us-east-1'`
- WHEN an operator reads the guide's optional-variables table
- THEN the table SHALL have a row for `FULLSEND_AWS_REGION` with the default `us-east-1`
- AND every other optional `vars.FULLSEND_*` variable the workflow reads SHALL have its own row

#### Scenario: SDLC-HOST-12.02 -- Guide default follows a workflow change

- GIVEN a change that sets the workflow fallback of `FULLSEND_OPENSHELL_VERSION` to a new release
- WHEN the change is ready to merge
- THEN the guide's row for `FULLSEND_OPENSHELL_VERSION` SHALL show the new release as its default

### Requirement: SDLC-HOST-13 -- Idempotent agent start

Because any run that executes for an item can start the agent that is due
(SDLC-HOST-03), agent starts SHALL be idempotent across runs. Immediately
before an agent starts, after the SDLC-HOST-02 re-check, the workflow SHALL look
on the item for an attempt claim of the same agent. When a claim holds, the run
SHALL skip that agent and report the claim's run URL as the reason. When no
claim holds, the workflow SHALL record a new claim on the item and then start
the agent.

A claim is a machine-readable record on the item, written with the `DISPATCH`
identity. It carries the agent name, the item's phase labels at launch, the run
URL and the start time. Records by any other identity SHALL NOT count as
claims. A claim holds while all of these are true:

1. its phase labels equal the item's current phase labels;
2. the run that wrote it has not recorded the attempt's outcome; and
3. less time than the agent's harness timeout (`timeout_minutes` in the
   harness) has passed since its start time.

When an attempt ends, with any outcome, the workflow SHALL record the outcome
against the attempt's claim. A failed attempt SHALL also record its failure
marker (SDLC-HOST-06), and failure backoff then governs the retry. An attempt
whose workflow step fails before the attempt's outcome is recorded counts as
failed: the workflow SHALL record the outcome `interrupted` against its claim
and a failure marker. An attempt in a cancelled run, including a run that
reaches the job timeout, SHALL record the outcome `cancelled` and no failure
marker; the harness timeout, which is shorter, already ends a hung agent as a
failed attempt. A claim
SHALL NOT count as a failure or as a review rejection. The per-item concurrency
group (SDLC-HOST-05) SHALL remain: claims make starts idempotent across runs,
and the group keeps two runs for one item from executing at once.

#### Scenario: SDLC-HOST-13.01 -- In-flight attempt blocks a second start

- GIVEN an item labeled `agent/code-conflicts`
- AND a claim for `code-implementation` with the same phase labels, written 20 minutes ago by another run that recorded no outcome
- WHEN a `refresh` run routes the item
- THEN it SHALL NOT start `code-implementation`
- AND the summary SHALL name the claim's run as the reason

#### Scenario: SDLC-HOST-13.02 -- Expired claim does not hold

- GIVEN a claim for `code-implementation` with the item's current phase labels and no recorded outcome
- AND more time than the `code-implementation` harness timeout has passed since the claim's start time
- WHEN a run routes the item and no failure backoff applies
- THEN it SHALL start `code-implementation` and record a new claim

#### Scenario: SDLC-HOST-13.03 -- Finished attempt releases its claim

- GIVEN a `code-review` attempt whose run recorded its outcome against its claim
- AND the item later carries the same phase labels again
- WHEN a run routes the item
- THEN the earlier claim SHALL NOT hold
- AND `code-review` SHALL start

#### Scenario: SDLC-HOST-13.04 -- A claim by another identity is ignored

- GIVEN a comment in the claim format written by a human account
- WHEN a run routes the item
- THEN the comment SHALL NOT hold any agent

#### Scenario: SDLC-HOST-13.05 -- Interrupted attempt counts as a failure

- GIVEN a `code-implementation` attempt whose run step fails before the attempt's outcome is recorded
- WHEN the job's always-run steps execute
- THEN the attempt's claim SHALL record the outcome `interrupted`
- AND a failure marker for `code-implementation` SHALL be recorded on the item

### Requirement: SDLC-HOST-14 -- Human unblock starts a run

A person unblocks a work item by removing a label: `agent/blocked` after a
decision, or `agent/needs-input` after an answer. The workflow SHALL treat that
removal as a trigger, so the phase that the item's labels now require starts
without waiting for the sweep (SDLC-HOST-06).

An `issues.unlabeled` event SHALL proceed to planning only when both of these
are true:

1. the removed label (`github.event.label.name`) is `agent/blocked` or
   `agent/needs-input`; and
2. the event's sender is a user account (`github.event.sender.type` is
   `User`).

The workflow SHALL evaluate both conditions in the `plan` job's `if:`, so any
other `unlabeled` event ends with the job skipped, before a runner step runs,
the `fullsend` environment is entered, or a credential is read. The `plan`
command SHALL apply the same two conditions to the event it reads, and SHALL
select no item for an `unlabeled` event that does not meet them.

A removal by a GitHub App, including the role Apps (SDLC-HOST-07), SHALL start
no run. The transition contract only adds `agent/blocked` and never removes it
(SDLC-HOOK-12), and a transition that advances a phase adds a phase label,
which starts a run through `issues.labeled` (SDLC-HOST-03). The next sweep
routes any other App-made change.

The removal SHALL NOT change authorization. The run SHALL apply SDLC-HOST-02
unchanged, so the item must still carry `FULLSEND_SCOPE` and an `agent/allowed`
grant by a human writer. The workflow SHALL NOT check the permission of the
person who removed the label: removing a label already needs triage access to
the repository, and the sweep would route the same live labels. The event only
shortens the delay. The run SHALL route the item's live labels by state
(SDLC-HOST-03), report the trigger kind `state` (SDLC-HOST-11), and execute in
the item's serialized concurrency group (SDLC-HOST-05).

#### Scenario: SDLC-HOST-14.01 -- Removing agent/blocked starts the next phase

- GIVEN an authorized, scoped issue labeled `agent/workable` and `agent/blocked`
- AND no failure backoff or attempt claim holds `spec-implementation`
- WHEN a maintainer removes `agent/blocked`
- THEN a workflow run SHALL plan the issue with the trigger kind `state`
- AND it SHALL select and start `spec-implementation` without waiting for the sweep

#### Scenario: SDLC-HOST-14.02 -- Removing agent/needs-input starts triage again

- GIVEN an authorized, scoped issue whose only phase label is `agent/needs-input`
- WHEN a person adds the requested information and removes `agent/needs-input`
- THEN a workflow run SHALL select and start `triage` without waiting for the sweep

#### Scenario: SDLC-HOST-14.03 -- Removing another label starts nothing

- GIVEN an authorized, scoped issue
- WHEN a person removes `bug`, or removes an `agent/*` label other than `agent/blocked` and `agent/needs-input`
- THEN the `plan` job SHALL be skipped by its `if:`, with no step run and no credential read
- AND the `plan` command, given the same event, SHALL select no item

#### Scenario: SDLC-HOST-14.04 -- Removal by a GitHub App starts nothing

- GIVEN an issue labeled `agent/blocked`
- WHEN a GitHub App removes `agent/blocked`, so the event's sender type is `Bot`
- THEN the `plan` job SHALL be skipped by its `if:`
- AND the `plan` command, given the same event, SHALL select no item
- AND the next sweep SHALL route the item's live labels

#### Scenario: SDLC-HOST-14.05 -- Unauthorized item stays inert

- GIVEN an issue labeled `agent/blocked` that lacks `agent/allowed` or the `FULLSEND_SCOPE` label
- WHEN a person removes `agent/blocked`
- THEN the run SHALL skip the item as SDLC-HOST-02 requires
- AND no gateway SHALL be created

#### Scenario: SDLC-HOST-14.06 -- Unblock while another run is pending

- GIVEN an active run for an item and a pending sweep run for the same item
- WHEN a person removes `agent/needs-input` from the item
- THEN the unblock run SHALL replace the pending run, and the active run SHALL NOT be canceled
- AND the run that executes SHALL route the item's live labels (SDLC-HOST-03, SDLC-HOST-05)
