# CI Trust Extension API - self-service keyless CI on a gateway

**Date:** 2026-11-04
**Status:** Draft
**Related:** [`data-model.spec.md`](./data-model.spec.md) (CIProvider / CITrust kinds, PLAT-DATA-24/25; Repository verification and the registered repository of a CITrust, PLAT-DATA-37 to PLAT-DATA-42), [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md) (CIProvider `ci-federation:admin` authorization SEC-RBAC-21, CITrust per-gateway tenancy SEC-RBAC-22, the exact-match authentication exemption of the broker SEC-RBAC-11), gitops `specs/ci-oidc-federation.spec.md` (platform Keycloak federation design), [`control-plane.spec.md`](./control-plane.spec.md) (reconciler, late-bound placement CTRL-CORE-10), [`openshell-gateway-keycloak.spec.md`](./openshell-gateway-keycloak.spec.md) (gateway Keycloak client id = immutable gateway resource id, used as the exchange audience), [`agent-workspace-gateway-api.spec.md`](./agent-workspace-gateway-api.spec.md) (AGT-WSP OpenShell admin workspace realization reused for the derived CI workspace), [`openshell-gateway.spec.md`](./openshell-gateway.spec.md) (OSG-CORE-18 workspace mode), `gateway-access-management.spec.md` (GTW-ACC Keycloak role bridge), [`platform-service-accounts.spec.md`](./platform-service-accounts.spec.md) (PLAT-PSA-23 to PLAT-PSA-27 imported PlatformServiceAccounts and their federated credentials; PLAT-PSA-29 account ServiceAccounts and the account namespace), [`../web-console/gateway-ci-trusts.spec.md`](../web-console/gateway-ci-trusts.spec.md) (WEB-CIT, the CI trusts tab of the gateway detail page), [`watch-delete-events.spec.md`](./watch-delete-events.spec.md) (CTRL-WDEL delete events that carry the record, used by the durable CITrust deletion PLAT-CITR-29), [`../standards/control-plane/reconciliation-contract.spec.md`](../standards/control-plane/reconciliation-contract.spec.md) (STD-RCON-07 durable deletion)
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
  registered `Repository` whose import is allowed can set a federated credential, and
  it can trust only that same repository.

A GitHub trust also names the events whose runs it accepts (`events`; by default
`push`, `schedule`, and `workflow_dispatch`), and it can require a GitHub Environment
(`environment`), which the repository can protect with required reviewers. A
`pull_request_target` run never gets a HyperShell identity (PLAT-CITR-17, PLAT-CITR-26).

Both kinds of trust are anchored to a `Repository` registration that the repository
itself verified (`data-model.spec.md`, PLAT-DATA-38). On an instance in the
verification mode `enforce` (PLAT-DATA-44), a `CITrust` requires a `Verified`
`Repository` for the repository that its subject names (PLAT-DATA-42), and the broker
matches the token's immutable forge identity against that `Repository`'s recorded
forge identity (PLAT-DATA-25, "Forge identity binding"). On an instance in the mode
`observe`, these rules block nothing, and the status of each trust shows what
`enforce` would block.

The API server is the only token-exchange broker for CI. It checks the CI token
against these resources, and calls Keycloak only when one matches (PLAT-CITR-17,
PLAT-CITR-20). It accepts each CI token once, and every token that it returns lives at
most 180 seconds, with no refresh token (PLAT-CITR-24). A CI job that runs longer
exchanges a new CI token before its HyperShell token expires.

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
operator Terraform per tenant. The self-service flow has three steps: a user registers
the repository as a `Repository` (`data-model.spec.md`, PLAT-DATA-10 and PLAT-DATA-37),
the repository verifies that registration with a challenge file on its default branch
(PLAT-DATA-38, PLAT-DATA-39), and a gateway owner or admin then creates the `CITrust`
(PLAT-DATA-42). In the verification mode `observe` (PLAT-DATA-44), the `CITrust` does
not wait for the verification. This is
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
`CITrust`. Deleting a `CITrust` SHALL revoke the access that these artifacts give,
as PLAT-CITR-28 specifies, through the durable deletion of PLAT-CITR-29.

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
sets) match a `CITrust` predicate for the requested gateway, and whose immutable
forge identity claims (`repository_id` and `repository_owner_id`, or `project_id` and
`namespace_id`) equal the recorded forge identity of the trust's `Repository`
(PLAT-DATA-25, "Forge identity binding"). A token that carries the right audience but
a non-matching `repository`, `repository_owner`, or forge identity SHALL be rejected. Claims that do not match any `CITrust` subject predicate SHALL yield no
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

A `CIProvider` SHALL be deletable only when no live `CITrust`, no `CITrust` whose
revocation is pending (PLAT-CITR-29), and no PlatformServiceAccount federated
credential (PLAT-PSA-24) references it (409 otherwise). The 409 message SHALL name
each deleted `CITrust` whose revocation is pending apart from each live `CITrust`, and
SHALL say that the delete waits for the control plane to finish that revocation. Source:
the code review on issue #1611 (https://github.com/openshift-online/hypershell/issues/1611#issuecomment-8148785618).
Deleting a `CITrust` SHALL
revoke the access it gave (PLAT-CITR-28), and the record SHALL stay a
revocation-pending tombstone until the control plane reports that revocation
complete (PLAT-CITR-29). Deleting the referenced `Gateway` SHALL cascade-delete its
`CITrust` records through the same deletion path, so their realized artifacts are
revoked in the same way.

#### Scenario: PLAT-CITR-05.01 -- CIProvider Delete Blocked While Referenced

- GIVEN a `CIProvider` with one `CITrust` referencing it
- WHEN a delete is requested on the `CIProvider`
- THEN the API server SHALL reject it with 409

#### Scenario: PLAT-CITR-05.02 -- Deleting a CITrust Revokes the Exchange

- GIVEN a `CITrust` whose subject can currently exchange its CI token for a gateway-scoped token
- WHEN the `CITrust` is deleted and the control plane completes its revocation (PLAT-CITR-28, PLAT-CITR-29)
- THEN the CI token broker SHALL refuse the next request for that subject with `403 Forbidden` (PLAT-CITR-17)
- AND a Keycloak exchange for that subject, where the realm still allows one, SHALL yield no role on the gateway
- AND a CI identity that federated under the trust before the delete SHALL hold no role on the gateway

#### Scenario: PLAT-CITR-05.03 -- CIProvider Delete Blocked While a Revocation Is Pending

- GIVEN a `CIProvider` whose only referencing `CITrust` was realized and then deleted, and whose revocation the control plane has not yet reported complete
- WHEN a delete is requested on the `CIProvider`
- THEN the API server SHALL reject it with 409, and the message SHALL say that the revocation of that `CITrust` is pending
- AND after the control plane reports the revocation complete, the same delete SHALL succeed

---

### Requirement: PLAT-CITR-06 -- Status and Workflow Hint

