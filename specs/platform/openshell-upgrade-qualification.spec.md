# OpenShell Upgrade Qualification

**Date:** 2026-12-16
**Status:** Active

**ID prefix:** CICD-UPQ
**Transitional:** [`openshell-upgrade-qualification.transitional.spec.md`](./openshell-upgrade-qualification.transitional.spec.md) (CICD-UPQT: the legacy managed gateway fixture and the gateway HTTP probe, kept while OSG-SVXT exists)

## Purpose

An OpenShell bump changes the gateway, supervisor, chart and CLI that every
HyperShell gateway runs. A bump can pass every build and unit test and still
break the way managed sandbox services are exposed
([`sandbox-service-exposure.spec.md`](./sandbox-service-exposure.spec.md)): a
changed chart default, a changed `WatchServiceRoutes` contract, a changed
supervisor listener, or a changed TLS behavior. This spec defines how each
bump is reviewed and qualified so that such a break blocks the bump instead of
reaching a gateway.

Qualification has two parts:

1. **Release review.** The author of a bump reads the upstream release and the
   candidate images and records how each service-exposure contract surface is
   affected. The `update-openshell` skill
   (`skills/tooling/update-openshell/SKILL.md`) carries this procedure.
2. **Live qualification.** The live OpenShell upgrade test
   (`scripts/openshell-upgrade-test/`, procedure in
   `skills/tooling/test-openshell-upgrade/SKILL.md`) moves disposable fixture
   gateways from the old stack to the candidate stack and records a result for
   each required check. It proves active exposure through the real application
   ingress, not through the OpenShell gateway. A qualifying run uses only the
   approved hyp0 clusters. Runs on Kind or in a pull request's environment help
   diagnosis but do not qualify a bump.

A run ends with one of three verdicts: `PASS`, `FAIL` or `INCOMPLETE`. Only a
complete run with `PASS` on a qualification target qualifies a bump. A run that
cannot show that the application path works does not pass.

This spec adds no gateway or supervisor upgrade feature. Qualification never
changes a gateway that the run did not create.

## Scope

**In scope:**

- Every change that moves `OPENSHELL_TAG`, an OpenShell gateway, supervisor,
  sandbox or CLI image pin, or the vendored OpenShell chart (an **OpenShell
  bump**), whether a person, the `update-openshell` agent or Renovate
  (`openshell-image-auto-update.spec.md`) opens it.
- The `update-openshell` and `test-openshell-upgrade` skills.
- The upgrade test harness: `lib.sh`, `run.sh`, `render.py`, `publish.sh` and
  their shell tests.
- The opt-in `OpenShell upgrade (opt-in)` job in `.github/workflows/e2e.yml`,
  which is the automated consumer of the verdict.

**Out of scope:**

- Native gRPC to workloads (OSG-SVCX-10).
- Changes to existing gateways, live cutovers of existing gateways, production
  upgrades and any bypass of the normal rollout and promotion process.
- Qualification on any cluster other than the approved qualification clusters
  (CICD-UPQ-04), and changes to deployed environments.

## Terminology

| Term | Meaning |
|------|---------|
| **Old stack** | The API server, controller and OpenShell pins of the base branch. |
| **Candidate stack** | The base branch with the bump applied: its API server, controller, and the candidate OpenShell images and chart. |
| **Candidate images** | The OpenShell gateway, supervisor and sandbox images that the candidate stack deploys, identified by digest. |
| **Fixture** | A gateway, sandbox, service or credential that one run creates for itself. Its name carries the run identity. |
| **Check** | One expected outcome that the harness evaluates and records as one result row. Each check has a stable check ID. |
| **Mandatory check** | A check that must be present with verdict `PASS` for the run to pass. |
| **Optional check** | A check that may be skipped or absent without effect on the verdict. |
| **Required check set** | The list, kept in one place in the harness, of every check that a complete run records: check ID, fixture, phase, class (mandatory or optional), and the evidence that a mandatory check must record to count. |
| **Active exposure** | A managed gateway whose `service_exposure_state` is `enabled` (OSG-SVCX-02), so its services are served through the application Gateway (OSG-ROUT-18). |
| **Application path** | Client to the spoke-local application Gateway listener, then to the supervisor application listener (TCP 9443) of the owning sandbox, then to the workload port (OSG-SVCX-09). |
| **Approved qualification clusters** | The ManagedClusters `hyp0`, `hyp0-spoke0`, `hyp0-spoke1` and `hyp0-spoke2`. Only these clusters are in the scope of live qualification. |
| **Qualification target** | A disposable HyperShell installation in its own namespace on an approved qualification cluster, run with the `generic` driver, whose fixtures are placed only on approved qualification clusters (CICD-UPQ-04). Only a run on a qualification target can qualify a bump. |
| **Diagnostic target** | Any other target that the harness supports: a `make kind-up` cluster (`kind` driver) or a pull request's ephemeral OpenShift environment (`openshift-pr` driver). A run there helps diagnosis and never qualifies a bump. |
| **Gateway HTTP probe** | A request for a service host sent to the HTTP port of the OpenShell gateway's own Service. It tests gateway-mediated forwarding only. |

## Fixture matrix

Each fixture is observed before and after the candidate upgrade. The table
summarizes the required outcomes; the requirements below define them.

| Fixture | Requirement | Expected outcome before and after the candidate upgrade |
|---|---|---|
| Release installed, exposure inactive | CICD-UPQ-05 | A missing, blank or nonmatching cluster allowlist keeps exposure off. No application route, service report or authentication resource appears. The effective routing value stays unchanged. A fresh managed gateway has no legacy URL. |
| Exposure active | CICD-UPQ-06 | Discovery is on by default and `enable_gateway_service_routing` is `false`. A service exposed before the bump works after reconciliation. A service exposed after the bump, and a service on a gateway created on the candidate stack, work. |
| Legacy managed gateway | CICD-UPQT-01, CICD-UPQT-02 | Existing gateway-mediated routing survives the bump with no implicit cutover. An explicit cutover on a disposable fixture works, and no later reconciliation or upgrade restores gateway forwarding. |
| Explicit opt-out | CICD-UPQ-07 | A gateway-level disable persists through reconciliation and the upgrade. Routes and grants stay withdrawn. Re-enabling restores services with sign-in required. |

