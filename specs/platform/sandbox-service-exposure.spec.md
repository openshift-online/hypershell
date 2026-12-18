# Managed Sandbox Service Exposure

**Date:** 2026-12-17
**Status:** Active

**ID prefix:** OSG-SVCX
**Transitional:** [`sandbox-service-exposure.transitional.spec.md`](./sandbox-service-exposure.transitional.spec.md) (OSG-SVXT: managed gateways that still have gateway-mediated service routing from before this feature, and their explicit cutover)

## Purpose

A user exposes an HTTP service in a sandbox with the standard OpenShell CLI
(`openshell service expose <service> <port> <sandbox>`) and receives a working
HTTPS address for it. This spec defines how HyperShell discovers those services
on a managed gateway, routes application traffic directly to the sandbox's
OpenShell supervisor through one dedicated application Gateway per cluster with
one wildcard certificate, protects each
service with Red Hat SSO sign-in by default, and lets the owners and
administrators of the gateway manage access, turn exposure off, and restart a
sandbox whose supervisor predates the feature.

Each service has one of two authentication modes. **HyperShell SSO**, the
default, admits only callers that HyperShell has verified and sends the
application a verified identity. **Application-managed authentication** lets
any caller reach the application, and the application authenticates and
authorizes every request itself (OSG-SVCX-13, OSG-SVCX-14). A caller's
`Bearer` credential reaches the application only after two independent
opt-ins: the OpenShell declaration of the service enables bearer passthrough,
and HyperShell holds a current public grant for that exact declaration. Both modes use the same direct supervisor
route and the same host, TLS and isolation checks.

The gateway control endpoint and the application endpoints are different
endpoints. The OpenShell gateway handles control calls and service discovery
only; it never carries application traffic for a managed gateway. The gateway
API, console and CLI connection paths in
[`openshell-gateway-routing.spec.md`](openshell-gateway-routing.spec.md) stay
separate from the application Gateway (OSG-ROUT-18), which is a second
Gateway on the OpenShift Gateway controller. The existing shared OpenShell
Gateway and the platform Routes stay unchanged.

Service exposure SHALL never upgrade an OpenShell gateway, supervisor, sandbox
runtime or OpenShell release bundle. Enabling exposure on an existing gateway is
a configuration-only change that is proven safe before it is applied
(OSG-SVCX-03).

A managed gateway serves sandbox services only through the application Gateway.
Its gateway-mediated service routing is off (OSG-ROUT-13). A managed gateway
that predates this feature keeps its deployed gateway-mediated routing until an
owner or administrator confirms an explicit cutover; see
[`sandbox-service-exposure.transitional.spec.md`](./sandbox-service-exposure.transitional.spec.md).

## Terminology

| Term | Meaning |
|------|---------|
| **Service** | One OpenShell service declaration on a sandbox, as published by the gateway's service route snapshot and updates (`WatchServiceRoutes`). One sandbox MAY have several services. |
| **Installation** | One observed instance of a service: the owning gateway, workspace, sandbox ID, service name and the route version OpenShell reports. A service that is deleted and declared again is a new installation. |
| **Supervisor application listener** | The OpenShell supervisor listener (normally TCP 9443) that terminates verified TLS for application traffic and forwards it to the declared workload port. |
| **Application Gateway** (application ingress) | The one dedicated Gateway API `Gateway` per cluster for application traffic (OSG-ROUT-18). It uses the `openshift-default` GatewayClass and its own operator-managed Envoy deployment. It terminates client TLS for the application domain, enforces the access policy and the TLS controls, and forwards verified requests to supervisor application listeners. In this spec, "application ingress" means this Gateway and the controls that the controller reconciles for it. |
| **Ingress controls** | The resources and conditions that the application Gateway needs to serve a service host safely: the admitted exact-host route and verified backend (OSG-SVCX-08), the authorization check (OSG-SVCX-24), the request sanitization and the response cookie filter (OSG-SVCX-13), the hybrid TLS enforcement on both connections (OSG-SVCX-22), the backend TLS verification (OSG-SVCX-23), the NetworkPolicy (OSG-SVCX-09), and a valid wildcard certificate (OSG-SVCX-15). |
| **Authentication mode** | How application ingress admits requests to one service and what it forwards. There are exactly two modes. The console and the user documentation SHALL name them **HyperShell SSO** and **Application-managed authentication**, and SHALL use these names consistently (WEB-GLIS-33, WEB-UDOC-14). |
| **HyperShell SSO** | The default mode. HyperShell admits a request only with a verified platform credential and sends the application a verified identity. The API access policy value is `authenticated`. In this spec, "sign-in required" and "protected" also mean HyperShell SSO. |
| **Application-managed authentication** | The mode that the public access grant (OSG-SVCX-14) selects. Any caller can reach the application while the grant is current. HyperShell permits one well-formed caller `Bearer` credential and sends no platform identity. The application authenticates and authorizes every request itself. The API access policy value is `public`. In this spec, a "public service" is a service with application-managed authentication. |
| **OpenShell authorization mode** | The per-service setting of the OpenShell declaration that controls whether the supervisor delivers the `Authorization` header to the workload: `strip`, the OpenShell default, or `bearer-passthrough`. The service owner sets it when declaring the service, for example `openshell service expose <sandbox> <port> <service> --authorization-mode bearer-passthrough`, and can read it in the `AUTHORIZATION` column of `openshell service list <sandbox>`. Service discovery reports a declaration revision but not this setting, so HyperShell cannot verify it. |
| **Declaration revision** | The revision that OpenShell service discovery reports for a service declaration. It changes when the service is exposed again, for example to change its OpenShell authorization mode. It is part of the route version (OSG-SVCX-14). |
| **Platform credential** | A credential that HyperShell issues or verifies for application ingress: the host session cookies of the gateway's OAuth2 Proxy, its CSRF cookies, a platform bearer access token (OSG-SVCX-12), and any credential that the OAuth2 Proxy or the authorization service generates. |
| **Application credential** | A credential that the caller sends for the application itself, for example a bearer token that the application issued. HyperShell does not interpret it. |
| **Reserved cookie** | A cookie whose name starts with a reserved platform prefix of OSG-SVCX-13. Only the platform sets or reads it on a service host. |
| **Application domain** | The configured per-cluster wildcard DNS domain for service hosts, for example `apps.hyp0.infra.hypershell.app`. |
| **Discovery reader** | The per-gateway client certificate identity (`OU=discovery`) the controller uses to read service routes. It can read only service routes, across every workspace of its gateway, and has no gateway administration privilege. |
| **Exposure setting** | The persisted user intent for the gateway (`service_discovery_enabled`). |
| **Exposure state** | The control-plane-reported condition of exposure on the gateway (`service_exposure_state`). |
| **Configuration-only change** | A change to an existing gateway whose rendered difference is limited to the approved service-exposure configuration keys in OSG-SVCX-03 and that keeps the deployed release, chart, bundle and effective images unchanged. |

## Requirements

### Requirement: OSG-SVCX-01 -- Eligible Gateways

Service exposure SHALL apply only to a Gateway with `workspace_mode` `managed`
and to services in every managed workspace owned by that gateway. A gateway is
**compatible** when the deployed OpenShell gateway advertises the
`WatchServiceRoutes` capability and the deployed supervisor configuration
supports the supervisor application listener. The control plane SHALL decide
compatibility from the capabilities the deployed gateway reports and the
deployed build identity. A version string alone SHALL NOT establish
compatibility.

For a gateway with `workspace_mode` `shared`, `operator`, or any value other
than `managed`, the API SHALL reject service inventory reads, service policy
changes, exposure-setting changes and restart requests with `409 Conflict` and a
reason that names the unsupported workspace mode. The controller SHALL NOT run
discovery, publish inventory, create application routes, or create
authentication resources for such a gateway. The console SHALL show no Services
tab for it (WEB-GLIS-33.03).

#### Scenario: OSG-SVCX-01.01 -- Shared mode is ineligible

- GIVEN a gateway with `workspace_mode` `shared`
- WHEN its owner requests `GET /api/hypershell/v1/gateways/{id}/services`
- THEN the API SHALL respond `409` with a reason that names the unsupported workspace mode
- AND the controller SHALL have created no discovery subscription, route or authentication resource for that gateway

#### Scenario: OSG-SVCX-01.02 -- Version string is not proof of compatibility

- GIVEN a managed gateway whose reported version string matches a known compatible build
- AND the deployed gateway does not advertise `WatchServiceRoutes`
- WHEN the controller evaluates compatibility
- THEN the gateway SHALL be reported as unsupported
- AND no exposure configuration SHALL be applied to it

### Requirement: OSG-SVCX-02 -- Exposure Setting and Exposure State

Each Gateway SHALL carry the user-intent field `service_discovery_enabled` with
three stored values:

| Stored value | Meaning |
|---|---|
| `true` | The owners want exposure on. |
| `false` | The owners turned exposure off. |
| absent (`null`) | No choice was recorded. The gateway predates the feature and has not been evaluated. |

The API server SHALL store `true` when it creates a managed Gateway and absent
for a Gateway of any other workspace mode. A schema migration that adds the
field SHALL leave it absent on every existing row and SHALL NOT change any other
field, `generation`, or `observed_generation`. Only an owner or administrator of
the gateway SHALL change the field, through REST (SEC-RBAC-40). A control-plane
write, a status replacement, an import, a migration, a reconnect or an upgrade
SHALL preserve the stored value. The field SHALL NOT be set back to absent once
a value is stored.

Each Gateway SHALL also carry the read-only, control-plane-owned field
`service_exposure_state` and a stable `service_exposure_reason` code that the
console and CLI map to localized messages.
The state SHALL use this vocabulary:

| State | Meaning |
|---|---|
| `not_evaluated` | The setting is absent and the controller has not yet completed the OSG-SVCX-04 evaluation. |
| `enabling` | Exposure is wanted and the controller is applying or verifying configuration. Application requests are denied. |
| `enabled` | Discovery runs and eligible routes are served. |
| `disabling` | Exposure is turned off and withdrawal is in progress. New application requests are denied. |
| `disabled` | Exposure is off. No route, public grant or authentication resource exists for the gateway. |
| `unavailable` | A dependency is missing or temporarily failing (for example, application ingress is not configured, an ingress gate is not met (OSG-SVCX-21), an ingress control is missing (OSG-SVCX-25), the gateway is disconnected, or verification could not complete). The reason names the dependency. The controller retries. |
| `unsupported` | The installation is confirmed incompatible (OSG-SVCX-01) or its image equivalence cannot be verified (OSG-SVCX-03). The reason tells the user to create a new compatible gateway with service exposure enabled. |
| `ineligible` | The workspace mode is not `managed`. |
| `legacy_routing` | Transitional (OSG-SVXT-01). The gateway still has gateway-mediated routing from before this feature. No application route is served; the reason is `cutover_available` or names the unmet cutover precondition. Removed with the other OSG-SVXT items. |

The absent value is permanent behavior, not a transition: a gateway that no
owner or administrator has changed keeps the absent value for its lifetime, and
the controller evaluates it under OSG-SVCX-04.

A gateway that still has gateway-mediated routing from before this feature
reports the additional state `legacy_routing`
(`sandbox-service-exposure.transitional.spec.md`, OSG-SVXT-01).

The REST representation SHALL report `service_discovery_enabled` as stored,
including absent. Changing `service_discovery_enabled` SHALL NOT advance
`generation` (PLAT-DATA-06). The API server SHALL instead advance a separate
`service_exposure_generation`, and the controller SHALL acknowledge it through
`observed_service_exposure_generation` under the same monotonic latch rules as
`observed_generation`. The console and CLI SHALL distinguish the desired
setting, a pending change (`observed_service_exposure_generation <
service_exposure_generation`), and the applied state, including while the
controller is offline.

During a staged rollout, the API server MAY restrict service exposure to exact
registered ManagedCluster IDs with `HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS`.
An unset or blank variable permits no cluster. Only an exact, nonempty ID
in the list permits activation. Merely promoting the release SHALL NOT enable
exposure. A controller without application configuration or with a cluster
excluded by the hub SHALL skip service reporting, activation and cutover.
On an unrelated provisioning pass it SHALL retain the effective deployed
routing setting of an existing gateway, never restore disabled routing and
leave legacy routing off for a fresh install. For an excluded or unplaced gateway the API SHALL leave exposure
and routing choices absent on create, withhold service management and inventory,
and reject service writes and controller reports without changing that gateway.
For a managed gateway first placed on an included cluster, initialize the same
defaults as a new managed gateway if it has no prior choice or routing record.
This restriction SHALL NOT alter existing gateway routing or placement.

#### Scenario: OSG-SVCX-02.05 -- Mixed controller versions on a shared hub

- GIVEN an API server with a configured set of participating cluster IDs
- WHEN managed gateways are created on participating and excluded clusters
- THEN only participating clusters receive the service defaults and can report inventory
- AND an unplaced gateway receives defaults on its first eligible placement

#### Scenario: OSG-SVCX-02.01 -- New managed gateway defaults on

- GIVEN a create request for a gateway that resolves to `workspace_mode` `managed` on a participating cluster
- WHEN the API server persists it
- THEN `service_discovery_enabled` SHALL be `true`
- AND `service_exposure_generation` SHALL be 1 and `observed_service_exposure_generation` SHALL be 0

#### Scenario: OSG-SVCX-02.02 -- Schema migration records no choice

- GIVEN live managed gateways created before the field existed
- WHEN the schema migration runs, including after an interruption and a rerun
- THEN each existing row SHALL have `service_discovery_enabled` absent and `service_exposure_state` `not_evaluated`
- AND `generation`, `observed_generation`, image fields, access bindings and every other field SHALL be unchanged

#### Scenario: OSG-SVCX-02.03 -- Explicit opt-out survives later changes

- GIVEN a gateway whose owner set `service_discovery_enabled` to `false`
- WHEN later migrations run, the controller restarts and reconnects, the gateway is renamed, and a platform administrator changes `target_bundle`
- THEN `service_discovery_enabled` SHALL remain `false`
- AND `service_exposure_state` SHALL remain `disabled`

#### Scenario: OSG-SVCX-02.04 -- Desired, pending and applied while the controller is offline

- GIVEN an enabled gateway whose controller is disconnected
- WHEN an owner sets `service_discovery_enabled` to `false`
- THEN the API SHALL accept the change and advance `service_exposure_generation`
- AND the representation SHALL show the desired value `false` with the change pending
- AND `generation` SHALL be unchanged

### Requirement: OSG-SVCX-03 -- No Implicit OpenShell Upgrade

No service-exposure action SHALL change the OpenShell software a gateway runs.
This covers enabling, disabling, re-enabling, the OSG-SVCX-04 evaluation,
discovery, drift repair, retries, controller restarts, reconnects, late
installation of application ingress, sandbox restarts, and every caller path
(console, CLI, direct API, migration and background reconciliation).

Before it applies any exposure configuration to an existing gateway, the
controller SHALL read the deployed state and SHALL prove that the change is a
configuration-only change:

1. It SHALL read the deployed Helm release (name, revision, chart and chart
   version), the deployed release bundle, the rendered values, and the effective
   gateway, supervisor and sandbox runtime image references.
2. It SHALL resolve each effective image reference to an immutable digest and
   SHALL compare digests. Equal mutable tags SHALL NOT prove equal images.
3. It SHALL render the change from the deployed chart and the deployed effective
   image references, never from the controller's current defaults, the current
   default runtime image, or `target_bundle`.
4. It SHALL compare the full rendered result with the deployed result. The
   difference SHALL be limited to these approved keys: the supervisor
   application listener settings, the discovery reader authentication setting
   and the reader's client trust (OSG-SVCX-06), the setting that makes the
   gateway issue service hosts under the application domain (OSG-SVCX-08), and
   the application trust material for the gateway.
   The difference SHALL NOT change the effective gateway-service-routing value
   (`enable_gateway_service_routing`, OSG-ROUT-13). It MAY state an effective
   `false` value explicitly. On a gateway that still has gateway-mediated
   routing from before this feature, only the cutover and the opt-out of
   `sandbox-service-exposure.transitional.spec.md` (OSG-SVXT-02, OSG-SVXT-04)
   change that value.
5. It SHALL NOT pin, unpin or rewrite a user's image settings, and SHALL NOT
   change access bindings, workspace mode, gateway identity, or any other
   configuration.

When any of these reads fails, the controller SHALL set `service_exposure_state`
to `unavailable` and retry later. When an image cannot be resolved to a digest,
the digests differ, or the rendered difference contains any other key, the
controller SHALL set `unsupported`, apply nothing, and leave the installation
untouched. The controller SHALL repeat the proof immediately before each
mutation, including after a retry, a restart, detected drift or a late ingress
installation.

