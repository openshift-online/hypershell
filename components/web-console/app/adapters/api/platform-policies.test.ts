import { SDKAPIError } from "@openshift-online/hypershell-sdk";
import { describe, expect, it } from "vitest";

import {
  createPlatformPolicyControlPlaneAdapter,
  platformPolicyFailureKindForStatus,
  policyGatewaySearchMaxLength,
  toPlatformPolicy,
} from "./platform-policies";
import type { PolicyTransport } from "./policy-transport";

const context = { correlationId: "correlation-1" };

function apiError(status: number, reason = "failed") {
  return new SDKAPIError({
    code: "error",
    href: "",
    id: "",
    kind: "Error",
    operation_id: "op-1",
    reason,
    status_code: status,
  });
}

function transport(responses: unknown[]): {
  calls: Parameters<PolicyTransport["request"]>[];
  factory: (correlationId: string) => PolicyTransport;
} {
  const calls: Parameters<PolicyTransport["request"]>[] = [];
  return {
    calls,
    factory: () => ({
      request: (...args) => {
        calls.push(args);
        const next = responses.shift();
        return next instanceof Error
          ? Promise.reject(next)
          : Promise.resolve(next);
      },
    }),
  };
}

const apiPolicy = {
  built_in: false,
  cedar: "forbid (principal, action, resource) when { context.gpuCount > 1 };",
  effective_mode: "audit",
  enforcement_mode: "audit",
  id: "policy-1",
  name: "gpu",
  rendered: [
    {
      bounds: [
        {
          display: "1",
          field: "gpuCount",
          label: "GPU count",
          op: ">",
          text: "GPU count: at most 1",
          value: 1,
        },
      ],
      cedar: "forbid ...",
      recognized: true,
      summary: ["GPU count: at most 1"],
    },
  ],
  status: {
    findings_last_24h: { would_add_defaults: 4, would_reject: 3 },
    rollout: { applied: 7, pending: 5, total: 13, unsupported: 1 },
  },
  target: { all: true, exclude: ["gw-2"] },
  user_message: "Use one GPU.",
};

