import cookie from "@fastify/cookie";
import type { FastifyInstance, FastifyReply, FastifyRequest } from "fastify";
import * as oidc from "openid-client";

import { createPostgresSessionRepository } from "./adapters/session/postgres-session-repository.js";
import type { ServerConfig } from "./config.js";
import { evaluateGithubOrgGate } from "./github-org-gate.js";
import {
  createSessionStore,
  deriveLoginFlowKey,
  EXPIRED_SWEEP_INTERVAL_MS,
  isSessionId,
  LOGIN_COOKIE_NAME,
  type LoginFlowState,
  openLoginFlow,
  sealLoginFlow,
  type RefreshOutcome,
  SESSION_COOKIE_NAME,
  type SessionData,
  type SessionRepository,
  type SessionStore,
  SessionStoreUnavailableError,
  type StoredSession,
} from "./session-store.js";
import { isPublicDocsDocumentRequest } from "./public-docs-routes.js";
import { createRefresher, sanitizeReturnTo, toTokenSet } from "./tokens.js";

declare module "fastify" {
  interface FastifyInstance {
    /**
     * Returns a usable access token for the request's session, refreshing it
     * at most once across replicas. Present only when OIDC is configured.
     * Throws SessionStoreUnavailableError on a store failure.
     */
    refreshSession?: (
      request: FastifyRequest,
      staleAccessToken: string,
      force: boolean,
    ) => Promise<RefreshOutcome>;
    /** Reports whether the session store is migrated and reachable. */
    sessionStoreReady?: () => Promise<boolean>;
  }
  interface FastifyRequest {
    session: RequestSession;
  }
}

/** Cookie values the BFF reads from a session. */
interface SessionView {
  accessToken?: string;
  email?: string;
  expiresAt?: number;
  name?: string;
  preferredUsername?: string;
  roles?: string[];
  sub?: string;
}

/**
 * The session of one request, loaded from the session store by its opaque ID.
 * The plaintext session ID lives only here and in the browser cookie.
 */
export class RequestSession {
  readonly id: string | undefined;
  readonly stored: StoredSession | undefined;
  /** True when the store could not be read for this request. */
  readonly storeUnavailable: boolean;
  private accessTokenOverride: string | undefined;

  constructor(id?: string, stored?: StoredSession, storeUnavailable = false) {
    this.id = id;
    this.stored = stored;
    this.storeUnavailable = storeUnavailable;
  }

  get<K extends keyof SessionView>(key: K): SessionView[K] {
    const data: SessionData | undefined = this.stored?.data;
    if (data === undefined) {
      return undefined;
    }
    if (key === "accessToken") {
      return (this.accessTokenOverride ?? data.accessToken) as SessionView[K];
    }
    return data[key];
  }

  /** Uses a refreshed access token for the rest of this request. */
  useAccessToken(accessToken: string): void {
    this.accessTokenOverride = accessToken;
  }
}

const noSession = new RequestSession();

// SEC-OIDT-01: cookies of releases before the session store. Remove with
// oidc-integration.transitional.spec.md.
const legacySessionCookies = ["session", "session_tok"] as const;

const sessionCookieOptions = {
  httpOnly: true,
  path: "/",
  sameSite: "lax" as const,
  secure: true,
};

const loginFlowMaxAgeSeconds = 300;
const maxReturnToLength = 1024;
const storeRetryInitialMs = 1_000;
const storeRetryMaxMs = 30_000;

function clearSessionCookie(reply: FastifyReply): void {
  reply.setCookie(SESSION_COOKIE_NAME, "", {
    ...sessionCookieOptions,
    maxAge: 0,
  });
}

/**
 * Ends the request's session after a terminal authentication failure: deletes
 * the store record so no replica accepts the ID again, and clears the cookie.
 * A store failure while deleting is logged; the record then ends at expiry.
 */
export async function endSession(
  app: FastifyInstance,
  request: FastifyRequest,
  reply: FastifyReply,
): Promise<void> {
  const id = request.session.id;
  request.session = noSession;
  clearSessionCookie(reply);
  if (id === undefined) {
    return;
  }
  try {
    await sessionStoreOf(app).delete(id);
  } catch (error) {
    request.log.warn(
      { reason: errorName(error) },
      "session store unavailable while ending a session",
    );
  }
}

const sessionStores = new WeakMap<FastifyInstance, SessionStore>();

