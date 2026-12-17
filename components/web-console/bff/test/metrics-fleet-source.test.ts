import { execFileSync } from "node:child_process";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer as httpsServer } from "node:https";
import { createServer, type Server } from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";

import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";

import { loadConfig } from "../src/config.js";
import { queryHomepagePlatformOverview } from "../src/homepage.js";
import { queryCertificateHealth } from "../src/metrics-certificate-health.js";
import { queryControlPlaneReconciliation } from "../src/metrics-control-plane-reconciliation.js";
import { queryGatewaySandboxes } from "../src/metrics-gateway-sandboxes.js";
import { queryOidcClientSync } from "../src/metrics-oidc-client-sync.js";
import { queryResourceReadiness } from "../src/metrics-resource-readiness.js";
import {
  controlPlaneMetricsSource,
  gatewayMetricsSource,
  setMetricsFailureReporter,
  type MetricsRequestFailure,
} from "../src/metrics-source.js";
import { queryUsageGatewayMetrics } from "../src/metrics-usage-gateways.js";
import { queryUsageSandboxLifetime } from "../src/metrics-usage-sandbox-lifetime.js";
import { queryUsageSandboxMetrics } from "../src/metrics-usage-sandboxes.js";
import {
  sharedActiveSandboxFixture,
  startFixturePrometheus,
  type FixturePrometheus,
} from "./prometheus-fixture-stub.js";
import type { FixtureSeries } from "./promql-eval.js";

const instanceMatcher = 'hypershell_instance="hyp2"';
const timeoutMs = 5_000;

const stubs: FixturePrometheus[] = [];
const servers: Server[] = [];
let directory: string;
let caFile: string;
let tokenFile: string;
let key: string;
let cert: string;

beforeAll(async () => {
  directory = await mkdtemp(path.join(tmpdir(), "hypershell-fleet-test-"));
  caFile = path.join(directory, "ca.pem");
  tokenFile = path.join(directory, "token");
  const keyFile = path.join(directory, "key.pem");
  execFileSync(
    "openssl",
    [
      "req",
      "-x509",
      "-newkey",
      "rsa:2048",
      "-nodes",
      "-days",
      "1",
      "-keyout",
      keyFile,
      "-out",
      caFile,
      "-subj",
      "/CN=localhost",
      "-addext",
      "subjectAltName=IP:127.0.0.1",
    ],
    { stdio: "ignore" },
  );
  key = await readFile(keyFile, "utf8");
  cert = await readFile(caFile, "utf8");
  await writeFile(tokenFile, "fleet-token");
});

afterEach(async () => {
  for (const stub of stubs.splice(0)) await stub.close();
  for (const server of servers.splice(0)) {
    server.closeAllConnections();
    await new Promise<void>((resolve) =>
      server.close(() => {
        resolve();
      }),
    );
  }
});

afterAll(async () => {
  await rm(directory, { recursive: true, force: true });
});

async function stub(
  series: readonly FixtureSeries[],
): Promise<FixturePrometheus> {
  const started = await startFixturePrometheus(series);
  stubs.push(started);
  return started;
}

/** Two control-plane replicas of each series. */
function controlPlane(
  metric: string,
  entries: { labels: Record<string, string>; value: number }[],
): FixtureSeries[] {
  return ["replica-a", "replica-b"].flatMap((pod) =>
    entries.map((entry) => ({
      labels: { __name__: metric, pod, ...entry.labels },
      value: entry.value,
    })),
  );
}

// OBS-GMD-09.01: three control planes of hyp2 on several physical clusters,
// and one control plane of another instance.
const fleetIdleSeries: FixtureSeries[] = controlPlane("gateway_sandbox_idle", [
  {
    labels: { hypershell_instance: "hyp2", hypershell_cluster_id: "hyp2" },
    value: 3,
  },
  {
    labels: {
      hypershell_instance: "hyp2",
      hypershell_cluster_id: "hyp2-spoke1",
    },
    value: 0,
  },
  {
    labels: {
      hypershell_instance: "hyp2",
      hypershell_cluster_id: "hyp2-spoke2",
    },
    value: 5,
  },
  {
    labels: { hypershell_instance: "hyp0", hypershell_cluster_id: "hyp0" },
    value: 9,
  },
]);

