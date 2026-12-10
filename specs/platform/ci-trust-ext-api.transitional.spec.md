# CI Trust Transitional Specification

**ID prefix:** PLAT-CITT
**Status:** Transitional
**Amends:** `ci-trust-ext-api.spec.md` (PLAT-CITR-19 broker configuration, PLAT-CITR-20 deny-by-default CI identity, PLAT-CITR-21 broker-only exchange check), `data-model.spec.md` (PLAT-DATA-25 immutable forge identity)

> **Transitional.** This file keeps the platform realm configuration that existed
> before the HyperShell CI token broker (PLAT-CITR-17): a public federation client,
> and the realm default role that gives brokered CI identities `gateway:creator`. It
> lets the broker and the workflows in this repository move to the broker before the
> platform federation configuration in hypershell-gitops makes the federation client
> confidential. It also records the immutable forge IDs of the matchers that were
> stored before the API server recorded them (PLAT-CITT-04). It is not part of the
> desired end state.
>
> **Remove when:** the federation client is confidential in every fleet realm, no
> brokered CI identity gets `gateway:creator`, every API server sets
> `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE`, every user listed in PLAT-CITT-03
> uses the broker, and no `CITrust` or federated credential of a `github` or `gitlab`
> provider lacks recorded immutable IDs.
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
> 4. With a `platform:admin` token, every `CITrust` and every federated credential of
>    a `github` or `gitlab` provider has a non-empty `subject_ids`:
>
>    ```shell
>    api() { curl -sf -H "Authorization: Bearer ${TOKEN}" "${HYPERSHELL_API_URL}$1"; }
>    providers=$(api /api/hypershell/ext/ci_providers \
>      | jq -c '[.items[] | select(.forge == "github" or .forge == "gitlab")]')
>    api /api/hypershell/ext/ci_trusts | jq -e --argjson p "${providers}" \
>      'all(.items[]; . as $t | (any($p[]; .id == $t.ci_provider_id) | not) or (($t.subject_ids // {}) | length > 0))'
>    api /api/hypershell/v1/platform_service_accounts | jq -e --argjson p "${providers}" \
>      'all(.items[].federated_credentials[]; . as $c | (any($p[]; .name == $c.provider) | not) or (($c.subject_ids // {}) | length > 0))'
>    ```
>
> **On removal:**
>
> 1. Delete this file and its `PLAT-CITT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the `**Transitional:**` line in `ci-trust-ext-api.spec.md` and the
>    PLAT-CITT references in PLAT-CITR-19 and PLAT-CITR-20.
> 4. Delete the `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT` setting and its code path in the
>    API server, and the immutable ID backfill of PLAT-CITT-04.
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
`HYPERSHELL_CI_BROKER_PUBLIC_CLIENT`, default `false`. When the value is not `true` or
`false`, the API server SHALL fail to start and name the setting.

When it is `true`, the broker SHALL be enabled even when
`HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` is unset, and the API server SHALL log once
at start that it uses the public client. For each Keycloak request on the `CITrust`
path, the broker SHALL detect whether the federation client is still public:

1. It SHALL send the request with the federation client ID and no client
   authentication.
2. When Keycloak answers with the OAuth error `invalid_client` (HTTP `400` or `401`),
   which it returns once the federation client is confidential, and
   `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` is set, the broker SHALL send the same
   request one more time with the client assertion of PLAT-CITR-19, and use that
   answer.
3. In every other case it SHALL use the first answer. An `invalid_client` answer with no
   assertion file is a Keycloak failure (PLAT-CITR-17, step 5).

The broker SHALL send at most two Keycloak requests for one broker request, SHALL retry
for no other error, and SHALL NOT keep the result between broker requests.

When it is `false`, the broker SHALL authenticate every `CITrust` request with the
client assertion. The PlatformServiceAccount path SHALL NOT depend on this setting: it
always authenticates as the account's own client with a token of the account
ServiceAccount (PLAT-PSA-25). Every other broker rule of PLAT-CITR-17 SHALL apply
unchanged: the broker still verifies the CI token, still refuses with `403` before it
calls Keycloak when no trust matches, and still issues federated tokens only for
imported accounts.

#### Scenario: PLAT-CITT-02.01 -- Broker works before the client is confidential

- GIVEN an API server with `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT=true` and `HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE` set
- AND a platform realm whose federation client is still public
- WHEN the hosted Fullsend workflow posts a matching token for `fullsend-hosted` to the broker
- THEN the broker SHALL return a federated management token
- AND a token that no trust matches SHALL still get `403 Forbidden` with no Keycloak call

#### Scenario: PLAT-CITT-02.02 -- The client assertion is used once the client is confidential

- GIVEN an API server with `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT=true` and `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` set
- AND the federation client is confidential
- WHEN a CI run whose token matches a Ready `CITrust` posts it to the broker
- THEN Keycloak SHALL answer the first request, which has no client authentication, with `invalid_client`
- AND the broker SHALL send the request one more time with the client assertion, and return the token from that answer

#### Scenario: PLAT-CITT-02.03 -- No assertion to retry with

- GIVEN an API server with `HYPERSHELL_CI_BROKER_PUBLIC_CLIENT=true` and `HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE` unset
- AND the federation client is confidential
- WHEN a CI run whose token matches a Ready `CITrust` posts it to the broker
- THEN the broker SHALL send one Keycloak request only
- AND it SHALL return `502 Bad Gateway` with `ci_exchange_failed`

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
   `HYPERSHELL_CI_BROKER_ACCOUNT_NAMESPACE`, and
   `HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES` set. The `.hypershell` root declares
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

### Legacy compatibility: PLAT-CITT-04 -- Immutable IDs of matchers stored before they were recorded

A `CITrust` or a federated credential stored before the API server recorded immutable
forge IDs (PLAT-DATA-25) has no `subject_ids`. The broker matches no token to such a
`github` or `gitlab` matcher (PLAT-DATA-25).

The API server SHALL record the IDs of each non-deleted `CITrust` and federated credential
of a `github` or `gitlab` provider that has none. It SHALL run a pass once after start,
and then at least once an hour while such a matcher remains. For each matcher, the pass
SHALL:

- resolve the IDs from the forge as PLAT-DATA-25 defines for a write that changes the
  matcher;
- write only `subject_ids`. The write SHALL NOT change `subject`, `status`, or any other
  field, and SHALL NOT clear the status of a Ready `CITrust` (PLAT-CITR-06);
- when the lookup fails, log the record ID and the reason, with no token, and try the
  matcher again on the next pass.

One pass SHALL make at most one forge request for each such matcher. Only one API
server replica SHALL run a pass at a time; a replica that finds a pass already running
SHALL skip its own. When the forge rate-limits a lookup, the pass SHALL stop and leave
the remaining matchers to the next pass, so that it does not spend more of the shared
quota. A matcher that the
forge does not report stays without IDs, and the broker does not match it, until its
owner changes or deletes it.

#### Scenario: PLAT-CITT-04.01 -- A stored trust gets its IDs

- GIVEN a `CITrust` for `subject.repository = acme/app` that was stored with no `subject_ids`
- AND the GitHub API reports `id` `123` and `owner.id` `456` for `acme/app`
- WHEN the API server starts
- THEN the trust SHALL get `subject_ids` `{"repository_id": "123", "repository_owner_id": "456"}`
- AND its `subject` and `status` SHALL be unchanged
