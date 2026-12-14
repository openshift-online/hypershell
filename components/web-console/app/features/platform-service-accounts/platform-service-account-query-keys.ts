import type {
  PlatformServiceAccountGatewayListRequest,
  PlatformServiceAccountListRequest,
} from "../../application/platform-service-accounts/platform-service-account-types";

const root = "platform-service-accounts";

/**
 * Query keys for the platform service accounts area (WEB-PSA-21). Keys include
 * the account ID and every request parameter. A detail key is the prefix of
 * the account's owners, gateways, and directory keys, so invalidating it
 * refreshes the whole detail page.
 */
export const platformServiceAccountQueryKeys = {
  all: () => [root] as const,
  detail: (accountId: string) => [root, "detail", accountId] as const,
  directory: (accountId: string, search: string) =>
    [root, "detail", accountId, "directory", search] as const,
  gateways: (
    accountId: string,
    request: PlatformServiceAccountGatewayListRequest,
  ) => [root, "detail", accountId, "gateways", request] as const,
  gatewaysRoot: (accountId: string) =>
    [root, "detail", accountId, "gateways"] as const,
  list: (request: PlatformServiceAccountListRequest) =>
    [root, "list", request] as const,
  lists: () => [root, "list"] as const,
  owners: (accountId: string) => [root, "detail", accountId, "owners"] as const,
};
