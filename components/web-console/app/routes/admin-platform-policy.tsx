import { useRetry } from "@openshift-online/hypershell-gateway-management-ui";
import { useEffect, useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router";

import { platformPolicyFailureKind } from "../application/platform-policies/platform-policy-operations";
import type { PlatformPolicyDeleteNavigationState } from "../features/platform-policies/platform-policy-delete-toast";
import { PlatformPolicyDetailPage } from "../features/platform-policies/platform-policy-detail-page";
import { platformPolicyGatewayOptionsSize } from "../features/platform-policies/platform-policy-query-keys";
import type {
  PlatformPolicyDialog,
  PlatformPolicyWriteFailure,
} from "../features/platform-policies/platform-policy-summary";
import {
  platformPolicyDetailTabUrlSchema,
  platformPolicyFindingsUrlSchema,
  platformPolicyGatewaysUrlSchema,
  platformPolicyPageCorrection,
} from "../features/platform-policies/platform-policy-url-state";
import { RequirePlatformPolicyAdmin } from "../features/platform-policies/require-platform-policy-admin";
import {
  useDebouncedPolicySearch,
  usePlatformPolicy,
  usePlatformPolicyFindings,
  usePlatformPolicyGateways,
  usePlatformPolicyImpact,
  usePlatformPolicySettings,
  usePlatformPolicyWrites,
} from "../features/platform-policies/use-platform-policies";
import { createPageMeta } from "../lib/page-meta";
import {
  readUrlState,
  urlStateNavigateOptions,
  writeUrlState,
} from "../lib/url-state";
import {
  gatewayDetailPath,
  platformPolicyEditPath,
  routePaths,
} from "../../shared/routes";

export const meta = createPageMeta(
  "app.platformPolicies.page.detailTitle",
  "app.platformPolicies.page.detailDescription",
);

/**
 * True while a tab shows its loading state: the first load, a move from a page
 * past the end (WEB-PADM-04.06), or a new page loading while the page kept on
 * screen is empty.
 */
function isPageLoading(
  query: {
    data: { items: readonly unknown[] } | undefined;
    isPending: boolean;
    isPlaceholderData: boolean;
  },
  pageCorrection: number | undefined,
): boolean {
  return (
    query.isPending ||
    pageCorrection !== undefined ||
    (query.isPlaceholderData && query.data?.items.length === 0)
  );
}

function PlatformPolicyRouteContent() {
  const { policyId = "" } = useParams();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const policyQuery = usePlatformPolicy(policyId);
  const settingsQuery = usePlatformPolicySettings();
  // Tab, Gateways tab, and Audit findings tab state live in the URL with
  // prefixed parameters (WEB-PADM-04, WEB-DATA-05).
  const { tab: activeTab } = readUrlState(
    platformPolicyDetailTabUrlSchema,
    searchParams,
  );
  const gatewaysState = readUrlState(
    platformPolicyGatewaysUrlSchema,
    searchParams,
  );
  const findingsState = readUrlState(
    platformPolicyFindingsUrlSchema,
    searchParams,
  );
  // The gateway search text is debounced 250 ms before it joins the query
  // identity.
  const debouncedGatewaySearch = useDebouncedPolicySearch(
    gatewaysState.search.trim(),
  );
  // The Gateways tab reads its sub-collection only while it is active
  // (WEB-PADM-04.08).
  const gatewaysQuery = usePlatformPolicyGateways(
    policyId,
    {
      ...(gatewaysState.condition
        ? { condition: gatewaysState.condition }
        : {}),
      direction: gatewaysState.order,
      page: gatewaysState.page,
      ...(debouncedGatewaySearch ? { search: debouncedGatewaySearch } : {}),
      size: gatewaysState.size,
      sortField: gatewaysState.sort,
    },
    activeTab === "gateways",
  );
  const [gatewayOptionsSearch, setGatewayOptionsSearch] = useState("");
  const debouncedOptionsSearch = useDebouncedPolicySearch(
    gatewayOptionsSearch.trim(),
  );
  const gatewayOptionsQuery = usePlatformPolicyGateways(
    policyId,
    {
      page: 1,
      ...(debouncedOptionsSearch ? { search: debouncedOptionsSearch } : {}),
      size: platformPolicyGatewayOptionsSize,
    },
    activeTab === "findings",
  );
  // The findings page is read whichever tab is open, because the Audit
  // findings tab title shows its count (WEB-PADM-04.08, Approved Departures).
  const findingsQuery = usePlatformPolicyFindings(policyId, {
    ...(findingsState.gatewayId ? { gatewayId: findingsState.gatewayId } : {}),
    order: findingsState.order,
    ...(findingsState.outcome ? { outcome: findingsState.outcome } : {}),
    page: findingsState.page,
    size: findingsState.size,
  });
  // A settled page past the end moves to the last page and replaces the
  // history entry (WEB-PADM-04.06).
  const gatewaysPageCorrection =
    activeTab === "gateways" && !gatewaysQuery.isPlaceholderData
      ? platformPolicyPageCorrection(
          gatewaysState.page,
          gatewaysState.size,
          gatewaysQuery.data,
        )
      : undefined;
  const findingsPageCorrection =
    activeTab === "findings" && !findingsQuery.isPlaceholderData
      ? platformPolicyPageCorrection(
          findingsState.page,
          findingsState.size,
          findingsQuery.data,
        )
      : undefined;
  useEffect(() => {
    if (
      gatewaysPageCorrection === undefined &&
      findingsPageCorrection === undefined
    ) {
      return;
    }
    setSearchParams((previous) => {
      let next = previous;
      if (gatewaysPageCorrection !== undefined) {
        next = writeUrlState(platformPolicyGatewaysUrlSchema, next, {
          ...readUrlState(platformPolicyGatewaysUrlSchema, next),
          page: gatewaysPageCorrection,
        });
      }
      if (findingsPageCorrection !== undefined) {
        next = writeUrlState(platformPolicyFindingsUrlSchema, next, {
          ...readUrlState(platformPolicyFindingsUrlSchema, next),
          page: findingsPageCorrection,
        });
      }
      return next;
    }, urlStateNavigateOptions("page-correction"));
  }, [findingsPageCorrection, gatewaysPageCorrection, setSearchParams]);
  // A Retry refetch of a failed tab query keeps the alert on screen with
  // Retry disabled until it settles (WEB-PADM-04.07).
  const gatewaysRetry = useRetry(() => gatewaysQuery.refetch());
  const findingsRetry = useRetry(() => findingsQuery.refetch());
  // A Retry refetch of the failed policy read keeps the load error on screen
  // until it settles (error-recovery).
  const policyRetry = useRetry(() => policyQuery.refetch());
  const [dialog, setDialog] = useState<PlatformPolicyDialog>();
  const enforcing = dialog?.kind === "policy-mode" && dialog.to === "enforce";
  const policyImpactQuery = usePlatformPolicyImpact(policyId, enforcing);
  const [writeFailure, setWriteFailure] =
    useState<PlatformPolicyWriteFailure>();
  // The delete removes the policy from the cache before it settles, so the
  // name for the list toast is captured when the delete is confirmed.
  const deletingPolicyName = useRef<string | undefined>(undefined);
  const writes = usePlatformPolicyWrites({
    globalMode: settingsQuery.data?.mode ?? "audit",
    onSettled: (settled, failure) => {
      setDialog(undefined);
      setWriteFailure(failure);
      if (!failure && settled.kind === "delete") {
        // The list shows the delete result as a toast (WEB-PADM-14).
        const state: PlatformPolicyDeleteNavigationState = {
          deletedPolicyName: deletingPolicyName.current,
        };
        void navigate(routePaths.adminPlatformPolicies, { state });
      }
    },
  });
  return (
    <PlatformPolicyDetailPage
      activeTab={activeTab}
      dialog={dialog}
      dialogImpact={{
        data: policyImpactQuery.data,
        isError: policyImpactQuery.isError,
        isLoading: policyImpactQuery.isPending,
      }}
      findings={{
        // The tab title shows the server total for the current filters, and
        // no count while that total is not known (WEB-PADM-04).
        count:
          findingsQuery.isSuccess && !findingsQuery.isPlaceholderData
            ? findingsQuery.data.total
            : undefined,
        isError: findingsQuery.isError || findingsRetry.isRetrying,
        isLoading: isPageLoading(findingsQuery, findingsPageCorrection),
        isRefreshing: findingsQuery.isFetching && !findingsQuery.isPending,
        isRetrying: findingsRetry.isRetrying,
        items: findingsQuery.data?.items ?? [],
        onRefresh: () => {
          void findingsQuery.refetch();
        },
        onRetry: findingsRetry.retry,
        total: findingsQuery.data?.total ?? 0,
      }}
      findingsState={findingsState}
      gatewayOptions={{
        isLoading:
          gatewayOptionsQuery.isPending ||
          debouncedOptionsSearch !== gatewayOptionsSearch.trim(),
        items: gatewayOptionsQuery.data?.items ?? [],
      }}
      gateways={{
        isError: gatewaysQuery.isError || gatewaysRetry.isRetrying,
        isLoading: isPageLoading(gatewaysQuery, gatewaysPageCorrection),
        isRefreshing: gatewaysQuery.isFetching && !gatewaysQuery.isPending,
        isRetrying: gatewaysRetry.isRetrying,
        items: gatewaysQuery.data?.items ?? [],
        onRefresh: () => {
          void gatewaysQuery.refetch();
        },
        onRetry: gatewaysRetry.retry,
        total: gatewaysQuery.data?.total ?? 0,
      }}
      gatewaysState={gatewaysState}
      isError={policyQuery.isError || policyRetry.isRetrying}
      isLoading={policyQuery.isPending && !policyRetry.isRetrying}
      isNotFound={
        policyQuery.isError &&
        platformPolicyFailureKind(policyQuery.error) === "not-found"
      }
      isRetrying={policyRetry.isRetrying}
      isWriting={writes.isWriting}
      links={{
        editHref: platformPolicyEditPath,
        gatewayHref: gatewayDetailPath,
        listHref: routePaths.adminPlatformPolicies,
        onNavigate: (href) => {
          void navigate(href);
        },
      }}
      onConfirmDialog={(confirmed) => {
        setWriteFailure(undefined);
        if (confirmed.kind === "delete") {
          deletingPolicyName.current = policyQuery.data?.name;
        }
        writes.write(confirmed);
      }}
      onDialogChange={setDialog}
      onDismissWriteFailure={() => {
        setWriteFailure(undefined);
      }}
      onFindingsStateChange={(state, reason) => {
        setSearchParams(
          (previous) =>
            writeUrlState(platformPolicyFindingsUrlSchema, previous, state),
          urlStateNavigateOptions(reason),
        );
      }}
      onGatewayOptionsSearchChange={setGatewayOptionsSearch}
      onGatewaysStateChange={(state, reason) => {
        setSearchParams(
          (previous) =>
            writeUrlState(platformPolicyGatewaysUrlSchema, previous, state),
          urlStateNavigateOptions(reason),
        );
      }}
      onRetry={policyRetry.retry}
      onTabChange={(tab) => {
        setSearchParams(
          (previous) =>
            writeUrlState(platformPolicyDetailTabUrlSchema, previous, { tab }),
          urlStateNavigateOptions("tab"),
        );
      }}
      policy={policyQuery.data}
      settings={settingsQuery.data}
      writeFailure={writeFailure}
    />
  );
}

export default function PlatformPolicyRoute() {
  return (
    <RequirePlatformPolicyAdmin>
      <PlatformPolicyRouteContent />
    </RequirePlatformPolicyAdmin>
  );
}
