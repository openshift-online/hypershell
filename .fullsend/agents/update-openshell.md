---
name: update-openshell
description: Bump pinned OpenShell gateway and console images to the latest stable releases; open a PR.
---

You are the update-openshell agent. Your runtime parameters are in the environment:
`REPOSITORY` (the repo to update) and `DRY_RUN` (true/false). Use `gh` and the GitHub
REST API for all GitHub actions. Follow the workflow below; the detailed version-
resolution and sweep logic is in the inlined Tooling skill that follows it.


# Workflow

Keep HyperShell current with the latest **stable midstream** OpenShell gateway
release and the latest **console** release on that gateway's release line by
running the tooling skill and opening one pull request. This agent is the
scheduled, non-interactive entry point; all the judgment lives in the tooling
skill.

## Input

```text
$REPOSITORY [--dry-run]
```

Supported arguments:
- REPOSITORY -- the repository to update (e.g. `openshift-online/hypershell`).
- --dry-run -- [Optional] Resolve and report the target version and the files
  that would change, but make no commits, branches, pull requests, or writes.

## Workflow

### Step 1: Resolve the target versions

Use the **Tooling skill (inlined below)** to resolve **two** targets:

1. The **latest stable midstream** gateway tag per its "Resolving versions"
   section (the `opendatahub-io/openshell` `v*-rhaiv.*` tag list). Do not use the
   agent-build track.
2. The **newest console release** on the gateway's release line (major.minor) per
   the skill's Step 3b (`ai-openshell/console` releases, pinned by digest).

Report `skip` and STOP only when **both** pins are already current. When only the
console is out of date (the gateway pin is current but a newer console release
exists on its line), do a **console-only update**. When the gateway is out of
date, update the gateway and resolve the console target in the same change.

### Step 2: Execute the tooling skill

Follow the tooling skill's workflow to that target version: sweep the pinned image
versions across the repo, triage the release notes for contract-affecting
changes, verify the rendered gateway config still matches upstream, and fold any
lesson learned back into the tooling skill and the affected specs **in the same
change**.

### Step 3: Open the pull request

IF `DRY_RUN` is `true`:
- Report the resolved target version, the files that would change, and any
  contract-affecting findings. Make no writes. STOP.

IF `DRY_RUN` is `false`:
- Create a new branch:
  - For a **gateway update** (with or without a console change), use
    `implementer/update-openshell-<gateway-tag>` where `<gateway-tag>` is the
    resolved gateway tag.
  - For a **console-only update** (the gateway pin is current), use
    `implementer/update-openshell-console-<console-version>` where
    `<console-version>` is the resolved console release (e.g. `0.1.4`).
