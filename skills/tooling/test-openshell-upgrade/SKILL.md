---
name: test-openshell-upgrade
description: >
  Live-test that a change which bumps OpenShell upgrades existing gateways in place
  without loss. Runs the base stack on a cluster nobody else reconciles (Kind by
  default), creates gateways, sandboxes and a stored credential on it, then rolls the
  change in and upgrades through target_bundle. Computes the qualification verdict
  (upgrade and service exposure) of specs/platform/openshell-upgrade-qualification.spec.md.
  Use for an OpenShell upgrade PR, "test the upgrade live", or "will existing gateways
  survive this bump".
---

# Test an OpenShell upgrade live

An upgrade PR passes CI on a fresh environment, where every gateway is born on
the new version. This skill tests the other case: gateways that already exist.
It builds two stacks, the **old** one (the base branch) and the **new** one (the
base with the change merged in), and moves a live cluster from one to the other.

All mechanics are in `scripts/openshell-upgrade-test/run.sh`. Its header lists
the phases. State and evidence land in `~/.cache/hypershell-upgrade-test`.

**Only a complete `PASS` qualifies a bump** (CICD-UPQ-01). That is one
`run.sh all` after one `build`, on a qualification target (a disposable
installation on an approved hyp0 cluster, see step 1), against the candidate
images of the PR's head commit, with overall verdict `PASS`. A run on Kind or in
a PR environment is diagnostic: it helps find problems and never qualifies a
bump, whatever its verdict. So is a run with any phase run with
`UPGRADE_TEST_INSECURE_TLS=true`: it did not verify the certificates it
qualifies. A new head commit (a rebase too) needs a new run.

The required checks are listed in `scripts/openshell-upgrade-test/checks.tsv`:
id, scope (upgrade or service exposure), class, fixture, phase, required
evidence. `run.sh verdict` computes the verdict from the saved results only
(`scripts/openshell-upgrade-test/verdict.py`); see "Verdict rules".

**This skill is self-reinforcing.** When a run teaches something, add the check
to `run.sh` or the rule to this file in the same change.

## Steps

### 1. Pick the cluster and pass the preflight

The test swaps the API server and the controller, then restores them. So the
cluster must be one that nobody else reconciles: a `make kind-up` cluster, or a
throwaway environment. Never a GitOps-managed one; Argo CD would revert the swap.

Run every command from a checkout of this repository, on a machine that can
reach the cluster, the HyperShell API and the gateway addresses.

```bash
scripts/openshell-upgrade-test/run.sh doctor
```

`doctor` changes nothing. It checks each thing the test needs and names what is
missing. On a `make kind-up` cluster every input has a working default. On any
other cluster, set the inputs it asks for. The header of
`scripts/openshell-upgrade-test/lib.sh` is the list. The ones a non-Kind cluster
always needs:

| Input | What it is |
|---|---|
| `KUBECONFIG` | Access that may patch Deployments in the HyperShell namespace and read every gateway namespace |
| `UPGRADE_TEST_API_URL` | The HyperShell API |
| `UPGRADE_TEST_OIDC_ISSUER`, `UPGRADE_TEST_USER`, `UPGRADE_TEST_PASSWORD` | A `platform:admin` test user. `UPGRADE_TEST_TOKEN_COMMAND`, a command that prints a token, can replace them for the API, but the exposure probe signs in through the login form and needs the user and password |
| `UPGRADE_TEST_PLACEMENT` | A capability of the cluster that should host the test gateways |
| `UPGRADE_TEST_ALLOWED_CLUSTERS` | The ManagedCluster names the fixtures may use, comma-separated. Required for the `generic` and `openshift-pr` drivers, no default. See "Qualification target" |

A complete exposure run also needs these. Without one, the checks it serves are
`SKIP` and the verdict is `INCOMPLETE`:

| Input | What it is |
|---|---|
| `UPGRADE_TEST_INACTIVE_PLACEMENT` (and `UPGRADE_TEST_INACTIVE_CONTEXT`) | A capability of a second allowed cluster that `HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS` does not permit, for the inactive fixture and the supervisor-restart checks (CICD-UPQ-05), and its kube context when it is not the current one |
| `UPGRADE_TEST_VIEWER_USER`, `UPGRADE_TEST_PLATFORM_ADMIN_USER`, `UPGRADE_TEST_NO_BINDING_USER`, `UPGRADE_TEST_GATEWAY_ADMIN_USER`, each with `_PASSWORD` | Test users for the access-management checks (CICD-UPQ-10). The run binds the viewer and the gateway admin to the gateway itself |
| `UPGRADE_TEST_LEGACY_REF` | The legacy-origin commit of the L1 and L2 fixtures. Default: the parent of the first main commit that added `gateway_service_routing` (CICD-UPQT-01) |
| `UPGRADE_TEST_BROKER_HOSTS`, `UPGRADE_TEST_LEASE_GRACE_SECONDS` | Optional: the sign-in broker hosts whose TLS hop is recorded, and the grace after a lease ends |

