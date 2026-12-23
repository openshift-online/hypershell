# Spec ID Registry

Machine-readable registry of every `MODULE-GROUP` prefix in `specs/`, per
`specs/standards/platform/spec-identifiers.spec.md`. One row per prefix, one
owning file (except the three multi-group files noted below). A new module
or group is added here before any requirement uses it. Retired IDs are
listed in `specs/id-rename-map.md`, not here.

## Active Prefixes

### ADO

| Prefix | File | Requirements |
|--------|------|--------------|
| `ADO-DASH` | `web-console/adoption-dashboard.spec.md` | 10 |

### AGT

| Prefix | File | Requirements |
|--------|------|--------------|
| `AGT-EXT` | `platform/extension-api-openshell-api-mapping.spec.md` | 5 |
| `AGT-IMG` | `platform/agent-runtime-images.spec.md` | 1 |
| `AGT-INF` | `platform/openshell-inference-routing.spec.md` | 3 |
| `AGT-SEC` | `platform/agent-secret-late-binding.spec.md` | 14 |
| `AGT-WSP` | `platform/agent-workspace-gateway-api.spec.md` | 10 |

### API

| Prefix | File | Requirements |
|--------|------|--------------|
| `API-DBP` | `platform/api-server-database-pool.spec.md` | 3 |
| `API-OBS` | `platform/api-server-observability.spec.md` | 13 |

### CICD

| Prefix | File | Requirements |
|--------|------|--------------|
| `CICD-BLD` | `platform/openshell-branch-build.spec.md` | 8 |
| `CICD-CRED` | `platform/ephemeral-test-credentials.spec.md` | 13 |
| `CICD-ECC` | `platform/konflux-enterprise-contract-conformance.spec.md` | 7 |
| `CICD-IMG` | `platform/openshell-image-auto-update.spec.md` | 6 |
| `CICD-MRG` | `platform/mergify-parallel-merge-queue.spec.md` | 12 |
| `CICD-PREN` | `platform/ephemeral-pr-environments.spec.md` | 12 |
| `CICD-SEC` | `platform/ephemeral-ci-secrets.spec.md` | 5 |
| `CICD-VRF` | `platform/apps-verifier-release.spec.md` | 2 |

### CLI

| Prefix | File | Requirements |
|--------|------|--------------|
| `CLI-EXT` | `platform/hsctl-extension-commands.spec.md` | 7 |
| `CLI-GWC` | `platform/hsctl-gateway-connection.spec.md` | 2 |
| `CLI-PLC` | `platform/hsctl-placement.spec.md` | 5 |
| `CLI-REL` | `platform/hsctl-release.spec.md` | 6 |
| `CLI-RVER` | `platform/hsctl-repository-verification.spec.md` | 6 |
| `CLI-TUI` | `platform/hsctl-terminal-ui.spec.md` | 4 |
| `CLI-WASM` | `platform/hsctl-browser-build.spec.md` | 6 |

### CTRL

| Prefix | File | Requirements |
|--------|------|--------------|
| `CTRL-CORE` | `platform/control-plane.spec.md` | 21 |
| `CTRL-TLS` | `platform/hub-grpc-tls.spec.md` | 5 |
| `CTRL-TRC` | `platform/reconcile-trace-correlation.spec.md` | 5 |
| `CTRL-WDEL` | `platform/watch-delete-events.spec.md` | 4 |
| `CTRL-WHB` | `platform/watch-stream-heartbeats.spec.md` | 8 |

### DEV

| Prefix | File | Requirements |
|--------|------|--------------|
| `DEV-LOC` | `platform/local-development.spec.md` | 17 |
| `DEV-OCP` | `platform/openshift-development.spec.md` | 14 |
| `DEV-SPV` | `platform/spec-viewer.spec.md` | 17 |

### E2E

| Prefix | File | Requirements |
|--------|------|--------------|
| `E2E-CORE` | `platform/e2e-testing.spec.md` | 51 |
| `E2E-COV` | `platform/e2e-feature-coverage.spec.md` | 7 |
| `E2E-LOG` | `platform/e2e-run-log-visibility.spec.md` | 26 |

### FLT

| Prefix | File | Requirements |
|--------|------|--------------|
| `FLT-BPR` | `platform/fleet-dashboard-bundle-pr-repository-split.spec.md` | 12 |
| `FLT-CAP` | `platform/fleet-dashboard-capability-chips.spec.md` | 7 |
| `FLT-DLV` | `platform/fleet-dashboard-delivery-pipeline.spec.md` | 23 |
| `FLT-MAP` | `platform/fleet-dashboard-map-hub-spine-layout.spec.md` | 7 |
| `FLT-NAV` | `platform/glass-url-addressable-navigation.spec.md` | 21 |
| `FLT-SYNC` | `platform/fleet-dashboard-sync-retry-visibility.spec.md` | 4 |

