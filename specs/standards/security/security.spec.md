# Security Standards

**When to load:** Working on authentication, authorization, or handling sensitive data.

## Critical Security Rules

### Requirement: SEC-STD-01 -- Secret Handling

**1. No Secrets in Logs or Routine Responses**

```go
// FORBIDDEN
log.Printf("Kubeconfig: %s", kubeconfigSecret)
log.Printf("Connection string: %s", connSecret)

// REQUIRED
log.Printf("Secret reference: %s (len=%d)", secretName, len(secretValue))
```

Routine resource responses and read endpoints SHALL NOT contain secret values.
A credential-creation or credential-replacement endpoint MAY return a newly generated
secret to the authenticated caller. It MAY return that secret only once. The response
MUST use `Cache-Control: no-store`. Logs and telemetry MUST redact the secret. The
application MUST NOT store it in a database, event stream, or query cache. Later read
responses MUST omit it.

**2. Secret References, Not Inline Secrets**

All sensitive values (kubeconfig, database credentials) SHALL be stored as Kubernetes Secret references, not inline in the database. The model stores the secret name/path, not the secret value.

**3. Secret Store Access Is Single-Directional per Component**

Access to the configured secret store SHALL be split by component and direction. The
API server SHALL be write-only to the store: it writes submitted credential material
to the store (through its `pkg/secretstore` client) and persists only the reference (a
`SecretSource` record), and it SHALL NOT read stored material back. The control plane
SHALL be read-only from the store: it reads referenced durable material (through its
read-only `pkg/secretstore` client) and uses it to realize the agent's credentials as
OpenShell **providers** on the gateway/workspace, and it SHALL NOT write material to
the store. HyperShell SHALL NOT render agent provider credentials as raw Kubernetes
`Secret`s and SHALL NOT resolve `SecretSource` material through an `ExternalSecret`
object or External Secrets Operator. This scoping applies only to
`SecretSource`/secret-store resolution and does not govern the unrelated ESO-based
subsystems (for example ephemeral-ci-secrets, ephemeral-test-credentials,
gateway-database, and the global-architecture platform secrets), which retain their own
secret mechanisms.

Raw stored material SHALL NOT be returned by any API read endpoint, SHALL NOT be
carried on any gRPC message (the `SecretSource` gRPC message has no value field), SHALL
NOT be persisted in the database, and SHALL NOT appear in logs, events, or the query
cache.

The control plane SHALL NOT place or rotate a raw credential `Secret`. Keeping the usable
credential current is owned by the refresh strategy's rotation owner: for the strategies
OpenShell supports natively (`google-service-account-jwt`, `oauth2-refresh-token`,
`oauth2-client-credentials`, `aws-sts-assume-role`, `static-token`) OpenShell mints and
rotates the short-lived credential itself, and the control plane SHALL NOT mint, refresh,
or rotate it; for GitHub App credentials (the `app-installation-token` intent, which the
installed OpenShell CLI does not refresh) a bounded control-plane GitHub rotator mints the
installation token from the stored PEM and sets it on the OpenShell provider through
`provider update --credential`, re-minting before expiry. A reference whose material has
not yet been supplied is a benign waiting state, not a failure: the control plane SHALL
hold with a `SecretPending` condition that gates PROVIDER CREATION, SHALL NOT configure a
provider with empty material, and SHALL converge when the material first appears (see
[`platform/agent-secret-late-binding.spec.md`](../../platform/agent-secret-late-binding.spec.md)).

**Three separate secret planes, never conflated.** The agent-secret plane (the
per-cluster store holding `secret/data/hypershell/secret-sources/*` that holds
`SecretSource` material) SHALL be kept SEPARATE from the gateway-provider Vault plane
([`platform/openshell-gateway-credentials.spec.md`](../../platform/openshell-gateway-credentials.spec.md))
and from the application-secret plane (Secrets Manager plus External Secrets Operator).
The three planes SHALL NOT share paths, policies, or identities and SHALL NOT be
conflated.

**Distributed per-cluster reads; no global runtime store.** `SecretSource` material SHALL
be read cluster-locally: the control plane reads referenced material from the LOCAL store
of the cluster the owning agent is assigned to and uses it to configure that agent's
providers. There SHALL be no hub staging store, no material transfer through the hub, and
no global runtime reader that every control plane consults.

**Scoped per-cluster writer.** Uploading material into a cluster's agent-secret store
SHALL use a per-cluster, least-privilege WRITER identity authorized only to write under
`secret/data/hypershell/secret-sources/*` on that cluster. The writer SHALL NOT be
granted read access to provider material and SHALL NOT be granted write access to the
gateway-provider Vault plane.

#### Scenario: SEC-STD-01.01 -- Store access respects component direction

- GIVEN a user submits credential material to the API server
- WHEN the API server stores it
- THEN the API server SHALL write the material to the store and persist only a `SecretSource` reference
- AND the API server SHALL NOT read the material back from the store
- AND when the control plane provisions a resource that references the `SecretSource`, it SHALL read the material through its read-only store client and realize an OpenShell provider from it, rendering no raw credential `Secret` and using no `ExternalSecret`