A service-exposure change SHALL NOT start a full provisioning pass, and the
controller SHALL NOT treat missing or drifted exposure configuration (a missing
ConfigMap, grant, listener or routing setting) as a reason to start one. It
SHALL repair such drift only through a proven configuration-only change. An
exposure change SHALL NOT mark an unrelated pending desired change as observed;
`observed_generation` SHALL advance only when the full provisioning pass for that
generation actually applies. An exposure change SHALL NOT restart a running
sandbox. The expected effect of a compatible change is one configuration restart
of the gateway workload.

#### Scenario: OSG-SVCX-03.01 -- Changed controller defaults do not leak into an old gateway

- GIVEN a gateway deployed by an older controller with no image pins
- AND a newer controller whose default gateway, supervisor and runtime images differ
- WHEN exposure is enabled on that gateway
- THEN the rendered change SHALL use the deployed image references and digests
- AND after the change the Helm release name, chart, chart version, bundle, effective image references, resolved digests and access bindings SHALL equal their values before the change
- AND only the approved keys SHALL differ in the rendered values
- AND the effective `enable_gateway_service_routing` value SHALL be unchanged

#### Scenario: OSG-SVCX-03.02 -- Equal tag with a different digest blocks activation

- GIVEN a gateway whose deployed supervisor image tag equals the configured tag
- AND the tag now resolves to a different digest than the running image
- WHEN the controller evaluates the change
- THEN `service_exposure_state` SHALL be `unsupported`
- AND no Helm apply, pod rollout or gateway replacement SHALL occur

#### Scenario: OSG-SVCX-03.03 -- Drift at equal generation does not reopen provisioning

- GIVEN an enabled, converged gateway
- WHEN the discovery reader authentication setting or the listener configuration is removed from the cluster and the controller resyncs at equal `generation`
- THEN the controller SHALL repair only the approved keys after a fresh configuration-only proof
- AND no full provisioning pass, image substitution or Helm apply of other values SHALL occur
- AND the same holds when the gateway's exposure is disabled

#### Scenario: OSG-SVCX-03.04 -- Unreadable release state

- GIVEN a gateway whose deployed Helm release cannot be read
- WHEN an owner enables exposure through the console, the CLI or a direct PATCH
- THEN the API SHALL record the desired setting
- AND the controller SHALL set `service_exposure_state` to `unavailable` with a reason that names the release read
- AND the controller SHALL apply nothing until a later proof succeeds

#### Scenario: OSG-SVCX-03.05 -- Concurrent unrelated change is preserved

- GIVEN a gateway with a pending `target_bundle` change at `generation` N+1 and `observed_generation` N
- WHEN the controller applies an exposure change
- THEN `observed_generation` SHALL remain N
- AND the pending change SHALL be applied only by its own provisioning pass

### Requirement: OSG-SVCX-04 -- Activation of Gateways Without a Recorded Choice

For a managed gateway whose `service_discovery_enabled` is absent, the
controller SHALL evaluate whether exposure can be activated. It SHALL activate
exposure only when the gateway is compatible (OSG-SVCX-01), application ingress
is configured for the cluster and meets its gates (OSG-SVCX-21), and the
OSG-SVCX-03 proof succeeds. Activation
SHALL NOT write `service_discovery_enabled`; the stored value stays absent until
an owner or administrator records a choice. The controller SHALL report the
outcome through `service_exposure_state`:

| Situation | Result |
|---|---|
| Compatible, ingress configured, proof succeeds | Apply the configuration-only change. State `enabled`. Running sandboxes are not restarted. |
| Confirmed incompatible or image equivalence not verifiable | Apply nothing. State `unsupported`. |
| Application ingress not configured or a gate not met (OSG-SVCX-21), gateway disconnected, or a read failed | Apply nothing. State `unavailable` with the dependency named. Retry with backoff. |

The evaluation SHALL NOT change the gateway's effective gateway-service-routing
value. A gateway that still has gateway-mediated routing from before this
feature is evaluated under OSG-SVXT-01 instead: discovery is activated
automatically, and application routes need the explicit cutover of OSG-SVXT-02
(`sandbox-service-exposure.transitional.spec.md`).

A new managed gateway (stored `true`) SHALL receive the exposure configuration
in its initial provisioning, so its first provisioning pass needs no later
configuration change. Its gateway-service-routing value SHALL be `false` from
its first provisioning pass (OSG-ROUT-13), whether or not application ingress is
configured. When application ingress is installed on the cluster after the
gateway was provisioned, the controller SHALL activate exposure only through the
OSG-SVCX-03 proof.

#### Scenario: OSG-SVCX-04.01 -- Compatible older gateway activates without upgrade

- GIVEN a live managed gateway created before the feature, with the setting absent, a compatible deployed build and application ingress configured
- WHEN the controller evaluates it
- THEN it SHALL apply only the approved configuration keys and set `service_exposure_state` to `enabled`
- AND the deployed release, bundle, effective images and running sandbox pods SHALL be unchanged
- AND `service_discovery_enabled` SHALL remain absent

#### Scenario: OSG-SVCX-04.02 -- Missing ingress is not an incompatibility

- GIVEN a compatible managed gateway on a cluster without configured application ingress
- WHEN the controller evaluates it
- THEN `service_exposure_state` SHALL be `unavailable` with a reason that names application ingress
- AND the installation SHALL be untouched
- AND when ingress is configured later, the controller SHALL activate exposure after a fresh proof

#### Scenario: OSG-SVCX-04.03 -- Incompatible gateway stays untouched

- GIVEN a managed gateway whose deployed gateway lacks `WatchServiceRoutes`
- WHEN the controller evaluates it, or an owner tries to enable exposure
- THEN the controller SHALL apply nothing
- AND the API SHALL reject a later restart request with `409` and the `unsupported` reason
- AND the console and CLI SHALL tell the user to create a new compatible gateway with service exposure enabled

#### Scenario: OSG-SVCX-04.04 -- New gateway without application ingress has no fallback

- GIVEN a cluster whose application ingress is not configured
- WHEN a user creates a managed gateway and exposes a service in one of its sandboxes
- THEN the rendered gateway configuration SHALL contain `enable_gateway_service_routing = false` from the first provisioning pass
- AND `service_exposure_state` SHALL be `unavailable` with a reason that names application ingress
- AND no request for the service SHALL be forwarded through the OpenShell gateway
- AND when application ingress is configured later, the service SHALL be served only through the application Gateway after a fresh OSG-SVCX-03 proof

### Requirement: OSG-SVCX-05 -- Safe Withdrawal

Turning exposure off SHALL withdraw application access independently of
compatibility, image verification, and the availability of the authentication
service. When `service_discovery_enabled` becomes `false`, or the gateway is deleted,
the controller SHALL:

1. stop serving every application route for the gateway at the application
   Gateway, so new requests and WebSocket upgrades fail;
2. revoke every public grant for the gateway (OSG-SVCX-14);
3. stop the discovery subscription and revoke the discovery reader identity
   (OSG-SVCX-06);
4. reclaim the gateway's authentication resources (OSG-SVCX-11) and other owned
   resources (OSG-SVCX-18);
5. remove the approved exposure configuration keys from the gateway only through
   a proven configuration-only change. When that proof fails, the controller
   SHALL leave the listener configuration in place and unrouted, and SHALL NOT
   start a Helm upgrade to turn exposure off.

Steps 1 and 2 SHALL complete without waiting for steps 3 to 5. The API SHALL
accept a request that sets `service_discovery_enabled` to `false` while the
controller is offline. When the controller cannot confirm withdrawal, the
application ingress SHALL fail closed for the gateway's hosts once its
authoritative state is older than the route lease (OSG-SVCX-06), so stale access
is bounded by that lease. The controller SHALL define how established streams
end: it SHALL close established connections for withdrawn routes within the
same bound. Gateway-mediated forwarding SHALL remain disabled after withdrawal;
neither withdrawal nor a failed withdrawal SHALL turn it on. On a gateway that
still has gateway-mediated routing from before this feature, turning exposure
off also turns that routing off (`sandbox-service-exposure.transitional.spec.md`,
OSG-SVXT-04).

Re-enabling SHALL require a compatible gateway and a fresh OSG-SVCX-03 proof, and
SHALL restore eligible routes with sign-in required.

#### Scenario: OSG-SVCX-05.01 -- Disable withdraws access when verification fails

- GIVEN an enabled gateway with protected and public services whose image equivalence can no longer be verified
- WHEN an owner disables exposure
- THEN new requests and upgrades to every service host of the gateway SHALL fail
- AND every public grant SHALL be revoked
- AND no Helm upgrade SHALL be started
- AND `service_exposure_state` SHALL become `disabled`

#### Scenario: OSG-SVCX-05.02 -- Disable while the controller is offline

- GIVEN an enabled gateway whose controller is disconnected
- WHEN an owner disables exposure
- THEN the API SHALL record the setting and report the change as pending
- AND application ingress SHALL deny the gateway's hosts no later than the route lease after its last authoritative update

#### Scenario: OSG-SVCX-05.03 -- Re-enable restores sign-in

- GIVEN a gateway with one service that was public before exposure was disabled
- WHEN an owner re-enables exposure on a compatible gateway
- THEN the service SHALL be restored with sign-in required
- AND the earlier public grant SHALL NOT be restored

#### Scenario: OSG-SVCX-05.04 -- Withdraw an established stream

- GIVEN an HTTP response or WebSocket that outlives an initial route lease
- WHEN the supervisor renews the lease and access stays valid
- THEN the stream SHALL continue without a fixed session lifetime
- WHEN exposure is disabled, the service disappears, the installation or endpoint changes, public access is revoked, the lease expires or the controller stops responding
- THEN Envoy SHALL end the affected stream within the lease bound, even if OpenShell continues advertising the service or the same endpoint recovers before the next check
- AND other gateways SHALL continue serving authorized requests

The controller SHALL configure Envoy's external processing filter after
authorization on the application listener. Each request SHALL keep a
monitoring RPC to the authorization processor (OSG-SVCX-33) through the end of the stream, including
after a WebSocket upgrade. The processor SHALL receive no message bodies.
On the request path only the authority and
trusted authorization metadata may reach this processor. Ingress SHALL strip
caller-supplied `Set-Cookie` fields before this step. On the response path
the processor SHALL inspect only `Set-Cookie` fields from headers and
trailers to enforce OSG-SVCX-13. Ingress SHALL remove every `Set-Cookie`
trailer, including on OAuth2 Proxy routes.
The processor SHALL recheck the installation, access
decision, active route and lease while the stream is open. It SHALL reset the
stream on revocation. The connection SHALL use bounded HTTP/2 keepalive so a
silent controller cannot leave a stream active indefinitely. The controller
SHALL verify this filter and keepalive on every replica before serving routes.

### Requirement: OSG-SVCX-06 -- Service Discovery

For each gateway with exposure enabled, the controller SHALL read the service
route snapshot and then watch for updates (`WatchServiceRoutes`). The controller
SHALL:

- use a dedicated, short-lived discovery-only client certificate
  (`OU=discovery`) per gateway, with a lifetime of at most 24 hours. Its
  authority SHALL be limited to reading service routes in the workspaces of
  that gateway, with no gateway administration privilege. The certificate SHALL
  chain to a CA that belongs to that gateway, and only the controller SHALL
  obtain a discovery certificate under that CA. The controller SHALL renew the
  certificate before expiry and revoke it on disable or deletion;
- enable the supervisor application listener and the reader authentication
  setting before discovery starts;
- relist the authoritative snapshot on reconnect, on a missed or out-of-order
  update, on a workspace change, and when its state is older than the route
  lease;
- honor the route lease OpenShell reports and withdraw a route whose lease
  expires without renewal;
- keep live routing decisions in the cluster. The database stores user intent
  and a bounded inventory mirror for management. A database row SHALL NOT
  authorize traffic.

The gateway SHALL authenticate the reader with OpenShell's discovery
certificate setting: `[openshell.gateway.mtls_auth]` SHALL contain
`discovery_enabled = true` and SHALL keep `enabled = false`, so a client
certificate never authenticates a user; OIDC authenticates users. The gateway
SHALL NOT load a discovery grant file. A gateway whose deployed OpenShell
release reads only a discovery grant file is handled by
`sandbox-service-exposure.transitional.spec.md` (OSG-SVXT-07).

To revoke the reader, the controller SHALL close its discovery connections to
the gateway, delete the reader's private key and certificate, and stop
renewing it. It SHALL issue no new reader certificate for the gateway until
exposure is enabled again. Removing `discovery_enabled` from the gateway is
part of the configuration-only withdrawal of OSG-SVCX-05 step 5. Until that
step applies, the lifetime of the deleted certificate bounds how long a copy of
it could still read routes; OpenShell checks the expiry on every discovery
request and on active watches.

Discovery SHALL NOT require, cause or depend on a change of the gateway's own
service routing (`enable_gateway_service_routing`, OSG-ROUT-13). Where that
routing is off, discovery SHALL keep it off. The controller
SHALL NOT route application traffic through the OpenShell gateway, including
during an outage of the application ingress. On a gateway that still has
gateway-mediated routing from before this feature, discovery runs without
changing that routing (`sandbox-service-exposure.transitional.spec.md`,
OSG-SVXT-01).

#### Scenario: OSG-SVCX-06.01 -- Reader cannot administer the gateway

- GIVEN the discovery reader identity for a gateway
- WHEN it calls a gateway administration RPC or reads routes in another workspace
- THEN OpenShell SHALL deny the call

#### Scenario: OSG-SVCX-06.02 -- Relist after a missed update

- GIVEN a running watch for a gateway
- WHEN the stream disconnects and updates were published meanwhile
- THEN the controller SHALL relist the snapshot before it serves new routes
- AND it SHALL withdraw routes absent from the new snapshot

#### Scenario: OSG-SVCX-06.03 -- A stale database row does not route

- GIVEN an inventory row for a service whose route lease expired in the cluster
- WHEN a request arrives for its host
- THEN application ingress SHALL deny the request

#### Scenario: OSG-SVCX-06.04 -- Reader authentication is rendered as a certificate setting

- GIVEN a managed gateway on the pinned OpenShell release
- WHEN the controller applies exposure to it
- THEN the rendered `[openshell.gateway.mtls_auth]` table SHALL contain `discovery_enabled = true` and `enabled = false`
- AND the rendered `[openshell.gateway.auth]` table SHALL NOT contain `discovery_grants_file`
- AND the gateway SHALL start and SHALL serve the reader's `WatchServiceRoutes` stream

#### Scenario: OSG-SVCX-06.05 -- A certificate from another gateway is rejected

- GIVEN two managed gateways A and B with exposure enabled
- WHEN a client presents gateway B's discovery reader certificate to gateway A
- THEN gateway A SHALL reject the connection or the call
- AND it SHALL return no service route

#### Scenario: OSG-SVCX-06.06 -- Revocation when the withdrawal proof fails

- GIVEN an enabled gateway whose controller holds a discovery reader certificate
- AND the configuration-only proof of OSG-SVCX-05 step 5 fails for that gateway
- WHEN an owner disables exposure
- THEN the controller SHALL close its discovery connections to the gateway
- AND the reader's private key and certificate SHALL no longer exist in the cluster
- AND no Helm upgrade SHALL be started
- AND the gateway SHALL reject the deleted certificate once its lifetime of at most 24 hours ends

### Requirement: OSG-SVCX-07 -- Inventory Sync

The controller SHALL mirror each gateway's inventory to the API server through
the authenticated gRPC `SyncServices` call. The API server SHALL accept a
`SyncServices` report only for gateways assigned to the reporting controller's
cluster (SEC-RBAC-40) and SHALL reject any other report. A report SHALL carry,
per service, the gateway, workspace, sandbox ID and name, service name, host,
route version, route lease expiry, applied access policy, and protocol; and per
gateway, the exposure state, the observed exposure generation, and the sandboxes
whose ready supervisor lacks the application listener (OSG-SVCX-17).

Reports SHALL be bounded per call. A gateway whose inventory exceeds one call
SHALL be reported in pages that together form one consistent snapshot. The API
server SHALL NOT drop rows silently; when a limit is reached, it SHALL record the
inventory as incomplete and report it as unavailable rather than partial. The
inventory mirror SHALL record its report time; the API SHALL treat an inventory
older than the route lease, or from a disconnected controller, as stale.

While the pages of a new snapshot arrive, the API SHALL keep serving the last
complete snapshot and its connection state, and SHALL accept access policy
changes. When the snapshot completes, the access of every service in it SHALL
be decided from the policies stored at that moment, so a policy change made
during the upload, including a revoked public grant, is never overwritten.

#### Scenario: OSG-SVCX-07.01 -- Cross-cluster report is rejected

- GIVEN a controller authenticated for cluster A
- WHEN it sends `SyncServices` for a gateway assigned to cluster B
- THEN the API server SHALL reject the report
- AND the stored inventory for that gateway SHALL be unchanged

#### Scenario: OSG-SVCX-07.02 -- Large inventory is not truncated

