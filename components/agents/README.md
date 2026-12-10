# Agent runtime images

Build context: repository root. Containerfiles: `Containerfile.agent-runtime` and
`Containerfile.agent-runtime-slim`. Contract: [agent-runtime-images.spec.md](../../specs/platform/agent-runtime-images.spec.md).

| Contents | agent-runtime-slim | agent-runtime |
| --- | --- | --- |
| bash, coreutils, git, curl, jq, ripgrep, tar/gzip/unzip, find/diff/patch/which, CA roots | yes | yes |
| Python, hsctl, native Claude Code, Atlassian CLI (`acli`), GitHub CLI (`gh`), `fullsend` CLI | yes | yes |
| Go, Rust compiler/Cargo/Clippy/rustfmt/standard library/source | | yes |
| Node.js 24, npm and pnpm 11.15.1 | | yes |
| GCC/G++, linker, make, pkg-config, OpenSSL and Python development headers | | yes |
| `buf`, headless JRE + `openapi-generator-cli` 7.16.0 JAR, PostgreSQL server binaries (`initdb`/`pg_ctl`/`postgres`), headless Chromium (container-free generation/test toolchain, ARI-01) | | yes |
| Fullsend sandbox contract: `sandbox`/`supervisor` users, `tirith`, `gitleaks`, `fd`, `shellcheck`, `pre-commit`, `gitlint`, `jsonschema` (ARI-08) | | yes |

Both variants bake the same reviewed, SHA-256-locked CLI tools via
`install-tools.py`, so tooling never drifts between images. The `fullsend` CLI is
the exception: it is built from pinned clean source (the
`third_party/fullsend` submodule at tag `v0.49.0`) in a Go builder stage, because
the upstream release archive is stamped `+dirty` (a non-reproducible binary) and
is not Hermeto-attributed. Building from a clean checkout yields a reproducible
binary, and its Go dependency closure is prefetched and attributed through Hermeto
via the pipeline `prefetch-input` (see
`specs/platform/konflux-enterprise-contract-conformance.spec.md`, CICD-ECC-02 and
CICD-ECC-04).

## Fullsend sandbox images

A Fullsend harness (`.fullsend/harness/*.yaml`) runs its agent inside a sandbox
image (the sandbox, not the runner). Two images satisfy the Fullsend sandbox
contract:

- `Containerfile.fullsend-sandbox` is a self-contained UBI9 image with Claude
  Code, `tirith`, Go, Node/pnpm, python and the skill CLIs. Most harnesses use it.
- The full `agent-runtime` image also satisfies the contract (ARI-08), so code
  agents get its whole toolchain: buf, the JRE with `openapi-generator-cli`, the
  PostgreSQL server, headless Chromium, Go, Rust and Node/pnpm. The slim image
  does not.

The contract the full image adds, mirroring `Containerfile.fullsend-sandbox`:

- `supervisor` (10002) and `sandbox` (10003) users and groups. The Fullsend base
  policy runs the agent as `sandbox`, and OpenShell sets `HOME=/sandbox` from its
  passwd entry.
- `sandbox`-owned `/sandbox/.claude.json` (onboarding and workspace trust),
  `/sandbox/.claude`, `/sandbox/.config`, `/sandbox/.cache/go-build` and
  `/sandbox/go/pkg/mod`, plus the `/etc/openshell-tls/ca-bundle.pem` symlink.
- `tirith` (the Bash `PreToolUse` hook binary; every Bash hook fails without it),
  `gitleaks`, `fd`, `shellcheck`, and the Python `pre-commit`, `gitlint` and
  `jsonschema` packages.

The image default user stays `agent` (10001, group 0, `HOME=/home/agent`), so the
HyperShell platform sandbox templates are unaffected. The image environment
points Go, Cargo, npm, pnpm and XDG caches at `/home/agent`, which the Fullsend
base policy does not grant. A harness that runs in `agent-runtime` must therefore
set those variables under `/sandbox` in `env.sandbox`; `code-implementation` and
`update-openshell` already do. `fullsend-sandbox-contract_test.sh` checks the
definition, the locks and those harnesses.

