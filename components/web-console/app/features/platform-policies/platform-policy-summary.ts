import type { PolicyMode } from "@openshift-online/hypershell-gateway-management-ui";

import type {
  PlatformPolicy,
  PlatformPolicyEnforcementImpact,
  PlatformPolicyFailureKind,
  PlatformPolicyTarget,
} from "../../application/platform-policies/platform-policy-types";

/*
 * Pure summaries for the admin list, toggle confirmation, and detail views.
 * Kept free of React so the impact numbers a confirmation shows are testable
 * on their own (WEB-PADM-03).
 */

export type PolicyTargetKind = "all" | "except" | "selected";

export function policyTargetSummary(target: PlatformPolicyTarget): {
  count: number;
  kind: PolicyTargetKind;
} {
  if (target.all) {
    return target.exclude.length
      ? { count: target.exclude.length, kind: "except" }
      : { count: 0, kind: "all" };
  }
  return { count: target.gatewayIds.length, kind: "selected" };
}

export type RolloutAppearance = "danger" | "good" | "warning";

/** Maps a rollout appearance to the canonical gateway status token. */
export const rolloutStatusToken: Readonly<Record<RolloutAppearance, string>> = {
  danger: "failed",
  good: "healthy",
  warning: "warning",
};

/**
 * Rollout counts of a policy from the server-computed `status.rollout`
 * (WEB-PADM-02, UIS-PERF-02 rule 4); no per-gateway rows are read.
 */
export function rolloutSummary(policy: Pick<PlatformPolicy, "rollout">) {
  const counted = policy.rollout;
  const total =
    counted.total || counted.applied + counted.pending + counted.unsupported;
  const appearance: RolloutAppearance = counted.unsupported
    ? "danger"
    : counted.pending
      ? "warning"
      : "good";
  return {
    applied: counted.applied,
    appearance,
    pending: counted.pending,
    total,
    unsupported: counted.unsupported,
  };
}

/** A gateway's name, or its id when the server omitted the name. */
export function gatewayLabel(gateway: {
  gatewayId: string;
  gatewayName?: string;
}): string {
  return gateway.gatewayName ?? gateway.gatewayId;
}

/** One row of the most-affected gateways table in an enforce confirmation. */
export interface GatewayImpact {
  gatewayId: string;
  label: string;
  message?: string;
  note?: "pending" | "unsupported";
  wouldReject: number;
}

/**
 * The at most 10 most affected gateways of a server-computed impact summary
 * (WEB-PADM-03, PLAT-PGP-24), labelled with the gateway id when the summary
 * omits the name.
 */
export function impactRows(
  impact: PlatformPolicyEnforcementImpact,
): readonly GatewayImpact[] {
  return impact.topGateways.slice(0, 10).map((gateway) => ({
    gatewayId: gateway.gatewayId,
    label: gatewayLabel(gateway),
    ...(gateway.condition === "unsupported" && gateway.message
      ? { message: gateway.message }
      : {}),
    ...(gateway.condition === "applied" ? {} : { note: gateway.condition }),
    wouldReject: gateway.wouldReject24h,
  }));
}

/** A dialog the admin opened from the list or detail view. */
export type PlatformPolicyDialog =
  | { kind: "delete"; policyId: string }
  | { kind: "global-mode"; to: PolicyMode }
  | { kind: "policy-mode"; policyId: string; to: PolicyMode };

/** A write the API refused or that failed; never retried automatically. */
export type PlatformPolicyWriteFailure = "conflicted" | "denied" | "failed";

export function writeFailureFor(
  kind: PlatformPolicyFailureKind,
): PlatformPolicyWriteFailure {
  return kind === "denied" || kind === "conflicted" ? kind : "failed";
}

export type PolicySortDirection = "asc" | "desc";

export function filterAndSortPolicies(
  policies: readonly PlatformPolicy[],
  filterText: string,
  direction: PolicySortDirection,
): readonly PlatformPolicy[] {
  const needle = filterText.trim().toLocaleLowerCase();
  return policies
    .filter((policy) => policy.name.toLocaleLowerCase().includes(needle))
    .sort((left, right) =>
      direction === "asc"
        ? left.name.localeCompare(right.name)
        : right.name.localeCompare(left.name),
    );
}
