# PlatformServiceAccount Specification

**ID prefix:** PLAT-PSA

**Status:** Draft
**Related:** `openshell-gateway-service-accounts.spec.md` (gateway-scoped automation identities), `gateway-access-management.spec.md`, `default-workspace-membership-bootstrap.spec.md`, `openshell-gateway-keycloak.spec.md`, `openshell-gateway-oidc.spec.md`, `oidc-integration.spec.md`, `security/rbac-enforcement.spec.md` (SEC-RBAC-38 imported accounts, SEC-RBAC-39 CI identities), `data-model.spec.md` (PLAT-DATA-10 `Repository.owners`, PLAT-DATA-11 importable Kinds), `ci-trust-ext-api.spec.md` (PLAT-CITR-17 CI token broker), `../web-console/platform-service-accounts.spec.md` (web console area)
**Upstream:** [Keycloak service accounts](https://www.keycloak.org/docs/latest/server_admin/#_service_accounts), [Keycloak client scopes](https://www.keycloak.org/docs/latest/server_admin/#_client_scopes)

---

## Purpose

This specification defines PlatformServiceAccounts: automation identities that belong to the HyperShell platform and not to one gateway. A PlatformServiceAccount acts like a user. It calls the HyperShell management API, creates gateways that it then owns, and can be granted access to gateways that other users or other PlatformServiceAccounts created. A gateway role also lets it work inside that gateway through the OpenShell CLI.

A PlatformServiceAccount gets short-lived access tokens in one of two modes. Each access token is valid for exactly one resource server: the management API, or one named gateway.

- **Client secret mode** (the default). The account holds one client ID and one client secret, and exchanges them for access tokens with OAuth 2.0 Client Credentials.
- **Federation-only mode.** The account has no client secret. A CI run (GitHub Actions, GitLab CI/CD, Forgejo Actions) whose native OIDC token matches one of the account's federated credentials gets access tokens for the account from the HyperShell CI token broker (`ci-trust-ext-api.spec.md`, PLAT-CITR-17). CI holds no stored secret.

A registered `Repository` can declare a federation-only account in its `.hypershell` root (PLAT-PSA-27). Such an imported account can only be used by the CI of that same repository.

Version 1 covers the API and `hsctl`. The web console area is specified in `../web-console/platform-service-accounts.spec.md` (WEB-PSA).

## Product Decisions

| Question | Decision |
| --- | --- |
| Is the account tied to a gateway? | No. It is a top-level resource. |
| Who may create one? | A caller with `gateway:creator`, or a `platform:admin`. |
| Who owns it? | A list of human owners. The creator is the first owner. The account always keeps at least one owner and takes at most 20 owners. |
| What can a new account do? | Create gateways (`gateway:creator`). It sees no existing gateway until it is granted access. |
| Can it hold `platform:admin`? | No. |
| Can it grant gateway access to others? | Yes, on gateways where its own role permits it, like a user. |
| Can it create service accounts? | No. It creates neither PlatformServiceAccounts nor OpenShellGatewayServiceAccounts. |
| Does a gateway role give access inside the gateway? | Yes. The same role mapping as for a human user applies. |
| How many gateways fit in one access token? | One. The account requests a separate access token for each gateway. |
| Is the account added to the `default` workspace? | Yes, under the same rule as a human user granted the gateway `user` tier. |
| Do the account or its client secret expire? | No. They stay valid until the secret is regenerated or the account is disabled or deleted. |
| How many client secrets does an account have? | One in client secret mode. An owner can regenerate it; the previous secret stops working at once. None in federation-only mode. |
| Can CI act as the account without a secret? | Yes. A federation-only account lists up to 20 federated credentials. A CI run whose OIDC token matches one of them gets tokens for the account through the CI token broker. |
| Can one account have both a client secret and federated credentials? | No. Federation-only is a separate mode, chosen at create time and fixed for the life of the account. |
| Who may change federated credentials? | An owner or a `platform:admin`, like other account changes. For an imported account, only the `.hypershell` declaration. |
| Can a repository declare an account? | Yes. `PlatformServiceAccount` is an importable Kind. An imported account is federation-only, can trust only the importing repository, and has the owners of the `Repository` registration as its owners. |
| How is an account stopped? | Disable it. An owner can enable it again with the same client secret. |
| Can an account that solely owns a gateway be deleted? | No. The delete is refused until each such gateway has another owner or is deleted. |
| Can an owner see the gateways of the account? | Yes, the gateways the owner can also access. Other gateways show only as a count. |
| What does "Created by" show for a gateway the account created? | The current account name, with a marker that identifies a service account. |
| Who is the billing owner of a gateway the account created? | The PlatformServiceAccount. |
| How are the costs of an account grouped? | By its optional cost center. An owner sets it and can change it. |
| What happens to OpenShellGatewayServiceAccounts? | They are unchanged and remain available. |

## Terminology

- **PlatformServiceAccount** is a HyperShell resource for one platform-wide automation identity. It is not a human user, an OpenShellGatewayServiceAccount, or a Kubernetes ServiceAccount.
- **Account user** is the HyperShell `User` record that represents the PlatformServiceAccount in RoleBindings, gateway access lists, and gateway ownership.
- **Owner** is a human user who manages the PlatformServiceAccount.
- **Service-account client** is the confidential Keycloak client that holds the client credentials of one PlatformServiceAccount.
- **Management scope** is the optional Keycloak client scope that adds the `hypershell-api` audience to an access token.
- **Gateway scope** is the optional Keycloak client scope of one gateway. It adds that gateway's audience and that gateway's OpenShell roles to an access token.
- **Management token** is an access token requested with the management scope.
- **Gateway token** is an access token requested with one gateway scope.
- **Federation-only account** is a PlatformServiceAccount with `client_secret_enabled` `false`. HyperShell never issues a client secret for it.
- **Federated credential** is one entry of a federation-only account's `federated_credentials` list. It names a `CIProvider` and a forge-specific subject claim matcher. A CI token that matches it can act as the account.
- **Federated token** is an access token for the account user that the CI token broker issues after a federated credential matches (PLAT-PSA-25).
- **Imported account** is a PlatformServiceAccount that the `RepositoryReconciler` wrote from a `.hypershell` declaration. Its `repository_id` names the importing `Repository`.

## Architecture

```text
Owner (management OIDC session)
    | POST /api/hypershell/v1/platform_service_accounts
    v
HyperShell API  -- in-cluster gRPC -->  Control-plane provisioner  -->  Keycloak
    |                                    creates the service-account client,
    | 201 Created                        the account user, and the management scope link
    | client_id + client_secret (once)
    v
Automation
    | POST {token_endpoint}  grant_type=client_credentials
    |   scope = hypershell-api-access          -> management token (aud = hypershell-api)
    |   scope = hs-gw-{gateway client ID}      -> gateway token    (aud = that gateway)
    v
HyperShell management API   or   OpenShell gateway
```

A federation-only account gets its tokens through the CI token broker instead:

```text
CI run (federation-only account)
    | mint native OIDC token (aud = CIProvider.audience)
    | POST /api/hypershell/v1/ci/token
    |   { provider, subject_token, audience: hypershell-api | <gateway ID>, service_account: <name> }
    v
HyperShell API (CI token broker, PLAT-CITR-17)
    | verify the CI token, match a federated credential of the enabled account
    | no match -> 403, Keycloak is not called
    | match    -> obtain a federated token for the account user from Keycloak
    v
Federated token (same subject, audience, and roles as a client-credentials token of the account)
```

Provisioning uses the internal provisioner path that `openshell-gateway-service-accounts.spec.md` defines (OSG-SACC-01, OSG-SACC-02). The control plane remains the only holder of the Keycloak administrator credential.

## Data Model

```text
PlatformServiceAccount {
    string ID PK
    string name
    string description nullable
    string cost_center nullable  "groups the costs of this account"
    string status                "provisioning | ready | degraded | disabled | deleting | error"
    string user_id FK            "the account user"
    string created_by_user_id FK nullable  "NULL for an imported account"
    string repository_id FK nullable       "the importing Repository; NULL when created over REST or hsctl"
    bool   client_secret_enabled "false = federation-only; fixed at create"
    string keycloak_client_id
    string keycloak_client_uuid
    string subject               "Keycloak service-account user ID / JWT sub"
    time   secret_generated_at nullable  "NULL for a federation-only account"
    time   disabled_at nullable
    string last_error nullable
    time   created_at
    time   updated_at
    time   deleted_at nullable
}

PlatformServiceAccountOwner {
    string service_account_id FK
    string user_id FK            "a human user"
    time   created_at
}

PlatformServiceAccountFederatedCredential {
    string ID PK
    string service_account_id FK
    string name                  "unique within the account"
    string ci_provider_id FK     "the trusted CIProvider"
    jsonb  subject               "forge-specific claim matcher (PLAT-DATA-25)"
    time   created_at
    time   updated_at
}
```

`name` SHALL be unique among PlatformServiceAccounts that are not deleted. The table SHALL contain no client secret, no access token, and no value that Keycloak accepts as a client secret.

`cost_center` SHALL be optional. When set, it SHALL have 1 to 64 characters and SHALL contain only ASCII letters, digits, `.`, `_`, and `-`. Several PlatformServiceAccounts MAY share one cost center. HyperShell SHALL NOT check the value against an external list.

The federated credential table SHALL contain no CI token and no secret. Its rows SHALL be deleted with the account.

## REST API Contract

| Method | Path | Operation |
| --- | --- | --- |
| `POST` | `/api/hypershell/v1/platform_service_accounts` | Create an account. In client secret mode, return its client secret once |
| `GET` | `/api/hypershell/v1/platform_service_accounts` | List visible accounts |
| `GET` | `/api/hypershell/v1/platform_service_accounts/{id}` | Get one visible account, including its non-secret `connection` object in client secret mode |
| `PATCH` | `/api/hypershell/v1/platform_service_accounts/{id}` | Change `name`, `description`, `cost_center`, or `federated_credentials` |
| `POST` | `/api/hypershell/v1/platform_service_accounts/{id}/regenerate_secret` | Replace the client secret and return the new one once |
| `POST` | `/api/hypershell/v1/platform_service_accounts/{id}/disable` | Stop access-token issuance |
| `POST` | `/api/hypershell/v1/platform_service_accounts/{id}/enable` | Resume access-token issuance |
| `DELETE` | `/api/hypershell/v1/platform_service_accounts/{id}` | Remove the identity |
| `GET` | `/api/hypershell/v1/platform_service_accounts/{id}/gateways` | List the gateways on which the account holds a role |
| `GET` | `/api/hypershell/v1/platform_service_accounts/{id}/owners` | List owners |
| `POST` | `/api/hypershell/v1/platform_service_accounts/{id}/owners` | Add an owner by username (PLAT-PSA-22) |
| `GET` | `/api/hypershell/v1/platform_service_accounts/{id}/owners/directory` | Search the realm directory for people to add as owners (PLAT-PSA-21) |
| `PUT` | `/api/hypershell/v1/platform_service_accounts/{id}/owners/{user_id}` | Add an owner by HyperShell user ID |
| `DELETE` | `/api/hypershell/v1/platform_service_accounts/{id}/owners/{user_id}` | Remove an owner |

The list operation SHALL follow the paging, `search`, `status`, `sort`, and `order` contract of the OpenShellGatewayServiceAccount list (`openshell-gateway-service-accounts.spec.md`, "REST API Contract"). The supported sort fields SHALL be `name`, `status`, and `created_at`. The list SHALL accept a `cost_center` filter that returns only the accounts with that exact cost center. The `search` parameter SHALL match the account name, client ID, and subject. Each list item SHALL contain the owners of the account (PLAT-PSA-20).

The create request SHALL accept these fields in addition to `name`, `description`, and `cost_center`:

| Field | Type | Required | Default | Rule |
| --- | --- | --- | --- | --- |
| `client_secret_enabled` | boolean | No | `true` | `false` creates a federation-only account (PLAT-PSA-23). Fixed after create. |
| `federated_credentials` | array of federated credential objects | No | empty | A non-empty list is accepted only when `client_secret_enabled` is `false` (PLAT-PSA-24). |

Every account representation (create response, get, list item) SHALL carry these fields. Only `federated_credentials` can be changed after create, through `PATCH` (PLAT-PSA-24); the others are read-only:

| Field | Type | Content |
| --- | --- | --- |
| `client_secret_enabled` | boolean | The account's mode |
| `federated_credentials` | array | The federated credentials, ordered by `name`. Empty in client secret mode. At most 20 items. |
| `repository_id` | string, nullable | The importing `Repository` of an imported account; `null` otherwise |
| `repository_url` | string, nullable | The `url` of that `Repository`, read at response time; `null` when `repository_id` is `null` |

A federated credential object SHALL have this form. `provider` is the `name` of a `CIProvider`. `subject` uses the claim matcher of the referenced provider's forge (PLAT-DATA-25):

```json
{
  "name": "fullsend-main",
  "provider": "github-actions",
  "subject": {
    "repository": "openshift-online/hypershell",
    "environment": "fullsend",
    "workflow_ref": "openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main"
  }
}
```

The `connection` object SHALL have this form and SHALL contain no secret. A federation-only account has no `connection` object, because it has no client credentials:

```json
{
  "issuer": "https://keycloak.example.com/realms/hypershell",
  "token_endpoint": "https://keycloak.example.com/realms/hypershell/protocol/openid-connect/token",
  "grant_type": "client_credentials",
  "client_id": "hs-psa-35GtY7ExamplePlatformServiceAccount",
  "management_scope": "hypershell-api-access",
  "access_token_lifetime_seconds": 300
}
```

The name of a gateway's gateway scope SHALL be `hs-gw-` followed by the `client_id` of the Gateway resource's read-only `oidc` object. The `oidc` object SHALL NOT gain a field for it: the object is part of the gateway's reconciled state, and a new field would redeploy every existing gateway.

## Requirements

### Requirement: PLAT-PSA-01 -- Platform-Wide Identity

A PlatformServiceAccount SHALL be a top-level resource with no gateway reference. HyperShell SHALL create one confidential Keycloak service-account client with the `clientId` `hs-psa-{service-account-id}` for each PlatformServiceAccount. PlatformServiceAccounts SHALL NOT share a client or a client secret.

HyperShell SHALL create the account user during the create request. The account user SHALL carry the Keycloak service-account subject as its OIDC subject, and SHALL be marked as a service account so that API responses and audit records distinguish it from a human user.

The service-account client SHALL have `publicClient = false`, `serviceAccountsEnabled = true`, `fullScopeAllowed = false`, and browser login, password grant, device flow, and refresh tokens disabled. Its access-token lifetime SHALL be 300 seconds by default and SHALL NOT exceed 900 seconds.

#### Scenario: PLAT-PSA-01.01 -- Account is created without a gateway

- GIVEN user-a holds `gateway:creator`
- WHEN user-a creates a PlatformServiceAccount named `fleet-bot`
- THEN HyperShell SHALL create one confidential Keycloak client `hs-psa-{id}`
- AND it SHALL create an account user whose subject is that client's service-account user ID
- AND the PlatformServiceAccount SHALL reference no gateway

### Requirement: PLAT-PSA-02 -- Creation Authorization and Starting Permissions

The API SHALL accept a create request from a caller that holds `gateway:creator` or `platform:admin`. It SHALL reject a create request from a PlatformServiceAccount with `403 Forbidden`.

A new PlatformServiceAccount SHALL hold `gateway:creator` and no other role. It SHALL hold no per-gateway RoleBinding. HyperShell SHALL NOT grant `platform:admin`, or any other global role except `gateway:creator`, to a PlatformServiceAccount, and the RoleBinding API SHALL reject such a grant with `403 Forbidden`.

#### Scenario: PLAT-PSA-02.01 -- New account can create a gateway and sees no other

- GIVEN a new PlatformServiceAccount `fleet-bot`
- AND gateway `gw-alpha` exists and `fleet-bot` has no binding on it
- WHEN `fleet-bot` lists gateways with a management token
- THEN the list SHALL NOT contain `gw-alpha`
- AND a create-gateway request from `fleet-bot` SHALL be authorized

#### Scenario: PLAT-PSA-02.02 -- Caller without gateway:creator cannot create an account

- GIVEN user-b holds neither `gateway:creator` nor `platform:admin`
- WHEN user-b creates a PlatformServiceAccount
- THEN the API SHALL return `403 Forbidden`
- AND it SHALL create neither a record nor a Keycloak client

#### Scenario: PLAT-PSA-02.03 -- Platform administration cannot be granted

- GIVEN a `platform:admin` caller
- WHEN the caller grants `platform:admin` to the account user of a PlatformServiceAccount
- THEN the API SHALL return `403 Forbidden`

### Requirement: PLAT-PSA-03 -- One-Time Client Secret Delivery

The create operation SHALL provision and verify the service-account client before it returns `201 Created`. For an account in client secret mode, the response SHALL contain the client secret once, inside a `credential` object that also holds the `connection` fields. For a federation-only account, the response SHALL contain no `credential` object (PLAT-PSA-23). The response SHALL include `Cache-Control: no-store` and `Pragma: no-cache`.

List, get, and every other response except a successful create or regenerate response SHALL omit the client secret. HyperShell SHALL NOT be able to return a client secret that was already delivered.

The client secret MUST NOT enter the PostgreSQL record, a gRPC watch, an event, a Kubernetes object, a work queue, an audit field, a metric label, a trace attribute, or an application log.

The client credentials SHALL stay valid until the client secret is regenerated or the PlatformServiceAccount is disabled or deleted.

#### Scenario: PLAT-PSA-03.01 -- Secret is returned once

- GIVEN user-a creates a PlatformServiceAccount
- WHEN the create request succeeds
- THEN the `201` response SHALL contain `credential.client_secret`
- AND a later GET of the same account SHALL contain no client secret

#### Scenario: PLAT-PSA-03.02 -- Provisioning fails before delivery

- GIVEN Keycloak returns an error while the service-account client is being configured
- WHEN the create request cannot verify the client
- THEN the API SHALL return no client secret
- AND HyperShell SHALL remove or disable every partial Keycloak object

### Requirement: PLAT-PSA-04 -- Client Secret Regeneration

`POST .../regenerate_secret` SHALL make Keycloak generate a new client secret for the same service-account client and SHALL return it once, under the delivery rules of PLAT-PSA-03. The client ID, the subject, the account user, every RoleBinding, and every gateway scope link SHALL stay unchanged.

The previous client secret SHALL stop working when the operation succeeds. An access token issued before the operation MAY remain valid until its `exp`.

The operation SHALL be accepted while the status is `ready`, `degraded`, or `disabled`. Regenerating the secret of a disabled account SHALL leave it disabled. The operation SHALL update `secret_generated_at`.

For a federation-only account the operation SHALL return `409 Conflict` with the code `service_account_federation_only`, SHALL call no Keycloak operation, and SHALL change nothing (PLAT-PSA-23).

#### Scenario: PLAT-PSA-04.01 -- Old secret stops working

- GIVEN a ready PlatformServiceAccount with client secret S1
- WHEN an owner regenerates the client secret and receives S2
- THEN a Client Credentials grant with S1 SHALL fail with `invalid_client` or `unauthorized_client`
- AND a Client Credentials grant with S2 SHALL succeed
- AND the account's gateway roles SHALL be unchanged

### Requirement: PLAT-PSA-05 -- Owners

Each PlatformServiceAccount SHALL have one or more owners. The creator SHALL be the first owner. The owners of an imported account SHALL instead follow its `Repository` registration (PLAT-PSA-27). An owner SHALL be a human user; both add operations (by user ID, and by username under PLAT-PSA-22) SHALL reject an account user as owner with `400 Bad Request`. Adding a user who is already an owner SHALL succeed and SHALL change nothing.

**Owner maximum.** A PlatformServiceAccount SHALL have at most 20 owners. This fixed maximum does not depend on the size of the fleet; it is the bound that lets the account representation carry its owners (PLAT-PSA-20, `standards/platform/api-conventions.spec.md` STD-API-01). Both add operations SHALL refuse to add a user who is not yet an owner when the account already has 20 or more owners, with `409 Conflict` and `service_account_owner_limit`, and SHALL change no owner. Adding a user who is already an owner SHALL still succeed and change nothing when the account is at the maximum. The API SHALL count the owners and add the new owner while it holds the account lock, so that concurrent adds cannot take an account above the maximum.

An account that has more than 20 owners from before the maximum existed SHALL keep all of them. The API SHALL refuse new owners for it until removals take the count below 20. Removal SHALL work as usual.

An owner or a `platform:admin` MAY add or remove owners. The API SHALL reject the removal of the only remaining owner with `409 Conflict` and `service_account_last_owner`.

A PlatformServiceAccount SHALL remain usable when an owner leaves the platform or loses `gateway:creator`. A change in an owner's roles SHALL NOT change the roles of the PlatformServiceAccount.

#### Scenario: PLAT-PSA-05.01 -- Account survives its creator

- GIVEN user-a created `fleet-bot` and added user-b as owner
- WHEN user-a is removed as owner
- THEN `fleet-bot` SHALL stay `ready` with the same client credentials and roles
- AND user-b SHALL be able to manage it

#### Scenario: PLAT-PSA-05.02 -- Last owner cannot be removed

- GIVEN user-a is the only owner of `fleet-bot`
- WHEN user-a removes themself as owner
- THEN the API SHALL return `409 Conflict` with `service_account_last_owner`

#### Scenario: PLAT-PSA-05.03 -- Owner maximum

- GIVEN `fleet-bot` has 20 owners and user-u is not one of them
- WHEN an owner adds user-u as owner by user ID or by username
- THEN the API SHALL return `409 Conflict` with `service_account_owner_limit`
- AND the owners of `fleet-bot` SHALL be unchanged
- AND adding one of the 20 current owners again SHALL succeed and change nothing
- AND after an owner is removed, adding user-u SHALL succeed

### Requirement: PLAT-PSA-06 -- Visibility and Management Authorization

| Caller | List/Get | Update, regenerate, disable, enable, delete, manage owners |
| --- | --- | --- |
| Owner of the account | Yes | Yes |
| `platform:admin` | All accounts | Yes |
| The PlatformServiceAccount itself | Its own record | No |
| Any other caller | No | No |

"Manage owners" covers listing, adding, and removing owners and the owner directory search (PLAT-PSA-21). The `owners` array in the account list (PLAT-PSA-20) follows the List/Get column instead, so every caller who sees an account also sees its owners. "Update" covers adding, changing, and removing federated credentials (PLAT-PSA-24).

For an imported account, the `.hypershell` declaration and the `Repository` registration are the source of the declared fields and the owners. The REST API SHALL refuse a change to them with `409 Conflict` and the code `service_account_managed_by_repository` (PLAT-PSA-27). Disable and enable stay available to the owners and to a `platform:admin`.

The API SHALL return `404 Not Found` for an account that is not visible to the caller. It SHALL apply authorization filters before it calculates pages and totals.

#### Scenario: PLAT-PSA-06.01 -- Account cannot manage itself

- GIVEN `fleet-bot` holds a management token
- WHEN `fleet-bot` requests `regenerate_secret` on its own record
- THEN the API SHALL return `403 Forbidden`

#### Scenario: PLAT-PSA-06.02 -- Non-owner cannot see the account

- GIVEN user-c is neither an owner of `fleet-bot` nor a `platform:admin`
- WHEN user-c gets `fleet-bot` by ID
- THEN the API SHALL return `404 Not Found`

### Requirement: PLAT-PSA-07 -- One Resource Server per Access Token

The service-account client SHALL have no default client scope that adds an audience or a role. An access token requested without a scope SHALL carry no `aud` claim that the management API or a gateway accepts.

The `hypershell-api` audience SHALL come only from the management scope `hypershell-api-access`, linked to the service-account client as an optional client scope. A gateway's audience and OpenShell roles SHALL come only from that gateway's gateway scope, linked as an optional client scope while the PlatformServiceAccount holds a role on that gateway.

A management token SHALL be rejected by every gateway. A gateway token SHALL be rejected by the management API and by every other gateway. The size of an access token SHALL NOT depend on the number of gateways the PlatformServiceAccount can access.

HyperShell SHALL NOT depend on a Keycloak preview or experimental feature for this behavior.

#### Scenario: PLAT-PSA-07.01 -- Token without a scope is accepted nowhere

- GIVEN a ready PlatformServiceAccount with access to `gw-alpha`
- WHEN it performs a Client Credentials grant without a `scope` parameter
- THEN the management API SHALL reject the access token
- AND `gw-alpha` SHALL reject the access token

#### Scenario: PLAT-PSA-07.02 -- Gateway token is limited to one gateway

- GIVEN a ready PlatformServiceAccount with a role on `gw-alpha` and on `gw-beta`
- WHEN it requests an access token with the gateway scope of `gw-alpha`
- THEN the `aud` claim SHALL contain only the `gw-alpha` audience
- AND `hypershell.roles` SHALL contain only its roles on `gw-alpha`
- AND `gw-beta` and the management API SHALL reject the access token

#### Scenario: PLAT-PSA-07.03 -- Management token carries no gateway

- GIVEN a ready PlatformServiceAccount with a role on `gw-alpha`
- WHEN it requests an access token with the scope `hypershell-api-access`
- THEN the `aud` claim SHALL contain `hypershell-api` and no gateway audience
- AND `gw-alpha` SHALL reject the access token

### Requirement: PLAT-PSA-08 -- Management API Access as a User

The management API SHALL authorize a management token through the account user and its RoleBindings, by the same rules as for a human user (`security/rbac-enforcement.spec.md`). A gateway created by a PlatformServiceAccount SHALL have the account user as its first `gateway:owner`.

#### Scenario: PLAT-PSA-08.01 -- Account creates and owns a gateway

- GIVEN a ready PlatformServiceAccount `fleet-bot`
- WHEN `fleet-bot` creates gateway `gw-auto` with a management token
- THEN `gw-auto` SHALL have a `gateway:owner` binding for the account user of `fleet-bot`
- AND `fleet-bot` SHALL be able to read, update, and delete `gw-auto`

#### Scenario: PLAT-PSA-08.02 -- Gateway shows the account as its creator

- GIVEN `fleet-bot` created `gw-auto` and is still its oldest owner
- WHEN any caller who can access `gw-auto` reads it
- THEN `created_by` SHALL be `fleet-bot`
- AND `created_by_service_account_id` SHALL be the ID of `fleet-bot` (`data-model.spec.md`, PLAT-DATA-36)

### Requirement: PLAT-PSA-09 -- Gateway Access Grants and the Gateway Scope

The gateway access facade (`gateway-access-management.spec.md`) SHALL accept the account user of a PlatformServiceAccount as the subject of a grant, role change, or revoke, under the same authorization and last-owner rules as for a human user. The grant request SHALL identify the subject by PlatformServiceAccount ID. An access list entry for an account user SHALL carry `service_account_id` as the marker that identifies it as a service account, the current account name as `name`, and the account's client ID as `client_id` (GTW-ACC-03). A caller who can manage access on a gateway SHALL be able to find any PlatformServiceAccount by its exact client ID before a grant (GTW-ACC-16).

Every display of an account name in gateway access lists and in "Created by" (`data-model.spec.md`, PLAT-DATA-36) SHALL read the current `name` from the PlatformServiceAccount record. A rename SHALL change no field of the account user record.

When an account user holds a role on a gateway, the control plane SHALL:

1. Ensure the gateway scope `hs-gw-{gateway client ID}` exists. The scope SHALL contain an audience mapper for the gateway client, a client-role mapper that writes the gateway client roles to `hypershell.roles`, and role scope mappings for `openshell-user` and `openshell-admin` of the gateway client only.
2. Link the gateway scope to the service-account client as an optional client scope.
3. Assign the gateway client roles to the Keycloak service-account user according to the role mapping in `gateway-access-management.spec.md` (GTW-ACC-02).

When the account user's last role on a gateway is removed, the control plane SHALL remove the role assignment and unlink the gateway scope from the service-account client. When a gateway is deleted, the control plane SHALL delete its gateway scope.

The control plane SHALL treat these Keycloak objects as desired state and SHALL converge them on every reconciliation.

#### Scenario: PLAT-PSA-09.01 -- Granted account works inside the gateway

- GIVEN user-a owns `gw-alpha`
- WHEN user-a grants `gateway:admin` on `gw-alpha` to `fleet-bot`
- THEN `fleet-bot` SHALL obtain a gateway token for `gw-alpha` whose `hypershell.roles` contains `openshell-admin` and `openshell-user`
- AND `gw-alpha` SHALL accept that token

#### Scenario: PLAT-PSA-09.02 -- Revoked account loses the gateway

- GIVEN `fleet-bot` holds `gateway:viewer` on `gw-alpha`
- WHEN an owner revokes that access
- THEN a Client Credentials grant with the gateway scope of `gw-alpha` SHALL return no `gw-alpha` audience and no `gw-alpha` role
- AND a gateway token issued earlier MAY remain valid only until its `exp`

#### Scenario: PLAT-PSA-09.03 -- Account that created a gateway works inside it

- GIVEN `fleet-bot` created `gw-auto`
- WHEN the gateway's Keycloak client is provisioned
- THEN `fleet-bot` SHALL obtain a gateway token for `gw-auto` that contains `openshell-admin`

### Requirement: PLAT-PSA-10 -- Default Workspace Membership

A PlatformServiceAccount granted the gateway `user` tier (`gateway:viewer`) SHALL be an eligible identity for the one-shot default-workspace bootstrap, under the same rules, opt-out, and failure behavior as an eligible human user (`default-workspace-membership-bootstrap.spec.md`). The bootstrap SHALL use the Keycloak service-account subject as the member subject.

#### Scenario: PLAT-PSA-10.01 -- User-tier grant adds the account to the default workspace

- GIVEN `gw-alpha` has a ready gateway bootstrap admin
- WHEN an owner grants `gateway:viewer` on `gw-alpha` to `fleet-bot` without opting out
- THEN HyperShell SHALL add the subject of `fleet-bot` to the `default` workspace of `gw-alpha`
- AND `fleet-bot` SHALL be able to list sandboxes in the `default` workspace with a gateway token

### Requirement: PLAT-PSA-11 -- Delegation Limits

A PlatformServiceAccount MAY grant, change, and revoke gateway access for users and for other PlatformServiceAccounts where its own gateway role permits it.

The API SHALL reject, with `403 Forbidden`, a request from a PlatformServiceAccount to create a PlatformServiceAccount or an OpenShellGatewayServiceAccount.

#### Scenario: PLAT-PSA-11.01 -- Account hands a gateway to a user

- GIVEN `fleet-bot` owns `gw-auto`
- WHEN `fleet-bot` grants `gateway:owner` on `gw-auto` to user-a
- THEN the grant SHALL succeed

#### Scenario: PLAT-PSA-11.02 -- Account cannot create a gateway service account

- GIVEN `fleet-bot` owns `gw-auto`
- WHEN `fleet-bot` creates an OpenShellGatewayServiceAccount on `gw-auto`
- THEN the API SHALL return `403 Forbidden`

### Requirement: PLAT-PSA-12 -- Disable and Enable

`POST .../disable` SHALL disable the service-account client and then set the status `disabled`. A disabled PlatformServiceAccount SHALL obtain no access token, neither by Client Credentials nor as a federated token through the CI token broker (PLAT-PSA-25). Its RoleBindings, gateway ownership, gateway scope links, client secret, and federated credentials SHALL stay unchanged.

`POST .../enable` SHALL enable the service-account client and restore the status `ready`. The same client secret SHALL work again.

Both operations SHALL be idempotent. The API SHALL persist the request before it calls Keycloak. It SHALL return `200` after it observes the requested client state, or `202 Accepted` while convergence is pending, and background reconciliation SHALL complete the operation. The management API SHALL refuse every request of a disabled, deleting, or deleted PlatformServiceAccount with `403 Forbidden`, even while an access token issued earlier has not reached its `exp`. A gateway verifies a gateway token without the management API, so a gateway token issued before a disable MAY remain valid on its gateway until its `exp`.

#### Scenario: PLAT-PSA-12.01 -- Disabled account obtains no token

- GIVEN a ready PlatformServiceAccount
- WHEN an owner disables it
- THEN every Client Credentials grant SHALL fail
- AND its gateway bindings SHALL be unchanged

#### Scenario: PLAT-PSA-12.02 -- Enabled account resumes with the same secret

- GIVEN a disabled PlatformServiceAccount
- WHEN an owner enables it
- THEN a Client Credentials grant with the unchanged client secret SHALL succeed

#### Scenario: PLAT-PSA-12.03 -- Earlier management token is refused at once

- GIVEN a PlatformServiceAccount that holds an unexpired management token
- WHEN an owner disables or deletes the account
- THEN the management API SHALL answer the next request with that token with `403 Forbidden`

#### Scenario: PLAT-PSA-12.04 -- Disabled federation-only account gets no federated token

- GIVEN a ready federation-only account `fullsend-hosted` with a federated credential that matches a CI run
- WHEN an owner disables `fullsend-hosted`
- AND the next CI run requests a token for `fullsend-hosted` from the CI token broker
- THEN the broker SHALL return `403 Forbidden`
- AND it SHALL NOT call Keycloak for that request

### Requirement: PLAT-PSA-13 -- Deletion and Sole Gateway Ownership

The API SHALL reject the deletion of a PlatformServiceAccount whose account user is the only `gateway:owner` of one or more gateways. The response SHALL be `409 Conflict` with the code `service_account_sole_gateway_owner`.

The 409 body SHALL use the same split between visible and hidden gateways as the account gateways list (PLAT-PSA-19). In addition to `code` and `reason`, it SHALL contain:

| Field | Type | Content |
| --- | --- | --- |
| `gateway_ids` | array of strings | The IDs of the solely owned gateways that the caller can access, sorted by gateway ID. Empty when the caller can access none of them. |
| `hidden_count` | integer | The number of solely owned gateways that the caller cannot access. `0` when there are none. |

The `reason` text SHALL name no gateway that the caller cannot access. A client SHALL be able to show the refusal from `gateway_ids` and `hidden_count` alone, without parsing `reason`.

A REST delete of an imported account SHALL return `409 Conflict` with `service_account_managed_by_repository`; the import prunes it when its declaration is removed (PLAT-PSA-27). The prune SHALL apply the sole-ownership refusal above: an imported account that is the only owner of a gateway SHALL stay in place, and the import SHALL report the refusal for that account.

An accepted deletion SHALL disable the service-account client, remove every RoleBinding of the account user, delete the service-account client and its service-account user, and soft-delete the PlatformServiceAccount record. HyperShell SHALL keep the account user record so that audit records and historical billing attribution stay resolvable. The API SHALL return `204` after it observes that the client is absent, or `202 Accepted` with status `deleting` while removal is pending.

#### Scenario: PLAT-PSA-13.01 -- Sole owner cannot be deleted

- GIVEN `fleet-bot` is the only owner of `gw-auto`
- WHEN an owner deletes `fleet-bot`
- THEN the API SHALL return `409 Conflict` with `service_account_sole_gateway_owner`
- AND `gateway_ids` SHALL contain the ID of `gw-auto` when the caller can access `gw-auto`

#### Scenario: PLAT-PSA-13.02 -- Deletion succeeds after ownership is shared

- GIVEN `fleet-bot` owns `gw-auto` and user-a is also an owner of `gw-auto`
- WHEN an owner deletes `fleet-bot`
- THEN HyperShell SHALL remove its bindings and its Keycloak client
- AND `gw-auto` SHALL keep user-a as owner

#### Scenario: PLAT-PSA-13.03 -- Refusal counts the gateways the caller cannot access

- GIVEN `fleet-bot` is the only owner of `gw-auto` and of `gw-ci`
- AND user-a owns `fleet-bot`, holds `gateway:viewer` on `gw-auto`, holds no role on `gw-ci`, and is not a `platform:admin`
- WHEN user-a deletes `fleet-bot`
- THEN the API SHALL return `409 Conflict` with `service_account_sole_gateway_owner`
- AND `gateway_ids` SHALL contain only the ID of `gw-auto`
- AND `hidden_count` SHALL be `1`
- AND no field of the response, including `reason`, SHALL contain the ID or name of `gw-ci`

#### Scenario: PLAT-PSA-13.04 -- Platform admin sees every blocking gateway

- GIVEN `fleet-bot` is the only owner of `gw-auto` and of `gw-ci`
- WHEN a `platform:admin` deletes `fleet-bot`
- THEN `gateway_ids` SHALL contain the IDs of `gw-auto` and `gw-ci`
- AND `hidden_count` SHALL be `0`

### Requirement: PLAT-PSA-14 -- Billing Attribution

A gateway created by a PlatformServiceAccount SHALL have that PlatformServiceAccount as its billing owner. Cost views and the billing-owner metric SHALL show the PlatformServiceAccount name.

The create request SHALL accept an optional `cost_center`. An owner or a `platform:admin` SHALL be able to set, change, or clear it with `PATCH`. A value that breaks the format rule in "Data Model" SHALL return `400 Bad Request`. The PlatformServiceAccount itself SHALL NOT be able to change its cost center (PLAT-PSA-06).

The API server SHALL expose the gauge `hypershell_platform_service_account_info` on its Prometheus `/metrics` endpoint, with value `1` and the labels `owner_id` and `cost_center`. It SHALL emit one series for each PlatformServiceAccount that is not deleted and has a cost center. `owner_id` SHALL be the account user's ID, so that a consumer can join this metric to `hypershell_gateway_billing_owner_info` (`api-server-observability.spec.md`, API-OBS-12) on `owner_id`. The metric SHALL NOT carry the account name.

The API server SHALL read the cost centers from the database on every scrape. A change of cost center SHALL apply to costs from the next scrape on. HyperShell SHALL NOT rewrite the attribution of past costs. The costs of an account with no cost center SHALL stay attributed to the account only.

#### Scenario: PLAT-PSA-14.01 -- Costs show under the account

- GIVEN `fleet-bot` created `gw-auto`
- WHEN the billing owner of `gw-auto` is reported
- THEN it SHALL be `fleet-bot`

#### Scenario: PLAT-PSA-14.02 -- Gateway cost is joined to the cost center

- GIVEN `fleet-bot` has the cost center `cc-1042` and is the billing owner of `gw-auto`
- WHEN the metrics endpoint is scraped
- THEN it SHALL contain `hypershell_platform_service_account_info{owner_id="<fleet-bot user ID>",cost_center="cc-1042"} 1`
- AND the `owner_id` SHALL equal the `owner_id` of the `hypershell_gateway_billing_owner_info` series of `gw-auto`

#### Scenario: PLAT-PSA-14.03 -- Owner changes the cost center

- GIVEN `fleet-bot` has the cost center `cc-1042`
- WHEN an owner sets its cost center to `cc-2000`
- THEN the next scrape SHALL report `cost_center="cc-2000"` for `fleet-bot`
- AND it SHALL report no series with `cost_center="cc-1042"` for `fleet-bot`

#### Scenario: PLAT-PSA-14.04 -- Invalid cost center is rejected

- GIVEN an owner of `fleet-bot`
- WHEN the owner sets the cost center to `cc 1042/eu`
- THEN the API SHALL return `400 Bad Request`
- AND the stored cost center SHALL NOT change

### Requirement: PLAT-PSA-19 -- Account Gateways

`GET /api/hypershell/v1/platform_service_accounts/{id}/gateways` SHALL list the gateways on which the account user holds a live per-gateway role (`gateway:owner`, `gateway:admin`, or `gateway:viewer`). A gateway that is soft-deleted SHALL NOT appear and SHALL NOT be counted.

**Authorization.** The endpoint SHALL use the visibility rule of a get of the same account (PLAT-PSA-06): an owner, a `platform:admin`, and the PlatformServiceAccount itself may call it. Every other caller SHALL receive `404 Not Found`.

**Visible and hidden gateways.** A gateway is visible to the caller when the caller can access it under the gateway visibility rule (`security/rbac-enforcement.spec.md`; `web-console/architecture.spec.md`, WEB-API-01): the caller holds a live `gateway:owner`, `gateway:admin`, or `gateway:viewer` binding on it, or holds `platform:admin`. The response SHALL contain an item for each visible gateway. It SHALL report each other gateway only in `hidden_count`, and SHALL disclose no ID, name, role, or ownership detail of a hidden gateway. A `platform:admin` therefore receives every gateway and `hidden_count` `0`. The PlatformServiceAccount itself holds a role on each listed gateway, so it also receives every gateway.

**Query parameters.**

| Parameter | Accepted values | Default | Effect |
| --- | --- | --- | --- |
| `page` | Integer, 1 or more | `1` | Page of visible items to return |
| `size` | Integer, 1 to 100 | `20` | Number of visible items per page |
| `sole_owner` | `true` or `false` | `false` | When `true`, only gateways on which the account user is the only owner are returned and counted |

The API SHALL return `400 Bad Request` for a value outside the accepted values. The API SHALL apply the authorization split and the `sole_owner` filter before it calculates pages, `total`, and `hidden_count`. Items SHALL be ordered by gateway name ascending, then by gateway ID ascending.

**Response.**

| Field | Type | Content |
| --- | --- | --- |
| `page` | integer | The returned page |
| `size` | integer | The page size used |
| `total` | integer | The number of visible gateways that match the filter |
| `hidden_count` | integer | The number of gateways that match the filter and are not visible to the caller |
| `items[].id` | string | The gateway ID |
| `items[].name` | string | The gateway name |
| `items[].role` | `owner`, `admin`, or `user` | The account's role on the gateway, in the vocabulary of the gateway access list (`gateway-access-management.spec.md`) |
| `items[].sole_owner` | boolean | `true` when the account user holds `gateway:owner` and no other live user holds `gateway:owner` on the gateway |

`sole_owner` SHALL use the same rule as the deletion refusal (PLAT-PSA-13). For a given account and caller, the set of gateways with `sole_owner` `true` plus the hidden count under `sole_owner=true` SHALL match the `gateway_ids` and `hidden_count` of a deletion refusal made at the same moment.

The endpoint SHALL change nothing. It SHALL be available while the account has any status except deleted.

#### Scenario: PLAT-PSA-19.01 -- Owner sees the gateways they can access

- GIVEN `fleet-bot` owns `gw-auto` and holds `gateway:viewer` on `gw-alpha` and on `gw-beta`
- AND user-a owns `fleet-bot`, holds `gateway:admin` on `gw-alpha`, holds no role on `gw-auto` or `gw-beta`, and is not a `platform:admin`
- WHEN user-a lists the gateways of `fleet-bot`
- THEN `items` SHALL contain only `gw-alpha`, with its ID, its name, and role `user`
- AND `total` SHALL be `1`
- AND `hidden_count` SHALL be `2`
- AND the response SHALL contain no ID or name of `gw-auto` or `gw-beta`

#### Scenario: PLAT-PSA-19.02 -- Platform admin sees every gateway

- GIVEN `fleet-bot` holds a role on `gw-auto`, `gw-alpha`, and `gw-beta`
- WHEN a `platform:admin` lists the gateways of `fleet-bot`
- THEN `items` SHALL contain all three gateways
- AND `hidden_count` SHALL be `0`

#### Scenario: PLAT-PSA-19.03 -- Sole ownership is flagged

- GIVEN `fleet-bot` is the only owner of `gw-auto`
- AND `fleet-bot` and user-b are both owners of `gw-shared`
- WHEN a `platform:admin` lists the gateways of `fleet-bot`
- THEN the `gw-auto` item SHALL have role `owner` and `sole_owner` `true`
- AND the `gw-shared` item SHALL have role `owner` and `sole_owner` `false`

#### Scenario: PLAT-PSA-19.04 -- The sole-owner filter counts hidden gateways

- GIVEN `fleet-bot` is the only owner of `gw-auto` and of `gw-ci`, and holds `gateway:viewer` on `gw-alpha`
- AND user-a owns `fleet-bot`, holds `gateway:viewer` on `gw-auto`, and holds no role on `gw-ci` or `gw-alpha`
- WHEN user-a lists the gateways of `fleet-bot` with `sole_owner=true`
- THEN `items` SHALL contain only `gw-auto`
- AND `hidden_count` SHALL be `1`

#### Scenario: PLAT-PSA-19.05 -- Caller who cannot read the account

- GIVEN user-c is neither an owner of `fleet-bot` nor a `platform:admin`
- AND user-c owns a gateway on which `fleet-bot` holds a role
- WHEN user-c lists the gateways of `fleet-bot`
- THEN the API SHALL return `404 Not Found`

#### Scenario: PLAT-PSA-19.06 -- Account without gateways

- GIVEN a new PlatformServiceAccount `fleet-bot` with no per-gateway role
- WHEN an owner lists its gateways
- THEN `items` SHALL be empty, `total` SHALL be `0`, and `hidden_count` SHALL be `0`

### Requirement: PLAT-PSA-20 -- Owner Details

The API SHALL describe each owner with this owner object:

| Field | Type | Content |
| --- | --- | --- |
| `user_id` | string | The HyperShell user ID of the owner |
| `username` | string | The `username` of the owner's user record |
| `name` | string, nullable | The display name of the owner's user record. `null` when the record has none |
| `email` | string, nullable | The email of the owner's user record. `null` when the record has none |
| `created_at` | date-time | When the user became an owner |

The owners list (`GET .../{id}/owners`), both add operations, and the `owners` array of each account list item SHALL use this object. A caller SHALL NOT need the users inventory (`registered-users.spec.md`), which only a `platform:admin` can read, to show the name of an owner.

Owners SHALL be ordered by `created_at` ascending, then by `user_id` ascending, so the creator comes first while it is still an owner.

**Owners in the account list.** Each item of `GET /api/hypershell/v1/platform_service_accounts` SHALL contain an `owners` array with the current owners of that account, in the owner order above. The array SHALL hold at most 20 owners, the owner maximum of PLAT-PSA-05, and the server SHALL enforce this length when it builds the response. When an account has more than 20 owners from before the maximum existed, the array SHALL hold the first 20 in owner order, and the owners list (`GET .../{id}/owners`) SHALL still return every owner. The array SHALL be present for every caller who can see the item (PLAT-PSA-06). The API SHALL load the owners of all items on a page together: the number of database queries for one list request SHALL NOT grow with the page size. The `owners` array SHALL NOT change paging, `total`, `search`, filters, or sort. The single-account response (`GET .../platform_service_accounts/{id}`) SHALL contain the same `owners` array, so the list item and the Get response share one schema.

Owner `name` and `email` are always present and are `null` when absent, unlike the directory candidates (GTW-ACC-09), which omit absent fields. This is intentional: the owner object reflects a stored user record with fixed columns, while a candidate reflects whatever the directory returns.

#### Scenario: PLAT-PSA-20.01 -- Owner sees the names of the other owners

- GIVEN user-a and user-b own `fleet-bot`
- AND user-a is not a `platform:admin`
- WHEN user-a lists the owners of `fleet-bot`
- THEN each owner object SHALL contain `user_id`, `username`, `name`, `email`, and `created_at`
- AND the owner object of user-b SHALL contain the username, name, and email of user-b

#### Scenario: PLAT-PSA-20.02 -- Account list carries owners for an owner

- GIVEN user-a owns `fleet-bot` and `ci-bot`, and user-b also owns `ci-bot`
- WHEN user-a lists PlatformServiceAccounts
- THEN the `fleet-bot` item SHALL have one owner, user-a
- AND the `ci-bot` item SHALL have two owners, user-a and user-b, each with username, name, and email

#### Scenario: PLAT-PSA-20.03 -- Account list carries owners for a platform admin

- GIVEN `fleet-bot` is owned by user-a and `ci-bot` is owned by user-b
- WHEN a `platform:admin` who owns neither account lists PlatformServiceAccounts
- THEN each item SHALL contain its owners
- AND for an account with at most 20 owners, the owners SHALL be the same as the owners list of that account returns

#### Scenario: PLAT-PSA-20.04 -- Owner without a display name

- GIVEN user-b owns `fleet-bot` and the user record of user-b has no name and no email
- WHEN an owner lists the owners of `fleet-bot`
- THEN the owner object of user-b SHALL contain its `username`
- AND `name` and `email` SHALL be `null`

#### Scenario: PLAT-PSA-20.05 -- The account representation carries at most 20 owners

- GIVEN `fleet-bot` has 23 owners from before the owner maximum existed
- WHEN a caller lists PlatformServiceAccounts or gets `fleet-bot`
- THEN the `owners` array of `fleet-bot` SHALL hold the first 20 owners in owner order
- AND the owners list of `fleet-bot` SHALL return all 23 owners

### Requirement: PLAT-PSA-21 -- Owner Directory Search

`GET /api/hypershell/v1/platform_service_accounts/{id}/owners/directory?search=` SHALL return people from the configured Keycloak realm who can be added as owners.

The endpoint SHALL return the same candidates, in the same shape (`username`, `name`, `email`, `subject`), as the gateway directory search (`gateway-access-management.spec.md`, GTW-ACC-09). It SHALL read the same control-plane directory projection, apply the search term server-side as a literal, cap the results in the same way, and include realm users who have never signed in to HyperShell. When the directory is not available, it SHALL return `503 Service Unavailable`. The endpoint SHALL change nothing.

**Authorization.** The endpoint SHALL use the "manage owners" authorization of PLAT-PSA-06: an owner of the account and a `platform:admin` may call it. The PlatformServiceAccount itself SHALL receive `403 Forbidden`. A caller who cannot see the account SHALL receive `404 Not Found`. A caller's gateway roles SHALL NOT grant access to this endpoint.

#### Scenario: PLAT-PSA-21.01 -- Owner finds a person who never signed in

- GIVEN realm user `dana` has no HyperShell user record
- AND the control plane has refreshed the directory projection
- WHEN an owner of `fleet-bot` searches the owner directory of `fleet-bot` for `da`
- THEN the response SHALL contain a candidate for `dana` with `username` and `name`

#### Scenario: PLAT-PSA-21.02 -- Platform admin may search

- GIVEN a `platform:admin` who does not own `fleet-bot`
- WHEN the caller searches the owner directory of `fleet-bot`
- THEN the response SHALL be `200 OK` with candidates

#### Scenario: PLAT-PSA-21.03 -- Non-owner cannot search

- GIVEN user-c is neither an owner of `fleet-bot` nor a `platform:admin`
- AND user-c holds `gateway:owner` on a gateway
- WHEN user-c searches the owner directory of `fleet-bot`
- THEN the response SHALL be `404 Not Found`

#### Scenario: PLAT-PSA-21.04 -- Account cannot search its own owner directory

- GIVEN `fleet-bot` holds a management token
- WHEN `fleet-bot` searches its own owner directory
- THEN the response SHALL be `403 Forbidden`

### Requirement: PLAT-PSA-22 -- Add an Owner by Username

`POST /api/hypershell/v1/platform_service_accounts/{id}/owners` SHALL add an owner identified by a realm username. The request body SHALL be `{"username": "<username>"}`. The API SHALL reject a body with a missing or empty `username`, or with any other field, with `400 Bad Request`. Authorization SHALL be the "manage owners" authorization of PLAT-PSA-06, with the same `403` and `404` outcomes as PLAT-PSA-21.

The API SHALL process an authorized request in this order:

1. Reject the request with `400 Bad Request` when the username belongs to the account user of any PlatformServiceAccount (PLAT-PSA-05): the username of an existing account user record, or any username that `rbac.IsPlatformServiceAccountUsername` recognizes (the `service-account-hs-psa-` prefix). This check SHALL run before the directory lookup, because the realm directory holds no service-account users and would otherwise return `404`.
2. Resolve the username against the Keycloak realm directory, with the same re-validation at request time as a gateway grant (`gateway-access-management.spec.md`, GTW-ACC-04 and GTW-ACC-09). An unknown username SHALL return `404 Not Found` with a message that the person must exist in the realm. When the directory is not available, the API SHALL return `503 Service Unavailable`.
3. Refuse the request with `409 Conflict` and `service_account_owner_limit` when the person is not yet an owner and the account is at the owner maximum (PLAT-PSA-05).
4. When the person has no HyperShell user record, create one from the directory record with the upsert keyed on `username` that a gateway grant uses (GTW-ACC-04). The public users API SHALL stay read-only (`registered-users.spec.md`).
5. Add the user as an owner while the API holds the account lock, and check the owner maximum again there. When a concurrent add has filled the last place, the API SHALL return `409 Conflict` with `service_account_owner_limit`.

The API SHALL take the account lock after step 4, because the upsert may take the user profile lock that the request authorizer also takes first; taking the two locks in one order prevents a deadlock. A rejected request SHALL create or change no user record and no owner: when step 5 refuses the add, the API SHALL roll back the user record of step 4 with the request. The response SHALL be `201 Created` with the owner object (PLAT-PSA-20) when the user became an owner, and `200 OK` with the existing owner object when the user was already an owner.

`PUT .../owners/{user_id}` SHALL stay available for callers who already know the HyperShell user ID.

#### Scenario: PLAT-PSA-22.01 -- Add a person who never signed in

- GIVEN realm user `dana` has no HyperShell user record
- WHEN an owner of `fleet-bot` adds the owner `{"username": "dana"}`
- THEN the API SHALL create a user record for `dana` from the directory
- AND the response SHALL be `201 Created` with an owner object that contains the username, name, and email of `dana`
- AND `dana` SHALL be able to manage `fleet-bot`

#### Scenario: PLAT-PSA-22.02 -- Add an existing owner

- GIVEN user-b already owns `fleet-bot`
- WHEN an owner adds the owner `{"username": "<user-b username>"}`
- THEN the response SHALL be `200 OK` with the owner object of user-b
- AND the owners and their `created_at` values SHALL be unchanged

#### Scenario: PLAT-PSA-22.03 -- A service account cannot become an owner

- GIVEN `ci-bot` is a PlatformServiceAccount
- WHEN an owner of `fleet-bot` adds the owner whose username is the username of the account user of `ci-bot`
- THEN the response SHALL be `400 Bad Request`
- AND the owners of `fleet-bot` and the account user record of `ci-bot` SHALL be unchanged

#### Scenario: PLAT-PSA-22.04 -- Unknown username

- GIVEN `ghost` is not a user in the Keycloak realm
- WHEN an owner of `fleet-bot` adds the owner `{"username": "ghost"}`
- THEN the response SHALL be `404 Not Found`
- AND no user record and no owner SHALL be created

### Requirement: PLAT-PSA-23 -- Federation-Only Mode

The create request SHALL accept the optional boolean `client_secret_enabled`. When it is omitted, it SHALL be `true` (client secret mode). When it is `false`, the account SHALL be federation-only.

The mode SHALL be fixed at create. A `PATCH` that sets `client_secret_enabled` to a value other than the stored value SHALL return `409 Conflict` with the code `service_account_mode_immutable` and SHALL change nothing. A `PATCH` that resends the stored value SHALL be accepted and SHALL change nothing.

For a federation-only account, HyperShell SHALL:

1. Return no client secret, at create or later. The create response SHALL contain no `credential` object, and no response SHALL contain a `connection` object.
2. Refuse `regenerate_secret` with `409 Conflict` and `service_account_federation_only` (PLAT-PSA-04).
3. Keep `secret_generated_at` `null`.
4. Still create the confidential service-account client and the account user of PLAT-PSA-01, so that the account has a stable subject, RoleBindings, and gateway scope links.
5. Configure the service-account client so that no Client Credentials grant with a client secret succeeds for it. The CI token broker is the only way to obtain a token for the account (PLAT-PSA-25).

An account in client secret mode SHALL have no federated credentials. A create or `PATCH` that sets a non-empty `federated_credentials` list on such an account SHALL return `400 Bad Request` with the code `service_account_federation_requires_federation_only` and SHALL change nothing.

#### Scenario: PLAT-PSA-23.01 -- Federation-only account is created without a secret

- GIVEN user-a holds `gateway:creator`
- WHEN user-a creates the account `ci-bot` with `client_secret_enabled` `false`
- THEN the `201` response SHALL contain no `credential` object and no `connection` object
- AND `client_secret_enabled` SHALL be `false` and `secret_generated_at` SHALL be `null`
- AND a Client Credentials grant for the service-account client of `ci-bot` SHALL fail

#### Scenario: PLAT-PSA-23.02 -- Federation-only account has no secret to regenerate

- GIVEN the federation-only account `ci-bot`
- WHEN an owner requests `regenerate_secret`
- THEN the API SHALL return `409 Conflict` with `service_account_federation_only`
- AND no client secret SHALL be returned

#### Scenario: PLAT-PSA-23.03 -- The mode cannot change

- GIVEN `fleet-bot` is in client secret mode
- WHEN an owner patches `fleet-bot` with `client_secret_enabled` `false`
- THEN the API SHALL return `409 Conflict` with `service_account_mode_immutable`
- AND the client secret of `fleet-bot` SHALL keep working

#### Scenario: PLAT-PSA-23.04 -- Client secret account cannot have federated credentials

- GIVEN `fleet-bot` is in client secret mode
- WHEN an owner patches `fleet-bot` with one federated credential
- THEN the API SHALL return `400 Bad Request` with `service_account_federation_requires_federation_only`
- AND `fleet-bot` SHALL have no federated credentials

### Requirement: PLAT-PSA-24 -- Federated Credentials

A federation-only account SHALL hold zero to 20 federated credentials in `federated_credentials`. Each federated credential SHALL have these fields:

| Field | Type | Required | Rule |
| --- | --- | --- | --- |
| `name` | string | Yes | 1 to 63 characters: lowercase ASCII letters, digits, and `-`; starts with a letter; ends with a letter or digit. Unique within the account. |
| `provider` | string | Yes | The `name` of an existing `CIProvider` (PLAT-DATA-24). The trusted issuer and the required token audience come from that `CIProvider`. |
| `subject` | object | Yes | The claim matcher of the provider's `forge`, with the same required and optional keys as `CITrust.subject` (PLAT-DATA-25). |

The API SHALL validate the whole list on create and on `PATCH`. It SHALL return `400 Bad Request` and change nothing when the list has more than 20 entries, when two entries share a name, when `provider` names no `CIProvider`, when `subject` lacks the forge's required key or has an empty value, or when `subject` has a key that the forge does not define (for example `workflow_ref` for a `gitlab` provider).

`PATCH` with `federated_credentials` SHALL replace the whole list. A `PATCH` that omits the field SHALL leave the list unchanged. An empty list SHALL be accepted; the account then gets no federated token.

Adding, changing, and removing federated credentials SHALL use the "Update" authorization of PLAT-PSA-06: an owner or a `platform:admin` may do it, and the account itself SHALL receive `403 Forbidden`. For an imported account the REST API SHALL return `409 Conflict` with `service_account_managed_by_repository` (PLAT-PSA-27).

A change SHALL apply from the next broker request. A federated token issued earlier MAY remain valid until its `exp`.

A CI token matches a federated credential under the claim matching rule of PLAT-DATA-25. A `CIProvider` that a federated credential references SHALL NOT be deletable (`ci-trust-ext-api.spec.md`, PLAT-CITR-05).

#### Scenario: PLAT-PSA-24.01 -- Owner adds a federated credential

- GIVEN user-a owns the federation-only account `ci-bot`
- AND the `CIProvider` `github-actions` has `forge` `github`
- WHEN user-a patches `ci-bot` with a credential `main` for `github-actions` and the subject `repository: acme/app`, `ref: refs/heads/main`
- THEN the response SHALL list that credential
- AND a CI token of `acme/app` on `refs/heads/main` SHALL match it

#### Scenario: PLAT-PSA-24.02 -- Account cannot change its own credentials

- GIVEN `ci-bot` holds a management token
- WHEN `ci-bot` patches its own `federated_credentials`
- THEN the API SHALL return `403 Forbidden`

#### Scenario: PLAT-PSA-24.03 -- Subject key from another forge is rejected

- GIVEN the `CIProvider` `gitlab-cee` has `forge` `gitlab`
- WHEN an owner adds a credential for `gitlab-cee` whose subject sets `workflow_ref`
- THEN the API SHALL return `400 Bad Request`
- AND the federated credentials SHALL be unchanged

#### Scenario: PLAT-PSA-24.04 -- At most 20 federated credentials

- GIVEN a federation-only account
- WHEN an owner patches it with 21 federated credentials
- THEN the API SHALL return `400 Bad Request`
- AND the federated credentials SHALL be unchanged

### Requirement: PLAT-PSA-25 -- Federated Tokens

The CI token broker (`ci-trust-ext-api.spec.md`, PLAT-CITR-17) SHALL issue a federated token for a PlatformServiceAccount only when all of these hold:

1. The request names the account in `service_account`, and the account is not deleted.
2. The account is federation-only, its status is `ready` or `degraded`, and no disable is recorded for it (`disabled_at` is `null`). A disable therefore stops federated tokens as soon as the API accepts it, before Keycloak converges (PLAT-PSA-12).
3. The CI token passes verification against the request's `CIProvider` (PLAT-CITR-17).
4. The CI token matches at least one federated credential of the account whose `provider` is the request's `CIProvider`.
5. The requested `audience` is `hypershell-api`, or it is the ID of a gateway on which the account user holds a live role.

When any condition fails, the broker SHALL refuse the request as PLAT-CITR-17 defines and SHALL NOT call Keycloak.

A federated token SHALL have the same subject, the same account user, the same audience, the same roles, and the same lifetime limit as a Client Credentials token of the same account requested with the matching scope (PLAT-PSA-01, PLAT-PSA-07). For `audience` `hypershell-api` it SHALL be a management token. For a gateway ID it SHALL be a gateway token for that gateway only. The management API SHALL authorize a federated management token through the account user, exactly as PLAT-PSA-08 defines, so a gateway that a CI run creates with it has the account user as its first `gateway:owner` and shows the account as its creator (PLAT-DATA-36).

Every federated token for one account SHALL carry the account's subject, whatever the subject claim of the CI token. Obtaining a federated token SHALL NOT create a Keycloak user.

The API server SHALL obtain federated tokens from Keycloak with a credential that only the API server holds, in-cluster. That credential SHALL follow the handling rules of PLAT-PSA-03: it SHALL NOT be returned by any API, and it SHALL NOT enter the PostgreSQL record, an event, a log, a metric label, or a trace attribute. The API server SHALL NOT hold the Keycloak administrator credential for this purpose.

The control plane SHALL realize, as desired state that it converges on every reconciliation, the Keycloak configuration that lets the API server obtain federated tokens for each federation-only account, and SHALL remove it when the account is deleted.

#### Scenario: PLAT-PSA-25.01 -- CI run creates a gateway as the account

- GIVEN the federation-only account `fullsend-hosted` has a credential that matches the CI run's token
- WHEN the run requests a token for `fullsend-hosted` with `audience` `hypershell-api` and creates gateway `fs-123` with it
- THEN `fs-123` SHALL have a `gateway:owner` binding for the account user of `fullsend-hosted`
- AND `created_by` of `fs-123` SHALL be `fullsend-hosted` with `created_by_service_account_id` set

#### Scenario: PLAT-PSA-25.02 -- Different CI subjects use one stable identity

- GIVEN two CI runs whose tokens have different `sub` claims both match a credential of `fullsend-hosted`
- WHEN each run obtains a federated token
- THEN both tokens SHALL carry the subject of `fullsend-hosted`
- AND the number of users in the Keycloak realm SHALL be unchanged

#### Scenario: PLAT-PSA-25.03 -- Gateway token for a gateway the account owns

- GIVEN `fullsend-hosted` created gateway `fs-123`
- WHEN a matching CI run requests a token for `fullsend-hosted` with `audience` set to the ID of `fs-123`
- THEN the token SHALL be a gateway token whose only audience is `fs-123` and whose `hypershell.roles` contains `openshell-admin`
- AND `fs-123` SHALL accept it

#### Scenario: PLAT-PSA-25.04 -- No gateway token without a role

- GIVEN `fullsend-hosted` holds no role on gateway `gw-beta`
- WHEN a matching CI run requests a token for `fullsend-hosted` with `audience` set to the ID of `gw-beta`
- THEN the broker SHALL return `403 Forbidden`
- AND it SHALL NOT call Keycloak

### Requirement: PLAT-PSA-26 -- Declarative Manifest and hsctl apply

A PlatformServiceAccount manifest SHALL have this shape:

```yaml
apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: fullsend-hosted
  description: Hosted Fullsend SDLC agents
spec:
  cost_center: hypershell-sdlc
  client_secret_enabled: false
  federated_credentials:
    - name: fullsend-main
      provider: github-actions
      subject:
        repository: openshift-online/hypershell
        environment: fullsend
        workflow_ref: openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main
```

`metadata.name` SHALL map to `name`, `metadata.description` to `description`, and the `spec` fields to the API fields of the same name. `spec.client_secret_enabled` SHALL be present and `false`: a manifest has no channel that can deliver a client secret. A manifest SHALL NOT declare owners or any server-managed field (status, account user, client ID, subject, `repository_id`).

`hsctl apply` SHALL accept the `PlatformServiceAccount` Kind. It SHALL find the account by `name` among the accounts the caller can see, create it when absent (the caller becomes the first owner, PLAT-PSA-05), and otherwise update `description`, `cost_center`, and `federated_credentials`. It SHALL refuse, before any request, a manifest whose `spec.client_secret_enabled` is absent or `true`, or that declares owners or a server-managed field, and the message SHALL name `hsctl create platformServiceAccount` as the way to create an account with a client secret.

#### Scenario: PLAT-PSA-26.01 -- Apply creates a federation-only account

- GIVEN user-a holds `gateway:creator` and no account named `ci-bot` exists
- WHEN user-a runs `hsctl apply` with a `PlatformServiceAccount` manifest named `ci-bot` that sets `client_secret_enabled: false` and one federated credential
- THEN the account SHALL be created as federation-only with that credential
- AND user-a SHALL be its first owner
- AND no client secret SHALL be written anywhere

#### Scenario: PLAT-PSA-26.02 -- Apply refuses a client secret account

- GIVEN a `PlatformServiceAccount` manifest without `spec.client_secret_enabled`
- WHEN a user runs `hsctl apply` with it
- THEN `hsctl` SHALL exit with a non-zero status and send no request
- AND the message SHALL name `hsctl create platformServiceAccount`

### Requirement: PLAT-PSA-27 -- Imported Accounts

`PlatformServiceAccount` SHALL be an importable Kind (`data-model.spec.md`, PLAT-DATA-11). The `RepositoryReconciler` SHALL write a declared account through the API server's gRPC write path as the control-plane import identity (`security/rbac-enforcement.spec.md`, SEC-RBAC-09 and SEC-RBAC-38). The API server SHALL provision an imported account exactly as a REST-created federation-only account (PLAT-PSA-01, PLAT-PSA-23), SHALL set `repository_id` from the reconciled `Repository`, and SHALL leave `created_by_user_id` `null`. The import SHALL create, update, and prune imported accounts per `Repository`, SHALL be idempotent against unchanged repository state, and SHALL NOT prune an account created over REST or `hsctl` or imported by another `Repository`.

The import SHALL refuse a declared account, write nothing for it, and report the reason for it, when any of these holds:

1. **Not federation-only.** The manifest breaks PLAT-PSA-26, for example `spec.client_secret_enabled` is absent or `true`, or the manifest declares owners.
2. **Trust of another repository.** A federated credential's `subject.repository` (forges `github` and `forgejo`) or `subject.project_path` (forge `gitlab`) is not the importing `Repository`'s own repository path, or the referenced `CIProvider`'s `forge` is not the `Repository`'s `provider`. The repository path SHALL be the path of `Repository.url` without the leading `/` and without a trailing `.git`, compared ASCII case-insensitively. A repository can never declare an identity that another repository's CI can use.
3. **No owner.** The `Repository` has no `owners` (PLAT-DATA-10).
4. **Name taken.** A non-deleted account with the same `name` exists and is not owned by this `Repository`.
5. **Invalid content.** The declared fields fail the validation of PLAT-PSA-14 or PLAT-PSA-24.

A refused declaration SHALL NOT stop the import of the other declarations. When an account imported earlier is refused, it SHALL keep its last imported state and SHALL NOT be pruned.

**Owners.** The owners of an imported account SHALL be the users in the `owners` list of its `Repository`. Each import pass SHALL converge the account's owners to that list. The owner maximum and the human-owner rule of PLAT-PSA-05 apply.

**Managed by the repository.** For an imported account, the REST API SHALL refuse with `409 Conflict` and `service_account_managed_by_repository`: a `PATCH` of `name`, `description`, `cost_center`, or `federated_credentials`; an owner add or remove; and a delete. Disable and enable SHALL stay available to the owners and to a `platform:admin` (PLAT-PSA-12), and the import SHALL NOT change the disabled state.

**Gateways.** A gateway that an imported account creates SHALL be owned by the account user, not by the `Repository` (PLAT-PSA-08). A prune of an imported account SHALL apply the sole-ownership refusal of PLAT-PSA-13.

#### Scenario: PLAT-PSA-27.01 -- Repository declares its own CI identity

- GIVEN `Repository` R1 has `url` `https://github.com/openshift-online/hypershell` and `owners` `[jsell-rh]`
- AND its `.hypershell` root declares the federation-only account `fullsend-hosted` whose credential trusts `repository: openshift-online/hypershell` through the `github` `CIProvider` `github-actions`
- WHEN the import reconciler runs
- THEN `fullsend-hosted` SHALL exist with `repository_id` R1, `client_secret_enabled` `false`, and `jsell-rh` as its only owner
- AND a re-run against unchanged repository state SHALL make no write

#### Scenario: PLAT-PSA-27.02 -- Import cannot trust another repository

- GIVEN `Repository` R1 has `url` `https://github.com/acme/app`
- WHEN its `.hypershell` root declares an account whose credential trusts `repository: other-org/tool`
- THEN the import SHALL refuse that account and create or change no account for it
- AND the other declarations of R1 SHALL still be imported

#### Scenario: PLAT-PSA-27.03 -- Import refuses a client secret account

- GIVEN a `Repository` whose `.hypershell` root declares a `PlatformServiceAccount` without `spec.client_secret_enabled: false`
- WHEN the import reconciler runs
- THEN the import SHALL refuse that account
- AND no client secret SHALL be generated

#### Scenario: PLAT-PSA-27.04 -- Repository without owners

- GIVEN `Repository` R1 has no `owners`
- WHEN its `.hypershell` root declares a valid federation-only account
- THEN the import SHALL refuse that account and report that the `Repository` has no owner

#### Scenario: PLAT-PSA-27.05 -- Owners follow the Repository registration

- GIVEN the imported account `fullsend-hosted` of `Repository` R1 is owned by user-a
- WHEN R1's `owners` change to user-a and user-b and the import runs again
- THEN user-a and user-b SHALL be the owners of `fullsend-hosted`

#### Scenario: PLAT-PSA-27.06 -- REST cannot change an imported account

- GIVEN the imported account `fullsend-hosted`
- WHEN an owner patches its `federated_credentials`, adds an owner, or deletes it over REST
- THEN the API SHALL return `409 Conflict` with `service_account_managed_by_repository`
- AND the account SHALL be unchanged

#### Scenario: PLAT-PSA-27.07 -- Owner can still stop an imported account

- GIVEN the imported account `fullsend-hosted`
- WHEN an owner disables it and the import runs again
- THEN `fullsend-hosted` SHALL stay `disabled`
- AND the CI token broker SHALL refuse every federated token for it

#### Scenario: PLAT-PSA-27.08 -- Removed declaration is pruned

- GIVEN `fullsend-hosted` was imported by R1 and solely owns no gateway
- WHEN its declaration is removed from R1's `.hypershell` root and the import runs
- THEN the import SHALL delete `fullsend-hosted`
- AND an account named `fleet-bot` created over REST SHALL NOT be deleted

#### Scenario: PLAT-PSA-27.09 -- Name already used by another account

- GIVEN an account named `ci-bot` was created over REST
- WHEN a `Repository` declares an account named `ci-bot`
- THEN the import SHALL refuse that declaration
- AND the REST-created `ci-bot` SHALL be unchanged

### Requirement: PLAT-PSA-15 -- hsctl Account Management

`hsctl` SHALL provide these commands. The resource name SHALL be `platformServiceAccount`, with the alias `platform-service-account`.

| Command | Operation |
| --- | --- |
| `hsctl create platformServiceAccount --name <name> [--description <text>] [--cost-center <value>] [--output-file <path>]` | Create an account in client secret mode |
| `hsctl create platformServiceAccount --name <name> --federation-only [--federated-credentials-file <path>] [--description <text>] [--cost-center <value>]` | Create a federation-only account (PLAT-PSA-23). `--output-file` is not accepted with `--federation-only`, because there is no secret |
| `hsctl list platformServiceAccounts [--cost-center <value>]` | List visible accounts |
| `hsctl get platformServiceAccount <id>` | Get one account, including its mode and federated credentials |
| `hsctl update platformServiceAccount <id> [--name <name>] [--description <text>] [--cost-center <value>] [--federated-credentials-file <path>]` | Change name, description, cost center, or federated credentials. An empty `--cost-center` value clears it. `--federated-credentials-file` replaces the whole list with the JSON or YAML array in the file (PLAT-PSA-24) |
| `hsctl regenerate platformServiceAccountSecret <id> [--output-file <path>]` | Regenerate the client secret |
| `hsctl disable platformServiceAccount <id>` | Disable the account |
| `hsctl enable platformServiceAccount <id>` | Enable the account |
| `hsctl delete platformServiceAccount <id>` | Delete the account |
| `hsctl list platformServiceAccountOwners --service-account-id <id>` | List owners |
| `hsctl create platformServiceAccountOwner --service-account-id <id> --user-id <user>` | Add an owner |
| `hsctl delete platformServiceAccountOwner --service-account-id <id> --user-id <user>` | Remove an owner |
| `hsctl list platformServiceAccountGateways --service-account-id <id> [--sole-owner]` | List the gateways of the account (PLAT-PSA-19) |

The create and regenerate commands SHALL write the credential bundle only to the selected output. With `--output-file`, the command SHALL create a new file with mode `0600` and SHALL fail if the file exists. No command SHALL write a client secret to a log, to standard error, or to the `hsctl` configuration file.

`hsctl apply` handles `PlatformServiceAccount` manifests as PLAT-PSA-26 defines.

The owner directory search (PLAT-PSA-21) serves the web console owner picker and SHALL NOT have an `hsctl` command, in the same way as the gateway directory search (GTW-ACC-13).

`hsctl create gatewayAccess` (`gateway-access-management.spec.md`, GTW-ACC-13) SHALL accept `--service-account-id <id>` in place of `--user <username>`. `hsctl update gatewayAccess` and `hsctl delete gatewayAccess` SHALL accept the account user's ID as their positional argument.

#### Scenario: PLAT-PSA-15.01 -- Credential bundle goes to a private file

- GIVEN a logged-in owner
- WHEN the owner runs `hsctl create platformServiceAccount --name fleet-bot --output-file ./fleet-bot.json`
- THEN `./fleet-bot.json` SHALL exist with mode `0600` and contain the client ID and client secret
- AND standard output and standard error SHALL contain no client secret

### Requirement: PLAT-PSA-16 -- hsctl Login as a PlatformServiceAccount

`hsctl` SHALL authenticate as a PlatformServiceAccount in two ways.

1. **Saved login.** `hsctl login --url <API URL> --client-id <client ID> --client-secret-file <path>` SHALL read the client secret from the file (`/dev/stdin` is accepted), discover the issuer (`oidc-integration.spec.md`, SEC-OIDC-12), request a management token, and save the API URL, issuer, client ID, client secret, and token to the `hsctl` configuration file with mode `0600`.
2. **Environment.** When `HSCTL_CLIENT_ID` and `HSCTL_CLIENT_SECRET` are both set, every `hsctl` command SHALL authenticate with them and SHALL NOT read or write a saved login. `HSCTL_URL` SHALL supply the API URL in this mode.

`hsctl` SHALL NOT accept the client secret as a command-line argument value.

`hsctl` SHALL request the management token with the scope `hypershell-api-access` and no other scope. It SHALL request a new management token when the current one is absent or expires within 30 seconds. It SHALL NOT use a refresh token for a PlatformServiceAccount.

`hsctl whoami` SHALL show the PlatformServiceAccount name and identify the identity as a service account. `hsctl logout` SHALL remove the saved client secret and token.

When the token endpoint rejects the client credentials, `hsctl` SHALL report that the client secret is wrong or was regenerated, or that the account is disabled or deleted, and SHALL exit with a non-zero status.

#### Scenario: PLAT-PSA-16.01 -- Login from a secret file

- GIVEN a ready PlatformServiceAccount and its client secret in `./secret`
- WHEN the user runs `hsctl login --url <API URL> --client-id <client ID> --client-secret-file ./secret`
- THEN `hsctl whoami` SHALL show the PlatformServiceAccount as a service account
- AND `hsctl list gateways` SHALL return the gateways the account can access

#### Scenario: PLAT-PSA-16.02 -- CI runs without a saved login

- GIVEN `HSCTL_URL`, `HSCTL_CLIENT_ID`, and `HSCTL_CLIENT_SECRET` are set and no `hsctl` configuration file exists
- WHEN a CI job runs `hsctl create gateway --name gw-ci`
- THEN the command SHALL succeed as the PlatformServiceAccount
- AND `hsctl` SHALL create no configuration file

#### Scenario: PLAT-PSA-16.03 -- Token is renewed without user action

- GIVEN a saved PlatformServiceAccount login whose management token has expired
- WHEN the user runs any `hsctl` command
- THEN `hsctl` SHALL perform a new Client Credentials grant and complete the command

#### Scenario: PLAT-PSA-16.04 -- Secret on the command line is refused

- GIVEN a user passes a client secret value as an argument
- WHEN `hsctl login` parses its arguments
- THEN it SHALL fail and SHALL name `--client-secret-file` and `HSCTL_CLIENT_SECRET` as the supported inputs

### Requirement: PLAT-PSA-17 -- hsctl Gateway Tokens and OpenShell CLI Registration

The OpenShell CLI has no Client Credentials login. `hsctl` SHALL obtain gateway tokens on behalf of a PlatformServiceAccount login and SHALL hand them to the OpenShell CLI.

`hsctl create gatewayToken --gateway-id <id> [--output-file <path>]` SHALL read the gateway's `oidc` object, perform a Client Credentials grant with only that gateway's gateway scope (`hs-gw-{oidc.client_id}`), and write a JSON object with `access_token`, `expires_at`, `issuer`, `audience`, and `gateway_endpoint`. It SHALL fail with a clear message when the access token lacks the gateway audience, which means the account holds no role on that gateway.

`hsctl connect gateway <id> [--name <local name>]` SHALL register the gateway with the OpenShell CLI for the current operating-system user. It SHALL write the OpenShell CLI gateway metadata (endpoint, `auth_mode = oidc`, issuer, and the service-account client ID) and a token file that holds a new gateway token and its expiry. It SHALL write both files with mode `0600` and SHALL replace the token file atomically. The default local name SHALL be the gateway name.

`hsctl connect gateway <id> -- <command> [args...]` SHALL register the gateway as above, renew the gateway token, and then run the command with `OPENSHELL_GATEWAY` set to the local name. It SHALL exit with the command's exit status.

For a human login, `hsctl connect gateway` SHALL fail and SHALL point to `hsctl get gateway --show-connection` (`hsctl-gateway-connection.spec.md`).

`hsctl get gateway <id> --show-connection` SHALL print the `hsctl connect gateway` steps in place of the browser login steps when the current login is a PlatformServiceAccount.

#### Scenario: PLAT-PSA-17.01 -- CI creates a gateway and runs a sandbox command

- GIVEN `HSCTL_URL`, `HSCTL_CLIENT_ID`, and `HSCTL_CLIENT_SECRET` identify a ready PlatformServiceAccount
- AND the account created gateway `gw-ci`, which is ready
- WHEN the job runs `hsctl connect gateway <gw-ci id> -- openshell sandbox list`
- THEN `hsctl` SHALL write the OpenShell CLI registration and a new gateway token
- AND the OpenShell command SHALL be authenticated as the PlatformServiceAccount with `openshell-admin`

#### Scenario: PLAT-PSA-17.02 -- Each wrapped command gets a valid token

- GIVEN a gateway registered through `hsctl connect gateway` 10 minutes ago
- WHEN the job runs `hsctl connect gateway <id> -- openshell sandbox list`
- THEN `hsctl` SHALL replace the expired gateway token before it starts the command
- AND the command SHALL succeed

#### Scenario: PLAT-PSA-17.03 -- No role on the gateway

- GIVEN a PlatformServiceAccount with no role on `gw-beta`
- WHEN it runs `hsctl create gatewayToken --gateway-id <gw-beta id>`
- THEN `hsctl` SHALL exit with a non-zero status and state that the account has no access to that gateway
- AND it SHALL write no token

#### Scenario: PLAT-PSA-17.04 -- Raw token for another client

- GIVEN a PlatformServiceAccount with `gateway:admin` on `gw-alpha`
- WHEN it runs `hsctl create gatewayToken --gateway-id <gw-alpha id>`
- THEN the output SHALL contain an access token whose only audience is `gw-alpha`
- AND `expires_at` SHALL be no more than 900 seconds in the future

### Requirement: PLAT-PSA-18 -- Verification

The API server integration tests SHALL cover the scenarios of PLAT-PSA-20, PLAT-PSA-21, and PLAT-PSA-22. They SHALL include owner directory search authorization (owner and `platform:admin` allowed, the account itself and other callers denied), adding an owner by a username with no user record, adding an existing owner without change, rejecting a service account as owner, the owner maximum for both add operations (refusal above the maximum, an existing owner re-added at the maximum, and at most 20 owners in the account list and the Get response), owner details in the owners list, and owners in the account list for both an owner and a `platform:admin`.

The API server integration tests SHALL also cover PLAT-PSA-23, PLAT-PSA-24, and the REST refusals of PLAT-PSA-27: federation-only create without a secret, the regenerate refusal, the fixed mode, the federated credential validation and authorization, and the `service_account_managed_by_repository` refusals. The control-plane tests SHALL cover the import refusals of PLAT-PSA-27 (another repository, not federation-only, no owner, name taken) and the owner convergence.

CI SHALL exercise, against a real Keycloak and a real OpenShell gateway: account creation, management API access, gateway creation by the account, a grant to another gateway, a gateway token accepted by its gateway and rejected by another gateway and by the management API, default-workspace membership for the `user` tier, the cost-center metric, secret regeneration, disable and enable, the sole-gateway-owner delete refusal, and the `hsctl` flows of PLAT-PSA-16 and PLAT-PSA-17. It SHALL also exercise, with a CI OIDC token and the CI token broker: a federated management token that creates a gateway owned by a federation-only account, a federated gateway token accepted by that gateway, two CI token subjects that map to the one account user with no new Keycloak user, and the refusal after the account is disabled (PLAT-PSA-25).

#### Scenario: PLAT-PSA-18.01 -- End-to-end run covers both planes

- GIVEN the e2e suite runs with a PlatformServiceAccount
- WHEN the suite completes
- THEN it SHALL have called the management API with a management token
- AND it SHALL have run an OpenShell CLI command with a gateway token obtained through `hsctl connect gateway`