function sessionStoreOf(app: FastifyInstance): SessionStore {
  const store = sessionStores.get(app);
  if (store === undefined) {
    throw new Error("session store is not registered");
  }
  return store;
}

function errorName(error: unknown): string {
  return error instanceof Error ? error.name : "unknown";
}

/** The 503 body for a session store failure (SEC-OIDC-16). */
export function respondSessionStoreUnavailable(reply: FastifyReply): {
  error: string;
} {
  reply.code(503);
  reply.header("Retry-After", "5");
  reply.header("Cache-Control", "no-store");
  return { error: "session_store_unavailable" };
}

function normalizeRoleName(role: string): string {
  return role.startsWith("/") ? role.slice(1) : role;
}

function readStringClaim(
  claims: Record<string, unknown>,
  claimName: string,
): string[] | undefined {
  const rawRoles = claims[claimName];
  if (!Array.isArray(rawRoles)) {
    return undefined;
  }
  return rawRoles
    .filter((role): role is string => typeof role === "string")
    .map(normalizeRoleName);
}

function readRealmAccessRoles(claims: Record<string, unknown>): string[] {
  const realmAccess = claims.realm_access;
  if (
    typeof realmAccess !== "object" ||
    realmAccess === null ||
    Array.isArray(realmAccess)
  ) {
    return [];
  }
  const rawRoles = (realmAccess as Record<string, unknown>).roles;
  if (!Array.isArray(rawRoles)) {
    return [];
  }
  return rawRoles
    .filter((role): role is string => typeof role === "string")
    .map(normalizeRoleName);
}

/**
 * Reads realm roles from OIDC claims emitted by HyperShell Keycloak.
 *
 * The hypershell-frontend client maps realm roles into the top-level `groups`
 * claim on ID tokens via `oidc-usermodel-realm-role-mapper` (not Keycloak group
 * paths). Access tokens may also carry `realm_access.roles`. The `roles` claim
 * is a BFF/session convention when present. Group-path values such as
 * `/hypershell-admins` are normalized by stripping a leading slash.
 */
export function extractRealmRoles(claims: Record<string, unknown>): string[] {
  const roles = readStringClaim(claims, "roles");
  if (roles !== undefined) {
    return roles;
  }

  const groups = readStringClaim(claims, "groups");
  if (groups !== undefined) {
    return groups;
  }

  return readRealmAccessRoles(claims);
}

/**
 * Standalone HTML pages served by the BFF itself. Helmet's global CSP is
 * `style-src 'self'`, so the inline stylesheet is admitted only via a sha256
 * hash of its `<style>` body (see `inlineStyleHashes` in app.ts). Every page
 * shares one stylesheet, so one hash covers them all.
 */
function statusPage(title: string, content: string): string {
  return `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8"/>
    <meta name="viewport" content="width=device-width, initial-scale=1"/>
    <title>${title}</title>
    <style>
      :root {
        color-scheme: light dark;
        --hs-bg: #f2f2f2;
        --hs-card-bg: #ffffff;
        --hs-border: #e0e0e0;
        --hs-text: #151515;
        --hs-text-secondary: #4d4d4d;
        --hs-accent: #0066cc;
        --hs-accent-hover: #004d99;
      }
      @media (prefers-color-scheme: dark) {
        :root {
          --hs-bg: #1b1d21;
          --hs-card-bg: #292e34;
          --hs-border: #3c3f42;
          --hs-text: #e0e0e0;
          --hs-text-secondary: #a2a2a2;
          --hs-accent: #73bcf7;
          --hs-accent-hover: #bee1f4;
        }
      }
      * {
        box-sizing: border-box;
      }
      body {
        margin: 0;
        min-height: 100vh;
        display: flex;
        align-items: center;
        justify-content: center;
        background: var(--hs-bg);
        color: var(--hs-text);
        font-family: "Red Hat Text", system-ui, -apple-system, sans-serif;
      }
      .card {
        width: 100%;
        max-width: 30rem;
        margin: 1.5rem;
        padding: 2.5rem 2rem;
        background: var(--hs-card-bg);
        border: 1px solid var(--hs-border);
        border-radius: 0.625rem;
        box-shadow: 0 2px 8px rgba(0, 0, 0, 0.08);
        text-align: center;
      }
      .brand {
        font-size: 1.75rem;
        font-weight: 600;
        margin: 0 0 1.5rem;
      }
      h1 {
        font-size: 1.25rem;
        margin: 0 0 1rem;
      }
      p {
        color: var(--hs-text-secondary);
        line-height: 1.5;
        margin: 0 0 1rem;
      }
      a {
        color: var(--hs-accent);
        font-weight: 600;
        text-decoration: none;
      }
      a:hover {
        color: var(--hs-accent-hover);
        text-decoration: underline;
      }
    </style>
  </head>
  <body>
    <main class="card">
      <p class="brand">HyperShell</p>
      <h1>${title}</h1>
${content}
    </main>
  </body>
</html>
`;
}

