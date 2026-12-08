import { useParams, useSearchParams } from "react-router";

import { readBrowserRuntimeConfig } from "../composition/browser-runtime-config";
import { PlatformServiceAccountDetailPage } from "../features/platform-service-accounts/platform-service-account-detail-page";
import { PlatformServiceAccountToastProvider } from "../features/platform-service-accounts/platform-service-account-toasts";
import { parsePlatformServiceAccountDetailTab } from "../features/platform-service-accounts/platform-service-account-url-state";
import { RequirePlatformServiceAccountAccess } from "../features/platform-service-accounts/require-platform-service-account-access";
import { usePlatformServiceAccountAccess } from "../features/platform-service-accounts/use-platform-service-account-access";
import { createPageMeta } from "../lib/page-meta";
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
        onTabChange={(tab) => {
          setSearchParams((previous) => {
            const next = new URLSearchParams(previous);
            if (tab === "details") {
              next.delete("tab");
            } else {
              next.set("tab", tab);
            }
            return next;
          });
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
