# Direct sandbox application ingress on Kind

Run the disposable integration test from the HyperShell repository root.

```sh
bash scripts/kind/apps/run.sh
```

Use a Linux host with Docker, Kind, kubectl, Helm, Go, Python 3 with Beautiful
Soup, jq, curl with HTTP/2 and hybrid TLS support, OpenSSL 3.5 or newer, and GNU
coreutils. The host must be able to reach the Docker Kind node IP. The test
needs ports 18081 and 18082 on loopback. It creates its own kubeconfig, refuses
an existing hsapps cluster, uses the pinned OpenShell CLI image, and removes the
cluster and temporary key material on exit. Docker retains cached images. The
test never needs production credentials.

## Full console and API

The deployment configuration is in
[the sandbox services component](../../../deploy/components/sandbox-services/README.md).
The commands below target a running hsfull session with local login helpers,
browser certificate pins and Kind DNS mappings. The launcher opens the
standard console. It does not create the platform or intercept API requests.

```sh
scripts/kind/apps/preview.sh full
scripts/kind/apps/preview.sh proof
# For an existing lazy-proof gateway
scripts/kind/apps/preview.sh lazy
export PATH="$XDG_RUNTIME_DIR/hsfull/bin:$PATH"
hsctl whoami
hsctl list gateways
hsctl list services --gateway services-proof
hsctl list apps -o json
```

Open a managed gateway you own or administer and choose Services after Connection.
New managed gateways and managed gateways upgraded from before this feature start discovery automatically. The first exposed
service provisions the gateway's OAuth2 Proxy and Keycloak client.
Gateway owners and administrators can disable all exposure from this tab or run
`hsctl update gateway ID --service-discovery-enabled=false`. To enable an
existing gateway, use the tab or `--service-discovery-enabled=true`.
The Kind issuer uses a synthetic test user.

```sh
openshell-proof service expose web-demo 8000 example
hsctl list services --gateway services-proof
hsctl get service SERVICE_ID
hsctl update service SERVICE_ID --authentication public --confirm-public
hsctl update service SERVICE_ID --authentication required
openshell-proof service delete web-demo example
```

The temporary shell wrapper only handles login and configuration. The shared
CLI command tree implements all service operations. Without changing PATH use
`scripts/kind/apps/preview.sh hsctl list services`. Close the session early
with `scripts/kind/apps/preview.sh stop`. The application integration harness
below exercises the lower-level data path separately from the platform API.

## What the test runs

Two OpenShell Helm installations share one Envoy listener and one edge
certificate for `*.apps.hypershell.localhost`. Blue has a shared supervisor.
Green uses a dedicated supervisor. Each gateway has a different private
application certificate pinned by its Envoy upstream. Gateway-mediated
application routing is disabled in both installations.

The test issues a different short-lived discovery certificate to each reader,
with the reserved discovery OU and an all-workspaces grant for that exact
fingerprint. The controller subscribes to replacement snapshots. It checks
the hash against the configured installation name and requires a ready
supervisor address in that installation's namespace. Expiration, removal,
ambiguous ownership, and installation mismatches deny new requests. Envoy
consumes REST xDS and calls the loopback authorization service for request
metadata. The controller never relays HTTP bodies or application streams.

The existing controller supports the loop under `HYPERSHELL_APPS_CONFIG`.
This test invokes the same binary with `apps /config/apps.json` to run just
that loop. See `lab.py` for its config, least-privilege Kubernetes pod list
permissions, Pod layout, shared localhost endpoints and application network
policies. The test places the local Keycloak broker, a separate OAuth2 Proxy
per gateway, controller and Envoy in a single Pod. Only the controller mounts
the Kubernetes API credential, reader identities and callback manager secret.

## Authentication and exposure

The test realm starts with two marked confidential clients, no redirect
URIs and a synthetic user. The controller reconciles exact callback URLs on
the marked clients from discovery. The browser flow uses a per-host callback,
PKCE and host-only Secure HttpOnly cookies with the `__Host-` prefix. The
fixture drives HTTP redirects and submits Keycloak's login form. It checks the
cookie attributes and isolates the cookie jar by hostname. Interactive mode adds a real Chrome browser. Both modes use local
Keycloak and a test user. Red Hat SSO is outside the lab.