## Requirements

### Requirement: CICD-UPQ-01 -- Every OpenShell Bump Is Qualified

An OpenShell bump SHALL NOT merge until both parts of qualification are
recorded on its pull request:

1. the release review of CICD-UPQ-02, and
2. the report of a complete live qualification run (CICD-UPQ-15) on a
   qualification target (CICD-UPQ-04) whose overall verdict is `PASS`, run
   against the candidate images of the pull request's head commit.

A report from a diagnostic target, an earlier head commit, or other candidate
image digests SHALL NOT qualify the bump. When the pull request gets a new head
commit, for example through a rebase, or its pins change, the run SHALL be
repeated. The author SHALL also rebase and repeat the run when, after the
report's base commit, the base branch changes the OpenShell pins, the vendored
OpenShell chart, or the service-exposure code of the API server or controller. A
base branch that moves in other ways does not require a new run. The merge
queue does not run live qualification, and its checks do not replace the report.

A bump that is opened before this qualification exists and is still open when it
lands SHALL be qualified under this spec before it merges.

The `update-openshell` skill SHALL NOT mark a bump ready for review without the
release review, and SHALL tell the author how to start the live run. The
`test-openshell-upgrade` skill SHALL state that only a complete `PASS` report
qualifies a bump.

#### Scenario: CICD-UPQ-01.01 -- Rebased bump needs a new run

- GIVEN an OpenShell bump pull request with a `PASS` report for head commit A
- WHEN the author rebases the pull request onto a newer base, which produces head commit B
- THEN the report for commit A SHALL NOT qualify the bump
- AND the bump SHALL merge only after a complete run for commit B reports `PASS`

#### Scenario: CICD-UPQ-01.02 -- Incomplete report does not qualify

- GIVEN an OpenShell bump pull request whose latest report has the verdict `INCOMPLETE`
- WHEN a reviewer evaluates it for merge
- THEN the bump SHALL NOT be considered qualified

#### Scenario: CICD-UPQ-01.03 -- Diagnostic pass does not qualify

- GIVEN an OpenShell bump pull request whose only report comes from the `OpenShell upgrade (opt-in)` job in its PR environment
- AND that report has the overall verdict `PASS`
- WHEN a reviewer evaluates it for merge
- THEN the bump SHALL NOT be considered qualified
- AND the bump SHALL merge only after a complete run on a qualification target reports `PASS`

#### Scenario: CICD-UPQ-01.04 -- Base branch moves without a new head commit

- GIVEN an OpenShell bump pull request with a `PASS` report from a qualification target for head commit A
- WHEN the base branch gains commits that change none of the OpenShell pins, the vendored chart and the service-exposure code
- THEN the report for commit A SHALL still qualify the bump

### Requirement: CICD-UPQ-02 -- Release Review on Every Bump

For every bump, the `update-openshell` skill SHALL require the author to review
these sources and to record the result in the pull request, one entry per
surface, each marked unchanged, changed and adapted, or changed and blocking:

| Surface | What the author checks |
|---|---|
| Upstream release notes | Every release between the old and the candidate tag, including skipped ones. |
| Chart defaults | Every changed default in the vendored chart, in particular `enable_gateway_service_routing` and every setting that controls service hosts, listeners or TLS. |
| Rendered settings | The `gateway.toml` and Helm values that the candidate stack renders for a `managed` gateway, compared with the old stack. Every changed key traces to the bump or to the release notes. |
| Protocol changes | Changes in the protos HyperShell vendors and in the gateway and supervisor wire behavior. |
| Discovery | The `WatchServiceRoutes` snapshot and update semantics, relist behavior, and the grant that the discovery reader needs (OSG-SVCX-06). |
| Route lifetime | Route lease length, renewal, expiry and withdrawal (OSG-SVCX-05, OSG-SVCX-06). |
| Installation identity | The fields that identify a service installation and its route version (OSG-SVCX-02 terminology, OSG-SVCX-14). |
| Supervisor endpoint | The supervisor application listener settings, its port, and the endpoint schema the gateway reports (OSG-SVCX-08, OSG-SVCX-09). |
| TLS | TLS version, key exchange groups and certificate identity on the supervisor listener and the discovery connection (OSG-SVCX-15, OSG-SVCX-22, OSG-SVCX-26). |

The author SHALL verify each surface against the candidate images by digest:
the capabilities the candidate gateway advertises, the rendered configuration,
and the listener the candidate supervisor serves. A successful build, a passing
unit test or a matching version string SHALL NOT count as evidence that a
surface is compatible (OSG-SVCX-01).

These outcomes are release blocking. The bump SHALL NOT merge until HyperShell
is adapted and the run is repeated:

- the candidate gateway does not advertise `WatchServiceRoutes`, or changes its
  snapshot, update or lease semantics without a matching control-plane change;
- the candidate chart or controller would render
  `enable_gateway_service_routing = true` for a `managed` gateway whose routing
  record is `disabled` (OSG-ROUT-13, OSG-SVXT-03);
- the supervisor application listener, its port or its endpoint schema changes
  without a matching control-plane change;
- a required hop no longer negotiates TLS 1.3 with `X25519MLKEM768`, or the
  supervisor certificate identity changes (OSG-SVCX-15);
- a rendered setting changes that neither the bump nor the release notes
  explain;
- a mandatory check of the live run reports `FAIL` or the run is `INCOMPLETE`.

#### Scenario: CICD-UPQ-02.01 -- Matching version string is not evidence

- GIVEN a candidate release whose version string matches a build that was compatible before
- AND the candidate gateway image does not advertise `WatchServiceRoutes`
- WHEN the author performs the release review
- THEN the discovery surface SHALL be recorded as changed and blocking
- AND the bump SHALL NOT merge

#### Scenario: CICD-UPQ-02.02 -- Chart default flips gateway routing

