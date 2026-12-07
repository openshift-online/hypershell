# Gateway authentication

`E2E_GATEWAY_AUTH` selects how the Go suite (`tests/e2e`, run by `make e2e`)
authenticates to the gateways it creates.

| Value | Where it runs | Per-gateway token |
|-------|---------------|-------------------|
| `identity` (default) | long and short | The management identity's own token from `AcquireGatewayTokenWithRole`. With `E2E_OIDC_GRANT=client_credentials` this is a Keycloak token exchange, so the OIDC client needs exchange rights. Unchanged. |
| `service_account` | short only | A short-lived gateway service account's `client_credentials` token. No token exchange. |

Any other value fails `SetupSuite`, as does `service_account` outside
`E2E_MODE=short`. Long-mode user and platform RBAC checks keep using the
`identity` path.

## Service-account mode for unattended gates

```sh
E2E_MODE=short E2E_GATEWAY_AUTH=service_account \
E2E_OIDC_GRANT=client_credentials \
E2E_OIDC_SA_CLIENT_ID=... E2E_OIDC_SA_CLIENT_SECRET=... make e2e
```

The management client needs only the realm roles `gateway:creator` and
`hypershell-users`. It does not need token exchange (`standard.token.exchange.enabled`
can be `false`), `platform:admin`, impersonation, or Keycloak administrator
access. The suite uses none of those in this mode.

The suite creates each gateway under that identity, then calls the existing
`/gateways/{id}/service_accounts` API as the gateway's owner. The controller
creates a separate subject holding exactly that gateway's `openshell-admin` and
`openshell-user` roles. This is automation operating under its own authority; it
does not impersonate a human. The primary gateway (provisioned in suite setup,
asserted by P1.3 to P1.5) and the P2.1 sandbox gateway each get their own account.

Credential handling:

- Credentials expire after two hours. The secret lives only in memory or in a
  `0600` file in a `0700` run-private directory, and is never logged.
- The secret is sent only to the expected HTTPS token endpoint (the issuer in
  `E2E_OIDC_ISSUER` plus `/protocol/openid-connect/token`), without following
  redirects, and only after the credential is checked.
- Access tokens last about five minutes. They are renewed before they expire and
  before every CLI operation, by atomically replacing the CLI's `oidc_token.json`.
- A gateway token must have exactly the gateway's audience, the service account's
  subject and issuer, and exactly `openshell-admin` and `openshell-user`.
- Retiring an account (`TearDownSuite` for the primary gateway, P2.1 for the
  sandbox gateway) revokes it, checks that the token endpoint then rejects it with
  `invalid_client` or `unauthorized_client`, and deletes it. The primary gateway's
  account is retired in teardown rather than in P2.3, so it never races with P2.5's
  use of the primary gateway. Already issued tokens may stay valid until they
  expire; the check concerns new issuance.
- Teardown retires any account still live and removes the credential directory and
  the CLI token files on every path, including `E2E_SKIP_CLEANUP=1`. That variable
  keeps gateways for inspection, never credentials.

Short mode already skips every step that needs a second principal: P2.2
(developer and platform-admin RBAC), P2.4, P2.5, P2.6, P3.1, and the
device-authorization sub-check of P1.3 are long-only. The remaining steps act as
the management identity and the gateway service accounts.

If a gateway token request fails in `identity` mode on OpenShift, the error now
includes the last token endpoint response (HTTP status and OAuth error code), so
a refused token exchange is visible instead of only "never gained role".

Run `go -C tests/e2e test ./... -skip 'TestE2E$|TestMatrix$'` for the unit tests
of mode selection, the credential lifecycle, renewal, and claim checks. The
retired Bash suite's helpers (`gateway_service_account.sh` and `.py`) and their
tests remain for `make ci-test`; the Go suite does not use them.

# Running phases and steps in isolation

The shared primary gateway is provisioned once in suite setup through an idempotent
`ensurePrimaryGateway` helper, not inside the P1 steps, so any phase or any single
step can be reproduced on its own with `go test -run`. Every step is a named
subtest nested under its phase (`TestE2E/TestPhases/Phase-P<n>/P<n>.<m>-<slug>`), so
the same `-run` shape targets a whole phase or one step:

```sh
# A whole phase:
go -C tests/e2e test . -run 'TestE2E/TestPhases/Phase-P2' -v
# A single step (nested under its phase):
go -C tests/e2e test . -run 'TestE2E/TestPhases/.*/P2\.5' -v
go -C tests/e2e test . -run 'TestE2E/TestPhases/.*/P1\.2' -v
```

`make e2e` accepts an `E2E_RUN` filter that builds the right pattern for you. A
`Phase-P*` value runs the whole phase; any other value is treated as a step id:

```sh
make e2e E2E_RUN=Phase-P2      # the whole P2 phase
make e2e E2E_RUN='P2\.5'       # just the P2.5 step (escape the dot)
```

When the filter selects P1, or runs the full suite, the primary gateway is
provisioned eagerly at `Phase-P1` start. When it selects a later phase or an
individual P2/P3 step that reads the primary gateway (P1.1-P1.5, P2.5, P2.6, P2.9,
P2.11, P3.1), that step calls `ensurePrimaryGateway` and provisions it on demand.
A step that does not use the primary gateway (for example P0.1, P2.1, P2.4) skips
provisioning it entirely. The long-mode orphan reaper is seeded in `SetupSuite`;
an isolated `P2.3` run self-seeds it.

