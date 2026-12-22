import {
  gatewayListQueryRoot,
  gatewayQueryKey,
  type GatewayRecord,
  type ResourceTableState,
  useDebouncedValue,
  useRetry,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  Button,
  Stack,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
} from "@patternfly/react-core";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { FormattedMessage, useIntl, type IntlShape } from "react-intl";
import {
  defaultServiceListRequest,
  type ServiceListRequest,
} from "../../application/sandbox-services/sandbox-service-types";
import { serviceOperations } from "../../composition/sandbox-service-composition";
import {
  CutoverProgress,
  isCutoverActive,
  LegacyRoutingPanel,
} from "./legacy-routing";
import { SupervisorWarning } from "./supervisor-warning";
import { SandboxServices } from "./sandbox-services";

const searchDebounceMilliseconds = 250;
const pendingPollMilliseconds = 15000;
const activeRestart = new Set([
  "queued",
  "restarting",
  "starting",
  "verifying",
]);
const sortField: Record<string, ServiceListRequest["orderBy"]> = {
  name: "name",
  access: "access",
  endpoint: "host",
};

// Reason codes come from a fixed API vocabulary (OSG-SVCX-02); an unknown
// code is shown as is because the API validates its format.
function reasonText(intl: IntlShape, reason?: string) {
  switch (reason) {
    case undefined:
    case "":
      return undefined;
    case "application_ingress_not_configured":
      return intl.formatMessage({
        id: "services.reason.ingress",
        description: "Exposure reason, application ingress missing",
        defaultMessage:
          "Application ingress is not configured on this cluster.",
      });
    case "application_gateway_not_configured":
      return intl.formatMessage({
        id: "services.reason.gateway",
        description: "Exposure reason, application gateway missing",
        defaultMessage:
          "The application gateway is not configured on this cluster.",
      });
    case "tls_enforcement_not_approved":
      return intl.formatMessage({
        id: "services.reason.tls",
        description: "Exposure reason, TLS enforcement not approved",
        defaultMessage:
          "The ingress TLS enforcement that service exposure needs is not approved on this cluster.",
      });
    case "application_routes_pending":
      return intl.formatMessage({
        id: "services.reason.routes",
        description: "Exposure reason, routes not ready",
        defaultMessage: "Application routes are not ready yet.",
      });
    case "evaluation_pending":
      return intl.formatMessage({
        id: "services.reason.evaluation",
        description: "Exposure reason, controller has not evaluated",
        defaultMessage:
          "The cluster controller has not evaluated this gateway.",
      });
    case "controller_disconnected":
      return intl.formatMessage({
        id: "services.reason.disconnected",
        description: "Exposure reason, cluster controller disconnected",
        defaultMessage:
          "The cluster controller is not reporting for this gateway.",
      });
    case "workspace_mode_not_managed":
      return intl.formatMessage({
        id: "services.reason.mode",
        description: "Exposure reason, gateway is not managed",
        defaultMessage: "Service exposure needs a managed gateway.",
      });
    default:
      return intl.formatMessage(
        {
          id: "services.reason.other",
          description: "Exposure reason, unrecognized code",
          defaultMessage: "Reason: {code}",
        },
        { code: reason },
      );
  }
}

