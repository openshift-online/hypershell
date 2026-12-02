# Agent SDLC Visibility Dashboard

**Status:** Active
**Applies to:** `components/fleet-dashboard` BFF (SDLC plane, shared bundle source), `packages/fleet-dashboard-ui` (tab shell, SDLC domain and presentation), `specs/web-console/mockups/dashboards` (approved mockup)
**Tracks:** [HYPERSHELL-401](https://redhat.atlassian.net/browse/HYPERSHELL-401)

## Purpose

Make the label-driven agent SDLC funnel observable in the fleet dashboard (the
"glass" dashboard, `glass.infra.hypershell.app`). The funnel uses GitHub issue
labels on execution records: each issue moves through a single-valued
phase label state machine (`agent/workable` -> `agent/reviewable-spec` ->
`agent/review-spec-approved` -> `agent/reviewable-code` -> `agent/review-code-approved`
-> release), with reject/retry loops, paused states, and the `agent/allowed`
authorization gate (`specs/standards/sdlc/jira-github-sync.spec.md`,
`.hypershell/README.md`). The Agent SDLC view shows where each item sits, how long
it has been there, what is stalled and needs a human, and which issue shipped in
which release bundle onto which hub cluster.

The fleet dashboard provides an **Agent SDLC** tab beside the Fleet Map. The
tab renders an aging work-in-progress board (time-in-phase is the vertical axis),
a rework meter toward each in-review item's block threshold, an escalation lane
for blocked/paused/past-SLE work, and a release-by-hub-cluster matrix that closes
the loop from a merged issue to the bundle it shipped in and the cluster that bundle
runs on. The tab shares the dashboard chrome and the single release freight bar with
the Fleet Map. Making this tab's scope, search, selected card, escalations drawer,
and shipped selection reconstructible from the URL is specified separately in
[`glass-url-addressable-navigation.spec.md`](glass-url-addressable-navigation.spec.md).

The dashboard adds **no new data store**. SDLC state is read directly from GitHub
(Issues plus the Issue Events / Timeline API) behind an application-owned port, and
the issue-to-bundle mapping and bundle-to-hub-cluster deployment facts reuse the
BFF's existing, cached bundle truth that already feeds the promotion map. The state
source sits behind a provider port so a future Jira adapter can replace the GitHub
adapter with no domain or UI change.

### Relationship to the existing fleet dashboard

| Concern     | Fleet Map (existing)                                              | Agent SDLC (this spec)                                                                          |
| ----------- | ----------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| BFF plane   | `/api/promotion`, `/api/fleet`, `/api/topology`, `/api/instances` | `/api/sdlc`                                                                                     |
| Source      | `pkg/sources/promotion.go`, `prometheus.go`, `topology.go`        | SDLC source + **reused** bundle source (`lock.go`, `bundles.go`, promotion cluster attribution) |
| UI view     | promotion-topology map + freight bar                              | aging board + escalation lane + release x hub-cluster matrix                                    |
| Port method | `FleetApi.getPromotion/getFleet/getTopology/getInstances`         | `FleetApi.getSdlc`                                                                              |
| Freight bar | above the stage                                                   | **the same** shared control, same location, drives both tabs                                    |

### Source feasibility (scope boundary)

| Fact                                           | Reachable            | Notes                                                                                                                                                                                                   |
| ---------------------------------------------- | -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Current phase / column, blocked and paused set | Yes (easy)           | GitHub issues-by-label (`agent/allowed`) on the product repo, one query (SDLC-VIS-23)                                                                                                                   |
| Which bundle on which hub cluster              | Yes (easy)           | Already resolved by the promotion plane (`lock.go` release lock + `argoByInstance` cluster attribution)                                                                                                 |
| Bundle contents (tracked issues + one-off PRs + GitOps deployment PRs) | Yes (medium)         | Existing bundle -> PR enrichment (`bundles.go`, compare API + `(#1234)` parsing) grouped under the work item each PR resolves to; the work-item -> PRs resolver only groups, adding no new GitHub calls. The GitOps deployment group reuses the shared `GitOpsPRs`/`GitOpsStatus` already enriched for Fleet Map (SDLC-VIS-25, FLT-BPR), adding no new GitHub calls |
| State over time, aging, rework count           | Yes (hard, the crux) | GitHub Issue Events / Timeline API per issue, reconstructed live; label history is mutable and retained nowhere today                                                                                   |
| Durable SDLC analytics / history store         | No                   | A retained history store would be a new api-server plugin and migration, out of scope for this BFF-only tab                                                                                             |

## Requirements

### Requirement: SDLC-VIS-01 -- BFF SDLC Plane

The fleet-dashboard BFF SHALL expose a read-only plane `GET /api/sdlc` that
serves the agent SDLC funnel state. The plane SHALL be served through the existing
`pkg/cache.Source` envelope (`Snapshot` with `Data`, `GeneratedAt`, `Stale`,
`Error`) and the existing handler wrapper, so a never-refreshed source returns HTTP
`503`, a stale-but-serving source returns HTTP `200` with the `stale` flag set, and
a healthy source returns HTTP `200`. The plane SHALL sit behind the same
authenticated `/api/` middleware and SAR authorization firewall as the existing
planes; it SHALL NOT introduce a new auth path.

The plane SHALL be registered and run as its own refresh goroutine alongside the
existing sources, with its own configurable refresh interval
(`FD_REFRESH_SDLC`) and the shared metrics observer.

#### Scenario: SDLC-VIS-01.01 -- Healthy SDLC snapshot is served

- GIVEN the SDLC source has refreshed at least once
- WHEN a client requests `GET /api/sdlc`
- THEN the BFF SHALL respond with HTTP `200` and the SDLC snapshot envelope

#### Scenario: SDLC-VIS-01.02 -- SDLC source not yet refreshed

- GIVEN the SDLC source has never completed a refresh
- WHEN a client requests `GET /api/sdlc`
- THEN the BFF SHALL respond with HTTP `503`

#### Scenario: SDLC-VIS-01.03 -- SDLC source stale but serving

- GIVEN the SDLC source last refresh failed but a prior snapshot exists
- WHEN a client requests `GET /api/sdlc`
- THEN the BFF SHALL respond with HTTP `200`
- AND the envelope SHALL carry `stale: true` and the last `error`

### Requirement: SDLC-VIS-02 -- SDLC State Behind a Provider Port

The SDLC state source SHALL sit behind an application-owned provider port in the
BFF (for example `SdlcStateProvider`) that the plane depends on. The port SHALL
express, in domain terms independent of any source system: the set of in-scope
execution records with their current phase, the per-issue label-event history
(state over time), and the per-issue rework count. A **GitHub-label adapter** SHALL
be the only implementation shipped by this spec.

The port SHALL be shaped so that a future **Jira adapter** is a drop-in behind the
same interface with no domain or UI change, consistent with the direction in
`specs/standards/sdlc/jira-github-sync.spec.md`. The Jira adapter SHALL NOT be
implemented by this spec; only the seam SHALL exist. Issue-to-bundle membership
SHALL NOT be part of this port: it is a separate GitHub-sourced concern
(SDLC-VIS-03) regardless of which state adapter is active.

#### Scenario: SDLC-VIS-02.01 -- GitHub adapter satisfies the port

- GIVEN the BFF is configured with the GitHub-label adapter
- WHEN the SDLC plane refreshes
- THEN it SHALL obtain in-scope records, label-event history, and rework counts
  through the `SdlcStateProvider` port only
- AND it SHALL NOT call GitHub directly from the plane or the domain

#### Scenario: SDLC-VIS-02.02 -- Port carries no bundle membership

- GIVEN the `SdlcStateProvider` port definition
- WHEN a reader inspects its surface
- THEN it SHALL expose issue state, label-event history, and scope
- AND it SHALL NOT expose bundle membership, which stays the shared GitHub bundle
  concern of SDLC-VIS-03

### Requirement: SDLC-VIS-03 -- Shared, Cached Bundle Truth

The SDLC plane SHALL build the release-by-hub-cluster matrix and the issue-to-bundle
mapping on the **same** cached bundle source the promotion plane already uses
(`pkg/sources/lock.go` release-lock resolution and history, `pkg/sources/bundles.go`
bundle-to-PR enrichment, and the promotion source's `argoByInstance` cluster
attribution). It SHALL NOT re-derive bundles, re-read the release lock, or re-call
the GitHub compare API in a parallel pipeline.

Each bundle row's contents SHALL be driven by that bundle's own merged pull requests
as the shared bundle source already resolves them (`bundles.go` bundle-to-PR
enrichment, the same PR set the Fleet Map freight bar shows). The plane SHALL NOT
introduce any additional GitHub request to populate bundle contents, and it SHALL NOT
hide a pull request that shipped in a bundle because its issue link is unrecoverable.

The plane SHALL split each bundle's pull requests into two groups:

- **Tracked issues** -- pull requests that resolve to an in-scope execution-record
  issue, grouped under that issue. A single issue MAY contribute several pull requests
  to one bundle; it SHALL appear once in that bundle with its pull requests grouped
  beneath it.
- **Other pull requests** -- pull requests with no in-scope execution-record issue,
  listed individually.

The grouping SHALL use a pull-request-to-work-item lookup inverted from the
`WorkItemPRResolver` port: the resolver returns each in-scope work item's associated
pull requests (shaped work item -> PRs, since a single work item MAY be delivered by
several pull requests), and the plane inverts those results into a
pull-request-to-issue map. The port SHALL be used only to **group** a bundle's pull
requests under the tracked issue they belong to; it SHALL NOT be used to attribute
issues to bundles, and bundle contents SHALL NOT depend on a closing keyword parsed
out of an individual PR body. The plane SHALL NOT stand up a duplicate
bundle-resolution pipeline for this grouping.

The tracked-issue and other-pull-request grouping SHALL operate over the bundle's
**application** repository pull requests (`openshift-online/hypershell`). The GitOps
deployment pull requests (`openshift-online/hypershell-gitops`) SHALL NOT fold into
the tracked-issue or other-pull-request groups, so release attribution stays driven by
application changes. The SDLC release-by-hub-cluster matrix SHALL instead surface the
bundle's GitOps deployment pull requests as a separate deployment group (SDLC-VIS-25),
reusing the same shared bundle enrichment that already feeds the Fleet Map repository
split
([`fleet-dashboard-bundle-pr-repository-split.spec.md`](fleet-dashboard-bundle-pr-repository-split.spec.md),
FLT-BPR); it SHALL NOT define a second notion of which changes belong to a bundle.

This hop SHALL live behind the `WorkItemPRResolver` port so the unit of work can change
without a domain or matrix change: the GitHub adapter resolves an issue's linked pull
requests (authoritatively via GraphQL `closedByPullRequestsReferences` when an upstream
token is configured, and via the REST issue timeline's `cross-referenced` events when
unauthenticated), and a future **Jira adapter** SHALL satisfy the same port by
returning the PRs linked to a Jira item. The matrix SHALL depend only on the port, not
on any issue-tracker specifics.

A tracked work item SHALL be treated as released when any of its pull requests appears
in a resolved bundle's SHA compare window, OR when it merged at or before the oldest
resolved bundle's build date (SDLC-VIS-22); a pre-horizon item is contained in that
oldest bundle and every newer one even though no compare window reaches back to it. Only
a tracked work item that is neither window-placed nor pre-horizon -- genuinely merged
after the newest resolved bundle -- SHALL collect in the Unreleased row (SDLC-VIS-11),
which holds only genuinely in-flight tracked work.

The bundle-to-hub-cluster facts (which bundle runs on hyp0/hyp1/hyp2, and drift between
them) SHALL be the promotion plane's existing release-plus-deployment facts, not a
re-resolution.

The Delivery tab is another consumer of this shared bundle source. It reads
locked-bundle membership from it and applies the same compare-window rule only to
bundles that are published but not yet in the release lock (FLT-DLV-06), so a change
appears under the same bundle in both tabs.

#### Scenario: SDLC-VIS-03.01 -- Matrix reuses promotion bundle and cluster facts

- GIVEN the promotion plane has resolved each hub cluster's current bundle
- WHEN the SDLC plane builds the release x hub-cluster matrix
- THEN each cell's bundle-per-hub-cluster data SHALL come from the shared bundle
  source
- AND the SDLC plane SHALL NOT independently resolve the release lock or call the
  compare API

#### Scenario: SDLC-VIS-03.02 -- Bundle contents come from the bundle's pull requests

- GIVEN the bundle-to-PR enrichment has resolved a bundle's merged PRs
- WHEN the SDLC plane builds that bundle's contents
- THEN every pull request in the bundle's PR set SHALL appear in the bundle, grouped
  as a tracked issue or listed as an other pull request
- AND the plane SHALL NOT issue an additional GitHub request to populate the contents

#### Scenario: SDLC-VIS-03.03 -- Tracked and one-off pull requests are grouped

- GIVEN a bundle whose PR set contains a pull request linked to an execution-record
  issue and a pull request with no such issue
- WHEN the SDLC plane groups the bundle's pull requests
- THEN the linked pull request SHALL appear under its tracked issue
- AND the unlinked pull request SHALL appear under the bundle's other pull requests

#### Scenario: SDLC-VIS-03.06 -- GitOps pull requests stay out of the tracked-issue grouping

- GIVEN a bundle with GitOps deployment pull requests (FLT-BPR) and application
  pull requests
- WHEN the SDLC plane groups the bundle's pull requests into tracked issues and
  other pull requests
- THEN only the application repository pull requests SHALL be grouped into tracked
  issues and other pull requests
- AND the GitOps deployment pull requests SHALL NOT appear in the tracked-issue or
  other-pull-request groups
- AND the GitOps deployment pull requests SHALL be carried on the bundle as a separate
  deployment group (SDLC-VIS-25)

#### Scenario: SDLC-VIS-03.04 -- Tracked issue delivered by multiple PRs in one bundle

- GIVEN a bundle whose PR set contains two pull requests that resolve to the same
  execution-record issue
- WHEN the SDLC plane groups the bundle's pull requests
- THEN that issue SHALL appear once under the bundle's tracked issues
- AND both of its pull requests SHALL be grouped beneath it

#### Scenario: SDLC-VIS-03.05 -- Unauthenticated deployment resolves associations

- GIVEN no upstream token is configured
- WHEN the resolver looks up a work item's associated pull requests
- THEN it SHALL read them from the REST issue timeline's cross-referenced pull requests
- AND it SHALL NOT require GitHub GraphQL, which is unavailable unauthenticated

### Requirement: SDLC-VIS-04 -- Shared Refresh Across All Consumers

The SDLC plane SHALL fetch from GitHub once per refresh cycle and serve every
dashboard viewer from the cached snapshot. A viewer loading the dashboard SHALL NOT
trigger a GitHub re-request. "Near real time" SHALL be achieved by the BFF refresh
interval plus the UI's TanStack Query `refetchInterval` against the cached plane,
not by push. The refresh loop SHALL be bounded so the dashboard never approaches
GitHub rate limits regardless of the number of concurrent viewers.

#### Scenario: SDLC-VIS-04.01 -- Viewer load does not call GitHub

- GIVEN the SDLC snapshot is fresh in cache
- WHEN additional viewers open the dashboard and poll `/api/sdlc`
- THEN each request SHALL be served from the cached snapshot
- AND no additional GitHub request SHALL be made on account of the viewer load

#### Scenario: SDLC-VIS-04.02 -- Request volume is independent of viewer count

- GIVEN any number of concurrent dashboard viewers
- WHEN the dashboard runs
- THEN the GitHub request rate SHALL be bounded by the refresh loop alone

#### Scenario: SDLC-VIS-04.03 -- Unchanged issues cost only the listing

The GitHub App installation's REST budget is shared by every dashboard GitHub
reader, so the per-refresh cost SHALL NOT grow with the number of `agent/allowed`
issues, open or closed.

- GIVEN a refresh has already read every in-scope issue's timeline
- WHEN the next refresh runs and no issue's `updated_at` has changed
- THEN the plane SHALL reuse each issue's cached label history and SHALL NOT re-read
  its timeline
- AND the issue listing SHALL be sent as a conditional request (`If-None-Match`), so
  an unchanged listing answers 304, which GitHub does not count against the rate limit
- AND an issue whose `updated_at` changed SHALL have only its own timeline re-read
- AND a timeline read that failed or was truncated SHALL NOT be cached, so it is
  retried on the next refresh
- AND the work-item -> PRs timeline retry for a record with no linked PRs SHALL also
  be a conditional request

### Requirement: SDLC-VIS-05 -- Fleet-Identity Firewall Preserved

The SDLC plane SHALL obtain the source repository slug and any allowlist from
`FD_*` environment variables, never compiled in, consistent with the fleet-identity
firewall (`pkg/config`). The funnel's execution records live on the public product
repository, which is configured through `FD_UPSTREAM_REPO`; issue titles and labels
are public product-repo data and are permitted at runtime. The gitops repository
slug (`FD_GITHUB_REPO`) and bundle resolution SHALL remain governed by the existing
firewall rules.

#### Scenario: SDLC-VIS-05.01 -- Source repo comes from env

- GIVEN the BFF starts
- WHEN the SDLC adapter resolves the source repository
- THEN it SHALL read the repository slug from `FD_*` configuration
- AND no fleet-identifying slug SHALL be compiled into the binary

### Requirement: SDLC-VIS-06 -- Hexagonal UI Boundary

The Agent SDLC tab SHALL follow the narrow hexagonal UI boundary
(`specs/standards/ui/hexagonal-architecture.spec.md`). The tab SHALL comprise:
a framework-free SDLC domain type, an `FleetApi.getSdlc(signal?)` port method
returning the `Plane<SdlcData>` freshness envelope, a wire mapper in the
anti-corruption layer (`adapters/api/wire.ts`) that is the only place that knows the
`/api/sdlc` wire shape, and a TanStack Query hook with its own
`refetchInterval`. React, TanStack Query, the HTTP adapter, and the generated wire
shapes SHALL stay outside the port; the domain and presentation SHALL depend only on
the port and domain types.

#### Scenario: SDLC-VIS-06.01 -- SDLC data flows through the port and mapper

- GIVEN the UI renders the Agent SDLC tab
- WHEN it loads SDLC data
- THEN it SHALL call `getSdlc` through the application port
- AND the BFF JSON SHALL be translated to the domain type only in the wire mapper
- AND the `AbortSignal` SHALL propagate to the port method

#### Scenario: SDLC-VIS-06.02 -- Freshness envelope is preserved

- GIVEN the BFF serves a stale SDLC snapshot
- WHEN the UI maps it
- THEN `generatedAt`, `stale`, and `error` SHALL survive mapping unchanged
- AND only `data` SHALL be translated to the domain type

### Requirement: SDLC-VIS-07 -- Tab Shell and Shared Freight Bar

The dashboard SHALL present the Fleet Map and Agent SDLC view as
two peer tabs sharing the dashboard chrome. The release **freight bar** SHALL be a
single shared control in the same location (above the stage) on both tabs:
selecting a bundle SHALL filter the SDLC board and SHALL drive the Fleet Map's open
bundle, so the two planes stay in lockstep. Switching tabs SHALL NOT discard the
selected bundle.

The tab control SHALL sit in the masthead, to the right of the page title. It
SHALL be keyboard accessible, expose an accessible name, and mark the current
tab as selected.

The freight bar SHALL be hidden by default, to leave more room for the tab
content. A toggle button at the right end of the masthead SHALL show and hide
it. The button SHALL have an accessible name and SHALL report whether the bar is
shown (`aria-expanded`). Hiding the bar SHALL NOT clear the selected bundle. The
shown or hidden state is a view preference, not navigation state, so it is not
part of the URL.

Left of the toggle button, the masthead SHALL show one compact entry per bundle
that runs on at least one instance: the bundle's identicon and its deployment
count, with the version and identiname in its accessible name and tooltip. A
bundle with no deployments SHALL NOT get an entry. Activating an entry SHALL
select or clear that bundle exactly like its freight-bar card, so the deployed
bundles stay one click away while the bar is hidden.

#### Scenario: SDLC-VIS-07.01 -- Freight selection drives both tabs

- GIVEN the operator selects a bundle in the freight bar on the Agent SDLC tab
- WHEN they switch to the Fleet Map tab
- THEN the Fleet Map SHALL open that same bundle
- AND returning to the Agent SDLC tab SHALL keep the SDLC board filtered to it

#### Scenario: SDLC-VIS-07.02 -- Both tabs reachable from the chrome

- GIVEN the dashboard is loaded
- WHEN the operator activates the Agent SDLC tab
- THEN the Agent SDLC view SHALL render in the shared chrome with the freight bar
  in its existing location

#### Scenario: SDLC-VIS-07.03 -- Freight bar toggles from the masthead

- GIVEN the dashboard is loaded
- THEN the freight bar SHALL be hidden and the masthead toggle SHALL report it as collapsed
- WHEN the operator activates the toggle
- THEN the freight bar SHALL show above the tab content
- AND activating the toggle again SHALL hide it without clearing the selected bundle

#### Scenario: SDLC-VIS-07.04 -- Deployed bundles stay in the masthead

- GIVEN two bundles, one running on three instances and one running on none
- WHEN the dashboard is loaded with the freight bar hidden
- THEN the masthead SHALL show one entry, for the deployed bundle, with the count 3
- AND activating that entry SHALL select the bundle

### Requirement: SDLC-VIS-08 -- Aging Work-In-Progress Board

The Agent SDLC view SHALL render an aging work-in-progress board whose columns are
the SDLC phases in funnel order (Intake, Workable, Spec, Spec approved, Code, Code
approved, Shipped). A card's **vertical position SHALL encode its time-in-phase**:
fresher work rides the top of a column and staler work sinks toward the bottom. Each
column SHALL draw a dashed **service-level-expectation (SLE) line** at that phase's
expected time-in-phase. Time-in-phase SHALL NOT be conveyed by color alone.

Clicking a card SHALL open that issue's full **label-event history** (its state over
time), reconstructed per SDLC-VIS-14. When a card changes phase between snapshots, the
whole card SHALL fly between its columns per SDLC-VIS-20 rather than vanish and
reappear.

