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
| A PR update, `Checks`/`Tests` completion, or push to `main` | `refresh-code-state.py` converges code-stage labels (conflicts, CI failures). Agents run only from the resulting label events. |
| Every 30 minutes | A sweep re-routes every eligible item, retrying crashed or lost runs |
| Manual run (`workflow_dispatch`) | One item (optionally forcing one agent), or a sweep when `issue_number` is blank |

Runs for one item are serialized: an active run always finishes, and later
events queue behind it. After a failed attempt, the sweep waits 30 minutes,
then 60, then 120, and so on before retrying. After three consecutive failures
of the same agent without a phase change, the item is labeled
`agent/blocked` with links to the failed runs. Remove the label after fixing
the cause.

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
| dispatch | `hypershell/fullsend/github-app/dispatch` | Issues, Pull requests: read and write; Checks: read |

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

### 2. Vertex inference with Workload Identity Federation

No Google key is stored. `fullsend run` exchanges the job's GitHub OIDC token
for short-lived Google credentials through direct Workload Identity
Federation: Vertex access is granted to the federated GitHub identity itself,
with no service account. Creating the pool needs
`roles/iam.workloadIdentityPoolAdmin` on the project:

```sh
PROJECT=hypershell-976970
NUM=$(gcloud projects describe "$PROJECT" --format='value(projectNumber)')
gcloud services enable sts.googleapis.com --project "$PROJECT"
gcloud iam workload-identity-pools create github-actions --project "$PROJECT" \
  --location global --display-name "GitHub Actions"
gcloud iam workload-identity-pools providers create-oidc hypershell-fullsend --project "$PROJECT" \
  --location global --workload-identity-pool github-actions \
  --issuer-uri https://token.actions.githubusercontent.com \
  --attribute-mapping 'google.subject=assertion.sub,attribute.repository=assertion.repository,attribute.ref=assertion.ref' \
  --attribute-condition "assertion.repository == 'openshift-online/hypershell' && assertion.ref == 'refs/heads/main'"
gcloud projects add-iam-policy-binding "$PROJECT" --role roles/aiplatform.user --condition=None \
  --member "principalSet://iam.googleapis.com/projects/${NUM}/locations/global/workloadIdentityPools/github-actions/attribute.repository/openshift-online/hypershell"
```

Then set the repository variables:

| Variable | Value |
|----------|-------|
| `FULLSEND_GCP_PROJECT_ID` | `hypershell-976970` |
| `FULLSEND_GCP_WIF_PROVIDER` | `projects/<NUM>/locations/global/workloadIdentityPools/github-actions/providers/hypershell-fullsend` |
| `FULLSEND_VERTEX_REGION` | optional, default `global` |

### 3. Optional variables

| Variable | Default | Meaning |
|----------|---------|---------|
| `FULLSEND_SCOPE` | `agent/scope/hyp0` | The scope label the workflow serves |
| `FULLSEND_DRY_RUN` | `false` | `true` logs decisions only: no gateway, no writes |
| `FULLSEND_MAX_FAILURES` | `3` | Failures before an item is blocked |
| `FULLSEND_LIFECYCLE` | `github-only` | Jira lifecycle (`jira`) is not enabled yet |
| `FULLSEND_API_URL`, `FULLSEND_KEYCLOAK_URL`, `FULLSEND_GATEWAY_PLACEMENT`, ... | hyp0 values | Gateway federation and placement |

Gateways are created keylessly. The job's GitHub OIDC token is exchanged at
the platform Keycloak, whose `github-actions` identity provider grants CI
identities `gateway:creator`. See
[CI federation](../how-to/ci-federation-from-github-actions.md).

## First run

1. Set `FULLSEND_DRY_RUN=true`, then run the workflow manually with a test
   issue number. The plan and item summaries show what would run.
2. Set `FULLSEND_DRY_RUN=false` and run it again for the same issue. The
   summary lists the gateway and each agent's outcome.
3. From then on, labels drive the funnel. Each phase's post-script applies the
   next label under that role's App identity, and that label event starts the
   next run.
