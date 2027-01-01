# Agent runtime images

**Status:** Implemented in source (ARI-08 Fullsend harness switch pending its post-merge image repin; see its Rollout note)
**Applies to:** `components/agents/Containerfile.*`, `components/agents/install-tools.py`, `components/agents/assemble-rootfs.sh`, `components/agents/locks/*`, `.fullsend/harness/*.yaml` (sandbox `image:` and `env.sandbox` for harnesses that run in `agent-runtime`), `renovate.json`, `.tekton/hypershell-agent-runtime*-*.yaml`, `.hypershell/agents`, `.hypershell/base/platform/sandbox-template.yaml`, the api-server generation and integration-test targets reached by the `agent-runtime` sandbox, release bundle publisher and GitOps bundle consumers.

## ARI-01 -- Two runtime profiles

`agent-runtime-slim` SHALL provide shell utilities, Python, hsctl, GitHub CLI,
Atlassian CLI and native Claude Code. It SHALL NOT include Node.js/npm, Go or Rust
compilers. `agent-runtime` SHALL additionally include Go, Node.js/npm/pnpm, the Rust
compiler, Cargo, Clippy, rustfmt, standard library and source, plus GCC/G++, linker,
make, pkg-config, Python development headers and OpenSSL development headers.

`agent-runtime` SHALL also provide the container-free generation and verification
toolchain the `code-implementation` agent needs, so a feature that adds or changes
an API kind, a web-console page, or integration-tested behavior can be generated,
built, and tested inside the sandbox:

| Tool | Needed for | Notes |
|---|---|---|
| `buf` v1.75.0 | `make proto` (`buf generate` with remote plugins) | Built from the pinned `components/agents/tools/buf` tool module. |
| Headless Java runtime and the `openapi-generator-cli` 7.16.0 JAR | `make generate` without a container engine | Same version and arguments as `components/api-server/Dockerfile.openapi`. The JAR is installed at `/usr/local/lib/openapi-generator-cli/openapi-generator-cli.jar`. |
| PostgreSQL server binaries (`initdb`, `pg_ctl`, `postgres`) at the production major version | api-server integration tests with `DB_FACTORY_MODE=external` | Run as the agent user on a unix socket or localhost port. |
| Headless Chromium and its runtime libraries, matching the repository's Playwright version | `skills/build/ui-build-gate` screenshot capture and web-console Playwright flows | The Playwright Chromium headless shell, in Playwright's browser-cache layout under `PLAYWRIGHT_BROWSERS_PATH`; no browser download at run time. |

These additions SHALL NOT introduce a container daemon, a container runtime, a
Kubernetes runtime, or a browser download at agent run time; `agent-runtime`
SHALL remain daemon-free.

Both SHALL support the existing agent scripts with a harness-provided checkout.
Neither image SHALL embed credentials, repository prompts, or a container daemon.

## ARI-02 -- Pinned inputs and staged builds

All base images SHALL be Red Hat Hardened Images pinned by SHA-256. Downloaded
tools and the complete OS package closure SHALL be versioned and SHA-256 locked.
Builds SHALL verify checksums, retain RPM signature checks, and install packages
without consulting live repositories. Lock regeneration SHALL be a separate,
reviewed maintenance operation. Unverified remote install scripts are prohibited.

The `agent-runtime` generation and verification tools -- `buf`, the Java runtime,
the `openapi-generator-cli` JAR, the PostgreSQL server binaries, and the headless
Chromium bundle -- SHALL be pinned and SHA-256 locked through
`components/agents/install-tools.py` and `components/agents/locks/full-*.json`,
installed from the locked OS package closure, or (for a source-available Go tool
such as `buf`) built from a pinned tool module through Hermeto. None SHALL be
downloaded from an unpinned source at build time, and none SHALL be downloaded at
agent run time. The `openapi-generator-cli` version SHALL match
`components/api-server/Dockerfile.openapi`, the headless Chromium SHALL match the
browser revision of the repository's pinned Playwright version, and the PostgreSQL
server SHALL match the production PostgreSQL major version, so locally generated
output and captures match CI.

The OS package source for both images is Red Hat Hummingbird. Hummingbird does not
ship every runtime library the Chromium headless shell links against (the ATK and
AT-SPI accessibility libraries, `libXdamage`, `libXfixes`, `libXrandr`, and
`mesa-libgbm`), so `update-rpm-locks.py` also resolves the full variant from the
Red Hat UBI 10 BaseOS and AppStream repositories at a lower priority than
Hummingbird. Only packages Hummingbird does not provide come from UBI. Those
packages are Red Hat signed, locked by SHA-256 like every other RPM, and installed
with RPM signature verification against the Red Hat keys in the base image's RPM
database. The slim variant resolves from Hummingbird only.

