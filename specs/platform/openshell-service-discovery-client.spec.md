# OpenShell Service Discovery Client Specification

**Date:** 2026-12-11
**Status:** Draft
**Issue:** [#1127](https://github.com/openshift-online/hypershell/issues/1127) (slice B)
**Related:** [`agent-workspace-gateway-api.spec.md`](./agent-workspace-gateway-api.spec.md) (the control plane's other consumer of OpenShell's existing gRPC API, and the session discipline this follows, AGT-WSP-01), [`control-plane.spec.md`](./control-plane.spec.md) (the loops that will consume the discovery sync), [`openshell-gateway-tls.spec.md`](./openshell-gateway-tls.spec.md) (the gateway's own CA and the client-certificate path, OSG-TLS-05), [`openshell-gateway-routing.spec.md`](./openshell-gateway-routing.spec.md) (gateway-mediated routing, which the discovery-driven ingress path complements)

## Purpose

OpenShell supervisors advertise the sandbox services they expose through the
gateway's `openshell.v1.ServiceDiscovery` gRPC API: `GetServiceRouteSnapshot`
returns one authoritative replacement view of the installed routes and
`WatchServiceRoutes` streams replacement views until the gateway ends the bounded
watch. HyperShell consumes that API to reconcile the advertised hostnames into
ingress objects and to mirror them for the fleet console.

This specification owns the client half: the vendored contract, the snapshot and
watch client, the workspace scope it selects, the bounded-watch semantics the
consumer depends on, the certificate dial mode discovery authenticates with, and
the feature gate that keeps discovery off until it is enabled. It does not own
the sync loop (reconnect, relist, polling fallback, metrics), the ingress
reconciler, the database read model, or the console, which are later slices of
the same issue.

## Architecture

```
control plane (discovery consumer, later slice)
  |  openshellclient.Session (no bearer token; mTLS client certificate)
  v
OpenShell gateway  openshell.v1.ServiceDiscovery
  |  GetServiceRouteSnapshot(scope)      -> one replacement view
  |  WatchServiceRoutes(scope)           -> replacement views, then a bounded end
  v
supervisor application listener (route owner)
```

The proto contract is vendored from the OpenShell tag the gateway runs
(`OPENSHELL_VERSION`, `OPENSHELL_TAG`), so the client cannot drift from the
serving contract without the build noticing. Discovery authorizes a client
certificate with the `discovery` role rather than an OIDC bearer token, which is
why the client needs a certificate dial mode at all.

## Requirements

### Requirement: OSG-DISC-01 -- Vendored Contract and Generated Client

`components/control-plane/internal/openshellclient/proto/` SHALL vendor the six
OpenShell protos it compiles - `openshell.proto`, `datamodel.proto`,
`options.proto`, `sandbox.proto`, `extension.proto` and
`gateway_interceptor.proto` - from the tag named by `OPENSHELL_VERSION`, and
`gen/` SHALL be the committed `buf generate` output for them, so the client
compiles against the same contract the pinned gateway serves. A re-vendor SHALL
apply exactly two transforms to each upstream file and nothing else: insert
`option go_package` naming the `gen/<alias>v1` package immediately after the
`package` line, and replace every em dash (U+2014) with `-` (the repository's
forbidden-terms rule). Plugin versions SHALL be pinned to the versions recorded
in the committed generated headers so a re-vendor shows the contract diff and no
version churn.

Vendoring SHALL be documented in
[`skills/tooling/update-openshell/SKILL.md`](../../skills/tooling/update-openshell/SKILL.md)
so a pin bump re-vendors the protos instead of silently leaving the client behind
the gateway.

**Verification:** Inspection -- no automated check compares the vendored protos
to upstream; the transform is mechanical, documented, and reviewed as part of the
pin bump, while the generated client's use of the contract is covered by the
tests below.

#### Scenario: OSG-DISC-01.01 -- The pinned contract carries ServiceDiscovery

- GIVEN the protos are vendored from `OPENSHELL_VERSION`
- WHEN the generated client is built
- THEN the generated `openshellv1` package SHALL expose the `ServiceDiscovery`
  client with `GetServiceRouteSnapshot` and `WatchServiceRoutes`
- AND the vendored `openshell.proto` SHALL declare `service ServiceDiscovery`

#### Scenario: OSG-DISC-01.02 -- Only the two mechanical transforms differ

- GIVEN an upstream proto file at the pinned tag
- WHEN it is vendored
- THEN the only differences SHALL be the inserted `option go_package` line and
  em dashes replaced with `-`
- AND no other line SHALL be edited by hand

### Requirement: OSG-DISC-02 -- Snapshot and Watch Client

The client SHALL expose the discovery API as a snapshot call that returns the
gateway's replacement view for a scope and a watch call that returns the stream
of replacement views for the same scope. Both SHALL be methods on the gateway
session, SHALL carry the session's bearer credential when the session
authenticated with one, and SHALL wrap a gateway error with the scope it was
asked for so a failure names the workspace selection. The snapshot call SHALL
return the gateway's `ServiceRouteSnapshot` including its opaque `revision`
equality token.

#### Scenario: OSG-DISC-02.01 -- Snapshot returns the replacement view

- GIVEN a gateway serving one route for a workspace
- WHEN the client reads a snapshot for that workspace
- THEN the returned snapshot SHALL carry the route's hostname, supervisor
  endpoint and revision unchanged

#### Scenario: OSG-DISC-02.02 -- Watch delivers every replacement

- GIVEN a gateway that sends three replacement views and then ends the stream
- WHEN the client consumes the watch
- THEN it SHALL deliver the three views in order and then report the clean end of
  stream

#### Scenario: OSG-DISC-02.03 -- Bearer sessions carry their credential

- GIVEN a session that authenticated with a bearer token
- WHEN it calls either discovery RPC
- THEN the call SHALL carry `authorization: Bearer <token>` metadata

### Requirement: OSG-DISC-03 -- Workspace Scope Selection

Every discovery call SHALL select exactly one explicit workspace, or all active
workspaces with the explicit `all_workspaces` selector. An omitted or blank
selection SHALL be rejected by the client before any RPC is sent, because
discovery rejects an omitted selector and a rejected request must not look like
an empty result. The sync loop watches once per gateway with `all_workspaces`
rather than once per workspace: one discovery grant covers the fleet's workspace
count, there is nothing to enumerate, and per-workspace watches would multiply
the gateway's bounded watch admission.

#### Scenario: OSG-DISC-03.01 -- A named workspace renders a workspace selector

- GIVEN a scope for the workspace `default`
- WHEN the client calls a discovery RPC
- THEN the request SHALL carry a `WorkspaceSelector.workspace` of `default`

#### Scenario: OSG-DISC-03.02 -- All workspaces renders the explicit selector

- GIVEN the all-workspaces scope
- WHEN the client calls a discovery RPC
- THEN the request SHALL carry the `WorkspaceSelector.all_workspaces` variant and
  no workspace name

#### Scenario: OSG-DISC-03.03 -- An omitted scope never reaches the gateway

- GIVEN a zero-value scope or a blank workspace name
- WHEN the client calls a discovery RPC
- THEN it SHALL return a caller error
- AND no RPC SHALL be sent to the gateway

### Requirement: OSG-DISC-04 -- Bounded Watch and Failure Semantics

A discovery watch is bounded by the gateway: it sends full replacement views and
then ends the stream after a short lifetime. The client SHALL surface that clean
end as an end of stream (`io.EOF`) distinct from any error, SHALL never treat a
discovery error as an empty replacement or as the end of the stream, and SHALL
return no snapshot when the snapshot call fails. The client SHALL NOT re-open a
watch or synthesize a snapshot behind the caller's back: reconnect, relist, retry
on a workspace-set change, and staleness expiry belong to the sync loop, which
owns the last known state.

#### Scenario: OSG-DISC-04.01 -- A clean end of stream is the end of a watch lifetime

- GIVEN a gateway that sends no further views and ends the watch
- WHEN the client receives from the stream
- THEN it SHALL report `io.EOF` so the caller relists

#### Scenario: OSG-DISC-04.02 -- A discovery failure is not an empty replacement

- GIVEN a gateway that fails a snapshot call, or ends a watch with an error such
  as `UNAVAILABLE: workspace set changed during discovery`
- WHEN the client surfaces the failure
- THEN the error SHALL be reported and SHALL NOT be `io.EOF`
- AND the client SHALL return no snapshot in place of the failure

### Requirement: OSG-DISC-05 -- Client Certificate Dial Mode

The client SHALL support dialing a gateway with a client certificate instead of
a bearer token, presenting a supplied client certificate and key and verifying
the gateway's serving certificate against a supplied CA. It SHALL require all
three pieces of material, SHALL fail closed when any is missing or malformed
rather than dialing without verification or without a certificate, and SHALL NOT
fall back to skipping server verification. A certificate-authenticated session
SHALL carry no bearer credential. Discovery uses this mode because the gateway
authorizes a certificate carrying the `discovery` role (OU=discovery) whose
fingerprint is listed in its discovery grants file; the certificate's mTLS
identity is the whole authorization.

#### Scenario: OSG-DISC-05.01 -- The certificate reaches a verifying gateway

- GIVEN a gateway that requires and verifies a client certificate against its CA
- WHEN the client dials with a certificate issued by that CA
- THEN the gateway SHALL see the presented certificate
- AND the discovery call SHALL succeed

#### Scenario: OSG-DISC-05.02 -- A CA mismatch is refused

- GIVEN a gateway whose serving certificate is issued by a CA the client was not
  given, or a client certificate issued by a CA the gateway does not trust
- WHEN the client dials and calls discovery
- THEN the handshake SHALL fail and no RPC SHALL reach the gateway

#### Scenario: OSG-DISC-05.03 -- Missing material fails closed

- GIVEN a dial without a client certificate, without a CA, or with a PEM that
  does not parse or does not match its key
- WHEN the client dials
- THEN it SHALL return an error and SHALL NOT open the connection

#### Scenario: OSG-DISC-05.04 -- No bearer credential on a certificate session

- GIVEN a session created by the certificate dial mode
- WHEN it calls discovery
- THEN the call SHALL carry no `authorization` metadata

### Requirement: OSG-DISC-06 -- Discovery Is Off By Default

The control plane SHALL expose one configuration switch for service discovery,
sourced from `HYPERSHELL_DISCOVERY_ENABLED` and defaulting to `false`. With the
switch off no gateway is dialed for discovery and every existing gateway path
(bearer-token sessions, provisioning, routing) is unchanged; enabling it is a
deployment configuration change, not a code change. The switch gates the sync
loop a later slice adds; the certificate the loop dials with is per gateway and
provisioned by the gateway reconciler, not controller-level configuration, so it
has no configuration path of its own.

#### Scenario: OSG-DISC-06.01 -- Unset means off

- GIVEN `HYPERSHELL_DISCOVERY_ENABLED` is unset
- WHEN the control plane loads its configuration
- THEN discovery SHALL be disabled

#### Scenario: OSG-DISC-06.02 -- Enabled by configuration only

- GIVEN `HYPERSHELL_DISCOVERY_ENABLED=true`
- WHEN the control plane loads its configuration
- THEN discovery SHALL be enabled
- AND no code change SHALL be needed to turn it on

#### Scenario: OSG-DISC-06.03 -- Existing bearer sessions are unchanged

- GIVEN a session created by the existing bearer dial mode
- WHEN it calls a gateway API
- THEN the call SHALL carry the session's bearer credential exactly as before
