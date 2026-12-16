import type { CiTrustListRequest } from "../application/ci-trust-types";

/**
 * Query keys of the CI trusts tab (WEB-CIT-11). They hold the gateway ID and
 * every request parameter, and never a subject value, an event name, or the
 * workflow hint (WEB-CIT-12).
 */
export function ciTrustQueryRoot(gatewayId: string) {
  return ["gateways", "ci-trusts", gatewayId] as const;
}

export function ciTrustListQueryRoot(gatewayId: string) {
  return [...ciTrustQueryRoot(gatewayId), "list"] as const;
}

export function ciTrustListQueryKey(
  gatewayId: string,
  request: CiTrustListRequest,
) {
  return [
    ...ciTrustListQueryRoot(gatewayId),
    { page: request.page, size: request.size },
  ] as const;
}

export function ciTrustOptionsQueryKey(gatewayId: string) {
  return [...ciTrustQueryRoot(gatewayId), "options"] as const;
}

/** Stale time of the list and the options (WEB-GLIS-21). */
export const ciTrustStaleMilliseconds = 5_000;

/** Refetch interval while a visible row is Setting up (WEB-CIT-11). */
export const ciTrustSettingUpPollMilliseconds = 10_000;

/**
 * Query key of the `Repository` fields of the source links (WEB-UIEX-10). It
 * holds only the `Repository` ID, so the expanded rows of one `Repository`
 * share one request.
 */
export function repositoryLinkContextQueryKey(repositoryId: string) {
  return ["repository-link-context", repositoryId] as const;
}

/** Stale time of the `Repository` read of the source links (WEB-UIEX-10). */
export const repositoryLinkContextStaleMilliseconds = 5 * 60_000;