The hsctl build SHALL reuse `components/cli/build-release.sh` and its pinned Go
compiler, with CGO disabled, trimpath and identical linker flags. Runtime builds
MAY select only their native Linux target; standalone CLI builds SHALL retain
all five download targets. Each runtime's hsctl corresponds to that image's own
source revision, which MAY differ from the standalone CLI in a later bundle.

Go module downloads SHALL precede source copies. Downloaded archives and build
caches SHALL stay outside final images. Shared stages SHALL allow build cache
reuse without requiring another runtime image to have been released first.
Konflux SHALL build Linux amd64 and arm64 on native workers using matching
`TARGETARCH` build arguments and distinct architecture-suffixed staging tags.
The normal component tag SHALL reference an image index containing both builds;
index publication SHALL require both builds to succeed. Release promotion and
`bundle.json` SHALL preserve the index digest. The Konflux instance is assumed to
provide both worker platforms. Clone and prefetch SHALL publish immutable Trusted
Artifacts consumed by both native builds in isolated task storage. The architecture
builds SHALL depend on prefetch rather than each other, allowing concurrent builds
without shared writable source or SBOM files. Architecture-aware scans SHALL cover
both platforms. Source scans and optional source-image builds SHALL consume the
same prefetched artifacts. No shared source PVC SHALL be required.

## ARI-03 -- Runtime security and metadata

Images SHALL default to UID 10001, group 0, with group-writable application home
and workspace for arbitrary OpenShift UIDs. Other executables SHALL be root-owned
and non-writable by the runtime user. Images SHALL contain no setuid/setgid files
or system package manager. Automatic Claude Code updates SHALL be disabled.
Image definitions SHALL carry OCI title, description, source, documentation,
vendor, version, revision, license and base-image identity labels. Konflux SHALL
stamp source revision/version with the full build SHA. Final images SHALL also
carry the Red Hat release-policy labels `com.redhat.component` (the runtime's
component name), `distribution-scope=public`, `url` (the project URL), and
`vendor=Red Hat, Inc.`; the OCI vendor label SHALL match. These labels SHALL be
set explicitly because the final scratch stage does not inherit base labels.
Bundled third-party
software retains its own licenses; the image-definition license is Apache-2.0.

The harness SHALL provide isolated per-run writable volumes, short-lived scoped
credentials, network controls, dropped capabilities, no privilege escalation and
RuntimeDefault seccomp. Image hardening alone SHALL NOT be represented as full
sandbox isolation or a guarantee of zero vulnerabilities.

## ARI-04 -- Build and delivery

Both Components SHALL use repository-root context and the corresponding
`components/agents/Containerfile.*` file. Push, pull-request and merge-queue pipelines
SHALL include changes to agent image inputs and CLI source; merge-queue images
SHALL NOT auto-release. Existing Konflux scanning and signing tasks SHALL apply.

Both components, and `hypershell-fullsend-sandbox-main`, SHALL belong to the
`hypershell-agents` Konflux application, separate from `hypershell-main`, so an
agent image that fails a Konflux check blocks neither the checks nor the releases
of the services, and the reverse. That application SHALL have its own
Enterprise Contract IntegrationTestScenario and auto-release ReleasePlan. The
managed mapping SHALL promote both runtime components using the existing
`hypershell-main` registry prefix and full Git SHA tags; the move SHALL NOT change
any build or release image path. Release bundles SHALL NOT include agent images
(CLI-REL-02); a `hypershell-main` Snapshot that still lists them SHALL publish
with them excluded. Agent images SHALL NOT create GitHub binary assets.

GitOps consumers SHALL accept historical three-, four- and six-component bundles,
preserve complete inventory, and update only the three service deployments.

## ARI-05 -- code-implementation sandbox template, egress, and sizing

The `code-implementation` agent SHALL run in a sandbox template named
`agent-runtime` that uses the full `hypershell-agent-runtime` image, pinned by
digest and updated by the same flow that pins the
`agent-runtime-slim` template. `.hypershell/agents/code-implementation/agent.yaml`
SHALL set `sandbox_template_id: agent-runtime`, subject to the rollout order below. Every other agent in
`.hypershell/agents` SHALL continue to use `agent-runtime-slim`. The
`SandboxTemplate` and `SandboxPolicy` schema remains owned by
[`data-model.spec.md`](./data-model.spec.md) (`PLAT-DATA-20`); this requirement
fixes the concrete `agent-runtime` template declared under `.hypershell`.

The `agent-runtime` template's `SandboxPolicy` network section SHALL keep the
existing inference (`inference.local:443`, binary `claude`) and GitHub
(`api.github.com:443`, `github.com:443`, binaries `gh`, `git`) egress groups and
SHALL add the following groups, each limited to the single set of binaries that
needs it:

| Group | Hosts | Binaries |
|---|---|---|
| Go modules | `proxy.golang.org:443`, `sum.golang.org:443` | `go` |
| npm packages | `registry.npmjs.org:443` | `node`, `pnpm` |
| buf remote plugins | `buf.build:443`, `api.buf.build:443` | `buf` |

The template SHALL NOT permit general internet egress; a request to any host
outside the declared groups SHALL fail. Where an internal Red Hat proxy for Go
modules or npm packages is available, the template SHOULD prefer it, and the hosts
it uses SHALL be recorded in the template. The repository's `minimumReleaseAge` and
dependency-age checks SHALL still apply to anything fetched through these groups.

The template SHALL declare CPU and memory requests and limits sized for Go builds,
`pnpm install`, Storybook builds, and a local PostgreSQL, starting at 4 CPU and
8Gi and tuned from observed metrics. It SHALL provide writable space for module and
package caches under `/home/agent` or `/tmp`, with cache locations set by
environment (`GOMODCACHE`, `GOCACHE`, and the pnpm store directory).

**Rollout.** The `agent-runtime` template SHALL NOT be assigned to an agent while
its pinned image digest predates the ARI-01 toolchain. The toolchain lands in the
image source first; the first `hypershell-agent-runtime-main` image that the `main`
push pipeline publishes with it is then pinned into the `agent-runtime` template,
and only in that same follow-up change does `code-implementation` switch to
`sandbox_template_id: agent-runtime`. That change pinned
`hypershell-agent-runtime-main@sha256:7f5ab817bbf91c214fe735c63172a124878b6bcf4333fa283ea8f193976b622d`,
built from the toolchain change, and switched `code-implementation`.

The `SandboxTemplate` schema has no field for CPU and memory requests and limits
yet, so the 4 CPU / 8Gi sizing is recorded in the template file until
`PLAT-DATA-20` gains one.

## ARI-06 -- Container-free generation and external-database tests

So the `code-implementation` agent can generate code and run tests without a
container engine, the repository SHALL offer container-free paths that match the
container paths they stand in for:

- `make generate` in `components/api-server` SHALL support a container-free OpenAPI
  generator selection (for example `OPENAPI_GENERATOR=jar`) that runs the same
  generator version with the same arguments and post-processing as
  `components/api-server/Dockerfile.openapi` (delete `go.mod`, `go.sum`, and
  `test/`; `gofmt -w`). A CI job SHALL assert that the container path and the JAR
  path produce byte-identical output. The CI job SHALL use the JAR URL and SHA-256
  from `components/agents/locks/full-tools-amd64.json`, so the job checks the same
  JAR the image bakes.
- The api-server SHALL offer an external-database integration target (for example
  `make test-integration-external-db`) that starts a temporary PostgreSQL with
  `initdb` and `pg_ctl` in a temporary directory, runs the integration tests with
  `DB_FACTORY_MODE=external` and matching database settings, and stops and removes
  the database on every exit.
- The default developer path with a container engine SHALL be unchanged: `make
  generate` and `make test` behave as they do today.

The `code-implementation` agent SHALL use these container-free paths and SHALL
report a missing tool as a blocker only after the documented path also fails.

## ARI-07 -- Sandboxed-agent e2e gate

The `code-implementation` agent's sandbox cannot run Kind or any container-based
end-to-end suite. The agent SHALL NOT run e2e locally and SHALL NOT report e2e as
passing from a run it did not perform. It SHALL push its branch and treat the pull
request's CI e2e jobs as the e2e gate, per
[`e2e-testing.spec.md`](./e2e-testing.spec.md) (`E2E-CORE-51`).

## ARI-08 -- Full image as a Fullsend sandbox

The full `agent-runtime` image SHALL also be a valid Fullsend harness sandbox, so
Fullsend code agents (`.fullsend/harness/*.yaml`, hosted runs and `make
fullsend`) get the ARI-01 toolchain instead of the narrower `fullsend-sandbox`
image. This extends `agent-runtime`; it SHALL NOT add a new image or Konflux
component. The `agent-runtime-slim` image is unchanged.

### Requirement: AGT-IMG-01 -- Full agent-runtime image satisfies the Fullsend sandbox contract

**Verification:** Test -- `components/agents/fullsend-sandbox-contract_test.sh`
checks the image definition and locks; a local image build is inspected for the
runtime checks.

The full image SHALL provide what the Fullsend base policy
(`.fullsend/policies/base.yaml`) and the Fullsend agents need, mirroring
`components/agents/Containerfile.fullsend-sandbox`:

- `supervisor` and `sandbox` users and groups in `/etc/passwd` and `/etc/group`.
  The OpenShell supervisor resolves `run_as_user: sandbox` and `run_as_group:
  sandbox` by name and sets `HOME` from the `sandbox` entry, which SHALL be
  `/sandbox`.
