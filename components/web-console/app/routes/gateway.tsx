import {
  defaultGatewayAccessListRequest,
  defaultOpenShellGatewayServiceAccountListRequest,
  GatewayPage,
  gatewayAccessPageSizes,
  gatewayCollectionSearchMaxLength,
  gatewayDetailTabs,
  openShellGatewayServiceAccountPageSizes,
  type GatewayAccessListRequest,
  type GatewayAccessRole,
  type GatewayAccessSortField,
  type GatewayAccessSubjectType,
  type GatewayDetailAttention,
  type OpenShellGatewayServiceAccountListRequest,
  type OpenShellGatewayServiceAccountSortField as ServiceAccountSortField,
  type OpenShellGatewayServiceAccountStatus as ServiceAccountStatus,
  type ServiceAccountLeaveGuard,
} from "@openshift-online/hypershell-gateway-management-ui";
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef } from "react";
import {
  useBlocker,
  useLocation,
  useParams,
  useSearchParams,
} from "react-router";
import { useIntl } from "react-intl";
import { PermissionGate } from "../features/shell/permission-gate";
import { createPageMeta } from "../lib/page-meta";
import {
  enumParameter,
  optionalEnumParameter,
  optionalTextParameter,
  pageParameter,
  pageSizeParameter,
  prefixUrlStateSchema,
  readUrlState,
  textParameter,
  urlStateNavigateOptions,
  writeUrlState,
} from "../lib/url-state";

const GatewayServices = lazy(
  () => import("../features/sandbox-services/gateway-services"),
);

export const meta = createPageMeta(
  "app.page.gatewayDetails.title",
  "app.page.gateway.description",
);

/** A workspace name: a DNS-1123 label of at most 63 characters. */
const workspaceNameMaxLength = 63;
const workspaceNamePattern = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/u;

const gatewayDetailAttentions: readonly GatewayDetailAttention[] = [
  "gateway-health",
  "sandbox-expiring",
  "sandbox-idle",
  "service-account-expiring",
];
const accessRoles: readonly GatewayAccessRole[] = ["owner", "admin", "user"];
const accessSubjectTypes: readonly GatewayAccessSubjectType[] = [
  "user",
  "service_account",
];
const accessSortFields: readonly GatewayAccessSortField[] = [
  "granted_at",
  "name",
  "username",
  "role",
];
const serviceAccountStatuses: readonly ServiceAccountStatus[] = [
  "provisioning",
  "ready",
  "degraded",
  "revoking",
  "revoked",
  "expired",
  "deleting",
  "error",
];
const serviceAccountSortFields: readonly ServiceAccountSortField[] = [
  "created_at",
  "name",
  "role",
  "status",
  "expires_at",
];

/*
 * The gateway detail URL parameters (WEB-GLIS-34), read and written through
 * the shared URL-state module (WEB-DATA-05). `tab` and `attention` have no
 * prefix; the User access and Gateway service accounts collections use the
 * `access-` and `sa-` prefixes, so their parameters never collide.
 */
const gatewayDetailUrlStateSchema = {
  tab: enumParameter("tab", gatewayDetailTabs, "details"),
  attention: optionalEnumParameter("attention", gatewayDetailAttentions),
};

const accessUrlStateSchema = prefixUrlStateSchema("access", {
  search: textParameter("search", gatewayCollectionSearchMaxLength),
  role: optionalEnumParameter("role", accessRoles),
  type: optionalEnumParameter("type", accessSubjectTypes),
  workspace: optionalTextParameter(
    "workspace",
    workspaceNameMaxLength,
    workspaceNamePattern,
  ),
  sort: enumParameter(
    "sort",
    accessSortFields,
    defaultGatewayAccessListRequest.sort,
  ),
  order: enumParameter(
    "order",
    ["asc", "desc"],
    defaultGatewayAccessListRequest.order,
  ),
  page: pageParameter("page"),
  size: pageSizeParameter(
    "size",
    gatewayAccessPageSizes,
    defaultGatewayAccessListRequest.size,
  ),
});

const serviceAccountUrlStateSchema = prefixUrlStateSchema("sa", {
  search: textParameter("search", gatewayCollectionSearchMaxLength),
  status: optionalEnumParameter("status", serviceAccountStatuses),
  sort: enumParameter(
    "sort",
    serviceAccountSortFields,
    defaultOpenShellGatewayServiceAccountListRequest.sort,
  ),
  order: enumParameter(
    "order",
    ["asc", "desc"],
    defaultOpenShellGatewayServiceAccountListRequest.order,
  ),
  page: pageParameter("page"),
  size: pageSizeParameter(
    "size",
    openShellGatewayServiceAccountPageSizes,
    defaultOpenShellGatewayServiceAccountListRequest.size,
  ),
});

function writeAccessCollectionState(
  previous: URLSearchParams,
  state: GatewayAccessListRequest,
): URLSearchParams {
  return writeUrlState(accessUrlStateSchema, previous, {
    ...state,
    role: state.role,
    type: state.type,
    workspace: state.workspace,
  });
}

function writeServiceAccountCollectionState(
  previous: URLSearchParams,
  state: OpenShellGatewayServiceAccountListRequest,
): URLSearchParams {
  return writeUrlState(serviceAccountUrlStateSchema, previous, {
    ...state,
    status: state.status,
  });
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
  const { attention, tab: activeTab } = readUrlState(
    gatewayDetailUrlStateSchema,
    searchParams,
  );
  const isProvisioningSession = Boolean(
    (location.state as { gatewayProvisioned?: boolean } | null)
      ?.gatewayProvisioned,
  );
  const accessCollectionState = useMemo(
    () => readUrlState(accessUrlStateSchema, searchParams),
    [searchParams],
  );
  const serviceAccountCollectionState = useMemo(
    () => readUrlState(serviceAccountUrlStateSchema, searchParams),
    [searchParams],
  );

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
      accessCollectionState={accessCollectionState}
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
        // Dismissing attention replaces the history entry (WEB-GLIS-34).
        setSearchParams(
          (previous) =>
            writeUrlState(gatewayDetailUrlStateSchema, previous, {
              ...readUrlState(gatewayDetailUrlStateSchema, previous),
              attention: undefined,
            }),
          { replace: true },
        );
      }}
      onAccessCollectionStateChange={(state, reason) => {
        setSearchParams(
          (previous) => writeAccessCollectionState(previous, state),
          urlStateNavigateOptions(reason),
        );
      }}
      onLeaveGuardChange={(guard) => {
        leaveGuardRef.current = guard;
      }}
      serviceAccountCollectionState={serviceAccountCollectionState}
      onServiceAccountCollectionStateChange={(state, reason) => {
        setSearchParams(
          (previous) => writeServiceAccountCollectionState(previous, state),
          urlStateNavigateOptions(reason),
        );
      }}
      onTabChange={(tab) => {
        // A tab change removes attention and adds a history entry.
        setSearchParams(
          (previous) =>
            writeUrlState(gatewayDetailUrlStateSchema, previous, {
              attention: undefined,
              tab,
            }),
          urlStateNavigateOptions("tab"),
        );
      }}
    />
  );
}
