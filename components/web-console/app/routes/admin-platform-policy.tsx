import type {
  PolicyFindingOutcome,
  PolicyRolloutCondition,
} from "@openshift-online/hypershell-gateway-management-ui";
import { useRef, useState } from "react";
import { useNavigate, useParams, useSearchParams } from "react-router";

import { platformPolicyFailureKind } from "../application/platform-policies/platform-policy-operations";
import type {
  PlatformPolicyGatewaySortDirection,
  PlatformPolicyGatewaySortField,
} from "../application/platform-policies/platform-policy-types";
import type { PlatformPolicyDeleteNavigationState } from "../features/platform-policies/platform-policy-delete-toast";
import {
  PlatformPolicyDetailPage,
  toPlatformPolicyDetailTab,
  type PlatformPolicyGatewaysState,
} from "../features/platform-policies/platform-policy-detail-page";
import {
  platformPolicyDefaultPageSize,
  platformPolicyGatewayOptionsSize,
  platformPolicyPageSizes,
} from "../features/platform-policies/platform-policy-query-keys";
import type {
  PlatformPolicyDialog,
  PlatformPolicyWriteFailure,
} from "../features/platform-policies/platform-policy-summary";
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
  gatewayDetailPath,
  platformPolicyEditPath,
  routePaths,
} from "../../shared/routes";

export const meta = createPageMeta(
  "app.platformPolicies.page.detailTitle",
  "app.platformPolicies.page.detailDescription",
);

const pageSizes: ReadonlySet<number> = new Set(platformPolicyPageSizes);

function toPageSize(value: string | null): number {
  const requested = Number(value);
  return pageSizes.has(requested) ? requested : platformPolicyDefaultPageSize;
}

function toCondition(value: string | null): PolicyRolloutCondition | undefined {
  return value === "applied" || value === "pending" || value === "unsupported"
    ? value
    : undefined;
}

function toSortField(value: string | null): PlatformPolicyGatewaySortField {
  return value === "condition" || value === "would_reject_24h"
    ? value
    : "gateway_name";
}

function toSortDirection(
  value: string | null,
): PlatformPolicyGatewaySortDirection {
  return value === "desc" ? "desc" : "asc";
}

function toOutcome(value: string | null): PolicyFindingOutcome | undefined {
  return value === "would-reject" || value === "would-add-defaults"
    ? value
    : undefined;
}

function PlatformPolicyRouteContent() {
  const { policyId = "" } = useParams();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const policyQuery = usePlatformPolicy(policyId);
  const settingsQuery = usePlatformPolicySettings();
  const gatewayId = searchParams.get("gateway") ?? undefined;
  const outcome = toOutcome(searchParams.get("outcome"));
  const page = Math.max(1, Number(searchParams.get("page")) || 1);
  const size = toPageSize(searchParams.get("size"));
  const activeTab = toPlatformPolicyDetailTab(searchParams.get("tab"));
  // Gateways tab state lives in the URL (WEB-PADM-04); the search text is
  // debounced 250 ms before it joins the query identity.
  const gatewaysState: PlatformPolicyGatewaysState = {
    ...(toCondition(searchParams.get("gcondition"))
      ? { condition: toCondition(searchParams.get("gcondition")) }
      : {}),
    direction: toSortDirection(searchParams.get("gdir")),
    page: Math.max(1, Number(searchParams.get("gpage")) || 1),
    search: searchParams.get("gq") ?? "",
    size: toPageSize(searchParams.get("gsize")),
    sortField: toSortField(searchParams.get("gsort")),
  };
  const debouncedGatewaySearch = useDebouncedPolicySearch(
    gatewaysState.search.trim(),
  );
  const gatewaysQuery = usePlatformPolicyGateways(
    policyId,
    {
      ...(gatewaysState.condition
        ? { condition: gatewaysState.condition }
        : {}),
      direction: gatewaysState.direction,
      page: gatewaysState.page,
      ...(debouncedGatewaySearch ? { search: debouncedGatewaySearch } : {}),
      size: gatewaysState.size,
      sortField: gatewaysState.sortField,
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
  const findingsQuery = usePlatformPolicyFindings(policyId, {
    ...(gatewayId ? { gatewayId } : {}),
    ...(outcome ? { outcome } : {}),
    page,
    size,
  });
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
  const updateParams = (values: Record<string, string | undefined>) => {
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        for (const [name, value] of Object.entries(values)) {
          if (value === undefined || value === "") {
            next.delete(name);
          } else {
            next.set(name, value);
          }
        }
        return next;
      },
      { replace: true },
    );
  };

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
        isError: findingsQuery.isError,
        isLoading: findingsQuery.isPending,
        items: findingsQuery.data?.items ?? [],
        page,
        size,
        total: findingsQuery.data?.total ?? 0,
      }}
      findingsFilter={{
        ...(gatewayId ? { gatewayId } : {}),
        ...(outcome ? { outcome } : {}),
      }}
      gatewayOptions={{
        isLoading:
          gatewayOptionsQuery.isPending ||
          debouncedOptionsSearch !== gatewayOptionsSearch.trim(),
        items: gatewayOptionsQuery.data?.items ?? [],
      }}
      gateways={{
        isError: gatewaysQuery.isError,
        isLoading: gatewaysQuery.isPending,
        items: gatewaysQuery.data?.items ?? [],
        total: gatewaysQuery.data?.total ?? 0,
      }}
      gatewaysState={gatewaysState}
      isError={policyQuery.isError}
      isLoading={policyQuery.isPending}
      isNotFound={
        policyQuery.isError &&
        platformPolicyFailureKind(policyQuery.error) === "not-found"
      }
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
      onFindingsFilterChange={(filter) => {
        updateParams({
          gateway: filter.gatewayId,
          outcome: filter.outcome,
          page: undefined,
        });
      }}
      onFindingsPageChange={(nextPage, nextSize) => {
        updateParams({
          page: nextPage === 1 ? undefined : String(nextPage),
          size:
            nextSize === platformPolicyDefaultPageSize
              ? undefined
              : String(nextSize),
        });
      }}
      onGatewayOptionsSearchChange={setGatewayOptionsSearch}
      onGatewaysStateChange={(change) => {
        const next = { ...gatewaysState, ...change };
        updateParams({
          gcondition: next.condition,
          gdir: next.direction === "asc" ? undefined : next.direction,
          gpage: next.page === 1 ? undefined : String(next.page),
          gq: next.search,
          gsize:
            next.size === platformPolicyDefaultPageSize
              ? undefined
              : String(next.size),
          gsort: next.sortField === "gateway_name" ? undefined : next.sortField,
        });
      }}
      onRetry={() => {
        void policyQuery.refetch();
      }}
      onTabChange={(tab) => {
        setSearchParams((previous) => {
          const next = new URLSearchParams(previous);
          if (tab === "overview") {
            next.delete("tab");
          } else {
            next.set("tab", tab);
          }
          return next;
        });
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
