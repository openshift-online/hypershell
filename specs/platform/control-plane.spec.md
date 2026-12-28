# Control Plane

**Date:** 2026-08-03
**Status:** Active
**Related:** `managed-cluster-registration.spec.md` (registration API, watch-stream caller binding), `hub-grpc-tls.spec.md` (hub-side gRPC TLS Route and certificate, HYPERSHELL-333), `security/rbac-enforcement.spec.md` (`managed-cluster-registrar`), `gateway-access-management.spec.md` (GTW-ACC-02 Keycloak Role Bridge union reconciliation), `watch-stream-heartbeats.spec.md` (CTRL-WHB, server heartbeats on watch streams)

## Overview

The HyperShell control plane is a Go service that watches the API server via gRPC streaming RPCs and reconciles the desired state (Gateway and related resources in the database) into actual Kubernetes resources on the cluster it runs in. It follows the informer-reconciler pattern without depending on controller-runtime.

Every control plane is a registered spoke of exactly one hub. There is one control plane per managed cluster, it runs inside that cluster, and it reconciles only the gateways assigned to its own `cluster_id`. The control plane co-located with the hub API server is not special: it registers, filters, and dials the hub exactly like a control plane on a remote cluster.

The reconcilers specified here refine the control-plane reconciliation contract ([`../standards/control-plane/reconciliation-contract.spec.md`](../standards/control-plane/reconciliation-contract.spec.md), STD-RCON-01 through STD-RCON-11, with the STD-RCON-12 exception mechanism and the STD-RCON-13 review rule), which is the single normative behavior contract for every reconciler. This spec refines that contract and does not weaken it; the recorded exceptions are the `RepositoryReconciler` import loop (CTRL-CORE-06) and the leader election of the PlatformServiceAccount identity reconciler (`platform-service-accounts.spec.md`, PLAT-PSA-29), noted in the contract under STD-RCON-12.

## Architecture

```
API Server (PostgreSQL)                      -- hub
  │  gRPC watch streams per Kind, filtered by cluster_id
  ▼
Control Plane (Watcher + Reconciler)         -- one per managed cluster
  │  reconciles into K8s resources with in-cluster credentials
  ▼
Managed Cluster (Gateway pods, Services, Configs)
```

## Components

### Watcher

The Watcher establishes gRPC streaming connections to the API server for each resource Kind (Gateways, ManagedClusters, RoleBindings, AgentRuntimes, and Repositories). On each event (create, update, delete), it dispatches to the Reconciler. Heartbeat frames on a stream reset that stream's idle watchdog and are not dispatched ([`watch-stream-heartbeats.spec.md`](./watch-stream-heartbeats.spec.md), CTRL-WHB-07). Gateway events are dispatched through a per-gateway reconcile queue drained by a bounded worker pool: work for a single gateway is serialized while distinct gateways reconcile concurrently up to a configurable cap. The pool size and its configuration are defined in [`gateway-reconcile-concurrency.spec.md`](./gateway-reconcile-concurrency.spec.md). AgentRuntime events are dispatched to the AgentRuntime reconciler (see "Requirement: AgentRuntime Reconciliation" below). Repository events are dispatched to the `RepositoryReconciler` so a created or changed `Repository` is imported in real time, instead of waiting for the next periodic drift pass (see "Requirement: Declarative `.hypershell` Import Reconciliation" below).

### Reconciler

The Reconciler receives resource events from the Watcher and converges the Kubernetes state on its cluster to match. Key responsibilities:

- Deploy/update Gateway workloads on this cluster
- Provision per-gateway PostgreSQL databases and roles on the platform's gateway database server, using the admin credential Secret mounted into the controller
- Configure TLS certificates via cert-manager
- Create GRPCRoute and BackendTLSPolicy for external gateway exposure
- Inject OIDC authentication configuration into gateway deployments
- Provision and reconcile OpenShellGatewayServiceAccount identities in Keycloak through an internal in-cluster gRPC service
- On the hub cluster, as the Lease leader only, converge one Kubernetes ServiceAccount and one Keycloak client for each imported PlatformServiceAccount, collect orphans, and report the `IdentityReady` condition through `PlatformServiceAccountIdentityService` (`platform-service-accounts.spec.md`, PLAT-PSA-29)
- Reconcile AgentRuntime resources into cluster scheduling resources and gateway-side workspace objects (see "AgentRuntime Reconciliation" below)
- Run the `RepositoryReconciler` (the declarative `.hypershell` import reconciler): for each `Repository` whose `import_allowed` is `true` (`data-model.spec.md` PLAT-DATA-38), read only the subtree that its `import_source` selects (`data-model.spec.md` PLAT-DATA-44) through the GitHub API (no git clone), render that subtree in memory with the shared kustomize library, and reconcile (create/update/prune) the rendered `Repository`-owned ext resources into the API over the gRPC write path (see "Declarative `.hypershell` Import Reconciliation" below)
- Update resource status back to the API server

#### Gateway Provisioning Specifications

Gateway reconciliation is defined in detail across dedicated sub-specs:

| Sub-Spec | Scope |
|---|---|
| [`openshell-gateway.spec.md`](./openshell-gateway.spec.md) | Core provisioning: GatewayReconciler, manifest templating, deployment resources, RBAC, OpenShift adjustments |
| [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md) | Per-gateway PostgreSQL provisioning from the mounted admin credential Secret (admin TLS `verify-full`, gateway `require`), credential security, cleanup |
| [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) | TLS certificate management via cert-manager, SAN management, cert rotation |
| [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) | External connectivity: Gateway API (GRPCRoute + BackendTLSPolicy) |
| [`openshell-gateway-oidc.spec.md`](./openshell-gateway-oidc.spec.md) | OIDC authentication, role validation, gateway.toml injection |
| [`openshell-gateway-health.spec.md`](./openshell-gateway-health.spec.md) | Phase lifecycle, workload-readiness gating, continuous health reconciliation |

### Config

Holds connection configuration for the API server (REST URL for registration, gRPC address for watch streams), the control plane's own cluster name and OIDC client credentials, Kubernetes client initialization, and the internal service-account provisioner. The provisioner listens on an in-cluster gRPC port that a NetworkPolicy restricts to the API server pod. The API server does not receive Keycloak administrator credentials. On the hub cluster, `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE`, `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL`, and `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER` configure the identity reconciler of imported PlatformServiceAccounts (`platform-service-accounts.spec.md`, PLAT-PSA-29). When the namespace setting is unset, that reconciler does not run. `HYPERSHELL_GRPC_SERVER_ADDR` selects the gRPC transport credentials (plaintext vs. TLS) as described in "Requirement: gRPC Transport Security" below.

## Requirements

### Requirement: CTRL-CORE-01 -- Mandatory Cluster Identity

Every control plane SHALL have a cluster identity, resolved at startup by calling
`POST /api/hypershell/v1/managed_clusters/registration` with its OIDC
`client_credentials` token. There is no unidentified or unfiltered mode of operation:
the control plane co-located with the hub API server registers exactly like a
control plane on a remote cluster.

`HYPERSHELL_MANAGED_CLUSTER_NAME` (unique per control plane, set in gitops) and the
OIDC client credentials (`OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`) are
required configuration. When either is missing the control plane SHALL log a fatal
error naming the missing variable and exit non-zero before opening any Kubernetes or
gRPC connection. The control plane SHALL NOT read a cluster id from configuration.

Each control plane SHALL use its own OIDC client, so that its JWT `sub` claim is
unique across the fleet; the registration upsert key and the watch-stream caller
binding (`managed-cluster-registration.spec.md`) both depend on that uniqueness.

The registration endpoint is idempotent; the returned `cluster_id` is stable across
restarts. The control plane SHALL use this `cluster_id` as the cluster filter for
every gateway-scoped operation for the lifetime of the process: the `WatchGateways`
stream, the initial `ListGateways` seed, the health reconciler, the sandbox-count
reconciler, the orphaned-namespace garbage collector
(`openshell-gateway-namespace-gc.spec.md`), and the RoleBinding-to-Keycloak role sync.
None of these SHALL ever run without the filter. The control plane SHALL open the
`WatchRoleBindings` stream, and SHALL call `ListRoleBindings`, with its `cluster_id`;
the api-server delivers only bindings whose gateway is assigned to that cluster, and
no global bindings (`managed-cluster-registration.spec.md`, "Watch Stream Caller
Binding"). As defense in depth, the control plane SHALL additionally resolve each
binding's gateway and verify it is assigned to its own `cluster_id` before touching
Keycloak, since only that control plane owns the gateway's Keycloak client.

After startup, the control plane SHALL call `/registration` on a regular interval
(default: 60 seconds) to update `last_seen_at` on the hub. These subsequent calls are
no-ops for registration data and return the same `cluster_id`. See
`managed-cluster-registration.spec.md` for full registration semantics.

#### Scenario: CTRL-CORE-01.01 -- Successful startup registration

- GIVEN the control plane's OIDC client has `managed-cluster-registrar` in Keycloak
- AND `HYPERSHELL_MANAGED_CLUSTER_NAME` is set
- WHEN the control plane starts
- THEN it calls `POST /managed_clusters/registration` before opening `WatchGateways`
- AND uses the returned `cluster_id` to filter the watch stream, the seed list, and every reconciler to this cluster's gateways

#### Scenario: CTRL-CORE-01.02 -- Missing cluster name refuses to start

- GIVEN `HYPERSHELL_MANAGED_CLUSTER_NAME` is unset
- WHEN the control plane starts
- THEN it SHALL log a fatal error naming `HYPERSHELL_MANAGED_CLUSTER_NAME` and exit non-zero
- AND it SHALL NOT open any watch stream

#### Scenario: CTRL-CORE-01.03 -- Missing OIDC credentials refuse to start

- GIVEN `HYPERSHELL_MANAGED_CLUSTER_NAME` is set
- AND `OIDC_ISSUER` or `OIDC_CLIENT_SECRET` is unset
- WHEN the control plane starts
- THEN it SHALL log a fatal error naming the missing variable and exit non-zero
- AND it SHALL NOT open any watch stream

#### Scenario: CTRL-CORE-01.04 -- Transient failure retried with backoff

- GIVEN the API server is temporarily unreachable at startup
- WHEN the control plane attempts to register
- THEN it SHALL retry with exponential backoff
- AND it SHALL NOT open `WatchGateways` until registration succeeds

#### Scenario: CTRL-CORE-01.05 -- 403 exits immediately

- GIVEN the API server returns 403 (managed-cluster-registrar not assigned in Keycloak)
- WHEN the control plane attempts to start
- THEN it SHALL NOT retry and SHALL NOT open `WatchGateways`
- AND it SHALL log a clear error identifying the missing role and exit

#### Scenario: CTRL-CORE-01.06 -- 409 exits immediately

- GIVEN the API server returns 409 (the name is taken by a record this OIDC subject does not own, or this subject is registered under another name)
- WHEN the control plane attempts to start
- THEN it SHALL NOT retry and SHALL NOT open `WatchGateways`
- AND it SHALL log a clear error quoting the API's conflict message and exit

#### Scenario: CTRL-CORE-01.07 -- RoleBinding for another cluster's gateway is ignored

- GIVEN control planes registered as `cluster_id: X` and `cluster_id: Y`
- AND a gateway assigned to `Y`
- WHEN a RoleBinding for that gateway is created
- THEN only the control plane registered as `Y` SHALL assign the Keycloak client roles
- AND the api-server SHALL NOT deliver the event on the `WatchRoleBindings` stream of the control plane registered as `X`
- AND should such an event reach `X` anyway, `X` SHALL skip it without error

#### Scenario: CTRL-CORE-01.08 -- Re-registration after restart returns same cluster_id

- GIVEN a control plane that previously registered and received `cluster_id: X`
- WHEN it restarts and calls `/registration` again
- THEN the response is 200 with the same `cluster_id: X`
- AND `last_seen_at` is updated on the `ManagedCluster` record

### Requirement: CTRL-CORE-02 -- gRPC Watch Streams

The control plane SHALL connect to the API server via gRPC watch streams for each resource Kind. Every RPC, including the long-lived watch streams, SHALL carry the control plane's OIDC bearer token as per-RPC credentials; the API server does not exempt watch streams from authentication (`hub-grpc-tls.spec.md`, "Requirement: Authenticated Watch Streams Before Exposure"). On connection failure, it SHALL reconnect with exponential backoff.

#### Scenario: CTRL-CORE-02.01 -- Watch Reconnection
- GIVEN the API server becomes unreachable
- WHEN the gRPC stream disconnects
- THEN the watcher SHALL retry with exponential backoff
- AND resume processing from the last known state

#### Scenario: CTRL-CORE-02.02 -- Watch is opened with the control plane's own cluster filter
- GIVEN a control plane registered as `cluster_id: X`
- WHEN it opens `WatchGateways`
- THEN the request SHALL carry `cluster_id: X` and the control plane's bearer token
- AND events for gateways assigned to other clusters SHALL NOT be delivered

#### Scenario: CTRL-CORE-02.03 -- Startup seeds gateways created while the control plane was down
- GIVEN a control plane registered as `cluster_id: X` that was not running
- AND gateways assigned to `cluster_id: X` were created while it was down
- WHEN the control plane starts and opens `WatchGateways`
- THEN after the watch subscription is live (the stream header has arrived), it SHALL list the gateways of `cluster_id: X` and queue each one for reconciliation
- AND it SHALL NOT wait for a watch event before it queues them, because the watch stream does not replay existing gateways
- AND the list SHALL NOT return gateways assigned to other clusters
- Verification: `components/api-server/plugins/gateways/grpc_integration_test.go` covers the API contract: on each fresh connection, a control-plane caller that opens a filtered `WatchGateways` and then calls `ListGateways` receives every pre-existing gateway of its cluster and none of another cluster. A unit test in `components/control-plane/internal/watcher/` covers the startup wiring: it runs the real `WatchGateways` entry point against an in-memory fake server that never sends a watch event, and asserts that the pre-existing gateway reaches the reconcile queue handler.

### Requirement: CTRL-CORE-03 -- AgentRuntime Watch Stream

The control plane SHALL watch `AgentRuntime` resources over a `WatchAgentRuntimes`
gRPC stream, scoped to its own registered `cluster_id`, and SHALL seed that stream
from an initial `ListAgentRuntimes` call on every (re)connect. The stream SHALL
reuse the same reconnect-with-backoff, HTTP/2 keepalive, idle watchdog, and
seed-on-reconnect machinery as the existing watch streams ("gRPC Watch Streams",
"Watch Stream Liveness"). Every RPC SHALL carry the control plane's OIDC bearer
token as per-RPC credentials, like every other watch stream.

An `AgentRuntime` MAY omit `cluster_id`, in which case its scheduling cluster is
derived from its referenced `Gateway`'s capability-label placement (see
[`data-model.spec.md`](./data-model.spec.md), "AgentRuntime as a Top-Level
Resource"). The API server SHALL resolve this derived placement server-side and
SHALL deliver on each control plane's stream only the `AgentRuntime` records whose
effective cluster matches that control plane's `cluster_id`, exactly as it binds
the `WatchGateways` and `WatchRoleBindings` streams to the caller's cluster
(`managed-cluster-registration.spec.md`, "Watch Stream Caller Binding"). As
defense in depth, the control plane SHALL re-resolve each delivered
`AgentRuntime`'s effective cluster and SHALL skip, without error, any record that
does not resolve to its own `cluster_id`.

#### Scenario: CTRL-CORE-03.01 -- AgentRuntime watch is opened with the control plane's own cluster filter

- GIVEN a control plane registered as `cluster_id: X`
- WHEN it opens `WatchAgentRuntimes`
- THEN the request SHALL carry `cluster_id: X` and the control plane's bearer token
- AND `AgentRuntime` records whose effective cluster is not `X` SHALL NOT be delivered

#### Scenario: CTRL-CORE-03.02 -- Derived placement routes an AgentRuntime to the Gateway's cluster

- GIVEN an `AgentRuntime` with no `cluster_id` whose referenced `Gateway` is placed on `cluster_id: Y`
- WHEN control planes registered as `X` and `Y` each open `WatchAgentRuntimes`
- THEN only the control plane registered as `Y` SHALL receive the `AgentRuntime` event
- AND should the event reach `X` anyway, `X` SHALL skip it without error

#### Scenario: CTRL-CORE-03.03 -- Seed on reconnect recovers missed AgentRuntime state

- GIVEN a `WatchAgentRuntimes` stream that went silent and was torn down by the idle watchdog
- WHEN the control plane reconnects the stream
- THEN it SHALL re-run `ListAgentRuntimes` scoped to its `cluster_id` before resuming the stream
- AND any `AgentRuntime` create or update missed during the silence SHALL be reconciled

### Requirement: CTRL-CORE-04 -- AgentRuntime Reconciliation

The control plane SHALL reconcile each `AgentRuntime` delivered on its watch stream
into the cluster scheduling resources and gateway-side workspace objects defined by
[`data-model.spec.md`](./data-model.spec.md) ("AgentRuntime Cluster Resource
Provisioning", "Gateway-Side Provisioning", "WorkspaceMembership", and "AgentRuntime
Status Lifecycle"). Reconciliation SHALL converge, not create-and-skip: re-running
against unchanged desired state SHALL be idempotent and SHALL update mutable fields
in place. The control plane realizes the gateway-side objects by consuming OpenShell's
**existing** provisioning API (the operations the `openshell` CLI drives for workspaces,
memberships, providers, provider refresh, and the inference route), NOT a bespoke
gateway gRPC contract OpenShell must implement; the realization operations, their
admin session, enforcement, retry, and cascade deletion are specified in
[`agent-workspace-gateway-api.spec.md`](./agent-workspace-gateway-api.spec.md), and the
1:1 Extension-kind to OpenShell-kind map in
[`extension-api-openshell-api-mapping.spec.md`](./extension-api-openshell-api-mapping.spec.md).
The `ProviderRealizer` seam is the client of OpenShell's existing API.

On reconcile the control plane SHALL, using its in-cluster credentials, create or
update on the target cluster the `AgentRuntime`'s `Namespace`, `ServiceAccount`
(with `automountServiceAccountToken: false`), default-deny-ingress `NetworkPolicy`,
the coordinator `gateway-identity` wiring (the OIDC identity the coordinator uses to
authenticate to its gateway, from the `gateway-identity` `SecretSource` material read
cluster-local), and the coordinator `CronJob`. The control plane SHALL read each
referenced `SecretSource`'s durable material from the configured secret store through
its read-only `pkg/secretstore` client; for provider material it SHALL NOT render the
credential as a raw Kubernetes `Secret`, SHALL NOT create an `ExternalSecret`, and
SHALL NOT rely on External Secrets Operator. It SHALL then realize the gateway-side
`AgentWorkspace`, `WorkspaceMembership`, `ProviderBinding`, and `InferenceRoute`
objects through OpenShell's existing provisioning API (the operations the `openshell`
CLI drives), reusing the same idempotent admin-connection discipline it uses for
gateway database provisioning, and SHALL realize each `ProviderBinding` as an OpenShell
**provider** on the agent's gateway/workspace from the binding's `provider_spec_id`,
its `refresh_strategy`, and the material read cluster-local. Rotation of the realized
credential is owned by OpenShell for its native strategies (`google-service-account-jwt`,
`oauth2-refresh-token`, `oauth2-client-credentials`, `aws-sts-assume-role`,
`static-token`) and by a bounded control-plane GitHub rotator for the
`app-installation-token` (GitHub App) strategy, which the installed OpenShell CLI does not
refresh (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md));
for OpenShell-refreshed strategies the control plane SHALL NOT mint, refresh, or rotate the
usable credential, and in all cases it SHALL NOT place or rotate a raw `Secret`.

