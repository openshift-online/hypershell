import {
  createServer,
  type IncomingMessage,
  type Server,
  type ServerResponse,
} from "node:http";
import { mkdtemp, mkdir, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

import type { FastifyInstance } from "fastify";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { buildApp } from "../src/app.js";
import type { ServerConfig } from "../src/config.js";
import {
  clusterMemoryAvailablePromql,
  clusterMemoryCapacityPromql,
} from "../src/metrics-cluster-memory.js";
import {
  createMemorySessionRepository,
  type MemorySessionRepository,
  signIn,
  testSessionSecret,
} from "./session-fixture.js";

function prometheusSample(value: string) {
  return JSON.stringify({
    status: "success",
    data: {
      result: [
        {
          metric: {},
          value: ["1704067200", value],
        },
      ],
    },
  });
}

function prometheusRangeSample(timestamp: number, value: string) {
  return JSON.stringify({
    status: "success",
    data: {
      result: [
        {
          metric: {},
          values: [[String(timestamp), value]],
        },
      ],
    },
  });
}

function createOidcServer(): Promise<{ close: () => void; issuer: string }> {
  const server = createServer((request, response) => {
    const address = server.address();
    if (address === null || typeof address === "string") {
      response.statusCode = 500;
      response.end();
      return;
    }
    const origin = `http://127.0.0.1:${String(address.port)}`;
    const url = new URL(request.url ?? "/", origin);
    if (url.pathname === "/.well-known/openid-configuration") {
      response.setHeader("content-type", "application/json");
      response.end(
        JSON.stringify({
          authorization_endpoint: `${origin}/authorize`,
          issuer: origin,
          jwks_uri: `${origin}/jwks`,
          token_endpoint: `${origin}/token`,
        }),
      );
      return;
    }
    if (url.pathname === "/jwks") {
      response.setHeader("content-type", "application/json");
      response.end(JSON.stringify({ keys: [] }));
      return;
    }
    response.statusCode = 404;
    response.end();
  });

  return new Promise((resolve) => {
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      if (address === null || typeof address === "string") {
        throw new Error("expected tcp listener address");
      }
      resolve({
        close: () => server.close(),
        issuer: `http://127.0.0.1:${String(address.port)}`,
      });
    });
  });
}