Put them in a file and export `UPGRADE_TEST_CONFIG=<file>` so every phase sees
the same values. Ask the user for values you cannot read from the environment;
keep credentials out of the repository and out of your replies.

`doctor` also checks that the API URL and the kube context reach the same API
server: it makes one API request and looks for its operation id in the log of
the API server it would swap. Two local Kind clusters share every
`*.hypershell.localhost` name, so this mix-up is easy to make. After `build`,
every phase stops if the kube context changes.

A `make kind-up` run without the port-443 redirect (`KIND_NO_SUDO=true`, or a
host where `sudo` is not available) serves the cluster on a high host port
instead of 443, so the Kind defaults are wrong. Set `UPGRADE_TEST_API_URL` and
`UPGRADE_TEST_OIDC_ISSUER` with that port
(`https://api.hypershell.localhost:<port>`; the port is in the `kind-up` log
line "Port forwarding not active - overriding OIDC URLs with port suffix").

Done when `doctor` ends with `doctor: ready`.

#### Qualification target

The harness supports three targets (CICD-UPQ-04). Only the first can qualify a
bump:

| Target | Driver | Installation | Fixture clusters | Qualifies |
|---|---|---|---|---|
| Qualification | `generic` | A disposable HyperShell installation in its own namespace on an approved cluster | Approved clusters only | Yes |
| Diagnostic | `kind` | A `make kind-up` cluster | The Kind cluster | No |
| Diagnostic | `openshift-pr` | The PR's ephemeral OpenShift environment | The ManagedClusters that environment registered | No |

The approved qualification clusters are `hyp0`, `hyp0-spoke0`, `hyp0-spoke1`
and `hyp0-spoke2`. The list lives in one place,
`APPROVED_QUALIFICATION_CLUSTERS` in `scripts/openshell-upgrade-test/lib.sh`;
changing it changes the qualification scope and needs review like a spec
change. No other cluster is used for live qualification. The PR environments'
shared cluster is not approved.

For a qualification run:

1. Ask the user for a disposable HyperShell installation in its own namespace on
   `hyp0`, with fixture placement on hyp0 spokes. Its API server and controller
   must be ones nobody else reconciles. The settings of deployed environments
   live in the private deployment repository; ask for it, and never point the
   harness at a shared int, stage or prod installation.
2. Set `UPGRADE_TEST_ALLOWED_CLUSTERS` to the hyp0 clusters the fixtures may
   use, for example `hyp0-spoke1`, and `UPGRADE_TEST_PLACEMENT` to a capability
   that selects only those clusters.
3. Run `doctor`. It refuses, and every mutating phase stops, when the setting is
   unset or blank, names a cluster that is not approved, or when the placement
   selects a cluster outside the list. With `openshift-pr` it refuses any
   cluster the PR environment did not register.

The run creates its own gateways, named with its run identity, and deletes them
at cleanup. It never changes, cuts over, opts out, restarts a sandbox of,
upgrades or deletes a gateway it did not create, and it never touches GitOps
sync, promotion or rollout controls.

`verdict.json` records the target kind. A run is on a qualification target only
when the driver is `generic` and every fixture cluster is approved.

#### On the PR's own OpenShift environment

An origin PR that changes runtime paths gets an ephemeral OpenShift environment,
namespace `hypershell-ci-pr-<number>` on the shared CI cluster
(`specs/platform/ephemeral-pr-environments.spec.md`). It is the best place to
run this test for a PR: real OpenShift nodes, the PR's own CI images, and no
build on your machine.

CI automatically runs the upgrade test after successful OpenShift E2E on an
origin PR when `OPENSHELL_TAG` differs from the event's base. The same job holds
the per-PR lock for both suites, cleans up the fixtures, and destroys the
unretained environment. No label, comment, or extra commit is needed. A failed
regular E2E skips the upgrade test. Read the job summary and the
`openshell-upgrade-test-<number>` artifact, and judge the report as step 4 says.
The base is the event's base commit, not a moving `origin/main`.

