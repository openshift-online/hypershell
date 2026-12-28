# Gateway Deletion and Finalization Specification

**Date:** 2026-09-14
**Status:** Draft

## Purpose

This spec defines the authoritative, cross-cutting contract for **complete
deletion and finalization of a Gateway**: how the platform reclaims every
resource a Gateway owns, how deletion behaves safely across transient API and
gRPC disconnections, and when a Gateway is considered fully finalized. It is an
umbrella spec that unifies the deletion behavior already specified per resource
class and closes the gaps between those specs so that no owned resource is
orphaned silently.

HyperShell does not model Gateway deletion with a Kubernetes finalizer or a
`deletionTimestamp`. A Gateway is deleted by soft-deleting its Postgres row and
emitting a watch `DELETED` event; the control plane performs the actual resource
teardown asynchronously, driven by that event through the reconcile queue.
"Finalization" in this spec therefore means the platform-level equivalent of a
finalizer: the ordered set of guarantees that gate a Gateway's record from being
finally removed, and that keep its teardown durable until it completes or is
handed to an explicit recovery path.

This spec is a sub-spec of [`control-plane.spec.md`](./control-plane.spec.md)
and coordinates the deletion requirements defined in:

- [`openshell-gateway-namespace-gc.spec.md`](./openshell-gateway-namespace-gc.spec.md)
  - namespace cascade delete and the periodic namespace garbage-collection recovery path.
- [`watch-delete-events.spec.md`](./watch-delete-events.spec.md)
  - the delete event carries the resource snapshot the teardown needs.
- [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md)
  - gateway and console Keycloak client cleanup and recorded-identity resolution.
- [`openshell-gateway-service-accounts.spec.md`](./openshell-gateway-service-accounts.spec.md)
  - service-account client revocation and deletion, and the API-server pre-delete barrier.
- [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md)
  - per-gateway database and role cleanup on the gateway database server, and
    the `PostgreSQLDatabase` orphan signal.