#### Scenario: SDLC-VIS-08.01 -- Card position reflects time-in-phase

- GIVEN two issues in the Spec column, one labeled an hour ago and one labeled a
  week ago
- WHEN the board renders
- THEN the week-old card SHALL sit lower in the column than the hour-old card

#### Scenario: SDLC-VIS-08.02 -- Column shows its SLE line

- GIVEN a phase with a configured SLE (SDLC-VIS-13)
- WHEN its column renders
- THEN a dashed SLE line SHALL appear at the position corresponding to that
  time-in-phase

#### Scenario: SDLC-VIS-08.03 -- Card opens its label-event history

- GIVEN a card on the board
- WHEN the operator activates it
- THEN its full label-event history SHALL open

### Requirement: SDLC-VIS-09 -- Rework Meter

Each in-review card SHALL show a **rework meter** that encodes its progress toward
the phase block threshold: spec review blocks at 3 rejections and code review blocks
at 10 (`specs/standards/sdlc/jira-github-sync.spec.md`, `.hypershell`). The meter
SHALL be a single proportional bar for all thresholds, so the encoding is identical
whether the limit is 3 or 10, and SHALL NOT be discrete pips. The meter SHALL
escalate in severity as it approaches the limit so that "one more strike and it
blocks" is visible, and the severity SHALL NOT be conveyed by color alone.

