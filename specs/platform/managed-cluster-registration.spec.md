# Managed Cluster Self-Registration

**Date:** 2026-09-09
**Status:** Draft
**Ticket:** HYPERSHELL-326, HYPERSHELL-333
**Related:** `security/rbac-enforcement.spec.md` (managed-cluster-registrar role), `platform/data-model.spec.md` (ManagedCluster entity, `health` field PLAT-DATA-32), `platform/control-plane.spec.md` (mandatory cluster identity, startup flow, gRPC transport security), `platform/hub-grpc-tls.spec.md` (hub-side TLS Route every control plane's `HYPERSHELL_GRPC_SERVER_ADDR` dials in production), `platform/managed-cluster-self-healthcheck.spec.md` (the on-cluster self-check verdict this heartbeat carries, PLAT-HLTH-05)

---

## Purpose

Every control plane must determine its own `cluster_id` at runtime without requiring a human to pre-register it and distribute the resulting KSUID out-of-band. The `/registration` sub-resource within the `managedClusters` plugin enables a control plane to register itself using its OIDC `client_credentials` identity and receive a stable `cluster_id` in return. This applies to every control plane, including the one co-located with the hub API server: there is no unregistered mode (`control-plane.spec.md`, "Requirement: Mandatory Cluster Identity").

The same endpoint serves as a health ping and capability reconciliation point. The control plane calls it on a loop; registration calls after the first atomically replace the self-declared capability set and update `last_seen_at`, giving the hub passive fleet-health and current placement data with no additional infrastructure.

Because every control plane is identified, the API server can enforce cluster scoping on the gRPC watch streams instead of trusting the `cluster_id` a caller asks for. That binding is specified here too.

---

## API

### POST /api/hypershell/v1/managed_clusters/registration

Idempotent. Creates a `ManagedCluster` record on first call; returns the existing record on subsequent calls from the same OIDC identity. Updates `last_seen_at` on every call.

**Authentication:** OIDC `client_credentials` JWT. The caller must carry the `managed-cluster-registrar` role in `realm_access.roles`. See `security/rbac-enforcement.spec.md`.

**Identity resolution:** The API server extracts the `sub` claim from the validated JWT and uses it as `oidc_subject` on the `ManagedCluster` record. The caller never supplies `oidc_subject` directly.

**Request:**

```json
{
  "name": "hyp0-mc1",
  "capabilities": [
    "provider/aws",
    "network/vpn",
    "region/us-east-1",
    "runtime/kata"
  ]
}
```

`capabilities` is the placement-facing description of the cluster. The control
plane SHALL source it from deployment configuration and SHALL send the complete
set on initial registration and every heartbeat. A successful heartbeat SHALL
replace the stored set atomically, so a GitOps configuration change converges
without an API-server code change.

**Response (201 Created on first call, 200 OK on subsequent calls):**

```json
{
  "cluster_id": "<KSUID>"
}
```

**Upsert key:** `(oidc_subject, name)`. Both must match for the call to be idempotent. If the same OIDC subject re-registers with a different `name`, or the requested `name` already belongs to a record with a different (or empty) `oidc_subject`, the API returns 409 Conflict. A control plane may not change its registered name, and may not take over a name, without admin intervention.

---

## Data Model Impact

`ManagedCluster` carries these registration and fleet-health fields:

| Field | Type | Description |
|-------|------|-------------|
| `oidc_subject` | string | OIDC `sub` claim of the service account that registered this cluster. Set server-side; not writable via PATCH. Unique index with `name`. |
| `last_seen_at` | timestamp | Updated on every `/registration` call. Null until first registration. |
| `capabilities` | string set | Capability labels self-declared by the control plane and replaced on each registration call. Used by placement selectors. |
| `health` | jsonb | The most recent on-cluster self-check verdict the control plane reports on the heartbeat (`managed-cluster-self-healthcheck.spec.md`, PLAT-HLTH-05). Stored verbatim; shape and ownership are defined by PLAT-DATA-32. Null until the first verdict is reported. |

`name` SHALL be unique across all `ManagedCluster` records, registered or not, so that discovery by name (seed scripts, e2e, operators) is unambiguous.

`last_seen_at` enables passive fleet health without active probing. Hub-side consumers (dashboard, alerting) derive spoke health from staleness:

| `last_seen_at` age | Derived health |
|--------------------|---------------|
| < 5 min | Healthy |
| 5 - 30 min | Unknown |
| > 30 min | Offline |

These thresholds are informational and may be tuned per deployment. The `status` field on `ManagedCluster` continues to reflect the control-plane reconciler's view of cluster state; `last_seen_at` is a separate, spoke-reported liveness signal. The `health` field is a third, distinct signal: the spoke-reported operational-readiness verdict from the on-cluster self-check (`managed-cluster-self-healthcheck.spec.md`). `last_seen_at` remains the liveness floor; `health` layers the readiness verdict on top and never regresses liveness (PLAT-CLUS-16).

**Manually created records.** `POST /api/hypershell/v1/managed_clusters` still creates a record with an empty `oidc_subject`. No control plane serves such a record, and a gateway cannot be assigned to one: a gateway create (or a `PATCH` that sets `cluster_id`) referencing a record with an empty `oidc_subject` is rejected with 400 (see "Requirement: Gateways Reference a Registered Cluster"), so the placeholder never holds gateways and never has any to reconcile. The control plane that later wants that name receives 409 until an operator deletes the manual record. Manual creation is therefore an inert placeholder, not a way to add a cluster to the fleet; the fleet grows only through registration.

---

## Control Plane Startup and Loop

```
startup:
  cluster_id = POST /registration { name: HYPERSHELL_MANAGED_CLUSTER_NAME, capabilities: HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES }
  open WatchGateways(cluster_id=cluster_id)

loop every 60s:
  POST /registration { name: HYPERSHELL_MANAGED_CLUSTER_NAME, capabilities: HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES }
  # returns same cluster_id; API updates last_seen_at
```

Gitops configuration required for every control plane, the hub's co-located one included:

| Env var | Description |
|---------|-------------|
| `HYPERSHELL_MANAGED_CLUSTER_NAME` | Human-readable name, unique per control plane (e.g. `hyp0-mc1` for a remote spoke, `hyp0-hub` for the control plane co-located with hub `hyp0`; `local-kind` / `local-openshift` in the development overlays) |
| `HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES` | Comma-separated capability labels supplied by GitOps, for example `provider/aws,network/vpn,region/us-east-1,runtime/kata` |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | One OIDC client per control plane, holding `managed-cluster-registrar`; no new secret types |
| `HYPERSHELL_API_SERVER_URL` | REST endpoint used for `/registration` (e.g. `https://api.hyp0.infra.hypershell.app`; the in-cluster `http://hypershell-api-server:8000` only where TLS is off) |
| `HYPERSHELL_GRPC_SERVER_ADDR` | gRPC endpoint the watch streams dial. On a production hub every control plane, co-located or remote, dials the hub's external passthrough Route (e.g. `grpc.hyp0.infra.hypershell.app:443`) with TLS, because the hub's gRPC listener is TLS-only (`hub-grpc-tls.spec.md`). In development environments with gRPC TLS off, an in-cluster address (e.g. `hypershell-api-server:9000`) dialed with plaintext. The control plane selects the transport from this address -- see `control-plane.spec.md` ("gRPC Transport Security"). |

Adding a control plane SHALL NOT require configuration on the hub api-server. Once a control plane has registered, its JWT `sub` is a control-plane identity (see "Requirement: Control-Plane Identity"): the RBAC Authorizer authorizes its gRPC calls without role bindings, but only for its own cluster's gateways, fleet-wide reads, status writes, and its own record. `RBAC_SERVICE_ACCOUNTS` is only the bootstrap fallback, for a control plane that must act before or without a registered ManagedCluster; the hub overlays keep `service-account-hypershell-control-plane` (the co-located control plane) on it. It need not list any other control plane.

---

## RBAC

The `managed-cluster-registrar` role is required on both the initial registration call and every subsequent loop call. A control plane without the role receives 403 on its first call and cannot start.

**Enforcement mechanism:** `managed-cluster-registrar` is a JWT-direct role. The `isAuthorized` function in the HTTP authorization middleware has a dedicated case for `POST managed_clusters/registration` that checks the JWT claim directly, bypassing the `hasGatewayCreator` fallback. The role is NOT in `JWTSyncedRoles` and has no DB RoleBinding lifecycle. See `security/rbac-enforcement.spec.md` for the implementation contract.

An administrator assigns `managed-cluster-registrar` to each control plane's OIDC client in Keycloak before that control plane is deployed. In production this is an explicit, out-of-band admin step. The development realms (`deploy/base/keycloak`, the Kind and OpenShift overlays) SHALL ship the role already assigned to the `hypershell-control-plane` client, so `make kind-up` and `make openshift-up` produce a control plane that registers without manual steps. Keycloak is the trusted source of truth; the API server does not re-verify role assignment beyond reading the JWT claim.

**Isolation guarantee:** In production (authentication on, so RBAC enforcement on -- `security/rbac-enforcement.spec.md` SEC-RBAC-14), a control plane holding only `managed-cluster-registrar` has no gateway permissions through the HTTP API. All HTTP permissions flow exclusively from Keycloak. A control plane gains HTTP gateway access only if an administrator also explicitly grants `gateway:creator` or a gateway-scoped binding in Keycloak. Registration does not change this: the control-plane identity it establishes applies to the gRPC API, plus deleting its own record over HTTP (see "Requirement: Control-Plane Identity" and "Requirement: Record Writes and Deregistration").

---

## Requirements

### Requirement: PLAT-CLUS-01 -- Idempotent Registration

`POST /managed_clusters/registration` SHALL be idempotent on the `(oidc_subject, name)` key.

- On first call: create a `ManagedCluster` record with a new KSUID, set `oidc_subject` from the JWT `sub` claim, set `last_seen_at` to now. Return 201 with `cluster_id`.
- On subsequent calls with the same subject and name: update `last_seen_at` to now. Return 200 with the existing `cluster_id`.
- If the same OIDC subject supplies a different `name` than the one already registered: return 409 Conflict.
- If the only record for this subject and name was deleted: restore that record, keeping its `cluster_id`, set `last_seen_at` to now, and return 201. The record SHALL NOT be recreated under a new id. Gateways reference the old id, so a new id would restart the control plane under an identity that owns none of its gateways, and its namespace garbage collector (`openshell-gateway-namespace-gc.spec.md`) would reap every gateway namespace on the cluster. If another record now holds the name, the Name Collision rule applies (409).

The upsert SHALL use database-level locking to handle concurrent first-time requests safely.

#### Scenario: PLAT-CLUS-01.01 -- First-time registration

- GIVEN a control plane with `managed-cluster-registrar` that has never registered
- WHEN it calls `POST /managed_clusters/registration` with `name: hyp0-mc1`
- THEN a new `ManagedCluster` record is created with a stable KSUID
- AND `oidc_subject` is set to the JWT `sub` claim
- AND `last_seen_at` is set to now
- AND the response is 201 with `cluster_id`

#### Scenario: PLAT-CLUS-01.02 -- Re-registration is idempotent

- GIVEN a control plane that previously registered and received `cluster_id: X`
- WHEN it calls `POST /managed_clusters/registration` again with the same `name`
- THEN no new record is created
- AND `last_seen_at` is updated to now
- AND the response is 200 with `cluster_id: X`

#### Scenario: PLAT-CLUS-01.03 -- Re-registration after deletion restores the record

- GIVEN a control plane registered as `cluster_id: X` whose record was deleted
- WHEN it calls `POST /managed_clusters/registration` with the same `name`
- THEN the record `X` is restored with `last_seen_at` set to now
- AND the response is 201 with `cluster_id: X`
- AND gateways assigned to `X` are served by that control plane again

#### Scenario: PLAT-CLUS-01.04 -- Name change rejected

- GIVEN a control plane already registered as `hyp0-mc1`
- WHEN it calls `POST /managed_clusters/registration` with `name: hyp0-mc2`
- THEN the response is 409 Conflict
- AND no record is created or modified

### Requirement: PLAT-CLUS-02 -- Name Collision Is a Conflict

A registration whose `name` matches an existing `ManagedCluster` record with a different `oidc_subject`, or with an empty `oidc_subject` (a record created through `POST /managed_clusters`), SHALL return 409 Conflict and SHALL NOT create, adopt, or modify any record. The conflict message SHALL name the existing record's id and state that an operator must delete it (and re-point any gateways that reference it) before this control plane can register under that name.

This is deliberate: registration never silently takes over a record, because gateways may already reference its id and a takeover would move them to a different control plane without anyone deciding so.

#### Scenario: PLAT-CLUS-02.01 -- Name held by a manually created record

- GIVEN a `ManagedCluster` named `local-openshift` created via `POST /managed_clusters` (empty `oidc_subject`)
- WHEN a control plane calls `POST /managed_clusters/registration` with `name: local-openshift`
- THEN the response is 409 Conflict naming the existing record's id
- AND no record is created or modified

#### Scenario: PLAT-CLUS-02.02 -- Name held by another control plane

- GIVEN a `ManagedCluster` named `hyp0-mc1` registered by OIDC subject `A`
- WHEN a control plane with OIDC subject `B` calls `POST /managed_clusters/registration` with `name: hyp0-mc1`
- THEN the response is 409 Conflict
- AND no record is created or modified

#### Scenario: PLAT-CLUS-02.03 -- Operator resolves a collision

- GIVEN the 409 from the scenario above
- WHEN an operator deletes the manually created `local-openshift` record
- AND the control plane retries registration
- THEN the response is 201 with a new `cluster_id`

### Requirement: PLAT-CLUS-03 -- Record Writes and Deregistration

Creating, updating, and deleting `ManagedCluster` records (`POST`, `PATCH`, and `DELETE` on `/managed_clusters`, and `CreateManagedCluster`, `UpdateManagedCluster`, `DeleteManagedCluster` on gRPC) SHALL require `platform:admin`, with one exception: a registered control plane MAY delete the record whose `oidc_subject` is its own JWT `sub` (self-deregistration). `gateway:creator`, a gateway binding, and the `RBAC_SERVICE_ACCOUNTS` allowlist SHALL NOT authorize any record write. Reads (`GET` on the collection and by id, `List`/`Get`/`Watch` on gRPC) remain available to `gateway:creator` and `platform:admin`, which gateway placement and the dashboard inventory need.

The reasons are concrete. A placeholder created with a control plane's name makes that control plane's registration a permanent 409. A rename makes its next registration a 409 as well. A delete detaches every gateway on the cluster until the control plane registers again.

Deleting the record of a running control plane is undone by its next registration (at most one heartbeat interval later), which restores the same record. To decommission a control plane, stop it or revoke its OIDC client first, then delete the record. `bin/teardown-cluster` in hypershell-gitops follows that order and deregisters each spoke with the spoke's own client.

#### Scenario: PLAT-CLUS-03.01 -- Control plane deregisters itself

- GIVEN a control plane registered as `cluster_id: X`
- WHEN it calls `DELETE /managed_clusters/X` with its own token
- THEN the record is deleted

#### Scenario: PLAT-CLUS-03.02 -- Deleting another cluster's record is refused

- GIVEN control planes registered as `X` and `Y`, and a user holding only `gateway:creator`
- WHEN the user, or the control plane registered as `Y`, calls `DELETE /managed_clusters/X` or gRPC `DeleteManagedCluster` for `X`
- THEN the api-server returns 403 (HTTP) or `PERMISSION_DENIED` (gRPC)
- AND the record is unchanged

#### Scenario: PLAT-CLUS-03.03 -- Operator deletes a record

- GIVEN a user with `platform:admin`
- WHEN they delete any `ManagedCluster` record
- THEN the record is deleted

### Requirement: PLAT-CLUS-04 -- Role Enforcement

The `/registration` endpoint SHALL require the `managed-cluster-registrar` role in the caller's JWT. A caller without the role SHALL receive 403 Forbidden before any database operation.

#### Scenario: PLAT-CLUS-04.01 -- Missing role rejected

- GIVEN a control plane service account without `managed-cluster-registrar` in Keycloak
- WHEN it calls `POST /managed_clusters/registration`
- THEN the response is 403 Forbidden
- AND no `ManagedCluster` record is created

### Requirement: PLAT-CLUS-05 -- last_seen_at Updated on Every Call

Every successful call to `/registration` SHALL update `last_seen_at` on the matching `ManagedCluster` record, including calls that are no-ops for the registration data itself.

#### Scenario: PLAT-CLUS-05.01 -- Heartbeat loop updates last_seen_at

- GIVEN a registered control plane calling `/registration` every 60 seconds
- WHEN each call completes successfully
- THEN `last_seen_at` on the `ManagedCluster` record is updated to the call time
- AND the response returns the same `cluster_id` each time

### Requirement: PLAT-CLUS-06 -- Self-Declared Capability Labels

A registered `ManagedCluster` SHALL expose a deduplicated set of capability
labels. Each label SHALL use the form `<namespace>/<value>`. The namespace
segment SHALL always use lowercase DNS-label syntax. The API SHALL recognize the
namespaces `provider`, `network`, `region`, `runtime`, `environment`, and `purpose`; adding a value inside a recognized namespace SHALL be
configuration, not an API schema or server-code change. Unknown namespaces,
malformed labels, duplicate labels, an empty set, and more than one label in the
single-valued `provider`, `region`, or `environment` namespaces SHALL return
400. The value segment SHALL also use lowercase DNS-label syntax.

**What the labels mean.** The namespaces fall into two groups.

- **What a cluster offers.** `provider`, `network`, `region`, `runtime`, and
  `environment` describe the cluster to the people who place gateways on it.
  A user places a gateway by requiring these labels.
- **What operators use a cluster for.** `purpose` labels say what role a
  cluster has in running the platform. They are not features a user places
  by.

The `purpose` namespace is multi-valued. Requiring one of its labels in a
placement selector needs the `gateway:cluster-targeting` role (SEC-RBAC-35 in
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)).
Any lowercase DNS-label value is accepted; the values the platform uses today
are:

| Label | Advertised by | Used for |
|-------|---------------|----------|
| `purpose/hub` | The hub's own control plane. | Gives the hub a non-empty capability set without any label a user selects by, so a selector of `provider`, `network`, `region`, `runtime`, or `environment` labels never matches the hub. |
| `purpose/release-check` | One spoke per instance: the spoke on the hub's own cluster. | The single-cluster release gate places its gateways by this label after each rollout. |
| `purpose/gateway-backup` | Every control plane that has a gateway backup store (`gateway-backup-restore.spec.md` GTW-BKP-04). | Restore placement: a gateway backup is restored only onto a cluster with this label (GTW-BKP-09). |
| `purpose/release-matrix` | Each cluster an operator chose to represent a distinct configuration, for example a spoke on another cluster or a Kata spoke. | The release matrix runs the release once on each of these clusters (E2E-CORE-30 in [`e2e-testing.spec.md`](./e2e-testing.spec.md)). |

A cluster MAY carry more than one `purpose` label. They replace the earlier
`runtime/release-check` and `runtime/release-matrix` labels.

**Retired labels.** `runtime/release-check` and `runtime/release-matrix` are
retired. The API SHALL reject each one with 400 wherever it validates a
capability label: a registration's `capabilities`, and a placement selector's
required or excluded list (create and the placement-availability probe). The
error SHALL name the retired label and its `purpose/` replacement. Accepting the
old names would let any `gateway:creator` require them without
`gateway:cluster-targeting`.

