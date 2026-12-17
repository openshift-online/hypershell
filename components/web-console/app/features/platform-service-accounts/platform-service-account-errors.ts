import { PlatformServiceAccountOperationError } from "../../application/platform-service-accounts/platform-service-account-types";

/** `409` code for a change to a repository-managed account (PLAT-PSA-24). */
export const platformServiceAccountManagedByRepositoryCode =
  "service_account_managed_by_repository";

/** `409` code for a regenerate of an account without a client secret. */
export const platformServiceAccountFederationOnlyCode =
  "service_account_federation_only";

/** True for either repository-managed refusal of WEB-PSA-25. */
export function isPlatformServiceAccountRepositoryRefusal(
  error: unknown,
): boolean {
  const code = platformServiceAccountError(error)?.code;
  return (
    code === platformServiceAccountManagedByRepositoryCode ||
    code === platformServiceAccountFederationOnlyCode
  );
}

/** Returns the typed operation error, or undefined for any other value. */
export function platformServiceAccountError(
  error: unknown,
): PlatformServiceAccountOperationError | undefined {
  return error instanceof PlatformServiceAccountOperationError
    ? error
    : undefined;
}

/** True when the error is a typed failure with this API error code. */
export function hasPlatformServiceAccountErrorCode(
  error: unknown,
  code: string,
): boolean {
  return platformServiceAccountError(error)?.code === code;
}

/**
 * Query retry policy (WEB-PSA-21): retry a failed query at most once, and
 * never after `403` or `404`.
 */
export function retryPlatformServiceAccountQuery(
  failureCount: number,
  error: unknown,
): boolean {
  const kind = platformServiceAccountError(error)?.kind;
  if (kind === "denied" || kind === "not-found" || kind === "cancelled") {
    return false;
  }
  return failureCount < 1;
}

/**
 * True when the error says the account is gone (`404`) or no longer visible
 * to the user (`403`). Neither changes on a retry (WEB-PSA-16).
 */
export function isPlatformServiceAccountGone(error: unknown): boolean {
  const kind = platformServiceAccountError(error)?.kind;
  return kind === "not-found" || kind === "denied";
}