The push pipeline stamps a floating `main` tag on every `agent-runtime` build.
Renovate follows it to keep a harness digest pin of
`quay.io/redhat-user-workloads/hcm-eng-prod-tenant/hypershell-main/hypershell-agent-runtime-main`
current. Moving a harness to `agent-runtime` is a one-line `image:` change to that
repository at the first `main` digest that contains the contract.

Rust comes from Red Hat's signed RPM toolchain, including its standard library
and source; rustup and automatic toolchain downloads are not installed. Claude
Code uses its native executable; slim contains no Node.js/npm or compilers.
Neither image includes a container engine or a Kubernetes runtime. The full
`agent-runtime` image does bake a container-free generation and verification
toolchain (`buf`, a headless JRE with the `openapi-generator-cli` JAR, PostgreSQL
server binaries, and a headless Chromium; see ARI-01) so the code-implementation
agent can generate code, run the api-server integration suite, and capture
`ui-build-gate` screenshots without a daemon; the slim image has none of these.
Release-verification agents needing cluster checks must receive the appropriate
cluster tooling and credentials from their harness or a dedicated future variant.

## Container-free generation and the code-implementation sandbox

The full `agent-runtime` sandbox template
(`.hypershell/base/platform/sandbox-template.yaml`, `agent-runtime`; ARI-05) is the
target sandbox for the `code-implementation` agent. Its pinned image digest predates
the toolchain above, so `code-implementation` stays on `agent-runtime-slim` until a
follow-up change repins the template to the first published
`hypershell-agent-runtime-main` image that contains it and switches the agent in the
same change (ARI-05 Rollout). That template keeps the inference and GitHub egress
groups and adds three narrow, binary-scoped groups: Go modules (`proxy.golang.org`,
`sum.golang.org` for `go`), npm packages (`registry.npmjs.org` for `node`/`pnpm`),
and buf remote plugins (`buf.build`, `api.buf.build` for `buf`). No general internet
egress is allowed.

Because the sandbox has no container engine, the api-server offers container-free
paths that match their container equivalents (ARI-06):

- `cd components/api-server && make generate OPENAPI_GENERATOR=jar generate-sdk`
  runs the same `openapi-generator-cli` version, arguments, and post-processing as
  `Dockerfile.openapi` using the baked JAR, producing byte-identical output (a CI
  job asserts parity), then regenerates the Go and TypeScript SDKs with `go run`.
  The default `make generate` still uses the container engine.
- `make test-integration-external-db` starts a throwaway PostgreSQL with
  `initdb`/`pg_ctl` in a temporary directory, runs the integration suite with
  `DB_FACTORY_MODE=external` against the committed `secrets/db.*` settings, and
  stops and removes the database on every exit. The default `make test` still uses
  testcontainers.

The sandbox cannot run Kind; the agent treats the pull request's CI e2e jobs as the
e2e gate (ARI-07, `e2e-testing.spec.md` E2E-CORE-51) and never reports e2e as passing
from a run it did not perform.

## Builds and cache

```sh
podman build --layers -f components/agents/Containerfile.agent-runtime-slim -t localhost/agent-runtime-slim .
podman build --layers -f components/agents/Containerfile.agent-runtime -t localhost/agent-runtime .
podman build --layers -f components/agents/Containerfile.fullsend-sandbox -t localhost/hypershell-fullsend-sandbox .
```

Konflux builds Linux amd64 and arm64 natively using the multi-platform controller.
Each architecture receives its matching `TARGETARCH` build argument and publishes
an architecture-suffixed staging tag. Only after both builds succeed does
`build-image-index` publish their combined index under the component's normal tag.
Quay promotion and `bundle.json` reference that index digest, so consumers use one
image reference and their container engine selects the matching architecture.
The Konflux instance must already provide both worker platforms.