A Ready `CITrust` SHALL surface in status: `exchange_endpoint` (the URL of the
CI token broker, `/api/hypershell/v1/ci/token` on the public API URL, PLAT-CITR-17),
`workspace` (the derived forge-namespaced workspace), and `workflow_hint` (a runnable
CI snippet for the provider's forge that mints the OIDC token with the pinned audience
and sends it to the broker with the trust's gateway ID as `audience`). The
`workflow_hint` SHALL NOT contain any secret. For a trust of a `github` provider, the
`workflow_hint` SHALL also name the events that the trust accepts (its `events` list,
or the default list of PLAT-DATA-25 when `events` is not set). When the trust sets
`environment`, the `workflow_hint` SHALL state that the trust requires that environment
and SHALL show the job's `environment:` setting with that name, because the CI token
carries the `environment` claim only for a job that declares it (PLAT-CITR-26).
The `workflow_hint` SHALL NOT contain a Keycloak token endpoint or the token-exchange
grant type: the broker is the only exchange it shows (PLAT-CITR-22). During the move to
the broker, the hint also follows PLAT-CITT-01 of
[`ci-trust-ext-api.transitional.spec.md`](./ci-trust-ext-api.transitional.spec.md).

The control plane SHALL take the public API URL from its optional setting
`HYPERSHELL_PUBLIC_API_URL` (an `http` or `https` URL without a query or fragment; a
trailing `/` is dropped). When the setting is unset, `exchange_endpoint` and the hint
SHALL carry the broker path `/api/hypershell/v1/ci/token` without a host, so a
deployment without the setting still realizes its trusts. When the value is not such a
URL, the control plane SHALL fail to start and name the setting. (Gap fill: the control
plane had no public API URL; its `HYPERSHELL_API_SERVER_URL` is the in-cluster address.)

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

#### Scenario: PLAT-CITR-06.03 -- The hint sends the token to the broker and names the accepted events

- GIVEN a Ready `CITrust` of a `github` provider with `events: [issues, workflow_run]`
- WHEN the control plane writes its `workflow_hint`
- THEN the hint SHALL post the CI token to the trust's `status.exchange_endpoint` with the trust's gateway ID as `audience`
- AND it SHALL name `issues, workflow_run` as the events that the CI token broker accepts
- AND it SHALL NOT contain a Keycloak token endpoint or the token-exchange grant type

#### Scenario: PLAT-CITR-06.04 -- The broker URL comes from the public API URL setting

- GIVEN a control plane with `HYPERSHELL_PUBLIC_API_URL=https://api.example.com/`
- WHEN it realizes a `CITrust`
- THEN `status.exchange_endpoint` SHALL be `https://api.example.com/api/hypershell/v1/ci/token`
- AND a control plane whose setting is `api.example.com` SHALL fail to start and name `HYPERSHELL_PUBLIC_API_URL`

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
- Replace the whole `subject` of an existing imported `CITrust` on an import update:
  the stored `subject` becomes exactly the keys of the manifest's `spec.subject`. A key
  that the manifest omits, for example `events` or `environment`, is cleared, so the
  trust then uses the default of that key (PLAT-DATA-25).
- Be authorized as the control-plane import identity, satisfying the per-gateway tenancy
  of SEC-RBAC-22 through `Repository` ownership of the referenced gateway rather than a
  human role binding: the import writes a `CITrust` only onto a `Gateway` the SAME
  `Repository` owns, which is the "applies as the repository owner" path. This tenancy
  gate is specified canonically in
  [`../security/rbac-enforcement.spec.md`](../security/rbac-enforcement.spec.md)
  (SEC-RBAC-26).
- Look up the `Verified` `Repository` for the repository that the subject names, and
  record it as `registered_repository_id`, exactly as for a REST write
  ([`data-model.spec.md`](./data-model.spec.md), PLAT-DATA-42). In the verification
  mode `enforce` (PLAT-DATA-44), the API server refuses an import write without one
  with `FailedPrecondition` (`repository_not_registered`). In the mode `observe`, it
  accepts the write with an empty `registered_repository_id`.
  It also refuses every import create and update of a `Repository` whose
  `import_allowed` is `false` (PLAT-DATA-38, SEC-RBAC-09).
- Accept the manifest shape without a 400: the nested `spec.subject` keys of
  PLAT-DATA-25, including the list `events`, match the presenter; `metadata.description` SHALL be accepted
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
  authorization mode of PLAT-CITR-08 (`fgap-v1` on the current fleet). An instance with
  `HYPERSHELL_CI_TRUST_ENABLED` `false` also revokes nothing: setting it to `false`
  leaves the artifacts that the instance realized in place, and the deleted `CITrust`
  records that the instance realized and whose revocation cluster is that instance stay
  revocation-pending (PLAT-CITR-29) until the setting is `true` again. A `CITrust` that
  no instance realized has no status, so its delete records a finalized tombstone
  (PLAT-CITR-29) and does not block the delete of its `CIProvider`.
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
  server's client assertion (PLAT-CITR-19); it SHALL have no client secret. It SHALL
  have the attribute `access.token.lifespan` `180`, so that its tokens live at most 180
  seconds (PLAT-CITR-24). The realm SHALL meet the CI identity rules of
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
is the caller's only credential. The API server SHALL exempt only this method and
this exact path from authentication (`security/rbac-enforcement.spec.md`,
SEC-RBAC-11). The API server SHALL first apply the availability rules of
PLAT-CITR-19: while the broker is disabled, it SHALL return
`503 Service Unavailable` with the code `ci_broker_unavailable` for every request,
before it reads the body. It SHALL then return `400 Bad Request` with the code
`ci_token_request_invalid` for a body that is not such an object, lacks a required
field, has a field longer than its limit, or has another field. A valid request that
sets `service_account` while the PlatformServiceAccount path is not available
(PLAT-CITR-19, PLAT-CITR-25) SHALL then get `503 Service Unavailable` with
`ci_broker_unavailable`, before the broker verifies the CI token.

For a valid request the API server SHALL:

1. **Verify the CI token** against the named `CIProvider`: an asymmetric signature
   (RSA or ECDSA; never `none` or an HMAC algorithm) by a key from the provider's
   `jwks_url`, `iss` equal to the provider's `issuer`, `aud` containing the provider's
   `audience`, `exp` and `nbf` valid with at most 60 seconds of clock skew, and a
   `jti` claim that is a string of 1 to 256 bytes (PLAT-CITR-24).
2. **Refuse a `pull_request_target` run.** A token whose `event_name` claim is
   `pull_request_target` SHALL be refused as step 4 defines, whatever its other
   claims, before the broker looks for a trust. Such a job runs the base repository's
   workflow on code that a fork can supply, and its `ref` and `job_workflow_ref` look
   like trusted default-branch CI, so no subject key can tell it apart. No setting,
   `CITrust` field, federated credential, or import SHALL allow it.
3. **Find the trust.** Every match uses the claim matching rule, with its event rule,
   and the forge identity binding of PLAT-DATA-25.
   - When `service_account` is set, the trust is a federated credential of that
     account under PLAT-PSA-25. Only an imported, enabled account whose
     `IdentityReady` condition is `True` can match, and in the verification mode
     `enforce` only an account whose importing `Repository` is `Verified`.
   - When `service_account` is not set, `audience` SHALL be a gateway ID, and the
     trust is a Ready `CITrust` (PLAT-CITR-06) whose `gateway_id` is that gateway,
     whose `ci_provider_id` is the named provider, whose `repository_registration` is
     `verified` when the instance runs in the verification mode `enforce`
     (PLAT-DATA-42, PLAT-DATA-44), and whose `subject` matches the CI token's claims.
     The result is the `CITrust` session: the derived workspace with the trust's
     `role`.
4. **Refuse when the token fails verification or nothing matches.** It SHALL return
   `403 Forbidden` with the code `ci_token_rejected` and SHALL NOT call Keycloak or the
   Kubernetes API. The status, the code, and the body SHALL be the same for every
   cause: an unknown provider, a token that fails any check of step 1, a
   `pull_request_target` token (step 2), no matching `CITrust` or federated
   credential, a token whose `event_name` is absent or not in the event list of the
   trust that it otherwise matches (PLAT-DATA-25, "Event rule"), a token without the
   `environment` that the trust requires or with another one, a `CITrust` that is not
   Ready, in the verification mode `enforce` a
   `CITrust` or an account whose `Repository` is not `Verified` or is not registered
   (PLAT-DATA-38, PLAT-DATA-42, PLAT-DATA-44), a token whose forge identity is not the
   recorded one (PLAT-DATA-25), an unknown, disabled, or REST-created account, an
   account whose `IdentityReady` condition is not `True`, an unknown gateway, no role
   on the gateway, an `audience` that the trust does not allow, the telemetry audience
   for an account outside the telemetry allowlist (PLAT-PSA-25), or a CI token that the
   broker already accepted (PLAT-CITR-24). The response SHALL name no resource, so that
   it reveals no resource of another tenant and does not show whether a named account
   or gateway exists.
5. **Accept the token once.** On a match, before its first Keycloak or Kubernetes
   request, the broker SHALL record the CI token as accepted under PLAT-CITR-24. When
   the token is already recorded, the broker SHALL refuse it as step 4 defines.
6. **Exchange.** For a `CITrust`, it SHALL send the token-exchange grant of
   PLAT-CITR-08 to the Keycloak token endpoint as the federation client, with the
   client authentication of PLAT-CITR-19. The form SHALL carry `grant_type`
   `urn:ietf:params:oauth:grant-type:token-exchange`, `subject_token` (the CI token),
   `subject_token_type` `urn:ietf:params:oauth:token-type:jwt`, `subject_issuer` (the
   `CIProvider`'s `status.idp_alias`), and `audience` (the gateway's Keycloak client
   ID, which is the gateway ID, PLAT-CITR-13). It SHALL NOT send a `scope` parameter:
   the gateway client's own scopes shape the token. A request that carries the client
   assertion SHALL NOT carry `client_id`: Keycloak finds the client from the
   assertion's issuer and subject, and refuses a `client_id` that differs from the
   assertion `sub` with `invalid_client` (`outside-prober.spec.md` OBS-PRB-06; the
   PlatformServiceAccount path does the same, PLAT-PSA-25). Only a request with no
   client authentication, the public-client attempt of PLAT-CITT-02, SHALL carry
   `client_id` (the federation client ID). For a PlatformServiceAccount, it SHALL obtain a
   federated token under PLAT-PSA-25. When the token that Keycloak returns passes the
   lifetime check of PLAT-CITR-24, the broker SHALL return `200 OK` with
   `access_token`, `token_type` `Bearer`, `expires_in` (180 or less), and `audience`,
   and no refresh token and no ID token. The response SHALL include
   `Cache-Control: no-store` and `Pragma: no-cache`.
7. **Report a failure** as `502 Bad Gateway` with the code `ci_exchange_failed`, with
   no token: a Keycloak error, a failed Kubernetes TokenRequest on the
   PlatformServiceAccount path (PLAT-PSA-25), a token that PLAT-CITR-24 withholds, a
   provider JWKS that the broker cannot fetch, and a failed read or write of the
   broker's own database. None of them SHALL be reported as `403 ci_token_rejected`.
   A `502` after step 5 SHALL release the record of the CI token (PLAT-CITR-24).

The API server SHALL cache each `CIProvider`'s JWKS and SHALL fetch it again at most
once every 60 seconds per provider when a token names an unknown key ID. It SHALL
fetch the JWKS only over `https`, SHALL NOT follow a redirect, and SHALL bound each
fetch with its own timeout that does not end when the caller disconnects. It SHALL
refetch a key set older than 15 minutes, SHALL wait at least 5 seconds after a failed
fetch before it tries again, and SHALL keep using the last fetched key set for at most
one hour while fetches fail. It SHALL ignore an RSA key shorter than 2048 bits, and
SHALL refuse a token whose `alg` differs from the `alg` of the matching JWK when the
JWK sets one. The CI token and the issued access token SHALL NOT enter the database,
an event, a log, a metric label, or a trace attribute.

#### Scenario: PLAT-CITR-17.01 -- Matching CITrust gets a workspace token

- GIVEN a Ready `CITrust` for `subject.repository = acme/app` on gateway `gw-1`, referencing the `CIProvider` `github-actions`, whose registered `Repository` is `Verified` with the forge identity of `acme/app`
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

#### Scenario: PLAT-CITR-17.06 -- A pull_request_target run is refused

- GIVEN a Ready `CITrust` on `gw-1` and the imported account `fullsend-hosted`, whose subjects both match `repository` `acme/app`, `ref` `refs/heads/main`, and `job_workflow_ref` `acme/app/.github/workflows/ci.yml@refs/heads/main`
- WHEN a `pull_request_target` job of `acme/app` posts a token with those claims and `event_name` `pull_request_target`, once with `audience` set to the ID of `gw-1` and once with `service_account` `fullsend-hosted`
- THEN both responses SHALL be `403 Forbidden` with `ci_token_rejected`, with the same body as for a token that no trust matches
- AND the broker SHALL NOT call Keycloak or the Kubernetes API, and SHALL record no single-use entry for the token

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
| `path` | `service_account` when a valid request names an account, `citrust` when a valid request names no account, and `none` when the broker refused the request before it read a valid body (`invalid`, and `unavailable` because the broker is disabled) |
| `provider` | The requested `CIProvider` name; absent when the body was not read or is not valid |
| `repository` | The CI token's `repository` claim (`github`, `forgejo`) or `project_path` claim (`gitlab`); absent when the token did not verify |
| `event_name` | The CI token's `event_name` claim, at most its first 64 bytes; absent when the token did not verify or has no such string claim |
| `audience_kind` | `management`, `gateway`, or `telemetry`, and the gateway ID for `gateway`; absent when the body was not read or is not valid |
| `matched_kind` and `matched_id` | `CITrust` or `PlatformServiceAccount` and its ID, on `allowed` and `failed` only |
| `reason` | The internal category, on every outcome except `allowed` (see below) |

The `reason` SHALL be one of these values:

| `outcome` | `reason` |
| --- | --- |
| `denied` | `unknown_provider`, `malformed_token`, `signature`, `issuer`, `audience` (the CI token's `aud`), `expired`, `jti_missing` (no `jti` claim, or one that is not a string of 1 to 256 bytes), `event_not_allowed` (the `event_name` claim is `pull_request_target`), `account_unknown`, `account_not_imported`, `account_disabled`, `identity_not_ready`, `repository_not_verified` (in the verification mode `enforce`, the subject of a trust matches, and its `Repository` is not `Verified` or not registered), `trust_not_ready` (the only trusts that match are not Ready), `forge_identity_mismatch` (the subject of a trust matches, and the token's forge identity is not the recorded one, or the token lacks a forge identity claim), `event_not_listed` (the subject of a trust matches in every key, and the token's `event_name` is absent or not in that trust's event list, PLAT-DATA-25 "Event rule"), `no_match` (the subject of no trust matches), `audience_not_allowed` (the requested `audience` is not allowed on the path), `no_gateway_role`, `telemetry_not_allowed`, `token_replayed` (the CI token was already accepted, PLAT-CITR-24) |
| `invalid` | `request_invalid` |
| `failed` | `keycloak_error`, `service_account_token_error` (the Kubernetes TokenRequest of PLAT-PSA-25 failed), `token_lifetime_exceeded` (the broker withheld the Keycloak token, PLAT-CITR-24), `jwks_unavailable` (the provider's JWKS could not be fetched and no usable key set is cached), `store_error` (the broker could not read or write the API server database) |
| `unavailable` | `broker_disabled` (every request, PLAT-CITR-19), `account_path_disabled` (a request that names an account while `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is unset, PLAT-CITR-19), `account_rights_drift` (a request that names an account while the namespace self-check does not pass, PLAT-CITR-25) |

When more than one `denied` reason applies, the fact SHALL carry the first one in the
order of the table, with one exception: on the `citrust` path, an `audience` that is
not a gateway ID SHALL be refused with `audience_not_allowed` before the broker reads
any `CITrust` (PLAT-CITR-17 step 3), so that a caller cannot make the broker read
every trust of a provider. The fact SHALL NOT carry the CI token, its `jti`, the issued token,
a Kubernetes service-account token, or a client assertion. It MAY carry `event_name`,
which is not a credential. The internal `reason` SHALL NOT be returned to the caller
(PLAT-CITR-17).

The API server SHALL expose the counter `hypershell_ci_token_exchange_total` with the
labels `outcome`, `provider`, and `path`. `outcome` and `path` SHALL have the values
of the fact. `provider` SHALL be the requested name only when it names an existing
`CIProvider`, and empty otherwise, so that a caller cannot add label values. It SHALL
NOT use the repository, the gateway, the account, the `jti`, the `event_name`, or the
reason as a metric label.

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

#### Scenario: PLAT-CITR-18.05 -- An unlisted event is recorded with its event name

- GIVEN a Ready `CITrust` of a `github` provider for `acme/app` on gateway `gw-1` with no `events`
- WHEN a CI run of `acme/app` with `event_name` `issues` posts its token with `audience` set to the ID of `gw-1`
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`
- AND the decision SHALL have `outcome` `denied`, `path` `citrust`, `event_name` `issues`, and `reason` `event_not_listed`
- AND no metric label SHALL contain `issues`

---

### Requirement: PLAT-CITR-19 -- Broker Configuration

The API server SHALL read the broker settings from its deployment configuration:

| Setting | Required | Default | Meaning |
| --- | --- | --- | --- |
| `HYPERSHELL_CI_BROKER_CLIENT_ID` | No | `ci-federation` | The client ID of the confidential federation client |
| `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` | No | none | The path of the API server's projected Kubernetes service-account token whose audience is the realm issuer. The broker sends it as the client assertion of the federation client, and of no other client |
| `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` | No | none | The namespace on the hub cluster that holds the account ServiceAccount of each imported PlatformServiceAccount. On a hub deployment it SHALL have the same value as the control-plane setting of the same name (`platform-service-accounts.spec.md`, PLAT-PSA-29). Exception: the Kind development deployment sets it only on the API server, so that the broker integration test (PLAT-CITR-23.02) can run; the Kind control plane keeps its setting unset and converges no account, and the test creates and removes its own account ServiceAccounts (`deploy/kind/ci-broker.yaml`) |
| `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` | No | empty | A comma-separated list of repository URLs whose imported PlatformServiceAccounts may get a token for the `hypershell-sdlc-telemetry` audience (PLAT-PSA-25). When it is empty, no account gets that audience |

**Availability.** No broker setting is required. When
`HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` is unset, the broker SHALL be disabled:
every request SHALL return `503 Service Unavailable` with the code
`ci_broker_unavailable`, the broker SHALL make no Keycloak, Kubernetes, or JWKS
request, and the API server SHALL log once at start that the broker is disabled. The
transitional setting `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT` also enables the broker
(PLAT-CITT-02). While the broker is enabled and
`HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is unset, the PlatformServiceAccount
path SHALL be disabled: a valid request that sets `service_account` SHALL return
`503 Service Unavailable` with `ci_broker_unavailable` before the broker verifies the
CI token or reads the account, the broker SHALL run no namespace self-check
(PLAT-CITR-25), and the API server SHALL log once at start that the path is disabled.
The `CITrust` path does not depend on the namespace setting. Only a set value that is
not valid SHALL stop the API server: it SHALL fail to start and name the setting when
`HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` names a file that is missing or empty, or
when `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is not a Kubernetes namespace name
(an RFC 1123 label). With none of these settings, the API server SHALL start and serve
every other API as before.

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
issuer. When the broker is enabled and that issuer is not an `https` URL with a host,
the API server SHALL fail to start and name the broker setting that enabled it. The
broker SHALL NOT follow a redirect from the token endpoint: a redirect answer is a
Keycloak failure (PLAT-CITR-17 step 7), because a client that follows it would send the
CI token and the client assertion again, possibly to another host.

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
| The service-account client of an imported account (`hs-psa-<id>`) | A TokenRequest token of the account's own ServiceAccount (PLAT-PSA-25) | `system:serviceaccount:<HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE>:hs-psa-<lowercase account ID>` | The control plane (PLAT-PSA-29) |

No client in this design SHALL have a usable client secret, and no secret SHALL be
created or delivered for the broker. The broker SHALL re-read the token file for each
request to Keycloak on the federation client, because the kubelet rotates projected
tokens. The broker setting that the move to a confidential client needs is defined in
[`ci-trust-ext-api.transitional.spec.md`](./ci-trust-ext-api.transitional.spec.md)
(PLAT-CITT-02).

**Kubernetes access.** For the broker, the API server's ServiceAccount SHALL need only
`create` on `serviceaccounts/token` in `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE`,
and `create` on `selfsubjectrulesreviews` (`authorization.k8s.io`) for the self-check
of PLAT-CITR-25. The default `system:basic-user` ClusterRole of Kubernetes gives the
second right to every authenticated identity, so the deployment configuration grants
only the first, with the Role of the API server in that namespace (PLAT-PSA-29,
"Deployment configuration"). The broker SHALL make no other Kubernetes request.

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

- GIVEN an enabled broker with `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` unset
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

#### Scenario: PLAT-CITR-19.05 -- API server with none of the broker settings

- GIVEN an API server with none of the settings of this requirement and none of PLAT-CITT-02
- WHEN it starts, and a CI run posts a request to the broker
- THEN the API server SHALL start and log one line that says that the broker is disabled
- AND the broker SHALL return `503 Service Unavailable` with `ci_broker_unavailable`
- AND the API server SHALL make no Keycloak request and no Kubernetes request for the broker, including no `SelfSubjectRulesReview`
- AND the existing API server tests SHALL pass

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

When more than one `False` case holds, the reason SHALL be the first of
`PublicRequester`, `ExtraRequester`, and `MissingRequester` that holds. The message SHALL
describe every case that holds and SHALL name each extra client ID. For example, while
the federation client is public and `hypershell-e2e` can also exchange, the reason is
`PublicRequester` and the message names `hypershell-e2e`. When the federation client
does not exist in the realm, the reason SHALL be `MissingRequester`. When
`status.idp_alias` is empty, the condition SHALL be `Unknown` with reason `CheckFailed`
and a message that says the identity provider alias is not resolved. A failed read
SHALL give `Unknown` and SHALL NOT give `False` (STD-RCON-08).

The condition SHALL report only. It SHALL NOT change whether the `CIProvider` is
Ready, SHALL NOT stop the reconcile of a `CITrust`, and the control plane SHALL NOT
remove a permission of another client because of it. The control plane SHALL update
the condition only when its status, reason, or message changes.

**Fact and gauge.** After each check, the control plane SHALL publish the result as a
typed broker fact through its domain probe port: a structured log record (event
`ci.broker_only_exchange`) with the `CIProvider` name, the status, the reason, and the
extra client IDs, and the gauge `hypershell_ci_broker_only_exchange{provider}`, with
`1` when the condition is `True` and `0` when it is `False` or `Unknown`. `provider` is
the `CIProvider` name. The control plane SHALL remove the gauge series of a deleted
`CIProvider`. A delete watch event carries only the provider ID, so the control plane
SHALL remember the name of each provider it has reported and remove the series by ID.
When a resync list does not return a reported provider and a read of that provider
answers `NotFound`, the control plane SHALL remove its series too; any other read
error keeps the series until a later resync. When a provider's name changes, the series
of the old name SHALL be removed. A dashboard or an alert can thus show a provider whose direct exchange is
open. The move to the broker is complete only when every instance with CI federation
reports `True` for every `CIProvider` (PLAT-CITT check 2).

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

#### Scenario: PLAT-CITR-21.04 -- Public federation client and another requester

- GIVEN the federation client `ci-federation` is public
- AND a policy that names `hypershell-e2e` is attached to the `github-actions` identity provider's `token-exchange` permission
- WHEN the control plane reconciles the `github-actions` `CIProvider`
- THEN its `BrokerOnlyExchange` condition SHALL be `False` with reason `PublicRequester`
- AND the message SHALL name `hypershell-e2e`

#### Scenario: PLAT-CITR-21.05 -- The configuration cannot be read

- GIVEN the Keycloak admin API returns an error when the control plane reads the `token-exchange` permission of the `github-actions` identity provider
- WHEN the control plane reconciles the `github-actions` `CIProvider`
- THEN its `BrokerOnlyExchange` condition SHALL be `Unknown` with reason `CheckFailed` and a message that names the failed read
- AND the control plane SHALL change no permission and SHALL NOT change whether the `CIProvider` is Ready

#### Scenario: PLAT-CITR-21.06 -- The gauge shows an open direct exchange

- GIVEN the `CIProvider` `github-actions`, whose `BrokerOnlyExchange` condition is `True`
- WHEN a policy that names `hypershell-e2e` is attached to its identity provider's `token-exchange` permission, and the control plane reconciles it
- THEN `hypershell_ci_broker_only_exchange{provider="github-actions"}` SHALL change from `1` to `0`
- AND the control plane log SHALL contain one `ci.broker_only_exchange` record that names `hypershell-e2e`

#### Scenario: PLAT-CITR-21.07 -- A deleted CIProvider's series is removed

- GIVEN the control plane has reported `hypershell_ci_broker_only_exchange{provider="github-actions"}` for the `CIProvider` with ID `prov-1`
- WHEN `prov-1` is deleted, and the delete watch event carries only the ID
- THEN the series `hypershell_ci_broker_only_exchange{provider="github-actions"}` SHALL be removed
- AND when the watch missed the delete, the next complete resync whose read of `prov-1` answers `NotFound` SHALL remove the series, and a resync whose read fails another way SHALL keep it
- AND when `prov-1` is renamed to `github-actions-2` instead, the series of `github-actions` SHALL be removed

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
type. The check SHALL match the grant type in its literal form
`urn:ietf:params:oauth:grant-type:token-exchange` and in its URL-encoded form
`urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Atoken-exchange`, with the percent-encoded
hex digits in either case. A unit test of each forge's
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

#### Scenario: PLAT-CITR-22.03 -- A URL-encoded grant type fails the check

- GIVEN a script under `.hypershell/` that reads `ACTIONS_ID_TOKEN_REQUEST_URL` and posts a form whose `grant_type` is `urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Atoken-exchange`
- WHEN `make check` runs
- THEN the check SHALL fail and name that script

#### Scenario: PLAT-CITR-22.04 -- A workflow hint with a direct exchange fails its unit test

- GIVEN a `workflow_hint` renderer that writes a Keycloak token endpoint or the token-exchange grant type into the snippet of any forge
- WHEN the control-plane unit tests run
- THEN the `workflow_hint` test of that forge SHALL fail

---

### Requirement: PLAT-CITR-23 -- Broker Verification

The API server tests SHALL cover the broker with signed test tokens and a test JWKS,
and SHALL assert, for each case below, `403 Forbidden` with `ci_token_rejected`, the
same body as for the other cases, and no Keycloak call and no Kubernetes call:

- a token from the wrong repository;
- a token whose `environment` claim differs from the trust's `environment`, and a
  token with no `environment` claim for a trust that sets `environment`;
- a token whose `event_name` claim is not in the trust's `events` list;
- for a trust with no `events`, a token for each of the events `issues`,
  `issue_comment`, `pull_request`, and `workflow_run`;
- a token with no `event_name` claim, for a trust with `events` and for a trust
  without it;
- a token whose `job_workflow_ref` claim differs from the trust's `workflow_ref`;
- a token whose `ref_protected` claim is not `true` for a trust that sets `ref_protected: true`;
- a `service_account` that names an account created over REST;
- a `service_account` that names a disabled account;
- a `service_account` that names no account;
- an expired token;
- a token with the wrong audience;
- a token signed by a key that is not in the provider's JWKS;
- a token whose `repository` claim matches, and whose `repository_id` claim differs
  from the `forge_repository_id` of the trust's `Repository`;
- a token whose `repository` claim matches, and whose `repository_owner_id` claim
  differs from the `forge_owner_id` of the trust's `Repository`;
- a token that lacks the `repository_id` or the `repository_owner_id` claim
  (PLAT-DATA-25, "Forge identity binding");
- a token whose `event_name` claim is `pull_request_target`, while every other claim
  matches the trust (PLAT-CITR-17, step 2);
- a token with no `jti` claim (PLAT-CITR-24);
- a token that the broker already accepted (PLAT-CITR-24); and
- in the verification mode `enforce`, a trust or an account whose `Repository` is
  `Pending`, `Unverified`, or deleted, and a `CITrust` with no
  `registered_repository_id` (PLAT-DATA-42, PLAT-DATA-44). The tests SHALL also show
  that the same trust and account are accepted in the mode `observe`.

The tests SHALL run each subject case on both the `CITrust` path and the
PlatformServiceAccount path. They SHALL also cover:

- on both paths, a matrix over the default event list: for a trust with no `events`,
  a token for each of `push`, `schedule`, and `workflow_dispatch` succeeds; a trust
  whose `events` lists `issues` accepts an `issues` token and refuses a `push` token;
  and a trust that requires `environment` `prod` accepts a token whose `environment`
  claim is `prod`;
- the `event_name` field and the `event_not_listed` reason of the decision fact
  (PLAT-CITR-18);
- a successful exchange on both paths, with the exact Keycloak request form of
  PLAT-CITR-17 step 6 and PLAT-PSA-25;
- on the PlatformServiceAccount path, the exact TokenRequest of PLAT-PSA-25 (the
  namespace, the ServiceAccount name, the realm issuer as the only audience, and
  `expirationSeconds` `600`), the refusal of an account whose `IdentityReady` condition
  is not `True`, and the `502 ci_exchange_failed` response when the TokenRequest fails;
- on the `CITrust` path, the refusal of a trust that is not Ready, and of a provider
  without `status.idp_alias` (PLAT-CITR-06);
- a GitLab matcher whose `project_path` matches and whose `project_id` or
  `namespace_id` differs from the recorded forge identity (PLAT-DATA-25);
- the telemetry audience for an account inside and outside the telemetry allowlist
  (PLAT-PSA-25);
- each case of PLAT-CITR-24: a replayed token, concurrent replays of which exactly one
  succeeds, a token with no `jti`, the same token accepted once after a Keycloak `502`,
  the purge of expired records, a Keycloak token that lives longer than 180 seconds,
  and a returned `expires_in` of 180 or less;
- the namespace self-check of PLAT-CITR-25;
- the authentication exemption of `security/rbac-enforcement.spec.md` SEC-RBAC-11 for
  the exact method and path, and normal authentication for each other path and method
  of SEC-RBAC-11.01;
- the `503 ci_broker_unavailable` responses of PLAT-CITR-19, and an API server that
  starts with none of the broker settings (PLAT-CITR-19.05);
- the decision fact and each `path` value (PLAT-CITR-18); and
- the absence of the CI token, the issued token, and every service-account token from
  logs.

The control-plane tests SHALL cover each condition of PLAT-CITR-21 in both
authorization modes, and the broker-only exchange fact and gauge.

**Keycloak integration test.** A Kind-backed integration test SHALL run the broker
end to end against the Kind Keycloak and the Kind API server, like the
PlatformServiceAccount identity test of `platform-service-accounts.spec.md`
PLAT-PSA-29.03 (`scripts/kind/psa-identity-it.sh`). `scripts/kind/ci-broker-it.sh`
(`make kind-ci-broker-it`) prepares it and runs it. The Kind API server SHALL run with
the PlatformServiceAccount path on: the account namespace of PLAT-CITR-19, the Role of
PLAT-CITR-25 in it, and a projected token file. The realm's `kubernetes` identity
provider SHALL trust the Kind service-account issuer, and the CI token SHALL come from
a test CI issuer whose JWKS the test publishes with a key that it holds. The test SHALL
show:

- two imported accounts whose federated credentials use the same `CIProvider`, and so
  the same identity provider alias, each get a broker token whose `azp` is their own
  client ID and whose `sub` is their own service-account user, with no multiple-match
  failure;
- a CI token whose `repository` claim matches a federated credential, and whose
  `repository_id` or `repository_owner_id` differs from the recorded forge identity,
  gets `403 ci_token_rejected`;
- a replayed CI token gets `403 ci_token_rejected`; and
- every `expires_in` that the broker returns is 180 or less.

A fake Keycloak is not enough for this test, because Keycloak's lookup of the client
by issuer and subject is the behavior under test. The test SHALL fail, not skip, when
`HYPERSHELL_REQUIRE_CI_BROKER_IT` is `1`, and the script sets it. The test changes the
platform's Keycloak realm, so `make kind-realm-it` SHALL run the script, and `make e2e`
SHALL NOT. The Kind job of the E2E workflow runs `make kind-realm-it` before the Go and
console suites start (`e2e-testing.spec.md` E2E-CORE-25.20), and a failure of the test
SHALL fail that job. PLAT-PSA-29.03 shows that the token
of one account's ServiceAccount does not authenticate as another account's client.

The CI e2e suite SHALL show, against a real Keycloak, that a token from a repository
without a matching trust gets `403` and creates no Keycloak user, and that a direct
token-exchange grant with `client_id=ci-federation` and no client assertion fails once
the federation client is confidential (PLAT-CITR-20).

#### Scenario: PLAT-CITR-23.01 -- Every denial looks the same

- GIVEN the broker test suite
- WHEN it runs each denial case of this requirement on both paths
- THEN every response SHALL be `403 Forbidden` with `ci_token_rejected` and the same body
- AND the fake Keycloak and the fake Kubernetes API SHALL have received no request

#### Scenario: PLAT-CITR-23.02 -- Two accounts under one identity provider alias

- GIVEN the Kind Keycloak and the Kind API server, with the imported accounts `acct-a` and `acct-b`, both with federated credentials for one `CIProvider`
- WHEN the broker exchanges a CI token for `acct-a` and another CI token for `acct-b`
- THEN each returned token SHALL have the `azp` of its own account's client and the `sub` of its own account's service-account user
- AND each `expires_in` SHALL be 180 or less
- AND Keycloak SHALL report no multiple-match failure
- AND a CI token that matches the credential of `acct-a` but has another `repository_id` or `repository_owner_id` SHALL get `403 ci_token_rejected`
- AND a CI token that the broker already accepted SHALL get `403 ci_token_rejected`

---

### Requirement: PLAT-CITR-24 -- Single-Use CI Tokens and a 180-Second Token Lifetime

A CI token SHALL get at most one HyperShell token, and every token that the broker
returns SHALL live at most 180 seconds, with no refresh token.

**Single use.** The broker SHALL record each CI token that it accepts in PostgreSQL,
in one row with the `CIProvider` ID, the `jti` claim, the token's `exp`, and the time
of the record, under a unique constraint on the pair (`ci_provider_id`, `jti`):

- **When.** The broker SHALL insert the row after every check of PLAT-CITR-17 steps 1
  to 4 has passed, and before its first Keycloak or Kubernetes request for the
  broker request (PLAT-CITR-17, step 5). The insert SHALL be one atomic statement that
  fails when the pair exists, so that across all API server replicas at most one
  request for one CI token passes this step.
- **Replay.** When the pair exists, the broker SHALL refuse the request with
  `403 Forbidden` and `ci_token_rejected`, with the same body as every other refusal,
  and SHALL make no Keycloak or Kubernetes request. A token with no `jti` never reaches
  this step: PLAT-CITR-17 step 1 refuses it.
- **Release.** When the broker answers `502 ci_exchange_failed` after the insert
  (PLAT-CITR-17, step 7), it SHALL delete the row before it answers, so that the
  caller can retry with the same CI token. When the delete fails, the broker SHALL log
  the failure, with no token, and the row stays until the purge. A `200` response
  keeps the row. When the insert itself fails for a reason other than an existing
  pair, the broker SHALL answer `502 ci_exchange_failed` with the reason `store_error`
  and SHALL make no Keycloak or Kubernetes request.
- **Purge.** A row SHALL stay until the token's `exp` plus 60 seconds, the clock skew
  of PLAT-CITR-17 step 1. At least once every 10 minutes, the API server SHALL delete
  the rows after that time. Any replica MAY run the delete. The delete SHALL compare
  `exp` with the database clock, not with the clock of the replica that runs it, so
  that clock skew between replicas cannot delete a row early. A token presented after
  that time fails step 1 as expired, so the purge cannot make a replay succeed.
- **Contents.** The row SHALL hold no token. The `jti` SHALL NOT enter a log line, a
  fact, a metric label, or a trace attribute.

**Token lifetime.** Before it returns a token from Keycloak, the broker SHALL read
Keycloak's `expires_in` and the `iat` and `exp` claims of the access token. The broker
gets the token from Keycloak over TLS, so it does not need to verify the token's
signature for this check. When `exp - iat` is more than 180 seconds, `expires_in` is
more than 180, or the access token is not a JWT with numeric `iat` and `exp` claims,
the broker SHALL NOT return the token. It SHALL answer `502 Bad Gateway` with
`ci_exchange_failed` and the reason `token_lifetime_exceeded` (PLAT-CITR-18), and SHALL
release the single-use row. Otherwise the broker SHALL return Keycloak's `expires_in`.
It SHALL drop a refresh token or an ID token that Keycloak returns. The cap applies on
both paths: the `CITrust` token, and the management, gateway, and telemetry tokens of
an imported account (PLAT-PSA-25). The check has no tolerance: a token with `exp - iat`
of 181 seconds is refused. Keycloak SHALL issue tokens within this lifetime: the
federation client has the attribute `access.token.lifespan` `180` (the platform
federation configuration, PLAT-CITR-14), and the service-account client of each
imported account has the configured `access.token.lifespan` of PLAT-PSA-29, `175` by
default and never more than `180`. Keycloak can compute the `iat` and `exp` claims of
one token across a second boundary, so that `exp - iat` is one second more than the
lifespan; the default of PLAT-PSA-29 leaves room for that second. Client Credentials
tokens of REST-created PlatformServiceAccounts keep their own limits (PLAT-PSA-01).

**Callers.** A CI job SHALL mint a new CI token for each exchange attempt
(`hosted-sdlc-dispatch.spec.md`, SDLC-HOST-08). A job that needs HyperShell for more
than 180 seconds SHALL exchange a new CI token before its HyperShell token expires.
The user guide `docs/how-to/ci-federation-from-github-actions.md` SHALL describe the
exchange at the broker (PLAT-CITR-17) and, for CI authors:

- that a broker token lives at most 180 seconds and has no refresh token;
- that each CI token can be exchanged once;
- that a job SHALL repeat the exchange with a new CI token before expiry, about 120
  seconds after the last exchange, or after a `401` from HyperShell or a gateway;
- how to retry a `502` or `503` answer: mint a new CI token for each attempt, wait
  between attempts, and never retry a `403`; and
- a working shell example for GitHub Actions that mints the CI token, posts it to the
  broker, and repeats the exchange in a long job, in the pattern of the hosted Fullsend
  workflow's broker exchange (SDLC-HOST-08).

#### Scenario: PLAT-CITR-24.01 -- A replayed token is refused

- GIVEN a CI token that the broker accepted, and for which it returned a `CITrust` token
- WHEN the same CI token is posted again to the broker, on either path
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`, with the same body as for a token that no trust matches
- AND it SHALL NOT call Keycloak or the Kubernetes API
- AND the decision SHALL have the reason `token_replayed`

#### Scenario: PLAT-CITR-24.02 -- Concurrent replays

- GIVEN two API server replicas and one matching CI token
- WHEN ten requests with that token reach the two replicas at the same time
- THEN exactly one request SHALL get `200 OK`
- AND the other nine SHALL get `403 Forbidden` with `ci_token_rejected`
- AND Keycloak SHALL receive one exchange request

#### Scenario: PLAT-CITR-24.03 -- A token with no jti is refused

- GIVEN a validly signed CI token that matches a Ready `CITrust` and has no `jti` claim
- WHEN it is posted to the broker
- THEN the broker SHALL return `403 Forbidden` with `ci_token_rejected`, with no Keycloak call
- AND the decision SHALL have the reason `jti_missing`

#### Scenario: PLAT-CITR-24.04 -- The same token succeeds once after a Keycloak failure

- GIVEN a matching CI token, and a Keycloak that answers the first exchange with a server error
- WHEN the CI token is posted three times, one after another
- THEN the first response SHALL be `502 Bad Gateway` with `ci_exchange_failed`, and the broker SHALL delete the single-use row
- AND the second response SHALL be `200 OK`
- AND the third response SHALL be `403 Forbidden` with `ci_token_rejected`

#### Scenario: PLAT-CITR-24.05 -- Expired records are purged

- GIVEN a single-use row whose token `exp` was 2 minutes ago, and a row whose token `exp` is in 1 minute
- WHEN the purge runs
- THEN the first row SHALL be deleted
- AND the second row SHALL stay

#### Scenario: PLAT-CITR-24.06 -- A long-lived Keycloak token is withheld

- GIVEN a federation client that Keycloak lets issue access tokens with `exp - iat` of 300 seconds
- WHEN a CI run whose token matches a Ready `CITrust` posts it to the broker
- THEN the broker SHALL return `502 Bad Gateway` with `ci_exchange_failed` and no token
- AND the decision SHALL have `outcome` `failed` and `reason` `token_lifetime_exceeded`
- AND the single-use row SHALL be deleted

#### Scenario: PLAT-CITR-24.07 -- A returned token lives 180 seconds or less

- GIVEN a Keycloak that returns an access token with `exp - iat` of 180, `expires_in` `180`, and a refresh token
- WHEN the broker returns it to a matching CI run
- THEN the response SHALL have `expires_in` `180`
- AND the response SHALL have no refresh token and no ID token

#### Scenario: PLAT-CITR-24.08 -- A token one second over the cap is withheld

- GIVEN a Keycloak that returns an access token with `exp - iat` of 181 and `expires_in` `180`
- WHEN the broker gets it for a matching CI run, on either path
- THEN the broker SHALL return `502 Bad Gateway` with `ci_exchange_failed` and no token
- AND the decision SHALL have `outcome` `failed` and `reason` `token_lifetime_exceeded`
- AND the single-use row SHALL be deleted

---

### Requirement: PLAT-CITR-25 -- Broker Namespace Self-Check

Whoever can create tokens for the account ServiceAccounts can act as any imported
account (PLAT-PSA-29). The API server SHALL therefore check its own rights in the
account namespace, and SHALL refuse to mint account tokens when they differ from the
rights it needs.

**When.** The API server SHALL run the self-check only when the broker is enabled and
`HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is set (PLAT-CITR-19). It SHALL run it
at start and then at least once an hour.

**Check.** The API server SHALL send a `SelfSubjectRulesReview` for the namespace and
evaluate the rules that it returns. A wildcard verb, API group, or resource covers
each right that it names. The result SHALL be a **match** when both hold:

- **Required right.** A rule with no `resourceNames` allows `create` on
  `serviceaccounts/token` (core API group).
- **No forbidden right.** No rule, with or without `resourceNames`, allows any of:
  `create` on `pods`, `secrets`, `roles`, or `rolebindings`
  (`rbac.authorization.k8s.io`); `get` or `list` on `secrets`; or `update` or `patch`
  on `serviceaccounts`.

Any other result is **drift**, and a `Forbidden` answer to the review is drift. Other
rights, for example the cluster-wide read rights of the API server, are not drift. When
the review reports that its rule list is incomplete, the API server SHALL evaluate the
rules it returned and SHALL say so in the fact. The control plane's
`SubjectAccessReview`s of the API server identity (PLAT-PSA-29, "Namespace
self-check") stay the authoritative check of the API server's rights; this check is
the API server's own guard.

**Result.**

- Until the first check completes, and while the last completed check is drift, the
  PlatformServiceAccount path SHALL be unavailable: a valid request that sets
  `service_account` SHALL get `503 Service Unavailable` with `ci_broker_unavailable`
  and the reason `account_rights_drift` (PLAT-CITR-18), before the broker verifies the
  CI token. The `CITrust` path SHALL NOT depend on the self-check.
- Another failed review, for example a timeout, SHALL keep the last result and SHALL
  be retried with backoff, at most once a minute.
- The first match after drift SHALL make the path available again, with no restart.
- For each check, the API server SHALL publish a typed fact through its probe port: a
  structured log record (event `ci_broker.namespace_rights`) with the result
  (`match`, `drift`, or `unknown` for a failed review), each missing or forbidden
  right, and whether the review was incomplete; and the gauge
  `hypershell_ci_broker_namespace_rights_drift`, with `1` for drift and `0` for a
  match. The fact SHALL contain no token.
- The gauge SHALL be `1` from the start of the self-check until a check reports a
  match, because the PlatformServiceAccount path is unavailable until then. When the
  API server cannot build its Kubernetes client, so that no review can be sent, it
  SHALL publish the fact with the result `unknown`, and the gauge SHALL stay `1`.

#### Scenario: PLAT-CITR-25.01 -- The needed right alone passes

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is `hypershell-psa`, and the API server's Role there grants only `create` on `serviceaccounts/token`
- WHEN the API server starts
- THEN the self-check SHALL report `match`, and `hypershell_ci_broker_namespace_rights_drift` SHALL be `0`
- AND a matching request with `service_account` `fullsend-hosted` SHALL get a federated token

#### Scenario: PLAT-CITR-25.02 -- A wider right fails closed and recovers

- GIVEN a passing self-check in `hypershell-psa`
- WHEN someone adds `get` on `secrets` to the API server's Role there, and the next check runs
- THEN each valid request that sets `service_account` SHALL get `503 Service Unavailable` with `ci_broker_unavailable`, and the fact SHALL name `get secrets`
- AND a request on the `CITrust` path SHALL still follow PLAT-CITR-17
- AND after the right is removed, the next check SHALL report `match`, and account requests SHALL succeed again with no restart

#### Scenario: PLAT-CITR-25.03 -- A missing right fails closed and recovers

- GIVEN a passing self-check in `hypershell-psa`
- WHEN the API server's Role there is deleted, and the next check runs
- THEN each valid request that sets `service_account` SHALL get `503 Service Unavailable` with `ci_broker_unavailable`, and the fact SHALL name `create serviceaccounts/token`
- AND after the Role is restored, the next check SHALL report `match`, and account requests SHALL succeed again with no restart


#### Scenario: PLAT-CITR-25.04 -- The gauge is 1 until a check matches

- GIVEN `HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE` is `hypershell-psa`
- WHEN the API server starts, and either it cannot build its Kubernetes client or every review fails
- THEN `hypershell_ci_broker_namespace_rights_drift` SHALL be `1`, and a valid request that sets `service_account` SHALL get `503 Service Unavailable` with `ci_broker_unavailable`
- AND when the Kubernetes client cannot be built, the self-check fact SHALL have the result `unknown`
---

### Requirement: PLAT-CITR-26 -- GitHub Event Allowlist and Required Environment

A `CITrust` or a federated credential of a `github` provider SHALL control which GitHub
runs get a HyperShell identity with two optional subject keys (PLAT-DATA-25):

- `events`: the GitHub events whose runs the trust accepts. When the key is not set,
  the trust accepts `push`, `schedule`, and `workflow_dispatch` (PLAT-DATA-25, "Event
  rule"). `pull_request_target` can never be listed (PLAT-CITR-17, step 2).
- `environment`: the GitHub Environment that the job must run in. The broker SHALL
  require the token's `environment` claim to equal it. A repository that gives the
  Environment required reviewers and a deployment-branch policy makes the trust a human
  approval gate: GitHub starts the job, and so issues a token with that `environment`
  claim, only after a reviewer approves it. HyperShell cannot read the Environment's
  protection rules. It trusts the signed claim.

**Where the keys are set and shown.** Both keys SHALL be settable and readable on every
path that writes or reads a subject:

- REST and gRPC for a `CITrust` (PLAT-DATA-25), and the `.hypershell` import of a
  `CITrust` (PLAT-CITR-10);
- the `.hypershell` import of a federated credential, `spec.federated_credentials[].subject`,
  stored as `subject_events` and `subject_environment` (`platform-service-accounts.spec.md`,
  PLAT-PSA-24, PLAT-PSA-28). REST, `hsctl`, and the web console show them read-only;
- `hsctl` as below;
- the web console: the CI trusts tab of the gateway detail page sets both keys when it
  creates a `CITrust`, and shows them on each trust of the gateway
  (`../web-console/gateway-ci-trusts.spec.md`, WEB-CIT-03, WEB-CIT-08, WEB-CIT-09). The
  federated credentials section of an imported account shows them read-only
  (`../web-console/platform-service-accounts.spec.md`, WEB-PSA-25).

Each surface that shows a subject with `environment` SHALL say that the trust or the
credential requires that environment and name it: the web console in the Subject column
(WEB-CIT-03, WEB-PSA-25), `hsctl` on standard error (below), and the `workflow_hint` of a
`CITrust` (PLAT-CITR-06).

**`hsctl`.**

- `hsctl create ciTrust` SHALL accept `--events`, a comma-separated list of event names
  that it MAY also take more than once, and SHALL send the names as `subject.events`.
  It SHALL send no `events` key when the flag is not given. The help text SHALL name the
  default list and say that `pull_request_target` cannot be listed. The existing
  `--environment` flag SHALL send `subject.environment`.
- `hsctl apply` SHALL send the `spec.subject.events` and `spec.subject.environment` of a
  `CITrust` manifest unchanged.
- `hsctl get ciTrust` SHALL print every field of the API representation, including
  `subject.events` and `subject.environment` (`hsctl-extension-commands.spec.md`,
  CLI-EXT-03).
- After `hsctl create ciTrust`, `hsctl apply`, or `hsctl get ciTrust` prints a trust
  whose subject sets `environment`, `hsctl` SHALL write one line to standard error that
  says the trust requires that environment and names it. After `hsctl get
  platformServiceAccount` prints an imported account, it SHALL write one such line for
  each federated credential that sets `environment`, and the line SHALL name the
  credential. Standard output SHALL stay the API object, and the line SHALL NOT change
  the exit status.
- When the API server refuses a write with a `reason` that starts with
  `event_not_allowed:` or `field_not_supported_by_provider:` (PLAT-DATA-25), `hsctl`
  SHALL exit with a non-zero status and print the API reason.

**Ring safety.** The subject validation of PLAT-DATA-25 applies on every instance. On
an API server with none of the broker settings (PLAT-CITR-19), nothing else changes:
the broker answers `503`, and the direct exchange of a stored trust works as before
wherever it still exists (`ci-trust-ext-api.transitional.spec.md`). The CI trust options
of a gateway report `broker_available` `false` (PLAT-CITR-27), and the web console then
lists the stored trusts and offers no create action (WEB-CIT-07).

**User guide.** `docs/how-to/ci-federation-from-github-actions.md` SHALL have a section
on a required GitHub Environment. It SHALL show how to:

- create the Environment in the repository settings, with required reviewers and a
  deployment-branch policy that allows only the protected branches that may use the
  trust;
- declare `environment: <name>` on the job that requests the token;
- set `environment` on the `CITrust` (`hsctl create ciTrust --environment`, or the
  manifest) or on the federated credential in `.hypershell`;
- set `events` when the workflow runs on events other than the default list, with an
  example for `issues` and `workflow_run`.

It SHALL say that a job without that environment, a job in another environment, and a
run of an event that the trust does not list all get the same
`403 ci_token_rejected`; that `pull_request_target` never gets a token; and that
HyperShell trusts the `environment` claim and cannot check the Environment's
protection rules, so the repository must keep them in place.

#### Scenario: PLAT-CITR-26.01 -- A job without the required environment is refused

- GIVEN a Ready `CITrust` on `gw-1` and the imported account `fullsend-hosted`, whose subjects both set `repository` `acme/app` and `environment` `fullsend`
- WHEN a job of `acme/app` that declares no environment posts its token, once with `audience` set to the ID of `gw-1` and once with `service_account` `fullsend-hosted`
- THEN both responses SHALL be `403 Forbidden` with `ci_token_rejected`, with the same body as for a token that no trust matches
- AND a job that runs in the environment `staging` SHALL get the same responses
- AND the broker SHALL NOT call Keycloak or the Kubernetes API for any of these requests

#### Scenario: PLAT-CITR-26.02 -- An approved job in the required environment gets a token

- GIVEN the same trust and account, and the GitHub Environment `fullsend` of `acme/app` with a required reviewer
- AND the federated credential of `fullsend-hosted` sets `events` `[issues, workflow_run, push, schedule, workflow_dispatch]`
- WHEN a reviewer approves an `issues` job that declares `environment: fullsend`, and the job posts its token with `service_account` `fullsend-hosted`
- THEN the broker SHALL return `200 OK` with a token for `fullsend-hosted`
- AND the same job posting its token with `audience` set to the ID of `gw-1` SHALL get `403 Forbidden`, because the `CITrust` does not list `issues`

#### Scenario: PLAT-CITR-26.03 -- hsctl sets and shows the keys

- GIVEN user-a manages gateway `gw-1`, and the `github` `CIProvider` `github-actions`
- WHEN user-a runs `hsctl create ciTrust --repository acme/app --events issues,push --environment prod` with the provider and gateway IDs
- THEN the request body SHALL carry `subject.events` `[issues, push]` and `subject.environment` `prod`
- AND `hsctl get ciTrust` of the new trust SHALL print `subject.events` and `subject.environment`, and SHALL write to standard error a line that says the trust requires the environment `prod`
- AND `hsctl create ciTrust --repository acme/app --events pull_request_target` SHALL exit with a non-zero status and print the `event_not_allowed` reason

#### Scenario: PLAT-CITR-26.04 -- Validation without the broker

- GIVEN an API server with none of the broker settings
- WHEN a caller creates a `CITrust` whose `subject.events` lists `pull_request_target`, and another whose `subject.events` is `[issues]`
- THEN the first write SHALL get `400 Bad Request` with the `event_not_allowed` reason, and the second SHALL succeed
- AND every request to the broker SHALL still get `503 Service Unavailable` with `ci_broker_unavailable`

#### Scenario: PLAT-CITR-26.05 -- The workflow hint names the environment and the events

- GIVEN a `github` `CITrust` whose subject sets `environment` `prod` and no `events`
- WHEN the control plane writes its status
- THEN `status.workflow_hint` SHALL say that the trust requires the environment `prod` and SHALL show the job's `environment: prod` setting
- AND it SHALL name `push`, `schedule`, and `workflow_dispatch` as the accepted events

---

### Requirement: PLAT-CITR-27 -- CI Trust Options of a Gateway

The API server SHALL serve `GET /api/hypershell/ext/ci_trusts/options?gateway_id=<id>`,
the facts that a client needs to show and create the `CITrust` records of one gateway
without the `ci-federation:admin` role. The web console's CI trusts tab uses it
(`../web-console/gateway-ci-trusts.spec.md`). The response SHALL be:

| Field | Value |
| --- | --- |
| `gateway_id` | The requested gateway |
| `can_manage` | `true` when the caller passes the write check of SEC-RBAC-22 for this gateway (`gateway:owner`, `gateway:admin`, or `platform:admin`), otherwise `false` |
| `allowed_roles` | The roles that a `CITrust` that the caller creates on this gateway may grant (PLAT-CITR-03), in the order `openshell-user`, `openshell-admin`. Empty when `can_manage` is `false` |
| `broker_available` | `false` when the CI token broker answers `503 ci_broker_unavailable` for a `CITrust` request because a broker setting is absent (PLAT-CITR-19), otherwise `true` |
| `providers` | Every non-deleted `CIProvider`, ordered by `name` ascending, at most 100, each with only `id`, `name`, `forge`, and `ready`. `ready` is `true` when the provider's `status.idp_alias` is set (PLAT-CITR-01, PLAT-CITR-06) |
| `providers_total` | The number of non-deleted `CIProvider` records |

**Authorization.** The API server SHALL answer only a caller who may read the gateway's
`CITrust` records (SEC-RBAC-22, "Reads": `gateway:owner`, `gateway:admin`,
`gateway:viewer`, or `platform:admin`). It SHALL answer every other caller, and a
gateway that does not exist, with the same `404 Not Found` (SEC-RBAC-10). A request
without `gateway_id` SHALL get `400 Bad Request`.

**Provider fields.** Each provider SHALL carry only the four fields above. The response
SHALL NOT contain a provider's `issuer`, `jwks_url`, `audience`, `idp_alias`, or
`conditions`. This response is not a read of the `ci_providers` kind, which stays
limited to `ci-federation:admin` and `platform:admin` (SEC-RBAC-21).

The endpoint is REST only. It has no gRPC method and no `hsctl` command, in the same way
as the owner directory search that serves the web console owner picker
(`platform-service-accounts.spec.md`, PLAT-PSA-21). It SHALL make no Keycloak call and no
Kubernetes call, and it SHALL work on every instance, also on an instance where CI
federation is not configured; it then reports `broker_available` `false`.

#### Scenario: PLAT-CITR-27.01 -- A viewer reads the options

- GIVEN user-v holds `gateway:viewer` on gw-1, and the `CIProvider` records `github-actions` (forge `github`, `status.idp_alias` set) and `gitlab-cee` (forge `gitlab`, no `status.idp_alias`)
- WHEN user-v requests the CI trust options of gw-1
- THEN the response SHALL be `200 OK` with `can_manage` `false` and an empty `allowed_roles`
- AND `providers` SHALL list `github-actions` with `ready` `true` and then `gitlab-cee` with `ready` `false`, each with only `id`, `name`, `forge`, and `ready`
- AND the same user's `GET /api/hypershell/ext/ci_providers` SHALL still get `403 Forbidden` (SEC-RBAC-21)

#### Scenario: PLAT-CITR-27.02 -- An owner can manage and a stranger gets 404

- GIVEN user-o holds `gateway:owner` on gw-1, and user-x has no binding on gw-1
- WHEN each requests the CI trust options of gw-1
- THEN user-o SHALL get `can_manage` `true` and `allowed_roles` `[openshell-user, openshell-admin]`
- AND user-x SHALL get `404 Not Found`, the same response as for a gateway ID that does not exist

#### Scenario: PLAT-CITR-27.03 -- No broker settings

- GIVEN an API server with none of the broker settings, and user-o holds `gateway:owner` on gw-1
- WHEN user-o requests the CI trust options of gw-1
- THEN the response SHALL be `200 OK` with `broker_available` `false`
- AND the API server SHALL make no Keycloak call and no Kubernetes call for the request

---

### Requirement: PLAT-CITR-28 -- Effective Revocation of a Deleted CITrust

When a `CITrust` is deleted, the system SHALL revoke the gateway access that the trust
gave to every CI identity, including an identity that federated under the trust before
the delete. The revocation SHALL leave the access of every other live `CITrust`
unchanged.

The API server SHALL stop matching the trust at the moment of the delete: the CI token
broker (PLAT-CITR-17) SHALL NOT match a deleted `CITrust`, so it refuses with
`403 Forbidden`, and without a Keycloak call, a request that only the deleted trust
admitted.

The control plane that owns the revocation (PLAT-CITR-29) SHALL then bring each
artifact of the trust to its revoked state:

| Artifact | Scope | Revoked state |
| --- | --- | --- |
| The subject mapper `citrust-<id>` on the `CIProvider` IdP (PLAT-CITR-02, item 1) | Trust | Absent |
| The per-trust group (PLAT-CITR-02, items 1 and 3), with its members and its gateway client-role mapping | Trust | Absent. Removing the group removes the role from every identity that federated under the trust, also from an identity that federated before the delete |
| Membership in the derived workspace on the gateway (PLAT-CITR-15), when workspace provisioning is enabled | Trust | Each member that the per-trust group holds is removed from the derived workspace, unless the per-trust group of another live `CITrust` on the same gateway, with the same derived workspace, also holds that member. The workspace stays |
| The gateway exchange authorization (PLAT-CITR-02, item 2): in fgap-v1 mode the attachment of the federation requester's client policy to the gateway client's token-exchange permission (PLAT-CITR-11, grant 2); in v2-attribute mode the `standard.token.exchange.enabled` attribute on the gateway client | Gateway | Absent when no other live `CITrust` references the same gateway, otherwise unchanged. Other policies attached to the same permission stay unchanged |
| The IdP token-exchange grant (PLAT-CITR-11, grant 1) | `CIProvider` | Unchanged. It belongs to the `CIProvider`, and alone it allows no exchange onto any gateway (PLAT-CITR-11.03) |

The control plane SHALL remove the subject mapper first, so that no new identity enters
the group, and SHALL read the group's members and remove their workspace membership
before it removes the group, so that a retry after a partial failure still knows the
members. Each step SHALL be idempotent: an artifact that is already absent is revoked,
and an artifact on a gateway or gateway client that no longer exists (for example after
the `Gateway` was deleted) is absent. A failed Keycloak or gateway read SHALL mean unknown,
not absent (STD-RCON-08): the step fails and is retried. The control plane SHALL decide
whether another live `CITrust` references the gateway, or holds a workspace member, only
from a complete and successful read; when that read fails, it SHALL leave the shared
artifact unchanged and retry the step.

The control plane SHALL NOT delete the brokered Keycloak user accounts of the trust's
identities; without the group they hold no role from the trust. A token issued before
the revocation stays valid until it expires, at most 180 seconds after issue
(PLAT-CITR-14, PLAT-CITR-24).

#### Scenario: PLAT-CITR-28.01 -- An identity that federated before the delete loses the role

- GIVEN a `CITrust` T1 for `acme/app` that grants `openshell-user` on gw-1, and a CI identity that federated under T1 and is a member of T1's per-trust group
- WHEN T1 is deleted and the control plane completes the revocation
- THEN T1's subject mapper and per-trust group SHALL be absent
- AND a token that Keycloak issues for that identity after the revocation SHALL carry no role on gw-1's client
- AND the CI token broker SHALL refuse a request from `acme/app` for gw-1 with `403 Forbidden`

#### Scenario: PLAT-CITR-28.02 -- Another trust on the same gateway keeps working

- GIVEN the realized `CITrust` records T1 for `acme/app` and T2 for `acme/tools`, both on gw-1
- WHEN T1 is deleted and the control plane completes the revocation
- THEN the gateway exchange authorization of gw-1 SHALL be unchanged
- AND T2's subject mapper, per-trust group, and group members SHALL be unchanged
- AND a matching CI run of `acme/tools` SHALL still get a gw-1 token with T2's role from the CI token broker

#### Scenario: PLAT-CITR-28.03 -- The last trust on a gateway removes the gateway exchange authorization

- GIVEN a control plane in fgap-v1 mode, and T1 is the only live `CITrust` on gw-1
- WHEN T1 is deleted and the control plane completes the revocation
- THEN the federation requester's client policy SHALL no longer be attached to the token-exchange permission of gw-1's client
- AND every other policy attached to that permission SHALL be unchanged
- AND the IdP token-exchange grant of the `CIProvider` SHALL be unchanged

#### Scenario: PLAT-CITR-28.04 -- Workspace membership is removed unless another trust holds the member

- GIVEN workspace provisioning is enabled, and the per-trust group of T1 on gw-1 holds the subjects s-1 and s-2
- AND the per-trust group of the live `CITrust` T2 on gw-1, with the same derived workspace, also holds s-2
- WHEN T1 is deleted and the control plane completes the revocation
- THEN s-1 SHALL no longer be a member of the derived workspace on gw-1
- AND s-2 SHALL stay a member, and the workspace SHALL stay

#### Scenario: PLAT-CITR-28.05 -- A failed read is not a revocation

- GIVEN a deleted `CITrust` whose revocation is in progress
- WHEN the Keycloak admin API fails the read of the per-trust group
- THEN the control plane SHALL NOT treat the group as absent
- AND it SHALL return an error so that the revocation is retried
- AND it SHALL NOT report the revocation complete (PLAT-CITR-29)

---

### Requirement: PLAT-CITR-29 -- Durable CITrust Deletion

A `CITrust` delete SHALL be durable: the revocation of PLAT-CITR-28 SHALL complete even
when a watch event is lost, a step fails, the control plane restarts, or the referenced
`Gateway` or `CIProvider` changes after the delete. This requirement refines the durable
deletion, fail-closed, and truthful-status guarantees of the reconciliation contract
(`../standards/control-plane/reconciliation-contract.spec.md`, STD-RCON-07,
STD-RCON-08, STD-RCON-09) and applies the delete-event rules of
[`watch-delete-events.spec.md`](./watch-delete-events.spec.md) (CTRL-WDEL-01,
CTRL-WDEL-02, CTRL-WDEL-04) to `CITrust`.

**Tombstone.** Every delete of a `CITrust` -- over REST, on the declarative import path
(PLAT-CITR-10), and by the cascade of a `Repository` or `Gateway` delete -- SHALL
soft-delete the record and make it a revocation-pending tombstone, in the same database
transaction as the delete event. The tombstone SHALL keep the trust's fields and SHALL
record the revocation context, each value as it was at the time of the delete:

| Context | Source |
| --- | --- |
| Revocation cluster | The `cluster_id` of the referenced `Gateway` |
| Gateway client id | The Keycloak client id of the referenced `Gateway` (PLAT-CITR-13) |
| Forge and IdP alias | The `forge` and `status.idp_alias` of the referenced `CIProvider` |

When the referenced `Gateway` has no assigned cluster at the time of the delete, no
control plane can have realized the trust (PLAT-CITR-13), and the API server SHALL
record the tombstone as finalized. When the `CITrust` has no status (none of
`exchange_endpoint`, `workspace`, and `workflow_hint` of PLAT-CITR-06 is set), no control
plane has reported it realized, because a control plane writes that status only after
the trust is fully realized; the API server SHALL also record the tombstone as finalized,
with the revocation context. This keeps the delete of a trust that was never realized,
for example on an instance with `HYPERSHELL_CI_TRUST_ENABLED` `false` (PLAT-CITR-14),
from blocking the delete of its `CIProvider`. When the persisted Keycloak client id of the
`Gateway` is not a JSON object with a non-empty string `client_id`, the gateway client id
is the `Gateway` id (PLAT-CITR-13), so a malformed value does not fail the delete. Source:
the code review on issue #1611 (https://github.com/openshift-online/hypershell/issues/1611#issuecomment-8148785618).
When the API server cannot read the values above, the
delete SHALL fail and SHALL change nothing. The revocation context SHALL NOT appear in a
REST response. A tombstone SHALL NOT appear in a REST read or list, in `ListCITrusts`,
in `GetCITrust` without `include_deleted`, or in a CI token broker match. A write to a
tombstone SHALL report the `CITrust` as not found and SHALL leave the tombstone
unchanged.

**Delete event.** The `WatchCITrusts` delete event SHALL carry the tombstone, with its
revocation context, read with an unscoped query (CTRL-WDEL-01, CTRL-WDEL-02), when the
watch caller is a registered control-plane identity. Any other caller SHALL receive the
delete event without a payload, because only a control plane may read a tombstone
(SEC-RBAC-27). When a delete event arrives without a payload, the control plane SHALL
read the tombstone again with `GetCITrust` and `include_deleted` set, and revoke from it.
When that read fails, the control plane SHALL return a retryable error and SHALL NOT
report success (CTRL-WDEL-04). When the read reports `NOT_FOUND`, or a finalized
tombstone without a revocation cluster, the delete is complete. For a finalized
tombstone whose revocation cluster is its own cluster (a trust that was never reported
realized, or a revocation that this control plane already finalized), the control plane
SHALL still bring the trust's artifacts to their revoked state (PLAT-CITR-28) from the
revocation context, to remove what a partial realization left, and SHALL retry a failed
step with bounded backoff. A failed workspace membership step SHALL NOT stop the removal
of the per-trust group and the gateway exchange authorization for such a tombstone. When
its recorded gateway client id does not belong to the `Gateway`, the control plane SHALL
remove the subject mapper and the per-trust group, SHALL skip the steps that use the
gateway client, and SHALL treat the delete as complete, because no trust on that
`Gateway` can be realized (PLAT-CITR-13). It need not call `FinalizeCITrustDeletion`
for such a tombstone. Source: the code review on issue #1611
(https://github.com/openshift-online/hypershell/issues/1611#issuecomment-8148785618).

**Owner.** Only the control plane whose `cluster_id` equals the revocation cluster SHALL
revoke the trust; every other control plane SHALL skip the delete as complete. The
revocation SHALL use the recorded revocation context and SHALL NOT require that the
referenced `Gateway` or `CIProvider` still exists.

**Gateway endpoint.** The revocation context does not record the gateway namespace or
endpoint. To remove workspace membership (PLAT-CITR-28), the control plane SHALL read the
`Gateway` with `GatewayService/GetGateway` and `include_deleted` set, the read of the
gateway deletion path. When that read reports `NOT_FOUND`, or the `Gateway` has no
namespace, its workspace is absent and the step is complete. When the read fails, the
state is unknown: the step SHALL fail and SHALL be retried (STD-RCON-08). When the
recorded IdP alias is empty, the CIProvider was never realized and no subject mapper can
exist, so the mapper step is complete. Source: the "Resolved gaps" of the spec review
verdict on issue #1611
(https://github.com/openshift-online/hypershell/issues/1611#issuecomment-8145577076).

**Tombstones from before durable deletion.** A `CITrust` soft-deleted before this
requirement has no revocation context. The API server SHALL treat each such row as a
finalized tombstone: the migration that adds the revocation context SHALL mark them
finalized, and a control-plane read SHALL report a tombstone without a revocation state
as finalized, which also covers a row an older API server soft-deletes during a rolling
update. Such a row is not pending, so it does not block a `CIProvider` delete,
`ListPendingCITrustRevocations` does not return it, it is not counted in
`hypershell_ci_trust_revocations_pending`, and the sweep of PLAT-CITR-30 classifies its
remaining artifacts as orphaned and removes them. Source: the "Resolved gaps" of the spec
review verdict on issue #1611
(https://github.com/openshift-online/hypershell/issues/1611#issuecomment-8145577076).
A live `CITrust` whose `Gateway` was soft-deleted before the `Gateway` delete cascaded to
its CITrusts SHALL become a tombstone through a migration, with the revocation context
read from the deleted `Gateway` and the `CIProvider` as a delete records it: pending when
the `Gateway` had a cluster and the `CITrust` has a status, finalized otherwise. Each serving API server SHALL also run
the same idempotent update periodically, at least every five minutes, so that the
CITrusts of a `Gateway` that an older API server deletes without the cascade during a
rolling update become tombstones and are revoked.

**Recovery.** The reconcile queue SHALL retry a failed revocation with bounded backoff
(STD-RCON-04) until it completes. On every `WatchCITrusts` (re)connect and on every
periodic CITrust resync (`control-plane.spec.md`, CTRL-CORE-20), the control plane SHALL
list the revocation-pending tombstones of its own cluster with
`CITrustService/ListPendingCITrustRevocations`, and SHALL queue each one as a delete. A
lost delete event and a restart during a pending revocation are therefore recovered
without the event.

**Finalization.** When every artifact of the trust is in its revoked state
(PLAT-CITR-28), the control plane SHALL call `CITrustService/FinalizeCITrustDeletion`
with the trust id. It SHALL NOT call it while the state of an artifact is failed or
unknown. The API server SHALL resolve the call from the record:

- For a revocation-pending tombstone, it SHALL mark the tombstone finalized. A finalized
  tombstone is not pending, so `ListPendingCITrustRevocations` no longer returns it and it
  no longer blocks a `CIProvider` delete (PLAT-CITR-05). A call for a finalized
  tombstone SHALL succeed and change nothing.
- For a live `CITrust`, it SHALL return `FAILED_PRECONDITION` and SHALL leave the
  `CITrust` unchanged.
- For an unknown id, it SHALL return `NOT_FOUND`. The control plane SHALL treat
  `NOT_FOUND` as success.

`SEC-RBAC-27` authorizes these calls (`../security/rbac-enforcement.spec.md`).

**Signal.** The API server SHALL export the gauge
`hypershell_ci_trust_revocations_pending`, the number of revocation-pending tombstones,
with the label `cluster_id` set to the revocation cluster. An operator uses it to find
revocations that do not complete, for example on an instance with
`HYPERSHELL_CI_TRUST_ENABLED` `false` (PLAT-CITR-14).

#### Scenario: PLAT-CITR-29.01 -- The delete event carries the revocation context

- GIVEN a realized `CITrust` T1 on gw-1, which cluster c-1 owns
- WHEN T1 is deleted with `DELETE /api/hypershell/ext/ci_trusts/{id}`
- THEN the `WatchCITrusts` delete event SHALL carry T1's tombstone with the revocation cluster c-1, gw-1's client id, and the provider's forge and IdP alias
- AND the control plane of c-1 SHALL revoke T1 from that tombstone and then call `FinalizeCITrustDeletion` for T1

#### Scenario: PLAT-CITR-29.02 -- A delete event without a payload is read again

- GIVEN a `WatchCITrusts` delete event for T1 that has no payload
- WHEN the control plane of the revocation cluster processes it
- THEN it SHALL read T1 with `GetCITrust` and `include_deleted` set, and revoke T1 from the tombstone
- AND when that read fails, it SHALL return a retryable error and SHALL NOT report the delete complete

#### Scenario: PLAT-CITR-29.03 -- A delete during a restart is recovered without the event

- GIVEN T1 on a gateway of cluster c-1 was deleted while the control plane of c-1 was stopped, so it never received the delete event
- WHEN the control plane of c-1 starts and its CITrust watch connects
- THEN `ListPendingCITrustRevocations` SHALL return T1, and the control plane SHALL revoke T1
- AND T1 SHALL stay pending until the revocation is complete

#### Scenario: PLAT-CITR-29.04 -- A failed step keeps the tombstone pending

- GIVEN the revocation of T1, in which the removal of the per-trust group fails
- WHEN the control plane processes the delete
- THEN it SHALL NOT call `FinalizeCITrustDeletion`, and T1 SHALL stay revocation-pending and counted in `hypershell_ci_trust_revocations_pending`
- AND it SHALL retry with bounded backoff, and after the group removal succeeds it SHALL finalize T1

#### Scenario: PLAT-CITR-29.05 -- The revocation does not need the deleted dependencies

- GIVEN T1 was deleted by the cascade of the gw-1 delete, and gw-1's Keycloak client is already removed
- WHEN the control plane of the revocation cluster revokes T1
- THEN it SHALL use the recorded revocation context
- AND it SHALL treat the gateway client-role mapping and the gateway exchange authorization as absent
- AND it SHALL still remove T1's subject mapper and per-trust group, and then finalize T1

#### Scenario: PLAT-CITR-29.06 -- Finalizing a live trust is refused

- GIVEN a live `CITrust` T2
- WHEN `FinalizeCITrustDeletion` is called for T2
- THEN the API server SHALL return `FAILED_PRECONDITION`
- AND T2 SHALL stay live and unchanged

#### Scenario: PLAT-CITR-29.07 -- A control plane of another cluster skips the delete

- GIVEN the tombstone of T1 with the revocation cluster c-1
- WHEN the control plane of cluster c-2 receives the delete event for T1
- THEN it SHALL make no Keycloak or gateway change for T1 and SHALL treat the delete as complete
- AND T1 SHALL stay revocation-pending until the control plane of c-1 finalizes it

#### Scenario: PLAT-CITR-29.08 -- The workspace step reads the gateway including deleted

- GIVEN the tombstone of T1 on gw-1, with workspace provisioning enabled
- WHEN the control plane of the revocation cluster removes T1's workspace membership
- THEN it SHALL read gw-1 with `GetGateway` and `include_deleted` set, and remove the members from that gateway's workspace
- AND when that read reports `NOT_FOUND`, it SHALL treat the membership as absent and continue the revocation
- AND when that read fails, it SHALL NOT call `FinalizeCITrustDeletion`, and T1 SHALL stay revocation-pending

#### Scenario: PLAT-CITR-29.09 -- A trust deleted before durable deletion is finalized

- GIVEN a `CITrust` T3 that was soft-deleted before durable deletion, with no revocation context
- WHEN the API server migrates to durable deletion
- THEN T3 SHALL be a finalized tombstone, and `ListPendingCITrustRevocations` SHALL NOT return it
- AND T3 SHALL NOT block the delete of its `CIProvider`
- AND the PLAT-CITR-30 sweep SHALL classify T3's remaining mapper and group as orphaned and remove them

#### Scenario: PLAT-CITR-29.10 -- A trust that was never realized does not block its CIProvider

- GIVEN a `CITrust` T4 on gw-1, which cluster c-1 owns, with no status because no control plane realized it (for example, c-1 has `HYPERSHELL_CI_TRUST_ENABLED` `false`)
- WHEN T4 is deleted
- THEN the API server SHALL record T4 as a finalized tombstone with the revocation cluster c-1 and the rest of the revocation context
- AND `ListPendingCITrustRevocations` SHALL NOT return T4, and T4 SHALL NOT block the delete of its `CIProvider`
- AND a control plane of c-1 that receives the delete event SHALL still remove any subject mapper or per-trust group of T4

---

### Requirement: PLAT-CITR-30 -- Orphaned CI Trust Artifact Sweep

A CI trust artifact is orphaned when its `CITrust` has no live record and no
revocation-pending tombstone. On every periodic CITrust resync (CTRL-CORE-20), a control
plane with `HYPERSHELL_CI_TRUST_ENABLED` `true` SHALL find the orphaned artifacts in its
Keycloak realm and bring each to its revoked state (PLAT-CITR-28).

**Candidates.** The control plane SHALL consider only these artifacts, whose names carry
a `CITrust` id in the form that realization uses (PLAT-CITR-02):

- an IdP mapper named `citrust-<id>` on the IdP of a `CIProvider` (its
  `status.idp_alias`);
- a group named `<workspace>-citrust-<id>`.

It SHALL NOT change an artifact whose name does not have one of these forms, for
example a claim mapper that the platform federation configuration owns
(PLAT-CITR-01, PLAT-CITR-09).

**Classification.** The control plane SHALL classify each candidate id with
`GetCITrust` and `include_deleted` set:

| Result | Classification |
| --- | --- |
| A live `CITrust`, on any cluster | Not orphaned. The control plane leaves the artifact unchanged |
| A revocation-pending tombstone | Not orphaned. PLAT-CITR-29 revokes it |
| A finalized tombstone, or `NOT_FOUND` | Orphaned. The control plane removes the artifact |
| A failed read | Unknown. The control plane leaves the artifact unchanged and classifies it again at the next resync (STD-RCON-08) |

**Gateway exchange authorization.** For each `Gateway` that its own cluster owns, the
control plane SHALL remove the gateway exchange authorization (PLAT-CITR-28) when it is
present and no live `CITrust` and no revocation-pending tombstone references that
`Gateway`. It SHALL decide this only from a complete and successful read of the live
`CITrust` records and of its own revocation-pending tombstones; when a read fails, it
SHALL leave every gateway exchange authorization unchanged until the next resync.

**Signal.** For each orphaned artifact that it removes, the control plane SHALL record a
Kubernetes Event of type `Normal` with the reason `CITrustOrphanRevoked` in its own
namespace. The Event SHALL name the artifact kind (`IdPMapper`, `Group`, or
`GatewayExchangeAuthorization`), the artifact name, and the `CITrust` id or the
`Gateway` id, and SHALL NOT contain a secret or a token. A removal that fails SHALL be
logged as a warning with the same names and retried at the next resync.

The sweep does not change workspace membership on a gateway: a finalized tombstone's
revocation already removed it (PLAT-CITR-28), and without the per-trust group a member
holds no role from the trust.

#### Scenario: PLAT-CITR-30.01 -- An orphaned mapper and group are removed

- GIVEN the IdP mapper `citrust-abc` and the group `gh-acme-citrust-abc` exist, and `GetCITrust` with `include_deleted` reports `NOT_FOUND` for `abc`
- WHEN the periodic CITrust resync runs
- THEN the control plane SHALL remove the mapper and the group
- AND it SHALL record one `CITrustOrphanRevoked` Event for each
- AND an identity that was a member of the group SHALL hold no role from it

#### Scenario: PLAT-CITR-30.02 -- The artifacts of a live trust on another cluster stay

- GIVEN the group `gh-acme-citrust-def`, and `def` is a live `CITrust` on a gateway that another cluster owns
- WHEN the periodic CITrust resync runs
- THEN the control plane SHALL leave the group unchanged

#### Scenario: PLAT-CITR-30.03 -- A failed classification read leaves the artifact

- GIVEN the IdP mapper `citrust-ghi`
- WHEN the periodic CITrust resync runs and `GetCITrust` for `ghi` fails
- THEN the control plane SHALL leave the mapper unchanged
- AND it SHALL classify `ghi` again at the next resync

#### Scenario: PLAT-CITR-30.04 -- A gateway exchange authorization with no trust is removed

- GIVEN gw-1 on this control plane's cluster has the gateway exchange authorization, and no live `CITrust` and no revocation-pending tombstone references gw-1
- WHEN the periodic CITrust resync runs and every read succeeds
- THEN the control plane SHALL remove the gateway exchange authorization of gw-1
- AND it SHALL record a `CITrustOrphanRevoked` Event with the kind `GatewayExchangeAuthorization` and the id of gw-1

#### Scenario: PLAT-CITR-30.05 -- An artifact without the trust name form is not changed

- GIVEN a claim mapper on the `github-actions` IdP that the platform federation configuration owns, whose name does not start with `citrust-`
- WHEN the periodic CITrust resync runs
- THEN the control plane SHALL leave that mapper unchanged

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
- **Immutable forge identity** (PLAT-DATA-25, PLAT-DATA-37): the broker requires the
  token's repository and owner IDs (GitLab: project and namespace IDs) to equal the
  forge identity that the platform recorded once, when it accepted the trust's
  `Repository`. No `CITrust` or PlatformServiceAccount write reads the forge. A
  repository or organization that is renamed or deleted, and whose name someone else
  then registers, does not match.
- **No identity for `pull_request_target`** (PLAT-CITR-17, step 2): such a job runs the
  base repository's workflow and can run a fork's code, and its claims look like
  trusted default-branch CI. The broker refuses it before any trust match, and no
  setting allows it.
- **Only the listed events** (PLAT-DATA-25, "Event rule"): a GitHub trust accepts only
  the events it lists, by default `push`, `schedule`, and `workflow_dispatch`. A run of
  an event that the repository did not choose, for example `issue_comment` or
  `pull_request`, gets no identity. A required GitHub Environment adds a human approval
  gate that the repository controls (PLAT-CITR-26). HyperShell trusts the
  `environment` claim and cannot see the Environment's protection rules.
- **Single use and short life** (PLAT-CITR-24): each CI token is exchanged once, across
  all API server replicas, and every broker token lives at most 180 seconds with no
  refresh token. A stolen CI token or HyperShell token is therefore useful only for a
  short time, and a CI token that a job has used cannot be used again.
- **Provider details stay with the platform** (PLAT-CITR-27, SEC-RBAC-21): a gateway
  user who creates a `CITrust` learns only the name, forge, and readiness of each
  `CIProvider`, never its issuer, JWKS URL, audience, or alias settings.
- **Narrow public surface** (SEC-RBAC-11): only `POST` on the exact broker path skips
  authentication; every other path and method needs a HyperShell token.
- **Account token minting fails closed** (PLAT-CITR-25, PLAT-PSA-29): the API server
  can mint tokens for every account ServiceAccount. It checks its own rights in the
  account namespace at start and at least hourly, and refuses the account path while
  those rights are missing or wider than needed. The control plane checks the same
  rights, and admission policies block token Secrets and RBAC changes there.
- **Revocation is effective and durable** (PLAT-CITR-28, PLAT-CITR-29, PLAT-CITR-30):
  the broker stops matching a deleted `CITrust` at once. The control plane removes the
  trust's subject mapper and per-trust group, so an identity that federated before the
  delete also loses the role, and it keeps a shared grant only while another live trust
  needs it. A revocation-pending tombstone keeps the revocation retrying across lost
  events and restarts, and the periodic sweep removes artifacts that no trust backs.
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
