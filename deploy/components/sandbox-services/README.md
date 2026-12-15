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
coordinated rollout recorded on issue #1435. Managed gateways stop serving
the gateway-mediated `<sandbox>--<service>.gw-<ns>.<base-domain>` URLs on
their next full provisioning pass (OSG-ROUT-13). The replacement routes need
the external prerequisites below.

Until every gate is met, the controller reports service exposure as
`unavailable` (or `not_evaluated` for a gateway with no recorded choice), with
the reason code of the unmet gate. It creates no route, Service,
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
