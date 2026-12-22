# Run Fullsend from GitHub Actions

The `Fullsend` workflow (`.github/workflows/fullsend.yml`) runs the
repository's Fullsend agents without a person running `make fullsend`. GitHub
events trigger it. Each run executes the same lifecycle as the local
dispatcher: the same harnesses, label state machine, and pre/post scripts.
For each work item it creates a disposable OpenShell gateway, runs the
selected agents there, and deletes the gateway. The contract is
[`specs/platform/hosted-sdlc-dispatch.spec.md`](../../specs/platform/hosted-sdlc-dispatch.spec.md).

## How work is selected

A work item is eligible only when all of these are true:

- It is an open issue.
- It carries the hosted scope label (`agent/scope/hyp0` by default).
- It carries `agent/allowed`.
- A human with write access applied `agent/allowed`.

Items in a personal scope, such as `agent/scope/<you>/fullsend`, belong to
that person's local dispatcher, and the hosted workflow ignores them.

| Trigger | What happens |
|---------|--------------|
| A label is added to an eligible issue | `fullsend dispatch` routes the event; matched agents run |
| A person removes `agent/blocked` or `agent/needs-input` from an eligible issue | The run routes the issue's current labels and starts the agents they require, without waiting for the sweep. Removing any other label, or a removal by a GitHub App, starts nothing (SDLC-HOST-14). |
| A PR update, `Checks`/`Tests` completion, or push to `main` | `refresh-code-state.py` converges code-stage labels (conflicts, CI failures). The same run then starts the agents that the item's current labels require. |
| Every 30 minutes | A sweep re-routes every eligible item, retrying crashed or lost runs |
| Manual run (`workflow_dispatch`) | One item (optionally forcing one agent), or a sweep when `issue_number` is blank |

Runs for one item are serialized: an active run always finishes, and later
events queue behind it. GitHub keeps only the newest pending run, so every run
starts the agents that the item's current labels require, whichever event
started it. An attempt claim on the item stops a second run from starting an
agent that is already in progress. After a failed attempt, every run waits 30 minutes,
then 60, then 120, and so on before retrying, including a label event that was
queued behind the failed run. A run step that fails before the attempt ends
counts as a failed attempt; a cancelled run does not. After three consecutive failures
of the same agent without a phase change, the item is labeled
`agent/blocked` with links to the failed runs. Remove the label after fixing
the cause. The removal starts a run at once and resets the failure count and
backoff, so the agent gets a new attempt.

## One-time setup

### 1. GitHub Apps (one per role)

Create four GitHub Apps owned by the organization and install each one on
this repository only. A guided local page does this with GitHub's manifest
flow. It prefills each App, stores the client ID as a repository variable and
`{app_id, client_id, slug, private_key}` in AWS Secrets Manager
(`hypershell/fullsend/github-app/<role>`), and verifies the installation.
Complete step 1a (AWS) first so the workflow can read the secrets:

```sh
rh-aws-saml-login 451971655738 python3 .hypershell/execute-sdlc/github-apps/setup_apps.py
# then open http://127.0.0.1:8764/
```

You need repository admin access. You also need to be an organization owner or
a GitHub App manager to create the Apps, and an owner must approve each
installation. The role definitions live in
`.hypershell/execute-sdlc/github-apps/apps.json`. To set up by hand instead,
create these Apps with webhooks disabled:

| App | AWS secret | Repository permissions |
|-----|-------------------|------------------------|
| triage | `hypershell/fullsend/github-app/triage` | Issues: read and write |
| coder | `hypershell/fullsend/github-app/coder` | Contents, Pull requests, Issues: read and write |
| review | `hypershell/fullsend/github-app/review` | Pull requests, Issues: read and write; Contents, Checks, Actions: read |
| dispatch | `hypershell/fullsend/github-app/dispatch` | Issues, Pull requests: read and write; Checks, Actions: read |

Metadata (read) is implied for all four. Do not grant `Workflows` or
`Administration`. Coder and review must be separate Apps, because GitHub does
not let an identity approve its own pull request.

If you create an App by hand, store its generated private key (the whole PEM)
in its Secrets Manager secret. Installation tokens are minted per run and
renewed during long runs. The keys stay on the runner and never enter a
sandbox.

