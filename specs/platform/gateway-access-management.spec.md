# Gateway Access Management Specification

**Date:** 2026-10-05
**Status:** Draft
**Applies to:** `components/api-server` roleBindings/roles/gateways/users plugins and RBAC middleware, `components/control-plane` Keycloak client and RoleBinding reconciler, `components/sdk-typescript`, `components/web-console` BFF
**Parent:** `security/rbac-enforcement.spec.md` -- scope-aware RBAC model and RoleBinding storage
**Related:** `openshell-gateway-keycloak.spec.md` -- per-gateway Keycloak clients and the OIDC Role Bridge; `openshell-gateway-service-accounts.spec.md` -- gateway-nested sub-resource and role capping; `registered-users.spec.md` -- registered User records and the read-only users inventory; `platform-service-accounts.spec.md` -- PlatformServiceAccounts as grant subjects; `data-model.spec.md` -- Gateway, Role, RoleBinding, and User kinds; `web-console/gateway-access-management.spec.md` -- the Manage access console surface

---

## Purpose

This specification defines **gateway access management**: how a gateway's administrators grant, change, and revoke other users' access to a single gateway, and how those grants are projected into per-gateway Keycloak client roles so the granted users receive the same gateway access through the `openshell` CLI as they do in the management plane.

Access is already modeled as per-gateway `RoleBinding` records and already projected into Keycloak by the control plane's OIDC Role Bridge (`openshell-gateway-keycloak.spec.md`). This specification:

1. Adds a third per-gateway role, `gateway:admin`, forming the hierarchy **Owner > Admin > Viewer**. Owners may delete the gateway and assign other owners; admins manage the Admin and User tiers only.
2. Defines a gateway-scoped **access facade** (`/api/hypershell/v1/gateways/{gateway_id}/access`) that presents enriched access grants, atomic role changes, and last-owner protection in application language, over the existing RoleBinding storage and watch events.
3. Defines a **Keycloak directory search** so administrators can grant access to any user in the Keycloak realm, including users who have never signed in to HyperShell, pre-provisioning a HyperShell `User` record on grant.
4. Aligns the Keycloak Role Bridge documentation with the implemented behavior (owner and admin both receive `openshell-admin` and `openshell-user`).

### Role vocabulary

The management plane distinguishes three per-gateway roles. The gateway (and therefore the console and the `openshell` CLI) distinguishes only two tiers, **Admin** and **User**, which correspond to the Keycloak client roles `openshell-admin` and `openshell-user`.

The three per-gateway roles form a strict hierarchy, **Owner > Admin > Viewer**:

| Management-plane role | Who holds it | Console label | Capabilities beyond the lower tier | Keycloak client roles |
| --- | --- | --- | --- | --- |
| `gateway:owner` | One or more; grantable; the creator is the first owner | Owner | Delete the gateway; grant/change/revoke any role including `gateway:owner` | `openshell-admin`, `openshell-user` |
| `gateway:admin` | Zero or more; grantable; removable | Admin | Read/update the gateway; grant/change/revoke `gateway:admin` and `gateway:viewer` | `openshell-admin`, `openshell-user` |
| `gateway:viewer` | Zero or more; grantable; removable | User | Read-only | `openshell-user` |

`gateway:owner` and `gateway:admin` are indistinguishable **to the gateway**: both are gateway administrators and receive the same Keycloak client roles. Their difference is entirely a management-plane concern -- only owners may delete the gateway and assign other owners. A gateway always retains at least one owner (GTW-ACC-07).

Separately, `platform:admin` (a global, Keycloak-sourced role, not a per-gateway role) has **owner-equivalent access-management authority on every gateway**: it may list, grant, change, and revoke any tier (including `gateway:owner`) and search the directory, without holding any per-gateway binding (GTW-ACC-08). It is purely a management-plane authority: it confers **no gateway login** (no Keycloak client roles) unless the `platform:admin` is separately granted a per-gateway binding, so a platform administrator managing a gateway's access does not thereby gain `openshell` CLI access to it.

The creator (the auto-provisioned first owner, `security/rbac-enforcement.spec.md`) holds no capability beyond any other owner; ownership is shared and transferable among owners, and the first owner is not distinguished from the others in the access list.

## Non-Goals

- Identity-provider **group** grants. Access is granted to individual users only. Group-based access remains unresolved.
- Changing how `platform:admin`, `gateway:creator`, or Keycloak realm roles are assigned. Those remain Keycloak-sourced (`security/rbac-enforcement.spec.md`).
- Using Keycloak Organizations (the Keycloak feature). "Keycloak organization" in requirements means the configured realm's user directory; tenancy stays RBAC-based.

## Requirements

### Requirement: GTW-ACC-01 -- Granted Administrator Role

The platform SHALL define a per-gateway built-in role `gateway:admin` representing a granted gateway administrator, below `gateway:owner` in the hierarchy.

`gateway:admin` SHALL confer, on its bound gateway:

- Read and update the gateway. The only user-writable field on update is `name`
  (rename); all other gateway fields are control-plane-managed and read-only to users
  (see [`data-model.spec.md`](data-model.spec.md), "Requirement: Gateway Field Ownership
  and Write Policy", PLAT-DATA-23). `can_edit` (below) authorizes this rename-only `PATCH`.
- Manage access **for the Admin and User tiers only**: grant, change, and revoke `gateway:admin` and `gateway:viewer` bindings (GTW-ACC-08).
- Create and manage all OpenShellGatewayServiceAccounts on the gateway, selecting `openshell-user` or `openshell-admin` (GTW-ACC-12).

`gateway:admin` SHALL NOT delete the gateway, and SHALL NOT grant, change, or revoke the Owner tier (`gateway:owner`). Deleting a gateway SHALL require `gateway:owner` or `platform:admin`; assigning an owner SHALL require `gateway:owner` or `platform:admin` (GTW-ACC-08).

The Gateway REST resource SHALL advertise a read-only, per-caller `can_delete` boolean on `GET` (list and single) responses, computed from the authenticated caller's current bindings with the **same check that authorizes `DELETE`** (`gateway:owner` on that gateway, or `platform:admin`). `can_delete` is advisory: it exists so clients (console, CLI) can disable a delete affordance the API would reject, and SHALL NOT weaken enforcement. The API server SHALL remain the authorization boundary and SHALL enforce delete authorization on `DELETE` regardless of `can_delete`. When authentication is off (local development; enforcement off, SEC-RBAC-14 of `security/rbac-enforcement.spec.md`), there is no caller identity to check, every delete is permitted, and `can_delete` SHALL be `true`.

The Gateway REST resource SHALL likewise advertise a read-only, per-caller `can_edit` boolean, computed from the **same check that authorizes `PATCH`** (`gateway:owner` or `gateway:admin` on that gateway; a `gateway:viewer` and a `platform:admin` without a per-gateway binding may not edit). It is advisory in the same way (clients disable an edit/rename affordance the API would reject) and SHALL NOT weaken enforcement; the server stays authoritative on `PATCH`. When authentication is off (local development; enforcement off, SEC-RBAC-14 of `security/rbac-enforcement.spec.md`), `can_edit` SHALL be `true`.

`gateway:admin` SHALL be stored and granted exactly like other per-gateway bindings: a `RoleBinding` with `scope=gateway` and a `gateway_id`. It SHALL NOT be a JWT-synced role and SHALL NOT be assignable via Keycloak realm roles.

A user holding `gateway:admin` on a gateway SHALL see that gateway in list and get results (gateway visibility follows any per-gateway binding).

#### Scenario: GTW-ACC-01.01 -- Granted admin can manage the gateway but not delete it

- GIVEN user B has `gateway:admin` on gw-1
- WHEN user B calls `PATCH /api/hypershell/v1/gateways/gw-1`
- THEN the request SHALL be authorized
- WHEN user B calls `DELETE /api/hypershell/v1/gateways/gw-1`
- THEN the response SHALL be `403 Forbidden`

#### Scenario: GTW-ACC-01.02 -- Granted admin sees the gateway

- GIVEN user B has `gateway:admin` on gw-1 and no other bindings
- WHEN user B calls `GET /api/hypershell/v1/gateways`
- THEN the response SHALL include gw-1

#### Scenario: GTW-ACC-01.03 -- can_delete reflects the caller's delete authorization

- GIVEN user A demoted their own access on gw-1 from `gateway:owner` to the User tier (`gateway:viewer`), and user C remains an owner
- WHEN user A calls `GET /api/hypershell/v1/gateways/gw-1`
- THEN the response `can_delete` SHALL be `false`
- AND a `DELETE /api/hypershell/v1/gateways/gw-1` by user A SHALL return `403`
- WHEN user C (a `gateway:owner`) or a `platform:admin` calls `GET /api/hypershell/v1/gateways/gw-1`
- THEN the response `can_delete` SHALL be `true`

#### Scenario: GTW-ACC-01.04 -- can_edit reflects the caller's edit authorization

- GIVEN user V holds `gateway:viewer` on gw-1
- WHEN user V calls `GET /api/hypershell/v1/gateways/gw-1`
- THEN the response `can_edit` SHALL be `false`
- AND a `PATCH /api/hypershell/v1/gateways/gw-1` by user V SHALL return `403`
- WHEN a `gateway:owner` or `gateway:admin` of gw-1 calls `GET /api/hypershell/v1/gateways/gw-1`
- THEN the response `can_edit` SHALL be `true`

---

### Requirement: GTW-ACC-02 -- Keycloak Role Bridge Mapping

The control plane SHALL map per-gateway HyperShell roles to per-gateway Keycloak client roles as follows:

| HyperShell role | Keycloak client roles |
| --- | --- |
| `gateway:owner` | `openshell-admin`, `openshell-user` |
| `gateway:admin` | `openshell-admin`, `openshell-user` |
| `gateway:viewer` | `openshell-user` |

A gateway administrator (owner or admin) SHALL therefore hold **both** `openshell-admin` and `openshell-user` on that gateway's Keycloak client; a standard user SHALL hold only `openshell-user`. This supersedes any prior "highest-privilege single role" description.

On every RoleBinding event (created, updated, deleted) for a gateway-scoped binding, the control plane SHALL reconcile the bound user's Keycloak client roles on that gateway to the **exact union** of client roles implied by the user's current surviving bindings on that gateway: it SHALL assign any missing client role and remove any client role no longer backed by a surviving binding. This makes role changes and demotions converge correctly and makes repeated events idempotent.

The removal step SHALL fail **open**. When a delete event would reduce the computed union to **empty** -- removing the user's last client role(s) on the gateway -- the control plane SHALL positively confirm that no binding survives before revoking, and SHALL requeue rather than revoke on an unconfirmed or inconsistent read (GTW-ACC-15). A successful-but-empty `ListRoleBindings` result is not, by itself, proof that the user has no surviving access.

The Role Bridge SHALL NOT depend solely on the `WatchRoleBindings` event stream for delivery. The control plane SHALL also seed and periodically resync the RoleBinding reconciler from `ListRoleBindings` so an owner grant is recovered even when an event is missed or the stream goes silent (`control-plane.spec.md`, "Requirement: Role Binding Resync" and "Requirement: Watch Stream Liveness"). The resync applies the same union reconciliation and is idempotent.

#### Scenario: GTW-ACC-02.01 -- Admin grant assigns both client roles

- GIVEN gw-1 has a provisioned Keycloak client
- WHEN a `gateway:admin` binding for user B on gw-1 is created
- THEN the control plane SHALL assign `openshell-admin` and `openshell-user` to user B on gw-1's Keycloak client

#### Scenario: GTW-ACC-02.02 -- Demotion strips the admin client role

- GIVEN user B holds `gateway:admin` on gw-1 (Keycloak `openshell-admin` + `openshell-user`)
- WHEN user B's access is changed to `gateway:viewer`
- THEN the control plane SHALL remove `openshell-admin` from user B on gw-1's Keycloak client
- AND `openshell-user` SHALL remain

#### Scenario: GTW-ACC-02.03 -- Overlapping bindings keep the union

- GIVEN user B holds both `gateway:viewer` and `gateway:admin` on gw-1
- WHEN the `gateway:viewer` binding is deleted
- THEN `openshell-user` SHALL remain assigned to user B on gw-1 (still backed by the `gateway:admin` binding)
- AND `openshell-admin` SHALL remain assigned

---

### Requirement: GTW-ACC-15 -- Confirmed Revocation of a User's Last Gateway Roles

The Role Bridge reconcile (GTW-ACC-02) SHALL fail **open** consistently across both read outcomes that can precede a revoke: an RPC error AND a successful-but-empty binding list. It SHALL never revoke a user's **last** surviving Keycloak client role(s) on a gateway on the strength of a single, successful-but-empty `ListRoleBindings` result carried with a delete event. Such a result SHALL be treated as **unproven**, not authoritative, until it is confirmed, because a transient or partial read during a cross-gateway delete burst would otherwise be amplified into a full wipe of the user's console access on every gateway.

When the control plane handles an `EventDeleted` for a gateway-scoped binding and, after excluding the deleted binding by id (GTW-ACC-02), the computed desired client-role set is **empty** (the reconcile is about to remove the user's last role(s) on this gateway's Keycloak client), the control plane SHALL re-confirm the absence with a second authoritative read before removing any client role. The confirming read SHALL be scoped to the same `(user_id, gateway_id)` and the control plane's own cluster filter, and SHALL apply the same deleted-binding exclusion. This mirrors the gateway seed's point-read confirmation of absence before pruning (`control-plane.spec.md`, CTRL-CORE-02 "gRPC Watch Streams"), which confirms a resource is gone rather than inferring it from one snapshot.

The control plane SHALL proceed to the full revoke **only** when the confirming read succeeds AND again returns zero surviving bindings. If the confirming read returns an error, or returns any surviving binding, the control plane SHALL NOT revoke; it SHALL return a retryable error so the event is requeued, exactly as it already does when the first `ListRoleBindings` returns an RPC error.

This guard SHALL NOT alter the paths that are already backed by a surviving binding:

- When the desired set is **non-empty** (an assignment, or a demotion such as `gateway:admin` to `gateway:viewer` that strips `openshell-admin` while retaining `openshell-user`), the reconcile SHALL proceed without the extra confirmation; every retained and removed role is backed by a surviving binding (GTW-ACC-02).
- A genuine removal of a user's last binding on a gateway SHALL still revoke both `openshell-admin` and `openshell-user`, once the confirming read returns a consistent empty set.
- The confirmation SHALL be per `(user_id, gateway_id)`; concurrent delete events for the same user across different gateways SHALL each confirm independently against their own gateway client.
- A confirmed revoke that re-runs SHALL remain an idempotent no-op.

This requirement hardens only the delete-driven revoke path; the periodic resync restores missing assignments and never revokes (`control-plane.spec.md`, CTRL-CORE-08 "Role Binding Resync").

#### Scenario: GTW-ACC-15.01 -- A still-backed role is not revoked on an unconfirmed empty read

- GIVEN user B still holds a surviving `gateway:viewer` binding on gw-1, so `openshell-user` is still backed
- WHEN an `EventDeleted` for a role binding on gw-1 is handled and the first `ListRoleBindings` returns an empty list (a transient or partial result)
- AND the confirming read returns the surviving `gateway:viewer` binding
- THEN the control plane SHALL NOT remove `openshell-user` or `openshell-admin` from user B on gw-1's Keycloak client
- AND it SHALL return a retryable error so the event is requeued

#### Scenario: GTW-ACC-15.02 -- Genuine last-binding delete revokes after a consistent empty confirmation

- GIVEN user B's last binding on gw-1 has been deleted and no binding for B on gw-1 survives
- WHEN the `EventDeleted` is handled and both the first `ListRoleBindings` and the confirming read return an empty list
- THEN the control plane SHALL remove both `openshell-admin` and `openshell-user` from user B on gw-1's Keycloak client

#### Scenario: GTW-ACC-15.03 -- Demotion is not subject to the extra confirmation

- GIVEN user B holds `gateway:admin` on gw-1 and is demoted to `gateway:viewer`, leaving one surviving `gateway:viewer` binding
- WHEN the resulting event is reconciled and the computed desired set is `{openshell-user}` (non-empty)
- THEN the control plane SHALL remove `openshell-admin` and keep `openshell-user` without issuing a confirming read

#### Scenario: GTW-ACC-15.04 -- A confirming-read error blocks the revoke

- GIVEN an `EventDeleted` on gw-1 whose first `ListRoleBindings` returns an empty list
- WHEN the confirming read returns an RPC error
- THEN the control plane SHALL NOT remove any client role from the user on gw-1's Keycloak client
- AND it SHALL return a retryable error so the event is requeued

---

### Requirement: GTW-ACC-03 -- Gateway Access List

The API server SHALL expose `GET /api/hypershell/v1/gateways/{gateway_id}/access`, returning the list of access grants on the gateway as an enriched, paginated collection.

Each grant item SHALL expose:

| Field | Type | Notes |
| --- | --- | --- |
| `role_binding_id` | string | The backing RoleBinding id; informational only. Change (GTW-ACC-05) and revoke (GTW-ACC-06) are keyed by `user_id` in the URL and operate on all of that user's bindings on the gateway, not by `role_binding_id` |
| `user_id` | string | HyperShell User id |
| `username` | string | `User.username` (= Keycloak `preferred_username`); the console "User ID" column. For a PlatformServiceAccount row, the username of its account user |
| `name` | string | The display name; the console "Name" column. For a person, `User.name`, when present. For a PlatformServiceAccount row, the current `name` of the PlatformServiceAccount record (`platform-service-accounts.spec.md`, PLAT-PSA-09) |
| `email` | string | Optional |
| `service_account_id` | string | The PlatformServiceAccount ID. Present only on PlatformServiceAccount rows; it is the service-account marker |
| `client_id` | string | The stored client ID of the PlatformServiceAccount (`hs-psa-{service-account-id}`). Present only on PlatformServiceAccount rows; absent for people |
| `can_view_service_account` | boolean | `true` when the caller may read the PlatformServiceAccount under PLAT-PSA-06: the caller is an owner of the account, a `platform:admin`, or the account itself. Present only on PlatformServiceAccount rows; absent for people. Computed for the caller at read time, in the same query as the list, without one lookup per row. The console links an account name to the account page only when it is `true` (`web-console/gateway-access-management.spec.md`, WEB-ACC-02) |
| `role` | string | `owner`, `admin`, or `user` (the console tier) mapping to `gateway:owner`, `gateway:admin`, `gateway:viewer` |
| `granted_at` | date-time | Binding creation time |
| `workspaces` | array of strings | Gateway-scoped workspace names for `user`-tier rows. The API returns an empty array for `owner` and `admin` rows; the console displays **Admin** for those roles (`default-workspace-membership-bootstrap.spec.md`, GTW-BOOT-08) |
| `default_workspace` | object | The state of the reserved `default` workspace membership of a `user`-tier row (GTW-ACC-19): `status` (`pending`, `ready`, or `failed`), and `reason` (a stable code) and `message` (human-readable) when `status` is `failed`. Present only on `user`-tier rows whose membership HyperShell tracks; absent for `owner` and `admin` rows, for a grant that skipped the bootstrap, and for a gateway without a completed `DefaultWorkspaceBootstrapReady` condition |

The response SHALL be assembled server-side with the user fields already joined; it SHALL NOT require the caller to perform one lookup per row. The endpoint SHALL support `search`, a `role` filter, a `type` filter, the `workspace` filter (`default-workspace-membership-bootstrap.spec.md`), pagination, and ordering, following the shared list contract:

| Parameter | Accepted values | Default | Effect |
| --- | --- | --- | --- |
| `search` | Any text | None | Case-insensitive substring match over `username`, `name`, and `client_id`. Search terms SHALL be treated as literals (wildcard/escape semantics handled server-side) |
| `role` | `owner`, `admin`, or `user` | All roles | Only grants of that tier |
| `type` | `user` or `service_account` | Both types | `user` returns only rows of people. `service_account` returns only PlatformServiceAccount rows |
| `sort` | `granted_at`, `username`, `name`, or `role` | `granted_at` | Sort field. `name` SHALL sort by the `name` value that the row shows, so a PlatformServiceAccount sorts by its current name. Rows with equal sort values SHALL be ordered by user ID ascending, so paging is stable |
| `order` | `asc` or `desc` | `desc` | Sort direction |

The API SHALL return `400 Bad Request` for a `role`, `type`, `sort`, or `order` value outside the accepted values. The API SHALL apply `search`, `role`, `type`, and `workspace` before it calculates `total` and pages, so `total` counts exactly the rows that match.

A rename of a PlatformServiceAccount SHALL show in `name`, `search`, and the `name` sort on the next read, without a change to the account user record.

Any caller with a binding on the gateway (owner, admin, or viewer), `platform:admin`, `dashboard:viewer` (`security/rbac-enforcement.spec.md` SEC-RBAC-37), or `fleet:reader` (SEC-RBAC-29) SHALL be authorized to read the access list. `dashboard:viewer` and `fleet:reader` read it without management capability: unless a per-gateway binding grants more, the capabilities returned to them SHALL report `can_manage_access` and `can_manage_owners` as `false`, and every access-management operation (GTW-ACC-08) SHALL refuse them. Callers with no access to the gateway SHALL receive `404` (existence not disclosed, per `security/rbac-enforcement.spec.md`). A caller that reads the list without a binding on the gateway (`dashboard:viewer` or `fleet:reader`) SHALL receive `404` when the gateway does not exist, not an empty list, so the outside prober can tell a deleted canary gateway from a healthy one (`observability/outside-prober.spec.md` OBS-PRB-13.08).

#### Scenario: GTW-ACC-03.01 -- Owner lists access

- GIVEN gw-1 has two `gateway:owner`, one `gateway:admin`, and two `gateway:viewer` grants
- WHEN an owner calls `GET /api/hypershell/v1/gateways/gw-1/access`
- THEN the response SHALL contain five items with `username`, `name`, and `role` populated
- AND exactly two items SHALL have `role: owner`

#### Scenario: GTW-ACC-03.02 -- Filter by role and search by name

- WHEN a caller requests the access list with `role=user` and `search=ali`
- THEN only `user`-tier grants whose username or name contains `ali` SHALL be returned

#### Scenario: GTW-ACC-03.03 -- Non-member cannot read the access list

- GIVEN user C has no binding on gw-1 and is not `platform:admin`
- WHEN user C calls `GET /api/hypershell/v1/gateways/gw-1/access`
- THEN the response SHALL be `404`

#### Scenario: GTW-ACC-03.04 -- Renamed PlatformServiceAccount shows its current name

- GIVEN the PlatformServiceAccount `fleet-bot` holds `gateway:viewer` on gw-1
- AND an owner renames `fleet-bot` to `deploy-bot`
- WHEN a caller lists access on gw-1
- THEN the row of the account SHALL have `name` `deploy-bot`
- AND a request with `search=deploy` SHALL return that row
- AND a request with `search=fleet` SHALL NOT return that row
- AND a request with `sort=name` SHALL place that row by `deploy-bot`

#### Scenario: GTW-ACC-03.05 -- Search by client ID

- GIVEN the PlatformServiceAccount `fleet-bot` with client ID `hs-psa-35GtY7` holds `gateway:viewer` on gw-1
- WHEN a caller lists access on gw-1 with `search=hs-psa-35GtY7`
- THEN the response SHALL contain the row of `fleet-bot`

#### Scenario: GTW-ACC-03.06 -- Type filter with totals and paging

- GIVEN gw-1 has grants for three people and two PlatformServiceAccounts
- WHEN a caller lists access on gw-1 with `type=service_account` and `size=1`
- THEN `total` SHALL be `2`
- AND the page SHALL contain one PlatformServiceAccount row
- WHEN the caller requests `type=user`
- THEN `total` SHALL be `3` and every row SHALL be a person
- WHEN the caller omits `type`
- THEN `total` SHALL be `5`

#### Scenario: GTW-ACC-03.07 -- Client ID only on PlatformServiceAccount rows

- GIVEN gw-1 has grants for user B and for the PlatformServiceAccount `fleet-bot`
- WHEN a caller lists access on gw-1
- THEN the row of `fleet-bot` SHALL contain `service_account_id` and `client_id` `hs-psa-{fleet-bot ID}`
- AND the row of user B SHALL contain neither `service_account_id` nor `client_id`

#### Scenario: GTW-ACC-03.08 -- Unknown type is rejected

- WHEN a caller lists access with `type=robot`
- THEN the response SHALL be `400`

#### Scenario: GTW-ACC-03.09 -- Caller's view of each PlatformServiceAccount row

- GIVEN `fleet-bot` and `security-scanner` hold roles on gw-1
- AND user A owns gw-1 and `fleet-bot`, and does not own `security-scanner`
- WHEN user A lists access on gw-1
- THEN the row of `fleet-bot` SHALL have `can_view_service_account` `true`
- AND the row of `security-scanner` SHALL have `can_view_service_account` `false`
- AND rows of people SHALL NOT contain `can_view_service_account`
- WHEN a `platform:admin` lists access on gw-1
- THEN both rows SHALL have `can_view_service_account` `true`

#### Scenario: GTW-ACC-03.10 -- Fleet reader reads the access list without management capability

- GIVEN user F holds only `fleet:reader` and has no binding on gw-1
- AND gw-1 has one `gateway:owner` and two `gateway:viewer` grants
- WHEN user F calls `GET /api/hypershell/v1/gateways/gw-1/access`
- THEN the response SHALL be `200` with three items
- AND `can_manage_access` and `can_manage_owners` SHALL be `false`
- AND a grant, role change, or revoke on gw-1 by user F SHALL be refused with
  `403` (GTW-ACC-08)

#### Scenario: GTW-ACC-03.11 -- Fleet reader cannot view any PlatformServiceAccount from the access list

Source: the `can_view_service_account` field definition above (resolved gap from
the spec review of issue #1469). The field is `true` only for an owner of the
account, a `platform:admin`, or the account itself; `fleet:reader` is none of
these.

- GIVEN user F holds only `fleet:reader`, has no binding on gw-1, and owns no
  PlatformServiceAccount
- AND PlatformServiceAccount `fleet-bot` holds a role on gw-1
- WHEN user F calls `GET /api/hypershell/v1/gateways/gw-1/access`
- THEN the row of `fleet-bot` SHALL have `can_view_service_account` `false`

#### Scenario: GTW-ACC-03.12 -- Fleet reader gets 404 for a missing gateway

Source: the `404` rule of this requirement and OBS-PRB-13.08 (resolved gap from
the review of issue #1469). Without a binding, nothing else shows that the
gateway exists.

- GIVEN user F holds only `fleet:reader` and gateway gw-9 does not exist
- WHEN user F reads the access list of gw-9
- THEN the response SHALL be `404`, not an empty list

---

### Requirement: GTW-ACC-04 -- Grant Access

The API server SHALL expose `POST /api/hypershell/v1/gateways/{gateway_id}/access` to grant a user `owner`, `admin`, or `user` access to the gateway.

The request SHALL identify the target by exactly one of a directory identity (`username`, or an equivalent Keycloak subject reference returned by GTW-ACC-09) or a PlatformServiceAccount ID (`service_account_id`, `platform-service-accounts.spec.md`, PLAT-PSA-09), and a `role` of `owner`, `admin`, or `user`. The realm directory rules below apply to a directory identity. Granting `owner` SHALL create a `gateway:owner` binding; granting `admin` SHALL create a `gateway:admin` binding; granting `user` SHALL create a `gateway:viewer` binding. Granting (or changing to) the `owner` tier SHALL require the caller to be a `gateway:owner` or `platform:admin` (GTW-ACC-08); `gateway:admin` callers SHALL NOT assign owners.

The target identity SHALL be resolved against the Keycloak realm directory before any binding is created. If the identity does not correspond to a user in the realm, the request SHALL be rejected with `404 Not Found` and a clear error (the person must exist in the realm to be granted access); no `User` record SHALL be pre-provisioned and no binding SHALL be created. Resolution SHALL reuse the directory projection / lookup of GTW-ACC-09.

The request MAY include `skip_default_workspace_bootstrap`. The default value SHALL be `false`. For a `user` grant, setting the value to `true` SHALL suppress the reserved `default` workspace bootstrap (`default-workspace-membership-bootstrap.spec.md`, GTW-BOOT-03). The field SHALL have no effect for `owner` or `admin` grants.

A `user` grant SHALL NOT add the OpenShell member while it handles the request. It SHALL commit the RoleBinding, record the `default` workspace membership as `pending`, and answer with `default_workspace` `status` `pending` (GTW-ACC-19). The state of the gateway SHALL NOT make a grant fail with `503` or `504`.

When the target identity resolves to a realm user that has no existing HyperShell `User` record, the API server SHALL **pre-provision** one from the Keycloak directory record (upsert keyed on `username`, populating `username`, `email`, and `name`) before creating the binding, so the binding references a real `user_id` and the Role Bridge can resolve the Keycloak user by username. Pre-provisioning SHALL use the same upsert semantics as JWT auto-provisioning (`security/rbac-enforcement.spec.md`) and SHALL NOT expand the public users API, which remains read-only (`registered-users.spec.md`).

Granting SHALL be idempotent with respect to the effective role (GTW-ACC-10). On success the endpoint SHALL return the resulting grant item (GTW-ACC-03 shape).

#### Scenario: GTW-ACC-04.01 -- Grant admin to a previously registered user

- GIVEN user B has a HyperShell User record and no binding on gw-1
- WHEN an owner of gw-1 grants B the `admin` role
- THEN a `gateway:admin` binding SHALL be created for B on gw-1
- AND the Role Bridge SHALL assign `openshell-admin` and `openshell-user` to B on gw-1

#### Scenario: GTW-ACC-04.02 -- Grant access to a user who has never signed in

- GIVEN directory user `dana` exists in the Keycloak realm with no HyperShell User record
- WHEN an owner of gw-1 grants `dana` the `user` role
- THEN the API server SHALL pre-provision a User record for `dana` from the directory
- AND SHALL create a `gateway:viewer` binding for `dana` on gw-1
- AND the Role Bridge SHALL assign `openshell-user` to `dana` on gw-1

#### Scenario: GTW-ACC-04.03 -- Owner assigns another owner

- GIVEN user A is an owner of gw-1
- WHEN user A grants user E the `owner` role
- THEN a `gateway:owner` binding SHALL be created for E on gw-1
- AND E SHALL be able to delete gw-1 and assign further owners

#### Scenario: GTW-ACC-04.04 -- Admin cannot assign an owner

- GIVEN user B holds `gateway:admin` on gw-1 (not an owner)
- WHEN user B grants user E the `owner` role
- THEN the request SHALL be rejected with `403`

#### Scenario: GTW-ACC-04.05 -- Unknown role is rejected

- WHEN a caller posts an access grant with a role that is not `owner`, `admin`, or `user`
- THEN the request SHALL be rejected with `400`

#### Scenario: GTW-ACC-04.06 -- Grant to a user not in the realm is rejected

- GIVEN identity `ghost` does not exist in the Keycloak realm
- WHEN an owner of gw-1 grants `ghost` any role
- THEN the request SHALL be rejected with `404` and a clear error
- AND no `User` record SHALL be pre-provisioned and no binding SHALL be created for `ghost`

---

### Requirement: GTW-ACC-05 -- Change Role

The API server SHALL expose `PATCH /api/hypershell/v1/gateways/{gateway_id}/access/{user_id}` to change a user's access among `owner`, `admin`, and `user`.

The change SHALL be atomic: the user SHALL NOT be left with zero gateway access or with conflicting bindings at any observable point. The server SHALL converge the user's gateway bindings to exactly the requested tier (a single `gateway:owner`, `gateway:admin`, or `gateway:viewer` binding) within one transaction.

**Mechanism.** When the user holds a single binding on the gateway (the normal case under GTW-ACC-10), the change SHALL be implemented by updating that `RoleBinding`'s `role_id` **in place**, emitting one `RoleBinding` `UPDATED` watch event -- not delete-then-create -- so there is no window in which the user has no binding. The generic `role_bindings` REST resource remains create/delete-only publicly (`data-model.spec.md`); the in-place role change is an internal mutation performed by the access facade / service layer, and the control plane's Role Bridge handles the `UPDATED` event by reconciling to the client-role union (GTW-ACC-02, `openshell-gateway-keycloak.spec.md`). The reconcile is union-based and reads live bindings, so it remains correct even if an implementation instead converges by adjusting individual bindings.

Promoting a user to `owner`, or demoting a user from `owner`, SHALL require the caller to be a `gateway:owner` (GTW-ACC-08). Demoting an owner SHALL be rejected if that owner is the last remaining owner (GTW-ACC-07). Changing to a role the user already holds SHALL be a no-op success (GTW-ACC-10).

A change to the `user` tier SHALL make no control-plane call. It SHALL change the role, record the `default` workspace membership as `pending`, and answer with `default_workspace` `status` `pending` (GTW-ACC-19). A change away from the `user` tier SHALL stop tracking the membership.

#### Scenario: GTW-ACC-05.01 -- Promote a user to admin

- GIVEN user B holds `gateway:viewer` on gw-1
- WHEN an admin of gw-1 PATCHes B's access to `admin`
- THEN B SHALL hold exactly `gateway:admin` on gw-1 afterward
- AND the Role Bridge SHALL add `openshell-admin` for B on gw-1

#### Scenario: GTW-ACC-05.02 -- Owner promotes an admin to owner

- GIVEN user B holds `gateway:admin` on gw-1 and user A is an owner
- WHEN user A PATCHes B's access to `owner`
- THEN B SHALL hold exactly `gateway:owner` on gw-1 afterward

#### Scenario: GTW-ACC-05.03 -- Admin cannot promote to owner

- GIVEN user B holds `gateway:admin` on gw-1 (not an owner) and user C holds `gateway:viewer`
- WHEN user B PATCHes C's access to `owner`
- THEN the response SHALL be `403`

#### Scenario: GTW-ACC-05.04 -- Role change never drops access mid-flight

- GIVEN user B holds `gateway:admin` on gw-1
- WHEN B's access is changed to `user`
- THEN at no observable point SHALL B have zero bindings on gw-1
- AND B SHALL end with exactly `gateway:viewer`

---

### Requirement: GTW-ACC-06 -- Revoke Access

The API server SHALL expose `DELETE /api/hypershell/v1/gateways/{gateway_id}/access/{user_id}` to revoke a user's access to the gateway.

Revocation SHALL remove the user's `gateway:owner`, `gateway:admin`, and/or `gateway:viewer` bindings on the gateway and SHALL cause the Role Bridge to remove the corresponding Keycloak client roles for that user on that gateway's client. Revoking a user who holds `gateway:owner` SHALL require the caller to be a `gateway:owner` (GTW-ACC-08), and SHALL be rejected if that user is the last remaining owner (GTW-ACC-07).

#### Scenario: GTW-ACC-06.01 -- Revoke a granted admin

- GIVEN user B holds `gateway:admin` on gw-1
- WHEN an owner or admin of gw-1 revokes B's access
- THEN B SHALL hold no binding on gw-1
- AND the Role Bridge SHALL remove `openshell-admin` and `openshell-user` for B on gw-1's Keycloak client

#### Scenario: GTW-ACC-06.02 -- An owner may revoke their own access when another owner remains

- GIVEN users A and E both hold `gateway:owner` on gw-1
- WHEN user A revokes their own access
- THEN the request SHALL succeed and A SHALL lose access to gw-1
- AND E SHALL remain an owner

#### Scenario: GTW-ACC-06.03 -- Admin cannot revoke an owner

- GIVEN user B holds `gateway:admin` on gw-1 and user A holds `gateway:owner`
- WHEN user B revokes user A's access
- THEN the response SHALL be `403`

---

### Requirement: GTW-ACC-07 -- Last-Owner Protection

A gateway SHALL always have at least one `gateway:owner`. The access facade SHALL reject any operation that would remove the last remaining owner, so a gateway can never be orphaned (left with no owner who can delete it or manage ownership):

- Revoking (`DELETE`) a user who is the only remaining owner SHALL be rejected with `409 Conflict`.
- Demoting (`PATCH` to `admin` or `user`) a user who is the only remaining owner SHALL be rejected with `409 Conflict`.

Each `409` response SHALL carry a detailed, human-readable error message explaining the constraint -- that a gateway must retain at least one owner and that another owner must be assigned before this one can be demoted or removed -- so the caller (CLI or console) can surface actionable guidance rather than a bare status code.

These rejections SHALL apply regardless of the caller, including an owner acting on themselves. When more than one owner exists, any owner (including the creator) MAY be demoted or revoked by an owner. Ownership is therefore shared and transferable: the creator is not uniquely protected once another owner exists; it is the **last owner** that cannot be removed.

The creator (the auto-provisioned first owner) is not distinguished from any other owner and SHALL NOT, by itself, confer immutability; only the **last owner** constraint protects a row.

#### Scenario: GTW-ACC-07.01 -- Sole owner cannot demote themselves

- GIVEN user A is the only owner of gw-1
- WHEN user A PATCHes their own access to `user`
- THEN the response SHALL be `409 Conflict`
- AND user A SHALL remain `gateway:owner`

#### Scenario: GTW-ACC-07.02 -- Sole owner cannot be removed

- GIVEN user A is the only owner of gw-1
- WHEN any caller revokes user A's access
- THEN the response SHALL be `409 Conflict`
- AND user A SHALL remain `gateway:owner`

#### Scenario: GTW-ACC-07.03 -- An owner may be removed when another owner remains

- GIVEN users A and E both hold `gateway:owner` on gw-1
- WHEN an owner demotes A to `user`
- THEN the request SHALL succeed and A SHALL hold `gateway:viewer`
- AND E SHALL remain the owner

---

### Requirement: GTW-ACC-08 -- Access Management Authorization

Granting, changing, and revoking access (GTW-ACC-04, GTW-ACC-05, GTW-ACC-06), searching the directory (GTW-ACC-09), and looking up a PlatformServiceAccount by client ID (GTW-ACC-16) SHALL require `gateway:owner` or `gateway:admin` on the target gateway, or `platform:admin`. Operations that touch the **Owner tier** -- granting `owner`, promoting to `owner`, or demoting/revoking a user who holds `gateway:owner` -- SHALL additionally require the caller to be a `gateway:owner` or `platform:admin`. A `gateway:admin` caller MAY manage only the Admin and User tiers.

`gateway:viewer` callers SHALL NOT manage access, search the directory, or look up a PlatformServiceAccount by client ID.

A `platform:admin` SHALL be authorized for **all** access-management operations on **any** gateway -- listing, granting, changing, and revoking **any** tier including `gateway:owner`, searching the directory, and looking up a PlatformServiceAccount by client ID -- exactly like a `gateway:owner`, and **without requiring any per-gateway binding**. This authority is management-plane only: performing access management SHALL NOT grant the `platform:admin` gateway login (the per-gateway Keycloak client roles `openshell-admin`/`openshell-user`); gateway login follows solely from an explicit gateway-scoped binding on that gateway (`security/rbac-enforcement.spec.md`, OpenShell Role Bridge). Last-owner protection (GTW-ACC-07) applies to `platform:admin` actions exactly as to an owner's: a `platform:admin` SHALL NOT remove or demote the last remaining owner, but MAY assign a new owner first. The access-list capabilities (GTW-ACC-03) returned to a `platform:admin` SHALL report `can_manage_access` and `can_manage_owners` as true.

Unauthorized management attempts SHALL return `403`; callers with no access to the gateway SHALL receive `404`.

A caller that may read the gateway's access list without a management role on the gateway, such as a caller holding only `fleet:reader` (`security/rbac-enforcement.spec.md` SEC-RBAC-29), has access to the gateway, so each of these operations SHALL return `403` to it, not `404`. Authorization refuses these operations before the gateway is read, so the `403` holds for a gateway id that does not exist; this discloses nothing, because `fleet:reader` may list every gateway.

#### Scenario: GTW-ACC-08.01 -- Viewer cannot grant access

- GIVEN user C holds `gateway:viewer` on gw-1
- WHEN user C posts an access grant on gw-1
- THEN the response SHALL be `403`

#### Scenario: GTW-ACC-08.02 -- Granted admin can grant access

- GIVEN user B holds `gateway:admin` on gw-1
- WHEN user B grants user D the `user` role on gw-1
- THEN the grant SHALL be created

#### Scenario: GTW-ACC-08.03 -- Platform admin manages access on any gateway without a binding

- GIVEN user P holds `platform:admin` and has no binding on gw-1
- WHEN user P grants user E the `owner` role on gw-1
- THEN the grant SHALL be created
- AND user P MAY likewise change and revoke any tier on gw-1, including owners (subject to GTW-ACC-07), and search the directory

#### Scenario: GTW-ACC-08.04 -- Platform admin managing access gains no gateway login

- GIVEN user P holds `platform:admin` and has no gateway-scoped binding on gw-1
- WHEN user P grants, changes, or revokes access on gw-1
- THEN no gateway-scoped binding SHALL be created for user P
- AND the Role Bridge SHALL assign user P no `openshell-admin` or `openshell-user` client role on gw-1 (user P has no gateway login unless separately granted a binding)

#### Scenario: GTW-ACC-08.05 -- Platform admin cannot remove the last owner

- GIVEN gw-1 has exactly one owner, user A, and user P holds `platform:admin`
- WHEN user P revokes or demotes user A
- THEN the response SHALL be `409 Conflict` (a gateway must keep at least one owner, GTW-ACC-07)

#### Scenario: GTW-ACC-08.06 -- Fleet reader management attempts return 403

Source: the `403` rule of this requirement (resolved gap from the spec review of
issue #1469). A `fleet:reader` can read the gateway, so the response does not
hide the gateway's existence.

- GIVEN user F holds only `fleet:reader` and has no binding on gw-1
- WHEN user F grants, changes, or revokes a role on gw-1, searches the directory
  of gw-1, or looks up a PlatformServiceAccount by client ID on gw-1
- THEN each response SHALL be `403`

---

### Requirement: GTW-ACC-09 -- Keycloak Directory Search

The API server SHALL expose `GET /api/hypershell/v1/gateways/{gateway_id}/access/directory?search=` returning candidate users from the configured Keycloak realm for the "Add users" picker.

Each candidate SHALL expose `username`, `name`, and `email`, and SHALL be usable as the target identity of a grant (GTW-ACC-04). Candidates SHALL include realm users who have never signed in to HyperShell (the directory is the Keycloak realm, not the HyperShell users inventory).

**Backing store.** Rather than issuing a live Keycloak Admin REST query on every keystroke, the directory SHALL be served from a **control-plane-maintained projection of realm users** that the control plane refreshes periodically (and MAY refresh on demand). The control plane -- which holds the `hypershell-keycloak-admin` Secret and already runs reconcile loops -- SHALL periodically list realm users via the Keycloak Admin REST API and persist a directory projection (`username`, `name`, `email`, Keycloak subject) that the API server reads and filters for this endpoint. The API server SHALL NOT read the `hypershell-keycloak-admin` Secret (`openshell-gateway-keycloak.spec.md`). This keeps search fast and resilient to transient Keycloak unavailability; the tradeoff is bounded staleness equal to the refresh interval. Because the projection may be stale, grant (GTW-ACC-04) SHALL re-validate the chosen identity against the realm at grant time and reject unknown users (`404`). The refresh interval SHALL be configuration, not code (`specs/standards/`), and newly added realm users become selectable within one refresh cycle. Results SHALL be bounded (paginated/capped); the search SHALL apply the query term server-side against the projection.

**Snapshot consistency.** The realm can change while a refresh reads it: users are created and deleted, and clients with service-account users are created and deleted. A refresh SHALL publish a new snapshot only when that snapshot holds every realm user that existed for the whole refresh, each exactly once (identified by Keycloak subject). When the control plane cannot show this for a refresh (for example, the realm user count or the listed users changed between the reads of one refresh), it SHALL keep the previous snapshot and read the realm again no later than the next refresh cycle. A change to other realm users or clients SHALL NOT remove an existing user from the directory or list that user twice. A search SHALL return each realm user at most once.

**Refresh cost.** The projection SHALL NOT add avoidable load to Keycloak, which also serves grants and gateway-access calls. A refresh of a realm that does not change while it is read SHALL read the realm user count once and the realm user listing once: one count request and one request per page, plus a second count only when the listing reached the count without a shorter last page (source: issue #1379, HTTP 504 on gateway-access calls in the Kind E2E job). To show consistency with one listing, each page after the first SHALL start at the position of the last user that the previous page returned and SHALL begin with that user; a listing with a page that does not, that holds a user twice, or that reached the count while the count changed SHALL be treated as inconsistent. No page SHALL ask for users past the count. A listing that holds the same users as the published snapshot SHALL be published without a second read. A listing that differs from the published snapshot, or the first listing when no snapshot is published, SHALL be published only when a second listing holds the same users: a listing that reached the count can miss an existing user when a user created and deleted during the read took that user's place, and such a listing holds a user that no confirming listing also holds. The control plane SHALL read the listing a second time only in these cases or when a listing is inconsistent. The listings of one refresh cycle SHALL be bounded, and after an inconsistent listing or a confirming listing that disagrees, the next read SHALL back off, each delay longer than the one before. An error other than an inconsistent listing (for example Keycloak unavailable or timing out) SHALL NOT be retried within the cycle. Each refresh cycle SHALL start no sooner than the configured refresh interval after the previous cycle ended, so retries and slow reads never make refreshes more frequent than configured.

**First refresh.** When the first refresh after the control plane starts cannot publish a snapshot (Keycloak is unavailable, or the listing is inconsistent as above), the control plane SHALL publish nothing: the projection SHALL stay in its not-yet-refreshed state, and the control plane SHALL read the realm again on the next startup retry cycle. It SHALL NOT publish a partial or empty listing in its place. While the projection is not yet refreshed, the directory search and the owner directory search (`platform-service-accounts.spec.md`, PLAT-PSA-21) return no candidates; a consumer that waits for a person polls until the person appears. (Source: established behavior of `refreshOnce` and `Run` in `components/control-plane/internal/directory/directory.go` and the "directory not available" case of PLAT-PSA-21, recorded by the issue #1379 spec review.)

Authorization SHALL follow GTW-ACC-08 (owner or admin on the gateway, or `platform:admin`).

#### Scenario: GTW-ACC-09.01 -- Directory search returns realm users from the projection

- GIVEN the realm contains users `dana` and `dale`, neither registered in HyperShell
- AND the control plane has refreshed the directory projection
- WHEN an admin of gw-1 calls `GET /api/hypershell/v1/gateways/gw-1/access/directory?search=da`
- THEN the response SHALL include candidates for `dana` and `dale` with `username` and `name`
- AND the API server SHALL serve them from the projection without a live Keycloak call

#### Scenario: GTW-ACC-09.02 -- Directory search requires access management authorization

- GIVEN user C holds only `gateway:viewer` on gw-1
- WHEN user C calls the directory search for gw-1
- THEN the response SHALL be `403`

#### Scenario: GTW-ACC-09.03 -- A realm change during a refresh keeps existing users

- GIVEN the directory projection holds realm users `dana` and `dale`
- AND a refresh is reading the realm users
- WHEN another realm user, or a client with a service-account user, is created or deleted during that refresh
- THEN after the refresh the projection SHALL still hold `dana` and `dale`, each exactly once
- AND a directory search for `dana` SHALL return one candidate for `dana`

#### Scenario: GTW-ACC-09.04 -- Inconsistent read keeps the previous snapshot

- GIVEN the directory projection holds a snapshot of the realm users
- WHEN a refresh cannot show that its listing holds every realm user that existed for the whole refresh, each exactly once
- THEN the control plane SHALL keep the previous snapshot
- AND it SHALL read the realm again no later than the next refresh cycle

#### Scenario: GTW-ACC-09.05 -- First refresh with no previous snapshot publishes nothing

- GIVEN the control plane has just started and holds no directory snapshot
- WHEN its first refresh fails or cannot show a consistent listing of the realm users
- THEN the control plane SHALL publish no snapshot and the projection SHALL stay not yet refreshed
- AND it SHALL read the realm again on the next startup retry cycle
- AND once a refresh succeeds, a directory search SHALL return the realm users from that snapshot

#### Scenario: GTW-ACC-09.06 -- A refresh of a stable realm reads it once

- GIVEN the directory projection holds a snapshot of the realm users
- AND the realm does not change while a refresh reads it
- WHEN the refresh runs
- THEN it SHALL read the realm user count once, each page of the listing once, and the count a second time only when the listing reached the count
- AND when the listing holds the same users as the published snapshot, it SHALL NOT read the listing a second time
- AND the next refresh SHALL start no sooner than the configured interval after this refresh ended

---

### Requirement: GTW-ACC-16 -- PlatformServiceAccount Lookup by Client ID

The API server SHALL expose `GET /api/hypershell/v1/gateways/{gateway_id}/access/service_account?client_id=<client ID>`. It SHALL find one PlatformServiceAccount by its client ID, so that a caller can confirm the account and its state before a grant (GTW-ACC-04, `platform-service-accounts.spec.md`, PLAT-PSA-09). The account MAY be owned by anyone: the caller does not need to see the account under PLAT-PSA-06.

**Authorization.** Authorization SHALL follow GTW-ACC-08, the same as the directory search (GTW-ACC-09): `gateway:owner` or `gateway:admin` on the gateway, or `platform:admin`. This includes a PlatformServiceAccount caller that holds one of these roles (PLAT-PSA-11). A `gateway:viewer` SHALL receive `403`. A caller with no access to the gateway SHALL receive `404`. The API SHALL check authorization before it validates or looks up `client_id`.

**Match.** The API SHALL compare `client_id` with the stored client ID of each PlatformServiceAccount that is not deleted, as an exact, case-sensitive match. It SHALL NOT do a partial match, a search, or a listing. A missing or empty `client_id` SHALL return `400`. A value that matches no account, including a value that is not in the form `hs-psa-{service-account-id}`, SHALL return `404`.

**Response.** A match SHALL return `200` with this object and no other field:

| Field | Type | Content |
| --- | --- | --- |
| `id` | string | The PlatformServiceAccount ID; the `service_account_id` of a grant request |
| `name` | string | The current name of the PlatformServiceAccount |
| `status` | string | `provisioning`, `ready`, `degraded`, `disabled`, `deleting`, or `error` |
| `has_access` | boolean | `true` when the account user holds a role on this gateway |
| `role` | string | `owner`, `admin`, or `user`: the account's current tier on this gateway. Present only when `has_access` is `true` |

The response SHALL NOT contain the description, cost center, owners, subject, account user ID, or the gateways of the account. The endpoint SHALL change nothing. A grant remains authoritative: the lookup result does not reserve or validate a later grant.

#### Scenario: GTW-ACC-16.01 -- Find another team's account

- GIVEN user A owns gw-1
- AND the PlatformServiceAccount `fleet-bot` is ready, is owned by user B, and has no role on gw-1
- WHEN user A looks up `client_id=hs-psa-{fleet-bot ID}` on gw-1
- THEN the response SHALL be `200` with the ID of `fleet-bot`, `name` `fleet-bot`, `status` `ready`, and `has_access` `false`
- AND the response SHALL contain no `role` and no other attribute of `fleet-bot`

#### Scenario: GTW-ACC-16.02 -- Account that already has access

- GIVEN `fleet-bot` holds `gateway:admin` on gw-1
- WHEN an owner of gw-1 looks up the client ID of `fleet-bot` on gw-1
- THEN `has_access` SHALL be `true` and `role` SHALL be `admin`

#### Scenario: GTW-ACC-16.03 -- Disabled account

- GIVEN `fleet-bot` is disabled
- WHEN an owner of gw-1 looks up the client ID of `fleet-bot` on gw-1
- THEN the response SHALL be `200` with `status` `disabled`

#### Scenario: GTW-ACC-16.04 -- Unknown client ID

- GIVEN no PlatformServiceAccount has the client ID `hs-psa-unknown`
- WHEN an owner of gw-1 looks up `client_id=hs-psa-unknown` on gw-1
- THEN the response SHALL be `404`

#### Scenario: GTW-ACC-16.05 -- Malformed or partial client ID

- GIVEN `fleet-bot` exists
- WHEN an owner of gw-1 looks up `client_id=fleet-bot`, or a `client_id` that is only the first part of the client ID of `fleet-bot`
- THEN the response SHALL be `404`

#### Scenario: GTW-ACC-16.06 -- Caller who cannot manage access

- GIVEN user C holds only `gateway:viewer` on gw-1, and user D has no access to gw-1 and is not `platform:admin`
- WHEN user C looks up the client ID of `fleet-bot` on gw-1
- THEN the response SHALL be `403`
- WHEN user D does the same lookup
- THEN the response SHALL be `404`

---

### Requirement: GTW-ACC-10 -- One Effective Role Per User Per Gateway

A user SHALL have at most one effective access tier on a gateway. The access facade SHALL NOT create duplicate or conflicting bindings for the same user on the same gateway.

Granting a role the user already holds SHALL be an idempotent no-op success. Granting a different tier than the user currently holds SHALL converge to the new tier (equivalent to a change, GTW-ACC-05), not accumulate bindings. The control plane Role Bridge SHALL remain correct under any surviving-binding union regardless (GTW-ACC-02).

#### Scenario: GTW-ACC-10.01 -- Re-granting the same role is a no-op

- GIVEN user B holds `gateway:viewer` on gw-1
- WHEN an admin grants B the `user` role again
- THEN the request SHALL succeed
- AND B SHALL still hold exactly one `gateway:viewer` binding on gw-1

#### Scenario: GTW-ACC-10.02 -- Granting a higher tier converges, not accumulates

- GIVEN user B holds `gateway:viewer` on gw-1
- WHEN an admin grants B the `admin` role
- THEN B SHALL hold exactly `gateway:admin` on gw-1 and no `gateway:viewer` binding

---

### Requirement: GTW-ACC-11 -- Service Account Role Capping for Admins

OpenShellGatewayServiceAccount creation (`openshell-gateway-service-accounts.spec.md`) caps the selectable OpenShell role at the creator's gateway tier. A `gateway:admin` caller SHALL be capped identically to `gateway:owner`: it MAY select `openshell-user` or `openshell-admin`. A `gateway:viewer` caller MAY select only `openshell-user`.

#### Scenario: GTW-ACC-11.01 -- Granted admin creates an admin service account

- GIVEN user B holds `gateway:admin` on gw-1
- WHEN user B creates an OpenShellGatewayServiceAccount on gw-1 with role `openshell-admin`
- THEN the request SHALL be authorized

---

### Requirement: GTW-ACC-12 -- Gateway Admin Role Seed

The built-in role seed SHALL create the `gateway:admin` role with its permission set (gateway read/update, role_bindings create/read/delete/list, service_accounts manage) alongside the other built-in roles (`gateway:owner`, `gateway:viewer`, `gateway:creator`, and `platform:admin`). The seed SHALL be idempotent and SHALL NOT modify existing role bindings.

A gateway's creator is its owner. Owners may add further owners, admins, or viewers, and admins may add admins or viewers.

#### Scenario: GTW-ACC-12.01 -- Role seed is idempotent

- GIVEN a database with the built-in roles seeded
- WHEN the role seed runs again
- THEN a single `gateway:admin` role SHALL exist with its permissions
- AND no existing binding SHALL be modified

---

### Requirement: GTW-ACC-13 -- hsctl CLI Parity

The `hsctl` CLI mirrors the REST API one-for-one (`data-model.spec.md`), as it already does for OpenShellGatewayServiceAccounts. The gateway access operations SHALL therefore have corresponding commands, following the gateway-nested `--gateway-id` pattern established by service accounts:

| REST operation | `hsctl` command |
| --- | --- |
| GTW-ACC-03 list access | `hsctl list gatewayAccess --gateway-id <id> [--role <owner\|admin\|user>] [--search <q>]` |
| GTW-ACC-04 grant access | `hsctl create gatewayAccess --gateway-id <id> --user <username> --role <owner\|admin\|user>` |
| GTW-ACC-05 change role | `hsctl update gatewayAccess <user_id> --gateway-id <id> --role <owner\|admin\|user>` |
| GTW-ACC-06 revoke access | `hsctl delete gatewayAccess <user_id> --gateway-id <id>` |

The directory search (GTW-ACC-09) is a deliberate exception to the CLI mirror: it serves the web console "Add users" picker and SHALL NOT have an `hsctl` command. CLI callers already supply the username to `create gatewayAccess --user <username>`. The PlatformServiceAccount lookup by client ID (GTW-ACC-16) is the same kind of exception: it serves the web console grant dialog and SHALL NOT have an `hsctl` command. CLI callers supply the account ID to `create gatewayAccess --service-account-id <id>` (PLAT-PSA-15).

`--role` SHALL accept `owner`, `admin`, or `user` (mapping to `gateway:owner`, `gateway:admin`, `gateway:viewer`). The commands SHALL use the generated SDK and SHALL surface the same authorization and protection outcomes as the REST API -- a `403` (unauthorized management, including a non-owner touching the Owner tier) or `409` (last-owner protection) SHALL produce a non-zero exit with a clear message rather than a silent success. These commands assign only the role given by `--role`; assigning or removing the Owner tier requires the caller to be an owner (GTW-ACC-08).

`list`, `create`, and `update gatewayAccess` SHALL print the full API response as JSON, so each access item shows its `default_workspace` state (`pending`, `ready`, or `failed` with `reason` and `message`) when the API returns one (GTW-ACC-03, GTW-ACC-19). A CLI caller follows a pending membership by running `hsctl list gatewayAccess --gateway-id <id> --search <username>` again.

#### Scenario: GTW-ACC-13.01 -- Grant then revoke access via hsctl

- GIVEN the caller administers gw-1
- WHEN the caller runs `hsctl create gatewayAccess --gateway-id gw-1 --user dana --role user`
- THEN dana SHALL gain user access to gw-1
- WHEN the caller runs `hsctl delete gatewayAccess <dana-user-id> --gateway-id gw-1`
- THEN dana's access SHALL be revoked

#### Scenario: GTW-ACC-13.02 -- CLI surfaces last-owner protection

- GIVEN user A is the only owner of gw-1
- WHEN the caller runs `hsctl delete gatewayAccess <A-user-id> --gateway-id gw-1`
- THEN the command SHALL exit non-zero with a message that the last owner cannot be removed (`409`)

#### Scenario: GTW-ACC-13.03 -- CLI output shows the default-workspace state

- GIVEN gw-1 has a completed `DefaultWorkspaceBootstrapReady` condition
- WHEN the caller runs `hsctl create gatewayAccess --gateway-id gw-1 --user dana --role user`
- THEN the printed JSON SHALL include `default_workspace` with `status` `pending`
- AND when HyperShell cannot add dana yet, `hsctl list gatewayAccess --gateway-id gw-1 --search dana` SHALL print `default_workspace` with `status` `failed`, its `reason`, and its `message`

---

### Requirement: GTW-ACC-17 -- Bounded Response Time and Dependency Calls

The access facade endpoints (GTW-ACC-03, GTW-ACC-04, GTW-ACC-05, GTW-ACC-06, GTW-ACC-09, and GTW-ACC-16) SHALL answer each request no later than 1 second after the dependency deadline of that request, while the API server database answers. With the default deadline, this response bound is 13 seconds after the access facade starts to handle the request. This bound SHALL hold for every caller type (a person, a PlatformServiceAccount, or a `platform:admin`) and for every state of the control plane, Keycloak, and the gateway. The bound stays inside the route timeouts in front of the API server that this repository deploys, so that a slow dependency gives the answer for an unavailable dependency and not a route timeout (`504`): 15 seconds, the default route timeout of the Envoy proxy that serves the Kind Gateway API routes (`deploy/kind/httproutes.yaml`), and 30 seconds, the default timeout of the OpenShift router.

**Dependency deadline.** The API server SHALL set one dependency deadline for each access facade request. The deadline is 12 seconds after the access facade starts to handle the request by default. The setting `HYPERSHELL_ACCESS_DEPENDENCY_DEADLINE` of the API server replaces the default with a Go duration (for example `10s`) from 1 second to 28 seconds, so that the answer bound stays inside the 30 second OpenShift router timeout. A set but invalid value (not a duration, or outside that range) SHALL stop the start of the API server with an error that names the setting. A deployment SHALL keep the deadline plus 1 second inside the route timeout in front of its API server. Every call that the request makes to the control plane SHALL end at this deadline at the latest. These calls are the directory projection read (GTW-ACC-09), the realm validation of a grant target (GTW-ACC-04), the directory subject resolution of `user` rows (GTW-BOOT-08), and the workspace-visibility lookup (GTW-BOOT-08). No request calls `AddMember`: the default-workspace membership worker makes that call after the RoleBinding commits (GTW-ACC-19). A longer timeout of a client SHALL NOT extend the deadline. When the deadline ends a call, the request SHALL give the answer for an unavailable dependency:

| Request | Call that the deadline ends | Answer |
| --- | --- | --- |
| List without `workspace` | Workspace-visibility lookup | `200` with every row. `workspace_visibility` has `status` `unavailable`, `code` `workspace_visibility_unavailable`, and the timeout message (GTW-BOOT-08.03, GTW-BOOT-10) |
| List without `workspace` | Directory subject resolution of `user` rows | `200` with every row. `workspace_visibility` has `status` `unavailable` and `code` `service-unavailable` (GTW-BOOT-10) |
| List with `workspace` | Either call | A retryable `503` (GTW-BOOT-08.04) |
| Grant to a directory identity | Realm validation of the target | `503` with `code` `service-unavailable`. No `User` record is pre-provisioned and no RoleBinding is written |
| Directory search | Directory projection read | `503` with `code` `service-unavailable` |

**Independent requests.** A request SHALL NOT make another request wait for its control-plane calls. While a request waits for a control-plane call, it SHALL NOT hold the gateway's access-management lock or any database lock that another access facade request, or another request of the same caller, needs. A grant SHALL make its realm validation before it takes the lock. Under the lock, it SHALL read the target's tier, apply the owner-tier rule (GTW-ACC-08) and last-owner protection (GTW-ACC-07) to that tier, write the RoleBinding, and record the default-workspace membership in the same transaction. A role change (GTW-ACC-05) SHALL do all of its work under the lock and SHALL make no control-plane call. Because neither request calls the gateway, the tier that a request reads under the lock SHALL always be the tier that it applies, and a concurrent access change SHALL NOT make a grant or role change answer `409`.

**Call timing.** The API server SHALL log each control-plane call of an access facade request at `INFO` in one record when the call ends. The record SHALL carry the call (`realm_validation`, `subject_resolution`, `add_member`, `workspace_visibility`, or `directory_search`), the gateway ID, the duration of the call in milliseconds (`duration_ms`), the part of the dependency deadline that was left when the call started (`budget_left_ms`), and the outcome (`ok`, `deadline_exceeded`, `canceled`, or `error`). The record SHALL NOT carry a username, subject, token, or other identity data. With the control-plane records of GTW-ACC-18, these records show which hop of a slow request used its deadline.

**Dependency calls.** The number of dependency calls of a request SHALL NOT grow with the number of grants on the gateway, and SHALL NOT depend on the caller type:

- A list SHALL make one directory subject resolution for each 100 `user` rows of people, because the control plane resolves at most 100 usernames in one call, and at most one workspace-visibility lookup. A list with up to 100 such rows SHALL make at most one directory subject resolution. It SHALL read the subjects of all PlatformServiceAccount rows in one database query.
- A grant SHALL make at most one realm validation and no `AddMember` call.
- A role change SHALL make no control-plane call.
- One attempt of the default-workspace membership worker (GTW-ACC-19) SHALL make at most one directory subject resolution and at most one `AddMember` call.
- The number of database statements of a list SHALL NOT grow with the number of grants on the gateway.

**Verification:** Test. API server integration tests SHALL use a control-plane fake that blocks each call until the call's context ends, a recording fake that counts control-plane calls, and a counter of database statements per request. They SHALL run each scenario below that has a caller with a PlatformServiceAccount caller and with a person. Tests MAY shorten the dependency deadline; the response bound is then the shortened deadline plus 1 second.

#### Scenario: GTW-ACC-17.01 -- List answers when the workspace lookup does not

- GIVEN gw-1 has a completed `DefaultWorkspaceBootstrapReady` condition
- AND the control plane does not answer the workspace-visibility lookup for gw-1
- WHEN the PlatformServiceAccount that owns gw-1 lists access on gw-1 without a `workspace` filter
- THEN the API SHALL answer `200` within 13 seconds with every row
- AND `workspace_visibility` SHALL have `status` `unavailable` and `code` `workspace_visibility_unavailable`

#### Scenario: GTW-ACC-17.02 -- Grant answers when AddMember does not

- GIVEN gw-1 has a completed `DefaultWorkspaceBootstrapReady` condition
- AND the control plane does not answer `AddMember` for gw-1
- WHEN an owner of gw-1 grants user B the `user` tier
- THEN the API SHALL answer within 13 seconds with the grant item, and `default_workspace` SHALL have `status` `pending`
- AND user B SHALL have the `user` tier on gw-1
- AND the request SHALL make no `AddMember` call

#### Scenario: GTW-ACC-17.03 -- Filtered list fails fast

- GIVEN the control plane does not answer the workspace-visibility lookup for gw-1
- WHEN a caller lists access on gw-1 with a `workspace` filter
- THEN the API SHALL answer with a retryable `503` within 13 seconds

#### Scenario: GTW-ACC-17.04 -- A waiting AddMember call does not delay requests

- GIVEN the default-workspace membership worker waits for an `AddMember` call on gw-1 that the control plane does not answer
- WHEN an owner of gw-1 grants user C the `user` tier on gw-1
- AND another caller lists access on gw-1
- THEN both requests SHALL answer without waiting for that `AddMember` call

#### Scenario: GTW-ACC-17.05 -- Dependency calls do not grow with the grants

- GIVEN gw-1 has one person and one PlatformServiceAccount at the `user` tier
- AND gw-2 has 20 people and 20 PlatformServiceAccounts at the `user` tier
- WHEN a caller lists access on gw-1 and on gw-2
- THEN each list SHALL make one directory subject resolution and one workspace-visibility lookup
- AND both lists SHALL make the same number of database statements

#### Scenario: GTW-ACC-17.06 -- Role change answers when AddMember does not

- GIVEN gw-1 has a completed `DefaultWorkspaceBootstrapReady` condition
- AND user B has the `admin` tier on gw-1
- AND neither the directory nor `AddMember` answers for gw-1
- WHEN an owner of gw-1 changes the role of user B to `user`
- THEN the API SHALL answer within 13 seconds with the grant item, and `default_workspace` SHALL have `status` `pending`
- AND user B SHALL have the `user` tier on gw-1
- AND the request SHALL make no directory subject resolution and no `AddMember` call

Source: the asynchronous membership model of GTW-ACC-19 and the role change of GTW-ACC-05.

#### Scenario: GTW-ACC-17.07 -- The dependency deadline is configurable

- GIVEN `HYPERSHELL_ACCESS_DEPENDENCY_DEADLINE` is not set
- WHEN the API server starts
- THEN the dependency deadline SHALL be 12 seconds
- WHEN `HYPERSHELL_ACCESS_DEPENDENCY_DEADLINE` is `10s`
- THEN the dependency deadline SHALL be 10 seconds
- WHEN `HYPERSHELL_ACCESS_DEPENDENCY_DEADLINE` is `twelve`, `0s`, or `29s`
- THEN the API server SHALL NOT start, and its error SHALL name `HYPERSHELL_ACCESS_DEPENDENCY_DEADLINE`

#### Scenario: GTW-ACC-17.08 -- Each control-plane call is logged with its duration

- GIVEN the control plane does not answer `AddMember` for gw-1
- WHEN an owner of gw-1 grants user B the `user` tier
- THEN the API server SHALL log one `INFO` record with call `realm_validation` for the grant
- WHEN the default-workspace membership worker tries to add user B to the `default` workspace of gw-1
- THEN the API server SHALL log one `INFO` record with call `subject_resolution` and one with call `add_member`, the ID of gw-1, `duration_ms`, `budget_left_ms`, and outcome `deadline_exceeded`
- AND no record SHALL contain the username or the subject of user B

---

### Requirement: GTW-ACC-18 -- Control-Plane Calls Do Not Wait for Reconcilers

The control plane SHALL serve the calls of the access facade and of the default-workspace membership worker (GTW-ACC-19) on every replica, concurrently with its reconcilers and with each other. These calls are the directory projection read, the realm validation of a grant target, the directory subject resolution, `AddMember`, and the workspace-visibility lookup. Such a call SHALL NOT wait for a reconcile pass, for a leader-election Lease (`platform-service-accounts.spec.md`, PLAT-PSA-29), or for a lock that a reconciler or another call holds while it calls Keycloak or a gateway. Calls MAY wait for a refresh of the shared Keycloak administrator token. That refresh SHALL end within 5 seconds, so that it cannot use up the dependency deadline of GTW-ACC-17 or the attempt timeout of GTW-ACC-19.

Every Keycloak call and gateway call that the control plane makes to serve such a call SHALL end no later than the deadline of the incoming call.

**Hop timing.** The control plane SHALL log each `AddMember` call and each workspace-visibility lookup at `INFO` in one record when the call ends. The record SHALL carry the call (`add_member` or `workspace_visibility`), the gateway ID, the total duration (`total_ms`), the part of the incoming deadline that was left when the call started (`budget_left_ms`), the duration of each hop in milliseconds, and the outcome (`ok`, `deadline_exceeded`, `canceled`, or `error`) with the failure reason of GTW-BOOT-09 when there is one. The hops are: finding the gateway bootstrap admin (`admin_ms`, a Kubernetes Secret read and a Keycloak client lookup), getting the bootstrap admin's access token (`token_ms`, with `token_cached` when the call reused a cached token), and the gateway call (`gateway_ms`). A hop that the call did not reach has the value `-1`. Each refresh of the shared Keycloak administrator token SHALL be logged at `INFO` with the time that the caller waited for the token lock (`wait_ms`) and the duration of the refresh (`refresh_ms`), with the outcome (`ok`, `deadline_exceeded`, `canceled`, or `error`). When the deadline or the caller ends the wait for the token lock before a refresh, the control plane SHALL log that at `INFO` with `wait_ms` and the outcome. These records SHALL NOT carry a token, secret, subject, or other identity data.

**Verification:** Test. Control-plane tests SHALL use a Keycloak fake and a gateway fake that block until the request context ends.

#### Scenario: GTW-ACC-18.01 -- A busy reconciler does not delay a workspace call

- GIVEN the control plane runs a full pass of the PlatformServiceAccount identity reconciler
- AND Keycloak answers the calls of that pass slowly
- WHEN the API server sends a workspace-visibility lookup for gw-1
- THEN the control plane SHALL answer the lookup without waiting for the pass to end

#### Scenario: GTW-ACC-18.02 -- The incoming deadline ends the outgoing calls

- GIVEN gw-1 does not answer
- WHEN the default-workspace membership worker sends `AddMember` for gw-1 with a deadline
- THEN the control plane SHALL end its call to gw-1 no later than that deadline

#### Scenario: GTW-ACC-18.03 -- Each gateway call is logged with its hops

- GIVEN gw-1 has a bootstrap admin
- WHEN the API server sends `AddMember` and then a workspace-visibility lookup for gw-1
- THEN the control plane SHALL log one `INFO` record for each call with `admin_ms`, `token_ms`, and `gateway_ms`
- AND the second record SHALL have `token_cached` true
- WHEN gw-1 does not answer and the deadline of an `AddMember` call ends
- THEN the record SHALL have outcome `deadline_exceeded`, and `gateway_ms` SHALL show the wait
- AND no record SHALL contain the subject, the bootstrap admin's credential, or an access token

---

### Requirement: GTW-ACC-19 -- Asynchronous Default-Workspace Membership

A grant of the `user` tier (GTW-ACC-04) and a role change to the `user` tier (GTW-ACC-05) SHALL NOT wait for the gateway. Adding the grantee to the reserved `default` workspace (`default-workspace-membership-bootstrap.spec.md`, GTW-BOOT-03) SHALL happen after the RoleBinding commits, in a background worker of the API server.

**Root cause.** In the Kind e2e runs of #1381, the OpenShell gateway answered `AddMember` in about 10.8 seconds when the gateway was just created (cold), while the HyperShell hops of the call took about 1.2 seconds (finding the bootstrap admin) and 8 milliseconds (the access token). A grant that waited for `AddMember` used most of its 12 second dependency deadline (GTW-ACC-17), and a grant that ran out of it answered `503` or a route timeout (`504`) although the person had done nothing wrong.

**Tracking.** HyperShell SHALL track the `default` workspace membership of each `user`-tier grant on a gateway that has a completed `DefaultWorkspaceBootstrapReady` condition (GTW-BOOT-02), unless the grant set `skip_default_workspace_bootstrap`. The grant or role change SHALL record the membership as `pending` in the same database transaction as the RoleBinding, so the worker never sees a membership whose RoleBinding did not commit. It SHALL answer at once with `default_workspace` `status` `pending` (GTW-ACC-03). A grant to a person who already has the `user` tier SHALL keep the tracked state. A revoke (GTW-ACC-06) or a change away from the `user` tier SHALL stop tracking the membership and SHALL NOT remove the OpenShell member (GTW-BOOT-05).

**Worker.** The worker SHALL run on every API server replica and SHALL look for due memberships every 2 seconds. It SHALL claim each due membership with a lease of 2 minutes, so one membership is not worked on by two replicas at once and a replica that stops leaves the membership due again. One attempt SHALL resolve the grantee's subject (GTW-BOOT-08) and call `AddMember` (GTW-BOOT-03) with the operation ID of the grant request as its correlation ID, and SHALL end after 30 seconds at the latest. Each attempt that calls `AddMember` SHALL write the audit record of GTW-BOOT-07. An attempt that fails before `AddMember` (for example, an unresolved subject) SHALL be logged at `WARN` with the gateway ID, the attempt number, and the reason, without identity data. The worker SHALL be idempotent: an existing member counts as success (GTW-BOOT-03.03).

- When the attempt succeeds, the state SHALL become `ready`.
- When the attempt fails, the state SHALL become `failed`, with a stable `reason` and a human-readable `message`. The reason is the error code of the bootstrap call (for example `default_workspace_bootstrap_failed`, with the failure message of GTW-BOOT-09), `subject_unresolved` when the directory does not resolve the subject, `gateway_oidc_not_ready` when the gateway OIDC client is not ready, or `gateway_lookup_failed` or `access_lookup_failed` when HyperShell cannot read its own state. A failed membership SHALL be retried with exponential backoff from 2 seconds up to 5 minutes for as long as the grant stays at the `user` tier.
- When the grant is no longer at the `user` tier, or the gateway no longer exists, the worker SHALL stop tracking the membership and make no `AddMember` call.

A result of an attempt SHALL NOT overwrite a newer grant, role change, or revoke of the same person on the gateway.

**Verification:** Test. API server integration tests with a control-plane fake, and the e2e phases that use a `user`-tier grant, which SHALL wait until `default_workspace` has `status` `ready` before they use the `default` workspace.

#### Scenario: GTW-ACC-19.01 -- A grant on a cold gateway answers at once

- GIVEN gw-1 has a completed `DefaultWorkspaceBootstrapReady` condition
- AND gw-1 takes 11 seconds or longer to answer `AddMember`
- WHEN an owner of gw-1 grants user B the `user` tier
- THEN the API SHALL answer without waiting for gw-1, with the grant item and `default_workspace` `status` `pending`
- AND user B SHALL have the `user` tier on gw-1
- AND the request SHALL make no `AddMember` call

#### Scenario: GTW-ACC-19.02 -- A role change to the user tier records a pending membership

- GIVEN user B has the `admin` tier on gw-1
- WHEN an owner of gw-1 changes the role of user B to `user`
- THEN the API SHALL answer with `default_workspace` `status` `pending`
- AND the request SHALL make no control-plane call

#### Scenario: GTW-ACC-19.03 -- The worker adds the member later and the status moves to ready

- GIVEN user B's `default` workspace membership on gw-1 is `pending`
- WHEN gw-1 answers `AddMember`
- THEN the worker SHALL add user B to the `default` workspace of gw-1 with the operation ID of the grant request as its correlation ID
- AND the access list SHALL show `default_workspace` `status` `ready` for user B
- AND an audit record of the attempt SHALL exist (GTW-BOOT-07)

#### Scenario: GTW-ACC-19.04 -- A gateway that stays down gives failed with a reason and is retried

- GIVEN user B's `default` workspace membership on gw-1 is `pending`
- AND gw-1 does not answer `AddMember`
- WHEN the worker's attempt ends
- THEN the access list SHALL show `default_workspace` with `status` `failed`, a `reason`, and a `message`
- AND the worker SHALL try again after the backoff
- WHEN gw-1 answers again
- THEN the next attempt SHALL add the member and the status SHALL become `ready`

#### Scenario: GTW-ACC-19.05 -- Leaving the user tier stops the tracking

- GIVEN user B's `default` workspace membership on gw-1 is tracked
- WHEN an owner of gw-1 revokes user B's access, or changes it to `admin`
- THEN HyperShell SHALL stop tracking the membership
- AND the worker SHALL make no `AddMember` call for user B on gw-1
- AND HyperShell SHALL NOT remove user B from the `default` workspace (GTW-BOOT-05)

---

### Requirement: GTW-ACC-14 -- Verification

The API server SHALL include integration tests covering: enriched access list with search and role filter across all three tiers; grant (owner, admin, user) to a registered user and to a never-signed-in directory user (pre-provisioning); grant to an identity absent from the realm rejected with `404` and no pre-provision/binding; atomic role change (promote and demote, including to/from owner) implemented as an in-place `role_id` update (single `UPDATED` event) with no zero-access window; revoke; last-owner-protection rejections (`409`) for demoting or revoking the sole owner, asserting the response carries a descriptive message; owner-tier authorization (a non-owner admin assigning, demoting, or revoking an owner returns `403`); management authorization (viewer `403`, admin allowed for admin/user tiers, non-member `404`); directory-search authorization and serving from the control-plane projection; and idempotent re-grant.

The access-list tests SHALL cover a renamed PlatformServiceAccount (current `name`, search by the new name, search by client ID, and sort by `name`), the `type` filter with correct `total` and paging, `client_id` present on PlatformServiceAccount rows and absent on rows of people, and `can_view_service_account` for an owner of the account, a non-owner, and a `platform:admin` (GTW-ACC-03.09). The lookup tests SHALL cover GTW-ACC-16: found, not found, malformed, already has access, disabled, and a caller without access-management authority denied.

The access-list tests SHALL cover the gateway-scoped `workspaces` array, including all attached workspaces for a `user` row and the empty array used for owner and admin rows. The grant tests SHALL cover the `skip_default_workspace_bootstrap` payload and its role-dependent behavior. The grant, role-change, and revoke tests SHALL cover the tracked `default_workspace` state of GTW-ACC-19: `pending` after the request, `ready` after a worker attempt that succeeds, `failed` with a reason and a retry after one that fails, and no tracking after a revoke or a change away from the `user` tier.

The control plane SHALL include tests covering the `gateway:owner` and `gateway:admin` bridge mappings and reconcile-to-union on create, update, and delete (including demotion stripping `openshell-admin` while retaining `openshell-user`), and the periodic directory-projection refresh, including a realm user created or deleted between the reads of one refresh, a listing that would hold a user twice, the previous snapshot kept after an inconsistent read, a first refresh that publishes nothing and reads the realm again, the Keycloak admin requests of one refresh of a stable realm, a page that does not begin with the last user of the previous page, a changed or first listing published only after a confirming listing holds the same users (including a listing that a short-lived user made skip an existing user), the back-off between the reads of one cycle, and a cycle that never starts sooner than the configured interval after the previous one ended (GTW-ACC-09.03, GTW-ACC-09.04, GTW-ACC-09.05, GTW-ACC-09.06). The control-plane tests SHALL additionally cover the confirmed-revocation guard (GTW-ACC-15): a delete event whose first `ListRoleBindings` returns empty but whose confirming read returns a surviving binding asserts no `RemoveClientRole` for the still-backed role(s) and a requeue; a delete event whose reads are consistently empty asserts both client roles are revoked; a demotion with a surviving viewer binding asserts `openshell-admin` removed and `openshell-user` kept with no extra confirmation; and a confirming read that errors asserts a retryable error with no revoke.

The `hsctl` CLI SHALL include tests covering the access commands (GTW-ACC-13), including a last-owner-protection failure surfacing as a non-zero exit.

`make generate` SHALL regenerate the Go and TypeScript SDK clients for the new endpoints.

#### Scenario: GTW-ACC-14.01 -- CI exercises last-owner protection and demotion

- GIVEN the integration and control-plane test suites run
- WHEN access-management and Role Bridge tests execute
- THEN they SHALL assert `409` on demoting or revoking the sole owner
- AND assert that a non-owner admin touching the Owner tier returns `403`
- AND assert that demoting an admin removes `openshell-admin` while keeping `openshell-user`
