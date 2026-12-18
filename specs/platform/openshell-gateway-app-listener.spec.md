# OpenShell Gateway Supervisor Application Listener Specification

**Date:** 2026-12-11
**Status:** Draft
**Issue:** [#1127](https://github.com/openshift-online/hypershell/issues/1127) (slice C)
**Related:** [`openshell-gateway-helm-adoption.spec.md`](./openshell-gateway-helm-adoption.spec.md) (values mapping and release ownership, OSG-HELM), [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) (the gateway's own CA and certificate lifecycle, OSG-TLS), [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) (gateway-mediated routing, the other application access path, OSG-ROUT), [`openshell-gateway-secret-rotation.spec.md`](./openshell-gateway-secret-rotation.spec.md) (what renews what, OSG-ROT)

## Purpose

An OpenShell supervisor can serve the sandbox services it owns directly, on its
own TLS listener, instead of relaying them through the gateway. That listener is
the endpoint service discovery advertises: discovery returns a hostname and the
supervisor Pod IP that services it, and an ingress solution routes to that Pod
with the application hostname preserved as `Host` and TLS SNI.

The chart renders neither the certificate the listener serves nor a policy that
lets anything reach it. It renders the listener settings and mounts a Secret the
operator must provision, and the Kubernetes driver's per-sandbox deny-all
NetworkPolicy blocks the listener port. This specification owns the platform's
half: the per-gateway chart values, the listener certificate from the gateway's
own CA, the additive ingress NetworkPolicy, and the lifecycle and rotation rules
that follow from the listener reading its key material once at startup.

The listener is off by default. Turning it on is deployment configuration, so no
existing gateway changes behaviour until an operator enables it.

## Architecture

```
client -> hub wildcard certificate -> shared Gateway -> HTTPRoute (exact hash)
        -> selector-less Service + EndpointSlice (supervisor Pod IP)   [slice H]
        -> BackendTLSPolicy (validation.hostname = hash, CA = gateway CA)
        -> supervisor application listener :9443  <-- this spec
             certificate: openshell-app-tls, *.<base domain>, gateway CA
             reachable because of the additive ingress NetworkPolicy
        -> sandbox workload on the sandbox loopback
```

The listener is the isolation boundary, not the edge: the supervisor selects the
route on SNI, drops an SNI it does not own, and answers `421` when `Host` differs
from SNI. `validation.hostname` is an SNI selector plus a chain check against the
gateway's CA; it is not a hostname check on the supervisor certificate.

## Requirements

### Requirement: OSG-APPL-01 -- Per-Gateway Listener Enablement

The GatewayReconciler SHALL enable the supervisor application listener for a
gateway by rendering two OpenShell chart values for that gateway, sourced from
deployment configuration rather than from the Gateway resource:

- `[openshell.supervisor.app_listener]`: `enabled = true`, `port = 9443`,
  `base_url = https://<GATEWAY_API_BASE_DOMAIN>`.
- `[openshell.drivers.kubernetes.sandbox_runtime.app_listener]`:
  `tls_secret_name = openshell-app-tls`.

Both sections are free-form `gatewayConfig` keys, so the vendored chart needs no
change for them (OSG-HELM-03). The switch SHALL be
`HYPERSHELL_APP_LISTENER_ENABLED`, defaulting to `false`. With it off, neither
section SHALL be rendered and the chart default (listener off) applies. With it
on, every gateway the control plane provisions or upgrades gets both sections;
each gateway's values, certificate and policy are its own.

`GATEWAY_API_BASE_DOMAIN` names the shared Gateway's wildcard domain, which is
also the domain every hashed service hostname lives under. Enabling the listener
without it SHALL fail the reconcile closed with a message naming the variable,
rather than render a listener with a wrong base URL or certificate.

**Verification:** Test -- the values builder and the rendered chart are covered by
unit tests.

#### Scenario: OSG-APPL-01.01 -- Off by default

- GIVEN `HYPERSHELL_APP_LISTENER_ENABLED` is unset or `false`
- WHEN the control plane builds a gateway's chart values
- THEN it SHALL render neither `[openshell.supervisor.app_listener]` nor
  `[openshell.drivers.kubernetes.sandbox_runtime.app_listener]`
- AND the gateway SHALL start no application listener
- AND no listener certificate or ingress NetworkPolicy SHALL be created

#### Scenario: OSG-APPL-01.02 -- Enabled renders both sections per gateway

- GIVEN `HYPERSHELL_APP_LISTENER_ENABLED=true` and
  `GATEWAY_API_BASE_DOMAIN=apps.example.com`
- WHEN the control plane builds a gateway's chart values
- THEN it SHALL render `enabled = true`, `port = 9443` and
  `base_url = "https://apps.example.com"` in
  `[openshell.supervisor.app_listener]`
- AND it SHALL render `tls_secret_name = "openshell-app-tls"` in
  `[openshell.drivers.kubernetes.sandbox_runtime.app_listener]`
- AND the chart SHALL accept those values without a chart change

#### Scenario: OSG-APPL-01.03 -- Enabled without a base domain fails closed

- GIVEN `HYPERSHELL_APP_LISTENER_ENABLED=true`
- AND `GATEWAY_API_BASE_DOMAIN` is unset or blank
- WHEN the control plane prepares a gateway's reconcile
- THEN it SHALL fail the pass with an error naming `GATEWAY_API_BASE_DOMAIN`
- AND it SHALL NOT render listener values, a certificate or a policy

---

### Requirement: OSG-APPL-02 -- Listener Certificate From the Gateway's Own CA

The GatewayReconciler SHALL create, in the gateway's namespace, a cert-manager
`Certificate` named `openshell-app-tls` that issues the Secret of the same name.
The certificate SHALL be issued by the chart's per-tenant CA `Issuer`
(`openshell-gateway-ca-issuer`, the same CA the Gateway's BackendTLSPolicy pins
against) and SHALL carry the single-level wildcard `<base domain>` SAN - that is,
`*.<GATEWAY_API_BASE_DOMAIN>` and nothing else.

One certificate covers the whole listener: the supervisor builds its acceptor
with `with_single_cert`, no client authentication and no SNI certificate
selection, so there is nothing to select between. In hashed hostname mode every
service hostname is exactly one DNS label, so one wildcard covers every hostname
the gateway can mint. Using the gateway's own CA means the public
certificate count stays at one wildcard per hub, however many gateways it holds.

Because the Kubernetes driver mounts the Secret into every supervisor it starts,
the provisioning pass SHALL wait for the issued Secret before reporting the
gateway deployed, and SHALL fail with an actionable cause (naming the
Certificate, cert-manager and the Secret) if it is not issued in time. A gateway
reported deployed behind a missing Secret would leave supervisors that cannot
start.

#### Scenario: OSG-APPL-02.01 -- The certificate chains to the gateway CA

- GIVEN the listener is enabled for a gateway
- WHEN the reconciler creates the `openshell-app-tls` Certificate
- THEN its `issuerRef` SHALL name `openshell-gateway-ca-issuer` as an `Issuer` in
  the gateway's namespace
- AND its `secretName` SHALL be `openshell-app-tls`

#### Scenario: OSG-APPL-02.02 -- One wildcard covers every hashed hostname

- GIVEN `GATEWAY_API_BASE_DOMAIN=apps.example.com`
- WHEN the reconciler renders the listener certificate
- THEN its SANs SHALL be exactly `*.apps.example.com`
- AND it SHALL NOT be issued by a public or per-hostname issuer

#### Scenario: OSG-APPL-02.03 -- Provisioning waits for the issued Secret

- GIVEN the listener is enabled for a gateway
- WHEN cert-manager has issued the `openshell-app-tls` Secret
- THEN the provisioning pass SHALL complete
- AND when it has not issued the Secret within the wait window the pass SHALL
  fail with the issuance cause in the `GatewayDeployed` condition message, not a
  generic deployment failure

---

### Requirement: OSG-APPL-03 -- Additive Ingress NetworkPolicy

The GatewayReconciler SHALL create, in the gateway's namespace, a
`NetworkPolicy` that admits the Gateway's namespace to the supervisor
application listener port. The policy SHALL select only supervisor Pods
(`openshell.ai/boundary-role: supervisor`), SHALL admit ingress only from the
namespace holding the Gateway that routes to them
(`kubernetes.io/metadata.name` = that namespace, `GATEWAY_API_GATEWAY_NAMESPACE`
for a shared Gateway, the gateway's own namespace for a per-tenant Gateway), and
SHALL admit only TCP port 9443.

The policy is additive: NetworkPolicies can only add allowances, so the
Kubernetes driver's per-sandbox deny-all policy keeps its own rules and workload
Pods stay unreachable. Without this policy every route to the listener fails with
a connection timeout - the driver's deny-all policy blocks 9443 today.

#### Scenario: OSG-APPL-03.01 -- The Gateway namespace reaches the listener port

- GIVEN the listener is enabled for a gateway in namespace `openshell-abc`
- AND the shared Gateway lives in namespace `openshift-ingress`
- WHEN the reconciler creates the ingress NetworkPolicy
- THEN it SHALL select Pods labelled `openshell.ai/boundary-role: supervisor`
- AND it SHALL admit ingress from `kubernetes.io/metadata.name:
  openshift-ingress`
- AND it SHALL admit only TCP port 9443

#### Scenario: OSG-APPL-03.02 -- The allowance is additive and narrow

- GIVEN the driver's per-sandbox deny-all policy already exists
- WHEN the listener's ingress NetworkPolicy is created
- THEN the driver's policy SHALL be left unchanged
- AND only supervisor Pods SHALL become reachable on 9443, not sandbox workload
  Pods and not any other port

#### Scenario: OSG-APPL-03.03 -- The admitted namespace follows the Gateway

- GIVEN a gateway with the dedicated per-gateway certificate entitlement
  (`route.certificate`), whose Gateway lives in the gateway's own namespace
- WHEN the reconciler creates the ingress NetworkPolicy
- THEN it SHALL admit that namespace, not the shared Gateway's

---

### Requirement: OSG-APPL-04 -- Lifecycle and Rotation

The listener's certificate and NetworkPolicy are control-plane-owned objects in
the gateway's namespace, and their lifecycle SHALL follow the listener switch.
With the switch off for a gateway, the reconciler SHALL remove both, so turning
the listener off does not leave an issued certificate or an open port behind.
Both SHALL carry `hypershell.redhat.io/managed=true`, so the existing teardown
sweep reclaims them when a gateway's namespace survives deletion.

The supervisor reads its certificate and key once, when it binds the listener, so
replacing the Secret's contents does not reload the listener. Rotation therefore
requires restarting the supervisor Pod, and the operator procedure SHALL say so
([`docs/runbooks/gateway-app-listener.md`](../../docs/runbooks/gateway-app-listener.md)).
cert-manager still renews the Certificate; the restart is what makes the new
material take effect. This differs from the gateway's own server certificate,
which is reloaded without a restart (OSG-ROT-03).

#### Scenario: OSG-APPL-04.01 -- Disabling removes both resources

- GIVEN a gateway that has a listener certificate and ingress policy
- WHEN `HYPERSHELL_APP_LISTENER_ENABLED` is off and the gateway is re-provisioned
- THEN both objects SHALL be deleted
- AND a second pass with nothing to delete SHALL succeed

#### Scenario: OSG-APPL-04.02 -- Teardown reclaims both resources

- GIVEN a gateway being deleted whose namespace survives
- WHEN the labelled-resource sweep runs
- THEN the listener certificate and ingress policy SHALL be deleted with the
  gateway's other managed resources

#### Scenario: OSG-APPL-04.03 -- Renewal needs a supervisor Pod restart

- GIVEN cert-manager has renewed the `openshell-app-tls` Secret
- WHEN the running supervisor Pod has not restarted
- THEN it SHALL keep serving the previous certificate
- AND the runbook SHALL tell the operator to restart the supervisor Pod to pick up
  the renewed material

**Verification:** Inspection -- the pinned supervisor reads its PEM pair in
`bind()`, before the listener starts (upstream NVIDIA/OpenShell#5994), so a
replaced Secret cannot reload a running listener. The restart procedure is a
runbook step, not an automated behavior.

## Scope Notes

- **Workspace modes.** In `shared` workspace mode every sandbox, including its
  supervisor, runs in the gateway's namespace, so the policy in OSG-APPL-03
  covers it. In `managed` and `operator` workspace modes the driver places
  supervisor Pods in per-workspace namespaces, which a gateway-scoped policy does
  not cover; the reconciler logs that gap, and the ingress reconcile
  (`#1127` slice H) owns the per-workspace allowance because it is the component
  that knows which namespace owns a discovered route.
- **Not this specification.** Rows in the platform database, the ingress
  reconcile (HTTPRoute, selector-less Service, EndpointSlice, BackendTLSPolicy),
  discovery itself, and the console are later slices of the same issue. Gateway
  values continue to enable gateway-mediated service routing
  (`enable_gateway_service_routing`), so enabling the listener adds an access
  path rather than switching the existing one off; retiring it belongs to the
  slice that serves traffic through the listener.
