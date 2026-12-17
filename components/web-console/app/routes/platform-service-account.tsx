import { useParams, useSearchParams } from "react-router";

import { readBrowserRuntimeConfig } from "../composition/browser-runtime-config";
import { PlatformServiceAccountDetailPage } from "../features/platform-service-accounts/platform-service-account-detail-page";
import { PlatformServiceAccountToastProvider } from "../features/platform-service-accounts/platform-service-account-toasts";
import {
  parsePlatformServiceAccountDetailTab,
  parsePlatformServiceAccountGatewaysPaging,
  writePlatformServiceAccountDetailTab,
  writePlatformServiceAccountGatewaysPaging,
} from "../features/platform-service-accounts/platform-service-account-url-state";
import { RequirePlatformServiceAccountAccess } from "../features/platform-service-accounts/require-platform-service-account-access";
import { usePlatformServiceAccountAccess } from "../features/platform-service-accounts/use-platform-service-account-access";
import { createPageMeta } from "../lib/page-meta";
import { urlStateNavigateOptions } from "../lib/url-state";
import { gatewayDetailPath, routePaths } from "../../shared/routes";

export const meta = createPageMeta(
  "app.platformServiceAccounts.page.detailTitle",
  "app.platformServiceAccounts.page.detailDescription",
);

function PlatformServiceAccountRouteContent() {
  const { accountId = "" } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const access = usePlatformServiceAccountAccess();
  const { costCenterLookupUrl } = readBrowserRuntimeConfig();
  return (
    <PlatformServiceAccountToastProvider>
      <PlatformServiceAccountDetailPage
        accountId={accountId}
        collectionHref={routePaths.platformServiceAccounts}
        {...(costCenterLookupUrl === undefined ? {} : { costCenterLookupUrl })}
        currentUser={{
          isPlatformAdmin: access.isPlatformAdmin,
          ...(access.username === undefined
            ? {}
            : { username: access.username }),
        }}
        gatewayHref={gatewayDetailPath}
        gatewaysPaging={parsePlatformServiceAccountGatewaysPaging(searchParams)}
        onGatewaysPagingChange={(next, reason) => {
          // A page or page-size change adds a history entry; a correction of a
          // page past the end replaces it (WEB-DATA-05, WEB-PSA-20).
          setSearchParams(
            (previous) =>
              writePlatformServiceAccountGatewaysPaging(previous, next),
            urlStateNavigateOptions(reason),
          );
        }}
        onTabChange={(tab) => {
          setSearchParams(
            (previous) => writePlatformServiceAccountDetailTab(previous, tab),
            urlStateNavigateOptions("tab"),
          );
        }}
        tab={parsePlatformServiceAccountDetailTab(searchParams)}
      />
    </PlatformServiceAccountToastProvider>
  );
}

export default function PlatformServiceAccountRoute() {
  return (
    <RequirePlatformServiceAccountAccess gatewaysHref={routePaths.gatewayList}>
      <PlatformServiceAccountRouteContent />
    </RequirePlatformServiceAccountAccess>
  );
}
