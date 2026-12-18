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
With every gate met, the controller reports `enabling` until it confirms each
control for a service (OSG-SVCX-22 to -25), then attaches the service route.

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
    "ServiceAccountName": "hypershell-controller",
    "Issuer": "https://sso.example.com/realms/hypershell",
    "IssuerCA": "/etc/hypershell-issuer/ca.crt",
    "AdminID": "hypershell-service-manager",
    "AdminSecretFile": "/etc/hypershell-issuer/client"
  }
  ```

  `GatewayNamespace` defaults to `openshift-ingress` and `ListenerName` to
  `https`. `ServiceAccountName` defaults to `hypershell-controller`. It must
  be the controller's own ServiceAccount in `SystemNamespace`, because the
  admission policy admits a grant only for the requesting ServiceAccount.
* The Secret `hypershell-service-issuer` supplies `ca.crt` for the broker and
  `client` for the controller's Keycloak administration credential.

### Hub gRPC endpoint for service sync (OSG-SVCX-15)

Service inventory and access policy sync use their own gRPC connection to the
hub API server at the controller's `HYPERSHELL_GRPC_SERVER_ADDR`. That
connection always requires TLS 1.3 with a hybrid key exchange
(X25519MLKEM768, SecP256r1MLKEM768 or SecP384r1MLKEM1024), and verifies the server certificate against the system
trust store of the controller image. It never falls back to plaintext or
classical TLS, even for an in-cluster address.

The base deployment points the controller at `hypershell-api-server:9000`,
which serves plaintext gRPC. With that address, gateway provisioning works,
but service sync cannot connect: the controller logs a warning at startup and
service exposure stays unavailable. Before you include this component, point
the controller at a hub gRPC endpoint that terminates hybrid TLS 1.3 with a
certificate that the system trust store accepts, for example the hub's
public gRPC route.

## Application Gateway listener (OSG-SVCX-21 gate 3)

The platform provides the application Gateway; the controller only verifies
it. The listener named by `ListenerName` must admit only `HTTPRoute`s, and
only from namespaces that a HyperShell control plane manages. The controller
reports `application_listener_route_admission` unless `allowedRoutes`:

* lists `kinds` explicitly, and every entry is `HTTPRoute` of the
  `gateway.networking.k8s.io` group. An empty list is rejected, because
  Gateway API then derives the kinds from the protocol, and HTTPS listeners
  also admit `GRPCRoute`.
* uses `namespaces.from: Selector` with a selector that requires
  `hypershell.redhat.io/managed: "true"`, through `matchLabels` or a
  `matchExpressions` `In` with only `"true"`. The control plane stamps this
  label on every gateway namespace, where the service routes live. Only a
  principal with cluster-scoped namespace update can set it. An empty
  selector, a selector without the label, and `NotIn`, `Exists` or
  `DoesNotExist` on the label are rejected.

```yaml
listeners:
  - name: https
    port: 443
    protocol: HTTPS
    hostname: "*.apps.hyp0.infra.hypershell.app"
    tls:
      mode: Terminate
      certificateRefs:
        - {kind: Secret, name: apps-wildcard}
    allowedRoutes:
      kinds:
        - {group: gateway.networking.k8s.io, kind: HTTPRoute}
      namespaces:
        from: Selector
        selector:
          matchLabels:
            hypershell.redhat.io/managed: "true"