describe("GET /api/metrics/cluster-memory", () => {
  let app: FastifyInstance;
  let apiServer: Server;
  let prometheusServer: Server | undefined;
  let oidcServer: { close: () => void; issuer: string } | undefined;
  let staticRoot: string;
  let apiOrigin = "";
  let repository: MemorySessionRepository;

  beforeEach(async () => {
    repository = createMemorySessionRepository();
    apiServer = createServer((_request, response) => {
      response.setHeader("content-type", "application/json");
      response.end('{"kind":"GatewayList","items":[]}');
    });
    await new Promise<void>((resolve) => {
      apiServer.listen(0, "127.0.0.1", resolve);
    });
    const apiAddress = apiServer.address();
    if (apiAddress === null || typeof apiAddress === "string") {
      throw new Error("expected tcp listener address");
    }
    apiOrigin = `http://127.0.0.1:${String(apiAddress.port)}`;

    staticRoot = await mkdtemp(path.join(tmpdir(), "hypershell-web-console-"));
    await mkdir(path.join(staticRoot, "assets"));
    await writeFile(
      path.join(staticRoot, "index.html"),
      "<!doctype html><html><body><main>App</main></body></html>",
    );
  });

  afterEach(async () => {
    await app.close();
    await new Promise<void>((resolve, reject) => {
      apiServer.close((error) => {
        if (error) {
          reject(error);
        } else {
          resolve();
        }
      });
    });
    if (prometheusServer !== undefined) {
      await new Promise<void>((resolve, reject) => {
        prometheusServer?.close((error) => {
          if (error) {
            reject(error);
          } else {
            resolve();
          }
        });
      });
      prometheusServer = undefined;
    }
    oidcServer?.close();
    oidcServer = undefined;
  });

  async function buildTestApp(
    overrides: Partial<ServerConfig> = {},
  ): Promise<FastifyInstance> {
    const config: ServerConfig = {
      apiOrigin,
      apiTimeoutMs: 5_000,
      host: "127.0.0.1",
      logLevel: "silent",
      nodeEnv: "test",
      port: 8080,
      prometheusQueryTimeoutMs: 10_000,
      prometheusUrl: "http://127.0.0.1:9090",
      sessionTtlSeconds: 28_800,
      staticRoot,
      webVersion: "unknown",
      webBuildTime: "unknown",
      ...overrides,
    };
    return buildApp(config, undefined, undefined, repository);
  }

  async function startPrometheusStub(
    handler: (request: IncomingMessage, response: ServerResponse) => void,
  ): Promise<string> {
    prometheusServer = createServer(handler);
    await new Promise<void>((resolve) => {
      prometheusServer?.listen(0, "127.0.0.1", resolve);
    });
    const address = prometheusServer.address();
    if (address === null || typeof address === "string") {
      throw new Error("expected tcp listener address");
    }
    return `http://127.0.0.1:${String(address.port)}`;
  }

  it("returns cluster memory bytes when Prometheus succeeds", async () => {
    const prometheusUrl = await startPrometheusStub((request, response) => {
      const url = new URL(request.url ?? "", "http://127.0.0.1");
      const query = url.searchParams.get("query");
      response.setHeader("content-type", "application/json");
      if (query === clusterMemoryCapacityPromql) {
        response.end(prometheusSample("17179869184"));
        return;
      }
      if (query === clusterMemoryAvailablePromql) {
        response.end(prometheusSample("4294967296"));
        return;
      }
      response.statusCode = 400;
      response.end();
    });

    app = await buildTestApp({ prometheusUrl });
    const response = await app.inject({
      method: "GET",
      url: "/api/metrics/cluster-memory",
    });

    expect(response.statusCode).toBe(200);
    expect(response.json()).toEqual({
      available_bytes: 4294967296,
      capacity_bytes: 17179869184,
      used_bytes: 12884901888,
    });
  });

  // Verifies: OBS-MEM-03.01
  it("returns 502 when Prometheus fails", async () => {
    const prometheusUrl = await startPrometheusStub((_request, response) => {
      response.statusCode = 500;
      response.end();
    });

    app = await buildTestApp({ prometheusUrl });
    const response = await app.inject({
      method: "GET",
      url: "/api/metrics/cluster-memory",
    });

    expect(response.statusCode).toBe(502);
    expect(response.json()).toEqual({
      error: "Metrics unavailable",
      statusCode: 502,
    });
  });

  it("passes the selected 30-day range to Prometheus", async () => {
    const now = new Date();
    const todayStart = Date.UTC(
      now.getUTCFullYear(),
      now.getUTCMonth(),
      now.getUTCDate(),
    );
    const rangeStart = todayStart - 29 * 24 * 60 * 60 * 1000;
    const prometheusUrl = await startPrometheusStub((request, response) => {
      const url = new URL(request.url ?? "", "http://127.0.0.1");
      const query = url.searchParams.get("query");
      response.setHeader("content-type", "application/json");
      if (url.searchParams.has("start")) {
        expect(url.searchParams.get("start")).toBe(
          String(Math.floor(rangeStart / 1000)),
        );
        response.end(
          prometheusRangeSample(
            Math.floor(rangeStart / 1000),
            String(220 * 1024 ** 3),
          ),
        );
        return;
      }
      if (query === clusterMemoryCapacityPromql) {
        response.end(prometheusSample(String(237 * 1024 ** 3)));
        return;
      }
      if (query === clusterMemoryAvailablePromql) {
        response.end(prometheusSample(String(17 * 1024 ** 3)));
        return;
      }
      response.statusCode = 400;
      response.end();
    });

    app = await buildTestApp({ prometheusUrl });
    const response = await app.inject({
      method: "GET",
      url: "/api/metrics/cluster-memory?range=30",
    });

    expect(response.statusCode).toBe(200);
    const body = response.json<{
      daily_used?: { date: string; value: number | null }[];
    }>();
    expect(body.daily_used).toHaveLength(30);
    const firstDailyUsed = body.daily_used?.[0];
    const secondDailyUsed = body.daily_used?.[1];
    expect(firstDailyUsed?.date).toMatch(/^\d{4}-\d{2}-\d{2}$/u);
    expect(firstDailyUsed?.value).toBe(220);
    expect(secondDailyUsed?.date).toMatch(/^\d{4}-\d{2}-\d{2}$/u);
    expect(secondDailyUsed?.value).toBeNull();
  });

  // Verifies: OBS-MEM-04.03
  it("requires a session when OIDC is enabled", async () => {
    oidcServer = await createOidcServer();
    app = await buildTestApp({
      oidcClientId: "test-client",
      oidcIssuer: oidcServer.issuer,
      oidcRedirectUri: "http://127.0.0.1:8080/auth/callback",
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
    });

    const response = await app.inject({
      method: "GET",
      url: "/api/metrics/cluster-memory",
    });

    expect(response.statusCode).toBe(401);
    expect(response.json()).toMatchObject({
      error: "reauth_required",
      statusCode: 401,
    });
  });

  // Verifies: OBS-MEM-04.01
  it("allows dashboard administrators when OIDC is enabled", async () => {
    oidcServer = await createOidcServer();
    const prometheusUrl = await startPrometheusStub((request, response) => {
      const url = new URL(request.url ?? "", "http://127.0.0.1");
      const query = url.searchParams.get("query");
      response.setHeader("content-type", "application/json");
      if (query === clusterMemoryCapacityPromql) {
        response.end(prometheusSample("1000"));
        return;
      }
      if (query === clusterMemoryAvailablePromql) {
        response.end(prometheusSample("250"));
        return;
      }
      response.statusCode = 400;
      response.end();
    });

    app = await buildTestApp({
      oidcClientId: "test-client",
      oidcIssuer: oidcServer.issuer,
      oidcRedirectUri: "http://127.0.0.1:8080/auth/callback",
      prometheusUrl,
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
    });

    const cookie = await signIn(repository, {
      accessToken: "test-access-token",
      email: "test@example.com",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      name: "Test User",
      preferredUsername: "testuser",
      roles: ["platform:admin"],
      sub: "user-123",
    });

    const response = await app.inject({
      headers: {
        cookie,
      },
      method: "GET",
      url: "/api/metrics/cluster-memory",
    });

    expect(response.statusCode).toBe(200);
    expect(response.json()).toEqual({
      available_bytes: 250,
      capacity_bytes: 1000,
      used_bytes: 750,
    });
  });

  // Verifies: WEB-OPS-04.08
  it("allows dashboard:viewer without platform:admin when OIDC is enabled", async () => {
    oidcServer = await createOidcServer();
    const prometheusUrl = await startPrometheusStub((request, response) => {
      const url = new URL(request.url ?? "", "http://127.0.0.1");
      const query = url.searchParams.get("query");
      response.setHeader("content-type", "application/json");
      if (query === clusterMemoryCapacityPromql) {
        response.end(prometheusSample("1000"));
        return;
      }
      if (query === clusterMemoryAvailablePromql) {
        response.end(prometheusSample("250"));
        return;
      }
      response.statusCode = 400;
      response.end();
    });

    app = await buildTestApp({
      oidcClientId: "test-client",
      oidcIssuer: oidcServer.issuer,
      oidcRedirectUri: "http://127.0.0.1:8080/auth/callback",
      prometheusUrl,
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
    });

    const cookie = await signIn(repository, {
      accessToken: "test-access-token",
      email: "test@example.com",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      name: "Test User",
      preferredUsername: "testuser",
      roles: ["dashboard:viewer"],
      sub: "user-123",
    });

    const response = await app.inject({
      headers: {
        cookie,
      },
      method: "GET",
      url: "/api/metrics/cluster-memory",
    });

    expect(response.statusCode).toBe(200);
    expect(response.json()).toEqual({
      available_bytes: 250,
      capacity_bytes: 1000,
      used_bytes: 750,
    });
  });

  // Verifies: OBS-MEM-04.02
  it("rejects authenticated non-admin callers when OIDC is enabled", async () => {
    oidcServer = await createOidcServer();
    app = await buildTestApp({
      oidcClientId: "test-client",
      oidcIssuer: oidcServer.issuer,
      oidcRedirectUri: "http://127.0.0.1:8080/auth/callback",
      sessionSecret: Buffer.from(testSessionSecret, "hex"),
    });

    const cookie = await signIn(repository, {
      accessToken: "test-access-token",
      expiresAt: Math.floor(Date.now() / 1000) + 3600,
      roles: ["hypershell-users"],
      sub: "user-123",
    });

    const response = await app.inject({
      headers: {
        cookie,
      },
      method: "GET",
      url: "/api/metrics/cluster-memory",
    });

    expect(response.statusCode).toBe(403);
    expect(response.json()).toEqual({
      error: "Forbidden",
      statusCode: 403,
    });
  });
});
