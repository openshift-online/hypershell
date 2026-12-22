import type { PolicyMode } from "@openshift-online/hypershell-gateway-management-ui";

import type {
  PlatformPolicy,
  PlatformPolicyEnforcementImpact,
  PlatformPolicyFinding,
  PlatformPolicyGatewaysPage,
  PlatformPolicyGatewayStatus,
  PlatformPolicySettings,
} from "../../../application/platform-policies/platform-policy-types";

/*
 * Deterministic Storybook and test fixtures for platform policy rules. Never
 * imported by production modules.
 */

const action = 'action == OpenShell::Action::"CreateSandbox"';

export const baselineCedar = [
  `forbid (principal, ${action}, resource)`,
  "when { context.cpuRequestMillis < 250 || context.cpuRequestMillis > 4000 };",
  "",
  `forbid (principal, ${action}, resource)`,
  "when { context.cpuLimitMillis > 8000 };",
  "",
  `forbid (principal, ${action}, resource)`,
  "when { context.memoryRequestBytes < 536870912 || context.memoryRequestBytes > 17179869184 };",
  "",
  `forbid (principal, ${action}, resource)`,
  "when { context.memoryLimitBytes > 34359738368 };",
].join("\n");

export const gpuCedar = [
  `forbid (principal, ${action}, resource)`,
  "when { context.gpuCount > 1 }",
  'unless { principal.roles.contains("gpu-users") };',
].join("\n");

function bound(
  field: string,
  label: string,
  op: string,
  value: number,
  display: string,
) {
  const verb = op === ">" ? "at most" : "at least";
  return {
    display,
    field,
    label,
    op,
    text: `${label}: ${verb} ${display}`,
    value,
  };
}

function gateway(
  gatewayId: string,
  values: Partial<PlatformPolicyGatewayStatus>,
): PlatformPolicyGatewayStatus {
  return {
    condition: "applied",
    effectiveMode: "audit",
    gatewayId,
    gatewayName: gatewayId,
    nonCompliantSandboxCount: 0,
    wouldReject24h: 0,
    ...values,
  };
}

const extraGateways = [
  "analytics-gateway",
  "billing-gateway",
  "checkout-gateway",
  "data-platform-gateway",
  "design-gateway",
  "finance-gateway",
  "identity-gateway",
  "marketing-gateway",
  "mobile-gateway",
  "support-gateway",
];

export function baselinePolicy(
  globalMode: PolicyMode = "audit",
): PlatformPolicy {
  const effectiveMode = globalMode;
  return {
    builtIn: false,
    cedar: baselineCedar,
    description: "Shared-cluster capacity plan for sandboxes.",
    documentationUrl: "https://docs.example.com/hypershell/sandbox-resources",
    effectiveMode,
    enforcementMode: "audit",
    findingsLast24h: { wouldAddDefaults: 41, wouldReject: 12 },
    id: "policy-baseline",
    name: "sandbox-resource-baseline",
    rendered: [
      {
        bounds: [
          bound("cpuRequestMillis", "CPU request", "<", 250, "250m"),
          bound("cpuRequestMillis", "CPU request", ">", 4000, "4"),
        ],
        cedar: baselineCedar.split("\n\n")[0] ?? "",
        recognized: true,
        summary: ["CPU request: at least 250m", "CPU request: at most 4"],
      },
      {
        bounds: [bound("cpuLimitMillis", "CPU limit", ">", 8000, "8")],
        cedar: baselineCedar.split("\n\n")[1] ?? "",
        recognized: true,
        summary: ["CPU limit: at most 8"],
      },
      {
        bounds: [
          bound(
            "memoryRequestBytes",
            "Memory request",
            "<",
            536870912,
            "512Mi",
          ),
          bound(
            "memoryRequestBytes",
            "Memory request",
            ">",
            17179869184,
            "16Gi",
          ),
        ],
        cedar: baselineCedar.split("\n\n")[2] ?? "",
        recognized: true,
        summary: [
          "Memory request: at least 512Mi",
          "Memory request: at most 16Gi",
        ],
      },
      {
        bounds: [
          bound("memoryLimitBytes", "Memory limit", ">", 34359738368, "32Gi"),
        ],
        cedar: baselineCedar.split("\n\n")[3] ?? "",
        recognized: true,
        summary: ["Memory limit: at most 32Gi"],
      },
    ],
    rollout: { applied: 2, pending: 1, total: 4, unsupported: 1 },
    target: { all: true, exclude: [], gatewayIds: [] },
    updatedAt: "2026-11-18T15:00:00Z",
    userMessage:
      "Sandboxes on shared clusters must set CPU and memory within platform limits. Ask #hypershell-help for an exception.",
  };
}

export function gpuPolicy(): PlatformPolicy {
  return {
    builtIn: false,
    cedar: gpuCedar,
    effectiveMode: "enforce",
    enforcementMode: "enforce",
    findingsLast24h: { wouldAddDefaults: 0, wouldReject: 0 },
    id: "policy-gpu",
    name: "gpu-sandbox-cap",
    rendered: [{ bounds: [], cedar: gpuCedar, recognized: false, summary: [] }],
    rollout: { applied: 12, pending: 0, total: 12, unsupported: 0 },
    target: {
      all: true,
      exclude: ["ml-training-gateway", "edge-lab-gateway"],
      gatewayIds: [],
    },
    updatedAt: "2026-11-02T10:30:00Z",
    userMessage:
      "Sandboxes can use 1 GPU unless you are in gpu-users. Use an ML training gateway for larger jobs.",
  };
}

export function platformPolicies(
  globalMode: PolicyMode = "audit",
): readonly PlatformPolicy[] {
  return [baselinePolicy(globalMode), gpuPolicy()];
}

