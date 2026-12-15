import {
  defaultOpenShellGatewayServiceAccountListRequest,
  GatewayPage,
  type OpenShellGatewayServiceAccountListRequest,
  type OpenShellGatewayServiceAccountSortField,
  type OpenShellGatewayServiceAccountStatus,
  type ServiceAccountLeaveGuard,
  toGatewayDetailAttention,
  toGatewayDetailTab,
  type GatewayDetailAttention,
} from "@openshift-online/hypershell-gateway-management-ui";
import { lazy, Suspense, useCallback, useEffect, useRef } from "react";
import {
  useBlocker,
  useLocation,
  useParams,
  useSearchParams,
} from "react-router";
import { useIntl } from "react-intl";
import { PermissionGate } from "../features/shell/permission-gate";
import { createPageMeta } from "../lib/page-meta";

const GatewayServices = lazy(
  () => import("../features/sandbox-services/gateway-services"),
);

export const meta = createPageMeta(
  "app.page.gatewayDetails.title",
  "app.page.gateway.description",
);

const serviceAccountStatuses = new Set<OpenShellGatewayServiceAccountStatus>([
  "degraded",
  "deleting",
  "error",
  "expired",
  "provisioning",
  "ready",
  "revoked",
  "revoking",
]);
const serviceAccountSortFields =
  new Set<OpenShellGatewayServiceAccountSortField>([
    "created_at",
    "expires_at",
    "name",
    "role",
    "status",
  ]);

function positiveInteger(value: string | null, fallback: number): number {
  const parsed = Number(value);
  return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}

function serviceAccountCollectionState(
  searchParams: URLSearchParams,
): OpenShellGatewayServiceAccountListRequest {
  const defaults = defaultOpenShellGatewayServiceAccountListRequest;
  const status = searchParams.get("sa-status");
  const sort = searchParams.get("sa-sort");
  return {
    order: searchParams.get("sa-order") === "asc" ? "asc" : defaults.order,
    page: positiveInteger(searchParams.get("sa-page"), defaults.page),
    search: searchParams.get("sa-search") ?? defaults.search,
    size: Math.min(
      100,
      positiveInteger(searchParams.get("sa-size"), defaults.size),
    ),
    sort:
      sort &&
      serviceAccountSortFields.has(
        sort as OpenShellGatewayServiceAccountSortField,
      )
        ? (sort as OpenShellGatewayServiceAccountSortField)
        : defaults.sort,
    ...(status &&
    serviceAccountStatuses.has(status as OpenShellGatewayServiceAccountStatus)
      ? { status: status as OpenShellGatewayServiceAccountStatus }
      : {}),
  };
}

function setOrDelete(
  params: URLSearchParams,
  name: string,
  value: string,
  defaultValue: string,
) {
  if (value === defaultValue) {
    params.delete(name);
  } else {
    params.set(name, value);
  }
}

export default function GatewayRoute() {
  const { gatewayId = "" } = useParams();
  const intl = useIntl();
  const noRoleBody = intl.formatMessage({
    id: "gateway.services.noRoleBody",
    defaultMessage:
      "Only gateway owners and administrators can manage sandbox services. Ask a gateway owner for access.",
    description: "Permission required to manage services on this gateway.",
  });
  const location = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();
  const activeTab = toGatewayDetailTab(searchParams.get("tab"));
  const attention = toGatewayDetailAttention(searchParams.get("attention"));
  const isProvisioningSession = Boolean(
    (location.state as { gatewayProvisioned?: boolean } | null)
      ?.gatewayProvisioned,
  );
  const collectionState = serviceAccountCollectionState(searchParams);

  // The one-time service-account client secret exists only in the mounted
  // dialog view. Block in-app route navigation (Back/Forward, link clicks)
  // while it is unsaved so it is not silently discarded. The guard object is
  // owned by the dialog and surfaced through GatewayPage.
  const leaveGuardRef = useRef<ServiceAccountLeaveGuard | null>(null);
  const blocker = useBlocker(
    useCallback(() => leaveGuardRef.current?.shouldBlock() ?? false, []),
  );
  useEffect(() => {
    if (blocker.state !== "blocked") {
      return;
    }
    const guard = leaveGuardRef.current;
    if (!guard?.shouldBlock()) {
      blocker.proceed();
      return;
    }
    guard.confirmLeave({
      onCancel: () => {
        blocker.reset();
      },
      onConfirm: () => {
        blocker.proceed();
      },
    });
  }, [blocker]);

  return (
    <GatewayPage
      servicesDenied={
        <PermissionGate
          decision={{ state: "no-role" }}
          content={{
            area: intl.formatMessage({
              id: "gateway.services.area",
              defaultMessage: "sandbox services",
              description: "Area protected by gateway service permissions.",
            }),
            signedOutBody: noRoleBody,
            noRoleBody,
            nextAction: {
              href: location.pathname,
              label: intl.formatMessage({
                id: "gateway.services.backToDetails",
                defaultMessage: "Back to gateway details",
                description:
                  "Return to the gateway from its Services permission gate.",
              }),
            },
          }}
        >
          {null}
        </PermissionGate>
      }
      services={
        <Suspense>
          <GatewayServices key={gatewayId} gatewayId={gatewayId} />
        </Suspense>
      }
      activeTab={activeTab}
      attention={attention}
      gatewayId={gatewayId}
      isProvisioningSession={isProvisioningSession}
      onAttentionDismiss={(dismissedAttention: GatewayDetailAttention) => {
        if (attention !== dismissedAttention) {
          return;
        }
        setSearchParams(
          (previous) => {
            const next = new URLSearchParams(previous);
            next.delete("attention");
            return next;
          },
          { replace: true },
        );
      }}
      onLeaveGuardChange={(guard) => {
        leaveGuardRef.current = guard;
      }}
      serviceAccountCollectionState={collectionState}
      onServiceAccountCollectionStateChange={(state, reason) => {
        setSearchParams(
          (previous) => {
            const next = new URLSearchParams(previous);
            const defaults = defaultOpenShellGatewayServiceAccountListRequest;
            setOrDelete(
              next,
              "sa-page",
              String(state.page),
              String(defaults.page),
            );
            setOrDelete(
              next,
              "sa-size",
              String(state.size),
              String(defaults.size),
            );
            setOrDelete(next, "sa-search", state.search, defaults.search);
            setOrDelete(next, "sa-sort", state.sort, defaults.sort);
            setOrDelete(next, "sa-order", state.order, defaults.order);
            setOrDelete(next, "sa-status", state.status ?? "", "");
            return next;
          },
          { replace: reason === "filter" },
        );
      }}
      onTabChange={(tab) => {
        setSearchParams((previous) => {
          const next = new URLSearchParams(previous);
          if (tab === "details") {
            next.delete("tab");
          } else {
            next.set("tab", tab);
          }
          next.delete("attention");
          return next;
        });
      }}
    />
  );
}
