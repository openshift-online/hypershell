# HyperShell web console

The web console is a React 19 single-page application built with React Router Framework Mode, Vite, PatternFly 6, TanStack Query, React Intl, and the generated HyperShell SDK. A separate Fastify package serves the production assets and browser-facing security controls.

## Application boundaries

React, React Router, and TanStack Query are driving adapters. A real product workflow enters a framework-independent application use case, which owns the purposeful ports needed for API, session, storage, time, and domain-probe effects. SDK and other infrastructure imports belong only in concrete adapters and the explicit runtime composition root. Pure helpers and presentational components remain direct code and do not receive ceremonial interfaces.

API-backed workflows enter application use cases through capability-shaped ports. Generated SDK access is isolated in adapters, while TanStack Query owns presentation-side cache and synchronization policy.

`domain-probes/` is the shared browser/BFF probe contract and fan-out implementation. Each real workflow must own a closed probe union and checked catalog, then compose at least two production sinks. ESLint enforces the inward dependency rule, SDK and telemetry adapter boundaries, external-effect restrictions, and the production `console.*` ban.

## Prerequisites

- Node.js 24.18.1 (recommended; see the repository `.node-version`). Minimum supported: 24.11.0.
- pnpm 11.15.1

Install the pinned pnpm artifact without relying on Node's bundled Corepack:

```sh
bash scripts/bootstrap_pnpm.sh
pnpm install --frozen-lockfile
```

The bootstrap script downloads the exact npm tarball over TLS and verifies its committed SHA-256 digest before installation.

## Hot-reload development

Start the API in its isolated no-auth development mode in one terminal:

```sh
cd components/api-server
make run-no-auth
```

From the repository root, start Vite with React Router hot-module replacement:

```sh
pnpm dev
```

Open <http://127.0.0.1:5173>. Browser requests retain the production-shaped relative `/api` path and Vite proxies them to `http://127.0.0.1:8000`. Set `WEB_CONSOLE_API_ORIGIN` to another loopback HTTP(S) origin when needed; credentials and non-loopback targets are rejected. No browser-visible flag enables authentication bypass.

## Viewing UI mockups

Mockups in `specs/web-console/mockups/` have their own Storybook configuration. From the repository root, start it with:

```sh
pnpm --dir components/web-console storybook:mockups
```

Then open <http://127.0.0.1:6007>. Mockup stories are under `Mockups/...`. Use the `mockup-builder` skill (`skills/web-console/mockup-builder/`) to create or change them. To build the mockups without starting a server, run:

```sh
pnpm --dir components/web-console build:storybook:mockups
```

The generated static Storybook is written to `specs/web-console/mockups/storybook-static/`.

## Verification

```sh
pnpm check:web
pnpm --filter @openshift-online/hypershell-web-console exec playwright install chromium
pnpm test:e2e:chromium
```

The complete browser matrix is available through `pnpm test:e2e` after installing Chromium, Firefox, and WebKit.

The BFF session store's PostgreSQL adapter (row locks, rollback, migrations, and connection pools) has integration tests that need a real PostgreSQL server. Point `SESSION_STORE_TEST_DATABASE_URL` at a role that can create databases; each test creates and drops its own database:

```sh
podman run -d --rm --name console-session-it -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:5432:5432 postgres:18
SESSION_STORE_TEST_DATABASE_URL=postgres://postgres@127.0.0.1:5432/postgres \
  pnpm --filter @openshift-online/hypershell-web-console-bff test:integration
```

The deployed-cluster user journey runs with `make e2e-console`. Its shell
launcher only discovers the Kind or OpenShift console route; all browser
interactions and assertions are TypeScript Playwright tests using accessible
roles, labels, and visible names.

## Production container

Build from the repository root so the shared lockfile and SDK are available:

```sh
podman build --file components/web-console/Dockerfile --tag localhost/hypershell-web-console:dev .
podman run --rm \
  --read-only \
  --user 65532:65532 \
  --cap-drop ALL \
  --security-opt no-new-privileges \
  --publish 8080:8080 \
  localhost/hypershell-web-console:dev
```