describe("platform policy API adapter", () => {
  // Verifies: WEB-PADM-10
  it("maps transport failures to typed operation errors", () => {
    expect(platformPolicyFailureKindForStatus(403)).toBe("denied");
    expect(platformPolicyFailureKindForStatus(401)).toBe("denied");
    expect(platformPolicyFailureKindForStatus(409)).toBe("conflicted");
    expect(platformPolicyFailureKindForStatus(400)).toBe("invalid");
    expect(platformPolicyFailureKindForStatus(404)).toBe("not-found");
    expect(platformPolicyFailureKindForStatus(503)).toBe("unavailable");
    expect(platformPolicyFailureKindForStatus(418)).toBe("unknown");
  });

  // Verifies: WEB-PADM-10
  it("raises a conflicted error for a 409 save and a denied error for a 403", async () => {
    const { factory } = transport([apiError(409), apiError(403)]);
    const adapter = createPlatformPolicyControlPlaneAdapter(factory);

    await expect(
      adapter.updatePolicy("policy-1", { enforcementMode: "enforce" }, context),
    ).rejects.toMatchObject({ kind: "conflicted", operationId: "op-1" });
    await expect(
      adapter.updateSettings("enforce", context),
    ).rejects.toMatchObject({ kind: "denied" });
  });

  it("keeps the validation reason only for invalid writes", async () => {
    const { factory } = transport([apiError(400, "permit is not allowed")]);
    const adapter = createPlatformPolicyControlPlaneAdapter(factory);
    await expect(
      adapter.createPolicy(
        {
          cedar: "permit (principal, action, resource);",
          description: "",
          documentationUrl: "",
          name: "p",
          target: { all: false, exclude: [], gatewayIds: ["gw-1"] },
          userMessage: "m",
        },
        context,
      ),
    ).rejects.toMatchObject({
      kind: "invalid",
      reason: "permit is not allowed",
    });
  });

  // Verifies: WEB-PADM-02, UIS-PERF-02.04
  it("maps a policy with server-computed rollout counts, findings, and target", () => {
    const policy = toPlatformPolicy(apiPolicy);
    expect(policy.target).toEqual({
      all: true,
      exclude: ["gw-2"],
      gatewayIds: [],
    });
    expect(policy.rollout).toEqual({
      applied: 7,
      pending: 5,
      total: 13,
      unsupported: 1,
    });
    expect("gateways" in policy).toBe(false);
    expect(policy.findingsLast24h).toEqual({
      wouldAddDefaults: 4,
      wouldReject: 3,
    });
    expect(policy.rendered[0]?.bounds[0]?.field).toBe("gpuCount");
  });

  // Verifies: WEB-PADM-02.02, UIS-PERF-02.01
  it("pages through the policy list without any gateway lookup", async () => {
    const { calls, factory } = transport([{ items: [apiPolicy], total: 1 }]);
    const adapter = createPlatformPolicyControlPlaneAdapter(factory);

    const policies = await adapter.listPolicies(context);

    expect(calls).toHaveLength(1);
    expect(calls[0]?.[0]).toBe("GET");
    expect(calls[0]?.[1]).toBe(
      "/api/hypershell/ext/platform_gateway_policies?page=1&size=100&orderBy=name%20asc",
    );
    expect(policies[0]?.rollout.total).toBe(13);
  });

  // Verifies: WEB-PADM-04.02, WEB-PADM-04.03, UIS-PERF-02.05
  it("reads one page of the gateways sub-collection with server search, filter, and sort", async () => {
    const { calls, factory } = transport([
      {
        items: [
          {
            condition: "Pending",
            effective_mode: "audit",
            gateway_id: "gw-1",
            gateway_name: "edge-lab",
            non_compliant_sandbox_count: 2,
            would_reject_24h: 4,
          },
          { condition: "Applied", gateway_id: "gw-2" },
        ],
        page: 2,
        size: 20,
        total: 500,
      },
      { items: [], page: 1, size: 10, total: 0 },
    ]);
    const adapter = createPlatformPolicyControlPlaneAdapter(factory);

    const page = await adapter.listPolicyGateways(
      "policy-1",
      {
        condition: "pending",
        direction: "desc",
        page: 2,
        search: "team's_a",
        size: 20,
        sortField: "would_reject_24h",
      },
      context,
    );
    await adapter.listPolicyGateways(
      "policy-1",
      { page: 1, search: "x".repeat(500), size: 10 },
      context,
    );

    expect(calls).toHaveLength(2);
    const url = new URL(String(calls[0]?.[1]), "https://console.example");
    expect(url.pathname).toBe(
      "/api/hypershell/ext/platform_gateway_policies/policy-1/gateways",
    );
    expect(url.searchParams.get("page")).toBe("2");
    expect(url.searchParams.get("size")).toBe("20");
    expect(url.searchParams.get("orderBy")).toBe("would_reject_24h desc");
    expect(url.searchParams.get("search")).toBe(
      "(gateway_name ilike '%team''s\\_a%' or gateway_id ilike '%team''s\\_a%') and condition = 'Pending'",
    );
    expect(page).toMatchObject({ page: 2, size: 20, total: 500 });
    expect(page.items[0]).toMatchObject({
      condition: "pending",
      gatewayId: "gw-1",
      gatewayName: "edge-lab",
      nonCompliantSandboxCount: 2,
      wouldReject24h: 4,
    });
    expect(page.items[1]?.gatewayName).toBeUndefined();
    const bounded = new URL(String(calls[1]?.[1]), "https://console.example");
    expect(bounded.searchParams.get("orderBy")).toBe("gateway_name asc");
    expect(bounded.searchParams.get("search")).toContain(
      `'%${"x".repeat(policyGatewaySearchMaxLength)}%'`,
    );
    expect(String(calls[1]?.[1]).length).toBeLessThan(2048);
  });

  // Verifies: WEB-PADM-03, PLAT-PGP-24
  it("reads the global and per-policy enforcement impact summaries", async () => {
    const summary = {
      affected_gateways: 3,
      gateways: 500,
      pending_gateways: 2,
      top_gateways: [
        {
          condition: "Unsupported",
          gateway_id: "gw-1",
          message: "VM driver",
          would_reject_24h: 9,
        },
        {
          condition: "Applied",
          gateway_id: "gw-2",
          gateway_name: "payments",
          would_reject_24h: 4,
        },
      ],
      unsupported_gateways: 1,
      would_add_defaults_24h: 41,
      would_reject_24h: 12,
    };
    const { calls, factory } = transport([summary, summary]);
    const adapter = createPlatformPolicyControlPlaneAdapter(factory);

    const global = await adapter.getEnforcementImpact(context);
    await adapter.getPolicyEnforcementImpact("policy/1", context);

    expect(calls.map((call) => call[1])).toEqual([
      "/api/hypershell/ext/platform_gateway_policies/enforcement_impact",
      "/api/hypershell/ext/platform_gateway_policies/policy%2F1/enforcement_impact",
    ]);
    expect(global).toMatchObject({
      affectedGateways: 3,
      gateways: 500,
      pendingGateways: 2,
      unsupportedGateways: 1,
      wouldAddDefaults24h: 41,
      wouldReject24h: 12,
    });
    expect(global.topGateways[0]).toEqual({
      condition: "unsupported",
      gatewayId: "gw-1",
      message: "VM driver",
      wouldReject24h: 9,
    });
    expect(global.topGateways[1]?.gatewayName).toBe("payments");
  });

  it("sends settings, findings, delete, and evaluate requests", async () => {
    const { calls, factory } = transport([
      {
        defaults: { cpu_request: "500m" },
        mode: "enforce",
        schema_version: "v1",
      },
      {
        items: [
          {
            gateway_id: "gw-1",
            gateway_name: "edge-lab",
            id: "f1",
            outcome: "would_add_defaults",
          },
        ],
        total: 1,
      },
      undefined,
      {
        denial_text: "Rejected",
        diagnostics: [
          { line: 2, message: "bad", statement: 1, suggestion: "fix" },
        ],
        forbids_defaults: true,
        rejecting_statements: [1],
        rendered: [],
        sample_allowed: false,
        valid: true,
      },
    ]);
    const adapter = createPlatformPolicyControlPlaneAdapter(factory);

    const settings = await adapter.getSettings(context);
    const findings = await adapter.listFindings(
      "policy-1",
      { gatewayId: "gw-1", outcome: "would-reject", page: 2, size: 10 },
      context,
    );
    await adapter.deletePolicy("policy-1", context);
    const evaluation = await adapter.evaluatePolicy(
      {
        cedar: "forbid",
        name: "p",
        request: { cpuRequest: " 8 ", gpuCount: 2, roles: ["dev"] },
      },
      context,
    );

    expect(settings).toMatchObject({
      defaults: { cpuRequest: "500m" },
      mode: "enforce",
    });
    expect(calls[1]?.[1]).toContain("gateway_id=gw-1");
    expect(calls[1]?.[1]).toContain("outcome=would_reject");
    expect(calls[1]?.[1]).toContain("orderBy=occurred_at+desc");
    expect(findings.items[0]?.outcome).toBe("would-add-defaults");
    expect(findings.items[0]?.gatewayName).toBe("edge-lab");
    expect(calls[2]?.[0]).toBe("DELETE");
    expect(calls[3]?.[2]?.body).toMatchObject({
      sample: { cpu_request: "8", gpu_count: 2, roles: ["dev"] },
    });
    expect(evaluation).toMatchObject({
      forbidsDefaults: true,
      requestAllowed: false,
      valid: true,
    });
    expect(evaluation.diagnostics[0]?.suggestion).toBe("fix");
  });

  it("orders findings by occurrence time in the requested direction (WEB-PADM-04.04)", async () => {
    const { calls, factory } = transport([{ items: [], total: 0 }]);
    const adapter = createPlatformPolicyControlPlaneAdapter(factory);

    await adapter.listFindings(
      "policy-1",
      { order: "asc", page: 1, size: 20 },
      context,
    );

    expect(calls[0]?.[1]).toContain("orderBy=occurred_at+asc");
  });
});
