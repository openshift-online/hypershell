# Watch Stream Heartbeats

**ID prefix:** CTRL-WHB
**Status:** Draft
**Applies to:** the shared `EventType` in `components/api-server/proto/hypershell/v1/common.proto`, the `Watch*` gRPC handlers in `components/api-server/plugins/`, and every API server watch consumer in `components/control-plane/`
**Related:** `control-plane.spec.md` (CTRL-CORE-02 gRPC Watch Streams, CTRL-CORE-07 Watch Stream Liveness), `watch-delete-events.spec.md` (CTRL-WDEL), `managed-cluster-registration.spec.md` (PLAT-CLUS-10 Watch Stream Caller Binding)

## Purpose

The control plane holds long-lived gRPC watch streams to the API server, one or
more per resource Kind. Many of these streams are quiet for long periods: a
`RoleBinding`, `CITrust`, or `ManagedCluster` stream sends a frame only when a
record changes. The control plane runs an idle watchdog on each stream
(CTRL-CORE-07) so a stream that stays open but stops delivering is torn down
and re-seeded. Without a liveness signal from the server, the watchdog cannot
tell a quiet, healthy stream from a stalled one.

This specification defines a server-sent heartbeat frame on the watch streams.
A client asks for heartbeats when it opens a stream. The API server then sends a
small heartbeat frame whenever the stream has been quiet for a configured
interval. The control plane counts each heartbeat as stream activity for its
idle watchdog and does not treat it as a resource event. A quiet, healthy stream
then stays open, and a stream whose server loop or send path has stopped still
goes silent and is reconnected by the watchdog.

## Requirements

### Requirement: CTRL-WHB-01 -- Heartbeat Frame on the Watch Wire Contract

The shared `EventType` enum in `common.proto` SHALL define
`EVENT_TYPE_HEARTBEAT = 4`, next to `EVENT_TYPE_CREATED`, `EVENT_TYPE_UPDATED`,
and `EVENT_TYPE_DELETED`.

A heartbeat frame SHALL be a normal response message of the stream's own RPC
with `type` set to `EVENT_TYPE_HEARTBEAT`, an empty `resource_id`, and the
resource field unset. A heartbeat frame SHALL carry no resource state and SHALL
NOT describe a change to any resource.

Heartbeats apply to every API server `Watch*` RPC whose response message
carries the shared `EventType` in a `type` field:

| Service RPC | Response resource field |
|-------------|-------------------------|
| `WatchAgentRuntimes` | `agent_runtime` |
| `WatchAgentWorkspaces` | `agent_workspace` |
| `WatchCIProviders` | `ci_provider` |
| `WatchCITrusts` | `ci_trust` |
| `WatchGateways` | `gateway` |
| `WatchImportedPlatformServiceAccounts` | `account` |
| `WatchInferenceRoutes` | `inference_route` |
| `WatchManagedClusters` | `managed_cluster` |
| `WatchPlatformGatewayPolicies` | `platform_gateway_policy` |
| `WatchProviderBindings` | `provider_binding` |
| `WatchProviderSpecs` | `provider_spec` |
| `WatchRepositories` | `repository` |
| `WatchRoleBindings` | `role_binding` |
| `WatchSandboxTemplates` | `sandbox_template` |
| `WatchSecretSources` | `secret_source` |
| `WatchWorkspaceMemberships` | `workspace_membership` |

A new `Watch*` RPC whose response carries the shared `EventType` SHALL support
heartbeats the same way. `WatchPlatformPolicySettings` streams settings
snapshots and its response has no `type` field, so it does not carry heartbeat
frames.

#### Scenario: CTRL-WHB-01.01 -- Heartbeat frame shape

- GIVEN a client has opened `WatchRoleBindings` and asked for heartbeats (CTRL-WHB-02)
- WHEN the API server sends a heartbeat on that stream
- THEN the client SHALL receive a `WatchRoleBindingsResponse` with `type = EVENT_TYPE_HEARTBEAT`
- AND `resource_id` SHALL be empty
- AND `role_binding` SHALL be unset

#### Scenario: CTRL-WHB-01.02 -- Every typed watch RPC supports heartbeats

