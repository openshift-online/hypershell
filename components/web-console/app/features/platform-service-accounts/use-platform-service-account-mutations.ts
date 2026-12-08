import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import {
  platformServiceAccountGatewayCheckPageSize,
  type PlatformServiceAccount,
  type PlatformServiceAccountCreateInput,
  type PlatformServiceAccountGatewayListRequest,
  type PlatformServiceAccountSecretResult,
  type PlatformServiceAccountUpdateInput,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { retryPlatformServiceAccountQuery } from "./platform-service-account-errors";
import { platformServiceAccountQueryKeys } from "./platform-service-account-query-keys";
import { usePlatformServiceAccountOperations } from "./use-platform-service-account-list";

const soleOwnerCheckRequest: PlatformServiceAccountGatewayListRequest = {
  page: 1,
  size: platformServiceAccountGatewayCheckPageSize,
  soleOwner: true,
};

const gatewayCheckRequest: PlatformServiceAccountGatewayListRequest = {
  page: 1,
  size: platformServiceAccountGatewayCheckPageSize,
};

/** Refreshes the list and the account's detail queries (WEB-PSA-21). */
export function useInvalidatePlatformServiceAccount() {
  const queryClient = useQueryClient();
  return async (accountId?: string) => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: platformServiceAccountQueryKeys.lists(),
      }),
      accountId === undefined
        ? Promise.resolve()
        : queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.detail(accountId),
          }),
    ]);
  };
}

/**
 * Runs an operation that returns a one-time secret (WEB-PSA-11). It is a plain
 * async call, not a TanStack mutation, so the secret never enters a query or
 * mutation cache. The caller keeps the result in local component state.
 */
function useSecretOperation<Argument>(
  run: (argument: Argument) => Promise<PlatformServiceAccountSecretResult>,
  accountIdOf: (argument: Argument) => string | undefined,
) {
  const invalidate = useInvalidatePlatformServiceAccount();
  const [isPending, setIsPending] = useState(false);
  const execute = async (
    argument: Argument,
  ): Promise<PlatformServiceAccountSecretResult> => {
    setIsPending(true);
    try {
      const result = await run(argument);
      void invalidate(accountIdOf(argument) ?? result.account.id);
      return result;
    } finally {
      setIsPending(false);
    }
  };
  return { execute, isPending };
}

/** Create (WEB-PSA-09); the secret is returned to the caller only. */
export function useCreatePlatformServiceAccount() {
  const operations = usePlatformServiceAccountOperations();
  return useSecretOperation(
    (input: PlatformServiceAccountCreateInput) =>
      operations.createPlatformServiceAccount(input),
    () => undefined,
  );
}

/** Regenerate secret (WEB-PSA-13); the secret is returned to the caller. */
export function useRegeneratePlatformServiceAccountSecret() {
  const operations = usePlatformServiceAccountOperations();
  return useSecretOperation(
    (accountId: string) =>
      operations.regeneratePlatformServiceAccountSecret(accountId),
    (accountId) => accountId,
  );
}

/** Edit with only the changed fields (WEB-PSA-12). */
export function useUpdatePlatformServiceAccount(accountId: string) {
  const operations = usePlatformServiceAccountOperations();
  const invalidate = useInvalidatePlatformServiceAccount();
  return useMutation({
    mutationFn: (input: PlatformServiceAccountUpdateInput) =>
      operations.updatePlatformServiceAccount(accountId, input),
    onSuccess: async () => {
      await invalidate(accountId);
    },
    retry: false,
  });
}

/** Disable or Enable (WEB-PSA-14). */
export function useTogglePlatformServiceAccount(action: "disable" | "enable") {
  const operations = usePlatformServiceAccountOperations();
  const invalidate = useInvalidatePlatformServiceAccount();
  return useMutation({
    mutationFn: (account: PlatformServiceAccount) =>
      action === "disable"
        ? operations.disablePlatformServiceAccount(account.id)
        : operations.enablePlatformServiceAccount(account.id),
    onSuccess: async (_result, account) => {
      await invalidate(account.id);
    },
    retry: false,
  });
}

/** Delete (WEB-PSA-15). */
export function useDeletePlatformServiceAccount(accountId: string) {
  const operations = usePlatformServiceAccountOperations();
  const invalidate = useInvalidatePlatformServiceAccount();
  return useMutation({
    mutationFn: () => operations.deletePlatformServiceAccount(accountId),
    onSuccess: async () => {
      await invalidate(accountId);
    },
    retry: false,
  });
}

/**
 * The delete pre-checks (WEB-PSA-15): sole-owner gateways first, then every
 * gateway the account has a role on when it is not a sole owner.
 */
export function usePlatformServiceAccountDeleteChecks(accountId: string) {
  const operations = usePlatformServiceAccountOperations();
  const soleOwner = useQuery({
    queryFn: ({ signal }) =>
      operations.listPlatformServiceAccountGateways(
        accountId,
        soleOwnerCheckRequest,
        signal,
      ),
    queryKey: platformServiceAccountQueryKeys.gateways(
      accountId,
      soleOwnerCheckRequest,
    ),
    refetchOnMount: "always",
    retry: retryPlatformServiceAccountQuery,
  });
  const isSoleOwner =
    soleOwner.data !== undefined &&
    soleOwner.data.total + soleOwner.data.hiddenCount > 0;
  const gateways = useQuery({
    enabled: soleOwner.isSuccess && !isSoleOwner,
    queryFn: ({ signal }) =>
      operations.listPlatformServiceAccountGateways(
        accountId,
        gatewayCheckRequest,
        signal,
      ),
    queryKey: platformServiceAccountQueryKeys.gateways(
      accountId,
      gatewayCheckRequest,
    ),
    refetchOnMount: "always",
    retry: retryPlatformServiceAccountQuery,
  });
  return { gateways, isSoleOwner, soleOwner };
}
