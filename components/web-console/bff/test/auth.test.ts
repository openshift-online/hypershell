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
import { loadConfig, type ServerConfig } from "../src/config.js";
import {
  createMemorySessionRepository,
  type MemorySessionRepository,
  signIn,
} from "./session-fixture.js";

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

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

function setCookieEntry(
  response: { headers: Record<string, unknown> },
  name: string,
): string {
  const raw = response.headers["set-cookie"];
  const entries: unknown[] = Array.isArray(raw) ? raw : [raw];
  for (const entry of entries) {
    if (typeof entry !== "string") continue;
    if (entry.startsWith(`${name}=`)) {
      return entry;
    }
  }
  return "";
}

/** The `hypershell_session=<id>` pair a response set, or "". */
function sessionCookie(response: { headers: Record<string, unknown> }): string {
  return setCookieEntry(response, "hypershell_session").split(";")[0] ?? "";
}

/** The `hypershell_login=<sealed>` pair a response set, or "". */
function loginCookie(response: { headers: Record<string, unknown> }): string {
  return setCookieEntry(response, "hypershell_login").split(";")[0] ?? "";
}

const testSessionSecret =
  "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

// ---------------------------------------------------------------------------
// Mock OIDC provider
// ---------------------------------------------------------------------------

interface OidcContext {
  brokerStatus: number;
  githubLinked: boolean;
  githubOrgs: string[];
  nonce: string;
  port: number;
}

function createOidcServer(ctx: OidcContext): Server {
  return createServer((req: IncomingMessage, res: ServerResponse) => {
    const origin = `http://127.0.0.1:${String(ctx.port)}`;
    const url = new URL(req.url ?? "/", origin);

    if (url.pathname === "/.well-known/openid-configuration") {
      res.setHeader("content-type", "application/json");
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
      res.setHeader("content-type", "application/json");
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

        // A designated bad refresh token is rejected so the terminal
        // re-authentication path can be exercised.
        if (isRefresh && params.get("refresh_token") === "bad-refresh") {
          res.statusCode = 400;
          res.setHeader("content-type", "application/json");
          res.end(JSON.stringify({ error: "invalid_grant" }));
          return;
        }

        const idToken = createJwt({
          aud: "test-client",
          email: "test@example.com",
          exp: Math.floor(Date.now() / 1000) + 3600,
          iat: Math.floor(Date.now() / 1000),
          iss: origin,
          name: "Test User",
          nonce: ctx.nonce,
          preferred_username: "testuser",
          roles: ctx.githubLinked
            ? ["admin", "viewer", "github-identity"]
            : ["admin", "viewer"],
          sub: "user-123",
        });

        res.setHeader("content-type", "application/json");
        res.end(
          JSON.stringify({
            access_token: isRefresh
              ? "refreshed-access-token"
              : "test-access-token",
            expires_in: 3600,
            id_token: idToken,
            refresh_token: isRefresh
              ? "rotated-refresh-token"
              : "test-refresh-token",
            token_type: "Bearer",
          }),
        );
      });
      return;
    }

    if (url.pathname === "/broker/github/token") {
      res.statusCode = ctx.brokerStatus;
      if (res.statusCode !== 200) {
        res.end("broker error");
        return;
      }
      res.setHeader("content-type", "application/json");
      res.end(JSON.stringify({ access_token: "gho-test-token" }));
      return;
    }

    if (url.pathname === "/user/orgs") {
      res.setHeader("content-type", "application/json");
      res.end(JSON.stringify(ctx.githubOrgs.map((login) => ({ login }))));
      return;
    }

    if (
      url.pathname.startsWith("/orgs/") &&
      url.pathname.includes("/public_members/")
    ) {
      res.statusCode = 404;
      res.end();
      return;
    }

    if (url.pathname.startsWith("/user/memberships/orgs/")) {
      res.statusCode = 404;
      res.end();
      return;
    }

    res.statusCode = 404;
    res.end();
  });
}

// ---------------------------------------------------------------------------
// Configuration validation
// ---------------------------------------------------------------------------

