import { useLocation } from "react-router";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import { currentPathAndQuery, signInHref } from "../../lib/sign-in";
import {
  PermissionGate,
  type PermissionGateContent,
  type PermissionGateDecision,
  type PermissionGateState,
} from "./permission-gate";
import { useSession } from "./use-session";

/** A route's access rule over the signed-in user's session realm roles. */
export type SessionAccessRule = (roles: readonly string[]) => boolean;

/** Access rule of routes open to every signed-in user. */
export const anySignedInUser: SessionAccessRule = () => true;

/**
 * Decides a gate state from the browser session (WEB-AUTH-05). It fails
 * closed: an unread session is Checking, a failed read is Access check failed,
 * and only a session that meets the rule, or no-auth development mode
 * (WEB-AUTH-04), is Allowed. A cached session keeps deciding after a failed
 * background refetch, as the masthead sign-in action does.
 *
 * While the session store is unavailable (SEC-OIDC-16) the session is unknown,
 * not signed out, so the gate never offers a login; the application shell
 * normally replaces the route with its session-unavailable state first.
 */
export function sessionGateState(
  session: BrowserSession | undefined,
  sessionFailed: boolean,
  allows: SessionAccessRule,
): PermissionGateState {
  if (session === undefined) {
    return sessionFailed ? "failed" : "checking";
  }
  if (session.unavailable !== undefined) {
    return "failed";
  }
  if (!session.authEnabled) {
    return "allowed";
  }
  if (!session.authenticated) {
    return "signed-out";
  }
  return allows(session.roles) ? "allowed" : "no-role";
}

/**
 * The gate decision for the current session and route. Try again re-reads the
 * session, and Log in returns the user to the current path and query.
 */
export function useSessionGateDecision(
  allows: SessionAccessRule,
): PermissionGateDecision {
  const location = useLocation();
  const sessionQuery = useSession();
  const state = sessionGateState(
    sessionQuery.data,
    sessionQuery.isError,
    allows,
  );
  switch (state) {
    case "failed":
      return {
        isRetrying: sessionQuery.isFetching,
        onRetry: () => {
          void sessionQuery.refetch();
        },
        state,
      };
    case "signed-out":
      return { signInHref: signInHref(currentPathAndQuery(location)), state };
    default:
      return { state };
  }
}

/**
 * Shared route permission gate for routes whose access rule the session's
 * realm roles answer (WEB-AUTH-05). The route content, and every query it
 * starts, mounts only once the decision is Allowed.
 */
export function SessionPermissionGate({
  allows,
  children,
  content,
}: Readonly<{
  allows: SessionAccessRule;
  children: React.ReactNode;
  content: PermissionGateContent;
}>) {
  const decision = useSessionGateDecision(allows);
  return (
    <PermissionGate content={content} decision={decision}>
      {children}
    </PermissionGate>
  );
}
