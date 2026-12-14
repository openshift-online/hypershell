import { createPublicKey, generateKeyPairSync, sign } from "node:crypto";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import {
  createServer,
  type IncomingMessage,
  type Server,
  type ServerResponse,
} from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";

import type { FastifyInstance } from "fastify";

import { buildApp } from "../src/app.js";
import type { ServerConfig } from "../src/config.js";
import {
  createSessionStore,
  sessionDigest,
  type TokenExchange,
} from "../src/session-store.js";
import {
  createMemorySessionRepository,
  type MemorySessionRepository,
  signIn,
  testSessionData,
  testSessionSecret,
} from "./session-fixture.js";

const { privateKey } = generateKeyPairSync("rsa", { modulusLength: 2048 });
const jwk = createPublicKey(privateKey).export({ format: "jwk" });

function createJwt(claims: Record<string, unknown>): string {
  const header = { alg: "RS256", kid: "test-key-1", typ: "JWT" };
  const h = Buffer.from(JSON.stringify(header)).toString("base64url");
  const p = Buffer.from(JSON.stringify(claims)).toString("base64url");
  const sig = sign("sha256", Buffer.from(`${h}.${p}`), privateKey).toString(
    "base64url",
  );
  return `${h}.${p}.${sig}`;
}

function decodeJwt(token: string): Record<string, unknown> {
  const payload = token.split(".")[1] ?? "";
  return JSON.parse(
    Buffer.from(payload, "base64url").toString("utf8"),
  ) as Record<string, unknown>;
}

function setCookies(response: { headers: Record<string, unknown> }): string[] {
  const raw = response.headers["set-cookie"];
  const entries: unknown[] = Array.isArray(raw) ? raw : [raw];
  return entries.filter((entry): entry is string => typeof entry === "string");
}

function setCookieFor(
  response: { headers: Record<string, unknown> },
  name: string,
): string | undefined {
  return setCookies(response).find((entry) => entry.startsWith(`${name}=`));
}

function cookiePair(entry: string | undefined): string {
  return entry?.split(";")[0] ?? "";
}

/** Red Hat style group DNs for a `memberOf` claim. */
function memberships(count: number): string[] {
  return Array.from(
    { length: count },
    (_value, index) =>
      `cn=rh-group-${String(index).padStart(4, "0")},ou=adhoc,ou=managedGroups,dc=redhat,dc=com`,
  );
}

interface Idp {
  groups: number;
  nonce: string;
  port: number;
  refreshCalls: number;
  /** Delays the refresh response so concurrent requests overlap. */
  refreshDelayMs: number;
}

function createIdp(idp: Idp): Server {
  return createServer((req: IncomingMessage, res: ServerResponse) => {
    const origin = `http://127.0.0.1:${String(idp.port)}`;
    const url = new URL(req.url ?? "/", origin);
    res.setHeader("content-type", "application/json");
    if (url.pathname === "/.well-known/openid-configuration") {
      res.end(
        JSON.stringify({
          authorization_endpoint: `${origin}/authorize`,
          code_challenge_methods_supported: ["S256"],
          end_session_endpoint: `${origin}/end-session`,
          id_token_signing_alg_values_supported: ["RS256"],
          issuer: origin,
          jwks_uri: `${origin}/jwks`,
          response_types_supported: ["code"],
          subject_types_supported: ["public"],
          token_endpoint: `${origin}/token`,
        }),
      );
      return;
    }
    if (url.pathname === "/jwks") {
      res.end(
        JSON.stringify({ keys: [{ ...jwk, kid: "test-key-1", use: "sig" }] }),
      );
      return;
    }
    if (url.pathname === "/token" && req.method === "POST") {
      const chunks: Buffer[] = [];
      req.on("data", (chunk: Buffer) => chunks.push(chunk));
      req.on("end", () => {
        const params = new URLSearchParams(
          Buffer.concat(chunks).toString("utf8"),
        );
        const isRefresh = params.get("grant_type") === "refresh_token";
        if (isRefresh) {
          idp.refreshCalls += 1;
        }
        const now = Math.floor(Date.now() / 1000);
        const memberOf = memberships(idp.groups);
        const accessToken = createJwt({
          aud: ["hypershell-api"],
          azp: "test-client",
          exp: now + 3600,
          iss: origin,
          memberOf,
          refreshed: isRefresh,
          sub: "user-123",
        });
        const idToken = createJwt({
          aud: "test-client",
          exp: now + 3600,
          iat: now,
          iss: origin,
          memberOf,
          nonce: idp.nonce,
          preferred_username: "testuser",
          roles: ["hypershell-users"],
          sub: "user-123",
        });
        const respond = () => {
          res.end(
            JSON.stringify({
              access_token: accessToken,
              expires_in: 3600,
              id_token: idToken,
              refresh_token: isRefresh
                ? `rotated-refresh-${String(idp.refreshCalls)}`
                : "initial-refresh",
              token_type: "Bearer",
            }),
          );
        };
        if (isRefresh && idp.refreshDelayMs > 0) {
          setTimeout(respond, idp.refreshDelayMs);
        } else {
          respond();
        }
      });
      return;
    }
    res.statusCode = 404;
    res.end("{}");
  });
}

