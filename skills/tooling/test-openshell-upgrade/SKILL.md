---
name: test-openshell-upgrade
description: >
  Live-test that a change which bumps OpenShell upgrades existing gateways in place
  without loss. Runs the base stack on a cluster nobody else reconciles (Kind by
  default), creates gateways, sandboxes and a stored credential on it, then rolls the
  change in and upgrades through target_bundle.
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
| `UPGRADE_TEST_OIDC_ISSUER`, `UPGRADE_TEST_USER`, `UPGRADE_TEST_PASSWORD` | A `platform:admin` test user. Or `UPGRADE_TEST_TOKEN_COMMAND`, a command that prints a token |
| `UPGRADE_TEST_PLACEMENT` | A capability of the cluster that should host the test gateways |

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

#### On the PR's own OpenShift environment

An origin PR that changes runtime paths gets an ephemeral OpenShift environment,
namespace `hypershell-ci-pr-<number>` on the shared CI cluster
(`specs/platform/ephemeral-pr-environments.spec.md`). It is the best place to
run this test for a PR: real OpenShift nodes, the PR's own CI images, and no
build on your machine.

People cannot run the test there by hand. Only CI's service account has rights
in those namespaces; a personal `oc login` sees none of them. So CI runs it: the
opt-in job `OpenShell upgrade (opt-in)` in `.github/workflows/e2e.yml`.

1. Ask the user before posting on the PR. Posting is their call. The PR must
   come from a branch of this repository, not a fork, and the person
   commenting needs write access.
2. Comment `/pr-extend` on the PR. The job runs only on a retained environment.
   The comment does not start the test: it keeps the environment after e2e and
   redeploys it (about 15 minutes).
3. Add the label `pr-environment/upgrade-test` to the PR.
4. Push a commit (`git commit --allow-empty` is enough). The labels are read
   from the event that starts the run. Re-running the E2E workflow replays the
   old event, so the job is skipped again; adding a label starts nothing.
5. The job waits for the OpenShift e2e job, so the two never share the
   environment. It then runs `doctor`, `build` and `all` with
   `UPGRADE_TEST_PR_ENV` set, and restores the PR's Deployments at the end.
6. Read the result. `publish.sh` keeps one comment on the PR up to date: the
   verdict, a line per step, and what a reviewer must judge (new migrations,
   new gateway settings, failures). `report.html`, which adds a timeline of the
   client probes, is stored as an artifact on a closed issue titled
   "OpenShell upgrade report for PR #<number>", because a PR cannot show one.
   The comment's "HTML report" row links to it; select **Preview** there,
   signed in. Each run updates the same artifact. The job summary and the
   `openshell-upgrade-test-<number>` run artifact hold the same reports. Judge
   it as step 4 says.
7. Comment `/pr-destroy` when you are done. `/pr-extend` retains the
   environment for the rest of the PR's life, on a shared cluster.

The job takes the base from `UPGRADE_TEST_BASE_REF` (`origin/main`). A push to
the PR while the job runs cancels it; the restore step still runs.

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
`up-idle-<run>`, and `up-fresh-<run>`. The suffix is stored in the state
directory so resumed phases and cleanup use the same gateways. After successful
cleanup, the next build starts a new identity; failed cleanup retains the old one.
Use separate state directories for concurrent local runs.

It takes about 5 minutes once the images are built; run it in the background. If a phase stops, fix the
cause and continue with the single phases from that one on. A phase run again
replaces its earlier results.

| Phase | What happens | Claim it tests |
|---|---|---|
| `old`, `fixtures`, `before` | Old stack rolled in. Gateways `up-plain-<run>` and `up-idle-<run>`, four sandboxes (running, stopped, with a credential, with a policy that allows `www.redhat.com` and an exposed HTTP service), an echo service. Records the sandbox kernel. | The fixtures work before anything changes, including internet egress and the service route. |
| `pending` | `target_bundle` set to the new bundle while the old controller runs. | Nothing moves until the right controller arrives, and the gateway says why. |
| `upgrade` | New stack rolled in while a CLI probe polls the gateway. | The waiting gateway upgrades by itself. Clients stay connected. A gateway with no target stays behind. |
| `after` | State compared; stopped sandbox started; new sandbox created; egress tried from an old-supervisor and a new-supervisor sandbox; old CLI used; the service exposed before the upgrade fetched through the gateway, and a service exposed in the new sandbox fetched through the same gateway. | Data, secrets, database, credentials, egress and service routes survive, and the policy still blocks what it does not allow. |
| `current`, `reapply` | `target_bundle=current` on the idle gateway; a `#token` on the upgraded one. | The other two ways to ask for a deploy work. |
| `fresh` | Gateway `up-fresh-<run>` created on the new stack, with the credential provider and sandbox `s-fresh`. | A new install works on the new version: new supervisor, credential injection, egress allowed and refused, a service route. |

Done when `report.md` exists in the state directory. It explains each step, lists
the checks with their evidence, and shows the config and database diffs. `report`
rebuilds it from saved evidence at any time, also after `cleanup`.

### 4. Judge the report

The script decides pass or fail for each check. Three things need your judgment.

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

Give the verdict first: safe to upgrade existing gateways, or not. Then:

1. The versions and the two commits tested.
2. Findings from steps 4 and 5, each with its evidence file.
3. What was not covered (see "Limits").
4. `report.md` as the attachment that explains the run step by step.

Post it on the PR only when the user asks. Then run:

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
| service route checks | `run.sh osh up-plain-abc123def0 service list`; the `os-supervisor-*` log of that sandbox; the gateway log. A SKIP means a pod in the gateway namespace cannot reach the gateway's HTTP port at all (the control request did not get a 404), so routes were not tested |

## Limits

- The web console is not swapped. Console changes need their own test.
- A gateway pinned to an old image cannot be created through the API, so that
  case is not covered.
- Egress depends on the node kernel. A pass on Kind or Lima (kernel 6.x or
  newer) says nothing about RHEL 9 or RHCOS nodes (kernel 5.14). OpenShell
  v0.1.10 broke all egress on kernels older than 6.4 and passed here. The report
  names the kernel the sandboxes ran on; report egress on a fleet node as not
  covered unless that kernel is a fleet kernel.
- The route checks fetch the service from inside the gateway namespace. On
  Kind the external sandbox service URLs do not route, on either version, and
  the Route or ingress in front of the gateway is not exercised anywhere. Kind
  is also one node of plain Kubernetes: Routes, SCCs, storage classes and
  multi-cluster placement are not exercised there.
- Rolling back is not exercised. When the release notes limit rollback, test
  it by hand after `upgrade`: `run.sh old`, then set `target_bundle` of
  `up-plain-<run>` to the old bundle (in `env` in the state directory) through the
  API, and repeat the probes.
- The CI job takes the base from `origin/main`. A bump that follows one not yet
  merged is tested from the older pin; merge the earlier bump first.
- The PR environment runs the images CI built from the PR head, while the new
  stack's pins come from the base with the PR merged in. They differ only when
  the PR is behind its base on the same files.