function fleetEnv(url: string): Record<string, string> {
  return {
    FLEET_PROMETHEUS_URL: url,
    FLEET_PROMETHEUS_INSTANCE: "hyp2",
  };
}

function isControlPlaneQuery(query: string): boolean {
  return /gateway_sandbox_(?:idle|orphaned|expiring|ready|total)|gateway_certificate_|oidc_client_/u.test(
    query,
  );
}

describe("fleet metrics source configuration (OBS-GMD-09)", () => {
  it("parses the fleet settings with the default instance label", () => {
    const config = loadConfig(fleetEnv("https://thanos.example.test"));
    expect(config.fleetPrometheus).toEqual({
      url: "https://thanos.example.test",
      instanceLabel: "hypershell_instance",
      instance: "hyp2",
    });
    expect(loadConfig({}).fleetPrometheus).toBeUndefined();
    expect(
      loadConfig({
        ...fleetEnv("https://thanos.example.test"),
        FLEET_PROMETHEUS_INSTANCE_LABEL: "tenant",
        FLEET_PROMETHEUS_TOKEN_FILE: "/var/run/fleet/token",
        FLEET_PROMETHEUS_CA_FILE: "/var/run/fleet/ca.crt",
      }).fleetPrometheus,
    ).toEqual({
      url: "https://thanos.example.test",
      tokenFile: "/var/run/fleet/token",
      caFile: "/var/run/fleet/ca.crt",
      instanceLabel: "tenant",
      instance: "hyp2",
    });
  });

  // Verifies: OBS-GMD-09.04
  it("requires FLEET_PROMETHEUS_INSTANCE when FLEET_PROMETHEUS_URL is set", () => {
    expect(() =>
      loadConfig({ FLEET_PROMETHEUS_URL: "https://thanos.example.test" }),
    ).toThrow("FLEET_PROMETHEUS_INSTANCE is required");
  });

  // Verifies: OBS-GMD-09.08
  it("rejects fleet settings without FLEET_PROMETHEUS_URL and names each setting", () => {
    for (const setting of [
      "FLEET_PROMETHEUS_INSTANCE_LABEL",
      "FLEET_PROMETHEUS_TOKEN_FILE",
      "FLEET_PROMETHEUS_CA_FILE",
      "FLEET_PROMETHEUS_INSTANCE",
    ]) {
      const value =
        setting === "FLEET_PROMETHEUS_INSTANCE_LABEL" ? "tenant" : "hyp2";
      expect(() => loadConfig({ [setting]: value })).toThrow(
        `${setting} requires FLEET_PROMETHEUS_URL`,
      );
    }
  });

  it("rejects invalid fleet values and credential files over HTTP", () => {
    expect(() =>
      loadConfig({
        ...fleetEnv("http://thanos.example.test"),
        FLEET_PROMETHEUS_TOKEN_FILE: "/var/run/fleet/token",
      }),
    ).toThrow("FLEET_PROMETHEUS_URL must be HTTPS");
    expect(() =>
      loadConfig({
        ...fleetEnv("https://thanos.example.test"),
        FLEET_PROMETHEUS_INSTANCE: 'hyp2"} or up',
      }),
    ).toThrow("FLEET_PROMETHEUS_INSTANCE");
    expect(() =>
      loadConfig({
        ...fleetEnv("https://thanos.example.test"),
        FLEET_PROMETHEUS_INSTANCE_LABEL: "bad-label",
      }),
    ).toThrow("FLEET_PROMETHEUS_INSTANCE_LABEL");
    expect(() =>
      loadConfig(fleetEnv("https://thanos.example.test/api/v1")),
    ).toThrow("FLEET_PROMETHEUS_URL");
  });
});