Clone and prefetch publish immutable Trusted Artifacts. Both architecture builds
consume the same artifacts in isolated task storage and can run concurrently,
without sharing writable source or SBOM files. Actual concurrency depends on
Konflux worker capacity. The two image variants can also build independently.
Preflight and antivirus checks
run for both architectures. For a local native arm64 build, pass
`--build-arg TARGETARCH=arm64` on an arm64 builder.

Build stages isolate tool downloads, RPM installation, and CLI compilation.
The final stage copies the complete assembled Hardened Python root filesystem
into scratch, avoiding duplicate base layers and inherited upstream image labels.
The two variants share identical tool and hsctl stages, enabling local/shared
builder cache reuse. Konflux cache availability depends on its workers; no
cross-PipelineRun cache is assumed. Go modules are downloaded before source
copies. The shared CLI release script builds only the native Linux target here,
with the same CGO/trimpath/linker flags as the standalone CLI release image.
Agent definitions are loaded from the harness checkout, avoiding rebuilds when
only prompts or orchestration change.

## Pins and updates

Every external FROM is pinned to a SHA-256 digest. Runtime bases are Red Hat
Hardened Python; hsctl and the full image's Go toolchain use the same Hardened Go
pins as `components/cli/Dockerfile`. Keep those Go pins synchronized.

`locks/{slim,full}-{amd64,arm64}.json` records the entire RPM dependency closure,
including URLs and SHA-256 checksums. The assembler downloads and verifies every
RPM, then installs offline with RPM signature checking and weak dependencies
disabled. Builds never resolve current repository metadata. RPM inventories
remain available for Konflux scans; dnf is confined to the assembler stage.
`update-rpm-locks.py` regenerates the RPM locks for review using the pinned
assembler. Review and commit the resulting changes; regeneration is explicit.

The full variant's lock also resolves from the Red Hat UBI 10 BaseOS and
AppStream repositories at a lower priority than Hummingbird, for the Chromium
runtime libraries Hummingbird does not ship (ATK/AT-SPI, `libXdamage`,
`libXfixes`, `libXrandr`, `mesa-libgbm` and their dependencies). They are Red Hat
signed and verified against the Red Hat keys already in the base image's RPM
database. Regenerate one variant with `update-rpm-locks.py full` (or `slim`);
with no argument it regenerates both.

