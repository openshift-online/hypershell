import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import {
  apiServerInstanceMax,
  apiServerInstanceScalar,
  apiServerInstanceVector,
  apiServerPerGatewayTotal,
  apiServerPhaseTotal,
  apiServerPhaseTotals,
  controlPlanePerClusterMin,
  controlPlanePerClusterTotal,
  controlPlanePerGatewayTotal,
  seriesSelector,
} from "../src/promql-aggregation.js";
import { sharedActiveSandboxFixture } from "./prometheus-fixture-stub.js";
import {
  evaluatePromql,
  evaluatePromqlScalar,
  type FixtureSeries,
} from "./promql-eval.js";

const gatewayA = "openshell-aaaaaaaaaaaaaaaa";
const gatewayB = "openshell-bbbbbbbbbbbbbbbb";
const gatewayC = "openshell-cccccccccccccccc";

/** Two scrape copies (API-server or control-plane replicas) of each series. */
function replicated(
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

// API-server phase gauge: two replicas, two managed clusters, plus another
// instance in the same Prometheus.
const phaseSeries: FixtureSeries[] = [
  ...replicated("hypershell_gateways_total", [
    {
      labels: {
        namespace: "inst-b",
        managed_cluster: "spoke0",
        phase: "Running",
      },
      value: 2,
    },
    {
      labels: {
        namespace: "inst-b",
        managed_cluster: "spoke0",
        phase: "Failed",
      },
      value: 1,
    },
    {
      labels: {
        namespace: "inst-b",
        managed_cluster: "spoke1",
        phase: "Running",
      },
      value: 3,
    },
  ]),
  {
    labels: {
      __name__: "hypershell_gateways_total",
      namespace: "inst-a",
      managed_cluster: "spoke0",
      phase: "Running",
      pod: "replica-c",
    },
    value: 7,
  },
];

// API-server instance gauges: one value per instance, copied by each replica.
const instanceSeries: FixtureSeries[] = replicated(
  "hypershell_managed_clusters_inventory_total",
  [
    { labels: { namespace: "inst-b", status: "Ready" }, value: 4 },
    { labels: { namespace: "inst-b", status: "Failed" }, value: 1 },
  ],
);

// Control-plane gauges: three control planes (one per managed cluster), each
// with two replicas, and two gateways on one managed cluster.
const controlPlaneSeries: FixtureSeries[] = [
  ...replicated("gateway_sandbox_total", [
    {
      labels: {
        hypershell_cluster_id: "cluster-1",
        gateway_namespace: gatewayA,
      },
      value: 3,
    },
    {
      labels: {
        hypershell_cluster_id: "cluster-1",
        gateway_namespace: gatewayB,
      },
      value: 2,
    },
    {
      labels: {
        hypershell_cluster_id: "cluster-2",
        gateway_namespace: gatewayC,
      },
      value: 4,
    },
  ]),
  ...replicated("gateway_sandbox_idle", [
    { labels: { hypershell_cluster_id: "cluster-1" }, value: 3 },
    { labels: { hypershell_cluster_id: "cluster-2" }, value: 0 },
    { labels: { hypershell_cluster_id: "cluster-3" }, value: 5 },
  ]),
  ...replicated("gateway_certificate_days_to_expiry_min", [
    { labels: { hypershell_cluster_id: "cluster-1" }, value: 10 },
    { labels: { hypershell_cluster_id: "cluster-2" }, value: 4 },
    { labels: { hypershell_cluster_id: "cluster-3" }, value: 30 },
  ]),
];

describe("API-server aggregation helpers (GTW-ATTR-04)", () => {
  it("builds the documented per-gateway, phase, and instance forms", () => {
    expect(
      apiServerPerGatewayTotal("hypershell_gateways_active_sandboxes_total", {
        instanceNamespace: "inst-b",
      }),
    ).toBe(
      'sum(max by (managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{namespace="inst-b"}))',
    );
    expect(
      apiServerPerGatewayTotal("hypershell_gateways_active_sandboxes_total"),
    ).toBe(
      "sum(max by (namespace, managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total))",
    );
    expect(
      apiServerPerGatewayTotal("hypershell_gateways_active_sandboxes_total", {
        instanceNamespace: "inst-b",
        gatewayNamespaces: [gatewayA, gatewayB],
      }),
    ).toBe(
      `sum(max by (managed_cluster, gateway_namespace) (hypershell_gateways_active_sandboxes_total{namespace="inst-b",gateway_namespace=~"${gatewayA}|${gatewayB}"}))`,
    );
    expect(
      apiServerPhaseTotals("hypershell_gateways_total", {
        instanceNamespace: "inst-b",
      }),
    ).toBe(
      'sum by (phase) (max by (managed_cluster, phase) (hypershell_gateways_total{namespace="inst-b"}))',
    );
    expect(
      apiServerPhaseTotal("hypershell_gateways_total", {
        instanceNamespace: "inst-b",
      }),
    ).toBe(
      'sum(max by (managed_cluster, phase) (hypershell_gateways_total{namespace="inst-b"}))',
    );
    expect(
      apiServerInstanceScalar("hypershell_registered_users_total", "inst-b"),
    ).toBe('max(hypershell_registered_users_total{namespace="inst-b"})');
    expect(apiServerInstanceScalar("hypershell_registered_users_total")).toBe(
      "hypershell_registered_users_total",
    );
    expect(
      apiServerInstanceVector(
        "hypershell_managed_clusters_inventory_total",
        ["status"],
        "inst-b",
      ),
    ).toBe(
      'max by (status) (hypershell_managed_clusters_inventory_total{namespace="inst-b"})',
    );
    expect(apiServerInstanceMax("hypershell_users_total")).toBe(
      "max(hypershell_users_total)",
    );
  });

  // Verifies: OBS-GMD-10.01
  it("counts the shared fixture once per gateway for each instance", () => {
    const series = sharedActiveSandboxFixture();
    const metric = "hypershell_gateways_active_sandboxes_total";
    expect(
      evaluatePromqlScalar(
        apiServerPerGatewayTotal(metric, { instanceNamespace: "hyp2" }),
        series,
      ),
    ).toBe(6);
    expect(
      evaluatePromqlScalar(
        apiServerPerGatewayTotal(metric, { instanceNamespace: "hyp0" }),
        series,
      ),
    ).toBe(9);
    // Without an instance namespace, instances stay distinct entities.
    expect(evaluatePromqlScalar(apiServerPerGatewayTotal(metric), series)).toBe(
      15,
    );
    // A plain sum counts each replica copy.
    expect(
      evaluatePromqlScalar(`sum(${metric}{namespace="hyp2"})`, series),
    ).toBe(12);
  });

  it("deduplicates phase gauges per managed cluster before summing", () => {
    const totals = evaluatePromql(
      apiServerPhaseTotals("hypershell_gateways_total", {
        instanceNamespace: "inst-b",
      }),
      phaseSeries,
    );
    expect(
      Object.fromEntries(
        totals.map((sample) => [sample.labels.phase, sample.value]),
      ),
    ).toEqual({ Failed: 1, Running: 5 });
    expect(
      evaluatePromqlScalar(
        apiServerPhaseTotal("hypershell_gateways_total", {
          instanceNamespace: "inst-b",
        }),
        phaseSeries,
      ),
    ).toBe(6);
    expect(
      evaluatePromqlScalar(
        apiServerPhaseTotal("hypershell_gateways_total"),
        phaseSeries,
      ),
    ).toBe(13);
  });

  it("reads one instance value from replicated instance gauges", () => {
    const vector = evaluatePromql(
      apiServerInstanceVector(
        "hypershell_managed_clusters_inventory_total",
        ["status"],
        "inst-b",
      ),
      instanceSeries,
    );
    expect(
      Object.fromEntries(
        vector.map((sample) => [sample.labels.status, sample.value]),
      ),
    ).toEqual({ Failed: 1, Ready: 4 });
    expect(
      evaluatePromqlScalar(
        apiServerInstanceMax(
          "hypershell_managed_clusters_inventory_total",
          "inst-b",
        ),
        instanceSeries,
      ),
    ).toBe(4);
  });
});

describe("control-plane aggregation helpers (OBS-CPL-13)", () => {
  it("builds the documented per-gateway, per-cluster, and minimum forms", () => {
    expect(controlPlanePerGatewayTotal("gateway_sandbox_total")).toBe(
      "sum(max by (hypershell_cluster_id, gateway_namespace) (gateway_sandbox_total))",
    );
    expect(
      controlPlanePerGatewayTotal("gateway_sandbox_total", {
        gatewayNamespaces: [],
      }),
    ).toBe(
      'sum(max by (hypershell_cluster_id, gateway_namespace) (gateway_sandbox_total{gateway_namespace=""}))',
    );
    expect(controlPlanePerClusterTotal("gateway_sandbox_idle")).toBe(
      "sum(max by (hypershell_cluster_id) (gateway_sandbox_idle))",
    );
    expect(
      controlPlanePerClusterMin("gateway_certificate_days_to_expiry_min"),
    ).toBe(
      "min(max by (hypershell_cluster_id) (gateway_certificate_days_to_expiry_min))",
    );
  });

  it("adds every gateway of every control plane once", () => {
    expect(
      evaluatePromqlScalar(
        controlPlanePerGatewayTotal("gateway_sandbox_total"),
        controlPlaneSeries,
      ),
    ).toBe(9);
    expect(
      evaluatePromqlScalar(
        controlPlanePerGatewayTotal("gateway_sandbox_total", {
          gatewayNamespaces: [gatewayA, gatewayC],
        }),
        controlPlaneSeries,
      ),
    ).toBe(7);
    // No authorized gateway: no series, never a fleet total.
    expect(
      evaluatePromql(
        controlPlanePerGatewayTotal("gateway_sandbox_total", {
          gatewayNamespaces: [],
        }),
        controlPlaneSeries,
      ),
    ).toEqual([]);
  });

  it("adds per-cluster counts and takes the fleet minimum once per cluster", () => {
    expect(
      evaluatePromqlScalar(
        controlPlanePerClusterTotal("gateway_sandbox_idle"),
        controlPlaneSeries,
      ),
    ).toBe(8);
    expect(
      evaluatePromqlScalar(
        controlPlanePerClusterMin("gateway_certificate_days_to_expiry_min"),
        controlPlaneSeries,
      ),
    ).toBe(4);
  });
});

describe("helper input validation", () => {
  it("rejects unsafe metric names, labels, and namespaces", () => {
    expect(() => seriesSelector('up"} or vector(1) #')).toThrow(
      "Invalid metric name",
    );
    expect(() =>
      seriesSelector("up", [{ label: "bad-label", value: "inst-b" }]),
    ).toThrow("Invalid metric label name");
    expect(() =>
      apiServerPerGatewayTotal("up", { instanceNamespace: 'x"} or up' }),
    ).toThrow("Invalid metrics namespace");
    expect(() =>
      controlPlanePerGatewayTotal("up", { gatewayNamespaces: ["Bad|.*"] }),
    ).toThrow("Invalid metrics namespace");
  });
});

// Verifies: OBS-GMD-10.02
describe("aggregation forms come only from the shared module", () => {
  const sourceRoot = fileURLToPath(new URL("../src/", import.meta.url));
  const helperModule = "promql-aggregation.ts";

  function sourceFiles(directory: string): string[] {
    return readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
      const fullPath = path.join(directory, entry.name);
      if (entry.isDirectory()) return sourceFiles(fullPath);
      return entry.name.endsWith(".ts") ? [fullPath] : [];
    });
  }

  /** Code lines only: comment lines may name the forms. */
  function codeLines(file: string): string[] {
    return readFileSync(file, "utf8")
      .split("\n")
      .filter((line) => !/^\s*(?:\/\/|\/\*|\*)/u.test(line));
  }

  // A PromQL `max` deduplication (`max(`, `max by (...) (`), not `Math.max(`
  // or a schema `.max(`, and a plain `sum` over an API-server or control-plane
  // gauge.
  const dedupeForm = /(?<![.\w])max(?:\s+by\s*\([^)]*\))?\s*\(/u;
  const plainGaugeSum =
    /\bsum(?:\s+by\s*\([^)]*\))?\s*\(\s*(?:hypershell_|gateway_sandbox_|gateway_certificate_|oidc_client_)/u;

  it("finds no deduplication or plain gauge sum outside the helper module", () => {
    const offenders = sourceFiles(sourceRoot)
      .filter((file) => path.basename(file) !== helperModule)
      .flatMap((file) =>
        codeLines(file)
          .filter((line) => dedupeForm.test(line) || plainGaugeSum.test(line))
          .map((line) => `${path.relative(sourceRoot, file)}: ${line.trim()}`),
      );
    expect(offenders).toEqual([]);
  });

  it("detects a hand-written form", () => {
    expect(
      dedupeForm.test(
        'return "sum(max by (managed_cluster) (hypershell_gateways_total))";',
      ),
    ).toBe(true);
    expect(plainGaugeSum.test('"sum(gateway_sandbox_idle)"')).toBe(true);
    expect(dedupeForm.test("Math.max(a, b)")).toBe(false);
    expect(dedupeForm.test("z.number().max(63)")).toBe(false);
  });
});
