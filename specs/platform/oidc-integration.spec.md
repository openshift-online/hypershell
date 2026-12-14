# Platform OIDC Integration

**Date:** 2026-08-31
**Status:** Draft
**Related:** `openshell-gateway-oidc.spec.md` - per-gateway OIDC authentication; `../web-console/architecture.spec.md` - WEB-AUTH-01 through WEB-AUTH-03; `local-development.spec.md` - Kind cluster environment; `oidc-integration.transitional.spec.md` - expiry of the earlier encrypted session cookies

---

## Purpose

Define how OIDC authentication integrates across the HyperShell platform: API server JWT validation, web console BFF session management, and deployment-specific wiring. Gateway-level OIDC is fully specified in `openshell-gateway-oidc.spec.md`; this specification covers the remaining components.

Today, the API server has no production-ready JWT configuration spec, the web console BFF has no OIDC implementation (WEB-AUTH-01 through WEB-AUTH-03 are defined but unbuilt), and local development cannot exercise end-to-end authentication. This specification closes those gaps.

---

## Architecture

```text
Browser
  │  1. GET /auth/login → 302 to IdP authorize endpoint (PKCE)
  │  2. User authenticates at identity provider
  │  3. IdP redirects to /auth/callback with authorization code
  │  4. BFF exchanges code for tokens, stores them in the session store,
  │     sets a cookie holding only an opaque session ID
  │
  │  Subsequent requests carry the session ID cookie (HttpOnly, Secure, SameSite)
  ▼
Web Console BFF (Fastify, one or more replicas)
  │  Looks up the session ID in the shared session store → access token
  │  Sets Authorization: Bearer <access_token> on proxied requests
  │  Refreshes token transparently when access token expires
  │  (one exchange per session across all replicas)
  ├──────────────► Console session store (dedicated PostgreSQL database)
  ▼
HyperShell REST API
  │  Validates JWT: issuer, audience, JWKS signature, expiry
  │  gRPC watch methods bypass JWT (trusted in-cluster services)
  ▼
PostgreSQL / Control Plane / Gateway
```

The platform supports two authentication modes:

| Mode | API Server | BFF | Use Case |
|------|-----------|-----|----------|
| **No-auth** | JWT disabled | Stateless proxy, no session | Development without auth overhead |
| **OIDC** | JWT enabled, issuer/audience/JWKS validation | Auth code + PKCE, server-side session store, opaque session ID cookie | Production, staging, OIDC-enabled local dev |

Mode selection is deployment configuration. Application code consumes the same interfaces in both modes.

---

## API Server JWT Validation

The API server uses the upstream rh-trex-ai framework for JWT validation. When enabled, the framework validates Bearer tokens on incoming HTTP and gRPC requests against a JWKS endpoint and requires the configured issuer and API resource audience.

### Configuration

| Flag | Default | Description |
|------|---------|-------------|
| `--enable-jwt` | `true` (framework default) | Enable JWT validation |
| `--jwk-cert-url` | Red Hat SSO JWKS | JWKS endpoint URL(s) for JWT signature validation |
| `--grpc-jwk-cert-url` | (inherits `--jwk-cert-url`) | Override JWKS URL for gRPC validation |
| `--jwt-issuer` | empty | Exact expected `iss` claim; required by HyperShell OIDC deployments |
| `--jwt-audience` | empty | Required `aud` value; HyperShell uses `hypershell-api` as the management API resource audience |
| `--enable-authz` | `true` (framework default) | Enable authorization middleware |
| `--auth-bypass-paths` | `/healthcheck`, `/metrics`, `/openapi` | HTTP paths exempt from JWT validation |
| `--auth-bypass-methods` | Health, Reflection | gRPC methods exempt from JWT validation |

`hypershell-api` is the management API resource audience: `aud` names the
resource server a token is intended for, and `azp` names the OAuth client that
requested it. `hypershell-api` is a custom audience value, not an OAuth client;
nobody logs in as `hypershell-api`. Every first-party caller of the management
API (the web console through `hypershell-frontend`, hsctl through
`hypershell-cli`, the control plane through `hypershell-control-plane`, and CI
through `hypershell-e2e`) receives `hypershell-api` in `aud` from a dedicated
audience mapper on its own client and remains distinguishable through `azp`.