### GTW

| Prefix | File | Requirements |
|--------|------|--------------|
| `GTW-ACC` | `platform/gateway-access-management.spec.md` | 19 |
| `GTW-ATTR` | `platform/gateway-managed-cluster-attribution.spec.md` | 6 |
| `GTW-BOOT` | `platform/default-workspace-membership-bootstrap.spec.md` | 8 |
| `GTW-CFG` | `platform/generated-gateway-config-validation.spec.md` | 4 |
| `GTW-CONC` | `platform/gateway-reconcile-concurrency.spec.md` | 3 |
| `GTW-DEL` | `platform/gateway-deletion-finalization.spec.md` | 11 |
| `GTW-PHS` | `platform/gateway-phase-vocabulary.spec.md` | 5 |
| `GTW-PROG` | `platform/gateway-provisioning-progress.spec.md` | 5 |

### OBS

| Prefix | File | Requirements |
|--------|------|--------------|
| `OBS-CPL` | `platform/control-plane-observability.spec.md` | 13 |
| `OBS-CPU` | `platform/cluster-cpu.spec.md` | 8 |
| `OBS-CRM` | `platform/control-plane-reconciliation-metrics.spec.md` | 13 |
| `OBS-GFT` | `platform/gateway-fleet-total-trend.spec.md` | 9 |
| `OBS-GMD` | `platform/gateway-metrics-dashboard.spec.md` | 10 |
| `OBS-GPO` | `platform/gateway-provision-outcomes.spec.md` | 9 |
| `OBS-GPT` | `platform/gateway-provision-time.spec.md` | 9 |
| `OBS-HCUT` | `platform/hub-cluster-utilization-trends.spec.md` | 10 |
| `OBS-MEM` | `platform/cluster-memory.spec.md` | 8 |
| `OBS-NODE` | `platform/cluster-nodes.spec.md` | 8 |
| `OBS-POD` | `platform/cluster-pods.spec.md` | 8 |
| `OBS-PRB` | `platform/outside-prober.spec.md` | 13 |
| `OBS-REL` | `platform/api-reliability-metrics.spec.md` | 8 |
| `OBS-RLSD` | `platform/gateway-release-distribution.spec.md` | 7 |
| `OBS-SBXA` | `platform/gateway-sandbox-attention-status.spec.md` | 11 |
| `OBS-SBXT` | `platform/gateway-sandbox-active-trends.spec.md` | 9 |
| `OBS-SLI` | `platform/service-level-indicators.spec.md` | 11 |

### OSG

| Prefix | File | Requirements |
|--------|------|--------------|
| `OSG-CON` | `platform/openshell-gateway-console.spec.md` | 10 |
| `OSG-CORE` | `platform/openshell-gateway.spec.md` | 21 |
| `OSG-CRED` | `platform/openshell-gateway-credentials.spec.md` | 12 |
| `OSG-DBS` | `platform/openshell-gateway-database.spec.md` | 12 |
| `OSG-DISC` | `platform/openshell-service-discovery-client.spec.md` | 6 |
| `OSG-HELM` | `platform/openshell-gateway-helm-adoption.spec.md` | 4 |
| `OSG-HLTH` | `platform/openshell-gateway-health.spec.md` | 7 |
| `OSG-KCLK` | `platform/openshell-gateway-keycloak.spec.md` | 11 |
| `OSG-KCLT` | `platform/openshell-gateway-keycloak.transitional.spec.md` | 1 |
| `OSG-NSGC` | `platform/openshell-gateway-namespace-gc.spec.md` | 8 |
| `OSG-OIDC` | `platform/openshell-gateway-oidc.spec.md` | 5 |
| `OSG-OPWS` | `platform/gateway-operator-workspaces.spec.md` | 7 |
| `OSG-ROT` | `platform/openshell-gateway-secret-rotation.spec.md` | 2 |
| `OSG-ROUT` | `platform/openshell-gateway-routing.spec.md` | 17 |
| `OSG-RTXT` | `platform/openshell-gateway-routing.transitional.spec.md` | 1 |
| `OSG-SACC` | `platform/openshell-gateway-service-accounts.spec.md` | 18 |
| `OSG-SBX` | `platform/openshell-gateway-sandbox-count.spec.md` | 8 |
| `OSG-SEVT` | `platform/gateway-sandbox-events.spec.md` | 6 |
| `OSG-SVCX` | `platform/sandbox-service-exposure.spec.md` | 33 |
| `OSG-SVXT` | `platform/sandbox-service-exposure.transitional.spec.md` | 7 |
| `OSG-TLS` | `platform/openshell-gateway-tls.spec.md` | 5 |