The control plane SHALL drive `AgentRuntime.status` through
`Pending -> Provisioning -> Running -> Degraded -> Terminating` as the data-model
status lifecycle defines, and SHALL write the status back to the API server. When a
`SecretSource` material cannot be read from the store, or gateway-side provisioning
(including provider realization) fails, the control plane SHALL set `status`
to `Degraded` and SHALL surface the failing `SecretSource` name or the gateway-side
error in the status message.

A reference-only `SecretSource` whose material has not yet been uploaded to the assigned
cluster's local store is a benign waiting state, NOT a failure (the late-binding model
in [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)). When
the store is reachable and reports the material missing, the control plane SHALL set a
durable, observable `SecretPending` condition on the `AgentRuntime`, SHALL NOT create
the dependent OpenShell provider(s) and SHALL NOT configure a provider with empty or
partial material, SHALL NOT mark the workspace `Ready` (the runtime holds at
`Provisioning`, not `Running` or `Degraded`), SHALL NOT crash-loop, and SHALL retry
idempotently on its reconcile cadence, converging the moment the material appears with
no manual trigger. The `SecretPending` condition SHALL name the resolved `ManagedCluster`
and the exact store mount and path to upload the material to, phrased as an actionable
instruction rather than a bare error. Once the material appears the control plane
realizes the provider and updates it in place on subsequent reconciles; keeping the
usable credential current (rotation) is owned by OpenShell for its native strategies and
by the bounded control-plane GitHub rotator for GitHub App credentials (see
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md), "Rotation
Ownership by Refresh Strategy"). A store that is unreachable or errors SHALL still degrade
the `AgentRuntime` as above.

On `AgentRuntime` deletion the control plane SHALL delete the cluster resources it
created (`Namespace`, `ServiceAccount`, `NetworkPolicy`, the coordinator
`gateway-identity` wiring, and the `CronJob`) and SHALL delete the gateway-side
`AgentWorkspace`, its OpenShell providers, and its sub-resources through OpenShell's
existing provisioning API.