For other PRs, the existing opt-in job remains available: a human with write
access may comment `/pr-extend`, add `pr-environment/upgrade-test`, and push a
commit. Ask the user before posting. The opt-in job publishes a PR comment;
`/pr-destroy` frees the retained environment when finished.

With `UPGRADE_TEST_PR_ENV=<number>`, the scripts read the API URL, the Keycloak
issuer and the seeded `admin` test user from the environment, and `build` takes
the images described in step 2. A person with namespace admin there can run the
same phases from a shell.

### 2. Prepare both stacks

```bash
scripts/openshell-upgrade-test/run.sh build --pr <number>
```

Use `--new-ref <ref>` for a local branch, and `--base-ref` when the base is not
`origin/main`.

On Kind this builds the images and loads them into the cluster. On a PR
environment it builds nothing: the new images are the ones CI deployed there,
and the old images are main's Konflux builds for the base commit, picked the way
CI picks them. Any other cluster must pull them from a registry, so pass the
four images yourself:
`--old-controller-image`, `--new-controller-image`, `--old-api-image`,
`--new-api-image`. For a PR these are the CI images of the base commit and of
the PR. The script cannot verify that an image matches its commit; you must.

`build` also prepares the legacy-origin stack of the L1 and L2 fixtures in the
`legacy` worktree. Kind builds its images. A PR environment uses main's Konflux
images of that commit. Any other cluster needs `--legacy-controller-image` and
`--legacy-api-image`. Without them the legacy checks are `SKIP`, and the log
says why. The `legacy` phase also refuses an installation with gateways the
run does not own: the legacy-origin controller would reconcile them. The legacy
fixtures need a disposable installation.

Exit code 3 means the change conflicts with the base. Resolve in the worktree the
message names. Keep the change's side for anything that runs (pins, chart,
control-plane code). Keep the base's side for skills, agent prompts and docs.
Commit the merge and run `build` again. Tell the user the PR needs a rebase.

Done when the last two log lines show two different OpenShell versions.

### 3. Run the test

```bash
scripts/openshell-upgrade-test/run.sh all
```

Each run gets a short identity: CI hashes the workflow run ID and attempt, while
a local run uses a random suffix. Gateway names are `up-plain-<run>`,
`up-idle-<run>`, `up-fresh-<run>`, the opt-out fixture `up-optout-<run>`, the
inactive fixtures `up-inactive-<run>` and `up-inact-fresh-<run>`, and the legacy
fixtures `up-legacy1-<run>` and `up-legacy2-<run>`. The suffix is stored in the state
directory so resumed phases and cleanup use the same gateways. After successful
cleanup, the next build starts a new identity; failed cleanup retains the old one.
Use separate state directories for concurrent local runs.

It takes about an hour once the images are built, mostly waiting for the exposure probes, lease expiry and controller restarts; run it in the background. If a phase stops, fix the
cause and continue with the single phases from that one on to diagnose. A phase
run again replaces its earlier results, but the run is then **partial**
(CICD-UPQ-15): `phases.log` no longer shows one `all`, and the verdict is
`INCOMPLETE`. To qualify, run `build` and `all` again from the start.