The rework count SHALL come from counting the issue's `labeled` events for the
reject labels (SDLC-VIS-14), because the funnel removes a reject label on retry and
the current label set does not retain the count.

#### Scenario: SDLC-VIS-09.01 -- Spec and code meters share one encoding

- GIVEN a spec-review card at 2 of 3 rejections and a code-review card at 7 of 10
- WHEN the board renders
- THEN both SHALL use the same single proportional-bar encoding
- AND each SHALL show its fill proportional to its own threshold

#### Scenario: SDLC-VIS-09.02 -- Near-threshold escalation

- GIVEN a spec-review card at 2 of 3 rejections
- WHEN its rework meter renders
- THEN it SHALL present the near-threshold escalated state
- AND that state SHALL be distinguishable without relying on color alone

### Requirement: SDLC-VIS-10 -- Escalation Lane

When a card crosses its column SLE, or is paused or blocked
(`agent/blocked`, `agent/needs-input`, `agent/duplicate`), it SHALL leave the board
and drop into a dedicated **Escalation lane** so columns stay bounded and the lane
reads as an action queue. The lane SHALL order items blocked first, then
needs-input and duplicate, then past-SLE. When the lane is empty, it SHALL present a
cleared state. The cleared state SHALL NOT be conveyed by color alone.

