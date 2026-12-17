# Platform Gateway Policy - Cedar admission rules enforced by gateway interceptors

**ID prefix:** PLAT-PGP

**Date:** 2026-11-20
**Status:** Draft
**Related:** [`data-model.spec.md`](./data-model.spec.md) (PlatformGatewayPolicy / PlatformPolicySettings / policy audit findings and per-gateway rollout data model, PLAT-DATA-28/29/30/35), [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (`platform-policy:admin` role SEC-RBAC-30, effective-policies and findings authorization SEC-RBAC-31, sidecar event authorization SEC-RBAC-32), [`control-plane.spec.md`](./control-plane.spec.md) (policy bundle reconcile and `ReportPolicyEvents` endpoint CTRL-CORE-22), [`openshell-gateway.spec.md`](./openshell-gateway.spec.md) (interceptor sidecar in the gateway pod OSG-CORE-19), [`openshell-gateway-helm-adoption.spec.md`](./openshell-gateway-helm-adoption.spec.md) (vendored-chart sidecar support OSG-HELM-06), [`generated-gateway-config-validation.spec.md`](./generated-gateway-config-validation.spec.md) (interceptor registration GTW-CFG-05), [`extension-api-openshell-api-mapping.spec.md`](./extension-api-openshell-api-mapping.spec.md) (AGT-EXT-06), [`hsctl-extension-commands.spec.md`](./hsctl-extension-commands.spec.md) (CLI-EXT-06), [`e2e-testing.spec.md`](./e2e-testing.spec.md) (enforcement canary short-mode and long-mode coverage E2E-CORE-49/50), [`../web-console/platform-policy-admin.spec.md`](../web-console/platform-policy-admin.spec.md) (admin control panel and Cedar editor WEB-PADM), [`../web-console/gateway-list-detail.spec.md`](../web-console/gateway-list-detail.spec.md) (read-only gateway Policies tab WEB-GLIS-26), [`../standards/control-plane/reconciliation-contract.spec.md`](../standards/control-plane/reconciliation-contract.spec.md) (STD-RCON idempotent reconcile), [`../standards/platform/api-conventions.spec.md`](../standards/platform/api-conventions.spec.md) (paginated sub-collections and server-computed summaries STD-API-01/02/03), [`gateway-deletion-finalization.spec.md`](./gateway-deletion-finalization.spec.md) (rollout entries deleted with their gateway GTW-DEL-11)

## Overview

A platform administrator sets rules for the sandboxes that users run on HyperShell
gateways: for example, require CPU and memory requests and limits and bound their
range. HyperShell expresses every such rule in one policy kind,
**PlatformGatewayPolicy**. A policy is a [Cedar](https://www.cedarpolicy.com/)
policy (one or more `forbid` statements) plus user-facing metadata: a message, a
documentation link, the target gateways, and an enforcement mode. Only a platform
administrator writes policies. A policy applies to all gateways or to a selected
set.

A HyperShell **policy interceptor** runs as a sidecar in each gateway pod and
enforces the applicable policies through the OpenShell gateway interceptor
contract. Policy changes reach every gateway in seconds and never restart a
gateway. A platform-wide toggle sets the minimum enforcement mode (`audit` or
`enforce`); a single policy MAY be enforced while the toggle is `audit`. Sandbox
resource defaults are fleet-wide configuration, set once on the api-server and
distributed to every control plane through `PlatformPolicySettings`.

This spec defines the behavior and security model of PlatformGatewayPolicy: the
policy language and its validation, the enforcement mode and defaults, the
enforcement architecture (interceptor packaging, static bindings, bundle
distribution, failure policy, evaluation, and denial text), the audit-finding
pipeline, the per-gateway rollout read surface, and the effective-policy read
surface. The data model lives in
[`data-model.spec.md`](./data-model.spec.md) (PLAT-DATA-28/29/30/35); the
authorization model lives in
[`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
(SEC-RBAC-30/31/32); this spec defers to both and restates only what a reader
needs in context.

Gateway owners cannot author policies, set defaults, or change enforcement in this
feature; they read the policies that apply to their gateway and that gateway's
audit findings. Cedar's forbid-overrides-permit model lets owner-authored policies
be added later without weakening a platform policy.

## Architecture

```
platform-policy:admin
  -> hsctl apply / web console -> API Server (PostgreSQL)
       - PlatformGatewayPolicy (Cedar + metadata)      write-time validation (shared cedar-go package)
       - PlatformPolicySettings.mode (audit|enforce)
                               │ gRPC watch (ext kinds + settings), periodic resync
                               ▼
                  Control Plane reconciler (per cluster)
                   builds a per-gateway policy bundle (revision hash, @id attribution,
                   enforced + audit-only sets, effective modes resolved)
                               │ update-or-create ConfigMap in the gateway namespace
                               ▼
                  hypershell-policy-bundle (ConfigMap, labeled with gateway id)
                               │ Kubernetes watch
                               ▼
   gateway pod ── gateway (OpenShell) ──unix socket──▶ policy interceptor sidecar
                   bound write RPCs                     (control-plane image, 2nd binary)
                   (modify_operation / validate /       - Kubernetes driver adapter + defaults
                    post_commit)                        - cedar-go evaluation of the bundle
                                                        - denial text, audit events
                               │ ReportPolicyEvents (projected SA token)
                               ▼
                  Control Plane ─ TokenReview + namespace check ─▶ API Server
                   (registered identity)                            policy_audit_findings,
                                                                    per-gateway rollout entries
```

The interceptor is a second binary built from `components/control-plane/cmd/` and
shipped in the existing control-plane image; no new image and no release-bundle
component are added (`bin/expand-hypershell-release` accepts only the api-server,
control-plane, and web-console components). The controller runs the sidecar with
its own image digest, read from its own Pod status, so the controller and the
sidecar always run the same build.

The policy bundle is a versioned contract between the control plane and the
sidecar. It travels as a labeled ConfigMap (not a CRD: the `deploy/gitops`
packages install no CRDs, and a CRD would need a separate install on every hub and
spoke). Because distribution is a ConfigMap written directly by the controller and
not a Helm value, the gateway reconciler's Helm generation gate
(`observed_generation == generation`) does not apply, and a policy change does not
restart the gateway.

## Requirements

### Requirement: PLAT-PGP-01 -- PlatformGatewayPolicy Kind

The platform SHALL provide one platform-scoped extension kind,
`PlatformGatewayPolicy`, whose data model is defined in
[`data-model.spec.md`](./data-model.spec.md) (PLAT-DATA-28). A policy SHALL carry:
`name` and `description` for identification; a `target` that is either `all`
gateways or a selector over gateway ids, with an explicit `exclude`
list; an `enforcementMode` of `audit` or `enforce`; a `userMessage` and a
`documentationUrl` shown to users; and `cedar` policy text of one or more `forbid`
statements. The API server SHALL authorize every create, update, and delete with
the `platform-policy:admin` role (or `platform:admin`), per
[`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
(SEC-RBAC-30); `gateway:creator`, `gateway:owner`, `gateway:admin`, and
`gateway:viewer` SHALL NOT author, edit, or change the mode of any policy.

A new policy SHALL start in `audit` regardless of the request, so that a policy
cannot reject any request until an administrator enforces it or the global toggle
is raised. The policy `status` SHALL carry the write-time validation result, the
rollout counts `status.rollout` (`applied`, `pending`, `unsupported`, and `total`,
computed by the server over live gateways, PLAT-PGP-22), and audit-finding counts
for the last 24 hours. Each targeted gateway's applied bundle revision and
condition (`Applied`, `Pending`, or `Unsupported`) SHALL be a per-gateway rollout
entry (PLAT-PGP-22) read through the policy's gateways sub-collection
(PLAT-PGP-23). The policy representation SHALL NOT embed per-gateway entries in
the list response, the get response, or the gRPC messages (STD-API-01).

#### Scenario: PLAT-PGP-01.01 -- Only the Policy Admin Role May Author

- GIVEN a caller without `platform-policy:admin` or `platform:admin`
- WHEN the caller creates, updates, or deletes a `PlatformGatewayPolicy`
- THEN the API server SHALL reject the write with 403
- AND a `gateway:owner` of a targeted gateway SHALL still be rejected with 403

#### Scenario: PLAT-PGP-01.02 -- New Policy Starts in Audit

- GIVEN a create request whose body sets `enforcementMode: enforce`
- WHEN the policy is created
- THEN the stored policy SHALL be in `audit`
- AND raising it to `enforce` SHALL require a later authorized mode change (PLAT-PGP-06)

#### Scenario: PLAT-PGP-01.03 -- Policy Representation Carries Counts, Not Per-Gateway Rows

- GIVEN a `target: all` policy and a fleet of 500 live gateways, each with a rollout entry
- WHEN a `platform-policy:admin` lists or gets the policy
- THEN `status.rollout` SHALL report the applied, pending, and unsupported counts and a `total` of 500
- AND the representation SHALL carry no per-gateway array, so its size is the same as with 5 gateways

---

### Requirement: PLAT-PGP-02 -- Allow-By-Default, Forbid-Only Semantics

Policy admission SHALL be allow-by-default and restrict-only. The interceptor SHALL
evaluate one built-in base `permit` statement together with the `forbid` statements
of every applicable policy. A request SHALL be allowed only when no `forbid`
statement matches it; adding a policy SHALL be able to reject more requests and
never to allow a request that another policy rejects. Policy text SHALL contain
only `forbid` statements; a `permit` written by an author SHALL be rejected at
write time (PLAT-PGP-04).

#### Scenario: PLAT-PGP-02.01 -- A Policy Can Only Narrow Admission

- GIVEN a gateway with no enforced policy, on which a request R is allowed
- WHEN an administrator enforces a new policy whose `forbid` does not match R
- THEN R SHALL still be allowed
- AND a request that the new policy's `forbid` matches SHALL now be rejected

#### Scenario: PLAT-PGP-02.02 -- One Policy Cannot Re-Allow What Another Forbids

- GIVEN two enforced policies, one of which forbids request R
- WHEN both are evaluated for R
- THEN R SHALL be rejected regardless of the other policy
- AND no policy text SHALL be able to express a `permit` that overrides the forbid

---

### Requirement: PLAT-PGP-03 -- Cedar Schema and Quantity Normalization

The platform SHALL define a versioned, driver-neutral Cedar schema. For v1 the
schema SHALL model: a principal `OpenShell::User` with `subject: String` and
`roles: Set<String>`; an action `OpenShell::Action::"CreateSandbox"`; a resource
`OpenShell::Gateway` with `id: String` and `name: String`; and a context with
`cpuRequestMillis`, `cpuLimitMillis`, `memoryRequestBytes`, `memoryLimitBytes`,
`gpuCount` (all `Long`), and `image` and `sandboxName` (`String`). A **driver
adapter** in the sidecar SHALL map an OpenShell request to this context after
defaults are applied, converting Kubernetes quantities (for example `500m`,
`16Gi`) to the integer units the schema names (millicores, bytes), because Cedar
has no quantity type. The schema version SHALL be carried in the policy bundle
(PLAT-PGP-12); a change to the OpenShell request shape SHALL require a new schema
version and a documented compatibility note.

The Cedar schema, the quantity normalization, the write-time default-request
check, and the display renderer SHALL live in one shared Go package used by the
api-server (validation), the control plane (bundle build), and the interceptor
(evaluation), so the three agree on one schema and one normalization.

#### Scenario: PLAT-PGP-03.01 -- Quantities Normalize to Schema Units

- GIVEN a `CreateSandbox` request with a CPU request of `500m` and a memory limit of `16Gi`
- WHEN the driver adapter builds the Cedar context
- THEN `context.cpuRequestMillis` SHALL be `500` and `context.memoryLimitBytes` SHALL be `17179869184`

#### Scenario: PLAT-PGP-03.02 -- One Shared Schema Package

- GIVEN the api-server validates a policy and the interceptor evaluates it
- WHEN both load the Cedar schema and normalize quantities
- THEN both SHALL use the same shared Go package and schema version
- AND a schema version mismatch between a bundle and a sidecar SHALL be reported, not silently evaluated

---

### Requirement: PLAT-PGP-04 -- Write-Time Validation

On create and update the API server SHALL validate `cedar` policy text, and the
control plane SHALL re-validate before it publishes a bundle. Validation SHALL
require all of the following, and SHALL reject the write with the Cedar
diagnostics otherwise:

1. The text parses and validates against the current Cedar schema (PLAT-PGP-03);
   unknown attributes and wrong types are rejected.
2. Every statement is a `forbid`; a `permit` is rejected.
3. The **default request** - the request that results when every fleet default
   (PLAT-PGP-08) is applied and no user value is set - is not forbidden by the
   policy; a policy that forbids the defaults would reject every sandbox that omits
   a value and SHALL be rejected.
4. Author-written statement annotations are rejected or overwritten; the control
   plane owns the `@id` annotation (PLAT-PGP-14).

#### Scenario: PLAT-PGP-04.01 -- Permit and Unknown Attribute Rejected

- GIVEN a policy whose text contains a `permit` statement or references an attribute the schema does not declare
- WHEN the API server validates the write
- THEN it SHALL reject the write with the Cedar diagnostic naming the offending statement or attribute

#### Scenario: PLAT-PGP-04.02 -- A Policy That Forbids the Defaults Is Rejected

- GIVEN fleet defaults of CPU request `500m` and the policy `forbid ... when { context.cpuRequestMillis < 600 }`
- WHEN the policy is validated
- THEN the write SHALL be rejected because the default request would be forbidden

---

### Requirement: PLAT-PGP-05 -- Cedar Library Capability and Fallback

The interceptor, the control plane, and the api-server SHALL evaluate and build
Cedar with [`cedar-go`](https://github.com/cedar-policy/cedar-go). The first task
of the enforcement work SHALL confirm that the pinned `cedar-go` release validates
policies against a schema (rejecting unknown attributes and type errors) with
usable diagnostics. When `cedar-go` schema validation is sufficient, the api-server
SHALL validate with `cedar-go`. When it is not, the api-server SHALL validate with
a Rust Cedar validator (for example a small validation binary added to the
api-server image), while interceptor evaluation stays on `cedar-go`; the decision
and its evidence SHALL be recorded in this spec. Whichever path is chosen,
write-time validation SHALL meet the contract of PLAT-PGP-04.

#### Scenario: PLAT-PGP-05.01 -- Validation Contract Holds Regardless of Library Path

- GIVEN either the `cedar-go` or the Rust validator path is selected
- WHEN a policy with an unknown attribute is submitted
- THEN the API server SHALL reject it with a diagnostic (PLAT-PGP-04)
- AND the interceptor SHALL evaluate accepted policies with `cedar-go`

---

### Requirement: PLAT-PGP-06 -- Enforcement Mode and Global Toggle

The platform SHALL hold a DB-backed, platform-wide singleton
`PlatformPolicySettings.mode` with value `audit` or `enforce`, default `audit`,
defined in [`data-model.spec.md`](./data-model.spec.md) (PLAT-DATA-29). The toggle
SHALL set the **minimum** enforcement mode. The **effective mode** of a policy
SHALL be the stricter of the global toggle and the policy's own `enforcementMode`:
when the toggle is `enforce`, every policy is enforced; when the toggle is `audit`,
only policies whose `enforcementMode` is `enforce` are enforced. Only
`platform-policy:admin` (or `platform:admin`) SHALL change the toggle or a policy
mode (SEC-RBAC-30). Each mode change SHALL be audit-logged (SEC-RBAC-12) and SHALL
require a confirmation that shows the last 24 hours of findings for the affected
scope.

#### Scenario: PLAT-PGP-06.01 -- Effective Mode Is the Stricter of the Two

- GIVEN the global toggle is `audit`
- WHEN a policy has `enforcementMode: enforce`
- THEN that policy SHALL be enforced and every `audit` policy SHALL remain audit-only
- AND raising the toggle to `enforce` SHALL make every policy enforced

#### Scenario: PLAT-PGP-06.02 -- Mode Change Is Authorized and Audited

- GIVEN a caller without `platform-policy:admin`
- WHEN the caller changes the toggle or a policy mode
- THEN the API server SHALL reject it with 403
- AND an authorized change SHALL be recorded in the audit log

---

### Requirement: PLAT-PGP-07 -- Strict Audit Changes Nothing

For a policy whose effective mode is audit, the interceptor SHALL change nothing
about the request: it SHALL add no denial, SHALL apply no patch on behalf of that
policy, and SHALL instead record what the policy would reject as an audit finding
(PLAT-PGP-15). Audit-only statements SHALL never contribute to denial text.

#### Scenario: PLAT-PGP-07.01 -- Audit-Only Policy Allows but Records

- GIVEN an audit-only policy whose `forbid` matches a `CreateSandbox` request
- WHEN the request is evaluated
- THEN the request SHALL be allowed
- AND a `would_reject` finding SHALL be recorded naming that policy

---

### Requirement: PLAT-PGP-08 -- Fleet Default Sandbox Resources

Sandbox resource defaults SHALL be fleet-wide configuration set in exactly one
place, the api-server Deployment, for example
`HYPERSHELL_POLICY_DEFAULT_CPU_REQUEST=500m`, `..._CPU_LIMIT=2`,
`..._MEMORY_REQUEST=1Gi`, `..._MEMORY_LIMIT=4Gi`. The controller SHALL NOT read
these variables. The api-server SHALL persist the **accepted** defaults with the
`PlatformPolicySettings` singleton and SHALL expose them as read-only,
server-populated fields of that resource (PLAT-DATA-29); write-time validation
(PLAT-PGP-04 rule 3), the editor dry run (PLAT-PGP-21), and the gateway read surface
(PLAT-PGP-19) SHALL use the accepted defaults. The control plane SHALL receive the
accepted defaults through the `PlatformPolicySettings` watch it already holds
(PLAT-PGP-12), SHALL validate bundles against them, and SHALL pass them to the
sidecar as environment variables. When the control plane has not received defaults,
it SHALL write no bundle and render no sidecar rather than use a built-in value, so
protected RPCs fail closed (PLAT-PGP-12). Defaults SHALL NOT be stored in a policy
and SHALL NOT be settable by a gateway owner or through the settings `PATCH`. The
sidecar SHALL add a default in `modify_operation` only when at least one policy that
is not built in is enforced on that gateway, or when the only enforced policies are
built in (the e2e canary, PLAT-PGP-20) and the sandbox name carries the canary's
reserved prefix; otherwise it SHALL change nothing and record a
`would_add_defaults` finding. A built-in release-check policy SHALL therefore never
change other sandboxes while the platform is otherwise in audit (PLAT-PGP-07). A change to a fleet default SHALL be checked against
every existing policy before rollout (the default-request check of PLAT-PGP-04): at
startup the api-server SHALL accept configured defaults that differ from the
accepted ones only when no policy whose effective mode is `enforce` forbids the new
default request; otherwise it SHALL keep serving the accepted defaults and SHALL
expose the refusal reason on `PlatformPolicySettings`.

A change to the accepted defaults SHALL roll the gateway pods. The **defaults hash**
is a stable hash of the normalized defaults (equivalent quantities such as `1` and
`1000m` hash the same). The control plane SHALL record the defaults and their hash
in every bundle (PLAT-PGP-12) and SHALL stamp the hash on the gateway pod template
as the annotation `hypershell.redhat.io/policy-defaults-hash` (OSG-CORE-19). When
the received hash changes, it SHALL re-drive every gateway it manages through the
gateway reconcile queue, and a converged gateway, including a `Running` one, whose
rendered hash differs SHALL pass the generation gate as drift and be re-rendered
with the new sidecar environment (CTRL-CORE-22). Concurrency SHALL stay bounded by
the existing gateway reconcile worker count. A gateway rendered before the hash
existed has no annotation and is re-rendered once. Between the bundle update and
the pod roll the sidecar's environment defaults are stale: the sidecar SHALL apply
the defaults carried by the bundle whenever their hash differs from the hash of its
environment defaults, and SHALL count each such call in the metric
`hypershell_policy_interceptor_defaults_hash_mismatch_total` and log the mismatch
once per bundle revision. It SHALL never inject defaults whose hash differs from
the bundle's. A bundle whose defaults hash does not match its defaults SHALL be
rejected.

#### Scenario: PLAT-PGP-08.01 -- Defaults Injected Only Under Enforcement

- GIVEN a gateway with at least one enforced policy and a `CreateSandbox` request that omits CPU request
- WHEN the interceptor runs `modify_operation`
- THEN it SHALL add the fleet default CPU request to the request
- AND on a gateway with no enforced policy it SHALL add nothing and record a `would_add_defaults` finding

#### Scenario: PLAT-PGP-08.02 -- A Defaults Change Inconsistent With a Policy Is Refused

- GIVEN accepted defaults with CPU request `700m` and an enforced policy that forbids `context.cpuRequestMillis < 600`
- WHEN an operator configures the default CPU request `500m` on the api-server and it restarts
- THEN the api-server SHALL refuse the defaults change because the new default request would be forbidden
- AND `PlatformPolicySettings` SHALL keep serving CPU request `700m` and SHALL name the forbidding policy in its refusal reason
- AND once no enforced policy forbids the configured defaults, the next start SHALL accept and persist them and clear the refusal reason

#### Scenario: PLAT-PGP-08.03 -- Defaults Are Configured Once and Distributed Through Settings

- GIVEN the api-server accepted fleet defaults with CPU request `700m`
- WHEN a control plane reconciles bundles and renders a gateway's interceptor sidecar
- THEN it SHALL validate the bundle against, and pass to the sidecar, the defaults carried by `PlatformPolicySettings`
- AND the controller Deployment SHALL carry no `HYPERSHELL_POLICY_DEFAULT_*` variables

#### Scenario: PLAT-PGP-08.04 -- A Defaults Change Rolls Running Gateways

- GIVEN a `Running`, converged gateway whose pod template carries the defaults hash of CPU request `500m`
- WHEN the control plane receives settings whose accepted CPU request is `700m`
- THEN it SHALL re-enqueue the gateway, and the reconcile SHALL pass the generation gate and re-render the gateway with sidecar environment `700m` and the new `hypershell.redhat.io/policy-defaults-hash`
- AND a gateway whose rendered hash already matches, including through an equivalent quantity, SHALL NOT be re-rendered

#### Scenario: PLAT-PGP-08.05 -- A Stale Sidecar Applies the Bundle's Defaults

- GIVEN a bundle carrying defaults with CPU request `700m` and a sidecar whose environment default is still `500m`
- WHEN the sidecar runs `modify_operation` on an enforced gateway for a request that omits CPU request
- THEN it SHALL add `700m` from the bundle and count the mismatch in `hypershell_policy_interceptor_defaults_hash_mismatch_total`
- AND when the hashes match it SHALL apply its environment defaults and count nothing

#### Scenario: PLAT-PGP-08.06 -- Added Defaults Are Recorded on the Sandbox

- GIVEN an enforced gateway and a `CreateSandbox` request that omits some resource values
- WHEN the interceptor adds fleet defaults in `modify_operation`
- THEN it SHALL also set the sandbox annotation `hypershell.redhat.io/policy-defaults-applied` to the added values as comma-separated `<section>.<key>=<value>` entries (for example `requests.cpu=500m,limits.memory=4Gi`)
- AND a client-supplied value for that annotation SHALL be replaced, so the annotation always reflects what the interceptor added
- AND a request that receives no defaults SHALL get no annotation patch

#### Scenario: PLAT-PGP-08.07 -- A Built-In Canary Does Not Turn On Defaults for Other Sandboxes

- GIVEN a gateway whose only enforced policy is the built-in `e2e-enforcement-canary`
- WHEN a sandbox named without the reserved `e2epol-` prefix is created without resources
- THEN the interceptor SHALL add no defaults and SHALL record a `would_add_defaults` finding
- AND a sandbox named with the reserved prefix SHALL receive the fleet defaults
- AND when a policy that is not built in is also enforced, every sandbox SHALL receive the fleet defaults

---

### Requirement: PLAT-PGP-09 -- Interceptor Packaging and Sidecar Identity

The policy interceptor SHALL be a second binary, `hypershell-policy-interceptor`,
built from `components/control-plane/cmd/` and shipped in the existing
control-plane image; no new container image and no release-bundle component SHALL
be added. The controller SHALL run the sidecar using its **own** image digest,
read from its own Pod status, so the controller and the interceptor always run the
same build and no image reference needs configuration. The controller SHALL pin
by digest only when the reported image ID names the same repository as its
container spec image; otherwise (a bare digest, or a placeholder repository such
as the `import-<date>` name containerd gives an image loaded from an archive) it
SHALL use the spec image unchanged. The sidecar SHALL run as a
native sidecar (an init container with `restartPolicy: Always`) in each gateway
pod, so it is ready before the gateway calls `Describe`. The gateway SHALL reach
the sidecar over a `unix://` socket on a pod-local `emptyDir`. The sidecar SHALL
verify the gateway JWT (`iss = openshell-gateway:<gateway_id>`) against the local
gateway JWKS and SHALL hold no HyperShell credentials for request evaluation.

#### Scenario: PLAT-PGP-09.01 -- Sidecar Shares the Controller Build

- GIVEN a control-plane release with a fixed image digest
- WHEN the controller renders the gateway pod
- THEN the policy interceptor sidecar SHALL use the controller's own image digest
- AND no separate interceptor image reference SHALL be configured

#### Scenario: PLAT-PGP-09.02 -- Gateway JWT Verified Over the Local Socket

- GIVEN the gateway calls the interceptor over the pod-local unix socket
- WHEN the request carries a gateway JWT
- THEN the sidecar SHALL verify it against the local gateway JWKS before evaluating
- AND SHALL reject a call whose JWT does not verify

#### Scenario: PLAT-PGP-09.03 -- Unpullable Image ID Falls Back to the Spec Image

- GIVEN the kubelet reports a controller image ID that is a bare digest, or whose
  repository differs from the controller's spec image (for example
  `docker.io/library/import-2026-11-26@sha256:...` for an archive-loaded image)
- WHEN the controller renders the gateway pod
- THEN the policy interceptor sidecar SHALL use the controller's spec image
- AND SHALL NOT use the image ID's repository

---

### Requirement: PLAT-PGP-10 -- Static Bindings, Dynamic Policies

The generated `gatewayConfig` SHALL register the interceptor once, with
`binding_policy = "exact"`, binding the fixed set of interceptable write RPCs with
fixed phases (GTW-CFG-05). Interceptor registration SHALL change only on an
OpenShell version bump, which restarts the gateway anyway; a policy change SHALL
never modify `gateway.toml`. The sidecar SHALL obtain the current policies from the
bundle (PLAT-PGP-12), not from registration.

#### Scenario: PLAT-PGP-10.01 -- Policy Change Does Not Touch gateway.toml

- GIVEN a gateway with the interceptor registered and a running sidecar
- WHEN an administrator edits a policy
- THEN `gateway.toml` SHALL be unchanged and the gateway SHALL NOT restart
- AND the new policy SHALL take effect through a new bundle revision (PLAT-PGP-12)

---

### Requirement: PLAT-PGP-11 -- Per-RPC Failure Policy

Each interceptor binding SHALL declare a failure policy. The create, start, resume,
attach, and policy-write RPCs SHALL bind `fail_closed`; the delete, stop, suspend,
revoke, reject, undo, and clear RPCs SHALL bind `fail_open`, so that an interceptor
outage never blocks cleanup. Supervisor-originated calls (for example `UpdateConfig`
and the policy-analysis RPC) SHALL stay fast and SHALL NOT break running sandboxes.
Every patch the interceptor returns SHALL be deterministic, because OpenShell
mutation replay re-runs interceptors on retries.

#### Scenario: PLAT-PGP-11.01 -- Fail Closed on Create, Fail Open on Delete

- GIVEN the interceptor sidecar is unavailable
- WHEN a `CreateSandbox` call is made
- THEN the gateway SHALL fail the create closed
- AND a `DeleteSandbox` call SHALL succeed (fail open)

#### Scenario: PLAT-PGP-11.02 -- Patches Are Deterministic Under Replay

- GIVEN the same `CreateSandbox` request evaluated twice by `modify_operation`
- WHEN OpenShell replays the mutation on retry
- THEN the interceptor SHALL return the same patch both times

---

### Requirement: PLAT-PGP-12 -- Policy Bundle Distribution

The api-server SHALL stream `PlatformGatewayPolicy` records and the
`PlatformPolicySettings` singleton (the toggle and the accepted fleet defaults,
PLAT-PGP-08) to the control plane over the existing gRPC watch,
with a periodic resync. The control plane SHALL build a per-gateway **policy
bundle** and write it as a ConfigMap (for example `hypershell-policy-bundle`) into
the gateway namespace with update-or-create, labeled with the gateway id and the
bundle schema version (CTRL-CORE-22). The bundle SHALL be a versioned contract
carrying: `schemaVersion`, `gatewayId`, `revision` (a hash of the resolved
content), the Cedar schema version, two Cedar policy sets with `@id` annotations
(an **enforced** set and an **audit-only** set, with effective modes already
resolved per PLAT-PGP-06), per policy the `name`, `userMessage`, and
`documentationUrl`, and the fleet defaults the bundle was validated against with
their defaults hash (PLAT-PGP-08). The sidecar SHALL watch the ConfigMap through the Kubernetes
API and apply a new revision within seconds without a gateway restart. When the
sidecar has no bundle, it SHALL fail closed on `fail_closed` RPCs (PLAT-PGP-11).
A new or rolled gateway SHALL NOT serve a `fail_closed` RPC before its current
bundle is loaded whenever the bundle can be built: the control plane SHALL write the
gateway's current bundle before the Helm install or upgrade that deploys or rolls
the sidecar, and SHALL retry the gateway reconcile instead of deploying when the
bundle cannot be built yet (CTRL-CORE-22); the sidecar SHALL read the bundle
ConfigMap once at startup, bounded by a short timeout, and load it before it reports
ready, which gates the gateway container's start (OSG-CORE-19). Readiness SHALL NOT
wait for a bundle that does not exist: an absent or unreadable ConfigMap is logged,
the sidecar becomes ready without a bundle, and `fail_closed` RPCs fail closed until
the watch delivers one, so `fail_open` RPCs keep working.

#### Scenario: PLAT-PGP-12.01 -- A New Revision Applies in Seconds Without Restart

- GIVEN a running sidecar with an applied bundle revision
- WHEN the control plane writes a new bundle revision to the ConfigMap
- THEN the sidecar SHALL apply the new revision within seconds
- AND the gateway SHALL NOT restart

#### Scenario: PLAT-PGP-12.02 -- No Bundle Fails Closed on Protected RPCs

- GIVEN a sidecar that has not yet loaded any bundle
- WHEN a `fail_closed` RPC such as `CreateSandbox` is evaluated
- THEN the gateway SHALL fail the call closed

#### Scenario: PLAT-PGP-12.03 -- A New Gateway Serves Only After Its Bundle Is Loaded

- GIVEN a gateway being created or rolled whose bundle can be built from the current policies and settings
- WHEN the control plane deploys it and the sidecar starts
- THEN the bundle ConfigMap SHALL already hold the current revision before the Helm apply, and the sidecar SHALL have applied it when it reports ready
- AND when the settings carry no fleet defaults the gateway reconcile SHALL fail and retry without a Helm apply
- AND a sidecar that finds no ConfigMap at startup SHALL still report ready, with `fail_closed` RPCs failing closed

---

### Requirement: PLAT-PGP-13 -- Evaluation on Bound Write RPCs

On a bound `CreateSandbox` call the interceptor SHALL, in `modify_operation`, add
fleet defaults per PLAT-PGP-08, and in `validate` build the Cedar request with the
driver adapter, evaluate the enforced policy set, and deny with `PERMISSION_DENIED`
when any enforced statement forbids the request. It SHALL then evaluate the
audit-only set and record what it would reject (PLAT-PGP-15). Bindings on
`StartSandbox` and `ResumeSandbox` SHALL re-check the sandbox when it starts or
resumes.

#### Scenario: PLAT-PGP-13.01 -- Enforced Forbid Denies the Create

- GIVEN an enforced policy that forbids `context.cpuRequestMillis > 1000` and a request with a CPU request of `2`
- WHEN the interceptor evaluates `validate`
- THEN it SHALL deny the call with `PERMISSION_DENIED`
- AND the audit-only set SHALL additionally be evaluated and any would-reject recorded

---

### Requirement: PLAT-PGP-14 -- Denial Text and Attribution

The control plane SHALL add an `@id("<policy-name>")` annotation to every statement
in a bundle, so Cedar reports which policy decided a result. The interceptor SHALL
build the denial `reason` from **every** enforced statement that forbids the
request, grouped by policy: each line SHALL name the policy (`@id`) and show its
`userMessage`, and SHALL additionally state the offending value and the bound when
the display renderer (PLAT-PGP-17) recognizes the matching statement. The reason
SHALL end with a link: the policy `documentationUrl` when exactly one policy
matches, otherwise the gateway Policies tab. OpenShell passes
`InterceptorResult.reason` to the client verbatim as the gRPC status message, so it
is the only explanation that reaches the OpenShell CLI, SDKs, and console. The
interceptor SHALL put only normalized resource values into the reason, never a
request field marked secret, and the policy editor SHALL warn authors not to put
secrets, credentials, or internal hostnames in `userMessage` (because every user
who hits the rule can read it).

#### Scenario: PLAT-PGP-14.01 -- Denial Names Every Matching Policy

- GIVEN two enforced policies that both forbid a request
- WHEN the interceptor denies the call
- THEN the `reason` SHALL list both policies, each with its `userMessage`
- AND when the renderer recognizes a matching statement the line SHALL also state the value and the bound

#### Scenario: PLAT-PGP-14.02 -- The Reason Carries No Secret Request Fields

- GIVEN a request that includes a field marked secret
- WHEN the interceptor builds the denial reason
- THEN the reason SHALL contain only normalized resource values, never the secret field

---

### Requirement: PLAT-PGP-15 -- Audit Findings Pipeline

For each operation that an audit-only statement would reject, or that would receive
defaults while no policy is enforced, the sidecar SHALL record a structured event
carrying: time, gateway, principal subject, operation, outcome (`would_reject` or
`would_add_defaults`), the matching policy names, the bundle revision, and the
normalized resource values; it SHALL store no denial text. The sidecar SHALL send
events and its applied bundle revision to a control-plane gRPC endpoint
(`ReportPolicyEvents`, CTRL-CORE-22), authenticating with a projected,
audience-bound, short-lived service-account token; the control plane SHALL verify
the token with `TokenReview`, check that the token's namespace belongs to the
reporting gateway, and forward the events to the api-server under its registered
identity (SEC-RBAC-32). Each event SHALL carry a sidecar-generated id so retries
are idempotent. The sidecar SHALL buffer a bounded number of events in memory while
the control plane is unavailable and count dropped events in a metric. Findings
SHALL be stored in the `policy_audit_findings` table (PLAT-DATA-30) and pruned
after a configurable retention (30 days by default); policy status SHALL show the
last-24-hours counts computed from that table. The sidecar SHALL also export
counters (evaluations, would-reject, would-add-defaults, dropped events) for
dashboards; metrics SHALL NOT be the source of the UI finding data.

#### Scenario: PLAT-PGP-15.01 -- Events Are Idempotent and Namespace-Checked

- GIVEN the sidecar reports an event twice with the same sidecar-generated id
- WHEN the control plane forwards them
- THEN the api-server SHALL store one finding row (idempotent)
- AND the control plane SHALL reject an event whose service-account token namespace does not belong to the reporting gateway

#### Scenario: PLAT-PGP-15.02 -- Buffer Bounded and Drops Counted

- GIVEN the control plane is unavailable
- WHEN the sidecar produces more events than its bounded buffer holds
- THEN it SHALL drop events rather than grow without bound
- AND it SHALL increment a dropped-events metric

---

### Requirement: PLAT-PGP-16 -- Existing Sandboxes

Interceptors SHALL act only on writes; a policy change SHALL NOT retroactively stop
a running sandbox. Bindings on `StartSandbox` and `ResumeSandbox` SHALL re-check a
sandbox when it starts or resumes (PLAT-PGP-13). The control plane SHALL report, in
the targeted gateway's rollout entry (PLAT-PGP-22), the running sandboxes on that
gateway that do not comply with an enforced policy, so an administrator sees
existing drift without a forced restart. The entry SHALL carry the true total
number of non-compliant sandboxes, which SHALL NOT be capped, and a sample of the
names of at most 20 of them (the first 20 in sorted order). The control plane SHALL
send the count explicitly in the status write-back; the api-server SHALL store and
present the count as written and SHALL NOT derive it from the number of names.

#### Scenario: PLAT-PGP-16.01 -- Running Sandbox Re-Checked on Resume

- GIVEN a suspended sandbox that would violate a now-enforced policy
- WHEN it is resumed
- THEN the `ResumeSandbox` binding SHALL re-evaluate it against the enforced set
- AND a still-running non-compliant sandbox SHALL be reported in that gateway's rollout entry

#### Scenario: PLAT-PGP-16.02 -- Count Is Not Capped by the Name Sample

- GIVEN an enforced policy that targets a gateway with 25 running non-compliant sandboxes
- WHEN the control plane writes that gateway's rollout entry
- THEN the entry SHALL report a non-compliant sandbox count of 25
- AND the entry SHALL list at most 20 sandbox names as a sample
- AND the policy's `/{id}/gateways` row for that gateway SHALL present `non_compliant_sandbox_count` 25

---

### Requirement: PLAT-PGP-17 -- Best-Effort Cedar Display Renderer

The shared Go package SHALL provide a best-effort renderer that recognizes common
statement shapes and renders them in plain words - for v1, comparisons on the
resource context fields joined by `||` or `&&` against a literal (for example
`forbid ... when { context.cpuRequestMillis > 4000 }` renders as "CPU request: at
most 4"). Any statement the renderer does not recognize SHALL be shown as its Cedar
source together with the policy `userMessage`. The renderer SHALL affect display
only; enforcement, the default-request check, and the denial value-and-bound text
SHALL always use the Cedar evaluation, not the renderer.

#### Scenario: PLAT-PGP-17.01 -- Recognized Shape Renders as Plain Words

- GIVEN a statement `forbid ... when { context.cpuRequestMillis > 4000 }`
- WHEN the renderer displays it
- THEN it SHALL render "CPU request: at most 4"
- AND a statement the renderer does not recognize SHALL be shown as Cedar source with the policy message

---

### Requirement: PLAT-PGP-18 -- Driver Neutrality and Unsupported Gateways

The Cedar schema SHALL be driver-neutral; a driver adapter in the sidecar SHALL map
an OpenShell request to the Cedar context and apply defaults. v1 SHALL ship only the
Kubernetes adapter (reading `spec.template.resources.{requests,limits}`, the
effective request when only a limit is set, and `driver_config` resources). The
control plane SHALL read driver capabilities from `GetGatewayInfo`; a gateway whose
driver has no adapter or cannot honor resource values (for example the VM driver)
SHALL show `Unsupported` in that gateway's rollout entry (PLAT-PGP-22) and SHALL never enforce a resource policy.

#### Scenario: PLAT-PGP-18.01 -- Unsupported Driver Never Enforces

- GIVEN a gateway whose driver cannot honor sandbox resource values
- WHEN a resource policy targets that gateway
- THEN that gateway's rollout entry (PLAT-PGP-22) SHALL be `Unsupported`
- AND the interceptor SHALL not reject a request on that gateway for a resource rule

---

### Requirement: PLAT-PGP-19 -- Effective-Policies Read Surface

The API server SHALL expose a read endpoint, `GET
/gateways/{id}/effective_policies`, returning the policies that apply to the
gateway (name, `userMessage`, `documentationUrl`, effective mode and the reason it
is enforced or audit-only, Cedar text, the rendered summary, and the gateway's
rollout condition), the fleet defaults, the global mode, and at most the 100 most
recent audit findings of the gateway, newest first. Every access level of
the gateway (owner, admin, viewer) SHALL read it; `platform-policy:admin` and
`fleet:reader` SHALL additionally see policy targets and exclusions, which SHALL be
hidden from gateway users so the endpoint never reveals another gateway
(SEC-RBAC-31, following the 403/404 masking rule SEC-RBAC-10). A gateway user SHALL
read the findings of their own gateway only, including other users' subjects on
that gateway.

#### Scenario: PLAT-PGP-19.01 -- Gateway User Sees Rules but Not Targets

- GIVEN a `gateway:viewer` of gateway G
- WHEN the viewer reads `GET /gateways/G/effective_policies`
- THEN the response SHALL list the applicable policies, defaults, mode, and G's findings
- AND it SHALL NOT include the policies' target or exclude sets

#### Scenario: PLAT-PGP-19.02 -- Findings Scoped to the Gateway

- GIVEN a `gateway:viewer` of gateway G
- WHEN the viewer reads the effective policies
- THEN the findings SHALL be G's findings only (including other subjects on G)
- AND SHALL NOT include another gateway's findings

---

### Requirement: PLAT-PGP-20 -- E2E Enforcement Canary Policy

The platform SHALL seed, with an additive idempotent migration, a built-in platform
policy `e2e-enforcement-canary` with `target: all` and `enforcementMode: enforce`
(enforced whatever the global toggle is). Its Cedar SHALL apply only to sandboxes
whose name starts with the reserved prefix `e2epol-`, so it never
affects a real user:

```cedar
forbid (principal, action == OpenShell::Action::"CreateSandbox", resource)
when { context.sandboxName like "e2epol-*" && context.cpuRequestMillis > 1000 };
```

Its `userMessage` SHALL state that it is used by HyperShell release checks and
applies only to sandboxes named `e2epol-*`. It SHALL be visible like
any other policy. A `platform-policy:admin` SHALL NOT be able to delete it; the
canary MAY be disabled per environment with a controller setting, and the e2e short
mode SHALL then report the policy check as skipped, never as passed (E2E-CORE-49).

#### Scenario: PLAT-PGP-20.01 -- Canary Enforced but Scoped to the Reserved Prefix

- GIVEN the seeded `e2e-enforcement-canary` policy
- WHEN a sandbox named `e2epol-<run>-deny` is created with a CPU request of `1100m`
- THEN the create SHALL be rejected with `PERMISSION_DENIED` naming the canary
- AND a sandbox whose name lacks the reserved prefix SHALL NOT be rejected by the canary

#### Scenario: PLAT-PGP-20.02 -- Canary Is Undeletable and Disable Is Reported as Skipped

- GIVEN the seeded canary policy
- WHEN a `platform-policy:admin` attempts to delete it
- THEN the delete SHALL be refused
- AND disabling it per environment SHALL make the short-mode policy check report skipped, never passed

---

### Requirement: PLAT-PGP-21 -- Editor Dry Run and Per-Policy Findings

The API server SHALL expose two endpoints that support the policy editor and the
policy detail view (WEB-PADM-04, WEB-PADM-05, WEB-PADM-08):

- `POST /api/hypershell/ext/platform_gateway_policies/evaluate` SHALL take draft
  Cedar text and an optional sample request, and SHALL return the write-time
  validation result (PLAT-PGP-04, with line-numbered diagnostics), the rendered
  summary (PLAT-PGP-17), the fleet-default check, and, when a sample request is
  given, the decision and the denial text the interceptor would produce
  (PLAT-PGP-14). It SHALL persist nothing.
- `GET /api/hypershell/ext/platform_gateway_policies/{id}/findings` SHALL return
  the audit findings of one policy across its target gateways, newest first, as a
  paginated sub-collection (STD-API-02), with optional `outcome` (`would_reject` or
  `would_add_defaults`) and `gateway_id` filter parameters. It SHALL accept
  `occurred_at` as its only `orderBy` field, with the default `occurred_at desc`,
  and SHALL declare no `search` field. Each finding SHALL carry the
  `gateway_name` that the server joins under the rule of PLAT-PGP-23, so the
  console needs no separate gateway lookup.

The evaluate endpoint SHALL be authorized for `platform-policy:admin` and
`platform:admin` only (SEC-RBAC-30). The findings endpoint SHALL additionally be
readable by `fleet:reader` (SEC-RBAC-31). Gateway users read findings through
PLAT-PGP-19 instead.

#### Scenario: PLAT-PGP-21.01 -- Dry Run Validates and Evaluates Without Saving

- GIVEN a `platform-policy:admin`
- WHEN they post draft Cedar with a sample request to the evaluate endpoint
- THEN the response SHALL contain the validation diagnostics, the rendered summary, the defaults check, and the decision with its denial text
- AND no policy SHALL be created or changed

#### Scenario: PLAT-PGP-21.02 -- Per-Policy Findings Are Not Readable by Gateway Users

- GIVEN a policy P with findings on two gateways
- WHEN a `platform-policy:admin` reads `GET .../platform_gateway_policies/P/findings?outcome=would_reject`
- THEN the response SHALL list P's would-reject findings from both gateways, paginated
- AND a `gateway:owner` reading the same path SHALL be refused

---

### Requirement: PLAT-PGP-22 -- Per-Gateway Rollout Entries Track Live Gateways

The api-server SHALL store one **rollout entry** for each pair of a policy and a
targeted gateway that a control plane has reported, in the
`platform_gateway_policy_gateway_status` table (PLAT-DATA-35), not in the policy's
`status` column. An entry SHALL carry the gateway's desired bundle revision, its
applied bundle revision, its condition (`Applied`, `Pending`, or `Unsupported`),
its effective mode, a message, its non-compliant sandboxes (PLAT-PGP-16), the
time the control plane observed it, and the time the api-server last changed it.

A rollout entry SHALL exist only for a live gateway and a live policy:

- Deleting a gateway SHALL remove its rollout entries from every policy in the
  same transaction that soft-deletes the gateway row (GTW-DEL-11).
- Deleting a policy SHALL remove all of its rollout entries in the same
  transaction that deletes the policy.
- Changing a policy's `target` SHALL remove, in the same transaction as the
  update, the entries of every gateway that the new target no longer selects.
- The api-server SHALL ignore a written entry for a gateway that is not live or
  that the policy does not target, without failing the other entries of the same
  request, so a status write that races a gateway delete or a target change cannot
  bring the entry back.

The server SHALL compute `status.rollout` with a count grouped by condition over
the entries of live gateways only (STD-API-03); `total` SHALL be the sum of
`applied`, `pending`, and `unsupported`.

The control plane SHALL write entries through the status write-back RPC
(CTRL-CORE-22). The api-server SHALL apply each written entry as an update or an
insert. An entry whose content is unchanged SHALL leave the stored row, including
its update time, unchanged. A rollout write SHALL NOT change the policy record and
SHALL NOT emit a policy watch event. The policy messages streamed to the control
plane (list and watch) SHALL carry no rollout entries.

#### Scenario: PLAT-PGP-22.01 -- Deleting a Gateway Removes It From Policy Status and Counts

- GIVEN a live gateway G targeted by a `target: all` policy P, with an `Applied` rollout entry for G
- WHEN G is deleted
- THEN P's gateways sub-collection SHALL no longer list G
- AND P's `status.rollout` counts and `total` SHALL no longer include G
- AND every other policy that targeted G SHALL also have no entry for G

#### Scenario: PLAT-PGP-22.02 -- A Late Write for a Deleted Gateway Is Ignored

- GIVEN a gateway G that was deleted after the control plane built its status write
- WHEN the write-back carries entries for G and for a live gateway H
- THEN the api-server SHALL store H's entry
- AND it SHALL store no entry for G and SHALL NOT fail the request

#### Scenario: PLAT-PGP-22.03 -- An Unchanged Write Changes Nothing

- GIVEN a stored rollout entry for policy P and gateway G
- WHEN the control plane writes the same revision, applied revision, condition, effective mode, message, and non-compliant sandboxes again
- THEN the entry's update time SHALL stay the same
- AND P's record SHALL be unchanged and no policy watch event SHALL be emitted

#### Scenario: PLAT-PGP-22.04 -- An Untargeted Gateway Leaves the Rollout

- GIVEN a policy P with a rollout entry for gateway G
- WHEN an administrator adds G to P's `exclude` list
- THEN the api-server SHALL remove P's entry for G in the same transaction as the update
- AND P's `status.rollout` SHALL no longer count G, and a later write-back entry for G SHALL be ignored

---

### Requirement: PLAT-PGP-23 -- Policy Gateways Sub-Collection

The API server SHALL expose the rollout entries of one policy as a paginated
sub-collection, `GET /api/hypershell/ext/platform_gateway_policies/{id}/gateways`,
that follows STD-API-02 (`page`, `size` from 1 to 100 with default 20, `orderBy`,
`search`, and `total` in the response). Each row SHALL carry `gateway_id`,
`gateway_name`, `condition`, `revision`, `applied_revision`, `effective_mode`,
`message`, `non_compliant_sandbox_count` (the true total, PLAT-PGP-16),
`non_compliant_sandboxes` (a sample of at most 20 names), `would_reject_24h`
(the policy's would-reject findings on that gateway in the last 24 hours,
PLAT-DATA-30), `observed_at`, and `updated_at`.

- `search` SHALL accept the fields `gateway_id`, `gateway_name`, and `condition`.
- `orderBy` SHALL accept `gateway_name`, `gateway_id`, `condition`,
  `would_reject_24h`, and `updated_at`. The default order SHALL be
  `gateway_name asc`.
- The server SHALL join `gateway_name` from the gateways table in the same query.
  It SHALL return `gateway_name` only for a gateway that the caller may read under
  the gateway read rules (SEC-RBAC-30) and SHALL omit it otherwise, without failing
  the request and without widening gateway read authority. Search and sort on
  `gateway_name` SHALL follow the omitted-field rule of STD-API-02.

The sub-collection SHALL be authorized as a policy read (SEC-RBAC-30, SEC-RBAC-31).
An unknown policy id SHALL return `404`.

#### Scenario: PLAT-PGP-23.01 -- The Sub-Collection Pages on the Server

- GIVEN a `target: all` policy with rollout entries for 500 live gateways
- WHEN a `platform-policy:admin` requests `.../gateways?page=2&size=50&orderBy=condition%20asc`
- THEN the response SHALL carry 50 rows, `page` 2, and `total` 500, ordered by condition and then by gateway id
- AND a request with `size=101` SHALL be rejected with `400`

#### Scenario: PLAT-PGP-23.02 -- Gateway Names Are Joined on the Server

- GIVEN a caller who may read every gateway (for example `platform:admin` or `fleet:reader`)
- WHEN the caller lists a policy's gateways
- THEN every row SHALL carry the gateway's `gateway_name`
- AND a search `gateway_name like 'team-a%'` SHALL return only the rows whose gateway name starts with `team-a`

#### Scenario: PLAT-PGP-23.03 -- Name Omitted When Gateway Read Is Denied

- GIVEN a caller holding only `platform-policy:admin`, with a `gateway:viewer` binding on gateway G and no binding on gateway H
- WHEN the caller lists a policy's gateways that include G and H
- THEN G's row SHALL carry `gateway_name` and H's row SHALL carry `gateway_id` without `gateway_name`
- AND the request SHALL succeed, and a search for H's name SHALL NOT match H's row

---

### Requirement: PLAT-PGP-24 -- Enforcement Impact Summary

The API server SHALL expose the impact of an enforcement change as a
server-computed summary, so a confirmation shows the impact without per-gateway
rows (UIS-PERF-02 rule 4):

- `GET /api/hypershell/ext/platform_gateway_policies/enforcement_impact` SHALL
  summarize every policy, for the global toggle (PLAT-PGP-06).
- `GET /api/hypershell/ext/platform_gateway_policies/{id}/enforcement_impact`
  SHALL summarize one policy, for its own mode change.

The summary SHALL carry, over live gateways only:

| Field | Meaning |
|---|---|
| `gateways` | Distinct gateways with a rollout entry for a policy in scope |
| `affected_gateways` | Distinct gateways with at least one `would_reject` finding in the last 24 hours from a policy in scope whose effective mode is audit |
| `pending_gateways` | Distinct gateways where a policy in scope is `Pending` |
| `unsupported_gateways` | Distinct gateways where a policy in scope is `Unsupported` |
| `would_reject_24h` | `would_reject` findings in the last 24 hours from policies in scope whose effective mode is audit |
| `would_add_defaults_24h` | `would_add_defaults` findings in the last 24 hours from policies in scope whose effective mode is audit |
| `top_gateways` | At most 10 gateways that are affected, `Pending`, or `Unsupported`, ordered by `would_reject_24h` descending and then by gateway id. Each carries `gateway_id`, `gateway_name` (joined under the rule of PLAT-PGP-23), `would_reject_24h`, the most severe condition (`Unsupported`, then `Pending`, then `Applied`), and the `Unsupported` message when there is one |

The summary SHALL be computed from the current effective modes. When the change
lowers the mode from `enforce` to `audit`, no policy in scope is in audit, so the
finding fields (`affected_gateways`, `would_reject_24h`,
`would_add_defaults_24h`) SHALL be 0. `gateways`, `pending_gateways`, and
`unsupported_gateways` SHALL still count the gateways in scope, which the change
stops enforcing on, and `top_gateways` SHALL list only `Pending` or `Unsupported`
gateways.

The summary endpoints SHALL be authorized as policy reads (SEC-RBAC-30,
SEC-RBAC-31).

#### Scenario: PLAT-PGP-24.01 -- Global Impact Is Bounded

- GIVEN 3 audit-only policies, 500 live gateways with rollout entries, and would-reject findings on 40 of them
- WHEN a `platform-policy:admin` reads the global enforcement impact
- THEN `gateways` SHALL be 500 and `affected_gateways` SHALL be 40
- AND `top_gateways` SHALL list the 10 gateways with the most would-reject findings, in that order

#### Scenario: PLAT-PGP-24.02 -- Impact Excludes Deleted Gateways

- GIVEN a policy whose only would-reject findings in the last 24 hours are on a gateway that was then deleted
- WHEN the policy's enforcement impact is read
- THEN `affected_gateways` SHALL be 0 and `top_gateways` SHALL NOT list the deleted gateway

## Security analysis

- **Restrict-only by construction** (PLAT-PGP-02, PLAT-PGP-04): forbid-only Cedar
  with a base permit means a policy can only narrow admission. A gateway owner
  cannot weaken a platform policy, and a future owner-authored policy cannot either.
- **Authority is the platform policy role** (PLAT-PGP-01, SEC-RBAC-30): only
  `platform-policy:admin` (DB-backed, grantable to an IT or security group without
  Keycloak changes) and `platform:admin` author policies, change modes, or move the
  toggle. Gateway users are read-only.
- **The sidecar holds no HyperShell credential** (PLAT-PGP-09, PLAT-PGP-15): it
  verifies the gateway JWT locally and reports findings with a projected,
  audience-bound service-account token the control plane validates by `TokenReview`
  and namespace check, so a compromised sidecar cannot write arbitrary findings for
  another gateway.
- **No cross-gateway disclosure** (PLAT-PGP-19, SEC-RBAC-31): targets and exclusions
  are visible only to platform policy admins and fleet readers; a gateway user sees
  the rules and findings of their own gateway only.
- **Rollout reads widen no gateway authority** (PLAT-PGP-23, PLAT-PGP-24,
  SEC-RBAC-30): the server joins a gateway name only when the caller may read that
  gateway, and search and sort on names never reveal an omitted name.
- **Denials leak no secrets** (PLAT-PGP-14): the reason carries only normalized
  resource values; the editor warns authors against secrets in `userMessage`.
- **Safe rollout** (PLAT-PGP-06, PLAT-PGP-07): audit mode changes nothing and
  records what it would reject, and each mode change is confirmed against recent
  findings, so an administrator sees impact before enforcing.
- **Availability** (PLAT-PGP-11): an interceptor outage fails cleanup RPCs open and
  only the protected write RPCs closed, so an outage cannot strand sandboxes.

## Decisions

- **Policy language: Cedar**, for its built-in forbid-overrides-permit semantics
  (the restrict-only guarantee), statement-level attribution via `@id`, and policy
  analysis. CEL (`cel-go`) was considered and not chosen.
- **Bundle object: ConfigMap**, not a CRD, because `deploy/gitops` installs no CRDs.
- **Interceptor packaging: a second binary in the control-plane image**, run by the
  controller with the controller's own image digest; no new image.
- **Role name:** `platform-policy:admin`.
- **Gateway owners:** read-only in this feature.
- **Rollout storage: one row per policy and gateway** (PLAT-PGP-22, PLAT-DATA-35),
  not a map in the policy's `status` column, so that foreign keys remove the
  entries of a deleted gateway, the server counts rollout with one grouped query,
  a rollout write does not rewrite and re-stream the policy, and the gateways
  sub-collection pages with an index.

## Out of scope

- Gateway-owner-authored policies, owner-set defaults, and owner-changed
  enforcement. Owners read platform policies and findings only.
- Workload-template resources: `CreateSandboxTemplate` is not interceptable, so a
  sandbox created from a stored template takes the template's resources.
- Per-workspace or per-user quotas (sandbox counts, total CPU).
- Egress and image rules; the Cedar schema is designed to extend to them later
  (the `ip()` extension for egress, string and set operations for images) without a
  new API type.
