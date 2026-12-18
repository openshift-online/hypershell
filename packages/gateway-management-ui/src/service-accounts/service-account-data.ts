import type {
  OpenShellGatewayServiceAccountListRequest,
  OpenShellGatewayServiceAccountRecord,
} from "../application/gateway-types";

export const serviceAccountSearchDebounceMilliseconds = 300;
export const serviceAccountStatusPollMilliseconds = 5_000;
const serviceAccountExpiringSoonMilliseconds = 7 * 24 * 60 * 60 * 1000;

const transitionalStatuses = new Set([
  "degraded",
  "deleting",
  "provisioning",
  "revoking",
]);

export const serviceAccountDefaultWorkspaceRefreshMilliseconds = 3_000;

/**
 * Whether HyperShell is still adding an openshell-user account to the default
 * workspace. It stops at `ready` or `failed` (WEB-GLIS-18, WEB-GLIS-19).
 */
export function isServiceAccountDefaultWorkspacePending(
  account: Pick<
    OpenShellGatewayServiceAccountRecord,
    "defaultWorkspace" | "role"
  >,
): boolean {
  return (
    account.role === "openshell-user" &&
    account.defaultWorkspace?.status === "pending"
  );
}

/**
 * Whether the list should refresh to follow a row: a transitional status, or
 * a default-workspace membership that is still pending (WEB-GLIS-18).
 */
export function serviceAccountNeedsPolling(
  account: Pick<
    OpenShellGatewayServiceAccountRecord,
    "defaultWorkspace" | "role" | "status"
  >,
): boolean {
  return (
    transitionalStatuses.has(account.status) ||
    isServiceAccountDefaultWorkspacePending(account)
  );
}

/**
 * How often the list refreshes the page: every 3 seconds while a row's
 * default-workspace membership is pending, at the transitional-status
 * interval while a row is only transitional, and not at all otherwise
 * (WEB-GLIS-18).
 */
export function serviceAccountRefetchInterval(
  accounts: readonly Pick<
    OpenShellGatewayServiceAccountRecord,
    "defaultWorkspace" | "role" | "status"
  >[],
): number | false {
  if (accounts.some(isServiceAccountDefaultWorkspacePending)) {
    return serviceAccountDefaultWorkspaceRefreshMilliseconds;
  }
  return accounts.some(serviceAccountNeedsPolling)
    ? serviceAccountStatusPollMilliseconds
    : false;
}

export function isServiceAccountExpiringSoon(
  account: Pick<OpenShellGatewayServiceAccountRecord, "expiresAt" | "status">,
  now = Date.now(),
): boolean {
  if (account.status !== "ready") {
    return false;
  }
  const expiresAt = Date.parse(account.expiresAt);
  const remainingMilliseconds = expiresAt - now;
  return (
    Number.isFinite(expiresAt) &&
    remainingMilliseconds > 0 &&
    remainingMilliseconds <= serviceAccountExpiringSoonMilliseconds
  );
}

export function serviceAccountListQueryKey(
  gatewayId: string,
  request: OpenShellGatewayServiceAccountListRequest,
) {
  return [
    "gateways",
    "detail",
    gatewayId,
    "service-accounts",
    "list",
    request.page,
    request.size,
    request.search,
    request.status ?? "all",
    request.sort,
    request.order,
  ] as const;
}

export function serviceAccountListQueryRoot(gatewayId: string) {
  return ["gateways", "detail", gatewayId, "service-accounts", "list"] as const;
}

export function serviceAccountQueryKey(
  gatewayId: string,
  serviceAccountId: string,
) {
  return [
    "gateways",
    "detail",
    gatewayId,
    "service-accounts",
    "detail",
    serviceAccountId,
  ] as const;
}
