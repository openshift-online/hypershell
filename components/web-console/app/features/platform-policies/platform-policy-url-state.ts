import type {
  PolicyFindingOutcome,
  PolicyRolloutCondition,
} from "@openshift-online/hypershell-gateway-management-ui";

import {
  platformPolicyGatewaySearchMaxLength,
  type PlatformPolicyGatewaySortDirection,
  type PlatformPolicyGatewaySortField,
} from "../../application/platform-policies/platform-policy-types";
import {
  enumParameter,
  lastUrlStatePage,
  optionalEnumParameter,
  optionalTextParameter,
  pageParameter,
  pageSizeParameter,
  prefixUrlStateSchema,
  textParameter,
  type UrlStateOf,
} from "../../lib/url-state";
import {
  platformPolicyDefaultPageSize,
  platformPolicyPageSizes,
} from "./platform-policy-query-keys";

/*
 * The URL state of the platform policy admin panel (WEB-PADM-02, WEB-PADM-04,
 * WEB-DATA-05). Every parameter is declared once here with its accepted
 * values and default; an invalid value falls back to the default.
 */

export type PlatformPolicyPageSize = (typeof platformPolicyPageSizes)[number];

const sortOrders: readonly PlatformPolicyGatewaySortDirection[] = [
  "asc",
  "desc",
];

/** Longest policy name search the list accepts (WEB-PADM-02). */
export const platformPolicyNameSearchMaxLength = 128;

/** Longest gateway id the findings gateway filter accepts (WEB-PADM-04). */
export const platformPolicyFindingsGatewayMaxLength = 64;

/** Sortable columns of the policies list (WEB-PADM-02). */
export const platformPolicyListSortFields = [
  "name",
  "enforcement",
  "applied",
  "would_reject",
] as const;

export type PlatformPolicyListSortField =
  (typeof platformPolicyListSortFields)[number];

/** The policies list: `q`, `sort`, `order`, `page`, and `size`. */
export const platformPolicyListUrlSchema = {
  order: enumParameter("order", sortOrders, "asc"),
  page: pageParameter("page"),
  query: textParameter("q", platformPolicyNameSearchMaxLength),
  size: pageSizeParameter(
    "size",
    platformPolicyPageSizes,
    platformPolicyDefaultPageSize,
  ),
  sort: enumParameter("sort", platformPolicyListSortFields, "name"),
};

export type PlatformPolicyListState = UrlStateOf<
  typeof platformPolicyListUrlSchema
>;

/** Tabs of the policy detail view (WEB-PADM-04). */
export const platformPolicyDetailTabs = [
  "overview",
  "gateways",
  "findings",
] as const;

export type PlatformPolicyDetailTab = (typeof platformPolicyDetailTabs)[number];

export const platformPolicyDetailTabUrlSchema = {
  tab: enumParameter("tab", platformPolicyDetailTabs, "overview"),
};

const rolloutConditions: readonly PolicyRolloutCondition[] = [
  "applied",
  "pending",
  "unsupported",
];

type GatewaySortField = PlatformPolicyGatewaySortField;

/** Sortable columns of the Gateways tab (PLAT-PGP-23, WEB-PADM-04). */
export const platformPolicyGatewaySortFields: readonly GatewaySortField[] = [
  "gateway_name",
  "condition",
  "would_reject_24h",
];

/** The Gateways tab: parameters prefixed with `gateways-`. */
export const platformPolicyGatewaysUrlSchema = prefixUrlStateSchema(
  "gateways",
  {
    condition: optionalEnumParameter("condition", rolloutConditions),
    order: enumParameter("order", sortOrders, "asc"),
    page: pageParameter("page"),
    search: textParameter("search", platformPolicyGatewaySearchMaxLength),
    size: pageSizeParameter(
      "size",
      platformPolicyPageSizes,
      platformPolicyDefaultPageSize,
    ),
    sort: enumParameter(
      "sort",
      platformPolicyGatewaySortFields,
      "gateway_name",
    ),
  },
);

export type PlatformPolicyGatewaysState = UrlStateOf<
  typeof platformPolicyGatewaysUrlSchema
>;

const findingOutcomes: readonly PolicyFindingOutcome[] = [
  "would-reject",
  "would-add-defaults",
];

/** The Audit findings tab: parameters prefixed with `findings-`. */
export const platformPolicyFindingsUrlSchema = prefixUrlStateSchema(
  "findings",
  {
    gatewayId: optionalTextParameter(
      "gateway",
      platformPolicyFindingsGatewayMaxLength,
    ),
    order: enumParameter("order", sortOrders, "desc"),
    outcome: optionalEnumParameter("outcome", findingOutcomes),
    page: pageParameter("page"),
    size: pageSizeParameter(
      "size",
      platformPolicyPageSizes,
      platformPolicyDefaultPageSize,
    ),
  },
);

export type PlatformPolicyFindingsState = UrlStateOf<
  typeof platformPolicyFindingsUrlSchema
>;

/** Finds the declared page size equal to a table's page size. */
export function toPlatformPolicyPageSize(
  size: number,
  fallback: PlatformPolicyPageSize,
): PlatformPolicyPageSize {
  return platformPolicyPageSizes.find((option) => option === size) ?? fallback;
}

/**
 * The last page to move to when a settled server page past the end has no
 * rows but the collection has some (WEB-PADM-04.06); otherwise `undefined`.
 */
export function platformPolicyPageCorrection(
  page: number,
  size: number,
  result: { items: readonly unknown[]; total: number } | undefined,
): number | undefined {
  if (!result || result.items.length > 0 || result.total <= 0) {
    return undefined;
  }
  const lastPage = lastUrlStatePage(result.total, size);
  return page > lastPage ? lastPage : undefined;
}