- GIVEN a gateway with more services than one report holds
- WHEN the controller syncs it
- THEN the API server SHALL store every service from the complete snapshot
- AND an incomplete snapshot SHALL be reported as unavailable, not as a shorter list

#### Scenario: OSG-SVCX-07.03 -- Policy change during a multi-page upload

- GIVEN a public service X and a controller that has sent page 1 of a two-page snapshot that lists X as public
- WHEN the owner changes X to `authenticated` and the controller then sends the final page
- THEN the stored inventory SHALL list X as `authenticated` with the change not yet applied
- AND the next snapshot reply SHALL NOT grant X public access
- AND between the pages the collection SHALL still list the last complete snapshot

### Requirement: OSG-SVCX-32 -- Batch service inventory leases by cluster

The controller SHALL send full inventory reports on material changes, startup,
recovery, pending restart work and staggered drift checks. It SHALL coalesce
events and bound concurrency. When discovery only extends a service expiry,
the controller SHALL defer reporting until the API needs the new deadline.
Shortened deadlines and withdrawals SHALL take effect locally at once.
The controller SHALL NOT upload an unchanged inventory every two seconds.

A complete report MAY issue a revision for the controller's cluster and the
current gateway, setting generation, routing mode and snapshot. The controller
SHALL use the same authenticated service channel for a jittered cluster
heartbeat (`SyncServiceLeases`) of at most 256 distinct namespaces per call.
The API SHALL read a batch together and store freshness separately from the
inventory. Unchanged leases SHALL NOT update gateway rows or snapshot rows.
A policy change, restart request, replacement snapshot, partial upload or
exposure change SHALL invalidate the prior revision. An expired connected
inventory SHALL require a full report.

#### Scenario: OSG-SVCX-32.01 -- Idle gateways share a heartbeat

- GIVEN two connected managed gateways on one controller with unchanged inventories
- WHEN both revisions are current
- THEN one lease request SHALL renew both without changing either inventory row
- AND the inventory SHALL become stale within 15 seconds without successful reporting
- AND a heartbeat SHALL NOT extend a service's stored route expiry

#### Scenario: OSG-SVCX-32.02 -- Policy changes and failures

- GIVEN an existing service authorization
- WHEN a batch fails, omits a gateway or no longer matches its current revision
- THEN the controller SHALL NOT extend that authorization
- AND a confirmed revision change SHALL wake a full inventory report
- AND streams and requests SHALL fail closed by the original ten-second authorization deadline
- AND only a matching response measured from RPC start SHALL extend a current lease

#### Scenario: OSG-SVCX-32.03 -- Rolling update

- GIVEN an older peer that does not issue or understand inventory revisions
- WHEN the controller exchanges an inventory with that peer
- THEN compatibility reporting SHALL preserve the existing authorization deadline
- AND the controller SHALL switch to batched renewal once the API issues a usable revision

#### Scenario: OSG-SVCX-32.04 -- A stalled API connection during a rollout

- GIVEN a controller renewing service leases over the shared cluster connection
- WHEN a retiring API endpoint accepts the connection but stalls during TLS
- THEN the controller SHALL bound each connection attempt to two seconds
- AND reconnect with jittered backoff bounded by two seconds on the same cluster channel
- AND a reconnect SHALL NOT trigger per-gateway reports or extend authorization
- AND without confirmation the original ten-second deadline SHALL still apply

### Requirement: OSG-SVCX-08 -- Service Hosts and Route Validation

Each service host SHALL be one stable, hashed DNS label directly under the
cluster's application domain, for example
`<label>.apps.hyp0.infra.hypershell.app`. The controller SHALL configure
OpenShell to issue hosts under that domain and SHALL use the hostname OpenShell
returns. The application domain is a per-cluster setting.

Before it serves a route, the controller SHALL verify the exact application
domain, the route owner gateway, the workspace, the service installation, the
sandbox ID, the sandbox namespace, a ready supervisor pod owned by that
sandbox, the pod IP, and the listener port. It SHALL reject host collisions,
unknown hosts, stale addresses, backends outside the verified sandbox pod, and
requests whose TLS SNI does not match the HTTP Host or HTTP/2 `:authority`. A
hash SHALL NOT be treated as authorization.

#### Scenario: OSG-SVCX-08.01 -- Same names on two gateways get distinct hosts

- GIVEN two managed gateways that each expose service `web` on sandbox `example`
- WHEN both services are discovered
- THEN each SHALL have a distinct host under the same application domain
- AND each host SHALL reach only its own supervisor

#### Scenario: OSG-SVCX-08.02 -- Reused pod IP is rejected

- GIVEN a route whose verified supervisor pod was deleted and whose IP was reused by another pod
- WHEN a request arrives before the route is updated
- THEN application ingress SHALL NOT forward it to the new pod

#### Scenario: OSG-SVCX-08.03 -- Mismatched SNI and authority

- GIVEN a TLS connection with SNI for service A
- WHEN the request carries a Host or `:authority` for service B
- THEN application ingress SHALL reject the request without forwarding it
- AND it SHALL return HTTP 421 before route lookup so a browser reusing an HTTP/2 connection can retry with the correct SNI
- AND the retry SHALL require all normal authorization checks

### Requirement: OSG-SVCX-09 -- Direct Supervisor Routing and Network Isolation

Application ingress SHALL forward each verified request directly to the
supervisor application listener of the owning sandbox, which forwards it to the
declared workload port. The controller SHALL update endpoints when a supervisor
is replaced and SHALL withdraw stale endpoints within the route lease.

Enforced NetworkPolicy SHALL allow traffic to a supervisor application listener
only from the Envoy pods of the application Gateway, and SHALL deny
cross-gateway and cross-namespace access to supervisor listeners, OAuth2 Proxy
workloads, and the internal endpoints of the application Gateway. The deployment SHALL require a NetworkPolicy-enforcing
network plugin; local Kind environments that test this feature SHALL use one
(for example Calico).

Before attaching a route, the verifier in the same Envoy pod MAY make a TLS
handshake to that listener under the same policy (OSG-SVCX-31). Neither the
controller nor inventory service SHALL gain direct listener access.

#### Scenario: OSG-SVCX-09.01 -- Hostile sibling namespace

- GIVEN a pod in another gateway's namespace
- WHEN it connects directly to a supervisor application listener or an OAuth2 Proxy of a different gateway
- THEN the connection SHALL be denied by NetworkPolicy

#### Scenario: OSG-SVCX-09.02 -- Supervisor replacement updates the endpoint

- GIVEN a served route whose sandbox restarts with a new supervisor pod and IP
- WHEN the new supervisor becomes ready with the listener
- THEN the route SHALL point to the new endpoint
- AND the old endpoint SHALL be withdrawn within the route lease

### Requirement: OSG-SVCX-10 -- Application Protocols

Application ingress SHALL support HTTPS with HTTP/1.1 and HTTP/2, and WebSocket
upgrades, end to end from the client to the workload. Protocol negotiation SHALL
be verified on both the client side and the upstream side; an HTTP/2 response at
the edge SHALL NOT be taken as proof of upstream HTTP/2. Streaming responses and
long-lived connections SHALL work. Ingress SHALL preserve the requested host and
path. Native gRPC to workloads is outside the supported protocol set; HyperShell
SHALL NOT expose an unauthenticated native gRPC endpoint.

#### Scenario: OSG-SVCX-10.01 -- WebSocket after sign-in

- GIVEN a signed-in browser on a protected service
- WHEN the page opens a same-origin WebSocket
- THEN the upgrade SHALL succeed with the same session
- AND messages SHALL flow in both directions to the workload

### Requirement: OSG-SVCX-11 -- Default Sign-In and Lazy Authentication Resources

Every new or replaced service SHALL use HyperShell SSO and require sign-in. A
service declaration from OpenShell SHALL NOT opt out of authentication; only
the HyperShell management API (OSG-SVCX-14) can switch a service to
application-managed authentication.

The controller SHALL create one OAuth2 Proxy and one confidential Keycloak
client per gateway, shared only by that gateway's services, when the gateway's
first eligible route appears. A gateway with no eligible route SHALL have
neither. Application ingress SHALL deny requests to a host, with a pending
response that says sign-in is being prepared, until the route and its
authentication are ready. A service SHALL NEVER be served anonymously while
authentication starts. The controller SHALL remove both resources when the last
route of the gateway disappears (after a grace period of at most 5 minutes),
when exposure is disabled, or when the gateway is deleted.

The controller SHALL hold only the Keycloak permissions it needs to manage the
clients it owns, and SHALL obtain its credentials as approved short-lived
identities through managed secret delivery. Reader keys, private trust,
Kubernetes credentials and management tokens SHALL stay out of browsers, CLIs,
logs and unrelated pods.

#### Scenario: OSG-SVCX-11.01 -- No proxy before first use

- GIVEN a new managed gateway with exposure enabled and no exposed service
- WHEN provisioning completes
- THEN discovery SHALL run
- AND no OAuth2 Proxy workload or Keycloak client SHALL exist for the gateway

#### Scenario: OSG-SVCX-11.02 -- First service triggers authentication setup

- GIVEN that gateway
- WHEN a user runs `openshell service expose web-demo 8000 example`
- THEN OpenShell SHALL return an HTTPS URL under the application domain without any HyperShell action
- AND requests to that URL SHALL receive the pending response until the proxy and client are ready
- AND then the request SHALL redirect to sign-in

#### Scenario: OSG-SVCX-11.03 -- Last service removal reclaims resources

- GIVEN a gateway with one exposed service
- WHEN the user runs `openshell service delete web-demo example`
- THEN the route SHALL be withdrawn
- AND the OAuth2 Proxy and Keycloak client SHALL be removed after the grace period

#### Scenario: OSG-SVCX-11.04 -- Preserve existing authentication resources during discovery recovery

- GIVEN an enabled gateway with existing authentication resources
- WHEN discovery is starting, disconnected or unable to validate a nonempty snapshot
- THEN the controller SHALL allow recovery within the five-minute cleanup limit
- AND it SHALL NOT create a proxy, extend a grant or serve an expired route based on this grace period
- AND a connected empty snapshot SHALL start a shorter cleanup grace period
- AND renewed demand SHALL cancel pending cleanup
- AND explicit disablement SHALL bypass the grace period

### Requirement: OSG-SVCX-12 -- Sign-In Flow and Browser Session

Sign-in SHALL use Keycloak with the existing Red Hat SSO identity broker. Any
user authenticated through that broker MAY reach a protected service; the
application owns further authorization. Workspace membership and gateway roles
SHALL NOT be assumed, and management permissions stay separate from application
sign-in. The proxy SHALL verify the token issuer, audience, signature, expiry and
broker identity. A client that cannot use a browser session MAY instead send a
platform bearer access token for the gateway's application client in the
`Authorization` header. Application ingress SHALL accept it only with token type
`Bearer` and after the same checks. Ingress uses this header only for platform
authentication and never forwards it (OSG-SVCX-13).

The flow SHALL be the authorization code flow with PKCE S256, state, nonce,
exact registered HTTPS callback URIs, and short-lived sessions. Direct access
grants SHALL be disabled on the client. Callbacks SHALL be registered per
service host. A shared sign-in endpoint is allowed only if the return flow binds
a single-use code to the exact original service, gateway, browser and safe
return path. The flow SHALL reject replay, open redirects, callback substitution
and cross-tenant session reuse.

Session cookies SHALL be host-only `__Host-` cookies with `Secure`, `HttpOnly`,
`Path=/`, no `Domain`, and a `SameSite` value that allows the sign-in return. A
wildcard certificate SHALL NOT imply a wildcard cookie. The proxy SHALL validate
the `Origin` of WebSocket upgrades and reject cross-origin upgrades.

#### Scenario: OSG-SVCX-12.01 -- Return to the original service

- GIVEN an unauthenticated browser that opens a protected service URL
- WHEN the user signs in through Red Hat SSO
- THEN the browser SHALL return to the original URL and receive the application response
- AND the session cookie SHALL be host-only for that service host

#### Scenario: OSG-SVCX-12.02 -- Session from one tenant is rejected by another

- GIVEN a session cookie for a service on gateway A
- WHEN it is presented to a service host on gateway B
- THEN the proxy for gateway B SHALL treat the request as unauthenticated

#### Scenario: OSG-SVCX-12.03 -- Replayed callback

- GIVEN a completed sign-in callback
- WHEN the same callback URL is requested again, or with another service's state
- THEN the proxy SHALL reject it without creating a session

### Requirement: OSG-SVCX-13 -- Request Sanitization, Credential Forwarding and Identity Headers

Application ingress SHALL apply this table to every request that it forwards to
an application, including the opening HTTP request of a WebSocket connection,
and to every response that it returns from an application:

| Data or decision | HyperShell SSO (default) | Application-managed authentication |
|---|---|---|
| Who admits requests | Ingress forwards a request only after it verifies the host session of the gateway's OAuth2 Proxy, or a platform bearer access token that passes the checks of OSG-SVCX-12. The application enforces its own permissions. | Ingress forwards any request while the public grant is current (OSG-SVCX-14). The application authenticates and authorizes every request itself. |
| Caller `Authorization` | Used only for platform authentication. Never forwarded, also after a successful validation and also when the OpenShell authorization mode is `bearer-passthrough`. | One well-formed `Bearer` credential is forwarded unchanged, byte for byte. Ingress rejects every other scheme. Ingress does not validate it as a HyperShell sign-in. The workload receives it only when the OpenShell authorization mode is `bearer-passthrough`. When the request has none, the application receives none. |
| `X-HyperShell-*` | Every caller-supplied header whose name starts with `X-HyperShell-` is removed. Ingress adds only `X-HyperShell-User-ID` (the token subject), `X-HyperShell-Name` when the token has a name, and `X-HyperShell-Email` when the broker supplies a verified email. | Every caller-supplied `X-HyperShell-*` header is removed. Ingress adds no platform identity header. |
| Proxy credentials, forwarded tokens and forwarded identity headers | Removed | Removed |
| Platform credentials: reserved cookies and credentials that the OAuth2 Proxy or the authorization service generates | Never forwarded to the application | Never forwarded to the application |
| Application cookies and `Set-Cookie` | Forwarded and returned when they pass the cookie rules below | Forwarded and returned when they pass the cookie rules below |

**Removed request headers.** In both modes, ingress SHALL remove these headers,
matched by case-insensitive name: `Proxy-Authorization`; every header whose
name starts with `X-HyperShell-` or `X-Auth-Request-`; and
`X-Forwarded-Access-Token`, `X-Forwarded-User`, `X-Forwarded-Email`,
`X-Forwarded-Groups` and `X-Forwarded-Preferred-Username`. In HyperShell SSO it
SHALL also remove `Authorization`. Ingress SHALL NOT copy a platform credential
into a header of the forwarded request. This includes the `Authorization` value
that the OAuth2 Proxy returns from its session check.

**Authorization syntax.** A request SHALL carry at most one `Authorization`
field. Its value SHALL be one `credentials` value in the syntax of RFC 9110,
section 11.4: `auth-scheme [ 1*SP ( token68 / #auth-param ) ]`. A value that
has only an auth-scheme is therefore well-formed. It SHALL contain only visible
ASCII characters and spaces. In both modes, ingress SHALL reject with `400` a
request that has more than one `Authorization` field, an empty value, or a
value outside this syntax, before any authentication call or forwarding. The
response SHALL NOT echo the value.

Ingress SHALL NOT authenticate with, or forward, a value that combines more
than one field. When the authorization check receives repeated fields as one
comma-joined value, the combined value is never a supported `Bearer`
credential, because a token68 contains no comma. Ingress therefore rejects it
with `400` in application-managed authentication, and in HyperShell SSO it
rejects it with `400` or denies it as a failed platform authentication.

**Supported scheme.** In application-managed authentication, the only
supported scheme is `Bearer` (RFC 6750, section 2.1), compared without regard
to case, followed by one or more spaces and one token68. Ingress SHALL reject
with `400` a well-formed value with any other scheme, or a `Bearer` value
without exactly one token68, before forwarding. In HyperShell SSO, a value
with any scheme other than a platform `Bearer` access token is a failed
platform authentication (OSG-SVCX-12): ingress denies the request and never
forwards the value.

**Application credentials.** In application-managed authentication, ingress
SHALL NOT decode, verify, classify, store or log the forwarded `Bearer`
credential beyond the syntax check above, and SHALL NOT count it as a sign-in failure. The appearance of a bearer
token does not reliably show whether it is a platform credential. The user
documentation therefore tells clients never to send a platform credential to a
service with application-managed authentication (WEB-UDOC-14).

**No fallback.** When a HyperShell SSO check fails, ingress SHALL deny the
request (OSG-SVCX-24). Failures include a missing or invalid credential, an
OAuth2 Proxy that cannot be reached or does not answer in time, and a missing
token verifier. Ingress SHALL NOT then forward the request under the rules of
application-managed authentication, and SHALL NOT forward the caller's
`Authorization`.