### PLAT

| Prefix | File | Requirements |
|--------|------|--------------|
| `PLAT-ARCH` | `platform/global-architecture.spec.md` | 19 |
| `PLAT-CITR` | `platform/ci-trust-ext-api.spec.md` | 27 |
| `PLAT-CITT` | `platform/ci-trust-ext-api.transitional.spec.md` | 3 |
| `PLAT-CLUS` | `platform/managed-cluster-registration.spec.md` | 15 |
| `PLAT-DATA` | `platform/data-model.spec.md` | 46 |
| `PLAT-DATT` | `platform/data-model.transitional.spec.md` | 1 |
| `PLAT-HLTH` | `platform/managed-cluster-self-healthcheck.spec.md` | 7 |
| `PLAT-INV` | `platform/platform-inventory.spec.md` | 10 |
| `PLAT-PGP` | `platform/platform-gateway-policy.spec.md` | 24 |
| `PLAT-PSA` | `platform/platform-service-accounts.spec.md` | 30 |
| `PLAT-USR` | `platform/registered-users.spec.md` | 15 |

### REL

| Prefix | File | Requirements |
|--------|------|--------------|
| `REL-DASH` | `web-console/reliability-dashboard.spec.md` | 16 |

### SDLC

| Prefix | File | Requirements |
|--------|------|--------------|
| `SDLC-AGT` | `platform/sdlc-agent-runtime-telemetry.spec.md` | 17 |
| `SDLC-CONF` | `standards/sdlc/kind-conformance.spec.md` | 13 |
| `SDLC-HOOK` | `standards/sdlc/fullsend-lifecycle-label-hooks.spec.md` | 17 |
| `SDLC-JIRA` | `standards/sdlc/jira-github-sync.spec.md` | 15 |
| `SDLC-HOST` | `platform/hosted-sdlc-dispatch.spec.md` | 14 |
| `SDLC-LOC` | `platform/local-sdlc-dispatch.spec.md` | 13 |
| `SDLC-VIS` | `platform/agent-sdlc-visibility-dashboard.spec.md` | 26 |

### SEC

| Prefix | File | Requirements |
|--------|------|--------------|
| `SEC-AUD` | `security/audit-capture.spec.md` | 8 |
| `SEC-OIDC` | `platform/oidc-integration.spec.md` | 17 |
| `SEC-OIDT` | `platform/oidc-integration.transitional.spec.md` | 1 |
| `SEC-RBAC` | `security/rbac-enforcement.spec.md` | 40 |
| `SEC-STD` | `standards/security/security.spec.md` | 5 |

### STD

| Prefix | File | Requirements |
|--------|------|--------------|
| `STD-API` | `standards/platform/api-conventions.spec.md` | 4 |
| `STD-IDS` | `standards/platform/spec-identifiers.spec.md` | 9 |
| `STD-RCON` | `standards/control-plane/reconciliation-contract.spec.md` | 13 |

### UIS

| Prefix | File | Requirements |
|--------|------|--------------|
| `UIS-A11Y` | `standards/ui/accessibility.spec.md` | 10 |
| `UIS-BRND` | `standards/ui/brand-color.spec.md` | 6 |
| `UIS-CONT` | `standards/ui/content-localization.spec.md` | 5 |
| `UIS-FND` | `standards/ui/foundations.spec.md` | 10 |
| `UIS-HEX` | `standards/ui/hexagonal-architecture.spec.md` | 9 |
| `UIS-I18N` | `standards/ui/content-localization.spec.md` | 5 |
| `UIS-INT` | `standards/ui/interaction.spec.md` | 10 |
| `UIS-OBS` | `standards/ui/domain-observability.spec.md` | 11 |
| `UIS-PERF` | `standards/ui/trust-performance.spec.md` | 5 |
| `UIS-PFLY` | `standards/ui/patternfly.spec.md` | 10 |
| `UIS-TRST` | `standards/ui/trust-performance.spec.md` | 5 |
| `UIS-VER` | `standards/ui/verification.spec.md` | 10 |

### WEB

`web-console/architecture.spec.md` is one of the three files that host more
than one group (see "Multi-group files" below); its groups are listed with
the rest of `WEB` here for lookup convenience.

