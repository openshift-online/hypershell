# Data Model

**Date:** 2026-08-03
**Status:** Active
**Transitional:** [`data-model.transitional.spec.md`](./data-model.transitional.spec.md) (PLAT-DATT: registrations that existed before `Repository` verification)

## Overview

The HyperShell API server provides a control plane for deploying and managing distributed API gateways across multiple Kubernetes clusters and cloud providers.

Gateways and clusters are **top-level resources**. Tenancy is enforced by RBAC (platform-level `gateway:creator`/`platform:admin` and per-gateway `gateway:owner` (full control incl. delete; grantable, one or more), `gateway:admin` (granted administrators; no delete), and `gateway:viewer`). See [`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) and [`gateway-access-management.spec.md`](gateway-access-management.spec.md).

Current model:

 **ManagedCluster** - a Kubernetes cluster whose control plane has registered into the platform (`oidc_subject`, `last_seen_at`; see [`managed-cluster-registration.spec.md`](./managed-cluster-registration.spec.md)). Its self-declared, namespaced `capabilities` set is the source of truth for placement. It also carries a spoke-reported `health` verdict from the cluster's on-cluster self-check (see [`managed-cluster-self-healthcheck.spec.md`](./managed-cluster-self-healthcheck.spec.md), and PLAT-DATA-32 below), distinct from `last_seen_at` liveness and from the reconciler-owned `status`. It also tracks API server URL and a kubeconfig secret reference, which are informational: no component consumes `kubeconfig_secret`, because each control plane reconciles its own cluster with in-cluster credentials.
- **Gateway** - an API gateway instance deployed onto a cluster within an API-assigned namespace. Its target cluster MAY be pinned explicitly through `cluster_id`, or left absent and late-bound to a matching `ManagedCluster` through a capability-label `placement` selector (see "Gateway Placement and Late Binding" below). Its PostgreSQL database is not modelled in the API: the control plane provisions one database and login role per gateway on the platform's gateway database server (see [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md)). Its only user-writable fields are `name` (create and update), placement (create only), and the create-only `dedicated_route` request flag (see "Requirement: Gateway Dedicated Route Request Field", PLAT-DATA-26), and `additional_ca_bundle` (create and update; user-authored trust material -- see [`openshell-gateway-additional-ca.spec.md`](./openshell-gateway-additional-ca.spec.md)); TLS mode, service type, external DNS, image, OIDC, routing, and lifecycle phase are all control-plane-managed and read-only to users and to the GitOps import (see "Requirement: Gateway Field Ownership and Write Policy", PLAT-DATA-23).
- **OpenShellGatewayServiceAccount** - a creator-bound automation identity for one Gateway. It stores an OpenShell role and non-secret Keycloak lifecycle metadata.
- **PlatformServiceAccount** - a platform-wide automation identity that acts like a user: it calls the management API, creates and owns Gateways, and can be granted access to other Gateways. It stores non-secret Keycloak lifecycle metadata and a list of human owners. Its origin sets how it authenticates: an account created over REST holds a client secret, and an account that a `Repository` declares in `.hypershell` has no client secret and lists federated credentials that let that repository's own CI act as it (see [`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md), PLAT-PSA-23 to PLAT-PSA-27).
- **AgentRuntime** - a scheduled autonomous AI agent, referencing a ManagedCluster, Gateway, and SandboxTemplate, and optionally a Repository. Owns exactly one AgentWorkspace and one or more SecretSources. An optional `selector` (a list of labels) turns the runtime into a repository scanner: it queries the referenced Repository for items carrying any selected label and fans out one sandbox per match.
- **Repository** - a registration of a git repository (e.g. `https://github.com/openshift-online/hypershell`). The API server records its immutable forge identity (`forge_repository_id`, `forge_owner_id`) once, from the public metadata of the forge (PLAT-DATA-37). Any `gateway:creator` can start a registration, but only the repository can verify it: the registration stays `Pending` until the repository's default branch contains `.hypershell/registration.yaml` with the registration's challenge (PLAT-DATA-38, PLAT-DATA-39). The owners of a registration come from that file, not from the registrant. Only the registrant, the owners, and a `platform:admin` see a registration (PLAT-DATA-41). A normalized `url` is unique among `Verified` registrations. Each instance runs repository verification in the mode `observe` (the default) or `enforce` (PLAT-DATA-44). In `enforce`, the API server accepts only a public repository, and only a `Verified` registration is imported, after a grace import for the registrations that existed when the instance first ran in `enforce`. In `observe`, the states and the proof work, imports continue as before, and the status shows what `enforce` would block. The control-plane declarative-import reconciler renders the declarative HyperShell resources in the `.hypershell/` directory of each Repository whose import is allowed into the API. Registering a Repository gives the registrant no right on the resources it imports.
- **SandboxTemplate** - reusable OCI image + filesystem/network/process policy for agent worker sandboxes.
- **ProviderSpec** - reusable capability definition (inference, source_control, or knowledge) shared across ProviderBindings.
- **ProviderBinding** - wires a ProviderSpec into an AgentWorkspace with workspace-specific credential and refresh configuration.
- **InferenceRoute** - designates the active ProviderBinding and model alias for LLM inference within an AgentWorkspace. At most one per AgentWorkspace.
- **SecretSource** - abstract reference to durable credential material (GitHub App PEM, service-account key, gateway identity) in an external backend (Vault, AWS Secrets Manager, Kubernetes). Owned by AgentRuntime; purpose enum drives how the material is consumed (coordinator env for gateway-identity, OpenShell provider configuration for provider material).
- **CIProvider** - a registered CI OIDC issuer (GitHub Actions, GitLab CI/CD, Forgejo) whose workload tokens may be federated into gateway access. Platform-wide; authorized by the narrow `ci-federation:admin` role (SEC-RBAC-21), not `platform:admin`; referenced by many CITrusts; holds no secret.
- **CITrust** - a gateway owner or admin's declaration that CI runs matching a subject claim predicate may exchange their OIDC token, through the HyperShell CI token broker, for a workspace-scoped OpenShell token on a Gateway they manage (`gateway:owner` or `gateway:admin`, or `platform:admin`). The self-service, secret-less way to enable CI on a gateway. In the verification mode `enforce` (PLAT-DATA-44), each CITrust requires a `Verified` `Repository` for the repository that its subject names. The CITrust records that `Repository` as `registered_repository_id` (PLAT-DATA-42).
- **PlatformGatewayPolicy** - a platform-scoped admission rule, written as forbid-only [Cedar](https://www.cedarpolicy.com/) plus user-facing metadata (message, documentation link, target gateways, enforcement mode), that a gateway interceptor sidecar enforces on sandbox write operations. Platform-wide; authored only by the `platform-policy:admin` role (SEC-RBAC-30), read-only to gateway users. Behavior and enforcement are specified in [`platform-gateway-policy.spec.md`](./platform-gateway-policy.spec.md).
- **PlatformPolicySettings** - a platform-wide singleton holding the global enforcement toggle (`mode` of `audit` or `enforce`, default `audit`) that sets the minimum enforcement mode for every PlatformGatewayPolicy (PLAT-PGP-06).
- **PolicyAuditFinding** - a recorded event for an operation that an audit-only policy would reject, or that would receive fleet defaults while no policy is enforced. Written by the interceptor sidecar through the control plane; stores normalized resource values only and no denial text (PLAT-PGP-15).

## Entity Relationship Diagram

```mermaid
erDiagram

    ManagedCluster {
        string ID PK
        string name
        string oidc_subject
        string[] capabilities
        string kubeconfig_secret
        string status
        jsonb health "nullable; spoke-reported self-check readiness verdict (PLAT-DATA-32)"
        string api_server_url
        time last_seen_at
        time created_at
        time updated_at
        time deleted_at
    }

    Gateway {
        string ID PK
        string name
        string cluster_id FK "nullable; late-bound by placement when absent"
        jsonb placement "capability-label selectors; used when cluster_id is absent"
        string namespace
        string image
        string supervisor_image
        string[] server_dns_names
        jsonb oidc
        jsonb route "nullable - route exposure config (host, certificate)"
        boolean dedicated_route "nullable - create-only dedicated route + certificate request"
        text route_address
        jsonb credential_driver
        string external_dns
        string tls_mode
        string service_type
        string status
        string phase
        string gateway_version
        int generation
        int observed_generation
        time created_at
        time updated_at
        time deleted_at
    }

    OpenShellGatewayServiceAccount {
        string ID PK
        string gateway_id FK
        string name
        string description
        string credential_type
        string role
        string status
        string created_by_user_id FK
        string keycloak_client_id
        string keycloak_client_uuid
        string subject
        time expires_at
        time revoked_at
        string last_error
        time created_at
        time updated_at
        time deleted_at
    }

    AgentRuntime {
        string ID PK
        string name
        string cluster_id FK
        string gateway_id FK
        string sandbox_template_id FK
        string repository_id FK
        string source_commit_sha "nullable; the commit of the last import write (PLAT-DATA-11)"
        string source_path "nullable; the declaring file at that commit (PLAT-DATA-11)"
        string[] selector
        string description
        string cron
        string coordinator_image
        string concurrency_policy
        int login_refresh_seconds
        jsonb parameters
        string status
        time created_at
        time updated_at
        time deleted_at
    }

    Repository {
        string ID PK
        string name
        string url
        string provider
        string secret_source_id FK "nullable; raises the anonymous rate limit only"
        string default_branch "set at create only"
        string import_path "set at create only"
        string status
        string registrant "username of the creator; read-only"
        string forge_repository_id "recorded once; read-only"
        string forge_owner_id "recorded once; read-only"
        string forge_full_name "last observed; read-only"
        string forge_default_branch "last observed; read-only"
        string verification_state "Pending, Verified, Unverified, Superseded, Expired"
        string verification_reason
        string challenge_id "public; read-only"
        string challenge "secret; registrant and owners only"
        string[] owners "from the registration file"
        time verified_at
        string verified_commit_sha
        int pull_request_number "nullable; display only"
        string pull_request_title "nullable; plain text from the forge"
        string pull_request_author "nullable; plain text from the forge"
        string pull_request_url "nullable; built from forge_full_name and the number"
        time verification_requested_at "nullable; last accepted verification request"
        time created_at
        time updated_at
        time deleted_at
    }


    AgentWorkspace {
        string ID PK
        string agent_runtime_id FK
        string gateway_id FK
        string name
        string status
        time created_at
        time updated_at
        time deleted_at
    }

    WorkspaceMembership {
        string ID PK
        string workspace_id FK
        string subject
        string role
        time created_at
        time updated_at
    }

    ProviderSpec {
        string ID PK
        string name
        string category
        jsonb capability
        jsonb profile
        string status
        time created_at
        time updated_at
        time deleted_at
    }

    ProviderBinding {
        string ID PK
        string workspace_id FK
        string provider_spec_id FK
        string secret_source_id FK
        string name
        jsonb refresh_strategy
        string status
        time created_at
        time updated_at
        time deleted_at
    }

    InferenceRoute {
        string ID PK
        string workspace_id FK
        string provider_binding_id FK
        string model
        time created_at
        time updated_at
    }

    SandboxTemplate {
        string ID PK
        string name
        string image
        string name_prefix
        jsonb policy
        string status
        time created_at
        time updated_at
        time deleted_at
    }

    SecretSource {
        string ID PK
        string agent_runtime_id FK
        string name
        string purpose
        string backend
        string path
        jsonb key_mappings
        time created_at
        time updated_at
        time deleted_at
    }

    CIProvider {
        string ID PK
        string name
        string forge
        string issuer
        string jwks_url
        string audience
        string idp_alias
        string status
        time created_at
        time updated_at
        time deleted_at
    }

    CITrust {
        string ID PK
        string ci_provider_id FK
        string gateway_id FK
        string registered_repository_id FK "the Verified Repository of the subject; platform-managed"
        jsonb subject
        string role
        string status
        time created_at
        time updated_at
        time deleted_at
    }

    PlatformGatewayPolicy {
        string ID PK
        string name
        string description
        jsonb target
        string enforcement_mode
        string user_message
        string documentation_url
        text cedar
        bool built_in
        jsonb status
        time created_at
        time updated_at
        time deleted_at
    }

    PlatformPolicySettings {
        string ID PK
        string mode
        time created_at
        time updated_at
    }

    PolicyAuditFinding {
        string ID PK
        time occurred_at
        string gateway_id FK
        array policy_names
        string bundle_revision
        string principal_subject
        string operation
        string outcome
        jsonb request_summary
    }

    ManagedCluster ||--o{ Gateway : "hosts"
    Gateway ||--o{ OpenShellGatewayServiceAccount : "authorizes"
    ManagedCluster ||--o{ AgentRuntime : "runs"
    Gateway ||--o{ AgentRuntime : "connects_to"
    SandboxTemplate ||--o{ AgentRuntime : "sandbox_for"
    Repository ||--o{ AgentRuntime : "scanned_by"
    SecretSource |o--o{ Repository : "authenticates"
    AgentRuntime ||--|| AgentWorkspace : "owns"
    AgentRuntime ||--o{ SecretSource : "declares"
    Gateway ||--o{ AgentWorkspace : "hosts"
    AgentWorkspace ||--o{ WorkspaceMembership : "grants"
    AgentWorkspace ||--o{ ProviderBinding : "activates"
    AgentWorkspace ||--o| InferenceRoute : "routes_inference_via"
    ProviderSpec ||--o{ ProviderBinding : "bound_by"
    SecretSource ||--o{ ProviderBinding : "credentials_for"
    ProviderBinding ||--o| InferenceRoute : "routed_by"
    CIProvider ||--o{ CITrust : "federated_by"
    Gateway ||--o{ CITrust : "trusts_ci"
    Repository |o--o{ CITrust : "registers"
    Gateway ||--o{ PolicyAuditFinding : "records"
    PlatformGatewayPolicy ||--o{ PolicyAuditFinding : "attributed_to"
```

## Requirements

### Requirement: PLAT-DATA-01 -- Top-Level Resources

ManagedCluster and Gateway SHALL be top-level resources, scoped by no grouping other than the platform itself.

#### Scenario: PLAT-DATA-01.01 -- Create Gateway and Provision Its Workload

- GIVEN a valid `cluster_id` (or a `placement` selector)
- AND a `name`
- WHEN a POST request is made to `/api/hypershell/v1/gateways` with only `name` and
  placement (the user-writable allowlist, PLAT-DATA-23)
- THEN a new Gateway is created
- AND the control plane reconciler provisions the gateway workload from the
  control-plane-managed `image`/`supervisor_image` (the `GATEWAY_IMAGE`/
  `GATEWAY_SUPERVISOR_IMAGE` defaults, or an `image` the control plane set explicitly)

### Requirement: PLAT-DATA-02 -- Gateway Placement and Late Binding

A Gateway's target cluster SHALL be expressed in one of two ways, and `cluster_id`
SHALL be OPTIONAL on create:

- **Pinned.** When `cluster_id` is set, the Gateway is pinned to that cluster.
  Pinning SHALL require `gateway:cluster-targeting` for a user caller
  (`platform:admin` includes it; SEC-RBAC-34 in
  [`rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)); any other
  user places by `placement` selector only. A control-plane write is exempt; a
  declarative-import write SHALL NOT pin. Otherwise the contract is unchanged: a set `cluster_id` (on create or
  on a `PATCH` that sets it) SHALL reference a registered `ManagedCluster` with a
  non-empty `oidc_subject`, and an empty-string `cluster_id` SHALL still be
  rejected (see [`managed-cluster-registration.spec.md`](./managed-cluster-registration.spec.md),
  "Requirement: Gateways Reference a Registered Cluster").
- **Late-bound by placement.** When `cluster_id` is ABSENT, the Gateway SHALL
  instead carry a `placement` selector that declares the TYPE of placement it
  wants as ManagedCluster capability-label selectors (for example
  `network/public`, `provider/ibm`), exactly as the
  declarative `.hypershell` Gateway manifest uses. The API server SHALL resolve
  the selector to a concrete `ManagedCluster` and assign `cluster_id` server-side;
  this keeps the watch-stream caller binding authoritative, consistent with the
  server-side placement resolution used for `AgentRuntime`
  ([`control-plane.spec.md`](./control-plane.spec.md), "AgentRuntime effective
  cluster resolved server-side"). The selector vocabulary, validation, and
  random-selection-among-eligible-clusters rules are defined canonically in
  [`gateway-provision-placement.spec.md`](../web-console/gateway-provision-placement.spec.md)
  (WEB-PLC-01, WEB-PLC-07). The resolved `cluster_id` is exposed on read exactly as a pinned
  one.

A create request SHALL provide exactly one of the two: `cluster_id`, or a
`placement` selector. A request that supplies NEITHER SHALL be rejected, and a
request that supplies BOTH SHALL be rejected. `placement` SHALL be a desired-spec
field persisted on the Gateway (not merely request-scoped), because it is
re-evaluated for late binding after create.

**Requirement-capability selection only.** A `placement` selector declares
requirement capabilities (`provider/*`, `network/*`, and the other self-declared
namespaces, see [`managed-cluster-registration.spec.md`](./managed-cluster-registration.spec.md),
"Requirement: Self-Declared Capability Labels") and SHALL resolve by random
selection among the eligible clusters that match it, so a caller expresses the
TYPE of placement it wants and SHALL NOT choose a specific cluster through this
requirement-capability contract. Deterministic single-cluster targeting is NOT
part of this contract: it is the separate `managed-cluster/<name>` identity
selector of "Requirement: Admin ManagedCluster Identity Selector"
(PLAT-DATA-31), a selector-layer targeting token resolved by cluster name and
gated to `gateway:cluster-targeting`, never a requirement capability. Requiring a
`purpose/` capability label is likewise gated to `gateway:cluster-targeting`
(SEC-RBAC-35): it resolves like any capability, but says what a cluster is set
aside for.

**Late binding (no eligible cluster yet).** When a late-bound Gateway's selector
matches NO eligible `ManagedCluster`, the create SHALL still succeed: the Gateway
SHALL be persisted with an empty `cluster_id`, SHALL hold in the `Pending` phase
with a clear awaiting-placement `status`, and SHALL NOT be returned as an error.
The API server SHALL re-resolve placement for such unplaced Gateways when the
eligible-cluster set changes (for example when a matching `ManagedCluster`
registers or updates its capabilities), and SHALL assign `cluster_id` as soon as a
matching cluster appears. This is the same late-binding model used for agent
secrets (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)):
a resource is declarable before the thing it binds to exists, and binds when that
thing appears. An unplaced Gateway (empty `cluster_id`) SHALL NOT be delivered to
any `cluster_id`-filtered watch or list stream, because no control plane is
responsible for it until it is placed.

#### Scenario: PLAT-DATA-02.01 -- Create a Gateway pinned to a cluster

- GIVEN a create request from a caller holding `gateway:cluster-targeting` (or `platform:admin`) with a `cluster_id` that references a registered cluster
- WHEN the API server validates the request
- THEN it SHALL accept the request and persist the Gateway on that cluster
- AND the behavior SHALL be unchanged from the pre-existing pinned contract

#### Scenario: PLAT-DATA-02.02 -- Create a late-bound Gateway that resolves immediately

- GIVEN a create request with NO `cluster_id` and `placement.selector = ["network/public", "provider/ibm"]`
- AND at least one registered connected `ManagedCluster` carries both labels
- WHEN the API server resolves placement
- THEN it SHALL assign a matching cluster's `cluster_id` to the Gateway
- AND the Gateway SHALL proceed through its normal provisioning lifecycle

#### Scenario: PLAT-DATA-02.03 -- Create a late-bound Gateway that has no eligible cluster yet

- GIVEN a create request with NO `cluster_id` and a `placement.selector` that no registered cluster matches
- WHEN the API server processes the request
- THEN it SHALL create the Gateway with an empty `cluster_id` and `phase` `Pending`
- AND it SHALL NOT return an error
- AND the Gateway SHALL report an awaiting-placement `status`

#### Scenario: PLAT-DATA-02.04 -- Unplaced Gateway binds when a matching cluster appears

- GIVEN a `Pending` Gateway with an empty `cluster_id` whose `placement.selector` matched no cluster
- WHEN a `ManagedCluster` that carries every selected label registers
- THEN the API server SHALL assign that cluster's `cluster_id` to the Gateway
- AND the Gateway SHALL become eligible for reconciliation on that cluster

#### Scenario: PLAT-DATA-02.05 -- Create request with neither cluster_id nor placement is rejected

- GIVEN a create request with NO `cluster_id` and NO `placement`
- WHEN the API server validates the request
- THEN it SHALL reject the request with a validation error
- AND no Gateway SHALL be created

#### Scenario: PLAT-DATA-02.06 -- Declarative import creates a late-bound Gateway through placement

- GIVEN a `.hypershell` Gateway manifest that declares a `placement` selector and NO `cluster_id`
- WHEN the control-plane `RepositoryReconciler` imports it (see [`control-plane.spec.md`](./control-plane.spec.md), "Requirement: Import Writer Maps Gateway Placement")
- THEN the import writer SHALL send a create that carries the `placement` selector and no `cluster_id`
- AND the API server SHALL accept it under the exactly-one-of contract and late-bind it

### Requirement: PLAT-DATA-31 -- Admin ManagedCluster Identity Selector

A `placement` selector MAY carry a `managed-cluster/<name>` identity token that
targets ONE specific `ManagedCluster` by its unique name (PLAT-CLUS-06,
PLAT-CLUS-02), so a holder of `gateway:cluster-targeting` (a platform
administrator, for example) can place a Gateway deterministically
on a single cluster for operations, debugging, or targeted validation. The token
rides the existing `placement` selector surface (PLAT-DATA-02); it SHALL NOT
introduce a new create field. It supersedes the server-assigned
`managed-cluster/<name>` identity capability that was removed from the
ManagedCluster registration contract (see
[`id-rename-map.md`](../id-rename-map.md)): the behavior is now a selector-layer
token resolved by name, NOT a capability.

**A selector-layer token, never a capability.** `managed-cluster/` SHALL be a
distinct selector namespace, separate from the self-declared capability
namespaces `provider`, `network`, `region`, `runtime`, `environment`, and
`purpose` (PLAT-CLUS-06). Because the namespaces are disjoint, a label in the
`managed-cluster/` namespace is unambiguously the identity-targeting token. The
token SHALL be resolver-level only: it SHALL NOT be stored on a `ManagedCluster`,
SHALL NOT be advertised in any capability list on `GET /managed_clusters`, and
SHALL NOT be synthesized onto placement candidates. No read-filtering of the
ManagedCluster capability surface is required, because the token is never a
capability.

**Cluster-targeting gate on USE.** A create request (REST or gRPC) whose `placement`
required or excluded selector references a `managed-cluster/<name>` token, and a
placement-availability probe that references one, SHALL require
`gateway:cluster-targeting` (`platform:admin` includes it). Any other caller,
and any import, SHALL be rejected with 403 (`PermissionDenied`
over gRPC) BEFORE name resolution, so the gate confines the USE of the token and
does not merely hide a value. The authorization-layer enforcement is defined in
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md),
"Requirement: ManagedCluster Selector Gate" (SEC-RBAC-33).

**Deterministic resolution.** After the gate passes, the API server SHALL resolve
a `managed-cluster/<name>` token to the `ManagedCluster` whose unique `name`
equals `<name>` and SHALL assign its id as the Gateway's `cluster_id`. Unlike a
requirement-capability selector (which late-binds when no eligible cluster
matches, PLAT-DATA-02), the identity selector SHALL fail fast, mirroring the
pinned `cluster_id` rules (PLAT-CLUS-09): a name that matches no
`ManagedCluster` SHALL be rejected with 400, and a name that matches a record
with an empty `oidc_subject` (an unregistered placeholder) SHALL be rejected with
400 stating the cluster has no registered control plane. A selector that combines
the identity token with capability labels SHALL additionally require the named
cluster to satisfy those labels (literal match-all, WEB-PLC-07); a named cluster
that does not SHALL be rejected with 400.

#### Scenario: PLAT-DATA-31.01 -- Platform admin targets a cluster by name

- GIVEN a caller holding `platform:admin`
- AND a registered `ManagedCluster` named `hyp0-mc1` with a non-empty `oidc_subject`
- WHEN the caller creates a Gateway with `placement.selector = ["managed-cluster/hyp0-mc1"]` and no `cluster_id`
- THEN the API server SHALL resolve the token to that cluster and assign its id as `cluster_id`
- AND the Gateway SHALL proceed through its normal provisioning lifecycle

#### Scenario: PLAT-DATA-31.02 -- Non-admin use of the token is rejected before resolution

- GIVEN a caller holding only `gateway:creator`
- WHEN the caller creates a Gateway whose `placement` required or excluded selector references `managed-cluster/<name>` (REST or gRPC)
- THEN the API server SHALL reject the create with 403 (`PermissionDenied` over gRPC) before resolving the name
- AND no Gateway SHALL be created

#### Scenario: PLAT-DATA-31.03 -- Unknown or unregistered name is rejected

- GIVEN a caller holding `platform:admin`
- WHEN the caller creates a Gateway with `placement.selector = ["managed-cluster/absent"]` naming no `ManagedCluster`
- THEN the API server SHALL reject the create with 400
- AND a name that matches a record with an empty `oidc_subject` SHALL likewise be rejected with 400 stating the cluster has no registered control plane
- AND no Gateway SHALL be created

#### Scenario: PLAT-DATA-31.04 -- The token is never a stored capability

- GIVEN a registered `ManagedCluster` targeted by `managed-cluster/<name>`
- WHEN `GET /managed_clusters` returns that cluster
- THEN its advertised `capabilities` SHALL NOT contain any `managed-cluster/` label
- AND the resolver SHALL NOT compare the token against any stored capability nor synthesize it onto a placement candidate

### Requirement: PLAT-DATA-03 -- Gateway Namespace Ownership

The API server SHALL assign each Gateway an immutable Kubernetes namespace before persistence and before publishing its creation event. The namespace SHALL be `openshell-<id-hex-8>`, where `id-hex-8` is the lowercase hexadecimal encoding of 8 bytes from the Gateway KSUID's random payload, producing a 26-character namespace (e.g., `openshell-a1b2c3d4e5f67890`). This is stable, collision-safe for realistic gateway counts (~1 in 10^9 at 1M gateways), and a valid Kubernetes DNS label. Namespace SHALL be read-only in the REST contract and SHALL be absent from REST and gRPC create and update inputs.

#### Scenario: PLAT-DATA-03.01 -- Create Gateways Without a Namespace

- GIVEN two valid Gateway create requests that omit namespace
- WHEN the API server creates both Gateways
- THEN each response SHALL contain a non-empty namespace derived from its Gateway identifier
- AND the namespaces SHALL be distinct Kubernetes DNS labels
- AND each creation event SHALL contain the same namespace that was persisted

#### Scenario: PLAT-DATA-03.02 -- Namespace Cannot Be Selected or Updated

- GIVEN the REST and gRPC Gateway contracts
- WHEN a client constructs a create or update request
- THEN namespace SHALL NOT be available as an input field
- AND the API-assigned namespace SHALL remain available on Gateway responses and events

### Requirement: PLAT-DATA-04 -- Gateway Provisioning Fields

A Gateway SHALL include provisioning configuration fields that the control plane uses to deploy and configure the OpenShell gateway workload on a target cluster. These fields are **platform-managed (control-plane-only)** per "Requirement: Gateway Field Ownership and Write Policy" (PLAT-DATA-23): they are NOT part of the user or import create/update contract and are read-only to those callers. When `image` is unset the control-plane `GATEWAY_IMAGE`/`GATEWAY_SUPERVISOR_IMAGE` environment defaults apply (see [`openshell-gateway.spec.md`](./openshell-gateway.spec.md)); when the control plane sets `image` explicitly (for example the branch-build workflow in [`openshell-branch-build.spec.md`](./openshell-branch-build.spec.md)) the reconciler uses that reference directly. In every case the value is authored by the control plane or its configuration, never by a user create/`PATCH` or a `.hypershell` import manifest.

> **Relationship to database management fields:** The `image` field provides a direct image reference for the control plane reconciler. A Gateway carries no database configuration at all: the control plane provisions each gateway's database and login role on the platform's gateway database server using the admin credential Secret mounted into the controller (see [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md)).

All fields in the table below SHALL be present on the Gateway response schema and on the gRPC message so the control plane can write them over its internal `UpdateGateway` back-channel and every reader can observe them. They SHALL be marked `readOnly` on the REST contract and SHALL be rejected (not silently ignored) when a user or import caller sets or changes them, per PLAT-DATA-23 -- with exactly one exception: `additional_ca_bundle` is USER-WRITABLE (create and update), because it is user-authored trust material rather than platform provisioning config (see the PLAT-DATA-23 allowlist amendment and [`openshell-gateway-additional-ca.spec.md`](./openshell-gateway-additional-ca.spec.md)). The `dev_build` and `dev_build_metadata` fields are defined by [`openshell-branch-build.spec.md`](./openshell-branch-build.spec.md).

`dedicated_route` is the table's one exception to platform management: it is the create-only user-writable request flag defined by "Requirement: Gateway Dedicated Route Request Field" (PLAT-DATA-26). It is exposed `readOnly` on Gateway responses, and an update that changes it SHALL be rejected per that requirement.

`service_discovery_enabled` is the table's other exception: a user-intent field that an owner or administrator of a `managed` Gateway MAY change through REST `PATCH` (PLAT-DATA-23, SEC-RBAC-40). It is not a workload field.

The Gateway list and Gateway REST representations SHALL also carry two read-only, computed values that are not stored columns: `can_manage_services` (the caller holds `gateway:owner` or `gateway:admin` on a `managed` Gateway, SEC-RBAC-40) and `exposed_service_count` (OSG-SVCX-16, omitted when unknown or not authorized). The gateway list MAY be sorted by `exposed_service_count`, with omitted counts last (OSG-SVCX-16).

`dev_build` and `dev_build_metadata` SHALL be platform-managed desired-spec fields
(control-plane-only, like `image`) because a change to either must be re-applied onto
workload labels and annotations through Helm values. Sandbox workload images are
selected per sandbox through OpenShell; they are not Gateway resource fields.

| Field | Type | Description |
|---|---|---|
| `image` | string | Gateway container image reference (e.g., `quay.io/opendatahub/odh-openshell-gateway:v0.1.13-rhaiv.3@sha256:...`) |
| `supervisor_image` | string | Supervisor sidecar container image (default supplied by `GATEWAY_SUPERVISOR_IMAGE` env var on the control-plane deployment; see `deploy/base/platform-resources/controller.yaml`) |
| `server_dns_names` | string[] | DNS names for TLS certificate SANs |
| `oidc` | JSONB | OIDC authentication config: `{issuer, audience, jwks_ttl, roles_claim, admin_role, user_role, scopes_claim}` |
| `route` | JSONB | Route exposure config for GRPCRoute provisioning: `{host, certificate}`. `certificate` is a bare opt-in sub-key for the per-gateway dedicated route and external certificate; it may only be set at creation time (the API rejects changes after the Gateway exists). See [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) |
| `dedicated_route` | boolean | Create-only user request for the per-gateway dedicated route and wildcard certificate, translated by the API server into the `route` opt-in at create; readOnly afterwards. Nullable: NULL means not requested (same as false). See "Requirement: Gateway Dedicated Route Request Field" (PLAT-DATA-26) |
| `route_address` | text | Read-only external address populated by the control plane (e.g., `grpcs://hostname:443`) |
| `gateway_version` | string | Read-only runtime version from the last successful gateway health response |
| `deployed_bundle` | string | Read-only identity of the control-plane build that ran the last successful provisioning pass. See PLAT-DATA-34 |
| `service_discovery_enabled` | boolean | Sandbox service exposure intent. Nullable: `true` on, `false` off, absent means no choice was recorded (a gateway that predates the feature). The API server stores `true` when it creates a `managed` Gateway and absent for other workspace modes; the schema migration leaves existing rows absent. Writable via REST `PATCH` only, by an owner or administrator of a `managed` Gateway (SEC-RBAC-40); every other writer and every status replacement preserves it. See [`sandbox-service-exposure.spec.md`](./sandbox-service-exposure.spec.md), OSG-SVCX-02 |
| `service_exposure_generation` | integer | Read-only counter the API server advances on each change of `service_discovery_enabled`. Separate from `generation`. See OSG-SVCX-02 |
| `observed_service_exposure_generation` | integer | Control-plane-owned latch for `service_exposure_generation`, written over gRPC under the PLAT-DATA-06 monotonic rules. See OSG-SVCX-02 |
| `service_exposure_state` | text | Read-only, control-plane-owned exposure state: `not_evaluated`, `enabling`, `enabled`, `disabling`, `disabled`, `unavailable`, `unsupported`, `ineligible`, or the transitional `legacy_routing` (OSG-SVXT-01; removed with the other OSG-SVXT items). See OSG-SVCX-02 |
| `service_exposure_reason` | text | Read-only, control-plane-owned stable reason code for the current `service_exposure_state`; absent when no reason applies. See OSG-SVCX-02 |
| `gateway_service_routing` | text | Transitional. Read-only routing record of a `managed` Gateway: `legacy` (gateway-mediated routing from before service exposure, kept until cutover), `disabled`, or absent (not yet established, or not a `managed` Gateway). The API server stores `disabled` when it creates a `managed` Gateway on a participating cluster, and leaves it absent for an excluded or unplaced gateway until its first participating placement (OSG-SVCX-02.05); the schema migration leaves existing rows absent. It only moves from absent to `legacy` or `disabled`, and from `legacy` to `disabled`. See [`sandbox-service-exposure.transitional.spec.md`](./sandbox-service-exposure.transitional.spec.md), OSG-SVXT-01 |
| `service_routing_cutover_phase` | text | Transitional. Read-only phase of an explicit cutover: `requested`, `blocked`, `switching`, or `completed`; absent when no cutover was requested. See OSG-SVXT-02 |
| `service_routing_cutover_reason` | text | Transitional. Read-only stable reason code for a `blocked` or stalled `switching` cutover; absent otherwise. See OSG-SVXT-02 |
| `service_routing_cutover_requested_by` | string | Transitional. Read-only user who confirmed the cutover. See OSG-SVXT-02 |
| `service_routing_cutover_requested_at` | timestamp | Transitional. Read-only time of the confirmed cutover request. See OSG-SVXT-02 |
| `target_bundle` | string | Release bundle a platform administrator wants this Gateway to run, optionally with a `#token` that forces a reapply; `current` means the controller's own bundle. Writable by `platform:admin` only. See PLAT-DATA-33 |
| `credential_driver` | JSONB | Credential storage driver config: `{type, kubernetes_secrets, vault}`. `type` is one of `vault`, `kubernetes-secrets`, `kek-db`. When omitted/null it resolves to `vault` (the default; convention-addressed per-cluster Vault, no sub-fields required). See [`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md) |
| `workspace_mode` | text | How the OpenShell Kubernetes driver maps workspaces to namespaces: `shared`, `managed`, or `operator`. Platform-managed with a create-only exception: the API server defaults it to `managed` at create, and the only caller-settable value is `operator`, accepted only from a `gateway:operator-workspace-creator` caller while the `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE` API server feature flag is enabled (the per-gateway operator-managed workspace opt-in). Immutable after create; the service funnel enforces the vocabulary and immutability for every writer class. Required: every stored Gateway carries a value. See [`openshell-gateway.spec.md`](./openshell-gateway.spec.md), "OSG-CORE-18 -- Gateway Workspace Mode", and [`gateway-operator-workspaces.spec.md`](./gateway-operator-workspaces.spec.md), "OSG-OPWS-01" |
| `additional_ca_bundle` | text | Optional per-gateway additional destination-CA bundle (inline PEM certificate blocks) for sandbox egress to private-PKI destinations. Empty means default trust roots only. USER-WRITABLE (create and update) per the PLAT-DATA-23 allowlist amendment -- it is user-authored trust material, not platform provisioning config. The control plane composes it with the operator destination-CA tier and materializes the effective bundle as a content-addressed ConfigMap in the gateway's namespace, setting Helm `supervisor.network.additionalCaConfigMapName`. See [`openshell-gateway-additional-ca.spec.md`](./openshell-gateway-additional-ca.spec.md) |
| `dev_build` | boolean | Marks this Gateway as a dev/branch build (default: false). Control plane passes `hypershell.redhat.io/openshell-dev-build` via Helm `podLabels`. See [`openshell-branch-build.spec.md`](./openshell-branch-build.spec.md) |
| `dev_build_metadata` | JSONB | Dev build provenance: `{ref, sha, repo}`. Control plane passes these via Helm `podAnnotations`. See [`openshell-branch-build.spec.md`](./openshell-branch-build.spec.md) |

See [`openshell-gateway.spec.md`](./openshell-gateway.spec.md) and its sub-specs for full provisioning details.

### Requirement: PLAT-DATA-05 -- Gateway Deployment Lifecycle

A Gateway SHALL track its deployment lifecycle through the `phase` field. The `status` field SHALL reflect operational health.

#### Scenario: PLAT-DATA-05.01 -- Gateway Phase Progression
- GIVEN a Gateway in phase "Pending"
- WHEN the control plane provisions it on the target cluster
- THEN the phase SHALL transition to "Provisioning"
- AND upon successful deployment, to "Running"

### Requirement: PLAT-DATA-06 -- Gateway Generation Tracking

A Gateway SHALL carry a monotonic `generation` and an `observed_generation`
that together let the control plane distinguish a genuine desired-state change
from a redundant reconciliation event.

This requirement refines the convergence-latch guarantee of the control-plane
reconciliation contract
([`../standards/control-plane/reconciliation-contract.spec.md`](../standards/control-plane/reconciliation-contract.spec.md),
STD-RCON-06); it refines that contract and does not weaken it.

The API server SHALL increment `generation` whenever any field of the Gateway's
desired spec changes: the platform-managed workload fields `image`,
`supervisor_image`, `server_dns_names`, `oidc`, `route`, `credential_driver`,
`external_dns`, `tls_mode`, `service_type`, `workspace_mode`, `placement`, and
`cluster_id` (including the first time the API server assigns a `cluster_id` to a
late-bound Gateway). Only the control plane may write the platform-managed fields
(PLAT-DATA-23), so after creation only a control-plane write advances
`generation`. `target_bundle` (PLAT-DATA-33) is also desired state: a
`platform:admin` change of it advances `generation`. It SHALL NOT increment `generation` for changes to the identity
fields `name` and `namespace`, which do not alter the deployed workload, or to
control-plane-owned observed fields (`status`, `phase`, `route_address`,
`observed_generation`). The same holds for `deployed_bundle` (PLAT-DATA-34):
writing it never advances `generation`. A user rename therefore does not trigger a reconcile.
A change of `service_discovery_enabled` SHALL NOT advance `generation`; it
advances `service_exposure_generation` instead, and the control plane applies it
through the configuration-only exposure path, never through a full provisioning
pass (`sandbox-service-exposure.spec.md`, OSG-SVCX-02 and OSG-SVCX-03). The
control-plane-owned exposure fields (`service_exposure_state`,
`service_exposure_reason`, `observed_service_exposure_generation`) are observed
fields and never advance `generation`. The same holds for the transitional
routing record and cutover fields: a cutover request advances
`service_exposure_generation`, never `generation`
(`sandbox-service-exposure.transitional.spec.md`, OSG-SVXT-02).

On creation, a Gateway SHALL initialize with `generation = 1` and
`observed_generation = 0`, so that a newly created Gateway is never spuriously
*converged* (`observed_generation < generation`) and always undergoes initial
provisioning.

`observed_generation` is control-plane-owned. The control plane SHALL set it to
the `generation` it last successfully applied to the cluster. A Gateway is
*converged* when `observed_generation == generation`.

A reconcile pass SHALL apply one snapshot of the Gateway's desired state and
SHALL acknowledge the `generation` of that snapshot. Configuration the control
plane generates itself (the `oidc` document) is desired state, so writing it
advances `generation`. The control plane SHALL persist generated configuration
before it captures the snapshot to apply, and SHALL take the snapshot from the
record the API server returns for that write. A first pass therefore converges
a new Gateway: its generated configuration does not leave a newer generation
behind that triggers a second full apply. When a newer `generation` arrives
while a pass is applying, the control plane SHALL acknowledge only the
generation it applied and leave the newer one pending for its own pass.

The two fields differ in contract writability:

- `generation` SHALL be read-only across all client-facing REST and gRPC
  contracts (create, update, and patch); it is managed exclusively by the API
  server.
- `observed_generation` SHALL be read-only in the REST API and in all create
  requests, but SHALL be writable by the control plane through the gRPC
  `UpdateGatewayRequest` (the same back-channel by which the control plane
  reports `phase`, `status`, and `route_address`).

The API server SHALL treat `observed_generation` as a monotonic convergence
latch. On an `UpdateGatewayRequest` it SHALL accept a new `observed_generation`
only when `current observed_generation <= new <= generation`, and SHALL reject a
write that regresses the value below the current `observed_generation` or
exceeds the current `generation`. This prevents a stale or reordered update from
regressing the marker, and prevents any write from declaring a `generation`
converged before it has been applied - a false-converged state would otherwise
permanently mask drift.

#### Scenario: PLAT-DATA-06.01 -- New gateway starts unconverged
- GIVEN a valid Gateway create request
- WHEN the API server persists the Gateway
- THEN it SHALL set `generation = 1` and `observed_generation = 0`
- AND the Gateway SHALL NOT be *converged*, so the control plane provisions it

#### Scenario: PLAT-DATA-06.02 -- Spec change advances generation
- GIVEN a Gateway with `generation` N that has been applied
  (`observed_generation == N`)
- WHEN a desired-spec field changes (the control plane writes a platform-managed field
  such as `image`)
- THEN the API server SHALL increment `generation` to N+1
- AND `observed_generation` SHALL remain N until the control plane re-applies

#### Scenario: PLAT-DATA-06.03 -- Control plane writes observed_generation back
- GIVEN a Gateway with `generation` N+1 and `observed_generation` N
- WHEN the control plane successfully re-applies the manifests
- THEN it SHALL set `observed_generation` to N+1 via `UpdateGatewayRequest`
- AND the API server SHALL accept the write despite `observed_generation` being
  read-only to REST clients

#### Scenario: PLAT-DATA-06.04 -- Out-of-range observed_generation is rejected
- GIVEN a Gateway with `generation` N+1 and `observed_generation` N
- WHEN an `UpdateGatewayRequest` sets `observed_generation` below N or above N+1
- THEN the API server SHALL reject the write
- AND `observed_generation` SHALL remain N

#### Scenario: PLAT-DATA-06.05 -- Health update does not advance generation
- GIVEN a converged Gateway with `generation` N
- WHEN the control plane writes an observed `phase`/`status`/`route_address`
- THEN `generation` SHALL remain N
- AND the Gateway SHALL remain converged

#### Scenario: PLAT-DATA-06.06 -- Generated configuration converges in the first pass
- GIVEN a new Gateway with `generation = 1` and no stored `oidc`
- WHEN the control plane provisions it and persists its generated `oidc`,
  which advances `generation` to 2
- THEN the control plane SHALL apply the workload from the stored generation-2
  record and SHALL set `observed_generation` to 2
- AND a later event for generation 2 SHALL NOT start another full apply
- AND a pass whose stored `oidc` already matches SHALL NOT write it again

#### Scenario: PLAT-DATA-06.07 -- A stale or overtaken event acknowledges only what it applied
- GIVEN a pass triggered by an event for generation N
- WHEN the stored record has advanced past N by the time the pass persists its
  generated configuration
- THEN the pass SHALL apply the stored record returned by that write and
  acknowledge that record's generation
- AND a generation that arrives after the snapshot was taken SHALL remain
  pending (`observed_generation < generation`) until its own pass applies it

#### Scenario: PLAT-DATA-06.08 -- Rename does not advance generation
- GIVEN a converged Gateway with `generation` N
- WHEN a user renames it
- THEN `generation` SHALL remain N
- AND the Gateway SHALL remain converged, so the control plane does not re-apply it

#### Scenario: PLAT-DATA-06.09 -- Exposure change does not advance generation
- GIVEN a converged `managed` Gateway with `generation` N and `service_exposure_generation` E
- WHEN its owner changes `service_discovery_enabled`
- THEN `generation` SHALL remain N and `service_exposure_generation` SHALL become E+1
- AND the control plane SHALL NOT start a full provisioning pass for the change

### Requirement: PLAT-DATA-07 -- Monotonic Provisioning Conditions

`provisioning_conditions` is a user-facing progress ladder (see
[gateway-provisioning-progress.spec.md](gateway-provisioning-progress.spec.md)).
The control plane's provisioning path is not serialized end to end: a watch
re-seed on reconnect, or two controller pods overlapping during a rollout, can
replay earlier-stage conditions for the same `generation`. A last-writer-wins
persist would let a completed step flip back to an earlier state, so a Gateway
that has reached `phase` `Running` could transiently report an unfinished step.

The API server SHALL enforce provisioning-condition progress monotonically per
generation, under the same per-row lock that guards `generation`:

- When an update advances `generation` (a desired-spec change), the API server
  SHALL clear the prior generation's `provisioning_conditions` so the new
  provisioning cycle repopulates them from the beginning.
- When an update does not advance `generation`, the API server SHALL merge the
  incoming conditions onto the persisted ones so that, per condition type, the
  status only moves forward along `Pending` -> `InProgress` -> `Complete`. A
  `Failed` status SHALL always be accepted (an operator must see a real
  failure), and a condition SHALL be able to recover from `Failed`. A condition
  present only in the persisted document SHALL be retained so a narrower write
  cannot drop a step that already completed.

#### Scenario: PLAT-DATA-07.01 -- Redundant reconcile pass does not regress a completed step
- GIVEN a Gateway at `generation` N whose `GatewayHealthy` condition is `Complete`
- WHEN a redundant reconcile pass writes `GatewayHealthy` as `InProgress` at the
  same `generation`
- THEN the API server SHALL keep `GatewayHealthy` as `Complete`

#### Scenario: PLAT-DATA-07.02 -- Spec change restarts provisioning conditions
- GIVEN a converged Gateway at `generation` N with all conditions `Complete`
- WHEN a desired-spec field changes (a control-plane write of a platform-managed field), advancing `generation` to N+1
- THEN the API server SHALL clear `provisioning_conditions`
- AND the control plane SHALL repopulate them for the new generation

#### Scenario: PLAT-DATA-07.03 -- Failure surfaces over a completed step
- GIVEN a Gateway at `generation` N whose `GatewayDeployed` condition is `Complete`
- WHEN a reconcile pass writes `GatewayDeployed` as `Failed` at the same
  `generation`
- THEN the API server SHALL record `GatewayDeployed` as `Failed`

### Requirement: PLAT-DATA-23 -- Gateway Field Ownership and Write Policy

The Gateway resource SHALL expose `name`, `additional_ca_bundle` and the field-specific
REST exceptions below after create, plus the create-only inputs at create (placement, and the
`dedicated_route` request flag, PLAT-DATA-26). Every other Gateway field SHALL be
owned by the control plane and SHALL NOT be writable by an externally-authored
caller. This is a single, authoritative, default-deny write policy: it is the
chokepoint through which REST `PATCH`, gRPC `UpdateGateway`, gRPC `CreateGateway`,
REST create, and `hsctl apply` all funnel, so no write surface can diverge from it.

`additional_ca_bundle` is user-authored trust material (which private CAs a
gateway's sandboxes should trust for egress), not platform provisioning config,
which is why it sits in the allowlist despite the default-deny posture; the
exception is recorded here and in the field policy so every new Gateway field
still forces an explicit ownership decision
(see [`openshell-gateway-additional-ca.spec.md`](./openshell-gateway-additional-ca.spec.md)).

**Writer classes.** Because every writer calls the same gateway service write funnel
(`Replace` for update, `Create` for create), the authorization layer SHALL mark each
write request with one of three caller kinds, and the field policy SHALL key off that
marker (enforced for gRPC and REST in [`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md),
"Requirement: Gateway Field Write Policy"):

| Writer class | How identified | May write |
|---|---|---|
| **User** | normal authenticated REST / gRPC / `hsctl apply` caller | the allowlist below |
| **Import** | control-plane gRPC request carrying the `x-hypershell-import-repository-id` metadata (the declarative `.hypershell` GitOps import; detected exactly as for import ownership) | the allowlist below - identical to a user |
| **Control plane** | control-plane gRPC request WITHOUT import metadata (the internal reconcile write-back path) | all fields (platform-managed and observed) |

The declarative `.hypershell` import is a NON-privileged writer: an import write
authenticates as the control plane but carries user-authored git content, so for
field-policy purposes it is treated exactly like a direct user and is held to the
same allowlist. Only the control plane's own internal reconcile logic (a
control-plane gRPC write WITHOUT import metadata) retains full write access.

**Allowlist (the ONLY non-privileged-writable fields).**

- UPDATE (REST `PATCH`, gRPC `UpdateGateway`): `name`, and `additional_ca_bundle`
  (user-authored trust material, not platform provisioning config; see
  [`openshell-gateway-additional-ca.spec.md`](./openshell-gateway-additional-ca.spec.md).
  The bundle is validated at the boundary -- PEM CERTIFICATE blocks only, no
  private keys, size-bounded -- and clearing it is a supported, declarative
  operation). A `platform:admin` REST `PATCH` may also change `target_bundle`
  (PLAT-DATA-33). An owner or
  administrator of a `managed` Gateway MAY change `service_discovery_enabled`
  through REST `PATCH` only (SEC-RBAC-40); it SHALL NOT be set back to absent.
  Control-plane writes, status replacements and imports SHALL preserve it.
- CREATE (REST create, gRPC `CreateGateway`): `name`, `additional_ca_bundle`, exactly one of `placement`
  or `cluster_id` (per "Requirement: Gateway Placement and Late Binding"), the
  create-only `dedicated_route` request flag (PLAT-DATA-26), and the create-only
  `workspace_mode` operator opt-in (the only caller-settable value is `operator`,
  and only for a caller holding `gateway:operator-workspace-creator` while the
  `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE` feature flag is enabled; see
  [`openshell-gateway.spec.md`](./openshell-gateway.spec.md), OSG-CORE-18, and
  [`gateway-operator-workspaces.spec.md`](./gateway-operator-workspaces.spec.md),
  OSG-OPWS-01). An Import caller SHALL NOT set `dedicated_route` or `workspace_mode`:
  the service funnel rejects an import create that sets either with 403, per
  PLAT-DATA-26 and OSG-OPWS-01.

For a User or Import caller, any field NOT in the allowlist SHALL be rejected when it
**differs from the stored value** (update) or is **set at all** (create), with the
rejected field named: `403 Forbidden` over REST, `PermissionDenied` over gRPC. For an
Import caller the rejection surfaces back through the `RepositoryReconciler` as a
failed import of that Gateway, so the git author sees the manifest is invalid.
Re-sending an unchanged platform-managed value SHALL be a no-op (not a rejection), so
`hsctl apply` and idempotent clients that resend the whole object still work; this
mirrors the existing "re-sending the stored `cluster_id` is not a reassignment"
pattern.

**Field ownership.** Every Gateway field SHALL be classified as exactly one of:

- **User-writable (allowlist):** `name` (create + update); `placement` / `cluster_id`
  (create only; `cluster_id` is otherwise control-plane-assigned by late binding and
  is NOT user-writable on update); `dedicated_route` (create only; persisted as a
  nullable boolean where NULL and false both mean not requested, and rejected with
  409 and delete-and-recreate guidance when an update adds, removes, or changes it -
 see PLAT-DATA-26); `additional_ca_bundle` (create + update; user-authored trust material, see
  [`openshell-gateway-additional-ca.spec.md`](./openshell-gateway-additional-ca.spec.md)); `workspace_mode` (create only, and only the `operator` value,
  only for a `gateway:operator-workspace-creator` caller; otherwise server-defaulted
  to `managed` and immutable after create - see OSG-CORE-18 and OSG-OPWS-01).
- **Platform-admin desired field:** `target_bundle` (update only, and only for a
  `platform:admin` caller; rejected for every other writer class, the control
  plane included - see PLAT-DATA-33 and SEC-RBAC-36).
- **Platform-managed (control-plane-only desired workload spec):** `image`,
  `supervisor_image`, `server_dns_names`, `oidc`, `route`, `tls_mode`,
  `service_type`, `external_dns`, `credential_driver`, `dev_build`,
  `dev_build_metadata`. These are purely platform-managed; no externally-authored
  input (direct user API or GitOps import) may declare them. The control plane sets
  them from its configuration and provisioning logic (for example the `GATEWAY_IMAGE`
  / `GATEWAY_SUPERVISOR_IMAGE` defaults, the per-gateway Keycloak OIDC client, and
  the derived ingress hostname). `workspace_mode` is platform-managed except for the
  create-only operator opt-in above: the API server applies `managed` at create when
  no value is supplied, accepts `operator` only from a
  `gateway:operator-workspace-creator` caller, and enforces the vocabulary and
  immutability for every writer class in the service funnel (see
  [`openshell-gateway.spec.md`](./openshell-gateway.spec.md), "OSG-CORE-18", and
  [`gateway-operator-workspaces.spec.md`](./gateway-operator-workspaces.spec.md),
  "OSG-OPWS-01").
- **Control-plane-observed (control-plane-only):** `status`, `phase`, `route_address`,
  `console_address`, `provisioning_conditions`, `gateway_version`,
  `observed_generation`, `active_sandbox_count`.
  `deployed_bundle` (PLAT-DATA-34) is also in this class.
- **Server-owned (no caller writes):** `namespace`, `generation`, `repository_id`,
  `source_commit_sha` (set only from the import metadata, PLAT-DATA-11, "Source
  commit"), `source_path` (set only by an import write, PLAT-DATA-11, "Source path"),
  and the timestamps. A change of `source_commit_sha` or `source_path` alone SHALL NOT
  advance `generation`.

**Default-deny guarantee.** Because the policy is an allowlist, a newly added Gateway
model field SHALL be control-plane-only automatically, with no per-field change. The
API server SHALL carry a field-census test that enumerates every Gateway model field
and asserts each is classified as user-writable (allowlisted) or control-plane-only;
the test SHALL FAIL when a field is added whose ownership is left undeclared, so the
default-deny rule is enforced in CI rather than by review alone.

This policy is consistent with the pre-existing read-only treatment of `oidc`
([`openshell-gateway-oidc.spec.md`](./openshell-gateway-oidc.spec.md),
"OSG-OIDC-01.02"), `generation`/`observed_generation` (PLAT-DATA-06),
`provisioning_conditions` (PLAT-DATA-07), `namespace` (PLAT-DATA-03),
`console_address`, and `active_sandbox_count`; it extends the same control-plane
ownership to the remaining workload fields.

#### Scenario: PLAT-DATA-23.01 -- User PATCH of a locked field is rejected

- GIVEN an existing Gateway and a `gateway:owner` user caller
- WHEN the user PATCHes a field outside the allowlist (for example `image`, `oidc`,
  `route`, `tls_mode`, `cluster_id`, `status`, or `phase`) to a value that differs
  from the stored one
- THEN the API server SHALL reject the request with `403 Forbidden` naming the field
- AND the stored Gateway SHALL be unchanged

#### Scenario: PLAT-DATA-23.02 -- User rename is accepted

- GIVEN an existing Gateway and a `gateway:owner` or `gateway:admin` caller
- WHEN the caller PATCHes only `name`
- THEN the API server SHALL accept the request and persist the new name

#### Scenario: PLAT-DATA-23.03 -- Resending an unchanged locked field is a no-op

- GIVEN a Gateway whose `image` is `I`
- WHEN a user caller sends an update that includes `image: I` (unchanged) and a new `name`
- THEN the API server SHALL accept the rename and SHALL NOT reject on `image`

#### Scenario: PLAT-DATA-23.04 -- User create may set only name, placement, and the create-only request flag

- GIVEN a create request from a user caller
- WHEN the request sets `name` and exactly one of `placement` or `cluster_id`, and
  nothing else (optionally plus `dedicated_route` (PLAT-DATA-26), or
  `workspace_mode = operator` for a caller holding `gateway:operator-workspace-creator`
  (OSG-OPWS-01))
- THEN the API server SHALL accept it
- WHEN the request additionally sets any platform-managed field (for example `image`
  or `oidc`), or sets `workspace_mode` to `shared`/`managed`, or sets
  `workspace_mode = operator` without the entitlement
- THEN the API server SHALL reject it with `400`/`403` naming the field

#### Scenario: PLAT-DATA-23.05 -- GitOps import is held to the same allowlist

- GIVEN a `.hypershell` Gateway manifest that declares a platform-managed field (for
  example `image`)
- WHEN the `RepositoryReconciler` imports it (an Import-kind write)
- THEN the API server SHALL reject the write naming the field
- AND the import of that Gateway SHALL fail so the git author sees the manifest is invalid

#### Scenario: PLAT-DATA-23.06 -- Control-plane internal write retains full access

- GIVEN a control-plane gRPC `UpdateGateway` with NO import metadata
- WHEN it writes platform-managed or observed fields (for example `image`, `route`,
  `status`, `phase`, `route_address`, `console_address`, `observed_generation`)
- THEN the API server SHALL accept the write

#### Scenario: PLAT-DATA-23.07 -- A new model field defaults to control-plane-only

- GIVEN a new field is added to the Gateway model without being added to the allowlist
- WHEN the field-census test runs
- THEN it SHALL fail until the field's ownership is explicitly declared
- AND until then a user or import write of the field SHALL be rejected

### Requirement: PLAT-DATA-33 -- Gateway Target Bundle

A Gateway SHALL carry an optional `target_bundle` string. It names the release
bundle a platform administrator wants the Gateway to run. It is how a new
OpenShell release reaches an existing Gateway.

**Format.** `target_bundle` is `<bundle>` or `<bundle>#<token>`.

- `<bundle>` is a release bundle name, a controller image reference (the
  value `deployed_bundle` shows when no bundle name is configured,
  PLAT-DATA-34), or the reserved value `current`.
- `current` means "the bundle this Gateway's controller runs". Clusters without
  a bundle name, such as Kind and ephemeral PR environments, use it.
- Everything from the first `#` on is a reapply token. It is ignored when the
  target is compared with a bundle. Changing only the token still changes the
  field, so it applies the same bundle again (for example `b2#1` to `b2#2`).

**Writing.** Only a `platform:admin` caller may set or change `target_bundle`,
through REST `PATCH` (SEC-RBAC-36). Clearing it (an empty string) is also a
change. Every other caller, the declarative import, and the control plane
SHALL NOT change it; a change from any of them is rejected naming the field.
The API server SHALL NOT check whether the bundle exists or runs anywhere.

**Generation.** `target_bundle` is desired state. A change of it SHALL advance
`generation` (PLAT-DATA-06) and restart the provisioning conditions
(PLAT-DATA-07).

**Applying.** The control plane is the only judge of whether it can apply a
target. On a pass for an unconverged Gateway it SHALL compare the target,
without its token, with its own bundle identity (PLAT-DATA-34):

1. No target, `current`, or a match: it applies the Gateway as usual and
   records `observed_generation` and `deployed_bundle`.
2. No match: it SHALL change nothing on the cluster. It SHALL NOT advance
   `observed_generation`, so the target stays pending. It SHALL set the
   `GatewayDeployed` provisioning condition to `Pending` with a message naming
   both bundles, for example "target bundle B2 is not available on this
   cluster; its controller runs B1".

**Unattended upgrade.** A pending target is applied without further action as
soon as the Gateway's controller runs that bundle: the restarted controller
re-reads every Gateway, finds this one unconverged, and applies it. An
administrator who sets a target ahead of a rollout therefore schedules an
unattended upgrade. A Gateway without a target never changes bundle because of
a controller rollout alone.

#### Scenario: PLAT-DATA-33.01 -- Administrator sets a target bundle
- GIVEN a converged Gateway with `generation` N
- WHEN a `platform:admin` caller PATCHes `target_bundle` to B2
- THEN the API server SHALL store B2 and advance `generation` to N+1
- AND `observed_generation` SHALL remain N

#### Scenario: PLAT-DATA-33.02 -- Matching controller applies the target
- GIVEN a Gateway with `target_bundle` B2 that is not converged
- WHEN its controller runs bundle B2
- THEN the control plane SHALL apply the Gateway
- AND it SHALL record the new `observed_generation` and `deployed_bundle` B2

#### Scenario: PLAT-DATA-33.03 -- Unavailable target stays pending
- GIVEN a Gateway with `target_bundle` B2 that is not converged
- WHEN its controller runs bundle B1
- THEN the control plane SHALL change nothing on the cluster
- AND `observed_generation` SHALL remain unchanged
- AND the `GatewayDeployed` condition SHALL be `Pending` with a message naming B2 and B1
- AND the health reconciler SHALL NOT mark that condition `Complete` while the Gateway's generation is not applied

#### Scenario: PLAT-DATA-33.04 -- Pending target applies after a rollout
- GIVEN a Gateway whose `target_bundle` B2 is pending under a B1 controller
- WHEN a B2 controller starts on its cluster
- THEN the control plane SHALL apply the Gateway without further action

#### Scenario: PLAT-DATA-33.05 -- A new token reapplies the same bundle
- GIVEN a converged Gateway with `target_bundle` `B1#1` and `deployed_bundle` B1
- WHEN a `platform:admin` caller PATCHes `target_bundle` to `B1#2`
- THEN `generation` SHALL advance
- AND the B1 controller SHALL apply the Gateway again

#### Scenario: PLAT-DATA-33.06 -- current targets the controller's own bundle
- GIVEN a Gateway on a Kind cluster whose controller has no bundle name
- WHEN a `platform:admin` caller sets `target_bundle` to `current` or `current#<token>`
- THEN the controller SHALL apply the Gateway with its own build

#### Scenario: PLAT-DATA-33.07 -- Only platform:admin may change the target
- GIVEN an existing Gateway
- WHEN a `gateway:owner` PATCHes `target_bundle`
- THEN the API server SHALL reject it with `403 Forbidden` naming the field
- AND a control-plane or import `UpdateGateway` SHALL NOT change the stored value

### Requirement: PLAT-DATA-34 -- Deployed Bundle Field

A Gateway SHALL carry a read-only `deployed_bundle` string. It names the
control-plane build that ran the Gateway's last successful provisioning pass.
Readers use it to tell which release a Gateway is running.

The control plane SHALL write `deployed_bundle` through the same
`UpdateGateway` back-channel and in the same write that records
`observed_generation` after a successful pass (PLAT-DATA-06.03). It SHALL write
it after every successful pass, whatever triggered the pass: a spec change, a
target bundle change, a fleet policy-defaults change, or a retry.

The value SHALL be:

1. The value of the controller setting `HYPERSHELL_BUNDLE`, when that setting is
   set and not empty. A release deployment sets it to the release bundle name.
2. Otherwise, the controller's own image reference as read from its Pod status,
   pinned by digest when one is reported (the same value the policy interceptor
   sidecar uses, PLAT-PGP-09).

When neither is known, the control plane SHALL leave `deployed_bundle`
unchanged.

A failed pass SHALL NOT change `deployed_bundle`. Writing `deployed_bundle`
SHALL NOT advance `generation`. It is a control-plane-observed field
(PLAT-DATA-23): a user or import write that changes it is rejected.

| Setting | Required | Default | Meaning |
|---|---|---|---|
| `HYPERSHELL_BUNDLE` | No | Unset: use the controller image reference | Release bundle identity written to `deployed_bundle` |

#### Scenario: PLAT-DATA-34.01 -- Successful pass records the configured bundle
- GIVEN a controller with `HYPERSHELL_BUNDLE` set to B
- WHEN it successfully applies a Gateway
- THEN the Gateway's `deployed_bundle` SHALL be B
- AND `generation` SHALL NOT advance because of that write

#### Scenario: PLAT-DATA-34.02 -- Without a bundle the controller image is recorded
- GIVEN a controller with no `HYPERSHELL_BUNDLE`
- WHEN it successfully applies a Gateway
- THEN the Gateway's `deployed_bundle` SHALL be the controller's own image
  reference, pinned by digest when the Pod status reports one

#### Scenario: PLAT-DATA-34.03 -- A failed pass keeps the previous value
- GIVEN a Gateway whose `deployed_bundle` is B1
- WHEN a provisioning pass by a controller with bundle B2 fails
- THEN `deployed_bundle` SHALL remain B1

### Requirement: PLAT-DATA-26 -- Gateway Dedicated Route Request Field

The Gateway create contract SHALL include an optional, create-only, boolean
`dedicated_route` request field: the user-facing opt-in to the dedicated per-gateway
route and wildcard certificate path
([`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md),
"Requirement: Per-Gateway Dedicated Route and Certificate", OSG-ROUT-12). The field
is in the same ownership class as `placement`/`cluster_id` (PLAT-DATA-23): writable
only at create, never on update.

**Persistence.** `dedicated_route` SHALL be persisted as a nullable boolean column
on the Gateway (NULL for every Gateway created without the request, including every
pre-existing Gateway). NULL and `false` SHALL both mean "not requested". The field
SHALL be exposed readOnly on Gateway responses over REST, gRPC, and the OpenAPI
contract; it records that the request was made, for display and audit.

**Translation at create.** When a create request sets `dedicated_route = true` and
supplies no `route`, the API server SHALL apply, in the service write funnel, the
platform-managed route opt-in the control plane already keys on:
`route = {"certificate": {}}`. This is a server-applied create
default on the precedent of `workspace_mode`
([`openshell-gateway.spec.md`](./openshell-gateway.spec.md), OSG-CORE-18), applied
after the field policy (so the applied route is never mistaken for a caller-supplied
one) and validated by the same `route.certificate` shape check an authored route
must satisfy. An explicit control-plane-authored `route` SHALL win: the request flag
SHALL NOT overwrite or amend a supplied route document. A request that does not set
the flag (absent or explicit `false`) SHALL NOT have the route document written by this path.

**Entitlement.** Requesting `dedicated_route` SHALL require the platform-wide
`gateway:dedicated-route-creator` role (`platform:admin` also qualifies), enforced
at the two create boundaries - the REST gateway Create handler and the gRPC
`CreateGateway` handler - because the check is body-dependent and cannot live in
the path authorization middleware, which never sees the request body. A rejected
request SHALL return 403 (`PermissionDenied` over gRPC) with a reason naming the
role and the rate-limit rationale (a dedicated per-gateway route and certificate is
a rate-limited resource). See
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md),
"Requirement: Gateway Dedicated Route Creator Role" (SEC-RBAC-20).

**Import rejection.** The declarative `.hypershell` GitOps import SHALL NOT request
`dedicated_route`: the service funnel SHALL reject an Import-kind create that sets
it with 403 and an actionable message (the entitlement is granted per user, and an
import is authored by a Repository rather than a user who can hold it). Privileged
control-plane writes bypass the entitlement gate.

**Create-only immutability.** Changing `dedicated_route` after create SHALL be
rejected for every writer class, the control plane included, with 409 and
delete-and-recreate guidance; the check runs in the service write funnel before
the default-deny field policy, so the caller gets the specific reason rather than
the generic field rejection. Adding the request to a Gateway created without it,
and removing or falsifying it on a Gateway created with it, are both changes; NULL
vs `false` is not (both mean not requested), so an idempotent client that resends
the stored object is not rejected. The REST `PATCH` contract (name only) rejects
the field at the boundary naming it.

#### Scenario: PLAT-DATA-26.01 -- Create with dedicated_route applies the route opt-in

- GIVEN a user create request carrying `name`, placement, and `dedicated_route = true`,
  and no `route`
- WHEN the API server processes the create
- THEN it SHALL persist the Gateway with `route = {"certificate": {}}`
- AND `dedicated_route` SHALL read back as true on the response, over REST and gRPC
- AND a create that does not set the flag (absent or explicit `false`) SHALL be
  persisted with no route document, with `dedicated_route` false

#### Scenario: PLAT-DATA-26.02 -- An explicit control-plane route wins

- GIVEN a control-plane create carrying `dedicated_route = true` and an explicit
  route document
- WHEN the API server processes the create
- THEN it SHALL keep the explicit route verbatim
- AND the request flag SHALL NOT overwrite or amend it

#### Scenario: PLAT-DATA-26.03 -- Requesting the flag requires the entitlement

- GIVEN a caller holding only `gateway:creator`
- WHEN the caller creates a Gateway with `dedicated_route = true` (REST or gRPC)
- THEN the API server SHALL reject the create with 403 naming
  `gateway:dedicated-route-creator` and the rate-limit rationale
- AND no Gateway SHALL be persisted
- GIVEN a caller holding `gateway:dedicated-route-creator` or `platform:admin`
- WHEN the caller creates a Gateway with `dedicated_route = true`
- THEN the API server SHALL accept it and apply the translation
- AND a create that does not request the flag needs no entitlement

#### Scenario: PLAT-DATA-26.04 -- GitOps import may not request the flag

- GIVEN an Import-kind create (a `.hypershell` Gateway manifest rendered by the
  `RepositoryReconciler`) that sets `dedicated_route = true`
- WHEN the create reaches the service funnel
- THEN it SHALL be rejected with 403 and a message directing the author to create
  the gateway directly (hsctl or the web console)
- AND an import create that leaves the flag unset is unaffected

#### Scenario: PLAT-DATA-26.05 -- dedicated_route is create-only

- GIVEN a Gateway created without the request
- WHEN any writer class (user, import, or control plane) updates it to set
  `dedicated_route = true`
- THEN the update SHALL be rejected with 409 and delete-and-recreate guidance
- GIVEN a Gateway created with `dedicated_route = true`
- WHEN any writer class removes or falsifies it on update
- THEN the update SHALL likewise be rejected with 409

#### Scenario: PLAT-DATA-26.06 -- Resending the stored value is a no-op

- GIVEN a Gateway created with `dedicated_route = true` and the server-applied route
- WHEN an update resends the stored Gateway unchanged
- THEN the update SHALL be accepted
- AND changing NULL to `false`, or `false` to NULL, SHALL NOT be treated as a change

#### Scenario: PLAT-DATA-26.07 -- The entitlement check fails closed

- GIVEN a create that requests `dedicated_route` from a user caller whose identity
  or role-binding lookup is unavailable
- WHEN the create boundary evaluates the entitlement
- THEN a missing identity or an unwired lookup SHALL fail closed with the 403
  rejection
- AND a lookup failure SHALL surface as a server error rather than an authorization
  denial, so a transient database problem does not tell the caller to request a role
  it may already hold

### Requirement: PLAT-DATA-32 -- ManagedCluster Health Verdict Field

`ManagedCluster` SHALL carry a nullable `health` field holding the spoke-reported
on-cluster self-check verdict (`managed-cluster-self-healthcheck.spec.md`,
PLAT-HLTH-03). The field SHALL be written only by the registering control plane,
through the registration/heartbeat path (`managed-cluster-registration.spec.md`,
PLAT-CLUS-16); it SHALL be read-only to generic `POST /managed_clusters` and
`PATCH /managed_clusters/{id}` requests, which SHALL NOT assign or modify it. The
API server SHALL surface it on `GET /managed_clusters` and
`GET /managed_clusters/{id}` over REST and gRPC.

`health` is distinct from the other two cluster signals and SHALL NOT be conflated
with them: `last_seen_at` is passive liveness (PLAT-CLUS-05) and remains the
liveness floor, the control-plane-reconciler-owned `status` is the hub's view of
cluster state, and `health` is the spoke's own operational-readiness verdict. The
stored verdict SHALL follow the shape in PLAT-HLTH-03 (an `overall` rollup, an
`observed_at`, a `duration_ms`, and a `conditions` list). It SHALL be null until
the first verdict is reported.

#### Scenario: PLAT-DATA-32.01 -- Health is control-plane-reported and read-only elsewhere

- GIVEN a registered `ManagedCluster`
- WHEN a `PATCH /managed_clusters/{id}` request attempts to set `health`
- THEN the API server SHALL NOT modify the stored verdict
- AND a heartbeat from the registering control plane SHALL be able to update it

#### Scenario: PLAT-DATA-32.02 -- Health surfaced on reads

- GIVEN a `ManagedCluster` whose control plane has reported a verdict
- WHEN a client reads `GET /managed_clusters/{id}`
- THEN the response SHALL include the stored `health` verdict
- AND a cluster that has never reported one SHALL read back `health` as null

### Requirement: PLAT-DATA-08 -- AgentRuntime as a Top-Level Resource

`AgentRuntime` SHALL be a top-level HyperShell API resource. It references a `Gateway` (which it connects to and whose placement determines where it runs) and a `SandboxTemplate` (the worker execution environment). It MAY reference a `Repository` through a nullable `repository_id` foreign key. It owns exactly one `AgentWorkspace` and one or more `SecretSource` declarations. Schedule configuration (cron expression, coordinator image, concurrency policy, login refresh interval) is embedded directly on `AgentRuntime`.

`cluster_id` SHALL be optional on create. When omitted, the `AgentRuntime`'s scheduling cluster SHALL be derived from its referenced `Gateway`: the runtime's resources run on whichever `ManagedCluster` the Gateway's capability-label placement resolves to (see [`gateway-provision-placement.spec.md`](../web-console/gateway-provision-placement.spec.md)). This keeps an agent fully declarable - a client declares a Gateway by placement type, references it by name, and never pins a concrete cluster.

An `AgentRuntime` SHALL NOT embed gateway-backend-specific fields such as provider driver names or credential environment variable names. Those are translation concerns of the controller.

`repository_id` SHALL be nullable. When set, it SHALL reference an existing `Repository`. Deleting a `Repository` that is still referenced by an `AgentRuntime` SHALL be rejected with 409, also when the `Repository` imported the `AgentRuntime` (PLAT-DATA-46).

#### Scenario: PLAT-DATA-08.01 -- Create AgentRuntime

- GIVEN a valid `gateway_id` and `sandbox_template_id`, and no `cluster_id`
- AND a valid `cron` expression and `coordinator_image`
- WHEN a POST request is made to `/api/hypershell/ext/agent_runtimes`
- THEN a new `AgentRuntime` is created with status `Pending`
- AND its scheduling cluster is derived from the referenced Gateway's placement
- AND the controller begins reconciliation: applies cluster resources and provisions the `AgentWorkspace` on the gateway

#### Scenario: PLAT-DATA-08.02 -- Parameters Map Is Bounded

- GIVEN an `AgentRuntime` create request with `parameters`
- WHEN the API server validates the request
- THEN `parameters` SHALL NOT contain keys that collide with the controller's reserved env var namespace (`GATEWAY_*`, `OIDC_*`, `OPENSHELL_*`)
- AND the API server SHALL reject the request with 400 if any reserved key is present

---

### Requirement: PLAT-DATA-09 -- AgentRuntime Repository Selector

An `AgentRuntime` MAY carry a nullable `selector`: a list of label strings that
turns the runtime into a repository scanner. When `selector` is non-empty, the
coordinator SHALL query the runtime's referenced `Repository` for work items
(issues and pull requests) and SHALL treat an item as matched when it carries
**any** of the selected labels (match-any). For each matched item the coordinator
SHALL launch one sandbox from the runtime's `sandbox_template_id`.

`selector` SHALL be valid only when `repository_id` is also set. The API server
SHALL reject a create or update that sets a non-empty `selector` without a
`repository_id` with 422. An empty or absent `selector` leaves the runtime a
plain scheduled agent that does not scan a repository.

#### Scenario: PLAT-DATA-09.01 -- Reviewer Agent Scans a Repository by Label

- GIVEN an `AgentRuntime` with `repository_id` set and `selector = ["agent/reviewable"]`
- WHEN the coordinator runs the runtime's scan
- THEN it SHALL query the referenced `Repository` for issues and pull requests labeled `agent/reviewable`
- AND it SHALL launch one sandbox from `sandbox_template_id` per matched item

#### Scenario: PLAT-DATA-09.02 -- Selector Without Repository Is Rejected

- GIVEN an `AgentRuntime` create or update request with a non-empty `selector`
- AND no `repository_id`
- WHEN the API server validates the request
- THEN it SHALL reject the request with 422

#### Scenario: PLAT-DATA-09.03 -- Match-Any Across Multiple Labels

- GIVEN an `AgentRuntime` with `selector = ["agent/reviewable", "agent/ready"]`
- WHEN the coordinator scans the referenced `Repository`
- THEN an item carrying either label SHALL be matched
- AND each matched item SHALL yield exactly one sandbox

---

### Requirement: PLAT-DATA-10 -- Repository as a Top-Level Resource

`Repository` SHALL be a top-level ADLC extension resource at
`/api/hypershell/ext/repositories`. A `Repository` is a registration of a git
repository; only a public repository can verify (PLAT-DATA-37). It records the
repository, its immutable forge identity (PLAT-DATA-37),
and its verification state (PLAT-DATA-38), so that server-side processes (repository
scanning and declarative import) can read it, and so that CI trust can be anchored to
a repository that proved control of its registration. A `Repository` SHALL NOT store a
credential. The only secret value that it holds is the registration challenge
(PLAT-DATA-38), which the API server shows only to the registrant and the owners
(PLAT-DATA-41).

Fields that a client sets:

| Field | Type | Description |
|---|---|---|
| `name` | string | Human-readable identifier for the repository registration |
| `url` | string | Git remote URL of the repository (e.g. `https://github.com/openshift-online/hypershell`). Set at create only |
| `provider` | string | Forge type: `github` (extensible). Set at create only |
| `secret_source_id` | string (FK, OPTIONAL) | OPTIONAL reference to a `SecretSource` whose credential the `RepositoryReconciler` sends when it reads the repository. For verification it only raises the anonymous forge rate limit: it does not make a private repository acceptable or verifiable (PLAT-DATA-37). The legacy import of a private repository still reads it with this credential, as before verification (PLAT-DATA-44): in the verification mode `observe`, and in the grace import of the mode `enforce` until a report shows that the repository is not public. For a GitHub `Repository` the referenced material is the GitHub App PEM (plus `app_id` / `installation_id`), not a static installation token; the `RepositoryReconciler` mints the short-lived installation token from the PEM (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md), "GitHub App Credentials via app-installation-token"). The abstract secret model keeps material in a backend, not in the database |
| `default_branch` | string | Branch that the legacy import reads (PLAT-DATA-44, "Import source"). It does not select the content of an import at a verified commit (see "Import source" below). Set at create only |
| `import_path` | string | Directory that the legacy import reads (default `.hypershell`). It does not select the content of an import at a verified commit (see below). Set at create only |

Read-only fields:

| Field | Type | Description |
|---|---|---|
| `status` | string | Import health: each `PlatformServiceAccount` import refusal and import error, or the one line that says the import could not read or render the content (PLAT-PSA-27, "Status format" and "Import errors"). The web console shows it (`web-console/repository-registrations.spec.md`, WEB-REPO-17 and WEB-REPO-18). Only the `RepositoryReconciler` writes it, through the status-only write of SEC-RBAC-38; no REST request sets it |
| `forge_repository_id`, `forge_owner_id`, `forge_full_name`, `forge_default_branch` | string | The forge identity and metadata (PLAT-DATA-37) |
| `registrant`, `owners`, `verification_state`, `verification_reason`, `challenge_id`, `challenge`, `instance_url`, `pending_expires_at`, `verified_at`, `verified_commit_sha`, `pull_request`, `import_source`, `import_allowed`, `verification_requested_at` | see PLAT-DATA-38, PLAT-DATA-43, and PLAT-DATA-44 | The verification state, the proof, its owners, the import source, and the last verification request |
| `verification_mode`, `enforce_would_block` | see PLAT-DATA-44 | The verification mode of the instance, and what the mode `enforce` blocks for this registration |
| `imported_resources` | object, see PLAT-DATA-46 | What a delete of the registration removes, and whether a delete would be refused. Only in the response of a get by ID, and only to a caller who may delete the registration (PLAT-DATA-46, "Visibility of what a delete removes") |

The API server SHALL take each read-only field only from its own source (the forge
response, the observation report of PLAT-DATA-40, the verification request of
PLAT-DATA-43, or the import status write). It SHALL ignore a client value of a
read-only field in a REST create and in a REST `PATCH`.

**Writable after create.** `secret_source_id` SHALL be the only field that a REST
`PATCH` changes, in both verification modes (PLAT-DATA-44). `name`, `url`, `provider`,
`default_branch`, and `import_path` are set at create only. A `PATCH` that sets one of them to a value other than the stored value
SHALL return `400 Bad Request` whose `reason` starts with `repository_field_read_only:`
and names the field, and SHALL change nothing. A `PATCH` that sends the stored value of
such a field SHALL be accepted and SHALL leave that field unchanged, as for a locked
`Gateway` field (PLAT-DATA-23). A `url` is the stored value when it names the same
repository under the comparison of PLAT-DATA-10, "Normalized URL" (for example the
scp-like form, a trailing `.git` or `/`, or another host letter case); a `url` that
names another repository is a change. `default_branch` and `import_path` have an effect only
on the legacy import (PLAT-DATA-44, "Import source"), so no change after create is
needed.

`provider` SHALL be validated against the supported provider set. `secret_source_id`
is OPTIONAL. When `secret_source_id` is set it SHALL reference an existing
`SecretSource`, and the create or update SHALL be rejected when it does not. When
`secret_source_id` is empty or absent it SHALL NOT be foreign-key validated: an empty
value SHALL NOT be rejected and SHALL NOT produce the "does not reference an existing
SecretSource" error. When a `Repository` has no `secret_source_id`, the
`RepositoryReconciler` reads it anonymously or with the platform credential (see [`control-plane.spec.md`](./control-plane.spec.md),
"Declarative `.hypershell` Import Reconciliation", and step 1 of "Requirement:
Declarative `.hypershell` Import" below).

**Accepted URL forms.** A create SHALL accept `url` only in one of these two forms. It
SHALL reject any other value with `400 Bad Request` and SHALL change nothing:

- an absolute `https` URL with a host, with no user information, query, or
  fragment, and with a path of at least two non-empty segments: the owner or
  group, and the repository name (for example
  `https://github.com/openshift-online/hypershell`);
- the scp-like Git form `git@<host>:<path>` with a non-empty host and a path of at
  least two non-empty segments (for example
  `git@github.com:openshift-online/hypershell.git`).

The API server SHALL count the path segments after it removes trailing `/`
characters and one trailing `.git`. The host rule of PLAT-DATA-37 ("Accepted host")
also applies.

**Normalized URL.** The API server SHALL normalize `url` before it stores or compares
it. It SHALL write the scp-like form as `https://<host>/<path>`, lowercase the scheme
and the host, remove trailing `/` characters, and remove one trailing `.git` from the
path. The stored `url` of a new record is its normalized form. The comparison SHALL
normalize a stored value in the same way, so a record stored before this rule also
counts. The repository path that the PlatformServiceAccount self-trust check
(`platform-service-accounts.spec.md`, PLAT-PSA-27) and the `CITrust` repository
lookup (PLAT-DATA-42) use is the path of the normalized `url` without the leading
`/`.

**Unique among Verified registrations.** No two `Verified` registrations SHALL name
the same repository. Two registrations name the same repository when their normalized
`url` values are equal, compared ASCII case-insensitively, or when their
`forge_repository_id` values are equal and not empty. A `Pending` registration SHALL NOT block
another registration of the same repository, so that a registration that a squatter
starts cannot block the real one (PLAT-DATA-38). A create SHALL return `409 Conflict`
and SHALL change nothing only when a `Verified` registration names the same
repository. The 409 body SHALL be the ext API `Error` object, and its `reason` SHALL
start with `repository_url_conflict:` and name the normalized `url` of the request. The
409 body SHALL be the same for every caller, and SHALL NOT carry the `id`, `name`,
`owners`, `registrant`, `verification_state`, or any other field of the existing
registration, because that registration need not be visible to the caller
(PLAT-DATA-41, "Visible registrations"). The API server
SHALL make the check and the write in one atomic step, so that concurrent creates
and verifications cannot give two `Verified` registrations of one repository.

**No rights from registration.** Registering a `Repository` SHALL give the registrant
no right on the registration other than those of PLAT-DATA-41, and no right on the
resources that the `Repository` imports. The owners of a registration are the users
that its registration file lists (PLAT-DATA-38, PLAT-DATA-39). The owners of an
imported `PlatformServiceAccount` come only from its manifest (PLAT-PSA-27).

**Import source.** The API server sets the read-only `import_source` of each
`Repository` (PLAT-DATA-44, "Import source"). When it is `verified_commit`, the
`RepositoryReconciler` SHALL import every importable Kind from the `.hypershell` root
of the default branch that the forge reports, at a commit that a report verified,
whatever `default_branch` and `import_path` say (PLAT-DATA-38). Thus the registrant,
who sets both fields, cannot choose the content that is imported. When it is
`legacy`, the import reads the `import_path` subtree at `default_branch`, as before
verification. The import SHALL import a `PlatformServiceAccount` only from the
`.hypershell` root of the forge default branch also in the legacy import, and SHALL
refuse each declared `PlatformServiceAccount` there and report the reason in `status`
when the content that it read is another branch or directory
(`platform-service-accounts.spec.md`, PLAT-PSA-27, refusal 7).

`SecretSource` ownership is UNCHANGED by this optionality: a `SecretSource` stays
owned by its `agent_runtime_id` and `agent_runtime_id` stays required (see
"Requirement: SecretSource"). With late binding the cluster-local Vault is not known
until the owning `AgentRuntime`'s gateway is assigned a `ManagedCluster`, so the
`AgentRuntime` owner is what resolves to a Vault; a `Repository`- or platform-scoped
`SecretSource` would have no cluster to bind to. A `Repository` of a public repository
needs no credential.

#### Scenario: PLAT-DATA-10.01 -- Register a Repository with a credential

- GIVEN a valid `url` of a public repository, `provider = github`, and a `secret_source_id` referencing an existing `SecretSource`
- WHEN a POST request is made to `/api/hypershell/ext/repositories`
- THEN a new `Repository` is created in the state `Pending`
- AND the `RepositoryReconciler` sends the referenced credential when it reads the repository

#### Scenario: PLAT-DATA-10.02 -- Register a public Repository with no credential

- GIVEN a valid `url` of a public repository and `provider = github` and NO `secret_source_id`
- WHEN a POST request is made to `/api/hypershell/ext/repositories`
- THEN a new `Repository` is created in the state `Pending` without a 400 and without a foreign-key error
- AND the `RepositoryReconciler` reads the repository anonymously (no `Authorization` header) when no platform credential is configured

#### Scenario: PLAT-DATA-10.03 -- Reject a Repository that names a nonexistent SecretSource

- GIVEN a `secret_source_id` that does not reference any existing `SecretSource`
- WHEN a POST request is made to `/api/hypershell/ext/repositories`
- THEN the API server SHALL reject the request with a validation error
- AND the error SHALL state that the `secret_source_id` does not reference an existing `SecretSource`

#### Scenario: PLAT-DATA-10.04 -- Repository Deletion Blocked by Referencing AgentRuntime

- GIVEN a `Repository` referenced by an `AgentRuntime` via `repository_id`
- WHEN an owner of the `Repository` makes a DELETE request for it
- THEN the API server SHALL reject the request with 409 whose `reason` starts with `repository_in_use:` (PLAT-DATA-46)
- AND the response SHALL identify the blocking `AgentRuntime` by its `name` and its ID

#### Scenario: PLAT-DATA-10.05 -- A verified repository can be registered once

- GIVEN a `Verified` `Repository` with `url` `https://github.com/openshift-online/hypershell`
- WHEN a caller creates a `Repository` with `url` `https://GitHub.com/OpenShift-Online/HyperShell.git/`
- THEN the API server SHALL return `409 Conflict` whose `reason` starts with `repository_url_conflict:`
- AND no second `Repository` SHALL be created
- AND a create with `url` `git@github.com:openshift-online/hypershell.git` SHALL get the same `409` response

#### Scenario: PLAT-DATA-10.06 -- default_branch does not select the imported content

- GIVEN an instance in the verification mode `enforce` (PLAT-DATA-44)
- AND the forge reports `main` as the default branch of the repository of the `Verified` `Repository` R1
- AND R1 has `default_branch` `release-1` and `import_path` `deploy`
- WHEN the `RepositoryReconciler` imports R1
- THEN it SHALL read the `.hypershell` root of `main` for every importable Kind
- AND it SHALL read no content from `release-1` or from `deploy`

#### Scenario: PLAT-DATA-10.07 -- The stored URL is normalized

- GIVEN no `Repository` has the repository `acme/app`, and `acme/app` is public
- WHEN a caller creates a `Repository` with `url` `git@GitHub.com:acme/app.git`
- THEN the API server SHALL create it with `url` `https://github.com/acme/app`

#### Scenario: PLAT-DATA-10.08 -- Other URL forms are rejected

- GIVEN a create request whose `url` is `http://github.com/acme/app`, `ssh://git@github.com/acme/app.git`, `https://token@github.com/acme/app`, `https://github.com`, or `https://github.com/acme`
- WHEN the request is sent to `/api/hypershell/ext/repositories`
- THEN the API server SHALL return `400 Bad Request`
- AND no `Repository` SHALL be created

#### Scenario: PLAT-DATA-10.09 -- A pending registration does not block another registration

- GIVEN user-x created the `Pending` `Repository` R1 with `url` `https://github.com/acme/app`
- WHEN user-m creates a `Repository` with `url` `https://github.com/acme/app`
- THEN the API server SHALL create the `Pending` `Repository` R2 with its own `challenge_id` and `challenge`
- AND R1 SHALL be unchanged

#### Scenario: PLAT-DATA-10.10 -- Only the credential reference changes after create

- GIVEN the `Verified` `Repository` R1 with `owners` `[maint-1]`, `default_branch` `main`, and `import_path` `.hypershell`
- WHEN maint-1 sends a `PATCH` for R1 that sets `default_branch` to `release-1`, or `import_path` to `deploy`
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `repository_field_read_only:` and names the field
- AND R1 SHALL be unchanged
- AND a `PATCH` by maint-1 that sets `secret_source_id` to an existing `SecretSource` and sends `default_branch` `main` SHALL succeed and change only `secret_source_id`
- AND a `PATCH` by maint-1 that sends `url` `git@github.com:acme/app.git` or `https://github.com/acme/app.git/` for R1 with `url` `https://github.com/acme/app` SHALL be accepted and leave `url` unchanged, and a `PATCH` that sends `url` `https://github.com/acme/other` SHALL return `400 Bad Request` whose `reason` starts with `repository_field_read_only:`

#### Scenario: PLAT-DATA-10.11 -- A URL conflict shows nothing of the existing registration

- GIVEN user-a registered the `Repository` R1 for `https://github.com/acme/app`, and R1 is `Verified` with `owners` `[maint-1]`
- WHEN user-b, a `gateway:creator` who is not an owner of R1, creates a `Repository` with `url` `https://github.com/acme/app`
- THEN the API server SHALL return `409 Conflict` whose `reason` is `repository_url_conflict: https://github.com/acme/app`
- AND the body SHALL NOT contain the `id` or the `name` of R1, `user-a`, `maint-1`, or the verification state of R1
- AND the same create by maint-1 SHALL get the same body

**Anonymous-read rate limit.** The unauthenticated GitHub REST API is rate limited
to roughly 60 requests per hour. A public-repository import loop that re-reads the
whole subtree on every short fixed-interval tick exhausts this budget. The PRIMARY
mitigation is the event-driven import with a slow hourly drift re-check and a
CONDITIONAL upstream fetch (`If-None-Match`/ETag or branch head commit SHA compare):
an unchanged subtree costs no heavy git-tree or file reads, which keeps the
steady-state import within the anonymous limit even with no credential (see
[`control-plane.spec.md`](./control-plane.spec.md), "Declarative `.hypershell` Import
Reconciliation"). A configured platform GitHub token (`cfg.GitHubTokenFile`, already
present in the control plane) additionally raises the limit without any
per-`Repository` `SecretSource`.

### Requirement: PLAT-DATA-37 -- Public Repositories and Recorded Forge Identity

Repository verification supports public repositories only: a repository that the forge
serves to an anonymous reader. A private repository, an internal repository, and a
repository that the forge does not find can never verify (PLAT-DATA-40). The read-only
HyperShell forge App that private repositories would need is not supported. In the
verification mode `enforce` (PLAT-DATA-44), a create of such a `Repository` SHALL be
rejected. In the mode `observe`, the create checks of this requirement are advisory: the
create SHALL succeed for every `Repository` that a create accepted before verification,
and the registration records what `enforce` would refuse (see "Result by mode" below).

**Accepted host.** For `provider` `github`, the host of the normalized `url` SHALL be
`github.com`. The API server reads the forge identity from the GitHub API, so the host
is a part of the repository identity. In `enforce`, a create with another host SHALL
return `400 Bad Request` whose `reason` starts with `repository_host_not_supported:`,
and SHALL change nothing. In `observe`, the create SHALL succeed with
`verification_reason` `RepositoryHostNotSupported`. In both modes the API server SHALL
send no forge request for such a create.

**Public check on create.** A create SHALL be checked in this order: the field checks
of PLAT-DATA-10 (`url` form, `provider`, `secret_source_id`) and the host rule above;
then the pending limit of PLAT-DATA-38; then this public check; then the uniqueness
check of PLAT-DATA-10, in one atomic step with the write. For the public check the API
server SHALL read the repository metadata from the forge. For GitHub it SHALL send
`GET <api base>/repos/<path>`, where `<path>` is the repository path of the normalized
`url` and `<api base>` is the setting `HYPERSHELL_GITHUB_API_BASE`. It SHALL follow
redirects, and SHALL wait at most 10 seconds for the response.

**Result by mode.** The API server SHALL then apply the first row of this table that
holds, in the column of the current verification mode (PLAT-DATA-44):

| Forge response | `enforce` | `observe` |
| --- | --- | --- |
| `404` or `451` | `400 Bad Request`, `reason` starts with `repository_not_public:` | Create, with `verification_reason` `RepositoryNotPublic` and no forge identity |
| `200` whose `private` is not `false`, or whose `visibility` is not `public` (for example `internal`) | `400 Bad Request`, `reason` starts with `repository_not_public:` | Create, with `verification_reason` `RepositoryNotPublic` and no forge identity |
| `200` whose `full_name` is not the repository path, compared ASCII case-insensitively (a renamed or transferred repository that the forge redirects) | `400 Bad Request`, `reason` starts with `repository_url_not_canonical:` and names the URL `https://github.com/<full_name>` | Create, with `verification_reason` `RepositoryUrlNotCanonical`, and record the forge identity (below) when the response is public and has the fields of the next row |
| `200` with `private` `false`, `visibility` `public`, and an `id`, `owner.id`, `full_name`, and `default_branch` | Create, and record the forge identity (below) | Create, and record the forge identity (below) |
| Any other response (for example a rate-limit `403` or `429`, a `5xx`, a timeout, or a body without those fields) | `503 Service Unavailable`, `reason` starts with `forge_unavailable:` | Create, with `verification_reason` `AwaitingProof` and no forge identity |

A rejected create SHALL store nothing. Each `reason` SHALL name the normalized `url`,
and SHALL contain no token. In `observe` the API server SHALL record the forge identity
whenever the forge answers with a public repository and the fields of the fourth row,
also for a redirect. A registration that is created with no forge identity gets it
later from the first observation report that the API server accepts for it
(PLAT-DATA-40, "Identity capture").

**Credential.** The API server SHALL send the request anonymously, or with the token
of the setting `HYPERSHELL_GITHUB_TOKEN_FILE` when that setting is set. The token
SHALL only raise the rate limit: the table above SHALL give the same result with and
without it, so a token that can read a private or internal repository does not make
that repository acceptable. The API server SHALL NOT use the `secret_source_id` of
the request, and that field does not change the result either. A token that the forge
rejects SHALL NOT change the result: when the forge answers a request that sent the
token with `401`, or with a `403` that is not a rate limit (a `403` with neither a
`Retry-After` header nor `X-RateLimit-Remaining` `0`), the API server SHALL send the
same request once more with no `Authorization` header and SHALL apply the table above
to that second response. It SHALL then record a warning that names
`HYPERSHELL_GITHUB_TOKEN_FILE`, says that the forge rejected the token, and contains no
token, at most once each 10 minutes.

**Recorded forge identity.** From an accepted response the API server SHALL store
these fields:

| Field | GitHub source | Rule |
| --- | --- | --- |
| `forge_repository_id` | `id`, as a decimal string | Read-only. Set once: at create, or by the identity capture of PLAT-DATA-40. |
| `forge_owner_id` | `owner.id`, as a decimal string | Read-only. Set once, with `forge_repository_id`. |
| `forge_full_name` | `full_name` | Read-only. Updated from each observation report (PLAT-DATA-40), so that it shows the current name after a rename. |
| `forge_default_branch` | `default_branch` | Read-only. Updated from each observation report (PLAT-DATA-40). |

For a GitLab `Repository`, when that provider is supported, `forge_repository_id` and
`forge_owner_id` SHALL be the project ID and the namespace ID. After they are set, no
REST request, no gRPC request, and no observation report SHALL change
`forge_repository_id` or `forge_owner_id`. A `CITrust` (PLAT-DATA-42) and an imported
`PlatformServiceAccount` (PLAT-PSA-27) take their forge identity from their
`Repository` (PLAT-DATA-25, "Forge identity binding"). No write of those kinds reads
the forge.

**Loss of the public state.** When the forge later reports that a `Verified`
repository is not public, or does not find it, the registration SHALL become
`Unverified` with the reason `RepositoryNotPublic` or `RepositoryNotFound`
(PLAT-DATA-40). In `enforce` its import SHALL stop (PLAT-DATA-44).

**Settings.** The API server SHALL read these settings at start. Each one is optional.
An empty value SHALL count as unset.

| Setting | Required | Accepted values | When unset |
| --- | --- | --- | --- |
| `HYPERSHELL_REPOSITORY_VERIFICATION` | No | `observe` or `enforce` | `observe` (PLAT-DATA-44) |
| `HYPERSHELL_INSTANCE_URL` | No | An absolute `https` URL with a host and no user information, query, or fragment. The API server SHALL lowercase the scheme and the host and remove trailing `/` characters. | Repository verification is disabled (PLAT-DATA-44, "Verification disabled"). `Repository` create, reads, the other writes, and the import work as in the mode `observe`. |
| `HYPERSHELL_GITHUB_API_BASE` | No | An absolute `https` or `http` URL with a host and no user information, query, or fragment | `https://api.github.com`. This is the same setting, with the same default, that the control plane reads (`control-plane.spec.md`, CTRL-CORE-06). |
| `HYPERSHELL_GITHUB_TOKEN_FILE` | No | The path of a file that holds a GitHub token | The API server sends each forge request anonymously. |

`HYPERSHELL_INSTANCE_URL` is the URL of this HyperShell instance that a registration
file entry names (PLAT-DATA-39). Only a set but invalid value SHALL stop the API server
at start: an invalid value of `HYPERSHELL_REPOSITORY_VERIFICATION`,
`HYPERSHELL_INSTANCE_URL`, or `HYPERSHELL_GITHUB_API_BASE` SHALL stop it with an error
that names the setting. An unset setting SHALL NOT stop the API server. At start, the
API server SHALL log one line for each unset setting of this table, which names the
setting and the behavior that it uses instead, and contains no secret. The API server
SHALL read the token file for each forge request, so that a rotated token takes
effect. When the file is set but cannot be read, the API server SHALL send the request
anonymously and SHALL record a warning that names the setting and contains no token.

#### Scenario: PLAT-DATA-37.01 -- A public repository is accepted with its forge identity

- GIVEN the GitHub API returns `200` for `acme/app` with `private` `false`, `visibility` `public`, `id` `123`, `owner.id` `456`, `full_name` `acme/app`, and `default_branch` `main`
- WHEN a `gateway:creator` creates a `Repository` with `url` `https://github.com/acme/app`, on an instance in `observe` and on an instance in `enforce`
- THEN the API server SHALL return `201 Created`
- AND the `Repository` SHALL have `forge_repository_id` `123`, `forge_owner_id` `456`, `forge_full_name` `acme/app`, and `forge_default_branch` `main`

#### Scenario: PLAT-DATA-37.02 -- A private repository is rejected in enforce

- GIVEN an instance in the verification mode `enforce`, and the anonymous GitHub API returns `404` for `acme/secret`
- WHEN a caller creates a `Repository` with `url` `https://github.com/acme/secret`
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `repository_not_public:`
- AND no `Repository` SHALL be created
- AND when `HYPERSHELL_GITHUB_TOKEN_FILE` holds a token for which the GitHub API returns `200` with `private` `true`, the create SHALL get the same `400` response

#### Scenario: PLAT-DATA-37.03 -- An internal repository is rejected in enforce

- GIVEN an instance in the verification mode `enforce`, and the GitHub API returns `200` for `acme/inner` with `private` `false` and `visibility` `internal`
- WHEN a caller creates a `Repository` for it
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `repository_not_public:`

#### Scenario: PLAT-DATA-37.04 -- The forge cannot be read in enforce

- GIVEN an instance in the verification mode `enforce`, and the GitHub API returns `403` with a rate-limit body, or does not answer in 10 seconds
- WHEN a caller creates a `Repository`
- THEN the API server SHALL return `503 Service Unavailable` whose `reason` starts with `forge_unavailable:`
- AND no `Repository` SHALL be created

#### Scenario: PLAT-DATA-37.05 -- Another host is rejected in enforce

- GIVEN an instance in the verification mode `enforce`, and a create request with `provider` `github` and `url` `https://gitlab.com/acme/app`
- WHEN the request is sent
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `repository_host_not_supported:`
- AND the API server SHALL send no forge request

#### Scenario: PLAT-DATA-37.06 -- A renamed repository must use its current URL in enforce

- GIVEN an instance in the verification mode `enforce`, and `acme/old` was renamed to `acme/new`, and the GitHub API redirects `acme/old` to a `200` response with `full_name` `acme/new`
- WHEN a caller creates a `Repository` with `url` `https://github.com/acme/old`
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `repository_url_not_canonical:` and names `https://github.com/acme/new`

#### Scenario: PLAT-DATA-37.07 -- The forge identity is read-only

- GIVEN the `Repository` R1 with `forge_repository_id` `123` and `forge_owner_id` `456`
- WHEN an owner sends a REST `PATCH` whose body sets `forge_repository_id` `999`, or the control plane sends an observation report whose `forge_repository_id` is `999`
- THEN `forge_repository_id` and `forge_owner_id` of R1 SHALL be unchanged
- AND the observation report SHALL return `InvalidArgument`

#### Scenario: PLAT-DATA-37.08 -- No instance URL disables only verification

- GIVEN the API server starts without `HYPERSHELL_INSTANCE_URL`, and `acme/app` is public
- WHEN the API server starts
- THEN it SHALL start, and log one line that names `HYPERSHELL_INSTANCE_URL` and says that repository verification is disabled
- AND a create of a `Repository` for `https://github.com/acme/app` SHALL return `201 Created` with a `Pending` registration and an empty `instance_url`
- AND list, get, `PATCH`, delete, and the import SHALL behave as in the mode `observe`
- AND a verification request SHALL return `503 Service Unavailable` whose `reason` starts with `repository_verification_unavailable:`

#### Scenario: PLAT-DATA-37.09 -- An invalid setting stops the API server at start

- GIVEN `HYPERSHELL_INSTANCE_URL` is an `http` URL, an `https` URL with user information, or a value with no scheme; or `HYPERSHELL_GITHUB_API_BASE` is a value that is not an absolute `https` or `http` URL, or has user information, a query, or a fragment; or `HYPERSHELL_REPOSITORY_VERIFICATION` is `strict`
- WHEN the API server starts
- THEN it SHALL exit with an error that names the invalid setting
- AND it SHALL serve no request

#### Scenario: PLAT-DATA-37.10 -- An unreadable token file falls back to an anonymous request

- GIVEN `HYPERSHELL_GITHUB_TOKEN_FILE` names a file that does not exist or cannot be read, and `acme/app` is public
- WHEN a caller creates a `Repository` for `https://github.com/acme/app`
- THEN the API server SHALL send the forge request with no `Authorization` header
- AND it SHALL return `201 Created`
- AND it SHALL record a warning that names `HYPERSHELL_GITHUB_TOKEN_FILE` and contains no token
- AND when the file later holds a token, the next forge request SHALL send that token

#### Scenario: PLAT-DATA-37.11 -- The create checks are advisory in observe

- GIVEN an instance in the verification mode `observe`
- AND the anonymous GitHub API returns `404` for `acme/secret`, `200` with `visibility` `internal` for `acme/inner`, and a redirect to `full_name` `acme/new` for `acme/old`
- WHEN a caller creates a `Repository` for `https://github.com/acme/secret` with a `secret_source_id`, for `https://github.com/acme/inner`, for `https://github.com/acme/old`, and for `https://github.example.com/acme/app`
- THEN each create SHALL return `201 Created` with a `Pending` registration
- AND the registration for `acme/old` SHALL have the forge identity of `acme/new`, and the others SHALL have no forge identity
- AND their `verification_reason` values SHALL be `RepositoryNotPublic`, `RepositoryNotPublic`, `RepositoryUrlNotCanonical`, and `RepositoryHostNotSupported`
- AND their `enforce_would_block` SHALL contain `repository_not_public`, `repository_not_public`, `repository_url_not_canonical`, and `repository_host_not_supported` (PLAT-DATA-44)
- AND the API server SHALL send no forge request for `https://github.example.com/acme/app`

#### Scenario: PLAT-DATA-37.12 -- A forge outage does not block a create in observe

- GIVEN an instance in the verification mode `observe`, and the GitHub API returns `503` for `acme/app`
- WHEN a caller creates a `Repository` for `https://github.com/acme/app`
- THEN the API server SHALL return `201 Created` with a `Pending` registration, `verification_reason` `AwaitingProof`, and no forge identity
- AND when the control plane later reports `result` `FOUND` for it with `forge_full_name` `acme/app`, `forge_repository_id` `123`, and `forge_owner_id` `456`, the registration SHALL have `forge_repository_id` `123` and `forge_owner_id` `456` (PLAT-DATA-40, "Identity capture")

#### Scenario: PLAT-DATA-37.13 -- A rejected token falls back to an anonymous request

- GIVEN an instance in the verification mode `enforce`, `HYPERSHELL_GITHUB_TOKEN_FILE` holds a token for which the GitHub API returns `401` with `Bad credentials`, and `acme/app` is public
- WHEN a caller creates a `Repository` for `https://github.com/acme/app`
- THEN the API server SHALL send the same forge request once more with no `Authorization` header
- AND it SHALL return `201 Created` with the forge identity of the anonymous response
- AND it SHALL record one warning that names `HYPERSHELL_GITHUB_TOKEN_FILE` and contains no token, and no second warning for a create within 10 minutes
- AND when the token request gets a rate-limit `403` with `X-RateLimit-Remaining` `0`, the API server SHALL NOT send an anonymous request, and SHALL return `503 Service Unavailable` whose `reason` starts with `forge_unavailable:`

### Requirement: PLAT-DATA-38 -- Repository Verification States

Any `gateway:creator` MAY start a `Repository` registration. Only the repository
itself SHALL be able to verify it: the registration becomes `Verified` only when the
repository's forge-reported default branch contains `.hypershell/registration.yaml`
with an entry that names this instance, the registration's challenge, and the
recorded `forge_repository_id` (PLAT-DATA-39). Only a user who can push to the
default branch, or merge a pull request into it, can add that entry. The control plane
reads the repository and reports what it read; the API server applies the state
machine of this requirement to that report (PLAT-DATA-40). HyperShell SHALL NOT hold
write access to any repository: it never opens a pull request or makes a commit. The
states, the challenge, the reports, and the verification request work the same in both
verification modes. The mode (PLAT-DATA-44) decides what a state blocks: the import,
`CITrust` writes, the broker, and the expiry.

**States.** `verification_state` SHALL have one of these values:

| State | Meaning | Imported in `enforce` (PLAT-DATA-44) |
| --- | --- | --- |
| `Pending` | Created. The proof was not found yet. | No, except the grace import (PLAT-DATA-44, "Import source") |
| `Verified` | The last observation found the proof. | Yes |
| `Unverified` | The registration was `Verified`, and a later observation did not find the proof. | No. The import SHALL stop, and SHALL NOT prune the resources that it imported earlier. |
| `Superseded` | Another registration of the same repository (PLAT-DATA-10) became `Verified` while this one was `Pending`. Final. | No |
| `Expired` | The registration stayed `Pending` until `pending_expires_at`. Final. | No |

In the mode `observe`, one registration of each repository imports as before
verification, in the state `Pending`, `Verified`, or `Unverified` (PLAT-DATA-44, "Import
source"). A `Superseded` or `Expired` registration imports nothing in either mode.

**Create.** A REST create SHALL store the registration with:

- `verification_state` `Pending` and `verification_reason` `AwaitingProof`;
- `registrant` set to the caller's username, and `owners` empty;
- `challenge`: a new value of `hsrc_` followed by at least 256 bits from a
  cryptographically secure random source, encoded as base64url with no padding. Only
  the API server generates it. It SHALL NOT be derived from any other field;
- `challenge_id`: `hsreg-` followed by the `Repository` `id`. It is public. Clients
  put it in the commit message of the registration file and in the title of the pull
  request that adds the file, so that the control plane's search finds the pull
  request (PLAT-DATA-40, "Pull request detection"). A mention of `challenge_id` alone
  shows no pull request;
- `pending_expires_at` as "Expiry" below defines.

**Pending limit.** In the mode `enforce`, a registrant SHALL hold at most 10
registrations in the state `Pending`. A create by a user who already holds 10 SHALL
return `429 Too Many Requests` whose `reason` starts with `repository_pending_limit:`,
and SHALL store nothing. The API server SHALL make this check before the forge request
of PLAT-DATA-37, so that one user cannot use up the forge rate limit or the
verification reads of the control plane. In the mode `observe`, the create SHALL
succeed, and the registration reports `repository_pending_limit` in
`enforce_would_block` (PLAT-DATA-44).

**Transitions.** The API server SHALL apply only these transitions:

| From | Event | To | `verification_reason` |
| --- | --- | --- | --- |
| `Pending` | A matching observation (PLAT-DATA-40), and no other `Verified` registration names the same repository | `Verified` | `Verified` |
| `Pending` | A matching observation, and another `Verified` registration names the same repository | `Pending` | `RepositoryAlreadyVerified` |
| `Pending` | A non-matching observation | `Pending` | The reason of the observation (PLAT-DATA-40) |
| `Pending` | Another registration of the same repository becomes `Verified` | `Superseded` | `Superseded` |
| `Pending` | `pending_expires_at` passes (only in the mode `enforce`) | `Expired` | `Expired` |
| `Verified` | A matching observation | `Verified` | `Verified` |
| `Verified` | A non-matching observation | `Unverified` | The reason of the observation |
| `Unverified` | A matching observation, and no other `Verified` registration names the same repository | `Verified` | `Verified` |
| `Unverified` | A matching observation, and another `Verified` registration names the same repository | `Unverified` | `RepositoryAlreadyVerified` |
| `Unverified` | A non-matching observation | `Unverified` | The reason of the observation |
| `Pending`, `Verified`, `Unverified` | A failed check: the control plane could not read the repository (PLAT-DATA-40, "Failed check") | No change | No change. The failure is in `last_check_reason`. |
| `Superseded`, `Expired` | Any observation | No change. The report is refused (PLAT-DATA-40). | No change |

A failed check is not an observation of the repository: it SHALL NOT change
`verification_state`, `verification_reason`, `owners`, `verified_commit_sha`,
`pull_request`, the forge identity, or the import. `verification_reason` thus keeps the
reason of the last report that read the repository, and the check fields below show
that a later check could not read it.

A delete (PLAT-DATA-41) removes a registration in any state. Only the delete of a
`Repository` prunes the resources that it imported, as PLAT-DATA-46 defines.

The API server SHALL make a move to `Verified`, the uniqueness check of PLAT-DATA-10,
and the moves of the other `Pending` registrations of that repository to `Superseded`
in one transaction. Thus the first registration that verifies wins, and two
registrations of one repository are never both `Verified`.

**Expiry.** In the mode `enforce`, `pending_expires_at` SHALL be 14 days after the later
of `created_at` and the enforcement start (PLAT-DATA-44, "Enforcement start"). Thus a
registration that existed when the instance first ran in `enforce` gets its 14 days
from that time, not from the migration or its create. In the mode `observe`,
`pending_expires_at` SHALL be `null` and no registration expires. In `enforce`, no read
SHALL report `Pending` after `pending_expires_at`: a read SHALL report `Expired` for such
a registration. The API server SHALL store `Expired`, and emit the `Repository` update
event, at most 10 minutes after `pending_expires_at`. The stored `Expired` and its
update event SHALL commit together: when the event cannot be written, the registration
SHALL stay `Pending` in storage, and the next pass SHALL store it again. A refused
request that finds the registration past `pending_expires_at` SHALL NOT discard the
stored `Expired`.

**Owners.** At each matching observation the API server SHALL set `owners` to the
valid owners of the matching entry, in the order of the file (PLAT-DATA-39, "Owner
validation"). An `Unverified` registration SHALL keep
the owners of its last matching observation. The registrant SHALL get no owner right from
the registration unless the entry lists the registrant. The rights of the owners and
of the registrant, including who sees a registration, are in PLAT-DATA-41.

**Verification fields.** The REST and gRPC representations of a `Repository` SHALL
carry these read-only fields. Only the API server writes them, from a create, an
observation report, a verification request (PLAT-DATA-43), or the expiry:

| Field | Type | Rule |
| --- | --- | --- |
| `registrant` | string | The username of the user who created the registration |
| `owners` | list of strings | The valid owners of the last matching entry (PLAT-DATA-39); empty until the first move to `Verified` |
| `verification_state` | string | A state of the table above |
| `verification_reason` | string | One of `AwaitingProof`, `Verified`, `RegistrationFileMissing`, `InvalidRegistrationFile`, `RegistrationEntryMismatch`, `RepositoryNotFound`, `RepositoryNotPublic`, `RepositoryUrlNotCanonical`, `RepositoryHostNotSupported`, `RepositoryOwnerChanged`, `NoValidOwner`, `RepositoryAlreadyVerified`, `Superseded`, or `Expired` |
| `challenge_id` | string | Public. See "Create" |
| `challenge` | string | Secret. Only in the REST representation, and only for the callers of PLAT-DATA-41. No gRPC message carries it, except the raw file that the control plane reports in `registration_file` (PLAT-DATA-40) |
| `instance_url` | string | The current normalized value of `HYPERSHELL_INSTANCE_URL`, which a matching entry names (PLAT-DATA-39). It is not stored: a change of the setting applies to every registration. Empty when the setting is unset |
| `pending_expires_at` | timestamp, nullable | See "Expiry" |
| `verified_at` | timestamp, nullable | The time of the last move to `Verified` |
| `verified_commit_sha` | string | The commit of the last matching observation; empty before the first one |
| `pull_request` | object, nullable | `number`, `title`, `author`, and `url` of an open pull request that adds or changes the registration file with an entry for this registration (PLAT-DATA-40, "Pull request detection"). For display only: it never changes the state. `null` in the state `Verified` |
| `import_source` | string | `verified_commit`, `legacy`, or `none` (PLAT-DATA-44, "Import source") |
| `import_allowed` | boolean | `true` when `import_source` is not `none` |
| `verification_requested_at` | timestamp, nullable | The time of the last accepted verification request (PLAT-DATA-43); `null` before the first one |
| `verification_request_answered_at` | timestamp, nullable | The `last_checked_at` of the accepted report that answered the verification request of `verification_requested_at` (PLAT-DATA-40, "Answer to a verification request"); `null` before the first answer. A verification request is unanswered while `verification_requested_at` is set and `verification_request_answered_at` is `null` or earlier than it |
| `last_checked_at` | timestamp, nullable | The time at which the API server accepted the last observation report for the registration, whatever its `result` (PLAT-DATA-40); `null` before the first one |
| `last_check_reason` | string | The outcome of the last accepted report: `Observed` when it read the repository (`result` `FOUND`, `NOT_FOUND`, or `NOT_PUBLIC`), `ForgeUnavailable` or `ForgeCredentialRejected` for a failed check (PLAT-DATA-40, "Failed check"); empty before the first report |
| `last_check_message` | string | For a failed check, one plain-text sentence that the API server builds from `read_failure` and `failed_read` of the report (PLAT-DATA-40, "Failed check"); empty otherwise |
| `verification_mode` | string | The current verification mode of the instance, `observe` or `enforce` (PLAT-DATA-44). It is not stored |
| `enforce_would_block` | list of strings | What the mode `enforce` blocks for this registration (PLAT-DATA-44, "Status of what enforce blocks"). It is computed at read time |

**Searchable fields.** `Repository` declares a smaller set of searchable fields
(`standards/platform/api-conventions.spec.md`, STD-API-04): the stored
`pull_request_number`, `pull_request_url`, `pull_request_title`, and
`pull_request_author` columns are not searchable fields.
The representation returns them only while the state is not `Verified`, so a
search or a sort on them could reveal a value that the representation does not
return. `owners` is not searchable, because the representation returns only a
parsed list and not the stored column value. `challenge` is never searchable, even
for a caller who may read it (PLAT-DATA-41, "No search or sort by the challenge").
The check fields `last_checked_at`, `last_check_reason`, `last_check_message`, and
`verification_request_answered_at` are searchable, so that an operator can list
the registrations whose last check failed or whose verification request has no
answer.
`verification_state` is searchable on its stored value: until the expiry sweep
stores `Expired`, a search for `Pending` can match a registration that the
representation reports as `Expired` past `pending_expires_at`.

**Import gating.** The `RepositoryReconciler` SHALL import nothing from a `Repository`
whose `import_allowed` is `false`, and the API server SHALL refuse its import create
and update writes (`security/rbac-enforcement.spec.md`, SEC-RBAC-09). For a
`Repository` whose `import_source` is `verified_commit`, the import SHALL read every
importable Kind from the `.hypershell` root of the forge-reported default branch
(PLAT-DATA-10, "Import source"). In the mode `enforce`, the CI token broker SHALL refuse
a `CITrust` and an imported `PlatformServiceAccount` whose `Repository` is not
`Verified` (PLAT-DATA-42, `platform-service-accounts.spec.md` PLAT-PSA-25). The mode
`observe` keeps the import and the broker as before verification (PLAT-DATA-44).

**Events.** Each change of a verification field SHALL emit one `Repository` update
event on the watch stream. A report or a sweep that changes no field SHALL write
nothing and SHALL emit no event.

The API server tests SHALL cover each row of the transition table in one table test.

#### Scenario: PLAT-DATA-38.01 -- A new registration is pending with a challenge

- GIVEN an instance in the verification mode `enforce` whose enforcement start is in the past, `HYPERSHELL_INSTANCE_URL` is `https://api.hyp0.infra.hypershell.app`, and `acme/app` is public
- WHEN user-a creates a `Repository` for `https://github.com/acme/app`
- THEN the response SHALL have `verification_state` `Pending`, `verification_reason` `AwaitingProof`, `registrant` `user-a`, and empty `owners`
- AND it SHALL have a `challenge` that starts with `hsrc_`, a `challenge_id` `hsreg-<id>`, `instance_url` `https://api.hyp0.infra.hypershell.app`, `import_source` `none`, `import_allowed` `false`, and `pending_expires_at` 14 days after `created_at`

#### Scenario: PLAT-DATA-38.02 -- The repository verifies the registration and names the owners

- GIVEN the `Pending` `Repository` R1 of user-a for `acme/app`
- WHEN the control plane reports a default-branch commit whose registration file has an entry for this instance with the challenge of R1, its `forge_repository_id`, and `owners` `[maint-1, maint-2]`
- THEN R1 SHALL be `Verified` with `owners` `[maint-1, maint-2]`, `verified_commit_sha` set to that commit, and `import_allowed` `true`
- AND its `import_source` SHALL be `verified_commit` in the mode `enforce`, and `legacy` in the mode `observe` (PLAT-DATA-44)
- AND user-a SHALL get no right on R1 from the registration

#### Scenario: PLAT-DATA-38.03 -- A squatter's pending registration does not block the real one

- GIVEN user-x created the `Pending` `Repository` R1 for `acme/app`, and the maintainers created the `Pending` `Repository` R2 for `acme/app`
- WHEN the control plane reports, for R2, a registration file with an entry that has the challenge of R2
- THEN R2 SHALL be `Verified`
- AND R1 SHALL be `Superseded` in the same transaction

#### Scenario: PLAT-DATA-38.04 -- A second registration cannot verify

- GIVEN the `Verified` `Repository` R2 for `acme/app`, and the `Unverified` `Repository` R0 for `acme/app`
- WHEN the control plane reports, for R0, a registration file with a matching entry for R0
- THEN R0 SHALL stay `Unverified` with `verification_reason` `RepositoryAlreadyVerified`
- AND only R2 SHALL be `Verified`

#### Scenario: PLAT-DATA-38.05 -- A pending registration expires

- GIVEN an instance in the verification mode `enforce`, and the `Pending` `Repository` R1 whose `pending_expires_at` has passed
- WHEN a caller reads R1
- THEN the response SHALL have `verification_state` `Expired`
- AND within 10 minutes after `pending_expires_at` the stored state SHALL be `Expired` and one update event SHALL be emitted
- AND a later observation report for R1 SHALL be refused and SHALL change nothing

#### Scenario: PLAT-DATA-38.06 -- A removed proof stops the import and prunes nothing

- GIVEN an instance in the verification mode `enforce`, and the `Verified` `Repository` R1 that imported the `Gateway` `gw-a`
- WHEN the control plane reports a default-branch commit whose registration file no longer has the entry of R1
- THEN R1 SHALL be `Unverified` with `verification_reason` `RegistrationEntryMismatch`, and `import_allowed` `false`
- AND `gw-a` SHALL still exist
- AND an import create or update write for R1 SHALL be refused with `FailedPrecondition`

#### Scenario: PLAT-DATA-38.07 -- A restored proof verifies again

- GIVEN the `Unverified` `Repository` R1, and no other `Verified` registration of its repository
- WHEN the control plane reports a registration file with a matching entry for R1 and `owners` `[maint-3]`
- THEN R1 SHALL be `Verified` with `owners` `[maint-3]`

#### Scenario: PLAT-DATA-38.08 -- A registrant holds at most 10 pending registrations

- GIVEN an instance in the verification mode `enforce`, and user-a holds 10 `Pending` registrations
- WHEN user-a creates another `Repository`
- THEN the API server SHALL return `429 Too Many Requests` whose `reason` starts with `repository_pending_limit:`
- AND it SHALL send no forge request and store nothing
- AND on an instance in the mode `observe`, the same create SHALL return `201 Created`, and the new registration SHALL list `repository_pending_limit` in `enforce_would_block` while it is `Pending`

#### Scenario: PLAT-DATA-38.09 -- An expiry whose event fails is stored again

- GIVEN an instance in the verification mode `enforce`, and the `Pending` `Repository` R1 whose `pending_expires_at` has passed
- WHEN the API server stores `Expired` for R1 and the update event cannot be written
- THEN the stored state of R1 SHALL stay `Pending`
- AND the next pass SHALL store `Expired` for R1 and emit one update event

### Requirement: PLAT-DATA-39 -- Registration File

The proof of control SHALL be the file `.hypershell/registration.yaml` on the
repository's forge-reported default branch. The control plane SHALL NOT read the
proof from `Repository.default_branch`, from another branch, a tag, or a pull request
ref (PLAT-DATA-40). One file MAY verify the repository on several HyperShell instances.
The file SHALL have this shape:

```yaml
apiVersion: hypershell.redhat.io/v1
kind: RepositoryRegistration
spec:
  registrations:
    - instance: https://api.hyp0.infra.hypershell.app
      repository_id: 123456789
      challenge: hsrc_<the challenge of the registration>
      owners: [maint-1, maint-2]
```

| Field | Required | Rule |
| --- | --- | --- |
| `apiVersion` | Yes | `hypershell.redhat.io/v1` |
| `kind` | Yes | `RepositoryRegistration` |
| `spec.registrations` | Yes | 1 to 50 entries |
| `spec.registrations[].instance` | Yes | An absolute `https` URL of a HyperShell instance, with no user information, query, or fragment. It binds the entry to one instance. |
| `spec.registrations[].repository_id` | Yes | The `forge_repository_id` of the registration, as a YAML integer or a string of decimal digits. It binds the entry to one forge repository, so a copy of the file in another repository cannot verify. |
| `spec.registrations[].challenge` | Yes | A non-empty string, at most 128 characters |
| `spec.registrations[].owners` | Yes | 1 to 20 distinct, non-empty HyperShell usernames, each at most 255 characters |

**Valid file.** The API server SHALL treat the file as invalid when it is larger than
64 KiB, is not one YAML document, does not have this shape, or has a field that the
table does not list. Each field other than `repository_id` SHALL be a YAML string: a
number, a boolean, or a null in `apiVersion`, `kind`, `instance`, `challenge`, or
`owners` makes the file invalid. An invalid file verifies nothing, also when one of its
entries would match.

**Matching entry.** An entry SHALL match a registration only when all of these hold:

- `instance`, with the scheme and the host lowercased and trailing `/` characters
  removed, equals `instance_url` (PLAT-DATA-38);
- `repository_id` equals the registration's `forge_repository_id` as a decimal value;
- `challenge` equals the registration's `challenge`. The API server SHALL compare the
  two values in constant time.

The API server ignores an entry for another instance, and an entry for this instance
with another challenge, for example the entry of another HyperShell registration. When
more than one entry matches, the API server SHALL use the first one. A valid file
with no matching entry gives the reason `RegistrationEntryMismatch`, and an invalid
file gives the reason `InvalidRegistrationFile` (PLAT-DATA-40).

**Owner validation.** The API server SHALL check each `owners` username of the
matching entry as an imported `PlatformServiceAccount` owner is checked
(`platform-service-accounts.spec.md`, PLAT-PSA-27, refusal 3):

- a username of the account user of any PlatformServiceAccount (PLAT-PSA-22, step 1)
  is not a valid owner;
- a username that the Keycloak realm directory does not have (PLAT-PSA-22, step 2) is
  not a valid owner.

The API server SHALL ignore each owner that is not valid, and SHALL keep the valid
owners in the order of the file. The check SHALL create no HyperShell user record.
When no owner of the matching entry is valid, the entry verifies nothing, and the
observation is non-matching with the reason `NoValidOwner` (PLAT-DATA-40). When the
realm directory is not available, the API server SHALL refuse the observation report
with `Unavailable` and SHALL change nothing, so that a directory outage does not
change any verification state.

#### Scenario: PLAT-DATA-39.01 -- An entry for another instance does not verify

- GIVEN the `Pending` `Repository` R1 on the instance `https://api.hyp0.infra.hypershell.app`
- WHEN the control plane reports a registration file whose only entry has the challenge of R1 and `instance` `https://api.hyp1.infra.hypershell.app`
- THEN R1 SHALL stay `Pending` with `verification_reason` `RegistrationEntryMismatch`

#### Scenario: PLAT-DATA-39.02 -- A copy of the file in another repository does not verify

- GIVEN the `Pending` `Repository` R1 with `forge_repository_id` `123`
- WHEN the control plane reports a registration file whose entry has the challenge of R1 and this instance, but `repository_id` `777`
- THEN R1 SHALL stay `Pending` with `verification_reason` `RegistrationEntryMismatch`

#### Scenario: PLAT-DATA-39.03 -- An invalid file verifies nothing

- GIVEN the `Pending` `Repository` R1
- WHEN the control plane reports a registration file that has a matching entry for R1 and also an unknown field `spec.note`, or an entry with 21 owners
- THEN R1 SHALL stay `Pending` with `verification_reason` `InvalidRegistrationFile`

#### Scenario: PLAT-DATA-39.04 -- One file verifies two instances

- GIVEN a registration file with one entry for `https://api.hyp0.infra.hypershell.app` and one entry for `https://api.hyp1.infra.hypershell.app`, each with the challenge of the registration on that instance
- WHEN the control plane of each instance reports the file to its API server
- THEN the registration SHALL be `Verified` on both instances, each with the owners of its own entry

#### Scenario: PLAT-DATA-39.05 -- An owner that cannot own is ignored

- GIVEN the `Pending` `Repository` R1, the realm users `maint-1` and `maint-2`, no realm user `ghost`, and the PlatformServiceAccount user `service-account-hs-psa-bot`
- WHEN the control plane reports a registration file whose matching entry for R1 has `owners` `[ghost, maint-1, service-account-hs-psa-bot, maint-2]`
- THEN R1 SHALL be `Verified` with `owners` `[maint-1, maint-2]`
- AND no HyperShell user record SHALL be created for `ghost`

#### Scenario: PLAT-DATA-39.06 -- An entry with no valid owner does not verify

- GIVEN the `Pending` `Repository` R1, and the `Verified` `Repository` R2 with `owners` `[maint-1]`
- WHEN the control plane reports, for each one, a registration file whose matching entry has only owners that are not in the realm directory or that are PlatformServiceAccount users
- THEN R1 SHALL stay `Pending` with `verification_reason` `NoValidOwner`
- AND R2 SHALL be `Unverified` with `verification_reason` `NoValidOwner` and keep `owners` `[maint-1]`
- AND in the mode `enforce`, R2 SHALL have `import_allowed` `false`

#### Scenario: PLAT-DATA-39.07 -- A directory outage changes nothing

- GIVEN the `Pending` `Repository` R1, and the Keycloak realm directory is not available
- WHEN the control plane reports a registration file with a matching entry for R1
- THEN the report SHALL return `Unavailable`
- AND R1 SHALL be unchanged, and no event SHALL be emitted

### Requirement: PLAT-DATA-40 -- Repository Observation Report

The control plane reads the repository and reports what it read. The API server
decides the outcome. `RepositoryService` SHALL have the RPC
`ReportRepositoryObservation`. The API server SHALL authorize it only for a registered
control-plane identity that sends the import metadata
`x-hypershell-import-repository-id` for the same `Repository` as the request `id`
(`security/rbac-enforcement.spec.md`, SEC-RBAC-38, "Repository status write"). Every
other caller, including a `platform:admin`, SHALL get `PermissionDenied`.

**Request.**

| Field | Required | Rule |
| --- | --- | --- |
| `id` | Yes | The `Repository` ID |
| `result` | Yes | `FOUND`, `NOT_FOUND` (the forge does not find the repository by its ID), `NOT_PUBLIC` (the forge reports that the repository is not public), or `READ_FAILED` (the control plane could not read the repository, its default-branch commit, or the registration file at that commit; CTRL-CORE-06, "Failed reads") |
| `forge_repository_id`, `forge_owner_id`, `forge_full_name`, `forge_default_branch` | When `result` is `FOUND` | The values that the forge reports. `forge_full_name` SHALL be `<owner>/<name>`, each part 1 to 100 ASCII letters, digits, `-`, `_`, and `.`, and neither part `.` nor `..`, because the API server builds the pull request link from it. Absent when `result` is `READ_FAILED` |
| `commit_sha` | When `result` is `FOUND` | The 40-hex commit that the default branch resolved to. Absent when `result` is `READ_FAILED` |
| `registration_file` | No | The raw bytes of `.hypershell/registration.yaml` at `commit_sha`, at most 64 KiB. Absent when the file does not exist at that commit, and when `result` is `READ_FAILED`. A file larger than 64 KiB is sent present and empty, never truncated, so the API server finds it invalid (`InvalidRegistrationFile`). |
| `read_failure` | When `result` is `READ_FAILED` | Why the read failed: `RATE_LIMITED` (a rate-limited response, or a pass that started in a rate-limit backoff), `SERVER_ERROR` (a `5xx` response), `TIMEOUT` (no response in time, or a connection error), `INVALID_RESPONSE` (another response, or a body without the fields that the read needs), or `CREDENTIAL_REJECTED` (the forge rejected the credential of the pass, and the read failed; CTRL-CORE-06, "Failed reads"). Absent for every other `result` |
| `failed_read` | When `result` is `READ_FAILED` | The read that failed: `REPOSITORY`, `DEFAULT_BRANCH_COMMIT`, `REGISTRATION_FILE`, or `NONE` (the pass made no forge read because it started in a rate-limit backoff). Absent for every other `result` |
| `verification_requested_at` | No | The `verification_requested_at` of the `Repository` whose update event started this pass (CTRL-CORE-06, "Verification requests"). Absent for a pass that no verification request started |
| `pull_request_search` | Yes | `DONE` (the control plane searched the pull requests in this pass, or reused the search result that it caches) or `SKIPPED` (it made no search: the `Repository` is `Verified`, the forge search is rate limited or failed, or `result` is `READ_FAILED`). `SKIPPED` when `result` is `READ_FAILED` |
| `pull_request_candidates` | No | At most 5 open pull requests that the search found, each with `number` (a positive integer), `title`, `author` (the forge login of the pull request author), `head_commit_sha` (40 hex characters), and `registration_file`: the raw bytes of `.hypershell/registration.yaml` at that head commit, at most 64 KiB; a pull request whose file is missing at the head commit or larger than 64 KiB is not sent. Only when `pull_request_search` is `DONE`. The control plane sends only a pull request whose changed files add or change `.hypershell/registration.yaml` (CTRL-CORE-06, "Pull request search") |

**What the control plane reads.** The control plane SHALL read anonymously, or with a
credential that only raises the rate limit, and SHALL address the repository by its
`forge_repository_id`, not by its name (for GitHub, `GET /repositories/{id}` and the
`/repositories/{id}/...` endpoints). It SHALL resolve the forge-reported default branch
to one commit, and SHALL read the registration file at that commit only. It SHALL send
`result` `NOT_PUBLIC` when the forge reports `private` `true` or a `visibility` other
than `public`, also when its credential can read the repository. A credential that the
forge rejects SHALL NOT stop a verification read: the control plane SHALL read again
anonymously (CTRL-CORE-06, "Rejected credential"). For a registration
with no recorded forge identity (PLAT-DATA-37), the control plane SHALL address the
repository by the path of its `url` until the API server records the identity
("Identity capture" below). The control plane SHALL make no verification read for a
registration whose `verification_reason` is `RepositoryHostNotSupported`. The read
cadence, the pull request search, and the import at the verified commit are in
[`control-plane.spec.md`](./control-plane.spec.md) (CTRL-CORE-06, "Verification
reads").

**Outcome.** The API server SHALL check the report in this order, and SHALL stop at the
first row that holds:

| Step | Condition | Outcome |
| --- | --- | --- |
| 1 | The request breaks the table above, other than in a field of one pull request candidate ("Pull request detection" below) | `InvalidArgument`. No change. |
| 2 | The registration is `Superseded` or `Expired`, or is `Pending` after `pending_expires_at` | `FailedPrecondition` with the reason `repository_registration_closed`. No change, except the storage of `Expired`. |
| 3 | `HYPERSHELL_INSTANCE_URL` is unset (PLAT-DATA-44, "Verification disabled") | `FailedPrecondition` with the reason `repository_verification_unavailable`. No change. |
| 4 | The host of `url` breaks the host rule of PLAT-DATA-37 | Non-matching, reason `RepositoryHostNotSupported` |
| 5 | `result` is `NOT_FOUND` | Non-matching, reason `RepositoryNotFound` |
| 6 | `result` is `NOT_PUBLIC` | Non-matching, reason `RepositoryNotPublic` |
| 7 | The mode is `enforce`, `result` is `FOUND`, the registration has no recorded forge identity, and `forge_full_name` is not the repository path of `url`, compared ASCII case-insensitively | Non-matching, reason `RepositoryUrlNotCanonical`. No forge identity is recorded. |
| 8 | `result` is `FOUND` and the registration has no recorded forge identity | Identity capture (below), then continue at step 10 |
| 9 | `result` is `FOUND` and `forge_repository_id` is not the recorded value | `InvalidArgument`. No change. |
| 10 | `forge_owner_id` is not the recorded value (the repository was transferred) | Non-matching, reason `RepositoryOwnerChanged`. The new owner registers again. |
| 11 | `registration_file` is absent | Non-matching, reason `RegistrationFileMissing` |
| 12 | The file is invalid (PLAT-DATA-39) | Non-matching, reason `InvalidRegistrationFile` |
| 13 | No entry matches (PLAT-DATA-39) | Non-matching, reason `RegistrationEntryMismatch` |
| 14 | The realm directory is not available for the owner validation (PLAT-DATA-39) | `Unavailable`. No change. |
| 15 | An entry matches, and none of its owners is valid (PLAT-DATA-39, "Owner validation") | Non-matching, reason `NoValidOwner` |
| 16 | An entry matches, and at least one of its owners is valid | Matching |

For a report whose `result` is `READ_FAILED`, the API server SHALL apply steps 1 to 3,
and then the failed check below in place of steps 4 to 16.

**Check fields.** For each accepted report, whatever its `result`, the API server SHALL
set `last_checked_at` to the time at which it accepts the report, in the same write as
the outcome of the report. For a report that read the repository (`result` `FOUND`,
`NOT_FOUND`, or `NOT_PUBLIC`) it SHALL set `last_check_reason` to `Observed` and clear
`last_check_message`. A refused report (`InvalidArgument`, `FailedPrecondition`, or
`Unavailable`) SHALL change no check field.

**Failed check.** For a report whose `result` is `READ_FAILED`, the API server SHALL:

- set `last_check_reason` to `ForgeCredentialRejected` when `read_failure` is
  `CREDENTIAL_REJECTED`, and to `ForgeUnavailable` otherwise;
- set `last_check_message` to one sentence that names the read of `failed_read` and
  the cause of `read_failure`, from a fixed text for each value, for example "The
  forge rate limit stopped the read of the registration file." or "The forge rejected
  the HyperShell forge credential, and the read of the repository without it failed.";
  the sentence SHALL contain no token, no URL, and no text from a forge response;
- keep `verification_state`, `verification_reason`, `owners`, `verified_commit_sha`,
  `pull_request`, `forge_full_name`, `forge_default_branch`, and the forge identity
  unchanged (PLAT-DATA-38, "Transitions"); and
- apply "Answer to a verification request" below.

A failed check SHALL NOT change `import_source` or `import_allowed`, and the response
SHALL carry the `Repository` without `challenge`, as for every accepted report.

**Answer to a verification request.** When an accepted report carries
`verification_requested_at` equal to the stored `verification_requested_at`, compared
at microsecond precision, the API server SHALL set `verification_request_answered_at`
to the `last_checked_at` of that report, in the same write. A report that carries
another value, or none, SHALL NOT change `verification_request_answered_at`, and the
rest of the report SHALL apply. Thus the report of a pass that started before a newer
request does not answer that request.

**Identity capture.** A registration has no recorded forge identity when the forge did
not accept its create in the mode `observe` (PLAT-DATA-37, "Result by mode"), or when it
existed before verification (`data-model.transitional.spec.md`, PLAT-DATT-01). At step 8
the API server SHALL store `forge_repository_id` and `forge_owner_id` from the report,
once, in the same write as the outcome of the report. This is the only case in which a
report sets them. A later report with another `forge_repository_id` gets
`InvalidArgument` (step 9). The API server SHALL make no forge request for the capture:
the control plane read the repository at the path of `url`. In `enforce`, the step 7
check makes sure that the forge served the repository at that path, not at a redirect.
In `observe`, the API server SHALL also capture the identity of a redirect, because the
legacy import already reads the repository that the redirect names; the registration
then reports `repository_url_not_canonical` (PLAT-DATA-44) until it verifies.

The API server SHALL then apply the transition of PLAT-DATA-38 for a matching or a
non-matching observation. For a report with `result` `FOUND`, it SHALL also store
`forge_full_name` and `forge_default_branch`, so that a rename that keeps the
repository ID and the owner ID changes no state and shows the current name. It SHALL
set `pull_request` as "Pull request detection" below defines. A matching
observation SHALL also set `verified_commit_sha` to `commit_sha`. The response SHALL
carry the `Repository` without `challenge`. A refused report SHALL change nothing.
`registration_file` and the `registration_file` of each candidate SHALL NOT enter an
event, a log, a metric label, or a trace attribute.

**Pull request detection.** A pull request is shown to help the user find and merge
the change that verifies the registration. It is for display only: a pull request
SHALL NOT change `verification_state`, `verification_reason`, `owners`, or
`verified_commit_sha`, and SHALL NOT allow an import. Only the registration file at a
commit of the forge default branch verifies (PLAT-DATA-38, PLAT-DATA-39). The API
server SHALL set `pull_request` after it applies the transition, in this order:

1. When the resulting state is `Verified`, or `result` is `NOT_FOUND` or
   `NOT_PUBLIC`, it SHALL clear `pull_request`. A failed check (`result`
   `READ_FAILED`) keeps the stored `pull_request` ("Failed check" above).
2. When `pull_request_search` is `SKIPPED`, it SHALL keep the stored `pull_request`.
3. Otherwise it SHALL set `pull_request` from the qualifying candidate with the lowest
   `number`, or clear it when no candidate qualifies.

A candidate qualifies only when its `registration_file` is a valid file (PLAT-DATA-39,
"Valid file") with at least one entry whose `repository_id` equals the recorded
`forge_repository_id` as a decimal value and whose `challenge` equals the
registration's `challenge`, compared in constant time. The `instance` and the owners
of the entry are not checked for display. A pull request whose title, body, or commit
message mentions `challenge_id`, but whose changes do not add such an entry, SHALL NOT
be shown. Thus a decoy pull request cannot put a link on the registration. A
candidate that breaks the request table (for example a `title` longer than 256
characters, an `author` that is not 1 to 64 characters of ASCII letters, digits, `-`,
`[`, and `]`, or a `title` with a control character or a Unicode bidirectional
control: U+061C, U+200E, U+200F, U+202A to U+202E, or U+2066 to U+2069) SHALL be ignored, and the rest of
the report SHALL apply, so that one bad pull request cannot block a verification.

The stored `pull_request` SHALL have:

| Field | Source |
| --- | --- |
| `number` | The candidate `number` |
| `title` | The candidate `title` |
| `author` | The candidate `author` |
| `url` | `https://github.com/<forge_full_name>/pull/<number>`, built by the API server from the `forge_full_name` of the same report, which the control plane read by `forge_repository_id`, and the `number`. The API server SHALL NOT take a URL, a host, or a path from the pull request. |

`title` and `author` are untrusted text from the forge. Every client of the REST,
gRPC, and CLI representations (the web console and `hsctl`) SHALL show `number`,
`title`, and `author` as plain text, never as HTML, Markdown, or another markup, and
SHALL take the link only from `url`.

#### Scenario: PLAT-DATA-40.01 -- A file on another branch does not verify

- GIVEN the `Pending` `Repository` R1, and its repository has a correct registration file on the branch `feature` only
- WHEN the control plane reports the default-branch commit, which has no registration file
- THEN R1 SHALL stay `Pending` with `verification_reason` `RegistrationFileMissing`

#### Scenario: PLAT-DATA-40.02 -- A fork pull request is shown but does not verify

- GIVEN the `Pending` `Repository` R1 for `acme/app` with `forge_repository_id` `123`, and a fork pull request #42 by `contrib-1` with the title `Register hsreg-r1`, which adds `.hypershell/registration.yaml` with an entry that has `repository_id` `123` and the challenge of R1
- WHEN the control plane reports the default-branch commit, which has no registration file, with `pull_request_search` `DONE` and #42 as a candidate with its file at the head commit
- THEN R1 SHALL stay `Pending` with `verification_reason` `RegistrationFileMissing`
- AND its `pull_request` SHALL have `number` `42`, `title` `Register hsreg-r1`, `author` `contrib-1`, and `url` `https://github.com/acme/app/pull/42`
- AND after the pull request is merged, a report of the new default-branch commit SHALL make R1 `Verified` and clear `pull_request`

#### Scenario: PLAT-DATA-40.03 -- A transferred repository is unverified

- GIVEN the `Verified` `Repository` R1 with `forge_owner_id` `456`
- WHEN the control plane reports `result` `FOUND` with `forge_owner_id` `999`
- THEN R1 SHALL be `Unverified` with `verification_reason` `RepositoryOwnerChanged`

#### Scenario: PLAT-DATA-40.04 -- A rename keeps the state

- GIVEN the `Verified` `Repository` R1 with `forge_full_name` `acme/app`
- WHEN the control plane reports a matching observation with `forge_full_name` `acme/app2` and the recorded IDs
- THEN R1 SHALL stay `Verified` and its `forge_full_name` SHALL be `acme/app2`

#### Scenario: PLAT-DATA-40.05 -- A repository that becomes private is unverified

- GIVEN the `Verified` `Repository` R1
- WHEN the control plane reports `result` `NOT_PUBLIC`, or `result` `NOT_FOUND`
- THEN R1 SHALL be `Unverified` with `verification_reason` `RepositoryNotPublic`, or `RepositoryNotFound`
- AND in the mode `enforce`, `import_allowed` SHALL be `false`

#### Scenario: PLAT-DATA-40.06 -- An unchanged report changes only the check time

- GIVEN the `Verified` `Repository` R1 after a matching observation of commit `c1`
- WHEN the control plane reports the same observation again
- THEN the API server SHALL change only `last_checked_at` of R1 and SHALL emit one update event
- AND that event SHALL cause no forge read and no import (CTRL-CORE-06)

#### Scenario: PLAT-DATA-40.07 -- Only the control plane reports

- GIVEN a `platform:admin` user, and the control-plane identity with the import metadata of `Repository` R2
- WHEN each one calls `ReportRepositoryObservation` for R1
- THEN each call SHALL return `PermissionDenied`, and R1 SHALL be unchanged

#### Scenario: PLAT-DATA-40.08 -- The first accepted report records a missing forge identity

- GIVEN the `Pending` `Repository` R1 for `https://github.com/acme/app` with no recorded forge identity
- WHEN the control plane reports `result` `FOUND` with `forge_full_name` `Acme/App`, `forge_repository_id` `123`, and `forge_owner_id` `456`
- THEN R1 SHALL have `forge_repository_id` `123` and `forge_owner_id` `456`
- AND a later report for R1 with `forge_repository_id` `999` SHALL return `InvalidArgument` and change nothing
- AND on an instance in `enforce`, for the `Pending` `Repository` R2 for `https://github.com/acme/old` with no recorded forge identity, a report with `forge_full_name` `acme/new` SHALL leave R2 `Pending` with `verification_reason` `RepositoryUrlNotCanonical` and no forge identity
- AND on an instance in `observe`, the same report SHALL record the forge identity of R2 from the report

#### Scenario: PLAT-DATA-40.09 -- A decoy pull request is not shown

- GIVEN the `Pending` `Repository` R1 with `forge_repository_id` `123` and `challenge_id` `hsreg-r1`
- AND the open pull request #50 has `hsreg-r1` in its title and body and adds `.hypershell/registration.yaml` whose only entry has the challenge `hsrc_other`
- AND the open pull request #51 adds a registration file whose entry has the challenge of R1 and `repository_id` `777`
- AND the open pull request #60 adds a registration file whose entry has the challenge of R1 and `repository_id` `123`, but a title of 300 characters
- AND the open pull request #61 adds the same registration file as #60, but its title has the bidirectional control U+202E
- WHEN the control plane reports a non-matching observation with `pull_request_search` `DONE` and #50, #51, #60, and #61 as candidates
- THEN R1 SHALL have no `pull_request`
- AND R1 SHALL have the state and the `verification_reason` of the observation, as with no candidate
- AND a report whose `forge_full_name` is `../app` or `acme/app/pull` SHALL get `InvalidArgument` and SHALL change nothing, so that no pull request link leaves the path of the repository

#### Scenario: PLAT-DATA-40.10 -- The lowest qualifying pull request is shown as plain text

- GIVEN the `Pending` `Repository` R1 for `acme/app` with `forge_repository_id` `123`
- AND the open pull requests #42 and #57 each add a registration file with an entry that has the challenge of R1 and `repository_id` `123`, and #42 has the title `<a href="https://evil.example">verify</a>`
- WHEN the control plane reports a non-matching observation with `forge_full_name` `acme/app` and #57 and #42 as candidates
- THEN R1 SHALL have `pull_request` `number` `42` with `url` `https://github.com/acme/app/pull/42` and the title as the literal text that the forge reported
- AND the web console and `hsctl` SHALL show that title as text, with no link to `https://evil.example`
- AND a later report with `pull_request_search` `SKIPPED` SHALL keep `pull_request` #42, and a later report with `pull_request_search` `DONE` and no candidate SHALL clear it

#### Scenario: PLAT-DATA-40.11 -- A failed check keeps the state and shows the cause

- GIVEN the `Pending` `Repository` R1 with `verification_reason` `RegistrationFileMissing`, `pull_request` #42, and `last_checked_at` `null`
- WHEN the control plane reports `result` `READ_FAILED` with `read_failure` `SERVER_ERROR` and `failed_read` `DEFAULT_BRANCH_COMMIT`
- THEN R1 SHALL stay `Pending` with `verification_reason` `RegistrationFileMissing` and `pull_request` #42
- AND `last_checked_at` SHALL be the time of the report, `last_check_reason` SHALL be `ForgeUnavailable`, and `last_check_message` SHALL name the read of the default-branch commit and a forge server error, with no URL and no token
- AND one update event SHALL be emitted
- AND a later report of R1 with `result` `FOUND` SHALL set `last_check_reason` `Observed` and clear `last_check_message`
- AND for the `Verified` `Repository` R2 in the mode `enforce`, a report with `result` `READ_FAILED` and `read_failure` `CREDENTIAL_REJECTED` SHALL keep R2 `Verified` with `import_allowed` `true`, and set `last_check_reason` `ForgeCredentialRejected`

#### Scenario: PLAT-DATA-40.12 -- A malformed failed check is refused

- GIVEN the `Pending` `Repository` R1
- WHEN the control plane reports `result` `READ_FAILED` without `read_failure`, or with a `commit_sha`, or with `pull_request_search` `DONE`
- THEN the report SHALL return `InvalidArgument`
- AND R1 SHALL be unchanged, including `last_checked_at`, and no event SHALL be emitted

### Requirement: PLAT-DATA-41 -- Repository Access

The REST API SHALL authorize `Repository` requests as follows:

| Operation | `gateway:creator` or `platform:admin` gate of SEC-RBAC-19 | Allowed callers |
| --- | --- | --- |
| List | Yes | Every caller that passes the gate. The list returns only the registrations that are visible to the caller (see "Visible registrations" below). |
| Get | Yes | A caller to whom the registration is visible: an owner of the registration, the `registrant`, or a `platform:admin`. Any other caller gets `404 Not Found`. |
| Create | Yes | Every caller that passes the gate, and no other caller. The caller becomes the `registrant`. |
| `PATCH` | Yes | An owner of the registration, or a `platform:admin`. The `PATCH` changes only `secret_source_id` (PLAT-DATA-10, "Writable after create"). |
| Verification request (PLAT-DATA-43) | Yes | An owner of the registration, the `registrant`, or a `platform:admin` |
| Delete | No | An owner of the registration, or a `platform:admin`. The `registrant` MAY also delete a registration that has no owners (a `Pending`, `Superseded`, or `Expired` registration that never verified). The delete also removes the resources that the registration imported (PLAT-DATA-46). |

A caller that the table does not allow SHALL get `403 Forbidden`, and the request
SHALL change nothing, except for a get, which returns `404 Not Found` (see "Visible
registrations" below). A caller that does not pass the gate SHALL get `403 Forbidden`
for a list, a get, or a create, and a refused create SHALL write nothing. A `PATCH`, a
verification request, or a delete by a caller that the table does not allow SHALL
return `403 Forbidden` also when the registration is not visible to the caller, as a
denied write of a `Gateway` does (`security/rbac-enforcement.spec.md`, SEC-RBAC-09). A
user is an owner when the user's username is in `owners` (PLAT-DATA-38). Other changes
to a registration come from the repository, through its registration file.

**Visible registrations.** A registration SHALL be visible to a caller only when one of
these holds:

1. the caller's username equals the `registrant`;
2. the caller's username equals one element of `owners`;
3. the caller holds `platform:admin`, which sees every registration, as for gateways
   (`gateway-access-management.spec.md`, GTW-ACC-08).

Both comparisons SHALL be exact: the username and the stored value are equal byte for
byte. A username that is only a part of an owner (`bob` and the owner `bobby`), or of
the stored list of owners, SHALL NOT match. No other role SHALL make a registration
visible: `gateway:creator`, `fleet:reader` (SEC-RBAC-29), `dashboard:viewer`
(SEC-RBAC-37), and every other role see only the registrations of rules 1 and 2. A
registration with an empty `registrant` and empty `owners`
(`data-model.transitional.spec.md`, PLAT-DATT-01) is visible only to a `platform:admin`.
When authentication is off, enforcement is off (`security/rbac-enforcement.spec.md`,
SEC-RBAC-14), and every caller sees every registration.

The registrant is a viewer because a `Pending` registration has no owners yet, and the
registrant needs it to follow the registration guidance (PLAT-DATA-45). A registration
tells who owns a repository and how far its verification got, so it is the information
of its registrant and its owners.

- **List.** The REST list SHALL return only the visible registrations. The API server
  SHALL apply the visibility restriction in the database query, combined with the
  caller's `search` with `and`, before it counts, sorts, and pages. Thus `total`,
  `page`, `size`, `search`, and `orderBy` act only on the visible registrations, and a
  page never has fewer rows because rows were removed after the query. A caller's
  `search` SHALL NOT widen the restriction (`security/rbac-enforcement.spec.md`,
  SEC-RBAC-10). A caller with no visible registration gets `200 OK` with an empty
  `items` array and `total` `0`.
- **Get.** A get of a registration that is not visible to the caller SHALL return
  `404 Not Found` with the same body as a get of an ID that names no `Repository`
  (SEC-RBAC-10).
- **gRPC.** The gRPC `RepositoryService` SHALL show a user caller no registration that
  this rule does not make visible. Its list, watch, and get SHALL be authorized for a
  user caller only when the caller holds `platform:admin`, who sees every registration.
  Every other user caller SHALL get `PermissionDenied` and no `Repository` data
  (`security/rbac-enforcement.spec.md`, SEC-RBAC-09). A registered control-plane
  identity SHALL list, watch, and get every `Repository`, so that the
  `RepositoryReconciler` can import and verify each one.

**References from other resources.** A response that refers to a `Repository` from
another resource SHALL carry at most the `Repository` `id`, its `url`, and a
verification state that the other resource defines. This covers the `repository_id`
of an `AgentRuntime`, the `repository_id` and `repository_url` of a
`PlatformServiceAccount` (`platform-service-accounts.spec.md`), the import-ownership
`repository_id` of an imported resource (PLAT-DATA-11), the `registered_repository_id`,
`repository_registration`, and `enforce_would_block` of a `CITrust` (PLAT-DATA-42), and
the refusal of a `CITrust` write (PLAT-DATA-42). Such a response, and every error
message of a request for another resource that names a `Repository`, SHALL NOT carry
its `owners`, `registrant`, `challenge`, `challenge_id`, forge identity
(`forge_repository_id`, `forge_owner_id`, `forge_full_name`, `forge_default_branch`),
`verification_reason`, `pull_request`, or `status`, whether or not the registration is
visible to the caller. A caller reads those fields only through a get or a list of the
`Repository`. A list of another kind that a caller filters by `repository_id`, for
example the `Gateway` list, SHALL return only the rows that the caller can see under
the rules of that kind, selected by their stored `repository_id`. The filter SHALL NOT
check whether the `Repository` exists or is visible to the caller, so that it shows
nothing about a registration beyond the rows that the caller can already see.

**Delete without `gateway:creator`.** A delete SHALL NOT require `gateway:creator`.
The owners come from the registration file, not from HyperShell roles, so an owner who
does not hold `gateway:creator` can still remove the registration of the repository.
The delete keeps every other check: the caller is authenticated, the table above
allows the caller, and the delete refusals of PLAT-DATA-46 (a referencing
`AgentRuntime`, or an imported account that is the only owner of a gateway) apply. Every other `Repository` request keeps the SEC-RBAC-19 gate.

A `platform:admin` keeps owner-equivalent rights on a registration, as on a gateway
(`gateway-access-management.spec.md`, GTW-ACC-08), so that an operator can remove an
abusive or broken registration. The registrant MAY withdraw a registration that never
verified, because that registration grants nothing.

**Challenge visibility.** The REST representation SHALL carry `challenge` only when
the caller is the `registrant` or an owner. For every other caller, including a
`platform:admin`, it SHALL omit the field, except as `data-model.transitional.spec.md`
(PLAT-DATT-01) defines. The challenge SHALL NOT be in a gRPC message other than the
`registration_file` of an observation report (PLAT-DATA-40), an event, a log, an error
message, a metric label, or a trace attribute.

**Delete impact visibility.** The get by ID SHALL carry `imported_resources` only for a
caller whom the Delete row above allows, as PLAT-DATA-46 ("Visibility of what a delete
removes") defines.

**No search or sort by the challenge.** A list request on REST or gRPC whose `search`
or `orderBy` names the `challenge` column SHALL return `400 Bad Request` (gRPC
`InvalidArgument`) and SHALL read nothing. The check SHALL compare the identifier
without letter case, bare (`challenge`) and qualified (`repositories.challenge`),
because PostgreSQL folds an unquoted identifier to lower case: otherwise a search such
as `CHALLENGE like 'hsrc_a%'` would reveal a challenge one character at a time.

#### Scenario: PLAT-DATA-41.01 -- Only the registrant and the owners see the challenge

- GIVEN the `Verified` `Repository` R1 with `registrant` `user-a` and `owners` `[maint-1]`
- WHEN user-a, maint-1, and a `platform:admin` get R1 and list repositories
- THEN the get and list responses to user-a and maint-1 SHALL carry `challenge`
- AND the get and list responses to the `platform:admin` SHALL NOT carry `challenge`

#### Scenario: PLAT-DATA-41.02 -- Only the owners delete a verified registration

- GIVEN the `Verified` `Repository` R1 with `registrant` `user-a` and `owners` `[maint-1]`
- WHEN user-a or user-b deletes R1, or sends a `PATCH` for R1
- THEN the API server SHALL return `403 Forbidden` and R1 SHALL be unchanged
- AND a delete by maint-1 SHALL succeed

#### Scenario: PLAT-DATA-41.03 -- The registrant deletes a registration that never verified

- GIVEN the `Pending` `Repository` R1 with `registrant` `user-a`
- WHEN user-a deletes R1
- THEN the API server SHALL delete R1
- AND a delete of R1 by user-b SHALL return `403 Forbidden`

#### Scenario: PLAT-DATA-41.04 -- An owner without gateway:creator deletes the registration

- GIVEN the `Verified` `Repository` R1 with `owners` `[maint-1]`, and maint-1 holds neither `gateway:creator` nor `platform:admin`
- WHEN maint-1 sends a `PATCH` or a verification request for R1
- THEN the API server SHALL return `403 Forbidden` and R1 SHALL be unchanged
- AND a delete of R1 by user-c, who holds no role and is not an owner, SHALL return `403 Forbidden`
- AND a delete of R1 by maint-1 SHALL succeed

#### Scenario: PLAT-DATA-41.05 -- A platform:admin has owner-equal rights

- GIVEN the `Verified` `Repository` R1 with `owners` `[maint-1]`, and user-p holds `platform:admin` and is not in `owners`
- WHEN user-p sends a `PATCH` for R1 that sets `secret_source_id`, sends a verification request for R1, and then deletes R1
- THEN each request SHALL succeed
- AND no response to user-p SHALL carry `challenge`

#### Scenario: PLAT-DATA-41.06 -- A list cannot search or sort by the challenge in any letter case

- GIVEN the `Pending` `Repository` R1, and user-b, a `gateway:creator` who is not the `registrant` of R1
- WHEN user-b lists repositories with `search` `challenge like 'hsrc_a%'`, `CHALLENGE like 'hsrc_a%'`, `Challenge like 'hsrc_a%'`, or `repositories.Challenge = 'x'`, or with `orderBy` `challenge`, `CHALLENGE desc`, or `repositories.Challenge`
- THEN each request SHALL return `400 Bad Request`
- AND no response SHALL carry or order by the `challenge` of R1

#### Scenario: PLAT-DATA-41.07 -- A registration is hidden from other users

- GIVEN user-a registered the `Pending` `Repository` R1
- AND user-b holds `gateway:creator`, `fleet:reader`, and `dashboard:viewer`, and is not the `registrant` or an owner of R1
- WHEN user-b lists repositories over REST and gets R1
- THEN the list response to user-b SHALL NOT contain R1
- AND the get of R1 by user-b SHALL return `404 Not Found` with the same body as a get of an ID that names no `Repository`
- AND a `platform:admin` SHALL see R1 in the list and SHALL get R1

#### Scenario: PLAT-DATA-41.08 -- The owners and the registrant see a verified registration

- GIVEN user-a registered the `Repository` R1, and a matching observation made R1 `Verified` with `owners` `[user-c, maint-1]`
- WHEN user-a and user-c each list repositories and get R1
- THEN each list response SHALL contain R1, and each get SHALL return R1
- AND user-a SHALL see R1 as the `registrant`, although user-a is not in `owners`

#### Scenario: PLAT-DATA-41.09 -- An owner matches only the exact username

- GIVEN the `Verified` `Repository` R1 with `registrant` `alice` and `owners` `[bobby]`
- WHEN user `bob`, a `gateway:creator`, lists repositories and gets R1
- THEN the list response SHALL NOT contain R1
- AND the get SHALL return `404 Not Found`

#### Scenario: PLAT-DATA-41.10 -- Paging, search, and sort count only visible registrations

- GIVEN 30 registrations, of which user-a is the `registrant` of 5 named `a-1` to `a-5`, an owner of 2 others, and neither of the other 23
- WHEN user-a lists repositories with `size` `5`, `orderBy` `name asc`, and no `search`
- THEN the response SHALL have `total` `7` and 5 rows, all visible to user-a
- AND page 2 SHALL have the other 2 visible registrations
- AND a list with `search` `name like 'a-%'` SHALL have `total` `5`
- AND a list with `search` `name like 'a-%' or name like '%'` SHALL have `total` `7` and SHALL NOT return a registration that is not visible to user-a (SEC-RBAC-10)

#### Scenario: PLAT-DATA-41.11 -- A create needs gateway:creator or platform:admin

- GIVEN user-n is authenticated and holds no role, not even the realm default role
- WHEN user-n creates a `Repository` for a public repository
- THEN the API server SHALL return `403 Forbidden`
- AND no `Repository` SHALL be written
- AND the same create by a `gateway:creator` SHALL create a `Pending` `Repository` with `registrant` set to that user

#### Scenario: PLAT-DATA-41.12 -- gRPC reads are for a platform:admin and the control plane

- GIVEN user-a registered the `Repository` R1, and user-b is a `gateway:creator` who is not an owner of R1
- WHEN user-b calls `ListRepositories`, `GetRepository` for R1, or `WatchRepositories`
- THEN each call SHALL return `PermissionDenied` with no `Repository` data
- AND the same calls by a `platform:admin` SHALL return R1
- AND the control-plane identity SHALL list, get, and watch R1 and every other `Repository`

#### Scenario: PLAT-DATA-41.13 -- A reference does not show the owners of a hidden registration

- GIVEN the `Verified` `Repository` R1 with `registrant` `user-a` and `owners` `[maint-1]`
- AND R1 imported the `PlatformServiceAccount` `ci-bot`, whose manifest names user-b as an owner, and a `CITrust` of the gateway `gw-1` that user-b owns, with `registered_repository_id` R1
- WHEN user-b gets `ci-bot` and the `CITrust`
- THEN the responses SHALL carry the `id` and the `url` of R1, and the `repository_registration` `verified` of the `CITrust`
- AND no response SHALL carry `user-a`, `maint-1`, the `challenge`, or the forge identity of R1
- AND a get of R1 by user-b SHALL return `404 Not Found`

### Requirement: PLAT-DATA-43 -- Repository Verification Request

A commit to a repository makes no `Repository` event, so without a request the first
verification after a maintainer commits the registration file waits for the hourly
drift re-check of the control plane (`control-plane.spec.md`, CTRL-CORE-06). The REST
API SHALL therefore accept a request to verify a registration now:
`POST /api/hypershell/ext/repositories/{id}/verify`, with an empty body or `{}`.

**Authorization.** The callers of PLAT-DATA-41 ("Verification request") MAY send it:
an owner of the registration, its `registrant`, or a `platform:admin`, each after the
SEC-RBAC-19 gate. Any other caller SHALL get `403 Forbidden`, and an unknown `id`
SHALL get `404 Not Found`.

**Outcome.** The API server SHALL check an authorized request in this order and stop
at the first row that holds:

| Step | Condition | Response |
| --- | --- | --- |
| 1 | The body is not empty and is not `{}` | `400 Bad Request` |
| 2 | The registration is `Superseded` or `Expired`, or is `Pending` after `pending_expires_at` | `409 Conflict` whose `reason` starts with `repository_registration_closed:` |
| 3 | `HYPERSHELL_INSTANCE_URL` is unset (PLAT-DATA-44, "Verification disabled") | `503 Service Unavailable` whose `reason` starts with `repository_verification_unavailable:` |
| 4 | `verification_requested_at` is less than 60 seconds ago | `429 Too Many Requests` whose `reason` starts with `repository_verify_rate_limited:`, with a `Retry-After` header that gives the whole seconds until 60 seconds after `verification_requested_at` |
| 5 | Otherwise | `202 Accepted` with the `Repository` representation (PLAT-DATA-41, "Challenge visibility") |

For step 5 the API server SHALL set `verification_requested_at` to the current time
and emit one `Repository` update event (PLAT-DATA-38, "Events"). It SHALL make the
check of step 4 and the write in one atomic step, so that concurrent requests for one
`Repository` give at most one `202 Accepted` in 60 seconds. A refused request SHALL
change nothing. The limit applies to the `Repository`, whatever the caller, so that the
requests for one registration cause at most one verification read each minute.

The request changes no verification state. The control plane makes a verification
read when the update event arrives, and reports it (PLAT-DATA-40; `control-plane.spec.md`,
CTRL-CORE-06, "Verification requests"). The control plane SHALL answer every accepted
request with a report, also when the forge cannot be read: a failed check is an
answer (PLAT-DATA-40, "Failed check"). The accepted report of that pass sets
`verification_request_answered_at` (PLAT-DATA-40, "Answer to a verification
request"). The client reads the result from the `Repository`: the request is answered
when `verification_request_answered_at` is not earlier than
`verification_requested_at`, and the outcome is `verification_state`,
`verification_reason`, and `last_check_reason`. The request is accepted in the states
`Pending`, `Verified`, and `Unverified`, so that a registration can also be checked
again after a change of the registration file or after a failed check.

#### Scenario: PLAT-DATA-43.01 -- An owner requests a verification

- GIVEN the `Pending` `Repository` R1 with `registrant` `user-a`, and `verification_requested_at` `null`
- WHEN user-a sends `POST /api/hypershell/ext/repositories/{R1}/verify`
- THEN the API server SHALL return `202 Accepted` with R1, whose `verification_requested_at` is the time of the request
- AND R1 SHALL still be `Pending`
- AND one `Repository` update event SHALL be emitted

#### Scenario: PLAT-DATA-43.02 -- A second request within a minute is refused

- GIVEN the `Verified` `Repository` R1 with `owners` `[maint-1, maint-2]`, and maint-1 sent an accepted verification request 20 seconds ago
- WHEN maint-2 sends a verification request for R1
- THEN the API server SHALL return `429 Too Many Requests` whose `reason` starts with `repository_verify_rate_limited:`, with `Retry-After` `40`
- AND `verification_requested_at` SHALL be unchanged, and no event SHALL be emitted
- AND a request by maint-2 61 seconds after the accepted request SHALL return `202 Accepted`

#### Scenario: PLAT-DATA-43.03 -- Other callers cannot request a verification

- GIVEN the `Pending` `Repository` R1 with `registrant` `user-a` and no owners
- WHEN user-b, a `gateway:creator`, sends a verification request for R1
- THEN the API server SHALL return `403 Forbidden` and R1 SHALL be unchanged
- AND a verification request by a `platform:admin` SHALL return `202 Accepted`

#### Scenario: PLAT-DATA-43.04 -- A closed registration cannot be verified

- GIVEN the `Superseded` `Repository` R1 and the `Expired` `Repository` R2, each with `registrant` `user-a`
- WHEN user-a sends a verification request for R1 or R2
- THEN the API server SHALL return `409 Conflict` whose `reason` starts with `repository_registration_closed:`
- AND neither registration SHALL change

#### Scenario: PLAT-DATA-43.05 -- A request whose read fails is answered

- GIVEN the `Pending` `Repository` R1 with `verification_reason` `RegistrationFileMissing`, and the forge cannot be read for R1
- WHEN user-a's verification request at 20:53:27Z is accepted, and the control plane reports `result` `READ_FAILED` with `verification_requested_at` 20:53:27Z
- THEN R1 SHALL have `verification_request_answered_at` equal to its new `last_checked_at`, which is not earlier than 20:53:27Z
- AND R1 SHALL stay `Pending` with `verification_reason` `RegistrationFileMissing` and have `last_check_reason` `ForgeUnavailable` or `ForgeCredentialRejected`
- AND a verification request 61 seconds after the first SHALL return `202 Accepted`, and R1 SHALL count as unanswered until a report carries the new `verification_requested_at`

### Requirement: PLAT-DATA-44 -- Repository Verification Mode

Each HyperShell instance SHALL run repository verification in one of two modes, so that
an instance can show what verification would block before it blocks anything:

- `observe`: the states, the challenges, the registration file reads, the pull request
  detection, the verification request, and the guidance of PLAT-DATA-37 to PLAT-DATA-43
  work. The status shows what `enforce` would block. Nothing is blocked: `Repository`
  create and the import work as before verification, a `CITrust` write needs no
  `Verified` `Repository`, a `Pending` registration blocks nothing, and no registration
  expires.
- `enforce`: the public check, the pending limit, the import gate, the `CITrust` rule,
  the broker rule, and the expiry of PLAT-DATA-37 to PLAT-DATA-42 apply in full.

**Setting.** The API server SHALL read `HYPERSHELL_REPOSITORY_VERIFICATION` at start
(PLAT-DATA-37, "Settings"). It is optional. The accepted values are `observe` and
`enforce`, and the default is `observe`. Any other set value SHALL stop the API server
at start with an error that names the setting. The value applies to all replicas of
the API server; the control plane reads no mode and follows the `import_source` that
the API server computes.

**Verification disabled.** When `HYPERSHELL_INSTANCE_URL` is unset, repository
verification is disabled: no registration file entry can match (PLAT-DATA-39). The API
server SHALL then use the mode `observe`, also when `HYPERSHELL_REPOSITORY_VERIFICATION`
is `enforce`, and SHALL log one line at start that names `HYPERSHELL_INSTANCE_URL` and
says that verification is disabled. It SHALL refuse observation reports (PLAT-DATA-40,
step 3) and verification requests (PLAT-DATA-43, step 3) with the reason
`repository_verification_unavailable`. `Repository` create, reads, the other writes,
and the import SHALL work as in the mode `observe`.

**Enforcement start.** At the first start in which the mode is `enforce`, the API
server SHALL store the current time as the enforcement start, in the database. It SHALL
make the write in one atomic step that keeps an existing value, so that concurrent
replicas store one value and a restart, a later run in `observe`, or a new run in
`enforce` does not change it. The enforcement start is the start of the grace period of
each registration that existed at that time (PLAT-DATA-38, "Expiry"). The API server
SHALL log the enforcement start at each start in `enforce`.

**Mode rules.** The API server SHALL apply each rule in the column of the current mode:

| Rule | `observe` | `enforce` |
| --- | --- | --- |
| Public check, host rule, and canonical URL on create (PLAT-DATA-37) | The create succeeds. The registration records the result in `verification_reason`. | The create is refused. |
| Forge not available on create (PLAT-DATA-37) | The create succeeds with no forge identity. | `503 forge_unavailable` |
| Pending limit (PLAT-DATA-38) | The create succeeds. | `429 repository_pending_limit` |
| Import and import writes (PLAT-DATA-38, SEC-RBAC-09) | As "Import source" below, column `observe` | As "Import source" below, column `enforce` |
| `CITrust` write with no `Verified` `Repository` (PLAT-DATA-42) | The write succeeds with an empty `registered_repository_id`. | Refused with `repository_not_registered`. |
| Broker, for a `CITrust` or an imported account whose `Repository` is not `Verified` or not registered (PLAT-DATA-42, PLAT-PSA-25) | Not refused for that reason (PLAT-DATA-42, "Broker") | `403 ci_token_rejected` |
| Expiry of a `Pending` registration (PLAT-DATA-38) | None. `pending_expires_at` is `null`. | 14 days after the later of `created_at` and the enforcement start |
| States, challenges, reports, pull request detection, verification request, owners, access, URL uniqueness among `Verified` registrations, `Superseded`, and the link of trusts on verification (PLAT-DATA-38 to PLAT-DATA-43) | Apply | Apply |

**Import source.** The API server SHALL compute the read-only `import_source` of each
`Repository` at read time. The **import holder** of a repository is the one
registration of that repository (PLAT-DATA-10, "Unique among Verified registrations")
that may import as before verification: its `Verified` registration when there is one;
otherwise, among its registrations in the state `Pending` or `Unverified`, the one with
the latest `verified_at`; when none of them was ever `Verified`, the one with the
earliest `created_at`, and the lowest `id` when two have the same `created_at`. Thus a
registration that loses its proof stays the import holder, and an older registration
does not take over its import.

| `import_source` | `observe` | `enforce` |
| --- | --- | --- |
| `verified_commit`: the `.hypershell` root of the forge default branch at a verified commit (PLAT-DATA-10, "Import source") | Never | The registration is `Verified`. |
| `legacy`: the `import_path` subtree at `default_branch`, as before verification | The registration is the import holder of its repository. | Grace import: the registration is the import holder of its repository, is `Pending`, has a `created_at` before the enforcement start, the time is before its `pending_expires_at`, and its `verification_reason` is not `RepositoryNotPublic`, `RepositoryNotFound`, `RepositoryUrlNotCanonical`, or `RepositoryHostNotSupported`. |
| `none` | Every other registration | Every other registration |

At most one registration of a repository has an `import_source` other than `none`,
except the duplicates from before the unique-URL rule that
`data-model.transitional.spec.md` (PLAT-DATT-01) keeps importing in `observe`. Only the
import holder imports `PlatformServiceAccount` declarations
(`platform-service-accounts.spec.md`, PLAT-PSA-27, refusal 5), so the self-trust check of
PLAT-PSA-27 has one `Repository` for each repository. In `observe` the import holder of
a repository keeps its import as before verification, and a new registration of the
same repository imports nothing until it is the import holder.

**A later duplicate never stops the holder.** A registration created later than the
import holder, for example a `Pending` registration of the same repository by another
user, SHALL NOT change which registration is the import holder while it has not
verified, and SHALL NOT stop, refuse, or change any import of the import holder,
including its `PlatformServiceAccount` import, in either verification mode. Neither the
API server nor the control plane SHALL refuse an import of the import holder because
another `Repository` has the same normalized `url`. The later registration itself
imports nothing.

**A change of import holder.** The import SHALL NOT prune the resources that a
registration imported when its `import_source` becomes `none`; only the delete of the
`Repository` prunes them (PLAT-DATA-38, PLAT-DATA-46). The import never takes over a resource that
another `Repository` owns (PLAT-DATA-11, SEC-RBAC-09). Thus when a new registration
becomes the import holder, for example when it verifies and the earlier holder becomes
`Superseded`, its import writes for a name that the earlier holder still owns are
refused and reported in its `status` until the earlier `Repository` is deleted.

**A return to `observe`.** An instance MAY move from `enforce` back to `observe`. The
stored enforcement start SHALL stay, and a stored `Expired` or `Superseded` state SHALL
stay final, so such a registration imports nothing in `observe`. When the instance
then runs in `enforce` again, the grace import applies only to the registrations created
before the enforcement start, and a `Pending` registration created after it expires 14
days after its `created_at`.

**Status of what enforce blocks.** In both modes the REST and gRPC representations of a
`Repository` SHALL carry `verification_mode`, and the list `enforce_would_block`, which
the API server computes at read time. It SHALL contain each of these values whose
condition holds, in this order, and SHALL be empty when none holds:

| Value | Condition |
| --- | --- |
| `repository_host_not_supported` | The host of `url` breaks the host rule of PLAT-DATA-37. |
| `repository_not_public` | `verification_reason` is `RepositoryNotPublic` or `RepositoryNotFound`. |
| `repository_url_not_canonical` | The registration is not `Verified`, and `verification_reason` is `RepositoryUrlNotCanonical` or the repository path of `url` is not `forge_full_name`, compared ASCII case-insensitively. A rename after verification is not listed, because it changes no state (PLAT-DATA-40). |
| `repository_pending_limit` | The registration is `Pending`, its `registrant` is not empty, and it is not one of the 10 `Pending` registrations of its registrant with the earliest `created_at`. In `enforce` the create of such a registration is refused. |
| `repository_not_verified` | `verification_state` is not `Verified`. In `enforce` the registration imports nothing, except during its grace import, and the broker refuses its trusts and accounts. |

A `CITrust` SHALL carry its own `enforce_would_block` list (PLAT-DATA-42,
"Registration state").

**Tests.** The API server tests SHALL include one table test that runs each of these
cases in `observe` and in `enforce` and checks the result of each mode:

- the `import_source` and an import write for a `Pending`, a `Verified`, and an
  `Unverified` registration, and for a second registration of a repository that
  already has an import holder;
- a `CITrust` REST write and import write with and without a `Verified` `Repository`;
- a `Pending` registration created before the enforcement start, before and after the
  end of its 14 days, and a `Pending` registration created after the enforcement start.

The API server and the control plane SHALL start, and SHALL pass their existing tests,
with none of the settings `HYPERSHELL_REPOSITORY_VERIFICATION`,
`HYPERSHELL_INSTANCE_URL`, `HYPERSHELL_GITHUB_API_BASE`, and
`HYPERSHELL_GITHUB_TOKEN_FILE` set for the API server.

#### Scenario: PLAT-DATA-44.01 -- The default mode is observe

- GIVEN the API server starts with no `HYPERSHELL_REPOSITORY_VERIFICATION`, and with `HYPERSHELL_INSTANCE_URL` set
- WHEN a caller gets a `Repository`
- THEN the response SHALL have `verification_mode` `observe`
- AND the API server SHALL have logged one line at start that names `HYPERSHELL_REPOSITORY_VERIFICATION` and the mode `observe`
- AND no enforcement start SHALL be stored

#### Scenario: PLAT-DATA-44.02 -- The mode enforce records the enforcement start once

- GIVEN the API server has run only in `observe`, and starts with `HYPERSHELL_REPOSITORY_VERIFICATION` `enforce` and `HYPERSHELL_INSTANCE_URL` set at time T1
- WHEN two replicas start at the same time, and one replica restarts at T2, and the instance later runs in `observe` and then in `enforce` again at T3
- THEN the stored enforcement start SHALL be T1 after each of these starts
- AND each `Repository` SHALL have `verification_mode` `enforce` while the instance runs in `enforce`

#### Scenario: PLAT-DATA-44.03 -- An invalid mode stops the API server

- GIVEN `HYPERSHELL_REPOSITORY_VERIFICATION` is `Enforce` or `strict`
- WHEN the API server starts
- THEN it SHALL exit with an error that names `HYPERSHELL_REPOSITORY_VERIFICATION`
- AND it SHALL serve no request

#### Scenario: PLAT-DATA-44.04 -- No instance URL keeps the mode observe

- GIVEN `HYPERSHELL_REPOSITORY_VERIFICATION` is `enforce`, and `HYPERSHELL_INSTANCE_URL` is unset
- WHEN the API server starts
- THEN it SHALL start, and log one line that names `HYPERSHELL_INSTANCE_URL` and says that verification is disabled
- AND each `Repository` SHALL have `verification_mode` `observe`
- AND no enforcement start SHALL be stored
- AND a `CITrust` write with no `Verified` `Repository` SHALL succeed

#### Scenario: PLAT-DATA-44.05 -- Observe keeps the import of a pending registration

- GIVEN an instance in `observe`, and the `Pending` `Repository` R1 for `acme/app` with `default_branch` `main` and `import_path` `.hypershell`, created before verification existed
- WHEN user-x creates the `Pending` `Repository` R2 for `acme/app`
- THEN R1 SHALL have `import_source` `legacy`, `pending_expires_at` `null`, and `enforce_would_block` `[repository_not_verified]`
- AND R2 SHALL have `import_source` `none`, and an import write for R2 SHALL be refused with `FailedPrecondition` (`repository_not_verified`)
- AND the control plane SHALL keep importing the `.hypershell` subtree of `main` for R1 as before
- AND 30 days later R1 SHALL still be `Pending` with `import_source` `legacy`

#### Scenario: PLAT-DATA-44.06 -- Observe keeps the import of an unverified registration

- GIVEN an instance in `observe`, and the `Verified` `Repository` R1 that imported the `Gateway` `gw-a`
- WHEN the control plane reports a commit whose registration file no longer has the entry of R1
- THEN R1 SHALL be `Unverified` with `import_source` `legacy` and `enforce_would_block` `[repository_not_verified]`
- AND an import write for R1 SHALL be authorized
- AND on an instance in `enforce`, the same report SHALL give R1 `import_source` `none`

#### Scenario: PLAT-DATA-44.07 -- The grace period starts at the enforcement start

- GIVEN the `Pending` `Repository` R1, created 40 days ago, which is the import holder of its repository
- AND the instance ran in `observe` until it first started in `enforce` 3 days ago
- WHEN a caller gets R1
- THEN R1 SHALL have `pending_expires_at` 14 days after the enforcement start, and `import_source` `legacy`
- AND 12 days later R1 SHALL be `Expired` with `import_source` `none`, and the resources that it imported SHALL still exist
- AND the `Pending` `Repository` R2, created 1 day ago, SHALL have `pending_expires_at` 14 days after its `created_at` and `import_source` `none`

#### Scenario: PLAT-DATA-44.08 -- A grace import stops when the repository is not public

- GIVEN an instance in `enforce`, and the `Pending` `Repository` R1 in its grace import with `import_source` `legacy`
- WHEN the control plane reports `result` `NOT_PUBLIC` for R1
- THEN R1 SHALL have `verification_reason` `RepositoryNotPublic` and `import_source` `none`
- AND on an instance in `observe`, the same report SHALL leave `import_source` `legacy` and add `repository_not_public` to `enforce_would_block`

#### Scenario: PLAT-DATA-44.10 -- A later duplicate does not stop the holder's import

- GIVEN the `Repository` R1 for `acme/app` that is the import holder of its repository and imports the `PlatformServiceAccount` `ci-bot`, once as a `Verified` registration and once as a `Pending` registration with `import_source` `legacy`
- WHEN user-x, who is not an owner of R1, creates the `Pending` `Repository` R2 for `acme/app`, on an instance in `observe` and on an instance in `enforce`
- THEN R1 SHALL stay the import holder with the same `import_source` and `import_allowed`, and R2 SHALL have `import_source` `none`
- AND the import of R1 SHALL keep creating, changing, and pruning its `PlatformServiceAccount` declarations, and its `status` SHALL report no refusal for R2
- AND an import write for R2 SHALL be refused with `FailedPrecondition` (`repository_not_verified`)

#### Scenario: PLAT-DATA-44.09 -- Observe and enforce table test

- GIVEN the API server test suite
- WHEN it runs the table test of this requirement
- THEN each case SHALL run once in `observe` and once in `enforce`
- AND the import cases, the `CITrust` write cases, and the grace expiry cases SHALL each check the result of both modes
- AND the API server and the control plane test suites SHALL pass with none of the new settings set

---

### Requirement: PLAT-DATA-45 -- Registration Guidance

`hsctl` (`hsctl-repository-verification.spec.md`, CLI-RVER) and the web console
(`web-console/repository-registrations.spec.md`, WEB-REPO) SHALL guide a registration
that is not `Verified` to `Verified` with the same guidance. This requirement defines
that guidance, so that both clients show the same file content and the same links.
Each client SHALL build the guidance only from the REST representation of the
`Repository` (PLAT-DATA-10, PLAT-DATA-38) and the username of the signed-in user. The
API server adds no field for it. HyperShell never commits to a repository and never
opens a pull request (PLAT-DATA-38): the guidance lets a maintainer of the repository
do it.

**Guidance kind.** A client SHALL choose the guidance kind by the first row of this
table that holds:

| Step | Condition | Guidance kind |
| --- | --- | --- |
| 1 | `verification_state` is `Verified` | **Verified.** No file guidance. Show the owners, `verified_at`, and `verified_commit_sha`, and the links to the registration file of "View link" below. |
| 2 | `verification_state` is `Superseded` or `Expired` | **Closed.** No file guidance and no verification request. A `Superseded` registration lost to another registration of the repository that verified first. An `Expired` registration stayed `Pending` for 14 days; a new registration starts again. |
| 3 | `instance_url` is empty | **Disabled.** Verification is disabled on this instance (PLAT-DATA-44, "Verification disabled"). No file guidance and no verification request. |
| 4 | `verification_reason` is `RepositoryHostNotSupported`, `RepositoryNotPublic`, `RepositoryNotFound`, `RepositoryOwnerChanged`, or `RepositoryAlreadyVerified`, or it is `RepositoryUrlNotCanonical` and `forge_repository_id` is empty | **Repository problem.** No file guidance, because no file change can verify the registration. Show the next step of the table "Next steps" below. |
| 5 | The representation has no `challenge` | **Hidden.** Only the registrant and the owners see the file content (PLAT-DATA-41). Say so, and show no file content and no link. |
| 6 | `forge_full_name` or `forge_default_branch` is empty, or `forge_repository_id` is not one or more decimal digits (`0` to `9`), for example empty | **Not read yet.** HyperShell has not read the repository yet, so the file content cannot be complete. Offer the verification request, which makes the control plane read the repository (PLAT-DATA-43). |
| 7 | `verification_reason` is `InvalidRegistrationFile`, `RegistrationEntryMismatch`, or `NoValidOwner` | **Change the file.** The default branch has the file, and its content does not verify this registration. Show the entry, the view link, and the edit link below. |
| 8 | Any other case (`AwaitingProof`, `RegistrationFileMissing`, or a reason that the client does not know) | **Add the file.** Show the file content and the new-file link below. For `AwaitingProof`, no read has shown whether the file exists, so also show the entry, the view link, and the edit link for a repository that already has the file, for example for another HyperShell instance. |

**Next steps.** For the guidance kind Repository problem, a client SHALL give this next
step:

| `verification_reason` | Next step |
| --- | --- |
| `RepositoryHostNotSupported` | Only repositories on `github.com` can verify (PLAT-DATA-37). |
| `RepositoryNotPublic` | Only a public repository can verify (PLAT-DATA-37). Make the repository public, then request a verification. |
| `RepositoryNotFound` | The forge does not find the repository by its recorded ID. Delete this registration, and register the repository again. |
| `RepositoryUrlNotCanonical` | The repository was renamed or moved. Register it with its current URL: `https://github.com/<forge_full_name>` when `forge_full_name` is set. |
| `RepositoryOwnerChanged` | The repository moved to another owner. The new owner registers it again. |
| `RepositoryAlreadyVerified` | Another registration of the repository is `Verified`. This one cannot verify while that one exists. |

**Owners of the entry.** The `owners` of the entry SHALL be the `owners` of the
registration when it has owners; otherwise the `registrant` when it is not empty;
otherwise the username of the signed-in user (a registration created before
verification, `data-model.transitional.spec.md`, PLAT-DATT-01). When none of the three
exists, for example when the signed-in username is unknown, the entry has no owner, and
in place of steps 7 and 8 the guidance kind SHALL be **Hidden**, with no file content
and no link. The guidance SHALL say
that the users that the entry lists become the owners of the registration
(PLAT-DATA-38), and that the maintainers may change the list to 1 to 20 HyperShell
usernames before they commit it.

**File content.** The file content SHALL be these lines, in UTF-8, each one ended by a
line feed (U+000A), with no other character:

```yaml
apiVersion: hypershell.redhat.io/v1
kind: RepositoryRegistration
spec:
  registrations:
    - instance: "<instance_url>"
      repository_id: <forge_repository_id>
      challenge: "<challenge>"
      owners: ["<owner 1>", "<owner 2>"]
```

- `<forge_repository_id>` is the decimal digits of `forge_repository_id`. Step 6 makes
  sure that the client never writes any other character there.
- `<instance_url>`, `<challenge>`, and each owner are YAML double-quoted scalars. The
  client SHALL write `\` as `\\`, `"` as `\"`, and each character from U+0000 to
  U+001F, from U+007F to U+009F, U+2028, and U+2029 as `\u` followed by four uppercase
  hexadecimal digits. It SHALL write every other character as itself. Thus every value
  is a YAML string, as PLAT-DATA-39 requires, also a username such as `123` or `true`.
- The owners are a flow sequence in the order of "Owners of the entry", separated by
  a comma and one space.

The **entry** is the last four lines of the file content, from `    - instance:` to the
end. A maintainer puts it into `spec.registrations` of a file that exists.

**Commit message.** The commit message SHALL be
`Register with HyperShell instance <instance_url> (<challenge_id>)`. It becomes
content of the repository, so it is not localized, and both clients SHALL use it byte
for byte. When a user who cannot push to the default branch commits through the link,
GitHub proposes a pull request whose default title is this commit message, so the title
names `challenge_id` and the control plane's pull request search finds the pull request
(PLAT-DATA-38 `challenge_id`; `control-plane.spec.md`, CTRL-CORE-06, "Pull request
search").

**Encoding.** `Encode(v)` SHALL be the UTF-8 bytes of `v`, where each byte other than
an RFC 3986 unreserved character (`A` to `Z`, `a` to `z`, `0` to `9`, `-`, `.`, `_`,
`~`) is written as `%` and two uppercase hexadecimal digits. `Path(v)` SHALL be the
`/`-separated segments of `v`, each one written with `Encode`, joined with `/`.

**New-file link.** The new-file link SHALL be:

```text
https://github.com/<Path(forge_full_name)>/new/<Path(forge_default_branch)>?filename=<Encode(".hypershell/registration.yaml")>&value=<Encode(file content)>&message=<Encode(commit message)>
```

It opens the GitHub page that creates `.hypershell/registration.yaml` on the
forge-reported default branch with the file content and the commit message filled
in. A maintainer commits it. A user who cannot push to the repository can propose the
change instead: GitHub then opens a pull request from a fork, under that user's
identity, which verifies the registration only when it is merged.

**Edit link.** The edit link SHALL be
`https://github.com/<Path(forge_full_name)>/edit/<Path(forge_default_branch)>/.hypershell/registration.yaml`.
It opens the existing file on the forge-reported default branch. The client SHALL
show the entry with it, and SHALL say that the entry goes into `spec.registrations`,
that the entries for other HyperShell instances stay, and that an earlier entry for
this instance is replaced. For `InvalidRegistrationFile` it SHALL also say that the
whole file must be valid (PLAT-DATA-39), and show the file content as an example of a
valid file. For `NoValidOwner` it SHALL say that none of the listed owners can own the
registration, and that the list needs HyperShell usernames of people.

**View link.** The view link SHALL be
`https://github.com/<Path(forge_full_name)>/blob/<Path(forge_default_branch)>/.hypershell/registration.yaml`.
It shows the file on the forge-reported default branch. The client SHALL show it with
each edit link, so that a user can read the file before changing it. For the guidance
kind Verified, when `forge_full_name` is not empty and `verified_commit_sha` is 40
hexadecimal characters, the client SHALL show the view link at the verified commit,
`https://github.com/<Path(forge_full_name)>/blob/<Path(verified_commit_sha)>/.hypershell/registration.yaml`,
which shows the file that verified the registration and that lists its owners. When
`forge_default_branch` is also not empty, it SHALL show the edit link with it, and say
that the owners change in that file. The client SHALL show no view link for the
guidance kinds Add the file (other than for `AwaitingProof`, above), Repository problem,
Hidden, Not read yet, Disabled, and Closed: the file is missing, or the client cannot
build the link. The new-file link of Add the file stays the only link to create a
missing file.

**Pull request.** When `pull_request` is not `null`, the client SHALL show that pull
request `number` is open and adds the registration file, with a link to
`pull_request.url`, and SHALL show `title` and `author` as plain text. It SHALL say that
merging the pull request into the default branch verifies the registration at the next
check, and that the pull request alone does not. A browser client SHALL render `title`
and `author` as text nodes. A terminal client SHALL write each character of them that
is a Unicode control character (general category `Cc`) or a bidirectional formatting
character (U+061C, U+200E, U+200F, U+202A to U+202E, U+2066 to U+2069) as U+FFFD. When
`pull_request` is `null` or absent, the client SHALL show no pull request and no
placeholder for one.

**Last check.** For a registration that is not `Superseded` or `Expired` and has a
non-empty `instance_url`, the client SHALL show the last check with every guidance
kind:

- when `last_checked_at` is `null`, that HyperShell has not checked the repository yet;
- when `last_check_reason` is `Observed`, `last_checked_at` as the time of the last
  check;
- when `last_check_reason` is `ForgeUnavailable` or `ForgeCredentialRejected`,
  `last_checked_at`, that HyperShell could not read the repository at that check,
  `last_check_message`, that the state and the reason come from the last check that
  read the repository, and that HyperShell tries again at the next check (a
  verification request, the hourly drift re-check, or the end of a forge rate-limit
  backoff; `control-plane.spec.md`, CTRL-CORE-06). For `ForgeCredentialRejected` it
  SHALL also say that the forge rejected the HyperShell forge credential, and that a
  platform operator needs to replace it;
- for any other non-empty `last_check_reason`, `last_checked_at` and the raw value as
  text, with no claim that the check succeeded.

The client SHALL keep choosing the guidance kind from `verification_reason` (the table
"Guidance kind" above): a failed check does not change the guidance. It SHALL show
`last_check_message` as plain text, as the pull request title. A failed check is a
fault of the read, not a state of the registration: in the mode `observe` the client
SHALL NOT present it as a verification error, and in both modes it SHALL NOT present it
as a failure of the registration.

**Verification request.** For a `Pending` or `Unverified` registration with a
non-empty `instance_url`, the client SHALL offer the verification request of
PLAT-DATA-43 to the callers that PLAT-DATA-41 allows. It SHALL say that, without a
request, verification can take up to one hour after the file is committed, because the
control plane checks every registration at its hourly drift re-check
(`control-plane.spec.md`, CTRL-CORE-06). When the API server refuses a request with
`429 repository_verify_rate_limited`, the client SHALL say when the next request is
possible, in whole seconds from the `Retry-After` header. While a request is
unanswered (PLAT-DATA-38, `verification_request_answered_at`), the client SHALL say
that HyperShell has not answered it yet; once it is answered, the client SHALL show the
last check above, also when the answer is a failed check.

**Mode.** In the verification mode `observe` (PLAT-DATA-44), the guidance is advisory.
The client SHALL say that verification is not enforced on this instance, SHALL show
the values of `enforce_would_block` as what the mode `enforce` would block, and SHALL
NOT present a state, a reason, or the guidance as an error. In the mode `enforce`, the
client SHALL say what the state blocks: a registration that is not `Verified` imports
nothing except during its grace import (`import_allowed`), and the CI token broker
refuses its trusts and imported accounts. For a `Pending` registration it SHALL show
`pending_expires_at` when it is set.

**Golden cases.** The repository SHALL have one shared set of golden cases, in
`tests/fixtures/registration-guidance/golden.json`. Each case
holds a REST representation of a `Repository`, the username of the signed-in user, and
the expected guidance kind, file content, entry, new-file link, and edit link. The
`hsctl` tests and the web console tests SHALL check every case against their own
guidance builder. The API server tests SHALL parse the file content of each case as a
registration file (PLAT-DATA-39) and SHALL find an entry that matches the case's
`Repository`. The cases SHALL cover at least: one owner; two owners; owners from
`owners`, from `registrant`, and from the signed-in user; an owner that contains `"`,
`\`, and a non-ASCII character; an owner `123`; a default branch that contains `/`;
and each row of the table "Guidance kind".

#### Scenario: PLAT-DATA-45.01 -- A new registration gets the add-the-file guidance

- GIVEN the `Pending` `Repository` R1 with `verification_reason` `AwaitingProof`, `instance_url` `https://api.hyp0.infra.hypershell.app`, `forge_repository_id` `123456789`, `forge_full_name` `acme/app`, `forge_default_branch` `main`, `challenge_id` `hsreg-r1`, `registrant` `user-a`, empty `owners`, and the challenge `hsrc_abc` (shortened for the example)
- WHEN user-a reads R1 in `hsctl` or in the web console
- THEN the guidance kind SHALL be Add the file
- AND the file content SHALL be:

  ```yaml
  apiVersion: hypershell.redhat.io/v1
  kind: RepositoryRegistration
  spec:
    registrations:
      - instance: "https://api.hyp0.infra.hypershell.app"
        repository_id: 123456789
        challenge: "hsrc_abc"
        owners: ["user-a"]
  ```

- AND the new-file link SHALL be `https://github.com/acme/app/new/main?filename=.hypershell%2Fregistration.yaml&value=apiVersion%3A%20hypershell.redhat.io%2Fv1%0Akind%3A%20RepositoryRegistration%0Aspec%3A%0A%20%20registrations%3A%0A%20%20%20%20-%20instance%3A%20%22https%3A%2F%2Fapi.hyp0.infra.hypershell.app%22%0A%20%20%20%20%20%20repository_id%3A%20123456789%0A%20%20%20%20%20%20challenge%3A%20%22hsrc_abc%22%0A%20%20%20%20%20%20owners%3A%20%5B%22user-a%22%5D%0A&message=Register%20with%20HyperShell%20instance%20https%3A%2F%2Fapi.hyp0.infra.hypershell.app%20%28hsreg-r1%29`
- AND the entry and the edit link `https://github.com/acme/app/edit/main/.hypershell/registration.yaml` SHALL also be shown, for a repository that already has the file

#### Scenario: PLAT-DATA-45.02 -- A file with a wrong entry gets the change-the-file guidance

- GIVEN the `Unverified` `Repository` R1 with `verification_reason` `RegistrationEntryMismatch`, `owners` `[maint-1, maint-2]`, `forge_full_name` `acme/app`, and `forge_default_branch` `release/2.x`
- WHEN maint-1 reads R1
- THEN the guidance kind SHALL be Change the file
- AND the entry SHALL end with the line `      owners: ["maint-1", "maint-2"]`
- AND the edit link SHALL be `https://github.com/acme/app/edit/release/2.x/.hypershell/registration.yaml`
- AND the view link SHALL be `https://github.com/acme/app/blob/release/2.x/.hypershell/registration.yaml`
- AND no new-file link SHALL be shown

#### Scenario: PLAT-DATA-45.03 -- A caller who cannot see the challenge gets no file content

- GIVEN the `Pending` `Repository` R1 with `registrant` `user-a`
- WHEN a `platform:admin` who is not the `registrant` reads R1, and the representation has no `challenge` (PLAT-DATA-41)
- THEN the guidance kind SHALL be Hidden
- AND the client SHALL say that only the registrant and the owners see the file content
- AND it SHALL show the state and the reason, and no file content, no entry, and no link

#### Scenario: PLAT-DATA-45.04 -- A repository problem gets a next step and no file guidance

- GIVEN the `Pending` `Repository` R1 with `verification_reason` `RepositoryNotPublic`, and the `Unverified` `Repository` R2 with `verification_reason` `RepositoryOwnerChanged`
- WHEN the registrant of each one reads it
- THEN the guidance kind of each one SHALL be Repository problem
- AND R1 SHALL get the next step that only a public repository can verify, and R2 the next step that the new owner registers the repository again
- AND neither one SHALL show file content or a link

#### Scenario: PLAT-DATA-45.05 -- Observe shows the guidance as advisory

- GIVEN an instance in the verification mode `observe`, and the `Pending` `Repository` R1 with `verification_reason` `RegistrationFileMissing` and `enforce_would_block` `[repository_not_verified]`
- WHEN the registrant reads R1
- THEN the client SHALL say that verification is not enforced on this instance, and that the mode `enforce` would block `repository_not_verified`
- AND it SHALL show the add-the-file guidance
- AND no part of it SHALL be presented as an error

#### Scenario: PLAT-DATA-45.06 -- An open pull request is shown as plain text

- GIVEN the `Pending` `Repository` R1 whose `pull_request` has `number` `42`, `url` `https://github.com/acme/app/pull/42`, `title` `Add <b>file</b>` followed by the characters U+001B and U+202E, and `author` `octo-dev`
- WHEN the registrant reads R1
- THEN the client SHALL show that pull request 42 is open, with a link to `https://github.com/acme/app/pull/42`
- AND the web console SHALL show the title as the literal text `Add <b>file</b>` with no bold text
- AND `hsctl` SHALL write U+FFFD in place of U+001B and U+202E
- AND for the `Pending` `Repository` R2 with `pull_request` `null`, the client SHALL show no pull request

#### Scenario: PLAT-DATA-45.07 -- The golden file content verifies

- GIVEN the shared golden cases
- WHEN the API server tests parse the file content of each case as a registration file
- THEN each file SHALL be valid, and its entry SHALL match the case's `Repository`
- AND the `hsctl` tests and the web console tests SHALL produce the expected file content, entry, new-file link, and edit link of each case, byte for byte

#### Scenario: PLAT-DATA-45.08 -- A registration that HyperShell has not read yet

- GIVEN an instance in the verification mode `observe`, and the `Pending` `Repository` R1 with `verification_reason` `AwaitingProof` and no forge identity, because the forge was not available at create
- WHEN the registrant reads R1
- THEN the guidance kind SHALL be Not read yet
- AND the client SHALL offer the verification request, and SHALL show no file content and no link

#### Scenario: PLAT-DATA-45.09 -- A failed check is shown with the guidance of the last read

- GIVEN the `Pending` `Repository` R1 of PLAT-DATA-45.01, but with `verification_reason` `RegistrationFileMissing`, `last_checked_at` 20:54:02Z, `last_check_reason` `ForgeCredentialRejected`, and a `last_check_message`
- WHEN user-a reads R1 in `hsctl` or in the web console
- THEN the client SHALL show that HyperShell could not read the repository at the check of 20:54:02Z, the `last_check_message` as text, and that HyperShell tries again at the next check
- AND it SHALL say that the forge rejected the HyperShell forge credential and that a platform operator needs to replace it
- AND it SHALL say that the state and the reason come from the last check that read the repository
- AND the guidance kind SHALL still be Add the file, with the file content and the new-file link of PLAT-DATA-45.01
- AND for the `Pending` `Repository` R2 with `last_checked_at` `null`, the client SHALL say that HyperShell has not checked the repository yet

#### Scenario: PLAT-DATA-45.10 -- A verified registration links to the file that verified it

- GIVEN the `Verified` `Repository` R1 with `owners` `[maint-1]`, `forge_full_name` `acme/app`, `forge_default_branch` `main`, and `verified_commit_sha` C1
- WHEN maint-1 reads R1 in `hsctl` or in the web console
- THEN the guidance kind SHALL be Verified, with the owners and C1
- AND the view link SHALL be `https://github.com/acme/app/blob/<C1>/.hypershell/registration.yaml`
- AND the edit link SHALL be `https://github.com/acme/app/edit/main/.hypershell/registration.yaml`, with the text that the owners change in that file
- AND for the `Pending` `Repository` R2 with `verification_reason` `RegistrationFileMissing`, the client SHALL show the new-file link and no view link

---

### Requirement: PLAT-DATA-46 -- Repository Delete and Imported Resources

A delete of a `Repository` that PLAT-DATA-41 allows SHALL remove the registration and
every resource that it imported. A resource is imported by a `Repository` when its
`repository_id` ownership mark names that `Repository` (PLAT-DATA-11). The rule is the
same in every verification state and in both verification modes, and does not depend on
`import_allowed` or `import_source`: a registration that no longer imports still owns
the resources that it imported earlier (PLAT-DATA-38, PLAT-DATA-44, "A change of import
holder"). No other change of a registration removes them.

**Refusals.** Before it removes anything, the API server SHALL check these refusals.
When one of them applies, it SHALL return `409 Conflict` with the ext API `Error`
object, and SHALL change nothing:

| Refusal | Condition |
| --- | --- |
| Referenced by an `AgentRuntime` | A non-deleted `AgentRuntime` has a `repository_id` that names the `Repository` (PLAT-DATA-08), including an `AgentRuntime` that the `Repository` imported. |
| Sole gateway owner | An imported `PlatformServiceAccount` of the `Repository` is the only `gateway:owner` of one or more gateways (`platform-service-accounts.spec.md`, PLAT-PSA-13). |

The `reason` SHALL start with `repository_in_use:`, followed by one sentence for each
refusal that applies:

- for the `AgentRuntime` refusal, the sentence names each such `AgentRuntime` as
  `<name> (<id>)`, in ascending order of `name`, at most 10, followed by `and <n> more`
  when there are more;
- for the sole gateway owner refusal, the sentence names each such account by `name`,
  in ascending order, at most 10, each with the number of gateways that it solely owns.
  It SHALL name no gateway, so that the `reason` shows no gateway that the caller cannot
  access (PLAT-PSA-13).

A client SHALL be able to show the text after the prefix as the detail of the refusal.

An `AgentRuntime` is a refusal, not a removal, because its `repository_id` is both the
repository that a scanner reads (PLAT-DATA-09) and the ownership mark of the import
(PLAT-DATA-11). The API server cannot tell a scanner that a user created from one that
the import created, so a delete of the `Repository` SHALL NOT stop a running agent. The
user removes the `AgentRuntime` first: with its own delete, or by removing its
declaration from the repository so that the import prunes it (PLAT-DATA-11.02). An
imported account that is the only owner of a gateway is a refusal for the same reason
as in the import prune (PLAT-PSA-13): a gateway is never left without an owner.

**Removal.** After the checks pass, the API server SHALL remove each imported resource
with the delete of its Kind, so that the cleanup of that Kind runs as for every other
delete of it:

| Kind | Result |
| --- | --- |
| `CITrust` | Deleted. The CI token broker no longer matches it (PLAT-DATA-25), so a CI run that used it gets no token. |
| `PlatformServiceAccount` | Deleted under PLAT-PSA-13: its service-account client is disabled and deleted in Keycloak, every RoleBinding of its account user is removed, and its account ServiceAccount is deleted after the client is absent (PLAT-PSA-29). The account user record stays for audit. CI jobs that act as the account stop working. An account whose delete is still pending (PLAT-PSA-13 `202 Accepted`, status `deleting`) is not removed yet: the broker refuses it, and the `Repository` delete is incomplete (see "Incomplete delete"). |
| `Gateway` | Deleted with the Gateway delete, including its role bindings and its service-account cleanup. The control plane then removes the gateway from its cluster, with its sandboxes. |
| `SandboxTemplate`, `ProviderSpec`, `ProviderBinding`, `InferenceRoute`, `SecretSource` | Deleted with the delete of the Kind. |

The API server SHALL remove a resource before every resource that it references, and
SHALL delete the `Repository` record last. Each removal SHALL emit the delete event of
its Kind.

**Authority.** The removal is part of the `Repository` delete. The caller needs only the
right of PLAT-DATA-41 to delete the registration, and needs no right on the imported
resources (PLAT-DATA-10, "No rights from registration"). Thus the registrant of a
registration that never verified, who may delete it, also removes what it imported as
before verification (PLAT-DATA-44, "Import source").

**Incomplete delete.** When the removal of an imported resource fails after the checks,
for example because Keycloak or the gateway cleanup is not available, the API server
SHALL stop, SHALL keep the `Repository` and every imported resource that it has not
removed yet, and SHALL return `503 Service Unavailable` with the ext API `Error` object
whose `reason` starts with `repository_delete_incomplete:` and names the Kind and the
`name` of the resource that failed. It SHALL NOT report success for a partial removal.
A refusal of a Kind delete that appears only during the removal, because a resource
changed after the checks, SHALL stop the delete in the same way. A
`PlatformServiceAccount` whose delete is pending SHALL stop the delete in the same way,
with a `reason` that says that its removal is pending: the `Repository` stays, and keeps
the `deleting` account as an imported resource until PLAT-PSA-13 completes its removal.
A repeated delete SHALL check the refusals again and continue with the resources that
remain. It SHALL return `204 No Content` only when every imported resource is removed.
Until then the `Repository` exists and keeps its import (CTRL-CORE-06), so the import
can write again a resource that the incomplete delete removed; a repeated delete removes
it again.

**Import writes.** The API server SHALL serialize the delete of a `Repository` with the
import writes for it (`security/rbac-enforcement.spec.md`, SEC-RBAC-09): no import write
for the `Repository` SHALL commit while its delete runs, and an import write for a
deleted `Repository` SHALL be refused. Thus a completed delete leaves no resource whose
`repository_id` names the deleted `Repository`. A delete SHALL NOT wait long for another
delete of the same `Repository`, or for an import write for it, that is still running:
when it cannot start within a few seconds, it SHALL return `503 Service Unavailable` with
a `reason` that starts with `repository_delete_incomplete:` and says that the
registration is busy, and SHALL change nothing. A repeated delete starts again.
An `AgentRuntime` create or update whose `repository_id` names a `Repository` that a delete
is changing SHALL NOT wait for that delete either: it SHALL return
`503 Service Unavailable` at once, change nothing, and can be repeated; after the delete
completes, the write is refused because the `Repository` no longer exists (PLAT-DATA-08).

**Other effects.** The delete SHALL NOT change a resource that the `Repository` did not
import. A `CITrust` that the import did not write and whose `registered_repository_id`
names the deleted `Repository` keeps that ID; it reads with `enforce_would_block`
`[repository_not_registered]`, and in the mode `enforce` the broker refuses it
(PLAT-DATA-42). When the deleted registration was the import holder of its repository,
another registration of that repository can become the import holder (PLAT-DATA-44), and
its import writes for the names that the deleted registration owned are no longer
refused.

**What a delete removes.** The REST response of `GET /api/hypershell/ext/repositories/{id}`
SHALL carry the read-only object `imported_resources`, which the API server computes at
read time, so that a client can state what a delete removes, or why the API server would
refuse it, before the user confirms it. Every other response, and the gRPC
representation, SHALL omit it. The API server SHALL compute it with bounded reads: the
counts, and at most the listed number of names of each list. When that computation
fails, the API server SHALL log the failure and SHALL return the registration without
`imported_resources` instead of failing the read; a client SHALL then treat the impact
as unknown.

**Visibility of what a delete removes.** The response SHALL carry `imported_resources`
only when the API server would allow the caller to delete the registration (the Delete
row of PLAT-DATA-41): an owner of the registration, a `platform:admin`, or the
`registrant` of a registration that has no owners. For every other caller, including a
`registrant` who is not an owner of a registration that has owners, it SHALL omit the
field, as it omits `challenge`. The field names gateways, platform service accounts, and
agent runtimes that the declarations of the repository created. A caller who may delete
the registration removes those resources with it, so that caller can see what the delete
removes. Every other caller gets no name from it, because the access rules of those
Kinds do not show those names to that caller (PLAT-PSA-06, PLAT-PSA-19).

| Field | Type | Value |
| --- | --- | --- |
| `total` | integer | The number of non-deleted resources that a delete of the `Repository` removes: the resources of the importable Kinds other than `AgentRuntime` whose `repository_id` names the `Repository` |
| `counts` | object | That number for each Kind, with the Kind name as the key. A Kind with no such resource is absent. |
| `gateways` | array of strings | The `name` of each such `Gateway`, in ascending order, at most 10 |
| `platform_service_accounts` | array of strings | The `name` of each such `PlatformServiceAccount`, in ascending order, at most 10 |
| `sources` | array of objects | One object for each name in `gateways` and in `platform_service_accounts`, in the same order, `gateways` first, at most 20. Each object has the `kind` (`Gateway` or `PlatformServiceAccount`), the `name`, and the `source_path` and `source_commit_sha` of that resource (PLAT-DATA-11, "Source path"), so that a client can link each listed resource to its declaration (PLAT-DATA-11, "Source links"). |
| `registered_ci_trusts` | integer | The number of non-deleted `CITrust` resources that the `Repository` did not import and whose `registered_repository_id` names the `Repository` (see "Other effects") |
| `delete_refusal` | string | Present only when a refusal of "Refusals" applies at read time. The text that the `reason` of that `409` would carry after the `repository_in_use:` prefix, with the same sentences, names, order, and limits. Absent when no refusal applies. |

`delete_refusal` comes from the read, and the state can change before the delete. The
delete SHALL check the refusals again, and a client SHALL handle the `409` of the delete
even when the read had no `delete_refusal`.

#### Scenario: PLAT-DATA-46.01 -- A delete removes the imported resources

- GIVEN an instance in the verification mode `enforce`, and the `Verified` `Repository` R1 with `owners` `[maint-1]`, which imported the `PlatformServiceAccount` `fullsend-hosted`, the `CITrust` `ci-main`, and the `SandboxTemplate` `st-1`, and no `AgentRuntime` names R1
- AND `fullsend-hosted` is not the only owner of any gateway
- WHEN maint-1 deletes R1
- THEN the API server SHALL return `204 No Content`
- AND `ci-main` and `st-1` SHALL be deleted, and `fullsend-hosted` SHALL be deleted under PLAT-PSA-13, with its service-account client and its account ServiceAccount
- AND a CI token exchange that used `ci-main` or `fullsend-hosted` SHALL be refused
- AND no resource SHALL have a `repository_id` that names R1

#### Scenario: PLAT-DATA-46.02 -- An AgentRuntime reference refuses the delete and changes nothing

- GIVEN the `Repository` R1, which imported the `SandboxTemplate` `st-1`, and the `AgentRuntime` `reviewer` with the ID `ar-1` whose `repository_id` names R1
- WHEN an owner of R1 deletes R1
- THEN the API server SHALL return `409 Conflict` whose `reason` starts with `repository_in_use:` and contains `reviewer (ar-1)`
- AND R1 and `st-1` SHALL be unchanged

#### Scenario: PLAT-DATA-46.03 -- A sole gateway owner refuses the delete

- GIVEN the `Repository` R1, which imported the `PlatformServiceAccount` `fullsend-hosted`, and `fullsend-hosted` is the only owner of the gateway `fs-123`
- WHEN a `platform:admin` deletes R1
- THEN the API server SHALL return `409 Conflict` whose `reason` starts with `repository_in_use:` and names `fullsend-hosted` with 1 gateway
- AND the `reason` SHALL NOT contain `fs-123` or its ID
- AND R1 and `fullsend-hosted` SHALL be unchanged

#### Scenario: PLAT-DATA-46.04 -- An unavailable cleanup stops the delete, and a retry finishes it

- GIVEN the `Repository` R1, which imported the `CITrust` `ci-main` and the `PlatformServiceAccount` `fullsend-hosted`, and the Keycloak administrator API is not available
- WHEN an owner of R1 deletes R1, and the delete of `fullsend-hosted` stays pending with status `deleting`
- THEN the API server SHALL return `503 Service Unavailable` whose `reason` starts with `repository_delete_incomplete:` and names `PlatformServiceAccount` `fullsend-hosted`
- AND R1 SHALL still exist and own every imported resource that was not removed, including `fullsend-hosted` while it is `deleting`
- AND a CI token exchange that uses `fullsend-hosted` SHALL be refused
- AND when Keycloak is available again and the removal of `fullsend-hosted` is complete, a repeated delete of R1 SHALL return `204 No Content` and remove the rest

#### Scenario: PLAT-DATA-46.05 -- The registrant withdraws a pending registration with no imported resources

- GIVEN the `Pending` `Repository` R1 with `registrant` `user-a`, no `owners`, and no imported resource
- WHEN user-a reads R1, and then deletes it
- THEN the read SHALL carry `imported_resources` with `total` `0`, empty `counts`, `gateways`, `platform_service_accounts`, and `sources`, and `registered_ci_trusts` `0`
- AND the delete SHALL return `204 No Content`

#### Scenario: PLAT-DATA-46.06 -- A read states what a delete removes

- GIVEN the `Verified` `Repository` R1, which imported the `Gateway` `gw-a`, the `CITrust` `ci-main`, and the `PlatformServiceAccount` `fullsend-hosted`, and the `CITrust` `ci-other`, created over REST, whose `registered_repository_id` names R1
- WHEN an owner of R1 reads R1 by its ID
- THEN `imported_resources` SHALL have `total` `3`, `counts` `{"CITrust": 1, "Gateway": 1, "PlatformServiceAccount": 1}`, `gateways` `["gw-a"]`, `platform_service_accounts` `["fullsend-hosted"]`, and `registered_ci_trusts` `1`
- AND `sources` SHALL have two objects: `gw-a` of kind `Gateway`, then `fullsend-hosted` of kind `PlatformServiceAccount`, each with its `source_path` and `source_commit_sha`
- AND the list response that contains R1 SHALL NOT carry `imported_resources`
- AND after R1 is deleted, `ci-other` SHALL still exist and SHALL read with `enforce_would_block` `[repository_not_registered]`

#### Scenario: PLAT-DATA-46.07 -- Only a caller who may delete sees what a delete removes

- GIVEN the `Verified` `Repository` R1 with `registrant` `user-a` and `owners` `[maint-1]`, which imported the `Gateway` `gw-a` and the `PlatformServiceAccount` `fullsend-hosted`
- WHEN maint-1, a `platform:admin` who is not an owner, user-a, and user-b (a `gateway:creator` who is neither the registrant nor an owner) each get R1 by its ID
- THEN the responses to maint-1 and to the `platform:admin` SHALL carry `imported_resources`
- AND the response to user-a SHALL be `200` with no `imported_resources`, and SHALL NOT contain `gw-a` or `fullsend-hosted` in any field
- AND the response to user-b SHALL be the `404` of a hidden registration (PLAT-DATA-41, "Visible registrations"), and SHALL NOT contain `gw-a` or `fullsend-hosted` in any field
- AND for the `Pending` `Repository` R2 with `registrant` `user-a` and no `owners`, the response to user-a SHALL carry `imported_resources`, and the response to user-b SHALL be `404`

#### Scenario: PLAT-DATA-46.08 -- A read states that a delete would be refused

- GIVEN the `Repository` R1, which imported the `SandboxTemplate` `st-1`, and the `AgentRuntime` `reviewer` with the ID `ar-1` whose `repository_id` names R1
- WHEN an owner of R1 gets R1 by its ID
- THEN `imported_resources` SHALL have `total` `1` and a `delete_refusal` that contains `reviewer (ar-1)`, equal to the text after the prefix of the `reason` of the `409` that a delete of R1 returns
- AND after `reviewer` is deleted, a read of R1 SHALL carry no `delete_refusal`

#### Scenario: PLAT-DATA-46.09 -- A delete while another delete runs is busy

- GIVEN the `Repository` R1, whose delete by its owner is still removing imported resources
- WHEN the owner deletes R1 again, and the first delete does not end within a few seconds
- THEN the API server SHALL return `503 Service Unavailable` with a `reason` that starts with `repository_delete_incomplete:` and says that the registration is busy
- AND the second delete SHALL change nothing

#### Scenario: PLAT-DATA-46.10 -- A failed impact read omits the field

- GIVEN the `Repository` R1, and the computation of `imported_resources` fails
- WHEN an owner of R1 gets R1 by its ID
- THEN the API server SHALL return `200 OK` with R1 and without `imported_resources`, and SHALL log the failure

#### Scenario: PLAT-DATA-46.11 -- An AgentRuntime write during a delete does not wait

- GIVEN the `Repository` R1, whose delete by its owner is still running
- WHEN a user creates an `AgentRuntime` whose `repository_id` names R1
- THEN the API server SHALL return `503 Service Unavailable` at once and SHALL create nothing
- AND after the delete completes, the same create SHALL be refused because R1 does not exist

---

### Requirement: PLAT-DATA-11 -- Declarative `.hypershell` Import

The declarative import SHALL be performed by a single component, the
`RepositoryReconciler`, which reconciles the `Repository` Kind. It SHALL enumerate
the registered `Repository` records whose `import_allowed` is `true` (PLAT-DATA-38),
read the content that the `import_source` of each selects (PLAT-DATA-10 and
PLAT-DATA-44, "Import source"), and render the
declarative HyperShell resources it finds into the API. It SHALL import nothing from
a `Repository` whose `import_allowed` is `false`. This is the system's one git-to-API sync component - the same component named
the declarative `.hypershell` import reconciler in
[`control-plane.spec.md`](./control-plane.spec.md) and the `RepositoryReconciler`
in [`openshell-gateway.spec.md`](./openshell-gateway.spec.md); there is no separate
"PlatformReconciler" or second GitOps sync engine. It does not exist in the code
yet; it is desired state to be built. The `.hypershell` directory SHALL be a
Kustomize root: the `RepositoryReconciler` SHALL build the kustomization and
reconcile the rendered resources into the API.

The Kinds the `RepositoryReconciler` imports are defined here canonically as the
**importable Kinds**, exactly nine: `AgentRuntime`, `SandboxTemplate`, `ProviderSpec`,
`ProviderBinding`, `InferenceRoute`, `SecretSource`, `Gateway`, `CITrust`, and
`PlatformServiceAccount`.
These are the declarable HyperShell Kinds a `.hypershell` root MAY contain. Except
for `PlatformServiceAccount`, which only the import writes (PLAT-PSA-26), they are
a SUBSET of the Kinds `hsctl apply` accepts: `hsctl apply` also accepts
platform-admin Kinds (for example `ManagedCluster`, `Role`, and `RoleBinding`) that
are NOT importable through a `Repository`. `Repository` itself is also explicitly
EXCLUDED from the importable set: the `RepositoryReconciler` reconciles the
`Repository` Kind but SHALL NEVER upsert `Repository` resources discovered in an
import, so that importing one repository cannot register further repositories and
trigger recursive or transitive imports (infinite recursion). This canonical list is
referenced - not re-enumerated - by [`control-plane.spec.md`](./control-plane.spec.md)
("Declarative `.hypershell` Import Reconciliation") and
[`openshell-gateway.spec.md`](./openshell-gateway.spec.md) ("Relationship to the
RepositoryReconciler") so the importable set never drifts across specs.

`CITrust` is importable so a repository can declare its own keyless CI federation
alongside the `Gateway` it runs on (PLAT-DATA-25, [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md)
PLAT-CITR-10). `CIProvider` is NOT importable: it is a platform-wide registration of a
CI OIDC issuer authored by `ci-federation:admin` over HTTP (PLAT-DATA-24, SEC-RBAC-21),
not a per-repository declaration, so a `.hypershell` root MAY reference a `CIProvider`
by name from a `CITrust` or a federated credential but SHALL NOT declare one.

`PlatformServiceAccount` is importable so a repository can declare its own CI identity:
an account with no client secret whose federated credentials trust only that same
repository, owned by the users that its manifest lists in `spec.owners`
([`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md)
PLAT-PSA-24, PLAT-PSA-26, and PLAT-PSA-27, `security/rbac-enforcement.spec.md`
SEC-RBAC-38). The import is the only writer of federated credentials: no REST, gRPC
user, or `hsctl apply` write can set them. Unlike
the other importable Kinds it is a `/v1` resource, not an ext resource; the import
writes it through its own gRPC write path, and the API server provisions it as for a
REST create.

The `RepositoryReconciler` upserts these resources into the API only; it does NOT
provision them cluster-side. Each imported Kind is subsequently reconciled into the
cluster by ITS OWN per-Kind reconciler (for example, the `AgentRuntimeReconciler`
reconciles an imported `AgentRuntime` into cluster scheduling and gateway-side
objects, and the `GatewayReconciler` reconciles an imported `Gateway` into
Kubernetes). This division of labor is the established control-plane pattern.

The `RepositoryReconciler` SHALL be hosted by the **control plane**, the reconciler
of the system, NOT by the API server. It SHALL be driven event-first off the
`WatchRepositories` stream (so a created or changed `Repository` imports in real
time) with a slow HOURLY periodic drift re-check for upstream changes that produce no
`Repository` event, and SHALL make the upstream read CONDITIONAL (`If-None-Match`/ETag
or branch head commit SHA compare) so an unchanged subtree costs no heavy git-tree or
file reads; the cadence and conditional-fetch contract are defined canonically in
[`control-plane.spec.md`](./control-plane.spec.md) ("Declarative `.hypershell` Import
Reconciliation"). It SHALL perform the read and render entirely in-process and
in-memory: no git clone, no working directory, no persistent disk or PVC, no external
`git` / `kustomize` / `hsctl` binary, and no Kubernetes `Job`. For each `Repository`
the control plane SHALL:

1. Resolve the credential used to read the `Repository` subtree. Only a public
   repository can verify (PLAT-DATA-37), so the import needs no credential to
   read a repository that can verify. A credential only raises the anonymous forge
   rate limit: the platform GitHub credential (`cfg.GitHubTokenFile`) is the
   DEFAULT, and when the `Repository` declares a `secret_source_id`, that
   per-`Repository` credential takes precedence. Neither one makes a private
   repository verifiable; only the legacy import (PLAT-DATA-44) still reads a private
   repository with its credential, as before verification. The
   control plane reads the `secret_source_id` value from the configured secret store
   through its read-only secret-store client (`pkg/secretstore`). This is the same read-only
   store access the control plane uses to place `AgentRuntime` secrets; it does NOT
   create an `ExternalSecret` and does NOT depend on External Secrets Operator.
   When the `Repository` declares NO `secret_source_id` AND no platform credential
   is configured, the resolver yields an empty token and the import reads the
   subtree ANONYMOUSLY: the GitHub fetcher SHALL omit the `Authorization` header
   when the token is empty. Anonymous read works for a PUBLIC repository. The
   resolver already implements this: it returns the (possibly empty) platform token
   when `secret_source_id` is empty, and the fetcher sends no `Authorization` header
   for an empty token.
2. Read ONLY the subtree that the `import_source` selects (PLAT-DATA-44, "Import
   source"): for `verified_commit`, the `.hypershell` root of the forge-reported
   default branch at a verified commit (PLAT-DATA-10, "Import source"); for `legacy`,
   the `import_path` subtree at `default_branch`. It reads through the GitHub API,
   authenticating
   with the credential resolved in step 1 - the per-`Repository` `secret_source_id`
   credential when one is configured, otherwise the default platform GitHub
   credential, or none. The
   import SHALL fetch only that subtree, NOT the whole repository, and SHALL NOT
   perform a git clone or checkout and SHALL NOT create any on-disk working copy.
   A `PlatformServiceAccount` in that subtree is imported only when the subtree is
   the `.hypershell` root of the forge-reported default branch (PLAT-DATA-10,
   "Import source"; PLAT-PSA-27, refusal 7).
3. Render the fetched Kustomize root IN MEMORY through the shared kustomize
   library: the exported `Build` of the `pkg/kustomize` package that lives in
   `components/cli` and is consumed by exactly two callers, `hsctl` and the control
   plane's `RepositoryReconciler`. The render
   SHALL use an in-memory filesystem built from the fetched subtree. The import SHALL
   NOT invoke an external `kustomize` or `hsctl` binary and SHALL NOT embed a second,
   divergent Kustomize implementation. When the read of step 2 or the render of step 3
   fails for a `Repository` whose `import_allowed` is `true`, the pass imports and
   prunes nothing, and the import writes the failure to the `Repository` `status`
   (`platform-service-accounts.spec.md`, PLAT-PSA-27, "Import errors", "Content line").
4. Reconcile (create / update / prune) the rendered ext resources and
   PlatformServiceAccounts into the API over the generated gRPC write path, marking each written resource with its
   owning `Repository` (`repository_id`). For an imported `Gateway`, the writer SHALL
   map the rendered spec's `placement` (a capability-label `selector` list) into the CREATE request `placement` field so a declarative
   late-bound Gateway (placement, no `cluster_id`) satisfies the exactly-one-of create
   contract in "Requirement: Gateway Placement and Late Binding"; the pinned
   (`cluster_id`) path is unchanged. The placement-mapping contract is defined
   canonically in [`control-plane.spec.md`](./control-plane.spec.md) ("Requirement:
   Import Writer Maps Gateway Placement"). An imported `Gateway` is a NON-privileged
   write: the writer SHALL send ONLY `name` + placement and SHALL NOT send any
   platform-managed field, and a manifest that declares one SHALL fail that Gateway's
   import, per "Requirement: Gateway Field Ownership and Write Policy" (PLAT-DATA-23)
   and [`control-plane.spec.md`](./control-plane.spec.md) ("Requirement: Import Omits
   Platform-Managed Gateway Fields"). The import writer SHALL NOT set
   `dedicated_route` either: an import may not request the dedicated-route
   entitlement, and an Import-kind create that sets it is rejected by the service
   funnel with 403 (see "Requirement: Gateway Dedicated Route Request Field",
   PLAT-DATA-26).

**Foreign-key references in an imported manifest SHALL be resolved BY NAME.** A
`.hypershell` manifest declares cross-resource references by the referent's `name`,
not by a server-assigned id the author cannot know (for example an `AgentRuntime`'s
`gateway_id` and `sandbox_template_id`, or a `CITrust`'s `ci_provider_id` and
`gateway_id`). The import writer SHALL resolve each such reference to the referent's
id through the same find-by-name path the extension API exposes (the `name` column and
defensive lookup added for ext kinds in #871/#873), and SHALL fail that resource's
import when a named referent does not resolve. For a `CITrust` the writer SHALL resolve
`ci_provider_id` to the `CIProvider` whose `name` matches and `gateway_id` to the
`Gateway` whose `name` matches - the `Gateway` the same `Repository` imports from the
same `.hypershell` root. `metadata.description` carried by an imported manifest (as
`gateway.yaml`, `repository.yaml`, and `ci-trust.yaml` all carry one) SHALL be accepted
and persisted, exactly as for the other importable Kinds, and SHALL NOT fail the import.

The control plane holds per-cluster in-cluster credentials, read-only secret-store
access, and the platform GitHub credential the import uses; the API server
holds no read access to the secret store and reads no repository content. The API
server reads only the public repository metadata of PLAT-DATA-37 when it accepts a
`Repository`. Hosting the
import in the control plane therefore places it where the credential read and
repository access already exist, and removes the in-process-secret-resolution
blocker that would otherwise fall on the API server.

The API server's only secret role in this flow is the secret-submission endpoint
defined in "Requirement: Secret Submission and Storage" below: it stores a
submitted secret value in the secret manager and the reference to it
(a `SecretSource` record) in the database. The API server SHALL NOT resolve a
secret value in-process and SHALL NOT clone a git repository.

**Control-plane write exception (bounded).** The control plane is otherwise the
reader of desired state and never authors API desired state: it writes back only
derived resource `status` and provisions gateway-side objects through the gateway
gRPC API. The `RepositoryReconciler` is the SINGLE, clearly-bounded
control-plane path that writes HyperShell API desired-state resources. That
exception is scoped precisely: the `RepositoryReconciler` SHALL write ONLY ext
resources and PlatformServiceAccounts that are owned by the originating `Repository`, SHALL perform only
create / update / prune on those Repository-owned resources over the generated gRPC
write path, SHALL mark each written resource with its owning `Repository` so
ownership is explicit, and SHALL be idempotent against unchanged repository state.
Its one other write is the derived `status` of the `Repository` it reconciles
(PLAT-PSA-27, "Status format"), through the status-only `UpdateRepository` of
SEC-RBAC-38 ("Repository status write"). That write changes no field the registrant
sets, and the import SHALL NOT otherwise create, update, or delete a `Repository`.
On create the server SHALL set `repository_id` from the reconciled `Repository` and
SHALL ignore any client-supplied `repository_id`, so ownership cannot be forged.
These gRPC writes SHALL be authorized as the control-plane identity and
`Repository`-scoped (see
[`security/rbac-enforcement.spec.md`](../../security/rbac-enforcement.spec.md),
"Requirement: gRPC Authorization"); they are not an open bootstrap-service-account
bypass. Outside this bounded path the control plane SHALL NOT write API
desired-state resources. This resolves what would otherwise contradict the "control
plane is a reader of desired state" principle: the principle holds everywhere except
this one named, ownership-scoped reconciler.

Imported resources SHALL be owned by the originating `Repository`. Every one of the
nine importable Kinds - `AgentRuntime`, `SandboxTemplate`, `ProviderSpec`,
`ProviderBinding`, `InferenceRoute`, `SecretSource`, `Gateway`, `CITrust`, and
`PlatformServiceAccount` - SHALL carry a
nullable, read-only `repository_id` ownership mark for this purpose: it is NULL for a
resource created directly through the REST API or `hsctl apply`, and set server-side to
the originating `Repository` for an imported resource, so prune can be scoped to the
owning `Repository`. The import
process SHALL reconcile, not create-and-skip: a resource added to `.hypershell`
is created, a changed resource is updated, and a resource removed from
`.hypershell` is pruned. Re-running the import against unchanged repository state
SHALL be idempotent. The pruning of imported resources SHALL be scoped to the
owning `Repository`, so one Repository's import SHALL NOT delete resources owned
by another Repository or created directly through the REST API or `hsctl apply`.
The import does not remove the resources of a deleted `Repository`: the API server
removes them as part of the `Repository` delete (PLAT-DATA-46).

**Source commit.** Every importable Kind (`AgentRuntime`, `SandboxTemplate`,
`ProviderSpec`, `ProviderBinding`, `InferenceRoute`, `SecretSource`, `Gateway`,
`CITrust`, and `PlatformServiceAccount`) SHALL carry a nullable, read-only
`source_commit_sha` in its stored row and in its REST (OpenAPI) and gRPC (proto)
representations, also where this spec gives no field table for the Kind: the 40-hex commit from which
the import last created or changed the resource. It is empty for a resource created
directly through the REST API or `hsctl apply`, and for an imported resource that no
import has written since the field was added. The import SHALL send the commit that it
read in the gRPC metadata `x-hypershell-import-commit-sha` of each import create and
update: for the `import_source` `verified_commit`, the verified commit of
[`control-plane.spec.md`](./control-plane.spec.md) (CTRL-CORE-06, step 2); for
`legacy`, the head commit of `default_branch` that the import read. The API server SHALL
set `source_commit_sha` only from that metadata, and SHALL ignore a client value of
the field in a request body. For a `Repository` whose `import_source` is
`verified_commit`, the API server SHALL refuse an import create or update whose
metadata is absent or is not the `verified_commit_sha` of the `Repository`, with
`FailedPrecondition` whose message starts with `repository_commit_not_verified`, and
SHALL change nothing (`security/rbac-enforcement.spec.md`, SEC-RBAC-09). Thus no
resource is written from a commit that no report verified, and a proof removed at a
commit blocks the import of that commit. For `legacy`, the API server SHALL accept an
import write with no metadata and store an empty `source_commit_sha`. A metadata value
that is not 40 hexadecimal characters SHALL get `InvalidArgument`. A delete needs no
metadata. The import SHALL NOT rewrite a resource whose rendered content did not
change only to change its `source_commit_sha`, so a new commit that changes nothing
in a resource makes no write for it.

**Source path.** Every importable Kind SHALL carry a nullable, read-only `source_path`
next to `source_commit_sha`, in its stored row and in its REST (OpenAPI) and gRPC
(proto) representations, also where this spec gives no field table for the Kind: the
path, relative to the repository root, of the file that declared the resource at
`source_commit_sha`. It is empty for a resource created directly through the REST API
or `hsctl apply`, for an imported resource whose declaration is not a file of the
repository (see below), and for an imported resource that no import has written since
the field was added. The import SHALL compute it as follows:

1. The in-memory render of step 3 SHALL enable the kustomize origin annotations (the
   kustomize `buildMetadata: [originAnnotations]` option), so that kustomize annotates
   each rendered object with `config.kubernetes.io/origin`. The shared `pkg/kustomize`
   `Build` SHALL take this as an option that is off by default, so that `hsctl` renders
   as before. The option SHALL NOT change a file that the import read.
2. When the origin annotation of an object has a `path` and no `repo`, and that `path`
   names a file of the fetched subtree, the object came from that file. Its source
   path SHALL be the subtree root that the import read (`.hypershell` for the
   `import_source` `verified_commit`, and `import_path` for `legacy`; PLAT-DATA-44,
   "Import source") joined with that `path`, then normalized: `/` as the only
   separator, no leading `/`, and no empty, `.`, or `..` segment. When the normalized
   path is not inside the subtree root, the source path SHALL be empty.
3. When the annotation has a `repo` (a remote base), has no `path` (for example an
   object that a generator made), has a `path` that names no file of the fetched
   subtree (for example an object from a plain remote file URL, for which kustomize
   sets the URL as the `path` and no `repo`), or is absent, the object has no file in
   the repository, and its source path SHALL be empty.
4. The import SHALL remove the annotation `config.kubernetes.io/origin` from each object
   before it compares the object with the stored resource and before it writes it. The
   annotation SHALL NOT reach the API, and the comparison of rendered content SHALL be
   the same as without the option.

The import SHALL send the source path in the `source_path` field of each import create
and update. The API server SHALL store `source_path` only from an import write
(`security/rbac-enforcement.spec.md`, SEC-RBAC-09), and SHALL ignore a client value of
the field in a REST create or `PATCH` and in a gRPC write that is not an import write.
An import write whose `source_path` is longer than 1024 bytes, starts with `/`, contains
`\`, a character from U+0000 to U+001F, or U+007F, or has an empty, `.`, or `..`
segment SHALL get `InvalidArgument` and SHALL change nothing. The import SHALL update a
resource whose computed source path differs from its stored `source_path`, also when
its rendered content did not change, because the file to change has moved; that update
carries the commit metadata as every import update does. An `InferenceRoute` is the
exception: it is immutable and has no update, so its create carries the source path and
the import SHALL NOT delete and create a live route only to change it; a route whose
tuple is unchanged keeps the source path of its create, and its source links fall back
to the import root when that path is empty. A change of `source_path` or
`source_commit_sha` alone SHALL NOT advance the `generation` of a Kind that has one.

**Source links.** A client that points a user at the declaration of an imported
resource (the web console, `web-console/architecture.spec.md` WEB-UIEX-10, and `hsctl`,
`hsctl-extension-commands.spec.md` CLI-EXT-07) SHALL build its links with this rule,
only from the `Repository` representation (PLAT-DATA-10) and the `source_path` and
`source_commit_sha` of the resource. It SHALL take no host, path, or ref from any other
value. It SHALL build a link only when the caller can read the `Repository`
(PLAT-DATA-41): when the read of the `Repository` returns `403` or `404`, the client
SHALL show no link and no field of the `Repository`. `Encode` and `Path` are those of
PLAT-DATA-45 ("Encoding").

- **Repository base.** `<repo>` is `forge_full_name` when it is set, and otherwise the
  repository path of the normalized `url` (PLAT-DATA-10, "Normalized URL"). `<repo>`
  SHALL have exactly two segments, each one as PLAT-DATA-40 requires of
  `forge_full_name`. For `provider` `github`, the base is
  `https://github.com/<Path(repo)>`, and the host of `url` SHALL be `github.com`
  (PLAT-DATA-37, "Accepted host"). For `provider` `forgejo`, the base is
  `https://<host of url>/<Path(repo)>`, where `url` SHALL be an `https` URL. The
  `Repository` provider set has only `github` today (this requirement, PLAT-DATA-10);
  the `forgejo` forms apply when that set includes `forgejo`. For any other provider,
  or when these conditions do not hold, the client SHALL build no link.
- **Ref.** The view ref is `source_commit_sha` when it is 40 hexadecimal characters, and
  otherwise `forge_default_branch`. The edit branch is `forge_default_branch`.
- **Import root.** `import_path` when `import_source` is `legacy`, and otherwise
  `.hypershell`, without a leading or trailing `/`; `.hypershell` when the result is
  empty. This is the subtree that the import reads (CTRL-CORE-06), so the control
  plane, the web console, and `hsctl` name the same import root.
- **Segments.** A link SHALL NOT be built from a `source_path`, an import root, or a
  branch that has an empty, `.`, or `..` segment or contains `\`, so that a link never
  leaves the repository path on the host.

| Link | When | `github` | `forgejo` |
| --- | --- | --- | --- |
| View the file | `source_path` is not empty and a view ref exists | `<base>/blob/<Path(view ref)>/<Path(source_path)>` | `<base>/src/commit/<Path(sha)>/<Path(source_path)>` for a commit, `<base>/src/branch/<Path(branch)>/<Path(source_path)>` for a branch |
| Edit the file | `source_path` is not empty and `forge_default_branch` is not empty | `<base>/edit/<Path(forge_default_branch)>/<Path(source_path)>` | `<base>/_edit/<Path(forge_default_branch)>/<Path(source_path)>` |
| View the import root | `source_path` is empty and a view ref exists | `<base>/tree/<Path(view ref)>/<Path(import root)>` | `<base>/src/commit/<Path(sha)>/<Path(import root)>` for a commit, `<base>/src/branch/<Path(branch)>/<Path(import root)>` for a branch |

The view link at `source_commit_sha` shows the exact content that HyperShell imported.
The edit link opens the file on the default branch, where a change goes; the next import
of a commit with the change updates the resource (CTRL-CORE-06). When no row applies,
the client SHALL build no link.

The control-plane import SHALL render declared YAML and SHALL NOT invoke scripts
found in the repository.

#### Scenario: PLAT-DATA-11.01 -- Import Renders Declared Resources

- GIVEN an instance in the verification mode `enforce`, and a `Verified` `Repository` whose `.hypershell` directory declares a `SandboxTemplate` and an `AgentRuntime`
- WHEN the control-plane import reconciler runs
- THEN it SHALL read only the `.hypershell` root of the forge-reported default branch through the GitHub API without cloning the repository
- AND it SHALL render the kustomization in memory through the shared `pkg/kustomize` `Build` and upsert both resources into the API over the gRPC write path
- AND the resources SHALL be owned by the `Repository` (`repository_id` set server-side)

#### Scenario: PLAT-DATA-11.02 -- Removed Declaration Is Pruned

- GIVEN a `Repository` that previously imported an `AgentRuntime`
- WHEN that `AgentRuntime` is removed from `.hypershell` and the import re-runs
- THEN the control-plane import reconciler SHALL delete the imported `AgentRuntime` through the API

#### Scenario: PLAT-DATA-11.03 -- Prune Is Scoped to the Owning Repository

- GIVEN two `Repository` records, `R1` and `R2`, and an `AgentRuntime` created directly through the REST API
- WHEN `R1`'s import re-runs after its declarations change
- THEN the import SHALL prune only resources owned by `R1`
- AND it SHALL NOT delete resources owned by `R2` or the directly-created `AgentRuntime`

#### Scenario: PLAT-DATA-11.04 -- Idempotent Against Unchanged Repository State

- GIVEN a `Repository` whose `.hypershell` contents are unchanged since the last import
- WHEN the control-plane import reconciler runs again
- THEN it SHALL make no create, update, or prune write to the API

#### Scenario: PLAT-DATA-11.05 -- CITrust Is Imported With References Resolved by Name

- GIVEN a `Repository` whose `.hypershell` root declares a `Gateway` named `agents-gateway` and a `CITrust` whose `ci_provider_id` names a `CIProvider` and whose `gateway_id` names `agents-gateway`
- WHEN the control-plane import reconciler runs
- THEN it SHALL resolve `ci_provider_id` to the `CIProvider` of that `name` and `gateway_id` to the `Gateway` of that `name`
- AND it SHALL upsert the `CITrust` owned by the `Repository` (`repository_id` set server-side)
- AND re-running the import against unchanged repository state SHALL make no write

#### Scenario: PLAT-DATA-11.06 -- Removed CITrust Is Pruned Within Its Owning Repository

- GIVEN a `Repository` that previously imported a `CITrust`, and another `CITrust` created directly over REST on the same gateway by its owner
- WHEN that imported `CITrust` is removed from `.hypershell` and the import re-runs
- THEN the import reconciler SHALL delete only the imported `CITrust`
- AND it SHALL NOT delete the directly-created `CITrust`

#### Scenario: PLAT-DATA-11.07 -- PlatformServiceAccount Is Imported as a Self-Trusting CI Identity

- GIVEN a `Verified` `Repository` with `url` `https://github.com/openshift-online/hypershell`
- AND its `.hypershell` root declares a `PlatformServiceAccount` with `spec.owners` `[jsell-rh]` whose federated credential references the `github-actions` `CIProvider` by name and trusts `repository: openshift-online/hypershell`
- WHEN the control-plane import reconciler runs
- THEN it SHALL upsert the account owned by the `Repository` (`repository_id` set server-side), with `jsell-rh` as its only owner and no client secret
- AND the importer SHALL NOT log `ignoring non-importable kind kind=PlatformServiceAccount`
- AND a declared account whose credential trusts a different repository SHALL be refused (PLAT-PSA-27)
- AND in the legacy import (PLAT-DATA-44), a declared account SHALL be refused when the `Repository`'s `default_branch` is not the forge default branch or its `import_path` is not `.hypershell` (PLAT-PSA-27, refusal 7)

#### Scenario: PLAT-DATA-11.08 -- Imported resources record their source commit

- GIVEN an instance in the verification mode `enforce`, and the `Verified` `Repository` R1 with `verified_commit_sha` C1, whose `.hypershell` root at C1 declares the `SandboxTemplate` `st-1` and the `Gateway` `gw-a`
- WHEN the import writes both resources at C1
- THEN `st-1` and `gw-a` SHALL each have `source_commit_sha` C1
- AND when commit C2 changes only `st-1` and a report verifies C2, the import SHALL update `st-1` with `source_commit_sha` C2 and SHALL make no write for `gw-a`, which keeps C1
- AND an import update for R1 with `x-hypershell-import-commit-sha` C3, which no report verified, SHALL return `FailedPrecondition` whose message starts with `repository_commit_not_verified`, and SHALL change nothing
- AND a `SandboxTemplate` created through the REST API with a `source_commit_sha` in its body SHALL have an empty `source_commit_sha`

#### Scenario: PLAT-DATA-11.09 -- Imported resources record their source path

- GIVEN an instance in the verification mode `enforce`, and the `Verified` `Repository` R1 with `verified_commit_sha` C1
- AND at C1, `.hypershell/kustomization.yaml` lists the local base `base/platform` and a remote base from another repository
- AND `.hypershell/base/platform/kustomization.yaml` lists `fullsend-hosted-psa.yaml`, which declares the `PlatformServiceAccount` `fullsend-hosted`, the remote base declares the `SandboxTemplate` `st-remote`, and the root kustomization also lists the plain file URL `https://example.com/st.yaml`, which declares the `SandboxTemplate` `st-url`
- WHEN the import writes the resources at C1
- THEN `fullsend-hosted` SHALL have `source_path` `.hypershell/base/platform/fullsend-hosted-psa.yaml` and `source_commit_sha` C1
- AND `st-remote` and `st-url` SHALL have an empty `source_path`
- AND no written resource SHALL carry the annotation `config.kubernetes.io/origin`
- AND when commit C2 moves the file to `.hypershell/platform/fullsend-hosted.yaml` with the same content, and a report verifies C2, the import SHALL update `fullsend-hosted` with that `source_path` and `source_commit_sha` C2, and its `generation` SHALL NOT change
- AND a `SandboxTemplate` created through the REST API with a `source_path` in its body SHALL have an empty `source_path`

#### Scenario: PLAT-DATA-11.10 -- Clients build source links from the Repository

- GIVEN the `Repository` R1 with `provider` `github`, `forge_full_name` `openshift-online/hypershell`, `forge_default_branch` `main`, and `import_source` `verified_commit`
- AND the imported `PlatformServiceAccount` `fullsend-hosted` of R1 with `source_path` `.hypershell/base/platform/fullsend-hosted-psa.yaml` and `source_commit_sha` C1
- WHEN a caller who can read R1 asks a client for the links of `fullsend-hosted`
- THEN the view link SHALL be `https://github.com/openshift-online/hypershell/blob/<C1>/.hypershell/base/platform/fullsend-hosted-psa.yaml`
- AND the edit link SHALL be `https://github.com/openshift-online/hypershell/edit/main/.hypershell/base/platform/fullsend-hosted-psa.yaml`
- AND for the imported `SandboxTemplate` `st-remote` of R1 with an empty `source_path` and `source_commit_sha` C1, the only link SHALL be `https://github.com/openshift-online/hypershell/tree/<C1>/.hypershell`
- AND a `source_path` `.hypershell/my file#1.yaml` SHALL appear in the links as `.hypershell/my%20file%231.yaml`
- AND a caller whose read of R1 returns `404` SHALL get no link

---

### Requirement: PLAT-DATA-12 -- Secret Submission and Storage

The API server SHALL expose an endpoint that lets a user submit a secret for
storage in the HyperShell backend. On submission the API server SHALL store the
secret **value** in the configured secret manager and SHALL persist only a
**reference** to that stored value as a `SecretSource` record in the database. The
response SHALL identify the created `SecretSource`.

The secret **value** SHALL be OPTIONAL on the create path. A reference-only
`SecretSource` - a `name`, `agent_runtime_id`, `purpose`, and `backend` with NO
value - SHALL be a first-class, valid state, so a `.hypershell` import or `hsctl
apply` can declare a credential by name before its value exists and before the
owning agent is placed on a cluster. The API server SHALL write to the secret
manager ONLY when a value is supplied; when no value is supplied it SHALL persist
the `SecretSource` reference alone and SHALL perform no `pkg/secretstore` write. A
reference-only `SecretSource` SHALL carry its convention path so the value can be
uploaded later: the API server SHALL derive it as
`hypershell/secret-sources/<agent_runtime_id>/<name>` (the same deterministic
location a value-bearing submission is written to) on every create, and SHALL
ignore any client-supplied `path`; the `path` SHALL NOT be settable on update. The
late-binding model that supplies the value afterward, directly into the assigned
cluster's local Vault, is defined in
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md).

The API server SHALL NOT persist the raw secret value in the database, SHALL NOT
resolve a stored secret value in-process, and SHALL NOT clone a git repository.
Reading a stored `SecretSource` value and placing it as a usable credential is the
control plane's responsibility, through its read-only `pkg/secretstore` client (see
"Requirement: Declarative `.hypershell` Import" and "Requirement: SecretSource").
The API server is write-only to the store; the control plane is read-only from it.

#### Scenario: PLAT-DATA-12.01 -- Submit a Secret

- GIVEN a user POSTs a secret value to the secret-submission endpoint
- WHEN the API server accepts the submission
- THEN it SHALL write the secret value to the secret manager
- AND it SHALL persist a `SecretSource` record referencing that stored value in the database
- AND the response SHALL identify the created `SecretSource`

#### Scenario: PLAT-DATA-12.02 -- Raw Secret Value Is Never Stored in the Database

- GIVEN a submitted secret value
- WHEN the API server persists the `SecretSource` record
- THEN the database record SHALL contain only the reference to the secret manager entry
- AND it SHALL NOT contain the raw secret value

#### Scenario: PLAT-DATA-12.03 -- Reference-Only SecretSource Is Accepted Without a Value

- GIVEN a `SecretSource` create request with `name`, `agent_runtime_id`, `purpose`, and `backend` and NO value
- WHEN the API server accepts the request
- THEN it SHALL persist the `SecretSource` reference with `path = hypershell/secret-sources/<agent_runtime_id>/<name>`
- AND it SHALL NOT perform any `pkg/secretstore` write
- AND the created `SecretSource` SHALL be a valid, consumable resource

---

### Requirement: PLAT-DATA-27 -- SecretSource Material Upload Operation

The API server SHALL expose a write-only material-upload operation on an EXISTING
`SecretSource`, so the durable material for a reference-only `SecretSource` (one created
with no value by a `.hypershell` import, `hsctl apply`, or a value-less create) can be
supplied after the fact, not only at create time. The operation SHALL be a POST to a
material sub-resource of the `SecretSource`
(`POST /api/hypershell/ext/secret_sources/{id}/material`) whose request body carries
ONLY the material. The body SHALL NOT carry a `path` or other reference fields; the
operation SHALL write to the `SecretSource`'s server-derived convention path
`hypershell/secret-sources/<agent_runtime_id>/<name>` (the same deterministic location
a value-bearing create writes to, "Secret Submission and Storage" above) and SHALL NOT
change the stored reference's `path`.

The API server SHALL write the material through its write-only `pkg/secretstore` client
FIRST and record only the reference, the same write-then-record discipline a
value-bearing create follows; it SHALL NOT persist the raw material in the database and
SHALL NOT resolve it in-process. The response SHALL confirm the upload and identify the
`SecretSource`, SHALL NOT echo the material, and SHALL be marked no-store so no cache
or proxy retains the material.

The upload SHALL be idempotent: re-uploading overwrites the entry at the same
convention path rather than forking the stored material. Authorization follows the
gateway-scoped `SecretSource` tenancy rule in
[`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
(SEC-RBAC-19): the caller SHALL hold `gateway:owner` or `gateway:admin` on the
`SecretSource`'s `AgentRuntime` gateway, or `platform:admin`, and the tenancy check
SHALL pass BEFORE any store write. An upload naming a `SecretSource` id that does not
exist SHALL be rejected with `404` and SHALL write nothing; when the secret store
backend is unwired the API server SHALL reject the upload with a clear configuration
error and SHALL write nothing (no silent degradation). This operation is the hub-side
write-then-record path (path 1) of
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md) (AGT-SEC-14);
distributed `AgentRuntime` material that must not transit the hub uses path 2
(AGT-SEC-08), not this operation.

#### Scenario: PLAT-DATA-27.01 -- Upload material to an existing SecretSource

- GIVEN an already-created reference-only `SecretSource` and a caller authorized on its `AgentRuntime` gateway
- WHEN the caller POSTs material to the `SecretSource` material sub-resource
- THEN the API server SHALL write the material to the secret store at `hypershell/secret-sources/<agent_runtime_id>/<name>`
- AND the response SHALL identify the `SecretSource` and SHALL NOT echo the material

#### Scenario: PLAT-DATA-27.02 -- Uploaded material is never stored raw or echoed

- GIVEN a material upload against a `SecretSource`
- WHEN the API server processes it
- THEN the database record SHALL contain only the reference and SHALL NOT contain the raw material
- AND no read of the `SecretSource` SHALL return the material

#### Scenario: PLAT-DATA-27.03 -- Unknown SecretSource id is rejected without a write

- GIVEN a material upload naming a `SecretSource` id that does not exist
- WHEN the API server evaluates it
- THEN it SHALL respond `404`
- AND it SHALL NOT write anything to the secret store

#### Scenario: PLAT-DATA-27.04 -- Unwired store rejects the upload and writes nothing

- GIVEN `HYPERSHELL_SECRET_STORE_BACKEND` is unset
- WHEN a caller uploads material for an existing `SecretSource`
- THEN the API server SHALL reject the upload with a clear configuration error
- AND it SHALL NOT persist or store any material

---

### Requirement: PLAT-DATA-13 -- AgentRuntime Cluster Resource Provisioning

The controller SHALL apply the agent's scheduling resources directly to the target cluster's Kubernetes API using the same in-cluster credentials it uses for gateway infrastructure. The controller SHALL create or update the following resources on the target cluster:

1. `Namespace` - the agent's Kubernetes namespace
2. `ServiceAccount` - with `automountServiceAccountToken: false`
3. `NetworkPolicy` - default-deny all ingress
4. The coordinator `gateway-identity` wiring - the OIDC identity the coordinator uses to authenticate TO its gateway. Its material is read cluster-local from the configured secret store (read-only `pkg/secretstore` client) and wired to the coordinator. The controller SHALL NOT render the agent's provider credentials as raw Kubernetes `Secret`s and SHALL NOT create an `ExternalSecret` or depend on External Secrets Operator; provider credentials are realized as OpenShell providers (see "Gateway-Side Provisioning" below and [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)). The control plane SHALL NOT mint or rotate any usable credential for the strategies OpenShell refreshes; for GitHub App credentials a bounded control-plane GitHub rotator mints and updates the installation token (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)).
5. `CronJob` - the coordinator (schedule from `AgentRuntime`, image from `coordinator_image`)

#### Scenario: PLAT-DATA-13.01 -- Cluster Resources Created on AgentRuntime Reconcile

- GIVEN a new `AgentRuntime` with status `Pending`
- WHEN the controller runs its reconcile loop
- THEN a `Namespace`, `ServiceAccount`, `NetworkPolicy`, the coordinator `gateway-identity` wiring (material read cluster-local), and `CronJob` SHALL be created or updated directly on the target cluster
- AND the controller SHALL NOT render a raw Kubernetes `Secret` for the agent's provider credentials
- AND the `AgentRuntime` status SHALL transition to `Provisioning`

#### Scenario: PLAT-DATA-13.02 -- Cluster Resources Updated on AgentRuntime Change

- GIVEN an `AgentRuntime` with status `Running`
- WHEN the `cron` field is updated
- THEN the controller SHALL update the `CronJob` directly on the target cluster

#### Scenario: PLAT-DATA-13.03 -- AgentRuntime Deletion Removes Cluster Resources

- GIVEN an `AgentRuntime` with status `Running`
- WHEN the `AgentRuntime` is deleted
- THEN the controller SHALL delete all cluster resources (Namespace, ServiceAccount, NetworkPolicy, the coordinator `gateway-identity` wiring, CronJob)
- AND the controller SHALL invoke the gateway API to delete the `AgentWorkspace`, its OpenShell providers, and its sub-resources
- AND the `AgentWorkspace`, `WorkspaceMembership`, `ProviderBinding`, and `InferenceRoute` records SHALL be deleted from the database

---

### Requirement: PLAT-DATA-14 -- AgentRuntime Reconcile Payload Completeness

The `AgentRuntime` delivered on the watch and list streams SHALL carry, embedded in
the same payload, everything the control-plane reconciler needs to provision the
gateway-side workspace in one reconcile pass, without a second round trip to the API
server. Today the payload embeds only the owned `SecretSource`s; it SHALL additionally
embed, server-populated and resolved for the owning `AgentRuntime`:

1. The resolved `AgentWorkspace` **name** (the name the workspace is provisioned under
   on the gateway).
2. The `AgentRuntime`'s `ProviderBinding`s, each carrying its `name`,
   `provider_spec_id`, and `refresh_strategy` (the `type`, the non-secret `material`
   parameters, and the `secret_material` **references** - the `{key, secret_source_id}`
   pairs - that point at the durable material).
3. The workspace's `WorkspaceMembership`s, each carrying its `subject` and `role`.
4. The workspace's `InferenceRoute` (at most one), carrying the referenced
   `ProviderBinding` and the `model` alias.

These embedded fields SHALL be server-populated and SHALL be ignored on inbound writes,
exactly as `secret_sources` is (the control plane never writes them back through this
payload; it writes only status through `UpdateAgentRuntimeStatus`). They SHALL be
delivered on the same cluster-filtered watch and list streams and seeded on reconnect,
with no change to the watch-stream caller binding
([`control-plane.spec.md`](./control-plane.spec.md), "AgentRuntime Watch Stream").

The payload SHALL carry only durable-material **references** (the `secret_source_id` /
convention path of each `SecretSource`), NEVER secret bytes: a `refresh_strategy`'s
`secret_material` is a reference the control plane resolves cluster-local through its
read-only `pkg/secretstore` client, consistent with
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md). No secret
value SHALL be embedded in the watch or list payload.

This payload completeness is the prerequisite for activating the gateway-side
provisioning sequence in "Gateway-Side Provisioning" below: the reconciler reads the
workspace name, memberships, provider bindings, and inference route directly from the
delivered `AgentRuntime` and realizes them on the gateway.

#### Scenario: PLAT-DATA-14.01 -- Watch payload carries the workspace provisioning inputs

- GIVEN an `AgentRuntime` whose `AgentWorkspace` has two memberships, one `ProviderBinding` with a non-empty `refresh_strategy`, and one `InferenceRoute`
- WHEN the control plane receives the `AgentRuntime` on its watch stream or seeds it from `ListAgentRuntimes`
- THEN the delivered `AgentRuntime` SHALL embed the resolved workspace name, the two memberships, the `ProviderBinding` with its `refresh_strategy` and `secret_material` references, and the `InferenceRoute`
- AND the control plane SHALL provision the gateway-side workspace from that single payload without another read against the API server

#### Scenario: PLAT-DATA-14.02 -- No secret bytes are embedded in the payload

- GIVEN a `ProviderBinding` whose `refresh_strategy.secret_material` references a `SecretSource` holding a GitHub App PEM
- WHEN the `AgentRuntime` is delivered on the watch stream
- THEN the payload SHALL carry only the `secret_source_id` reference for that secret material
- AND it SHALL NOT carry the PEM or any other secret value
- AND the control plane SHALL read the material cluster-local to realize the provider

---

### Requirement: PLAT-DATA-15 -- Gateway-Side Provisioning

The controller SHALL realize gateway-side objects (AgentWorkspace, WorkspaceMemberships, ProviderBindings, and InferenceRoute) by consuming OpenShell's **existing** provisioning API - the operations the `openshell` CLI drives - as part of its normal reconcile loop, NOT a bespoke gateway gRPC contract OpenShell must implement. This is idempotent and reuses the same admin-connection discipline as gateway database provisioning. Re-running when objects already exist SHALL succeed without error and SHALL update mutable fields (e.g., credential refresh strategy, model alias). The realization operations, their enforcement, and cascade deletion are specified in [`agent-workspace-gateway-api.spec.md`](./agent-workspace-gateway-api.spec.md), and the 1:1 Extension-kind to OpenShell-kind field and lifecycle map is in [`extension-api-openshell-api-mapping.spec.md`](./extension-api-openshell-api-mapping.spec.md).

The controller SHALL realize each `ProviderBinding` as an OpenShell **provider** on the agent's gateway/workspace, from the binding's `provider_spec_id`, its `refresh_strategy`, and the durable material referenced through its `SecretSource`s. It SHALL read that material cluster-local from the assigned cluster's local store (read-only `pkg/secretstore` client) and supply it to OpenShell as provider configuration; it SHALL NOT render the credential as a raw Kubernetes `Secret`. Rotation ownership depends on the `refresh_strategy`: for the strategies OpenShell supports natively (`google-service-account-jwt`, `oauth2-refresh-token`, `oauth2-client-credentials`, `aws-sts-assume-role`, and the no-refresh `static-token`) OpenShell mints and rotates the usable credential and the control plane SHALL NOT mint or rotate it; for GitHub App credentials (the `app-installation-token` intent) a bounded control-plane GitHub rotator mints the installation token from the stored PEM and sets it on the OpenShell provider through `provider update --credential`, because the installed OpenShell CLI has no `app-installation-token` refresh strategy (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)). When referenced material is not yet present in the assigned cluster's local store, provider creation SHALL hold under a `SecretPending` condition rather than fail (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md) and [`control-plane.spec.md`](./control-plane.spec.md), "AgentRuntime Reconciliation").

#### Scenario: PLAT-DATA-15.01 -- AgentWorkspace Is Created Alongside AgentRuntime

- GIVEN an `AgentRuntime` in status `Provisioning`
- WHEN the controller has applied scheduling resources to the cluster
- AND the controller has provisioned the AgentWorkspace on the gateway
- THEN the `AgentWorkspace` status SHALL transition to `Provisioned`
- AND the `AgentRuntime` status SHALL transition to `Running`

#### Scenario: PLAT-DATA-15.02 -- Workspace Name Collision

- GIVEN an `AgentWorkspace` already exists on the target `Gateway` with name `amber-reviews`
- WHEN an `AgentRuntime` is created with `workspace.name = amber-reviews` on the same gateway
- THEN the API server SHALL reject the request with 409
- AND no `AgentRuntime` or `AgentWorkspace` record SHALL be persisted

---

### Requirement: PLAT-DATA-16 -- WorkspaceMembership

An `AgentWorkspace` SHALL have one or more `WorkspaceMembership` records, each binding an OIDC subject to a role. The subject is the UUID from the subject claim of the OIDC identity the agent uses to connect to the gateway.

Valid roles are `admin` and `member`. An agent whose `ProviderBinding` requires credential updates at runtime (for example, `refresh_strategy.type = google-service-account-jwt` or `app-installation-token`) SHALL have an `admin` membership, because the gateway restricts provider credential updates to workspace administrators. For OpenShell-supported strategies OpenShell performs that rotation; for GitHub App credentials the control-plane GitHub rotator performs the rotation by calling `provider update --credential` as a workspace admin (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)).

#### Scenario: PLAT-DATA-16.01 -- Admin Role Required for Credential Refresh

- GIVEN a `AgentWorkspace` with a `ProviderBinding` whose `refresh_strategy` is non-empty
- WHEN the API server creates or updates the `WorkspaceMembership`
- THEN the API server SHALL validate that at least one `WorkspaceMembership` has `role = admin`
- AND SHALL return 422 if no admin membership is present

---

### Requirement: PLAT-DATA-17 -- ProviderSpec Reusability

`ProviderSpec` SHALL be a standalone, top-level resource that can be referenced by multiple `ProviderBinding` records across different workspaces and agent runtimes. It defines the capability type and access rules without any workspace-specific credential wiring.

`ProviderSpec.category` SHALL be one of:
- `inference` - LLM API access
- `source_control` - VCS and code review APIs
- `knowledge` - wiki, documentation, or search APIs

`ProviderSpec.capability` is a category-discriminated JSON object that describes the capability in gateway-agnostic terms. It SHALL NOT contain gateway backend implementation details.

For `inference`, capability fields are:

| Field | Type | Description |
|---|---|---|
| `refresh_strategy` | string | Credential refresh strategy driving how the usable credential is kept current. OpenShell mints and rotates for its native strategies (`google-service-account-jwt`, `oauth2-refresh-token`, `oauth2-client-credentials`, `aws-sts-assume-role`, `static-token`); for `app-installation-token` (GitHub App) a bounded control-plane rotator mints and updates the token (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)) |
| `config` | map | Non-secret, provider-type-specific configuration (e.g., `projectId`, `region`) |

For `source_control` and `knowledge`, capability fields are:

| Field | Type | Description |
|---|---|---|
| `host` | string | Primary hostname for this provider |
| `auth_method` | string | Abstract authentication method: `app-installation-token`, `bearer`, `api-key` |
| `allowed_operations` | array | List of `{methods[], paths[]}` rules defining what HTTP operations are permitted |
| `allowed_graphql` | object | Optional `{queries[], mutations[]}` allow lists for GraphQL providers |
| `binaries` | string[] | Executables in the sandbox that may call this provider |

`ProviderSpec.profile` is an optional opaque JSON document passed through to the gateway provider registration step. Its schema is determined by the gateway backend; the HyperShell API treats it as an uninterpreted blob.

#### Scenario: PLAT-DATA-17.01 -- ProviderSpec Referenced by Multiple Bindings

- GIVEN a `ProviderSpec` named `github-app-openshift-online`
- WHEN two `AgentRuntime` instances each create a `ProviderBinding` referencing it
- THEN both bindings SHALL reference the same `ProviderSpec` record
- AND deleting one `ProviderBinding` SHALL NOT delete the `ProviderSpec`
- AND the `ProviderSpec` SHALL only be deletable when no `ProviderBinding` references it

#### Scenario: PLAT-DATA-17.02 -- ProviderSpec Category Immutable After Binding

- GIVEN a `ProviderSpec` with `category = inference`
- AND one or more `ProviderBinding` records referencing it
- WHEN a PATCH request attempts to change `category` to `source_control`
- THEN the API server SHALL reject the request with 422

---

### Requirement: PLAT-DATA-18 -- ProviderBinding

A `ProviderBinding` wires a `ProviderSpec` into an `AgentWorkspace` with workspace-specific credential and refresh configuration. It references a `SecretSource` as its durable **material** source (the GitHub App PEM, the Vertex service-account key). The controller realizes the binding as an OpenShell provider from that material plus its `refresh_strategy`; rotation of the usable credential is owned by OpenShell for its native strategies and by the bounded control-plane GitHub rotator for the `app-installation-token` (GitHub App) strategy. The controller uses the `SecretSource.purpose` to determine which material each provider field is configured from.

`ProviderBinding.refresh_strategy` is an optional embedded object:

| Field | Type | Description |
|---|---|---|
| `type` | string | Matches the `ProviderSpec.capability.refresh_strategy` (e.g., `service-account-jwt`) |
| `material` | map | Non-secret parameters for the refresh strategy (e.g., `client_email`) |
| `secret_material` | array | `{key, secret_source_id}` pairs for secret-valued refresh parameters (e.g., RSA private key) |

The controller translates `refresh_strategy` to the gateway backend's refresh configuration. No backend-specific field names appear in this model.

#### Scenario: PLAT-DATA-18.01 -- ProviderBinding Created with Credential Reference

- GIVEN a `ProviderSpec` with `category = inference`
- AND a `SecretSource` with `purpose = service-account-key`
- WHEN a `ProviderBinding` is created referencing both
- THEN the controller reads the `SecretSource` material cluster-local from the store
- AND realizes an OpenShell provider on the gateway/workspace configured with that material
- AND registers the `refresh_strategy` so OpenShell mints and rotates the usable credential, with no raw credential `Secret` rendered by the control plane

---

### Requirement: PLAT-DATA-19 -- InferenceRoute

An `AgentWorkspace` SHALL have at most one `InferenceRoute`, which designates the active `ProviderBinding` and model alias for all LLM inference calls made by sandboxes in that workspace. Changing the `InferenceRoute` redirects inference traffic without restarting any running sandboxes.

`model` is a string alias that the gateway resolves to a model identifier on the bound provider. The HyperShell API does not validate model names; validation is deferred to the gateway at provisioning time.

#### Scenario: PLAT-DATA-19.01 -- One InferenceRoute Per Workspace

- GIVEN an `AgentWorkspace` with an existing `InferenceRoute`
- WHEN a second `InferenceRoute` is created for the same workspace
- THEN the API server SHALL reject the request with 409

#### Scenario: PLAT-DATA-19.02 -- InferenceRoute Must Reference an Inference ProviderBinding

- GIVEN a `ProviderBinding` referencing a `ProviderSpec` with `category = source_control`
- WHEN an `InferenceRoute` is created referencing that binding
- THEN the API server SHALL reject the request with 422

---

### Requirement: PLAT-DATA-20 -- SandboxTemplate Reusability

`SandboxTemplate` SHALL be a standalone, top-level resource reusable across `AgentRuntime` instances. It defines the ephemeral worker execution environment: an OCI image reference and a `SandboxPolicy`.

`SandboxTemplate.name_prefix` is the prefix the coordinator uses when naming ephemeral sandbox instances. Stale sandbox cleanup identifies and removes sandboxes whose names begin with this prefix.

`SandboxTemplate.policy` is an embedded JSON object with three sections:

**Filesystem policy:**

| Field | Type | Description |
|---|---|---|
| `read_only` | string[] | Absolute paths the sandbox process may read but not write |
| `read_write` | string[] | Absolute paths the sandbox process may read and write |
| `landlock` | string | Enforcement mode: `best_effort`, `strict`, or `disabled` |

**Network policy** - an ordered list of named network groups:

| Field | Type | Description |
|---|---|---|
| `name` | string | Semantic label for this group (e.g., `claude_code`, `github_rest_api`) |
| `hosts` | string[] | Allowed `hostname:port` pairs |
| `methods` | string[] | Allowed HTTP methods; omit to allow all |
| `paths` | string[] | Allowed URL path prefixes; omit to allow all paths on allowed hosts |
| `binaries` | string[] | Executables permitted to use this network group |

**Process policy:**

| Field | Type | Description |
|---|---|---|
| `user` | string | Unix user name the sandbox process runs as |
| `group` | string | Unix group name the sandbox process runs as |

The sandbox network policy and the `ProviderBinding.capability.allowed_operations` serve different enforcement layers. Sandbox network policy is enforced at the OS process level inside the sandbox; provider allowed operations are enforced by the gateway mediator before forwarding requests to the external provider. Both must permit an operation for it to succeed.

#### Scenario: PLAT-DATA-20.01 -- SandboxTemplate Deletion Blocked by Active AgentRuntime

- GIVEN a `SandboxTemplate` referenced by an `AgentRuntime` with status `Running`
- WHEN a DELETE request is made for the `SandboxTemplate`
- THEN the API server SHALL reject the request with 409
- AND the response SHALL identify the blocking `AgentRuntime`

---

### Requirement: PLAT-DATA-21 -- SecretSource

A `SecretSource` is an abstract reference to durable credential **material** stored in the configured secret store (Vault, AWS Secrets Manager, or a Kubernetes Secret). It holds long-lived material (a GitHub App PEM, a Vertex service-account key, a gateway identity), NOT a usable, rotatable credential. When producing the agent's workspace the control plane reads the referenced material cluster-local from the store through its read-only `pkg/secretstore` client and uses it to configure an OpenShell provider (see "Gateway-Side Provisioning" and [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)); for provider material it SHALL NOT render a raw Kubernetes `Secret` and SHALL NOT create an `ExternalSecret`. Rotation of the usable credential derived from the material is owned by OpenShell for its native strategies and by the bounded control-plane GitHub rotator for GitHub App credentials (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)).

A `SecretSource` MAY be a value-less reference (see "Secret Submission and Storage"). When the referenced material has not yet been supplied to the assigned cluster's local store, the control plane SHALL NOT create a provider from empty material; it SHALL surface a `SecretPending` condition that names the resolved `ManagedCluster` and the exact store mount and path to upload the material to, and it SHALL converge automatically when the material appears. This late-binding behavior is defined in [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md) and [`control-plane.spec.md`](./control-plane.spec.md) ("AgentRuntime Reconciliation").

`SecretSource.purpose` is a semantic enum that drives how the material is consumed. The `gateway-identity` material is wired as coordinator environment so the coordinator can authenticate to its gateway; the `service-account-key`, `app-private-key`, and `api-key` materials configure OpenShell providers (not raw `Secret`s). Rotation of the resulting usable credential follows the `ProviderBinding.refresh_strategy`: for the strategies OpenShell supports natively (`service-account-key` via `google-service-account-jwt`, `api-key` as `static-token`) OpenShell mints and rotates the usable credential; for `app-private-key` (the GitHub App PEM, an `app-installation-token` provider) the bounded control-plane GitHub rotator mints and rotates the installation token, because the installed OpenShell CLI has no `app-installation-token` refresh strategy (consistent with the `SecretSource` paragraph above and [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)). Supported values:

| Purpose | Description | Consumption |
|---|---|---|
| `gateway-identity` | Gateway OIDC identity material: endpoint, issuer, client_id, audience, client_secret | Coordinator env: `GATEWAY_ENDPOINT`, `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_AUDIENCE`, `OPENSHELL_OIDC_CLIENT_SECRET` |
| `service-account-key` | JSON key file for a cloud service account (e.g., GCP ADC JSON / Vertex SA key) | Provider material for a `google-service-account-jwt` provider |
| `app-private-key` | PEM RSA private key for a GitHub App (plus `app_id` / `installation_id`) | Provider material for an `app-installation-token` provider |
| `api-key` | Single bearer token or API key | Provider material for a `static-token` provider |

`SecretSource.backend` is one of `vault`, `aws-secrets-manager`, or `kubernetes`.

`SecretSource.key_mappings` is an optional list of `{source_key, target_key}` pairs. When set, only the listed keys are extracted and renamed. When absent, all fields from the backend secret are extracted under their original names.

#### Scenario: PLAT-DATA-21.01 -- Purpose Drives Env Var Wiring Without Operator Annotation

- GIVEN a `SecretSource` with `purpose = gateway-identity`
- WHEN the controller generates scheduling resources for the `AgentRuntime`
- THEN the coordinator SHALL receive env vars `GATEWAY_ENDPOINT`, `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_AUDIENCE`, and `OPENSHELL_OIDC_CLIENT_SECRET` from the material read cluster-local
- AND the operator SHALL NOT need to specify env var names explicitly

#### Scenario: PLAT-DATA-21.02 -- Unknown Backend Path Fails at Provisioning, Not at Persist Time

- GIVEN a `SecretSource` with a valid `path` whose store is unreachable or errors
- WHEN the control plane reads the `SecretSource` material to configure a provider
- THEN the read SHALL fail at provisioning time
- AND the `AgentRuntime` status SHALL reflect the failure
- AND the `SecretSource` record itself SHALL remain in the database

#### Scenario: PLAT-DATA-21.03 -- Reference-Only Material Not Yet Uploaded Is Pending, Not Failed

- GIVEN a reference-only `SecretSource` whose material has not yet been uploaded to the assigned cluster's reachable store
- WHEN the control plane reconciles the owning `AgentRuntime`
- THEN it SHALL set a `SecretPending` condition rather than a failure
- AND it SHALL NOT create a provider from empty material and SHALL NOT mark the workspace `Ready`
- AND the next reconcile after the material is uploaded SHALL realize the provider and converge

---

### Requirement: PLAT-DATA-22 -- AgentRuntime Status Lifecycle

`AgentRuntime.status` SHALL progress through the following states:

| Status | Description |
|---|---|
| `Pending` | Created; reconciliation not yet started |
| `Provisioning` | Cluster resources applied; gateway-side provisioning not yet complete |
| `Running` | Cluster resources and gateway-side workspace and providers provisioned; CronJob active |
| `Degraded` | A `SecretSource` store is unreachable or errors, or gateway-side provisioning (including provider realization) failed; CronJob may be running but agent cannot connect to the gateway |
| `Terminating` | Delete in progress; cluster resources being removed, gateway-side cleanup in progress |

A `Degraded` `AgentRuntime` SHALL surface the failing `SecretSource` name and the gateway-side error in the status message.

A reference-only `SecretSource` whose material has not yet been uploaded is NOT a
failure and SHALL NOT drive the `AgentRuntime` to `Degraded`. The `AgentRuntime`
SHALL hold at `Provisioning` and carry a `SecretPending` condition (see
[`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md) and
[`control-plane.spec.md`](./control-plane.spec.md), "AgentRuntime Reconciliation").
In this hold, `Provisioning` is a PARTIAL-application state: the material-independent
resources MAY be applied, but the OpenShell providers that depend on the pending
material and the resources gated on them (the coordinator `CronJob` and the Ready
workspace) are intentionally NOT created until the material appears, so the table's
"cluster resources applied" is not yet fully true while `SecretPending` is set.
`Degraded` is reserved for a store that is unreachable or errors, or for a
gateway-side provisioning failure.

#### Scenario: PLAT-DATA-22.01 -- SecretSource Store Failure Degrades AgentRuntime

- GIVEN an `AgentRuntime` with status `Running`
- WHEN a `SecretSource` store path becomes unreachable and the control plane cannot read its material to configure a provider
- THEN the `AgentRuntime` status SHALL transition to `Degraded`
- AND the status message SHALL identify the failing `SecretSource` by name
- AND the `CronJob` SHALL continue to run but its scheduled executions SHALL fail at gateway login

---

### Requirement: PLAT-DATA-24 -- CIProvider

`CIProvider` SHALL be a standalone, top-level extension resource that registers a CI OIDC issuer (a continuous-integration system that mints workload OIDC tokens) so that `CITrust` records may federate those tokens into gateway-scoped OpenShell access. It is a platform-wide registration authorized by the narrow `ci-federation:admin` role (or `platform:admin`), not by `gateway:creator`; see `security/rbac-enforcement.spec.md` (SEC-RBAC-21). Typically one record per forge or self-managed forge instance. It carries no tenant or gateway data and holds no secret.

`CIProvider.forge` SHALL be one of:
- `github` - GitHub Actions OIDC (issuer `https://token.actions.githubusercontent.com`)
- `gitlab` - GitLab CI/CD `id_tokens` (issuer is the instance URL)
- `forgejo` - Forgejo Actions OIDC

`CIProvider` fields:

| Field | Type | Description |
|---|---|---|
| `forge` | string | The forge family, from the enum above. Selects the claim shape `CITrust.subject` uses. |
| `issuer` | string | The OIDC issuer URL whose tokens this provider validates (e.g. `https://token.actions.githubusercontent.com`, `https://gitlab.cee.redhat.com`) |
| `jwks_url` | string | The issuer's JWKS endpoint used for signature validation. For a standards-compliant issuer the control plane MAY derive it from OIDC discovery instead |
| `audience` | string | The platform-pinned audience every federated CI token MUST carry (`aud`). Set once per fleet; tenants cannot override it |
| `idp_alias` | string | Optional. The explicit Keycloak IdP alias this provider adopts, the single declarative source of truth shared with the platform federation (the terraform `ci_forges` map key, e.g. `github-actions`). When set, the control plane adopts the IdP of that alias; when unset, the control plane derives the alias from `forge` and `issuer`. See [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) (PLAT-CITR-01) |

The control plane realizes a `CIProvider` as a validation-only OIDC identity provider on the cluster Keycloak (signature + issuer + audience validation only, no authorization-code flow and no stored client secret). The realization contract is specified in [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) and the platform federation design in the gitops `specs/ci-oidc-federation.spec.md`.

`CIProvider.idp_alias` is the desired (spec) alias to adopt; `CIProvider.status.idp_alias` SHALL surface the Keycloak IdP alias the control plane actually created or adopted (e.g. `github-actions`, `gitlab-ci`). When `idp_alias` is set, `status.idp_alias` SHALL equal it once the IdP is realized; when `idp_alias` is unset, `status.idp_alias` SHALL carry the derived alias.

`CIProvider.status.conditions` SHALL be a read-only list of conditions that the control plane writes. Each condition SHALL have `type`, `status` (`True`, `False`, or `Unknown`), `reason`, `message`, and `last_transition_time`, and the list SHALL hold at most one condition of each `type`. The control plane SHALL write the `BrokerOnlyExchange` condition ([`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md), PLAT-CITR-21). A condition SHALL NOT contain a secret or a token.

#### Scenario: PLAT-DATA-24.01 -- CIProvider Referenced by Multiple CITrusts

- GIVEN a `CIProvider` named `github-actions`
- WHEN two gateway owners each create a `CITrust` referencing it
- THEN both `CITrust` records SHALL reference the same `CIProvider`
- AND deleting one `CITrust` SHALL NOT delete the `CIProvider`
- AND the `CIProvider` SHALL only be deletable when no live `CITrust`, no `CITrust` whose revocation is pending ([`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md), PLAT-CITR-29), and no PlatformServiceAccount federated credential references it

#### Scenario: PLAT-DATA-24.02 -- CIProvider Issuer Immutable After Trust

- GIVEN a `CIProvider` with one or more `CITrust` records referencing it
- WHEN a PATCH request attempts to change `issuer` or `audience`
- THEN the API server SHALL reject the request with 422

#### Scenario: PLAT-DATA-24.03 -- Explicit idp_alias Selects the Adopted IdP

- GIVEN a `CIProvider` whose `forge` is `github` and whose `idp_alias` is set to `github-actions`
- WHEN the control plane reconciles it against a Keycloak that already holds the `github-actions` IdP
- THEN the control plane SHALL adopt the `github-actions` IdP named by `idp_alias`
- AND `status.idp_alias` SHALL be `github-actions`
- AND a `CIProvider` with `idp_alias` unset SHALL instead adopt the alias derived from `forge` and `issuer`

---

### Requirement: PLAT-DATA-25 -- CITrust

A `CITrust` wires a `CIProvider` to a single `Gateway` the caller manages (`gateway:owner` or `gateway:admin`, or `platform:admin`), declaring that any CI run whose OIDC token matches `subject` MAY exchange that token for an OpenShell access token scoped to that gateway's workspace. It is the self-service, tenant-owned replacement for operator-managed per-tenant Keycloak configuration: creating a `CITrust` is how a user "enables CI on their own gateway" with no stored secret, after the repository that the `subject` names is registered and verified (PLAT-DATA-38, PLAT-DATA-42; in the verification mode `observe` the verification is not required, PLAT-DATA-44). The per-gateway tenancy is authorized by the same `CanManageGatewayResources` check the other gateway-scoped ext kinds use; see `security/rbac-enforcement.spec.md` (SEC-RBAC-22).

A `CITrust` is an **importable Kind** (see "Declarative `.hypershell` Import", PLAT-DATA-11): a repository MAY declare its own keyless CI federation in `.hypershell` next to the `Gateway` it federates onto. It therefore carries the same nullable, read-only `repository_id` ownership mark the other importable Kinds carry (NULL when authored directly over REST or `hsctl apply`, set server-side to the originating `Repository` on import), and its `ci_provider_id` and `gateway_id` references are resolved by name on import. The import path's authorization - how a non-human importer satisfies the SEC-RBAC-22 per-gateway tenancy - is defined in [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) (PLAT-CITR-10) and `security/rbac-enforcement.spec.md` (SEC-RBAC-26).

`CITrust` fields:

| Field | Type | Description |
|---|---|---|
| `provider` | ref | The `CIProvider` whose issuer is trusted |
| `subject` | object | A forge-discriminated claim matcher (see below). Only tokens whose claims match SHALL be accepted |
| `gateway` | ref | The `Gateway` this CI may operate. The caller MUST be able to manage it (`gateway:owner` or `gateway:admin`, or `platform:admin`); see security below |
| `role` | string | The gateway role granted to the federated session. It SHALL NOT exceed the caller's own rights on the gateway |
| `registered_repository_id` | ref, read-only | The `Verified` `Repository` of the repository that `subject` names. Platform-managed (PLAT-DATA-42); separate from the import-ownership mark `repository_id`. Empty when the trust was written with no `Verified` `Repository` (PLAT-DATA-44, mode `observe`) and is not linked yet |

`CITrust.subject` is discriminated by the referenced `CIProvider.forge`:

| Forge | Required | Optional (tighter) |
|---|---|---|
| `github` | `repository` (`owner/name`) | `ref`, `environment`, `workflow_ref`, `ref_protected`, `events` |
| `gitlab` | `project_path` (`group/project`) | `ref`, `ref_protected`, `environment` |
| `forgejo` | `repository` | `ref` |

Every key is a string, except `ref_protected` (a boolean) and `events` (a list of
strings). `events` is the list of GitHub event names whose runs the trust accepts, for
example `push` or `issues` (see "Event rule" below). `environment` names the GitHub
Environment (GitLab: the environment) that the CI job must run in. On GitHub it is a
human approval gate when the Environment has required reviewers (`ci-trust-ext-api.spec.md`,
PLAT-CITR-26).

The same matcher, with the same keys, is the `subject` of a PlatformServiceAccount
federated credential (`platform-service-accounts.spec.md`, PLAT-PSA-24). The REST
representation carries `events` as the JSON array `subject.events`. The gRPC messages
and the database column carry it as `subject_events`. The gRPC field SHALL be a message
field with presence that wraps a list of strings, so that an absent key and an empty
list are different values. The gRPC `UpdateCITrust` flag `clear_subject_events` removes
the stored list. Only the declarative import SHALL set it (an import update replaces the
whole `subject`, PLAT-CITR-10). Any other update that sets it SHALL get
`InvalidArgument` and SHALL change nothing, the same way a REST `PATCH` cannot set
`subject.events` to `null`.

**Subject validation.** On every `CITrust` create, and on every update that changes
`subject` or `ci_provider_id`, over REST and over the import write path, the API server
SHALL validate `subject` against the `forge` of the referenced `CIProvider`. An update
that changes neither (for example the control plane's write of `status`, or a change
of `role` only) SHALL NOT validate `subject`, so that a `CITrust` stored before this
rule stays writable. It SHALL reject the write, with `400 Bad Request` over REST
and `InvalidArgument` over gRPC, when any of these holds. It SHALL check them in this
order and report the first one that holds:

1. `subject` sets a key that the table above does not list for that forge, for
   example `workflow_ref` or `events` for a `gitlab` provider, or `events` for a
   `forgejo` provider. The REST `reason` SHALL start with
   `field_not_supported_by_provider:` and name the key. The gRPC message SHALL start
   with `field_not_supported_by_provider`.
2. `events` contains `pull_request_target`. The REST `reason` SHALL start with
   `event_not_allowed:`, and the gRPC message SHALL start with `event_not_allowed`. No
   setting, role, or caller SHALL allow this event (`ci-trust-ext-api.spec.md`,
   PLAT-CITR-17 step 2).
3. `subject` lacks the forge's required key, sets a string key to an empty value, or
   sets `events` to a value that is not a list of 1 to 20 distinct event names. An
   event name SHALL be 1 to 64 characters: lowercase ASCII letters, digits, and `_`,
   starting with a letter. The API server SHALL NOT keep its own list of GitHub
   events: every name of this form, other than `pull_request_target`, is accepted, so
   that a new GitHub event needs no HyperShell change.

A rejected write SHALL change nothing. The API server SHALL store `events` sorted in
ascending byte order, so that two lists with the same names in another order are the
same stored value. The same key rules, and the same reasons, apply to the `subject` of
every federated credential, which the API server validates on each import write
(PLAT-PSA-24, PLAT-PSA-28). These rules apply on every instance, whether or not the CI
token broker is configured (`ci-trust-ext-api.spec.md`, PLAT-CITR-19).

A REST `PATCH` that sets `subject.events` to a list SHALL replace the stored list. A
`PATCH` that omits it SHALL keep the stored list, as for the other subject keys. A
`PATCH` that sets `subject.events` to JSON `null` SHALL get `400 Bad Request` and SHALL
change nothing: no REST value removes a stored list, and a caller that wants the
default sets the default list. An import update
replaces the whole `subject` with the manifest's keys, so a manifest that omits `events`
clears the stored list (PLAT-CITR-10, PLAT-PSA-28).

**Claim matching.** A CI token SHALL match a `subject` only when every key the
`subject` sets equals the token claim of the same meaning: `repository`,
`project_path`, `ref`, and `environment` the claims of those names; `workflow_ref` the
GitHub `job_workflow_ref` claim (for example
`openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main`); and
`ref_protected` the `ref_protected` claim of GitHub and GitLab. `ref_protected` is a
boolean: `true` requires the claim to be `true`, and `false` requires it to be
`false`; the claim's string form `"true"` or `"false"` SHALL compare as the boolean.
Comparison of the other keys SHALL be exact and case-sensitive. A key the `subject` sets that the token lacks SHALL NOT
match. Except for the event rule below, a key the `subject` does not set SHALL NOT
restrict the match. The CI token broker (`ci-trust-ext-api.spec.md`, PLAT-CITR-17)
SHALL apply this one rule, including the event rule. In the API server, one matching
function SHALL implement the rule for both the `CITrust` path and the
federated-credential path, so that the two paths cannot match differently.

**Event rule.** For a `subject` of a `github` provider, a CI token SHALL match only when
its `event_name` claim is a string that is in the subject's `events` list. When the
`subject` does not set `events`, the list SHALL be the default `push`, `schedule`,
`workflow_dispatch`. The comparison SHALL be exact and case-sensitive. A token with no
`event_name` claim SHALL NOT match. Thus a trust or a federated credential that was
stored before `events` existed accepts only the default events at the broker. A
`subject` of a `gitlab` or `forgejo` provider has no event rule, because `events` is
not a key of those forges. The broker refuses a `pull_request_target` token of every
provider before it looks for a trust (PLAT-CITR-17, step 2).

The compiled Keycloak predicate of the direct exchange (`ci-trust-ext-api.transitional.spec.md`)
applies the key comparisons above, and does not apply the event rule. The direct
exchange of a stored trust therefore works as before wherever it still exists.

**Forge identity binding.** Names alone SHALL NOT authorize, because anyone can take the
name of a renamed or deleted repository or organization. The broker SHALL also require
the token's immutable forge identity to equal the recorded forge identity of the
trust's `Repository` (PLAT-DATA-37). In the verification mode `observe`
(PLAT-DATA-44), the broker SHALL apply this binding when the trust's `Repository` is a
non-deleted `Repository` with a recorded forge identity, and SHALL match by the
`subject` alone when there is none, as before verification. The binding compares: for GitHub, the `repository_id` claim equals
`forge_repository_id` and the `repository_owner_id` claim equals `forge_owner_id`; for
GitLab, the `project_id` claim and the `namespace_id` claim. The claims SHALL compare
as decimal strings. A token that lacks one of these claims SHALL NOT match. For a
`CITrust` the `Repository` is its registered `Repository` (PLAT-DATA-42), and for a
federated credential it is the importing `Repository` of the account (PLAT-PSA-27).
The IDs come only from that `Repository`: no `CITrust` or `PlatformServiceAccount`
write reads the forge, and no request or manifest sets them. The compiled Keycloak
predicate of the direct exchange (`ci-trust-ext-api.transitional.spec.md`) does not
apply this binding.

The audience is NOT a `CITrust` field; it is inherited, pinned, from the `CIProvider`. The control plane compiles `subject` into an immutable claim predicate and derives the forge-namespaced workspace (`gh-<owner>` for GitHub, `gl-<namespace>` for GitLab) so identities cannot collide across forges or tenants.

The control plane realizes a `CITrust` as: a scoped Keycloak claim-to-workspace mapper, a token-exchange permission from the shared federation client onto the gateway audience, and a gateway RBAC binding granting `role` in the derived workspace. No raw credential or `Secret` is rendered. The realization contract is in [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md).

`CITrust.status` SHALL surface `exchange_endpoint` (the URL of the HyperShell CI token broker, PLAT-CITR-06 and PLAT-CITR-17), `workspace` (the derived workspace), and `workflow_hint` (the exact CI snippet the tenant pastes to mint and exchange the token).

#### Scenario: PLAT-DATA-25.01 -- CITrust on an Owned Gateway

- GIVEN a `CIProvider` named `github-actions`
- AND a `Gateway` the caller owns
- AND a `Verified` `Repository` for `https://github.com/myorg/myrepo` (PLAT-DATA-42)
- WHEN the caller creates a `CITrust` referencing both with `subject.repository = myorg/myrepo`
- THEN the control plane SHALL realize the scoped token-exchange mapping and gateway RBAC binding
- AND `status.workspace` SHALL be `gh-myorg`
- AND `status.workflow_hint` SHALL contain a runnable CI snippet

#### Scenario: PLAT-DATA-25.02 -- CITrust on an Unmanaged Gateway Rejected

- GIVEN a `Gateway` the caller can neither own nor administer (no `gateway:owner`, `gateway:admin`, or `platform:admin`)
- WHEN the caller creates a `CITrust` referencing it
- THEN the API server SHALL reject the request with 403

#### Scenario: PLAT-DATA-25.03 -- CITrust Role Cannot Exceed Caller Rights

- GIVEN a caller whose rights on the target `Gateway` are below `role`
- WHEN the caller creates a `CITrust` requesting that `role`
- THEN the API server SHALL reject the request with 403

#### Scenario: PLAT-DATA-25.04 -- Tighter GitHub matchers

- GIVEN a `github` `subject` with `repository: openshift-online/hypershell`, `workflow_ref: openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main`, and `ref_protected: true`
- WHEN a CI token of that repository carries that `job_workflow_ref` and `ref_protected` `"true"`
- THEN the token SHALL match
- AND a token of the same repository with another `job_workflow_ref`, or with `ref_protected` `"false"`, SHALL NOT match

#### Scenario: PLAT-DATA-25.05 -- Subject key of another forge is rejected

- GIVEN the `CIProvider` `gitlab-cee` has `forge` `gitlab`
- WHEN a caller who manages gateway `gw-a` creates a `CITrust` for `gitlab-cee` and `gw-a` whose `subject` sets `project_path` and `workflow_ref`
- THEN the API server SHALL return `400 Bad Request`
- AND no `CITrust` SHALL be created
- AND a `CITrust` for a `github` provider whose `subject` has no `repository` SHALL get the same `400` response

#### Scenario: PLAT-DATA-25.06 -- An update that does not change the subject is not validated

- GIVEN a `CITrust` stored before subject validation, for a `forgejo` provider, whose `subject` sets `repository` and `environment`
- WHEN the control plane writes only its `status`, or a caller changes only its `role`
- THEN the write SHALL succeed
- AND an update that changes its `subject` SHALL return `400 Bad Request` (REST) or `InvalidArgument` (gRPC) and SHALL change nothing

#### Scenario: PLAT-DATA-25.07 -- Listed events are stored sorted

- GIVEN a caller who manages gateway `gw-a`, and the `github` `CIProvider` `github-actions`
- WHEN the caller creates a `CITrust` for `github-actions` and `gw-a` whose `subject` sets `repository` `acme/app` and `events` `[workflow_run, issues, push]`
- THEN the write SHALL succeed
- AND a read of the trust SHALL return `subject.events` `[issues, push, workflow_run]`

#### Scenario: PLAT-DATA-25.08 -- pull_request_target cannot be listed

- GIVEN a caller who manages gateway `gw-a`, and the `github` `CIProvider` `github-actions`
- WHEN the caller creates a `CITrust` whose `subject` sets `repository` `acme/app` and `events` `[push, pull_request_target]`
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `event_not_allowed:`
- AND no `CITrust` SHALL be created
- AND the same request from a `platform:admin` SHALL get the same response

#### Scenario: PLAT-DATA-25.09 -- events is a GitHub key only

- GIVEN the `CIProvider` `gitlab-cee` has `forge` `gitlab`, and the `CIProvider` `forgejo-ci` has `forge` `forgejo`
- WHEN a caller who manages gateway `gw-a` creates a `CITrust` for `gitlab-cee` whose `subject` sets `project_path` and `events` `[push]`
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `field_not_supported_by_provider:` and names `events`
- AND a `CITrust` for `forgejo-ci` whose `subject` sets `events` SHALL get the same response
- AND over gRPC both writes SHALL get `InvalidArgument` whose message starts with `field_not_supported_by_provider`

#### Scenario: PLAT-DATA-25.10 -- Invalid event lists

- GIVEN a caller who manages gateway `gw-a`, and the `github` `CIProvider` `github-actions`
- WHEN the caller creates a `CITrust` whose `subject.events` is `[]`, has 21 names, lists `push` twice, or contains `Push` or `pull-request`
- THEN each write SHALL return `400 Bad Request` and SHALL change nothing
- AND a list that contains the name `merge_group` SHALL be accepted, although no HyperShell list names that event

#### Scenario: PLAT-DATA-25.11 -- Event rule at the broker

- GIVEN a Ready `CITrust` of a `github` provider whose `subject` sets `repository` `acme/app` and `events` `[issues]`, and a second Ready `CITrust` for the same repository on another gateway with no `events`
- WHEN CI tokens of `acme/app` with each `event_name` below are posted to the broker for each trust's gateway
- THEN for the first trust, `issues` SHALL match, and `push` and a token with no `event_name` SHALL NOT match
- AND for the second trust, `push`, `schedule`, and `workflow_dispatch` SHALL match, and `issues`, `issue_comment`, `pull_request`, `workflow_run`, and a token with no `event_name` SHALL NOT match

#### Scenario: PLAT-DATA-25.12 -- A REST PATCH of the event list

- GIVEN a `CITrust` of a `github` provider whose `subject` sets `repository` `acme/app` and `events` `[issues]`, on gateway `gw-a` that the caller manages
- WHEN the caller sends a `PATCH` whose `subject.events` is `[push, issues]`
- THEN a read of the trust SHALL return `subject.events` `[issues, push]`
- AND a later `PATCH` that changes only `role` SHALL keep `subject.events` `[issues, push]`
- AND a `PATCH` whose `subject.events` is `null` SHALL return `400 Bad Request` and SHALL change nothing

### Requirement: PLAT-DATA-42 -- CITrust Requires a Verified Repository

In the verification mode `enforce` (PLAT-DATA-44), every `CITrust` SHALL be anchored to
a `Verified` `Repository`, so that CI trust exists only for a repository that proved
control of its registration (PLAT-DATA-38). In the mode `observe`, a `CITrust` write
needs no `Verified` `Repository`, and the trust reports what `enforce` would block.

**Repository lookup.** On every `CITrust` create, and on every update that changes
`subject` or `ci_provider_id`, over REST and over the import write path, the API
server SHALL find the `Verified` `Repository` whose repository path (PLAT-DATA-10,
"Normalized URL") equals `subject.repository` (forges `github` and `forgejo`) or
`subject.project_path` (forge `gitlab`), compared ASCII case-insensitively, and whose
`provider` equals the `forge` of the referenced `CIProvider`. The API server SHALL make
this lookup after the tenancy check (SEC-RBAC-22, SEC-RBAC-26) and the subject
validation of PLAT-DATA-25. When there is none:

- in `enforce`, the API server SHALL refuse the write: over REST with
  `400 Bad Request` whose `reason` starts with `repository_not_registered:` and names
  the subject's repository, and over gRPC with `FailedPrecondition` whose message
  starts with `repository_not_registered`. A refused write SHALL change nothing;
- in `observe`, the API server SHALL accept the write and store an empty
  `registered_repository_id`.

An update that changes neither `subject` nor `ci_provider_id` (for example a status
write, or a change of `role` only) SHALL NOT make the lookup and SHALL keep the stored
link.

**Registered repository.** The API server SHALL store the found `Repository` as the
trust's `registered_repository_id`. Only this rule and "Link on verification" below
SHALL set it. The API server SHALL ignore a client value, and no request or manifest
sets it. It is separate from `repository_id`, the import-ownership mark of PLAT-DATA-11:
an imported trust has both, and they can name different `Repository` records.

**Link on verification.** When a `Repository` moves to `Verified` (PLAT-DATA-38), the
API server SHALL, in the same transaction, set `registered_repository_id` to that
`Repository` for each non-deleted `CITrust` that has an empty
`registered_repository_id` and that the lookup above would find for that `Repository`
(the same repository path, compared ASCII case-insensitively, and the same provider).
This is the backfill of the trusts that were stored before this rule, or written in
`observe`, in both modes. It SHALL NOT change a trust whose `registered_repository_id`
is set, also when it names a deleted `Repository`.

**Registration state.** The REST and gRPC representations of a `CITrust` SHALL carry
`registered_repository_id` (empty when there is none) and the read-only fields
`repository_registration` and `enforce_would_block`, which the API server computes at
read time:

| `repository_registration` | Condition |
| --- | --- |
| `verified` | `registered_repository_id` names a `Repository` in the state `Verified` |
| `repository_not_verified` | `registered_repository_id` names a non-deleted `Repository` in another state |
| `repository_not_registered` | `registered_repository_id` is empty, or names a deleted `Repository` |

`enforce_would_block` SHALL be empty when `repository_registration` is `verified`, and
otherwise SHALL be a list with the one value of `repository_registration`. In both modes
it shows that the broker of an instance in `enforce` refuses the trust.

**Broker.** In `enforce`, the CI token broker SHALL match a `CITrust` only when its
`repository_registration` is `verified` and the token's forge identity equals the
recorded forge identity of its registered `Repository` (PLAT-DATA-25, "Forge identity
binding"). In every other case the broker SHALL return the same `403` as for every
other refusal (`ci-trust-ext-api.spec.md`, PLAT-CITR-17). A trust whose `Repository`
becomes `Unverified` stays stored and is refused until the `Repository` is `Verified`
again. A trust whose `Repository` is deleted stays stored and is refused until an
update that changes `subject` or `ci_provider_id` finds a `Verified` `Repository`. In
`observe`, the broker SHALL NOT refuse a trust because of its `repository_registration`,
and applies the forge identity binding as PLAT-DATA-25 defines for that mode.

Only the `github` provider is supported for a `Repository` (PLAT-DATA-37), so in
`enforce` a `CITrust` for a `gitlab` or `forgejo` `CIProvider` cannot be written until
that provider is supported.

#### Scenario: PLAT-DATA-42.01 -- A trust records its verified repository

- GIVEN the `Verified` `Repository` R1 with `url` `https://github.com/acme/app`, the `github` `CIProvider` `github-actions`, and a gateway `gw-1` that user-a owns
- WHEN user-a creates a `CITrust` for `github-actions` and `gw-1` with `subject.repository` `Acme/App`
- THEN the API server SHALL create it with `registered_repository_id` R1 and `repository_registration` `verified`

#### Scenario: PLAT-DATA-42.02 -- A trust for an unregistered repository is refused

- GIVEN an instance in the verification mode `enforce`, no `Verified` `Repository` for `acme/other`, and only the `Pending` `Repository` R2 for it
- WHEN user-a creates a `CITrust` on `gw-1` with `subject.repository` `acme/other`
- THEN the API server SHALL return `400 Bad Request` whose `reason` starts with `repository_not_registered:`
- AND no `CITrust` SHALL be created

#### Scenario: PLAT-DATA-42.03 -- An imported trust for an unregistered repository is refused

- GIVEN an instance in the verification mode `enforce`, the `Verified` `Repository` R1 whose `.hypershell` root declares a `Gateway` and a `CITrust` with `subject.repository` `acme/other`, and no `Verified` `Repository` for `acme/other`
- WHEN the import writes the `CITrust`
- THEN the API server SHALL return `FailedPrecondition` whose message starts with `repository_not_registered`
- AND no `CITrust` SHALL be created

#### Scenario: PLAT-DATA-42.04 -- A role change keeps the stored link

- GIVEN an instance in the verification mode `enforce`, and a `CITrust` stored before this rule, with no `registered_repository_id`
- WHEN its gateway owner changes only its `role`
- THEN the write SHALL succeed and `repository_registration` SHALL stay `repository_not_registered`
- AND an update that changes its `subject` to a repository with no `Verified` `Repository` SHALL return `400 Bad Request` whose `reason` starts with `repository_not_registered:`

#### Scenario: PLAT-DATA-42.05 -- A trust of an unverified repository is refused by the broker

- GIVEN an instance in the verification mode `enforce`, and a `CITrust` whose registered `Repository` R1 became `Unverified`
- WHEN a caller reads the trust, and a CI run of R1's repository posts a matching token to the broker
- THEN the trust SHALL have `repository_registration` `repository_not_verified` and `enforce_would_block` `[repository_not_verified]`
- AND the broker SHALL return `403 Forbidden` with `ci_token_rejected`

#### Scenario: PLAT-DATA-42.06 -- The broker requires the recorded forge identity

- GIVEN a `CITrust` for `acme/app` whose registered `Repository` has `forge_repository_id` `123` and `forge_owner_id` `456`
- WHEN a CI run posts a token with `repository` `acme/app` and `repository_id` `789`, or with `repository_owner_id` `999`, or with no `repository_id` claim
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`, in `observe` and in `enforce`

#### Scenario: PLAT-DATA-42.07 -- Observe accepts a trust with no verified repository

- GIVEN an instance in the verification mode `observe`, no `Verified` `Repository` for `acme/other`, and the gateway `gw-1` that user-a owns
- WHEN user-a creates a `CITrust` on `gw-1` with `subject.repository` `acme/other`, and the import of the import holder of `acme/app` writes a `CITrust` with `subject.repository` `acme/other`
- THEN each write SHALL succeed with an empty `registered_repository_id`
- AND each trust SHALL have `repository_registration` `repository_not_registered` and `enforce_would_block` `[repository_not_registered]`

#### Scenario: PLAT-DATA-42.08 -- A trust is linked when its repository verifies

- GIVEN a `CITrust` with `subject.repository` `acme/app` and no `registered_repository_id`, stored before this rule or written in `observe`
- AND the `Pending` `Repository` R1 for `https://github.com/acme/app`
- WHEN a matching observation makes R1 `Verified`
- THEN the trust SHALL have `registered_repository_id` R1, `repository_registration` `verified`, and an empty `enforce_would_block`, in the same transaction

#### Scenario: PLAT-DATA-42.09 -- A linked trust is not linked again

- GIVEN a `CITrust` whose `registered_repository_id` names the deleted `Repository` R0 for `acme/app`
- WHEN the `Repository` R2 for `acme/app` becomes `Verified`
- THEN the trust SHALL keep `registered_repository_id` R0 and report `repository_not_registered`

#### Scenario: PLAT-DATA-42.10 -- Observe does not refuse a trust for its registration

- GIVEN an instance in the verification mode `observe` with the CI token broker configured
- AND the `CITrust` T1 for `acme/app` with no `registered_repository_id`, and the `CITrust` T2 whose registered `Repository` is `Unverified` with `forge_repository_id` `123` and `forge_owner_id` `456`
- WHEN a CI run of `acme/app` posts a token whose claims match `subject` of each trust, with `repository_id` `123` and `repository_owner_id` `456`
- THEN the broker SHALL accept the token for T1 and for T2
- AND a token for T2 with `repository_id` `789` SHALL get `403 Forbidden` with `ci_token_rejected`
- AND on an instance in `enforce` the broker SHALL refuse the token for T1 and for T2

---

### Requirement: PLAT-DATA-28 -- PlatformGatewayPolicy

`PlatformGatewayPolicy` SHALL be a standalone, top-level, platform-scoped extension
resource holding one admission rule set expressed as forbid-only Cedar plus
user-facing metadata. It carries no tenant secret. It is authored only by the
`platform-policy:admin` role (or `platform:admin`), not by `gateway:creator` or any
gateway role; see [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
(SEC-RBAC-30). Its behavior, validation, enforcement mode, defaults, denial text,
and the display renderer are specified in
[`platform-gateway-policy.spec.md`](./platform-gateway-policy.spec.md) (PLAT-PGP-01..24).

`PlatformGatewayPolicy` fields:

| Field | Type | Description |
|---|---|---|
| `name` | string | Stable identifier shown to users and used as the Cedar `@id` attribution (PLAT-PGP-14) |
| `description` | string | Administrator-facing description |
| `target` | object | `all` gateways, or a selector over gateway ids, with an explicit `exclude` list (PLAT-PGP-01). Visible only to `platform-policy:admin` and `fleet:reader` (SEC-RBAC-31) |
| `enforcement_mode` | string | `audit` or `enforce`. A new policy is stored as `audit` regardless of the request (PLAT-PGP-01); the effective mode is the stricter of this and the global toggle (PLAT-PGP-06) |
| `user_message` | string | Text shown in the denial reason and the UI. Must not contain secrets (PLAT-PGP-14). Externalized for localization in the console |
| `documentation_url` | string | Link to more information shown with the rule |
| `cedar` | text | One or more Cedar `forbid` statements, validated at write time (PLAT-PGP-04) |
| `built_in` | bool | `true` for a seeded built-in policy (for example the e2e enforcement canary, PLAT-PGP-20). A built-in policy SHALL NOT be deletable over the API |
| `status` | jsonb | Server-owned status. Holds no per-gateway entries: per-gateway rollout entries live in `platform_gateway_policy_gateway_status` (PLAT-DATA-35). The API representation adds the validation result, the rollout counts computed from that table (`status.rollout`, PLAT-PGP-22), and the 24-hour audit-finding counts |

The `cedar` text SHALL contain only `forbid` statements and SHALL validate against
the HyperShell Cedar schema; the API server SHALL reject a write that fails
write-time validation (PLAT-PGP-04).

#### Scenario: PLAT-DATA-28.01 -- Policy Stored With Forbid-Only Cedar and Metadata

- GIVEN a `platform-policy:admin` creates a policy with valid forbid-only Cedar, a target, a `user_message`, and a `documentation_url`
- WHEN the API server stores it
- THEN the record SHALL persist the Cedar text and the metadata
- AND `enforcement_mode` SHALL be `audit` regardless of the create request value

#### Scenario: PLAT-DATA-28.02 -- Built-In Policy Not Deletable

- GIVEN a seeded policy with `built_in` true
- WHEN any caller requests its deletion
- THEN the API server SHALL refuse the delete

---

### Requirement: PLAT-DATA-29 -- PlatformPolicySettings Singleton

`PlatformPolicySettings` SHALL be a platform-wide singleton holding the global
enforcement toggle `mode`, with value `audit` or `enforce` and default `audit`. It
sets the minimum enforcement mode for every `PlatformGatewayPolicy` (PLAT-PGP-06).
Only `platform-policy:admin` (or `platform:admin`) SHALL read-write the toggle; every
change SHALL be audit-logged (SEC-RBAC-30, SEC-RBAC-12). The default `audit` SHALL be
the value when no setting row has been written.

The singleton SHALL also hold the fleet defaults the api-server accepted
(PLAT-PGP-08) as read-only, server-populated fields: `defaults` (`cpu_request`,
`cpu_limit`, `memory_request`, `memory_limit` as written, and the normalized
`cpu_request_millis`, `cpu_limit_millis`, `memory_request_bytes`,
`memory_limit_bytes`), `defaults_accepted_at`, and `defaults_refusal` (empty unless a
configured change is refused). They SHALL be stored in the `platform_policy_settings`
row, SHALL be carried by the REST resource and by the gRPC
`PlatformPolicySettings` message the control plane watches, and SHALL NOT be
changeable through `PATCH`, whose body accepts only `mode`; a body carrying other
fields SHALL be rejected.

#### Scenario: PLAT-DATA-29.01 -- Default Is Audit

- GIVEN no administrator has changed the toggle
- WHEN the toggle is read
- THEN its `mode` SHALL be `audit`

#### Scenario: PLAT-DATA-29.02 -- Only the Policy Admin Changes the Toggle

- GIVEN a caller without `platform-policy:admin` or `platform:admin`
- WHEN the caller changes the toggle
- THEN the API server SHALL reject it with 403

#### Scenario: PLAT-DATA-29.03 -- Fleet Defaults Are Read-Only Server Fields

- GIVEN the api-server accepted fleet defaults from its configuration
- WHEN the settings are read over REST or gRPC
- THEN they SHALL carry the accepted defaults with their normalized values and the refusal reason
- AND a `PATCH` that also sends `defaults` SHALL be rejected with 400 and SHALL leave the accepted defaults unchanged

---

### Requirement: PLAT-DATA-30 -- PolicyAuditFinding Storage

`PolicyAuditFinding` SHALL be stored in a `policy_audit_findings` table recording, per
event: `id` (the sidecar-generated idempotency key), `occurred_at`, `gateway_id`
(indexed with `occurred_at`), `policy_names` (a text array with a GIN index for
per-policy queries), `bundle_revision`, `principal_subject`, `operation` (for example
`CreateSandbox` or `ResumeSandbox`), `outcome` (`would_reject` or
`would_add_defaults`), and `request_summary` (jsonb of normalized values only). A row
SHALL store no denial text. Rows SHALL be pruned after a configurable retention (30
days by default). Access SHALL follow SEC-RBAC-31: `platform-policy:admin` and
`fleet:reader` read all findings; a gateway user reads the findings of their own
gateway only.

#### Scenario: PLAT-DATA-30.01 -- Findings Are Idempotent on the Sidecar Event Id

- GIVEN the same finding event id is written twice
- WHEN both are stored
- THEN the table SHALL hold one row for that id

#### Scenario: PLAT-DATA-30.02 -- Findings Are Pruned After Retention

- GIVEN a finding older than the configured retention
- WHEN the pruning job runs
- THEN the row SHALL be deleted
- AND the last-24-hours counts shown in policy status SHALL be computed from the remaining rows

---

### Requirement: PLAT-DATA-35 -- PolicyGatewayStatus Storage

Per-gateway policy rollout entries (PLAT-PGP-22) SHALL be stored in a
`platform_gateway_policy_gateway_status` table with one row per policy and gateway:

| Column | Type | Description |
|---|---|---|
| `policy_id` | text | The policy. Part of the primary key. Foreign key to the policies table with `ON DELETE CASCADE` |
| `gateway_id` | text | The gateway. Part of the primary key and indexed on its own. Foreign key to the gateways table with `ON DELETE CASCADE` |
| `condition` | text | `Applied`, `Pending`, or `Unsupported` |
| `revision` | text | The bundle revision the control plane built for the gateway |
| `applied_revision` | text | The bundle revision the gateway's sidecar reported as applied |
| `effective_mode` | text | `audit` or `enforce` on that gateway (PLAT-PGP-06) |
| `message` | text | Control-plane message, for example the reason a gateway is `Unsupported` |
| `non_compliant_sandbox_count` | integer | The true total of running sandboxes on the gateway that do not comply with an enforced policy (PLAT-PGP-16), as the control plane wrote it. Not capped and not derived from `non_compliant_sandboxes` |
| `non_compliant_sandboxes` | text array | A sample of at most 20 of those sandbox names; it can hold fewer names than the count |
| `observed_at` | timestamptz | When the control plane observed the entry |
| `updated_at` | timestamptz | When the api-server last changed the row |

Gateways and policies are soft-deleted, so the foreign keys act only on a hard
delete. The api-server SHALL therefore also delete a gateway's rows in the same
transaction that soft-deletes the gateway row (GTW-DEL-11), and a policy's rows in
the same transaction that deletes the policy. Rollout counts (`status.rollout`,
PLAT-PGP-22) SHALL be computed from this table with a count grouped by `condition`,
joined to live gateways only.

The policy `status` column (PLAT-DATA-28) SHALL NOT hold per-gateway entries. A
migration SHALL move each existing entry from the `status` column into the table
when both its policy and its gateway are live, SHALL drop every entry whose
gateway or policy is not live, and SHALL remove the per-gateway map from the
`status` column. The migration SHALL be idempotent, follow the raw-SQL migration
rule (SDLC-CONF-02), and ship under a new migration id.

#### Scenario: PLAT-DATA-35.01 -- Gateway Delete Removes Its Rows From Every Policy

- GIVEN gateway G has rows for policies P1 and P2, and gateway H has a row for P1
- WHEN G is deleted
- THEN the rows for (P1, G) and (P2, G) SHALL be gone in the same transaction as G's soft delete
- AND the row for (P1, H) SHALL remain

#### Scenario: PLAT-DATA-35.02 -- The Migration Drops Entries of Deleted Gateways

- GIVEN a policy whose `status` column holds 487 per-gateway entries, of which 16 name live gateways
- WHEN the migration runs
- THEN the table SHALL hold exactly 16 rows for that policy, one for each live gateway
- AND the policy's `status` column SHALL no longer hold per-gateway entries
- AND running the migration again SHALL change nothing

#### Scenario: PLAT-DATA-35.03 -- Counts Include Only Live Gateways

- GIVEN a policy with 4 `Applied` rows and 1 `Pending` row, where the `Pending` row's gateway was soft-deleted without its row being removed
- WHEN the policy is read
- THEN `status.rollout` SHALL report `applied` 4, `pending` 0, and `total` 4

### Requirement: PLAT-DATA-36 -- Gateway Creator Fields

A Gateway response SHALL carry two read-only creator fields. The API server SHALL compute them at read time and SHALL NOT store them on the Gateway. The get, list, create, and update responses SHALL compute them by the same rule. No caller SHALL be able to set either field; they are outside the write allowlist of PLAT-DATA-23.

The creator is the user of the oldest live `gateway:owner` binding of the gateway, ordered by the binding's creation time and then by binding ID. This is the same owner that the billing-owner rule selects (`web-console/cost-dashboard.spec.md`). When that owner's binding is revoked, the creator becomes the user of the next-oldest live `gateway:owner` binding.

| Field | Type | Content |
| --- | --- | --- |
| `created_by` | string | The display name of the creator. For a human user, the username. For the account user of a PlatformServiceAccount, the current `name` of that PlatformServiceAccount (`platform-service-accounts.spec.md`). Absent when the gateway has no live `gateway:owner` binding. |
| `created_by_service_account_id` | string | The ID of the PlatformServiceAccount when the creator is its account user. Absent when the creator is a human user or there is no creator. |

The API server SHALL read the PlatformServiceAccount name from the PlatformServiceAccount record that the account user belongs to, not from the username or display name of the account user record. A rename of the PlatformServiceAccount SHALL therefore show in `created_by` on the next read.

A deleted PlatformServiceAccount holds no live binding (`platform-service-accounts.spec.md`, PLAT-PSA-13), so it is never the creator. The creator of a gateway it created is the next-oldest live owner.

Sort and search SHALL use the same display name. A gateway list sorted by `created_by` SHALL order by the `created_by` value, then by gateway ID ascending, before pagination. Where the gateway list search matches the creator (`web-console/architecture.spec.md`, WEB-ARCH-02), it SHALL match the `created_by` value, so a search for a PlatformServiceAccount name finds the gateways that account created.

#### Scenario: PLAT-DATA-36.01 -- Human creator

- GIVEN user-a created `gw-alpha` and is still its oldest owner
- WHEN a caller reads `gw-alpha`
- THEN `created_by` SHALL be the username of user-a
- AND `created_by_service_account_id` SHALL be absent

#### Scenario: PLAT-DATA-36.02 -- PlatformServiceAccount creator

- GIVEN the PlatformServiceAccount `fleet-bot` created `gw-auto` and is still its oldest owner
- WHEN a caller reads or lists `gw-auto`
- THEN `created_by` SHALL be `fleet-bot`
- AND `created_by_service_account_id` SHALL be the ID of `fleet-bot`
- AND `created_by` SHALL NOT be the username of the account user

#### Scenario: PLAT-DATA-36.03 -- Renamed PlatformServiceAccount

- GIVEN `fleet-bot` created `gw-auto`
- WHEN an owner renames `fleet-bot` to `release-bot`
- THEN the next read of `gw-auto` SHALL return `created_by` `release-bot`
- AND `created_by_service_account_id` SHALL be unchanged

#### Scenario: PLAT-DATA-36.04 -- Sort and search use the account name

- GIVEN `fleet-bot` created `gw-auto`, and users `alice` and `zoe` created `gw-a` and `gw-z`
- WHEN a `platform:admin` lists gateways sorted by `created_by` ascending
- THEN the order SHALL be `gw-a`, `gw-auto`, `gw-z`
- AND a gateway list search for `fleet-bot` by the `platform:admin` SHALL return `gw-auto`

#### Scenario: PLAT-DATA-36.05 -- Deleted PlatformServiceAccount

- GIVEN `fleet-bot` created `gw-auto`, and user-a was later granted `gateway:owner` on `gw-auto`
- WHEN `fleet-bot` is deleted
- THEN the next read of `gw-auto` SHALL return the username of user-a in `created_by`
- AND `created_by_service_account_id` SHALL be absent

---

## API Reference

### Standard kinds - `/api/hypershell/v1/`

| Method | Path | Operation |
|--------|------|-----------|
| GET/POST | `/gateways` | List/Create |
| GET/PATCH/DELETE | `/gateways/{id}` | Get/Update/Delete |
| GET | `/gateways/{gateway_id}/sandbox_events` | Read recent sandbox Events for one gateway (REST only; see `gateway-sandbox-events.spec.md`) |
| GET/POST | `/gateways/{gateway_id}/service_accounts` | List/Create gateway OpenShellGatewayServiceAccounts |
| GET/DELETE | `/gateways/{gateway_id}/service_accounts/{service_account_id}` | Get/Delete an OpenShellGatewayServiceAccount |
| POST | `/gateways/{gateway_id}/service_accounts/{service_account_id}/revoke` | Permanently revoke an OpenShellGatewayServiceAccount |
| GET/POST | `/managed_clusters` | List/Create |
| GET/PATCH/DELETE | `/managed_clusters/{id}` | Get/Update/Delete |
| POST | `/managed_clusters/registration` | Self-register spoke; idempotent on (oidc_subject, name); updates last_seen_at on every call |
| GET | `/gateways/{gateway_id}/effective_policies` | Read the policies, fleet defaults, global mode, and audit findings that apply to one gateway (PLAT-PGP-19). Targets and exclusions are masked from gateway users (SEC-RBAC-31) |

### ADLC extension kinds - `/api/hypershell/ext/`

| Method | Path | Operation |
|--------|------|-----------|
| GET/POST | `/agent_runtimes` | List/Create |
| GET/PATCH/DELETE | `/agent_runtimes/{id}` | Get/Update/Delete |
| GET/POST | `/sandbox_templates` | List/Create |
| GET/PATCH/DELETE | `/sandbox_templates/{id}` | Get/Update/Delete |
| GET/POST | `/provider_specs` | List/Create |
| GET/PATCH/DELETE | `/provider_specs/{id}` | Get/Update/Delete |
| GET/POST | `/provider_bindings` | List/Create |
| GET/PATCH/DELETE | `/provider_bindings/{id}` | Get/Update/Delete |
| GET/POST | `/inference_routes` | List/Create |
| GET/PATCH/DELETE | `/inference_routes/{id}` | Get/Update/Delete |
| GET/POST | `/secret_sources` | List/Create |
| GET/PATCH/DELETE | `/secret_sources/{id}` | Get/Update/Delete |
| GET/POST | `/repositories` | List/Create |
| GET/PATCH/DELETE | `/repositories/{id}` | Get/Update (`secret_source_id` only)/Delete (no `gateway:creator` needed, PLAT-DATA-41) |
| POST | `/repositories/{id}/verify` | Request a verification now, at most once per minute for each `Repository` (PLAT-DATA-43) |
| GET/POST | `/ci_providers` | List/Create |
| GET/PATCH/DELETE | `/ci_providers/{id}` | Get/Update/Delete |
| GET/POST | `/ci_trusts` | List/Create |
| GET/PATCH/DELETE | `/ci_trusts/{id}` | Get/Update/Delete |
| GET/POST | `/platform_gateway_policies` | List/Create (authored by `platform-policy:admin`, SEC-RBAC-30) |
| GET/PATCH/DELETE | `/platform_gateway_policies/{id}` | Get/Update/Delete (a `built_in` policy cannot be deleted, PLAT-DATA-28) |
| POST | `/platform_gateway_policies/evaluate` | Validate and evaluate a draft policy without saving it (PLAT-PGP-21) |
| GET | `/platform_gateway_policies/{id}/gateways` | List the policy's per-gateway rollout entries, paginated, with server-joined gateway names (PLAT-PGP-23) |
| GET | `/platform_gateway_policies/{id}/findings` | List the policy's audit findings, paginated (PLAT-PGP-21) |
| GET | `/platform_gateway_policies/enforcement_impact` | Read the impact summary of the global enforcement toggle (PLAT-PGP-24) |
| GET | `/platform_gateway_policies/{id}/enforcement_impact` | Read the impact summary of one policy's mode change (PLAT-PGP-24) |
| GET/PATCH | `/platform_policy_settings` | Read the singleton (toggle and read-only accepted fleet defaults); update the global enforcement toggle (PLAT-DATA-29) |

## CLI Reference (`hsctl`)

The `hsctl` CLI mirrors the REST API 1-for-1 except where a feature explicitly defines a REST-only endpoint. Gateway sandbox Events are REST only in version 1 (`gateway-sandbox-events.spec.md`); they have no `hsctl` command.

### API ↔ CLI Mapping

#### Gateways

| REST API | `hsctl` Command | Status |
|---|---|---|
| `GET /api/hypershell/v1/gateways` | `hsctl list gateways` | ✅ implemented |
| `GET /api/hypershell/v1/gateways/{id}` | `hsctl get gateway <id>` | ✅ implemented |
| `POST /api/hypershell/v1/gateways` | `hsctl create gateway --name <n> (--cluster-id <c> \| [--placement-selector <label>]... [--placement-exclude-selector <label>]...) [--dedicated-route] [--dry-run]` (name + placement + the create-only `dedicated_route` request, per PLAT-DATA-23 / PLAT-DATA-26; `--dedicated-route` requires the `gateway:dedicated-route-creator` role; the placement flags submit the late-bound shape, and `--cluster-id` submits the pinned shape but is accepted-yet-hidden from `--help` as a nudge toward the placement surface, see [`hsctl-placement.spec.md`](hsctl-placement.spec.md) CLI-PLC-05) | ✅ implemented |
| `PATCH /api/hypershell/v1/gateways/{id}` | `hsctl update gateway <id> --name <n>` (PLAT-DATA-23) | 🔲 planned |
| `PATCH /api/hypershell/v1/gateways/{id}` with `service_discovery_enabled` | `hsctl update gateway <id> --service-discovery-enabled=<true\|false>` (owner or administrator of a `managed` Gateway; the field is sent only when the flag is given; OSG-SVCX-20) | 🔲 planned |
| `GET /api/hypershell/v1/services` | `hsctl list services [--gateway <name-or-id>]`, alias `hsctl list apps` (OSG-SVCX-20) | 🔲 planned |
| `GET /api/hypershell/v1/gateways/{id}/services` | -- (console; the CLI uses the `gateway` filter of `GET /services`, OSG-SVCX-20) | 🔲 planned |
| `GET /api/hypershell/v1/gateways/{id}/services/{service_id}` | `hsctl get service <service-id>` (OSG-SVCX-20) | 🔲 planned |
| `PATCH /api/hypershell/v1/gateways/{id}/services/{service_id}` | `hsctl update service <service-id> --authentication <required\|public> [--confirm-public]` (OSG-SVCX-20) | 🔲 planned |
| `POST /api/hypershell/v1/gateways/{id}/services/restart` | -- (console only; OSG-SVCX-17) | 🔲 planned |
| `POST /api/hypershell/v1/gateways/{id}/services/cutover` | `hsctl update gateway <id> --service-routing=direct --confirm-cutover` (transitional; owner or administrator of a `managed` Gateway with legacy routing; OSG-SVXT-02, OSG-SVXT-06) | 🔲 planned |
| `DELETE /api/hypershell/v1/gateways/{id}` | `hsctl delete gateway <id>` | ✅ implemented |
| `PATCH /api/hypershell/v1/gateways/{id}` with `target_bundle` | `hsctl update gateway <id> --target-bundle <bundle>[#<token>]` (`platform:admin` only; `current` on clusters without a bundle name; PLAT-DATA-33) | ✅ implemented |
| `GET /api/hypershell/v1/gateways/{gateway_id}/sandbox_events` | -- | planned (REST only; see [`gateway-sandbox-events.spec.md`](gateway-sandbox-events.spec.md)) |

#### OpenShellGatewayServiceAccounts

| REST API | `hsctl` Command | Status |
|---|---|---|
| `GET /api/hypershell/v1/gateways/{gateway_id}/service_accounts` | `hsctl list serviceAccounts --gateway-id <gateway_id>` | ✅ implemented |
| `GET /api/hypershell/v1/gateways/{gateway_id}/service_accounts/{id}` | `hsctl get serviceAccount <id> --gateway-id <gateway_id>` | ✅ implemented |
| `POST /api/hypershell/v1/gateways/{gateway_id}/service_accounts` | `hsctl create serviceAccount --gateway-id <gateway_id> --name <n> --role <role> [--expires-in <duration>]` (`role`: `openshell-user` or `openshell-admin`) | ✅ implemented |
| `POST /api/hypershell/v1/gateways/{gateway_id}/service_accounts/{id}/revoke` | `hsctl revoke serviceAccount <id> --gateway-id <gateway_id>` | ✅ implemented |
| `DELETE /api/hypershell/v1/gateways/{gateway_id}/service_accounts/{id}` | `hsctl delete serviceAccount <id> --gateway-id <gateway_id>` | ✅ implemented |

#### Managed Clusters

| REST API | `hsctl` Command | Status |
|---|---|---|
| `GET /api/hypershell/v1/managed_clusters` | `hsctl list managedClusters` | ✅ implemented |
| `GET /api/hypershell/v1/managed_clusters/{id}` | `hsctl get managedCluster <id>` | ✅ implemented |
| `POST /api/hypershell/v1/managed_clusters` | `hsctl create managedCluster --name <n> --api-server-url <url> --kubeconfig-secret <s>` | ✅ implemented; the record is an inert placeholder because no control plane serves a manually created record and gateways may not reference it (see `managed-cluster-registration.spec.md`) |
| `PATCH /api/hypershell/v1/managed_clusters/{id}` | `hsctl update managedCluster <id> [--status <s>]` | 🔲 planned |
| `DELETE /api/hypershell/v1/managed_clusters/{id}` | `hsctl delete managedCluster <id>` | ✅ implemented |

#### RBAC

| REST API | `hsctl` Command | Status |
|---|---|---|
| `GET /api/hypershell/v1/roles` | `hsctl list roles` | ✅ implemented |
| `GET /api/hypershell/v1/roles/{id}` | `hsctl get role <id>` | ✅ implemented |
| `POST /api/hypershell/v1/roles` | `hsctl create role --name <n> [--permissions <json>]` | ❌ not served: roles are built-in and read-only; the API server registers only the two `GET` routes, so the generated `hsctl create role` command fails |
| `GET /api/hypershell/v1/role_bindings` | `hsctl list roleBindings` | ✅ implemented |
| `GET /api/hypershell/v1/role_bindings/{id}` | `hsctl get roleBinding <id>` | ✅ implemented |
| `POST /api/hypershell/v1/role_bindings` | `hsctl create roleBinding --role-id <r> --scope <s> [--user-id <u>]` | ✅ implemented |
| `DELETE /api/hypershell/v1/role_bindings/{id}` | `hsctl delete roleBinding <id>` | ✅ implemented |
| `GET /api/hypershell/v1/gateways/{gateway_id}/access` | `hsctl list gatewayAccess --gateway-id <gateway_id> [--role <owner\|admin\|user>] [--search <q>]` | planned (see [`gateway-access-management.spec.md`](gateway-access-management.spec.md) GTW-ACC-03) |
| `POST /api/hypershell/v1/gateways/{gateway_id}/access` | `hsctl create gatewayAccess --gateway-id <gateway_id> --user <username> --role <owner\|admin\|user>` | planned (GTW-ACC-04) |
| `PATCH /api/hypershell/v1/gateways/{gateway_id}/access/{user_id}` | `hsctl update gatewayAccess <user_id> --gateway-id <gateway_id> --role <owner\|admin\|user>` | planned (GTW-ACC-05) |
| `DELETE /api/hypershell/v1/gateways/{gateway_id}/access/{user_id}` | `hsctl delete gatewayAccess <user_id> --gateway-id <gateway_id>` | planned (GTW-ACC-06) |
| `GET /api/hypershell/v1/gateways/{gateway_id}/access/directory` | -- (web console only) | planned Keycloak realm user search (GTW-ACC-09); serves the "Add users" picker, no CLI command |

The gateway access facade is a gateway-scoped, enriched projection over the `role_bindings` resource above: `owner` grants write `gateway:owner` bindings, `admin` grants write `gateway:admin` bindings, and `user` grants write `gateway:viewer` bindings. Only owners may assign, change, or revoke the owner tier; a gateway always keeps at least one owner (last-owner protection). A role change (`PATCH .../access/{user_id}`) mutates the backing `RoleBinding`'s `role_id` in place within one transaction (emitting a `RoleBinding` `UPDATED` event), rather than delete-then-create; the generic `role_bindings` REST resource above remains create/delete-only, and this in-place update is an internal facade/service operation. Granting access to a Keycloak realm user with no existing `User` record pre-provisions one (upsert keyed on `username`) after resolving the user against the realm directory; the public users API remains read-only (see [`registered-users.spec.md`](registered-users.spec.md)).

#### Users

| REST API | `hsctl` Command | Status |
|---|---|---|
| `GET /api/hypershell/v1/users` | `hsctl list users` | ✅ implemented |
| `GET /api/hypershell/v1/users/{id}` | `hsctl get user <id>` | ✅ implemented |
| `POST /api/hypershell/v1/users` | `hsctl create user --name <n> [--email <e>] [--external-id <id>]` | ✅ implemented |

#### Repositories (ext)

| REST API | `hsctl` Command | Status |
|---|---|---|
| `GET /api/hypershell/ext/repositories` | `hsctl list repositories` | ✅ implemented |
| `GET /api/hypershell/ext/repositories/{id}` | `hsctl get repository <id>` | ✅ implemented, with the registration guidance of PLAT-DATA-45 ([`hsctl-repository-verification.spec.md`](hsctl-repository-verification.spec.md), CLI-RVER-01) |
| `POST /api/hypershell/ext/repositories` | `hsctl create repository --name <n> --url <url> --provider <p> [--secret-source-id <s>] [--default-branch <b>] [--import-path <path>]` | 🔲 planned |
| `PATCH /api/hypershell/ext/repositories/{id}` | `hsctl update repository <id> --secret-source-id <s>` | 🔲 planned |
| `DELETE /api/hypershell/ext/repositories/{id}` | `hsctl delete repository <id>` | 🔲 planned |
| `POST /api/hypershell/ext/repositories/{id}/verify` | `hsctl verify repository <id>` | ✅ implemented ([`hsctl-repository-verification.spec.md`](hsctl-repository-verification.spec.md), CLI-RVER-02) |

The Extension kind resource commands above (including `hsctl list repositories`
and `hsctl get repository <id>`, where `get` renders the read-only `status`) are
hand-written and registered through `extgroup`, not produced by the CLI generator;
their contract is in [`hsctl-extension-commands.spec.md`](hsctl-extension-commands.spec.md).

#### Auth & Context

| Operation | `hsctl` Command | Status |
|---|---|---|
| Authenticate (browser PKCE) | `hsctl login --url <url> --issuer-url <issuer>` | ✅ implemented |
| Authenticate (device flow) | `hsctl login --no-browser --url <url> --issuer-url <issuer>` | ✅ implemented |
| Authenticate (static token) | `hsctl login --token-file <path> --url <url>` | ✅ implemented |
| Log out | `hsctl logout` | ✅ implemented |
| Identity | `hsctl whoami` | ✅ implemented |
| Config get | `hsctl config get <key>` | ✅ implemented |
| Config set | `hsctl config set <key> <value>` | ✅ implemented |

### `hsctl apply` - Declarative Resource Management

`hsctl apply` reconciles Gateways and infrastructure from declarative YAML files, mirroring `kubectl apply` semantics.

#### Supported Kinds

| Kind | Fields applied | Status |
|---|---|---|
| `Gateway` | `name`, and exactly one of `cluster_id` (pinned) or `placement` (late-bound selector). A manifest that declares any platform-managed field (`image`, `supervisor_image`, `server_dns_names`, `oidc`, `route`, `external_dns`, `tls_mode`, `service_type`, `credential_driver`, `dev_build`, `dev_build_metadata`) is rejected, per PLAT-DATA-23 - a `.hypershell` import is a non-privileged writer | ✅ implemented |
| `ManagedCluster` | `name`, `kubeconfig_secret`, `api_server_url` | ✅ implemented; placement metadata is the registration-owned `capabilities` set, which `hsctl apply` cannot write |
| `AgentRuntime` | `name`, `gateway_id`, `sandbox_template_id`, `repository_id`, `selector`, `cron`, `coordinator_image`, `concurrency_policy`, `login_refresh_seconds`, `parameters` (optional `cluster_id`, derived from the Gateway when omitted) | 🔲 planned |
| `SandboxTemplate` | `name`, `image`, `name_prefix`, `policy` | 🔲 planned |
| `ProviderSpec` | `name`, `category`, `capability`, `profile` | 🔲 planned |
| `Repository` | `name`, `url`, `provider`, `secret_source_id`, `default_branch`, `import_path` | 🔲 planned |
| `PlatformServiceAccount` | None | Refused before any request: only the `.hypershell` import writes this Kind ([`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md), PLAT-PSA-26) |

#### `-f` - File or Directory

```sh
hsctl apply -f <file>               # apply a single YAML file
hsctl apply -f <dir>                # apply all *.yaml files in the directory (non-recursive)
hsctl apply -f -                    # read from stdin
```

Each file may contain one or more YAML documents separated by `---`. Documents with unrecognized `kind` values are skipped with a warning.

Apply behavior per resource:
- **Gateway**: if a gateway with matching `name` exists, `PATCH` it. Otherwise, `POST` to create it.
- Similar upsert logic for all other resource types.

Output (default - one line per resource):

```
gateway/api-gw-us-east created
gateway/api-gw-eu-west configured
managedCluster/eks-us-east-1 unchanged
```

With `-o json`: JSON array of all applied resources.

#### `-k` - Kustomize Directory

```sh
hsctl apply -k <dir>                # build kustomization in <dir> and apply the result
```

Builds and applies HyperShell resources from a Kustomize directory. The `-k` flag renders the kustomization IN-PROCESS through the shared `pkg/kustomize` library (the exported `Build` in `components/cli`, the same implementation the control plane's `RepositoryReconciler` uses), then applies each resource using the same reconciliation logic as `-f`. It does NOT shell out to an external `kustomize` binary; no `kustomize` binary needs to be installed or on PATH.

##### Security Features

The implementation includes the following security constraints:

1. **No Arbitrary Plugin Execution**: The shared library builds with alpha plugins disabled to prevent execution of arbitrary plugins.

2. **Load Restrictions**: The library restricts local file loading to the kustomize root (root-only load restriction). Note that remote bases referenced via git or http URLs in `kustomization.yaml` are not blocked by this restriction.

3. **No Secret Leakage**: The command does not print secret values. Only resource status (created/configured/unchanged) is displayed.

##### Kustomize Schema

The kustomization schema is standard Kubernetes Kustomize:

```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization

resources:           # relative paths to YAML files or directories included in this build
  - gateway.yaml
  - cluster.yaml
  - release.yaml

bases:               # (deprecated - use resources instead) other kustomization directories to include
  - ../../base

patches:             # strategic-merge or JSON patches applied after resource collection
  - path: gateway-patch.yaml
    target:
      kind: Gateway
      name: api-gateway
```

Patches use **strategic merge** by default: scalar fields overwrite, maps merge, sequences replace.

##### Directory Structure Example

```
.hypershell/
├── base/
│   ├── kustomization.yaml
│   ├── gateway.yaml
│   ├── cluster.yaml
│   └── release.yaml
└── overlays/
    ├── dev/
    │   ├── kustomization.yaml
    │   └── patches/
    ├── staging/
    │   ├── kustomization.yaml
    │   └── patches/
    └── prod/
        ├── kustomization.yaml
        └── patches/
```

##### Error Handling

The command provides clear error messages for common issues:

- **Missing Directory**: `Error: kustomize directory not found: /nonexistent`
- **Missing kustomization.yaml**: `Error: no kustomization.yaml or kustomization.yml found in ./empty-dir/`
- **Invalid Kustomize Content**: `Error: kustomize build failed: <detailed error from the shared kustomize library>`

Build and validation errors identify source files and return non-zero exit codes.

##### Reconciliation Behavior

The `-k` flag uses the same reconciliation semantics as `-f`:

- If a resource with the same name exists, it is updated (PATCH)
- If a resource does not exist, it is created (POST)
- Resources are applied in the order they appear in the kustomize output
- Unsupported kinds are skipped with a warning (does not fail the command)

##### Requirements

- No external `kustomize` binary is required; rendering is in-process through the shared `pkg/kustomize` library (`components/cli`), which is also consumed by the control plane's `RepositoryReconciler` so CLI and server render identically.

#### Examples

```sh
## Apply the full base configuration
hsctl apply -f .hypershell/base/

## Apply the prod overlay (resolves base + patches)
hsctl apply -k .hypershell/overlays/prod/

## Apply a single gateway file
hsctl apply -f gateways/api-gateway.yaml

## Dry-run: show what would change without applying
hsctl apply -k .hypershell/overlays/staging/ --dry-run

## Pipe from stdin
cat gateway.yaml | hsctl apply -f -
```

#### Flags

| Flag | Description | Status |
|---|---|---|
| `-f <path>` | File, directory, or `-` for stdin. Mutually exclusive with `-k`. | ✅ implemented |
| `-k <dir>` | Kustomize directory. Mutually exclusive with `-f`. | ✅ implemented |
| `--dry-run` | Print what would be applied without making API calls. | ✅ implemented |
| `-o json` | JSON output (array of applied resources). | ✅ implemented |

#### Status column

| Output | Meaning |
|---|---|
| `created` | Resource did not exist; POST succeeded. |
| `configured` | Resource existed; PATCH applied one or more changes. |
| `unchanged` | Resource existed and matched desired state; no API call made. |
| `dry-run` | Dry-run mode; resource would be applied (with `-o json` only). |

### Global Flags

| Flag | Description |
|---|---|
| `--insecure` | Skip TLS certificate verification (`hsctl login`; saved in the CLI configuration) |
| `-o json` | JSON output (most `get`/`create` commands) |
| `-o wide` | Wide table output |
| `--limit <n>` | Max items to return (default: 100) |

### Authentication Context

The CLI stores credentials and context in `~/.config/hypershell/config.json` (or `HYPERSHELL_CONFIG` env var override). The config holds the API server URL, OIDC issuer URL, client ID, access token, and refresh token.

```sh
# Interactive login (opens browser via PKCE)
hsctl login --url https://api.example.com --issuer-url https://keycloak.example.com/realms/hypershell

# Headless login (device flow -- prints a URL and code, polls until complete)
hsctl login --no-browser --url https://api.example.com --issuer-url https://keycloak.example.com/realms/hypershell

hsctl list gateways
hsctl create gateway --name api-gateway --placement-selector provider/aws
```


## Design Decisions

| Decision | Rationale |
|----------|-----------|
| KSUID for all IDs | Sortable, globally unique, no coordination required |
| Secret references (not inline secrets) | Keeps secrets in K8s Secrets, not in the database |
| Gateway-agnostic capability model | Provider driver names and credential env var conventions are implementation details of the gateway backend. Keeping them out of the API allows the controller to support multiple gateway implementations without API changes. |
| ProviderSpec as a reusable top-level resource | The same GitHub App or Vertex AI project configuration is shared by multiple agent types. Centralizing it avoids duplication and makes rotation (e.g., new App installation ID) a single change. |
| SandboxTemplate as a reusable top-level resource | Sandbox base image and policy evolve independently of which agents use them. Shared templates reduce blast radius when updating a sandbox image digest. |
| SecretSource holds durable material, realized as OpenShell providers | A `SecretSource` holds long-lived material (a GitHub App PEM, a Vertex SA key), not a usable credential; the control plane reads it cluster-local and realizes an OpenShell provider from it; OpenShell owns rotation for its native strategies and the bounded control-plane GitHub rotator owns it for GitHub App credentials. Rendering a raw credential `Secret` is wrong because an inert `Secret` forces whoever rendered it to rotate it (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)). |
| SecretSource material optional; late-binding reference | A `.hypershell` import declares credentials by name before any Gateway exists, yet the destination Vault is only known after cluster assignment. Making the material optional lets a reference-only `SecretSource` be a valid state; the material is uploaded later directly into the assigned cluster's local Vault, and the agent realizes its providers via a `SecretPending` condition with no hub staging store (see [`agent-secret-late-binding.spec.md`](./agent-secret-late-binding.spec.md)). |
| SecretSource purpose enum for env var wiring | Requiring operators to spell out every env var binding is error-prone and duplicates knowledge that the controller already has from the purpose. The enum collapses this to a single semantic declaration. |
| AgentWorkspace 1:1 with AgentRuntime | Workspaces are the gateway's isolation primitive. Sharing a workspace between agent types would mix their provider bindings and inference routes, defeating isolation. One-to-one ownership makes lifecycle management unambiguous. |
| InferenceRoute capped at one per AgentWorkspace | A workspace has one active LLM at a time. Multiple routes would require the sandbox to select one, introducing configuration the agent author must manage. The controller updates the route atomically on any model change. |
| login_refresh_seconds on AgentRuntime, not SandboxTemplate | Login renewal is a coordinator concern (CronJob lifecycle), not a sandbox policy concern. Embedding it on the AgentRuntime where the coordinator schedule lives keeps it co-located with the fields it relates to. |
| No ManifestWork: controller applies cluster resources directly | The controller has direct cluster API access via in-cluster credentials, the same mechanism used for gateway infrastructure. ManifestWork would add an OCM dependency without architectural benefit. |
| No bootstrap Job: controller realizes gateway-side objects via OpenShell's existing API | Gateway-side workspace, members, and provider objects are realized by the controller through OpenShell's existing provisioning API (the operations the `openshell` CLI drives) in its normal reconcile loop, co-located with existing gateway database provisioning logic, rather than a bespoke gateway gRPC contract. An idempotent imperative Job on the cluster would tie provisioning to a specific OpenShell CLI version. |
| Repository as a reusable top-level ext resource | A registered repo plus its provider credential is referenced by many agent runtimes and read by the declarative import. Centralizing it keeps credential rotation and `.hypershell` discovery a single registration, not per-runtime config. |
| Repository credential via OPTIONAL SecretSource FK | Reuses the existing abstract secret store model (Vault/AWS/Kubernetes) and the control plane's read-only store access, keeping provider material out of the database and consistent with every other credential in the platform. For a GitHub `Repository` the stored material is the durable App PEM; the `RepositoryReconciler` mints the short-lived installation token from it rather than storing a static token. The FK is OPTIONAL: a public repository needs no credential and is read anonymously, so requiring a `secret_source_id` would block registering a public repository. `SecretSource` ownership stays with `AgentRuntime` (a `Repository`-scoped `SecretSource` would have no cluster to late-bind a Vault to), so the public case is solved by making the `Repository` credential optional, not by loosening `SecretSource`. For verification the credential only raises the anonymous rate limit, because only a public repository can verify (PLAT-DATA-37). |
| Public repositories only, with a recorded forge identity | Verification and import read the repository anonymously, so only a public repository can prove control of its registration without a HyperShell credential on the forge. A private repository would need a read-only HyperShell forge App, which is deferred. The forge identity (`forge_repository_id`, `forge_owner_id`) is recorded once, when the API server accepts the `Repository`, because a repository or organization name can be freed and taken by another user. CI trust and imported accounts take the IDs from their `Repository`, so no other write reads the forge (PLAT-DATA-37). |
| Registration is proved by a challenge file on the default branch | `Repository` registration is the anchor of all CI trust (PLAT-DATA-42), so the registrant alone cannot be enough. Any `gateway:creator` can start a registration, and only a user who can change the repository's default branch can verify it. URL uniqueness applies only among `Verified` registrations, so a squatter's `Pending` registration blocks nobody and, in the mode `enforce`, expires after 14 days. The owners come from the file, not from the registrant. A lost proof stops the import but prunes nothing, so a mistaken edit does not delete resources (PLAT-DATA-38, PLAT-DATA-39). |
| A registration is visible only to its registrant, its owners, and a `platform:admin` | A registration tells who owns a repository and how far its verification got. That is the information of the registrant and the owners, not of every user: every user who signs in gets `gateway:creator` through the realm default role (SEC-RBAC-13), so a rule for every caller that passes the gate would show it to everyone. Gateways follow the same rule (GTW-ACC-08). The registrant sees a `Pending` registration, which has no owners yet, so that the registrant can follow the guidance. A hidden registration gives `404` on get and is filtered in the database query, so `total` and the pages count only visible rows (PLAT-DATA-41). |
| Owners from the file are validated; only the credential reference changes after create | The owners of a registration get rights on it (PLAT-DATA-41), so an owner SHALL be a person in the realm directory and not a PlatformServiceAccount user, as for an imported account (PLAT-PSA-27). An entry with no valid owner verifies nothing (`NoValidOwner`). `default_branch` and `import_path` select content only for the legacy import (PLAT-DATA-44), so they are set at create only; owners `PATCH` only `secret_source_id`. A delete needs no `gateway:creator`, because the owners come from the repository, not from HyperShell roles (PLAT-DATA-10, PLAT-DATA-39, PLAT-DATA-41). |
| A verification request instead of a shorter drift re-check | A commit makes no `Repository` event, and a shorter re-check of every registration would use up the anonymous forge rate limit. A request that the owners or the registrant send, at most once per minute for each `Repository`, gives a fast first verification at a bounded forge cost (PLAT-DATA-43). |
| Verification runs per instance in `observe` or `enforce` | Instances get a new release through normal promotion, but only some of them are ready for the verification rules. In `observe` (the default) every part of verification works and the status shows what `enforce` would block, but nothing is blocked, so an instance keeps working as before verification on the new release with no new setting. `enforce` applies the rules in full. The grace period of each existing registration starts at the first run in `enforce`, not at the migration, so that an instance that moves to `enforce` later still gets 14 days. An absent setting disables only its feature; only a set but invalid value stops the API server (PLAT-DATA-44). |
| One import holder for each repository | URL uniqueness applies only among `Verified` registrations, so several registrations of one repository can exist. Only one of them imports as before verification, the `Verified` one or else the oldest open one, so that two registrations never import and prune the same content and the self-trust check of PLAT-PSA-27 has one `Repository` for each repository (PLAT-DATA-44, "Import source"). |
| The control plane reads; the API server decides | The control plane has the forge access and reads the registration file, and the API server owns the state machine, the challenge, and the uniqueness transaction. The control plane reports what it read (PLAT-DATA-40), and the API server matches the entry and applies the transition. Thus the challenge goes only to the registrant and the owners, and the state machine has one owner that API server tests cover. |
| A pull request is shown only when it adds the entry, and never verifies | A pull request is not a proof of control: anyone can open one, also from a fork. It is shown only to help the user merge the change that verifies the registration. A pull request that only mentions the public `challenge_id` could put a decoy link on the registration, so the API server shows a pull request only when its registration file holds an entry with the registration's challenge and `repository_id`, builds the link from the recorded repository and the number, and clients show the title and the author as plain text (PLAT-DATA-40, "Pull request detection"). |
| Imported resources record their source commit | Each imported resource carries the commit that it came from (`source_commit_sha`), and for an import at a verified commit the API server accepts a write only at the `verified_commit_sha` of the `Repository`. Thus the proof and the imported content come from one commit, and an operator can trace each imported resource to that commit (PLAT-DATA-11, "Source commit"). |
| Imported resources record their source file | The web console and `hsctl` tell a user to change an imported resource in its repository. The import already reads the file of each resource, so it records the path (`source_path`) from the kustomize origin annotation, next to the commit, and clients link to the file at that commit and to its edit page on the default branch. The links come only from the `Repository` representation and the two fields, and only a caller who can read the `Repository` gets them, so no client follows a URL that a manifest supplies, and a link shows no more of a registration than the caller can read (PLAT-DATA-11, "Source path" and "Source links"; PLAT-DATA-41). |
| AgentRuntime.selector as a label list (match-any) | Declarative repository scanning needs no repository script. A simple label list is enough to express "scan these items" (e.g. `agent/reviewable`); an item matching any label yields one sandbox from the runtime's SandboxTemplate. Requires `repository_id`. |
| Declarative `.hypershell` import over script invocation | Rendering declared Kustomize YAML into the API is safer and more predictable than executing scripts found in an arbitrary repo. Imported resources are owned and pruned by the Repository (reconcile, don't create-or-skip). |
| `.hypershell` import hosted by the control plane, not the api-server | The import must read each `Repository`'s `secret_source_id` credential and read the `.hypershell` root over the GitHub API. The control plane has read-only secret-store access (`pkg/secretstore`) and the platform GitHub App credential; the api-server has no store read access and reads no repository content (it reads only the public repository metadata of PLAT-DATA-37). Hosting the import in the control plane places it where the credential read and repository access already live and removes the in-process-secret-resolution blocker. The import is the single bounded control-plane path that writes API desired state (over the gRPC write path, `Repository`-scoped), scoped to create/update/prune of `Repository`-owned ext resources. The api-server's only secret role is a write-only POST endpoint that stores the submitted value in the secret store and its reference (a `SecretSource`) in the database. |
| Import reads the subtree over the GitHub API and renders in-memory; one shared kustomize library | The control-plane runtime image ships no `git` / `kustomize` / `hsctl` binary and no writable disk, so the `RepositoryReconciler` reads only the `.hypershell` root over the GitHub API (no clone, no checkout, no PVC) and renders it in memory. Rendering SHALL use the shared `pkg/kustomize` `Build` in `components/cli` (desired state, to be built), consumed by exactly two callers, `hsctl` and the `RepositoryReconciler`, so there is exactly one kustomize implementation and CLI and server render identically. The `GatewayReconciler` is not a consumer: it renders the gateway workload through Helm. `hsctl apply -k` is refactored off its external-`kustomize`-binary shell-out onto this same package. The accepted trade-off is admitting the kustomize Go library (a library, not a binary or `Job`) into the control-plane module - a deliberate reversal of the earlier "no kustomize in control plane" decision. |