Protected applications receive `X-HyperShell-User-ID` from the subject,
`X-HyperShell-Name` and a verified `X-HyperShell-Email` when available.
The app owns authorization beyond successful authentication. The ingress
removes caller-supplied identity, OAuth credentials and cookies. The current
prototype also removes application Set-Cookie responses. Public services get
no identity. Cross-origin browser requests are restricted.

The fixture exposes port 8000 for HTTP and WebSocket, and port 9000 with
`--backend-http-version 2` for native gRPC. The RPC client sends an access
token in authorization metadata. An absent or wrong-audience token is denied.
Only the disposable realm enables a password grant for the test driver. A
production client needs an approved interactive or workload flow to obtain a
short-lived token with the correct audience.

The lifecycle test registers a third service through OpenShell alone. It
waits for login, then explicitly changes that installation to public with
`/controller apps-access HOST public VERSION` in the controller container. This
operator test command uses a private Unix socket available only in the
isolated mode. The reversal is `/controller apps-access HOST authenticated VERSION`.
Overrides are memory-only. A restart, withdrawal, replacement or lease gap
defaults back to authenticated. The regular controller has no local policy
socket. The full console and hsctl call the platform API.

## Scope and production prerequisites

See the deployment component for prerequisites and limitations. The isolated
Kind fixtures use NodePorts and a synthetic broker. They cannot establish
compatibility with the OpenShift Gateway or RH SSO.

## OpenShift Gateway feasibility

The production candidate is a wildcard listener for
`*.apps.hyp0.infra.hypershell.app` on the managed Gateway with a separate
DNS-01 certificate. Gateway API describes resources. On hyp0 the managed
implementation translates those resources to Envoy configuration through
Istio. The local lab programs Envoy directly to prove the upstream
supervisor protocol. It does not exercise the OpenShift implementation.

For a managed implementation, validate one HTTPRoute per discovered hostname
and a controller-owned Service and EndpointSlice for each supervisor target.
Keep ownership in a trusted namespace with restricted route attachment,
backend permissions and network policies. Confirm per-host backend SNI,
gateway-specific certificate trust, HTTP/2 and upgrade handling, external
authorization and header removal. BackendTLSPolicy targets a backend, so
different SNI values can require distinct Services even at one IP. Measure
object churn and convergence before choosing this design. Never fall back
to forwarding through the OpenShell gateway.

The sampled hyp0 Gateway on OpenShift 4.22.20 uses openshift-default with
Istio 1.28.10. Both sampled hub and spoke hosts accepted classical TLS 1.3
and rejected an X25519MLKEM768-only offer. The two existing wildcard
listeners cover different DNS suffixes from the proposed apps wildcard.
The [4.22 ingress operator](https://github.com/openshift/cluster-ingress-operator/blob/release-4.22/pkg/operator/controller/gatewayclass/istio_sail_installer.go)
owns the mesh configuration. Its overrides expose no curve selection.
[Istio's PQC guidance](https://istio.io/latest/blog/2026/pqc-update/)
describes mesh-wide settings for Kubernetes Gateways. Request a supported
operator setting for `meshConfig.tlsDefaults.ecdhCurves` and validate
the Red Hat proxy build, compliance constraints and dependent clients on
a staging cluster. Test every affected listener and backend. An upgrade
that merely offers hybrid alongside classical exchange fails a strict
hybrid requirement. Do not edit generated ConfigMaps or deployments.

For an approved test hostname use the following read-only handshake probes.
The hybrid probe must verify and negotiate TLS 1.3. The classical probe must
fail on a strict listener. Also verify the negotiated groups on the backend
and check client compatibility before any rollout.

```sh
for group in X25519MLKEM768 X25519; do
    openssl s_client -brief -connect "$host:443" -servername "$host" \
        -verify_hostname "$host" -verify_return_error -tls1_3 -alpn h2 \
        -groups "$group" </dev/null
done
```

On the local installation with the older `demo` supervisor, run
`scripts/kind/apps/preview.sh restart` to review the downtime dialog on
**local-demo → Services**. The script leaves the decision to you. Cancel
keeps the sandbox running. Once that supervisor has been replaced, use
`scripts/kind/apps/preview.sh full` to inspect the updated inventory.