**Reserved cookies.** These cookie name prefixes are reserved for the platform
on every service host. A name matches when it starts with the prefix, compared
without regard to case:

| Prefix | Platform cookies it covers |
|---|---|
| `__Host-hs-` | The OAuth2 Proxy session cookie of the gateway (`__Host-hs-<gateway>`), its CSRF cookies and its split cookies (`__Host-hs-<gateway>_<n>`) |
| `_oauth2_proxy` | The default cookie names of OAuth2 Proxy |
| `hypershell_` | The web console session and sign-in cookies (`hypershell_session`, `hypershell_login`; `oidc-integration.spec.md`) |

**Cookies on requests.**

- When a request carries more than one `Cookie` field, for example because an
  HTTP/2 client splits the header (RFC 9113, section 8.2.3), ingress SHALL join
  the fields with `; ` before it parses them. A split `Cookie` header is not
  ambiguous.
- Ingress SHALL remove every reserved cookie from the `Cookie` header that it
  forwards to the application, and SHALL keep every other cookie in the order
  received.
- When the `Cookie` header cannot be parsed without ambiguity as a list of
  cookie name-value pairs (RFC 6265, section 4.2), ingress SHALL forward no
  `Cookie` header to the application. The OAuth2 Proxy SHALL still receive
  each reserved cookie that parses on its own, so that a malformed application
  cookie does not end the platform session.
- The OAuth2 Proxy SHALL receive only reserved cookies, both for the session
  check and on its reserved paths. It SHALL NOT receive application cookies or
  the caller's `Authorization`.

**Cookies on responses.** Ingress SHALL remove from an application response
each `Set-Cookie` field that:

- sets a reserved cookie;
- has a `Domain` attribute, so that every application cookie stays host-only
  and no application can set a cookie for another service host or for the
  application domain;
- cannot be parsed without ambiguity as one cookie (RFC 6265, section 4.1), for
  example a field with no name, no `=`, a control character, a name outside
  the cookie-name syntax, or a value outside the cookie-value syntax of RFC
  6265, section 4.1.1.

Ingress SHALL return every other `Set-Cookie` field unchanged. Only the OAuth2
Proxy route SHALL set reserved cookies, and these SHALL be host-only `__Host-`
cookies with `Secure`, `HttpOnly` and `Path=/` (OSG-SVCX-12).

**Reserved paths.** In both modes, the `/oauth2/` path prefix of every service
host is reserved for the OAuth2 Proxy of the gateway. Ingress SHALL route
requests under this prefix only to the OAuth2 Proxy and SHALL NOT forward them
to the application. An application cannot serve paths under `/oauth2/`.
The same rule SHALL apply to the bare `/oauth2` path with or without a query.

**Checks common to both modes.** Before it forwards a request, ingress SHALL
apply the same checks in both modes: the exact host and SNI (OSG-SVCX-08), the
`Origin` check below, the installation and route version, the live supervisor
(OSG-SVCX-26), tenant and network isolation (OSG-SVCX-09, OSG-SVCX-29), and TLS
(OSG-SVCX-22, OSG-SVCX-23). Ingress SHALL reject with `403` a request whose
`Origin` header is present and is not exactly the origin of the service
(`https://<host>`).

**Confidentiality.** The controller, the configuration it reconciles, and their
logs, errors, metrics and traces SHALL NOT record the value of an
`Authorization`, `Proxy-Authorization`, `Cookie` or `Set-Cookie` header, a
forwarded token or a cookie value. They MAY record that a header was present,
rejected or removed, as bounded counts or reason codes. Test evidence SHALL
redact these values.

**Enforcement.** The request sanitization and the response cookie filter are
ingress controls (OSG-SVCX-25). Before it serves a route, the controller SHALL
confirm both in the active configuration of every replica of the application
Gateway. Ingress SHALL deny requests to a host while either control is missing
or not confirmed. Authorization SHALL inspect the original request header
bytes and individual repeated fields. It SHALL reject a managed request
when the original header map is unavailable or ambiguous.

**Delivery to the workload: two opt-ins.** The workload receives a caller
`Bearer` credential only when both of these hold:

1. The OpenShell declaration of the service has the authorization mode
   `bearer-passthrough`. The service owner opts in once, when declaring the
   service. With the OpenShell default, `strip`, the supervisor removes
   `Authorization`, and the workload receives none, also under a public grant.
2. HyperShell holds a current public grant for the exact route version,
   including the declaration revision (OSG-SVCX-14), and the credential passes
   the checks above.

HyperShell SHALL NOT read, set or change the OpenShell authorization mode, and
the console and the API SHALL NOT claim that HyperShell has verified it. In
HyperShell SSO, ingress removes `Authorization` before forwarding, so the
supervisor setting has no effect. Every other hop between the application
Gateway and the workload port SHALL deliver the forwarded `Authorization`
header and the application cookies unchanged.

**Documentation.** The deployment documentation of the services component SHALL
list the removed headers, the reserved cookie prefixes, the `Set-Cookie` rules
and the reserved paths. It SHALL name the cookies that cannot pass (reserved
names, cookies with a `Domain` attribute, and fields that cannot be parsed). It
SHALL state that a service with a public grant receives application cookies,
and a caller's `Bearer` credential only when its OpenShell authorization mode
is `bearer-passthrough`, and SHALL link to the user documentation
(WEB-UDOC-14).

#### Scenario: OSG-SVCX-13.01 -- Spoofed identity is removed

- GIVEN a request with the caller-supplied headers `X-HyperShell-User-ID` and `X-HyperShell-Groups`
- WHEN it reaches a service with application-managed authentication
- THEN the workload SHALL receive no `X-HyperShell-*` header

#### Scenario: OSG-SVCX-13.02 -- Verified identity in HyperShell SSO

- GIVEN a signed-in user on a service with HyperShell SSO
- AND a request that carries a caller-supplied `X-HyperShell-Email` header
- WHEN the request is forwarded
- THEN the workload SHALL receive `X-HyperShell-User-ID` equal to the token subject
- AND it SHALL receive `X-HyperShell-Email` only when the broker supplied a verified email, and never the caller's value
- AND it SHALL NOT receive the caller's `Authorization` header, a reserved cookie or the access token

#### Scenario: OSG-SVCX-13.03 -- Application-managed authentication forwards the exact header

- GIVEN a service with application-managed authentication whose OpenShell authorization mode is `bearer-passthrough`
- WHEN a client sends an HTTP request, and then opens a WebSocket, each with one header `Authorization: Bearer <application-token>`
- THEN the workload SHALL receive the same `Authorization` field value, byte for byte, on the request and on the opening request of the WebSocket
- AND it SHALL receive no `X-HyperShell-*` header
- AND the OAuth2 Proxy SHALL receive neither request

#### Scenario: OSG-SVCX-13.04 -- A missing credential stays missing

- GIVEN a service with application-managed authentication
- WHEN a client sends a request without an `Authorization` header
- THEN the workload SHALL receive the request without an `Authorization` header
- AND the application SHALL decide whether to accept it

#### Scenario: OSG-SVCX-13.05 -- Duplicate or malformed Authorization is rejected

- GIVEN a service in either mode
- WHEN a request carries two `Bearer` `Authorization` fields, an empty `Authorization` value, or a value with a control character
- THEN ingress SHALL respond `400` without the value in the response
- AND neither the workload nor the OAuth2 Proxy SHALL receive the request

#### Scenario: OSG-SVCX-13.13 -- Unsupported scheme in application-managed authentication

Source: issue #1527, owner decision of 17 December 2026 (Bearer requires two independent opt-ins).

- GIVEN a service with application-managed authentication
- WHEN a client sends `Authorization: Basic <credentials>`, `Authorization: Negotiate` with only a scheme, or `Authorization: Bearer` without a token
- THEN ingress SHALL respond `400` without the value in the response
- AND the workload SHALL receive no request

#### Scenario: OSG-SVCX-13.14 -- A scheme without credentials in HyperShell SSO

