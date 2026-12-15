# Managed sandbox services

This Kustomize component gives `hypershell-controller` the application
ingress configuration for managed sandbox service exposure
(`specs/platform/sandbox-service-exposure.spec.md`). Include it in the
platform overlay that contains `hypershell-controller`. Deploy the matching API
server and run its migrations first.

The component adds no sidecar, no passthrough Service and no ingress rule.
Sandbox service traffic uses one platform-provided OpenShift application
Gateway per cluster (OSG-ROUT-18, OSG-SVCX-21). Neither the browser nor
hsctl needs Kubernetes access.

## Rollout status

Do not deploy this component to production until a human approves the
coordinated rollout recorded on issue #1435. The replacement routes need the
external prerequisites below.

## Gateway-mediated routing (OSG-ROUT-13, OSG-SVXT)

* **New managed gateways** render `enable_gateway_service_routing = false`
  from their first provisioning pass. They never serve gateway-mediated URLs
  (`<sandbox>--<service>.gw-<ns>.<base-domain>` or in-cluster
  `<workspace>--<sandbox>.openshell.localhost`). Their services use only the
  application Gateway. When application ingress is missing, their services
  are not reachable; there is no fallback through the OpenShell gateway.
* **Existing managed gateways** keep their effective deployed value until an
  owner or administrator confirms a cutover, or turns exposure off
  (`specs/platform/sandbox-service-exposure.transitional.spec.md`). The
  controller records the value in `gateway_service_routing` (`legacy` or
  `disabled`) and keeps it through full provisioning, retries, controller
  restarts, drift repair and upgrades. It never turns an off value on. When it
  cannot read the deployed value, it defers the change and reports
  `service_routing_state_unknown`.
* Discovery, a stored exposure setting and application ingress becoming ready
  do not start a cutover. A cutover needs the owner's confirmation of the
  reviewed impact (console Services tab, `POST
  /api/hypershell/v1/gateways/{id}/services/cutover`, or
  `hsctl update gateway ID --service-routing=direct --confirm-cutover`).
* After a cutover or an opt-out, `gateway_service_routing` is `disabled` and no
  path renders `true` again.

### Order of deployment

Deploy so that no new managed gateway is provisioned by a control plane that
predates this change, because an older control plane renders `true` for every
gateway. For example, pause gateway creation on the cluster until the new
control plane runs, or deploy the API server and the control plane together.

### Rollback

Rollback must not turn gateway-mediated routing on again (OSG-SVXT-03). To
stop application traffic, deny it at the application Gateway controls
(OSG-SVCX-05) or turn exposure off per gateway. After any gateway on a cluster
has `gateway_service_routing: disabled` from a cutover or an opt-out, do not
deploy a control-plane build that predates the routing record on that cluster:
it would render `true` on the next provisioning pass. Rolling back the API
server keeps the added columns unless the migration's down step runs; running
it loses stored exposure choices and routing records, so do not run it after a
cutover.

Until every gate is met, the controller reports service exposure as
`unavailable` (or `not_evaluated` for a gateway with no recorded choice, or
`legacy_routing` for an existing gateway that keeps gateway-mediated routing),
with the reason code of the unmet gate. It creates no route, Service,
EndpointSlice, TLS policy, Envoy configuration or identity-provider client.
The application Gateway route renderer is not in this change. With every
gate met, the controller reports `enabling` with the reason
`application_routes_pending` and serves no route.

## Deployment inputs

Provide these resources in `hypershell-system` through the existing
credential and certificate delivery systems.

* The ConfigMap `hypershell-services` supplies `apps.json`:

  ```json
  {
    "Domain": "apps.hyp0.infra.hypershell.app",
    "GatewayName": "openshift-default",
    "GatewayNamespace": "openshift-ingress",
    "ListenerName": "https",
    "TLSEnforcementApproval": "",
    "SystemNamespace": "hypershell-system",
    "Issuer": "https://sso.example.com/realms/hypershell",
    "IssuerCA": "/etc/hypershell-issuer/ca.crt",
    "AdminID": "hypershell-service-manager",
    "AdminSecretFile": "/etc/hypershell-issuer/client"
  }
  ```

  `GatewayNamespace` defaults to `openshift-ingress` and `ListenerName` to
  `https`.
* The Secret `hypershell-service-issuer` supplies `ca.crt` for the broker and
  `client` for the controller's Keycloak administration credential.

## Gates (OSG-SVCX-21)

| Reason code | Gate |
|---|---|
| `application_ingress_not_configured` | `Domain` is empty. |
| `application_gateway_not_configured` | `GatewayName` is empty. |
| `tls_enforcement_not_approved` | `TLSEnforcementApproval` is empty. Record the approved Red Hat support exception for the custom EnvoyFilter that enforces TLS 1.3 with X25519MLKEM768 on both connections. |

While a gate is unmet, the controller reports `unavailable` (or
`not_evaluated` for a gateway with no recorded choice) with the reason code,
and creates no Kubernetes or identity-provider resource.

When every gate is met, a gateway with exposure on reports `enabling` with
`application_routes_pending`. The application Gateway route renderer and its
controls (OSG-SVCX-22 to -25) are not implemented yet, so the controller
still starts no per-gateway proxy, identity-provider client or authorization
runtime, and no service URL is served. The `Issuer`, `IssuerCA`, `AdminID`
and `AdminSecretFile` keys are read only by that future runtime.

## Operation

Only managed gateways are eligible. A new managed gateway stores
`service_discovery_enabled: true`. The migration records no choice for
existing gateways and changes no other field, `generation` or
`observed_generation`. An exposure change advances
`service_exposure_generation`, never `generation`, and never reopens full
provisioning (OSG-SVCX-03).

Only a `gateway:owner` or `gateway:admin` binding on the target gateway grants
management access. The CLI equivalent of the Services tab switch is
`hsctl update gateway ID --service-discovery-enabled=false`.
