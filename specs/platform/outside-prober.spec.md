# Outside Availability Prober for the API and Gateways

**Date:** 2026-11-23
**Status:** Draft
**ID prefix:** OBS-PRB
**Related:** [`openshell-gateway-health.spec.md`](./openshell-gateway-health.spec.md) (gateway phase and the internal `/health` reconciler, OSG-HLTH-04), [`gateway-phase-vocabulary.spec.md`](./gateway-phase-vocabulary.spec.md) (phase values), [`data-model.spec.md`](./data-model.spec.md) (Gateway `created_at`, `deleted_at`, `phase`, `route_address`, `cluster_id`, PLAT-DATA), [`gateway-managed-cluster-attribution.spec.md`](./gateway-managed-cluster-attribution.spec.md) (`managed_cluster` label), [`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) (keyless Keycloak token exchange precedent, PLAT-CITR), [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (prober fleet-read role SEC-RBAC-29), [`gateway-access-management.spec.md`](./gateway-access-management.spec.md) (gateway access list GTW-ACC-03), [`openshell-gateway-service-accounts.spec.md`](./openshell-gateway-service-accounts.spec.md) (gateway service-account list, OSG-SACC), [`service-level-indicators.spec.md`](./service-level-indicators.spec.md) (synthetic caller class OBS-SLI-11), [`api-reliability-metrics.spec.md`](./api-reliability-metrics.spec.md) (in-pod request SLI this prober complements), [`global-architecture.spec.md`](./global-architecture.spec.md) (Cloud Hub topology)

## Purpose

HyperShell measures API reliability only from counters recorded **inside** the
API-server pod ([`api-reliability-metrics.spec.md`](./api-reliability-metrics.spec.md)).
That signal disappears exactly when it matters most: when the pods stop, when a
gateway is unreachable, or when authentication is broken, no request reaches the
in-pod counter, so no Service Level Indicator records the outage and no burn-rate
alert fires. There is also no Service Level Indicator for whether a **gateway**
answers its users.

This spec defines an **outside prober**: a black-box availability probe that runs
on each instance hub, in that instance's namespace, next to that instance's API
server and Keycloak, and continuously probes that instance's gateways and
production API through their public routes, exactly as an external user would. It
produces the raw Service Level Indicator data for two Service Level Objectives
defined in the parent initiative:

- **Gateway availability** - does each gateway that should be running answer the
  OpenShell `Health` call through its public route.
- **API availability**, including an **authentication** signal that request
  counters cannot see, because a `401` is a good event for request counters yet a
  broken login makes the product unusable.

A single API read and a gateway `Health` call do not exercise every dependency a
user depends on. Some gateway reads also depend on the identity directory, the
gateway's workspace service on its ManagedCluster, and the Keycloak admin API.
The prober therefore also runs read-only **journey probes** (OBS-PRB-13). Each
journey probe repeats one gateway read that a user makes, against one canary
gateway per ManagedCluster, so a failure on such a read path shows as failed
probes even when the in-pod request rate is too low for a burn-rate alert.

The prober only emits metrics. The Service Level Objective recording rules,
burn-rate alerts, and the worst-gateways dashboard panel live in the platform
GitOps repository and consume the counters this spec defines; they are out of
scope here.

## Domain Vocabulary

- **Target** - the single thing one probe measures: one gateway (for a gateway
  health probe or a journey probe) or one production API instance (for an API
  read or API authentication probe).
- **Probe** - one attempt against one target at one time. A probe is classified
  exactly once, as a **good** probe or a **failed** probe.
- **Production instance** - one deployed, production HyperShell API environment
  the prober is configured to measure. The set of production instances is
  deployment configuration, not an API resource (see OBS-PRB-08).
- **Instance hub** - the Cloud Hub that hosts one production instance: its API
  server and its Keycloak. One prober runs on each instance hub and measures that
  instance (see OBS-PRB-01).
- **Fleet hub** - the hub that aggregates fleet-wide health and holds the
  cluster-reporting and API-heartbeat alerts (`HyperShellClusterNotReporting`,
  `HyperShellAPIHeartbeatMissing`). These alerts are realized in the platform
  GitOps repository and are out of scope here; they, not this prober, detect the
  total loss of an instance hub (see OBS-PRB-01).
- **Eligible gateway** - a gateway that the Gateway availability objective counts,
  derived from desired state (see OBS-PRB-02).
- **Journey** - one fixed, read-only API request that a user makes on a gateway,
  for example the list of the gateway's access grants (see OBS-PRB-13).
- **Canary gateway** - the gateway on one ManagedCluster that the journey probes
  use as their target (see OBS-PRB-13).

## Requirements

### Requirement: OBS-PRB-01 -- Prober Runs on the Instance Hub and Probes Through Public Routes

The prober SHALL run on each instance hub, in that instance's namespace, next to
that instance's API server and Keycloak. One prober runs per instance hub and
measures only that instance: its production API and the gateways attributed to it.
The prober SHALL reach every target only through that target's public route or
public API endpoint, exactly as an external user would, so that a probe exercises
the same ingress, routing, and serving path a user depends on. It SHALL NOT reach
a target over an in-cluster service address or any other private path.

The prober SHALL NOT read gateway health from in-cluster Kubernetes state, from
the control plane's internal gateway `/health` reconciliation (OSG-HLTH-04), or
from any other in-pod signal. Those signals are blind to the same outages this
prober exists to catch.

The prober SHALL remain in a failure domain separate from the ManagedClusters
that host the gateways it probes: a total outage of a measured ManagedCluster
SHALL leave the prober running and emitting failed probes rather than stopping it.

The total loss of an instance hub stops that hub's prober along with the instance
it measures, so the prober SHALL NOT be relied on to detect its own hub's total
loss. That loss SHALL be detected by the fleet hub through its cluster-reporting
and API-heartbeat alerts (`HyperShellClusterNotReporting`,
`HyperShellAPIHeartbeatMissing`), which are realized in the platform GitOps
repository and are out of scope here.

#### Scenario: OBS-PRB-01.01 -- Measured ManagedCluster outage does not stop the prober

- GIVEN the prober is running on an instance hub
- WHEN a ManagedCluster hosting probed gateways becomes completely unreachable
- THEN the prober SHALL continue running
- AND it SHALL record failed probes for every target on that cluster
- AND it SHALL continue probing every reachable target on other clusters

#### Scenario: OBS-PRB-01.02 -- Total instance-hub loss is covered by the fleet hub

- GIVEN an instance hub running the prober alongside that instance's API and
  Keycloak
- WHEN the entire instance hub becomes unreachable, so the prober stops with it
- THEN the fleet hub SHALL detect the loss through its cluster-reporting and
  API-heartbeat alerts
- AND the prober SHALL NOT be relied on to detect its own hub's total loss

### Requirement: OBS-PRB-02 -- Gateway Eligibility Comes From Desired State

The prober SHALL derive the set of eligible gateways for the Gateway
availability objective from **desired state**, not from observed `phase`. A
gateway SHALL be eligible when all of the following hold:

1. it exists,
2. it is not being deleted (its `deleted_at` is unset; see
   [`data-model.spec.md`](./data-model.spec.md)), and
3. it was created more than 10 minutes ago (`created_at` is older than the
   configured eligibility grace window, default 10 minutes).

The prober SHALL NOT exclude a gateway from the eligible set because its `phase`
is `Degraded` or `Failed`. Those phases are precisely the failures the Gateway
availability objective must count: an eligible gateway that does not answer its
`Health` call SHALL be recorded as a failed probe, whatever its stored `phase`.

A gateway whose `cluster_id` does not resolve to a registered ManagedCluster
SHALL be attributed to `managed_cluster="unknown"` (consistent with
[`gateway-managed-cluster-attribution.spec.md`](./gateway-managed-cluster-attribution.spec.md)),
not dropped.

#### Scenario: OBS-PRB-02.01 -- Degraded gateway stays eligible and counts as failed when it does not answer

- GIVEN a gateway created more than 10 minutes ago, not being deleted, with
  `phase` `Degraded`
- WHEN the prober runs a probe cycle
- AND the gateway does not answer its `Health` call
- THEN the gateway SHALL be in the eligible set
- AND the prober SHALL record a failed gateway health probe for it

#### Scenario: OBS-PRB-02.02 -- Recently created gateway is not yet eligible

- GIVEN a gateway created 2 minutes ago
- WHEN the prober builds the eligible set
- THEN the gateway SHALL NOT be eligible
- AND the prober SHALL NOT record a probe result for it

#### Scenario: OBS-PRB-02.03 -- Deleting gateway is dropped from the eligible set

- GIVEN a gateway whose `deleted_at` is set
- WHEN the prober builds the eligible set
- THEN the gateway SHALL NOT be eligible

### Requirement: OBS-PRB-03 -- Gateway Health Probe

At a fixed interval (default 30 seconds), the prober SHALL call each eligible
gateway's OpenShell `Health` call through the gateway's public route, taken from
its `route_address` (a `grpcs://host:443` address, see
[`data-model.spec.md`](./data-model.spec.md) PLAT-DATA-04). This call needs no
login - the gateway `grpc.health.v1.Health` service is exempt from JWT validation
on the public listener
([`oidc-integration.spec.md`](./oidc-integration.spec.md) SEC-OIDC) - so the
gateway health probe SHALL be unauthenticated.