- `/sandbox/.claude.json` with completed onboarding and `/sandbox` workspace
  trust, and `sandbox`-owned `/sandbox/.claude`, `/sandbox/.config`,
  `/sandbox/.cache/go-build` and `/sandbox/go/pkg/mod`.
- `/etc/openshell-tls/ca-bundle.pem`, pointing at the system TLS CA bundle until
  OpenShell injects its proxy CA.
- `tirith` (the Bash `PreToolUse` security-hook binary), `gitleaks`, `fd`,
  `shellcheck`, and the Python `pre-commit`, `gitlint` and `jsonschema` packages
  importable by `/usr/local/bin/python3 -I`.

Each addition SHALL follow ARI-02 and `konflux-enterprise-contract-conformance.spec.md`
(`CICD-ECC-02`): `gitleaks` SHALL be built from the pinned
`components/agents/tools/gitleaks` module through Hermeto; `tirith`, `fd` and
`shellcheck` (prebuilt non-Go binaries) SHALL be SHA-256-locked per architecture
in `components/agents/locks/full-tools-*.json`; the Python packages and their
complete dependency closure SHALL be SHA-256-locked wheels per architecture in
`components/agents/locks/full-python-*.json`, installed by pip with no index, no
dependency resolution and no source build.

The HyperShell platform contract SHALL be unchanged: the image default user stays
`agent` (UID 10001, group 0) with `HOME=/home/agent`, and `/home/agent` and
`/sandbox` stay mode 1777. Because the image environment points Go, Cargo, npm,
pnpm and XDG caches at `/home/agent`, which the Fullsend base policy does not
grant, every Fullsend harness that runs in this image SHALL set those locations
under `/sandbox` in `env.sandbox` (`GOPATH`, `GOMODCACHE`, `GOCACHE`,
`XDG_CACHE_HOME`, `XDG_CONFIG_HOME`, `CARGO_HOME`, `npm_config_cache`,
`npm_config_prefix`, `pnpm_config_store_dir`).

The `agent-runtime` push pipeline SHALL stamp a floating `main` tag on every push
build, and Renovate SHALL keep a `.fullsend/harness/*.yaml` digest pin of
`quay.io/redhat-user-workloads/hcm-eng-prod-tenant/hypershell-main/hypershell-agent-runtime-main`
current from that tag, as it does for `fullsend-sandbox`.

#### Scenario: AGT-IMG-01.01 -- The Fullsend sandbox user resolves with a /sandbox home

- GIVEN the full `agent-runtime` image
- WHEN the Fullsend base policy starts the agent as user and group `sandbox`
- THEN `/etc/passwd` and `/etc/group` SHALL contain `sandbox` and `supervisor` entries
- AND the `sandbox` home SHALL be `/sandbox`, with `/sandbox/.claude.json` and the `/sandbox` cache directories owned by `sandbox`

#### Scenario: AGT-IMG-01.02 -- Fullsend hook and agent tools are present and locked

- GIVEN the full `agent-runtime` image built for amd64 or arm64
- WHEN a Fullsend Bash hook or agent runs `tirith`, `gitleaks`, `fd`, `shellcheck` or `pre-commit`, or runs `python3 -I -c "import jsonschema"`
- THEN each SHALL succeed
- AND each downloaded input SHALL come from a SHA-256-locked entry for that architecture, and `gitleaks` SHALL be built from its pinned tool module

#### Scenario: AGT-IMG-01.03 -- The HyperShell platform user is unaffected

- GIVEN the full `agent-runtime` image
- WHEN it runs with its default user
- THEN the user SHALL be UID 10001, group 0, with `HOME=/home/agent`
- AND `/home/agent` and `/sandbox` SHALL be mode 1777

#### Scenario: AGT-IMG-01.04 -- Fullsend harnesses in this image keep caches under /sandbox

- GIVEN a `.fullsend/harness/*.yaml` that runs in the full `agent-runtime` image
- WHEN the harness is loaded
- THEN its `env.sandbox` SHALL set `GOPATH`, `GOMODCACHE`, `GOCACHE`, `XDG_CACHE_HOME`, `XDG_CONFIG_HOME`, `CARGO_HOME`, `npm_config_cache`, `npm_config_prefix` and `pnpm_config_store_dir` under `/sandbox`

**Rollout.** The harness image switch is a follow-up. A digest that contains this
contract exists only after the `main` push pipeline builds it, so
`code-implementation` and `update-openshell` keep the `fullsend-sandbox` image
until a follow-up change repins their `image:` to
`quay.io/redhat-user-workloads/hcm-eng-prod-tenant/hypershell-main/hypershell-agent-runtime-main@<digest>`,
where `<digest>` is the first `main`-tagged index built with this contract.
Renovate keeps the pin current after that.