The image is multi-stage and pins Red Hat's `hi/nodejs` builder and runtime
variants by per-architecture digest (`amd64` and `arm64`). `docker`/`podman`
`--platform` selects the pin. Its runtime contains the production BFF dependency closure and built assets, runs as a numeric non-root user, writes no files, exposes port 8080, and provides `/health/live` and `/health/ready` probes.

The BFF proxies `/api/*` to the fixed `HYPERSHELL_API_ORIGIN` origin, which defaults to `http://127.0.0.1:8000` for a colocated API. Set that variable to an HTTP(S) origin reachable from the container when the API is deployed separately. Browser cookies and authorization headers are not forwarded; the current product assumption is that all gateway records are visible. `HYPERSHELL_API_TIMEOUT_MS` bounds each upstream request and defaults to 30 seconds.

Optional browser-visible settings are validated at startup and relayed to the
browser through the runtime configuration allowlist. They are unset by default,
need no Secret, and an invalid value stops the BFF with an error that names the
variable.

- `HSCTL_DOWNLOAD_BASE_URL`: the `hsctl` release download directory for the
  Install `hsctl` docs page, relayed as `hsctl_download_base_url`. Write it as
  an absolute `https://host/path` URL without credentials, whitespace, control
  or format characters, backslashes, query, or fragment. A trailing slash is
  removed.
- `COST_CENTER_LOOKUP_URL`: the page for finding a cost center, linked from the
  platform service account Cost center helper text and relayed as
  `cost_center_lookup_url`. Write it as an absolute `https://host...` URL
  without credentials, whitespace, control or format characters, or
  backslashes. A query and a fragment are allowed, and the value is kept as
  written.

Production external HTTPS URLs are centralized in
`packages/gateway-management-ui/src/application/external-links.json`. Run
`pnpm --filter @openshift-online/hypershell-web-console routes:check` to keep
the route contract synchronized and reject hard-coded production SPA routes.
Run
`pnpm --filter @openshift-online/hypershell-web-console external-links:static`
to verify registry integrity and reject hard-coded production URLs. Run
`pnpm --filter @openshift-online/hypershell-web-console external-links:check`
to also fetch every routable registry URL with `HEAD`, a `GET` fallback,
bounded concurrency, and a timeout. Loopback and `.local` command endpoints are
validated but intentionally not fetched.

## Dashboard metrics

The BFF queries Prometheus from the server. The browser does not receive metrics
credentials. Existing dashboard access rules still apply.

| Variable                        | Purpose                                                                                                |
| ------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `PROMETHEUS_URL`                | Application metrics endpoint. Defaults to `http://127.0.0.1:9090` for local development.               |
| `PROMETHEUS_NAMESPACE`          | Instance namespace for gateway counts and provision duration. Omit only for a dedicated metrics store. |
| `CLUSTER_PROMETHEUS_URL`        | CPU, memory, node, and pod metrics endpoint. Defaults to `PROMETHEUS_URL`.                             |
| `CLUSTER_PROMETHEUS_TOKEN_FILE` | File with the bearer token for the cluster endpoint.                                                   |
| `CLUSTER_PROMETHEUS_CA_FILE`    | File with the trusted CA bundle for the cluster endpoint.                                              |
| `PROMETHEUS_QUERY_TIMEOUT_MS`   | Timeout for each query. Defaults to 10 seconds.                                                        |

Optional fleet source for control-plane and gateway metrics (OBS-GMD-09). Leave all of these
unset when one control plane writes to `PROMETHEUS_URL`:

| Variable                          | Purpose                                                                                                   |
| --------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `FLEET_PROMETHEUS_URL`            | Endpoint that aggregates the control-plane and gateway metrics of every physical cluster of the instance. |
| `FLEET_PROMETHEUS_INSTANCE`       | Required with `FLEET_PROMETHEUS_URL`. Value of the instance label for this console.                       |
| `FLEET_PROMETHEUS_INSTANCE_LABEL` | Instance label name. Defaults to `hypershell_instance`.                                                   |
| `FLEET_PROMETHEUS_TOKEN_FILE`     | File with the bearer token for the fleet endpoint. Requires an HTTPS URL.                                 |
| `FLEET_PROMETHEUS_CA_FILE`        | File with the trusted CA bundle for the fleet endpoint. Requires an HTTPS URL.                            |