- GIVEN a candidate chart that changes the default of `enable_gateway_service_routing`
- WHEN the author compares the rendered settings of a `managed` gateway on both stacks
- THEN the review SHALL record whether the rendered value for each routing record stays as OSG-ROUT-13 and OSG-SVXT-01 define
- AND any `managed` gateway with record `disabled` that would render `true` SHALL block the bump

### Requirement: CICD-UPQ-03 -- Managed-Mode Routing Guidance

The `update-openshell` and `test-openshell-upgrade` skills SHALL document the
managed-mode routing matrix, consistent with OSG-ROUT-13 and OSG-SVXT-01:

| Workspace mode | Routing record | Rendered `enable_gateway_service_routing` | Where services are served |
|---|---|---|---|
| `shared`, `operator` | absent | `true` | Gateway-mediated URLs |
| `managed` | `disabled` | `false` | Application Gateway only, while exposure is `enabled` |
| `managed` | `legacy` (transitional, OSG-SVXT-01) | `true`, rendered explicitly on a chart or bundle change | Gateway-mediated URLs until cutover or opt-out |
| `managed` | absent (transitional, OSG-SVXT-01) | none until the controller establishes the record | As for the established record |

The skills SHALL NOT advise turning on gateway service routing for every gateway,
or for any `managed` gateway, as a compatibility fix. A learnings entry that
records such a fix for an earlier release SHALL be marked historical, SHALL name
the release it applied to, and SHALL point to the matrix. The skills SHALL list
the required evidence and the release-blocking outcomes of CICD-UPQ-02 and the
verdict rules of CICD-UPQ-14.

#### Scenario: CICD-UPQ-03.01 -- Historical workaround is not current advice

- GIVEN the learnings entry for OpenShell v0.1.10 that set `enable_gateway_service_routing` to `true` on every gateway
- WHEN an author reads the `update-openshell` skill during a later bump
- THEN the entry SHALL be marked historical
- AND the skill SHALL direct the author to the managed-mode routing matrix instead

### Requirement: CICD-UPQ-04 -- Qualification Target and Disposable Fixtures

The harness SHALL run only against a HyperShell installation whose API server
and controller nobody else reconciles. It supports two kinds of target:

| Target | Driver | Installation | Fixture clusters | Can qualify a bump |
|---|---|---|---|---|
| Qualification target | `generic` | A disposable installation in its own namespace on an approved qualification cluster | Approved qualification clusters only | Yes |
| Diagnostic target | `kind` | A `make kind-up` cluster | The Kind cluster | No |
| Diagnostic target | `openshift-pr` | The pull request's ephemeral OpenShift environment (`ephemeral-pr-environments.spec.md`) | The ManagedClusters that this PR environment registers | No |

Live qualification SHALL use only the approved qualification clusters. The PR
environments' shared OpenShift cluster is not an approved qualification cluster,
so a run there is diagnostic only.

The harness SHALL enforce the fixture clusters with the setting
`UPGRADE_TEST_ALLOWED_CLUSTERS`, a comma-separated list of ManagedCluster names.
The setting is required for every driver that targets a long-lived cluster
(`generic` and `openshift-pr`) and has no default. It is not used with the
`kind` driver. `doctor` and every mutating phase SHALL stop with a configuration
error when:

- the driver is `generic` or `openshift-pr` and the setting is unset or blank;
- a ManagedCluster that a fixture placement selects is not in the list;
- the driver is `generic` and an entry is not an approved qualification cluster;
- the driver is `openshift-pr` and an entry is not a ManagedCluster that the PR
  environment registered itself.

The harness SHALL keep the list of approved qualification clusters in one place,
and the `test-openshell-upgrade` skill SHALL record it. A change to that list is
a change to the qualification scope and needs review like any other change to
this spec.

The harness SHALL record in `verdict.json` whether the run used a qualification
target (CICD-UPQ-13). A run is on a qualification target only when the driver is
`generic` and every fixture cluster is an approved qualification cluster. The
report of a run on a diagnostic target SHALL say that it is diagnostic and cannot
qualify a bump. The verdict rules (CICD-UPQ-14) are the same for both kinds of
target.

The run SHALL create its own fixtures, SHALL name each with its run identity, and
SHALL delete them at cleanup. The run SHALL NOT change, cut over, opt out,
restart a sandbox of, upgrade or delete any gateway that it did not create. It
SHALL NOT change GitOps sync, release promotion or rollout controls. It SHALL
change service-exposure settings, such as the API server's
`HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS`, only on the API server of the
installation under test, and SHALL restore them at cleanup.

#### Scenario: CICD-UPQ-04.01 -- Cluster outside the approved list

- GIVEN the `generic` driver and `UPGRADE_TEST_ALLOWED_CLUSTERS=hyp0-spoke1`
- WHEN the fixture placement selects the ManagedCluster `hyp1-spoke0`
- THEN `doctor` SHALL report a configuration error that names `hyp1-spoke0`
- AND no phase SHALL create a fixture or change a Deployment

#### Scenario: CICD-UPQ-04.02 -- Setting missing for a live cluster

- GIVEN the `generic` driver and no `UPGRADE_TEST_ALLOWED_CLUSTERS`
- WHEN the operator runs `doctor`
- THEN `doctor` SHALL fail and name the missing setting

#### Scenario: CICD-UPQ-04.03 -- Gateways of others are untouched

- GIVEN an installation with a gateway that the run did not create
- WHEN a complete run and its cleanup finish
- THEN that gateway's `generation`, `service_discovery_enabled`, routing record, deployed bundle and sandbox pods SHALL be unchanged

#### Scenario: CICD-UPQ-04.04 -- Allowlist entry outside the approved scope

- GIVEN the `generic` driver and `UPGRADE_TEST_ALLOWED_CLUSTERS=hyp0-spoke1,hyp1-spoke0`
- WHEN the operator runs `doctor`
- THEN `doctor` SHALL report a configuration error that names `hyp1-spoke0` as not an approved qualification cluster
- AND no phase SHALL create a fixture or change a Deployment

