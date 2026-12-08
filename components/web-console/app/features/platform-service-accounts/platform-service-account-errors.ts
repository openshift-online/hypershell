import { PlatformServiceAccountOperationError } from "../../application/platform-service-accounts/platform-service-account-types";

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
