# Run HyperShell and OCE with one command

`make kind-up-with-oce` creates a local development environment containing
HyperShell, OpenClaw Enterprise (OCE), and a HyperShell-managed OpenShell gateway.
It also creates a working `codex-test` Agent in OCE, configured to use
`gpt-6-luna` through EnMaaS, and checks it with a real model request.

You supply a file containing your EnMaaS API key. The command pulls the latest
OCE controller and runtime images from Quay and handles the cluster, credentials,
integration, and browser access. It manages its own state directory and leaves your default
kubeconfig and Kubernetes context unchanged.

HyperShell uses registry images by default, just like `make kind-up`. Set
`LOCAL_IMAGES=true` to build HyperShell images from your working tree:

```shell
make kind-up-with-oce LOCAL_IMAGES=true \
  ENMAAS_API_KEY_FILE="$HOME/enmaas-key.txt"
```

With local images enabled, `BUILD_SOURCE=baseline` builds from `origin/main`, and
`KIND_SKIP_BUILD=true` reuses existing local images. `KIND_COVERAGE=true` implies
local builds. These settings apply to the initial HyperShell bring-up; reruns
preserve an already initialized HyperShell installation. OCE images come from Quay
in either mode.

This is a disposable, single-node development environment. HyperShell uses its
standard development credentials, and Docker publishes the kind load-balancer
ports on host interfaces. Use a firewall or an isolated development network.
The OCE browser forward listens only on loopback.

## Quick start

From the HyperShell repository root, run:

```shell
make kind-up-with-oce \
  ENMAAS_API_KEY_FILE="$HOME/enmaas-key.txt"
```

| Input | What to provide |
| --- | --- |
| `ENMAAS_API_KEY_FILE` | Path to a readable file containing one EnMaaS API key. A trailing newline is fine. Supply the path, not the key itself. |

This is the only required configuration input. **You do not need to set
`OCE_KIND_STATE`**, choose image tags, install Helm on the host, or run the manual
setup steps. The command uses Docker. On Linux it does not prompt for sudo; on
macOS it requires sudo, because cloud-provider-kind refuses to run without root
there, and the HyperShell bring-up then also configures the macOS DNS resolver
and forwards `127.0.0.1:443` to the cluster as `make kind-up` does. That
forward follows the most recent bring-up, so it moves from `hypershell-dev` to
`hypershell-oce` if both run. Each
successful run includes a small inference request charged to your EnMaaS key.

### Prerequisites

Use a Linux or macOS host with Docker running and the following tools on `PATH`:

- kind 0.31.0, kubectl, and kustomize.
- Git, Go, and Node.js for the OCE CLI, Helm, and operator helpers.
- jq, curl with HTTP/2 support, and OpenSSL.
- Python 3.11 or newer with PyYAML, plus GNU Make.

Allow about 16 GiB of RAM for the running stack, with additional memory and disk
space for image builds. On macOS, give the Docker Desktop VM that memory and keep
the repository and `${XDG_STATE_HOME:-$HOME/.local/state}` under a Docker file
sharing path (the default `/Users` share covers both); kind mounts files from
each. OCE images are published for `linux/amd64` and `linux/arm64`, so Apple
silicon runs them natively. Builds need access to GitHub, container registries, and
package registries; the model check needs access to EnMaaS. The setup uses
Kubernetes 1.35.0 and HyperShell's normal release defaults from
[`OPENSHELL_VERSION`](../../OPENSHELL_VERSION) and the [Makefile](../../Makefile).
A host-native Helm 3 is built automatically with Go from the pinned module in
[`components/control-plane/tools/helm`](../../components/control-plane/tools/helm),
the same source the HyperShell controller image uses.

OCE images come from `quay.io/aipcc/base-images/agentic/oce-controller:latest`
and `quay.io/aipcc/base-images/agentic/oce-runtime:latest`. A new installation
resolves both tags to immutable digests. Reruns keep those digests rather than
upgrading an existing installation.

