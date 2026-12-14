import {
  defaultPlatformServiceAccountListRequest,
  isPlatformServiceAccountCostCenter,
  platformServiceAccountSearchMaxLength,
  platformServiceAccountFilterStatuses,
  platformServiceAccountPageSizes,
  platformServiceAccountSortFields,
  type PlatformServiceAccountFilterStatus,
  type PlatformServiceAccountListRequest,
  type PlatformServiceAccountPageSize,
  type PlatformServiceAccountSortField,
} from "../../application/platform-service-accounts/platform-service-account-types";

/** Detail page tabs kept in the validated `tab` parameter (WEB-PSA-02). */
export const platformServiceAccountDetailTabs = [
  "details",
  "owners",
  "gateways",
] as const;

export type PlatformServiceAccountDetailTab =
  (typeof platformServiceAccountDetailTabs)[number];

function isOneOf<Value extends string>(
  values: readonly Value[],
  candidate: string | null,
): candidate is Value {
  return (
    candidate !== null && (values as readonly string[]).includes(candidate)
  );
}

/** Reads the selected tab; a missing or invalid value selects Details. */
export function parsePlatformServiceAccountDetailTab(
  params: URLSearchParams,
): PlatformServiceAccountDetailTab {
  const tab = params.get("tab");
  return isOneOf(platformServiceAccountDetailTabs, tab) ? tab : "details";
}

/**
 * Reads the page. At most 9 digits are accepted, so the page stays a safe
 * integer that the API accepts and the request URL stays bounded.
 */
function parsePage(value: string | null): number {
  if (value === null || !/^\d{1,9}$/u.test(value)) {
    return defaultPlatformServiceAccountListRequest.page;
  }
  const page = Number.parseInt(value, 10);
  return page >= 1 ? page : defaultPlatformServiceAccountListRequest.page;
}

/**
 * Reads the search text. Text longer than the console maximum is invalid and
 * falls back to the default, so a request URL stays bounded (UIS-PERF-02).
 */
function parseSearch(value: string | null): string {
  return value !== null && value.length <= platformServiceAccountSearchMaxLength
    ? value
    : defaultPlatformServiceAccountListRequest.search;
}

/**
 * Reads the exact cost center filter. A value outside the PLAT-PSA cost center
 * format can never match an account, so it falls back to the default.
 */
function parseCostCenter(value: string | null): string {
  return value !== null && isPlatformServiceAccountCostCenter(value)
    ? value
    : defaultPlatformServiceAccountListRequest.costCenter;
}

function parseSize(value: string | null): PlatformServiceAccountPageSize {
  const size = value === null ? Number.NaN : Number(value);
  return (
    platformServiceAccountPageSizes.find((option) => option === size) ??
    defaultPlatformServiceAccountListRequest.size
  );
}

/**
 * Reads the collection state from validated URL search parameters
 * (WEB-PSA-02, WEB-DATA-02). An invalid value falls back to its default.
 */
export function parsePlatformServiceAccountListState(
  params: URLSearchParams,
): PlatformServiceAccountListRequest {
  const status = params.get("status");
  const sort = params.get("sort");
  const order = params.get("order");
  return {
    costCenter: parseCostCenter(params.get("cost_center")),
    order:
      order === "asc" || order === "desc"
        ? order
        : defaultPlatformServiceAccountListRequest.order,
    page: parsePage(params.get("page")),
    search: parseSearch(params.get("search")),
    size: parseSize(params.get("size")),
    sort: isOneOf<PlatformServiceAccountSortField>(
      platformServiceAccountSortFields,
      sort,
    )
      ? sort
      : defaultPlatformServiceAccountListRequest.sort,
    ...(isOneOf<PlatformServiceAccountFilterStatus>(
      platformServiceAccountFilterStatuses,
      status,
    )
      ? { status }
      : {}),
  };
}

/**
 * Writes the collection state to URL search parameters, omitting every value
 * that equals its default (WEB-PSA-02). Unrelated parameters are kept.
 */
export function writePlatformServiceAccountListState(
  previous: URLSearchParams,
  state: PlatformServiceAccountListRequest,
): URLSearchParams {
  const next = new URLSearchParams(previous);
  const defaults = defaultPlatformServiceAccountListRequest;
  const entries: readonly [string, string, string][] = [
    ["search", state.search, defaults.search],
    ["status", state.status ?? "", ""],
    ["cost_center", state.costCenter, defaults.costCenter],
    ["sort", state.sort, defaults.sort],
    ["order", state.order, defaults.order],
    ["page", String(state.page), String(defaults.page)],
    ["size", String(state.size), String(defaults.size)],
  ];
  for (const [name, value, fallback] of entries) {
    if (value === fallback) {
      next.delete(name);
    } else {
      next.set(name, value);
    }
  }
  return next;
}

/** True when a search or filter is active (WEB-PSA-06 filtered empty). */
export function hasActivePlatformServiceAccountFilters(
  state: PlatformServiceAccountListRequest,
): boolean {
  return (
    state.search.trim().length > 0 ||
    state.costCenter.trim().length > 0 ||
    state.status !== undefined
  );
}