| Phase | What happens | Claim it tests |
|---|---|---|
| `legacy` | Legacy-origin stack rolled in; L1 and L2 created with a service each; old stack rolled back in; L2 cut over. | Legacy gateways keep gateway routing until they are cut over (CICD-UPQT-01, CICD-UPQT-02). |
| `old`, `fixtures`, `before` | Old stack rolled in. Gateways `up-plain-<run>`, `up-idle-<run>`, the opt-out fixture with its routing record disabled and, with `UPGRADE_TEST_INACTIVE_PLACEMENT`, the inactive fixture; four sandboxes (running, stopped, with a credential, with a policy that allows `www.redhat.com` and an HTTP server with a run-unique value), an echo service. Records the sandbox kernel and the fixture clusters. Exposes service A and runs the active exposure probe. | The fixtures work before anything changes, including internet egress and service exposure through the application path. |
| `pending` | `target_bundle` set to the new bundle while the old controller runs. | Nothing moves until the right controller arrives, and the gateway says why. |
| `upgrade` | New stack rolled in while a CLI probe polls the gateway. | The waiting gateway upgrades by itself. Clients stay connected. A gateway with no target stays behind. |
| `after` | State compared; stopped sandbox started; new sandbox created; egress tried from an old-supervisor and a new-supervisor sandbox; old CLI used; service A fetched again through the application path, its supervisor pod compared, and service B exposed in the new sandbox. | Data, secrets, database, credentials, egress and service exposure survive, and the policy still blocks what it does not allow. |
| `current`, `reapply` | `target_bundle=current` on the idle gateway; a `#token` on the upgraded one. | The other two ways to ask for a deploy work. |
| `fresh` | Gateway `up-fresh-<run>` created on the new stack, with the credential provider and sandbox `s-fresh`. Records the candidate digests. Exposes service C. | A new install works on the new version: new supervisor, credential injection, egress allowed and refused, service exposure. |
| `protocols` | HTTP/1.1, HTTP/2 and WebSocket through the application path on the upgraded and the fresh gateway; TLS handshakes on every hop. | TLS 1.3 with `X25519MLKEM768`; classical-only, TLS 1.2 and mismatched SNI and Host are rejected (CICD-UPQ-09). |
| `signin` | Sign-in, cookies, identity headers, spoofed headers, the four RBAC users, a public service and restored protection. | Only signed-in, permitted users reach a protected service, and the workload sees only the verified identity (CICD-UPQ-10). |
| `lifecycle` | Controller restart, lease expiry, service and sandbox deletion, re-exposure, a second gateway. | Routes follow their lifecycle and gateways stay isolated (CICD-UPQ-12). |
| `reconcile` | Reapply and controller restart on L1, L2 and the opt-out fixture; the opt-out fixture re-enabled; L1 cut over. | Reconcile never turns routing on by itself; re-enabling needs sign-in and restores no public grant (CICD-UPQ-07, CICD-UPQT-01, CICD-UPQT-02). |
| `inactive` | Blank and nonmatching cluster allowlists on the inactive fixture; a fresh gateway on that cluster. | A cluster outside the allowlist exposes nothing (CICD-UPQ-05). |
| `supervisor` | Supervisor restart eligibility on the inactive fixture. | Same-image restarts are allowed, unverifiable images stay blocked, nothing restarts unasked (CICD-UPQ-11). |

The active exposure probe (CICD-UPQ-08) checks, for each service: the gateway
reports exposure `enabled` with routing record `disabled` and
`enable_gateway_service_routing = false` rendered; `openshell service expose`
prints `https://<label>.<app domain>`; lazy authentication: before the first
service there is no OAuth2 Proxy and no client cleanup record
`hs-app-client-<namespace>`; the host answers the pending response before
sign-in is ready; afterwards the shared OAuth2 Proxy `hypershell-service-auth`
is ready and the sign-in redirect names the client
`hypershell-services-<namespace>`; later services reuse both. A first answer
before readiness that is neither the pending response nor a sign-in redirect,
such as `404`, is `FAIL`. An anonymous request is redirected to sign-in; a signed-in request returns the
run-unique value; the HTTPRoute `hsapp-<label>` leads to a Ready supervisor pod
on port 9443; and the gateway's logs and its HTTP port never carry the request.
Sign-in needs `UPGRADE_TEST_USER` and `UPGRADE_TEST_PASSWORD`. When application
ingress cannot be reached, the checks that need it are `SKIP` and the verdict
is `INCOMPLETE`.

Done when `report.md` and `verdict.json` exist in the state directory. The
report gives the verdicts first, explains each step, lists the checks with their
evidence, lists the mandatory checks without passing evidence, and shows the
config and database diffs. `report` rebuilds it from saved evidence at any time,
also after `cleanup`. `all`, `report` and `verdict` exit `0` only for `PASS`:
`1` for `FAIL`, `3` for `INCOMPLETE`.

### 4. Judge the report

Start with the verdict (see "Verdict rules"). `INCOMPLETE` is not a pass: it
names each mandatory check that is absent, skipped or lacks its evidence. The
script decides pass or fail for each check. Three things need your judgment.

1. **Every FAIL.** Find the cause before anything else; see "Where to look".
   A failed check is a finding about the change until you can show it is a
   fault of the test or the cluster.
2. **Every line of the gateway config diff.** Each added, removed or changed key
   must trace to a line in the PR (usually `components/control-plane/internal/helm/values.go`
   or the chart) or to the upstream release notes. A line you cannot trace is a finding.
