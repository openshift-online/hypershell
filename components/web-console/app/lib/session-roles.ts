import { PLATFORM_ADMIN_ROLE } from "../../shared/dashboard-roles";

export {
  DASHBOARD_VIEWER_ROLE,
  HYPERSHELL_ADMIN_ROLE,
  PLATFORM_ADMIN_ROLE,
  hasDashboardViewerRole,
  hasPlatformAdminRole,
} from "../../shared/dashboard-roles";

/** Keycloak realm role that may provision gateways (PLAT-PSA-06). */
export const GATEWAY_CREATOR_ROLE = "gateway:creator";

/** True when the roles include a gateway creator or a platform admin. */
function hasCreatorOrAdminRole(roles: readonly string[]): boolean {
  return roles.some(
    (role) => role === GATEWAY_CREATOR_ROLE || role === PLATFORM_ADMIN_ROLE,
  );
}

/**
 * Reports whether the roles open the platform service accounts area: a
 * gateway creator or a platform admin (WEB-PSA-01). Hiding the area is
 * presentation only; the API server authorizes every request.
 */
export function hasPlatformServiceAccountAccess(
  roles: readonly string[],
): boolean {
  return hasCreatorOrAdminRole(roles);
}

/**
 * Reports whether the roles open the repository registrations area: a gateway
 * creator or a platform admin, the roles that may list and read registrations
 * (WEB-REPO-01, PLAT-DATA-41). Hiding the area is presentation only; the API
 * server authorizes every request.
 */
export function hasRepositoryRegistrationAccess(
  roles: readonly string[],
): boolean {
  return hasCreatorOrAdminRole(roles);
}
