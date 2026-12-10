import {
  hasPlatformAdminRole,
  hasPlatformServiceAccountAccess,
} from "../../lib/session-roles";
import { useSession } from "../shell/use-session";

export interface PlatformServiceAccountAccess {
  /** The session allows the area (WEB-PSA-01). */
  isAllowed: boolean;
  /** The session is still loading. */
  isPending: boolean;
  /** The signed-in user holds `platform:admin` (Owners column, WEB-PSA-04). */
  isPlatformAdmin: boolean;
  /** The signed-in user's preferred username, for "you" markers. */
  username?: string;
}

/**
 * Whether the session opens the platform service accounts area: a signed-in
 * user with `gateway:creator` or `platform:admin` (WEB-PSA-01). In no-auth
 * development mode the console has no session roles and needs no sign-in, so
 * the area is open, as for the dashboard gate. The API server remains the
 * authorization boundary.
 */
export function usePlatformServiceAccountAccess() {
  const { data: session, isPending } = useSession();
  const roles = session?.roles ?? [];
  const username = session?.user?.preferredUsername;
  const access: PlatformServiceAccountAccess = {
    isAllowed:
      session !== undefined &&
      session.unavailable === undefined &&
      (!session.authEnabled ||
        (session.authenticated && hasPlatformServiceAccountAccess(roles))),
    isPending,
    isPlatformAdmin: hasPlatformAdminRole(roles),
    ...(username === undefined ? {} : { username }),
  };
  return access;
}