### 1a. AWS: keyless access to the App keys

No AWS key is stored in GitHub. Account `451971655738` holds one Secrets
Manager secret per role, `hypershell/fullsend/github-app/<role>`. The IAM role
`hypershell-fullsend-github-apps` may only read those secrets. Both are managed
by Terraform in `hypershell-gitops` (`terraform/shared/github-actions/fullsend-github-apps.tf`),
and the values stay outside Terraform. The role trusts only GitHub OIDC tokens
that meet both of these conditions:

- The subject is `repo:openshift-online@26802226/hypershell@1321912258:environment:fullsend`.
  The repository uses GitHub's immutable subject format.
- The `job_workflow_ref` is `openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main`.

Create the `fullsend` environment with deployment branches limited to `main`
(repository admin):

```sh
gh api -X PUT repos/openshift-online/hypershell/environments/fullsend \
  -F 'deployment_branch_policy[protected_branches]=false' -F 'deployment_branch_policy[custom_branch_policies]=true'
gh api -X POST repos/openshift-online/hypershell/environments/fullsend/deployment-branch-policies -f name=main -f type=branch
```

Then set the repository variable `FULLSEND_AWS_ROLE_ARN` to
`arn:aws:iam::451971655738:role/hypershell-fullsend-github-apps`. Run the App
setup page under that account:
`rh-aws-saml-login 451971655738 python3 .hypershell/execute-sdlc/github-apps/setup_apps.py`.

### 2. Vertex inference through a gateway provider

No Google credential enters a sandbox. Each run creates a `hypershell-vertex`
OpenShell provider (type `google-cloud`) on its gateway and loads a Vertex-only
service-account key as the provider's refresh material. The gateway mints and
refreshes access tokens itself, and Claude Code in the sandbox gets only a
placeholder token from the supervisor's GCE metadata emulator. The proxy swaps
in the real token on the way to Vertex.

The key is stored in AWS Secrets Manager as `hypershell/fullsend/vertex` (a
Google service-account key JSON), which Terraform in `hypershell-gitops`
(`terraform/shared/github-actions`) declares. The workflow reads it through the
same OIDC role as the App keys. Create a service account with only
`roles/aiplatform.user`, then pipe its key straight into the secret, without
writing it to disk:

```sh
PROJECT=hypershell-976970
gcloud iam service-accounts create fullsend-hosted-vertex --project "$PROJECT" \
  --display-name "Hosted Fullsend Vertex (gateway refresh material)"
gcloud projects add-iam-policy-binding "$PROJECT" --role roles/aiplatform.user --condition=None \
  --member "serviceAccount:fullsend-hosted-vertex@${PROJECT}.iam.gserviceaccount.com"
gcloud iam service-accounts keys create /dev/stdout --project "$PROJECT" \
  --iam-account "fullsend-hosted-vertex@${PROJECT}.iam.gserviceaccount.com" 2>/dev/null |
  rh-aws-saml-login 451971655738 aws secretsmanager put-secret-value --region us-east-1 \
    --secret-id hypershell/fullsend/vertex --secret-string file:///dev/stdin
```

The optional variables `FULLSEND_VERTEX_PROJECT_ID` and
`FULLSEND_VERTEX_REGION` choose the project and region (see step 3). The
project must have the harness model (`claude-opus-5-5`) enabled.

### 2a. Jira (lifecycle agents)

The Jira credential is an Atlassian service account's scoped API token. It's
stored in `hypershell/fullsend/jira` as `{"email", "api_token"}`. Such tokens
work only as `Authorization: Bearer` on `https://api.atlassian.com/ex/jira/<cloudId>`.
The workflow resolves the cloud ID from the site and hands the token to a
`hypershell-jira` OpenShell provider. `ingest` and `reconcile` see only a
placeholder `JIRA_API_TOKEN`, and `jira-request.mjs` sends it as the bearer
token for the supervisor to swap.

### 3. Optional variables

Each row is a repository variable that `.github/workflows/fullsend.yml` reads.
The default is the value the workflow uses when the variable is unset. The
required `FULLSEND_AWS_ROLE_ARN` is set in step 1a and has no default.