#### Scenario: SEC-STD-01.02 -- Agent material is read cluster-locally and the writer is confined

- GIVEN an `AgentRuntime` placed on cluster `Y` with a `SecretSource` reference
- WHEN its material is uploaded by the per-cluster writer identity and later consumed
- THEN the material SHALL be written and read only within cluster `Y`'s local agent-secret store, never a hub or global store
- AND the writer identity SHALL be permitted to write only under `secret/data/hypershell/secret-sources/*` and SHALL NOT read provider material or write the gateway-provider Vault plane

#### Scenario: SEC-STD-01.03 -- OpenShell-native strategy rotation is owned by OpenShell

- GIVEN an agent credential realized as an OpenShell provider from stored durable material with an OpenShell-native refresh strategy (`google-service-account-jwt`, `oauth2-refresh-token`, `oauth2-client-credentials`, `aws-sts-assume-role`, or `static-token`)
- WHEN the short-lived usable credential expires
- THEN OpenShell SHALL mint and rotate it under the provider `refresh_strategy`
- AND the control plane SHALL NOT mint, refresh, or rotate the credential and SHALL NOT render or re-place a raw credential `Secret`

#### Scenario: SEC-STD-01.04 -- GitHub App credential rotation is owned by the control-plane rotator

- GIVEN an agent GitHub provider realized from a stored GitHub App PEM (the `app-installation-token` / `app-private-key` intent), which the installed OpenShell CLI does not refresh
- WHEN the short-lived installation token approaches expiry
- THEN the bounded control-plane GitHub rotator SHALL mint a fresh installation token from the PEM and set it on the OpenShell provider through `provider update --credential`
- AND OpenShell SHALL NOT rotate it and the control plane SHALL NOT render or re-place a raw credential `Secret`

### Requirement: SEC-STD-02 -- Input Validation

**1. Validate All User Input**

```go
if !isValidK8sName(name) {
    return fmt.Errorf("invalid name format: must be a valid K8s DNS label")
}
```

**2. Sanitize for Log Injection**

```go
name = strings.ReplaceAll(name, "\n", "")
name = strings.ReplaceAll(name, "\r", "")
```

### Requirement: SEC-STD-03 -- Container Security

All containers must set:
- `AllowPrivilegeEscalation: false`
- `Capabilities.Drop: ["ALL"]`
- `runAsNonRoot: true`

**Note:** HyperShell runs no PostgreSQL containers. The API server, Keycloak, and
per-gateway databases live on externally provisioned servers outside the cluster, so
no database container security configuration is needed on the HyperShell side.
Development and CI stand-in PostgreSQL servers simulate those external servers and
are not HyperShell components. The control plane's admin connection to the gateway
database server always uses `sslmode=verify-full` with an operator-supplied CA
bundle; there is no TLS downgrade setting for it. Gateway workloads connect to their
own database with `sslmode=require` instead, because the upstream OpenShell Helm
chart has no mechanism to mount a CA bundle into the gateway pod for this connection
(see
[`openshell-gateway-database.spec.md`](../../platform/openshell-gateway-database.spec.md)).

### Requirement: SEC-STD-04 -- Gateway Access Isolation

Gateways are scoped by per-gateway RBAC RoleBindings (`gateway:owner`, `gateway:admin`, `gateway:viewer`). All gateway queries MUST filter by the caller's RoleBindings so users can only see and operate on gateways where they have a binding. See [`security/rbac-enforcement.spec.md`](../../security/rbac-enforcement.spec.md) for the scope-aware RBAC model and [`platform/openshell-gateway-keycloak.spec.md`](../../platform/openshell-gateway-keycloak.spec.md) for the Keycloak OIDC role bridge.

#### Scenario: SEC-STD-04.01 -- Cross-User Gateway Access Prevention
- GIVEN user A querying gateways
- WHEN user A has no RoleBinding on a gateway
- THEN the query SHALL NOT return that gateway
- AND direct access by ID SHALL return 404 (not 403) to avoid revealing existence

### Requirement: SEC-STD-05 -- Cryptographic Guardrails

These rules keep cryptography safe and easy to change. They also keep the
post-quantum key exchange that current runtimes turn on by default. This supports
the Red Hat Product Security Standard for post-quantum cryptography (PSS.PQC).

**Scope:** Go, TypeScript, JavaScript, Python, and shell code that ships in a
HyperShell image, runs in a deployment or release pipeline, or is an operator
procedure. Test code, generated code, and Kind-only development scripts are out of
scope. `make check` enforces rules 2, 3, 5, 6, and 7 with
`scripts/check_crypto_guardrails.py`.

**1. Use established implementations**

