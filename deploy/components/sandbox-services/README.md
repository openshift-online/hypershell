# Direct sandbox services

Include this Kustomize component in the platform overlay containing
`hypershell-controller`. Deploy the matching API server and run its migrations
first. The component adds an Envoy sidecar and an internal Service on port 443.
It assumes a single active controller for the cluster. The existing controller
uses the cluster-bound GatewayService gRPC connection. Neither the browser nor
hsctl requires access to Kubernetes.

## Deployment inputs

Provide these resources in hypershell-system through the existing credential
and certificate delivery systems.

* The Secret `hypershell-service-edge` supplies tls.crt and tls.key for the
  single wildcard. Route the matching DNS wildcard to a TLS passthrough
  listener targeting hypershell-services on port 443. The example ingress
  policy permits openshift-ingress. Adjust its namespace selector to match
  the actual ingress implementation. Roll Envoy when the mounted key changes.
* The Secret `hypershell-service-issuer` supplies ca.crt for the broker and
  client for the controller's Keycloak administration credential. Use a
  dedicated client with client-management privileges in the target realm.
  Configure the realm's default browser flow to use RH SSO. The controller
  creates a confidential authorization-code client per gateway with active services and
  maintains exact callback URLs. Direct grants are disabled.
* The ConfigMap `hypershell-services` supplies apps.json. Replace the domain,
  issuer, namespace and pod CIDR with deployment values. The example uses the
  OAuth2 Proxy image tested on Kind.

```json
{
  "Domain": "apps.hyp0.infra.hypershell.app",
  "SystemNamespace": "hypershell-system",
  "PodCIDR": "10.128.0.0/14",
  "Issuer": "https://sso.example.com/realms/hypershell",
  "IssuerCA": "/etc/hypershell-issuer/ca.crt",
  "AdminID": "hypershell-service-manager",
  "AdminSecretFile": "/etc/hypershell-issuer/client",
  "ProxyImage": "quay.io/oauth2-proxy/oauth2-proxy@sha256:c3415e8660af553f5e18f5d90db050614c02493c0ac6260ac59442f6d9b12048"
}
```

Use managed workspaces, cert-manager with the gateway's namespaced issuer,
a NetworkPolicy-enforcing CNI, and a reachable HTTPS issuer. The controller
requires hybrid TLS 1.3 key exchange on discovery and Keycloak calls. Validate
all hops, ingress, proxy builds, supported cryptographic policy and identity
provider behavior before deploying on OpenShift. The component does not
change the OpenShift Gateway implementation.

## Operation

Only managed gateways are supported. OpenShell must support the
`WatchServiceRoutes` discovery API and the supervisor application listener.
The initial migration enables discovery on existing managed gateways and
advances their desired generation. New managed gateways start with discovery
enabled. Later upgrades preserve explicit opt-outs.

Helm configures hashed endpoints and the supervisor listener, disables gateway
forwarding, and mounts the reader grant. The controller provisions reader and
listener certificates and copies the listener key to the managed default
workspace when it exists. A running supervisor started without the listener
needs recreation to pick up the startup configuration. The controller does
not recreate existing sandboxes.

The first valid route triggers the gateway-specific OAuth2 Proxy and broker
client. The controller reclaims them after the last route disappears.
New OpenShell exposures require sign-in by default. Authorization beyond a successful realm login belongs to
the application. Public services receive no HyperShell identity headers.

The server stores desired access and the latest snapshot in PostgreSQL.
A policy applies only to its observed installation. Disappearance, expiration
or loss of controller continuity invalidates the public override. Recheck
access after restarts. An HTTP 204 confirms a saved policy. Check the
`applied` field before relying on enforcement. Existing open WebSockets do
not repeat authentication until reconnection.

Only a `gateway:owner` or `gateway:admin` binding on the target gateway grants management access.
In the Services tab, disable exposure to withdraw all routes, including public
ones, and stop discovery. The CLI equivalent is
`hsctl update gateway ID --service-discovery-enabled=false`.
Re-enabling uses `--service-discovery-enabled=true`. New routes require login.

This implementation covers the default workspace. It does not implement
redundant controller election for the service loop or an OpenShift ingress rollout.

### Existing supervisors

Enabling exposure does not restart sandboxes. A gateway owner or administrator
can review each affected sandbox in **Services** and confirm a restart. Save
work first. Running processes and sessions end, and applications may need to
be started again. The controller calls OpenShell StopSandbox and StartSandbox
in the managed default workspace. A new ready supervisor with its listener
enabled confirms the restart. Application readiness is separate.

The API stores the target, operation ID and phase across process restarts.
An undispatched confirmation expires after 15 seconds. Once dispatched, the
controller resumes from observed state for up to 15 minutes from confirmation.
After timeout, check the sandbox identity and status with OpenShell. If the
original sandbox is stopped, use `openshell sandbox start NAME`.

A configuration-only restart requires an exact match between the running
supervisor's pod image reference and the gateway's configured Kubernetes
supervisor image. HyperShell checks both during discovery and before stopping.
If the references differ or the match cannot be verified, create a new
compatible gateway with service exposure enabled and run the workload there.
For immutable image identity, configure digest-pinned images. A mutable tag
alone cannot guarantee that a future pull retrieves the same bytes.
