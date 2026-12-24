# OpenShell Gateway Routing Specification

**Date:** 2026-08-05
**Status:** Draft
**Parent:** `openshell-gateway.spec.md` - core gateway provisioning
**Related:** `openshell-gateway-tls.spec.md` - TLS modes; `openshell-gateway-oidc.spec.md` - OIDC authentication

---

## Purpose

This specification defines how OpenShell gateways are exposed to external clients via the **Gateway API** (GRPCRoute + BackendTLSPolicy). The control plane evaluates Gateway API availability through the shared, refreshable dependency discovery ([`control-plane.spec.md`](./control-plane.spec.md), CTRL-CORE-18) and, when the prerequisite resources are present (OSG-ROUT-02), provisions per-tenant GRPCRoutes that attach to a pre-existing shared Gateway. An administrator provisions the Gateway as cluster infrastructure (similar to a GatewayClass).

---

## Architecture

```
External Client (openshell CLI)
    │  TLS/HTTP2 (ALPN-negotiated)
    ▼
Shared Gateway (openshift-ingress namespace)
    │  Admin-provisioned with wildcard TLS cert (e.g. *.openshell.example.com)
    │  Terminates external TLS, negotiates HTTP/2 via ALPN
    │  GRPCRoute (in tenant namespace) matches on tenant-specific hostname
    │  BackendTLSPolicy: re-encrypts to pod, verifies cert via CA
    ▼
openshell-gateway Service (ClusterIP :8080, tenant namespace)
    ▼
openshell-gateway Pod (tenant namespace)
```

Requires:
- A pre-existing Gateway resource provisioned by an administrator (see `deploy/openshift/infrastructure/GATEWAY-SETUP.md`)
- `GATEWAY_API_GATEWAY_NAME` env var set on the controller
- Hostname: `gw-<tenant-namespace>.<base-domain>` (auto-derived from `GATEWAY_API_BASE_DOMAIN`)

---

## Requirements

### Requirement: OSG-ROUT-02 -- Gateway API Prerequisite Discovery

The control plane SHALL evaluate Gateway API resources through the shared,
refreshable dependency-discovery contract (CTRL-CORE-18), using the present,
confirmed-absent, and unknown/unavailable states. This prerequisite determines
when the controller can reconcile the gateway's configured ingress resources.

For unknown/unavailable dependencies, the controller SHALL report route
provisioning as waiting/retryable and retry with bounded backoff. For a
confirmed-absent prerequisite, it SHALL report the required resources to install.
It SHALL refresh dependency state and resume route provisioning when the required
resources become available (CTRL-CORE-19).

#### Scenario: OSG-ROUT-02.01 -- Gateway API present

- GIVEN discovery confirms the required Gateway, GRPCRoute, and BackendTLSPolicy resources are present
- AND `GATEWAY_API_GATEWAY_NAME` identifies a pre-existing Gateway
- WHEN the control plane reconciles a gateway using Gateway API ingress
- THEN it SHALL reconcile the gateway's ingress resources

#### Scenario: OSG-ROUT-02.02 -- Gateway API confirmed absent

- GIVEN successful discovery confirms a required Gateway API resource is absent
- WHEN the control plane reconciles a gateway using Gateway API ingress
- THEN it SHALL report a prerequisite condition identifying the resource to install
- AND after the resource is installed, the running controller SHALL resume route provisioning

#### Scenario: OSG-ROUT-02.03 -- Gateway API unavailable

- GIVEN discovery of a required Gateway API resource fails with a transport, authorization, or stale-group error
- WHEN the control plane reconciles a gateway using Gateway API ingress
- THEN it SHALL mark route provisioning as waiting/retryable and retry with bounded backoff
- AND gateway provisioning SHALL complete after its required ingress resources are reconciled

---

### Requirement: OSG-ROUT-03 -- Gateway Route Configuration

The Gateway resource SHALL support an optional `route` field that declares external exposure via Gateway API resources.

#### Scenario: OSG-ROUT-03.01 -- Gateway with auto-assigned route host

- GIVEN a Gateway with `route: {}`
- THEN the control plane SHALL create a GRPCRoute in the tenant namespace with a cross-namespace parentRef to the pre-existing shared Gateway
- AND the hostname SHALL be `gw-<tenant-namespace>.<base-domain>`
- AND the derived hostname's first DNS label (e.g., `gw-openshell-a1b2c3d4e5f67890` at 29 chars) SHALL be well within the 63-character DNS label limit (RFC 1123), so no truncation is needed

#### Scenario: OSG-ROUT-03.02 -- Gateway with explicit route host

- GIVEN a Gateway with `route: { host: "custom.example.com" }`
- THEN the control plane SHALL use the provided hostname instead of auto-deriving it
- AND the hostname SHALL be validated as a valid RFC 1123 DNS name before use

#### Scenario: OSG-ROUT-03.03 -- Gateway without route configuration

- GIVEN a Gateway with no `route` field
- THEN no Gateway API resources (GRPCRoute, BackendTLSPolicy) SHALL be created
- AND the gateway SHALL be accessible only via cluster-internal DNS and `kubectl port-forward`

#### Scenario: OSG-ROUT-03.04 -- Route configuration removed from existing Gateway

- GIVEN a Gateway that previously had `route` configuration and associated route resources
- WHEN the `route` field is removed or set to null
- THEN the GatewayReconciler SHALL trigger removal of route-owned resources via Helm upgrade with routing disabled (or Helm uninstall if the gateway is being deleted). The chart manages: GRPCRoute, BackendTLSPolicy, `openshell-gateway-backend-ca` ConfigMap, and associated routing resources
- AND the reconciler SHALL clear the `routeAddress` field on the Gateway resource via the API server
- AND the gateway SHALL revert to cluster-internal-only access

---

### Requirement: OSG-ROUT-12 -- Per-Gateway Dedicated Route and Certificate

A Gateway MAY opt in to a dedicated route and external certificate at provision time by setting `route.certificate` to a bare object (`route: { certificate: {} }`). The opt-in is provision-time only: the API server SHALL reject any change to `route.certificate` after the Gateway exists (changing certificate mode requires deleting and re-provisioning the Gateway). `route.certificate` SHALL NOT be combined with `route.host`.