Code SHALL use cryptographic primitives from an established implementation: for
example, the Go standard library, OpenSSL (through `node:crypto`, Python, or the
`openssl` command), or browser Web Crypto. Code SHALL NOT implement its own
cryptographic primitives.

**2. Do not pin key-exchange groups or cipher suites**

A Go `tls.Config` SHALL leave `CurvePreferences` and `CipherSuites` unset. Node TLS
options SHALL NOT set `ecdhCurve` or `ciphers`. The runtime defaults then apply.
With Go 1.24 or later and OpenSSL 3.5 or later, these defaults include the hybrid
post-quantum key-exchange group `X25519MLKEM768`.

**3. Keep TLS 1.2 as the lowest version and TLS 1.3 available**

TLS clients and servers SHALL NOT negotiate a version older than TLS 1.2. Code
SHALL NOT set a maximum TLS version.

**4. Verify certificates**

A TLS client SHALL verify the server certificate, unless a setting whose name
contains `insecure` turns verification off. Exception: gateway workloads connect
to their own database with `sslmode=require`
([`openshell-gateway-database.spec.md`](../../platform/openshell-gateway-database.spec.md),
OSG-DBS-04).

**5. Generate secrets with a secure random generator**

Keys, tokens, passwords, nonces, and session IDs SHALL come from a
cryptographically secure pseudorandom number generator (CSPRNG). Examples: Go
`crypto/rand`, Node `randomBytes` or `randomUUID`, browser
`crypto.getRandomValues`, and Python `secrets`. Code SHALL NOT use `math/rand` or
`Math.random` for these values.

**6. Encrypt with AES-256-GCM**

Symmetric encryption SHALL use AES-256 in Galois/Counter Mode (AES-256-GCM), with
a new random nonce for each message.

**7. Do not use broken algorithms**

Code SHALL NOT use MD5, SHA-1, DES, 3DES, or RC4.

Rules 6 and 7 apply to algorithms that HyperShell code selects. They do not apply
to TLS cipher suites that the runtime negotiates under rule 2.

**8. Name each algorithm in one place**

Code that signs data, verifies signatures, or derives keys SHOULD name each
algorithm in one place, so a change to a post-quantum algorithm is one local edit.
When a protocol or external service fixes the algorithm (for example, `RS256` in
[`hsctl-release.spec.md`](../../platform/hsctl-release.spec.md) CLI-REL-05, or
PKCE `S256`), code SHALL use that algorithm. A verifier SHALL accept only the
algorithms that it expects.

#### Scenario: SEC-STD-05.01 -- A pinned TLS setting fails the policy check

- GIVEN a production Go file that sets `CurvePreferences`, `CipherSuites`, or
  `MaxVersion` in a `tls.Config`, or a production TypeScript file that sets
  `ecdhCurve`, `ciphers`, or `maxVersion`
- WHEN `make check` runs
- THEN `scripts/check_crypto_guardrails.py` SHALL fail
- AND it SHALL print the file and line of each violation

#### Scenario: SEC-STD-05.02 -- hsctl does not send credentials to an untrusted server

- GIVEN `hsctl` run without `--insecure`
- WHEN the server presents a certificate that does not chain to a trusted root
- THEN the request SHALL fail
- AND `hsctl` SHALL NOT send the request or its credentials to that server

## Security Checklist

**Secrets:**
- [ ] No secrets in logs or error messages
- [ ] Secrets stored as K8s Secret references
- [ ] Secret values absent from routine API responses
- [ ] One-time credential responses use `no-store`, redact telemetry, and never persist plaintext
- [ ] Secret store access is single-directional: API server write-only, control plane read-only; no `ExternalSecret`/ESO resolution; no raw credential `Secret` rendered for provider material
- [ ] Agent credentials realized as OpenShell providers; rotation ownership split by strategy (OpenShell owns its native strategies and the control plane never mints/refreshes/rotates those; a bounded control-plane GitHub rotator owns the `app-installation-token` GitHub App credential); `SecretPending` gates provider creation
- [ ] Agent-secret, gateway-provider, and application-secret planes kept separate; agent-secret reads are cluster-local (no hub/global store); writer scoped to `secret/data/hypershell/secret-sources/*`

**Cryptography:**
- [ ] Only established crypto implementations; no custom primitives
- [ ] No pinned key-exchange groups, cipher suites, or maximum TLS version (`make check` enforces)
- [ ] TLS 1.2 or newer; certificate verification on unless an `insecure` setting turns it off
- [ ] Secrets from a CSPRNG; no `math/rand` or `Math.random`
- [ ] AES-256-GCM only; no MD5, SHA-1, DES, 3DES, or RC4
- [ ] Each signing, verification, and key-derivation algorithm is named in one place; verifiers accept only expected algorithms

**Input:**
- [ ] All user input validated
- [ ] Resource names validated (K8s DNS label format)
- [ ] Log injection prevented

**Containers:**
- [ ] SecurityContext set on all pods
- [ ] AllowPrivilegeEscalation: false
- [ ] Capabilities dropped (ALL)