Source: RFC 9110, section 11.4 `credentials` grammar, which OSG-SVCX-13 cites
(spec review of #1529, resolved gap 3).

- GIVEN a service with HyperShell SSO
- WHEN a client sends `Authorization: Negotiate`, which has only an auth-scheme
- THEN ingress SHALL treat it as a failed platform authentication and SHALL NOT respond `400`
- AND the workload SHALL receive no request and no `Authorization` value

#### Scenario: OSG-SVCX-13.15 -- OpenShell strip mode withholds the credential

Source: issue #1527, owner decision of 17 December 2026 (Bearer requires two independent opt-ins).

- GIVEN a service with application-managed authentication whose OpenShell authorization mode is `strip`, the OpenShell default
- WHEN a client sends one header `Authorization: Bearer <application-token>`
- THEN ingress SHALL forward the request
- AND the workload SHALL receive the request without an `Authorization` header

#### Scenario: OSG-SVCX-13.16 -- HyperShell SSO strips Authorization with passthrough enabled

Source: issue #1527, owner decision of 17 December 2026 (Bearer requires two independent opt-ins).

- GIVEN a service with HyperShell SSO whose OpenShell authorization mode is `bearer-passthrough`
- WHEN a signed-in client sends a request with a valid platform bearer access token
- THEN the workload SHALL receive the verified identity headers and no `Authorization` header

#### Scenario: OSG-SVCX-13.17 -- A split HTTP/2 Cookie header

Source: RFC 9113, section 8.2.3 (spec review of #1529, resolved gap 4).

- GIVEN an HTTP/2 request that carries the cookies `app_session` and `__Host-hs-<gateway>` in two `cookie` fields
- WHEN ingress forwards it to the application
- THEN the workload SHALL receive one `Cookie` header with `app_session` and no reserved cookie

#### Scenario: OSG-SVCX-13.06 -- HyperShell SSO never forwards Authorization

- GIVEN a service with HyperShell SSO
- WHEN a client sends a valid platform bearer access token
- THEN the workload SHALL receive the request with the verified identity headers and without an `Authorization` header
- WHEN a client sends an application token that is not a valid platform credential, or the OAuth2 Proxy cannot be reached
- THEN ingress SHALL deny the request
- AND the workload SHALL receive no request and no `Authorization` value

#### Scenario: OSG-SVCX-13.07 -- Cookies are separated on requests

- GIVEN a browser that holds the reserved cookie `__Host-hs-<gateway>` and the application cookie `app_session` for a service host
- WHEN it sends a request to the application
- THEN the workload SHALL receive `app_session` and no reserved cookie
- AND in HyperShell SSO the OAuth2 Proxy session check SHALL receive `__Host-hs-<gateway>` and not `app_session`

#### Scenario: OSG-SVCX-13.08 -- An application cannot set platform or sibling cookies

- GIVEN a service in either mode whose response carries `Set-Cookie` fields for `__HOST-HS-<gateway>`, for `hypershell_session`, for `theme` with `Domain=<application domain>`, for `app_session` with `Secure; HttpOnly; Path=/`, and for `cart` with `Path=/`
- AND the response also carries a `Set-Cookie` trailer
- WHEN ingress returns the response
- THEN the client SHALL receive only the `Set-Cookie` fields for `app_session` and `cart`, unchanged and in order
- AND the client SHALL receive no `Set-Cookie` trailer

#### Scenario: OSG-SVCX-13.09 -- An ambiguous Cookie header fails closed

- GIVEN a request whose `Cookie` header cannot be parsed as cookie name-value pairs
- WHEN ingress forwards the request to the application
- THEN the workload SHALL receive no `Cookie` header

#### Scenario: OSG-SVCX-13.10 -- Reserved OAuth paths stay isolated

- GIVEN a service with application-managed authentication
- WHEN a client requests `/oauth2/start` with an application `Authorization` header and an application cookie
- THEN the request SHALL NOT reach the workload
- AND any request forwarded to the OAuth2 Proxy SHALL carry neither the `Authorization` header nor the application cookie

#### Scenario: OSG-SVCX-13.11 -- Cross-origin request in either mode

- GIVEN two services A and B on the same application domain, in either mode
- WHEN a request to A, including an OAuth path, carries `Origin: https://<host of B>`, an empty `Origin` or multiple `Origin` fields
- THEN ingress SHALL respond `403`
- AND the workload of A SHALL receive no request

#### Scenario: OSG-SVCX-13.12 -- Credentials stay out of telemetry

- GIVEN requests with `Authorization`, `Proxy-Authorization` and `Cookie` values in both modes, including rejected requests
- WHEN the controller logs, records metrics and traces, and reports errors for them
- THEN no log line, metric label, span attribute or error message SHALL contain those values

### Requirement: OSG-SVCX-14 -- Public Access Grant for Application-Managed Authentication

The public access grant is the API representation of application-managed
authentication. The access policy value `public` selects application-managed
authentication, and the value `authenticated` selects HyperShell SSO
(OSG-SVCX-16). A service has exactly one of the two modes.

An owner or administrator of the gateway (SEC-RBAC-40) MAY switch one service
to application-managed authentication through the management API with an
explicit confirmation. The grant SHALL apply only to the exact installation and
route version the caller reviewed. The API SHALL reject a request whose version
does not match the current inventory with `409`. The controller SHALL revoke
the grant when the installation disappears, its route expires, the service is
replaced, exposure is disabled, or authoritative state is lost. A caller MAY
restore HyperShell SSO at any time, without a confirmation.

Application ingress SHALL fail closed: on a stale access policy, unavailable
sign-in, an unknown route or an invalid certificate it SHALL deny the request.
It SHALL NOT serve a service under application-managed authentication because
a HyperShell SSO check failed (OSG-SVCX-13).

A change of mode changes HyperShell policy only. The switch SHALL NOT restart
the OpenShell gateway, the supervisor or the sandbox, and SHALL NOT rewrite or
redeclare the OpenShell service declaration, including its authorization mode.

The route version of a service includes its declaration revision. When the
service owner exposes an existing service again, for example to change its
OpenShell authorization mode, OpenShell reports a new declaration revision. The
earlier public grant SHALL then no longer apply, the service SHALL use
HyperShell SSO, and application-managed authentication SHALL need a new
confirmation for the new route version.

A change of mode in either direction SHALL apply to new requests and WebSocket
upgrades once the controller applies it. Established streams that were opened
under the earlier mode SHALL end within the OSG-SVCX-05 bound, so that no
stream continues under the rules of the earlier mode. A revoked grant SHALL end
established streams in the same way.

#### Scenario: OSG-SVCX-14.01 -- Application-managed authentication requires confirmation

- GIVEN a service with HyperShell SSO visible to a gateway owner
- WHEN the owner sends a policy change to `public` without confirmation
- THEN the API SHALL respond `400` naming the missing confirmation
- AND the service SHALL keep HyperShell SSO

#### Scenario: OSG-SVCX-14.02 -- Grant does not carry to a replacement

- GIVEN a service with application-managed authentication
- WHEN the user deletes it and exposes a service with the same name again
- THEN the new installation SHALL use HyperShell SSO
- AND a request with an application `Authorization` header to the new installation SHALL NOT reach the workload without HyperShell sign-in

#### Scenario: OSG-SVCX-14.03 -- Switching to application-managed authentication ends HyperShell SSO streams

- GIVEN a service with HyperShell SSO and an open WebSocket from a signed-in user
- WHEN an owner switches the service to application-managed authentication and the controller applies the change
- THEN the open WebSocket SHALL end within the OSG-SVCX-05 bound
- AND a new WebSocket with an application `Authorization` header SHALL reach the workload with that header and without identity headers

#### Scenario: OSG-SVCX-14.04 -- Restoring HyperShell SSO ends application-managed streams

- GIVEN a service with application-managed authentication and an open WebSocket that was opened with an application `Authorization` header
- WHEN an owner restores HyperShell SSO and the controller applies the change
- THEN the open WebSocket SHALL end within the OSG-SVCX-05 bound
- AND a new request with the same application `Authorization` header and no platform credential SHALL be denied and SHALL NOT reach the workload

#### Scenario: OSG-SVCX-14.05 -- Revocation ends an application-managed stream

- GIVEN a service with application-managed authentication and an open WebSocket
- WHEN the grant is revoked because exposure is disabled or the service is replaced
- THEN the open WebSocket SHALL end within the OSG-SVCX-05 bound
- AND new requests SHALL follow the rules of the new state

#### Scenario: OSG-SVCX-14.06 -- A switch changes HyperShell policy only

Source: issue #1527, owner decision of 17 December 2026 (Bearer requires two independent opt-ins).

- GIVEN a service in either mode with open streams
- WHEN an owner switches the mode and the controller applies the change
- THEN the open streams SHALL end within the OSG-SVCX-05 bound
- AND the OpenShell gateway, the supervisor and the sandbox SHALL NOT restart
- AND the OpenShell service declaration and its declaration revision SHALL stay unchanged

#### Scenario: OSG-SVCX-14.07 -- Exposing the service again needs a new confirmation

Source: issue #1527, owner decision of 17 December 2026 (Bearer requires two independent opt-ins).

- GIVEN a service with application-managed authentication
- WHEN the service owner exposes the same service again with a different OpenShell authorization mode, and OpenShell reports a new declaration revision
- THEN the earlier public grant SHALL no longer apply and the service SHALL use HyperShell SSO
- AND a policy change to `public` with the earlier version SHALL receive `409`
- AND application-managed authentication SHALL apply again only after a confirmed change for the new version

### Requirement: OSG-SVCX-15 -- Encryption

Every required encrypted hop SHALL use TLS 1.3 with a post-quantum hybrid key
exchange and SHALL verify the peer identity. The hops are: client to application
ingress; any ingress re-encryption; ingress to supervisor application listener;
controller to OpenShell discovery; controller to API server; OAuth2 Proxy to
Keycloak; and Keycloak to the Red Hat SSO broker. The deployment documentation
SHALL list each hop with its negotiated group and certificate signature
algorithm reported separately, and SHALL list each plaintext boundary, including
the final hop from the supervisor to the workload port inside the sandbox pod.
An unsupported required hop blocks rollout except as specified below.

For hyp0, hyp0-spoke0, hyp0-spoke1 and hyp0-spoke2 only, the
[approved shared broker exception](https://github.com/openshift-online/hypershell/issues/1435#issuecomment-7786618127)
permits classical X25519 on the existing Keycloak connections to
login.infra.hypershell.app and from that broker to auth.redhat.com.
Both connections SHALL still use TLS 1.3 and verify the peer. The deployment
record SHALL identify the existing HTTP boundary from the shared edge router
to the broker and SHALL disclose that sign-in lacks end-to-end hybrid protection.
The exception SHALL NOT extend to OAuth2 Proxy connections to hyp0 Keycloak
or any other hop. All OSG-SVCX-12 identity checks remain required.

The application Gateway SHALL reject a client that offers only classical key
exchange, and SHALL require hybrid key exchange on its supervisor connections
(OSG-SVCX-22). Go code SHALL follow SEC-STD-05: TLS 1.3 minimum, curve and cipher
lists unset, and verification through `internal/hybridtls.Verify` with normal
certificate verification.

The public application certificate SHALL be one wildcard certificate per
cluster for the application domain, with automated DNS, issuance, renewal and
reload. Its private key SHALL stay at the trusted edge. Each gateway SHALL have
distinct private application certificates and a distinct trust root for the
ingress-to-supervisor hop. The application Gateway SHALL NOT accept a
supervisor certificate for another gateway because it matches a wildcard
(OSG-SVCX-23).

#### Scenario: OSG-SVCX-15.01 -- Classical-only client is rejected

- GIVEN a client that offers only X25519
- WHEN it connects to a service host
- THEN the TLS handshake SHALL fail

#### Scenario: OSG-SVCX-15.02 -- Wrong root or hostname at the supervisor hop

- GIVEN a supervisor that presents a certificate from another gateway's root, or with a wrong SAN
- WHEN ingress connects to it
- THEN ingress SHALL fail the connection before forwarding any application data

#### Scenario: OSG-SVCX-15.03 -- The spoke cannot negotiate hybrid TLS with the hub

- GIVEN the hub API offers plaintext, classical-only TLS or an untrusted certificate
- WHEN a controller connects for service inventory and policy synchronization
- THEN it SHALL reject the connection before sending credentials or inventory
- AND it SHALL NOT fall back to the ordinary controller watch connection
- AND existing routes SHALL expire when their policy lease expires

### Requirement: OSG-SVCX-21 -- Application Ingress Configuration and Gates

The controller SHALL read the application ingress settings for its cluster from
the service-exposure configuration document named by the controller's
`HYPERSHELL_APPS_CONFIG` setting:

| Key | Required | Default | Meaning |
|---|---|---|---|
| `Domain` | Yes, to enable application ingress | none | The application domain. Service hosts are single labels under it. |
| `GatewayName` | Yes, to enable application ingress | none | The name of the application Gateway (OSG-ROUT-18). |
| `GatewayNamespace` | No | `openshift-ingress` | The namespace of the application Gateway and of its TLS enforcement configuration. |
| `ListenerName` | No | `https` | The `sectionName` of the application Gateway listener for service routes. |
| `TLSEnforcementApproval` | Yes, to enable application ingress | none | A non-empty reference to Red Hat's documented support for the custom Envoy configuration of OSG-SVCX-22, or to the approved support exception. |

Application ingress is **not configured** on a cluster when the document is
absent or when `Domain` or `GatewayName` is empty. A document that cannot be
parsed, or a value that is not valid, SHALL be reported as a configuration error
in the controller's logs and metrics. In both cases the controller SHALL create
no application resources.

The controller SHALL serve application traffic on a cluster only while all these
gates are met, and SHALL check them again before each change and on each
resync:

1. Application ingress is configured, and `TLSEnforcementApproval` is not empty.
2. The application Gateway exists, uses the `openshift-default` GatewayClass, and
   reports `Accepted` and `Programmed`.
3. Its listener `ListenerName` uses HTTPS on port 443 with TLS mode `Terminate`
   and hostname `*.<Domain>`. It admits routes only from namespaces that the
   controller manages, and it does not admit routes from all namespaces.
4. The listener's certificate is valid for `*.<Domain>` and has not expired.

When a gate is not met, each managed gateway on the cluster with exposure wanted
SHALL report `service_exposure_state` `unavailable` with a reason that names
application ingress and the unmet gate. The controller SHALL serve no
application route on the cluster, SHALL apply no exposure configuration to a
gateway, and SHALL retry with backoff. Discovery MAY continue on a gateway that
already has the exposure configuration, so that its inventory stays current. The controller SHALL NOT create, change or delete a
Gateway or the default IngressController to meet a gate.

The gates govern only the application Gateway. A gate that becomes met or unmet,
and an outage of application ingress, SHALL NOT change any gateway's
gateway-service-routing value (OSG-ROUT-13). In particular, meeting every gate
does not authorize the cutover of a gateway that still has gateway-mediated
routing from before this feature (`sandbox-service-exposure.transitional.spec.md`,
OSG-SVXT-01 and OSG-SVXT-02).

#### Scenario: OSG-SVCX-21.01 -- Application ingress not configured

- GIVEN a cluster whose service-exposure configuration has no `Domain`
- WHEN a managed gateway on that cluster has exposure enabled
- THEN `service_exposure_state` SHALL be `unavailable` with a reason that names the application ingress configuration
- AND the controller SHALL create no `HTTPRoute`, backend, TLS enforcement or authorization resource

#### Scenario: OSG-SVCX-21.02 -- No support approval for the custom Envoy configuration

- GIVEN a cluster with `Domain` and `GatewayName` set and an empty `TLSEnforcementApproval`
- WHEN the controller evaluates exposure for a compatible managed gateway
- THEN `service_exposure_state` SHALL be `unavailable` with a reason that names the TLS enforcement approval
- AND the controller SHALL create no TLS enforcement configuration and serve no application route

#### Scenario: OSG-SVCX-21.03 -- Listener admits routes from every namespace

- GIVEN an application Gateway whose service listener admits `HTTPRoute`s from all namespaces
- WHEN the controller checks the gates
- THEN no application route SHALL be served on the cluster
- AND the reason SHALL name the listener's route admission

#### Scenario: OSG-SVCX-21.04 -- Expired wildcard certificate

- GIVEN an enabled cluster whose application wildcard certificate has expired
- WHEN the controller checks the gates
- THEN each managed gateway with exposure wanted SHALL report `unavailable` with a reason that names the certificate
- AND the controller SHALL report the certificate condition through the metrics of OSG-SVCX-19

### Requirement: OSG-SVCX-22 -- Scoped Hybrid TLS Enforcement at the Application Gateway

The application Gateway SHALL require TLS 1.3 and the `X25519MLKEM768` key
exchange group on both of its connections for application traffic:

- the client connection, on the port 443 filter chain for the exact wildcard SNI
  `*.<Domain>`;
- each supervisor connection, on the upstream for each service backend, selected
  by the exact backend Service FQDN and port.

`BackendTLSPolicy` does not set the TLS version or the key exchange, so the
controller SHALL reconcile an `EnvoyFilter` for this enforcement. The
`EnvoyFilter` SHALL be in `GatewayNamespace`, SHALL be pinned to the OpenShift
Gateway control plane revision (`istio.io/rev=openshift-gateway`), and SHALL
select only the Envoy workload of the application Gateway by its
`gateway.networking.k8s.io/gateway-name` label. It SHALL merge TLS parameters
into the generated configuration. It SHALL keep the CA and subjectAltName
validation of OSG-SVCX-23. It SHALL NOT change any other Gateway, listener,
filter chain or upstream. The controller SHALL NOT change the operator-owned
mesh configuration.

Before it serves a route, the controller SHALL confirm that the Envoy
configuration generated for the application Gateway contains the enforcement
for the client filter chain and for the upstream of that route. Enforcement on
the client connection alone SHALL NOT be enough to serve a route.

#### Scenario: OSG-SVCX-22.01 -- Hybrid key exchange on both connections

- GIVEN a served service on the application Gateway
- WHEN a client that offers `X25519MLKEM768` and `X25519` requests it
- THEN the client connection SHALL negotiate TLS 1.3 with `X25519MLKEM768`
- AND the connection from the application Gateway to the supervisor SHALL negotiate TLS 1.3 with `X25519MLKEM768`

#### Scenario: OSG-SVCX-22.02 -- Classical-only and TLS 1.2 clients are rejected

- GIVEN the application Gateway
- WHEN a client offers only classical key exchange, or offers only TLS 1.2
- THEN the handshake SHALL fail
- AND no request SHALL be forwarded to a supervisor

#### Scenario: OSG-SVCX-22.03 -- Classical-only supervisor connection fails

- GIVEN a service backend that accepts only classical key exchange
- WHEN a client requests the service
- THEN the connection from the application Gateway to the supervisor SHALL fail
- AND the client SHALL receive an error response, and no application data SHALL be sent to the backend

#### Scenario: OSG-SVCX-22.04 -- Other listeners and backends are unchanged

- GIVEN the shared OpenShell Gateway and the other backends on the cluster
- WHEN the controller applies the TLS enforcement for the application Gateway
- THEN a client of a shared OpenShell Gateway listener SHALL negotiate the same TLS version and key exchange as before
- AND the generated Envoy configuration of every other Gateway SHALL be unchanged
- AND the operator-owned mesh configuration SHALL be unchanged

#### Scenario: OSG-SVCX-22.05 -- Client-side enforcement alone does not serve a route

- GIVEN the enforcement is confirmed for the client filter chain but missing for the upstream of one service
- WHEN the controller reconciles that service
- THEN the controller SHALL NOT serve the service
- AND the service status SHALL name the missing upstream TLS enforcement

### Requirement: OSG-SVCX-23 -- Backend TLS Verification

For each service backend the controller SHALL reconcile a `BackendTLSPolicy`
that targets the backend Service and sets:

- as the only trust anchor, the CA of the owning gateway's application trust
  root (OSG-SVCX-15), never a root of another gateway or a system trust store;
- the expected supervisor hostname, which the application Gateway sends as SNI;
- explicit `subjectAltNames` entries of type hostname that match the expected
  supervisor hostname.

SNI alone SHALL NOT count as hostname verification. The controller SHALL write
the CA material before the policy and SHALL NOT write the policy after a failed
CA write (as in OSG-ROUT-15). It SHALL attach the route only after the
OpenShift Gateway controller reports the policy as accepted for the application
Gateway. The application Gateway SHALL verify the certificate that the
supervisor actually presents.

#### Scenario: OSG-SVCX-23.01 -- Wrong hostname with SNI alone is rejected

- GIVEN a supervisor that presents a certificate from the correct gateway root for a different hostname
- WHEN the application Gateway connects to it with the expected SNI
- THEN the connection SHALL fail before any application data is sent
- AND the client SHALL receive an error response

#### Scenario: OSG-SVCX-23.02 -- Policy not accepted

- GIVEN a service whose `BackendTLSPolicy` the OpenShift Gateway controller does not accept
- WHEN the controller reconciles the service
- THEN the controller SHALL NOT attach the route
- AND the service status SHALL name backend TLS verification

### Requirement: OSG-SVCX-24 -- Authorization at the Application Gateway

The application Gateway SHALL make the access decision for every request to a
service host before it forwards the request to a supervisor:

- For a service with HyperShell SSO, the application Gateway SHALL check each
  request with the owning gateway's OAuth2 Proxy (OSG-SVCX-11) as an external
  authorization service. It SHALL forward the request only when the proxy confirms a valid
  session for that host. A request without a valid session SHALL receive the
  proxy's sign-in response. The OAuth2 Proxy SHALL serve the sign-in and callback
  paths of the host.
- For a service with application-managed authentication, the application
  Gateway SHALL forward the request only while the public grant (OSG-SVCX-14)
  is current. It SHALL NOT send the request or its credentials to the OAuth2
  Proxy.
- In both modes, the request checks of OSG-SVCX-13 SHALL pass before the
  request is forwarded.
- The identity headers of OSG-SVCX-13 SHALL come only from the authorization
  result.

The controller SHALL implement this only with resources that the OpenShift
Gateway controller accepts. It SHALL confirm that each resource is accepted and
present in the generated Envoy configuration before it serves the route. The
controller SHALL NOT assume that Istio `AuthorizationPolicy` is enabled, and
SHALL NOT depend on a resource whose enforcement it has not confirmed. When the
OAuth2 Proxy cannot be reached or does not answer in time, the application
Gateway SHALL deny the request. The application Gateway SHALL deny requests to a
host while its authorization, identity, route or TLS controls are missing or
stale.

#### Scenario: OSG-SVCX-24.01 -- Unauthenticated request does not reach the supervisor

- GIVEN a protected service
- WHEN a request without a session arrives
- THEN the client SHALL receive the sign-in response
- AND the supervisor SHALL receive no request

#### Scenario: OSG-SVCX-24.02 -- Authorization resource not accepted

- GIVEN a protected service whose authorization resource the OpenShift Gateway controller does not accept or does not program
- WHEN a request arrives for its host
- THEN the request SHALL be denied
- AND the service status SHALL name the authorization control

#### Scenario: OSG-SVCX-24.03 -- OAuth2 Proxy unavailable

- GIVEN a protected service whose OAuth2 Proxy is not reachable
- WHEN a request with a previously valid session cookie arrives
- THEN the application Gateway SHALL deny the request
- AND SHALL NOT forward it to the supervisor

#### Scenario: OSG-SVCX-24.04 -- No dependency on an unconfirmed AuthorizationPolicy

- GIVEN a cluster where Istio `AuthorizationPolicy` is not enforced for the application Gateway
- WHEN a request without a session arrives for a protected service
- THEN the request SHALL still receive the sign-in response and SHALL NOT reach the supervisor

### Requirement: OSG-SVCX-25 -- Fail Closed on Loss of an Ingress Control

The application Gateway SHALL forward a request for a service host only while
every ingress control for that host is present, accepted, confirmed in the
generated Envoy configuration and current under OSG-SVCX-28.04 and OSG-SVCX-28.05. When a control is missing, rejected,
stale or not confirmed, no request for the affected hosts SHALL reach a
supervisor. This SHALL hold when:

- the TLS enforcement, authorization, request sanitization or response cookie
  filter configuration is deleted, changed or rejected;
- the OpenShift Gateway controller rejects or does not program a resource;
- the HyperShell controller is not running;
- the OpenShift operator reconciles, restarts or replaces the Envoy deployment
  of the application Gateway;
- a certificate or trust root is rotated or expires;
- a service or gateway is withdrawn or deleted.

Detection, alerts and later repair alone SHALL NOT satisfy this requirement. No
request SHALL be forwarded with fewer controls while the controller detects and
repairs the loss.

The controller SHALL order changes so that no request is served with a missing
control. For a new service, it SHALL create and confirm the NetworkPolicy, the
trust material, the `BackendTLSPolicy`, the TLS enforcement, the
authorization, the request sanitization and the response cookie filter before
it attaches the route. On withdrawal or teardown, it SHALL
detach the route before it removes any control. During a rotation, every
control SHALL stay valid.

The controller SHALL watch the controls and restore a removed or changed
control. It SHALL report a gateway condition and a metric (OSG-SVCX-19). When a
cluster-level control is missing, each affected gateway SHALL report
`unavailable` with a reason that names application ingress. When a control for
one service is missing, the controller SHALL withhold that service only and
report the missing control in its status.

#### Scenario: OSG-SVCX-25.01 -- TLS enforcement configuration deleted

- GIVEN served services on the application Gateway
- WHEN the TLS enforcement configuration is deleted from the cluster
- THEN no request SHALL reach a supervisor over a client or supervisor connection without TLS 1.3 and `X25519MLKEM768`
- AND the controller SHALL restore the configuration and report a condition
- AND the services SHALL be served again only after the controller confirms the enforcement

#### Scenario: OSG-SVCX-25.02 -- Rejected configuration

- GIVEN an enabled gateway with exposed services
- WHEN the OpenShift Gateway controller rejects the TLS enforcement or authorization configuration
- THEN requests for the affected hosts SHALL NOT reach a supervisor
- AND each affected gateway SHALL report `unavailable` with a reason that names application ingress

#### Scenario: OSG-SVCX-25.03 -- Operator reconciliation while the controller is stopped

- GIVEN served services and a stopped HyperShell controller
- WHEN the OpenShift operator restarts or replaces the Envoy deployment of the application Gateway
- THEN the restarted Envoy SHALL serve the hosts only with every control in effect, or deny them
- AND requests SHALL be denied once the authoritative state is older than the route lease (OSG-SVCX-05)

#### Scenario: OSG-SVCX-25.04 -- Controls before the route

- GIVEN a newly discovered service
- WHEN the controller provisions it
- THEN the controller SHALL attach the `HTTPRoute` only after the NetworkPolicy, trust material, `BackendTLSPolicy`, TLS enforcement, authorization, request sanitization and response cookie filter are confirmed
- AND a request that arrives earlier SHALL NOT reach the workload

#### Scenario: OSG-SVCX-25.05 -- Route before the controls on withdrawal

- GIVEN a served service
- WHEN it is withdrawn
- THEN the controller SHALL detach the `HTTPRoute` before it removes any control for the service

#### Scenario: OSG-SVCX-25.06 -- Authorization filter removed with the route still attached

- GIVEN a service route and an independent deny-by-default rule on the application Gateway
- WHEN a request arrives without an affirmative decision from the authorization service, including when the authorization filter is absent
- THEN the application Gateway SHALL deny the request before forwarding it to any backend
- AND a client header SHALL NOT satisfy the rule, including for public services and sign-in paths
- AND the controller SHALL verify the order and scope of both checks in each replica's active configuration before reporting the service as served

#### Scenario: OSG-SVCX-25.07 -- Two controllers share an application Gateway

- GIVEN two controllers with separate listeners on one application Gateway
- WHEN one controller reconciles or withdraws its services
- THEN it SHALL preserve the other controller's routes, authorization service, trust material and TLS enforcement
- AND a decision for one listener SHALL NOT authorize a request on the other listener

### Requirement: OSG-SVCX-26 -- Supervisor Listener Certificate Renewal

Source: [issue #1435 comment of 16 Dec 2026](https://github.com/openshift-online/hypershell/issues/1435#issuecomment-7755110547).
An OpenShell supervisor (v0.1.11-rhaiv.1) keeps the listener certificate it
loaded at start. It does not reload the certificate when the mounted Secret
changes, so a renewed Secret alone does not change what the supervisor serves.

The controller SHALL check the certificate that each supervisor process serves
on its application listener, independently of the Secret. For each check it
SHALL complete a TLS 1.3 handshake with the supervisor, with these rules:

- the SNI SHALL be a host that the supervisor serves;
- the only trust anchor SHALL be the owning gateway's application trust root
  (OSG-SVCX-15);
- the hostname SHALL be verified;
- the key exchange SHALL be hybrid post-quantum (SEC-STD-05);
- the controller SHALL send no application data;
- the check SHALL NOT widen the supervisor's NetworkPolicy (OSG-SVCX-09).

The controller SHALL compare the served leaf with the current leaf of the
listener Secret, and SHALL classify each supervisor as follows:

- `current`: the served leaf is the current leaf and stays valid for more than
  24 hours.
- `renewed`: the served leaf verifies, differs from the current leaf and stays
  valid for more than 24 hours.
- `unverified`: the handshake rejects the certificate or the key exchange, the
  served leaf is not yet valid, or it expires within 24 hours.
- `unknown`: the check has not run or could not complete.

When a check cannot complete for a supervisor pod that an earlier check
verified, the controller SHALL verify that earlier served chain again against
the current application trust root and the current listener leaf, and SHALL
classify the supervisor from that result. If a transient error prevents reading
the trust root, the controller SHALL keep the earlier classification only while
the earlier leaf stays valid for more than 24 hours. If the listener Secret,
its current leaf or its trust root is missing, or the pod was replaced, the
controller SHALL drop the earlier chain. A pod with no verified chain SHALL
be `unknown` while its checks fail.

A failed check SHALL NOT keep a supervisor served for long. An earlier chain
SHALL classify a supervisor for at most 15 minutes after its last completed
handshake. A supervisor whose checks have failed at the pod for 15 minutes
(for example a TLS alert, a refused listener port or a closed connection)
SHALL be `unverified`, both when an earlier chain exists and when none does.
A check that fails on the controller side (a denied or failed pod stream, or a
trust root that cannot be read) says nothing about the supervisor, and a
restart would not help. After 15 minutes such a supervisor SHALL be `unknown`
with no restart action. Its hosts stay withheld. A completed handshake SHALL
end either state. This does not apply to a replaced pod or to a missing
listener Secret, current leaf or trust root, where a restart would not help. Source: the code review of #1449 (an unreachable listener kept a cached
`current` result indefinitely, and an `unknown` supervisor had no restart
action).

The controller SHALL serve a host only while its supervisor is `current` or
`renewed`. It SHALL withhold every other host with the
`supervisor_listener_certificate_unverified` reason (OSG-SVCX-25). It SHALL
check again at least every 5 minutes, and retry a check that failed or could
not complete within one minute. A replaced supervisor pod SHALL be checked
before its hosts are served.

The listener certificate SHALL be valid for 90 days and SHALL be renewed 30
days before it expires. This lets old and new leaves verify against the same
trust root during renewal.

Emergency revocation SHALL rotate the gateway's application trust root and
SHALL then reissue the listener certificate, so that the `ca.crt` of the
listener Secret holds only the new root. The operator SHALL confirm that
`ca.crt` no longer holds the old root before treating the revocation as
complete. The issuer of the listener certificate also issues other gateway
certificates, so rotating its root SHALL be planned as a gateway-wide change. A
supervisor that serves a leaf from the old root then fails verification and its
hosts are withheld until it restarts.

The controller SHALL NOT restart a workload automatically. It SHALL report a
supervisor that is `renewed` or `unverified` in `missing_listeners`
(OSG-SVCX-17), with the reason `listener_certificate_renewed` or
`listener_certificate_unverified`. The restart rules of OSG-SVCX-17 SHALL
apply unchanged, including the same-image proof and the `unsupported` reason
when equality cannot be proven. The console SHALL show the affected owner or
admin an explicit same-image restart with its downtime information. A restart
for a renewed certificate SHALL succeed when a new ready supervisor for the
same sandbox ID with the application listener replaces the original pod.

#### Scenario: OSG-SVCX-26.01 -- Served certificate checked independently of the Secret

- GIVEN a supervisor that serves its original leaf after the listener Secret was renewed
- WHEN the controller checks the supervisor
- THEN it SHALL classify the supervisor as `renewed` from the served leaf, not from the Secret
- AND a served leaf from another trust root, for another hostname, or negotiated without a hybrid key exchange SHALL be classified as `unverified`

#### Scenario: OSG-SVCX-26.02 -- Hosts withheld until the served certificate verifies

- GIVEN a supervisor whose served certificate has not been checked, fails verification, or expires within 24 hours
- WHEN the controller reconciles its hosts
- THEN the controller SHALL withhold the hosts with the `supervisor_listener_certificate_unverified` reason
- AND no request for those hosts SHALL reach the supervisor

#### Scenario: OSG-SVCX-26.03 -- Explicit restart before expiry

- GIVEN a supervisor classified as `renewed` whose image is proven identical to the configured supervisor image
- WHEN the console shows the gateway's services to an owner or admin
- THEN it SHALL list the sandbox with the `listener_certificate_renewed` reason and offer a same-image restart with downtime information
- AND the controller SHALL NOT restart the sandbox until the owner or admin confirms it

#### Scenario: OSG-SVCX-26.04 -- Overlapping validity during renewal

- GIVEN the listener certificate
- WHEN cert-manager renews it
- THEN the renewal SHALL happen 30 days before the old leaf expires
- AND the old and new leaves SHALL both verify against the gateway's application trust root until the old leaf expires

#### Scenario: OSG-SVCX-26.05 -- Emergency revocation

- GIVEN a gateway whose application trust root is rotated because a listener key may be compromised
- AND the listener certificate is reissued so that its `ca.crt` holds only the new root
- WHEN a supervisor still serves a leaf from the old root
- THEN the application Gateway SHALL reject that leaf once its backend trust holds only the new root (OSG-SVCX-23)
- AND the controller SHALL classify the supervisor as `unverified` at its next check and withhold its hosts, also when the check cannot reach the supervisor
- AND the hosts SHALL be served again only after a restart loads a leaf from the new root

#### Scenario: OSG-SVCX-26.06 -- Lasting check failures

- GIVEN a supervisor whose handshake keeps failing at the pod, for example with a TLS alert or a refused listener port
- WHEN 15 minutes have passed since its last completed handshake, or since its first failed check when it never completed one
- THEN the controller SHALL classify it as `unverified` and withhold its hosts, also when an earlier chain still verifies
- AND the console SHALL list it with the `listener_certificate_unverified` reason and offer the same-image restart of OSG-SVCX-17
- AND when the checks instead fail on the controller side, for example with a denied pod stream, the controller SHALL classify it as `unknown`, withhold its hosts and offer no restart
- AND a later completed handshake SHALL classify it again from the served leaf

### Requirement: OSG-SVCX-27 -- Namespace-Scoped Controller Permissions

Source: the code review of #1449 and the owner's direction on
[issue #1435](https://github.com/openshift-online/hypershell/issues/1435)
(16 Dec 2026): "Do not give controllers unrestricted cluster-wide
port-forward, bind or escalate. Verify replacement, removal, disallowed pods
and other instances."

The exposure controller SHALL NOT hold a cluster-wide grant to write
EndpointSlices, to create `endpointslices/restricted`, or to open pod streams
(`pods/portforward`). It MAY keep cluster-wide read access to EndpointSlices,
so that durable cleanup (OSG-SVCX-18) finds the objects of deleted gateways.

In verifier enforcement mode the controller SHALL stop using pod streams and
remove temporary probe grants. After qualification, the retirement stage
SHALL retain only the EndpointSlice role and its ownership requirements below.
The following pod stream provisions apply only to the legacy and shadow
stages of OSG-SVCX-31.

During migration the deployment SHALL provide two ClusterRoles that no ClusterRoleBinding
references:

- `hypershell-services-endpoints`: EndpointSlice writes and
  `endpointslices/restricted` create (OSG-SVCX-09);
- `hypershell-services-supervisor-probe`: `pods/portforward` create, for the
  served-certificate check (OSG-SVCX-26).

The controller SHALL hold `bind` on these two role names only, and SHALL NOT
hold `escalate`. It SHALL bind each role itself, with one RoleBinding per
namespace whose only subject is its own ServiceAccount:

- the EndpointSlice role in a gateway namespace (`openshell-<id>`), before the
  first EndpointSlice write or delete there, and removed once that namespace
  holds no EndpointSlice the controller owns and no service of the gateway
  waits for its served-certificate check. Admission checks this parent
  permission when the controller binds the probe role, so the controller
  SHALL keep the binding, and SHALL NOT delete and create it again on each
  pass, while a check is pending or keeps failing;
- the probe role separately in each managed workspace namespace
  (`openshell-<id>-<workspace>`), before its first check, only while that
  workspace has a service to check, and removed otherwise.

A failed grant SHALL withhold the affected hosts, with no EndpointSlice
written and no check run. The controller MAY skip applying a grant that it
applied within the last minute. A write or check that then fails because the
binding was removed SHALL withhold the hosts until the next apply. A failed
list SHALL keep the grant, so that a later
pass can still delete what remains. A RoleBinding that the controller does
not own, including one of another controller instance, SHALL be neither
adopted nor deleted. Durable cleanup SHALL restore the EndpointSlice grant of
a deleted gateway before it deletes that gateway's EndpointSlices, and SHALL
remove the grants last.

A ValidatingAdmissionPolicy SHALL reject, with failure policy `Fail`, any
create or update of a binding of either role that is a ClusterRoleBinding, is
in a namespace other than the one above for that role, or names any subject
other than the one requesting ServiceAccount.

The Envoy admin read of the application Gateway (OSG-SVCX-24) SHALL use a
`pods/portforward` grant in the application Gateway namespace only.

A pod stream reaches any pod in the bound workspace namespace. The controller
SHALL therefore probe only a pod that is the gateway's identified supervisor
(OSG-SVCX-17) and whose UID matches the routed pod, and SHALL drop the result
of a replaced or removed pod.

Residual scope: while a grant is bound, Kubernetes lets the controller create
a Role with the same rules in that namespace, because it then holds them. Such
a Role would outlive the grant. The base controller role can already create
pods in any namespace, so this adds little. The deployment SHALL document this
residual and the namespace-wide reach of the pod stream.

#### Scenario: OSG-SVCX-27.01 -- Grant before the first write or check

- GIVEN a managed gateway that starts to serve a service
- WHEN the controller reconciles it
- THEN the EndpointSlice RoleBinding SHALL exist in the gateway namespace before the first EndpointSlice write, and the probe RoleBinding in the workspace namespace before the first check
- AND when either grant fails, the controller SHALL write no EndpointSlice or run no check, and SHALL withhold the hosts

#### Scenario: OSG-SVCX-27.02 -- Grants removed after withdrawal

- GIVEN a gateway whose last service is withdrawn, or which stops serving application routes, or which is deleted
- WHEN the controller reconciles it
- THEN it SHALL remove the probe RoleBinding and every listener result of the gateway
- AND it SHALL remove the EndpointSlice RoleBinding only after the last owned EndpointSlice is deleted

#### Scenario: OSG-SVCX-27.03 -- No cluster-wide grant

- GIVEN the services deployment component
- WHEN its RBAC is rendered
- THEN no ClusterRoleBinding or static RoleBinding SHALL reference either grant role
- AND the controller's cluster-wide rules SHALL contain no EndpointSlice write, no `endpointslices/restricted`, no `pods/portforward`, no `escalate`, and `bind` only on the two role names
- AND the controller SHALL refuse to build a grant for any namespace other than the gateway and workspace namespaces of a managed gateway

#### Scenario: OSG-SVCX-27.04 -- Another instance's binding is untouched

- GIVEN a RoleBinding with the grant name that another controller instance owns
- WHEN this controller ensures or removes its grant
- THEN it SHALL neither adopt nor delete that binding

#### Scenario: OSG-SVCX-27.05 -- Admission rejects other bindings

- GIVEN the admission policy of the services component
- WHEN any requester creates a ClusterRoleBinding to a grant role, a RoleBinding in another namespace, or a RoleBinding for another subject
- THEN admission SHALL reject it

#### Scenario: OSG-SVCX-27.06 -- Probe reaches only the gateway's supervisor

- GIVEN a gateway with a bound probe role
- WHEN its supervisor is replaced, removed, or a route names a pod that is not its supervisor or a pod of another gateway
- THEN the controller SHALL check the replacement afresh and drop the old result
- AND it SHALL NOT open a stream to the removed pod, the disallowed pod or the other gateway's pod, and SHALL withhold their hosts

#### Scenario: OSG-SVCX-27.07 -- A failing check keeps the EndpointSlice grant

Source: the code review of #1449 at `1840fb6d` (the EndpointSlice RoleBinding
was deleted and created again every 3 seconds while a candidate failed its
listener check).

- GIVEN a gateway that serves application routes, with one service whose supervisor fails its served-certificate check
- WHEN the controller reconciles the gateway's routes on several consecutive passes
- THEN the EndpointSlice and probe RoleBindings SHALL stay bound
- AND the controller SHALL NOT delete either RoleBinding
- AND the host SHALL stay withheld

### Requirement: OSG-SVCX-16 -- Management API

The API SHALL expose these endpoints under `/api/hypershell/v1`. All require an
explicit `gateway:owner` or `gateway:admin` binding on the target gateway
(SEC-RBAC-40):

| Method and path | Purpose |
|---|---|
| `GET /services` | Paginated services across the caller's authorized gateways. |
| `GET /gateways/{id}/services` | Exposure state and paginated services for one gateway, plus the sandboxes that need a restart (OSG-SVCX-17). |
| `GET /gateways/{id}/services/{service_id}` | One service. |
| `PATCH /gateways/{id}/services/{service_id}` | Change the access policy (`authenticated` for HyperShell SSO or `public` for application-managed authentication, OSG-SVCX-14) with the reviewed `version`; `public` requires `confirm: true`. Returns `202` with the desired policy and whether it is applied. |
| `PATCH /gateways/{id}` with `service_discovery_enabled` | Change the exposure setting. |
| `POST /gateways/{id}/services/restart` | Request a sandbox restart (OSG-SVCX-17). |

Each service representation SHALL carry the desired access policy in `access`
and the boolean `applied`. `applied` SHALL be `true` exactly when the access
that the controller last reported for the installation equals the desired
policy. The mode in effect is therefore the desired mode when `applied` is
`true`, and the other mode when `applied` is `false`. A new installation, which
the controller reports with HyperShell SSO, has `access` `authenticated` and
`applied` `true`.

While a gateway still has gateway-mediated routing from before this feature, the
API also returns a cutover review in `GET /gateways/{id}/services` and accepts
`POST /gateways/{id}/services/cutover`, with the same authorization
(`sandbox-service-exposure.transitional.spec.md`, OSG-SVXT-02).

The service collections SHALL follow STD-API-02: `page`, `size` (1 to 100,
default 20), `orderBy`, and `search` in the collection search language
(comparisons joined by `and`/`or` with `=`, `!=`, `like`, `ilike`, `in` and
`not in`). The searchable fields SHALL be `name` (service name), `sandbox`,
`workspace`, `host` and `gateway` (gateway name). The sortable fields SHALL be
`name`, `sandbox`, `access`, `host` and `gateway`. The default order SHALL be
`gateway asc, name asc`, and every order SHALL append the gateway ID and the
service identifier as the final tiebreak, compared byte-wise. `GET /services`
SHALL also accept a `gateway` filter by gateway name or ID of at most 256
characters. A request with an invalid `page`, `size`, `orderBy`, `search` or
`gateway` value SHALL be rejected with `400` naming the parameter. The API SHALL
compute search, order, pagination and `total` in the data store, not by loading
every service of the scope into memory (STD-API-03). The API SHALL apply
authorization before search, counts and pagination, and SHALL NOT return rows,
counts or internal operation IDs for gateways the caller cannot manage. Request
URLs SHALL stay under 2 KiB; the console SHALL shorten a free-text search term
rather than exceed it.

The Gateway list and Gateway representation SHALL carry the read-only
`can_manage_services` capability and the server-computed
`exposed_service_count` (STD-API-03): the number of unexpired public and
protected services from a fresh inventory, including several services on one
sandbox. It SHALL be `0` for a fresh empty inventory or a gateway whose exposure
is `disabled`, and SHALL be omitted when the inventory is unknown, stale,
disconnected while enabled, unsupported, ineligible, or the caller cannot
manage services on the gateway. The API SHALL compute the counts for one
authorized list page in one batch. The count SHALL agree with the gateway's
service collection, access policy and route expiry.

The gateway list, `GET /gateways`, SHALL accept the `orderBy` terms
`exposed_service_count asc` and `exposed_service_count desc`. For such a
request the API SHALL order the complete gateway collection that the caller's
visibility, `search` and `mine` filter select, numerically by the count that
the representation carries for that caller. It SHALL apply the order before
pagination, so `total` and every page belong to one ordered result. A gateway
whose count is omitted for the caller, for any of the reasons above, SHALL come
after every gateway with a count, in both directions. The order therefore
treats a count hidden by authorization exactly like an unknown count and
reveals nothing about it (SEC-RBAC-40, and the omitted-field order of
STD-API-02). Gateways with equal counts, and the gateways without a count,
SHALL be ordered by gateway ID ascending, in both directions, the stable
gateway order of WEB-API-01. The API SHALL compute the order in the data store,
in the list query and with the same conditions as the count. It SHALL NOT load
the services of every gateway into memory or run a query for each gateway
(STD-API-03). The order and the counts on the returned page SHALL come from one
evaluation at request time, so each page is in the order of the counts it
shows. The API SHALL reject an `exposed_service_count` term with any other
direction with `400` naming `orderBy`. Sorting SHALL NOT change which counts a
caller receives or what a count means.

Every rejected change SHALL carry a stable reason code and a message that says
why it was blocked and how to recover. The console and CLI SHALL show both.

The OpenAPI document, the generated clients, the gRPC contract, `hsctl` and the
console SHALL change together.

#### Scenario: OSG-SVCX-16.01 -- Paged, authorized collection

- GIVEN a caller who manages two gateways with 150 services in total and views a third
- WHEN the caller requests `GET /api/hypershell/v1/services?size=100&page=2&orderBy=name asc`
- THEN the response SHALL contain the remaining 50 services from the two managed gateways in stable order
- AND `total` SHALL be 150
- AND no row or count SHALL come from the third gateway

#### Scenario: OSG-SVCX-16.02 -- Stale policy version

- GIVEN a service whose installation was replaced after the caller loaded it
- WHEN the caller sends a policy change with the old `version`
- THEN the API SHALL respond `409` with a reason that tells the caller to refresh the inventory

#### Scenario: OSG-SVCX-16.03 -- Counts for a list page

- GIVEN a gateway list page with 20 gateways
- WHEN the caller loads the page
- THEN the API SHALL compute `exposed_service_count` for the authorized gateways on that page in one batch
- AND the console SHALL NOT request a service collection per row

#### Scenario: OSG-SVCX-16.04 -- Search language and rejected parameters

- GIVEN a gateway with services named `api` and `web` in sandboxes `alpha` and `beta`
- WHEN the caller requests `GET /api/hypershell/v1/gateways/{id}/services?search=sandbox = 'alpha' and name ilike 'a%'`
- THEN the response SHALL contain only the matching services and `total` SHALL count only them
- AND a request with `orderBy=secret asc`, `size=101` or a `search` on an undeclared field SHALL be rejected with `400` whose message names the parameter

#### Scenario: OSG-SVCX-16.05 -- Gateway list sorted by exposed service count

- GIVEN a caller who manages gateways `team-a`, `team-b`, `team-c` and `team-d`, and also manages gateway `other`, which the search does not match
- AND `team-a` has 10 live services, `team-b` has exposure `disabled`, `team-c` has 2 live services, and the inventory of `team-d` is stale
- WHEN the caller requests `GET /api/hypershell/v1/gateways?search=name ilike 'team%'&orderBy=exposed_service_count asc`
- THEN the items SHALL be `team-b`, `team-c`, `team-a`, `team-d`, with `exposed_service_count` 0, 2 and 10 and no count for `team-d`
- AND `total` SHALL be 4
- WHEN the caller requests the same list with `orderBy=exposed_service_count desc`
- THEN the items SHALL be `team-a`, `team-c`, `team-b`, `team-d`

#### Scenario: OSG-SVCX-16.06 -- Equal counts keep one order across pages

- GIVEN 25 gateways that the caller manages, each with 3 live services
- WHEN the caller requests pages 1 and 2 with `size=20` and `orderBy=exposed_service_count desc`
- THEN page 1 SHALL contain the first 20 gateways by gateway ID ascending and page 2 the remaining 5
- AND `total` SHALL be 25 on both pages
- AND the API SHALL NOT read a service collection for each gateway to compute the order

#### Scenario: OSG-SVCX-16.07 -- Rejected exposed service count order

- GIVEN any caller who can list gateways
- WHEN the caller requests `GET /api/hypershell/v1/gateways?orderBy=exposed_service_count sideways`
- THEN the API SHALL respond `400` with a message that names `orderBy`

### Requirement: OSG-SVCX-17 -- Restart a Sandbox Whose Supervisor Lacks the Listener

The controller SHALL report each sandbox in the managed default workspace whose
ready supervisor was started without the application listener. For each such
sandbox it SHALL report the sandbox name, an opaque version that binds the
sandbox ID and the supervisor pod UID, and whether a restart is allowed. A
restart SHALL be allowed only when exposure is enabled, discovery is fresh, and
the supervisor image the restart would start is proven identical, by digest, to
the image of the running supervisor (OSG-SVCX-03). An image-reference
comparison alone SHALL NOT allow a restart. When equality cannot be proven, the
sandbox SHALL be reported with the restart not allowed and the `unsupported`
reason.

`GET /gateways/{id}/services` SHALL return these sandboxes in
`missing_listeners`, at most the first 100 ordered by sandbox name
(STD-API-01). When more sandboxes need a restart, `missing_listeners_total`
SHALL carry their full number and the console SHALL state how many are not
listed.

`POST /api/hypershell/v1/gateways/{id}/services/restart` SHALL take the
sandbox name, the reviewed version and `confirm: true`. The API SHALL:

- respond `400` when the confirmation or target is missing;
- respond `409` when the version is stale, the inventory is stale, restart is
  not allowed, or a different restart is pending on the gateway;
- respond `202` for an accepted request, and `202` again for a repeated
  confirmation of the same pending operation;
- allow at most one restart per gateway at a time.

The API server SHALL store the target, operation ID, phase and timestamps
durably and SHALL commit each phase before the controller dispatches it. Phases
SHALL be `queued`, `restarting`, `starting`, `verifying`, then `ready` or
`failed`. The controller SHALL use its managed workspace identity and the
OpenShell `GetSandbox`, `StopSandbox` and `StartSandbox` calls with distinct
stable request IDs for stop and start. It SHALL NOT delete pods directly and
SHALL NOT change images. It SHALL re-read the sandbox identity immediately
before each mutation and SHALL stop with `failed` when the sandbox name now
belongs to a different sandbox ID. It SHALL reject stale results that do not
match the operation, sandbox and version.

Recovery SHALL continue after a lost reply, a controller or API restart, or a
closed browser. A sandbox already stopped with the original ID SHALL proceed to
start without the old pod and without a second stop. `starting` and
`verifying` SHALL never repeat the stop. Success SHALL require a new ready
supervisor for the same sandbox ID with the application listener; application
readiness SHALL be reported separately. Bounds: an undispatched request SHALL
expire after 15 seconds; recovery SHALL end 15 minutes after confirmation; a
terminal phase SHALL stay visible for one minute of continued heartbeats. When
safe recovery cannot be proven, the operation SHALL end `failed` with guidance
to verify the sandbox identity and run `openshell sandbox start NAME` if it is
stopped; the controller SHALL NOT upgrade anything to recover.

Because OpenShell's stop and start calls take a workspace and name without an
atomic ID precondition, a replacement between the re-read and the call remains a
residual race. The deployment documentation SHALL describe it. When the
controller cannot protect the identity for a call, it SHALL block that restart.

#### Scenario: OSG-SVCX-17.01 -- Lost stop acknowledgement

- GIVEN an accepted restart in phase `restarting`
- WHEN the stop succeeds but its reply is lost and the controller restarts
- THEN the controller SHALL read the sandbox state, see it stopped with the original ID, and proceed to `starting`
- AND it SHALL NOT send a second stop

#### Scenario: OSG-SVCX-17.02 -- Name reused by a new sandbox

- GIVEN an accepted restart for sandbox `demo` with ID X
- WHEN the controller re-reads `demo` before stopping it and finds ID Y
- THEN the operation SHALL end `failed`
- AND no stop or start SHALL be sent

#### Scenario: OSG-SVCX-17.03 -- Exposure disabled while stopped

- GIVEN a restart in phase `starting`
- WHEN an owner disables exposure
- THEN the controller SHALL still start the sandbox it stopped
- AND it SHALL NOT leave a stopped sandbox unattended
- AND the API SHALL keep a restart in phase `restarting`, `starting` or `verifying` when exposure is disabled, and SHALL drop only a `queued` restart, whose stop was never dispatched

#### Scenario: OSG-SVCX-17.04 -- Unproven image blocks restart

- GIVEN a sandbox whose supervisor image digest cannot be compared with the configured supervisor image
- WHEN its owner requests a restart
- THEN the API SHALL respond `409` with the `unsupported` reason
- AND no stop SHALL be dispatched

#### Scenario: OSG-SVCX-17.05 -- Bounded list of sandboxes that need a restart

- GIVEN a gateway with a fresh inventory and 120 sandboxes whose supervisor lacks the listener
- WHEN the caller requests `GET /api/hypershell/v1/gateways/{id}/services`
- THEN `missing_listeners` SHALL list the first 100 sandboxes by name
- AND `missing_listeners_total` SHALL be 120

### Requirement: OSG-SVCX-18 -- Durable Cleanup

The controller SHALL record owned resources (routes, OAuth2 Proxy workloads,
Keycloak clients, reader identities and application trust material) durably or
reconstruct them from authoritative state, so cleanup survives a controller
restart. It SHALL verify ownership before deleting a Keycloak client. It SHALL
NOT delete resources based on a partial or failed list. Failed deletions SHALL
be retried with bounded backoff until they succeed or the resource is confirmed
gone.

#### Scenario: OSG-SVCX-18.01 -- Controller restart during cleanup

- GIVEN a deleted gateway whose Keycloak client deletion failed
- WHEN the controller restarts
- THEN it SHALL find and delete the client
- AND it SHALL NOT delete a client it does not own

### Requirement: OSG-SVCX-19 -- Reconciliation, Observability and Capacity

Service-exposure reconciliation SHALL follow the control-plane reconciliation
contract (STD-RCON-01 to STD-RCON-11): bounded workers and queues, work
serialized per gateway, jittered bounded retry with backoff, and timeouts on
external calls. Any deviation SHALL be recorded under STD-RCON-12. A single
active controller replica is allowed; the deployment documentation SHALL state
the availability limits and the measured application interruption during a
controller rollout.

Preparation, discovery and workspace failures SHALL surface as gateway
conditions with a reason, as safe logs, and as metrics. The controller SHALL
publish metrics for discovery age, route counts and withdrawals, desired versus
applied policy, sign-in failures, requests rejected for their `Authorization`
header (OSG-SVCX-13, counts only), callback drift, restart phase and age,
reconciliation errors, certificate expiry and reload, TLS negotiation failures,
and proxy resource use.

Each OAuth2 Proxy workload SHALL declare CPU and memory requests and limits and
SHALL run with the restricted security context (SEC-STD-03). The Envoy
deployment of the application Gateway SHALL have CPU and memory requests and
limits set through the controls that the OpenShift Gateway controller supports
for a Gateway, and the deployment SHALL verify that the running pods use them.
HyperShell SHALL NOT edit the operator-managed Envoy deployment directly. Capacity limits and alert thresholds SHALL be defined
from measured idle and active costs before production rollout.

#### Scenario: OSG-SVCX-19.01 -- Discovery failure is visible

- GIVEN an enabled gateway whose discovery stream fails repeatedly
- WHEN the controller retries
- THEN the gateway SHALL carry a condition that names the discovery failure
- AND the retry delay SHALL grow with jitter up to a bound

### Requirement: OSG-SVCX-20 -- Service Commands

`hsctl` SHALL use the verb-first command tree, accept a gateway name or ID where
a gateway is named, support table and JSON output, and use only the HyperShell
API (no local Kubernetes login):

```sh
hsctl list services [--gateway GATEWAY]   # alias: hsctl list apps
hsctl get service SERVICE_ID
hsctl update service SERVICE_ID --authentication public --confirm-public
hsctl update service SERVICE_ID --authentication required
hsctl update gateway GATEWAY_ID --service-discovery-enabled=false
hsctl update gateway GATEWAY_ID --service-discovery-enabled=true
```

`hsctl list services` and its alias `hsctl list apps` SHALL page through
`GET /api/hypershell/v1/services` and SHALL show the gateway, workspace,
sandbox, service, protocol, host, access policy and status. `--gateway` SHALL
narrow the results to one gateway. `hsctl get service` and `hsctl update service`
SHALL resolve exactly one authorized service and SHALL reject an ambiguous or
unknown ID. `--authentication public` SHALL require `--confirm-public`.
`--authentication required` SHALL send the access policy value `authenticated`
(OSG-SVCX-16), and the CLI SHALL show the value `authenticated` as
`sign-in required`. The CLI SHALL reject any other `--authentication` value
without calling the API. The CLI
SHALL send the version of the service it resolved and SHALL report a `409` as a
stale version with the recovery step. `hsctl update gateway` SHALL send
`service_discovery_enabled` only when the flag is given. The cutover command
for a gateway that still has gateway-mediated routing from before this feature
is defined in `sandbox-service-exposure.transitional.spec.md` (OSG-SVXT-06).

#### Scenario: OSG-SVCX-20.01 -- Public without confirmation

- GIVEN a protected service
- WHEN the user runs `hsctl update service SERVICE_ID --authentication public`
- THEN the CLI SHALL exit non-zero without calling the API
- AND it SHALL tell the user to add `--confirm-public`

#### Scenario: OSG-SVCX-20.02 -- Omitted flag preserves the choice

- GIVEN a gateway with `service_discovery_enabled` `false`
- WHEN the user runs `hsctl update gateway GATEWAY_ID --name new-name`
- THEN the request SHALL NOT include `service_discovery_enabled`
- AND the setting SHALL remain `false`

#### Scenario: OSG-SVCX-20.03 -- Sign-in value maps to the API policy

Source: issue #1435 CLI contract and the `authenticated` policy value of
OSG-SVCX-16 (spec review of #1449, resolved gap 2).

- GIVEN a public service
- WHEN the user runs `hsctl update service SERVICE_ID --authentication required`
- THEN the CLI SHALL send the access policy `authenticated`
- AND the CLI SHALL show the service access as `sign-in required`

## Related Specs

- [`sandbox-service-exposure.transitional.spec.md`](sandbox-service-exposure.transitional.spec.md) -- OSG-SVXT-01 to OSG-SVXT-06
- [`openshell-gateway-routing.spec.md`](openshell-gateway-routing.spec.md) -- OSG-ROUT-13, OSG-ROUT-18
- [`data-model.spec.md`](data-model.spec.md) -- PLAT-DATA-06, PLAT-DATA-23
- [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) -- SEC-RBAC-40
- [`../web-console/gateway-list-detail.spec.md`](../web-console/gateway-list-detail.spec.md) -- WEB-GLIS-02.07, WEB-GLIS-33
- [`../web-console/user-documentation.spec.md`](../web-console/user-documentation.spec.md) -- WEB-UDOC-14
- [`oidc-integration.spec.md`](oidc-integration.spec.md) -- web console cookie names reserved by OSG-SVCX-13
- [`../standards/platform/api-conventions.spec.md`](../standards/platform/api-conventions.spec.md) -- STD-API-01, STD-API-02, STD-API-03
- [`../standards/security/security.spec.md`](../standards/security/security.spec.md) -- SEC-STD-03, SEC-STD-05

### Requirement: OSG-SVCX-28 -- Event-driven application reconciliation

The controller SHALL isolate application reconciliation from provisioning and
health checks with a dedicated, rate-limited Kubernetes dynamic client. It
SHALL coalesce work by gateway, bound concurrency, react to changed desired
state, inventory, dependencies and admission status and use bounded retries
for pending or failed work. Stable gateways, including legacy and empty
gateways, SHALL NOT run periodic individual polling loops for route or proxy
reconciliation. Lease expiry, revocation and certificate deadlines SHALL
remain effective independently of the queue.

#### Scenario: OSG-SVCX-28.01 -- Demand wakes only affected gateways

- GIVEN a fleet with idle gateways
- WHEN a gateway first publishes a sandbox service
- THEN the controller SHALL enqueue its proxy and route work without waiting for a fleet sweep
- AND duplicate signals SHALL coalesce without losing a change during reconciliation
- AND unrelated gateways SHALL NOT repeat cleanup because that service changed

#### Scenario: OSG-SVCX-28.02 -- Unchanged resources

- GIVEN a successful reconciliation and unchanged desired and observed resources
- WHEN reconciliation repeats
- THEN the controller SHALL skip redundant writes and share informer observations where permissions and freshness allow
- AND cached observations SHALL NOT bypass ownership, current acceptance, authorization, trust or withdrawal checks

#### Scenario: OSG-SVCX-28.03 -- Recovery after a missed event

- GIVEN a missed change, expired watch or controller restart
- WHEN the controller starts or performs its periodic fleet reconciliation
- THEN it SHALL reconcile the complete fleet, including idle gateways, in bounded batches with jitter or staggering
- AND it SHALL repair drift and finish interrupted cleanup without requiring another user action
- AND it SHALL NOT interpret a partial fleet list as proof of deletion

#### Scenario: OSG-SVCX-28.04 -- Short inspection interruption on an unchanged route

- GIVEN a served route and a successful inspection of all application Gateway replicas
- WHEN authenticated replica inspection temporarily times out or terminates unexpectedly
- THEN the controller MAY retain confirmation for that existing route for at most 150 seconds from the start of the last complete successful inspection
- AND it SHALL verify the same ready pod UIDs and running container identities, retain only previously confirmed controls and check every reachable replica
- AND it SHALL recheck served routes against their live resource revisions during the interruption
- AND it SHALL require the same service generation, supervisor endpoint, service and gateway controls and accepted route
- AND partial inspections SHALL NOT extend the deadline, authorize new attachments or cutovers, or prove withdrawal
- AND authorization and stream heartbeats SHALL enforce expiry independently of reconciliation and all other leases

#### Scenario: OSG-SVCX-28.05 -- Negative evidence takes precedence

- GIVEN an active service with a recent successful inspection
- WHEN a replica reports missing enforcement, a replica is replaced during an interruption, a required check fails or confirmation expires
- THEN the controller SHALL deny affected routes and reset their streams without waiting for the fleet sweep
- AND confirmed upstream loss SHALL wake the affected gateway for repair
- AND recovery SHALL require fresh evidence before serving again
- AND a canceled reconcile for a deleted gateway SHALL NOT invalidate unrelated routes

#### Scenario: OSG-SVCX-28.06 -- Additional application Gateway replicas starting

- GIVEN a service with a complete, unexpired inspection of all serving replicas
- WHEN additional pods start and have yet to become ready
- THEN the controller MAY retain only the existing confirmations under the deadline and restrictions of OSG-SVCX-28.04
- AND all previously verified replicas SHALL remain ready with unchanged identities and pass fresh inspection
- AND each excluded pod SHALL be newly created, without restart, termination or evidence of prior readiness
- AND live Service and EndpointSlice data SHALL confirm a serving gateway backend and exclude publication of each starting pod
- AND uncertain observations or negative evidence SHALL fail closed
- AND a ready pod SHALL participate in the next full inspection before the controller renews confirmation
- AND concurrent callers MAY share an inspection only if the first live read starts after each caller requests confirmation

#### Scenario: OSG-SVCX-28.07 -- Recovery after application TLS confirmation is lost

- GIVEN an enabled gateway with a verified service and an unexpired lease
- WHEN the controller loses confirmation of application Gateway TLS enforcement
- THEN it SHALL immediately deny access, detach the route, discard listener results and release unused probe grants
- AND an outage that starts and ends before the gateway reconciles SHALL invalidate prior evidence and prevent an in-flight pass from restoring access
- AND it SHALL keep existing backend controls for the same live service generation during the interruption and its pending listener check
- AND it SHALL retain the EndpointSlice grant only as required by OSG-SVCX-27
- AND a lease break, withdrawal, changed generation or disabled exposure SHALL still trigger ordered cleanup
- AND it SHALL verify the supervisor listener again and require fresh confirmation of every serving application Gateway replica before reattaching
- AND it SHALL inspect replicas concurrently with at most three simultaneous replica reads per controller and preserve all checks in OSG-SVCX-28.04 through OSG-SVCX-28.06

### Requirement: OSG-SVCX-29 -- Discovery across managed workspaces

The service reader SHALL discover all active workspaces of its own managed
gateway, including workspaces created after initial provisioning. A user
SHALL be able to expose a service directly through OpenShell without
registering the workspace separately in HyperShell. Every workspace SHALL
use the same default sign-in, authorization, expiry and withdrawal rules.
The gateway-wide setting SHALL apply to all its workspaces. The existing
default-workspace restart operation (OSG-SVCX-17) SHALL NOT gain authority
to stop or start sandboxes in other workspaces.

#### Scenario: OSG-SVCX-29.01 -- Same service names in different workspaces

- GIVEN managed workspaces default and team-a with identically named sandboxes and services
- WHEN OpenShell publishes both services
- THEN the controller SHALL expose distinct hosts and report both workspace identities and a gateway count of two
- AND changing one service's access policy SHALL leave the other service protected

#### Scenario: OSG-SVCX-29.02 -- Verify ownership at the workspace boundary

- GIVEN a discovered endpoint for a workspace
- WHEN the controller prepares a workspace, grants access or routes to a supervisor
- THEN the namespace SHALL match the exact gateway ID and workspace name and carry matching OpenShell ownership labels
- AND a missing, terminating, mismatched or foreign namespace SHALL NOT authorize a probe or route
- AND a namespace name or a sandbox name alone SHALL NOT establish ownership

#### Scenario: OSG-SVCX-29.03 -- Independent withdrawal

- GIVEN a gateway serving multiple workspaces
- WHEN a service disappears or its workspace is removed
- THEN the controller SHALL withdraw its routes and release unused workspace probe grants
- AND it SHALL preserve isolation and controls required by surviving supervisors and other workspaces
- AND repeated events and full fleet reconciliation SHALL converge without widening a binding to the cluster

#### Scenario: OSG-SVCX-29.04 -- One workspace fails preparation

- GIVEN a managed gateway with two workspaces
- WHEN a conflicting resource prevents isolation or certificate provisioning in one workspace
- THEN the controller SHALL withhold routes for the affected workspace and retry preparation
- AND discovery, proxy reconciliation and routing for the healthy workspace SHALL continue
- AND namespace replacement SHALL require fresh preparation before routing resumes

### Requirement: OSG-SVCX-30 -- Verification of Both Authentication Modes

The end-to-end tests of service exposure SHALL send HTTP requests and WebSocket
connections through the real application Gateway and a managed OpenShell
supervisor to a test workload that reports the headers and cookies it received.
They SHALL prove that the exact caller `Bearer` credential reaches the workload
only under application-managed authentication with the OpenShell authorization
mode `bearer-passthrough`. They SHALL run the matrix of both HyperShell modes
and both OpenShell authorization modes (`strip` and `bearer-passthrough`), and
SHALL test each opt-in independently. They SHALL cover, in both HyperShell
modes:

- a missing, a malformed, an unsupported-scheme, a duplicate and a well-formed
  but wrong credential;
- spoofed `X-HyperShell-*` and forwarded identity headers;
- cookie collisions with reserved names in both directions, `Set-Cookie` with a
  `Domain` attribute, and a `Cookie` header that cannot be parsed;
- requests under `/oauth2/`;
- cross-host requests: a mismatched SNI and a foreign `Origin`;
- a mode change in each direction, a service replacement, a new declaration
  revision and a revoked grant, each with an open WebSocket, with evidence that
  a mode change ends the streams without a restart of the gateway, supervisor
  or sandbox and without a change of the OpenShell declaration;
- the existing HyperShell SSO protections (OSG-SVCX-12, OSG-SVCX-24) and grant
  protections (OSG-SVCX-14).

Test output and evidence SHALL redact every credential and cookie value
(OSG-SVCX-13).

#### Scenario: OSG-SVCX-30.01 -- Header reaches the workload only with both opt-ins

- GIVEN a test workload behind the application Gateway and a managed supervisor
- WHEN the tests send the same `Authorization: Bearer <application-token>` header over HTTP and on a WebSocket opening request, with each combination of HyperShell SSO or application-managed authentication and the OpenShell authorization mode `strip` or `bearer-passthrough`
- THEN the workload SHALL report no `Authorization` header in HyperShell SSO with either OpenShell mode
- AND it SHALL report no `Authorization` header in application-managed authentication with `strip`
- AND it SHALL report the exact header value in application-managed authentication with `bearer-passthrough`, which proves that the supervisor preserves it

#### Scenario: OSG-SVCX-30.02 -- An application that authenticates its WebSocket handshake

Source: issue #1527 (a client sends a bearer token on the WebSocket handshake
with a Codex app-server).

- GIVEN a Codex app-server in a managed sandbox that requires an application bearer token, declared with the OpenShell authorization mode `bearer-passthrough`, behind a service with application-managed authentication
- WHEN a client sends the WebSocket handshake with the correct application token
- THEN the connection SHALL open and carry application messages in both directions
- WHEN the client sends the handshake without a token or with a wrong token
- THEN the Codex app-server, not HyperShell, SHALL reject the connection

### Requirement: OSG-SVCX-31 -- Application Gateway replica verification

Each application Gateway Envoy pod SHALL have one verifier shared by all
installations served by that pod. It SHALL run the promoted controller image
with the apps-verifier subcommand, without a Kubernetes token, Envoy keys,
database access, controller initialization or a public Service. Its only
operations SHALL be scoped inspection and supervisor TLS verification.
Application requests SHALL bypass the verifier. It SHALL NOT accept a network
destination, command, URL or admin query from a caller.

The verifier SHALL authenticate a distinct controller identity per installation.
A separate read-only inventory service running the controller image SHALL
independently check live Kubernetes ownership, source pod address, readiness,
identity and instance before authorizing verification. Its only client SHALL
be an authenticated application Gateway verifier. Both services SHALL reject
unknown peers, stale requests, mismatched evidence, unsupported protocol
versions and oversized payloads. Logs and responses SHALL exclude credentials,
raw configuration and other installations' data.

#### Scenario: OSG-SVCX-31.01 -- Each current replica verifies its own programming

- GIVEN ready replicas including a replica shared by two installations
- WHEN a controller requests verification of its installation
- THEN each replica SHALL read only its own loopback Envoy config dump for active listeners, routes, clusters and secret names
- AND the controller SHALL require matching, fresh evidence for its nonce, installation, replica UID and running proxy container on every required replica
- AND the controller SHALL enforce OSG-SVCX-24 and OSG-SVCX-28, including negative evidence, drain checks and the bounded inspection interruption rule
- AND the verifier SHALL deny a caller presenting another installation's scope or a certificate from a different pod

#### Scenario: OSG-SVCX-31.02 -- Independent supervisor authorization before attachment

- GIVEN a candidate in a managed workspace with no attached route
- WHEN the controller prepares the existing workspace ingress policy and requests a check
- THEN the inventory service SHALL check the parent installation, workspace ownership, sandbox identity, running supervisor incarnation and policy, and derive the destination from live pod status
- AND the verifier SHALL derive the exact service SNI, contact only that supervisor on port 9443, exchange no application data and verify the served chain against the gateway root
- AND the controller SHALL reject replaced pods and stale route generations and compare the leaf to the current listener Secret under OSG-SVCX-26
- AND a failed inventory check SHALL withhold the host without suggesting a sandbox restart

#### Scenario: OSG-SVCX-31.03 -- Automatic rotation without restarts

- GIVEN dedicated cert-manager workload certificates, directory mounts and overlapping verification roots
- WHEN a workload certificate or trust bundle changes
- THEN both peers SHALL reload within 30 seconds of use without a restart and use only authenticated TLS 1.3 with X25519MLKEM768 and exact DNS identities
- AND the supervisor handshake SHALL require the same TLS version and group
- AND any last good credential SHALL expire no later than its certificate validity, and invalid reloads SHALL be observable

#### Scenario: OSG-SVCX-31.04 -- Staged promotion and retirement

- GIVEN the verifier is staged through the release bundle before activation
- WHEN shadow verification compares both methods without changing authorization
- THEN each installation SHALL require parity, rotation, isolation, scaling and traffic checks before switching
- AND enforcement SHALL reject failures without a fallback to Kubernetes streams
- AND after qualification the deployment SHALL remove both pod stream paths, grants and probe-only admission rules, verify effective denials and retain EndpointSlice protection
- AND unrelated controller versions SHALL leave the verifier digest and ingress pod template unchanged

### Requirement: OSG-SVCX-33 -- Authorize requests in the application Gateway pod

After OSG-SVCX-31 qualification, each installation MAY switch both Envoy
filters to the verifier in the same pod. The switch SHALL default to off.
The controller SHALL continue to discover services, verify ownership and
configure Envoy. In local mode it SHALL NOT serve authorization RPCs.
The two filters SHALL use only the loopback endpoint. There SHALL be no
fallback to a controller, another replica or an unprotected listener.

#### Scenario: OSG-SVCX-33.01 -- Renew policy independently of request traffic

- GIVEN an installation with active routes and a fresh inspection
- WHEN its controller publishes a replacement policy to each verified replica
- THEN it SHALL include only routes with current installation, ownership, supervisor incarnation, listener proof and access leases
- AND it SHALL use shared watches and bounded metadata checks independent of request count
- AND each route SHALL expire at the earliest underlying deadline or within five seconds of publication, whichever comes first
- AND an empty replacement SHALL withdraw all routes for that installation

#### Scenario: OSG-SVCX-33.02 -- Bind every decision to one installation

- GIVEN a replica shared by multiple installations
- WHEN a controller sends a policy
- THEN the verifier SHALL authenticate the controller and verify the replica and installation before accepting a newer snapshot
- AND it SHALL reject replay, foreign hosts, duplicate routes and client certificate reuse across installations
- AND it SHALL accept Envoy only over loopback mutual TLS 1.3 with X25519MLKEM768 and the exact current client certificate for the installation
- AND no policy message SHALL contain a private key, session credential or Kubernetes credential

#### Scenario: OSG-SVCX-33.03 -- Fail closed without a controller round trip

- GIVEN a current policy on the local replica
- WHEN Envoy receives application traffic
- THEN both filters SHALL enforce OSG-SVCX-12, OSG-SVCX-13, OSG-SVCX-14 and OSG-SVCX-24 without contacting the controller or Kubernetes
- AND application-managed traffic SHALL require only local checks before forwarding directly to the supervisor
- AND a browser session SHALL be checked at the owning gateway's OAuth2 Proxy
- AND a withdrawal, access change, expired grant or expired policy SHALL deny further use and reset affected streams, including WebSockets
- AND loss of the verifier SHALL fail closed without affecting unrelated ingress
- AND the loopback HTTP/2 connection SHALL use a two-second keepalive interval and a one-second timeout so Envoy resets upgraded streams even when the verifier stops responding with its socket still open
