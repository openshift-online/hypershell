# Managed service authentication matrix

`TestManagedServiceMatrix`, `TestKindSSOBearer` and `TestKindReplicaSSOBearer`
together cover OSG-SVCX-30.01. The separate [Codex
smoke](README.md) covers OSG-SVCX-30.02. All tests require explicit opt-in.

## Validate a signed SSO bearer in disposable Kind

Run this part on a Linux host with Go, local Docker, Kind, kubectl, Helm,
OpenSSL 3.5 or later and curl. From the repository root, first cache the public images.

```sh
for component in cli gateway supervisor sandbox; do
    docker pull "quay.io/opendatahub/odh-openshell-$component:v0.1.12-rhaiv.2"
done
docker pull registry.k8s.io/agent-sandbox/agent-sandbox-controller:v0.5.6
docker pull python:3.13-slim
docker pull kindest/node:v1.35.0
docker pull envoyproxy/envoy:v1.37.4
tests/e2e/codexservice/kind/run.sh
```

The script creates and removes its own Kind cluster, network, kubeconfig
and CLI home. It uses loopback TCP tunnels to the managed gateway for CLI
commands and to the supervisor for application traffic. Envoy uses hybrid
TLS 1.3 and calls the production authorization and stream handlers. The test
supplies route state, a local issuer and a one-run signing key. It sends
a three-minute signed access token without a session cookie. A signed token
for the wrong audience must fail with HTTP 401. No live platform token or
client is needed. Use the browser test below to exercise the actual broker.

The script runs the same eight combinations twice. The controller handles
authorization in the first run. That process exits. The script retargets the
two services to fresh sandbox ports and waits for the supervisor to report
both routes. In the second run Envoy uses SDS and the verifier's loopback
authorization and stream handlers. The verifier receives signed-token
verification keys from a local HTTPS JWKS server. Its publication endpoint
accepts policy via hybrid mTLS with test workload identities. Kubernetes
identity lookup uses a fixture. The controller request handler is absent.
For each service it requires five local authorization and stream checks,
three policy publications (initial SSO and both mode changes), and one
identity lookup. No request can depend on a controller service at this stage.

Each run sends the same signed header in all eight combinations. HTTP requires 200
and WebSocket requires 101 followed by a successful frame exchange. The
workload checks a digest and returns classifications only.

| HyperShell mode | OpenShell declaration | Identity and profile | Authorization at workload |
| --- | --- | --- | --- |
| SSO | `strip` | Present | Absent |
| SSO | `bearer-passthrough` | Present | Absent |
| Application-managed | `strip` | Absent | Absent |
| Application-managed | `bearer-passthrough` | Absent | Exact caller value |

## Validate managed ingress and browser sign-in

Use a disposable, service-enabled managed gateway on hyp0, hyp0-spoke0,
hyp0-spoke1 or hyp0-spoke2. Select an existing workspace. Use an OpenShell
gateway registration with the gateway's trusted HTTPS endpoint and no
endpoint or TLS override. Use short-lived logins for OpenShell, hsctl and oc.
The test needs gateway owner or administrator access, permission to create
and delete a sandbox and services, and read access to pods on the selected
OpenShift cluster. Use the hsctl build under test and OpenShell with
`--authorization-mode` and JSON service listing support.

The test creates one uniquely named sandbox with the UBI 9 Python 3.11 image
and two named service declarations. It deliberately grants anonymous access
to these test services for part of the run. The disposable workload only
reports classifications and process continuity. It offers no shell or model
access. The test deletes its two declarations and sandbox during cleanup.
If interrupted before cleanup, remove the run's `matrix-*` sandbox and its
declarations. Leave the gateway and other sandboxes intact.

Install the repository's web-console dependencies and Google Chrome on a
machine with a graphical session. Run from `tests/e2e` with the approved
gateway registration, workspace and explicit oc context.

```sh
HS_MATRIX_RUN=create-disposable-sandbox \
HS_MATRIX_GATEWAY=smoke-gateway HS_MATRIX_WORKSPACE=team-a \
HS_MATRIX_CONTEXT=approved-cluster \
go test -count=1 -timeout=20m -v -run '^TestManagedServiceMatrix$' ./codexservice
```

Sign in through the isolated Chrome window when prompted. Only that browser
handles the identity provider interaction. The test reads the short-lived
host-only session cookies through a private pipe. It never prints them or
persists a browser profile for reuse. Do not turn on debug logging or tracing.

| Access mode | OpenShell declaration | Expected result for the generated application bearer |
| --- | --- | --- |
| HyperShell SSO | `strip` | HTTP 401 before the workload |
| HyperShell SSO | `bearer-passthrough` | HTTP 401 before the workload |
| Application-managed | `strip` | Workload receives no authorization header |
| Application-managed | `bearer-passthrough` | Workload verifies the exact header |

The same disposable application bearer is used in every row for HTTP and
WebSocket upgrades. Under SSO, OSG-SVCX-13.06 requires rejection of an
application credential. A separate authenticated control uses the real
browser session on each host and requires verified identity with no
authorization header. The Kind test above independently checks the successful
SSO bearer path. Never replay a live user credential to a public service.

The workload counts marked requests so a later positive control detects
unexpected delivery of denied traffic. It deliberately tries to overwrite
the gateway's reserved cookie, set a sibling-domain cookie and return two
safe cookies. The client requires exactly the safe pair. It checks both
grant directions, a port change and deletion followed by recreation
with active WebSockets. Changing only `--authorization-mode` between `strip`
and `bearer-passthrough` in both directions must also close the old socket, change the version
and restore SSO until a fresh public grant is explicitly confirmed. The revocation
window starts when the change command returns. Every mode change compares
gateway and supervisor pod
and container identities, restart counters, the sandbox process nonce, the
OpenShell declaration and the reported service version.

For a local workload check without remote access, run
`go test -count=1 -run '^TestMatrixWorkload$' ./codexservice`. This exercises
the real fixture's HTTP and WebSocket reports before any ingress filtering.
It does not qualify the managed path.