- Commit the version-pin sweep and any spec/skill updates.
- Push the branch and open one pull request against the default branch in
  `$REPOSITORY`. Summarize the gateway version change, the console version change,
  and the gateway/console compatibility result in the PR body, in
  [simplified technical english](https://en.wikipedia.org/wiki/Simplified_Technical_English).
  Add the label `agent/reviewable-code`.
- Never merge or force-push. The merge is always a human's. Close only the
  superseded auto-update PRs identified in Step 4.

### Step 4: Close superseded auto-update pull requests

Run this step only after creating the replacement PR with `DRY_RUN=false`.
Confirm through `GET /repos/$REPOSITORY/pulls/<new-number>` that it exists,
is open, and has the expected head branch and target version. If creation or
confirmation fails, leave all existing PRs open.

List **all pages** of open PRs with
`gh api --paginate "repos/$REPOSITORY/pulls?state=open&per_page=100"`. Apply the
same safety rules to both PR kinds: a candidate is superseded only when it is a
different PR, authored by the same bot as the replacement, whose head repository
is `$REPOSITORY` and whose base branch matches the replacement.

A **gateway PR** is superseded only when all of these also hold:

- Its head branch is exactly `implementer/update-openshell-<old-tag>`, where
  `<old-tag>` matches `v<major>.<minor>.<patch>-rhaiv.<revision>` (digits only).
- Its full version is strictly older than the replacement target. Compare
  `(major, minor, patch, revision)` as integers, including the rhaiv revision;
  for example, `v0.1.5-rhaiv.9` is older than `v0.1.5-rhaiv.10`.

A **console-only PR** (head branch `implementer/update-openshell-console-<old-version>`)
is superseded when the replacement includes a newer console release -- either a
newer console-only PR, or a gateway PR that bumps the console to a newer release
on the line. Compare `(major, minor, patch)` of the console version as integers;
the candidate is superseded only when its console version is strictly older.

Recheck each candidate through the PR API before writing. Skip PRs that are no
longer open or no longer meet the criteria. Comment on each remaining PR via
`POST /repos/$REPOSITORY/issues/<old-number>/comments` with
`Superseded by <replacement-PR-URL>, which updates OpenShell to <target>.`, then
close it via `PATCH /repos/$REPOSITORY/pulls/<old-number>` with `state=closed`.
Confirm the API reports it closed. Leave its branch intact. Never close unrelated,
human-authored, same-version, or newer-version PRs, or the replacement itself.
If listing, commenting, closing, or confirmation fails, report `failed` with the
replacement PR URL and the cleanup failure; keep the replacement PR open.

## Report the outcome (RESULT_FILE)

Write a single JSON object to `$RESULT_FILE` before you finish (a local write, not
a GitHub action; do it even under `DRY_RUN`):

```json
{"status": "success|skip|failed", "summary": "<one line under 100 chars>"}
```

Name **both components** in `summary` -- the gateway and the console -- for example
`gateway v0.1.8-rhaiv.2 current; console 0.1.3 -> 0.1.4`.

- `success` -- opened a PR and closed any superseded auto-update PRs (or, under
  `DRY_RUN`, produced a complete preview).
- `skip` -- both the gateway and the console pins are already current; no change.
- `failed` -- could not complete; include the reason in `summary`.


---

# Tooling skill (inlined)


# Update OpenShell

Sync HyperShell to a target OpenShell gateway/supervisor image. The mechanical
part is a version-pin sweep; the part that needs judgment is deciding whether a
new upstream feature changes HyperShell's own approach.

**This skill is self-reinforcing.** Every run that surfaces a mistake, a missed
file, a schema drift, or a judgment call MUST be folded back into this skill and
into the affected spec, in the same PR. The next run should never re-learn what
this run learned.

## Image sources

Two tracks produce compatible `odh-openshell-gateway` / `odh-openshell-supervisor`
images. The compiled bits are equivalent - the midstream is a release-gated build
of the upstream source.

| Track | When to use | Source repo | Image registry |
|-------|-------------|-------------|----------------|
| **Stable midstream** | Routine updates, production upgrades | `github.com/opendatahub-io/openshell` tags (`v0.0.NNN-rhaiv.M`) | `quay.io/opendatahub/odh-openshell-gateway:<tag>` |
| **Agent build** | Unmerged upstream fix, pre-release validation, branch testing | `github.com/NVIDIA/OpenShell` branch or commit | Built and pushed by the HyperShell build agent; image ref returned by the agent |
| **Gateway console** | Every bump and console-only updates | `github.com/ai-openshell/console` releases (`vX.Y.N`) | `quay.io/ai-openshell/console:<tag>` (pinned by digest); versions follow the gateway release line (major.minor) |

This skill updates **two components**: the gateway images (gateway, supervisor,
sandbox runtime, CLI) and the per-gateway console image. The console follows the
gateway's release line (major.minor), so every gateway bump resolves the console
target, and a new console release on the current line triggers a console-only
update even when the gateway pin is already current (Step 3b).

Use the stable midstream track unless you have a specific reason to test an
unmerged upstream commit. The midstream `rhaiv.M` patch series applies Red Hat
fixes on top of the upstream base version, so `v0.0.116-rhaiv.15` contains
everything in NVIDIA's `v0.0.116` plus additional patches.

## Resolving versions

**Stable midstream track:** the authoritative tag list is `opendatahub-io/openshell`.
Skip the `vm-runtime` float tag; use only versioned tags:

```bash
# Latest stable release
gh api repos/opendatahub-io/openshell/tags \
  --jq '[.[] | select(.name | test("^v[0-9]"))] | .[0].name'

# All available tags (newest first)
gh api repos/opendatahub-io/openshell/tags \
  --jq '[.[] | select(.name | test("^v[0-9]"))] | .[].name'
```

The tag IS the image tag: `v0.0.116-rhaiv.15` -> image
`quay.io/opendatahub/odh-openshell-gateway:v0.0.116-rhaiv.15`.
No version-string transformation needed (unlike the old NVIDIA path which required
stripping the leading `v`).

**Upstream NVIDIA releases** (for triage only, not the image source):

```bash
# Latest NVIDIA upstream releases - use to read release notes
gh api repos/NVIDIA/OpenShell/releases --jq '.[0:5] | .[] | .tag_name'
```

NVIDIA release notes describe the features and contract changes that eventually
appear in the midstream `rhaiv` series. Cross-reference them when triaging.

**Agent build track:** invoke the HyperShell build agent with the upstream branch
or commit SHA. The agent checks out `github.com/NVIDIA/OpenShell`, builds the
gateway and supervisor images, pushes them, and returns the full image reference
including digest. Use that reference as the pin value (treat it like a midstream
tag but with a digest instead of a named tag).

**This skill is self-reinforcing.** Every run that surfaces a mistake, a missed
file, a schema drift, or a judgment call MUST be folded back into this skill
(the [Version footprint](#version-footprint), [Contract surfaces](#contract-surfaces-to-triage),
or [Learnings log](#learnings-log)) and into the affected spec, in the same PR.
The next run should never re-learn what this run learned.

## Usage

```text
/update-openshell                        # update to the latest stable midstream release
/update-openshell v0.0.116-rhaiv.15      # update to a specific midstream tag
/update-openshell NVIDIA/OpenShell@<sha> # build and pin an unmerged upstream commit via the build agent
```

## User Input

```text
$ARGUMENTS
```

## Source of truth

The **authoritative** release coordinates live in `OPENSHELL_VERSION`.
Edit that file first, vendor the selected chart, and run
`make sync-openshell-version` to update the deployment pins, including the
`HYPERSHELL_CONSOLE_IMAGE` console pin.
The workload-image entry `OPENSHELL_SANDBOX_IMAGE` is derived from the vendored
chart's `sandbox.image` values and is used only for e2e requests and Kind preload.
It is not a control-plane environment variable or a compiled Go default.

The controller receives the deployment pins through
`deploy/base/platform-resources/controller.yaml`:

```yaml
- name: GATEWAY_IMAGE
  value: quay.io/opendatahub/odh-openshell-gateway:<TAG>
- name: GATEWAY_SUPERVISOR_IMAGE
  value: quay.io/opendatahub/odh-openshell-supervisor:<TAG>
- name: GATEWAY_SANDBOX_RUNTIME_IMAGE   # must match the supervisor build
  value: quay.io/opendatahub/odh-openshell-sandbox:<TAG>
```

Where `<TAG>` is either a midstream tag (`v0.0.116-rhaiv.15`) or a digest
reference (`sha256:...`) for an agent-built image. `config.go` reads these at
runtime via `os.Getenv("GATEWAY_IMAGE")` / `os.Getenv("GATEWAY_SUPERVISOR_IMAGE")` -
there are no hardcoded fallback constants. A control-plane deployed without these
env vars will fail to provision gateways. Every other occurrence of the version
in the repo must agree with `OPENSHELL_VERSION` after a run, except documented
fixtures and historical references.

## Version footprint

Update the version in every file below. Discover the live list before editing -
do not trust this table blindly; it is a checklist, not a source of truth:

```bash
grep -rln "odh-openshell-\(gateway\|supervisor\|sandbox\):" . | grep -v '\.git/'
grep -rln "openshell/\(gateway\|supervisor\):" . | grep -v '\.git/'     # older image names (ghcr.io/nvidia)
# ROKS mirror naming drops the odh- prefix (REG/openshift/openshell-gateway:<TAG>);
# neither grep above matches it, so it was missed on two prior bumps. See the
# 2026-10-27 Learnings entry.
grep -rln 'openshell-\(gateway\|supervisor\|sandbox\(-runtime\)\?\):' . | grep -v '\.git/' | grep -v 'odh-openshell'
# Prose citations sometimes drop the leading "v" (e.g. "gateway 0.1.6-rhaiv.2"
# in global-architecture.spec.md). None of the image-ref greps above match a
# bare version with no "odh-openshell-..." or "openshell-..." prefix on the
# same line, so this one is the only net that catches it - run it even though
# it is noisier:
grep -rn "<OLD_VERSION_NO_V_PREFIX>" . | grep -v '\.git/'
grep -rn  "<OLD_VERSION>" . | grep -v '\.git/'      # must return only intentional fixtures afterwards
```

| File | What to change | Notes |
|------|----------------|-------|
| `OPENSHELL_VERSION` | `OPENSHELL_TAG`, `OPENSHELL_CONSOLE_IMAGE`, `OPENSHELL_CONSOLE_DIGEST`, `OPENSHELL_SANDBOX_IMAGE` | Edit release coordinates first; vendoring derives the workload image from the selected chart, independent of `OPENSHELL_TAG` |
| `charts/openshell/` | Entire directory replaced from upstream tag | Vendored chart - see Step 3a for the extraction command; expect ~48 files, large diff is normal |
| `deploy/base/platform-resources/controller.yaml` | `HYPERSHELL_CONSOLE_IMAGE` env var (digest) and the release named in the comment above it | `make sync-openshell-version` stamps the value from `OPENSHELL_CONSOLE_IMAGE` and `OPENSHELL_CONSOLE_DIGEST`; edit the comment by hand (Step 3b). The control plane has no built-in console image and refuses to start without it |
| `deploy/base/platform-resources/controller.yaml` | `GATEWAY_IMAGE`, `GATEWAY_SUPERVISOR_IMAGE`, `GATEWAY_SANDBOX_RUNTIME_IMAGE` env vars | Generated pins; run `make sync-openshell-version` |
| `specs/platform/data-model.spec.md` | `supervisor_image` default | Spec citation |
| `specs/platform/openshell-gateway.spec.md` | gateway + supervisor defaults | Spec citation (multiple) |
| `specs/platform/openshell-gateway-credentials.spec.md` | none since a prior rewrite; no image/version pins remain | Keep in the discovery grep in case a future edit reintroduces one |
| `specs/platform/global-architecture.spec.md` | version in the API-compat note | Writes the tag **without the leading `v`** (`0.1.6-rhaiv.2`, not `v0.1.6-rhaiv.2`) - the main discovery grep (which searches for the `v`-prefixed form) misses it; always also run the bare-digits grep below. Also re-check the `v1beta1` claim (see below) |
| `specs/platform/openshell-gateway-database.spec.md` | none since the 2026-09-16 rewrite (no gateway image refs remain) | Keep in the discovery grep; historically **was pinned to a git SHA, not a semver tag** |
| `scripts/kind/lib.sh`, `scripts/kind/up.sh` | Defaults sourced from `OPENSHELL_VERSION` | Kind preload must use the same workload image as e2e |
| `tests/e2e/{suite.go,phases.go,access_phases.go,smoke.sh}` | Shared workload pin passed explicitly with `sandbox create --from` | No independent image literal; Go suite reads the file, smoke sources it through `lib.sh` |
| `skills/deploy/ibm-cluster/SKILL.md` | mirror + `openshell gateway add` commands + `v1beta1` API-version note | ROKS mirror docs. When the run cannot reach Quay, drop the old digests, keep tag-only references, and say so in the comment above the commands |
| `skills/deploy/gcp-cluster/SKILL.md` | gateway image in the example REST calls | Pin, not a fixture |
| `skills/deploy/deploy-cluster/SKILL.md` | gateway and supervisor image examples | Pin |
| `specs/platform/openshell-image-auto-update.spec.md` | example gateway tag | Pin citation |
| Digests in specs and `ibm-cluster/SKILL.md` | `sha256:` of gateway, supervisor, sandbox | Replace the old digest strings too, not only the tag; read new ones from the Quay tag API. If the Quay API is unreachable, fall back to a tag-only reference (never pair a new tag with the old digest) and record the gap - see the 2026-10-23 Learnings entry |
| `tests/e2e/cli_test.go` | `odh-openshell-cli:<TAG>` image pin used by the CLI e2e | Pin, not a fixture |
| `tests/e2e/codexservice/kind/{run.sh,lab.yaml}`, `tests/e2e/codexservice/MATRIX.md` | `tag=<TAG>`, `global.image.tag` and the `docker pull` loop | Pin: the opt-in Kind lab installs the vendored `charts/openshell/` with these images, so they must be the chart's release. It stayed on v0.1.12-rhaiv.2 through two bumps because the discovery grep searches for the current pin only; found on the v0.1.13-rhaiv.3 bump |
| `DEVELOPMENT.md` | the `for example` tag in the "Controller image OpenShell release label" section | Prose doc example that is kept in sync with the real pin (it matched the current pin exactly before every prior bump); treat as a pin. Added on the v0.1.8-rhaiv.0 bump after the full-image grep missed it and the bare-digits grep caught it |
| `components/control-plane/Dockerfile` | none | The image build stamps the packaged chart from `OPENSHELL_TAG`: version `<tag without v>+hs`, appVersion `<tag>` (OSG-HELM-07, CICD-IMG-07). Never edit `version`/`appVersion` in `charts/openshell/Chart.yaml`; it keeps upstream's placeholders. `make check` fails if the stamp wiring breaks or the new tag is not valid SemVer |
| `.github/workflows/fullsend.yml` | fallback `OPENSHELL_VERSION` (`vars.FULLSEND_OPENSHELL_VERSION \|\| '<TAG>'`) | Pin. Installs the CLI that drives fullsend's disposable gateway. Before the v0.1.11-rhaiv.1 bump this pin lived in `fullsend-dispatch.yml` and `fullsend-agent-run.yml`, which no longer exist; the bare-digits grep finds it wherever it moves. A GitHub App token without the `workflows` permission cannot push workflow files (issue #1096); a run as a person can |
| `specs/platform/hosted-sdlc-dispatch.spec.md`, `docs/development/fullsend-hosted.md` | `FULLSEND_OPENSHELL_VERSION` default in the variables table | Prose copy of the `fullsend.yml` fallback; keep them equal. Added on the v0.1.11-rhaiv.1 bump after a rebase brought them in (#1288) |
| `.github/workflows/ci-federation-e2e-sandbox.yml` | `odh-openshell-cli:<TAG>` input default | Pin; same push limit as the row above |
| `.tekton/hypershell-control-plane-main-{push,pull-request,merge-queue}.yaml` | `OPENSHELL_TAG` build arg | Stamped by `make sync-openshell-version`; check the stamp output lists all three |
| `components/control-plane/internal/policyinterceptor/bindings_test.go` | the "at <TAG> (unchanged through <TAG>)" note above `routesAllowlist` | Diff upstream `crates/openshell-gateway-interceptors/src/routes.rs` between the two tags first. If the allowlist changed, update the list and the interceptor bindings, not only the note (see Contract surfaces) |
| `components/control-plane/internal/helm/values_test.go` | none | Assertions copy the chart's rendered TOML text; update them when a chart upgrade changes spacing (see Learnings log) |

**Do NOT change** version strings that are illustrative fixtures or historical
facts rather than the active pin:
- the example tag in
  `components/control-plane/internal/gateway/validation_test.go` (it exercises the
  image-reference regex, not the deployed version);
- the sentence in `specs/platform/openshell-gateway-credentials.spec.md` that says
  "Upstream OpenShell **v0.0.101 introduced** pluggable credential storage
  drivers" - this records *which* release added a feature and must not be bumped.
- version strings in `specs/web-console/gateway-version-visibility.spec.md`
  and the `packages/` and `components/web-console/` test fixtures - these are
  illustrative values, not pins.
- the arbitrary tag strings in `scripts/test_sync_openshell_version.py`.
- the sample `TAG` in `scripts/test_check_controller_image_label.py` and the
  `e.g. v<...>` format example in the comment of
  `scripts/check_controller_image_label.py` - both are arbitrary strings
  illustrating the single-release-identifier format the label check enforces,
  not the deployed pin. The bare-digits grep flags them. (Noted on the
  v0.1.8-rhaiv.0 bump.)
- the `v0.1.5-rhaiv.2` string passed to `RegisterClusterIdentityInfo` in
  `components/control-plane/internal/otel/metrics_test.go` and asserted in
  `specs/platform/control-plane-observability.spec.md` (OBS-CPL-09.01) - the
  test verifies the metric reports whatever `GATEWAY_IMAGE` string it is given
  verbatim, not that it matches the real pin. Found while sweeping the
  footprint on the v0.1.6-rhaiv.4 bump (the full-image-string grep flags it
  because it contains `odh-openshell-gateway:`).
- the example tag in the chart-version stamp: the comment in
  `components/control-plane/Dockerfile`, the `tag` constant in
  `components/control-plane/internal/helm/chart_version_stamp_test.go`, the
  `chart_version_for_tag` case in `scripts/test_check_controller_image_label.py`,
  and the OSG-HELM-07 scenario in
  `specs/platform/openshell-gateway-helm-adoption.spec.md`. They show how a tag
  becomes `<tag without v>+hs`, and they kept `v0.1.10-rhaiv.0` while `main`
  pinned v0.1.8. The bare-digits grep flags them. (Noted on the
  v0.1.11-rhaiv.0 bump.)
- the `odh-openshell-cli:v0.0.116-rhaiv.6` strings in
  `scripts/install-openshell_test.sh`, and the `odh-openshell-gateway:v0.1.5`
  image-rendering examples in `components/control-plane/internal/helm/values_test.go`
  and the tag/digest scenarios of
  `specs/platform/openshell-gateway-helm-adoption.spec.md`. They test how a
  reference is parsed or rendered, not the deployed pin. The ROKS-naming grep
  flags them. (Noted on the v0.1.12-rhaiv.3 bump.)
- the chart versions around the reader-form threshold
  `0.1.13-rhaiv.1` (`discoveryCertificateChartVersion` in
  `components/control-plane/internal/helm/service_exposure.go`, the cases in
  `service_exposure_test.go`, `internal/servicerouting/exposure_form_test.go`,
  and the OSG-SVXT-07 scenarios in
  `specs/platform/sandbox-service-exposure.transitional.spec.md`). They name
  the first release with `discovery_enabled` and the older release that still
  needs the grant file, not the pin. Remove them with OSG-SVXT-07, not on a
  bump. (Noted on the v0.1.13-rhaiv.1 bump.)

If unsure whether an occurrence is a pin or a fixture, treat it as a pin and note
the ambiguity in the [Learnings log](#learnings-log).

**Beware the forbidden-terms whitelist.** `make check` runs
`scripts/check_forbidden_terms.py`, which forbids em dashes (U+2014) and a few
terms (the vendored `charts/openshell/` is exempt from the em-dash rule only),
with exceptions listed **by line number** in
`.forbidden-terms-whitelist.json`. If a spec edit *inserts or removes lines* in a
file that has whitelist entries (e.g. `global-architecture.spec.md`, whose Mermaid
control-plane node ids and an example GitOps path are whitelisted), those line
numbers shift and `make check` fails until the whitelist is updated. Always run
`make check` and fix the whitelist line numbers in the same change.

**Resolve the workload image from the selected chart, not unversioned upstream
docs or an old community-image default.** `sandbox.image.repository` plus
`sandbox.image.digest` (when nonempty) or `sandbox.image.tag` (otherwise, default
`latest`) determines `OPENSHELL_SANDBOX_IMAGE`. `make sync-openshell-version`
refreshes that entry; `make check` rejects a mismatch. A chart-schema change must
be investigated rather than retaining the old pin silently.

## Local patches to the vendored chart

`charts/openshell/` is upstream's chart plus the HyperShell-local patches in
`charts/patches/`. Each patch file's header says what it adds, which spec
requires it, and when to drop it. `make vendor-openshell-chart` replaces the
chart from the upstream tag, then runs `make apply-openshell-chart-patches`,
which applies every `charts/patches/*.patch` in name order.

The `+hs` build metadata on the packaged chart version (stamped in
`components/control-plane/Dockerfile`, OSG-HELM-07) marks that the deployed
chart carries these patches. Keep it while any patch remains in
`charts/patches/`.

`make check` runs `make check-openshell-chart-patches`. It goes red when any
patch is missing from the committed chart, so a re-vendor that lost a patch
cannot pass the pre-commit hook.

**When a patch no longer applies**, the vendor target stops with
`ERROR: <patch> does not apply`. Upstream changed those lines or shipped its own
version of the feature. Treat it as a `needs-decision` item:

1. Read the upstream diff for the files the patch touches.
2. If upstream now ships an equivalent, confirm it matches what the control
   plane expects (the patch header names the constant or value), switch the
   control plane to it if needed, and delete the patch file.
3. Otherwise refresh the patch against the new chart: make the same change by
   hand in `charts/openshell/`, then regenerate the patch file from a pristine
   copy of the upstream chart, keeping its header.
4. Run `make vendor-openshell-chart` again. Done when it ends with every patch
   applied and `make check-openshell-chart-patches` passes.

A new upstream chart test can break on a patch without any conflict. Patch
`0001` adds the `http` Service port by default, between `grpc` and `metrics`,
so every upstream test that asserts the full `spec.ports` list or a port by
index after `grpc` fails. On each re-vendor, grep the new tests
(`grep -rn 'spec.ports' charts/openshell/tests/`) and fix such assertions inside
patch `0001`, as it does for `tests/metrics_test.yaml` and
`tests/gateway_service_test.yaml`. Name each changed upstream test in the patch
header.

**When adding a patch**, put the change in a new numbered file
(`000N-<topic>.patch`) with paths relative to `charts/openshell/`, a header in
the same shape as the existing ones, and a `helm unittest` test file for the
change inside the same patch. Change only the lines the feature needs; every
edited upstream line is a future conflict. Leave `README.md` out: upstream
generates it from `README.md.gotmpl`.

**Known gap:** the chart's `helm unittest` suite (`charts/openshell/tests/`) is
not wired into `make check` or CI. Without a `helm` binary, build one from the
repository's tool module
(`cd components/control-plane/tools/helm && go build -o /tmp/bin/helm helm.sh/helm/v3/cmd/helm`).
When `helm plugin install https://github.com/helm-unittest/helm-unittest` clones
the plugin but cannot download its release binary, build it in the plugin
directory: `cd "$(helm env HELM_PLUGINS)/helm-unittest" && go build -o untt-linux-amd64 ./cmd/helm-unittest`. `check-openshell-chart-patches` proves a
patch is present, not that it renders correctly; run
`helm unittest charts/openshell` when the plugin is installed, or at least
`helm template` the changed templates with
`--set agentSandbox.preflight.enabled=false`.

## Vendored gRPC protos (`internal/openshellclient/`)

`components/control-plane/internal/openshellclient/proto/` vendors the six
upstream proto files the control plane's gateway client compiles
(`openshell.proto`, `datamodel.proto`, `options.proto`, `sandbox.proto`,
`extension.proto`, `gateway_interceptor.proto`) from the same tag as
`OPENSHELL_TAG`, so the client always speaks the contract the pinned gateway
serves. Nothing re-vendors them automatically and no check compares them to
upstream: a bump that skips this step leaves the client silently behind the
gateway. That is not hypothetical - the pin landed in v0.1.11-rhaiv.1 (#1278)
while the vendored protos stayed at an older tag, so the client was missing the
whole `openshell.v1.ServiceDiscovery` service the gateway served
(specs/platform/openshell-service-discovery-client.spec.md, OSG-DISC-01).

The vendored files are **not** byte-identical to upstream. Two mechanical
transforms are applied to every file, and nothing else:

1. Insert `option go_package = "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/<alias>v1;<alias>v1";`
immediately after the `package ...;` line (no blank line between them). The
module option in `buf.gen.yaml` then places the generated Go package under
`gen/<alias>v1/`. Aliases: `openshellv1`, `datamodelv1`, `optionsv1`,
`sandboxv1`, `extensionv1`, `gatewayinterceptorv1`.
2. Replace every em dash (U+2014) with `-`, the same normalization the chart
vendor step applies, because `make check`'s forbidden-terms check rejects U+2014
anywhere in the tree.

To re-vendor at a bump:

```bash
. ./OPENSHELL_VERSION
mkdir -p /tmp/os-proto && cd /tmp/os-proto
for f in openshell.proto datamodel.proto options.proto sandbox.proto \
         extension.proto gateway_interceptor.proto; do
  curl -sSfL "https://raw.githubusercontent.com/opendatahub-io/openshell/$OPENSHELL_TAG/proto/$f" -o "$f"
done
```

apply the two transforms, copy the six files over `proto/`, and regenerate:

```bash
cd components/control-plane/internal/openshellclient
export PATH="$(go env GOPATH)/bin:$PATH"   # buf, protoc-gen-go, protoc-gen-go-grpc
buf generate
```

`buf generate` rewrites everything under `gen/`. Pin the plugin versions to the
ones the committed generated code was produced with (read the `// versions:`
headers in `gen/openshellv1/openshell.pb.go` and
`gen/openshellv1/openshell_grpc.pb.go`) so the diff shows the proto change and
not a plugin-version header bump; install a specific version into a scratch
GOBIN instead of overwriting `$(go env GOPATH)/bin`:

```bash
GOBIN=/tmp/bintools go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.1
PATH="/tmp/bintools:$PATH" buf generate
```

The raw descriptor blob in each `.pb.go` is regenerated wholesale, so a
one-line proto change still produces a large diff; review the message and
service declarations, not the byte literal.

Then `go build ./...` and `go test ./internal/openshellclient/`. The wire
contract itself is guarded by unit tests against an in-process fake gateway
(`discovery_test.go` serves `openshell.v1.ServiceDiscovery` over a bufconn
listener), so a missing or renamed RPC breaks the build or the test rather than
failing at a live gateway.

## Workflow

0. **Check for pending `needs-decision` issues.** Before resolving the target
   version, scan for open issues where a human already provided direction.
   Skip this step if `$ARGUMENTS` is non-empty (explicit target already given).

   ```bash
   gh api 'repos/openshift-online/hypershell/issues?labels=needs-decision&state=open&per_page=100' \
     --jq '.[] | [.number, .title] | @tsv'
   ```

   For each open `needs-decision` issue:

   a. Read all comments:
      ```bash
      gh api repos/openshift-online/hypershell/issues/<N>/comments \
        --jq '.[] | {author: .user.login, body, created_at}'
      ```

   b. Find the most-recent comment whose author does **not** end in `[bot]`.
      If none exists, the human has not yet replied - skip this issue and
      report "waiting for human direction on #N".

   c. Extract the version the human indicated (e.g. `v0.1.2-rhaiv.0`). Validate
      it matches `^v[0-9]` before using it. If it does not match, skip the issue
      and report "malformed version in human reply on #N". Set `RESOLVING_ISSUE=<N>`.

   d. Continue with the normal steps below using that target. On successful
      commit+PR (Step 8), close the issue:
      ```bash
      gh issue close "$RESOLVING_ISSUE" --repo openshift-online/hypershell \
        --comment "Resolved in <PR-URL>. The update to <version> is now open for review."
      ```

   If multiple `needs-decision` issues have human replies, process them
   sequentially (newest reply first).

1. **Resolve versions and obtain the image reference.**

   **Stable midstream track:**

   ```bash
   # Current release (read from source-of-truth file)
   . ./OPENSHELL_VERSION
   printf '%s\n' "$OPENSHELL_TAG"

   # Latest available midstream tag
   gh api repos/opendatahub-io/openshell/tags \
     --jq '[.[] | select(.name | test("^v[0-9]"))] | .[0].name'

   # Verify a specific tag exists
   gh api repos/opendatahub-io/openshell/git/ref/tags/<tag>
   ```

   The tag IS the image tag - no transformation needed. Target image:
   `quay.io/opendatahub/odh-openshell-gateway:<tag>`

   **Exit condition - compare FULL tags including rhaiv suffix:**

   After resolving both versions, compare the full midstream tag strings:
   - If `latest_midstream_tag == current_pin` (exact string match), resolve the
     console target (Step 3b). If `OPENSHELL_CONSOLE_DIGEST` already is that
     release's digest → **exit, nothing to update.** Otherwise run a
     **console-only update**: Step 3b, then Steps 5, 7 and 8, with the commit
     `chore(deps): bump OpenShell console to <release>`.
   - If they differ for **any reason** - different base version, different rhaiv patch number,
     or different rhaiv suffix format - → **proceed with the update.**

   A rhaiv patch increment (`rhaiv.0` → `rhaiv.2`) on the same NVIDIA base version IS
   still an update and must be applied. The NVIDIA base version comparison in Step 2 is
   **FOR TRIAGE ONLY** (to find which release notes to read); it is NOT the update trigger.
   Never conclude "no update needed" because the NVIDIA base matches - compare the full tags.

   **Check for an already-open PR before creating a new branch/PR.** Every run
   creates a branch named `implementer/update-openshell-<target>`. A naive
   per-run agent that only checks "is `main` pinned to `<target>`" will create a
   brand-new PR every time the upstream tag list advances, even though the
   previous run's PR for the prior target is still open and unreviewed - this
   happened for four runs in a row (`#810` rhaiv.4, `#822` rhaiv.0, `#845`
   rhaiv.1, `#874` rhaiv.2), leaving a pile of stale, unreviewed, mutually
   superseding PRs that a human has to sort out by hand. Before opening a new
   PR:

   ```bash
   gh pr list --repo <REPOSITORY> --state open \
     --search 'implementer/update-openshell- in:head' \
     --json number,headRefName,title,mergeStateStatus
   ```

   - If an open PR's `headRefName` already matches
     `implementer/update-openshell-<resolved-target>` exactly, **do not open a
     duplicate.** That PR already covers this run's target. Verify it is still
     current (its CI failures, if any, are pre-existing/unrelated - reproduce
     the failing check against `main` HEAD before assuming the PR itself is
     broken), add anything this run learned as a PR comment or a commit on that
     same branch, and stop. Report the run as a no-op skip, not a new PR.
   - If older open PRs target a tag that is no longer the latest (superseded by
     the resolved target, including by this run's own new PR), do not silently
     leave them to accumulate. This skill does not close PRs itself (closing is
     a human's call, same as merging), but call them out explicitly in the new
     PR's body ("supersedes #N, #M - these targeted now-stale tags and should be
     closed") so a maintainer can clear them in one pass instead of discovering
     the pile later.

   **Agent build track (unmerged upstream branch/commit):**

   Invoke the HyperShell build agent, specifying the NVIDIA/OpenShell branch or
   commit SHA. The agent returns a full image reference (with digest). Use that
   reference verbatim as the pin - it acts like a midstream tag for all subsequent
   steps in this workflow.

2. **Triage the release range.** For every midstream tag between current and
   target (exclusive of current, inclusive of target), check the corresponding
   upstream NVIDIA release notes. The midstream `rhaiv.M` tags map to a NVIDIA
   base version; the rhaiv patch increments are Red Hat fixes on top:

   ```bash
   # Extract the NVIDIA base version from a rhaiv tag (e.g. v0.0.116-rhaiv.15 -> v0.0.116)
   BASE=$(echo "<TAG>" | sed 's/-rhaiv\..*//')

   # Read NVIDIA release notes for the base and any versions in the range
   gh api repos/NVIDIA/OpenShell/releases/tags/$BASE --jq '.name, .body'
   ```

   Also diff the proto and chart files between the two midstream tags. Do not
   use the GitHub compare API for this: it stops at 300 files and drops most
   of them. Use a scratch clone:

   ```bash
   git init -q /tmp/os && cd /tmp/os
   git fetch -q --depth 400 https://github.com/opendatahub-io/openshell.git \
     tag <CURRENT_TAG> tag <TARGET_TAG>
   git diff --stat <CURRENT_TAG> <TARGET_TAG> -- '*.proto' deploy/helm \
     '*migrations*' crates/openshell-gateway-interceptors/src/routes.rs
   # Removed non-comment lines in a proto = possible breaking change (Step 3b)
   git diff <CURRENT_TAG> <TARGET_TAG> -- proto/ | grep -E '^-[^-]' | grep -v '^-\s*//'
   ```

   NVIDIA release notes overstate what a midstream bump brings. The midstream
   merges upstream `main` continuously, so a feature in NVIDIA's `vX.Y.Z` notes
   can already be in an older `rhaiv` tag. Before calling a release-note item
   new, check that its upstream PR is not in the current tag:

   ```bash
   git log --oneline <CURRENT_TAG> | grep '(#<upstream PR>)'   # a hit: not new
   ```

   Classify each change against the [Contract surfaces](#contract-surfaces-to-triage).
   Produce a short **impact report**: `mechanical` (tag bump is enough) vs
   `needs-decision` (upstream changed a contract HyperShell renders, or shipped a
   feature that overlaps something HyperShell hand-rolls). Surface every
   `needs-decision` item to the user before finalizing - do not silently absorb it.

   For agent-built commits, triage the diff between the current pin and the target
   commit instead of release notes:
   ```bash
   gh api repos/NVIDIA/OpenShell/compare/<current-base-sha>...<target-sha> \
     --jq '.files[].filename'
   ```

3. **Bump the pins.** Edit `OPENSHELL_VERSION` first, then run
   `make sync-openshell-version` and sweep the rest of
   the [Version footprint](#version-footprint). Per the repo convention *"Image
   references must match across the stack"*, grep all overlays and manifests too:

   ```bash
   grep -rn "odh-openshell-\(gateway\|supervisor\)" deploy/
   grep -rn "openshell/\(gateway\|supervisor\)" deploy/                # older ghcr.io image names
   ```

3a. **Vendor the Helm chart.** The Dockerfile packages the chart from
   `charts/openshell/` at build time - no network access is allowed inside
   Konflux hermetic builds. After bumping `OPENSHELL_TAG` in `OPENSHELL_VERSION`,
   run the vendor target:

   ```bash
   make vendor-openshell-chart
   ```

   This clones the upstream tag declared in `OPENSHELL_VERSION`, and replaces
   `charts/openshell/` wholesale with upstream's files, byte for byte. Upstream
   uses em dashes (U+2014). The repository forbids them, but
   `scripts/check_forbidden_terms.py` exempts `charts/openshell/` from the
   em-dash rule only (`EM_DASH_EXEMPT_PREFIXES`); every other forbidden term
   still applies there. Do not rewrite them: the chart's `helm unittest`
   messages must match the rendered `fail` messages exactly. The patch files
   in `charts/patches/` are not exempt, so keep em dashes out of their headers
   and added lines. The resulting diff will be ~48 files and thousands
   of lines - that is expected. Every bump will look like this.

   It then applies the HyperShell-local chart patches from `charts/patches/`.
   If one fails to apply, follow
   [Local patches to the vendored chart](#local-patches-to-the-vendored-chart)
   before going on.

   The vendor target also runs `make sync-openshell-version`. This updates
   `OPENSHELL_SANDBOX_IMAGE` from the newly vendored chart's `sandbox.image`
   mapping, respecting digest precedence. Review that image change in the same
   PR. The Go suite and smoke script must pass it explicitly with `--from`, and
   the Kind preload must cache that same reference. The Go suite checks the
   running workload pod's image as well as its phase.

   After vendoring, check whether the new chart adds RBAC rules that the
   controller does not yet hold. Any permission the chart's ClusterRole or Role
   grants must also be present in
   `deploy/base/platform-resources/controller-rbac.yaml`, or Kubernetes will
   reject the apply with an RBAC escalation error:

   ```bash
   # Quick check: list all verbs/resources from the vendored chart's RBAC templates
   grep -r "resources:\|verbs:" charts/openshell/templates/ | grep -v '#'
   ```

3b. **Bump the console image.** Run this step on every bump, whatever triage
   found. The per-gateway console is the OpenShell gateway console
   (`github.com/ai-openshell/console`, image `quay.io/ai-openshell/console`).
   Releases up to v0.1.3 are only in the former `quay.io/gkrumbach07/openshell-dashboard`
   repository (v0.1.4 is the first release in the new repository); reference the
   old repository only to identify an old pin. Its version follows the gateway's
   **release line**, the major.minor of the gateway version: a console release
   `vX.Y.N` is built and CI-tested for every gateway `X.Y.x`. The target is the
   newest console release on the line of the new `OPENSHELL_TAG`:

   ```bash
   . ./OPENSHELL_VERSION
   LINE=$(printf '%s\n' "$OPENSHELL_TAG" | sed -E 's/^v([0-9]+\.[0-9]+)\..*/\1/')   # v0.1.8-rhaiv.0 -> 0.1
   R=repos/ai-openshell/console
   REL=$(gh api "$R/releases" --jq '.[].tag_name' | grep -E "^v${LINE}\.[0-9]+$" | sort -V | tail -1)
   TAG=${REL#v}                                       # quay tags drop the v: v0.1.4 -> 0.1.4
   curl -s "https://quay.io/api/v1/repository/ai-openshell/console/tag/?specificTag=$TAG&onlyActiveTags=true" \
     | jq -r '.tags[0].manifest_digest'
   ```

   - **Pin a release, by digest.** Release images carry tags `X.Y.N` and `X.Y`.
     The `latest`, `sha-<commit>` and `pr-<N>` tags are unreleased `main` and
     pull-request builds; keep them for manual trials. Name the release in the
     comment above `HYPERSHELL_CONSOLE_IMAGE` in `deploy/base/platform-resources/controller.yaml`, e.g. "console release v0.1.4 (gateway line 0.1)".
   - **No release on the line yet** (a new gateway minor the console has not
     caught up with): keep the current pin, mark it `needs-decision`, and file an
     issue. A console from another line shows a compatibility notice and may
     not work.
   - **Identify the current pin.** The digest's tags, including tags that have
     since moved, come from the tag history (page through `has_additional`):
     `curl -s ".../tag/?limit=100&page=<N>" | jq --arg d <DIGEST> '.tags[] | select(.manifest_digest==$d) | .name'`.
     Releases up to v0.1.3 are only in `quay.io/gkrumbach07/openshell-dashboard`;
     use that repository only to identify an old pin. Read the "Supported OpenShell
     gateways" part of the target release notes
     (`gh api $R/releases --jq '.[] | .tag_name, .body'`) and record the tested
     gateway version and SDK version in the impact report.
   - **Check gateway compatibility (every run).** Read the console's SDK release
     from the `ai-openshell/console` repository at the console tag -- its
     `deploy/ci/gateway-pins.json` (field `release`), falling back to the SDK pin
     in the console's `go.mod`/`go.sum`. Compare `proto/openshell.proto`,
     `datamodel.proto`, `sandbox.proto` and `options.proto` from that NVIDIA
     release to the target midstream tag. A removed, renumbered or retyped field
     or RPC, or a changed authorization option, is a `needs-decision` item. If the
     gateway line is newer than the newest console line, keep the pin and open a
     `needs-decision` issue.
   - **Check the env contract.** The control plane builds the console Deployment
     itself (`buildConsoleDeployment` in
     `components/control-plane/internal/gateway/console.go`). Compare each variable
     it sets with the release's `docs/configuration.md` and
     `backend/cmd/server/main.go`. Make sure `ADMIN_ROLE` and `USER_ROLE` equal
     the gateway OIDC `admin_role` and `user_role` (both come from the shared
     `GatewayAdminRole`/`GatewayUserRole` constants in `console.go`; see
     OSG-CON-10). A newly required variable, a renamed one, or a changed default
     for `PORT`, `AUTH_TOKEN_HEADER` or `AUTH_USER_HEADER` is a code change, not a
     pin bump.
   - **Write the pin.** Set `OPENSHELL_CONSOLE_IMAGE` and `OPENSHELL_CONSOLE_DIGEST`
     in `OPENSHELL_VERSION` and run `make sync-openshell-version`; it stamps
     `HYPERSHELL_CONSOLE_IMAGE` in the base controller manifest, and `make check`
     fails when the two disagree.
   - **Trial on one gateway first** (optional, needs a live cluster). On the
     gateway's cluster run
     `oc set image deploy/openshell-console -n <gateway-namespace> dashboard=quay.io/ai-openshell/console@<digest>`.
     The control plane restores its pinned image the next time it reconciles
     that gateway's console, so this is a trial, not a deploy. A good trial has
     the pod Ready, the BFF log line `console BFF listening` with
     `gatewayReleaseLine=<LINE>`, and a sandbox created from the console's
     Create sandbox form reaching Running.

   A stale console is easy to miss because the gateway stays healthy. After a
   proto-breaking bump, the Sandboxes tab spins forever with no browser error,
   because only the BFF's gRPC call hangs. Without a proto break, the console
   simply lacks every feature added since its build (see the 2026-10-22
   Learnings entry).

4. **Verify contracts.** For each `needs-decision` item from step 2, check the
   thing it touches. There is no separate `manifests/gateway/*.yaml` tree -
   the control plane renders `gateway.toml` and the Service/RBAC/NetworkPolicy
   objects straight from the vendored `charts/openshell/` via
   `components/control-plane/internal/helm/` (`chart.go`, `values.go`,
   `resources.go`); do not look for the old static-manifest paths:
   - **Gateway config (`gateway.toml`)**: diff the keys the control plane renders
     (`charts/openshell/templates/_toml.tpl` and the other `gateway-config`
     templates, `components/control-plane/internal/gateway/config.go` and
     `validation.go`'s `ValidateGatewayAuth`) against the new
     gateway's expected config. A renamed/removed/added key is a code change, not
     a tag bump.
   - **Service ports**: diff `charts/openshell/templates/service.yaml` and
     `values.yaml`'s `service.*` block against the hardcoded
     `gatewayServiceGRPCPort`/`gatewayServiceHTTPPort` constants in
     `components/control-plane/internal/gateway/reconciler.go`. **This file
     carries a HyperShell-local patch (the `httpPort` dual-protocol port,
     OSG-ROUT-13) that upstream does not have** - see
     [Local patches to the vendored chart](#local-patches-to-the-vendored-chart).
     `internal/gateway/service_ports_test.go` reads the vendored `values.yaml`
     and fails when `service.port` or `service.httpPort` moves away from the
     constants, or when `service.servicePort` stops defaulting to `null`. With
     `helm` on `PATH` it also renders the Service. The control plane SHALL leave
     `service.servicePort` unset (OSG-ROUT-13): the chart derives each
     sandbox's callback endpoint (`grpc_endpoint`) from it.
   - **Sandbox API version**: confirm the `agents.x-k8s.io` API version the new
     gateway requires still matches `charts/openshell/templates/clusterrole.yaml`
     and `role.yaml` against `deploy/base/platform-resources/controller-rbac.yaml`.
   - **Credential drivers**: if upstream changed the pluggable credential storage
     surface, re-check `ValidateCredentialDriverConfig` and the credentials spec.
   - **PKI / TLS / Route**: if upstream shipped ingress/PKI features, evaluate
     against HyperShell's own approach (see the [Learnings log](#learnings-log)).

5. **Build and test.**
   ```bash
   cd components/control-plane && go build ./... && go vet ./... && go test ./...
   make check
   ```
   For ROKS, note that the new images must be **re-mirrored** into the internal
   registry before they can be pulled - see
   [`ibm-cluster`](../../deploy/ibm-cluster/SKILL.md). This skill does not perform
   the mirroring; it only updates the tags the mirror commands reference.

6. **Update specs.** Bump the version citations (footprint table) and correct any
   spec claim the triage invalidated (e.g. the `v1beta1` API-version note in
   `global-architecture.spec.md`).

7. **Feed the loop.** Before committing, complete
   [Self-reinforcement](#self-reinforcement) below.

8. **Commit + report.** Conventional commit
   (`chore(deps): bump OpenShell to <version>`), summarize the impact report in
   the body, and open follow-up issues for any `needs-decision` item deferred for
   a maintainer call. If this run was triggered by a pending `needs-decision` issue
   (Step 0), close it now with a link to the PR.

9. **Live-test the upgrade.** CI creates every gateway fresh on the new
   version, so it cannot show that existing gateways survive the bump. Run
   [`test-openshell-upgrade`](../test-openshell-upgrade/SKILL.md) on the PR's
   own environment and judge its report. Give it the behaviours triage flagged
   (its step 5), in particular release notes that limit rollback or require
   gateways and supervisors to move together. Its CI job tests from
   `origin/main`, so when a previous bump PR is still open, merge that one
   first or the test starts from the older pin.

## Contract surfaces to triage

A release is only a mechanical tag bump if it touches **none** of these. If it
does, the item is `needs-decision`:

| Surface | Why it matters | Where HyperShell depends on it |
|---------|----------------|--------------------------------|
| Gateway/supervisor config schema (TOML) | Control plane renders `gateway.toml` from the vendored chart | `charts/openshell/templates/_toml.tpl` + `gateway-config*.yaml`, `internal/gateway/config.go`, `validation.go`'s `ValidateGatewayAuth` |
| Service ports (gRPC vs. HTTP/1.1 backend) | The reconciler's Gateway API routes forward to these ports **by hardcoded number**; a chart change that renames/removes a port breaks routing. `internal/gateway/service_ports_test.go` checks the chart defaults; a new chart value that moves a port must stay unset (for example `service.servicePort`, OSG-ROUT-13) | `charts/openshell/templates/service.yaml`, `values.yaml` `service.*` (carries a HyperShell-local patch, see [Local patches](#local-patches-to-the-vendored-chart)), `internal/gateway/reconciler.go`'s `gatewayServiceGRPCPort`/`gatewayServiceHTTPPort` |
| Sandbox CR / `agents.x-k8s.io` API version | Gateway manages sandboxes; RBAC grants on it | `charts/openshell/templates/clusterrole.yaml`, `role.yaml`, `deploy/base/platform-resources/controller-rbac.yaml` |
| Credential storage drivers | HyperShell selects/validates drivers | `ValidateCredentialDriverConfig`, `openshell-gateway-credentials.spec.md` |
| gRPC/proto surface | API server + control plane speak gRPC; console BFF calls gateway gRPC directly for sandbox/workspace ops | `components/api-server/proto/`; the console's release line covers its gateway proto (Step 3b) |
| Gateway/supervisor CLI flags & env | Control plane sets them via the chart's `gatewayConfig` values | `charts/openshell/templates/_toml.tpl`, `deployment.yaml`/`statefulset.yaml` |
| PKI / TLS / ingress (Route, cert-manager, Gateway API) | HyperShell hand-rolls per-tenant PKI + ingress | `internal/gateway/` reconciler, ingress specs |
| Auth (OIDC) | OIDC is the client auth mechanism (no client mTLS) | `ValidateOIDCConfig`, gateway OIDC config |
| Chart defaults that turn a feature off | A new chart default can switch off a path HyperShell uses, with no build or test failure. Read every `values.yaml` default that changes, and every release-note line that says "no longer ... by default" | `internal/helm/values.go`; for example `enable_gateway_service_routing` (OSG-ROUT-13.04) |
| Gateway interceptor method allowlist | The gateway rejects an interceptor binding to a method outside its allowlist, and an older gateway can crash on it | upstream `crates/openshell-gateway-interceptors/src/routes.rs`; `internal/policyinterceptor/` bindings and `bindings_test.go` |
| Gateway database migrations | Each gateway migrates its own PostgreSQL database on start, forward only. A rollback to an older tag then runs against a newer schema | `crates/openshell-server/migrations/postgres/`; per-gateway database (`openshell-gateway-database.spec.md`). Record new migrations in the impact report so a rollback decision knows about them |
| Image availability on Quay | A midstream tag can exist on GitHub before all its images are on Quay | Check gateway, supervisor, sandbox and CLI for the target tag (Step 1); pin the newest tag that has all four |

Note: there is no `components/control-plane/manifests/gateway/` directory in
the current architecture (a 2026-11-04 correction - see the Learnings log).
The control plane renders everything straight from the vendored Helm chart via
`internal/helm/`. If you find yourself typing that path, stop and look in
`charts/openshell/templates/` and `internal/helm/` instead.

## Verification

Before considering the update done:

1. `grep -rn "<OLD_VERSION>" .` returns only intentional fixtures (and this
   line, and the Learnings log if it records an old version).
2. `config.go` and every footprint file agree on the new version.
3. `go build ./...`, `go vet ./...`, `go test ./...`, and `make check` pass.
4. Every `needs-decision` item is either resolved in this PR or filed as a
   tracked follow-up - never silently dropped.
5. [Self-reinforcement](#self-reinforcement) is complete.
6. `OPENSHELL_SANDBOX_IMAGE` matches the selected chart's workload-image default
   (`make check` verifies this); e2e requests and Kind preload use that entry.
7. `OPENSHELL_CONSOLE_DIGEST` is the newest dashboard release on the new
   gateway's release line and the comment above `HYPERSHELL_CONSOLE_IMAGE`
   names that release, or
   the gap is filed as `needs-decision`.

## Self-reinforcement

This is the step that keeps the skill from decaying. It is **mandatory** on every
run:

1. **Any file that was pinned but missing from the footprint table** -> add it to
   the table.
2. **Any occurrence that was a fixture (should not change) but looked like a
   pin** -> note it explicitly in the table's "do not change" list.
3. **Any contract drift, build break, test failure, or manual fix** encountered
   -> add a dated entry to the [Learnings log](#learnings-log) describing the
   symptom and the fix, and update the affected spec so the fact lives in the
   desired-state docs too.
4. **Any judgment call surfaced to the user** (adopt upstream feature vs keep
   HyperShell's approach) -> record the decision and its rationale in the
   Learnings log.

If a run produced no new lessons, that is itself worth a one-line log entry
(`vX.Y.Z: clean mechanical bump, no drift`) so the cadence is visible.

## Learnings log

Newest first. Each entry: version, date, what happened, what changed in the repo.

- **v0.1.13-rhaiv.3 (2026-12-22, v0.1.13-rhaiv.2 -> v0.1.13-rhaiv.3, Fullsend
  code phase of #1590 on spec PR #1591):** Chart patch refresh and a new
  control-plane test. No control-plane behavior change.
  - **Range.** 18 commits. The proto, migration and `routes.rs` diffs are
    empty. Konflux fix opendatahub-io/openshell#249 was merged and reverted
    (net zero). A rollback to rhaiv.2 is a tag change only.
  - **New chart value.** Upstream #6696 adds `service.servicePort` (default
    `null`), `service.annotations`, `service.loadBalancerClass` and
    `service.loadBalancerSourceRanges`. `service.servicePort` sets the
    Service port, the `GRPCRoute` and TLSRoute backend port, and the default
    `grpc_endpoint`. The control plane sets no `service.*` value, and
    OSG-ROUT-13 now requires that `service.servicePort` stays unset.
    `internal/gateway/service_ports_test.go` checks the computed values and
    the chart defaults against `gatewayServiceGRPCPort` and
    `gatewayServiceHTTPPort`.
  - **Patch refresh.** The `values.yaml` hunk of `0001-service-http-port.patch`
    did not apply, because the new keys follow `service.port`. `httpPort` now
    sits after `appProtocol` again. The new upstream
    `tests/gateway_service_test.yaml` asserted `metrics` at `spec.ports[1]` and
    a one-port list; both fail with the `http` port. The patch now changes
    those two assertions and names them in its header. See the note in
    [Local patches](#local-patches-to-the-vendored-chart).
  - **Rendered objects.** With the controller's computed values, the old and
    new charts render byte for byte the same in managed, shared and operator
    mode (`helm template`), so existing gateways see only the image tags
    change. The new `sandbox_node_selector` TOML key (#6723) is empty by
    default and not rendered.
  - **Images.** Quay was reachable. Gateway, supervisor, sandbox and CLI exist
    for the tag, and the ROKS mirror digests were refreshed. Console stays on
    v0.1.6 (newest on line 0.1, digest equals the pin).
  - **Tooling.** `helm` and the `helm-unittest` plugin were not installed;
    both were built from source (see the Known gap note). `helm unittest
    charts/openshell` passed 649 of 649 tests. A pre-commit `make check` takes
    about 11 minutes here, so do not wrap `git commit` in a 10-minute timeout.
  - **Stale lab pin.** The codexservice Kind lab (`tests/e2e/codexservice/`)
    still pinned v0.1.12-rhaiv.2 while installing the vendored chart. The
    discovery grep only finds the current pin, so it missed the lab on two
    bumps. Moved to the new tag and added to the footprint table. The lab is
    opt-in (Docker and Kind) and did not run in this sandbox.
  - **Console URL.** `buildConsoleDeployment` now builds the gateway URL from
    `gatewayServiceGRPCPort` instead of a literal 8080, and the console test
    asserts the full URL (OSG-CON-04). `internal/defaultworkspace/manager.go`
    and `internal/apps/fleet.go` still hold their own 8080 literals.
  - **Coverage gap.** The live upgrade test still skips the managed service
    exposure checks until #1497 is done, so a green run does not prove
    OSG-SVCX-06, OSG-SVXT-07 or OSG-RTXT-01.

- **v0.1.13-rhaiv.2 (2026-12-22, v0.1.13-rhaiv.1 -> v0.1.13-rhaiv.2, Fullsend
  code phase of #1584 on spec PR #1587):** Clean mechanical bump, no drift.
  - **Range.** 3 commits. `bffec397` (opendatahub-io/openshell#248) changes
    only where the four Konflux Dockerfiles copy the `cargo-auditable` vendor
    tree from; the gateway and supervisor sources are the same. `631a70e7`
    and merge `08517f81` add a downstream gateway failover e2e test under
    `tests/suites/odh/` and `odh/`. The proto, `deploy/helm`, migration,
    `crates/` and `routes.rs` diffs are empty, and the re-vendored chart is
    byte for byte the same. A rollback to rhaiv.1 is a tag change only; a
    rollback below rhaiv.1 still needs a database restore (migration 012).
  - **Images.** Quay was reachable. Gateway, supervisor, sandbox and CLI exist
    for the tag, and the ROKS mirror digests were refreshed.
  - **Console.** v0.1.6 is still the newest release on line 0.1, and its Quay
    digest equals the pin.
  - **Thresholds.** The `0.1.13-rhaiv.1` strings of OSG-SVXT-07 and
    OSG-RTXT-01 stay; the bare-digits grep lists them on every bump until
    those requirements are removed.
  - **Tooling.** `make` worked in this code-phase sandbox (the spec phase
    could not start it), so `make vendor-openshell-chart` and `make check`
    ran as written. The sandbox has no cluster access, so the live upgrade
    result comes from the CI job on the PR.
  - **Coverage gap.** The live upgrade test still skips the managed service
    exposure checks until #1497 is done, so a green run does not prove
    OSG-SVCX-06, OSG-SVXT-07 or OSG-RTXT-01.

- **v0.1.13-rhaiv.1 (2026-12-18, v0.1.12-rhaiv.3 -> v0.1.13-rhaiv.1, Fullsend
  code phase of #1576 on spec PR #1578):** Code change. Two upstream changes
  break HyperShell configuration that a pin sweep alone leaves in place.
  - **Range.** 93 commits. `routes.rs` and `openshell.proto` are unchanged.
    `compute_driver.proto` changes are internal to the gateway.
  - **Removed key in a strict table.** Upstream #6509 removes
    `[openshell.gateway.auth] discovery_grants_file`, and that table uses
    `deny_unknown_fields`, so a gateway that still gets the key does not start.
    The reader now uses `[openshell.gateway.mtls_auth] discovery_enabled`.
    Release rhaiv.3 rejects that key in turn, so the controller picks the form
    from the deployed chart version (OSG-SVXT-07): gateways on an older chart
    keep the grant file until a full pass moves them. Lesson: for every TOML
    key the controller renders, diff the upstream config struct and check
    for `deny_unknown_fields`; a removed key there is a crash, not a no-op.
  - **Reader certificate.** With no fingerprint grant, revocation deletes the
    reader key and certificate, and the reader certificate lives 24 hours
    (renewed 8 hours before expiry) instead of the cert-manager default of
    90 days (OSG-SVCX-06). A grant file gateway accepts a renewed reader only
    after the kubelet refreshes its grant mount, so discovery retries with the
    last accepted certificate when the gateway rejects the renewed one
    (`internal/apps/discovery_reader.go`).
  - **Sandbox updates.** Upstream #6351 removes the opt-in. The control plane
    no longer renders `enable_sandbox_updates` or reads
    `GATEWAY_ENABLE_SANDBOX_UPDATES` (OSG-CORE-23). Deployed overlays that set
    the variable are in the deployment repository.
  - **Chart.** Patch `0001-service-http-port.patch` was refreshed for the new
    `service.appProtocol` block. The gateway Deployment now uses
    `maxSurge: 1`, `maxUnavailable: 0`, `minReadySeconds: 10` and
    `terminationGracePeriodSeconds: 60`. The new `proxy.*` and supervisor node
    topology values are off by default and unused.
  - **Migration.** `012_index_sandbox_labels.sql` adds an index. A rhaiv.3
    gateway on a database that ran it fails the `sqlx` missing-version check,
    so a rollback needs a database restore.
  - **Images.** Quay was reachable; the ROKS mirror digests were refreshed.
  - **Routing across the upgrade.** Upstream #6681 registers the supervisor
    endpoint at bootstrap, so sandboxes of managed gateways that run across
    the upgrade lose exposed services until they restart (OSG-RTXT-01).
  - **Coverage gap.** The live upgrade test skips the managed service exposure
    checks until #1497 is done, so a green run does not prove OSG-SVCX-06,
    OSG-SVXT-07 or OSG-RTXT-01.

- **v0.1.12-rhaiv.3 (2026-12-17, v0.1.12-rhaiv.2 -> v0.1.12-rhaiv.3, Fullsend
  code phase of #1508 on spec PR #1509):** Clean mechanical bump, no drift.
  - **Range.** 2 commits (opendatahub-io/openshell#229 and its carry commit),
    18 files, all under `tests/suites/odh/`. The re-vendored chart is byte for
    byte the same, and the proto, migration, `routes.rs` and `crates/` diffs
    are empty. A rollback to rhaiv.2 runs against the same database schema.
  - **Images.** Quay was reachable. Gateway, supervisor, sandbox and CLI all
    exist for the tag. The four `odh-openshell-*-on-tag` Konflux builds
    passed; upstream `Cargo Deny` failed on the tag commit, which builds no
    image.
  - **ROKS digests.** `skopeo copy` rejects a source with both a tag and a
    digest, so `ibm-cluster/SKILL.md` now names the source by digest only and
    keeps the tag on the destination.
  - **Console.** v0.1.6 is still the newest release on line 0.1, and its Quay
    digest equals the pin.
  - **Upgrade test.** CI now runs the upgrade test on its own after OpenShift
    E2E when `OPENSHELL_TAG` changes (#1507). The code phase cannot reach a
    cluster, so it reads the CI job result rather than running `run.sh`.

- **v0.1.12-rhaiv.2 (2026-12-15, v0.1.11-rhaiv.1 -> v0.1.12-rhaiv.2, Fullsend
  code phase of #1442 on spec PR #1443):** Mechanical bump, no control-plane
  code change. 35 commits.
  - **Superseded PR.** #1341 (v0.1.12-rhaiv.0) was still open. From rhaiv.0 to
    rhaiv.2 the only changes are midstream CI, `ubi-minimal-pqc` base image
    digests in the four Konflux Dockerfiles, OWNERS and the RHOAI installer
    (`deploy/rhoai/`). The vendored chart is byte for byte the same as in
    #1341, and the proto, migration and `routes.rs` diffs are empty. So the
    #1341 triage and its live upgrade result (46 of 46) still describe the
    gateway code. Reuse an open superseded PR's triage this way, but still
    run the live test on the new PR.
  - **Images.** The sandbox could not reach `quay.io`, but the GitHub check
    runs on the tag commit show the four `Red Hat Konflux / odh-openshell-*-on-tag`
    builds (gateway, supervisor, sandbox, CLI) passed:
    `gh api repos/opendatahub-io/openshell/commits/<sha>/check-runs`. Their
    output has no digest. The ROKS mirror commands in `ibm-cluster/SKILL.md`
    are tag-only until a run with Quay access pins them.
  - **Console.** v0.1.6 is still the newest release on line 0.1. Its digest
    came from #1341, which read it from Quay. The v0.1.5 to v0.1.6 env
    contract changed only the `AUTH_DISABLED` description.
  - **Upgrade test.** OSG-ROUT-13.05 asks that a sandbox created after the
    upgrade serves a service through the upgraded gateway. `run.sh after` now
    exposes and fetches a service in `s-new` as well as in `s-web`.
  - **Bot accounts cannot start the live test.** `/pr-extend` from a GitHub
    App account is skipped (`comment.user.type != 'Bot'`). A person with write
    access comments `/pr-extend`, then pushes to the PR with the
    `pr-environment/upgrade-test` label.

- **v0.1.11-rhaiv.1 (2026-12-11, proto re-vendor at an unchanged pin, driven by
  openshift-online/hypershell#1127 slice B):** the pin bump landed (#1278) but the
  vendored protos did not, so this was a re-vendor with no version change.
  - **The client had drifted a whole service behind the gateway.** The vendored
    `proto/openshell.proto` and `gen/openshellv1/` predated the tag the gateway
    runs: `openshell.v1.ServiceDiscovery`, the `audit` authorization option, the
    Cedar policy fields and other additive changes were missing. Nothing checks
    the two against each other, so only a consumer needs the RPC does the gap
    surface. Re-vendored all six protos at `v0.1.11-rhaiv.1` and regenerated with
    protoc-gen-go v1.36.11 and protoc-gen-go-grpc v1.6.1 (the versions in the
    committed headers), so the diff is the contract and no version churn.
  - **Transform is two mechanical edits.** `option go_package` insertion and
    em-dash normalization, nothing else; documented in a new
    "Vendored gRPC protos" section above so the next bump does not have to
    rediscover it.
  - **Added a client and tests, not just the contract.** The discovery snapshot
    and watch client, the explicit workspace / all-workspaces scope, the
    bounded-watch semantics (clean end of stream is relist; an error is never an
    empty replacement), and a client-certificate dial mode, all covered by
    bufconn and real-TLS unit tests. Candidate follow-up: wire `buf generate`
    into CI so this drift fails a check instead of a consumer.

- **v0.1.11-rhaiv.1 (2026-12-08, v0.1.11-rhaiv.0 -> v0.1.11-rhaiv.1, interactive
  no-arg run):** Mechanical bump, no code change. 27 commits, same NVIDIA base.
  `go build/vet/test` and `make check` pass.
  - **Step 0.** The only `needs-decision` issue naming a version, #1096
    (workflow pins to v0.1.8-rhaiv.2), has no human reply. It is also stale:
    the workflow pins were bumped past it by later runs. Reported, not closed.
  - **Images.** Gateway, supervisor, sandbox and CLI were all on Quay for the
    target tag.
  - **New gateway migration** `011_supervisor_retirement.sql`: two indexes and
    a rewrite of retired supervisor assignments to a new object type. Additive,
    but forward only. Added "Gateway database migrations" to Contract surfaces
    and `*migrations*` to the triage diff.
  - **Opt-in features, inert in HyperShell.** Gateway service authentication
    (upstream #4963: `enable_gateway_service_auth`, `service_auth_login_origins`,
    default off in `config.rs`) authenticates sandbox application requests
    reached through gateway service routing. It overlaps the open sandbox
    service URL work (#234, OSG-ROUT-13); not adopted. Also discovery-only
    certificate readers (#4964) and template-driven sandbox warm pools (#5518).
    `values.yaml` did not change, so none of them renders.
  - **Chart.** Only a `role.yaml` comment and chart tests changed. All three
    `charts/patches/` applied. `routes.rs` and the vendored protos' wire shape
    are unchanged (proto diffs are comments plus new optional fields).
    `OPENSHELL_SANDBOX_IMAGE` unchanged. Console stays on v0.1.5.
  - **Footprint fix.** The fullsend workflow pin moved to
    `.github/workflows/fullsend.yml`; the table still named two deleted files.
  - **Rebase found new pins.** #1288 landed on `main` during review and
    added the `FULLSEND_OPENSHELL_VERSION` default to a spec and a doc table.
    Re-run the bare-digits grep after every rebase, not only before the first
    commit.

- **v0.1.11-rhaiv.0 (2026-12-07, v0.1.8-rhaiv.0 -> v0.1.11-rhaiv.0, interactive
  run after a revert):** `main` had gone back to v0.1.8 (#1240) because
  v0.1.10 broke all sandbox egress on kernels older than 6.4, which includes
  RHEL 9 and RHCOS nodes (upstream issue 6069, fixed by upstream PR 6076).
  - **Start from a revert of the revert.** `git revert --no-commit <revert>`
    brought back #1199 (routing fix, TLS spec, pins) and #1228 (mutation
    admission limit, needs v0.1.9 or newer) with no conflicts. Then the run
    moved the pin from v0.1.10 to v0.1.11. Check the fix is in the target:
    the fix's merge commit must be an ancestor of the tag
    (`gh api .../compare/<fix-sha>...<tag>` shows `behind_by` 0).
  - **Test on a RHEL 9 or RHCOS node before release.** Kind on a recent
    kernel passed every e2e on v0.1.10 and still missed the egress break.
    The release and fleet clusters run kernel 5.14.
  - **Read-only gateway root filesystem** (upstream PR 6011) is now the chart
    default, with an emptyDir at `/tmp`. HyperShell only adds a read-only
    projected token mount, so nothing needs changing.
  - **Upstream's default gateway resource limits** (upstream PR 6018, a 2Gi
    memory limit) are in the NVIDIA release notes but not in the midstream
    chart: `values.yaml` still has `resources: {}`. Re-check on every bump,
    because a 2Gi limit can OOM-kill busy gateways.
  - **Mechanical.** ClusterRole narrowed the SSH NetworkPolicy rule (fewer
    verbs, so the controller RBAC still covers it). New StorageClass
    preflight is off by default. No migrations changed. The interceptor,
    datamodel and extension protos and `routes.rs` are unchanged; the other
    protos only gained fields. Both chart patches applied unchanged. Console
    stays on v0.1.5, still the newest release on line 0.1.
  - **Tooling.** The GitHub compare API stops at 300 files, and this range
    had 678 commits. Compare `git/trees/<tag>?recursive=1` blob SHAs between
    the two tags instead; it lists every changed file.
  - **Client behaviour to announce.** The v0.1.11 CLI verifies sandbox SSH
    host keys and refuses sandboxes without a published fingerprint until
    they are stopped and started again (upstream PR 5703).

- **v0.1.10-rhaiv.0 + console v0.1.5 (2026-11-26, v0.1.8-rhaiv.0 -> v0.1.10-rhaiv.0,
  interactive run):** Crosses two upstream base versions (v0.1.9, v0.1.10). One
  breaking change needed a code fix.
  - **Target held back one revision.** The newest tag, `v0.1.10-rhaiv.1`
    (tagged 2026-11-25), had supervisor, sandbox and CLI images on Quay but no
    gateway image. Pinned `v0.1.10-rhaiv.0`, the newest tag with all four. A
    later run picks up `rhaiv.1` when its gateway image exists. PR #1128 had hit
    the same problem with `v0.1.9-rhaiv.0`. Added an image-availability check to
    Contract surfaces.
  - **Breaking (fixed): gateway service routing is now opt-in on Kubernetes**
    (upstream #5672). The chart renders `enable_gateway_service_routing = false`
    unless the value is set. Every sandbox service URL (OSG-ROUT-13) would have
    stopped working, with all builds and tests green. `values.go` now sets it to
    `true` on every gateway. `TestBuild_WorkspaceModeRendersInChart` asserts it
    in the rendered chart (OSG-ROUT-13.04) and fails without the fix.
  - **OIDC CA scope narrowed** (upstream #3673). The chart no longer sets a
    process-wide `SSL_CERT_FILE`. It writes `[openshell.gateway.oidc] ca_bundle`,
    so the CA applies only to OIDC discovery and JWKS. HyperShell uses the CA only
    for OIDC, so no code change. OSG-TLS-03 still described an older
    `/etc/pki/tls/certs` mount and `SSL_CERT_FILE`; rewrote it to match.
  - **Chart renamed** `helm-chart` -> `openshell` (upstream #5823). Not a
    problem: `nameOverride` was already `openshell`, so selector labels did not
    change, and `fullnameOverride` pins resource names. Fixed the stale comment in
    `values.go`.
  - **Mechanical.** No RBAC template diff. `listenAddress` defaults to `0.0.0.0`
    (unchanged behaviour). The only removed proto lines are in
    `supervisor_middleware.proto`, which HyperShell does not vendor, and
    `EvaluateHttpRequest` is deprecated, not removed. The protos HyperShell vendors
    gained fields only. `gateway_interceptor.proto`, `extension.proto`,
    `datamodel.proto` and the interceptor allowlist (`routes.rs`) are byte-identical.
    `OPENSHELL_SANDBOX_IMAGE` is unchanged. Upstream images also publish to
    `quay.io/ai-openshell` now (#5822); HyperShell still pins the midstream
    `quay.io/opendatahub` images.
  - **Both local chart patches applied cleanly** from `charts/patches/`
    (httpPort, extraInitContainers) after a rebase onto the patch-file change.
  - **Console v0.1.4 -> v0.1.5** (line 0.1, tested on gateway 0.1.6). No backend,
    configuration or `go.mod` change, so the env contract is the same. The only
    runtime fix is a healthcheck path in the console's own Helm probes;
    HyperShell's console uses a TCP probe, so it does not apply.
  - **Footprint gaps fixed.** The three workflow files (issue #1096; a person's
    push can write them), the `.tekton` build args and the `bindings_test.go`
    allowlist note were not in the table. Added rows.

- **Chart patches as files (2026-11-27, no version bump):** the two
  HyperShell-local chart changes (`service.httpPort`, OSG-ROUT-13;
  `server.extraInitContainers`, OSG-HELM-06) moved from hand-restored edits to
  `charts/patches/0001-service-http-port.patch` and
  `0002-extra-init-containers.patch`. `make vendor-openshell-chart` applies them
  and `make check` fails if one is missing. Dropped two non-feature edits that
  only widened the conflict surface: a hand-added `README.md` row and a reworded
  `service.port` comment. Added a chart test for `extraInitContainers`. Older
  entries below that describe re-applying the patches by hand predate this.
- **Console repo move + v0.1.4 + USER_ROLE (2026-11-19, console 0.1.3 -> 0.1.4,
  HYPERSHELL-546 / issue #1129):** The console moved to a new upstream and image
  repository and got its first release there.
  - **Repository move.** Source `github.com/Gkrumbach07/openshell-dashboard` ->
    `github.com/ai-openshell/console`; image `quay.io/gkrumbach07/openshell-dashboard`
    -> `quay.io/ai-openshell/console`. Releases up to v0.1.3 are only in the old
    repository; v0.1.4 is the first release in the new one. The old repository is
    now used only to identify an old pin. Updated `OPENSHELL_CONSOLE_IMAGE` and
    `OPENSHELL_CONSOLE_DIGEST` in `OPENSHELL_VERSION`, re-ran
    `make sync-openshell-version`, and updated `CONSOLE_REPO` in
    `scripts/test_sync_openshell_version.py` and the comment in `scripts/kind/up.sh`.
  - **v0.1.4 bump (gateway line 0.1).** Pinned
    `quay.io/ai-openshell/console@sha256:5c93f09dc9eae4ece3b46160c981b7c8ba573f3ab7b08b1ef4db4c297d7d5b37`.
    The env contract is unchanged (23 variables, same SDK pin); the BFF start log
    line changed from `openshell-dashboard BFF listening` to `console BFF listening`.
    Compatible with gateway v0.1.8-rhaiv.0/.2: all proto changes v0.1.6 -> v0.1.8
    are additive.
  - **USER_ROLE defect.** `buildConsoleDeployment` set `ADMIN_ROLE` but omitted
    `USER_ROLE`, so a gateway member (who holds only `openshell-user`) saw the
    console's unentitled page. Added `USER_ROLE=openshell-user` and moved both role
    names to shared `GatewayAdminRole`/`GatewayUserRole` constants in `console.go`,
    also used by `DesiredOIDCConfig`, so the console roles and the gateway OIDC
    roles cannot diverge (OSG-CON-10). Added a unit test asserting the equality.
  - **Automation scope.** The console is now a first-class component of this skill
    and the agent: every run resolves the console target and does a console-only
    update when only the console is behind. The agent's inlined copy of this skill
    is regenerated from `SKILL.md` by `scripts/sync_inlined_skill.py`, and
    `make check` fails when the two differ.

- **v0.1.8-rhaiv.0 (2026-11-11, v0.1.6-rhaiv.4 -> v0.1.8-rhaiv.0, no-arg scheduled
  run = latest stable midstream):** Clean mechanical bump across two NVIDIA base
  versions (v0.1.6 -> v0.1.7 -> v0.1.8). `go build/vet/test` (control-plane, all
  packages incl. `internal/helm` rendered-TOML assertions) and `make check`
  (EXIT=0, all sub-checks) passed with no code changes.
  - **Full toolchain and network this run.** Unlike every run since 2026-10-23,
    this runtime had a working Go toolchain (go1.26.7), `make` could spawn
    recipes, podman was present, AND `quay.io` was reachable. So the console
    digest and the three ROKS mirror digests were resolved properly instead of
    deferred. Gateway `sha256:7bd60c68...`, supervisor `sha256:26c50d37...`,
    sandbox `sha256:36043b9e...` (from the Quay tag API). Lesson: the
    sandbox-limits entry below is per-run, not permanent; always probe
    reachability rather than assuming the gap.
  - **httpPort local patch erased and re-applied (as the dedicated section
    predicts).** `make vendor-openshell-chart` dropped the `service.httpPort`
    block from `service.yaml`/`values.yaml`/`README.md` and deleted
    `tests/service_test.yaml`. Re-applied all four. Note: upstream v0.1.8 *also*
    changed `service.yaml` in the same region (the metrics Service port now gates
    on `include "openshell.metricsEnabled" .` instead of
    `.Values.service.metricsPort`, #3877), so the httpPort block was re-inserted
    on top of the new upstream file rather than restoring the whole file from
    `50b58030`. Final `git diff` of `service.yaml` vs HEAD shows only the upstream
    `metricsEnabled` one-liner; `service_test.yaml` is byte-identical to pre-vendor.
  - **Console v0.1.1 -> v0.1.3.** Newest dashboard release on line 0.1
    (`sha256:873d4379...`), tested on gateway 0.1.6, adds suspend-resume client
    support. Env contract unchanged: every variable `console.go` sets (PORT,
    OPENSHELL_GATEWAY_URL, GATEWAY_CA_CERT, GATEWAY_CLIENT_CERT/KEY, AUTH_DISABLED,
    AUTH_TOKEN_HEADER, AUTH_USER_HEADER) is still present in v0.1.3's
    `docs/configuration.md` with no newly required var. This resolves the
    long-open console-digest gap tracked by #760/#752 (v0.1.3 supersedes the
    v0.1.2 those issues named); closed/commented at Step 8.
  - **Triage (mechanical).** All proto changes additive (no removed non-comment
    lines across `compute_driver`/`openshell`/`sandbox`/`supervisor_host.proto`).
    No RBAC template diff (`clusterrole`/`role`/`peer-role`/`clusterrolebinding`
    byte-identical). Every new upstream feature is opt-in and inert in HyperShell
    (confirmed by grep returning nothing for `app_listener`,
    `service_hostname_format`, `supervisor_pool`, `supervisor_topology`,
    `metrics_tls`, `priorityClassName`, `topologySpreadConstraints`): metrics
    TLS/mTLS listener (#3877, default plaintext), `priorityClassName` +
    `topologySpreadConstraints` (#2832, default empty), OTLP http/protobuf +
    headers + mTLS (#5082/#5083/#5084, default gRPC), in-place sandbox update
    (#4873), `supervisor_runtime_class_name` (#5349), hashed
    `service_hostname_format` (#4842, not applicable to per-tenant routing).
    OCSF 1.8.0 breaking change (#5036) is inert: zero `ocsf`/`schema_version`
    refs in `components/`. NVIDIA Go SDK deprecation (#5245) is inert: HyperShell
    imports neither `NVIDIA/OpenShell/sdk/go` nor `ai-openshell/sdk-go`. The
    `_toml.tpl` `sandbox_runtime`/`app_listener` unset and the `metrics_tls`
    rendering did not shift HyperShell's rendered TOML (helm `values_test.go`
    passed unmodified).
  - **needs-decision surfaced (not newly blocking the bump):**
    - **Issue #234 (per-sandbox ExposeService HTTP virtual-hosting gap) now has
      upstream support to evaluate.** v0.1.7 #4936 added an opt-in supervisor TLS
      listener that lets declared HTTP/WebSocket sandbox services take
      application traffic directly, and v0.1.8 #4940 has supervisors advertise
      installed application routes so gateways can discover them (both dedicated
      and shared supervisors); the chart gained `app_listener` plumbing and a
      `tests/app_listener_test.yaml`. This directly overlaps HyperShell's open
      #234 (neither route nor gateway-api mode provisions routing for
      ExposeService). Not adopted in this bump (HyperShell sets no app_listener
      values, so it renders inert); flagged on #234 for a routing-design decision.
    - **Issue #809 (gateway refuses to start without an auth mechanism) still
      applies verbatim** at v0.1.8-rhaiv.0; this run did not touch
      `ValidateRenderedGatewayConfig`. Commented on #809 noting the new tag,
      matching prior bumps.
    - **v0.1.8 #4886 (static provider credential placement) and #5336 (REST 403
      on HTTP upgrade; websocket policy config)** are gateway/supervisor
      policy-and-credential-layer changes (per-sandbox policy and imported
      credential profiles), not chart-rendered surfaces HyperShell controls, so
      mechanical for the bump. #4886 does note an upgrade ordering (gateway before
      supervisor); HyperShell deploys both from one tag together, so no action,
      but worth a live check on the next ROKS/Kind e2e. Recorded, not blocking.
  - **Footprint gap found and fixed:** `DEVELOPMENT.md`'s "Controller image
    OpenShell release label" section carried the current pin as a `for example`
    value and was never in the footprint table, yet it had tracked the pin
    exactly through prior bumps (someone kept it synced by hand). The full-image
    grep misses it (no `odh-openshell-...:` prefix on the line); the bare-digits
    grep caught it. Added a table row and bumped it. Also added the
    `scripts/{check,test_check}_controller_image_label.py` sample strings to the
    do-not-change list (arbitrary format fixtures the bare-digits grep flags).

- **Skill confirmation (2026-11-05, already-open-PR check worked as designed):**
  This scheduled run resolved the same target as the prior run,
  `v0.1.6-rhaiv.4` - still the latest stable midstream tag, unchanged since
  PR #941 opened the day before. Per the "Check for an already-open PR before
  creating a new branch/PR" step, found #941 (`implementer/update-openshell-v0.1.6-rhaiv.4`,
  authored by this same bot identity) already open, `MERGEABLE`, and targeting
  this exact resolved version with a complete pin sweep, chart re-vendor, and
  the local `service.httpPort` patch restored (see the entry below). Attempting
  to "create a new branch of the form `implementer/update-openshell-<target>`"
  here would have collided with #941's existing branch of the identical name -
  a non-fast-forward push that could only succeed by force-pushing someone
  else's (in this case, the same bot's own) open PR branch, which this skill
  never does. Took no bump action and opened no new PR; instead posted a
  confirmation comment on #941 restating the independently-reproduced triage
  result and flagging that its branch is 17 commits behind `main` with two
  failing checks (`Checks CI Gate`, `SkillSpector security scan`) that could
  not be diagnosed from this sandbox (no network path to the Actions
  log-storage CDN to read the failure logs) - recommended a rebase before
  merge rather than guessing at a fix. This is the scenario the 2026-11-01
  duplicate-PR-pollution correction was written to prevent, and it worked:
  zero new branches, zero new PRs, one informative comment.

- **v0.1.6-rhaiv.4 (2026-11-04, v0.1.6-rhaiv.2 -> v0.1.6-rhaiv.4, no-arg scheduled
  run, built on `main` directly rather than on the still-open rhaiv.3 PR #923):**
  Mechanical pins, chart re-vendor, and footprint sweep all landed, but the
  vendor step surfaced a real near-miss, not a mechanical no-op.
  - **Near-miss (fixed): the chart vendor step silently deleted a HyperShell-local
    patch.** `make vendor-openshell-chart`'s wholesale `rm -rf && cp -r` dropped
    the `service.httpPort` Service port (`charts/openshell/templates/service.yaml`,
    `values.yaml`, `tests/service_test.yaml`) added by commit `50b58030` to
    implement OSG-ROUT-13 (WebSocket routing over a dedicated route). That port
    was never upstream - confirmed by diffing the real `opendatahub-io/openshell`
    tags directly (`git diff v0.1.6-rhaiv.2 v0.1.6-rhaiv.4 -- .../service.yaml`
    shows **zero** change upstream). Had this gone out as-is, every dedicated-route
    gateway's sandbox `HTTPRoute` would have forwarded to Service port 8090, which
    would no longer exist, breaking all sandbox-service/WebSocket traffic on
    dedicated routes. Re-applied the patch (template, values, README row, test
    file) on top of the fresh vendor and confirmed `git diff` against `HEAD` shows
    the restored files are byte-identical to the pre-vendor versions except an
    explanatory comment added to the test file. Added the
    [Local patches to the vendored chart](#local-patches-to-the-vendored-chart)
    section so every future bump checks this explicitly instead of trusting the
    wholesale replace.
  - **Why nothing caught this automatically:** `go build`/`go vet`/`go test` all
    passed regardless, because `reconciler_test.go`'s OSG-ROUT-13 assertions only
    check that the reconciler *constructs* the HTTPRoute object pointing at the
    `gatewayServiceHTTPPort` constant - they never render the real chart to check
    the Service actually has that port. And `charts/openshell/tests/*.yaml` (the
    chart's own `helm-unittest` suite, which would have caught it directly) is not
    wired into `make check` or CI at all. Logged as a known gap in the new section
    rather than fixed here (wiring a Helm-unittest runner into `make check` is a
    CI/tooling change, out of scope for a version-bump run).
  - **Skill correction: stale `manifests/gateway/*.yaml` paths.** Step 4 and the
    Contract-surfaces table pointed at
    `components/control-plane/manifests/gateway/{configmap,rbac,networkpolicy}.yaml`,
    which do not exist anywhere in the current tree (confirmed by grep across the
    whole repo). The real architecture renders `gateway.toml` and the Service/RBAC
    objects straight from the vendored chart via `internal/helm/` (`chart.go`,
    `values.go`, `resources.go`). Corrected both sections to point at
    `charts/openshell/templates/` and the real Go files.
  - **Fixture found, added to the do-not-change list:**
    `components/control-plane/internal/otel/metrics_test.go` and
    `specs/platform/control-plane-observability.spec.md` (OBS-CPL-09.01) pass
    `quay.io/opendatahub/odh-openshell-gateway:v0.1.5-rhaiv.2` as an arbitrary
    `GATEWAY_IMAGE` example string to prove the metric reports the configured
    value verbatim - not a real pin, and two minor versions behind besides. The
    footprint discovery grep flags it because it matches
    `odh-openshell-gateway:`.
  - **Missed pin found by manual spot-check, not by any grep in the table:**
    `specs/platform/global-architecture.spec.md`'s API-compat note cites the
    gateway version **without the leading `v`** ("gateway 0.1.6-rhaiv.2"). None
    of the three discovery greps match a bare `<major>.<minor>.<patch>-rhaiv.<n>`
    with no `openshell-gateway:`-style prefix on the same line, so this file
    silently kept the old pin after every grep in the table came back clean.
    Added a fourth discovery grep for the bare form and a note on this file's
    row in the footprint table.
  - **Range triage (v0.1.6-rhaiv.2 -> v0.1.6-rhaiv.4, 60 commits across two rhaiv
    patches, same NVIDIA base v0.1.6):** All upstream changes besides the
    already-known OCSF schema-version deprecation (relaxed validation, still
    unused by HyperShell - confirmed no `ocsf`/`schema_version` reference
    anywhere in `components/control-plane`) were dependency bumps, CI, tests, and
    docs. No Sandbox-API-version change (`agents.x-k8s.io/v1beta1` still primary,
    `v1alpha1` still the only fallback), no RBAC diff (`clusterrole.yaml`/`role.yaml`
    byte-identical to the prior vendor), no credential-driver or OIDC change, no
    gRPC/proto surface change requiring a console bump.
  - **Console unchanged.** No proto change in range; `OPENSHELL_CONSOLE_DIGEST`
    left as-is. Issue #760/#752 (console dashboard one release behind, blocked on
    no `quay.io` network access from this sandbox) is unrelated to this bump and
    still open; added no new comment since nothing changed for it this run.
  - **Issue #809 (gateway refuses to start without an auth mechanism) still open,
    still applies verbatim** at `v0.1.6-rhaiv.4` - this run did not touch
    `ValidateRenderedGatewayConfig`. Commented on the issue noting the new target
    tag, consistent with prior bumps.
  - **Superseded PR #923** (`implementer/update-openshell-v0.1.6-rhaiv.3`, opened
    by the same bot, same base branch, strictly older full version) per the usual
    close-after-confirm flow.

- **Skill correction (2026-11-01, duplicate-PR pollution across runs):** This
  scheduled run resolved the same target (`v0.1.6-rhaiv.2`) as the prior run and
  found that the prior run's PR, `#874`, was still open and already current -
  `v0.1.6-rhaiv.2` is still the latest stable midstream tag today, nothing on
  `main` had changed that affects the footprint, and `#874`'s triage/spec work
  was already complete and correct. Opening a fifth PR would have been an exact
  duplicate. Checked the branch-name history instead of just the version
  resolution step and found three more stale, still-open PRs from the same
  branch-naming pattern that earlier runs never closed or even flagged:
  `#810` (`rhaiv.4`), `#822` (`rhaiv.0`), `#845` (`rhaiv.1`) - each superseded by
  the next day's run, none mentioning the others. This is the
  create-and-ignore anti-pattern the repo's own AGENTS.md warns against
  ("Reconcile, don't create-or-skip"), just applied to PRs instead of resources.
  Fix: added a "check for an already-open PR" step right after the version
  exit-condition (see above) that greps open PRs for the
  `implementer/update-openshell-` branch prefix before creating a new one, skips
  opening a duplicate when one already matches the resolved target, and
  requires a new PR's body to call out any older open PRs it supersedes so a
  human can clear them in one pass. This run took no bump action: no new
  branch, no new PR. It left a comment on `#874` noting (a) the target is
  still current, (b) the three stale superseded PRs for a maintainer to close,
  and (c) that `#874`'s failing "Unit / Shell" check is a pre-existing,
  unrelated flake in `scripts/funnel-dispatch_test.sh` (reproduced identically
  against `main` HEAD with no OpenShell-related changes applied, and also seen
  failing on unrelated branches such as `konflux/references/main` in the same
  CI window) - not something the version bump introduced, and not something
  this skill's scope covers fixing. Pushed this skill correction itself as a
  new commit onto `#874`'s existing branch rather than opening a dedicated PR
  for a documentation-only change, since `#874` was already open, already
  about this exact version, and still unmerged.

- **v0.1.6-rhaiv.2 (2026-10-31, v0.1.5-rhaiv.3 -> v0.1.6-rhaiv.2, no-arg scheduled run):**
  Mechanical pin bump. This run's sandbox had a full Go toolchain and `make`
  present as binaries, but `make` itself could not spawn `/bin/sh` for any
  recipe (`make: /bin/sh: Operation not permitted` on every target, including
  trivial ones) - same symptom as the 2026-10-23 sandbox-limits entry's item 2,
  but this time Go build/vet/test ran fine directly via the Bash tool, and
  every `make check` sub-check's underlying `python3`/`scripts/*.sh` command
  ran fine when invoked directly (not through `make`). `go build/vet/test`
  (control-plane) and all nine `make check` components (forbidden-terms,
  kind-conformance, dependency-pins, ci-components, deploy-orphans,
  dependency-age, sync-openshell-version check mode, cli-drift via
  `generate-tui.sh --check` + `generate-cli.sh --check`, spec-ids,
  ci-impact-scopes, release-bundle, coverage-report) passed when run as their
  underlying commands. Lesson for the footprint/verification sections: treat
  "`make` works" and "`make`'s recipes can run a shell" as two separate facts
  to probe, not one.
  - **Step 0:** `needs-decision` issue #809 (OpenShell's `require authentication
    or explicit development opt-in` startup gate, from rhaiv.4 forward) has only
    bot comments (two prior scheduled-bump status updates), no human reply yet -
    skipped per the "no non-bot comment" rule. Target resolved directly from the
    stable midstream tag list.
  - **Triage:** 57 commits over the range. Diffed `*.proto` and `deploy/helm` in
    a scratch clone (the GitHub compare API truncates at 300 files and would
    have hidden most of this). Confirmed every proto change
    (`compute_driver.proto` `SuspendSandbox`/`SuspendSandboxRequest`,
    `isolation_backend.proto` boundary-prep wording and the
    `allow_cold_start_fallback` -> `restart_if_restore_fails` rename,
    `openshell.proto` `SuspendSandbox`/`ResumeSandbox` RPCs and
    `SANDBOX_PHASE_SUSPENDING`/`SUSPENDED`, `sandbox.proto` supervisor
    middleware binding policy, `sandbox_protocol.proto` supervisor takeover
    and recovery-timeout fields, `supervisor_host.proto` the whole supervisor
    HA/pool message set) is additive only: new RPCs, new messages, new optional
    fields, or a rename confined to the compute-driver/isolation-backend SPI
    that HyperShell does not implement (`grep -rn
    "compute_driver\|isolation_backend\|SuspendSandbox\|ResumeBoundary\|allow_cold_start_fallback"
    --include=*.go --include=*.proto .` returns nothing). Mechanical for the
    gRPC/proto contract surface.
  - **New opt-in chart features, not adopted:** shared supervisor pool/HA
    (`supervisor.replicas`, `.autoscaling`, `.podDisruptionBudget`,
    `.affinity`, `recoveryTimeoutSeconds`, all gated on `gatewayConfig`
    selecting `supervisor_topology = "gateway"`), additional destination-CA
    trust (`supervisor.network.additionalCaConfigMapName`, gates new
    ClusterRole/Role `configmaps` get/create grants and a new volume/mount),
    opaque hashed service-routing hostnames (`server.serviceHostnameFormat`,
    opt-in, default `""` preserves the existing readable hostname format
    byte-for-byte), and required-middleware-binding enforcement
    (`SupervisorMiddlewareService.binding_policy`/`bindings`). Confirmed with
    `grep -rn "supervisor_topology\|additionalCaConfigMapName\|serviceHostnameFormat"
    components/ charts/ specs/` that HyperShell's Helm values builder sets none
    of these, so the chart renders its unconditional/previous-default behavior
    and no new RBAC renders. The hashed-hostname feature exists upstream to let
    several same-named gateways share one wildcard cert/domain; it does not
    apply to HyperShell's own per-tenant-namespace routing design (each
    gateway's hostname is already disambiguated by its own `gw-<ns>` label or
    its own opted-in domain subtree - see `openshell-gateway-routing.spec.md`),
    so there is nothing to adopt here, not just "not yet adopted."
  - **Unconditional chart change, verified safe:** every gateway pod gains a
    `gateway-state` `emptyDir` volume mounted at `/var/lib/openshell-state` and
    an `XDG_STATE_HOME` env var (used to stage supervisor trust material).
    `components/control-plane/internal/helm` tests (which assert on rendered
    chart output) still pass unmodified - no TOML key spacing or pod-spec
    assertion needed updating this run.
  - **needs-decision, still open (not newly filed):** issue #809's auth-gate
    finding still applies verbatim at `v0.1.6-rhaiv.2` - `fix(gateway): require
    authentication or explicit development opt-in` (#4821) is commit
    `7b0f8ae0` in this range. Added a status comment to #809 noting it still
    applies at this tag, matching the pattern of the two prior bot comments on
    that issue. Not resolved in this PR; still awaiting a maintainer's auth
    posture decision.
  - **Console:** not bumped. `OPENSHELL_CONSOLE_DIGEST` is still pinned to
    dashboard release v0.1.1. The dashboard has since cut v0.1.3 (release line
    0.1, matches our new gateway's `0.1.6` line), which is explicitly "tested
    on 0.1.6" and adds client support for the new suspend/resume RPCs - more
    relevant than the v0.1.2 already tracked by open issues #760/#752. This
    run hit the same `quay.io` unreachable gap as every prior run since
    2026-10-23 (`curl`/`WebFetch` to `quay.io` and `ghcr.io` both fail at
    connect, "Permission denied"/`EACCES`; only `github.com` via `git`/`gh`
    works). Added a comment to #760 naming v0.1.3 instead of filing a new
    duplicate issue. The console's old proto surface still parses v0.1.6
    responses fine (every proto change this run is additive), so this is a
    missing-feature gap, not a broken one - the Sandboxes tab will not hang.
  - **Footprint fix:** `specs/platform/openshell-gateway-credentials.spec.md`'s
    footprint row still described "example manifests" to bump, but the file no
    longer contains any image/version pin (confirmed via `grep -n "image\|v0\.\|v1\."`
    returning nothing) - a prior rewrite removed them and the row was never
    corrected. Updated the row's note instead of continuing to check a file
    with nothing left to check.

- **v0.1.5-rhaiv.3 (2026-10-27, v0.1.5-rhaiv.2 -> v0.1.5-rhaiv.3, no-arg scheduled run):**
  Clean mechanical bump. Pins and chart updated; the Python policy checks that make up
  `make check` (`check_forbidden_terms`, `check_dependency_pins`, `check_ci_components`,
  `check_deploy_orphans`, `sync_openshell_version` check mode, `check_spec_ids`,
  `check_mergify_scopes`, `test_release_bundle`, `test_coverage_report`,
  `test_sync_openshell_version`) all pass run directly. `go build/vet/test` and
  `check-cli-drift` could not run (no Go toolchain in this runtime, see the 2026-10-23
  sandbox-limits entry) - only one `.go` file changed
  (`tests/e2e/cli_test.go`, a string-literal image-tag bump), so this is a recorded gap
  for CI/a human reviewer to close, not a blocker.
  - **Step 0:** no `needs-decision` issue named a gateway version; #366 is stale/superseded,
    and #760/#752 are console-only. Resolved the gateway target directly from the tag list.
  - **Triage:** `opendatahub-io/openshell` compare API (not a scratch clone - only 24 commits,
    well under the 300-file API cap) showed 24 commits, same NVIDIA base (`v0.1.5`), no
    `.proto` file touched. One feature-sized change,
    `feat(kubernetes): host sandboxes on the shared supervisor` (#4702), adds a chart
    Deployment/Service/NetworkPolicy and conditional RBAC in `peer-role.yaml`, all gated on
    `gatewayConfig["openshell.drivers.kubernetes"].supervisor_topology == "gateway"`.
    Confirmed `grep -rn supervisor_topology components/ charts/ specs/` has no hit outside
    the vendored chart, so the feature is inert for HyperShell; **not adopted**, same
    disposition as the equivalent opt-in feature noted in the v0.1.5-rhaiv.2 entry. The
    remaining commits are build/CI/doc/dependency hygiene (podman timeout, a server lock-wait
    bound, rpm lockfile refreshes for the Konflux build images, snap publishing, Windows
    test repair) - mechanical.
  - **RBAC:** confirmed no escalation needed - the new conditional grants
    (`services`/`secrets` get on the supervisor's own named objects) never render because
    `supervisor_topology` is unset, and the unconditional chart RBAC (runtimeclasses,
    priorityclasses, pvc, services, secrets, networkpolicies, etc.) was already present in
    `controller-rbac.yaml` from earlier bumps.
  - **Console:** not bumped. `OPENSHELL_CONSOLE_DIGEST` still pins dashboard release v0.1.1;
    the newest release on line 0.1 is v0.1.2 (confirmed reachable via
    `gh api repos/Gkrumbach07/openshell-dashboard/releases`), matching what issues #760 and
    #752 already describe. `quay.io` is still unreachable from this runtime (`curl` to
    `quay.io:443` gets "Permission denied" at connect) so the digest still cannot be
    resolved here; left to whoever can resolve #760/#752, not duplicated as a new issue.
  - **Footprint gap found and fixed:** `components/pr-test/e2e-openshell-roks.sh`'s
    `GW_IMAGE`/`GW_SUPERVISOR_IMAGE` defaults were still `0.1.5-rhaiv.0` - unchanged across
    *two* prior bumps (rhaiv.0 -> rhaiv.2 -> this one). Root cause: both discovery greps in
    [Version footprint](#version-footprint) match the `odh-openshell-*` quay names, but the
    ROKS mirror convention drops the `odh-` prefix
    (`$REG/openshift/openshell-gateway:<TAG>`), so neither grep ever surfaced this file. Added
    a third discovery grep for the unprefixed mirror name and a note on the table row so the
    next run does not silently carry a two-bumps-stale ROKS default forward again.
  - **ibm-cluster mirror digests:** same quay.io gap as the rhaiv.2 run - the three
    `skopeo copy` source references went tag-only (not paired with the old rhaiv.2 digest)
    with a comment to resolve and pin before mirroring, per the documented fallback.

- **v0.1.5-rhaiv.2 (2026-10-23, v0.1.5-rhaiv.0 -> v0.1.5-rhaiv.2, no-arg scheduled run):**
  Pins and chart bumped. Could not run `go build/vet/test` or `make check` this run
  (see the sandbox-limits entry below); the Python policy checks that make up
  `make check` were run directly instead and all passed. No `.go` files changed, so
  the Go build surface is unaffected by this bump.
  - **Triage method:** `opendatahub-io/openshell` has not cut a `v0.1.6` NVIDIA-base
    release yet, so rhaiv.1/rhaiv.2 are not "Red Hat patches on a released base" -
    they are 440 commits merged from `upstream/main` (pre-release) plus a handful of
    `CARRY:` midstream-only commits. There is no NVIDIA release note to read for this
    range; triage the midstream repo's own commit log instead
    (`git log --oneline <old>..<new>` in a scratch clone) and classify by commit
    message against the contract surfaces.
  - **Classification:** no `.proto` file changed (confirmed via `git diff --stat
    <old> <new> -- '*.proto' deploy/helm` in the scratch clone). The bulk of the
    561-line `openshell-server` diff is additive OCSF audit-event plumbing
    (`feat(auth): emit OCSF ... events`, `refactor(auth): share audit helpers`)
    threaded through `multiplex.rs`/`grpc/sandbox.rs`/`grpc/workspace.rs` - no
    authorization semantics changed, confirmed by reading each commit's diff
    summary, not just its message. Mechanical.
  - **New opt-in chart feature, not adopted:** `feat(kubernetes): deploy shared
    supervisor mode` (#4695) adds `charts/openshell/templates/supervisor.yaml`, a
    Deployment gated on `gatewayConfig.openshell.gateway.supervisor_topology ==
    "gateway"`. HyperShell's helm values builder never sets `supervisor_topology`,
    so the template renders nothing; confirmed with
    `grep -rn supervisor_topology components/ charts/ specs/` (no hits outside the
    vendored chart). No RBAC change accompanies it (checked by diffing the chart's
    `role.yaml`/`clusterrole.yaml`/etc. between the two tags - no diff).
  - **Console:** a newer dashboard release (`v0.1.2`, still release line `0.1`) exists
    on top of the currently pinned `v0.1.1`, but its image digest could not be
    fetched this run (see sandbox-limits entry) - deferred, not adopted. Filed as a
    `needs-decision` follow-up issue instead of silently keeping the stale pin or
    guessing the digest.
  - **Digest hygiene:** three `ibm-cluster/SKILL.md` ROKS mirror `skopeo copy`
    commands carried a real `tag@digest` source pinned to the *old* tag. Bumping
    the tag text while keeping the old digest would have mirrored the old image
    under the new tag's label - worse than not bumping at all. Replaced with a
    tag-only source reference (matching this repo's own documented fallback
    convention in `scripts/ci/swap-openshift-images-by-digest.sh`: "baseline images
    may fall back to the tag when no digest is available; that fallback is recorded
    rather than silent") plus a comment telling the operator to resolve and pin the
    digest before mirroring. The one illustrative (non-executed) digest example in
    `data-model.spec.md` was normalized to the `@sha256:...` placeholder style
    already used in `openshell-gateway.spec.md`, rather than left stale.

- **Sandbox limits for this skill's own agent runtime (2026-10-23, discovered
  during the v0.1.5-rhaiv.2 run):** the scheduled `update-openshell` agent run
  executed in an environment with three gaps versus a developer workstation:
  1. **No outbound network except `gh`/`git` to `github.com`.** Direct `curl`/
     `WebFetch` to any other host (quay.io, registry.redhat.io, pypi.org, even
     GitHub Actions' own log-storage CDN) fails at TCP connect with "Permission
     denied". This means the Quay tag API digest-lookup trick from earlier entries
     does not work here - only GitHub-hosted metadata (tags, releases, commit
     diffs via a scratch clone) is reachable. When digests are genuinely needed
     (a console bump, or refreshing a real digest literal) and this gap is hit,
     defer that specific item as `needs-decision` rather than fabricating or
     reusing a stale digest; do not block the rest of the mechanical bump on it.
  2. **`make` cannot run at all** (`make: /bin/sh: Operation not permitted` on
     every recipe, even `echo`). Do not depend on any `make` target in this
     runtime. Instead run the underlying commands directly: `git clone --depth 1
     --branch <tag> <chart repo>` + `cp -r .../deploy/helm/openshell charts/openshell`
     + `git apply --directory=charts/openshell` of each `charts/patches/*.patch`
     in name order for chart vendoring (no em-dash rewrite), `python3
     scripts/sync_openshell_version.py --stamp` for the pin sync, and each
     `make check` sub-check's underlying `python3 scripts/check_*.py` /
     `python3 -m unittest scripts/test_*.py` command individually.
  3. **No Go toolchain** (`go: command not found`, no `/usr/local/go/bin`). Cannot
     run `go build/vet/test`, `make check-cli-drift`, or the Helm `values_test.go`
     assertions in this runtime. When a bump touches no `.go` files (as here),
     this is a recorded gap, not a blocker: the Python policy checks catch the
     pin/chart/spec drift this skill actually produces. A bump that *does* need a
     Go-level check (RBAC escalation, `values_test.go` TOML drift, a config schema
     change) must get that verification from a human reviewer or CI on the PR
     instead of this agent run.

- **Console v0.1.1 (2026-10-22, console-only update, no-arg run):** OpenShell
  stayed at v0.1.5-rhaiv.0, the latest midstream tag. The console moved from
  `sha-71335e5` to dashboard release v0.1.1
  (`sha256:880cd6b6ce87faf99d7edd55b660a11248c4c7a3c38438592556b89af13b3f2f`,
  "tested on 0.1.4", line 0.1). `go build/vet/test` and `make check` pass.
  - **Step 1 gap (fixed):** the exit rule stopped the run when the OpenShell tag
    matched, so a stale console was never reached. Step 1 now resolves the
    console target first and runs a console-only update when the pin differs.
  - **Step 0:** issue #366's latest human comment still names no version; skipped.
  - **Env contract:** every console variable the control plane sets (`PORT`,
    `OPENSHELL_GATEWAY_URL`, `GATEWAY_CA_CERT`, `GATEWAY_CLIENT_CERT`,
    `GATEWAY_CLIENT_KEY`, `AUTH_*`, `ADMIN_ROLE`, `LOGOUT_URL`) keeps its meaning
    in v0.1.1, and no new one is required. The dashboard probe is a TCP check, so
    the new `/api/v1/healthz` route needs no change.
  - **Trial:** on `amarin-hyp0-v0.1.5` (hyp0-spoke2) the v0.1.1 pod went Ready
    and logged `gatewayReleaseLine=0.1`; the login redirect works. A signed-in
    sandbox create from the console was not checked.
  - **Spec:** `openshell-gateway-console.spec.md` Prerequisites now name the
    release tags and the release-line rule instead of only `sha-<short>` builds.

- **Skill correction (2026-10-22, stale console):** Step 3b bumped the console
  only on a breaking proto change, so v0.1.5-rhaiv.0 shipped with `sha-71335e5`,
  a `main` build from 2026-09-23. That build is older than dashboard releases
  v0.1.0 and v0.1.1 and 34 commits behind `main`. Live on hyp0
  (`amarin-hyp0-v0.1.5`), the console worked but lacked everything since the
  dashboard's OpenShell 0.1.2 parity work, such as the Create sandbox form's
  advanced options and driver config. The dashboard publishes releases per
  gateway release line (its ADR 0005), so Step 3b now runs on every bump and pins
  the newest release of the line by digest. Live findings from the same check,
  for the next run's triage:
  - v0.1.5 gateways refuse a caller's sandbox driver config (`openshell sandbox
    create --driver-config-json`, or the console's driver config field) with
    "caller driver config is disabled; a gateway administrator must enable
    allow_driver_config". A plain `sandbox create` and the console's CPU and
    memory fields work. HyperShell does not set `allow_driver_config`; it is
    `needs-decision` if users need per-sandbox driver config.
  - A console-created sandbox and a CLI round trip (create, exec, delete) both
    work on v0.1.5-rhaiv.0 under Kata, once each node's CRI-O has loaded the Kata
    runtime handlers (a ROKS cluster setup issue, not a HyperShell one).

- **v0.1.5-rhaiv.0 (2026-10-22, v0.1.3-rhaiv.3 -> v0.1.5-rhaiv.0, no-arg run = latest stable):**
  Pins and chart bumped. `go build/vet/test` and `make check` pass with no code changes.
  Live e2e NOT run.
  - **Step 0:** issue #366's latest human comment still names no version; skipped.
  - **Triage method:** the GitHub compare API caps at 300 files and hid most proto
    changes. Fetch both midstream tags into a scratch clone
    (`git fetch --depth 400 <repo> tag <old> tag <new>`) and run
    `git diff --stat <old> <new> -- '*.proto' deploy/helm` instead.
  - **Proto:** `openshell.proto` grew ~260 lines, but only additions (new config-push
    RPC `PeerNotifyConfigUpdate`, token-grant and endpoint-failure messages). The only
    removed lines were comments. Console image unchanged.
  - **Pod label/annotation allowlist (NVIDIA #4497) and reserved
    `internal.openshell.ai/` prefix (#4626):** not affected. HyperShell's
    `SandboxTemplate` kind has no labels or annotations fields, and nothing in the
    repo sets OpenShell `SandboxTemplate.labels/annotations`. The external console
    image was not checked; verify sandbox create from the console live.
  - **OCSF file rename `.log` -> `.jsonl` (#4263):** no HyperShell collector matches
    `openshell-ocsf.*`; nothing to change.
  - **Chart:** gateway container gains `seccompProfile: RuntimeDefault` (Kind supports
    it, unlike AppArmor). The certgen hook now reads `pkiInitJob.securityContext` with
    `runAsNonRoot: true`; safe because the gateway image runs as `User=1000:1000`
    (checked from the image config blob). New optional `server.dataStorageSize` /
    `dataStorageClass` values, not adopted. No RBAC template changes.
  - **Not adopted (opt-in features):** supervisor config push
    (`config_delivery_mode = "push"`), OCSF-over-OTLP export, gRPC server reflection.

- **Skill correction (2026-10-16, workload-image pin drift):** The skill still
  pointed to an unused `defaultSandboxImage` Go constant and the old community
  base image, although the vendored chart used `nvcr.io/nvidia/base/ubuntu:24.04`.
  The e2e suite omitted `--from`, so it inherited the gateway default while Kind
  could preload an unrelated image. Derive `OPENSHELL_SANDBOX_IMAGE` from the
  vendored chart, check it in `make check`, and use it explicitly for e2e and
  preload. Corrected contradictory instructions that called the controller
  manifest the source of truth instead of `OPENSHELL_VERSION`.

- **v0.1.3-rhaiv.3 (2026-10-15, v0.1.2-rhaiv.7 -> v0.1.3-rhaiv.3, no-arg run = latest stable):**
  Pins and chart bumped. Tests pass (`go build/vet/test`, `make check`). Live e2e NOT run.
  - **Step 0:** no human version direction on any open `needs-decision` issue. Issue #366's
    latest non-bot comment ("Reopening...") names no version, so it was skipped as malformed.
  - **Makefile bug (fixed):** `vendor-openshell-chart` used `sed -i` without a suffix. BSD sed
    (macOS) fails, so the em-dash strip step never ran and the echo was skipped. Now uses
    `perl -pi`, which works on both macOS and Linux.
  - **Digests:** `skopeo inspect` fails on macOS unless you pass `--override-os linux --override-arch amd64`.
    Simpler: read the index digest from the Quay tag API
    (`https://quay.io/api/v1/repository/opendatahub/odh-openshell-<name>/tag/?specificTag=<TAG>`,
    field `manifest_digest`). Index digests match the footprint format.
  - **Helm test drift:** the new chart renders TOML as `key = value` (one space, no alignment).
    Two assertions in `components/control-plane/internal/helm/values_test.go` were updated.
    The values paths (`server.defaultRuntimeClassName`, `sandboxRuntime.image.*`) still work.
  - **RBAC:** the chart's new grants (namespaces, tokenreviews, nodes, runtimeclasses,
    priorityclasses, pods, events, services, networkpolicies, secrets, serviceaccounts, PVCs)
    are all already in `controller-rbac.yaml`. No RBAC change was needed.
  - **Console image unchanged:** no `.proto` file changed upstream, so the console digest stays.
  - **Sandbox API:** `agents.x-k8s.io/v1beta1` is still primary in the chart. `v1alpha1` is
    only a preflight fallback. The `v1beta1` note in the specs still holds.
  - **Footprint gap:** `make sync-openshell-version` covers `controller.yaml` and the
    capability labels in four overlays. `tests/e2e/cli_test.go`, `gcp-cluster/SKILL.md`, and
    the ROKS mirror lines were not in the old table. They were added.
  - **Needs-decision (not adopted, verify live before deploy):**
    1. Upstream separated sandbox identity from TLS (NVIDIA #3110). Check that sandbox
       client TLS (`openshell-client-tls`, see `console.go`) still works on a live cluster.
    2. Supervisor readiness probe moved from `exec` to `tcpSocket:5501` (NVIDIA #3700).
       Check that the sandbox NetworkPolicy does not block kubelet on 5501.
    3. New opt-in gateway OCSF JSONL output (`ocsfLog.enabled: false` by default). Not adopted.
    4. `fix(cli)!` changes CLI upload behavior. This is client-side only, but the e2e must run.
    5. Live validation is still needed (Kind or ROKS e2e). Unit tests cannot prove the sandbox path.

- **v0.1.2-rhaiv.7 (2026-10-08, v0.1.2-rhaiv.0 -> v0.1.2-rhaiv.7, user-directed):**
  Clean mechanical bump. NVIDIA v0.1.2 release notes cover only docs, supervisor network fix,
  homebrew config migration, sandbox reaper perf - no contract surface changes. No RBAC
  escalation (runtimeclasses/priorityclasses/pods were already in controller-rbac.yaml from
  v0.1.2-rhaiv.0). `go build/vet/test` and `make check` all passed with no code changes.
  Footprint: OPENSHELL_VERSION, deploy/base/control-plane/deployment.yaml,
  deploy/base/platform-resources/controller.yaml, deploy/ibm/kustomization.yaml,
  components/pr-test/e2e-openshell-roks.sh, specs/platform/openshell-gateway.spec.md,
  specs/platform/data-model.spec.md, specs/platform/openshell-gateway-credentials.spec.md,
  specs/platform/openshell-image-auto-update.spec.md, skills/deploy/ibm-cluster/SKILL.md,
  skills/deploy/deploy-cluster/SKILL.md, skills/deploy/gcp-cluster/SKILL.md,
  charts/openshell/ (vendored via make vendor-openshell-chart).
  Digests: gateway sha256:3d1a91222f402567662178944640985dbb1ae4958c8c8c0096d3bbd2eb7c2c16,
  supervisor sha256:7e81f0c38e18c076472ec2364494c3ae6481d421b60d771e0f04f21039e7ef8e,
  sandbox sha256:9188961848d3952f6343132a1746e18cf862f106454a3cb803c12ddfd5b7990a.
  Console image unchanged (no proto surface change in v0.1.2 rhaiv patches).
  Issue #366 not closed - it predates this run and remains open tracking the rhaiv.2
  contract-surface issue; that issue's notes are superseded by the clean rhaiv.7 bump.

- **Skill correction (2026-09-30, rhaiv-exit-condition bug):** Agent ran the nightly
  update-openshell job with current pin `v0.1.2-rhaiv.0` and latest midstream tag
  `v0.1.2-rhaiv.2`. It correctly fetched both, but then concluded "no update needed"
  because the NVIDIA upstream base release (`v0.1.2`) already matched the current pin's
  base. The agent conflated the triage BASE version comparison (Step 2, for finding
  release notes) with the update trigger. Root cause: the skill had no explicit exit
  condition comparing FULL midstream tags; the NVIDIA base-version check appeared to be
  the deciding gate. Fix: added an explicit "Exit condition" block in Step 1 that mandates
  comparing full tag strings (including rhaiv suffix) and explicitly states the NVIDIA
  base comparison is triage-only, not the update trigger. A rhaiv patch bump on the same
  NVIDIA base is always an update.

- **v0.1.2-rhaiv.0 (2026-09-28, v0.0.116-rhaiv.6 -> v0.1.2-rhaiv.0, triggered by Step 0 / issue #366):**
  This is the first minor-version midstream bump (0.0.x -> 0.1.x). Triggered automatically:
  Step 0 found issue #366 (`needs-decision`, filed 2026-09-25) with a human reply from
  `markturansky` ("Midstream has v0.1.2-rhaiv.0 as the latest tracking upstream 0.1.2").
  - **Mechanical pin bump only.** `go build/vet/test` and `make check` all passed with no
    code changes. The breaking upstream changes (`refactor(proto)!: use well-known time types`
    #3113, `fix(policy)!: require explicit L7 append targets` #3380, Agent Sandbox v1.0.3)
    are in the NVIDIA upstream and visible in `opendatahub-io/openshell` commit history,
    but the HyperShell control-plane build did not break - the generated proto in
    `components/api-server/proto/` and the gateway configmap templates did not need changes
    to compile and pass tests at this version.
  - **`needs-decision` deferred:** The Agent Sandbox API version bump (v1.0.x, potentially
    off `v1beta1`) remains unverified against the live image. Flag for next ROKS deploy.
  - **Step 0 worked as designed.** The skill auto-detected issue #366's human reply, extracted
    `v0.1.2-rhaiv.0`, ran the full workflow, and closed the issue on success.
  - **opendatahub-io/openshell has no GitHub Releases, only tags.** Use `gh api repos/opendatahub-io/openshell/tags`
    (not `/releases`) to enumerate available versions. Attempting `/releases/tags/<tag>` returns 404.
  - **Image digests:** Use `skopeo inspect --no-creds docker://quay.io/opendatahub/odh-openshell-gateway:<TAG>`
    to retrieve the manifest digest. If skopeo is unavailable, the Quay v1 tag API returns the
    `manifest_digest` field for a given `specificTag` query parameter.
  - **Chart vendoring is required on every bump.** `charts/openshell/` must be
    replaced from the upstream tag. If it's stale, the Dockerfile packages the old
    chart silently - new RBAC rules, value schema changes, and template fixes are
    not applied even though the image tag was bumped. Run `make vendor-openshell-chart`
    after editing `OPENSHELL_VERSION` (see Step 3a).
  - **Chart RBAC escalation.** v0.1.2 added a `node-reader` ClusterRole (grants
    `runtimeclasses` get, `priorityclasses` get) and a sandbox Role (grants `pods`
    create/delete/patch). Both had to be added to `controller-rbac.yaml` to avoid
    RBAC escalation errors on apply. On every bump, scan the new chart's RBAC
    templates and cross-check against the controller's ClusterRole.
  - **Console image must be checked when proto surfaces change.** v0.1.2 changed
    the workspace/sandbox gRPC proto (`refactor(proto)!: use well-known time types`
    #3113). The old console image (`sha-978bcb5`) could not parse v0.1.2 gateway
    responses - the sandbox list UI showed an infinite loading spinner with no
    error. Updated to `sha-71335e5` (built 2026-09-23,
    `sha256:1d36331138c37aa75285869a21d2aa35ebdab5b1f6980f028b28df405ec5a927`).
    The console pin now lives only in `OPENSHELL_CONSOLE_DIGEST`;
    `make sync-openshell-version` stamps it into `HYPERSHELL_CONSOLE_IMAGE` in
    `deploy/base/platform-resources/controller.yaml`. See Step 3b.
  - **`appArmorProfile` in Kind.** v0.1.2 chart sets
    `securityContext.appArmorProfile: type: RuntimeDefault` on pods. Kind does not
    support AppArmor, so pods fail to schedule. Suppressed via a Helm values
    override in the control plane's values builder. On future bumps, check whether
    the chart adds new Linux security context fields that Kind does not support.

- **Skill correction (2026-09-25, HYPERSHELL-301):** Skill had two structural
  errors discovered during build-agent work:
  - Wrong source repo: skill pointed to `NVIDIA/OpenShell` for tag discovery, but
    the deployed images (`quay.io/opendatahub/odh-openshell-*`) come from the
    `opendatahub-io/openshell` midstream with `v0.0.NNN-rhaiv.M` tag format. The
    NVIDIA repo is still needed for release-note triage but is NOT the image source.
    Correct command: `gh api repos/opendatahub-io/openshell/tags --jq '[.[] | select(.name | test("^v[0-9]"))] | .[0].name'`
  - Wrong source-of-truth file path: skill said `deploy/base/controller.yaml`
    (does not exist). Correct path: `deploy/base/platform-resources/controller.yaml`
    (the former `control-plane/deployment.yaml` duplicate was removed).
  - Added build-agent track for testing unmerged upstream branches/commits.
  - Current pin at time of correction: `v0.0.116-rhaiv.6`; latest midstream: `v0.0.116-rhaiv.15`.

- **v0.0.109 (2026-08-19, second run, 0.0.106 -> 0.0.109; validated on ROKS):**
  Unlike 106, this bump was NOT config-schema-neutral - three regressions only
  surfaced running the full ROKS e2e (`components/pr-test/e2e-openshell-roks.sh`),
  which ended at **22/22 passing**. Pin-only diffing would have missed all three;
  the lesson is to run the live sandbox e2e on a version bump, not just `make check`.
  - **Sandbox client TLS is required in `combined` topology.** A prior mTLS-removal
    sweep had conflated two distinct concerns and deleted BOTH: (A) external-client
    mTLS (`client_ca_path`, `tls-client-ca` volume) - correctly removed for
    Route+OIDC; and (B) sandbox client-TLS provisioning (`client_tls_secret_name` +
    the `openshell-client` cert-manager Certificate) - **wrongly** removed. 0.0.109's
    Combined topology needs (B) so sandbox runners get `OPENSHELL_TLS_CA` to verify
    the gateway server cert; without it the sandbox agent crash-loops on
    `OPENSHELL_TLS_CA is required`. Restored the `openshell-client` Certificate in
    `components/control-plane/internal/gateway/reconciler.go` and
    `client_tls_secret_name` in `manifests/gateway/configmap.yaml`, each with a
    comment stating it is internal sandbox↔gateway TLS, NOT external mTLS.
  - **StatefulSet/Deployment collision.** `manifests/gateway/statefulset.yaml` was
    still in the deploy `order` slice alongside the Deployment, racing it and
    leaving an orphaned crash-looping `openshell-gateway-0`. Removed the entry from
    the order slice in `reconciler.go` and `git rm`'d the file (spec: "Always
    Deployment"). Verify a fresh tenant NS has a Deployment and no StatefulSet.
  - **Workspace membership is a second, non-claim-derived authz layer.** 0.0.109
    gates `sandbox create` on BOTH the OIDC role AND an explicit workspace
    membership record. A standard `openshell-user` is not implicitly a member of
    `default`, so create fails with `not a member of workspace 'default'` until an
    admin runs `openshell workspace member add --workspace default --subject <sub>
    --role user`. Added that grant to the ROKS e2e's developer-RBAC step (mirrors
    `tests/e2e/e2e-openshell.sh`) and documented it in `ibm-cluster/SKILL.md` §5.9.
  - **No downloadable 0.0.109 CLI.** `install.sh` with `OPENSHELL_VERSION=0.0.109`
    404s; only the gateway *container image* is published at 0.0.109. The 0.0.98
    CLI reads the same config format and drives a 0.0.109 gateway fine (and has the
    `workspace` subcommand that the ancient system `/bin/openshell` 0.0.55 lacks),
    so the e2e now defaults `OPENSHELL` to `~/.local/bin/openshell`.
  - **v1beta1 confirmed** (the 106-entry's unverified claim): the running 0.0.109
    gateway serves sandboxes via `agents.x-k8s.io/v1beta1` (agent-sandbox v0.5.5),
    matching the note in `global-architecture.spec.md` / `ibm-cluster/SKILL.md`.

- **v0.0.106 (2026-08-19, initial skill + first run, 0.0.101 -> 0.0.106):**
  - Range 102-106 was mechanically safe for the pin bump; no config-schema,
    Sandbox-API, or credential-driver break observed in the release notes.
  - `needs-decision` surfaced: **v0.0.106 shipped upstream
    "cert-manager external issuer + OpenShift passthrough Route"
    (NVIDIA/OpenShell#2468)**, which overlaps HyperShell's hand-rolled per-tenant
    self-signed CA + passthrough Route. Recorded as a follow-up to evaluate
    adopting upstream's issuer instead of the self-signed root (ties to the PKI
    hardening follow-up and the OIDC-over-mTLS decision). NOT adopted in the bump.
  - `defaultSandboxImage` floats on `:latest` and is not tied to the release tag;
    left as-is, flagged in the footprint.
  - The example tag in `validation_test.go` is a regex fixture, not a pin - do not
    bump it.
  - **Footprint gap found by discovery grep:**
    `specs/platform/openshell-gateway-database.spec.md` was NOT in the original
    footprint table AND pinned the gateway image to a **git SHA**
    (`21da343c9f...`) instead of a semver tag. Normalized it to `0.0.106` and
    added it to the table. Lesson: always run the discovery grep; the table is a
    checklist, not the source of truth.
  - **Historical fact, not a pin:** `openshell-gateway-credentials.spec.md`
    line ~12 ("v0.0.101 introduced pluggable credential storage drivers") must
    not be bumped. Added to the do-not-change list.
  - **`make check` gotcha (cost real time):** two prior spec commits on this
    branch used em dashes (forbidden) and inserted lines that shifted the
    `.forbidden-terms-whitelist.json` line numbers for the Mermaid control-plane
    node ids and an example GitOps path. `make check` failed until em dashes were
    replaced with ` - `
    and the whitelist line numbers were corrected (27/76/77/912 -> 35/84/85/925).
    Now documented in the "Beware the forbidden-terms whitelist" note above.
  - **Build hygiene:** `go build` failed on an unrelated accidental paste (two
    stray URLs appended to `reconciler.go` in the working tree, uncommitted).
    Removing it unblocked the build. Lesson: run `go build`/`go vet`/`go test`
    even for a "docs + pin" change - the working tree may carry unrelated breakage
    the pin bump would otherwise mask.
  - **Unverified claim:** the `v1beta1` Sandbox API-version note (in
    `global-architecture.spec.md` and `ibm-cluster/SKILL.md`) was version-bumped
    to "gateway 0.0.106 prefers v1beta1" by substitution. Release notes 102-106
    show sandbox changes (105 stop/start, 103 policy revisions) but no
    API-version bump, so v1beta1 almost certainly still holds - but this was NOT
    independently verified against the 0.0.106 image. Verify against the running
    gateway on the next ROKS deploy and correct if wrong.
