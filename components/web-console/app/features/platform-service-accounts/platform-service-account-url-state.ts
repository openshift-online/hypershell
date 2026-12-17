import {
  defaultPlatformServiceAccountListRequest,
  platformServiceAccountCostCenterMaxLength,
  platformServiceAccountCostCenterPattern,
  platformServiceAccountSearchMaxLength,
  platformServiceAccountFilterStatuses,
  platformServiceAccountPageSizes,
  platformServiceAccountSortFields,
  type PlatformServiceAccountListRequest,
  type PlatformServiceAccountPageSize,
  type PlatformServiceAccountSortOrder,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  enumParameter,
  optionalEnumParameter,
  pageParameter,
  pageSizeParameter,
  prefixUrlStateSchema,
  readUrlState,
  textParameter,
  writeUrlState,
} from "../../lib/url-state";

/** Detail page tabs kept in the validated `tab` parameter (WEB-PSA-02). */
export const platformServiceAccountDetailTabs = [
  "details",
  "owners",
  "gateways",
] as const;

export type PlatformServiceAccountDetailTab =
  (typeof platformServiceAccountDetailTabs)[number];

/** Default page size of the Gateways tab (WEB-PSA-02, WEB-PSA-20). */
export const platformServiceAccountGatewaysDefaultPageSize = 20;

/** The Gateways tab page and page size (WEB-PSA-02, WEB-PSA-20). */
export interface PlatformServiceAccountGatewaysPaging {
  page: number;
  size: PlatformServiceAccountPageSize;
}

const defaults = defaultPlatformServiceAccountListRequest;

const sortOrders: readonly PlatformServiceAccountSortOrder[] = ["asc", "desc"];

/**
 * The collection page parameters (WEB-PSA-02, WEB-DATA-05). A search longer
 * than the console maximum, and a cost center outside the PLAT-PSA format,
 * which can never match an account, fall back to the default, so a request
 * URL stays bounded (UIS-PERF-02 rule 1).
 */
const listUrlStateSchema = {
  costCenter: textParameter(
    "cost_center",
    platformServiceAccountCostCenterMaxLength,
    platformServiceAccountCostCenterPattern,
  ),
  order: enumParameter("order", sortOrders, defaults.order),
  page: pageParameter("page"),
  search: textParameter("search", platformServiceAccountSearchMaxLength),
  size: pageSizeParameter(
    "size",
    platformServiceAccountPageSizes,
    defaults.size,
  ),
  sort: enumParameter("sort", platformServiceAccountSortFields, defaults.sort),
  status: optionalEnumParameter("status", platformServiceAccountFilterStatuses),
};

/** The detail page tab, which has no prefix (WEB-PSA-02, WEB-DATA-05). */
const detailTabUrlStateSchema = {
  tab: enumParameter("tab", platformServiceAccountDetailTabs, "details"),
};

/**
 * The Gateways tab paging, with the `gateways-` prefix: `gateways-page` and
 * `gateways-size` (WEB-PSA-02, WEB-DATA-05).
 */
const gatewaysUrlStateSchema = prefixUrlStateSchema("gateways", {
  page: pageParameter("page"),
  size: pageSizeParameter(
    "size",
    platformServiceAccountPageSizes,
    platformServiceAccountGatewaysDefaultPageSize,
  ),
});

/** Reads the selected tab; a missing or invalid value selects Details. */
export function parsePlatformServiceAccountDetailTab(
  params: URLSearchParams,
): PlatformServiceAccountDetailTab {
  return readUrlState(detailTabUrlStateSchema, params).tab;
}

/**
 * Writes the selected tab; Details, the default, is written as no parameter.
 * Unrelated parameters are kept.
 */
export function writePlatformServiceAccountDetailTab(
  previous: URLSearchParams,
  tab: PlatformServiceAccountDetailTab,
): URLSearchParams {
  return writeUrlState(detailTabUrlStateSchema, previous, { tab });
}

/**
 * Reads the Gateways tab paging. A missing or invalid value selects page 1
 * and 20 rows per page.
 */
export function parsePlatformServiceAccountGatewaysPaging(
  params: URLSearchParams,
): PlatformServiceAccountGatewaysPaging {
  return readUrlState(gatewaysUrlStateSchema, params);
}

/**
 * Writes the Gateways tab paging, omitting each value that equals its default.
 * Unrelated parameters, including the tab, are kept.
 */
export function writePlatformServiceAccountGatewaysPaging(
  previous: URLSearchParams,
  paging: PlatformServiceAccountGatewaysPaging,
): URLSearchParams {
  return writeUrlState(gatewaysUrlStateSchema, previous, paging);
}

/**
 * Reads the collection state from validated URL search parameters
 * (WEB-PSA-02, WEB-DATA-05). An invalid value falls back to its default.
 */
export function parsePlatformServiceAccountListState(
  params: URLSearchParams,
): PlatformServiceAccountListRequest {
  const { status, ...state } = readUrlState(listUrlStateSchema, params);
  return status === undefined ? state : { ...state, status };
}

/**
 * Writes the collection state to URL search parameters, omitting every value
 * that equals its default (WEB-PSA-02). Unrelated parameters are kept.
 */
export function writePlatformServiceAccountListState(
  previous: URLSearchParams,
  state: PlatformServiceAccountListRequest,
): URLSearchParams {
  return writeUrlState(listUrlStateSchema, previous, {
    ...state,
    status: state.status,
  });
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
