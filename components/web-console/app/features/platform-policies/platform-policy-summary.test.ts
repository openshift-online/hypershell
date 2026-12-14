import { describe, expect, it } from "vitest";

import {
  baselinePolicy,
  globalEnforcementImpact,
  gpuPolicy,
  platformPolicies,
} from "./fixtures/platform-policy-fixtures";
import {
  filterAndSortPolicies,
  gatewayLabel,
  impactRows,
  policyTargetSummary,
  rolloutSummary,
  writeFailureFor,
} from "./platform-policy-summary";

describe("platform policy summaries", () => {
  // Verifies: WEB-PADM-03
  it("maps the server impact summary's most affected gateways", () => {
    const impact = globalEnforcementImpact();
    expect(
      impactRows(impact).map(({ gatewayId, note, wouldReject }) => [
        gatewayId,
        note,
        wouldReject,
      ]),
    ).toEqual([
      ["ml-training-gateway", "pending", 10],
      ["payments-gateway", undefined, 2],
      ["edge-lab-gateway", "unsupported", 0],
    ]);
    const unnamed = impactRows({
      ...impact,
      topGateways: [
        { condition: "applied", gatewayId: "gw-unnamed", wouldReject24h: 3 },
      ],
    });
    expect(unnamed[0]?.label).toBe("gw-unnamed");
  });

  // Verifies: WEB-PADM-03
  it("shows at most 10 gateways from an impact summary", () => {
    const topGateways = Array.from({ length: 12 }, (_, index) => ({
      condition: "applied" as const,
      gatewayId: `gw-${String(index)}`,
      wouldReject24h: 1,
    }));
    expect(
      impactRows({ ...globalEnforcementImpact(), topGateways }),
    ).toHaveLength(10);
  });

  // Verifies: WEB-PADM-02
  it("summarizes targets and server-computed rollout counts", () => {
    expect(policyTargetSummary(baselinePolicy().target)).toEqual({
      count: 0,
      kind: "all",
    });
    expect(policyTargetSummary(gpuPolicy().target)).toEqual({
      count: 2,
      kind: "except",
    });
    expect(
      policyTargetSummary({ all: false, exclude: [], gatewayIds: ["a"] }),
    ).toEqual({ count: 1, kind: "selected" });
    expect(rolloutSummary(baselinePolicy())).toMatchObject({
      appearance: "danger",
      applied: 2,
      total: 4,
    });
    expect(rolloutSummary(gpuPolicy())).toMatchObject({
      appearance: "good",
      applied: 12,
      total: 12,
    });
    expect(
      rolloutSummary({
        rollout: { applied: 7, pending: 6, total: 13, unsupported: 0 },
      }),
    ).toMatchObject({ appearance: "warning", applied: 7, total: 13 });
    expect(gatewayLabel({ gatewayId: "gw-1" })).toBe("gw-1");
    expect(gatewayLabel({ gatewayId: "gw-1", gatewayName: "payments" })).toBe(
      "payments",
    );
  });

  it("filters, sorts, and maps write failures", () => {
    const policies = platformPolicies();
    expect(
      filterAndSortPolicies(policies, "", "desc").map(({ name }) => name),
    ).toEqual(["sandbox-resource-baseline", "gpu-sandbox-cap"]);
    expect(filterAndSortPolicies(policies, "GPU", "asc")).toHaveLength(1);
    expect(writeFailureFor("denied")).toBe("denied");
    expect(writeFailureFor("conflicted")).toBe("conflicted");
    expect(writeFailureFor("unavailable")).toBe("failed");
  });
});