Any `FLEET_PROMETHEUS_*` setting without `FLEET_PROMETHEUS_URL` is a
configuration error, so a partial setup fails at startup. With a fleet source,
the BFF reads the control-plane series (`gateway_sandbox_*`,
`gateway_certificate_*`, `oidc_client_*`, and `hypershell_*` reconciliation
series) and the gateway request series (`openshell_server_*`) only from that
endpoint and adds the instance matcher to every series
selector. An unreachable endpoint or an absent series makes the value
unavailable. The BFF never falls back to `PROMETHEUS_URL` for these series.

On OpenShift, use the application Prometheus endpoint for gateway metrics and
`https://thanos-querier.openshift-monitoring.svc:9091` for cluster metrics. Give
the console service account the `cluster-monitoring-metrics-api` Role through
a RoleBinding in `openshift-monitoring`. Mount a projected service account token
and a ConfigMap with the injected OpenShift service CA bundle. Set the two file
variables to these paths. The BFF reads both files for each request to support
rotation. File credentials require an explicit HTTPS cluster endpoint. TLS
verification stays enabled, and redirects cannot receive the token.

Cluster charts show the whole cluster. Gateway charts use the configured instance
namespace. Repeated gateway gauge samples from API replicas do not add to counts.
The instance filter is fixed by server configuration, not by browser input.
Query failures return HTTP 502. Provision duration has no data until a gateway
provision operation supplies observations.

The metric families have different namespace labels. API scrape metrics use
`hypershell_gateways_total{namespace="<instance>"}`; the gateway's own
namespace is the `gateway_namespace` label. The API server also emits the
provision series `gateway_provision_duration_seconds_*` durably per OBS-SLI-04;
these are fleet-level with no `k8s_namespace_name` (or any other gateway or
namespace identifier) label, so their queries are never namespace scoped. The
controller still sends sandbox attention gauges through OTLP, so `gateway_sandbox_*`
use `k8s_namespace_name="<instance>"`. Its scrape `namespace` label identifies the
collector's namespace, not the instance. Do not use that scrape label for OTLP
queries. Without a fleet source, every control-plane query carries
`k8s_namespace_name="<instance>"`, so a spoke control plane that runs in another
namespace on the same cluster is not counted; configure the fleet source for
multi-cluster instances.

Every replicated gauge is deduplicated before it is summed (OBS-GMD-10). The
BFF takes the `max` per producing entity, then sums:

- API-server gauges per gateway:
  `sum(max by (managed_cluster, gateway_namespace) (<gauge>{namespace="<instance>"}))`.
- Gateway phase counts:
  `sum by (phase) (max by (managed_cluster, phase) (hypershell_gateways_total{namespace="<instance>"}))`.
- Instance-wide API-server gauges: `max(<gauge>{namespace="<instance>"})`.
- Control-plane gauges per gateway:
  `sum(max by (hypershell_cluster_id, gateway_namespace) (<gauge>))`.
- Control-plane gauges per cluster: `sum(max by (hypershell_cluster_id) (<gauge>))`,
  or `min(...)` for minimums such as days to certificate expiry.

The Homepage, operational dashboard, and usage dashboard use the same
expressions, so the active sandbox count agrees on every surface.

Cluster queries accept samples with a value of zero, including idle CPU use,
zero ready nodes, and zero pod counts in a phase. An empty result means the
required series is absent, not that its value is zero. The backend returns 502
in that case. A new CPU series also needs enough samples for `rate()`;
the chart can be unavailable until those samples exist. Provision duration is
unavailable when the selected instance has no retained observations.

Both metrics paths limit each response to 4 MiB. The application path applies
the limit after decompression. Credential failures identify the environment
variable and the failure type in server logs. File paths and credential values
are not logged; the browser still receives only `Metrics unavailable`.

The reusable OpenShift deployment settings are in
[`deploy/gitops-base/components/openshift-dashboard-metrics`](../../deploy/gitops-base/components/openshift-dashboard-metrics/README.md).
Site overlays select that component and supply their application metrics endpoint
and instance RoleBinding. This component can also be used with the GitOps wrapper
from PR #251. The application owns its deployment patch and credential mounts.