#### Scenario: CICD-UPQ-04.05 -- PR environment run is diagnostic

- GIVEN the `openshift-pr` driver, with `UPGRADE_TEST_ALLOWED_CLUSTERS` set to the ManagedCluster that the PR environment registered
- WHEN a complete run finishes with every mandatory check `PASS`
- THEN `verdict.json` SHALL record that the run did not use a qualification target
- AND the PR comment and the reports SHALL say that the run is diagnostic and cannot qualify a bump

#### Scenario: CICD-UPQ-04.06 -- PR environment run outside its environment

- GIVEN the `openshift-pr` driver
- WHEN `UPGRADE_TEST_ALLOWED_CLUSTERS` is unset, or names a ManagedCluster that the PR environment did not register
- THEN `doctor` SHALL fail with a configuration error that names the setting or the ManagedCluster

### Requirement: CICD-UPQ-05 -- Exposure Inactive Fixture

The run SHALL qualify a managed fixture gateway on a cluster that the API
server's `HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS` does not permit (OSG-SVCX-02).
The fixture SHALL have a sandbox that declares a service with
`openshell service expose`. The run SHALL check the fixture with the variable
unset on the old stack, through the candidate upgrade, and on the candidate
stack. On the candidate stack it SHALL also check it with a blank value and with
a value that names only another cluster ID.

For every variant, before and after the upgrade, the run SHALL record:

- `service_discovery_enabled` stays absent (OSG-SVCX-02);
- the API withholds the fixture's service inventory and rejects service writes
  as OSG-SVCX-02 defines;
- no application route, Service, EndpointSlice, backend TLS policy, OAuth2 Proxy
  or identity-provider client exists for the fixture;
- the controller sends no service report for the fixture;
- the effective deployed `enable_gateway_service_routing` value equals its value
  before the upgrade;
- a managed fixture gateway created on the candidate stack while the cluster is
  not permitted renders `enable_gateway_service_routing = false` and its
  services have no `legacy_url` and no gateway-mediated URL that answers.

After these checks, the run MAY add the fixture's cluster to the allowlist to
create the restart cases of CICD-UPQ-11 on this fixture.

When the run qualifies the inactive and active fixtures on the same cluster, it
SHALL qualify them in separate upgrade passes, because the allowlist applies to
the whole cluster. When two or more permitted clusters are available, it MAY
place them on different clusters in one pass.

#### Scenario: CICD-UPQ-05.01 -- Blank allowlist keeps exposure off

- GIVEN the candidate stack with `HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS` set to a blank value
- WHEN a user exposes a service in the inactive fixture's sandbox
- THEN no application route or authentication resource SHALL appear for the fixture
- AND the routing value that the fixture's gateway uses SHALL be unchanged

#### Scenario: CICD-UPQ-05.02 -- Nonmatching allowlist keeps exposure off

- GIVEN the candidate stack with `HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS` naming only another cluster
- WHEN the controller reconciles the inactive fixture
- THEN the controller SHALL send no service report for it
- AND the API SHALL withhold its service inventory

### Requirement: CICD-UPQ-06 -- Exposure Active Fixture

The run SHALL qualify a managed fixture gateway that the old stack creates on a
permitted cluster with application ingress configured (OSG-SVCX-21). Before the
upgrade the run SHALL record that `service_discovery_enabled` is `true`, that the
routing record is `disabled`, and that the rendered `gateway.toml` contains
`enable_gateway_service_routing = false` (OSG-SVCX-02.01, OSG-ROUT-13.04).

The run SHALL expose service A before the upgrade and SHALL prove it with the
active exposure probe (CICD-UPQ-08). After the candidate upgrade and the
controller's reconciliation, the run SHALL:

- prove service A again, with its sandbox still on the supervisor it started
  with;
- expose a second service B after the upgrade and prove it;
- create a new managed fixture gateway on the candidate stack, expose a service
  there and prove it;
- record that every rendered `gateway.toml` of these gateways still contains
  `enable_gateway_service_routing = false`.

Unavailable application ingress SHALL NOT be recorded as a pass or as an
expected skip. It SHALL make the affected mandatory checks `SKIP` with the
reason, and the run `INCOMPLETE` (CICD-UPQ-14).

#### Scenario: CICD-UPQ-06.01 -- Service exposed before the bump survives

- GIVEN the active fixture on the old stack with service A proven through the application path
- WHEN the gateway moves to the candidate bundle and the controller reconciles it
- THEN service A SHALL answer through the application path with its expected response
- AND its sandbox pod UID and supervisor image digest SHALL equal their values before the upgrade

#### Scenario: CICD-UPQ-06.02 -- Fresh installation on the candidate

- GIVEN the candidate stack
- WHEN the run creates a managed gateway, a sandbox and an exposed service
- THEN the service SHALL pass the active exposure probe
- AND the gateway's rendered `gateway.toml` SHALL contain `enable_gateway_service_routing = false` from its first provisioning pass

#### Scenario: CICD-UPQ-06.03 -- Missing application ingress

- GIVEN a qualification cluster without configured application ingress
- WHEN the run reaches the active exposure checks
- THEN those checks SHALL be recorded as `SKIP` with a reason that names application ingress
- AND the run verdict SHALL be `INCOMPLETE`, not `PASS`

### Requirement: CICD-UPQ-07 -- Explicit Opt-Out Fixture

The run SHALL qualify a managed fixture gateway whose owner sets
`service_discovery_enabled` to `false` on the old stack, after one of its
services was made public with confirmation (OSG-SVCX-14). The run SHALL record,
before the upgrade, after the upgrade, and after a forced reapply and a
controller restart:

- `service_discovery_enabled` stays `false` and `service_exposure_state` is
  `disabled` (OSG-SVCX-02.03);
- the service host is denied at the application Gateway, no application route
  exists for the gateway, and the public grant is revoked (OSG-SVCX-05);
- the rendered `gateway.toml` contains `enable_gateway_service_routing = false`.