- GIVEN the list of API server `Watch*` RPCs whose response carries the shared `EventType`
- WHEN a client opens any of them and asks for heartbeats on a quiet stream
- THEN each stream SHALL deliver heartbeat frames as defined in CTRL-WHB-03

### Requirement: CTRL-WHB-02 -- Clients Opt In to Heartbeats

A client SHALL ask for heartbeats by sending the gRPC request metadata entry
`x-hypershell-watch-heartbeat: 1` when it opens a watch stream. The API server
SHALL send heartbeat frames on a stream only when the stream's incoming metadata
carries that entry with the value `1`. On a stream without the entry, or with
any other value, the API server SHALL send only resource events, exactly as it
does without this feature.

The opt-in is part of the permanent watch contract, not a rollout workaround.
The `Watch*` RPCs serve callers that upgrade on their own schedule: spoke
control planes on remote clusters and any future gRPC client. A client
built before `EVENT_TYPE_HEARTBEAT` existed cannot interpret a heartbeat frame,
so the API server sends heartbeats only to a client that states it understands
them.

The opt-in metadata SHALL NOT change authentication, authorization, the
`cluster_id` caller binding (`managed-cluster-registration.spec.md`,
PLAT-CLUS-10), the initial replay, or which resource events the stream
delivers.

#### Scenario: CTRL-WHB-02.01 -- Opted-in stream receives heartbeats

- GIVEN `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` is `2m` on the API server
- AND a client opens `WatchManagedClusters` with the metadata entry `x-hypershell-watch-heartbeat: 1`
- WHEN no `ManagedCluster` changes for 10 minutes
- THEN the client SHALL receive heartbeat frames on the stream during that time
- AND the stream SHALL stay open

#### Scenario: CTRL-WHB-02.02 -- Stream without the opt-in receives no heartbeats

- GIVEN `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` is `2m` on the API server
- AND a client opens `WatchManagedClusters` without the `x-hypershell-watch-heartbeat` metadata entry
- WHEN no `ManagedCluster` changes for 10 minutes
- THEN the client SHALL receive no frame with `type = EVENT_TYPE_HEARTBEAT`
- AND every frame it receives SHALL be a resource event, as before this feature

#### Scenario: CTRL-WHB-02.03 -- Opt-in does not change the delivered events

- GIVEN a control plane registered as `cluster_id: X` opens `WatchGateways` with `cluster_id: X` and the opt-in metadata entry
- WHEN gateways on clusters `X` and `Y` change
- THEN the stream SHALL deliver the same gateway events it delivers without the opt-in (only gateways of cluster `X`)
- AND heartbeat frames SHALL be the only extra frames on the stream

### Requirement: CTRL-WHB-03 -- Heartbeat Cadence

On an opted-in stream, while the heartbeat interval is positive
(CTRL-WHB-05), the API server SHALL send a heartbeat frame when it has sent no
frame on that stream for one heartbeat period. Each heartbeat period SHALL be
the configured interval with a random jitter of up to 10% of the interval in
either direction, chosen again for each period, so that streams opened at the
same time do not send heartbeats at the same time.

The heartbeat timer SHALL start when the stream opens. Every frame the
API server sends on the stream SHALL restart the timer: a replay event, a live
resource event, or a heartbeat. A stream that delivers resource events more
often than the heartbeat interval therefore carries no heartbeat frames.

Heartbeat frames SHALL NOT delay, drop, or reorder resource events. Resource
events on a stream SHALL reach the client in the same order as without
heartbeats.

When the API server cannot send a heartbeat frame, it SHALL end the stream with
an error, as it does for a failed resource event send.

#### Scenario: CTRL-WHB-03.01 -- Quiet stream receives heartbeats at the interval

- GIVEN `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` is `2m`
- AND an opted-in `WatchCITrusts` stream has sent its last frame at time `T`
- WHEN no `CITrust` changes after `T`
- THEN the API server SHALL send a heartbeat frame between `T + 1m48s` and `T + 2m12s`
- AND it SHALL keep sending one heartbeat frame per jittered period while the stream stays quiet

