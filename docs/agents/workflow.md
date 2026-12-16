# Workflow and skills

## SDLC workflow

The development lifecycle follows 5 steps, each backed by a skill:

```
0. /reconcile             -- autonomous spec-to-code reconciliation (build/reconcile)
1. /spec                  -- define desired state (plan/spec)
2. /full-stack-pipeline   -- build the feature (build/full-stack-pipeline)
3. /dev-cluster           -- test locally in Kind (build/dev-cluster)
4. /deploy-cluster        -- ship to production (deploy/deploy-cluster)
```

`/reconcile` is the top-level entrypoint. It reads `skills/RECONCILE.md` for checkpoint
state (coverage summary, gap table, wave plan), then executes waves to close gaps.
Idempotent: safe to run repeatedly.

## E2E environments

Origin pull-request OpenShift e2e is the ephemeral PR environment workflow
(`specs/platform/ephemeral-pr-environments.spec.md`): deploy, Tests / E2E /
OpenShift, destroy unless `/pr-extend`. Manual OpenShift e2e runs use
`E2E_INFRA_DRIVER=openshift make e2e` (the Go E2ESuite, `tests/e2e/`); the legacy
`components/pr-test/e2e-openshell.sh` script and the Bash suite it replaced have
been removed (HYPERSHELL-250).

## Skills

Lifecycle skills: [reconcile](../../skills/build/reconcile),
[spec](../../skills/plan/spec),
[full-stack-pipeline](../../skills/build/full-stack-pipeline),
[dev-cluster](../../skills/build/dev-cluster),
[deploy-cluster](../../skills/deploy/deploy-cluster),
[ibm-cluster](../../skills/deploy/ibm-cluster).

Support skills available at any point:

- `/cloud-hub-ingress-bootstrap` -- one-time shared Gateway + wildcard DNS/TLS per Cloud Hub (AWS/IBM)
- `/review-guidance` -- PR review checklist
- `/amber-review` -- Amber agent comprehensive code review
- `/ui-change-flow` -- End-to-end UI intake, implementation, validation, and review flow
- `/mockup-builder` -- Create or change a web-console Storybook mockup through conversation (local, not Fullsend)
- `/align` -- convention health check
- `/maintain-ci` -- CI workflow and component registration maintenance
- `/update-openshell` -- sync HyperShell to a new upstream OpenShell release (self-reinforcing)
- `/test-openshell-upgrade` -- live-test that an OpenShell bump upgrades existing gateways in place (self-reinforcing)
- `/run-security-audit` -- comprehensive security audit (threat model + code audit)
- `/memory` -- project memory management

Skill sources live under `skills/` ([tooling](../../skills/tooling/),
[review](../../skills/review/), [security](../../skills/security/),
[web-console](../../skills/web-console/)); upstream skills are declared in
`apm.yml`.