```

## Authorization listener (OSG-SVCX-24)

After verifier qualification and retirement of both port-forward paths,
GitOps can set `HYPERSHELL_APPS_LOCAL_AUTHORIZATION=true` for one installation
in enforcement mode. Envoy sends both authorization and stream checks to
`127.0.0.1:9446` in its own pod. The verifier authenticates the exact Envoy
client certificate for that installation. The controller sends replacement
policies over the verifier connection on port 9444. Updates contain no keys.
They normally refresh every 1.2 to 1.6 seconds. An expired policy stops new
requests and existing streams within five seconds, even during a controller
outage. A shorter access or identity deadline still applies.

Before switching, verify hybrid TLS to the issuer signing keys and gateway
OAuth2 Proxy from each verifier pod. Check the active Envoy clusters, both
filters and SDS trust. During rollout either endpoint can reject requests
until configuration and trust converge. Verify public and protected requests,
a real browser redirect, identity and credential filtering, cross-installation
denial and WebSocket revocation. During steady traffic confirm zero controller
authorization calls and no increase in Kubernetes reads with request count.
Withhold updates on an isolated replica and verify expiry and recovery. Roll
back through GitOps by disabling local authorization and verifying the original
filters and trust on every replica. Keep verifier enforcement enabled.

With local authorization off, the application Gateway calls the controller
over gRPC for each request. `authz.yaml` supplies the following resources.

* The Service `hypershell-service-authz` sends port 19001 to the controller
  pod.
* The NetworkPolicy `hypershell-service-authz` admits port 19001 only from
  pods labeled `gateway.networking.k8s.io/gateway-name: openshift-default` in
  `openshift-ingress`. Change both values when `GatewayName` or
  `GatewayNamespace` differ.
* The listener requires mutual TLS 1.3 with a hybrid key exchange. cert-manager
  issues its serving certificate (`hypershell-service-authz`, from
  `hypershell-ca-issuer`) and Envoy's client certificate
  (`hypershell-service-authz-client`, from the dedicated
  `hypershell-service-authz-client-ca` root). The listener trusts only that
  root for clients, so a client without a certificate, or with a certificate
  from any other CA, is rejected during the handshake.
* `controller.yaml` mounts both Secrets as one projected volume at
  `/etc/hypershell-service-authz` (`tls.crt`, `tls.key`, `ca.crt`, and
  `client/tls.crt`, `client/tls.key`, `client/ca.crt`). The controller reads
  them again at most every 30 seconds, so renewals need no restart.
* While application ingress is configured, the controller publishes the
  serving root as `hsapp-<SystemNamespace>-cacert` and Envoy's client
  certificate as `hsapp-<SystemNamespace>-client` in `GatewayNamespace`, and
  Envoy reads the serving root through Istio SDS. The client Secret is
  opaque. It carries a single filesystem SDS response in `sds.json` with
  the certificate and key together. Never log its contents.
* Configure the Gateway infrastructure parameters with an Istio deployment
  overlay. Mount a read-only projected volume at `/etc/hypershell/clients`
  on `istio-proxy`. Project a ConfigMap with one empty SDS response
  (`{"resources":[]}`) per `<SystemNamespace>.json` first. Then project each
  optional client Secret's `sds.json` onto its corresponding file. Keep the
  directory mount intact for atomic updates. Do not use subPath or grant
  the Gateway service account permission to list Secrets.
* Check every replica's active SDS names before declaring readiness. A
  warming reference cannot authorize requests. Allow for kubelet projection
  delay during startup and rotation. Verify the renewed client serial on
  every replica and check container restart counts.

When a client root renewal replaces the root, Envoy can present the earlier
client certificate until the projection catches up after the controller reads the new root.
Those authorization calls fail and Envoy denies the requests (fail closed).

## Request and response sanitization (OSG-SVCX-13)

The authorization listener and the stream monitor apply these rules to every
request that the application Gateway forwards to a service, including the
opening request of a WebSocket connection, and to every response. The web
console article `/docs/services/authentication` explains them for service
owners
([WEB-UDOC-14](../../../specs/web-console/user-documentation.spec.md)).

**Removed request headers, in both modes** (case-insensitive names):
`Proxy-Authorization`, every header that starts with `X-HyperShell-` or
`X-Auth-Request-`, `X-Forwarded-Access-Token`, `X-Forwarded-User`,
`X-Forwarded-Email`, `X-Forwarded-Groups` and
`X-Forwarded-Preferred-Username`. HyperShell SSO also removes `Authorization`
and then adds only the verified `X-HyperShell-User-ID`, `X-HyperShell-Name`
and `X-HyperShell-Email`.

**Authorization.** A request may carry one `Authorization` field in the RFC
9110 `credentials` syntax. A duplicate field, an empty value or a malformed
value is rejected with `400` in both modes, before any sign-in check or
forwarding. With application-managed authentication (a public grant), only
`Bearer` with one token68 is accepted; any other scheme is rejected with
`400`. The response never echoes the value, and the controller records only
the `authorization_rejected` count.

**Reserved cookie prefixes** (case-insensitive): `__Host-hs-`,
`_oauth2_proxy` and `hypershell_`. Reserved cookies go only to the OAuth2
Proxy; the application receives every other cookie in the order received.
Split HTTP/2 `Cookie` fields are joined with `; ` first. A `Cookie` header
that cannot be parsed reaches the application as no `Cookie` header; the
OAuth2 Proxy still receives each reserved cookie that parses on its own.

**Set-Cookie rules.** The stream monitor removes each application
`Set-Cookie` field that sets a reserved cookie, has a `Domain` attribute, or
cannot be parsed as one cookie (the value must use RFC 6265 cookie-octets, so
a value with a space, comma or unquoted `"` is removed). Every other field is returned unchanged. Only
the OAuth2 Proxy routes may set reserved cookies. Ingress removes every
`Set-Cookie` trailer, including those on OAuth2 Proxy routes. Processing
response trailers keeps the stream monitor connected after a WebSocket
upgrade. It receives no message bodies.

