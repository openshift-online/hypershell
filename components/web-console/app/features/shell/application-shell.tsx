import {
  Breadcrumb,
  BreadcrumbItem,
  Button,
  Masthead,
  MastheadBrand,
  MastheadContent,
  MastheadLogo,
  MastheadMain,
  MastheadToggle,
  Nav,
  NavGroup,
  NavItem,
  NavList,
  Page,
  PageSidebar,
  PageSidebarBody,
  PageToggleButton,
  SkipToContent,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
} from "@patternfly/react-core";
import { MoonIcon, SunIcon } from "@patternfly/react-icons";
import {
  gatewayMessages,
  gatewayQueryKey,
  GatewayUiProvider,
  type GatewayUiNavigation,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  DashboardUiProvider,
  type DashboardUiNavigation,
} from "@openshift-online/hypershell-operational-dashboard-ui";
import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { FormattedMessage, useIntl } from "react-intl";
import { Link, Outlet, useLocation, useNavigate } from "react-router";

import { dashboardOperations } from "../../composition/dashboard-composition";
import { gatewayOperations } from "../../composition/gateway-composition";
import { platformServiceAccountOperations } from "../../composition/platform-service-account-composition";
import { repositoryRegistrationOperations } from "../../composition/repository-registration-composition";
import {
  hasDashboardViewerRole,
  hasPlatformAdminRole,
} from "../../lib/session-roles";
import { messages } from "../../i18n/messages";
import productLogo from "../../../../../images/brand/logo.png";
import { platformPoliciesMessages } from "../platform-policies/platform-policies-messages";
import {
  platformServiceAccountError,
  retryPlatformServiceAccountQuery,
} from "../platform-service-accounts/platform-service-account-errors";
import { platformServiceAccountsMessages } from "../platform-service-accounts/platform-service-accounts-messages";
import { platformServiceAccountQueryKeys } from "../platform-service-accounts/platform-service-account-query-keys";
import { usePlatformServiceAccountAccess } from "../platform-service-accounts/use-platform-service-account-access";
import {
  repositoryRegistrationError,
  retryRepositoryRegistrationQuery,
} from "../repository-registrations/repository-registration-errors";
import { repositoryRegistrationMessages } from "../repository-registrations/repository-registration-messages";
import { repositoryRegistrationQueryKeys } from "../repository-registrations/repository-registration-query-keys";
import { useRepositoryRegistrationAccess } from "../repository-registrations/use-repository-registration-access";
import { repositoryRegistrationDetailStaleMilliseconds } from "../repository-registrations/use-repository-registrations";
import { TerminalProvider } from "../terminal/terminal-context";
import { TerminalDrawer } from "../terminal/terminal-drawer";
import { TerminalTrigger } from "../terminal/terminal-trigger";
import { usePlatformPolicy } from "../platform-policies/use-platform-policies";
import { usePlatformPolicyAccess } from "../platform-policies/use-platform-policy-access";
import { useColorScheme } from "./use-color-scheme";
import { useRouteHeadingFocus } from "./route-focus";
import { SessionUnavailable } from "./session-unavailable";
import { useSession } from "./use-session";
import { SignInAction } from "./sign-in-action";
import { UserMenu } from "./user-menu";
import {
  gatewayDetailPath,
  platformPolicyDetailPath,
  platformServiceAccountDetailPath,
  routePaths,
} from "../../../shared/routes";
import styles from "./application-shell.module.css";