- [`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md)
  - credential-namespace RBAC cleanup. Vault-backed provider credentials are not an
    owned-resource class for deletion: they live at a flat, unguessable, un-listable KV
    path and are left inert on delete (see that spec's Provider Credential Lifecycle on
    Deletion).

Where a per-resource spec already defines a resource's cleanup behavior, that
spec remains authoritative for that resource. This spec defines the enumeration
that binds them together, the resume-on-disconnect contract, and the
finalization and no-silent-orphan guarantees that span all of them.

This spec refines the durable-deletion and fail-closed guarantees of the
control-plane reconciliation contract
([`../standards/control-plane/reconciliation-contract.spec.md`](../standards/control-plane/reconciliation-contract.spec.md),
STD-RCON-07, STD-RCON-08, STD-RCON-09); it refines that contract and does not
weaken it.

## Domain Vocabulary

- **Gateway-owned resource** - any resource whose lifecycle is bound to a single
  Gateway and which the platform created for that Gateway. Owned resources fall
  into two location classes:
  - **In-namespace resources** - resources inside the gateway's managed
    namespace (`openshell-<hex>`). These are normally reclaimed by the namespace
    delete cascade.
  - **Out-of-namespace resources** - resources that live outside the gateway's
    namespace and are not reached by the namespace cascade: the cluster-scoped
    ClusterRoleBinding, the gateway/console/service-account Keycloak clients, the
    per-gateway database and login role on the platform's gateway database
    server, any credential-namespace RBAC, and, for an operator-mode gateway, its
    tenant workspace namespaces (OSG-OPWS-06).
- **Finalization** - the point at which a Gateway's teardown is complete: every
  owned resource has been reclaimed or confirmed already absent, or its residue
  has been handed to an explicit, documented recovery path. The soft-deleted row
  and its delete tombstone are the durable record that keeps teardown retrying
  until finalization.
- **Finalization barrier** - a pre-removal gate that prevents a Gateway record
  from being finally removed until a required cleanup precondition is met. Today
  the only such barrier is the API-server service-account cleaner
  (`cleanBeforeDeletion`); this spec generalizes the concept.
- **Recovery path** - an explicit, durable mechanism that reclaims an owned
  resource whose teardown could not complete inline: the periodic namespace
  garbage collector, and Keycloak orphan-client reconciliation keyed on client
  attributes. A recovery path is a specified, operable behavior, not a manual
  ad-hoc step.
- **Silent orphan** - an owned resource that is left behind after finalization
  without any durable, operator-visible signal and without a recovery path that
  will reclaim it. Silent orphans are prohibited.

## Requirements

### Requirement: GTW-DEL-01 -- Deletion Enumerates Every Gateway-Owned Resource Class

When the control plane processes a Gateway delete event, it SHALL reconcile
every gateway-owned resource class toward absence. The complete set of owned
resource classes is:

1. The gateway's managed namespace and, by cascade, all in-namespace resources
   (Deployment, Service, Secrets including the KEK and database-credentials
   Secrets, ConfigMaps, PVCs, ServiceAccount, Roles/RoleBindings,
   NetworkPolicies, cert-manager Certificates, Gateway API objects, console
   workloads, and the gateway's agent sandbox pods and
   their Sandbox resources).
2. The cluster-scoped ClusterRoleBinding created for the gateway.
3. The gateway's Keycloak clients: the gateway client, the console client, and
   every service-account client.
4. The gateway's database and login role (`gw_<gatewayID>`) on the platform's
   gateway database server, reached with the admin credentials mounted into the
   controller.
5. Any credential-namespace RBAC (Role and RoleBinding) the gateway created in a
   separate credential namespace.
6. For a Vault-backed gateway, the gateway's per-tenant provider-secret KV mount
   (`openshell-gw/<namespace>`) on the per-cluster provider Vault.
7. For an operator-mode gateway (`workspace_mode = operator`), the gateway's tenant
   workspace namespaces. The external operator creates these outside the gateway's
   own namespace, so the cascade cannot reach them; they are identified by the
   administrator-approved namespace label key set to the value derived from the
   gateway's namespace and reclaimed best-effort, the operator-mode counterpart to
   the managed-mode per-workspace namespace cleanup (OSG-OPWS-06, OSG-CORE-18.07).

The enumeration SHALL be authoritative and SHALL NOT depend on the namespace
delete cascade reaching a resource. Every out-of-namespace resource class SHALL
be reconciled explicitly on the delete-event path, because the namespace cascade
cannot reach it.

A Vault-backed gateway's provider secrets are reclaimed by deleting the gateway's
**per-tenant KV mount**. Each gateway has its own KV v2 mount (`openshell-gw/<namespace>`)
on the per-cluster provider Vault; the control plane deletes that mount through its scoped
provisioner identity, which removes every provider-credential entry in one operation, with
no enumeration and no handle needed. Mount deletion is best-effort and idempotent: a
failure (for example Vault unreachable at teardown) is a non-fatal signal a later reconcile
retries, and a left-behind mount holds only entries that are already unreferenced (the
gateway database is dropped above) and un-listable from any tenant identity. See
[`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md)
(Provider Credential Lifecycle on Deletion).

#### Scenario: GTW-DEL-01.01 -- Normal deletion reclaims all owned resource classes

- GIVEN a running Gateway with a managed namespace, a ClusterRoleBinding,
  provisioned Keycloak clients, per-gateway database resources, and (if
  configured) credential-namespace RBAC
- WHEN the control plane processes the Gateway delete event
- THEN it SHALL delete the managed namespace, cascading removal of its
  in-namespace resources
- AND it SHALL delete the ClusterRoleBinding, the Keycloak gateway, console, and
  service-account clients, the per-gateway database resources, and the
  credential-namespace RBAC
- AND when every class is absent it SHALL report the delete complete through the
  finalization-completion signal (GTW-DEL-10)