The command fetches the controller image's OCE source revision into
`$OCE_KIND_STATE/oce-source` for the matching `occ` CLI, Helm chart, and operator
helpers. No preexisting checkout is required. Setup requires the
namespace-aware network helper from
[OCE PR #4954](https://github.com/openclaw/openclaw-enterprise/pull/4954)
and stops if the source lacks `--openshell-namespace`. Setup runs that helper
through [`service-policies.py`](service-policies.py), which points its Workspace
namespace selectors at the HyperShell gateway's ID instead of the fixed ID of
OCE's quickstart gateway. Images resolved before
2026-11-20 predate that fix. Because setup reuses the state that matches a live
cluster, recover by deleting and recreating the cluster as described in
[Remove or recreate the environment](#remove-or-recreate-the-environment).
Deletion destroys the cluster's databases and volumes; the next run allocates
fresh state and keeps the old private state directory on disk.
An explicit `OCE_REPO` remains available for engineers supplying compatible
local CLI, chart, and helpers; OCE images still come from Quay. The manual
runbook retains the separate source-image build workflow. Setup warns if a
custom checkout's HEAD differs from the controller image's source revision.

## What gets created

All components run in the Docker kind cluster **`hypershell-oce`**:

| Component | Responsibility |
| --- | --- |
| HyperShell | Provides its API and web console, backed by development Keycloak and PostgreSQL. Provisions the shared `dev-gateway` OpenShell gateway and its database. |
| OpenShell gateway | Runs Agent harnesses for OCE as an ordinary `managed` gateway: OpenShell creates each Harness Workspace. HyperShell continues to own and reconcile it. OCE signs in as the gateway service account `oce` (`openshell-admin`). |
| OCE | Runs its API, workers, and browser listener in `oce-system`. Manages tenant namespaces, Agent configuration, deployments, and per-Agent OpenClaw gateways. |
| `codex-test` Agent | Runs Codex in dedicated execution mode with `gpt-6-luna`, scoped EnMaaS credentials, and the native Agent UI enabled. |

`dev-gateway` is a new managed gateway, so it renders OpenShell gateway
service routing off from its first pass (OSG-ROUT-13, OSG-SVXT-01). OCE paths
that depend on `<workspace>--<sandbox>.openshell.localhost` URLs served by the
gateway do not work on it. New gateways have no service URL until application ingress is available.
Keep legacy routing off, as agreed in [#1435](https://github.com/openshift-online/hypershell/issues/1435#issuecomment-7774131178). For OCE compatibility,
see [Path A of the OCE runbook](../../docs/runbooks/oce-gateway.md#path-a-a-managed-gateway).

The cluster uses kind's built-in networking and NetworkPolicy enforcement.
Network grants allow the required Agent and gateway connections, and OCE's
controller may reach only the gateway and the Keycloak token endpoint; the shared gateway's external
access is limited to the kind ingress proxy's current IP addresses.

## How the command works

The Makefile invokes [`up.sh`](up.sh), which runs these stages in order:

1. **Check inputs and select state.** Validate the tools and key file.
   Take a setup lock and select the private directory belonging to the
   running cluster, or allocate a fresh directory for a new cluster.
2. **Start HyperShell.** Create kind using [`kind.yaml`](kind.yaml), then run
   the existing `make kind-up` workflow with seeding deferred. It uses registry
   images by default and honors the same local-build settings as `make kind-up`.
   Apply the controller's sandbox Pod label allowlist
   ([`hypershell-controller.yaml`](hypershell-controller.yaml)), then create
   `dev-gateway` with `make kind-seed SEED_STRICT=true`. Wait for the gateway
   to become ready. [`gateway-identity.sh`](gateway-identity.sh) then creates the
   gateway service account `oce` with the `openshell-admin` role and saves its
   one-time credential bundle in the state directory. Reruns reuse the gateway
   and the saved bundle, and reject a gateway that is not in `managed` mode.
3. **Prepare OCE.** [`pull-oce.sh`](pull-oce.sh) pulls the latest controller and
   runtime images from Quay into Docker and kind, fetches the matching source,
   checks that it has the namespace-aware network helper, and builds the `occ`
   CLI. It saves immutable
   image digests before importing into kind or preparing source, so retries use
   the same images even if `latest` moves.
4. **Install and connect OCE.** [`install-oce.sh`](install-oce.sh) prepares
   configuration, credentials, the
   database, and the Helm installation. OCE authenticates to the gateway with
   OIDC client credentials for the `oce` service account. [`activate-oce.sh`](activate-oce.sh)
   connects OCE to the HyperShell-owned gateway and configures tenant access.
   [`browser-access.sh`](browser-access.sh) sets up the OCE HTTPS listener.
5. **Create and test Codex.** [`seed-agent.sh`](seed-agent.sh) configures the
   EnMaaS Responses endpoint and allows only the stock Codex binary to reach it.
   It creates a Static Connection Template for `POST /v1/responses` on EnMaaS and
   registers the key with OCE's TokenService as a static Source linked to that
   Template. It then creates `codex-test`, its configuration and permissions, and
   deploys it once. It applies the Agent's network grants, waits for the active
   revision, and requires a reply containing `OCE_READY`.
6. **Verify and print access details.** [`access.sh`](access.sh) starts or
   reuses the loopback OCE forward, verifies OCE HTTPS, HyperShell login, and
   external OpenShell gRPC health, then prints the final summary.

A failed stage stops the command and identifies the state directory. Resolve
the reported error, then rerun the same command with the same key file.

## Open the consoles and test the Agent

The final summary groups the live URLs and login details into **HyperShell**,
**OpenShell gateway**, **OCE and Codex**, and **Local access** sections. Like
`make kind-up`, it uses color in a terminal and honors `NO_COLOR`. Redirected
output and the saved `access.txt` remain plain text.

- **HyperShell:** open the printed web console URL and log in with
  `admin / admin` or `developer / developer`. The assigned host port can change
  when you recreate the cluster, so use the URL from the latest run.
- **OpenShell gateway:** use the printed API endpoint with the OpenShell CLI.
  Set `SSL_CERT_FILE` to the printed HyperShell CA file.
- **OCE:** open `https://console.hypershell-oce.oce.localhost:18443/console/` and
  log in as `admin@oce.localhost`. Read the password from the printed
  `initial-admin-password` file; the command does not print it.
- **Codex:** follow the test Agent link, then choose **Open Agent UI** to chat.

Trust the two printed local CA certificates in your browser for HyperShell and
OCE HTTPS. If the cluster runs on a remote host, SSH-forward the printed
HyperShell port and port `18443` to your laptop and use the same hostnames.

To retrieve the summary later:

```shell
cat "${XDG_STATE_HOME:-$HOME/.local/state}/oce-hypershell-kind-current/access.txt"
```

## Reruns, state, and source changes

Setup stores credentials, its private kubeconfig, image references, and install
receipts under `${XDG_STATE_HOME:-$HOME/.local/state}`. The symlink
`oce-hypershell-kind-current` points to the selected installation. These files
contain secrets: keep them private and outside version control.

On a rerun, setup matches saved state to the live cluster's Kubernetes identity.
On macOS, it runs `make kind-fix-ports` for `hypershell-oce` before seeding
Keycloak. This directs localhost port 443 to OCE. If the proxy still uses a
former host address and HTTPS fails, the repair restarts the shared provider
and briefly interrupts all local Kind gateways.
It resumes incomplete work, reuses completed builds, and restores the OCE
forward if needed. It does not create another test Agent for that installation.
After cluster deletion, the next run allocates a fresh directory and fresh
credentials while preserving the old files. A stale `OCE_KIND_STATE` export or
make argument does not prevent this automatic recovery.

**Rerunning is not an image upgrade or a key rotation.** Completed HyperShell
baseline deployment and OCE builds are reused. To test changed source with a
clean installation, delete the disposable cluster as described below and rerun.
For an existing installation, use the individual build and install operations
in the [manual runbook](manual-setup.md). Changing the key file does not replace
the deployed model credential; use OCE's credential rotation flow.

## Troubleshooting

| Symptom | Next step |
| --- | --- |
| Setup stops partway through | Read the stage and error above the final failure message. Resolve it and rerun the same make command. State is preserved. |
| Port `18443` is occupied | Inspect the listener. Setup reuses a forward only if its HTTPS response validates against this installation's CA; it does not replace an unrelated process. |
| No saved installation matches the running cluster | Recover the cluster's original state. Setup refuses to adopt an unrecorded cluster or guess between multiple matching copies. |
| Codex deployment fails | Inspect the deployment in OCE and the saved `requested-revision`. Fix its reported error before retrying in OCE; the command does not create repeated revisions to mask a failure. |
| A credential write is reported as unconfirmed | Read back the OCE resource before retrying, as explained below. Do not delete a pending record blindly. |

If you moved state outside the managed directory or have multiple copies, pass
`OCE_KIND_STATE=/absolute/path/to/original-state` once to select it. Setup verifies
its cluster identity and remembers the choice. This is a recovery override;
normal setup and recreation do not require it.

The Template, Source, configuration, Agent, role, and access-binding APIs do
not provide idempotency keys. If a response is lost, setup retains the matching
`codex-*.json.pending` record and stops. Read back the corresponding resource and
save its confirmed response as the matching `.json` file. Remove a pending
record only after confirming that the resource was not created. Setup deploys
once and records `requested-revision`; reruns wait for that revision.

For individual commands, database checks, networking diagnosis, and installation
receipts, see the [manual setup and recovery runbook](manual-setup.md).

## Remove or recreate the environment

`make kind-teardown` removes both `hypershell-dev` and `hypershell-oce` when
present, including their in-cluster databases and volumes, and cleans up their
DNS containers and port forwarding. Saved OCE state remains on disk.

The following command deletes the `hypershell-oce` cluster, including its
in-cluster databases and volumes:

```shell
kind delete cluster --name hypershell-oce
```

Stop any remaining forwards for this installation and remove the
`hypershell-oce-dns` Docker container if present. See the
[manual removal instructions](manual-setup.md#remove-the-installation) for the
individual cleanup commands. Keep the state directory for diagnosis or remove
it deliberately when its credentials and records are no longer needed.

Run `make kind-up-with-oce` again with the same key file to create a fresh
installation. There is no state directory to rename or reset first.

## Validation and current limits

On 2026-11-09, the automated command completed on a fresh cluster with the
built-in kind networking and the default OCE Namespace. The `gpt-6-luna` Agent
returned `OCE_READY`, and external OpenShell gRPC health passed. That run retained
an old `OCE_KIND_STATE` argument and correctly selected fresh state.

On 2026-11-12, the Quay image workflow passed the OCE shell tests, repository
policy checks, and shell lint. The namespace patch applied to controller source
`5f498c7ec416e3a1d3b012f8644204edb13b477e`, and its `occ` CLI built successfully.
The Quay workflow has not yet been replayed on a fresh cluster with a live model request.

This integration is experimental and provides no high availability. The copied
OpenShell client certificate needs renewal synchronization before its 30-day
expiry; the local OCE browser CA also expires after 30 days. For a long-lived
environment, follow the [certificate guidance](manual-setup.md#inspect-an-installation)
and renew browser certificates. The live checks verify HTTP, gRPC, and a model
reply; they do not exercise interactive browser login or chat.