Each gateway health probe SHALL use a bounded timeout shorter than the probe
interval. A probe SHALL be classified as **good** only when the gateway answers
the `Health` call successfully within the timeout. A transport failure, a
timeout, or an unsuccessful `Health` response SHALL be classified as a **failed**
probe.

#### Scenario: OBS-PRB-03.01 -- Answering gateway is a good probe

- GIVEN an eligible gateway whose public route answers the `Health` call
  successfully within the timeout
- WHEN the prober probes it
- THEN the prober SHALL record a good gateway health probe for that gateway

#### Scenario: OBS-PRB-03.02 -- Unreachable gateway is a failed probe

- GIVEN an eligible gateway whose public route does not answer within the timeout
- WHEN the prober probes it
- THEN the prober SHALL record a failed gateway health probe for that gateway

### Requirement: OBS-PRB-04 -- API Availability Probe

At a fixed interval (default 30 seconds), the prober SHALL issue one real API
read against each production instance. The read SHALL exercise the database read
path so that it detects a database-backed outage. The prober SHALL NOT use
`/healthcheck` (or any liveness endpoint that answers without reading the
database) as the API availability probe, because such an endpoint can answer
while the database read path is down.

An API availability probe SHALL be classified as **failed** only on an HTTP `5xx`
status, a transport failure, or a timeout. Any non-`5xx` response, **including a
`4xx` such as `401`**, SHALL be classified as a **good** probe. This matches the
API availability objective, in which a `4xx` is a good event; an authentication
outage is measured separately by OBS-PRB-05, so it SHALL NOT pull down the API
availability signal.

#### Scenario: OBS-PRB-04.01 -- API 5xx is a failed probe

- GIVEN a production instance whose real API read returns HTTP `503`
- WHEN the prober probes it
- THEN the prober SHALL record a failed API availability probe for that instance

#### Scenario: OBS-PRB-04.02 -- API 401 is a good availability probe

- GIVEN a production instance whose real API read returns HTTP `401`
- WHEN the prober probes it
- THEN the prober SHALL record a good API availability probe for that instance

#### Scenario: OBS-PRB-04.03 -- Unreachable API is a failed probe

- GIVEN a production instance that does not answer within the timeout
- WHEN the prober probes it
- THEN the prober SHALL record a failed API availability probe for that instance

### Requirement: OBS-PRB-05 -- API Authentication Probe

An authentication outage is invisible to request counters, because a `401` is a
good event for them. At a fixed interval (default 30 seconds), the prober SHALL,
for each production instance:

1. obtain an access token from Keycloak using its own identity (OBS-PRB-06), then
2. call one authenticated API read on that instance.

An authentication probe SHALL be classified as **good** only when both steps
succeed and the authenticated read returns a success (`2xx`) status. A failure at
any step - token acquisition fails, the authenticated read returns a non-`2xx`
status (including `401`/`403`), or a transport failure or timeout occurs - SHALL
be classified as a **failed** probe.