| Prefix | File | Requirements |
|--------|------|--------------|
| `WEB-ACC` | `web-console/gateway-access-management.spec.md` | 13 |
| `WEB-API` | `web-console/architecture.spec.md` | 1 |
| `WEB-ARCH` | `web-console/architecture.spec.md` | 3 |
| `WEB-AUTH` | `web-console/architecture.spec.md` | 5 |
| `WEB-BFF` | `web-console/architecture.spec.md` | 1 |
| `WEB-CIT` | `web-console/gateway-ci-trusts.spec.md` | 14 |
| `WEB-COST` | `web-console/cost-dashboard.spec.md` | 10 |
| `WEB-DATA` | `web-console/architecture.spec.md` | 5 |
| `WEB-DOCS` | `platform/openshell-install-docs-link.spec.md` | 2 |
| `WEB-DPLY` | `web-console/architecture.spec.md` | 2 |
| `WEB-GLIS` | `web-console/gateway-list-detail.spec.md` | 34 |
| `WEB-HOME` | `web-console/homepage.spec.md` | 16 |
| `WEB-I18N` | `web-console/architecture.spec.md` | 1 |
| `WEB-OBS` | `web-console/architecture.spec.md` | 2 |
| `WEB-OPS` | `web-console/operational-dashboard.spec.md` | 31 |
| `WEB-PADM` | `web-console/platform-policy-admin.spec.md` | 18 |
| `WEB-PKG` | `web-console/architecture.spec.md` | 4 |
| `WEB-PLC` | `web-console/gateway-provision-placement.spec.md` | 12 |
| `WEB-PSA` | `web-console/platform-service-accounts.spec.md` | 25 |
| `WEB-QUAL` | `web-console/architecture.spec.md` | 3 |
| `WEB-REPO` | `web-console/repository-registrations.spec.md` | 18 |
| `WEB-SDK` | `web-console/architecture.spec.md` | 1 |
| `WEB-SEC` | `web-console/architecture.spec.md` | 1 |
| `WEB-TERM` | `web-console/hsctl-browser-terminal.spec.md` | 15 |
| `WEB-TRC` | `web-console/tracing.spec.md` | 11 |
| `WEB-UDOC` | `web-console/user-documentation.spec.md` | 14 |
| `WEB-UIEX` | `web-console/architecture.spec.md` | 10 |
| `WEB-USE` | `web-console/usage-dashboard.spec.md` | 11 |
| `WEB-VER` | `web-console/gateway-version-visibility.spec.md` | 4 |

## Multi-Group Files

These three files host more than one group under one module, by precedent
predating this registry (`specs/standards/platform/spec-identifiers.spec.md`,
Decision 1). Each still owns its groups exclusively; no other file may add
to `UIS-CONT`, `UIS-PERF`, or any `WEB-*` group owned by `architecture.spec.md`.

| File | Groups |
|------|--------|
| `standards/ui/content-localization.spec.md` | `UIS-CONT`, `UIS-I18N` |
| `standards/ui/trust-performance.spec.md` | `UIS-TRST`, `UIS-PERF` |
| `web-console/architecture.spec.md` | `WEB-ARCH`, `WEB-PKG`, `WEB-SDK`, `WEB-AUTH`, `WEB-BFF`, `WEB-DATA`, `WEB-UIEX`, `WEB-I18N`, `WEB-QUAL`, `WEB-DPLY`, `WEB-SEC`, `WEB-OBS`, `WEB-API` |

## Exempt (No Numbered Requirements)

These files are narrative or reference documents with no
`### Requirement` heading: no testable Given/When/Then contract to number.
Each still reserves a prefix so a future requirement in that file starts
from a registered, collision-free code instead of inventing one ad hoc.

| Prefix | File | Reason |
|--------|------|--------|
| (none) | `index.spec.md` | The spec tree's own index; hosts this registry pointer, not requirements |
| `E2E-CON` | `platform/e2e-console-browser-testing.spec.md` | Driver/config description, no Given/When/Then contracts yet |
| `STD-CTRL` | `standards/control-plane/conventions.spec.md` | Coding conventions reference, not behavior contracts |
| `STD-XCUT` | `standards/platform/cross-cutting.spec.md` | Cross-cutting constraints reference, not behavior contracts |
| `STD-NAME` | `standards/platform/naming-multitenancy.spec.md` | Naming-convention reference, not behavior contracts |
| `WEB-PROV` | `web-console/provisioning-dashboard.spec.md` | User-story/contract outline, no Given/When/Then scenarios yet |