/** `/auth/denied` page. */
export const AUTH_DENIED_PAGE_HTML = statusPage(
  "Access denied",
  `      <p>This HyperShell environment is limited to members of the configured GitHub organization and allowlisted usernames.</p>
      <p><a href="/auth/logout">Sign out</a> and try a different GitHub account or contact the maintainers of this project to be added to the allowlist.</p>`,
);

/** Navigation response while the session store is unavailable. */
export const SESSION_STORE_UNAVAILABLE_PAGE_HTML = statusPage(
  "Service temporarily unavailable",
  `      <p>HyperShell cannot read your session right now. Your session is kept.</p>
      <p><a href="">Try again</a> in a few seconds.</p>`,
);

/** `/auth/callback` response while the session store is unavailable. */
export const SIGN_IN_UNAVAILABLE_PAGE_HTML = statusPage(
  "Sign-in temporarily unavailable",
  `      <p>HyperShell cannot complete sign-in right now.</p>
      <p><a href="/auth/login">Try signing in again</a> in a few seconds.</p>`,
);

function sendPage(reply: FastifyReply, status: number, html: string): string {
  reply
    .code(status)
    .header("Cache-Control", "no-store")
    .type("text/html; charset=utf-8");
  if (status === 503) {
    reply.header("Retry-After", "5");
  }
  return html;
}

function wantsHtml(request: FastifyRequest, pathname: string): boolean {
  const accept = request.headers.accept;
  return (
    request.method === "GET" &&
    !pathname.startsWith("/api/") &&
    !pathname.startsWith("/auth/") &&
    typeof accept === "string" &&
    accept.includes("text/html")
  );
}

export interface RegisterAuthOptions {
  /** Session repository override, for tests. Defaults to PostgreSQL. */
  sessionRepository?: SessionRepository;
}

/**
 * Registers OIDC-based authentication on the Fastify instance.
 *
 * Sessions live in the shared server-side session store (SEC-OIDC-13); the
 * browser carries only the opaque `hypershell_session` ID cookie. The login
 * flow uses the short-lived encrypted `hypershell_login` cookie. This performs
 * OpenID Connect discovery against the configured issuer and mounts the auth
 * endpoints (/auth/login, /auth/callback, /auth/denied, /auth/logout,
 * /auth/session).
 *
 * Call this function only when OIDC configuration is present. It must be called
 * before route registration so that the session decorator and lookup hook are
 * in place for all subsequent handlers.
 */
