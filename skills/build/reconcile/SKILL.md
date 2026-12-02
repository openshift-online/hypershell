---
name: reconcile
description: >
  Top-level autonomous orchestrator that reconciles all specs against the codebase.
  Reads skills/RECONCILE.md for checkpoint state, runs field-level gap analysis,
  plans waves, and executes the full-stack-pipeline per wave. Idempotent: safe to
  run repeatedly -- produces the same result for the same spec+code state.
  Use when: "reconcile everything", "run full reconciliation", "what's the gap
  across all specs", "autonomous build", "just do it", "build everything",
  "reconcile specs to code", "spec coverage", "what's left to implement",
  "implementation status".
---

# Reconcile

Autonomous code reconciliation against the spec corpus. Orchestrates all other
skills into a single convergence loop.

## UI completion contract

For every new or changed web-console UI, execute
`skills/web-console/ui-change-flow/SKILL.md` before closing its FE gap. The flow
records the UI tier, applicable checks, validation loop, and human-review
decision.

For a new or materially changed production page with an approved mockup, do not
close its FE gap until `skills/build/ui-build-gate/SKILL.md` returns `Complete`
(or `Skipped in Fullsend` in a Fullsend agent run, where no screenshots are
taken).
If the UI change has no corresponding mockup, do not create one; continue the
remaining FE checks.

## User Input

```text
$ARGUMENTS
```

Supported arguments:
- *(empty)* -- full reconciliation across all specs
- `--dry-run` -- gap analysis only, no code changes
- `--domain <platform|standards|security>` -- scope to a single spec domain
- `--spec <path>` -- scope to a single spec file
- `--wave <N>` -- start from a specific wave number
- `--auto-approve` -- skip human approval gates (for CI)

## Checkpoint: skills/RECONCILE.md

**Read `skills/RECONCILE.md` first.** This is the checkpoint file.

It contains:
- The skill directory overview
- The current coverage summary (domain × present/partial/missing)
- The full gap table with IDs, severity, spec references, and notes
- The wave plan grouping gaps by execution layer
- The reconciliation history (date, commit, coverage trend)
- Divergences requiring human decision

### Scoped reconciliation

When reconciliation is invoked with one or more `--spec` paths, scope the work
to those specifications. Read only the checkpoint summary and the entries that
directly affect those specifications; do not traverse the historical gap table
and wave records unless the scoped entries reference them. PR implementation
should prefer this mode over whole-codebase reconciliation.

### Idempotency Rules

1. If `RECONCILE.md` has a gap table and `Last analyzed` matches the current
   HEAD commit, skip Phases 1-4. Jump to Phase 5 (wave planning) or Phase 6
   (execution) based on `$ARGUMENTS`.
2. If specs or code changed since `Last analyzed`, re-run Phase 3 (gap analysis)
   for affected specs only. Determine affected specs by diffing:
   ```bash
   git diff <last_analyzed_commit>..HEAD --name-only | grep -E '^specs/|^components/'
   ```
3. After each wave, update `RECONCILE.md` in-place: move completed gap IDs to
   the history section, update coverage numbers, update the date and commit.
4. Commit `RECONCILE.md` alongside code changes so the next session inherits state.

## Phases

### Phase 1-2: Spec Discovery & Dependency Graph

Read the Spec Registry in `specs/index.spec.md` and the dependency order in
`RECONCILE.md`. Only re-derive if specs were added or removed since last run.

### Phase 3: Gap Analysis

For each spec in topological order, check every requirement at field level:

| Layer | What to check | Where |
|-------|---------------|-------|
| API | Routes, schemas, `required[]` | `components/api-server/openapi/` |
| SDK (Go) | Generated types, builders, clients | `components/sdk-go/` |
| SDK (TS) | Generated types, clients | `components/sdk-typescript/` |
| BE | Models, DAOs, handlers, migrations | `components/api-server/plugins/` |
| gRPC | Proto definitions, handlers, presenters | `components/api-server/proto/`, `plugins/*/grpc_*` |
| CP | Watcher, reconciler logic | `components/control-plane/` |
| CLI | Commands per spec CLI table | `components/cli/` |
| FE | Service layer, hooks, components, and consistency with an approved mockup when one exists | `components/web-console/app/` and `specs/web-console/mockups/` |

Check three directions: Spec→Code, Code→Spec, OpenAPI→Spec.

#### Rollout compatibility

