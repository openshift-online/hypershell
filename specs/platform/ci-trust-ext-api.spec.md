# CI Trust Extension API - self-service keyless CI on a gateway

**Date:** 2026-11-04
**Status:** Draft
**Related:** [`data-model.spec.md`](./data-model.spec.md) (CIProvider / CITrust kinds, PLAT-DATA-24/25), [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (CIProvider `ci-federation:admin` authorization SEC-RBAC-21, CITrust per-gateway tenancy SEC-RBAC-22), gitops `specs/ci-oidc-federation.spec.md` (platform Keycloak federation design), [`control-plane.spec.md`](./control-plane.spec.md) (reconciler, late-bound placement CTRL-CORE-10), [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md) (gateway Keycloak client id = immutable gateway resource id, used as the exchange audience), [`agent-workspace-gateway-api.spec.md`](./agent-workspace-gateway-api.spec.md) (AGT-WSP OpenShell admin workspace realization reused for the derived CI workspace), [`openshell-gateway.spec.md`](./openshell-gateway.spec.md) (OSG-CORE-18 workspace mode), `gateway-access-management.spec.md` (GTW-ACC Keycloak role bridge), [`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md) (PLAT-PSA-23 to PLAT-PSA-27 imported PlatformServiceAccounts and their federated credentials)
**Transitional:** [`ci-trust-ext-api.transitional.spec.md`](./ci-trust-ext-api.transitional.spec.md) (PLAT-CITT: the direct Keycloak exchange kept while CI moves to the broker)

## Overview

A HyperShell user enables their own CI (GitHub Actions or GitLab CI/CD) to run
Fullsend agents against a gateway they manage, with **no stored secret**. The CI job
mints its native OIDC token, exchanges it at the HyperShell CI token broker
(PLAT-CITR-17), and receives a short-lived OpenShell access token scoped to a
workspace on that gateway.

CI identity is **deny-by-default**. A CI run gets a HyperShell identity only when a
HyperShell resource explicitly trusts it:

- a `CITrust` (PLAT-DATA-25) gives CI that matches its subject access to one existing
  gateway, with the trust's `role`; or
- a federated credential of an imported `PlatformServiceAccount`
  (`platform-service-accounts.spec.md`, PLAT-PSA-24 and PLAT-PSA-27) lets CI that
  matches it act as that account, with the account's rights (`gateway:creator` and the
  gateways it was granted or created). Only the `.hypershell` declaration of a
  registered `Repository` can set a federated credential, and it can trust only that
  same repository.

The API server is the only token-exchange broker for CI. It checks the CI token
against these resources, and calls Keycloak only when one matches (PLAT-CITR-17,
PLAT-CITR-20).

This spec defines the reconcile contract and security model for the two extension
kinds whose data model lives in [`data-model.spec.md`](./data-model.spec.md):

- **CIProvider** (PLAT-DATA-24): registration of a CI OIDC issuer, authorized by
  the narrow `ci-federation:admin` role (not `platform:admin`; see
  [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
  SEC-RBAC-21). Realized as a validation-only Keycloak identity provider.
- **CITrust** (PLAT-DATA-25): a gateway owner or admin's declaration that CI
  matching a subject claim predicate may federate into that gateway, authorized
  by the per-gateway `CanManageGatewayResources` tenancy check (SEC-RBAC-22).
  Realized as a scoped Keycloak claim-to-workspace mapping, a token-exchange
  permission, and a gateway RBAC binding.

The authorization model for both kinds (the `ci-federation:admin` role for
`CIProvider` and the per-gateway tenancy for `CITrust`) is specified canonically
in [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
(SEC-RBAC-21, SEC-RBAC-22); this spec defers to it and restates only the
per-gateway tenancy gate in PLAT-CITR-03.

There is no secret in the repo, no OAuth app to register on the forge, and no
operator Terraform per tenant: a `CITrust` is the entire self-service act. This is
the declarative, user-owned face of the platform federation described in the
gitops `ci-oidc-federation.spec.md`; a `CIProvider` IS that spec's per-forge IdP.

## Architecture

A `CITrust` reaches the API Server two ways: a human runs `hsctl apply` (or the SDK)
authorized by the per-gateway tenancy check (SEC-RBAC-22), or the control-plane
`RepositoryReconciler` imports a `.hypershell`-declared `CITrust` as the repository owner
(PLAT-CITR-10, SEC-RBAC-26). Both land the same stored record; reconciliation downstream
is identical.

```
user -> hsctl apply CITrust ──▶ API Server (PostgreSQL)
repo  -> .hypershell import  ──▶ (control-plane RepositoryReconciler, as repo owner)
                                     │ gRPC watch (ext kinds)
                                     ▼
                          Control Plane reconciler (per cluster)
                                     │ reuses Keycloak admin client
                                     │ (components/control-plane/internal/keycloak)
             ┌───────────────────────┼───────────────────────────┐
             ▼                       ▼                             ▼
   validate-only OIDC IdP    scoped claim->workspace      gateway RBAC binding
   (from CIProvider)         mapper + token-exchange       (role in gh-<owner> /
                             permission onto gateway aud    gl-<namespace>)

later, at CI time (no control-plane involvement):
   CI run -> mint OIDC token (aud pinned) -> POST /api/hypershell/v1/ci/token (API Server)
          -> API Server verifies the token and matches a CITrust or a federated credential
             (no match -> 403; Keycloak is not called)
          -> CITrust: API Server exchanges at the cluster Keycloak as the confidential federation client
             PlatformServiceAccount: API Server gets a TokenRequest token for the account's own
             Kubernetes ServiceAccount and authenticates as the account's own client
          -> OpenShell token (workspace-scoped) or account token -> gateway or management API
```

The control plane already provisions Keycloak clients and protocol mappers
programmatically for gateways (`ProvisionGatewayClient`, `createProtocolMappers`
in `components/control-plane/internal/keycloak/client.go`). CIProvider/CITrust
reconciliation reuses that admin-REST client. The CI exchange authorization is
**config-driven** (PLAT-CITR-08): the control plane selects, by configuration and
not by code, how it realizes the token-exchange grant, because fleet Keycloaks run
different token-exchange generations. Two modes exist:

- **fgap-v1 mode** (the hyp0 fleet today): Keycloak runs legacy token exchange
  (`TOKEN_EXCHANGE`) with fine-grained admin authorization v1
  (`ADMIN_FINE_GRAINED_AUTHZ`) **enabled**. External-to-internal exchange is gated
  by two fine-grained grants the control plane SHALL attach (PLAT-CITR-11): an IdP
  token-exchange grant and a target-gateway-client token-exchange grant, each
  scoped to the shared federation requester client. The v2 external-internal path
  is not usable here because it rejects `subject_issuer` and does not wire IdP
  token-exchange permissions.
- **v2-attribute mode**: Keycloak runs external-to-internal token-exchange v2
  (`TOKEN_EXCHANGE_EXTERNAL_INTERNAL_V2`); the control plane authorizes the
  exchange by setting the `standard.token.exchange.enabled` attribute on the
  target gateway client, and the v1 permission API
  (`.../identity-provider/instances/<alias>/management/permissions`) is neither
  needed nor called.

Selecting the mode by configuration lets the fleet revert to v2 (RHBK >= 26.7,
once v2 wires IdP token-exchange permissions) with a configuration change and no
code change. The CI exchange requester is a **confidential** federation client in
every mode. It has no client secret: Keycloak authenticates it only with the API
server's client assertion, the API server's projected Kubernetes service-account token
(PLAT-CITR-19). The CI run's OIDC token is the only credential that CI presents
(PLAT-CITR-17). The fgap-v1 grants reuse the
same admin-REST flow as the e2e helper `EnsureE2ETokenExchange` /
`enableTokenExchangePermissions`, generalized from the fixed `hypershell-e2e`
requester to the CI federation requester (PLAT-CITR-11); that helper's own
impersonation use on the separate e2e subsystem
(`ephemeral-pr-environments.spec.md`) is unchanged.

## Requirements

### Requirement: PLAT-CITR-01 -- CIProvider Realization

The control plane SHALL realize each `CIProvider` as a **validation-only** OIDC
identity provider on the cluster Keycloak: signature validation against
`jwks_url`, issuer equal to `issuer`, and audience equal to `audience`. The IdP
SHALL NOT have an authorization-code flow enabled and SHALL hold no usable client
secret. The control plane SHALL write the realized alias to
`CIProvider.status.idp_alias` and set the resource Ready only when the IdP exists
and its JWKS is reachable.

A `CIProvider` SHALL be realized at most once per distinct `issuer` on a given
cluster Keycloak; multiple `CIProvider` records with the same issuer are a
conflict and SHALL be rejected with 409.

When the platform federation (the gitops realm configuration) already provisions
the identity provider and its claim mappers for a forge (for example the
`github-actions` IdP and its `repository` / `repository_owner` / `ref` claim
mappers), the control plane SHALL **adopt** that existing IdP: it SHALL record the
existing alias in `status.idp_alias` rather than create a second, parallel IdP,
and it SHALL NOT delete a platform-provisioned IdP on `CIProvider` delete. The
recorded alias SHALL be the alias Keycloak actually holds, so later reconcile
passes and the token exchange resolve the same IdP.

The alias the control plane adopts SHALL be selected from `CIProvider.idp_alias`
(PLAT-DATA-24) when that field is set, and SHALL otherwise be derived from the
`forge` and `issuer`. `idp_alias` is the single declarative source of truth shared
with the platform federation: the terraform `ci_forges` map key that names the IdP
(for example `github-actions`) is set as `CIProvider.idp_alias`, so the control
plane adopts exactly the IdP terraform provisioned instead of a derived alias that
may not match. The derived alias is the fallback used only when `idp_alias` is
unset; a set `idp_alias` that names no existing IdP is realized by creating that IdP
under the given alias, not by falling back to the derived alias.

#### Scenario: PLAT-CITR-01.01 -- JWKS Unreachable Holds Not-Ready

- GIVEN a `CIProvider` whose `jwks_url` the cluster Keycloak cannot reach
- WHEN the control plane reconciles it
- THEN the `CIProvider` SHALL NOT be marked Ready
- AND its status SHALL name the unreachable JWKS endpoint

#### Scenario: PLAT-CITR-01.02 -- Platform-Provisioned IdP Is Adopted, Not Duplicated

- GIVEN the gitops realm configuration has already created the `github-actions` IdP
- WHEN the control plane reconciles a `github` `CIProvider` for that issuer
- THEN it SHALL record `status.idp_alias = github-actions`
- AND it SHALL NOT create a second IdP for the same issuer
- AND deleting the `CIProvider` SHALL NOT delete the platform-provisioned IdP

#### Scenario: PLAT-CITR-01.03 -- Explicit idp_alias Is Preferred Over the Derived Alias

- GIVEN a `github` `CIProvider` whose `idp_alias` is set to `github-actions`
- AND the alias derived from `forge` and `issuer` would be a different value
- WHEN the control plane reconciles the `CIProvider`
- THEN it SHALL adopt the IdP named by `idp_alias` (`github-actions`), not the derived alias
- AND a `CIProvider` with `idp_alias` unset SHALL adopt the IdP named by the derived alias

---

### Requirement: PLAT-CITR-02 -- CITrust Realization

For a Ready `CITrust`, the control plane SHALL realize three things and nothing
secret:

1. A **scoped claim-to-group mapping** on the referenced `CIProvider` IdP that
   accepts only tokens whose claims match the compiled `subject` predicate -- which
   SHALL include the repository/owner identity claim for GitHub/Forgejo
   (`repository`/`repository_owner`) or `project_path` for GitLab, since a
   ref/environment-only predicate is not a trust boundary -- and lands the matched
   identity in a **per-trust group** isolated to that one `CITrust` (its subject
   and its gateway). The group SHALL NOT be a shared per-owner group: aggregating
   distinct trusts' roles onto one `gh-<owner>` group would let a low-privilege
   repository inherit a sibling repository's higher role and leak roles across
   gateways.
2. A **token-exchange authorization** that allows the shared, **confidential**
   federation client to exchange a token from the `CIProvider` IdP onto the target
   gateway's audience, so the exchange grant can mint a gateway-scoped token. It
   SHALL be realized through the configured authorization mode (PLAT-CITR-08): the
   two fine-grained v1 grants scoped to the federation requester client
   (PLAT-CITR-11) in fgap-v1 mode, or the external-to-internal v2 attribute on the
   gateway client in v2-attribute mode.
3. A **gateway RBAC binding** granting `role` to that per-trust group on the
   referenced `Gateway`, so a matched identity holds exactly the role its own
   `CITrust` grants on its own gateway and nothing more.

The derived workspace label (`gh-<owner>` for GitHub, `gl-<namespace>` for GitLab)
remains the forge-namespaced tenancy namespace reported in `CITrust` status and
used for quota; it is a display/quota namespace, not the RBAC group the role binds
to.

The control plane SHALL render no raw credential, PEM, or `Secret` for a
`CITrust`. The requester authenticates with the API server's client assertion
(PLAT-CITR-19), which belongs to the API server's deployment configuration, not to a
`CITrust`. Deleting a `CITrust` SHALL
remove the per-trust subject mapper, which is the authoritative revocation (the
deleted subject can no longer enter its group and so holds no role); the inert
per-trust group and the gateway's shared exchange opt-in MAY be left in place.

#### Scenario: PLAT-CITR-02.01 -- Forge-Namespaced Workspace Derivation

- GIVEN a `CITrust` referencing a `github` `CIProvider` with `subject.repository = acme/app`
- AND a second `CITrust` referencing a `gitlab` `CIProvider` with `subject.project_path = acme/app`
- WHEN both are reconciled
- THEN the first SHALL map to workspace `gh-acme` and the second to `gl-acme`
- AND the two SHALL be isolated workspaces with independent RBAC

#### Scenario: PLAT-CITR-02.02 -- Same-Owner Repositories Do Not Cross-Inherit

- GIVEN a `CITrust` for `subject.repository = acme/low` granting `openshell-user` on `gw-1`
- AND a second `CITrust` for `subject.repository = acme/high` granting `openshell-admin` on `gw-1`
- WHEN both are reconciled
- THEN each SHALL bind its role to its own per-trust group, not a shared `gh-acme` group
- AND a token from `acme/low` SHALL hold only `openshell-user` (it SHALL NOT inherit `openshell-admin`)
- AND a `CITrust` role granted on one gateway SHALL NOT bind onto another gateway's client

---

### Requirement: PLAT-CITR-03 -- Gateway Tenancy and Role Bound

The API server SHALL reject a `CITrust` create, update, or delete unless the
caller can manage the referenced `Gateway` -- `gateway:owner` or `gateway:admin`
on it, or `platform:admin` -- with 403; this is the shared
`CanManageGatewayResources` per-gateway tenancy check, authorized identically to
the other gateway-scoped extension kinds and specified canonically in
`security/rbac-enforcement.spec.md` (SEC-RBAC-22). The `gateway_id` SHALL be read
from the request body on create and from the stored record on update and delete.
The API server SHALL reject a `CITrust` whose `role` exceeds the caller's own
rights on that gateway, with 403. A `CITrust` therefore can only grant CI access
to a gateway the caller controls, and never more authority than the caller holds.
Deny-by-default holds: an unbound caller, a `gateway:creator` with no binding on
the referenced gateway, a `gateway:viewer`, and a caller bound only to a
different gateway SHALL all be rejected on write.

#### Scenario: PLAT-CITR-03.01 -- Cross-Tenant Grant Impossible

- GIVEN caller A manages gateway `gw-a` and caller B manages gateway `gw-b`
- WHEN caller A creates a `CITrust` referencing `gw-b`
- THEN the API server SHALL reject it with 403
- AND no Keycloak mapping or RBAC binding SHALL be created for `gw-b`

---

### Requirement: PLAT-CITR-04 -- Subject Predicate Is the Trust Boundary; Audience Pinning and Default-Deny

The real trust boundary SHALL be the per-subject claim predicate, not the
audience. The federated audience SHALL come from `CIProvider.audience` and SHALL
NOT be settable on a `CITrust`; a token whose `aud` does not equal the pinned
audience SHALL be rejected at exchange. The pinned audience is necessary but NOT
sufficient: because any repository on the forge can mint a token carrying that
audience, the exchange SHALL additionally succeed only for a token whose
`repository` and `repository_owner` claims (and any tighter claims the `subject`
sets) match a `CITrust` predicate for the requested gateway. For a `github` or
`gitlab` provider, the token's immutable ID claims (`repository_id` and
`repository_owner_id`, or `project_id` and `namespace_id`) SHALL also equal the IDs that
the API server recorded for the predicate (PLAT-DATA-25). A token that carries the
right audience but a non-matching `repository`, `repository_owner`, or immutable ID
SHALL be rejected. Claims that do not match any `CITrust` subject predicate SHALL yield no
roles; the gateway SHALL reject a session that carries no workspace role
(default-deny). Once any `CITrust` exists for a gateway, the exchange SHALL remain
closed to every repository that no `CITrust` predicate admits.

The CI token broker (PLAT-CITR-17) SHALL enforce the audience pin and the subject
predicate before it calls Keycloak, with the claim matching rule of PLAT-DATA-25. The
scoped Keycloak claim mapping of PLAT-CITR-02 SHALL stay in place as a second gate.

#### Scenario: PLAT-CITR-04.01 -- Wrong Audience Rejected

- GIVEN a CI token minted with an audience other than the provider's pinned `audience`
- WHEN it is presented to the CI token broker
- THEN the broker SHALL reject it with `403 Forbidden` and SHALL NOT call Keycloak
- AND no OpenShell token SHALL be issued

#### Scenario: PLAT-CITR-04.02 -- Correct Audience But Wrong Repository Rejected

- GIVEN a `CITrust` for `subject.repository = openshift-online/hypershell` on a gateway
- AND a CI token carrying the pinned `audience` but minted from a different repository
- WHEN that token is presented to the CI token broker for that gateway
- THEN the broker SHALL reject it with `403 Forbidden` and SHALL NOT call Keycloak
- AND no OpenShell token SHALL be issued
- AND Keycloak SHALL create no user for that token

---

### Requirement: PLAT-CITR-05 -- Lifecycle and Referential Integrity

A `CIProvider` SHALL be deletable only when no `CITrust` and no PlatformServiceAccount
federated credential (PLAT-PSA-24) references it (409 otherwise). Deleting a `CITrust` SHALL remove its claim mapping, token-exchange
permission, and gateway RBAC binding before the record is removed. Deleting the
referenced `Gateway` SHALL cascade-remove its `CITrust` records and their realized
artifacts.

#### Scenario: PLAT-CITR-05.01 -- CIProvider Delete Blocked While Referenced

- GIVEN a `CIProvider` with one `CITrust` referencing it
- WHEN a delete is requested on the `CIProvider`
- THEN the API server SHALL reject it with 409

#### Scenario: PLAT-CITR-05.02 -- Deleting a CITrust Revokes the Exchange

- GIVEN a `CITrust` whose subject can currently exchange its CI token for a gateway-scoped token
- WHEN the `CITrust` is deleted
- THEN the control plane SHALL remove the claim mapping, token-exchange authorization, and gateway RBAC binding
- AND a subsequent exchange for that subject SHALL fail

---

### Requirement: PLAT-CITR-06 -- Status and Workflow Hint

A Ready `CITrust` SHALL surface in status: `exchange_endpoint` (the URL of the
CI token broker, `/api/hypershell/v1/ci/token` on the public API URL, PLAT-CITR-17),
`workspace` (the derived forge-namespaced workspace), and `workflow_hint` (a runnable
CI snippet for the provider's forge that mints the OIDC token with the pinned audience
and sends it to the broker with the trust's gateway ID as `audience`). The
`workflow_hint` SHALL NOT contain any secret.

A `CITrust` SHALL be **Ready** when all of these hold:

- its `status.exchange_endpoint` and `status.workspace` are set. The control plane
  writes them only after it has realized the trust (PLAT-CITR-02, PLAT-CITR-15);
- the referenced `CIProvider`'s `status.idp_alias` is set (PLAT-CITR-01). The broker
  sends it as the `subject_issuer` of the exchange (PLAT-CITR-17).

An update that changes `subject` or `ci_provider_id`, over REST or the import write
path, SHALL clear `status.exchange_endpoint`, `status.workspace`, and
`status.workflow_hint` in the same write. The trust is then not Ready until the control
plane realizes the new values and writes the status again. The CI token broker uses
only a Ready `CITrust` (PLAT-CITR-17).

#### Scenario: PLAT-CITR-06.01 -- A changed subject is not Ready until it is realized

- GIVEN a Ready `CITrust` for `subject.repository = acme/app`
- WHEN its owner changes `subject.environment` to `prod`
- THEN the update SHALL clear `status.exchange_endpoint`, `status.workspace`, and `status.workflow_hint`
- AND the broker SHALL refuse a token for that trust with `403 Forbidden` and no Keycloak call until the control plane writes the status again

#### Scenario: PLAT-CITR-06.02 -- A provider without an identity provider alias

- GIVEN a `CITrust` whose status is set, and whose `CIProvider` has no `status.idp_alias`
- WHEN a CI run whose token matches the trust posts it to the broker
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`
- AND it SHALL NOT call Keycloak

---

### Requirement: PLAT-CITR-07 -- Multi-Forge Support

The control plane SHALL support `github`, `gitlab`, and `forgejo` providers
through the same reconcile path, differing only in the OIDC issuer, the subject
claim shape (per PLAT-DATA-25), and the `subject_issuer` used at exchange. Each
distinct GitLab or Forgejo instance SHALL be a separate `CIProvider` (issuers
differ). A provider whose issuer OIDC discovery or JWKS is not reachable from the
cluster Keycloak SHALL hold Not-Ready per PLAT-CITR-01; this is the expected state
for an internal forge (e.g. `gitlab.cee.redhat.com`) until a reachable path
exists.

---

### Requirement: PLAT-CITR-08 -- Config-Driven Token-Exchange Authorization Mode

The control plane SHALL select how it realizes the CI token-exchange authorization
by **configuration, not by code** (separate configuration from code): a configured
mode SHALL choose between the fine-grained-authorization v1 grant flow (fgap-v1
mode, PLAT-CITR-11) and the external-to-internal token-exchange v2 attribute flow
(v2-attribute mode). Moving the fleet from one mode to the other -- for example
reverting to v2 once a Keycloak release (RHBK >= 26.7) wires IdP token-exchange
permissions into v2 -- SHALL require only a configuration change and SHALL NOT
require a code change. In every mode the requester SHALL be the shared
**confidential** federation client, and the API server SHALL be its only caller
(PLAT-CITR-17, PLAT-CITR-19). The CI run's OIDC token SHALL be the only credential
that CI presents; no client secret SHALL be required anywhere in CI.

In **v2-attribute mode** the control plane SHALL authorize the exchange through the
Keycloak external-to-internal token-exchange v2 mechanism
(`TOKEN_EXCHANGE_EXTERNAL_INTERNAL_V2`), driven through the Keycloak admin REST
API, by setting the `standard.token.exchange.enabled` attribute on the target
gateway client; it SHALL NOT call the v1 token-exchange permission API
(`.../identity-provider/instances/<alias>/management/permissions`).

In **fgap-v1 mode** the control plane SHALL authorize the exchange through the
fine-grained admin authorization v1 permission API by attaching the two grants of
PLAT-CITR-11, and SHALL NOT rely on the v2 attribute as the authorization.

Each mode SHALL realize only the artifacts its own mechanism needs, and the
reconciler SHALL NOT fail because a mechanism the OTHER mode uses is unavailable on
the running Keycloak: in v2-attribute mode a 501 from the v1 permission API SHALL
NOT fail reconciliation, and in fgap-v1 mode the absence of v2 external-internal
support SHALL NOT fail reconciliation.

The exchange this authorizes is, in both modes, a token-exchange grant that the API
server sends to the realm token endpoint, authenticated as the federation client,
presenting the forge's OIDC JWT as the `subject_token`, the
`CIProvider` IdP alias as the `subject_issuer`, and the referenced gateway's client
as the `audience`; a successful exchange returns a workspace-scoped access token.

#### Scenario: PLAT-CITR-08.01 -- Mode Is Selected by Configuration, Not Code

- GIVEN a fleet Keycloak running fine-grained admin authorization v1 (fgap-v1)
- WHEN the control plane is configured for fgap-v1 mode
- THEN it SHALL authorize the exchange through the v1 fine-grained grant flow (PLAT-CITR-11)
- AND reconfiguring the same build to v2-attribute mode SHALL switch it to the v2 attribute flow with no code change

#### Scenario: PLAT-CITR-08.02 -- The Inactive Mode's API Is Not Required

- GIVEN the control plane configured for v2-attribute mode on a Keycloak whose v1 permission API returns 501
- WHEN it reconciles a `CITrust`
- THEN it SHALL authorize the exchange through the v2 attribute flow
- AND it SHALL NOT call the v1 token-exchange permission API
- AND reconciliation SHALL NOT fail because that v1 API returns 501

---

### Requirement: PLAT-CITR-09 -- Idempotent Reconcile That Survives Realm Reconcile

CITrust reconciliation SHALL be idempotent and re-entrant: repeated reconciles of
an unchanged `CITrust` SHALL converge to the same Keycloak state without creating
duplicate artifacts or erroring on already-present ones, per the reconciliation
contract (`specs/standards/control-plane/reconciliation-contract.spec.md`,
STD-RCON-02). This idempotency SHALL cover whichever token-exchange authorization
artifacts the configured mode (PLAT-CITR-08) realizes, including the fgap-v1 scope
permissions and client policies of PLAT-CITR-11 in fgap-v1 mode. Every realized artifact SHALL coexist with the periodic
realm-reconcile job that re-applies the gitops realm configuration: artifacts the
control plane creates SHALL NOT be pruned by that job, and artifacts the gitops
configuration owns (the IdP and its claim mappers) SHALL be adopted rather than
recreated or deleted (per PLAT-CITR-01). A failed read of Keycloak state SHALL be
treated as unknown, not absent, so the reconciler SHALL NOT delete or re-create an
artifact on a transient admin-API failure (STD-RCON-08).

#### Scenario: PLAT-CITR-09.01 -- Artifacts Survive the Realm-Reconcile Job

- GIVEN a Ready `CITrust` whose exchange authorization and RBAC binding are realized
- WHEN the periodic realm-reconcile job re-applies the gitops realm configuration
- THEN the `CITrust` exchange SHALL keep working without a new reconcile pass
- AND a subsequent reconcile of the unchanged `CITrust` SHALL make no duplicate artifact

---

### Requirement: PLAT-CITR-10 -- Declarative `.hypershell` Import of a CITrust

A `CITrust` SHALL be declarable in a repository's `.hypershell` root and reconciled
by the control-plane `RepositoryReconciler` as an importable Kind, so a repository can
enable its own keyless CI federation declaratively next to the `Gateway` it federates
onto, with no human `hsctl apply` step. `CITrust` is one of the importable Kinds defined
canonically in [`data-model.spec.md`](./data-model.spec.md) ("Declarative `.hypershell`
Import", PLAT-DATA-11); `CIProvider` is NOT importable (it is a platform-wide
registration authored by `ci-federation:admin` over HTTP, PLAT-DATA-24 / SEC-RBAC-21) and
a manifest references it by name only.

The import SHALL:

- Resolve the `CITrust`'s foreign-key references BY NAME, through the same find-by-name
  path the ext API exposes (the `name` column added for ext kinds in #871/#873):
  `ci_provider_id` to the `CIProvider` whose `name` matches, and `gateway_id` to the
  `Gateway` whose `name` matches. A reference that does not resolve SHALL fail that
  `CITrust`'s import.
- Mark the imported `CITrust` with its originating `Repository` (`repository_id`) set
  server-side, and prune it per-`Repository` when it is removed from `.hypershell`,
  exactly as for the other importable Kinds. A re-import of unchanged repository state
  SHALL be idempotent, and a `CITrust` created directly over REST SHALL NOT be pruned by
  another `Repository`'s import.
- Be authorized as the control-plane import identity, satisfying the per-gateway tenancy
  of SEC-RBAC-22 through `Repository` ownership of the referenced gateway rather than a
  human role binding: the import writes a `CITrust` only onto a `Gateway` the SAME
  `Repository` owns, which is the "applies as the repository owner" path. This tenancy
  gate is specified canonically in
  [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
  (SEC-RBAC-26).
- Accept the manifest shape without a 400: the nested `spec.subject.{repository,
  ref_protected}` already matches the presenter; `metadata.description` SHALL be accepted
  and persisted like the other importable Kinds (gateway and repository manifests also
  carry a description); and a valid `role` such as `openshell-user` SHALL pass validation.

#### Scenario: PLAT-CITR-10.01 -- CITrust Imports With References Resolved by Name

- GIVEN a `Repository` whose `.hypershell` root declares a `Gateway` named `agents-gateway` (owned by that `Repository`) and a `CITrust` named `github-actions-hypershell` whose `ci_provider_id` names the `github-actions` `CIProvider` and whose `gateway_id` names `agents-gateway`
- WHEN the control-plane import reconciler runs
- THEN it SHALL resolve `ci_provider_id` and `gateway_id` by name, upsert the `CITrust` owned by the `Repository`, and leave a `ci_trusts` row with the resolved ids
- AND the importer SHALL NOT log `ignoring non-importable kind kind=CITrust`

#### Scenario: PLAT-CITR-10.02 -- Description and Role Do Not Fail the Import

- GIVEN an imported `CITrust` manifest carrying `metadata.description` and `role: openshell-user`
- WHEN the import renders and upserts it
- THEN the write SHALL NOT be rejected with 400
- AND the description SHALL be persisted and the role SHALL validate

#### Scenario: PLAT-CITR-10.03 -- Import Cannot Federate Onto a Gateway It Does Not Own

- GIVEN a `Repository` import declaring a `CITrust` whose `gateway_id` names a `Gateway` owned by a different `Repository` or created directly over REST
- WHEN the import reconciler attempts to write it
- THEN the write SHALL be refused (SEC-RBAC-26)

---

### Requirement: PLAT-CITR-11 -- Fine-Grained v1 Token-Exchange Grants

In fgap-v1 mode (PLAT-CITR-08), external-to-internal token exchange is gated by two
independent fine-grained authorization v1 checks, and the control plane SHALL
attach BOTH for each `CITrust`, each scoped to the shared confidential federation
(requester) client:

1. **IdP token-exchange grant.** The control plane SHALL enable fine-grained
   authorization on the `CIProvider` IdP, SHALL create a client policy naming the
   federation requester client, and SHALL attach that policy to the IdP's
   `token-exchange` scope permission on the `realm-management` resource server.
   Without it the IdP-level exchange-authorization check denies the exchange.
2. **Target-client token-exchange grant.** The control plane SHALL enable
   fine-grained authorization on the target gateway client, SHALL create a client
   policy naming the federation requester client, and SHALL attach that policy to
   that client's `token-exchange` scope permission on the `realm-management`
   resource server. Without it the target-client-level exchange-authorization check
   denies the exchange.

Both grants SHALL generalize the existing fgap-v1 building blocks
(`EnsureE2ETokenExchange` / `enableTokenExchangePermissions`) from the fixed
`hypershell-e2e` requester to the CI federation requester client, rather than
duplicating that flow. The grants SHALL be scoped to the requester client: only
the named federation client -- not any client -- SHALL be authorized to exchange
onto the IdP and onto the gateway client. This fixes the per-requester
exchange-scoping behavior the reconciler previously left unresolved. Both grants
SHALL be idempotent: a repeated reconcile SHALL reuse an existing permission, scope
permission, and client policy rather than create a duplicate (PLAT-CITR-09).

#### Scenario: PLAT-CITR-11.01 -- Both Grants Attached for the Requester

- GIVEN the control plane in fgap-v1 mode reconciles a `CITrust` for a gateway
- WHEN reconciliation completes
- THEN fine-grained authorization SHALL be enabled on the `CIProvider` IdP and its `token-exchange` scope permission SHALL carry a client policy naming the federation requester client
- AND fine-grained authorization SHALL be enabled on the target gateway client and its `token-exchange` scope permission SHALL carry a client policy naming the federation requester client
- AND a CI token matching the trust SHALL exchange onto the gateway with no manual admin-API step

#### Scenario: PLAT-CITR-11.02 -- Grants Are Idempotent on Re-Run

- GIVEN a `CITrust` whose two fgap-v1 grants are already realized
- WHEN the control plane reconciles the unchanged `CITrust` again
- THEN it SHALL reuse the existing permissions and client policies
- AND it SHALL NOT create a duplicate permission or client policy

#### Scenario: PLAT-CITR-11.03 -- Missing Either Grant Denies the Exchange

- GIVEN only the IdP token-exchange grant is present and the target-client grant is absent
- WHEN a matching CI token is presented for exchange onto the gateway
- THEN Keycloak SHALL deny the exchange at the target-client exchange-authorization check
- AND a complete reconcile SHALL attach both grants so the exchange succeeds

---

### Requirement: PLAT-CITR-12 -- OIDC IdP Type-Claim Check Disabled for Forge Tokens

A GitHub Actions OIDC token carries `typ: "JWT"`, which is not in Keycloak's set of
supported token types, so the IdP's type-claim check SHALL be disabled
(`disableTypeClaimCheck = true`) on the `CIProvider` IdP or the forge token is
rejected before any exchange-authorization gate is reached. This attribute is owned
**declaratively by the gitops Keycloak IdP configuration** (the Terraform IdP
module), not minted per `CITrust` by the control plane, consistent with the
IdP-adoption rule (PLAT-CITR-01): the control plane SHALL adopt the gitops-owned
IdP and SHALL NOT strip or override this attribute. When the control plane itself
creates the IdP (no gitops-provisioned IdP exists to adopt), it SHALL set
`disableTypeClaimCheck = true` so forge tokens validate.

#### Scenario: PLAT-CITR-12.01 -- Forge Token Type Claim Does Not Block Exchange

- GIVEN a `CIProvider` IdP for GitHub Actions whose tokens carry `typ: "JWT"`
- WHEN a CI token is presented for token exchange
- THEN the IdP SHALL NOT reject the token for its type claim
- AND the exchange SHALL proceed to the token-exchange authorization gates

#### Scenario: PLAT-CITR-12.02 -- Adopted IdP Attribute Is Preserved

- GIVEN a gitops-provisioned `github-actions` IdP with `disableTypeClaimCheck = true`
- WHEN the control plane reconciles a `CIProvider` that adopts it
- THEN the control plane SHALL NOT strip or override `disableTypeClaimCheck`
- AND the attribute SHALL remain set after reconciliation

---

### Requirement: PLAT-CITR-13 -- CI Federation Must Be Enabled on Every Placement-Eligible Owning Cluster

A `CITrust` is realized only by the control-plane instance that owns its referenced
`Gateway` -- the instance whose `cluster_id` the `Gateway` is assigned to
(`control-plane.spec.md` CTRL-CORE-10, and the per-cluster CITrust reconcile and
resync CTRL-CORE-20). A `Gateway`'s placement is late-bound and its `cluster_id` is
immutable after creation (`data-model.spec.md`, "Requirement: Gateway Placement and
Late Binding"): a `Gateway` declared with a capability selector MAY be assigned to
ANY registered `ManagedCluster` whose capabilities match that selector, and once
assigned it stays there. Therefore the fleet SHALL be configured so that every
cluster that can win placement for a CITrust-backed `Gateway` has CI federation
enabled (PLAT-CITR-14): the set of clusters matching such a `Gateway`'s selector
SHALL be a subset of the CI-federation-enabled instances. Operators SHALL satisfy
this either by enabling CI federation on every placement-eligible cluster or by
constraining the `Gateway`'s placement to clusters that already have it. A
CITrust-backed `Gateway` assigned to a cluster whose control plane has CI federation
disabled SHALL hold its `CITrust` unrealized until that cluster is brought to parity;
enabling CI federation there SHALL let the next reconcile realize the unchanged
`CITrust`, with no edit to the `CITrust` itself.

The token-exchange audience for a CITrust-backed `Gateway` SHALL be that `Gateway`'s
Keycloak client id, which is the `Gateway`'s immutable API-server resource id
(`openshell-gateway-keycloak.spec.md`: `client_id` and `audience` are equal and
gateway-owned). A `Gateway` deleted and recreated under the same name receives a new
resource id, and therefore a new client id and audience; because a `CITrust`'s
`gateway_id` is immutable (`data-model.spec.md` PLAT-DATA-25), the stale `CITrust`
SHALL be recreated against the new `Gateway` rather than repointed.

#### Scenario: PLAT-CITR-13.01 -- Placement onto a non-CI cluster holds the trust unrealized

- GIVEN a CITrust-backed `Gateway` whose selector matches cluster A (CI federation enabled) and cluster B (CI federation disabled)
- WHEN the API server assigns the `Gateway` to cluster B
- THEN the `CITrust` SHALL NOT realize on cluster B (no IdP subject mapper, per-trust group, or gateway RBAC binding)
- AND enabling CI federation on cluster B (PLAT-CITR-14) SHALL let the next reconcile realize the unchanged `CITrust`

#### Scenario: PLAT-CITR-13.02 -- Recreated gateway requires a recreated trust

- GIVEN a CITrust-backed `Gateway` deleted and recreated under the same name, receiving a new resource id and therefore a new client id and audience
- WHEN the import reconciles the existing `CITrust` whose stored `gateway_id` still resolves to the old `Gateway`
- THEN the write SHALL be refused because `gateway_id` is immutable
- AND recreating the `CITrust` SHALL bind it to the new `Gateway`'s client id and audience

---

### Requirement: PLAT-CITR-14 -- Per-Instance CI Federation Configuration Contract

CI federation on a control-plane instance SHALL be enabled by configuration, not by
code (PLAT-CITR-08). Each instance that realizes `CITrust` and `CIProvider`
resources SHALL be configured with all of the following, so that bringing a new
instance to CI-federation parity requires configuration changes only:

- **Controller settings.** `HYPERSHELL_CI_TRUST_ENABLED` (optional boolean, default
  `false`) SHALL be `true`; when `false` the instance SHALL NOT launch the
  `CITrust` and `CIProvider` reconcilers and SHALL realize no CI artifacts.
  `HYPERSHELL_CI_TOKEN_EXCHANGE_MODE` (optional, default `fgap-v1`) SHALL select the
  authorization mode of PLAT-CITR-08 (`fgap-v1` on the current fleet).
- **Keycloak admin authority in the shared realm.** The instance's Keycloak admin
  service-account client SHALL hold authority sufficient to realize the artifacts of
  PLAT-CITR-02 and PLAT-CITR-11 (the IdP subject mapper and the token-exchange
  grants). An instance whose admin client is scoped per-instance rather than holding
  full realm admin -- a spoke, as distinct from a full-admin hub -- SHALL
  additionally hold the `realm-management` client roles `view-identity-providers`,
  `manage-identity-providers`, `view-authorization`, and `manage-authorization`;
  without them the reconcile fails at the IdP read or at the token-exchange
  authorization write. A full-realm-admin hub needs no additional grant.
- **Shared, platform-wide prerequisites (not per-instance).** The forge `CIProvider`
  (for example `github-actions`) SHALL be registered once with its `idp_alias`
  (PLAT-CITR-01), and the shared realm's token-exchange features SHALL be enabled (in
  `fgap-v1` mode: legacy `TOKEN_EXCHANGE` with `ADMIN_FINE_GRAINED_AUTHZ`). The
  federation client SHALL be confidential and SHALL authenticate only with the API
  server's client assertion (PLAT-CITR-19); it SHALL have no client secret. The realm SHALL meet the CI identity rules of
  PLAT-CITR-20. These are realm-level and apply to every instance using that realm. The
  platform federation configuration (hypershell-gitops, `keycloak-ci-federation`
  module) owns them.

The controller settings SHALL be declared in the instance's deployment configuration
and the spoke admin-client role grant in its Keycloak admin-client provisioning (the
terraform spoke-registration for spoke instances), so no code change is required to
enable or disable CI federation on an instance.

#### Scenario: PLAT-CITR-14.01 -- A disabled instance realizes nothing

- GIVEN a control-plane instance with `HYPERSHELL_CI_TRUST_ENABLED` unset or `false`
- WHEN a CITrust-backed `Gateway` it owns appears on its watch stream
- THEN it SHALL NOT launch the `CITrust` reconciler and the `CITrust` SHALL remain unrealized
- AND setting `HYPERSHELL_CI_TRUST_ENABLED=true` with `HYPERSHELL_CI_TOKEN_EXCHANGE_MODE=fgap-v1` SHALL enable realization with no code change

#### Scenario: PLAT-CITR-14.02 -- A spoke requires the extra realm-management roles

- GIVEN a spoke instance whose Keycloak admin client lacks `manage-identity-providers` and `manage-authorization`
- WHEN it reconciles a `CITrust` in `fgap-v1` mode
- THEN the realize SHALL fail at the IdP read or the token-exchange authorization write
- AND granting `view-identity-providers`, `manage-identity-providers`, `view-authorization`, and `manage-authorization` SHALL let the reconcile complete

---

### Requirement: PLAT-CITR-15 -- Derived Workspace Exists and Is Usable by a Matched CI Identity

A `CITrust`'s role binding (PLAT-CITR-02 artifact 3) grants the trust's `role`, but a
Keycloak role alone does not let a CI identity operate on the gateway: the OpenShell
gateway admits a non-admin principal to a workspace only when that workspace exists and the
principal has access to it (see `openshell-gateway.spec.md` OSG-CORE-18 workspace mode and
`agent-workspace-gateway-api.spec.md` AGT-WSP-03). CITrust realization SHALL therefore make
the derived forge-namespaced workspace (`gh-<owner>` / `gl-<namespace>`, PLAT-CITR-02) exist
on the referenced `Gateway` as a real OpenShell workspace, realized idempotently through the
same OpenShell admin provisioning path the control plane uses for AgentRuntime workspaces
(`agent-workspace-gateway-api.spec.md` AGT-WSP-01 admin session, AGT-WSP-03 "Ensure
workspace").

A CI identity whose token matches a `CITrust` (PLAT-CITR-04) SHALL be able to create and
operate sandboxes in that derived workspace with the trust's `role`, with NO manual,
per-identity workspace-membership step: realization SHALL NOT require a platform admin to run
an equivalent of `workspace member add` for each federated identity before that identity can
use the workspace. Because a federated CI identity's gateway subject is created lazily at
first federation -- it is not known when the `CITrust` is reconciled and cannot be enumerated
in desired state -- the matched identity SHALL gain workspace access by virtue of matching the
`CITrust` (its role claim and the trust's derived workspace), not by a pre-declared per-subject
membership record. This is the distinction from AgentRuntime memberships (AGT-WSP-03), which
converge a known, declared member set; a `CITrust` admits an open, lazily-realized set of
subjects that all match one predicate.

#### Scenario: PLAT-CITR-15.01 -- Derived workspace exists after realization

- GIVEN a Ready `CITrust` for `openshift-online/hypershell` on a gateway, granting `openshell-user`
- WHEN the control plane realizes the `CITrust`
- THEN the derived workspace `gh-openshift-online` SHALL exist on that gateway
- AND a repeat realization of the unchanged `CITrust` SHALL be an idempotent no-op

#### Scenario: PLAT-CITR-15.02 -- Matched CI identity operates without a manual membership step

- GIVEN a CI token matching the `CITrust` (correct `repository`, a protected ref, carrying the trust's role)
- WHEN that identity creates a sandbox in the derived workspace
- THEN the gateway SHALL admit it with the granted `role`
- AND no platform-admin per-identity workspace-membership step SHALL be required first

---

### Requirement: PLAT-CITR-16 -- Repeatable Keyless Federation Without Manual Identity-Provider Surgery

Keyless CI federation SHALL be repeatable without manual identity-provider surgery: a CI
identity that federates more than once, and additional identities or protected refs that match
a `CITrust`, SHALL each obtain the trust's role and workspace access with no manual deletion of
brokered identity-provider users and no manual re-binding. The per-forge identity provider
(owned by the platform federation, PLAT-CITR-01 and the gitops `ci-oidc-federation.spec.md`)
SHALL re-apply its claim-to-group mapping on every federated login rather than only at first
broker login, and SHALL link a returning federated identity to its existing brokered account
rather than failing the exchange when that account already exists. A matched identity SHALL
NOT lose the trust's role because an earlier non-matching login (for example from a
non-protected ref) created its brokered account without the group.

#### Scenario: PLAT-CITR-16.01 -- Re-federation keeps the role

- GIVEN a CI identity that previously federated under a `CITrust` and held its role
- WHEN the same identity federates again on a matching protected ref
- THEN its exchanged token SHALL again carry the trust's role
- AND no manual deletion of its brokered identity-provider user SHALL be required

#### Scenario: PLAT-CITR-16.02 -- A second matching protected ref federates cleanly

- GIVEN a `CITrust` matching a repository on protected refs
- WHEN a second distinct protected ref of that repository federates
- THEN the exchange SHALL succeed and carry the trust's role
- AND it SHALL NOT fail with an "already exists" brokering error

### Requirement: PLAT-CITR-17 -- CI Token Broker Endpoint

The API server SHALL serve `POST /api/hypershell/v1/ci/token`, the only exchange
point at which CI obtains a HyperShell identity. The request body SHALL be a JSON
object with these fields:

| Field | Type | Required | Rule |
| --- | --- | --- | --- |
| `provider` | string | Yes | The `name` of a `CIProvider` (PLAT-DATA-24), at most 256 bytes |
| `subject_token` | string | Yes | The CI run's native OIDC token (a JWT), at most 16 KiB |
| `audience` | string | Yes | `hypershell-api` for a management token, the ID of a `Gateway` for a token on that gateway, or `hypershell-sdlc-telemetry` for the SDLC telemetry ingest; at most 256 bytes |
| `service_account` | string | No | The `name` of an imported PlatformServiceAccount to act as (PLAT-PSA-25), at most 256 bytes |

The endpoint SHALL NOT require a HyperShell bearer token: the CI token in the body
is the caller's only credential (`security/rbac-enforcement.spec.md`, SEC-RBAC-11).
The API server SHALL first apply the availability rules of PLAT-CITR-19: while the
broker is disabled, it SHALL return `503 Service Unavailable` with the code
`ci_broker_unavailable` for every request, before it reads the body. It SHALL then
return `400 Bad Request` with the code `ci_token_request_invalid` for a body that is not
such an object, lacks a required field, has a field longer than its limit, or has
another field.

For a valid request the API server SHALL:

1. **Verify the CI token** against the named `CIProvider`: an asymmetric signature
   (RSA or ECDSA; never `none` or an HMAC algorithm) by a key from the provider's
   `jwks_url`, `iss` equal to the provider's `issuer`, `aud` containing the provider's
   `audience`, and `exp` and `nbf` valid with at most 60 seconds of clock skew.
2. **Find the trust.** Every match uses the claim matching rule of PLAT-DATA-25,
   which includes the immutable forge IDs that the platform recorded for the matcher.
   - When `service_account` is set, the trust is a federated credential of that
     account under PLAT-PSA-25. Only an imported, enabled account whose
     `IdentityReady` condition is `True` can match.
   - When `service_account` is not set, `audience` SHALL be a gateway ID, and the
     trust is a Ready `CITrust` (PLAT-CITR-06) whose `gateway_id` is that gateway,
     whose `ci_provider_id` is the named provider, and whose `subject` matches the CI
     token's claims. The result is the `CITrust` session: the derived workspace with
     the trust's `role`.
3. **Refuse when the token fails verification or nothing matches.** It SHALL return
   `403 Forbidden` with the code `ci_token_rejected` and SHALL NOT call Keycloak. The
   status, the code, and the body SHALL be the same for every cause: an unknown
   provider, a token that fails any check of step 1, no matching `CITrust` or
   federated credential, a matcher whose name keys match but whose recorded
   immutable IDs do not match or are not recorded, a `CITrust` that is not Ready, an
   unknown, disabled, or REST-created account, an account whose `IdentityReady`
   condition is not `True`, an unknown gateway, no role on the gateway, an `audience`
   that the trust does not allow, or the telemetry audience for an account outside the
   telemetry allowlist (PLAT-PSA-25).
   The response SHALL name no resource, so that it reveals no resource of another
   tenant and does not show whether a named account or gateway exists.
4. **Exchange on a match.** For a `CITrust`, it SHALL send the token-exchange grant
   of PLAT-CITR-08 to the Keycloak token endpoint as the federation client, with the
   client authentication of PLAT-CITR-19. The form SHALL carry `grant_type`
   `urn:ietf:params:oauth:grant-type:token-exchange`, `client_id` (the federation
   client ID), `subject_token` (the CI token), `subject_token_type`
   `urn:ietf:params:oauth:token-type:jwt`, `subject_issuer` (the `CIProvider`'s
   `status.idp_alias`), and `audience` (the gateway's Keycloak client ID, which is the
   gateway ID, PLAT-CITR-13). It SHALL NOT send a `scope` parameter: the gateway
   client's own scopes shape the token. For a PlatformServiceAccount, it SHALL obtain a
   federated token under PLAT-PSA-25.
   It SHALL return `200 OK` with `access_token`, `token_type` `Bearer`, `expires_in`,
   and `audience`, and no refresh token. The response SHALL include
   `Cache-Control: no-store` and `Pragma: no-cache`.
5. **Report a Keycloak failure** as `502 Bad Gateway` with the code
   `ci_exchange_failed`, with no token. A failed Kubernetes TokenRequest on the
   PlatformServiceAccount path (PLAT-PSA-25), a provider JWKS that the broker cannot
   fetch, and a failed read of the broker's own database SHALL get the same
   response; none of them SHALL be reported as `403 ci_token_rejected`.

The API server SHALL cache each `CIProvider`'s JWKS and SHALL fetch it again at most
once every 60 seconds per provider when a token names an unknown key ID. It SHALL
fetch the JWKS only over `https`, SHALL NOT follow a redirect, and SHALL bound each
fetch with its own timeout that does not end when the caller disconnects. It SHALL
refetch a key set older than 15 minutes, SHALL wait at least 5 seconds after a failed
fetch before it tries again, and SHALL keep using the last fetched key set for at most
one hour while fetches fail. It SHALL ignore an RSA key shorter than 2048 bits, and
SHALL refuse a token whose `alg` differs from the `alg` of the matching JWK when the
JWK sets one. The CI token
and the issued access token SHALL NOT enter the database, an event, a log, a metric
label, or a trace attribute.

#### Scenario: PLAT-CITR-17.01 -- Matching CITrust gets a workspace token

- GIVEN a Ready `CITrust` for `subject.repository = acme/app` on gateway `gw-1`, referencing the `CIProvider` `github-actions`
- WHEN a CI run of `acme/app` posts its token with `provider` `github-actions` and `audience` set to the ID of `gw-1`
- THEN the broker SHALL return `200 OK` with an access token that `gw-1` accepts with the trust's `role` in the derived workspace
- AND the response SHALL include `Cache-Control: no-store`

#### Scenario: PLAT-CITR-17.02 -- No matching trust

- GIVEN no `CITrust` and no federated credential matches the CI token of `other/repo`
- WHEN the run posts its valid token for any `audience`
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`
- AND it SHALL NOT call Keycloak
- AND Keycloak SHALL create no user for that token

#### Scenario: PLAT-CITR-17.03 -- Token with a bad signature

- GIVEN a CI token whose signature does not verify against the provider's JWKS
- WHEN it is posted to the broker
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`, with the same body as for a token that no trust matches
- AND it SHALL NOT call Keycloak

#### Scenario: PLAT-CITR-17.04 -- A CITrust gives no management token

- GIVEN a Ready `CITrust` that matches the CI token
- WHEN the run posts the token with `audience` `hypershell-api` and no `service_account`
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`

#### Scenario: PLAT-CITR-17.05 -- Unknown, REST-created, and non-matching accounts look the same

- GIVEN the imported account `ci-bot` does not trust the CI token, the account `fleet-bot` was created over REST, and no account named `ghost-bot` exists
- WHEN the run requests a token for `ci-bot`, for `fleet-bot`, and for `ghost-bot`
- THEN all three responses SHALL be `403 Forbidden` with the same code and the same body

#### Scenario: PLAT-CITR-17.06 -- A new repository with a reused name is refused

- GIVEN a Ready `CITrust` for `subject.repository = acme/app` whose recorded `repository_id` is `111` and `repository_owner_id` is `222`
- AND `acme/app` was deleted, and someone created a new repository with the same name
- WHEN a CI run of the new repository posts its token, whose `repository` claim is `acme/app` and whose `repository_id` claim is `999`
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`, with the same body as for a token that no trust matches
- AND it SHALL NOT call Keycloak

---

### Requirement: PLAT-CITR-18 -- Broker Decision Facts

Each broker request SHALL publish exactly one typed decision fact through an
application-owned probe port (the pattern of `standards/ui/domain-observability.spec.md`,
UIS-OBS-03), which the API server fans out to its structured log and metrics. This
includes a request that the broker refuses before it reads the body. The fact SHALL
carry:

| Field | Content |
| --- | --- |
| `outcome` | `allowed` (`200`), `denied` (`403`), `invalid` (`400`), `failed` (`502`), or `unavailable` (`503`) |
| `path` | `service_account` when the request names an account, `citrust` when a valid request names no account, and `none` when the broker refused the request before it read a valid body (`invalid`, and `unavailable` because the broker is disabled) |
| `provider` | The requested `CIProvider` name; absent when the body was not read or is not valid |
| `repository` | The CI token's `repository` claim (`github`, `forgejo`) or `project_path` claim (`gitlab`); absent when the token did not verify |
| `audience_kind` | `management`, `gateway`, or `telemetry`, and the gateway ID for `gateway`; absent when the body was not read or is not valid |
| `matched_kind` and `matched_id` | `CITrust` or `PlatformServiceAccount` and its ID, on `allowed` and `failed` only |
| `reason` | The internal category, on every outcome except `allowed` (see below) |

The `reason` SHALL be one of these values:

| `outcome` | `reason` |
| --- | --- |
| `denied` | `unknown_provider`, `malformed_token`, `signature`, `issuer`, `audience` (the CI token's `aud`), `expired`, `account_unknown`, `account_not_imported`, `account_disabled`, `identity_not_ready`, `trust_not_ready` (the only trusts that match are not Ready), `subject_ids_missing` (the name keys of a matcher match, and it has no recorded IDs), `immutable_id_mismatch` (the name keys of a matcher match, and its recorded IDs do not), `no_match` (the name keys of no matcher match), `audience_not_allowed` (the requested `audience` is not allowed on the path), `no_gateway_role`, `telemetry_not_allowed` |
| `invalid` | `request_invalid` |
| `failed` | `keycloak_error`, `service_account_token_error` (the Kubernetes TokenRequest of PLAT-PSA-25 failed), `jwks_unavailable` (the provider's JWKS could not be fetched and no usable key set is cached), `store_error` (the broker could not read the API server database) |
| `unavailable` | `broker_disabled` (every request, PLAT-CITR-19), `account_path_disabled` (a request that names an account while `HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE` is unset) |

When more than one `denied` reason applies, the fact SHALL carry the first one in the
order of the table. The fact SHALL NOT carry the CI token, the issued token, a
Kubernetes service-account token, or a client assertion. The internal `reason` SHALL NOT
be returned to the caller (PLAT-CITR-17).

The API server SHALL expose the counter `hypershell_ci_token_exchange_total` with the
labels `outcome`, `provider`, and `path`. `outcome` and `path` SHALL have the values
of the fact. `provider` SHALL be the requested name only when it names an existing
`CIProvider`, and empty otherwise, so that a caller cannot add label values. It SHALL NOT use the
repository, the gateway, the account, or the reason as a metric label.

#### Scenario: PLAT-CITR-18.01 -- Denied request is recorded without the token

- GIVEN a CI token from `other/repo` that no trust matches
- WHEN it is posted to the broker with a gateway ID as `audience` and no `service_account`
- THEN the API server log SHALL contain one decision with `outcome` `denied`, `path` `citrust`, `provider`, `repository` `other/repo`, and `reason` `no_match`
- AND `hypershell_ci_token_exchange_total{outcome="denied",path="citrust"}` SHALL increase by one
- AND no log line SHALL contain the CI token

#### Scenario: PLAT-CITR-18.02 -- Refused account request is on the service_account path

- GIVEN no account named `ghost-bot` exists
- WHEN a CI run posts a valid token with `service_account` `ghost-bot`
- THEN the decision SHALL have `outcome` `denied`, `path` `service_account`, and `reason` `account_unknown`
- AND `hypershell_ci_token_exchange_total{outcome="denied",path="service_account"}` SHALL increase by one

#### Scenario: PLAT-CITR-18.03 -- Disabled broker records an unavailable decision

- GIVEN a broker that is disabled (PLAT-CITR-19)
- WHEN any request is posted to it
- THEN the decision SHALL have `outcome` `unavailable`, `path` `none`, and `reason` `broker_disabled`
- AND `hypershell_ci_token_exchange_total{outcome="unavailable",path="none"}` SHALL increase by one

#### Scenario: PLAT-CITR-18.04 -- Unreachable JWKS is a failure, not a denial

- GIVEN a `CIProvider` whose `jwks_url` cannot be fetched and whose key set the broker has not cached
- WHEN a CI run posts a token that names that provider
- THEN the broker SHALL return `502 Bad Gateway` with `ci_exchange_failed`
- AND the decision SHALL have `outcome` `failed` and `reason` `jwks_unavailable`
- AND the API server log SHALL contain the fetch error without the CI token

---

### Requirement: PLAT-CITR-19 -- Broker Configuration

The API server SHALL read the broker settings from its deployment configuration:

| Setting | Required | Default | Meaning |
| --- | --- | --- | --- |
| `HYPERSHELL_CI_BROKER_CLIENT_ID` | No | `ci-federation` | The client ID of the confidential federation client |
| `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` | No | none | The path of the API server's projected Kubernetes service-account token whose audience is the realm issuer. The broker sends it as the client assertion of the federation client, and of no other client |
| `HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE` | No | none | The namespace on the hub cluster that holds the ServiceAccount of each imported PlatformServiceAccount (PLAT-PSA-25) |
| `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` | No | empty | A comma-separated list of repository URLs whose imported PlatformServiceAccounts may get a token for the `hypershell-sdlc-telemetry` audience (PLAT-PSA-25). When it is empty, no account gets that audience |

**Availability.** When `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` is unset, the broker
SHALL be disabled: every request SHALL return `503 Service Unavailable` with the code
`ci_broker_unavailable`, and the API server SHALL log once at start that the broker is
disabled. When it is set to a file that is missing or empty, the API server SHALL fail
to start and name the setting. While the broker is enabled and
`HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE` is unset, the PlatformServiceAccount path SHALL
be disabled: a valid request that sets `service_account` SHALL return
`503 Service Unavailable` with `ci_broker_unavailable` before the broker verifies the CI
token or reads the account, and the API server SHALL log once at start that the path is
disabled. When `HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE` is set to a value that is not a
Kubernetes namespace name (an RFC 1123 label), the API server SHALL fail to start and
name the setting. The transitional setting `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT` also
enables the broker (PLAT-CITT-02).

**Telemetry allowlist.** The API server SHALL read
`HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` at start. It SHALL ignore spaces around
each entry and empty entries, and SHALL normalize each entry as a `Repository` `url`
(`data-model.spec.md`, PLAT-DATA-10). When an entry is not an `https` URL with a host
and a path, the API server SHALL fail to start and name the setting. The broker SHALL
use this list as the only telemetry allowlist (PLAT-PSA-25); the list SHALL NOT be in
code. The hyp0 value is
`https://github.com/openshift-online/hypershell,https://github.com/openshift-online/hypershell-gitops`.

**Keycloak endpoint.** The API server SHALL derive the realm issuer and the Keycloak
token endpoint (`<issuer>/protocol/openid-connect/token`) from its configured JWT
issuer.

**Client authentication.** The broker SHALL authenticate to Keycloak only with client
assertions (`client_assertion_type=urn:ietf:params:oauth:client-assertion-type:jwt-bearer`)
that are Kubernetes service-account tokens whose audience is the realm issuer. The
realm's `kubernetes` identity provider validates them (`jwt.credential.issuer:
kubernetes`, the federated client authentication that the prober client already uses,
`outside-prober.spec.md`). Keycloak selects the client from the identity provider and
the assertion `sub` only, so each client SHALL trust a different Kubernetes
ServiceAccount:

| Client | Assertion | `jwt.credential.sub` | Configured by |
| --- | --- | --- | --- |
| The federation client (`HYPERSHELL_CI_BROKER_CLIENT_ID`) | The API server's projected token from `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` | The API server's ServiceAccount, `system:serviceaccount:<namespace>:<name>` | The platform federation configuration (PLAT-CITR-14) |
| The service-account client of an imported account (`hs-psa-<id>`) | A TokenRequest token of the account's own ServiceAccount (PLAT-PSA-25) | `system:serviceaccount:<HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE>:<the account's ServiceAccount name>` | The control plane (PLAT-PSA-25) |

No client in this design SHALL have a usable client secret, and no secret SHALL be
created or delivered for the broker. The broker SHALL re-read the token file for each
request to Keycloak on the federation client, because the kubelet rotates projected
tokens. The broker setting that the move to a confidential client needs is defined in
[`ci-trust-ext-api.transitional.spec.md`](./ci-trust-ext-api.transitional.spec.md)
(PLAT-CITT-02).

**Kubernetes access.** For the broker, the API server's ServiceAccount SHALL need only
`create` on `serviceaccounts/token` in `HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE`. The
broker SHALL make no other Kubernetes request. The deployment configuration grants this
permission with a Role in that namespace.

Every service-account token SHALL follow the handling rules of PLAT-PSA-03: it SHALL
NOT be returned by any API, and it SHALL NOT enter the database, an event, a log, a
metric label, or a trace attribute.

#### Scenario: PLAT-CITR-19.01 -- Broker without a client assertion

- GIVEN an API server with `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` unset, and `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT` unset
- WHEN a CI run posts a token to the broker
- THEN the broker SHALL return `503 Service Unavailable` with `ci_broker_unavailable`

#### Scenario: PLAT-CITR-19.02 -- Invalid telemetry allowlist entry

- GIVEN `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` is `openshift-online/hypershell`
- WHEN the API server starts
- THEN it SHALL fail to start and name `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES`

#### Scenario: PLAT-CITR-19.03 -- Account path without the account namespace

- GIVEN an enabled broker with `HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE` unset
- WHEN a CI run posts a valid request with `service_account` `fullsend-hosted`
- THEN the broker SHALL return `503 Service Unavailable` with `ci_broker_unavailable`
- AND it SHALL NOT call Keycloak or the Kubernetes API
- AND a valid request without `service_account` SHALL still follow PLAT-CITR-17

#### Scenario: PLAT-CITR-19.04 -- Each client trusts its own ServiceAccount

- GIVEN the federation client trusts `system:serviceaccount:hypershell:hypershell-api-server`
- AND the imported accounts `acct-a` and `acct-b` have clients that trust their own ServiceAccounts in the account namespace
- WHEN the broker obtains a `CITrust` token, and a federated token for each account
- THEN Keycloak SHALL authenticate the `CITrust` request as the federation client, and each account request as that account's own client
- AND no request SHALL fail because two enabled clients trust the same issuer and subject

---

### Requirement: PLAT-CITR-20 -- Deny-by-Default CI Identity

A CI token SHALL get a HyperShell identity only through a `CITrust` or a federated
credential of an imported PlatformServiceAccount that matches it:

1. **Untrusted CI gets nothing.** A CI token that matches no `CITrust` and no
   federated credential SHALL be refused by the broker (PLAT-CITR-17), and Keycloak
   SHALL create no user for it.
2. **No exchange around the broker.** Because the federation client is confidential, a
   token-exchange request at the Keycloak token endpoint from a caller that cannot
   authenticate as the federation client SHALL fail. No other client SHALL hold a
   token-exchange permission on a CI identity provider (PLAT-CITR-21).
3. **A CITrust session is gateway-scoped only.** An identity that Keycloak brokers on
   the `CITrust` path SHALL hold no platform-wide role, including no `gateway:creator`
   from the realm default role, and its access tokens SHALL carry only the requested
   gateway's audience, so the management API rejects them.
4. **CI creates gateways only as an account.** CI SHALL get `gateway:creator` only as
   the account user of an imported PlatformServiceAccount, through a federated token
   (PLAT-PSA-25; `security/rbac-enforcement.spec.md`, SEC-RBAC-39).
5. **Bounded Keycloak users.** Keycloak SHALL create users only for CI tokens that
   matched a `CITrust` (one per CI token subject, PLAT-CITR-16). A federated token
   creates no user.

The realm default role for human users is not changed by this requirement
(`security/rbac-enforcement.spec.md`, SEC-RBAC-13). Items 2 and 3 are realized by the
platform federation configuration (PLAT-CITR-14). The realm configuration that stays
in place while it moves to a confidential client is defined in
[`ci-trust-ext-api.transitional.spec.md`](./ci-trust-ext-api.transitional.spec.md)
(PLAT-CITT-01).

#### Scenario: PLAT-CITR-20.01 -- Any repository can no longer create gateways

- GIVEN a GitHub repository with no matching `CITrust` and no matching federated credential
- WHEN its workflow posts a valid GitHub Actions token to the broker for `audience` `hypershell-api`
- THEN the broker SHALL return `403 Forbidden`
- AND Keycloak SHALL create no user for that token

#### Scenario: PLAT-CITR-20.02 -- Direct Keycloak exchange without client authentication fails

- GIVEN a valid GitHub Actions token with the pinned audience
- WHEN a caller sends a token-exchange grant to the Keycloak token endpoint with `client_id=ci-federation` and no client assertion
- THEN Keycloak SHALL reject the request
- AND no access token SHALL be issued

#### Scenario: PLAT-CITR-20.03 -- A CITrust token cannot call the management API

- GIVEN a CI run that obtained a token for gateway `gw-1` through a matching `CITrust`
- WHEN it calls `POST /api/hypershell/v1/gateways` with that token
- THEN the management API SHALL reject the request
- AND no gateway SHALL be created

---

### Requirement: PLAT-CITR-21 -- Broker-Only Exchange Check

On each reconcile of a `CIProvider`, the control plane that realizes it SHALL read
which Keycloak clients the configured authorization mode (PLAT-CITR-08) lets exchange
a token from the provider's identity provider (`status.idp_alias`):

- in `fgap-v1` mode, every client that a policy attached to the identity provider's
  `token-exchange` permission names (PLAT-CITR-11, item 1);
- in `v2-attribute` mode, every client that the external-to-internal token-exchange
  configuration lets exchange from that identity provider.

The check SHALL pass only when that set is exactly the federation client
(the federation requester client of PLAT-CITR-11, `ci-federation` on the current fleet; the same client as `HYPERSHELL_CI_BROKER_CLIENT_ID` of PLAT-CITR-19) and the
federation client is confidential (`publicClient` is `false`). The check applies to
every other requester, confidential or public, including `hypershell-e2e`.

The control plane SHALL write the result to the `CIProvider` status as the condition
`BrokerOnlyExchange` in `status.conditions` (PLAT-DATA-24):

| Status | Reason | When |
| --- | --- | --- |
| `True` | `Restricted` | The check passes |
| `False` | `PublicRequester` | The federation client is public |
| `False` | `ExtraRequester` | Another client can exchange; the message names each such client ID |
| `False` | `MissingRequester` | The federation client cannot exchange |
| `Unknown` | `CheckFailed` | The control plane could not read the configuration; the message names the failed read |

The condition SHALL report only. It SHALL NOT change whether the `CIProvider` is
Ready, SHALL NOT stop the reconcile of a `CITrust`, and the control plane SHALL NOT
remove a permission of another client because of it. The control plane SHALL update
the condition only when its status, reason, or message changes.

#### Scenario: PLAT-CITR-21.01 -- Only the confidential federation client can exchange

- GIVEN the federation client `ci-federation` is confidential and is the only client named on the `github-actions` identity provider's `token-exchange` permission
- WHEN the control plane reconciles the `github-actions` `CIProvider`
- THEN its `BrokerOnlyExchange` condition SHALL be `True` with reason `Restricted`

#### Scenario: PLAT-CITR-21.02 -- Another client has an exchange permission

- GIVEN a policy that names the client `hypershell-e2e` is attached to the `github-actions` identity provider's `token-exchange` permission
- WHEN the control plane reconciles the `github-actions` `CIProvider`
- THEN its `BrokerOnlyExchange` condition SHALL be `False` with reason `ExtraRequester` and a message that names `hypershell-e2e`
- AND the `CIProvider` SHALL stay Ready, and the permission SHALL stay in place

#### Scenario: PLAT-CITR-21.03 -- The federation client is still public

- GIVEN the federation client `ci-federation` is public
- WHEN the control plane reconciles a `CIProvider`
- THEN its `BrokerOnlyExchange` condition SHALL be `False` with reason `PublicRequester`

---

### Requirement: PLAT-CITR-22 -- No Direct Keycloak CI Exchange in This Repository

**Transitional:** this requirement applies only after the staged move of
[`ci-trust-ext-api.transitional.spec.md`](./ci-trust-ext-api.transitional.spec.md)
(PLAT-CITT-03) reaches step 3.

Every workflow, composite action, and script in this repository that gets a
HyperShell or gateway token from a CI OIDC token SHALL get it from the CI token broker
(PLAT-CITR-17). This covers the hosted Fullsend workflow (`.github/workflows/fullsend.yml`,
SDLC-HOST-08), the CI federation test workflows (`.github/workflows/ci-federation-test.yml`
and `.github/workflows/ci-federation-e2e-sandbox.yml`), the hosted telemetry push
(`.hypershell/execute-sdlc/sdlc_metrics.py`, SDLC-AGT-18), and the `CITrust`
`status.workflow_hint` snippets (PLAT-CITR-06). None of them SHALL fall back to a
direct Keycloak exchange after any broker response.

A repository policy check that `make check` runs SHALL fail, and name each file, when a
file under `.github/`, `.hypershell/`, or `scripts/` both gets a CI OIDC token (for
example it reads `ACTIONS_ID_TOKEN_REQUEST_URL` or `ACTIONS_ID_TOKEN_REQUEST_TOKEN`,
calls `getIDToken`, or declares GitLab `id_tokens`) and sends the token-exchange grant
type `urn:ietf:params:oauth:grant-type:token-exchange`. A unit test of each forge's
`workflow_hint` SHALL fail when the snippet contains a Keycloak token endpoint or a
token-exchange grant instead of the broker URL. The broker implementation in the API
server is the only code that sends a CI OIDC token to Keycloak.

#### Scenario: PLAT-CITR-22.01 -- A workflow that exchanges directly fails the check

- GIVEN a workflow under `.github/workflows/` that mints a GitHub Actions OIDC token and posts it with the token-exchange grant type to a Keycloak token endpoint
- WHEN `make check` runs
- THEN the check SHALL fail and name that workflow

#### Scenario: PLAT-CITR-22.02 -- A token exchange without a CI token passes

- GIVEN a script under `scripts/` that sends a token-exchange grant for a Keycloak test user and reads no CI OIDC token
- WHEN `make check` runs
- THEN the check SHALL NOT report that script

---

### Requirement: PLAT-CITR-23 -- Broker Verification

The API server tests SHALL cover the broker with signed test tokens and a test JWKS,
and SHALL assert, for each case below, `403 Forbidden` with `ci_token_rejected`, the
same body as for the other cases, and no Keycloak call and no Kubernetes call:

- a token from the wrong repository;
- a token whose `environment` claim differs from the trust's `environment`;
- a token whose `job_workflow_ref` claim differs from the trust's `workflow_ref`;
- a token whose `ref_protected` claim is not `true` for a trust that sets `ref_protected: true`;
- a token whose `repository` claim matches, and whose `repository_id` claim differs from the recorded `repository_id`;
- a token whose `repository` claim matches, and whose `repository_owner_id` claim differs from the recorded `repository_owner_id`;
- a `service_account` that names an account created over REST;
- a `service_account` that names a disabled account;
- a `service_account` that names no account;
- an expired token;
- a token with the wrong audience; and
- a token signed by a key that is not in the provider's JWKS.

The tests SHALL run each subject case on both the `CITrust` path and the
PlatformServiceAccount path. They SHALL also cover:

- a successful exchange on both paths, with the exact Keycloak request form of
  PLAT-CITR-17 step 4 and PLAT-PSA-25;
- on the PlatformServiceAccount path, the exact TokenRequest of PLAT-PSA-25 (the
  namespace, the ServiceAccount name, the realm issuer as the only audience, and
  `expirationSeconds` `600`), the refusal of an account whose `IdentityReady` condition
  is not `True`, and the `502 ci_exchange_failed` response when the TokenRequest fails;
- on the `CITrust` path, the refusal of a trust that is not Ready, and of a provider
  without `status.idp_alias` (PLAT-CITR-06);
- a GitLab matcher whose `project_path` matches and whose `project_id` or
  `namespace_id` differs, and a matcher with no recorded IDs (PLAT-DATA-25);
- the telemetry audience for an account inside and outside the telemetry allowlist
  (PLAT-PSA-25);
- the `503 ci_broker_unavailable` responses of PLAT-CITR-19;
- the decision fact and each `path` value (PLAT-CITR-18); and
- the absence of the CI token, the issued token, and every service-account token from
  logs.

The control-plane tests SHALL cover each condition of PLAT-CITR-21 in both
authorization modes. A Keycloak integration test against a real Keycloak, whose
`kubernetes` identity provider trusts a test service-account issuer, SHALL show that two
imported accounts each authenticate as their own client with a token of their own
ServiceAccount, that the federation client authenticates with the API server's token at
the same time, and that the token of one account's ServiceAccount does not authenticate
as the other account's client. A fake Keycloak is not enough for this test, because
Keycloak's lookup of the client by issuer and subject is the behavior under test. The CI
e2e suite SHALL show, against a real Keycloak, that a token from a repository without a
matching trust gets `403` and creates no Keycloak user, and that a direct token-exchange
grant with `client_id=ci-federation` and no client assertion fails once the federation
client is confidential (PLAT-CITR-20).

#### Scenario: PLAT-CITR-23.01 -- Every denial looks the same

- GIVEN the broker test suite
- WHEN it runs each denial case of this requirement on both paths
- THEN every response SHALL be `403 Forbidden` with `ci_token_rejected` and the same body
- AND the fake Keycloak and the fake Kubernetes API SHALL have received no request

---

## Security analysis

- **Tenancy is the gate** (PLAT-CITR-03): a tenant can only enable CI on a
  gateway they manage (`gateway:owner` or `gateway:admin`, or `platform:admin`),
  and never escalate beyond their own rights. Naming another party's repository
  at most lets that repository act on the declarer's own gateway (self-harm),
  never a cross-tenant breach.
- **Subject predicate is the trust boundary** (PLAT-CITR-04): the
  `repository` / `repository_owner` claim match (plus any tighter claims) is the
  real gate. Audience pinning only blocks replay of tokens minted for other
  relying parties; it is necessary but not sufficient, because any repository on
  the forge can mint a token carrying the pinned audience.
- **Tenant isolation** is structural: the forge-namespaced workspace is derived
  from immutable owner/namespace claims and enforced by the gateway, not by
  policy a tenant can edit.
- **Least privilege and default-deny** (PLAT-CITR-20): a `CITrust` session holds no
  platform or gateway-creator role; a session with no matched workspace role is
  rejected. CI that no `CITrust` or federated credential trusts gets `403` from the
  broker, and Keycloak never sees its token.
- **One explicit authority**: who can federate is a HyperShell resource, never a
  Keycloak default: a `CITrust` that a gateway manager applied or a repository
  declared, or a federated credential that only a registered repository can declare,
  for its own CI only (PLAT-PSA-24, PLAT-PSA-27). A HyperShell user cannot make
  another repository's CI act as the user's account. The broker is the only path to
  Keycloak, and the control plane reports any other requester (PLAT-CITR-21).
- **No secret anywhere** (PLAT-CITR-08, PLAT-CITR-19, PLAT-PSA-25): the exchange
  requester and each imported account's client are confidential clients with no client
  secret. Keycloak authenticates them only with short-lived Kubernetes service-account
  tokens: the API server's own projected token for the federation client, and a
  TokenRequest token of the account's own ServiceAccount for an account client. The
  only credential CI presents is the per-run CI OIDC token, short-lived and
  audience-pinned.
- **Immutable forge identity** (PLAT-DATA-25): a GitHub matcher binds the repository
  and owner IDs, and a GitLab matcher binds the project and namespace IDs, that the
  platform resolved from the forge when it accepted the record. A repository or
  organization that is renamed or deleted, and whose name someone else then
  registers, does not match.
- **Blast radius** of a compromised tenant CI is one gateway workspace on the
  `CITrust` path, or the rights of the repository's own imported PlatformServiceAccount
  on the federated path. An owner or a `platform:admin` stops the latter at once by
  disabling the account (PLAT-PSA-12), and the import does not enable it again.
- **Quotas**: the derived workspace SHALL carry an OpenShell resource quota
  (concurrent sandboxes, CPU/mem, wall-clock) so an untrusted CI cannot exhaust
  the cluster. See the gitops `ci-oidc-federation.spec.md` provisioning section.

## CI side

The exact per-forge snippets (GitHub `id-token: write` + `getIDToken`; GitLab
`id_tokens:`), the token-exchange request shape, and the dispatch asymmetry
(GitHub webhook-native vs GitLab poll/cron, Fullsend ADR 0067) are specified in
the gitops `ci-oidc-federation.spec.md`. The CI job sends its token to the broker
(PLAT-CITR-17), never to the Keycloak token endpoint. A Ready `CITrust` emits the
forge-appropriate snippet in `status.workflow_hint`, so a tenant does not author
it by hand.