The owner SHALL then set the value to `true` on the candidate stack. The run
SHALL record that the service is served again only after sign-in, and that the
earlier public grant is not restored (OSG-SVCX-05.03).

#### Scenario: CICD-UPQ-07.01 -- Opt-out survives the upgrade

- GIVEN a fixture gateway with exposure turned off by its owner on the old stack
- WHEN the gateway is upgraded to the candidate bundle and the controller restarts
- THEN `service_discovery_enabled` SHALL remain `false`
- AND requests to the former service host SHALL be denied

#### Scenario: CICD-UPQ-07.02 -- Re-enable restores sign-in

- GIVEN the opt-out fixture on the candidate stack, with a service that was public before the opt-out
- WHEN its owner sets `service_discovery_enabled` to `true`
- THEN an unauthenticated request to the service SHALL be redirected to sign-in
- AND the public grant SHALL NOT be restored

### Requirement: CICD-UPQ-08 -- Active Exposure Probe

The run SHALL prove each active service with this probe. A gateway HTTP probe
SHALL NOT count as evidence of active exposure.

1. **Expose.** Run `openshell service expose` through the OpenShell CLI against
   the fixture gateway, with no HyperShell API call before it. Record the URL
   that the CLI returns.
2. **Hostname.** Verify that the host of the returned URL is one DNS label
   directly under the cluster's application domain (OSG-SVCX-08).
3. **Lazy authentication.** For the first service of a gateway, verify that no
   OAuth2 Proxy or identity-provider client exists for the gateway before the
   service, that requests receive the pending response until they are ready,
   and that both exist after the service appears (OSG-SVCX-11.01,
   OSG-SVCX-11.02). For a later service of the same gateway, verify that the
   gateway's existing OAuth2 Proxy and identity-provider client protect it and
   that no second set is created (OSG-SVCX-11).
4. **Application response.** Through the spoke-local application Gateway
   listener, after sign-in, fetch a path whose response contains a value unique
   to this run and this service, written into the workload by the run.
5. **Backend.** Verify that the route's backend endpoint is the pod IP of the
   ready supervisor pod owned by the fixture sandbox, on port 9443.
6. **No gateway traversal.** Verify that the OpenShell gateway did not carry the
   request: the gateway's request log or request metrics show no request for the
   service host, and a gateway HTTP probe for the host does not return the
   run-unique value.

#### Scenario: CICD-UPQ-08.01 -- Probe through the application path

- GIVEN an active fixture gateway with no exposed service
- WHEN the run exposes service `web` on sandbox `s-app` with the OpenShell CLI
- THEN the CLI SHALL return an HTTPS URL whose host is one label under the application domain
- AND an authenticated request through the application Gateway listener SHALL return the run-unique value of `s-app`
- AND the route backend SHALL be the supervisor pod of `s-app` on port 9443

#### Scenario: CICD-UPQ-08.02 -- Gateway success is not exposure

- GIVEN a service that answers a gateway HTTP probe
- AND the request through the application Gateway listener fails
- WHEN the run evaluates the active exposure checks
- THEN the application response check SHALL be `FAIL`
- AND the gateway response SHALL NOT be recorded as a pass of any active exposure check

### Requirement: CICD-UPQ-09 -- Protocols and TLS on the Application Path

For at least one active service on the upgraded gateway and one on the gateway
created on the candidate stack, the run SHALL record:

- an HTTP/1.1 request and an HTTP/2 request that both return the run-unique
  value, with the protocol that reached the workload recorded separately from
  the protocol at the edge (OSG-SVCX-10);
- a WebSocket upgrade after sign-in, with one message sent and its echo
  received (OSG-SVCX-10.01);
- the client connection negotiates TLS 1.3 with `X25519MLKEM768`, and the edge
  certificate is the cluster's wildcard certificate for the application domain
  (OSG-SVCX-15);
- the application Gateway's supervisor connection negotiates TLS 1.3 with
  `X25519MLKEM768`, and the generated Envoy configuration for the route's
  upstream contains the enforcement of OSG-SVCX-22;
- a client that offers only `X25519`, and a client that offers only TLS 1.2, fail
  the handshake (OSG-SVCX-22.02);
- a request whose TLS SNI names one service and whose Host or `:authority` names
  another is rejected (OSG-SVCX-08.03);
- through an authorized probe path that does not widen NetworkPolicy
  (OSG-SVCX-27.06), the supervisor certificate verifies against the owning
  gateway's application trust root with the expected hostname, and does not
  verify against the other fixture gateway's root or with another hostname
  (OSG-SVCX-23);
- every OAuth2 Proxy connection to Keycloak negotiates TLS 1.3 with
  `X25519MLKEM768` on every target. A classical negotiation on this hop SHALL be
  `FAIL`;
- on a qualification target, the sign-in broker hops of OSG-SVCX-15: Keycloak
  to `login.infra.hypershell.app`, and that broker to `auth.redhat.com`. Both
  SHALL negotiate TLS 1.3 and verify the peer. Each MAY negotiate classical
  `X25519` under the shared broker exception of OSG-SVCX-15, and the report
  SHALL label such a result as that approved exception. A classical negotiation
  on any other hop SHALL be `FAIL`.

On a diagnostic target, sign-in can use another broker or none: a PR
environment brokers to GitHub (`ephemeral-pr-environments.spec.md`), and a Kind
cluster has no external broker. There the broker hop checks are optional. The
harness SHALL record the negotiated parameters it observes as information, and
SHALL NOT apply the shared broker exception to any hop. All other checks of this
requirement are mandatory on every target.

#### Scenario: CICD-UPQ-09.01 -- Classical-only client

- GIVEN an active service on the candidate stack
- WHEN the run connects with a client that offers only `X25519`
- THEN the handshake SHALL fail and the check SHALL be `PASS`
- AND a completed handshake SHALL make the check `FAIL`

#### Scenario: CICD-UPQ-09.02 -- Exception limited to the broker

- GIVEN a run on `hyp0-spoke1`
- WHEN the OAuth2 Proxy connection to Keycloak negotiates classical `X25519`
- THEN the hop check SHALL be `FAIL`
- AND the shared broker exception SHALL NOT apply to it