3. **Every line of the database diff.** New migrations and columns are expected
   and are one-way: after them the old gateway image may not start on this
   database. Say so in the verdict, with the migration names, because it means
   a rollback needs a database restore.

Done when every FAIL and every diff line has a cause written next to it.

### 5. Probe what this change changes

The fixtures are generic. Read the PR description and the contract triage that
`skills/tooling/update-openshell/SKILL.md` asks its author to write. For each
behavior the new version adds or changes, run one probe against the upgraded
gateway `up-plain-<run>`, which was born on the old version:

```bash
scripts/openshell-upgrade-test/run.sh osh up-plain-abc123def0 <openshell arguments>
```

Run the same probe on `up-fresh-<run>`, born on the new version, to tell an upgrade
problem from a problem of the new version itself. Set `CLI_TAG=<tag>` to pick
the CLI version. When a probe is worth keeping for
every future upgrade, add it to `cmd_after` in `run.sh`.

Done when each changed behavior has a probe result or a stated reason it cannot
be probed on Kind.

### 6. Report and clean up

Run the verdict and publish it on the bump PR, for every verdict, `FAIL` and
`INCOMPLETE` included (CICD-UPQ-16):

```bash
scripts/openshell-upgrade-test/run.sh verdict
GH_REPO=openshift-online/hypershell scripts/openshell-upgrade-test/publish.sh <pr number>
```

Give the verdict first: the overall, upgrade and service exposure verdicts, the
target kind, and whether the run qualifies the bump. Then:

1. The versions and the two commits tested, and the candidate digests.
2. Findings from steps 4 and 5, each with its evidence file.
3. What was not covered (see "Limits").
4. `report.md` as the attachment that explains the run step by step.

Post anything beyond the `publish.sh` comment only when the user asks. Then run:

```bash
scripts/openshell-upgrade-test/run.sh cleanup
```

`cleanup` deletes the fixtures and restores the original Deployments. `purge`
also removes the worktrees and the evidence. If the cluster is not on your
machine, copy `report.md` out of the state directory before `purge`.

## How an upgrade reaches a gateway

A controller rollout alone never touches a converged gateway (OSG-HELM-01.08 in
`specs/platform/openshell-gateway-helm-adoption.spec.md`). A platform admin asks
for a deploy by writing `target_bundle` (PLAT-DATA-33/34 in
`specs/platform/data-model.spec.md`). The controller applies it only when the
target names its own bundle, then records `deployed_bundle`. The test names
each stack's bundle itself through `HYPERSHELL_BUNDLE`, the setting a release
uses, so the name is known before that controller runs.

## Expected, not failures

- Running sandboxes keep their old supervisor and runtime images after the
  upgrade. Only a restart moves them. `report` lists the images.
- A new gateway reports no `gateway_version` for about a minute after it is Running.
- While a target is pending, provisioning conditions may read `Pending` although
  the gateway serves.
- A reapply shows the gateway as `Provisioning` for a few seconds although its
  pod is not replaced.
- On OpenShift the chart's `certgen` service account is recreated by an upgrade,
  so the cluster issues it a new registry pull secret (`*-dockercfg-*`). The
  secrets check lists such secrets as re-issued and does not fail on them.

## Where to look

| Failed check | Look at |
|---|---|
| condition explains the wait | `kubectl -n hypershell-system logs deploy/hypershell-controller`, and the gateway JSON from the API |
| upgraded with no further request | the same controller log; `kubectl -n <gateway ns> get pods,events` |
| clients were cut off for at most ... | `probe.log`: a long gap during the pod swap is a rollout problem (slow start, failing readiness); errors after the swap are a compatibility problem |
| users see the same... | `diff verify-before.txt verify-after.txt` |
| secrets were not regenerated | `diff snap-before/secrets.tsv snap-after/secrets.tsv`; a regenerated TLS or JWT secret breaks every existing client and sandbox |
| database kept... | `snap-*/db-gw_*.txt`, then the gateway pod log for the migration error |
| stored credential checks | gateway pod log, and the `os-supervisor-*` pod of that sandbox in `<gateway ns>-default` |
| egress checks | `run.sh osh up-plain-abc123def0 policy get <sandbox>`, then the `os-supervisor-*` log. If the `before` egress check fails, test the cluster's own internet access first. A refused-host check that answers means the policy fails open: a security finding. "curl did not run" is a fault of the probe (sandbox gone, gateway unreachable), not a refusal. |
| service exposure checks | `run.sh osh up-plain-abc123def0 service list`; the gateway's `service_exposure_state` and `service_exposure_reason` in the API; the HTTPRoute, Service and EndpointSlice `hsapp-<label>` and the `hypershell-service-auth` Deployment in the gateway namespace; the `os-supervisor-*` log of that sandbox. A SKIP names what could not be observed: application ingress unreachable, sign-in not possible, or the gateway log unreadable |