describe("OIDC configuration validation", () => {
  // Verifies: WEB-USE-03.04
  it("rejects partial OIDC config when OIDC_CLIENT_ID is missing", () => {
    expect(() =>
      loadConfig({
        OIDC_ISSUER: "https://idp.example.com",
        SESSION_SECRET: testSessionSecret,
      }),
    ).toThrow(/OIDC_CLIENT_ID is required when OIDC_ISSUER is set/u);
  });

  // Verifies: WEB-USE-03.04
  it("rejects partial OIDC config when SESSION_SECRET is missing", () => {
    expect(() =>
      loadConfig({
        OIDC_CLIENT_ID: "my-client",
        OIDC_ISSUER: "https://idp.example.com",
      }),
    ).toThrow(/SESSION_SECRET is required when OIDC_ISSUER is set/u);
  });

  // Verifies: WEB-USE-03.04
  it("reports both missing fields when OIDC is partially configured", () => {
    expect(() =>
      loadConfig({ OIDC_ISSUER: "https://idp.example.com" }),
    ).toThrow(/OIDC_CLIENT_ID.*SESSION_SECRET|SESSION_SECRET.*OIDC_CLIENT_ID/u);
  });

  async function sessionDatabaseDir(
    files: Record<string, string> = {},
  ): Promise<string> {
    const directory = await mkdtemp(path.join(tmpdir(), "session-database-"));
    const contents: Record<string, string> = {
      dbname: "hypershell_console_sessions",
      host: "postgres.example.svc",
      password: "not-a-real-password",
      port: "5432",
      sslrootcert:
        "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n",
      user: "hypershell_console_sessions",
      ...files,
    };
    for (const [name, value] of Object.entries(contents)) {
      if (value !== "") {
        await writeFile(path.join(directory, name), value);
      }
    }
    return directory;
  }

  it("accepts a complete OIDC configuration", async () => {
    const directory = await sessionDatabaseDir({ sslmode: "verify-full\n" });
    const config = loadConfig({
      OIDC_CLIENT_ID: "my-client",
      OIDC_ISSUER: "https://idp.example.com",
      SESSION_DATABASE_DIR: directory,
      SESSION_SECRET: testSessionSecret,
    });
    expect(config.oidcIssuer).toBe("https://idp.example.com");
    expect(config.oidcClientId).toBe("my-client");
    expect(config.sessionSecret).toBeInstanceOf(Buffer);
    expect(config.sessionSecret?.length).toBe(32);
    expect(config.sessionTtlSeconds).toBe(28_800);
    expect(config.githubOrgGate).toBeUndefined();
    expect(config.githubApiOrigin).toBe("https://api.github.com");
    expect(config.sessionDatabase).toMatchObject({
      database: "hypershell_console_sessions",
      host: "postgres.example.svc",
      port: 5432,
      user: "hypershell_console_sessions",
    });
    await rm(directory, { force: true, recursive: true });
  });

  // Verifies: SEC-OIDC-13.05
  it("fails startup naming the missing sslrootcert file", async () => {
    const directory = await sessionDatabaseDir({ sslrootcert: "" });
    expect(() =>
      loadConfig({
        OIDC_CLIENT_ID: "my-client",
        OIDC_ISSUER: "https://idp.example.com",
        SESSION_DATABASE_DIR: directory,
        SESSION_SECRET: testSessionSecret,
      }),
    ).toThrow(path.join(directory, "sslrootcert"));
    await rm(directory, { force: true, recursive: true });
  });

  // Verifies: SEC-OIDC-13.05
  it("fails startup naming the sslmode file when it is not verify-full", async () => {
    const directory = await sessionDatabaseDir({ sslmode: "require" });
    expect(() =>
      loadConfig({
        OIDC_CLIENT_ID: "my-client",
        OIDC_ISSUER: "https://idp.example.com",
        SESSION_DATABASE_DIR: directory,
        SESSION_SECRET: testSessionSecret,
      }),
    ).toThrow(path.join(directory, "sslmode"));
    await rm(directory, { force: true, recursive: true });
  });

  it("does not read the session database directory in no-auth mode", () => {
    const config = loadConfig({
      SESSION_DATABASE_DIR: "/nonexistent/session-database",
    });
    expect(config.sessionDatabase).toBeUndefined();
  });

  it("accepts configuration without any OIDC settings", () => {
    const config = loadConfig({});
    expect(config.oidcIssuer).toBeUndefined();
    expect(config.sessionSecret).toBeUndefined();
    expect(config.githubOrgGate).toBeUndefined();
  });

  it("treats a blank GITHUB_ORG_GATE as unset so Kind stays ungated", () => {
    const config = loadConfig({ GITHUB_ORG_GATE: "  " });
    expect(config.githubOrgGate).toBeUndefined();
  });

  it("loads the GitHub org gate and allowlist", () => {
    const config = loadConfig({
      GITHUB_ORG_GATE: "openshift-online",
      GITHUB_USERNAME_ALLOWLIST: "alice,bob",
    });
    expect(config.githubOrgGate).toBe("openshift-online");
    expect(config.githubUsernameAllowlist).toBe("alice,bob");
  });
});

// ---------------------------------------------------------------------------
// Auth behaviour (OIDC enabled)
// ---------------------------------------------------------------------------

