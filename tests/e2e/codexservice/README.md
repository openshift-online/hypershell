# Codex WebSocket smoke test

This opt-in test covers OSG-SVCX-30.02. Run the commands from `tests/e2e`.
Use `-count=1` to avoid Go test caching.

## Check the test workload locally

Install Python 3 and Codex CLI with support for `app-server --ws-auth capability-token --ws-token-sha256`.
The local test starts that executable on a free loopback port. It needs no
model account and makes no model requests.

```sh
HS_CODEX_SMOKE=local go test -count=1 -v ./codexservice -run '^TestLocalCodex$'
```

This checks the workload only. Run the managed test to qualify ingress.

## Qualify a managed service

Use a dedicated, disposable managed sandbox with Python 3 on its non-login PATH
and the standalone Codex executable at `/sandbox/codex`. The test uses a
private directory under `/sandbox` for Codex and its SQLite temporary files. The existing OpenShell registration must use the managed
HTTPS gateway address on hyp0, hyp0-spoke0, hyp0-spoke1 or hyp0-spoke2.
Use current short-lived logins for OpenShell and hsctl.
Do not use an endpoint override, insecure TLS, or debug logging.

Prepare a named test service on an unused unprivileged port in that sandbox.
Declare it with OpenShell authorization mode `bearer-passthrough` and use
HyperShell to select application-managed authentication. Wait for the public
grant to be active. Use only an approved test fixture. Anyone can reach the
port while that grant applies. The test creates no grants or declarations.

```sh
HS_CODEX_SMOKE=managed HS_CODEX_GATEWAY=smoke-gateway \
  HS_CODEX_WORKSPACE=team-a HS_CODEX_SANDBOX=disposable HS_CODEX_SERVICE=codex \
  go test -count=1 -v ./codexservice -run '^TestManagedCodex$'
```

The test derives the host from the registered gateway namespace, workspace,
sandbox and service. It verifies the OpenShell declaration on the first page
and checks the matching active HyperShell grant before running sandbox exec.
The WebSocket client requires the application host's trusted TLS certificate,
TLS 1.3 and X25519MLKEM768. It connects directly to that hostname.

Each run creates a random in-memory capability. Only its SHA-256 digest goes
to the fixture over stdin. The sandbox runs Codex with a temporary home and
terminates it on completion or timeout. The test compares missing and incorrect
credential responses with the HTTP 401 bodies returned by that exact Codex
process on loopback. A generic ingress denial fails the check. The correct
credential must upgrade the connection and complete the Codex JSON-RPC
initialization exchange. Only outcomes are reported. Do not attach raw logs,
headers, bodies or CLI output as evidence.

Remove the temporary declaration and dispose of the sandbox through the
approved fixture teardown. This test leaves existing access policies unchanged.
