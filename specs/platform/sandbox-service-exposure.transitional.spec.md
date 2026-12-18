# Managed Sandbox Service Exposure Transitional Specification

**ID prefix:** OSG-SVXT
**Status:** Transitional
**Amends:** `sandbox-service-exposure.spec.md` (OSG-SVCX-02, -03, -04, -05, -06,
-16, -20, -21), `openshell-gateway-routing.spec.md` (OSG-ROUT-13),
`data-model.spec.md` (Gateway fields), `../security/rbac-enforcement.spec.md`
(SEC-RBAC-40) and `../web-console/gateway-list-detail.spec.md` (WEB-GLIS-33)

> **Transitional.** Before managed sandbox service exposure (issue #1435), the
> control plane turned on gateway-mediated service routing
> (`enable_gateway_service_routing = true`) for every gateway. Managed gateways
> that exist when service exposure is deployed can still serve their sandbox
> services through gateway-mediated URLs. This file keeps that routing on those
> gateways, unchanged, until an owner or administrator of the gateway confirms
> an explicit cutover to the application Gateway, or turns service exposure
> off. Gateways that are created after the change never have this routing
> (OSG-ROUT-13), so this is not part of the desired end state.
>
> **Remove when:** on every long-lived hub API database, no non-deleted
> `managed` Gateway has a `gateway_service_routing` value other than
> `disabled`.
>
> **Check:** on every long-lived hub API database, this query returns `0`:
>
> ```sql
> SELECT count(*) FROM gateways
> WHERE deleted_at IS NULL
>   AND workspace_mode = 'managed'
>   AND gateway_service_routing IS DISTINCT FROM 'disabled';
> ```
>
> **On removal:**
>
> 1. Delete this file and its `OSG-SVXT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the one-line `OSG-SVXT` notes in `sandbox-service-exposure.spec.md`,
>    `openshell-gateway-routing.spec.md` (OSG-ROUT-13), `data-model.spec.md`,
>    `../security/rbac-enforcement.spec.md` (SEC-RBAC-40) and
>    `../web-console/gateway-list-detail.spec.md` (WEB-GLIS-33).
> 4. Delete the `legacy_routing` exposure state, the `POST
>    /api/hypershell/v1/gateways/{id}/services/cutover` endpoint, the cutover
>    review in `GET /gateways/{id}/services`, the `legacy_url` service field, the
>    `hsctl update gateway --service-routing` flag and the console cutover panel.
>    Drop the `gateway_service_routing` and `service_routing_cutover_*` columns
>    with a database migration.
> 5. Delete the code that renders `enable_gateway_service_routing = true` for a
>    managed gateway in `components/control-plane/internal/helm/values.go`.
> 6. Run `make check`. It fails on every `Verifies:` marker that still names an
>    `OSG-SVXT` ID. Delete those test cases and the ID from each marker.

This file holds a second, independent transitional behavior, OSG-SVXT-07. The
callout above covers OSG-SVXT-01 to OSG-SVXT-06. Delete the file only when both
removal conditions hold; until then, remove each part on its own.

> **Transitional (OSG-SVXT-07).** OpenShell releases before v0.1.13-rhaiv.1
> authorize the discovery reader through a grant file. From v0.1.13-rhaiv.1,
> OpenShell authorizes it through `[openshell.gateway.mtls_auth]
> discovery_enabled` and rejects the grant file key. Each form is rejected by the
> other releases. A gateway keeps its deployed release until its target bundle
> moves (PLAT-DATA-33), so gateways deployed on older releases need the grant
> file form until they move.
>
> **Remove when:** on every cluster that runs HyperShell gateways, no Helm
> release of an OpenShell gateway has a chart version below `0.1.13-rhaiv.1`.
>
> **Check:** on every such cluster, this command prints no chart version below
> `0.1.13-rhaiv.1`:
>
> ```bash
> helm list -A -o json \
>   | jq -r '.[] | select(.chart | startswith("openshell-")) | .chart' | sort -u
> ```
>
> **On removal:**
>
> 1. Delete OSG-SVXT-07 and add its IDs to the Retired IDs table in
>    `specs/id-rename-map.md`. Lower the `OSG-SVXT` count in `specs/ids.md`.
> 2. Delete the one-line `OSG-SVXT-07` note in `sandbox-service-exposure.spec.md`
>    (OSG-SVCX-06).
> 3. Delete the grant file key, its volume and mount, and the chart-version
>    choice in `components/control-plane/internal/helm/service_exposure.go`,
>    the `grants.json` writes in `components/control-plane/internal/apps/`, and
>    the reader fallback in `components/control-plane/internal/apps/discovery_reader.go`
>    with the `readers` cache it uses.
> 4. Run `make check`. It fails on every `Verifies:` marker that still names
>    OSG-SVXT-07. Delete those test cases and the ID from each marker.

---

## Purpose

A managed gateway that predates service exposure may serve its sandbox services
through gateway-mediated forwarding: OpenShell virtual-hosts each request by its
Host header and forwards it to the sandbox, for example at
`<sandbox>--<service>.gw-<ns>.<base-domain>` or, for in-cluster clients, at
`<workspace>--<sandbox>.openshell.localhost` (OSG-ROUT-13). Users and
integrations may depend on those URLs. This file keeps the deployed routing of
each such gateway until a person who is responsible for the gateway reviews the
effect and confirms the change. It also makes sure that once the routing is off,
nothing turns it on again.

Discovery stays automatic on eligible gateways. Discovery, an eligibility
evaluation, a recorded exposure setting, and application ingress becoming ready
do not change the routing of a gateway. Only the explicit cutover
(OSG-SVXT-02) or an explicit opt-out (OSG-SVXT-04) turns it off.

## Terminology

| Term | Meaning |
|------|---------|
| **Legacy routing** | Gateway-mediated service routing (`enable_gateway_service_routing = true`) on a `managed` gateway. |
| **Effective deployed routing value** | The value of `enable_gateway_service_routing` that the deployed gateway uses. It is the explicit value in the deployed Helm release values when the release sets it. When the release does not set it, it is the default of the deployed chart version: on before OpenShell gateway 0.1.10, and off from 0.1.10 for Kubernetes (OSG-ROUT-13). |
| **Routing record** | The persisted Gateway field `gateway_service_routing` (OSG-SVXT-01). |
| **Cutover** | The explicit, confirmed change of a legacy gateway from legacy routing to direct routing through the application Gateway (OSG-SVXT-02). |

## Requirements

### Legacy compatibility: OSG-SVXT-01 -- Keep the Deployed Routing of Existing Managed Gateways

Each `managed` Gateway SHALL carry the read-only field
`gateway_service_routing`:

| Value | Meaning |
|---|---|
| `legacy` | The gateway predates service exposure, and its effective deployed routing value was observed as on. Legacy routing is kept until cutover (OSG-SVXT-02) or opt-out (OSG-SVXT-04). |
| `disabled` | Gateway-mediated service routing is off, now and for the rest of the gateway's life (OSG-SVXT-03). |
| absent (`null`) | The gateway predates service exposure and the control plane has not yet established its effective deployed routing value. |

The API server SHALL store `disabled` when it creates a `managed` Gateway on a
cluster that participates in service exposure. For an excluded or unplaced
gateway it SHALL leave the record absent on create, and SHALL store `disabled`
on the gateway's first placement on a participating cluster when the gateway has
no prior record (OSG-SVCX-02, OSG-SVCX-02.05). The
schema migration that adds the field SHALL leave it absent on every existing row
and SHALL NOT change any other field, `generation`, or `observed_generation`.
For a Gateway of any other workspace mode the field SHALL stay absent; those
gateways follow OSG-ROUT-13 and this file does not apply to them.

**Establishing the record.** For a `managed` Gateway whose record is absent, the
controller SHALL read the effective deployed routing value and report it to the
API server through the authenticated, cluster-bound gRPC status path
(SEC-RBAC-40): `legacy` when it is on, and `disabled` when it is off. The API
server SHALL accept only these changes of the record, under the same per-row
lock that guards `generation`: absent to `legacy`, absent to `disabled`, and
`legacy` to `disabled`. It SHALL reject a change from `disabled` to any other
value and a change to absent, from every writer, including REST, gRPC, an
import, a status replacement and a migration. No REST caller SHALL write the
field directly. When the controller reports `legacy` for a gateway whose
`service_discovery_enabled` is `false`, the API server SHALL store `disabled`,
and the opt-out of OSG-SVXT-04 applies.

**Rendering.** Every pass that renders gateway values for a `managed` gateway
SHALL render `enable_gateway_service_routing` as follows. This covers a full
provisioning pass for any desired change (including an image or
`target_bundle` change, a trust or defaults update, and a retry), drift repair,
a reconcile after a controller restart or reconnect, and the
configuration-only exposure change of OSG-SVCX-03:

| Routing record | Effective deployed routing value, read immediately before the change | Rendered value |
|---|---|---|
| `disabled` | any | `false` |
| `legacy` | on | `true` |
| `legacy` | off | `false`. The controller SHALL also report `disabled` (a disabled setting is never turned on). |
| `legacy` | cannot be read | none: the controller SHALL defer the change |
| absent | on or off | The controller SHALL first report the value (`legacy` or `disabled`), then render as for the record that the API server stores |
| absent | cannot be read | none: the controller SHALL defer the change |

A confirmed absent installation differs from an unreadable release. Only
during an independently required provisioning pass, when Helm reports release
not found and the cluster confirms no gateway Deployment, StatefulSet or
gateway pod, the controller SHALL preserve a previously recorded legacy
decision after rechecking the API latch. For a missing record it SHALL
establish disabled before installing. It SHALL defer on any read failure,
surviving workload or active cutover. Exposure alone SHALL never trigger an
install.

**Unfinished releases.** A Helm release whose newest revision failed or is
pending (`pending-install`, `pending-upgrade` or `pending-rollback`, for example
after a controller restart during the operation) SHALL NOT block the gateway for
good. Its effective deployed routing value for the table above SHALL be:

- after a failed upgrade, the value of the newest deployed revision;
- after an interrupted upgrade or rollback, the value of the newest deployed
  revision when the pending revision attempted the same value, and otherwise
  unknown;
- for a first install that never reached deployed (no revision is deployed or
  superseded), no deployed value. During an independently required
  provisioning pass, and with no active cutover, the controller SHALL render
  `false` when every attempted revision rendered routing off, or when the
  record is absent and the cluster confirms no gateway Deployment,
  StatefulSet or gateway pod. With an absent record it SHALL then establish
  `disabled` as for a new gateway. A `legacy` record SHALL be kept as for an
  interrupted install, and SHALL be deferred while exposure is inactive,
  because a failed reinstall of an existing gateway also never reached
  deployed. A surviving workload whose attempt rendered routing on, or whose
  attempts disagree or cannot be read, SHALL be deferred.

The Helm deploy then recovers the release as it does for any gateway.

**Inactive exposure.** A controller without application configuration, or a
gateway on a cluster that the hub excludes (OSG-SVCX-02), SHALL send no service
exposure or routing report, including while it defers a change. It SHALL still
report the gateway condition of a deferred change, keep every other provisioning
condition, and retry.

A deferred change SHALL apply nothing to the gateway. The controller SHALL NOT
advance `observed_generation` or `observed_service_exposure_generation` for it,
SHALL report a gateway condition and, while exposure is active for the gateway,
`service_exposure_state` `unavailable` with the reason
`service_routing_state_unknown`, and SHALL retry with bounded,
jittered backoff. The controller SHALL NOT replace an unknown value with a
default, with the controller's own configuration, or with the value for new
gateways.

**Upgrades.** When a provisioning pass changes the chart version or the release
bundle of a `legacy` gateway, the controller SHALL render the routing value
explicitly as `true`, so a different chart default cannot change it.

**Discovery and evaluation.** Discovery SHALL stay automatic on an eligible
`legacy` gateway. Its activation is the configuration-only change of
OSG-SVCX-03, and on a `legacy` gateway the rendered difference SHALL NOT change
the routing value, the gateway's server DNS names, the setting that makes the
gateway issue service hosts under the application domain (OSG-SVCX-08), or any
other value that determines how the gateway issues or serves gateway-mediated
service URLs. The
application Gateway SHALL serve no application route for a `legacy` gateway.
These events SHALL NOT change the routing record or start a cutover: the
evaluation of OSG-SVCX-04, discovery, a stored or changed `true` value of
`service_discovery_enabled`, an absent value of that field, and application
ingress becoming configured or meeting its gates (OSG-SVCX-21).

While the record is `legacy` and no cutover has started, the gateway SHALL
report `service_exposure_state` `legacy_routing`. Its `service_exposure_reason`
SHALL be `cutover_available` when OSG-SVXT-02 allows a cutover, and otherwise
SHALL name the first unmet cutover precondition. While the record is absent,
the state SHALL be `not_evaluated` or `unavailable` as OSG-SVCX-02 defines.

#### Scenario: OSG-SVXT-01.01 -- Unrelated full provisioning keeps legacy routing

- GIVEN a `managed` gateway created before service exposure, with routing record `legacy`, a deployed gateway configuration that contains `enable_gateway_service_routing = true`, and no cutover
- WHEN a platform administrator changes `target_bundle`, and the resulting full provisioning pass renders values with a newer controller whose default for the setting is `false`
- THEN the rendered gateway configuration SHALL contain `enable_gateway_service_routing = true`
- AND a gateway-mediated service URL that answered before the pass SHALL answer after it
- AND the routing record SHALL remain `legacy`

#### Scenario: OSG-SVXT-01.02 -- An existing disabled setting is never turned on

- GIVEN a `managed` gateway created before service exposure whose effective deployed routing value is off
- WHEN the controller establishes its routing record and later runs a full provisioning pass, a retry, drift repair, and a reconcile after a controller restart
- THEN the routing record SHALL be `disabled`
- AND every rendered gateway configuration SHALL contain `enable_gateway_service_routing = false`

#### Scenario: OSG-SVXT-01.03 -- Unknown deployed value defers the change

- GIVEN a `managed` gateway with routing record absent, whose deployed Helm release cannot be read
- WHEN a full provisioning pass for a pending desired change, or an exposure change, is due
- THEN the controller SHALL apply nothing to the gateway
- AND `observed_generation` SHALL stay unchanged
- AND `service_exposure_state` SHALL be `unavailable` with the reason `service_routing_state_unknown`
- AND the controller SHALL apply the change after a later read establishes the value

#### Scenario: OSG-SVXT-01.04 -- Discovery and ingress readiness do not cut over

- GIVEN a compatible `legacy` gateway on a cluster where application ingress becomes configured and meets every gate
- WHEN the controller activates discovery, and an owner sets `service_discovery_enabled` to `true`
- THEN the rendered difference SHALL NOT contain the routing value or the gateway's server DNS names
- AND the routing record SHALL remain `legacy`
- AND the application Gateway SHALL serve no route for the gateway
- AND `service_exposure_state` SHALL be `legacy_routing` with the reason `cutover_available`

#### Scenario: OSG-SVXT-01.05 -- Chart upgrade keeps an implicit legacy value

- GIVEN a `legacy` gateway whose deployed release does not set the routing value and whose deployed chart predates OpenShell gateway 0.1.10
- WHEN a provisioning pass changes the gateway to a newer chart whose default is off
- THEN the rendered values SHALL set `enable_gateway_service_routing` to `true` explicitly

#### Scenario: OSG-SVXT-01.06 -- Record cannot move back

- GIVEN a gateway with routing record `disabled`
- WHEN a controller report, an import, a status replacement or a migration sets the record to `legacy` or absent
- THEN the API server SHALL reject the change
- AND the record SHALL remain `disabled`

#### Scenario: OSG-SVXT-01.07 -- Recover an interrupted install

- GIVEN an independently required provisioning pass and a confirmed absent installation
- WHEN the controller rechecks the routing record
- THEN it SHALL keep an existing legacy decision and install with routing off for a new or migrated gateway
- AND an unreadable release or a surviving workload SHALL prevent this recovery

#### Scenario: OSG-SVXT-01.08 -- Recover a failed or interrupted first install

Source: the code review of #1449 at `1840fb6d` (a new gateway whose first Helm
install failed or stayed `pending-install`, and an interrupted upgrade, were
deferred for good while exposure was off) and the owner's review comment on
#1449 (suppress reports while inactive; resume first installs without enabling
legacy routing).

- GIVEN a `managed` gateway whose first Helm install failed or stayed `pending-install` after a controller restart, with every attempt rendering routing off and its workload still present
- WHEN an independently required provisioning pass runs, with service exposure inactive or active
- THEN the controller SHALL render `enable_gateway_service_routing = false` and let the Helm deploy recover the release
- AND an absent record SHALL become `disabled` only when exposure is active, and no report SHALL be sent while it is inactive
- AND an interrupted upgrade or rollback of an existing gateway SHALL keep the deployed value when it attempted the same value, and defer otherwise
- AND a deferral while exposure is inactive SHALL send no exposure report and SHALL keep the other provisioning conditions


### Legacy compatibility: OSG-SVXT-02 -- Explicit Cutover

An owner or administrator of a `legacy` gateway (SEC-RBAC-40) MAY request a
cutover. The cutover SHALL be the only path, other than the opt-out of
OSG-SVXT-04, that changes a `legacy` gateway's routing.

**Review.** While the record is `legacy`, and once a cutover phase is set, `GET
/api/hypershell/v1/gateways/{id}/services` SHALL include a cutover review:

- whether a cutover is allowed now and, when not, a stable reason code and the
  recovery step;
- an opaque `version` that binds the routing record, the inventory snapshot and
  the deployed gateway configuration that the review describes;
- the number of discovered services that the cutover affects;
- for each service row, `legacy_url`: the gateway-mediated URL that the gateway
  serves for it now, as the controller reports it;
- `restart_required`: the names of the sandboxes whose supervisor has no
  application listener (OSG-SVCX-17). Their services stop answering at the
  cutover, because their legacy URLs stop working, and stay unreachable until
  each sandbox is restarted under OSG-SVCX-17 after the cutover completes.
  OSG-SVCX-17 allows a restart only when exposure is `enabled`, so these
  sandboxes cannot be restarted before the cutover.
  The list SHALL hold at most the first 100 names in byte order (STD-API-01);
  when more sandboxes are affected, `restart_required_total` SHALL carry their
  full number, the stated number SHALL be that total, and the console and CLI
  SHALL say how many names are not listed.
- the cutover `phase`, once a cutover was requested, and `cutover_reason`: the
  stable reason code the control plane reported for a `blocked` cutover or a
  `switching` cutover that stalled. It is absent in the other phases.

The review SHALL state that the cutover turns off every gateway-mediated URL of
the gateway permanently, including in-cluster `*.openshell.localhost` URLs,
that services then get hosts under the application domain with sign-in
required, and that the gateway workload restarts once. When `restart_required`
is not empty, the review SHALL also state the number and names of those
sandboxes and that their services stay unreachable until each one is restarted
after the cutover completes.

Source of the `restart_required` content: the spec-review resolved gap on #1435,
derived from OSG-SVCX-17, the review content of this requirement, and the
issue ("Show the old URL impact", "List eligible sandboxes by name in
Services").

**Request.** `POST /api/hypershell/v1/gateways/{id}/services/cutover` SHALL take
the reviewed `version` and `confirm: true`. The API SHALL:

- respond `400` when the confirmation is missing;
- respond `409` with a reason code when the version is stale, the routing record
  is not `legacy`, `service_discovery_enabled` is `false`, the inventory is
  stale, or a precondition below is known to be unmet;
- respond `202` for an accepted request, and `202` again for a repeated request
  for the same pending cutover;
- record the intent durably, separate from `service_discovery_enabled`:
  `service_routing_cutover_phase` `requested`, the requesting user in
  `service_routing_cutover_requested_by`, and the time in
  `service_routing_cutover_requested_at`;
- advance `service_exposure_generation` and SHALL NOT advance `generation`.

**Preconditions.** Before it changes the gateway, the controller SHALL confirm
all of these. It SHALL check them again immediately before each mutation:

1. The gateway is compatible (OSG-SVCX-01).
2. The OSG-SVCX-03 proof succeeds: the deployed release, chart, bundle and
   effective image digests are read and stay unchanged, and the rendered
   difference is limited to the approved keys of OSG-SVCX-03 plus
   `enable_gateway_service_routing = false`.
3. The replacement path is ready: application ingress is configured and meets
   every gate (OSG-SVCX-21), and the cluster-level ingress controls are
   confirmed (OSG-SVCX-22 for the client filter chain, OSG-SVCX-25).

**Phases.** The cutover SHALL use these phases, each committed in the API
server before the controller acts on it:

| Phase | Meaning |
|---|---|
| `requested` | Intent recorded. Legacy routing still runs. |
| `blocked` | A precondition failed before any change. Nothing changed. Legacy routing still runs. The reason names the precondition and the recovery step. The owner MAY request a cutover again after a new review. |
| `switching` | The routing record is `disabled`. The controller applies the configuration-only change. |
| `completed` | The deployed routing value is confirmed off and the gateway serves services only through the application Gateway. |

The controller SHALL commit the routing record `disabled` and the phase
`switching` together, in one write, before it dispatches the change to the
gateway. From then on every path renders `false` (OSG-SVXT-03). The cutover
SHALL be idempotent and resumable: after a lost reply, a controller restart, an
API restart, or a closed browser, the controller SHALL continue from the
committed phase and SHALL NOT repeat a completed step. When a precondition
fails during `switching`, the controller SHALL stay in `switching`, report the
reason, retry with backoff, and SHALL NOT start a Helm upgrade or render `true`.
When the newest Helm revision is a failed attempt of the configuration-only
change itself (same chart and version, and values equal to the last deployed
revision's values with only `enable_gateway_service_routing = false` applied),
the controller SHALL retry the change from that last deployed revision, with
the full proof, instead of stalling on `release_changed`. Any other failed or
pending revision SHALL stay unproven. Source: the code review of #1449 (a
single failed upgrade left the cutover in `switching` for good).
The reason SHALL be a stable code stored in `service_routing_cutover_reason`
with recovery text, as OSG-SVCX-16 requires. For a digest mismatch or an image
equivalence that cannot be verified (`image_equivalence_unverified`), the
recovery text SHALL be the `unsupported` guidance of OSG-SVCX-04: create a new
compatible gateway with service exposure enabled. No recovery step, console
action or CLI command SHALL render `true` or upgrade the gateway. Source: the
spec-review resolved gap on #1435, derived from OSG-SVCX-16, OSG-SVCX-04.03,
and the issue ("If safe recovery cannot be proved, surface a recovery action
without silently upgrading").

While the phase is `requested` or `switching`, `service_exposure_state` SHALL be
`enabling` with a reason that names the cutover step. When the cutover
completes, exposure follows OSG-SVCX-02 to OSG-SVCX-25 like a gateway created
with service exposure. Running sandboxes SHALL NOT be restarted by the cutover.

#### Scenario: OSG-SVXT-02.01 -- Confirmed cutover

- GIVEN a compatible `legacy` gateway with two discovered services, on a cluster whose application ingress meets every gate
- WHEN its owner reads the review and confirms the cutover with the reviewed version
- THEN the API SHALL respond `202` and record the phase `requested`
- AND the controller SHALL commit the record `disabled` with the phase `switching` before it changes the gateway
- AND the deployed gateway configuration SHALL then contain `enable_gateway_service_routing = false`
- AND the Helm release name, chart, chart version, bundle, effective image digests, access bindings and running sandbox pods SHALL equal their values before the cutover
- AND the services SHALL be served only through the application Gateway with sign-in required, and the phase SHALL become `completed`

#### Scenario: OSG-SVXT-02.02 -- Missing prerequisite blocks the cutover

- GIVEN a `legacy` gateway on a cluster whose application ingress is not configured
- WHEN its owner requests a cutover
- THEN the API SHALL respond `409` with a reason that names application ingress, or the controller SHALL end the cutover `blocked` with that reason
- AND the routing record SHALL remain `legacy`
- AND gateway-mediated URLs SHALL keep working

#### Scenario: OSG-SVXT-02.03 -- Stale review

- GIVEN an owner who read the cutover review
- WHEN a service is added or the deployed configuration changes before the owner confirms
- THEN the API SHALL respond `409` with a reason that tells the owner to review again
- AND nothing SHALL be recorded

#### Scenario: OSG-SVXT-02.04 -- Interrupted cutover resumes

- GIVEN a cutover in phase `switching`
- WHEN the controller restarts before the configuration change is confirmed
- THEN the restarted controller SHALL continue the cutover from `switching`
- AND it SHALL render `enable_gateway_service_routing = false`
- AND no rendered configuration SHALL contain `true` for the gateway

#### Scenario: OSG-SVXT-02.05 -- Failed proof after the switch started

- GIVEN a cutover in phase `switching`
- WHEN the configuration-only proof fails at the recheck before the mutation, because an image digest changed
- THEN the controller SHALL apply nothing, stay in `switching` and report the reason
- AND no Helm upgrade SHALL be started
- AND the routing record SHALL remain `disabled`
- AND the reported reason SHALL carry recovery text that tells the owner to create a new compatible gateway, and no offered action SHALL render `true` or upgrade the gateway

#### Scenario: OSG-SVXT-02.08 -- Review names sandboxes that need a restart

- GIVEN a `legacy` gateway with sandbox `a` whose supervisor has an application listener and sandbox `b` whose supervisor has none
- WHEN its owner reads the cutover review
- THEN the review SHALL list `b` in `restart_required` and SHALL NOT list `a`
- AND the console dialog and the CLI review SHALL state that the services of `b` stay unreachable until `b` is restarted after the cutover completes

#### Scenario: OSG-SVXT-02.06 -- Repeated confirmation

- GIVEN a cutover in phase `requested`
- WHEN the owner sends the same confirmation again
- THEN the API SHALL respond `202`
- AND only one cutover SHALL be recorded and applied

#### Scenario: OSG-SVXT-02.07 -- Cutover requires a gateway role

- GIVEN a `legacy` gateway and a caller with only `platform:admin`, or with only `gateway:viewer`
- WHEN the caller requests `POST /api/hypershell/v1/gateways/{id}/services/cutover`
- THEN the API SHALL deny the request (SEC-RBAC-40)
- AND no cutover SHALL be recorded and the routing record SHALL remain `legacy`

#### Scenario: OSG-SVXT-02.09 -- Review names the reason of a blocked or stalled cutover

- GIVEN a cutover that the control plane reported `blocked`, or `switching` and stalled, with reason `image_digest_changed`
- WHEN its owner reads the cutover review
- THEN the review SHALL carry the phase and `cutover_reason: image_digest_changed`
- AND the console panel and the CLI review SHALL show that reason with its recovery step and SHALL NOT report the cutover as completed

Source of `cutover_reason`: the `blocked` row of the phase table ("The reason
names the precondition and the recovery step"), OSG-SVXT-05 ("A blocked or
failed cutover SHALL show the reason and the recovery step") and OSG-SVXT-02.05.
Before this field, the review carried only the exposure reason, which does not
name a stalled `switching` step.

#### Scenario: OSG-SVXT-02.10 -- Review bounds the sandboxes that need a restart

- GIVEN a legacy gateway with a fresh inventory and 120 sandboxes whose supervisor has no application listener
- WHEN the caller reads the cutover review
- THEN `restart_required` SHALL list the first 100 sandbox names in byte order
- AND `restart_required_total` SHALL be 120
- AND the console and CLI SHALL state 120 and that 20 are not listed

#### Scenario: OSG-SVXT-02.11 -- Failed configuration-only upgrade is retried

- GIVEN a cutover or an opt-out whose configuration-only Helm upgrade failed, so the newest revision is `failed` and the revision before it is `deployed`
- AND the failed revision differs from the deployed one only by `enable_gateway_service_routing = false`
- WHEN the controller retries
- THEN it SHALL rerun the proof against the deployed revision and apply the same configuration-only change again
- AND it SHALL NOT render `true`
- AND a failed revision that differs in any other value or chart SHALL stay unproven, with nothing applied

### Legacy compatibility: OSG-SVXT-03 -- No Return to Legacy Routing

When a gateway's routing record is `disabled`, no path SHALL render, apply or
restore `enable_gateway_service_routing = true` for it. This covers full
provisioning, drift repair, retries, controller restarts and reconnects, a
failed, blocked or interrupted cutover, an opt-out or re-enable, an import, a
status replacement, an outage or a missing gate of application ingress, and a
change of the controller's defaults. An outage of the application Gateway SHALL
NOT start a fallback through the OpenShell gateway (OSG-ROUT-18.04).

The deployment documentation SHALL NOT describe a rollback that turns legacy
routing on again. Once any gateway on a cluster has the record `disabled` after
a cutover or opt-out, the documented rollback procedure SHALL NOT deploy a
control-plane build that predates the routing record. It SHALL instead deny new
application access through the application Gateway controls (OSG-SVCX-05).

#### Scenario: OSG-SVXT-03.01 -- No downgrade after cutover

- GIVEN a gateway whose cutover completed
- WHEN the application Gateway becomes unavailable, a full provisioning pass runs for a `target_bundle` change, and the controller restarts
- THEN every rendered gateway configuration SHALL contain `enable_gateway_service_routing = false`
- AND requests for the gateway's service hosts SHALL fail during the outage without being forwarded through the OpenShell gateway

#### Scenario: OSG-SVXT-03.02 -- Re-enable after opt-out uses direct routing

- GIVEN a gateway whose legacy routing was turned off by an opt-out
- WHEN its owner sets `service_discovery_enabled` to `true`
- THEN the routing record SHALL remain `disabled`
- AND services SHALL be served only through the application Gateway once exposure is `enabled`

### Legacy compatibility: OSG-SVXT-04 -- Opt-Out on a Legacy Gateway

When an owner or administrator sets `service_discovery_enabled` to `false` on a
gateway whose routing record is `legacy`, the opt-out SHALL withdraw
gateway-mediated forwarding as well as discovery. The API server SHALL change
the routing record to `disabled` in the same write that stores the setting, and
SHALL end a cutover that is `requested` or `blocked`.

The controller SHALL then turn legacy routing off through a configuration-only
change (OSG-SVCX-03) whose rendered difference is limited to
`enable_gateway_service_routing = false` and the removal of the approved
exposure keys. When the proof fails, the controller SHALL NOT start a Helm
upgrade. It SHALL report `service_exposure_state` `disabling` with the reason
`legacy_forwarding_active`, retry the proof with backoff, and render `false` in
every later provisioning pass. The steps of OSG-SVCX-05 that do not change the
gateway SHALL complete without waiting for this change.

#### Scenario: OSG-SVXT-04.01 -- Opt-out turns legacy routing off

- GIVEN a compatible `legacy` gateway with discovered services
- WHEN its owner disables service exposure
- THEN the routing record SHALL become `disabled`
- AND the deployed gateway configuration SHALL contain `enable_gateway_service_routing = false` after a configuration-only change
- AND its gateway-mediated URLs SHALL stop answering, and `service_exposure_state` SHALL become `disabled`

#### Scenario: OSG-SVXT-04.02 -- Opt-out when the proof fails

- GIVEN a `legacy` gateway whose image equivalence cannot be verified
- WHEN its owner disables service exposure
- THEN no Helm upgrade SHALL be started
- AND `service_exposure_state` SHALL be `disabling` with the reason `legacy_forwarding_active`
- AND the next full provisioning pass for another desired change SHALL render `enable_gateway_service_routing = false`

### Legacy compatibility: OSG-SVXT-05 -- Console Cutover

The Services tab (WEB-GLIS-33) of a gateway whose `service_exposure_state` is
`legacy_routing` SHALL show, above the service table, an inline panel with the
`inline-status` pattern. The panel SHALL say that the gateway still serves its
services through its current gateway addresses, and SHALL summarize the cutover
review of OSG-SVXT-02. It SHALL offer the review-cutover action only when the
review allows a cutover; otherwise it SHALL show the reason and the recovery
step. The service table SHALL show each service's current gateway address
(`legacy_url`) and SHALL NOT offer access-policy actions before the cutover
completes.

The review-cutover action SHALL open a modal confirmation with the
`destructive-action` pattern. It SHALL name the gateway and the number of
affected services, list or link to their current addresses, and explain that
those addresses stop working permanently (including in-cluster addresses),
that services move to new addresses under the application domain with
HyperShell SSO (WEB-GLIS-33), that the gateway restarts once, and that the change cannot be undone.
When the review lists `restart_required` sandboxes, the dialog SHALL state their
number and names and that their services stay unreachable until each one is
restarted after the cutover completes.
Cancelling SHALL send no request and return focus to the action. Confirming
SHALL send the reviewed version with the confirmation and prevent a duplicate
submission. A `409` stale-version response SHALL disable confirmation and ask
the user to review again. Progress SHALL come from the API, survive a page
reload, and announce the result to assistive technology. A blocked or failed
cutover SHALL show the reason and the recovery step without reporting success.

On a `legacy` gateway, the disable-exposure confirmation (WEB-GLIS-33.05) SHALL
also say that the gateway's current addresses stop working permanently and that
a later re-enable uses the application domain with HyperShell SSO. These
dialogs SHALL name the mode **HyperShell SSO**, the terminology contract of
WEB-GLIS-33 (spec review of #1529, resolved gap 2).

The panel and actions SHALL follow the visibility rules of WEB-GLIS-33.03: a
`gateway:viewer`, or a `platform:admin` without a gateway role, SHALL NOT see
them.

#### Scenario: OSG-SVXT-05.01 -- Review and confirm the cutover

- GIVEN a gateway owner on the Services tab of a `legacy_routing` gateway whose review allows a cutover
- WHEN the owner opens the review and confirms
- THEN the dialog SHALL state the number of affected services, the permanent loss of their current addresses, the new addresses with HyperShell SSO and the gateway restart
- AND the console SHALL send the reviewed version with the confirmation and show the cutover as in progress until the API reports it completed

#### Scenario: OSG-SVXT-05.02 -- Cutover not available

- GIVEN a `legacy_routing` gateway on a cluster whose application ingress is not configured
- WHEN the owner opens the Services tab
- THEN the panel SHALL show the reason that names application ingress and no review-cutover action
- AND the services SHALL be listed with their current gateway addresses and no access-policy actions

### Legacy compatibility: OSG-SVXT-06 -- CLI Cutover

`hsctl update gateway GATEWAY_ID --service-routing=direct --confirm-cutover`
SHALL request the cutover. Without `--confirm-cutover`, the CLI SHALL exit
non-zero without calling the API and SHALL print the cutover review: the
affected services with their current gateway URLs, the effect of the
cutover, and the `restart_required` sandboxes by name with the statement that
their services stay unreachable until each one is restarted after the cutover
completes. With `--confirm-cutover`, the CLI SHALL read the review, send its
`version` with the confirmation, and report a `409` with its reason and recovery
step. The CLI SHALL reject any other `--service-routing` value without calling
the API. `hsctl get gateway` SHALL show `gateway_service_routing` and the
cutover phase, and `hsctl list services` SHALL show the status `legacy routing`
for services on a `legacy` gateway. When the user turns exposure off with
`hsctl update gateway` on a `legacy` gateway, the CLI SHALL print to standard
error that the gateway's current gateway URLs stop working permanently.

#### Scenario: OSG-SVXT-06.01 -- Cutover without confirmation

- GIVEN a `legacy` gateway
- WHEN the user runs `hsctl update gateway GATEWAY_ID --service-routing=direct`
- THEN the CLI SHALL exit non-zero without sending a cutover request
- AND it SHALL print the affected services and tell the user to add `--confirm-cutover`

### Legacy compatibility: OSG-SVXT-07 -- Discovery Grant File on Gateways Before OpenShell v0.1.13-rhaiv.1

The controller SHALL choose the discovery reader authentication form for a
gateway from the version of the gateway's deployed chart (OSG-HELM-07), which
OSG-SVCX-03 step 1 reads, compared as SemVer without build metadata:

- At or above `0.1.13-rhaiv.1`: the form of OSG-SVCX-06.
- Below `0.1.13-rhaiv.1`: the grant file form.
  `[openshell.gateway.auth]` SHALL contain
  `discovery_grants_file = "/run/discovery/grants.json"`, and the gateway SHALL
  mount that file read-only from the reader Secret. The file SHALL hold exactly
  one reader: the lowercase SHA-256 fingerprint of the current reader
  certificate's DER encoding, with all workspaces of the gateway.
  `[openshell.gateway.mtls_auth]` SHALL keep `enabled = false` and SHALL NOT
  contain `discovery_enabled`.
- When the deployed chart version is missing or cannot be compared as SemVer,
  the controller SHALL set `service_exposure_state` to `unsupported` with a
  reason that names the chart version, and SHALL apply nothing.

The chart version selects only the form. Compatibility is still decided by
OSG-SVCX-01.

In the grant file form, the grant file key and its mount are approved keys of
OSG-SVCX-03 step 4, and revoking the reader (OSG-SVCX-06) SHALL also replace the
grant with an empty reader list. OpenShell rereads the file on requests and
watch refreshes, so the revocation applies without a gateway restart.

The gateway reads the grant file from a mounted Secret, which the kubelet
refreshes some time after the controller writes the fingerprint of a renewed
reader certificate. Until then the gateway rejects the renewed certificate
(`PermissionDenied`) and still accepts the previous one. When the gateway
rejects the current reader certificate before it sends a snapshot, the
controller SHALL retry discovery once with the last certificate that the
gateway accepted, provided that certificate has not expired and the current
reader Secret exists, and SHALL log the rejection. Without a current reader
Secret, as after revocation, the controller SHALL NOT use an earlier
certificate. (Source: reader renewal on grant file gateways, found in code
review of #1578.)

A full provisioning pass that moves the gateway to a chart at or above
`0.1.13-rhaiv.1` SHALL render the form of OSG-SVCX-06 and SHALL remove the grant
file key and its mount in the same Helm upgrade. Withdrawal (OSG-SVCX-05 step 5)
SHALL remove whichever form is deployed.

#### Scenario: OSG-SVXT-07.01 -- A gateway on an older release keeps the grant file form

- GIVEN a `managed` gateway whose deployed chart version is `0.1.12-rhaiv.3+hs`
- WHEN the controller enables exposure on it
- THEN the rendered `[openshell.gateway.auth]` table SHALL contain `discovery_grants_file`
- AND the rendered `[openshell.gateway.mtls_auth]` table SHALL NOT contain `discovery_enabled`
- AND the gateway SHALL keep its deployed chart and images (OSG-SVCX-03)

#### Scenario: OSG-SVXT-07.02 -- A bundle move switches the form in one upgrade

- GIVEN an enabled `managed` gateway with the grant file form on chart `0.1.12-rhaiv.3+hs`
- WHEN its target bundle moves it to chart `0.1.13-rhaiv.1+hs`
- THEN the Helm upgrade SHALL render `discovery_enabled = true` in `[openshell.gateway.mtls_auth]`
- AND it SHALL render no `discovery_grants_file` key and no grant file mount
- AND the upgraded gateway SHALL start and SHALL serve the reader's `WatchServiceRoutes` stream

#### Scenario: OSG-SVXT-07.03 -- An unreadable chart version blocks the change

- GIVEN a `managed` gateway whose deployed chart version is not valid SemVer
- WHEN the controller evaluates an exposure change
- THEN `service_exposure_state` SHALL be `unsupported` with a reason that names the chart version
- AND the controller SHALL apply nothing

#### Scenario: OSG-SVXT-07.04 -- A reader renewal does not disconnect a grant file gateway

- GIVEN an enabled `managed` gateway in the grant file form whose discovery accepted reader certificate A
- AND cert-manager has renewed the reader to certificate B while the gateway's grant mount still holds the fingerprint of A
- WHEN the gateway rejects B with `PermissionDenied` before sending a snapshot
- THEN the controller SHALL continue discovery with A while A has not expired
- AND it SHALL log the rejection
- AND once the reader Secret is deleted, the controller SHALL NOT present A

## Related Specs

- [`sandbox-service-exposure.spec.md`](sandbox-service-exposure.spec.md) -- OSG-SVCX-02 to OSG-SVCX-06, OSG-SVCX-16, OSG-SVCX-20, OSG-SVCX-21
- [`openshell-gateway-routing.spec.md`](openshell-gateway-routing.spec.md) -- OSG-ROUT-13, OSG-ROUT-18
- [`data-model.spec.md`](data-model.spec.md) -- Gateway fields, PLAT-DATA-06, PLAT-DATA-33
- [`openshell-gateway-helm-adoption.spec.md`](openshell-gateway-helm-adoption.spec.md) -- OSG-HELM-07
- [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) -- SEC-RBAC-40
- [`../web-console/gateway-list-detail.spec.md`](../web-console/gateway-list-detail.spec.md) -- WEB-GLIS-33