**User-facing request surface.** A create request SHALL also be able to opt in
through the create-only `dedicated_route` request field
([`data-model.spec.md`](./data-model.spec.md), "Requirement: Gateway Dedicated Route
Request Field", PLAT-DATA-26): when a create sets `dedicated_route = true` and
authors no `route`, the API server translates the request into exactly this opt-in
(`route = {"certificate": {}}`) as a server-applied create
default. The translation is provision-time only (the flag is create-only and
immutable afterwards), gated on the `gateway:dedicated-route-creator` entitlement
or `platform:admin`
([`security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md),
"Requirement: Gateway Dedicated Route Creator Role", SEC-RBAC-20), and rejected
for the declarative `.hypershell` import. The control-plane-authored route path is
unchanged: `route.certificate` remains the platform-managed opt-in the control
plane keys on, and an explicitly authored route wins over the request flag.

Sandbox service URLs on a `managed` gateway follow OSG-ROUT-18, whether or not the gateway has this opt-in (a managed gateway that predates service exposure keeps its deployed routing until cutover, `sandbox-service-exposure.transitional.spec.md`, OSG-SVXT-01). For `shared` and `operator` gateways, the opt-in exists to make OpenShell sandbox service exposure (ExposeService HTTP virtual-hosting) work: a shared spoke-level wildcard certificate covers only one DNS label, so `<sandbox>--<service>.gw-<ns>.<base-domain>` URLs are neither certificate-valid nor routable through the shared Gateway. An opted-in Gateway gets its own domain subtree, its own certificate, and its own load balancer.

The opt-in's shape is validated at the API boundary, not only during provisioning: a create or update whose route document combines `certificate` with `host`, or whose `certificate` value carries fields, SHALL be rejected with an immediate 400 naming the problem - an invalid shape must not be accepted with a 201 and discovered later as an asynchronously failing provisioning pass.

#### Scenario: OSG-ROUT-12.06 -- Invalid opt-in shapes rejected at the API boundary

- GIVEN a Gateway create request with `route: {"host": "x.example.com", "certificate": {}}`
- WHEN the API server processes the request
- THEN it SHALL reject it with 400 and a reason naming that `route.host` is not supported with `route.certificate`
- GIVEN a Gateway create request with `route: {"certificate": {"issuer": "custom"}}`
- WHEN the API server processes the request
- THEN it SHALL reject it with 400 and a reason stating `route.certificate` accepts no fields (the issuer is cluster infrastructure)

For an opted-in Gateway the control plane SHALL create, in the tenant namespace:

1. A cert-manager `Certificate` `openshell-gateway-external`:
   - `secretName: openshell-gateway-external-tls`
   - `dnsNames`: `gw-<ns>.<base-domain>` and `*.gw-<ns>.<base-domain>` (one certificate, one ACME order)
   - `privateKey.rotationPolicy: Always` (cert-manager defines the field at
     `spec.privateKey.rotationPolicy`; a top-level `spec.rotationPolicy` is not
     part of the cert-manager API and is pruned by the API server as an unknown
     field, so writing it there silently drops the policy)
   - `issuerRef` resolved from the `GATEWAY_EXTERNAL_ISSUER` and `GATEWAY_EXTERNAL_ISSUER_KIND` controller env vars. Wildcard SANs require a DNS-01 issuer (e.g. the production `letsencrypt-dns01` ClusterIssuer); a cluster configured with an HTTP-01-only issuer cannot serve opted-in Gateways (documented prerequisite)
2. A per-tenant Gateway API `Gateway` `gw-<ns>` with `gatewayClassName` from `GATEWAY_API_GATEWAY_CLASS` (default `openshift-default`) and two listeners on port 443, both HTTPS/Terminate and both referencing the `openshell-gateway-external-tls` secret:
   - `grpc`: exact hostname `gw-<ns>.<base-domain>`, carries the Gateway's gRPC traffic
   - `sandbox`: wildcard hostname `*.gw-<ns>.<base-domain>`, carries sandbox-service traffic and the per-gateway console

   The per-tenant Gateway SHALL carry an `external-dns.kubernetes.io/hostname` infrastructure annotation listing both DNS records comma-separated (`gw-<ns>.<base-domain>,*.gw-<ns>.<base-domain>`), so external-dns publishes both. On clusters without external-dns, the operator adds the two records manually at provision time (documented fallback).
3. The tenant `GRPCRoute` `openshell-gateway` re-parents onto the per-tenant Gateway (`sectionName: grpc`). Its hostname, the BackendTLSPolicy, the backend-CA ConfigMap, and the `routeAddress` format (`grpcs://<hostname>:443`) are unchanged - the same hostname is now resolved through the per-tenant Gateway's load balancer.
4. An `HTTPRoute` `openshell-gateway-sandbox` with the wildcard hostname `*.gw-<ns>.<base-domain>`, parented on the per-tenant Gateway's `sandbox` listener, forwarding sandbox-service traffic to the `openshell-gateway` Service's HTTP/1.1 backend port (the `http` port, `appProtocol: http`) rather than the gRPC port. Sandbox-service traffic carries plain HTTP and WebSocket, and a WebSocket upgrade cannot traverse an `appProtocol: grpc` (HTTP/2) backend hop - see § Dual-Protocol Backend for Sandbox-Service Traffic (OSG-ROUT-13). The existing BackendTLSPolicy re-encrypt remains in effect (proxy-to-pod leg is TLS with the pod's internal certificate) and covers this port because it targets the `openshell-gateway` Service as a whole, and the Host header SHALL be preserved through the proxy because the gateway's virtual-hosting keys on it.
5. The per-gateway console re-parents onto the per-tenant Gateway's `sandbox` listener with host `console-<ns>.gw-<ns>.<base-domain>`, which the wildcard SAN already covers (see [`openshell-gateway-console.spec.md`](./openshell-gateway-console.spec.md)).

The reconciler SHALL inject both `gw-<ns>.<base-domain>` and `*.gw-<ns>.<base-domain>` into the Gateway's `server_sans` for opted-in Gateways, so the gateway derives its per-gateway base domain for exposed-service URLs (see [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) § Per-Gateway External Certificate).

Teardown: un-routing (removing the `route` field) or deleting an opted-in Gateway SHALL remove the `Certificate`, the per-tenant `Gateway`, and the `HTTPRoute` in addition to the shared-path route resources, so a removed Gateway does not leave a live listener serving its hostname or wildcard.

Provisioning while the certificate issues: a DNS-01 issuance legitimately takes
minutes, longer than any single reconcile pass should block. The reconciler
waits for the `openshell-gateway-external-tls` Secret within a pass through a
short bounded wait (seconds) and requeues on expiry (the existing reconcile
retry loop, not an in-pass sleep), keeping the overall issuance window bounded
at roughly ten minutes measured from the CURRENT issuance attempt: the
`Issuing` condition's last transition while cert-manager is mid-attempt, else
the newest `CertificateRequest`, else the Certificate's creation. A window
start that cannot be resolved counts as expired. While the Secret is still
absent within that window, the `GatewayDeployed` provisioning condition SHALL
read `InProgress` with a message naming certificate issuance, and the Gateway
SHALL stay at phase `Provisioning` - in-flight issuance is NOT a failure and
MUST NOT read as one. `GatewayDeployed` SHALL be `Failed` only when the window
is exhausted, or when the Certificate's own status records a failed issuance
(cert-manager marks the attempt with an `Issuing` condition of `Status=False`
and a failed reason, alongside a recorded last failure time), in which case the
failure message SHALL name what the Certificate's status reports and the
issuer configured by `GATEWAY_EXTERNAL_ISSUER`. In-flight issuance is not a
failure: on a first issuance the `Ready` condition reads `False` with reason
`DoesNotExist` (the Secret does not exist yet), and during a re-issuance the
existing Secret keeps serving so `Ready` stays `True`; the `Issuing` condition
carries the attempt state in both cases.

A converged Gateway (observed generation equals its generation) that meets an
in-flight issuance pass is not re-provisioned by the retry requeue (the
convergence gate suppresses the body); it still recovers, because the phase
stays `Provisioning` and the continuous health reconciler owns the outcome:
it promotes the Gateway to `Running` once the certificate Secret appears and
the route is observed ready, or to `Degraded` when its readiness grace window
expires (see
[`openshell-gateway-health.spec.md`](./openshell-gateway-health.spec.md),
OSG-HLTH-01 "Phase Reflects Workload and Route Readiness", and the Gateway
Exposure Port's readiness contract below).

Readiness for an opted-in Gateway SHALL be observed from the per-tenant Gateway in the tenant namespace: the Gateway Exposure adapter SHALL prefer the per-tenant Gateway when present (see § Gateway Exposure Port).

#### Scenario: OSG-ROUT-12.01 -- Opted-in provisioning creates per-gateway resources

- GIVEN a Gateway created with `route: { certificate: {} }`
- AND `GATEWAY_EXTERNAL_ISSUER` is set on the controller to a DNS-01-capable issuer
- WHEN the GatewayReconciler reconciles the Gateway
- THEN it SHALL create the `Certificate` `openshell-gateway-external` in the tenant namespace with both the exact and the wildcard dnsNames
- AND it SHALL create the per-tenant `Gateway` `gw-<ns>` with the `grpc` and `sandbox` listeners on port 443, both referencing `openshell-gateway-external-tls`
- AND the `GRPCRoute` SHALL parent onto the per-tenant Gateway's `grpc` listener and NOT onto the shared Gateway
- AND it SHALL create the `HTTPRoute` `openshell-gateway-sandbox` with the wildcard hostname, parented on the `sandbox` listener and forwarding to the `openshell-gateway` Service's HTTP/1.1 backend port (`http`, `appProtocol: http`), not the gRPC port

#### Scenario: OSG-ROUT-12.02 -- SAN injection for an opted-in gateway

- GIVEN a Gateway created with `route: { certificate: {} }`
- WHEN the GatewayReconciler renders the gateway configuration
- THEN `server_sans` SHALL contain both `gw-<ns>.<base-domain>` and `*.gw-<ns>.<base-domain>`
- AND for a `shared` or `operator` gateway the gateway SHALL derive the base domain `gw-<ns>.<base-domain>` for exposed-service URLs of the form `<sandbox>--<service>.gw-<ns>.<base-domain>`

#### Scenario: OSG-ROUT-12.03 -- Non-opted-in gateways unchanged

- GIVEN a Gateway with `route: {}` (no `certificate` key)
- WHEN the GatewayReconciler reconciles the Gateway
- THEN it SHALL create only the shared-path route resources (GRPCRoute, BackendTLSPolicy, backend-CA ConfigMap) attaching to the shared Gateway
- AND it SHALL NOT create a per-tenant Gateway, a per-gateway Certificate, or the sandbox HTTPRoute

#### Scenario: OSG-ROUT-12.04 -- Opt-in without GATEWAY_EXTERNAL_ISSUER fails provisioning

- GIVEN a Gateway created with `route: { certificate: {} }`
- AND `GATEWAY_EXTERNAL_ISSUER` is not set on the controller
- WHEN the GatewayReconciler reconciles the Gateway
- THEN provisioning SHALL fail with a descriptive error naming the missing env var
- AND no per-gateway resources SHALL be created

#### Scenario: OSG-ROUT-12.05 -- Un-route removes per-gateway resources

- GIVEN an opted-in Gateway with the per-gateway resources present
- WHEN the `route` field is removed or set to null, or the Gateway is deleted
- THEN the control plane SHALL delete the `Certificate` `openshell-gateway-external`, the per-tenant `Gateway` `gw-<ns>`, and the `HTTPRoute` `openshell-gateway-sandbox`
- AND the `routeAddress` SHALL be cleared
- AND no listener SHALL remain serving the Gateway's hostname or wildcard

#### Scenario: OSG-ROUT-12.08 -- Issuance in progress is InProgress, not a failure

- GIVEN an opted-in Gateway whose `openshell-gateway-external` Certificate has
  been created, but whose `openshell-gateway-external-tls` Secret has not
  appeared yet (an ACME DNS-01 order in flight, within the roughly ten-minute
  issuance window measured from the current issuance attempt)
- WHEN the GatewayReconciler completes a reconcile pass
- THEN the `GatewayDeployed` provisioning condition SHALL read `InProgress`
  with a message naming that the dedicated certificate is being issued
- AND the Gateway SHALL remain at phase `Provisioning` (the pass is not a
  failure)
- AND the pass SHALL fail with a retryable error so the reconcile retry loop
  requeues it, rather than sleeping in-pass beyond the short bounded wait
- AND no per-tenant `Gateway`, `GRPCRoute`-reparent, or `HTTPRoute` SHALL be
  created yet (they reference the not-yet-issued Secret)

#### Scenario: OSG-ROUT-12.09 -- Real issuance failures are reported as failures

- GIVEN an opted-in Gateway whose external TLS Secret has not appeared and the
  current issuance attempt started (or the Certificate was created, when no
  attempt anchor exists) more than the roughly ten-minute issuance window ago
- WHEN the GatewayReconciler completes a reconcile pass
- THEN `GatewayDeployed` SHALL be `Failed` with the actionable message naming
  the Certificate's status conditions and the issuer configured by
  `GATEWAY_EXTERNAL_ISSUER`
- GIVEN an opted-in Gateway whose `openshell-gateway-external` Certificate
  records a failed issuance itself: cert-manager marks the attempt with an
  `Issuing` condition of `Status=False` and a failed reason, with a message
  naming what failed and a recorded last failure time
- WHEN the GatewayReconciler completes a reconcile pass
- THEN `GatewayDeployed` SHALL be `Failed` with a message carrying the
  Certificate's reported failure detail

#### Scenario: OSG-ROUT-12.07 -- dedicated_route create request is translated into the opt-in

- GIVEN a gateway create request with `dedicated_route = true` and no `route`, from
  a caller holding the `gateway:dedicated-route-creator` entitlement (or
  `platform:admin`)
- WHEN the API server processes the create
- THEN the persisted Gateway SHALL carry `route = {"certificate": {}}`
- AND the control plane SHALL reconcile it exactly as a Gateway authored with
  `route: { certificate: {} }`, creating the same per-gateway resources

---

### Requirement: OSG-ROUT-04 -- Shared Gateway (Admin Prerequisite)

The control plane does NOT create Gateway resources. An administrator provisions a shared Gateway as cluster infrastructure, similar to a GatewayClass. All tenant GRPCRoutes attach to this shared Gateway.

**Carve-out:** a Gateway that opts in to a dedicated route and certificate (`route.certificate`, see § Per-Gateway Dedicated Route and Certificate) does not attach to the shared Gateway; for that Gateway the control plane creates and manages a per-tenant Gateway instead. Every other Gateway keeps the shared-Gateway behavior described here.

The Gateway MUST:
- Use a wildcard hostname (e.g. `*.openshell.example.com`) with a cert-manager-issued wildcard TLS certificate
- Allow GRPCRoute attachments from all namespaces (or use a selector that includes tenant namespaces)
- Have a listener named `grpc` on port 443 with HTTPS/Terminate mode

See `deploy/openshift/infrastructure/GATEWAY-SETUP.md` for setup instructions including cert-manager configuration.

The `GATEWAY_API_GATEWAY_NAME` environment variable MUST be set on the controller to the name of this Gateway. The control plane will fail to reconcile routes if it is not set.

---

### Requirement: OSG-ROUT-05 -- GRPCRoute Resource Specification

The GRPCRoute SHALL be created in the tenant namespace with a cross-namespace parentRef pointing to the shared Gateway:

```yaml
apiVersion: gateway.networking.k8s.io/v1
kind: GRPCRoute
metadata:
  name: openshell-gateway
  namespace: <tenant-namespace>
  labels:
    app.kubernetes.io/name: openshell
    app.kubernetes.io/component: gateway
    app.kubernetes.io/managed-by: hypershell-control-plane
    hypershell.redhat.io/managed: "true"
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

The explicit hostname ensures each tenant's GRPCRoute only matches its own subdomain under the wildcard Gateway listener. The backendRef targets the `openshell-gateway` Service in the tenant namespace (same namespace as the GRPCRoute). No `ReferenceGrant` is needed for same-namespace backends.

---

### Requirement: OSG-ROUT-06 -- BackendTLSPolicy for Re-encrypt

The control plane SHALL create a BackendTLSPolicy to enable TLS verification from the shared Gateway to the openshell gateway pod.

- Read `ca.crt` from `openshell-server-tls` Secret
- Create ConfigMap `openshell-gateway-backend-ca` with the CA certificate
- Create BackendTLSPolicy targeting `openshell-gateway` Service
- Validation hostname: `openshell-gateway.<namespace>.svc.cluster.local`

The CA read, the ordered backend-CA ConfigMap and BackendTLSPolicy writes, and
the tolerance for a missing BackendTLSPolicy CRD follow OSG-ROUT-14, OSG-ROUT-15,
and OSG-ROUT-16.

**Note:** BackendTLSPolicy only handles server certificate validation (the ingress proxy verifies the gateway pod's certificate). It does NOT support the proxy presenting a client certificate to the backend. Therefore, in Gateway API routing mode the control plane sets the Helm value `server.tls.enableMtls=false` -- see `openshell-gateway-tls.spec.md` § Client Certificate Verification Conditional on Routing.

---

### Requirement: OSG-ROUT-07 -- Route Address Discovery

The GatewayReconciler SHALL obtain the external route address through the Gateway
Exposure port (see § Gateway Exposure Port) and PATCH it into the Gateway's
`routeAddress` field via the API server. For the Gateway API adapter the address
is deterministic (`grpcs://<hostname>:443`, where `<hostname>` is derived from
the namespace and `GATEWAY_API_BASE_DOMAIN`), so the adapter MAY resolve and
publish it as soon as the hostname is derived, before the shared Gateway
reports readiness.

- Format (Gateway API adapter): `grpcs://<hostname>:443`
- Published during the reconciliation that creates the exposure resources, using the same deterministic hostname as the GRPCRoute
- Stored in the Gateway resource for CLI and console consumption
- The `routeAddress` field records *where* the gateway will be reachable; it does **not** by itself assert readiness, and its publication is only one of several conditions readiness requires. Readiness to serve traffic is reflected by the Gateway `phase` reaching `Running`, which for a routed gateway requires the exposure to be observed Ready - including that `routeAddress` itself is non-empty, that this gateway's own `GRPCRoute` is accepted by its parent Gateway, and that the parent Gateway reports `Programmed=True` with an address (see [`openshell-gateway-health.spec.md`](./openshell-gateway-health.spec.md) § Phase Reflects Workload and Route Readiness and § Gateway Exposure Port below, `OSG-ROUT-08`). The console and CLI SHALL NOT present the gateway as ready to connect until `phase` is `Running`, even though `routeAddress` may be populated earlier.
- `hsctl get gateways` displays the routeAddress
- If the address cannot be resolved (for example `GATEWAY_API_BASE_DOMAIN` is unset), the `routeAddress` SHALL remain empty

Readiness evaluation (§ Gateway Exposure Port, `OSG-ROUT-08`) and the bounded
provisioning-pass poll for route readiness (§ Provisioning-Pass Route
Readiness Poll, `OSG-ROUT-17`) SHALL treat `routeAddress` as
published whenever the Gateway's currently persisted field is non-empty, not
only when the current reconciliation pass itself resolved and saved it. When a
pass's own attempt to resolve or persist the address does not succeed - the
resolution errors or returns empty, or the PATCH that saves it fails - a
`routeAddress` already published by an earlier pass SHALL continue to count as
published. A gateway SHALL NOT be reported as having no route address merely
because the current pass did not re-resolve or re-save a value that was
already published.

#### Scenario: OSG-ROUT-07.01 -- Already-published address survives a pass that cannot re-resolve it

- GIVEN a Gateway whose `routeAddress` was published by an earlier reconciliation pass
- WHEN a later pass's own attempt to resolve the address returns an error or empty, or fails to persist a newly resolved address
- THEN readiness evaluation and the provisioning-pass route-readiness poll SHALL still use the previously published `routeAddress`
- AND SHALL NOT report the route address as unpublished

### Requirement: OSG-ROUT-08 -- Gateway Exposure Port

External exposure of a gateway - both **resolving the route address/URL** and
**observing readiness** - SHALL be accessed through an application-owned port so
the reconciler and health loop are decoupled from any single exposure backend.
The Gateway API implementation SHALL be one adapter behind this port; additional
adapters (e.g. OpenShift `Route`, passthrough `Route`) are expected and SHALL be
addable without changing the reconciler or health-reconciliation logic.

The port SHALL expose at least:

- **Address resolution** - given a gateway and its route configuration, return
  the external route address (e.g. `grpcs://<host>:443`), or empty if it cannot
  be resolved.
- **Readiness observation** - given a gateway, return whether its external
  exposure is currently Ready, along with a short human-readable reason when it
  is not. For the Gateway API adapter, Ready requires all of:
  - the relevant Gateway API `Gateway` - the per-gateway dedicated `Gateway`
    when the gateway has opted in via `route.certificate` (§ Per-Gateway
    Dedicated Route and Certificate, `OSG-ROUT-12`), otherwise the shared
    Gateway - reports condition `Programmed=True` with a non-empty
    `.status.addresses`;
  - this gateway's own `GRPCRoute` `openshell-gateway` (§ GRPCRoute Resource
    Specification, `OSG-ROUT-05`) is accepted by that parent. A GRPCRoute MAY
    carry several `status.parents` entries for the same parent name and
    namespace (for example, reported by distinct controllers or listeners);
    the adapter SHALL report the route as accepted when **any** entry whose
    `parentRef` matches the parent's name, namespace, and `sectionName`
    (`grpc`, per `OSG-ROUT-05`) reports both `Accepted=True` and
    `ResolvedRefs=True`. A non-matching entry, or a matching entry that
    happens to be evaluated first and reports `False`, SHALL NOT suppress a
    later matching entry that reports `True`;
  - each `Accepted`/`ResolvedRefs` condition consulted above is trusted only
    when its `observedGeneration` equals the GRPCRoute's own
    `metadata.generation`. A condition whose `observedGeneration` is behind
    the route's current generation - for example an `Accepted=True` left over
    from before a Helm retry re-applied the route - SHALL be treated as not
    yet accepted, never as a stale `True` carried over from the prior
    generation;
  - the Gateway resource's `routeAddress` field (§ Route Address Discovery,
    `OSG-ROUT-07`) has already been published (non-empty), reflecting the
    currently persisted value rather than only a value resolved during the
    current evaluation (see `OSG-ROUT-07`).

  A parent Gateway reporting `Programmed=True` does not by itself mean this
  tenant's route is Ready: the shared Gateway reports `Programmed=True` for
  every tenant as soon as any one tenant's `GRPCRoute` attaches to it,
  independent of this gateway's own `GRPCRoute`. The adapter SHALL NOT report
  Ready on parent-Gateway readiness alone.

The reconciler and `GatewayHealthReconciler` SHALL depend only on the port's
address and readiness results, never on Gateway API types directly. The Gateway
API adapter SHALL read the relevant `Gateway` object's and this gateway's own
`GRPCRoute` object's status using the typed `sigs.k8s.io/gateway-api` client.

> **Scope note:** provisioning of the backend-specific resources (Gateway,
> GRPCRoute, BackendTLSPolicy for the Gateway API adapter) MAY
> also move behind this port as adapters are added; at minimum, address
> resolution and readiness observation SHALL be behind it.

#### Scenario: OSG-ROUT-08.01 -- Gateway API adapter reports not-ready before Programmed

- GIVEN a routed Gateway whose parent Gateway API `Gateway` reports
  `Programmed=False` or has an empty `.status.addresses`
- WHEN the reconciler queries readiness through the Gateway Exposure port
- THEN the port SHALL report the exposure as not Ready
- AND SHALL provide a reason (e.g. "gateway not programmed")

#### Scenario: OSG-ROUT-08.02 -- Gateway API adapter reports ready when fully accepted

- GIVEN a routed Gateway whose parent Gateway API `Gateway` reports
  `Programmed=True` with a non-empty `.status.addresses`
- AND this gateway's own `GRPCRoute` reports `Accepted=True` and
  `ResolvedRefs=True` for that parent
- AND the Gateway resource's `routeAddress` has been published
- WHEN the reconciler queries readiness through the Gateway Exposure port
- THEN the port SHALL report the exposure as Ready

#### Scenario: OSG-ROUT-08.03 -- New exposure backend added without touching the reconciler

- GIVEN a future OpenShift `Route`-based exposure adapter implementing the
  Gateway Exposure port
- WHEN it is registered as the active adapter
- THEN the reconciler and health-reconciliation logic SHALL consume its address
  and readiness results without code changes to their phase-decision logic

#### Scenario: OSG-ROUT-08.04 -- Parent Gateway programmed but this gateway's own GRPCRoute is not yet accepted

- GIVEN a routed Gateway whose parent Gateway API `Gateway` reports
  `Programmed=True` with a non-empty `.status.addresses` (for the shared
  Gateway, because another tenant's `GRPCRoute` already attached)
- AND this gateway's own `GRPCRoute` does not yet exist, or exists but its
  `status.parents` entry for that parent does not yet report both
  `Accepted=True` and `ResolvedRefs=True`
- WHEN the reconciler queries readiness through the Gateway Exposure port
- THEN the port SHALL report the exposure as not Ready
- AND SHALL provide a reason (e.g. "GRPCRoute not accepted")

#### Scenario: OSG-ROUT-08.05 -- GRPCRoute accepted but routeAddress not yet published

- GIVEN a routed Gateway whose parent Gateway API `Gateway` reports
  `Programmed=True` and whose own `GRPCRoute` reports `Accepted=True` and
  `ResolvedRefs=True` for that parent
- AND the Gateway resource's `routeAddress` field is still empty
- WHEN the reconciler queries readiness through the Gateway Exposure port
- THEN the port SHALL report the exposure as not Ready
- AND SHALL provide a reason (e.g. "route address not yet published")

#### Scenario: OSG-ROUT-08.06 -- Route accepted on a later matching parent entry, not the first

- GIVEN a routed Gateway whose own `GRPCRoute` carries two `status.parents` entries whose `parentRef` matches the parent's name, namespace, and `sectionName`
- AND the first matching entry reports `Accepted=False`
- AND the second matching entry reports `Accepted=True` and `ResolvedRefs=True`, both at the GRPCRoute's current `metadata.generation`
- AND the parent Gateway reports `Programmed=True` with a non-empty `.status.addresses`, and `routeAddress` has been published
- WHEN the reconciler queries readiness through the Gateway Exposure port
- THEN the port SHALL report the exposure as Ready

#### Scenario: OSG-ROUT-08.07 -- Stale Accepted condition after a Helm retry re-applies the route

- GIVEN a routed Gateway whose `GRPCRoute` was re-applied by a Helm retry, advancing its `metadata.generation`
- AND the matching `status.parents` entry still reports `Accepted=True` and `ResolvedRefs=True` with an `observedGeneration` from before the re-apply
- WHEN the reconciler queries readiness through the Gateway Exposure port
- THEN the port SHALL report the exposure as not Ready
- AND SHALL provide a reason (e.g. "GRPCRoute condition is stale for the current generation")

---

### Requirement: OSG-ROUT-09 -- Gateway API Configuration

| Variable | Default | Description |
|---|---|---|
| `GATEWAY_API_GATEWAY_NAME` | *(required)* | Name of the pre-existing Gateway resource that tenant GRPCRoutes attach to |
| `GATEWAY_API_GATEWAY_NAMESPACE` | `openshift-ingress` | Namespace where the pre-existing Gateway resource lives |
| `GATEWAY_API_BASE_DOMAIN` | auto-detected | Base domain for tenant hostname generation (e.g., `openshell.example.com` → `gw-<ns>.openshell.example.com`) |
| `GATEWAY_EXTERNAL_ISSUER` | *(required when any Gateway opts in via `route.certificate`)* | Name of the DNS-01-capable issuer (e.g. `letsencrypt-dns01`) that issues per-gateway wildcard certificates. Wildcard SANs require DNS-01; a cluster with only an HTTP-01 issuer cannot serve opted-in Gateways |
| `GATEWAY_EXTERNAL_ISSUER_KIND` | `ClusterIssuer` | Kind of the issuer named by `GATEWAY_EXTERNAL_ISSUER` |
| `GATEWAY_API_GATEWAY_CLASS` | `openshift-default` | GatewayClass used by controller-created per-tenant Gateways for opted-in Gateways |

### Requirement: OSG-ROUT-10 -- Gateway Exposure Configuration

| Variable | Default | Description |
|---|---|---|
| `GATEWAY_ROUTE_READY_TIMEOUT` | `10m` | Grace window a routed gateway's external exposure may remain not-Ready (e.g. Gateway API `Programmed=False` / no address, while a cloud load balancer provisions) after the Deployment is Ready, before the control plane transitions the `phase` to `Degraded`. Load balancer provisioning commonly exceeds the Deployment readiness window, so this is deliberately longer than the provisioning Deployment-readiness wait. |

The grace window governs only the `Provisioning → Degraded` transition for
exposure that never becomes Ready; it is not a hard deadline that stops
observation. The control plane SHALL keep observing the exposure after the window
elapses, so a gateway that eventually becomes programmed returns to `Running`.

---

### Requirement: OSG-ROUT-17 -- Provisioning-Pass Route Readiness Poll

Once a routed gateway's Deployment is observed Ready, the provisioning
reconciliation pass SHALL poll the Gateway Exposure port (§ Gateway Exposure
Port, `OSG-ROUT-08`) for a bounded window before the pass returns, so a route
that is accepted promptly promotes the gateway to `Running` within the same
pass rather than waiting for the next continuous-health-reconciler tick. This
poll is synchronous within a single provisioning pass. It is distinct from,
and much shorter than, the `GATEWAY_ROUTE_READY_TIMEOUT` grace window (§
Gateway Exposure Configuration, `OSG-ROUT-10`), which governs the
continuous health reconciler's separate, longer-running observation across
many reconcile cycles.

- The poll SHALL run for up to 90 seconds, checking exposure readiness every 2
  seconds.
- WHEN the exposure becomes Ready within the poll window, the provisioning
  pass SHALL set the Gateway `phase` to `Running` before returning.
- WHEN the poll window elapses without the exposure becoming Ready, the
  provisioning pass SHALL leave the `phase` at `Provisioning` and return; it
  SHALL NOT set `phase` to `Degraded` on this account alone. The continuous
  health reconciler continues observing the exposure and enforces the longer
  `GATEWAY_ROUTE_READY_TIMEOUT` grace window (`OSG-ROUT-10`), promoting the
  gateway to `Running` once the exposure becomes Ready, or to `Degraded` once
  that grace window elapses without it.
- A gateway with no route configuration is not subject to this poll: its
  `phase` is set to `Running` on Deployment readiness alone (§ Gateway Route
  Configuration, `OSG-ROUT-03`).

#### Scenario: OSG-ROUT-17.01 -- Route becomes Ready within the in-pass poll window

- GIVEN a routed Gateway whose Deployment has just become Ready during a provisioning pass
- WHEN the Gateway Exposure port reports the exposure Ready within 90 seconds of that pass polling it
- THEN the provisioning pass SHALL set the Gateway `phase` to `Running` before returning

#### Scenario: OSG-ROUT-17.02 -- Route still not Ready when the in-pass poll window elapses

- GIVEN a routed Gateway whose Deployment has just become Ready during a provisioning pass
- WHEN the Gateway Exposure port does not report the exposure Ready within 90 seconds of that pass polling it
- THEN the provisioning pass SHALL leave the Gateway `phase` at `Provisioning` and return
- AND SHALL NOT set the `phase` to `Degraded`
- AND the continuous health reconciler SHALL continue to enforce the `GATEWAY_ROUTE_READY_TIMEOUT` grace window (`OSG-ROUT-10`)

---

### Requirement: OSG-ROUT-11 -- RBAC for Routing Resources

The control-plane ServiceAccount needs permissions in two namespaces:

**Tenant namespaces** (ClusterRole):
```yaml
- apiGroups: ["gateway.networking.k8s.io"]
  resources: ["grpcroutes", "backendtlspolicies"]
  verbs: ["get", "list", "create", "update", "patch", "delete"]
```

**`openshift-ingress` namespace** (Role + RoleBinding):
```yaml
- apiGroups: ["gateway.networking.k8s.io"]
  resources: ["gateways"]
  verbs: ["get", "list"]
```

The `openshift-ingress` Role is deployed via `controller-gateway-rbac.yaml` in the deploy manifests. The controller only needs read access to the shared Gateway (it no longer creates or deletes Gateway resources).

---

### Requirement: OSG-ROUT-13 -- Dual-Protocol Backend for Sandbox-Service Traffic

The `openshell-gateway` Service SHALL expose two application ports that target
the **same** gateway pod port (the pod's `grpc` container port), each declaring a
different `appProtocol` so the ingress proxy dials the matching upstream protocol
per port:

- The gRPC port (name `grpc`, `appProtocol: grpc`) carries the Gateway's own gRPC
  traffic. The proxy dials this port over HTTP/2.
- A second HTTP/1.1 port (name `http`, `appProtocol: http`) carries OpenShell
  sandbox service exposure (ExposeService) traffic. The proxy dials this port over
  HTTP/1.1.

Both ports SHALL point at the same backend pod port (`targetPort: grpc`). The
gateway pod serves gRPC and HTTP on that one listener and selects the protocol per
connection, so two Service ports with different `appProtocol` values resolve to the
one pod port without a second container listener.

The `grpc` Service port SHALL be 8080, the gateway listener port (the chart's
`service.port`), and the `http` Service port SHALL be 8090. The control plane
SHALL leave the chart's `service.servicePort` value unset, so the chart exposes
the listener port on the `grpc` Service port. Several consumers use the `grpc`
port number directly: the `GRPCRoute` backend, the console's in-cluster gateway
URL (OSG-CON-04), and the Kubernetes driver's `grpc_endpoint`, which the chart
derives from the Service port and which each sandbox keeps as its callback
endpoint from creation. The `http` port is a HyperShell-local addition to the
vendored chart (`charts/patches/`, OSG-HELM-02). Its number SHALL differ from the
`grpc` and `metrics` Service ports.

The sandbox `HTTPRoute` (`openshell-gateway-sandbox`, see § Per-Gateway Dedicated
Route and Certificate, OSG-ROUT-12) SHALL send its `backendRefs` to the `http`
port, while the `GRPCRoute` SHALL keep sending its `backendRefs` to the `grpc`
port. The `BackendTLSPolicy` re-encrypt SHALL cover both ports; it targets the
`openshell-gateway` Service as a whole (no port `sectionName`), so its validation
CA and validation hostname (`openshell-gateway.<namespace>.svc.cluster.local`)
apply to the HTTP/1.1 port without a separate policy.

The gateway serves this sandbox-service traffic itself only outside managed
mode: it virtual-hosts each request by its Host header and forwards it to the
sandbox. For `shared` and `operator` gateways the control plane SHALL set
`gatewayConfig."openshell.gateway".enable_gateway_service_routing: true`, so the
rendered `gateway.toml` turns this path on. Since upstream PR 5672 (gateway
0.1.10), the chart turns it off for Kubernetes when the value is not set.
Without it, every sandbox service URL on those gateways stops working, and no
build or unit test fails.

For `managed` gateways the control plane SHALL render
`enable_gateway_service_routing: false` in every pass, from the first
provisioning pass of a new gateway, whether or not application ingress is
configured on the cluster. Application traffic for a managed gateway uses the
application Gateway (OSG-ROUT-18) and SHALL NOT fall back to gateway-mediated
forwarding or to the dedicated sandbox HTTPRoute, including while application
ingress is missing or unavailable. Once a managed gateway runs with the value
`false`, no path SHALL turn it on again: full provisioning, drift repair, a
retry, a controller restart, a change of controller defaults, an exposure
change, and an outage of application ingress all keep `false`. A managed
gateway therefore serves no gateway-mediated service URL: neither
`<sandbox>--<service>.gw-<ns>.<base-domain>` nor the in-cluster
`<workspace>--<sandbox>.openshell.localhost` form. Its services are reachable
only through the application Gateway, and only while exposure is `enabled` for
the gateway (`sandbox-service-exposure.spec.md`).

A managed gateway that existed before service exposure keeps its effective
deployed value until an owner or administrator confirms an explicit cutover or
turns exposure off; see
[`sandbox-service-exposure.transitional.spec.md`](sandbox-service-exposure.transitional.spec.md)
(OSG-SVXT-01 to OSG-SVXT-04).

A sandbox keeps the supervisor that it started with until the sandbox restarts.
So, when a Gateway moves to a newer pinned OpenShell release through its target
bundle (PLAT-DATA-33), the upgraded gateway SHALL continue to serve the services
of sandboxes that were created on the previous release, as well as those of
sandboxes created after the upgrade. The live OpenShell upgrade test
(`skills/tooling/test-openshell-upgrade/SKILL.md`) currently skips service
exposure checks. This requirement remains unverified by that test until
managed application ingress is available to the test environment (#1497).

On a `managed` gateway with service exposure enabled, sandboxes that keep
running across the move to OpenShell v0.1.13-rhaiv.1 serve their services
again after they restart; see
[`openshell-gateway-routing.transitional.spec.md`](openshell-gateway-routing.transitional.spec.md)
(OSG-RTXT-01).

**Why a second port is required.** Sandbox-service traffic includes plain HTTP and
WebSocket. A WebSocket upgrade is an HTTP/1.1 mechanism (RFC 6455); HTTP/2 removed
the `Upgrade` mechanism (RFC 7540 sections 8.1.1 and 8.1.2.2), and its only HTTP/2
equivalent (RFC 8441 extended `CONNECT`) requires both ends to support it, which
this backend does not. An `appProtocol: grpc` port makes the proxy dial the backend
over HTTP/2, so a WebSocket upgrade over that path fails (the proxy returns `503`
with `upstream connect error or disconnect/reset before headers`). Routing
sandbox-service traffic to an `appProtocol: http` port makes the proxy dial HTTP/1.1
and the upgrade completes end to end.

**Sidecar caveat.** This dual-port-to-one-pod-port arrangement works because the
gateway pod has no service-mesh sidecar; the per-tenant Gateway dials the pod
directly. If the gateway pod ever gains a sidecar, the HTTP/1.1 path SHALL instead
use a separate container listener on its own `targetPort` rather than a second
Service port aliasing the gRPC pod port (see istio/istio#36185).

#### Scenario: OSG-ROUT-13.01 -- WebSocket service reachable over the dedicated route

- GIVEN an opted-in (dedicated-route) `shared` or `operator` Gateway whose sandbox exposes a WebSocket service
- WHEN a client opens a WebSocket connection to `<sandbox>--<service>.gw-<ns>.<base-domain>` through the per-tenant Gateway's `sandbox` listener
- THEN the `openshell-gateway-sandbox` HTTPRoute SHALL forward the request to the Service's `http` port (`appProtocol: http`)
- AND the proxy SHALL dial the backend over HTTP/1.1 and the upgrade SHALL complete (`101 Switching Protocols`)
- AND the service SHALL exchange WebSocket frames end to end

#### Scenario: OSG-ROUT-13.02 -- gRPC path unchanged

- GIVEN the same opted-in Gateway
- WHEN a gRPC client reaches the Gateway through its `grpc` listener
- THEN the `GRPCRoute` SHALL forward to the Service's `grpc` port (`appProtocol: grpc`)
- AND the proxy SHALL dial the backend over HTTP/2 exactly as before this dual-protocol change

#### Scenario: OSG-ROUT-13.03 -- Both Service ports target one pod port

- GIVEN the `openshell-gateway` Service
- WHEN its ports are inspected
- THEN it SHALL expose a `grpc` port 8080 (`appProtocol: grpc`) and an `http` port 8090 (`appProtocol: http`)
- AND both SHALL set `targetPort: grpc`, resolving to the single gateway pod container port
- AND the Helm values that the control plane computes for the gateway SHALL NOT set `service.servicePort`

#### Scenario: OSG-ROUT-13.04 -- Gateway service routing by workspace mode

- GIVEN a gateway that the control plane creates and renders, in any workspace mode
- WHEN the chart renders its `gateway.toml`
- THEN `[openshell.gateway]` SHALL contain `enable_gateway_service_routing = true` for `shared` and `operator` modes
- AND it SHALL contain `enable_gateway_service_routing = false` for `managed` mode, from the first provisioning pass

#### Scenario: OSG-ROUT-13.05 -- Services exposed before an OpenShell upgrade keep working

**Verification gap:** The automated upgrade test currently skips this scenario;
managed application ingress qualification is tracked in #1497.

- GIVEN a Gateway on the previous pinned OpenShell release with a running sandbox that exposes an HTTP service
- WHEN the Gateway is upgraded in place to the newly pinned release through its target bundle (PLAT-DATA-33)
- THEN a request to that service URL through the gateway's sandbox-service ingress SHALL succeed after the upgrade, while the sandbox still runs the supervisor that it started with
- AND a sandbox created after the upgrade SHALL serve an exposed HTTP service through the same ingress

#### Scenario: OSG-ROUT-13.06 -- Managed gateway routing stays off

- GIVEN a managed gateway whose deployed `gateway.toml` contains `enable_gateway_service_routing = false`
- WHEN a full provisioning pass runs for a `target_bundle` change with a controller whose defaults differ, the controller restarts, and the application Gateway is unavailable
- THEN every rendered `gateway.toml` for the gateway SHALL contain `enable_gateway_service_routing = false`
- AND no request for a service host of the gateway SHALL be forwarded through the OpenShell gateway

---

### Requirement: OSG-ROUT-14 -- Backend CA Read Distinguishes Absent From Failed

When the control plane reads `ca.crt` from the `openshell-server-tls` Secret to
build the backend-CA material, it SHALL distinguish a genuinely absent CA from a
failed read. A Secret that is `NotFound`, or that is present without a `ca.crt`
key, is a genuine "no CA" state and MAY proceed without the backend-CA ConfigMap
and BackendTLSPolicy. Any other error reading the Secret (for example a transient
API failure) SHALL be surfaced so the reconcile pass retries. The control plane
SHALL NOT read a failed Secret read as "no CA" and SHALL NOT disable backend TLS
verification on the strength of an unconfirmed read.

#### Scenario: OSG-ROUT-14.01 -- Transient read failure retries instead of disabling backend TLS

- GIVEN a routed Gateway whose `openshell-server-tls` Secret read fails transiently
- WHEN the control plane reconciles the route resources
- THEN it SHALL return an error so the pass is retried
- AND it SHALL NOT skip the backend-CA ConfigMap and BackendTLSPolicy as if the CA were absent

#### Scenario: OSG-ROUT-14.02 -- Genuinely absent CA proceeds without backend TLS material

- GIVEN a routed Gateway whose `openshell-server-tls` Secret is absent or has no `ca.crt` key
- WHEN the control plane reconciles the route resources
- THEN it SHALL treat the CA as absent
- AND it MAY proceed without creating the backend-CA ConfigMap or BackendTLSPolicy

---

### Requirement: OSG-ROUT-15 -- Dependent BackendTLSPolicy Requires a Durable Backend CA

The backend-CA ConfigMap (`openshell-gateway-backend-ca`) and the BackendTLSPolicy
that references it SHALL be reconciled as an ordered, fail-closed pair. A create or
update failure on the backend-CA ConfigMap SHALL be surfaced, and the control
plane SHALL NOT create or update the dependent BackendTLSPolicy after a failed
ConfigMap write. A BackendTLSPolicy SHALL NOT be left referencing a missing or
stale CA ConfigMap.

#### Scenario: OSG-ROUT-15.01 -- ConfigMap write failure stops before the dependent policy

- GIVEN a routed Gateway whose backend-CA ConfigMap create or update fails
- WHEN the control plane reconciles the route resources
- THEN it SHALL surface the ConfigMap write error
- AND it SHALL NOT create or update the BackendTLSPolicy that references that ConfigMap

---

### Requirement: OSG-ROUT-16 -- BackendTLSPolicy Errors Tolerated Only When the CRD Is Absent

Reconciling the BackendTLSPolicy SHALL tolerate only the case where the
BackendTLSPolicy CRD is not installed on the cluster (the Gateway API transport
policy is unavailable); that case MAY be logged and skipped. Every other error
(for example an RBAC denial, a conflict, or an API outage) SHALL be surfaced so
the reconcile pass retries, rather than being logged and discarded.

#### Scenario: OSG-ROUT-16.01 -- Missing CRD is tolerated

- GIVEN a cluster where the BackendTLSPolicy CRD is not installed
- WHEN the control plane reconciles the BackendTLSPolicy
- THEN it SHALL treat the absent CRD as a tolerated, skipped step without failing the pass

#### Scenario: OSG-ROUT-16.02 -- Non-CRD errors are surfaced

- GIVEN a cluster where the BackendTLSPolicy CRD is installed
- AND reconciling the BackendTLSPolicy fails with an RBAC, conflict, or API-outage error
- WHEN the control plane reconciles the BackendTLSPolicy
- THEN it SHALL surface the error so the pass is retried
- AND it SHALL NOT discard the error as if the CRD were absent

---

### Requirement: OSG-ROUT-18 -- Dedicated Application Gateway for Sandbox Services

Application traffic to services that users expose in sandboxes on a `managed`
gateway SHALL enter through one dedicated **application Gateway** per cluster
and SHALL be forwarded directly to the supervisor application listener of the
owning sandbox. This path is separate from the gateway's control endpoint
(OSG-ROUT-03 to OSG-ROUT-08) and from the dedicated route and certificate of
OSG-ROUT-12. The full behavior (discovery, host validation, authentication,
encryption, fail-closed controls and safe activation) is defined in
[`sandbox-service-exposure.spec.md`](sandbox-service-exposure.spec.md); this
requirement fixes the ingress boundary.

- **One separate Gateway.** The application Gateway SHALL be a Gateway API
  `Gateway` of the `openshift-default` GatewayClass, served by the OpenShift
  Gateway controller (`openshift.io/gateway-controller/v1`) with its own
  operator-managed Envoy deployment. It SHALL NOT share a listener or an Envoy
  deployment with the shared OpenShell Gateway (`GATEWAY_API_GATEWAY_NAME`). The
  platform deployment provides it, named by the service-exposure configuration
  (OSG-SVCX-21). The control plane SHALL verify it and SHALL NOT create, change
  or delete it.
- **Existing ingress unchanged.** Service exposure SHALL NOT change the shared
  OpenShell Gateway, its listeners or the routes attached to it, the
  OpenShift Routes of the web console, API server and Keycloak, the default
  IngressController, or the operator-owned mesh configuration.
- **Listener.** The application Gateway SHALL terminate HTTPS on port 443 for
  `*.<application domain>` with the cluster's public application wildcard
  certificate (OSG-SVCX-15). Its listener SHALL admit `HTTPRoute`s only from
  trusted namespaces that the control plane manages.
- **Per-service resources.** For each exposed service that passes route
  validation (OSG-SVCX-08), the control plane SHALL reconcile one `HTTPRoute`
  whose only hostname is the exact service host, attached to the application
  Gateway listener. Its backend SHALL be a selectorless `Service` with a
  control-plane-owned `EndpointSlice` that lists only the verified supervisor
  pod IP and the supervisor application listener port (normally 9443). Each
  backend SHALL have a `BackendTLSPolicy` (OSG-SVCX-23). A cross-namespace
  reference SHALL exist only where an object requires it, and each SHALL be
  permitted by a `ReferenceGrant` scoped to that object. When the service is
  withdrawn, the control plane SHALL delete these resources.
- **One path, no fallback.** Exposing a service SHALL NOT issue a new public
  certificate or create an OpenShift Route. The control plane SHALL NOT use the
  `TLSRoute` API, a wildcard OpenShift Route, a cluster-wide change of the
  IngressController wildcard policy, a TLS passthrough entry point, a HyperShell
  application proxy or sidecar, or a second route controller. When the
  application Gateway cannot serve a service with every required control, the
  control plane SHALL serve no application traffic for it and SHALL report
  exposure as `unavailable` with a reason that names application ingress
  (OSG-SVCX-21, OSG-SVCX-25).
- Application traffic SHALL NOT pass through the OpenShell gateway
  (OSG-ROUT-13), including during an outage of the application Gateway.

#### Scenario: OSG-ROUT-18.01 -- One wildcard for many services

- GIVEN two managed gateways on one cluster, each with two exposed services
- WHEN the services are discovered
- THEN each service SHALL be served under the one wildcard certificate of the cluster's application domain
- AND no new public certificate or OpenShift Route SHALL be created
- AND each service SHALL have exactly one exact-host `HTTPRoute` attached to the application Gateway

#### Scenario: OSG-ROUT-18.02 -- Hybrid-only client accepted, classical-only client rejected

- GIVEN the application Gateway of a cluster
- WHEN a client offers only `X25519MLKEM768`
- THEN the TLS 1.3 handshake SHALL succeed with that group and ALPN `h2`
- AND WHEN a client offers only `X25519`
- THEN the handshake SHALL fail

#### Scenario: OSG-ROUT-18.03 -- Application Gateway not ready

- GIVEN a cluster whose configured application Gateway is absent, not accepted or not programmed
- WHEN a managed gateway on that cluster has exposure enabled
- THEN no application route SHALL be served
- AND the gateway's exposure state SHALL be `unavailable` with a reason that names application ingress
- AND the control plane SHALL NOT create or change a Gateway to repair it

#### Scenario: OSG-ROUT-18.04 -- No gateway fallback during an ingress outage

- GIVEN a managed gateway with exposed services
- WHEN the application Gateway is unavailable
- THEN requests for the service hosts SHALL fail
- AND no request SHALL be forwarded through the OpenShell gateway

#### Scenario: OSG-ROUT-18.05 -- Existing Gateway and Routes stay unchanged

- GIVEN a cluster with the shared OpenShell Gateway, its attached `GRPCRoute`s and `HTTPRoute`s, and the web console, API server and Keycloak Routes
- WHEN service exposure becomes `enabled` on a gateway and users expose services
- THEN the shared OpenShell Gateway's spec, listeners and attached routes SHALL be unchanged
- AND the platform Routes SHALL be unchanged
- AND a client of a shared OpenShell Gateway listener SHALL negotiate TLS exactly as before

#### Scenario: OSG-ROUT-18.06 -- Route from an untrusted namespace is not admitted

- GIVEN the application Gateway listener
- WHEN an `HTTPRoute` in a namespace that the control plane does not manage names a service host
- THEN the application Gateway SHALL NOT admit that route
- AND requests for the host SHALL reach only the backend of the control-plane-owned route

#### Scenario: OSG-ROUT-18.07 -- Backend lists only the verified supervisor

- GIVEN an exposed service with a verified supervisor pod
- WHEN its backend is inspected
- THEN the `Service` SHALL have no selector
- AND its `EndpointSlice` SHALL list only the verified supervisor pod IP and the application listener port
- AND after the supervisor is replaced the `EndpointSlice` SHALL list only the new verified pod

---

## Debugging Reference

| Symptom | Root Cause | Fix |
|---|---|---|
| Wrong TLS certificate served | DNS pointing to wrong LB (e.g. OpenShift default router instead of shared Gateway) | Verify DNS CNAME points to the shared Gateway's LB address |
| `hsctl apply` creates gateway but no external access | No `route` field on Gateway resource | Add `route: {}` to the Gateway resource |
| Gateway pods Ready but phase stuck `Provisioning`, then `Degraded` after the grace window | The shared Gateway API `Gateway` reports `Programmed=False` / no ADDRESS (cloud LB not provisioned, DNS/quota failure) | `oc get gateway -n $GATEWAY_API_GATEWAY_NAMESPACE $GATEWAY_API_GATEWAY_NAME -o wide`; inspect `.status.conditions` and events on the Gateway / its ELB |
| Gateway pods Ready and the shared Gateway already `Programmed=True`, but phase stays `Provisioning` (not `Running`) | This gateway's own `GRPCRoute` has not yet been accepted by the shared Gateway (e.g. a Helm apply retry is still in flight), or `routeAddress` has not yet been published | `oc get grpcroute -n <tenant-ns> openshell-gateway -o yaml`; inspect `status.parents` for `Accepted`/`ResolvedRefs`, and check the Gateway resource's `routeAddress` field |
| `status.parents` already shows `Accepted: "True"` right after a Helm retry re-applies the route, but phase stays `Provisioning` | The condition's `observedGeneration` is behind the GRPCRoute's current `metadata.generation`; the controller has not yet re-stamped it for the new generation | `oc get grpcroute -n <tenant-ns> openshell-gateway -o jsonpath='{.metadata.generation}'` and compare against `status.parents[*].conditions[*].observedGeneration`; wait for them to match rather than trusting the pre-reapply `True` (see OSG-ROUT-08) |
| `GATEWAY_API_GATEWAY_NAME is required` error | Env var not set on controller | Set `GATEWAY_API_GATEWAY_NAME` to the pre-existing Gateway name |
| `peer sent no certificates` in gateway logs, client gets `upstream connect error or disconnect/reset before headers` | Gateway requires client certs (mTLS) but ingress proxy cannot present them | Verify the gateway is reconciled in Gateway API routing mode the reconciler sets `server.tls.enableMtls=false`; other modes keep the chart default (see TLS spec) |
| WebSocket upgrade over a dedicated route returns `503` `upstream connect error or disconnect/reset before headers. reset reason: remote reset` while plain HTTP returns `200` | The sandbox HTTPRoute points at an `appProtocol: grpc` (HTTP/2) backend port; HTTP/2 cannot carry a WebSocket upgrade | Point the sandbox HTTPRoute at the Service's `http` port (`appProtocol: http`); see OSG-ROUT-13 |

---

## References

- [NVIDIA OpenShell Kubernetes Ingress Guide](https://docs.nvidia.com/openshell/kubernetes/ingress)
- [BackendTLSPolicy on OpenShift](https://www.redhat.com/en/blog/backendtlspolicy-expands-gateway-api-transport-security)
- [BackendTLSPolicy API Reference](https://gateway-api.sigs.k8s.io/reference/api-types/policy/backendtlspolicy/)
- [Gateway API TLS Guide](https://gateway-api.sigs.k8s.io/guides/tls/)