/**
 * `total` policies whose last `enforced` policies are enforced, for the sort
 * and paging of the policies list (WEB-PADM-02.03). Every audit-only policy
 * has a different would-reject count; the enforced policies carry larger
 * counts that the list must not sort by.
 */
export function manyPlatformPolicies(
  total: number,
  enforced: number,
): readonly PlatformPolicy[] {
  const audited = total - enforced;
  return Array.from({ length: total }, (_, index): PlatformPolicy => {
    const isEnforced = index >= audited;
    const number = String(index + 1).padStart(2, "0");
    return {
      ...baselinePolicy(),
      effectiveMode: isEnforced ? "enforce" : "audit",
      enforcementMode: isEnforced ? "enforce" : "audit",
      findingsLast24h: {
        wouldAddDefaults: 0,
        wouldReject: isEnforced ? 500 + index : (index * 7) % audited,
      },
      id: `policy-${number}`,
      name: `policy-${number}`,
      rollout: { applied: index % 6, pending: 0, total: 6, unsupported: 0 },
    };
  });
}

export function platformPolicySettings(
  mode: PolicyMode = "audit",
): PlatformPolicySettings {
  return {
    defaults: {
      cpuLimit: "2",
      cpuRequest: "500m",
      memoryLimit: "4Gi",
      memoryRequest: "1Gi",
    },
    mode,
    schemaVersion: "v1",
    updatedAt: "2026-11-10T09:00:00Z",
    updatedBy: "grace.hopper",
  };
}

/** The baseline policy's gateways sub-collection rows (PLAT-PGP-23). */
export function baselineGateways(
  globalMode: PolicyMode = "audit",
): readonly PlatformPolicyGatewayStatus[] {
  const effectiveMode = globalMode;
  return [
    gateway("edge-lab-gateway", {
      condition: "unsupported",
      effectiveMode,
      message: "The VM compute driver ignores per-sandbox CPU and memory.",
    }),
    gateway("ml-training-gateway", {
      condition: "pending",
      effectiveMode,
      message: "Waiting for the gateway to confirm revision r7.",
      revision: "r6",
      wouldReject24h: 10,
    }),
    gateway("payments-gateway", {
      effectiveMode,
      revision: "r7",
      wouldReject24h: 2,
    }),
    gateway("research-gateway", { effectiveMode, revision: "r7" }),
  ];
}

export function baselineGatewaysPage(
  globalMode: PolicyMode = "audit",
): PlatformPolicyGatewaysPage {
  const items = baselineGateways(globalMode);
  return { items, page: 1, size: 20, total: items.length };
}

/** The gpu policy's gateways, used by stories of the Gateways tab. */
export function gpuGateways(): readonly PlatformPolicyGatewayStatus[] {
  return ["payments-gateway", "research-gateway", ...extraGateways].map(
    (gatewayId) =>
      gateway(gatewayId, { effectiveMode: "enforce", revision: "r3" }),
  );
}

/** The global enforcement impact summary of the fixture fleet (PLAT-PGP-24). */
export function globalEnforcementImpact(): PlatformPolicyEnforcementImpact {
  return {
    affectedGateways: 2,
    gateways: 14,
    pendingGateways: 1,
    topGateways: [
      {
        condition: "pending",
        gatewayId: "ml-training-gateway",
        gatewayName: "ml-training-gateway",
        wouldReject24h: 10,
      },
      {
        condition: "applied",
        gatewayId: "payments-gateway",
        gatewayName: "payments-gateway",
        wouldReject24h: 2,
      },
      {
        condition: "unsupported",
        gatewayId: "edge-lab-gateway",
        gatewayName: "edge-lab-gateway",
        message: "The VM compute driver ignores per-sandbox CPU and memory.",
        wouldReject24h: 0,
      },
    ],
    unsupportedGateways: 1,
    wouldAddDefaults24h: 41,
    wouldReject24h: 12,
  };
}

/** The baseline policy's enforcement impact summary (PLAT-PGP-24). */
export function baselineEnforcementImpact(): PlatformPolicyEnforcementImpact {
  return { ...globalEnforcementImpact(), gateways: 4 };
}

/** A gateway id of the high-volume fixture (UIS-PERF-02, WEB-PADM-12). */
export function highVolumeGatewayId(index: number): string {
  return `gw-${String(index).padStart(4, "0")}`;
}

export const highVolumeGatewayCount = 500;

export const baselineFindings: readonly PlatformPolicyFinding[] = [
  {
    gatewayId: "payments-gateway",
    gatewayName: "payments-gateway",
    id: "finding-1",
    occurredAt: "2026-11-20T15:12:00Z",
    operation: "CreateSandbox",
    outcome: "would-reject",
    policyNames: ["sandbox-resource-baseline"],
    principalSubject: "lin.chen",
    requestSummary: { cpuRequestMillis: 100 },
  },
  {
    gatewayId: "payments-gateway",
    gatewayName: "payments-gateway",
    id: "finding-2",
    occurredAt: "2026-11-20T14:47:00Z",
    operation: "CreateSandbox",
    outcome: "would-add-defaults",
    policyNames: ["sandbox-resource-baseline"],
    principalSubject: "ada.lovelace",
    requestSummary: { cpuLimitMillis: 2000, memoryLimitBytes: 4294967296 },
  },
  {
    gatewayId: "payments-gateway",
    gatewayName: "payments-gateway",
    id: "finding-3",
    occurredAt: "2026-11-19T22:03:00Z",
    operation: "CreateSandbox",
    outcome: "would-reject",
    policyNames: ["sandbox-resource-baseline"],
    principalSubject: "sam.okafor",
    requestSummary: { memoryRequestBytes: 268435456 },
  },
];
