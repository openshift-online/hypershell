import {
  hasPlatformAdminRole,
  hasRepositoryRegistrationAccess,
} from "../../lib/session-roles";
import { useSession } from "../shell/use-session";

export interface RepositoryRegistrationAccess {
  /** No-auth development mode: no session roles and no username. */
  isAuthDisabled: boolean;
  /** The session opens the area (WEB-REPO-01). */
  isAllowed: boolean;
  /** The session is still loading. */
  isPending: boolean;
  /** The signed-in user holds `platform:admin` (WEB-REPO-07). */
  isPlatformAdmin: boolean;
  /** The signed-in username; empty when unknown (PLAT-DATA-45). */
  username: string;
}

/**
 * Whether the session opens the repository registrations area: a signed-in
 * user with `gateway:creator` or `platform:admin` (WEB-REPO-01). In no-auth
 * development mode the area is open, as for WEB-PSA-01. The API server
 * remains the authorization boundary.
 */
export function useRepositoryRegistrationAccess(): RepositoryRegistrationAccess {
  const { data: session, isPending } = useSession();
  const roles = session?.roles ?? [];
  const isAuthDisabled = session !== undefined && !session.authEnabled;
  return {
    isAllowed:
      session !== undefined &&
      session.unavailable === undefined &&
      (isAuthDisabled ||
        (session.authenticated && hasRepositoryRegistrationAccess(roles))),
    isAuthDisabled,
    isPending,
    isPlatformAdmin: hasPlatformAdminRole(roles),
    username: isAuthDisabled ? "" : (session?.user?.preferredUsername ?? ""),
  };
}
