# HyperShell

Distributed API gateway fleet management platform that orchestrates gateway
deployments across multiple Kubernetes clusters and cloud providers. Built with
Go (API server, control plane). PostgreSQL is the source of truth; the control
plane reconciles via gRPC watch streams.

This file holds only the rules every change must follow, then an index. Read the
indexed document whose trigger matches your task before you start it.

## Rules for every change

- **Hooks first**: run `make hooks-install` from the repository root before
  making changes. The pre-commit and pre-push hooks run the repository policy
  checks; `make check` runs the same checks by hand.
- **Browser code**: before changing the web console, a `packages/*-ui` package,
  Storybook stories or a mockup, read and follow
  [docs/agents/web-ui.md](docs/agents/web-ui.md). Its change flow is mandatory.
- **Errors**: return explicit `fmt.Errorf` with context; no `panic()` in
  production. Every error path propagates or is collected; partial failures
  are never silently swallowed.
- **Reconcile**: use update-or-create patterns, not
  create-and-ignore-`AlreadyExists`.
- **PostgreSQL** in the API server's database holds all resource state.
- **Containers** run with a restricted SecurityContext: `runAsNonRoot`, drop
  `ALL` capabilities.
- **Image references** match across the stack: after changing an image name or
  tag, grep all overlays and manifests.
- **Components** are registered in CI: use `/maintain-ci` when adding,
  renaming, moving or removing one.
- **Deployed environments** (int, stage, prod) are configured in a separate,
  private deployment repository. This repository holds the product and the
  generic deploy bases under `deploy/`. When a task targets a running
  environment (its settings, versions, secrets or clusters), say so and ask
  for the deployment repository.
- **Contracts**: verify a contract or reference before building on it.
- **Configuration** is separate from code: a config change needs no code change.
- **Commits** are conventional commits, squashed on merge to `main`.
- **ASCII hyphens** (`-`) in all text files; the pre-commit hook rejects the em
  dash (U+2014).

## Index

| When you need | Read |
|---------------|------|
| Where code lives: layout, key files, domain model | [docs/agents/repository-map.md](docs/agents/repository-map.md) |
| How to build, test, regenerate generated code, lint or run locally | [docs/agents/commands.md](docs/agents/commands.md) |
| The SDLC lifecycle, `/reconcile`, e2e environments, which skill to use | [docs/agents/workflow.md](docs/agents/workflow.md) |
| Browser UI rules, flows and checks | [docs/agents/web-ui.md](docs/agents/web-ui.md) |
| Control-plane code | [specs/standards/control-plane/conventions.spec.md](specs/standards/control-plane/conventions.spec.md) |
| Security-sensitive code | [specs/standards/security/security.spec.md](specs/standards/security/security.spec.md) |
| API server code | [components/api-server/AGENTS.md](components/api-server/AGENTS.md) |
| Desired behaviour of the system | [specs/](specs/) ([platform](specs/platform/), [standards](specs/standards/)) |
