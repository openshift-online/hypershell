# CI Trust Transitional Specification

**ID prefix:** PLAT-CITT
**Status:** Transitional
**Amends:** `ci-trust-ext-api.spec.md` (PLAT-CITR-08 confidential requester, PLAT-CITR-20 deny-by-default CI identity)

> **Transitional.** This file keeps the direct Keycloak token exchange that CI used
> before the HyperShell CI token broker (PLAT-CITR-17). It lets the broker, the
> workflows in this repository, and the platform federation configuration in
> hypershell-gitops ship in separate releases without an outage. It is not part of
> the desired end state.
>
> **Remove when:** the federation client is confidential in every fleet realm, and no
> workflow in this repository sends a token-exchange grant to a Keycloak token
> endpoint.
>
> **Check:** both of these hold:
>
> 1. For each fleet realm, the Keycloak admin API returns `"publicClient": false`
>    for the federation client:
>
>    ```shell
>    kcadm.sh get clients -r hypershell -q clientId=ci-federation --fields publicClient
>    ```
>
> 2. This command prints nothing:
>
>    ```shell
>    grep -rln 'grant-type:token-exchange' .github/workflows
>    ```
>
> **On removal:**
>
> 1. Delete this file and its `PLAT-CITT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the `**Transitional:**` line in `ci-trust-ext-api.spec.md` and the
>    PLAT-CITT-01 reference in PLAT-CITR-20.
> 4. Delete the direct-exchange fallback in `.github/workflows/fullsend.yml`, and the
>    `FULLSEND_KEYCLOAK_URL`, `FULLSEND_REALM`, `FULLSEND_REQUESTER_CLIENT`, and
>    `FULLSEND_IDP_ALIAS` rows in `hosted-sdlc-dispatch.spec.md` and in
>    `docs/development/fullsend-hosted.md` when no workflow step reads them.
> 5. Run `make check`. It fails on every `Verifies:` marker that still names a
>    `PLAT-CITT` ID. Delete those test cases and the ID from each marker.

---

## Purpose

Before the broker, a CI job exchanged its OIDC token directly at the cluster
Keycloak, with the public federation client as the requester. The realm default role
gave every brokered CI identity `gateway:creator`. Three users of that path exist:
the hosted Fullsend workflow (SDLC-HOST-08), the CI federation test workflow, and the
hosted telemetry push (`sdlc-agent-runtime-telemetry.spec.md`, SDLC-AGT-18).

The rollout order is:

1. The broker and federated PlatformServiceAccounts ship. The direct exchange still
   works.
2. The hosted Fullsend workflow and the CI federation test workflow move to the
   broker. The telemetry push moves to a path that does not use the direct exchange.
3. The platform federation configuration makes the federation client confidential
   and removes `gateway:creator` from brokered CI identities (PLAT-CITR-20). The
   direct exchange then fails closed.
4. Stale brokered `gh:*` and `gl:*` Keycloak users that no longer sign in are deleted.

## Requirements

### Legacy compatibility: PLAT-CITT-01 -- Direct Keycloak exchange during the move to the broker

Until this file is removed, the platform federation configuration MAY keep the
federation client public and MAY keep `gateway:creator` in the realm default role of
brokered CI identities. PLAT-CITR-20 items 2 and 3 do not apply while it does.

A workflow in this repository MAY fall back to the direct exchange only when the
broker is not deployed on its target API server: the broker request returns
`404 Not Found` or `503 Service Unavailable` with `ci_broker_unavailable`. A workflow
SHALL NOT fall back after any other broker response. In particular, a `401` or `403`
from the broker is a final refusal, and the workflow SHALL stop without a token.

#### Scenario: PLAT-CITT-01.01 -- Fallback when the broker is not deployed

- GIVEN an API server that returns `404 Not Found` for `POST /api/hypershell/v1/ci/token`
- AND a platform realm whose federation client is still public
- WHEN the hosted Fullsend workflow requests its token
- THEN it SHALL obtain the token by the direct Keycloak exchange
- AND the run SHALL continue

#### Scenario: PLAT-CITT-01.02 -- No fallback after a refusal

- GIVEN a deployed broker that returns `403 Forbidden` for the workflow's token
- WHEN the workflow requests its token
- THEN it SHALL NOT send a token-exchange grant to Keycloak
- AND it SHALL fail before it creates a gateway
