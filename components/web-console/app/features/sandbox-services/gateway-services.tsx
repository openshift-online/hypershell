import {
  gatewayListQueryRoot,
  gatewayQueryKey,
  type ResourceTableState,
  useDebouncedValue,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  Button,
  Spinner,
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
  serviceOperations,
  type ServiceListRequest,
} from "../../composition/sandbox-service-composition";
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
          activeRestart.has(data.restart?.state ?? "") ||
          data.items.some((r) => !r.applied));
      return pending ? pendingPollMilliseconds : false;
    },
    retry: false,
  });
  const intl = useIntl();
  const [confirm, setConfirm] = useState(false);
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
  if (query.isPending) return <Spinner size="lg" />;
  const statusCode =
    query.isError && "statusCode" in query.error
      ? query.error.statusCode
      : undefined;
  const data = query.isError ? undefined : query.data;
  const state = data?.state;
  const reason = reasonText(intl, data?.reason);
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
    state === "enabled" || state === "enabling" || state === "unavailable";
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
          <FormattedMessage
            id="services.disableBody"
            description="Consequences of turning off exposure"
            defaultMessage="The gateway may restart, and every public and sign-in-protected service on it stops being reachable once the controller applies the change. OpenShell service declarations remain. Re-enabling exposure requires sign-in by default."
          />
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
  if (offerEnable) {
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
            defaultMessage="Enabling service exposure restarts this gateway. Services exposed from new sandboxes require sign-in by default."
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
  const showInventory = state === "enabled" || (query.isError && !status);
  return (
    <SandboxServices
      headingAction={disable}
      status={status}
      showInventory={showInventory}
      warning={
        data && state === "enabled" ? (
          <SupervisorWarning
            targets={data.missing_listeners ?? []}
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
      error={
        statusCode === 403
          ? "forbidden"
          : query.isError
            ? "unavailable"
            : undefined
      }
      refresh={() => {
        void query.refetch();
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
