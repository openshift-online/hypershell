import {
  defaultGatewayListRequest,
  gatewayListPageSizes,
  gatewayListSearchMaxLength,
  type GatewayListRequest,
  type GatewaySortField,
} from "@openshift-online/hypershell-gateway-management-ui";

import {
  enumParameter,
  optionalEnumParameter,
  pageParameter,
  pageSizeParameter,
  readUrlState,
  textParameter,
  writeUrlState,
} from "../../lib/url-state";

const gatewaySortFields: readonly GatewaySortField[] = [
  "name",
  "activeSandboxes",
  "exposedServices",
  "status",
  "version",
  "cluster",
  "endpoint",
  "created",
  "owner",
];

/**
 * The gateway list URL parameters (WEB-GLIS-06), read and written through the
 * shared URL-state module (WEB-DATA-05).
 */
const gatewayListUrlStateSchema = {
  q: textParameter("q", gatewayListSearchMaxLength),
  page: pageParameter("page"),
  size: pageSizeParameter(
    "size",
    gatewayListPageSizes,
    defaultGatewayListRequest.size,
  ),
  sort: enumParameter(
    "sort",
    gatewaySortFields,
    defaultGatewayListRequest.sortField,
  ),
  direction: enumParameter(
    "direction",
    ["asc", "desc"],
    defaultGatewayListRequest.sortDirection,
  ),
  // The "Show only my gateways" filter (WEB-UIEX-07), so the view is shareable
  // and restored on reload (WEB-DATA-02); omitted while it is off.
  owner: optionalEnumParameter("owner", ["mine"]),
};

/** Reads the gateway list state; each invalid value selects its default. */
export function parseGatewayListState(
  parameters: URLSearchParams,
): GatewayListRequest {
  const state = readUrlState(gatewayListUrlStateSchema, parameters);
  return {
    onlyMine: state.owner === "mine",
    page: state.page,
    search: state.q,
    size: state.size,
    sortDirection: state.direction,
    sortField: state.sort,
  };
}

/**
 * Writes the gateway list state to a copy of `previous`, omitting every value
 * that equals its default and keeping every parameter the list does not own.
 */
export function serializeGatewayListState(
  state: GatewayListRequest,
  previous: URLSearchParams = new URLSearchParams(),
): URLSearchParams {
  return writeUrlState(gatewayListUrlStateSchema, previous, {
    direction: state.sortDirection,
    owner: state.onlyMine ? "mine" : undefined,
    page: state.page,
    q: state.search,
    size: state.size,
    sort: state.sortField,
  });
}
