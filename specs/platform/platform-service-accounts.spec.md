# PlatformServiceAccount Specification

**ID prefix:** PLAT-PSA

**Status:** Draft
**Related:** `openshell-gateway-service-accounts.spec.md` (gateway-scoped automation identities), `gateway-access-management.spec.md`, `default-workspace-membership-bootstrap.spec.md`, `openshell-gateway-keycloak.spec.md`, `openshell-gateway-oidc.spec.md`, `oidc-integration.spec.md`, `security/rbac-enforcement.spec.md` (SEC-RBAC-38 imported accounts, SEC-RBAC-39 CI identities), `data-model.spec.md` (PLAT-DATA-10 `Repository` URL unique among `Verified` registrations, PLAT-DATA-38 verification states, PLAT-DATA-11 importable Kinds, PLAT-DATA-25 subject matcher), `ci-trust-ext-api.spec.md` (PLAT-CITR-17 CI token broker), `outside-prober.spec.md` (federated client authentication with a Kubernetes service-account token), `standards/control-plane/reconciliation-contract.spec.md` (STD-RCON-11 and STD-RCON-12, the leader-election exception of PLAT-PSA-29), `../web-console/platform-service-accounts.spec.md` (web console area)
**Upstream:** [Keycloak service accounts](https://www.keycloak.org/docs/latest/server_admin/#_service_accounts), [Keycloak client scopes](https://www.keycloak.org/docs/latest/server_admin/#_client_scopes)

---

## Purpose

This specification defines PlatformServiceAccounts: automation identities that belong to the HyperShell platform and not to one gateway. A PlatformServiceAccount acts like a user. It calls the HyperShell management API, creates gateways that it then owns, and can be granted access to gateways that other users or other PlatformServiceAccounts created. A gateway role also lets it work inside that gateway through the OpenShell CLI.

A PlatformServiceAccount gets short-lived access tokens. Each access token is valid for exactly one resource server: the management API, one named gateway, or the SDLC telemetry ingest (PLAT-PSA-25). The origin of the account sets how it authenticates (PLAT-PSA-23):

- **REST-created account.** A person creates it over REST or with `hsctl create`. It holds one client ID and one client secret, and exchanges them for access tokens with OAuth 2.0 Client Credentials. It never has federated credentials.
- **Imported account.** A registered `Repository` whose import is allowed (`data-model.spec.md`, PLAT-DATA-38 and PLAT-DATA-44; in the verification mode `enforce`, a `Verified` `Repository`) declares it in its `.hypershell` root, and only the declarative import writes it (PLAT-PSA-27). It never has a client secret. It lists federated credentials that trust only CI of that same repository. A CI run (GitHub Actions, GitLab CI/CD, Forgejo Actions) whose native OIDC token matches one of them gets access tokens for the account from the HyperShell CI token broker (`ci-trust-ext-api.spec.md`, PLAT-CITR-17). CI holds no stored secret.

Only the repository itself can consent that its CI acts as an account. A CI token's signature proves which repository the token came from. It does not prove that the repository agreed to act as an account that some HyperShell user created. A declaration in the `.hypershell` root of the repository's default branch, as the forge reports that branch, gives that consent. The user who registers the `Repository` cannot select another branch or directory for it (PLAT-PSA-27). For this reason federated credentials are import-only (PLAT-PSA-24).

Version 1 covers the API and `hsctl`. The web console area is specified in `../web-console/platform-service-accounts.spec.md` (WEB-PSA).

## Product Decisions

| Question | Decision |
| --- | --- |
| Is the account tied to a gateway? | No. It is a top-level resource. |
| Who may create one? | Over REST: a caller with `gateway:creator`, or a `platform:admin`. An imported account: only the `.hypershell` import of a registered `Repository` whose import is allowed (in the verification mode `enforce`, a `Verified` `Repository`). |
| Who owns it? | A list of human owners, at least one and at most 20. For a REST-created account the creator is the first owner. For an imported account the manifest's `spec.owners` lists them; the user who registered the `Repository` gets no right on the account. |
| What can a new account do? | Create gateways (`gateway:creator`). It sees no existing gateway until it is granted access. |
| Can it hold `platform:admin`? | No. |
| Can it grant gateway access to others? | Yes, on gateways where its own role permits it, like a user. |
| Can it create service accounts? | No. It creates neither PlatformServiceAccounts nor OpenShellGatewayServiceAccounts. |
| Does a gateway role give access inside the gateway? | Yes. The same role mapping as for a human user applies. |
| How many gateways fit in one access token? | One. The account requests a separate access token for each gateway. |
| Is the account added to the `default` workspace? | Yes, under the same rule as a human user granted the gateway `user` tier. |
| Do the account or its client secret expire? | No. They stay valid until the secret is regenerated or the account is disabled or deleted. |
| How many client secrets does an account have? | One for a REST-created account. An owner can regenerate it; the previous secret stops working at once. None for an imported account. |
| Can CI act as the account without a secret? | Only as an imported account. It lists 1 to 20 federated credentials. A CI run whose OIDC token matches one of them gets tokens for the account through the CI token broker. |
| Can one account have both a client secret and federated credentials? | No. The origin of the account sets its mode. No request field selects it. |
| Who may change federated credentials? | Only the `.hypershell` declaration of the account's `Repository`. A REST, gRPC, or `hsctl apply` write that sets or changes them returns `403` for every caller, including a `platform:admin` and the owners. |
| Can a repository declare an account? | Yes. `PlatformServiceAccount` is an importable Kind. An imported account has no client secret, can trust only the importing repository, and takes its owners from the manifest. The import never takes over an account that it did not create. |
| Which content of a repository can declare an account? | Only the `.hypershell` root on the default branch that the forge reports at import time. `Repository.default_branch` and `Repository.import_path` cannot select another branch, a tag, a pull request ref, or another directory for it. |
| Which account can get a telemetry token? | Only an imported account whose `Repository` is on the broker's configured telemetry allowlist (PLAT-PSA-25). |
| Who may change an imported account? | Only its `.hypershell` declaration. Its owners and a `platform:admin` can see it and can disable or enable it. Every other REST change returns `409`. |
| How is an account stopped? | Disable it. An owner can enable it again with the same client secret. The import never enables an imported account that was disabled. |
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
- **Telemetry scope** is the optional Keycloak client scope `hypershell-sdlc-telemetry`. It adds only the `hypershell-sdlc-telemetry` audience and the subject to an access token, and no role. Only the service-account client of an imported account has it (PLAT-PSA-29).
- **REST-created account** is a PlatformServiceAccount that a person created over REST or with `hsctl create`. Its `repository_id` is `null`. It holds a client secret and never has federated credentials.
- **Imported account** is a PlatformServiceAccount that the `RepositoryReconciler` wrote from a `.hypershell` declaration. Its `repository_id` names the importing `Repository`. It has federated credentials and never has a client secret.
- **Federated credential** is one entry of an imported account's `federated_credentials` list. It names a `CIProvider` and a forge-specific subject claim matcher. A CI token that matches it can act as the account.
- **Federated token** is an access token for the account user that the CI token broker issues after a federated credential matches (PLAT-PSA-25).
- **Account ServiceAccount** is the Kubernetes ServiceAccount of one imported account on the hub cluster, in the namespace that `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` names (PLAT-PSA-29). Its name is `hs-psa-` followed by the account ID in lowercase ASCII. The account's service-account client trusts only this ServiceAccount, and the broker authenticates as that client with a short-lived token of it (PLAT-PSA-25). It is not a PlatformServiceAccount and holds no HyperShell or OpenShell role.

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

An imported account gets its tokens through the CI token broker instead:

```text
CI run (imported account)
    | mint native OIDC token (aud = CIProvider.audience)
    | POST /api/hypershell/v1/ci/token
    |   { provider, subject_token, audience: hypershell-api | <gateway ID> | hypershell-sdlc-telemetry,
    |     service_account: <name> }
    v
HyperShell API (CI token broker, PLAT-CITR-17)
    | verify the CI token, match a federated credential of the enabled imported account
    | no match -> 403, Keycloak is not called
    | match    -> Kubernetes TokenRequest for the account ServiceAccount hs-psa-<lowercase id>
    |             (audience = realm issuer, 600 s)
    |          -> POST {token_endpoint} grant_type=client_credentials client_id=hs-psa-<id>
    |             client_assertion = that ServiceAccount token, scope = the audience's client scope
    v
Federated token (same subject, audience, and roles as a client-credentials token of the account;
    at most 180 s, no refresh token)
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
    int    generation            "increments on each change that the control plane converges (PLAT-PSA-29)"
    string user_id FK            "the account user"
    string created_by_user_id FK nullable  "NULL for an imported account"
    string repository_id FK nullable       "the importing Repository; NULL for a REST-created account; fixed at create"
    string source_commit_sha nullable      "the commit of the import that last created or changed the account (PLAT-DATA-11); NULL for a REST-created account"
    string source_path nullable            "the repository file that declared the account at that commit (PLAT-DATA-11); NULL for a REST-created account"
    string keycloak_client_id
    string keycloak_client_uuid
    string subject               "Keycloak service-account user ID / JWT sub"
    time   secret_generated_at nullable  "NULL for an imported account"
    time   disabled_at nullable
    string last_error nullable
    jsonb  conditions             "read-only; the control plane writes IdentityReady for an imported account (PLAT-PSA-25)"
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

`name` SHALL be unique platform-wide among PlatformServiceAccounts that are not deleted, whatever their origin. `repository_id` SHALL be set only by the import at create and SHALL NOT change afterwards; it is the only record of the account's origin. The table SHALL contain no client secret, no access token, and no value that Keycloak accepts as a client secret.

`cost_center` SHALL be optional. When set, it SHALL have 1 to 64 characters and SHALL contain only ASCII letters, digits, `.`, `_`, and `-`. Several PlatformServiceAccounts MAY share one cost center. HyperShell SHALL NOT check the value against an external list.

`generation` SHALL start at `1`. The API server SHALL increment it by one in each transaction that changes a declared field (PLAT-PSA-28), `disabled_at`, or the status to `deleting` (`standards/control-plane/reconciliation-contract.spec.md`, STD-RCON-06). `conditions` SHALL be a read-only list with at most one condition of each `type`. Only the control plane writes it, through `ReportPlatformServiceAccountIdentity` (PLAT-PSA-29). For an imported account it holds the `IdentityReady` condition. For a REST-created account it is empty.

The federated credential table SHALL contain no CI token and no secret. It SHALL hold rows only for imported accounts, and only the import SHALL write it (PLAT-PSA-24). Its rows SHALL be deleted with the account.

## REST API Contract

| Method | Path | Operation |
| --- | --- | --- |
| `POST` | `/api/hypershell/v1/platform_service_accounts` | Create a REST-created account and return its client secret once |
| `GET` | `/api/hypershell/v1/platform_service_accounts` | List visible accounts |
| `GET` | `/api/hypershell/v1/platform_service_accounts/{id}` | Get one visible account, including the non-secret `connection` object of a REST-created account |
| `PATCH` | `/api/hypershell/v1/platform_service_accounts/{id}` | Change `name`, `description`, or `cost_center` of a REST-created account |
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

The create and `PATCH` requests SHALL NOT accept `federated_credentials` (PLAT-PSA-24) or any field that selects an authentication mode (PLAT-PSA-23).

Every account representation (create response, get, list item) SHALL carry these read-only fields:

| Field | Type | Content |
| --- | --- | --- |
| `federated_credentials` | array | The federated credentials of an imported account, ordered by `name`, 1 to 20 items. Empty for a REST-created account. |
| `repository_id` | string, nullable | The importing `Repository` of an imported account; `null` for a REST-created account |
| `repository_url` | string, nullable | The `url` of that `Repository`, read at response time; `null` when `repository_id` is `null` or the `Repository` no longer exists |
| `source_commit_sha` | string, nullable | The commit of the import that last created or changed an imported account (`data-model.spec.md`, PLAT-DATA-11, "Source commit"); `null` for a REST-created account. A change of this field alone does not increment `generation`. |
| `source_path` | string, nullable | The path, relative to the repository root, of the file that declared an imported account at `source_commit_sha` (`data-model.spec.md`, PLAT-DATA-11, "Source path"); empty when no file of the repository declared it, and `null` for a REST-created account. Only an import write sets it. A change of this field alone does not increment `generation`. |
| `conditions` | array | The `IdentityReady` condition of an imported account, with `type`, `status`, `reason`, `message`, `last_transition_time`, and `observed_generation` (PLAT-PSA-29). Empty for a REST-created account and before the control plane writes the condition. |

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

The `connection` object SHALL have this form and SHALL contain no secret. An imported account has no `connection` object, because it has no client credentials:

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

The create operation SHALL provision and verify the service-account client before it returns `201 Created`. The response SHALL contain the client secret once, inside a `credential` object that also holds the `connection` fields. An imported account is not created over REST and never has a client secret (PLAT-PSA-23), so no response contains a `credential` object for it. The response SHALL include `Cache-Control: no-store` and `Pragma: no-cache`.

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

For an imported account the operation SHALL return `409 Conflict` with the code `service_account_federation_only`, SHALL call no Keycloak operation, and SHALL change nothing (PLAT-PSA-23).

#### Scenario: PLAT-PSA-04.01 -- Old secret stops working

- GIVEN a ready PlatformServiceAccount with client secret S1
- WHEN an owner regenerates the client secret and receives S2
- THEN a Client Credentials grant with S1 SHALL fail with `invalid_client` or `unauthorized_client`
- AND a Client Credentials grant with S2 SHALL succeed
- AND the account's gateway roles SHALL be unchanged

### Requirement: PLAT-PSA-05 -- Owners

Each PlatformServiceAccount SHALL have one or more owners. The creator SHALL be the first owner of a REST-created account. The owners of an imported account SHALL be the users that its manifest lists in `spec.owners` (PLAT-PSA-26, PLAT-PSA-27), and the owner add and remove operations SHALL refuse a change to them with `409 Conflict` and `service_account_managed_by_repository`. An owner SHALL be a human user; both add operations (by user ID, and by username under PLAT-PSA-22) SHALL reject an account user as owner with `400 Bad Request`. Adding a user who is already an owner SHALL succeed and SHALL change nothing.

**Owner maximum.** A PlatformServiceAccount SHALL have at most 20 owners. This fixed maximum does not depend on the size of the fleet; it is the bound that lets the account representation carry its owners (PLAT-PSA-20, `standards/platform/api-conventions.spec.md` STD-API-01). Both add operations SHALL refuse to add a user who is not yet an owner when the account already has 20 or more owners, with `409 Conflict` and `service_account_owner_limit`, and SHALL change no owner. Adding a user who is already an owner SHALL still succeed and change nothing when the account is at the maximum. The API SHALL count the owners and add the new owner while it holds the account lock, so that concurrent adds cannot take an account above the maximum.

An account that has more than 20 owners from before the maximum existed SHALL keep all of them. The API SHALL refuse new owners for it until removals take the count below 20. Removal SHALL work as usual.

An owner or a `platform:admin` MAY add or remove owners of a REST-created account. The API SHALL reject the removal of the only remaining owner with `409 Conflict` and `service_account_last_owner`.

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

"Manage owners" covers listing, adding, and removing owners and the owner directory search (PLAT-PSA-21). The `owners` array in the account list (PLAT-PSA-20) follows the List/Get column instead, so every caller who sees an account also sees its owners.

For an imported account the owners are the users that its manifest lists (PLAT-PSA-27). The user who registered its `Repository` gets no right on it from the registration (`data-model.spec.md`, PLAT-DATA-10). Its `.hypershell` declaration is the only source of its fields and its owners. After the authorization of the table above, the REST API SHALL refuse an update, a delete, and an owner add or remove of an imported account with `409 Conflict` and the code `service_account_managed_by_repository`, and SHALL refuse a secret regeneration with `409 Conflict` and `service_account_federation_only` (PLAT-PSA-04). Get, list, the account gateways (PLAT-PSA-19), the owners list, disable, and enable SHALL stay available to the owners and to a `platform:admin`. No caller can set or change federated credentials over REST (PLAT-PSA-24).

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

The gateway access facade (`gateway-access-management.spec.md`) SHALL accept the account user of a PlatformServiceAccount as the subject of a grant, role change, or revoke, under the same authorization and last-owner rules as for a human user. The grant request SHALL identify the subject by PlatformServiceAccount ID. A grant SHALL be refused with `409 Conflict`, and SHALL change nothing, when the account is disabled or its status is not `ready` or `degraded`. An unknown or deleted account SHALL return `404 Not Found`. An access list entry for an account user SHALL carry `service_account_id` as the marker that identifies it as a service account, the current account name as `name`, and the account's client ID as `client_id` (GTW-ACC-03). A caller who can manage access on a gateway SHALL be able to find any PlatformServiceAccount by its exact client ID before a grant (GTW-ACC-16).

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

#### Scenario: PLAT-PSA-09.04 -- Account that is not ready or is disabled cannot be granted

- GIVEN `payments-ci` is disabled and `docs-preview-bot` is provisioning
- WHEN an owner of `gw-alpha` grants either account any role on `gw-alpha`
- THEN the API SHALL return `409 Conflict`
- AND no RoleBinding SHALL be created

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

`POST .../disable` SHALL disable the service-account client and then set the status `disabled`. A disabled PlatformServiceAccount SHALL obtain no access token, neither by Client Credentials nor as a federated token through the CI token broker (PLAT-PSA-25). Its RoleBindings, gateway ownership, gateway scope links, client secret, and federated credentials SHALL stay unchanged. The owners and a `platform:admin` MAY disable and enable an imported account; the import SHALL NOT enable it (PLAT-PSA-27).

`POST .../enable` SHALL enable the service-account client and restore the status `ready`. The same client secret of a REST-created account SHALL work again, and the federated credentials of an imported account SHALL match again.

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

#### Scenario: PLAT-PSA-12.04 -- Disabled imported account gets no federated token

- GIVEN a ready imported account `fullsend-hosted` with a federated credential that matches a CI run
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

A REST delete of an imported account SHALL return `409 Conflict` with `service_account_managed_by_repository`; the import prunes it when its declaration is removed (PLAT-PSA-27). The prune SHALL apply the sole-ownership refusal above: an imported account that is the only owner of a gateway SHALL stay in place, disabled, and the import SHALL report the refusal for that account. The delete of the importing `Repository` SHALL delete each of its imported accounts under this requirement (`data-model.spec.md`, PLAT-DATA-46). For that delete the sole-ownership refusal above refuses the `Repository` delete with `409 Conflict` before anything is removed, and the account stays as it is.

An accepted deletion SHALL disable the service-account client, remove every RoleBinding of the account user, delete the service-account client and its service-account user, and soft-delete the PlatformServiceAccount record. For an imported account, it SHALL delete the account ServiceAccount only after the client is absent (PLAT-PSA-29). HyperShell SHALL keep the account user record so that audit records and historical billing attribution stay resolvable. The API SHALL return `204` after it observes that the client is absent, or `202 Accepted` with status `deleting` while removal is pending.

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

The create request SHALL accept an optional `cost_center`. An owner or a `platform:admin` SHALL be able to set, change, or clear the cost center of a REST-created account with `PATCH`. The cost center of an imported account SHALL come from its manifest's `spec.cost_center` (PLAT-PSA-26). A value that breaks the format rule in "Data Model" SHALL return `400 Bad Request`. The PlatformServiceAccount itself SHALL NOT be able to change its cost center (PLAT-PSA-06).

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

### Requirement: PLAT-PSA-23 -- Account Origin Sets the Authentication Mode

The origin of a PlatformServiceAccount SHALL set how it authenticates. No request field, manifest field, or setting SHALL select the mode, and no operation SHALL change it:

| Origin | `repository_id` | Client secret | Federated credentials |
| --- | --- | --- | --- |
| REST-created (`POST .../platform_service_accounts`, `hsctl create`) | `null` | Exactly one, delivered once (PLAT-PSA-03) | None |
| Imported (`.hypershell` import, PLAT-PSA-27) | The importing `Repository` | None, ever | 1 to 20 (PLAT-PSA-24) |

No account SHALL have both a client secret and federated credentials. The API server SHALL NOT convert a REST-created account into an imported account or the reverse: the import never adopts an account that it did not create (PLAT-PSA-27), and no REST operation sets `repository_id`.

For an imported account, HyperShell SHALL:

1. Return no client secret in any response. No response SHALL contain a `credential` object or a `connection` object for it.
2. Refuse `regenerate_secret` with `409 Conflict` and `service_account_federation_only` (PLAT-PSA-04).
3. Keep `secret_generated_at` `null`.
4. Still create the confidential service-account client and the account user of PLAT-PSA-01, so that the account has a stable subject, RoleBindings, and gateway scope links.
5. Configure the service-account client so that it has no client secret and accepts only a client assertion of the account ServiceAccount (PLAT-PSA-25). No Client Credentials grant with a secret, or with the token of another ServiceAccount, succeeds for it. The CI token broker is the only HyperShell component that obtains a token for the account.

#### Scenario: PLAT-PSA-23.01 -- REST-created account has a secret and no federated credentials

- GIVEN user-a holds `gateway:creator`
- WHEN user-a creates the account `fleet-bot` over REST
- THEN the `201` response SHALL contain `credential.client_secret`
- AND `repository_id` SHALL be `null` and `federated_credentials` SHALL be empty

#### Scenario: PLAT-PSA-23.02 -- Imported account has no secret

- GIVEN the import created the account `fullsend-hosted` for `Repository` R1
- WHEN an owner gets `fullsend-hosted`
- THEN the response SHALL contain no `credential` object and no `connection` object
- AND `secret_generated_at` SHALL be `null`
- AND a Client Credentials grant for the service-account client of `fullsend-hosted` SHALL fail

#### Scenario: PLAT-PSA-23.03 -- Imported account has no secret to regenerate

- GIVEN the imported account `fullsend-hosted`
- WHEN an owner or a `platform:admin` requests `regenerate_secret`
- THEN the API SHALL return `409 Conflict` with `service_account_federation_only`
- AND no client secret SHALL be returned and no Keycloak operation SHALL run

### Requirement: PLAT-PSA-24 -- Federated Credentials Are Import-Only

Only an imported account SHALL hold federated credentials, and only the `.hypershell` import of its own `Repository` SHALL set or change them (PLAT-PSA-27). An imported account SHALL hold 1 to 20 federated credentials. Each federated credential SHALL have these fields:

| Field | Type | Required | Rule |
| --- | --- | --- | --- |
| `name` | string | Yes | 1 to 63 characters: lowercase ASCII letters, digits, and `-`; starts with a letter; ends with a letter or digit. Unique within the account. |
| `provider` | string | Yes | The `name` of an existing `CIProvider` (PLAT-DATA-24). The trusted issuer and the required token audience come from that `CIProvider`. |
| `subject` | object | Yes | The claim matcher of the provider's `forge`, with the same required and optional keys as `CITrust.subject` (PLAT-DATA-25), including the GitHub event list `events` (stored as `subject_events`) and `environment`. It SHALL trust the importing repository only (PLAT-PSA-27). |

**Every other write is refused.** A write that sets or changes `federated_credentials` through any path other than the import SHALL be refused, for every caller, including a `platform:admin`, the owners of the account, and the account itself:

| Path | Refusal |
| --- | --- |
| REST create or `PATCH` whose body contains `federated_credentials`, with any value | `403 Forbidden` with the code `federated_credentials_import_only` |
| gRPC create, update, or delete of a PlatformServiceAccount by a caller that is not the control-plane import identity | `PermissionDenied` (`security/rbac-enforcement.spec.md`, SEC-RBAC-09, SEC-RBAC-38) |
| `hsctl apply` of a `PlatformServiceAccount` manifest | Refused by `hsctl` before any request (PLAT-PSA-26); the API refusals above apply to any other client |

The API server SHALL make the REST refusal after it authenticates the caller and before it authorizes the request, reads the account, or validates the rest of the body. The response therefore does not depend on the caller's rights or on whether the account exists: a caller who cannot see the account also gets `403` with `federated_credentials_import_only`, not `404`. A refused request SHALL change nothing and SHALL create no Keycloak object.

**Validation by the import.** The import SHALL refuse the declared account (PLAT-PSA-27) when the list is empty or has more than 20 entries, when two entries share a name, when `provider` names no `CIProvider`, or when a `subject` fails the subject validation of PLAT-DATA-25: it has a key that the forge does not define (for example `workflow_ref` or `events` for a `gitlab` provider; reason `field_not_supported_by_provider`), its `events` lists `pull_request_target` (reason `event_not_allowed`), or it lacks the forge's required key, has an empty value, or has an `events` value that is not a list of 1 to 20 distinct event names (reason `invalid_content`). These rules apply on every instance, whether or not the CI token broker is configured.

The broker SHALL apply the event rule of PLAT-DATA-25 to a federated credential of a `github` provider: a credential that does not set `events` accepts only `push`, `schedule`, and `workflow_dispatch` runs. A repository whose CI acts as the account on other events, for example `issues` or `workflow_run`, SHALL list them in the credential.

A change to the declaration SHALL apply from the next import pass, and the broker SHALL use the stored credentials from the next request. A federated token issued earlier MAY remain valid until its `exp`.

A CI token matches a federated credential under the claim matching rule of PLAT-DATA-25. A `CIProvider` that a federated credential references SHALL NOT be deletable (`ci-trust-ext-api.spec.md`, PLAT-CITR-05).

#### Scenario: PLAT-PSA-24.01 -- A user cannot make another repository's CI act as their account

- GIVEN user-x holds `gateway:creator`
- WHEN user-x creates the account `fullsend-hosted` over REST with a federated credential that trusts `repository: openshift-online/hypershell`
- THEN the API SHALL return `403 Forbidden` with `federated_credentials_import_only`
- AND no account and no Keycloak client SHALL be created
- AND no CI run of `openshift-online/hypershell` SHALL be able to act as an account of user-x

#### Scenario: PLAT-PSA-24.02 -- Owners and platform admins cannot add federated credentials

- GIVEN the REST-created account `fleet-bot` and the imported account `fullsend-hosted`
- WHEN an owner or a `platform:admin` patches either account with `federated_credentials`, including an empty list
- THEN the API SHALL return `403 Forbidden` with `federated_credentials_import_only`
- AND the federated credentials of both accounts SHALL be unchanged
- AND a caller who cannot see `fullsend-hosted` SHALL get the same `403` response for the same request, not `404`

#### Scenario: PLAT-PSA-24.03 -- Subject key from another forge is refused

- GIVEN the `CIProvider` `gitlab-cee` has `forge` `gitlab`
- WHEN a `.hypershell` declaration adds a credential for `gitlab-cee` whose subject sets `workflow_ref`, or one whose subject sets `events`
- THEN the import SHALL refuse that account and report the invalid credential with the reason `field_not_supported_by_provider`
- AND the stored federated credentials of the account SHALL be unchanged

#### Scenario: PLAT-PSA-24.04 -- At most 20 federated credentials

- GIVEN a `.hypershell` declaration of an account with 21 federated credentials
- WHEN the import runs
- THEN the import SHALL refuse that account
- AND the stored federated credentials SHALL be unchanged

#### Scenario: PLAT-PSA-24.05 -- A credential cannot list pull_request_target

- GIVEN the imported account `fullsend-hosted` of R1, whose credential `fullsend-main` for the `github` `CIProvider` `github-actions` sets `events` `[issues, push]`
- WHEN a commit changes the declaration so that `fullsend-main` sets `events` `[issues, pull_request_target]`
- THEN the import SHALL refuse that account, and the `Repository` `status` SHALL report `PlatformServiceAccount/fullsend-hosted: event_not_allowed:` with a detail that names `fullsend-main`
- AND the stored credential SHALL keep `subject_events` `[issues, push]`

#### Scenario: PLAT-PSA-24.06 -- Listed events are imported and shown

- GIVEN a `.hypershell` declaration of `fullsend-hosted` whose credential `fullsend-main` sets `environment` `fullsend` and `events` `[workflow_run, issues, push, schedule, workflow_dispatch]`
- WHEN the import runs
- THEN the stored credential SHALL have `subject_environment` `fullsend` and `subject_events` `[issues, push, schedule, workflow_dispatch, workflow_run]`
- AND the REST representation of the account SHALL carry them as `subject.environment` and `subject.events`
- AND a second import pass over the same declaration SHALL change nothing

### Requirement: PLAT-PSA-25 -- Federated Tokens

The CI token broker (`ci-trust-ext-api.spec.md`, PLAT-CITR-17) SHALL issue a federated token for a PlatformServiceAccount only when all of these hold:

1. The request names the account in `service_account`, and a non-deleted account has that name.
2. The account is an imported account (`repository_id` is set). The broker SHALL treat a REST-created account as if it did not match, so that a REST-created account can never be the target of a federated exchange.
3. The account's status is `ready` or `degraded`, and no disable is recorded for it (`disabled_at` is `null`). A disable therefore stops federated tokens as soon as the API accepts it, before Keycloak converges (PLAT-PSA-12).
4. The account's `IdentityReady` condition is `True` (PLAT-PSA-29). The control plane sets it to `True` only when the account ServiceAccount exists and the account's service-account client trusts it, and to `False` with a reason in every other state, including a disabled account.
5. The CI token passes verification against the request's `CIProvider` (PLAT-CITR-17).
6. The CI token matches at least one federated credential of the account whose `provider` is the request's `CIProvider`, under the claim matching rule and the forge identity binding of `data-model.spec.md` PLAT-DATA-25: the token's forge identity equals the recorded forge identity of the account's importing `Repository` (PLAT-DATA-37).
7. In the verification mode `enforce` (`data-model.spec.md`, PLAT-DATA-44), the account's importing `Repository` is `Verified` (PLAT-DATA-38). The broker SHALL refuse an account of a `Repository` in any other state, and of a deleted `Repository`. In the mode `observe` the broker SHALL NOT make this check, and applies the forge identity binding of check 6 as PLAT-DATA-25 defines for that mode.
8. The requested `audience` is one of:
   - `hypershell-api`;
   - the ID of a gateway on which the account user holds a live role; or
   - `hypershell-sdlc-telemetry`, the audience of the SDLC telemetry ingest (`sdlc-agent-runtime-telemetry.spec.md`, SDLC-AGT-18), and the account's `Repository` is on the telemetry allowlist below.

When any condition fails, the broker SHALL refuse the request as PLAT-CITR-17 defines, with the same response for every cause, and SHALL NOT call Keycloak or the Kubernetes API.

A federated token SHALL have the same subject and the same account user as a Client Credentials token of the same account (PLAT-PSA-01). It SHALL live at most 180 seconds and SHALL come with no refresh token (`ci-trust-ext-api.spec.md`, PLAT-CITR-24); the account's service-account client issues tokens within that lifetime (`access.token.lifespan`, `175` by default and never more than `180`, PLAT-PSA-29). The limits of PLAT-PSA-01 for Client Credentials tokens of REST-created accounts do not apply to it. Its audience and roles SHALL follow the requested `audience`, one resource server per token (PLAT-PSA-07):

| `audience` | Client scope (the `scope` parameter) | Token |
| --- | --- | --- |
| `hypershell-api` | `hypershell-api-access` (the management scope) | A management token. The management API SHALL authorize it through the account user, exactly as PLAT-PSA-08 defines, so a gateway that a CI run creates with it has the account user as its first `gateway:owner` and shows the account as its creator (PLAT-DATA-36). |
| A gateway ID | `hs-gw-{gateway client ID}` (the gateway scope of that gateway, PLAT-PSA-09) | A gateway token for that gateway only, with the account's OpenShell roles on it (PLAT-PSA-09). |
| `hypershell-sdlc-telemetry` | `hypershell-sdlc-telemetry` (the telemetry scope, PLAT-PSA-29) | A token whose only audience is `hypershell-sdlc-telemetry` and that carries no HyperShell or OpenShell role. The management API and every gateway reject it. When the token that Keycloak returns does not carry exactly the requested audience, the broker SHALL return the same refusal and no token. |

Every federated token for one account SHALL carry the account's subject, whatever the subject claim of the CI token. Obtaining a federated token SHALL NOT create a Keycloak user.

**Telemetry allowlist.** The broker SHALL enforce the telemetry allowlist itself. It SHALL request the `hypershell-sdlc-telemetry` audience from Keycloak only for an account whose importing `Repository` has a normalized `url` (`data-model.spec.md`, PLAT-DATA-10) that equals an entry of the API server setting `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` (`ci-trust-ext-api.spec.md`, PLAT-CITR-19), compared ASCII case-insensitively. The allowlist follows the account and its `Repository`, not a claim of the CI token: a federated exchange runs no CI identity provider mapper, so no claim-keyed Keycloak mapper can grant or restrict this audience. For any other account, a request for this audience SHALL get the same refusal as every other cause, with no Keycloak call.

**How the API server obtains a federated token.** After every condition holds, the broker SHALL:

1. Request a token for the account ServiceAccount with the Kubernetes TokenRequest API: `POST /api/v1/namespaces/<HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE>/serviceaccounts/hs-psa-<lowercase account ID>/token`, with the realm issuer as the only audience, `expirationSeconds` `600`, and no bound object. It SHALL use the API server's own in-cluster credentials (`ci-trust-ext-api.spec.md`, PLAT-CITR-19, "Kubernetes access").
2. Request a Client Credentials token at the Keycloak token endpoint with `grant_type` `client_credentials`, `client_assertion_type` `urn:ietf:params:oauth:client-assertion-type:jwt-bearer`, `client_assertion` (the token of step 1), and the client scope of the table above as the only value of `scope`. The request SHALL NOT carry a `client_id` form field. Keycloak selects the account's client from the assertion issuer and `sub`. Keycloak 26.6 and later refuse a request whose `client_id` differs from the assertion `sub` (`outside-prober.spec.md`, OBS-PRB-06), and the `sub` of the account ServiceAccount token is not the client ID. The broker relies on the Keycloak configuration below, where only the account's client trusts that `sub`.

The broker SHALL make both requests only after it has recorded the CI token as accepted (PLAT-CITR-24). It SHALL request a new ServiceAccount token for each federated token, and SHALL discard it when the Keycloak request ends. The ServiceAccount token and the federated token SHALL follow the handling rules of PLAT-PSA-03: they SHALL NOT be returned by any API except the federated token as the broker's response, and they SHALL NOT enter the PostgreSQL record, an event, a log, a metric label, or a trace attribute. The API server SHALL NOT hold the Keycloak administrator credential for this purpose, and no client secret SHALL exist for an imported account.

**Keycloak configuration.** Keycloak selects the client of a client assertion from the identity provider and the assertion `sub` only, so each imported account has its own account ServiceAccount, and its service-account client trusts only `system:serviceaccount:<HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE>:hs-psa-<lowercase account ID>` as `jwt.credential.sub`. The control plane converges the ServiceAccount, the client, and the client scopes of the table above, and writes the account's `IdentityReady` condition (PLAT-PSA-29). Because only the API server can request a token for an account ServiceAccount, the broker is the only gate for the telemetry audience.

**Refused client assertion.** When Keycloak refuses the client assertion of a federated exchange (`invalid_client` or `unauthorized_client`), for example because the realm has no `kubernetes` identity provider or the provider does not trust the hub cluster's service-account issuer, the broker SHALL return the Keycloak failure response of PLAT-CITR-17 (`502 Bad Gateway`, `ci_exchange_failed`) with no token. It SHALL publish a typed refusal fact: a structured log record with the event `psa.federated_assertion_refused`, the account ID, the requested audience, and the Keycloak `error` code, and an increment of the counter `hypershell_psa_federated_assertion_refused_total{error}`, where `error` is `invalid_client`, `unauthorized_client`, or `other`. The fact SHALL carry no CI token, no client assertion, no access token, and no Keycloak `error_description`. The fact is the operator signal for a missing or misconfigured identity provider that the control plane cannot see (PLAT-PSA-29, Kubernetes identity provider). The broker SHALL NOT change the `IdentityReady` condition; only the control plane writes it.

#### Scenario: PLAT-PSA-25.01 -- CI run creates a gateway as the account

- GIVEN the imported account `fullsend-hosted` has a credential that matches the CI run's token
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

#### Scenario: PLAT-PSA-25.05 -- A REST-created account is never a federation target

- GIVEN the REST-created account `fleet-bot`
- WHEN a CI run of any repository requests a token with `service_account` `fleet-bot`
- THEN the broker SHALL return the same `403 Forbidden` response as for an unknown account
- AND it SHALL NOT call Keycloak

#### Scenario: PLAT-PSA-25.06 -- Telemetry token

- GIVEN `fullsend-hosted` was imported by `Repository` R1 with `url` `https://github.com/openshift-online/hypershell`
- AND `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` contains `https://github.com/openshift-online/hypershell`
- AND `fullsend-hosted` has a credential that matches the CI run's token
- WHEN the run requests a token for `fullsend-hosted` with `audience` `hypershell-sdlc-telemetry`
- THEN the token's only audience SHALL be `hypershell-sdlc-telemetry`
- AND the management API and every gateway SHALL reject it

#### Scenario: PLAT-PSA-25.07 -- No telemetry token for an account outside the allowlist

- GIVEN the imported account `acme-ci` of `Repository` R2 with `url` `https://github.com/acme/app`
- AND `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` does not contain that URL
- WHEN a CI run of `acme/app` whose token matches a credential of `acme-ci` requests a token with `audience` `hypershell-sdlc-telemetry`
- THEN the broker SHALL return the same `403 Forbidden` response as for a token that no trust matches
- AND it SHALL NOT call Keycloak

#### Scenario: PLAT-PSA-25.08 -- The registration check of the broker applies only in enforce

- GIVEN the imported account `ci-bot`, whose importing `Repository` R1 is `Unverified` with `forge_repository_id` `123` and `forge_owner_id` `456`
- AND a CI token of R1's repository that matches a federated credential of `ci-bot` and has `repository_id` `123` and `repository_owner_id` `456`
- WHEN the CI run posts the token with `service_account` `ci-bot` to an instance in the verification mode `observe`
- THEN the broker SHALL return a token for `ci-bot` (`data-model.spec.md`, PLAT-DATA-44)
- AND the same request to an instance in the mode `enforce` SHALL get `403 Forbidden` with `ci_token_rejected`
- AND in both modes a token with `repository_id` `789` SHALL get `403 Forbidden` with `ci_token_rejected`

#### Scenario: PLAT-PSA-25.09 -- Account whose identity is not ready

- GIVEN the imported account `acme-ci` is enabled, and its `IdentityReady` condition is `False` with reason `ServiceAccountPending`
- WHEN a CI run whose token matches a credential of `acme-ci` requests a token for it
- THEN the broker SHALL return the same `403 Forbidden` response as for a token that no trust matches
- AND it SHALL NOT call Keycloak or the Kubernetes API

#### Scenario: PLAT-PSA-25.10 -- Broker authenticates with the account's own ServiceAccount

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is `hypershell-psa`, and the imported account with ID `35GtY7Example` is ready
- WHEN a matching CI run requests a token for it with `audience` `hypershell-api`
- THEN the broker SHALL request a token for the ServiceAccount `hs-psa-35gty7example` in `hypershell-psa`, with the realm issuer as its audience and `expirationSeconds` `600`
- AND it SHALL send that token as the `client_assertion` of a Client Credentials grant with `scope` `hypershell-api-access` and no `client_id` form field
- AND the token that Keycloak returns SHALL have `azp` `hs-psa-35GtY7Example`
- AND neither token SHALL appear in a log line

#### Scenario: PLAT-PSA-25.11 -- Refused client assertion is a typed fact

- GIVEN the imported account `acme-ci` reports `IdentityReady` `True`
- AND the realm's `kubernetes` identity provider was deleted after the client of `acme-ci` converged
- WHEN a CI run whose token matches a credential of `acme-ci` requests a token with `audience` `hypershell-api`
- THEN Keycloak SHALL refuse the client assertion, and the broker SHALL return `502 Bad Gateway` with `ci_exchange_failed` and no token
- AND the broker SHALL log the event `psa.federated_assertion_refused` with the ID of `acme-ci`, the audience `hypershell-api`, and the Keycloak `error` code, and SHALL increment `hypershell_psa_federated_assertion_refused_total` for that `error`
- AND the log record SHALL contain no CI token, no client assertion, and no access token
- AND the `IdentityReady` condition of `acme-ci` SHALL be unchanged by the broker

### Requirement: PLAT-PSA-26 -- Declarative Manifest

A PlatformServiceAccount manifest is the `.hypershell` declaration of an imported account. It SHALL have this shape:

```yaml
apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: fullsend-hosted
  description: Hosted Fullsend SDLC agents
spec:
  owners: [jsell-rh]
  cost_center: hypershell-sdlc
  federated_credentials:
    - name: fullsend-main
      provider: github-actions
      subject:
        repository: openshift-online/hypershell
        environment: fullsend
        workflow_ref: openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main
        events: [issues, workflow_run, push, schedule, workflow_dispatch]
```

| Field | Required | Rule |
| --- | --- | --- |
| `metadata.name` | Yes | The account `name`. Unique platform-wide (see "Data Model"). |
| `metadata.description` | No | The account `description`. |
| `spec.owners` | Yes | 1 to 20 distinct HyperShell usernames of human users. They are the owners of the account (PLAT-PSA-27). |
| `spec.cost_center` | No | The account `cost_center`, under the format rule in "Data Model". |
| `spec.federated_credentials` | Yes | 1 to 20 federated credentials (PLAT-PSA-24). |

A manifest SHALL NOT contain any other field. In particular, it SHALL NOT declare a client secret, an authentication mode, or a server-managed field (status, account user, client ID, subject, `repository_id`).

`hsctl apply` SHALL refuse a `PlatformServiceAccount` document before it sends any request. It SHALL exit with a non-zero status, and the message SHALL say that a PlatformServiceAccount with federated credentials is declared only in the `.hypershell` root of a registered `Repository`, and that `hsctl create platformServiceAccount` creates an account with a client secret.

`hsctl apply` SHALL check the `kind` of every document after it loads all input (`-f` with a file, a directory, or standard input, and `-k` after the kustomize render) and before it sends the first request. When one or more documents have the `kind` `PlatformServiceAccount`, `hsctl apply` SHALL apply none of the documents, also with `--dry-run`, and the message SHALL name each refused document by its `metadata.name`. It SHALL refuse the document whatever its content, also when it has no `spec.federated_credentials`. This refusal is a client-side guard. The API refusals of PLAT-PSA-24 remain the enforcement point for every other client.

#### Scenario: PLAT-PSA-26.01 -- Apply refuses the Kind

- GIVEN a `PlatformServiceAccount` manifest
- WHEN a user, including a `platform:admin`, runs `hsctl apply` with it
- THEN `hsctl` SHALL exit with a non-zero status and send no request
- AND the message SHALL name the `.hypershell` declaration and `hsctl create platformServiceAccount`

#### Scenario: PLAT-PSA-26.03 -- Apply refuses a whole input that contains the Kind

- GIVEN a multi-document file with a `Gateway` document `gw-a` followed by a `PlatformServiceAccount` document `fullsend-hosted`
- WHEN a user runs `hsctl apply -f` with the file, with or without `--dry-run`
- THEN `hsctl` SHALL exit with a non-zero status, send no request, and create no `Gateway` `gw-a`
- AND the message SHALL name `fullsend-hosted`
- AND the same input without the `PlatformServiceAccount` document SHALL apply `gw-a` as before

#### Scenario: PLAT-PSA-26.02 -- Manifest without owners

- GIVEN a `.hypershell` root declares a `PlatformServiceAccount` without `spec.owners`
- WHEN the import runs
- THEN the import SHALL refuse that account and report that `spec.owners` is required

### Requirement: PLAT-PSA-27 -- Imported Accounts

`PlatformServiceAccount` SHALL be an importable Kind (`data-model.spec.md`, PLAT-DATA-11). The `RepositoryReconciler` SHALL write a declared account through the API server's gRPC write path (PLAT-PSA-28) as the control-plane import identity (`security/rbac-enforcement.spec.md`, SEC-RBAC-09 and SEC-RBAC-38). The API server SHALL provision an imported account as PLAT-PSA-01 and PLAT-PSA-23 define, SHALL set `repository_id` from the reconciled `Repository`, and SHALL leave `created_by_user_id` `null`. The import SHALL create, update, and prune imported accounts per `Repository`, SHALL be idempotent against unchanged repository state, and SHALL NOT write or prune an account that is REST-created or that another `Repository` imported.

The import SHALL refuse a declared account, write nothing for it, and report the reason for it, when any of these holds:

1. **Invalid manifest.** The manifest breaks PLAT-PSA-26, for example it has no `spec.owners`, or it has a field that PLAT-PSA-26 does not define.
2. **Trust of another repository (self-trust).** A federated credential's `subject.repository` (forges `github` and `forgejo`) or `subject.project_path` (forge `gitlab`) is not the importing `Repository`'s own repository path, or the referenced `CIProvider`'s `forge` is not the `Repository`'s `provider`. The repository path SHALL be the path of the normalized `Repository.url` (PLAT-DATA-10) without the leading `/`, compared ASCII case-insensitively. A repository can never declare an identity that another repository's CI can use.
3. **Owner that cannot own.** A `spec.owners` entry is not a user in the Keycloak realm directory, or it is the username of an account user of any PlatformServiceAccount (PLAT-PSA-22, step 1). The import SHALL resolve each username as an owner add by username does (PLAT-PSA-22, steps 2 and 4).
4. **Name taken (no adoption).** A non-deleted account with the same `name` exists, and its `repository_id` is `null` or names another `Repository`. The import SHALL report a conflict for that account.
5. **Repository not verified.** The importing `Repository`'s `import_allowed` is `false` (`data-model.spec.md`, PLAT-DATA-38), or it is not the import holder of its repository (PLAT-DATA-44, "Import source"). The import SHALL then refuse every PlatformServiceAccount of that `Repository`. Each repository has at most one import holder, so the self-trust check of refusal 2 has one owner for each repository. Another `Repository` with the same normalized `url` SHALL NOT refuse the import of the import holder: a later registration of the same repository that has not verified does not change the import holder and does not stop its import (PLAT-DATA-44, "A later duplicate never stops the holder").
6. **Invalid content.** The declared fields fail the validation of PLAT-PSA-14 or PLAT-PSA-24. The reason is `field_not_supported_by_provider` or `event_not_allowed` when PLAT-PSA-24 names it for the failure, and `invalid_content` otherwise.
7. **Not the repository's own default branch and root.** The content that the import read is not the `.hypershell` root of the default branch that the forge reports at import time (for a `github` `Repository`, the `default_branch` of the GitHub repository API). This holds when the branch that the import reads (`Repository.default_branch`, or `main` when it is unset) is not that forge default branch, or when `Repository.import_path`, without a leading `./` and without leading and trailing `/`, is set and is not `.hypershell`. It also holds when the import cannot read the forge default branch. The import SHALL then refuse every PlatformServiceAccount declared in that content.

A refused declaration SHALL NOT stop the import of the other declarations. When an account imported earlier is refused, it SHALL keep its last imported state and SHALL NOT be pruned.

**Default branch and root only.** `Repository.default_branch` and `Repository.import_path` SHALL NOT select which PlatformServiceAccount declarations are imported. The user who registers a `Repository` sets both fields at create, so without refusal 7 that user could point the import at content that the user controls, for example a branch, a tag, a pull request ref, or a test fixture directory, and declare an account that the repository's real CI then uses. For the `import_source` `verified_commit` the import reads every importable Kind from that root (`data-model.spec.md`, PLAT-DATA-10, "Import source"), so refusal 7 can hold only in the legacy import (`data-model.spec.md`, PLAT-DATA-44, "Import source"), in which the other importable Kinds keep the `default_branch` and `import_path` behavior. While refusal 7 holds for a `Repository`, the import SHALL NOT create, change, or prune any PlatformServiceAccount of that `Repository`. The import SHALL read the forge default branch on each pass of a `Repository` that owns an imported account or whose rendered content declares one, also when the conditional fetch of `control-plane.spec.md` (CTRL-CORE-06) finds no change on the branch that the import reads.

**Reporting.** The import SHALL write each refusal of this requirement, and each refused prune, to the `Repository` `status` field (PLAT-DATA-10), which `hsctl get repository` shows (CLI-EXT-03). The import SHALL check the manifest against PLAT-PSA-26 before it calls the API server, and SHALL report `invalid_manifest` for a break without a write. When the API server refuses a write, the import SHALL take the reason code from the refusal (PLAT-PSA-28). The API server uses the same reason codes, so one error has one code on both paths. Each report SHALL name the declared account and one reason code: `invalid_manifest`, `foreign_repository`, `invalid_owner`, `name_taken`, `repository_not_verified`, `invalid_content`, `field_not_supported_by_provider`, `event_not_allowed`, `not_default_branch_root`, or `prune_refused`. For `not_default_branch_root`, the report SHALL also name the branch and the path that the import read and the forge default branch, or say that the forge default branch could not be read. A report SHALL contain no secret and no token. The import SHALL remove a report when its cause no longer holds.

**Import errors.** An import error is a failure of the PlatformServiceAccount phase of a pass that is not a refusal: a call to the API server that fails without a reason of PLAT-PSA-28 (for example `Unavailable` at step 1, or `Unavailable` when the realm directory is not available at step 7), or a failure in the control plane before the call. A failure to read or render the content of a `Repository` whose import is allowed is also an import error ("Content line" below). The import SHALL write each import error of a pass to the `Repository` `status` with the reason category `import_error`, so that the `status` names the failure that stops the import and keeps no reason that the pass did not find. `import_error` is not an `ErrorInfo` reason: the API server never returns it, and only the import writes it.

- **Account line.** An import error of one declared or owned account SHALL be the line `PlatformServiceAccount/<name>: import_error: <operation> failed (<code>)`, followed by `: <message>` when `<message>` is not empty. `<operation>` is the API server call that failed: `create`, `update`, `delete`, or `disable`.
- **Phase line.** An import error that is not tied to one account SHALL be the line `PlatformServiceAccount: import_error: <operation> failed (<code>)`, followed by `: <message>` when `<message>` is not empty. `<operation>` is `list owned accounts` when the import cannot list the accounts of the `Repository` (`ListPlatformServiceAccounts`), and `list CI providers` when it cannot read the `CIProvider` registry that resolves each credential's `provider`. A pass SHALL write at most one phase line for each operation, also when the failure stops more than one declaration. When the import cannot list the accounts of the `Repository`, it SHALL create, change, prune, and disable no account in that pass, and the phase line SHALL be the only line. When it cannot read the `CIProvider` registry, it SHALL still report each refusal that it can find without the registry, for example `invalid_manifest`.
- **Failure before the call.** A failure in the control plane before a call SHALL take the `<operation>` of the call that it stops, with the code `Unknown` ("Code"). When it is not tied to one account, it SHALL be one phase line. When the import writer of the control plane cannot write a `PlatformServiceAccount`, the import stops before its first call, so the phase line SHALL be `PlatformServiceAccount: import_error: list owned accounts failed (Unknown): the import writer cannot write PlatformServiceAccount`, and the rule for a failed list applies: the import creates, changes, prunes, and disables no account, and this phase line is the only line. A `Repository` that declares no `PlatformServiceAccount` gets no line for this failure. Source: spec review of #1428 (resolved gap 1), from the "Code" rule and the one-phase-line rule.
- **Content line.** When a pass of a `Repository` whose `import_allowed` is `true` (`data-model.spec.md`, PLAT-DATA-38) cannot read or render the content that its `import_source` selects (`data-model.spec.md`, PLAT-DATA-11, steps 2 and 3), the import SHALL write the line `Repository: import_error: <operation> failed`, followed by ` at <commit>` when the pass knows the commit that it read, and by `: <message>` when `<message>` is not empty. `<operation>` is `fetch` when the read of the content fails, for example when no file is under the path that the import reads, the forge tree is truncated, or a forge request fails, and `render` when the Kustomize build fails or the rendered content has a declaration that the import cannot take, for example an importable declaration with no `metadata.name`. `<commit>` is the 40-hex commit that the pass read: the verified commit for the `import_source` `verified_commit`, and the probed head commit of `default_branch` for `legacy` (PLAT-DATA-11, "Source commit"). `<message>` is the error text of the failed read or render after the "Message" steps below, so that it names the path or the declaration that failed and the cause. The pass reaches no PlatformServiceAccount phase, so the content line SHALL be the only line of the value. The pass SHALL create, change, prune, and disable no resource of the `Repository`. A later pass that reads and renders the content writes the value of that pass, so the content line goes away with its cause.
- **Refused import.** A pass of a `Repository` whose `import_allowed` is `false` reads the content only to find the declared accounts that refusal 5 reports. A failed read or render of such a pass stops no import, and the verification state and the registration guidance already tell the registrant what to do (`data-model.spec.md`, PLAT-DATA-45). Such a pass SHALL write no content line and SHALL leave the value unchanged. Thus a `Pending` registration whose repository has no `.hypershell` directory yet gets no content line while its import is refused. Source: issue #1464, which leaves this rule to the spec.
- **Code.** `<code>` SHALL be the canonical name of the gRPC status code of the error, for example `Unavailable` or `DeadlineExceeded`. It SHALL be `Unknown` when the error carries no gRPC status.
- **Message.** `<message>` SHALL be the gRPC status message of the error, not the chain of wrapped errors, and for a content line the error text of the failed read or render, after these steps in this order:
  1. Make it one line, as for `<detail>` ("Status format").
  2. Replace each of these with `[redacted]`: a URL (`<scheme>://` up to the next white space); an IPv4 or IPv6 address, with its port when present; a host name with a port (`<host>:<port>`); a dotted host name whose last label is `svc`, `local`, or `internal`; the credential that follows `Bearer ` or `Basic `; a JSON Web Token (three base64url segments joined by `.`, the first starting with `eyJ`); the value of a `<key>=<value>` or `<key>: <value>` pair whose key contains, ASCII case-insensitively, `token`, `secret`, `password`, `credential`, `authorization`, `apikey`, or `api_key`; and each run of 32 or more characters from `A`-`Z`, `a`-`z`, `0`-`9`, `+`, `/`, `=`, and `_`. The redacted credential after `Bearer ` or `Basic `, and the redacted value of a `<key>=<value>` or `<key>: <value>` pair, SHALL end at the next white space, as a URL does. The words `Bearer`, `Basic`, and the key SHALL stay. `Bearer` and `Basic` match ASCII case-insensitively, as an HTTP authorization scheme does. Source: spec review of #1428 (resolved gap 2), from the URL rule.
  3. Cut the result to at most 300 characters (Unicode code points). A cut message SHALL end with `...`, inside the 300 characters.

  Thus `<message>` contains no token, no secret value, and no internal host name, and its length is at most 300 characters. The import SHALL remove an import error line when a later pass no longer finds that import error.
- **Logs.** The import SHALL log each import error once per pass, with `repository_id`, the account name (none for a phase line and a content line), `<operation>`, and `<code>` (none for a content line). The log entry follows the secret rules of `standards/security/security.spec.md` (SEC-STD-01).

**Status format.** The `RepositoryReconciler` SHALL be the only writer of the `Repository` `status`. The value SHALL hold one line for each report, in the form `PlatformServiceAccount/<name>: <reason>: <detail>`, and one line for each import error, in the form of "Import errors". A content line is the only line of its value. Otherwise the phase lines SHALL come first, ordered by `<operation>`. The account lines SHALL follow, ordered by account name and then by reason code, where `import_error` sorts with the reason codes. `<detail>` SHALL be on one line and SHALL name the item that failed, as PLAT-PSA-28 ("Refusals") defines for the API server message. When there is no report and no import error, the value SHALL be the empty string. The value SHALL describe only the pass that writes it: it SHALL keep no line of an earlier pass. A pass that runs the PlatformServiceAccount phase SHALL write the value also when that phase has import errors. The import SHALL write the value through the status-only `Repository` write of SEC-RBAC-38, and only when the new value differs from the stored value, so a pass over unchanged repository state, or a pass that finds the same import errors again, makes no write. A pass that fails to read or render the content writes the value as "Content line" and "Refused import" define. A pass that reads no content SHALL leave the value unchanged: a pass whose `import_source` selects no content (`data-model.spec.md`, PLAT-DATA-44), a pass that a forge rate limit postpones (`control-plane.spec.md`, CTRL-CORE-06), and a pass that ends because the `Repository` was deleted (CTRL-CORE-06, "Deleted Repository").

**Re-evaluation.** A pass that ends with at least one report or import error SHALL NOT count as a successful import for the conditional fetch (`control-plane.spec.md`, CTRL-CORE-06). The next pass SHALL read the content again and check each refused or failed declaration again, because the cause can go away without a commit: for example, an owner joins the realm directory, a conflicting account is deleted, the sole-owned gateway gets another owner, or the API server is available again. A later pass that imports the declaration SHALL replace its `import_error` line, as it replaces a report. A pass that ends with a report or import error, and a pass whose read or render of the content fails (also for a refused import), SHALL drop the commit that the conditional fetch recorded at an earlier successful import, so the next pass reads the content again also when the head is still that commit (for example, after a forge outage, or after a branch is reset to that commit).

**Owners.** The owners of an imported account SHALL be the users that its manifest lists in `spec.owners`. Each import pass SHALL converge the account's owners to that list. The owner maximum and the human-owner rule of PLAT-PSA-05 apply. The user who registered the `Repository` SHALL get no right on the account from the registration.

**Managed by the repository.** The REST API SHALL refuse a change of an imported account as PLAT-PSA-06 defines. The owners and a `platform:admin` MAY disable and enable it (PLAT-PSA-12). A disable is an emergency stop: the import SHALL NOT enable an account that is disabled, and SHALL NOT change the disabled state in any other case except the refused prune below.

**Gateways.** A gateway that an imported account creates SHALL be owned by the account user, not by the `Repository` (PLAT-PSA-08).

**Prune.** When a declaration is removed from the `.hypershell` root, the import SHALL delete the account under PLAT-PSA-13. When PLAT-PSA-13 refuses the delete because the account is the only owner of a gateway, the import SHALL disable the account, so that no CI run can act as it, and SHALL report the refusal. When the account is already disabled, the import SHALL NOT disable it again. It SHALL retry the delete on later import passes.

#### Scenario: PLAT-PSA-27.01 -- Repository declares its own CI identity

- GIVEN `Repository` R1 has `url` `https://github.com/openshift-online/hypershell`
- AND its `.hypershell` root declares the account `fullsend-hosted` with `spec.owners` `[jsell-rh]` and a credential that trusts `repository: openshift-online/hypershell` through the `github` `CIProvider` `github-actions`
- WHEN the import reconciler runs
- THEN `fullsend-hosted` SHALL exist with `repository_id` R1, no client secret, and `jsell-rh` as its only owner
- AND a re-run against unchanged repository state SHALL make no write

#### Scenario: PLAT-PSA-27.02 -- Import cannot trust another repository

- GIVEN `Repository` R1 has `url` `https://github.com/acme/app`
- WHEN its `.hypershell` root declares an account whose credential trusts `repository: other-org/tool`
- THEN the import SHALL refuse that account and create or change no account for it
- AND the other declarations of R1 SHALL still be imported

#### Scenario: PLAT-PSA-27.03 -- Self-trust ignores letter case

- GIVEN `Repository` R1 has `url` `https://github.com/OpenShift-Online/HyperShell.git`
- WHEN its `.hypershell` root declares an account whose credential trusts `repository: openshift-online/hypershell`
- THEN the self-trust check SHALL pass for that credential

#### Scenario: PLAT-PSA-27.04 -- Registrant gets no right on the account

- GIVEN user-r registered `Repository` R1 and is not a `platform:admin`
- AND R1 imported `fullsend-hosted` with `spec.owners` `[jsell-rh]`
- WHEN user-r gets, disables, or lists the owners of `fullsend-hosted`
- THEN the API SHALL return `404 Not Found`

#### Scenario: PLAT-PSA-27.05 -- Owners follow the manifest

- GIVEN the imported account `fullsend-hosted` is owned by user-a
- WHEN its manifest changes `spec.owners` to user-a and user-b and the import runs again
- THEN user-a and user-b SHALL be the owners of `fullsend-hosted`

#### Scenario: PLAT-PSA-27.06 -- REST cannot change an imported account

- GIVEN the imported account `fullsend-hosted`
- WHEN an owner or a `platform:admin` patches its `description`, adds an owner, or deletes it over REST
- THEN the API SHALL return `409 Conflict` with `service_account_managed_by_repository`
- AND the account SHALL be unchanged

#### Scenario: PLAT-PSA-27.07 -- Owner can stop an imported account

- GIVEN the imported account `fullsend-hosted`
- WHEN an owner disables it and the import runs again
- THEN `fullsend-hosted` SHALL stay `disabled`
- AND the CI token broker SHALL refuse every federated token for it

#### Scenario: PLAT-PSA-27.08 -- Removed declaration is pruned

- GIVEN `fullsend-hosted` was imported by R1 and solely owns no gateway
- WHEN its declaration is removed from R1's `.hypershell` root and the import runs
- THEN the import SHALL delete `fullsend-hosted`
- AND an account named `fleet-bot` that was created over REST SHALL NOT be deleted

#### Scenario: PLAT-PSA-27.09 -- No adoption of an existing account

- GIVEN an account named `ci-bot` was created over REST
- WHEN a `Repository` declares an account named `ci-bot`
- THEN the import SHALL refuse that declaration with a conflict
- AND the REST-created `ci-bot` SHALL be unchanged and SHALL have no federated credentials

#### Scenario: PLAT-PSA-27.10 -- Refused prune disables the account

- GIVEN `fullsend-hosted` was imported by R1 and is the only owner of gateway `fs-123`
- WHEN its declaration is removed from R1's `.hypershell` root and the import runs
- THEN `fullsend-hosted` SHALL stay in place with status `disabled`
- AND the import SHALL report the sole-ownership refusal
- AND the CI token broker SHALL refuse every federated token for it

#### Scenario: PLAT-PSA-27.11 -- Declaration on a non-default branch is refused

- GIVEN the forge reports `main` as the default branch of `https://github.com/openshift-online/hypershell`
- AND user-x registered `Repository` R1 for that URL with `default_branch` `user-x-branch` before verification, and R1 is in the legacy import (`data-model.spec.md`, PLAT-DATA-44)
- AND `.hypershell` on `user-x-branch` declares `fullsend-hosted` with `spec.owners` `[user-x]` and a credential that trusts `repository: openshift-online/hypershell`
- WHEN the import runs
- THEN the import SHALL create no account named `fullsend-hosted`
- AND the `status` of R1 SHALL report `not_default_branch_root` for `fullsend-hosted` and name `user-x-branch` and `main`
- AND a CI run of `openshift-online/hypershell` that requests `service_account` `fullsend-hosted` SHALL get `403 Forbidden`
- AND the other importable Kinds declared on `user-x-branch` SHALL still be imported in the legacy import

#### Scenario: PLAT-PSA-27.12 -- Declaration outside the .hypershell root is refused

- GIVEN `Repository` R1 is in the legacy import (`data-model.spec.md`, PLAT-DATA-44) and reads the forge default branch with `import_path` `tests/fixtures/hypershell`, set before verification
- WHEN the content at that path declares a PlatformServiceAccount and the import runs
- THEN the import SHALL refuse that account and report `not_default_branch_root`
- AND no PlatformServiceAccount of R1 SHALL be created, changed, or pruned while R1 stays in the legacy import

#### Scenario: PLAT-PSA-27.13 -- Restored declaration of a disabled account stays disabled

- GIVEN the import disabled `fullsend-hosted` after a refused prune (PLAT-PSA-27.10)
- WHEN the declaration of `fullsend-hosted` is added back to R1's `.hypershell` root and the import runs
- THEN the import SHALL converge the declared fields and remove the `prune_refused` report
- AND `fullsend-hosted` SHALL stay `disabled` until an owner or a `platform:admin` enables it (PLAT-PSA-12)

#### Scenario: PLAT-PSA-27.14 -- Report is written once and removed when its cause goes away

- GIVEN R1's `.hypershell` root declares `ci-bot` and `fullsend-hosted`, and `ci-bot` is the name of a REST-created account
- WHEN the import runs
- THEN the `status` of R1 SHALL be the one line `PlatformServiceAccount/ci-bot: name_taken: <detail>`, and `fullsend-hosted` SHALL be imported
- AND a second pass against unchanged repository state SHALL read the content again, SHALL change no account, and SHALL NOT write the `status`
- AND after the REST-created `ci-bot` is deleted, the next pass SHALL import `ci-bot` and SHALL set the `status` of R1 to the empty string

#### Scenario: PLAT-PSA-27.15 -- Forge default branch cannot be read

- GIVEN R1, in the legacy import (`data-model.spec.md`, PLAT-DATA-44), imported `fullsend-hosted` earlier
- AND the forge request for the default branch of R1's repository fails
- WHEN the import runs
- THEN the import SHALL create, change, prune, and disable no PlatformServiceAccount of R1
- AND the `status` of R1 SHALL report `not_default_branch_root` for each declared account and say that the forge default branch could not be read
- AND the other importable Kinds of R1 SHALL still be imported when R1 is in the legacy import (PLAT-DATA-44)

#### Scenario: PLAT-PSA-27.16 -- Refused prune is retried without a second disable

- GIVEN the import disabled `fullsend-hosted` after a refused prune, and `fullsend-hosted` is still the only owner of gateway `fs-123`
- WHEN the import runs again against unchanged repository state
- THEN the import SHALL try the delete again and SHALL NOT call the disable again
- AND after `fs-123` gets another owner, the next pass SHALL delete `fullsend-hosted` and remove the `prune_refused` report

#### Scenario: PLAT-PSA-27.17 -- Failed create replaces an earlier reason

- GIVEN the `status` of R1 is `PlatformServiceAccount/fullsend-hosted: invalid_owner: <detail>` from an earlier pass
- AND the manifest of `fullsend-hosted` is fixed at a new commit
- WHEN the next pass calls `CreatePlatformServiceAccount` for `fullsend-hosted` and the call fails with `Unavailable` and no reason
- THEN the `status` of R1 SHALL be the one line `PlatformServiceAccount/fullsend-hosted: import_error: create failed (Unavailable)`, followed by `: <message>` when the sanitized message is not empty
- AND the `status` SHALL NOT contain `invalid_owner`
- AND the import SHALL log the error once, with `repository_id` R1, `fullsend-hosted`, `create`, and `Unavailable`

#### Scenario: PLAT-PSA-27.18 -- CIProvider registry cannot be read

- GIVEN R1's `.hypershell` root declares `fullsend-hosted` and `ci-bot`, and the manifest of `ci-bot` has no `spec.owners`
- WHEN the import cannot read the `CIProvider` registry, and the call fails with `DeadlineExceeded`
- THEN the `status` of R1 SHALL be the two lines `PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)` and `PlatformServiceAccount/ci-bot: invalid_manifest: <detail>`, in this order, with `: <message>` after the first line when the sanitized message is not empty
- AND the import SHALL create and change no account for `fullsend-hosted` in that pass

#### Scenario: PLAT-PSA-27.19 -- Same import error is written once and removed when it goes away

- GIVEN a pass wrote `PlatformServiceAccount/fullsend-hosted: import_error: create failed (Unavailable)` to the `status` of R1
- WHEN the next pass fails with the same error and the same sanitized message
- THEN the import SHALL NOT write the `status` of R1
- AND when a later pass creates `fullsend-hosted` and finds no report, it SHALL set the `status` of R1 to the empty string

#### Scenario: PLAT-PSA-27.20 -- Import error message holds no secret and is bounded

- GIVEN a create of `fullsend-hosted` fails with `Internal` and the message `token=s3cr3t-value Bearer abc.def dial tcp 10.0.0.5:9000 hypershell-api.hypershell.svc`, followed by 1000 more characters of words separated by spaces
- WHEN the import writes the `status` of R1
- THEN the `import_error` line of `fullsend-hosted` SHALL contain none of `s3cr3t-value`, `abc.def`, `10.0.0.5`, `9000`, or `hypershell-api.hypershell.svc`
- AND its `<message>` SHALL be at most 300 characters and end with `...`

#### Scenario: PLAT-PSA-27.21 -- Refusals keep their reason codes

- GIVEN R1's `.hypershell` root declares `fullsend-hosted` with `spec.owners` `[ghost]`, and the realm directory has no user `ghost`
- WHEN the API server refuses the create with `InvalidArgument` and the reason `invalid_owner`
- THEN the `status` of R1 SHALL be the one line `PlatformServiceAccount/fullsend-hosted: invalid_owner: <detail>`
- AND it SHALL contain no `import_error` line

#### Scenario: PLAT-PSA-27.22 -- Import writer cannot write a PlatformServiceAccount

- GIVEN R1's `.hypershell` root declares `ci-bot`, and the `status` of R1 is `PlatformServiceAccount/ci-bot: invalid_owner: <detail>` from an earlier pass
- AND the import writer of the control plane cannot write a `PlatformServiceAccount`
- WHEN the import runs a pass for R1
- THEN the `status` of R1 SHALL be the one line `PlatformServiceAccount: import_error: list owned accounts failed (Unknown): the import writer cannot write PlatformServiceAccount`
- AND the import SHALL create, change, prune, and disable no account in that pass

#### Scenario: PLAT-PSA-27.23 -- Redacted values end at white space

- GIVEN a create of `fullsend-hosted` fails with `Unavailable` and the message `token=s3cr3t-value Bearer abc.def client_secret: hunter2 retry later`
- WHEN the import writes the `status` of R1
- THEN the `<message>` of the `import_error` line of `fullsend-hosted` SHALL be `token=[redacted] Bearer [redacted] client_secret: [redacted] retry later`

#### Scenario: PLAT-PSA-27.24 -- Content that cannot be read is reported

- GIVEN R1 has `import_allowed` `true` and the `import_source` `legacy`, reads `.hypershell` on `main`, and the head commit of `main` is `4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39`
- AND the `status` of R1 is `PlatformServiceAccount/ci-bot: invalid_owner: <detail>` from an earlier pass
- AND the repository has no file under `.hypershell` at that commit
- WHEN the import runs a pass for R1
- THEN the `status` of R1 SHALL be one line that starts with `Repository: import_error: fetch failed at 4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39: ` and whose `<message>` says that no file is under `.hypershell`
- AND the import SHALL create, change, prune, and disable no resource of R1 in that pass
- AND the import SHALL log the error once, with `repository_id` R1 and the operation `fetch`
- AND `hsctl get repository` for R1 SHALL show that line (`hsctl-extension-commands.spec.md`, CLI-EXT-03)

#### Scenario: PLAT-PSA-27.25 -- Content that cannot be rendered is written once and removed with its cause

- GIVEN R1 has the `import_source` `verified_commit` and the verified commit `9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c`
- AND the `kustomization.yaml` of its `.hypershell` root at that commit lists the resource `gateway.yaml`, which does not exist
- WHEN the import runs a pass for R1
- THEN the `status` of R1 SHALL be one line that starts with `Repository: import_error: render failed at 9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c: ` and whose `<message>` names `gateway.yaml`
- AND a second pass at the same commit that fails in the same way SHALL NOT write the `status` of R1
- AND after a new verified commit adds `gateway.yaml`, the next pass SHALL import the declarations and SHALL write a value that has no content line, the empty string when it finds no report

#### Scenario: PLAT-PSA-27.26 -- A refused import gets no content line

- GIVEN the `Pending` registration R2 has `import_allowed` `false`, and its repository has no `.hypershell` directory
- AND the `status` of R2 is the empty string
- WHEN the import runs a pass for R2 and the read of its content finds no file
- THEN the import SHALL NOT write the `status` of R2
- AND for the `Unverified` registration R3 with `import_allowed` `false` and the `status` `PlatformServiceAccount/ci-bot: repository_not_verified: <detail>`, a pass whose read of the content fails SHALL leave that `status` unchanged

#### Scenario: PLAT-PSA-27.27 -- A content line holds no secret and is bounded

- GIVEN the `kustomization.yaml` of R1 lists the remote resource `https://ci-user:s3cr3t@git.example.com/acme/base.git`, and the render fails with a message that contains that URL, followed by 1000 more characters of words separated by spaces
- WHEN the import writes the `status` of R1
- THEN the content line SHALL contain neither `s3cr3t` nor `ci-user`
- AND its `<message>` SHALL be at most 300 characters and end with `...`

### Requirement: PLAT-PSA-28 -- Import Write Path

The API server SHALL serve the gRPC service `hypershell.v1.PlatformServiceAccountService`. It is the only path that creates an imported account, changes it, or sets federated credentials (PLAT-PSA-24, PLAT-PSA-27).

**Authorization.** Every method SHALL require the import metadata `x-hypershell-import-repository-id`. That metadata names the `Repository` that the caller reconciles, and the `Repository` SHALL exist. Every method SHALL be authorized only for a control-plane identity, under SEC-RBAC-09 and SEC-RBAC-38. A user caller, including a `platform:admin`, SHALL get `PermissionDenied` from every method. The API server SHALL set `repository_id` only from the metadata. No request message SHALL have a `repository_id` field.

| Method | Effect |
| --- | --- |
| `ListPlatformServiceAccounts` | Returns, in pages, only the non-deleted accounts whose `repository_id` is the metadata `Repository`. |
| `GetPlatformServiceAccount` | Returns one account by ID. Returns `NotFound` when the account's `repository_id` is not the metadata `Repository`. |
| `CreatePlatformServiceAccount` | Creates an imported account from the declared fields. |
| `UpdatePlatformServiceAccount` | Replaces the declared fields of an account of the same `Repository`. |
| `DeletePlatformServiceAccount` | Deletes an account of the same `Repository` under PLAT-PSA-13. |
| `DisablePlatformServiceAccount` | Disables an account of the same `Repository` after a refused prune (PLAT-PSA-27), under PLAT-PSA-12. |

The service SHALL have no method that enables an account or regenerates a secret, and no separate owner method: the create and update requests carry the owners.

**Declared fields.** The create and update requests SHALL carry the fields of the manifest (PLAT-PSA-26):

| Field | Rule |
| --- | --- |
| `name` | Create only. The account `name` (`metadata.name`). The update SHALL NOT change it. |
| `description` | Optional. |
| `cost_center` | Optional. The format rule of "Data Model". |
| `owners` | 1 to 20 distinct usernames (`spec.owners`). |
| `federated_credentials` | 1 to 20 entries. Each entry has `name`, `ci_provider_id`, and the subject keys `subject_repository`, `subject_project_path`, `subject_ref`, `subject_environment`, `subject_workflow_ref`, `subject_ref_protected` (an optional boolean), and `subject_events` (an optional list of event names, in a message field with presence, PLAT-DATA-25). The import resolves the manifest's `provider` name to `ci_provider_id` (`control-plane.spec.md`). An entry has no field for forge IDs: the broker reads the forge identity from the importing `Repository` (PLAT-DATA-25). |

An update SHALL replace every declared field with the request value. An optional field that the request omits SHALL clear the stored value. An update whose fields equal the stored state SHALL change nothing, including `updated_at`. An update SHALL NOT change `status` or `disabled_at`: a disabled account stays disabled.

Each response SHALL carry the account with the fields of the REST representation (`id`, `name`, `description`, `cost_center`, `status`, `repository_id`, the owner usernames, `federated_credentials`, `disabled_at`, `created_at`, and `updated_at`). It SHALL carry no client secret and no `connection` object.

**Order of checks.** The API server SHALL check a create or update in this order. It SHALL stop at the first refusal:

| Step | Check | gRPC code | Reason |
| --- | --- | --- | --- |
| 1 | Authorization, as above | `PermissionDenied` (`Unavailable` when the `Repository` lookup fails) | none |
| 2 | No adoption: on create, no non-deleted account has the `name`; on update, the account's `repository_id` is the metadata `Repository` | `AlreadyExists` on create, `PermissionDenied` on update | `name_taken` |
| 3 | Import allowed: the metadata `Repository`'s `import_allowed` is `true`, and it is the import holder of its repository (`data-model.spec.md`, PLAT-DATA-38 and PLAT-DATA-44) | `FailedPrecondition` | `repository_not_verified` |
| 4 | Manifest shape: `name` is set on create, and `owners` has 1 to 20 distinct usernames (PLAT-PSA-26) | `InvalidArgument` | `invalid_manifest` |
| 5 | Field validation: PLAT-PSA-14 for `cost_center`, PLAT-PSA-24 for the list and for each `subject` under the forge of its `CIProvider` (PLAT-DATA-25), and an existing `CIProvider` for each `ci_provider_id` | `InvalidArgument` | `field_not_supported_by_provider` for a subject key that the forge does not define, `event_not_allowed` for an `events` list that contains `pull_request_target`, and `invalid_content` for every other failure. The API server SHALL check the credentials in request order and report the first failure, with the order of checks of PLAT-DATA-25 within a subject |
| 6 | Self-trust (PLAT-PSA-27, refusal 2) | `PermissionDenied` | `foreign_repository` |
| 7 | Owners: each username is resolved as PLAT-PSA-22 steps 1, 2, and 4 define. A refusal at step 1 or step 2 refuses the write. | `InvalidArgument` | `invalid_owner` |

At step 7, the API server SHALL complete PLAT-PSA-22 steps 1 and 2 for every username before it creates any user record under PLAT-PSA-22 step 4. Thus a request with one valid owner and one unknown owner creates no user record. When the realm directory is not available at step 7, the API server SHALL return `Unavailable` with no reason. The import then keeps the last imported state, writes an import error for the account (PLAT-PSA-27, "Import errors"), and tries again on a later pass.

An update, delete, or disable of an account ID that does not exist or is deleted SHALL return `NotFound` with no reason. A delete or disable of an account whose `repository_id` is not the metadata `Repository` SHALL return `PermissionDenied` with the reason `name_taken`. A delete that PLAT-PSA-13 refuses because of sole gateway ownership SHALL return `FailedPrecondition` with the reason `prune_refused`.

**Refusals.** Each refusal that has a reason SHALL carry a `google.rpc.ErrorInfo` detail with the domain `hypershell.platform-service-accounts` and the reason from the table above. These reasons are the same codes that the import writes to the `Repository` `status` (PLAT-PSA-27). The status message SHALL name the account and the item that failed, for example the credential name or the owner username. It SHALL contain no secret and no token. A refused write SHALL change nothing and SHALL create no Keycloak object.

**Provisioning.** A create SHALL provision the account through the provisioner path of PLAT-PSA-01. It SHALL set `created_by_user_id` to `null`. The provisioner request SHALL say that the account is imported, so that the control plane applies the account ServiceAccount first and the service-account client gets no client secret (PLAT-PSA-23 item 5, PLAT-PSA-29). The API server SHALL NOT store, log, or return a client secret for an imported account. A create, an update, and a change of owners SHALL commit the account row, its owner rows, and its federated credential rows in one transaction.

#### Scenario: PLAT-PSA-28.01 -- Import creates an imported account

- GIVEN `Repository` R1 with `url` `https://github.com/acme/app` and the `github` `CIProvider` `github-actions`
- WHEN the control-plane identity calls `CreatePlatformServiceAccount` with R1's import metadata, `owners` `[user-a]`, and one credential that trusts `subject_repository` `acme/app`
- THEN the response SHALL carry the account with `repository_id` R1, user-a as the only owner, and the credential
- AND the response SHALL carry no client secret, and `secret_generated_at` SHALL be `null`

#### Scenario: PLAT-PSA-28.02 -- Refusal carries the reason for the Repository status

- GIVEN `Repository` R1 with `url` `https://github.com/acme/app`
- WHEN the control-plane identity calls `CreatePlatformServiceAccount` with R1's import metadata and a credential that trusts `subject_repository` `acme/other`
- THEN the call SHALL return `PermissionDenied` with an `ErrorInfo` reason `foreign_repository`
- AND no account, no credential, and no Keycloak object SHALL be created

#### Scenario: PLAT-PSA-28.03 -- Name of a REST-created account

- GIVEN the REST-created account `ci-bot`
- WHEN the control-plane identity calls `CreatePlatformServiceAccount` for `ci-bot` with R1's import metadata
- THEN the call SHALL return `AlreadyExists` with the reason `name_taken`
- AND `ci-bot` SHALL be unchanged

#### Scenario: PLAT-PSA-28.04 -- Update keeps a disabled account disabled

- GIVEN the imported account `fullsend-hosted` of R1 is disabled
- WHEN the control-plane identity updates its `description` with R1's import metadata
- THEN the description SHALL change
- AND the status SHALL stay `disabled` and `disabled_at` SHALL be unchanged

#### Scenario: PLAT-PSA-28.05 -- Refused prune, then disable

- GIVEN the imported account `fullsend-hosted` of R1 is the only owner of gateway `fs-123`
- WHEN the control-plane identity calls `DeletePlatformServiceAccount` with R1's import metadata
- THEN the call SHALL return `FailedPrecondition` with the reason `prune_refused`, and the account SHALL stay in place
- AND a following `DisablePlatformServiceAccount` call SHALL disable the account

#### Scenario: PLAT-PSA-28.06 -- List and get are scoped to the Repository

- GIVEN R1 imported `fullsend-hosted`, R2 imported `acme-ci`, and `fleet-bot` was created over REST
- WHEN the control-plane identity lists accounts with R1's import metadata
- THEN the list SHALL contain `fullsend-hosted` only
- AND a get of `acme-ci` or `fleet-bot` with R1's import metadata SHALL return `NotFound`

#### Scenario: PLAT-PSA-28.07 -- Unknown owner

- GIVEN the realm directory has no user `ghost`
- WHEN the control-plane identity creates an account with R1's import metadata and `owners` `[ghost]`
- THEN the call SHALL return `InvalidArgument` with the reason `invalid_owner`, and the message SHALL name `ghost`
- AND no user record SHALL be created
- AND a create with `owners` `[dana, ghost]`, where realm user `dana` has no HyperShell user record, SHALL get the same response and SHALL create no user record for `dana`

### Requirement: PLAT-PSA-29 -- Per-Account Identity Lifecycle

For each imported account, the control plane SHALL keep two objects:

- the **account ServiceAccount**: one Kubernetes ServiceAccount on the hub cluster, in a namespace that only holds account ServiceAccounts; and
- the account's **service-account client** in Keycloak (PLAT-PSA-01). Its federated client authentication trusts only the account ServiceAccount.

Keycloak selects the client of a federated client assertion only by the identity provider and the assertion `sub`. It refuses the assertion when two enabled clients match, and Keycloak 26.6 and later also refuse a request whose `client_id` differs from the assertion `sub`, so a federated grant sends no `client_id` (PLAT-PSA-25, OBS-PRB-06). Thus each imported account SHALL have its own ServiceAccount, and no two clients SHALL trust the same subject. The CI token broker authenticates as the client of an account with a short-lived token of that account's ServiceAccount (PLAT-PSA-25). No secret exists for this path.

The control plane SHALL converge both objects from any starting state, and SHALL report the result as the account's `IdentityReady` condition.

**Settings.** The control plane SHALL read these settings at start:

| Setting | Required | Default | Rule |
| --- | --- | --- | --- |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` | No | None | A DNS-1123 label. It is the namespace of the account ServiceAccounts on the hub cluster. |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL` | No | `10m` | A Go duration from `1m` to `1h`, inclusive. It is the interval of the full pass (below). |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER` | No | `system:serviceaccount:<HYPERSHELL_NAMESPACE>:hypershell-api-server` | `system:serviceaccount:<namespace>:<name>`, with a DNS-1123 label as the namespace and a DNS-1123 subdomain as the name. It is the API server identity that the namespace self-check reviews (below). |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS` | No | `175` | A decimal integer from `1` to `180`, inclusive, with no unit. An empty value is the same as an unset setting. It is the attribute `access.token.lifespan` of the client of every imported account (Service-account client, below). |

- For a value that breaks its rule, the control plane SHALL fail to start and SHALL name the setting.
- When `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is set and `HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_BIND_ADDRESS` is not set, the control plane SHALL fail to start and SHALL name both settings. Only the control plane that holds the Keycloak administrator credential can converge clients.
- When `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is not set, the control plane SHALL NOT run this reconciler and SHALL NOT take part in its leader election. A provision with `imported` set (PLAT-PSA-28) SHALL then return `FailedPrecondition` with a message that names the setting, and SHALL make no Kubernetes write and no Keycloak write.
- When `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is not set, the imported path SHALL make no Keycloak administrator call: no client read or write, no telemetry scope convergence, and no namespace self-check (#1294 Decision 25). The control plane that runs the provisioner with a Keycloak administrator client SHALL instead write `IdentityReady` `False` with reason `NotConfigured` for each imported account that has no `IdentityReady` condition or whose condition has reason `NotConfigured`. It writes only that condition, only when it changes, and with the account `generation` as `observed_generation`. It SHALL NOT replace a condition with another reason, because a control plane that has the setting wrote it; two writers would otherwise flip the condition forever. Every replica writes the same value, so this writer needs no leader election. `Delete` of an account still deletes its client through the provisioner, so that no client outlives its account.
- The deployment configuration sets the namespace setting only on the control plane of the hub cluster, the cluster whose service-account issuer the realm's `kubernetes` identity provider trusts. The CI token broker requests ServiceAccount tokens in the same namespace, so the deployment configuration SHALL give the API server the same value in its own setting of the same name (`ci-trust-ext-api.spec.md`, PLAT-CITR-19). Exception: the Kind development deployment sets the setting only on the API server and leaves it unset on the control plane, so no account converges there; the Kind broker integration test (`ci-trust-ext-api.spec.md`, PLAT-CITR-23.02) creates and removes its own account ServiceAccounts in that namespace (`deploy/kind/ci-broker.yaml`).

**Ownership and placement.** The deployment configuration (hypershell-gitops) creates and owns the namespace and the objects in "Deployment configuration" below. The control plane SHALL NOT create, change, or delete the namespace or any object in it, except account ServiceAccounts. On OpenShift, the registry pull secret of each account ServiceAccount belongs to the OpenShift service-account controller, and the control plane reads only its metadata (Account ServiceAccount match, below). A namespace that is missing, or in which the control plane has no rights, is a reported state (`NamespaceUnavailable`), not a state that the control plane repairs.

**Deterministic identity.** The account ID, not the account `name`, SHALL select every object. The account `name` SHALL NOT appear in an object name, a label, or `jwt.credential.sub`.

| Item | Value |
| --- | --- |
| ServiceAccount name | `hs-psa-` followed by the account ID in lowercase ASCII. Kubernetes names are lowercase, and account IDs are mixed-case. |
| ServiceAccount labels | `app.kubernetes.io/managed-by=hypershell-control-plane` and `hypershell.redhat.io/platform-service-account-id=<account ID>`, with the ID in its stored letter case |
| ServiceAccount `automountServiceAccountToken` | `false` |
| ServiceAccount `secrets` and `imagePullSecrets` | Empty, or exactly the one internal image registry pull secret that OpenShift manages for the ServiceAccount (Account ServiceAccount match, below). The control plane writes neither field. |
| Field manager of every ServiceAccount write | `hypershell-control-plane`, with server-side apply. The apply holds only the labels and `automountServiceAccountToken` of this table. |
| Keycloak client ID | `hs-psa-<account ID>` (PLAT-PSA-01) |
| Client attribute `jwt.credential.sub` | `system:serviceaccount:<namespace>:<ServiceAccount name>` |

**Account ServiceAccount match.** An account ServiceAccount SHALL NOT reference a Secret, because a CI identity must never carry a long-lived credential. The one exception is the internal image registry pull secret that OpenShift creates for every ServiceAccount. The control plane accepts it only after it checks the metadata of the Secret, and its token cannot act as the account (Registry pull secret, below). This is a security boundary:

- **Apply.** The control plane SHALL apply only the labels and `automountServiceAccountToken` of the table above. It SHALL NOT write the annotation `openshift.io/internal-registry-pull-secret-ref`, or any other annotation, `secrets` entry, or `imagePullSecrets` entry. On OpenShift, the service-account controller owns these fields. If the control plane wrote one of them, each controller would overwrite the write of the other on each pass.
- **Match.** The ServiceAccount SHALL match only when it has both labels and `automountServiceAccountToken` `false`, and one of these cases holds:
  1. **No Secret.** It has no `secrets` entry and no `imagePullSecrets` entry. Upstream Kubernetes gives a ServiceAccount this state.
  2. **OpenShift registry pull secret.** It has exactly one `secrets` entry and exactly one `imagePullSecrets` entry, both entries have the same name, and all of these hold:
     - The name is `<ServiceAccount name>-dockercfg-<suffix>`, where `<suffix>` is one or more lowercase ASCII letters or digits.
     - The ServiceAccount annotation `openshift.io/internal-registry-pull-secret-ref` has that name as its value.
     - A Secret of that name exists in the namespace and has type `kubernetes.io/dockercfg`.
     - The annotation `openshift.io/internal-registry-auth-token.service-account` of that Secret has the ServiceAccount name as its value.
- **No match.** Every other state SHALL make the ServiceAccount not match (fail closed). Examples: an entry in only one of the two lists; a second entry in a list; two entries with different names; a name of another form; a ServiceAccount annotation that is missing or names another Secret; a Secret that does not exist; a Secret of another type, which includes every Secret of type `kubernetes.io/service-account-token`; and a Secret annotation that is missing or names another ServiceAccount.
- **Metadata-only Secret check.** For case 2, the control plane SHALL read the Secret with one metadata-only list in the namespace. The list of `secrets` requests a `PartialObjectMetadataList` (`meta.k8s.io/v1`) and has the field selectors `metadata.name=<Secret name>` and `type=kubernetes.io/dockercfg`. The control plane then checks the annotation on the metadata that the list returns.
  - The control plane SHALL NOT `get` or `watch` a Secret. It SHALL NOT request a list that returns Secret objects, keep Secrets in an informer cache, or read, log, or report the data of a Secret. It SHALL NOT create, change, or delete a Secret.
  - It SHALL make the list only for a ServiceAccount whose entries have the form of case 2. A ServiceAccount with no entry, or with an entry that already fails the name rules, causes no Secret read.
  - When the list returns no item, the Secret does not match. Because of the `type` field selector, a Secret of another type with that name also returns no item.
  - When Kubernetes answers `Forbidden` to the list, the ServiceAccount does not match. The namespace self-check also reports the missing `list` right as `RBACDrift` (Namespace self-check, below).
  - Another failed list is a failed read (Level-triggered reconciliation, below). The condition does not change, and the control plane retries the account with backoff.
  - When the ServiceAccount does not match, or the list fails, the control plane SHALL NOT create or converge the client of the account in that pass.
- **Convergence.** The control plane SHALL apply a ServiceAccount that does not match again, and SHALL retry the account with backoff. Server-side apply with `force` cannot remove an entry that another field manager owns. Thus an account whose ServiceAccount has an entry that this rule does not accept stays `ServiceAccountPending` (Status, below) until an operator removes the entry. On OpenShift, the pull secret appears in steps after the ServiceAccount is created: the controller writes the annotation and the entries, and creates the Secret. Until the last step is done, the ServiceAccount does not match. The retry with backoff then makes the account `Ready` without a wait for the next full pass.
- **Same rule on every cluster.** The rule SHALL NOT depend on the cluster type, distribution, version, or name. The control plane SHALL NOT detect OpenShift, and SHALL NOT have a setting that turns a case on or off. Account ServiceAccounts are only on the hub cluster now, because the realm trusts the service-account issuer of one cluster. The same rule still holds on any cluster: case 1 on upstream Kubernetes and case 2 on OpenShift.

**Registry pull secret.** The OpenShift registry pull secret of case 2 holds a token of the account ServiceAccount. The OpenShift controller requests this token with the TokenRequest API, binds it to the Secret, and refreshes it. The control plane accepts the Secret for these reasons, which together keep the rule "no long-lived credential" true for the CI identity. The tests SHALL show each reason (PLAT-PSA-18):

- **Keycloak refuses it.** The token has the default audience of the Kubernetes API server. Keycloak accepts a client assertion of the `kubernetes` identity provider only when its audience is the realm issuer, and the CI token broker requests a token with exactly that audience (PLAT-PSA-25). Keycloak thus refuses the registry token as a client assertion, and the token cannot get a token for the account (PLAT-PSA-29.26).
- **It has no right in Kubernetes.** The token can authenticate to the Kubernetes API as the account ServiceAccount, but the account ServiceAccount has no right there. The deployment configuration gives it no RoleBinding and no ClusterRoleBinding, and only hypershell-gitops can write a RoleBinding in the namespace (`hypershell-psa-rbac-from-gitops`, Deployment configuration). The groups of the token cannot mint a token, write a ServiceAccount, or create a Secret in the namespace (Namespace self-check, below).
- **No pod can use it.** The namespace has the quota `pods: 0` (Deployment configuration), so no pod can mount the Secret. The API server identity cannot `get` or `list` Secrets in the namespace, and the control plane reads only Secret metadata (Namespace self-check, below).

**Service-account client.** The client of an imported account SHALL have the settings of the client of a REST-created account (PLAT-PSA-01), except for these settings:

| Setting | Value |
| --- | --- |
| `clientAuthenticatorType` | `federated-jwt`, the Keycloak federated client authenticator. The prober client uses the same authenticator (`outside-prober.spec.md`). |
| Attribute `jwt.credential.issuer` | `kubernetes`, the alias of the realm's Kubernetes identity provider |
| Attribute `jwt.credential.sub` | The subject of the account ServiceAccount (table above) |
| Attribute `hypershell.platform-service-account-origin` | `imported`. This is the origin marker. |
| Attributes `hypershell.platform-service-account` and `hypershell.platform-service-account-id` | `true` and the account ID, as for every PlatformServiceAccount client |
| `enabled` | `false` when the account is disabled (`disabled_at` is set), else `true` |
| Attribute `access.token.lifespan` | The value of `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS` (Settings), `175` by default, written as a decimal string. Keycloak can compute the `iat` and `exp` claims of one token across a second boundary, so that `exp - iat` is one second more than this value. The default thus keeps every token within the 180-second cap of the CI token broker (`ci-trust-ext-api.spec.md`, PLAT-CITR-24), and the upper limit `180` keeps the client within that cap. |
| Default client scopes | None (Default client scopes, below) |
| Optional client scopes | The management scope, the telemetry scope, and the gateway scope of each gateway on which the account user holds a role (PLAT-PSA-09) |

The client SHALL stay confidential (`publicClient` `false`), with service accounts enabled. A client without the origin marker SHALL NOT get the telemetry scope. This reconciler SHALL NOT change the gateway scope links or the role mappings of a client. The role-binding reconciliation owns them (PLAT-PSA-09).

**Default client scopes.** Keycloak can link a realm client scope to a client as a default client scope when it accepts a write of the client representation with service accounts enabled. Keycloak's built-in `service_account` client scope is linked this way on every realm that has it, and a realm that Keycloak upgrades migrated has it. The control plane SHALL therefore converge the default client scopes of an imported client after its last write of the client representation:

- In each convergence of a client (provision, pass, and `SetEnabled`), the control plane SHALL remove every default client scope after the last write of the client representation, including the write that enables a new client, and before it reads the client back.
- When the read-back still finds a default client scope, the control plane SHALL remove the default client scopes once more and read the client back again.
- When a default client scope remains after that second read-back, the convergence SHALL fail. The error SHALL name each remaining scope, for example `still has default client scope "service_account"`. A provision then fails and deletes the client it created (Provisioner, below); a pass reports `KeycloakClientPending` with that error as the message. A `SetEnabled` returns that error, and does not delete the client or the ServiceAccount; the next pass converges the default client scopes again, and reports `KeycloakClientPending` with that error when a default client scope still remains.
- Removing a default client scope from the client SHALL NOT delete or change the realm client scope itself, because other clients use it.

**No client secret.** For an imported account the control plane SHALL NOT read, generate, regenerate, or return a client secret, and SHALL NOT send a Client Credentials grant with a secret. Keycloak can store a secret value for any confidential client. This value SHALL be unusable, because the `federated-jwt` authenticator accepts only a client assertion. Keycloak SHALL refuse a Client Credentials grant for the client when:

- the grant presents a client secret;
- the assertion's subject is not the subject of the account ServiceAccount, for example a token of the API server's own ServiceAccount or of the ServiceAccount of another account; or
- the assertion is not valid for the `kubernetes` identity provider.

**Kubernetes identity provider.** The platform realm configuration (hypershell-gitops) owns the realm's `kubernetes` identity provider, as it does for the prober. It is a deployment prerequisite (Deployment configuration), and its alias `kubernetes` is a constant of this requirement. The control plane SHALL learn about the identity provider only from the outcomes of its own client writes and of the federated exchanges, so that it needs no right to read identity-provider configuration:

- The control plane SHALL make no request to an identity-provider endpoint of the Keycloak admin API (`/admin/realms/{realm}/identity-provider/...`) for this requirement or for the provisioner of an imported account.
- When Keycloak refuses a create or an update of the client with `400 Bad Request` and an error that names the `kubernetes` identity provider or the `jwt.credential.issuer` attribute, the control plane SHALL report `IdentityProviderMissing` (Status) with a message that names the alias `kubernetes`. The refusal is a known outcome, not a failed read. A refused create leaves no client. Any other refusal of a client write SHALL report `KeycloakClientPending` with a message that names the failed step.
- When Keycloak accepts the client write, or the client already matches and gets no write, the control plane SHALL report the result of the convergence as the other rows of the Status table define. A missing or misconfigured identity provider then fails closed at the first federated exchange: Keycloak refuses the client assertion, and the CI token broker refuses the request and publishes the refusal fact of PLAT-PSA-25. The `IdentityReady` condition stays the convergence result, and only the control plane writes it.

**Telemetry scope.** The control plane SHALL create or converge the realm client scope `hypershell-sdlc-telemetry`:

- The protocol is `openid-connect`. The attributes `include.in.token.scope` and `display.on.consent.screen` have the same values as for the management scope.
- The protocol mappers SHALL be exactly two: an audience mapper that adds the custom audience `hypershell-sdlc-telemetry` to the access token, and the subject mapper of the management scope.
- The scope SHALL have no role scope mapping and no role mapper. Thus a token requested with it carries no HyperShell role and no OpenShell role.
- The control plane SHALL remove every other mapper and every role scope mapping of the scope.

The control plane SHALL link the telemetry scope as an optional client scope to the client of each imported account, and to no other client. The broker, not Keycloak, enforces the telemetry allowlist (PLAT-PSA-25).

**Level-triggered reconciliation.** Each pass SHALL compare the desired set with the observed objects, and SHALL then create what is missing, repair drift, and delete orphans:

- The **desired set** is every imported account that is not deleted and whose status is not `deleting`. The control plane SHALL read it from the API server with `ListImportedPlatformServiceAccounts` and keep it current with `WatchImportedPlatformServiceAccounts` (below).
- The **observed ServiceAccounts** are the ServiceAccounts in the namespace that carry the label `app.kubernetes.io/managed-by=hypershell-control-plane`. The control plane SHALL read them from an informer cache with that label selector.
- The **observed clients** are the Keycloak clients whose attribute `hypershell.platform-service-account-origin` is `imported`.
- A watch event and an informer event SHALL only add the account ID to the per-key work queue (STD-RCON-03). The control plane SHALL also run a full pass of every desired and every observed account ID when it becomes the leader and then on each resync interval, whatever events arrive. A missed or reordered event, or a restart, SHALL leave no drift after the next full pass.
- An account whose objects already match SHALL get no write.
- A failed read SHALL cause no delete, SHALL leave the `IdentityReady` condition unchanged, and SHALL be retried with backoff (STD-RCON-08). The control plane SHALL delete an orphan only in a pass that has a complete list from the API server, a synced informer cache, and a complete list of the observed clients.

**Order.** Kubernetes `ownerReferences` and finalizers cannot span the PostgreSQL record and Keycloak. Order and orphan garbage collection SHALL replace them:

- **Create and repair:** the control plane SHALL first apply the ServiceAccount. Only after Kubernetes confirms that the ServiceAccount exists SHALL it create or converge the client. A new client thus never names a ServiceAccount that does not exist.
- **Disable:** the control plane SHALL disable the client and keep the ServiceAccount.
- **Enable:** the control plane SHALL enable the same client, which trusts the same ServiceAccount. No new identity is made.
- **Delete:** for an account that is deleted or `deleting`, and for an orphan, the control plane SHALL first delete the client and confirm that it is absent, so that no new token can be issued. Only then SHALL it delete the ServiceAccount. When the client delete fails, the ServiceAccount SHALL stay. A delete of an object that is already absent SHALL succeed and change nothing. The control plane SHALL NOT delete the management scope, the telemetry scope, or a gateway scope, because other clients share them.

**Orphan garbage collection.** Each pass SHALL collect orphans:

- An orphan ServiceAccount is an observed ServiceAccount whose `hypershell.redhat.io/platform-service-account-id` label names no account of the desired set, or that has no such label.
- An orphan client is an observed client whose `hypershell.platform-service-account-id` attribute names no account of the desired set.
- When the control plane saw the account's delete event or its `deleting` status, it SHALL delete the orphans of that account in the next pass. It SHALL delete any other orphan only after it saw that object as an orphan for at least 5 minutes, so that a provision whose account record is not yet committed keeps its objects. The control plane keeps this time in memory, so a restart or a new leader starts the wait again.
- A client without the origin marker, and a ServiceAccount without the managed-by label, are never orphans.

**Repair.**

- When a ServiceAccount or a client is deleted out of band, the control plane SHALL create it again. A recreated client SHALL get the configuration that a provision gives a new client. Keycloak gives it a new client UUID and a new service-account user ID. The control plane SHALL report both with the `IdentityReady` condition, and the API server SHALL then set `keycloak_client_uuid`, `subject`, and the OIDC subject of the account user to the new values. The role-binding reconciliation restores the gateway roles and the gateway scope links of the account user on its periodic resync (PLAT-PSA-09).
- When a ServiceAccount or a client is changed out of band, the control plane SHALL restore every value of this requirement. Server-side apply restores the ServiceAccount fields that the field manager owns.
- An object named `hs-psa-<lowercase account ID>` whose `hypershell.redhat.io/platform-service-account-id` label names another account ID SHALL NOT be adopted or changed. The control plane SHALL report the conflict as `ServiceAccountConflict` and SHALL NOT create or converge the client of the account.

**Namespace self-check.** At the start of each full pass, so at start and at least once an hour, the leader SHALL check the namespace (#1294 Decision 24, as amended):

- **Namespace.** A `get` of the namespace SHALL find it. When that `get` is `Forbidden`, a `list` of `serviceaccounts` in the namespace with a limit of 1 SHALL succeed. A `NotFound` or `Forbidden` answer means that the namespace is unavailable. The check then reports `NamespaceUnavailable` and runs no other check of this list.
- **Own rights.** A `SelfSubjectRulesReview` in the namespace SHALL show the rights that the control plane needs there: `get`, `list`, `watch`, `create`, `patch`, and `delete` on `serviceaccounts`, `list` on `secrets` for the metadata-only Secret check (Account ServiceAccount match, above), `get` on the `resourcequotas` `no-pods`, and `get` on `networkpolicies` (`networking.k8s.io`). A wildcard verb, group, or resource covers the rights it names. Only a missing right is drift. Other rights of the control plane, including its cluster-wide rights from the base ClusterRole, are a documented trust root of the hub control plane and are not drift. When rights are missing and the review is incomplete, the drift message SHALL say so.
- **API server rights.** A `SubjectAccessReview` for the API server identity (`HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER`, with the groups `system:serviceaccounts`, `system:serviceaccounts:<its namespace>`, and `system:authenticated`) SHALL show that it can `create` `serviceaccounts/token` in the namespace. Reviews of the same identity SHALL show that it cannot `create` `pods`, `secrets`, `roles`, or `rolebindings`, cannot `get` or `list` `secrets`, and cannot `update` or `patch` `serviceaccounts` there.
- **Broad groups.** A `SubjectAccessReview` for each of the groups `system:authenticated`, `system:unauthenticated`, and `system:serviceaccounts` SHALL show that the group cannot `create` `serviceaccounts/token`, cannot `create` or `patch` `serviceaccounts`, and cannot `create` `secrets` in the namespace.
- **Named grants.** A review without an object name does not see a grant that RBAC limits to `resourceNames`. The control plane SHALL list the `ClusterRoleBindings`, the `ClusterRoles`, and the `RoleBindings` and `Roles` of the namespace, and SHALL report as `RBACDrift` each rule, limited to a name that starts with `hs-psa-`, that a binding gives to a broad group (`create` `serviceaccounts/token` or `patch` `serviceaccounts`) or to the API server (its ServiceAccount, its user, or one of its groups: `update` or `patch` `serviceaccounts`). The cost of this scan does not grow with the number of accounts, and it also finds a grant made before the account exists. A `Forbidden` list is `RBACDrift`. The base ClusterRole already lets the control plane read these objects.
- **Hardening.** A `get` of the `ResourceQuota` `no-pods` SHALL show a hard limit of `pods: 0`. A `get` of the `NetworkPolicy` `default-deny` SHALL show an empty `podSelector`, the `policyTypes` `Ingress` and `Egress`, and no rule.
- **Admission policies.** A `get` of each of the `ValidatingAdmissionPolicy` objects `hypershell-psa-no-token-secrets` and `hypershell-psa-rbac-from-gitops` SHALL find it with the failure policy `Fail` (or unset). A `get` of the `ValidatingAdmissionPolicyBinding` of the same name SHALL find it with that `policyName` and the validation action `Deny`. The match constraints of the policy and the match resources of the binding SHALL select the namespace, SHALL have no `excludeResourceRules` and no object selector, and SHALL match, without resource names, `CREATE` and `UPDATE` of `secrets` (`hypershell-psa-no-token-secrets`) or `CREATE`, `UPDATE`, and `DELETE` of `roles` and `rolebindings` (`hypershell-psa-rbac-from-gitops`). A binding without resource rules keeps the rules of its policy. When the control plane cannot read the namespace, it checks the selection against the `kubernetes.io/metadata.name` label, which Kubernetes sets on every namespace. The control plane does not evaluate the policy expressions or match conditions: hypershell-gitops owns them (Deployment configuration).

A `Forbidden` answer to a review or a `get` of a hardening object is drift, so the check fails closed. Another failed read is unknown: the control plane keeps the last result (STD-RCON-08). Before the first complete check it converges no account, writes no condition, and retries each account with backoff; an account retry also runs the check again, at most once every 5 seconds. On drift every account of the desired set SHALL report `IdentityReady` `False` with reason `RBACDrift` (own rights, API server rights, or broad groups) or `NamespaceHardeningDrift` (quota, network policy, or admission policies). Drift only sets this condition. The control plane SHALL keep converging the ServiceAccounts and clients, and SHALL NOT disable a client because of drift; the CI token broker refuses tokens while the condition is not `True`. For each check and pass, the control plane SHALL publish a typed drift fact as a structured log record (event `psa.namespace_drift`) and the gauge `hypershell_psa_namespace_drift{check}`, with `1` for drift and `0` for a match. The `check` values are `namespace`, `self_rules`, `api_server_rights`, `group_access`, `resource_quota`, `network_policy`, and `admission_policies`. When the namespace is unavailable, only the `namespace` fact is published for that pass. The CI token broker's own self-check is `ci-trust-ext-api.spec.md` PLAT-CITR-25, and hub-only identity reports (`security/rbac-enforcement.spec.md`, SEC-RBAC-09) are follow-up work.

**Status.** For each account of the desired set, the control plane SHALL write the `IdentityReady` condition. The reason SHALL be the first row of this table that holds:

| `status` | `reason` | When |
| --- | --- | --- |
| `False` | `NotConfigured` | `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is not set (Settings) |
| `False` | `NamespaceUnavailable` | Kubernetes answers `NotFound` or `Forbidden` for the namespace, or for a read or apply of the account ServiceAccount |
| `False` | `RBACDrift` | The last complete namespace self-check found a missing right of the control plane, an API server right that is missing or forbidden, or a broad group that can mint a token, write a ServiceAccount, or create a Secret |
| `False` | `NamespaceHardeningDrift` | The last complete namespace self-check found the quota, the network policy, or an admission policy or binding missing or changed |
| `False` | `ServiceAccountConflict` | An object of the ServiceAccount name names another account ID |
| `False` | `ServiceAccountPending` | The ServiceAccount does not exist or does not match yet (Account ServiceAccount match, above), or the metadata-only Secret check was refused. This includes an entry that another field manager owns and that the match rule does not accept, such as a `secrets` entry added out of band: server-side apply with `force` cannot remove it, so the account stays here until an operator removes the entry (fail closed). The message SHALL name the ServiceAccount and each check that fails, for example the field `imagePullSecrets`, the annotation `openshift.io/internal-registry-pull-secret-ref`, or the type or annotation of the named Secret, or the refused list. It SHALL NOT contain the data of a Secret. |
| `False` | `IdentityProviderMissing` | Keycloak refused the last create or update of the client with an error that names the `kubernetes` identity provider or the `jwt.credential.issuer` attribute (Kubernetes identity provider, above) |
| `False` | `KeycloakClientPending` | The client does not exist or does not match yet, including its enabled state |
| `False` | `Disabled` | The account is disabled. Its client is disabled, and its ServiceAccount exists. |
| `True` | `Ready` | The ServiceAccount exists and matches, and the client exists, is enabled, and matches |

- The condition SHALL have `type`, `status`, `reason`, `message`, `last_transition_time`, and `observed_generation`. The `observed_generation` is the account `generation` that the pass used.
- The message SHALL name the object that does not match, or the failed step. It SHALL contain no secret and no token. The control plane SHALL cut a message to 1024 bytes on a character boundary, and the API server SHALL refuse a longer message, an empty reason, or a reason longer than 64 bytes with `InvalidArgument`.
- The control plane SHALL write the condition only when its `status`, `reason`, `message`, or `observed_generation` changes. A failed read SHALL NOT change it.
- The CI token broker SHALL issue no federated token for an account whose `IdentityReady` condition is absent or is not `True`. It SHALL give the same refusal as for every other cause (PLAT-PSA-25, `ci-trust-ext-api.spec.md` PLAT-CITR-17).

**API server identity service.** The API server SHALL serve the gRPC service `hypershell.v1.PlatformServiceAccountIdentityService`. Only a registered control-plane identity SHALL be authorized for its methods (`security/rbac-enforcement.spec.md`, SEC-RBAC-09). Every user caller, including a `platform:admin`, SHALL get `PermissionDenied`. No method SHALL carry a secret or a token.

| Method | Effect |
| --- | --- |
| `ListImportedPlatformServiceAccounts` | Returns, in pages, every imported account that is not deleted, with `id`, `status`, `generation`, `disabled_at`, `keycloak_client_id`, and `keycloak_client_uuid`. It returns no REST-created account. |
| `WatchImportedPlatformServiceAccounts` | Streams a create, update, or delete event for each change of an imported account. A delete event carries the account as it was before the delete (STD-RCON-07). |
| `ReportPlatformServiceAccountIdentity` | Writes the `IdentityReady` condition of one imported account. After a client is recreated, the request also carries the new `keycloak_client_uuid` and `subject`. |

For `ReportPlatformServiceAccountIdentity`, the API server SHALL:

- return `NotFound` for an account that does not exist or is deleted, and `FailedPrecondition` for a REST-created account;
- refuse, with `FailedPrecondition`, an `observed_generation` that is lower than the current one or higher than the account `generation` (STD-RCON-06);
- change only the conditions, `keycloak_client_uuid`, `subject`, and the OIDC subject of the account user. It SHALL NOT change `generation`, `status`, `disabled_at`, or `updated_at`;
- set `last_transition_time` only when `status` changes, and make no write when the request equals the stored state.

**Provisioner.** The provisioner (OSG-SACC-02) SHALL use the same steps as this reconciler for one account, so that a provision and a reconciler pass of the same account converge on one ServiceAccount and one client. When Keycloak refuses a create because the client already exists, the writer SHALL converge the existing client. The provisioner serves requests on every replica.

- **Provision with `imported` set:**
  1. Apply the ServiceAccount. When the namespace is unavailable (`NotFound` or `Forbidden`), or an object of that name names another account ID, return `FailedPrecondition` with a message that names the namespace or the object. When the write fails, return `Unavailable`.
  2. Create or converge the client, and enable it when the account is enabled. When Keycloak refuses the client write with the identity-provider error of "Kubernetes identity provider" (above), return `FailedPrecondition` with a message that names the `kubernetes` identity provider. After the last write of the client representation, remove the default client scopes ("Default client scopes", above).
  3. Read the client and its scope links back. Report success only when the read-back matches this requirement, after at most one more removal of the default client scopes ("Default client scopes", above). Do not request a token, because only the account ServiceAccount can authenticate as the client.
  4. Return the client UUID, the subject, and the service-account username, with an empty `client_secret`.

  The provisioner SHALL make no request to an identity-provider endpoint of the Keycloak admin API. When a step after step 1 fails, the provisioner SHALL delete the client that it created, so that no partial Keycloak object stays (PLAT-PSA-03.02). The reconciler deletes the ServiceAccount as an orphan after the API server removes the account record.
- When a provision with `imported` set finds an existing client without the origin marker, it SHALL return `FailedPrecondition` and SHALL change nothing. A provision with `imported` unset that finds a client with the origin marker SHALL do the same. No operation converts an account to the other origin (PLAT-PSA-23).
- `RegenerateSecret` for a client with the origin marker SHALL return `FailedPrecondition` and SHALL make no Keycloak write.
- `SetEnabled` for a client with the origin marker SHALL change only the enabled state of the client, and SHALL keep the ServiceAccount. When its write links a default client scope, it SHALL remove that link ("Default client scopes", above), so that the client keeps no default client scope.
- `Delete` for a client with the origin marker SHALL delete the client, confirm that it is absent, and then delete the ServiceAccount. It SHALL report success only when both are absent. A second `Delete` SHALL succeed.

**Leader election (recorded exception).** Only the leader replica of the hub control plane SHALL run this reconciler. This is a recorded exception (STD-RCON-12) to the single-replica model of STD-RCON-11. A rolling update of the hub control plane runs two replicas for a short time. Two writers that each collect orphans could delete the objects that the other writer just created.

- The control plane SHALL hold the `coordination.k8s.io/v1` Lease `hypershell-platform-service-account-identity` in its own namespace (`HYPERSHELL_NAMESPACE`), with a lease duration of 15 seconds, a renew deadline of 10 seconds, and a retry period of 2 seconds.
- A replica that is not the leader SHALL make no write of this reconciler, and SHALL write no `IdentityReady` condition. A replica that loses the lease SHALL stop the reconciler before it makes another write.
- The provisioner is request-driven and is not part of this reconciler. It serves on every replica, and it collects no orphan.
- The base manifests of this repository SHALL let the control-plane ServiceAccount `get`, `create`, and `update` that Lease, and `create` `subjectaccessreviews` (`authorization.k8s.io`) and `get` the `validatingadmissionpolicies` and `validatingadmissionpolicybindings` (`admissionregistration.k8s.io`) named `hypershell-psa-no-token-secrets` and `hypershell-psa-rbac-from-gitops` for the namespace self-check.

**Deployment configuration.** The deployment configuration (hypershell-gitops) SHALL provide these objects on the hub cluster. The document `docs/how-to/platform-service-account-identity.md` SHALL describe each of them, with an example manifest:

| Object | What the control plane expects |
| --- | --- |
| Namespace | The name in `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE`. It holds only account ServiceAccounts and the objects of this table. |
| `ResourceQuota` `no-pods` | `pods: 0`, so that no pod can run as an account ServiceAccount |
| `NetworkPolicy` `default-deny` | Default deny: an empty `podSelector`, and `policyTypes` `Ingress` and `Egress` with no rule |
| Legacy token Secrets | None. No object of type `kubernetes.io/service-account-token` exists in the namespace, and the control plane creates none. |
| Registry pull secrets | On OpenShift, one Secret of type `kubernetes.io/dockercfg` for each account ServiceAccount, which the OpenShift service-account controller creates and owns. The control plane creates, changes, and deletes none, and reads only their metadata (Account ServiceAccount match, above). On upstream Kubernetes, none. |
| Rights of the account ServiceAccounts | None. No RoleBinding and no ClusterRoleBinding names an account ServiceAccount (Registry pull secret, above). |
| `ValidatingAdmissionPolicy` and binding `hypershell-psa-no-token-secrets` | Failure policy `Fail`, binding action `Deny`, both selecting the namespace. It denies the create or update of a Secret of type `kubernetes.io/service-account-token` in the namespace. |
| `ValidatingAdmissionPolicy` and binding `hypershell-psa-rbac-from-gitops` | Failure policy `Fail`, binding action `Deny`, both selecting the namespace. It denies the create, update, or delete of a `Role` or `RoleBinding` in the namespace by any user except the Argo CD application controller (`system:serviceaccount:openshift-gitops:openshift-gitops-argocd-application-controller`), and, for a delete only, the namespace controller (`system:serviceaccount:kube-system:namespace-controller`), so that a deletion of the namespace can finish. |
| Role and RoleBinding of the control plane | For the control-plane ServiceAccount (`hypershell-controller` in the base manifests): `get`, `list`, `watch`, `create`, `patch`, and `delete` on `serviceaccounts`, `list` on `secrets` for the metadata-only Secret check (Account ServiceAccount match, above), and `get` on `resourcequotas` and `networkpolicies` for the namespace self-check, in this namespace only. It gives no `get` or `watch` on `secrets`. The control plane also has cluster-wide rights from its base ClusterRole. Those rights are a documented trust root of the hub control plane, which holds the Keycloak administrator credential, and the self-check does not treat them as drift. |
| Role and RoleBinding of the API server | For the API server ServiceAccount (`hypershell-api-server` in the base manifests): `create` on `serviceaccounts/token` in this namespace only, and no other right in it. The broker's TokenRequest uses the realm issuer as its only audience and a lifetime of 10 minutes or less (PLAT-PSA-25). |
| Realm `kubernetes` identity provider | It trusts the service-account issuer of the hub cluster. The control plane does not read it; a missing provider shows as `IdentityProviderMissing` or as the broker refusal fact (Kubernetes identity provider, above). |
| Realm administrator client of the control plane | The client in the Secret `hypershell-keycloak-admin` (`hypershell-provisioner` in the base realm) holds the `realm-management` roles `manage-clients`, `manage-users`, and `manage-authorization`. This requirement needs no identity-provider role (`view-identity-providers` or `manage-identity-providers`), and the realm of this repository (`deploy/base/keycloak/keycloak.yaml`) SHALL grant `hypershell-provisioner` none. A spoke that runs CI federation still needs the roles of `ci-trust-ext-api.spec.md` PLAT-CITR-14 for that feature. |

#### Scenario: PLAT-PSA-29.01 -- Create makes the ServiceAccount, then the client

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is `hypershell-psa`, the namespace exists, and the realm has the `kubernetes` identity provider
- WHEN the API server provisions the imported account `fullsend-hosted` with ID `35GtY7Example` and `imported` set
- THEN the ServiceAccount `hs-psa-35gty7example` SHALL exist in `hypershell-psa` with both labels and `automountServiceAccountToken` `false`, before the client exists
- AND the apply of the control plane SHALL hold no annotation, no `secrets` entry, and no `imagePullSecrets` entry, and when the ServiceAccount has no entry the control plane SHALL make no Secret read
- AND the client `hs-psa-35GtY7Example` SHALL have `clientAuthenticatorType` `federated-jwt`, `jwt.credential.issuer` `kubernetes`, and `jwt.credential.sub` `system:serviceaccount:hypershell-psa:hs-psa-35gty7example`
- AND the client SHALL have no default client scope, and the management scope and the telemetry scope SHALL be its optional client scopes
- AND the response `client_secret` SHALL be empty, and the control plane SHALL make no client-secret request to Keycloak
- AND after the next pass, the `IdentityReady` condition of `fullsend-hosted` SHALL be `True` with reason `Ready`

#### Scenario: PLAT-PSA-29.02 -- Client Credentials grant with a secret fails

- GIVEN the client of the imported account `fullsend-hosted`
- WHEN a caller sends a Client Credentials grant with that client ID and a client secret, including a secret value that Keycloak stores for the client
- THEN Keycloak SHALL refuse the grant
- AND no access token SHALL be issued

#### Scenario: PLAT-PSA-29.03 -- Each account authenticates only with its own ServiceAccount

- GIVEN the imported accounts `fullsend-hosted` and `acme-ci` are both ready, each with its own ServiceAccount
- WHEN a caller sends a Client Credentials grant for the client of `fullsend-hosted` with a valid token of the ServiceAccount of `acme-ci` as the client assertion
- THEN Keycloak SHALL refuse the grant
- AND the same grant with a token of the API server's own ServiceAccount SHALL be refused
- AND a grant with a token of the ServiceAccount of `fullsend-hosted` SHALL return a token whose `sub` is the subject of `fullsend-hosted`
- AND a grant with a token of the ServiceAccount of `acme-ci` SHALL return a token whose `sub` is the subject of `acme-ci`

#### Scenario: PLAT-PSA-29.04 -- Telemetry scope carries no role

- GIVEN the telemetry scope exists, and an administrator added a realm-role mapper and a role scope mapping to it
- WHEN the control plane runs a pass
- THEN the scope SHALL have only the `hypershell-sdlc-telemetry` audience mapper and the subject mapper
- AND the scope SHALL have no role scope mapping

#### Scenario: PLAT-PSA-29.05 -- Disable keeps the ServiceAccount, and enable restores the same identity

- GIVEN the ready imported account `acme-ci`
- WHEN an owner disables `acme-ci`
- THEN the client of `acme-ci` SHALL be disabled, its ServiceAccount SHALL still exist, and `IdentityReady` SHALL be `False` with reason `Disabled`
- WHEN the owner enables `acme-ci` again
- THEN the same client SHALL be enabled with the same client UUID and the same `jwt.credential.sub`
- AND `IdentityReady` SHALL be `True` with reason `Ready`

#### Scenario: PLAT-PSA-29.06 -- Delete removes the client, then the ServiceAccount

- GIVEN the imported account `fullsend-hosted` holds a role on gateway `fs-123`
- WHEN the account is deleted
- THEN the control plane SHALL delete the client, confirm that it is absent, and only then delete the ServiceAccount
- AND the management scope, the telemetry scope, and the gateway scope of `fs-123` SHALL still exist
- AND a second `Delete` of the same client SHALL succeed

#### Scenario: PLAT-PSA-29.07 -- ServiceAccount deleted out of band

- GIVEN the ready imported account `fullsend-hosted`
- WHEN someone deletes its ServiceAccount with `kubectl`
- THEN the control plane SHALL create the ServiceAccount again with the same name and labels
- AND the client SHALL be unchanged
- AND `IdentityReady` SHALL be `True` with reason `Ready` after the pass

#### Scenario: PLAT-PSA-29.08 -- Client deleted out of band

- GIVEN the ready imported account `fullsend-hosted`
- WHEN an administrator deletes its client in the Keycloak admin console
- THEN the control plane SHALL create the client again with the configuration of this requirement
- AND it SHALL report the new client UUID and the new subject, and the API server SHALL store them on the account and its account user

#### Scenario: PLAT-PSA-29.09 -- Injected orphans are collected

- GIVEN a labeled ServiceAccount `hs-psa-ghost1` and a client with the origin marker for the account ID `ghost1`, and no account has that ID
- AND the client of the REST-created account `fleet-bot`
- WHEN the control plane has seen both objects as orphans for 5 minutes
- THEN it SHALL delete the client, confirm that it is absent, and then delete the ServiceAccount
- AND the client of `fleet-bot` SHALL be unchanged

#### Scenario: PLAT-PSA-29.10 -- Crash between the two create steps

- GIVEN the control plane applied the ServiceAccount of the imported account `acme-ci` and stopped before it created the client
- WHEN the control plane starts again and becomes the leader
- THEN its first full pass SHALL create the client of `acme-ci`
- AND it SHALL NOT create a second ServiceAccount or a second client

#### Scenario: PLAT-PSA-29.11 -- Unavailable namespace

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is `hypershell-psa`, and that namespace does not exist, or Kubernetes answers `Forbidden` for the namespace and for a read of its ServiceAccounts
- WHEN the control plane runs a pass for the imported account `acme-ci`
- THEN it SHALL NOT create the namespace and SHALL NOT create or converge the client of `acme-ci`
- AND `IdentityReady` of `acme-ci` SHALL be `False` with reason `NamespaceUnavailable`
- AND `hypershell_psa_namespace_drift{check="namespace"}` SHALL be `1`
- AND the CI token broker SHALL refuse every federated token for `acme-ci`

#### Scenario: PLAT-PSA-29.12 -- ServiceAccount of another account is not adopted

- GIVEN a ServiceAccount `hs-psa-35gty7example` whose `hypershell.redhat.io/platform-service-account-id` label is `35GtY7Other`
- WHEN the control plane runs a pass for the imported account with ID `35GtY7Example`
- THEN it SHALL NOT change that ServiceAccount
- AND it SHALL NOT create or converge the client of the account
- AND `IdentityReady` SHALL be `False` with reason `ServiceAccountConflict`

#### Scenario: PLAT-PSA-29.13 -- Only the leader acts

- GIVEN two replicas of the hub control plane, and replica A holds the Lease `hypershell-platform-service-account-identity`
- WHEN a new imported account is created
- THEN only replica A SHALL apply its ServiceAccount, converge its client, and write its `IdentityReady` condition
- AND replica B SHALL make no write of this reconciler until it holds the Lease

#### Scenario: PLAT-PSA-29.14 -- Failed read deletes nothing

- GIVEN the Keycloak admin API returns an error when the control plane lists the clients with the origin marker
- WHEN the control plane runs a full pass
- THEN it SHALL delete no ServiceAccount and no client
- AND it SHALL leave every `IdentityReady` condition unchanged and retry with backoff

#### Scenario: PLAT-PSA-29.15 -- Realm without the Kubernetes identity provider

- GIVEN the realm has no `kubernetes` identity provider, and Keycloak refuses a client create or update with `400 Bad Request` and an error that names the `kubernetes` identity provider
- WHEN the API server provisions an imported account
- THEN the provision SHALL return `FailedPrecondition` with a message that names the `kubernetes` identity provider
- AND no client SHALL remain for the account
- AND for an existing imported account whose client needs a write, the next pass SHALL set `IdentityReady` to `False` with reason `IdentityProviderMissing` and a message that names the alias `kubernetes`
- AND the control plane SHALL have sent no request to an identity-provider endpoint of the Keycloak admin API

#### Scenario: PLAT-PSA-29.16 -- Pass repairs a changed client

- GIVEN the client of the disabled imported account `acme-ci`, whose `clientAuthenticatorType` an administrator changed to `client-secret`
- WHEN the control plane runs a pass
- THEN the client SHALL again have `clientAuthenticatorType` `federated-jwt` and both `jwt.credential` attributes
- AND the client SHALL stay disabled
- AND a second pass SHALL make no Keycloak write and no Kubernetes write

#### Scenario: PLAT-PSA-29.17 -- Namespace setting not set

- GIVEN the control plane runs without `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE`
- WHEN the API server provisions an imported account
- THEN the provision SHALL return `FailedPrecondition` with a message that names `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE`
- AND the control plane SHALL make no Kubernetes write and no Keycloak write, and SHALL NOT take part in the leader election

#### Scenario: PLAT-PSA-29.18 -- Invalid resync interval

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL` is `2h`
- WHEN the control plane starts
- THEN it SHALL fail to start and name `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL`

#### Scenario: PLAT-PSA-29.19 -- Namespace drift fails closed and recovers

- GIVEN the imported account `acme-ci` reports `IdentityReady` `True`
- WHEN the control plane loses one of the six verbs on `serviceaccounts`, the API server loses `create` on `serviceaccounts/token` or gains `create` on `secrets`, or `system:authenticated` gains `create` on `serviceaccounts/token` or on `secrets` in the namespace
- THEN after the next full pass `IdentityReady` of every imported account SHALL be `False` with reason `RBACDrift`
- AND the client of each enabled account SHALL stay enabled
- AND `hypershell_psa_namespace_drift{check}` SHALL be `1` for the failing check
- WHEN instead the `ResourceQuota` `no-pods`, the `NetworkPolicy` `default-deny`, or the `ValidatingAdmissionPolicyBinding` `hypershell-psa-no-token-secrets` is deleted
- THEN the reason SHALL be `NamespaceHardeningDrift`
- AND an extra right of the control plane, such as a cluster-wide right of its ClusterRole, SHALL NOT be drift
- AND after the namespace matches again, the next full pass SHALL report `True` with reason `Ready` and the gauge SHALL be `0`
- AND a failed review read SHALL keep the last result and, before the first complete check, SHALL write no condition

#### Scenario: PLAT-PSA-29.20 -- Imported accounts without the namespace setting

- GIVEN the control plane runs the provisioner without `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE`
- AND the imported account `acme-ci` exists
- WHEN the control plane starts, and when the API server provisions another imported account
- THEN `IdentityReady` of `acme-ci` SHALL be `False` with reason `NotConfigured`, and an unchanged condition SHALL NOT be written again
- AND a recording Keycloak SHALL receive no administrator call
- AND when the hub control plane, which has the setting, has written `Ready`, the control plane without the setting SHALL NOT replace it

#### Scenario: PLAT-PSA-29.21 -- Clients converge without an identity-provider role

- GIVEN the realm has the `kubernetes` identity provider
- AND the control plane's administrator client holds `manage-clients`, `manage-users`, and `manage-authorization`, and no `view-identity-providers` or `manage-identity-providers` role
- WHEN the API server provisions the imported account `acme-ci`, and the control plane runs a pass
- THEN the provision SHALL succeed, and `IdentityReady` of `acme-ci` SHALL be `True` with reason `Ready`
- AND the control plane SHALL have sent no request to an identity-provider endpoint of the Keycloak admin API
- AND a Client Credentials grant with a token of the ServiceAccount of `acme-ci` SHALL return a token whose `sub` is the subject of `acme-ci`

#### Scenario: PLAT-PSA-29.22 -- Keycloak links the built-in service_account scope on a client write

- GIVEN the realm has Keycloak's built-in client scopes `service_account`, `basic`, and `organization`
- AND Keycloak links `service_account` as a default client scope of a client each time it accepts a write of the client representation with service accounts enabled
- WHEN the API server provisions the enabled imported account `fullsend-hosted`
- THEN the provision SHALL succeed, and the API server SHALL create the account
- AND the client `hs-psa-<account ID>` SHALL be enabled, SHALL have no default client scope, and SHALL have the management scope and the telemetry scope as optional client scopes
- AND the realm client scope `service_account` SHALL still exist
- WHEN an owner disables and then enables `fullsend-hosted`, and the control plane runs a pass
- THEN the client SHALL again have no default client scope, and `IdentityReady` of `fullsend-hosted` SHALL be `True` with reason `Ready`
- WHEN instead Keycloak links `service_account` again after each removal, so that it remains after the second read-back
- THEN the provision SHALL fail with an error that contains `still has default client scope "service_account"`
- AND no client SHALL remain for the account, and the API server SHALL NOT create the account

#### Scenario: PLAT-PSA-29.23 -- OpenShift registry pull secret is accepted after a metadata check

- GIVEN the hub cluster runs OpenShift, whose service-account controller handles each new ServiceAccount: it writes the annotation `openshift.io/internal-registry-pull-secret-ref`, a `secrets` entry, and an `imagePullSecrets` entry that all name the Secret `<ServiceAccount name>-dockercfg-<suffix>`, and it creates that Secret with type `kubernetes.io/dockercfg` and the annotation `openshift.io/internal-registry-auth-token.service-account` set to the ServiceAccount name
- WHEN the API server provisions the imported account `fullsend-hosted` with ID `35GtY7Example`, the controller adds the pull secret `hs-psa-35gty7example-dockercfg-x7k2p` to its ServiceAccount, and the control plane runs a pass
- THEN `IdentityReady` of `fullsend-hosted` SHALL be `True` with reason `Ready`
- AND the control plane SHALL have read the Secret only with a list that requests a `PartialObjectMetadataList` with the field selectors `metadata.name=hs-psa-35gty7example-dockercfg-x7k2p` and `type=kubernetes.io/dockercfg`, and SHALL NOT have read the data of a Secret
- AND the control plane SHALL NOT have written the annotation `openshift.io/internal-registry-pull-secret-ref`, a `secrets` entry, or an `imagePullSecrets` entry
- AND the next pass SHALL make no write to the ServiceAccount or the client

#### Scenario: PLAT-PSA-29.24 -- Pull secret entry that fails a check keeps the account pending

- GIVEN the ServiceAccount of the imported account `fullsend-hosted` has a `secrets` entry and an `imagePullSecrets` entry `hs-psa-35gty7example-dockercfg-x7k2p`, which another field manager owns
- AND one of these holds: the `imagePullSecrets` list has a second entry; the ServiceAccount annotation `openshift.io/internal-registry-pull-secret-ref` is missing or names `hs-psa-35gty7example-dockercfg-q9w8e`; no Secret of that name exists; or the annotation `openshift.io/internal-registry-auth-token.service-account` of the Secret is missing or names `hs-psa-otheraccount`
- WHEN the control plane runs a pass
- THEN `IdentityReady` of `fullsend-hosted` SHALL be `False` with reason `ServiceAccountPending` and a message that names the ServiceAccount and the check that fails
- AND the control plane SHALL NOT create or converge the client of `fullsend-hosted`, and SHALL NOT change or delete the Secret
- AND the CI token broker SHALL refuse every federated token for `fullsend-hosted`
- WHEN the cause is removed, for example an operator removes the second entry or the OpenShift controller creates the Secret
- THEN after the retry or the next pass `IdentityReady` of `fullsend-hosted` SHALL be `True` with reason `Ready`

#### Scenario: PLAT-PSA-29.25 -- Linked token Secret keeps the account pending

- GIVEN the ServiceAccount of the imported account `acme-ci` has a `secrets` entry and an `imagePullSecrets` entry `hs-psa-acme01-dockercfg-x7k2p`, and its annotation `openshift.io/internal-registry-pull-secret-ref` names that Secret
- AND the Secret `hs-psa-acme01-dockercfg-x7k2p` has type `kubernetes.io/service-account-token` and the annotation `openshift.io/internal-registry-auth-token.service-account` set to the ServiceAccount name
- WHEN the control plane runs a pass
- THEN the metadata-only list with the field selector `type=kubernetes.io/dockercfg` SHALL return no item
- AND `IdentityReady` of `acme-ci` SHALL be `False` with reason `ServiceAccountPending`
- AND the control plane SHALL NOT create or converge the client of `acme-ci`
- WHEN instead the `secrets` entry names a Secret of any type whose name does not have the form `hs-psa-acme01-dockercfg-<suffix>`
- THEN the account SHALL also stay `ServiceAccountPending`, and the control plane SHALL make no Secret read

#### Scenario: PLAT-PSA-29.26 -- Registry token cannot authenticate as the account

- GIVEN the imported account `fullsend-hosted` is `Ready`, and the realm's `kubernetes` identity provider trusts the service-account issuer of the hub cluster
- AND a token of its ServiceAccount `hs-psa-35gty7example` has the default audience of the Kubernetes API server, as the token in its OpenShift registry pull secret has
- WHEN a Client Credentials grant for the client `hs-psa-35GtY7Example` uses that token as the client assertion
- THEN Keycloak SHALL refuse the grant and return no access token
- AND the same grant with a token of the same ServiceAccount whose only audience is the realm issuer SHALL succeed (PLAT-PSA-29.03)

#### Scenario: PLAT-PSA-29.27 -- Refused Secret read keeps the account pending

- GIVEN the ServiceAccount of the imported account `fullsend-hosted` has the OpenShift registry pull secret of PLAT-PSA-29.23
- AND the Role of the control plane in the namespace has no `list` right on `secrets`, and the base ClusterRole gives none
- WHEN the control plane runs a full pass
- THEN the namespace self-check SHALL report the missing right, and `IdentityReady` of `fullsend-hosted` SHALL be `False` with reason `RBACDrift`
- AND before that check completes, a `Forbidden` answer to the metadata-only list SHALL keep the account `ServiceAccountPending` with a message that names the refused list
- AND the control plane SHALL NOT create or converge the client of `fullsend-hosted`, and SHALL NOT try a `get` of the Secret instead
- WHEN the right is restored
- THEN after the next full pass `IdentityReady` of `fullsend-hosted` SHALL be `True` with reason `Ready`

#### Scenario: PLAT-PSA-29.28 -- Default access token lifespan

- GIVEN the control plane runs with `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` set and `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS` unset
- WHEN the API server provisions the imported account `fullsend-hosted`
- THEN the client `hs-psa-<account ID>` SHALL have the attribute `access.token.lifespan` `175`
- AND a federated token of `fullsend-hosted` that the CI token broker gets from Keycloak SHALL have `exp - iat` of at most 176 seconds, and the broker SHALL return it (`ci-trust-ext-api.spec.md`, PLAT-CITR-24)

#### Scenario: PLAT-PSA-29.29 -- Pass converges the configured access token lifespan

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS` is `170`
- AND the client of the imported account `acme-ci` has the attribute `access.token.lifespan` `180`
- WHEN the control plane runs a full pass
- THEN the client SHALL have `access.token.lifespan` `170`, and every other value of PLAT-PSA-29 SHALL stay unchanged
- AND a second pass SHALL make no Keycloak write

#### Scenario: PLAT-PSA-29.30 -- Invalid access token lifespan

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS` is `0`, `-5`, `181`, `175s`, `3m`, or `abc`
- WHEN the control plane starts
- THEN it SHALL fail to start and name `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS`

### Requirement: PLAT-PSA-30 -- Request Cost of an Account Caller

The management API SHALL identify a PlatformServiceAccount caller and apply the account check of PLAT-PSA-12 at the same cost as for a person:

- It SHALL make no call to Keycloak and no call to the control plane.
- It SHALL use a fixed number of database statements. This number SHALL NOT grow with the number of PlatformServiceAccounts, owners, federated credentials, gateways, or RoleBindings. The account check adds exactly one statement to the statements of a person's request: the read of the account state.
- It SHALL NOT wait for work that the API server or the control plane does in the background: account reconciliation, the import write path (PLAT-PSA-28), and identity reports (PLAT-PSA-29). Background work SHALL NOT hold a lock that a request of the account needs while it waits for Keycloak or the control plane.

The access facade gives a PlatformServiceAccount caller the same response time bound and the same dependency calls as a person (`gateway-access-management.spec.md`, GTW-ACC-17).

**Verification:** Test. API server integration tests SHALL count the database statements of each request, and SHALL use a recording control-plane fake and a control-plane fake that blocks each call until the call's context ends.

#### Scenario: PLAT-PSA-30.01 -- An account caller costs the same as a person

- GIVEN the PlatformServiceAccount `fleet-bot` owns gw-1
- AND user A owns gw-2, which has the same grants as gw-1
- WHEN `fleet-bot` lists access on gw-1 and user A lists access on gw-2
- THEN both requests SHALL make the same control-plane calls
- AND the request of `fleet-bot` SHALL make the database statements of the request of user A plus the one read of the account state
- AND neither request SHALL call Keycloak or the control plane to identify or check its caller

#### Scenario: PLAT-PSA-30.02 -- The cost does not grow with the account's gateways

- GIVEN `fleet-bot` owns one gateway
- WHEN `fleet-bot` lists access on that gateway
- AND `fleet-bot` then owns 25 gateways with 10 grants each and lists access on one of them
- THEN the identification and the account check SHALL use the same number of database statements in both requests

#### Scenario: PLAT-PSA-30.03 -- Background work does not hold the account's requests

- GIVEN the API server reconciles `fleet-bot` and waits for a control-plane call that does not answer
- WHEN `fleet-bot` lists access on gw-1
- THEN the API SHALL answer within the bound of GTW-ACC-17

### Requirement: PLAT-PSA-15 -- hsctl Account Management

`hsctl` SHALL provide these commands. The resource name SHALL be `platformServiceAccount`, with the alias `platform-service-account`.

| Command | Operation |
| --- | --- |
| `hsctl create platformServiceAccount --name <name> [--description <text>] [--cost-center <value>] [--output-file <path>]` | Create a REST-created account with a client secret |
| `hsctl list platformServiceAccounts [--cost-center <value>]` | List visible accounts |
| `hsctl get platformServiceAccount <id>` | Get one account, including the federated credentials and the `Repository` of an imported account |
| `hsctl update platformServiceAccount <id> [--name <name>] [--description <text>] [--cost-center <value>]` | Change name, description, or cost center of a REST-created account. An empty `--cost-center` value clears it |
| `hsctl regenerate platformServiceAccountSecret <id> [--output-file <path>]` | Regenerate the client secret |
| `hsctl disable platformServiceAccount <id>` | Disable the account |
| `hsctl enable platformServiceAccount <id>` | Enable the account |
| `hsctl delete platformServiceAccount <id>` | Delete the account |
| `hsctl list platformServiceAccountOwners --service-account-id <id>` | List owners |
| `hsctl create platformServiceAccountOwner --service-account-id <id> --user-id <user>` | Add an owner |
| `hsctl delete platformServiceAccountOwner --service-account-id <id> --user-id <user>` | Remove an owner |
| `hsctl list platformServiceAccountGateways --service-account-id <id> [--sole-owner]` | List the gateways of the account (PLAT-PSA-19) |

The create and regenerate commands SHALL write the credential bundle only to the selected output. With `--output-file`, the command SHALL create a new file with mode `0600` and SHALL fail if the file exists. No command SHALL write a client secret to a log, to standard error, or to the `hsctl` configuration file.

No `hsctl` command SHALL set or change federated credentials. `hsctl apply` refuses `PlatformServiceAccount` manifests (PLAT-PSA-26). No `hsctl` command SHALL have a flag that sends `federated_credentials`.

**Imported accounts.** `hsctl list platformServiceAccounts` and `hsctl get platformServiceAccount` SHALL print every field of the API representation, including `repository_id`, `repository_url`, `source_commit_sha`, `source_path`, and `federated_credentials` with every subject key (including `events` and `environment`), so that an imported account is identified by a non-null `repository_id` and its read-only federated credentials are shown. `hsctl get platformServiceAccount` SHALL also write the required-environment line of `ci-trust-ext-api.spec.md` PLAT-CITR-26 for each credential that sets `environment`, and, for an imported account, the source lines of `hsctl-extension-commands.spec.md` CLI-EXT-07. The generated command cannot write this line, so `hsctl get platformServiceAccount` SHALL be a hand-maintained command: `cmd/hsctl/get/platformServiceAccount/cmd.go` SHALL be listed in `HAND_MAINTAINED` in `scripts/generate-cli.sh`, and its output on standard output SHALL stay the same as the generated command's output. For an imported account the output SHALL contain no `connection` object and no client secret, because the API returns neither (PLAT-PSA-23). `hsctl disable platformServiceAccount` and `hsctl enable platformServiceAccount` SHALL work for an imported account as for a REST-created account (PLAT-PSA-12).

When the API refuses a command for an imported account with `409 service_account_managed_by_repository` or `409 service_account_federation_only`, `hsctl` SHALL say that the account is managed by its `Repository`, SHALL name the API error code, and SHALL exit with a non-zero status. For `409 service_account_federation_only` it SHALL also say that the account has no client secret and that CI gets its tokens from the CI token broker (PLAT-PSA-25). The commands that write to `--output-file` SHALL remove the file that they created before the request when the request is refused, so a refusal leaves no output file.

The owner directory search (PLAT-PSA-21) serves the web console owner picker and SHALL NOT have an `hsctl` command, in the same way as the gateway directory search (GTW-ACC-13).

`hsctl create gatewayAccess` (`gateway-access-management.spec.md`, GTW-ACC-13) SHALL accept `--service-account-id <id>` in place of `--user <username>`. `hsctl update gatewayAccess` and `hsctl delete gatewayAccess` SHALL accept the account user's ID as their positional argument.

#### Scenario: PLAT-PSA-15.01 -- Credential bundle goes to a private file

- GIVEN a logged-in owner
- WHEN the owner runs `hsctl create platformServiceAccount --name fleet-bot --output-file ./fleet-bot.json`
- THEN `./fleet-bot.json` SHALL exist with mode `0600` and contain the client ID and client secret
- AND standard output and standard error SHALL contain no client secret

#### Scenario: PLAT-PSA-15.02 -- Get shows an imported account as read-only

- GIVEN the imported account `fullsend-hosted` of `Repository` R1 with `repository_url` `https://github.com/openshift-online/hypershell` and the federated credential `fullsend-main`
- WHEN an owner runs `hsctl get platformServiceAccount <fullsend-hosted id>`
- THEN the output SHALL contain `repository_id` R1, that `repository_url`, and `fullsend-main` with its provider and subject
- AND the output SHALL contain no `connection` object and no client secret
- AND `hsctl list platformServiceAccounts` SHALL show the same `repository_id` and `federated_credentials` for `fullsend-hosted`, and `repository_id` `null` for a REST-created account

#### Scenario: PLAT-PSA-15.03 -- Regenerate of an imported account is refused

- GIVEN the imported account `fullsend-hosted`
- WHEN an owner runs `hsctl regenerate platformServiceAccountSecret <fullsend-hosted id> --output-file ./fs.json`
- AND the API returns `409 service_account_federation_only`
- THEN `hsctl` SHALL exit with a non-zero status and say that the account is managed by its `Repository` and has no client secret
- AND `./fs.json` SHALL NOT exist

#### Scenario: PLAT-PSA-15.04 -- Change of an imported account is refused

- GIVEN the imported account `fullsend-hosted`
- WHEN an owner runs `hsctl update platformServiceAccount <fullsend-hosted id> --description x`, `hsctl delete platformServiceAccount <fullsend-hosted id>`, or `hsctl create platformServiceAccountOwner --service-account-id <fullsend-hosted id> --user-id <user>`
- AND the API returns `409 service_account_managed_by_repository`
- THEN `hsctl` SHALL exit with a non-zero status and say that the account is managed by its `Repository`

#### Scenario: PLAT-PSA-15.05 -- Owner disables and enables an imported account

- GIVEN the ready imported account `fullsend-hosted`
- WHEN an owner runs `hsctl disable platformServiceAccount <fullsend-hosted id>` and later `hsctl enable platformServiceAccount <fullsend-hosted id>`
- THEN each command SHALL succeed and print the account that the API returns
- AND the account SHALL be `disabled` after the first command and `ready` after the second, once the change converges (PLAT-PSA-12)

### Requirement: PLAT-PSA-16 -- hsctl Login as a PlatformServiceAccount

`hsctl` SHALL authenticate as a REST-created PlatformServiceAccount in two ways. An imported account has no client secret; CI that acts as it gets its tokens from the CI token broker (PLAT-PSA-25).

1. **Saved login.** `hsctl login --url <API URL> --client-id <client ID> --client-secret-file <path>` SHALL read the client secret from the file (`/dev/stdin` is accepted), discover the issuer (`oidc-integration.spec.md`, SEC-OIDC-12), request a management token, and save the API URL, issuer, client ID, client secret, and token to the `hsctl` configuration file with mode `0600`.
2. **Environment.** When `HSCTL_CLIENT_ID` and `HSCTL_CLIENT_SECRET` are both set, every `hsctl` command SHALL authenticate with them and SHALL NOT read or write a saved login. `HSCTL_URL` SHALL supply the API URL in this mode.

`hsctl` SHALL NOT accept the client secret as a command-line argument value.

`hsctl` SHALL request the management token with the scope `hypershell-api-access` and no other scope. It SHALL request a new management token when the current one is absent or expires within 30 seconds. It SHALL NOT use a refresh token for a PlatformServiceAccount.

`hsctl whoami` SHALL show the PlatformServiceAccount name and identify the identity as a service account. `hsctl logout` SHALL remove the saved client secret and token.

When the token endpoint rejects the client credentials, `hsctl` SHALL report that the client secret is wrong or was regenerated, that the account is disabled or deleted, or that the client ID belongs to an imported account, which has no client secret, and SHALL exit with a non-zero status. `hsctl` cannot tell these cases apart before it has a token, so the message SHALL name all of them.

#### Scenario: PLAT-PSA-16.05 -- Login with the client ID of an imported account

- GIVEN the imported account `fullsend-hosted`, whose service-account client has no client secret (PLAT-PSA-23)
- WHEN a user runs `hsctl login --url <API URL> --client-id <fullsend-hosted client ID> --client-secret-file ./secret`
- THEN the token endpoint SHALL reject the grant
- AND `hsctl` SHALL exit with a non-zero status, save no login, and name the imported-account case in its message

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

The API server integration tests SHALL also cover PLAT-PSA-23, PLAT-PSA-24, PLAT-PSA-25, and the REST refusals of PLAT-PSA-27: an imported account without a secret, the regenerate refusal, the `403 federated_credentials_import_only` refusal of a REST create and `PATCH` for an owner and for a `platform:admin`, the gRPC `PermissionDenied` for a user caller, the `service_account_managed_by_repository` refusals, the registrant without rights, the broker refusal for a REST-created account, the broker refusal in the verification mode `enforce` for an account whose `Repository` is `Unverified`, the broker acceptance of that account in the mode `observe`, and the broker refusal in both modes for a CI token with another forge identity. The control-plane tests SHALL cover the import refusals of PLAT-PSA-27 (invalid manifest, another repository, letter case of the repository path, an owner that cannot own, name taken, a `Repository` whose import is not allowed, invalid credential, a `default_branch` that is not the forge default branch, an `import_path` that is not `.hypershell`, and a forge default branch that cannot be read), the reason codes written to the `Repository` `status`, the `field_not_supported_by_provider` and `event_not_allowed` refusals of PLAT-PSA-24 with their reason codes in the `Repository` `status`, the import of `events` and `environment` with no write on a second pass, the owner convergence, the disabled state kept across import passes, the refused prune that disables the account, a restored declaration that stays disabled, and the import errors of PLAT-PSA-27 (account line, phase line, failure before the call, sanitized and cut message, write once, and removal by a later pass). The API server tests SHALL cover the telemetry allowlist of PLAT-PSA-25: a telemetry token for an account whose `Repository` is on the allowlist, and the same `403` with no Keycloak call for an account whose `Repository` is not. They SHALL also cover the `IdentityReady` refusal, the exact TokenRequest and Client Credentials requests, and the 180-second lifetime of a federated token (PLAT-PSA-25.09, PLAT-PSA-25.10, `ci-trust-ext-api.spec.md` PLAT-CITR-24). The TokenRequest test SHALL fail when the request has no audience, or has an audience other than the realm issuer, such as the default audience of the Kubernetes API server, because Keycloak refuses that token (PLAT-PSA-29.26). They SHALL also cover the refused client assertion of PLAT-PSA-25 with a Keycloak fake that answers `invalid_client`: the `502` response, the typed refusal fact with no token or assertion in it, and no change of the `IdentityReady` condition (PLAT-PSA-25.11).

The control-plane tests SHALL cover PLAT-PSA-29 against a real Kubernetes API (envtest or Kind) and a real Keycloak. A fake Keycloak is not enough, because the issuer-and-subject lookup of federated client authentication is the behavior under test. The tests SHALL include:

- **Table tests for each transition:** create, disable, enable, delete, and an account whose `name` differs from its ID, which shows that only the ID selects the objects (PLAT-PSA-29.01, PLAT-PSA-29.05, PLAT-PSA-29.06). Each test SHALL check the ServiceAccount, the client configuration (no secret, the `federated-jwt` authenticator, the issuer and the subject, the scopes), the order of the writes, and the `IdentityReady` condition with its `observed_generation`. A test against the real Kubernetes API SHALL create, for an account ServiceAccount, the OpenShift registry pull secret of PLAT-PSA-29.23, and SHALL show that the metadata-only list with the `metadata.name` and `type` field selectors finds the `kubernetes.io/dockercfg` Secret and does not find a Secret of type `kubernetes.io/service-account-token` with a name of the same form.
- **Fault tests:** a ServiceAccount deleted out of band, a client deleted out of band, an injected orphan ServiceAccount and an injected orphan client, a stop after each step of a create and of a delete, a missing namespace, a ServiceAccount whose label names another account, a failed Keycloak read, and two control-plane replicas of which only the leader acts (PLAT-PSA-29.07 to PLAT-PSA-29.14).
- **A Keycloak integration test** whose `kubernetes` identity provider trusts the test cluster's service-account issuer, with a control-plane administrator client that has no identity-provider role. It SHALL show PLAT-PSA-29.02, PLAT-PSA-29.03, and PLAT-PSA-29.21: a Client Credentials grant with a client secret fails, a grant with the token of another ServiceAccount, including the API server's own, fails, and each of two accounts authenticates as its own client with the token of its own ServiceAccount. It SHALL also show PLAT-PSA-29.26: a grant whose client assertion is a token of the account's own ServiceAccount with the default audience of the Kubernetes API server, as a TokenRequest without an audience returns, fails. This part SHALL fail, not skip, in `make kind-realm-it`, because only a real Keycloak can show that the registry token is refused. It SHALL run against a realm that has Keycloak's built-in client scopes `service_account`, `basic`, and `organization` (Development realm client scopes, below). It SHALL also show PLAT-PSA-29.22 on that realm: it provisions an imported account, and then checks that the client is enabled, has no default client scope, and has the management scope and the telemetry scope as optional client scopes.
- **Unit tests** of the telemetry scope mappers, the refusal to convert a client of the other origin, the `RegenerateSecret` refusal, the client write that Keycloak refuses with the identity-provider error (and another refused write, which reports `KeycloakClientPending`), a recording Keycloak that receives no request to an identity-provider endpoint in any path of the reconciler or the provisioner, the settings and their start failures, and the pass that repairs a changed client and then makes no write (PLAT-PSA-29.04, PLAT-PSA-29.15 to PLAT-PSA-29.18). They SHALL cover `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS`: the default `175` when the setting is unset or empty, an accepted value at each limit (`1` and `180`), a start failure that names the setting for each invalid value of PLAT-PSA-29.30, the configured value in the client of a provision and of a pass, and a pass that converges a client with another `access.token.lifespan` and then makes no write (PLAT-PSA-29.28 to PLAT-PSA-29.30). They SHALL include a fake Kubernetes API that acts as the OpenShift service-account controller: after each apply of an account ServiceAccount, it writes the annotation `openshift.io/internal-registry-pull-secret-ref` with the name `<ServiceAccount name>-dockercfg-<suffix>`, adds that name as a `secrets` entry and as an `imagePullSecrets` entry, and adds Secret metadata of that name with type `kubernetes.io/dockercfg` and the annotation `openshift.io/internal-registry-auth-token.service-account` set to the ServiceAccount name. With it, an imported account SHALL reach `IdentityReady` `True`, and a second pass SHALL make no write (PLAT-PSA-29.23). The code before this rule, which accepts no entry, SHALL fail this test. The fake SHALL record each request: the only Secret request SHALL be the metadata-only list with both field selectors, and the apply of the control plane SHALL hold no annotation, `secrets` entry, or `imagePullSecrets` entry. Negative cases SHALL keep the account `ServiceAccountPending` with no client write: a linked `kubernetes.io/service-account-token` Secret, also when its name has the dockercfg form (PLAT-PSA-29.25); a second entry; entries in only one list; a ServiceAccount annotation that is missing or names another Secret; a Secret annotation that is missing or names another ServiceAccount; a missing Secret (PLAT-PSA-29.24); and a `Forbidden` list (PLAT-PSA-29.27). A list that fails with another error SHALL leave the condition unchanged and SHALL cause no client write. They SHALL include a fake Keycloak that links a default client scope each time it accepts a write of the client representation with `serviceAccountsEnabled` `true` (PLAT-PSA-29.22). With it, a provision and a `SetEnabled` SHALL leave the client with no default client scope. A variant that links the scope again after each removal SHALL make the provision fail with an error that names the scope, and SHALL leave no client.
- **Namespace self-check tests:** a missing right of the control plane, including `list` on `secrets` (PLAT-PSA-29.27), an API server that lacks the token right or has each forbidden right, a broad group grant (including `create` `secrets`), a grant limited to the name of one account ServiceAccount (and a named grant on another ServiceAccount, which is not drift), a forbidden review, a missing or changed quota or network policy, and a missing, fail-open, audit-only, mis-bound, excluding, or narrowed admission policy or binding. A test SHALL show that extra control-plane rights are not drift, that drift does not disable a client, and that `NotFound` or `Forbidden` on the namespace or on the account ServiceAccount reports `NamespaceUnavailable` (PLAT-PSA-29.11). Each SHALL fail closed with its reason and recover after the fix, and a failed read SHALL keep the last result (PLAT-PSA-29.19). A test SHALL show that without the namespace setting imported accounts report `NotConfigured` and a recording Keycloak receives no call (PLAT-PSA-29.20).

**Development realm client scopes.** The realm import of this repository (`deploy/base/keycloak/keycloak.yaml`) SHALL define Keycloak's built-in client scopes `service_account`, `basic`, and `organization` with the protocol mappers and attributes that Keycloak gives them in a new realm of the Keycloak version that the deployment runs. A realm that Keycloak upgrades migrated has these scopes, so the Kind tests then run against the client scopes of the deployed realms. The realm import SHALL NOT add them to the realm's default client scope lists (`defaultDefaultClientScopes` and `defaultOptionalClientScopes`), and SHALL NOT list them in the scopes of its other clients. The tokens of the other clients of the realm SHALL keep every claim that the platform and the tests read from them, for example `sub`, `preferred_username`, `realm_access.roles`, and the audiences. The Kind realm tests (`scripts/kind/render-realm-config_test.sh`, `make kind-realm-it`) and the Kind e2e suites, including the console suite, SHALL pass with them.

The API server tests SHALL cover `PlatformServiceAccountIdentityService`: the `PermissionDenied` refusal for a user caller and for a `platform:admin`, a list and a watch that return only imported accounts, the delete event, the `observed_generation` range check, the update of `keycloak_client_uuid` and `subject` after a recreate, and the report that makes no write when it equals the stored state.

The `hsctl` unit tests SHALL run against a fake API server and SHALL cover: the `hsctl apply` refusal of PLAT-PSA-26 for a single document and for a multi-document input from `-f` and `-k`, with and without `--dry-run`, with no request received by the fake server; the imported-account output of `hsctl get` and `hsctl list` (PLAT-PSA-15.02); the refusal messages and the removed output file for `409 service_account_federation_only` and `409 service_account_managed_by_repository` (PLAT-PSA-15.03, PLAT-PSA-15.04); disable and enable of an imported account (PLAT-PSA-15.05); and the login rejection message (PLAT-PSA-16.05).

CI SHALL exercise, against a real Keycloak and a real OpenShell gateway: account creation, management API access, gateway creation by the account, a grant to another gateway, a gateway token accepted by its gateway and rejected by another gateway and by the management API, default-workspace membership for the `user` tier, the cost-center metric, secret regeneration, disable and enable, the sole-gateway-owner delete refusal, and the `hsctl` flows of PLAT-PSA-16 and PLAT-PSA-17. It SHALL also exercise, with a CI OIDC token and the CI token broker: a federated management token that creates a gateway owned by an imported account, a federated gateway token accepted by that gateway, two CI token subjects that map to the one account user with no new Keycloak user, and the refusal after the account is disabled (PLAT-PSA-25).

#### Scenario: PLAT-PSA-18.01 -- End-to-end run covers both planes

- GIVEN the e2e suite runs with a PlatformServiceAccount
- WHEN the suite completes
- THEN it SHALL have called the management API with a management token
- AND it SHALL have run an OpenShell CLI command with a gateway token obtained through `hsctl connect gateway`

#### Scenario: PLAT-PSA-18.02 -- Development realm has the built-in client scopes of a deployed realm

- GIVEN the Kind cluster runs Keycloak with the realm import of `deploy/base/keycloak/keycloak.yaml`
- WHEN a test lists the client scopes of the `hypershell` realm
- THEN the list SHALL contain `service_account`, `basic`, and `organization`
- AND the realm's default client scope lists SHALL NOT contain them
- AND a token of each client that the realm import defines SHALL carry the claims that the platform reads from it
- AND `make kind-realm-it` SHALL import a PlatformServiceAccount whose client has no default client scope and has the management scope and the telemetry scope as optional client scopes