export async function registerAuth(
  app: FastifyInstance,
  config: ServerConfig,
  options: RegisterAuthOptions = {},
): Promise<void> {
  if (!config.oidcIssuer || !config.oidcClientId || !config.sessionSecret) {
    return;
  }

  // --- OIDC discovery ---

  const issuerUrl = new URL(config.oidcIssuer);
  const execute: ((c: oidc.Configuration) => void)[] = [];
  if (issuerUrl.protocol === "http:") {
    // eslint-disable-next-line @typescript-eslint/no-deprecated
    execute.push(oidc.allowInsecureRequests);
  }

  const oidcConfig = await oidc.discovery(
    issuerUrl,
    config.oidcClientId,
    undefined,
    oidc.None(),
    execute.length > 0 ? { execute } : undefined,
  );

  // --- Session store ---

  let repository = options.sessionRepository;
  if (repository === undefined) {
    if (config.sessionDatabase === undefined) {
      throw new Error(
        "session database configuration is required when OIDC is enabled",
      );
    }
    repository = createPostgresSessionRepository(config.sessionDatabase);
  }
  const store = createSessionStore({
    exchange: createRefresher(oidcConfig),
    repository,
    sessionSecret: config.sessionSecret,
    sessionTtlSeconds: config.sessionTtlSeconds,
  });
  const sessionStore = store;
  sessionStores.set(app, sessionStore);

  // Startup: retry the store with exponential backoff and stay not-ready until
  // the schema is migrated; an unreachable store never crashes the process.
  let migrated = false;
  let closed = false;
  let retryTimer: NodeJS.Timeout | undefined;
  let sweepTimer: NodeJS.Timeout | undefined;

  const sweepExpired = async (): Promise<void> => {
    try {
      const removed = await sessionStore.deleteExpired();
      if (removed > 0) {
        app.log.debug({ removed }, "removed expired console sessions");
      }
    } catch (error) {
      app.log.warn(
        { reason: errorName(error) },
        "expired console session sweep failed",
      );
    }
  };

  const initialize = async (delayMs: number): Promise<void> => {
    if (closed) {
      return;
    }
    try {
      await sessionStore.migrate();
      migrated = true;
      app.log.info("console session store ready");
      void sweepExpired();
      sweepTimer = setInterval(() => {
        void sweepExpired();
      }, EXPIRED_SWEEP_INTERVAL_MS);
      sweepTimer.unref();
    } catch (error) {
      app.log.warn(
        { reason: errorName(error), retryInMs: delayMs },
        "console session store unavailable; retrying",
      );
      retryTimer = setTimeout(() => {
        void initialize(Math.min(delayMs * 2, storeRetryMaxMs));
      }, delayMs);
      retryTimer.unref();
    }
  };
  void initialize(storeRetryInitialMs);

  app.addHook("onClose", async () => {
    closed = true;
    clearTimeout(retryTimer);
    clearInterval(sweepTimer);
    await sessionStore.close();
  });

  app.decorate("sessionStoreReady", async () => {
    if (!migrated) {
      return false;
    }
    try {
      await sessionStore.ping();
      return true;
    } catch {
      return false;
    }
  });

  app.decorate(
    "refreshSession",
    async (
      request: FastifyRequest,
      staleAccessToken: string,
      force: boolean,
    ) => {
      const id = request.session.id;
      if (id === undefined) {
        return { kind: "reauth" } as const;
      }
      const outcome = await sessionStore.refresh(id, staleAccessToken, force);
      if (outcome.kind === "fresh") {
        request.session.useAccessToken(outcome.accessToken);
      }
      return outcome;
    },
  );

  // --- Cookies ---

  await app.register(cookie);
  const loginFlowKey = deriveLoginFlowKey(config.sessionSecret);

  app.decorateRequest("session", null as unknown as RequestSession);

  // SEC-OIDT-01: expire legacy session cookies; their contents are ignored.
  app.addHook("onRequest", async (request, reply) => {
    for (const name of legacySessionCookies) {
      if (request.cookies[name] !== undefined) {
        reply.setCookie(name, "", { ...sessionCookieOptions, maxAge: 0 });
      }
    }
  });

  // Session lookup: every route that uses identity or tokens reads the store
  // first. Health, static assets, and the login start do not need a session.
  app.addHook("onRequest", async (request, reply) => {
    request.session = noSession;
    const pathname = new URL(request.url, "http://bff.invalid").pathname;
    if (
      pathname.startsWith("/health/") ||
      pathname.startsWith("/assets/") ||
      pathname === "/auth/login" ||
      pathname === "/auth/denied"
    ) {
      return;
    }
    const presented = request.cookies[SESSION_COOKIE_NAME];
    if (presented === undefined || presented === "") {
      return;
    }
    if (!isSessionId(presented)) {
      clearSessionCookie(reply);
      return;
    }
    let stored: StoredSession | undefined;
    try {
      stored = await sessionStore.get(presented);
    } catch (error) {
      if (!(error instanceof SessionStoreUnavailableError)) {
        throw error;
      }
      request.log.warn(
        { route: pathname.startsWith("/api/") ? "/api/*" : pathname },
        "session store unavailable",
      );
      // Logout and the callback continue without the session; every other
      // route answers 503 and keeps the cookie (SEC-OIDC-16).
      if (pathname === "/auth/logout" || pathname === "/auth/callback") {
        request.session = new RequestSession(presented, undefined, true);
        return;
      }
      // A public docs document and the web app manifest are the same for
      // every reader: serve them as signed out, not the unavailable page
      // (WEB-UDOC-03). The SPA then shows the docs page as signed out.
      if (isPublicDocsDocumentRequest(request.method, pathname)) {
        return;
      }
      if (wantsHtml(request, pathname)) {
        return reply.send(
          sendPage(reply, 503, SESSION_STORE_UNAVAILABLE_PAGE_HTML),
        );
      }
      return reply.send(respondSessionStoreUnavailable(reply));
    }
    if (stored === undefined) {
      // Unknown, expired, or undecryptable: no session (SEC-OIDC-13.04).
      clearSessionCookie(reply);
      return;
    }
    request.session = new RequestSession(presented, stored);
  });

  const configuredRedirectUri = config.oidcRedirectUri;

  // --- Auth routes ---

  app.get("/auth/login", async (request, reply) => {
    const codeVerifier = oidc.randomPKCECodeVerifier();
    const codeChallenge = await oidc.calculatePKCECodeChallenge(codeVerifier);
    const state = oidc.randomState();
    const nonce = oidc.randomNonce();
    const rawReturnTo = (request.query as { return_to?: unknown }).return_to;
    // An over-long return_to is ignored so the login cookie stays bounded.
    const returnTo =
      typeof rawReturnTo === "string" && rawReturnTo.length > maxReturnToLength
        ? undefined
        : sanitizeReturnTo(rawReturnTo);

    const loginFlow: LoginFlowState = {
      nonce,
      pkceVerifier: codeVerifier,
      ...(returnTo === undefined ? {} : { returnTo }),
      state,
    };
    reply.setCookie(LOGIN_COOKIE_NAME, sealLoginFlow(loginFlowKey, loginFlow), {
      ...sessionCookieOptions,
      maxAge: loginFlowMaxAgeSeconds,
    });

    const effectiveRedirectUri =
      configuredRedirectUri ??
      `${request.protocol}://${request.hostname}/auth/callback`;

    const authUrl = oidc.buildAuthorizationUrl(oidcConfig, {
      code_challenge: codeChallenge,
      code_challenge_method: "S256",
      nonce,
      redirect_uri: effectiveRedirectUri,
      scope: "openid profile email",
      state,
    });

    reply.redirect(authUrl.toString());
  });

  app.get("/auth/denied", async (_request, reply) => {
    return sendPage(reply, 403, AUTH_DENIED_PAGE_HTML);
  });

  app.get("/auth/callback", async (request, reply) => {
    const loginFlow = openLoginFlow(
      loginFlowKey,
      request.cookies[LOGIN_COOKIE_NAME],
    );
    const storedState = loginFlow?.state;
    const storedNonce = loginFlow?.nonce;
    const storedVerifier = loginFlow?.pkceVerifier;
    const storedReturnTo = sanitizeReturnTo(loginFlow?.returnTo);
    // The login-flow cookie is single use: cleared on success and failure.
    reply.setCookie(LOGIN_COOKIE_NAME, "", {
      ...sessionCookieOptions,
      maxAge: 0,
    });

    if (!storedState || !storedNonce || !storedVerifier) {
      reply.code(400);
      return { error: "Missing or expired login session", statusCode: 400 };
    }

    const effectiveRedirectUri =
      configuredRedirectUri ??
      `${request.protocol}://${request.hostname}/auth/callback`;
    const callbackOrigin = new URL(effectiveRedirectUri).origin;
    const callbackUrl = new URL(request.url, callbackOrigin);

    let tokens: Awaited<ReturnType<typeof oidc.authorizationCodeGrant>>;
    try {
      tokens = await oidc.authorizationCodeGrant(oidcConfig, callbackUrl, {
        expectedNonce: storedNonce,
        expectedState: storedState,
        pkceCodeVerifier: storedVerifier,
      });
    } catch (error) {
      request.log.error({ err: error }, "OIDC callback failed");
      reply.code(401);
      return { error: "Authentication failed", statusCode: 401 };
    }

    const claims = tokens.claims();
    const tokenSet = toTokenSet(tokens);

    // Pull-request environments set GITHUB_ORG_GATE so interactive GitHub
    // logins are limited to org members and allowlisted usernames. Sessions
    // with no GitHub broker identity (password users) are admitted there.
    const username =
      typeof claims?.preferred_username === "string"
        ? claims.preferred_username
        : undefined;
    // The "github" identity provider FORCE-syncs a github-identity realm
    // role onto every GitHub login (deploy/base/keycloak/keycloak.yaml).
    // Deriving linkage from this token claim - rather than from whether
    // Keycloak's broker-token endpoint happens to return 403 - is what lets
    // evaluateGithubOrgGate tell "no GitHub identity" apart from "GitHub
    // identity present but missing the broker read-token role", which that
    // endpoint's status code alone cannot distinguish.
    const githubLinked = claims
      ? extractRealmRoles(claims).includes("github-identity")
      : false;
    if (config.githubOrgGate && config.oidcIssuer) {
      const allowed = await evaluateGithubOrgGate({
        accessToken: tokenSet.accessToken,
        allowlistRaw: config.githubUsernameAllowlist,
        githubApiOrigin: config.githubApiOrigin ?? "https://api.github.com",
        githubLinked,
        oidcIssuer: config.oidcIssuer,
        onLookupError: (error) => {
          request.log.warn(
            { err: error, preferredUsername: username },
            "GitHub org gate lookup failed",
          );
        },
        orgGate: config.githubOrgGate,
        username,
      });
      if (!allowed) {
        request.log.info(
          { preferredUsername: username },
          "GitHub org gate denied login",
        );
        await endSession(app, request, reply);
        reply.redirect("/auth/denied");
        return;
      }
    }

    const data: SessionData = {
      accessToken: tokenSet.accessToken,
      roles: claims ? extractRealmRoles(claims) : [],
    };
    if (tokenSet.expiresAt !== undefined) {
      data.expiresAt = tokenSet.expiresAt;
    }
    if (tokenSet.idToken !== undefined) {
      data.idToken = tokenSet.idToken;
    }
    if (tokenSet.refreshToken !== undefined) {
      data.refreshToken = tokenSet.refreshToken;
    }
    if (claims) {
      data.sub = claims.sub;
      if (username !== undefined) {
        data.preferredUsername = username;
      }
      if (typeof claims.email === "string") {
        data.email = claims.email;
      }
      if (typeof claims.name === "string") {
        data.name = claims.name;
      }
    }

    // Rotate: a new ID for every login, and the previous record is revoked so
    // no pre-login session ID survives (session fixation defense).
    let created: { expiresAtMs: number; id: string };
    try {
      if (request.session.storeUnavailable) {
        throw new SessionStoreUnavailableError("session store unavailable");
      }
      const previousId = request.session.id;
      if (previousId !== undefined) {
        await sessionStore.delete(previousId);
      }
      created = await sessionStore.create(data);
    } catch (error) {
      if (!(error instanceof SessionStoreUnavailableError)) {
        throw error;
      }
      request.log.warn("session store unavailable during sign-in");
      return sendPage(reply, 503, SIGN_IN_UNAVAILABLE_PAGE_HTML);
    }

    reply.setCookie(SESSION_COOKIE_NAME, created.id, {
      ...sessionCookieOptions,
      // A new session has its whole absolute lifetime left.
      maxAge: config.sessionTtlSeconds,
    });
    reply.redirect(storedReturnTo ?? "/");
  });

  app.get("/auth/logout", async (request, reply) => {
    const idToken = request.session.stored?.data.idToken;
    // A store failure still clears the cookie and ends the IdP session; the
    // stale record is removed at its expiry (SEC-OIDC-16).
    await endSession(app, request, reply);

    const serverMetadata = oidcConfig.serverMetadata();
    if (serverMetadata.end_session_endpoint) {
      const params: Record<string, string> = {};
      if (idToken) {
        params.id_token_hint = idToken;
      }
      if (config.oidcPostLogoutRedirectUri) {
        params.post_logout_redirect_uri = config.oidcPostLogoutRedirectUri;
      }
      const logoutUrl = oidc.buildEndSessionUrl(oidcConfig, params);
      reply.redirect(logoutUrl.toString());
      return;
    }

    reply.redirect("/");
  });

  app.get("/auth/session", async (request, reply) => {
    reply.header("Cache-Control", "no-store");

    const accessToken = request.session.get("accessToken");
    if (!accessToken) {
      return { authenticated: false };
    }

    // An expired access token is not terminal: the proxy refreshes it silently
    // on the next `/api/*` call, and an unrefreshable session is surfaced there
    // as a re-authentication signal. The session resource still reports
    // `expires_at` so the browser can display re-authentication state.
    const expiresAt = request.session.get("expiresAt");
    const roles = request.session.get("roles") ?? [];

    return {
      authenticated: true,
      expires_at: expiresAt,
      roles,
      user: {
        email: request.session.get("email"),
        name: request.session.get("name"),
        preferred_username: request.session.get("preferredUsername"),
        sub: request.session.get("sub"),
      },
    };
  });
}