Follow [SDLC-HOOK-15](../../../specs/standards/sdlc/fullsend-lifecycle-label-hooks.spec.md#requirement-sdlc-hook-15----rollout-compatibility-with-external-prerequisites)
for Fullsend implementations.

Check whether the application can deploy by itself into each existing rollout
target. Check startup, readiness, and the affected existing user flows with the
configuration and resources that are already deployed. Include changes to
deployment manifests, required Secrets, databases, migrations, and external
services. Confirm the prerequisite is active in each rollout target even when
the GitOps PR has merged or the test environment already has it.

If the feature needs an external prerequisite, keep the default deployment
compatible with the current environment. For example, use a default-off
feature flag or retain the existing behavior until the dependency is available.
Make this safe in both the application and its deployment manifests. A required
volume for a missing Secret prevents startup even when the feature is off.
Verify the default with the prerequisite absent and verify the new behavior
with it present.

If the approved spec requires a breaking rollout and no compatible default
can satisfy it, stop and request a human rollout decision. Explain which
deployments or existing flows would break, what must change outside
HyperShell, the order of operations, and how to verify and roll back. Preserve
the approved behavior and ask a human to resolve any uncertainty about rollout
compatibility before handing off the change.

### Phase 4: Update RECONCILE.md

Merge gap tables. Update coverage summary. Write to `skills/RECONCILE.md`.
If `--dry-run`, stop here.

### Phase 5: Wave Planning

Read the wave plan from `RECONCILE.md`. Waves follow `/full-stack-pipeline`
dependency order: API → SDK → BE+gRPC+CP → CLI → FE → Integration.

### Phase 6: Execution Loop

For each wave:
1. Present wave plan (unless `--auto-approve`)
2. Dispatch subagents per gap item following `/full-stack-pipeline` patterns
3. Verify against the authoritative CI-equivalent gates for the changed paths.
   Reproduce the gates in `.github/workflows/checks.yml` locally; do not
   substitute an ad-hoc subset or run unrelated package gates. Formatting
   (`format:check`/`gofmt`) and generated-artifact drift are required gates,
   not optional. Map changed paths to their owning gates:
   - `components/web-console/**` and `specs/web-console/mockups/**`:
     `pnpm --filter @openshift-online/hypershell-web-console check`
   - `packages/gateway-management-ui/**`:
     `pnpm --filter @openshift-online/hypershell-gateway-management-ui check`
   - `packages/operational-dashboard-ui/**`:
     `pnpm --filter @openshift-online/hypershell-operational-dashboard-ui check`
   - Go: `make lint-api-server`, `make lint-cli`, `make lint-control-plane`
     (each runs `gofmt`, `go vet`, golangci-lint), plus build and test.
   - Contract/SDK drift: `cd components/api-server && make generate generate-sdk`
     (and `make proto` if proto changed); confirm `git status` shows NO drift.
   - Repo policy: run `make check`, or the exact policy checks it contains for
     the changed paths when the runtime cannot execute the aggregate target.
4. Run `/align` for affected component scope
5. Re-gap analysis for this wave's items (max 3 retries)
6. Update `RECONCILE.md`: mark items done, update coverage, update date/commit
7. Commit `RECONCILE.md` with code changes

For a new or materially changed production page with an approved mockup, read
and execute `skills/build/ui-build-gate/SKILL.md` after the production page and
story render together. Do not continue to Phase 7 or close the FE gap until the
gate returns `Complete`. Record the validated manifest path in `RECONCILE.md`.
In a Fullsend agent run the gate returns `Skipped in Fullsend`; note the skip
and continue after the remaining FE checks pass.

If no corresponding mockup exists, note in `RECONCILE.md` that the parity gate
was skipped, and continue to Phase 7 after the remaining FE checks pass.

### Phase 7-8: Report & Self-Review

Run `/review-guidance` checklist. Run `/align` full codebase. Present
reconciliation report showing coverage delta.

## Skill Interactions

| Skill | Role |
|-------|------|
| `/full-stack-pipeline` | Gap analysis methodology, wave structure, layer patterns |
| `/align` | Post-wave convention scoring |
| `/review-guidance` | Pre-PR self-review |
| `/spec` | Suggest spec amendments when ambiguity found |
| `/dev-cluster` | Wave 7 integration testing |

## Constraints

- Never modify specs during reconciliation (code changes only)
- One wave at a time; downstream waits for upstream verification
- Max 3 retries per wave before human escalation
- Subagents stay in their layer
- Always update `skills/RECONCILE.md` after state changes
- Divergences (D-prefixed items) require human decision before execution

## Kind Removal Wave Pattern

When a kind is marked "Slated for Removal" in a spec, add `RM-` prefixed gap items to `RECONCILE.md` and execute them in the following reverse-dependency order:

| Wave | Layer | Actions |
|------|-------|---------|
| RM-W1 | FE | Remove list/detail pages, route entries, nav links, and any component referencing the kind |
| RM-W2 | CLI | Delete command tree (create/get/list/update/delete sub-commands) |
| RM-W3 | CP | Delete watcher function, reconciler struct + Handle method, and any propagation logic referencing the kind from sibling reconcilers |
| RM-W4 | BE+gRPC | Delete plugin directory (model, DAO, handler, service, factory, integration tests), delete gRPC handler + presenter, remove from `grpc_authorization.go`, remove FK fields from sibling models |
| RM-W5 | API+SDK | Remove routes + schemas from OpenAPI YAML, run `make generate` to regenerate Go + TS SDKs |
| RM-W6 | DB | Add a migration that drops the table (verify zero rows in staging before executing in production) |

**Gate between RM-W3 and RM-W4**: Run `go build ./...` and `go vet ./...` on the control-plane. All references to the removed kind's generated proto types must be gone before deleting the backend plugin.

**Gate between RM-W5 and RM-W6**: Confirm no application code imports the dropped table's model. The migration must be additive to the migration sequence (new sequential version number).

**Idempotency**: Each RM wave item is independently verifiable. Run `grep -r "<KindName>" components/` after each wave to confirm the layer is clean before proceeding.
