# RBAC Enforcement

**Date:** 2026-08-12
**Status:** Draft
**Related:** `platform/data-model.spec.md` (domain model), `platform/openshell-gateway-oidc.spec.md` (gateway OIDC), `standards/security/security.spec.md` (security standards)
**OpenShell gateway service accounts:** `platform/openshell-gateway-service-accounts.spec.md` (delegated service-account identities)

---

## Purpose

The HyperShell API server SHALL enforce authorization on all API endpoints (HTTP and
gRPC) using a five-role model backed by Keycloak as the source of truth for platform-wide
roles and a PostgreSQL-backed RoleBinding model for per-gateway grants, plus the
create-time `gateway:dedicated-route-creator` entitlement (SEC-RBAC-20).

Keycloak is the authority for identity and platform-wide role assignment. The API server
middleware reads JWT claims, lazily provisions User and RoleBinding records, and evaluates
authorization against the database projection.

**Keycloak-only, everywhere.** Every deployment SHALL run with JWT authentication on,
so authorization is enforced in every deployment (SEC-RBAC-14). The
API server SHALL NOT auto-assign any role; every gateway and fleet permission flows
exclusively from a role present in the caller's Keycloak JWT. This applies equally to
human users, control-plane service accounts, and spoke service accounts, and equally
across Kind, OpenShift, PR environments, and the fleet hubs.

An operator who wants every signed-in user to start with a role (for example
`gateway:creator` on a local Kind cluster) grants it through Keycloak's realm default
role (`default-roles-<realm>`), not through API server configuration. See "Requirement:
SEC-RBAC-13" below.

Users gain gateway access by being assigned `gateway:creator` or `platform:admin` in
Keycloak, or by being granted a per-gateway binding (`gateway:owner`, `gateway:admin`,
`gateway:viewer`). Owners can grant any of the three; admins can grant only
`gateway:admin` and `gateway:viewer`. See `platform/gateway-access-management.spec.md`.

---

## Data Model

### User

Auto-provisioned from JWT claims on first authenticated request. No explicit registration
endpoint is required. Users and service accounts are treated identically.

```
User {
    string ID PK
    string username
    string email
    string name
    time   created_at
    time   updated_at
    time   deleted_at
}
```

### Role

Built-in roles are seeded at migration time. Six roles are DB-backed (the per-gateway
tier plus the JWT-synced platform-wide roles, `gateway:dedicated-route-creator` among
them); one additional role (`managed-cluster-registrar`) is seeded for discoverability
but enforced via JWT-direct check (not a DB-backed RoleBinding).

```
Role {
    string ID PK
    string name
    string display_name
    string description
    jsonb  permissions
    bool   built_in
    time   created_at
    time   updated_at
    time   deleted_at
}
```

### RoleBinding

Binds a Role to a User at a given scope. For `gateway:creator`, scope is `global` with
no resource FK. For `gateway:owner`, `gateway:admin`, and `gateway:viewer`, scope is
`gateway` with `gateway_id` identifying the bound gateway.

```
RoleBinding {
    string ID PK
    string role_id FK
    string scope         "global | gateway"
    string user_id FK    "who holds the binding"
    string gateway_id FK "nullable -- set when scope=gateway"
    time   created_at
    time   updated_at
    time   deleted_at
}
```

### Entity Relationships

```
User        }o--o{ RoleBinding : "user_id"
Gateway     }o--o{ RoleBinding : "gateway_id"
Role        ||--o{ RoleBinding : "granted_by"
```

---

## Built-in Roles

