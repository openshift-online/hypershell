# CI Trust Transitional Specification

**ID prefix:** PLAT-CITT
**Status:** Transitional
**Amends:** `ci-trust-ext-api.spec.md` (PLAT-CITR-19 broker configuration, PLAT-CITR-20 deny-by-default CI identity, PLAT-CITR-21 broker-only exchange check)

> **Transitional.** This file keeps the platform realm configuration that existed
> before the HyperShell CI token broker (PLAT-CITR-17): a public federation client,
> and the realm default role that gives brokered CI identities `gateway:creator`. It
> lets the broker and the workflows in this repository move to the broker before the
> platform federation configuration in hypershell-gitops makes the federation client
> confidential. It is not part of the desired end state.
>
> **Remove when:** the federation client is confidential in every fleet realm, no
> brokered CI identity gets `gateway:creator`, every API server sets
> `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE`, and every user listed in PLAT-CITT-03
> uses the broker.
>
> **Check:** all of these hold:
>
> 1. For each fleet realm, the Keycloak admin API returns `"publicClient": false`
>    for the federation client:
>
>    ```shell
>    kcadm.sh get clients -r hypershell -q clientId=ci-federation --fields publicClient
>    ```
>
> 2. Every `CIProvider` has the condition `BrokerOnlyExchange` with status `True`
>    (PLAT-CITR-21):
>
>    ```shell
>    curl -sf -H "Authorization: Bearer ${TOKEN}" "${HYPERSHELL_API_URL}/api/hypershell/ext/ci_providers" \
>      | jq -e 'all(.items[]; any(.status.conditions[]?; .type == "BrokerOnlyExchange" and .status == "True"))'
>    ```
>
> 3. No API server deployment configuration in hypershell-gitops sets
>    `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT`.
>
> **On removal:**
>
> 1. Delete this file and its `PLAT-CITT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the `**Transitional:**` line in `ci-trust-ext-api.spec.md` and the
>    PLAT-CITT references in PLAT-CITR-19 and PLAT-CITR-20.
> 4. Delete the `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT` setting and its code path in the
>    API server.
> 5. Run `make check`. It fails on every `Verifies:` marker that still names a
>    `PLAT-CITT` ID. Delete those test cases and the ID from each marker.

---

## Purpose

Before the broker, a CI job exchanged its OIDC token directly at the cluster
Keycloak, with the public federation client as the requester, and the realm default
role gave every brokered CI identity `gateway:creator`. These users of that path exist
in this repository: the hosted Fullsend workflow (SDLC-HOST-08), the two CI federation
test workflows (`ci-federation-test.yml` and `ci-federation-e2e-sandbox.yml`), the
hosted telemetry push (`sdlc-agent-runtime-telemetry.spec.md`, SDLC-AGT-18), and the
`CITrust` `status.workflow_hint` snippet (PLAT-CITR-06). PLAT-CITR-22 moves all of
them to the broker. None of them falls back to the direct exchange.

The broker must work while the federation client is still public, so that every user
moves to the broker before the client becomes confidential. The rollout order is:

1. The broker and imported PlatformServiceAccounts ship. Each API server sets
   `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT` (PLAT-CITT-02). The direct exchange still
   works at Keycloak.
2. The `.hypershell` root of this repository declares `fullsend-hosted`, and every
   user above moves to the broker (PLAT-CITR-22). Each API server sets the telemetry
   allowlist `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` (PLAT-CITR-19). Each other
   allowed telemetry repository (hyp0: `openshift-online/hypershell-gitops`) that
   pushes telemetry registers its `Repository` and declares its own account in its
   `.hypershell` root before it moves to the broker.
3. The platform federation configuration makes the federation client confidential,
   accepting only the API server's client assertion (PLAT-CITR-19), with no secret,
   and removes `gateway:creator` from brokered CI identities (PLAT-CITR-20). It also
   removes the `telemetry_push` mapper keyed on the CI token's repository claim,
   because the broker enforces the telemetry allowlist (PLAT-PSA-25). The direct
   exchange then fails closed.
4. Stale brokered `gh:*` and `gl:*` Keycloak users that no longer sign in are deleted.

## Requirements

### Legacy compatibility: PLAT-CITT-01 -- Public federation client during the move to the broker

Until this file is removed, the platform federation configuration MAY keep the
federation client public and MAY keep `gateway:creator` in the realm default role of
brokered CI identities. PLAT-CITR-20 items 2 and 3 do not apply while it does.

The broker-only exchange check (PLAT-CITR-21) SHALL still run in this time. It reports
`False` with reason `PublicRequester` while the federation client is public, which
shows that the move is not complete.

#### Scenario: PLAT-CITT-01.01 -- The check shows the open move

- GIVEN a platform realm whose federation client is still public
- WHEN the control plane reconciles the `github-actions` `CIProvider`
- THEN its `BrokerOnlyExchange` condition SHALL be `False` with reason `PublicRequester`
- AND the `CIProvider` SHALL stay Ready

### Legacy compatibility: PLAT-CITT-02 -- Broker as a public client

The API server SHALL accept the optional boolean setting
`HYPERSHELL_CI_BROKER_PUBLIC_CLIENT`, default `false`.

When it is `true`, the broker SHALL be enabled even when
`HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` is unset. It SHALL send its Keycloak
requests for the CITrust path with the federation client ID and no client
authentication. Federated tokens for imported accounts SHALL still require the client
assertion (PLAT-PSA-25). Every other broker rule of PLAT-CITR-17 SHALL apply unchanged:
the broker still verifies the CI token, still refuses with `403` before it calls
Keycloak when no trust matches, and still issues federated tokens only for imported
accounts.

When the federation client is confidential, the broker SHALL authenticate with the
client assertion for every request; `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT` only allows the
unauthenticated CITrust request while the client is still public. The API
server SHALL log once at start when it uses the public client.

#### Scenario: PLAT-CITT-02.01 -- Broker works before the client is confidential

- GIVEN an API server with `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT=true`
- AND a platform realm whose federation client is still public
- WHEN the hosted Fullsend workflow posts a matching token for `fullsend-hosted` to the broker
- THEN the broker SHALL return a federated management token
- AND a token that no trust matches SHALL still get `403 Forbidden` with no Keycloak call

#### Scenario: PLAT-CITT-02.02 -- The client assertion is used once the client is confidential

- GIVEN an API server with `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT=true` and `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` set
- WHEN the federation client is confidential
- THEN the broker SHALL authenticate to Keycloak with the client assertion

### Legacy compatibility: PLAT-CITT-03 -- Staged move of the direct-exchange users

The users of the direct Keycloak exchange in this repository are:
`.github/workflows/fullsend.yml`, `.github/workflows/ci-federation-test.yml`,
`.github/workflows/ci-federation-e2e-sandbox.yml`,
`.hypershell/execute-sdlc/sdlc_metrics.py`, and the `CITrust` `status.workflow_hint`
snippets. A workflow change takes effect when it merges to `main`, but the broker works
only after the API server that contains it is deployed and configured. Therefore the move
SHALL happen in separate changes, in this order:

1. **Broker code, inert.** The broker, federated credentials, the importable
   `PlatformServiceAccount` Kind, the control-plane Keycloak realization, `hsctl`, and the
   web console ship. With no broker setting, the broker returns
   `503 ci_broker_unavailable`. The users above SHALL keep the direct exchange, and the
   policy check of PLAT-CITR-22 SHALL NOT exist yet.
2. **Deploy and configure.** hyp0 runs that release with
   `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE`, `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT=true`,
   and `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` set. The `.hypershell` root declares
   `fullsend-hosted`, and the import creates it.
3. **Move the users.** One change moves every user above to the broker, with no fallback,
   and adds the policy check of PLAT-CITR-22. From then on PLAT-CITR-22 applies in full.

Until step 3 merges, PLAT-CITR-22 SHALL NOT apply, and the users above MAY use the
direct exchange.

#### Scenario: PLAT-CITT-03.01 -- Broker code merges without breaking hosted Fullsend

- GIVEN the broker change of step 1 is merged and hyp0 does not run it yet
- WHEN the hosted Fullsend workflow runs
- THEN it SHALL still get its token with the direct exchange
- AND `make check` SHALL pass
