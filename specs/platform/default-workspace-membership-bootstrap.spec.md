# Default Workspace Membership Bootstrap Specification

**Date:** 2026-11-09
**Status:** Draft
**Tracks:** [Issue #1000](https://github.com/openshift-online/hypershell/issues/1000) - One-shot automatic default-workspace membership bootstrap
**Parent:** `gateway-access-management.spec.md` and `openshell-gateway-service-accounts.spec.md`
**Related:** [Issue #976](https://github.com/openshift-online/hypershell/issues/976) - default-workspace UI feedback and opt-out; `openshell-gateway-keycloak.spec.md`, `openshell-gateway-oidc.spec.md`, `security/rbac-enforcement.spec.md`, and `registered-users.spec.md`

---

## Purpose

This specification defines the one-time bootstrap that adds eligible identities to a gateway's reserved OpenShell `default` workspace.

No originating request calls `AddMember`. A gateway-access grant commits the role binding, and an OpenShellGatewayServiceAccount creation commits the ready account. Each request records the membership as pending and answers. A background worker of the API server makes the `AddMember` call afterwards, with retry. For a grant, it retries until the call succeeds or the grant leaves the `user` tier (`gateway-access-management.spec.md`, GTW-ACC-19). For a service account, it retries until the call succeeds or the account no longer needs the member (GTW-BOOT-04). After the bootstrap succeeds, HyperShell does not own, reconcile, repair, or remove OpenShell workspace membership.

This specification supersedes the desired-state and control-plane reconciliation approach previously proposed for default-workspace membership. It does not change how administrators manage other OpenShell workspaces.

## Terminology

- **Gateway bootstrap admin** is a persistent HyperShell-owned automation identity scoped to one gateway. The identity is not a user login.
- **Eligible human user** is a user granted the HyperShell gateway `user` tier, which maps to the OpenShell `openshell-user` role.
- **Eligible service account** is an OpenShellGatewayServiceAccount created with the `openshell-user` role, or a PlatformServiceAccount granted the HyperShell gateway `user` tier (`platform-service-accounts.spec.md`, PLAT-PSA-10).
- **Originating request** is the gateway-access grant or OpenShellGatewayServiceAccount creation request that triggers the bootstrap.
- **One-shot bootstrap** is the OpenShell `AddMember` call that adds an eligible identity to the `default` workspace once. A default-workspace membership worker of the API server makes the call after the originating request commits, and retries it until it succeeds: the grant worker for a gateway-access grant (GTW-ACC-19), and the service-account worker for an OpenShellGatewayServiceAccount (GTW-BOOT-04).

## Product Decisions

| Question                                                          | Decision                                                                                                                                                                                             |
| ----------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Is workspace membership desired state?                            | No. HyperShell makes `AddMember` calls until one succeeds and does not reconcile membership afterward. A worker makes the calls after the originating request commits (GTW-ACC-19, GTW-BOOT-04).    |
| Which workspace receives the bootstrap?                           | Only the gateway's reserved OpenShell `default` workspace.                                                                                                                                           |
| Which identities are eligible?                                    | Human users granted the gateway `user` tier and OpenShellGatewayServiceAccounts created with `openshell-user`, unless the originating request explicitly opts out.                                   |
| Which identities are excluded?                                    | Gateway owners, gateway admins, and `openshell-admin` service accounts.                                                                                                                              |
| Which credentials call OpenShell?                                 | The gateway's persistent HyperShell-owned bootstrap admin identity.                                                                                                                                  |
| Can a caller opt out of provisioning the gateway bootstrap admin? | No. Every gateway receives a persistent bootstrap admin. The opt-out applies only to default-workspace membership for an eligible user or `openshell-user` service account.                          |
| What happens if the identity is already a member?                 | HyperShell treats the OpenShell response as success.                                                                                                                                                 |
| What happens if OpenShell rejects the add?                        | The grant or service account stays. It reports `default_workspace` `failed` with a reason, and the worker retries the add with backoff (GTW-ACC-19, GTW-BOOT-04).                                    |
| Does HyperShell remove membership later?                          | No. Revoke, role change, expiration, service-account deletion, and manual OpenShell changes do not trigger HyperShell membership removal.                                                            |
| How are existing gateways handled?                                | The control plane may lazily provision a missing gateway bootstrap admin and publish readiness; unmarked gateways retain pre-bootstrap request behavior.                                             |
| What if the credential Secret is lost but the identity survives?  | The control plane rebuilds the Secret from the surviving client's current credential and subject, without rotating it or provisioning a new client (GTW-BOOT-01).                                   |
| How are mixed-version rollouts handled?                           | Only a gateway whose `DefaultWorkspaceBootstrapReady` provisioning condition is complete participates in bootstrap; unmarked gateways skip the one-shot add without failing the originating request. |
| Is gateway deletion cleanup blocking?                             | No. Gateway deletion attempts cleanup and records a failure if OpenShell or the identity provider is unavailable.                                                                                    |

## Requirements

### Requirement: GTW-BOOT-01 -- Gateway Bootstrap Admin Identity

HyperShell SHALL provision one persistent gateway bootstrap admin for each gateway. The gateway bootstrap admin SHALL be scoped to exactly one gateway and SHALL NOT be usable as a human login.

Gateway creation SHALL provision the gateway bootstrap admin and mark the gateway's `DefaultWorkspaceBootstrapReady` provisioning condition complete. If an existing gateway has no gateway bootstrap admin, the control plane MAY provision the missing identity and publish the same condition. A reconcile of a converged gateway whose condition is already complete SHALL NOT write the condition again, so the write cannot trigger another reconcile.

The API server SHALL NOT call OpenShell `AddMember` unless the gateway's `DefaultWorkspaceBootstrapReady` condition is complete. A gateway without that completed condition SHALL skip default-workspace bootstrap while still allowing eligible gateway-access grants and OpenShellGatewayServiceAccount creation to succeed. This compatibility rule prevents an API server rollout from failing requests for gateways that have not yet been marked ready by a control plane that supports the bootstrap contract.

HyperShell SHALL reuse the same gateway bootstrap admin for later default-workspace bootstrap calls on that gateway. HyperShell SHALL NOT create a new ephemeral admin identity for each membership add.

The gateway bootstrap admin's credential is stored in a Kubernetes Secret in the gateway namespace. When the control plane manages the bootstrap admin of a gateway on its own cluster and finds that the credential Secret is missing, is incomplete (a client ID, client UUID, client credential, or subject is empty), or names a different client than the gateway's live bootstrap admin client, it SHALL do one of the following:

- When the gateway's HyperShell-managed bootstrap admin client exists in the identity provider, the control plane SHALL rebuild the Secret from that client's current credential and subject. It SHALL first confirm that the client is the HyperShell-managed bootstrap admin for that gateway. It SHALL NOT rotate the credential, change the client's roles, or provision a new client. It SHALL NOT replace or delete the existing Secret until the reads of the client's credential and subject succeed; a failed read SHALL leave the existing Secret in place and fail the call with a retryable error.
- When no such client exists, the control plane SHALL remove any unusable Secret and provision the gateway bootstrap admin as for a gateway that has none.

The gateway bootstrap admin SHALL be scoped to exactly one gateway. Version 1 uses the gateway-scoped OpenShell admin role required to call `AddMember` for the gateway's `default` workspace. Narrowing that role to a dedicated workspace-admin privilege is a follow-up OpenShell contract change; until then, HyperShell SHALL document and review this scoped-admin trade-off.

#### Scenario: GTW-BOOT-01.01 -- New gateway receives a bootstrap admin

- GIVEN a caller creates a gateway
- WHEN gateway creation succeeds
- THEN HyperShell SHALL provision exactly one gateway bootstrap admin scoped to that gateway
- AND the gateway bootstrap admin SHALL NOT be represented as a human User

#### Scenario: GTW-BOOT-01.02 -- Existing gateway receives a bootstrap admin lazily

- GIVEN a gateway existed before this specification
- AND the gateway has no gateway bootstrap admin
- WHEN the control plane reconciles that gateway
- THEN HyperShell MAY provision the missing gateway bootstrap admin
- AND HyperShell SHALL publish `DefaultWorkspaceBootstrapReady` only after that identity is available

#### Scenario: GTW-BOOT-01.04 -- Unmarked gateway remains compatible

- GIVEN a gateway does not have a completed `DefaultWorkspaceBootstrapReady` condition
- WHEN an eligible gateway-access grant or OpenShellGatewayServiceAccount creation is made for that gateway
- THEN HyperShell SHALL NOT call OpenShell `AddMember`
- AND the originating request SHALL retain its pre-bootstrap success behavior

#### Scenario: GTW-BOOT-01.03 -- Later grants reuse the bootstrap admin

- GIVEN a gateway has a gateway bootstrap admin
- WHEN two eligible originating requests occur for that gateway
- THEN both `AddMember` calls SHALL authenticate as the same gateway bootstrap admin

#### Scenario: GTW-BOOT-01.05 -- Lost credential Secret is rebuilt from the surviving client

- GIVEN gw-1 runs on the control plane's own cluster
- AND the identity provider still has gw-1's HyperShell-managed bootstrap admin client
- AND gw-1's bootstrap admin credential Secret does not exist
- WHEN the control plane ensures gw-1's bootstrap admin
- THEN it SHALL write the credential Secret with that client's ID, UUID, current credential, and subject
- AND SHALL NOT rotate the credential, change the client's roles, or provision a new client
- AND SHALL record a `BootstrapAdminRecovered` Event in gw-1's namespace

#### Scenario: GTW-BOOT-01.06 -- Mismatched credential Secret is replaced from the gateway's own client

- GIVEN gw-1 runs on the control plane's own cluster
- AND the identity provider has gw-1's HyperShell-managed bootstrap admin client
- AND gw-1's credential Secret names a different client
- WHEN the control plane ensures gw-1's bootstrap admin
- THEN it SHALL replace the Secret's contents with gw-1's own client ID, UUID, current credential, and subject
- AND SHALL NOT provision a new client

#### Scenario: GTW-BOOT-01.07 -- Incomplete credential Secret is rebuilt

- GIVEN gw-1 runs on the control plane's own cluster
- AND the identity provider has gw-1's HyperShell-managed bootstrap admin client
- AND gw-1's credential Secret exists but one of its fields is empty
- WHEN the control plane ensures gw-1's bootstrap admin
- THEN it SHALL rebuild the Secret from that client's current credential and subject
- AND the call SHALL succeed without provisioning a new client

#### Scenario: GTW-BOOT-01.08 -- Failed identity-provider read keeps the existing Secret

- GIVEN gw-1's credential Secret names a different client than gw-1's live bootstrap admin client
- AND reading that client's credential or subject from the identity provider fails
- WHEN the control plane ensures gw-1's bootstrap admin
- THEN the call SHALL fail with an error that contains no credential
- AND the existing Secret SHALL remain unchanged

### Requirement: GTW-BOOT-02 -- Bootstrap Admin Security

HyperShell SHALL NOT expose the gateway bootstrap admin credential through the public HyperShell API, CLI, console, SDK, or logs.

HyperShell SHALL NOT use the caller's credentials or the target identity's credentials for the OpenShell `AddMember` call.

Audit records and error messages SHALL NOT contain the gateway bootstrap admin credential.

#### Scenario: GTW-BOOT-02.01 -- Public API does not expose the credential

- GIVEN a gateway has a gateway bootstrap admin
- WHEN any public HyperShell API response describes the gateway or its bootstrap result
- THEN the response SHALL NOT contain the gateway bootstrap admin credential

#### Scenario: GTW-BOOT-02.02 -- Logs do not expose the credential

- GIVEN an eligible originating request triggers the gateway bootstrap admin
- WHEN HyperShell records an audit event, log, metric label, or error
- THEN the recorded value SHALL NOT contain the gateway bootstrap admin credential

### Requirement: GTW-BOOT-03 -- Human User Grant Bootstrap

When a caller grants a user the HyperShell gateway `user` tier, HyperShell SHALL resolve the user's stable OIDC subject claim and call OpenShell `v1 AddMember` for the gateway's `default` workspace with role `user`.

The gateway-access grant API MAY set `skip_default_workspace_bootstrap` to `true`. When set, HyperShell SHALL NOT call `AddMember` for that grant.

HyperShell SHALL NOT use the user's mutable username as the OpenShell membership subject.

HyperShell SHALL NOT call `AddMember` when the granted tier maps to `openshell-admin`.

For a grant that has not opted out, the originating request SHALL NOT call `AddMember`. It SHALL commit the role binding, record the membership as `pending`, and return success. The default-workspace membership worker SHALL then call `AddMember` and retry it until it succeeds or OpenShell reports that the subject is already a member of the `default` workspace (`gateway-access-management.spec.md`, GTW-ACC-19). The access list SHALL report the membership as `pending`, `ready`, or `failed` with a reason.

This requirement applies only when the gateway has a completed `DefaultWorkspaceBootstrapReady` provisioning condition. The grant SHALL succeed without an `AddMember` call when that condition is absent or incomplete.

#### Scenario: GTW-BOOT-03.01 -- Viewer grant bootstraps default workspace membership

- GIVEN a gateway has a gateway bootstrap admin
- WHEN an authorized caller grants user B the gateway `user` tier
- THEN HyperShell SHALL call OpenShell `AddMember` for gateway `default` after the role binding commits
- AND the member subject SHALL be user B's stable OIDC `sub`
- AND the member role SHALL be `user`

#### Scenario: GTW-BOOT-03.02 -- Admin grant does not bootstrap membership

- GIVEN a gateway has a gateway bootstrap admin
- WHEN an authorized caller grants user C the gateway `admin` tier
- THEN HyperShell SHALL NOT call `AddMember` for user C

#### Scenario: GTW-BOOT-03.03 -- Existing member is success

- GIVEN user B already belongs to the gateway's `default` workspace with role `user`
- WHEN an authorized caller grants user B the gateway `user` tier
- THEN HyperShell SHALL treat the OpenShell response as a successful bootstrap
- AND the membership state SHALL become `ready`

#### Scenario: GTW-BOOT-03.04 -- OpenShell rejection marks the membership failed

- GIVEN a gateway has a gateway bootstrap admin
- WHEN an authorized caller grants user B the gateway `user` tier
- AND OpenShell rejects the `AddMember` call
- THEN the grant SHALL keep user B's role binding
- AND the access list SHALL NOT present user B's default-workspace membership as ready: it SHALL show `default_workspace` `failed` with a reason
- AND HyperShell SHALL retry the `AddMember` call with backoff

#### Scenario: GTW-BOOT-03.05 -- Grant opts out of default-workspace bootstrap

- GIVEN a gateway has a gateway bootstrap admin
- WHEN an authorized caller grants user D the gateway `user` tier with `skip_default_workspace_bootstrap` set to `true`
- THEN HyperShell SHALL NOT call `AddMember` for user D
- AND the gateway access grant SHALL succeed

### Requirement: GTW-BOOT-04 -- Service Account Creation Bootstrap

When a caller creates an OpenShellGatewayServiceAccount with role `openshell-user`, HyperShell SHALL call OpenShell `v1 AddMember` for the gateway's `default` workspace with role `user` and the service account's stable subject.

The service-account create API MAY set `skip_default_workspace_bootstrap` to `true`. When set, HyperShell SHALL NOT call `AddMember` for that service account.

HyperShell SHALL NOT call `AddMember` for an OpenShellGatewayServiceAccount created with role `openshell-admin`.

The creation request SHALL NOT call `AddMember`. It SHALL commit the ready account, record the `default` workspace membership as `pending` in the same transaction, and answer with `default_workspace` `status` `pending`. The state of the gateway or of OpenShell SHALL NOT make the creation fail with `503` or `504`. When HyperShell cannot record the membership, the creation SHALL remove the new account and fail with `500`, as for any other internal failure.

A default-workspace membership worker of the API server SHALL make the `AddMember` call after the account commits. It SHALL follow the grant worker of `gateway-access-management.spec.md`, GTW-ACC-19, in timing, claiming, leases, and backoff: it looks for due memberships every 2 seconds, claims at most 10 at a time so that two replicas never work on the same membership, ends each attempt after 30 seconds, and waits 2 seconds after the first failed attempt, doubling up to 5 minutes. A successful call, or OpenShell reporting that the subject is already a member, SHALL move the state to `ready`. Any other outcome SHALL move the state to `failed` with a stable `reason` and a human-readable `message` (GTW-BOOT-10), and the worker SHALL retry. The worker SHALL stop tracking the membership, without a further call, when the account is deleted, revoked, or expired, when its role is no longer `openshell-user`, or when its gateway is deleted. Deleting an account SHALL remove its membership record.

The service-account representation (create response, get response, list item, role-update response, and revoke response) SHALL carry the state as `default_workspace`, with the same shape as on a gateway-access row: `status` (`pending`, `ready`, or `failed`), and `reason` and `message` when `status` is `failed`. `default_workspace` SHALL be absent for an `openshell-admin` account, for an account created with `skip_default_workspace_bootstrap`, for an account on a gateway without a completed `DefaultWorkspaceBootstrapReady` condition, for an account that is revoked or being revoked, expired, being deleted, or in the `error` state, and for an account that has no membership record. The list SHALL read the states of a page in one query. When a role update or revocation cannot read the state, the request SHALL fail with `500` and its change SHALL roll back, as for any other internal failure.

#### Scenario: GTW-BOOT-04.01 -- openshell-user service account is added to default

- GIVEN a gateway has a gateway bootstrap admin
- WHEN a caller creates an OpenShellGatewayServiceAccount with role `openshell-user`
- THEN after the account commits, HyperShell SHALL call OpenShell `AddMember` for gateway `default`
- AND the member subject SHALL be the service account's stable subject
- AND the member role SHALL be `user`

#### Scenario: GTW-BOOT-04.02 -- openshell-admin service account is not added

- GIVEN a gateway has a gateway bootstrap admin
- WHEN a caller creates an OpenShellGatewayServiceAccount with role `openshell-admin`
- THEN HyperShell SHALL NOT call `AddMember` for that service account

#### Scenario: GTW-BOOT-04.03 -- OpenShell rejection keeps the service account and retries

- GIVEN a gateway has a gateway bootstrap admin
- AND OpenShell rejects the `AddMember` call
- WHEN a caller creates an OpenShellGatewayServiceAccount with role `openshell-user`
- THEN the creation SHALL succeed with the account `ready` and `default_workspace` `status` `pending`
- AND after the worker's attempt, the account SHALL show `default_workspace` `status` `failed` with a `reason` and a `message`
- AND the worker SHALL try again after the backoff

#### Scenario: GTW-BOOT-04.04 -- Service-account creation opts out of default-workspace bootstrap

- GIVEN a gateway has a gateway bootstrap admin
- WHEN a caller creates an OpenShellGatewayServiceAccount with role `openshell-user` and `skip_default_workspace_bootstrap` set to `true`
- THEN HyperShell SHALL NOT call `AddMember` for that service account
- AND the creation request SHALL succeed
- AND the account SHALL carry no `default_workspace`

#### Scenario: GTW-BOOT-04.05 -- Creation answers before the member is added

- GIVEN a gateway has a gateway bootstrap admin
- AND an `AddMember` call to the gateway takes longer than the route timeout
- WHEN a caller creates an OpenShellGatewayServiceAccount with role `openshell-user`
- THEN the creation SHALL answer without waiting for `AddMember`, with `default_workspace` `status` `pending`
- AND after the worker's call succeeds, the get and list responses SHALL show `default_workspace` `status` `ready`

#### Scenario: GTW-BOOT-04.06 -- The worker stops when the member is no longer needed

- GIVEN an `openshell-user` service account has `default_workspace` `status` `pending` or `failed`
- WHEN the account is revoked or deleted, its role changes to `openshell-admin`, or its gateway is deleted
- THEN the worker SHALL NOT call `AddMember` for that account again
- AND SHALL stop tracking its membership

#### Scenario: GTW-BOOT-04.07 -- A failed attempt gives the reason

- GIVEN the API server has no default-workspace bootstrap service
- WHEN the worker attempts the membership of an `openshell-user` service account
- THEN the account SHALL show `default_workspace` `status` `failed` with `reason` `default_workspace_bootstrap_unavailable`
- AND the account SHALL stay `ready`

#### Scenario: GTW-BOOT-04.08 -- Role-update and revoke responses carry the state

- GIVEN an `openshell-user` service account has `default_workspace` `status` `pending`
- WHEN a caller changes only its description through the role-update API
- THEN the role-update response SHALL carry `default_workspace` `status` `pending`
- AND WHEN the caller revokes the account
- THEN the revoke response SHALL carry no `default_workspace`

### Requirement: GTW-BOOT-05 -- One-Shot Semantics

HyperShell SHALL perform the default-workspace bootstrap in a default-workspace membership worker after the originating request: the grant worker for a grant (GTW-ACC-19), and the service-account worker for a service account (GTW-BOOT-04). HyperShell SHALL NOT create a `DefaultWorkspaceMembership` desired-state resource. A worker's record of a membership is internal state, not an API resource.

The API server SHALL use the gateway's completed `DefaultWorkspaceBootstrapReady` provisioning condition as the deployment compatibility boundary. A missing or incomplete condition means the gateway is not yet enrolled in default-workspace bootstrap; the originating request SHALL skip bootstrap rather than fail.

The default-workspace membership workers SHALL retry only a bootstrap that has not yet succeeded: for a grant, only while the grant stays at the `user` tier (GTW-ACC-19); for a service account, only while the account still needs the member (GTW-BOOT-04). They SHALL NOT reconcile membership after a success. HyperShell SHALL NOT repair a manually removed member, and HyperShell SHALL NOT remove membership when gateway access is revoked, a role changes, a service account expires or is deleted, or a gateway bootstrap admin is deleted.

#### Scenario: GTW-BOOT-05.01 -- Manual removal is not repaired

- GIVEN user B was successfully added to the gateway's `default` workspace
- WHEN an OpenShell administrator removes user B from that workspace
- THEN HyperShell SHALL NOT add user B again

#### Scenario: GTW-BOOT-05.02 -- Revoke does not remove membership

- GIVEN user B was successfully added to the gateway's `default` workspace
- WHEN an authorized caller revokes user B's gateway access
- THEN HyperShell SHALL NOT remove user B from the `default` workspace

#### Scenario: GTW-BOOT-05.03 -- Service-account deletion does not remove membership

- GIVEN an `openshell-user` service account was successfully added to the gateway's `default` workspace
- WHEN an authorized caller deletes that service account
- THEN HyperShell SHALL NOT remove the service-account subject from the `default` workspace

### Requirement: GTW-BOOT-06 -- Gateway Lifecycle Cleanup

Gateway deletion SHALL trigger cleanup of the gateway bootstrap admin. If cleanup fails because OpenShell or the identity provider is unavailable, gateway deletion SHALL continue and HyperShell SHALL record a cleanup-failure audit event.

Cleanup failure SHALL NOT create a new gateway bootstrap admin or retry default-workspace membership operations.

#### Scenario: GTW-BOOT-06.01 -- Gateway deletion cleans up the bootstrap admin

- GIVEN a gateway has a gateway bootstrap admin
- WHEN an authorized caller deletes the gateway
- THEN HyperShell SHALL attempt to delete the gateway bootstrap admin

#### Scenario: GTW-BOOT-06.02 -- Cleanup failure is audited

- GIVEN a gateway has a gateway bootstrap admin
- AND OpenShell or the identity provider is unavailable
- WHEN an authorized caller deletes the gateway
- THEN gateway deletion SHALL continue
- AND HyperShell SHALL record an audit event identifying the cleanup failure and gateway

### Requirement: GTW-BOOT-07 -- Audit and Verification

HyperShell SHALL audit each default-workspace bootstrap attempt, that is each `AddMember` attempt of a default-workspace membership worker (GTW-ACC-19, GTW-BOOT-04), with:

- Gateway ID
- Subject
- Subject type, either human user or OpenShellGatewayServiceAccount
- OpenShell role `user`
- Outcome
- Correlation ID. This is the operation ID of the originating grant, role-change, or service-account creation request.

HyperShell SHALL audit bootstrap-admin creation, bootstrap-admin credential recovery, and gateway-deletion cleanup failures. Bootstrap-admin creation and credential recovery (GTW-BOOT-01) SHALL be recorded as Kubernetes Events in the gateway namespace, with reasons `BootstrapAdminCreated` and `BootstrapAdminRecovered`. Gateway-deletion cleanup failures SHALL continue to be recorded through the existing Keycloak-client cleanup orphan Event. Audit records SHALL NOT contain the gateway bootstrap admin credential.

Tests SHALL cover:

- Human `user` grant bootstrap
- Grant and service-account opt-out
- `openshell-user` service-account creation bootstrap
- `openshell-admin` exclusion
- Existing-member success
- OpenShell `AddMember` failure, and the worker's `failed` state and retry for a grant and for a service account
- Stable OIDC subject use for human users
- Credential redaction
- Existing-gateway lazy bootstrap-admin provisioning
- Bootstrap-admin credential recovery: a missing, incomplete, or mismatched credential Secret rebuilt from the surviving client, the `BootstrapAdminRecovered` Event, and a failed identity-provider read that keeps the existing Secret
- Gateway-deletion cleanup and cleanup failure
- Gateway-scoped workspace visibility enrichment for the access and service-account list APIs

#### Scenario: GTW-BOOT-07.01 -- Successful bootstrap is audited

- GIVEN a gateway has a gateway bootstrap admin
- WHEN a worker's `AddMember` call for an eligible originating request succeeds
- THEN HyperShell SHALL record an audit event with the gateway ID, subject, subject type, role `user`, success outcome, and correlation ID

#### Scenario: GTW-BOOT-07.02 -- Failed bootstrap is audited

- GIVEN a gateway has a gateway bootstrap admin
- WHEN OpenShell rejects an `AddMember` call
- THEN HyperShell SHALL record an audit event with the gateway ID, subject, subject type, role `user`, failure outcome, correlation ID, and a redacted error

### Requirement: GTW-BOOT-08 -- Gateway Workspace Visibility

The API server SHALL enrich the gateway access list and OpenShellGatewayServiceAccount list responses with a gateway-scoped `workspaces` array. For each user-scope item, the array SHALL contain the name of every workspace in the currently shown gateway to which that identity is attached. The array SHALL NOT filter memberships by the identity's OpenShell workspace-level role.

For owner, gateway-admin, and `openshell-admin` items, the API SHALL return an empty per-item `workspaces` array; the console SHALL display **All workspaces** for those rows. Admin-scope presentation SHALL take precedence over any user-scope membership.

The gateway access list response SHALL also return a gateway-level `workspaces` array containing every workspace name on the gateway, sorted alphabetically. The access list API SHALL accept a `workspace` query filter. When present, it SHALL return user rows attached to that workspace plus owner and gateway-admin rows, and the response total SHALL reflect that filtered set.

The API server SHALL use the gateway bootstrap admin to retrieve workspace memberships from OpenShell. The API server SHALL assemble the list response server-side and SHALL NOT require the web console to call OpenShell directly or issue one lookup per row. The bootstrap-admin credential SHALL NOT appear in a list response, event, log, or error.

Both list responses SHALL include a `workspace_visibility` object with `status` `available` or `unavailable`. When workspace memberships cannot be read because the lookup is unavailable or the gateway is not ready for it (a retryable or not-ready condition), the list request SHALL still succeed with its rows: every per-item `workspaces` array and the gateway-level `workspaces` array SHALL be empty placeholders, and `workspace_visibility` SHALL have `status` `unavailable` with a stable `code` and a human-readable `message` that does not contain the bootstrap-admin credential (GTW-BOOT-10 lists the codes). The console SHALL show **Unavailable** in the **Workspaces** cell of user-scope rows and a retryable warning above the list, and SHALL NOT present the placeholders as memberships.

An access-list request with a `workspace` filter cannot be answered without membership data and SHALL return a retryable error when memberships are unavailable. A missing gateway or an internal failure SHALL still fail the request.

#### Scenario: GTW-BOOT-08.01 -- User-scope item lists all attached workspaces

- GIVEN user B has gateway role `user` on gw-1
- AND user B belongs to gw-1 workspaces `default` and `billing`
- WHEN an authorized caller lists gw-1 access
- THEN user B's item SHALL contain `workspaces` with `default` and `billing`

#### Scenario: GTW-BOOT-08.02 -- Admin-scope item returns no workspace list

- GIVEN user C has gateway role `admin` on gw-1 and belongs to gw-1 workspace `default`
- WHEN an authorized caller lists gw-1 access
- THEN user C's item SHALL contain an empty `workspaces` array
- AND the console SHALL display **All workspaces**

#### Scenario: GTW-BOOT-08.03 -- Workspace visibility failure keeps the list usable

- GIVEN OpenShell is unavailable while the API server assembles the gw-1 access or service-account list
- WHEN an authorized caller requests that list without a `workspace` filter
- THEN the API SHALL return the list rows with `workspace_visibility.status` `unavailable` and a reason
- AND the console SHALL show **Unavailable** in the **Workspaces** column for user-scope rows and a retryable warning
- AND the console SHALL NOT present the empty `workspaces` placeholders as memberships

#### Scenario: GTW-BOOT-08.04 -- Workspace filter requires membership data

- GIVEN OpenShell is unavailable while the API server assembles the gw-1 access list
- WHEN an authorized caller requests that list with a `workspace` filter
- THEN the API SHALL return a retryable error

### Requirement: GTW-BOOT-09 -- Gateways on Other Managed Clusters

The API server sends every `AddMember` and workspace-visibility call to the control plane on its own Cloud Hub cluster. A gateway can run on a different managed cluster (`global-architecture.spec.md`), where that control plane cannot resolve in-cluster DNS or read the gateway's Secrets. The API server SHALL send the gateway's `cluster_id` and public route address with each call.

When the gateway's `cluster_id` matches the control plane's registered cluster ID, the control plane SHALL reach the gateway through in-cluster DNS with the gateway's client TLS Secret and SHALL manage the gateway bootstrap admin as GTW-BOOT-01 describes.

When the gateway's `cluster_id` names a different managed cluster, the control plane SHALL:

- reach the gateway through its public `https` route address, verifying the server certificate with the system trust store and presenting no client certificate (`openshell-gateway-tls.spec.md`, OSG-TLS-05)
- read the gateway bootstrap admin's client and credential from Keycloak, only after confirming the client is the HyperShell-managed bootstrap admin for that gateway
- NOT create, replace, delete, or store the gateway bootstrap admin or any Secret for that gateway; the control plane on the gateway's own cluster owns that lifecycle
- hold the credential only in memory, and SHALL NOT log it (GTW-BOOT-02)

When the request carries no `cluster_id`, the control plane SHALL use the in-cluster behavior, so an older API server keeps working during a rollout. When the request carries a `cluster_id` but the control plane has not yet registered its own, the call SHALL fail with a retryable unavailable error.

Every failed call SHALL be logged on the control plane and the API server with the gateway ID, gateway `cluster_id`, and a stable failure reason (GTW-BOOT-10), so a cross-cluster failure can be told apart from a gateway rejection.

#### Scenario: GTW-BOOT-09.01 -- Gateway on another managed cluster uses its public route

- GIVEN gw-1 runs on managed cluster `aws-spoke` and has a completed `DefaultWorkspaceBootstrapReady` condition
- AND the API server's control plane is registered as cluster `hub`
- WHEN an authorized caller lists gw-1 service accounts
- THEN the hub control plane SHALL call gw-1's public route with a token for gw-1's bootstrap admin
- AND SHALL NOT read or write any Secret in its own cluster for gw-1

#### Scenario: GTW-BOOT-09.02 -- Missing remote bootstrap admin is reported, not created

- GIVEN gw-1 runs on managed cluster `aws-spoke`
- AND Keycloak has no bootstrap admin client for gw-1
- WHEN the hub control plane receives a workspace call for gw-1
- THEN it SHALL fail with reason `ADMIN_UNAVAILABLE`
- AND SHALL NOT provision a bootstrap admin for gw-1

#### Scenario: GTW-BOOT-09.03 -- Local gateway keeps the in-cluster route

- GIVEN gw-2 runs on the same managed cluster as the API server's control plane
- WHEN an authorized caller grants a user the gateway `user` tier on gw-2
- THEN the control plane SHALL call gw-2 through in-cluster DNS with gw-2's client TLS Secret

### Requirement: GTW-BOOT-10 -- Failure Responses and Reason Codes

Clients branch on the error `code` of a failed bootstrap and on the `workspace_visibility.code` of a degraded list, so these values are part of the public contract.

#### Control-plane failure reasons

When an `AddMember` or workspace-visibility call fails, the control plane SHALL return a gRPC status whose `ErrorInfo` detail (domain `hypershell.default-workspace-bootstrap`) carries one of these stable reasons. The reason SHALL NOT contain provider detail or the bootstrap-admin credential (GTW-BOOT-02).

| Reason                        | Meaning                                                                                                                             |
| ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `ADMIN_UNAVAILABLE`           | The gateway bootstrap admin could not be prepared (local gateway) or found in Keycloak (gateway on another cluster, GTW-BOOT-09.02) |
| `ADMIN_AUTHENTICATION_FAILED` | The bootstrap admin could not get a token from Keycloak                                                                             |
| `GATEWAY_CONNECTION_FAILED`   | The control plane could not connect to the gateway, including a gateway on another cluster with no `https` route address            |
| `GATEWAY_UNSUPPORTED`         | The gateway does not implement the membership call                                                                                  |
| `GATEWAY_DENIED`              | The gateway denied the bootstrap admin's request                                                                                    |
| `WORKSPACE_REJECTED`          | The gateway rejected the membership request itself                                                                                  |

A control plane that has not yet registered its own cluster ID SHALL return gRPC `Unavailable` without a reason (GTW-BOOT-09).

The API server SHALL log the reason (GTW-BOOT-09) and SHALL translate it into a fixed, human-readable `message` for the API response. It SHALL NOT forward the gRPC error text. A failure that carries no recognized reason SHALL get a message based on the gRPC status: a timeout message for `DeadlineExceeded`, a "could not reach the service" message for `Unavailable`, and a generic message otherwise. Bootstrap messages describe adding a member; visibility messages describe reading workspace memberships. During a gateway-access request, the API server ends each of these calls at the dependency deadline of that request (`gateway-access-management.spec.md`, GTW-ACC-17). A default-workspace membership worker ends each attempt at its attempt timeout (GTW-ACC-19, GTW-BOOT-04). A call that a deadline ends gets the timeout message.

#### Failed membership attempts

A failed attempt of a default-workspace membership worker, for a grant (GTW-BOOT-03) or a service account (GTW-BOOT-04), SHALL record one of these codes as the `reason`, and the matching `message`, of the `failed` `default_workspace` state (`gateway-access-management.spec.md`, GTW-ACC-19). The grant or service account itself does not fail, and the worker retries:

| `reason`                                  | When                                                                                                                     |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| `default_workspace_bootstrap_failed`      | The control plane call failed; `message` is the translated reason                                                        |
| `default_workspace_bootstrap_unavailable` | The API server has no default-workspace provisioner configured, or the control plane does not support the bootstrap call |
| `default_workspace_bootstrap_audit_failed` | The bootstrap failed and its failure audit record (GTW-BOOT-07.02) could not be saved                                   |
| `default_workspace_bootstrap_invalid`     | The API server built an incomplete bootstrap request (for example, a missing gateway namespace or subject)               |

A worker MAY also record a reason of its own for a check it makes before the call, such as an unready gateway OIDC client or a failed read of the gateway or account. Such a reason is also stable, and its `message` names the check.

A failed attempt leaves nothing to clean up: the grant keeps its role binding, and the service account stays `ready`. A caller that does not want the membership can revoke the grant or delete the account; the worker then stops (GTW-ACC-19, GTW-BOOT-04.06).

The access facade returns its generic `service-unavailable` code, not a `default_workspace_*` code, when the API server has no bootstrap service at all.

#### Degraded workspace visibility codes

A list that degrades under GTW-BOOT-08.03 SHALL report the cause in `workspace_visibility.code` and `workspace_visibility.message`. Only `503` and `409` lookup failures degrade a list. Any other failure, such as a missing gateway or an internal error, SHALL fail the request.

| List                     | `workspace_visibility.code`               | Cause                                                                                                                                                                                                                                     |
| ------------------------ | ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Access, service accounts | `workspace_visibility_unavailable`        | The control plane lookup failed; `message` is the translated reason. The service-account list also uses this code when the gateway has no completed `DefaultWorkspaceBootstrapReady` condition or the API server has no bootstrap service |
| Access, service accounts | `default_workspace_bootstrap_unavailable` | The API server has no default-workspace provisioner configured                                                                                                                                                                            |
| Service accounts         | `gateway_not_ready`                       | The gateway OIDC client is not ready                                                                                                                                                                                                      |
| Access                   | `service-unavailable`                     | The gateway has no completed `DefaultWorkspaceBootstrapReady` condition, the API server has no bootstrap service, or a `user` row's directory subject could not be resolved                                                               |
| Access                   | `conflict`                                | The gateway OIDC client is not ready                                                                                                                                                                                                      |

#### Scenario: GTW-BOOT-10.01 -- Bootstrap failure reports a translated reason

- GIVEN gw-1 has a completed `DefaultWorkspaceBootstrapReady` condition
- AND the control plane cannot sign in to Keycloak as gw-1's bootstrap admin
- WHEN an authorized caller grants user B the gateway `user` tier
- THEN the grant SHALL succeed with `default_workspace` `status` `pending`
- AND after the worker's attempt, the access list SHALL show `default_workspace` `status` `failed` with `reason` `default_workspace_bootstrap_failed`
- AND the `message` SHALL say that HyperShell could not sign in to Keycloak as the gateway's bootstrap admin

#### Scenario: GTW-BOOT-10.02 -- Failed service-account bootstrap keeps the account

- GIVEN gw-1 has a completed `DefaultWorkspaceBootstrapReady` condition
- AND OpenShell rejects the `AddMember` call
- WHEN a caller creates an `openshell-user` OpenShellGatewayServiceAccount without opting out
- THEN the creation SHALL succeed and HyperShell SHALL keep the account
- AND after the worker's attempt, the account SHALL show `default_workspace` `status` `failed` with `reason` `default_workspace_bootstrap_failed` and the translated `message`

#### Scenario: GTW-BOOT-10.04 -- Degraded list reports a stable code

- GIVEN the control plane cannot connect to gw-1
- WHEN an authorized caller lists gw-1 service accounts and at least one account exists
- THEN the list SHALL return its rows
- AND `workspace_visibility` SHALL have `status` `unavailable`, `code` `workspace_visibility_unavailable`, and a `message` saying HyperShell could not connect to the OpenShell gateway to read workspace memberships