**Stored values are rewritten.** A one-time migration SHALL replace each retired
label with its `purpose/` replacement in every stored gateway placement (required
and excluded selector) and every stored cluster capability set, soft-deleted rows
included. The rewritten list SHALL be deduplicated and sorted. Other labels and
keys SHALL be kept. A rewritten required label SHALL NOT be re-checked against
SEC-RBAC-35: its caller chose it when no role was needed.

The `managed-cluster/` namespace is NOT a recognized capability namespace: it is a
distinct selector-layer identity namespace used only at placement time to target a
cluster by name (see [`data-model.spec.md`](./data-model.spec.md), "Requirement:
Admin ManagedCluster Identity Selector", PLAT-DATA-31). A `managed-cluster/<name>`
label submitted as a stored capability on registration or create SHALL be rejected
400 as an unknown namespace, exactly like any other unrecognized namespace, so the
identity token never becomes a stored, advertised capability. Keeping the two
namespace sets disjoint is what makes the identity token unambiguous.

The registering control plane SHALL be the only writer of `capabilities`.
Generic ManagedCluster create and patch requests SHALL NOT assign or modify
them. A heartbeat SHALL replace the prior set in one transaction and update
`last_seen_at`; a rejected set SHALL change neither field.

#### Scenario: PLAT-CLUS-06.01 -- GitOps changes a cluster capability

- GIVEN a registered cluster has `provider/ibm` and `network/public`
- AND GitOps changes its configured capabilities to add `runtime/kata`
- WHEN its next registration heartbeat succeeds
- THEN the ManagedCluster SHALL expose all three labels
- AND selector-based placement SHALL use the replacement set

#### Scenario: PLAT-CLUS-06.03 -- Capability input is rejected atomically

- GIVEN a registered cluster has a valid capability set
- WHEN it registers with an unknown namespace or malformed label
- THEN the API SHALL return 400
- AND its prior capabilities and `last_seen_at` SHALL remain unchanged

#### Scenario: PLAT-CLUS-06.04 -- managed-cluster is rejected as a stored capability

- GIVEN a registered cluster has a valid capability set
- WHEN it registers with a `managed-cluster/<name>` label among its `capabilities`
- THEN the API SHALL return 400 as for any unknown namespace
- AND no `managed-cluster/` label SHALL ever appear in the cluster's advertised capabilities

#### Scenario: PLAT-CLUS-06.05 -- Retired release labels are rejected

- GIVEN the retired labels `runtime/release-check` and `runtime/release-matrix`
- WHEN a cluster registers with one among its `capabilities`, or a caller sends one in a required or excluded placement selector
- THEN the API SHALL return 400
- AND the message SHALL name the retired label and its `purpose/` replacement
- AND other `runtime/` labels such as `runtime/kata` SHALL stay valid

#### Scenario: PLAT-CLUS-06.06 -- Stored retired labels are rewritten once

- GIVEN a stored gateway placement or cluster capability set holding `runtime/release-check` or `runtime/release-matrix`
- WHEN the API server's migrations run
- THEN each retired label SHALL be replaced by its `purpose/` replacement, in required and excluded selectors alike
- AND a stored value with no retired label SHALL be left unchanged
- AND running the migration again SHALL change nothing

### Requirement: PLAT-CLUS-07 -- Capability Deployment Convergence

Every deployed control plane SHALL send its complete GitOps-configured capability
set on registration and each heartbeat.

`capabilities` is required on every registration call. A call that omits it,
sends `null`, or sends an empty array SHALL return 400, the same as any other
rejected set (PLAT-CLUS-06). This applies to a first registration, a heartbeat,
and a registration that restores a soft-deleted record. A rejected call SHALL
change neither the stored capabilities nor `last_seen_at`.

A control plane restart SHALL upsert its configured capabilities. Gateway
assignments SHALL NOT change, because each gateway persists its resolved
`cluster_id`.

#### Scenario: PLAT-CLUS-07.03 -- Capability-less registration is rejected

- GIVEN a registered cluster has `provider/aws` and `network/public`
- WHEN a heartbeat arrives with omitted, `null`, or empty `capabilities`
- THEN the API SHALL return 400
- AND the stored capabilities SHALL remain `provider/aws` and `network/public`
- AND `last_seen_at` SHALL remain unchanged

#### Scenario: PLAT-CLUS-07.02 -- Restart publishes configured capabilities

- GIVEN a registered cluster has existing gateway assignments
- WHEN its control plane restarts with its GitOps-configured capabilities
- THEN its registration SHALL replace the stored capability set
- AND its existing gateway assignments SHALL remain unchanged

### Requirement: PLAT-CLUS-08 -- oidc_subject Is Server-Assigned and Immutable

`oidc_subject` SHALL be set by the API server from the validated JWT `sub` claim. It SHALL NOT be accepted as an input field on any request. It SHALL NOT be modifiable via `PATCH /managed-clusters/{id}`.

### Requirement: PLAT-CLUS-09 -- Gateways Reference a Registered Cluster

`cluster_id` is OPTIONAL on `POST /api/hypershell/v1/gateways`: a Gateway MAY be
pinned to a cluster through `cluster_id`, or left late-bound through a capability-label
`placement` selector that the API server resolves to a concrete cluster
(see [`data-model.spec.md`](./data-model.spec.md), "Requirement: Gateway Placement
and Late Binding", and [`gateway-provision-placement.spec.md`](../web-console/gateway-provision-placement.spec.md)).

Referential integrity for a PINNED `cluster_id` is UNCHANGED. `POST /api/hypershell/v1/gateways`
and any `PATCH` that SETS a non-empty `cluster_id` SHALL reject (400 Bad Request)
a `cluster_id` that does not reference a `ManagedCluster` with a non-empty
`oidc_subject`. An empty-string `cluster_id` SUBMITTED ALONGSIDE no `placement`
SHALL still be rejected, so a caller cannot pin a Gateway to "nowhere": omitting
`cluster_id` requires a `placement` selector instead. Because every control plane
is registered and filters by its own id, a gateway pinned to an unregistered
cluster would never be reconciled by anyone. Callers that want "the local cluster"
discover it by name from `GET /managed_clusters`; on any running environment the
co-located control plane's record always exists. A late-bound Gateway whose
selector matches no eligible cluster holds in `Pending` with an awaiting-placement
status rather than being rejected, and the API server assigns `cluster_id` when a
matching cluster appears (late binding).

#### Scenario: PLAT-CLUS-09.01 -- Empty cluster_id with no placement rejected

- GIVEN a gateway create request with `cluster_id: ""` and no `placement`
- WHEN it is submitted
- THEN the response is 400 Bad Request naming `cluster_id`
- AND no Gateway is created

#### Scenario: PLAT-CLUS-09.02 -- Omitted cluster_id with a placement selector accepted

- GIVEN a gateway create request with no `cluster_id` and a valid `placement.selector`
- WHEN it is submitted
- THEN the request SHALL NOT be rejected for a missing `cluster_id`
- AND the API server SHALL resolve or late-bind the cluster from the selector

#### Scenario: PLAT-CLUS-09.03 -- Unregistered cluster rejected

- GIVEN a `ManagedCluster` created via `POST /managed_clusters` (empty `oidc_subject`)
- WHEN a gateway create request references its id
- THEN the response is 400 Bad Request stating the cluster has no registered control plane
- AND no Gateway is created

### Requirement: PLAT-CLUS-10 -- Watch Stream Caller Binding

The four gRPC watch RPCs (`WatchGateways`, `WatchManagedClusters`, `WatchRoleBindings`, `WatchAgentRuntimes`) SHALL require a valid JWT; they SHALL NOT appear in `--auth-bypass-methods` in any environment that runs the control plane with OIDC credentials, and never on a hub that exposes gRPC externally (`hub-grpc-tls.spec.md`).

For `WatchGateways`, `ListGateways`, `WatchRoleBindings`, `ListRoleBindings`, `WatchAgentRuntimes`, and `ListAgentRuntimes`, when the caller's JWT `sub` matches the `oidc_subject` of a registered `ManagedCluster`, the request SHALL carry `cluster_id` equal to that record's id: a missing `cluster_id` SHALL be rejected with `INVALID_ARGUMENT` and a different one with `PERMISSION_DENIED`. The check runs in the RBAC Authorizer (`security/rbac-enforcement.spec.md`, SEC-RBAC-24) before the handler subscribes to the event broker, and applies regardless of `RBAC_SERVICE_ACCOUNTS`. Callers whose `sub` is not a registered cluster (users, `hsctl`) are unaffected by this rule and continue through the existing role-binding authorization.

For `WatchGateways` and `ListGateways` the scoping key is the gateway's assigned `cluster_id`. A late-bound gateway that is not yet placed (empty `cluster_id`, see [`data-model.spec.md`](./data-model.spec.md), "Requirement: Gateway Placement and Late Binding") matches no `cluster_id` filter and SHALL NOT be delivered to any filtered stream until the API server assigns it a `cluster_id`; at that point it is delivered to the owning cluster's stream like any pinned gateway.

For `WatchRoleBindings` and `ListRoleBindings` the scoping key is the `cluster_id` of the binding's gateway: under a `cluster_id` filter the api-server SHALL deliver (in the watch replay, in live watch events, and in list results) only bindings whose gateway is assigned to that cluster, and SHALL NOT deliver global bindings (no `gateway_id`). A binding delete is attributed through its gateway even when that gateway is already soft-deleted, so the delete still reaches the owning cluster; a binding whose gateway cannot be found at all is not delivered to any filtered stream.

For `WatchAgentRuntimes` and `ListAgentRuntimes` the scoping key is the `AgentRuntime`'s effective cluster: its own `cluster_id` when set, or, when `cluster_id` is omitted, the cluster derived from its referenced `Gateway`'s capability-label placement (`data-model.spec.md`, "AgentRuntime as a Top-Level Resource"). The api-server SHALL resolve this derived placement server-side and under a `cluster_id` filter SHALL deliver (in the watch replay, in live watch events, and in list results) only the `AgentRuntime` records whose effective cluster matches the filter. Resolving the derived placement server-side keeps this caller binding authoritative: a control plane never receives an `AgentRuntime` scheduled on another cluster. An `AgentRuntime` that omits `cluster_id` and whose referenced gateway cannot be found is not delivered to any filtered stream.

#### Scenario: PLAT-CLUS-10.01 -- Registered control plane watches agent runtimes by derived placement

- GIVEN a control plane registered as `cluster_id: X`
- AND an `AgentRuntime` with explicit `cluster_id: X`, and an `AgentRuntime` with no `cluster_id` whose referenced gateway is placed on `Y`
- WHEN it opens `WatchAgentRuntimes` with its bearer token and `cluster_id: X`
- THEN the stream is accepted
- AND only the `AgentRuntime` whose effective cluster is `X` is delivered, in the replay and as live events
- AND the `AgentRuntime` whose effective cluster resolves to `Y` is not delivered

#### Scenario: PLAT-CLUS-10.02 -- Registered control plane watches its own cluster

- GIVEN a control plane registered as `cluster_id: X`
- WHEN it opens `WatchGateways` with its bearer token and `cluster_id: X`
- THEN the stream is accepted
- AND only events for gateways with `cluster_id: X` are delivered

#### Scenario: PLAT-CLUS-10.03 -- Registered control plane watches role bindings

- GIVEN a control plane registered as `cluster_id: X`
- AND gateways assigned to `X` and to `Y`, each with a RoleBinding, and a global RoleBinding
- WHEN it opens `WatchRoleBindings` with its bearer token and `cluster_id: X`
- THEN the stream is accepted
- AND only bindings for gateways assigned to `X` are delivered, in the replay and as live events
- AND bindings for gateways assigned to `Y` and global bindings are not delivered

#### Scenario: PLAT-CLUS-10.04 -- Registered control plane asks for another cluster

- GIVEN a control plane registered as `cluster_id: X`
- WHEN it opens `WatchGateways` with `cluster_id: Y`
- THEN the api-server returns `PERMISSION_DENIED`

#### Scenario: PLAT-CLUS-10.05 -- Registered control plane omits the filter

- GIVEN a control plane registered as `cluster_id: X`
- WHEN it opens `WatchGateways` with no `cluster_id`
- THEN the api-server returns `INVALID_ARGUMENT`

#### Scenario: PLAT-CLUS-10.06 -- Anonymous watch rejected

- GIVEN a gRPC client with no bearer token
- WHEN it opens any `Watch*` RPC
- THEN the api-server returns `UNAUTHENTICATED`

### Requirement: PLAT-CLUS-15 -- ListRoleBindings Fails Closed Without a User

`ListRoleBindings` serves two distinct intents that the api-server SHALL keep
separate and SHALL NOT let silently convert into each other:

- a per-user query, with `user_id` set, that returns only that user's bindings
  (optionally narrowed by `gateway_id` and the cluster scope of PLAT-CLUS-10); and
- a deliberate cluster-wide resync, with `user_id` empty and no `gateway_id`, that
  returns every surviving binding under the caller's mandatory `cluster_id` scope so
  the control plane recovers a missed owner grant (`control-plane.spec.md`,
  "Requirement: CTRL-CORE-08 -- Role Binding Resync").

The api-server SHALL reject a `ListRoleBindings` request that carries an empty
`user_id` together with a `gateway_id` filter. It SHALL return `INVALID_ARGUMENT`
and SHALL perform no database read for that request. Such a request would otherwise
degrade a per-user list into a per-gateway, all-user list and disclose every user's
bindings on that gateway. The rule applies to every caller, independent of the
cluster-scope check in PLAT-CLUS-10.

The all-binding read SHALL be reachable only through the explicit cluster-wide
resync branch, defined above. It SHALL NOT be the fallback of a request that merely
omits `user_id`. The resulting `INVALID_ARGUMENT` is a terminal client error and
SHALL NOT be retried by the caller.

Existing accepted behavior SHALL be preserved: a request with `user_id` set returns
only that user's bindings, and the cluster-wide resync continues to reach the
all-binding read under its mandatory `cluster_id` scope.

#### Scenario: PLAT-CLUS-15.01 -- Empty user with a gateway filter is rejected without a read

- GIVEN a `ListRoleBindings` request with an empty `user_id`, a `gateway_id`, and a valid `cluster_id` scope
- WHEN the api-server handles the request
- THEN it SHALL return `INVALID_ARGUMENT`
- AND it SHALL perform no database read of role bindings
- AND it SHALL NOT return any binding

#### Scenario: PLAT-CLUS-15.02 -- Per-user gateway query returns only that user

- GIVEN role bindings for several users on the same gateway assigned to `cluster_id: X`
- WHEN a `ListRoleBindings` request sets `user_id` to one user, `gateway_id` to that gateway, and `cluster_id: X`
- THEN the response SHALL contain only that user's bindings on that gateway
- AND no other user's bindings SHALL be returned

#### Scenario: PLAT-CLUS-15.03 -- Cluster-wide resync is the only all-binding path

- GIVEN a `ListRoleBindings` request with an empty `user_id`, no `gateway_id`, and a valid `cluster_id` scope
- WHEN the api-server handles the request
- THEN it SHALL read all surviving bindings and return those whose gateway is assigned to that cluster
- AND this resync branch SHALL be the only request shape that reaches the all-binding read

### Requirement: PLAT-CLUS-11 -- Control-Plane Identity

A caller whose JWT `sub` matches the `oidc_subject` of a registered `ManagedCluster` SHALL be treated as the control plane of that cluster. On the gRPC API it is authorized without role bindings, but only within its own cluster:

- It MAY read every fleet-wide record it reconciles from: `Get`/`List`/`Watch` on managed clusters, and `GetGateway` for any gateway by id. A `GetGateway` read is fleet-wide: the control-plane identity SHALL resolve a gateway by id regardless of the gateway's owning cluster, and SHALL NOT receive `NOT_FOUND` for a gateway owned by another cluster. Gateway and role-binding lists and watches remain scoped by the Watch Stream Caller Binding.
- It MAY call the gateway writes `UpdateGateway`, `SetGatewayVersion`, `AdjustActiveSandboxCount`, `SetActiveSandboxCount`, and `ReportSandboxEvents` only for a gateway whose `cluster_id` is its own. A write to another cluster's gateway SHALL return `PERMISSION_DENIED`. `UpdateGateway` SHALL NOT change `cluster_id` to any other cluster. A sandbox-count write for a namespace no live gateway backs is a no-op and is let through, and a sandbox-events report for such a namespace is a no-op as well (`platform/gateway-sandbox-events.spec.md`, OSG-SEVT-02).
- It MAY call `FinalizeGatewayDeletion` to report deletion finalization complete, but only for a **tombstone** (a soft-deleted gateway) whose `cluster_id` is its own. The server SHALL resolve the gateway with a lookup that includes soft-deleted rows, because the normal lookup does not find a tombstone. It SHALL return `PERMISSION_DENIED` for a live gateway, for a tombstone owned by another cluster, and for an unknown id, so this narrow authority cannot be used to probe or finalize gateways the caller does not own. This is the control plane's only path to finalize a deletion; it does NOT grant `DeleteGateway` (`platform/gateway-deletion-finalization.spec.md` GTW-DEL-10).
- It MAY delete only its own `ManagedCluster` record, and SHALL NOT create or update any.
- Any other `hypershell.v1` method (for example `CreateGateway`, `DeleteGateway`) SHALL be refused. `DeleteGateway` stays refused even for the control plane's own-cluster tombstone; the control plane reports finalization through `FinalizeGatewayDeletion` instead.
- On both the gRPC and HTTP APIs it SHALL NOT be recorded as a daily-active user.
- On the HTTP API it SHALL NOT bypass role-binding authorization, except to delete its own record (see "Requirement: Record Writes and Deregistration").

A caller that is both on `RBAC_SERVICE_ACCOUNTS` and registered SHALL be treated as a registered control plane, so the hub's co-located control plane is scoped like every other. An allowlisted account that has not registered keeps the bootstrap exemption from role bindings, except for `ManagedCluster` record writes.

The identity SHALL apply only to a caller the gRPC auth interceptor authenticated. If the subject lookup, or the lookup of a gateway's cluster, fails, the call SHALL fail with `UNAVAILABLE`, never be granted and never be answered with `PERMISSION_DENIED`, so a control plane retries a transient database error instead of treating it as fatal. When the api-server runs without the ManagedCluster service, the identity is off and `RBAC_SERVICE_ACCOUNTS` is the only control-plane identity.

The hub exposes its gRPC API through a public Route (`hub-grpc-tls.spec.md`), so these rules, not network placement, keep a compromised or misbehaving control plane inside its own cluster.

#### Scenario: PLAT-CLUS-11.01 -- New spoke reports sandbox counts with no hub change

- GIVEN a spoke control plane whose OIDC client is not on `RBAC_SERVICE_ACCOUNTS`
- AND it has registered, so its `sub` is the `oidc_subject` of cluster `X`
- WHEN it calls `SetActiveSandboxCount` for the namespace of a gateway assigned to `X`
- THEN the call is authorized without any role binding

#### Scenario: PLAT-CLUS-11.05 -- New spoke reports sandbox events with no hub change

- GIVEN a spoke control plane whose OIDC client is not on `RBAC_SERVICE_ACCOUNTS`
- AND it has registered, so its `sub` is the `oidc_subject` of cluster `X`
- WHEN it calls `ReportSandboxEvents` for the namespace of a gateway assigned to `X`
- THEN the call is authorized without any role binding
- AND the report for any other cluster's gateway namespace SHALL be denied

#### Scenario: PLAT-CLUS-11.02 -- Control plane writes another cluster's gateway

- GIVEN control planes registered as `X` and `Y`, and a gateway assigned to `X`
- WHEN `Y` calls `UpdateGateway`, `SetGatewayVersion`, or `AdjustActiveSandboxCount` for that gateway, or `UpdateGateway` on its own gateway with `cluster_id: X`
- THEN the api-server returns `PERMISSION_DENIED`

#### Scenario: PLAT-CLUS-11.06 -- Control plane reads another cluster's gateway

- GIVEN control planes registered as `X` and `Y`, and a gateway assigned to `X`
- WHEN `Y` calls `GetGateway` for that gateway
- THEN the api-server returns the gateway
- AND the response SHALL NOT be `NOT_FOUND`

#### Scenario: PLAT-CLUS-11.07 -- Control plane finalizes only its own-cluster tombstone

- GIVEN control planes registered as `X` and `Y`
- AND a soft-deleted (tombstone) gateway whose `cluster_id` is `X`, and a live gateway whose `cluster_id` is `X`
- WHEN `X` calls `FinalizeGatewayDeletion` for its own tombstone gateway
- THEN the api-server SHALL authorize the call without any role binding
- WHEN `X` calls `FinalizeGatewayDeletion` for the live gateway, or `Y` calls it for `X`'s tombstone, or any caller calls it for an unknown id
- THEN the api-server SHALL return `PERMISSION_DENIED`
- AND `X` calling `DeleteGateway` for its own tombstone SHALL still return `PERMISSION_DENIED`

#### Scenario: PLAT-CLUS-11.03 -- Unregistered caller cannot use control-plane-only writes

- GIVEN a caller that is neither on `RBAC_SERVICE_ACCOUNTS` nor registered, holding `gateway:owner`
- WHEN it calls `AdjustActiveSandboxCount`
- THEN the api-server returns `PERMISSION_DENIED`

#### Scenario: PLAT-CLUS-11.04 -- Registry lookup fails

- GIVEN the ManagedCluster lookup for the caller's `sub` returns a database error
- WHEN a caller calls any gRPC method with RBAC enforcement on (authentication on, `security/rbac-enforcement.spec.md` SEC-RBAC-14)
- THEN the api-server returns `UNAVAILABLE`
- AND the control plane retries

### Requirement: PLAT-CLUS-12 -- Fail-Closed Startup

The control plane SHALL NOT open the `WatchGateways` gRPC stream until a successful `/registration` response has been received. On registration failure at startup, the control plane SHALL retry with exponential backoff indefinitely, logging the error on each attempt. It SHALL NOT proceed with an unresolved `cluster_id`.

The exceptions are the non-retryable responses. On 403 Forbidden the control plane lacks the required Keycloak role; on 409 Conflict its name is taken or its subject is registered under another name. In both cases retrying will not help: the control plane SHALL log the error and exit, surfacing a clear message (the missing `managed-cluster-registrar` role, or the API's conflict message naming the record an operator must remove).

#### Scenario: PLAT-CLUS-12.01 -- Transient failure retried with backoff

- GIVEN the API server is temporarily unreachable (network partition, restart)
- WHEN the control plane attempts to register at startup
- THEN it SHALL retry with exponential backoff
- AND it SHALL NOT open `WatchGateways` until registration succeeds

#### Scenario: PLAT-CLUS-12.02 -- 403 exits immediately

- GIVEN the API server returns 403 (role not yet assigned in Keycloak)
- WHEN the control plane attempts to register at startup
- THEN it SHALL NOT retry
- AND it SHALL log a clear error identifying the missing `managed-cluster-registrar` role and exit

#### Scenario: PLAT-CLUS-12.03 -- 409 exits immediately

- GIVEN the API server returns 409 (name collision)
- WHEN the control plane attempts to register at startup
- THEN it SHALL NOT retry
- AND it SHALL log the API's conflict message and exit

### Requirement: PLAT-CLUS-13 -- E2E Coverage

The e2e suite SHALL directly validate this spec's behavior as area 12 of
`e2e-testing.spec.md` (ManagedCluster Registration Coverage and Multi-Cluster
Fleet Coverage), rather than only consuming the registered cluster for gateway
placement: the co-located control plane's self-registration (non-empty
`oidc_subject`, fresh `last_seen_at`, and declared capabilities), idempotent
`/registration`, capability replacement and validation, the
`managed-cluster-registrar` 403 and name-collision 409 paths, and the gateway
create 400 for an empty or unregistered `cluster_id`. Under `E2E_MULTICLUSTER=1`
a second registered cluster SHALL be exercised for cross-cluster placement and
release promotion.

#### Scenario: PLAT-CLUS-13.01 -- Registration behavior is exercised end to end

- GIVEN a running environment
- WHEN the e2e suite runs area 12
- THEN it SHALL assert the registration, idempotency, RBAC, and collision behavior above against the live API

### Requirement: PLAT-CLUS-16 -- Self-Check Verdict Carried on the Heartbeat

`POST /managed_clusters/registration` SHALL accept an OPTIONAL `health` object in
the request body carrying the control plane's most recent on-cluster self-check
verdict (`managed-cluster-self-healthcheck.spec.md`, PLAT-HLTH-05). When present,
the API server SHALL store it on the matching `ManagedCluster` record's `health`
field (PLAT-DATA-32) in the same transaction that updates `last_seen_at`, and
SHALL surface it through `GET /managed_clusters` and `GET /managed_clusters/{id}`.

Reporting the verdict SHALL NOT regress liveness or registration semantics. Every
call SHALL still update `last_seen_at` (PLAT-CLUS-05) whether or not it carries a
`health` object. A call that omits `health` (absent or `null`) SHALL be a no-op
for the stored verdict and SHALL preserve it rather than clearing it, the same
backward-compatible rule capabilities follow (PLAT-CLUS-07), so a mixed-version
rolling upgrade never drops a cluster's verdict. The narrow registration response
(`{ "cluster_id" }` only) SHALL be unchanged. A malformed `health` object SHALL
be rejected with 400 atomically, changing neither the stored verdict nor
`last_seen_at`.

Only the registering control plane SHALL write `health`. Generic
`POST /managed_clusters` and `PATCH /managed_clusters/{id}` requests SHALL NOT
assign or modify it (PLAT-DATA-32).

#### Scenario: PLAT-CLUS-16.01 -- Verdict stored and surfaced on the heartbeat

- GIVEN a registered control plane that computed a self-check verdict
- WHEN its next heartbeat carries the `health` object
- THEN the verdict SHALL be stored on the `ManagedCluster` record
- AND `GET /managed_clusters` SHALL surface it
- AND `last_seen_at` SHALL be updated to the call time

#### Scenario: PLAT-CLUS-16.02 -- Health-less heartbeat preserves the stored verdict

- GIVEN a `ManagedCluster` that already stores a verdict
- WHEN a heartbeat arrives with no `health` object
- THEN the stored verdict SHALL remain unchanged
- AND `last_seen_at` SHALL still be updated

#### Scenario: PLAT-CLUS-16.03 -- Malformed verdict rejected atomically

- GIVEN a registered control plane with a stored verdict
- WHEN it sends a heartbeat whose `health` object is malformed
- THEN the API SHALL return 400
- AND the stored verdict and `last_seen_at` SHALL remain unchanged

---

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| Every control plane registers; no unregistered mode | The hub's co-located control plane is physically a spoke already (it deploys only into its own cluster with in-cluster credentials). Giving it an identity removes the one code path that could not be scoped server-side and makes registration, filtering, and authenticated watches run in every environment. |
| Name collision is a 409, not an adoption | A silent takeover would re-home the gateways referencing the old record. Failing loudly makes the operator decide, and the seed scripts simply stop creating the record so the collision never happens on a fresh environment. |
| `name` unique across all records | Seed scripts, e2e discovery, and operators look clusters up by name. Two records with one name would make that lookup nondeterministic. |
| Manual `POST /managed_clusters` records are inert | Nothing consumes `kubeconfig_secret`, and no control plane filters on a record it did not register. Keeping the endpoint avoids an API break for `hsctl`, but the spec is explicit that it does not add a cluster to the fleet. |
| Gateways must reference a registered cluster | With every control plane filtering, an unassigned gateway is orphaned forever. Rejecting it at create time turns a silent no-op into an immediate, actionable error. |
| Watch-stream binding checks the caller's registered cluster, not a role | The identity that matters is "which cluster is this", and registration already established it. A role would only prove the caller is some control plane. |
| A registered cluster is a control-plane identity; `RBAC_SERVICE_ACCOUNTS` is only the bootstrap fallback | Adding a spoke must not require a hub-side configuration change. Registration is already gated by a Keycloak role and records the caller's `sub`, so the registry is the list of control planes. The allowlist remains for a control plane that must act before it has registered. |
| A control plane is scoped to its own cluster, not exempt | Every spoke holds credentials on a cluster the hub operator may not control, and the hub's gRPC API is public. An unscoped exemption let any spoke rewrite another cluster's gateways, move them onto itself, change a fleet-wide release image, or delete other clusters' records. |
| Re-registration restores a deleted record instead of creating one | The soft-deleted row keeps its `(oidc_subject, name)` index entry, so a fresh insert failed with a permanent 409; a new id instead would orphan every gateway on the cluster and let the namespace GC reap them. Restoring keeps gateways attached, makes an accidental delete self-healing, and leaves decommissioning to revoking the client. |
| Record writes need `platform:admin`; a control plane may delete only its own | Records gate placement and registration for a whole cluster. `gateway:creator` is held by every signed-in user on the GitOps hubs, so it cannot authorize them; self-deregistration keeps the teardown path working without an admin token. |
| Single `/registration` endpoint for both register and heartbeat | Eliminates a separate heartbeat endpoint. The idempotent registration call already has all the information needed to update `last_seen_at`. Fewer endpoints, simpler RBAC surface. |
| Namespaced string capabilities with match-all selectors | Provider, network, runtime, and future dimensions remain independent and extensible without a provider-by-network schema matrix. |
| Registration replaces the complete capability set | GitOps remains the source of truth, removed capabilities do not linger, and one heartbeat converges deployment configuration into placement state. |
| Narrow response body (`{ "cluster_id" }` only, not full ManagedCluster) | The control plane needs exactly one thing from registration: its stable `cluster_id` to use as the `WatchGateways` filter. Returning the full ManagedCluster object would expose fields the control plane cannot and should not act on. The narrow shape is intentional and differs from the standard `GET /managed_clusters/{id}` response by design. |
| 403 and 409 exit immediately; other failures retry with backoff | A 403 means the Keycloak role is absent and a 409 means an operator must remove a record; retrying either is pointless and delays operator awareness. Network or 5xx errors are transient; exponential backoff recovers automatically without operator intervention. |
| `(oidc_subject, name)` upsert key | `oidc_subject` alone allows a control plane to change its human name between deployments. Requiring both prevents accidental name changes and makes conflicts explicit rather than silent. |
| `last_seen_at` as passive liveness, not a status field | Keeps the control plane's self-reported liveness separate from the hub reconciler's view of cluster state. The `status` field remains the reconciler's domain. |
| Self-check verdict carried on the heartbeat, not a new endpoint | The heartbeat already runs on a loop, authenticates the spoke, and writes only the spoke's own record. Carrying the readiness verdict there reuses that path and leaves the RBAC surface unchanged, consistent with the single-`/registration`-endpoint decision. A health-less heartbeat preserves the stored verdict so a rolling upgrade never drops it (`managed-cluster-self-healthcheck.spec.md`). |
| No active health probing from the hub | Control planes call in; the hub does not need to reach out. Avoids hub-to-spoke credential management and works across network topologies where the hub cannot initiate connections to spokes. |
| Role assigned by admin in production, pre-assigned in dev realms | The `managed-cluster-registrar` role is a privilege gate. A Keycloak admin must explicitly grant it before a production control plane can self-register, providing a human control point for fleet membership. Development realms are code-owned, so the grant ships with them. |
| JWT-direct enforcement, not DB-synced | `managed-cluster-registrar` is not in `JWTSyncedRoles` because it should never be auto-assigned (unlike `gateway:creator`) and does not need a DB binding lifecycle. A live JWT claim check in `isAuthorized` is sufficient and avoids polluting the sync table with a role that applies to a narrow class of service accounts. |
