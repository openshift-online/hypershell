import { useState } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";

import {
  deletedPolicyNameFromNavigationState,
  PlatformPolicyDeleteToast,
} from "../features/platform-policies/platform-policy-delete-toast";
import type { PlatformPolicyDialog } from "../features/platform-policies/platform-policy-summary";
import { PlatformPoliciesPage } from "../features/platform-policies/platform-policies-page";
import type { PlatformPolicyWriteFailure } from "../features/platform-policies/platform-policy-summary";
import {
  platformPolicyListUrlSchema,
  type PlatformPolicyListState,
} from "../features/platform-policies/platform-policy-url-state";
import { RequirePlatformPolicyAdmin } from "../features/platform-policies/require-platform-policy-admin";
import {
  usePlatformPolicies,
  usePlatformPolicyGlobalImpact,
  usePlatformPolicyImpact,
  usePlatformPolicySettings,
  usePlatformPolicyWrites,
} from "../features/platform-policies/use-platform-policies";
import { createPageMeta } from "../lib/page-meta";
import {
  readUrlState,
  urlStateNavigateOptions,
  writeUrlState,
  type UrlStateChangeReason,
} from "../lib/url-state";
import {
  platformPolicyDetailPath,
  platformPolicyEditPath,
  routePaths,
} from "../../shared/routes";

export const meta = createPageMeta(
  "app.platformPolicies.page.title",
  "app.platformPolicies.page.description",
);

/**
 * Shows the result of a policy delete that the detail view passed in
 * navigation state (WEB-PADM-14). Closing the toast, or its timeout, clears
 * that state so that history navigation and reloads do not show it again.
 */
function PolicyDeleteToast() {
  const location = useLocation();
  const navigate = useNavigate();
  const [policyName, setPolicyName] = useState(() =>
    deletedPolicyNameFromNavigationState(location.state),
  );
  const onClose = () => {
    setPolicyName(undefined);
    void navigate(location, { replace: true, state: null });
  };

  return (
    <PlatformPolicyDeleteToast onClose={onClose} policyName={policyName} />
  );
}

function PlatformPoliciesRouteContent() {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const policiesQuery = usePlatformPolicies();
  const settingsQuery = usePlatformPolicySettings();
  const [dialog, setDialog] = useState<PlatformPolicyDialog>();
  // Cold load: the policy list pages, the settings read, and the global
  // enforcement impact read, whatever the fleet size (WEB-PADM-02).
  const globalImpactQuery = usePlatformPolicyGlobalImpact();
  const enforcingPolicyId =
    dialog?.kind === "policy-mode" && dialog.to === "enforce"
      ? dialog.policyId
      : "";
  const policyImpactQuery = usePlatformPolicyImpact(
    enforcingPolicyId,
    enforcingPolicyId.length > 0,
  );
  const dialogImpactQuery =
    dialog?.kind === "policy-mode" ? policyImpactQuery : globalImpactQuery;
  const [writeFailure, setWriteFailure] =
    useState<PlatformPolicyWriteFailure>();
  const writes = usePlatformPolicyWrites({
    globalMode: settingsQuery.data?.mode ?? "audit",
    onSettled: (_dialog, failure) => {
      setDialog(undefined);
      setWriteFailure(failure);
    },
  });
  // Search, sort, and paging live in the URL (WEB-PADM-02, WEB-DATA-05).
  const listState = readUrlState(platformPolicyListUrlSchema, searchParams);
  const onListStateChange = (
    state: PlatformPolicyListState,
    reason: UrlStateChangeReason,
  ) => {
    setSearchParams(
      (previous) => writeUrlState(platformPolicyListUrlSchema, previous, state),
      urlStateNavigateOptions(reason),
    );
  };

  return (
    <PlatformPoliciesPage
      dialog={dialog}
      dialogImpact={{
        data: dialogImpactQuery.data,
        isError: dialogImpactQuery.isError,
        isLoading: dialogImpactQuery.isPending,
      }}
      globalImpact={{
        data: globalImpactQuery.data,
        isError: globalImpactQuery.isError,
        isLoading: globalImpactQuery.isPending,
      }}
      isError={policiesQuery.isError || settingsQuery.isError}
      isLoading={policiesQuery.isPending || settingsQuery.isPending}
      isWriting={writes.isWriting}
      links={{
        createHref: routePaths.adminPlatformPolicyNew,
        detailHref: platformPolicyDetailPath,
        editHref: platformPolicyEditPath,
        gatewaysHref: (policyId) =>
          `${platformPolicyDetailPath(policyId)}?tab=gateways`,
        onNavigate: (href) => {
          void navigate(href);
        },
      }}
      listState={listState}
      onConfirmDialog={(confirmed) => {
        setWriteFailure(undefined);
        writes.write(confirmed);
      }}
      onDialogChange={setDialog}
      onDismissWriteFailure={() => {
        setWriteFailure(undefined);
      }}
      onListStateChange={onListStateChange}
      onRetry={() => {
        void policiesQuery.refetch();
        void settingsQuery.refetch();
      }}
      policies={policiesQuery.data ?? []}
      settings={settingsQuery.data}
      writeFailure={writeFailure}
    />
  );
}

export default function PlatformPoliciesRoute() {
  return (
    <RequirePlatformPolicyAdmin>
      <PlatformPoliciesRouteContent />
      <PolicyDeleteToast />
    </RequirePlatformPolicyAdmin>
  );
}
