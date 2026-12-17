import type {
  PlatformPolicyFindingsRequest,
  PlatformPolicyGatewaysRequest,
} from "../../application/platform-policies/platform-policy-types";

/** Query keys for the platform policy admin panel (WEB-PADM-11). */
export const platformPolicyQueryRoot = ["platform-policies"] as const;

export const platformPolicyQueryKeys = {
  access: () => [...platformPolicyQueryRoot, "access"] as const,
  /**
   * The docs-page check (WEB-UDOC-03) answers `denied` for a `401` where the
   * standard check starts sign-in, so it must never share a cache entry with
   * the standard check. It sits under `access()` so prefix invalidations of
   * `access()` still refresh both.
   */
  accessInPage: () =>
    [...platformPolicyQueryRoot, "access", "in-page"] as const,
  detail: (policyId: string) =>
    [...platformPolicyQueryRoot, "detail", policyId] as const,
  evaluation: (fingerprint: string) =>
    [...platformPolicyQueryRoot, "evaluation", fingerprint] as const,
  findings: (policyId: string, request: PlatformPolicyFindingsRequest) =>
    [
      ...platformPolicyQueryRoot,
      "findings",
      policyId,
      request.gatewayId ?? "",
      request.outcome ?? "",
      request.order ?? "desc",
      request.page,
      request.size,
    ] as const,
  /**
   * One page of a policy's gateways sub-collection (PLAT-PGP-23). Search,
   * condition, sort, page, and size all take part in the identity.
   */
  gateways: (policyId: string, request: PlatformPolicyGatewaysRequest) =>
    [
      ...platformPolicyQueryRoot,
      "gateways",
      policyId,
      request.search ?? "",
      request.condition ?? "",
      request.sortField ?? "gateway_name",
      request.direction ?? "asc",
      request.page,
      request.size,
    ] as const,
  /** The global enforcement impact summary (PLAT-PGP-24). */
  impact: () => [...platformPolicyQueryRoot, "impact"] as const,
  list: () => [...platformPolicyQueryRoot, "list"] as const,
  /** One policy's enforcement impact summary (PLAT-PGP-24). */
  policyImpact: (policyId: string) =>
    [...platformPolicyQueryRoot, "impact", policyId] as const,
  settings: () => [...platformPolicyQueryRoot, "settings"] as const,
};

/** Page-size options of the policy gateways and findings tables (WEB-PADM-04). */
export const platformPolicyPageSizes = [10, 20, 50, 100] as const;

export const platformPolicyDefaultPageSize = 20;

/** Page size of the findings gateway-filter typeahead (WEB-PADM-04). */
export const platformPolicyGatewayOptionsSize = 10;

/** Debounce of the gateway search and typeahead (UIS-PERF-02). */
export const platformPolicySearchDebounceMilliseconds = 250;

/** Policies change only on administrator writes; refetch on focus. */
export const platformPolicyStaleMilliseconds = 30_000;