The realization seam SHALL be **live**: the `ProviderRealizer` is constructed as a
client of OpenShell's existing provisioning API
([`agent-workspace-gateway-api.spec.md`](./agent-workspace-gateway-api.spec.md)), and the reconciler SHALL drive it on
every reconcile rather than hold a transitional behavior. The reconcile SHALL run the
realization sequence in this order, reading its inputs from the embedded reconcile payload
([`data-model.spec.md`](./data-model.spec.md), "AgentRuntime Reconcile Payload
Completeness") and realizing each step through the OpenShell operation the `openshell` CLI
drives (see [`extension-api-openshell-api-mapping.spec.md`](./extension-api-openshell-api-mapping.spec.md)):

1. Ensure the workspace (OpenShell `workspace create`) for the owning `agent_runtime_id`
   and resolved workspace name.
2. Reconcile memberships (OpenShell `workspace member add` / `member remove`) declaratively
   over the full set, so an admin membership exists before any refresh-bearing provider is
   realized.
3. Ensure each provider (OpenShell `provider create` / `update` plus `provider refresh
   configure`) the runtime realizes, from its `refresh_strategy` and the durable material
   read cluster-local, honoring the `SecretPending` gate when material is absent. The target
   end state is one provider per `ProviderBinding` keyed by the binding's `secret_source_id`;
   the current activation step realizes one provider per resolved provider `SecretSource`
   keyed by its `purpose`, because the embedded payload does not yet carry the `SecretSource`
   id needed to join material to its binding. Carrying that id and realizing strictly per
   `ProviderBinding` (with its `provider_spec_id`) is a tracked follow-up.
4. Ensure the single declared inference route (OpenShell `inference set`).

On `AgentRuntime` deletion the reconcile SHALL delete the OpenShell workspace (OpenShell
`workspace delete`), cascading its memberships, its realized providers, and its inference
route; shared `ProviderSpec`s SHALL be preserved. The ordering, idempotency, enforcement,
retry, and cascade semantics of these operations are owned by
[`agent-workspace-gateway-api.spec.md`](./agent-workspace-gateway-api.spec.md).

At this activation the transitional raw-`Secret` placement of **provider material**
SHALL be retired: the control plane SHALL NOT place a raw credential `Secret` for any
provider-material `SecretSource`, and the reconcile prune path SHALL REMOVE any
previously-placed raw provider-material `Secret` left by the transitional behavior, so
no straggler credential `Secret` remains on the cluster after cutover. The retirement
SHALL be **realize-before-prune**: the reconcile SHALL realize the provider through the
gateway contract FIRST and prune the previously-placed raw provider-material `Secret`
only AFTER realization succeeds, so the cutover never leaves a window in which neither a
realized provider nor its raw `Secret` is present. When provider material is not yet
present and the runtime holds under `SecretPending` (see below and
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md), "SecretPending
Condition Gates Provider Creation"), the reconcile SHALL NOT prune the previously-placed
raw `Secret` for that provider, so a partially-uploaded fleet keeps its working credential
until its replacement provider is realized. The coordinator `gateway-identity` carve-out
SHALL remain unchanged: the `gateway-identity` material is still read cluster-local and
wired as coordinator environment (it is NOT a provider and is NOT a rendered provider
credential), and the prune SHALL NOT remove it
([`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md),
"Credentials Realized as OpenShell Providers, Not Rendered Secrets").

#### Scenario: CTRL-CORE-04.01 -- Realizer drives the gateway sequence in order

- GIVEN an `AgentRuntime` whose embedded payload carries a workspace name, memberships, one `ProviderBinding` with a non-empty `refresh_strategy`, and an `InferenceRoute`, with the referenced material present cluster-local
- WHEN the control plane reconciles it
- THEN it SHALL ensure the workspace, then reconcile memberships, then ensure each provider, then ensure the inference route, through the live `ProviderRealizer` calling OpenShell's existing API
- AND it SHALL render no raw credential `Secret` for the provider material
- AND re-running the reconcile against unchanged state SHALL make no change

#### Scenario: CTRL-CORE-04.02 -- Cutover prunes previously-placed provider-material Secrets, keeps gateway-identity

- GIVEN an `AgentRuntime` previously reconciled by the transitional behavior that left a raw provider-material `Secret` on the cluster
- WHEN the control plane reconciles it with the realizer live
- THEN it SHALL realize the provider through OpenShell's existing API and SHALL remove the straggler raw provider-material `Secret`
- AND it SHALL leave the coordinator `gateway-identity` wiring in place

#### Scenario: CTRL-CORE-04.03 -- SecretPending holds the prune so the working credential is kept

- GIVEN an `AgentRuntime` previously reconciled by the transitional behavior whose raw provider-material `Secret` is still in place, and whose provider material is not yet present in the assigned cluster's reachable store
- WHEN the control plane reconciles it with the realizer live
- THEN it SHALL hold under `SecretPending` without realizing the provider
- AND it SHALL NOT prune the previously-placed raw provider-material `Secret`, so the agent keeps a working credential until the provider is realized

#### Scenario: CTRL-CORE-04.04 -- AgentRuntime deletion cascades the gateway workspace

- GIVEN an `AgentRuntime` with a provisioned workspace, memberships, a realized provider, and an inference route
- WHEN a delete event arrives on the watch stream
- THEN the control plane SHALL delete the OpenShell workspace through OpenShell's existing API, cascading the memberships, provider, and inference route on the gateway
- AND it SHALL NOT delete any shared `ProviderSpec`

#### Scenario: CTRL-CORE-04.05 -- New AgentRuntime is provisioned end to end

- GIVEN a new `AgentRuntime` with status `Pending` whose effective cluster is this control plane's `cluster_id`
- WHEN the control plane reconciles it
- THEN it SHALL read each `SecretSource`'s material cluster-local and create the `Namespace`, `ServiceAccount`, `NetworkPolicy`, the coordinator `gateway-identity` wiring, and `CronJob` on this cluster, rendering no raw credential `Secret`
- AND it SHALL transition the `AgentRuntime` status to `Provisioning`
- AND after it has provisioned the gateway-side `AgentWorkspace` and realized its OpenShell providers from the material, it SHALL transition the status to `Running`

#### Scenario: CTRL-CORE-04.06 -- AgentRuntime change re-applies affected resources

- GIVEN an `AgentRuntime` with status `Running`
- WHEN its `cron` field changes
- THEN the control plane SHALL update the coordinator `CronJob` on the target cluster
- AND reconciliation SHALL remain idempotent for the unchanged resources

#### Scenario: CTRL-CORE-04.07 -- Pending SecretSource material holds, converges when uploaded

- GIVEN an `AgentRuntime` whose reference-only `SecretSource` material has not yet been uploaded to the assigned cluster's reachable local store
- WHEN the control plane reconciles the `AgentRuntime`
- THEN it SHALL set a `SecretPending` condition naming the resolved `ManagedCluster` and the exact store mount and path to upload to
- AND it SHALL NOT create the dependent OpenShell provider, SHALL NOT mark the workspace `Ready`, and SHALL NOT set `Degraded`
- AND after the material is uploaded, the next reconcile SHALL realize the provider, clear `SecretPending`, and converge the `AgentRuntime` to `Running` with no manual trigger

#### Scenario: CTRL-CORE-04.08 -- SecretSource read failure degrades the AgentRuntime

- GIVEN an `AgentRuntime` with status `Running`
- WHEN one of its `SecretSource` materials cannot be read from the store, or provider realization fails on the gateway
- THEN the control plane SHALL set the `AgentRuntime` status to `Degraded`
- AND the status message SHALL identify the failing `SecretSource` by name

#### Scenario: CTRL-CORE-04.09 -- AgentRuntime deletion removes cluster and gateway-side resources

- GIVEN an `AgentRuntime` with status `Running`
- WHEN a delete event arrives on the watch stream
- THEN the control plane SHALL delete the `Namespace`, `ServiceAccount`, `NetworkPolicy`, the coordinator `gateway-identity` wiring, and `CronJob` from the cluster
- AND it SHALL delete the gateway-side `AgentWorkspace`, its OpenShell providers, and its sub-resources through OpenShell's existing provisioning API

### Requirement: CTRL-CORE-05 -- Secret Store and Import Reconciler Enablement

The declarative import and `SecretSource` material resolution SHALL be enabled through
configuration, not code (separate configuration from code). The control plane SHALL
run the `RepositoryReconciler` import loop ONLY when `HYPERSHELL_REPOSITORY_IMPORT_ENABLED`
is `true`; when it is unset or `false` the control plane SHALL log that the import
reconciler is disabled and SHALL NOT run the loop.

The control plane SHALL configure its read-only `pkg/secretstore` client from the
`HYPERSHELL_SECRET_STORE_*` environment, following the two resolution paths defined in
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md) ("Two
Material Resolution Paths"), NOT a single shared global store:

- For an `AgentRuntime` `SecretSource` material (distributed path), each control plane's
  read client SHALL point at its OWN cluster-local Vault, so the material it reads to
  configure providers was uploaded directly into that cluster's Vault by the per-cluster
  writer and never transited the hub.
- For the `Repository` `secret_source_id` import credential (hub-side path), the hub
  control plane SHALL read the hub-reachable store that the api-server write client
  populates; for a GitHub `Repository` the stored material is the App PEM, from which
  the `RepositoryReconciler` mints the short-lived installation token.
- The api-server write client and a control plane's read client MAY share one
  `HYPERSHELL_SECRET_STORE_BACKEND` and address ONLY when they are co-located (the same
  cluster's store, for example `hyp0`). In the general multi-cluster fleet the
  `AgentRuntime` `SecretSource` material SHALL NOT be resolvable through a single store
  that the hub api-server writes and every spoke reads.

The secret-store Vault client SHALL reach the per-cluster Vault as that cluster serves
it (private-CA trust and the cluster's auth method, Kubernetes auth where the cluster
Vault uses it), under a policy scoped to the agent-secret path, as defined in
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)
("Agent-Secret Vault Client Capabilities"). When the secret store is unset the control
plane SHALL fail provider realization loudly rather than configure a provider with empty
material.

#### Scenario: CTRL-CORE-05.01 -- Import loop runs only when enabled

- GIVEN a control plane with `HYPERSHELL_REPOSITORY_IMPORT_ENABLED=false`
- WHEN the control plane starts
- THEN it SHALL log that the import reconciler is disabled and SHALL NOT run the import loop
- WHEN instead `HYPERSHELL_REPOSITORY_IMPORT_ENABLED=true` and the secret store is wired
- THEN it SHALL run the import reconcile loop and SHALL resolve the `Repository` `secret_source_id` import credential material through its read-only `pkg/secretstore` client, minting the installation token from the App PEM

#### Scenario: CTRL-CORE-05.02 -- AgentRuntime material is read from the control plane's own cluster-local store

- GIVEN a spoke control plane not co-located with the hub api-server
- WHEN it realizes providers for an `AgentRuntime` from its `SecretSource` material
- THEN its read client SHALL read the material from its own cluster-local Vault
- AND the material SHALL NOT be resolved through a store the hub api-server writes

#### Scenario: CTRL-CORE-05.03 -- Client reaches a privately-signed cluster Vault with Kubernetes auth

- GIVEN a per-cluster Vault served with a private CA and configured for Kubernetes auth
- WHEN the control plane reads `SecretSource` material from it
- THEN the `pkg/secretstore` client SHALL trust the configured private-CA bundle and authenticate through the Vault Kubernetes auth mount
- AND it SHALL read only under the `secret/data/hypershell/secret-sources/*`-scoped policy

### Requirement: CTRL-CORE-06 -- Declarative `.hypershell` Import Reconciliation

The control plane SHALL host a reconciler named the `RepositoryReconciler` that
reconciles the `Repository` Kind by performing the declarative `.hypershell` import
process defined in [`data-model.spec.md`](./data-model.spec.md) ("Declarative
`.hypershell` Import"). This is the system's SINGLE git-to-API sync component: it is
the same component referred to as the declarative `.hypershell` import reconciler
elsewhere, and there is no separate "PlatformReconciler" or second GitOps sync
engine. The `RepositoryReconciler` does not exist in the code yet; it is desired
state to be built. The import SHALL NOT be hosted by the API server: the API server
has no read access to the secret store and reads no repository content (it reads
only the public repository metadata of `data-model.spec.md` PLAT-DATA-37), whereas the
control plane holds read-only access to the secret store (through its
`pkg/secretstore` client) and the platform GitHub credential that raises the forge
rate limit when it reads the `.hypershell` root over the GitHub API.

The `RepositoryReconciler`'s job is bounded to the import: it reads the declared
subtree, renders it, and upserts the ext resources it finds - the canonical set of
importable Kinds defined in [`data-model.spec.md`](./data-model.spec.md)
("Declarative `.hypershell` Import"), which includes `Gateway` - into the API. It
does NOT provision any of those resources cluster-side. Each imported Kind is subsequently reconciled into the
cluster by ITS OWN per-Kind reconciler - for example the `GatewayReconciler`
reconciles `Gateway` resources into Kubernetes and the `AgentRuntimeReconciler`
reconciles `AgentRuntime` resources into cluster scheduling and gateway-side
objects. This division of labor is the established control-plane pattern: the
`RepositoryReconciler` turns git into API desired state, and the per-Kind
reconcilers turn API desired state into cluster state.

The `RepositoryReconciler` SHALL be driven in two complementary ways, and it SHALL
be idempotent so repeated runs over unchanged repository state are side-effect free:

- **Event-driven (primary).** The control plane SHALL open a `WatchRepositories`
  gRPC stream (the RPC already exists on `RepositoryService`) and SHALL reconcile a
  `Repository` as soon as a create or update event for it arrives, instead of waiting
  for the next periodic pass. This stream SHALL reuse the same reconnect-with-backoff,
  HTTP/2 keepalive, idle-watchdog, and seed-on-reconnect machinery as the other
  watch streams ("gRPC Watch Streams", "Watch Stream Liveness"), and every RPC SHALL
  carry the control plane's OIDC bearer token as per-RPC credentials. The reconciler
  SHALL handle each event as follows:
  - A create event, and an update event that changes `verification_requested_at`
    ([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-43), SHALL cause a
    verification pass ("Verification reads" below) without the conditional fetch,
    followed by the import when the gate allows it.
  - An update event that changes `secret_source_id`, the only field that selects or
    reaches the content and can change after create (PLAT-DATA-10, "Writable after
    create"), SHALL force a full read, skipping the conditional fetch.
  - An update event that changes no field other than `status` and the verification
    fields of PLAT-DATA-38 (other than `verification_requested_at`), and that changes
    more than the check fields of the next item, SHALL NOT force a
    full read and SHALL NOT cause a verification read. The reconciler SHALL import
    for it only when `import_allowed` is `true`, with the conditional fetch: for the
    `import_source` `verified_commit` only at the `verified_commit_sha` of the
    `Repository`, so that it never imports a commit that no report verified, and for
    `legacy` at the head of `default_branch` (PLAT-DATA-44, "Import source"). The import writes `status` itself
    (PLAT-PSA-27), and the API server writes the verification fields from the
    reconciler's own reports (PLAT-DATA-40), so
    these events do not repeat the reads of the pass that caused them. A `status`
    event therefore gets a full read only when the conditional fetch asks for one, for
    example after a pass that ended with a report (PLAT-PSA-27, "Re-evaluation").
  - An update event that changes no field other than `last_checked_at`,
    `last_check_reason`, `last_check_message`, and `verification_request_answered_at`
    ([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-38) SHALL cause no forge
    read and no import. The API server writes these fields from the reconciler's own
    reports, so each report would otherwise cause one more forge read.
  - When the reconciler has no record of the earlier field values of the
    `Repository`, for example after a restart, it SHALL treat the event as a create
    event.
- **Periodic drift re-check (secondary).** The control plane SHALL additionally run
  a SLOW periodic pass that enumerates every registered `Repository` and reconciles
  each one, to catch UPSTREAM changes that produce no `Repository` event (a commit to
  the repository does not emit a `Repository` event). This pass SHALL run at an
  HOURLY cadence, NOT the former short fixed interval: the short interval re-fetched
  the entire subtree every tick and exhausted the anonymous GitHub rate limit.

The reconciler SHALL NOT clone the repository, SHALL NOT write any working
directory or persistent disk (no PVC), SHALL NOT shell out to a `git`, `kustomize`,
or `hsctl` binary, and SHALL NOT dispatch a Kubernetes `Job`. The entire read and
render SHALL happen in-process and in-memory.

**Conditional upstream fetch.** Both the event-driven and the periodic paths SHALL
make the upstream read CONDITIONAL. Before it re-fetches and re-renders the
imported subtree (the subtree that the `import_source` selects, step 2 below),
the reconciler SHALL first determine whether the upstream subtree changed since its
last successful import for that `Repository` - through an `If-None-Match`/ETag
conditional request, or by comparing the head commit SHA of the branch that the
import reads against the SHA recorded at the last successful import. When nothing
changed, the reconciler SHALL skip the heavy git-tree and per-file reads and the
re-render, and SHALL make no API write. Only when the conditional check reports a
change (or no prior import state exists for that `Repository`) SHALL the reconciler
perform the full read, render, and reconcile described below. A pass that ends with
a `PlatformServiceAccount` report or import error, or with a failed read or render of
the content, is not a successful import for this check, and SHALL drop the SHA recorded
at an earlier successful import, so the next pass reads in full also at that SHA
([`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md),
PLAT-PSA-27, "Re-evaluation"). This conditional fetch
removes the rate-limit pressure even on the anonymous public read path, where the
unauthenticated GitHub API allows only roughly 60 requests per hour, and it is what
keeps the steady-state import from exhausting that limit.

**Verification gate.** The reconciler SHALL import only from a `Repository` whose
`import_allowed` is `true` ([`data-model.spec.md`](./data-model.spec.md),
PLAT-DATA-38), and SHALL read the content that its `import_source` selects. The API
server computes `import_source` from the verification mode of the instance
(PLAT-DATA-44, "Import source"); the control plane reads no mode setting. For the
`import_source` `verified_commit` it SHALL read every importable Kind from the
`.hypershell` root of the forge-reported default branch, whatever `default_branch` and
`import_path` say (PLAT-DATA-10, "Import source"). For `legacy` it SHALL read the
`import_path` subtree at `default_branch`, as before verification. From a `Repository`
whose `import_allowed` is `false` it SHALL create, change, and prune nothing; only the
delete of the `Repository` prunes its resources, and the API server removes them as
part of that delete ([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-46). The API server computes
`import_source` at read time, so it can change with no `Repository` event, for example
after the API server restarts in another mode or when the import holder of a
repository is deleted. The reconciler SHALL take the current `import_source` from the
watch re-seed after a reconnect and from each periodic drift re-check.

**Verification reads.** For each `Repository` in the state `Pending`, `Verified`, or
`Unverified`, the control plane SHALL report what it reads of the repository and of its
registration file to the API server, which applies the verification state
(PLAT-DATA-39, PLAT-DATA-40). It does so in both verification modes. It SHALL send a
report after a create event of the `Repository`, and with each periodic drift re-check.
Each pass SHALL address the repository by its `forge_repository_id` (by the path of its
`url` while it has no recorded forge identity, PLAT-DATA-40), SHALL resolve the
forge-reported default branch to one commit once, and SHALL read the registration file
at that commit only, and, for the `import_source` `verified_commit`, the `.hypershell`
root at that commit only. A registration file larger than 64 KiB SHALL be sent
present and empty, never truncated (CTRL-CORE-06.28). For the `import_source`
`verified_commit`, it SHALL import the content of that commit only when the API
server's response to the report of the same commit shows the `Repository` `Verified`,
so that a proof removed at a commit stops the import of that commit and of every later
one. For `legacy`, the import does not depend on the report: it follows the
`import_source` of the response, or of the `Repository` that the reconciler holds when
it sent no report or the API server refused the report, and reads as before
verification. The control plane SHALL make no verification read and no pull request
search for a `Repository` whose `instance_url` is empty (verification is disabled,
PLAT-DATA-44), or whose `verification_reason` is `RepositoryHostNotSupported`. A
verification read SHALL NOT delay or replace the `legacy` import of the same pass: when
the forge rate limit allows only one of them, the reconciler SHALL make the `legacy`
import first. For a `Repository` that
is not `Verified`, it SHALL also search for pull requests that add its registration
entry and report them ("Pull request search" below); for a `Verified` `Repository` it
SHALL make no pull request search. The forge reads are anonymous, or send the credential of
step 1 below only to raise the rate limit; the result rules of PLAT-DATA-40 are the
same with and without it, and a credential that the forge rejects does not stop the
read ("Rejected credential" below). When the forge cannot be read for the repository,
its default-branch commit, or the registration file at that commit, the control plane
SHALL still send a report for that pass, with `result` `READ_FAILED` ("Failed reads"
below), and SHALL import nothing in it at a new verified commit. The API server keeps
the verification state and records the failed check (PLAT-DATA-40, "Failed check"), so
a forge outage changes no verification state and the status shows why the check gave
no new result; the next event, drift re-check, or the end of a rate-limit backoff
("Forge rate limits" below) tries again. When the API server refuses a
report with `Unavailable`, the control plane SHALL import nothing at a new verified
commit in that pass. For a `Repository` in the
state `Superseded` or `Expired` the control plane SHALL make no forge read. For a
`Repository` whose import is refused and whose `verification_reason` is
`RepositoryNotFound` or `RepositoryNotPublic`, the control plane SHALL make no import
read: the forge does not serve its content anonymously, so the pass writes nothing,
prunes nothing, keeps the `PlatformServiceAccount` reports of the last pass, and does
not fail on each drift check.

**Rejected credential.** A credential only raises the forge rate limit for a public
repository, so a credential that the forge rejects SHALL NOT stop a read of public
data. The forge rejects a credential when it answers a read that sent the credential
with `401`, or with a `403` that is not a rate limit ("Forge rate limits" below: a
`403` with neither a `Retry-After` header nor `X-RateLimit-Remaining` `0`). For such
an answer the control plane SHALL send the same read once more with no `Authorization`
header, and SHALL use the second response as the result of the read, in place of the
first. This applies to:

- every verification read and every pull request search read, for every `Repository`,
  because only a public repository can verify (PLAT-DATA-37); and
- every import read of a `Repository` that the platform records as public: it has a
  recorded forge identity, and its `verification_reason` is not `RepositoryNotPublic`
  or `RepositoryNotFound`.

The control plane SHALL NOT retry anonymously after a rate-limited response, after a
`5xx`, or after a timeout, and SHALL make at most one anonymous retry for each read.
The anonymous retry SHALL use the same rate-limit backoffs as every other read ("Forge
rate limits" below). An import read of a `Repository` that is not recorded as public,
for example the `legacy` import of a private repository with its `secret_source_id`
credential, SHALL NOT be sent again anonymously: a rejected credential fails that
import read, and the import changes no imported resource in that pass. The control plane SHALL
log one `WARN` line for each credential that the forge rejects, at most once each 10
minutes for that credential: it names the source of the credential (the setting
`HYPERSHELL_GITHUB_TOKEN_FILE`, or the `secret_source_id` of the `Repository`), says
that the control plane reads anonymously where it can, and contains no token. It
SHALL NOT log one line for each read.

**Failed reads.** A verification pass whose read of the repository, of its
default-branch commit, or of the registration file at that commit fails SHALL send one
report with `result` `READ_FAILED` (PLAT-DATA-40). The report SHALL carry `failed_read`
(the first read of the three that failed) and `read_failure`:

| Condition | `read_failure` |
| --- | --- |
| The forge rejected the credential of the pass in this pass ("Rejected credential" above), or the last read that sent the same credential was rejected, and the read failed for any cause, including a rate limit of the anonymous retry | `CREDENTIAL_REJECTED` |
| Otherwise, a rate-limited response, or a pass that starts in a `core` backoff | `RATE_LIMITED` |
| Otherwise, a `5xx` response | `SERVER_ERROR` |
| Otherwise, no response in time, or a connection error | `TIMEOUT` |
| Otherwise, another response, or a body without the fields that the read needs | `INVALID_RESPONSE` |

The first row comes first because a working credential would avoid the failure: the
anonymous rate limit is much lower than the limit of a credential. A credential counts
as rejected until a later read that sends it gets a response that is not a rejection.
A rate limit with no rejected credential is not a credential failure. A failed read of
the pull request search is not a failed read of this table: it sends
`pull_request_search` `SKIPPED` ("Pull request search" below). The control plane SHALL
send no `READ_FAILED` report for a `Repository` for which it makes no verification read
(`instance_url` empty, `verification_reason` `RepositoryHostNotSupported`, or the state
`Superseded` or `Expired`).

**Forge read health.** The control plane SHALL publish each failed forge read, of the
verification reads, the pull request search, and the import, as a typed fact through a
domain probe port, so that a rejected platform credential is visible before users
notice it. The fact SHALL carry `CREDENTIAL_REJECTED` for a read whose credential the
forge rejected, whatever the outcome of its anonymous retry, and otherwise the cause of
the failure (`RATE_LIMITED`, `SERVER_ERROR`, `TIMEOUT`, or `INVALID_RESPONSE`, as in the
table above), and the kind of the read
(`verification`, `pull_request_search`, or `import`), and SHALL contain no token, no
URL, no repository name, and no `Repository` ID. The observer of the port SHALL
increment the OpenTelemetry counter `hypershell.forge.read.failures`, exported to
Prometheus as `hypershell_forge_read_failures_total`, with the one attribute `reason`:
`credential_rejected`, `rate_limited`, `server_error`, `timeout`, or
`invalid_response`. The counter SHALL respect the cardinality and privacy rules of
`control-plane-observability.spec.md` (OBS-CPL-06), and it SHALL NOT be exported when
OTLP metrics are disabled (OBS-CPL-01). Each failed read SHALL increment the counter
once: a read whose credential is rejected increments `credential_rejected` once, also
when its anonymous retry succeeds, and a failure of that retry adds no second
increment. A pass that makes no forge read because it starts in a backoff SHALL NOT
increment the counter. A dashboard or an alert can thus show a rejected platform
credential, for example with
`increase(hypershell_forge_read_failures_total{reason="credential_rejected"}[15m]) > 0`.

**Pull request search.** The search shows the user an open pull request that would
verify the registration once it is merged. It is for display only: the API server
never changes a state because of a pull request ([`data-model.spec.md`](./data-model.spec.md),
PLAT-DATA-40, "Pull request detection"). For a `Repository` that is not `Verified` and
has a recorded forge identity, each verification pass SHALL search as follows, and
SHALL send the result with `pull_request_search` `DONE`:

1. Find candidates by the public `challenge_id` through the forge search API. For
   GitHub: `GET <api base>/search/issues` with the query `"<challenge_id>" is:pr
   is:open repo:<forge_full_name>`, the first page only, at most 10 results. The search
   API has no form that takes a repository ID, so this is the only forge request that
   names the repository. The name SHALL be the `full_name` that the read by
   `forge_repository_id` returned in the same pass, and steps 2 to 4 confirm each
   result by the ID.
2. For each result, at most 5, read the pull request by repository ID: for GitHub,
   `GET /repositories/{forge_repository_id}/pulls/{number}`. Keep the pull request only
   when the forge returns `200`, `state` `open`, and a `base.repo.id` equal to
   `forge_repository_id`. A result in another repository is dropped.
3. Read its changed files by repository ID (for GitHub,
   `GET /repositories/{forge_repository_id}/pulls/{number}/files`, the first page). Keep
   the pull request only when the files add, change, or rename to
   `.hypershell/registration.yaml`. A pull request that only mentions `challenge_id`
   in its title, body, or commit message is dropped.
4. Read `.hypershell/registration.yaml` at the pull request head commit by repository
   ID, at most 64 KiB, and send it as a candidate with the `number`, the `title`, the
   author login, and the head commit. A fork pull request is read through the head
   commit that the forge serves for the base repository. A pull request whose file is
   missing at the head commit or larger than 64 KiB is not sent.

The control plane SHALL NOT match the entries of a candidate: it does not know the
challenge, and the API server decides which candidate, if any, to show. For a
`Repository` with no recorded forge identity, for a `Verified` `Repository`, and in a
pass whose read of the repository gives `result` `NOT_FOUND` or `NOT_PUBLIC`, the
control plane SHALL make no search and SHALL send `pull_request_search` `SKIPPED`.

The search SHALL use a bounded part of the forge rate limit:

- The control plane SHALL keep the candidates of the last search of each `Repository`
  for 10 minutes, and a pass in that time SHALL send them with `DONE` and search
  again only for a verification request (PLAT-DATA-43).
- It SHALL send the reads of steps 2 to 4 as conditional requests (`If-None-Match`
  with the ETag of the last response), and SHALL reuse the cached body on
  `304 Not Modified`.
- When a search read is rate limited or fails, the pass SHALL send
  `pull_request_search` `SKIPPED` and SHALL still report the default-branch commit,
  so a search outage neither delays a verification nor changes the shown pull
  request. This also holds when a read of steps 2 to 4, which is in the `core` class
  on GitHub, is rate limited after the pass read the default-branch commit: the pass
  SHALL send the report of that commit with `pull_request_search` `SKIPPED`, and the
  `core` backoff ("Forge rate limits" below) SHALL apply to the later forge reads,
  including the import read of the same pass.

**Forge rate limits.** The control plane SHALL keep a backoff for each rate-limit class
of the forge that a response names (for GitHub, the `X-RateLimit-Resource` header, for
example `core` and `search`). When a response is `403` or `429` with a `Retry-After`
header or with `X-RateLimit-Remaining` `0`, the control plane SHALL send no further
request of that class until the time that `Retry-After` gives, or else
`X-RateLimit-Reset`. When the response gives neither time, the backoff SHALL be 60
seconds, doubled for each further rate-limited response of that class, at most 1
hour, and reset by the first response that is not rate limited and arrives after the
backoff ends; a response that arrives during the backoff was sent before it started
and SHALL NOT end the backoff. During a `core`
backoff the control plane SHALL make no verification read and no import read. For a
pass that starts in the backoff it SHALL send a report with `result` `READ_FAILED`,
`failed_read` `NONE`, and the `read_failure` of "Failed reads" above, with no forge
read, and SHALL keep at most one postponed pass for each `Repository`: a later pass of the same `Repository`
coalesces into it, and a verification request makes it a pass with the rules of
"Verification requests" below. When the backoff ends it
SHALL run the postponed passes, with the `legacy` import first as "Verification reads"
above requires. A postponed pass of a `Repository` that was deleted SHALL NOT run: it
makes no forge read and sends no report. During a `search` backoff the control plane SHALL make no pull
request search: the pass sends the cached candidates of the last 10 minutes with
`DONE` when it has them, and otherwise `pull_request_search` `SKIPPED`. The control
plane SHALL
log one line when a backoff starts, which names the class and the end time and
contains no token. A backoff changes no verification state.

**Forge settings.** The control plane SHALL read these existing settings at start.
Each one is optional, and an empty value SHALL count as unset:

| Setting | Accepted values | When unset |
| --- | --- | --- |
| `HYPERSHELL_GITHUB_API_BASE` | An absolute `https` or `http` URL | `https://api.github.com` |
| `HYPERSHELL_GITHUB_TOKEN_FILE` | The path of a file that holds the platform GitHub token | The control plane reads the forge anonymously, or with the `secret_source_id` credential of a `Repository` (step 1 below). |

At start the control plane SHALL log one line for each unset setting of this table,
which names the setting and the behavior that it uses instead. The control plane SHALL
read the token file of `HYPERSHELL_GITHUB_TOKEN_FILE` at each pass, so that a rotated
token takes effect with no restart. When the file is set but cannot be read, the pass
SHALL read with no platform credential, and the control plane SHALL log a warning that
names the setting and contains no token, at most once each 10 minutes. A set
`HYPERSHELL_GITHUB_API_BASE` that is not an absolute `https` or `http` URL SHALL stop
the control plane at start with an error that names the setting. The API server reads
settings of the same names with the same contract
([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-37, "Settings").

**Verification requests.** When an update event changes `verification_requested_at`
([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-43), the control plane SHALL
make a verification pass for that `Repository` at once: it SHALL start the pass
within 10 seconds after the event arrives, read the repository and the registration
file at the current default-branch commit, skip the conditional fetch and the cached
pull request search, search the pull requests when the `Repository` is not
`Verified`, report the result, and then import that commit when the report made the
`Repository` `Verified`. The report SHALL carry the `verification_requested_at` of the
event, so that the API server records the answer (PLAT-DATA-40, "Answer to a
verification request"); a pass whose reads fail answers with its `READ_FAILED` report
("Failed reads" above). During a `core` rate-limit backoff ("Forge rate limits"
above) it SHALL answer at once with a `READ_FAILED` report with `failed_read` `NONE`,
and SHALL start the pass when the backoff ends; the report of that pass carries the
same `verification_requested_at`. When the API server refuses the report of the pass
with `Unavailable`, the request stays unanswered, and the user can send a new request
after the limit of PLAT-DATA-43. The API server limits these
requests to one each minute for each `Repository`, so the pass needs no limit of its
own. A `Repository` that the reconciler has no record of (a create event, or the first
event after a restart) and that holds an unanswered request, that is,
`verification_requested_at` is set and `verification_request_answered_at` is unset or
earlier, SHALL get the pass of a verification request: it skips the cached pull
request search, and its report carries that `verification_requested_at`. So a request
sent before a restart of the control plane, or before the upgrade that added
`verification_request_answered_at`, is answered by the first pass after it.

For each `Repository` that passes the verification gate the control plane SHALL:

1. Resolve the credential used to read the `Repository` subtree. Only a public
   repository can verify ([`data-model.spec.md`](./data-model.spec.md),
   PLAT-DATA-37), so for a verification read and an import at a verified commit a
   credential only raises the anonymous rate limit. Only the `legacy` import
   (PLAT-DATA-44) still reads a private repository with its credential, as before
   verification: in the mode `observe`, and in the grace import of the mode `enforce`
   until a report shows that the repository is not public.
   The platform GitHub credential is the DEFAULT. The `secret_source_id` is OPTIONAL
   (see [`data-model.spec.md`](./data-model.spec.md), "Repository as a Top-Level
   Resource"). When the `Repository` declares a `secret_source_id`, that
   per-`Repository` credential takes precedence; the control plane reads its value from the secret store through its read-only
   `pkg/secretstore` client. This is the same read-only store access the control
   plane uses to place `AgentRuntime` secrets; it does not create an `ExternalSecret`
   and does not depend on External Secrets Operator. When the `Repository` declares
   NO `secret_source_id` and no platform credential is configured, the resolver
   yields an empty token and the import reads a PUBLIC repository ANONYMOUSLY: the
   GitHub fetcher omits the `Authorization` header for an empty token. The
   unauthenticated GitHub API is rate limited to roughly 60 requests per hour; the
   conditional upstream fetch (above) keeps the steady-state import within this limit
   by skipping the heavy reads when nothing changed, and a configured platform GitHub
   token (`cfg.GitHubTokenFile`) raises the limit without a per-`Repository`
   `SecretSource`. When the forge rejects the resolved credential, a read of public
   data is sent again anonymously ("Rejected credential" above).
2. Read ONLY the `.hypershell` root (the Kustomize root) of a `Repository` whose
   `import_source` is `verified_commit` through the GitHub API, only at a commit that
   a report verified: the
   commit of the verification report of the same pass when that report kept or made
   the `Repository` `Verified`, and otherwise its `verified_commit_sha` ("Verification
   reads" above), whatever `default_branch` and `import_path` say
   ([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-10, "Import source"). The
   `import_source` `legacy` (PLAT-DATA-44) instead reads the `import_path` subtree at
   the head of `default_branch`. Each read sends the credential
   resolved in step 1 - the per-`Repository` `secret_source_id` credential when one is
   configured, otherwise the platform GitHub credential, or none.
   The reconciler SHALL fetch only that subtree, NOT the whole repository, and
   SHALL NOT perform a git clone or checkout, SHALL NOT create a working directory,
   and SHALL NOT use any persistent disk or PVC. For `PlatformServiceAccount`
   declarations the reconciler SHALL also read the default branch that the forge
   reports, and SHALL import them only when the subtree is the `.hypershell` root of
   that branch ([`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md)
   PLAT-PSA-27, refusal 7). It SHALL read the forge default branch on each pass of a
   `Repository` that owns an imported account or whose content declares one, also
   when the conditional fetch finds no change on the branch it reads.
3. Render that subtree IN MEMORY using the shared kustomize library: the exported
   `Build` of the `pkg/kustomize` package that lives in `components/cli` and is
   consumed by exactly two callers, `hsctl` and the control plane's
   `RepositoryReconciler`, so there is exactly ONE kustomize implementation in the
   stack. The library SHALL render through an in-memory
   filesystem built from the fetched subtree. The control plane SHALL NOT invoke an
   external `kustomize` or `hsctl` binary, SHALL NOT embed a second, divergent
   Kustomize implementation, and SHALL NOT dispatch a `Job` to render. The render
   SHALL enable the kustomize origin annotations, so that the reconciler can find the
   file of each rendered object, and SHALL remove the annotation before it compares or
   writes an object ([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-11,
   "Source path").
4. Reconcile the rendered ext resources into the API over the generated gRPC write
   path - create new declarations, update changed declarations, and prune
   declarations removed from the repository. Each written resource SHALL be
   ownership-marked with its originating `Repository` (`repository_id`). Each create
   and update SHALL carry the commit that the import read in the metadata
   `x-hypershell-import-commit-sha`, so the API server records it as the resource's
   `source_commit_sha` ([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-11,
   "Source commit"). Each create and update SHALL also carry the repository-relative
   path of the file that declared the resource, or an empty path when no file of the
   repository declared it, in its `source_path` field (PLAT-DATA-11, "Source path").
   The import SHALL make no update for a resource whose rendered content and source
   path did not change.

**Tests.** The control-plane tests SHALL use a fake forge and a fake API server. They
SHALL include one table test of the verification pass that, for each state (`Pending`,
`Verified`, `Unverified`, `Superseded`, `Expired`) and each `import_source`
(`verified_commit`, `legacy`, `none`), checks the forge reads, the report fields, and
the import decision. They SHALL also cover the scenarios of this requirement and these
cases, which name the API-server outcome that the fake returns:

- a squatter's `Pending` registration does not block the real one (PLAT-DATA-38.03);
- a file for another instance does not verify (PLAT-DATA-39.01);
- a file on a branch other than the forge default branch does not verify
  (PLAT-DATA-40.01);
- a removed file stops the import and prunes nothing (CTRL-CORE-06.15);
- a fork pull request is reported as a candidate and does not verify until it is
  merged (PLAT-DATA-40.02);
- a decoy pull request is not reported as a candidate (CTRL-CORE-06.25);
- a forge rate limit leads to a backoff (CTRL-CORE-06.24);
- a deleted repository whose name a new repository took does not verify
  (CTRL-CORE-06.26);
- a transfer gives `Unverified` (PLAT-DATA-40.03), and a rename keeps `Verified`
  (PLAT-DATA-40.04);
- a file entry with the wrong `repository_id` does not verify (PLAT-DATA-39.02);
- a proof removed at commit N blocks the import of commit N, also when the
  `.hypershell` tree changed in the same commit (CTRL-CORE-06.15);
- the import follows `import_source` in both verification modes, and with none of the
  forge settings it imports as before verification (CTRL-CORE-06.09, CTRL-CORE-06.22,
  CTRL-CORE-06.23);
- a `401` with the platform credential for a public repository verifies through an
  anonymous read (CTRL-CORE-06.29);
- a failed read sends a `READ_FAILED` report and answers a verification request
  (CTRL-CORE-06.18, CTRL-CORE-06.30);
- a rate limit is not a credential failure, and a rejected credential whose anonymous
  retry is rate limited is (CTRL-CORE-06.31);
- the counter and the warning of a rejected credential (CTRL-CORE-06.32);
- an event that changes only the check fields causes no forge read (CTRL-CORE-06.33);
- the first pass of a `Repository` with an unanswered request answers it
  (CTRL-CORE-06.34); and
- the source path of an object from the root kustomization, from nested local bases,
  from a remote base, from a plain remote file URL, and from a generator, its
  normalization, a path outside the subtree root, the removal of the origin annotation, and an update after a file moved
  with no content change (CTRL-CORE-06.37); and
- a failed read or render of the content writes the content line of PLAT-PSA-27 once
  for a `Repository` whose import is allowed, and no line for a refused import
  (CTRL-CORE-06.38).

**Deleted Repository.** The API server removes the resources that a `Repository`
imported as part of its delete ([`data-model.spec.md`](./data-model.spec.md),
PLAT-DATA-46), so the reconciler SHALL NOT prune for a deleted `Repository`. On the
delete event of a `Repository`, and when a watch re-seed or a periodic drift re-check no
longer lists it, the reconciler SHALL drop its state for that `Repository`, and SHALL
make no forge read, no report, and no API write for it. The paged listing of a periodic
drift re-check can miss a live `Repository` when another delete moves it past a page
boundary between two page reads, so before it drops the state of a `Repository` that
this listing no longer shows, the reconciler SHALL read that `Repository` by its ID and SHALL drop the state only when the
read returns `NotFound`; when the read finds the `Repository` or fails, it SHALL keep the
state. A pass that was in progress when the delete started can have an import write
refused, because the API server serializes the delete with the import writes
(PLAT-DATA-46, "Import writes"). The reconciler SHALL end that pass without a retry and
without a `status` write, and SHALL NOT log the refusal as an import failure. The same
applies when the verification report or the `status` write of the pass is refused
(`NotFound`, `PermissionDenied`, or `Unavailable`) and a read of the `Repository` by its
ID returns `NotFound`: the pass ends with no error. A refused write for a `Repository`
that a read still finds is reported as a failure.

Reconciliation SHALL converge, not create-and-skip, and SHALL be idempotent
against unchanged repository state: a re-run over an unchanged `Repository` SHALL
make no create, update, or prune write. Imported resources SHALL be owned by the
originating `Repository`, and pruning SHALL be scoped to that `Repository`, so one
`Repository`'s import SHALL NOT delete resources owned by another `Repository` or
created directly through the REST API or `hsctl apply`.

**Bounded write exception.** The `RepositoryReconciler` is the SINGLE, clearly-bounded
control-plane path that writes HyperShell API desired-state resources. Outside it
the control plane remains a reader of desired state: it writes back only derived
resource `status` and realizes gateway-side objects through OpenShell's existing provisioning API.
The `RepositoryReconciler` SHALL write ONLY ext resources and PlatformServiceAccounts
owned by the originating `Repository`, SHALL perform only create / update / prune on those Repository-owned
resources, and SHALL mark each written resource with its owning `Repository`. Its one
other write is the derived `status` of the `Repository` it reconciles, through the
status-only `UpdateRepository` of
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
SEC-RBAC-38 ("Repository status write"); that write changes no field the registrant
sets and is a derived-status write-back, not a desired-state write. This
resolves the apparent conflict with the "control plane is a reader of desired
state" principle: the principle holds everywhere except this one named,
ownership-scoped reconciler.

**gRPC write authorization for the import.** The import-write Kinds
(`SandboxTemplate`, `ProviderSpec`, `ProviderBinding`,
`InferenceRoute`, `SecretSource`, `CITrust`) had their gRPC Create / Update / Delete methods
held at default-deny when their gRPC surface was introduced. They SHALL now be
authorized for the control-plane identity, bounded to the `RepositoryReconciler`'s
`Repository` scope, and remain denied for every other caller (users, spokes acting
outside the import). `CITrust` carries an ADDITIONAL per-gateway tenancy gate
(SEC-RBAC-22): an import-marked `CITrust` write SHALL be authorized only when the
referenced `Gateway` is owned by the SAME reconciled `Repository` (resolved by name
within the import), which is how the non-human importer satisfies that tenancy "as the
repository owner" without a human identity; the writer SHALL NOT import a `CITrust`
onto a `Gateway` the `Repository` does not own. This tenancy-via-ownership rule is
specified canonically in [`security/rbac-enforcement.spec.md`](../../security/rbac-enforcement.spec.md)
(SEC-RBAC-26) and [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) (PLAT-CITR-10).
`PlatformServiceAccount` is written through `PlatformServiceAccountService` on the same
`Repository`-scoped terms, with an ADDITIONAL gate: the import is the only writer of
federated credentials, every federated credential trusts only the reconciled
`Repository`'s own repository, the account has no client secret, its owners are the
users its manifest lists in `spec.owners`, and the import never adopts an account it
did not create
([`security/rbac-enforcement.spec.md`](../../security/rbac-enforcement.spec.md)
SEC-RBAC-38, [`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md)
PLAT-PSA-27 and PLAT-PSA-28). When the API server refuses a write, the writer SHALL
report the `ErrorInfo` reason of the refusal (PLAT-PSA-28) for that account on the
`Repository` `status`. The writer SHALL resolve each federated credential's `provider` to the
`CIProvider` of that `name`, and SHALL refuse the account when it does not resolve. The
writer SHALL write a `PlatformServiceAccount` only from the `.hypershell` root of the
forge-reported default branch, whatever the `Repository`'s `default_branch` and
`import_path` say, and SHALL write each refusal reason to the `Repository` `status`
(PLAT-PSA-27). When a write or a read of the `PlatformServiceAccount` phase fails
without a refusal reason, the writer SHALL write that failure to the `Repository`
`status` as an `import_error` line with the gRPC code and a sanitized message, in
place of the reason of an earlier pass (PLAT-PSA-27, "Import errors"). When the
reconciler cannot read or render the content of a `Repository` whose `import_allowed`
is `true` (steps 2 and 3 above), it SHALL write the content line of PLAT-PSA-27
("Import errors", "Content line") in place of the value of an earlier pass; for a
`Repository` whose `import_allowed` is `false` it SHALL leave the value unchanged
(PLAT-PSA-27, "Refused import"). It SHALL
write `status` in the format of PLAT-PSA-27 ("Status format"),
through the status-only `UpdateRepository` of
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
SEC-RBAC-38 ("Repository status write"), and only when the value changes.
The remaining importable Kinds, `Gateway` and `AgentRuntime`
(see the canonical importable-Kinds list in
[`data-model.spec.md`](./data-model.spec.md)), are cluster-assigned: their gRPC
`Create` / `Update` / `Delete` are authorized for the control-plane identity on the
same `Repository`-scoped import terms (a write carrying the reconciled-`Repository`
binding is set and enforced as that `Repository`'s ownership server-side), while a
`Gateway` or `AgentRuntime` write WITHOUT that binding stays on its existing
cluster-scoped non-import path (health and status write-backs). Because the import
reconciler must enumerate and prune a `Repository`'s gateways and agent runtimes
across clusters, a `ListGateways` / `ListAgentRuntimes` read that carries the
reconciled-`Repository` binding AND sets a matching `repository_id` filter for an
existing `Repository` is exempted from the own-cluster watch-stream caller binding and
served (and filtered) across clusters; every other `Gateway` or `AgentRuntime` list or
watch read keeps the own-cluster binding. The control-plane identity's `GetGateway`
point read is fleet-wide (it resolves any gateway by id across clusters, canonically in
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
SEC-RBAC-09 and [`managed-cluster-registration.spec.md`](./managed-cluster-registration.spec.md)
PLAT-CLUS-11); gateway writes stay own-cluster.
The `RepositoryReconciler` upserts and prunes all nine importable Kinds under the same
`Repository`-scoped ownership mark.
`Repository` is NOT on the import-write path. The `RepositoryReconciler` reconciles
the `Repository` Kind but SHALL NEVER upsert `Repository` resources discovered in an
import, so `Repository` is excluded from the canonical importable set in
[`data-model.spec.md`](./data-model.spec.md) to prevent recursive or transitive
import (infinite recursion). Whether `Repository`'s own gRPC Create / Update / Delete
methods are authorized for any identity is a separate gRPC-authorization (RBAC)
concern governed by
[`security/rbac-enforcement.spec.md`](../../security/rbac-enforcement.spec.md); it
does NOT make `Repository` importable. The import SHALL NOT create, update, or delete
a `Repository` from repository content. Its single `Repository` write is the
status-only write of SEC-RBAC-38 ("Repository status write") to the `status` of the
`Repository` it reconciles.
The authorization contract is specified in
[`security/rbac-enforcement.spec.md`](../../security/rbac-enforcement.spec.md),
"Requirement: gRPC Authorization". In particular:

- On create, the server SHALL set `repository_id` from the `Repository` the
  reconciler is reconciling and SHALL ignore (not trust) any client-supplied
  `repository_id` on the request, so a caller cannot forge ownership.
- These writes SHALL be authorized as the control-plane identity, `Repository`-scoped
  through the ownership mark, and SHALL NOT be an open bootstrap-service-account
  bypass. The bootstrap-SA interceptor exemption (which allows a fully-trusted
  internal identity to reach gRPC write handlers) is distinct from this import
  authorization: the import write path derives its authority from the reconciled
  `Repository` ownership, not from the bootstrap allowlist.

#### Scenario: CTRL-CORE-06.01 -- Import reconciles declared resources through the API

- GIVEN a `Verified` `Repository` with `import_source` `verified_commit` (the verification mode `enforce`) whose `.hypershell` directory declares a `SandboxTemplate` and an `AgentRuntime`
- WHEN the control-plane import reconciler runs
- THEN it SHALL read only the `.hypershell` root of the forge-reported default branch through the GitHub API, without cloning the repository
- AND it SHALL render that subtree in memory through the shared `pkg/kustomize` `Build` and upsert both resources into the API over the gRPC write path
- AND the resources SHALL be owned by the `Repository`

#### Scenario: CTRL-CORE-06.02 -- Removed declaration is pruned within the owning Repository

- GIVEN a `Repository` that previously imported an `AgentRuntime`, and another `AgentRuntime` created directly through the REST API
- WHEN that imported `AgentRuntime` is removed from `.hypershell` and the import re-runs
- THEN the control-plane import reconciler SHALL delete the imported `AgentRuntime` through the API
- AND it SHALL NOT delete the directly-created `AgentRuntime`

#### Scenario: CTRL-CORE-06.03 -- Import is idempotent against unchanged repository state

- GIVEN a `Repository` whose `.hypershell` contents are unchanged since the last import
- WHEN the control-plane import reconciler runs again
- THEN it SHALL make no create, update, or prune write to the API

#### Scenario: CTRL-CORE-06.04 -- Import reads the credential from the store, not via ExternalSecret

- GIVEN a `Verified` `Repository` of a public repository whose `secret_source_id` references a stored GitHub App credential
- WHEN the control-plane import reconciler reads the `.hypershell` root
- THEN it SHALL read the credential value through its read-only `pkg/secretstore` client and send the token only to raise the forge rate limit
- AND it SHALL NOT create an `ExternalSecret` or rely on External Secrets Operator
- AND the verification report and the import of that `Repository` SHALL have the same result as with no credential

#### Scenario: CTRL-CORE-06.05 -- Public Repository is read anonymously with no SecretSource

- GIVEN a `Verified` `Repository` with NO `secret_source_id` and no configured platform credential
- WHEN the control-plane import reconciler reads the repository and its `.hypershell` root
- THEN the credential resolver SHALL yield an empty token
- AND the GitHub fetcher SHALL omit the `Authorization` header and read the subtree anonymously

#### Scenario: CTRL-CORE-06.06 -- Import renders in memory through the shared kustomize library

- GIVEN a `Verified` `Repository` whose `.hypershell` root is a Kustomize root
- WHEN the control-plane import reconciler renders the declared resources
- THEN it SHALL render in memory through the exported `Build` of `pkg/kustomize` (the package in `components/cli` shared with `hsctl`)
- AND it SHALL NOT clone the repository, write to disk, invoke an external `kustomize` or `hsctl` binary, or dispatch a `Job`
- AND it SHALL NOT embed a second, divergent Kustomize implementation in the control plane

#### Scenario: CTRL-CORE-06.07 -- Import loop is in-process with no disk or external process

- GIVEN the control-plane distroless runtime image, which ships no `git`, `kustomize`, or `hsctl` binary and mounts no persistent disk
- WHEN the import reconcile loop runs
- THEN it SHALL fetch the subtree over the GitHub API and render it entirely in process through an in-memory filesystem
- AND it SHALL require no working directory, no PVC, and no child process

#### Scenario: CTRL-CORE-06.08 -- Server sets ownership on import create and ignores a client-supplied value

- GIVEN the import reconciler creates an imported ext resource whose request carries a client-supplied `repository_id`
- WHEN the gRPC create is authorized for the control-plane identity
- THEN the server SHALL set `repository_id` from the reconciled `Repository`
- AND it SHALL ignore the client-supplied `repository_id`

#### Scenario: CTRL-CORE-06.09 -- Newly registered Repository is verified from the watch stream

- GIVEN the control plane has an open `WatchRepositories` stream
- WHEN a `Repository` R1 is created, `Pending` with `import_allowed` `false` on an instance in the verification mode `enforce`, and its create event arrives on that stream
- THEN the `RepositoryReconciler` SHALL make a verification read of R1 and send `ReportRepositoryObservation` without waiting for the next periodic drift pass
- AND when the response shows R1 still `Pending`, it SHALL import nothing from R1
- AND when the response shows R1 `Verified`, it SHALL read, render, and reconcile the `.hypershell` root at the reported commit in the same pass
- AND on an instance in the mode `observe`, where the new R1 is the import holder of its repository with `import_source` `legacy`, it SHALL also import the `import_path` subtree at `default_branch` in the same pass, whatever the response shows

#### Scenario: CTRL-CORE-06.10 -- Unchanged upstream subtree performs no heavy GitHub reads

- GIVEN a `Verified` `Repository` whose upstream `.hypershell` root is unchanged since the last successful import
- WHEN the periodic drift re-check (or a redundant watch event) reconciles that `Repository` again
- THEN the reconciler SHALL determine no change through the conditional request (ETag not-modified) or an unchanged branch head commit SHA
- AND it SHALL skip the git-tree and per-file reads and the re-render
- AND it SHALL make no create, update, or prune write to the API

#### Scenario: CTRL-CORE-06.11 -- Periodic drift re-check catches an upstream change with no Repository event

- GIVEN a `Verified` `Repository` whose forge default branch receives a new commit that changes `.hypershell` and keeps the registration entry, and no `Repository` record field changed
- WHEN the hourly drift re-check runs
- THEN the reconciler SHALL report the new commit, and the response SHALL show the `Repository` `Verified` at that commit
- AND the conditional fetch SHALL report a change (new ETag or new branch head commit SHA)
- AND the reconciler SHALL read, render, and reconcile the changed subtree into the API

#### Scenario: CTRL-CORE-06.12 -- Import reconciles a CITrust on a Repository-owned gateway

- GIVEN a `Repository` whose `.hypershell` root declares a `Gateway` named `agents-gateway` and a `CITrust` whose `ci_provider_id` names a registered `CIProvider` and whose `gateway_id` names `agents-gateway`
- WHEN the control-plane import reconciler runs
- THEN it SHALL resolve `ci_provider_id` and `gateway_id` by name and upsert the `CITrust` owned by the `Repository`
- AND the import-marked `CITrust` write SHALL be authorized because the referenced `Gateway` is owned by the same reconciled `Repository`
- AND a re-run against unchanged repository state SHALL make no write, and removing the `CITrust` from `.hypershell` SHALL prune only the imported `CITrust`

#### Scenario: CTRL-CORE-06.13 -- The import's own status write does not repeat the import

- GIVEN a `Repository` R1 whose `status` reports a refused `PlatformServiceAccount`
- AND the cause of the refusal goes away, so the next pass imports the account, records a successful import, and sets the `status` of R1 to the empty string
- WHEN the update event of that `status` write arrives on the `WatchRepositories` stream
- THEN the reconciler SHALL NOT force a full read and SHALL make no verification read for that event
- AND its conditional fetch at the `verified_commit_sha` of R1 reports no change, so it SHALL make no full read and no API write
- AND an update event that changes the `secret_source_id` of R1 SHALL force a full read

#### Scenario: CTRL-CORE-06.14 -- A verification pass reads one commit by repository ID

- GIVEN the `Verified` `Repository` R1 with `import_source` `verified_commit`, `forge_repository_id` `123`, and `url` `https://github.com/acme/app`
- WHEN a verification pass for R1 runs
- THEN the control plane SHALL read the repository through `GET /repositories/123` and the `/repositories/123/...` endpoints, not through `acme/app`
- AND it SHALL resolve the forge default branch to one commit C1, and read `.hypershell/registration.yaml` and the `.hypershell` root at C1 only
- AND it SHALL send one `ReportRepositoryObservation` with `commit_sha` C1, and import C1 only when the response shows R1 `Verified`
- AND a commit C2 that the branch reaches during the pass SHALL be neither reported nor imported in that pass

#### Scenario: CTRL-CORE-06.15 -- A removed proof stops the import at that commit

- GIVEN an instance in the verification mode `enforce`, and the `Verified` `Repository` R1, which imported commit C1
- AND commit C2 of the forge default branch removes the entry of R1 from the registration file and adds a `Gateway` to `.hypershell`
- WHEN a verification pass for R1 reports C2
- THEN the response SHALL show R1 `Unverified` with `import_allowed` `false`
- AND the control plane SHALL import nothing from C2, create no `Gateway`, and prune nothing that C1 imported
- AND a later status or verification event of R1 SHALL import nothing while R1 is `Unverified`

#### Scenario: CTRL-CORE-06.16 -- Pull requests are searched only before verification

- GIVEN the `Pending` `Repository` R1 with `forge_repository_id` `123` and `challenge_id` `hsreg-r1`, and the `Verified` `Repository` R2
- AND the open pull request #42 of the repository `123` adds `.hypershell/registration.yaml`, and its title contains `hsreg-r1`
- WHEN a verification pass runs for each one
- THEN for R1 the control plane SHALL search for `hsreg-r1` in the repository that `GET /repositories/123` names, read #42 through `GET /repositories/123/pulls/42`, its files, and the registration file at its head commit, and report #42 as a candidate with `pull_request_search` `DONE`
- AND for R2 it SHALL make no pull request search and send `pull_request_search` `SKIPPED`
- AND a second pass for R1 within 10 minutes SHALL send the cached candidate with no search read

#### Scenario: CTRL-CORE-06.17 -- A verification request causes an immediate pass

- GIVEN an instance in the verification mode `enforce`, and the `Pending` `Repository` R1, whose maintainers committed a matching registration entry 5 minutes ago, and the next drift re-check is 50 minutes away
- WHEN an owner's verification request sets `verification_requested_at` of R1 and its update event arrives on the `WatchRepositories` stream
- THEN the control plane SHALL make a verification pass for R1 at once, without the conditional fetch
- AND when the response shows R1 `Verified`, it SHALL import the `.hypershell` root at the reported commit in the same pass
- AND the update event of that state change SHALL cause no second verification read

#### Scenario: CTRL-CORE-06.18 -- A forge outage changes no verification state

- GIVEN the `Verified` `Repository` R1 with `import_source` `verified_commit`, no rejected credential, and the forge answers the read of the default-branch commit with a `5xx`
- WHEN a verification pass for R1 runs
- THEN the control plane SHALL send one `ReportRepositoryObservation` for R1 with `result` `READ_FAILED`, `read_failure` `SERVER_ERROR`, `failed_read` `DEFAULT_BRANCH_COMMIT`, and `pull_request_search` `SKIPPED`, and SHALL import nothing in that pass
- AND R1 SHALL stay `Verified` with `last_check_reason` `ForgeUnavailable`, and the resources that it imported SHALL be unchanged

#### Scenario: CTRL-CORE-06.19 -- Closed registrations are not read

- GIVEN the `Superseded` `Repository` R1 and the `Expired` `Repository` R2
- WHEN the hourly drift re-check runs
- THEN the control plane SHALL make no forge read and send no report for R1 or R2

#### Scenario: CTRL-CORE-06.20 -- A legacy import does not wait for verification

- GIVEN the `Pending` `Repository` R1 with `import_source` `legacy`, `default_branch` `main`, and `import_path` `.hypershell`, and a new commit on `main` that changes `.hypershell`
- WHEN the hourly drift re-check runs, and the API server refuses the report of R1 with `Unavailable`, or `FailedPrecondition` because verification is disabled
- THEN the reconciler SHALL import the changed `.hypershell` subtree of `main` for R1, as before verification
- AND when the forge cannot be read, it SHALL send a `READ_FAILED` report and change no verification state of R1

#### Scenario: CTRL-CORE-06.21 -- A registration with no forge identity is read by its path

- GIVEN the `Pending` `Repository` R1 for `https://github.com/acme/app` with no recorded forge identity, and the `Pending` `Repository` R2 with `verification_reason` `RepositoryHostNotSupported`
- WHEN a verification pass runs for each one
- THEN for R1 the control plane SHALL read the repository through `GET /repos/acme/app` and report the `forge_repository_id`, `forge_owner_id`, and `forge_full_name` that the forge returns
- AND after the API server records the forge identity of R1, the next pass SHALL read R1 by its `forge_repository_id`
- AND for R2 the control plane SHALL make no verification read and send no report

#### Scenario: CTRL-CORE-06.22 -- No verification reads while verification is disabled

- GIVEN an API server without `HYPERSHELL_INSTANCE_URL`, and the `Pending` `Repository` R1 with an empty `instance_url` and `import_source` `legacy`
- WHEN the create event of R1 arrives, and the hourly drift re-check runs
- THEN the control plane SHALL make no verification read, no pull request search, and no report for R1
- AND it SHALL import the `import_path` subtree of R1 at `default_branch`, as before verification

#### Scenario: CTRL-CORE-06.23 -- The forge settings are optional

- GIVEN the control plane starts with neither `HYPERSHELL_GITHUB_API_BASE` nor `HYPERSHELL_GITHUB_TOKEN_FILE`
- WHEN it starts
- THEN it SHALL start, log one line for each of the two settings, and read the forge at `https://api.github.com` with no platform credential
- AND a start with `HYPERSHELL_GITHUB_API_BASE` `api.github.com` (no scheme) SHALL exit with an error that names the setting

#### Scenario: CTRL-CORE-06.24 -- A forge rate limit leads to a backoff

- GIVEN the `Pending` `Repository` R1 and the `Verified` `Repository` R2, and the forge answers a read of R1 with `403`, `X-RateLimit-Resource` `core`, `X-RateLimit-Remaining` `0`, and `X-RateLimit-Reset` 20 minutes later
- WHEN the hourly drift re-check runs, and an owner's verification request for R2 arrives 5 minutes later
- THEN the control plane SHALL send no `core` forge request for 20 minutes
- AND it SHALL send for R1 a report with `result` `READ_FAILED`, `read_failure` `RATE_LIMITED`, and `failed_read` `REPOSITORY`, and for R2 a report with `result` `READ_FAILED`, `read_failure` `RATE_LIMITED`, `failed_read` `NONE`, and the `verification_requested_at` of the request, so that the request of R2 is answered within seconds
- AND it SHALL log one line that names the class `core` and the end time
- AND when the backoff ends it SHALL run the postponed passes of R1 and R2, and R1 and R2 SHALL keep their states until then
- AND when only the search API answers with a rate limit, the pass for R1 SHALL report the default-branch commit with `pull_request_search` `SKIPPED`, and the shown `pull_request` of R1 SHALL be unchanged

#### Scenario: CTRL-CORE-06.25 -- A decoy pull request is not reported

- GIVEN the `Pending` `Repository` R1 with `forge_repository_id` `123` and `challenge_id` `hsreg-r1`
- AND the open pull request #50 of the repository `123` has `hsreg-r1` in its title and body and changes only `README.md`
- AND the search API also returns #7, which adds `.hypershell/registration.yaml`, but which the read through `GET /repositories/123/pulls/7` shows as closed
- WHEN a verification pass for R1 runs
- THEN the control plane SHALL report no candidate, with `pull_request_search` `DONE`
- AND it SHALL read no registration file of #50 or #7
- AND R1 SHALL show no `pull_request`

#### Scenario: CTRL-CORE-06.26 -- A reused repository name does not verify

- GIVEN the `Pending` `Repository` R1 for `https://github.com/acme/app` with `forge_repository_id` `123`
- AND the repository `123` was deleted, and a new repository with ID `555` took the name `acme/app` and holds a copy of a registration file with the challenge of R1
- WHEN a verification pass for R1 runs
- THEN the control plane SHALL read `GET /repositories/123`, get `404`, and report `result` `NOT_FOUND`
- AND it SHALL make no read of `acme/app` and no pull request search
- AND R1 SHALL stay `Pending` with `verification_reason` `RepositoryNotFound`

#### Scenario: CTRL-CORE-06.27 -- A verification request is served within seconds

- GIVEN the `Pending` `Repository` R1, whose maintainers merged a matching registration entry, and the forge is not in a rate-limit backoff
- WHEN an owner's verification request sets `verification_requested_at` of R1
- THEN the control plane SHALL start a verification pass for R1 within 10 seconds after the update event arrives
- AND it SHALL make one read of the default-branch commit and one report, and search the pull requests again even when it holds a cached search result

#### Scenario: CTRL-CORE-06.28 -- An oversized registration file is sent empty

- GIVEN the `Pending` `Repository` R1 with `forge_repository_id` `123`, and `.hypershell/registration.yaml` at the default-branch commit C1 of the repository `123` is larger than 64 KiB
- WHEN a verification pass for R1 runs
- THEN the control plane SHALL send the report of C1 with `registration_file` present and empty, never a truncated file
- AND the API server SHALL find the file invalid, so R1 gets `verification_reason` `InvalidRegistrationFile`

#### Scenario: CTRL-CORE-06.29 -- A rejected platform credential does not stop the verification of a public repository

- GIVEN `HYPERSHELL_GITHUB_TOKEN_FILE` holds a token for which the forge answers every read with `401` and `Bad credentials`
- AND the `Pending` `Repository` R1 with `forge_repository_id` `123`, `verification_reason` `RegistrationFileMissing`, and `import_source` `legacy`, whose public repository now has a matching registration entry on the default branch
- WHEN a verification pass for R1 runs
- THEN for each read that gets `401`, the control plane SHALL send the same read once more with no `Authorization` header, and SHALL use that response
- AND it SHALL report the default-branch commit with the registration file, and R1 SHALL become `Verified` with `last_check_reason` `Observed`
- AND the pull request search and the `legacy` import of R1 SHALL also read anonymously
- AND a rate-limit `403` with `X-RateLimit-Remaining` `0` SHALL start a backoff and SHALL NOT cause an anonymous retry

#### Scenario: CTRL-CORE-06.30 -- A failed read answers a verification request

- GIVEN the `Pending` `Repository` R1 with `verification_reason` `RegistrationFileMissing`, and the forge answers every read, also an anonymous one, with a `5xx` or no response in 10 seconds
- WHEN an owner's verification request sets `verification_requested_at` of R1 to 20:53:27Z and its update event arrives
- THEN the control plane SHALL send within 10 seconds one report for R1 with `result` `READ_FAILED`, `read_failure` `SERVER_ERROR` or `TIMEOUT`, and `verification_requested_at` 20:53:27Z
- AND R1 SHALL have `last_checked_at` set, `last_check_reason` `ForgeUnavailable`, `verification_request_answered_at` equal to `last_checked_at`, and `verification_reason` `RegistrationFileMissing`
- AND the control plane SHALL import nothing at a new verified commit in that pass

#### Scenario: CTRL-CORE-06.31 -- A rate limit is not a credential failure

- GIVEN the `Pending` `Repository` R1 and the `Pending` `Repository` R2
- AND the platform credential works, and the forge answers the read of R1 with `429` and `Retry-After` `600`
- AND the forge rejects the platform credential with `401`, and answers the anonymous retry of the read of R2 with `403` and `X-RateLimit-Remaining` `0`
- WHEN a verification pass runs for each one, each on a control plane with no rate-limit backoff and no earlier rejected credential
- THEN the report of R1 SHALL have `read_failure` `RATE_LIMITED`, and R1 SHALL get `last_check_reason` `ForgeUnavailable`
- AND the report of R2 SHALL have `read_failure` `CREDENTIAL_REJECTED`, and R2 SHALL get `last_check_reason` `ForgeCredentialRejected`
- AND a pass of R2 that starts in the backoff, while the platform credential still counts as rejected, SHALL report `read_failure` `CREDENTIAL_REJECTED` with `failed_read` `NONE`

#### Scenario: CTRL-CORE-06.32 -- A rejected credential is counted and logged once each 10 minutes

- GIVEN OTLP metrics are enabled, and the forge rejects the platform credential with `401` and answers the anonymous retries with `200`
- WHEN the control plane makes 30 verification and import reads in 5 minutes
- THEN `hypershell_forge_read_failures_total{reason="credential_rejected"}` SHALL increase by 30
- AND the control plane SHALL log exactly one `WARN` line that names `HYPERSHELL_GITHUB_TOKEN_FILE` and contains no token
- AND no metric attribute or probe fact SHALL contain a token, a URL, a repository name, or a `Repository` ID
- AND after the token file holds a token that the forge accepts, the next pass SHALL send that token and SHALL NOT count a failure

#### Scenario: CTRL-CORE-06.33 -- A check-time event causes no forge read

- GIVEN the `Verified` `Repository` R1, and the report of a drift re-check changed only its `last_checked_at`
- WHEN the update event of that change arrives on the `WatchRepositories` stream
- THEN the reconciler SHALL make no forge read, no import, and no report for that event

#### Scenario: CTRL-CORE-06.34 -- The first pass answers a request sent before a restart

- GIVEN the `Pending` `Repository` R1 with `verification_requested_at` 20:53:27Z and no `verification_request_answered_at`, because the control plane restarted before it answered the request
- WHEN the control plane starts and the first event of R1 arrives on the `WatchRepositories` stream
- THEN the reconciler SHALL make a verification pass that skips the cached pull request search
- AND its report SHALL carry `verification_requested_at` 20:53:27Z, so that the API server records the answer
- AND a `Repository` whose `verification_request_answered_at` is not earlier than its `verification_requested_at` SHALL get a report without `verification_requested_at`

#### Scenario: CTRL-CORE-06.35 -- A deleted Repository gets no control-plane write

- GIVEN the `Verified` `Repository` R1, which imported the `SandboxTemplate` `st-1`, and an import pass of R1 is in progress
- WHEN an owner deletes R1, and the API server removes `st-1` and R1 (PLAT-DATA-46)
- THEN the control plane SHALL make no prune, no import write, no report, and no forge read for R1 after the delete event
- AND an import write of the pass in progress that the API server refuses because R1 was deleted SHALL end the pass without a retry and without a `status` write

#### Scenario: CTRL-CORE-06.36 -- A drift listing that misses a live Repository keeps its state

- GIVEN the `Repository` R1, which the reconciler has seen
- WHEN a periodic drift re-check lists no R1, and a read of R1 by its ID finds it
- THEN the reconciler SHALL keep its state for R1
- AND it SHALL drop that state only after a read of R1 returns `NotFound`

#### Scenario: CTRL-CORE-06.37 -- The import records the file of each resource

- GIVEN the `Verified` `Repository` R1 whose `.hypershell/kustomization.yaml` at the verified commit C1 lists `gateway.yaml` and the local base `base/platform`, and `.hypershell/base/platform/kustomization.yaml` lists `ci-trust.yaml`
- WHEN the reconciler imports R1 at C1
- THEN the create of the `Gateway` SHALL carry `source_path` `.hypershell/gateway.yaml`, and the create of the `CITrust` SHALL carry `source_path` `.hypershell/base/platform/ci-trust.yaml`
- AND neither request SHALL carry the annotation `config.kubernetes.io/origin`
- AND a second pass over C1 SHALL make no write
- AND when commit C2 only moves `base/platform/ci-trust.yaml` to `ci-trusts/main.yaml` (and changes the two kustomizations to match), and a report verifies C2, the reconciler SHALL update the `CITrust` with `source_path` `.hypershell/ci-trusts/main.yaml` and the commit C2, and SHALL make no write for the `Gateway`

#### Scenario: CTRL-CORE-06.38 -- A failed content read is written to the status once

- GIVEN the `Repository` R1 has `import_allowed` `true`, and the forge returns no file under the path that its `import_source` selects
- WHEN the reconciler runs a pass for R1
- THEN it SHALL write the `status` of R1 once, through the status-only `UpdateRepository` of SEC-RBAC-38, as the one content line of PLAT-PSA-27 (`Repository: import_error: fetch failed ...`), and SHALL make no other API write
- AND it SHALL NOT record the pass as a successful import, so the next pass reads the content again (PLAT-PSA-27, "Re-evaluation")
- AND a next pass that fails in the same way SHALL NOT write the `status` of R1
- AND a pass for which a forge rate limit postpones the read SHALL NOT write the `status` of R1
- AND when a pass imported commit C1 of R1 with no report before the failed pass, a later periodic pass whose branch head is C1 again and whose read succeeds SHALL read the content in full and SHALL write the value of that pass, the empty string when it finds no report

### Requirement: CTRL-CORE-14 -- Import Writer Maps Gateway Placement

When the `RepositoryReconciler` imports a `Gateway`, the import writer SHALL map the
rendered Gateway spec's `placement` into the gRPC create request, so a declarative
late-bound Gateway (one that declares a placement selector and no `cluster_id`)
imports successfully under the exactly-one-of create contract defined in
[`data-model.spec.md`](./data-model.spec.md) ("Requirement: Gateway Placement and
Late Binding") and [`gateway-provision-placement.spec.md`](../web-console/gateway-provision-placement.spec.md)
(WEB-PLC-01, WEB-PLC-07). Mapping the `cluster_id` alone is NOT sufficient: a late-bound
manifest sets no `cluster_id`, so an import that omits `placement` renders a create
with neither field, which the API server rejects.

The import writer SHALL:

- Read the rendered Gateway spec's `placement`. When `placement` declares a
  `selector` (a list of ManagedCluster capability labels), the writer SHALL build a
  `GatewayPlacementIntent` whose `capability_selector` (`CapabilitySelectorPlacement`)
  carries that selector list. The proto contract is `GatewayPlacementIntent`
  (`placement` field `18` on `CreateGatewayRequest`) in
  `components/api-server/proto/hypershell/v1/gateways.proto`.
- On CREATE, supply EXACTLY ONE of `cluster_id` (pinned) or `placement` (late-bound):
  a rendered spec that declares a `cluster_id` sends that `cluster_id` and no
  `placement`; a rendered spec that declares a `placement` and no `cluster_id` sends
  that `placement` and an empty `cluster_id`. The API server SHALL reject an
  import create that pins by `cluster_id` or requires a `managed-cluster/` or
  `purpose/` label (SEC-RBAC-34.04), so a manifest SHOULD declare a capability
  `placement` selector.
- Treat a late-bound Gateway's server-assigned `cluster_id` as NOT drift. The API
  server resolves a late-bound Gateway's placement and assigns a `cluster_id`
  server-side, and that assigned value is not carried by the rendered manifest. For a
  LATE-BOUND rendered Gateway (a `placement` and no `cluster_id`), the writer SHALL
  exclude `cluster_id` from the idempotency (no-op) comparison and SHALL NOT reassign
  `cluster_id` on update, so re-importing an unchanged late-bound manifest makes no
  write even after the Gateway binds to a cluster. The PINNED path SHALL keep
  comparing and sending `cluster_id` unchanged.
- Set `placement` only at CREATE. The gRPC `UpdateGatewayRequest` carries no
  `placement` field and the Gateway gRPC read surface exposes no `placement`, so the
  import SHALL NOT diff or mutate a Gateway's placement after create; server-side late
  binding re-resolves the already-persisted placement whenever the eligible-cluster
  set changes.
- Report a malformed placement. When a rendered Gateway declares a `placement` block
  that is not a non-empty `selector` list, the writer SHALL
  fail the import of that Gateway with an error that names the problem, rather than
  send a create with neither `cluster_id` nor `placement`, so the cause is clear
  instead of surfacing only as the api-server's generic exactly-one-of rejection. The
  error SHALL be collected like any other per-resource import error and SHALL NOT
  abort the rest of the import.

#### Scenario: CTRL-CORE-14.01 -- Import of a malformed placement fails with a clear cause

- GIVEN a `.hypershell` Gateway manifest whose `placement` declares no non-empty `selector` list
- WHEN the import writer reconciles that Gateway
- THEN it SHALL report an error that names the malformed placement and SHALL NOT send a create or update for that Gateway
- AND the error SHALL be collected so the rest of the import still runs

#### Scenario: CTRL-CORE-14.02 -- Import of a late-bound Gateway maps the capability selector

- GIVEN a `.hypershell` Gateway manifest with `placement.selector = ["network/public", "provider/ibm"]` and no `cluster_id`
- WHEN the import writer creates the Gateway over the gRPC write path
- THEN the `CreateGatewayRequest` SHALL carry a `placement` with `capability_selector.selector = ["network/public", "provider/ibm"]` and no `cluster_id`
- AND the API server SHALL late-bind the Gateway to a matching `ManagedCluster`, or create it `Pending` with an awaiting-placement status when none matches

#### Scenario: CTRL-CORE-14.04 -- Import of a pinned Gateway is unchanged

- GIVEN a `.hypershell` Gateway manifest with an explicit `cluster_id`
- WHEN the import writer creates the Gateway
- THEN the `CreateGatewayRequest` SHALL carry that `cluster_id` and SHALL NOT carry a `placement`

#### Scenario: CTRL-CORE-14.05 -- Re-import of a bound late-bound Gateway is a no-op

- GIVEN a late-bound Gateway the API server has resolved and assigned a `cluster_id`, whose `.hypershell` manifest still declares only a `placement` and no `cluster_id`
- WHEN the import reconciles that Gateway again with no other field changed
- THEN the writer SHALL NOT treat the server-assigned `cluster_id` as drift and SHALL make no create or update write

### Requirement: CTRL-CORE-15 -- Import Omits Platform-Managed Gateway Fields

The declarative `.hypershell` import is a NON-privileged writer of Gateway desired
state: an import write authenticates as the control plane but carries user-authored git
content. For Gateway field policy it is therefore treated exactly like a direct user and
is restricted to `name` + placement, per
[`data-model.spec.md`](./data-model.spec.md) ("Requirement: Gateway Field Ownership and
Write Policy", PLAT-DATA-23) and
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) ("Requirement:
Gateway Field Write Policy", SEC-RBAC-18).

When the `RepositoryReconciler` imports a `Gateway`, the import writer SHALL:

- Send ONLY `name` and placement (the `cluster_id` or `placement` mapping of
  CTRL-CORE-14) in the gRPC create. It SHALL NOT send any platform-managed field
  (`image`, `supervisor_image`, `server_dns_names`, `oidc`, `route`, `tls_mode`,
  `service_type`, `external_dns`, `credential_driver`, `dev_build`,
  `dev_build_metadata`), so an imported Gateway carries the same writable surface as a
  direct user create.
- Validate the rendered manifest BEFORE writing: when a `.hypershell` Gateway manifest
  declares any platform-managed field, the writer SHALL fail the import of that Gateway
  with a clear error that names the field ("field `<x>` is platform-managed and cannot
  be declared in a `.hypershell` Gateway manifest"), rather than silently dropping it.
  This surfaces the git author's mistake early; the server-side rejection (SEC-RBAC-18)
  is the authoritative backstop even if the writer is bypassed. The error SHALL be
  collected like any other per-resource import error and SHALL NOT abort the rest of
  the import.

#### Scenario: CTRL-CORE-15.01 -- Manifest declaring a platform-managed field fails the import

- GIVEN a `.hypershell` Gateway manifest that declares `image` (or `oidc`, `route`, `tls_mode`, etc.)
- WHEN the import writer reconciles that Gateway
- THEN it SHALL fail that Gateway's import with an error naming the platform-managed field
- AND SHALL NOT send a create or update that carries the field
- AND the error SHALL be collected so the rest of the import still runs

#### Scenario: CTRL-CORE-15.02 -- A valid import sends only name and placement

- GIVEN a `.hypershell` Gateway manifest that declares only `name` and a `placement` selector
- WHEN the import writer creates the Gateway
- THEN the `CreateGatewayRequest` SHALL carry only `name` and the mapped `placement`, and no platform-managed field

### Requirement: CTRL-CORE-16 -- Explicit Cluster Platform Configuration

The control plane SHALL read its host platform from the required
`HYPERSHELL_CLUSTER_PLATFORM` deployment setting. The accepted values are
`openshift` and `kubernetes`. The setting has no default.

The configured platform SHALL determine platform-specific pod security and SCC
integration (OSG-CORE-14). Discovery SHALL determine feature dependency availability
(CTRL-CORE-18, CTRL-CORE-19).

The control plane SHALL validate required deployment configuration before starting
its reconciliation machinery. Configuration errors SHALL identify the setting and
accepted values, and startup SHALL exit non-zero on invalid configuration. API
dependency availability is handled during reconciliation (CTRL-CORE-17).

Every HyperShell-owned deployment path SHALL supply the setting explicitly:

| Deployment | `HYPERSHELL_CLUSTER_PLATFORM` |
|---|---|
| Fleet GitOps hub and spoke controllers | `openshift` |
| OpenShift application and ephemeral PR/E2E manifests | `openshift` |
| Kind/local Kubernetes manifests | `kubernetes` |

#### Scenario: CTRL-CORE-16.01 -- OpenShift platform configuration

- GIVEN `HYPERSHELL_CLUSTER_PLATFORM=openshift`
- WHEN the control plane reconciles a gateway
- THEN it SHALL apply OpenShift pod security and SCC integration (OSG-CORE-14)
- AND it SHALL use dependency discovery to check the APIs required by each feature

#### Scenario: CTRL-CORE-16.02 -- Kubernetes platform configuration

- GIVEN `HYPERSHELL_CLUSTER_PLATFORM=kubernetes`
- WHEN the control plane reconciles a gateway
- THEN it SHALL render the gateway chart's configured Kubernetes pod security context (OSG-CORE-14.03)

#### Scenario: CTRL-CORE-16.03 -- Invalid platform value

- GIVEN `HYPERSHELL_CLUSTER_PLATFORM=openstack`
- WHEN the control plane validates deployment configuration
- THEN it SHALL report a configuration error naming the setting and its accepted values
- AND startup SHALL exit non-zero

#### Scenario: CTRL-CORE-16.04 -- Required platform configuration validation

- GIVEN deployment configuration omits the required `HYPERSHELL_CLUSTER_PLATFORM` setting
- WHEN the control plane validates deployment configuration
- THEN it SHALL report a configuration error naming the required setting
- AND startup SHALL exit non-zero

### Requirement: CTRL-CORE-17 -- Controller Startup Independent of API Discovery

With valid deployment configuration, the control plane SHALL start its health
reporting, watch streams, and reconciliation/retry machinery independently of API
dependency availability. Reconciliation SHALL handle dependency errors through the
per-feature states and retries defined in CTRL-CORE-18 and CTRL-CORE-19.

For partial discovery results, the control plane SHALL retain successful results
for unaffected groups and continue work whose prerequisites are available.
Dependency refresh SHALL allow the running controller to resume affected work
when an API becomes available.

#### Scenario: CTRL-CORE-17.01 -- Startup with partial discovery

- GIVEN valid deployment configuration
- AND discovery returns a stale-group error for `projectcalico.org/v3`
- AND cert-manager and Gateway API discovery succeed
- WHEN the control plane starts
- THEN it SHALL open its watch streams and report process health
- AND it SHALL reconcile gateway features using their available dependencies

#### Scenario: CTRL-CORE-17.02 -- Startup with an unavailable feature dependency

- GIVEN valid deployment configuration
- AND the Gateway API group is unreachable
- WHEN the control plane starts
- THEN it SHALL run its reconciliation machinery and report process health
- AND it SHALL report Gateway API availability as unknown/unavailable
- AND it SHALL retry dependent work as defined in CTRL-CORE-19

### Requirement: CTRL-CORE-18 -- Shared, Refreshable Dependency Discovery

Exposure setup, gateway provisioning, health checks, and managed-cluster
reconciliation SHALL use a consistent shared dependency-discovery contract.
It SHALL report a state for each required group/version/resource:

- **present**: successful discovery confirms the resource exists.
- **confirmed absent**: successful discovery confirms the resource is absent.
- **unknown/unavailable**: transport, authorization, or stale-discovery errors
  prevent a current determination.

The discovery component SHALL refresh state with bounded retries and retain the
last successful result for each dependency. A partial discovery result SHALL
preserve successfully resolved groups while recording errors for failed groups.
Actual API operation failures SHALL be reported and retried by the affected
reconciliation work (CTRL-CORE-19).

#### Scenario: CTRL-CORE-18.01 -- Stale discovery produces unknown state

- GIVEN a discovery call returns a stale-group error for the queried group
- WHEN the control plane evaluates that dependency
- THEN it SHALL report the dependency as unknown/unavailable
- AND it SHALL refresh discovery with bounded retries

#### Scenario: CTRL-CORE-18.02 -- Successful discovery confirms absence

- GIVEN discovery succeeds and reports the `cert-manager.io` group absent
- WHEN the control plane evaluates the cert-manager dependency
- THEN it SHALL report cert-manager as confirmed absent

#### Scenario: CTRL-CORE-18.03 -- Dependency discovery recovers

- GIVEN the Gateway API dependency is unknown/unavailable
- WHEN a later discovery refresh confirms the required resources are present
- THEN the control plane SHALL report Gateway API as present
- AND the running controller SHALL resume dependent reconciliation work

#### Scenario: CTRL-CORE-18.04 -- Partial discovery preserves successful results

- GIVEN prior discovery confirmed Gateway API resources present
- WHEN a later discovery pass fails for an unrelated group
- THEN the control plane SHALL retain Gateway API's last successful result
- AND it SHALL record the unrelated group's discovery error separately

### Requirement: CTRL-CORE-19 -- Reconcile Features According to Their Dependencies

Each reconciliation operation SHALL check the specific APIs and resources it
requires, including `GRPCRoute` for Gateway API ingress.

- An unknown/unavailable dependency SHALL put affected work in a waiting/retryable
  state with bounded backoff.
- A confirmed-absent prerequisite SHALL produce a prerequisite condition identifying
  the resource to install, with periodic rechecks for its availability.
- Independent reconciliation work SHALL continue while a feature waits.
- Configured platform and ingress choices SHALL remain stable through dependency
  failures.
- Gateway provisioning SHALL succeed after the required security, certificate,
  workload, and configured ingress resources have been reconciled successfully.

Logs and existing status/provisioning conditions SHALL identify the affected
feature, required group/version/resource, error, and retry or prerequisite state
(OSG-HLTH-07). The controller SHALL report process health separately from feature
dependency status and recover dependent work during the same process lifetime.

#### Scenario: CTRL-CORE-19.01 -- Available dependencies permit gateway provisioning

- GIVEN discovery reports Calico stale while cert-manager and Gateway API resolve successfully
- WHEN the control plane reconciles a gateway
- THEN it SHALL provision its required security, certificate, workload, and ingress resources
- AND it SHALL record Calico's discovery error separately

#### Scenario: CTRL-CORE-19.02 -- Unavailable dependency produces a retryable condition

- GIVEN a gateway uses Gateway API ingress and the Gateway API group is unreachable
- WHEN the control plane reconciles the gateway
- THEN it SHALL mark route provisioning as waiting/retryable and retry with bounded backoff
- AND it SHALL keep independent reconciliation work running

#### Scenario: CTRL-CORE-19.03 -- Installing a prerequisite resumes reconciliation

- GIVEN successful discovery confirms cert-manager is absent
- WHEN the control plane reconciles a gateway requiring cert-manager
- THEN it SHALL report a prerequisite condition identifying cert-manager
- AND it SHALL continue independent reconciliation work
- AND after cert-manager is installed, the running controller SHALL reconcile the gateway's required resources and converge it to Running

### Requirement: CTRL-CORE-07 -- Watch Stream Liveness

A watch stream SHALL NOT be trusted to stay healthy merely because it has not
returned an error. A long-lived stream can go silent -- deliver neither events
nor an error -- when an intermediary (a Route, a load balancer, or the API
server event broker) drops the server-to-client flow of an otherwise idle
stream. A blocked receive on such a stream never reconnects, never re-lists, and
so stops reconciling without any visible failure. The control plane SHALL detect
this condition at two layers and recover from it without operator intervention.

At the connection layer, the control plane SHALL configure HTTP/2 keepalive on
the gRPC client connection it dials to the API server, so a wedged or half-open
connection surfaces as a transport error rather than an indefinite silent block.
The keepalive SHALL send a ping on an idle connection and SHALL permit the ping
while no stream is active, so a connection carrying only idle watch streams is
still probed. All watch streams multiplex over this one connection, so the
keepalive protects every stream.

The keepalive ping interval SHALL NOT be more aggressive than the API server's
gRPC keepalive enforcement policy. A client that pings an idle connection more
often than the server's minimum permitted interval is struck by the server and,
after a few strikes, receives a GOAWAY (`ENHANCE_YOUR_CALM`, `too_many_pings`)
that closes the shared connection and drops every watch stream. The connection
layer is only the backstop for a dead or half-open connection; detecting a stream
that stays open but goes silent is the idle watchdog's job, so the keepalive
interval does not need to be short.

At the stream layer, each watch stream SHALL run under an idle watchdog. When a
stream delivers no frame (neither a resource event, a heartbeat, nor an error)
for a configured maximum idle interval, the control plane SHALL cancel that
stream attempt and reconnect through the existing backoff path, rather than
remain blocked on the receive. Each received frame, resource event or heartbeat,
SHALL reset the watchdog. The idle interval SHALL be configurable through
`HYPERSHELL_WATCH_IDLE_TIMEOUT` (default `10m`).

A quiet stream SHALL stay open through server heartbeats rather than through a
long idle interval. The control plane SHALL ask the API server for heartbeat
frames on its watch streams, and the API server SHALL send one whenever a stream
has been quiet for its heartbeat interval, as defined in
[`watch-stream-heartbeats.spec.md`](./watch-stream-heartbeats.spec.md)
(CTRL-WHB-01 through CTRL-WHB-08). A heartbeat resets the watchdog and is never
dispatched as a resource event. An ordinarily quiet stream (for example, a
RoleBinding stream with no membership changes) therefore is not torn down or
re-seeded, while a stream whose server loop or send path has stopped goes silent
and is reconnected.

A reconnect caused by a keepalive failure or an idle-watchdog timeout SHALL be
treated like any other watch-stream disconnect: logged and retried with
exponential backoff, and SHALL re-run the stream's seed or resync on reconnect
so any state missed while the stream was silent is recovered.

#### Scenario: CTRL-CORE-07.01 -- Idle connection is kept alive

- GIVEN the control plane has dialed the API server and holds only idle watch streams
- WHEN no events flow for longer than the keepalive interval
- THEN the client SHALL send an HTTP/2 keepalive ping
- AND a connection that no longer carries traffic end-to-end SHALL surface as a transport error that the watchers retry with backoff

#### Scenario: CTRL-CORE-07.02 -- Silent stream is detected and reconnected

- GIVEN a watch stream that has stopped delivering events and heartbeats but has returned no error
- WHEN no frame arrives for the configured maximum idle interval
- THEN the control plane SHALL cancel the stream attempt and reconnect with backoff
- AND it SHALL re-run the stream's seed or resync so state missed during the silence is recovered

#### Scenario: CTRL-CORE-07.03 -- Active stream is not torn down

- GIVEN a watch stream that is delivering events within the configured idle interval
- WHEN each event resets the idle watchdog
- THEN the control plane SHALL NOT cancel the stream
- AND it SHALL continue to process events on the same stream

#### Scenario: CTRL-CORE-07.04 -- Quiet stream with heartbeats is not torn down

- GIVEN a watch stream with no resource events for longer than the configured idle interval
- AND the API server sends heartbeat frames on it more often than the idle interval (CTRL-WHB-03)
- WHEN each heartbeat resets the idle watchdog
- THEN the control plane SHALL NOT cancel, reconnect, or re-seed the stream
- AND it SHALL dispatch no resource event for the heartbeats (CTRL-WHB-07)

### Requirement: CTRL-CORE-08 -- Role Binding Resync

The assignment of a gateway's owner Keycloak client roles SHALL NOT depend solely
on a single long-lived `WatchRoleBindings` stream. The RoleBinding stream is
almost always idle (it sends an event only when a binding changes), so a single
missed or silently-dropped event would otherwise leave the gateway creator
without `openshell-admin` and `openshell-user`, and the gateway console would
refuse the user with `role 'openshell-user' required`. Unlike the gateway watch,
which re-lists its inventory on every reconnect to recover state the stream never
replays, the owner grant has no equivalent list-driven recovery path.

The control plane SHALL seed the RoleBinding reconciler from a `ListRoleBindings`
call, scoped to its own `cluster_id` (`managed-cluster-registration.spec.md`,
"Watch Stream Caller Binding"), on every `WatchRoleBindings` (re)connect, and
SHALL additionally re-list on a regular configurable interval while the stream is
connected. Each listed binding SHALL be reconciled through the same union
reconciliation as a live event (`gateway-access-management.spec.md`, GTW-ACC-02), so
the bound user's Keycloak client roles converge to the correct set. The resync
SHALL be idempotent: a binding whose roles are already assigned SHALL produce no
change.

Because a plain `ListRoleBindings` reports only surviving bindings, the resync
SHALL close the list-watch gap the same way the gateway watch does: it SHALL wait
for the watch subscription to be live before listing (so an event that fires
during the list is not lost), and it SHALL rely on the stream, not the list, to
deliver deletions. The resync restores missing assignments; it SHALL NOT be the
sole mechanism for revoking roles a deleted binding no longer backs.

#### Scenario: CTRL-CORE-08.01 -- Owner grant recovered after a missed create event

- GIVEN a gateway was created on this control plane's cluster and its `gateway:owner` RoleBinding exists
- AND the `WatchRoleBindings` stream never delivered the create event (it was silent)
- WHEN the control plane reconnects the stream, or the periodic resync interval elapses
- THEN the control plane SHALL list the role bindings for its cluster and reconcile the owner binding
- AND SHALL assign `openshell-admin` and `openshell-user` to the owner on the gateway's Keycloak client
- AND the gateway console SHALL no longer refuse the owner with `role 'openshell-user' required`

#### Scenario: CTRL-CORE-08.02 -- Resync is idempotent

- GIVEN every RoleBinding for this cluster is already reflected in Keycloak
- WHEN the periodic resync lists and reconciles them again
- THEN the control plane SHALL make no change to any user's Keycloak client roles

#### Scenario: CTRL-CORE-08.03 -- Resync does not run without the cluster filter

- GIVEN the control plane's registered `cluster_id` is empty
- WHEN the RoleBinding seed or resync attempts to list
- THEN it SHALL be refused rather than issue an unfiltered list (`managed-cluster-registration.spec.md`)

### Requirement: CTRL-CORE-20 -- CI Trust Resync

The realization of a `CITrust` SHALL NOT depend solely on a single long-lived
`WatchCITrusts` stream. The CITrust stream is almost always idle (it sends an
event only when a trust changes), so a `CITrust` that already exists when the
reconciler starts, or that predates the reconciler being enabled, would otherwise
never have its Keycloak artifacts realized: no per-trust group, no gateway
client-role binding, and no IdP advanced-group mapper (`ci-trust-ext-api.spec.md`,
PLAT-CITR-02). The CI identity would then authenticate but carry no gateway role,
and the gateway would reject it. This mirrors the gap that CTRL-CORE-08 closes for
RoleBindings.

The control plane SHALL seed the CITrust reconciler from a `ListCITrusts` call on
every `WatchCITrusts` (re)connect, and SHALL additionally re-list on a regular
configurable interval while the stream is connected. Each listed `CITrust` SHALL
be reconciled through the same idempotent realization path as a live event
(`ci-trust-ext-api.spec.md`, PLAT-CITR-02 and PLAT-CITR-09), so its per-trust
group, gateway client-role binding, and IdP advanced-group mapper converge. The
resync SHALL be idempotent: a `CITrust` whose artifacts are already realized SHALL
produce no change.

`CITrust` is a platform-scoped resource, so unlike the RoleBinding watch
(CTRL-CORE-08) the `WatchCITrusts` stream and the `ListCITrusts` seed take no
cluster filter. The list SHALL remain unfiltered by design. The per-trust reconcile
SHALL still skip a trust whose referenced `Gateway` belongs to another cluster, so
an unfiltered list does not cause a control plane to realize artifacts for a
gateway it does not own.

The resync SHALL close the list-watch gap the same way the gateway watch does: it
SHALL wait for the watch subscription to be live before listing, so an event that
fires during the list is not lost. Because a plain `ListCITrusts` reports only live
trusts, the seed and every resync SHALL also list the revocation-pending `CITrust`
tombstones of this control plane's cluster with `ListPendingCITrustRevocations`, and
SHALL queue each one as a delete (`ci-trust-ext-api.spec.md`, PLAT-CITR-29). A
deletion therefore completes even when its delete event was lost or the control plane
restarted. Every resync SHALL also run the sweep of orphaned CI trust artifacts
(`ci-trust-ext-api.spec.md`, PLAT-CITR-30).

#### Scenario: CTRL-CORE-20.01 -- Pre-existing trust realized on reconnect or resync

- GIVEN a `CITrust` whose referenced `Gateway` is in scope for this control plane already exists in the API server
- AND the `WatchCITrusts` stream never delivered its create event (it predated the reconciler or the event was missed)
- WHEN the control plane reconnects the stream, or the periodic resync interval elapses
- THEN the control plane SHALL list the CITrusts and reconcile this trust through the same realization as a live event
- AND SHALL realize its per-trust group, its gateway client-role binding, and its IdP advanced-group mapper (`ci-trust-ext-api.spec.md`, PLAT-CITR-02)
- AND an exchanged token for the trust's subject SHALL carry the granted gateway role

#### Scenario: CTRL-CORE-20.02 -- Resync is idempotent

- GIVEN every in-scope `CITrust` is already realized in Keycloak
- WHEN the periodic resync lists and reconciles them again
- THEN the control plane SHALL make no change to any group, client-role binding, or IdP mapper

#### Scenario: CTRL-CORE-20.03 -- Unfiltered list skips a trust for another cluster's gateway

- GIVEN the `ListCITrusts` seed returns a `CITrust` whose referenced `Gateway` is owned by a different cluster
- WHEN the control plane reconciles the listed trust
- THEN it SHALL skip that trust rather than realize artifacts for a gateway it does not own
- AND the unfiltered platform-scoped list SHALL still be issued, since `CITrust` carries no cluster filter

#### Scenario: CTRL-CORE-20.04 -- A lost delete event is recovered by the seed

- GIVEN a `CITrust` on a gateway of this control plane's cluster was deleted, and the `WatchCITrusts` stream never delivered its delete event
- WHEN the control plane reconnects the stream, or the periodic resync interval elapses
- THEN `ListPendingCITrustRevocations` SHALL return the trust's tombstone, and the control plane SHALL queue it as a delete
- AND the control plane SHALL revoke the trust's artifacts and finalize the deletion (`ci-trust-ext-api.spec.md`, PLAT-CITR-28, PLAT-CITR-29)

### Requirement: CTRL-CORE-21 -- CI Provider Resync

The realization of a `CIProvider` SHALL NOT depend solely on a single long-lived
`WatchCIProviders` stream. The CIProvider stream is almost always idle (it sends an
event only when a provider changes), so a `CIProvider` created once via gitops that
already exists when the reconciler starts, or that predates the reconciler being
enabled, would otherwise never have its Keycloak IdP adopted or realized and never
have its `status.idp_alias` written back (PLAT-CITR-01, PLAT-DATA-24). Every `CITrust`
that adopts that provider would then fail realization because the provider's IdP alias
was never resolved. This mirrors the gap that CTRL-CORE-20 closes for `CITrust` and
CTRL-CORE-08 closes for RoleBindings, and satisfies the seed-on-(re)connect contract
STD-RCON-05.

The control plane SHALL seed the CIProvider reconciler from a `ListCIProviders` call
on every `WatchCIProviders` (re)connect, and SHALL additionally re-list on a regular
configurable interval while the stream is connected. Each listed `CIProvider` SHALL be
reconciled through the same idempotent realization path as a live event (PLAT-CITR-01),
so its IdP is adopted or created and its `status.idp_alias` converges. The resync SHALL
be idempotent: a `CIProvider` whose IdP is already realized and whose status already
records the alias SHALL produce no change.

`CIProvider` is a platform-scoped resource that carries no gateway or cluster, so like
the `CITrust` watch (CTRL-CORE-20) the `WatchCIProviders` stream and the
`ListCIProviders` seed take no cluster filter. The list SHALL remain unfiltered by
design; any registered control plane MAY adopt the provider's IdP and write back its
status (`security/rbac-enforcement.spec.md`, SEC-RBAC-27).

Because a plain `ListCIProviders` reports only surviving providers, the resync SHALL
close the list-watch gap the same way the `CITrust` and gateway watches do: it SHALL
wait for the watch subscription to be live before listing (so an event that fires
during the list is not lost), and it SHALL rely on the stream, not the list, to
deliver deletions.

#### Scenario: CTRL-CORE-21.01 -- Pre-existing provider realized on reconnect or resync

- GIVEN a `CIProvider` created via gitops already exists in the API server
- AND the `WatchCIProviders` stream never delivered its create event (it predated the reconciler or the event was missed)
- WHEN the control plane reconnects the stream, or the periodic resync interval elapses
- THEN the control plane SHALL list the CIProviders and reconcile this provider through the same realization as a live event
- AND SHALL adopt or create its Keycloak IdP and write back `status.idp_alias` (PLAT-CITR-01)
- AND a `CITrust` that adopts this provider SHALL then resolve its IdP alias

#### Scenario: CTRL-CORE-21.02 -- Resync is idempotent

- GIVEN every `CIProvider` is already realized in Keycloak with its `status.idp_alias` recorded
- WHEN the periodic resync lists and reconciles them again
- THEN the control plane SHALL make no change to any IdP or to any provider status

### Requirement: CTRL-CORE-09 -- gRPC Transport Security

For ordinary controller watches, the control plane SHALL select gRPC transport credentials from `HYPERSHELL_GRPC_SERVER_ADDR`
at dial time, without a separate TLS-enable flag:

- The address is **in-cluster** (plaintext, `insecure.NewCredentials()`) when its host is
  `localhost` or a loopback IP, contains no dot at all (a bare Kubernetes Service short
  name such as `hypershell-api-server:9000`), ends with `.svc`, or contains `.svc.`
  (namespace-qualified Service names under any cluster domain, for example
  `hypershell-api-server.hypershell-system.svc.cluster.local:9000`). None of these names
  resolve outside their own cluster, so they are exactly as trustworthy as each other.
- Any other address is **external** (TLS, `credentials.NewTLS()` with the system trust store
  and standard hostname verification) -- for example
  `grpc.hyp0.infra.hypershell.app:443`, the passthrough Route address every control plane
  of a production hub dials, including the control plane co-located with that hub. See
  `hub-grpc-tls.spec.md` for the hub-side Route and certificate this depends on.

This is a dial-time classification of one address, not a global mode switch: a control plane
dials exactly one `HYPERSHELL_GRPC_SERVER_ADDR` for its lifetime, so no additional
configuration knob is introduced. In-cluster plaintext addresses are a development
convenience for environments whose api-server runs with gRPC TLS disabled (Kind,
`make openshift-up` namespaces); a production hub's gRPC listener is TLS-only.

A TLS handshake failure (invalid or expired certificate, hostname mismatch) SHALL be treated
like any other watch-stream connection failure: logged and retried with exponential backoff,
not fatal. It is not fail-closed the way missing `managed-cluster-registrar` is (see
`managed-cluster-registration.spec.md`), since a certificate renewal on the hub should not
require an operator to restart the control plane.

Service inventory and policy synchronization use a separate connection to the
same API server address. OSG-SVCX-15 requires hybrid TLS for that connection
even for an in-cluster address. The development plaintext rule does not apply
to service exposure.

#### Scenario: CTRL-CORE-09.01 -- In-cluster address dials plaintext

- GIVEN `HYPERSHELL_GRPC_SERVER_ADDR=hypershell-api-server.hypershell-system.svc.cluster.local:9000`
- WHEN the control plane dials the gRPC connection
- THEN it SHALL use `insecure.NewCredentials()`

#### Scenario: CTRL-CORE-09.02 -- Namespace-qualified Service address dials plaintext

- GIVEN `HYPERSHELL_GRPC_SERVER_ADDR=hypershell-api-server.hypershell-system.svc:9000`
- WHEN the control plane dials the gRPC connection
- THEN it SHALL use `insecure.NewCredentials()`

#### Scenario: CTRL-CORE-09.03 -- Bare Service short name dials plaintext

- GIVEN `HYPERSHELL_GRPC_SERVER_ADDR=hypershell-api-server:9000`
- WHEN the control plane dials the gRPC connection
- THEN it SHALL use `insecure.NewCredentials()`

#### Scenario: CTRL-CORE-09.04 -- External address dials TLS

- GIVEN `HYPERSHELL_GRPC_SERVER_ADDR=grpc.hyp0.infra.hypershell.app:443`
- WHEN the control plane dials the gRPC connection
- THEN it SHALL use `credentials.NewTLS()` with standard certificate and hostname verification

#### Scenario: CTRL-CORE-09.05 -- Control plane completes handshake against an external TLS endpoint

- GIVEN a control plane configured with an external `HYPERSHELL_GRPC_SERVER_ADDR`
- AND the hub api-server presents a valid certificate for that hostname
- WHEN the control plane opens `WatchGateways`
- THEN the TLS handshake SHALL complete
- AND the watch stream SHALL deliver events identically to an in-cluster plaintext connection

#### Scenario: CTRL-CORE-09.06 -- TLS handshake failure retries, does not exit

- GIVEN a control plane configured with an external `HYPERSHELL_GRPC_SERVER_ADDR`
- AND the hub's certificate is expired or does not match the configured hostname
- WHEN the control plane attempts to open a watch stream
- THEN the connection attempt SHALL fail
- AND the control plane SHALL log the error and retry with exponential backoff
- AND it SHALL NOT exit the process

### Requirement: CTRL-CORE-10 -- Gateway Reconciliation

The control plane SHALL reconcile Gateway resources assigned to its own `cluster_id` into Kubernetes Deployments, Services, ConfigMaps, and supporting resources on the cluster it runs in, using its in-cluster credentials. It SHALL NOT hold or use credentials for any other cluster. Full provisioning details are defined in the [gateway sub-specs](./openshell-gateway.spec.md).

A late-bound Gateway that is not yet placed (empty `cluster_id`, see [`data-model.spec.md`](./data-model.spec.md), "Requirement: Gateway Placement and Late Binding") is not assigned to any cluster and SHALL NOT be reconciled by any control plane: it is not delivered on any `cluster_id`-filtered watch stream until the API server assigns it a `cluster_id`. Once the API server resolves placement and assigns a `cluster_id`, the gateway appears on the owning cluster's watch stream and is reconciled exactly like a pinned gateway.

Because placement can assign a selector-matched Gateway to any matching cluster and `cluster_id` is then immutable, a Gateway that carries gateway-scoped federation (a `CITrust`) realizes that federation only on its assigned cluster's control plane; the fleet SHALL therefore enable CI federation on every cluster a CITrust-backed Gateway's selector can match (see [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) PLAT-CITR-13/PLAT-CITR-14).

#### Scenario: CTRL-CORE-10.01 -- Late-bound Gateway reconciled after placement is assigned
- GIVEN a `Pending` Gateway with an empty `cluster_id` whose placement selector matched no cluster
- WHEN the API server later assigns this control plane's `cluster_id` to it after a matching cluster registers
- THEN the gateway SHALL appear on this control plane's watch stream
- AND the reconciler SHALL provision it like any newly created gateway

#### Scenario: CTRL-CORE-10.02 -- New Gateway Created
- GIVEN a new Gateway resource with this control plane's `cluster_id` appears via the watch stream
- WHEN the reconciler processes it
- THEN it SHALL create the corresponding K8s resources on this cluster:
  - A per-gateway PostgreSQL database and role on the gateway database server (admin credentials read from the mounted Secret) and the tenant credentials Secret - see [database spec](./openshell-gateway-database.spec.md)
  - cert-manager Issuer and Certificate resources for TLS - see [TLS spec](./openshell-gateway-tls.spec.md)
  - JWT key generation Job (`openshell-gateway-certgen`)
  - Gateway Deployment, Service, ServiceAccounts, Roles, RoleBindings, ConfigMap
  - GRPCRoute and BackendTLSPolicy (when `route` field is set) - see [routing spec](./openshell-gateway-routing.spec.md)
  - OIDC configuration in gateway.toml (when `oidc.issuer` is set) - see [OIDC spec](./openshell-gateway-oidc.spec.md)
- AND set the Gateway's `phase` to `Provisioning` while applying manifests, and to `Running` only after the `openshell-gateway` Deployment is observed Ready - see [health spec](./openshell-gateway-health.spec.md)

### Requirement: CTRL-CORE-11 -- Gateway Database Admin Credentials

The control plane SHALL read the gateway database server's administrative connection from the Secret mounted at `GATEWAY_DATABASE_ADMIN_DIR` (default `/etc/hypershell/gateway-database`), SHALL validate the mounted files at startup and refuse to start when they are invalid, and SHALL NOT model the database server as an API resource. There is no database reconciler: per-gateway databases are provisioned and cleaned up by the GatewayReconciler.

#### Scenario: CTRL-CORE-11.01 -- Controller starts with valid admin credential files
- GIVEN the admin Secret is mounted with `host`, `port`, `user`, `password` and a PEM `sslrootcert`
- WHEN the control plane starts
- THEN it SHALL validate the files without connecting to the server
- AND it SHALL serve watch streams for Gateways, ManagedClusters, RoleBindings, AgentRuntimes and Repositories

#### Scenario: CTRL-CORE-11.02 -- Controller refuses to start on invalid admin credential files
- GIVEN a required admin credential file is missing, or `sslmode` is present with a value other than `verify-full`
- WHEN the control plane starts
- THEN it SHALL log a fatal error naming the file and exit non-zero

See [database spec](./openshell-gateway-database.spec.md) for full provisioning details.

### Requirement: CTRL-CORE-12 -- Resource Cleanup

When a Gateway is deleted, the control plane SHALL clean up all associated Kubernetes resources on its cluster.

#### Scenario: CTRL-CORE-12.01 -- Gateway Deletion
- GIVEN a Gateway deletion event from the watch stream
- WHEN the reconciler processes it
- THEN it SHALL delete all K8s resources associated with that Gateway
- AND confirm cleanup completion

### Requirement: CTRL-CORE-13 -- Status Synchronization

The control plane SHALL continuously reconcile the `phase` and `status` fields of Gateway resources in the API server to reflect actual cluster state, even after a Gateway has reached `Running`. The provisioning gate that prevents redundant re-provisioning SHALL NOT suppress these health updates, and SHALL gate re-application on convergence (`observed_generation == generation`) rather than on `phase`, so that a desired-spec change falls through the gate and triggers re-application regardless of phase. Full lifecycle semantics are defined in the [health spec](./openshell-gateway-health.spec.md).

#### Scenario: CTRL-CORE-13.01 -- Gateway Health Check
- GIVEN a Gateway with `phase` `Running` on this cluster
- WHEN the control plane observes its `openshell-gateway` Deployment health
- THEN it SHALL update the Gateway's `status` in the API server
- AND set `phase` to `Degraded` when ready replicas fall below desired
- AND set `phase` back to `Running` when the workload recovers

#### Scenario: CTRL-CORE-13.02 -- Spec Change to a Running Gateway
- GIVEN a converged Gateway with `phase` `Running` (`observed_generation == generation`)
- WHEN its desired spec changes and the API server advances `generation`
- THEN the control plane SHALL re-apply the gateway manifests despite the `Running` phase
- AND set `observed_generation` to the applied `generation` upon success

---

### Requirement: CTRL-CORE-22 -- Policy Bundle Reconcile and Event Ingest

The control plane SHALL distribute platform gateway policies to the interceptor
sidecars and ingest their audit events, implementing the enforcement architecture of
[`platform-gateway-policy.spec.md`](./platform-gateway-policy.spec.md) (PLAT-PGP-12,
PLAT-PGP-15). It SHALL:

- Watch `PlatformGatewayPolicy` records and the `PlatformPolicySettings` singleton on
  the existing gRPC watch stream (CTRL-CORE-02) and resync them periodically, as it
  does for CI kinds (CTRL-CORE-20, CTRL-CORE-21).
- Take the fleet sandbox defaults only from `PlatformPolicySettings` (PLAT-PGP-08):
  validate bundles against them and pass them to every interceptor sidecar as
  environment variables. The controller SHALL have no defaults configuration of its
  own and SHALL use no built-in fallback: until settings with defaults are received
  it SHALL write no bundle and render no sidecar, and the gateway reconcile SHALL
  retry, so protected RPCs fail closed (PLAT-PGP-12).
- Roll gateways on a fleet-defaults change (PLAT-PGP-08): record the defaults hash
  in each bundle and on the gateway pod template annotation
  `hypershell.redhat.io/policy-defaults-hash`; when the received hash changes,
  re-enqueue every known gateway through the existing gateway reconcile queue,
  whose worker count bounds concurrent upgrades. A converged gateway whose rendered
  hash differs from the current one SHALL pass the generation gate as drift, as a
  destination-trust change does, and be re-rendered; a matching hash SHALL leave it
  untouched.
- Before the Helm install or upgrade of a gateway with the interceptor, and after
  its namespace and the sidecar's bundle-reader Role exist, write that gateway's
  current bundle with update-or-create, using the same build and write code as the
  periodic bundle reconcile (PLAT-PGP-12.03). When the bundle cannot be built (for
  example the settings carry no fleet defaults), the gateway reconcile SHALL fail
  and retry rather than deploy a sidecar that would fail closed.
- Build a per-gateway **policy bundle** (revision hash, Cedar schema version, an
  enforced set and an audit-only set with effective modes resolved, `@id`
  attribution, and per-policy `userMessage` and `documentationUrl`) and write it to
  a ConfigMap (for example `hypershell-policy-bundle`) in the gateway namespace with
  update-or-create, labeled with the gateway id and the bundle schema version. This
  write does not go through Helm, so the gateway reconciler's convergence gate
  (CTRL-CORE-13) does not apply and a policy change does not restart the gateway.
- Write each managed gateway's sidecar-applied bundle revision and policy
  condition (`Applied`, `Pending`, `Unsupported`) as that gateway's rollout entry
  (PLAT-PGP-22) through the status-only write-back (mirroring CTRL-CORE-13 and
  SEC-RBAC-27). Each entry SHALL carry the true total count of non-compliant
  running sandboxes in its own field and a sorted sample of at most 20 of their
  names (PLAT-PGP-16); a change in the count alone is a change of the entry. The
  watched policy carries no rollout entries, so the control plane
  SHALL remember the entries it wrote and SHALL send an entry only when it differs
  from the entry it last wrote; after a restart it MAY send every entry once. It
  SHALL send at most 100 entries in one request and SHALL write entries only for
  gateways it manages. The api-server removes the entries of a deleted gateway and
  of a gateway that the policy no longer targets (PLAT-PGP-22, GTW-DEL-11).
- Host the in-cluster gRPC endpoint `ReportPolicyEvents`: it SHALL verify the
  reporting sidecar's projected service-account token with `TokenReview`, reject an
  event whose token namespace does not belong to the reporting gateway, and forward
  accepted events to the api-server under the control plane's own registered identity
  (SEC-RBAC-32). Events carry a sidecar-generated id, so a retry is idempotent.
- Run the interceptor sidecar with the controller's own image digest, read from its
  own Pod status, so the sidecar and the controller always run the same build
  (PLAT-PGP-09).

Reconcile SHALL be idempotent and re-entrant per the reconciliation contract
(STD-RCON-02): a repeated reconcile of unchanged policies SHALL converge to the same
ConfigMap without a spurious revision bump.

#### Scenario: CTRL-CORE-22.01 -- Bundle Written Without a Helm Roll

- GIVEN a change to a `PlatformGatewayPolicy` targeting a gateway
- WHEN the control plane reconciles it
- THEN it SHALL write a new bundle revision to the gateway-namespace ConfigMap with update-or-create
- AND it SHALL NOT trigger a Helm upgrade or a gateway restart

#### Scenario: CTRL-CORE-22.02 -- Event Ingest Is Namespace-Checked and Idempotent

- GIVEN a sidecar reports a policy audit event with a projected service-account token
- WHEN the control plane receives it
- THEN it SHALL verify the token with `TokenReview` and reject an event whose namespace does not belong to the reporting gateway
- AND it SHALL forward an accepted event under its registered identity, storing one row per sidecar-generated id on retry

#### Scenario: CTRL-CORE-22.03 -- Applied Revision Copied Into Status

- GIVEN a sidecar has applied a bundle revision
- WHEN the control plane observes the applied revision
- THEN it SHALL write the revision and condition as the gateway's rollout entry through the status-only write-back
- AND an unchanged entry SHALL NOT be sent again

#### Scenario: CTRL-CORE-22.04 -- Defaults Come From Settings, Never From a Fallback

- GIVEN `PlatformPolicySettings` carrying fleet defaults with CPU request `700m`
- WHEN the control plane builds a bundle and renders a gateway's interceptor sidecar
- THEN the bundle SHALL be validated against `700m` and the sidecar environment SHALL carry `700m`
- AND when the settings carry no defaults it SHALL write no bundle and render no sidecar

#### Scenario: CTRL-CORE-22.05 -- A Defaults Hash Change Is Drift Past the Generation Gate

- GIVEN converged gateways, one `Running`, rendered with the defaults hash of `500m`, and a deleted gateway
- WHEN the received settings change the accepted defaults to `700m`
- THEN the control plane SHALL re-enqueue every live gateway once, not the deleted one, through the gateway reconcile queue
- AND each reconcile SHALL pass the generation gate because the rendered hash differs, while a gateway already at the new hash SHALL be a no-op
- AND the bundle SHALL record the `700m` defaults and their hash

#### Scenario: CTRL-CORE-22.06 -- The Bundle Is Written Before the Gateway Apply

- GIVEN a gateway with the interceptor that is being created or rolled
- WHEN the control plane reconciles it
- THEN it SHALL write the gateway's current bundle ConfigMap, after the bundle-reader Role and before any Helm write
- AND when the bundle cannot be built it SHALL fail the reconcile with a retryable error and SHALL NOT run the Helm apply

## Known Limitations

- **Service-account provisioner is hub-local.** The API server reaches the internal OpenShellGatewayServiceAccount provisioner at one in-cluster address, so only the control plane co-located with the hub can serve it. Gateways hosted on a remote cluster cannot yet have service accounts provisioned; see the Non-Goals of `hub-grpc-tls.spec.md`.

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| gRPC watch streams (not polling) | Real-time event delivery, efficient resource usage |
| Separate module from API server | Independent lifecycle, separate deployment |
| No controller-runtime dependency | Lightweight, custom reconciliation without CRD overhead |
| Every control plane is a registered spoke; no single-cluster mode | One code path and one deployment shape. The hub's co-located control plane exercises registration, cluster filtering, authenticated watches, and TLS on every hub and in every development environment, so those paths are tested continuously instead of only at the first remote spoke. An unfiltered mode would also make server-side enforcement of cluster scoping impossible, because the server could not tell an unidentified hub controller from a misbehaving spoke. |
| Cluster identity is resolved by registration, never configured | A configured cluster id can drift from the record the hub holds, and a copy-pasted value silently makes two control planes fight over one cluster. Registration ties the id to the OIDC subject, which the hub can verify. |
| One OIDC client per control plane | The JWT `sub` is the registration key and the identity the watch-stream binding checks. Sharing a client across control planes would collapse them into one subject and break both. |
| One control plane per cluster, in-cluster credentials only | No hub holds a spoke kubeconfig, so a compromised hub cannot reach into spokes and a spoke keeps reconciling its own gateways while the hub is unreachable. Matches the platform GitOps pull model in `global-architecture.spec.md`. |
| Transport security inferred from the dial address, not a separate `HYPERSHELL_GRPC_TLS` flag | The address already tells you whether the hop leaves the cluster. A second flag could drift from the address (TLS off against an external host, or on against an in-cluster one) with no compile-time or admission check to catch it. |
| TLS handshake failure retries like any other disconnect, rather than exiting | A control plane should tolerate a hub certificate renewal without operator intervention. Contrast with the `managed-cluster-registrar` 403 and the name-conflict 409, which are fail-closed because retrying truly cannot help. |
| AgentRuntime effective cluster resolved server-side, not client-side | An `AgentRuntime` may omit `cluster_id` and derive placement from its Gateway. If each control plane resolved placement and filtered client-side, every control plane would receive every AgentRuntime and the cluster scoping could not be enforced at the hub. Resolving the derived cluster server-side keeps the watch-stream caller binding authoritative, exactly as for Gateways and RoleBindings. The control plane re-resolves only as defense in depth. |
| AgentRuntime AND the declarative `.hypershell` import both reconciled by the control plane | The control plane holds the in-cluster credentials needed to apply AgentRuntime scheduling resources and already dials each gateway's gRPC API, so cluster-side and gateway-side provisioning belong there. The declarative `.hypershell` import also belongs there: it must read each `Repository`'s credential from the secret store and read the `.hypershell` root over the GitHub API, and the control plane has read-only secret-store access (`pkg/secretstore`) and the platform GitHub credential while the api-server has no store read access and reads no repository content (it reads only the public repository metadata of `data-model.spec.md` PLAT-DATA-37). The import is the single, bounded path by which the control plane writes API desired state, scoped to create/update/prune of `Repository`-owned ext resources; everywhere else the control plane stays a reader of desired state (see "Declarative `.hypershell` Import Reconciliation" and [`data-model.spec.md`](./data-model.spec.md), "Declarative `.hypershell` Import"). The import is driven event-first off the `WatchRepositories` stream with a slow hourly drift re-check, a verification request for a fast first verification (`data-model.spec.md` PLAT-DATA-43), and a conditional upstream fetch, so a `Repository` change imports in real time while an unchanged subtree costs no heavy GitHub reads, rather than a short fixed-interval full re-fetch that exhausted the anonymous GitHub rate limit. |
| Import reads the `.hypershell` root over the GitHub API, not a git clone | The control-plane distroless runtime image ships no `git` binary and mounts no writable working directory or PVC. Reading only the `.hypershell` root over the GitHub API, anonymously or with a credential that only raises the rate limit, keeps the import in-process and in-memory, avoids a full repository checkout, and needs no on-disk working copy. It also narrows the blast radius: the reconciler fetches only the declarative root, not the whole repository. |
| Explicit platform configuration (`HYPERSHELL_CLUSTER_PLATFORM`) | Deployment configuration supplies the host platform deterministically. Platform-specific security and API feature availability have separate contracts. |
| Shared, refreshable API dependency state | Present, confirmed-absent, and unknown/unavailable states let reconciliation report the appropriate prerequisite or retry condition. A shared contract keeps provisioning, exposure, and health consistent while independent work continues. |
| Kustomize rendered in-process by a shared Go LIBRARY, reversing the earlier "no kustomize in control plane" | This deliberately reverses the prior decision that kept Kustomize out of the control plane. The reversal admits the kustomize Go LIBRARY (not a binary, not a `Job`) into the control plane so rendering happens in-process in-memory. The single shared implementation SHALL be `pkg/kustomize` (exported `Build`) in `components/cli`, to be built and then consumed by exactly two callers: `hsctl` and the control plane's `RepositoryReconciler`; `hsctl apply -k` is refactored off its external-`kustomize`-binary shell-out onto this package, and the control-plane module imports the cli module. One implementation renders for `hsctl` and the `RepositoryReconciler`, so CLI and server render identically and there is no second, divergent renderer to drift. The `GatewayReconciler` is NOT a consumer of this library: it renders the gateway workload through Helm. The accepted trade-off is a kustomize library dependency in the control-plane module. |