#### Scenario: SDLC-VIS-10.01 -- Blocked item leaves the board for the lane

- GIVEN an issue carrying `agent/blocked`
- WHEN the view renders
- THEN that issue SHALL appear in the Escalation lane, not in a phase column

#### Scenario: SDLC-VIS-10.02 -- Past-SLE item escalates

- GIVEN an issue whose time-in-phase has crossed its column SLE
- WHEN the view renders
- THEN that issue SHALL appear in the Escalation lane

#### Scenario: SDLC-VIS-10.03 -- Lane ordering

- GIVEN the lane holds a blocked issue, a needs-input issue, and a past-SLE issue
- WHEN the lane renders
- THEN the blocked issue SHALL sort first, then needs-input, then past-SLE

#### Scenario: SDLC-VIS-10.04 -- Empty lane shows cleared state

- GIVEN no blocked, paused, or past-SLE issues
- WHEN the lane renders
- THEN it SHALL present its cleared state, not conveyed by color alone

### Requirement: SDLC-VIS-11 -- Shipped Release by Hub-Cluster Matrix

The Delivery tab's Shipped section (FLT-DLV-25) SHALL render a
release-by-hub-cluster matrix: rows are bundles
ordered newest to oldest (release history), columns are the hub clusters (hyp0
production, hyp1 stage, hyp2 int), and a marker SHALL sit in each hub cluster's
**current** bundle row so deployment and drift (how far behind a cluster runs) read
at a glance. Deployment and drift SHALL NOT be conveyed by color alone.

A bundle row SHALL expand to its contents (PR-driven, per SDLC-VIS-03) shown under two
repository headings. The **application** repository (`openshift-online/hypershell`) is
split into **Tracked issues** (pull requests grouped under the execution-record issue
they resolve to) and **Other pull requests** (one-off pull requests with no tracked
issue). The **deployment** repository (`openshift-online/hypershell-gitops`) renders its
GitOps pull requests as a separate group (SDLC-VIS-25). Each entry SHALL show a "merged Nd
ago" relative timestamp. The row summary SHALL show the number of tracked application
issues and the total number of pull requests in the bundle counted across both repository
groups (for example "2 issues, 4 PRs"); the tracked-issue count SHALL remain an
application-repository count and SHALL NOT include GitOps pull requests. Each
issue SHALL link to the issue on GitHub.

A bundle row whose bundle is a re-cut (its component revisions equal those of the
bundle published just before it, FLT-DLV-23) SHALL also show "Same as <alias> - no new
code" in its summary, naming that earlier bundle. Its pull-request count stays as it is:
the GitOps pull requests that locked it are still real deployment changes.

The **"Unreleased"** row SHALL hold only genuinely in-flight tracked work: shipped
execution-record issues merged after the newest resolved bundle's build boundary, whose
pull requests are therefore absent from every resolved bundle's compare window and which
did not merge at or before the oldest resolved bundle's build date (SDLC-VIS-22). A
shipped issue whose delivering pull requests are already contained in a bundle -- whether
a recent bundle's compare window placed them or the issue merged before the oldest
resolved bundle -- SHALL NOT appear in the Unreleased row. A one-off pull request SHALL
NOT appear in the Unreleased row; it appears only under the bundle that shipped it. The
Unreleased row SHALL carry no version and no hub-cluster markers. When a bundle is
released whose PR set contains an Unreleased issue's pull requests, that issue SHALL move
from the Unreleased row into that bundle's row. The matrix SHALL NOT present a named
"building" bundle.

#### Scenario: SDLC-VIS-11.01 -- Current bundle marked per hub cluster

- GIVEN hyp0 runs bundle v20260901 and hyp1 runs v20260815
- WHEN the matrix renders
- THEN a marker SHALL sit in the hyp0 column at the v20260901 row and in the hyp1
  column at the v20260815 row
- AND the drift between them SHALL be readable without relying on color alone

#### Scenario: SDLC-VIS-11.02 -- Row expands to tracked issues and other PRs

- GIVEN a released bundle row whose PR set includes a pull request linked to an
  execution-record issue and a one-off pull request
- WHEN the operator expands it
- THEN it SHALL list the issue under Tracked issues and the one-off pull request under
  Other pull requests
- AND each entry SHALL show a "merged Nd ago" timestamp

#### Scenario: SDLC-VIS-11.03 -- Row summary shows issue and PR counts

- GIVEN a bundle with two tracked application issues, three application pull requests, and
  one GitOps deployment pull request
- WHEN the bundle row renders
- THEN its summary SHALL show the tracked-issue count as two
- AND its summary SHALL show a pull-request count of four, spanning the application and
  deployment repository groups

#### Scenario: SDLC-VIS-11.04 -- One-off PR appears under its bundle, not Unreleased

- GIVEN a pull request that shipped in a bundle but resolves to no execution-record
  issue
- WHEN the matrix renders
- THEN that pull request SHALL appear under that bundle's Other pull requests
- AND it SHALL NOT appear in the Unreleased row

#### Scenario: SDLC-VIS-11.05 -- Unreleased holds only in-flight tracked work

- GIVEN a shipped execution-record issue whose pull requests merged after the newest
  resolved bundle's build boundary and appear in no resolved bundle's compare window
- WHEN the matrix renders
- THEN that issue SHALL appear in the single Unreleased row
- AND the Unreleased row SHALL carry no version and no hub-cluster markers

#### Scenario: SDLC-VIS-11.06 -- Next bundle absorbs Unreleased work

- GIVEN an issue in the Unreleased row
- WHEN a bundle is released whose PR set contains that issue's pull requests
- THEN that issue SHALL appear in that bundle's row instead of Unreleased

#### Scenario: SDLC-VIS-11.07 -- Re-cut bundle row names its twin

- GIVEN bundle B2 has the same component revisions as B1, the bundle published just
  before it
- WHEN the matrix renders
- THEN B2's row summary SHALL read "Same as <B1 alias> - no new code"
- AND B1's row summary SHALL NOT read it when B1 changed a component revision

### Requirement: SDLC-VIS-25 -- SDLC Matrix Surfaces the Bundle's GitOps Deployment Group

The SDLC release-by-hub-cluster matrix SHALL show the same bundle contents an operator
sees for that bundle in Fleet Map, so a bundle opened from either surface shows the same
application and GitOps pull-request sets.