#### Scenario: CICD-UPQ-09.03 -- GitHub broker in a PR environment

- GIVEN a run with the `openshift-pr` driver, whose Keycloak brokers sign-in to GitHub
- WHEN the run evaluates the sign-in hops
- THEN the OAuth2 Proxy connection to Keycloak SHALL still be a mandatory check that requires `X25519MLKEM768`
- AND the Keycloak connection to GitHub SHALL be recorded as an optional check that does not change a verdict
- AND the report SHALL NOT label any hop as the shared broker exception

### Requirement: CICD-UPQ-10 -- Sign-In, Identity Headers and Access Management

For an active service, the run SHALL record:

- an unauthenticated request is redirected to sign-in and never reaches the
  workload (OSG-SVCX-11, OSG-SVCX-24.01);
- after sign-in as a test user, the browser returns to the original service URL
  and receives the run-unique value (OSG-SVCX-12.01);
- each session cookie is a `__Host-` cookie with `Secure`, `HttpOnly`, `Path=/`
  and no `Domain` (OSG-SVCX-12);
- the workload receives `X-HyperShell-User-ID` equal to the test user's token
  subject, and `X-HyperShell-Name` and `X-HyperShell-Email` from the verified
  profile (OSG-SVCX-13.02);
- caller-supplied `X-HyperShell-*` headers, `Authorization`,
  `Proxy-Authorization`, forwarded tokens and platform session cookies do not
  reach the workload (OSG-SVCX-13);
- only a gateway owner or admin can change exposure (SEC-RBAC-40). The run SHALL
  use these additional test users, and for each SHALL send a change of
  `service_discovery_enabled` and a change of a service access policy, and
  SHALL record that the stored values are unchanged:

  | Test user | Expected status |
  |---|---|
  | A `gateway:viewer` binding on the fixture gateway | `403`, because the caller can read the gateway but not manage its services |
  | Only `platform:admin` | `403`, because a platform role does not grant service management (SEC-RBAC-40, SEC-RBAC-40.01) |
  | No binding on the fixture gateway and no platform role | `404`, because the caller cannot read the gateway (SEC-RBAC-05.03, SEC-RBAC-10) |

  A user with a `gateway:admin` binding SHALL be able to make the same changes;
- after the owner makes the service public with confirmation, an anonymous
  request returns the run-unique value and the workload receives no
  `X-HyperShell-*` header, including when the caller sends one
  (OSG-SVCX-13.01, OSG-SVCX-14);
- after the owner restores sign-in, an unauthenticated request is redirected to
  sign-in again.

The workload that the run deploys SHALL report the request headers it received,
so these checks observe the workload side. The report SHALL show header names
and the verified identity values, and SHALL NOT show cookie values or tokens
(CICD-UPQ-13).

#### Scenario: CICD-UPQ-10.01 -- Spoofed identity on a protected service

- GIVEN a signed-in test user on a protected fixture service
- WHEN the request carries `X-HyperShell-User-ID: attacker`
- THEN the workload SHALL receive `X-HyperShell-User-ID` equal to the test user's subject

#### Scenario: CICD-UPQ-10.02 -- Viewer cannot change exposure

- GIVEN a test user with a `gateway:viewer` binding on the fixture gateway
- WHEN it sends a PATCH that sets `service_discovery_enabled` to `false`
- THEN the API SHALL respond `403`
- AND `service_discovery_enabled` SHALL stay `true`
- AND the fixture's services SHALL keep answering

#### Scenario: CICD-UPQ-10.03 -- User without a binding does not see the gateway

- GIVEN a test user with no binding on the fixture gateway and no platform role
- WHEN it sends a PATCH that sets `service_discovery_enabled` to `false`
- THEN the API SHALL respond `404`
- AND `service_discovery_enabled` SHALL stay `true`

#### Scenario: CICD-UPQ-10.04 -- A 403 for a user without a binding fails

- GIVEN a test user with no binding on the fixture gateway and no platform role
- WHEN the API answers its change of `service_discovery_enabled` with `403`
- THEN the check SHALL be `FAIL`, because the response discloses that the gateway exists

### Requirement: CICD-UPQ-11 -- Supervisor Compatibility and Restart Eligibility

The run SHALL qualify these supervisor cases on the candidate stack:

| Case | How the run creates it | Expected outcome |
|---|---|---|
| Compatible existing supervisor | A sandbox of the active fixture started on the old stack, whose supervisor has the application listener. | Its service is served after the upgrade without a restart. Pod UID and supervisor image digest are unchanged. |
| Same-image restart | A sandbox started on a gateway with no recorded exposure choice, after that gateway runs the candidate bundle and before exposure is activated for it (OSG-SVCX-04). | The sandbox is listed in `missing_listeners` with restart allowed. A confirmed restart (OSG-SVCX-17) ends `ready`, the supervisor image digest is unchanged, and the service is then served. |
| Unverifiable image | A sandbox started on that gateway before it moved to the candidate bundle, so a restart would start another supervisor image. | The sandbox is listed with restart not allowed and the `unsupported` reason. A restart request is rejected with `409`. The console and CLI guidance tells the user to create a new compatible gateway. |

Across the whole run, every sandbox pod that existed before the upgrade SHALL
keep its pod UID and supervisor image digest unless the run itself requested a
restart for it or deleted its sandbox (for example the deletion check of
CICD-UPQ-12). Any other change SHALL be `FAIL`. The harness SHALL NOT replace,
restart, repin or upgrade a supervisor, gateway or sandbox image to make a check
pass.

#### Scenario: CICD-UPQ-11.01 -- Unverifiable image stays blocked

- GIVEN a sandbox whose running supervisor digest differs from the supervisor image its gateway would start
- WHEN its owner requests a restart through `POST /gateways/{id}/services/restart`
- THEN the API SHALL respond `409` with the `unsupported` reason
- AND the sandbox pod UID and image SHALL be unchanged

#### Scenario: CICD-UPQ-11.02 -- Silent supervisor change fails the run