describe("web-console BFF with OIDC enabled", () => {
  let app: FastifyInstance;
  let sessions: MemorySessionRepository;
  let apiServer: Server;
  let oidcServer: Server;
  let staticRoot: string;
  let apiRequests: {
    body: string;
    headers: Record<string, string | string[] | undefined>;
    method: string | undefined;
    url: string | undefined;
  }[];
  const oidcCtx: OidcContext = {
    brokerStatus: 200,
    githubLinked: false,
    githubOrgs: ["openshift-online"],
    nonce: "",
    port: 0,
  };

  beforeEach(async () => {
    apiRequests = [];
    oidcCtx.brokerStatus = 200;
    oidcCtx.githubLinked = false;
    oidcCtx.githubOrgs = ["openshift-online"];
    oidcCtx.nonce = "";

    // --- mock upstream API ---
    apiServer = createServer(
      (request: IncomingMessage, response: ServerResponse) => {
        const chunks: Buffer[] = [];
        request.on("data", (chunk: Buffer) => chunks.push(chunk));
        request.on("end", () => {
          // The BFF probes the API metadata endpoint once at startup for the
          // version relay; it is not part of the request contract under test.
          if (request.url === "/api/hypershell") {
            response.setHeader("content-type", "application/json");
            response.end(
              '{"id":"hypershell","kind":"API","version":"test-sha","build_time":"2026-01-01T00:00:00Z"}',
            );
            return;
          }
          apiRequests.push({
            body: Buffer.concat(chunks).toString("utf8"),
            headers: request.headers,
            method: request.method,
            url: request.url,
          });
          // Simulate an upstream that rejects a stale access token so the BFF
          // reactive-refresh path can be exercised.
          if (request.headers.authorization === "Bearer stale-access-token") {
            response.setHeader("content-type", "application/json");
            response.statusCode = 401;
            response.end('{"error":"invalid_token"}');
            return;
          }
          response.setHeader("content-type", "application/json; charset=utf-8");
          response.statusCode = 200;
          response.end('{"kind":"GatewayList","items":[],"page":1,"total":0}');
        });
      },
    );
    await new Promise<void>((r) => {
      apiServer.listen(0, "127.0.0.1", r);
    });
    const apiAddr = apiServer.address();
    if (apiAddr === null || typeof apiAddr === "string") {
      throw new Error("Expected TCP address for API server");
    }

    // --- mock OIDC provider (must start before buildApp) ---
    oidcServer = createOidcServer(oidcCtx);
    await new Promise<void>((r) => {
      oidcServer.listen(0, "127.0.0.1", r);
    });
    const oidcAddr = oidcServer.address();
    if (oidcAddr === null || typeof oidcAddr === "string") {
      throw new Error("Expected TCP address for OIDC server");
    }
    oidcCtx.port = oidcAddr.port;

    // --- static assets ---
    staticRoot = await mkdtemp(path.join(tmpdir(), "hypershell-web-console-"));
    await mkdir(path.join(staticRoot, "assets"));
    await writeFile(
      path.join(staticRoot, "index.html"),
      "<!doctype html><html><body><script>globalThis.ready = true;</script><main>App</main></body></html>",
    );
    await writeFile(
      path.join(staticRoot, "assets", "app-deadbeef.js"),
      'console.log("asset");',
    );
    await writeFile(
      path.join(staticRoot, "manifest.webmanifest"),
      '{"name":"HyperShell","display":"standalone","start_url":"/","scope":"/"}',
    );
    await writeFile(
      path.join(staticRoot, "assets", "hsctl-worker-Ab12_c-D.js"),
      'importScripts("/assets/wasm_exec-1234abcd.js");',
    );

    // --- build app ---
    const config: ServerConfig = {
      apiOrigin: `http://127.0.0.1:${String(apiAddr.port)}`,
      apiTimeoutMs: 5000,
      host: "127.0.0.1",
      logLevel: "silent",
      nodeEnv: "test",
      oidcClientId: "test-client",
      oidcIssuer: `http://127.0.0.1:${String(oidcCtx.port)}`,
      oidcRedirectUri: `http://127.0.0.1:8080/auth/callback`,
      port: 8080,
      prometheusQueryTimeoutMs: 10_000,
      prometheusUrl: "http://127.0.0.1:9090",
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
      sessionTtlSeconds: 28_800,
      staticRoot,
      webVersion: "unknown",
      webBuildTime: "unknown",
    };
    sessions = createMemorySessionRepository();
    app = await buildApp(config, undefined, undefined, sessions);
  });

  afterEach(async () => {
    await app.close();
    await new Promise<void>((resolve, reject) => {
      apiServer.close((e) => {
        if (e) {
          reject(e);
        } else {
          resolve();
        }
      });
    });
    await new Promise<void>((resolve, reject) => {
      oidcServer.close((e) => {
        if (e) {
          reject(e);
        } else {
          resolve();
        }
      });
    });
    await rm(staticRoot, { force: true, recursive: true });
  });

  // --- helper: store an auth session and return its cookie ---
  function authenticateSession(
    roles: readonly string[] = ["admin", "viewer"],
  ): Promise<string> {
    return signIn(sessions, { roles: [...roles] });
  }

  // --- helper: store a session with controllable tokens ---
  function makeCookies(overrides?: {
    accessToken?: string;
    expiresInSeconds?: number;
    idToken?: string;
    refreshToken?: string;
  }): Promise<string> {
    const now = Math.floor(Date.now() / 1000);
    return signIn(sessions, {
      accessToken: overrides?.accessToken ?? "test-access-token",
      expiresAt: now + (overrides?.expiresInSeconds ?? 3600),
      idToken: overrides?.idToken,
      refreshToken: overrides?.refreshToken,
    });
  }

  // -----------------------------------------------------------------------
  // Auth endpoints
  // -----------------------------------------------------------------------

  // Verifies: SEC-OIDC-03.01
  it("redirects /auth/login to the IdP authorization endpoint with PKCE", async () => {
    const response = await app.inject({ method: "GET", url: "/auth/login" });

    expect(response.statusCode).toBe(302);
    const locationHeader = response.headers.location;
    if (typeof locationHeader !== "string") {
      throw new Error("Expected location header to be a string");
    }
    const location = new URL(locationHeader);
    expect(location.pathname).toBe("/authorize");
    expect(location.searchParams.get("client_id")).toBe("test-client");
    expect(location.searchParams.get("response_type")).toBe("code");
    expect(location.searchParams.get("scope")).toBe("openid profile email");
    expect(location.searchParams.get("code_challenge_method")).toBe("S256");
    expect(location.searchParams.get("code_challenge")).toBeTruthy();
    expect(location.searchParams.get("state")).toBeTruthy();
    expect(location.searchParams.get("nonce")).toBeTruthy();
    expect(location.searchParams.get("redirect_uri")).toBe(
      "http://127.0.0.1:8080/auth/callback",
    );

    // A session cookie must be set for the callback to verify state/nonce
    expect(loginCookie(response)).toContain("hypershell_login=");
  });

  // Verifies: SEC-OIDC-03.02
  it("exchanges code for tokens on /auth/callback and redirects to /", async () => {
    // Step 1: start the login to capture state, nonce, and login cookie
    const login = await app.inject({ method: "GET", url: "/auth/login" });
    if (typeof login.headers.location !== "string") {
      throw new Error("Expected location header");
    }
    const redirectUrl = new URL(login.headers.location);
    const state = redirectUrl.searchParams.get("state");
    const nonce = redirectUrl.searchParams.get("nonce");
    if (!state || !nonce) {
      throw new Error("Expected state and nonce in redirect URL");
    }

    // Tell the mock token endpoint which nonce to embed in the id_token
    oidcCtx.nonce = nonce;

    // Step 2: simulate the IdP redirect back to /auth/callback
    const callback = await app.inject({
      headers: { cookie: loginCookie(login) },
      method: "GET",
      url: `/auth/callback?code=test-code&state=${state}`,
    });

    expect(callback.statusCode).toBe(302);
    expect(callback.headers.location).toBe("/");

    // Step 3: verify the auth session contains user data
    const session = await app.inject({
      headers: { cookie: sessionCookie(callback) },
      method: "GET",
      url: "/auth/session",
    });
    const body: Record<string, unknown> = session.json();
    expect(body.authenticated).toBe(true);
    expect(body).toHaveProperty("user");
    const user = body.user as Record<string, unknown>;
    expect(user.sub).toBe("user-123");
    expect(user.preferred_username).toBe("testuser");
    expect(user.email).toBe("test@example.com");
    expect(user.name).toBe("Test User");
    expect(body.roles).toEqual(["admin", "viewer"]);
    expect(body.expires_at).toEqual(expect.any(Number));
  });

  it("returns 400 on /auth/callback without a prior login session", async () => {
    const response = await app.inject({
      method: "GET",
      url: "/auth/callback?code=abc&state=xyz",
    });

    expect(response.statusCode).toBe(400);
    expect(response.json()).toMatchObject({ statusCode: 400 });
  });

  // Verifies: SEC-OIDC-05.02
  it("returns authenticated: false from /auth/session without a cookie", async () => {
    const response = await app.inject({
      method: "GET",
      url: "/auth/session",
    });

    expect(response.statusCode).toBe(200);
    expect(response.json()).toEqual({ authenticated: false });
    expect(response.headers["cache-control"]).toBe("no-store");
  });

  it("returns session data from /auth/session with a valid cookie", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/auth/session",
    });

    const body: Record<string, unknown> = response.json();
    expect(body.authenticated).toBe(true);
    expect((body.user as Record<string, unknown>).sub).toBe("user-123");
    expect(body.roles).toEqual(["admin", "viewer"]);
  });

  it("clears session and redirects on /auth/logout", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/auth/logout",
    });

    expect(response.statusCode).toBe(302);
    // Should redirect to the IdP end_session_endpoint
    if (typeof response.headers.location !== "string") {
      throw new Error("Expected location header");
    }
    const location = new URL(response.headers.location);
    expect(location.pathname).toBe("/end-session");

    // Session should be cleared: /auth/session returns unauthenticated
    const session = await app.inject({
      headers: { cookie: sessionCookie(response) },
      method: "GET",
      url: "/auth/session",
    });
    expect(session.json()).toEqual({ authenticated: false });
  });

  it("redirects /auth/logout to IdP end_session_endpoint without id_token_hint", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      idToken: undefined,
    });

    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/auth/logout",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBeDefined();
    expect(response.headers.location).toContain("/end-session");
    expect(response.headers.location).not.toContain("id_token_hint");
  });

  it("includes id_token_hint on logout when an ID token is stored", async () => {
    const cookie = await makeCookies({ idToken: "stored-id-token" });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/auth/logout",
    });

    expect(response.statusCode).toBe(302);
    if (typeof response.headers.location !== "string") {
      throw new Error("Expected location header");
    }
    expect(response.headers.location).toContain("/end-session");
    expect(response.headers.location).toContain(
      "id_token_hint=stored-id-token",
    );
  });

  // Verifies: SEC-OIDC-08.03
  it("returns to a safe return_to path after callback", async () => {
    const login = await app.inject({
      method: "GET",
      url: "/auth/login?return_to=%2Fgateways%2Fgw-1",
    });
    if (typeof login.headers.location !== "string") {
      throw new Error("Expected location header");
    }
    const redirectUrl = new URL(login.headers.location);
    const state = redirectUrl.searchParams.get("state");
    const nonce = redirectUrl.searchParams.get("nonce");
    if (!state || !nonce) {
      throw new Error("Expected state and nonce in redirect URL");
    }
    oidcCtx.nonce = nonce;

    const callback = await app.inject({
      headers: { cookie: loginCookie(login) },
      method: "GET",
      url: `/auth/callback?code=test-code&state=${state}`,
    });

    expect(callback.statusCode).toBe(302);
    expect(callback.headers.location).toBe("/gateways/gw-1");
  });

  // Verifies: SEC-OIDC-08.04
  it("ignores an unsafe return_to and redirects to /", async () => {
    const login = await app.inject({
      method: "GET",
      url: "/auth/login?return_to=https%3A%2F%2Fevil.example.com%2F",
    });
    if (typeof login.headers.location !== "string") {
      throw new Error("Expected location header");
    }
    const redirectUrl = new URL(login.headers.location);
    const state = redirectUrl.searchParams.get("state");
    const nonce = redirectUrl.searchParams.get("nonce");
    if (!state || !nonce) {
      throw new Error("Expected state and nonce in redirect URL");
    }
    oidcCtx.nonce = nonce;

    const callback = await app.inject({
      headers: { cookie: loginCookie(login) },
      method: "GET",
      url: `/auth/callback?code=test-code&state=${state}`,
    });

    expect(callback.statusCode).toBe(302);
    expect(callback.headers.location).toBe("/");
  });

  // -----------------------------------------------------------------------
  // CSRF protection
  // -----------------------------------------------------------------------

  // Verifies: SEC-OIDC-04.03
  it("allows dashboard administrators to read the homepage platform overview", async () => {
    const cookie = await authenticateSession(["platform:admin"]);
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/homepage/platform-overview",
    });

    expect(response.statusCode).toBe(200);
    expect(response.json()).toMatchObject({
      gatewayStatuses: {
        available: true,
        total: 0,
      },
      sandboxStatuses: { available: false },
    });
  });

  it("rejects non-administrators from the homepage platform overview", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/homepage/platform-overview",
    });

    expect(response.statusCode).toBe(403);
    expect(response.json()).toEqual({
      error: "Forbidden",
      statusCode: 403,
    });
    expect(apiRequests).toHaveLength(0);
  });

  it("rejects cross-origin POST requests with 403", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: {
        cookie,
        "content-type": "application/json",
        host: "app.example.com",
        origin: "https://evil.example.com",
      },
      method: "POST",
      payload: { name: "test" },
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(403);
    expect(response.json()).toMatchObject({ statusCode: 403 });
    expect(apiRequests).toHaveLength(0);
  });

  it("allows same-origin POST requests", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: {
        cookie,
        "content-type": "application/json",
        host: "localhost",
        origin: "http://localhost",
      },
      method: "POST",
      payload: { name: "test" },
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).not.toBe(403);
    expect(apiRequests).toHaveLength(1);
  });

  it("allows mutating requests without an Origin header", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: {
        cookie,
        "content-type": "application/json",
      },
      method: "POST",
      payload: { name: "test" },
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).not.toBe(403);
    expect(apiRequests).toHaveLength(1);
  });

  it("allows a same-origin request that the browser reports via Sec-Fetch-Site even when Origin is null", async () => {
    // Firefox sends `Origin: null` on same-origin beacons under this app's
    // no-referrer policy; Sec-Fetch-Site: same-origin proves it is not a
    // cross-site request, so the telemetry beacon must be accepted.
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: {
        cookie,
        "content-type": "application/json",
        host: "console.hypershell.localhost",
        origin: "null",
        "sec-fetch-site": "same-origin",
      },
      method: "POST",
      payload: { name: "test" },
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).not.toBe(403);
    expect(apiRequests).toHaveLength(1);
  });

  // Verifies: SEC-OIDC-04.03
  it("rejects a cross-site request reported via Sec-Fetch-Site", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: {
        cookie,
        "content-type": "application/json",
        host: "console.hypershell.localhost",
        origin: "https://evil.example.com",
        "sec-fetch-site": "cross-site",
      },
      method: "POST",
      payload: { name: "test" },
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(403);
    expect(response.json()).toMatchObject({ statusCode: 403 });
    expect(apiRequests).toHaveLength(0);
  });

  // -----------------------------------------------------------------------
  // Proxy auth header injection
  // -----------------------------------------------------------------------

  // Verifies: SEC-OIDC-03.03
  it("injects Bearer token into upstream API requests from session", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(200);
    expect(apiRequests).toHaveLength(1);
    expect(apiRequests[0]?.headers.authorization).toBe(
      "Bearer test-access-token",
    );
  });

  // Verifies: SEC-OIDC-08.02
  it("signals re-authentication for unauthenticated API requests", async () => {
    const response = await app.inject({
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(401);
    expect(response.json()).toMatchObject({
      error: "reauth_required",
      login_url: "/auth/login",
    });
    expect(response.headers["www-authenticate"]).toContain("invalid_token");
    expect(apiRequests).toHaveLength(0);
  });

  // Verifies: SEC-OIDC-07.01
  it("refreshes an expired access token before proxying", async () => {
    const cookie = await makeCookies({
      expiresInSeconds: -10,
      refreshToken: "test-refresh-token",
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(200);
    expect(apiRequests).toHaveLength(1);
    expect(apiRequests[0]?.headers.authorization).toBe(
      "Bearer refreshed-access-token",
    );
  });

  // Verifies: SEC-OIDC-07.02
  it("refreshes and retries once when the upstream rejects a valid-looking token", async () => {
    const cookie = await makeCookies({
      accessToken: "stale-access-token",
      refreshToken: "test-refresh-token",
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(200);
    expect(apiRequests).toHaveLength(2);
    expect(apiRequests[0]?.headers.authorization).toBe(
      "Bearer stale-access-token",
    );
    expect(apiRequests[1]?.headers.authorization).toBe(
      "Bearer refreshed-access-token",
    );
  });

  // Verifies: SEC-OIDC-08.02
  it("signals re-authentication when an expired session has no refresh token", async () => {
    const cookie = await makeCookies({ expiresInSeconds: -10 });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(401);
    expect(response.json()).toMatchObject({ error: "reauth_required" });
    expect(apiRequests).toHaveLength(0);
  });

  // Verifies: SEC-OIDC-08.02
  it("signals re-authentication when the refresh token is rejected", async () => {
    const cookie = await makeCookies({
      expiresInSeconds: -10,
      refreshToken: "bad-refresh",
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(401);
    expect(response.json()).toMatchObject({ error: "reauth_required" });
    expect(apiRequests).toHaveLength(0);
  });

  // -----------------------------------------------------------------------
  // Auth enforcement
  // -----------------------------------------------------------------------

  it("redirects unauthenticated GETs to application routes to /auth/login", async () => {
    for (const route of [
      "/",
      "/dashboard",
      "/dashboard/provisioning",
      "/dashboard/inventory",
      "/dashboard/reliability",
      "/metrics",
      "/gateways/new",
      "/gateways/gw-1",
    ]) {
      const response = await app.inject({ method: "GET", url: route });
      expect(response.statusCode, route).toBe(302);
      // SEC-OIDC-08.01: the current route is preserved as return_to.
      expect(response.headers.location, route).toBe(
        route === "/"
          ? "/auth/login"
          : `/auth/login?return_to=${encodeURIComponent(route)}`,
      );
    }
  });

  // -----------------------------------------------------------------------
  // Public docs navigation (WEB-UDOC-02, WEB-UDOC-13) and the web app
  // manifest (WEB-TERM-11)
  // -----------------------------------------------------------------------

  // Verifies: WEB-UDOC-01.01, WEB-UDOC-02, WEB-UDOC-13.01
  it("serves every docs route without a session while /gateways and /api stay protected", async () => {
    const signedIn = await app.inject({
      headers: { cookie: await authenticateSession() },
      method: "GET",
      url: "/docs",
    });
    for (const route of [
      "/docs",
      "/docs/",
      "/docs/runbooks/github-jira",
      "/docs/runbooks/gitlab-jira",
      "/docs/cli/install-hsctl",
      "/docs/refusals/resource-limits",
      "/docs/services/authentication",
    ]) {
      const response = await app.inject({ method: "GET", url: route });
      expect(response.statusCode, route).toBe(200);
      expect(response.headers["content-type"], route).toContain("text/html");
      expect(response.headers["cache-control"], route).toBe("no-store");
      // The document is identical for signed-in and signed-out readers.
      expect(response.body, route).toBe(signedIn.body);
    }

    const gateways = await app.inject({ method: "GET", url: "/gateways" });
    expect(gateways.statusCode).toBe(302);
    expect(gateways.headers.location).toBe("/auth/login?return_to=%2Fgateways");

    const api = await app.inject({
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });
    expect(api.statusCode).toBe(401);
    expect(api.json()).toMatchObject({ error: "reauth_required" });
    expect(apiRequests).toHaveLength(0);
  });

  // Verifies: WEB-UDOC-02.01
  it("serves a signed-out refusal link with its query without a redirect", async () => {
    const response = await app.inject({
      method: "GET",
      url: "/docs/refusals/resource-limits?policy=sandbox-cpu-limit",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers.location).toBeUndefined();
    expect(response.headers["content-type"]).toContain("text/html");
  });

  // Verifies: WEB-UDOC-02
  it("answers HEAD on a docs route like GET, and only there", async () => {
    const get = await app.inject({
      method: "GET",
      url: "/docs/refusals/resource-limits?policy=sandbox-cpu-limit",
    });
    const head = await app.inject({
      method: "HEAD",
      url: "/docs/refusals/resource-limits?policy=sandbox-cpu-limit",
    });

    expect(head.statusCode).toBe(200);
    expect(head.headers.location).toBeUndefined();
    expect(head.headers["content-type"]).toBe(get.headers["content-type"]);
    expect(head.headers["cache-control"]).toBe("no-store");
    // The Node HTTP server drops a HEAD body; inject does not, so compare the
    // headers a client sees.
    expect(head.headers["content-length"]).toBe(get.headers["content-length"]);

    for (const route of ["/gateways", "/docsx", "/docs/../gateways"]) {
      const response = await app.inject({ method: "HEAD", url: route });
      expect(response.statusCode, route).not.toBe(200);
      expect(response.headers["content-type"], route).not.toContain(
        "text/html",
      );
    }
  });

  // Verifies: WEB-UDOC-02.02
  it("keeps sign-in, CSRF, and session checks on the API from a docs page", async () => {
    const write = await app.inject({
      headers: {
        "content-type": "application/json",
        referer: "https://console.example.test/docs/runbooks/github-jira",
        "sec-fetch-site": "same-origin",
      },
      method: "POST",
      payload: { name: "docs-gateway" },
      url: "/api/hypershell/v1/gateways",
    });
    expect(write.statusCode).toBe(401);
    expect(write.json()).toMatchObject({ error: "reauth_required" });

    const crossSite = await app.inject({
      headers: {
        cookie: await authenticateSession(),
        "content-type": "application/json",
        "sec-fetch-site": "cross-site",
      },
      method: "POST",
      payload: { name: "docs-gateway" },
      url: "/api/hypershell/v1/gateways",
    });
    expect(crossSite.statusCode).toBe(403);
    expect(apiRequests).toHaveLength(0);

    const gatewayNew = await app.inject({
      method: "GET",
      url: "/gateways/new",
    });
    expect(gatewayNew.statusCode).toBe(302);
    expect(gatewayNew.headers.location).toBe(
      "/auth/login?return_to=%2Fgateways%2Fnew",
    );
  });

  // Verifies: WEB-UDOC-02.03
  it("does not give look-alike paths the public docs exception", async () => {
    for (const route of [
      "/docs/../gateways",
      "/docs/%2e%2e/gateways",
      "/docs/%2E%2E/gateways",
      "/docs/./../gateways/new",
    ]) {
      const response = await app.inject({ method: "GET", url: route });
      expect(response.statusCode, route).toBe(302);
      // The sign-in return path is the normalized protected route, never a
      // docs path.
      expect(response.headers.location, route).toMatch(
        /^\/auth\/login\?return_to=%2Fgateways(%2Fnew)?$/u,
      );
    }
    for (const route of [
      "/docsx",
      "/docs-preview",
      "/docs/unknown-page",
      "/docs/runbooks",
      "/docs/runbooks/github-jira/extra",
    ]) {
      const response = await app.inject({ method: "GET", url: route });
      expect(response.statusCode, route).toBe(404);
      expect(response.headers["content-type"], route).not.toContain(
        "text/html",
      );
    }
  });

  // Verifies: WEB-TERM-11.01
  it("serves the web app manifest without a session", async () => {
    const response = await app.inject({
      method: "GET",
      url: "/manifest.webmanifest",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain(
      "application/manifest+json",
    );
    expect(response.headers["cache-control"]).toBe("no-cache");
    expect(response.json()).toMatchObject({
      display: "standalone",
      name: "HyperShell",
    });
  });

  // Verifies: WEB-TERM-10.01
  it("allows WebAssembly compilation only in the hsctl worker script CSP", async () => {
    const document = await app.inject({ method: "GET", url: "/docs" });
    const documentCsp = String(document.headers["content-security-policy"]);
    expect(documentCsp).toContain("worker-src 'self'");
    expect(documentCsp).toContain("manifest-src 'self'");
    expect(documentCsp).not.toContain("wasm-unsafe-eval");
    expect(documentCsp).not.toContain("'unsafe-eval'");

    const worker = await app.inject({
      method: "GET",
      url: "/assets/hsctl-worker-Ab12_c-D.js",
    });
    expect(worker.statusCode).toBe(200);
    expect(worker.headers["cache-control"]).toContain("immutable");
    const workerCsp = String(worker.headers["content-security-policy"]);
    expect(workerCsp).toContain("script-src 'self' 'wasm-unsafe-eval'");
    expect(workerCsp).toContain("connect-src 'self'");
    expect(workerCsp).not.toContain("'unsafe-eval'");

    const otherAsset = await app.inject({
      method: "GET",
      url: "/assets/app-deadbeef.js",
    });
    expect(String(otherAsset.headers["content-security-policy"])).not.toContain(
      "wasm-unsafe-eval",
    );
  });

  // Verifies: WEB-TERM-14.01, CLI-WASM-03
  it("authenticates a terminal API request with the session cookie, not a browser token", async () => {
    const response = await app.inject({
      headers: {
        // A browser-supplied token must never reach the API (the worker sends
        // none; the BFF replaces any it receives with the session token).
        authorization: "Bearer browser-supplied-token",
        cookie: await authenticateSession(),
        "sec-fetch-site": "same-origin",
        "user-agent": "hsctl/0.1.0",
      },
      method: "GET",
      url: "/api/hypershell/v1/gateways",
    });

    expect(response.statusCode).toBe(200);
    expect(apiRequests).toHaveLength(1);
    expect(apiRequests[0]?.headers.authorization).toBe(
      "Bearer test-access-token",
    );
    expect(apiRequests[0]?.headers.cookie).toBeUndefined();
  });

  it("serves /dashboard to authenticated non-admin users", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  it("serves the dashboard host root to authenticated non-admin users", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });
    const response = await app.inject({
      headers: { cookie, host: "dashboard.hypershell.localhost" },
      method: "GET",
      url: "/",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  // Verifies: REL-DASH-04.01
  it("redirects non-admin users away from /dashboard/reliability", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/reliability",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe("/");
  });

  it("redirects non-admin users away from /dashboard/provisioning", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/provisioning",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe("/");
  });

  it("redirects non-admin users away from /dashboard/inventory", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/inventory",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe("/");
  });

  it("redirects non-admin users away from /metrics", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/metrics",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe("/");
  });

  // Verifies: ADO-DASH-01.01, OBS-CPU-04.02, OBS-MEM-04.02, OBS-POD-04.02, OBS-NODE-04.02, OBS-REL-03.02, REL-DASH-04.03
  it("rejects non-admin callers from dashboard metrics routes", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });

    for (const route of [
      "/api/metrics/cluster-memory",
      "/api/metrics/cluster-cpu",
      "/api/metrics/cluster-pods",
      "/api/metrics/cluster-nodes",
      "/api/metrics/gateway-provision-duration",
      "/api/metrics/gateway-provision-outcomes",
      "/api/metrics/platform-inventory",
      "/api/metrics/registered-users",
      "/api/metrics/adoption",
      "/api/metrics/api-reliability",
      "/api/metrics/control-plane-reconciliation",
      "/api/metrics/resource-readiness",
      "/api/metrics/certificate-health",
      "/api/metrics/oidc-client-sync",
    ]) {
      const response = await app.inject({
        headers: { cookie },
        method: "GET",
        url: route,
      });

      expect(response.statusCode, route).toBe(403);
      expect(response.json(), route).toEqual({
        error: "Forbidden",
        statusCode: 403,
      });
    }
  });

  // Verifies: WEB-OPS-04.03, OBS-GMD-05.04
  it("returns authorized gateway metrics to non-admin callers", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });

    const gatewayResponse = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/metrics/gateways",
    });
    const sandboxResponse = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/metrics/gateway-sandboxes",
    });

    expect(gatewayResponse.statusCode).toBe(200);
    expect(gatewayResponse.json()).toEqual({
      activeSandboxes: 0,
      counts: {
        Degraded: 0,
        Failed: 0,
        Pending: 0,
        Provisioning: 0,
        Running: 0,
      },
      total: 0,
    });
    expect(sandboxResponse.statusCode).toBe(200);
    expect(sandboxResponse.json()).toEqual({ active_sandboxes: 0 });
    expect(apiRequests).toHaveLength(2);
    for (const request of apiRequests) {
      expect(request.url).toContain("/api/hypershell/v1/gateways?");
      expect(request.headers.authorization).toBe("Bearer test-access-token");
    }
  });

  // Verifies: WEB-OPS-04.04
  it("scopes gateway metrics for hypershell-admins without platform:admin", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-admins"],
    });

    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/metrics/gateways",
    });

    // Served from the caller's RBAC-scoped gateway list, not fleet-wide
    // Prometheus counts. The stub API returns no gateways, so all zeros.
    expect(response.statusCode).toBe(200);
    expect(response.json()).toEqual({
      activeSandboxes: 0,
      counts: {
        Degraded: 0,
        Failed: 0,
        Pending: 0,
        Provisioning: 0,
        Running: 0,
      },
      total: 0,
    });
    expect(apiRequests).toHaveLength(1);
    expect(apiRequests[0]?.url).toContain("/api/hypershell/v1/gateways?");
    expect(apiRequests[0]?.headers.authorization).toBe(
      "Bearer test-access-token",
    );
  });

  it("serves /dashboard to hypershell-admins without platform:admin", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-admins"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  it("redirects hypershell-admins away from /dashboard/reliability", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-admins"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/reliability",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe("/");
  });

  it("serves /dashboard to platform:admin", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["platform:admin"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  it("serves /dashboard/reliability to platform:admin", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["platform:admin"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/reliability",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  it("redirects authenticated non-administrators away from /dashboard/adoption", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/adoption",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe("/");
  });

  it("serves /dashboard/adoption to platform:admin", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["platform:admin"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/adoption",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  it("serves /dashboard/provisioning to platform:admin", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["platform:admin"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/provisioning",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  it("serves /dashboard/inventory to platform:admin", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["platform:admin"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/dashboard/inventory",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  // Verifies: WEB-OPS-04.08
  it.each([
    "/dashboard/reliability",
    "/dashboard/adoption",
    "/dashboard/provisioning",
    "/dashboard/inventory",
  ])("serves %s to dashboard:viewer without platform:admin", async (url) => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["dashboard:viewer"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url,
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  // Verifies: WEB-OPS-04.08
  it("serves fleet-wide gateway metrics to dashboard:viewer without the caller-scoped API list", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["dashboard:viewer"],
    });

    await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/api/metrics/gateways",
    });

    // The fleet-wide branch reads Prometheus; the caller-scoped branch would
    // list the caller's gateways from the API with the user's token.
    expect(apiRequests).toHaveLength(0);
  });

  it("redirects hypershell-admins away from /metrics", async () => {
    const cookie = await signIn(sessions, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-admins"],
    });
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/metrics",
    });

    expect(response.statusCode).toBe(302);
    expect(response.headers.location).toBe("/");
  });

  it("serves application routes when authenticated", async () => {
    const cookie = await authenticateSession();
    const response = await app.inject({
      headers: { cookie },
      method: "GET",
      url: "/",
    });

    expect(response.statusCode).toBe(200);
    expect(response.headers["content-type"]).toContain("text/html");
  });

  it("does not require authentication for health probes", async () => {
    const live = await app.inject({ method: "GET", url: "/health/live" });
    const ready = await app.inject({ method: "GET", url: "/health/ready" });

    expect(live.statusCode).toBe(200);
    expect(ready.statusCode).toBe(200);
  });

  it("does not require authentication for /auth/* endpoints", async () => {
    const session = await app.inject({
      method: "GET",
      url: "/auth/session",
    });

    expect(session.statusCode).toBe(200);
    expect(session.json()).toEqual({ authenticated: false });
  });

  it("does not require authentication for static assets", async () => {
    const response = await app.inject({
      method: "GET",
      url: "/assets/app-deadbeef.js",
    });

    expect(response.statusCode).toBe(200);
  });

  describe("GitHub org gate", () => {
    let gatedApp: FastifyInstance;

    async function completeOidcLogin(target: FastifyInstance) {
      const login = await target.inject({ method: "GET", url: "/auth/login" });
      if (typeof login.headers.location !== "string") {
        throw new Error("Expected location header");
      }
      const redirectUrl = new URL(login.headers.location);
      const state = redirectUrl.searchParams.get("state");
      const nonce = redirectUrl.searchParams.get("nonce");
      if (!state || !nonce) {
        throw new Error("Expected state and nonce in redirect URL");
      }
      oidcCtx.nonce = nonce;
      return target.inject({
        headers: { cookie: loginCookie(login) },
        method: "GET",
        url: `/auth/callback?code=test-code&state=${state}`,
      });
    }

    function gatedConfig(overrides: Partial<ServerConfig> = {}): ServerConfig {
      const apiAddr = apiServer.address();
      if (apiAddr === null || typeof apiAddr === "string") {
        throw new Error("Expected TCP address for API server");
      }
      return {
        apiOrigin: `http://127.0.0.1:${String(apiAddr.port)}`,
        apiTimeoutMs: 5000,
        githubApiOrigin: `http://127.0.0.1:${String(oidcCtx.port)}`,
        githubOrgGate: "openshift-online",
        host: "127.0.0.1",
        logLevel: "silent",
        nodeEnv: "test",
        oidcClientId: "test-client",
        oidcIssuer: `http://127.0.0.1:${String(oidcCtx.port)}`,
        oidcRedirectUri: "http://127.0.0.1:8080/auth/callback",
        port: 8080,
        prometheusQueryTimeoutMs: 10_000,
        prometheusUrl: "http://127.0.0.1:9090",
        sessionSecret: Buffer.from(testSessionSecret, "hex"),
        sessionTtlSeconds: 28_800,
        staticRoot,
        webVersion: "unknown",
        webBuildTime: "unknown",
        ...overrides,
      };
    }

    afterEach(async () => {
      await gatedApp.close();
    });

    // Verifies: CICD-PREN-09.01
    it("creates a session for an organization member", async () => {
      oidcCtx.githubLinked = true;
      gatedApp = await buildApp(gatedConfig(), undefined, undefined, sessions);
      const callback = await completeOidcLogin(gatedApp);

      expect(callback.statusCode).toBe(302);
      expect(callback.headers.location).toBe("/");

      const session = await gatedApp.inject({
        headers: { cookie: sessionCookie(callback) },
        method: "GET",
        url: "/auth/session",
      });
      expect(session.json()).toMatchObject({ authenticated: true });
    });

    it("creates a session for an allowlisted username without calling GitHub", async () => {
      oidcCtx.brokerStatus = 404;
      oidcCtx.githubOrgs = [];
      gatedApp = await buildApp(
        gatedConfig({ githubUsernameAllowlist: "TestUser" }),
        undefined,
        undefined,
        sessions,
      );
      const callback = await completeOidcLogin(gatedApp);

      expect(callback.statusCode).toBe(302);
      expect(callback.headers.location).toBe("/");

      const session = await gatedApp.inject({
        headers: { cookie: sessionCookie(callback) },
        method: "GET",
        url: "/auth/session",
      });
      expect(session.json()).toMatchObject({ authenticated: true });
    });

    // Verifies: CICD-PREN-09.03
    it("redirects non-members to /auth/denied without a session", async () => {
      oidcCtx.githubLinked = true;
      oidcCtx.githubOrgs = ["acme"];
      gatedApp = await buildApp(gatedConfig(), undefined, undefined, sessions);
      const callback = await completeOidcLogin(gatedApp);

      expect(callback.statusCode).toBe(302);
      expect(callback.headers.location).toBe("/auth/denied");

      const session = await gatedApp.inject({
        headers: { cookie: sessionCookie(callback) },
        method: "GET",
        url: "/auth/session",
      });
      expect(session.json()).toEqual({ authenticated: false });

      const denied = await gatedApp.inject({
        method: "GET",
        url: "/auth/denied",
      });
      expect(denied.statusCode).toBe(403);
      expect(denied.headers["content-type"]).toContain("text/html");
      expect(denied.body).toContain("Access denied");
      expect(denied.body).toContain('class="card"');
      expect(denied.headers["content-security-policy"]).toMatch(
        /style-src 'self' 'unsafe-inline'/u,
      );

      const api = await gatedApp.inject({
        headers: { cookie: sessionCookie(callback) },
        method: "GET",
        url: "/api/hypershell/v1/gateways",
      });
      expect(api.statusCode).toBe(401);
      expect(api.json()).toMatchObject({ error: "reauth_required" });
      expect(apiRequests).toHaveLength(0);
    });

    it("denies login when the GitHub broker token cannot be read", async () => {
      oidcCtx.githubLinked = true;
      oidcCtx.brokerStatus = 401;
      gatedApp = await buildApp(gatedConfig(), undefined, undefined, sessions);
      const callback = await completeOidcLogin(gatedApp);

      expect(callback.statusCode).toBe(302);
      expect(callback.headers.location).toBe("/auth/denied");
    });

    it("denies a GitHub-linked login when the broker reports the read-token role is missing", async () => {
      // A 403 from Keycloak's broker-token endpoint no longer means "not
      // linked" - this session's github-identity role proves it is linked,
      // so a 403 here must deny rather than be read as a password user.
      oidcCtx.githubLinked = true;
      oidcCtx.brokerStatus = 403;
      oidcCtx.githubOrgs = [];
      gatedApp = await buildApp(gatedConfig(), undefined, undefined, sessions);
      const callback = await completeOidcLogin(gatedApp);

      expect(callback.statusCode).toBe(302);
      expect(callback.headers.location).toBe("/auth/denied");
    });

    it("creates a session when Keycloak has no GitHub broker identity", async () => {
      oidcCtx.githubLinked = false;
      oidcCtx.githubOrgs = [];
      gatedApp = await buildApp(gatedConfig(), undefined, undefined, sessions);
      const callback = await completeOidcLogin(gatedApp);

      expect(callback.statusCode).toBe(302);
      expect(callback.headers.location).toBe("/");

      const session = await gatedApp.inject({
        headers: { cookie: sessionCookie(callback) },
        method: "GET",
        url: "/auth/session",
      });
      expect(session.json()).toMatchObject({ authenticated: true });
    });
  });
});