The SDLC plane bundle payload SHALL carry, in addition to the application tracked-issue
and other-pull-request groups, a separate **GitOps deployment** pull-request group and its
availability status. Both SHALL be read from the shared bundle enrichment that already
provides the Fleet Map group split (`GitOpsPRs` and `GitOpsStatus`, FLT-BPR-01 and
FLT-BPR-10). The plane SHALL use the same bundle identity and the same comparison ranges
as Fleet Map; it SHALL NOT create a second definition of which changes belong to a bundle
and SHALL NOT issue additional GitHub requests to populate the GitOps group.

Every GitOps pull-request record carried on the SDLC bundle SHALL retain repository
identity and SHALL be identified by repository plus pull-request number, never by
pull-request number alone (FLT-BPR-02). A GitOps pull request whose number collides with
an application pull request SHALL remain a distinct item. Each GitOps pull-request record
SHALL expose its number, title, link, author, and merge time, and SHALL preserve any
deployment-environment attribution supplied by the shared bundle data (FLT-BPR-06). GitOps
pull requests SHALL NOT enter the application tracked-issue or other-pull-request grouping
(SDLC-VIS-03).

The matrix UI SHALL render the GitOps deployment group as its own repository-identified
section beneath the bundle, distinct from the application section, with its own count and
its own empty and error states. The section SHALL distinguish a successful-but-empty GitOps
comparison (a clear "no deployment changes" message) from an unavailable lookup (a distinct
unavailable or error message), mirroring FLT-BPR-10 and FLT-BPR-11. A bundle payload that
carries no GitOps fields at all (an older response produced before this group existed)
SHALL be treated as "GitOps availability unknown": the matrix SHALL NOT crash, SHALL NOT
render a GitOps section, and SHALL NOT claim the GitOps lookup succeeded or that the bundle
has no deployment changes.

The Unreleased row's current meaning (SDLC-VIS-11) SHALL be unchanged; it SHALL continue to
hold only genuinely in-flight tracked application work, and this requirement SHALL NOT place
GitOps pull requests in the Unreleased row.

Fleet Map's existing two-repository bundle-details display (FLT-BPR) SHALL continue to work
unchanged.

#### Scenario: SDLC-VIS-25.01 -- SDLC bundle reuses the shared GitOps group

- GIVEN the shared bundle enrichment has resolved a bundle's GitOps deployment pull
  requests and its GitOps availability status
- WHEN the SDLC plane builds that bundle's payload
- THEN the payload SHALL carry the GitOps pull-request group and its availability status
  from the shared bundle enrichment
- AND the plane SHALL NOT re-resolve the GitOps range or issue an additional GitHub request
  for the group

#### Scenario: SDLC-VIS-25.02 -- Same bundle shows the same contents from both surfaces

- GIVEN a released bundle with application and GitOps pull requests
- WHEN an operator opens that bundle from Fleet Map and from the matrix on the Delivery
  Kanban board
- THEN both surfaces SHALL show the same application pull-request set
- AND both surfaces SHALL show the same GitOps deployment pull-request set
- AND both surfaces SHALL clearly identify each repository

#### Scenario: SDLC-VIS-25.03 -- Same number in two repositories stays distinct

- GIVEN application pull request `#42` and GitOps pull request `#42` both belong to one
  bundle
- WHEN the matrix renders that bundle's contents
- THEN both pull requests SHALL appear, each under its own repository section with the
  correct link
- AND neither SHALL be dropped or merged as a duplicate of the other

#### Scenario: SDLC-VIS-25.04 -- GitOps pull requests do not enter application grouping

- GIVEN a bundle whose GitOps pull request resolves to no execution-record issue and whose
  number matches an application pull request grouped under a tracked issue
- WHEN the matrix groups the bundle's application pull requests
- THEN the GitOps pull request SHALL NOT appear under any tracked issue or under the
  application other-pull-request group
- AND the GitOps pull request SHALL appear only in the deployment group

#### Scenario: SDLC-VIS-25.05 -- Empty, unavailable, and legacy GitOps data are distinct

- GIVEN three bundles: one whose GitOps comparison succeeded with no pull requests, one
  whose GitOps lookup failed, and one whose payload carries no GitOps fields
- WHEN each bundle's contents render in the matrix
- THEN the successful-empty bundle SHALL show a deployment section with a clear "no
  deployment changes" empty state
- AND the failed bundle SHALL show a deployment section in an unavailable or error state,
  distinct from empty
- AND the legacy bundle SHALL render without a deployment section and without crashing, and
  SHALL NOT claim the GitOps lookup succeeded

#### Scenario: SDLC-VIS-25.06 -- Bundle PR count spans both repository groups

- GIVEN a bundle with three application pull requests and two GitOps deployment pull
  requests
- WHEN the bundle row summary renders
- THEN the pull-request count SHALL be five, counted across the application and deployment
  groups
- AND the tracked-issue count SHALL remain an application-repository count

#### Scenario: SDLC-VIS-25.07 -- Fleet Map behavior is preserved

- GIVEN a bundle with application and GitOps pull requests
- WHEN the operator opens that bundle in Fleet Map
- THEN the Fleet Map bundle details SHALL still render the application and GitOps groups as
  specified by FLT-BPR
- AND the SDLC matrix change SHALL NOT alter the Fleet Map bundle-details behavior

### Requirement: SDLC-VIS-22 -- Released Decision Independent of the Compare-Window Horizon

Whether a tracked execution-record issue is **released** or **Unreleased** SHALL be
decided by whether its delivering pull requests are actually contained in a shipped
bundle, not solely by whether a pull request falls inside one of the resolved bundles'
SHA compare windows. The resolved bundle set is bounded (the currently deployed bundles
plus the last `FD_RELEASE_HISTORY_LIMIT` distinct bundles from history), and the compare
windows span only from the oldest to the newest bundle in that set. A pull request merged
before the oldest resolved bundle therefore falls inside no window even though it is an
ancestor of every resolved bundle and is running on every hub cluster. Deciding
"released" by window membership alone wrongly reports such pre-horizon work as never
shipped, and the error grows with build cadence because a faster release cadence shortens
the span the resolved set covers.

The two conflated concerns SHALL be separated:

- **Per-bundle grouping** of recent pull requests (which recent bundle first introduced a
  pull request) SHALL continue to use the exact SHA-based compare windows, unchanged.
  Those windows remain correct for the recent frontier, including build lag near it.
- **The released-vs-unreleased decision** SHALL additionally treat a tracked work item as
  released when its merge time (`ClosedAt` / `MergedAt`) is at or before the **oldest
  resolved bundle's build date** (`Release.Date`). An item merged before the oldest bundle
  the dashboard can resolve is contained in that bundle and every newer one, so it SHALL
  be reported released, not Unreleased.

A tracked work item released only by this build-date boundary (window-unplaced but
pre-horizon) SHALL remain visible in a released position rather than being dropped: it
SHALL be grouped under the oldest resolved bundle row, or under a single collapsed
"Earlier releases" row. It SHALL NOT appear in the Unreleased row and SHALL NOT be
silently omitted from the matrix.

The decision SHALL be computed in-memory from the `Release.Date` fields already held on
the resolved bundles and the records' own merge times. It SHALL NOT issue any additional
GitHub request, open any new cache entry, or change the refresh cost or the
unauthenticated rate budget (SDLC-VIS-04). Per-pull-request ancestry probing against the
newest bundle's source revision SHALL NOT be used, because it would cost one GitHub call
per unplaced pull request on every refresh for a result the build-date boundary already
gives where precision matters.

Because the build-date boundary does not depend on pull-request-to-issue association
linkage, a pre-horizon item SHALL be reported released even when its association
cross-reference (SDLC-VIS-03) is momentarily unrecoverable; this also mitigates the
missing-association contributor for deep-tail work.

#### Scenario: SDLC-VIS-22.01 -- Pre-horizon item is released, not Unreleased

- GIVEN a tracked execution-record issue whose delivering pull request merged at or before
  the oldest resolved bundle's build date
- AND none of its pull requests appear in any resolved bundle's compare window
- WHEN the matrix renders
- THEN the issue SHALL appear in a released position, not in the Unreleased row