#### Scenario: CTRL-WHB-03.02 -- Resource events restart the heartbeat timer

- GIVEN `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` is `2m`
- AND an opted-in `WatchGateways` stream
- WHEN a gateway event is sent on the stream every 60 seconds
- THEN the stream SHALL carry no heartbeat frame while those events continue
- AND each gateway event SHALL reach the client in the order the API server sent it

#### Scenario: CTRL-WHB-03.03 -- Heartbeats between events keep event order

- GIVEN an opted-in `WatchAgentRuntimes` stream that sends events `E1` and `E2` with a quiet period longer than the heartbeat interval between them
- WHEN the client reads the stream
- THEN it SHALL receive `E1`, then one or more heartbeat frames, then `E2`

#### Scenario: CTRL-WHB-03.04 -- Failed heartbeat send ends the stream

- GIVEN an opted-in stream whose client connection is gone
- WHEN the API server fails to send a heartbeat frame
- THEN the API server SHALL end the stream with an error and release its event broker subscription

### Requirement: CTRL-WHB-04 -- Heartbeats Do No Resource Work

Sending a heartbeat frame SHALL NOT query PostgreSQL, publish to or read from
the event broker, run a `cluster_id` scope lookup, or load any resource. A
heartbeat costs one small frame on an existing stream.

The API server SHALL send heartbeat frames from the same stream loop that
receives events from the event broker and sends resource events. A heartbeat
therefore shows that the stream's server loop and its send path are still
running, not only that the shared HTTP/2 connection is up.

#### Scenario: CTRL-WHB-04.01 -- Heartbeat runs no database query

- GIVEN an opted-in `WatchRoleBindings` stream with a `cluster_id` filter
- WHEN the API server sends a heartbeat frame on the stream
- THEN it SHALL run no database query and no `cluster_id` scope lookup for that frame

#### Scenario: CTRL-WHB-04.02 -- A blocked stream loop sends no heartbeats

- GIVEN an opted-in stream whose server loop is blocked and cannot send frames
- WHEN the heartbeat interval elapses
- THEN the API server SHALL send no heartbeat frame on that stream
- AND the client's idle watchdog SHALL detect the silence (`control-plane.spec.md`, CTRL-CORE-07)

### Requirement: CTRL-WHB-05 -- Heartbeat Interval Setting

The API server SHALL read the heartbeat interval from the optional environment
variable `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL`:

| Setting | Required | Accepted values | Default |
|---------|----------|-----------------|---------|
| `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` | No | A Go duration string that is `0` or positive (for example `90s`, `2m`) | `2m` |

- When the variable is not set, the interval SHALL be `2m`.
- A positive value SHALL be the heartbeat interval for every opted-in stream.
- `0` SHALL turn heartbeats off: the API server SHALL send no heartbeat frames,
  also on opted-in streams.
- A negative value, or a value that is not a valid Go duration, SHALL stop the
  API server at startup with a configuration error that names
  `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` and the rejected value.

An operator SHOULD set the interval to at most half of the control plane's
`HYPERSHELL_WATCH_IDLE_TIMEOUT` (CTRL-CORE-07), so a heartbeat reaches the
control plane well before its idle watchdog fires. The defaults meet this rule:
a `2m` heartbeat interval against a `10m` idle timeout.

#### Scenario: CTRL-WHB-05.01 -- Default interval

- GIVEN `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` is not set
- WHEN the API server starts
- THEN it SHALL send heartbeats on opted-in streams with a `2m` interval

#### Scenario: CTRL-WHB-05.02 -- Zero turns heartbeats off

- GIVEN `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL=0`
- WHEN a client opens an opted-in watch stream and no resource changes
- THEN the API server SHALL send no heartbeat frame on the stream

#### Scenario: CTRL-WHB-05.03 -- Invalid value stops startup

- GIVEN `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL=-30s` or `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL=often`
- WHEN the API server starts
- THEN it SHALL exit with a configuration error that names `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` and the rejected value

### Requirement: CTRL-WHB-06 -- Control Plane Asks for Heartbeats on Every Typed Watch