export default function GatewayServices({ gatewayId }: { gatewayId: string }) {
  const api = serviceOperations(gatewayId);
  const [table, setTable] = useState<ResourceTableState>({
    query: "",
    page: 1,
    pageSize: defaultServiceListRequest.size,
    sortColumnId: "name",
    sortDirection: "asc",
  });
  const search = useDebouncedValue(
    table.query.trim(),
    searchDebounceMilliseconds,
  );
  const request: ServiceListRequest = {
    page: table.page,
    size: table.pageSize,
    search,
    orderBy: sortField[table.sortColumnId] ?? "name",
    direction: table.sortDirection,
  };
  const query = useQuery({
    queryKey: ["gateway-services", gatewayId, request],
    queryFn: ({ signal }) => api.list(request, signal),
    placeholderData: keepPreviousData,
    staleTime: 5000,
    // WEB-GLIS-24: poll only while a change or restart is pending.
    refetchInterval: (q) => {
      const data = q.state.data;
      const pending =
        data !== undefined &&
        (data.pending === true ||
          data.state === "enabling" ||
          data.state === "disabling" ||
          isCutoverActive(data.cutover?.phase) ||
          activeRestart.has(data.restart?.state ?? "") ||
          data.items.some((r) => !r.applied));
      return pending ? pendingPollMilliseconds : false;
    },
    retry: false,
  });
  const intl = useIntl();
  const [confirm, setConfirm] = useState(false);
  // Whether this session saw a cutover in progress, so only a cutover the
  // user followed is announced as completed (OSG-SVXT-05).
  const [cutoverSeen, setCutoverSeen] = useState(false);
  const queryClient = useQueryClient();
  const exposure = useMutation({
    mutationFn: api.setEnabled,
    onSuccess: async () => {
      setConfirm(false);
      // The gateway detail and list show the exposure state and count.
      await Promise.all([
        query.refetch(),
        queryClient.invalidateQueries({
          queryKey: gatewayQueryKey(gatewayId),
        }),
        queryClient.invalidateQueries({ queryKey: gatewayListQueryRoot }),
      ]);
    },
  });
  const statusCode =
    query.isError && "statusCode" in query.error
      ? query.error.statusCode
      : undefined;
  const loadError =
    statusCode === 403
      ? "forbidden"
      : query.isError
        ? "unavailable"
        : undefined;
  // A Retry refetch resets the query to pending; the alert stays on screen,
  // with Retry in progress, until the request settles (error-recovery).
  const [retriedError, setRetriedError] = useState<typeof loadError>();
  const servicesRetry = useRetry(() => query.refetch());
  const shownError =
    loadError ?? (servicesRetry.isRetrying ? retriedError : undefined);
  const data = query.isError ? undefined : query.data;
  const state = data?.state;
  const reason = reasonText(intl, data?.reason);
  const review = data?.cutover;
  const cutoverActive = isCutoverActive(review?.phase);
  if (cutoverActive && !cutoverSeen) setCutoverSeen(true);
  // The routing record stays legacy until the cutover starts switching.
  const legacyRecord =
    review !== undefined &&
    review.phase !== "switching" &&
    review.phase !== "completed";
  const refreshAll = async () => {
    await Promise.all([
      query.refetch(),
      queryClient.invalidateQueries({ queryKey: gatewayQueryKey(gatewayId) }),
      queryClient.invalidateQueries({ queryKey: gatewayListQueryRoot }),
    ]);
  };
  const retry = (
    <Button
      variant="link"
      isInline
      onClick={() => {
        void query.refetch();
      }}
    >
      <FormattedMessage
        id="services.retry"
        description="Retry reading the service exposure state"
        defaultMessage="Retry"
      />
    </Button>
  );
  const canDisable =
    state === "enabled" ||
    state === "enabling" ||
    state === "unavailable" ||
    state === "legacy_routing";
  const disable = canDisable && (
    <div>
      <Button
        variant="secondary"
        isDanger
        isDisabled={exposure.isPending}
        onClick={() => {
          exposure.reset();
          setConfirm(true);
        }}
      >
        <FormattedMessage
          id="services.disable"
          description="Gateway exposure action"
          defaultMessage="Disable service exposure"
        />
      </Button>
      <Modal
        variant="small"
        aria-labelledby="disable-exposure-title"
        isOpen={confirm}
        onClose={() => {
          if (!exposure.isPending) setConfirm(false);
        }}
      >
        <ModalHeader
          labelId="disable-exposure-title"
          titleIconVariant="warning"
          title={intl.formatMessage({
            id: "services.disableTitle",
            description: "Gateway shutdown confirmation",
            defaultMessage: "Disable service exposure for this gateway?",
          })}
        />
        <ModalBody>
          <Stack hasGutter>
            {exposure.isError && (
              <Alert
                isInline
                variant="danger"
                title={
                  <FormattedMessage
                    id="services.disableError"
                    description="Exposure shutdown failure"
                    defaultMessage="Could not disable exposure. Try again."
                  />
                }
              />
            )}
            <p>
              <FormattedMessage
                id="services.disableBody"
                description="Consequences of turning off exposure"
                defaultMessage="The gateway may restart, and every service on it stops being reachable once the controller applies the change, whether it uses HyperShell SSO or application-managed authentication. OpenShell service declarations remain. If you enable exposure again, services use HyperShell SSO by default."
              />
            </p>
            {legacyRecord && (
              <p>
                <FormattedMessage
                  id="services.disableLegacy"
                  description="Disabling exposure on a gateway with legacy routing"
                  defaultMessage="The current gateway addresses of this gateway stop working permanently, including in-cluster addresses. If you enable service exposure again later, services use addresses under the application domain with HyperShell SSO."
                />
              </p>
            )}
          </Stack>
        </ModalBody>
        <ModalFooter>
          <Button
            variant="danger"
            isLoading={exposure.isPending}
            isDisabled={exposure.isPending}
            onClick={() => {
              exposure.mutate(false);
            }}
          >
            <FormattedMessage
              id="services.disableConfirm"
              description="Confirm disabling gateway exposure"
              defaultMessage="Disable exposure"
            />
          </Button>
          <Button
            variant="link"
            isDisabled={exposure.isPending}
            onClick={() => {
              setConfirm(false);
            }}
          >
            <FormattedMessage
              id="services.disableCancel"
              description="Cancel disabling gateway exposure"
              defaultMessage="Cancel"
            />
          </Button>
        </ModalFooter>
      </Modal>
    </div>
  );
  const offerEnable =
    data &&
    (state === "disabled" ||
      state === "enabling" ||
      (state === "not_evaluated" && data.exposure_enabled !== true));
  let status: ReactNode = null;
  if (data && review && (state === "legacy_routing" || cutoverActive)) {
    const cached = queryClient.getQueryData<GatewayRecord>(
      gatewayQueryKey(gatewayId),
    );
    status = (
      <LegacyRoutingPanel
        gatewayName={data.items[0]?.gateway ?? cached?.name ?? gatewayId}
        review={review}
        reason={data.reason}
        rows={data.items}
        describeReason={(code) => reasonText(intl, code)}
        cutover={api.cutover}
        refresh={refreshAll}
      />
    );
  } else if (offerEnable) {
    const busy = state === "enabling" || exposure.isPending;
    status = (
      <Stack hasGutter>
        {exposure.isError && exposure.variables && (
          <Alert
            isInline
            variant="danger"
            title={
              <FormattedMessage
                id="services.failed"
                description="Enable exposure failure"
                defaultMessage="Could not enable service exposure. Check gateway health and try again."
              />
            }
          />
        )}
        {state === "enabling" && reason && (
          <Alert isInline variant="info" title={reason} />
        )}
        <p>
          <FormattedMessage
            id="services.description"
            description="Gateway restart warning"
            defaultMessage="Enabling service exposure restarts this gateway. New services exposed with OpenShell use HyperShell SSO by default."
          />
        </p>
        <div>
          <Button
            isDisabled={busy}
            isLoading={busy}
            onClick={() => {
              exposure.mutate(true);
            }}
          >
            {busy ? (
              <FormattedMessage
                id="services.enabling"
                description="Pending gateway exposure"
                defaultMessage="Enabling service exposure…"
              />
            ) : (
              <FormattedMessage
                id="services.enable"
                description="Gateway exposure action"
                defaultMessage="Enable service exposure"
              />
            )}
          </Button>
        </div>
      </Stack>
    );
  } else if (state === "disabling") {
    status = (
      <Alert
        isInline
        variant="info"
        title={
          <FormattedMessage
            id="services.disabling"
            description="Pending gateway exposure shutdown"
            defaultMessage="Disabling service exposure. Services stop being reachable once the gateway applies the change."
          />
        }
      />
    );
  } else if (state === "unavailable" || state === "not_evaluated") {
    status = (
      <Alert
        isInline
        variant="warning"
        title={
          <FormattedMessage
            id="services.unavailable"
            description="Service exposure not configured"
            defaultMessage="Service exposure is unavailable."
          />
        }
      >
        {reason && <p>{reason}</p>}
        {retry}
      </Alert>
    );
  } else if (state === "unsupported") {
    status = (
      <Alert
        isInline
        variant="warning"
        title={
          <FormattedMessage
            id="services.unsupported"
            description="Gateway cannot expose services"
            defaultMessage="This gateway cannot expose services. Create a new compatible gateway with service exposure enabled."
          />
        }
      >
        {reason && <p>{reason}</p>}
      </Alert>
    );
  } else if (state === "ineligible" || statusCode === 409) {
    status = (
      <Alert
        isInline
        variant="info"
        title={
          <FormattedMessage
            id="services.ineligible"
            description="Gateway workspace mode does not support services"
            defaultMessage="Service exposure needs a managed gateway."
          />
        }
      />
    );
  }
  if (review) {
    // Keep the progress live region mounted while the API reports a cutover,
    // so a phase change is announced (OSG-SVXT-05).
    status = (
      <Stack hasGutter>
        <CutoverProgress phase={review.phase} completedSeen={cutoverSeen} />
        {status}
      </Stack>
    );
  }
  // While the first read is pending, the inventory card shows its loading
  // spinner below the heading block (WEB-GLIS-07).
  const showInventory =
    query.isPending ||
    state === "enabled" ||
    state === "legacy_routing" ||
    (query.isError && !status);
  return (
    <SandboxServices
      headingAction={disable}
      status={status}
      showInventory={showInventory}
      legacy={state === "legacy_routing"}
      warning={
        data && state === "enabled" ? (
          <SupervisorWarning
            targets={data.missing_listeners ?? []}
            total={data.missing_listeners_total}
            status={data.restart}
            restart={api.restart}
            refresh={async () => {
              await query.refetch();
            }}
          />
        ) : undefined
      }
      rows={data?.items}
      total={data?.total}
      state={table}
      onStateChange={setTable}
      error={shownError}
      refresh={() => {
        void query.refetch();
      }}
      isRefreshing={query.isFetching}
      isRetrying={servicesRetry.isRetrying}
      retry={() => {
        setRetriedError(loadError);
        servicesRetry.retry();
      }}
      change={async (row) => {
        try {
          return await api.change(row);
        } finally {
          await query.refetch();
        }
      }}
      copy={(url) => navigator.clipboard.writeText(url)}
    />
  );
}