#### Scenario: GTW-DEL-01.02 -- Owned resource is reclaimed even when the namespace survives

- GIVEN a Gateway whose managed namespace cannot be deleted by the cascade
  (for example the namespace is shared, pre-existing, or already terminating)
- WHEN the control plane processes the Gateway delete event
- THEN it SHALL still reconcile every in-namespace owned resource toward absence
  by an owned-resource sweep rather than relying on the namespace cascade
- AND it SHALL still reconcile every out-of-namespace owned resource toward absence

### Requirement: GTW-DEL-02 -- In-Namespace Owned-Resource Sweep Covers Every Owned Type

When the managed namespace is not deleted (it survives, is unmanaged, is shared,
or belongs to another instance), the control plane SHALL reclaim the gateway's
in-namespace owned resources by an owned-resource sweep. The sweep SHALL cover
every owned resource type the platform can create in a gateway namespace, so a
newly introduced owned type is not leaked when the cascade does not run. The
sweep SHALL identify owned resources by the management label
(`hypershell.redhat.io/managed=true`) and SHALL treat an absent resource type
(for example a missing optional CRD) and an already-absent resource as success.

#### Scenario: GTW-DEL-02.01 -- Surviving namespace still has its gateway resources swept

- GIVEN a Gateway delete event whose managed namespace survives the delete
- WHEN the control plane sweeps the namespace for owned resources
- THEN it SHALL delete every resource carrying the management label across all
  owned resource types
- AND a resource type whose CRD is not installed SHALL be skipped without failing
  the sweep

#### Scenario: GTW-DEL-02.02 -- New owned resource type is not leaked

- GIVEN the platform gains a new owned in-namespace resource type
- WHEN a Gateway whose namespace survives is deleted
- THEN the owned-resource sweep SHALL include that new type
- AND the resource SHALL NOT be left behind

### Requirement: GTW-DEL-03 -- Partial Deletion Failures Are Aggregated, Retried, and Never Silently Swallowed

Deletion SHALL attempt every owned-resource class regardless of an individual
class's failure, and SHALL aggregate the failures rather than stop at the first
one. A cleanup step whose failure is transient or retryable SHALL cause the
delete event to be retried until it succeeds; the delete SHALL NOT be reported
complete while a required owned resource remains present and reclaimable. An
already-absent resource (Kubernetes `NotFound`, or an empty Keycloak lookup)
SHALL be treated as success for that class. No owned-resource cleanup failure
SHALL be swallowed without either propagating for retry or being recorded through
the no-silent-orphan signal below.

#### Scenario: GTW-DEL-03.01 -- One resource class fails, the rest still run

- GIVEN a Gateway delete where deleting the database resources fails transiently
- WHEN the control plane processes the delete
- THEN it SHALL still attempt namespace, ClusterRoleBinding, Keycloak, and
  credential-RBAC cleanup
- AND it SHALL aggregate the database failure and return an error so the delete
  event is retried
- AND the delete SHALL NOT be reported complete until the database resources are
  absent

#### Scenario: GTW-DEL-03.02 -- Already-absent resources make deletion succeed

- GIVEN a Gateway delete event replayed after its owned resources were already
  reclaimed
- WHEN the control plane processes the replayed delete
- THEN every cleanup step SHALL treat its target as already absent
- AND the delete SHALL be reported complete without error

### Requirement: GTW-DEL-04 -- Transient API and gRPC Disconnection Pauses Safely