#### Scenario: SDLC-VIS-22.02 -- Pre-horizon released item stays visible

- GIVEN a tracked issue released only by the build-date boundary
- WHEN the matrix renders
- THEN the issue SHALL be grouped under the oldest resolved bundle row or a single
  collapsed "Earlier releases" row
- AND it SHALL NOT be silently dropped from the matrix

#### Scenario: SDLC-VIS-22.03 -- Recent per-bundle grouping is unchanged

- GIVEN a pull request that falls inside a resolved bundle's SHA compare window
- WHEN the matrix groups bundle contents
- THEN that pull request SHALL be grouped under the bundle whose window contains it,
  exactly as before the fix

#### Scenario: SDLC-VIS-22.04 -- Decision adds no GitHub calls

- GIVEN the SDLC plane recomputes the matrix on refresh
- WHEN it decides released versus Unreleased for every tracked record
- THEN it SHALL use only in-memory `Release.Date` and record merge-time comparisons
- AND it SHALL NOT issue any additional GitHub request on account of the decision

### Requirement: SDLC-VIS-12 -- Fleet Map Cross-Link

Activating a shipped bundle in the matrix, or a bundle in the freight bar, SHALL
jump to the Fleet Map with that bundle opened (consistent with the shared freight
bar, SDLC-VIS-07).

#### Scenario: SDLC-VIS-12.01 -- Shipped bundle jumps to the map

- GIVEN a shipped bundle row in the matrix
- WHEN the operator activates its bundle link
- THEN the Fleet Map SHALL open with that bundle selected

### Requirement: SDLC-VIS-26 -- Unreleased Row Links to Delivery

The Unreleased row SHALL offer a "Follow on Delivery" link that opens the Delivery
tab (FLT-DLV-01). Each Unreleased issue whose delivering pull request is a change
listed by the Delivery tab SHALL link to that change (`/delivery?change=<sha>`,
FLT-DLV-14), where its build, release, and promotion stages are shown. The matrix
itself SHALL keep showing no in-progress stage state (SDLC-VIS-11). When the
Delivery plane is not configured (FLT-DLV-01.02), the links SHALL be omitted.

#### Scenario: SDLC-VIS-26.01 -- Unreleased issue opens its change

- GIVEN an Unreleased issue delivered by pull request #997
- AND the Delivery tab lists the change for #997
- WHEN the operator follows the issue's Delivery link
- THEN the Delivery tab SHALL open with that change's details drawer

#### Scenario: SDLC-VIS-26.02 -- Delivery plane not configured

- GIVEN the Delivery plane is not configured
- WHEN the Unreleased row renders
- THEN it SHALL show no Delivery links

### Requirement: SDLC-VIS-20 -- Card Phase-Transition Flights

When an execution-record card changes phase between two SDLC snapshots, the whole
card SHALL fly from its old slot to its new slot rather than disappear from one
column and reappear in the next on the following refetch. The flying object SHALL be
a full-size clone of the card itself (its real size and content), not a shrunken
identicon or a glyph. The flight SHALL travel along an arc, mirroring the Fleet Map
promotion flights so the two surfaces read as one motion language. A mid-flight scale
swell MAY be used but SHALL stay subtle for a full-size card. The flight SHALL respect
the user's reduced-motion preference (`specs/standards/ui/accessibility.spec.md`): when
reduced motion is preferred, no flight SHALL play and cards SHALL snap to their new
slots.

The impact ("dust") burst is a Fleet-Map-only flourish: on the dense SDLC grid it
reads as noise, so the board SHALL NOT render it. Instead, when a flight lands the
flying clone SHALL cross-fade out while the settled card is revealed beneath it, so the
handoff from flying clone to resting card is seamless rather than a pop.

This behavior SHALL reuse the Fleet Map's flight motion rather than fork it: the arc
path, the impact burst, and the shared flight duration (`FLIGHT_MS`) SHALL be a
single shared presentation primitive used by both the Fleet Map (SVG, flying an
identicon) and the Agent SDLC board (DOM, flying a full card). The board SHALL NOT fork
the arc, dust, or timing; it consumes the shared primitive and simply omits the dust
burst when it renders a board flight.

Flights SHALL cover every phase change, not forward moves alone:

- A forward move (for example Spec -> Spec approved) SHALL fly forward.
- A backward move (a reject loop, for example Spec approved -> Spec) SHALL fly
  backward.