The authentication probe SHALL use the same identity used to list gateways and
read their route addresses (OBS-PRB-06).

#### Scenario: OBS-PRB-05.01 -- Full authenticated read is a good probe

- GIVEN Keycloak issues the prober a token
- AND the authenticated API read returns HTTP `200`
- WHEN the prober runs the authentication probe
- THEN the prober SHALL record a good API authentication probe

#### Scenario: OBS-PRB-05.02 -- Token acquisition failure is a failed probe

- GIVEN Keycloak does not issue the prober a token within the timeout
- WHEN the prober runs the authentication probe
- THEN the prober SHALL record a failed API authentication probe
- AND it SHALL NOT call the authenticated API read

#### Scenario: OBS-PRB-05.03 -- Authenticated read rejected is a failed probe

- GIVEN Keycloak issues the prober a token
- AND the authenticated API read returns HTTP `401`
- WHEN the prober runs the authentication probe
- THEN the prober SHALL record a failed API authentication probe

### Requirement: OBS-PRB-06 -- Keyless Workload Identity for the Prober

The prober MUST read all gateways and their route addresses to build its target
set, it MUST authenticate for the authentication probe, and it MUST be authorized
for the reads its journey probes make (OBS-PRB-13). It SHALL do all of this with
one workload identity and SHALL NOT use a static secret.

The prober SHALL obtain its HyperShell API access token keylessly, presenting its
projected Kubernetes service-account token to the instance's Keycloak. It SHALL
NOT read a long-lived client secret from configuration. Which keyless mechanism it
uses SHALL be selected by configuration, not code, through
`HYPERSHELL_PROBE_AUTH_MODE`:

| Setting | Values | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `HYPERSHELL_PROBE_AUTH_MODE` | `client-assertion`, `token-exchange` | No | `client-assertion` | Selects how the prober authenticates to Keycloak |
| `HYPERSHELL_PROBE_OIDC_CLIENT_ID` | Keycloak client id | No | - | The prober's Keycloak client. Used only for log context; it SHALL NOT be sent on the token request (see `client-assertion` mode below) |

In **`client-assertion` mode** (the default) the prober SHALL authenticate with
Keycloak federated client authentication: it SHALL POST to the realm token
endpoint with exactly `grant_type=client_credentials`,
`client_assertion_type=urn:ietf:params:oauth:client-assertion-type:jwt-bearer`,
and `client_assertion` set to its projected Kubernetes service-account token,
re-read from the token file on every request. The prober SHALL NOT send a
`client_id` form field. Keycloak finds the client from the assertion itself (its
federated-client issuer and subject), so `client_id` is redundant, and RFC 7523
section 3 and RFC 6749 section 2.3 make it optional when the client authenticates
with an assertion. Sending `client_id` also breaks the request on Keycloak 26.6,
which returns `invalid_client` (`client_id parameter does not match sub claim`)
when a `client_id` is present and differs from the assertion `sub`; the assertion
`sub` is the service account (`system:serviceaccount:<instance>:<name>`), which
never equals the Keycloak client id. `HYPERSHELL_PROBE_OIDC_CLIENT_ID`, when set,
SHALL be used only for log context. Keycloak validates the assertion against the
cluster's service-account
issuer with its own in-cluster service account, so this mode needs no static
secret, no pinned signing key, and no publicly reachable issuer. This is why the
prober runs on the instance hub, next to that instance's Keycloak (OBS-PRB-01).