**Cookies that cannot pass:** reserved names, cookies with a `Domain`
attribute, and fields that cannot be parsed.

**Reserved paths.** `/oauth2/` on every service host belongs to the OAuth2
Proxy in both modes. An application cannot serve paths under it. The bare
`/oauth2` path also belongs to the proxy, even with a query string.

**Application credentials: two opt-ins.** A service with a public grant
receives application cookies. It receives a caller's `Bearer` credential only
when both of these hold:

1. The OpenShell declaration has the authorization mode
   `bearer-passthrough`. The service owner sets it once:
   `openshell service expose SANDBOX PORT SERVICE --authorization-mode bearer-passthrough`.
   `openshell service list SANDBOX` shows it in the `AUTHORIZATION` column.
   The OpenShell default, `strip`, removes `Authorization` at the supervisor.
   HyperShell neither reads nor changes this setting and cannot verify it.
2. HyperShell holds a current public grant for the exact route version. A
   re-exposure in OpenShell changes the declaration revision and ends the
   grant until a manager confirms application-managed authentication again.

A mode switch changes only HyperShell policy and closes open streams; it never
restarts a sandbox or rewrites the OpenShell declaration.

### Rollout of Bearer forwarding

* Services declared with the OpenShell default `strip` still receive no
  `Authorization`. A service that already has a public grant and was
  declared with `bearer-passthrough` starts receiving caller Bearer tokens
  as soon as the new policy takes effect. Review these services with their
  owners before promotion.
* Earlier controllers removed every `Cookie` header. Services in both modes
  now receive their own cookies and can set host-only cookies; reserved
  cookies are still withheld.
* Clients that send a non-`Bearer` `Authorization` value (for example
  `Basic`) to a service with a public grant now get `400` instead of reaching
  the service without it. Tell service owners before the upgrade.
* Schedule an interruption for application hosts. Keep one active controller
  per installation. Stop the old controller before starting the new one.
  Promote a matching verifier build wherever the verifier is enabled.
  Never mix old and new authorization or stream handlers behind the Service.
* Wait for every serving Gateway replica to report raw request headers in
  `ext_authz`, response headers and response trailers set to `SEND` in
  `ext_proc`, and the
  `set-cookie` header in its allowlist. Old listeners and old decisions fail
  closed. Expect denials or resets during convergence. The controller
  removes the blanket route cookie strip only after fresh confirmation.
