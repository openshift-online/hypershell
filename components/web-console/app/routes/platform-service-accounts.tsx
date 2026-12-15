import { useSearchParams } from "react-router";

import { readBrowserRuntimeConfig } from "../composition/browser-runtime-config";
import { PlatformServiceAccountsPage } from "../features/platform-service-accounts/platform-service-accounts-page";
import {
  PlatformServiceAccountNavigationToast,
  PlatformServiceAccountToastProvider,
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

function PlatformServiceAccountsRouteContent() {
  const [searchParams, setSearchParams] = useSearchParams();
  const access = usePlatformServiceAccountAccess();
  const { costCenterLookupUrl } = readBrowserRuntimeConfig();
  return (
    <PlatformServiceAccountToastProvider>
      <PlatformServiceAccountNavigationToast />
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