- GIVEN a sandbox started on the old stack
- WHEN its supervisor image digest changes during the upgrade and the run requested no restart for it
- THEN the supervisor stability check SHALL be `FAIL`

### Requirement: CICD-UPQ-12 -- Restarts, Expiry, Withdrawal and Isolation

On the candidate stack, the run SHALL record:

- **Controller restart.** After a controller restart shorter than the route
  lease, each active service answers through the application path again with
  the same host and access policy, without a user action.
- **Expiry.** While the controller is stopped longer than the route lease, the
  service hosts are denied no later than the lease plus
  `UPGRADE_TEST_LEASE_GRACE_SECONDS` (optional, default `30`). After the
  controller returns, valid services answer again (OSG-SVCX-05).
- **Withdrawal.** After `openshell service delete`, the host is denied within
  the same bound (OSG-SVCX-11.03).
- **Deletion.** After the sandbox is deleted, the host is denied within the same
  bound.
- **No stale grant.** A service that was public, then deleted and exposed again
  with the same name, requires sign-in (OSG-SVCX-14.02).
- **Cross-gateway.** A session from one fixture gateway is treated as
  unauthenticated on the other (OSG-SVCX-12.02). A pod in one fixture gateway's
  namespace cannot connect to the other gateway's supervisor listener or OAuth2
  Proxy (OSG-SVCX-09.01). The same service name on both gateways has distinct
  hosts, each reaching only its own supervisor (OSG-SVCX-08.01).

#### Scenario: CICD-UPQ-12.01 -- Re-exposure does not inherit a public grant

- GIVEN a public fixture service `web`
- WHEN the run deletes it and exposes `web` again on the same sandbox
- THEN an unauthenticated request to the new host SHALL be redirected to sign-in

#### Scenario: CICD-UPQ-12.02 -- Controller stopped past the lease

- GIVEN an active fixture service and a route lease of L seconds
- WHEN the controller is stopped for longer than L
- THEN requests to the service host SHALL be denied no later than L plus `UPGRADE_TEST_LEASE_GRACE_SECONDS`
- AND the service SHALL answer again after the controller returns

### Requirement: CICD-UPQ-13 -- Result Records and Safe Evidence

The harness SHALL write one result row per check to `results.tsv` with these
fields: verdict (`PASS`, `FAIL` or `SKIP`), class (`mandatory` or `optional`),
check ID, fixture, phase, check name, expected outcome, observed outcome and
evidence. It SHALL write `verdict.json` with:

- the overall verdict, the upgrade verdict and the service exposure verdict
  (CICD-UPQ-14);
- whether the run is `complete` or `partial` (CICD-UPQ-15);
- the old and candidate OpenShell versions and bundles, the base and head
  commits, and the digests of the candidate images, controller image and API
  server image;
- the driver, the ManagedCluster names of the fixtures, and the run identity;
- the target kind, `qualification` or `diagnostic` (CICD-UPQ-04);
- `qualifies`, which is `true` only for a complete run on a qualification target
  whose overall verdict is `PASS`, and `false` for every other run;
- for an `INCOMPLETE` verdict, each mandatory check that is missing, skipped or
  without its required evidence, with the reason.

The PR comment (`comment.md`), the job summary (`report.md`) and `report.html`
SHALL each show the service exposure verdict as a separate verdict next to the
overall verdict, with a table of service exposure checks that gives fixture,
phase, expected and observed outcome. Each SHALL also state the target kind and
whether the report qualifies a bump.

Evidence SHALL NOT contain credentials, cookie values, tokens, authorization
header values, client secrets or private keys. The harness SHALL redact these
before it writes any result, report or log that it uploads or publishes, and
SHALL keep header names, status codes, negotiated TLS parameters, certificate
fingerprints, hosts and the run-unique values.

#### Scenario: CICD-UPQ-13.01 -- Cookie value redacted

- GIVEN a sign-in check whose observed response sets a `__Host-` session cookie
- WHEN the harness writes the result row and the reports
- THEN they SHALL show the cookie name and its attributes
- AND they SHALL NOT contain the cookie value

#### Scenario: CICD-UPQ-13.02 -- Verdicts are machine-readable

- GIVEN a finished run
- WHEN a consumer reads `verdict.json`
- THEN it SHALL find the overall, upgrade and service exposure verdicts, the versions, the candidate image digests and the fixture clusters
- AND it SHALL find the target kind and the `qualifies` value

### Requirement: CICD-UPQ-14 -- Verdicts

The harness SHALL compute each verdict from the result rows and the required
check set:

| Verdict | When |
|---|---|
| `FAIL` | Any check in its scope reports `FAIL`. |
| `INCOMPLETE` | No check in its scope reports `FAIL`, and at least one of these holds: a mandatory check in its scope is absent, is `SKIP`, or lacks its required evidence; application ingress was unavailable for a check that needs it; the run is partial (CICD-UPQ-15). |
| `PASS` | The run is complete, every mandatory check in its scope is present with `PASS` and its required evidence, and no check reports `FAIL`. |

The service exposure verdict covers the checks of CICD-UPQ-05 to CICD-UPQ-12
and CICD-UPQT-01 to CICD-UPQT-02. The upgrade verdict covers every other check.
The overall verdict is the worst of the two, in the order `FAIL`, `INCOMPLETE`,
`PASS`.

Every service exposure check is mandatory, except the broker hop checks on a
diagnostic target (CICD-UPQ-09). The required check set therefore depends on the
target kind, and the harness SHALL select it from the target kind recorded for
the run. A check outside service exposure keeps its class. The database
comparison, which `UPGRADE_TEST_DB=skip` turns off, is optional. An optional
check that is `SKIP` or absent SHALL NOT change a verdict.

`run.sh all`, `run.sh report` and `run.sh verdict` SHALL exit `0` only when the
overall verdict is `PASS`, and nonzero for `FAIL` and `INCOMPLETE`.
`run.sh verdict` SHALL compute the verdict from the saved results only, without
access to the cluster.