The control plane SHALL send the opt-in metadata entry
`x-hypershell-watch-heartbeat: 1` (CTRL-WHB-02) on every watch stream it opens
to the API server whose response carries the shared `EventType`. This includes
the watches in `internal/watcher` (`WatchManagedClusters`, `WatchRepositories`,
`WatchGateways`, `WatchRoleBindings`, `WatchAgentRuntimes`, `WatchCIProviders`,
`WatchCITrusts`), the `WatchImportedPlatformServiceAccounts` watches of the
PlatformServiceAccount identity reconciler and its not-configured reporter, and
the `WatchPlatformGatewayPolicies` watch of the policy bundle reconciler. A
watch the control plane adds later SHALL send the entry too.

The entry SHALL be added to the stream's outgoing metadata together with the
existing per-RPC bearer token (CTRL-CORE-02); it SHALL NOT replace or change
other metadata.

#### Scenario: CTRL-WHB-06.01 -- Watch streams carry the opt-in metadata

- GIVEN a control plane that opens its watch streams to the API server
- WHEN the API server reads the incoming metadata of each typed watch stream
- THEN each stream SHALL carry `x-hypershell-watch-heartbeat: 1`
- AND each stream SHALL still carry the control plane's bearer token

### Requirement: CTRL-WHB-07 -- Control Plane Treats Heartbeats as Liveness Only

When a control-plane watch consumer receives a frame with
`type = EVENT_TYPE_HEARTBEAT`, it SHALL:

- count the frame as stream activity and reset the stream's idle watchdog
  (CTRL-CORE-07), where the stream has one;
- not pass the frame to a resource handler, queue a reconcile, trigger a
  reconcile nudge or resync, or change any cache or desired-state map;
- not count the frame as a resource event in reconcile or watch metrics;
- log the frame at most at `DEBUG` level.

The idle watchdog stays on (CTRL-CORE-07). A stream that delivers neither
events nor heartbeats for the idle interval SHALL still be cancelled and
reconnected.

#### Scenario: CTRL-WHB-07.01 -- Heartbeats keep a quiet stream open

- GIVEN `HYPERSHELL_WATCH_IDLE_TIMEOUT` is `10m` on the control plane
- AND the API server sends heartbeats every `2m` on the control plane's opted-in `WatchRoleBindings` stream
- WHEN no `RoleBinding` changes for 30 minutes
- THEN the control plane SHALL NOT cancel or reconnect the stream
- AND it SHALL call the RoleBinding handler zero times for the heartbeat frames
- AND it SHALL log no `INFO` or `WARN` record about the heartbeat frames or about an idle stream

#### Scenario: CTRL-WHB-07.02 -- Silent stream is still reconnected

- GIVEN `HYPERSHELL_WATCH_IDLE_TIMEOUT` is `10m` on the control plane
- AND an opted-in watch stream that delivers neither events nor heartbeats
- WHEN 10 minutes pass with no frame
- THEN the control plane SHALL cancel the stream attempt, reconnect with backoff, and re-run its seed or resync (CTRL-CORE-07.02)

#### Scenario: CTRL-WHB-07.03 -- Heartbeat does not trigger a policy reconcile

- GIVEN the policy bundle reconciler holds an opted-in `WatchPlatformGatewayPolicies` stream
- WHEN it receives a heartbeat frame
- THEN it SHALL NOT nudge or run a policy bundle reconcile for that frame

#### Scenario: CTRL-WHB-07.04 -- Heartbeat does not change PlatformServiceAccount desired state

- GIVEN the PlatformServiceAccount identity reconciler holds an opted-in `WatchImportedPlatformServiceAccounts` stream
- WHEN it receives a heartbeat frame
- THEN its desired-state map, deleted set, and change sequence SHALL stay unchanged

#### Scenario: CTRL-WHB-07.05 -- Opted-in stream to an API server that sends no heartbeats

Source: spec-review resolved gap on issue #1540, from CTRL-CORE-07,
CTRL-CORE-07.02, and CTRL-WHB-02.