For fast local iteration, set `E2E_PRIMARY_GATEWAY_ID` to an existing running
gateway's id. Setup adopts that gateway instead of creating one and does not delete
it in teardown, so repeated single-step runs skip the provisioning wait.

## Platform gateway policy checks

Short mode (E2E-CORE-49) runs the `policy-canary` subtest inside P2.1 on the
P2.1 gateway, as the run's own identity, through the API and the CLI only:

1. `GET /gateways/{id}/effective_policies` lists `e2e-enforcement-canary`
   enforced and `Applied` within `E2E_PROVISION_TIMEOUT`.
2. `sandbox create e2epol-<token>-deny --cpu 1100m` fails with
   `PERMISSION_DENIED`. The message names the canary, carries its user message,
   and states `allowed: at most 1`.
3. `sandbox create e2epol-<token>-allow` with no resources must succeed and
   the sandbox must become reachable with `exec`. The reserved prefix is 7
   characters, so the name fits the gateway's 19-character limit. The
   `default-injection` subtest reads the
   `hypershell.redhat.io/policy-defaults-applied` annotation with
   `sandbox get <name> -o json` and expects the fleet default requests and
   limits. Long mode also checks the pod spec.
4. `sandbox create e2ecol-<token> --cpu 1100m` (no reserved prefix) must be
   admitted: not rejected by the canary, and listed. It is deleted as soon as it is
   listed, without waiting for Ready, so the check needs no node with more than 1 CPU
   free. The P2.1 lifecycle sandbox uses the fleet default resources.

If the canary never becomes `Applied`, the subtest is skipped, never passed,
when either of these is true: the canary's per-gateway status says
`HYPERSHELL_POLICY_CANARY_ENABLED=false`, or the identity cannot read that
status. Otherwise, the subtest fails.

Long mode runs P2.12 `platform-gateway-policies` (E2E-CORE-50) on its own
gateway, on Kind with the password grant. It creates a runtime user. The
platform admin grants that user `platform-policy:admin` with a global
RoleBinding. The step then covers audit findings, the switch from audit to
enforce within 60 seconds without a gateway restart, a denial that lists two
policies, and write-time validation (400). It also checks that a gateway user
can read but gets 403 on writes. Finally, it freezes the sidecar with
`ctr task pause` on the Kind node: create fails closed, while stop and delete
fail open. It deletes every policy, binding, and user it creates.
`E2E_POLICY_FINDINGS_TIMEOUT` (default 120 seconds) bounds the wait for the
audit finding.

## Gateway backup and restore

Long mode runs P2.14 `gateway-backup-restore` (GTW-BKP-18) on its own gateway
when the suite's cluster advertises `purpose/gateway-backup`, and skips
otherwise. The gateway gets rows in a marker table of its database, three
provider secrets in its Vault mount (written as the gateway's own
ServiceAccount), an `openshell-user` service account that runs a sandbox in the
`default` workspace, and an owner binding for the developer. As platform admin
the step takes two backups, deletes the gateway, alters the `database` object
of the second backup in the bucket and expects its restore to fail without
change, then restores the first backup onto the source cluster. It compares the
rows, provider secrets, role bindings, client IDs and service-account
workspace membership with the state before the backup, checks that the gateway
signs with a new JWT `kid` (the key is not backed up), requests a rebuild of
the backed-up sandbox and runs `id -u` in it with the service account's original
client ID and secret. The developer gets 403 on every backup and restore call.
Restore onto a second cluster runs only when another cluster advertises
`purpose/gateway-backup`; in Kind it is skipped. Run it alone with
`make e2e E2E_RUN='Phase-P2/P2\.14'` (see `DEVELOPMENT.md`).

## Failure diagnostics

Every failed Go E2E suite collects cluster diagnostics before teardown, whether
it runs locally, in GitHub Actions, or as a managed-cluster promotion gate. The
test log includes pod readiness and descriptions, platform and gateway workload
logs, events, Gateway API and OpenShift Route status, tracing state, and
OpenShell console state. Credential-shaped values and private keys are redacted
before emission.

Set `E2E_DIAGNOSTICS_DIR` to also write the redacted sections as `0600` files
under a per-run directory. GitHub Actions sets this variable and only uploads
the files; diagnostic collection itself remains part of the test. Collection is
best-effort and bounded to 45 seconds by default. Override that bound with
`E2E_DIAGNOSTICS_TIMEOUT` when a slow remote cluster needs more time.

The controller also has an opt-in test against a disposable Keycloak realm:

```sh
cd components/control-plane
# Set KEYCLOAK_INTEGRATION_URL, KEYCLOAK_INTEGRATION_REALM,
# KEYCLOAK_INTEGRATION_CLIENT_ID, and KEYCLOAK_INTEGRATION_CLIENT_SECRET
# for a provisioner in an isolated test instance, then:
go test ./internal/serviceaccountkeycloak -run TestIntegration -v
```

It provisions two gateways and scoped machine accounts, adds an unrelated
gateway-admin grant to each subject, and verifies audience and role isolation
plus revocation against real issued tokens. The test removes its resources.