#### Scenario: CICD-UPQ-14.01 -- Complete pass

- GIVEN results in which every mandatory check is present with `PASS`
- WHEN `run.sh verdict` runs
- THEN the overall verdict SHALL be `PASS` and the exit status SHALL be `0`

#### Scenario: CICD-UPQ-14.02 -- Explicit failure

- GIVEN results in which one mandatory check is `FAIL`
- WHEN `run.sh verdict` runs
- THEN the overall verdict SHALL be `FAIL` and the exit status SHALL be nonzero

#### Scenario: CICD-UPQ-14.03 -- Skipped mandatory probe

- GIVEN results in which every check passes except one mandatory service exposure check, which is `SKIP`
- WHEN `run.sh verdict` runs
- THEN the service exposure verdict and the overall verdict SHALL be `INCOMPLETE`
- AND the exit status SHALL be nonzero

#### Scenario: CICD-UPQ-14.04 -- Absent mandatory row

- GIVEN results in which every present check passes, and one mandatory check of the required check set has no row
- WHEN `run.sh verdict` runs
- THEN the overall verdict SHALL be `INCOMPLETE`, naming the missing check
- AND the exit status SHALL be nonzero

#### Scenario: CICD-UPQ-14.05 -- Optional skip

- GIVEN results in which every mandatory check passes and the optional database comparison is `SKIP`
- WHEN `run.sh verdict` runs
- THEN the overall verdict SHALL be `PASS`

#### Scenario: CICD-UPQ-14.06 -- Failure wins over a missing row

- GIVEN results with one `FAIL` and one absent mandatory check
- WHEN `run.sh verdict` runs
- THEN the overall verdict SHALL be `FAIL`

### Requirement: CICD-UPQ-15 -- Complete and Partial Runs

A run is `complete` only when `run.sh all` ran every phase of one run identity
in order, after one `build`, against one recorded set of candidate image
digests, and no phase was run again or replaced. Every other run is `partial`.

A person MAY run single phases and run phases again for diagnosis. The report
of a partial run SHALL say that it is partial and cannot qualify a bump. Its
overall verdict SHALL be `FAIL` when any check fails, and `INCOMPLETE`
otherwise, even when every recorded check passed.

#### Scenario: CICD-UPQ-15.01 -- Phase run again after a fix

- GIVEN a run whose `after` phase failed and was run again by hand until its checks passed
- WHEN the report is rendered
- THEN the run SHALL be `partial`
- AND the overall verdict SHALL be `INCOMPLETE`

### Requirement: CICD-UPQ-16 -- Automated Qualification Consumer

The `OpenShell upgrade (opt-in)` job in `.github/workflows/e2e.yml` SHALL decide
its result with `run.sh verdict`, after the reports are rendered and published.
The job SHALL fail when the overall verdict is `FAIL` or `INCOMPLETE`, also when
an earlier step returned success. It SHALL publish the PR comment and upload
`verdict.json`, `results.tsv` and the reports for every verdict, including a run
that stopped early. It SHALL NOT decide pass or fail by searching the result
rows for `FAIL` alone.

The job runs on the pull request's ephemeral environment, which is a diagnostic
target (CICD-UPQ-04). It SHALL set `UPGRADE_TEST_ALLOWED_CLUSTERS` to the
ManagedClusters that the PR environment registered. A passing job SHALL NOT
qualify a bump, and its PR comment SHALL say so.

A run on a qualification target SHALL use the same verdict command and the same
rendering. The `test-openshell-upgrade` skill SHALL tell the person who runs it
to run `run.sh verdict` and to publish the PR comment to the bump pull request
with `publish.sh`, for every verdict.

#### Scenario: CICD-UPQ-16.01 -- Incomplete report fails the job

- GIVEN a job run in which application ingress is unavailable, so the active exposure checks are `SKIP`
- WHEN the job finishes
- THEN the job SHALL fail
- AND the PR comment SHALL show the service exposure verdict `INCOMPLETE` with the skipped checks and the reason

#### Scenario: CICD-UPQ-16.02 -- Passing job is diagnostic

- GIVEN a job run in which every mandatory check passes
- WHEN the job finishes
- THEN the job SHALL succeed
- AND the PR comment SHALL say that the run is diagnostic and does not qualify the bump

### Requirement: CICD-UPQ-17 -- Regression Tests for the Verdict

The repository SHALL have shell tests (`*_test.sh`, run by `make ci-test`) for
the verdict that need no cluster. They SHALL cover a complete pass, an explicit
failure, a skipped mandatory probe, an absent mandatory row, an optional skip,
a partial run, a complete pass on a diagnostic target (which SHALL set
`qualifies` to `false`), and the redaction of a cookie and a token in evidence. A test
SHALL run the same command that the job uses (`run.sh verdict`) on a saved
incomplete result and SHALL assert a nonzero exit status, so the tests show that
the automation rejects an incomplete report.

#### Scenario: CICD-UPQ-17.01 -- Consumer rejects an incomplete report

- GIVEN a saved result directory with one mandatory service exposure row missing
- WHEN the test runs `run.sh verdict` on it
- THEN the exit status SHALL be nonzero
- AND `verdict.json` SHALL report `INCOMPLETE`

## Related Specs

- [`openshell-upgrade-qualification.transitional.spec.md`](./openshell-upgrade-qualification.transitional.spec.md) -- CICD-UPQT-01, CICD-UPQT-02
- [`sandbox-service-exposure.spec.md`](./sandbox-service-exposure.spec.md) -- OSG-SVCX-01 to OSG-SVCX-27
- [`sandbox-service-exposure.transitional.spec.md`](./sandbox-service-exposure.transitional.spec.md) -- OSG-SVXT-01 to OSG-SVXT-03
- [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) -- OSG-ROUT-13, OSG-ROUT-18
- [`openshell-image-auto-update.spec.md`](./openshell-image-auto-update.spec.md) -- Validation Gate
- [`ephemeral-pr-environments.spec.md`](./ephemeral-pr-environments.spec.md) -- PR environments
- [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) -- SEC-RBAC-40