- GIVEN `HYPERSHELL_WATCH_IDLE_TIMEOUT` is `10m` on the control plane
- AND the control plane opens its watch streams with `x-hypershell-watch-heartbeat: 1`
- AND the API server sends no heartbeat frames, because it was built before this specification or runs with `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL=0`
- WHEN a stream delivers no frame for 10 minutes
- THEN the idle watchdog SHALL cancel the stream attempt, reconnect with backoff, and re-run its seed or resync (CTRL-CORE-07.02)
- AND the control plane SHALL behave exactly as it did before this specification

### Requirement: CTRL-WHB-08 -- Unknown Event Types Are Skipped

A control-plane watch consumer SHALL handle `EVENT_TYPE_CREATED`,
`EVENT_TYPE_UPDATED`, `EVENT_TYPE_DELETED`, and `EVENT_TYPE_HEARTBEAT` as
defined in this specification and in `control-plane.spec.md`. For a frame with
any other `type`, including `EVENT_TYPE_UNSPECIFIED` and values the consumer
does not know, the consumer SHALL:

- reset the stream's idle watchdog, where the stream has one, because the frame
  shows that the stream is alive;
- skip the frame without passing it to a resource handler or changing any
  cache or desired-state map;
- log a `WARN` record that names the watched Kind, the numeric `type` value,
  and the `resource_id`.

A consumer SHALL NOT map an unknown `type` to a create, update, or delete.

#### Scenario: CTRL-WHB-08.01 -- Unknown event type is skipped with a warning

- GIVEN a control-plane `WatchManagedClusters` stream
- WHEN it receives a frame with `type = 9`, which the control plane does not know
- THEN the control plane SHALL NOT call the ManagedCluster handler for the frame
- AND it SHALL log a `WARN` record with Kind `ManagedCluster`, type `9`, and the frame's `resource_id`
- AND it SHALL keep reading the same stream

#### Scenario: CTRL-WHB-08.02 -- Unspecified event type is not treated as a create

- GIVEN a control-plane `WatchGateways` stream
- WHEN it receives a frame with `type = EVENT_TYPE_UNSPECIFIED` and a gateway payload
- THEN the control plane SHALL NOT queue a reconcile for that gateway because of the frame
- AND it SHALL log a `WARN` record for the frame

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| A new `EventType` value instead of a new message or a `oneof` | Every typed watch response already carries the shared `EventType`. One enum value adds heartbeats to all of them with no change to the 16 response messages and no new generated types per Kind. |
| Opt-in request metadata instead of a request field | One metadata entry works the same on all 16 RPCs, needs no change to each request message, and is ignored by an API server that does not know it. |
| Opt-in is permanent | Watch clients (remote spokes and future gRPC callers) upgrade on their own schedule. An older client decodes `EVENT_TYPE_HEARTBEAT` as an unknown value and, before CTRL-WHB-08, treated it as a create with an empty resource. Sending heartbeats only to clients that ask for them keeps the wire contract safe for every client version. |
| Server heartbeat plus client idle watchdog, not removal of the watchdog | HTTP/2 keepalive probes only the shared connection. The watchdog detects one stream that stays open but stops delivering. Heartbeats let the watchdog tell a quiet stream from a stalled one, so both stay. |
| Heartbeat sent from the stream loop | A heartbeat from a separate goroutine would prove only that a timer runs. Sending it from the loop that also sends events shows that the loop and its send path still run. |
| Heartbeats do not prove that the event broker still publishes | A broker that stops publishing to a subscription that is still open is not visible to the stream loop. Seed on reconnect and the periodic resyncs (CTRL-CORE-08, CTRL-CORE-20, CTRL-CORE-21) remain the recovery path for missed events. |
| Jitter of up to 10% per period | Streams opened at the same time (for example after a controller restart) would otherwise send heartbeats in step. Jitter spreads them with no effect on correctness. |
| `2m` default, at most half of the idle timeout | Against the `10m` default idle timeout, a `2m` interval allows several missed heartbeats before the watchdog fires, and costs one small frame per quiet stream every two minutes. |
| `WatchPlatformPolicySettings` has no heartbeats | Its response is a settings snapshot with no `type` field. Adding heartbeats would need a different frame shape, and its consumer has no idle watchdog. |
