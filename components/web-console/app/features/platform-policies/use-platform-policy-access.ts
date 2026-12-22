import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import {
  inPagePlatformPolicyAccess,
  platformPolicyOperations,
} from "../../composition/platform-policy-composition";
import { sessionQueryKey, useSession } from "../shell/use-session";
import { platformPolicyQueryKeys } from "./platform-policy-query-keys";

export interface PlatformPolicyAccessOptions {
  /**
   * The page offers its own sign-in link, so an expired session must not
   * navigate to sign-in (public docs pages, WEB-UDOC-03). A `401` then counts
   * as `denied` and hides the policy navigation, and the session is read again
   * so the page can show the reader as signed out.
   */
  signInInPage?: boolean;
}

/**
 * Whether the caller may administer platform policies (WEB-PADM-01).
 *
 * `platform-policy:admin` is a database RoleBinding granted through the
 * RoleBinding API, not a JWT realm role (SEC-RBAC-30), so the session's roles
 * cannot answer this. The console asks the enforcement point instead: `GET
 * /api/hypershell/ext/platform_policy_settings` is authorized for exactly
 * `platform-policy:admin` and `platform:admin`, so `200` means authorized and
 * `403` means hide. Hiding is presentation only; every write is still
 * authorized by the API server.
 */
export function usePlatformPolicyAccess({
  signInInPage = false,
}: PlatformPolicyAccessOptions = {}) {
  const queryClient = useQueryClient();
  const { data: session, isPending: isSessionPending } = useSession();
  const signedIn = session
    ? !session.authEnabled || session.authenticated
    : false;
  const access = useQuery({
    enabled: signedIn,
    queryFn: ({ signal }) =>
      (signInInPage
        ? inPagePlatformPolicyAccess
        : platformPolicyOperations
      ).checkAccess(signal),
    // The two checks treat a `401` differently, so each has its own cache entry.
    // Otherwise a docs-page `denied` from an expired session would show a policy
    // administrator "Not authorized" on a later client-side navigation instead
    // of starting sign-in, and the reverse.
    queryKey: signInInPage
      ? platformPolicyQueryKeys.accessInPage()
      : platformPolicyQueryKeys.access(),
    retry: false,
    staleTime: 300_000,
  });
  // `/auth/session` reports a session with an expired access token as signed
  // in. When the API proxy cannot refresh it, the check is denied and the BFF
  // clears the session, so read the session again once for each denied answer.
  // A missing permission (403) costs one extra session read and changes nothing.
  const deniedInPage = signInInPage && access.data === "denied";
  const { dataUpdatedAt } = access;
  useEffect(() => {
    if (deniedInPage) {
      void queryClient.invalidateQueries({ queryKey: sessionQueryKey });
    }
  }, [dataUpdatedAt, deniedInPage, queryClient]);
  return {
    isAuthorized: access.data === "authorized",
    /** The check answered that the caller may not administer policies. */
    isDenied: access.data === "denied",
    isError: access.isError,
    /** The check is being requested, for example by Try again. */
    isFetching: access.isFetching,
    isPending: isSessionPending || (signedIn && access.isPending),
    refetch: access.refetch,
  };
}
