import { useEffect } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";

import { readBrowserRuntimeConfig } from "../composition/browser-runtime-config";
import { PlatformServiceAccountsPage } from "../features/platform-service-accounts/platform-service-accounts-page";
import {
  PlatformServiceAccountToastProvider,
  toastFromNavigationState,
  usePlatformServiceAccountToasts,
} from "../features/platform-service-accounts/platform-service-account-toasts";
import {
  parsePlatformServiceAccountListState,
  writePlatformServiceAccountListState,
} from "../features/platform-service-accounts/platform-service-account-url-state";
import { RequirePlatformServiceAccountAccess } from "../features/platform-service-accounts/require-platform-service-account-access";
import { usePlatformServiceAccountAccess } from "../features/platform-service-accounts/use-platform-service-account-access";
import { createPageMeta } from "../lib/page-meta";
import {
  platformServiceAccountDetailPath,
  routePaths,
} from "../../shared/routes";

export const meta = createPageMeta(
  "app.platformServiceAccounts.page.title",
  "app.platformServiceAccounts.page.description",
);

/**
 * Shows a toast handed over in navigation state, for example after a delete
 * on the detail page (WEB-PSA-15), then clears the state so a refresh or Back
 * does not show it again.
 */
function NavigationToast() {
  const location = useLocation();
  const navigate = useNavigate();
  const pushToast = usePlatformServiceAccountToasts();
  const toast = toastFromNavigationState(location.state);
  useEffect(() => {
    if (toast) {
      pushToast(toast);
      void navigate(
        { hash: location.hash, search: location.search },
        { replace: true, state: null },
      );
    }
  }, [location.hash, location.search, navigate, pushToast, toast]);
  return null;
}

function PlatformServiceAccountsRouteContent() {
  const [searchParams, setSearchParams] = useSearchParams();
  const access = usePlatformServiceAccountAccess();
  const { costCenterLookupUrl } = readBrowserRuntimeConfig();
  return (
    <PlatformServiceAccountToastProvider>
      <NavigationToast />
      <PlatformServiceAccountsPage
        {...(costCenterLookupUrl === undefined ? {} : { costCenterLookupUrl })}
        detailHref={platformServiceAccountDetailPath}
        gatewaysHref={routePaths.gatewayList}
        isPlatformAdmin={access.isPlatformAdmin}
        listState={parsePlatformServiceAccountListState(searchParams)}
        onListStateChange={(next, options) => {
          setSearchParams(
            (previous) => writePlatformServiceAccountListState(previous, next),
            { replace: options.replace },
          );
        }}
      />
    </PlatformServiceAccountToastProvider>
  );
}

export default function PlatformServiceAccountsRoute() {
  return (
    <RequirePlatformServiceAccountAccess gatewaysHref={routePaths.gatewayList}>
      <PlatformServiceAccountsRouteContent />
    </RequirePlatformServiceAccountAccess>
  );
}
