import {
  repositoryLinkContextQueryKey,
  repositoryLinkContextStaleMilliseconds,
  useDebouncedValue,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { createContext, useContext } from "react";

import {
  platformServiceAccountGatewayCheckPageSize,
  type PlatformServiceAccount,
  type PlatformServiceAccountGatewayListRequest,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  isPlatformServiceAccountGone,
  retryPlatformServiceAccountQuery,
} from "./platform-service-account-errors";
import { platformServiceAccountQueryKeys } from "./platform-service-account-query-keys";
import {
  isPlatformServiceAccountTransitional,
  platformServiceAccountPollMilliseconds,
} from "./platform-service-account-status";
import { usePlatformServiceAccountOperations as useOperations } from "./use-platform-service-account-list";

/** Stale time of each detail-tab query (WEB-PSA-21). */
export const platformServiceAccountTabStaleMilliseconds = 5_000;

/** Debounce of the owner directory typeahead (WEB-PSA-19). */
export const platformServiceAccountDirectoryDebounceMilliseconds = 250;

/**
 * The account detail query. It polls every 5 seconds while the account is
 * transitional and the document is visible (WEB-PSA-07). A failed refetch
 * keeps the earlier data, so polling stops on a `404` or `403`: the account
 * is gone or no longer visible, and asking again cannot change that
 * (WEB-PSA-16).
 */
export function usePlatformServiceAccountDetail(accountId: string) {
  const operations = useOperations();
  return useQuery({
    queryFn: ({ signal }) =>
      operations.getPlatformServiceAccount(accountId, signal),
    queryKey: platformServiceAccountQueryKeys.detail(accountId),
    refetchInterval: (query) =>
      !isPlatformServiceAccountGone(query.state.error) &&
      isPlatformServiceAccountTransitional(query.state.data?.status ?? "")
        ? platformServiceAccountPollMilliseconds
        : false,
    refetchIntervalInBackground: false,
    retry: retryPlatformServiceAccountQuery,
  });
}

/**
 * True only inside the detail page of an account, the one place that reads the
 * `Repository` of a repository-managed account for its source file links. The
 * collection page and its dialogs keep the default, so they never read it
 * (WEB-PSA-25).
 */
export const PlatformServiceAccountSourceLinksContext = createContext(false);

/**
 * The link fields of the `Repository` that declares the account (WEB-PSA-25,
 * WEB-UIEX-10). The query key and the stale time are the shared ones, so every
 * place on the page and the gateway CI trusts tab share one request per
 * `Repository`. It retries at most once and never after `403` or `404`, and it
 * runs only on the detail page of a repository-managed account.
 */
export function usePlatformServiceAccountRepositoryLinkContext(
  account: Pick<PlatformServiceAccount, "repositoryId">,
) {
  const operations = useOperations();
  const onDetailPage = useContext(PlatformServiceAccountSourceLinksContext);
  const repositoryId = account.repositoryId ?? "";
  return useQuery({
    enabled: onDetailPage && repositoryId !== "",
    queryFn: ({ signal }) =>
      operations.getPlatformServiceAccountRepositoryLinkContext(
        repositoryId,
        signal,
      ),
    queryKey: repositoryLinkContextQueryKey(repositoryId),
    retry: retryPlatformServiceAccountQuery,
    staleTime: repositoryLinkContextStaleMilliseconds,
  });
}

/** The Owners tab query; runs only while the tab is selected (WEB-PSA-21). */
export function usePlatformServiceAccountOwners(
  accountId: string,
  enabled: boolean,
) {
  const operations = useOperations();
  return useQuery({
    enabled,
    queryFn: ({ signal }) =>
      operations.listPlatformServiceAccountOwners(accountId, signal),
    queryKey: platformServiceAccountQueryKeys.owners(accountId),
    retry: retryPlatformServiceAccountQuery,
    staleTime: platformServiceAccountTabStaleMilliseconds,
  });
}

/** One page of the account's gateways (WEB-PSA-20). */
export function usePlatformServiceAccountGateways(
  accountId: string,
  request: PlatformServiceAccountGatewayListRequest,
  enabled: boolean,
) {
  const operations = useOperations();
  return useQuery({
    enabled,
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      operations.listPlatformServiceAccountGateways(accountId, request, signal),
    queryKey: platformServiceAccountQueryKeys.gateways(accountId, request),
    retry: retryPlatformServiceAccountQuery,
    staleTime: platformServiceAccountTabStaleMilliseconds,
  });
}

const soleOwnerRequest: PlatformServiceAccountGatewayListRequest = {
  page: 1,
  size: platformServiceAccountGatewayCheckPageSize,
  soleOwner: true,
};

/** The sole-owner gateways of the account (WEB-PSA-20). */
export function usePlatformServiceAccountSoleOwnerGateways(
  accountId: string,
  enabled: boolean,
) {
  const operations = useOperations();
  return useQuery({
    enabled,
    queryFn: ({ signal }) =>
      operations.listPlatformServiceAccountGateways(
        accountId,
        soleOwnerRequest,
        signal,
      ),
    queryKey: platformServiceAccountQueryKeys.gateways(
      accountId,
      soleOwnerRequest,
    ),
    retry: retryPlatformServiceAccountQuery,
    staleTime: platformServiceAccountTabStaleMilliseconds,
  });
}

/**
 * The owner directory search (WEB-PSA-19). Input is debounced by 250 ms; a
 * superseded request is cancelled through its abort signal, and the text is
 * sent as a literal.
 */
export function usePlatformServiceAccountOwnerDirectory(
  accountId: string,
  search: string,
  enabled: boolean,
) {
  const operations = useOperations();
  const normalizedSearch = search.trim();
  const debouncedSearch = useDebouncedValue(
    normalizedSearch,
    platformServiceAccountDirectoryDebounceMilliseconds,
  );
  const query = useQuery({
    enabled,
    queryFn: ({ signal }) =>
      operations.searchPlatformServiceAccountOwnerDirectory(
        accountId,
        debouncedSearch,
        signal,
      ),
    queryKey: platformServiceAccountQueryKeys.directory(
      accountId,
      debouncedSearch,
    ),
    retry: retryPlatformServiceAccountQuery,
    staleTime: platformServiceAccountTabStaleMilliseconds,
  });
  return { isSearchPending: normalizedSearch !== debouncedSearch, query };
}

/**
 * Add and remove owner mutations. An added owner invalidates the account's
 * owners query and the list query, because list items carry owners
 * (WEB-PSA-21). The remove caller invalidates after it acts on the result,
 * because removing oneself can end access to the account's queries.
 */
export function usePlatformServiceAccountOwnerMutations(accountId: string) {
  const operations = useOperations();
  const queryClient = useQueryClient();
  const invalidate = (): Promise<unknown> =>
    Promise.all([
      queryClient.invalidateQueries({
        queryKey: platformServiceAccountQueryKeys.owners(accountId),
      }),
      queryClient.invalidateQueries({
        queryKey: platformServiceAccountQueryKeys.lists(),
      }),
    ]);
  const add = useMutation({
    mutationFn: (username: string) =>
      operations.addPlatformServiceAccountOwner(accountId, username),
    onSuccess: async (result) => {
      if (result.outcome === "added") {
        await invalidate();
      }
    },
    retry: false,
  });
  const remove = useMutation({
    mutationFn: (userId: string) =>
      operations.removePlatformServiceAccountOwner(accountId, userId),
    retry: false,
  });
  return { add, invalidate, remove };
}
