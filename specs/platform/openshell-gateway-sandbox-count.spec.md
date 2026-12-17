# OpenShell Gateway Active Sandbox Count

**Date:** 2026-08-18
**Status:** Active

## Purpose

This spec defines how the HyperShell control plane derives, maintains, and
surfaces the number of active agent sandboxes running against a Gateway. The
count is published on the Gateway as the read-only `active_sandbox_count` field
so operators can see how many running sessions a gateway is serving (for example,
in the main gateways table and in the delete-confirmation dialog) before they act
on it.

The count is maintained **event-driven** from a control-plane watch on sandbox
pods, rather than by repeatedly LISTing every pod in every gateway namespace. It
increments as sandbox pods become active and decrements as they leave active or
are deleted, and it self-heals by periodically reconciling the stored value to
the truth held in the control plane's in-memory watch cache. This gives an
accurate count without a costly, repeated full-namespace poll of Kubernetes.

This spec is a sub-spec of [`control-plane.spec.md`](./control-plane.spec.md).
It owns the `active_sandbox_count` mechanism. The
delete-confirmation warning that consumes this count is defined in
[`openshell-gateway-namespace-gc.spec.md`](./openshell-gateway-namespace-gc.spec.md)
(§ Surface Active Sandbox Count Before Deletion). Namespace assignment and
provisioning mechanics are defined in
[`openshell-gateway.spec.md`](./openshell-gateway.spec.md).

This spec also owns the **sandbox ownership rule** (OSG-SBX-08): the rule that
maps the namespace of a sandbox to the gateway namespace that owns it. Every
control-plane sandbox observation uses this one rule: the active count in this
spec, the attention counts
([`gateway-sandbox-attention-status.spec.md`](./gateway-sandbox-attention-status.spec.md)),
and the provisioned, ready, and lifetime metrics
([`control-plane-observability.spec.md`](./control-plane-observability.spec.md)
OBS-CPL-13).

## Domain Vocabulary

- **Active sandbox** - an agent sandbox pod in the `Running` or `Pending` phase.
  Sandbox pods are created by the upstream OpenShell gateway (via the
  agent-sandbox controller), not by this control plane, and are identified by the
  `agents.x-k8s.io/sandbox-name-hash` label the agent-sandbox controller stamps on
  them.
- **Gateway namespace** - the Kubernetes namespace a gateway's workloads run in.
  Its name is API-assigned at Gateway creation and is prefixed `openshell-`. The
  API assigns the shape `openshell-{id-suffix}`, where `{id-suffix}` is 16
  lowercase hexadecimal characters (OSG-CORE-18). In `shared` workspace mode the
  gateway's sandboxes also run in this namespace.
- **Workspace namespace** - a namespace that the OpenShell Kubernetes driver
  creates for one workspace of a `managed` mode gateway, named
  `openshell-{id-suffix}-{workspace}` (OSG-CORE-18). The gateway's sandboxes run
  in its workspace namespaces.
- **Owning gateway namespace** - the gateway namespace that a sandbox namespace
  belongs to, as resolved by the sandbox ownership rule (OSG-SBX-08). A sandbox
  is attributed to a Gateway solely by the namespace it runs in; sandboxes carry
  no back-reference to the Gateway.
- **`active_sandbox_count`** - the read-only Gateway field carrying the number of
  active sandboxes most recently observed in that gateway's namespace and in all
  of its workspace namespaces. It is an advisory recent value, not a real-time
  guarantee.
- **Sandbox pod watch** - the control plane's informer over sandbox pods in
  managed gateway namespaces. Its in-memory cache (lister) is the source of truth
  for both the incremental adjustments and the periodic self-heal, so neither
  path needs to poll the Kubernetes API in steady state.

## Requirements

### Requirement: OSG-SBX-01 -- Event-Driven Active Sandbox Accounting

The control plane SHALL maintain each Gateway's `active_sandbox_count` from a
watch on sandbox pods in that gateway's namespace. When a sandbox pod becomes
active (enters `Running` or `Pending`), the control plane SHALL increment the
owning Gateway's count; when a sandbox pod leaves the active set (terminates,
fails, or is deleted), it SHALL decrement the count. A pod that transitions
between two active phases (for example `Pending` to `Running`) SHALL NOT change
the count. In steady state the control plane SHALL NOT depend on a periodic
full-namespace pod LIST to keep the count current.

