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

Managed application URLs SHALL follow OSG-ROUT-18 independently of this opt-in. The legacy opt-in was designed to make OpenShell sandbox service exposure (ExposeService HTTP virtual-hosting) work: a shared spoke-level wildcard certificate covers only one DNS label, so `<sandbox>--<service>.gw-<ns>.<base-domain>` URLs are neither certificate-valid nor routable through the shared Gateway. An opted-in Gateway gets its own domain subtree, its own certificate, and its own load balancer.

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
   - `rotationPolicy: Always`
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
- AND only for legacy routes outside managed mode the gateway SHALL derive the base domain `gw-<ns>.<base-domain>` for exposed-service URLs of the form `<sandbox>--<service>.gw-<ns>.<base-domain>`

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

The sandbox `HTTPRoute` (`openshell-gateway-sandbox`, see § Per-Gateway Dedicated
Route and Certificate, OSG-ROUT-12) SHALL send its `backendRefs` to the `http`
port, while the `GRPCRoute` SHALL keep sending its `backendRefs` to the `grpc`
port. The `BackendTLSPolicy` re-encrypt SHALL cover both ports; it targets the
`openshell-gateway` Service as a whole (no port `sectionName`), so its validation
CA and validation hostname (`openshell-gateway.<namespace>.svc.cluster.local`)
apply to the HTTP/1.1 port without a separate policy.

Managed gateways SHALL disable gateway-mediated sandbox-service forwarding.
The dedicated HTTPRoute SHALL NOT provide a fallback for managed gateways.
The legacy HTTP/1.1 description applies only outside managed mode. Direct
application ingress follows OSG-ROUT-18 and supports managed mode exclusively.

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

- GIVEN a legacy dedicated route outside managed mode whose sandbox exposes a WebSocket service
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
- THEN it SHALL expose a `grpc` port (`appProtocol: grpc`) and an `http` port (`appProtocol: http`)
- AND both SHALL set `targetPort: grpc`, resolving to the single gateway pod container port

#### Scenario: OSG-ROUT-13.04 -- Gateway service routing by workspace mode

- GIVEN any gateway the control plane renders, in any workspace mode
- WHEN the chart renders its `gateway.toml`
- THEN `[openshell.gateway]` SHALL contain `enable_gateway_service_routing = true` only for shared and operator modes
- AND managed mode SHALL set the value to false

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

### Requirement: OSG-ROUT-18 -- Direct application ingress

A managed gateway with service discovery enabled SHALL use discovery-only client identities, hashed
single-label names, and direct supervisor HTTP and WebSocket ingress. This mode
SHALL disable gateway-mediated application routing and SHALL be independent of
the dedicated-route mode in OSG-ROUT-13. Verified TLS 1.3 with hybrid key
exchange SHALL be required at the edge and on the supervisor connection.
Authentication SHALL default on, with host-only browser sessions. Native gRPC is outside the required protocol set. Only authenticated services SHALL receive
verified identity headers. The management API SHALL require explicit
confirmation before removing authentication and bind the decision to the
observed installation. Removal, replacement or expiry SHALL revoke the override.

#### Scenario: OSG-ROUT-18.01 -- Shared wildcard and distinct service owners

- GIVEN two installations that expose the same workspace, sandbox and service names
- WHEN an operator uses the OpenShell CLI to expose each service
- THEN each URL SHALL identify its own supervisor under one wildcard
- AND the controller SHALL register exact OAuth callbacks without further user action
- AND the web page and same-origin WebSocket SHALL share a browser login
- AND HTTP/2 web requests SHALL use the same access policy

#### Scenario: OSG-ROUT-18.02 -- Installation-scoped access

- GIVEN a current service visible to a gateway owner or administrator in hsctl and the console
- WHEN the operator confirms public access
- THEN the proxy SHALL remove caller credentials and identity before forwarding
- AND a stale decision SHALL NOT change a replacement service
- AND the operator SHALL be able to restore authentication

#### Scenario: OSG-ROUT-18.03 -- Managed service configuration

- GIVEN a managed gateway on a cluster configured for application ingress
- WHEN a gateway administrator enables service discovery through a gateway update
- THEN the API SHALL persist the desired setting and advance gateway generation
- AND the controller SHALL configure the Helm release, reader, application certificate and discovery subscription for that installation
- AND the discovery grant SHALL be limited to the default workspace
- AND the controller SHALL report only its own cluster's inventory over authenticated gRPC
- AND the console and hsctl SHALL use authenticated REST for inventory and service policy changes
- AND the CLI SHALL support list services, get service and update service, with list apps as an alias

#### Scenario: OSG-ROUT-18.04 -- Discovery before the first exposure

- GIVEN a new managed gateway on a cluster with application ingress configured
- WHEN provisioning completes without any exposed services
- THEN discovery SHALL run with a dedicated reader and gateway-specific application trust
- AND neither an OAuth2 Proxy workload nor a Keycloak application client SHALL be required
- WHEN OpenShell exposes a service with a valid, unexpired route to a ready supervisor
- THEN OpenShell SHALL return its URL under `*.apps.<cluster-domain>` without a HyperShell action
- AND the controller SHALL provision one isolated OAuth2 Proxy and confidential Keycloak client for that gateway, shared by its services
- AND ingress SHALL deny requests until authentication and routing are ready
- AND after the last route expires or is removed the controller SHALL reclaim idle authentication resources after a short grace period