describe("fleet metrics source queries (OBS-GMD-09)", () => {
  // Verifies: OBS-GMD-09.01
  it("counts the control planes of every physical cluster for the instance only", async () => {
    const fleet = await stub(fleetIdleSeries);
    const prometheus = await stub(sharedActiveSandboxFixture());
    const config = loadConfig({
      ...fleetEnv(fleet.origin),
      PROMETHEUS_URL: prometheus.origin,
      PROMETHEUS_NAMESPACE: "hyp2",
    });

    const counts = await queryGatewaySandboxes(config, timeoutMs);

    expect(counts.idle_sandboxes).toBe(8);
    expect(counts.active_sandboxes).toBe(6);
    expect(fleet.unsupported).toEqual([]);
    expect(prometheus.queries.filter(isControlPlaneQuery)).toEqual([]);
    for (const query of fleet.queries) {
      expect(query).toContain(instanceMatcher);
      expect(query).not.toContain("k8s_namespace_name");
    }
  });

  // Verifies: OBS-GMD-09.02
  it("reads PROMETHEUS_URL scoped by k8s_namespace_name without a fleet source", async () => {
    const series = fleetIdleSeries.map((entry) => {
      const { hypershell_instance: instance, ...labels } = entry.labels;
      return {
        labels: { ...labels, k8s_namespace_name: instance ?? "" },
        value: entry.value,
      };
    });
    const prometheus = await stub([...series, ...sharedActiveSandboxFixture()]);

    const scoped = loadConfig({
      PROMETHEUS_URL: prometheus.origin,
      PROMETHEUS_NAMESPACE: "hyp2",
    });
    expect(controlPlaneMetricsSource(scoped)).toEqual({
      url: prometheus.origin,
      seriesMatchers: ['k8s_namespace_name="hyp2"'],
    });
    // Gateway request series carry the gateway namespace, not the instance.
    expect(gatewayMetricsSource(scoped)).toBe(prometheus.origin);
    const counts = await queryGatewaySandboxes(scoped, timeoutMs);
    expect(counts.idle_sandboxes).toBe(8);
    expect(counts.active_sandboxes).toBe(6);

    const unscoped = loadConfig({ PROMETHEUS_URL: prometheus.origin });
    expect(controlPlaneMetricsSource(unscoped)).toBe(prometheus.origin);
    expect(
      (await queryGatewaySandboxes(unscoped, timeoutMs)).idle_sandboxes,
    ).toBe(17);
    expect(prometheus.unsupported).toEqual([]);
  });

  // Verifies: OBS-GMD-09.03
  it("adds the instance matcher to every fleet query of every route", async () => {
    const fleet = await stub([]);
    const prometheus = await stub([]);
    const config = loadConfig({
      ...fleetEnv(fleet.origin),
      PROMETHEUS_URL: prometheus.origin,
      PROMETHEUS_NAMESPACE: "hyp2",
    });
    const source = controlPlaneMetricsSource(config);

    await Promise.allSettled([
      queryGatewaySandboxes(config, timeoutMs),
      queryCertificateHealth(source, timeoutMs),
      queryOidcClientSync(source, timeoutMs),
      queryControlPlaneReconciliation(source, timeoutMs),
      queryResourceReadiness(prometheus.origin, timeoutMs, source),
      queryUsageSandboxMetrics(config, timeoutMs, 7, {
        namespaces: ["openshell-aaaaaaaaaaaaaaaa"],
      }),
      queryUsageSandboxLifetime(source, timeoutMs, 7),
      queryUsageGatewayMetrics(gatewayMetricsSource(config), timeoutMs, 7, {
        currentGatewayCount: 1,
        currentGatewayNamespaces: ["openshell-aaaaaaaaaaaaaaaa"],
      }),
    ]);

    expect(fleet.queries.length).toBeGreaterThan(20);
    for (const query of fleet.queries) {
      // Every selector carries a label-matcher block after scoping, so each
      // block, including both operands of `or` and of binary expressions,
      // must contain the instance matcher.
      const blocks = query.match(/\{[^}]*\}/gu) ?? [];
      expect(blocks.length).toBeGreaterThan(0);
      for (const block of blocks) expect(block).toContain(instanceMatcher);
      const names = query
        .replace(/\{[^}]*\}/gu, "{}")
        .replace(
          /\b(?:by|without|on|ignoring|group_left|group_right)\s*\([^)]*\)/gu,
          "",
        );
      const unscoped = names.match(
        /(?:gateway_sandbox|gateway_certificate|oidc_client|hypershell|openshell)_[a-z_]+(?![a-z_]*\{)/gu,
      );
      expect(unscoped ?? []).toEqual([]);
    }
    expect(prometheus.queries.filter(isControlPlaneQuery)).toEqual([]);
  });

  // Verifies: OBS-GMD-09.05
  it("does not send the fleet token to a redirect target", async () => {
    let redirected = 0;
    const target = await stub([]);
    const server = httpsServer({ key, cert }, (request, response) => {
      redirected += request.url?.startsWith("/redirected") ? 1 : 0;
      response.writeHead(302, { Location: `${target.origin}/api/v1/query` });
      response.end();
    });
    servers.push(server);
    await new Promise<void>((resolve) =>
      server.listen(0, "127.0.0.1", resolve),
    );
    const address = server.address();
    if (address === null || typeof address === "string") {
      throw new Error("expected tcp listener address");
    }
    const config = loadConfig({
      ...fleetEnv(`https://127.0.0.1:${String(address.port)}`),
      FLEET_PROMETHEUS_TOKEN_FILE: tokenFile,
      FLEET_PROMETHEUS_CA_FILE: caFile,
    });

    await expect(
      queryCertificateHealth(controlPlaneMetricsSource(config), timeoutMs),
    ).rejects.toThrow("HTTP 302");
    expect(target.queries).toEqual([]);
    expect(redirected).toBe(0);
  });

  // Verifies: OBS-GMD-09.06
  it("reports certificate health unavailable without falling back when the fleet source is unreachable", async () => {
    const prometheus = await stub([]);
    const unreachable = await stub([]);
    const origin = unreachable.origin;
    await unreachable.close();
    stubs.splice(stubs.indexOf(unreachable), 1);
    const config = loadConfig({
      ...fleetEnv(origin),
      PROMETHEUS_URL: prometheus.origin,
    });

    await expect(
      queryCertificateHealth(controlPlaneMetricsSource(config), timeoutMs),
    ).rejects.toThrow();
    expect(prometheus.queries).toEqual([]);
  });

  // Verifies: OBS-GMD-09.07
  it("keeps absent fleet series unavailable and does not query PROMETHEUS_URL", async () => {
    const fleet = await stub([]);
    const prometheus = await stub(sharedActiveSandboxFixture());
    const config = loadConfig({
      ...fleetEnv(fleet.origin),
      PROMETHEUS_URL: prometheus.origin,
      PROMETHEUS_NAMESPACE: "hyp2",
    });
    const source = controlPlaneMetricsSource(config);

    const sandboxes = await queryGatewaySandboxes(config, timeoutMs);
    expect(sandboxes.active_sandboxes).toBe(6);
    expect(sandboxes.idle_sandboxes).toBeUndefined();
    expect(sandboxes.orphaned_sandboxes).toBeUndefined();
    expect(sandboxes.expiring_sandboxes).toBeUndefined();

    const readiness = await queryResourceReadiness(
      prometheus.origin,
      timeoutMs,
      source,
    );
    expect(readiness.sandbox_readiness_percent).toBeUndefined();
    expect(readiness.unready_resources).toBeUndefined();

    await expect(queryOidcClientSync(source, timeoutMs)).resolves.toEqual({
      accuracy_percent: null,
      synced_clients: null,
      expected_clients: null,
      keycloak_status: "unknown",
    });

    expect(fleet.queries.length).toBeGreaterThan(0);
    expect(prometheus.queries.filter(isControlPlaneQuery)).toEqual([]);
  });
});