In **`token-exchange` mode** the prober SHALL exchange its projected
service-account token at Keycloak per RFC 8693 (workload identity federation),
reusing the platform token-exchange federation that
[`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) establishes for keyless
CI. This mode SHALL be config-driven over the same token-exchange generations
fleet Keycloaks run, consistent with the mode selection in
[`ci-trust-ext-api.spec.md`](./ci-trust-ext-api.spec.md) (PLAT-CITR-08); it SHALL
NOT hard-code one Keycloak token-exchange mechanism.

In both modes the concrete Keycloak realm wiring - the identity provider or
federated client, the grant, and the mapping to the prober's role - is realized by
the platform GitOps configuration and is out of scope for this spec, which defines
only the HyperShell-side contract: a keyless, short-lived token. The prober SHALL
cache the acquired token and reuse it until near expiry, except that the
authentication probe (OBS-PRB-05) SHALL force a fresh token acquisition each cycle
so the probe genuinely exercises Keycloak. In every mode the prober SHALL NOT log
the token or the token-endpoint response body, and SHALL map a non-success
token-endpoint response to a failed authentication probe (OBS-PRB-05) without
logging that body.

The projected service-account token the prober presents SHALL be short-lived, with
a lifetime of at most 10 minutes, and SHALL carry an audience bound to the
instance's Keycloak realm issuer (for example `https://<host>/realms/hypershell`),
so a leaked token is narrowly scoped and briefly valid.

The prober's authorization SHALL be the narrow, read-only fleet role
`fleet:reader` ([`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
SEC-RBAC-29), which grants read-only visibility of all gateways (enough to list
them and read `id`, `phase`, `cluster_id`, `route_address`, `created_at`, and
`deleted_at`), of the ManagedCluster inventory, and of the two gateway list reads
that the journey probes make (the access list and the service-account list,
OBS-PRB-13), and nothing else. The prober SHALL NOT be granted `platform:admin`,
which confers delete and access-management authority the prober does not need.

The prober's access tokens carry `azp` set to its Keycloak client
(`hypershell-prober`). The API server classifies requests made with such a verified
token as `synthetic` traffic
([`service-level-indicators.spec.md`](./service-level-indicators.spec.md)
OBS-SLI-11), so prober requests do not count in the user API latency and user API
availability indicators. A deployment that gives the prober a different Keycloak
client ID SHALL list that ID in the API server's `HYPERSHELL_SYNTHETIC_CLIENT_IDS`.

#### Scenario: OBS-PRB-06.01 -- Prober uses a keyless token, not a static secret

- GIVEN the prober needs to list gateways
- WHEN it acquires a HyperShell API token in any mode
- THEN it SHALL present its projected Kubernetes service-account token to Keycloak
  for a short-lived access token
- AND it SHALL NOT read a long-lived client secret from configuration

#### Scenario: OBS-PRB-06.02 -- Prober identity cannot mutate gateways

- GIVEN the prober's `fleet:reader` identity
- WHEN it attempts any gateway write or delete, or any access-management grant
- THEN the API server SHALL reject the call as unauthorized

#### Scenario: OBS-PRB-06.03 -- Default mode presents the projected token as a client assertion

- GIVEN `HYPERSHELL_PROBE_AUTH_MODE` is unset, so the prober uses `client-assertion` mode
- WHEN it acquires a HyperShell API token
- THEN it SHALL POST to the realm token endpoint with
  `grant_type=client_credentials`,
  `client_assertion_type=urn:ietf:params:oauth:client-assertion-type:jwt-bearer`,
  and `client_assertion` set to the projected service-account token
- AND the POST body SHALL NOT contain a `client_id` form field
- AND it SHALL re-read the projected service-account token from its file on every
  request
- AND it SHALL NOT read a client secret from configuration

#### Scenario: OBS-PRB-06.06 -- Keycloak 26.6 accepts the assertion without a client id

- GIVEN a Keycloak that rejects a token request when `client_id` is present and
  differs from the assertion `sub` (for example Keycloak 26.6)
- AND the prober is in `client-assertion` mode with `HYPERSHELL_PROBE_OIDC_CLIENT_ID` set
- WHEN the prober acquires a HyperShell API token
- THEN it SHALL NOT send a `client_id` form field
- AND Keycloak SHALL issue the token from the assertion alone

#### Scenario: OBS-PRB-06.04 -- Token-exchange mode remains available

- GIVEN `HYPERSHELL_PROBE_AUTH_MODE` is `token-exchange`
- WHEN the prober acquires a HyperShell API token
- THEN it SHALL exchange its projected service-account token at Keycloak per
  RFC 8693, config-driven over the fleet token-exchange generations (PLAT-CITR-08)
- AND it SHALL NOT read a client secret from configuration

#### Scenario: OBS-PRB-06.05 -- Token and token-endpoint response are never logged

- GIVEN the prober acquires a token in any mode
- WHEN the token endpoint returns a non-success response
- THEN the prober SHALL record a failed authentication probe (OBS-PRB-05)
- AND it SHALL NOT log the token or the token-endpoint response body

### Requirement: OBS-PRB-07 -- Probe Results Are Exported as Prometheus Counters

The prober SHALL expose its probe results as Prometheus counters in exposition
format on a metrics endpoint that the instance hub's Prometheus scrapes. Each
counter SHALL be labelled by target and by result, so a Service Level Objective
recording rule can compute a good-over-valid ratio.

The prober SHALL emit, at minimum:

| Counter | Labels | Meaning |
| --- | --- | --- |
| `hypershell_probe_gateway_health_total` | `gateway_id`, `managed_cluster`, `result` | One gateway health probe (OBS-PRB-03) |
| `hypershell_probe_api_read_total` | `instance`, `result` | One API availability probe (OBS-PRB-04) |
| `hypershell_probe_api_auth_total` | `instance`, `result` | One API authentication probe (OBS-PRB-05) |

The journey probes (OBS-PRB-13) and the TLS posture probe (OBS-PRB-12) export
their series on the same metrics endpoint; their requirements define those series.

The `result` label of the counters in the table above SHALL take the value `success` for a good probe and `failure`
for a failed probe. The gateway health counter SHALL carry one series per
gateway, keyed by `gateway_id` and `managed_cluster`, so the worst-gateways panel
can rank individual gateways. The `managed_cluster` label SHALL be sourced
consistently with
[`gateway-managed-cluster-attribution.spec.md`](./gateway-managed-cluster-attribution.spec.md).

The prober SHALL increment the matching counter once per probe. It SHALL NOT
synthesize a `success` when a probe did not complete.

The per-gateway `gateway_id` label is a deliberate, bounded exception to the
convention that raw resource identifiers SHALL NOT become metric labels
([`api-server-observability.spec.md`](./api-server-observability.spec.md)
API-OBS-06). That convention governs the API server's own request and trace
telemetry, whose identifier cardinality is unbounded (per request). The prober's
gateway series cardinality is bounded by the eligible-gateway count (fleet size),
and a per-gateway series is required so the worst-gateways panel can rank
individual gateways. The journey counter (OBS-PRB-13) carries `gateway_id` under
the same exception; its cardinality is bounded by the ManagedCluster count,
because each ManagedCluster has at most one canary gateway. The prober SHALL NOT
add further unbounded labels (for
example a per-probe identifier or the route address) to these counters.

#### Scenario: OBS-PRB-07.01 -- Gateway probe increments a per-gateway series

- GIVEN a failed gateway health probe for gateway `g-123` on managed cluster
  `hyp0-spoke0`
- WHEN the prober records the result
- THEN it SHALL increment
  `hypershell_probe_gateway_health_total{gateway_id="g-123",managed_cluster="hyp0-spoke0",result="failure"}`

#### Scenario: OBS-PRB-07.02 -- Counters are scrapable by hub Prometheus

- GIVEN the prober is running on an instance hub
- WHEN the instance hub's Prometheus scrapes the prober metrics endpoint
- THEN it SHALL read the probe counters in Prometheus exposition format

### Requirement: OBS-PRB-08 -- Probe Cadence, Timeouts, and Targets Are Configured

The probe interval, per-probe timeout, the gateway eligibility grace window, the
set of production instances, the TLS target list (OBS-PRB-12), and the journey
interval (OBS-PRB-13) SHALL be configuration, not code, so that
operators change them without a code change (consistent with the project
"separate configuration from code" convention).

The per-probe timeout SHALL be shorter than the probe interval and shorter than
the journey interval, and the intervals and timeout SHALL be chosen so that a
newly started outage is reflected as failed probes within the bounds of
OBS-PRB-09. The default probe interval SHALL be 30 seconds, the default journey
interval SHALL be 60 seconds, and the default eligibility grace window SHALL be
10 minutes.

A single slow or unreachable target SHALL NOT delay probes of other targets
beyond the probe interval; the prober SHALL probe targets concurrently with a
bounded worker count.

#### Scenario: OBS-PRB-08.01 -- One slow target does not stall the cycle

- GIVEN one gateway whose public route hangs until the per-probe timeout
- AND other eligible gateways that answer quickly
- WHEN the prober runs a probe cycle
- THEN the slow gateway SHALL NOT delay recording results for the other gateways
  beyond the probe interval

### Requirement: OBS-PRB-09 -- Outages Are Reflected Within One Minute

For the gateway health, API availability, and API authentication probes
(OBS-PRB-03 to OBS-PRB-05), a newly started outage SHALL appear as failed probes
within one minute, so a burn-rate alert built on these counters can fire
promptly.

For the journey probes (OBS-PRB-13), a newly started outage on a journey's read
path SHALL appear as failed journey probes within one journey interval plus the
per-probe timeout: 70 seconds at the defaults.

#### Scenario: OBS-PRB-09.01 -- Gateway outage within one minute

- GIVEN an eligible gateway that was answering its `Health` call
- WHEN the gateway stops answering
- THEN the prober SHALL record failed gateway health probes for it within one
  minute

#### Scenario: OBS-PRB-09.02 -- API outage within one minute

- GIVEN a production instance that was serving API reads
- WHEN the API becomes unavailable
- THEN the prober SHALL record failed API availability probes for it within one
  minute

#### Scenario: OBS-PRB-09.03 -- Authentication outage within one minute

- GIVEN a production instance whose authentication was working
- WHEN Keycloak becomes unavailable so the prober cannot obtain a token
- THEN the prober SHALL record failed API authentication probes within one minute

#### Scenario: OBS-PRB-09.04 -- Journey outage within one journey interval plus the timeout

- GIVEN the journey interval and the per-probe timeout are at their defaults (60
  seconds and 10 seconds)
- AND the `gateway_access` journey was succeeding for a canary gateway
- WHEN the access list of that gateway starts to fail
- THEN the prober SHALL record a failed `gateway_access` journey probe for that
  canary within 70 seconds

### Requirement: OBS-PRB-10 -- Prober Ships as a Probe Mode of the Control-Plane Image

The prober SHALL ship as a dedicated run mode of the existing control-plane
image, selected by a subcommand of the control-plane binary (for example
`hypershell-controller probe`), rather than as a separate Konflux component. This
mode reuses the generated OpenShell gRPC client the control-plane image already
carries (`components/control-plane/internal/openshellclient`) so the gateway
`Health` probe (OBS-PRB-03) needs no new client. Packaging the prober in the
existing image SHALL avoid adding a new Konflux component, CI registration, and
release-bundle entry.

The probe mode SHALL run only the prober. It SHALL NOT start the reconciler, the
gRPC watch streams, gateway database provisioning, or Helm-based gateway
management; a misconfiguration of those reconciler-only preconditions SHALL NOT
block the probe mode from starting. The probe mode SHALL authenticate with the
keyless prober identity (OBS-PRB-06) and SHALL NOT use the control plane's static
OIDC client secret.

#### Scenario: OBS-PRB-10.01 -- Probe mode runs the prober and not the reconciler

- GIVEN the control-plane image started in its probe mode
- WHEN the process comes up
- THEN it SHALL run the prober probe loops (OBS-PRB-03 to OBS-PRB-05,
  OBS-PRB-12, and OBS-PRB-13) and serve the metrics endpoint (OBS-PRB-07)
- AND it SHALL NOT start the reconciler, the gRPC watch streams, gateway database
  provisioning, or Helm-based gateway management

#### Scenario: OBS-PRB-10.02 -- Probe mode does not require reconciler-only configuration

- GIVEN the control-plane image started in its probe mode without the gateway
  database admin credentials the reconciler requires
- WHEN the process comes up
- THEN the probe mode SHALL start and probe normally
- AND it SHALL NOT fail on the reconciler-only startup preconditions

### Requirement: OBS-PRB-11 -- Repository Provides a Kustomize Base for the Prober

This repository SHALL provide a Kustomize base (`deploy/prober`) that the platform
GitOps repository (hypershell-gitops) consumes to deploy the prober on each
instance hub (OBS-PRB-01). The base SHALL render with `kustomize` and SHALL pass
the repository policy checks (`make check`).

The base SHALL NOT hard-code a namespace, so each instance hub's overlay sets the
instance namespace in which the prober runs.

The base SHALL declare:

1. a Deployment that runs the control-plane image in its probe mode (OBS-PRB-10)
   with a restricted pod security context (`runAsNonRoot`, drop `ALL`
   capabilities), consistent with the project "Restricted SecurityContext on all
   containers" convention;
2. a ServiceAccount with a projected service-account token volume whose audience
   is a placeholder the overlay sets to the instance realm issuer (for example
   `https://<host>/realms/hypershell`), and whose token lifetime is at most 10
   minutes (`expirationSeconds: 600`, the Kubernetes minimum), so the prober can
   present that token to Keycloak (OBS-PRB-06);
3. a ConfigMap carrying the prober configuration (probe interval, per-probe
   timeout, eligibility grace window, journey interval, production instances, `HYPERSHELL_PROBE_AUTH_MODE`,
   and the remaining Keycloak authentication settings) defined in OBS-PRB-06,
   OBS-PRB-08, and OBS-PRB-13, with `HYPERSHELL_PROBE_AUTH_MODE` defaulting to `client-assertion`;
4. a Service that exposes the metrics port the instance hub's Prometheus scrapes
   (OBS-PRB-07); and
5. readiness and liveness probes for the prober container.

The Kustomize base SHALL NOT embed environment-specific secrets or the Keycloak
realm wiring; that configuration is realized by hypershell-gitops (OBS-PRB-06 and
the Non-Goals below).

#### Scenario: OBS-PRB-11.01 -- Prober base renders and passes policy checks

- GIVEN the prober Kustomize base in this repository
- WHEN `kustomize build` renders the base and the repository policy checks run
- THEN the base SHALL render a Deployment, ServiceAccount, ConfigMap, and Service
  for the prober
- AND the render SHALL pass the repository policy checks

#### Scenario: OBS-PRB-11.02 -- Prober Deployment uses a restricted security context and a projected token

- GIVEN the rendered prober Deployment
- WHEN its pod template is inspected
- THEN the container SHALL set `runAsNonRoot` and drop `ALL` capabilities
- AND the pod SHALL mount a projected service-account token volume with a
  configurable audience and a lifetime of at most 10 minutes for the Keycloak
  authentication (OBS-PRB-06)

#### Scenario: OBS-PRB-11.03 -- Base renders without a hard-coded namespace

- GIVEN the prober Kustomize base in this repository
- WHEN `kustomize build` renders the base
- THEN the rendered objects SHALL NOT fix a namespace
- AND each instance hub's overlay SHALL set the instance namespace

### Requirement: OBS-PRB-12 -- TLS Posture Probe Reports Quantum-Safe Key Exchange

The prober SHALL measure the TLS posture of each public endpoint it is
configured to watch, so operators can see which endpoints use quantum-safe key
exchange (Red Hat Product Security Standard PSS.PQC.07.01 and 07.02). Each probe
cycle SHALL complete one TLS handshake with:

1. each production instance (OBS-PRB-04),
2. each extra endpoint in the TLS target list (configuration, OBS-PRB-08), and
3. the gateway ingress of each managed cluster, through one eligible gateway on
   that cluster (OBS-PRB-02). The prober SHALL choose the eligible gateway with
   the lowest gateway id, so the choice is stable between cycles.

The handshake SHALL verify the server certificate with the system trust store
and SHALL use the runtime's default key-exchange groups, cipher suites, and TLS
versions. It SHALL NOT pin any of them, so a server that supports a
quantum-safe group can select it. A key exchange is quantum-safe when the
negotiated group includes ML-KEM (FIPS 203), for example `X25519MLKEM768`.

The prober SHALL export these series on the metrics endpoint (OBS-PRB-07):

| Series | Type | Labels | Meaning |
|---|---|---|---|
| `hypershell_probe_tls_handshake_total` | counter | `kind`, `target`, `result` | One increment per handshake; `result` is `success` or `failure`. |
| `hypershell_probe_tls_quantum_safe` | gauge | `kind`, `target` | `1` when the last handshake negotiated an ML-KEM group, `0` when it negotiated a classical group. |
| `hypershell_probe_tls_info` | gauge, always `1` | `kind`, `target`, `tls_version`, `key_exchange`, `cert_key` | What the last handshake negotiated. |

`kind` is `api`, `endpoint`, or `gateway`. `target` is the endpoint's
`host:port`, or the managed cluster name for `gateway`. Cardinality is bounded by
the configured targets and the managed cluster count. After a failed handshake,
the prober SHALL remove the target's `quantum_safe` and `info` series, so a stale
value never outlives a failed measurement. When a managed cluster has no
eligible gateway, the prober SHALL remove that cluster's series.

#### Scenario: OBS-PRB-12.01 -- Quantum-safe endpoint reports 1

- GIVEN an endpoint whose TLS server supports `X25519MLKEM768`
- WHEN the TLS posture probe runs
- THEN `hypershell_probe_tls_quantum_safe` for that target SHALL be `1`
- AND `hypershell_probe_tls_info` SHALL report `key_exchange="X25519MLKEM768"`

#### Scenario: OBS-PRB-12.02 -- Classical endpoint reports 0

- GIVEN an endpoint whose TLS server supports only classical groups
- WHEN the TLS posture probe runs
- THEN `hypershell_probe_tls_quantum_safe` for that target SHALL be `0`

#### Scenario: OBS-PRB-12.03 -- Failed handshake is counted and clears the posture

- GIVEN an endpoint whose certificate does not verify, or that does not answer
- WHEN the TLS posture probe runs
- THEN `hypershell_probe_tls_handshake_total` SHALL increment with `result="failure"`
- AND the target SHALL have no `quantum_safe` or `info` series

#### Scenario: OBS-PRB-12.04 -- Gateway ingress is measured once per managed cluster

- GIVEN two eligible gateways on one managed cluster
- WHEN the TLS posture probe runs
- THEN the prober SHALL complete one handshake for that cluster, through the
  gateway with the lowest gateway id
- AND the `target` label SHALL be the managed cluster name

#### Scenario: OBS-PRB-12.05 -- A new negotiation replaces the old info series

- GIVEN a target whose last handshake negotiated `X25519`
- WHEN the next handshake negotiates `X25519MLKEM768`
- THEN only one `hypershell_probe_tls_info` series SHALL exist for the target

### Requirement: OBS-PRB-13 -- Read-Only Journey Probes on Canary Gateways

The prober SHALL run read-only **journey probes**. Each journey is one fixed
`GET` request that a user makes on a gateway. The prober SHALL run these
journeys:

| Journey (`journey` label) | Request | Read path it exercises |
| --- | --- | --- |
| `gateway_access` | `GET /api/hypershell/v1/gateways/{gateway_id}/access` | The gateway access list ([`gateway-access-management.spec.md`](./gateway-access-management.spec.md) GTW-ACC-03), including the identity directory and the gateway's workspace service on its ManagedCluster |
| `gateway_service_accounts` | `GET /api/hypershell/v1/gateways/{gateway_id}/service_accounts` | The gateway service-account list ([`openshell-gateway-service-accounts.spec.md`](./openshell-gateway-service-accounts.spec.md), REST API Contract), including the Keycloak admin API |

The prober SHALL send each journey request with the endpoint's default list
parameters, through the same public HyperShell API endpoint from which it lists
gateways (OBS-PRB-01), with its access token (OBS-PRB-06). The prober SHALL NOT
run any journey that creates, changes, or deletes a resource.

**Canary gateways.** For each registered ManagedCluster, the prober SHALL choose
one canary gateway: of the gateways attributed to that ManagedCluster (their
`cluster_id` resolves to it, consistent with
[`gateway-managed-cluster-attribution.spec.md`](./gateway-managed-cluster-attribution.spec.md)),
whose `phase` is `Running` and whose `deleted_at` is unset, the gateway with the
oldest `created_at`. When two such gateways have the same `created_at`, the
prober SHALL choose the one with the lowest gateway id. The oldest gateway covers
long-lived gateways with older stored state, and one canary per ManagedCluster
covers the read path to each ManagedCluster.

- A ManagedCluster with no `Running` gateway that is not being deleted SHALL have
  no canary, and the prober SHALL record no journey result for it.
- A gateway attributed to `managed_cluster="unknown"` (OBS-PRB-02) SHALL NOT be a
  canary.
- The prober SHALL compute the canary set again from a new list of gateways and
  ManagedClusters at the start of every journey cycle.
- When the prober cannot list the gateways or the ManagedClusters at the start of
  a journey cycle, it SHALL record no journey result for that cycle. The API
  availability probe (OBS-PRB-04) measures that outage.

**Cadence and timeout.** In each journey cycle, the prober SHALL send one request
for each journey to each canary gateway. Journey cycles SHALL start once per
journey interval:

| Setting | Values | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `HYPERSHELL_PROBE_JOURNEY_INTERVAL` | A duration (for example `60s`) longer than `HYPERSHELL_PROBE_TIMEOUT` | No | `60s` | The time between the starts of two journey cycles |

Each journey request SHALL use the per-probe timeout (`HYPERSHELL_PROBE_TIMEOUT`,
default 10 seconds, OBS-PRB-08). The prober SHALL refuse to start, with a
configuration error, when the journey interval is not longer than the per-probe
timeout. Journey requests SHALL run concurrently with the bounded worker count
of OBS-PRB-08, so a slow canary does not delay the other canaries beyond the
journey interval.

**Result.** The prober SHALL classify each journey probe exactly once:

| Outcome of the journey request | `result` |
| --- | --- |
| An HTTP `2xx` status | `success` |
| An HTTP `404` status, when the canary gateway no longer exists (see below) | `skipped` |
| Any other HTTP status, including `5xx`, `401`, and `403`; a `404` for a canary gateway that still exists; a timeout; a transport failure; or no access token from Keycloak | `failure` |

A `401` or `403` SHALL be a `failure`, unlike the API availability probe
(OBS-PRB-04): the prober's identity is authorized for these reads (SEC-RBAC-29),
so a refusal means the read path a user depends on is broken.

A `404` means the canary gateway was deleted after the prober listed it, or that
the read path refused the prober without disclosing the gateway. On a `404`, the
prober SHALL read the canary gateway once
(`GET /api/hypershell/v1/gateways/{gateway_id}`). When that read returns `404`,
or returns the gateway with `deleted_at` set, the journey result SHALL be
`skipped`, and the prober SHALL NOT send that journey to that gateway again in the
same cycle. When that read returns the gateway without `deleted_at`, or fails, the
journey result SHALL be `failure`.

**Metrics.** The prober SHALL export these series on the metrics endpoint
(OBS-PRB-07):

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `hypershell_probe_journey_total` | counter | `journey`, `result`, `managed_cluster`, `gateway_id` | One increment per journey probe. `result` is `success`, `failure`, or `skipped` |
| `hypershell_probe_journey_duration_seconds` | histogram, buckets `0.1`, `0.25`, `0.5`, `1`, `2`, `5`, `10` | `journey`, `managed_cluster` | The time from the start of the journey request to its response or its timeout, for each journey probe that sent its request and is classified `success` or `failure` |

`managed_cluster` is the name of the canary's ManagedCluster, and `gateway_id` is
the canary's gateway id. The series SHALL carry no other gateway identifier, no
user identity, and no request or response content. When a gateway stops being the
canary of its ManagedCluster, the prober SHALL remove that gateway's
`hypershell_probe_journey_total` series by the end of the next journey cycle, so
the series count stays bounded by the ManagedCluster count. When a ManagedCluster
no longer has a canary, including when it is removed from the registry, the
prober SHALL remove its `hypershell_probe_journey_duration_seconds` series by the
end of the next journey cycle.

**Privacy.** The access list contains user identities, and the service-account
list contains service-account metadata. The prober SHALL discard each journey
response body without parsing it. It SHALL NOT log, store, cache, or export any
part of a journey response body, and SHALL NOT put any part of it in an error
message. For each journey probe the prober SHALL record only the journey, the
canary's ManagedCluster and gateway id, the HTTP status, the duration, and the
result.

Because the prober does not parse the body, a `2xx` response that reports a
degraded dependency (for example `workspace_visibility.status` `unavailable`,
GTW-ACC-17) is recorded as `success`. A journey measures that the read path
answers, not the completeness of its answer.

**Traffic class.** Journey requests carry the prober's access token, whose `azp`
is the prober's Keycloak client (OBS-PRB-06). The API server SHALL classify them
as `synthetic`
([`service-level-indicators.spec.md`](./service-level-indicators.spec.md)
OBS-SLI-11), so they do not count in the user API latency and user API
availability indicators.

#### Scenario: OBS-PRB-13.01 -- The canary of a ManagedCluster is its oldest Running gateway

- GIVEN ManagedCluster `hyp0-spoke0` has gateway `g-a` created on 2026-01-10 in
  phase `Degraded`, gateway `g-b` created on 2026-02-01 in phase `Running`, and
  gateway `g-c` created on 2026-03-01 in phase `Running`
- AND ManagedCluster `hyp0-spoke1` has one gateway `g-d` in phase `Running`
- WHEN the prober computes the canary set
- THEN the canary of `hyp0-spoke0` SHALL be `g-b`
- AND the canary of `hyp0-spoke1` SHALL be `g-d`
- AND the prober SHALL send each journey once to `g-b` and once to `g-d` in the
  cycle, and to no other gateway

#### Scenario: OBS-PRB-13.02 -- Gateways that are not Running, or are being deleted, are not canaries

- GIVEN ManagedCluster `hyp0-spoke0` has only gateways in phase `Provisioning`,
  `Degraded`, or `Failed`, and one `Running` gateway whose `deleted_at` is set
- WHEN the prober computes the canary set
- THEN `hyp0-spoke0` SHALL have no canary
- AND the prober SHALL record no journey result for `hyp0-spoke0`

#### Scenario: OBS-PRB-13.03 -- The canary set is computed again each cycle

- GIVEN `g-b` was the canary of `hyp0-spoke0` in the previous journey cycle
- AND `g-b` was deleted, so `g-c` is now the oldest `Running` gateway on
  `hyp0-spoke0`
- WHEN the next journey cycle starts
- THEN the canary of `hyp0-spoke0` SHALL be `g-c`
- AND by the end of that cycle the prober SHALL no longer export
  `hypershell_probe_journey_total` series with `gateway_id="g-b"`

#### Scenario: OBS-PRB-13.04 -- A 2xx response is a success

- GIVEN the canary `g-b` on `hyp0-spoke0`
- WHEN its access list returns HTTP `200`
- THEN the prober SHALL increment
  `hypershell_probe_journey_total{journey="gateway_access",result="success",managed_cluster="hyp0-spoke0",gateway_id="g-b"}`
- AND it SHALL record one observation in
  `hypershell_probe_journey_duration_seconds{journey="gateway_access",managed_cluster="hyp0-spoke0"}`

#### Scenario: OBS-PRB-13.05 -- A 5xx response is a failure

- GIVEN a canary gateway
- WHEN its service-account list returns HTTP `503`
- THEN the prober SHALL record a `gateway_service_accounts` journey probe with
  `result="failure"`

#### Scenario: OBS-PRB-13.06 -- A 401 or 403 response is a failure

- GIVEN a canary gateway
- WHEN its access list returns HTTP `401`, or HTTP `403`
- THEN the prober SHALL record a `gateway_access` journey probe with
  `result="failure"`

#### Scenario: OBS-PRB-13.07 -- A timeout is a failure

- GIVEN a canary gateway whose service-account list does not answer within the
  per-probe timeout
- WHEN the prober runs the `gateway_service_accounts` journey
- THEN the prober SHALL record a journey probe with `result="failure"`
- AND the prober SHALL record the per-probe timeout as the duration observation

#### Scenario: OBS-PRB-13.08 -- A 404 for a deleted canary is skipped

- GIVEN the prober chose `g-b` as a canary
- AND `g-b` was deleted after the prober listed the gateways
- WHEN the access list of `g-b` returns HTTP `404`
- AND the read of `g-b` returns HTTP `404`
- THEN the prober SHALL record a `gateway_access` journey probe with
  `result="skipped"`
- AND it SHALL NOT send the `gateway_access` journey to `g-b` again in that cycle
- AND it SHALL record no duration observation for that probe

#### Scenario: OBS-PRB-13.09 -- A 404 for a canary that still exists is a failure

- GIVEN the canary `g-b` exists and is not being deleted
- WHEN the access list of `g-b` returns HTTP `404`
- AND the read of `g-b` returns the gateway without `deleted_at`
- THEN the prober SHALL record a `gateway_access` journey probe with
  `result="failure"`

#### Scenario: OBS-PRB-13.10 -- No journey response body is logged

- GIVEN a canary gateway whose access list contains the usernames and email
  addresses of the gateway's users
- WHEN the prober runs the `gateway_access` journey and the request succeeds or
  fails
- THEN no prober log line, error message, metric label, or stored value SHALL
  contain any part of the response body
- AND the prober SHALL record only the journey, the ManagedCluster, the gateway
  id, the HTTP status, the duration, and the result

#### Scenario: OBS-PRB-13.11 -- Journey requests are synthetic traffic

- GIVEN the API server's synthetic client list contains the prober's Keycloak
  client
- WHEN the API server serves a journey request that carries the prober's access
  token
- THEN the request's `http.server.request.duration` sample SHALL carry
  `hypershell.caller.class` `synthetic` (OBS-SLI-11)
- AND the request SHALL NOT count in the user API latency or user API
  availability indicators

#### Scenario: OBS-PRB-13.12 -- Journey interval not longer than the timeout is refused

- GIVEN `HYPERSHELL_PROBE_JOURNEY_INTERVAL` is `10s` and `HYPERSHELL_PROBE_TIMEOUT`
  is `10s`
- WHEN the prober starts
- THEN it SHALL exit with a configuration error that names
  `HYPERSHELL_PROBE_JOURNEY_INTERVAL`

## Non-Goals

- Service Level Objective recording rules, burn-rate alerts, response-label
  routing, the worst-gateways dashboard panel, and the quantum readiness
  dashboard for OBS-PRB-12. These live in the platform
  GitOps repository and consume the counters defined here.
- A deep gateway probe that checks the gateway database or the gateway Keycloak
  client directly (explicitly out of scope in the parent initiative). The journey
  probes (OBS-PRB-13) reach their dependencies only through public HyperShell API
  reads.
- A web-console page-load probe. It needs a browser or the console backend.
- Synthetic create, update, or delete journeys on canary gateways. They need an
  identity with write authority, which the read-only prober identity
  (SEC-RBAC-29) does not have.
- The alerts and dashboard panels that consume the journey series (OBS-PRB-13).
  They live in the platform GitOps repository.
- A heartbeat that detects a broken alert path (an open question in the parent
  initiative).
- The specific Keycloak realm wiring for either authentication mode (OBS-PRB-06):
  for `client-assertion`, the realm role `fleet:reader`, the `kubernetes` identity
  provider, and the confidential `hypershell-prober` client with its federated-JWT
  authenticator; for `token-exchange`, the federation grant. All of this is
  realized by GitOps configuration in hypershell-gitops.
- Deploying the prober base on each instance hub, wiring the scrape, the
  missing-prober-metrics page, and the Service Level Objective rules. These live in
  the platform GitOps repository (hypershell-gitops) and consume the base and the
  counters defined here.
- Replacing the in-pod API request SLI in
  [`api-reliability-metrics.spec.md`](./api-reliability-metrics.spec.md); the
  prober complements it, it does not replace it.
- Moving the control plane off its static OIDC client secret to tokenless
  identity (a parent-initiative follow-up after this prober identity design).