* Verify after the upgrade: a `Basic` value to a public service returns
  `400`; with `strip` the workload sees no `Authorization`; with
  `bearer-passthrough` it sees the exact `Bearer` value; a HyperShell SSO
  service never forwards it. Redact the values in evidence.
* Before rolling back, disable exposure for affected gateways through
  HyperShell. Leave legacy routing off. Verify that every service HTTPRoute
  is detached, all Gateway replicas have withdrawn the hosts and existing
  streams have closed. Stop if any replica cannot be verified. Downgrading
  the controller first could remove the response filter while a route still
  accepts application cookies.
* With traffic drained, promote the previous controller and matching
  verifier through the normal release process. Re-enable one gateway,
  confirm the blanket `Set-Cookie` removal on the application route and
  confirm that application credentials are withheld. Restore the remaining
  gateways only after these checks pass. Leave OpenShell declarations intact.

## Gates (OSG-SVCX-21)

| Reason code | Gate |
|---|---|
| `application_ingress_not_configured` | `Domain` is empty. |
| `application_gateway_not_configured` | `GatewayName` is empty. |
| `tls_enforcement_not_approved` | `TLSEnforcementApproval` is empty. Record the approved Red Hat support exception for the custom EnvoyFilter that enforces TLS 1.3 with X25519MLKEM768 on both connections. |

While a gate is unmet, the controller reports `unavailable` (or
`not_evaluated` for a gateway with no recorded choice) with the reason code,
and creates no Kubernetes or identity-provider resource.

When every gate is met, a gateway with exposure on reports `enabling`. The
controller then starts the per-gateway OAuth2 Proxy and identity-provider
client from the `Issuer`, `IssuerCA`, `AdminID` and `AdminSecretFile` keys,
and serves a service URL only after it confirms every control for that
service in each application Gateway replica (OSG-SVCX-22 to -25).

## Permissions

`rbac.yaml` and `admission.yaml` add what only service exposure needs.
Kustomize includes both with the component (OSG-SVCX-27).

* Cluster-wide, the controller gets only read access to EndpointSlices, for
  durable cleanup, and `bind` on two role names. It gets no `escalate`, no
  EndpointSlice write and no `pods/portforward`.
* `hypershell-services-endpoints` holds EndpointSlice writes and
  `endpointslices/restricted` create. Without that grant, OpenShift rejects
  EndpointSlices that name supervisor pod addresses. The controller binds it
  with a RoleBinding in a gateway namespace (`openshell-<id>`) before it writes
  EndpointSlices there. It removes the binding after the last EndpointSlice.
* `hypershell-services-supervisor-probe` holds `pods/portforward` create. The
  controller binds it in a workspace namespace (`openshell-<id>-<workspace>`)
  only while that gateway serves application routes and has a service to
  check. The binding is removed otherwise. The check uses an authenticated
  pod stream, so no NetworkPolicy is widened.
* `admission.yaml` is a ValidatingAdmissionPolicy that rejects any binding
  of the two roles that is a ClusterRoleBinding, is in another namespace, or
  names a subject other than the requesting ServiceAccount.
* EnvoyFilters, and `pods/portforward` for the Envoy admin read, in
  `openshift-ingress`. Change the Role and RoleBinding namespace when
  `GatewayNamespace` differs.

Residual scope: Kubernetes RBAC cannot limit `pods/portforward` to one pod
without `escalate`, which the controller must not hold. While the probe
binding exists, the controller can open a stream to any pod in that one
workspace namespace. The controller itself probes only the identified
supervisor whose UID matches the routed pod. While a grant is bound, the
controller also holds its rules in that namespace, so Kubernetes would let it
create a Role with the same rules there, and that Role would outlive the
grant. The controller never does this. The base controller role can already
create and delete pods in any namespace, so both residuals add little.