- A card entering the board at intake SHALL fly in (the board analogue of the Fleet
  Map's release-tray special case).
- The last phase -> Shipped hop SHALL fade the card out in its slot, because the
  release matrix lives on the Delivery tab (FLT-DLV-25). The board SHALL retain no
  separate ship-glyph animation.

Each simultaneous phase change in one refetch SHALL get its own flight.

#### Scenario: SDLC-VIS-20.01 -- Forward phase change flies the whole card

- GIVEN a card whose phase advances between two snapshots
- WHEN the board renders the new snapshot
- THEN a full-size clone of the card SHALL fly along an arc from its old column slot
  to its new column slot
- AND on landing the flying clone SHALL cross-fade into the settled card, with no
  separate impact burst on the board

#### Scenario: SDLC-VIS-20.02 -- Reject loop flies backward

- GIVEN a card whose phase moves to an earlier phase (a reject loop)
- WHEN the board renders the new snapshot
- THEN the card SHALL fly from its old slot back to the earlier phase's slot

#### Scenario: SDLC-VIS-20.03 -- Shipped hop fades the card out

- GIVEN a card whose phase reaches Shipped
- WHEN the board renders the new snapshot
- THEN the card SHALL fade out in its slot
- AND no separate ship-glyph animation SHALL play

#### Scenario: SDLC-VIS-20.04 -- Reduced motion suppresses flights

- GIVEN the user prefers reduced motion
- WHEN any card changes phase
- THEN no flight SHALL play
- AND the card SHALL snap to its new slot

#### Scenario: SDLC-VIS-20.05 -- No dust burst on the board

- GIVEN a card is flying between columns
- WHEN the board renders the flight
- THEN no impact ("dust") burst SHALL be rendered beside the flying card
- AND only the flying card clone SHALL be present in the flight overlay

#### Scenario: SDLC-VIS-20.06 -- Landing cross-fades into the settled card

- GIVEN a card clone has reached its destination slot
- WHEN the flight lands
- THEN the destination hold SHALL release so the settled card renders beneath the clone
- AND the spent clone SHALL cross-fade out, then be removed, rather than vanish abruptly

### Requirement: SDLC-VIS-21 -- Flight Detection and Stability

Phase-transition flights SHALL be derived purely by diffing the already-fetched SDLC
snapshot across polls (the board analogue of the Fleet Map's `computeFlights` pure
diff). A flight SHALL be emitted when a card's server **phase** changes between the
previous snapshot and the current one. Detection SHALL key off the server phase, NOT
the continuously aged copy, so the board's one-second continuous-aging re-render does
not spuriously emit or restart flights. No phase-transition flight SHALL cause a new
network call.

Active flights SHALL be registered with stable keys and self-expiring timers held in
a ref, with no effect-cleanup cancellation, mirroring the Fleet Map's flight registry
(`useFlights`). An unrelated poll or the one-second aging re-render landing mid-flight
SHALL NOT restart, cancel, or strand an in-flight flight.

While a flight is in the air, the destination SHALL NOT also show the resting card
(no double render): the destination slot SHALL be held (reserved placeholder or
skipped) until the flying copy lands, the board analogue of the Fleet Map's
`holdSeedById`. The source slot SHALL clear as the card departs so the card appears
to physically leave. When the flight lands, the hold SHALL release to the card's
current (aged) slot, not a stale one. The landing MAY occur at the computed
destination rect even when the destination column is scrolled such that the slot is
off-screen; the board SHALL NOT auto-scroll to it.

#### Scenario: SDLC-VIS-21.01 -- Flight is derived from the snapshot diff, not aging

- GIVEN the one-second continuous-aging re-render runs with no phase change
- WHEN the board re-renders
- THEN no flight SHALL be emitted
- AND no new network call SHALL be made

#### Scenario: SDLC-VIS-21.02 -- Aging re-render does not restart an in-flight flight

- GIVEN a card is mid-flight between columns
- WHEN the one-second aging re-render or an unrelated poll lands
- THEN the flight SHALL NOT restart, cancel, or strand

#### Scenario: SDLC-VIS-21.03 -- Destination holds until the card lands

- GIVEN a card is flying to its new column
- WHEN the board renders during the flight
- THEN the destination SHALL NOT show the resting card until the flight lands
- AND the source slot SHALL clear as the card departs

#### Scenario: SDLC-VIS-21.04 -- Simultaneous transitions each fly

- GIVEN two cards change phase in the same refetch
- WHEN the board renders the new snapshot
- THEN each card SHALL fly on its own flight

### Requirement: SDLC-VIS-24 -- Replay Recent Transitions on Load

A phase-transition flight (SDLC-VIS-20) is a point-in-time event: it plays only when a
card's phase changes between two live snapshots, so a viewer who was not watching the
board at that instant never sees it. Because real funnel transitions are infrequent and
the animation is brief, the board SHALL replay recent transitions when it first loads,
so it catches up on motion rather than appearing static.

On the first render, when there is no prior snapshot to diff, the board SHALL emit a
replay flight for every card whose time-in-phase is within a bounded recency window.
Each replay flight SHALL fly the card from its previous phase (the funnel-predecessor
column) into its current column; a card at the first column (intake) SHALL fly in with
no source column. Cards resting longer than the window SHALL NOT replay. Replay flights
SHALL be derived purely from the already-fetched snapshot (no new network call), SHALL
reuse the same shared flight primitive and landing cross-fade as live flights
(SDLC-VIS-20), and SHALL be capped so a busy board does not launch an unbounded swarm.
Replay SHALL respect the reduced-motion preference: when reduced motion is preferred, no
replay flight SHALL play and cards SHALL render in place.

#### Scenario: SDLC-VIS-24.01 -- Recent arrival replays on first load

- GIVEN the board loads with a card whose time-in-phase is within the recency window
- WHEN the board first renders
- THEN that card SHALL fly from its funnel-predecessor column into its current column
- AND its destination SHALL be held until the replayed flight lands

#### Scenario: SDLC-VIS-24.02 -- A settled card does not replay

- GIVEN the board loads with a card whose time-in-phase exceeds the recency window
- WHEN the board first renders
- THEN no replay flight SHALL play for that card
- AND the card SHALL render at rest in its column

#### Scenario: SDLC-VIS-24.03 -- Replay is derived from the snapshot alone

- GIVEN the board replays recent transitions on load
- WHEN it computes the replay flights
- THEN they SHALL be derived purely from the loaded snapshot
- AND no new network call SHALL be made

#### Scenario: SDLC-VIS-24.04 -- Reduced motion suppresses replay

- GIVEN the user prefers reduced motion
- WHEN the board first loads with recently-arrived cards
- THEN no replay flight SHALL play
- AND the cards SHALL render in place

### Requirement: SDLC-VIS-13 -- SLE Values Are Configuration

Per-phase SLE values SHALL be configuration, not code, supplied as `FD_*`
environment variables set in hypershell-gitops, consistent with the dashboard's
existing `FD_*` configuration and the "separate configuration from code"
convention. The BFF SHALL ship sensible per-phase defaults overridable per
environment. Changing an SLE SHALL NOT require a code change.

#### Scenario: SDLC-VIS-13.01 -- SLE overridden per environment

- GIVEN a per-phase SLE environment variable is set in hypershell-gitops
- WHEN the dashboard computes that column's SLE line and escalation threshold
- THEN it SHALL use the configured value
- AND omitting the variable SHALL fall back to the built-in default

### Requirement: SDLC-VIS-14 -- Label-Event History and Rework From the Timeline

The GitHub-label adapter SHALL reconstruct each in-scope issue's label-event history
from the GitHub Issue Events / Timeline API, reading `labeled` and `unlabeled`
events with their timestamps. Time-in-phase (SDLC-VIS-08), the per-column SLE
crossing (SDLC-VIS-10), and the rework count (SDLC-VIS-09) SHALL all be derived from
this reconstructed history. The rework count SHALL specifically be the count of
`labeled` events for the reject labels, since the funnel removes a reject label on
retry and the live label set does not retain it.

This reconstruction SHALL run inside the bounded, shared refresh loop (SDLC-VIS-04),
paginated and rate-limit-aware, and SHALL NOT be performed per viewer request.

#### Scenario: SDLC-VIS-14.01 -- Time-in-phase from the latest phase label event

- GIVEN an issue whose current phase label was applied at a known time
- WHEN the adapter builds the snapshot
- THEN the issue's time-in-phase SHALL be measured from that `labeled` event

#### Scenario: SDLC-VIS-14.02 -- Rework count survives reject-label removal

- GIVEN an issue that was labeled `agent/review-spec-rejected`, had it removed on
  retry, and was labeled rejected again
- WHEN the adapter computes the rework count
- THEN the count SHALL be 2, derived from the two `labeled` events

### Requirement: SDLC-VIS-15 -- Domain Observability Probes

The Agent SDLC tab SHALL publish typed workflow and dependency facts through the
dashboard's fan-out observability port, consistent with the "domain probes for UI
observability" convention and `specs/standards/ui/domain-observability.spec.md`.
SDLC load SHALL publish a workflow probe with outcomes `started`, `succeeded`,
`failed`, and `cancelled`. Production browser and BFF code SHALL NOT make raw
console or direct telemetry calls.

#### Scenario: SDLC-VIS-15.01 -- SDLC load publishes workflow outcomes

- GIVEN the Agent SDLC tab loads its data
- WHEN the load succeeds, fails, or is cancelled
- THEN a workflow probe SHALL be published with the corresponding outcome
- AND no raw console or direct telemetry call SHALL be made in production code

### Requirement: SDLC-VIS-16 -- Accessibility and Localization

Every signal on the Agent SDLC tab SHALL be perceivable without color as the sole
channel (`specs/standards/ui/accessibility.spec.md`): time-in-phase, SLE crossing,
rework severity, escalation state, and deployment/drift SHALL each carry a
non-color cue (text, icon, shape, or position). All user-visible strings, including
relative timestamps such as "merged Nd ago" and any caller-supplied fallback labels
in reusable presentation helpers, SHALL be localized messages. Interactive elements
SHALL be keyboard operable and expose accessible names.

#### Scenario: SDLC-VIS-16.01 -- Non-color cue for escalation

- GIVEN a card in the Escalation lane
- WHEN it renders
- THEN its escalated state SHALL be conveyed by a non-color cue in addition to any
  color

#### Scenario: SDLC-VIS-16.02 -- Relative timestamp is localized

- GIVEN a shipped issue showing "merged Nd ago"
- WHEN the UI renders it
- THEN the string SHALL come from the localized message catalog

### Requirement: SDLC-VIS-17 -- Access Control

The `/api/sdlc` plane and the Agent SDLC view SHALL use the fleet dashboard's
existing authentication middleware and SAR authorization firewall; they SHALL NOT
introduce a separate access-control path. When auth is disabled (dev mode), the
plane and view SHALL remain open, matching the other planes.

#### Scenario: SDLC-VIS-17.01 -- SDLC plane honors the existing SAR gate

- GIVEN auth is enabled and the caller is not authorized by the SAR firewall
- WHEN the caller requests `GET /api/sdlc`
- THEN the BFF SHALL deny the request through the same middleware as the other
  planes

### Requirement: SDLC-VIS-18 -- Approved Mockup and Design-Review Stories

Because the Agent SDLC tab is a production page, its approved visual design
SHALL be represented by a mockup trio under
`specs/web-console/mockups/dashboards/` following the existing dashboard-mockup
convention: a dashboard surface (`agent-sdlc-dashboard.tsx`), a shell-wrapped
design-review Storybook story titled under `Mockups/Dashboards/*`, and a shell-free
parity Storybook story titled under `Parity/Dashboards/*`. The mockup SHALL defer to
PatternFly 6 components and design tokens, reuse canonical shared components rather
than bespoke ones, and follow the repo UI standards; where the attached issue spike
and an existing pattern or spec disagree, the existing pattern or spec SHALL win.
The mockup TSX and CSS SHALL pass
`skills/web-console/ui-change-flow/scripts/check_mockup_patternfly.py`, and the production
page SHALL go through `skills/build/ui-build-gate/SKILL.md`. The spike attached to
HYPERSHELL-401 is illustrative only and SHALL NOT be copied literally.

#### Scenario: SDLC-VIS-18.01 -- Approved design exists as a parity story

- GIVEN the Agent SDLC tab is built
- WHEN the production page is verified against its approved design
- THEN a `Parity/Dashboards` Storybook story for the Agent SDLC tab SHALL exist and
  pass the mockup PatternFly check

### Requirement: SDLC-VIS-19 -- Tests and Storybook

The repository SHALL include: BFF tests for the SDLC source (snapshot envelope,
never-refreshed 503, stale-serving 200, PR-driven bundle contents grouped into tracked
issues and other pull requests, the bundle carrying a separate GitOps deployment group
and its availability status from the shared bundle enrichment with GitOps pull requests
kept out of the application tracked-issue and other-pull-request groups (SDLC-VIS-25), a
tracked issue delivered by multiple PRs in one bundle grouped once, the Unreleased row reduced to shipped issues merged after the newest
resolved bundle, a shipped record whose merge time precedes the oldest resolved bundle's
build date landing in a released row rather than Unreleased with no additional GitHub call
(the compare-window horizon regression, SDLC-VIS-22), rework-from-timeline counting,
an allowed-only issue (carrying `agent/allowed` with no `agent/execution-record`) landing
in Intake with PhaseSince from the `agent/allowed` labeled event, and an inert Jira-origin
record (carrying `agent/execution-record` but not `agent/allowed`) absent from the listing
(the ingestion filter regression, SDLC-VIS-23)) and
for the `SdlcStateProvider` port
with its GitHub adapter; UI tests for the wire mapper, the tab shell and shared
freight-bar coupling, the aging-board position and SLE line, the rework meter encoding,
the escalation lane ordering, the phase-transition flight detection (a flight is emitted
on a server-phase change, forward and backward, and not on the one-second aging
re-render), the flight registry stability (an aging re-render or unrelated poll does not
restart or strand an in-flight flight) and reduced-motion suppression, the matrix
including both bundle groups and the Unreleased row, the matrix rendering the GitOps
deployment section with distinct empty, unavailable, and legacy-missing-fields states and a
same-number-in-two-repositories case kept distinct, a bundle PR count spanning both
repository groups, and the application and GitOps contents matching between the Fleet Map
and matrix surfaces for the same bundle (SDLC-VIS-25); and Storybook stories for default,
loading, stale, empty-lane, and mid-flight states using a mock SDLC port.

#### Scenario: SDLC-VIS-19.01 -- Storybook shows the board and matrix from a mock port

- GIVEN a mock SDLC port fixture with issues across phases and a release history
- WHEN the default Agent SDLC Storybook story renders
- THEN it SHALL show the aging board, the rework meters, the escalation lane, and
  the release x hub-cluster matrix with its bundle contents grouped into tracked
  issues and other pull requests, including the Unreleased row

### Requirement: SDLC-VIS-23 -- Ingestion Filter Uses the Authorization Gate

The GitHub-label adapter SHALL use `agent/allowed` as the ingestion filter for the
SDLC board listing query. The listing SHALL request
`GET /repos/{repo}/issues?labels=agent/allowed&state=all&...` so that every
authorized issue (any state) is ingested whether or not it carries
`agent/execution-record`. The Intake phase entry marker SHALL be `agent/allowed`, so
an issue carrying only `agent/allowed` and no further funnel label resolves to Intake
with its time-in-phase measured from when the `agent/allowed` label was applied.

`agent/allowed` is the human authorization gate that admits an issue to autonomous
development (`specs/standards/sdlc/jira-github-sync.spec.md`, SDLC-JIRA-01). It is
the entrance to the funnel: the moment a human authorizes a work item is the
moment it enters the funnel, not the later bookkeeping step that applies
`agent/execution-record`.

The board SHALL show:

| State                                                             | Shown on the board |
| ----------------------------------------------------------------- | ------------------ |
| Pre-ingest GitHub-origin item (authorized, not yet ingested)      | Yes                |
| Inert Jira-origin execution record (ingested, not yet authorized) | No                 |
| Authorized execution record (both labels present)                 | Yes                |

Inert Jira-origin records are excluded on purpose: an inert record is
un-authorized and cannot be acted upon by the funnel (SDLC-JIRA-01). Showing it on
the board would place inert, un-actionable work in the funnel view alongside
authorized work, which misrepresents the funnel's scope. The board answers
"what is in the authorized funnel?", and an inert record is not in the authorized
funnel.

Every issue that carries `agent/execution-record` AND `agent/allowed` SHALL appear
and resolve to its current phase.

The listing SHALL be a single issues-by-label query per product repository and
SHALL use the refresh cadence defined by SDLC-VIS-04.

#### Scenario: SDLC-VIS-23.01 -- Allowed-only issue appears in Intake

- GIVEN a GitHub issue carrying `agent/allowed` and a scope label but no
  `agent/execution-record`
- WHEN the SDLC board renders
- THEN the issue SHALL appear in the Intake column

#### Scenario: SDLC-VIS-23.02 -- PhaseSince from the authorization event

- GIVEN an allowed-only issue (no further funnel label)
- WHEN the adapter computes its PhaseSince
- THEN PhaseSince SHALL equal the timestamp of the `agent/allowed` labeled event

#### Scenario: SDLC-VIS-23.03 -- Authorized execution records resolve to their phase

- GIVEN an issue carrying both `agent/allowed` and `agent/execution-record` along
  with a funnel phase label (for example `agent/reviewable-spec`)
- WHEN the SDLC board renders
- THEN the issue SHALL resolve to its current phase (Spec in this example)
- AND its time-in-phase and rework count SHALL be computed from its funnel phase labels

#### Scenario: SDLC-VIS-23.04 -- One listing query per refresh

- GIVEN the SDLC plane refreshes
- WHEN it lists in-scope issues
- THEN it SHALL issue one `agent/allowed` issues-by-label query per product repository
- AND the refresh cadence SHALL be the one defined by SDLC-VIS-04

#### Scenario: SDLC-VIS-23.05 -- Inert Jira-origin record excluded from the board

- GIVEN a Jira-origin execution record carrying `agent/execution-record` and a scope
  label but NOT `agent/allowed`
- WHEN the SDLC board renders
- THEN the record SHALL NOT appear on the board
- AND this exclusion is deliberate: the board uses the authorization gate as the
  funnel entrance, and an inert record is not authorized

## Non-Goals

- A durable SDLC history or analytics store. Label history is reconstructed live
  from the GitHub timeline; a retained store would be a new api-server plugin and
  migration, out of scope for this BFF-only tab.
- Implementing the Jira adapter. This spec defines the `SdlcStateProvider` seam and
  ships only the GitHub adapter.
- Deriving SLE values from historical percentiles. SLEs are per-phase configuration
  with sensible defaults; percentile derivation depends on a retained history store
  and is a future enhancement.
- Push / websocket updates. "Near real time" is bounded polling against the cached
  plane; no push infrastructure exists.
- Changing the funnel label state machine, the promotion mechanics, or the
  bundle-resolution pipeline themselves.
- Moving bundle membership behind the state provider port; bundle membership stays
  the shared GitHub bundle concern whichever state adapter is active.