// Verifies: OBS-GMD-10.01
describe("active-sandbox surfaces agree on the shared fixture", () => {
  it("reports 6 on the homepage, operational dashboard, and usage dashboard", async () => {
    const prometheus = await stub(sharedActiveSandboxFixture());
    const config = loadConfig({
      PROMETHEUS_URL: prometheus.origin,
      PROMETHEUS_NAMESPACE: "hyp2",
    });

    const operational = await queryGatewaySandboxes(config, timeoutMs);
    const homepage = await queryHomepagePlatformOverview(
      prometheus.origin,
      undefined,
      timeoutMs,
      config,
      timeoutMs,
    );
    const usage = await queryUsageSandboxMetrics(config, timeoutMs, 7);

    expect(operational.active_sandboxes).toBe(6);
    expect(
      operational.hourly_active_sandboxes?.every((point) => point.count === 6),
    ).toBe(true);
    expect(operational.hourly_active_sandboxes?.length).toBeGreaterThan(0);
    expect(homepage.sandboxStatuses).toMatchObject({
      available: true,
      total: 6,
    });
    expect(usage.active_sandboxes).toBe(6);
    expect(prometheus.unsupported).toEqual([]);
  });
});

describe("metrics failure reporting", () => {
  afterEach(() => {
    setMetricsFailureReporter(undefined);
  });

  it("reports failed requests without the query, URL, or credentials", async () => {
    const failures: MetricsRequestFailure[] = [];
    setMetricsFailureReporter((failure) => {
      failures.push(failure);
    });
    const unreachable = await stub([]);
    const origin = unreachable.origin;
    await unreachable.close();
    stubs.splice(stubs.indexOf(unreachable), 1);
    const config = loadConfig(fleetEnv(origin));

    const sandboxes = await queryGatewaySandboxes(
      { ...config, prometheusUrl: origin },
      timeoutMs,
    ).catch(() => undefined);
    expect(sandboxes).toBeUndefined();
    await queryOidcClientSync(controlPlaneMetricsSource(config), timeoutMs);

    expect(failures.length).toBeGreaterThan(0);
    expect(
      failures.some(
        (failure) =>
          failure.source === "FLEET_PROMETHEUS" &&
          failure.endpoint === "/api/v1/query",
      ),
    ).toBe(true);
    expect(failures.some((failure) => failure.source === "PROMETHEUS")).toBe(
      true,
    );
    for (const failure of failures) {
      expect(JSON.stringify(failure)).not.toContain(origin);
      expect(JSON.stringify(failure)).not.toContain("hypershell_instance");
    }
  });

  it("reports HTTP errors but not absent series", async () => {
    const failures: MetricsRequestFailure[] = [];
    setMetricsFailureReporter((failure) => {
      failures.push(failure);
    });
    const empty = await stub([]);

    await expect(
      queryCertificateHealth(empty.origin, timeoutMs),
    ).rejects.toThrow();
    expect(failures).toEqual([]);

    const failing = createServer((_request, response) => {
      response.statusCode = 503;
      response.end();
    });
    servers.push(failing);
    await new Promise<void>((resolve) =>
      failing.listen(0, "127.0.0.1", resolve),
    );
    const address = failing.address();
    if (address === null || typeof address === "string") {
      throw new Error("expected tcp listener address");
    }
    await expect(
      queryCertificateHealth(
        `http://127.0.0.1:${String(address.port)}`,
        timeoutMs,
      ),
    ).rejects.toThrow();
    expect(failures.length).toBeGreaterThan(0);
    expect(failures[0]).toMatchObject({
      source: "PROMETHEUS",
      message: "Metrics endpoint returned HTTP 503",
    });
  });
});
