# Managed service authentication matrix

`TestManagedServiceMatrix` covers OSG-SVCX-30.01. The separate [Codex
smoke](README.md) covers OSG-SVCX-30.02. Both tests require explicit opt-in.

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
authorization header. The test keeps the application token separate from
real sign-in credentials.

Open gap: the SSO rows do not yet send a valid platform bearer access token
(OSG-SVCX-12, OSG-SVCX-13.06, OSG-SVCX-13.16). The session control does not
replace that case, because a request that carries `Authorization` uses only
the bearer path. Ingress accepts a bearer only with token type `Bearer` and an
audience that names the gateway's application client
`hypershell-services-<gateway>`. That client is confidential and browser-only,
and no client that this repository provisions adds it to an access token
audience. No documented login supplies such a token today. The owner decides
how the test gets one.

The workload counts marked requests so a later positive control detects
unexpected delivery of denied traffic. It deliberately tries to overwrite
the gateway's reserved cookie, set a sibling-domain cookie and return two
safe cookies. The client requires exactly the safe pair. It checks both
grant directions, a declaration revision and deletion followed by recreation
with active WebSockets. It also exposes the same service again on the same
port with only the other `--authorization-mode`, in both directions. Each
re-exposure must report a new service version, end the open WebSocket, keep
the gateway and supervisor pods, and restore HyperShell SSO. A public change
without confirmation must fail. After a confirmed change, the new flag alone
decides whether the workload receives the exact application bearer. The
revocation bound starts when the change command returns. Every mode change
compares gateway and supervisor pod and container identities, restart
counters, the sandbox process nonce, the OpenShell declaration and the
reported service version.

For a local workload check without remote access, run
`go test -count=1 -run '^TestMatrixWorkload$' ./codexservice`. This exercises
the real fixture's HTTP and WebSocket reports before any ingress filtering.
It does not qualify the managed path.
