import type { PolicyMode } from "@openshift-online/hypershell-gateway-management-ui";

import type { PlatformPolicy } from "../../application/platform-policies/platform-policy-types";
import { lastUrlStatePage } from "../../lib/url-state";
import type {
  PlatformPolicyListSortField,
  PlatformPolicyListState,
} from "./platform-policy-url-state";

/*
 * Search, sort, and paging of the policies list (WEB-PADM-02). The list
 * endpoint returns every policy, so these run on the loaded list and send no
 * request (WEB-PADM-02.03).
 */

export interface PlatformPolicyListView {
  /** The last page of the matching policies, at least 1. */
  lastPage: number;
  /** The matching policies on the selected page. */
  rows: readonly PlatformPolicy[];
  /** The number of matching policies. */
  total: number;
}

const enforcementRank: Readonly<Record<PolicyMode, number>> = {
  audit: 0,
  enforce: 1,
};

/**
 * The sort value of a counted column. Would reject does not apply to an
 * enforced policy, so that policy has no value.
 */
function sortValue(
  policy: PlatformPolicy,
  sort: Exclude<PlatformPolicyListSortField, "name">,
): number | undefined {
  switch (sort) {
    case "applied":
      return policy.rollout.applied;
    case "enforcement":
      return enforcementRank[policy.effectiveMode];
    case "would_reject":
      return policy.effectiveMode === "enforce"
        ? undefined
        : policy.findingsLast24h.wouldReject;
  }
}

function compareNames(left: PlatformPolicy, right: PlatformPolicy): number {
  return left.name.localeCompare(right.name) || left.id.localeCompare(right.id);
}

/**
 * Orders two policies. A policy without a value sorts after every policy with
 * one in both directions, and ties go by name ascending.
 */
function comparePolicies(
  left: PlatformPolicy,
  right: PlatformPolicy,
  state: Pick<PlatformPolicyListState, "order" | "sort">,
): number {
  const direction = state.order === "asc" ? 1 : -1;
  if (state.sort === "name") {
    return direction * compareNames(left, right);
  }
  const leftValue = sortValue(left, state.sort);
  const rightValue = sortValue(right, state.sort);
  if (leftValue === undefined || rightValue === undefined) {
    if (leftValue === rightValue) {
      return compareNames(left, right);
    }
    return leftValue === undefined ? 1 : -1;
  }
  return direction * (leftValue - rightValue) || compareNames(left, right);
}

/** The policies on the selected page of the searched and sorted list. */
export function platformPolicyListView(
  policies: readonly PlatformPolicy[],
  state: PlatformPolicyListState,
): PlatformPolicyListView {
  const needle = state.query.trim().toLocaleLowerCase();
  const matching = policies
    .filter((policy) => policy.name.toLocaleLowerCase().includes(needle))
    .sort((left, right) => comparePolicies(left, right, state));
  const start = (state.page - 1) * state.size;
  return {
    lastPage: lastUrlStatePage(matching.length, state.size),
    rows: matching.slice(start, start + state.size),
    total: matching.length,
  };
}