Admission checks the managed gateway namespace's instance label before
allowing an EndpointSlice grant. For a probe, it checks OpenShell's workspace
labels and verifies that the caller can create EndpointSlices in the parent
gateway namespace. Bind the parent grant first. Keep unrelated cluster-wide
EndpointSlice writes out of the controller's roles or that check loses its
isolation value.

The controller reuses a grant it applied within the last minute. If someone
deletes the binding meanwhile, the EndpointSlice writes or checks fail and the
hosts stay withheld until the next apply.

The tests check the admission policy's structure. They do not evaluate its
CEL expressions, so confirm on a cluster that admission rejects a
ClusterRoleBinding, a RoleBinding in another namespace and a RoleBinding for
another subject before you rely on it.

The ValidatingAdmissionPolicy API (`admissionregistration.k8s.io/v1`) needs
OpenShift 4.17 or later. When `hypershell-gitops` manages the controller RBAC,
mirror both files there before you deploy this change.

Roll out in two phases, so that a running controller never loses a permission
it uses:

1. Apply the two grant roles, the `bind` rule and the admission policy, and
   keep the earlier cluster-wide `pods/portforward` and EndpointSlice write
   grants.
2. Deploy the controller from this change. Confirm that it creates the
   RoleBindings in the gateway and workspace namespaces and that services stay
   served.
3. Remove the earlier cluster-wide grants. To roll back, restore them before
   you deploy the earlier controller.

## Listener certificate renewal (OSG-SVCX-26)

A running OpenShell supervisor keeps the listener certificate it loaded at
start. The listener Certificate lasts 90 days and cert-manager renews it 30
days before expiry, so the old and new leaves overlap. The controller checks
the leaf each supervisor serves and handles it as follows:

* It serves a host only while that leaf verifies against the gateway trust
  root with TLS 1.3 and a hybrid post-quantum key exchange, and stays valid
  for more than 24 hours.
* It lists a supervisor that still serves the earlier leaf in
  `missing_listeners` with the reason `listener_certificate_renewed`. The
  console offers the owner an explicit same-image restart.
* It never restarts a workload automatically.
* When a check cannot reach the supervisor, it verifies the chain from the
  last successful check again against the current trust root. It does this
  for at most 15 minutes after the last completed handshake. A supervisor
  whose checks fail at the pod for 15 minutes, for example with a TLS alert,
  is `listener_certificate_unverified`. Its hosts stay withheld and the
  console offers the restart. When the checks fail on the controller side,
  for example because the pod stream is denied, the supervisor stays
  unknown. Its hosts stay withheld and no restart is offered, because a
  restart would not help.

For emergency revocation, follow these steps:

1. Rotate the CA behind the `openshell-gateway-ca-issuer` Issuer in the
   gateway namespace. That Issuer also issues other gateway certificates, so
   treat the rotation as a gateway-wide change.
2. Reissue the listener certificate, for example
   `cmctl renew -n <gateway-namespace> hypershell-service-listener`.
3. Confirm that `ca.crt` in the `hypershell-service-listener` Secret no longer
   contains the old root.

Hosts whose supervisor still serves a leaf from the old root are then denied
until the sandbox restarts.

## Operation

The normal promoted bundle leaves service exposure off. First deploy the
migrations and API. Set `HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS` on the API
server to the exact comma-separated IDs from `hsctl list managedClusters` for
the participating controllers. An absent or empty setting enables none.
Install this controller component only on the matching clusters. A controller
without `HYPERSHELL_APPS_CONFIG` cannot activate service exposure. Withdraw
active services before removing either setting.

Only managed gateways on participating clusters are eligible. A new eligible gateway stores
`service_discovery_enabled: true`. The migration records no choice for
existing gateways and changes no other field, `generation` or
`observed_generation`. An exposure change advances
`service_exposure_generation`, never `generation`, and never reopens full
provisioning (OSG-SVCX-03).

Only a `gateway:owner` or `gateway:admin` binding on the target gateway grants
management access. The CLI equivalent of the Services tab switch is
`hsctl update gateway ID --service-discovery-enabled=false`.

