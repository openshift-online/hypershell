import { RepositoryRegistrationOperationError } from "../../application/repository-registrations/repository-registration-types";

/** Returns the typed operation error, or undefined for any other value. */
export function repositoryRegistrationError(
  error: unknown,
): RepositoryRegistrationOperationError | undefined {
  return error instanceof RepositoryRegistrationOperationError
    ? error
    : undefined;
}

/**
 * Query retry policy (WEB-REPO-08): retry a failed query at most once, and
 * never after `403` or `404`.
 */
export function retryRepositoryRegistrationQuery(
  failureCount: number,
  error: unknown,
): boolean {
  const kind = repositoryRegistrationError(error)?.kind;
  if (kind === "denied" || kind === "not-found" || kind === "cancelled") {
    return false;
  }
  return failureCount < 1;
}