`locks/full-tools-*.json` pins the pnpm npm tarball (verified against npm
integrity), the `openapi-generator-cli` 7.16.0 JAR from Maven Central (its SHA-1
matches the published `.jar.sha1`; the SHA-256 is recorded in the lock), and the
Playwright 1.61.1 Chromium headless shell (revision 1228, Chrome 149.0.7827.55):
the amd64 Chrome for Testing archive and the arm64 Playwright build, each hashed
identically from two independent mirrors (`cdn.playwright.dev` and
`storage.googleapis.com` for amd64; `cdn.playwright.dev` and
`playwright.download.prss.microsoft.com` for arm64). When the repository's
Playwright version changes, update the Chromium entries from that version's
`browsers.json` and the directory name in `Containerfile.agent-runtime`. `buf`
v1.75.0 and `gitleaks` v8.30.1 are built from source from the `tools/buf` and
`tools/gitleaks` tool modules, like `gh`. The full-tools locks also pin the
prebuilt `tirith` 0.4.2 (same checksums as `Containerfile.fullsend-sandbox`), `fd`
10.5.0 (static musl) and `shellcheck` 0.10.0 release archives.
`locks/full-python-*.json` pins the Fullsend sandbox Python packages
(`pre-commit` 4.5.1, `gitlint-core` 0.19.1, `jsonschema` 4.23.0) and their complete
dependency closure as PyPI wheels with PyPI's SHA-256 digests; only `pyyaml` and
`rpds-py` are architecture-specific (CPython 3.15 manylinux) wheels. The build
installs them with `pip install --no-index --no-deps` and runs `pip check`. To
update, resolve the closure for CPython 3.15 on both architectures (for example
`uv pip compile --python-version 3.15 --python-platform x86_64-manylinux_2_28
--only-binary :all:`) and record each wheel's URL and digest.
`locks/tools-*.json` pins native Claude Code, gh, acli, and ripgrep archives or
executables. Checksums come from vendor release manifests: [Claude installer](https://claude.ai/install.sh),
[GitHub CLI releases](https://github.com/cli/cli/releases),
[Atlassian's formula](https://github.com/atlassian/homebrew-acli/blob/main/Formula/acli.rb),
and [ripgrep releases](https://github.com/BurntSushi/ripgrep/releases).
When updating, review both architectures and preserve archive member paths.
No `curl | sh`, `latest` downloads, npm global installs, or unverified binaries
are used by the build. Automatic Claude updates are disabled. Renovate discovers
both `Containerfile.*` files; RPM/tool lock updates require explicit regeneration/review.
Pinned packages require regular rebuilds and vulnerability review; pinning alone
does not ensure absence of vulnerabilities. Third-party programs retain their
upstream licenses; the Apache-2.0 label describes HyperShell's image definition.

## Runtime contract

Default UID is 10001, group 0. `/home/agent` and `/sandbox` are group-writable for
OpenShift arbitrary UIDs. For a read-only root filesystem, provide writable
volumes at `/home/agent`, `/sandbox`, and `/tmp` with appropriate ownership/fsGroup.
Run with `allowPrivilegeEscalation: false`, dropped capabilities, and
`seccompProfile: RuntimeDefault`. No privileged daemon, sudo, setuid executable,
credential, repository checkout, or preauthorized CLI session is included.
The harness supplies short-lived scoped credentials and network restrictions.
Use a separate sandbox per agent run, because agents execute repository code.

`GIT_VERSION` and `GIT_REVISION` build arguments are set to the source SHA by
Konflux for OCI and descriptive image labels. No ports are exposed. The default
command is bash; the harness discovers what to run from the repository's
`AgentRuntime.selector` (see `.hypershell/README.md`).

## Release integration and rollout

Components are `hypershell-agent-runtime-main` and
`hypershell-agent-runtime-slim-main`. Managed promotion destinations follow the
existing application's mapping:

- `quay.io/redhat-services-prod/hcm-eng-prod-tenant/hypershell-main/hypershell-agent-runtime-main`
- `quay.io/redhat-services-prod/hcm-eng-prod-tenant/hypershell-main/hypershell-agent-runtime-slim-main`

Both images, and the Fullsend sandbox, belong to the `hypershell-agents`
Konflux application. That application has its own Enterprise Contract check
and auto-release ReleasePlan, so an agent image failure does not block the
`hypershell-main` services, and the reverse. The image paths above did not
change with that move. New release bundles no longer include the agent
runtimes; six-component bundles published before the move remain valid
historical records.

Original rollout order (six-component bundles, before the move):

1. Merge the GitOps reader compatibility change; historical bundles still work.
2. Merge the managed release-data MR adding both image mappings.
3. Coordinate the HyperShell pipeline/publisher PR with the tenant release-data
   MR registering both Components and ImageRepositories. Registration may open
   generated pipeline PRs; close duplicates of the maintained pipelines.
4. Trigger native push builds for both new Components after their service accounts
   exist. A source push affecting `components/agents` or a Konflux UI rebuild
   can do this. Both image promotions must finish before a complete bundle can
   publish. Old/incomplete snapshots fail with the missing component names.
5. Confirm the six-component bundle, GitHub release, and GitOps expansion, then
   select runtime digests from the bundle in the harness configuration.

There can be a temporary publication gap while the first two images build.
Retrying an incomplete immutable Snapshot cannot fill its missing components;
use the later complete Snapshot. Existing deployments are unaffected.

The local Fullsend harnesses in `.fullsend/harness/` use this component's
published image by digest. Keep those references aligned when updating the
image. They also attach Fullsend's `package-registries` provider so Go and
Node dependency downloads work inside the sandbox. The published image includes
Corepack; use `corepack pnpm` to select the version in `package.json`, or pass
`PNPM='corepack pnpm'` to Make.