export function ApplicationShell() {
  const intl = useIntl();
  const sessionQuery = useSession();
  const session = sessionQuery.data;
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const gatewayNavigation = useMemo<GatewayUiNavigation>(
    () => ({
      collectionHref: routePaths.gatewayList,
      createHref: routePaths.gatewayNew,
      detailHref: gatewayDetailPath,
      navigate: (href, options) => navigate(href, options),
      platformServiceAccountDetailHref: platformServiceAccountDetailPath,
      platformServiceAccountsHref: routePaths.platformServiceAccounts,
    }),
    [navigate],
  );
  const dashboardNavigation = useMemo<DashboardUiNavigation>(
    () => ({
      adoptionHref: routePaths.dashboardAdoption,
      collectionHref: routePaths.gatewayList,
      costHref: routePaths.dashboardCost,
      dashboardHref: routePaths.dashboard,
      inventoryHref: routePaths.dashboardInventory,
      provisioningHref: routePaths.dashboardProvisioning,
      reliabilityHref: routePaths.dashboardReliability,
      usageHref: routePaths.dashboardUsage,
      navigate: (href) => navigate(href),
    }),
    [navigate],
  );
  const gatewayCurrentUser = useMemo(
    () => ({
      isPlatformAdmin: hasPlatformAdminRole(session?.roles ?? []),
      subject: session?.user?.sub,
      username: session?.user?.preferredUsername,
    }),
    [session?.roles, session?.user?.preferredUsername, session?.user?.sub],
  );
  const { scheme, toggle: toggleColorScheme } = useColorScheme();
  useRouteHeadingFocus(pathname);
  const segments = pathname.split("/").filter(Boolean);
  const isDocsRoute =
    pathname === routePaths.docs || pathname.startsWith(`${routePaths.docs}/`);
  const gatewaySegment = segments[0] === "gateways" ? segments[1] : undefined;
  const isNewGateway = gatewaySegment === "new";
  const gatewayId = isNewGateway ? undefined : gatewaySegment;
  const gatewayQuery = useQuery({
    enabled: gatewayId !== undefined,
    queryFn: ({ signal }) =>
      gatewayOperations.getGateway(gatewayId ?? "", signal),
    queryKey: gatewayQueryKey(gatewayId ?? ""),
  });
  // Policy administration is visible only to platform-policy:admin or
  // platform:admin holders (WEB-PADM-01). The API remains the enforcement point.
  // Public docs pages offer their own sign-in link, so on them an expired
  // session hides the item instead of navigating to sign-in (WEB-UDOC-03).
  const platformPolicyAccess = usePlatformPolicyAccess({
    signInInPage: segments[0] === "docs",
  });
  const isPolicyAdminRoute =
    segments[0] === "admin" && segments[1] === "platform-policies";
  const policySegment = isPolicyAdminRoute ? segments[2] : undefined;
  const isNewPolicy = policySegment === "new";
  const isEditPolicy = isPolicyAdminRoute && segments[3] === "edit";
  const policyId =
    policySegment && !isNewPolicy && platformPolicyAccess.isAuthorized
      ? policySegment
      : "";
  const policyQuery = usePlatformPolicy(policyId);
  // Platform service accounts are open to gateway creators and platform
  // admins (WEB-PSA-01). The detail breadcrumb shares the detail page's query.
  const platformServiceAccountAccess = usePlatformServiceAccountAccess();
  const isPlatformServiceAccountRoute =
    segments[0] === "platform-service-accounts";
  const platformServiceAccountId =
    isPlatformServiceAccountRoute && platformServiceAccountAccess.isAllowed
      ? segments[1]
      : undefined;
  const platformServiceAccountQuery = useQuery({
    enabled: platformServiceAccountId !== undefined,
    queryFn: ({ signal }) =>
      platformServiceAccountOperations.getPlatformServiceAccount(
        platformServiceAccountId ?? "",
        signal,
      ),
    queryKey: platformServiceAccountQueryKeys.detail(
      platformServiceAccountId ?? "",
    ),
    retry: retryPlatformServiceAccountQuery,
  });
  // Repository registrations are open to gateway creators and platform
  // admins (WEB-REPO-01). The detail breadcrumb shares the detail page's query.
  const repositoryAccess = useRepositoryRegistrationAccess();
  const isRepositoryRoute = segments[0] === "repositories";
  const repositoryId =
    isRepositoryRoute && repositoryAccess.isAllowed ? segments[1] : undefined;
  const repositoryQuery = useQuery({
    enabled: repositoryId !== undefined,
    queryFn: ({ signal }) =>
      repositoryRegistrationOperations.getRepositoryRegistration(
        repositoryId ?? "",
        signal,
      ),
    queryKey: repositoryRegistrationQueryKeys.detail(repositoryId ?? ""),
    retry: retryRepositoryRegistrationQuery,
    // The detail page's stale time, so the shared query does not refetch
    // more often than the page allows (WEB-REPO-08).
    staleTime: repositoryRegistrationDetailStaleMilliseconds,
  });

  const skipToContent = (
    <SkipToContent href="#main-content">
      <FormattedMessage {...messages.skipToContent} />
    </SkipToContent>
  );

  const masthead = (
    <Masthead>
      <MastheadMain>
        <MastheadToggle>
          <PageToggleButton
            aria-label={intl.formatMessage(messages.toggleNavigation)}
            isHamburgerButton
          />
        </MastheadToggle>
        <MastheadBrand>
          <MastheadLogo
            className={styles.brand}
            component={Link}
            {...{ to: routePaths.home }}
          >
            <img
              alt=""
              aria-hidden="true"
              className={styles.brandLogo}
              src={productLogo}
            />
            <FormattedMessage {...messages.productName} />
          </MastheadLogo>
        </MastheadBrand>
      </MastheadMain>
      <MastheadContent>
        <Toolbar isStatic>
          <ToolbarContent>
            <ToolbarItem align={{ default: "alignEnd" }}>
              <Button
                aria-label={intl.formatMessage(
                  scheme === "dark"
                    ? messages.switchToLightMode
                    : messages.switchToDarkMode,
                )}
                icon={scheme === "dark" ? <SunIcon /> : <MoonIcon />}
                onClick={toggleColorScheme}
                variant="plain"
              />
            </ToolbarItem>
            <ToolbarItem>
              <TerminalTrigger />
            </ToolbarItem>
            <ToolbarItem>
              <UserMenu />
              <SignInAction isDocsRoute={isDocsRoute} />
            </ToolbarItem>
          </ToolbarContent>
        </Toolbar>
      </MastheadContent>
    </Masthead>
  );

  let breadcrumb: React.ReactNode;
  if (gatewayId || isNewGateway) {
    breadcrumb = (
      <Breadcrumb aria-label={intl.formatMessage(messages.breadcrumbLabel)}>
        <BreadcrumbItem to={routePaths.gatewayList}>
          <FormattedMessage {...gatewayMessages.gateways} />
        </BreadcrumbItem>
        {gatewayId ? (
          <BreadcrumbItem isActive>
            {gatewayQuery.data?.name ??
              intl.formatMessage(gatewayMessages.gateway)}
          </BreadcrumbItem>
        ) : null}
        {isNewGateway ? (
          <BreadcrumbItem isActive>
            <FormattedMessage {...gatewayMessages.provisionGateway} />
          </BreadcrumbItem>
        ) : null}
      </Breadcrumb>
    );
  }

  if (
    isPolicyAdminRoute &&
    policySegment &&
    platformPolicyAccess.isAuthorized
  ) {
    breadcrumb = (
      <Breadcrumb aria-label={intl.formatMessage(messages.breadcrumbLabel)}>
        <BreadcrumbItem to={routePaths.adminPlatformPolicies}>
          {intl.formatMessage(platformPoliciesMessages.navPlatformPolicies)}
        </BreadcrumbItem>
        {isNewPolicy ? (
          <BreadcrumbItem isActive>
            {intl.formatMessage(platformPoliciesMessages.breadcrumbCreate)}
          </BreadcrumbItem>
        ) : null}
        {!isNewPolicy && isEditPolicy ? (
          <BreadcrumbItem to={platformPolicyDetailPath(policySegment)}>
            {policyQuery.data?.name ??
              intl.formatMessage(platformPoliciesMessages.breadcrumbPolicy)}
          </BreadcrumbItem>
        ) : null}
        {!isNewPolicy ? (
          <BreadcrumbItem isActive>
            {isEditPolicy
              ? intl.formatMessage(platformPoliciesMessages.breadcrumbEdit)
              : (policyQuery.data?.name ??
                intl.formatMessage(platformPoliciesMessages.breadcrumbPolicy))}
          </BreadcrumbItem>
        ) : null}
      </Breadcrumb>
    );
  }

  if (platformServiceAccountId !== undefined) {
    let currentItem: string;
    if (platformServiceAccountQuery.data) {
      currentItem = platformServiceAccountQuery.data.name;
    } else if (
      platformServiceAccountError(platformServiceAccountQuery.error)?.kind ===
      "not-found"
    ) {
      currentItem = intl.formatMessage(
        platformServiceAccountsMessages.breadcrumbNotFound,
      );
    } else if (platformServiceAccountQuery.isError) {
      currentItem = intl.formatMessage(
        platformServiceAccountsMessages.breadcrumbUnavailable,
      );
    } else {
      currentItem = intl.formatMessage(
        platformServiceAccountsMessages.breadcrumbLoading,
      );
    }
    breadcrumb = (
      <Breadcrumb aria-label={intl.formatMessage(messages.breadcrumbLabel)}>
        <BreadcrumbItem to={routePaths.platformServiceAccounts}>
          {intl.formatMessage(platformServiceAccountsMessages.navEntry)}
        </BreadcrumbItem>
        <BreadcrumbItem isActive>{currentItem}</BreadcrumbItem>
      </Breadcrumb>
    );
  }

  if (repositoryId !== undefined) {
    let currentItem: string;
    if (repositoryQuery.data) {
      currentItem = repositoryQuery.data.name;
    } else if (
      repositoryRegistrationError(repositoryQuery.error)?.kind === "not-found"
    ) {
      currentItem = intl.formatMessage(
        repositoryRegistrationMessages.breadcrumbNotFound,
      );
    } else if (repositoryQuery.isError) {
      currentItem = intl.formatMessage(
        repositoryRegistrationMessages.breadcrumbUnavailable,
      );
    } else {
      currentItem = intl.formatMessage(
        repositoryRegistrationMessages.breadcrumbLoading,
      );
    }
    breadcrumb = (
      <Breadcrumb aria-label={intl.formatMessage(messages.breadcrumbLabel)}>
        <BreadcrumbItem to={routePaths.repositories}>
          {intl.formatMessage(repositoryRegistrationMessages.navEntry)}
        </BreadcrumbItem>
        <BreadcrumbItem isActive>{currentItem}</BreadcrumbItem>
      </Breadcrumb>
    );
  }

  // Determine active navigation item based on current route
  const isGatewayRoute =
    pathname.startsWith(routePaths.gatewayList) ||
    pathname === routePaths.gatewayList;
  const isDashboardRoute = pathname.startsWith(routePaths.dashboard);
  const isOverviewRoute = pathname === routePaths.home;

  const sidebar = (
    <PageSidebar>
      <PageSidebarBody>
        <Nav aria-label={intl.formatMessage(messages.primaryNavigation)}>
          <NavList>
            <NavItem isActive={isOverviewRoute} key={routePaths.home}>
              <Link className={styles.navLink} to={routePaths.home}>
                {intl.formatMessage(messages.overview)}
              </Link>
            </NavItem>
            <NavItem isActive={isGatewayRoute} key={routePaths.gatewayList}>
              <Link className={styles.navLink} to={routePaths.gatewayList}>
                {intl.formatMessage(gatewayMessages.gateways)}
              </Link>
            </NavItem>
            {platformServiceAccountAccess.isAllowed ? (
              <NavItem
                isActive={isPlatformServiceAccountRoute}
                key={routePaths.platformServiceAccounts}
              >
                <Link
                  className={styles.navLink}
                  to={routePaths.platformServiceAccounts}
                >
                  {intl.formatMessage(platformServiceAccountsMessages.navEntry)}
                </Link>
              </NavItem>
            ) : null}
            {repositoryAccess.isAllowed ? (
              <NavItem
                isActive={isRepositoryRoute}
                key={routePaths.repositories}
              >
                <Link className={styles.navLink} to={routePaths.repositories}>
                  {intl.formatMessage(repositoryRegistrationMessages.navEntry)}
                </Link>
              </NavItem>
            ) : null}
            <NavItem isActive={isDashboardRoute} key={routePaths.dashboard}>
              <Link className={styles.navLink} to={routePaths.dashboard}>
                {intl.formatMessage(messages.dashboard)}
              </Link>
            </NavItem>
            <NavItem isActive={isDocsRoute} key={routePaths.docs}>
              <Link className={styles.navLink} to={routePaths.docs}>
                {intl.formatMessage(messages.documentation)}
              </Link>
            </NavItem>
          </NavList>
          {platformPolicyAccess.isAuthorized ? (
            <NavGroup
              title={intl.formatMessage(
                platformPoliciesMessages.navAdministration,
              )}
            >
              <NavItem
                isActive={isPolicyAdminRoute}
                key={routePaths.adminPlatformPolicies}
              >
                <Link
                  className={styles.navLink}
                  to={routePaths.adminPlatformPolicies}
                >
                  {intl.formatMessage(
                    platformPoliciesMessages.navPlatformPolicies,
                  )}
                </Link>
              </NavItem>
            </NavGroup>
          ) : null}
        </Nav>
      </PageSidebarBody>
    </PageSidebar>
  );

  return (
    <TerminalProvider>
      <DashboardUiProvider
        dashboard={dashboardOperations}
        isAdmin={hasDashboardViewerRole(session?.roles ?? [])}
        navigation={dashboardNavigation}
      >
        <GatewayUiProvider
          currentUser={gatewayCurrentUser}
          gateways={gatewayOperations}
          navigation={gatewayNavigation}
        >
          <TerminalDrawer>
            <Page
              breadcrumb={breadcrumb}
              isContentFilled
              isManagedSidebar
              mainContainerId="main-content"
              masthead={masthead}
              sidebar={sidebar}
              skipToContent={skipToContent}
            >
              {session?.unavailable && !isDocsRoute ? (
                // The session store is down (SEC-OIDC-16.03): the session is
                // unknown, so show a retryable state instead of route content
                // and never send the browser through the identity provider.
                // Public docs pages still render: their prose needs no session
                // (WEB-UDOC-03).
                <SessionUnavailable
                  isRetrying={sessionQuery.isFetching}
                  onRetry={() => {
                    void sessionQuery.refetch();
                  }}
                />
              ) : (
                <Outlet />
              )}
            </Page>
          </TerminalDrawer>
        </GatewayUiProvider>
      </DashboardUiProvider>
    </TerminalProvider>
  );
}