A Gateway provisioned in `managed` workspace mode runs its sandbox pods in
per-workspace namespaces (`openshell-{gateway_id}-{workspace}`, see
[`openshell-gateway.spec.md`](./openshell-gateway.spec.md) "OSG-CORE-18 -- Gateway
Workspace Mode") rather than the Gateway's own namespace. A sandbox pod in such a
namespace SHALL be attributed to its owning gateway namespace by the sandbox
ownership rule (OSG-SBX-08), for both event-driven deltas and the periodic
self-heal, so the count is mode-independent.

#### Scenario: OSG-SBX-01.01 -- Sandbox pod becomes active

- GIVEN a Gateway whose `active_sandbox_count` is 2
- WHEN a new sandbox pod in that gateway's namespace enters `Pending` or `Running`
- THEN the control plane SHALL report `active_sandbox_count = 3` on the Gateway

#### Scenario: OSG-SBX-01.02 -- Sandbox pod is deleted

- GIVEN a Gateway whose `active_sandbox_count` is 3
- WHEN one of its active sandbox pods terminates or is deleted
- THEN the control plane SHALL report `active_sandbox_count = 2` on the Gateway

#### Scenario: OSG-SBX-01.03 -- Active-to-active transition does not double-count

- GIVEN an active sandbox pod already counted for its Gateway
- WHEN that pod transitions from `Pending` to `Running`
- THEN the control plane SHALL NOT change the Gateway's `active_sandbox_count`

#### Scenario: OSG-SBX-01.04 -- Non-sandbox pod is ignored

- GIVEN a pod in a gateway namespace that does not carry a sandbox label
- WHEN that pod is created, changes phase, or is deleted
- THEN the control plane SHALL NOT change any Gateway's `active_sandbox_count`

#### Scenario: OSG-SBX-01.05 -- Managed-mode sandbox pod is attributed to its gateway

- GIVEN a Gateway in `managed` workspace mode whose namespace is
  `openshell-{id-suffix}`
- WHEN a sandbox pod in `openshell-{id-suffix}-{workspace}` becomes active
- THEN the control plane SHALL increment that Gateway's
  `active_sandbox_count`

### Requirement: OSG-SBX-02 -- Atomic, Non-Negative Updates

Sandbox count adjustments SHALL be applied atomically at the source of truth (the
API server database) so that concurrent adjustments do not lose updates. The
stored count SHALL NOT go below zero, and an unset (NULL) count SHALL be treated
as zero for the purpose of an adjustment.

#### Scenario: OSG-SBX-02.01 -- Concurrent increments do not lose updates

- GIVEN a Gateway whose `active_sandbox_count` is 0
- WHEN two sandbox pods become active at nearly the same time, each applying a +1
  adjustment
- THEN the resulting `active_sandbox_count` SHALL be 2, not 1

#### Scenario: OSG-SBX-02.02 -- Count floors at zero

- GIVEN a Gateway whose `active_sandbox_count` is 0 (or unset)
- WHEN a decrement adjustment is applied (for example from a duplicate delete
  event)
- THEN the stored `active_sandbox_count` SHALL remain 0 and SHALL NOT go negative

### Requirement: OSG-SBX-03 -- Convergence and Self-Heal

The control plane SHALL periodically reconcile each Gateway's stored
`active_sandbox_count` to the number of active sandbox pods observed for that
gateway in its in-memory watch cache, correcting drift caused by missed events or
a control-plane restart. This reconciliation SHALL read the watch cache rather
than poll the Kubernetes API. Because it sets the count to an observed absolute
value, it SHALL be the mechanism that recovers an accurate count after a restart,
without requiring any intervening sandbox create or delete.

#### Scenario: OSG-SBX-03.01 -- Count converges after a control-plane restart

- GIVEN a gateway namespace with N active sandbox pods
- AND the control plane restarts, losing any in-flight incremental state
- WHEN the control plane's sandbox pod watch has synced and the periodic
  reconciliation runs
- THEN it SHALL set the Gateway's `active_sandbox_count` to N without any
  intervening sandbox create or delete event

#### Scenario: OSG-SBX-03.02 -- Drift from a missed event is corrected

- GIVEN a Gateway whose stored `active_sandbox_count` has drifted from the actual
  number of active sandbox pods (for example an event was missed)
- WHEN the periodic reconciliation runs against the watch cache
- THEN it SHALL set the Gateway's `active_sandbox_count` to the observed number of
  active sandbox pods

### Requirement: OSG-SBX-04 -- Control-Plane-Owned, Read-Only Surfacing

`active_sandbox_count` SHALL be owned and written only by the control plane. It
SHALL be read-only over the REST API (OpenAPI `readOnly`), SHALL be excluded from
the Gateway patch request, and SHALL be written only over the control plane's
gRPC path. A client SHALL NOT be able to set or alter the count.

#### Scenario: OSG-SBX-04.01 -- REST client cannot modify the count

- GIVEN a Gateway with a reported `active_sandbox_count`
- WHEN a client submits a REST update or patch that attempts to set
  `active_sandbox_count`
- THEN the API server SHALL NOT change the stored count from that request

### Requirement: OSG-SBX-05 -- Console Surfaces the Count in the Gateways Table

The web console SHALL display `active_sandbox_count` as a column in the main
gateways table, adjacent to the gateway name, so an operator can see the active
sandbox load of every gateway at a glance. The value SHALL be presented as an
advisory recent count. When the count is not available for a gateway (unset), the
console SHALL render the localized **Unknown** value (the shared missing-value
text defined in `specs/web-console/patterns/foundations/content-and-data.md`)
rather than a misleading zero or a blank cell. The count is missing data, not a
value hidden by authorization, so "Not available" does not apply. (Source: the
missing-value table in `content-and-data.md` and WEB-I18N-01, recorded as a
resolved gap in the issue #1353 spec review.)

#### Scenario: OSG-SBX-05.01 -- Count shown in the gateways table

- GIVEN a Gateway reporting `active_sandbox_count = 3`
- WHEN the gateways table is rendered in the console
- THEN the row for that gateway SHALL show `3` in the active sandboxes column,
  adjacent to the gateway name

#### Scenario: OSG-SBX-05.02 -- Unknown count shows a fallback

- GIVEN a Gateway whose `active_sandbox_count` has not been reported (unset)
- WHEN the gateways table is rendered
- THEN the active sandboxes cell SHALL show the localized `Unknown` value, not
  `0` and not a bare hyphen

### Requirement: OSG-SBX-06 -- Advisory Semantics

The reported `active_sandbox_count` reflects the control plane's most recent
observation and MAY lag real time; consumers SHALL treat it as an advisory recent
count, not a real-time guarantee. The count SHALL NOT gate any backend decision,
including gateway deletion or namespace deletion (see
[`openshell-gateway-namespace-gc.spec.md`](./openshell-gateway-namespace-gc.spec.md)).
It surfaces load to operators; it never blocks an action.

#### Scenario: OSG-SBX-06.01 -- Count never blocks deletion

- GIVEN a Gateway reporting a non-zero `active_sandbox_count`
- WHEN the gateway (and its namespace) is deleted
- THEN the deletion SHALL proceed regardless of the reported count, which is used
  only to warn the operator beforehand

### Requirement: OSG-SBX-07 -- Operational Dashboard Fleet Aggregate

The API server SHALL expose a Prometheus gauge `hypershell_gateways_active_sandboxes_total` that sums `active_sandbox_count` across all gateways on each scrape. The operational dashboard loads this fleet-wide total through BFF `GET /api/metrics/gateway-sandboxes` (`web-console/operational-dashboard.spec.md` WEB-OPS-06). Optional 24-hour hourly and 7-day daily fleet totals for trend sparklines in the usage summary are defined in `platform/gateway-sandbox-active-trends.spec.md`. This aggregate is dashboard-operator scoped and is independent of per-gateway RBAC visibility on the gateway collection table.

#### Scenario: OSG-SBX-07.01 -- Fleet sandbox gauge reflects database sum

- GIVEN three gateways report `active_sandbox_count` values of `2`, `0`, and `3`
- WHEN Prometheus scrapes the API server `/metrics` endpoint
- THEN `hypershell_gateways_active_sandboxes_total` SHALL report `5`

### Requirement: OSG-SBX-08 -- Sandbox Ownership by Namespace

The control plane SHALL resolve the owning gateway namespace of a sandbox from
the namespace that the sandbox (its pod or its Sandbox custom resource) is in:

| Sandbox namespace | Owning gateway namespace |
| --- | --- |
| A gateway namespace that this control-plane instance manages | That namespace |
| `openshell-{id-suffix}-{workspace}`, where `{id-suffix}` is exactly 16 lowercase hexadecimal characters and `openshell-{id-suffix}` is a gateway namespace that this instance manages | `openshell-{id-suffix}` |
| Any other namespace | None |

The `openshell-{id-suffix}` shape is the shape of an API-assigned gateway
namespace and of the `gateway_id` that the control plane sets for `managed` mode
(OSG-CORE-18). A gateway's sandboxes are the sandboxes in its gateway namespace
and in all of its workspace namespaces. This is true in both `shared` and
`managed` workspace modes.

Every control-plane sandbox observation SHALL use this rule: the active count
(OSG-SBX-01, OSG-SBX-03), the attention counts (OBS-SBXA-01 to OBS-SBXA-05), and
the provisioned, ready, and lifetime metrics (OBS-CPL-13). A workspace namespace
whose owning gateway namespace does not exist on the cluster is an orphaned
workspace namespace (OBS-SBXA-01). A workspace namespace whose owning gateway
namespace exists but is managed by another HyperShell instance belongs to that
other instance; this control plane SHALL NOT count its sandboxes.

#### Scenario: OSG-SBX-08.01 -- Workspace namespace resolves to its gateway namespace

- GIVEN this control plane manages gateway namespace `openshell-e51b8e35dd7241ce`
- WHEN the control plane observes a sandbox in `openshell-e51b8e35dd7241ce-default`
- THEN the owning gateway namespace SHALL be `openshell-e51b8e35dd7241ce`

#### Scenario: OSG-SBX-08.02 -- Gateway namespace owns its own sandboxes

- GIVEN this control plane manages gateway namespace `openshell-ef4a6f126afad10a` in `shared` mode
- WHEN the control plane observes a sandbox in `openshell-ef4a6f126afad10a`
- THEN the owning gateway namespace SHALL be `openshell-ef4a6f126afad10a`

#### Scenario: OSG-SBX-08.03 -- Other namespaces have no owner

- GIVEN namespaces `kube-system`, `openshell-abc-default`, and `openshell-E51B8E35DD7241CE-default`
- WHEN the control plane resolves their owning gateway namespaces
- THEN none of them SHALL have an owning gateway namespace

#### Scenario: OSG-SBX-08.04 -- Another instance's workspace namespace is not counted

- GIVEN gateway namespace `openshell-48016ed2d57dc5ac` exists and is managed by another HyperShell instance
- WHEN this control plane observes a sandbox in `openshell-48016ed2d57dc5ac-default`
- THEN this control plane SHALL NOT count that sandbox in any of its sandbox observations

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| Maintain the count from a sandbox pod watch, not a periodic full-namespace LIST | A repeated LIST of every pod in every gateway namespace on a fixed cadence is a costly poll of Kubernetes that scales with the fleet. A single informer over sandbox pods delivers create/update/delete events and keeps a local cache, so the count stays current without repeatedly asking the API server. |
| Event source is a control-plane watch, not a controller callback | The agent-sandbox controller that creates sandbox pods is upstream (`kubernetes-sigs/agent-sandbox`) and cannot call the HyperShell API. The only reliable, in-house signal for sandbox lifecycle is a control-plane watch on the pods it can already observe. |
| Attribute sandboxes to a Gateway by namespace | Sandbox pods carry no back-reference to their Gateway; the gateway namespace (`openshell-<id>`) is the sole, deterministic linkage, set at Gateway creation. A workspace namespace (`openshell-<id>-<workspace>`) contains the same `<id>`, so one ownership rule (OSG-SBX-08) covers both workspace modes. |
| One ownership rule for every sandbox observation | The active count, the attention counts, and the provisioned, ready, and lifetime metrics describe the same sandboxes. If each one picked its own namespace set, the dashboards would show different numbers for the same gateway. |
| Count active as `Running` or `Pending` pods | This preserves the existing meaning of `active_sandbox_count` and matches what an operator cares about before a disruptive action: sessions that are up or coming up. |
| Adjust the count atomically at the source of truth, floored at zero | Increments and decrements arrive concurrently from independent pod events; a read-modify-write would lose updates. An atomic adjustment with a zero floor keeps the stored value correct and never negative even under duplicate or out-of-order events. |
| Self-heal by reconciling to the watch cache, not by polling | Incremental deltas can drift after a missed event or a restart. Periodically setting the count to the absolute number observed in the in-memory cache converges it to the truth without reintroducing a Kubernetes poll. |
| Keep the field control-plane-owned and read-only | The count is an observed fact about cluster state, not user intent; only the control plane observes it, so only the control plane writes it. |
