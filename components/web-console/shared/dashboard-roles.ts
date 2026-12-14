/** Keycloak realm role for HyperShell administrators. */
export const HYPERSHELL_ADMIN_ROLE = "hypershell-admins";

/** Keycloak realm role for platform-wide administration. */
export const PLATFORM_ADMIN_ROLE = "platform:admin";

/**
 * Keycloak realm role that grants view-only access to the platform-wide
 * operational dashboard and nothing else (WEB-OPS-04, SEC-RBAC-37).
 */
export const DASHBOARD_VIEWER_ROLE = "dashboard:viewer";

/**
 * Reports whether the roles grant platform-wide operational dashboard access.
 * `platform:admin` implies `dashboard:viewer` (WEB-OPS-04, SEC-RBAC-37), so
 * either role passes.
 */
export function hasDashboardViewerRole(roles: readonly string[]): boolean {
  return roles.some(
    (role) => role === DASHBOARD_VIEWER_ROLE || role === PLATFORM_ADMIN_ROLE,
  );
}

/**
 * Reports whether the roles include `platform:admin`. Use this for gateway
 * administration affordances; `dashboard:viewer` alone never satisfies it.
 */
export function hasPlatformAdminRole(roles: readonly string[]): boolean {
  return roles.includes(PLATFORM_ADMIN_ROLE);
}