#### Scenario: OSG-ROUT-18.05 -- Owner disables all service exposure

- GIVEN protected and public services on a managed gateway
- WHEN an owner disables exposure and the controller reconciles the change
- THEN discovery SHALL stop, all routes and public grants SHALL be withdrawn and the authentication resources SHALL be reclaimed
- AND new requests and upgrades SHALL fail even if OpenShell retains service declarations
- AND gateway forwarding SHALL remain disabled through restarts
- AND re-enabling SHALL require a supported gateway and restore eligible routes with authentication required

#### Scenario: OSG-ROUT-18.06 -- Identity and tenant isolation

- GIVEN two gateways using the same wildcard certificate at the edge
- WHEN a browser signs in through the configured Red Hat SSO broker
- THEN the callback SHALL be restricted to the exact registered service origin and the proxy SHALL use secure, HttpOnly, host-only `__Host-` session cookies
- AND any authenticated broker user MAY reach the protected application, which owns further authorization
- AND ingress SHALL strip caller-supplied identity and proxy credentials and forward verified identity only on authenticated routes
- AND an ambiguous host, unexpected supervisor address or invalid application certificate SHALL fail closed

#### Scenario: OSG-ROUT-18.07 -- CLI management across gateways

- GIVEN a caller with services on multiple gateways they own or administer
- WHEN the caller runs `hsctl list services` or its alias `hsctl list apps`
- THEN the list SHALL include the owning gateway, workspace, sandbox, service, address and access state
- AND `--gateway` SHALL narrow results to the named gateway or ID
- AND `hsctl get service ID` SHALL return only a uniquely identified authorized service
- AND `hsctl update service ID --authentication public` SHALL require `--confirm-public`
- AND `--authentication required` SHALL restore the sign-in requirement
- AND `hsctl update gateway ID --service-discovery-enabled=false` SHALL disable the whole gateway's exposure
- AND omitting the flag on subsequent updates SHALL preserve that choice

#### Scenario: OSG-ROUT-18.08 -- Upgrade a pre-existing managed gateway

- GIVEN a live managed gateway created before service discovery and an OpenShell version supporting both `WatchServiceRoutes` and the supervisor application listener
- WHEN the feature migration runs for the first time
- THEN it SHALL enable discovery and advance the desired generation without replacing the gateway, changing its workspace mode or modifying access bindings
- AND the controller SHALL reconcile missing listener and discovery configuration even when the recorded generation has already converged
- AND authentication resources SHALL remain lazy as in OSG-ROUT-18.04
- AND later migrations SHALL preserve an explicit disable
- AND the controller SHALL NOT restart running sandboxes without per-sandbox confirmation and SHALL NOT fall back to gateway forwarding
- AND shared, operator and unknown workspace modes SHALL be ineligible for direct discovery, service inventory and exposure controls

#### Scenario: OSG-ROUT-18.09 -- Select a supervisor for replacement

- GIVEN a connected managed gateway with discovery enabled
- WHEN the controller observes a ready OpenShell supervisor without the application listener in the gateway's managed default workspace
- THEN it SHALL report the sandbox name and a version binding the sandbox ID and supervisor pod UID through SyncServices
- AND the API SHALL require explicit confirmation for that version at `POST /api/hypershell/v1/gateways/{id}/services/restart`
- AND a matching pending request SHALL return 202 with the same operation still pending
- AND a different pending target, stale inventory or stale version SHALL return 409
- AND the controller SHALL check workspace ownership, sandbox identity, listener configuration and discovery enablement before stopping the selected supervisor

#### Scenario: OSG-ROUT-18.10 -- Resume an interrupted restart

- GIVEN an accepted restart with a unique operation ID and an immutable target
- WHEN a process restarts or a heartbeat or OpenShell acknowledgement is lost
- THEN the API SHALL persist each phase before dispatch and redeliver pending work for the same operation
- AND the controller SHALL read OpenShell state and use distinct stable request IDs for StopSandbox and StartSandbox, without directly deleting pods
- AND a stopped sandbox matching the original ID SHALL progress to starting even without a supervisor pod
- AND starting and verifying SHALL never repeat the stop, and an observed replacement sandbox identity SHALL prevent further mutations
- AND success SHALL require a new ready supervisor for the same sandbox with the application listener enabled
- AND an undispatched request SHALL expire after 15 seconds, dispatched recovery SHALL be bounded to 15 minutes and terminal status SHALL remain visible for one minute of continued heartbeats

#### Scenario: OSG-ROUT-18.11 -- Configuration-only restart

- GIVEN service exposure requires a listener on a pre-existing managed supervisor
- WHEN the controller reports restart eligibility and again before stopping the sandbox
- THEN the supervisor container image reference SHALL exactly match the managed Kubernetes driver's configured supervisor image reference
- AND absent, unreadable or mismatched configuration SHALL prevent a stop
- AND the API SHALL reject confirmation without affirmative eligibility and SHALL NOT dispatch a queued stop after loss of eligibility
- AND service exposure SHALL NOT select a new bundle or change the gateway or supervisor image
- AND the controller SHALL still recover an already stopped sandbox as in OSG-ROUT-18.10