## Verdict rules

Each scope, upgrade and service exposure, gets one verdict (CICD-UPQ-14):

| Verdict | When |
|---|---|
| `FAIL` | Any check in the scope reports `FAIL`. |
| `INCOMPLETE` | No `FAIL`, and a mandatory check is absent, `SKIP` or lacks its required evidence, application ingress was unavailable, or the run is partial. |
| `PASS` | The run is complete and every mandatory check is present with `PASS` and its evidence. |

The overall verdict is the worse of the two. Every service exposure check is
mandatory, except the sign-in broker hops on a diagnostic target. On a
qualification target the broker hops Keycloak to `login.infra.hypershell.app`
and on to `auth.redhat.com` may negotiate classical `X25519` under the shared
broker exception of OSG-SVCX-15, and the report labels it so. The exception
covers no other hop: OAuth2 Proxy to Keycloak must negotiate `X25519MLKEM768`
everywhere. On a diagnostic target the broker hops are information only. The
database comparison (`UPGRADE_TEST_DB=skip`) is optional.

A complete run is one `run.sh all` after one `build`, with every phase in
order, one build, the same candidate digests in `upgrade` and `fresh`, and a run
identity (CICD-UPQ-15). Anything else is partial and `INCOMPLETE`.

Every check in `checks.tsv` has a recording phase. A check whose fixture or
input is missing records `SKIP` with the reason, so the run is `INCOMPLETE`,
never `PASS`. That is deliberate: a missing check never passes. Known limits:

- The WebSocket check needs the `101` upgrade and one echoed frame. The test
  workload does not compute `Sec-WebSocket-Accept`, because SHA-1 is forbidden
  in this repository (SEC-STD-05).
- Evidence never holds credentials, cookie values or tokens (CICD-UPQ-13).
  Cookie jars stay in the state directory's `private/` directory (mode 700),
  outside the uploaded evidence, and `cleanup` deletes it.

## Managed-mode routing

Gateway service routing depends on the workspace mode and the routing record
(OSG-ROUT-13, OSG-SVXT-01). Never turn routing on for every gateway, or for a
`managed` gateway, to make a test pass.

| Workspace mode | Routing record | Rendered `enable_gateway_service_routing` | Where services are served |
|---|---|---|---|
| `shared`, `operator` | absent | `true` | Gateway-mediated URLs |
| `managed` | `disabled` | `false` | Application Gateway only, while exposure is `enabled` |
| `managed` | `legacy` (transitional) | `true`, rendered explicitly on a chart or bundle change | Gateway-mediated URLs until cutover or opt-out |
| `managed` | absent (transitional) | none until the controller establishes the record | As for the established record |

## Limits

- The web console is not swapped. Console changes need their own test.
- A gateway pinned to an old image cannot be created through the API, so that
  case is not covered.
- Egress depends on the node kernel. A pass on Kind or Lima (kernel 6.x or
  newer) says nothing about RHEL 9 or RHCOS nodes (kernel 5.14). OpenShell
  v0.1.10 broke all egress on kernels older than 6.4 and passed here. The report
  names the kernel the sandboxes ran on; report egress on a fleet node as not
  covered unless that kernel is a fleet kernel.
- On Kind the application ingress does not route, so the exposure checks that
  need it are `SKIP` and the verdict is `INCOMPLETE`. The gateway HTTP probe
  (`route_probe`) fetches a service from inside the gateway namespace; it is
  never evidence of active exposure. Kind is also one node of plain
  Kubernetes: Routes, SCCs, storage classes and multi-cluster placement are not
  exercised there.
- Rolling back is not exercised. When the release notes limit rollback, test
  it by hand after `upgrade`: `run.sh old`, then set `target_bundle` of
  `up-plain-<run>` to the old bundle (in `env` in the state directory) through the
  API, and repeat the probes.
- The CI job takes the base from `origin/main`. A bump that follows one not yet
  merged is tested from the older pin; merge the earlier bump first.
- The PR environment runs the images CI built from the PR head, while the new
  stack's pins come from the base with the PR merged in. They differ only when
  the PR is behind its base on the same files.
