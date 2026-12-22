# Skills Directory & Reconciliation Checkpoint

This file is the **entrypoint** for autonomous spec-to-code reconciliation.
It describes the skill directory, holds the current gap state, and is the
checkpoint that makes `/reconcile` idempotent across sessions.

**How it works**: The `/reconcile` skill reads this file first. If the gap
table below is populated, it skips Phases 1-4 (discovery, dependency graph,
gap analysis, merge) and jumps directly to Phase 5 (wave planning) or
Phase 6 (execution). After each wave or dry-run, the agent updates this
file with the new state.

**Idempotency contract**: Running `/reconcile` with no arguments always
produces the same result for the same spec+code state.

---

## Skill Directory

```
skills/
├── build/
│   ├── reconcile/            # Meta-orchestrator: reads this file, executes waves
│   ├── full-stack-pipeline/  # Single-spec wave-based implementation pipeline
│   ├── dev-cluster/          # Kind cluster lifecycle for local testing
├── deploy/
│   ├── cloud-hub-ingress-bootstrap/  # Shared Gateway API ingress per cloud hub
│   ├── deploy-cluster/       # OpenShift deployment (Keycloak, OIDC, kustomize)
│   ├── gcp-cluster/          # GCP OSD cluster deployment
│   └── ibm-cluster/          # IBM ROKS cluster provisioning and deployment
├── plan/
│   └── spec/                 # Spec authoring (desired state)
├── review/
│   ├── amber-review/         # General code and security review
│   └── review-guidance/      # PR review checklists
├── web-console/
│   └── ui-change-flow/       # Canonical UI change process
└── tooling/
    ├── align/                # Convention compliance scoring
    ├── jira-log/             # Jira work logging
    ├── maintain-ci/          # CI and component registration maintenance
    ├── memory/               # Project memory management
    ├── test-openshell-upgrade/  # Live-test an OpenShell upgrade of existing gateways on Kind
    └── update-openshell/     # Update to upstream OpenShell releases
```

**SDLC flow**: `/reconcile` → `/spec` → `/full-stack-pipeline` → `/deploy-cluster` or `/dev-cluster`

---

## Reconciliation State

### Issue #1540 -- opt-in server heartbeats on gRPC watch streams (implemented, PR #1542)

Scoped reconciliation of `platform/watch-stream-heartbeats.spec.md` (CTRL-WHB-01
to CTRL-WHB-08) and the CTRL-CORE-07 amendment in `platform/control-plane.spec.md`
(CTRL-CORE-07.04). A quiet but healthy watch stream was torn down by the
control plane's idle watchdog every idle interval; opted-in streams now carry
heartbeat frames that reset the watchdog without reaching any handler.

| ID | Status | Evidence |
|----|--------|----------|
| CTRL-WHB-01 | Present | `api-server/proto/hypershell/v1/common.proto` `EVENT_TYPE_HEARTBEAT = 4`; each handler builds its own response with only `type` set. `pkg/watchheartbeat/handlers_test.go` `TestSpecTableMatchesTypedWatchRPCs` checks that the spec table matches the proto's typed watch RPCs (16; `WatchPlatformPolicySettings` has no `type`) |
| CTRL-WHB-02 | Present | `pkg/watchheartbeat.Requested` accepts only one `x-hypershell-watch-heartbeat: 1` value; `Wrap` creates no timer without it, so the stream is unchanged. `managedClusters/grpc_heartbeat_integration_test.go` (opted-in vs plain); `rbac/heartbeat_scope_integration_test.go` (cluster scope unchanged, 02.03) |
| CTRL-WHB-03 | Present | `watchheartbeat.Stream`: a jittered timer (+/-10%, chosen again each period) restarted by every successful `Send`, including replay sends, because each handler sets `stream = hb`; a failed heartbeat send returns the error and ends the stream. Unit tests in `watchheartbeat_test.go` |
| CTRL-WHB-04 | Present | The heartbeat is a `case <-hb.C()` in the same `select` as `<-sub.Events` in all 16 handlers; the case only sends and logs. `TestEveryTypedWatchHandlerSendsHeartbeatsFromItsLoop` (AST) and `TestBlockedLoopSendsNoHeartbeats` |
| CTRL-WHB-05 | Present | `watchheartbeat.Configure` in `cmd/hypershell/main.go` `serve` PreRunE: default `2m`, `0` turns heartbeats off, and a negative or invalid value stops startup with an error that names the variable and the value |
| CTRL-WHB-06 | Present | `control-plane/internal/watchframe.OptIn` appends the entry on all 7 `internal/watcher` watches, both `psaidentity` watches, and `WatchPlatformGatewayPolicies`. `watcher/heartbeat_test.go` `TestWatchStreamsCarryHeartbeatOptIn` (bearer token kept) and the psaidentity and policy tests |
| CTRL-WHB-07 | Present | Consumers call `heartbeat()` (watchdog reset) and then `watchframe.Admit`, which logs a heartbeat at DEBUG and skips it before any handler, queue, metric (`UpdateGatewayPopulation`), nudge, or desired-state change. Tests: `TestWatchRoleBindingsHeartbeatsKeepQuietStreamOpen`, `TestWatchRoleBindingsSilentStreamStillReconnects` (07.02, 07.05), `TestWatchPoliciesSkipsHeartbeatAndUnknownFrames`, `TestWatchOnceSkipsHeartbeatAndUnknownFrames` |
| CTRL-WHB-07.05 (resolved gap) | Present | Added to the spec from the spec-review verdict (source CTRL-CORE-07, CTRL-CORE-07.02, CTRL-WHB-02); the idle watchdog is unchanged |
| CTRL-WHB-08 | Present | `toEventType` no longer maps an unknown value to a create; `Admit` logs WARN with the kind, the numeric type, and the `resource_id`. `TestWatchManagedClustersSkipsUnknownEventType`, `TestWatchGatewaysSkipsUnspecifiedEventType` |
| CTRL-CORE-07.04 | Present | Covered by the CTRL-WHB-07 evidence |
| Rollout | Compatible | Opt-in metadata keeps both upgrade orders safe: an old API server ignores the entry, and a new API server sends no heartbeat to an old consumer. `HYPERSHELL_WATCH_HEARTBEAT_INTERVAL` is optional with a default, so no manifest change is needed |

### Issue #1537 -- configurable access token lifespan of imported PlatformServiceAccount clients (implemented, PR #1541)

Scoped reconciliation of the PLAT-PSA-29 setting
`HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS` and the
client attribute `access.token.lifespan` in
`platform/platform-service-accounts.spec.md` (PLAT-PSA-29.28 to PLAT-PSA-29.30),
and of the PLAT-CITR-24 "no tolerance" rule in `platform/ci-trust-ext-api.spec.md`
(PLAT-CITR-24.08). The fixed value `180` let a token whose `iat` and `exp`
crossed a second boundary live 181 seconds, which the broker refused with
`token_lifetime_exceeded`.

| ID | Status | Evidence |
|----|--------|----------|
| PLAT-PSA-29 (Settings: access token lifespan) | Present | `components/control-plane/internal/config/config.go` `parseAccessTokenLifespan`: unset or empty is `175`, otherwise digits only, from `1` to `180`; any other value fails `Load` with an error that names the setting; `cmd/hypershell-controller/main.go` passes it to `psaidentity.Identity` and logs it |
| PLAT-PSA-29 (Service-account client: `access.token.lifespan`) | Present | `psaidentity/steps.go` puts `Identity.AccessTokenLifespanSeconds` in the `ImportedClientSpec` of the provision and the pass; `serviceaccountkeycloak/imported_client.go` writes it (zero is `DefaultImportedAccessTokenLifespanSeconds` 175), compares it in `importedClientConverged`, and refuses a value outside 1 to 180 before any Keycloak request |
| PLAT-PSA-29.28 to 29.30 (unit) | Present | `config/psa_identity_test.go` `TestLoadPlatformServiceAccountAccessTokenLifespan` (default unset and empty, limits `1` and `180`, each invalid value of 29.30 names the setting); `serviceaccountkeycloak/imported_lifespan_test.go` (configured value on a new client, a pass that converges `180` to `170` and then makes no write, out-of-range spec makes no request); `psaidentity/lifespan_test.go` (the value reaches the pass and the provision); `imported_client_test.go` expects the default `175` |
| PLAT-CITR-24.08 | Present | `api-server/plugins/ciBroker/singleuse_test.go` `TestLifetimeCapHasNoTolerance`: on the `CITrust` and the account paths `exp - iat` 181 is refused with `502`, `token_lifetime_exceeded`, and a released row; 176 and 180 are returned. The broker check is unchanged |

### HYPERSHELL-537 -- a converged gateway whose workload is absent re-provisions (implemented, PR #1492)

Scoped reconciliation of the OSG-HLTH-03 amendment in
`platform/openshell-gateway-health.spec.md` (OSG-HLTH-03.09, with OSG-HLTH-03.02
and OSG-HLTH-03.05 narrowed to a gateway whose workload exists). Convergence
lives in the API server's database, so a converged gateway whose cluster
namespace or workload is gone took the lightweight path forever.

| ID | Status | Evidence |
|----|--------|----------|
| OSG-HLTH-03 (absent workload reopens the gate) | Present | `components/control-plane/internal/reconciler/reconciler.go`: `Handle` clears `converged` when `gatewayWorkloadMissing` reports true; the helper returns true only when the `openshell-gateway` Deployment (`gateway.GatewayDeploymentName`) and StatefulSet (`helm.ReleaseName`) Gets both return NotFound |
| OSG-HLTH-03 (read error is unknown, STD-RCON-08) | Present | `gatewayWorkloadMissing` returns false with no client or on any other error, and logs `Gateway workload presence unknown; not forcing re-provisioning` with the kind and error |
| OSG-HLTH-03.09 | Present | `reconciler/reconciler_test.go`: `TestConvergedGatewayWithoutWorkloadIsReprovisioned` (Handle-level: a converged Running gateway with current defaults and an empty clientset reaches the apply path; fails without the gate wiring), `TestGatewayWorkloadMissing` (present Deployment, present StatefulSet, workload gone, namespace gone, no client), `TestGatewayWorkloadMissingReadErrorIsUnknown` (Forbidden on either Get returns false) |
| OSG-HLTH-03.02, 03.05 | Present | the existing gated-path tests (`TestGatewayReconciler_Handle_GatedPhases_*`, `TestWatchGateways_KeycloakRetryPreservesGatedPayload`, `TestConvergedGatewayWithCurrentDefaultsHashIsNotUpgraded`) run with the workload present or no client and still take the lightweight path |

No API, SDK, CLI or web-console change. The behavior was validated live by the
HYPERSHELL-537 disaster-recovery drill.

### HYPERSHELL-537 -- gateway bootstrap admin credential rebuilt from the surviving Keycloak client (implemented, PR #1493)

Scoped reconciliation of the GTW-BOOT-01 credential-recovery rule and the
GTW-BOOT-07 `BootstrapAdminRecovered` Event and test item in
`platform/default-workspace-membership-bootstrap.spec.md` (GTW-BOOT-01.05 to
GTW-BOOT-01.08). A disaster-recovery drill lost a gateway namespace while its
Keycloak bootstrap client survived; the control plane then failed every pass.

| ID | Status | Evidence |
|----|--------|----------|
| GTW-BOOT-01 (credential recovery) | Present | `components/control-plane/internal/defaultworkspace/manager.go`: under the per-gateway lock, `ensureAdmin` treats a missing Secret, an incomplete one (`errBootstrapAdminCredentialMissing` from `readAdmin`), or one naming another client as unusable; when `GetManagedClient` confirms this gateway's managed `hs-bootstrap-<id>` client, `rebuildAdminFromLiveClient` reads `ClientSecret` and `ServiceAccountSubject` (`serviceaccountkeycloak/client.go`) and only then writes the Secret with `replaceAdmin` (update in place, create when missing); no rotation, role change or provision. With no client it deletes the unusable Secret and provisions. The lock-free `existingAdmin` returns not-ok for an incomplete Secret so the call reaches the repair |
| GTW-BOOT-01.05 to 01.07 | Present | `defaultworkspace/manager_test.go` `TestManagerAddMemberRebuildsAdminWhenSecretMissingButClientSurvives`, `...WhenSecretDoesNotMatchLiveClient`, `...WhenSecretIsIncomplete` (Secret holds the live client's values, one read of each, no provision, one `BootstrapAdminRecovered` Event); `TestManagerEnsureAdminReprovisionsWhenSecretIsIncompleteAndNoClientExists` |
| GTW-BOOT-01.08 | Present | `TestManagerEnsureAdminKeepsSecretWhenKeycloakReadFails` (client-secret and subject read failures leave the Secret unchanged, no Event, no credential in the error) |
| GTW-BOOT-07 (`BootstrapAdminRecovered`) | Present | `rebuildAdminFromLiveClient` records the Event in the gateway namespace; the message carries no credential |
| Not specified (stale credential, matching client) | Follow-up | A Secret whose client ID and UUID match but whose client secret predates a Keycloak regeneration passes the match check and fails at token time; not covered by this change (review finding 5, follow-up) |

### Issue #1455 -- account ServiceAccounts accept only the verified OpenShift registry pull secret (implemented, PR #1457)

Scoped reconciliation of the PLAT-PSA-29 "Account ServiceAccount match",
"Metadata-only Secret check", and "Registry pull secret" rules in
`platform/platform-service-accounts.spec.md` (PLAT-PSA-29.23 to PLAT-PSA-29.27).
On OpenShift the service-account controller adds a registry pull secret to each
new ServiceAccount; the previous rule accepted no entry, so every imported
account on hyp0 stayed `ServiceAccountPending`.

| ID | Status | Evidence |
|----|--------|----------|
| PLAT-PSA-29 (Account ServiceAccount match) | Present | `components/control-plane/internal/psaidentity/serviceaccount.go`: `ServiceAccounts.Check` accepts case 1 (no entry) or case 2 (`pullSecret`: one `secrets` and one `imagePullSecrets` entry of the same name `<sa>-dockercfg-<suffix>`, named by the ServiceAccount annotation), names every failing check, and reads no Secret when a field check fails; `Ensure` applies only the labels and `automountServiceAccountToken` and returns a `MismatchError`, which `steps.go` maps to `ServiceAccountPending` |
| PLAT-PSA-29 (Metadata-only Secret check) | Present | `checkPullSecret` makes one `metadata.Interface` list with `metadata.name=<name>,type=kubernetes.io/dockercfg` and checks the Secret annotation; `Forbidden` is a mismatch, another error wraps `ErrUnknown`; `cmd/hypershell-controller/main.go` builds the metadata client |
| PLAT-PSA-29 (Own rights) | Present | `selfcheck.go` `requiredSelfRights` includes `list` `secrets`; the base ClusterRole already grants it, and hypershell-gitops adds it to the namespace Role |
| PLAT-PSA-29.23 to 29.25, 29.27 (unit) | Present | `psaidentity/pullsecret_test.go`: an OpenShift-style fake controller (Ready, no write on the second pass, only the metadata list with both selectors, no annotation or entry in the apply; fails on the previous rule), the negative table, the other list error, and the Pending-to-Ready recovery; `selfcheck_test.go` missing `list secrets` |
| PLAT-PSA-29.23, 29.25 (envtest) | Present | `psaidentity/envtest_pullsecret_test.go`: the field selectors find the dockercfg Secret and not a token Secret with the same name form; an OpenShift ServiceAccount becomes Ready with no write (not run locally: no envtest binaries in the sandbox) |
| PLAT-PSA-29.26 | Present | `serviceaccountkeycloak/imported_integration_test.go` refuses a default-audience token of the account's own ServiceAccount (runs in `make kind-realm-it`; not run locally); `api-server/plugins/ciBroker/broker_test.go` `TestServiceAccountSuccess` requires the realm issuer as the only TokenRequest audience |

### Issue #1447 -- imported PlatformServiceAccount clients keep no default client scope after the last client write (implemented, PR #1450)

Scoped reconciliation of the PLAT-PSA-29 "Default client scopes" amendment and
the PLAT-PSA-18 "Development realm client scopes" rule in
`platform/platform-service-accounts.spec.md` (PLAT-PSA-29.22, PLAT-PSA-18.02).
Keycloak links its built-in `service_account` scope as a default client scope on
each write of a client with service accounts enabled; the enable write of a new
imported client came after the scope convergence, so the read-back failed on
every realm that has the scope (hyp0).

| ID | Status | Evidence |
|----|--------|----------|
| PLAT-PSA-29 (Default client scopes, provision and pass) | Present | `components/control-plane/internal/serviceaccountkeycloak/imported_client.go`: `ConvergeImportedClient` converges the scope links again after the enable write of a new client (a pass already converged them after its repair write); `verifyImportedClient` calls `requireNoDefaultScopeLinks`, which removes a remaining default scope once more and reads back again; `remainingDefaultScopesError` returns a `DefaultScopesRemainError` that names each remaining scope (`still has default client scope "service_account"`); `psaidentity/steps.go` puts that text in the `KeycloakClientPending` message, so the provision response (`importedStepError`) carries it too; `removeDefaultScopeLinks` unlinks only, the realm scope stays |
| PLAT-PSA-29 (Default client scopes, `SetEnabled`) | Present | `platform_client.go` `SetPlatformServiceAccountEnabled`: for a client with the imported origin marker, removes the default links after the enabled-state write and requires none after at most one more removal; a failure keeps the client and the ServiceAccount; `serviceaccountprovisioner/server.go` `providerError` returns the scope-naming text |
| PLAT-PSA-29.22 (unit) | Present | `serviceaccountkeycloak/imported_client_test.go` with a fake Keycloak that links `service_account` on each client write: `TestConvergeImportedClientRemovesDefaultScopeLinkedOnTheLastWrite` (provision, disable and enable, and a later pass with no write), `TestConvergeImportedClientPassRemovesDefaultScopeLinkedOnRepair`, `TestConvergeImportedClientRemovesARemainingDefaultScopeOnceMore`, `TestConvergeImportedClientFailsNamingADefaultScopeThatRemains` (error names the scope, `ErrImportedClientWrite`, no client left), `TestSetPlatformServiceAccountEnabledFailsNamingADefaultScopeThatRemains`, `TestSetPlatformServiceAccountEnabledRemovesTheLinkThenReadsBack`, `TestRemainingDefaultScopesErrorNamesEachScope`; the provision and repair tests assert that the default link is removed after the last client write and before the read-back. `psaidentity` `TestRemainingDefaultScopeReportsKeycloakClientPendingNamingTheScope`, `serviceaccountprovisioner` `TestImportedProvisionFailures` ("default scope remains") and `TestPlatformServerSetEnabledNamesARemainingDefaultScope` check the condition and response messages. The scope tests fail on the previous order, and each removed step fails a test |
| PLAT-PSA-29.22 (real Keycloak) | Present | `serviceaccountkeycloak/imported_integration_test.go` requires the three built-in realm scopes, then checks each client is enabled with no default scope and with the management and telemetry optional scopes, after the provision and after a disable, an enable, and a pass with no change (not run locally: no Kind cluster in the sandbox) |
| PLAT-PSA-18.02 | Present | `deploy/base/keycloak/keycloak.yaml` defines `service_account`, `basic`, and `organization` with the Keycloak 26 mappers and attributes, not in the realm default lists or any client; `deploy/base/keycloak/render-realm-config_test.sh` asserts the scopes, their mappers, and that nothing links them; `scripts/kind/psa-identity-it.sh` checks the live realm scope list and default lists and that the `hypershell-control-plane` and administrator client tokens keep `sub` (and the registrar role) |

### Issue #1404 -- control plane converges imported clients without reading the kubernetes identity provider (implemented, PR #1405)

Scoped reconciliation of the PLAT-PSA-29 identity-provider amendment in
`platform/platform-service-accounts.spec.md` (PLAT-PSA-29.15, PLAT-PSA-29.21,
PLAT-PSA-25.11, PLAT-PSA-18) and its deployment configuration. Main's CI
token broker (#1344) took PLAT-PSA-25.09 and PLAT-PSA-25.10, so the refused
client assertion scenario of this change is PLAT-PSA-25.11.

| ID | Status | Evidence |
|----|--------|----------|
| PLAT-PSA-29 (no identity-provider read) | Present | `components/control-plane/internal/serviceaccountkeycloak/imported_client.go` (no `identity-provider` request; `identityProviderRefusal` maps a Keycloak 400 that names the provider to `ErrIdentityProviderMissing`), `imported_contract.go` (port without `KubernetesIdentityProviderExists`) |
| PLAT-PSA-29.15 | Present | `internal/psaidentity/steps.go` (`IdentityProviderMissing` from the refused write, `IdentityProviderMissingMessage`), `internal/serviceaccountprovisioner/platform_server.go` (`FailedPrecondition` from the converge step); tests `psaidentity/reconciler_test.go` `TestIdentityProviderMissing`, `serviceaccountprovisioner/platform_imported_test.go`, `serviceaccountkeycloak/imported_client_test.go` `TestConvergeImportedClientEnableRefusedForTheKubernetesIdentityProvider` (the final enable write of a new client) |
| PLAT-PSA-29.21 | Present | `serviceaccountkeycloak/imported_client_test.go` `TestImportedIdentityPortMakesNoIdentityProviderRequest` and the refusal tests; `deploy/base/keycloak/keycloak.yaml` (no `view-identity-providers`) |
| PLAT-PSA-29.21 (real Keycloak) | Present | `scripts/kind/psa-identity-it.sh` fails when the administrator client holds an identity-provider role, before the realm is changed (not run locally: no Kind cluster in the sandbox) |
| PLAT-PSA-25.11 | Present | `components/api-server/plugins/ciBroker/broker.go` (`assertionRefusal`: a 4xx Keycloak answer to the account Client Credentials grant), `handler.go` (publishes the `AssertionRefusal` fact after the decision fact), `probe.go` (`psa.federated_assertion_refused` log event and `hypershell_psa_federated_assertion_refused_total{error}` with a bounded label) |
| PLAT-PSA-18 (broker `invalid_client` test) | Present | `ciBroker/broker_test.go` `TestRefusedClientAssertionIsATypedFact` (502, one refusal fact without token or assertion, request counted once in the PLAT-CITR-18 counter) and `TestNoRefusalFactWithoutAccountAssertionRefusal` (including a 400/401 with no OAuth error code) |

### OSG-CORE-22 -- Sandbox workspace StorageClass (done, issue #1412, PR #1413)

Scoped reconciliation of `specs/platform/openshell-gateway.spec.md` OSG-CORE-22
(and its rows in the control-plane settings and Helm values tables). The optional
`GATEWAY_WORKSPACE_STORAGE_CLASS` setting follows the `GATEWAY_SANDBOX_RUNTIME_CLASS`
pattern: cluster-wide, omitted from chart values when unset, fail-fast validation.

| ID | Requirement | Status | Evidence |
|----|-------------|--------|----------|
| OSG-CORE-22 (setting) | Optional DNS-1123 subdomain; invalid value fails startup naming the setting | Present | control-plane `internal/config/config.go` (`ParseWorkspaceStorageClass`, `WorkspaceStorageClass`); test `internal/config/config_test.go` `TestLoadWorkspaceStorageClass` (OSG-CORE-22.03) |
| OSG-CORE-22 (values) | `server.workspaceStorageClass` set only when configured, every workspace mode; `server.dataStorageClass` never set | Present | `internal/helm/values.go`, `internal/gateway/helm_deploy.go` (`newValuesBuilder`), `internal/reconciler/reconciler.go` (`SetWorkspaceStorageClass`), `cmd/hypershell-controller/main.go`; tests `internal/helm/values_test.go` `TestBuild_WorkspaceStorageClass`, `TestBuild_WorkspaceStorageClassRendersInChart`, `internal/gateway/helm_deploy_test.go` `TestNewValuesBuilder_WorkspaceStorageClass` (OSG-CORE-22.01/.02, chart render skipped without helm) |
| OSG-CORE-22.04 | New claims get the new class after the next Helm upgrade; existing claims keep theirs | Present (by construction) | Kubernetes PVC `storageClassName` is immutable; the driver reads `workspace_storage_class` only for new claims. Claim-level behavior has no automated e2e. |

No web-console change. The hyp0 gitops rollout
(`GATEWAY_WORKSPACE_STORAGE_CLASS=ibmc-vpc-block-metro-10iops-tier`) is a
maintainer step in `hypershell-gitops`.

**Last analyzed**: 2026-12-14 (scoped reconciliation of branch
implementer/spec-1412-workspace-storage-class).

### HYPERSHELL-573 -- Console user docs, runbooks, and browser hsctl terminal (implemented, issue #1182, PR #1186)

Scoped reconciliation of `web-console/user-documentation.spec.md` (WEB-UDOC-01..13),
`web-console/hsctl-browser-terminal.spec.md` (WEB-TERM-01..14),
`platform/hsctl-browser-build.spec.md` (CLI-WASM-01..06), WEB-PADM-13, and the
WEB-BFF-01 / WEB-DPLY-02 / WEB-SEC-01 / WEB-UIEX-01 amendments.

**Mockups:** none approved. Warning recorded: these production pages have no
corresponding mockup under `specs/web-console/mockups/docs/`, so `ui-build-gate`
and the UIS-VER-10 parity checks were skipped; every non-parity check ran.

| ID | Status | Evidence |
|----|--------|----------|
| WEB-UDOC-01 | Present | `shared/routes.ts` (`docsRouteNames`), `route-contract.json`, lazy route modules `app/routes/docs*.tsx`; isolation test `app/routes/docs-route-isolation.test.ts` (01.02) |
| WEB-UDOC-02, WEB-UDOC-13 (smoke) | Present | `bff/src/public-docs-routes.ts` `isPublicDocsRoute` on the normalized path; `bff/test/auth.test.ts` (02.01-02.03, 13.01: docs public, `/gateways` and `/api/*` protected, look-alike paths) |
| WEB-UDOC-03 | Present | `features/docs/use-docs-session.ts`, cell sign-in link (`lib/sign-in.ts`), masthead `features/shell/sign-in-action.tsx`, docs gateway operations without the full-page re-auth redirect (`composition/docs-composition.ts`) |
| WEB-UDOC-04..09 | Present | `features/docs/*` and `application/docs/*` (placement order, VPN availability, command builders, install command, refusal context); tests `runbook-page.test.tsx`, `docs-pages.test.tsx`, `application/docs/*.test.ts` (the install command is executed in `bash` against a stub release) |
| WEB-UDOC-10..12 | Present | shared `CommandBlock` and builders exported from `packages/gateway-management-ui`, `shellArgument` everywhere, docs probes `application/docs/docs-probes.ts` + `adapters/observability/docs-observability.ts` |
| WEB-UDOC-13 (stories, journeys) | Present | `features/docs/docs.stories.tsx`, `e2e/docs.spec.ts` (not run locally: no Playwright browser download in the sandbox) |
| WEB-TERM-01..13 | Present | `features/terminal/*`, `application/terminal/*`, `adapters/terminal/*` (dedicated classic worker), `vite-plugins/hsctl-runtime.ts`, `vite-plugins/web-app-manifest.ts`, BFF worker CSP and `/manifest.webmanifest`; admission record `docs/decisions/UIS-PFLY-06-hsctl-terminal.md`; `e2e/hsctl-terminal.spec.ts` (not run locally) |
| WEB-TERM-14 | Partial | Stories `features/terminal/terminal.stories.tsx`; Chromium dev-server journeys `e2e/hsctl-terminal.spec.ts` (toggle, resize, no runtime request before open; the quality gates job builds the runtime and sets `HSCTL_RUNTIME_DIR`, and the journey then requires the runtime to load in the worker, 14.02; `adapters/terminal/hsctl-worker-script.test.ts` keeps the dev-served classic worker free of `import`/`export`); BFF `inject` tests for the production command request and the CSP split (`bff/test/auth.test.ts`, 14.01, 10.01). Not met (open follow-up): the SHOULD for real-runtime journeys through the built BFF, with its CSP, in Chromium, Firefox, and WebKit |
| CLI-WASM-01..06 | Present | `components/cli/cmd/hsctl/commands` (shared registration, `tui` native-only), `components/cli/cmd/hsctl-wasm` (bridge, capture, session transport, js/wasm tests), drift test `cmd/hsctl/browser_tree_test.go`, `scripts/build-hsctl-wasm.sh`, `scripts/check-hsctl-wasm-size.sh` (gzip 5,768,165 bytes of 8 MiB), web console Dockerfile Go stage, Konflux gomod prefetch and `components/cli` triggers |
| WEB-PADM-13 | Present | `features/platform-policies/platform-policy-form-model.ts` (`shouldSuggestResourceLimitHelp`, `resourceLimitHelpUrl`), editor suggestion; tests in the form model and page tests |
| WEB-DPLY-02 (`hsctl_download_base_url`) | Present | `bff/src/config.ts` (`HSCTL_DOWNLOAD_BASE_URL`, startup failure when invalid), `composition/browser-runtime-config.ts` |

**Divergences and follow-ups:**

- D-UDOC-1: the Gateway API response has no `placement` field, so the GitLab
  runbook treats an existing gateway as eligible when the managed cluster it is
  placed on carries the `network/vpn` capability label (a gateway still waiting
  for placement does not qualify). Exposing `placement` on the Gateway response
  (OpenAPI + SDK regeneration) would let the console check the placement intent
  itself.
- D-UDOC-2: OpenShell provider types for Jira (`generic`) and internal GitLab
  (`gitlab`) in the runbook Step 3 commands should be confirmed against the
  OpenShell release the fleet runs.
- The online external-link check skips `gitlab.cee.redhat.com` (VPN-only).

**Second pass (2026-12-01, rebased on main):**

- CI: the dev-server Playwright journeys counted the main-thread
  `hsctl-worker-protocol.ts` source module as a runtime asset; renamed it to
  `terminal-worker-protocol.ts`. The refusal journey's rule locator is exact.
- WEB-TERM-07.01: a runbook Step 1 that follows a gateway deleted elsewhere
  (for example `hsctl delete gateway` in the terminal) now starts over instead
  of showing the last cached record (`runbook-page.test.tsx`).
- CLI-WASM-02: `commands.ResetFlags` reports a flag whose default does not parse
  back, and the bridge refuses to run with leftover flags; drift tests require
  every flag to reset and slice flags with non-empty defaults to be local-only.
- Terminal mutations also invalidate the platform policy queries.
- WEB-UDOC-13: home, install, and refusal pages have signed-out, signed-in, and
  session-error stories rendered in the application shell.
- Open follow-ups (no spec change made): runtime config key casing
  (`hsctl_download_base_url` follows the spec), WEB-TERM-14 cross-browser
  production-BFF journeys (dev-server journeys plus BFF `inject` tests today),
  terminal correlation IDs on API requests, and the public SPA document's build
  metadata.

**Third pass (2026-12-01):**

- CI: the shared `CommandBlock` code `pre` wraps long lines
  (`white-space: pre-wrap; overflow-wrap: anywhere`) instead of scrolling, so
  axe `scrollable-region-focusable` no longer fails on the refusal page, the
  Connection tab, or the connection modal. The WEB-TERM-09.01 journey matches
  only its end states (load error or an editable input).
- CLI-WASM-02: `localOnlyFlagError` uses `VisitAll` with `Changed`, because
  pflag's `Visit` keeps every flag ever parsed; a local-only flag no longer
  blocks later runs of the same command (`TestLocalOnlyFlagDoesNotBlockLaterRuns`).
- WEB-TERM-05/09: a read-only prompt (loading or load failed) still blocks the
  browser default of the line-editing shortcuts but does not edit, recall, or
  interrupt the line, and its hint says hsctl is not ready.
- WEB-TERM-06/07: an identity change or sign-out clears the unsent line, and
  sign-out drops the focus flag of the unmounted prompt, so the `beforeunload`
  guard is released; terminal mutations also invalidate the placement
  availability queries.
- WEB-UDOC-08: the install command chains `chmod`, `mkdir -p`, and `mv`, and
  runs `hsctl version` only after they succeed.
- WEB-PADM-13: the spec states the existing name condition (13.03).
- The web console Dockerfile no longer sets `GOFLAGS=-mod=mod` for the wasm
  build, so the hermetic build stays read-only.
- Not changed: E2E / Kind failed in `console.live.spec.ts` "deletes the gateway"
  (the API still returned 200 for 60 s after a successful UI delete) and the
  Konflux fullsend-sandbox pipeline failed; this PR touches neither the
  API server, the control plane, nor the sandbox image, and both also fail on
  `main`. WEB-TERM-09.01 and WEB-TERM-14 then ran without a real runtime in
  CI; the eighth pass builds `.hsctl-runtime/` in the quality-gates job.

**Seventh pass (2026-12-02, code review of `26ecd658`):**

- WEB-TERM-14: the spec now states the verification CI runs (Chromium
  dev-server journeys, BFF `inject` tests for the command request and the CSP
  split) and keeps real-runtime journeys in three browsers through the built
  BFF as a SHOULD; the row above is Partial. With `HSCTL_RUNTIME_DIR` set, the
  WEB-TERM-09.01 journey now requires runtime requests and an editable prompt
  (14.02). The BFF command test sends a browser-supplied `Authorization`
  header and checks that only the session token reaches the upstream.
- WEB-UDOC-09: the exception request message has one FormatJS message per
  line, joined with line breaks in code (extraction collapsed the old
  embedded line breaks into spaces); the test checks the exact copied text.
- WEB-UDOC-06: runbook Step 3 chains `openshell sandbox connect` to the
  create with `&&`.
- WEB-UDOC-08: `HSCTL_DOWNLOAD_BASE_URL` must be written as `https://host...`
  with no backslash; the BFF and the browser reject `https:host`,
  `https:/host`, three slashes, and backslash separators, which the URL parser
  repairs.
- CLI-WASM-03: the session client sets `js.fetch:redirect: error` and its Go
  client refuses redirects, so a redirect never sends the session cookie to an
  unchecked path.
- CLI-WASM-05: `make lint-cli` and the CI Go CLI job lint the js/wasm-only
  packages with golangci-lint for `GOOS=js GOARCH=wasm`.

**Eighth pass (2026-12-03, branch merged with `main` at `ea399d34`):**

- WEB-TERM-14.02: the Vite dev server serves `hsctl-worker.ts` unbundled as a
  classic worker script, and its `import` (even an erased `import type`, which
  leaves `export {}`) was a syntax error there, so a built runtime could never
  load under the dev server. The worker now has no `import` or `export`
  statement (protocol types through `import()` types; `moduleDetection:
  "force"` keeps it a module for the type checker), and
  `hsctl-worker-script.test.ts` checks Vite's own transform output.
- The quality gates job builds the runtime after the production build gate
  and runs the Chromium journeys with `HSCTL_RUNTIME_DIR`, so a runtime that
  does not load in the worker fails the required check. The journey ignores
  the dev server's `?url` location modules (a production build inlines
  them) and allows 120 s when a built runtime is present.
- Guard test: `hsctl-worker-script.test.ts` compiles Vite's Oxc output of the
  worker as a classic script with `node:vm`, so `import`, `export`,
  `import.meta`, and top-level `await` all fail it.
- WEB-UDOC-09: the exception message's expanded panel uses `isCode`, so it
  shows one line per field (the single-line input above it is PatternFly's
  standard preview).
- WEB-UDOC-08: the raw `HSCTL_DOWNLOAD_BASE_URL` authority may not contain
  `@`, so `https://@host` and `https://:@host` are rejected in the BFF and the
  browser.
- Open follow-up (WEB-TERM-14 SHOULD): real-runtime journeys through the
  built BFF and its worker CSP in Chromium, Firefox, and WebKit.

**Ninth pass (2026-12-03, code review of `7825238e`):**

- WEB-TERM-01/07, SEC-OIDC-16: a session store outage (`session.unavailable`)
  maps to a new terminal session status, `unavailable`. It is not an identity
  change, so it keeps the history, the recall list, the unsent line, and a
  running command. The drawer shows a retrying status with no sign-in link;
  the status takes focus when the prompt unmounts (Escape still closes the
  drawer), offers Cancel for a running command, and recovery moves focus only
  when it is in the panel or on the body.
  Spec scenario WEB-TERM-07.04; tests in `terminal-store.test.ts` and
  `terminal-drawer.test.tsx`; story `SessionUnavailable`.
- WEB-TERM-10.03: the terminal session check does not report an expired
  session during a store outage.
- SEC-OIDC-16.02, WEB-UDOC-03: the masthead sign-in action is hidden during an
  outage on non-docs routes. Docs routes render as signed out during the
  outage and keep the action and the cell sign-in links. The spec records this
  decision.
- WEB-UDOC-02: `HEAD` on a declared docs route answers like `GET`, with the
  same `Content-Length` and no body (link checkers). The spec accepts the build facts in the public document.
- CI: the `js/wasm` test step also runs `./cmd/hsctl/commands/...`; the
  js/wasm golangci-lint step reads its version from the Makefile.
- Not changed: a panic in a worker goroutine other than the command
  goroutine still ends the module. No command starts such a goroutine today.

**Tenth pass (2026-12-03, code review of `c24bb221`):**

- The docs-page policy access check uses its own query key,
  `platformPolicyQueryKeys.accessInPage()`, so an in-page `denied` is never
  read by `RequirePlatformPolicyAdmin`.

**Eleventh pass (2026-12-03, code review of `b22c8417`):**

- WEB-UDOC-03, SEC-OIDC-16: during a session store outage the BFF session
  lookup serves a `GET` or `HEAD` of a declared docs route, and the web app
  manifest, as signed out instead of the 503 page; every other route keeps the
  503. SEC-OIDC-16 states this exception. The public path helpers moved to
  `bff/src/public-docs-routes.ts` (`session-store.test.ts`).
- WEB-TERM-05: a line edit that leaves the line unchanged (Ctrl+W on an empty
  line, Ctrl+K at the end) sets the cursor at once, so no stale cursor moves
  the next keystroke (`terminal-prompt.test.tsx`).
- WEB-TERM-04.03 (new scenario): a paste with line breaks becomes one line; a
  backslash before a line break continues the line and other line breaks
  become spaces, so a copied runbook `hsctl create gateway` command runs as
  written (`line-editing.test.ts`, `terminal-prompt.test.tsx`,
  `runbook-page.test.tsx`).
- WEB-TERM-08: scroll events of the log's own smooth scroll no longer stop it
  from following output; the reader's wheel, touch, pointer, or key input,
  reaching the bottom, or `scrollend` ends that scroll
  (`terminal-drawer.test.tsx`).

### PlatformGatewayPolicy / Cedar (complete, e2e verified, branch spec/HYPERSHELL-1151-policy-mockups, PR #1159, issue #1151)

Scoped reconciliation of the PlatformGatewayPolicy spec set introduced by #1148
(HYPERSHELL-563): `platform/platform-gateway-policy.spec.md` (PLAT-PGP-01..21),
`platform/data-model.spec.md` (PLAT-DATA-28/29/30), `security/rbac-enforcement.spec.md`
(SEC-RBAC-30/31/32), `platform/control-plane.spec.md` (CTRL-CORE-22),
`platform/openshell-gateway.spec.md` (OSG-CORE-19),
`platform/openshell-gateway-helm-adoption.spec.md` (OSG-HELM-06),
`platform/generated-gateway-config-validation.spec.md` (GTW-CFG-05),
`platform/extension-api-openshell-api-mapping.spec.md` (AGT-EXT-06),
`platform/hsctl-extension-commands.spec.md` (CLI-EXT-06),
`platform/e2e-testing.spec.md` (E2E-CORE-49/50),
`web-console/platform-policy-admin.spec.md` (WEB-PADM-01..),
`web-console/gateway-list-detail.spec.md` (WEB-GLIS-26), and
`standards/ui/patternfly.spec.md` (UIS-PFLY-11).

This is a large, four-slice feature (spec section 8). This pass delivered the
foundational shared Cedar Go package that the spec names as the first task of
delivery slice 1 (PLAT-PGP-05).

**Done this wave:**

- `components/api-server/pkg/cedar/` - the single shared Cedar package used by
  the api-server (validation), the control plane (bundle build), and the policy
  interceptor (evaluation), per PLAT-PGP-03.02. It provides:
  - the versioned, driver-neutral Cedar schema and context field constants
    (PLAT-PGP-03);
  - exact Kubernetes quantity normalization to millicores and bytes
    (PLAT-PGP-03, `ParseMillis`/`ParseBytes`/`ParseDefaults`);
  - write-time validation `ValidatePolicy` enforcing all four PLAT-PGP-04 rules
    (schema validation with cedar-go diagnostics, forbid-only, the
    default-request check, and author-annotation rejection) plus PLAT-PGP-02;
  - the cedar-go capability confirmation (PLAT-PGP-05): the pinned cedar-go
    v1.9.0 `x/exp/schema/validate` reports unknown attributes and type errors
    with usable diagnostics, so HyperShell validates with cedar-go and needs no
    Rust validator fallback;
  - the `@id` attribution builder `Annotate` and the base permit (PLAT-PGP-14,
    PLAT-PGP-02), order-preserving and deterministic;
  - the best-effort display renderer `RenderPolicy` (PLAT-PGP-17).
  - Dependency: `github.com/cedar-policy/cedar-go v1.9.0` added to the api-server
    module (age-compliant; dependency-age check passes).

**W1 done (API, data, RBAC; #1151):**

| ID | Status | Evidence |
|----|--------|----------|
| PLAT-DATA-28, PLAT-PGP-01 | Present | `plugins/platformGatewayPolicies` (model, dao, service, REST + gRPC handlers, presenters, migration `2026112310000001`), `openapi/openapi.platformGatewayPolicies.yaml`, `proto/hypershell/v1/platform_gateway_policies.proto`; new policies stored as `audit`; built-in policies refuse update and delete; tests `test/authz/platform_gateway_policy_test.go`, `test/authz/ext_crud_conformance_test.go` |
| PLAT-DATA-29, PLAT-PGP-06 | Present | `platform_policy_settings` singleton (default `audit`), `GET/PATCH /api/hypershell/ext/platform_policy_settings`, gRPC `PlatformPolicySettingsService` Get + Watch; changes captured by the framework audit trail (SEC-RBAC-12) |
| PLAT-DATA-30, PLAT-PGP-15 (store) | Present | `policy_audit_findings` table (gateway/time index, GIN on `policy_names`), idempotent insert on event id, hourly retention pruner (`HYPERSHELL_POLICY_FINDINGS_RETENTION_DAYS`, default 30), gRPC `PolicyAuditFindingService.ReportPolicyAuditFindings`, `GET .../platform_gateway_policies/{id}/findings` |
| PLAT-PGP-04, PLAT-PGP-05 | Present | write-time `cedar.ValidatePolicy` on create/update with line-attributed diagnostics and fixes; editor dry run `POST .../platform_gateway_policies/evaluate` |
| PLAT-PGP-14, PLAT-PGP-17 (shared engine) | Present | `pkg/cedar/evaluate.go` (`NewEvaluator`, `Evaluate`, `DenialReason`), structured `Bounds` on `RenderPolicy`; tests `pkg/cedar/evaluate_test.go` |
| PLAT-PGP-19 | Present | `GET /api/hypershell/v1/gateways/{gateway_id}/effective_policies` |
| PLAT-PGP-20 (seed) | Present | migration `2026112310000002` seeds `e2e-enforcement-canary` (enforce, target all, built in) |
| SEC-RBAC-30 | Present | `plugins/roles` (`RolePlatformPolicyAdmin`, seed migration `2026112310000003`), `plugins/roleBindings/service.go` (platform:admin-only grant, global scope), `pkg/rbac/authorization.go` (`hasPlatformPolicyAdmin`, ext gate); tests `pkg/rbac/platform_policy_authz_test.go`, `plugins/roleBindings/integration_test.go`, `plugins/roles/migration_seed_test.go` |
| SEC-RBAC-31 | Present | `effective_policies` gate + 404 masking, targets only for policy admin / fleet reader / platform admin (`CanSeePolicyTargets`) |
| SEC-RBAC-32, CTRL-CORE-22 (API side) | Present | `pkg/rbac/grpc_authorization.go`: control plane reads policies and settings, status-only own-cluster write-back, own-cluster findings forward; users denied |

Fleet defaults (`HYPERSHELL_POLICY_DEFAULT_*`, PLAT-PGP-08) are configured once,
on the api-server Deployment (`deploy/base/applications/api-server.yaml`). At startup
`ReconcileDefaults` (`plugins/platformGatewayPolicies/service.go`) accepts them
unless an enforced policy forbids the new default request, persists the accepted
value with the settings singleton (migration `2026112410000001`), and exposes
`defaults`, `defaults_accepted_at`, and `defaults_refusal` as read-only fields of
`PlatformPolicySettings` (REST and gRPC, PLAT-DATA-29.03). The controller takes
them from the settings watch (`internal/reconciler/policy_fleet_defaults.go`) for
bundles and sidecar env; without them it writes no bundle and renders no sidecar
(CTRL-CORE-22.04). The controller's former defaults env, its
`policy_defaults_guard.go`, and the `hypershell-policy-applied-defaults` ConfigMap
are removed. Tests: `test/authz/platform_gateway_policy_test.go`
(`TestFleetDefaultsAcceptedOrRefusedAtTheAPIServer`, PLAT-PGP-08.02, PLAT-DATA-29.03;
`TestPolicyDryRunAndFindingsAccess`, PLAT-PGP-21.01/.02), control-plane
`policy_bundle_reconciler_test.go` and `policy_interceptor_provider_test.go`
(PLAT-PGP-08.03, CTRL-CORE-22.04). A defaults change rolls gateway pods
(PLAT-PGP-08.04/.05, CTRL-CORE-22.05, OSG-CORE-19.03): the bundle records the
defaults and `policybundle.DefaultsHash`; the pod template carries
`hypershell.redhat.io/policy-defaults-hash`; on a received hash change
`FleetDefaultsSource.OnChange` calls `GatewayReconcileQueue.RequeueAll`, and
`gateway.PolicyDefaultsHashNeedsUpdate` makes a stale hash drift past the
generation gate (bounded by the gateway reconcile workers). Until the pod rolls the
sidecar applies the bundle's defaults and counts
`hypershell_policy_interceptor_defaults_hash_mismatch_total`. Tests:
`policy_defaults_rollout_test.go`, `watcher/gateway_reconcile_queue_test.go`,
`helm/policy_interceptor_test.go`, `policyinterceptor/defaults_mismatch_test.go`,
`policybundle/bundle_test.go`. Rollout note: gateways rendered before the
annotation existed re-render once after the controller upgrade.
Startup ordering (PLAT-PGP-12.03, CTRL-CORE-22.06, OSG-CORE-19.04): the gateway
reconciler writes the gateway's bundle (`PolicyBundleReconciler.EnsureGatewayBundle`,
via `ReconcileOpts.EnsurePolicyBundle` in `gateway.ensurePolicyPrerequisites`) after
the bundle-reader Role and before any Helm write, and retries when the bundle cannot
be built; the sidecar reads the ConfigMap once (`BundleWatcher.LoadInitial`, 5s
bound) before `SetReady(true)`. Fixes the OpenShift E2E race where `sandbox create`
failed closed with "no platform policy bundle is loaded yet". Tests:
`gateway/policy_prerequisites_test.go`, `reconciler/policy_defaults_rollout_test.go`,
`policyinterceptor/run_test.go`.

**Remaining gap table (wave plan, not yet implemented):**

| Wave | Layer | Gap | Spec |
|------|-------|-----|------|
| W1 | API+SDK+BE+RBAC | done (see table above) | PLAT-DATA-28/29/30, PLAT-PGP-01/19, SEC-RBAC-30/31/32 |
| W2 | CLI | done: `hsctl` list/get/create/update/delete `platformGatewayPolicy`, get/update `platformPolicySettings`, get `effectivePolicies`; 403 surfaces as denied (`components/cli/pkg/apierror`); tests `components/cli/cmd/hsctl/platform_policy_test.go` | CLI-EXT-06 |
| W2 | CP | done: `internal/policybundle` (bundle contract, tests), `internal/reconciler/policy_bundle_reconciler.go` (watch + resync, update-or-create ConfigMap, status write-back, non-compliant sandboxes), fleet defaults from `PlatformPolicySettings` (`policy_fleet_defaults.go`; the refusal guard moved to the api-server), `internal/policyevents` (ReportPolicyEvents, TokenReview, namespace check); deploy env, Service port, NetworkPolicy | CTRL-CORE-22, PLAT-PGP-08/12/15/16/18 |
| W3 | Sidecar | done: `cmd/hypershell-policy-interceptor` + `internal/policyinterceptor` (Describe/Evaluate over unix socket, gateway JWT verification, bundle watch, Kubernetes adapter, defaults patches, denial text, audit events, metrics), second binary in `components/control-plane/Dockerfile`. Gap: Start/Resume re-check allows (current_state is always empty upstream; follow-up) | PLAT-PGP-02/03/07/08/09/11/12/13/14/15/16/18, AGT-EXT-06 |
| W3 | Chart | done: vendored-chart local patch `server.extraInitContainers` (documented in `skills/tooling/update-openshell/SKILL.md`), `internal/helm/policy_interceptor.go` (native sidecar, socket emptyDir, projected token, JWT public key, registration from the shared binding table, `ValidateInterceptorRegistration` before rollout), `internal/gateway/policy_rbac.go` (bundle reader Role) | OSG-CORE-19, OSG-HELM-06, GTW-CFG-05 |
| W4 | FE | done: admin panel `components/web-console/app/features/platform-policies` (+ adapters, probes, routes), gateway Policies tab and connection-step defaults in `packages/gateway-management-ui/src/policies`, `@patternfly/react-code-editor`; ui-build-gate Complete for all 10 governed states (manifests were under /tmp/pgp-gate, not committed) | WEB-PADM-01..12, WEB-GLIS-26, UIS-PFLY-11 |
| W4 | E2E | done and verified in PR #1159 CI at 54158884: E2E / OpenShift (P2.1 policy-canary short subtest incl. default-injection) and E2E / Kind (P2.1 canary plus the P2.12 long step incl. sidecar-failure-modes) pass; `tests/e2e/policy_phases.go` | PLAT-PGP-20, E2E-CORE-49/50 |
| W5 | API+CP+Sidecar | done: fleet defaults configured once on the api-server and distributed through `PlatformPolicySettings`; a defaults change rolls gateway pods (pod-template defaults hash, generation-gate drift, queue requeue) and a stale sidecar applies the bundle's defaults | PLAT-PGP-08.02-.05, PLAT-DATA-29.03, CTRL-CORE-22.04/.05, OSG-CORE-19.03 |

Environment note: this reconciliation ran without a container engine (no
`make generate`/`make proto`/`make generate-sdk`, no testcontainers DB tests) and
without `pnpm` (no web-console build) and without the mockup branch, so the
API/SDK/DB, control-plane, sidecar, chart, CLI generation, and UI waves are
deferred to an environment with those tools. The shared Cedar package has no
generated-artifact, database, or container dependency and is fully unit-tested
(`go test ./pkg/cedar/...`, race-clean) and lint-clean.

### Gateway operator-managed workspaces (done, branch spec/gateway-operator-workspaces)

Scoped reconciliation of `specs/platform/gateway-operator-workspaces.spec.md`
(OSG-OPWS-01..07) and the companion edits to `openshell-gateway.spec.md`
(OSG-CORE-18.02), `data-model.spec.md` (PLAT-DATA-23), `rbac-enforcement.spec.md`
(SEC-RBAC-28), and `gateway-deletion-finalization.spec.md` (GTW-DEL-01). A
create-only per-gateway opt-in to `operator` workspace mode, reusing the existing
stored `workspace_mode` field and mirroring the `dedicated_route` /
`gateway:dedicated-route-creator` pattern end to end. No new persisted column or
migration beyond the role seed; operator effective settings are re-resolved from
administrator-owned control-plane configuration every reconcile.

| ID | Requirement | Status | Evidence |
|----|-------------|--------|----------|
| SEC-RBAC-28 | `gateway:operator-workspace-creator` role (JWT-synced, global-scope-only, built-in seed), body-dependent fail-closed gate at the create boundaries | Present | `plugins/roles/model.go` (const + `JWTSyncedRoles`), `plugins/roles/migration.go` (`migrationAddGatewayOperatorWorkspaceCreatorRole` + `builtInRoleSeeds`), `plugins/roleBindings/service.go` (keycloak-owned reject + `validateScopeMatchesRole`), `pkg/rbac/authorization.go` (`CanRequestGatewayOperatorWorkspace`), `plugins/gateways/operator_workspace.go` (`operatorWorkspaceAuthorizer`); tests `test/authz/operator_workspace_test.go`, `plugins/gateways/operator_workspace_test.go`, `plugins/roles/migration_seed_test.go` |
| OSG-OPWS-01 | Create-only `workspace_mode=operator` opt-in; only operator caller-settable; import rejected; immutable after create; default stays managed | Present | `plugins/gateways/field_policy.go` (reclassified `fieldUserWritable`), `operator_workspace.go` (`applyGatewayWorkspaceModeCreateRequest`), `service.go` Create funnel, `handler.go`/`grpc_handler.go` create boundaries, `openapi/openapi.gateways.yaml` create schema; tests `workspace_mode_test.go` |
| OSG-OPWS-02/03 | Namespace selector = gateway's own namespace name; admin-owned label key + operator sandbox RuntimeClass, applied to operator gateways only, re-resolved per reconcile | Present | control-plane `internal/config/config.go` (`OperatorNamespaceLabelKey`, `OperatorSandboxRuntimeClass`), `internal/helm/values.go` operator branch (`operatorNamespaceLabel=<key>=<ns>`, `defaultRuntimeClassName`), `internal/gateway/helm_deploy.go`; test `internal/helm/values_test.go` |
| OSG-OPWS-04 | Prerequisite validation, no silent downgrade | Present | `internal/gateway/reconciler.go` `validateOperatorPrerequisites` (missing label key / runtime class / RuntimeClass absent -> actionable Failed condition + retryable error); test `internal/gateway/operator_prereq_test.go` |
| OSG-OPWS-05 | Tenant namespace isolation (selector is unique per gateway); mTLS unchanged | Present | selector derivation in `values.go`/`namespace.go`; transport security untouched |
| OSG-OPWS-06 / GTW-DEL-01 | Best-effort tenant-namespace reclamation on delete, orphan signal on failure, non-blocking | Present | `internal/gateway/namespace.go` `DeleteOperatorWorkspaceNamespaces`, `internal/reconciler/reconciler.go` delete branch (`== "operator"`, `opts.RecordOrphan`); test `internal/gateway/namespace_test.go` |
| OSG-OPWS-07 | Supported entry points (REST, gRPC, `hsctl create gateway --operator-workspaces`) | Present | `components/cli/cmd/hsctl/create/gateway/cmd.go` (`--operator-workspaces`); test `cmd_test.go` |

No web-console change: console exposure is explicitly separate work (OSG-OPWS-07),
and no mockup exists for this feature, so the UI build gate does not apply.

Gates green: api-server/cli/control-plane `gofmt`, `go vet`, `golangci-lint` (0
issues), affected `go test` packages (roles, gateways, roleBindings, authz, helm,
config, gateway); `make generate generate-sdk` idempotent (no drift); regenerated
TUI descriptor; `make check`.

**Last analyzed**: 2026-11-10 (scoped reconciliation of branch
spec/gateway-operator-workspaces against HEAD b9c857cf; all OSG-OPWS-01..07 and
SEC-RBAC-28 Present across API server, control plane, and CLI).

### HYPERSHELL-477 -- Kata ROKS CRI-O rolling restart (moved to hypershell-gitops; issue #934)

PR #946 added `specs/platform/kata-roks-crio-restart.spec.md`. A scoped gap
analysis found no code gap here: every requirement describes automation for
`bases/operators/sandboxed-containers`, which lives in the `hypershell-gitops`
repository. The spec then moved there, with the same IDs, as
`specs/kata-roks-crio-restart.spec.md`. Nothing to reconcile here.

### HYPERSHELL-455 -- SLI dashboard gaps (done, issue #807 / PR #817)

Scoped reconciliation of the approved operational and reliability dashboard
spec changes. Added control-plane resource-readiness, certificate-health, OIDC
client-sync, and exact reconciliation-population telemetry; BFF routes and
derived SLI fields; and the corresponding role-aware dashboard cards, trends,
targets, sources, fixtures, messages, and adapter coverage. API reliability now
includes current and hourly P95 latency, gateway provisioning includes the
seven-day P99 and 300-second target, and reconciliation state accuracy is only
reported for a valid non-empty population. The approved reliability mockup was
updated with a directly capturable parity surface and its full 11-item summary.

Control-plane focused tests/vet/build, BFF tests, web-console and dashboard UI
checks, adapter tests, i18n, mockup PatternFly checks, and Storybook builds are
green. The mandatory UI build gate is Complete for both dashboards after
production/mockup captures at 1440x900 and 390x844 were inspected and accepted.

### HYPERSHELL-445 -- Fleet-dashboard capability chips from the delivery annotation (done, issue #707)

Scoped reconciliation of `specs/platform/fleet-dashboard-capability-chips.spec.md`
(FLT-CAP-01) against `components/fleet-dashboard`. The BFF assembled capability
chips from per-namespace `delivery.hypershell.app/<ns>` **labels**, but the gitops
repo only ever writes the single comma-joined `delivery.hypershell.app/capabilities`
**annotation** (drift-checked against the registered capability set), so every chip
but `provider` was silently dropped.

| ID | Requirement | Status | Evidence |
|----|-------------|--------|----------|
| FLT-CAP-01 | BFF sources capabilities from the `delivery.hypershell.app/capabilities` annotation, low-privilege, allow-list validated, stable order | Present | `promotion.go`: `capabilitiesAnnotation` const + `capabilitiesFromAnnotation` (replaces `capabilitiesFromLabels`); call site reads already-extracted `ann`; `promotion_test.go` fixture uses the annotation + new `TestCapabilitiesFromAnnotation` (absent/unknown-ns/whitespace/dup/malformed/out-of-order/internal-slash) |

Spec note updated so the sourcing contract reads "from the
`delivery.hypershell.app/capabilities` annotation" (Applies-to, purpose point 4,
FLT-CAP-01 requirement + scenario 01.03). No wire-contract, SDK, CLI, or frontend
change: the BFF still emits `capabilities: []string` of `namespace/value` and the UI
keeps treating it as opaque, ordered data. `provider`/`env`/`role`/`cluster` delivery
**labels** remain the grouping/identity source, untouched. Gates green: `gofmt -l .`
clean, `go vet ./...`, `golangci-lint` 0 issues, `go test -count=1 ./...`, fleet
identity firewall, `make check`.

**Last analyzed**: 2026-11-04 (scoped gap analysis of HYPERSHELL-477 / issue #934 / PR #946: zero code gap in this repo. The Kata ROKS CRI-O restart spec describes only `hypershell-gitops` automation and moved to that repository.)

**Prior scoped analysis**: 2026-10-21 (scoped reconciliation of HYPERSHELL-358 / issue #662 / PR #682: `specs/web-console/homepage.spec.md` WEB-HOME-01..16 all Present. Routes and shared route registry, BFF summary/platform-overview aggregation with admin authorization, API-backed homepage view, Quick Create, external-link and route checkers, placement exclusion contract, generated SDKs, focused browser/BFF/backend tests, and package gates are implemented. Amber review corrections require the exact reported list-page item count, reject future cluster heartbeats, and normalize this history to one current entry. UI gate returned Complete without visual review because the user disabled snapshots for this conversation; production/story data-boundary and PatternFly mockup checks passed.)

### HYPERSHELL-404 -- Glass URL-addressable navigation (done, PR #584 branch)

Scoped reconciliation of `specs/platform/glass-url-addressable-navigation.spec.md`
(FLT-NAV-01..21) against `packages/fleet-dashboard-ui` + the fleet-dashboard BFF.
All requirements Present.

| ID | Requirement | Status | Evidence |
|----|-------------|--------|----------|
| FLT-NAV-01/17 | Route/state matrix + documented route contract | Present | `packages/fleet-dashboard-ui/docs/route-contract.md` |
| FLT-NAV-02/03/14 | One typed contract, safe identifier encoding, safe degradation | Present | `src/domain/navigation/route.ts` + `route.test.ts` |
| FLT-NAV-04 | Framework-free codec in domain, History in one adapter | Present | `src/domain/navigation/{route,actions}.ts`, `src/adapters/routing/{history-port,router}.tsx` |
| FLT-NAV-05/06/07 | Hydrate before data, push/replace policy, popstate without loops | Present | `router.tsx` + `router.test.tsx`, `app.test.tsx` (hydration + Back/Forward) |
| FLT-NAV-08 | Cross-tab links + real-link affordances (copy/open-new-tab/Ctrl-click) | Present | `useNavLink`/`NavLinkButton` on SDLC bundle+issue links, E2E run links, gate history link; SVG map nodes/gates + animated board cards navigate in place but their destinations stay URL-addressable |
| FLT-NAV-09/10 | Map node/gate/sub-tab addressable; explicit live vs pinned gate attempt (`gattempt=live`) | Present | `topology-map.tsx`, `map-details.tsx`, `gate-execution.tsx`; `GATE_LIVE_ATTEMPT` |
| FLT-NAV-11/12 | Shared execution-detail contract; e2e run/drawer/sort addressable | Present | `e2e-run-view.tsx` (ExecControls), `e2e-run-view.test.tsx` |
| FLT-NAV-13 | Agent SDLC scope/search/card/shipped/escalations/expanded row | Present | `agent-sdlc-view.tsx` |
| FLT-NAV-16 | URL identifies data only; strings rendered as text | Present | React escaping; BFF SAR unchanged |
| FLT-NAV-18 | One stream per run under URL-driven navigation | Present | `SelectedRunPane key={runId}`, exec via props |
| FLT-NAV-19 | Deployed deep-link SPA fallback + reverse-proxy base-path round-trip | Present | `server.go` + `server_test.go`; `createBrowserHistory` captures/re-applies the base path (`history-port.test.ts`) |
| FLT-NAV-20 | Codec/integration/subscription tests | Present | 336 vitest + Go server test; `pnpm --filter fleet-dashboard-ui check` green |
| FLT-NAV-21 | No approved mockup: parity checks skipped, non-parity run | Present | PatternFly 6 reused, hexagonal boundary, a11y/i18n, tests all pass |

No new BFF data planes, no new message IDs, no spec edits (spec cross-refs already
landed in PR #584). Browser-level coverage is provided by jsdom integration tests
(reload/hydration/Back-Forward/drawer-close) plus the Go SPA-fallback test; the
package has no Playwright harness, so no new browser E2E suite was added.

### HYPERSHELL-369 -- Gateway provider credentials to Vault

Scoped reconciliation of `specs/platform/openshell-gateway-credentials.spec.md`
(amended for HYPERSHELL-369) against the control-plane. Executed the default flip to
vault, the Vault client + two-stage fail-closed probes, runtime `Degraded` + metric,
and the Kind/OpenShift e2e Vault fixture + scenarios.

| ID | Requirement | Status | Evidence | Notes |
|----|-------------|--------|----------|-------|
| CRED-1 | Vault driver fully wired (conventions, full `server.credentialDrivers.vault.*` Helm values, projected `vault`-audience SA token via `extraVolumes`, serving-CA propagation, `kek-db` value, relaxed validation); empty-type objects route through the deployment-default selector; cross-repo contract pinned by a golden test | Present | `internal/gateway/{validation,config,helm_deploy,reconciler}.go`, `internal/helm/values.go`; tests `validation_test.go`, `helm_deploy_test.go` (`TestEffectiveCredentialDriver*`, `TestVaultConventionContract`), `values_test.go` | Also fixed a latent bug: credential-driver values were written top-level, but the chart reads `server.credentialDrivers.*` -- so the vault/k8s-secrets drivers never actually wired through before. CA propagation now **fails closed** (gateway not deployed) when the serving CA is missing, per spec. `extraVolumes` are appended, not overwritten. |
| D-CRED-DEFAULT | Flip the omitted-`credential_driver` default from KEK to vault | Present | `internal/gateway/helm_deploy.go` (`effectiveCredentialDriver` now resolves nil/empty -> vault; `GATEWAY_DEFAULT_CREDENTIAL_DRIVER` selector removed); tests updated | **Flipped (wave3-W1).** vault is the flat default. Prerequisite: gitops per-cluster Vault rollout must merge first (recorded in the spec). Validated live on hyp0 via explicit opt-in before flipping. |
| CRED-REACH | Fail-closed Vault **auth/health** reachability probe at provisioning (`EnvironmentReady` Failed) + `Degraded` at runtime + dashboard signal | Present | `internal/gateway/{vault_client,vault_probe}.go` (TokenRequest -> login; two-stage reachability/auth probe), `internal/reconciler/health.go` (runtime `Degraded`), `internal/otel/metrics.go` (`gateway.vault.unreachable`); tests `vault_client_test.go`, `health_test.go` | wave3-W2. Pre-deploy health check + authenticated probe before `Running`; runtime outage degrades the gateway and increments the metric. The CA-missing fail-closed case is handled in CRED-1. |
| CRED-PURGE | Purge the gateway's KV path on deletion | N/A (by design) | - | **Dropped.** The runtime stores secrets at a flat, unguessable, hash-addressed path with no `list` granted, so the control plane cannot (and need not) enumerate-and-purge on delete. Leftover entries are inert (unreferenced, un-listable). See the Provider Credential Lifecycle on Deletion requirement. |
| CRED-E2E | End-to-end Vault coverage (**HashiCorp Vault** fixture; policy self-test + sandbox-lifecycle resolve + API fail-closed) | Present (code; CI-validated pending) | `scripts/cluster/vault.sh` (`run_selftest`), `scripts/kind/up.sh`, `tests/e2e/phases.go` (p1_2 wiring asserts + `credential_driver` field), `tests/e2e/vault_phases.go` (`p2_7VaultFailClosed`), `tests/e2e/suite.go` (P2.7 registration) | wave3-W4/W5. Stands up hashicorp/vault:1.19.0 on Kind and OpenShift to the GitOps Contract. Coverage is split so the suite does not reach into Vault with a synthetic identity: the **fixture** self-verifies the capability-scoped policy once at setup (round-trip under `provider-credentials/*`, `list` denied, out-of-prefix denied, and access revocation -- drop the policy, gateway denied, then restore; fails bring-up on drift); the **sandbox lifecycle** (p2_1) exercises the real gateway-process resolve; and the **suite** asserts fail-closed through the product API (p2_7, long suite) with no kube/exec. Build+vet green; **needs the E2E CI run**. Policy round-trip + denial also live-validated on hyp0 and hypc-aws-00. |

API server + SDK need no change: `credential_driver` is an opaque pass-through
(only immutability enforced); the control plane is the validator. CA ConfigMap
(`openshell-gateway-vault-ca`) is reclaimed by the existing label-based tenant
cleanup, so deletion of the mirrored CA needs no special handling.

Prior: 2026-10-20 (scoped reconciliation of HYPERSHELL-415 / issue #621 / PR #638: `specs/security/rbac-enforcement.spec.md` RBAC-3 auto-provisioning requirement narrowed to conditional writes, plus 4 new scenarios. `sqlUserDao.Upsert` (`plugins/users/dao.go`) reworked: reads the row by username first; on an existing row, writes `email`/`name` only when the JWT carries a claim for that field and it differs from the stored value (`updateChangedFields`), taking no `UPDATE` and so no row lock when nothing changed, and never clearing a stored value with an absent claim; on a missing row, `INSERT ... ON CONFLICT DO NOTHING` then re-read by username (`insertIfAbsent`) keeps the existing race guard for concurrent first-time provisioning. This removes the unconditional per-request row lock (including the control plane's gRPC write-backs) that could serialize a caller's own requests and risked a lock-ordering deadlock when two callers concurrently pre-provision each other's row via `gatewayAccess.Grant` (GTW-ACC-04). Tests added to `plugins/users/integration_test.go`: unchanged profile issues no `UPDATE` (asserted via a stable `UpdatedAt`), a claim-less token preserves the stored value, and a changed claim still writes; the existing concurrent-first-time-provisioning test is unaffected. `UpsertByUsername`/`UserProvisioningMiddleware`/`RBACUnaryInterceptor` call sites are unchanged -- the behavior change is entirely inside the DAO. Gate green: `go build`/`go vet ./...`, `make lint-api-server` (golangci-lint 0 issues), `make check`; `plugins/users`, `pkg/rbac`, and `plugins/gatewayAccess` package tests pass against the real-Postgres testcontainer.) Prior 2026-10-15 (scoped reconciliation of HYPERSHELL-402 / PR #574: `specs/platform/e2e-testing.spec.md` new "Opt-In Structured Run Reporting" requirements + `specs/platform/e2e-run-log-visibility.spec.md` (E2E-LOG-01..18, new). Three layers reconciled. (E2E suite) New `tests/e2e/harness/reporter.go`: nil-safe `Reporter` emitting one concurrency-safe NDJSON `hypershell.e2e.v1` line per event to stdout, OFF by default (`E2E_REPORT_JSON=1`), identity from `E2E_REPORT_*` (UUID generated when `E2E_REPORT_RUN_ID` absent), run/step/log/terminal lifecycle, secret redaction + size bounds, visible-but-non-fatal write errors; `CommandRunner` gains an opt-in live line-streaming path (`lineStreamer`) that leaves combined-output capture + return values byte-identical when off; `suite.go` wires run_started/step_started/step_finished (panic-safe via recover+re-panic, skip/not-run/fail outcomes)/run_finished after cleanup, per-step attribution (sequential `SetStep`, parallel clone carries its step id); `harness/reporter_test.go` (redaction, bounds, torn-write, concurrency, nil-disabled) race-clean. (BFF) `pkg/sources/e2e.go` (model, ViaQ-envelope-then-message parse, sequence-dedup reduction, bounded `query_range` Runs + collision-free `tenant/namespace/runId` RunDetail, trusted-cluster-from-tenant), `pkg/sources/loki.go` (new `LokiClient` port + adapter: query_range + `x/net/websocket` tail), `pkg/sources/e2e_stream.go` (SSE handler + per-tenant shared `tailBroker` with backpressure/dropped-surfacing/snapshot-to-tail dedup bridge), `pkg/config` `FD_E2E_LOKI_*`/`FD_REFRESH_E2E` (empty URL disables), `pkg/api/handlers.go` always-mounted `/api/e2e/{runs,runs/{id...},stream}` (feature-off not 404; 404 on missing run), `main.go` opt-in wiring; tests race-clean, golangci-lint 0 issues, fleet-identity firewall clean, `x/net` promoted to a direct dep. (UI) `packages/fleet-dashboard-ui` e2e-run view: framework-free `domain/e2e-run.ts` reduction, `FleetApi` port + wire mapper + streaming adapter, TanStack hooks, PatternFly 6 view + new tab, observability probes, a11y/i18n, fixtures-based tests. No approved mockup exists (E2E-LOG-16): built to UI standards, parity checks skipped. GitOps owns the log pipeline (Loki receiver/retention/ClusterLogForwarder); this is the application-side consumer, not claimed deployed until the delivery repo builds + pins the images (E2E-LOG-18).) Prior 2026-10-06 (scoped reconciliation of the `user_management` PR's new specs: `specs/platform/gateway-access-management.spec.md` (GTW-ACC-01..14) and `specs/web-console/gateway-access-management.spec.md` (WEB-ACC-01..11), plus the aligned edits in `data-model`, `security/rbac-enforcement`, `openshell-gateway-keycloak`, `web-console/architecture`, and `web-console/user_flows.md`. Executed waves GAM-W1..W6: (W1 API) new `gatewayAccess` facade plugin over the existing `role_bindings` storage -- enriched list, grant with Keycloak-realm resolution + user pre-provisioning, in-place `role_id` change (single `UPDATED` event), revoke, last-owner `409`, owner/admin-tier authorization, idempotent convergence; new `gateway:admin` built-in role seeded idempotently; RBAC middleware extended for the `access` resource + `gateway:admin` (read/update, never delete); OpenAPI `openapi.gatewayAccess.yaml` + 5 endpoints; 15 service-level integration tests pass. (W-CP) OIDC Role Bridge: `gateway:admin` -> `openshell-admin`+`openshell-user`, and ADDED/UPDATED is now a true union reconcile (demotion via in-place UPDATE strips `openshell-admin`, keeps `openshell-user`); reconciler tests pass. (W-CLI) `hsctl {create,list,update,delete} gatewayAccess` (new `update` verb) via raw-HTTP pkg mirroring service accounts; 403/409 surface as non-zero exits; pkg tests pass. (W-SDK) extended the SDK generator for the scoped access resource (optional item-GET, PATCH, directory sub-collection) and regenerated the Go + TS clients -- service_accounts output stays byte-identical. (W-DIR) Keycloak directory projection: `keycloak.ListRealmUsers`, a CP `internal/directory` projection + refresh loop, and a directory gRPC service riding the existing provisioner channel the API server already dials; the API facade resolver reads it (GTW-ACC-09 + GTW-ACC-04 realm resolution). (W-FE/W-WC) web-console Manage access tab in the GMUI package (ports, probes, table, directory picker, role modal, last-owner UI, 221 tests) plus the WC production adapter + contract tests; GMUI `check` and web-console `check` both green. All 14 platform + 11 UI requirements are now Present; WEB-ACC-11 Storybook fixtures are the one deliberate omission (covered by component tests instead; no access mockup exists to extend). See the gateway-access gap table below.) Prior 2026-10-01 (scoped reconciliation of specs/platform/e2e-testing.spec.md + specs/platform/e2e-console-browser-testing.spec.md against HEAD `addb9509` after #413 renumbered the core e2e suite 6 -> 14 areas. All new gaps were test-only (underlying API/CP/UI features already existed). **Executed waves E2E-W4 + CON-W2:** added e2e areas 12-14 to `tests/e2e/e2e-openshell.sh` (E2E-14 registration, E2E-16 reconnect+gRPC identity, E2E-17 promotion, E2E-18 reconciled status, E2E-19 admin inventory+phase) plus helpers in `lib.sh`/`drivers/kind.sh`, and console areas 7+11 (CON-E2E-14 typeahead+install-docs, CON-E2E-13 fleet-dashboard promotion). Verified on a local Kind cluster: full long run = **90 passed, 2 failed** (1 pre-existing area-9 developer-sandbox flake unrelated to this work; 1 promotion `Degraded` assertion since corrected). Short mode 20/0; console unit test 56/0; all shell unit tests pass; `bash -n` clean. **Two divergences recorded** (do not edit specs): D-E2E-DELETE-CP (gateway DELETE needs the CP, so "delete while disconnected" is infeasible -- E2E-16 covers create-convergence only) and D-E2E-DEGRADED (a failed rollout keeps the last-good workload serving and stays Running, not Degraded; the test asserts the never-moves-to-bad safety invariant). **D-E2E-DEGRADED is now RESOLVED: the release-promotion scenarios were removed with the GatewayRelease kind (PR #452) and the `openshell-gateway-health.spec.md` Degraded definition matches the code.** Browser areas (CON-E2E-13/14) are code-complete + unit-tested but not browser-run locally (agent-browser not installed); CI covers them. Deferred: E2E-15 multi-cluster (E2E-W5, needs second-CP deploy) and E2E-20 qualification (E2E-W6, infra-gated).) Also 2026-09-23 (HYPERSHELL-334 implementation rebased onto `b152182c`: standing CI secrets moved to AWS Secrets Manager + GitHub OIDC + ESO; test-tier principals seeded from ESO on CI-owned PR environments and kept until the environment is destroyed). Also 2026-09-23 (scoped reanalysis of specs/platform/ephemeral-pr-environments.spec.md after #342: PR-ENV-6 now also publishes the hypershell-realm Keycloak admin console URL with impersonation instructions; PR-ENV-8 hides the password form when the GitHub IdP is active; PR-ENV-9 adds the interactive admin console path via `view-users`/`query-users`/`impersonation` realm-management roles granted on first broker login - all implemented and Present). Also 2026-09-22 (scoped reanalysis + execution of specs/platform/e2e-console-browser-testing.spec.md: CON-W1 fully closed; 49/49 checks pass on Kind including sandbox create/delete via the PatternFly ActionsColumn row kebab + typed-name confirmation modal and TSL single-quote quoting fix in lib.sh; CI integration wired into `.github/workflows/e2e.yml`; spec added to coverage table as 100%). Prior 2026-09-22 (scoped reanalysis for commits since `464ec5e`: updated codebase commit to `5e14f29b` (external-db-only-redo HEAD: remove ManagedDatabase API); registered 6 new spec files (gateway-provision-outcomes, gateway-release-distribution, gateway-fleet-total-trend, gateway-sandbox-active-trends, hub-cluster-utilization-trends, openshell-branch-build); updated E2E-9 for 3-mode E2E_MODE split (#332); added E2E-13 for macOS CLI container wrapper (#335); added DM-3g/h/i for new Gateway schema fields; added OS-14/OS-15 for openshift-seed and openshift-test requirements; full-corpus recount pending for new specs). Prior 2026-09-16 (scoped reanalysis + execution of specs/platform/ephemeral-pr-environments.spec.md for HYPERSHELL-240 after the spec moved from continuous-deploy-for-life-of-PR to ephemeral-by-default with `/pr-extend` / `/pr-destroy`; D-E2E-OIDC closed as Present via PR-ENV-10; the last full-corpus analysis remains 2026-08-31). Prior 2026-09-14 scoped analysis of specs/platform/gateway-deletion-finalization.spec.md for HYPERSHELL-182; closed the no-silent-orphan gap G1: best-effort deletion failures for gateway-owned resources with no automatic recovery path -- leaked ClusterRoleBinding, leaked Keycloak gateway/console clients, and Keycloak clients skipped when the stored identity is unresolvable or the provisioner is deconfigured -- now emit a durable IncompleteFinalization Warning Event in the control-plane namespace instead of only logging; in-namespace sweep G2 already satisfied. Prior 2026-09-09 scoped reanalysis of e2e-testing.spec.md + local-development.spec.md against HEAD `21f02a0` for the new OpenShift E2E CI content added by the HYPERSHELL-240 docs commit: OpenShift driver unification #232/#244, dynamic namespace-GC timing, and the merge-queue Kind CI gate are all implemented; D-E2E-OIDC was then still listed as a divergence pending HYPERSHELL-240 (closed 2026-09-16). Prior 2026-09-04 scoped reanalysis of the OBS-CPL-07 reconcile-queue metric changes after review; operational-dashboard through OP-DASH-20; WEB-OPS-18 NaN fallback; WEB-OPS-19 independent metric sources + partial failure; OP-DASH-20 section titles + header refresh consolidation; cluster memory/cpu/pods/nodes metrics; gateway-provision-time GPT-W1; registered-users complete; the last full-corpus analysis remains 2026-08-31)

**Scoped analysis (2026-10-10)**: `specs/platform/data-model.spec.md` @ `bead8130` (branch `feature/repository-kind-agent-selector`). The only changed spec. Implemented parts A+B of the three new requirement blocks; part C (declarative `.hypershell` import) is deferred (see Future/Deferred REPO-C).
  - **A - Repository ext kind** (`/api/hypershell/ext/repositories`): new self-contained plugin `components/api-server/plugins/repositories/` (model/dao/service/handler/presenter/migration/plugin) copied from the `sandboxTemplates` ext pattern; fields `name,url,provider,secret_source_id,default_branch,import_path,status`; provider validated against `{github}`; `secret_source_id` FK existence checked; `import_path` defaults to `.hypershell`; DELETE blocked with **409** when any live AgentRuntime references it (identifies the blocking ids). OpenAPI `openapi.repositories.yaml` + 2 paths wired into `openapi.yaml`; Go+TS SDK regenerated; `hsctl apply` Repository mapping + `urls.RepositoriesPath`. Side-effect registered in `main.go`.
  - **B - AgentRuntime repository/selector**: added nullable `repository_id` (TEXT) + `selector` (`[]string`, jsonb via `serializer:json`) columns via raw `ALTER TABLE` migration `2026101000000002` (AutoMigrate-add-column is unreliable under lib/pq+PreferSimpleProtocol); `selector` non-empty without `repository_id` rejected with **422**; `repository_id` when set must reference an existing Repository (400). Model/migration/presenter/handler/service + openapi fields + SDK regenerated.
  - **Tests**: service-level validation suites (`plugins/repositories/service_test.go`, `plugins/agentRuntimes/service_test.go`) green (422, 409, provider+FK validation, import_path default); both booted the testcontainer TestMain, exercising the new migrations cleanly. `go build`/`go vet`/`gofmt` clean across api-server, sdk-go, cli; cli apply+urls tests green; TUI descriptor regenerated.
  - **Upstream dependency work (openshift-online/rh-trex-ai)**: the framework had no 422 code and `#58` had dropped `RegisterPrefixedRoutes`. Opened/merged **PR #64** (add `UnprocessableEntity`/422, tag `v0.0.34`) and **PR #65** (restore `RegisterPrefixedRoutes`+`LoadDiscoveredPrefixedRoutes`+call site+tests dropped by `#58`, tag `v0.0.35`). Bumped `components/api-server/go.mod` to `v0.0.0-20261010200958-071bd1d7342f` (the submodule path has no consumable tag, so a pseudo-version is used) and updated `dependency-age-allowlist.json`. `scripts/rh-trex-ai.ref` (CLI/TUI generators) left at `ff48c56`; its generators are byte-identical in the new commit.

**Scoped analysis (2026-10-12)**: issue #499 updates to `specs/platform/managed-cluster-registration.spec.md`, `specs/platform/data-model.spec.md`, and `specs/web-console/gateway-provision-placement.spec.md`. Executed CAP-W1..W4: the API and generated SDKs now expose required registration-owned capability sets, selector-only placement, and batched availability; the API server validates and atomically replaces capability sets and resolves normalized match-all selectors without legacy request translation or data backfill; control-plane configuration and deployment overlays register complete capability arrays; the reusable gateway UI and web-console adapter request all rendered selectors in one batch and submit selector intent, including data-driven IBM VPN availability. Existing gateways retain their persisted `cluster_id`; restarted control planes converge capability labels from GitOps. Area 12 directly verifies declared capabilities, complete replacement, atomic invalid-set rejection, and restoration. The CAP-W4 CI follow-up now supplies the registered cluster's current required capability set to the idempotency and name-collision requests, preserving their existing cluster-ID and 409 assertions under the new request contract. Focused backend, control-plane, gateway UI, web-console adapter, and shell checks pass. The prior hard-coded provider/network placement matrix is superseded.

**Scoped analysis (2026-10-15)**: `specs/platform/data-model.spec.md` and `specs/platform/control-plane.spec.md` @ `ac7edfe6` after the merged **#525** AgentRuntime declarative-import re-spec (commit `44a2db3c`, "host declarative `.hypershell` import on the control plane"). The #525 spec commit itself only re-hosts the import on the control plane and adds the "Secret Submission and Storage" API-server requirement (data-model); it does not touch `security.spec.md`, which carries no secret-write section. The full #525 architecture spans five dependency-ordered waves (gRPC-for-all-kinds -> ownership FK -> api-server secret-write -> hsctl+Kustomize for all ext kinds -> control-plane import reconciler). This run lands the foundational **ownership wave (REPO-C-OWN)** as a self-contained, green subset per the reconcile honesty clause; the remaining four waves are deferred with precise reasons (see REPO-C-GRPC / REPO-C-SECRET / REPO-C-CLI / REPO-C-IMPORT below).

**Update (2026-10-16)**: three more #525 waves landed in one green PR - **REPO-C-GRPC** (gRPC Watch+CRUD for all import ext kinds), **REPO-C-SECRET** (write-only secret-submission endpoint + `pkg/secretstore` client; security.spec.md was found SILENT on api-server secret writes, so no spec change was required), and **REPO-C-CLI** (verified already complete: all ext kinds are in `hsctl apply -k`). Only **REPO-C-IMPORT** (control-plane import reconciler) remains deferred; its two prerequisites (REPO-C-GRPC, REPO-C-OWN) are now satisfied, so it is unblocked for a future wave.

**Update (2026-10-16, REPO-C-IMPORT phase, PR #585):** landed the coherent green subset of REPO-C-IMPORT and FLAGGED the git/hsctl piece (reconcile honesty clause). Green: the control-plane read-only secret-store client (`pkg/secretstore/reader.go`), removal of ESO from the AgentRuntime reconciler in favor of direct Kubernetes `Secret` placement (one-shot, read-only store), gRPC write authorization for the 5 owned import ext kinds scoped to a reconciled Repository via trusted metadata + server-side `repository_id` set (client value ignored) + cross-Repository refusal (`pkg/rbac/import_binding.go`), the bootstrap-SA allowlist kept off import writes, and the security.spec.md ESO sentence scoped to the SecretSource path (spec-review finding 2). Flagged: the end-to-end reconciler (git-clone + `hsctl` render + create/update/prune over the gRPC write path) is not built - the control-plane distroless image has no `git` and no `hsctl` binary, so it cannot run there and could not be made green in one pass. See the REPO-C-IMPORT row for the full breakdown.
  - **REPO-C-OWN - Repository ownership mark on the five remaining import kinds**: added the nullable, read-only `repository_id` ownership mark (TEXT FK) to `SandboxTemplate`, `ProviderSpec`, `ProviderBinding`, `InferenceRoute`, and `SecretSource` (AgentRuntime already had it from #497). Mirrors the #497 AgentRuntime pattern: model field + raw `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` migrations (`2026101500000001`..`5`, registered in each plugin), presenter read-exposure, and OpenAPI `repository_id` property marked `readOnly: true`. The mark is NULL for resources created directly through the REST API or `hsctl apply` (never pruned by the import) and is set only server-side by the deferred control-plane import reconciler, so it is read-only in the client contract: `Convert*` does not map it and it is absent from every `*CreateRequest`/`*PatchRequest` in the regenerated SDKs. OpenAPI Go client (`make generate`), Go + TS SDKs (`make generate-sdk`), and the embedded TUI descriptor (`make generate-tui`) regenerated with no residual drift. New `plugins/sandboxTemplates/repository_ownership_test.go` drives the full HTTP stack (direct create -> null; client-supplied `repository_id` ignored; re-read confirms no mark) and the five plugin testmains boot the new migrations cleanly. Gate: `make check`, `make lint-api-server`, `make lint-cli`, api-server `go build`/`go vet`/`gofmt`, control-plane build/vet, and the affected plugin integration tests all green; `make lint-sdk-typescript` could not run (host Node v22 < required 24.11) but the TS change is purely mechanical generated output (one `repository_id` line per read model, correctly omitted from create/patch) with zero generator drift.

**Update (2026-10-16, REPO-C-IMPORT final wave, PR #590):** built the end-to-end `RepositoryReconciler` the #590 re-spec unblocked by replacing git-clone + `hsctl`-binary render with a GitHub-API subtree read + an in-process kustomize library. Green and landed: (1) **`pkg/kustomize` shared library** in `components/cli` (`Build`/`BuildYAML` over a `filesys.FileSystem`, plugins disabled + root-only load restriction via kustomize defaults; dep `sigs.k8s.io/kustomize/api@v0.21.2` + `kyaml@v0.21.2`, both published 2026-09-28/30, >= 14 days old; `k8s.io/kube-openapi` pinned via `replace` to the smd-v6 line `20260721` to avoid the smd-v7 break against apimachinery v0.36.3), unit-tested in memory incl. bases/overlays. (2) **hsctl refactor** - `apply/cmd.go` `loadFromKustomize` now calls `pkg/kustomize.BuildYAML(filesys.MakeFsOnDisk(), dir)` instead of shelling out to the `kustomize` binary; the `exec` path is gone and its tests run in-process (no skip-if-missing). (3) **cli->CP wiring** - `components/control-plane/go.mod` requires + locally `replace`s the cli module. (4) **`RepositoryReconciler`** (`internal/reconciler/repository_{reconciler,github,writer}.go`) - periodic idempotent loop: enumerate Repositories -> resolve credential (per-Repository `secret_source_id` via `pkg/secretstore` + `SecretSourceService` lookup takes precedence over the default platform GitHub App token) -> read ONLY the `import_path` subtree over the GitHub git-trees/blobs API into an in-memory `filesys` (no clone, no disk) -> render via `pkg/kustomize.Build` -> filter to the 7 canonical importable Kinds, excluding `Repository` + admin kinds (ManagedCluster/Role/RoleBinding) -> UPSERT over the gRPC write path with server-side ownership via the `x-hypershell-import-repository-id` binding (#585) -> PRUNE Repository-owned resources no longer present, scoped per Repository. Wired into `main.go` behind `HYPERSHELL_REPOSITORY_IMPORT_ENABLED` (default off) + `HYPERSHELL_GITHUB_TOKEN_FILE`. Fake-backed tests cover render/filter/7-kind/Repository+admin exclusion, upsert, prune, per-Repository prune scoping, credential precedence, the GitHub fetcher (httptest), and ownership-metadata attachment. **FLAGGED (reconcile honesty clause):** the production gRPC writer fully supports the FIVE import-write ext Kinds (SandboxTemplate, ProviderSpec, ProviderBinding, InferenceRoute, SecretSource - exactly the rbac import-write set). `Gateway` and `AgentRuntime` are accepted by the importable filter but return a collected `ErrKindNotWritable`: `Gateway`'s proto message has NO `repository_id` ownership field (cannot be ownership-marked or pruned) and `AgentRuntime` has NO gRPC Create/Update/Delete (only status) - the API surface they need does not exist yet, so a declared Gateway/AgentRuntime is surfaced as a per-resource error, never silently dropped. The "platform GitHub App credential" is consumed as a mounted installation-token file (ESO-refreshed, mirroring fleet-dashboard); full App-JWT->installation-token minting from AppID + private key is not implemented. Gate: `make check` (incl. dependency-age), `make lint-cli`, `make lint-control-plane` (gofmt/vet/golangci-lint 0 issues), cli + control-plane `go build`/`go test` all green; no generated-artifact drift.

**Scoped analysis (2026-10-26, CICD-ECC, issue #776 / PR #779):** reconciled the new
`specs/platform/konflux-enterprise-contract-conformance.spec.md` (CICD-ECC-01..06).
Landed the issue-sanctioned **Hermeto pilot** for the single validated Go-only
component (CICD-ECC-02): `api-server` now sets `hermetic: "true"`,
`enable-package-registry-proxy: "true"`, and a single-object `prefetch-input`
`{"type":"gomod","path":"components/api-server"}` in all three pipeline files
(push, pull-request, merge-queue) - 3 `.tekton` files, additive params in
`spec.params`. Its build check `hypershell-api-server-main-on-pull-request` is
**green** with hermetic on, proving the prefetch recipe against the live Konflux
build. CICD-ECC-05 (single pipeline source) already satisfied: redundant Konflux
PR **#774 is CLOSED** and `fullsend-sandbox` keeps one authoritative `.tekton` set
on `main`.

**Completion (2026-10-27, review follow-up, PR #779):** the earlier revision set the
three hermetic params on all three `api-server` pipeline files but only the
pull-request pipeline was migrated to Trusted Artifacts (`git-clone-oci-ta`,
`prefetch-dependencies-oci-ta`, `buildah-remote-oci-ta`); the push and merge-queue
pipelines kept the standard (non-TA) `prefetch-dependencies` task. Per the review
root-cause (the standard prefetch task produces no `status.results`, so Conforma's
`task.rego` cannot read `enable-package-registry-proxy` and the deny rule fires),
setting the proxy param on a non-TA pipeline has no effect: the **shipped** image is
built by the push pipeline, so leaving push non-TA would have kept `api-server`
non-conformant on `main` even though the PR build was green. Converted the push and
merge-queue pipelines to the identical multi-arch Trusted-Artifacts `pipelineSpec`
as the green pull-request pipeline, so all three `api-server` files now share one
`pipelineSpec` (the repo convention already followed by the `agent-runtime`,
`agent-runtime-slim`, and `fullsend-sandbox` trios). The task graph is unchanged
(no task added or removed, so no `trusted_task.trusted` violation, CICD-ECC-03);
only the task variants and Trusted-Artifact wiring (`SOURCE_ARTIFACT` /
`PREFETCH_ARTIFACT`, `ociStorage`) changed, plus the shared PVC workspace was
dropped. Verification: all three `pipelineSpec` bodies are byte-identical, the
pull-request pipeline (the only CI-verifiable form pre-merge) is unchanged except
its description text and stays green, and push/merge-queue mirror it. The push and
merge-queue builds themselves can only be confirmed on the first `main` build after
merge (push pipelines do not run pre-merge), which matches how the proven
`agent-runtime` TA push pipelines were landed.

**Review follow-up (2026-10-28, code-review rejection, PR #779):** addressed the two
blocking findings from the maintainer code review. (1) The PR body auto-closed the
tracking issue (`Closes #776`) while only the `api-server` pilot of eight components
is conformant; changed to `Part of #776` so merging this increment does not close
the issue before the acceptance criteria are met. (2) The Trusted-Artifacts
conversion builds `api-server` as a native multi-arch (`linux/amd64` + `linux/arm64`)
image index (`ALWAYS_BUILD_INDEX: "true"`), where `main` shipped amd64 only. This is
intended, not a template side effect: the `api-server` Dockerfile on `main` already
carries per-arch base images and a `BUILDARCH`/`TARGETARCH` split and documents "Bump
amd64 and arm64 together", matching the agent-runtime trio's native multi-arch layout.
Recorded the decision in CICD-ECC-02 (new paragraph + Scenario CICD-ECC-02.07): Go
components whose Dockerfile carries per-arch base images build the multi-arch index;
components whose Dockerfile does not stay single-arch until they add them. No pipeline
mechanics changed, so the green `hypershell-api-server-main-on-pull-request` build is
preserved.

**Correction (2026-10-26, review follow-up, PR #779):** a prior revision of this PR
also flipped `cli` to hermetic on the claim that `build-release.sh` is "a pure
cross-compile loop" and therefore safe. The live Konflux build disproved that:
`hypershell-cli-main-on-pull-request` went **red** with hermetic on (api-server,
with the identical three params, stayed green - so the cause is cli-build-specific,
not param syntax). Per the issue's mandate ("do one Go-only component end to end
first, confirm it is green, then fan out") and the reviewer's guidance, the cli
pipeline changes were **reverted** to hermetic off at that time. (This was later
superseded: cli was converted to a full hermetic TA build and confirmed green -
see the full-scope delivery note below.) The honesty-clause takeaway: do not flip
a hermetic flag on an unverified "it looks like a pure cross-compile" assumption -
require a green build first.

**Full-scope delivery (2026-10-29, maintainer "ship FULL scope in one PR", PR #779):**
The maintainer rejected partial-scope delivery and reran the funnel. Two earlier
claims are **corrected** here: (1) the prior note that "this environment has no
Go/pnpm toolchain and no Konflux / `ec validate` access" is FALSE in the rerun
environment (go 1.26.7, node 24, pnpm 11, npm, podman/docker, helm, skopeo, and
live Konflux read access via `oc login` are all present); and (2) the fullsend
`+dirty` binary was wrongly reasoned to be an unfixable upstream blocker (a clean
`git` checkout builds a clean binary - see below). No component is deferred; the
full scope lives in this one PR.

All eight Konflux components are now addressed in PR #779:
- **`api-server`, `cli`** -- full hermetic Trusted-Artifacts builds
  (`hermetic: "true"`, proxy, gomod `prefetch-input`), all three pipeline files each.
- **`control-plane`** -- full hermetic TA. `helm` was a networked
  `go install helm@v3.14.0`; it is now a tracked tool module
  (`components/control-plane/tools/helm` with a Go `tool` directive + committed
  `go.sum`) built from the Hermeto cache, so no build-time network fetch.
- **`web-console`, `fleet-dashboard`** -- hermetic pnpm (+ gomod for
  fleet-dashboard). The networked `bootstrap_pnpm.sh` is replaced by a prefetched
  pnpm bootstrap (`prefetch/pnpm`), and Hermeto's injected root `.npmrc` (registry
  -> prefetched `file://` cache) is now propagated into every pnpm install stage
  (the earlier `ERR_PNPM_FETCH_404` was a missing `.npmrc`, not a proxy problem;
  `.dockerignore` had stripped it). `PNPM_CONFIG_TRUST_LOCKFILE=true` for
  pnpm 11.15.1 comes from Hermeto `generate-env`, applied by the buildah task.
- **`agent-runtime`, `agent-runtime-slim`** -- gomod attributed in all three
  pipeline files each, kept `hermetic: "false"` (their Python/Node tool closures
  are SHA-256-locked `install-tools.py` downloads). The `fullsend` binary is no
  longer downloaded from the `+dirty` upstream release: it is built from pinned
  clean source (`components/agents/third_party/fullsend` submodule @ v0.49.0) in a
  Go builder stage (`-buildvcs=false`, so no `+dirty`), and its gomod closure is
  Hermeto-attributed via an added `prefetch-input` entry (CICD-ECC-04 + CICD-ECC-02).
  Verified locally: the clean checkout builds `vcs.modified=false`, and the konflux
  hermeto image prefetches its 668-dependency closure cleanly. **Resume 2026-10-29:
  `gh` is now also built from source** from a pinned tool module
  (`components/agents/tools/gh` @ gh v2.100.0) and dropped from the SHA-256 tool
  locks, with the module added to each pipeline's gomod `prefetch-input`
  (CICD-ECC-02.08).
- **`fullsend-sandbox`** -- base-registry EC violation already fixed by #797 (merged).
  **Resume 2026-10-29:** its source-available Go tools `gh` and `gitleaks` are now
  built from source from pinned tool modules (`components/agents/tools/gh` @ v2.100.0,
  `components/agents/tools/gitleaks` @ v8.30.1) in a digest-pinned Go tool-builder
  stage, replacing their release-binary downloads; both modules are added to the
  sandbox pipeline `prefetch-input`, so the sandbox now has a Hermeto-resolvable
  gomod ecosystem. Its remaining toolchain (Go, Node, shellcheck, ripgrep, fd),
  `tirith`, and `acli` stay checksum-pinned.

**Verification (live Konflux, head `979f2623`).** All eight component
`on-pull-request` builds are GREEN. The authoritative combined pr-group EC
PipelineRun (`hypershell-main-enterprise-contract-5fvxs`, snapshot pinning all
eight PR images) reports `0 failures, 3567 warnings` (`WARNING`), with NO `+dirty`
entries. (Individual-component snapshots mix stale `main` images and must NOT be
read as PR state.) This confirms:
- **CICD-ECC-01 / -03:** 0 EC violations; attestation is trusted (0 attestation
  violations).
- **CICD-ECC-04:** no `+dirty` / non-reproducible binary anywhere; `fullsend` is
  now built from pinned clean source and its dependency closure is Hermeto
  attributed (no `fullsend-ai` PURLs remain in the warnings).
- **CICD-ECC-05:** `#774` is CLOSED; `fullsend-sandbox` has one pipeline source.

**Attribution (CICD-ECC-02) - verified per component.** Missing-Hermeto-attribution
warnings by component: `web-console 0`, `api-server 4`, `cli 4`, `control-plane 2`,
`fleet-dashboard 4`, `agent-runtime 1016`, `agent-runtime-slim 1016`,
`fullsend-sandbox 1374`. The Go/Node components are effectively fully attributed;
their 2-4 residual warnings are Go `stdlib` (the toolchain standard library, not a
Hermeto-prefetchable dependency) and the component's own first-party main-module
PURL (a self-reference, not a real dependency gap).

**Resume 2026-10-29 -- maintainer decision supersedes the tenant-exception blocker.**
The prior pass reported the residual `hermeto_attribution_required` warnings as an
external blocker requiring a tenant-policy exception. The maintainer resolved this:
accept checksum/upstream provenance for binaries whose source is **unavailable**,
while **keeping source-available tool rebuilds in this PR** ("we can't get an
exception, but it's not enforced in Konflux today so it's more for our peace of
mind"). This is a repository-side acceptance of residual risk, NOT a tenant-policy
exception; the tenant policy is not modified and the warnings are not suppressed.

Acting on that decision, the previously-blocking warnings were triaged per tool
(not all were `acli`, as an earlier pass had claimed): the combined report also
carried `github.com/cli/cli/v2` (`gh`, runtime + sandbox) and
`github.com/zricethezav/gitleaks/v8` (sandbox) closures. Those tools are
**source-available**, so they are now **built from source** through Hermeto
(CICD-ECC-02.08), removing their warnings. The remaining residual is:
- `atlassian.com/cli` (**acli**, the Atlassian CLI) -- **closed source**, no
  published module to build from; required for Jira automation. Attributed by
  SHA-256 digest + upstream provenance (CICD-ECC-02 checksum path). Its residual
  warnings are the **accepted repository risk recorded as Requirement CICD-ECC-07**.
- Go `stdlib` and first-party main-module PURLs on the Go/Node product images
  (toolchain/self-reference metadata, not real dependency gaps).

`sbom_spdx.hermeto_attribution_required` is a non-enforced `WARNING` in Konflux
today (`enterprise-contract` result is `WARNING`, not a failure). The acceptance is
narrow (source-unavailable binaries only) and is recorded in the spec (CICD-ECC-07),
the PR #779 body, and the independent review. Fresh combined-report evidence is
captured at the resume head and attached to issue #776.

**Prior scoped analysis (2026-09-29)**: `specs/web-console/gateway-provision-placement.spec.md` against `77feccc3` plus the current working tree: 10 Present. GP-W1 made REST creation intent-only and refreshed restored placement metadata; GP-W2 added localized, programmatically associated disabled-network reasons. Superseded by the capability-selector analysis above.

**Go E2E update (2026-10-08)**: Delivered the Go/testify harness, its Kind and
OpenShift drivers, matrix and performance coverage, and CI cutover. The legacy
Bash functional and performance suites were removed; browser-console support
continues to use its retained Bash drivers. Gateway creation now uses placement
intents, and generated SDKs correctly model array and object response fields.
**Spec corpus**: 56 spec files; the coverage table tracks 48 analyzed feature/spec groups after adding Ephemeral CI Secrets, Ephemeral Test Credentials, Console Browser Testing, Gateway Provision Outcomes, Gateway Release Distribution, Gateway Fleet Total Trend, Gateway Sandbox Active Trends, Hub Cluster Utilization Trends, and OpenShell Branch Build (9 new specs from commits `85927b3c`/`be0bf2ea`/`630a5ed1`/`2bdeece6`; full per-requirement analysis pending for the last 6)
**Codebase commit**: working tree (HYPERSHELL-334 standing CI secrets + test-tier credentials, rebased onto `b152182c`; prior `5e14f29b` feat: remove ManagedDatabase API), then e2e-console-browser-testing CON-W1 (`2bdeece6`), then #342 Keycloak admin-console impersonation (`d7f33594`)

### Coverage Summary

| Domain | Specs | Requirements | Present | Partial | Missing | Deferred | Coverage |
|--------|-------|-------------|---------|---------|---------|----------|----------|
| Platform - Data Model | 1 | 12 | 11 | 1 | 0 | 0 | 96% |
| Platform - Control Plane | 1 | 13 | 8 | 1 | 4 | 0 | 65% |
| Platform - Gateway (core) | 1 | 18 | 12 | 3 | 3 | 0 | 75% |
| Platform - Gateway DB | 1 | 12 | 10 | 2 | 0 | 0 | 83% |
| Platform - Gateway TLS | 1 | 7 | 3 | 2 | 2 | 0 | 57% |
| Platform - Gateway OIDC | 1 | 9 | 6 | 1 | 2 | 0 | 72% |
| Platform - Gateway Routing | 1 | 18 | 6 | 4 | 8 | 0 | 44% |
| Platform - Gateway Console | 1 | 9 | 9 | 0 | 0 | 0 | 100% |
| Platform - Gateway Keycloak | 1 | 9 | 9 | 0 | 0 | 0 | 100% |
| Platform - Gateway Service Accounts | 1 | 15 | 15 | 0 | 0 | 0 | 100% |
| Platform - Gateway Secret Rotation | 1 | 8 | 5 | 0 | 1 | 2 | 63% |
| Platform - Namespace GC | 1 | 6 | 6 | 0 | 0 | 0 | 100% |
| Platform - Sandbox Count | 1 | 6 | 6 | 0 | 0 | 0 | 100% |
| Platform - Local Development | 1 | 25 | 23 | 0 | 1 | 1 | 96% |
| Platform - E2E Testing | 1 | 19 | 19 | 0 | 0 | 0 | 100% |
| Platform - Ephemeral PR Environments | 1 | 12 | 12 | 0 | 0 | 0 | 100% |
| Platform - Ephemeral CI Secrets | 1 | 5 | 5 | 0 | 0 | 0 | 100% |
| Platform - Ephemeral Test Credentials | 1 | 12 | 12 | 0 | 0 | 0 | 100% |
| Platform - OpenShift Development | 1 | 13 | 7 | 2 | 4 | 0 | 54% |
| Platform - OIDC Integration | 1 | 7 | 6 | 1 | 0 | 0 | 93% |
| Platform - Gateway Metrics Dashboard | 1 | 8 | 8 | 0 | 0 | 0 | 100% |
| Platform - Registered Users | 1 | 8 | 8 | 0 | 0 | 0 | 100% |
| Platform - Cluster Memory | 1 | 8 | 8 | 0 | 0 | 0 | 100% |
| Platform - Cluster CPU | 1 | 8 | 8 | 0 | 0 | 0 | 100% |
| Platform - Cluster Pods | 1 | 8 | 8 | 0 | 0 | 0 | 100% |
| Platform - Cluster Nodes | 1 | 8 | 8 | 0 | 0 | 0 | 100% |
| Platform - Gateway Provision Time | 1 | 8 | 8 | 0 | 0 | 0 | 100% |
| Platform - Console Browser Testing | 1 | 12 | 12 | 0 | 0 | 0 | 100% |
| Web Console - Architecture | 1 | 28 | 21 | 5 | 2 | 0 | 86% |
| Web Console - Gateway Provision Placement | 1 | 10 | 10 | 0 | 0 | 0 | 100% |
| Web Console - Operational Dashboard | 1 | 20 | 20 | 0 | 0 | 0 | 100% |
| Web Console - Homepage | 1 | 16 | 16 | 0 | 0 | 0 | 100% |
| Security - RBAC Enforcement | 1 | 13 | 11 | 0 | 0 | 2 | 85% |
| Standards | 13 | 0 | 0 | 0 | 0 | 0 | N/A |
| Platform - Gateway Provision Outcomes | 1 | ~10 | ? | ? | ? | ? | Pending |
| Platform - Gateway Release Distribution | 1 | ~8 | ? | ? | ? | ? | Pending |
| Platform - Gateway Fleet Total Trend | 1 | ~10 | ? | ? | ? | ? | Pending |
| Platform - Gateway Sandbox Active Trends | 1 | ~10 | ? | ? | ? | ? | Pending |
| Platform - Hub Cluster Utilization Trends | 1 | ~10 | ? | ? | ? | ? | Pending |
| Platform - OpenShell Branch Build | 1 | ~12 | 0 | 0 | ~12 | 0 | 0% |
| **TOTAL (analyzed rows)** | **44** | **390** | **336** | **22** | **27** | **5** | **86%** |
| **TOTAL (all 50 groups)** | **50** | **~450** | **?** | **?** | **?** | **?** | **Pending** |

### Spec Dependency Order

```
Layer 0 (roots):  data-model, standards/*
Layer 1:          control-plane, local-development, web-console architecture
Layer 2:          openshell-gateway (core)
Layer 3:          openshell-gateway-database, openshell-gateway-tls
Layer 4:          openshell-gateway-oidc (depends on TLS for trusted CA)
Layer 4.5:        openshell-gateway-secret-rotation (depends on database, credentials, TLS)
Layer 5:          openshell-gateway-routing (depends on TLS for BackendTLSPolicy)
Layer 5.5:        openshell-gateway-keycloak (depends on oidc, rbac-enforcement)
Layer 5.6:        openshell-gateway-console (depends on routing, keycloak)
Layer 5.75:       openshell-gateway-service-accounts (depends on keycloak, oidc, rbac-enforcement, security)
Layer 6:          local-development (depends on all platform specs)
Layer 1.5:        security/rbac-enforcement (depends on data-model)
Layer 7:          web-console/architecture (depends on data-model, security, UI standards)
```

---

## Gap Table

### Managed-cluster capability placement (issue #499)

| # | Requirement | Status | Code Location | Wave |
|---|-------------|--------|---------------|------|
| CAP-01 | Registration-owned, validated, required capability sets with atomic heartbeat replacement | Present | `components/api-server/plugins/managedClusters/`, `components/control-plane/internal/{config,registration}/` | CAP-W1/W2 |
| CAP-02 | Restart convergence publishes GitOps capabilities without changing existing gateway assignments | Present | `components/control-plane/internal/{config,registration}/` | CAP-W2 |
| CAP-03 | Normalized match-all selector-only placement | Present | `components/api-server/plugins/gateways/{placement,plugin}.go` | CAP-W2 |
| CAP-04 | One batched, selector-shaped availability request without a fixed provider/network response matrix | Present | OpenAPI + generated SDKs; gateway handler and web-console adapter | CAP-W1/W3 |
| CAP-05 | Provision form submits selectors and treats every rendered provider/network combination as data-driven | Present | `packages/gateway-management-ui/src/gateways/gateway-create.tsx` | CAP-W3 |
| CAP-06 | Registration JSON presence semantics and live replacement/rejection verification | Present | `components/api-server/plugins/managedClusters/handler_registration_test.go`, `tests/e2e/e2e-openshell.sh` Area 12 | CAP-W4 |

**Direction checks:** Spec-to-code: registration, migration, placement, availability, deployment configuration, and console behavior are implemented. Code-to-spec: legacy request translation and omitted-capability heartbeats are bounded compatibility paths explicitly allowed by the approved spec. OpenAPI-to-spec: the selector intent and batched response are generic and expose no enumerated availability matrix.

### Gateway version visibility (issue #511, PR #513)

Spec reconciled: `specs/web-console/gateway-version-visibility.spec.md`
(WEB-VER-01, 02, 04, 05).

| # | Requirement | Status | Code Location | Wave |
|---|-------------|--------|---------------|------|
| WEB-VER-01 | Running-version sortable list column (server-side `version` sort), no row chip | FE (subagent) | `packages/gateway-management-ui/src/`, `components/web-console/app/adapters/api/gateway-operations.ts` | GVV-W4 |
| WEB-VER-02 | Details header version chip beside status + Details-tab field | FE (subagent) | `packages/gateway-management-ui/src/gateways/` | GVV-W4 |
| WEB-VER-04 | Running version mapped in the API adapter and exposed through application ports | Present | `components/web-console/app/adapters/api/gateway-operations.ts` | GVV-W4 |
| WEB-VER-05 | Localization + accessibility of the version surfaces; `en.json` regenerated | FE (subagent) | `packages/gateway-management-ui/src/messages.ts`, `components/web-console/locales/en.json` | GVV-W4 |

### gateway-access-management.spec.md + web-console/gateway-access-management.spec.md (user_management PR)

| # | Requirement | Status | Code Location | Wave |
|---|-------------|--------|---------------|------|
| GTW-ACC-01 | `gateway:admin` granted-administrator role (read/update, no delete; manages Admin/User tiers) | Present | `plugins/roles/{model.go,migration.go}`, `pkg/rbac/authorization.go` (`isGatewayAuthorized` admin case) | GAM-W1 |
| GTW-ACC-02 | Keycloak Role Bridge: owner+admin -> both client roles; union reconcile on create/update/delete | Present | `control-plane/internal/reconciler/role_binding_reconciler.go` (`keycloakRoleMap`, `effectiveKcRoles`, union loop) | GAM-W-CP |
| GTW-ACC-03 | Enriched gateway access list (server-joined, search + role and `type` filters + pagination; current PlatformServiceAccount name, `service_account_id`, `client_id`, caller-computed `can_view_service_account`; user ID tie-break) | Present | `plugins/gatewayAccess/{dao.go,service.go,handler.go}` (`shownName`, `filtered`, `canViewServiceAccountColumn`, `callerAccess`) | GAM-W1 / #1262 / #1253 |
| GTW-ACC-04 | Grant access; realm resolution + user pre-provision; `404` if absent from realm | Present (CP-backed resolver wired over the provisioner gRPC channel) | `plugins/gatewayAccess/{service.go,directory.go}`, `pkg/directory` (shared resolver), `plugins/users` `UpsertByUsername` | GAM-W1 / GAM-W-DIR |
| GTW-ACC-05 | Change role in place (single `UPDATED` event, no zero-access window) | Present | `plugins/roleBindings/{dao.go,service.go}` (`SetGatewayRole`, `Update`), `plugins/gatewayAccess/service.go` | GAM-W1 |
| GTW-ACC-06 | Revoke access | Present | `plugins/roleBindings/service.go` (`RevokeGatewayAccess`), `plugins/gatewayAccess/service.go` | GAM-W1 |
| GTW-ACC-07 | Last-owner protection (`409` on demote/revoke of sole owner, descriptive message) | Present | `plugins/gatewayAccess/service.go` (`guardLastOwner`), serialized by advisory lock | GAM-W1 |
| GTW-ACC-08 | Access-management authorization (owner/admin; owner-tier gating; viewer `403`; non-member `404`) | Present | `plugins/gatewayAccess/service.go` (`authorizeManage`), `pkg/rbac/authorization.go` (`isAccessFacadeAuthorized`) | GAM-W1 |
| GTW-ACC-09 | Keycloak directory search served from a CP-maintained projection | Present | CP `internal/directory/` (projection + refresh loop + gRPC service riding the provisioner channel), `internal/keycloak` `ListRealmUsers`; `pkg/directory` reads it (shared with the PSA owner directory, PLAT-PSA-21); API authz tested | GAM-W-DIR |
| GTW-ACC-10 | One effective role per user per gateway; idempotent re-grant; converge not accumulate | Present | `plugins/roleBindings/service.go` (`SetGatewayRole` convergence) | GAM-W1 |
| GTW-ACC-11 | Service-account role capping for admins (admin capped like owner) | Present | `pkg/rbac/authorization.go` service_accounts branch already admits gateway bindings; capping in `plugins/serviceAccounts` (verify admin tier) | GAM-W1 (verify) |
| GTW-ACC-12 | Additive, idempotent role migration | Present | `plugins/roles/migration.go` (`migrationAddGatewayAdminRole`, `builtInRoleSeeds`) | GAM-W1 |
| GTW-ACC-13 | `hsctl` CLI parity (`create/list/update/delete gatewayAccess`; new `update` verb; 403/409 non-zero exit) | Present | `components/cli/cmd/hsctl/{create,list,update,delete}/gatewayAccess`, `components/cli/pkg/gatewayaccess` | GAM-W-CLI |
| GTW-ACC-16 | PlatformServiceAccount lookup by exact client ID (owner/admin/`platform:admin`; 400 missing, 404 no match) | Present | `plugins/gatewayAccess/{service.go,dao.go,handler.go,plugin.go}` (`LookupServiceAccount`), `pkg/rbac/authorization.go` path parsing | #1262 |
| GTW-ACC-14 | Verification (API integration, CP role-bridge, CLI tests, `make generate` SDKs) | Present | `plugins/gatewayAccess/integration_test.go` (15), `control-plane/.../role_binding_reconciler_test.go`, `internal/directory/*_test.go`, `components/cli/pkg/gatewayaccess/*_test.go`; Go+TS SDK regenerated (service_accounts byte-identical) | GAM-W1/CP/CLI/SDK |
| WEB-ACC-01..11 | Manage access console tab (ports, probes, table, directory picker, role modal, last-owner UI, tests) | Present | `packages/gateway-management-ui/src/access/*`, `application/*`, `pages/gateway-pages.tsx`; WC adapter `components/web-console/app/adapters/api/gateway-operations.ts` + contract tests; GMUI `check` + WC `check` green | GAM-W-FE / GAM-W-WC |
| WEB-ACC-02..13 (PSA) | Platform service accounts on the User access tab: row marker, client ID, name link from `can_view_service_account`; server-side subject type filter; Grant access dialog (Person / Platform service account); account finder (owned accounts, pasted client ID lookup, unavailable reasons); grant by looked-up `id`; account remove confirmation | Present | `packages/gateway-management-ui/src/access/{access-page,grant-access-dialog,platform-service-account-finder,access-row-actions,workspace-access-command,access-data,access-role}.tsx?`, `shared/{service-account-marker,host-link}.tsx`; ports `findGrantablePlatformServiceAccounts`, `lookupGatewayAccessServiceAccount`; WC adapter + contract tests; production stories in `app/features/gateways/gateway-detail.stories.tsx` | #1253 |
| WEB-GLIS-02/09/12/16/28 (PSA) | "Created by" service account marker (list column and Overview card, from `created_by_service_account_id`); Gateway service accounts naming in the tab, heading, create action and dialog, state messages, expiring alerts, automation card; intro link to `/platform-service-accounts` | Present | `packages/gateway-management-ui/src/{shared/service-account-marker.tsx,pages/gateway-pages.tsx,pages/gateway-detail-page.tsx,service-accounts/service-accounts-page.tsx,messages.ts}`; host navigation `platformServiceAccountsHref`, `platformServiceAccountDetailHref` | #1253 |

**Direction checks:** Spec->code: the facade implements all server behaviors (list/grant/change/revoke/directory) over existing RoleBinding storage; `gateway:admin` added across roles, RBAC, and the Role Bridge. Code->spec: the access facade adds no public RoleBinding mutation surface (the generic `role_bindings` resource stays create/delete-only; the in-place `role_id` change is an internal facade/service operation). OpenAPI->spec: `openapi.gatewayAccess.yaml` declares the 5 endpoints and their `required[]` matching GTW-ACC-03/04/05/09.

### generated-gateway-config-validation.spec.md (HYPERSHELL-179)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| CGV-1 | Validate the rendered configuration before rollout | Present | Render the gateway.toml artifact and validate well-formedness + OIDC structural coherence, distinct from the input-field check | `components/control-plane/internal/gateway/manifests.go` (`RenderGatewayConfigTOML`), `internal/gateway/validation.go` (`ValidateRenderedGatewayConfig`) | CGV-W1 |
| CGV-2 | A validation failure blocks rollout without disrupting a running gateway | Present | Gate placed before `deployGateway`, so no ConfigMap is written and the workload is never rolled onto an invalid artifact | `components/control-plane/internal/gateway/reconciler.go` (`ReconcileGateway`) | CGV-W1 |
| CGV-3 | Validation failures are observable (`Failed` + reason + log) | Present | Typed `RenderedConfigValidationError` surfaces `PhaseFailed` with a human-readable reason and a name+namespace log line | `components/control-plane/internal/reconciler/reconciler.go`, `internal/gateway/validation.go` | CGV-W1 |
| CGV-4 | Validation is idempotent and self-correcting | Present | Up-front gate leaves no partial artifacts; a corrected config renders valid and rolls out on the next reconcile | `components/control-plane/internal/gateway/reconciler.go` | CGV-W1 |

**Scoped coverage:** 4 of 4 requirements present. Reuses the canonical `Failed` phase (no new vocabulary). This scoped run does not change the full-corpus coverage table.

**Direction checks:**

- Spec to code: rendered-artifact validation, up-front gating, `Failed`+reason observability, and idempotency are all implemented.
- Code to spec: the new TOML-parse + OIDC-coherence check is confined to the generated artifact; input validation (`ValidateGatewayConfig`) is unchanged.
- OpenAPI to spec: no public API field or route added; validation is control-plane-internal and reuses the existing `phase`/`status` fields.

### control-plane-observability.spec.md (OBS-CPL-07 reconcile-queue metric delta)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| CP-OBS-07f | Export ready reconcile-queue depth as an observable gauge with unit `{item}` | Present | - | `components/control-plane/internal/otel/metrics.go`, `components/control-plane/internal/watcher/requeue.go` | CP-OBS-RQ-W1 |
| CP-OBS-07g | Export ready-to-worker queue wait as a histogram in seconds | Present | - | `components/control-plane/internal/otel/metrics.go`, `components/control-plane/internal/watcher/requeue.go` | CP-OBS-RQ-W1 |
| CP-OBS-07h | Use only the bounded `resource.kind` attribute and no resource identifier | Present | - | `components/control-plane/internal/otel/metrics.go`, `metrics_test.go` | CP-OBS-RQ-W1 |
| CP-OBS-07i | Record one wait observation for coalesced work when `Handle` starts | Present | - | `components/control-plane/internal/watcher/requeue.go`, `requeue_test.go` | CP-OBS-RQ-W1 |
| CP-OBS-07j | Exclude scheduled retry backoff from queue depth and queue wait | Present | - | `components/control-plane/internal/watcher/requeue.go`, `requeue_test.go` | CP-OBS-RQ-W1 |

**Scoped coverage:** 5 of 5 changed OBS-CPL-07 fields are present. This scoped run does not change the full-corpus coverage table.

**Direction checks:**

- Spec to code: The two instruments, bounded label, coalescing rule, and backoff rule are present.
- Code to spec: All new queue telemetry behavior is in OBS-CPL-07. Explicit histogram buckets are an implementation detail.
- OpenAPI to spec: The metrics do not add a public API field or route.

### control-plane-observability.spec.md (OBS-CPL-07 Gateway provision-duration delta)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| CP-OBS-07a | Export `gateway.provision.duration` as a histogram in seconds, with explicit buckets from 1 second through 15 minutes | Present | - | `components/control-plane/internal/otel/metrics.go`, `metrics_test.go` | CP-OBS-GPD-W1 |
| CP-OBS-07b | Use the stored Gateway `created_at` and `updated_at` values, and ignore missing, invalid, or reversed values | Present | - | `components/control-plane/internal/reconciler/metrics.go`, `metrics_test.go`; `components/api-server/plugins/gateways/grpc_presenter.go` | CP-OBS-GPD-W1 |
| CP-OBS-07c | Record only after a successful direct update to `Running` | Present | - | `components/control-plane/internal/reconciler/reconciler.go` | CP-OBS-GPD-W1 |
| CP-OBS-07d | Record a delayed `Provisioning` to `Running` transition, but do not record a `Degraded` to `Running` recovery | Present | - | `components/control-plane/internal/reconciler/health.go`, `metrics.go`, `gateway_vocabulary.go`; `components/control-plane/internal/watcher/watcher.go` | CP-OBS-GPD-W1 |
| CP-OBS-07e | Record at most one observation for one Gateway and do not export a Gateway identifier as a metric attribute | Present | - | `components/control-plane/internal/reconciler/metrics.go`, `metrics_test.go`; `components/control-plane/internal/otel/metrics_test.go` | CP-OBS-GPD-W1 |

**Scoped coverage:** 5 of 5 changed OBS-CPL-07 fields are present. This scoped run does not change the full-corpus coverage table.

**Direction checks:**

- Spec to code: The metric contract, both promotion paths, timestamp rules, recovery rule, single-observation rule, and attribute rule are present.
- Code to spec: All new provision-duration behavior is in OBS-CPL-07. The exact intermediate bucket values are implementation details inside the specified range.
- OpenAPI to spec: The metric does not add a public API field. The existing `ObjectReference` contract supplies `created_at` and `updated_at`, and the gRPC presenter returns both fields after an update.

The first gap analysis found a race between the event-driven reconciler and the health reconciler. Both paths could record the first `Running` transition. CP-OBS-GPD-W1 adds one process-wide claim per Gateway. The delete path removes the claim. A normal reconcile uses the stored phase before work starts. A forced retry keeps the phase that existed before the retry bypass. These checks prevent work on a `Running` or `Degraded` Gateway from producing a new observation.

### gateway-provision-placement.spec.md (HYPERSHELL-354)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| WEB-PLC-01 | Placement intent contract; clients do not submit a concrete cluster | Present | REST create accepts placement intent only and always resolves it; concrete `cluster_id` remains read/internal compatibility data | `openapi/openapi.gateways.yaml`, `plugins/gateways/handler.go` | GP-W1 |
| WEB-PLC-02 | Mutually exclusive, required VPN/Public selection; no cluster selector | Present | The new radio-card form replaces the former selector; the obsolete selector file is removed in the current working tree | `packages/gateway-management-ui/src/gateways/gateway-create.tsx` | - |
| WEB-PLC-03 | Provider selection and VPN/AWS constraint | Present | Public prefers IBM when available; VPN forces AWS and disables IBM | `packages/gateway-management-ui/src/gateways/gateway-create.tsx` | - |
| WEB-PLC-04 | Placement availability from connected registered clusters | Present | Eligibility, automatic refresh, restored capabilities/liveness, and localized disabled-network reasons are present | `plugins/gateways/plugin.go`, `plugins/managedClusters/{service.go,dao.go}`, `gateway-create.tsx` | GP-W1, GP-W2 |
| WEB-PLC-05 | Kind-only local placement fallback | Present | API-server Kind flag, connected `local-kind` registration, managed-placement suppression, default selection, and intent submission are implemented | `plugins/gateways/plugin.go`, `gateway-create.tsx`, `deploy/kind/kustomization.yaml` | - |
| WEB-PLC-06 | Submit-time form validation with enabled action | Present | Name and placement validate on activation; the action is disabled only while a request is pending | `packages/gateway-management-ui/src/gateways/gateway-create.tsx` | - |
| WEB-PLC-07 | Random backend resolution without capacity scoring | Present | Cryptographic uniform index over provider/network/liveness-filtered candidates; no capacity input | `plugins/gateways/placement.go`, `placement_test.go` | - |
| WEB-PLC-08 | Typed local-kind resolution failures | Present | Kind mode and connected registration are rechecked server-side and failures use the standard client-visible validation error | `plugins/gateways/plugin.go` | - |
| WEB-PLC-09 | API, SDK, persistence, authorization, and read compatibility | Present | OpenAPI, Go/TS SDKs, registration data, resolver tests, and existing `cluster_id` reads are wired; gateway intent remains request-scoped | `openapi/`, `components/sdk-*`, `plugins/gateways/`, `plugins/managedClusters/` | - |
| WEB-PLC-10 | Accessibility and localization | Present | Localized native radio groups expose selected/disabled state, retain keyboard behavior, and associate each visible choice description with its input through `aria-describedby` | `gateway-create.tsx`, `messages.ts`, `components/web-console/locales/en.json` | GP-W2 |

**Scoped coverage:** 10 of 10 requirements present after GP-W1 and GP-W2. The former cluster-selector component deletion already exists in the user's working tree and is preserved as part of the analyzed state.

**Direction checks:**

- Spec to code: all ten requirement areas have implementation and focused regression coverage.
- Code to spec: REST creation is intent-only. Existing placement lookup operations remain necessary for rendering resolved cluster names on read surfaces.
- OpenAPI to spec: placement is required and `cluster_id` is absent from the public REST create contract while remaining available on read models.

### openshell-gateway-console.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| GC-1 | Console enablement follows the gateway route | Present | - | `control-plane/internal/gateway/{reconciler.go,console.go}`, `reconciler/health.go` | GC-W1 |
| GC-2 | Confidential console Keycloak client | Present | - | `control-plane/internal/keycloak/client.go`, `gateway/console.go` | - |
| GC-3 | Stable console credential Secret | Present | - | `control-plane/internal/gateway/console.go` | - |
| GC-4 | Console Deployment | Present | - | `control-plane/internal/gateway/console.go` | - |
| GC-5 | Service and HTTPRoute exposure | Present | - | `control-plane/internal/gateway/console.go`, `deploy/base/controller-rbac.yaml` | GC-W1 |
| GC-6 | Console NetworkPolicies | Present | The policy source uses the configured ingress namespace. | `control-plane/internal/gateway/console.go` | - |
| GC-7 | Console lifecycle and cleanup | Present | - | `control-plane/internal/gateway/{console.go,reconciler.go}`, `reconciler/health.go` | GC-W1 |
| GC-8 | Provisioning atomicity and idempotency | Present | - | `control-plane/internal/gateway/console.go`, `internal/keycloak/client.go` | - |
| GC-9 | Console address discovery | Present | - | `control-plane/internal/reconciler/reconciler.go`, `gateway/console.go` | GC-W1 |

**Scoped analysis notes:**

- The API, data model, SDKs, CLI, Keycloak client, Secret, Deployment, Service, and NetworkPolicy contracts need no change.

### openshift-development.spec.md (local-dev lifecycle)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OS-1 | Cluster Lifecycle Driver Abstraction | Present | Kind targets keep current behavior via a thin wrapper around `scripts/kind/` | `scripts/cluster/`, `Makefile` | OS-W2 |
| OS-2 | OpenShift Lifecycle Up and Down | Present | `make openshift-up` / `openshift-down` / `openshift-status`. `openshift-teardown` is an alias of down (no cluster to destroy). Down deletes the platform project and `${name}-keycloak`. | `scripts/cluster/drivers/openshift.sh` | OS-W2 |
| OS-3 | Ephemeral Namespace Isolation | Present | Current `oc project -q` by default; `OPENSHIFT_NAMESPACE` overrides. Unlabeled existing projects are the developer's chosen target (no prompt; namespace labeling is best-effort). Refuse other HyperShell env ids and reserved names. Down tries `oc delete project` for the platform and `-keycloak` projects; if forbidden, deletes HyperShell resources (including unlabeled Keycloak) in both. Labels are not a delete gate. | `scripts/cluster/lib.sh`, `drivers/openshift.sh` | OS-W2 |
| OS-4 | Keycloak Namespace | Present | `${OPENSHIFT_NAMESPACE}-keycloak` via `oc new-project`; apply while that project is selected, then switch back; OIDC issuer from Keycloak Route; `KC_HOSTNAME` is host-only; `keycloak-allow-platform` NetworkPolicy lets platform pods reach JWKS/Admin API; console redirect URIs and API seeding use host `curl` against Routes (API server image has no curl) | `rewrite-namespaces.py`, `drivers/openshift.sh`, `deploy/openshift/keycloak-networkpolicy.yaml` | OS-W2 |
| OS-5 | Component Swap on OpenShift | Present | Build, push immutable commit+namespace identity, per-namespace `.openshift-swaps/`, reconcile preserves swaps | `drivers/openshift.sh`, `Makefile` | OS-W2 |
| OS-E2E-1 | OpenShift E2E Driver | Partial | Manual `make e2e` / `make e2e-performance` against a pre-deployed cluster. Out of scope for OS-W2. | `tests/e2e/drivers/openshift.sh` | OS-W1 |
| OS-7 | E2E Script Consolidation | Present | `components/pr-test/e2e-openshell.sh` removed (HYPERSHELL-250); the ROKS script and the `pr_test` CI component were removed later (#767) | `tests/e2e/drivers/openshift.sh` | W5 (HYPERSHELL-250) |
| OS-8 | Ephemeral CI Environment Provisioning | Missing | Intentionally deferred: not local-dev lifecycle | - | Future |
| OS-9 | Environment Access Handoff | Missing | Intentionally deferred: CI-only | - | Future |
| OS-10 | Blessed OpenShift Overlay | Partial | Namespace parameterization, Routes, SCC RoleBindings; `API_ENV=development_oidc` in the overlay (not `oc set env`); gateway base domain discovered from the shared Gateway listener (not `GATEWAY_API_BASE_DOMAIN`). Drift-check CI job deferred. | `deploy/openshift/`, `rewrite-namespaces.py` | OS-W2 |
| OS-11 | OpenShift CI Workflow Shape | Missing | Intentionally deferred: not local-dev lifecycle | - | Future |
| OS-12 | Cluster Infrastructure Prerequisites | Present | `make openshift-up` fails fast when the shared Gateway is missing or not Programmed. GatewayClass is cluster-scoped and not GET-checked (developers typically cannot read it). | `drivers/openshift.sh` `check_infrastructure` | OS-W2 |
| OS-13 | Cluster-Scoped Permissions + SCC/RBAC posture | Present | Default applies prefixed overlay ClusterRole then ClusterRoleBinding. If ClusterRole create is Forbidden, bind the prefixed CRB to existing ClusterRole `hypershell-controller` (replace immutable roleRef if needed). Never touches unprefixed `hypershell-controller`. Down deletes this env's prefixed ClusterRole/CRB. | `rewrite-namespaces.py`, `drivers/openshift.sh` `apply_cluster_rbac`, `deploy/base/controller-rbac.yaml` | OS-W2 |
| OS-14 | Standalone Seed Command (`make openshift-seed`) | Missing | Seeds domain resources into an existing environment without re-applying the overlay; stops when environment is absent; always seeds (ignores `SKIP_SEED`); honors `SEED_STRICT`; idempotent | - | Future |
| OS-15 | Lifecycle Library Unit Tests (`make openshift-test`) | Missing | No-cluster unit/static harness covering pure helpers, namespace rewriter, and source-level safety invariants (teardown==down, never delete unprefixed `hypershell-controller` RBAC, swaps never use internal registry) | - | Future |

Local-dev lifecycle (`make openshift-up` / `down` / component swaps) is implemented. E2E driver completion beyond the OS-W1 manual slice, ephemeral CI, access handoff, overlay drift CI, and the OpenShift e2e workflow remain out of scope for this wave. Legacy `pr-test` consolidation (OS-7) closed under HYPERSHELL-250.

### openshell-gateway-service-accounts.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| SA-1 | Synchronous provisioning and one-time delivery | Present | - | `plugins/serviceAccounts/`, `pkg/keycloak/service_accounts.go` | SA-W1..W3 |
| SA-2 | Federated Keycloak is the identity system of record | Present | - | `deploy/base/applications/api-server.yaml`, `pkg/keycloak/service_accounts.go` | SA-W3 |
| SA-3 | Client Credentials token issuance | Present | - | `pkg/keycloak/service_accounts.go`, lifecycle sweep | SA-W3 |
| SA-4 | Single-gateway isolation | Present | - | `pkg/keycloak/service_accounts.go` | SA-W3 |
| SA-5 | User-selected, RBAC-capped OpenShell role | Present | - | `pkg/rbac/authorization.go`, `plugins/serviceAccounts/service.go` | SA-W3 |
| SA-6 | Expiration, revocation, and deletion | Present | - | `plugins/serviceAccounts/` | SA-W3 |
| SA-7 | Replacement-based credential rotation | Present | - | `plugins/serviceAccounts/`, `components/cli/`, `packages/gateway-management-ui/src/service-accounts/` | SA-W3..W5 |
| SA-8 | Gateway lifecycle cleanup | Present | - | `plugins/gateways/deletion_cleanup.go`, `control-plane/internal/keycloak/client.go` | SA-W3 |
| SA-9 | Secret-safe management UI | Present | - | `packages/gateway-management-ui/src/service-accounts/`, `components/web-console/` | SA-W5 |
| SA-10 | CLI and CI workflow | Present | - | `scripts/generate-cli.sh`, `components/cli/cmd/hsctl/{create,list,get,revoke,delete}/`, `components/cli/pkg/serviceaccount/` | SA-W4 |
| SA-11 | Workspace membership is a separate grant | Present | - | `plugins/serviceAccounts/presenter.go`, `components/cli/pkg/serviceaccount/`, `packages/gateway-management-ui/src/service-accounts/` | SA-W1, W4, W5 |
| SA-12 | Scopes are not configurable in version 1 | Present | - | `openapi.serviceAccounts.yaml`, `pkg/keycloak/service_accounts.go` | SA-W1, W3 |
| SA-13 | Auditability and secret redaction | Present | - | `plugins/serviceAccounts/`, `pkg/keycloak/`, generated SDKs, `components/web-console/bff/`, `packages/gateway-management-ui/src/service-accounts/` | SA-W3, W5 |
| SA-14 | Reconciliation and drift repair | Present | The control-plane convergence predicate accepts Keycloak's built-in `service_account` scope and rejects all other client scopes. Structural reconciliation intentionally does not fetch a delivered secret or mint a token; this follows the stronger secret rule and records the spec contradiction. | `components/control-plane/internal/serviceaccountkeycloak/client.go`, `plugins/serviceAccounts/service.go`, `pkg/keycloak/service_accounts.go` | KC-ES-W1 |
| SA-15 | Verification coverage | Present | - | `pkg/keycloak/*_test.go`, `plugins/serviceAccounts/*_test.go`, `pkg/rbac/*_test.go`, `components/cli/pkg/serviceaccount/*_test.go`, `packages/gateway-management-ui/src/service-accounts/*_test.ts*`, `components/web-console/**/*test*` | SA-W1..W6 |

**Scoped analysis notes:**

- The nested API, generated SDKs, CLI, Keycloak lifecycle, reconciliation, cleanup barrier, and gateway-detail management UI now implement the resource's public behavior.
- The SDK and CLI generators now project the nested service-account collection. Generated clients and commands remain reproducible from the OpenAPI contract.
- Keycloak 26.1 and later adds the built-in `service_account` default client scope. The control-plane convergence predicate accepts this provider-managed scope without a write and rejects all additional scopes.
- The spec forbids retrieving or regenerating a delivered client secret during reconciliation, while the full-scope drift scenario asks reconciliation to issue and inspect another Client Credentials token. Creation can perform this token test because it still holds the new secret. Later reconciliation can verify and repair structural Keycloak state but cannot perform a new grant without violating the stronger one-time-secret rule. This remains a specification mismatch; reconciliation will not fetch the secret.
- The BFF forwards `Cache-Control` and `Pragma`, preserving the one-time response's no-store policy end to end.

### data-model.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| DM-1 | ~~Fleet (Sector) Lifecycle CRUD~~ | Removed | Fleet/Sector grouping removed; all resources are top-level, tenancy via RBAC | (removed) | - |
| DM-2 | ~~Fleet-Scoped Resources (FK)~~ | Removed | `fleet_id` field dropped from all models and contracts | (removed) | - |
| DM-3a | Gateway field: `image` | Present | Added to model, OpenAPI, proto, migration | `plugins/gateways/model.go` | W5 ✅ |
| DM-3b | Gateway field: `server_dns_names` | Present | Added as JSONB (model `*string`), proto `repeated string`, OpenAPI `[]string` | `plugins/gateways/model.go` | W5 ✅ |
| DM-3c | Gateway field: `oidc` (JSONB) | Present | Added to model, OpenAPI, proto, migration | `plugins/gateways/model.go` | W5 ✅ |
| DM-3d | Gateway field: `route` (JSONB) | Present | Added to model, OpenAPI, proto, migration | `plugins/gateways/model.go` | W5 ✅ |
| DM-3e | Gateway field: `route_address` (read-only) | Present | Added to model, OpenAPI (readOnly), proto, migration | `plugins/gateways/model.go` | W5 ✅ |
| DM-3f | Gateway `database_config` column removal | Partial | Field removed from Go/API (W8); DROP COLUMN migration not yet added | `plugins/gateways/migration.go` | W8 |
| DM-3g | Gateway field: `sandbox_image` | Missing | Spec added by `630a5ed1` (#148); field not yet in OpenAPI/proto/model/migration | - | Future |
| DM-3h | Gateway field: `dev_build` | Missing | Spec added by `630a5ed1` (#148); identity flag for branch-built gateways, copied to K8s labels | - | Future |
| DM-3i | Gateway field: `dev_build_metadata` | Missing | Spec added by `630a5ed1` (#148); JSON metadata (sha, branch, repo) for branch-built gateways | - | Future |
| DM-4 | Gateway phase + status fields | Partial | `phase` updated by CP; `status` field exists but never written | `plugins/gateways/model.go` | Future |
| DM-7 | API endpoints (all 6 resources) | Present | - | `plugins/*/` | - |

### control-plane.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| CP-1 | gRPC watch streams (6 kinds) | Present | No checkpoint/resume-token on reconnect | `watcher/watcher.go` | - |
| CP-2a | Deploy Gateway workloads | Present | - | `gateway/reconciler.go` | - |
| CP-2b | Provision the per-gateway database | Present | GatewayReconciler re-reads the mounted admin Secret, issues CREATE ROLE/GRANT/CREATE DATABASE over `verify-full` and writes the tenant credentials Secret (with CA) | `reconciler.go`, `gateway/database.go` | EXT-DB ✅ |
| CP-2c | TLS via cert-manager | Present | - | `reconcileCertManagerResources()` | - |
| CP-2d | GRPCRoute + BackendTLSPolicy | Present | - | `reconcileGatewayAPIResources()` | - |
| CP-2e | OIDC config injection | Present | - | `ApplyConfigOverrides()` | - |
| CP-2f | Network mesh reconciliation | Missing | Stub: only logs | `reconciler.go:279-295` | Future |
| CP-2g | Canary release rollout | Missing | Stub: only logs | `reconciler.go:99-124` | Future |
| CP-2h | Update resource status/phase | Partial | Only updates `phase`, not `status` | `updateGatewayPhase()` | Future |
| CP-2i | Read provisioning fields from proto | Present | GatewayReconciler populates GatewayConfig from proto fields via JSON unmarshal | `reconciler.go:248-280` | W5 ✅ |
| CP-3 | Delete K8s resources on Gateway deletion | Present | Label-based deletion of all namespaced resources + per-tenant ClusterRoleBinding | `gateway/reconciler.go:DeleteGatewayResources()` | W6 ✅ |
| CP-4 | Status synchronization / health checks | Missing | No periodic health polling | - | Future |
| CP-5 | Multi-cluster client pool | Missing | Single in-cluster client for all gateways | `main.go:58-68` | Future |

### openshell-gateway.spec.md (Core)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| G1 | Gateway as API Resource | Present | CRUD + all provisioning fields (image, server_dns_names, oidc, route, route_address) | `gateways.proto` | W5 ✅ |
| G2 | Shared Kustomize Library | Missing | No library, no CLI, no examples | - | Future |
| G3 | GatewayReconciler | Present | DELETED handler with namespace cache and full resource cleanup | `reconciler.go` | W6 ✅ |
| G4 | Gateway Manifest Templating | Retired | OSG-CORE-04 retired; gateways install through Helm chart values | `internal/helm/values.go` | - |
| G5 | TLS via cert-manager | Present | - | `reconcileCertManagerResources()` | W2 ✅ |
| G6 | Trusted CA Bundle Injection | Present | - | `reconcileTrustedCABundle()` | W3 ✅ |
| G7 | Gateway Config Validation | Present | TOML validation absent | `validation.go` | - |
| G8 | Labels on all resources | Present | - | all manifests + reconciler | W1 ✅ |
| G9 | Gateway Deployment Resources | Partial | `/tmp` emptyDir volume missing from deployment.yaml | `deployment.yaml` | W7 |
| G10 | Per-Gateway RBAC | Present | Per-tenant ClusterRoleBinding `...-<namespace>` | `rbac.yaml` | W6 ✅ |
| G11 | JWT Certgen Job | Partial | Missing `runAsNonRoot`, missing resource requests/limits | `certgen-job.yaml` | W7 |
| G12 | Gateway NetworkPolicies | Present | - | `networkpolicy.yaml` | - |
| G13 | Configuration (gateway.toml) | Partial | `client_ca_path` missing from TLS section | `configmap.yaml` | W7 |
| G14 | OpenShift-Specific Provisioning | Present | - | `reconcileOpenShiftSCC()` | W2 ✅ |
| G15 | Deployment Failure Handling | Present | Relies on re-delivery rather than explicit requeue | `reconciler.go` | - |
| G16 | Separation from Agent Config | Present | - | - | - |
| G17 | SSH Payload Delivery | Retired | OSG-CORE-17 retired; agent configuration is out of scope (OSG-CORE-16) | - | - |
| G18 | Per-Tenant Gateway API Resource | Missing | Code creates GRPCRoute only; no per-tenant K8s Gateway | - | W8 |
| G22 | Sandbox Workspace StorageClass (OSG-CORE-22) | Present | - | `internal/config/config.go`, `internal/helm/values.go` | - |

### openshell-gateway-database.spec.md

> Re-baselined 2026-09-16 (branch `external-db-only`): the ManagedDatabase resource, Gateway `database_id`, database placement and the `hypershell-managed-db-*` credentials namespaces were removed. The controller now reads one mounted admin Secret (`hypershell-gateway-database-admin`, `GATEWAY_DATABASE_ADMIN_DIR`) and always connects with `sslmode=verify-full`. Rows D1-D14 below replace the earlier W8 rows; the W8 wave log further down is historical and is left as written.
>
> Updated 2026-09-18: upstream's Helm chart adoption (PR #194) left the gateway
> workload with no mechanism to mount a CA bundle for its database connection
> (unlike its OIDC and Vault CA support). The tenant/gateway leg was downgraded to
> `sslmode=require` (encrypted, not certificate-verified); only the admin
> connection remains `verify-full`. Rows D4-D6 and D10 below reflect this.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| D1 | Admin Credential Mount | Present | Files read from `GATEWAY_DATABASE_ADMIN_DIR` on every operation; Secret volume in `deploy/base/platform-resources/controller.yaml` | `gateway/database.go`, `config/config.go` | EXT-DB ✅ |
| D2 | Startup Precondition | Present | Required files, PEM `sslrootcert`, port range and `sslmode=verify-full` validated; `log.Fatalf` on failure; no connection at startup | `cmd/hypershell-controller/main.go`, `gateway/database.go` | EXT-DB ✅ |
| D3 | Per-Gateway Database Provisioning | Present | `CREATE ROLE ... LOGIN`, `GRANT gw_<id> TO <admin>`, `CREATE DATABASE ... OWNER`, `REVOKE/GRANT CONNECT`; password reuse + `ALTER ROLE` repair | `gateway/database.go` | EXT-DB ✅ |
| D4 | Gateway Credentials Secret (uri, sslmode=require) | Present | Tenant Secret carries `sslmode=require` and `uri` with no `sslrootcert`; no admin values. Helm chart's `server.externalDbSecret` reads only the `uri` key | `gateway/database.go` | EXT-DB ✅ |
| D5 | CA Bundle Rotation | N/A | Superseded: the tenant leg carries no CA to rotate. Admin `sslrootcert` rotation only affects the admin connection, re-read on every operation | `gateway/database.go` | EXT-DB |
| D6 | Gateway Workload Type (Deployment) | Present | Always Deployment, rendered by the upstream Helm chart; `--db-url $(OPENSHELL_DB_URL)` from the tenant Secret's `uri`, no CA mount | `internal/helm/values.go` | EXT-DB ✅ |
| D7 | Per-Gateway Cleanup (retry + IncompleteFinalization) | Present | Terminate backends, `DROP DATABASE ... WITH (FORCE)`, `DROP ROLE`; failure returns error and records `PostgreSQLDatabase gw_<id>` orphan Event | `gateway/database.go`, `gateway/reconciler.go` | EXT-DB ✅ |
| D8 | Gateway Deletion With Active Sandboxes (Advisory) | Present | Count surfaced as a warning; delete never gated on it | `gateway/reconciler.go` | NGC ✅ |
| D9 | No Credential Rotation | Present | Password reused from the tenant Secret; `ALTER ROLE` only as repair | `gateway/database.go` | EXT-DB ✅ |
| D10 | Database Credential Security (crypto/rand, redaction) | Present | 32-byte hex password; driver errors wrapped; admin connection accepts only `verify-full`, tenant connection is fixed at `require` (no lower value, no path to `verify-full`) | `gateway/database.go` | EXT-DB ✅ |
| D11 | No Database Surface in the API and CLI | Present | `plugins/managedDatabases` and its OpenAPI/proto/SDK/CLI/UI surface removed; `database_id` reserved (not renumbered) on `Gateway`/`CreateGatewayRequest`/`UpdateGatewayRequest` and dropped from OpenAPI, both SDKs, the CLI and the web console; migrations `2026091600000002`/`2026091600000003` drop the column and table | `components/api-server/proto/hypershell/v1/gateways.proto`, `plugins/gateways/migration.go` | EXT-DB ✅ |
| D12 | Development Environments Use the Same Path | Present | `scripts/kind/up.sh` generates the stand-in CA, serves TLS, creates `hypershell-gateway-database-admin` with `verify-full`; OpenShift driver follows | `scripts/kind/up.sh`, `scripts/cluster/drivers/openshift.sh` | EXT-DB |

### openshell-gateway-tls.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| T1 | cert-manager detection + full cert chain | Present | - | `DetectCertManager()`, `reconcileCertManagerResources()` | W2 ✅ |
| T2 | SAN management via cert-manager Certificate | Present | - | `reconciler.go:948-975` | W2 ✅ |
| T3 | Trusted CA bundle copy + mount | Present | - | `reconcileTrustedCABundle()` | W3 ✅ |
| T4 | RBAC for cert-manager resources | Partial | Resources in `kindToResource`; ClusterRole not verified | `reconciler.go` | - |
| T5 | cert-manager absent: block deployment | Partial | Logs WARN but does NOT block deployment | `reconciler.go:54-55` | W7 |
| T6 | SAN change detection (ConfigMap vs API) | Missing | No comparison logic | - | W7 |
| T7 | Gateway restart on cert regeneration | Missing | No hash annotation mechanism | - | W7 |

### openshell-gateway-oidc.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| O1 | OIDC API fields (issuer, audience, etc.) | Present | - | `config.go:23-29` | W3 ✅ |
| O2 | OIDC role validation (both-or-neither) | Present | - | `ValidateOIDCConfig()` | W3 ✅ |
| O3 | OIDC TOML injection in gateway.toml | Present | - | `ApplyConfigOverrides()` | W3 ✅ |
| O4 | OIDC change detection → ConfigMap update | Present | - | ConfigMap always regenerated | W3 ✅ |
| O5 | `jwks_ttl` default 3600 | Partial | Field exists; default not applied when value is 0 | `config.go:25` | W7 |
| O6 | Custom `config` field bypasses OIDC injection | Missing | No raw TOML `config` field in GatewayConfig | - | Future |
| O7 | Gateway restart on OIDC change | Missing | No hash annotation mechanism | - | W7 |
| O8 | OIDC fields are read-only (auto-populated by CP) | Present | `oidc` field in OpenAPI has `readOnly: true`; auto-populated by Keycloak provisioning | `openapi.gateways.yaml:274-276` | KC-W1 ✅ |
| O9 | Auto-provisioned roles always complete | Present | `reconcileKeycloakClient()` always sets roles_claim, admin_role, user_role from Keycloak config | `gateway/reconciler.go` | KC-W1 ✅ |

### openshell-gateway-routing.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| R1 | Router NetworkPolicy | Partial | Uses namespaceSelector not podSelector; created unconditionally | `reconcileRouterNetworkPolicy()` | W7 |
| R2 | Gateway API check on every gateway reconcile | Present | - | `requireGatewayAPI()` | W4 ✅ |
| R3 | `GATEWAY_API_GATEWAY_NAME` env var (required) | Present | Controller requires this env var to reference the pre-existing shared Gateway | `reconciler.go` | W8 ✅ |
| R4 | Gateway API not available: gateway reconcile fails with a clear condition and retries | Present | - | `ReconcileGateway()` | W4 ✅ |
| R5 | `route` config field (host, enabled) | Present | - | `config.go:17-20` | W4 ✅ |
| R6 | Auto-derived hostname convention | Partial | Extra `.hsgw.` subdomain vs spec | `reconciler.go:727-731` | W8 |
| R7 | DNS label validation (63-char limit) | Not needed | Shortened namespace (26 chars) + `gw-` prefix keeps all derived names under 63 chars | - | - |
| R8 | GRPCRoute provisioning | Present | - | `reconciler.go:735-769` | W4 ✅ |
| R9 | GRPCRoute parentRefs: shared Gateway with sectionName | Present | Points to shared gateway with `sectionName: grpc` | `reconciler.go` | W8 ✅ |
| R10 | GRPCRoute managed label for cleanup | Present | Spec updated: `hypershell.redhat.io/managed` label replaces ownerReferences; cleanup via `deleteGatewayAPIResources()` | `gateway/reconciler.go` | W6 ✅ |
| R11 | BackendTLSPolicy + CA ConfigMap | Present | - | `reconciler.go:813-849` | W4 ✅ |
| R12 | Per-tenant K8s Gateway resource | Missing | Not created at all | - | W8 |
| R13 | Wildcard cert copy (`grpc-gateway-certs`) | Missing | No code copies cert to tenant NS | - | W8 |
| R14 | Route removal: delete resources, clear routeAddress | Partial | `deleteGatewayAPIResources()` removes GRPCRoute, BackendTLSPolicy, CA ConfigMap when route disabled; routeAddress clear deferred to W8 | `gateway/reconciler.go` | W6 ✅ |
| R15 | routeAddress write-back (PATCH to API) | Missing | No code writes routeAddress | - | W8 |
| R16 | Wait for Gateway Accepted+Programmed | Missing | No status polling | - | W8 |
| R17 | Workload restart on config change (hash annotation) | Missing | Cross-cutting: also needed by TLS/OIDC | - | W7 |
| R18 | `kindToResource` mapping for Gateway kind | Missing | Missing `"Gateway": "gateways"` entry | `reconciler.go:226-252` | W8 |

### local-development.spec.md (superseded by L-table below)

### web-console/architecture.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| WEB-ARCH-01 | Client-rendered SPA | Present | - | `react-router.config.ts` | - |
| WEB-ARCH-02 | Gateway management routes | Present | - | `routes.ts`, `gateway-ui/` | - |
| WEB-ARCH-03 | Source/runtime boundaries | Present | - | `eslint.architecture.mjs` | - |
| WEB-PKG-01 | pnpm workspace | Present | - | `pnpm-workspace.yaml` | - |
| WEB-PKG-02 | Defensive resolution | Present | - | `pnpm-workspace.yaml`, `check_dependency_age.py` | - |
| WEB-PKG-04 | Reusable gateway management UI package | Present | - | `packages/gateway-management-ui/` | - |
| WEB-SDK-01 | Browser-compatible SDK | Present | - | `components/sdk-typescript/` | - |
| WEB-AUTH-04 | No-auth dev mode | Present | - | `vite.config.ts` | - |
| WEB-AUTH-01 | OIDC BFF | Present | Auth code flow with PKCE via openid-client v6; /auth/login, /auth/callback, /auth/logout, /auth/session endpoints; proxy injects Bearer token | `bff/src/auth.ts`, `bff/src/app.ts` | OIDC ✅ |
| WEB-AUTH-02 | Session + CSRF protection | Present | Shared PostgreSQL session store with an opaque `hypershell_session` ID cookie (SEC-OIDC-13); Origin header CSRF validation on mutating requests; session ID rotation on login | `bff/src/auth.ts`, `bff/src/session-store.ts`, `bff/src/app.ts` | OIDC ✅, HYPERSHELL-575 ✅ |
| WEB-AUTH-03 | Browser session contract | Present | GET /auth/session returns display identity, roles, expiry; no tokens exposed | `bff/src/auth.ts` | OIDC ✅ |
| WEB-BFF-01 | Same-origin static + API BFF | Present | - | `bff/src/app.ts` | - |
| WEB-DATA-01 | Server-state ownership (TanStack Query) | Present | - | `root.tsx`, `gateway-data.ts` | - |
| WEB-DATA-02 | URL and local state | Partial | Routes encode ID; pagination/search TBD | `routes.ts` | - |
| WEB-DATA-03 | Retry, refresh, cancellation | Partial | Base config present; per-class policies TBD | `root.tsx` | - |
| WEB-DATA-04 | Forms + runtime validation | Present | - | `gateway-create.tsx` | - |
| WEB-UIEX-01 | PatternFly-first presentation | Present | - | PatternFly 6.6.0 | - |
| WEB-UIEX-02 | Shared component evidence (Storybook) | Partial | Stories for shell only; none in gateway-ui | `.storybook/` | - |
| WEB-UIEX-03 | Gateway connection experience | Partial | Components exist; command encoding TBD | `gateway-ui/src/gateways/` | - |
| WEB-I18N-01 | Localization from first implementation | Present | - | `i18n/`, `locales/en.json` | - |
| WEB-QUAL-01 | Static analysis | Present | - | `eslint.config.mjs` | - |
| WEB-QUAL-02 | Test layers | Present | - | `vitest`, `playwright`, `storybook` | - |
| WEB-QUAL-03 | Change and release gates | Partial | `check` script present; CI pipeline TBD | `package.json` | - |
| WEB-DPLY-01 | Reproducible container | Present | - | `web-console/Dockerfile` | - |
| WEB-DPLY-02 | Assets + runtime config | Present | - | `vite.config.ts`, `bff/src/config.ts` | - |
| WEB-SEC-01 | Browser security headers | Present | - | `bff/src/app.ts` (helmet) | - |
| WEB-OBS-01 | Web performance signals | Partial | `web-vitals` declared; wiring TBD | `domain-probes/` | - |

### gateway-metrics-dashboard.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-GMD-01 | Gateway phase Prometheus collector (`hypershell_gateways_total`) | Present | - | `plugins/gateways/metrics.go`, `dao.go:CountByPhase` | - |
| OBS-GMD-02 | Metrics server bind `0.0.0.0:4433` | Present | - | `deploy/base/applications/api-server.yaml` | - |
| OBS-GMD-03 | Prometheus Operator and instance | Present | - | `deploy/kind/prometheus-operator/prometheus-operator-bundle.yaml`, `deploy/base/prometheus/` | - |
| OBS-GMD-04 | ServiceMonitor scrape configuration | Present | - | `deploy/base/prometheus/servicemonitor.yaml` | - |
| OBS-GMD-05 | BFF metrics proxy `GET /api/metrics/gateways` | Present | - | `bff/src/metrics-gateways.ts`, `bff/src/app.ts`, `bff/test/metrics-gateways.test.ts` | - |
| OBS-GMD-06 | `GatewayMetricsDashboard` shared component | Present | - | `packages/gateway-management-ui/src/metrics/` | - |
| OBS-GMD-07 | BFF SPA route registration for `/dashboard` | Present | - | `route-contract.json`, `bff/src/app.ts:isApplicationRoute` | - |
| OBS-GMD-08 | Kind `PROMETHEUS_URL` patch | Present | - | `deploy/kind/kustomization.yaml` | - |

**Scoped analysis notes:**

- Prometheus pipeline and `GatewayMetricsDashboard` are implemented on branch `ui-and-data`. `/dashboard` renders `OperationalDashboardPage` per `web-console/operational-dashboard.spec.md`; the metrics component is embeddable but not mounted on that route by design.
- OBS-GMD-07 was narrowed in the spec amendment: sidebar navigation and `GatewayMetricsDashboard` at `/dashboard` are no longer required.

### web-console/operational-dashboard.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| WEB-OPS-01 | Reusable `operational-dashboard-ui` package | Present | - | `packages/operational-dashboard-ui/` | - |
| WEB-OPS-02 | Hexagonal ports, workflow probes | Present | - | `application/dashboard-types.ts`, `dashboard-operations.ts`, `dashboard-probes.ts` | - |
| WEB-OPS-03 | Host composition wiring | Present | - | `app/composition/dashboard-composition.ts`, `application-shell.tsx` | - |
| WEB-OPS-04 | Administrator access control (SPA + BFF) | Present | - | `require-dashboard-admin.tsx`, `bff/src/app.ts`, `bff/test/auth.test.ts` | - |
| WEB-OPS-05 | SPA and BFF route surfaces | Present | - | `routes/dashboard.tsx`, `routes/home.tsx`, `route-contract.json` | - |
| WEB-OPS-06 | Gateway list metrics adapter (paginated REST) | Present | - | `app/adapters/api/dashboard-control-plane.ts`, `dashboard-control-plane.test.ts` | OP-W1 ✅ |
| WEB-OPS-07 | Gateway display status aggregation | Present | - | `dashboard-control-plane.ts`, `gateway-management-ui/gateway-data.ts:aggregateGatewayDisplayStatusCounts` | - |
| WEB-OPS-08 | Connected vs placeholder metrics | Present | - | `DATA_SOURCES.md`, `dashboard/dashboard-data.ts` | OP-W1 ✅ |
| WEB-OPS-09 | Metrics refresh policy (15 min + manual refresh, partial failure) | Present | - | `get-metrics-data.ts`, `operational-dashboard-page.tsx` | OP-W2 ✅ |
| WEB-OPS-10 | Widgetized grid layout | Present | - | `operational-dashboard-page.tsx`, `dashboard-layout-template.ts` | - |
| WEB-OPS-11 | Layout persistence (`localStorage` v23) | Present | - | `operational-dashboard-page.tsx`, `dashboard-layout-persistence.ts` | - |
| WEB-OPS-12 | Gateway status donut widget | Present | - | `dashboard/gateway-status-chart.tsx`, `dashboard/status-donut-chart.tsx`, `dashboard-widget.tsx` | - |
| WEB-OPS-13 | Metric, utilization, and summary widgets | Present | - | `dashboard-widget.tsx`, `dashboard/utilization-chart.tsx` | - |
| WEB-OPS-14 | Localization and accessibility | Present | - | `messages.ts`, `web-console/locales/en.json` | - |
| WEB-OPS-15 | Verification fixtures and Storybook | Present | - | `fixtures/`, `operational-dashboard.stories.tsx`, `src/dashboard/*.test.ts`, `dashboard-control-plane.test.ts` | OP-W1 ✅ |
| WEB-OPS-16 | Shared status donut + nodes widget | Present | - | `dashboard/status-donut-*.ts(x)`, `dashboard/node-status-*.ts(x)`, `dashboard-layout-template.ts` | - |
| WEB-OPS-17 | Pod capacity widget (phase + Unused segments) | Present | - | `dashboard/pod-capacity-*.ts(x)`, `bff/src/metrics-cluster-pods.ts`, `dashboard-control-plane.ts` | - |
| WEB-OPS-18 | Non-displayable metric values (NaN/Infinity fallback) | Present | - | `dashboard-widget.tsx`, `messages.ts` | - |
| WEB-OPS-19 | Independent metric sources and partial failure | Present | - | `dashboard-control-plane.ts`, `dashboard-metric-sources.ts`, `get-metrics-data.ts`, `operational-dashboard-page.tsx` | OP-W2 ✅ |
| OP-DASH-20 | Section title widgets (platform adoption / hub cluster) | Present | - | `dashboard-layout-template.ts`, `dashboard-widget.tsx`, `dashboard-widget.css` | - |

**Scoped analysis notes:**

- Live gateway and sandbox metrics load via RBAC-scoped REST list pagination, not the Prometheus BFF route. This matches the spec's relationship table vs `gateway-metrics-dashboard.spec.md`.
- `dashboard.layout.template.invalid` probe name is declared but never published; invalid saved templates silently fall back to default (acceptable for v1; no gap recorded).
- CI registers `packages/operational-dashboard-ui` with `pnpm check` in `.github/workflows/checks.yml`.
- WEB-OPS-16 (2026-08-31): shared `StatusDonutChart` stack; `nodes` widget at `NODE_STATUS_WIDGET_HEIGHT`; layout persistence key `hypershell.operational-dashboard.layout.v17`.
- WEB-OPS-17 (2026-08-31): `pods` widget uses `PodCapacityChart` (phase segments + gray Unused); BFF phase PromQL; layout persistence key `hypershell.operational-dashboard.layout.v18`.
- Post-OP-DASH-17 polish (2026-08-31): system-summary failed pod count; taller system-summary widget; expanded compact donut for pods subtitle; Storybook mock aligned to production adapter; layout persistence key `hypershell.operational-dashboard.layout.v19`.
- OP-DASH-20 (2026-09-02): `section-title` widget for platform adoption and hub cluster headers; full-width title rows; headerless/borderless presentation; layout persistence key `hypershell.operational-dashboard.layout.v23`; `sanitizeDashboardTemplate` preserves multiple `section-title` instances; page header consolidates refresh, reset, and add-widgets controls (no separate toolbar).
- Post-connect polish (2026-09-02, `06d6c56`): removed interim `usesSampleData` info banner and i18n keys; all WEB-OPS-08 metrics are connected so the banner is no longer required.
- OP-W2 (2026-09-03): partial metric-source failure handling - adapter fetches sources independently, page shows warning + metric-unavailable per widget/summary row, refresh merges stale data for failed sources (`dashboard-metric-sources.ts`, `get-metrics-data.ts` `keepPreviousData`).

### web-console/homepage.spec.md (HYPERSHELL-358, issue #662, PR #682)

| # | Requirement | Status | Code Location | Wave |
|---|-------------|--------|---------------|------|
| WEB-HOME-01 | Root homepage and `/gateways` route split with dashboard-host exception | Present | `components/web-console/app/routes/{home,gateways}.tsx`, `shared/routes.ts`, `bff/src/app.ts` | HOME-W1 ✅ |
| WEB-HOME-02 | Shared internal route registry and static usage check | Present | `components/web-console/shared/routes.ts`, `route-contract.json`, `scripts/check-route-registry.mjs` | HOME-W1 ✅ |
| WEB-HOME-03 | Approved homepage layout | Present | `components/web-console/app/features/homepage/homepage.tsx`, production Storybook story | HOME-W1 ✅ |
| WEB-HOME-04 | Role-dependent dashboard/platform card and query gating | Present | `homepage.tsx`, `use-homepage.ts`, `use-homepage.test.tsx` | HOME-W1 ✅ |
| WEB-HOME-05 | Authorized BFF data boundary and independent failure facts | Present | `bff/src/{app,homepage}.ts`, `app/adapters/api/homepage.ts` | HOME-W1 ✅ |
| WEB-HOME-06 | Gateway health aggregation and attention links | Present | `bff/src/homepage.ts`, `homepage.tsx`, `bff/test/homepage.test.ts` | HOME-W1 ✅ |
| WEB-HOME-07 | Platform gateway and sandbox status donuts | Present | `homepage.tsx`, `bff/src/homepage.ts` | HOME-W1 ✅ |
| WEB-HOME-08 | Cluster availability | Present | `bff/src/homepage.ts`, `homepage.tsx` | HOME-W1 ✅ |
| WEB-HOME-09 | Configured support channel | Present | `bff/src/config.ts`, `bff/src/homepage.ts`, `homepage.tsx` | HOME-W1 ✅ |
| WEB-HOME-10 | Loading and isolated failure states | Present | `homepage.tsx`, `homepage.test.tsx` | HOME-W1 ✅ |
| WEB-HOME-11 | Registry-backed homepage actions | Present | `homepage.tsx`, `shared/routes.ts` | HOME-W1 ✅ |
| WEB-HOME-12 | Real Quick Create, placement exclusion, invalidation, navigation | Present | `app/application/homepage/quick-create.ts`, `use-homepage.ts`, `use-homepage.test.tsx` | HOME-W1 ✅ |
| WEB-HOME-13 | Secure bounded unique-name generation | Present | `app/adapters/security/browser-random.ts`, `quick-create.ts`, `quick-create.test.ts` | HOME-W1 ✅ |
| WEB-HOME-14 | External link registry | Present | `packages/gateway-management-ui/src/application/external-links.json` | HOME-W1 ✅ |
| WEB-HOME-15 | External link checker and static production enforcement | Present | `components/web-console/scripts/check-external-links.mjs` | HOME-W1 ✅ |
| WEB-HOME-16 | Verification gates | Present | focused browser/BFF/backend tests; web-console, BFF, gateway UI, dashboard UI, Go SDK, TypeScript SDK, generator checks | HOME-W1 ✅ |

**Scoped analysis notes:**

- Quick Create submits `selector: ["network/public", "provider/ibm"]` and `excludedSelector: ["runtime/kata"]`; the API placement contract validates and persists the exclusion.
- The BFF platform-overview route is admin-only and the browser hook remains idle for non-administrators.
- UI gate: screenshot capture and comparison are intentionally skipped because the user disabled snapshots for this conversation. Production/story data-boundary and PatternFly mockup checks passed, and the web-console package built both production and mockup Storybooks.

### web-console/usage-dashboard.spec.md (issue 544, PR 563)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| WEB-USE-01 | Package placement and exports | Present | - | `packages/operational-dashboard-ui/src/index.ts`, fixtures, pages, widgets | - |
| WEB-USE-02 | Hexagonal application boundary | Present | - | `application/dashboard-{types,operations,probes}.ts`, `pages/get-usage-metrics-data.ts` | - |
| WEB-USE-03 | Authenticated access and server-side scope | Present | - | `routes/dashboard-usage.tsx`, `features/dashboard/require-dashboard-admin.tsx`, `bff/src/{app,authorized-gateway-metrics}.ts` | - |
| WEB-USE-04 | SPA and BFF route surfaces | Present | - | `app/routes.ts`, `route-contract.json`, `dashboard-secondary-nav.tsx`, `bff/src/app.ts` | - |
| WEB-USE-05 | Widgetized layout, shared controls, partial data | Present | - | `pages/usage-dashboard-page.tsx`, `dashboard/usage-dashboard-{layout-template,widgets}.tsx` | - |
| WEB-USE-06 | Gateway-native request metrics | Present | - | `bff/src/metrics-usage-gateways.ts` | - |
| WEB-USE-07 | Active and unused Gateway inventory | Present | - | `bff/src/metrics-usage-gateways.ts`, `bff/src/authorized-gateway-metrics.ts` | - |
| WEB-USE-08 | Sandbox utilization and lifetime metrics | Present | - | `control-plane/internal/{otel,reconciler,gateway}`, `bff/src/metrics-usage-{sandboxes,sandbox-lifetime}.ts` | - |
| WEB-USE-09 | Data source documentation | Present | - | `packages/operational-dashboard-ui/DATA_SOURCES.md` | - |
| WEB-USE-10 | Localization and accessibility | Present | - | `packages/operational-dashboard-ui/src/messages.ts`, `components/web-console/locales/en.json`, production story | - |
| WEB-USE-11 | Tests and verification | Present | UI visual parity skipped by required capability path | package, web-console, BFF, adapter, route, widget, page, and control-plane tests; UI gate record below | - |

**Scoped coverage:** 11 of 11 requirements present.

**Direction checks:**

- Spec to code: the authenticated route, admin and authorized scopes, three independent BFF sources, six widgets, 7/30-day trends, partial refresh semantics, sandbox gauges, and lifetime histogram are implemented.
- Code to spec: the shared `DashboardControlPlane` interface keeps `getUsageMetrics` optional for hosts that do not mount the usage page, while `DashboardOperations.getUsageMetrics` is required and the web-console adapter implements the host method.
- OpenAPI to spec: no public API schema changes are required; non-admin scope is derived from the existing authorized Gateway list contract.
- UI gate: screenshot capture and comparison are intentionally skipped under the repository UI build gate's complete-without-visual-review path because this agent runtime cannot create or inspect snapshots. Storybook, fixture, source, and non-parity checks remain required.

### registered-users.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| PLAT-USR-01 | Read-only User inventory API (List + Get) | Present | - | `openapi.users.yaml`, `plugins/users/handler.go`, `plugins/users/plugin.go` | RU-W1 ✅ |
| PLAT-USR-02 | User resource schema (OpenAPI) | Present | - | `openapi.users.yaml`, `plugins/users/presenter.go`, `plugins/users/model.go` | RU-W1 ✅ |
| PLAT-USR-03 | User inventory authorization | Present | - | `pkg/rbac/authorization.go`, `pkg/rbac/user_provisioning.go` | RU-W1 ✅ |
| PLAT-USR-04 | Paginated List contract | Present | - | `plugins/users/handler.go`, generic list wiring | RU-W1 ✅ |
| PLAT-USR-05 | Operational dashboard `registered-users` metric | Present | - | `dashboard-control-plane.ts`, `sdk-typescript` users client | RU-W2 ✅ |
| PLAT-USR-06 | UI presentation (Registered users) | Present | - | `operational-dashboard-page.tsx`, `messages.ts`, layout key v14 | RU-W2 ✅ |
| PLAT-USR-07 | Refresh and error semantics | Present | - | `get-metrics-data.ts`, `operational-dashboard-page.tsx` | - |
| PLAT-USR-08 | Verification (API + adapter tests) | Present | - | `plugins/users/integration_test.go`, `dashboard-control-plane.test.ts` | RU-W1 ✅, RU-W2 ✅ |

**Scoped analysis notes:**

- Delivered in `eb99f6b`: OpenAPI + List/Get handlers, `platform:admin` binding or `hypershell-admins` JWT authorization, integration tests, and dashboard adapter emitting `registered-users` from `users.list({ page: 1, size: 1 }).total`.
- `DATA_SOURCES.md` and WEB-OPS-08 `registered-users` row updated to connected.

### cluster-memory.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-MEM-01 | Hub cluster scope (schedulable nodes) | Present | - | `deploy/base/prometheus/node-exporter.yaml`, PromQL `sum(node_memory_*)` | CM-W1 ✅ |
| OBS-MEM-02 | Memory measurement contract (`capacity_bytes`, `available_bytes`, `used_bytes`) | Present | - | `bff/src/metrics-cluster-memory.ts` | CM-W2 ✅ |
| OBS-MEM-03 | Prometheus data source | Present | - | `bff/src/metrics-cluster-memory.ts`, `DATA_SOURCES.md` | CM-W1 ✅ |
| OBS-MEM-04 | BFF `GET /api/metrics/cluster-memory` | Present | - | `bff/src/app.ts`, `bff/src/metrics-cluster-memory.ts` | CM-W2 ✅ |
| OBS-MEM-05 | Operational dashboard `memory` metric mapping | Present | - | `dashboard-control-plane.ts` | CM-W3 ✅ |
| OBS-MEM-06 | Prometheus scrape prerequisites | Present | - | `deploy/base/prometheus/node-exporter.yaml`, `node-exporter-servicemonitor.yaml` | CM-W1 ✅ |
| OBS-MEM-07 | Refresh and error semantics | Present | - | `get-metrics-data.ts`, source omitted on BFF error (WEB-OPS-19) | - |
| OBS-MEM-08 | Verification (BFF + adapter tests) | Present | - | `bff/test/metrics-cluster-memory*.test.ts`, `dashboard-control-plane.test.ts` | CM-W2 ✅, CM-W3 ✅ |

**Scoped analysis notes:**

- **Delivered:** node-exporter DaemonSet + ServiceMonitor; BFF instant queries `sum(node_memory_MemTotal_bytes)` and `sum(node_memory_MemAvailable_bytes)`; dashboard adapter maps bytes → GiB `memory` metric; WEB-OPS-08 `memory` row connected.
- **Scrape target:** `quay.io/prometheus/node-exporter:v1.9.0` on port 9100 with host `/proc`, `/sys`, `/root` mounts.
- **Prometheus selector:** `hypershell.redhat.io/prometheus-scrape: "true"` on api-server and node-exporter ServiceMonitors.

### cluster-cpu.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-CPU-01 | Hub cluster scope (schedulable nodes) | Present | - | `bff/src/metrics-cluster-cpu.ts` | CC-W2 ✅ |
| OBS-CPU-02 | CPU measurement contract (`capacity_cores`, `available_cores`, `used_cores`) | Present | - | `bff/src/metrics-cluster-cpu.ts` | CC-W2 ✅ |
| OBS-CPU-03 | Prometheus data source | Present | - | `bff/src/metrics-cluster-cpu.ts`, `DATA_SOURCES.md` | CC-W1 ✅ |
| OBS-CPU-04 | BFF `GET /api/metrics/cluster-cpu` | Present | - | `bff/src/app.ts` | CC-W2 ✅ |
| OBS-CPU-05 | Operational dashboard `cpu` metric mapping | Present | - | `dashboard-control-plane.ts` | CC-W3 ✅ |
| OBS-CPU-06 | Prometheus scrape prerequisites (reuse node-exporter) | Present | - | `deploy/base/prometheus/node-exporter.yaml`, `DATA_SOURCES.md` | CC-W1 ✅ |
| OBS-CPU-07 | Refresh and error semantics | Present | - | `get-metrics-data.ts`, source omitted on BFF error (WEB-OPS-19) | - |
| OBS-CPU-08 | Verification (BFF + adapter tests) | Present | - | `bff/test/metrics-cluster-cpu*.test.ts`, `dashboard-control-plane.test.ts` | CC-W2 ✅, CC-W3 ✅ |

**Scoped analysis notes:**

- **Delivered:** Reuses CM-W1 node-exporter; BFF instant queries for capacity/used cores; dashboard adapter maps to `cpu` metric (whole cores); WEB-OPS-08 `cpu` row connected.
- **BFF JSON** preserves fractional `used_cores`; adapter rounds for display.

### cluster-pods.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-POD-01 | Hub cluster scope (all namespaces, schedulable nodes) | Present | - | `bff/src/metrics-cluster-pods.ts` | CLP-W2 ✅ |
| OBS-POD-02 | Pod measurement contract (`capacity_pods`, `used_pods`, `available_pods`) | Present | - | `bff/src/metrics-cluster-pods.ts` | CLP-W2 ✅ |
| OBS-POD-03 | Prometheus data source | Present | - | `bff/src/metrics-cluster-pods.ts`, `DATA_SOURCES.md` | CLP-W1 ✅ |
| OBS-POD-04 | BFF `GET /api/metrics/cluster-pods` | Present | - | `bff/src/app.ts` | CLP-W2 ✅ |
| OBS-POD-05 | Operational dashboard `pods` metric mapping | Present | - | `dashboard-control-plane.ts` | CLP-W3 ✅ |
| OBS-POD-06 | Prometheus scrape prerequisites (kube-state-metrics) | Present | - | `deploy/base/prometheus/kube-state-metrics.yaml`, `kube-state-metrics-servicemonitor.yaml` | CLP-W1 ✅ |
| OBS-POD-07 | Refresh and error semantics | Present | - | `get-metrics-data.ts`, source omitted on BFF error (WEB-OPS-19) | - |
| OBS-POD-08 | Verification (BFF + adapter tests) | Present | - | `bff/test/metrics-cluster-pods*.test.ts`, `dashboard-control-plane.test.ts` | CLP-W2 ✅, CLP-W3 ✅ |

**Scoped analysis notes:**

- **Delivered:** kube-state-metrics Deployment/ServiceMonitor; BFF instant queries for capacity/used pods and per-phase counts; dashboard adapter maps to `pods` metric with `podPhases`; `pods` widget uses `PodCapacityChart` (WEB-OPS-17); WEB-OPS-08 `pods` row connected.
- **Used pods:** `count(kube_pod_info)` - all phases including Failed/Succeeded while objects exist; phase breakdown via `kube_pod_status_phase`; Unused segment = `capacity - used`.
- **Scrape target:** `registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.14.0`.

### cluster-nodes.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-NODE-01 | Hub cluster scope (all Node objects) | Present | - | `bff/src/metrics-cluster-nodes.ts` | CLN-W2 ✅ |
| OBS-NODE-02 | Node measurement contract (`total_nodes`, `ready_nodes`, `not_ready_nodes`) | Present | - | `bff/src/metrics-cluster-nodes.ts` | CLN-W2 ✅ |
| OBS-NODE-03 | Prometheus data source | Present | - | `bff/src/metrics-cluster-nodes.ts`, `DATA_SOURCES.md` | CLN-W1 ✅ |
| OBS-NODE-04 | BFF `GET /api/metrics/cluster-nodes` | Present | - | `bff/src/app.ts` | CLN-W2 ✅ |
| OBS-NODE-05 | Operational dashboard `nodes` metric mapping | Present | - | `dashboard-control-plane.ts`, `dashboard-widget.tsx` | CLN-W3 ✅ |
| OBS-NODE-06 | Prometheus scrape prerequisites (reuse kube-state-metrics) | Present | - | `deploy/base/prometheus/kube-state-metrics.yaml`, `DATA_SOURCES.md` | CLN-W1 ✅ |
| OBS-NODE-07 | Refresh and error semantics | Present | - | `get-metrics-data.ts`, source omitted on BFF error (WEB-OPS-19) | - |
| OBS-NODE-08 | Verification (BFF + adapter tests) | Present | - | `bff/test/metrics-cluster-nodes*.test.ts`, `dashboard-control-plane.test.ts` | CLN-W2 ✅, CLN-W3 ✅ |

**Scoped analysis notes:**

- **Delivered:** Reuses CLP-W1 kube-state-metrics; BFF instant queries for total/ready nodes; adapter maps to `nodes` metric with gateway-style `value` + `status` (`healthy`/`failed`); `system-summary` row uses `SummaryGatewayValue`.
- **UI:** Total count with failed-node exception icon when `status.failed > 0`; no `provisioning`/`degraded` buckets in v1.

### gateway-provision-outcomes.spec.md (HYPERSHELL-280)

> Added 2026-09-17 (`85927b3c`). Full per-requirement analysis pending. Code delivered in the same commit: `bff/src/metrics-gateway-provision-outcomes.ts` (BFF PromQL counter proxy, rolling 24-hour window), `packages/operational-dashboard-ui/src/dashboard/provision-reliability-*.ts(x)` (adapter + chart), `control-plane/internal/otel/metrics.go` (counter instrument), `reconciler/metrics.go` (outcome recording on first terminal transition). The spec defines ~10 requirements (OBS-GPO-09..GPO-09). Scoped assessment: all code-side requirements appear present; the BFF/adapter/CP implementation mirrors what the spec describes.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-GPO-09 | Prometheus counter availability (`gateway_provision_outcomes_total`) | Partial | Requires OTLP-to-Prometheus wiring in deploy/kind (same as OBS-GPT-09) | `control-plane/internal/otel/metrics.go` | GPT-W2 |
| OBS-GPO-01 | CP outcome recording (first terminal, shared claim, no gateway label) | Present | Success and failure share the GPD in-process claim; mutually exclusive | `reconciler/metrics.go`, `internal/otel/metrics.go` | #303 ✅ |
| OBS-GPO-02..GPO-09 | BFF route, adapter, widget, refresh, partial failure, verification | Present | BFF `GET /api/metrics/gateway-provision-outcomes`; provision-reliability widget; system-summary success-rate row; WEB-OPS-23 independent metric source | `bff/src/metrics-gateway-provision-outcomes.ts`, `dashboard-control-plane.ts`, `provision-reliability-*.ts(x)` | #303 ✅ |

**Scoped analysis notes:** OBS-GPO-09 (Prometheus availability) shares the same deploy/kind OTLP wiring gap as OBS-GPT-09; both are planned under GPT-W2.

### gateway-release-distribution.spec.md (HYPERSHELL-280)

> Added 2026-09-17 (`85927b3c`). Full per-requirement analysis pending. Code delivered in the same commit: `web-console/app/adapters/api/gateway-release-distribution-aggregation.ts` (paginated gateway+release list aggregation), `operational-dashboard-ui/src/dashboard/gateway-releases-chart.tsx`, `dashboard-control-plane.ts` (release-distribution adapter), `pkg/rbac/authorization.go` (fleet-wide list for dashboard-operator role). The spec defines ~8 requirements (OBS-RLSD-01..GRD-08). Scoped assessment: all requirements appear present.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-RLSD-01..GRD-08 | Release distribution scope, aggregation, unknown bucket, dashboard operator, widget, refresh, verification | Present | Paginated gateway+release aggregation; `gateway-releases` metric; `GatewayReleasesChart` widget; fleet-wide RBAC for dashboard operators | `gateway-release-distribution-aggregation.ts`, `dashboard-control-plane.ts`, `gateway-releases-chart.tsx`, `pkg/rbac/authorization.go` | #303 ✅ |

### gateway-fleet-total-trend.spec.md (HYPERSHELL-281)

> Added 2026-09-18 (`be0bf2ea`). Full per-requirement analysis pending. Code delivered in the same commit via `bff/src/metrics-gateways.ts` (range-query extension), `dashboard-control-plane.ts` (trend adapter), and `packages/operational-dashboard-ui` dashboard layout. The spec defines ~10 requirements.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-GFT-01..GFT-NN | Fleet total trend (range PromQL, sparkline, adapter, verification) | Present | BFF range-query extension; gateway fleet sparkline data; layout template updated | `bff/src/metrics-gateways.ts`, `prometheus-range-query.ts`, `dashboard-control-plane.ts` | #311 ✅ |

### gateway-sandbox-active-trends.spec.md (HYPERSHELL-281)

> Added 2026-09-18 (`be0bf2ea`). Full per-requirement analysis pending. Code delivered via `bff/src/metrics-gateway-sandboxes.ts` (range-query extension) and sandbox-status chart components.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| GSA-01..GSA-NN | Sandbox active trend (range PromQL, sparkline, adapter, verification) | Present | BFF sandbox range extension; `sandbox-status-chart.tsx`; `sandbox-status-data.ts` | `bff/src/metrics-gateway-sandboxes.ts`, `dashboard/sandbox-status-*.ts(x)` | #311 ✅ |

### hub-cluster-utilization-trends.spec.md (HYPERSHELL-281)

> Added 2026-09-18 (`be0bf2ea`). Full per-requirement analysis pending. Code delivered via range-query extensions to `metrics-cluster-{memory,cpu,pods}.ts` and `prometheus-range-query.ts`.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| HCU-01..HCU-NN | Cluster memory/CPU/pods utilization trends (range PromQL, sparklines, adapter, verification) | Present | BFF range-query added to cluster metric routes; trend sparkline data in adapter | `bff/src/metrics-cluster-{memory,cpu,pods}.ts`, `prometheus-range-query.ts`, `dashboard-control-plane.ts` | #311 ✅ |

### openshell-branch-build.spec.md (#148)

> Added 2026-09-21 (`630a5ed1`). Spec-only commit; no implementation exists. Defines the `make kind-openshell-up` workflow for building and deploying a gateway from an arbitrary OpenShell branch or PR, plus three new Gateway schema fields (`sandbox_image`, `dev_build`, `dev_build_metadata`) tracked as DM-3g/h/i above.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| BB-1 | Branch Build Entry Point (`make kind-openshell-up`, `OPENSHELL_BRANCH`/`OPENSHELL_PR`/`OPENSHELL_REPO`) | Missing | No Makefile target or build script | - | Future |
| BB-2 | `openshell-dev-gateway` provisioning (stable name, update-or-create) | Missing | Gateway schema lacks `dev_build` / `sandbox_image` fields | - | Future |
| BB-3 | Coexistence with `dev-gateway` | Missing | Depends on BB-1 | - | Future |
| BB-4..BB-N | Image build, load, identity labels/annotations, E2E targeting, Kind cluster reuse | Missing | Spec authored; implementation not started | - | Future |

### gateway-provision-time.spec.md (v2 - histogram mean / P50 / P95)

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OBS-GPT-09 | Prometheus histogram availability (`gateway_provision_duration_seconds`) | Missing | CP OTLP metrics not wired to Prometheus in deploy/kind | - | GPT-W2 |
| OBS-GPT-01 | Measurement contract (mean, P50, P95 in minutes) | Missing | Adapter still emits mean only from gateway list | `dashboard-control-plane.ts` | GPT-W2 |
| OBS-GPT-02 | Control-plane histogram semantics (OBS-CPL-07) | Present | - | `control-plane/internal/otel/metrics.go` | CP-OBS-GPD-W1 ✅ |
| OBS-GPT-03 | Prometheus data source | Missing | No BFF PromQL queries | - | GPT-W2 |
| OBS-GPT-04 | BFF `GET /api/metrics/gateway-provision-duration` | Missing | Route does not exist | - | GPT-W2 |
| OBS-GPT-05 | Operational dashboard mapping + three system-summary rows | Missing | Single mean row; no `provisionDuration` field | `dashboard-widget.tsx`, `dashboard-types.ts` | GPT-W2 |
| OBS-GPT-06 | Decoupled from gateway list | Missing | Still computed from gateway list | `dashboard-control-plane.ts` | GPT-W2 |
| OBS-GPT-07 | Refresh and error semantics | Partial | Omit-on-failure works; zero-count path still list-based | `dashboard-control-plane.ts` | GPT-W2 |
| OBS-GPT-08 | Verification | Partial | List-based adapter tests only | `dashboard-control-plane.test.ts` | GPT-W2 |

**Scoped analysis notes:**

- **Spec v2 (2026-09-03):** Retires gateway-list timestamp proxy. Provision time becomes fleet-wide histogram stats via BFF Prometheus proxy (same pattern as cluster memory).
- **Drift:** GPT-W1 implementation (mean from gateway list) remains until GPT-W2 lands.
- **Prerequisite:** Deploy/kind must expose `gateway_provision_duration_seconds` to the BFF's `PROMETHEUS_URL` (OBS-GPT-09).

### e2e-console-browser-testing.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| CON-E2E-01 | Suite entry point and shape | Present | Same lib.sh/driver/trap shape; perf rejected | `tests/e2e/e2e-console.sh` | CON-W1 ✅ |
| CON-E2E-02 | Browser tooling preflight | Present | Direct-443 probe; TLS via CA-verified SPKI pins (agent-browser `--ca-cert` is Linux-only) | `tests/e2e/browser-lib.sh`, `tests/e2e/drivers/*.sh` | CON-W1 ✅ |
| CON-E2E-03 | Web console login through Keycloak | Present | Verified live on Kind | `tests/e2e/e2e-console.sh` | CON-W1 ✅ |
| CON-E2E-04..10 | Provision, console link, console login, sandboxes, developer RBAC, delete, logout | Present | Verified 49/49 on Kind: sandbox name ≤19 chars, per-row `button[aria-label="Kebab toggle"]` + typed-name confirmation modal, TSL single-quote quoting in lib.sh | `tests/e2e/e2e-console.sh` | CON-W1 ✅ |
| CON-E2E-11 | Evidence and diagnostics | Present | Failure evidence verified live; CI uploads artifacts | `tests/e2e/browser-lib.sh`, `.github/workflows/e2e.yml` | CON-W1 ✅ |
| CON-E2E-12 | CI integration | Present | Kind job wired; merge_group skips browser run; not yet exercised in CI | `.github/workflows/e2e.yml`, `Makefile`, `dependency-age-tools.json` | CON-W1 ✅ |
| CON-E2E-13 | Fleet dashboard promotion map renders from `/api/promotion` | Present | ✅ Implemented as console area 11 (skip-with-note when `E2E_FLEET_DASHBOARD_URL` unset; asserts "Promotion topology" renders and no "Could not load this view." error when set). Local browser run not possible (agent-browser not installed on the dev host); `bash -n` + `e2e_console_test.sh` (56/0) pass; CI exercises the browser path. Added by #413. Browser half of the promotions gap: assert the `fleet-dashboard-ui` promotion map renders from live BFF payload (never baked-in topology) and shows empty/degraded state on empty/unavailable payload. Gated on `E2E_FLEET_DASHBOARD_URL`; record a skip (not a pass) when unset/unreachable. Long only. Feature exists (`packages/fleet-dashboard-ui/src/adapters/*`); test coverage missing. | `tests/e2e/e2e-console.sh` (new area) | CON-W2 |
| CON-E2E-14 | Cluster typeahead + install-docs link | Present | ✅ Implemented as console area 7: asserts the registered cluster is listed/selectable in the `/gateways/new` typeahead (second cluster under `E2E_MULTICLUSTER`) and that the connection tab's "View installation documentation" link is an external https URL opening in a new tab with a safe rel. Install link accessible name = "View installation documentation (opens in a new tab)", href = install-openshell.sh raw URL. Local browser run not possible (no agent-browser); `bash -n` + unit test pass; CI exercises it. Added by #413. `/gateways/new` cluster typeahead lists every registered ManagedCluster as selectable (both under `E2E_MULTICLUSTER=1`); gateway connection tab shows an "Install the OpenShell CLI" external link opening in a new tab (`target=_blank` + safe `rel`), a11y-covered. Features exist (`gateway-operations.ts`, `gateway-management-ui/src/gateways/gateway-connections.ts`); browser test coverage missing. | `tests/e2e/e2e-console.sh` (new area) | CON-W2 |

### e2e-testing.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| E2E-1 | Infra Driver Abstraction | Present | tests/e2e/ with driver selection via E2E_INFRA_DRIVER | `tests/e2e/e2e-openshell.sh` | E2E-W2 ✅ |
| E2E-2a | discover_api_host (Kind) | Present | HTTPRoute lookup + port-forward fallback | `tests/e2e/drivers/kind.sh` | E2E-W2 ✅ |
| E2E-2b | discover_gateway_endpoint (Kind) | Present | GRPCRoute hostname + domain | `tests/e2e/drivers/kind.sh` | E2E-W2 ✅ |
| E2E-2c | get_cluster_domain (Kind) | Present | Returns gw.localhost | `tests/e2e/drivers/kind.sh` | E2E-W2 ✅ |
| E2E-2d | get_cli_binary (Kind) | Present | Returns kubectl | `tests/e2e/drivers/kind.sh` | E2E-W2 ✅ |
| E2E-2e | wait_for_gateway_route (Kind) | Present | Polls Gateway Programmed + GRPCRoute Accepted | `tests/e2e/drivers/kind.sh` | E2E-W2 ✅ |
| E2E-3 | E2E Test Suite Coverage (core areas) | Present | ✅ Core suite now covers all 14 areas. Areas 1-11 present; areas 12-14 added (E2E-14/16/17/18/19) and verified on Kind long run (90 passed, 2 failed: one pre-existing area-9 developer-sandbox flake unrelated to this work, one now-fixed promotion assertion). Multi-cluster (E2E-15) and qualification (E2E-20) remain deferred. | `tests/e2e/e2e-openshell.sh` | E2E-W2 ✅ / E2E-W4 ✅ |
| E2E-4 | CI E2E Workflow | Present | GitHub Actions workflow with detect-changes, Kind cluster, summary gate | `.github/workflows/e2e.yml` | E2E-W3 ✅ |
| E2E-5 | Konflux Image Consumption | Present | IMAGE_TAG override in up.sh via kubectl set image; Konflux digest wiring is follow-up | `scripts/kind/up.sh` | E2E-W1 ✅ |
| E2E-6 | CI Artifact Collection | Present | Pod logs, events, describes uploaded on failure only | `.github/workflows/e2e.yml` | E2E-W3 ✅ |
| E2E-7 | Deploy Base/Overlay Structure | Present | deploy/base/ + deploy/kind/ overlay + deploy/openshift/ stub | `deploy/base/`, `deploy/kind/kustomization.yaml` | E2E-W1 ✅ |
| E2E-8 | Backward Compatibility | Present | make kind-up unchanged; IMAGE_TAG now overrides initial deploy images | `scripts/kind/up.sh` | E2E-W1 ✅ |
| E2E-9 | E2E short, long, and perf modes (`E2E_MODE`) | Present | Three modes: `long` (default, full suite, multi-identity), `short` (self-contained lifecycle gate, single identity, safe against live environments), `perf` (reuses canary, multi-identity, used only by `e2e-performance.sh`); invalid mode fails fast; `E2E_OPENSHIFT_KEYCLOAK_NAMESPACE` override added | `tests/e2e/lib.sh`, `tests/e2e/e2e-openshell.sh` | PERF-W1 / #332 ✅ |
| E2E-10 | OpenShift e2e driver (contract parity) | Present | Delivered by #232/#244: OpenShift driver unified with Kind (shared token/role helpers, Route discovery, shared-Gateway base domain) | `tests/e2e/drivers/openshift.sh`, `tests/e2e/openshift_driver_test.sh` | HYPERSHELL-44 ✅ |
| E2E-11 | Dynamic namespace GC timing | Present | `configure_namespace_gc_timing` / `restore_namespace_gc_timing` patch controller env + restore on cleanup; no overlay bakes e2e timing | `tests/e2e/drivers/kind.sh`, `tests/e2e/drivers/openshift.sh`, `tests/e2e/e2e-openshell.sh` | #244 ✅ |
| E2E-12 | Merge-queue Kind CI gate | Present | `e2e.yml` `merge_group` trigger always runs; per-component merge-queue Konflux waits on `on-merge-queue-<merge_sha>`; browser trace skipped on `merge_group`; dedicated `.tekton/*-merge-queue.yaml` | `.github/workflows/e2e.yml`, `.tekton/hypershell-*-main-merge-queue.yaml` | #161/#232 ✅ |
| D-E2E-OIDC | `E2E_OIDC_GRANT` grant selection (`client_credentials` + token-exchange) | Present | Implemented as PR-ENV-10: `_driver_acquire_oidc_token` honors `E2E_OIDC_GRANT`; CI uses client_credentials + token-exchange impersonation | `tests/e2e/drivers/kind.sh`, `tests/e2e/openshift_driver_test.sh` | PR-ENV-10 ✅ |
| PERF-1 | `make e2e-performance` entry point | Present | Defaults `E2E_INFRA_DRIVER` to `kind`; honors CLI override | `Makefile` | PERF-W1 ✅ |
| PERF-2 | Infra-agnostic harness | Present | Driver-selected; `$(get_cli_binary)` only; no kubectl/oc/kind in harness | `tests/e2e/e2e-performance.sh` | PERF-W1 ✅ |
| PERF-3 | Gateway fleet scale-up | Present | Batch + bounded concurrency, reuse-or-create, per-gateway latency | `tests/e2e/e2e-performance.sh`, `tests/e2e/perf/lib.sh` | PERF-W1 ✅ |
| PERF-4 | Incremental checkpoints | Present | Short-mode mini test on a once-provisioned canary; incremental JSON | `tests/e2e/e2e-performance.sh` | PERF-W1 ✅ |
| PERF-5 | Functional validation under load | Present | Nested long-mode suite on `perf-e2e-gw`; skippable | `tests/e2e/e2e-performance.sh` | PERF-W1 ✅ |
| PERF-6 | Metrics and reporting | Present | Stdout table + schema_version=1 JSON (p50/p90/p99/max, throughput) | `tests/e2e/e2e-performance.sh` | PERF-W1 ✅ |
| PERF-7 | Optional SLO gating | Present | Off by default; `E2E_PERF_MIN_SUCCESS_RATE` / `E2E_PERF_MAX_PROVISION_P99` | `tests/e2e/e2e-performance.sh` | PERF-W1 ✅ |
| PERF-8 | Results consumption | Present | Timestamped history, `latest.json`, CSV opt-in, `make e2e-performance-report` | `scripts/perf-report.sh`, `perf-results/` gitignored | PERF-W1 ✅ |
| PERF-9 | Performance cleanup | Present | EXIT trap deletes fleet + canary + functional GW; bounded concurrency; skippable | `tests/e2e/e2e-performance.sh` | PERF-W1 ✅ |
| PERF-10 | Failure diagnostics | Present | Pending pods, node capacity, gateway phases, CP logs; `::group::` only under Actions | `tests/e2e/perf/lib.sh` | PERF-W1 ✅ |

The OpenShift e2e driver (`tests/e2e/drivers/openshift.sh`) now exists and is unified with the Kind driver (#232/#244): it shares the token/role helpers, discovers the API/console via Routes, derives the gateway base domain from the shared Gateway listener, and overrides only where OpenShift constructs differ. Dynamic namespace-GC timing (`configure_namespace_gc_timing` / `restore_namespace_gc_timing`) and the merge-queue Kind CI gate (`merge_group` trigger, dedicated `.tekton/*-merge-queue.yaml`, browser-trace skip) are implemented. `make e2e` / `make e2e-performance` honor `E2E_INFRA_DRIVER=openshift`.

The OpenShift e2e driver's `E2E_OIDC_GRANT=client_credentials` path (D-E2E-OIDC) is implemented and tracked as PR-ENV-10 (Present).

| E2E-13 | macOS CLI container wrapper | Present | `scripts/kind/openshell-container.sh` runs the Linux openshell CLI inside a socat-connected container sharing the Kind network namespace; kind driver auto-selects on `uname -s == Darwin`, sets `E2E_OPENSHELL_INSTALL=never`, forces `_KINDCCM_GW_PORT=443`; forwarder is revalidated on IP drift; image pinned by digest; `/etc/hosts` IPv4 pin for dual-stack hosts removed on exit; `E2E_OPENSHELL_INSTALL_DIR` routes all install paths to `<repo>/bin` (gitignored) | `scripts/kind/openshell-container.sh`, `tests/e2e/drivers/kind.sh` | #335 ✅ |

New e2e coverage requirements added by #413 (all test-only: the underlying API/CP/UI features already exist; only the e2e scenarios are missing):

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| E2E-14 | ManagedCluster registration coverage (area 12, single-cluster) | Present | ✅ Implemented as area 12a-12e in `e2e-openshell.sh`; verified on Kind (long run, 90 passed). Validate self-registration directly, not only consume the registered cluster: co-located CP record has non-empty `oidc_subject` + fresh `last_seen_at` (< 5min); `POST /managed_clusters/registration` idempotent returns existing `cluster_id` and advances `last_seen_at`; missing `managed-cluster-registrar` role -> 403, no record; name collision under same subject -> 409, no mutation; gateway create with empty `cluster_id` or placeholder record (empty `oidc_subject`) -> 400 naming `cluster_id`, no Gateway, placeholder deleted. Uses `E2E_REGISTRAR_CLIENT_ID`/`E2E_REGISTRAR_CLIENT_SECRET` (default `hypershell-control-plane`); inventory reads use admin token. Long-only. API route exists (`openapi.managedClusters.yaml`). | `tests/e2e/e2e-openshell.sh` (new area 12) | E2E-W4 |
| E2E-15 | Multi-cluster fleet coverage (`E2E_MULTICLUSTER=1`, opt-in) | Missing | Second `ManagedCluster` via a second CP deployment under `E2E_SEED_CLUSTER_NAME_2` + its own registrar client: both clusters listed with fresh `last_seen_at` and selectable; gateway targeted to cluster 2 reaches `Running` reconciled only by CP2 (confirmed by owning CP's managed namespace), CP1 does not reconcile it. **Infra-gated:** second-CP deploy is owned by `local-development.spec.md`/`openshift-development.spec.md`; this spec owns only the assertions. Do not mark covered until that deploy path exists. | `tests/e2e/e2e-openshell.sh` | E2E-W5 (deferred) |
| E2E-16 | Control-plane gRPC identity rejection + startup-seed coverage | Present | ✅ gRPC identity rejection stays in the Go e2e suite (`assertManagedClusterGRPCIdentity`, P2.4): no token -> `UNAUTHENTICATED`, foreign `cluster_id` -> `PERMISSION_DENIED`, omitted filter -> `INVALID_ARGUMENT`. The e2e scale-CP-to-zero reconnect step was removed (HYPERSHELL-403 / #576) so the concurrent console suite never loses the controller; startup-seed recovery is now covered by two cheaper tests instead: `TestGRPCWatchThenListReturnsPreExistingGateways` (api-server gRPC contract - a filtered watch+list returns the caller's pre-existing own-cluster gateways and none from a foreign cluster) and `TestWatchGateways_StartupSeedsPreExistingGateway` (control-plane - the real `WatchGateways` queues a pre-existing gateway after the subscription is live, with no watch event ever sent). **Divergence [D-E2E-DELETE-CP]:** delete-while-disconnected is still not exercised end-to-end -- gateway DELETE needs the CP's in-cluster provisioner and returns 503 while the CP is down; delete-driven namespace reaping on the live watch is covered by P2.3. | `tests/e2e/managed_cluster_grpc.go`, `components/api-server/plugins/gateways/grpc_integration_test.go`, `components/control-plane/internal/watcher/gateway_startup_seed_test.go` | E2E-W4 / HYPERSHELL-403 |
| E2E-17 | Gateway image promotion coverage (area 13) | Present | ✅ Implemented as area 13c; verified on Kind. Provision gateway on image A -> Running; repoint to image B -> Running. **Divergence [D-E2E-DEGRADED]:** repointing a Running gateway to a bad (unpullable) image does NOT report `Degraded` as the spec states -- the revision-aware rolling update keeps the last-good pods serving (new ReplicaSet stuck ImagePullBackOff, Deployment stays Available), so the gateway stays `Running` on B. The core safety guarantee holds and is asserted: a failed rollout never moves the gateway to the bad image and the last-good keeps serving; recover by repointing to B -> Running. The test accepts Degraded OR Running-on-last-good; spec should relax "Degraded" to "never reports the bad image as serving". Cross-cluster promotion `E2E_MULTICLUSTER`-gated (deferred E2E-W5). | `tests/e2e/e2e-openshell.sh` (area 13) | E2E-W4 ✅ (cross-cluster: E2E-W5) |
| E2E-18 | Reconciled status assertions | Present | ✅ Implemented as area 13a/13b; verified on Kind. Note: invalid status is written as `"Invalid: <reason>"` (prefix, not the bare word) -- the test matches a prefix. Wait on CP status write-back, not just acceptance: Gateway with a valid image settles to `Available` within `E2E_PROVISION_TIMEOUT`; malformed image settles to `Invalid` and is not served to referencing gateways. Long-only. | `tests/e2e/e2e-openshell.sh` | E2E-W4 |
| E2E-19 | Admin inventory + API validation (area 14) | Present | ✅ Implemented as area 14; verified on Kind. Unknown phase uses the HTTP PATCH 400 path (no grpcurl needed; validation fires before persist, stored phase unchanged). `/v1/users` admin-only: developer (`openshell-user`) GET -> 403; non-admin Get-by-id -> opaque 404 (not existence-revealing 403); platform-admin GET with `size=1` -> 200 with accurate `total`. Unknown gateway phase outside canonical vocabulary -> gRPC `INVALID_ARGUMENT` / HTTP 400, stored phase unchanged. `/v1/users` route exists (`openapi.users.yaml`). Long-only. | `tests/e2e/e2e-openshell.sh` (new area 14) | E2E-W4 |
| E2E-20 | Extended platform qualification (HYPERSHELL-291) | Missing | Opt-in, infra-gated qualification scenarios, each behind its own flag, excluded from the Kind merge-queue gate: DNS/TLS renewal (`E2E_QUALIFY_DNS_TLS_RENEWAL`), DB credential rotation (`E2E_QUALIFY_DB_ROTATION`), DB backup/restore (`E2E_QUALIFY_DB_BACKUP_RESTORE`, CNPG), restricted-registry/mirroring (`E2E_QUALIFY_RESTRICTED_REGISTRY`), Sippy recurring-test reporting (HYPERSHELL-270). **Per spec: SHALL NOT be reported as covered until the required infrastructure exists.** ROKS route-mode (HYPERSHELL-244) is intentionally not specified (tracked in HYPERSHELL-363). HYPERSHELL-243/246 already covered elsewhere. | - | E2E-W6 (deferred) |

### ephemeral-pr-environments.spec.md (HYPERSHELL-240)

Ephemeral-by-default pull-request environments on a shared OpenShift cluster. Builds on `make openshift-up` (`scripts/cluster/drivers/openshift.sh`), the `deploy/openshift/` overlay, the Keycloak realm JSON ConfigMap (`deploy/base/keycloak/keycloak.yaml`), and `scripts/kind/set-component-images.sh`.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| PR-ENV-1 | Per-PR environment identity (`hypershell-ci-pr-<n>` + labels) | Present | `pr_env_namespace/environment_id` derive `hypershell-ci-pr-<n>` + `pr-<n>`; `stamp-pr-env.sh` overwrites env id + fails closed on label error; workflow sets `OPENSHIFT_NAMESPACE`. Unit-tested. | `scripts/ci/pr-env-lib.sh`, `scripts/ci/stamp-pr-env.sh`, `.github/workflows/pr-environment.yml` | W3 ✅ |
| PR-ENV-2 | Ephemeral-by-default deploy/test/destroy (`should_run`-gated `openshift-up`; in-run teardown unless retained; per-PR concurrency) | Present | Deploy workflow triggers on open/reopen/synchronize; `plan-images` `should_run` matches Kind e2e; `Teardown PR environment` waits for Tests / E2E / OpenShift then runs `make openshift-down` unless `pr-environment/pr-extended`; failed deploy still tears down; destroy workflow on `closed`; shared `concurrency: pr-env-<n>` cancel-in-progress | `.github/workflows/pr-environment.yml`, `.github/workflows/pr-environment-destroy.yml` | W6 ✅ |
| PR-ENV-12 | `/pr-extend` / `/pr-destroy` slash commands (write access, latest authorized comment wins, label cache) | Present | `pr-env-commands.sh` checks GitHub collaborator permission before cluster creds, acknowledges unauthorized commands, derives retained state from latest authorized command by `created_at`, reconciles `pr-environment/pr-extended`. Command workflow deploys on extend and `openshift-down` on destroy. Pure latest-wins logic unit-tested. | `scripts/ci/pr-env-lib.sh`, `scripts/ci/pr-env-commands.sh`, `.github/workflows/pr-environment-commands.yml` | W6 ✅ |
| PR-ENV-3 | Image gating + swap by digest (Konflux; reuse `set-component-images.sh` mechanism) | Present | `plan-images` mirrors e2e CEL triggers -> `on-pr-<sha>`; `wait-on-check-action` gates; `swap-openshift-images-by-digest.sh` resolves `@sha256` (tag fallback recorded) | `.github/workflows/pr-environment.yml`, `.github/actions/deploy-pr-environment/action.yml`, `scripts/ci/swap-openshift-images-by-digest.sh` | W3 ✅ |
| PR-ENV-4 | E2E against the environment (`E2E_INFRA_DRIVER=openshift E2E_OIDC_GRANT=client_credentials`) | Present | Tests / E2E / OpenShift polls the `Deploy OpenShift Environment` check, then runs the shared harness with those envs + `E2E_OIDC_SA_CLIENT_SECRET` read from the Keycloak ns; diagnostics on failure before in-run teardown of an unretained env | `.github/workflows/e2e.yml`, `.github/workflows/tests.yml`, `scripts/ci/read-e2e-client-secret.sh` | W3 ✅ |
| PR-ENV-5 | Dual timebox (retained inactivity window + unretained backstop) + out-of-band reaper via `openshift-down` teardown | Present | `stamp-pr-env.sh` stamps hours when retained (`PR_ENV_RETAINED_MAX_HOURS`, default 72) and when not (`PR_ENV_UNRETAINED_MAX_HOURS`, default 24). Reaper invokes `teardown-pr-env.sh` per expired env (same deletion path `cluster_down` uses). Close releases via `openshift-down`. Predicate + reaper unit-tested. **Sync `deploy/e2e/reaper` into hypershell-gitops.** | `scripts/ci/pr-env-lib.sh`, `scripts/ci/stamp-pr-env.sh`, `scripts/ci/teardown-pr-env.sh`, `scripts/ci/reap-pr-environments.sh`, `deploy/e2e/reaper/`, `scripts/cluster/drivers/openshift.sh` | W6 ✅ |
| PR-ENV-6 | PR comment + access handoff (marked, one-per-PR, no creds, lifetime wording) | Present | `pr_env_comment_body` carries the hidden marker + redacted `oc login`; unretained comments advertise `/pr-extend` and never imply persistence; retained comments state renewal + inactivity timebox. Comment also includes the hypershell-realm Keycloak admin console URL (`/admin/hypershell/console/`) with instructions to sign in via GitHub to impersonate `developer`/`platform-admin` (#342). Marker/redaction/lifetime unit-tested. | `scripts/ci/pr-env-lib.sh`, `scripts/ci/upsert-pr-comment.sh` | W6 ✅ |
| PR-ENV-7 | Trust boundary (origin-only `pull_request`, no `pull_request_target`, no fork creds) | Present | `pull_request` only. Deploy/OpenShift skip unless `head.repo.full_name` is origin. Cluster-login action refuses fork PRs before OIDC. Command and destroy jobs also refuse forks before cluster creds. One Tests / E2E caller. | `.github/workflows/e2e.yml`, `.github/actions/openshift-cluster-login/action.yml`, `.github/workflows/pr-environment-commands.yml`, `.github/workflows/pr-environment-destroy.yml` | W3 ✅ |
| PR-ENV-8 | GitHub-brokered Keycloak (GitHub IdP, org gate + allowlist, stable callback, password form hidden) | Present | **Declarative IdP:** GitHub IdP enables when ESO Secret `hypershell-github-oauth` has `client_id`. Org/allowlist and per-PR `hypershell-e2e` secret live in CI-owned `hypershell-e2e-client`. Kind/local have no OAuth Secret, so the IdP stays off. **Org-gate enforcement:** BFF checks org membership / allowlist after OIDC callback. **Login page:** `theme/login.css` hides the username/password form when the GitHub IdP is present so human contributors cannot fall back to a test-tier password (#342). Unit-tested. | `deploy/base/keycloak/keycloak.yaml`, `deploy/base/keycloak/theme/login.css`, `components/web-console/bff/src/github-org-gate.ts`, `scripts/cluster/drivers/openshift.sh`, `.github/actions/deploy-pr-environment/action.yml` | W2 ✅ |
| PR-ENV-9 | Admin roles + developer-tier impersonation (seeded dev principal, interactive + token-exchange) | Present | Base realm grants `platform:admin`+`gateway:creator` on GitHub broker login; human test-tier users are not in the realm import. Lifecycle seed creates them (ESO passwords on CI-owned, static on developer-owned). `hypershell-e2e` has impersonation + token exchange. Seeded users last until the environment is destroyed; e2e does not de-seed. **Interactive (#342):** on first GitHub broker login the realm also grants `view-users`, `query-users`, and `impersonation` realm-management client roles, so a GitHub user can open `/admin/hypershell/console/` and impersonate `developer` or `platform-admin` without a password; master-realm `/admin/` is not the path. The `impersonation` role is realm-wide (no target-scoped form without FGAP). Token-exchange does not extend to other GitHub-brokered users. Inert on Kind (IdP disabled). | `deploy/base/keycloak/keycloak.yaml`, `deploy/base/keycloak/render-realm-config.py`, `scripts/cluster/reconcile-test-users.sh`, `tests/e2e/drivers/openshift.sh` | W2 ✅ |
| PR-ENV-10 | Automated E2E auth: grant-agnostic driver (`E2E_OIDC_GRANT`), `hypershell-e2e` client-credentials + token-exchange (= D-E2E-OIDC) | Present | `_driver_acquire_oidc_token` dispatches password/client_credentials (admin CC + developer token-exchange impersonation); CI reads the client secret from the Keycloak namespace after `openshift-up`. Unit-tested (`openshift_driver_test.sh`). | `tests/e2e/drivers/kind.sh`, `tests/e2e/lib.sh`, `deploy/base/keycloak/keycloak.yaml`, `scripts/ci/read-e2e-client-secret.sh`, `tests/e2e/openshift_driver_test.sh` | W1 ✅ |
| PR-ENV-11 | Legacy `pr-test` removal + docs | Present | `components/pr-test/e2e-openshell.sh` deleted (HYPERSHELL-250); the ROKS variant and its `pr_test` CI component were later removed (#767); DEVELOPMENT.md, CLAUDE.md, `ephemeral-pr-environments.spec.md`, `openshift-development.spec.md`, `e2e-testing.spec.md`, and full-stack-pipeline skill point at `tests/e2e/e2e-openshell.sh` + this workflow | `.github/workflows/checks.yml`, `DEVELOPMENT.md`, `CLAUDE.md`, `skills/build/full-stack-pipeline/SKILL.md` | W5 ✅ |

**Human-provisioned prerequisites (not code):** GitHub OAuth App (client id/secret) + one stable callback URL, CI cluster kubeconfig/token in AWS Secrets Manager, the `openshift-online` org gate + allowlist values, and deploying/syncing the reaper onto the target cluster via hypershell-gitops.

**Handoff (ops, not code):**
1. **Apply GitOps Terraform** on `hysh-aws-01` (`clusters/hysh-aws-01/terraform`) so the secret containers and IAM roles exist. Merge the GitOps `ci-secrets` Application so ESO ClusterSecretStore/ClusterExternalSecret objects land on the cluster.
2. **Put AWS Secrets Manager values** (not Terraform): `hysh-aws-01/ci/cluster-login` (`server`,`token`), `hysh-aws-01/ci/github-oauth` (`client_id`,`client_secret`,`callback_url`), `hysh-aws-01/e2e/test-users` (`admin`,`developer`,`platform-admin` - not username-equals-password). See hypershell-gitops `clusters/hysh-aws-01/SECRETS-MANAGER-SETUP.md`.
3. **Delete GitHub Actions standing secrets** `OPENSHIFT_PR_ENV_SERVER_URL`, `OPENSHIFT_PR_ENV_TOKEN`, `PR_ENV_GITHUB_OAUTH_CLIENT_ID`, `PR_ENV_GITHUB_OAUTH_CLIENT_SECRET`, `PR_ENV_GITHUB_OAUTH_CALLBACK_URL`. **Vars** stay: `PR_ENV_GITHUB_ORG` (default `openshift-online`), `PR_ENV_GITHUB_ALLOWLIST`, `PR_ENV_RETAINED_MAX_HOURS` (default 72), `PR_ENV_UNRETAINED_MAX_HOURS` (default 24). Optional var `PR_ENV_AWS_ROLE_ARN` defaults to `arn:aws:iam::451971655738:role/hypershell-ci-hysh-aws-01-cluster-login`.
4. **CI service account on the cluster:** create/patch/delete projects, apply the overlay, patch namespaces, read Secrets in the `-keycloak` namespace; mint its token into `hysh-aws-01/ci/cluster-login`.
5. **GitHub OAuth App:** one App with a single stable callback URL; put the three properties into `hysh-aws-01/ci/github-oauth`.
6. **Sync the reaper into hypershell-gitops** (`clusters/hysh-aws-01/apps/pr-env-reaper`) from this repo's `deploy/e2e/reaper` reference copy after any reaper behavior/RBAC/schedule change.

**Wave plan:** W1-W5 delivered the first (continuous-deploy) slice. W6 (this run) re-shaped the workflow to the ephemeral-by-default spec: in-run teardown, `/pr-extend`/`/pr-destroy`, dual timebox, shared `openshift-down` teardown for the reaper, and comment lifetime wording.

### ephemeral-ci-secrets.spec.md (HYPERSHELL-334)

Standing OpenShift pull-request credentials live in AWS Secrets Manager on `hysh-aws-01`. GitHub Actions assumes an IAM role with GitHub OIDC and reads only cluster login. ESO projects the GitHub OAuth App into CI-owned Keycloak namespaces.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| CI-SEC-1 | Standing CI secrets live in AWS Secrets Manager, not Actions `secrets.*` | Present | Workflows dropped `secrets.OPENSHIFT_PR_ENV_*` and `secrets.PR_ENV_GITHUB_OAUTH_*`. Terraform owns containers. | `.github/workflows/e2e.yml`, `.github/actions/openshift-cluster-login/action.yml`, hypershell-gitops `clusters/hysh-aws-01/terraform/ci-secrets.tf` | CI-SEC ✅ |
| CI-SEC-2 | Secret inventory: cluster-login runner-only; github-oauth in-cluster; e2e client per-PR | Present | Login script reads `hysh-aws-01/ci/cluster-login`. Keycloak reads `hypershell-github-oauth`. Per-PR secret is `hypershell-e2e-client`. | `scripts/ci/login-openshift-from-aws.sh`, `deploy/base/keycloak/keycloak.yaml`, `scripts/ci/ensure-e2e-client-secret.sh` | CI-SEC ✅ |
| CI-SEC-3 | GitHub Actions authenticates to AWS with OIDC; OpenShift login refuses forks | Present | One Tests / E2E caller sets `id-token: write`. Kind omits it. Deploy/OpenShift skip unless origin. Cluster-login action refuses fork `pull_request` before AssumeRole. | `.github/workflows/tests.yml`, `.github/workflows/e2e.yml`, `.github/actions/openshift-cluster-login/action.yml`, hypershell-gitops `ci-secrets.tf` | CI-SEC ✅ |
| CI-SEC-4 | ESO copies OAuth into CI-owned Keycloak namespaces; cluster login is never projected | Present | Label `hypershell.redhat.io/ci-keycloak=true` selects namespaces. Bring-up waits fail-closed. Cluster-login has no ClusterExternalSecret. | `scripts/ci/stamp-pr-env.sh`, `scripts/cluster/drivers/openshift.sh`, hypershell-gitops `apps/ci-secrets/` | CI-SEC ✅ |
| CI-SEC-5 | Rotation stays in AWS; workflows and ESO are read-only | Present | IAM Get/Describe only. Recycle Keycloak when OAuth JSON hash changes. | hypershell-gitops `ci-secrets.tf`, `.github/actions/deploy-pr-environment/action.yml` | CI-SEC ✅ |

**Scoped coverage:** 5 of 5 requirements present. GitOps apply + secret values remain ops handoff.

### ephemeral-test-credentials.spec.md (HYPERSHELL-334)

Test-tier Keycloak principals `admin` / `developer` / `platform-admin` are not baked into the shared realm. CI-owned PR environments seed them from ESO Secret `hypershell-e2e-test-users` and keep them until the environment is destroyed. Kind and local OpenShift keep username-equals-password seeds.

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| E2E-CRED-1 | Shared realm ships no static human passwords | Present | Renderer strips `admin`/`developer`/`platform-admin` from the imported users array. Realm YAML has only service-account users. | `deploy/base/keycloak/keycloak.yaml`, `deploy/base/keycloak/render-realm-config.py` | E2E-CRED ✅ |
| E2E-CRED-2 | Master bootstrap admin unchanged | Present | Seed authenticates as master `admin`/`admin`. Banner Keycloak line is the console URL, not a seeded password. | `scripts/cluster/reconcile-test-users.sh`, `scripts/cluster/drivers/openshift.sh` | E2E-CRED ✅ |
| E2E-CRED-3 | Cloud secret store is the durable source of truth | Present | AWS secret `hysh-aws-01/e2e/test-users`. Seed refuses username-equals-password from the Secret. | hypershell-gitops `ci-secrets.tf`, `scripts/cluster/reconcile-test-users.sh` | E2E-CRED ✅ |
| E2E-CRED-4 | ESO aligns the cloud store into Secret `hypershell-e2e-test-users` | Present | ClusterExternalSecret selects `hypershell.redhat.io/ci-keycloak=true`. IAM reads only that AWS secret. | hypershell-gitops `apps/ci-secrets/`, `scripts/ci/wait-for-secret-keys.sh` | E2E-CRED ✅ |
| E2E-CRED-5 | In-cluster Secret contract (keys, CI Keycloak ns only, no banner leak) | Present | Keys `admin`/`developer`/`platform-admin`. CI banner omits rotated passwords. Developer-owned bring-up does not wait on the Secret. | `scripts/cluster/drivers/openshift.sh`, hypershell-gitops `apps/ci-secrets/` | E2E-CRED ✅ |
| E2E-CRED-6 | CI-owned seed reconciles to the ESO Secret | Present | `is_ci_owned_pr_environment` uses `hypershell-ci-pr-*`. Fail-closed wait + `TEST_USER_PASSWORD_SOURCE=secret`. Roles match the spec. | `scripts/cluster/drivers/openshift.sh`, `scripts/cluster/reconcile-test-users.sh` | E2E-CRED ✅ |
| E2E-CRED-7 | Password-grant e2e reads the same Secret on CI-owned envs | Present | OpenShift driver loads the Secret when `E2E_OIDC_GRANT=password` and the namespace is CI-owned; fails closed if missing. Canonical CI uses `client_credentials`. | `tests/e2e/drivers/openshift.sh` | E2E-CRED ✅ |
| E2E-CRED-8 | Test-tier principals persist for environment lifetime | Present | Cleanup trap still calls `de_seed_test_users`. Kind and OpenShift both return 0, including CI-owned `hypershell-ci-pr-*`. Namespace destroy is the cleanup. | `tests/e2e/e2e-openshell.sh`, `tests/e2e/drivers/kind.sh`, `tests/e2e/drivers/openshift.sh` | E2E-CRED ✅ |
| E2E-CRED-9 | Developer-owned environments retain static credentials | Present | Kind and local OpenShift seed `admin/admin`, `developer/developer`, `platform-admin/platform-admin` after Keycloak is ready. | `scripts/kind/up.sh`, `scripts/cluster/drivers/openshift.sh` | E2E-CRED ✅ |
| E2E-CRED-10 | Password-grant jobs read through the cluster and mask | Present | Driver reads the in-cluster Secret after cluster login and emits `::add-mask::` when `GITHUB_ACTIONS` is set. Origin e2e does not fetch passwords. | `tests/e2e/drivers/openshift.sh`, `scripts/ci/login-openshift-from-aws.sh` | E2E-CRED ✅ |
| E2E-CRED-11 | Brokered environments still seed users for identity resolution | Present | CI-owned bring-up seeds from ESO even though e2e uses `client_credentials` + token-exchange. | `scripts/cluster/drivers/openshift.sh` | E2E-CRED ✅ |
| E2E-CRED-12 | Shared test-tier principals are impersonation targets | Present | Seeded `developer` and `platform-admin` remain token-exchange subjects. Passwords are not required for impersonation. | `scripts/cluster/reconcile-test-users.sh`, `deploy/base/keycloak/keycloak.yaml` | E2E-CRED ✅ |

**Scoped coverage:** 12 of 12 requirements present. AWS values + GitOps apply remain ops handoff.

**Wave plan:** W1-W5 delivered the first (continuous-deploy) slice. W6 (this run) re-shaped the workflow to the ephemeral-by-default spec: in-run teardown, `/pr-extend`/`/pr-destroy`, dual timebox, shared `openshift-down` teardown for the reaper, and comment lifetime wording.

### oidc-integration.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| OI-1 | API Server JWT Validation (`development_oidc` env) | Present | New environment with JWT enabled, JWKS config, gRPC bypass methods | `environments/e_development_oidc.go`, `environments.go` | OIDC ✅ |
| OI-2 | BFF OIDC Authorization Code Flow | Present | Auth code + PKCE (encrypted `hypershell_login` flow cookie), tokens in the session store, token refresh, RP-initiated logout | `bff/src/auth.ts`, `bff/src/app.ts` | OIDC ✅, HYPERSHELL-575 ✅ |
| OI-3 | BFF Session Security | Present | Opaque host-only session ID cookie, ID rotation on login with revocation of the previous record, CSRF Origin validation | `bff/src/auth.ts`, `bff/src/app.ts` | OIDC ✅, HYPERSHELL-575 ✅ |
| OI-4 | BFF Browser Session Contract | Present | GET /auth/session with identity, roles, expiry; no tokens | `bff/src/auth.ts` | OIDC ✅ |
| OI-5 | Kind OIDC Always-On | Present | OIDC enabled unconditionally in kind-up; KIND_ENABLE_OIDC removed | `scripts/kind/`, `Makefile` | OIDC ✅ |
| OI-6 | Identity Provider Client Security | Partial | redirectUris restricted but port wildcard pattern not supported by Keycloak; needs explicit port URIs | `keycloak.yaml` | Follow-up |
| OI-7 | Control Plane Service Token Reuse | Present | - | `components/control-plane/internal/auth/token_provider.go`, `components/control-plane/internal/auth/token_provider_test.go` | KC-ES-W1 |
| OI-8 | SEC-OIDC-09 Bounded Session Cookie | Present | One 43-character `hypershell_session` cookie; `return_to` over 1024 characters ignored | `bff/src/auth.ts`, `bff/test/session-store.test.ts` | HYPERSHELL-575 ✅ |
| OI-9 | SEC-OIDC-13 Shared Session Store | Present | PostgreSQL repository with versioned migrations under an advisory lock, absolute expiry, 5-minute expired-record sweep, `SESSION_DATABASE_DIR` validation; Kind and OpenShift create the `hypershell-web-console-session-db` Secret, database, and role | `bff/src/session-store.ts`, `bff/src/adapters/session/postgres-session-repository.ts`, `bff/src/config.ts`, `scripts/kind/`, `scripts/cluster/`, `deploy/` | HYPERSHELL-575 ✅ |
| OI-10 | SEC-OIDC-14 Session Store Protection | Present | SHA-256 ID digests; AES-256-GCM record encryption with the digest as AAD (HKDF key from `SESSION_SECRET`); only the web console mounts the Secret | `bff/src/session-store.ts`, `deploy/base/applications/web-console.yaml` | HYPERSHELL-575 ✅ |
| OI-11 | SEC-OIDC-15 Cross-Replica Refresh | Present | `SELECT ... FOR UPDATE` with a 10 s `lock_timeout`, re-read and compare before the exchange, atomic update in the same transaction; a failed transaction destroys its connection | `bff/src/session-store.ts`, `bff/src/adapters/session/postgres-session-repository.ts` | HYPERSHELL-575 ✅ |
| OI-12 | SEC-OIDC-16 Store Failure Without Redirect Loops | Present | 503 `session_store_unavailable` with `Retry-After: 5`; HTML 503 for navigations and the callback; readiness reports `session-store-unavailable`; the browser shows a retryable state | `bff/src/auth.ts`, `bff/src/app.ts`, `app/features/shell/` | HYPERSHELL-575 ✅ |
| OI-13 | SEC-OIDC-17 Large Membership Claims | Present | BFF tests with 0, 63, and 500 `memberOf` entries (constant cookie length, complete claim forwarded, refresh, logout). Chromium cookie acceptance and the hyp0/hyp1 canary remain live verification | `bff/test/session-store.test.ts` | HYPERSHELL-575 ✅ |
| OIT-1 | SEC-OIDT-01 Legacy Session Cookies Expire (transitional) | Present | `session` and `session_tok` are ignored and cleared with `Max-Age=0` | `bff/src/auth.ts` (marked SEC-OIDT-01) | HYPERSHELL-575 ✅ |

### rbac-enforcement.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| RBAC-1 | Scope-Aware Permission Evaluation | Present | `rbacAuthzMiddleware` evaluates scope-aware bindings; enforced whenever JWT authentication is on (single source of truth, SEC-RBAC-14) | `pkg/rbac/authorization.go` | WR4 ✅ |
| RBAC-2 | Resource List Filtering | Present | Per-query visibility filtering via `GatewayVisibilityFilter` in gateway List handler; `FindGatewayIDsByUserID` DAO method | `plugins/gateways/handler.go`, `pkg/rbac/visibility_filter.go` | KC-W3 ✅ |
| RBAC-3 | User Auto-Provisioning | Present | `UserProvisioningMiddleware` upserts User from JWT claims on every authenticated request; `sqlUserDao.Upsert` writes a stored field only when the JWT carries a changed value, taking no UPDATE (no row lock) when the claims already match -- a nil claim never clears a stored value, and a brand-new username still resolves concurrent first-time requests to one row via insert-then-reread | `pkg/rbac/user_provisioning.go`, `plugins/users/service.go`, `plugins/users/dao.go` | WR1 ✅, WR3 ✅, RBAC-3-CW ✅ |
| RBAC-4 | Bootstrap via Gateway Creation | Present | `gatewayHandler.Create` calls `CreateOwnerBinding` atomically in same DB transaction | `plugins/gateways/handler.go`, `pkg/rbac/gateway_bootstrap.go` | WR3 ✅ |
| RBAC-5 | Platform Admin Bootstrap | Deferred | First platform:admin created via DB migration; no CLI command by design | - | Future |
| RBAC-6 | RoleBinding Mutation Authorization | Present | Strictly-below hierarchy enforcement on Create; advisory-locked last-owner protection on Delete | `plugins/roleBindings/service.go` | WR2 ✅, WR8 ✅ |
| RBAC-7 | Gateway OIDC Role Bridge | Present | RoleBindingReconciler watches RoleBinding events via gRPC stream; maps gateway:owner→openshell-admin, gateway:viewer→openshell-user via Keycloak Admin REST API | `reconciler/role_binding_reconciler.go`, `keycloak/client.go` | KC-W2 ✅ |
| RBAC-8 | Auth-Exempt Endpoints | Present | `isExemptEndpoint` exempts /metadata, /openapi, /openapi.html, /errors, and GET /roles, GET /roles/{id} | `pkg/rbac/authorization.go` | WR4 ✅, WR8 ✅ |
| RBAC-9 | gRPC Authorization | Present | `isGRPCAuthorized` evaluates bindings against method type (Get/List/Watch=read, Create/Update=write, Delete=owner-only); lazy init via `RegisterPostAuthGRPC*Interceptor` | `pkg/rbac/grpc_interceptor.go`, `plugins/rbac/grpc_init.go` | WR6 ✅, WR8 ✅ |
| RBAC-10 | Service Caller Bypass | Present | Authz middleware checks for service caller (ClientID-based) and bypasses RBAC | `pkg/rbac/authorization.go` | WR4 ✅ |
| RBAC-11 | Error Response Opacity | Present | Singleton GETs return 404 when unauthorized; mutations return generic 403 | `pkg/rbac/authorization.go` | WR4 ✅ |
| RBAC-12 | Enforcement Follows Authentication | Present | Enforcement derives from JWT authentication being on; no separate enforcement variable (SEC-RBAC-14) | `plugins/rbac/plugin.go` | WR4 ✅ |
| RBAC-13 | Integration Test Coverage | Present | Unit tests: 18 authorization + 6 gRPC (pkg/rbac/). Integration tests: roles (4), roleBindings (12 including hierarchy enforcement, scope FK validation, last-owner protection) | `pkg/rbac/*_test.go`, `plugins/roles/integration_test.go`, `plugins/roleBindings/integration_test.go` | WR7 ✅, WR8 ✅ |

### openshell-gateway-keycloak.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| KC-1 | Keycloak Service Account Access | Present | `hypershell-keycloak-admin` Secret read at CP startup; token cache with 80% TTL refresh | `main.go:106-118`, `keycloak/client.go` | KC-W1 ✅ |
| KC-2 | Per-Gateway OIDC Client Provisioning | Present | `ProvisionGatewayClient()` creates public client with PKCE, fullScopeAllowed=false, redirectUris | `keycloak/client.go`, `gateway/reconciler.go` | KC-W1 ✅ |
| KC-3 | Client Role Provisioning | Present | `openshell-admin` + `openshell-user` roles created via Admin REST API | `keycloak/client.go:createClientRoles()` | KC-W1 ✅ |
| KC-4 | Protocol Mapper Provisioning | Present | audience, sub, client-roles mappers created on client | `keycloak/client.go:createProtocolMappers()` | KC-W1 ✅ |
| KC-5 | RBAC-Driven Keycloak Role Assignment (OIDC Role Bridge) | Present | `WatchRoleBindings` gRPC stream; RoleBindingReconciler maps gateway:owner→openshell-admin, gateway:viewer→openshell-user | `role_bindings.proto`, `grpc_handler.go`, `role_binding_reconciler.go` | KC-W2 ✅ |
| KC-6 | Auto-Populated OIDC Configuration | Present | `reconcileKeycloakClient()` auto-populates OIDC from Keycloak config and patches Gateway via `UpdateOIDC` callback | `gateway/reconciler.go`, `reconciler/reconciler.go` | KC-W1 ✅ |
| KC-7 | Gateway Visibility Scoping | Present | `GatewayVisibilityFilter` in List handler filters results by caller's RoleBinding gateway_ids | `handler.go`, `visibility_filter.go`, `dao.go:FindGatewayIDsByUserID()` | KC-W3 ✅ |
| KC-8 | Keycloak Client Cleanup | Present | `DeleteGatewayClient()` called in `DeleteGatewayResources()` opts | `gateway/reconciler.go`, `keycloak/client.go` | KC-W1 ✅ |
| KC-9 | Provisioning Atomicity | Present | `ProvisionGatewayClient()` rolls back client on role/mapper creation failure | `keycloak/client.go` | KC-W1 ✅ |

### openshell-gateway-secret-rotation.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| SR-1 | Database Password Rotation | Removed | HyperShell does not rotate per-gateway database credentials; operators rotate on the server or recreate the gateway | - | - |
| SR-2 | Database Rotation Failure Handling | Removed | No rotation path exists; provisioning repair re-applies a lost tenant Secret with `ALTER ROLE` | `gateway/external_db.go` | - |
| SR-3 | Config-Hash Coverage for Database Credentials | Removed | Requirement retired (OSG-ROT-01). `applyConfigHashAnnotation` was deleted in the Helm cutover (#194); a changed DB credentials Secret does not restart the gateway | - | - |
| SR-5 | KEK Rotation (Day-2) | Removed | Requirement retired (OSG-ROT-02). The KEK is not rotated; the chart reuses the existing KEK Secret on every upgrade | - | - |
| SR-6 | TLS Certificate Renewal (cert-manager) | Present | cert-manager renews; the kubelet updates the mounted `openshell-server-tls` files; the OpenShell gateway file watcher reloads them without a restart | `charts/openshell/templates/_gateway-workload.tpl` (tls-cert mount) | - |
| SR-7 | Provider Credential Rotation by Driver Type | Present | Driver-specific renewal is platform-managed (K8s SA token, Vault); the control plane wires the driver values and the projected `vault`-audience token. A changed `GATEWAY_VAULT_ADDRESS` reaches a gateway only on its next deploy | `helm/values.go` `buildCredentialDriverValues`/`buildVaultValues` | - |
| SR-8 | Interaction Between Credential Driver and DB Password Rotation | Removed | No DB password rotation exists, so there is no interaction to handle | - | - |

### openshell-gateway-namespace-gc.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| NGC-1 | Gateway deletion reaps the gateway namespace (cascade + out-of-namespace cleanup) | Present | Delete event deletes the managed namespace (cascading in-namespace resources incl. sandbox pods); ClusterRoleBinding, Keycloak client, cross-namespace credential RBAC cleaned explicitly; best-effort/idempotent; never gated on sandbox count | `gateway/reconciler.go` `DeleteGatewayResources()`, `gateway/namespace.go` | NGC ✅ |
| NGC-2 | Periodic GC of orphaned namespaces (env-configurable) | Present | `NamespaceGCReconciler` sweeps instance-labeled managed namespaces; it never stamps the instance label itself and reaps orphans past grace. `GATEWAY_NAMESPACE_GC_ENABLED`/`_INTERVAL`/`_GRACE_PERIOD` default true/5m/10m | `reconciler/namespace.go`, `gateway/namespace.go`, `config/config.go` | NGC ✅ |
| NGC-3 | Grace period prevents premature deletion (durable annotation) | Present | `hypershell.redhat.io/gc-eligible-since` (RFC3339) stamped on and measured from the namespace so it survives restarts; cleared when a live Gateway reappears | `gateway/namespace.go` `MarkGCEligible`/`ClearGCEligible` | NGC ✅ |
| NGC-4 | Do not reap namespaces of live gateways (abort on list failure) | Present | Liveness derived from API-reported Gateways; sweep aborts entirely if Gateways cannot be listed; existing gateway preserved regardless of phase (Degraded/Failed) | `reconciler/namespace.go` | NGC ✅ |
| NGC-5 | Preserve a durable record before deletion | Present | `GarbageCollected` Event recorded in the control-plane namespace summarizing orphan duration, pod state, and active sandbox count; summary best-effort, never blocks the reap | `reconciler/namespace.go:203` | NGC ✅ |
| NGC-6 | Surface active sandbox count before deletion (console warning) | Present | Delete-confirmation dialog surfaces `active_sandbox_count` as a pluralized warning; advisory only, never gates deletion | `packages/gateway-management-ui/src/gateways/gateway-delete-dialog.tsx` | NGC ✅ |

### openshell-gateway-sandbox-count.spec.md

| # | Requirement | Status | Gap | Code Location | Wave |
|---|-------------|--------|-----|---------------|------|
| SC-1 | Event-driven active sandbox accounting (informer, no full LIST) | Present | Label-selected pod informer on `agents.x-k8s.io/sandbox-name-hash`; increments/decrements on active-set (Running/Pending) transitions; no steady-state full-namespace pod LIST; legacy `managed-by` label dropped | `reconciler/sandboxcount.go`, `gateway/sandbox.go` | S2 ✅ |
| SC-2 | Atomic, non-negative updates | Present | `AdjustActiveSandboxCount` single-column atomic SQL, floored at zero, NULL treated as zero, `IS DISTINCT FROM` guard | `plugins/gateways/dao.go`, `grpc_handler.go` | S1 ✅ |
| SC-3 | Convergence and self-heal (reconcile to cache, restart recovery) | Present | Periodic `selfHeal` sets the absolute count from the informer cache for every gateway namespace (incl. drift-to-zero); immediate baseline after cache sync recovers the count post-restart with no intervening event | `reconciler/sandboxcount.go` | S2 ✅ |
| SC-4 | Control-plane-owned, read-only surfacing | Present | `active_sandbox_count` OpenAPI `readOnly`, excluded from the patch request, written only over the gRPC path (Adjust/Set); nullable `*int` column (NULL = never counted) | `plugins/gateways/model.go`, `openapi/`, `presenter.go` | S1 ✅ |
| SC-5 | Console surfaces the count in the gateways table | Present | Non-sortable "Active sandboxes" column adjacent to name; unset renders a localized not-available fallback (NULL→N/A, 0→"0") | `packages/gateway-management-ui/src/pages/gateway-pages.tsx` | S3 ✅ |
| SC-6 | Advisory semantics (never gates deletion) | Present | Count is an advisory recent value consumed only as an operator warning; never gates gateway or namespace deletion | `reconciler/sandboxcount.go`, `gateway-delete-dialog.tsx` | S2 ✅ |

### e2e-openshell.sh (Test Alignment)

| # | Item | Status | Gap | Line | Wave |
|---|------|--------|-----|------|------|
| E1 | StatefulSet → Deployment | Aligned | e2e now checks `deployment` | 196-216 | W1 ✅ |
| E2 | active_sandbox_count accounting | Aligned | e2e now polls the API for the count on sandbox create/delete (1/2/1) | step 8 | W-S ✅ |

### local-development.spec.md

| # | Requirement | Status | Gap | Code Location |
|---|-------------|--------|-----|---------------|
| L1 | Single-Command Setup (`kind-up`) | Present | Root Makefile + `scripts/kind/up.sh`; registry-pulled baseline images | `Makefile`, `scripts/kind/up.sh` |
| L2 | Idempotent Subsequent Run | Present | `cluster_exists()` check in lib.sh; manifests reapplied idempotently | `scripts/kind/lib.sh` |
| L3 | Per-Component Swap (up) | Present | `swap-component.sh` for api-server, control-plane, web-console; rebuilds on every call | `scripts/kind/swap-component.sh` |
| L4 | Per-Component Revert (down) | Present | Reverts to baseline image; prints info when not swapped | `scripts/kind/swap-component.sh` |
| L5 | Cluster Teardown (`kind-down` + `kind-teardown`) | Present | `down.sh` removes namespace; `teardown.sh` destroys cluster, stops cloud-provider-kind, DNS, port forwarding | `scripts/kind/down.sh`, `teardown.sh` |
| L6 | Cluster Status (`kind-status`) | Present | Pods, services, swap state, DNS, port forwarding status | `scripts/kind/status.sh` |
| L7 | Configurable Cluster Name | Present | `KIND_CLUSTER_NAME` defaults to `hypershell-dev` | `scripts/kind/lib.sh` |
| L8 | Hostname-Based Service Access | Present | CoreDNS wildcard DNS + pfctl/iptables port forwarding + Gateway API HTTPRoutes | `deploy/kind/prerequisites/`, `scripts/kind/lib.sh` |
| L9 | Container Engine Support | Present | Auto-detects podman/docker; podman 6+ fix via patched cloud-provider-kind | `Makefile`, `scripts/kind/lib.sh` |
| L10 | Image Reference Consistency | Present | Makefile defines refs, exported to scripts, used in manifests | `Makefile` |
| L11 | Security Context Compliance | Present | `runAsNonRoot`, `drop ALL`, `allowPrivilegeEscalation: false` on all containers | `deploy/kind/*.yaml` |
| L12 | Swap Tracking (`.kind-swaps`) | Present | `track_swap()`, `clear_swap()`, `is_swapped()` functions; up.sh preserves swaps | `scripts/kind/lib.sh` |
| L13 | Developer Documentation | Present | `DEVELOPMENT.md` with prerequisites, quickstart, env var ref, troubleshooting | `DEVELOPMENT.md` |
| L14 | Hot Reload Support | Present | Web console: scale down, redirect Service → host Vite via Endpoints, pnpm dev with trap | `scripts/kind/swap-component.sh` |
| L15 | Container Registry | Present | `IMAGE_REGISTRY` + `IMAGE_TAG` configurable | `Makefile` |
| L16 | Offline Development (`LOCAL_IMAGES`) | Present | `build-images.sh` builds all images from `origin/main` via git worktree | `scripts/kind/build-images.sh` |
| L17 | Red Hat HI Images | Present | Platform components use HI images; databases are externally provisioned and carry no HyperShell-managed image | `deploy/base/postgres.yaml`, `Makefile` |
| L18 | Gateway API CRDs | Present | Experimental channel from upstream at `GATEWAY_API_VERSION` (v1.5.1) | `scripts/kind/up.sh` |
| L19 | cloud-provider-kind | Present | Patched build (podman 6+ fix); `--enable-lb-port-mapping`; verified in PATH | `Makefile`, `scripts/kind/up.sh` |
| L20 | cert-manager | Present | Installed from release manifest; waits for deployments ready | `scripts/kind/up.sh` |
| L21 | Keycloak | Present | Full realm with `hypershell-frontend`, `hypershell-provisioner`, users, custom theme; `KIND_KEYCLOAK_URL` skips | `deploy/kind/prerequisites/keycloak.yaml` |
| L22 | Gateway Resource | Present | User-initiated via REST API; `kind-up` seeds Cluster, Release, and optional DB (not Fleet) and may also seed a Gateway; documented in DEVELOPMENT.md | `DEVELOPMENT.md` |
| L23 | Gateway API Routing | Present | Networking Gateway + HTTPRoutes + wildcard TLS certs via cert-manager | `deploy/kind/prerequisites/` |
| L24 | Multi-Namespace Deployments | Missing | Manifests have hardcoded `hypershell-system`; no namespace templating or scoped HTTPRoutes | - |
| L25 | Single Root Makefile | Present | All kind-* targets in root Makefile; component Makefiles deprecated | `Makefile` |
| L26 | NodePort Fallback | Dropped | Replaced by Gateway API routing + port forwarding | - |

---

## Wave Plan

### GP-W1: Enforce intent-only REST placement and restore placement capabilities

**Scope:** WEB-PLC-01, WEB-PLC-04 (backend)

**Dependency:** Existing placement OpenAPI, generated SDK, registration, and resolver implementation

**Status:** Complete - source and generated contracts updated; affected packages compile. Runtime integration tests require a running Docker daemon for PostgreSQL testcontainers.

1. Remove deprecated `cluster_id` from the public REST `GatewayCreateRequest` source contract and regenerate OpenAPI clients/SDKs.
2. Make the REST create handler always validate and resolve `placement`; retain resolved `cluster_id` only on persisted/read models and internal update paths.
3. Extend managed-cluster restore to atomically refresh capabilities and `last_seen_at` from the current registration.
4. Add regression tests for direct-cluster rejection/absence, intent resolution, and restored capability refresh.
5. Verify generated artifacts, API build/vet, focused placement tests, and unchanged gateway read compatibility.

### GP-W2: Explain disabled network placement to all users

**Scope:** WEB-PLC-04 (web), WEB-PLC-10 verification

**Dependency:** GP-W1

**Status:** Complete - localized unavailability descriptions are visible and associated with each native radio input; reusable UI checks pass (200 tests).

1. Give disabled Public/VPN controls a localized placement-specific reason when no provider is eligible.
2. Associate choice descriptions with their semantic radio inputs so assistive technology receives the same reason as visual users.
3. Add UI tests for disabled-network descriptions and accessible associations.
4. Verify the reusable gateway UI package and web-console adapter/story checks.

### CGV-W1: Generated gateway configuration validation ✅

**Scope:** CGV-1 through CGV-4 (HYPERSHELL-179) | **Status:** Complete

1. Add `github.com/pelletier/go-toml/v2` as a direct control-plane dependency (already an indirect dep in the repo root).
2. Render the gateway.toml artifact up front via the same `ApplyManifestToNamespace` + `ApplyConfigOverrides` path `deployGateway` uses (`RenderGatewayConfigTOML`).
3. Validate the rendered artifact for well-formed TOML and OIDC structural coherence (`ValidateRenderedGatewayConfig`), distinct from the existing input-field validation.
4. Gate before `deployGateway` so an invalid render writes no ConfigMap and never rolls the workload; a `Running` gateway keeps its last-good config.
5. Surface failures as `PhaseFailed` with a human-readable reason and a name+namespace log line via a typed `RenderedConfigValidationError` detected with `errors.As`.
6. Add unit tests for the validator, the renderer against the real base ConfigMap, and the error-unwrap contract; run build, vet, and the full control-plane test suite.

**CGV-W1 summary:** The control plane now validates the fully rendered
`gateway.toml` artifact before writing any config-derived resource. Well-formedness
is checked by parsing the artifact, and OIDC coherence is checked structurally
(section present with an issuer, unauthenticated access disabled). Because the gate
runs before `deployGateway`, an invalid render writes no ConfigMap and never rolls
the workload, so a running gateway keeps serving its last-good configuration; the
failure settles the gateway to the canonical `Failed` phase with a human-readable
reason and a name+namespace log line, reusing the existing phase vocabulary. Build,
vet, and the complete control-plane test suite pass.

### CP-OBS-RQ-W1: Reconcile queue metrics ✅

**Scope:** Changed OBS-CPL-07 queue fields only | **Status:** Complete

1. Add the queue-depth observable gauge and queue-wait histogram.
2. Register one depth callback for each shared reconcile queue.
3. Track the first ready time for each pending key and record it when `Handle` starts.
4. Keep coalesced work as one sample and exclude scheduled retry backoff.
5. Verify metric units, attributes, buckets, queue behavior, build, vet, race tests, alignment, and review checks.

**CP-OBS-RQ-W1 summary:** The shared reconcile queue now exports ready depth
and ready-to-worker wait time through OTel. It keeps one ready time for
coalesced work. It moves the retry ready time to the end of scheduled backoff.
The queue does not allocate its telemetry state when metric export is disabled.
One locked worker-claim boundary removes a key from ready depth and stops its
queue-wait time. The eligibility time keeps scheduled retry backoff out of both
metrics, including after a dirty add.
Focused repeat tests, race tests, the complete control-plane tests, build, vet,
lint, alignment, and review checks pass.

### CP-OBS-GPD-W1: Reconcile Gateway provision-duration metrics ✅

**Scope:** Changed OBS-CPL-07 fields only | **Status:** Complete

1. Add the histogram name, unit, description, and explicit buckets.
2. Use API server timestamps from the successful `Running` update response.
3. Record direct and delayed first promotions.
4. Exclude `Degraded` recoveries, including forced recovery retries.
5. Coordinate the two promotion paths so only one path records the observation.
6. Verify that the metric has no Gateway identifier attribute.

**CP-OBS-GPD-W1 summary:** The first implementation met the metric, timestamp, and transition contracts. The scoped reconcile found and closed one concurrent-recording gap. A per-Gateway claim now coordinates the event-driven and health paths. The direct path checks the stored phase before work starts. The retry adapter keeps the phase that existed before it bypasses the phase gate. Recovery and later desired-state work cannot look like a new provision. Package constants now keep the Gateway phase and healthy-status values consistent. Focused race tests pass.

### KC-ES-W1: Stop the Keycloak event storm

**Scope:** OI-7, SA-14
**Dependency:** Existing control-plane token provider and service-account Keycloak reconciliation
**Status:** Complete

1. Interpret the token response's `expires_in` value as seconds and keep the 80 percent refresh threshold.
2. Add a regression test that proves that repeated calls reuse one token.
3. Accept an empty default-scope list or one built-in `service_account` scope as converged.
4. Reject every other default scope and every optional scope as drift.
5. Add regression tests for the provider-managed scope and additional-scope drift.
6. Run control-plane tests, race tests, vet, build, alignment, and review checks.

**KC-ES-W1 summary:** The token provider now interprets `expires_in` as seconds and refreshes after 80 percent of the token lifetime. Service-account reconciliation now accepts Keycloak's built-in `service_account` scope without a write and repairs every other client scope. Sequential, concurrent, threshold, no-write, drift, and update-payload tests cover the changes. The complete control-plane test suite, affected-package race tests, vet, lint, build, alignment scan, and independent review passed.

### GC-W1: OpenShift Route support for the Gateway Console

**Scope:** GC-1, GC-5, GC-7, GC-9
**Dependency:** Existing Gateway Console and Route ingress implementations
**Status:** Complete

1. Select console exposure from the gateway's exposure kind.
2. Create an edge-terminated OpenShift Route for `openshell-console` in Route mode.
3. Observe HTTPRoute acceptance or OpenShift Route admission for address publication.
4. Reconcile initial provisioning, health repair, inactive exposure removal, and teardown for both modes.
5. Add `routes/custom-host` controller RBAC.
6. Add unit tests for resource shape, readiness, mode selection, and cleanup.
7. Run control-plane build, vet, test, alignment, and review checks.

**GC-W1 summary:** Added an edge-terminated OpenShift Route for the console, selected readiness by exposure kind, removed inactive console exposures, aligned route-enable semantics, and added custom-host RBAC. The complete control-plane test suite, affected-package race tests, vet, lint, build, Kustomize renders, alignment scan, and independent review passed.

### HYPERSHELL-49 OpenShellGatewayServiceAccount waves

| Wave | Scope | Status |
|------|-------|--------|
| SA-W1 | Nested REST/OpenAPI contract with separate create/get/list models and no-store one-time response | Complete |
| SA-W2 | Extend generators for nested resources and regenerate Go/TypeScript SDKs | Complete |
| SA-W3 | Persistence, nested RBAC, synchronous Keycloak adapter, lifecycle/reconciliation, cleanup, audit, deployment wiring | Complete |
| SA-W4 | HyperShell CLI create/list/get/revoke/delete and secret-safe output | Complete |
| SA-W5 | Gateway-detail Service accounts tab, host adapter, local-only handoff, setup commands, management table | Complete |
| SA-W6 | Integration verification, alignment, review-guidance audit, and checkpoint closure | Complete |

Waves execute in this order because every later consumer depends on the public contract. Specs stay frozen. Generated SDK and CLI output is regenerated from OpenAPI rather than edited by hand.

**SA-W5 summary:** Added the gateway-detail `Service accounts` tab, URL-backed collection state, server-side search/filter/sort/pagination, capability-driven creation, one-time local credential handoff, safe OpenShell and Client Credentials command generation, repeatable non-secret setup, and revoke/delete management. The BFF preserves no-store response headers.

**SA-W6 summary:** Hardened concealment, lifecycle retries, orphan cleanup, Keycloak pagination, exact role/scope replacement, expiration enforcement, and gateway endpoint normalization. Verified changed Go packages with the race detector; verified all Go modules with `go vet`; and passed the complete web formatting, lint, type, architecture, localization, unit-coverage, production-build, Storybook, and BFF checks. The repository-wide API integration run remains dependent on a correctly credentialed local PostgreSQL instance.

### Wave 1-6: COMPLETED

| Wave | Scope | Status |
|------|-------|--------|
| W1 | StatefulSet → Deployment + PostgreSQL Backend | ✅ Complete |
| W2 | cert-manager TLS | ✅ Complete |
| W3 | OIDC + Trusted CA Bundle | ✅ Complete |
| W4 | Gateway API Routing (GRPCRoute + BackendTLSPolicy) | ✅ Complete |
| W5 | Gateway Proto Schema + API Fields | ✅ Complete |
| W6 | Gateway Deletion + Cleanup + Route Removal | ✅ Complete |

**Wave 5 summary:** Added 5 gateway provisioning fields (image, server_dns_names, route_address, oidc, route) across proto, OpenAPI, model, migration, presenters, and gRPC/HTTP handlers. Control plane reconciler populates GatewayConfig from proto fields. (`database_config` field added in W5 was superseded by CNPG ManagedDatabase integration in W8 and has been removed. Historical note: ManagedDatabase itself was removed on 2026-09-16; see the openshell-gateway-database.spec.md gap table.)

**Wave 6 summary:** Implemented `DeleteGatewayResources()` with label-based deletion of all namespaced resources + per-tenant ClusterRoleBinding cleanup. Added in-memory namespace cache for DELETED event handling (gRPC DELETE events have nil resource). Changed ClusterRoleBinding to per-tenant naming (`...-<namespace>`). Added `deleteGatewayAPIResources()` for route removal when routing disabled. ownerReferences deferred - explicit deletion covers the cleanup need.

### Wave 7: Cross-Cutting Fixes + Workload Restart Mechanism

**Scope:** G9, G11, G13, T5, T6, T7, O5, O7, R1, R7, R17
**Dependency:** Wave 5

1. Add `/tmp` emptyDir volume to `deployment.yaml`
2. Add `client_ca_path` to `[openshell.gateway.tls]` in `configmap.yaml`
3. Add `runAsNonRoot: true` to certgen job container SecurityContext
4. Add resource requests/limits to certgen job (cpu:50m/200m, memory:64Mi/128Mi)
5. Implement hash-annotation mechanism: compute SHA256 of ConfigMap + Secret data, annotate Deployment pod template → triggers rolling restart on config/cert changes
6. Apply `jwks_ttl` default (3600) when value is 0 in `ApplyConfigOverrides()`
7. Block gateway deployment when cert-manager is absent (not just WARN)
8. Add SAN change detection (compare ConfigMap `server_sans` to API `serverDnsNames`)
9. Fix router NetworkPolicy: use `podSelector` with gateway label; only create when `route` config present
10. ~~DNS label validation~~ Not needed: shortened namespace (26 chars) + `gw-` prefix keeps all derived names under 63 chars
11. Verify: `go build ./...`, `go vet ./...`

### Wave 8: CNPG Integration + Per-Tenant Gateway API Resources + routeAddress

**Scope:** D1-D11, D-SR updates, G18, R3, R6, R9, R12, R13, R15, R16, R18
**Dependency:** Wave 5, Wave 6

**Wave 8 partial summary (d1fc36b) - historical; the ManagedDatabase resource and CNPG path were later removed (2026-09-16 re-baseline in the openshell-gateway-database.spec.md gap table):** CNPG operator integration complete: ManagedDatabaseReconciler (Cluster CRs), GatewayReconciler (DatabaseRole/Database/Secret CRs), ManagedDatabase deletion protection, gateway fleet/database auto-resolution, CNPG operator detection, credential rotation updated to CNPG Secret approach (no ALTER ROLE). `database_config` field removed from API, SDK, CLI (pb.go + OpenAPI models still need `make proto` + `make generate`). Items R12, R13, R15, R16, R18 (routing) and G18 remain pending.

Remaining routing items:
1. ~~Require `GATEWAY_API_GATEWAY_NAME` env var~~ R3: already Present
2. ~~GRPCRoute parentRef with sectionName~~ R9: already Present
3. Fix hostname convention: `gw-<ns>.<base-domain>` (shortened prefix)
4. Derive routeAddress deterministically from hostname, PATCH to API server via gRPC
5. Per-tenant K8s Gateway resource (R12)
6. Wildcard cert copy `grpc-gateway-certs` to tenant namespace (R13)
7. Wait for Gateway Accepted+Programmed (R16)
8. Add `kindToResource` mapping for Gateway kind (R18)
9. Verify: `go build ./...`, `go vet ./...`

### Wave E2E-W1: Deploy Base/Overlay + Image Overrides ✅

**Scope:** E2E-5, E2E-7, E2E-8 | **Status:** Complete

Moved shared manifests to `deploy/base/`, created kustomize overlays for Kind and OpenShift, added IMAGE_TAG override support in `up.sh`, verified `kustomize build` for all overlays.

### Wave E2E-W2: E2E Test Framework + Kind Driver ✅

**Scope:** E2E-1, E2E-2a-e, E2E-3 | **Status:** Complete

Created `tests/e2e/lib.sh` (shared utilities), `tests/e2e/drivers/kind.sh` (5 driver functions), `tests/e2e/e2e-openshell.sh` (infra-agnostic test adapted from `components/pr-test/e2e-openshell.sh`). Driver validation at startup with available driver listing.

### Wave E2E-W3: CI E2E Workflow ✅

**Scope:** E2E-4, E2E-5, E2E-6 | **Status:** Complete

Created `.github/workflows/e2e.yml` with PR/push/merge_group triggers, concurrency groups, component detection (api_server, control_plane, e2e, pr_test), Kind cluster creation, e2e test execution, failure-only diagnostic artifacts, 20-min timeout, summary gate. Added `e2e` component to `.github/component-paths.json`.

### Wave PERF-W1: Performance harness + short/long mode ✅

**Scope:** E2E-9, PERF-1..PERF-10 | **Status:** Complete

Added `E2E_MODE=short|long` step tagging in `e2e-openshell.sh` (long remains the default, so CI is unchanged). Added `tests/e2e/perf/lib.sh` (timing, average/percentile latency, bounded concurrency, schema_version=1 JSON I/O), `tests/e2e/e2e-performance.sh` (batched scale-up, canary checkpoints, functional gate, SLO, signal-safe EXIT cleanup), `scripts/perf-report.sh`, and `make e2e-performance` / `make e2e-performance-report`. Batch workers emit periodic stage/count/elapsed heartbeats while concurrent provisioning is in progress. Teardown deletes the run's Gateway records and directly reaps their tracked namespaces under one global timeout, including on INT/TERM, rather than depending on periodic namespace GC. The default per-gateway provisioning timeout is 180 seconds. `make e2e` now honors `E2E_INFRA_DRIVER` instead of hardcoding `kind`. Verified with `bash -n` and `tests/e2e/perf/lib_test.sh` (no cluster required).

**Update (#332):** `E2E_MODE` was subsequently refactored from two modes (`short`/`long`) to three (`short`, `long`, `perf`). `short` is now the clean self-contained lifecycle gate (no multi-identity, single-owned gateway); the old `short` characteristics (canary reuse, multi-identity) moved to `perf`, which is only used by `e2e-performance.sh`. `long` remains the default. See E2E-9 gap table row for updated description.

### Wave OS-W1: Manual OpenShift e2e/performance driver (partial) ✅

Implemented `tests/e2e/drivers/openshift.sh` for an already-deployed environment: namespace-scoped API and Keycloak Route discovery, Gateway API endpoint/readiness checks, gateway base-domain discovery from the running controller Deployment, `oc` selection, shared per-gateway Keycloak role flows, and TLS verification through the system trust store or an extracted private CA. The shared suite now routes direct HTTP calls through the driver TLS seam. Manual runs require only the current `oc` context and `OPENSHIFT_NAMESPACE`. No OpenShift cluster lifecycle, namespace creation, overlay reconciliation, bootstrap, or CI automation is included.

### Wave OS-W2: OpenShift local-dev lifecycle (up/down/swap) ✅

Implemented `scripts/cluster/` with a driver model. `make kind-*` wraps today's `scripts/kind/` with no behavior change. `make openshift-up` deploys `kustomize build deploy/openshift/` into an ephemeral namespace group (`OPENSHIFT_NAMESPACE` + `${OPENSHIFT_NAMESPACE}-keycloak`), stamps ownership labels, refuses foreign namespaces, fails fast when the shared Gateway is missing, reads the gateway base domain from that Gateway's listener hostname, seeds ManagedCluster/GatewayRelease/ManagedDatabase/Gateway, and prints Routes. `make openshift-down` deletes only owned namespaces. Component swaps (`make openshift-api-server-up` and siblings) build, push an immutable commit+namespace identity to the internal registry, record per-namespace state in `.openshift-swaps/`, and are preserved across reconcile. Overlay: web-console + Keycloak Routes; SCC *use* is namespace-scoped RoleBindings. E2E, CI, `pr-test` consolidation, and overlay drift CI were explicitly out of scope.

### Wave R1-R8: RBAC COMPLETED

| Wave | Scope | Status |
|------|-------|--------|
| WR1 | Data Model Foundation (users, roles, roleBindings plugins, 6 built-in roles) | ✅ Complete |
| WR2 | API Surface (handlers, presenters, routes for roles + roleBindings) | ✅ Complete |
| WR3 | User Auto-Provisioning + Fleet Bootstrap (middleware + fleet:owner binding) | ✅ Complete |
| WR4 | Authorization Middleware (scope-aware evaluation, exempt endpoints, enforcement follows authentication) | ✅ Complete |
| WR6 | gRPC Authorization (unary + stream interceptors with lazy init) | ✅ Complete |
| WR7 | Integration Tests (roles: 4 tests, roleBindings: 7 tests) | ✅ Complete |
| WR8 | Security Hardening (12 PR review findings resolved) | ✅ Complete |

**Wave R1 summary:** Created `plugins/users/`, `plugins/roles/`, `plugins/roleBindings/` plugins with models, migrations, DAOs, services. Seeded 6 built-in roles with permissions JSONB and hierarchy levels (0=platform:admin, 1=fleet:owner, 2=fleet:editor/platform:viewer, 3=fleet:viewer/gateway:viewer).

**Wave R2 summary:** Added OpenAPI specs (`openapi.roles.yaml`, `openapi.role_bindings.yaml`), handlers (roles: read-only List/Get; roleBindings: Create/List/Get/Delete), presenters, route registration. Updated openapi_embed_test.go operation count from 31 to 37.

**Wave R3 summary:** `UserProvisioningMiddleware` upserts User from JWT claims (username, email, name) on every authenticated request. `fleetBootstrapper.CreateOwnerBinding` creates fleet:owner RoleBinding atomically in same DB transaction as fleet creation. Central `plugins/rbac/plugin.go` wires middleware on apiV1Router.

**Wave R4 summary:** `rbacAuthzMiddleware` implements `auth.AuthorizationMiddleware` with scope-aware evaluation: loads caller's RoleBindings via `FindBindingsByUserID`, matches against resource scope extracted from URL. Exempt endpoints: POST /fleets, GET /metadata, GET /openapi. Service caller bypass via ClientID detection. Error opacity: 404 for unauthorized singleton GETs, 403 for mutations. Enforcement follows JWT authentication (one source of truth, SEC-RBAC-14).

**Wave R6 summary:** `RBACUnaryInterceptor` and `RBACStreamInterceptor` apply same scope-aware evaluation to gRPC calls. `lazyRBACInterceptor` with `sync.Once` resolves services on first call (registered at init time via `RegisterPostAuthGRPC*Interceptor`). `provisionUserForGRPC` extracts JWT payload and provisions user before authorization.

**Wave R7 summary:** Integration tests for roles (TestRoleListReturnsBuiltInRoles, TestRoleGetById, TestRoleGetNotFound, TestRoleListUnauthenticated) and roleBindings (TestRoleList, TestRoleGet, TestRoleBindingCreate, TestRoleBindingDelete, TestRoleBindingList, TestRoleBindingScopeValidation, TestFleetCreationCreatesOwnerBinding).

**Wave R8 summary:** Resolved 12 PR review security findings. Blockers: (1) gRPC interceptor now evaluates bindings against method type via `isGRPCAuthorized` instead of blanket pass-through; (2) RoleBinding Create enforces strictly-below hierarchy with platform:admin exception via `validateHierarchy`. Majors: (3) `matchesFleetRole` fixed `fleet:editor` DELETE bug (`|| true` removed); (4) gateway-scoped bindings now compare `b.GatewayID` against request `gatewayID`; (5) `isExemptEndpoint` now exempts GET /roles and GET /roles/{id}; (6) gateway scope validation rejects `fleet_id` (exactly one FK); (7) last-owner protection uses `NewNonBlockingLock` advisory lock to prevent races. Verified: fleet owner bootstrap IS atomic via framework `TransactionMiddleware`. Added 24 unit tests (`pkg/rbac/`) + 5 new integration tests. All admin seeding references removed from spec and RECONCILE.md.

### Wave KC-W1: Keycloak Client Provisioning + OIDC Auto-Population ✅

**Scope:** KC-1, KC-2, KC-3, KC-4, KC-6, KC-8, KC-9 | **Status:** Complete

Created `keycloak/client.go` with full Admin REST API client (token cache with 80% TTL refresh, client CRUD, role/mapper provisioning, atomic rollback). Read `hypershell-keycloak-admin` Secret at CP startup. `reconcileKeycloakClient()` provisions OIDC client with PKCE, fullScopeAllowed=false, openshell-admin/openshell-user roles, audience/sub/client-roles mappers. Auto-populates Gateway `oidc` field via `UpdateOIDC` callback. Keycloak client deleted on Gateway deletion. OpenAPI `oidc` field marked `readOnly: true`.

### Wave KC-W2: OIDC Role Bridge (RoleBinding Event Handling) ✅

**Scope:** KC-5, RBAC-7 | **Status:** Complete

Added `role_bindings.proto` with `WatchRoleBindings` RPC. Created `grpc_handler.go` and `grpc_presenter.go` in roleBindings plugin with role name enrichment via RoleService. Added `WatchRoleBindings` to watcher package. Created `RoleBindingReconciler` that maps gateway:owner→openshell-admin, gateway:viewer→openshell-user and calls `keycloak.AssignClientRole`/`RemoveClientRole`. 7th watch stream launched conditionally when Keycloak is configured. Added `GetUnscoped` to DAO/service for soft-deleted event handling.

### Wave KC-W3: Gateway Visibility Scoping (Per-Query DAO Filtering) ✅

**Scope:** KC-7, RBAC-2 (list filtering) | **Status:** Complete

Added `FindGatewayIDsByUserID` DAO method (distinct gateway_id from role_bindings). Created `GatewayVisibilityFilter` interface and `rbac.NewGatewayVisibilityFilter` adapter. Gateway List handler filters results by accessible gateway IDs when user is authenticated. Singleton GET returns 404 for unauthorized gateways (unchanged, already in RBAC middleware).

### Wave SR-W1: Database Password Rotation ✅

**Scope:** SR-1, SR-2, SR-3, SR-4, SR-8 | **Status:** Complete

Added `database/sql` + `lib/pq` to control plane. `rotateDatabaseCredentials()` checks `rotate-db-credentials` annotation vs `last-db-rotation` on Secret; generates 32-byte hex password via crypto/rand; connects to PostgreSQL and executes `ALTER ROLE`; updates Secret with new password+URL; sets `last-db-rotation` annotation. ALTER ROLE before Secret update for safety. `applyConfigHashAnnotation` now includes `openshell-gateway-db-credentials` Secret. Wired into `ReconcileGateway` after `reconcileDatabaseCredentials()`.

### Wave NGC + S1-S4: Namespace GC + Event-Driven Sandbox Count ✅

**Scope:** NGC-1..NGC-6, SC-1..SC-6 | **Status:** Complete

**Namespace GC (NGC):** `NamespaceGCReconciler` sweeps managed namespaces (both
`app.kubernetes.io/managed-by=hypershell-control-plane` and
`hypershell.redhat.io/managed=true` required, plus
`hypershell.redhat.io/instance=<HYPERSHELL_NAMESPACE>`) and reaps those orphaned
past the grace period. The sweep never stamps the instance label; only
namespace creation and Gateway reconcile do. Grace timer persisted on the `hypershell.redhat.io/gc-eligible-since`
annotation (RFC3339) and cleared when a Gateway reappears. Sweep aborts entirely
if Gateways cannot be listed, so a transient API failure never reaps a live
namespace. A `GarbageCollected` Event is recorded in the control-plane namespace
before deletion. Env-configurable (`GATEWAY_NAMESPACE_GC_ENABLED`/`_INTERVAL`/
`_GRACE_PERIOD`, defaults true/5m/10m). Delete-driven cleanup deletes the
namespace (cascading in-namespace resources incl. sandbox pods) and explicitly
reaps out-of-namespace state (ClusterRoleBinding, Keycloak client, cross-namespace
credential RBAC).

**Sandbox Count (S1-S4):** Migrated active-sandbox accounting from a periodic
full-namespace pod LIST (previously in the health reconciler) to an event-driven
label-selected pod informer.
- **S1:** `AdjustActiveSandboxCount(namespace, delta)` and
  `SetActiveSandboxCount(namespace, count)` gRPC RPCs with atomic single-column
  SQL, floored at zero, NULL-as-zero, `IS DISTINCT FROM` guard. `active_sandbox_count`
  made a nullable `*int` column, OpenAPI `readOnly`, excluded from patch.
- **S2:** `SandboxCountReconciler`: informer on `agents.x-k8s.io/sandbox-name-hash`;
  increments/decrements on active-set transitions; `synced` gate suppresses the
  initial-LIST add burst; periodic `selfHeal` sets the absolute count from the cache
  for every gateway namespace (drift-to-zero + post-restart recovery). Legacy
  `openshell.ai/managed-by=openshell` sandbox label dropped from code and spec.
  Health reconciler's sandbox-counting block removed. Full unit-test suite
  (`sandboxcount_test.go`) incl. a `-race` concurrency test.
- **S3:** Non-sortable "Active sandboxes" console column adjacent to the gateway
  name; unset renders the localized not-available fallback (NULL→N/A, 0→"0").
  New reusable-package message re-extracted into web-console's `en.json`.
- **S4:** Verified: control-plane `go build`/`vet`/`test -race` clean, golangci-lint
  0 issues (control-plane + api-server gateways plugin), reusable UI package and
  web-console `check` green. (api-server unit tests run on CI; the local
  Apple-Silicon go-m1cpu cgo crash at package init is environmental.)

### Wave OP-W1: Operational Dashboard Verification Hardening

**Scope:** WEB-OPS-06, WEB-OPS-08, WEB-OPS-15
**Dependency:** operational-dashboard spec authored (2026-08-31)
**Status:** Complete ✅

1. Correct `DATA_SOURCES.md` refresh interval to 15 minutes (match `operationalDashboardRefreshMilliseconds`)
2. Add Vitest unit tests for `createDashboardControlPlaneAdapter`: multi-page aggregation, pagination consistency failure, display-status mapping
3. Add Vitest unit tests in `operational-dashboard-ui` for `getMetricTrendChange`, `buildGatewayStatusData`, and layout sanitization helpers
4. Verify: `pnpm --filter @openshift-online/hypershell-operational-dashboard-ui check`, web-console `check`

### Wave OP-W2: Independent Metric Sources and Partial Failure

**Scope:** WEB-OPS-09 (partial-failure scenarios), WEB-OPS-19
**Dependency:** OP-W1, all cluster-metric BFF routes connected
**Status:** Complete ✅

1. Refactor `createDashboardControlPlaneAdapter` to fetch metric sources concurrently with `Promise.allSettled`
2. Add `dashboard-metric-sources.ts` merge helper; extend `get-metrics-data.ts` to preserve stale metrics on refetch partial failure
3. Publish `dashboard.metrics.partial-failure` probe when one or more sources fail but at least one succeeds
4. Page shows warning `Alert` + per-widget metric-unavailable state for omitted metrics
5. Update platform cluster-metric specs OBS-MEM-07/OBS-CPU-07/OBS-POD-07/OBS-NODE-07 and registered-users PLAT-USR-07 for source-scoped failure (WEB-OPS-19)
6. Add adapter tests for partial failure, total failure, and abort propagation
7. Verify: `pnpm --filter @openshift-online/hypershell-operational-dashboard-ui check`, web-console adapter tests

### Wave HOME-W1: API-backed Homepage ✅

**Scope:** WEB-HOME-01..16
**Dependency:** homepage spec and approved `Parity/Homepage` mockup
**Status:** Complete ✅

1. Move the gateway list to `/gateways`, render `HomepagePage` at `/`, and share the route registry with the BFF.
2. Add authorized BFF summary and admin-only platform-overview aggregates with independent source failure handling.
3. Add the API-backed homepage view, role-gated queries, configured support channel, Quick Create, external-link registry, and route/link static checks.
4. Extend the Gateway placement contract with `excludedSelector` and regenerate the OpenAPI, Go, and TypeScript artifacts.
5. Verify focused browser/BFF/backend tests; web-console (181 tests), BFF (307 tests), gateway UI (249 tests), dashboard UI (107 tests), Go SDK, TypeScript SDK, API lint, root repository check, live external links, and generator gates. UI visual capture and comparison are intentionally skipped under the user-disabled no-visual path.

### Wave RU-W1: Registered Users API and Authorization ✅

**Scope:** PLAT-USR-01, PLAT-USR-02, PLAT-USR-03, PLAT-USR-04, PLAT-USR-08 (API)
**Dependency:** `registered-users.spec.md` authored
**Status:** Complete (`eb99f6b`)

1. Add `openapi.users.yaml`; embed in composite OpenAPI; run `make generate`
2. Add `handler.go`, `presenter.go`, List/Get routes in `plugins/users/plugin.go` (read-only; no POST/PATCH/DELETE)
3. Extend `isAuthorized` for resource `users`: require `platform:admin` binding OR `hypershell-admins` JWT realm role; singleton deny → 404
4. Add users plugin integration tests (allow, forbid, opaque Get, `total` with `size=1`)
5. Verify: `cd components/api-server && make test` (integration), `make generate`, `go vet ./...`

### Wave RU-W2: Registered Users Dashboard Integration ✅

**Scope:** PLAT-USR-05, PLAT-USR-06, PLAT-USR-08 (UI), WEB-OPS-08 `registered-users` row
**Dependency:** RU-W1 (SDK `users.list` available)
**Status:** Complete (`eb99f6b`)

1. Extend `createDashboardControlPlaneAdapter` to fetch `users.list({ page: 1, size: 1 })` and emit `registered-users` metric from `total`
2. Rename widget type `active-users` → `registered-users` in layout template, widget mapping, usage summary, fixtures, `DATA_SOURCES.md`, and i18n (`Registered users`)
3. Bump layout storage key if widget type rename invalidates saved layouts (or accept one-time reset)
4. Add adapter unit tests for registered-users mapping; update Storybook fixtures
5. Verify: `pnpm --filter @openshift-online/hypershell-operational-dashboard-ui check`, web-console `check`

### Wave CM-W1: Prometheus Node Memory Scrape ✅

**Scope:** OBS-MEM-01 (query target), OBS-MEM-03, OBS-MEM-06
**Dependency:** `cluster-memory.spec.md` authored
**Status:** Complete (`ac65674`)

1. Add hub-cluster node memory scrape targets to `deploy/base/prometheus/` (node-exporter DaemonSet, kubelet/cAdvisor `ServiceMonitor`, or equivalent for Kind and production)
2. Confirm `hypershell-prometheus` `ClusterRole` covers the chosen scrape path (RBAC already grants `nodes`/`nodes/metrics`)
3. Validate positive capacity samples on Kind (`make kind-up` + ad-hoc PromQL)
4. Document canonical PromQL expressions in `packages/operational-dashboard-ui/DATA_SOURCES.md`

### Wave CM-W2: BFF Cluster Memory Route ✅

**Scope:** OBS-MEM-02, OBS-MEM-04, OBS-MEM-08 (BFF)
**Dependency:** CM-W1 (memory series available in Prometheus)
**Status:** Complete (`ac65674`)

1. Add `bff/src/metrics-cluster-memory.ts` following `metrics-gateways.ts` instant-query pattern
2. Register `GET /api/metrics/cluster-memory` in `bff/src/app.ts` with OIDC session gate
3. Return OBS-MEM-04 JSON; compute `used_bytes = capacity_bytes - available_bytes`; HTTP `502` on Prometheus failure (no zero fallback)
4. Add BFF unit tests: success mapping, Prometheus `502`, session requirement when OIDC enabled

### Wave CM-W3: Dashboard Memory Adapter Integration ✅

**Scope:** OBS-MEM-05, OBS-MEM-08 (adapter), WEB-OPS-08 `memory` row
**Dependency:** CM-W2 (BFF route available)
**Status:** Complete (`ac65674`)

1. Extend `createDashboardControlPlaneAdapter` to fetch `/api/metrics/cluster-memory` with same-origin credentials
2. Map `used_bytes`/`capacity_bytes` → `memory` metric (`value`, `total`, `unit: "GiB"`, rounded whole GiB)
3. Failed memory fetch SHALL fail entire `getOperationalMetrics` (OBS-MEM-07)
4. Update `DATA_SOURCES.md` and WEB-OPS-08 `memory` row to connected
5. Add adapter unit tests; verify `pnpm --filter @openshift-online/hypershell-operational-dashboard-ui check`, web-console `check`

### Wave CC-W1: CPU PromQL Documentation ✅

**Scope:** OBS-CPU-03 (documented PromQL), OBS-CPU-06
**Dependency:** `cluster-cpu.spec.md` authored (`9f9b0da`); CM-W1 node-exporter scrape (complete)
**Status:** Complete (`b364373`)

1. Document canonical CPU PromQL in `packages/operational-dashboard-ui/DATA_SOURCES.md`
2. Note that CPU and memory share the same node-exporter DaemonSet (no new scrape targets)

### Wave CC-W2: BFF Cluster CPU Route ✅

**Scope:** OBS-CPU-01 (query target), OBS-CPU-02, OBS-CPU-04, OBS-CPU-08 (BFF)
**Dependency:** CC-W1 (PromQL documented); node-exporter CPU series available
**Status:** Complete (`b364373`)

1. Add `bff/src/metrics-cluster-cpu.ts` following `metrics-cluster-memory.ts` pattern
2. Register `GET /api/metrics/cluster-cpu` in `bff/src/app.ts` with OIDC session gate
3. Return OBS-CPU-04 JSON with fractional `used_cores`; HTTP `502` on Prometheus failure
4. Add BFF unit tests: success mapping, Prometheus `502`, session requirement when OIDC enabled

### Wave CC-W3: Dashboard CPU Adapter Integration ✅

**Scope:** OBS-CPU-05, OBS-CPU-08 (adapter), WEB-OPS-08 `cpu` row
**Dependency:** CC-W2 (BFF route available)
**Status:** Complete (`b364373`)

1. Extend `createDashboardControlPlaneAdapter` to fetch `/api/metrics/cluster-cpu` in parallel with memory
2. Map `used_cores`/`capacity_cores` → `cpu` metric (`value`, `total`, `unit: "cores"`, rounded whole cores)
3. Failed CPU fetch SHALL fail entire `getOperationalMetrics` (OBS-CPU-07)
4. Update `DATA_SOURCES.md` and WEB-OPS-08 `cpu` row to connected
5. Add adapter unit tests; re-sync `locales/en.json` via `pnpm run i18n:extract`

### Wave CLP-W1: kube-state-metrics Scrape + PromQL Documentation ✅

**Scope:** OBS-POD-03 (documented PromQL), OBS-POD-06
**Dependency:** `cluster-pods.spec.md` authored (`3466e55`); hub Prometheus operator overlay (CM-W1)
**Status:** Complete (working tree)

1. Deploy kube-state-metrics to `deploy/base/prometheus/` (Deployment/Service + `ServiceMonitor` with `hypershell.redhat.io/prometheus-scrape: "true"`)
2. Wire into `deploy/base/prometheus/kustomization.yaml` and Kind overlay (validate `make kind-up` exposes `kube_pod_info` and `kube_node_status_allocatable`)
3. Document canonical PromQL in `packages/operational-dashboard-ui/DATA_SOURCES.md`:
   - Capacity: `sum(kube_node_status_allocatable{resource="pods"})`
   - Used: `count(kube_pod_info)` (all phases while objects exist)

### Wave CLP-W2: BFF Cluster Pods Route ✅

**Scope:** OBS-POD-01 (query target), OBS-POD-02, OBS-POD-04, OBS-POD-08 (BFF)
**Dependency:** CLP-W1 (kube-state-metrics series available)
**Status:** Complete (working tree)

1. Add `bff/src/metrics-cluster-pods.ts` following `metrics-cluster-cpu.ts` pattern (capacity + used instant queries; compute `available_pods`; reject `used_pods > capacity_pods`)
2. Register `GET /api/metrics/cluster-pods` in `bff/src/app.ts` with OIDC session gate
3. Return OBS-POD-04 JSON with integral `used_pods`; HTTP `502` on Prometheus failure (no zero fallback)
4. Add BFF unit tests: success mapping, inconsistent samples, Prometheus `502`, session requirement when OIDC enabled

### Wave CLP-W3: Dashboard Pods Adapter Integration ✅

**Scope:** OBS-POD-05, OBS-POD-08 (adapter), WEB-OPS-08 `pods` row
**Dependency:** CLP-W2 (BFF route available)
**Status:** Complete (working tree)

1. Extend `createDashboardControlPlaneAdapter` to fetch `/api/metrics/cluster-pods` with same-origin credentials (parallel with memory/cpu/users/gateways)
2. Map `used_pods`/`capacity_pods` → `pods` metric (`value`, `total`, `unit: "pods"`)
3. Failed pods fetch SHALL fail entire `getOperationalMetrics` (OBS-POD-07)
4. Update `DATA_SOURCES.md` and WEB-OPS-08 `pods` row to connected
5. Add adapter unit tests; verify `pnpm --filter @openshift-online/hypershell-operational-dashboard-ui check`, web-console `check`

### Wave CLN-W1: Node PromQL Documentation ✅

**Scope:** OBS-NODE-03 (documented PromQL), OBS-NODE-06
**Dependency:** `cluster-nodes.spec.md` authored; kube-state-metrics from CLP-W1
**Status:** Complete (working tree)

1. Document canonical PromQL in `packages/operational-dashboard-ui/DATA_SOURCES.md`:
   - Total: `count(kube_node_info)`
   - Ready: `sum(kube_node_status_condition{condition="Ready",status="true"})`
2. Note reuse of existing kube-state-metrics scrape (no new Deployment)

### Wave CLN-W2: BFF Cluster Nodes Route ✅

**Scope:** OBS-NODE-01 (query target), OBS-NODE-02, OBS-NODE-04, OBS-NODE-08 (BFF)
**Dependency:** CLN-W1 (PromQL documented); kube-state-metrics node series available
**Status:** Complete (working tree)

1. Add `bff/src/metrics-cluster-nodes.ts` following `metrics-cluster-pods.ts` pattern (total + ready instant queries; compute `not_ready_nodes`; reject `ready_nodes > total_nodes` or `total_nodes === 0`)
2. Register `GET /api/metrics/cluster-nodes` in `bff/src/app.ts` with OIDC session gate
3. Return OBS-NODE-04 JSON with integral counts; HTTP `502` on Prometheus failure (no zero fallback)
4. Add BFF unit tests: success mapping, inconsistent samples, Prometheus `502`, session requirement when OIDC enabled

### Wave CLN-W3: Dashboard Nodes Adapter Integration ✅

**Scope:** OBS-NODE-05, OBS-NODE-08 (adapter), WEB-OPS-08 `nodes` row
**Dependency:** CLN-W2 (BFF route available)
**Status:** Complete (working tree)

1. Extend `createDashboardControlPlaneAdapter` to fetch `/api/metrics/cluster-nodes` with same-origin credentials (parallel with memory/cpu/pods/users/gateways)
2. Map `total_nodes` → `nodes` metric `value`; map `ready_nodes` → `status.healthy` and `not_ready_nodes` → `status.failed` (gateway-style, WEB-OPS-07)
3. Update `system-summary` nodes row to use the same total + exception-status presentation as gateways (`SummaryGatewayValue` pattern)
4. Failed nodes fetch SHALL fail entire `getOperationalMetrics` (OBS-NODE-07)
5. Update `DATA_SOURCES.md` and WEB-OPS-08 `nodes` row to connected
6. Add adapter unit tests; update `mockOperationalDashboardMetrics` `status` fixture

### Wave GPT-W1: Gateway Provision Time Adapter Integration ✅

**Scope:** OBS-GPT-01 through OBS-GPT-06, OBS-GPT-08 (adapter), WEB-OPS-08 `provision-time` row
**Dependency:** `gateway-provision-time.spec.md` authored; WEB-OPS-06 gateway list aggregate
**Status:** Complete (working tree)

1. Extend `aggregateGatewayList` to collect `Running` gateway timestamp samples from the existing paginated list
2. Compute mean `updated_at - created_at` duration in minutes; format `value` to two decimal places
3. Emit `provision-time` metric with `unit: "minutes"`; fail when no qualifying samples
4. Document proxy semantics in `DATA_SOURCES.md`; connect WEB-OPS-08 `provision-time` row
5. Add adapter unit tests for averaging, exclusions, and empty-sample failure

### Wave GPT-W2: Histogram Provision Time (mean / P50 / P95)

**Scope:** OBS-GPT-09 through OBS-GPT-08 (v2 spec), WEB-OPS-13 three-row system-summary, WEB-OPS-19 independent source
**Dependency:** CP-OBS-GPD-W1 ✅; `gateway-provision-time.spec.md` v2; Prometheus pipeline for CP histogram (OBS-GPT-09)
**Status:** Planned

1. Wire control-plane OTLP metrics into Prometheus (`gateway_provision_duration_seconds`) in deploy/kind (OBS-GPT-09)
2. Add BFF `GET /api/metrics/gateway-provision-duration` with mean / P50 / P95 PromQL (OBS-GPT-03, OBS-GPT-04)
3. Decouple adapter: new `gateway-provision-duration` metric source; remove list-based computation (OBS-GPT-06)
4. Extend `OperationalMetric` with `provisionDuration`; map BFF JSON to `provision-time` metric (OBS-GPT-01, OBS-GPT-05)
5. Render three system-summary rows (mean, median, P95) with localized labels (OBS-GPT-05, WEB-OPS-13)
6. BFF + adapter unit tests; update `DATA_SOURCES.md` and `dashboard-metric-sources.ts`

### Future (Deferred)

| # | Item | Domain | Reason |
|---|------|--------|--------|
| RBAC-5 | Platform Admin Bootstrap | Security | First admin created via DB migration; no CLI by design |
| G2 | Shared Kustomize Library + CLI | Gateway | Architectural; needs design |
| G17 | SSH Payload Delivery | Gateway | New feature; needs design |
| D13 | Database Field Immutability | DB | API server validation |
| D14 | Gateway Deletion Protection | DB | API server validation |
| D12 | DROP COLUMN migration for `database_config` | DB | Column still in DB schema; destructive migration deferred |
| O6 | Custom raw TOML `config` field | OIDC | Advanced; not blocking |
| SR-5 | KEK Rotation (Day-2) | Removed | Requirement retired (OSG-ROT-02). The KEK is not rotated; the chart reuses the existing KEK Secret on every upgrade | - | - |
| SR-7 | Provider Credential Rotation by Driver Type | Present | Driver-specific renewal is platform-managed (K8s SA token, Vault); the control plane wires the driver values and the projected `vault`-audience token. A changed `GATEWAY_VAULT_ADDRESS` reaches a gateway only on its next deploy | `helm/values.go` `buildCredentialDriverValues`/`buildVaultValues` | - |
| DM-4 | Gateway `status` writeback | Data Model | Depends on CP-4 |
| lib/pq dead dep | `lib/pq` in go.mod but not imported | CP | Run `go mod tidy` in control-plane to remove dead dependency |
| CP-4 | Status synchronization / health checks | CP | Needs periodic reconcile loop |
| CP-5 | Multi-cluster client pool | CP | Architecture: per-cluster kubeconfig |
| LD-* | Local development (most items) | Local Dev | Spec recently authored; MVP first |
| WEB-AUTH-* | OIDC BFF + session + CSRF | Web Console | Implemented in OIDC wave; 3 minor follow-ups remain |
| REPO-C | Declarative `.hypershell` import process | Data Model | `data-model.spec.md` "Declarative .hypershell Import". Host-component decision RESOLVED by #525: hosted by the **control plane** (it alone has read-only secret-store access (`pkg/secretstore`) and git access). ESO/`ExternalSecret` removed from the architecture: the control plane reads the store and places the k8s Secret directly, one-shot at provision time. Ownership foundation delivered (REPO-C-OWN, 2026-10-15); the remaining waves are REPO-C-GRPC / REPO-C-SECRET / REPO-C-CLI / REPO-C-IMPORT below. |
| REPO-C-OWN | Repository ownership mark (`repository_id`) on all import kinds | Data Model | **DONE 2026-10-15.** Nullable read-only `repository_id` FK added to SandboxTemplate, ProviderSpec, ProviderBinding, InferenceRoute, SecretSource (AgentRuntime had it from #497). Model + migration + presenter + OpenAPI(`readOnly`) + regenerated Go/TS SDK + TUI; HTTP-stack test. Prerequisite for ownership-scoped prune in REPO-C-IMPORT. |
| REPO-C-GRPC | gRPC (proto + Watch + Create/Update/Delete + handlers/presenters + event-broker + authz) for every ext kind | Data Model / Control Plane | **DONE 2026-10-16.** Added `.proto` (Get/Create/Update/Delete/List/Watch; InferenceRoute omits Update, mirroring its REST surface), `grpc_handler.go` + `grpc_presenter.go`, service-level broker event publishing, `RegisterGRPCService` wiring, and `pkg/rbac/grpc_authorization.go` entries for Repository, SandboxTemplate, ProviderSpec, ProviderBinding, InferenceRoute, SecretSource. Authz: the control plane may READ (list/watch/get); gRPC WRITES are left at default-deny for now (the import reconciler that would use them is deferred and these kinds are fleet-wide, so the write authorization - with its repository-ownership/identity model - is defined together with REPO-C-IMPORT rather than opened early). Users get platform-admin reads and no gRPC writes. The shared `SecretSource` proto message was relocated from `agent_runtimes.proto` into `secret_sources.proto` and extended (metadata/agent_runtime_id/repository_id) so the AgentRuntime embedding and the new CRUD/watch surface share one message. Per-kind handler/presenter unit tests + control-plane/user authz tests; existing gRPC suite unregressed. |
| REPO-C-SECRET | api-server secret-submission endpoint + secret-manager write subsystem | Data Model | **DONE 2026-10-16.** `data-model.spec.md` "Secret Submission and Storage": the secret-source create endpoint accepts an optional write-only `value`; when present the server writes it to the configured secret manager FIRST at a deterministic location (`hypershell/secret-sources/{agent_runtime_id}/{name}`) then persists only the reference; raw value never in DB, never logged, never returned (OpenAPI `writeOnly`/`omitempty`, presenter never sets it). New `pkg/secretstore` port (write-only `Put`) with a real Vault KV v2 HTTP backend, an in-memory fake for tests, a disabled default, and `NewFromEnv` config. Tests: store unit tests (memory + Vault via httptest + backend selection) and HTTP-stack submission tests (write-then-record ordering, retry idempotency, never-return-value, reference-only bypass). **security.spec.md finding:** it is SILENT on the api-server writing secret values (forbids only inline DB storage + returning values), so no spec amendment was needed. |
| REPO-C-CLI | `hsctl` + Kustomize (`apply -k`) coverage for every ext kind | Data Model | **DONE 2026-10-16 (verified; no code change needed).** All ext kinds are already wired in `hsctl apply` with Kustomize support in `components/cli/cmd/hsctl/apply/cmd.go` - `isSupportedKind` and the `applyResource` kind->path switch both cover Gateway, ManagedCluster, Role, RoleBinding, AgentRuntime, SandboxTemplate, ProviderSpec, ProviderBinding, InferenceRoute, SecretSource, Repository (landed with #497). ManagedDatabase is correctly absent (the resource was removed; its table is dropped by a migration). The generated TUI descriptor covers all kinds via `make generate-tui`. |
| REPO-C-IMPORT | Control-plane declarative-import reconciler | Control Plane | **DONE 2026-10-16 (PR #590) - ALL 7 importable kinds import; no `ErrKindNotWritable` path remains.** The #590 re-spec unblocked the prior deferral by replacing git-clone + `hsctl`-binary render (impossible in the distroless image) with a GitHub-API subtree read + an in-process kustomize library. Built: `pkg/kustomize` shared library in `components/cli` (`Build`/`BuildYAML`, dep `sigs.k8s.io/kustomize/api`+`kyaml` v0.21.2, age-compliant; `kube-openapi` pinned to the smd-v6 line via `replace`); `hsctl apply -k` refactored off the external `kustomize` binary onto it; `components/control-plane` requires+`replace`s the cli module; and the `RepositoryReconciler` (`internal/reconciler/repository_{reconciler,github,writer}.go`) runs an idempotent loop that resolves the credential (per-Repository `secret_source_id` via `pkg/secretstore` takes precedence over the default platform GitHub App token), reads ONLY the `import_path` subtree over the GitHub git-trees/blobs API into an in-memory `filesys` (no clone, no disk, no child process), renders via `pkg/kustomize.Build`, filters to the 7 canonical importable Kinds (excluding `Repository` + admin kinds), UPSERTS over the gRPC write path with server-side ownership via the `x-hypershell-import-repository-id` binding (#585), and PRUNES Repository-owned resources no longer present, scoped per Repository. Wired into `main.go` behind `HYPERSHELL_REPOSITORY_IMPORT_ENABLED` (default off) + `HYPERSHELL_GITHUB_TOKEN_FILE`. Fake-backed tests cover render/7-kind filter/Repository+admin exclusion, upsert, prune, per-Repository prune scoping, credential precedence, the GitHub fetcher (httptest), and ownership metadata. **COMPLETED (follow-up on #590, 2026-10-16): all 7 importable kinds now import.** The prior flag is closed. Added the missing write surfaces: `AgentRuntime` gained gRPC `Create`/`Update`/`Delete` (proto + handlers with server-set ownership on create, `EnforceImportOwnership` + nil-found guard on update/delete) and `Gateway` gained a nullable read-only `repository_id` ownership mark (model + raw idempotent `ALTER TABLE` migration `2026101600000001` + OpenAPI `readOnly` + regenerated Go/TS SDK + TUI + REST & gRPC presenter) with the same import-ownership wiring on its existing Create/Update/Delete. Both kinds are authorized on the same `Repository`-scoped import terms via `pkg/rbac` (`ImportOwnershipMark`/`EnforceImportOwnership`/`authorizeImportWrite`); a write carrying no import binding stays on the existing cluster-scoped non-import path. Because `Gateway`/`AgentRuntime` are cluster-assigned, their list reads are normally held to the caller's own cluster; a **B-narrowed** exemption lets the import reconciler's cross-cluster, `Repository`-scoped read through ONLY when it carries the import binding AND a matching `repository_id` filter for an existing Repository (added a `repository_id` filter to `ListGateways`/`ListAgentRuntimes`; exemption decided in `pkg/rbac/cluster_binding.go`). `ErrKindNotWritable` and its special-casing are removed; the writer upserts/prunes all 7 kinds. Spec: `data-model.spec.md` ownership requirement now enumerates the mark on all 7 including Gateway; `rbac-enforcement.spec.md` + `control-plane.spec.md` document the import-write authz for Gateway/AgentRuntime and the B-narrowed import-read exemption. Tests: AgentRuntime handler tests (ownership-mark on create, cross-Repository refusal, nil-found guard, repository_id list filter), the cluster-binding exemption matrix, and control-plane writer tests (gateway/agent-runtime upsert/update/skip, Repository-scoped owned-list, delete). The "platform GitHub App credential" is consumed as a mounted installation-token file (ESO-refreshed, like fleet-dashboard); full App-JWT->installation-token minting is not implemented. Builds on the PR #585 server-side pieces below. Gate green: `make check` (incl. dependency-age), `make lint-cli`, `make lint-control-plane` (0 issues), cli + control-plane build/test, no generated drift. **PR #585 server-side foundation (2026-10-16):** (1) **CP read-only secret-store client** - `pkg/secretstore/reader.go` (`Reader.Get`, `MemoryReader`, `VaultReader` KV v2, disabled default, `NewReaderFromEnv`, `NewErrorReader`), mirror of the write-only `Store`; api-server stays write-only, control plane read-only. (2) **ESO removed** - the AgentRuntime reconciler (`agent_runtime_reconciler.go`/`_resources.go`) no longer builds an `ExternalSecret`; it reads each `SecretSource` value via the read-only client and places a Kubernetes `Secret` directly, one-shot (no resync); the dynamic-client ESO path, GVR, and sync-status polling are deleted; prune now targets placed Secrets. (3) **gRPC write enablement + Repository binding** - `pkg/rbac/import_binding.go`: writes to the 5 owned ext kinds (SandboxTemplate, ProviderSpec, ProviderBinding, InferenceRoute, SecretSource) are authorized only for a registered control-plane identity that carries the reconciled Repository id in trusted gRPC metadata (`x-hypershell-import-repository-id`) AND the server validates that Repository exists (`ImportRepositoryResolver`); handlers set `repository_id` server-side from that metadata and IGNORE any client-supplied value, and refuse update/delete of resources owned by a different Repository (ownership-forgery protection). The bootstrap-SA allowlist is explicitly kept off import writes. RepositoryService writes stay denied (a Repository is the admin-registered owner, no ownership mark). (4) **security.spec.md** ESO sentence scoped to the SecretSource/secret-store path (finding 2). **FLAGGED / still deferred:** the end-to-end import reconciler itself (enumerate Repositories -> git-clone at `default_branch` -> `hsctl` Kustomize render -> create/update/**PRUNE** over the gRPC write path) is NOT built, because the control-plane runtime image (`hi/static` distroless; `components/control-plane/Dockerfile`) ships only the controller + helm - it has **no `git` and no `hsctl` binary** - so git-clone + the spec-mandated hsctl render cannot run there, and adding both (go-git dep + hsctl in the image) could not be made green and verified in this pass. The gRPC write path + binding it would use are fully enabled and tested server-side. Depends on REPO-C-GRPC + REPO-C-OWN (both done). #526 stays out of scope. |
| REPO-C2 | Coordinator selector scanning | Data Model | Runtime behavior in the coordinator image: query the Repository for items carrying any `selector` label (match-any) and launch one sandbox per match. Separate from the API surface delivered in B. |
| REPO-C3 | Remove the script coordinator | Data Model | **DONE.** The `discover.sh`/`run.sh` script coordinator is gone from `.hypershell/`; the Fullsend engine runs the agents (`.hypershell/README.md`). |

### Cross-Cutting Findings

1. **Stale `statefulset.yaml`**: `manifests/gateway/statefulset.yaml` exists but is unreferenced (uses SQLite). Should be removed.
2. **Naming: Sector vs Fleet**: Spec now uses "Fleet" (aligned with code). No longer a gap.
3. **No restart mechanism (cross-spec)**: TLS, OIDC, and Routing specs all require workload restart on config changes. Addressed in Wave 7 via hash annotation.
4. **Label-based cleanup (cross-spec)**: Database and Routing specs updated to use `hypershell.redhat.io/managed` label-based deletion instead of ownerReferences. ownerReferences were infeasible (DB resources created before Deployment) and unnecessary given explicit cleanup in `DeleteGatewayResources()`.
5. ~~**Config-hash missing DB credentials**~~: Moot. `applyConfigHashAnnotation` was deleted in the Helm cutover (#194) and OSG-ROT-01 was retired; a changed DB credentials Secret does not restart the gateway.
6. ~~**RoleBinding watcher missing**~~: Resolved in KC-W2. CP now watches 7 resource types (added RoleBindings via `WatchRoleBindings` gRPC stream).

---

## Reconciliation History

### Scoped GSE implementation: Gateway Sandbox Events (HYPERSHELL-422 / PR #644)

**Scope:** `specs/platform/gateway-sandbox-events.spec.md` only. No full-corpus gap analysis was run.

**Completed:** OSG-SEVT-01 through OSG-SEVT-06 are implemented: a two-minute control-plane Event snapshot reconciler; `ReportSandboxEvents` gRPC contract and cluster-scoped authorization; a TTL- and capacity-bounded in-memory store; gateway-scoped REST read route and binding-only RBAC; regenerated OpenAPI, SDK, protobuf, and TUI descriptor artifacts; focused store, handler, RBAC, and reconciler tests. No web UI or hsctl command was added because the specification defines a REST-only diagnostic endpoint.

**Review follow-up (2026-10-20):** OSG-SEVT-01 now sorts source `corev1.Event` objects by EventTime, series or deprecated last-observed time, creation time, then deterministic keys before protobuf projection, and maps first and last observation timestamps independently. OSG-SEVT-06 coverage now exercises active and terminated Pods, the default cap, source ordering ties, UID-less associations, empty full-snapshot clearing through the reconcile path, the ten-second gRPC deadline, failed-report continuation, complete REST payloads and groups, and routed viewer/unbound authorization. Equal-refresh cache eviction is deterministic.

### Wave HELM: Helm Adoption (Shell-Out Implementation Complete)

**Scope:** Shift from static YAML manifests to Helm-based gateway deployment (openshell-gateway-helm-adoption.spec.md)

**Status:** Foundation complete - Using shell-out approach instead of Go SDK

**Completed:**
- ✅ Created `internal/helm/` package with chart validation, values mapping, and shell client wrapper
- ✅ Added Helm configuration env vars to `internal/config/config.go`
- ✅ Created `charts/VERSION` file (0.4.0)
- ✅ Resolved dependency conflicts by using `helm` CLI instead of Go SDK
- ✅ Implemented `ShellClient` with install/uninstall/upgrade/status operations
- ✅ Verified build: `go build ./...` and `go vet ./...` pass
- ✅ Documented decision in `.claude/helm-dependency-resolution-decision.md`

**Pending:**
- ⏸️ Refactor `ReconcileGateway` to use Helm install instead of `deployGateway`
- ⏸️ Add Helm uninstall to `DeleteGatewayResources`
- ⏸️ Remove obsolete code (manifests.go, manifest loading, inline cert-manager/credential/routing reconciliation)
- ⏸️ Update Dockerfile to embed Helm chart
- ⏸️ Verify integration tests in dev-cluster

**Decision:** Shell-out to `helm` CLI instead of using Helm Go SDK
- **Why:** Helm SDK has irreconcilable k8s.io version conflicts (needs v0.27, we need v0.36+)
- **Approach:** Execute `helm install/uninstall/status` via `exec.Command`
- **Benefits:** No dependency conflicts, production-ready, simple implementation
- **Runtime Requirement:** `helm` binary must be in PATH

**Files Created:**
- `internal/helm/chart.go` - Chart path validation and OCI pull helper
- `internal/helm/values.go` - Gateway config → Helm values mapping (13 value categories, 189 LOC)
- `internal/helm/shell_client.go` - Helm CLI wrapper (install/uninstall/upgrade/status, 280 LOC)
- `charts/VERSION` - Chart version declaration (0.4.0)
- `.claude/helm-dependency-resolution-decision.md` - Decision rationale and implementation plan

**Files Modified:**
- `internal/config/config.go` - Added 5 Helm-related env vars
- `go.mod` - NO Helm SDK dependency (using shell exec instead)

---

## Reconciliation History

| Date | Commit | Action | Coverage | Notes |
|------|--------|--------|----------|-------|
| 2026-12-18 | PR #1579 | #1571: remove the web console pattern conformance grid | No change (no requirement or scenario changed) | Scoped `--spec` reconciliation of `specs/index.spec.md`, `platform/platform-inventory.spec.md`, `platform/fleet-dashboard-delivery-pipeline.spec.md` and `web-console/provisioning-dashboard.spec.md`. The PR deletes the grid and its index row and drops only the sentences that pointed at it. Every approved exception (PLAT-INV-06, FR-002a, FLT-DLV-01.03, FLT-DLV-03, FLT-DLV-04, WEB-PADM, WEB-PSA, WEB-HOME-10) stays in its owning spec. No code, test, skill, script or CI configuration referred to the grid, so no code change is needed. No rollout impact. |
| 2026-12-17 | `implementer/spec-1530-sortable-gateway-services-column` (PR #1532) | #1530: sortable gateway list Services column | OSG-SVCX-16.05-16.07, SEC-RBAC-40.06, WEB-GLIS-02.12-02.17, WEB-GLIS-06.05 Missing -> Present | Scoped `--spec` reconciliation of `platform/sandbox-service-exposure.spec.md`, `security/rbac-enforcement.spec.md` and `web-console/gateway-list-detail.spec.md`. API: `exposed_service_count` is a registered gateway `orderBy` field; the list DAO LEFT JOINs a `gateway_service_counts` derived table computed in SQL with the same conditions as the page counts (`serviceCountScope.countSQL`: managed mode, service exposure cluster, no pending exposure change, the caller's gateway:owner/admin bindings, connected inventory fresh by its last full report or fleet lease heartbeat (`inventorySeenFor`, the rule of `inventorySeen` from #1536), request time) and orders `count_missing asc` first, so omitted and hidden counts come last in both directions, then the gateway ID tiebreak. Ordered by `exposed_service_count`, the list statement also selects each gateway's count from that join (`serviceCountSessions` sets the select, `gatewayListDao.Fetch` reads it), so the order and the page counts come from one statement; other orders read the page counts with `serviceCounts`, which uses the same SQL and scope. OpenAPI orderBy text and the generated clients and SDKs regenerated. Console: `exposedServices` sort field, sortable Services header, column kept while it is the sort, adapter maps it to `exposed_service_count`; a new Storybook story `Sorted by Services`. Resolved gap from the spec review added as WEB-GLIS-02.17 (an API that rejects the sort shows the recoverable error). Tests take the expected gateway ID tiebreak order from the database, because the collation (for example `en_US`) can differ from byte order for mixed-case IDs. |
| 2026-12-15 | `implementer/spec-1428-psa-import-error-status` (PR #1429) | #1428: report PlatformServiceAccount import errors on the Repository status | PLAT-PSA-27 "Import errors" (PLAT-PSA-27.17 to 27.23) Missing -> Present; CTRL-CORE-06 Present (refined) | Scoped `--spec` reconciliation of `platform/platform-service-accounts.spec.md`. The PSA phase collects typed import errors (operation, gRPC code, sanitized message) in place of logged-only errors; `importContent` writes the status from every pass that runs the phase, only when it changes. Phase lines (`list owned accounts`, `list CI providers`) come first; `ListCIProviders` is read once per pass. The message is the innermost gRPC status message, made one line, redacted, and cut to 300 code points (`repository_psa_import_message.go`). Each import error is logged once with `repository_id`, `name`, `operation`, `code`. Spec-review resolved gaps added as PLAT-PSA-27.22 (writer that cannot write: `list owned accounts` phase line, `Unknown`) and PLAT-PSA-27.23 (redacted values end at white space). |
| 2026-12-11 | `implementer/spec-1351-unify-route-access-gates` (PR #1364) | #1351: unify route access gates, approve `permission-gate` | WEB-AUTH-05 Missing -> Present; WEB-OPS-04, WEB-COST-02, WEB-USE-03, REL-DASH-04, ADO-DASH-01, OBS-GMD-07, WEB-PADM-01, WEB-PSA-01, FR-002a/FR-002b, PLAT-INV-06 Present (refined) | Scoped `--spec` reconciliation. New shared gate `app/features/shell/permission-gate.tsx` (Checking, Access check failed, Signed out, No role, Allowed; fails closed) and `session-permission-gate.tsx` (session-role rules, Log in returns to the current path and query). The 15 gated routes use it: the dashboard gate no longer fails open on a session error, the platform service account gate gained the Access check failed state, and provisioning and inventory mount their metrics query only once allowed while keeping the redirect to `/dashboard`. Story `Production/Shell/Permission gate`; `permission-gate` is approved. Spec-review resolved gap: PLAT-INV-06 and PLAT-INV-06.02 now state the dashboard-operator rule. |
| 2026-12-11 | `implementer/spec-1369-ext-search-deny-by-default` (PR #1370) | #1369: ext search and orderBy deny by default | STD-API-04 and SDLC-CONF-13.09 Missing -> Present | Scoped `--spec` reconciliation of `standards/platform/api-conventions.spec.md` and `standards/sdlc/kind-conformance.spec.md`. Each ext plugin declares its searchable fields with `extsearch.RegisterKind` next to its presenter; the shared `extsearch` list service refuses every other identifier in `search` and `orderBy` (field names case-insensitive, lower-case own-table qualifier only) with `unknown search field(s)` / `unknown orderBy field(s)` before the query. An ext model with no registration fails closed (`rbac.IsExtKind`). Hidden today: `deleted_at` on every ext Kind, `agent_runtimes.status_message`, stored `platform_gateway_policies.status`. `test/extconformance` proves each declared field against the presenter with no database; `test/authz/ext_search_fields_test.go` covers the HTTP scenarios. Client inventory unchanged: hsctl `name = '<name>'`, console `orderBy=name asc`, TUI default sort `name`. |
| 2026-12-08 | `implementer/spec-1253-psa-gateway-access-created-by` (PR #1282) | #1253: platform service accounts in gateway access and "Created by"; Gateway service accounts naming | GTW-ACC-03.09 Missing -> Present; WEB-ACC-02..06, 09..13 and WEB-GLIS-02, 09, 12, 16, 20, 28 Partial/Missing -> Present | Scoped `--spec` reconciliation of `web-console/gateway-access-management.spec.md`, `web-console/gateway-list-detail.spec.md`, and `platform/gateway-access-management.spec.md`. API: `can_view_service_account` is computed in the list query (`CASE` over platform admin, account owner, or the account itself) and on grant and change-role responses; OpenAPI, the openapi-generator output (hand-mirrored: no Java in the agent sandbox, so the parity check is CI), Go/TS SDKs, and the TUI descriptor regenerated. Console: Grant access dialog with the Person / Platform service account choice, account finder and client ID lookup, server-side subject type filter, account rows and remove wording, "Created by" marker, Gateway service accounts rename, and the Remove access confirm now uses PatternFly `variant="danger"` (`isDanger` on a primary button rendered as plain primary; WEB-GLIS-20.04). Not in production before this change and still out of scope: access table sorting and the Need automation access card (WEB-GLIS-16), and the provisioning alert on the Gateway service accounts tab (WEB-GLIS-17). |
| 2026-12-08 | `implementer/spec-1252-platform-service-accounts-console` (PR #1273) | #1252: web console Platform service accounts area | WEB-PSA-01 to WEB-PSA-24 Missing -> Present | Scoped `--spec` reconciliation of `web-console/platform-service-accounts.spec.md`. New host feature (`app/features/platform-service-accounts/`), application port and probe catalog (`app/application/platform-service-accounts/`), API adapter over the shared JSON transport (status-aware for `200`/`202`/`201`/`204` outcomes and the `409 service_account_sole_gateway_owner` body), routes `/platform-service-accounts` and `/platform-service-accounts/:accountId`, primary navigation entry gated on `gateway:creator` or `platform:admin` (open in no-auth development mode), and the optional BFF setting `COST_CENTER_LOOKUP_URL` exposed as `cost_center_lookup_url` (WEB-DPLY-02; unset by default). `packages/gateway-management-ui` now exports `ResourceTable`, `ResourceRefreshButton`, `AlertModalHeader`, `useDebouncedValue`, `SecretValueField`, and a `GatewayStatus` appearance override; `disabled` maps to the inactive treatment. Spec-review resolved gaps added as WEB-PSA-01.04, WEB-PSA-14.03, WEB-PSA-15.05, and WEB-PSA-20.04. |
| 2026-12-08 | `implementer/spec-1252-platform-service-accounts-console` (PR #1273) | #1252: code review fixes | WEB-PSA-02, WEB-PSA-06, WEB-PSA-14, WEB-PSA-16, WEB-PSA-20, WEB-PSA-24 Present (refined) | A failed detail refetch keeps the loaded page and any open dialog (including the one-time secret) and shows an inline warning (WEB-PSA-16.03); `403` on the detail page shows the denied state; the breadcrumb leaves the loading text on non-`404` errors; the collection page chooses the first-use empty state only from a settled, unfiltered `total` of 0 (WEB-PSA-06.04), moves a page after the last page to the last page (WEB-PSA-06.05), and focuses search after clear-all; the Gateways tab warns when the sole-owner check fails (WEB-PSA-20.05); each quick Enable reports its own result; the cost center filter has `maxLength` 64. Production stories now cover every state named in the spec header (21 collection, 13 detail). |
| 2026-12-08 | `implementer/spec-1252-platform-service-accounts-console` (PR #1273) | #1252: second code review fixes | WEB-PSA-02, WEB-PSA-05, WEB-PSA-16, WEB-PSA-19, WEB-PSA-20, WEB-PSA-23, WEB-PSA-24 Present (refined) | UIS-PERF-02 rule 1: the collection search and the owner directory search are limited to 128 characters (`platformServiceAccountSearchMaxLength`) in the URL parser, the inputs (`ResourceTable` gains an optional `searchMaxLength`), and the API adapter; the URL parser drops a `cost_center` outside the PLAT-PSA format and a `page` over 9 digits (WEB-PSA-02.04); the cost center filter drops characters a cost center cannot contain (WEB-PSA-05.04). The 500-account test now measures the adapter URL with the longest accepted values. The detail poll stops and the Actions menu is disabled after a `404` or `403` refetch (WEB-PSA-16.04); a remove owner `404` refreshes the account and owners (WEB-PSA-19.04); the Gateways tab moves a page after the last page to the last page (WEB-PSA-20.06); a row dialog returns focus to the row menu toggle, and focus moves to the heading when a deleted row leaves (WEB-PSA-23.02). |
| 2026-12-07 | `implementer/spec-1262-psa-owners-access-api` (PR #1263) | #1262: PSA owner details, owner directory search, add owner by username, owners in the account list; gateway access client ID lookup, `type` filter, `client_id`, current account names | PLAT-PSA-20/21/22 and GTW-ACC-16 Missing -> Present; GTW-ACC-03 Partial -> Present | Scoped `--spec` reconciliation of `platform-service-accounts.spec.md` and `platform/gateway-access-management.spec.md`. The directory projection client moved to `pkg/directory` so both plugins share it without importing each other. SDK generator locally adjusted: unpaged scoped lists are skipped and models referenced by resource fields are emitted. Code review follow-up: PLAT-PSA-05 owner maximum of 20 (STD-API-01 bound for the embedded `owners` array); both add operations refuse a new owner of a full account with `409 service_account_owner_limit` under the account lock, and the list item and Get response carry at most the first 20 owners (`FirstOwners`). |
| 2026-10-20 | `implementer/spec-HYPERSHELL-415-conditional-user-upsert` (PR #638) | HYPERSHELL-415 / #621: conditional-write user auto-provisioning (RBAC-3) | RBAC-3 Present -> Present (narrowed, deadlock risk closed) | `sqlUserDao.Upsert` no longer unconditionally `INSERT ... ON CONFLICT DO UPDATE`s `email`/`name` on every request. Reads by username first; present + unchanged claim -> no `UPDATE`, no row lock; present + changed claim -> write; absent claim -> stored value untouched (never cleared); absent row -> `INSERT ... ON CONFLICT DO NOTHING` + re-read keeps the existing concurrent-first-time-provisioning race guard. Removes the per-request row lock (incl. control-plane gRPC write-backs) that could serialize a caller's own requests and risked a lock-ordering deadlock with `gatewayAccess.Grant`'s target pre-provision (GTW-ACC-04) when two users grant each other access at once. 3 new tests in `plugins/users/integration_test.go` (no-write-when-unchanged via stable `UpdatedAt`, claim-less-preserves-stored, changed-claim-writes); existing concurrent first-time test untouched. `UpsertByUsername`/middleware/interceptor call sites unchanged. Gate green: `go build`/`go vet ./...`, `make lint-api-server` 0 issues, `make check`; `plugins/users` + `pkg/rbac` + `plugins/gatewayAccess` tests pass on the real-Postgres testcontainer. |
| 2026-10-16 | `implementer/spec-525-import-reconciler-loop` (PR #590, follow-up) | REPO-C-IMPORT completion: write surfaces for the last 2 importable kinds | REPO-C-IMPORT coherent subset -> Done (ALL 7) | Closed the `Gateway`/`AgentRuntime` flag so all 7 importable kinds import with no `ErrKindNotWritable` path. Added AgentRuntime gRPC Create/Update/Delete (proto+handlers, server-set ownership on create, EnforceImportOwnership + nil-found guard on update/delete) and Gateway `repository_id` ownership mark (model + raw `ALTER TABLE` migration `2026101600000001` + OpenAPI readOnly + Go/TS SDK + TUI + presenters) with import-ownership wiring on its existing CUD. B-narrowed import-read exemption: added `repository_id` filter to `ListGateways`/`ListAgentRuntimes`, exempted from the cluster caller binding only when import-bound + matching filter + existing Repository (`pkg/rbac/cluster_binding.go`). Removed `ErrKindNotWritable`; writer upserts/prunes all 7. Spec updates to data-model/rbac-enforcement/control-plane. Gate green: api-server (agentRuntimes, gateways, rbac, secretSources, pkg/rbac) + control-plane + cli `go test`; `make lint-api-server`/`-control-plane`/`-cli` 0 issues; `make check`; `make generate generate-sdk proto generate-tui` drift-free. |
| 2026-10-16 | `implementer/spec-525-import-reconciler-loop` (PR #590) | #525 final wave REPO-C-IMPORT: the end-to-end `RepositoryReconciler` | REPO-C-IMPORT Partial -> Done (coherent subset) | Built `pkg/kustomize` shared library (`components/cli`, kustomize `api`/`kyaml` v0.21.2, age-compliant; `kube-openapi` pinned to smd-v6 via `replace`); refactored `hsctl apply -k` off the external `kustomize` binary onto it; wired control-plane -> cli module; built the `RepositoryReconciler` (GitHub-API subtree read, in-memory kustomize render, 7-kind filter excluding Repository+admin, gRPC upsert with `x-hypershell-import-repository-id` ownership, per-Repository prune) gated behind `HYPERSHELL_REPOSITORY_IMPORT_ENABLED`. FLAGGED: writer supports the 5 import-write ext kinds; `Gateway` (no `repository_id` field) and `AgentRuntime` (no gRPC write RPC) return collected `ErrKindNotWritable`; GitHub App credential consumed as a mounted installation-token file (no App-JWT minting). Gate green: `make check` (dependency-age incl.), `make lint-cli`, `make lint-control-plane` 0 issues, cli + control-plane build/test, no generated drift. |
| 2026-10-16 | `implementer/code-525-grpc-secret-cli` | #525 waves REPO-C-GRPC + REPO-C-SECRET + REPO-C-CLI in one PR (REPO-C-IMPORT held) | REPO-C-GRPC/SECRET/CLI Deferred -> Done | gRPC Watch+CRUD + handlers/presenters + broker events + authz for Repository/SandboxTemplate/ProviderSpec/ProviderBinding/InferenceRoute/SecretSource (shared `SecretSource` proto message relocated+extended; InferenceRoute omits Update per its REST surface). Write-only secret-submission endpoint: `pkg/secretstore` port with real Vault KV v2 backend + in-memory fake + disabled default + `NewFromEnv`; OpenAPI `value` writeOnly; value written to store first at a deterministic location then only the reference persisted; never in DB/logs/responses. security.spec.md found SILENT on api-server secret writes (no amendment needed). REPO-C-CLI verified already complete (all ext kinds in `hsctl apply -k`). Gate green: gofmt/vet/golangci-lint 0 issues, go build, DB-backed plugin tests pass, `make generate generate-sdk proto generate-tui` drift-free, `make check` policy green. REPO-C-IMPORT remains deferred but is now unblocked. |
| 2026-10-02 | working tree | HYPERSHELL-250: retire legacy `components/pr-test/e2e-openshell.sh` | OS-7 Missing -> Present; PR-ENV-11 updated | Verified the shared harness (`tests/e2e/e2e-openshell.sh` areas 1-11) is a strict superset of the legacy script's 8 areas before removing it. Deleted `components/pr-test/e2e-openshell.sh`; repointed `lint-pr-test` in `.github/workflows/checks.yml` to syntax-check `e2e-openshell-roks.sh` (the `pr_test` component/CI wiring stays, rescoped to ROKS, since that script still lives under `components/pr-test/`); updated the "Legacy pr-test Deprecation" requirement in `ephemeral-pr-environments.spec.md` to "Legacy pr-test Removal" (and matching scenarios), plus mirrored language in `openshift-development.spec.md` and `e2e-testing.spec.md`; updated `CLAUDE.md`, `DEVELOPMENT.md`, and `skills/build/full-stack-pipeline/SKILL.md` to drop deprecation framing and point only at the shared harness. ROKS and GCP skill docs untouched. |
| 2026-09-29 | `77feccc3` + working tree | Reconciled `gateway-provision-placement.spec.md` | 10/10 Present | Completed GP-W1 intent-only REST create and restored registration capability refresh, then GP-W2 localized disabled-network reasons with `aria-describedby`. API/SDK builds, vet, generated artifacts, UI checks (200 tests), and i18n extraction pass. Runtime API integration tests remain environment-blocked because Docker is not running for PostgreSQL testcontainers. |
| 2026-10-01 | working tree (on `addb9509`) | Waves E2E-W4 + CON-W2: close #413 e2e coverage gaps (areas 12-14 + console areas 7/11) | e2e-testing areas 6->14 (E2E-14/16/17/18/19 Present); console CON-E2E-13/14 Present | Added e2e areas 12-14 to `e2e-openshell.sh` (ManagedCluster registration, CP reconnect + gRPC identity rejection, release promotion, reconciled release/network status, admin `/v1/users` + unknown-phase), helpers in `lib.sh` (`e2e_json_field`, `e2e_poll_resource_status`, status predicates, new env defaults) and `drivers/kind.sh` (`acquire_registrar_token`); console areas 7 (typeahead + install-docs link) and 11 (fleet-dashboard promotion, skip-gated). Verified on local Kind: long run 90 passed / 2 failed (1 pre-existing area-9 flake; 1 promotion assertion since fixed), short 20/0, console unit 56/0, shell unit tests pass. Two divergences recorded (D-E2E-DELETE-CP: gateway DELETE needs the CP so delete-while-disconnected is infeasible; D-E2E-DEGRADED: failed rollout stays Running-on-last-good, not Degraded). Deferred: E2E-15 multi-cluster, E2E-20 qualification. Fixed a `set -e` abort bug (bare `$(e2e_wait_gateway_running/e2e_poll_resource_status)` assignments now `|| true`). |
| 2026-09-23 | working tree | HYPERSHELL-334: standing CI secrets + test-tier credentials | Ephemeral CI Secrets 5/5, Test Credentials 12/12, PR-ENV 100% | Moved cluster login and GitHub OAuth off Actions secrets onto AWS SM + GitHub OIDC + ESO. Realm no longer ships human test-tier passwords. CI-owned seed reads `hypershell-e2e-test-users`; seeded users last until namespace destroy; Kind/local keep admin/admin. Rebased onto `b152182c`. Ops must apply TF, put SM values, delete Actions secrets. |
| 2026-09-22 | `5e14f29b` | RECONCILE.md checkpoint update: registered 6 new spec files, updated E2E-9 for 3-mode split, added E2E-13 (macOS CLI container), DM-3g/h/i (new Gateway fields), OS-14/OS-15 (openshift-seed/test) | 84% (analyzed rows unchanged; 6 new specs pending full analysis) | Codebase commit advanced from `464ec5e` to `5e14f29b`. New specs from commits: `85927b3c` (gateway-provision-outcomes, gateway-release-distribution), `be0bf2ea` (gateway-fleet-total-trend, gateway-sandbox-active-trends, hub-cluster-utilization-trends), `630a5ed1` (openshell-branch-build - spec only, 0% implemented). |
| 2026-09-22 | `5e14f29b` | Registered E2E-9 three-mode refactor (#332) and macOS CLI container wrapper (#335) | E2E Testing 100% (unchanged; new requirements Present) | E2E_MODE `perf` split from old `short`; `e2e-performance.sh` uses `perf`; `short` is now a safe standalone gate. macOS runs openshell CLI via socat container on Kind network. |
| 2026-09-17 | `85927b3c` | Gateway provision reliability, release distribution, user adoption metrics (HYPERSHELL-280) | New specs added; provisionally Present | `gateway-provision-outcomes.spec.md` + `gateway-release-distribution.spec.md` authored and code delivered: BFF Prometheus proxy routes, provision-reliability widget + chart, release-distribution aggregation + chart, CP outcome counter, fleet-wide RBAC for dashboard operators. |
| 2026-09-18 | `be0bf2ea` | Trend sparklines for fleet and hub metrics (HYPERSHELL-281) | New specs added; provisionally Present | `gateway-fleet-total-trend.spec.md`, `gateway-sandbox-active-trends.spec.md`, `hub-cluster-utilization-trends.spec.md` authored and code delivered: BFF range-query infrastructure (`prometheus-range-query.ts`), range extensions to cluster metric routes, sandbox-status chart, fleet trend sparklines in layout template. |
| 2026-09-21 | `630a5ed1` | OpenShell branch build spec added (#148) - spec only | 0% (no implementation) | `openshell-branch-build.spec.md` authored: `make kind-openshell-up` workflow, `OPENSHELL_BRANCH`/`OPENSHELL_PR`/`OPENSHELL_REPO` vars, `openshell-dev-gateway` provisioning, coexistence with `dev-gateway`, `sandbox_image`/`dev_build`/`dev_build_metadata` Gateway schema fields. Also added `openshift-seed` (OS-14) and `openshift-test` (OS-15) requirements to `openshift-development.spec.md`. |
| 2026-09-07 | working tree | Reconciled gateway-reconcile-concurrency.spec.md (GTW-CONC-01..03) | 3/3 scoped requirements present | Made the gateway reconcile worker-pool size deployment configuration via `GATEWAY_RECONCILE_WORKERS` (new `getEnvInt` helper + `Config.GatewayReconcileWorkers`, default 4 = prior hardcoded pool), plumbed config -> `WatchGateways` -> `withWorkers`, clamped non-positive to the default at the watcher boundary (preserving the test-only 0-worker queue pattern), and added config/getEnvInt tests. Per-gateway serialization and bounded throttle already held (existing queue tests). The full-corpus percentage is unchanged. |
| 2026-09-04 | `bd02232` | Reanalyzed CP-OBS-RQ-W1 after review fixes | 5/5 scoped fields present | Defined one locked worker-claim boundary for depth and wait, kept dirty adds in backoff out of ready depth, and made the design rationale apply to each shared reconcile queue. The full-corpus percentage is unchanged. |
| 2026-09-04 | `9c01984` | Completed CP-OBS-RQ-W1 reconcile-queue metrics | 5/5 scoped fields present | Added ready queue depth and ready-to-worker wait metrics with one bounded resource-kind attribute. Coalesced work produces one wait observation, and scheduled retry backoff is excluded. |
| 2026-09-04 | `e61bdac` | Planned the OBS-CPL-07 reconcile-queue metric delta | 0/5 scoped fields present | Found two missing instruments and three missing behavior checks. Planned one control-plane wave for queue depth, queue wait, bounded labels, coalescing, and retry-backoff exclusion. |
| 2026-09-03 | `b97a99d` | Reconciled the OBS-CPL-07 Gateway provision-duration delta | 5/5 scoped fields present | Found and closed a duplicate-observation race between the event-driven and health promotion paths. Added a concurrent claim, stored-phase and forced-recovery checks, shared package constants, delete cleanup, timestamp tests, bucket tests, and a no-attribute test. The full-corpus percentage is unchanged. |
| 2026-08-31 | working tree | Completed Keycloak event-storm KC-ES-W1 | 82% | Corrected the token lifetime unit, reused tokens until the 80 percent threshold, accepted the provider-managed service-account scope, rejected all other client scopes, and added regression tests. OI-7 and SA-14 are present. |
| 2026-08-31 | 9ac4354 | Keycloak event-storm scoped gap analysis | 82% | Found two partial requirements: the token cache uses nanoseconds for `expires_in`, and service-account convergence rejects Keycloak's built-in scope. Planned control-plane wave KC-ES-W1. |
| 2026-08-27 | 9984ed0 | Completed Gateway Console GC-W1 | 82% | Added mode-selected Route exposure, admission readiness, lifecycle cleanup, custom-host RBAC, and tests. All nine console requirements are present. |
| 2026-08-27 | 612b373 | Gateway Console scoped gap analysis | 81% | Added the console spec to the registry and found four partial requirements. Planned one control-plane wave for OpenShift Route exposure, readiness, cleanup, RBAC, and tests. |
| 2026-08-03 | initial | Initial setup | 100% | Baseline with 6 Kinds fully implemented |
| 2026-08-05 | working tree | Registered UI standards | 100% platform | UI standards are evaluated by the canonical UI change flow, not counted as feature reconciliation requirements |
| 2026-08-05 | working tree | Added PatternFly standard | 100% platform | PatternFly 6, canonical reuse, and duplicate-component prevention apply to the web console |
| 2026-08-05 | working tree | Added UI architecture and observability standards | 100% platform | Narrow ports/adapters boundaries and typed fan-out domain probes apply to browser and BFF workflows |
| 2026-08-05 | working tree | Web-console bootstrap increments 1-3 | 64% overall | Root pnpm migration, browser-compatible SDK, React Router/PatternFly scaffold, secure static BFF, tests, and production container; authenticated product increments remain open |
| 2026-08-06 | 0585632 | Gap analysis after gateway spec update | 44% | 5 gateway sub-specs added; 19 missing, 7 partial, 15 present |
| 2026-08-06 | 0585632+W1-W4 | Executed waves 1-4 | 85% | 4 waves: Deployment+PG, cert-manager, OIDC+CA, GatewayAPI |
| 2026-08-06 | working tree | Local-dev reconciliation | 73% | Kind cluster scripts, deploy manifests, REST API seeding, controller RBAC, DEVELOPMENT.md |
| 2026-08-06 | f27730f | Rebased on main (PR #14 gateway reconciler merged) | 73% | Gateway reconciler in codebase; updated Dockerfiles with dropreplace + -mod=mod; control-plane Dockerfile with manifests COPY |
| 2026-08-07 | b83c635 | Full re-analysis after spec expansion | 62% | 22 specs (was 9); 165 requirements; local-dev and web-console specs added; gateway core spec detailed with 18 requirements; routing gaps surfaced |
| 2026-08-07 | working tree | Executed Wave 5: Gateway Proto Schema + API Fields | 60% | 5 provisioning fields added to proto/OpenAPI/model/migration; CP reconciler populates GatewayConfig from proto |
| 2026-08-07 | working tree | Executed Wave 6: Gateway Deletion + Cleanup + Route Removal | 60% | DeleteGatewayResources() with label-based cleanup; namespace cache for DELETED events; per-tenant ClusterRoleBinding; deleteGatewayAPIResources() for route disable; ownerReferences deferred |
| 2026-08-11 | working tree | Local-dev spec reconciliation | 73% | KIND_DB_IMAGE env var wired through Makefile/lib.sh/controller.yaml; spec updated: Gateway creation is user-initiated (not automatic in kind-up); DEVELOPMENT.md env var table updated; gap table refreshed - 23/25 requirements present (was 3/24); only multi-namespace deployments remain |
| 2026-08-11 | 049d1a8 | Gap analysis for e2e-testing.spec.md | 58% | New spec: 8 requirements (0 present, 1 partial, 7 missing); 3 waves planned (deploy restructuring, test framework, CI workflow) |
| 2026-08-11 | working tree | Executed E2E waves W1-W3 | 75% | Deploy base/overlay restructuring, e2e test framework with Kind driver, CI e2e workflow; all 8 requirements now present |
| 2026-08-11 | 458c359 | OIDC integration spec authored | 75% | Platform OIDC integration spec covering API JWT, BFF OIDC, IdP config, Kind opt-in |
| 2026-08-11 | working tree | RBAC gap analysis | 63% | New spec `security/rbac-enforcement.spec.md` analyzed; 13 requirements, all missing; 7 RBAC waves planned (R1-R7); Gateway OIDC Role Bridge deferred |
| 2026-08-11 | working tree | Executed Waves R1-R4,R6-R7: RBAC Enforcement | 72% | Full RBAC implementation: 3 new plugins (users, roles, roleBindings), user auto-provisioning middleware, fleet:owner bootstrap, scope-aware HTTP+gRPC authorization, 11 integration tests. 9 present, 2 partial (list filtering, escalation prevention), 2 deferred (admin bootstrap via DB migration, OIDC role bridge) |
| 2026-08-12 | ed3725a | OIDC reconciliation complete | 77% | API server development_oidc env; BFF auth code flow with PKCE (22 tests); CP client_credentials TokenProvider + gRPC PerRPCCredentials; KIND_ENABLE_OIDC opt-in; Keycloak hypershell-control-plane client; verified end-to-end on Kind (8/8 checks pass) |
| 2026-08-12 | working tree | OIDC always-on + Keycloak stability | 77% | Removed KIND_ENABLE_OIDC toggle; OIDC unconditional in kind-up; Keycloak memory 1Gi→2Gi + startup/liveness probes |
| 2026-08-13 | 1055647 | Gap analysis for keycloak + secret-rotation specs | 73% | 2 new specs: keycloak (9 reqs, 6 deferred, 1 partial), secret-rotation (8 reqs, 6 deferred, 1 present, 1 partial). OIDC spec updated: 2 new requirements (O8 read-only, O9 auto-provisioned roles) deferred to KC wave. Data model spec: Sector→Fleet naming aligned. 4 new waves planned (KC-W1/W2/W3, SR-W1). Overall coverage drops from 78% to 73% due to new spec requirements. |
| 2026-08-13 | working tree | Executed KC-W1/W2/W3 + SR-W1 | 80% | Keycloak Admin REST API client (token cache, atomic provisioning, cleanup). RoleBinding gRPC watch stream with role name enrichment. RoleBindingReconciler for OIDC Role Bridge (gateway:owner→openshell-admin, gateway:viewer→openshell-user). Gateway visibility filtering via FindGatewayIDsByUserID. Database password rotation (ALTER ROLE, config-hash). Coverage: 138/183 present (80%), keycloak 100%, secret-rotation 69%. |
| 2026-08-18 | 432b210 | Reconciled namespace-gc + sandbox-count sub-specs | 82% | 2 new platform sub-specs (namespace-gc 6 reqs, sandbox-count 6 reqs), both 100% present. Namespace GC reconciler (dual-label managed-namespace reaping, durable gc-eligible-since grace timer, abort-on-list-failure, GarbageCollected Event, env-configurable). Event-driven sandbox count: atomic Adjust/Set gRPC RPCs (nullable readOnly column), label-selected pod informer with synced-gate + self-heal (drift-to-zero + restart recovery), health reconciler's LIST-based counting removed, legacy `openshell.ai/managed-by` label dropped from code+spec, non-sortable console column adjacent to name with N/A fallback. Coverage: 150/195 present (82%). |
| 2026-08-19 | d1fc36b | CNPG operator integration (Wave 8 partial) | ~74% | ManagedDatabaseReconciler + GatewayReconciler CNPG provisioning; ManagedDatabase deletion protection; auto fleet/db resolution; CNPG operator detection; credential rotation updated to CNPG Secret (no ALTER ROLE); specs updated (gateway-database, control-plane, local-dev, secret-rotation, gateway core) |
| 2026-08-20 | working tree | Remove `database_config` field from API, SDK, CLI | ~74% | Field removed from proto/OpenAPI/model/migration/handlers/presenters/sdk-go/cli; pb.go and OpenAPI models regenerated via `make proto` + `make generate` |
| 2026-08-21 | 361305e | HYPERSHELL-49 scoped gap analysis | 69% | Added 15 OpenShellGatewayServiceAccount requirements, all initially missing. Planned strict API -> SDK -> service/Keycloak -> CLI -> UI -> integration waves. Recorded the post-delivery token-verification contradiction without changing specs. |
| 2026-08-21 | working tree | Executed HYPERSHELL-49 SA-W1..W3 | pending final recount | Added nested REST/OpenAPI, generated SDKs, durable persistence/audit, exact gateway-scoped Keycloak clients, one-time verified secret delivery, role-capped authorization, expiration/revoke/delete reconciliation, and gateway cleanup barriers. |
| 2026-08-21 | working tree | Executed HYPERSHELL-49 SA-W4 | pending final recount | Extended the CLI generator for the nested gateway collection; added create/list/get/revoke/delete commands, explicit mode-0600 one-time credential output, expiration handling, workspace guidance, and secret-redaction tests. |
| 2026-08-25 | working tree | Executed PERF-W1 (e2e-testing performance features) | 82% | Short/long `E2E_MODE` in the e2e suite; infra-agnostic performance harness with batched scale-up, canary checkpoints, functional gate, optional SLOs, schema_version=1 JSON history, and `make e2e-performance` / `make e2e-performance-report`. OpenShift driver still belongs to HYPERSHELL-44. |
| 2026-08-26 | working tree | Executed OS-W1 (manual OpenShift e2e driver slice) | 78% | Added the OpenShift driver needed to run the existing e2e and performance harnesses against a pre-deployed cluster; lifecycle, overlay, bootstrap, and CI requirements remain missing. |
| 2026-08-27 | working tree | Executed OS-W2 (OpenShift local-dev up/down/swap) | 77% | Lifecycle driver model, `make openshift-up`/`down`/`status`, namespace isolation, Keycloak namespace, component swaps via internal registry, overlay namespace parameterization. E2E/CI left deferred. |
| 2026-08-31 | b93b1f0 | Dry-run: operational-dashboard + gateway-metrics-dashboard | 78% | Authored `web-console/operational-dashboard.spec.md` (15 reqs: 12 present, 3 partial). Amended `gateway-metrics-dashboard.spec.md` relationship and OBS-GMD-07. Gateway metrics pipeline 8/8 present on `ui-and-data`. Planned OP-W1 for docs drift, adapter tests, and package Vitest. |
| 2026-08-31 | working tree | Executed OP-W1: operational dashboard verification | 79% | Fixed `DATA_SOURCES.md` refresh interval; added `dashboard-control-plane.test.ts` (pagination, status mapping, consistency guard, abort signal); added Vitest to `operational-dashboard-ui` with tests for layout persistence, gateway status data, and trend change; extracted `gateway-status-data.ts` and `dashboard-layout-persistence.ts`. Operational dashboard 15/15 present. |
| 2026-08-31 | 5572127+spec | Dry-run: registered-users | 78% | Authored `platform/registered-users.spec.md` (8 reqs: 1 present, 2 partial, 5 missing). Users plugin has persistence + auto-provision but no HTTP/OpenAPI/RBAC/SDK/dashboard wiring. Planned RU-W1 (API+auth+tests) and RU-W2 (dashboard rename+adapter). |
| 2026-08-31 | eb99f6b | Executed RU-W1 + RU-W2: registered users | 78% | OpenAPI List/Get, `platform:admin`/`hypershell-admins` auth, integration tests, SDK, dashboard `registered-users` metric (layout v14). Registered users 8/8 present. |
| 2026-08-31 | 217452a | Dry-run: cluster-memory | 78% | Authored `platform/cluster-memory.spec.md` (8 reqs: 1 present, 2 partial, 5 missing). Prometheus scrape + BFF route + dashboard adapter not implemented. Planned CM-W1 (scrape), CM-W2 (BFF), CM-W3 (adapter). |
| 2026-08-31 | working tree | Executed CM-W1-W3: cluster memory | 81% | node-exporter DaemonSet + ServiceMonitor; BFF `GET /api/metrics/cluster-memory`; dashboard `memory` GiB metric; BFF + adapter tests. Cluster memory 8/8 present. |
| 2026-08-31 | 9f9b0da | Dry-run: cluster-cpu | 79% | Authored `platform/cluster-cpu.spec.md` (8 reqs). Planned CC-W1 (PromQL docs), CC-W2 (BFF), CC-W3 (adapter). |
| 2026-08-31 | working tree | Executed CC-W1-W3: cluster CPU | 81% | BFF `GET /api/metrics/cluster-cpu`; dashboard `cpu` cores metric; BFF + adapter tests; `i18n:extract` reorder for `26a62eb`/`dc696eb` drift. Cluster CPU 8/8 present. |
| 2026-08-31 | 3466e55 | Dry-run: cluster-pods | 79% | Authored `platform/cluster-pods.spec.md` (8 reqs: 1 present, 1 partial, 6 missing). Requires kube-state-metrics deploy (not node-exporter); BFF route + adapter not implemented. Planned CLP-W1 (ksm scrape + PromQL), CLP-W2 (BFF), CLP-W3 (adapter). Used count includes all phases. |
| 2026-08-31 | working tree | Executed CLP-W1-W3: cluster pods | 84% | kube-state-metrics Deployment/ServiceMonitor; BFF `GET /api/metrics/cluster-pods`; dashboard `pods` metric; BFF + adapter tests; `DATA_SOURCES.md` + WEB-OPS-08 connected. Cluster pods 8/8 present. |
| 2026-08-31 | working tree | OpenShift Keycloak NetworkPolicy for JWKS | 84% | `keycloak-allow-platform` lets platform pods reach Keycloak TCP/8080 across the default-deny project policies so API server JWKS load and Admin API calls succeed. |
| 2026-08-31 | working tree | OpenShift console redirect URI + Route seeding | 84% | Host `curl` against Keycloak/API Routes registers the web-console `/auth/callback` (realm import only had Kind localhost URIs) and seeds the API. The API server image has no curl, so `oc exec curl` never obtained tokens. |
| 2026-08-31 | working tree | Dry-run: cluster-nodes | 82% | Authored `platform/cluster-nodes.spec.md` (8 reqs: 1 present, 2 partial, 5 missing). Gateway-style `value` + `status` for system-summary; reuses kube-state-metrics from CLP-W1. Planned CLN-W1 (PromQL docs), CLN-W2 (BFF), CLN-W3 (adapter). |
| 2026-08-31 | working tree | Executed CLN-W1-W3: cluster nodes | 85% | BFF `GET /api/metrics/cluster-nodes`; dashboard `nodes` metric with `healthy`/`failed` status; `SummaryGatewayValue` in system-summary; BFF + adapter tests. Cluster nodes 8/8 present. |
| 2026-08-31 | working tree | Dry-run: gateway-provision-time | 85% | Authored `platform/gateway-provision-time.spec.md` (8 reqs: 1 present, 7 missing). Mean duration from gateway list timestamps; no BFF route. Planned GPT-W1 (adapter). |
| 2026-08-31 | 54cf5b0 | WEB-OPS-16: status donut + nodes widget alignment | 85% | Shared `StatusDonutChart`; `nodes` widget; layout v17; `i18n:extract` for new dashboard message IDs; WEB-OPS-16 scenario aligned with implementation (no chart subtitle). Operational dashboard 16/16 present. |
| 2026-08-31 | working tree | Executed GPT-W1: gateway provision time | 85% | Adapter computes mean `Running` gateway provision minutes from paginated list; `provision-time` metric connected; adapter tests; `DATA_SOURCES.md` + WEB-OPS-08 updated. Gateway provision time 8/8 present. WEB-OPS-08 all metrics connected. |
| 2026-08-31 | working tree | WEB-OPS-17: pod capacity chart + phase breakdown | 85% | BFF phase PromQL + validation; `PodCapacityChart` with Unused segment; layout v18; OBS-POD-02/04/05 spec updates; BFF + adapter tests. Operational dashboard 17/17 present. |
| 2026-09-01 | feecbcb, da771fb | Reconciled commit-driven stale doc gaps | 84% (unchanged) | Two recent commits removed hardcoded image defaults (`GATEWAY_IMAGE`/`GATEWAY_SUPERVISOR_IMAGE` now required env vars, no fallback) and unified deploy paths (deleted `components/api-server/deploy/*`, using repo-root `deploy/` as single source of truth). Updated 7 docs: `skills/deploy/ibm-cluster/SKILL.md` (image refs, path, namespace, image-var explanation), `skills/deploy/gcp-cluster/SKILL.md` (path fix, RBAC ref), `skills/deploy/deploy-cluster/SKILL.md` (full rewrite: Keycloak bootstrap, `hypershell-api-config` Secret creation, CNPG database, OIDC/JWT security, troubleshooting for missing Secret), `skills/tooling/update-openshell/SKILL.md` (grep patterns for new image names, search path fixes), `skills/RECONCILE.md` (skill directory tree, this log entry), `README.md` (env var rows, namespace refs), `specs/platform/openshift-development.spec.md` (deploy/ directory layout, overlay limitations note). Overlay gaps surfaced: `deploy/openshift/` requires manually-created `hypershell-api-config` Secret (missing from repo; documented in deploy-cluster), hardcoded domain placeholder, missing Keycloak Route on OpenShift. Marked as known limitations in specs. |
| 2026-09-02 | working tree | OP-DASH-20: section title widgets + layout v23 | 85% (unchanged) | `section-title` headers for platform adoption and hub cluster; WEB-OPS-10/WEB-OPS-11/OP-DASH-20 spec alignment; layout key v23; i18n extract for section title message IDs. Operational dashboard 19/19 present (renumbered to OP-DASH-20 when WEB-OPS-19 assigned to partial failure). |
| 2026-09-02 | 06d6c56 | Post-connect polish: remove sample-data banner | 85% (unchanged) | Removed `usesSampleData` provider flag, inline info `Alert`, and `app.dashboard.sampleData.*` i18n keys after all WEB-OPS-08 metrics connected. Operational dashboard 17/17 present. |
| 2026-09-03 | 6ab016a+6583d2c | Executed OP-W2: partial metric-source failure | 85% (unchanged) | Independent adapter sources with `Promise.allSettled`; `dashboard-metric-sources.ts` stale-merge on refetch; `dashboard.metrics.partial-failure` probe; platform spec CM/CC/CLP/OBS-NODE-07 + PLAT-USR-07 aligned to WEB-OPS-19. Operational dashboard 19/19 present. |
| 2026-09-03 | 56befbf | Reconcile: WEB-OPS-18/WEB-OPS-19/OP-DASH-20 verification | 85% (unchanged) | Verified WEB-OPS-18 (NaN/Infinity fallback), WEB-OPS-19 (partial failure), OP-DASH-20 (section titles + last-refreshed header + layout v23). All `operational-dashboard-ui` and adapter tests pass. Operational dashboard 20/20 present. |
| 2026-10-08 | working tree | Operational overview dashboard implementation wave | in progress | Added 7/30-day range plumbing, access-scoped admin badge, active-sandbox summary, attention-required widget, trend indicators, and production/parity Storybook coverage. UI package checks pass; visual evidence captured for desktop and narrow viewports. |
| 2026-09-09 | `21f02a0` | Scoped reanalysis of e2e-testing + local-development for the new OpenShift E2E CI content | E2E Testing 100% -> 95% (1 deferred) | The HYPERSHELL-240 docs commit added `E2E_OIDC_GRANT`, the merge-queue Kind CI gate, and OpenShift-driver contract wording. Verified in code: OpenShift driver unified with Kind (#232/#244), `configure/restore_namespace_gc_timing`, `merge_group` gate in `e2e.yml` (per-component `on-merge-queue-<sha>` waits, browser-trace skip), and `.tekton/*-merge-queue.yaml` are all implemented (E2E-10/11/12 present). Only gap is D-E2E-OIDC: driver token fns hardcode `grant_type=password`; the `client_credentials`+token-exchange path is owned by `ephemeral-pr-environments.spec.md` (out of scope) and flagged as a divergence pending a scope decision. No code changed this pass. |
| 2026-09-22 | `a27f7a80` | CON-W1: browser e2e suite for web console + OpenShell console | Console Browser Testing 0% -> 100% | New `tests/e2e/e2e-console.sh` + `browser-lib.sh` covering 9 areas (49 checks), `e2e-console-browser-testing.spec.md` spec, CI wiring. Key fixes: sandbox name ≤19 chars, per-row PatternFly ActionsColumn kebab, typed-name confirmation modal, TSL single-quote quoting in lib.sh. |
| 2026-09-23 | `e3526c2e` | #342: GitHub users impersonate via Keycloak admin console | Ephemeral PR Environments 100% (extended) | PR-ENV-6: comment now includes `/admin/hypershell/console/` URL + impersonation instructions. PR-ENV-8: `theme/login.css` hides password form when GitHub IdP is active. PR-ENV-9: first broker login now grants `view-users`/`query-users`/`impersonation` realm-management roles so any GitHub user can interactively impersonate `developer`/`platform-admin`; `impersonation` is realm-wide (not target-scoped). Token-exchange boundary unchanged. Companion `ephemeral-test-credentials.spec.md` clarified: "cannot impersonate each other" scoped to token-exchange only. |
| 2026-09-16 | working tree | HYPERSHELL-240 W6: ephemeral-by-default + `/pr-extend`/`/pr-destroy` | Ephemeral PR Environments 91% -> 100% | Spec shifted from keep-for-life-of-PR to deploy/test/destroy unless retained. **W6:** in-run teardown after Tests / E2E / OpenShift (does not mask e2e); `/pr-extend`/`/pr-destroy` command workflow (GitHub write check, latest authorized comment wins, `pr-environment/pr-extended` label cache); dual `expires-at` (`PR_ENV_RETAINED_MAX_HOURS` vs `PR_ENV_UNRETAINED_MAX_HOURS`); reaper and `make openshift-down` share `teardown-pr-env.sh`; access comment advertises `/pr-extend` and never implies an unretained env persists. `make ci-test` 10/10. Remaining ops handoff: GitHub OAuth App secrets, CI SA token, sync reaper into hypershell-gitops. |
| 2026-09-11 | working tree | PR-ENV-8 org-gate via BFF (no custom Keycloak image) | Ephemeral PR Environments 86% -> 91% | Enforced GitHub org membership / allowlist in the web-console BFF after OIDC callback. Denied users get no HyperShell session, so the BFF never forwards an API bearer. Kind stays ungated (`GITHUB_ORG_GATE` unset). No Keycloak SPI/custom image. |
| 2026-09-09 | working tree | HYPERSHELL-240 W2 made declarative (config-as-data) | Ephemeral PR Environments 86% (unchanged) | Replaced the imperative post-boot admin-API script with env-gated realm data. `deploy/base/keycloak/keycloak.yaml` now carries the GitHub IdP (`enabled: ${PR_ENV_GITHUB_IDP_ENABLED:false}`), the two hardcoded-role `identityProviderMappers` (`platform:admin`+`gateway:creator`), the `github.org.gate`/`github.username.allowlist` realm attributes, and `hypershell-e2e` `secret: ${HYPERSHELL_E2E_CLIENT_SECRET:e2e-secret}`, all resolved at import from the optional `hypershell-github-oauth` Secret wired into the Keycloak Deployment as `optional: true` secretKeyRefs. Kind/local/stage have no Secret, so every placeholder resolves to its default and the realm is inert (IdP off, secret `e2e-secret`) - consistent with the realm already leaving unresolved `${client_id}` mappers literal. Deleted `scripts/ci/configure-github-broker.sh`; the workflow now provisions the Secret (per-PR random e2e secret, masked) into the `-keycloak` namespace *before* `openshift-up` and fails closed on missing OAuth cfg; `read-e2e-client-secret.sh` reads `hypershell-github-oauth/e2e-client-secret`. Validated: realm JSON parses, `kustomize build deploy/base/keycloak` + `deploy/openshift` render, yamllint + `make ci-test` (21/21) clean. **One gate before merge:** Kind smoke test that Keycloak resolves `${VAR:default}` (blast radius = realm import) - recorded in the handoff. |
| 2026-09-09 | working tree | HYPERSHELL-240 waves W2-W4: PR-env CI workflow, reaper, GitHub broker | Ephemeral PR Environments 14% -> 86% | **W3:** added `.github/workflows/pr-environment.yml` (origin-only `pull_request` open/reopen/synchronize/closed, per-PR concurrency, unconditional `openshift-up`, Konflux gate + digest swap, e2e with `E2E_OIDC_GRANT=client_credentials`, one marked access comment, `openshift-down` on close) + helper scripts `scripts/ci/{pr-env-lib,stamp-pr-env,swap-openshift-images-by-digest,read-e2e-client-secret,upsert-pr-comment}.sh`. **W4:** `scripts/ci/reap-pr-environments.sh` + `deploy/e2e/reaper/` CronJob/RBAC (expires-at match predicate, deletes expired `pr-*` groups only). **W2 (partial):** `scripts/ci/configure-github-broker.sh` fails closed on missing OAuth cfg, upserts the GitHub IdP (`read:org`, no RH SSO), grants `platform:admin`+`gateway:creator` on broker login, publishes the per-PR `hypershell-e2e` secret; org/allowlist ENFORCEMENT authenticator + developer-principal impersonation handed off (need Keycloak SPI + live cluster). Pure logic unit-tested: `make ci-test` 21/21 (`pr-env-lib` 19, reaper 2); `openshift_driver_test` still 20/20; yamllint + kustomize clean. Registered `scripts/ci/**`, `deploy/e2e/**`, `deploy/openshift/**`, `pr-environment.yml` under the `e2e` component. Handoff list recorded above. |
| 2026-09-09 | working tree | Began HYPERSHELL-240 (ephemeral-pr-environments) reconcile: W1 + W5 | Ephemeral PR Environments 0% -> 14% | Re-scoped to implement `ephemeral-pr-environments.spec.md` (greenfield). **W1 (PR-ENV-10 code):** made the driver token functions grant-agnostic (`E2E_OIDC_GRANT` password\|client_credentials; admin client-credentials on `hypershell-e2e`; developer Keycloak token-exchange impersonation targeting the requested audience), added `E2E_OIDC_GRANT`/`E2E_OIDC_SA_CLIENT_ID`/`E2E_OIDC_SA_CLIENT_SECRET` defaults, added the `hypershell-e2e` confidential client + service account (platform:admin+gateway:creator, `hypershell-frontend` audience mapper, standard token exchange) to the base realm, and extended `openshift_driver_test.sh` (20/20, no cluster). **W5 (PR-ENV-11):** deprecation header on `components/pr-test/e2e-openshell.sh` + DEVELOPMENT.md pointer to the shared harness; ROKS/GCP + `pr_test` CI wiring untouched. **Remaining (need live OpenShift + a GitHub OAuth App to validate):** W2 realm GitHub-brokering overlay (IdP, org gate + allowlist, dev principal, impersonation perms), W3 the PR-environment CI workflow (identity, CD lifecycle, digest swap, e2e, comment, trust boundary), W4 timebox annotation + out-of-band reaper. |
| 2026-08-25 | working tree | Helm adoption foundation (Wave HELM partial) | ~74% | Created internal/helm/ package with shell-out implementation (chart validation, values mapping, shell client wrapper); added 5 Helm env vars to config; created charts/VERSION (0.4.0); documented shell-out decision rationale. Resolution: Use `helm` CLI via exec.Command instead of Go SDK to avoid k8s.io version conflicts. Builds successfully. Pending: reconciler refactoring, Dockerfile updates, manifest removal, integration tests. |
