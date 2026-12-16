# OpenShell Gateway Specification

**Date:** 2026-08-05
**Status:** Draft
**Related:** `control-plane.spec.md` - CP reconciliation patterns; `data-model.spec.md` - Gateway kind definition; `security/gateway-rbac-policy.spec.md` - gateway RBAC
**Skill:** `skills/build/full-stack-pipeline/` - wave-based implementation pipeline
**Upstream:** [OpenShell Helm Chart](https://github.com/NVIDIA/OpenShell/tree/main/deploy/helm/openshell) - gateway Helm chart, `server.externalDbSecret` pattern; [OpenShell OIDC User Authentication](https://docs.nvidia.com/openshell/latest/kubernetes/access-control#oidc-user-authentication)

### Sub-Specifications

This specification covers core provisioning. Domain-specific concerns are defined in dedicated sub-specs:

| Sub-Spec | Scope |
|---|---|
| [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) | TLS certificate management via cert-manager, SAN management, cert rotation, capability-selected sandbox destination CA trust |
| [`openshell-gateway-oidc.spec.md`](./openshell-gateway-oidc.spec.md) | OIDC authentication, role validation, gateway.toml injection |
| [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) | External connectivity: Gateway API (GRPCRoute + BackendTLSPolicy), route discovery |
| [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md) | Per-gateway PostgreSQL provisioning from the mounted admin credential Secret, admin TLS `verify-full` and tenant TLS `require`, credential security, cleanup |
| [`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md) | Credential storage driver selection (Vault by default, Kubernetes Secrets, KEK-encrypted DB), convention addressing, serving-CA propagation, fail-closed behavior, RBAC, TOML generation |
| [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md) | Automated per-gateway Keycloak OIDC client provisioning, RBAC-driven role assignment, visibility scoping |
| [`openshell-gateway-console.spec.md`](./openshell-gateway-console.spec.md) | Per-gateway Gateway Console (OpenShell dashboard) with an oauth2-proxy sidecar, deployed when the gateway has a route |

---

## Purpose

The control plane SHALL provision and reconcile OpenShell gateway deployments in dedicated, API-assigned namespaces through a fully API-driven model. The API server persists Gateway resources in PostgreSQL. The control plane discovers Gateway resources via the same gRPC watch stream used for all other resources and reconciles them into Kubernetes gateway deployments.

This specification covers core gateway provisioning. OIDC, TLS, routing, and database concerns are defined in dedicated sub-specs (see table above).

- **Core Provisioning** - Gateway as API resource, GatewayReconciler, shared kustomize library, Helm chart values, config validation, kustomize overlays, gateway deployment resources, failure handling
- **Keycloak Integration** - Automated per-gateway OIDC client provisioning, RBAC-driven role assignment, visibility scoping (see [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md))
- **OpenShift-Specific** - SCC bindings, security context adjustments

---

## Architecture

### Flow

```
hsctl apply -k overlays/tenant-a/
    │  renders kustomization.yaml (Gateway and other HyperShell kinds)
    │  POST/PATCH each resource to API server
    ▼
API Server (PostgreSQL)
    │  authorizes via RBAC (caller must have gateway:creator role)
    │  persists Gateway resource, auto-provisions gateway:owner RoleBinding for the creator
    │  emits gRPC watch event
    ▼
Control Plane - GatewayReconciler (internal/reconciler/)
    │  receives Gateway ADDED/MODIFIED event
    │  provisions Keycloak OIDC client, assigns gateway:owner via OIDC Role Bridge (see keycloak spec)
    │  validates image, DNS names, TOML config
    │  creates the API-assigned namespace when absent
    │  applies gateway K8s manifests to that namespace
    ▼
Kubernetes (Deployment, Service, RBAC, certgen Job)
```

### Gateway Namespace Ownership

The API server assigns the Gateway namespace as `openshell-<id-hex-8>` before persistence and event publication, where the suffix is the lowercase hexadecimal encoding of 8 bytes from the Gateway KSUID's random payload. This produces a 26-character namespace (e.g., `openshell-a1b2c3d4e5f67890`) that fits comfortably within Kubernetes DNS label limits even when used as a component in longer derived names. Clients do not select or update it. The GatewayReconciler creates that namespace if it is absent and then uses the persisted value for all resources. Gateway renames do not change namespace.

### Relationship to the RepositoryReconciler

The `RepositoryReconciler` reconciles the `Repository` Kind: it reads the declared `.hypershell` subtree of a registered repository over the GitHub API and renders it in memory through the shared `pkg/kustomize` library, then upserts the importable resources it finds into the API server over the gRPC write path. The importable Kinds are defined canonically in [`data-model.spec.md`](./data-model.spec.md) ("Declarative `.hypershell` Import"); that set includes `kind: Gateway`. The `RepositoryReconciler` applies Gateway resources to the API server just like any other kind; it does NOT deploy them to a cluster. The `GatewayReconciler` then reconciles each Gateway resource into Kubernetes, rendering the gateway workload through Helm. There is exactly ONE git-to-API sync component, the `RepositoryReconciler`; it is the same component described as the declarative `.hypershell` import reconciler in [`control-plane.spec.md`](./control-plane.spec.md) and [`data-model.spec.md`](./data-model.spec.md), not a second, separate sync engine.

### Route Exposure Data Flow

```
External Client (openshell CLI)
    │  TLS/HTTP2 (ALPN-negotiated)
    ▼
Shared Gateway (admin-provisioned, openshift-ingress namespace)
    │  Terminates TLS with wildcard cert, negotiates HTTP/2 via ALPN
    │  GRPCRoute (in tenant namespace) matches on hostname, forwards to backendRef
    │  BackendTLSPolicy: re-encrypts to pod, verifies cert via CA
    ▼
openshell-gateway Service (ClusterIP :8080)
    │  gRPC/TLS (self-signed cert from openshell-server-tls Secret)
    ▼
openshell-gateway Pod
```

### Cluster Prerequisites

The following resources must exist on the cluster before the GatewayReconciler can operate. They are configuration prerequisites - the control plane does not create them.

1. **GatewayClass** - A GatewayClass matching the cluster's Gateway API controller (e.g. `openshift-default` on OpenShift, `cloud-provider-kind` on Kind). Must be created by an administrator.
2. **Gateway** - A shared Gateway resource with a wildcard TLS certificate (e.g. `*.openshell.example.com`), provisioned by an administrator. The `GATEWAY_API_GATEWAY_NAME` env var must be set to its name. See `deploy/openshift/infrastructure/GATEWAY-SETUP.md` for setup instructions including cert-manager configuration.
3. **cert-manager** - Required for TLS certificate lifecycle management. See [TLS spec](./openshell-gateway-tls.spec.md) and the "TLS Certificate Management via cert-manager" requirement below.

### Per-Tenant Route Resources (Managed by Control Plane)

For each gateway with `route` configuration, the control plane creates Gateway API resources in the tenant namespace that attach to the shared admin-provisioned Gateway:

1. **GRPCRoute** -- In the tenant namespace, with a cross-namespace parentRef to the shared Gateway:
   ```yaml
   apiVersion: gateway.networking.k8s.io/v1
   kind: GRPCRoute
   metadata:
     name: openshell-gateway
     namespace: <tenant-namespace>
   spec:
     parentRefs:
     - name: <GATEWAY_API_GATEWAY_NAME>
       namespace: <GATEWAY_API_GATEWAY_NAMESPACE>
       sectionName: grpc
     hostnames:
     - gw-<tenant-namespace>.<base-domain>
     rules:
     - backendRefs:
       - name: openshell-gateway
         port: 8080
   ```
   The explicit hostname ensures each tenant's GRPCRoute only matches its own subdomain under the wildcard Gateway listener.

3. **BackendTLSPolicy** - Enables TLS verification from the Gateway to the pod:
   ```yaml
   apiVersion: gateway.networking.k8s.io/v1
   kind: BackendTLSPolicy
   metadata:
     name: openshell-gateway
     namespace: <tenant-namespace>
   spec:
     targetRefs:
     - group: ""
       kind: Service
       name: openshell-gateway
     validation:
       caCertificateRefs:
       - group: ""
         kind: ConfigMap
         name: openshell-gateway-backend-ca
       hostname: openshell-gateway.<namespace>.svc.cluster.local
   ```

4. **CA ConfigMap** - Contains the gateway pod's CA certificate for BackendTLSPolicy:
   ```yaml
   apiVersion: v1
   kind: ConfigMap
   metadata:
     name: openshell-gateway-backend-ca
     namespace: <tenant-namespace>
   data:
     ca.crt: |
       <contents of openshell-server-tls Secret ca.crt>
   ```

### Gateway Ingress TLS Certificate

The shared Gateway terminates external TLS using a wildcard certificate for `*.<base-domain>`, issued by cert-manager. An administrator provisions the Gateway and its cert-manager Certificate as cluster infrastructure (see `deploy/openshift/infrastructure/GATEWAY-SETUP.md`).

- **Location:** cert-manager Certificate and Secret in the Gateway namespace (`GATEWAY_API_GATEWAY_NAMESPACE`, default `openshift-ingress`)
- The Certificate is an admin prerequisite -- it must be created alongside the shared Gateway before any tenant can be exposed externally
- All tenant GRPCRoutes attach to the single shared Gateway, which serves the wildcard certificate
- The wildcard private key stays in the Gateway namespace (an admin-only namespace) -- tenant namespace principals cannot access it

This avoids per-tenant certificate issuance for the ingress listener -- the `gw-<tenant-namespace>.<base-domain>` hostname is covered by the wildcard certificate. The control plane does not create or manage the Gateway-level TLS; it only creates per-tenant route resources (GRPCRoute, BackendTLSPolicy) that attach to the shared Gateway.

**Per-gateway exception:** a Gateway that opts in via `route.certificate` (see [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) § Per-Gateway Dedicated Route and Certificate) does not use the shared Gateway or the spoke wildcard. For that Gateway the control plane creates a per-tenant Gateway and a per-gateway cert-manager Certificate with exact + wildcard SANs, and manages both (see [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) § Per-Gateway External Certificate).

### Route TLS Strategy

The Gateway API approach uses HTTPS on the listener and BackendTLSPolicy for re-encryption:

1. **Client to Gateway.** The shared Gateway listener uses HTTPS (port 443) with a wildcard TLS certificate for `*.<base-domain>`. Clients connect via `https://` and HTTP/2 is negotiated through ALPN during the TLS handshake.
2. **Gateway to Pod.** BackendTLSPolicy instructs the Gateway to establish a TLS connection to the backend pod, verifying the pod's certificate against the CA in the `openshell-gateway-backend-ca` ConfigMap. The pod's TLS remains enabled (no `disableTls` needed). BackendTLSPolicy requires OpenShift 4.22+.
3. **Fallback.** If BackendTLSPolicy is not supported by the cluster's gateway controller, the control plane SHALL skip BackendTLSPolicy creation and log a warning. The gateway pod's TLS configuration would need to be disabled manually in this case.

### Route Hostname Convention

Gateway and GRPCRoute hostnames follow the pattern: `gw-<tenant-namespace>.<base-domain>`

Examples:
- `gw-openshell-a1b2c3d4e5f67890.apps-crc.testing`
- `gw-openshell-b9c8d7e6f5a43210.apps.cluster.example.com`

The `gw-` prefix produces a hostname that is a subdomain of `<base-domain>`. With the shortened 26-character namespace, the first DNS label (e.g., `gw-openshell-a1b2c3d4e5f67890` at 29 chars) is well within the 63-character DNS label limit, eliminating the need for truncation and hash suffixes. The shared Gateway's wildcard certificate for `*.<base-domain>` covers all tenant hostnames without requiring per-tenant certificate issuance.

---

## Requirements

### Requirement: OSG-CORE-01 -- Gateway as API Resource

Gateway SHALL be a first-class HyperShell resource kind, persisted in PostgreSQL and exposed via the REST API. Each Gateway declares an OpenShell gateway deployment with specific configuration, while the API server owns its namespace assignment.

#### Scenario: OSG-CORE-01.01 -- Create a Gateway via hsctl apply

- GIVEN a kustomize overlay containing a `gateway.yaml` that declares only the
  user-writable manifest fields (`name` + placement, per
  [`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-23; a direct create may also
  carry the create-only `dedicated_route` request flag, PLAT-DATA-26):
  ```yaml
  kind: Gateway
  name: openshell-gateway
  placement:
    selector:
      - provider/kind
  ```
- WHEN a user runs `hsctl apply -k overlays/tenant-a/`
- THEN the CLI SHALL render the kustomization and POST the Gateway resource to the API server
- AND the API server SHALL persist the Gateway in PostgreSQL
- AND the persisted Gateway SHALL have a unique namespace derived from its identifier
- AND the control plane SHALL provision the workload from its managed `image` default (the manifest declares no `image`)
- AND the API server SHALL emit a gRPC watch event for the new Gateway
- AND the GatewayReconciler SHALL receive the event and deploy gateway K8s resources to the assigned namespace

#### Scenario: OSG-CORE-01.02 -- Update a Gateway via overlay patch

- GIVEN a Gateway already exists for `tenant-a`
- AND a kustomize patch changes its `name`
- WHEN a user runs `hsctl apply -k overlays/tenant-a/`
- THEN the CLI SHALL PATCH the existing Gateway resource with the new `name`
- AND a manifest that instead changed a platform-managed field (for example `image`) SHALL be rejected, because the image is control-plane-managed (PLAT-DATA-23)

#### Scenario: OSG-CORE-01.03 -- Gateway namespace does not exist yet

- GIVEN a newly persisted Gateway whose API-assigned namespace does not exist
- WHEN the GatewayReconciler processes its creation event
- THEN the GatewayReconciler SHALL create the namespace
- AND it SHALL continue reconciling the Gateway resources in that namespace

---

### Requirement: OSG-CORE-02 -- Shared Kustomize Library

The kustomize rendering engine SHALL live in a single shared library package, `pkg/kustomize` in `components/cli`, exposing exported `Build` and `BuildYAML` functions. It SHALL be the ONLY kustomize implementation in the stack and SHALL be consumed by exactly two callers: `hsctl` (`hsctl apply`) and the `RepositoryReconciler` (the declarative `.hypershell` import reconciler in the control plane). The `GatewayReconciler` is NOT a consumer: it renders the gateway workload through Helm, not kustomize. The library SHALL render in-process through an in-memory filesystem and SHALL NOT shell out to an external `kustomize` binary.

#### Scenario: OSG-CORE-02.01 -- Shared library callers

- GIVEN the shared library is the `pkg/kustomize` package in `components/cli`, which the control-plane module imports
- WHEN a caller renders a kustomization root
- THEN `Build` SHALL take the caller's filesystem (on disk or in memory) and the root path, and SHALL return the rendered resources with bases resolved and strategic-merge patches applied
- AND `BuildYAML` SHALL return the same resources as a single multi-document YAML stream
- AND `hsctl apply -k` SHALL render through the shared library from the on-disk filesystem
- AND the `RepositoryReconciler` (the declarative `.hypershell` import reconciler) SHALL render through the same shared library from the fetched repository filesystem, so no second kustomize implementation exists

#### Scenario: OSG-CORE-02.02 -- Supported kinds

- GIVEN the shared kustomize library renders manifests
- THEN it SHALL return every rendered document, including `Gateway` documents, without filtering by kind
- AND `hsctl apply` SHALL apply only the HyperShell kinds it recognizes, including `Gateway`
- AND `hsctl apply` SHALL skip documents with unrecognized `kind` values with a warning
- AND `hsctl apply` SHALL refuse the whole input when a document has the `kind` `PlatformServiceAccount`, before any request (`platform-service-accounts.spec.md`, PLAT-PSA-26)

#### Scenario: OSG-CORE-02.03 -- Unit testability

- GIVEN the shared kustomize library
- THEN it SHALL be fully unit-testable without a running cluster or API server
- AND tests SHALL cover: base resolution, resource merging, strategic-merge patch semantics (scalar overwrite, map merge, sequence replace), `--dry-run` output, multi-document YAML, kind filtering, and error cases (missing bases, invalid YAML, circular references)

---

### Requirement: OSG-CORE-03 -- GatewayReconciler

The control plane SHALL include a GatewayReconciler in `internal/reconciler/` that watches Gateway resource events via the gRPC informer and reconciles them into Kubernetes gateway deployments.

#### Scenario: OSG-CORE-03.01 -- Gateway ADDED event

- GIVEN the GatewayReconciler receives a Gateway ADDED event
- WHEN the reconciler processes the event
- THEN it SHALL create the API-assigned namespace if it does not exist
- AND it SHALL validate the Gateway configuration (image reference, DNS names, TOML config)
- AND it SHALL apply all K8S resources needed for gateway provisioning to the namespace
- AND all resources SHALL carry the label `hypershell.redhat.io/managed-by=hypershell-control-plane`
- AND the reconciler SHALL use update-or-create semantics (SSA or equivalent)

#### Scenario: OSG-CORE-03.02 -- Gateway MODIFIED event

- GIVEN the GatewayReconciler receives a Gateway MODIFIED event
- WHEN the reconciler processes the event
- THEN it SHALL detect changes (image version, config, DNS names)
- AND it SHALL update the affected K8s resources
- AND the update SHALL be a rolling update for Deployments (zero downtime)

#### Scenario: OSG-CORE-03.03 -- Gateway DELETED event

- GIVEN the GatewayReconciler receives a Gateway DELETED event
- WHEN the reconciler processes the event
- THEN it SHALL delete the gateway's managed namespace, which removes the gateway's K8s resources inside it (OSG-NSGC-01)
- AND it SHALL leave the namespace in place when it lacks the management labels or this instance's `hypershell.redhat.io/instance` label (OSG-NSGC-01.03, OSG-NSGC-01.04)
- AND when it leaves the namespace in place, it SHALL delete only the resources in it labeled `hypershell.redhat.io/managed=true`, so other workloads in that namespace are not touched

#### Scenario: OSG-CORE-03.04 -- Validation failure

- GIVEN a Gateway resource with an invalid image reference or malformed TOML config
- WHEN the GatewayReconciler processes the event
- THEN it SHALL log a validation error with the Gateway name and assigned namespace
- AND it SHALL NOT apply any K8s resources
- AND it SHALL retry on the next reconciliation cycle

#### Scenario: OSG-CORE-03.05 -- Namespace creation fails

- GIVEN the GatewayReconciler receives a Gateway event whose assigned namespace does not exist
- WHEN namespace creation fails
- THEN reconciliation SHALL fail without applying namespaced resources
- AND it SHALL retry on the next reconciliation cycle

---

### Requirement: OSG-CORE-05 -- TLS Certificate Management via cert-manager

The GatewayReconciler SHALL use cert-manager for TLS certificate lifecycle management. cert-manager is a required cluster prerequisite. See [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) for full details.

**Why cert-manager:** cert-manager automates certificate lifecycle - issuance, renewal before expiry, and secret rotation - without operator intervention. cert-manager also integrates with external CAs (ACME, Vault, etc.) for production deployments.

**Cluster prerequisite:** cert-manager (v1.20+ recommended) must be installed cluster-wide by an administrator before gateways can use it.

**Coexistence with certgen job:** cert-manager handles TLS certificate lifecycle (issuance, renewal, rotation). The certgen job handles JWT key generation (`signing.pem`, `public.pem`, `kid` in the `openshell-gateway-jwt-keys` Secret). Both run: cert-manager creates TLS secrets, then certgen checks if they exist (skipping TLS) and only creates JWT keys. The certgen job remains in the deploy order for all gateways regardless of cert-manager availability.

---

### Requirement: OSG-CORE-06 -- Trusted CA Bundle Injection

Every gateway uses OIDC, so it needs to reach the identity provider's OIDC discovery endpoint over HTTPS. In environments where the IdP is exposed through an ingress controller with a non-public CA certificate (e.g., OpenShift CRC, private PKI), the gateway pod's default trust store will not include the required CA and OIDC initialization will fail.

The control plane SHALL support an optional `gateway-trusted-ca` ConfigMap in the HyperShell namespace. When present, it is copied to each tenant namespace and mounted into the gateway Deployment so that the gateway process trusts the additional CA certificates.

#### Scenario: OSG-CORE-06.01 -- Trusted CA ConfigMap present in HyperShell namespace

- GIVEN a ConfigMap named `gateway-trusted-ca` exists in the HyperShell namespace
- AND the ConfigMap has a `ca-bundle.crt` key containing one or more PEM-encoded CA certificates
- WHEN the GatewayReconciler reconciles a gateway in a tenant namespace
- THEN it SHALL copy the `gateway-trusted-ca` ConfigMap to the tenant namespace (create-or-update pattern)
- AND it SHALL add a volume to the gateway Deployment mounting the `ca-bundle.crt` key at `/etc/pki/tls/certs/ca-bundle.crt` (read-only, using `subPath`)
- AND it SHALL add an `SSL_CERT_FILE` environment variable set to `/etc/pki/tls/certs/ca-bundle.crt` on the gateway container
- AND the mounted CA bundle SHALL be used by the gateway's TLS client for OIDC discovery and JWKS fetching

#### Scenario: OSG-CORE-06.02 -- Trusted CA ConfigMap absent

- GIVEN no ConfigMap named `gateway-trusted-ca` exists in the HyperShell namespace
- WHEN the GatewayReconciler reconciles a gateway
- THEN it SHALL NOT add any CA volume or `SSL_CERT_FILE` env var to the gateway Deployment
- AND the gateway SHALL use its built-in trust store (default behavior)
- AND this SHALL be the default for environments with publicly-trusted IdP certificates (e.g., production with a public CA)

#### Scenario: OSG-CORE-06.03 -- Trusted CA ConfigMap updated

- GIVEN a `gateway-trusted-ca` ConfigMap exists and has been updated (new certificates added or removed)
- WHEN the GatewayReconciler runs its next reconciliation cycle
- THEN it SHALL update the copy in the tenant namespace
- AND the gateway pod SHALL pick up the new CA bundle on its next restart

**Design rationale:** The OIDC issuer URL must be identical inside and outside the cluster (OpenShell requirement - see [Gateway Auth: OIDC](https://docs.nvidia.com/openshell/reference/gateway-auth#oidc)). On CRC, the external Keycloak Route uses HTTPS with the CRC ingress controller's self-signed CA. The gateway must reach this same URL, so it needs the ingress CA in its trust store. This approach generalizes to any environment where the IdP uses a private CA.

---

### Requirement: OSG-CORE-07 -- Gateway Configuration Validation

The GatewayReconciler SHALL validate Gateway resource fields before applying K8s manifests.

#### Scenario: OSG-CORE-07.01 -- Valid Gateway configuration

- GIVEN a Gateway with a valid image reference, RFC-1123-compliant DNS names, and valid TOML config
- WHEN the GatewayReconciler validates the configuration
- THEN validation SHALL pass and reconciliation SHALL proceed

#### Scenario: OSG-CORE-07.02 -- Invalid image reference

- GIVEN a Gateway with an `image` or `supervisor_image` reference
  containing invalid characters
- WHEN the GatewayReconciler validates the configuration
- THEN validation SHALL fail with a descriptive error
- AND the Gateway SHALL not be reconciled until the configuration is corrected

> **Image tag convention:** OpenShell gateway and supervisor images are published on `quay.io/opendatahub/` with semver tags (e.g., `v0.1.11-rhaiv.1`) and pinned by digest for reproducibility. The GatewayReconciler continuously reconciles the image field, so the gitops overlay must be the source of truth for the image tag - manual image changes on the Deployment will be reverted.

#### Scenario: OSG-CORE-07.03 -- Invalid DNS name

- GIVEN a Gateway with a `serverDnsNames` entry that violates RFC 1123
- WHEN the GatewayReconciler validates the configuration
- THEN validation SHALL fail with a descriptive error listing the invalid DNS name

---

### Requirement: OSG-CORE-08 -- Kustomize Overlay Structure for Gateways

Gateway resources SHALL be expressible in a kustomize base and overlay structure.

#### Scenario: OSG-CORE-08.01 -- Gateway in a tenant overlay

- GIVEN the directory `overlays/tenant-a/`:
  ```
  kustomization.yaml
  gateway.yaml          # kind: Gateway
  ```
- AND `kustomization.yaml` references the base and the Gateway:
  ```yaml
  kind: Kustomization
  bases:
    - ../../base
  resources:
    - gateway.yaml
  ```
- WHEN a user runs `hsctl apply -k overlays/tenant-a/`
- THEN the Gateway SHALL be applied
- AND the GatewayReconciler SHALL create the Gateway's API-assigned namespace
- AND the GatewayReconciler SHALL deploy the gateway into its assigned namespace

#### Scenario: OSG-CORE-08.02 -- Gateway base with per-tenant patches

- GIVEN a base gateway configuration in `base/gateway.yaml` that declares only
  user-writable manifest fields (`name` + placement, per PLAT-DATA-23):
  ```yaml
  kind: Gateway
  name: openshell-gateway
  placement:
    selector: []
  ```
- AND a tenant overlay patches the placement selector:
  ```yaml
  kind: Gateway
  name: openshell-gateway
  placement:
    selector:
      - network/public
  ```
- WHEN the kustomize engine resolves the overlay
- THEN the merged Gateway SHALL carry the base `name` and the overlay's placement selector
- AND a base or overlay that declared a platform-managed field (for example `image` or `serverDnsNames`) SHALL be rejected on apply/import, because those fields are control-plane-managed (PLAT-DATA-23)

---

### Requirement: OSG-CORE-09 -- Gateway Deployment Resources

For each Gateway resource, the GatewayReconciler SHALL deploy the following Kubernetes resources into the API-assigned namespace:

All gateway resources SHALL use fixed names (one gateway per namespace):
- Deployment: `openshell-gateway`
- Service: `openshell-gateway` (ClusterIP, ports: `grpc:8080` with `appProtocol: grpc`, `http` with `appProtocol: http` targeting the same backend pod port as `grpc` to carry sandbox-service/WebSocket traffic over HTTP/1.1, `metrics:9090` -- see [routing spec](./openshell-gateway-routing.spec.md) OSG-ROUT-13)
- Internal health Service: `openshell-gateway-health` (ClusterIP, port: `health:8081`)
- ServiceAccounts: `openshell-gateway`, `openshell-gateway-sandbox`, `openshell-gateway-certgen`
- ConfigMap: `openshell-gateway-config` (the chart renders `gateway.toml` into it from Helm values; see OSG-CORE-13)
- Roles, RoleBindings, ClusterRole, ClusterRoleBinding (see RBAC section below)
- NetworkPolicies are NOT created (see [helm-adoption decision](./openshell-gateway-helm-adoption.spec.md))

Additionally, the reconciler creates these resources based on gateway configuration:
- cert-manager Issuer and Certificate resources (see [TLS spec](./openshell-gateway-tls.spec.md))
- JWT key generation Job: `openshell-gateway-certgen` (see certgen details below)
- The per-gateway PostgreSQL database and role on the gateway database server, and the `openshell-gateway-db-uri` Secret (see [database spec](./openshell-gateway-database.spec.md))
- GRPCRoute and BackendTLSPolicy when `route` is configured (see [routing spec](./openshell-gateway-routing.spec.md))

All gateway resources SHALL carry the following labels:
- `app.kubernetes.io/name=openshell`
- `app.kubernetes.io/component=gateway`
- `app.kubernetes.io/managed-by=hypershell-control-plane`
- `hypershell.redhat.io/managed=true`

The gateway Deployment SHALL specify:
- **No init containers.** Database readiness is enforced by the control plane: the per-gateway DDL and the credentials Secret complete before the gateway Deployment is created.
- **Container image:** from the Gateway resource's `image` field
- **Container args:** `--config /etc/openshell/gateway.toml --db-url $(OPENSHELL_DB_URL)`
- **SecurityContext:** `runAsNonRoot: true`, `allowPrivilegeEscalation: false`, capabilities `drop: [ALL]`, `seccompProfile.type: RuntimeDefault`
- **Resources:** from `GATEWAY_RESOURCES` when set, otherwise the defaults below. Always supplied as the chart's `resources` value; the upstream chart default is `resources: {}`, which would leave the gateway BestEffort.
  - **Default requests:** `cpu: 100m`, `memory: 512Mi`
  - **Default limits:** `cpu: 500m`, `memory: 1Gi`
- **Ports:** `grpc: 8080`, `health: 8081`, `metrics: 9090`
- **Probes:**
  - Startup: `GET /healthz` on `health` port (period 2s, failureThreshold 30)
  - Liveness: `GET /healthz` on `health` port (period 5s, failureThreshold 3)
  - Readiness: `GET /readyz` on `health` port (period 2s, failureThreshold 3)
- **Env vars:**
  - `OPENSHELL_DB_URL` from Secret `openshell-gateway-db-uri` key `uri` (carries `sslmode=verify-full` and `sslrootcert=/etc/openshell-db-ca/ca.pem`, see [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md))
  - `OPENSHELL_GATEWAY_CREDENTIAL_KEY_ENCRYPTION_KEY` from Secret `openshell-gateway-credential-kek` key `key-encryption-key` - **only** when the credential driver is `kek-db`. New gateways default to the Vault driver, which uses a projected `audience: vault` ServiceAccount token instead of a KEK (see [`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md))
- **Volume mounts:**
  - `/etc/openshell` - ConfigMap `openshell-gateway-config` (readOnly)
  - `/etc/openshell-jwt` - Secret `openshell-gateway-jwt-keys` (readOnly)
  - `/etc/openshell-tls/server` - Secret `openshell-server-tls` (readOnly)
  - `/etc/openshell-tls/client-ca` - Secret `openshell-client-tls` (only `ca.crt` key, readOnly)

#### Scenario: OSG-CORE-09.01 -- Deploy gateway to assigned namespace

- GIVEN a Gateway resource has the assigned namespace `openshell-abc123`
- WHEN the GatewayReconciler reconciles
- THEN it SHALL ensure namespace `openshell-abc123` exists
- AND it SHALL apply all gateway manifests with namespace set to `openshell-abc123`
- AND it SHALL use update-or-create semantics (never create-and-ignore-AlreadyExists)

#### Scenario: OSG-CORE-09.02 -- Gateway already exists (idempotency)

- GIVEN `tenant-a` has an OpenShell gateway already deployed
- WHEN the GatewayReconciler reconciles again
- THEN it SHALL apply the latest configuration using SSA or equivalent
- AND it SHALL NOT create duplicate resources

---

### Requirement: OSG-CORE-10 -- Per-Gateway RBAC Resources

The GatewayReconciler SHALL create RBAC resources that grant the gateway pod and sandbox pods the permissions they need to operate.

#### Gateway ServiceAccount RBAC

The gateway pod runs as ServiceAccount `openshell-gateway` and needs:

1. **ClusterRole `openshell-gateway-node-reader`** (cluster-scoped):
   ```yaml
   rules:
   - apiGroups: ["authentication.k8s.io"]
     resources: ["tokenreviews"]
     verbs: ["create"]
   - apiGroups: [""]
     resources: ["nodes"]
     verbs: ["get", "list", "watch"]
   - apiGroups: [""]
     resources: ["namespaces"]
     verbs: ["get"]
   ```

2. **ClusterRoleBinding `openshell-gateway-node-reader-<tenant-namespace>`**: binds the ClusterRole to `ServiceAccount/openshell-gateway` in the tenant namespace. Each tenant gets a dedicated ClusterRoleBinding with a namespace-qualified name to avoid collisions across tenants. When a Gateway is deleted, the GatewayReconciler SHALL delete the corresponding ClusterRoleBinding.

3. **Role `openshell-gateway-sandbox`** (namespace-scoped):
   ```yaml
   rules:
   - apiGroups: ["agents.x-k8s.io"]
     resources: ["sandboxes", "sandboxes/status"]
     verbs: ["create", "delete", "get", "list", "patch", "update", "watch"]
   - apiGroups: [""]
     resources: ["events"]
     verbs: ["get", "list", "watch"]
   - apiGroups: [""]
     resources: ["pods"]
     verbs: ["get"]
   ```

4. **RoleBinding `openshell-gateway-sandbox`**: binds `Role/openshell-gateway-sandbox` to `ServiceAccount/openshell-gateway`.

#### Sandbox ServiceAccount

ServiceAccount `openshell-gateway-sandbox` is the identity for sandbox pods. On OpenShift, this SA receives the `privileged` SCC binding (see OpenShift-specific requirements).

#### Certgen Job RBAC

The JWT key generation Job runs as ServiceAccount `openshell-gateway-certgen` with:

1. **Role `openshell-gateway-certgen`**:
   ```yaml
   rules:
   - apiGroups: [""]
     resources: ["secrets"]
     verbs: ["get", "create"]
   ```

2. **RoleBinding `openshell-gateway-certgen`**: binds the Role to `ServiceAccount/openshell-gateway-certgen`.

---

### Requirement: OSG-CORE-11 -- JWT Key Generation Job

The GatewayReconciler SHALL create a Job (`openshell-gateway-certgen`) to generate JWT signing keys for the gateway. The certgen job creates a Secret named `openshell-gateway-jwt-keys` containing:
- `signing.pem` - ECDSA private key for signing gateway JWTs
- `public.pem` - corresponding public key
- `kid` - key identifier

#### Scenario: OSG-CORE-11.01 -- Certgen job runs alongside cert-manager

- GIVEN cert-manager is installed and creates TLS secrets
- WHEN the certgen job runs
- THEN it SHALL detect existing TLS secrets and skip TLS generation
- AND it SHALL only create JWT keys in `openshell-gateway-jwt-keys`

#### Scenario: OSG-CORE-11.02 -- Certgen job SecurityContext

- GIVEN the certgen job is created
- THEN the job container SHALL specify: `runAsNonRoot: true`, `allowPrivilegeEscalation: false`, `seccompProfile.type: RuntimeDefault`, capabilities `drop: [ALL]`
- AND resource requests SHALL be `cpu: 50m`, `memory: 64Mi` with limits `cpu: 200m`, `memory: 128Mi`
- AND `backoffLimit` SHALL be `3` with `restartPolicy: OnFailure`

---

### Requirement: OSG-CORE-12 -- Gateway NetworkPolicies

The control plane SHALL NOT create any NetworkPolicies in gateway namespaces.
On OVN-Kubernetes the default network posture is allow-all; installing any
NetworkPolicy with `policyTypes: [Ingress]` switches the selected pod to
deny-by-default, triggering a cascading need for additional policies that
breaks sandbox-to-gateway connectivity.

See [`openshell-gateway-helm-adoption.spec.md`](./openshell-gateway-helm-adoption.spec.md)
(NetworkPolicy Decision: Do Not Install) for rationale and empirical
verification.

The upstream Helm chart's `networkPolicy.enabled` is set to `false`.

#### Database Access

Gateway databases are provisioned on the externally provisioned PostgreSQL server whose admin credentials are mounted into the control plane, outside the cluster. Network reachability from the cluster to that server is a platform prerequisite. The control plane's admin connection verifies the server certificate and hostname against the mounted CA bundle; the gateway workload's own connection verifies it the same way (`sslmode=verify-full`), against a CA ConfigMap the control plane mounts into the gateway pod. See [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md).

---

### Requirement: OSG-CORE-13 -- Gateway Configuration (gateway.toml)

The GatewayReconciler SHALL configure the OpenShell gateway process through
Helm values on the vendored OpenShell chart (`charts/openshell`). The control
plane computes the values from the Gateway resource fields and cluster-derived
values (`components/control-plane/internal/helm/values.go`). The chart renders
the `gateway.toml` file into the `openshell-gateway-config` ConfigMap from those
values and its own defaults. The control plane SHALL NOT write or patch the
rendered ConfigMap.

#### Values Set by the Control Plane

| Helm value | Source | Rendered effect |
|------------|--------|-----------------|
| `server.sandboxNamespace` | The API-assigned gateway namespace | `[openshell.gateway].sandbox_namespace` |
| `supervisor.image.{registry,repository,tag,digest}` | Gateway `supervisor_image`, defaulting to `GATEWAY_SUPERVISOR_IMAGE` | Supervisor image for sandbox pods; a configured digest is preserved (see OSG-HELM-05) |
| `sandboxRuntime.image.{registry,repository,tag,digest}` | `GATEWAY_SANDBOX_RUNTIME_IMAGE` | Trusted sandbox runtime image; a configured digest is preserved (see OSG-HELM-05) |
| `certManager.serverDnsNames`, `pkiInitJob.serverDnsNames` | Gateway `serverDnsNames` | `[openshell.gateway].server_sans` and the server certificate SANs |
| `server.defaultRuntimeClassName` | `GATEWAY_SANDBOX_RUNTIME_CLASS`; omitted when unset | `[openshell.gateway].default_runtime_class_name` |
| `server.workspaceStorageClass` | `GATEWAY_WORKSPACE_STORAGE_CLASS`; omitted when unset (OSG-CORE-22) | Kubernetes driver `workspace_storage_class`, the `storageClassName` of each new sandbox workspace PVC |
| `gatewayConfig."openshell.drivers.kubernetes".allowed_pod_labels` | `GATEWAY_ALLOWED_POD_LABELS` in every workspace mode, plus an operator gateway's `GATEWAY_OPERATOR_WORKSPACE.allowedPodLabels`; omitted when neither supplies a pattern (OSG-CORE-21) | Kubernetes driver `allowed_pod_labels` |
| `gatewayConfig."openshell.gateway".enable_sandbox_updates` | Gateway `enable_sandbox_updates`, only when true (OSG-CORE-23) | `[openshell.gateway]` `enable_sandbox_updates`, gating `openshell.v1.SandboxUpdates/UpdateSandbox` |
| `server.drivers.kubernetes.workspaceMode` | Gateway `workspace_mode` (see OSG-CORE-18) | Kubernetes driver `workspace_mode` |
| `server.sandboxJwt.gatewayId` | Derived from the namespace, `managed` mode only (see OSG-CORE-18) | Gateway JWT `gateway_id` |
| `server.oidc.*` | Gateway `oidc` fields (see [`openshell-gateway-oidc.spec.md`](./openshell-gateway-oidc.spec.md)) | `[openshell.gateway.oidc]` section |
| `server.oidc.caConfigMapName` | `gateway-trusted-ca`, only when the ConfigMap was copied (see OSG-CORE-06) | OIDC CA trust |
| `server.credentialDrivers.*` | Gateway credential driver (see [`openshell-gateway-credentials.spec.md`](./openshell-gateway-credentials.spec.md)) | Credential driver sections, or the KEK credential store for `kek-db` |
| `server.externalDbSecret` | `openshell-gateway-db-uri` | `OPENSHELL_DB_URL` from that Secret |

The listener addresses, TLS file paths, gateway JWT key paths, sandbox
ServiceAccount name, and other process settings come from the chart defaults.
The control plane does not set them.

The `supervisor_image` field is configurable on the Gateway resource. If not
set, it defaults to the value of the `GATEWAY_SUPERVISOR_IMAGE` environment
variable on the control-plane deployment (see
`deploy/base/platform-resources/controller.yaml`).

The control plane SHALL also pass `GATEWAY_SANDBOX_RUNTIME_IMAGE` into the OpenShell Helm chart as `sandboxRuntime.image.{registry,repository,tag,digest}` on every install and upgrade, pinned to the same OpenShell build (`OPENSHELL_TAG`) as the supervisor. When the configured reference carries a digest, the control plane SHALL preserve it so the rendered runtime image uses that digest (see OSG-HELM-05). The sandbox runtime and the supervisor speak a versioned boundary protocol; when the runtime is left to the chart default, which resolves to a moving upstream `dev` tag, it skews from the pinned supervisor and every sandbox stays in `Provisioning` with `attachment denied: ... control request payload digest mismatch`.

The chart SHALL render its `sandbox.image.repository`, `tag`, and `digest` values
into `[openshell.drivers.kubernetes].default_image`, with digest taking precedence.
This is the gateway's default workload image, separate from the trusted sandbox
runtime image. Callers SHALL select a different workload image per sandbox with
OpenShell's `sandbox create --from <image>`, including an internal-registry mirror
on restricted-egress clusters. The control plane SHALL NOT set a workload image.

#### server_sans and Exposed-Service Base Domains

The chart renders `server_sans` from the `serverDnsNames` on the Gateway resource. The gateway derives its exposed-service base domains from wildcard SANs in this list: it strips the `*.` prefix and uses the remainder as the base domain for ExposeService URLs (`<sandbox>--<service>.<base-domain>`). Without a wildcard SAN naming its external domain, the gateway cannot generate correct external service URLs and falls back to internal base domains.

The control plane SHALL append `*.openshell.localhost` to the server DNS name values of every Gateway, in every workspace mode, unless the list already holds it. In-cluster clients, such as OpenClaw Enterprise, reach sandbox services as `<workspace>--<sandbox>.openshell.localhost` on the gateway's TLS port (gateway service routing, OSG-ROUT-13), so the server certificate must cover that name. OpenShell always adds `openshell.localhost` as the last service-routing base domain, after the domains it derives from wildcard SANs. Appending the SAN last therefore leaves the base domain used for ExposeService URLs unchanged.

For a Gateway that opts in via `route.certificate`, the reconciler SHALL add both `gw-<ns>.<base-domain>` and `*.gw-<ns>.<base-domain>` to the server DNS name values, so the chart renders them into `server_sans`, so exposed-service URLs are served under the Gateway's own domain subtree and covered by the per-gateway wildcard certificate (see [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) § Per-Gateway External Certificate).

#### Sandbox Runtime Class (optional)

The control plane MAY pass a Kubernetes `RuntimeClass` name to the OpenShell Helm chart as `server.defaultRuntimeClassName`, sourced from the `GATEWAY_SANDBOX_RUNTIME_CLASS` environment variable on the control-plane deployment. When set, every sandbox pod provisioned by every gateway on the cluster carries `runtimeClassName: <value>`, routing sandbox scheduling through the named runtime.

When `GATEWAY_SANDBOX_RUNTIME_CLASS` is unset or empty (the default), the control plane omits `server.defaultRuntimeClassName` from the Helm values entirely, which causes the chart to omit the `runtimeClassName` field from sandbox pods. Kubernetes then schedules sandboxes using the cluster's default RuntimeClass (typically `runc`).

**Kata Containers:** Setting `GATEWAY_SANDBOX_RUNTIME_CLASS=kata` (or `kata-remote`) enables hardware-enforced VM isolation for every sandbox. Each sandbox pod runs inside a lightweight VM with its own kernel rather than sharing the host kernel. This requires:
1. The [OpenShift Sandboxed Containers Operator](https://docs.openshift.com/container-platform/latest/sandboxed_containers/sandboxed-containers-overview.html) (or equivalent) installed on the cluster, which creates the `kata` `RuntimeClass` object.
2. Worker nodes configured to support hardware virtualization (KVM).

`GATEWAY_SANDBOX_RUNTIME_CLASS` is a cluster-wide setting: all gateways on the cluster use the same sandbox RuntimeClass. Per-gateway runtime class selection is not supported.

The chart renders this value into `[openshell.gateway].default_runtime_class_name` in the `openshell-gateway-config` ConfigMap. The chart accepts any valid `RuntimeClass` name; HyperShell does not validate that the named `RuntimeClass` exists on the cluster at reconcile time.

#### OIDC Section

Every gateway has an OIDC configuration, because Keycloak integration is mandatory (see [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md), OSG-KCLK-01). The reconciler always sets the `server.oidc.*` values from the Gateway's `oidc` fields. The chart always renders the `[openshell.gateway.oidc]` section. See [`openshell-gateway-oidc.spec.md`](./openshell-gateway-oidc.spec.md).

The section is required, not optional. Since OpenShell `v0.1.5-rhaiv.4` the gateway refuses to start without an auth mechanism, so a gateway rendered without OIDC crash-loops (openshift-online/hypershell#809). Generated-configuration validation rejects a gateway without OIDC before rollout (see [`generated-gateway-config-validation.spec.md`](./generated-gateway-config-validation.spec.md), GTW-CFG-01).

#### Auth Section

- The chart renders `allow_unauthenticated_users = false` by default
- The control plane never sets `allow_unauthenticated_users = true`
- The chart also renders the `[openshell.gateway.oidc]` section from the `server.oidc.*` values

#### Workspace Mode Section

See the "OSG-CORE-18 -- Gateway Workspace Mode" requirement below.

---

### Requirement: OSG-CORE-18 -- Gateway Workspace Mode

A Gateway SHALL carry a `workspace_mode` field selecting how the OpenShell
Kubernetes driver maps workspaces to namespaces (`shared`, `managed`, or
`operator`, the vocabulary the vendored chart and the upstream gateway
accept). The field is platform-managed (PLAT-DATA-23) with one narrow
create-time exception. The API server SHALL default `workspace_mode` to
`managed` in the gateway service create funnel, after the field-policy check,
so every creator class that supplies no value (REST, gRPC, `hsctl apply`,
`.hypershell` import, control plane) receives the default. The sole
caller-settable value at create is `operator`, and only for a caller holding
the `gateway:operator-workspace-creator` entitlement on an API server with the
`HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE` feature flag enabled (local OCE kind only): the per-gateway
operator-managed workspace opt-in, defined in
[`gateway-operator-workspaces.spec.md`](./gateway-operator-workspaces.spec.md)
(OSG-OPWS-01) and gated by
[`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
(SEC-RBAC-28). A caller-supplied `shared` or `managed`, an unentitled
`operator`, a `.hypershell` import that declares the field, and any update that
changes the field SHALL be rejected naming it. The service funnel SHALL also
enforce the field's value semantics for every writer class, the control plane
included: the vocabulary above, and immutability of the stored value
(re-sending the stored value is a no-op, and an update that omits the field
keeps the stored value). Operator-mode tenant workspace namespaces are
reclaimed on gateway deletion by OSG-OPWS-06, the operator-mode counterpart to
the managed-mode cleanup in OSG-CORE-18.07.

Every stored Gateway SHALL carry a `workspace_mode`: the column is required
(`NOT NULL`), so no Gateway is provisioned on the chart's default mode.

The GatewayReconciler SHALL pass the stored `workspace_mode` into the OpenShell
Helm chart as `server.drivers.kubernetes.workspaceMode`, which the chart
renders as `workspace_mode` under `[openshell.drivers.kubernetes]` in
`gateway.toml`. A Gateway that reaches the reconciler with an empty or unknown
mode SHALL fail provisioning as an invalid gateway configuration. It SHALL NOT
fall back to the chart default.

In `managed` mode the gateway auto-creates one namespace per workspace named
`openshell-{gateway_id}-{workspace}`. Because HyperShell places many gateways
on one cluster and the chart's default `gateway_id` is the same
release-pinned fullname for every gateway, the control plane SHALL set a
per-gateway unique `gateway_id` when provisioning a `managed` Gateway: the
hexadecimal suffix of the Gateway's API-assigned namespace
(`openshell-{id-suffix}`, sixteen hex characters encoding the first eight
bytes of the Gateway ksuid). The value feeds both
`[openshell.gateway.gateway_jwt].gateway_id` and
`[openshell.drivers.kubernetes].gateway_id` through the chart's
`server.sandboxJwt.gatewayId`, keeping the JWT issuer identity and the
managed-namespace prefix consistent. The reconciler SHALL reject `managed`
mode for a Gateway whose namespace does not match the generated
`openshell-{16-hex}` shape, because no unique `gateway_id` can be derived for
it.

Operator trust configuration, safe defaults, and explicit administrator opt-in
are defined in [gateway-operator-workspaces.spec.md](./gateway-operator-workspaces.spec.md)
(OSG-OPWS-08). See [the shared OCE development installation](../../deploy/oce-kind/README.md)
for an administrator-configured integration.

#### Scenario: OSG-CORE-18.01 -- New gateway defaults to managed

- GIVEN the API server creates a Gateway with no `workspace_mode`
- THEN the persisted Gateway SHALL carry `workspace_mode = "managed"`
- AND the GatewayReconciler SHALL pass `workspaceMode: managed` and a unique
  `gatewayId` into the Helm chart
- AND the rendered `gateway.toml` SHALL set `workspace_mode = "managed"` under
  `[openshell.drivers.kubernetes]`
- AND sandbox pods SHALL be created in per-workspace namespaces named
  `openshell-{gateway_id}-{workspace}`

#### Scenario: OSG-CORE-18.02 -- Caller-supplied mode is rejected except the entitled operator opt-in

- GIVEN a user or import caller
- WHEN the caller declares `workspace_mode` on update, or on create with any value
  other than an entitled `operator` selection (OSG-OPWS-01)
- THEN the write SHALL be rejected naming `workspace_mode` (a strict-decode 400 on
  REST update/PATCH, `PermissionDenied` on gRPC, and the field-policy rejection in
  the service funnel as the authoritative backstop)
- AND an entitled create selecting `operator` SHALL be accepted (OSG-OPWS-01.01),
  because `workspace_mode` is an accepted create input whose value and entitlement
  are validated in the create handler and service funnel

#### Scenario: OSG-CORE-18.03 -- Invalid mode is rejected

- GIVEN a write reaching the service funnel with `workspace_mode` set to a
  value outside `shared`, `managed`, `operator`
- WHEN the funnel validates the value
- THEN the write SHALL be rejected with a validation error naming the
  accepted values, regardless of writer class

#### Scenario: OSG-CORE-18.04 -- Stored mode is immutable

- GIVEN a Gateway with a stored `workspace_mode`
- WHEN a control-plane internal update changes it to a different value
- THEN the update SHALL be rejected with a conflict; re-sending the stored
  value is a no-op

#### Scenario: OSG-CORE-18.08 -- An update that omits the mode keeps it

- GIVEN a Gateway with a stored `workspace_mode`
- WHEN a control-plane internal update omits `workspace_mode`
- THEN the update SHALL succeed
- AND the stored `workspace_mode` SHALL be unchanged

#### Scenario: OSG-CORE-18.09 -- A missing mode fails provisioning

- GIVEN a Gateway that reaches the GatewayReconciler with an empty
  `workspace_mode`
- WHEN the GatewayReconciler provisions it
- THEN provisioning SHALL fail as an invalid gateway configuration
- AND no Helm release SHALL be installed or upgraded with the chart's default
  mode

#### Scenario: OSG-CORE-18.06 -- Active sandbox accounting spans managed namespaces

- GIVEN a Gateway provisioned in `managed` mode with an active sandbox pod in
  `openshell-{gateway_id}-{workspace}`
- WHEN the sandbox-count reconciler observes the pod
- THEN the pod SHALL be attributed to the Gateway's own namespace
  (`openshell-{id-suffix}`), both for event-driven deltas and for the periodic
  self-heal pass
- AND the Gateway's `active_sandbox_count` SHALL include it

#### Scenario: OSG-CORE-18.07 -- Managed namespaces are reclaimed on gateway deletion

- GIVEN a Gateway provisioned in `managed` mode that created per-workspace
  namespaces labeled `openshell.ai/gateway-id = {gateway_id}`
- WHEN the Gateway is deleted
- THEN the deletion flow SHALL best-effort delete those namespaces (recording
  an orphan when a deletion fails, like other out-of-namespace cleanup)

> **Out of scope:** the sandbox attention metrics (idle, orphaned, expiring,
> usage, lifetime) enumerate namespaces carrying HyperShell management labels,
> which gateway-created managed namespaces do not carry; sandboxes of managed
> gateways are therefore invisible to those metrics until that reconciler
> learns the `openshell.ai/gateway-id` label. This undercounts but never
> misclassifies: managed namespaces are excluded, not reported as orphaned.

---

### Requirement: OSG-CORE-14 -- OpenShift-Specific Gateway Provisioning

When the configured platform is OpenShift (`HYPERSHELL_CLUSTER_PLATFORM=openshift`, see [`control-plane.spec.md`](./control-plane.spec.md), CTRL-CORE-16), its reconcilers SHALL adjust gateway Deployments to conform to OpenShift's SecurityContextConstraints (SCC) and PodSecurity admission requirements. The gateway adjustments follow the [NVIDIA OpenShell OpenShift deployment guide](https://docs.nvidia.com/openshell/kubernetes/openshift).

The configured platform SHALL select pod security and SCC integration
(CTRL-CORE-16). The shared dependency-discovery contract SHALL determine availability
of feature prerequisites such as Gateway API resources (CTRL-CORE-18, CTRL-CORE-19).

**Key difference from vanilla Kubernetes:** OpenShift enforces the `restricted` PodSecurity standard by default. Hardcoded `fsGroup`, `runAsUser`, and `runAsGroup` values conflict with OpenShift's SCC admission controller, which assigns UIDs and GIDs from each namespace's allocated ranges. Additionally, sandbox pods require the `privileged` SCC to function correctly.

**TLS is NOT disabled.** The NVIDIA docs show `--set server.disableTls=true` for evaluation scenarios. HyperShell does NOT use this setting because BackendTLSPolicy re-encrypts traffic from the networking Gateway to the pod, which requires the gateway to serve TLS. The gateway's self-signed certificate (generated by cert-manager) is used for the backend TLS segment.

#### Scenario: OSG-CORE-14.01 -- SCC binding for sandbox service account

- GIVEN the GatewayReconciler is deploying a gateway to an OpenShift cluster
- AND the target namespace exists
- WHEN the reconciler applies gateway manifests
- THEN it SHALL ensure that the `privileged` SCC is bound to the `openshell-gateway-sandbox` ServiceAccount in the target namespace
- AND this binding SHALL be applied BEFORE the Deployment is created (so sandbox pods can schedule)
- AND the binding SHALL be equivalent to: `oc adm policy add-scc-to-user privileged -z openshell-gateway-sandbox -n <namespace>`
- AND the reconciler SHALL use update-or-create semantics for the SCC binding (idempotent)

#### Scenario: OSG-CORE-14.02 -- Pod security context adjustments for OpenShift

- GIVEN the GatewayReconciler is deploying a gateway to an OpenShift cluster
- WHEN the reconciler applies gateway manifests
- THEN it SHALL clear the `podSecurityContext.fsGroup` field (set to null/omit) so that OpenShift's SCC admission controller assigns the fsGroup from the namespace's allocated UID range
- AND it SHALL clear the `securityContext.runAsUser` field (set to null/omit) so that OpenShift's SCC admission controller assigns the UID from the namespace's allocated range
- AND all gateway containers SHALL set `securityContext.seccompProfile.type` to `RuntimeDefault` to satisfy the `restricted:latest` PodSecurity standard

#### Scenario: OSG-CORE-14.03 -- Kubernetes gateway pod security context

- GIVEN `HYPERSHELL_CLUSTER_PLATFORM=kubernetes` (e.g., Kind, EKS, GKE)
- WHEN the reconciler applies gateway manifests
- THEN it SHALL render the gateway chart's configured `podSecurityContext.fsGroup` and `securityContext.runAsUser` values
- AND gateway containers SHALL use `seccompProfile.type: RuntimeDefault`

#### Scenario: OSG-CORE-14.04 -- Platform from configuration, prerequisites from discovery

- GIVEN `HYPERSHELL_CLUSTER_PLATFORM=openshift`
- WHEN the reconciler reconciles a gateway
- THEN it SHALL apply the OpenShift SCC/security integration defined in OSG-CORE-14.01 and OSG-CORE-14.02
- AND it SHALL determine Gateway API ingress availability from the shared, refreshable dependency discovery (OSG-ROUT-02, CTRL-CORE-18), distinguishing present, confirmed-absent, and unknown/unavailable
- AND it SHALL keep the configured OpenShift security behavior through dependency discovery failures

#### Scenario: OSG-CORE-14.05 -- OpenShift security retained when an unrelated group is stale

- GIVEN `HYPERSHELL_CLUSTER_PLATFORM=openshift`
- AND an unrelated API group (for example `projectcalico.org/v3`) fails discovery as stale
- WHEN the reconciler reconciles a gateway
- THEN it SHALL still clear `podSecurityContext.fsGroup` and `securityContext.runAsUser` and bind the `privileged` SCC
- AND OpenShift admission SHALL assign the gateway pod identity from the namespace's allocated range

---

### Requirement: OSG-CORE-15 -- Gateway Deployment Failure Handling

When gateway deployment fails (e.g., ImagePullBackOff, insufficient permissions), the GatewayReconciler SHALL log the error and retry on subsequent reconcile cycles without crashing.

#### Scenario: OSG-CORE-15.01 -- Image pull failure

- GIVEN a Gateway resource specifies an image that does not exist
- WHEN Kubernetes attempts to pull the image
- THEN the Deployment SHALL enter ImagePullBackOff state
- AND the GatewayReconciler SHALL log an error with the Gateway name and failure reason
- AND the GatewayReconciler SHALL retry on the next reconcile cycle

#### Scenario: OSG-CORE-15.02 -- Insufficient RBAC permissions

- GIVEN the CP ServiceAccount does NOT have permission to create Deployments in a namespace
- WHEN the GatewayReconciler attempts to apply gateway manifests
- THEN the Kubernetes API SHALL return a Forbidden error
- AND the GatewayReconciler SHALL log an error and continue processing other Gateway resources

---

### Requirement: OSG-CORE-16 -- Separation from Agent Configuration

Gateway provisioning SHALL be independent of agent definitions. Agent-specific configuration (schedules, prompts, policies) is out of scope for this specification.

---

### Requirement: OSG-CORE-19 -- Policy Interceptor Sidecar

The gateway pod SHALL include a HyperShell policy interceptor sidecar that enforces
platform gateway policies through the OpenShell gateway interceptor contract, per
[`platform-gateway-policy.spec.md`](./platform-gateway-policy.spec.md) (PLAT-PGP-09,
PLAT-PGP-10, PLAT-PGP-12). The sidecar SHALL run as a native sidecar (an init
container with `restartPolicy: Always`) from the control-plane image at the
controller's own digest, so it is ready before the gateway calls `Describe`. The
gateway SHALL reach the sidecar over a `unix://` socket on a pod-local `emptyDir`.
The gateway configuration SHALL register the interceptor (GTW-CFG-05); the sidecar
SHALL obtain the current policies from the bundle ConfigMap it watches through the
Kubernetes API (CTRL-CORE-22), not from the gateway configuration. The sidecar SHALL
verify the gateway JWT against the local gateway JWKS and SHALL hold no HyperShell
platform credential for request evaluation. The chart support that renders the
sidecar and its registration is specified in
[`openshell-gateway-helm-adoption.spec.md`](./openshell-gateway-helm-adoption.spec.md)
(OSG-HELM-06). The gateway pod template SHALL carry the annotation
`hypershell.redhat.io/policy-defaults-hash` with the hash of the fleet defaults in
the sidecar environment (PLAT-PGP-08), so a defaults change changes the pod template
and rolls the pods. At startup the sidecar SHALL read its bundle ConfigMap once,
bounded by a short timeout, and apply it before its readiness turns true; because
the native sidecar's startup probe gates the gateway container, the gateway then
starts with the bundle loaded (PLAT-PGP-12.03). An absent or unreadable ConfigMap
SHALL NOT keep the sidecar unready.

#### Scenario: OSG-CORE-19.01 -- Native Sidecar Ready Before Describe

- GIVEN a gateway pod with the policy interceptor configured
- WHEN the pod starts
- THEN the interceptor SHALL run as a native sidecar from the controller's image digest and be ready before the gateway calls `Describe`
- AND the gateway SHALL reach it over the pod-local unix socket

#### Scenario: OSG-CORE-19.02 -- Policy Changes Arrive Through the Bundle, Not the Pod Spec

- GIVEN a running gateway pod with the interceptor sidecar
- WHEN a platform policy changes
- THEN the sidecar SHALL load the new bundle revision from the watched ConfigMap without a pod restart
- AND the gateway pod spec and `gateway.toml` SHALL be unchanged

#### Scenario: OSG-CORE-19.03 -- The Pod Template Records the Defaults Hash

- GIVEN a gateway rendered with the policy interceptor and fleet defaults
- WHEN its Helm values are built
- THEN the pod template annotations SHALL include `hypershell.redhat.io/policy-defaults-hash` with the defaults hash, keeping other pod annotations
- AND different defaults SHALL produce a different annotation value

#### Scenario: OSG-CORE-19.04 -- The Sidecar Loads an Existing Bundle Before It Is Ready

- GIVEN a gateway namespace that already holds the gateway's bundle ConfigMap
- WHEN the sidecar starts
- THEN it SHALL have applied that bundle revision when its readiness turns true
- AND without the ConfigMap it SHALL still turn ready, with no bundle loaded

### Requirement: OSG-CORE-21 -- Allowed Sandbox Pod Labels

Which Pod labels a gateway client may set on its own sandbox Pods is a
deployment-owned trust decision in every workspace mode: it is never caller
input, and it is not gated on `workspace_mode`. The control plane SHALL read the
administrator-owned `GATEWAY_ALLOWED_POD_LABELS` setting - a comma-separated
list of Kubernetes label keys or `<prefix>/*` patterns - and pass it to the
chart as `gatewayConfig."openshell.drivers.kubernetes".allowed_pod_labels`,
which the chart renders as `allowed_pod_labels` under
`[openshell.drivers.kubernetes]` in `gateway.toml`. A `managed` gateway, the API
default and the mode an integration such as OpenClaw Enterprise (OCE) runs on,
SHALL render the setting exactly as an `operator` gateway does, so an
integration that labels its own sandbox Pods needs neither operator workspace
mode nor a hand patch of the gateway configuration.

The setting uses the same pattern vocabulary as the operator trust configuration
(OSG-OPWS-08), and an invalid entry SHALL fail controller startup naming the
setting rather than silently dropping a label. An operator-mode gateway's
`GATEWAY_OPERATOR_WORKSPACE.allowedPodLabels` SHALL also be rendered, so the
effective value is the union of the two administrator settings and existing
operator configuration keeps working unchanged.

When neither setting supplies a pattern, the control plane SHALL omit the chart
value entirely, leaving the OpenShell driver default: no client-settable sandbox
Pod labels. The setting SHALL NOT grant any other driver permission, and it
does not change which Pods the gateway discovers or where it places them.

The value is resolved from control-plane configuration on every provisioning
pass and is not persisted per gateway; this requirement adds no rollout trigger
of its own, so applying a change to a Gateway that has already converged needs
that Gateway to be re-rendered by another change.

#### Scenario: OSG-CORE-21.01 -- A managed gateway renders the administrator's allowed Pod labels

- GIVEN a control plane configured with `GATEWAY_ALLOWED_POD_LABELS=openclaw.dev/*`
- WHEN it provisions a Gateway whose `workspace_mode` is `managed`
- THEN the rendered `gateway.toml` SHALL set `allowed_pod_labels = ["openclaw.dev/*"]` under `[openshell.drivers.kubernetes]`
- AND no API, gRPC, CLI, or `.hypershell` field SHALL let a caller set or widen that list

#### Scenario: OSG-CORE-21.02 -- Unset allows nothing

- GIVEN a control plane that sets no `GATEWAY_ALLOWED_POD_LABELS`
- WHEN it provisions a `managed` gateway
- THEN the rendered `gateway.toml` SHALL omit `allowed_pod_labels`
- AND the OpenShell driver default SHALL apply (no client-settable sandbox Pod labels)

#### Scenario: OSG-CORE-21.03 -- An invalid pattern fails startup

- GIVEN `GATEWAY_ALLOWED_POD_LABELS` with an entry that is neither a Kubernetes label key nor a `<prefix>/*` pattern
- WHEN the controller starts
- THEN startup SHALL fail with an error naming `GATEWAY_ALLOWED_POD_LABELS`

#### Scenario: OSG-CORE-21.04 -- An operator gateway keeps its operator labels

- GIVEN an operator gateway whose `GATEWAY_OPERATOR_WORKSPACE.allowedPodLabels` is `openclaw.dev/*`
- AND `GATEWAY_ALLOWED_POD_LABELS=app.kubernetes.io/name`
- WHEN the control plane provisions that gateway
- THEN the rendered `allowed_pod_labels` SHALL contain both patterns
- AND neither setting SHALL narrow the other


### Requirement: OSG-CORE-20 -- Fleet-Wide Mutation Admission Limit

OpenShell keeps one durable admission record for each write call that carries a
`request_id`, so a retry with the same ID returns the first result. It caps the
records one caller can hold with `[openshell.gateway].mutation_admission_limit_per_caller`
(default 1000, OpenShell v0.1.9 and later). A successful record holds its slot for
the replay window (24 hours by default), so the cap limits how many such writes one
caller can make per window. A caller over the cap gets `RESOURCE_EXHAUSTED`.

The control plane SHALL read an optional positive integer from the
`GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER` environment variable on the
control-plane deployment. When unset or empty, the value SHALL be 50000, because
OpenShell's 1000 is small enough for one automation caller to exhaust in a few
hours. The control plane SHALL pass the value to the chart as
`gatewayConfig."openshell.gateway".mutation_admission_limit_per_caller` for every
gateway on the cluster. To restore OpenShell's own default, set the variable to
`1000`.

Gateway images older than OpenShell v0.1.9 do not know this key and refuse to
start with it. This matches the other keys the control plane renders for the
current pin: an unpinned gateway receives the current image in the same Helm
upgrade, and a gateway pinned to an older image is not supported.

The setting is cluster-wide. There is no per-gateway field, and no caller can set
it through the API. The value reaches a gateway at its next Helm install or
upgrade: a new gateway, or an existing one redeployed through its target bundle
(PLAT-DATA-33). Changing the variable alone does not redeploy existing gateways.

#### Scenario: OSG-CORE-20.01 -- A configured limit is rendered for every gateway

- GIVEN `GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER=10000`
- WHEN the control plane builds a gateway's Helm values
- THEN `gatewayConfig."openshell.gateway".mutation_admission_limit_per_caller` SHALL be `10000`
- AND the other `gatewayConfig."openshell.gateway"` keys SHALL be kept

#### Scenario: OSG-CORE-20.02 -- An unset limit uses the HyperShell default

- GIVEN `GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER` is unset or empty
- WHEN the controller loads its configuration and builds a gateway's Helm values
- THEN `gatewayConfig."openshell.gateway".mutation_admission_limit_per_caller` SHALL be `50000`

#### Scenario: OSG-CORE-20.03 -- An invalid limit fails controller startup

- GIVEN `GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER` is not an integer, or is outside 1 through 1000000
- WHEN the controller loads its configuration
- THEN it SHALL fail to start with an error naming the variable
- AND it SHALL NOT fall back to the default, because a silently ignored limit would leave callers blocked with no signal

---

### Requirement: OSG-CORE-22 -- Sandbox Workspace StorageClass

The OpenShell Kubernetes driver gives each sandbox pod a workspace
PersistentVolumeClaim. The StorageClass of that claim decides when its volume
binds. A class with `volumeBindingMode: WaitForFirstConsumer` lets the scheduler
place the sandbox pod first and then provision the volume in the zone of the
chosen node. A pod that does not fit then reports insufficient node resources,
which the cluster autoscaler can act on.

The control plane SHALL read the optional `GATEWAY_WORKSPACE_STORAGE_CLASS`
environment variable on the control-plane deployment. A set value SHALL be a
Kubernetes StorageClass name, a valid DNS-1123 subdomain. When the value is set,
the control plane SHALL pass it to the chart as `server.workspaceStorageClass`
for every gateway on the cluster, in every workspace mode. The chart renders it
as `workspace_storage_class` under `[openshell.drivers.kubernetes]` in
`gateway.toml`, and the driver sets it as the `storageClassName` of each new
sandbox workspace claim.

When `GATEWAY_WORKSPACE_STORAGE_CLASS` is unset or empty (the default), the
control plane SHALL omit `server.workspaceStorageClass` from the Helm values.
The chart then omits `workspace_storage_class`, new workspace claims carry no
`storageClassName`, and Kubernetes binds them through the cluster's default
StorageClass.

An invalid value SHALL fail controller startup with an error naming
`GATEWAY_WORKSPACE_STORAGE_CLASS`. The control plane SHALL NOT fall back to the
cluster default, because a silently ignored class would leave sandboxes on the
binding mode the administrator chose to replace. The control plane does not
check that the named StorageClass exists on the cluster; a missing class leaves
new workspace claims `Pending`, and the sandbox does not start.

The setting is cluster-wide. There is no per-gateway field, and no caller can set
it through the API. The value reaches a gateway at its next Helm install or
upgrade, in the same way as OSG-CORE-20: a new gateway, or an existing one
redeployed through its target bundle (PLAT-DATA-33). Changing the variable alone
does not redeploy existing gateways. A gateway that receives a new value uses
it for sandbox workspace claims created after that upgrade. A Kubernetes claim
keeps its StorageClass for its whole life, so existing workspace claims keep
their class and their data.

The gateway workload is always a Deployment with no data claim (OSG-DBS-06), so
the chart's gateway data StorageClass (`server.dataStorageClass`) applies to no
HyperShell gateway. The control plane SHALL NOT expose a setting for it.

#### Scenario: OSG-CORE-22.01 -- Unset uses the cluster default StorageClass

- GIVEN `GATEWAY_WORKSPACE_STORAGE_CLASS` is unset or empty
- WHEN the control plane builds a gateway's Helm values
- THEN the values SHALL contain no `server.workspaceStorageClass` key
- AND the rendered `gateway.toml` SHALL omit `workspace_storage_class`
- AND a new sandbox workspace claim SHALL carry no `storageClassName`

#### Scenario: OSG-CORE-22.02 -- A configured class is rendered for every gateway

- GIVEN `GATEWAY_WORKSPACE_STORAGE_CLASS=ibmc-vpc-block-metro-10iops-tier`
- WHEN the control plane builds the Helm values of a `managed` gateway and of an `operator` gateway
- THEN both SHALL set `server.workspaceStorageClass` to `ibmc-vpc-block-metro-10iops-tier`
- AND each rendered `gateway.toml` SHALL set `workspace_storage_class = "ibmc-vpc-block-metro-10iops-tier"` under `[openshell.drivers.kubernetes]`
- AND the values SHALL contain no `server.dataStorageClass` key

#### Scenario: OSG-CORE-22.03 -- An invalid class fails controller startup

- GIVEN `GATEWAY_WORKSPACE_STORAGE_CLASS` is set to a value that is not a DNS-1123 subdomain, for example `Fast_SSD`
- WHEN the controller loads its configuration
- THEN it SHALL fail to start with an error naming `GATEWAY_WORKSPACE_STORAGE_CLASS`
- AND it SHALL NOT fall back to the cluster default StorageClass

#### Scenario: OSG-CORE-22.04 -- A changed class applies to new workspace claims only

- GIVEN a gateway with a running sandbox whose workspace claim uses StorageClass `A`
- AND the control plane now sets `GATEWAY_WORKSPACE_STORAGE_CLASS=B`
- WHEN the gateway receives its next Helm upgrade
- THEN a sandbox created after that upgrade SHALL get a workspace claim with `storageClassName: B`
- AND the existing workspace claim SHALL keep StorageClass `A` and its data

### Requirement: OSG-CORE-23 -- Per-Gateway Sandbox Updates Opt-In

OpenShell gates the separate `openshell.v1.SandboxUpdates/UpdateSandbox` RPC -
which changes a stopped sandbox's workload image, command, environment
overrides, labels, and annotations together - behind
`[openshell.gateway] enable_sandbox_updates`, disabled by default. The Gateway
SHALL carry the opt-in as its own `enable_sandbox_updates` boolean
([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-48), writable by
`platform:admin` only (SEC-RBAC-36).

**Rendering.** The control plane SHALL pass the Gateway's opt-in to the chart as
`gatewayConfig."openshell.gateway".enable_sandbox_updates` - only when the
Gateway's value is `true`. Absent and `false` SHALL omit the key entirely, so a
Gateway that never set the field keeps a byte-identical rendered `gateway.toml`
and does not roll when the feature ships. The chart renders the key into
`[openshell.gateway]` in `gateway.toml`; the enabled key lets an authenticated,
authorized caller's `UpdateSandbox` call through, where a disabled gateway
returns `FAILED_PRECONDITION` ("sandbox updates are disabled; complete the
compatible deployment rollout before activating them").

**Rollout.** Enabling the flag is an operator attestation that the Gateway's
deployment uniformly supports OpenShell's image-update protocol
(`openshell.compute.update-sandbox-configuration`, gateway membership
sandbox-update protocol 1). In HyperShell each Gateway has its own provisioned
PostgreSQL database and a single-replica Deployment, the controller pins the
gateway, supervisor, and sandbox runtime images to the same OpenShell build
(`OPENSHELL_TAG`), and the opt-in's own generation bump rolls exactly that
Gateway's pod (the rendered configuration checksum changes), retiring the
previous process. OpenShell still fails closed at mutation time when a live
gateway membership record does not advertise sandbox-update protocol 1. The
attestation therefore concerns Gateways pinned by `target_bundle` to older
OpenShell builds: an administrator SHALL enable the field only on Gateways
running a compatible build.

**Authorization is unchanged.** The RPC keeps its own OpenShell authorization
(bearer auth, `sandbox:write` scope, workspace user role, active workspace
membership), and the HyperShell policy interceptor keeps its existing
fail-closed binding for `openshell.v1.SandboxUpdates/UpdateSandbox`
(PLAT-PGP-10, PLAT-PGP-11); enabling the opt-in changes neither. Disabling the
opt-in (`false`) stops new updates; previously accepted updates recover
automatically on the next start.

#### Scenario: OSG-CORE-23.01 -- An opted-in Gateway renders the key

- GIVEN a Gateway whose `enable_sandbox_updates` is `true`
- WHEN the control plane reconciles the Gateway
- THEN the Helm values SHALL carry
  `gatewayConfig."openshell.gateway".enable_sandbox_updates = true`
- AND the rendered `gateway.toml` SHALL carry `enable_sandbox_updates = true`
- AND the Gateway's pod SHALL roll because the rendered configuration checksum
  changed

#### Scenario: OSG-CORE-23.02 -- An unset Gateway renders nothing

- GIVEN a Gateway whose `enable_sandbox_updates` is absent or `false`
- WHEN the control plane reconciles the Gateway
- THEN the Helm values SHALL NOT carry the key
- AND the rendered `gateway.toml` SHALL NOT carry `enable_sandbox_updates`
- AND a Gateway whose value was already absent or `false` SHALL NOT roll because
  of this key

#### Scenario: OSG-CORE-23.03 -- The interceptor registration is unchanged

- GIVEN a Gateway reconciled with `enable_sandbox_updates` true or false
- WHEN the control plane renders the policy interceptor registration
- THEN `openshell.v1.SandboxUpdates/UpdateSandbox` SHALL remain bound with
  failure policy `fail_closed`
- AND the binding SHALL NOT depend on the opt-in's value

## Configuration

### Gateway Resource Schema (Consolidated)

| Field | Required | Default | Description |
|---|---|---|---|
| `name` | Yes | - | Resource name (typically `openshell-gateway`) |
| `namespace` | No | API assigned | Read-only Kubernetes namespace derived from the Gateway identifier |
| `image` | No | Supplied by `GATEWAY_IMAGE` env var on the control-plane deployment | Gateway container image reference |
| `supervisor_image` | No | Supplied by `GATEWAY_SUPERVISOR_IMAGE` env var on the control-plane deployment | Supervisor sidecar container image |
| `serverDnsNames` | Yes | - | DNS names for TLS certificate generation |
| `oidc` | No (system-managed) | Generated by the control plane | OIDC authentication configuration; every gateway gets one (see OIDC spec) |
| `oidc.issuer` | System-managed | Generated by the control plane | OIDC issuer URL; always non-empty, and a rendered config without it fails validation (GTW-CFG-01) |
| `oidc.audience` | No | `"openshell-cli"` | Expected `aud` claim value in JWT |
| `oidc.jwks_ttl` | No | `3600` | JWKS key cache retention in seconds |
| `oidc.roles_claim` | No | `""` | Dot-delimited path to roles array in JWT claims |
| `oidc.admin_role` | No | `""` | Role name conferring admin access |
| `oidc.user_role` | No | `""` | Role name conferring standard user access |
| `oidc.scopes_claim` | No | `""` | Dot-delimited path to scopes array in JWT claims |
| `route` | No | - | Route configuration for external exposure |
| `route.host` | No | auto-derived | Hostname for the GRPCRoute |
| `route.certificate` | No | - | Opt-in to a dedicated per-gateway route and external certificate (`route: { certificate: {} }`): a per-tenant Gateway, a per-gateway wildcard Certificate, and a sandbox HTTPRoute. Provision-time only - the API rejects changes to this key after creation (changing certificate mode requires delete and re-provision). Not combinable with `route.host`. See [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) |
| `dedicated_route` | No | `false` | Create-only user request for the dedicated per-gateway route and wildcard certificate: the API server translates it into the `route.certificate` opt-in at create ([`data-model.spec.md`](./data-model.spec.md), "Requirement: Gateway Dedicated Route Request Field", PLAT-DATA-26). Requires the `gateway:dedicated-route-creator` role (or `platform:admin`); readOnly after creation |
| `workspace_mode` | No | `managed` | OpenShell Kubernetes-driver workspace mapping (`shared`, `managed`, `operator`). Platform-managed with one create-time exception: the only caller-settable value is `operator`, requiring the `gateway:operator-workspace-creator` role (or `platform:admin`) and the `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE` API server feature flag, per the per-gateway operator-managed workspace opt-in ([`gateway-operator-workspaces.spec.md`](./gateway-operator-workspaces.spec.md), OSG-OPWS-01). Immutable after creation (OSG-CORE-18) |
| `routeAddress` | - | - | Read-only. External address populated by the control plane |
| `dev_build` | No | `false` | Marks this as a dev/branch build. Control plane passes `hypershell.redhat.io/openshell-dev-build` via Helm `podLabels` onto the gateway workload |
| `dev_build_metadata` | No | - | Dev build provenance (JSONB): `{ref, sha, repo}`. Control plane passes the SHA/ref/repo via Helm `podAnnotations` |
| `enable_sandbox_updates` | No | `false` | Per-gateway opt-in for OpenShell in-place sandbox updates (`openshell.v1.SandboxUpdates/UpdateSandbox`). Writable by `platform:admin` only through REST PATCH (PLAT-DATA-48, SEC-RBAC-36). Rendered as `gatewayConfig."openshell.gateway".enable_sandbox_updates` only when true (OSG-CORE-23) |

> **Database provisioning:** Gateway databases are provisioned automatically by the control plane as a per-gateway database and login role on the platform's gateway database server, using the admin credential Secret mounted into the controller. The Gateway resource carries no database field and gateway creation performs no database placement. See [`openshell-gateway-database.spec.md`](./openshell-gateway-database.spec.md).

### Control Plane Environment Variables

| Variable | Default | Description |
|---|---|---|
| `HYPERSHELL_CLUSTER_PLATFORM` | *(required; no default)* | Host platform: `openshift` or `kubernetes`. Selects platform-specific pod security and SCC integration (OSG-CORE-14). Validated at startup (CTRL-CORE-16). |
| `GATEWAY_IMAGE` | *(required)* | Gateway container image reference with digest (e.g., `quay.io/opendatahub/odh-openshell-gateway:v0.1.11-rhaiv.1@sha256:...`). Sets the default when a Gateway resource does not specify `image`. |
| `GATEWAY_SUPERVISOR_IMAGE` | *(required)* | Supervisor sidecar container image reference with digest (e.g., `quay.io/opendatahub/odh-openshell-supervisor:v0.1.11-rhaiv.1@sha256:...`). Sets the default when a Gateway resource does not specify `supervisor_image`. |
| `GATEWAY_SANDBOX_RUNTIME_CLASS` | *(unset - cluster default RuntimeClass)* | Kubernetes `RuntimeClass` name applied to every sandbox pod on the cluster (e.g. `kata`, `kata-remote`). Passed to the chart as `server.defaultRuntimeClassName`. Omitted from chart values when unset, so sandbox pods carry no `runtimeClassName` field and the cluster default (runc) is used. Requires the named `RuntimeClass` to exist on the cluster. |
| `GATEWAY_WORKSPACE_STORAGE_CLASS` | *(unset - cluster default StorageClass)* | Kubernetes StorageClass name, a DNS-1123 subdomain, for the workspace PVC of every new sandbox on the cluster, e.g. a `WaitForFirstConsumer` class such as `ibmc-vpc-block-metro-10iops-tier`. Passed to the chart as `server.workspaceStorageClass` for every gateway in every workspace mode. Omitted from chart values when unset, so new workspace claims use the cluster default StorageClass. An invalid value fails controller startup. Reaches a gateway at its next Helm install or upgrade; existing workspace claims keep their StorageClass (OSG-CORE-22). |
| `GATEWAY_ALLOWED_POD_LABELS` | *(unset - no client-settable Pod labels)* | Comma-separated Pod label keys or `<prefix>/*` patterns a gateway client may set on its sandbox Pods, e.g. `openclaw.dev/*,app.kubernetes.io/name`. Passed to the chart as `gatewayConfig."openshell.drivers.kubernetes".allowed_pod_labels` for every workspace mode, so an integration that labels its own sandbox Pods (OCE's Harness labels) works on a `managed` gateway; an operator gateway also renders `GATEWAY_OPERATOR_WORKSPACE.allowedPodLabels`, the union of the two apply. Omitted from chart values when unset, leaving the OpenShell driver default. An invalid entry fails controller startup. Resolved on each provisioning pass: an already-converged gateway picks up a change when it is next re-rendered (OSG-CORE-21). |
| `GATEWAY_RESOURCES` | *(unset - requests `cpu: 100m`, `memory: 512Mi`; limits `cpu: 500m`, `memory: 1Gi`)* | Gateway container requests and limits as a JSON Kubernetes `ResourceRequirements` object, e.g. `{"requests":{"cpu":"100m","memory":"512Mi"},"limits":{"cpu":"500m","memory":"1Gi"}}`. Replaces the defaults entirely (not merged). MUST set `limits.memory`; no request may exceed its limit; `claims` is not supported. An invalid value fails controller startup. Applied to every gateway on the cluster on its next reconcile (Helm upgrade, which restarts the gateway pod). The Kind overlay (`deploy/kind`) sets lower requests (`cpu: 50m`, `memory: 128Mi`) with the default limits, so more gateways fit on the single Kind node. |
| `GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER` | `50000` | Durable mutation admission records one caller can hold on each gateway, 1 through 1000000. Passed to the chart as `gatewayConfig."openshell.gateway".mutation_admission_limit_per_caller` on every gateway; `1000` restores OpenShell's default. An invalid value fails controller startup. Reaches a gateway at its next Helm install or upgrade (OSG-CORE-20). |
| `GATEWAY_ADDITIONAL_CA_CONFIGMAP_NAME` | *(unset)* | Operator-owned public destination CA ConfigMap in the controller namespace, with `ca.crt` or `ca-bundle.crt`. Passed to sandbox supervisor trust independently of gateway mTLS, OIDC, and Vault (OSG-TLS-07). |
| `GATEWAY_ADDITIONAL_CA_REQUIRED_CAPABILITY` | *(unset)* | Optional exact capability required in `HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES` before applying the destination CA bundle. Corporate VPN trust uses `network/vpn`; a mismatch disables propagation. |
| `GATEWAY_API_GATEWAY_NAME` | *(required)* | Name of the pre-existing Gateway resource that tenant GRPCRoutes attach to |
| `GATEWAY_API_GATEWAY_NAMESPACE` | `openshift-ingress` | Namespace where the pre-existing Gateway resource lives |
| `GATEWAY_API_BASE_DOMAIN` | auto-detected | Base domain for tenant hostname generation (e.g., `openshell.example.com` → `gw-<ns>.openshell.example.com`) |

### Example: Gateway Manifest (user-declarable fields)

A user or `.hypershell` manifest declares ONLY `name` + placement; `image`, `oidc`,
`route`, `serverDnsNames`, and the other workload fields are control-plane-managed and
appear on reads only, never in a manifest (see
[`data-model.spec.md`](./data-model.spec.md), "Requirement: Gateway Field Ownership and
Write Policy", PLAT-DATA-23). A direct user create (REST, gRPC, or
`hsctl create gateway --dedicated-route`) may additionally carry the create-only
`dedicated_route` request flag, which the API server translates into the
`route.certificate` opt-in (PLAT-DATA-26); the declarative `.hypershell` import may
NOT request it.

```yaml
kind: Gateway
name: openshell-gateway
placement:
  selector:
    - network/public
# image, oidc, route, serverDnsNames, tls_mode, service_type, external_dns,
# credential_driver are control-plane-managed: read-only, not declarable here.
```

---

## RBAC Requirements (Consolidated)

### Control Plane ServiceAccount Permissions

The HyperShell control plane ServiceAccount SHALL have sufficient permissions to create and manage all gateway resources:

```yaml
- apiGroups: [""]
  resources: ["serviceaccounts", "secrets", "configmaps", "services", "persistentvolumeclaims"]
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]

- apiGroups: ["apps"]
  resources: ["deployments"]
  verbs: ["get", "list", "create", "update", "patch", "delete"]

- apiGroups: ["batch"]
  resources: ["jobs"]
  verbs: ["get", "list", "create", "update", "patch", "delete"]

- apiGroups: ["rbac.authorization.k8s.io"]
  resources: ["roles", "rolebindings", "clusterroles", "clusterrolebindings"]
  verbs: ["get", "list", "create", "update", "patch", "delete"]

- apiGroups: ["networking.k8s.io"]
  resources: ["networkpolicies"]
  verbs: ["get", "list", "create", "update", "patch", "delete"]

- apiGroups: ["cert-manager.io"]
  resources: ["issuers", "certificates"]
  verbs: ["get", "list", "create", "update", "patch", "delete"]

- apiGroups: ["gateway.networking.k8s.io"]
  resources: ["gateways", "grpcroutes", "backendtlspolicies"]
  verbs: ["get", "list", "create", "update", "patch", "delete"]

- apiGroups: ["gateway.networking.k8s.io"]
  resources: ["gatewayclasses"]
  verbs: ["get", "list"]
```

### Per-Gateway RBAC Resources Created by the Reconciler

The GatewayReconciler creates RBAC resources within each tenant namespace for the gateway and sandbox pods. See the "Per-Gateway RBAC Resources" requirement above for details.

---

## Upstream Helm Chart Provenance

The control plane installs the OpenShell gateway by supplying values to the upstream Helm chart at reconcile time (`internal/helm/values.go`, `internal/gateway/helm_deploy.go`). This section maps Gateway fields and cluster facts to those chart values. `podLabels` and `podAnnotations` carry branch-build identity. Cert-manager resources and OpenShift adjustments that the chart does not own remain the GatewayReconciler's responsibility.

This section documents which upstream Helm chart values each HyperShell behavior is equivalent to, so that future configuration changes can be traced back to the upstream chart source.

### OpenShell Gateway Helm Chart

- **Chart:** `oci://ghcr.io/nvidia/openshell/helm-chart`
- **Source:** <https://github.com/NVIDIA/OpenShell/tree/main/deploy/helm/openshell>
- **Docs:** <https://docs.nvidia.com/openshell/kubernetes/openshift>, <https://docs.nvidia.com/openshell/kubernetes/managing-certificates>

Each row names a chart value and the HyperShell input that sets it:

| Helm chart value | HyperShell equivalent | Implementation location |
|---|---|---|
| `sandbox.image.{repository,tag,digest}` | Vendored chart default for `[openshell.drivers.kubernetes].default_image`; e2e and Kind preload track it through `OPENSHELL_SANDBOX_IMAGE` | `charts/openshell/values.yaml`, `scripts/sync_openshell_version.py` |
| `server.defaultRuntimeClassName` | `GATEWAY_SANDBOX_RUNTIME_CLASS` env var; omitted from values when unset. The chart conditionally renders this into `gateway.toml` `default_runtime_class_name` and sets `runtimeClassName` on sandbox pods | `internal/helm/values.go` |
| `server.workspaceStorageClass` | `GATEWAY_WORKSPACE_STORAGE_CLASS` env var; omitted from values when unset. The chart renders it into `gateway.toml` `workspace_storage_class`, the `storageClassName` of new sandbox workspace PVCs (OSG-CORE-22) | `internal/config/config.go`, `internal/helm/values.go` |
| `gatewayConfig."openshell.drivers.kubernetes".allowed_pod_labels` | `GATEWAY_ALLOWED_POD_LABELS` env var in every workspace mode, plus an operator gateway's `GATEWAY_OPERATOR_WORKSPACE.allowedPodLabels`; omitted from values when neither is set, so the driver allows no client-settable Pod labels (OSG-CORE-21) | `internal/helm/values.go` |
| `gatewayConfig."openshell.gateway".mutation_admission_limit_per_caller` | `GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER` env var, default `50000` (OSG-CORE-20) | `internal/config/config.go`, `internal/helm/values.go` |
| `gatewayConfig."openshell.gateway".enable_sandbox_updates` | `enable_sandbox_updates` field on the Gateway API resource, set only when true (OSG-CORE-23, PLAT-DATA-48) | `internal/gateway/config.go`, `internal/gateway/helm_deploy.go`, `internal/helm/values.go` |
| `podLabels["hypershell.redhat.io/openshell-dev-build"]` | `Gateway.dev_build`; set only when true | `internal/helm/values.go` |
| `podAnnotations["hypershell.redhat.io/openshell-dev-build-*"]` | `Gateway.dev_build_metadata.{ref,sha,repo}` | `internal/helm/values.go` |
| `pkiInitJob.serverDnsNames={...}` | `serverDnsNames` field on the Gateway API resource. When cert-manager is present, the same names also go to `certManager.serverDnsNames`, because the chart then ignores `pkiInitJob.serverDnsNames` | `internal/helm/values.go` |
| `certManager.enabled=true` | Prerequisite discovery: the control plane checks for the `cert-manager.io` API group through the shared, refreshable dependency discovery (OSG-TLS-01, CTRL-CORE-18), distinguishing present, confirmed-absent, and unknown/unavailable; a transient discovery failure is not treated as confirmed absent and is retried. The present result sets `certManager.enabled` | `internal/gateway/reconciler.go`, `internal/reconciler/reconciler.go`, `internal/helm/values.go` |
| `podSecurityContext.fsGroup=null` | When `HYPERSHELL_CLUSTER_PLATFORM=openshift` (not from discovery): set to null so the SCC assigns `fsGroup` | `internal/helm/values.go` (`buildOpenShiftValues`) |
| `securityContext.runAsUser=null` | When `HYPERSHELL_CLUSTER_PLATFORM=openshift` (not from discovery): set to null so the SCC assigns `runAsUser` | `internal/helm/values.go` (`buildOpenShiftValues`) |
| `server.disableTls=true` | **NOT used.** BackendTLSPolicy re-encrypts traffic from the networking Gateway to the pod, requiring the gateway to serve TLS. TLS remains enabled on all clusters | N/A |
| `server.externalDbSecret` | `openshell-gateway-db-uri`, provisioned by the control plane; the chart injects the Secret's `uri` key as `OPENSHELL_DB_URL`. The chart reads no other key; the database CA is mounted through `server.extraVolumes` and the `uri` uses `sslmode=verify-full` with `sslrootcert` pointing at it | `internal/gateway/database.go`, `internal/helm/values.go` |
| `workload.kind=deployment` | Always Deployment - PostgreSQL is the sole backend | `internal/helm/values.go` |
| `server.dataStorageClass` | **NOT used.** The gateway is a Deployment with no data PVC (OSG-DBS-06), so the chart ignores this value. No control-plane setting exists for it (OSG-CORE-22) | N/A |
| `server.oidc.*` | `oidc` field on the Gateway resource, set as `server.oidc.*` chart values; the chart renders them into `gateway.toml` | `internal/helm/values.go` |
| `replicaCount` | HyperShell uses 1 replica (Deployment default) | N/A |
| `resources` | `GATEWAY_RESOURCES` when set, else requests `cpu: 100m`, `memory: 512Mi` and limits `cpu: 500m`, `memory: 1Gi`. Always set: the chart default is `{}`, which would leave the gateway BestEffort with no memory limit | `internal/helm/values.go`, `internal/helm/resources.go` |

### cert-manager Installation

- **Docs:** <https://docs.nvidia.com/openshell/kubernetes/managing-certificates>

HyperShell test environments install cert-manager via `kubectl apply` (not Helm) for simplicity:

```bash
CERT_MANAGER_VERSION="${CERT_MANAGER_VERSION:-v1.17.1}"
kubectl apply -f "https://github.com/cert-manager/cert-manager/releases/download/${CERT_MANAGER_VERSION}/cert-manager.yaml"
```

The NVIDIA docs recommend cert-manager v1.20+. HyperShell test environments currently pin `v1.17.1` (the version available when this feature was implemented). The version is configurable via the `CERT_MANAGER_VERSION` environment variable.

### OpenShift-Specific Adjustments

- **Docs:** <https://docs.nvidia.com/openshell/kubernetes/openshift>

| NVIDIA doc instruction | HyperShell equivalent |
|---|---|
| `oc adm policy add-scc-to-user privileged -z openshell-gateway-sandbox -n <ns>` | `reconcileOpenShiftSCC()` creates a RoleBinding granting `system:openshift:scc:privileged` ClusterRole to the `openshell-gateway-sandbox` ServiceAccount |
| `--set podSecurityContext.fsGroup=null` | `buildOpenShiftValues()` sets `podSecurityContext.fsGroup` to null in the chart values |
| `--set securityContext.runAsUser=null` | `buildOpenShiftValues()` sets `securityContext.runAsUser` to null in the chart values |
| `--set server.disableTls=true` | **NOT used** - BackendTLSPolicy re-encrypts to the pod |

The NVIDIA docs note that the OpenShift install path is experimental and recommends `server.disableTls=true` for evaluation. HyperShell diverges from this recommendation by keeping TLS enabled, because BackendTLSPolicy re-encrypts traffic from the networking Gateway to the pod, requiring the gateway to terminate TLS on the backend segment.

---

## References

- [OpenShell Gateway Helm Chart](https://github.com/NVIDIA/OpenShell/tree/main/deploy/helm/openshell) - upstream chart source; consult `values.yaml` when adding new gateway configurations
- [NVIDIA OpenShell on OpenShift](https://docs.nvidia.com/openshell/kubernetes/openshift) - OpenShift-specific deployment (SCC, security context, TLS)
- [NVIDIA OpenShell Managing Certificates](https://docs.nvidia.com/openshell/kubernetes/managing-certificates) - cert-manager integration for TLS certificate lifecycle
- [NVIDIA OpenShell Kubernetes Ingress Guide](https://docs.nvidia.com/openshell/kubernetes/ingress) - GRPCRoute and Gateway setup for OpenShell
- [OpenShell Helm Gateway Template](https://github.com/NVIDIA/OpenShell/blob/main/deploy/helm/openshell/templates/gateway.yaml) - Reference Gateway resource
- [OpenShell Helm GRPCRoute Template](https://github.com/NVIDIA/OpenShell/blob/main/deploy/helm/openshell/templates/grpcroute.yaml) - Reference GRPCRoute resource
- [BackendTLSPolicy on OpenShift](https://www.redhat.com/en/blog/backendtlspolicy-expands-gateway-api-transport-security) - Re-encrypt TLS via Gateway API
- [BackendTLSPolicy API Reference](https://gateway-api.sigs.k8s.io/reference/api-types/policy/backendtlspolicy/) - Spec structure and fields
- [Gateway API TLS Guide](https://gateway-api.sigs.k8s.io/guides/tls/) - TLS configuration patterns
- [OpenShell OIDC User Authentication](https://docs.nvidia.com/openshell/latest/kubernetes/access-control#oidc-user-authentication) - OIDC integration
- [OpenShell OIDC Values Reference](https://docs.nvidia.com/openshell/latest/kubernetes/access-control#oidc-values-reference) - OIDC helm values
- [OpenShell Helm Chart - `server.externalDbSecret`](https://github.com/NVIDIA/OpenShell/tree/main/deploy/helm/openshell) - External PostgreSQL integration
- [OpenShell Kubernetes Setup - External DB](https://docs.nvidia.com/openshell/latest/kubernetes/setup) - External DB documentation
- [cert-manager Helm Chart](https://artifacthub.io/packages/helm/cert-manager/cert-manager) - cert-manager installation via Helm (alternative to kubectl apply)