The API server accepts a token when `hypershell-api` is any element of its
`aud` array (`jwt.MapClaims.VerifyAudience`), so a caller MAY carry additional
audiences next to it. Because any correctly issued token carrying
`hypershell-api` is accepted, the audience mapper SHALL be attached only to
clients that are meant to call the management API. It SHALL NOT be attached to
`hypershell-provisioner` (the API server's own Keycloak admin client) or to
per-gateway clients. Per-gateway clients receive only their gateway audience,
so their tokens SHALL be rejected by management API endpoints.

A PlatformServiceAccount client is the one exception to the dedicated-mapper
rule: it receives `hypershell-api` only through the optional client scope
`hypershell-api-access`, so that each of its access tokens names exactly one
resource server (`platform-service-accounts.spec.md`, PLAT-PSA-07).

### Environment System

The API server selects behavior via `API_ENV`. The existing `development` environment hardcodes `EnableJWT = false` in its `OverrideConfig()`, which runs after CLI flag parsing and cannot be overridden by flags.

| Environment | `API_ENV` | JWT | Authz | Use Case |
|-------------|-----------|-----|-------|----------|
| Development | `development` | Disabled (hardcoded) | Disabled | Local dev without auth |
| Development OIDC | `development_oidc` | Enabled | Disabled (mock) | Local dev with OIDC |
| Integration Testing | `integration_testing` | Mock | Mock | Automated tests |
| Production | `production` | Enabled | Enabled | Production deployments |

#### `development_oidc` Environment

A new environment file `e_development_oidc.go` SHALL be added alongside the existing `e_development.go`. It SHALL behave identically to the `development` environment except:

- `OverrideConfig` SHALL NOT set `c.Auth.EnableJWT = false`  -- the CLI flag `--enable-jwt=true` SHALL take effect
- `Flags()` SHALL set `"enable-jwt": "true"` and `"jwk-cert-url"` pointing to the configured JWKS endpoint
- `Flags()` SHALL set `"enable-authz": "false"`  -- authorization remains disabled; JWT validates identity only
- `OverrideAuthorizer` SHALL return the RBAC Authorizer, like every environment (`security/rbac-enforcement.spec.md`, SEC-RBAC-24)

The environment SHALL be activated via `API_ENV=development_oidc`. The `environments.go` registration SHALL include the new environment in the environment map.

### gRPC Bypass

When JWT is enabled, only the framework's health and reflection services SHALL be exempt from JWT validation. The `--auth-bypass-methods` flag SHALL include exactly:

- `/grpc.health.v1.Health/`
- `/grpc.reflection.v1alpha.ServerReflection/`

The control plane's gRPC watch streams (`WatchGateways`, `WatchManagedClusters`, `WatchRoleBindings`, `WatchAgentRuntimes`) SHALL NOT be exempt: the control plane authenticates them with its OIDC `client_credentials` bearer token, and the API server binds `WatchGateways`, `WatchRoleBindings`, and `WatchAgentRuntimes` to the caller's registered cluster (`managed-cluster-registration.spec.md`, "Requirement: Watch Stream Caller Binding"; `hub-grpc-tls.spec.md`, "Requirement: Authenticated Watch Streams Before Exposure").

Health and OpenAPI HTTP paths SHALL also bypass JWT: `/healthcheck`, `/metrics`, `/api/hypershell/v1/openapi`, `/openapi`.

The framework compares `--auth-bypass-paths` entries by prefix. The CI token broker SHALL therefore NOT be listed there; its exact-match exemption is defined in `security/rbac-enforcement.spec.md` (SEC-RBAC-11).

---

## Web Console BFF OIDC

The BFF SHALL implement WEB-AUTH-01 through WEB-AUTH-03 from `specs/web-console/architecture.spec.md`. The implementation uses `openid-client` v6.x (already in the selected stack). OAuth tokens and session identity live in a server-side session store shared by every BFF replica of an instance; the browser carries only an opaque session ID. The size of the browser cookie therefore does not depend on the size of the tokens, so a user whose tokens carry a large group membership claim (for example `memberOf`) signs in and works like any other user.

### Configuration

| Env Var | Required | Default | Description |
|---------|----------|---------|-------------|
| `OIDC_ISSUER` | Yes (to enable OIDC) | (unset  -- no-auth mode) | OIDC issuer URL for discovery |
| `OIDC_CLIENT_ID` | Yes | - | OAuth 2.0 client identifier |
| `OIDC_REDIRECT_URI` | No | `{request origin}/auth/callback` | OAuth 2.0 redirect URI |
| `OIDC_POST_LOGOUT_REDIRECT_URI` | No | `{request origin}/` | Post-logout redirect URI |
| `SESSION_SECRET` | Yes | - | 32-byte hex-encoded key. Encrypts the login-flow cookie and the token data in session store records |
| `SESSION_TTL_SECONDS` | No | `28800` (8 hours) | Absolute session lifetime, counted from login |
| `SESSION_DATABASE_DIR` | No | `/etc/hypershell/session-database` | Directory where the session database Secret is mounted (see Session Store) |

When `OIDC_ISSUER` is unset, the BFF SHALL operate in no-auth mode (WEB-AUTH-04)  -- identical to today's behavior. When `OIDC_ISSUER` is set, `SESSION_SECRET` and `OIDC_CLIENT_ID` SHALL be required, and `SESSION_DATABASE_DIR` SHALL contain a valid session database connection; a missing or invalid value SHALL fail BFF startup with a clear error message that names the setting or file. In no-auth mode the BFF SHALL NOT read `SESSION_DATABASE_DIR` or connect to a session store.

### OIDC Endpoints

The BFF SHALL implement the OAuth 2.0 authorization code flow with PKCE:

1. **`GET /auth/login`**  -- Generate PKCE code verifier + challenge, state, and nonce. Store them, with the validated `return_to` path, in the short-lived encrypted login-flow cookie (see Session Cookies). Redirect to the IdP authorization endpoint with `response_type=code`, `code_challenge`, `state`, `nonce`, `scope=openid email profile`, and `client_id`.

2. **`GET /auth/callback`**  -- Validate `state` against the stored value. Exchange the authorization code for tokens using the PKCE code verifier. Validate the ID token (`issuer`, `audience`, `nonce`, `exp`). Create a new session store record that holds the access, ID, and refresh tokens, the access-token expiry, and the session identity (see Session Store). Set the session cookie to the new record's session ID. Clear the login-flow cookie. Redirect to `/` (or a stored return-to path).

3. **`GET /auth/logout`**  -- Delete the session store record and clear the session cookie. Redirect to the IdP `end_session_endpoint` with `id_token_hint` and `post_logout_redirect_uri` to perform RP-initiated logout. The IdP session SHALL be terminated.

4. **`GET /auth/session`**  -- Return a minimal JSON session resource for the browser:
   ```json
   {
     "authenticated": true,
     "user": {
       "sub": "idp-user-id",
       "preferred_username": "admin",
       "email": "admin@example.com",
       "name": "Admin User"
     },
     "roles": ["hypershell-admins", "hypershell-users"],
     "expires_at": 1723401600
   }
   ```
   When unauthenticated, return `{ "authenticated": false }`. This endpoint SHALL NOT expose tokens.

### Session Cookies

The browser carries one session cookie. Its value is an opaque session ID and contains no token, claim, or identity data. Its size is fixed and does not depend on the size of the tokens or on the number of groups a user has.

- **Name:** `hypershell_session`. (The `__Host-` prefix requires the `Set-Cookie` response to use HTTPS; the BFF receives HTTP behind the TLS-terminating gateway, so the prefix cannot be used.)
- **Value:** 32 bytes (256 bits) from a cryptographically secure random generator, encoded as unpadded base64url (43 characters). The value has no meaning outside the session store.
- **Flags:** `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, host-only (no `Domain` attribute).
- **Lifetime:** `Max-Age` equals the time left in the session's absolute lifetime when the cookie is set. The server enforces expiry independently of the cookie (see Session Store).
- **Rotation:** every successful login creates a new session ID. A session ID that the browser presented before login is never promoted to an authenticated session.
- **Clearing:** logout, terminal authentication failure, and a request with an unknown or expired session ID clear the cookie with `Max-Age=0` and the same `Path`.

The login flow uses a second, short-lived cookie:

- **Name:** `hypershell_login`.
- **Contents:** the PKCE code verifier, `state`, `nonce`, and the validated `return_to` path, encrypted and authenticated with `SESSION_SECRET`.
- **Flags:** `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/`, host-only, `Max-Age=300`.
- **Size:** bounded. `/auth/login` ignores a `return_to` value longer than 1024 characters and uses the default post-login path instead.
- **Clearing:** `/auth/callback` clears it on success and on failure.

The BFF SHALL NOT set any other authentication cookie. Earlier releases stored the tokens in encrypted `session` and `session_tok` cookies; how the BFF expires those cookies is defined in [`oidc-integration.transitional.spec.md`](./oidc-integration.transitional.spec.md).

### Session Store

The BFF SHALL keep each authenticated session in a server-side session store that every BFF replica of the same HyperShell instance shares. A session store record holds:

- the current access token, ID token, and refresh token;
- the access-token expiry timestamp;
- the session identity used by the BFF: `sub`, `preferred_username`, `email`, `name`, and the realm roles derived from the token claims (`extractRealmRoles`);
- the session creation time and absolute expiry time (creation time plus `SESSION_TTL_SECONDS`).

The store is a PostgreSQL database that is dedicated to the console sessions of one instance. The BFF connects to it with the connection files of the Secret mounted at `SESSION_DATABASE_DIR`. The deployment creates the Secret, the database, and its login role; the BFF does not create, resize, or delete the database server, the database, or the role. The BFF owns the schema inside the database: at startup it creates or upgrades the schema with idempotent, versioned migrations, so several replicas that start at the same time converge on one schema.

| File | Required | Content |
|------|----------|---------|
| `host` | yes | Database server host name |
| `port` | yes | Database server port |
| `dbname` | yes | Name of the dedicated console session database |
| `user` | yes | Login role of the console session database |
| `password` | yes | Password of that role |
| `sslrootcert` | yes | PEM CA bundle used to verify the server certificate |
| `sslmode` | no | When present, MUST be `verify-full`. Any other value is a startup error |

The BFF SHALL connect with TLS, verify the server certificate against `sslrootcert`, and verify that the certificate matches `host` (`verify-full`).

**Lookup.** Every request to an authenticated BFF route (the `/api/*` proxy, `/auth/session`, `/auth/logout`, and the BFF metrics and telemetry routes that read the session) SHALL look up the session ID in the store before it uses identity or tokens. A request whose session ID is unknown, whose record has passed its absolute expiry, or whose record cannot be decrypted SHALL be treated as having no session.

**Expiry.** A session ends at its absolute expiry. Token refresh and user activity SHALL NOT extend it. The BFF SHALL delete expired records: each record SHALL be removed no later than 15 minutes after its absolute expiry. Removal SHALL be safe when several replicas remove expired records at the same time.

**Protection.** The store holds bearer credentials, so:

- the BFF SHALL store a session ID only as its SHA-256 digest. The plaintext session ID exists only in the browser cookie and in request memory;
- the BFF SHALL encrypt the tokens and session identity of each record with authenticated encryption under a key derived from `SESSION_SECRET`, and SHALL bind each ciphertext to its record so that a ciphertext moved to another record fails to decrypt. A changed `SESSION_SECRET` therefore ends all existing sessions through the normal re-authentication flow;
- the database login role SHALL be used only by the web console BFF. Only the web console Deployment mounts the session database Secret. The API server, the control plane, and gateway workloads SHALL NOT receive credentials for the session database, and the session database role SHALL NOT have privileges on any other database;
- session IDs, their digests, cookies, tokens, the database password, and decrypted record contents SHALL NOT appear in logs, metrics, traces, or error responses.

**Store failure.** A store operation that fails, or that does not complete within 2 seconds, is a store failure. A store failure is not an authentication failure: the BFF SHALL NOT clear the session cookie, delete the session, or redirect to the identity provider because of it. Instead:

- an `/api/*` request or a BFF route that needs the session SHALL return 503 with the JSON body `{ "error": "session_store_unavailable" }`, `Retry-After: 5`, and `Cache-Control: no-store`;
- `GET /auth/session` SHALL return the same 503 response. The browser SHALL show a retryable "service unavailable" state and SHALL NOT navigate to `/auth/login`;
- `/auth/callback` SHALL return a 503 page that offers a link to retry sign-in, and SHALL NOT redirect to `/auth/login` or to the identity provider;
- `/auth/logout` SHALL still clear the session cookie and redirect to the IdP `end_session_endpoint`. The IdP logout ends the IdP session and its refresh tokens; the stale record is removed at its expiry;
- `/health/ready` SHALL report `{ "status": "not-ready", "reason": "session-store-unavailable" }` with 503 while the BFF cannot reach the store or has not completed its schema migrations. `/health/live` SHALL NOT depend on the store.

At startup the BFF SHALL retry the store connection with exponential backoff and stay not-ready until it succeeds; an unreachable store SHALL NOT crash the process.

### Token Refresh

The BFF SHALL keep the proxied access token valid without user interaction for as long as the refresh token remains valid.

- **Proactive refresh.** Before proxying an `/api/*` request, if the access token is missing or within a fixed skew window (30 seconds) of its expiry, the BFF SHALL exchange the stored refresh token for a new token set before forwarding.
- **Reactive refresh.** If the upstream API rejects a proxied request with 401 despite a token the BFF believed valid (clock skew, server-side revocation, key rotation), the BFF SHALL attempt exactly one refresh-and-retry before treating the request as a re-authentication event.
- **Rotation.** The BFF SHALL write the new access token, its expiry, the rotated refresh token, and any new ID token to the session store record in one atomic update, and SHALL NOT reuse a refresh token after a successful exchange.
- **Single-flight.** Concurrent requests carrying the same session SHALL share one in-flight refresh within a BFF replica.
- **Cross-replica coordination.** Requests for the same session that arrive at different replicas SHALL also share one token exchange. Before it exchanges a refresh token, a replica SHALL take an exclusive lock on the session record in the store and read the record again. When another replica has already refreshed the tokens, the replica SHALL use the stored tokens and SHALL NOT perform an exchange. A request that waits for another replica's refresh SHALL wait no longer than 10 seconds; after that it is handled as a store failure. The lock SHALL be released when the refresh finishes or fails, and when the replica that holds it stops.
- **Reactive refresh.** When the upstream API rejects an access token with 401, the BFF SHALL compare it with the access token currently in the store. When they differ, another request has already refreshed the session, and the BFF SHALL retry with the stored token without a new exchange.
- **Failure.** When refresh fails (expired or revoked refresh token, IdP unavailable), the BFF SHALL delete the session store record, clear the session cookie, and signal re-authentication per the Re-authentication requirement below. It SHALL NOT surface a raw provider error to the browser. When the exchange succeeds but the store update fails, the request SHALL be handled as a store failure.

### Logout

The BFF reads the ID token from the session store record, deletes the record, clears the session cookie, and redirects to the IdP `end_session_endpoint`. The BFF SHALL include the ID token as the `id_token_hint` parameter so the IdP terminates the session without a confirmation prompt, along with `post_logout_redirect_uri`. A later request that presents the deleted session ID SHALL be treated as having no session, on every replica.

### Re-authentication (no dead ends)

An invalid, expired, or unrefreshable session SHALL NOT surface as a generic application error. The user SHALL always be routed to the identity provider to re-authenticate.

- **Browser navigations.** A GET for an application route without a usable session SHALL 302 to `/auth/login`, which 302s to the IdP. `/auth/login` SHALL accept an optional `return_to` value, validate that it is a same-origin absolute path (no scheme, host, or protocol-relative `//` form), store it in the login session, and redirect to it after a successful callback.
- **API (fetch) requests.** Because a cross-origin 302 cannot drive a `fetch`, the BFF SHALL return the 401 re-authentication signal described in API Proxy Changes. The browser API transport SHALL detect this signal and perform a full-page navigation to `login_url`, preserving the current route as `return_to`. No generic error, retry banner, or permission-denied message SHALL be shown for an authentication failure.
- **Distinct from authorization.** A 403 from the API (genuine RBAC denial) SHALL remain a "denied" state and SHALL NOT trigger re-authentication. Only authentication failures (missing, expired, or revoked session) route to the IdP.
- **Distinct from store failure.** A session store failure (see Session Store) SHALL NOT trigger re-authentication, so an unavailable store never causes a loop between the console and the identity provider.
- **Observability.** The transport SHALL NOT write raw console output or ad-hoc telemetry for an authentication failure; it MAY publish a typed session-expiry fact through the domain probe fan-out before redirecting.

### CSRF Protection

The BFF SHALL validate the `Origin` header on all state-changing requests (POST, PATCH, PUT, DELETE). Requests without a valid same-origin `Origin` header SHALL be rejected with 403. CORS SHALL default to same-origin only.

### API Proxy Changes

When OIDC is enabled, the `/api/*` proxy SHALL:
- Look up the session ID from the session cookie in the session store and read the access token from the record
- Ensure the token is valid before forwarding, refreshing proactively per the Token Refresh requirement
- Set `Authorization: Bearer <access_token>` on upstream requests
- Remove any client-supplied `Authorization` header (the browser SHALL NOT send tokens)
- When no valid session exists and refresh is not possible, respond with 401 carrying a machine-readable re-authentication signal (a JSON body `{ "error": "reauth_required", "login_url": "/auth/login?return_to=<path>" }` and a `WWW-Authenticate: Bearer error="invalid_token"` header) rather than a generic error

When OIDC is not enabled (no-auth mode), the proxy SHALL behave as today  -- no auth header, no session check.

---

## Identity Provider Configuration

The platform uses Keycloak as the identity provider. In production, a downstream Keycloak brokers authentication to Red Hat SSO. In local development, a standalone Keycloak instance mirrors the same topology.

### `hypershell-frontend` Client

The `hypershell-frontend` client SHALL be used by the web console BFF for the authorization code flow. It is a public client secured by PKCE  -- no client secret.

| Setting | Value | Rationale |
|---------|-------|-----------|
| `publicClient` | `true` | BFF uses PKCE, not a client secret |
| `standardFlowEnabled` | `true` | Authorization code flow |
| `directAccessGrantsEnabled` | `true` | Retained for CLI password-grant testing |
| `redirectUris` | Deployment-specific console origins | Restrict redirect targets; wildcard is an open redirect vulnerability |
| `webOrigins` | Deployment-specific console origins | Restrict CORS |
| `defaultClientScopes` | `openid`, `email`, `profile`; the in-repo realm (Kind, local OpenShift, PR environments) adds `broker-roles` | Standard OIDC scopes; `broker-roles` lets a GitHub-brokered session present the broker `read-token` role |

Protocol mappers (retained as-is):
- **Audience mapper**  -- includes the custom audience `hypershell-api` in the `aud` claim of the access token (`included.custom.audience`)
- **Sub mapper**  -- includes `sub` in the access token
- **Realm roles mapper**  -- maps realm roles to the `groups` claim in all token types

The BFF validates that the ID token `aud` matches `OIDC_CLIENT_ID` (i.e., `hypershell-frontend`). The access token it forwards to the API server carries `azp=hypershell-frontend` and `aud` including `hypershell-api`.

Tokens issued to `hypershell-frontend` MAY carry the user's complete group membership, for example a `memberOf` claim with every Red Hat group of the user. The BFF SHALL forward the access token to the API server unchanged, with the complete claim, and SHALL NOT trim claims to fit a size limit.

The `hypershell-frontend` client SHALL NOT use Keycloak's built-in `roles` client scope. That scope's client-roles and audience-resolve mappers copy every client role the user holds, and every such client's ID, into the access token. Each gateway adds its own client roles to its creator and to users granted access, so the token grows with every gateway and carries data that the console and the API server do not use. Where the GitHub broker needs `resource_access.broker.roles`, the realm SHALL provide it through a dedicated `broker-roles` client scope whose client-role mapper is restricted to the `broker` client (`usermodel.clientRoleMapping.clientId = broker`) and which has no audience-resolve mapper.

#### Example: Console access token does not grow with gateway count
- GIVEN a user who holds `openshell-user` and `openshell-admin` client roles on several gateway clients
- WHEN the user signs in to the console through `hypershell-frontend`
- THEN the access token's `aud` SHALL NOT include any gateway client ID
- AND the access token SHALL NOT include `resource_access` entries for gateway clients
- AND a GitHub-brokered user who holds broker `read-token` SHALL still have `resource_access.broker.roles` containing `read-token`

### `hypershell-cli` Client

The `hypershell-cli` client is used by the `hsctl` CLI for interactive user authentication. It is a public client (no client secret). It supports both browser-based Authorization Code + PKCE and Device Authorization Grant (for headless/SSH environments).

| Setting | Value | Rationale |
|---------|-------|-----------|
| `publicClient` | `true` | No client secret; PKCE secures the browser flow |
| `standardFlowEnabled` | `true` | Authorization Code + PKCE for browser login |
| `directAccessGrantsEnabled` | `false` | CLI does not use password grant |
| `oauth2.device.authorization.grant.enabled` | `true` | Device flow for headless environments |
| `pkce.code.challenge.method` | `S256` | Reject non-PKCE authorization code exchanges |
| `redirectUris` | `http://127.0.0.1:*` | Ephemeral localhost callback port for PKCE |
| `webOrigins` | `[]` | Loopback-only redirect; no browser-origin CORS calls to Keycloak |
| `defaultClientScopes` | `openid`, `email`, `profile` | Standard OIDC scopes |

Protocol mappers (same as `hypershell-frontend`):
- **Audience mapper** -- includes `hypershell-api` in the `aud` claim so the API server's JWT validator accepts CLI-issued tokens
- **Sub mapper** -- includes `sub` in the access token
- **Realm roles mapper** -- maps realm roles to the `groups` claim

The CLI stores the access token, refresh token, issuer URL, and client ID in `~/.config/hypershell/config.json` (or `~/.hypershell.json` if the legacy path exists). On each command the CLI refreshes the access token eagerly if it is expired and a refresh token is available.

Every HTTP client the CLI constructs (API server requests and OIDC issuer requests: token refresh, revocation, PKCE code exchange, device flow) SHALL honor the standard proxy environment variables (`HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`), including when `--insecure` disables TLS verification, so the CLI works from networks whose only egress is an HTTP proxy (e.g. an OpenShell sandbox).

### `hypershell-provisioner` Client

The `hypershell-provisioner` client is a confidential service account used for automated Keycloak administration (e.g., per-gateway client provisioning). It is not used by the BFF or browser. See `openshell-gateway-credentials.spec.md` for its role in gateway OIDC provisioning.

---

## Deployment Configuration

### Production / Staging

| Component | Configuration |
|-----------|--------------|
| API server | `API_ENV=production`, `--enable-jwt=true`, `--jwk-cert-url=<production JWKS>`, `--jwt-issuer=<production issuer>`, `--jwt-audience=hypershell-api`, `--enable-authz=true` |
| BFF | `OIDC_ISSUER=<production issuer>`, `OIDC_CLIENT_ID=hypershell-frontend`, `SESSION_SECRET=<managed secret>`; the `hypershell-web-console-session-db` Secret mounted read-only at `/etc/hypershell/session-database` |
| Console session database | A database and login role dedicated to the instance's console sessions, on an externally provisioned PostgreSQL server that serves TLS. The role owns only that database. The deployment creates the database, the role, and the `hypershell-web-console-session-db` Secret (`host`, `port`, `dbname`, `user`, `password`, `sslrootcert`, optional `sslmode: verify-full`) in the instance namespace. |
| Gateway | OIDC configured per `openshell-gateway-oidc.spec.md` |
| Keycloak | Downstream Keycloak brokering to Red Hat SSO |
| `redirectUris` | Production console origin(s) |

**Rollout prerequisite:** issuer and audience validation fail closed. Before, or
together with, the release that sets `--jwt-issuer` and `--jwt-audience`, the
production SSO MUST issue tokens whose `iss` equals the configured issuer and
whose `aud` includes `hypershell-api` for every first-party caller of the
management API (the `hypershell-frontend`, `hypershell-cli`, and
`hypershell-control-plane` clients), typically through an audience mapper
emitting the custom audience `hypershell-api` on each of those clients. The
callers stay identified by `azp`; `hypershell-api` does not need to exist as an
OAuth client. Otherwise all authenticated HTTP and
gRPC calls from those clients are rejected with 401 immediately after the upgrade,
including control-plane writes that `RBAC_SERVICE_ACCOUNTS` exempts from RBAC.

### Local Kind Development

OIDC is always enabled in the Kind cluster. `make kind-up` configures all components for OIDC authentication automatically.

#### Behavior

`make kind-up` SHALL:

1. Deploy the API server with `--enable-jwt=true`, `--jwk-cert-url`, `--jwt-issuer=https://keycloak.hypershell.localhost/realms/hypershell`, `--jwt-audience=hypershell-api`, `--auth-bypass-paths`, and `--auth-bypass-methods` flags via Kustomize JSON patch (direct flag override avoids dependency on `API_ENV=development_oidc` which may not exist in baseline images)
2. Deploy the web console BFF with:
   - `OIDC_ISSUER=https://keycloak.hypershell.localhost/realms/hypershell`
   - `OIDC_CLIENT_ID=hypershell-frontend`
   - `SESSION_SECRET` generated via `openssl rand -hex 32` during `kind-up` and stored in a Kubernetes Secret
   - the `hypershell-web-console-session-db` Secret mounted at `/etc/hypershell/session-database`, pointing at a console session database and role that `kind-up` creates on the stand-in PostgreSQL server (`local-development.spec.md`)
3. Create the gateway resource with OIDC configuration per `local-development.spec.md`
4. Print OIDC connection information in the banner:
   ```
   Keycloak:     https://keycloak.hypershell.localhost (admin/admin)
   Login:        https://console.hypershell.localhost/auth/login
   Test users:   admin/admin (admins + users), developer/developer (users only)
   ```

#### Keycloak Client Configuration (Kind)

The `hypershell-frontend` client in the Kind Keycloak realm SHALL use restricted redirect URIs:

| Setting | Value |
|---------|-------|
| `redirectUris` | `["https://console.hypershell.localhost/*", "https://console.hypershell.localhost:*/*"]` |
| `webOrigins` | `["https://console.hypershell.localhost", "https://console.hypershell.localhost:*"]` |

The ephemeral port variant (`console.hypershell.localhost:*`) covers Kind setups without sudo port forwarding.

#### CLI Output

- The `kind-up` banner SHALL include the OIDC section shown above
- `make kind-status` SHALL report OIDC as active and show the Keycloak URL and test credentials

---

## Requirements

### Requirement: SEC-OIDC-01 -- API Server JWT Validation

The API server SHALL support JWT validation against a configurable JWKS endpoint. The `development_oidc` environment SHALL enable JWT while retaining development-mode conveniences.

#### Scenario: SEC-OIDC-01.01 -- JWT Validation Enabled
- GIVEN the API server is started with `API_ENV=development_oidc`
- WHEN a request arrives without a valid Bearer token
- THEN the API server SHALL reject the request with 401 Unauthorized
- AND the response SHALL include a `WWW-Authenticate` header

#### Scenario: SEC-OIDC-01.02 -- Valid Token Accepted
- GIVEN the API server is started with JWT enabled
- AND a valid JWT is obtained from the configured IdP
- WHEN a request is made with `Authorization: Bearer <token>`
- THEN the API server SHALL validate the JWT signature against the JWKS endpoint
- AND the token `iss` SHALL exactly match the configured issuer
- AND the token `aud` SHALL contain `hypershell-api`
- AND the request SHALL be processed normally

#### Scenario: SEC-OIDC-01.03 -- Token Issued for Another Resource Is Rejected
- GIVEN the API server is started with issuer and audience validation enabled
- AND a correctly signed token has a missing or different `iss`
- OR its `aud` does not contain `hypershell-api`
- WHEN the token is presented to an HTTP or gRPC management endpoint
- THEN the API server SHALL reject the request as unauthenticated

#### Scenario: SEC-OIDC-01.04 -- gRPC Watch Streams Bypass JWT
- GIVEN the API server is started with JWT enabled
- WHEN the control plane connects via gRPC watch streams
- THEN the gRPC methods SHALL be exempted from JWT validation
- AND the control plane SHALL function without an IdP token

#### Scenario: SEC-OIDC-01.05 -- Development Environment Unchanged
- GIVEN the API server is started with `API_ENV=development` (default)
- THEN JWT validation SHALL remain disabled
- AND all existing no-auth behavior SHALL be preserved

#### Scenario: SEC-OIDC-01.06 -- Health and OpenAPI Bypass JWT
- GIVEN the API server is started with JWT enabled
- WHEN a request is made to `/healthcheck` or `/api/hypershell/v1/openapi`
- THEN the request SHALL be processed without JWT validation

### Requirement: SEC-OIDC-02 -- Control Plane Service Token Reuse

The control plane SHALL cache the access token that it gets with its Client Credentials grant. It SHALL interpret the token response's `expires_in` value as seconds. It SHALL reuse the token until 80 percent of its lifetime has passed. Concurrent calls SHALL use the same cached token.

#### Scenario: SEC-OIDC-02.01 -- Repeated gRPC calls reuse one token

- GIVEN Keycloak returns a control-plane access token with `expires_in=300`
- WHEN the control plane makes two gRPC calls before 240 seconds have passed
- THEN it SHALL make one Client Credentials grant
- AND both gRPC calls SHALL use the same access token

#### Scenario: SEC-OIDC-02.02 -- The refresh threshold has passed

- GIVEN the cached control-plane access token has passed 80 percent of its lifetime
- WHEN the control plane makes another authenticated gRPC call
- THEN it SHALL get a new access token before it makes the call

### Requirement: SEC-OIDC-03 -- BFF OIDC Authorization Code Flow

The web console BFF SHALL implement OAuth 2.0 authorization code flow with PKCE when configured with an OIDC issuer. This fulfills WEB-AUTH-01.

#### Scenario: SEC-OIDC-03.01 -- Unauthenticated Browser Access
- GIVEN the BFF is configured with `OIDC_ISSUER`
- WHEN an unauthenticated browser requests any application route
- THEN the BFF SHALL redirect to `/auth/login`
- AND `/auth/login` SHALL redirect to the IdP authorization endpoint with PKCE parameters

#### Scenario: SEC-OIDC-03.02 -- Successful Authentication
- GIVEN the user has authenticated at the IdP
- WHEN the IdP redirects to `/auth/callback` with an authorization code
- THEN the BFF SHALL exchange the code for tokens
- AND validate the ID token
- AND store the tokens and session identity in a new session store record
- AND set the session cookie to the record's opaque session ID
- AND redirect to the application

#### Scenario: SEC-OIDC-03.03 -- Authenticated API Proxy
- GIVEN the browser has a valid session cookie
- WHEN the browser requests `/api/hypershell/v1/gateways`
- THEN the BFF SHALL look up the session ID in the session store
- AND set `Authorization: Bearer <access_token>` on the upstream request
- AND proxy the response back to the browser

#### Scenario: SEC-OIDC-03.04 -- Silent Token Refresh
- GIVEN the access token has expired or is within the skew window
- AND the refresh token is still valid
- WHEN the browser makes an API request
- THEN the BFF SHALL exchange the refresh token for a new token set before forwarding
- AND persist the rotated refresh token
- AND the request SHALL succeed without any browser-visible interruption

#### Scenario: SEC-OIDC-03.05 -- Full RP-Initiated Logout
- GIVEN the browser has an active session
- WHEN the user navigates to `/auth/logout`
- THEN the BFF SHALL delete the session store record and clear the session cookie
- AND redirect to the IdP `end_session_endpoint` with `id_token_hint`
- AND the IdP session SHALL be terminated

#### Scenario: SEC-OIDC-03.06 -- No-Auth Mode Preserved
- GIVEN the BFF is started without `OIDC_ISSUER`
- THEN the BFF SHALL operate in no-auth mode
- AND no session, cookie, or authentication logic SHALL be active
- AND the `/api/*` proxy SHALL forward requests without auth headers

### Requirement: SEC-OIDC-04 -- BFF Session Security

The BFF session SHALL meet the security requirements in WEB-AUTH-02.

#### Scenario: SEC-OIDC-04.01 -- Cookie Attributes
- GIVEN the BFF is configured with OIDC
- WHEN the `hypershell_session` cookie is set
- THEN the cookie SHALL be `HttpOnly`, `Secure`, `SameSite=Lax`, and host-only
- AND the cookie SHALL use the narrowest practical path (`/`)
- AND JavaScript SHALL NOT be able to read the session identifier

#### Scenario: SEC-OIDC-04.02 -- Session Rotation on Login
- GIVEN a browser has an existing session cookie
- WHEN the user completes a new login flow
- THEN the BFF SHALL set a new session ID that differs from the previous one
- AND the session store record of the previous session ID SHALL be deleted
- AND a request that presents the previous session ID SHALL be treated as having no session on every replica

#### Scenario: SEC-OIDC-04.03 -- CSRF Protection
- GIVEN the BFF is configured with OIDC
- WHEN a POST/PATCH/PUT/DELETE request arrives without a valid same-origin `Origin` header
- THEN the request SHALL be rejected with 403
- AND the response SHALL NOT include any protected data

### Requirement: SEC-OIDC-05 -- BFF Browser Session Contract

The BFF SHALL expose a session resource per WEB-AUTH-03.

#### Scenario: SEC-OIDC-05.01 -- Authenticated Session Resource
- GIVEN the browser has a valid session
- WHEN the browser requests `GET /auth/session`
- THEN the response SHALL contain display identity, roles, and expiry
- AND the response SHALL NOT contain access tokens, refresh tokens, or provider secrets

#### Scenario: SEC-OIDC-05.02 -- Unauthenticated Session Resource
- GIVEN the browser has no session
- WHEN the browser requests `GET /auth/session`
- THEN the response SHALL contain `{ "authenticated": false }`

### Requirement: SEC-OIDC-06 -- Browser Identity and Sign-Out

The console SHALL display the authenticated user's identity in the masthead and provide a sign-out control that performs full RP-initiated logout. Identity SHALL come from the `/auth/session` resource; the browser SHALL NOT read tokens.

#### Scenario: SEC-OIDC-06.01 -- Authenticated Identity in the Masthead
- GIVEN an authenticated session
- WHEN the console shell renders
- THEN the masthead SHALL show an identity menu labeled with the user's display name from `/auth/session`
- AND no token SHALL be exposed to the browser

#### Scenario: SEC-OIDC-06.02 -- Sign Out Performs Full Logout
- GIVEN the user opens the identity menu
- WHEN the user selects sign out
- THEN the browser SHALL navigate to `/auth/logout`
- AND the BFF SHALL delete the session store record, clear the session cookie, and redirect to the IdP `end_session_endpoint` with `id_token_hint`
- AND the IdP session SHALL be terminated

#### Scenario: SEC-OIDC-06.03 -- No Identity Menu When Unauthenticated
- GIVEN no session, or the BFF running in no-auth mode
- WHEN the console shell renders
- THEN no identity menu SHALL be shown

### Requirement: SEC-OIDC-07 -- Silent Token Refresh and Rotation

The BFF SHALL maintain a valid access token without user interaction while the refresh token is valid, rotating refresh tokens and coalescing concurrent refreshes.

#### Scenario: SEC-OIDC-07.01 -- Proactive Refresh Before Expiry
- GIVEN a session whose access token is within 30 seconds of expiry
- WHEN the browser makes an `/api/*` request
- THEN the BFF SHALL refresh the token before forwarding
- AND set the new access token on the upstream request

#### Scenario: SEC-OIDC-07.02 -- Reactive Refresh on Upstream 401
- GIVEN the upstream API rejects a proxied request with 401
- AND the refresh token is valid
- WHEN the BFF receives the 401
- THEN the BFF SHALL refresh once and retry the request
- AND return the retried response on success

#### Scenario: SEC-OIDC-07.03 -- Refresh Token Rotation Persisted
- GIVEN a successful refresh that returns a new refresh token
- WHEN the BFF stores the token set
- THEN the new access token, its expiry, and the rotated refresh token SHALL replace the previous values in the session store record in one atomic update
- AND the previous refresh token SHALL NOT be reused

#### Scenario: SEC-OIDC-07.04 -- Concurrent Requests Coalesce
- GIVEN several `/api/*` requests carrying the same expired session arrive together at one BFF instance
- WHEN the BFF refreshes
- THEN a single refresh exchange SHALL occur
- AND all coalesced requests SHALL proceed with the refreshed token

### Requirement: SEC-OIDC-08 -- Re-authentication Without Dead Ends

An invalid, expired, or unrefreshable session SHALL route the user to the identity provider to re-authenticate and SHALL NOT surface as a generic application error. This refines WEB-AUTH-03.

#### Scenario: SEC-OIDC-08.01 -- Expired Session on Navigation
- GIVEN a browser whose session cannot be refreshed
- WHEN the browser requests an application route
- THEN the BFF SHALL redirect to `/auth/login`
- AND `/auth/login` SHALL redirect to the IdP with the current route preserved as `return_to`

#### Scenario: SEC-OIDC-08.02 -- Expired Session on API Request
- GIVEN a browser whose session cannot be refreshed
- WHEN the browser makes an `/api/*` request
- THEN the BFF SHALL respond 401 with a re-authentication signal (`reauth_required` and a `login_url`)
- AND the browser SHALL perform a full-page navigation to the login URL
- AND no generic error or permission-denied message SHALL be shown

#### Scenario: SEC-OIDC-08.03 -- Return To Original Route
- GIVEN a user was on `/gateways/{id}` when the session expired
- WHEN re-authentication completes
- THEN the browser SHALL land back on `/gateways/{id}`

#### Scenario: SEC-OIDC-08.04 -- Open-Redirect Rejected
- GIVEN a `return_to` value that is not a same-origin absolute path (an absolute URL, a scheme, or a protocol-relative `//host`)
- WHEN `/auth/login` processes it
- THEN the BFF SHALL ignore it and use the default post-login path

#### Scenario: SEC-OIDC-08.05 -- Authorization Denial Is Not Re-authentication
- GIVEN an authenticated user without access to a resource
- WHEN the API returns 403
- THEN the console SHALL show a denied state
- AND SHALL NOT redirect to the identity provider

### Requirement: SEC-OIDC-09 -- Bounded Session Cookie Independent of Token Size

The browser SHALL carry only an opaque, fixed-size session ID. Tokens and session identity SHALL stay on the server, so the session cookie stays within browser limits however large the tokens are.

#### Scenario: SEC-OIDC-09.02 -- Tokens Never Reach the Browser
- GIVEN a valid session
- WHEN the browser reads `GET /auth/session` or inspects cookies via JavaScript
- THEN no access token, refresh token, or ID token SHALL be observable

#### Scenario: SEC-OIDC-09.03 -- One Opaque Session Cookie
- GIVEN a completed login
- WHEN the BFF sets the session
- THEN the response SHALL set exactly one session cookie, `hypershell_session`
- AND its value SHALL be a 43-character base64url session ID
- AND the cookie SHALL contain no token, claim, or identity data
- AND the BFF SHALL NOT store data in a `session` or `session_tok` cookie

#### Scenario: SEC-OIDC-09.04 -- Login-Flow Cookie Stays Bounded
- GIVEN `/auth/login` receives a `return_to` value longer than 1024 characters
- WHEN the BFF sets the `hypershell_login` cookie
- THEN the cookie SHALL NOT contain that value
- AND the user SHALL land on the default post-login path after the callback

### Requirement: SEC-OIDC-10 -- Kind OIDC Always-On

OIDC in the local Kind cluster SHALL always be enabled. `make kind-up` configures all components for OIDC authentication automatically.

#### Scenario: SEC-OIDC-10.01 -- OIDC Configured on kind-up
- WHEN a developer runs `make kind-up`
- THEN the API server SHALL use `API_ENV=development_oidc`
- AND the BFF SHALL be configured with OIDC env vars
- AND the gateway SHALL be created with OIDC configuration
- AND the banner SHALL display OIDC connection information

#### Scenario: SEC-OIDC-10.02 -- OIDC Status Reporting
- WHEN a developer runs `make kind-status`
- THEN the output SHALL show OIDC as active
- AND display the IdP URL and test user credentials

### Requirement: SEC-OIDC-11 -- Identity Provider Client Security

The `hypershell-frontend` client SHALL be configured with deployment-appropriate redirect URI restrictions.

#### Scenario: SEC-OIDC-11.01 -- Redirect URI Restricted
- GIVEN a Keycloak realm is configured for HyperShell
- THEN `hypershell-frontend` redirect URIs SHALL be restricted to the console origin for that deployment
- AND wildcard redirect URIs SHALL NOT be used

### Requirement: SEC-OIDC-13 -- Shared Server-Side Session Store

When OIDC is enabled, the BFF SHALL keep each authenticated session in a PostgreSQL session store that every BFF replica of the instance shares, as described in Session Store. A session SHALL work the same on every replica, and the server SHALL enforce its absolute expiry.

#### Scenario: SEC-OIDC-13.01 -- Session Works on Every Replica
- GIVEN two BFF replicas that share one session store
- AND a user signs in through replica A
- WHEN the browser sends an `/api/*` request that replica B serves
- THEN replica B SHALL find the session in the store
- AND forward the request with the session's access token

#### Scenario: SEC-OIDC-13.02 -- Server Enforces Absolute Expiry
- GIVEN a session whose absolute expiry has passed
- AND the browser still presents its session ID
- WHEN the browser sends an `/api/*` request
- THEN the BFF SHALL respond with the 401 re-authentication signal
- AND clear the session cookie
- AND a token refresh during the session SHALL NOT have extended the expiry

#### Scenario: SEC-OIDC-13.03 -- Expired Records Are Removed
- GIVEN session records whose absolute expiry passed more than 15 minutes ago
- WHEN the store is inspected
- THEN those records SHALL NOT exist

#### Scenario: SEC-OIDC-13.04 -- Unknown Session ID
- GIVEN a browser presents a `hypershell_session` value that matches no record
- WHEN it requests `GET /auth/session`
- THEN the response SHALL be `{ "authenticated": false }`
- AND the session cookie SHALL be cleared

#### Scenario: SEC-OIDC-13.05 -- Invalid Session Database Configuration
- GIVEN the BFF is configured with `OIDC_ISSUER`
- AND `SESSION_DATABASE_DIR` lacks the `sslrootcert` file, or `sslmode` holds a value other than `verify-full`
- WHEN the BFF starts
- THEN startup SHALL fail with an error that names the file

### Requirement: SEC-OIDC-14 -- Session Store Protection

Session store records SHALL be protected as bearer credentials. Only the console BFF SHALL be able to read them, a copy of the database SHALL NOT yield usable session IDs or plaintext tokens, and no credential or session ID SHALL leave the BFF through logs or telemetry.

#### Scenario: SEC-OIDC-14.01 -- Stored Data Is Not Usable From a Database Copy
- GIVEN an active session
- WHEN the session store table is read directly with the database role
- THEN no column SHALL contain the plaintext session ID
- AND no column SHALL contain a plaintext access, ID, or refresh token, or plaintext identity data

#### Scenario: SEC-OIDC-14.02 -- Moved Ciphertext Fails
- GIVEN two session records A and B
- WHEN the encrypted data of record A is copied into record B
- THEN a request that presents session B's ID SHALL be treated as having no session

#### Scenario: SEC-OIDC-14.03 -- Store Access Restricted to the Console
- GIVEN a deployed HyperShell instance
- WHEN the API server, controller, and web console workloads are inspected
- THEN only the web console Deployment SHALL mount the `hypershell-web-console-session-db` Secret
- AND the session database role SHALL have no privileges on the platform database and SHALL NOT be able to connect to any gateway database

#### Scenario: SEC-OIDC-14.04 -- Credentials Kept Out of Logs and Telemetry
- GIVEN login, API proxy, refresh, logout, and store-failure requests
- WHEN the BFF writes logs, metrics, and traces for them
- THEN no session ID, session ID digest, cookie value, token, or database password SHALL appear in them

### Requirement: SEC-OIDC-15 -- Cross-Replica Refresh Coordination

Concurrent requests for one session SHALL perform at most one refresh-token exchange, also when different BFF replicas serve them. The rotated refresh token SHALL be stored atomically with the new access token.

#### Scenario: SEC-OIDC-15.01 -- Concurrent Refresh on Separate Replicas
- GIVEN a session whose access token is within the skew window
- AND two BFF replicas that share one session store
- WHEN `/api/*` requests for the session reach both replicas at the same time
- THEN the identity provider SHALL receive exactly one refresh-token exchange
- AND both requests SHALL be forwarded with the same new access token
- AND the session store record SHALL hold the rotated refresh token

#### Scenario: SEC-OIDC-15.02 -- Reactive Refresh After Another Replica Refreshed
- GIVEN replica A has refreshed a session
- AND replica B forwarded a request with the previous access token and received 401
- WHEN replica B handles the 401
- THEN it SHALL retry with the access token now in the store
- AND it SHALL NOT perform a refresh-token exchange

#### Scenario: SEC-OIDC-15.03 -- Lock Released When a Replica Stops
- GIVEN replica A holds the refresh lock of a session
- WHEN replica A stops before the refresh finishes
- THEN replica B SHALL be able to take the lock and refresh the session

### Requirement: SEC-OIDC-16 -- Session Store Failure Without Redirect Loops

A session store failure SHALL produce a retryable 503 response, keep the session, and never send the browser to the identity provider. Readiness SHALL report the failure.

Exception: a `GET` or `HEAD` of a public docs route or of the web app manifest is served as signed out during the failure, with no 503 and with the session cookie kept, because these documents are the same for every reader (WEB-UDOC-02, WEB-UDOC-03).

#### Scenario: SEC-OIDC-16.01 -- API Request During Store Outage
- GIVEN a signed-in browser
- AND the session store is unreachable
- WHEN the browser sends an `/api/*` request
- THEN the BFF SHALL respond 503 with `{ "error": "session_store_unavailable" }` and `Retry-After: 5`
- AND the response SHALL NOT carry `reauth_required`
- AND the session cookie SHALL NOT be cleared

#### Scenario: SEC-OIDC-16.02 -- No Loop Through the Identity Provider
- GIVEN the session store is unreachable
- WHEN the browser loads the console, and when the IdP redirects to `/auth/callback`
- THEN the browser SHALL show a retryable unavailable state
- AND the browser SHALL NOT be redirected to `/auth/login` or to the identity provider

#### Scenario: SEC-OIDC-16.03 -- Recovery Keeps the Session
- GIVEN a session that existed before a store outage
- WHEN the store becomes reachable again
- THEN the next `/api/*` request SHALL succeed with that session without a new sign-in

#### Scenario: SEC-OIDC-16.04 -- Readiness Reports the Store
- GIVEN the BFF cannot reach the session store
- WHEN `/health/ready` is requested
- THEN it SHALL return 503 with reason `session-store-unavailable`
- AND `/health/live` SHALL still return 200

### Requirement: SEC-OIDC-17 -- Large Group Membership Claims

A user whose tokens carry a large group membership claim SHALL sign in, use the console, refresh the session, and sign out like any other user. The size of the session cookie SHALL NOT change with the number of groups, and the API server SHALL receive the complete claim.

#### Scenario: SEC-OIDC-17.01 -- Sign-In With 63 Memberships
- GIVEN a user whose access and ID tokens carry a `memberOf` claim with 63 representative Red Hat group entries
- WHEN the user signs in through Chromium
- THEN the callback SHALL redirect to the application
- AND the browser SHALL accept the `hypershell_session` cookie
- AND `GET /auth/session` SHALL report `authenticated: true`

#### Scenario: SEC-OIDC-17.02 -- Complete Claim Reaches the API Server
- GIVEN the signed-in user from SEC-OIDC-17.01
- WHEN the browser sends an `/api/*` request
- THEN the API server SHALL receive a validly signed access token
- AND its `memberOf` claim SHALL contain all 63 entries

#### Scenario: SEC-OIDC-17.03 -- Refresh and Logout With Large Tokens
- GIVEN the signed-in user from SEC-OIDC-17.01
- WHEN the access token expires and the browser sends an `/api/*` request, and the user then signs out
- THEN the refresh SHALL succeed and store the rotated refresh token
- AND logout SHALL delete the session and redirect to the IdP with `id_token_hint`

#### Scenario: SEC-OIDC-17.04 -- Cookie Size Does Not Grow With Groups
- GIVEN users whose `memberOf` claims carry 0, 63, and 500 entries
- WHEN each user signs in
- THEN the `Set-Cookie` header for `hypershell_session` SHALL have the same length for every user
- AND it SHALL be shorter than 256 bytes

---

## Design Decisions

| Decision | Rationale |
|----------|-----------|
| New `development_oidc` environment instead of modifying `development` | Preserves the existing no-auth developer experience. The `development` environment is the common case; OIDC is opt-in for contributors working on auth flows. Avoids breaking `make run-no-auth` semantics. |
| Server-side session store with an opaque session ID cookie | Tokens with a full group membership claim (for example 63 or more `memberOf` entries) exceed the browser per-cookie limit even when split across cookies, and the browser then drops the cookie and the user has no session. A fixed-size session ID makes the cookie independent of token size. A server-side record also lets logout and terminal failures revoke the session on every replica, which WEB-AUTH-02 requires when more than one replica serves traffic. |
| PostgreSQL for the session store, in a database dedicated to console sessions | PostgreSQL is the platform's already supported durable service: every instance already has an externally provisioned server with TLS, and Kind and OpenShift development run a stand-in server. It provides row locks for cross-replica refresh and atomic token rotation without a new service such as Redis or Valkey. A dedicated database and role keep the API server and the control plane from reading console credentials, and keep console sessions out of the API server's schema and migrations. |
| RP-initiated logout (full IdP session termination) | Clearing the cookie alone leaves the IdP session alive  -- the user could re-authenticate without credentials until TTL expires. Full logout is the expected UX for an enterprise console. One extra redirect is negligible. |
| Control plane authenticates with its own service account | The control plane obtains JWTs via `client_credentials` grant using a dedicated `hypershell-control-plane` Keycloak client. This is the standard pattern for service-to-service auth with the rh-trex-ai framework (the JWT interceptor validates tokens on all gRPC methods). The service account is least-privilege ready for future RBAC enforcement. |
| Dedicated `hypershell-api` management API audience | Web-console, hsctl, and control-plane tokens carry `hypershell-api` in `aud` because they call the same management API; `azp` identifies the OAuth client. Reusing a client ID such as `hypershell-frontend` as the API audience would make every non-browser caller look like it impersonates the web console. A custom audience (`included.custom.audience`) is used instead of a bearer-only `hypershell-api` client because no client representation, secret, or login surface is needed to name a resource server, and external SSOs express the same thing as a plain audience value. Gateway-specific tokens carry only their gateway audience and cannot be replayed against the management API. |
| OIDC always-on in Kind | OIDC is the only supported authentication method. Running without it masks integration issues and diverges from production. |
| `hypershell-frontend` client reused for BFF | The client already exists with the `hypershell-api` audience mapper and role claims. Creating a separate BFF client would duplicate configuration and require additional Keycloak provisioning. PKCE secures the public client adequately for a BFF. |
| Restrict `redirectUris` from wildcard | Wildcard redirect URIs are an OAuth security anti-pattern (open redirect). Restricting to the deployment's console origin prevents authorization code interception. |
| `directAccessGrantsEnabled` retained on `hypershell-frontend` | Password grant is retained on the web console client for `curl`-based testing and E2E test token acquisition. The `hypershell-cli` client disables it -- the CLI now uses Authorization Code + PKCE or Device Authorization Grant. |
| Separate `hypershell-cli` client instead of reusing `hypershell-frontend` | The CLI's redirect URI (`http://127.0.0.1:*`) and the BFF's redirect URIs (HTTPS console origin) are incompatible on a single client. A separate public client also lets device flow be enabled for CLI only, without exposing it on the BFF client. |
| Session secret as deployment configuration | Each deployment generates or provisions its own encryption key for the login-flow cookie and the session store records. In Kind, `openssl rand -hex 32` during `kind-up` stored in a Kubernetes Secret. In production, provisioned via the deployment's secret management system. |
| Session IDs stored as digests and token data encrypted with `SESSION_SECRET` | A database backup or a read-only database compromise then yields neither a usable session cookie nor a usable token. Binding each ciphertext to its record stops an attacker with write access from moving another user's tokens into a session they control. |
| Row lock on the session record for refresh, plus in-process single-flight | Keycloak rotates refresh tokens and can reject reuse, so two replicas that exchange the same refresh token can end the session. A row lock serializes refreshes per session across replicas; the replica that waits re-reads the record and uses the tokens the first replica stored. In-process single-flight keeps a burst of parallel requests on one replica from contending for the lock. |
| Store failure returns 503 instead of re-authentication | An unavailable store says nothing about the user's identity. Redirecting to the IdP would return straight to the console through the IdP's single sign-on session, fail again, and loop. A retryable 503 keeps the session for when the store recovers. |
| Absolute session lifetime | A fixed lifetime from login bounds how long one sign-in stays valid, independent of refresh activity. It matches the lifetime of the earlier session cookie, so users see no change in how often they sign in. |
| Redirect to the IdP on any authentication failure instead of showing an error | A stale or revoked session is not an application error the user can act on; the only recovery is to re-authenticate. Routing straight to the IdP (302 for navigations, a 401 re-authentication signal that the transport turns into a full-page redirect for fetches) removes dead ends. 403 authorization denials remain distinct and do not redirect. |

---

## References

- `specs/web-console/architecture.spec.md`  -- WEB-AUTH-01 through WEB-AUTH-04, WEB-BFF-01
- `specs/platform/local-development.spec.md`  -- Kind cluster environment, Keycloak configuration
- `specs/platform/openshell-gateway-oidc.spec.md`  -- Gateway OIDC configuration and CLI auth flow
- `specs/platform/openshell-gateway-credentials.spec.md`  -- Per-gateway Keycloak client provisioning
- `specs/platform/oidc-integration.transitional.spec.md`  -- Expiry of the earlier `session` and `session_tok` cookies
- [openid-client v6.x](https://github.com/panva/openid-client)  -- OIDC Relying Party library
- [OAuth 2.0 for Browser-Based Apps (BCP 212)](https://datatracker.ietf.org/doc/html/draft-ietf-oauth-browser-based-apps)  -- BFF pattern recommendation


### Requirement: SEC-OIDC-12 -- Management CLI Issuer Discovery

`hsctl login --url <API URL>` SHALL discover the public issuer from the upstream
framework's unauthenticated `GET /api/hypershell/v1/auth/config` endpoint and use
the existing browser/PKCE flow, or device flow with `--no-browser`. The endpoint
SHALL publish only the existing `--jwt-issuer`, not a cluster-local signing-key
URL, and SHALL bypass HyperShell RBAC and user provisioning. It SHALL return 404
when JWT or its issuer is unconfigured. The CLI SHALL accept a direct API root
or full API base URL, normalize saved URLs for subsequent generated commands,
and preserve explicit issuer/token login for older deployments.

#### Scenario: SEC-OIDC-12.01 -- Public discovery with RBAC enabled
- GIVEN a JWT-enabled API with a public issuer and enforced RBAC
- WHEN an unauthenticated client reads `/api/hypershell/v1/auth/config`
- THEN it SHALL receive only the configured public issuer
- AND protected resource endpoints SHALL still require authentication

#### Scenario: SEC-OIDC-12.02 -- Login with the direct API URL
- GIVEN the API framework and CLI generator both include issuer discovery
- WHEN a user runs `hsctl login --url https://api.hyp2.infra.hypershell.app/api/hypershell/v1`
- THEN the CLI SHALL discover the issuer and initiate browser login
- AND SHALL save the API root without duplicating the API prefix in later requests