async function listen(server: Server): Promise<number> {
  await new Promise<void>((resolve) => {
    server.listen(0, "127.0.0.1", resolve);
  });
  const address = server.address();
  if (address === null || typeof address === "string") {
    throw new Error("Expected TCP address");
  }
  return address.port;
}

async function close(server: Server): Promise<void> {
  await new Promise<void>((resolve, reject) => {
    server.close((error) => {
      if (error) {
        reject(error);
      } else {
        resolve();
      }
    });
  });
}

describe("server-side console sessions", () => {
  let idp: Idp;
  let idpServer: Server;
  let apiServer: Server;
  let apiAuthorizations: string[];
  let staticRoot: string;
  let sessions: MemorySessionRepository;
  let apps: FastifyInstance[];
  let config: ServerConfig;

  async function replica(): Promise<FastifyInstance> {
    const app = await buildApp(config, undefined, undefined, sessions);
    apps.push(app);
    return app;
  }

  async function login(
    app: FastifyInstance,
    options: { cookie?: string; returnTo?: string } = {},
  ) {
    const start = await app.inject({
      method: "GET",
      url:
        options.returnTo === undefined
          ? "/auth/login"
          : `/auth/login?return_to=${encodeURIComponent(options.returnTo)}`,
    });
    const location = start.headers.location;
    if (typeof location !== "string") {
      throw new Error("Expected login redirect");
    }
    const authorize = new URL(location);
    idp.nonce = authorize.searchParams.get("nonce") ?? "";
    const state = authorize.searchParams.get("state") ?? "";
    const loginCookie = cookiePair(setCookieFor(start, "hypershell_login"));
    return {
      callback: await app.inject({
        headers: {
          cookie: [loginCookie, options.cookie]
            .filter((value) => value !== undefined && value !== "")
            .join("; "),
        },
        method: "GET",
        url: `/auth/callback?code=test-code&state=${state}`,
      }),
      loginCookie: setCookieFor(start, "hypershell_login") ?? "",
    };
  }

  beforeEach(async () => {
    apps = [];
    apiAuthorizations = [];
    sessions = createMemorySessionRepository();
    idp = { groups: 0, nonce: "", port: 0, refreshCalls: 0, refreshDelayMs: 0 };
    idpServer = createIdp(idp);
    idp.port = await listen(idpServer);

    apiServer = createServer((request, response) => {
      request.resume();
      request.on("end", () => {
        response.setHeader("content-type", "application/json");
        if (request.url === "/api/hypershell") {
          response.end('{"version":"test-sha"}');
          return;
        }
        const authorization = request.headers.authorization ?? "";
        apiAuthorizations.push(authorization);
        if (authorization === "Bearer revoked-access-token") {
          response.statusCode = 401;
          response.end('{"error":"invalid_token"}');
          return;
        }
        response.end('{"kind":"GatewayList","items":[]}');
      });
    });
    const apiPort = await listen(apiServer);

    staticRoot = await mkdtemp(path.join(tmpdir(), "hypershell-sessions-"));
    await mkdir(path.join(staticRoot, "assets"));
    await writeFile(
      path.join(staticRoot, "index.html"),
      "<!doctype html><html><body><main>App</main></body></html>",
    );
    await writeFile(
      path.join(staticRoot, "manifest.webmanifest"),
      '{"name":"HyperShell","display":"standalone"}',
    );

    config = {
      apiOrigin: `http://127.0.0.1:${String(apiPort)}`,
      apiTimeoutMs: 5000,
      host: "127.0.0.1",
      logLevel: "silent",
      nodeEnv: "test",
      oidcClientId: "test-client",
      oidcIssuer: `http://127.0.0.1:${String(idp.port)}`,
      oidcRedirectUri: "http://127.0.0.1:8080/auth/callback",
      port: 8080,
      prometheusQueryTimeoutMs: 10_000,
      prometheusUrl: "http://127.0.0.1:9090",
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
      sessionTtlSeconds: 28_800,
      staticRoot,
      webBuildTime: "unknown",
      webVersion: "unknown",
    };
  });

  afterEach(async () => {
    for (const app of apps) {
      await app.close();
    }
    await close(apiServer);
    await close(idpServer);
    await rm(staticRoot, { force: true, recursive: true });
  });

  // Verifies: SEC-OIDC-09.03, SEC-OIDC-04.01
  it("sets exactly one opaque, host-only session cookie on login", async () => {
    const app = await replica();
    const { callback } = await login(app);

    expect(callback.statusCode).toBe(302);
    const entry = setCookieFor(callback, "hypershell_session");
    if (entry === undefined) {
      throw new Error("Expected hypershell_session cookie");
    }
    const value = cookiePair(entry).slice("hypershell_session=".length);
    expect(value).toMatch(/^[A-Za-z0-9_-]{43}$/u);
    expect(entry).toContain("HttpOnly");
    expect(entry).toContain("Secure");
    expect(entry).toContain("SameSite=Lax");
    expect(entry).toContain("Path=/");
    expect(entry).not.toMatch(/Domain=/iu);
    expect(entry).toContain("Max-Age=28800");
    // No token or legacy cookie is set.
    expect(setCookieFor(callback, "session")).toBeUndefined();
    expect(setCookieFor(callback, "session_tok")).toBeUndefined();
    // The single-use login-flow cookie is cleared.
    expect(setCookieFor(callback, "hypershell_login")).toContain("Max-Age=0");
  });

  // Verifies: SEC-OIDC-09.04
  it("keeps an over-long return_to out of the login cookie", async () => {
    const app = await replica();
    const longPath = `/gateways/${"a".repeat(1100)}`;
    const { callback, loginCookie } = await login(app, { returnTo: longPath });

    expect(loginCookie.length).toBeLessThan(600);
    expect(callback.headers.location).toBe("/");
  });

  // Verifies: SEC-OIDC-04.02
  it("rotates the session ID on login and revokes the previous record", async () => {
    const app = await replica();
    const previous = await signIn(sessions);
    const { callback } = await login(app, { cookie: previous });
    const next = cookiePair(setCookieFor(callback, "hypershell_session"));

    expect(next).not.toBe(previous);
    const other = await replica();
    const stale = await other.inject({
      headers: { cookie: previous },
      method: "GET",
      url: "/auth/session",
    });
    expect(stale.json()).toEqual({ authenticated: false });
    const current = await other.inject({
      headers: { cookie: next },
      method: "GET",
      url: "/auth/session",
    });
    expect(current.json()).toMatchObject({ authenticated: true });
  });

  // Verifies: SEC-OIDC-13.01
  it("serves a session created on replica A from replica B", async () => {
    const replicaA = await replica();
    const replicaB = await replica();
    const { callback } = await login(replicaA);
    const cookie = cookiePair(setCookieFor(callback, "hypershell_session"));

    const response = await replicaB.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(response.statusCode).toBe(200);
    expect(apiAuthorizations).toHaveLength(1);
    expect(apiAuthorizations[0]).toMatch(/^Bearer ey/u);
  });

  // Verifies: SEC-OIDC-13.02
  it("rejects a session past its absolute expiry and clears the cookie", async () => {
    const app = await replica();
    const cookie = await signIn(sessions, {
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
    });
    for (const row of sessions.rows.values()) {
      row.expiresAtMs = Date.now() - 1000;
    }

    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(response.statusCode).toBe(401);
    expect(response.json()).toMatchObject({ error: "reauth_required" });
    expect(setCookieFor(response, "hypershell_session")).toContain("Max-Age=0");
    expect(apiAuthorizations).toHaveLength(0);
  });

  // Verifies: SEC-OIDC-13.02
  it("does not extend the absolute expiry when the token is refreshed", async () => {
    const app = await replica();
    const cookie = await signIn(sessions, {
      expiresAt: Math.floor(Date.now() / 1000) - 10,
      refreshToken: "initial-refresh",
    });
    const before = [...sessions.rows.values()][0]?.expiresAtMs;

    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(response.statusCode).toBe(200);
    expect(idp.refreshCalls).toBe(1);
    expect([...sessions.rows.values()][0]?.expiresAtMs).toBe(before);
  });

  // Verifies: SEC-OIDC-13.03
  it("removes expired records", async () => {
    const store = createSessionStore({
      exchange: () => Promise.reject(new Error("unused")),
      repository: sessions,
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
      sessionTtlSeconds: 60,
    });
    await signIn(sessions);
    await signIn(sessions);
    const [first] = sessions.rows.values();
    if (first === undefined) {
      throw new Error("Expected a row");
    }
    first.expiresAtMs = Date.now() - 16 * 60_000;

    expect(await store.deleteExpired()).toBe(1);
    expect(sessions.rows.size).toBe(1);
  });

  // Verifies: SEC-OIDC-13.04
  it("treats an unknown session ID as no session and clears the cookie", async () => {
    const app = await replica();
    const response = await app.inject({
      headers: { cookie: `hypershell_session=${"A".repeat(43)}` },
      method: "GET",
      url: "/auth/session",
    });
    expect(response.json()).toEqual({ authenticated: false });
    expect(setCookieFor(response, "hypershell_session")).toContain("Max-Age=0");
  });

  // Verifies: SEC-OIDC-14.01
  it("stores neither the plaintext session ID nor plaintext tokens", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "plain-access-token-marker",
      email: "marker@example.com",
      idToken: "plain-id-token-marker",
      refreshToken: "plain-refresh-token-marker",
    });
    const sessionId = cookie.slice("hypershell_session=".length);
    for (const row of sessions.rows.values()) {
      const dump = Buffer.concat([row.digest, row.data]).toString("latin1");
      expect(dump).not.toContain(sessionId);
      expect(row.digest.equals(sessionDigest(sessionId))).toBe(true);
      for (const marker of [
        "plain-access-token-marker",
        "plain-id-token-marker",
        "plain-refresh-token-marker",
        "marker@example.com",
      ]) {
        expect(dump).not.toContain(marker);
      }
    }
  });

  // Verifies: SEC-OIDC-14.02
  it("rejects ciphertext moved to another record", async () => {
    const app = await replica();
    const cookieA = await signIn(sessions, { sub: "user-a" });
    const cookieB = await signIn(sessions, { sub: "user-b" });
    const digestA = sessionDigest(cookieA.slice("hypershell_session=".length));
    const digestB = sessionDigest(cookieB.slice("hypershell_session=".length));
    const rowA = sessions.rows.get(digestA.toString("hex"));
    const rowB = sessions.rows.get(digestB.toString("hex"));
    if (rowA === undefined || rowB === undefined) {
      throw new Error("Expected rows");
    }
    rowB.data = rowA.data;

    const response = await app.inject({
      headers: { cookie: cookieB },
      method: "GET",
      url: "/auth/session",
    });
    expect(response.json()).toEqual({ authenticated: false });
  });

  // Verifies: SEC-OIDC-15.01
  it("performs one refresh exchange for concurrent requests on two replicas", async () => {
    const replicaA = await replica();
    const replicaB = await replica();
    const cookie = await signIn(sessions, {
      accessToken: "expiring-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 5,
      refreshToken: "initial-refresh",
    });
    idp.refreshDelayMs = 100;

    const [first, second] = await Promise.all([
      replicaA.inject({
        headers: { cookie },
        method: "GET",
        url: "/api/hypershell/v1/gateways",
      }),
      replicaB.inject({
        headers: { cookie },
        method: "GET",
        url: "/api/hypershell/v1/gateways",
      }),
    ]);

    expect(first.statusCode).toBe(200);
    expect(second.statusCode).toBe(200);
    expect(idp.refreshCalls).toBe(1);
    expect(apiAuthorizations).toHaveLength(2);
    expect(apiAuthorizations[0]).toBe(apiAuthorizations[1]);
    expect(apiAuthorizations[0]).not.toBe("Bearer expiring-access-token");
  });

  // Verifies: SEC-OIDC-15.02
  it("uses the token another replica stored after an upstream 401", async () => {
    let exchanges = 0;
    const exchange: TokenExchange = () => {
      exchanges += 1;
      return Promise.resolve({ accessToken: "unexpected" });
    };
    const store = createSessionStore({
      exchange,
      repository: sessions,
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
      sessionTtlSeconds: 600,
    });
    const { id } = await store.create(
      testSessionData({
        accessToken: "refreshed-by-replica-a",
        refreshToken: "rotated",
      }),
    );

    const outcome = await store.refresh(id, "previous-access-token", true);
    expect(outcome).toEqual({
      accessToken: "refreshed-by-replica-a",
      kind: "fresh",
    });
    expect(exchanges).toBe(0);
  });

  // Verifies: SEC-OIDC-07.03
  it("stores the rotated refresh token with the new access token", async () => {
    const app = await replica();
    const cookie = await signIn(sessions, {
      expiresAt: Math.floor(Date.now() / 1000) - 10,
      refreshToken: "initial-refresh",
    });
    await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    const store = createSessionStore({
      exchange: () => Promise.reject(new Error("unused")),
      repository: sessions,
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
      sessionTtlSeconds: 600,
    });
    const stored = await store.get(cookie.slice("hypershell_session=".length));
    expect(stored?.data.refreshToken).toBe("rotated-refresh-1");
    expect(stored?.data.accessToken).toMatch(/^ey/u);
  });

  // Verifies: SEC-OIDC-16.01
  it("answers API requests with a retryable 503 while the store is down", async () => {
    const app = await replica();
    const cookie = await signIn(sessions);
    sessions.failing = true;

    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(response.statusCode).toBe(503);
    expect(response.json()).toEqual({ error: "session_store_unavailable" });
    expect(response.headers["retry-after"]).toBe("5");
    expect(response.headers["cache-control"]).toBe("no-store");
    expect(setCookieFor(response, "hypershell_session")).toBeUndefined();
    expect(apiAuthorizations).toHaveLength(0);
  });

  // Verifies: SEC-OIDC-16.02
  it("never redirects to the identity provider while the store is down", async () => {
    const app = await replica();
    const cookie = await signIn(sessions);
    sessions.failing = true;

    const session = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/auth/session",
    });
    expect(session.statusCode).toBe(503);
    expect(session.json()).toEqual({ error: "session_store_unavailable" });

    const navigation = await app.inject({
      headers: { accept: "text/html", cookie },
      method: "GET",
      url: "/gateways",
    });
    expect(navigation.statusCode).toBe(503);
    expect(navigation.headers.location).toBeUndefined();
    expect(navigation.body).toContain("Service temporarily unavailable");

    sessions.failing = false;
    const start = await app.inject({ method: "GET", url: "/auth/login" });
    sessions.failing = true;
    const location = start.headers.location;
    if (typeof location !== "string") {
      throw new Error("Expected login redirect");
    }
    const authorize = new URL(location);
    idp.nonce = authorize.searchParams.get("nonce") ?? "";
    const callback = await app.inject({
      headers: {
        cookie: cookiePair(setCookieFor(start, "hypershell_login")),
      },
      method: "GET",
      url: `/auth/callback?code=test-code&state=${authorize.searchParams.get("state") ?? ""}`,
    });
    expect(callback.statusCode).toBe(503);
    expect(callback.headers.location).toBeUndefined();
    expect(callback.body).toContain('href="/auth/login"');
    expect(setCookieFor(callback, "hypershell_session")).toBeUndefined();
  });

  // Verifies: WEB-UDOC-03, SEC-OIDC-16.02
  it("serves a docs document as signed out while the store is down", async () => {
    const app = await replica();
    const cookie = await signIn(sessions);
    sessions.failing = true;

    for (const url of [
      "/docs",
      "/docs/",
      "/docs/refusals/resource-limits?policy=sandbox-cpu-limit",
    ]) {
      const page = await app.inject({
        headers: { accept: "text/html", cookie },
        method: "GET",
        url,
      });
      expect(page.statusCode, url).toBe(200);
      expect(page.headers.location, url).toBeUndefined();
      expect(page.body, url).toContain("<main>App</main>");
      expect(setCookieFor(page, "hypershell_session"), url).toBeUndefined();
    }

    const get = await app.inject({
      headers: { accept: "text/html", cookie },
      method: "GET",
      url: "/docs/refusals/resource-limits",
    });
    const head = await app.inject({
      headers: { accept: "text/html", cookie },
      method: "HEAD",
      url: "/docs/refusals/resource-limits",
    });
    expect(head.statusCode).toBe(200);
    expect(head.headers.location).toBeUndefined();
    expect(head.headers["content-type"]).toBe(get.headers["content-type"]);
    // The Node HTTP server drops a HEAD body; inject does not, so compare the
    // headers a client sees.
    expect(head.headers["content-length"]).toBe(get.headers["content-length"]);
    expect(setCookieFor(head, "hypershell_session")).toBeUndefined();

    const manifest = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/manifest.webmanifest",
    });
    expect(manifest.statusCode).toBe(200);
    expect(manifest.json()).toEqual({
      display: "standalone",
      name: "HyperShell",
    });

    // Every other route keeps the retryable unavailable answer.
    const gateways = await app.inject({
      headers: { accept: "text/html", cookie },
      method: "GET",
      url: "/gateways",
    });
    expect(gateways.statusCode).toBe(503);
    expect(gateways.body).toContain("Service temporarily unavailable");
    for (const url of ["/docsx", "/docs/../gateways", "/docs/unknown-page"]) {
      const lookalike = await app.inject({
        headers: { accept: "text/html", cookie },
        method: "GET",
        url,
      });
      expect(lookalike.statusCode, url).toBe(503);
    }
    const api = await app.inject({
      headers: {
        cookie,
        referer: "http://127.0.0.1:8080/docs/runbooks/github-jira",
      },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(api.statusCode).toBe(503);
    expect(api.json()).toEqual({ error: "session_store_unavailable" });
  });

  // Verifies: SEC-OIDC-16.03
  it("keeps the session through a store outage", async () => {
    const app = await replica();
    const cookie = await signIn(sessions);
    sessions.failing = true;
    await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    sessions.failing = false;

    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(response.statusCode).toBe(200);
  });

  // Verifies: SEC-OIDC-16.04
  it("reports the store in readiness but not in liveness", async () => {
    const app = await replica();
    await new Promise((resolve) => setTimeout(resolve, 10));
    const ready = await app.inject({ method: "GET", url: "/health/ready" });
    expect(ready.statusCode).toBe(200);

    sessions.failing = true;
    const notReady = await app.inject({ method: "GET", url: "/health/ready" });
    expect(notReady.statusCode).toBe(503);
    expect(notReady.json()).toEqual({
      reason: "session-store-unavailable",
      status: "not-ready",
    });
    const live = await app.inject({ method: "GET", url: "/health/live" });
    expect(live.statusCode).toBe(200);
  });

  it("logs out with the stored ID token even after the store fails", async () => {
    const app = await replica();
    const cookie = await signIn(sessions, { idToken: "stored-id-token" });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/auth/logout",
    });
    expect(response.headers.location).toContain(
      "id_token_hint=stored-id-token",
    );
    expect(sessions.rows.size).toBe(0);

    const other = await signIn(sessions);
    sessions.failing = true;
    const failed = await app.inject({
      headers: { cookie: other },
      method: "GET",
      url: "/auth/logout",
    });
    expect(failed.statusCode).toBe(302);
    expect(failed.headers.location).toContain("/end-session");
    expect(setCookieFor(failed, "hypershell_session")).toContain("Max-Age=0");
  });

  // Verifies: SEC-OIDC-17.01, SEC-OIDC-17.02
  it("signs in a user with 63 memberships and forwards the complete claim", async () => {
    idp.groups = 63;
    const app = await replica();
    const { callback } = await login(app);
    expect(callback.statusCode).toBe(302);
    const cookie = cookiePair(setCookieFor(callback, "hypershell_session"));

    const session = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/auth/session",
    });
    expect(session.json()).toMatchObject({ authenticated: true });

    await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    const forwarded = (apiAuthorizations[0] ?? "").replace(/^Bearer /u, "");
    expect(decodeJwt(forwarded).memberOf).toEqual(memberships(63));
  });

  // Verifies: SEC-OIDC-17.03
  it("refreshes and logs out a user with large tokens", async () => {
    idp.groups = 63;
    const app = await replica();
    const { callback } = await login(app);
    const cookie = cookiePair(setCookieFor(callback, "hypershell_session"));
    for (const row of sessions.rows.values()) {
      const store = createSessionStore({
        exchange: () => Promise.reject(new Error("unused")),
        repository: sessions,
        sessionSecret: Buffer.from(testSessionSecret, "hex"),
        sessionTtlSeconds: 600,
      });
      const current = await store.get(
        cookie.slice("hypershell_session=".length),
      );
      expect(row.data.length).toBeGreaterThan(4096);
      expect(current?.data.refreshToken).toBe("initial-refresh");
    }
    // Force the access token into the skew window.
    const id = cookie.slice("hypershell_session=".length);
    const store = createSessionStore({
      exchange: () => Promise.reject(new Error("unused")),
      repository: sessions,
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
      sessionTtlSeconds: 600,
    });
    const stored = await store.get(id);
    if (stored === undefined) {
      throw new Error("Expected stored session");
    }
    await store.delete(id);
    const expiring = await signIn(sessions, {
      ...stored.data,
      expiresAt: Math.floor(Date.now() / 1000) - 1,
    });

    const refreshed = await app.inject({
      headers: { cookie: expiring },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(refreshed.statusCode).toBe(200);
    expect(idp.refreshCalls).toBe(1);
    const after = await store.get(expiring.slice("hypershell_session=".length));
    expect(after?.data.refreshToken).toBe("rotated-refresh-1");

    const logout = await app.inject({
      headers: { cookie: expiring },
      method: "GET",
      url: "/auth/logout",
    });
    expect(logout.headers.location).toContain("id_token_hint=");
    expect(sessions.rows.size).toBe(0);
  });

  // Verifies: SEC-OIDC-17.04
  it("keeps the session cookie the same length for 0, 63, and 500 groups", async () => {
    const app = await replica();
    const lengths: number[] = [];
    for (const groups of [0, 63, 500]) {
      idp.groups = groups;
      const { callback } = await login(app);
      expect(callback.statusCode).toBe(302);
      const entry = setCookieFor(callback, "hypershell_session") ?? "";
      lengths.push(entry.length);
    }
    expect(new Set(lengths).size).toBe(1);
    expect(lengths[0]).toBeGreaterThan(0);
    expect(lengths[0]).toBeLessThan(256);
  });

  // Verifies: SEC-OIDT-01.01
  it("expires legacy cookies on a navigation that has no session", async () => {
    const app = await replica();
    const response = await app.inject({
      headers: { cookie: "session=legacy-identity; session_tok=legacy-tokens" },
      method: "GET",
      url: "/gateways/gw-1",
    });
    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe(
      "/auth/login?return_to=%2Fgateways%2Fgw-1",
    );
    for (const name of ["session", "session_tok"]) {
      const entry = setCookieFor(response, name) ?? "";
      expect(entry).toMatch(new RegExp(`^${name}=;`, "u"));
      expect(entry).toContain("Max-Age=0");
      expect(entry).toContain("Path=/");
      expect(entry).toContain("HttpOnly");
      expect(entry).toContain("Secure");
      expect(entry).toContain("SameSite=Lax");
    }
  });

  // Verifies: SEC-OIDT-01.02
  it("signals re-authentication for an API request with only legacy cookies", async () => {
    const app = await replica();
    const response = await app.inject({
      headers: { cookie: "session=legacy-identity; session_tok=legacy-tokens" },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(response.statusCode).toBe(401);
    expect(response.json()).toMatchObject({ error: "reauth_required" });
    expect(setCookieFor(response, "session")).toContain("Max-Age=0");
    expect(setCookieFor(response, "session_tok")).toContain("Max-Age=0");
    expect(apiAuthorizations).toHaveLength(0);
  });

  // Verifies: SEC-OIDT-01.03
  it("serves the current session and expires a leftover legacy cookie", async () => {
    const app = await replica();
    const cookie = await signIn(sessions);
    const response = await app.inject({
      headers: { cookie: `${cookie}; session_tok=legacy-tokens` },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(response.statusCode).toBe(200);
    expect(apiAuthorizations[0]).toBe("Bearer test-access-token");
    expect(setCookieFor(response, "session_tok")).toContain("Max-Age=0");
  });
});
