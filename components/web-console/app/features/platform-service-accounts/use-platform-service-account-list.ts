import { useDebouncedValue } from "@openshift-online/hypershell-gateway-management-ui";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { createContext, useContext } from "react";

import type {
  PlatformServiceAccountListRequest,
  PlatformServiceAccountOperations,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountOperations } from "../../composition/platform-service-account-composition";
import { retryPlatformServiceAccountQuery } from "./platform-service-account-errors";
import { platformServiceAccountQueryKeys } from "./platform-service-account-query-keys";
import {
  isPlatformServiceAccountTransitional,
  platformServiceAccountPollMilliseconds,
} from "./platform-service-account-status";

/** Search and cost center input coalesce for 250 ms (WEB-PSA-05). */
export const platformServiceAccountSearchDebounceMilliseconds = 250;

/**
 * The application operations the area uses. Defaults to the composition root;
 * Storybook supplies fake operations so stories render without a network.
 */
export const PlatformServiceAccountOperationsContext =
  createContext<PlatformServiceAccountOperations>(
    platformServiceAccountOperations,
  );

export function usePlatformServiceAccountOperations() {
  return useContext(PlatformServiceAccountOperationsContext);
}

/**
 * One page of the account list (WEB-PSA-04/05/21): server-side search,
 * filters, sort, and paging; previous rows stay while the next page loads;
 * transitional rows poll every 5 seconds while the document is visible.
 *
 * Returns the query and the debounced request it runs. While
 * `query.isPlaceholderData` is false, `query.data` is the result of that
 * request, so the page can tell a filtered empty result from an empty
 * collection even while the URL state has already moved on.
 */
export function usePlatformServiceAccountList(
  request: PlatformServiceAccountListRequest,
  { enabled = true }: { enabled?: boolean } = {},
) {
  const operations = usePlatformServiceAccountOperations();
  const search = useDebouncedValue(
    request.search,
    platformServiceAccountSearchDebounceMilliseconds,
  );
  const costCenter = useDebouncedValue(
    request.costCenter,
    platformServiceAccountSearchDebounceMilliseconds,
  );
  const effectiveRequest: PlatformServiceAccountListRequest = {
    ...request,
    costCenter,
    search,
  };
  const query = useQuery({
    enabled,
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      operations.listPlatformServiceAccounts(effectiveRequest, signal),
    queryKey: platformServiceAccountQueryKeys.list(effectiveRequest),
    refetchInterval: (query) =>
      query.state.data?.items.some((account) =>
        isPlatformServiceAccountTransitional(account.status),
      )
        ? platformServiceAccountPollMilliseconds
        : false,
    refetchIntervalInBackground: false,
    retry: retryPlatformServiceAccountQuery,
  });
  return { query, request: effectiveRequest };
}