| Variable | Default | Meaning |
|----------|---------|---------|
| `FULLSEND_SCOPE` | `agent/scope/hyp0` | The scope label the workflow serves |
| `FULLSEND_DRY_RUN` | `false` | `true` logs decisions only: no gateway, no writes |
| `FULLSEND_LIFECYCLE` | `github-only` | Jira lifecycle (`jira`) scheduling is not enabled yet; the credential path is ready |
| `FULLSEND_MAX_FAILURES` | `3` | Failures before an item is blocked |
| `FULLSEND_AWS_REGION` | `us-east-1` | AWS region of the Secrets Manager secrets |
| `FULLSEND_AWS_SECRET_PREFIX` | `hypershell/fullsend/github-app/` | Name prefix of the GitHub App secrets; the secret for a role is `<prefix><role>` |
| `FULLSEND_OPENSHELL_VERSION` | `v0.1.13-rhaiv.3` | OpenShell release whose CLI the workflow installs to drive the gateway |
| `FULLSEND_API_URL` | `https://api.hyp0.infra.hypershell.app` | HyperShell API server that creates and deletes the gateway and serves the CI token broker |
| `FULLSEND_SERVICE_ACCOUNT` | `fullsend-hosted` | PlatformServiceAccount the run acts as through the CI token broker |
| `FULLSEND_CI_PROVIDER` | `github-actions` | `CIProvider` name the workflow sends to the CI token broker |
| `FULLSEND_FLEET_AUDIENCE` | `openshell-fleet` | Audience requested for the job's GitHub OIDC token; it equals the `CIProvider` audience |
| `FULLSEND_GATEWAY_PLACEMENT` | `network/public,provider/ibm` | Capability labels the gateway's cluster must have |
| `FULLSEND_GATEWAY_EXCLUDED_PLACEMENT` | `runtime/kata` | Capability labels the gateway's cluster must not have. A selector alone still matches clusters with extra labels, such as the Kata spoke. `none` disables. |
| `FULLSEND_VERTEX_PROJECT_ID` | `hypershell-976970` | Google Cloud project for Vertex inference (step 2) |
| `FULLSEND_VERTEX_REGION` | `global` | Vertex region |
| `FULLSEND_TELEMETRY_URL` | `https://otlp.hyp0.infra.hypershell.app/v1/metrics` | OTLP/HTTP endpoint for agent `sdlc_*` metrics. `none` disables. |

Gateways are created keylessly. The workflow posts the job's GitHub OIDC token
to the HyperShell CI token broker, `POST /api/hypershell/v1/ci/token` on
`FULLSEND_API_URL`. It gets a management token (audience `hypershell-api`) to
create and delete the gateway, gateway tokens (audience: the gateway ID) to
drive it, and a telemetry token (audience `hypershell-sdlc-telemetry`) to push
agent metrics. Each token lives at most 180 seconds, so the workflow repeats the
exchange with a new GitHub OIDC token about every 120 seconds while it needs
one. It never sends the GitHub OIDC token to Keycloak, and it mints no gateway
service account. `make check` fails when a workflow or script exchanges a CI
token at Keycloak directly (PLAT-CITR-22). See
[CI federation](../how-to/ci-federation-from-github-actions.md).

At the broker, the workflow acts as the imported PlatformServiceAccount
`fullsend-hosted`
([`.hypershell/base/platform/fullsend-hosted-psa.yaml`](../../.hypershell/base/platform/fullsend-hosted-psa.yaml)).
Its federated credential requires the `fullsend` environment and lists the events
`issues`, `workflow_run`, `push`, `schedule`, and `workflow_dispatch`. The broker
refuses a run of any other event with `403 ci_token_rejected`, so when you add a
trigger to `fullsend.yml`, add it to `events` in the same change.
`pull_request_target` can never be listed.

## First run

1. Set `FULLSEND_DRY_RUN=true`, then run the workflow manually with a test
   issue number. The plan and item summaries show what would run.
2. Set `FULLSEND_DRY_RUN=false` and run it again for the same issue. The
   summary lists the gateway and each agent's outcome.
3. From then on, labels drive the funnel. Each phase's post-script applies the
   next label under that role's App identity, and that label event starts the
   next run.
