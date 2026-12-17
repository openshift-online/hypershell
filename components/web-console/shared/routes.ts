export const routes = {
  adminPlatformPolicies: "admin/platform-policies",
  adminPlatformPolicyDetail: "admin/platform-policies/:policyId",
  adminPlatformPolicyEdit: "admin/platform-policies/:policyId/edit",
  adminPlatformPolicyNew: "admin/platform-policies/new",
  dashboard: "dashboard",
  dashboardAdoption: "dashboard/adoption",
  dashboardCost: "dashboard/cost",
  dashboardInventory: "dashboard/inventory",
  dashboardProvisioning: "dashboard/provisioning",
  dashboardReliability: "dashboard/reliability",
  dashboardUsage: "dashboard/usage",
  docs: "docs",
  docsCliInstallHsctl: "docs/cli/install-hsctl",
  docsRefusalResourceLimits: "docs/refusals/resource-limits",
  docsRunbookGithubJira: "docs/runbooks/github-jira",
  docsRunbookGitlabJira: "docs/runbooks/gitlab-jira",
  docsServicesAuthentication: "docs/services/authentication",
  gatewayDetail: "gateways/:gatewayId",
  gatewayList: "gateways",
  gatewayNew: "gateways/new",
  home: "/",
  login: "login",
  metrics: "metrics",
  platformServiceAccountDetail: "platform-service-accounts/:accountId",
  platformServiceAccounts: "platform-service-accounts",
  repositories: "repositories",
  repositoryDetail: "repositories/:repositoryId",
} as const;

export type RouteName = keyof typeof routes;

function routePath(name: RouteName): string {
  const value = routes[name];
  return value.startsWith("/") ? value : `/${value}`;
}

export const routePaths = {
  adminPlatformPolicies: routePath("adminPlatformPolicies"),
  adminPlatformPolicyDetail: routePath("adminPlatformPolicyDetail"),
  adminPlatformPolicyEdit: routePath("adminPlatformPolicyEdit"),
  adminPlatformPolicyNew: routePath("adminPlatformPolicyNew"),
  dashboard: routePath("dashboard"),
  dashboardAdoption: routePath("dashboardAdoption"),
  dashboardCost: routePath("dashboardCost"),
  dashboardInventory: routePath("dashboardInventory"),
  dashboardProvisioning: routePath("dashboardProvisioning"),
  dashboardReliability: routePath("dashboardReliability"),
  dashboardUsage: routePath("dashboardUsage"),
  docs: routePath("docs"),
  docsCliInstallHsctl: routePath("docsCliInstallHsctl"),
  docsRefusalResourceLimits: routePath("docsRefusalResourceLimits"),
  docsRunbookGithubJira: routePath("docsRunbookGithubJira"),
  docsRunbookGitlabJira: routePath("docsRunbookGitlabJira"),
  docsServicesAuthentication: routePath("docsServicesAuthentication"),
  gatewayDetail: routePath("gatewayDetail"),
  gatewayList: routePath("gatewayList"),
  gatewayNew: routePath("gatewayNew"),
  home: routes.home,
  login: routePath("login"),
  metrics: routePath("metrics"),
  platformServiceAccountDetail: routePath("platformServiceAccountDetail"),
  platformServiceAccounts: routePath("platformServiceAccounts"),
  repositories: routePath("repositories"),
  repositoryDetail: routePath("repositoryDetail"),
} as const;

/**
 * The public docs routes (WEB-UDOC-01). The BFF serves the SPA document for
 * exactly these paths without a session (WEB-UDOC-02).
 */
export const docsRouteNames = [
  "docs",
  "docsCliInstallHsctl",
  "docsRefusalResourceLimits",
  "docsRunbookGithubJira",
  "docsRunbookGitlabJira",
  "docsServicesAuthentication",
] as const satisfies readonly RouteName[];

export function gatewayDetailPath(gatewayId: string): string {
  return routePaths.gatewayDetail.replace(
    ":gatewayId",
    encodeURIComponent(gatewayId),
  );
}

export function platformPolicyDetailPath(policyId: string): string {
  return routePaths.adminPlatformPolicyDetail.replace(
    ":policyId",
    encodeURIComponent(policyId),
  );
}

export function platformPolicyEditPath(policyId: string): string {
  return routePaths.adminPlatformPolicyEdit.replace(
    ":policyId",
    encodeURIComponent(policyId),
  );
}

export function platformServiceAccountDetailPath(accountId: string): string {
  return routePaths.platformServiceAccountDetail.replace(
    ":accountId",
    encodeURIComponent(accountId),
  );
}

/** The detail page of a repository registration (WEB-REPO-02). */
export function repositoryDetailPath(repositoryId: string): string {
  return routePaths.repositoryDetail.replace(
    ":repositoryId",
    encodeURIComponent(repositoryId),
  );
}