| Role | Scope | Source | Purpose |
|------|-------|--------|---------|
| `platform:admin` | global | Keycloak JWT | Platform-wide administration; can view and delete any gateway, and manage any gateway's access (grant/change/revoke any tier, including owner) via the access facade -- without gaining gateway login |
| `gateway:creator` | global | Keycloak JWT | Can create gateways; auto-becomes `gateway:owner` on creation |
| `gateway:owner` | per gateway | DB (app logic) | Gateway owner; one or more; grantable and removable (but a gateway always keeps at least one owner). Full CRUD including delete; can grant/change/revoke any role including `gateway:owner`. The creator is the first owner |
| `gateway:admin` | per gateway | DB (app logic) | Granted administrator; zero or more; removable. Read/update the gateway (no delete); can grant/change/revoke `gateway:admin` and `gateway:viewer` only (not `gateway:owner`) |
| `gateway:viewer` | per gateway | DB (app logic) | Read-only access to one gateway, including its sandbox Events |
| `managed-cluster-registrar` | global | Keycloak JWT (direct, no DB binding) | Allows a control-plane service account (every control plane, the hub's co-located one included) to call `POST /managed_clusters/registration`; checked live from JWT claim, not via `JWTSyncedRoles` or DB RoleBinding |
| `gateway:dedicated-route-creator` | global | Keycloak JWT | Entitlement to set `dedicated_route = true` on a gateway create (the dedicated per-gateway route and wildcard certificate, PLAT-DATA-26 / OSG-ROUT-12); grants nothing else by itself. See "Requirement: Gateway Dedicated Route Creator Role" (SEC-RBAC-20) |
| `gateway:operator-workspace-creator` | global | Keycloak JWT | Entitlement to set `workspace_mode = operator` on a gateway create (per-gateway operator-managed workspaces, OSG-OPWS-01); grants nothing else by itself. See "Requirement: Gateway Operator Workspace Creator Role" (SEC-RBAC-28) |
| `gateway:cluster-targeting` | global | Keycloak JWT | Entitlement to choose a gateway's cluster at create: pin by `cluster_id`, the `managed-cluster/<name>` selector, or a required `purpose/` label. `platform:admin` includes it. Grants nothing else by itself. See "Requirement: Gateway Cluster Targeting Role" (SEC-RBAC-34) |
| `ci-federation:admin` | global | DB (RoleBinding API, granted by platform:admin or ci-federation:grantor) | Authorizes the `ci_providers` extension kind (register/read/update/delete a CI OIDC forge, PLAT-DATA-24) and nothing else. Granted through the RoleBinding API (not JWT-synced): HyperShell owns the authorization decision rather than delegating it to a Keycloak realm role. The gitops CI-federation seeder holds only this role instead of `platform:admin`. It confers no gateway, platform, or other ext-kind authority. See "Requirement: CI Federation Admin Role" (SEC-RBAC-21) |
| `ci-federation:grantor` | global | Keycloak JWT | Narrow bootstrap role: authorizes creating/deleting a global `ci-federation:admin` RoleBinding and nothing else. Held by a gitops bootstrap identity so the seeder's `ci_providers` authorization can be granted declaratively without `platform:admin`. Confers no `ci_providers`, gateway, or platform authority and cannot grant any other role. See "Requirement: CI Federation Grantor Role" (SEC-RBAC-23) |
| `fleet:reader` | global | Keycloak JWT | Narrow read-only fleet role: authorizes listing all gateways and reading any gateway (the same read surface as `platform:admin` view), reading ManagedClusters, and listing any gateway's access grants and OpenShellGatewayServiceAccount metadata, and nothing else. Grants no delete, no access management, no create, no configuration modify, no ManagedCluster write, no gateway login, no sandbox-events read, and no read of a service-account secret or token. Held by the outside availability prober's workload identity (`platform/outside-prober.spec.md` OBS-PRB-06) and any read-only fleet observer that needs fleet-wide gateway visibility without `platform:admin`. See "Requirement: Fleet Reader Role" (SEC-RBAC-29) |
| `dashboard:viewer` | global | Keycloak JWT | Narrow operational-dashboard role: opens the platform-wide operational dashboard in the web console (`web-console/operational-dashboard.spec.md` WEB-OPS-04) and authorizes only the API reads its panels need - listing all gateways, reading any gateway, listing any gateway's access grants, and reading ManagedClusters. Grants no create, modify, delete, access management, gateway login, sandbox-events read, or gRPC list/watch. `platform:admin` implies it. See "Requirement: Dashboard Viewer Role" (SEC-RBAC-37) |
| `platform-policy:admin` | global | DB (RoleBinding API, granted by platform:admin) | Authorizes the `platform_gateway_policies` extension kind and the `platform_policy_settings` toggle (create/read/update/delete policies, change policy enforcement modes, and move the global toggle, PLAT-DATA-28/29) and nothing else. Granted through the RoleBinding API (not JWT-synced), so an IT or security group can receive it without Keycloak changes. `platform:admin` implies it. Confers no gateway, ManagedCluster, or other ext-kind authority. See "Requirement: Platform Policy Admin Role" (SEC-RBAC-30) |

### Permission Matrix

| Role | Gateways | Gateway CRUD | RBAC Grants | OpenShell Mapping | OpenShellGatewayServiceAccounts | ManagedCluster Registration |
|------|----------|-------------|-------------|-------------------|-----------------|-----------------|
| `platform:admin` | view all, delete any | view all + delete any | grant/change/revoke owner/admin/viewer on any gateway (via the access facade, GTW-ACC-04/05/06) | None without a gateway binding | None without a gateway binding | View all records; create, update, or delete any record |
| `gateway:creator` | create + own gateways | full (as owner) | grant owner/admin/viewer on own gateways | `openshell-admin` + `openshell-user` on own gateways | Through the resulting owner binding | View all records; no writes |
| `gateway:owner` | full (one gateway) | full incl. delete | grant owner/admin/viewer on that gateway | `openshell-admin` + `openshell-user` on that gateway | Select `openshell-user` or `openshell-admin`. Manage all OpenShellGatewayServiceAccounts on the gateway. | -- |
| `gateway:admin` | full except delete (one gateway) | read + update (no delete) | grant admin/viewer on that gateway | `openshell-admin` + `openshell-user` on that gateway | Select `openshell-user` or `openshell-admin`. Manage all OpenShellGatewayServiceAccounts on the gateway. | -- |
| `gateway:viewer` | read (one gateway) | read only | -- | `openshell-user` on that gateway | Select only `openshell-user`. Manage only their own OpenShellGatewayServiceAccounts. | -- |
| `managed-cluster-registrar` | none (unless also granted `gateway:creator` directly, or through the realm default role, in Keycloak) | none | none | none | none | `POST /registration` (register + heartbeat loop) -- enforced by JWT-direct check in `isAuthorized`, not a DB binding. Once registered, the caller may delete its own record (self-deregistration). |
| `gateway:dedicated-route-creator` | none by itself (marker for `dedicated_route` on create) | none (does not create or own gateways without `gateway:creator`) | none | none | none | none |
| `gateway:operator-workspace-creator` | none by itself (marker for `workspace_mode = operator` on create) | none (does not create or own gateways without `gateway:creator`) | none | none | none | none |
| `gateway:cluster-targeting` | none by itself (marker for choosing a gateway's cluster on create) | none (does not create or own gateways without `gateway:creator`) | none | none | none | none |
| `ci-federation:admin` | none | none | none | none | none | none (authorizes only the `ci_providers` ext kind; see SEC-RBAC-21) |
| `ci-federation:grantor` | none | none | create/delete a `ci-federation:admin` binding only | none | none | none (bootstrap grantor; see SEC-RBAC-23) |
| `fleet:reader` | view all (read only) | view all, no writes (no delete); list any gateway's access grants | none | None (no gateway login) | List the metadata of every OpenShellGatewayServiceAccount on any gateway; no create, get, role change, revoke, or delete | View all records; no writes (see SEC-RBAC-29) |
| `platform-policy:admin` | none | none | none | None (no gateway login) | none | none (authorizes only `platform_gateway_policies` and the enforcement toggle; see SEC-RBAC-30) |
| `dashboard:viewer` | view all (read only) | view all, no writes (no delete); read any gateway's access grants | none | None (no gateway login) | none | View all records; no writes (see SEC-RBAC-37) |

`GET /api/hypershell/v1/gateways/{gateway_id}/sandbox_events` is a gateway-bound diagnostic read. It requires a `gateway:viewer`, `gateway:admin`, or `gateway:owner` binding on the requested Gateway. A `platform:admin` without such a binding SHALL receive `404`, so the endpoint does not disclose Gateway or sandbox-event existence. See `platform/gateway-sandbox-events.spec.md` (OSG-SEVT-05).

### OpenShell Role Bridge

When a user accesses a gateway directly via the `openshell` CLI, the control plane
projects HyperShell roles onto per-gateway Keycloak client roles. A gateway
administrator (owner or admin) receives both client roles; a standard user receives
only `openshell-user`:

| HyperShell Role | OpenShell (Keycloak client) roles |
|-----------------|-----------------------------------|
| `gateway:owner` | `openshell-admin`, `openshell-user` |
| `gateway:admin` | `openshell-admin`, `openshell-user` |
| `gateway:viewer` | `openshell-user` |

The control plane reconciles each user's client roles to the union implied by their
surviving bindings on every RoleBinding event; see
`platform/gateway-access-management.spec.md` and `platform/openshell-gateway-keycloak.spec.md`.

The `platform:admin` role provides visibility and lifecycle management through the
HyperShell web console but does NOT grant OpenShell CLI access to gateways. Platform
administrators who need to use the `openshell` CLI for a specific gateway must be
granted `gateway:admin` or `gateway:viewer` on that gateway.

---

## Requirements

### Requirement: SEC-RBAC-01 -- Keycloak as Authority for Platform Roles

Keycloak is the source of truth for the `gateway:creator`, `gateway:dedicated-route-creator`, `gateway:operator-workspace-creator`, `gateway:cluster-targeting`, `ci-federation:grantor`, `fleet:reader`, `dashboard:viewer`, and `platform:admin` roles. A
Keycloak administrator assigns these roles to users and service accounts via Keycloak's
admin console or API. (`ci-federation:admin` is the exception: it is granted
through the RoleBinding API by a `platform:admin` or `ci-federation:grantor`, not
from a Keycloak realm role; see SEC-RBAC-21 and SEC-RBAC-23.)

The API server middleware SHALL extract roles from the JWT `realm_access.roles` claim
(or an equivalent configurable claim path) and lazily create or update the corresponding
RoleBinding records in the database on each authenticated request.

This ensures that Keycloak role changes take effect on the next API request without
requiring a separate sync process.

#### Scenario: SEC-RBAC-01.01 -- Keycloak admin assigns gateway:creator

- GIVEN a Keycloak admin assigns the `gateway:creator` realm role to user A
- WHEN user A makes their first API request with a JWT containing `gateway:creator`
- THEN the middleware creates a User record and a `gateway:creator` RoleBinding
- AND user A can create gateways

#### Scenario: SEC-RBAC-01.02 -- Keycloak admin revokes gateway:creator

- GIVEN a production deployment
- AND user A previously had `gateway:creator` assigned in Keycloak
- WHEN the Keycloak admin removes the role
- THEN user A's next API request carries a JWT without `gateway:creator`
- AND the middleware removes the corresponding RoleBinding
- AND user A can no longer create new gateways
- AND existing `gateway:owner` bindings on previously-created gateways are unaffected

### Requirement: SEC-RBAC-02 -- Service Account Support

Service accounts (e.g., the control plane) are Keycloak clients using the
`client_credentials` grant. They receive the same JWT structure and role claims as
human users. The middleware provisions them identically -- a User record is created
for the service account's client ID, and RoleBindings are created from their JWT roles.

The control plane service account SHALL be assigned `gateway:creator` in Keycloak,
enabling it to create, watch, and manage all gateways it creates.

#### Scenario: SEC-RBAC-02.01 -- Control plane authenticates and operates

- GIVEN the control plane service account has `gateway:creator` in Keycloak
- AND its client ID and secret are stored in a Kubernetes Secret
- WHEN the control plane connects via gRPC with a `client_credentials` JWT
- THEN the middleware provisions a User for the service account
- AND creates a `gateway:creator` RoleBinding
- AND the control plane can create and manage gateways

### Requirement: SEC-RBAC-03 -- User Auto-Provisioning

The middleware SHALL automatically create a User record when a JWT-authenticated caller
is seen for the first time. The User record SHALL be populated from standard OIDC claims
(`preferred_username`, `email`, `given_name`, `family_name`).

Auto-provisioning SHALL use insert-or-update semantics keyed on `username` to handle
concurrent first-time requests without a race: when no row exists yet, two concurrent
first requests for the same username SHALL both resolve to the single row that gets
created, instead of one failing on a unique-constraint error.

When a User row already exists, auto-provisioning SHALL write to a stored profile field
(`email`, `name`) only when the JWT carries a claim for that field and the claim's value
differs from the stored one. It SHALL NOT write to the row, and SHALL NOT take a row
lock on it, on a request whose claims already match what is stored. A JWT that omits a
profile claim (for example, a service-account token with no `email` or `name`) SHALL
leave the corresponding stored field unchanged; auto-provisioning SHALL NEVER overwrite
a stored non-empty profile field with an empty or absent claim.

This conditional-write behavior keeps a caller's own row from being locked on every
request the caller makes -- including the control plane's gRPC write-backs -- so a slow
downstream call inside one request cannot stall that caller's other concurrent requests.

When a request DOES need to write a changed profile field, it SHALL serialize that write
through one shared advisory lock rather than relying on the row lock's acquisition order.
This prevents a lock-ordering deadlock when two callers concurrently provision each
other's row, such as two users granting each other gateway access at the same time (see
`platform/gateway-access-management.spec.md` GTW-ACC-04): with a single shared lock in play,
the two requests can only ever queue behind it, never each hold a different row lock
while waiting on the other's -- so the guarantee holds even when both callers' directory
profiles changed at the same moment.

The middleware SHALL also sync platform-wide RoleBindings (the JWT-synced platform-wide
roles: `gateway:creator`, `gateway:dedicated-route-creator`, and `platform:admin`)
from the JWT on every request, creating or removing bindings as
needed to match the JWT claims.

#### Scenario: SEC-RBAC-03.01 -- First-time user auto-provisioned

- GIVEN a user authenticates via SSO for the first time
- WHEN any authenticated API request is processed
- THEN a User record is created from the JWT claims
- AND RoleBindings are created to match the JWT's role claims
- AND the request proceeds to authorization evaluation

#### Scenario: SEC-RBAC-03.02 -- Concurrent first-time requests resolve to one row

- GIVEN no User record exists for username `newuser`
- WHEN two authenticated requests for `newuser` are processed at the same time
- THEN exactly one User record is created for `newuser`
- AND both requests resolve to that record's `user_id`

#### Scenario: SEC-RBAC-03.03 -- Unchanged profile issues no write

- GIVEN an existing User record whose `email` and `name` already match the caller's JWT claims
- WHEN an authenticated request from that caller is processed
- THEN auto-provisioning SHALL NOT update the User record
- AND SHALL NOT take a row lock on it

#### Scenario: SEC-RBAC-03.04 -- Missing claim does not clear a stored profile field

- GIVEN an existing User record with `email` set from a prior request
- WHEN an authenticated request carries a JWT with no `email` claim
- THEN the stored `email` SHALL remain unchanged

#### Scenario: SEC-RBAC-03.05 -- Mutual access grant does not deadlock

- GIVEN user A and user B each already have a User record
- AND each caller's JWT carries a directory profile claim that differs from what is stored, so each request's auto-provisioning self-upsert and Grant's target pre-provisioning both write
- WHEN user A grants user B gateway access and user B grants user A gateway access at the same time
- THEN both grants SHALL complete without a database deadlock error

### Requirement: SEC-RBAC-04 -- Gateway Creation Bootstrap

Any authenticated user with the `gateway:creator` role SHALL be able to create gateways.
On successful gateway creation, the system SHALL automatically create a `gateway:owner`
RoleBinding for the authenticated user, scoped to the new gateway. This user is the
creator and the first owner. Owners MAY subsequently grant `gateway:owner`,
`gateway:admin`, or `gateway:viewer` to others, so a gateway may have multiple owners;
a gateway SHALL always retain at least one owner (last-owner protection -- see
`platform/gateway-access-management.spec.md` GTW-ACC-07). The creator holds no capability
beyond any other owner and is tracked only for display/audit.

This binding is created in the same database transaction as the gateway.

#### Scenario: SEC-RBAC-04.01 -- Creator creates a gateway and becomes owner

- GIVEN user A has `gateway:creator` (from Keycloak)
- WHEN user A calls `POST /api/hypershell/v1/gateways`
- THEN the gateway is created
- AND a `gateway:owner` RoleBinding is created for user A on the new gateway
- AND user A can immediately manage the gateway

#### Scenario: SEC-RBAC-04.02 -- User without creator role cannot create gateways

- GIVEN a production deployment
- AND user A has only `gateway:viewer` on some gateway
- WHEN user A calls `POST /api/hypershell/v1/gateways`
- THEN the request returns 403 Forbidden

### Requirement: SEC-RBAC-05 -- Per-Gateway Authorization

The authorization middleware SHALL evaluate permissions against the binding's gateway
scope. A binding with `scope=gateway` and `gateway_id=gw-1` SHALL only authorize
access to gateway `gw-1`.

`gateway:creator` grants the ability to create new gateways and acts as `gateway:owner`
on all gateways the user owns (has a `gateway:owner` binding for).

#### Scenario: SEC-RBAC-05.01 -- Gateway owner can manage their gateway

- GIVEN user A has `gateway:owner` on gw-1
- WHEN user A calls `PATCH /api/hypershell/v1/gateways/gw-1`
- THEN the request is authorized

#### Scenario: SEC-RBAC-05.02 -- Gateway viewer cannot modify

- GIVEN user A has `gateway:viewer` on gw-1
- WHEN user A calls `PATCH /api/hypershell/v1/gateways/gw-1`
- THEN the response is 403 Forbidden

#### Scenario: SEC-RBAC-05.03 -- No binding returns 404

- GIVEN user A has no binding covering gw-2
- WHEN user A calls `GET /api/hypershell/v1/gateways/gw-2`
- THEN the response is 404 (existence not disclosed)

### Requirement: SEC-RBAC-06 -- RoleBinding Grants

Grants follow the hierarchy **owner > admin > viewer**. Gateway owners can grant, change,
or revoke any role -- `gateway:owner`, `gateway:admin`, or `gateway:viewer` -- on gateways
they own. Gateway admins can grant, change, or revoke only `gateway:admin` and
`gateway:viewer`; they SHALL NOT assign, change, or revoke the owner tier. A gateway SHALL
always retain at least one owner (last-owner protection, GTW-ACC-07). The console performs
these grants through the gateway access facade (`GTW-ACC-04`/`GTW-ACC-05`/`GTW-ACC-06`), which writes
the same RoleBinding records. The low-level generic `/role_bindings` resource writes the
same records but under the default-deny write policy of SEC-RBAC-25, which requires
`gateway:owner` on the target gateway and denies every role with no explicit rule.

#### Scenario: SEC-RBAC-06.01 -- Owner invites a viewer

- GIVEN user A has `gateway:owner` on gw-1
- WHEN user A grants `role=gateway:viewer`, `gateway_id=gw-1`, `user_id=B`
- THEN the binding is created
- AND user B gains read-only access to gw-1

#### Scenario: SEC-RBAC-06.02 -- Owner assigns a co-owner

- GIVEN user A has `gateway:owner` on gw-1
- WHEN user A grants `role=gateway:owner`, `gateway_id=gw-1`, `user_id=B`
- THEN the binding is created
- AND user B gains full owner access to gw-1 (including deleting the gateway and assigning owners)

#### Scenario: SEC-RBAC-06.03 -- Admin can grant admin and viewer

- GIVEN user B has `gateway:admin` on gw-1
- WHEN user B grants `role=gateway:viewer` (or `gateway:admin`), `gateway_id=gw-1`, `user_id=D`
- THEN the binding is created

#### Scenario: SEC-RBAC-06.04 -- Admin cannot assign an owner

- GIVEN user B has `gateway:admin` on gw-1 (not an owner)
- WHEN user B attempts to grant `role=gateway:owner` on gw-1
- THEN the request returns 403 Forbidden

#### Scenario: SEC-RBAC-06.05 -- Viewer cannot grant

- GIVEN user A has only `gateway:viewer` on gw-1
- WHEN user A attempts to grant any role on gw-1
- THEN the request returns 403 Forbidden

#### Scenario: SEC-RBAC-06.06 -- Cannot grant on a gateway you don't administer

- GIVEN user A administers gw-1 only
- WHEN user A attempts to grant a binding with `gateway_id=gw-2`
- THEN the request returns 403 Forbidden

### Requirement: SEC-RBAC-07 -- Platform Admin Global Access

Users with the `platform:admin` role SHALL have global view, delete, and access-management
permissions across all gateways in the platform, regardless of per-gateway RoleBindings. The
sandbox-events diagnostic route is the explicit exception: it requires a per-gateway binding
and returns `404` to a `platform:admin` who lacks one (OSG-SEVT-05).
Access management (grant/change/revoke any tier, including owner, and directory search)
is owner-equivalent and exercised through the access facade; it creates no gateway-scoped
binding for the platform admin, so it confers no gateway login
(`platform/gateway-access-management.spec.md` GTW-ACC-08). This role is assigned via Keycloak
and synced to the database identically to `gateway:creator`.

Platform administrators SHALL be able to:

- List all gateways across the platform (GET `/api/hypershell/v1/gateways` returns all)
- View any specific gateway (GET `/api/hypershell/v1/gateways/{id}` succeeds for any ID)
- Delete any gateway (DELETE `/api/hypershell/v1/gateways/{id}` succeeds for any ID)
- Manage any gateway's access through the access facade (`/api/hypershell/v1/gateways/{id}/access`): list, grant, change, and revoke any tier including `gateway:owner`, and search the directory -- owner-equivalent, without holding a per-gateway binding, and subject to last-owner protection (`platform/gateway-access-management.spec.md` GTW-ACC-07/GTW-ACC-08)

Platform administrators SHALL NOT be able to:

- Modify gateway configuration (PATCH/PUT operations require `gateway:owner` or `gateway:admin`)
- Create or delete `RoleBinding` records through the low-level generic `/role_bindings` resource (that resource enforces the default-deny write policy of SEC-RBAC-25, which requires `gateway:owner` on the target gateway and grants `platform:admin` no bypass; platform administrators manage access through the access facade instead)
- Create gateways (requires `gateway:creator` role)
- Read sandbox Events through `GET /api/hypershell/v1/gateways/{gateway_id}/sandbox_events` without a per-gateway binding; the response SHALL be `404` (OSG-SEVT-05)
- Obtain gateway login from managing access: performing access management creates no gateway-scoped binding for the platform administrator, so they receive no `openshell` CLI access unless separately granted a per-gateway binding (see OpenShell Role Bridge above)

The `platform:admin` role is orthogonal to `gateway:creator`, `gateway:owner`, and
`gateway:viewer`. A user may hold multiple roles (e.g., `platform:admin` + `gateway:creator`).

The `platform:admin` role covers gateway **view**, **delete**, and **access management** (the access facade; `platform/gateway-access-management.spec.md`). It does NOT grant permissions to:

- Modify gateway configuration (PATCH), or create gateways (requires `gateway:creator`)
- View or modify ManagedClusters
- Create or delete `RoleBinding` records through the generic `/role_bindings` resource (that resource requires `gateway:owner` on the target gateway under the SEC-RBAC-25 write policy; access is managed through the access facade instead)
- Access platform-level configuration or system administration functions

Future iterations may expand platform:admin permissions to include these resources.

#### Scenario: SEC-RBAC-07.01 -- Platform admin views all gateways

- GIVEN user A has `platform:admin` (from Keycloak)
- AND there are 50 gateways in the platform owned by various users
- WHEN user A calls `GET /api/hypershell/v1/gateways`
- THEN the response includes all 50 gateways
- AND the response is paginated
- AND includes metadata for total count and pagination

#### Scenario: SEC-RBAC-07.02 -- Platform admin views a specific gateway

- GIVEN user A has `platform:admin`
- AND user A has no `gateway:owner` or `gateway:viewer` binding for gw-1
- WHEN user A calls `GET /api/hypershell/v1/gateways/gw-1`
- THEN the response is 200 OK with the gateway details

#### Scenario: SEC-RBAC-07.03 -- Platform admin deletes any gateway

- GIVEN user A has `platform:admin`
- AND user B owns gw-1 (has `gateway:owner` binding)
- AND user A has no binding for gw-1
- WHEN user A calls `DELETE /api/hypershell/v1/gateways/gw-1`
- THEN the gateway is deleted
- AND the response is 204 No Content

#### Scenario: SEC-RBAC-07.04 -- Platform admin manages gateway access without a binding

- GIVEN user A has `platform:admin`
- AND user A has no binding for gw-1 (owned by user B)
- WHEN user A grants user C the `owner` role on gw-1 via `POST /api/hypershell/v1/gateways/gw-1/access`
- THEN the grant SHALL succeed
- AND no gateway-scoped binding SHALL be created for user A (user A gains no `openshell` login on gw-1)

#### Scenario: SEC-RBAC-07.05 -- Platform admin cannot modify gateways without ownership

- GIVEN user A has `platform:admin` only
- AND user A has no `gateway:owner` binding for gw-1
- WHEN user A calls `PATCH /api/hypershell/v1/gateways/gw-1` to change any field other than `target_bundle`
- THEN the response is 403 Forbidden
- AND a PATCH that changes only `target_bundle` is allowed (SEC-RBAC-36)

#### Scenario: SEC-RBAC-07.06 -- Platform admin cannot create gateways without creator role

- GIVEN a production deployment
- AND user A has `platform:admin` only (no `gateway:creator` in Keycloak)
- WHEN user A calls `POST /api/hypershell/v1/gateways`
- THEN the response is 403 Forbidden

#### Scenario: SEC-RBAC-07.07 -- Platform admin cannot create or delete through the low-level role_bindings resource

- GIVEN user A has `platform:admin` only
- AND user A has no `gateway:owner` binding for gw-1
- WHEN user A calls `POST /api/hypershell/v1/role_bindings` with `gateway_id=gw-1`
- THEN the response is 403 Forbidden
- (platform administrators manage access through the access facade `/gateways/{id}/access`, not this generic resource)

#### Scenario: SEC-RBAC-07.08 -- User with platform:admin and gateway:creator can create and view all

- GIVEN user A has both `platform:admin` and `gateway:creator`
- WHEN user A calls `POST /api/hypershell/v1/gateways`
- THEN the gateway is created
- AND user A becomes `gateway:owner` of the new gateway
- AND user A can still view all other gateways via `platform:admin`

### Requirement: SEC-RBAC-08 -- Platform Admin UI Experience

The web UI SHALL support `platform:admin` users as defined in `web-console/architecture.spec.md` requirement WEB-ARCH-02 and WEB-UIEX-06.

Platform administrators SHALL see all gateways in the gateway list, which SHALL use API-backed pagination and search as specified in WEB-DATA-01.

Each gateway row SHALL display a delete action for platform administrators. Delete actions SHALL require confirmation via a modal dialog before calling `DELETE /api/hypershell/v1/gateways/{id}`.

### Requirement: SEC-RBAC-09 -- gRPC Authorization

gRPC handlers SHALL enforce the same authorization rules as HTTP handlers. The gRPC
authorization interceptor SHALL extract the caller identity from the request metadata
and decide every `hypershell.v1` method explicitly; a method it does not know SHALL be
denied. A role binding SHALL NOT authorize a method by role alone: a global
`gateway:creator` binding authorizes `CreateGateway`, not every method.

The middleware SHALL provision users and sync JWT roles on gRPC requests identically
to HTTP requests. The framework's gRPC auth interceptor keeps only the username in the
context, so the realm roles SHALL be read from the same authorization metadata value it
verified; otherwise role sync would see no roles on gRPC and revoke a caller's
`platform:admin` binding on every gRPC call.

For a caller that is not a control-plane identity, the rules mirror HTTP:

- `GetGateway`, `UpdateGateway`, `DeleteGateway`: the per-gateway rules of
  "Per-Gateway Authorization" and "Platform Admin Global Access" for the request's
  gateway id. `GetGateway` without access returns `NOT_FOUND`; a denied write returns
  `PERMISSION_DENIED`.
- `CreateGateway`: `gateway:creator`. A request body that sets `dedicated_route`
  additionally requires `gateway:dedicated-route-creator` or `platform:admin`
  (SEC-RBAC-20); because that check is body-dependent it is enforced in the
  `CreateGateway` handler, not in this interceptor.
- `ListGateways` and `WatchGateways`: `platform:admin` only. The HTTP list is filtered
  to the caller's gateways; the gRPC list and watch are not, so no other role may use
  them.
- `AdjustActiveSandboxCount`, `SetActiveSandboxCount`, `SetGatewayVersion`, `ReportSandboxEvents`: denied
  whatever the caller's bindings. Only a control-plane identity writes these fields.
- `FinalizeGatewayDeletion`: denied for every user caller whatever the caller's bindings. Only a
  control-plane identity reports deletion finalization, and only for its own-cluster tombstone (see
  "Control-Plane Identity" below and `platform/managed-cluster-registration.spec.md` PLAT-CLUS-11). It
  is NOT a general delete and does NOT relax the `DeleteGateway` denial.
- `ManagedClusterService`: reads for `gateway:creator` or `platform:admin`; writes for
  `platform:admin` (`platform/managed-cluster-registration.spec.md`, "Record Writes and
  Deregistration").
- `RoleBindingService`: denied. Its list and watch are not filtered by user or gateway;
  users manage bindings over HTTP.
- Platform-wide ext kinds (`RepositoryService`, `SandboxTemplateService`, `ProviderSpecService`,
  `ProviderBindingService`, `InferenceRouteService`, `SecretSourceService`): list, watch,
  and get for `platform:admin`; all writes (create/update/delete) denied for user callers.
  These kinds are platform-wide, so a user caller never writes them over gRPC. A
  `RepositoryService` read by a user caller other than a `platform:admin` SHALL return
  `PermissionDenied`: the gRPC list and watch are not filtered by caller, so this is how
  gRPC keeps the `Repository` visibility of `platform/data-model.spec.md` (PLAT-DATA-41,
  "Visible registrations"). For the
  import-write kinds among them (all except `RepositoryService`), declarative-import writes
  are authorized only for the control-plane identity (see below); `RepositoryService` is NOT
  on the import-write path because the import never upserts `Repository` resources. The
  only `RepositoryService` writes that are authorized are the control-plane identity's
  status-only `UpdateRepository` and its `ReportRepositoryObservation`
  (`platform/data-model.spec.md`, PLAT-DATA-40), each for the `Repository` it reconciles
  (SEC-RBAC-38, "Repository status write"). Every other `CreateRepository`,
  `UpdateRepository`, `DeleteRepository`, and `ReportRepositoryObservation` SHALL return
  `PermissionDenied` for every caller. No `RepositoryService` message carries the
  registration challenge, except the raw registration file that the control plane
  reports (PLAT-DATA-40, PLAT-DATA-41).
- `CIProviderService`: authored over HTTP (`hsctl` and the SDKs), like
  `AgentWorkspaceService`. A registered control-plane identity MAY READ it
  (list/watch/get) to drive `CIProvider` reconciliation; `platform:admin` MAY also
  list, watch, and get it. `CIProvider` create and delete over gRPC SHALL be denied
  for every caller: `CIProvider` spec is authored by a `ci-federation:admin` over HTTP
  (SEC-RBAC-21) and is NOT on the declarative-import write path. `UpdateCIProvider`
  SHALL be denied for every user caller and for any write that changes a spec field;
  the single exception is the registered control-plane identity's status-only
  write-back, which is authorized under "Control-Plane Status Write-Back on
  Platform-Authored CI Kinds" (SEC-RBAC-27).
- `CITrustService`: authored over HTTP by a gateway owner/admin (SEC-RBAC-22) AND, as
  of the declarative `.hypershell` import of `CITrust` (PLAT-DATA-25,
  [`../platform/ci-trust-ext-api.spec.md`](../platform/ci-trust-ext-api.spec.md)
  PLAT-CITR-10), authored on the declarative-import write path. A registered
  control-plane identity MAY READ it (list/watch/get) to drive `CITrust`
  reconciliation; `platform:admin` MAY also list, watch, and get it. Its gRPC
  create/update/delete SHALL be DENIED for every user caller, and its spec-authoring
  create/update/delete SHALL be authorized ONLY for the control-plane identity on the
  `Repository`-scoped import terms below, with the additional per-gateway tenancy gate
  specified in SEC-RBAC-26 (the referenced `Gateway` must be owned by the same
  reconciled `Repository`). Separately from that import path, `UpdateCITrust` as a
  status-only reconcile write-back by the registered control-plane identity is
  authorized under "Control-Plane Status Write-Back on Platform-Authored CI Kinds"
  (SEC-RBAC-27), scoped to a `CITrust` whose referenced `Gateway` belongs to the
  writing control plane's cluster. The deletion calls of the control plane
  (`GetCITrust` with `include_deleted`, `ListPendingCITrustRevocations`, and
  `FinalizeCITrustDeletion`, PLAT-CITR-29) are authorized under SEC-RBAC-27 and are
  refused for every user caller.
- `PlatformServiceAccountService` (the declarative-import write path for
  `PlatformServiceAccount`, PLAT-PSA-27): a registered control-plane identity MAY list
  and get the accounts owned by the `Repository` it is reconciling. Its create, update,
  delete, and disable SHALL be authorized ONLY for the control-plane identity on the
  `Repository`-scoped import terms below, with the additional gate of SEC-RBAC-38, and
  SHALL return `PermissionDenied` for every user caller, including a `platform:admin`.
  It is the only write path that sets federated credentials. Users manage
  REST-created PlatformServiceAccounts over HTTP
  (`platform/platform-service-accounts.spec.md`).
- `PlatformServiceAccountIdentityService` (the identity reconciler of imported
  PlatformServiceAccounts, `platform/platform-service-accounts.spec.md` PLAT-PSA-29):
  `ListImportedPlatformServiceAccounts`, `WatchImportedPlatformServiceAccounts`, and
  the status-only `ReportPlatformServiceAccountIdentity` SHALL be authorized only for a
  registered control-plane identity. Every user caller, including a `platform:admin`,
  SHALL get `PermissionDenied`. The report writes only the `IdentityReady` condition
  and, after a recreate, the client UUID and the subject. It SHALL NOT change a
  declared field, `status`, `disabled_at`, or a federated credential.
- With authentication on -- every deployment, because enforcement follows
  authentication (SEC-RBAC-14) -- an unauthenticated call reaches no `hypershell.v1`
  method.

Control-plane identities are exempt from role bindings but not from scoping. A caller
whose JWT `sub` is the `oidc_subject` of a registered ManagedCluster is authorized per
`platform/managed-cluster-registration.spec.md`, "Control-Plane Identity": fleet-wide
reads of the records it reconciles, writes only to its own cluster's gateways, and
deleting its own record. `GetGateway` is a fleet-wide read for a control-plane identity:
it SHALL resolve a gateway by id regardless of the gateway's owning cluster and SHALL
NOT return `NOT_FOUND` for a foreign-cluster gateway, so the hub control plane can
resolve a spoke-placed gateway while reconciling (for example a `CITrust` whose gateway
is on another cluster). The gateway writes (`UpdateGateway`, `SetGatewayVersion`,
`AdjustActiveSandboxCount`, `SetActiveSandboxCount`, `ReportSandboxEvents`) stay
own-cluster only and return `PERMISSION_DENIED` for a foreign-cluster gateway.
`FinalizeGatewayDeletion` is an additional own-cluster write authorized for the
control-plane identity ONLY when the id resolves (through a lookup that includes
soft-deleted rows) to a **tombstone** on the caller's own cluster; it returns
`PERMISSION_DENIED` for a live gateway, a foreign-cluster gateway, or an unknown id,
and it does NOT relax the standing `DeleteGateway` denial. It is the finalization
signal of `platform/gateway-deletion-finalization.spec.md` GTW-DEL-10. This
fleet-wide read applies ONLY to the control-plane identity; a non-control-plane caller
keeps the per-gateway `GetGateway` rules above, including the `NOT_FOUND`
existence-hiding when it has no access. A username on the `RBAC_SERVICE_ACCOUNTS`
allowlist that is not registered keeps the bootstrap exemption, except for
ManagedCluster record writes; an allowlisted account that is registered is scoped as a
control plane.

**Declarative-import writes (control-plane identity only).** The control-plane
declarative `.hypershell` import reconciler (see
[`platform/control-plane.spec.md`](../platform/control-plane.spec.md), "Declarative
`.hypershell` Import Reconciliation") is the single bounded path by which the control
plane writes HyperShell API desired state. The gRPC `Create`, `Update`, and `Delete`
methods for the import-write kinds (`SandboxTemplate`, `ProviderSpec`,
`ProviderBinding`, `InferenceRoute`, `SecretSource`, `CITrust`, `PlatformServiceAccount`)
SHALL be authorized for the control-plane identity and SHALL remain denied for every
other caller. `CITrust` additionally requires the per-gateway tenancy gate of
SEC-RBAC-26 on the import path: an import-marked `CITrust` write is authorized only when
the referenced `Gateway` is owned by the same reconciled `Repository`.
`PlatformServiceAccount` additionally requires the import-only, self-trust, and no-adoption gate of
SEC-RBAC-38. `Repository`
is NOT an import-write kind: the import reconciler reconciles the `Repository` Kind but
SHALL NEVER upsert `Repository` resources discovered in an import (it is excluded from
the canonical importable set in
[`platform/data-model.spec.md`](../platform/data-model.spec.md) to prevent recursive
import), so the import write path SHALL NOT create, update, or delete `Repository`
resources. The only `Repository` write of the import reconciler is the status-only write
of SEC-RBAC-38 ("Repository status write"), which changes no field that the registrant
sets. These writes
are `Repository`-scoped through the `repository_id` ownership mark, not an open
bootstrap bypass:

- On create the server SHALL set `repository_id` from the `Repository` the reconciler
  is reconciling and SHALL ignore any client-supplied `repository_id`, so a caller
  cannot forge ownership of an imported resource.
- A create, update, or delete SHALL act only on resources owned by the reconciled
  `Repository`; a write that would affect a resource owned by a different
  `Repository`, or a resource created directly through the REST API or `hsctl apply`
  (no ownership mark), SHALL be refused.
- A create or update SHALL be refused with `FailedPrecondition`, whose message starts
  with `repository_not_verified`, when the reconciled `Repository`'s `import_allowed`
  is `false` (`platform/data-model.spec.md`, PLAT-DATA-38). The API server computes
  `import_allowed` from the verification mode of the instance (PLAT-DATA-44, "Import
  source"). This applies to every importable Kind, including `Gateway` and
  `AgentRuntime`. A delete is not gated by
  this rule. The import itself prunes nothing from such a `Repository` (PLAT-DATA-38).
- A create or update for a `Repository` whose `import_source` is `verified_commit`
  SHALL be refused with `FailedPrecondition`, whose message starts with
  `repository_commit_not_verified`, when its metadata `x-hypershell-import-commit-sha`
  is absent or is not the `verified_commit_sha` of the `Repository`
  (`platform/data-model.spec.md`, PLAT-DATA-11, "Source commit"). The API server SHALL
  set the `source_commit_sha` of the written resource only from that metadata. This
  applies to every importable Kind. A delete is not gated by this rule.
- The API server SHALL set the `source_path` of a written resource only from the
  `source_path` field of an import create or update, and SHALL ignore a client value
  of the field in a REST write and in a gRPC write that is not an import write
  (`platform/data-model.spec.md`, PLAT-DATA-11, "Source path"). This applies to every
  importable Kind.
- The bootstrap-service-account allowlist exemption remains a distinct, pre-existing
  mechanism for fully-trusted internal identities; the import write authority derives
  from the control-plane identity and `Repository` ownership, not from that allowlist.
  A bootstrap service account that is not a registered control plane SHALL NOT be
  treated as an import reconciler.

The remaining importable Kinds, `Gateway` and `AgentRuntime`, are cluster-assigned and
their gRPC `Create`, `Update`, and `Delete` are also authorized for the control-plane
identity on the same `Repository`-scoped import terms: a write marked with the
reconciled `Repository` id in trusted metadata is authorized as an import write, the
server SHALL set `repository_id` from that metadata (ignoring any client value), and a
write to a `Gateway` or `AgentRuntime` owned by a different `Repository`, or unowned,
SHALL be refused. A `Gateway` or `AgentRuntime` write that carries NO import metadata
stays on its existing non-import path (the control plane's cluster-scoped health and
status write-backs), unchanged.

Method authorization is NOT field authorization. For a `Gateway`, an import-marked
write is authorized to CALL `CreateGateway`/`UpdateGateway` on the terms above, but is
STILL subject to the field-level write policy of "Requirement: Gateway Field Write
Policy" below: the import caller kind is treated as non-privileged and may write only
`name` + placement, exactly like a direct user. Only a control-plane write WITHOUT
import metadata may write the platform-managed and observed Gateway fields.

**Declarative-import reads (control-plane identity only).** `Gateway` and
`AgentRuntime` list reads are normally held to the caller's own `cluster_id` by the
watch-stream caller binding. Because the single import reconciler must enumerate and
prune a `Repository`'s gateways and agent runtimes across clusters, a `ListGateways`
or `ListAgentRuntimes` read SHALL be exempted from the own-cluster requirement, and
served across clusters, ONLY when ALL hold: the caller is the registered
control-plane identity; the call carries the reconciled-`Repository` id in trusted
metadata; the request sets the `repository_id` read filter equal to that id; and the
named `Repository` exists. The server then filters the result to that `Repository`
server-side. Any other `Gateway` or `AgentRuntime` list or watch read keeps the
own-cluster binding, so this import-list exemption does not widen a tenant's or a
spoke's view beyond one named `Repository` it is reconciling. The fleet-wide
`GetGateway` point read of a control-plane identity (above) is a separate read and is
not governed by this list exemption.

The hub's gRPC API is reachable from outside the cluster (`platform/hub-grpc-tls.spec.md`),
so these rules are the only boundary between tenants, and between clusters, on that API.

#### Scenario: SEC-RBAC-09.01 -- Platform admin watches gateways via gRPC

- GIVEN user A has `platform:admin` (from Keycloak)
- AND the control plane watches gateway events via gRPC
- WHEN a gRPC client with user A's credentials calls `WatchGateways`
- THEN the stream includes events for all gateways in the platform
- AND the authorization interceptor evaluates `platform:admin` identically to HTTP handlers

#### Scenario: SEC-RBAC-09.02 -- Platform admin cannot modify via gRPC without ownership

- GIVEN user A has `platform:admin` but no `gateway:owner` binding for gateway gw-1
- WHEN a gRPC client with user A's credentials attempts to update gateway gw-1
- THEN the request returns PermissionDenied
- AND the response does not leak that gw-1 exists

#### Scenario: SEC-RBAC-09.03 -- Gateway creator cannot touch another tenant's gateway via gRPC

- GIVEN user B holds `gateway:creator` and no binding on gateway gw-1, owned by user A
- WHEN user B calls `UpdateGateway` (for example setting `image`) or `DeleteGateway` for gw-1
- THEN the request returns PermissionDenied
- AND `GetGateway` for gw-1 returns NotFound
- AND `ListGateways` returns PermissionDenied

#### Scenario: SEC-RBAC-09.04 -- Users cannot read role bindings over gRPC

- GIVEN any user without a control-plane identity
- WHEN they call `ListRoleBindings` or `WatchRoleBindings`
- THEN the request returns PermissionDenied

#### Scenario: SEC-RBAC-09.05 -- User cannot write an import ext kind over gRPC

- GIVEN a caller that is not a control-plane identity
- WHEN they call `CreateSandboxTemplate`, `UpdateProviderSpec`, or `DeleteSecretSource` over gRPC
- THEN the request returns PermissionDenied
- AND `platform:admin` MAY still list, watch, and get those kinds

#### Scenario: SEC-RBAC-09.06 -- Import reconciler writes an owned ext resource and ownership cannot be forged

- GIVEN the control-plane import reconciler reconciling `Repository` R1
- WHEN it calls `CreateSandboxTemplate` with a client-supplied `repository_id` of R2
- THEN the server SHALL set `repository_id` to R1 from the reconciled `Repository`
- AND it SHALL ignore the client-supplied R2 value

#### Scenario: SEC-RBAC-09.07 -- Import write is refused outside the owning Repository

- GIVEN a `SandboxTemplate` owned by `Repository` R2 or created directly with no ownership mark
- WHEN the import reconciler for `Repository` R1 attempts to update or delete it
- THEN the write SHALL be refused

#### Scenario: SEC-RBAC-09.08 -- Control plane reads CI kinds; CIProvider create/delete and user CITrust writes are denied over gRPC

- GIVEN a registered control-plane identity reconciling CI federation
- WHEN it calls `WatchCITrusts`, `ListCIProviders`, or `GetCIProvider`
- THEN the read SHALL be authorized
- WHEN any caller (user or control plane) calls `CreateCIProvider` or `DeleteCIProvider` over gRPC
- THEN the request SHALL return PermissionDenied (`CIProvider` spec is authored over HTTP and is not importable; only a status-only write-back is allowed, SEC-RBAC-27)
- WHEN a user caller (without a control-plane identity) calls `CreateCITrust`, `UpdateCITrust`, or `DeleteCITrust` over gRPC
- THEN the request SHALL return PermissionDenied (a user authors `CITrust` over HTTP)

#### Scenario: SEC-RBAC-09.09 -- Import reconciler writes a CITrust owned by its Repository on that Repository's gateway

- GIVEN the control-plane import reconciler reconciling `Repository` R1 whose `.hypershell` declares a `Gateway` owned by R1 and a `CITrust` referencing that gateway by name
- WHEN it calls `CreateCITrust` as the control-plane identity with R1's import metadata
- THEN the write SHALL be authorized, the server SHALL set `repository_id` to R1, and the per-gateway tenancy gate SHALL be satisfied because the referenced `Gateway` is owned by R1 (SEC-RBAC-26)
- WHEN the same import attempts a `CITrust` referencing a `Gateway` not owned by R1
- THEN the write SHALL be refused

#### Scenario: SEC-RBAC-09.10 -- Control plane finalizes its own-cluster tombstone but still cannot delete

- GIVEN a registered control-plane identity for cluster `X`
- AND a soft-deleted (tombstone) gateway on `X`, a live gateway on `X`, and a tombstone gateway on another cluster `Y`
- WHEN the control plane calls `FinalizeGatewayDeletion` for its own-cluster tombstone
- THEN the call SHALL be authorized
- WHEN it calls `FinalizeGatewayDeletion` for the live gateway on `X`, for the tombstone on `Y`, or for an unknown id
- THEN the request SHALL return `PERMISSION_DENIED`
- WHEN it calls `DeleteGateway` for its own-cluster tombstone
- THEN the request SHALL still return `PERMISSION_DENIED`
- AND a user caller (without a control-plane identity) calling `FinalizeGatewayDeletion` SHALL be denied whatever its bindings

#### Scenario: SEC-RBAC-09.11 -- Import writes need a Repository whose import is allowed

- GIVEN the import reconciler reconciling the `Pending` `Repository` R1, whose `import_allowed` is `false`, and R1 owns the `SandboxTemplate` `st-1`
- WHEN it calls `CreateSandboxTemplate`, `UpdateSandboxTemplate`, or `CreateGateway` with R1's import metadata
- THEN each call SHALL return `FailedPrecondition` whose message starts with `repository_not_verified`, and SHALL change nothing
- AND `DeleteSandboxTemplate` for `st-1` with R1's import metadata SHALL be authorized

#### Scenario: SEC-RBAC-09.12 -- Import writes need the verified commit

- GIVEN the import reconciler reconciling the `Verified` `Repository` R1 with `import_source` `verified_commit` and `verified_commit_sha` C1, and R1 owns the `SandboxTemplate` `st-1`
- WHEN it calls `UpdateSandboxTemplate` or `CreateGateway` with R1's import metadata and `x-hypershell-import-commit-sha` C2, or with no commit metadata
- THEN each call SHALL return `FailedPrecondition` whose message starts with `repository_commit_not_verified`, and SHALL change nothing
- AND the same calls with `x-hypershell-import-commit-sha` C1 SHALL be authorized and SHALL store `source_commit_sha` C1
- AND `DeleteSandboxTemplate` for `st-1` with R1's import metadata and no commit metadata SHALL be authorized

#### Scenario: SEC-RBAC-09.13 -- Only an import write sets the source path

- GIVEN the import reconciler reconciling the `Verified` `Repository` R1 with `verified_commit_sha` C1
- WHEN it calls `CreateSandboxTemplate` for `st-1` with R1's import metadata, `x-hypershell-import-commit-sha` C1, and `source_path` `.hypershell/templates/st-1.yaml`
- THEN `st-1` SHALL have `source_path` `.hypershell/templates/st-1.yaml`
- AND a REST create of the `SandboxTemplate` `st-2` whose body sets `source_path` SHALL store an empty `source_path`
- AND an import update of `st-1` with `source_path` `../outside.yaml` SHALL return `InvalidArgument` and SHALL change nothing

### Requirement: SEC-RBAC-18 -- Gateway Field Write Policy

The gateway write surface SHALL enforce a single, default-deny, field-level write
policy. The field ownership and allowlist are defined canonically in
[`platform/data-model.spec.md`](../platform/data-model.spec.md) ("Requirement: Gateway
Field Ownership and Write Policy", PLAT-DATA-23); this requirement defines how the
authorization layer identifies the caller and where the policy is enforced so REST,
gRPC, and `hsctl apply` are all covered at ONE chokepoint.

The authorization layer SHALL mark every gateway write request in the request context
with one of three caller kinds, and the gateway service write funnel
(`service.Replace` for update and `service.Create` for create) SHALL enforce the
field policy from that marker:

- **`user`** - a normal authenticated REST or gRPC caller (including `hsctl apply`).
- **`import`** - a control-plane gRPC request carrying the
  `x-hypershell-import-repository-id` metadata (the declarative `.hypershell` import),
  detected by the same mechanism that enforces import ownership in this spec
  (SEC-RBAC-09, "Declarative-import writes").
- **`control-plane`** - a control-plane gRPC request WITHOUT import metadata (the
  internal reconcile write-back path).

A `user` or `import` caller SHALL be allowed to write only the allowlist (`name` and
`additional_ca_bundle` on update plus the field-specific REST exceptions SEC-RBAC-36 and
SEC-RBAC-40 for entitled users; `name`, `additional_ca_bundle`, exactly one of `placement`/`cluster_id` + the create-only
`dedicated_route` request flag + the create-only `workspace_mode` operator opt-in on
create, PLAT-DATA-26 / OSG-OPWS-01). Any other field that differs from the stored
value (update) or is set (create) SHALL be rejected, naming the field: `403 Forbidden`
over REST, `PERMISSION_DENIED` over gRPC. Re-sending an unchanged value SHALL be a
no-op. Supplying `cluster_id` is on the allowlist but is additionally gated to
`gateway:cluster-targeting` for a `user` caller and denied to an `import` caller
(SEC-RBAC-34); any other caller places by `placement` selector only. Only a `control-plane` (non-import) caller SHALL bypass the field policy and
retain full write of platform-managed and observed fields. An `import` caller SHALL
NOT set `dedicated_route` or `workspace_mode`: the service funnel rejects an import
create that sets either with its own entitlement-specific message (PLAT-DATA-26,
OSG-OPWS-01). The create-boundary entitlement checks themselves are defined in
"Requirement: Gateway Dedicated Route Creator Role" (SEC-RBAC-20) and "Requirement:
Gateway Operator Workspace Creator Role" (SEC-RBAC-28).

Enforcing the policy in the service funnel - not per handler - closes the
whole-row-replace gap whereby a gRPC `UpdateGateway` could set more than a REST
`PATCH`, and closes the import loophole whereby a GitOps manifest could declare
platform-managed fields the direct user API forbids. This field policy is an
ownership boundary on who authored the value, not an access grant, so it does not
depend on the request-level role-enforcement mode; a caller that
needs to author platform-managed fields SHALL do so as the control-plane identity.

#### Scenario: SEC-RBAC-18.01 -- User gRPC UpdateGateway of a locked field is denied

- GIVEN a `user` gRPC `UpdateGateway` that changes a non-allowlisted field (for example `image` or `tls_mode`)
- WHEN the gateway service evaluates the field policy
- THEN it SHALL return `PERMISSION_DENIED` naming the field
- AND the whole-row replace SHALL NOT persist the change

#### Scenario: SEC-RBAC-18.02 -- Import write is held to name + placement

- GIVEN an `import`-marked gRPC `CreateGateway`/`UpdateGateway` that declares a platform-managed field
- WHEN the gateway service evaluates the field policy
- THEN it SHALL reject the write naming the field, exactly as for a `user` caller

#### Scenario: SEC-RBAC-18.03 -- Control-plane internal write bypasses the field policy

- GIVEN a `control-plane` gRPC `UpdateGateway` with NO import metadata
- WHEN it writes platform-managed or observed fields
- THEN the field policy SHALL permit the write

### Requirement: SEC-RBAC-19 -- Extension Kind REST Authorization

The Extension API kinds served under `/api/hypershell/ext/` (`AgentRuntime`,
`AgentWorkspace`, `WorkspaceMembership`, `SandboxTemplate`, `ProviderSpec`,
`ProviderBinding`, `InferenceRoute`, `SecretSource`, `Repository`, `CIProvider`,
`CITrust`) SHALL sit
behind the same authentication and authorization as the `/v1` kinds. The
framework mounts the `ext` prefix on a subrouter separate from `/v1` and
applies the same Authorizer to it (SEC-RBAC-24), with `Surface` set to `ext`
(exercised by `components/api-server/test/authz`). The framework's built-in
`RequireIdentity` policy checks identity presence only and SHALL NOT be used
as the authorization boundary for these routes.

Every extension kind registered by a plugin with
`RegisterPrefixedRoutes(_, "ext", ...)` SHALL be present in the RBAC
allow-list (`extKinds`), so an ext path whose resource is not a known
extension kind SHALL be denied (fail closed) rather than falling back to the
`gateway:creator` default that unknown `/v1` resources receive. The allow-list
and the set of ext-registering plugins SHALL be kept in sync: a plugin that
registers an ext route but is absent from the allow-list is fail-closed for
every caller including `platform:admin`, which is a latent outage, not a
deliberate deny. `CIProvider` (`ci_providers`) and `CITrust` (`ci_trusts`)
SHALL be in the allow-list; without an entry every request to them returns
403.

At the middleware gate, every ext method (read and write) SHALL require
`gateway:creator` or `platform:admin` by default: these kinds are authored over HTTP
(`hsctl` and the generated SDKs), which is the authoring posture the gRPC
rules defer to ("these kinds are authored over HTTP", gRPC Authorization). Three
kinds use a different gate instead of the `gateway:creator` default:

- `ci_providers` SHALL require the narrow `ci-federation:admin` role (or
  `platform:admin`) for every method, NOT `gateway:creator`; a forge
  registration is a platform operation, not a gateway-authoring one
  (SEC-RBAC-21).
- `ci_trusts` is a gateway-scoped tenancy kind authorized per referenced
  gateway (SEC-RBAC-22); a bare `gateway:creator` with no binding on the
  referenced gateway SHALL NOT author one.
- `repositories` keeps the `gateway:creator` default for every method except
  `DELETE /repositories/{id}`, which SHALL pass the middleware gate for every
  authenticated caller and be authorized in the handler: an owner of the
  registration, a `platform:admin`, or the registrant of a registration that never
  verified (`platform/data-model.spec.md`, PLAT-DATA-41). The owners of a registration
  come from its repository's registration file, not from HyperShell roles. The
  verification request `POST /repositories/{id}/verify` (PLAT-DATA-43) is a method of
  the `repositories` kind and keeps the `gateway:creator` default.

The gateway-scoped ext kinds SHALL additionally enforce per-resource tenancy
in their handlers, because the creator gate alone cannot confine a creator to
their own gateways:

- `AgentRuntime` create, update, and delete SHALL require `gateway:owner` or
  `gateway:admin` on the referenced gateway, or `platform:admin`
  (owner-equivalent for management, GTW-ACC-08).
- `SecretSource` create, update, and delete SHALL resolve the target
  `agent_runtime_id` to its `AgentRuntime` and require `gateway:owner` or
  `gateway:admin` on that runtime's gateway, or `platform:admin`. A submission
  naming an `AgentRuntime` that does not exist SHALL be rejected with `404`
  and SHALL write nothing to the secret store.
- The `SecretSource` secret-store write SHALL happen only after the tenancy
  check passes; a rejected submission SHALL leave the store and the database
  unchanged.
- `Repository` create SHALL require `gateway:creator` or `platform:admin` (the gate
  above): a caller with neither role SHALL get `403 Forbidden`, and nothing SHALL be
  written. The caller becomes the registrant. `Repository` list and get keep the gate,
  and SHALL show a caller only the registrations visible to that caller: those where
  the caller is the registrant or an owner, and every registration for a
  `platform:admin`. A get of a registration that is not visible SHALL return `404`
  (SEC-RBAC-10). `Repository` `PATCH` SHALL require an owner of the
  registration (a username in its `owners`, which come from the repository's
  registration file) or `platform:admin`, and SHALL change only `secret_source_id`.
  A `Repository` verification request SHALL require an owner, the registrant, or
  `platform:admin`. `Repository` delete SHALL require an owner or `platform:admin`,
  or the registrant for a registration that has no owners, and SHALL NOT require
  `gateway:creator` (see the gate above). A permitted delete also removes the resources that
  the registration imported, on the authority of the `Repository` delete and not of
  the REST rule of each imported Kind (PLAT-DATA-46). The registration challenge SHALL be shown
  only to the registrant and the owners. What a delete removes (`imported_resources`,
  with the names of imported gateways, platform service accounts, and blocking agent
  runtimes) SHALL be shown only to a caller who may delete the registration. The full contract is in
  `platform/data-model.spec.md` (PLAT-DATA-41, PLAT-DATA-43, PLAT-DATA-46).
- `CITrust` create, update, and delete SHALL require `gateway:owner` or
  `gateway:admin` on the referenced gateway, or `platform:admin`, through the
  same `CanManageGatewayResources` check the other gateway-scoped kinds use.
  The `gateway_id` SHALL be read from the request body on create and from the
  stored record on update and delete, mirroring how `AgentRuntime` resolves and
  enforces its gateway scope in-handler. The full tenancy contract and its
  scenarios are in SEC-RBAC-22.

The `SecretSource` `path` SHALL be derived server-side from the submission
identity on every create, value-bearing and reference-only alike; a
client-supplied `path` SHALL be ignored on create and SHALL NOT be settable on
update. Honoring a client path would let any creator point a `SecretSource` at
another tenant's store location, which the control plane would then place
into the caller's namespace. The control-plane declarative import reconciler
writes its own paths over gRPC and is unaffected by this rule.

#### Scenario: SEC-RBAC-19.01 -- Unbound creator cannot overwrite another tenant's secret

- GIVEN user A holds `gateway:owner` on gw-1 and has declared an AgentRuntime
  on gw-1 with a submitted secret
- AND user B holds `gateway:creator` and no binding on gw-1
- WHEN user B submits a secret value naming that AgentRuntime and its secret
  name
- THEN the response SHALL be `403 Forbidden`
- AND the secret store entry at the AgentRuntime's deterministic location
  SHALL be unchanged

#### Scenario: SEC-RBAC-19.02 -- Reference-only create ignores a client-supplied path

- GIVEN a caller authorized on the target AgentRuntime's gateway
- WHEN the caller creates a reference-only `SecretSource` with a
  client-supplied `path` pointing at another resource's store location
- THEN the created record's `path` SHALL be the server-derived convention
  location, not the client-supplied value

#### Scenario: SEC-RBAC-19.03 -- Unbound creator cannot plant an AgentRuntime on another tenant's gateway

- GIVEN user B holds `gateway:creator` and no binding on gw-1 (owned by user A)
- WHEN user B creates an `AgentRuntime` referencing gw-1
- THEN the response SHALL be `403 Forbidden`

#### Scenario: SEC-RBAC-19.04 -- platform:admin manages gateway-scoped ext kinds

- GIVEN user P holds `platform:admin` and no binding on gw-1
- WHEN user P creates, updates, or deletes an `AgentRuntime` or `SecretSource`
  scoped to gw-1
- THEN the request SHALL be authorized (owner-equivalent, GTW-ACC-08)

#### Scenario: SEC-RBAC-19.05 -- Unknown ext resource fails closed

- GIVEN a request to `/api/hypershell/ext/<unknown-kind>`
- WHEN the RBAC middleware evaluates it
- THEN the request SHALL be denied even for a `gateway:creator` caller

#### Scenario: SEC-RBAC-19.06 -- A Repository owner deletes without gateway:creator

- GIVEN the `Verified` `Repository` R1 with `owners` `[maint-1]`, and maint-1 is authenticated and holds neither `gateway:creator` nor `platform:admin`
- WHEN maint-1 sends `DELETE /api/hypershell/ext/repositories/{R1}`
- THEN the middleware gate SHALL pass the request and the handler SHALL authorize it
- AND `GET`, `PATCH`, and `POST .../verify` for R1 by maint-1 SHALL return `403 Forbidden` at the gate
- AND `DELETE` of R1 by an authenticated user who is not an owner, not the registrant, and not a `platform:admin` SHALL return `403 Forbidden` from the handler

#### Scenario: SEC-RBAC-19.07 -- A Repository create needs gateway:creator or platform:admin

- GIVEN user-n is authenticated and holds neither `gateway:creator` nor `platform:admin`, because the realm default role is not assigned to user-n
- WHEN user-n sends `POST /api/hypershell/ext/repositories` with a valid `Repository`
- THEN the response SHALL be `403 Forbidden`
- AND no `Repository` SHALL be written
- AND `GET /api/hypershell/ext/repositories` by user-n SHALL return `403 Forbidden` at the gate

### Requirement: SEC-RBAC-20 -- Gateway Dedicated Route Creator Role

A platform-wide role `gateway:dedicated-route-creator` SHALL gate the create-only
`dedicated_route` request field (the dedicated per-gateway route and wildcard
certificate path,
[`platform/data-model.spec.md`](../platform/data-model.spec.md) "Requirement:
Gateway Dedicated Route Request Field", PLAT-DATA-26, and
[`platform/openshell-gateway-routing.spec.md`](../platform/openshell-gateway-routing.spec.md)
OSG-ROUT-12). The role exists because a dedicated per-gateway route and certificate
is a rate-limited resource (one certificate order, one load balancer, and one
wildcard DNS record per gateway), so the entitlement is deliberately separate from
`gateway:creator` and is not granted to every creator.

**Assignment (Keycloak-owned, JWT-synced).** The role SHALL be JWT-synced, like
`gateway:creator` and `platform:admin`: assignment is owned by Keycloak (a realm
role synced to a global-scope RoleBinding on sign-in), the RoleBinding API SHALL
reject a direct assignment with 403 and a gateway-scoped binding with 400 (the role
requires scope=global), and a binding whose role the JWT no longer carries SHALL be
removed on the caller's next sign-in. The role record SHALL be seeded by migration
with `built_in: true` (SEC-RBAC-15).

**Grants nothing else.** Holding `gateway:dedicated-route-creator` SHALL grant
nothing beyond the right to set `dedicated_route = true` on a gateway create. It
does not create or own gateways (that still requires `gateway:creator`), confers no
per-gateway access, no OpenShell mapping, and no ManagedCluster or ext-kind
permissions: it is a marker/entitlement role checked only at the gateway create
boundary. `platform:admin` SHALL also qualify to request `dedicated_route`.

**Enforcement (body-dependent, at the create boundaries).** The entitlement SHALL
be enforced in the REST gateway Create handler and the gRPC `CreateGateway` handler,
NOT in the path authorization middleware: the request is carried in the body, which
the middleware never sees. The handler SHALL resolve the caller's role bindings
through the role-binding service lookup and fail closed: a missing caller identity,
an unwired lookup, or bindings holding neither `gateway:dedicated-route-creator` nor
`platform:admin` SHALL reject the create with 403 (`PermissionDenied` over gRPC)
naming the role and the rate-limit rationale. A binding-lookup failure SHALL surface
as a server error rather than an authorization denial, so a transient database
problem does not tell the caller to request a role it may already hold. The check
SHALL be a no-op exactly when authentication is off (SEC-RBAC-14), because there is
then no caller identity whose bindings could be looked up. A privileged control-plane write bypasses the check; a
declarative-import create that sets the flag is rejected by the service funnel with
its own message (PLAT-DATA-26), because a control-plane identity holds no user
bindings.

#### Scenario: SEC-RBAC-20.01 -- Entitled caller requests a dedicated route

- GIVEN a caller holding `gateway:creator` and `gateway:dedicated-route-creator`
  (both from Keycloak)
- WHEN the caller creates a gateway with `dedicated_route = true` over REST or gRPC
- THEN the create SHALL be accepted and the route opt-in applied (PLAT-DATA-26)

#### Scenario: SEC-RBAC-20.02 -- Plain creator is rejected naming the role

- GIVEN a caller holding only `gateway:creator`
- WHEN the caller creates a gateway with `dedicated_route = true`
- THEN the response SHALL be 403 Forbidden over REST and PermissionDenied over gRPC
- AND the reason SHALL name `gateway:dedicated-route-creator` and state the
  rate-limit rationale
- AND no gateway SHALL be persisted
- AND a create from the same caller that does not set the flag is unaffected

#### Scenario: SEC-RBAC-20.03 -- platform:admin qualifies

- GIVEN a caller holding `platform:admin` (and `gateway:creator`)
- WHEN the caller creates a gateway with `dedicated_route = true`
- THEN the create SHALL be accepted

#### Scenario: SEC-RBAC-20.04 -- The role grants nothing else

- GIVEN a caller holding only `gateway:dedicated-route-creator`
- WHEN the caller attempts to create a gateway
- THEN the create SHALL be rejected with 403 (creating gateways still requires
  `gateway:creator`)
- AND the caller SHALL hold no per-gateway access through the role

#### Scenario: SEC-RBAC-20.05 -- Assignment is Keycloak-owned

- GIVEN an attempt to create a `gateway:dedicated-route-creator` RoleBinding through
  the RoleBinding API
- WHEN the binding is global-scoped
- THEN the create SHALL be rejected with 403 (the role can only be assigned via
  Keycloak)
- AND a gateway-scoped binding SHALL be rejected with 400 (the role requires
  scope=global)
- AND a JWT carrying the realm role SHALL sync the global binding the create path
  checks

#### Scenario: SEC-RBAC-20.06 -- The gate fails closed

- GIVEN a create requesting `dedicated_route` from a user caller
- WHEN the caller identity is missing or the binding lookup is unwired
- THEN the create SHALL be rejected with the 403 entitlement rejection
- WHEN the binding lookup itself fails
- THEN the failure SHALL surface as a server error, not an authorization denial

### Requirement: SEC-RBAC-28 -- Gateway Operator Workspace Creator Role

A platform-wide role `gateway:operator-workspace-creator` SHALL gate selecting
`operator` workspace mode on a gateway create (the per-gateway operator-managed
workspace opt-in,
[`platform/gateway-operator-workspaces.spec.md`](../platform/gateway-operator-workspaces.spec.md)
OSG-OPWS-01, and
[`platform/openshell-gateway.spec.md`](../platform/openshell-gateway.spec.md)
OSG-CORE-18). The role exists because operator mode widens a gateway's access to
external Kubernetes resources - an external operator owns the gateway's tenant
workspace namespaces, identities, storage, and policies under an
administrator-installed operator admission policy, beyond the self-contained
per-workspace provisioning an ordinary gateway performs
([`platform/gateway-operator-workspaces.spec.md`](../platform/gateway-operator-workspaces.spec.md)
OSG-OPWS-02, OSG-OPWS-07.02) - so the entitlement is deliberately separate from
`gateway:creator` and is not granted to every creator.

**Assignment (Keycloak-owned, JWT-synced).** The role SHALL be JWT-synced, like
`gateway:creator`, `gateway:dedicated-route-creator`, and `platform:admin`:
assignment is owned by Keycloak (a realm role synced to a global-scope RoleBinding
on sign-in), the RoleBinding API SHALL reject a direct assignment with 403 and a
gateway-scoped binding with 400 (the role requires scope=global), and a binding
whose role the JWT no longer carries SHALL be removed on the caller's next sign-in.
The role record SHALL be seeded by migration with `built_in: true` (SEC-RBAC-15).

**Grants nothing else.** Holding `gateway:operator-workspace-creator` SHALL grant
nothing beyond the right to set `workspace_mode = operator` on a gateway create. It
does not create or own gateways (that still requires `gateway:creator`), confers no
per-gateway access, no OpenShell mapping, and no ManagedCluster or ext-kind
permissions: it is a marker/entitlement role checked only at the gateway create
boundary. `platform:admin` SHALL also qualify to select operator mode.

**Enforcement (body-dependent, at the create boundaries).** The entitlement SHALL
be enforced in the REST gateway Create handler and the gRPC `CreateGateway` handler,
NOT in the path authorization middleware: the request is carried in the body, which
the middleware never sees. The handler SHALL resolve the caller's role bindings
through the role-binding service lookup and fail closed: a missing caller identity,
an unwired lookup, or bindings holding neither `gateway:operator-workspace-creator`
nor `platform:admin` SHALL reject a create that sets `workspace_mode = operator` with
403 (`PermissionDenied` over gRPC) naming the role. A binding-lookup failure SHALL
surface as a server error rather than an authorization denial, so a transient
database problem does not tell the caller to request a role it may already hold. The
check SHALL be a no-op exactly when authentication is off (SEC-RBAC-14), because
there is then no caller identity whose bindings could be looked up. A privileged
control-plane write bypasses the check; a declarative-import create that sets the
field is rejected by the service funnel with its own message (OSG-OPWS-01), because
a control-plane identity holds no user bindings.

**Feature flag.** The entitlement is necessary but not sufficient: the service
funnel SHALL also reject a user operator selection while the API server feature
flag `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE` is not `true` (OSG-OPWS-01.07). The flag is
independent of authentication and RBAC enforcement.

#### Scenario: SEC-RBAC-28.01 -- Entitled caller selects operator mode

- GIVEN an API server with `HYPERSHELL_ENABLE_OPERATOR_WORKSPACE_MODE` enabled
- AND a caller holding `gateway:creator` and `gateway:operator-workspace-creator`
  (both from Keycloak)
- WHEN the caller creates a gateway with `workspace_mode = operator` over REST or gRPC
- THEN the create SHALL be accepted and the gateway provisioned in operator mode
  (OSG-OPWS-01)

#### Scenario: SEC-RBAC-28.02 -- Plain creator is rejected naming the role

- GIVEN a caller holding only `gateway:creator`
- WHEN the caller creates a gateway with `workspace_mode = operator`
- THEN the response SHALL be 403 Forbidden over REST and PermissionDenied over gRPC
- AND the reason SHALL name `gateway:operator-workspace-creator`
- AND no gateway SHALL be persisted
- AND a create from the same caller that does not select operator mode is unaffected

#### Scenario: SEC-RBAC-28.03 -- platform:admin qualifies

- GIVEN a caller holding `platform:admin` (and `gateway:creator`)
- WHEN the caller creates a gateway with `workspace_mode = operator`
- THEN the create SHALL be accepted

#### Scenario: SEC-RBAC-28.04 -- The role grants nothing else

- GIVEN a caller holding only `gateway:operator-workspace-creator`
- WHEN the caller attempts to create a gateway
- THEN the create SHALL be rejected with 403 (creating gateways still requires
  `gateway:creator`)
- AND the caller SHALL hold no per-gateway access through the role

#### Scenario: SEC-RBAC-28.05 -- Assignment is Keycloak-owned

- GIVEN an attempt to create a `gateway:operator-workspace-creator` RoleBinding
  through the RoleBinding API
- WHEN the binding is global-scoped
- THEN the create SHALL be rejected with 403 (the role can only be assigned via
  Keycloak)
- AND a gateway-scoped binding SHALL be rejected with 400 (the role requires
  scope=global)
- AND a JWT carrying the realm role SHALL sync the global binding the create path
  checks

#### Scenario: SEC-RBAC-28.06 -- The gate fails closed

- GIVEN a create selecting `operator` mode from a user caller
- WHEN the caller identity is missing or the binding lookup is unwired
- THEN the create SHALL be rejected with the 403 entitlement rejection
- WHEN the binding lookup itself fails
- THEN the failure SHALL surface as a server error, not an authorization denial

### Requirement: SEC-RBAC-21 -- CI Federation Admin Role

A platform-wide role `ci-federation:admin` SHALL authorize the `ci_providers`
extension kind (`CIProvider`, PLAT-DATA-24: register, read, update, and delete a
CI OIDC forge) and SHALL authorize nothing else. The role exists so the gitops
CI-federation seeder can register forges with a least-privilege credential
instead of `platform:admin`: forge registration is a narrow platform operation,
and granting the seeder blanket platform administration to perform it would be
over-broad.

**Authorization.** At the ext middleware gate, every `ci_providers` method
(create, read, update, delete) SHALL require `ci-federation:admin` or
`platform:admin`. A caller holding neither SHALL be denied: a `ci_providers`
collection request without the role SHALL be rejected with 403, and a request
to a specific `ci_providers/{id}` MAY be masked as 404 per the not-found-masking
convention (SEC-RBAC-10). `gateway:creator` alone SHALL NOT authorize
`ci_providers`; the generic ext creator gate does not apply to this kind
(SEC-RBAC-19). The CI trust options of a gateway
(`platform/ci-trust-ext-api.spec.md`, PLAT-CITR-27) are not a `ci_providers` method:
they give the readers of a gateway's `CITrust` records (SEC-RBAC-22) only the `id`,
`name`, `forge`, and readiness of each `CIProvider`.

**Assignment (API-assignable, platform-admin-granted).** Unlike
`gateway:creator`, `gateway:dedicated-route-creator`, and `platform:admin`, this
role SHALL NOT be Keycloak-owned/JWT-synced: authorization over `ci_providers`
is a decision HyperShell makes from its own RBAC, not one delegated to a Keycloak
realm role. The role SHALL be assignable through the RoleBinding API as a
global-scope binding, and only a caller holding `platform:admin` or the narrow
`ci-federation:grantor` bootstrap role (SEC-RBAC-23) SHALL be permitted to grant
or revoke it; a caller holding neither SHALL be rejected with 403. A
gateway-scoped binding SHALL be rejected with 400 (the role requires
scope=global). Because the role is not JWT-synced, a JWT carrying a realm role of
the same name SHALL NOT produce a binding, and an API-created binding SHALL NOT
be revoked by the recipient's next sign-in. The role record SHALL be seeded by an
additive, idempotent migration with `built_in: true`, mirroring how
`gateway:admin` and `gateway:dedicated-route-creator` were added (SEC-RBAC-15);
the seed SHALL be re-runnable without error and SHALL NOT alter existing
bindings.

**Grants nothing else.** Holding `ci-federation:admin` SHALL grant no gateway
creation, no per-gateway access, no OpenShell mapping, no ManagedCluster
authority, and no other ext-kind authority (it does not authorize `ci_trusts`,
`agent_runtimes`, `secret_sources`, or any other kind). It is a marker
entitlement checked only at the `ci_providers` ext gate. `platform:admin`
remains owner-equivalent and also qualifies.

#### Scenario: SEC-RBAC-21.01 -- CI federation admin registers a provider

- GIVEN a caller (for example the gitops seeder service account) holding only `ci-federation:admin`
- WHEN the caller creates, updates, reads, or deletes a `CIProvider`
- THEN the request SHALL be authorized

#### Scenario: SEC-RBAC-21.02 -- Caller without the role is denied

- GIVEN a caller holding only `gateway:creator` (and no `ci-federation:admin` or `platform:admin`)
- WHEN the caller creates a `CIProvider`
- THEN the response SHALL be 403 Forbidden
- AND a request to a specific `ci_providers/{id}` MAY be masked as 404

#### Scenario: SEC-RBAC-21.03 -- The role grants nothing else

- GIVEN a caller holding only `ci-federation:admin`
- WHEN the caller attempts to create a `Gateway`, create a `CITrust`, or write any other ext kind
- THEN every such request SHALL be denied (the role authorizes only `ci_providers`)

#### Scenario: SEC-RBAC-21.04 -- platform:admin qualifies

- GIVEN a caller holding `platform:admin` and no `ci-federation:admin`
- WHEN the caller manages a `CIProvider`
- THEN the request SHALL be authorized (owner-equivalent)

#### Scenario: SEC-RBAC-21.05 -- Assignment is API-driven, platform-admin- or grantor-gated

- GIVEN an attempt to create a `ci-federation:admin` RoleBinding through the RoleBinding API
- WHEN the binding is global-scoped AND the caller holds `platform:admin` or `ci-federation:grantor` (SEC-RBAC-23)
- THEN the create SHALL succeed
- AND WHEN the caller holds neither THEN the create SHALL be rejected with 403
- AND a gateway-scoped binding SHALL be rejected with 400 (the role requires scope=global)
- AND the role SHALL NOT be JWT-synced: a JWT carrying the realm role SHALL NOT create a binding, and an API-created binding SHALL survive the recipient's next sign-in
- AND deleting a `ci-federation:admin` binding SHALL require the same authority (`platform:admin` or `ci-federation:grantor`)

### Requirement: SEC-RBAC-22 -- CITrust Per-Gateway Tenancy

The `ci_trusts` extension kind (`CITrust`, PLAT-DATA-25) SHALL be authorized per
referenced gateway, reusing the existing per-gateway tenancy model rather than a
new platform role. A `CITrust` declares that a repository's CI may federate onto
a gateway the caller already controls, so the right to author one SHALL be the
right to manage that gateway's resources.

**Write authorization.** `CITrust` create, update, and delete SHALL require
`gateway:owner` or `gateway:admin` on the referenced gateway, or `platform:admin`
(owner-equivalent for management, GTW-ACC-08), through the shared
`CanManageGatewayResources` check. The `gateway_id` SHALL be resolved from the
request body on create and from the stored record on update and delete, so the
enforced gateway is always the one the `CITrust` actually targets. This is the
same resolution-and-enforcement pattern `agent_runtimes` and `secret_sources`
use. The `role` a `CITrust` grants SHALL NOT exceed the caller's own rights on
that gateway (PLAT-CITR-03 / PLAT-DATA-25.03).

This human-caller tenancy gate has one non-human counterpart: the declarative
`.hypershell` import (PLAT-DATA-25, PLAT-CITR-10), which authors a `CITrust` as the
control-plane import identity rather than a gateway owner. On that path the equivalent
of this gate is Repository ownership of the referenced gateway, specified in SEC-RBAC-26;
the HTTP tenancy check here is unchanged for every human caller.

**Deny-by-default.** A caller with no `gateway:owner`, `gateway:admin`, or
`platform:admin` authority over the referenced gateway SHALL be denied: an
unbound caller, a `gateway:creator` with no binding on that gateway, and a
`gateway:viewer` on that gateway SHALL all be rejected on write. A caller bound
only to a different gateway SHALL NOT manage another gateway's trusts.

**Reads.** A `gateway:owner`, `gateway:admin`, or `gateway:viewer` on the
referenced gateway (or `platform:admin`) MAY read that gateway's `CITrust`
records; a caller with no binding on the referenced gateway SHALL NOT, and a
request to a specific `ci_trusts/{id}` MAY be masked as 404 per SEC-RBAC-10. The
same read rule authorizes the CI trust options of a gateway
(`platform/ci-trust-ext-api.spec.md`, PLAT-CITR-27), and a caller who may not read
them SHALL get `404`. The options report, as `can_manage`, the result of the write
check above for the caller, so that a client shows management controls from the API
server's decision and not from session roles.

#### Scenario: SEC-RBAC-22.01 -- Gateway owner creates a trust on their own gateway

- GIVEN caller A holds `gateway:owner` on gw-1
- WHEN caller A creates a `CITrust` referencing gw-1
- THEN the request SHALL be authorized

#### Scenario: SEC-RBAC-22.02 -- Gateway admin may manage trusts

- GIVEN caller A holds `gateway:admin` on gw-1
- WHEN caller A creates, updates, or deletes a `CITrust` referencing gw-1
- THEN the request SHALL be authorized

#### Scenario: SEC-RBAC-22.03 -- Viewer cannot write, deny-by-default holds

- GIVEN caller V holds `gateway:viewer` on gw-1 and caller U holds no binding on gw-1
- WHEN either creates, updates, or deletes a `CITrust` referencing gw-1
- THEN the response SHALL be 403 Forbidden
- AND no Keycloak mapping or RBAC binding SHALL be created

#### Scenario: SEC-RBAC-22.04 -- Cross-gateway isolation

- GIVEN caller A holds `gateway:owner` on gw-a and no binding on gw-b
- WHEN caller A creates, updates, or deletes a `CITrust` referencing gw-b
- THEN the response SHALL be 403 Forbidden (a specific-id request MAY be 404)

#### Scenario: SEC-RBAC-22.05 -- Owner, admin, or viewer may read a gateway's trusts

- GIVEN caller R holds `gateway:viewer` on gw-1
- WHEN caller R reads the `CITrust` records for gw-1
- THEN the read SHALL be authorized
- AND a caller with no binding on gw-1 SHALL NOT read them

#### Scenario: SEC-RBAC-22.06 -- CI trust options follow the read and write checks

- GIVEN caller R holds `gateway:viewer` on gw-1, caller A holds `gateway:admin` on gw-1, and caller X has no binding on gw-1
- WHEN each requests the CI trust options of gw-1 (PLAT-CITR-27)
- THEN caller R SHALL get `can_manage` `false`, and caller A SHALL get `can_manage` `true`
- AND caller X SHALL get `404`
- AND no response SHALL contain a `CIProvider` `issuer`, `jwks_url`, or `audience`

### Requirement: SEC-RBAC-25 -- Low-Level RoleBinding Write Authorization

The low-level generic `RoleBinding` resource (`POST /api/hypershell/v1/role_bindings`
and `DELETE /api/hypershell/v1/role_bindings/{id}`) SHALL authorize every create and
every delete against an explicit, default-deny write policy. A caller SHALL change a
binding only when a rule grants that exact operation on that exact target role. Being
authenticated, or holding an unrelated role binding, SHALL NOT by itself authorize a
write. A role for which no rule grants the operation SHALL be denied, so adding a role
to the database never silently makes it assignable or removable through this resource.

This requirement governs write authorization only. It SHALL NOT broaden or narrow read
access to roles, role bindings, or any other resource.

**Write policy.** The resource SHALL enforce this table for both create and delete:

| Target role | Create | Delete |
| --- | --- | --- |
| `gateway:owner`, `gateway:admin`, `gateway:viewer` | Require the caller to hold `gateway:owner` on the exact target gateway | Require the caller to hold `gateway:owner` on the stored binding's actual gateway |
| Keycloak-owned platform roles (`platform:admin`, `gateway:creator`, `gateway:dedicated-route-creator`, `ci-federation:grantor`) | Reject; these are JWT-synced and managed through Keycloak | Reject; these are JWT-synced and managed through Keycloak |
| `ci-federation:admin` | API-assignable (SEC-RBAC-21): require the caller to hold `platform:admin` or `ci-federation:grantor` (global scope); the binding must be `scope=global` | Require the same authority (`platform:admin` or `ci-federation:grantor`) |
| `managed-cluster-registrar` | Reject direct user assignment; registration stays JWT-controlled (SEC-RBAC-16) | Reject direct user deletion |
| Any other or future role | Reject until an explicit policy is added | Reject until an explicit policy is added |

The gateway-role rows SHALL reuse the same gateway ownership and owner-removal rules as
the supported access-management workflow (`platform/gateway-access-management.spec.md`
GTW-ACC-04/GTW-ACC-05/GTW-ACC-06), including last-owner protection (GTW-ACC-07): a
delete that would remove a gateway's last `gateway:owner` SHALL be refused. The
low-level resource SHALL NOT be a weaker path than the access facade and SHALL NOT let a
`gateway:admin` or `gateway:viewer` bypass the owner requirement. Richer delegation (a
`gateway:admin` granting `gateway:admin`/`gateway:viewer`) remains available through the
access facade, not this generic resource.

`platform:admin` SHALL NOT receive a blanket bypass on this low-level resource; a
platform administrator manages access through the facade at
`/api/hypershell/v1/gateways/{id}/access` instead (SEC-RBAC-07). A `platform:admin` who
also holds `gateway:owner` on the target gateway qualifies through that ownership, like
any other owner.

**Shared enforcement in the service.** A single shared authorization check SHALL be
used by both `Create` and `Delete`. It SHALL evaluate the operation, the authenticated
caller, the stored role, the scope, and the target gateway, and SHALL run before any row
or event is written. For delete, the service SHALL load the existing binding and
authorize against its stored role, scope, and gateway; it SHALL NOT trust a
caller-supplied scope or gateway to decide which permissions apply. The HTTP RBAC
middleware MAY remain as an additional coarse gate, but the service check SHALL be the
authoritative decision and SHALL hold even when the service is called outside the REST
handler. These rules SHALL apply equally to create and delete and SHALL NOT depend on
the middleware having run first.

**Missing identity.** A user-facing write with no authenticated caller identity SHALL be
rejected. The ownership check SHALL NOT treat a missing caller user id as permission;
the previous success-on-missing-identity path SHALL be removed.

**Target validation.** A create SHALL require a valid, existing target user and an
existing role. A gateway-scoped binding SHALL reference an existing gateway and use
`scope=gateway`; a global role SHALL use `scope=global`. Missing or empty user, role, or
gateway ids, and scope/role combinations that do not match, SHALL be rejected before
persistence.

**No persistent effect on denial.** A rejected create or delete SHALL leave both the
RoleBinding rows and the Event stream unchanged.

**Trusted internal operations stay explicit.** Server-initiated writes -- initial
gateway-owner creation on gateway create (SEC-RBAC-04), JWT role synchronization
(SEC-RBAC-03), control-plane reconciliation, and cleanup -- SHALL be performed through
dedicated internal methods with a defined caller and purpose, NOT by permitting
anonymous service calls or a general client-controlled bypass of this policy. Existing
gRPC restrictions (SEC-RBAC-09: `RoleBindingService` is denied to user callers) and
managed-cluster boundaries SHALL remain intact.

Regression coverage SHALL exercise this policy through the real RBAC middleware and the
role-binding service (`components/api-server/plugins/roleBindings`,
`components/api-server/test/authz`), proving that denied operations make no persistent
change and that the legitimate workflows above remain functional.

#### Operator Note: Pre-Deployment Binding Inventory

Before this policy is deployed, an operator SHALL inspect whether any existing
RoleBinding uses a role the new policy would reject. Such bindings SHALL be reported for
review; the rollout SHALL NOT automatically delete or rewrite them. Reconciliation may
later restore a binding a caller deletes; that restoration does not make the deletion
authorized.

#### Scenario: SEC-RBAC-25.01 -- Unauthenticated caller cannot create or delete

- GIVEN a caller with no authenticated identity
- WHEN the caller attempts `POST /api/hypershell/v1/role_bindings` or `DELETE /api/hypershell/v1/role_bindings/{id}`
- THEN the request SHALL be rejected
- AND no RoleBinding row and no Event SHALL be written

#### Scenario: SEC-RBAC-25.02 -- Default creator cannot grant itself a Keycloak-owned role

- GIVEN user A holds only the default `gateway:creator` role
- WHEN user A creates a `role_bindings` entry for itself requesting `platform:admin`, `gateway:creator`, `gateway:dedicated-route-creator`, or `ci-federation:grantor`
- THEN the response SHALL be 403 Forbidden naming the role as Keycloak-managed
- AND no binding SHALL be created
- AND WHEN user A requests the API-assignable `ci-federation:admin` (SEC-RBAC-21) without holding `platform:admin` or `ci-federation:grantor`
- THEN the response SHALL also be 403 Forbidden
- AND no binding SHALL be created

#### Scenario: SEC-RBAC-25.03 -- Unrelated user cannot delete another user's global binding

- GIVEN user A holds only `gateway:creator`
- AND user B holds a Keycloak-owned or otherwise global binding
- WHEN user A deletes user B's binding through the low-level resource
- THEN the response SHALL be 403 Forbidden
- AND user B's binding SHALL remain

#### Scenario: SEC-RBAC-25.04 -- Gateway owner grants and revokes supported roles on their gateway

- GIVEN user A holds `gateway:owner` on gw-1
- WHEN user A creates a `gateway:viewer`, `gateway:admin`, or `gateway:owner` binding on gw-1 for user B
- THEN the create SHALL be authorized
- WHEN user A later deletes one of those bindings
- THEN the delete SHALL be authorized, subject to last-owner protection (GTW-ACC-07)
- AND a delete that would remove gw-1's last `gateway:owner` SHALL be refused

#### Scenario: SEC-RBAC-25.05 -- Admin or viewer cannot bypass the owner requirement

- GIVEN user A holds `gateway:owner` on gw-1 only
- AND user C holds `gateway:admin` on gw-2 and user V holds `gateway:viewer` on gw-2
- WHEN user A creates or deletes a binding on gw-2 (a gateway A does not own)
- THEN the response SHALL be 403 Forbidden
- AND when user C or user V attempts the same operation on gw-2 through the low-level resource
- THEN the response SHALL also be 403 Forbidden (the low-level resource requires `gateway:owner`)

#### Scenario: SEC-RBAC-25.06 -- Role with no explicit policy is rejected for create and delete

- GIVEN the seeded `managed-cluster-registrar` role (or any role the policy does not grant)
- WHEN a caller creates a binding for that role through the low-level resource
- THEN the response SHALL be 403 Forbidden
- AND when a caller deletes an existing binding for that role
- THEN the response SHALL be 403 Forbidden
- AND no row or Event SHALL change

#### Scenario: SEC-RBAC-25.07 -- Invalid target is rejected before persistence

- GIVEN a create through the low-level resource
- WHEN the caller identity is missing, the target user id is missing or unknown, the referenced gateway does not exist, or the scope and role do not match
- THEN the request SHALL be rejected before any row or Event is written

#### Scenario: SEC-RBAC-25.08 -- Delete authorizes against stored values

- GIVEN an existing `gateway:viewer` binding on gw-1 for user B
- WHEN user A (who does not own gw-1) deletes it while supplying a scope or gateway id that would otherwise pass
- THEN the service SHALL authorize against the binding's stored role, scope, and gw-1 ownership
- AND the delete SHALL be refused
- AND the binding SHALL remain

#### Scenario: SEC-RBAC-25.09 -- Trusted internal and facade workflows still work

- GIVEN the server-initiated paths: gateway-owner creation on gateway create, JWT role synchronization, reconciliation, cleanup, and the access facade
- WHEN each runs through its dedicated internal method or the facade
- THEN each SHALL continue to create or remove bindings as before
- AND none SHALL depend on an anonymous service call or a general client-controlled bypass

### Requirement: SEC-RBAC-10 -- Error Response Opacity

For singleton resource endpoints (`GET /gateways/{id}`), the middleware SHALL return 404
when the caller has no binding that covers the requested resource. Returning 403 on a
singleton GET leaks resource existence.

For list endpoints, the middleware SHALL return 200 with an empty items array when the
caller has no matching resources. Collection `GET /gateways` SHALL be authorized for
any authenticated caller, including a user whose JWT carries only `hypershell-users`
and who has no `gateway:creator`, `platform:admin`, or per-gateway RoleBinding.
The list handler then returns the empty collection.
Denying that list with 403 is a product bug: the web console treats it as
"Couldn't load gateways".

#### Scenario: SEC-RBAC-10.01 -- Developer with no gateway bindings lists gateways

- GIVEN a production deployment
- AND user A is authenticated
- AND user A's JWT does not carry `gateway:creator` or `platform:admin`
- AND user A has no per-gateway RoleBinding
- WHEN user A calls `GET /api/hypershell/v1/gateways`
- THEN the response is 200
- AND `items` is an empty array

The low-level `role_bindings` resource SHALL follow the same rule for reads. A caller
SHALL see a RoleBinding only when one of these holds:

1. The binding belongs to the caller (`user_id` is the caller).
2. The binding is gateway-scoped, and the caller holds a binding on that gateway
   (`gateway:owner`, `gateway:admin`, or `gateway:viewer`). This is the same audience
   that may read the gateway's access list (GTW-ACC-03).
3. The caller holds `platform:admin`, which sees every binding.

`GET /api/hypershell/v1/role_bindings` SHALL return only the bindings the caller can
see, and an empty `items` array when there are none. `GET
/api/hypershell/v1/role_bindings/{id}` SHALL return 404 for a binding the caller cannot
see. Write rules for this resource are separate (SEC-RBAC-06, SEC-RBAC-07.07).

A caller-supplied list filter (`search`) SHALL NOT widen what the caller can see. The
server SHALL check the caller's `search` value on its own before combining it with the
visibility restriction, and SHALL reject a value that is not a complete, valid
expression by itself with 400. This covers every list that combines `search` with a
visibility restriction, including `GET /gateways`, `GET /role_bindings`, and
`GET /api/hypershell/ext/repositories` (`platform/data-model.spec.md`, PLAT-DATA-41).

#### Scenario: SEC-RBAC-10.02 -- Gateway member sees that gateway's bindings only

- GIVEN user A holds `gateway:viewer` on gw-1 and no binding on gw-2
- AND user B holds `gateway:owner` on gw-1 and on gw-2
- WHEN user A calls `GET /api/hypershell/v1/role_bindings`
- THEN the response is 200
- AND `items` contains every binding on gw-1, including user B's
- AND `items` contains no binding on gw-2
- AND `items` contains no global-scope binding of another user

#### Scenario: SEC-RBAC-10.03 -- Binding on another gateway is not disclosed

- GIVEN user A has no binding on gw-2
- AND binding rb-2 grants user B `gateway:owner` on gw-2
- WHEN user A calls `GET /api/hypershell/v1/role_bindings/rb-2`
- THEN the response is 404

#### Scenario: SEC-RBAC-10.04 -- Platform admin reads every binding

- GIVEN user A holds `platform:admin` and no gateway binding
- WHEN user A calls `GET /api/hypershell/v1/role_bindings`
- THEN `items` contains the bindings on every gateway

#### Scenario: SEC-RBAC-10.05 -- Search cannot escape the visibility restriction

- GIVEN user A can see gw-1 and cannot see gw-2
- WHEN user A calls `GET /api/hypershell/v1/gateways` with
  `search=name = 'gw-2') or (name = 'x'`
- THEN the response is 400
- AND gw-2 is not returned

For mutation endpoints where the caller lacks write permission, the middleware SHALL
return 403.

### Requirement: SEC-RBAC-11 -- Auth-Exempt Endpoints

The following endpoints SHALL require only authentication (valid JWT), not authorization:

| Endpoint | Reason |
|----------|--------|
| `GET /api/hypershell/v1/roles` | Discovery -- users need to see available roles |
| `GET /api/hypershell/v1/roles/{id}` | Discovery -- read a specific role's permissions |

Health, metrics, and version endpoints are already bypassed at the authentication
layer.

The CI token broker, `POST /api/hypershell/v1/ci/token`
(`platform/ci-trust-ext-api.spec.md`, PLAT-CITR-17), SHALL also be exempt from
authentication: its caller has no HyperShell token yet. The CI OIDC token in its
body is its credential, and the broker's own trust check (a matching `CITrust` or
PlatformServiceAccount federated credential) is its authorization. No other path SHALL
share this exemption:

- The exemption SHALL be an exact match on both the method `POST` and the path
  `/api/hypershell/v1/ci/token`, compared with the request path as received, before
  any path cleaning, and without its query string. A check that HyperShell owns in the
  API server SHALL make this match.
- The broker path SHALL NOT be listed in `--auth-bypass-paths` in any environment or
  deployment overlay, because the framework compares those paths by prefix
  (`platform/oidc-integration.spec.md`).
- Every other request SHALL go through normal authentication and authorization,
  including another method on the broker path and any path that only starts with the
  broker path.
- The exempt route SHALL still go through the framework audit capture (SEC-RBAC-12,
  `security/audit-capture.spec.md` SEC-AUD-01), so that a refused broker request
  (`400` or higher) is recorded as one `failure` event with the method, path, status,
  source address, and trace ID. The event SHALL NOT carry the request body, the query
  string, a header value, or the response, because each can carry a credential. The
  exempt route SHALL NOT go through the request logger, which can record the response
  token.

#### Scenario: SEC-RBAC-11.01 -- Only the exact broker route skips authentication

- GIVEN an API server with JWT validation enabled
- WHEN a caller with no bearer token sends `POST /api/hypershell/v1/ci/token`
- THEN the request SHALL reach the broker (PLAT-CITR-17)
- AND each of `POST /api/hypershell/v1/ci/token/x`, `POST /api/hypershell/v1/ci/tokens`, `POST /api/hypershell/v1/ci/token/../x`, and `GET /api/hypershell/v1/ci/token` with no bearer token SHALL NOT reach the broker, and SHALL get `401 Unauthorized` from the normal authentication

#### Scenario: SEC-RBAC-11.02 -- A refused broker request is audited without its token

- GIVEN an API server with audit capture enabled
- WHEN a caller sends `POST /api/hypershell/v1/ci/token` and the broker refuses it with `403 ci_token_rejected`
- THEN the audit capture SHALL record exactly one `failure` event with the method `POST`, the path `/api/hypershell/v1/ci/token`, the status `403`, and the source address
- AND the event SHALL NOT contain the CI token, whether the token was sent in the body, the query string, or a header

### Requirement: SEC-RBAC-12 -- Audit Logging

The request-level audit trail for platform administrator actions SHALL be produced by
the framework audit capture defined in `security/audit-capture.spec.md` (SEC-AUD-01,
adopting upstream TRex spec SEC-004), not by hand-written log lines. That mechanism
records one audit event for every mutating request, every denied request, and every
failed login on both the REST and the gRPC interfaces, so platform administrator view
and delete actions are captured on both interfaces.

Each captured event identifies:

- the action performed;
- the actor identity (for example a `platform:admin` user);
- the target resource (kind and ID);
- the outcome, the operation ID, and the trace ID.

Because capture is a framework concern that covers gRPC as well as REST, the hand-written
`platform:admin action` log lines in the gateways REST handler SHALL be removed
(see SEC-AUD-08); they left the gRPC delete path with no record.

The HyperShell-specific audit decisions (which sensitive read kinds are recorded, how the
real client address is resolved behind the router and the web console BFF, and how audit
lines are routed and retained) are defined in `security/audit-capture.spec.md`.

### Requirement: SEC-RBAC-13 -- Platform Role Bootstrap via Keycloak Realm Default Role

The API server SHALL NOT merge any role into a caller's bindings beyond what `SyncJWTRoles` reads
from the JWT (SEC-RBAC-01, SEC-RBAC-03). The JWT-synced platform-wide roles
(`gateway:creator`, `platform:admin`, `gateway:dedicated-route-creator`,
`ci-federation:grantor`) are populated exclusively from the caller's JWT
`realm_access.roles` claim, in every deployment, with no server-side opt-in or
opt-out.

An operator who wants every signed-in user to start with a role - for example
`gateway:creator` on a local Kind cluster - grants it through Keycloak's realm
default role (`default-roles-<realm>`), which Keycloak merges into every new user's
`realm_access.roles` claim on sign-in. This is a Keycloak-side configuration
decision, not an API server feature: it requires no code path, no startup warning,
and no per-environment flag. Because the realm default role is an ordinary Keycloak
role composite, an administrator can narrow or remove it from an individual user, or
remove it from the realm entirely, through Keycloak alone.

The realm default role applies to human users. An identity that Keycloak brokers from a
CI token SHALL NOT receive `gateway:creator` or any other platform-wide role from it
(SEC-RBAC-39, `platform/ci-trust-ext-api.spec.md` PLAT-CITR-20).

#### Scenario: SEC-RBAC-13.01 -- Realm default role grants an initial role to every new user

- GIVEN a Keycloak administrator adds `gateway:creator` to the realm's default role
  (`default-roles-hypershell`)
- WHEN a new user signs in for the first time
- THEN the user's JWT carries `gateway:creator` in `realm_access.roles`
- AND the middleware creates the corresponding RoleBinding
- AND the user can create gateways without a per-user Keycloak role assignment

#### Scenario: SEC-RBAC-13.02 -- Keycloak is the only source of platform roles

- GIVEN any deployment: Kind, OpenShift, a PR environment, or a fleet hub
- WHEN a user authenticates
- THEN the set of platform-wide roles granted SHALL be exactly the set present in the
  JWT's `realm_access.roles` claim
- AND no additional role SHALL be merged from API server configuration

#### Scenario: SEC-RBAC-13.03 -- Removing the role from the realm default role revokes it

- GIVEN a user's `gateway:creator` role came only from the realm default role
- WHEN the Keycloak admin removes `gateway:creator` from the realm default role
- THEN the user's next request carries a JWT without `gateway:creator`
- AND the middleware removes the corresponding RoleBinding
- AND the user can no longer create new gateways

### Requirement: SEC-RBAC-14 -- Enforcement Follows Authentication

The API server SHALL enforce authorization if and only if JWT authentication is
enabled. When authentication is on, every authenticated request SHALL be evaluated
against the caller's bindings, and no deployment SHALL be able to turn enforcement
off while authentication stays on. When authentication is off (local development,
`make run-no-auth`), there is no caller identity to evaluate, so authorization is
not enforced.

The API server SHALL derive the enforcement decision from the resolved
authentication configuration (after `API_ENV` overrides) in ONE place and expose
that single decision to the REST authorization middleware, the gRPC interceptor,
and every handler-level authorization check.

No database migration or CLI command is needed to bootstrap users -- built-in Role
records are seeded via migration; RoleBindings are created dynamically from JWT claims
on every authenticated request. The first privileged users are provisioned by assigning
`gateway:creator` or `platform:admin` in Keycloak.

#### Scenario: SEC-RBAC-14.01 -- Authentication on means enforced

- GIVEN a deployment that enables JWT authentication
- WHEN an authenticated caller requests an endpoint the caller's bindings do not authorize
- THEN the request is rejected

#### Scenario: SEC-RBAC-14.02 -- Authentication off means not enforced

- GIVEN a local deployment run with authentication off (`make run-no-auth`)
- WHEN a caller hits the API without a JWT
- THEN the request is not evaluated against bindings
- AND the API works with no roles granted

### Requirement: SEC-RBAC-15 -- Built-in Role Seed

A database migration SHALL seed the `platform:admin` role record with:

- `name: "platform:admin"`
- `display_name: "Platform Administrator"`
- `description: "Platform-wide view and delete access for all gateways"`
- `built_in: true`

A separate migration SHALL seed the `managed-cluster-registrar` role record with:

- `name: "managed-cluster-registrar"`
- `display_name: "Managed Cluster Registrar"`
- `description: "Allows a spoke control-plane service account to self-register via POST /managed_clusters/registration"`
- `built_in: true`

`managed-cluster-registrar` is seeded for role discoverability (`GET /roles`) only. It is
NOT added to `JWTSyncedRoles` and has no DB RoleBinding lifecycle; enforcement is
JWT-direct in `isAuthorized`.

A migration SHALL also seed the `gateway:dedicated-route-creator` role record with
`built_in: true` ("Gateway Dedicated Route Creator", display name and description
carrying the rate-limit rationale; see "Requirement: Gateway Dedicated Route
Creator Role", SEC-RBAC-20). Unlike `managed-cluster-registrar`, it IS JWT-synced:
its bindings are assigned via Keycloak and reconciled by `SyncJWTRoles` exactly like
`gateway:creator` and `platform:admin`.

A migration SHALL also seed the `ci-federation:admin` role record with
`built_in: true` ("CI Federation Administrator", a display name and description
naming its scope as `ci_providers` registration only; see "Requirement: CI
Federation Admin Role", SEC-RBAC-21). Unlike `gateway:dedicated-route-creator`, it
is NOT JWT-synced: it is NOT in `JWTSyncedRoles`, its bindings are granted through
the RoleBinding API by a `platform:admin` or `ci-federation:grantor` (SEC-RBAC-23),
and `SyncJWTRoles` SHALL never revoke them. The migration SHALL be additive and idempotent, mirroring the
`gateway:admin` seed: re-running it SHALL NOT error and SHALL NOT alter existing
bindings.

A migration SHALL also seed the `fleet:reader` role record with `built_in: true`
("Fleet Reader", a display name and description naming its scope as read-only
fleet-wide gateway visibility; see "Requirement: Fleet Reader Role",
SEC-RBAC-29). Like `gateway:dedicated-route-creator` and unlike
`ci-federation:admin`, it IS JWT-synced: it is in `JWTSyncedRoles`, its bindings
are assigned via Keycloak and reconciled by `SyncJWTRoles` exactly like
`gateway:creator` and `platform:admin`.

A migration SHALL also seed the `dashboard:viewer` role record with
`built_in: true` ("Dashboard Viewer", a description naming its scope as
read-only operational-dashboard access; see "Requirement: Dashboard Viewer
Role", SEC-RBAC-37). Like `fleet:reader` it IS JWT-synced.

These migrations SHALL run alongside the existing migrations that seed `gateway:creator`,
`gateway:owner`, and `gateway:viewer` roles.

RoleBindings from JWT claims are synced on every authenticated request, so the
bindings exist from each caller's first sign-in.

#### Operator Note: Production Deployment Requirements

The OpenShift overlay (`deploy/openshift/kustomization.yaml`) SHALL ship with JWT
authentication enabled, so authorization is enforced (SEC-RBAC-14).

Applying this to a cluster requires that Keycloak realm roles are configured first:

1. Define `gateway:creator`, `platform:admin`, and `managed-cluster-registrar` realm roles in Keycloak.
2. Assign `gateway:creator` to users and service accounts that need to create gateways
   (directly, or through the realm default role for a blanket grant; SEC-RBAC-13).
3. Assign `platform:admin` to operators who need global view/delete access.
4. Assign `managed-cluster-registrar` to every control-plane service account, including the control plane co-located with the hub (every control plane registers; see `platform/control-plane.spec.md`).
5. Ensure Keycloak emits these roles in the `realm_access.roles` claim.

No authenticated principal receives a role automatically from the API server. Every
permission flows exclusively from Keycloak. Callers without an appropriate role
receive 403 on mutation endpoints and 404 on singleton GETs.

### Requirement: SEC-RBAC-16 -- Managed Cluster Self-Registration RBAC

The `POST /api/hypershell/v1/managed_clusters/registration` endpoint SHALL require the
`managed-cluster-registrar` role in the caller's JWT `realm_access.roles` claim.

**Enforcement mechanism:** `managed-cluster-registrar` is a JWT-direct role -- it is
checked live from the JWT claim in `isAuthorized`, NOT via the `JWTSyncedRoles` sync
lifecycle and NOT via a DB-backed RoleBinding lookup. The `isAuthorized` function SHALL
have a dedicated case:

```
if resource == "managed_clusters" && resourceID == "registration" && method == POST:
    return hasJWTRole(jwtRoles, "managed-cluster-registrar")
```

This case takes precedence over the `hasGatewayCreator` fallback that would otherwise
allow any user to call the endpoint.

`managed-cluster-registrar` is NOT in `JWTSyncedRoles`. No DB RoleBinding is created for
it. The role is seeded as a built-in role record (for discoverability via `GET /roles`)
but has no DB binding lifecycle.

Assigning `managed-cluster-registrar` to a control-plane service account is a Keycloak
admin function performed out-of-band before that control plane is deployed; the
development realms ship it pre-assigned to the `hypershell-control-plane` client. Keycloak is the trusted
source of truth; the API server does not re-verify role assignment beyond reading the
JWT claim.

**Isolation guarantee:** In production (authentication on, so enforcement on --
SEC-RBAC-14), a spoke service account
holding only `managed-cluster-registrar` has no gateway permissions through the HTTP
API. No role is auto-assigned; the spoke's HTTP access is exactly what Keycloak
grants. This is the required production configuration. Once the
spoke registers, its JWT `sub` is a control-plane identity on the gRPC API: the gRPC
interceptor exempts it from role bindings, like an `RBAC_SERVICE_ACCOUNTS` entry (see
`platform/managed-cluster-registration.spec.md`, "Control-Plane Identity").

#### Scenario: SEC-RBAC-16.01 -- Spoke with role can self-register

- GIVEN a spoke service account with `managed-cluster-registrar` assigned in Keycloak
- WHEN it calls `POST /managed_clusters/registration`
- THEN the `isAuthorized` JWT-direct check passes
- AND the request proceeds to the handler
- AND a `ManagedCluster` record is created (or the existing one is returned)

#### Scenario: SEC-RBAC-16.02 -- Spoke without role is rejected

- GIVEN a spoke service account without `managed-cluster-registrar` in Keycloak
- WHEN it calls `POST /managed_clusters/registration`
- THEN the RBAC middleware returns 403 Forbidden
- AND no `ManagedCluster` record is created or modified

#### Scenario: SEC-RBAC-16.03 -- managed-cluster-registrar grants no gateway access

- GIVEN a production deployment with authentication on (so enforcement on)
- AND a spoke service account has only `managed-cluster-registrar` assigned in Keycloak
- WHEN it calls `GET /api/hypershell/v1/gateways`
- THEN the response is 200 with an empty items array
- AND the spoke cannot create, modify, or delete any gateway through the HTTP API

### Requirement: SEC-RBAC-17 -- Integration Test Coverage

Integration tests SHALL exercise RBAC enforcement with the new five-role model, including
`managed-cluster-registrar` grant and deny scenarios, and the JWT-direct enforcement path.
They SHALL also run the api-server as the GitOps hubs run it (JWT authentication on, so
RBAC enforcement on -- SEC-RBAC-14 -- with a one-entry allowlist) and show that an
ordinary user and a
foreign control plane are refused ManagedCluster writes and cross-tenant or cross-cluster
gRPC writes (`components/api-server/test/authz`).

### Requirement: SEC-RBAC-23 -- CI Federation Grantor Role

A narrow role `ci-federation:grantor` SHALL authorize creating and deleting a
global-scope `ci-federation:admin` RoleBinding (SEC-RBAC-21) -- and SHALL
authorize nothing else. It exists so the CI-federation seeder's `ci_providers`
authorization can be granted **declaratively from gitops** without handing out
`platform:admin`: a dedicated bootstrap identity holds `ci-federation:grantor` and
performs the one-time grant, separating "who may grant" from "who may act". The
grantor confers no `ci_providers` authority of its own, no gateway or platform
authority, and no ability to grant any role other than `ci-federation:admin`.

**Authorization.** At the RoleBinding create/delete path, a `ci-federation:admin`
binding SHALL be permitted when the caller holds `platform:admin` **or**
`ci-federation:grantor` (both global scope), and SHALL otherwise be rejected with
403. Holding `ci-federation:grantor` SHALL NOT authorize creating or deleting a
binding for any other role (for example `platform:admin`, `gateway:creator`, or a
gateway role); such attempts SHALL be denied.

**Assignment (Keycloak-owned, JWT-synced).** Unlike `ci-federation:admin`, the
grantor role SHALL be JWT-synced: it is assigned from a Keycloak realm role (so a
gitops Terraform module can grant it to the bootstrap identity), the RoleBinding
API SHALL reject a direct assignment with 403 and a gateway-scoped binding with
400 (it requires scope=global). The role record SHALL be seeded by an additive,
idempotent migration with `built_in: true`.

#### Scenario: SEC-RBAC-23.01 -- Grantor grants ci-federation:admin

- GIVEN a caller holding only `ci-federation:grantor`
- WHEN the caller creates a global-scope `ci-federation:admin` RoleBinding for the seeder
- THEN the create SHALL be authorized
- AND the caller MAY also delete that binding

#### Scenario: SEC-RBAC-23.02 -- Grantor is confined to ci-federation:admin

- GIVEN a caller holding only `ci-federation:grantor`
- WHEN the caller attempts to create a RoleBinding for any other role (for example `platform:admin` or a gateway role)
- THEN the request SHALL be denied
- AND the caller SHALL NOT thereby gain `ci_providers` authority (the grantor does not authorize the `ci_providers` ext kind itself)

#### Scenario: SEC-RBAC-23.03 -- Grantor assignment is Keycloak-owned

- GIVEN an attempt to create a `ci-federation:grantor` RoleBinding through the RoleBinding API
- WHEN the binding is global-scoped
- THEN the create SHALL be rejected with 403 (the role is assigned via Keycloak)
- AND a gateway-scoped binding SHALL be rejected with 400 (the role requires scope=global)
- AND a JWT carrying the realm role SHALL sync the global binding the grant path checks

---

### Requirement: SEC-RBAC-24 -- Framework Enforcement Point

Every rule in this spec SHALL be decided by one policy: HyperShell's RBAC
Authorizer (`pkg/rbac.Authorizer`), an implementation of the rh-trex-ai
`authz.Authorizer` interface (rh-trex-ai `specs/security/authorization.spec.md`,
SEC-002). Every HyperShell environment SHALL return it from its
`OverrideAuthorizer` hook. TRex then calls it after authentication on both
transports; plugins SHALL NOT attach authorization middleware or interceptors
of their own.

- **REST.** Every plugin route SHALL be declared with `APIRouter.Resource(kind)`
  on `/v1` and on the `ext` prefix. A route declared any other way is denied with
  403 by the framework. A deny is 403, a deny that hides existence (SEC-RBAC-10)
  is 404, and a failed lookup is 503.
- **gRPC.** Every `RegisterGRPCService` call SHALL declare every method of its
  service in its method table, with the `watch` action for the server-streaming
  `Watch*` methods. An undeclared method is denied with `PERMISSION_DENIED`.
  Streams are decided when they open, and the Watch Stream Caller Binding
  (managed-cluster-registration.spec.md, PLAT-CLUS-10) is checked again on the
  request message.
- **User provisioning.** The Authorizer SHALL provision the caller's User and
  sync its JWT roles (SEC-RBAC-03) in its `Enrich` step, which TRex runs once per
  request before the decision. On gRPC it SHALL do nothing when the call carries
  no verified token (JWT off).
- **Status codes outside a decision.** A TRex decision can only express allow,
  `PERMISSION_DENIED`/403, `NOT_FOUND`/404 and `UNAVAILABLE`/503. Where a gRPC
  rule returns another code (`INVALID_ARGUMENT` for a registered cluster that
  omits `cluster_id`, PLAT-CLUS-10; `INTERNAL` for an unexpected request type),
  the Authorizer SHALL hold that status in the call context and a HyperShell
  interceptor that runs right after authorization SHALL return it before the
  handler runs. The handler SHALL NOT be reached.

#### Scenario: SEC-RBAC-24.01 -- Plugin route is authorized by the framework

- GIVEN a plugin that declares its routes with `Resource("gateways")`
- AND a caller with no binding on gateway `g-1`
- WHEN the caller sends `GET /api/hypershell/v1/gateways/g-1`
- THEN TRex calls the RBAC Authorizer and the response is 404

#### Scenario: SEC-RBAC-24.02 -- Undeclared gRPC method is denied

- GIVEN a gRPC service whose method table omits one of its methods
- WHEN any caller invokes that method
- THEN the call fails with `PERMISSION_DENIED` and the handler is not reached

#### Scenario: SEC-RBAC-24.03 -- Missing cluster_id keeps its status code

- GIVEN a control plane registered as cluster `X`
- WHEN it calls `ListGateways` without `cluster_id`
- THEN the call fails with `INVALID_ARGUMENT` and the handler is not reached

### Requirement: SEC-RBAC-26 -- Imported CITrust Tenancy via Repository Ownership

A `CITrust` authored over HTTP is authorized by the per-gateway tenancy check
(SEC-RBAC-22): the human caller must manage the referenced gateway. A `CITrust`
authored on the declarative `.hypershell` import path has no human caller - it is
written by the control-plane import identity (SEC-RBAC-09, PLAT-CITR-10). On that path
the system SHALL enforce an equivalent tenancy gate from `Repository` ownership rather
than a human role binding: an import-marked `CITrust` create, update, or delete SHALL be
authorized ONLY when the `Gateway` the `CITrust` references (resolved by name within the
same import) is itself owned by the SAME reconciled `Repository` (same `repository_id`
ownership mark). This is the "applies as the repository owner" semantics: a `Repository`
may enable keyless CI only on a gateway it declares and owns, and never on a gateway
owned by another `Repository`, by a human, or created directly over REST.

Because the import identity is thereby owner-equivalent on its own `Repository`-owned
gateway, the imported `CITrust`'s `role` (for example `openshell-user`) SHALL be accepted
on that gateway without a separate human rights comparison; the "role SHALL NOT exceed
the caller's rights" bound of SEC-RBAC-22 is satisfied because the owner of the gateway
is the author. An import-marked `CITrust` whose referenced `Gateway` is NOT owned by the
reconciled `Repository` SHALL be refused, exactly as a cross-tenant human write is
refused under SEC-RBAC-22. This gate does NOT relax the HTTP tenancy check for any human
caller; it only defines the non-human import counterpart.

#### Scenario: SEC-RBAC-26.01 -- Import authors a CITrust on its own Repository-owned gateway

- GIVEN `Repository` R1 whose `.hypershell` declares a `Gateway` owned by R1 and a `CITrust` referencing that gateway by name with `role: openshell-user`
- WHEN the import reconciler writes the `CITrust` as the control-plane import identity
- THEN the write SHALL be authorized and the `CITrust` SHALL be owned by R1
- AND the `role` SHALL be accepted because R1 owns the referenced gateway

#### Scenario: SEC-RBAC-26.02 -- Import cannot author a CITrust on a gateway it does not own

- GIVEN `Repository` R1's import declares a `CITrust` referencing a `Gateway` owned by `Repository` R2 (or owned by a human, or created directly over REST)
- WHEN the import reconciler attempts to write that `CITrust`
- THEN the write SHALL be refused

#### Scenario: SEC-RBAC-26.03 -- Human HTTP tenancy is unchanged

- GIVEN a human caller with no management rights on gateway gw-1
- WHEN the caller creates a `CITrust` referencing gw-1 over HTTP
- THEN the request SHALL be rejected with 403 under SEC-RBAC-22, unaffected by the import path

### Requirement: SEC-RBAC-27 -- Control-Plane Status Write-Back on Platform-Authored CI Kinds

A registered control-plane identity realizes `CIProvider` and `CITrust` into Keycloak
and records the observed result back onto their `status`: the adopted or created IdP
alias on `CIProvider.status.idp_alias` (PLAT-DATA-24,
[`../platform/ci-trust-ext-api.spec.md`](../platform/ci-trust-ext-api.spec.md)
PLAT-CITR-01), and the exchange endpoint, derived workspace, and workflow hint on
`CITrust.status` (PLAT-CITR-06). Neither kind's spec is authored by the control plane -
`CIProvider` spec is authored by a `ci-federation:admin` over HTTP (SEC-RBAC-21) and
`CITrust` spec by a gateway owner/admin over HTTP (SEC-RBAC-22) or on the declarative
import path (SEC-RBAC-26) - but the control plane MUST be able to persist their reconcile
status, or CI federation never realizes (a `CITrust` that adopts a provider fails when
`CIProvider.status.idp_alias` can never be written).

The system SHALL therefore authorize a **status-only** gRPC `UpdateCIProvider` and
`UpdateCITrust` for the registered control-plane identity, parallel to the control
plane's non-import status write-backs on `Gateway` and `AgentRuntime` (SEC-RBAC-09,
"A `Gateway` or `AgentRuntime` write that carries NO import metadata stays on its existing
non-import path"). This authority is field-scoped, like the Gateway Field Write Policy
(SEC-RBAC-18): the write SHALL be authorized ONLY when it changes observed `status`
fields and leaves every spec field unchanged. A control-plane write that would change a
`CIProvider` spec field (`forge`, `issuer`, `jwks_url`, `audience`, `idp_alias`) or a
`CITrust` spec field (`ci_provider_id`, `gateway_id`, `subject`, `role`) SHALL be denied,
because the control plane never authors CI spec.

Scoping follows the control-plane identity model (SEC-RBAC-09, fleet-wide reads,
own-cluster writes, status write-backs):

- `CIProvider` is platform-wide and carries no gateway or cluster, so any registered
  control-plane identity MAY write back its status. This write-back is NOT create and NOT
  delete; `CreateCIProvider` and `DeleteCIProvider` remain denied for every caller
  (SEC-RBAC-09).
- `CITrust` is gateway-scoped. Its status write-back SHALL be authorized ONLY when the
  referenced `Gateway` belongs to the writing control plane's cluster, mirroring the
  own-cluster bound on `Gateway` and `AgentRuntime` writes and the per-trust foreign-cluster
  skip of CTRL-CORE-20. A status write-back for a `CITrust` whose referenced `Gateway` is on
  another cluster SHALL be denied.

The status-only write-back does NOT require import metadata or `Repository` ownership: it
is a distinct path from the SEC-RBAC-26 import write, which authors `CITrust` spec. A user
caller SHALL NEVER reach this path; a user `UpdateCIProvider` or `UpdateCITrust` remains
denied by SEC-RBAC-09 regardless of which fields it changes.

The control plane also completes `CITrust` deletion
([`../platform/ci-trust-ext-api.spec.md`](../platform/ci-trust-ext-api.spec.md),
PLAT-CITR-29). The system SHALL authorize these calls for the registered control-plane
identity, and SHALL refuse them with `PermissionDenied` for every user caller, including
a `platform:admin`:

- `GetCITrust` with `include_deleted` set, for any `CITrust` id. Like the other
  control-plane reads it is fleet-wide, because the orphan sweep (PLAT-CITR-30)
  classifies an artifact before it knows the trust's cluster.
- `ListPendingCITrustRevocations`, which SHALL return only the revocation-pending
  tombstones whose revocation cluster is the calling control plane's cluster.
- `FinalizeCITrustDeletion`, which SHALL be authorized only for a `CITrust` of the
  calling control plane's cluster: a tombstone whose revocation cluster is that cluster,
  or a live `CITrust` whose referenced `Gateway` belongs to it. A call for a `CITrust`
  of another cluster SHALL be refused with `PermissionDenied`, resolved with a lookup
  that includes tombstones. A call for an unknown id is authorized and returns
  `NOT_FOUND` (PLAT-CITR-29).

The delete event of `WatchCITrusts` carries the tombstone only for the registered
control-plane identity; every other caller, a `platform:admin` included, receives the
delete event without a payload (PLAT-CITR-29, "Delete event").

#### Scenario: SEC-RBAC-27.01 -- Control plane writes back CIProvider status

- GIVEN a registered control-plane identity that has adopted the `github-actions` IdP for a `CIProvider`
- WHEN it calls `UpdateCIProvider` changing only `status.idp_alias` and leaving every spec field unchanged
- THEN the write SHALL be authorized and the status SHALL persist

#### Scenario: SEC-RBAC-27.02 -- Control plane status write-back cannot change CIProvider spec

- GIVEN a registered control-plane identity
- WHEN it calls `UpdateCIProvider` that changes a spec field such as `issuer`, `audience`, or `idp_alias`
- THEN the request SHALL return PermissionDenied

#### Scenario: SEC-RBAC-27.03 -- Control plane writes back CITrust status on an own-cluster gateway

- GIVEN a registered control-plane identity whose cluster owns the `Gateway` a `CITrust` references
- WHEN it calls `UpdateCITrust` changing only `status.exchange_endpoint`, `status.workspace`, and `status.workflow_hint`
- THEN the write SHALL be authorized and the status SHALL persist

#### Scenario: SEC-RBAC-27.04 -- CITrust status write-back is denied for a foreign-cluster gateway

- GIVEN a registered control-plane identity whose cluster does NOT own the `Gateway` a `CITrust` references
- WHEN it calls `UpdateCITrust` for that `CITrust`
- THEN the request SHALL return PermissionDenied

#### Scenario: SEC-RBAC-27.05 -- User caller cannot use the status write-back path

- GIVEN a caller that is not a control-plane identity
- WHEN it calls `UpdateCIProvider` or `UpdateCITrust` over gRPC, even changing only status fields
- THEN the request SHALL return PermissionDenied (SEC-RBAC-09)

#### Scenario: SEC-RBAC-27.06 -- Control plane finalizes an own-cluster CITrust deletion

- GIVEN a registered control-plane identity of cluster c-1, and a revocation-pending `CITrust` tombstone whose revocation cluster is c-1
- WHEN it calls `FinalizeCITrustDeletion` for that tombstone
- THEN the call SHALL be authorized and the tombstone SHALL be finalized

#### Scenario: SEC-RBAC-27.07 -- CITrust finalization and pending list are scoped to the own cluster

- GIVEN a registered control-plane identity of cluster c-2, and a revocation-pending `CITrust` tombstone whose revocation cluster is c-1
- WHEN it calls `FinalizeCITrustDeletion` for that tombstone
- THEN the request SHALL return PermissionDenied and the tombstone SHALL stay pending
- AND its `ListPendingCITrustRevocations` call SHALL NOT return that tombstone

#### Scenario: SEC-RBAC-27.08 -- A user caller cannot use the CITrust deletion calls

- GIVEN a caller that is not a control-plane identity, including a `platform:admin`
- WHEN it calls `GetCITrust` with `include_deleted`, `ListPendingCITrustRevocations`, or `FinalizeCITrustDeletion` over gRPC
- THEN the request SHALL return PermissionDenied
- AND a `CITrust` delete event on its `WatchCITrusts` stream SHALL carry no tombstone

### Requirement: SEC-RBAC-29 -- Fleet Reader Role

The `fleet:reader` role SHALL grant read-only, fleet-wide visibility of gateways,
of the ManagedCluster inventory, and of two gateway list reads (access grants and
OpenShellGatewayServiceAccount metadata), and nothing else. A caller holding
`fleet:reader` SHALL be able to:

- List all gateways across the platform (`GET /api/hypershell/v1/gateways`
  returns all gateways, the same unfiltered read surface `platform:admin` has
  under SEC-RBAC-07, and unlike the owner-filtered list a role-less caller
  receives under SEC-RBAC-10)
- View any specific gateway (`GET /api/hypershell/v1/gateways/{id}` succeeds for
  any ID)
- List and view ManagedClusters (`GET /api/hypershell/v1/managed_clusters` and
  `GET /api/hypershell/v1/managed_clusters/{id}`), so the outside prober can
  attribute each gateway to its managed cluster (`platform/outside-prober.spec.md`
  OBS-PRB-02). This is the same ManagedCluster read surface `dashboard:viewer`
  has (SEC-RBAC-37).
- List any gateway's access grants
  (`GET /api/hypershell/v1/gateways/{gateway_id}/access`,
  `platform/gateway-access-management.spec.md` GTW-ACC-03), so the outside
  prober's `gateway_access` journey can exercise that read path
  (`platform/outside-prober.spec.md` OBS-PRB-13). This is the same access-list
  read `dashboard:viewer` has (SEC-RBAC-37). The access list SHALL report no
  management capability for this caller: `can_manage_access` and
  `can_manage_owners` SHALL be `false` unless a per-gateway binding grants them.
- List the OpenShellGatewayServiceAccounts of any gateway
  (`GET /api/hypershell/v1/gateways/{gateway_id}/service_accounts`,
  `platform/openshell-gateway-service-accounts.spec.md`), so the prober's
  `gateway_service_accounts` journey can exercise that read path (OBS-PRB-13).
  The list SHALL contain every OpenShellGatewayServiceAccount on the gateway and
  only the metadata every list item carries; no list item carries a client
  secret or an access token (OSG-SACC-01). Its `capabilities` SHALL report
  `can_create` `false`, an empty `allowed_roles`, and `can_manage_all` `false`
  unless a per-gateway binding grants more.

These two gateway sub-resource reads are the collection `GET` only. They SHALL
NOT extend to any other method or path under
`/api/hypershell/v1/gateways/{gateway_id}/access` or
`/api/hypershell/v1/gateways/{gateway_id}/service_accounts`.

Because the caller can read the gateway, an access-management request under
`/api/hypershell/v1/gateways/{gateway_id}/access` (a grant, role change, revoke,
directory search, or PlatformServiceAccount lookup) from a caller holding
`fleet:reader` without a management binding on the gateway SHALL return `403`, not
`404` (`platform/gateway-access-management.spec.md` GTW-ACC-08). A request for any
other OpenShellGatewayServiceAccount operation from a caller with no binding on the
gateway SHALL return `404`, as for any caller without a gateway binding
(`platform/openshell-gateway-service-accounts.spec.md`). The access list SHALL
report `can_view_service_account` `false` on every PlatformServiceAccount row for
this caller unless it owns the account (GTW-ACC-03).

A caller holding only `fleet:reader` SHALL NOT be able to:

- Create, modify (PATCH/PUT), or delete any gateway
- Manage any gateway's access through the access facade, or create or delete
  `RoleBinding` records
- Search the access directory
  (`GET /api/hypershell/v1/gateways/{gateway_id}/access/directory`, GTW-ACC-09)
  or look up a PlatformServiceAccount by client ID
  (`GET /api/hypershell/v1/gateways/{gateway_id}/access/service_account`,
  GTW-ACC-16)
- Create, read one, change the role of, revoke, or delete an
  OpenShellGatewayServiceAccount
- Read any service-account client secret or access token. The role SHALL NOT
  authorize creating an OpenShellGatewayServiceAccount, the only operation that
  returns its client secret (OSG-SACC-01), or regenerating the secret of a
  PlatformServiceAccount (`platform/platform-service-accounts.spec.md`
  PLAT-PSA-04)
- Create, modify, or delete ManagedClusters
- Obtain `openshell` CLI gateway login (the role maps to no OpenShell client
  role; see "OpenShell Role Bridge")
- Read sandbox Events through
  `GET /api/hypershell/v1/gateways/{gateway_id}/sandbox_events` without a
  per-gateway binding; the response SHALL be `404` (OSG-SEVT-05)

`fleet:reader` is global, assigned via Keycloak, and synced to the database
identically to `gateway:creator` and `platform:admin` (SEC-RBAC-01, SEC-RBAC-15).
It is orthogonal to the other roles; a principal MAY hold `fleet:reader` together
with any other role. The role exists so a read-only fleet consumer - the outside
availability prober's workload identity (`platform/outside-prober.spec.md`
OBS-PRB-06) foremost - can enumerate gateways, read their `route_address`, and
run its read-only journey probes (OBS-PRB-13) without `platform:admin`, which
additionally confers delete and access-management authority such a consumer does
not need.

This role authorizes only the REST read surface above. It SHALL NOT, by itself,
authorize the gRPC `ListGateways` or `WatchGateways` streams, which remain
`platform:admin`-only (SEC-RBAC-09).

#### Scenario: SEC-RBAC-29.01 -- Fleet reader lists all gateways

- GIVEN user A has `fleet:reader` (from Keycloak) and no other role
- AND there are 50 gateways in the platform owned by various users
- WHEN user A calls `GET /api/hypershell/v1/gateways`
- THEN the response SHALL include all 50 gateways

#### Scenario: SEC-RBAC-29.02 -- Fleet reader reads a specific gateway it does not own

- GIVEN user A has only `fleet:reader`
- AND gateway G is owned by another user
- WHEN user A calls `GET /api/hypershell/v1/gateways/{G}`
- THEN the request SHALL succeed and return gateway G

#### Scenario: SEC-RBAC-29.03 -- Fleet reader cannot delete a gateway

- GIVEN user A has only `fleet:reader`
- WHEN user A calls `DELETE /api/hypershell/v1/gateways/{id}` for any gateway
- THEN the request SHALL be rejected as unauthorized

#### Scenario: SEC-RBAC-29.04 -- Fleet reader cannot manage gateway access

- GIVEN user A has only `fleet:reader`
- WHEN user A attempts to grant, change, or revoke any role on any gateway
  through the access facade
- THEN the request SHALL be rejected as unauthorized

#### Scenario: SEC-RBAC-29.05 -- Fleet reader gets no gateway login

- GIVEN user A has only `fleet:reader`
- WHEN the control plane reconciles OpenShell client roles for user A
- THEN user A SHALL receive no `openshell-admin` or `openshell-user` client role
  from the `fleet:reader` role

#### Scenario: SEC-RBAC-29.06 -- Fleet reader reads but cannot change ManagedClusters

- GIVEN user A has only `fleet:reader`
- WHEN user A calls `GET /api/hypershell/v1/managed_clusters`
- THEN the response SHALL list the registered ManagedClusters
- AND a `POST`, `PATCH`, `PUT`, or `DELETE` on ManagedClusters by user A SHALL be
  rejected as unauthorized

#### Scenario: SEC-RBAC-29.07 -- Fleet reader lists any gateway's access grants without management capability

- GIVEN user A has only `fleet:reader`
- AND gateway G is owned by another user and has three access grants
- WHEN user A calls `GET /api/hypershell/v1/gateways/{G}/access`
- THEN the response SHALL be `200` with the three grants
- AND `can_manage_access` and `can_manage_owners` SHALL be `false`

#### Scenario: SEC-RBAC-29.08 -- Fleet reader lists any gateway's service-account metadata without secrets

- GIVEN user A has only `fleet:reader`
- AND gateway G, owned by another user, has two OpenShellGatewayServiceAccounts
  created by different users
- WHEN user A calls `GET /api/hypershell/v1/gateways/{G}/service_accounts`
- THEN the response SHALL be `200` with both OpenShellGatewayServiceAccounts
- AND no item SHALL contain a client secret or an access token
- AND `capabilities` SHALL report `can_create` `false`, an empty
  `allowed_roles`, and `can_manage_all` `false`

#### Scenario: SEC-RBAC-29.09 -- Fleet reader gets no other operation on the access and service-account sub-resources

- GIVEN user A has only `fleet:reader`
- WHEN user A sends any of these requests for any gateway G:
  `POST`, `PATCH`, or `DELETE` under `/api/hypershell/v1/gateways/{G}/access`;
  `GET /api/hypershell/v1/gateways/{G}/access/directory`;
  `GET /api/hypershell/v1/gateways/{G}/access/service_account`;
  `POST /api/hypershell/v1/gateways/{G}/service_accounts`;
  `GET` or `DELETE /api/hypershell/v1/gateways/{G}/service_accounts/{id}`; or
  `POST /api/hypershell/v1/gateways/{G}/service_accounts/{id}/revoke` or
  `.../role`
- THEN the API server SHALL reject each request as unauthorized
- AND it SHALL NOT return a client secret or an access token

#### Scenario: SEC-RBAC-29.10 -- Fleet reader cannot regenerate a PlatformServiceAccount secret

- GIVEN user A has only `fleet:reader` and owns no PlatformServiceAccount
- WHEN user A calls
  `POST /api/hypershell/v1/platform_service_accounts/{id}/regenerate_secret` for
  any account
- THEN the request SHALL be rejected
- AND no client secret SHALL be returned

#### Scenario: SEC-RBAC-29.11 -- Fleet reader access-management attempts return 403

Source: GTW-ACC-08 ("Unauthorized management attempts SHALL return `403`; callers
with no access to the gateway SHALL receive `404`"), a resolved gap from the spec
review of issue #1469. A `fleet:reader` can read every gateway, so the response is
not `404`.

- GIVEN user A has only `fleet:reader` and no binding on gateway G
- WHEN user A sends a `POST`, `PATCH`, or `DELETE` under
  `/api/hypershell/v1/gateways/{G}/access`, or calls
  `GET /api/hypershell/v1/gateways/{G}/access/directory` or
  `GET /api/hypershell/v1/gateways/{G}/access/service_account`
- THEN each response SHALL be `403`

#### Scenario: SEC-RBAC-29.12 -- Fleet reader sees no PlatformServiceAccount link in the access list

Source: the `can_view_service_account` field definition in GTW-ACC-03, a resolved
gap from the spec review of issue #1469.

- GIVEN user A has only `fleet:reader` and owns no PlatformServiceAccount
- AND a PlatformServiceAccount holds a role on gateway G
- WHEN user A calls `GET /api/hypershell/v1/gateways/{G}/access`
- THEN that account's row SHALL have `can_view_service_account` `false`

### Requirement: SEC-RBAC-30 -- Platform Policy Admin Role

A platform-wide role `platform-policy:admin` SHALL authorize the
`platform_gateway_policies` extension kind (`PlatformGatewayPolicy`, PLAT-DATA-28:
create, read, update, delete, and change enforcement mode), the
`platform_policy_settings` global enforcement toggle (PLAT-DATA-29), and the policy
administration surface of the console (WEB-PADM-01), and SHALL authorize nothing
else. The role exists so an IT or security group can own policy administration with a
least-privilege credential instead of `platform:admin`.

**Authorization.** At the ext middleware gate and on the toggle endpoint, every
`platform_gateway_policies` write (create, update, delete, mode change) and every
`platform_policy_settings` write SHALL require `platform-policy:admin` or
`platform:admin`. A caller holding neither SHALL be denied: a collection write
without the role SHALL be rejected with 403, and a request to a specific
`platform_gateway_policies/{id}` MAY be masked as 404 per the not-found-masking
convention (SEC-RBAC-10). `gateway:creator`, `gateway:owner`, `gateway:admin`, and
`gateway:viewer` SHALL NOT author, edit, or change the mode of any policy; the
generic ext creator gate does not apply to this kind (SEC-RBAC-19).

**Assignment (API-assignable, platform-admin-granted).** Like `ci-federation:admin`
(SEC-RBAC-21), this role SHALL NOT be Keycloak-owned or JWT-synced: the policy
authorization decision is HyperShell's, not a delegated Keycloak realm role. The role
SHALL be assignable through the RoleBinding API as a global-scope binding; only a
caller holding `platform:admin` SHALL grant or revoke it, and a caller without it
SHALL be rejected with 403. A gateway-scoped binding SHALL be rejected with 400 (the
role requires scope=global). A JWT carrying a realm role of the same name SHALL NOT
produce a binding, and an API-created binding SHALL survive the recipient's next
sign-in. The role record SHALL be seeded by an additive, idempotent migration with
`built_in: true`, mirroring the `ci-federation:admin` and `fleet:reader` seeds
(SEC-RBAC-15); the seed SHALL be re-runnable without error and SHALL NOT alter
existing bindings.

**Grants nothing else.** Holding `platform-policy:admin` SHALL grant no gateway
creation, no per-gateway access, no OpenShell mapping, no ManagedCluster authority,
no gateway login, and no other ext-kind authority. `platform:admin` remains
owner-equivalent and also qualifies.

**Gateway names in policy reads.** A policy read that shows per-gateway data - the
policy gateways sub-collection (PLAT-PGP-23), the per-policy findings (PLAT-PGP-21),
and the enforcement impact summary (PLAT-PGP-24) - SHALL include a gateway's id for
every row, and SHALL include the gateway's name only when the caller may read that
gateway under the gateway read rules (`platform:admin`, `fleet:reader`, or a
binding on that gateway). For any other gateway the server SHALL omit the name,
SHALL still return the row, and SHALL NOT let a search or a sort on the name reveal
it (STD-API-02). These reads SHALL NOT widen gateway read authority.

#### Scenario: SEC-RBAC-30.01 -- Policy Admin Manages Policies and the Toggle

- GIVEN a caller holding only `platform-policy:admin`
- WHEN the caller creates, updates, reads, or deletes a `PlatformGatewayPolicy`, changes a policy's enforcement mode, or moves the global toggle
- THEN each request SHALL be authorized

#### Scenario: SEC-RBAC-30.02 -- Gateway Roles Cannot Author Policies

- GIVEN a caller holding only `gateway:owner` on a targeted gateway (and no `platform-policy:admin` or `platform:admin`)
- WHEN the caller attempts to create, update, delete, or change the mode of a policy, or to move the global toggle
- THEN every such request SHALL be rejected with 403
- AND a request to a specific `platform_gateway_policies/{id}` MAY be masked as 404

#### Scenario: SEC-RBAC-30.03 -- Assignment Is API-Driven and Platform-Admin-Gated

- GIVEN an attempt to create a `platform-policy:admin` RoleBinding through the RoleBinding API
- WHEN the binding is global-scoped AND the caller holds `platform:admin`
- THEN the create SHALL succeed
- AND WHEN the caller holds no `platform:admin` THEN the create SHALL be rejected with 403
- AND a gateway-scoped binding SHALL be rejected with 400 (the role requires scope=global)
- AND the role SHALL NOT be JWT-synced: a JWT carrying the realm role SHALL NOT create a binding, and an API-created binding SHALL survive the recipient's next sign-in

#### Scenario: SEC-RBAC-30.04 -- The Role Grants Nothing Else

- GIVEN a caller holding only `platform-policy:admin`
- WHEN the caller attempts to create a `Gateway`, read another gateway's records, or write any other ext kind
- THEN every such request SHALL be denied (the role authorizes only policies and the toggle)

#### Scenario: SEC-RBAC-30.05 -- Policy Reads Name Only Readable Gateways

- GIVEN a caller holding `platform-policy:admin` and a `gateway:viewer` binding on gateway G, and no binding on gateway H
- WHEN the caller lists the gateways sub-collection of a policy that targets G and H
- THEN G's row SHALL carry G's name, and H's row SHALL carry H's id without a name
- AND the request SHALL succeed, and a search for H's name SHALL return no row

---

### Requirement: SEC-RBAC-31 -- Effective-Policies and Findings Authorization

The read surface `GET /gateways/{id}/effective_policies` (PLAT-PGP-19) and the
gateway's policy audit findings (PLAT-DATA-30) SHALL be authorized so that a gateway
user sees the rules and findings that apply to their own gateway without revealing
any other gateway. A `gateway:owner`, `gateway:admin`, or `gateway:viewer` of the
gateway, as well as `platform-policy:admin`, `fleet:reader`, and `platform:admin`,
SHALL read the applicable policies, fleet defaults, global mode, and that gateway's
findings. Policy **targets and exclusions** SHALL be returned only to
`platform-policy:admin`, `fleet:reader`, and `platform:admin`, and SHALL be omitted
for gateway users, so the endpoint never discloses which other gateways a policy
covers. A caller with no binding on the gateway SHALL be masked as 404 per
SEC-RBAC-10. A gateway user SHALL read only their own gateway's findings, including
other subjects' operations on that gateway, and SHALL NOT read another gateway's
findings.

#### Scenario: SEC-RBAC-31.01 -- Gateway Viewer Reads Rules but Not Targets

- GIVEN a `gateway:viewer` of gateway G
- WHEN the viewer reads `GET /gateways/G/effective_policies`
- THEN the response SHALL list the applicable policies, defaults, mode, and G's findings
- AND it SHALL omit the policies' target and exclude sets

#### Scenario: SEC-RBAC-31.02 -- Policy Admin Sees Targets

- GIVEN a `platform-policy:admin` or `fleet:reader`
- WHEN they read a gateway's effective policies
- THEN the response SHALL include each policy's target and exclude sets

#### Scenario: SEC-RBAC-31.03 -- No Cross-Gateway Finding Disclosure

- GIVEN a `gateway:viewer` of gateway G with no binding on gateway H
- WHEN the viewer reads findings
- THEN they SHALL read G's findings only
- AND a read scoped to H SHALL be masked as 404

---

### Requirement: SEC-RBAC-32 -- Policy Interceptor Event Authorization

The policy interceptor sidecar SHALL report audit events and its applied bundle
revision to the in-cluster control-plane endpoint `ReportPolicyEvents`
(CTRL-CORE-22, PLAT-PGP-15) and SHALL hold no HyperShell platform credential. It
SHALL authenticate with a projected, audience-bound, short-lived service-account
token. The control plane SHALL verify the token with `TokenReview`, SHALL reject an
event whose token namespace does not belong to the reporting gateway, and SHALL then
forward the events to the api-server under the control plane's own registered
identity, which the api-server authorizes as a status-only write on the policy
audit surface (mirroring the control-plane status write-back of SEC-RBAC-27). A user
or gateway caller SHALL never reach `ReportPolicyEvents`, and a sidecar SHALL NOT be
able to write a finding attributed to a gateway in another namespace.

#### Scenario: SEC-RBAC-32.01 -- Namespace-Bound Sidecar Token

- GIVEN a sidecar in the namespace of gateway G presenting its projected service-account token
- WHEN it calls `ReportPolicyEvents` for gateway G
- THEN the control plane SHALL verify the token with `TokenReview` and accept the events
- AND an event whose token namespace does not belong to the reporting gateway SHALL be rejected

#### Scenario: SEC-RBAC-32.02 -- Users Cannot Report Events

- GIVEN a user or gateway caller
- WHEN it attempts to call `ReportPolicyEvents`
- THEN the request SHALL be denied

---
### Requirement: SEC-RBAC-33 -- ManagedCluster Selector Gate

The cluster-targeting gate on the `managed-cluster/<name>` identity placement
selector (the deterministic single-cluster targeting token defined canonically in
[`platform/data-model.spec.md`](../platform/data-model.spec.md), "Requirement:
Admin ManagedCluster Identity Selector", PLAT-DATA-31) SHALL be enforced by the
authorization layer. It gates the USE of the token, not merely the visibility of a
value: a caller without `gateway:cluster-targeting` (SEC-RBAC-34; `platform:admin`
includes it) SHALL NOT place a Gateway on, or probe availability for, a cluster
named through this token.

**Body-dependent, at the create boundaries and the availability probe.** Like the
`dedicated_route` entitlement (SEC-RBAC-20), the selector arrives in the request
body, which the path authorization middleware never sees. The gate SHALL therefore
be enforced in the REST gateway Create handler, the gRPC `CreateGateway` handler,
AND the placement-availability probe handler
(`POST /api/hypershell/v1/gateways/placement-availability`). A request whose
`placement` required or excluded selector (or whose probed selector) references a
`managed-cluster/<name>` token SHALL be authorized only for a caller holding
`gateway:cluster-targeting` or `platform:admin`; any other caller SHALL be rejected with 403
(`PermissionDenied` over gRPC) naming the restriction, BEFORE the name is
resolved. A request that references no `managed-cluster/` token SHALL be
unaffected by this gate.

**Fail closed.** The handler SHALL resolve the caller's role bindings through the
role-binding service lookup and fail closed: a missing caller identity or bindings
lacking both `gateway:cluster-targeting` and `platform:admin` SHALL reject the request. A binding-lookup failure SHALL
surface as a server error rather than an authorization denial, so a transient
database problem does not tell the caller to request a role it may already hold.
The check SHALL be a no-op exactly when authentication is off (SEC-RBAC-14),
because there is then no caller identity whose bindings could be looked up. A
privileged control-plane write bypasses the check; a declarative-import create
that carries a `managed-cluster/` token SHALL be denied (SEC-RBAC-34.04).

#### Scenario: SEC-RBAC-33.01 -- Cluster-targeting holders may target a cluster by name

- GIVEN a caller holding `gateway:cluster-targeting` (with `gateway:creator`) or `platform:admin`
- WHEN the caller creates a Gateway whose `placement.selector` references `managed-cluster/<name>` (REST or gRPC)
- THEN the authorization layer SHALL permit the create and the handler SHALL resolve the name (PLAT-DATA-31)

#### Scenario: SEC-RBAC-33.02 -- Non-admin and anonymous use is denied before resolution

- GIVEN a caller holding only `gateway:creator`, or an anonymous caller with authentication on
- WHEN the caller creates a Gateway, or probes placement availability, with a selector referencing `managed-cluster/<name>`
- THEN the request SHALL be rejected with 403 (`PermissionDenied` over gRPC) before the name is resolved
- AND no Gateway SHALL be created

#### Scenario: SEC-RBAC-33.03 -- The availability probe is gated like create

- GIVEN a caller without `gateway:cluster-targeting` or `platform:admin`
- WHEN the caller calls `POST /api/hypershell/v1/gateways/placement-availability` with a selector referencing `managed-cluster/<name>`
- THEN the probe SHALL be rejected with 403, under the same gate as the create boundaries

### Requirement: SEC-RBAC-34 -- Gateway Cluster Targeting Role

A platform-wide role `gateway:cluster-targeting` SHALL gate every way a caller
chooses a Gateway's cluster instead of letting capability placement pick one:

1. pinning by `cluster_id` (this requirement);
2. the `managed-cluster/<name>` identity selector (SEC-RBAC-33);
3. requiring a `purpose/` label in a placement selector (SEC-RBAC-35).

Each of these skips or narrows the capability placement every `gateway:creator`
gets. A pin skips capability checks entirely, so it reaches any registered
cluster, including a hub whose controller advertises no capabilities to keep
ordinary placement off it.

**`platform:admin` includes it.** A caller holding `platform:admin` SHALL pass
every cluster-targeting check without a separate `gateway:cluster-targeting`
binding. This is a code-level rule (like `gateway:dedicated-route-creator`,
SEC-RBAC-20), not a Keycloak composite role.

**Grants nothing else.** `gateway:cluster-targeting` SHALL NOT grant create on
its own: a caller still needs `gateway:creator` to create a Gateway. It is
global-scope and Keycloak-owned (JWT-synced), and SHALL NOT be assignable
through the RoleBinding API.

**Where the pin is enforced.** The pin check SHALL run in the REST gateway
Create handler, the gRPC `CreateGateway` handler, and the gRPC `UpdateGateway`
handler when the request changes the stored `cluster_id`. It SHALL run BEFORE
the cluster reference is resolved (PLAT-CLUS-09). A denied caller SHALL get 403
(`PermissionDenied` over gRPC) with a message that names
`gateway:cluster-targeting` and tells the caller to use a capability `placement`
selector instead.

**Not a reassignment.** An update that re-sends the unchanged stored
`cluster_id` SHALL NOT be checked, so status write-backs and renames that echo
the value keep working.

**Fail closed.** The check SHALL resolve the caller's role bindings through the
role-binding lookup. A missing caller identity, an unwired lookup, or bindings
holding neither `gateway:cluster-targeting` nor `platform:admin` SHALL reject. A
lookup failure SHALL be a server error. The check SHALL be a no-op when
authentication is off (SEC-RBAC-14).

**Writers.** A `control-plane` write (for example the API server's own
late-binding rebind) SHALL bypass every cluster-targeting check. A
declarative-import (`import`) write SHALL be denied every cluster-targeting
choice (`cluster_id`, `managed-cluster/<name>`, a required `purpose/` label)
with a 403 that names the import. A Repository import holds no roles, so it
cannot hold `gateway:cluster-targeting`; a `.hypershell` Gateway manifest
places by capability selector only.

#### Scenario: SEC-RBAC-34.01 -- Cluster-targeting holders may pin by cluster_id

- GIVEN a caller holding `gateway:creator` and `gateway:cluster-targeting`, or holding `platform:admin`
- WHEN the caller creates a Gateway with `cluster_id` set (REST or gRPC)
- THEN the check SHALL permit the create and the handler SHALL validate the cluster reference

#### Scenario: SEC-RBAC-34.02 -- Other user pins are denied before resolution

- GIVEN a user caller holding only `gateway:creator`, or an anonymous caller with authentication on
- WHEN the caller creates a Gateway with `cluster_id` set, or changes a Gateway's `cluster_id` over gRPC
- THEN the request SHALL be rejected with 403 (`PermissionDenied` over gRPC) before the cluster is resolved
- AND the message SHALL name `gateway:cluster-targeting` and the `placement` selector alternative
- AND no Gateway SHALL be created or moved

#### Scenario: SEC-RBAC-34.03 -- Ordinary placement and control-plane writes are unaffected

- GIVEN a user caller holding only `gateway:creator`
- WHEN the caller creates a Gateway with an ordinary capability `placement` selector and no `cluster_id`
- THEN no cluster-targeting check SHALL apply
- AND a `control-plane` write that sets `cluster_id` SHALL bypass the check

#### Scenario: SEC-RBAC-34.04 -- An import may not choose a cluster

- GIVEN the declarative `.hypershell` import, whatever roles its Repository owner holds
- WHEN it creates a Gateway with `cluster_id` set, a `managed-cluster/<name>` token, or a required `purpose/` label
- THEN the create SHALL be rejected with `PermissionDenied` naming the import
- AND no Gateway SHALL be created

#### Scenario: SEC-RBAC-34.05 -- The role is a seeded, JWT-synced built-in

- GIVEN a fresh database
- WHEN migrations run (any number of times)
- THEN exactly one built-in `gateway:cluster-targeting` role SHALL exist
- AND it SHALL be JWT-synced, global-scope, and not assignable through the RoleBinding API

### Requirement: SEC-RBAC-36 -- Gateway Target Bundle Is Platform-Admin Only

Only a caller holding `platform:admin` SHALL change a gateway's `target_bundle`
([`platform/data-model.spec.md`](../platform/data-model.spec.md), PLAT-DATA-33).

- The authorization layer SHALL let a `platform:admin` caller send a REST
  `PATCH` to any gateway. The gateway handler then limits a `platform:admin`
  caller without a `gateway:owner` or `gateway:admin` binding on that gateway
  to changing `target_bundle` only; any other changed field is rejected with
  `403 Forbidden` (SEC-RBAC-07.05).
- Every other caller that changes `target_bundle` SHALL get `403 Forbidden`
  naming the field: a `gateway:owner`, `gateway:admin`, or `gateway:viewer`,
  a declarative import, and the control plane.
- Re-sending the stored value is a no-op for every caller (SEC-RBAC-18).

#### Scenario: SEC-RBAC-36.01 -- Platform admin may set the target
- GIVEN a caller holding `platform:admin` with no binding on a gateway
- WHEN it PATCHes only `target_bundle`
- THEN the request SHALL succeed

#### Scenario: SEC-RBAC-36.02 -- Gateway roles may not set the target
- GIVEN a caller holding `gateway:owner` or `gateway:admin` on a gateway, but not `platform:admin`
- WHEN it PATCHes `target_bundle`
- THEN the API server SHALL return `403 Forbidden` naming the field
- AND the gateway's `generation` SHALL be unchanged

#### Scenario: SEC-RBAC-36.03 -- Platform admin may not rename a gateway it does not own
- GIVEN a caller holding `platform:admin` with no binding on a gateway
- WHEN it PATCHes `name`
- THEN the API server SHALL return `403 Forbidden`

### Requirement: SEC-RBAC-35 -- Purpose Label Gate

The `purpose` capability namespace holds labels a cluster advertises to say what
operators use it for, for example `purpose/hub` on a hub,
`purpose/release-check` on the spoke the post-rollout release check places its
gateways on, or `purpose/release-matrix` on clusters that opt in to the release
matrix (E2E-CORE-30). The namespace and its values are defined in
[`platform/managed-cluster-registration.spec.md`](../platform/managed-cluster-registration.spec.md)
(PLAT-CLUS-06).

**Required labels are gated.** A create request (REST or gRPC) whose `placement`
REQUIRED selector contains a `purpose/` label, and a placement-availability
probe whose selector contains one, SHALL require `gateway:cluster-targeting`
(SEC-RBAC-34; `platform:admin` includes it). Any other user caller SHALL be
rejected with 403 (`PermissionDenied` over gRPC) before the selector is
resolved, with a message that names the role. An import SHALL be denied
(SEC-RBAC-34.04).

**Excluded labels are not gated.** A `purpose/` label in the EXCLUDED selector
SHALL need no role: keeping a Gateway off such a cluster grants no reach.

**Use, not advertisement.** This gate confines who may REQUIRE a `purpose/`
label. Which clusters advertise one is decided by each cluster's
self-declared capabilities, and so by whoever holds
`managed-cluster-registrar`. That identity is trusted to advertise only labels
its operators intend.

#### Scenario: SEC-RBAC-35.01 -- A creator may not require a purpose label

- GIVEN a user caller holding only `gateway:creator`
- WHEN the caller creates a Gateway, or probes placement availability, with a required selector containing `purpose/release-check`
- THEN the request SHALL be rejected with 403 (`PermissionDenied` over gRPC) before resolution
- AND the message SHALL name `gateway:cluster-targeting`

#### Scenario: SEC-RBAC-35.02 -- Cluster-targeting holders may require a purpose label

- GIVEN a caller holding `gateway:creator` and `gateway:cluster-targeting`, or holding `platform:admin`
- WHEN the caller creates a Gateway whose required selector contains a `purpose/` label
- THEN the check SHALL permit the create and placement SHALL resolve as for any capability label

#### Scenario: SEC-RBAC-35.03 -- Excluding a purpose label needs no role

- GIVEN a user caller holding only `gateway:creator`
- WHEN the caller creates a Gateway whose excluded selector contains `purpose/release-check` and whose required selector holds ordinary capability labels
- THEN the purpose-label gate SHALL NOT apply

### Requirement: SEC-RBAC-37 -- Dashboard Viewer Role

The `dashboard:viewer` role SHALL let a principal use the platform-wide
operational dashboard in the web console without `platform:admin`. It is the
role the web console checks for dashboard-operator access
(`web-console/operational-dashboard.spec.md` WEB-OPS-04), and `platform:admin`
SHALL imply it: every check that admits `dashboard:viewer` SHALL also admit
`platform:admin`, so no principal needs both roles.

At the API server, a caller holding `dashboard:viewer` SHALL be able to:

- List all gateways across the platform (`GET /api/hypershell/v1/gateways`
  returns the unfiltered fleet, as for `platform:admin` and `fleet:reader`)
- View any specific gateway (`GET /api/hypershell/v1/gateways/{id}`)
- List any gateway's access grants
  (`GET /api/hypershell/v1/gateways/{gateway_id}/access`), so the dashboard can
  attribute cost to each gateway's billing owner. The access facade SHALL report
  no management capability for this caller.
- List and read ManagedClusters (`GET /api/hypershell/v1/managed_clusters`)

A caller holding only `dashboard:viewer` SHALL NOT be able to:

- Create, modify, or delete any gateway or ManagedCluster
- Grant, change, or revoke gateway access, search the access directory, or
  create or delete `RoleBinding` records
- Obtain `openshell` CLI gateway login (the role maps to no OpenShell client
  role)
- Read sandbox Events, gateway service accounts, or the users inventory
- Use the gRPC `ListGateways` or `WatchGateways` streams (SEC-RBAC-09)

`dashboard:viewer` is global, assigned via Keycloak, and synced to the database
identically to `fleet:reader` (SEC-RBAC-01, SEC-RBAC-15). Introducing it SHALL
NOT change what `platform:admin` can do.

#### Scenario: SEC-RBAC-37.01 -- Dashboard viewer lists the whole fleet

- GIVEN user A has only `dashboard:viewer` (from Keycloak)
- AND user B owns a gateway
- WHEN user A sends `GET /api/hypershell/v1/gateways`
- THEN the response SHALL include user B's gateway

#### Scenario: SEC-RBAC-37.02 -- Dashboard viewer reads access grants but cannot manage them

- GIVEN user A has only `dashboard:viewer`
- WHEN user A sends `GET /api/hypershell/v1/gateways/{id}/access` for any gateway
- THEN the response SHALL be `200` with the gateway's grants
- AND `POST`, `PATCH`, and `DELETE` on the access facade SHALL be refused

#### Scenario: SEC-RBAC-37.03 -- Dashboard viewer cannot write

- GIVEN user A has only `dashboard:viewer`
- WHEN user A attempts to delete a gateway or a ManagedCluster
- THEN the request SHALL be refused

#### Scenario: SEC-RBAC-37.04 -- Dashboard viewer has no gRPC fleet list

- GIVEN user A has only `dashboard:viewer`
- WHEN user A calls gRPC `ListGateways`
- THEN the call SHALL fail with `PermissionDenied`

### Requirement: SEC-RBAC-38 -- Imported PlatformServiceAccounts: Import-Only Federation, Self-Trust, and Manifest Owners

Only the repository can consent that its CI acts as a PlatformServiceAccount, through a
declaration in the `.hypershell` root of its own default branch. The API server SHALL
enforce these rules (`platform/platform-service-accounts.spec.md`, PLAT-PSA-23 to
PLAT-PSA-27). The control-plane import enforces rule 7, because only it reads the
forge:

1. **Federated credentials are import-only.** Only an import-marked
   `PlatformServiceAccount` create or update by the control-plane import identity
   (SEC-RBAC-09) SHALL set or change `federated_credentials`. Every other write that
   sets or changes them SHALL be refused for every caller, including a
   `platform:admin`, the account owners, and the account itself: over REST with
   `403 Forbidden` and `federated_credentials_import_only`, over gRPC with
   `PermissionDenied`, and in `hsctl apply` before any request (PLAT-PSA-24,
   PLAT-PSA-26).
2. **Self-trust.** An import-marked create or update SHALL be authorized only when
   every federated credential of the account trusts the reconciled `Repository`'s own
   repository: `subject.repository` (forges `github` and `forgejo`) or
   `subject.project_path` (forge `gitlab`) equals the path of the normalized
   `Repository.url` (`platform/data-model.spec.md`, PLAT-DATA-10), compared ASCII
   case-insensitively, and the referenced `CIProvider`'s `forge` equals the
   `Repository`'s `provider`. A repository can never create an identity that another
   repository's CI can use.
3. **Import allowed.** An import-marked create or update SHALL be refused when
   the reconciled `Repository`'s `import_allowed` is `false` (PLAT-DATA-38), or when
   it is not the import holder of its repository (PLAT-DATA-44, "Import source"). Each
   repository has at most one import holder.
4. **No client secret.** HyperShell SHALL NOT generate or deliver a client secret for
   an imported account (PLAT-PSA-23).
5. **Owners from the manifest.** The owners of an imported account SHALL be the human
   users that its manifest lists in `spec.owners`. The user who registered or updated
   the `Repository` SHALL get no right on the account from that registration. The
   owners and a `platform:admin` MAY read the account, list its gateways, and disable
   or enable it. The REST API SHALL refuse every other change by them with
   `409 Conflict` (PLAT-PSA-06), and the import SHALL NOT enable an account that is
   disabled.
6. **No adoption.** An import-marked write SHALL be authorized only for a new account
   or for an account already owned by the same `Repository` (same `repository_id`).
   It SHALL be refused for an account that was created over REST or that another
   `Repository` imported. Account names are unique platform-wide, so the import
   reports a conflict for such a declaration.
7. **Consent from the default branch and root only.** The import SHALL write a
   `PlatformServiceAccount` only from the `.hypershell` root of the default branch
   that the forge reports at import time. `Repository.default_branch` and
   `Repository.import_path`, which the registrant sets, SHALL NOT select which
   declarations are imported. When the content that the import read is another
   branch, a tag, a pull request ref, or another directory, or when the forge default
   branch cannot be read, the import SHALL refuse each declared account and report
   the reason on the `Repository` `status` (PLAT-PSA-27, refusal 7).

An import-marked delete SHALL be authorized only for an account owned by the same
`Repository`, and SHALL keep the sole-gateway-ownership refusal of PLAT-PSA-13.
`platform/platform-service-accounts.spec.md` PLAT-PSA-28 defines the methods of
`PlatformServiceAccountService`, the order of these checks, and the gRPC code and
`ErrorInfo` reason of each refusal.

The import identity SHALL NOT gain any other PlatformServiceAccount authority: it SHALL
NOT regenerate a secret, manage owners over REST, or write an account that is not
import-marked. The only disabled-state change it MAY make is the disable after a
refused prune (PLAT-PSA-27).

**Repository status write.** The import reports each refusal and each import error on the `Repository`
`status` (PLAT-PSA-27, "Reporting", "Import errors", and "Status format"), and reports what it reads of
the repository and its registration file with `ReportRepositoryObservation`
(`platform/data-model.spec.md`, PLAT-DATA-40). The API server SHALL authorize
`ReportRepositoryObservation` for a registered control-plane identity only when the
call carries the import metadata `x-hypershell-import-repository-id`, the metadata
names an existing `Repository` (a failed lookup gives `Unavailable`), and the request
`id` is that same `Repository`. The API server SHALL authorize
a gRPC `UpdateRepository` for a registered control-plane identity only when all of these
hold:

- the call carries the import metadata `x-hypershell-import-repository-id`, and the
  metadata names an existing `Repository` (a failed lookup gives `Unavailable`);
- the request `id` is that same `Repository`;
- the request sets `status` and sets no other field (`secret_source_id`,
  `default_branch`, `import_path`).

Any other `UpdateRepository` SHALL return `PermissionDenied`. A user caller, including
a `platform:admin`, SHALL get `PermissionDenied` from every `RepositoryService` write,
whatever fields it sets. The REST API keeps `status` read-only: no REST request can set
it. The status-only write SHALL change only `status`. It SHALL NOT re-validate or
normalize `url`, and it SHALL NOT fail because of a uniqueness conflict of `url`
(PLAT-DATA-10). It SHALL NOT change a verification field (PLAT-DATA-38).

#### Scenario: SEC-RBAC-38.01 -- Import writes a self-trusting account

- GIVEN the import reconciler reconciling `Repository` R1 with `url` `https://github.com/acme/app`
- WHEN it calls `CreatePlatformServiceAccount` with R1's import metadata for an account with `spec.owners` `[user-a]` whose only credential trusts `repository: acme/app` through a `github` `CIProvider`
- THEN the write SHALL be authorized, `repository_id` SHALL be R1, and user-a SHALL be the only owner

#### Scenario: SEC-RBAC-38.02 -- Import cannot trust another repository

- GIVEN the import reconciler reconciling `Repository` R1 with `url` `https://github.com/acme/app`
- WHEN it writes an account whose credential trusts `repository: acme/other`
- THEN the write SHALL be refused
- AND no account and no Keycloak client SHALL be created for it

#### Scenario: SEC-RBAC-38.03 -- Import cannot take over an existing account

- GIVEN an account `ci-bot` created over REST by user-a
- WHEN the import reconciler for R1 creates, updates, or deletes an account named `ci-bot`
- THEN the write SHALL be refused
- AND `ci-bot` SHALL be unchanged

#### Scenario: SEC-RBAC-38.04 -- No caller can set federated credentials outside the import

- GIVEN a `platform:admin`, an owner of the REST-created account `fleet-bot`, and an owner of the imported account `fullsend-hosted`
- WHEN each of them sends a REST create or `PATCH` that contains `federated_credentials`
- THEN the API server SHALL return `403 Forbidden` with `federated_credentials_import_only`
- AND no federated credential SHALL be stored

#### Scenario: SEC-RBAC-38.05 -- User caller cannot use the import write path

- GIVEN a caller that is not a control-plane identity, including a `platform:admin`
- WHEN it calls `CreatePlatformServiceAccount`, `UpdatePlatformServiceAccount`, `DeletePlatformServiceAccount`, or `DisablePlatformServiceAccount` over gRPC
- THEN the request SHALL return PermissionDenied

#### Scenario: SEC-RBAC-38.06 -- Registering a Repository grants nothing on its accounts

- GIVEN user-r registered `Repository` R1 and is not a `platform:admin`
- AND R1 imported `fullsend-hosted` with `spec.owners` `[jsell-rh]`
- WHEN user-r reads or disables `fullsend-hosted`
- THEN the API server SHALL return `404 Not Found`

#### Scenario: SEC-RBAC-38.07 -- The registrant cannot choose the declaring branch

- GIVEN user-x registered `Repository` R1 for `https://github.com/openshift-online/hypershell`, whose forge default branch is `main`, before verification, with `default_branch` set to a branch or `import_path` set to a directory whose content declares an account that trusts `repository: openshift-online/hypershell`
- AND R1 is in the legacy import (`platform/data-model.spec.md`, PLAT-DATA-44)
- WHEN the import runs
- THEN the import SHALL refuse that account and write no PlatformServiceAccount for it
- AND the `status` of R1 SHALL report `not_default_branch_root`
- AND a REST `PATCH` that changes `default_branch` or `import_path` of R1 SHALL return `403 Forbidden` for user-x, who is not an owner, and `400 Bad Request` for a `platform:admin` (`platform/data-model.spec.md`, PLAT-DATA-10, "Writable after create")

#### Scenario: SEC-RBAC-38.08 -- Import writes only the status of the Repository it reconciles

- GIVEN the import reconciler reconciling `Repository` R1, and another `Repository` R2
- WHEN it calls `UpdateRepository` with R1's import metadata, `id` R1, and only `status` set
- THEN the write SHALL be authorized and only the `status` of R1 SHALL change
- AND a call with R1's import metadata and `id` R2, a call that also sets `default_branch` or `import_path`, and a call without import metadata SHALL each return `PermissionDenied` and change nothing
- AND a `platform:admin` user calling `UpdateRepository` with only `status` set SHALL get `PermissionDenied`

### Requirement: SEC-RBAC-39 -- CI Identities and Platform Roles

A CI run SHALL hold `gateway:creator` only as the account user of an imported
PlatformServiceAccount, through a federated token that the CI token broker issued
(`platform/platform-service-accounts.spec.md`, PLAT-PSA-25). The management API SHALL
authorize such a token exactly as a management token of that account (PLAT-PSA-08), so
the account's rights, ownership, billing attribution, and disable state apply to every
CI run that acts as it.

An identity that Keycloak brokers from a CI token on the `CITrust` path
(`platform/ci-trust-ext-api.spec.md`, PLAT-CITR-17) SHALL hold no platform-wide role,
and its tokens SHALL carry only the requested gateway's audience. The management API
SHALL therefore reject them (`platform/oidc-integration.spec.md`, SEC-OIDC-01).
The realm configuration realizes this (PLAT-CITR-14, PLAT-CITR-20); the API server SHALL
NOT add a platform role to such an identity.

#### Scenario: SEC-RBAC-39.01 -- Hosted CI creates a gateway as its account

- GIVEN the imported account `fullsend-hosted` holds `gateway:creator`
- AND a CI run obtained a federated management token for it
- WHEN the run creates a gateway
- THEN the request SHALL be authorized as the account user of `fullsend-hosted`
- AND the gateway SHALL be owned by that account user

#### Scenario: SEC-RBAC-39.02 -- A CITrust identity cannot create a gateway

- GIVEN a CI run that obtained a gateway token through a matching `CITrust`
- WHEN it calls `POST /api/hypershell/v1/gateways` with that token
- THEN the management API SHALL reject the request
- AND no `gateway:creator` RoleBinding SHALL be created for that identity

### Requirement: SEC-RBAC-40 -- Gateway Service Management

Only a caller with an explicit `gateway:owner` or `gateway:admin` binding on the
target `managed` gateway SHALL list or read its sandbox services, change a
service's access policy, change the gateway's `service_discovery_enabled`
setting, request a service restart
(`platform/sandbox-service-exposure.spec.md`, OSG-SVCX-16 and OSG-SVCX-17), or
request the cutover of a gateway that still has gateway-mediated routing from
before service exposure
(`platform/sandbox-service-exposure.transitional.spec.md`, OSG-SVXT-02).
`gateway:viewer`, `platform:admin`, and every other platform role SHALL NOT grant
these actions on their own. The API SHALL enforce this in the backend for every
caller path, including REST `PATCH` requests that combine fields: each field in a
request SHALL be checked against its own rule, and a request SHALL fail as a
whole when any field is denied.

The API SHALL apply this check before search, sorting, counts and pagination. It SHALL NOT
return service rows, `exposed_service_count`, internal operation IDs, or
discovery credentials for a gateway the caller cannot manage. A gateway list
sorted by `exposed_service_count` SHALL order each gateway whose count the
caller cannot receive with the gateways whose count is unknown, after every
gateway with a count and by gateway ID, so the row order discloses no hidden
count (`platform/sandbox-service-exposure.spec.md`, OSG-SVCX-16). A singleton read or
change on such a gateway SHALL return `404` when the caller cannot read the
gateway, and `403` when the caller can read it but not manage services. The
read-only `can_manage_services` capability on the Gateway representation SHALL
reflect this check.

The control plane SHALL report service inventory (`SyncServices`), renew
inventory leases (`SyncServiceLeases`), report routing
records and cutover progress, and receive restart and cutover work, only for
gateways assigned to its own cluster. The API server SHALL
reject a report or acknowledgement for any other gateway. The controller SHALL
perform restarts with its own managed-workspace identity and SHALL NOT disclose
that identity, discovery credentials or operation IDs to browsers or CLIs.

#### Scenario: SEC-RBAC-40.01 -- Caller with mixed bindings

- GIVEN a caller who owns gateway A, administers gateway B, views gateway C, and holds `platform:admin`
- WHEN the caller lists services through `GET /api/hypershell/v1/services`
- THEN the collection and its `total` SHALL include only services on A and B
- AND the caller SHALL be able to change access policy and exposure on A and B
- AND a policy change, exposure change or restart request for C SHALL be denied with `403`

#### Scenario: SEC-RBAC-40.02 -- Combined PATCH fields are checked separately

- GIVEN a gateway owner without `platform:admin`
- WHEN a gateway PATCH sets `service_discovery_enabled` and `target_bundle` together
- THEN the request SHALL fail with `403` naming `target_bundle`
- AND neither field SHALL change
- AND a PATCH that sets only `service_discovery_enabled` to `false` SHALL succeed even when the controller is offline

#### Scenario: SEC-RBAC-40.03 -- Restart requires a gateway role

- GIVEN a caller with only `platform:admin`
- WHEN the caller requests `POST /api/hypershell/v1/gateways/{id}/services/restart`
- THEN the API SHALL deny the request
- AND no restart operation SHALL be recorded

#### Scenario: SEC-RBAC-40.04 -- Inventory report bound to the cluster

- GIVEN a controller authenticated for cluster A
- WHEN it sends `SyncServices` for a gateway on cluster B
- THEN the API server SHALL reject the report
- AND a lease batch naming cluster B SHALL be denied
- AND a batch scoped to A SHALL never renew or disclose a gateway assigned to B

#### Scenario: SEC-RBAC-40.05 -- Counts follow the same check

- GIVEN a gateway list page where the caller manages some gateways and only views others
- WHEN the page loads
- THEN `exposed_service_count` SHALL be present only for the gateways the caller manages
- AND `can_manage_services` SHALL be `true` only for those gateways

#### Scenario: SEC-RBAC-40.06 -- Sorting by count discloses no hidden count

- GIVEN a caller with `platform:admin` who owns gateway `gw-own` with 4 live services
- AND the caller has no gateway role on gateways `gw-a` and `gw-b`, which have 9 and 0 live services
- WHEN the caller lists gateways with `orderBy=exposed_service_count desc` and again with `orderBy=exposed_service_count asc`
- THEN `gw-own` SHALL come first in both responses with `exposed_service_count` 4
- AND `gw-a` and `gw-b` SHALL follow in gateway ID order in both responses, without `exposed_service_count`
- AND the order of `gw-a` and `gw-b` SHALL NOT change when their numbers of live services change

## API Reference

| Method | Path | Operation |
|--------|------|-----------|
| GET | `/api/hypershell/v1/roles` | List all roles |
| GET | `/api/hypershell/v1/roles/{id}` | Get a specific role |
| GET | `/api/hypershell/v1/role_bindings` | List role bindings |
| GET | `/api/hypershell/v1/role_bindings/{id}` | Get a role binding |
| POST | `/api/hypershell/v1/role_bindings` | Create a role binding |
| DELETE | `/api/hypershell/v1/role_bindings/{id}` | Delete a role binding |

---

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| Control plane writes back CI status status-only, not by import or role binding (SEC-RBAC-27) | The control plane never authors `CIProvider` or `CITrust` spec, but must persist what it realized (the adopted IdP alias, the exchange endpoint). Denying every CI write stranded federation: no `status.idp_alias` meant every adopting `CITrust` failed. A field-scoped status-only write-back mirrors the existing `Gateway`/`AgentRuntime` non-import status path and the Gateway Field Write Policy, so the control plane records observed state without gaining authority to author CI spec. |
| Keycloak as authority for platform roles | Centralizes role management. Eliminates need for admin-seeding CLI or DB migration. Role changes take effect on next JWT. |
| Four roles model | Minimal model that covers the use cases: platform administration (view/delete all), create gateways, own gateways, view gateways. No fleet-scoped RBAC needed. |
| gRPC decides each method explicitly, default-deny | The previous rule granted `gateway:creator` or `gateway:owner` every gRPC method, so any signed-in user could rewrite or delete any gateway once the hub's gRPC API became public. A per-method table matches the HTTP rules and fails closed for methods added later. |
| `platform:admin` is view + delete only | Platform admins handle operational tasks (viewing all gateways, cleaning up orphaned resources). Full modification requires ownership to prevent accidental changes. Separation of concerns: visibility ≠ modification authority. |
| `platform:admin` orthogonal to `gateway:creator` | A platform admin may or may not create gateways. Roles compose: `platform:admin` + `gateway:creator` allows both operational oversight and resource creation. |
| JWT roles synced to DB on every request | DB is the projection, Keycloak is the authority. Revocations in Keycloak take effect immediately. Existing per-gateway bindings are unaffected by platform role changes. |
| Service accounts treated identically to users | Control plane gets `gateway:creator` in Keycloak, provisions like any user. No special bypass logic needed. |
| `managed-cluster-registrar` is separate from gateway roles | A spoke service account only needs fleet membership rights, not gateway creation rights. Keeping the roles separate limits blast radius if a spoke credential is compromised. |
| `gateway:dedicated-route-creator` separate from `gateway:creator` | A dedicated per-gateway route and certificate is a rate-limited resource (one certificate order, load balancer, and wildcard DNS record per gateway). A distinct platform-wide entitlement lets operators grant it narrowly instead of to every creator; it is a marker role checked at the create boundary and grants nothing else (SEC-RBAC-20). |
| `managed-cluster-registrar` is JWT-direct, not DB-synced | The role is for specific service accounts, not users in general. There is no reason to maintain a DB binding for it. Checking from the live JWT claim in `isAuthorized` is sufficient, consistent with other JWT-direct roles, and avoids `JWTSyncedRoles` entanglement. |
| Role assigned by admin, not auto-granted | Provides a human control point for fleet membership. A new spoke cannot join the fleet without an explicit Keycloak admin action. |
| Gateway owners can grant co-owners | No hierarchy restriction. Team leads assign `gateway:creator` to team members or invite them as owners/viewers per gateway. Simple mental model. |
| Auto-assign `gateway:owner` on creation | Creator automatically owns what they create. No separate grant step needed. |
| `gateway:creator` assigned exclusively via Keycloak | Every deployment sources the role only from Keycloak, directly or through the realm default role for a blanket grant (SEC-RBAC-13). The role cannot be self-assigned via the API. |
| Per-gateway bindings stored in DB | Gateway-scoped access requires per-resource granularity that JWT claims cannot provide (you'd need dynamic claim values per gateway ID). |
| 404 on unauthorized singleton GETs | Returning 403 confirms the resource exists. 404 prevents ID enumeration. |
| OpenShell role bridge | `gateway:owner` maps to `openshell-admin`, `gateway:viewer` maps to `openshell-user`. Ensures consistent access via CLI. |
| OpenShellGatewayServiceAccount role limit | A gateway binding limits the selected OpenShell role. Owners can select `openshell-user` or `openshell-admin`. Viewers can select only `openshell-user`. Each OpenShellGatewayServiceAccount remains bound to its creator. A binding change can downgrade or revoke it. |
