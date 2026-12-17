import type { GatewayAccessListRequest } from "../application/gateway-types";

export const accessSearchDebounceMilliseconds = 300;

/**
 * How often the console reads the access list again while a default-workspace
 * membership is `pending` (WEB-ACC-05). The server worker looks for due
 * memberships every 2 seconds (GTW-ACC-19).
 */
export const accessDefaultWorkspaceRefreshMilliseconds = 3_000;

export function accessListQueryKey(
  gatewayId: string,
  request: GatewayAccessListRequest,
) {
  return [
    "gateways",
    "detail",
    gatewayId,
    "access",
    "list",
    request.page,
    request.size,
    request.search,
    request.role ?? "all",
    request.sort,
    request.order,
    request.workspace ?? "all",
    request.type ?? "all",
  ] as const;
}

export function accessListQueryRoot(gatewayId: string) {
  return ["gateways", "detail", gatewayId, "access", "list"] as const;
}

export function accessDirectoryQueryKey(gatewayId: string, search: string) {
  return [
    "gateways",
    "detail",
    gatewayId,
    "access",
    "directory",
    search,
  ] as const;
}

/** Root of the Grant access dialog's platform service account queries, which
 * are discarded when the dialog closes (WEB-ACC-10). */
export function accessServiceAccountQueryRoot(gatewayId: string) {
  return [
    "gateways",
    "detail",
    gatewayId,
    "access",
    "service-account",
  ] as const;
}

export function accessServiceAccountOptionsQueryKey(
  gatewayId: string,
  search: string,
) {
  return [
    ...accessServiceAccountQueryRoot(gatewayId),
    "options",
    search,
  ] as const;
}

export function accessServiceAccountLookupQueryKey(
  gatewayId: string,
  clientId: string,
) {
  return [
    ...accessServiceAccountQueryRoot(gatewayId),
    "lookup",
    clientId,
  ] as const;
}

const clientIdPrefix = "hs-psa-";
// Longer text is not a client ID; the bound keeps the lookup URL short
// (UIS-PERF-02 rule 1).
const clientIdMaxLength = 255;

/**
 * The client ID in entered finder text, or undefined when the text is not in
 * the client ID form: `hs-psa-` and at least one more character, with no white
 * space once the surrounding white space is removed (WEB-ACC-12).
 */
export function pastedClientId(text: string): string | undefined {
  const value = text.trim();
  return value.length > clientIdPrefix.length &&
    value.length <= clientIdMaxLength &&
    value.startsWith(clientIdPrefix) &&
    !/\s/.test(value)
    ? value
    : undefined;
}