Deletion SHALL be safe across a transient loss of the API server or the watch
stream. When a read the teardown depends on cannot be confirmed (for example
loading the delete event's enrichment, or confirming liveness), the
control plane SHALL NOT make a destructive assumption from the unconfirmed read;
it SHALL defer and retry rather than proceed on a stale or failed view. The watch
client SHALL reconnect with bounded backoff, and the delete event SHALL NOT be
silently dropped: a delete event whose enrichment cannot be loaded SHALL be
surfaced (logged as a warning and, where a recovery path does not otherwise
cover it, recorded through the no-silent-orphan signal) rather than discarded
such that only the namespace garbage collector could ever recover it.

#### Scenario: GTW-DEL-04.01 -- API unreachable during teardown defers the delete

- GIVEN a Gateway delete is in progress
- WHEN the API server becomes unreachable so a required read fails
- THEN the control plane SHALL NOT treat the unread state as "already cleaned"
- AND it SHALL return an error so the delete event is retried later
- AND it SHALL NOT delete or skip a resource based on the failed read

#### Scenario: GTW-DEL-04.02 -- Watch stream drops mid-deletion and reconnects

- GIVEN a Gateway delete has partially completed when the watch stream drops
- WHEN the watch client reconnects with bounded backoff
- THEN the pending delete SHALL still be retried from the reconcile queue
- AND the completed steps SHALL be idempotent so re-running them causes no error

### Requirement: GTW-DEL-05 -- Delete Intent Survives Reconnects and Process Restarts

A Gateway delete, once observed, SHALL remain durable until finalization. The
reconcile queue SHALL retry a failed delete indefinitely with bounded backoff,
and pending delete retries SHALL survive a watch reconnect. A delete SHALL win
event coalescing: a non-delete event SHALL NOT overwrite or resurrect a pending
delete, and after a successful delete a tombstone SHALL prevent a stale inventory
snapshot from re-provisioning the gone Gateway. Because the delete event carries
the resource snapshot, teardown SHALL be possible after a control-plane restart
with no in-memory state.

#### Scenario: GTW-DEL-05.01 -- Delete retries persist across a restart via the snapshot

- GIVEN the control plane restarts with no in-memory state while a Gateway delete
  is pending
- WHEN it receives the Gateway delete event carrying the resource snapshot
- THEN it SHALL read the namespace and other fields from the snapshot
- AND it SHALL reclaim the owned resources without depending on any in-memory cache

#### Scenario: GTW-DEL-05.02 -- A stale create snapshot cannot resurrect a deleted gateway

- GIVEN a Gateway was deleted and its teardown completed, leaving a tombstone
- WHEN a stale inventory seed still lists that Gateway
- THEN the control plane SHALL NOT re-provision it
- AND the tombstone SHALL be preserved

#### Scenario: GTW-DEL-05.03 -- A stale write cannot restore a deleted Gateway

- GIVEN a writer read a live Gateway and deletion committed before its update
- WHEN the writer tries to replace the Gateway
- THEN the API SHALL report the Gateway as not found
- AND the write SHALL leave the tombstone unchanged and emit no update event

### Requirement: GTW-DEL-06 -- Finalization Gates Record Removal on Required Cleanup or a Recovery Path

A Gateway SHALL NOT be considered finalized until each owned resource class is
either reclaimed (or confirmed absent) or has been handed to an explicit,
documented recovery path. Required-inline cleanup and recovery-path cleanup are
distinguished as follows:

- **Required-inline** classes SHALL be reclaimed by the delete-event teardown and
  keep the delete retrying until they are absent: the service-account Keycloak
  clients (which SHALL be disabled and deleted before the gateway and console
  clients are removed), the per-gateway database resources, and the managed
  namespace or the in-namespace owned-resource sweep.
- **Recovery-path** classes MAY be handed to a documented recovery path when
  inline cleanup cannot complete: the managed namespace is recoverable by the
  periodic namespace garbage collector, and leaked Keycloak clients are
  recoverable by orphan-client reconciliation keyed on client attributes.

Where an API-server pre-delete barrier exists, it SHALL gate the Postgres
soft-delete on its required precondition and SHALL return a retryable error
(rather than deleting the row) when that precondition cannot be met. The
service-account barrier SHALL remain authoritative for service-account cleanup as
specified in
[`openshell-gateway-service-accounts.spec.md`](./openshell-gateway-service-accounts.spec.md).

For a Gateway deleted before it has been assigned a cluster, no control plane
can have provisioned its cluster-owned resources or receive its cluster-scoped
delete event. After the API-server cleanup barriers succeed, the API server SHALL
resolve its delete convergence window within the deletion transaction. The
decision SHALL use the cluster assignment on the locked deleted row so a
concurrent placement cannot cause an assigned Gateway to be finalized without
control-plane cleanup. Assigned Gateways SHALL continue to require the
control-plane finalization signal.

#### Scenario: GTW-DEL-06.01 -- Service accounts are cleaned before the gateway client and record

- GIVEN a Gateway with active service-account clients
- WHEN the Gateway is deleted
- THEN the service-account clients SHALL be disabled and deleted before the
  gateway and console Keycloak clients are removed
- AND the Postgres row SHALL NOT be finalized while the service-account cleanup
  precondition is unmet, which SHALL surface as a retryable error rather than a
  silent success

#### Scenario: GTW-DEL-06.02 -- Namespace teardown that cannot complete is owned by the recovery path

- GIVEN a Gateway delete whose managed namespace deletion could not be completed
  inline
- WHEN inline teardown finishes its other classes
- THEN the surviving namespace SHALL be recoverable by the periodic namespace
  garbage collector
- AND that hand-off SHALL be a specified recovery path, not a manual step

#### Scenario: GTW-DEL-06.03 -- Deletion before placement completes inline

- GIVEN a Gateway awaiting placement with no assigned cluster
- WHEN its deletion passes the API-server cleanup barriers
- THEN its delete convergence window SHALL resolve as `within_10m`
- AND no control-plane finalization signal SHALL be required

#### Scenario: GTW-DEL-06.04 -- Placement races with deletion

- GIVEN a Gateway deletion racing with a cluster assignment
- WHEN the assignment commits before the Gateway row is deleted
- THEN the Gateway SHALL be treated as assigned
- AND its delete window SHALL remain open until control-plane finalization or the deadline

### Requirement: GTW-DEL-07 -- No Owned Resource Is Orphaned Silently

The platform SHALL NOT leave credentials, databases, routes, or namespaces (or
any other owned resource) behind without either a recovery path that will reclaim
them or a durable, operator-visible signal that records the residue. When
deletion deliberately downgrades a failure to non-fatal (for example an invalid
or unresolvable stored Keycloak identity) and no recovery path will reclaim the affected resource, the control plane SHALL
record a durable, operator-visible signal that names the owned resource kind, its
identifier, and the reason it was not reclaimed. A controller log line alone is
not a sufficient signal for a resource with no recovery path. The durable signal
SHALL be recorded where it outlives the deleted resources (for example a
Kubernetes Event in the control-plane namespace, consistent with the garbage
collector's `GarbageCollected` Event) and SHALL NOT contain secrets.

#### Scenario: GTW-DEL-07.01 -- Leaked Keycloak client with no recovery is recorded durably

- GIVEN a Gateway delete where the stored gateway identity cannot be resolved,
  so the gateway's Keycloak clients cannot be located and deleted inline
- WHEN the delete otherwise completes
- THEN the control plane SHALL record an `IncompleteFinalization` Warning Event
  with resource kind `KeycloakClient` that identifies the affected Keycloak
  client and the reason it was not reclaimed
- AND the control plane SHALL finalize the gateway deletion
- AND that signal SHALL survive the deletion of the gateway's namespace
- AND it SHALL NOT contain any secret

#### Scenario: GTW-DEL-07.02 -- Failed database cleanup is recorded as a PostgreSQLDatabase orphan

- GIVEN a Gateway delete whose database cleanup fails (the server is unreachable,
  the existence query fails, or a `DROP` fails)
- WHEN the control plane returns the error for retry
- THEN it SHALL also record an `IncompleteFinalization` Warning Event in the
  control-plane namespace with resource kind `PostgreSQLDatabase` and resource
  name `gw_<gatewayID>`, on that first failure and not only after retries stop
- AND the Event SHALL name the reason without any credential or connection string
- AND because the retry queue is in-memory, that Event SHALL be the durable
  signal an operator uses if the controller restarts before a retry succeeds
  (recovery per the runbook in
  [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md))

#### Scenario: GTW-DEL-07.03 -- Vault-backed provider credentials are reclaimed by mount deletion

- GIVEN a Vault-backed Gateway whose runtime stored provider secrets under its per-tenant
  mount `openshell-gw/<namespace>/data/openshell/provider-credentials/*`
- WHEN the control plane tears the gateway down
- THEN it SHALL delete the gateway's per-tenant KV mount through the scoped provisioner
  identity, removing every entry in one operation without enumeration
- AND a failed mount deletion SHALL be a non-fatal signal that a later reconcile retries,
  not a fatal teardown error
- AND it SHALL NOT record a `VaultCredentialPath` orphan
- AND this SHALL hold even when the gateway was created with **no** `credential_driver`
  (stored NULL): it still resolves to vault by default, so it has a per-tenant mount to
  reclaim - the delete path keys off the resolved driver, not a non-null field
- AND if the namespace is instead reclaimed by the namespace garbage collector (orphaned past
  grace, its Gateway record already gone), the reaper SHALL also delete the per-tenant mount,
  best-effort, so no engine leaks on that path either

#### Scenario: GTW-DEL-07.04 -- Invalid stored identity does not silently orphan the client

- GIVEN a Gateway delete whose stored OIDC client identity is invalid or not
  owned by the gateway
- WHEN cleanup declines to call Keycloak for that identity
- THEN it SHALL continue namespace and database cleanup
- AND it SHALL record a durable, operator-visible signal of the unreclaimed
  client for operator recovery
- AND it SHALL NOT report the client reclaimed

### Requirement: GTW-DEL-08 -- Deletion Is Idempotent and Re-runnable

Every deletion step SHALL be idempotent: re-running the delete against
already-absent, already-terminating, or partially-cleaned state SHALL converge to
absence without error. Replaying the delete event any number of times SHALL
produce the same final state and SHALL NOT recreate, resurrect, or partially
recreate any owned resource.

#### Scenario: GTW-DEL-08.01 -- Repeated delete replays converge without error

- GIVEN a Gateway delete event delivered more than once
- WHEN the control plane processes each delivery
- THEN each SHALL reconcile the owned resources toward absence
- AND once all are absent, each subsequent delivery SHALL succeed as a no-op

#### Scenario: GTW-DEL-08.02 -- Already-terminating namespace is treated as success

- GIVEN a Gateway delete whose managed namespace is already terminating
- WHEN the control plane processes the delete
- THEN it SHALL treat the terminating namespace as success and SHALL NOT error

### Requirement: GTW-DEL-09 -- Platform Role Bindings Are Deleted With Their Gateway

The API server SHALL soft-delete every platform RoleBinding scoped to a Gateway
(any user, any role) in the same transaction that soft-deletes the Gateway row.
It SHALL emit one RoleBinding DELETED event per removed binding. A RoleBinding
SHALL NOT outlive its Gateway. A surviving binding is still delivered to the
control plane on every RoleBinding resync, and the control plane then looks up
the missing gateway on every pass.

#### Scenario: GTW-DEL-09.01 -- Gateway delete removes only that gateway's bindings

- GIVEN a Gateway with an owner binding and a viewer binding for two users
- AND a second Gateway with its own binding
- WHEN the first Gateway is deleted
- THEN both of its bindings SHALL be soft-deleted
- AND the second Gateway's binding SHALL remain

### Requirement: GTW-DEL-10 -- Finalization Completion Is Reported Through a Dedicated Finalization RPC

When the control plane has reclaimed every gateway-owned resource class for a
soft-deleted Gateway (GTW-DEL-01, GTW-DEL-06), it SHALL report finalization
complete to the API server by calling the dedicated gRPC method
`GatewayService/FinalizeGatewayDeletion(id)`. Finalization completion SHALL be
reported through this method and SHALL NOT be reported by re-calling
`DeleteGateway`; `DeleteGateway` requests the deletion and remains denied to the
control-plane identity (`security/rbac-enforcement.spec.md` SEC-RBAC-09,
`platform/managed-cluster-registration.spec.md` PLAT-CLUS-11).

`FinalizeGatewayDeletion` SHALL finalize the deletion of exactly the named
Gateway and SHALL do nothing else; it SHALL NOT be a general delete. The API
server SHALL resolve its behavior from the Gateway's state:

- For a **tombstone** (a soft-deleted Gateway), it SHALL perform finalization
  (the terminal removal that GTW-DEL-06 gates), and that finalization SHALL be
  idempotent: finalizing an already-finalized or already-removed Gateway SHALL
  succeed without error.
- For a **live** (not soft-deleted) Gateway, it SHALL refuse the call with
  `FAILED_PRECONDITION` and SHALL NOT remove or alter the Gateway, because a
  Gateway is finalized only after its deletion has been requested.
- For an **unknown** id (no Gateway, tombstone or live, with that id), it SHALL
  return `NOT_FOUND`.

These state-based results are the method's response to a caller that has already
passed authorization. Authorization is evaluated first and is narrower for the
control-plane identity: it is authorized to call `FinalizeGatewayDeletion` ONLY
for an own-cluster tombstone and is refused with `PERMISSION_DENIED` for a live
gateway, a foreign-cluster gateway, or an unknown id, resolved with a lookup that
includes soft-deleted rows (`security/rbac-enforcement.spec.md` SEC-RBAC-09,
`platform/managed-cluster-registration.spec.md` PLAT-CLUS-11). A control plane
therefore reaches the `FAILED_PRECONDITION` and `NOT_FOUND` results only on a path
not gated by that per-cluster-tombstone check (for example the bootstrap
service-account allowlist); the authorization refusal takes precedence over the
state-based result wherever both could apply.

Finalization completion SHALL be the authoritative signal that closes a Gateway's
`delete` change-convergence window within its budget
(`platform/service-level-indicators.spec.md` OBS-SLI-01), so a delete that
finalizes within ten minutes counts `within_10m` rather than being resolved only
by the later deadline sweep. Because more than one control-plane replica MAY
reconcile the same delete, the control plane SHALL treat a `NOT_FOUND` response
as success (another replica finalized first) and SHALL surface any other error as
a retryable warning rather than treating the delete as complete.

#### Scenario: GTW-DEL-10.01 -- Control plane signals finalization through the dedicated RPC

- GIVEN a soft-deleted Gateway whose every owned resource class has been reclaimed
- WHEN the control plane reports the teardown complete
- THEN it SHALL call `FinalizeGatewayDeletion` for that Gateway id
- AND it SHALL NOT re-call `DeleteGateway` as the finalization signal

#### Scenario: GTW-DEL-10.02 -- Finalizing a tombstone is idempotent

- GIVEN a tombstone Gateway
- WHEN `FinalizeGatewayDeletion` is called for its id, and then called again
- THEN the first call SHALL finalize the deletion
- AND the second call SHALL succeed without error and SHALL NOT fail the delete

#### Scenario: GTW-DEL-10.03 -- Finalizing a live gateway is refused

- GIVEN a live Gateway whose deletion has not been requested
- WHEN `FinalizeGatewayDeletion` is called for its id
- THEN the API server SHALL return `FAILED_PRECONDITION`
- AND the Gateway SHALL remain live and unaltered

#### Scenario: GTW-DEL-10.04 -- Finalizing an unknown id returns NOT_FOUND and is success for the caller

- GIVEN no Gateway exists with the requested id
- WHEN `FinalizeGatewayDeletion` is called for that id
- THEN the API server SHALL return `NOT_FOUND`
- AND the control plane SHALL treat `NOT_FOUND` as success because another replica may have finalized the delete first

### Requirement: GTW-DEL-11 -- Policy Rollout Entries Are Deleted With Their Gateway

The API server SHALL delete every platform gateway policy rollout entry of a
Gateway (one per policy, PLAT-DATA-35) in the same transaction that soft-deletes
the Gateway row. A rollout entry SHALL NOT outlive its Gateway, and a later status
write-back for that Gateway SHALL NOT create one (PLAT-PGP-22).

#### Scenario: GTW-DEL-11.01 -- Gateway delete removes only that gateway's rollout entries

- GIVEN a Gateway with rollout entries for two policies
- AND a second Gateway with a rollout entry for one of those policies
- WHEN the first Gateway is deleted
- THEN both of its rollout entries SHALL be deleted
- AND the second Gateway's rollout entry SHALL remain

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| Finalization is modeled on soft-delete + delete tombstone + reconcile-queue retry, not a Kubernetes finalizer | The Gateway's source of truth is Postgres, not a Kubernetes object, so there is no object to carry a finalizer or `deletionTimestamp`. Durability comes from the soft-deleted row, the delete event's resource snapshot, and the reconcile queue's indefinite bounded-backoff retry with anti-resurrection tombstones. |
| Enumeration is authoritative and independent of the namespace cascade | The namespace cascade cannot reach out-of-namespace resources, and it does not run at all when the namespace is shared, pre-existing, or already terminating. Enumerating every owned class explicitly prevents a leak whenever the cascade is absent or incomplete. |
| In-namespace sweep must cover every owned type | The label-based fallback sweep is the only cleanup when the cascade does not run. If it enumerates a fixed subset of types, a newly added owned type leaks silently. Requiring full coverage keeps the fallback honest as the resource set grows. |
| Required-inline vs recovery-path split | Some residue has a real recovery path (namespaces via periodic GC; Keycloak clients via attribute-keyed orphan reconciliation) and can be safely handed off; other residue (databases, service-account clients) has no sweep and must be retried inline until it succeeds. The split makes explicit which failures keep the delete retrying and which are legitimately deferred. Because the retry queue does not survive a controller restart, database cleanup additionally records a `PostgreSQLDatabase` orphan Event on its first failure so the leftover is never known only to a lost in-memory retry. |
| No-silent-orphan requires a durable signal, not just a log | Once the Postgres row is soft-deleted, a controller log line is the only trace of a leaked out-of-namespace resource with no recovery path, and it is easily lost. A durable Kubernetes Event in the control-plane namespace (mirroring the GC `GarbageCollected` Event) gives operators a queryable record without exposing secrets. |
| Unconfirmed reads defer rather than assume | Treating a failed read as "already cleaned" during an API outage would let a transient disconnection cause a real orphan. Deferring to a later retry is the only safe response, consistent with the namespace GC's abort-the-sweep-on-list-failure rule. |
| Delete events must not be silently dropped | Dropping a delete event for a cluster-scoped subscriber when enrichment fails shifts all recovery onto the namespace GC, which cannot reclaim Keycloak clients or databases. Surfacing the drop (and recording it when no recovery path covers it) preserves the no-silent-orphan guarantee. |
| Finalization uses a dedicated `FinalizeGatewayDeletion` RPC, not a `DeleteGateway` re-call | The control-plane identity is correctly denied `DeleteGateway`, so re-calling it as the finalization signal was refused with `PERMISSION_DENIED` and every delete had to wait for the deadline sweep, counting `late`. A narrow tombstone-only RPC (the pattern already used for `SetGatewayVersion`) lets the control plane report completion without granting it general delete, so a timely delete counts `within_10m`. |