### Monitor inventory traffic

Count gRPC completion records by method and managed cluster. Count each call
once. Audit records describe the same requests. Compare a ten-minute window
before and after promotion with the same enabled gateways and service count.
An idle fleet should show jittered `SyncServiceLeases` calls per controller,
plus staggered drift reports. Repeated `SyncServices` calls every two seconds
per idle gateway indicate an old peer, a missing revision or a sync failure.
Active services also report new expiration times before stored deadlines.
Check restart state, discovery connectivity, incomplete pages and error rates
before investigating drift. Do not increase the authorization lifetime.

The API migration adds snapshot revision columns and one shared freshness
row per cluster. The database trigger invalidates an old revision even when
an older API replica changes the policy during a rollout. Deploy through
the regular bundle. Check that both endpoints and existing streams stop
by their deadlines when authorization fails. For rollback, restore the
previous compatible controller and API before reverting the additive
migration. Older peers continue to use full reports.

## Availability and sizing

One active controller serves authorization for each instance. Restarting the
controller can interrupt existing application URLs until it restores discovery,
authorization and routes. On IBM 107 a spoke rollout interrupted anonymous
requests for about 75 seconds. The hub stayed available. Schedule a maintenance
window, roll one instance at a time and wait for authenticated requests and
WebSockets to succeed before continuing. The observation is not a recovery bound.

Start with one canary gateway per instance. Reserve 100m CPU and 128 MiB per
Envoy replica (limits 2 CPU and 1 GiB) through the Gateway infrastructure
parameters. Reserve 10m CPU and 32 MiB for each active gateway's OAuth2 Proxy
(limits 200m and 128 MiB). Check actual pod resources after reconciliation.
Stop expansion if sustained CPU or memory exceeds requests for five minutes,
or if errors, throttling, eviction or unexpected denials occur. Measure an
authenticated workload and long-lived sockets at the intended concurrency
before increasing that cap. See the IBM 107 investigation for sampled costs.

## Verification from the application Gateway

Follow [the qualification procedure](verifier-qualification.md) and the
GitOps apps-verifier runbook. Treat the pod-stream grants described above
as transitional during the staged migration. The final mode retains the
EndpointSlice controls and removes both port-forward grants.

The application Gateway has one verifier per Envoy replica. It uses the
controller image with the apps-verifier command. Application traffic never
enters this process. Port 9444 is private to authorized controllers. The
only Envoy requests are fixed loopback reads of the four required resources.
A separate read-only apps-inventory process on port 9445 authenticates
the requesting replica, confirms live pod identities, source addresses,
namespace labels, sandbox ownership and the existing narrow network policy.
It derives the listener address from pod status. The verifier cannot call
the Kubernetes API. Both processes require separate cert-manager identities,
and the supervisor keeps its own per-gateway root.

The controller reads HYPERSHELL_APPS_VERIFIER_MODE. Absence selects the
existing transport during migration. In shadow, compare each replica and
each listener while leaving the original evidence authoritative. Investigate
any verifier_reload_error, envoy_shadow_error, listener_shadow_error,
listener_shadow_invalid or mismatch before continuing. A successful reload
logs the public certificate serial. In enforce, rejected evidence denies
access and there is no fallback. Before removing old permissions, verify no
old controller pods remain. After removal, rollback requires a compatible
verifier and controller pair. Do not restore the port-forward permissions as
an automatic recovery action.

The two TLS hops use fresh connections with a five-second limit. Every
request carries a fresh challenge. Both ends require TLS 1.3 and reject
any negotiated group other than X25519MLKEM768. For planned issuer changes,
mount the new public CA alongside the current CA in overlap.pem before
renewing either peer. Wait for every projected volume to update and for
successful authenticated observations after the 30-second reload window.
Remove old trust only after all peers have switched. Never publish private
keys, raw configuration or bearer tokens as evidence.
