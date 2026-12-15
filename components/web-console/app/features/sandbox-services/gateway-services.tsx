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
import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { FormattedMessage, useIntl } from "react-intl";
import { serviceOperations } from "../../composition/sandbox-service-composition";
import { SupervisorWarning } from "./supervisor-warning";
import { SandboxServices } from "./sandbox-services";

export default function GatewayServices({ gatewayId }: { gatewayId: string }) {
  const api = serviceOperations(gatewayId);
  const query = useQuery({
    queryKey: ["gateway-services", gatewayId],
    queryFn: ({ signal }) => api.list(signal),
    refetchInterval: (q) =>
      q.state.data?.state === "enabling" ||
      q.state.data?.restart?.state === "queued" ||
      q.state.data?.restart?.state === "restarting" ||
      q.state.data?.restart?.state === "starting" ||
      q.state.data?.restart?.state === "verifying"
        ? 2000
        : 6000,
    retry: false,
  });
  const intl = useIntl();
  const [confirm, setConfirm] = useState(false);
  const exposure = useMutation({
    mutationFn: api.setEnabled,
    onSuccess: async () => {
      setConfirm(false);
      await query.refetch();
    },
  });
  if (query.isPending) return <Spinner size="lg" />;
  const forbidden =
    query.isError &&
    "statusCode" in query.error &&
    query.error.statusCode === 403;
  const state = query.data?.state;
  const disable = !query.isError &&
    (state === "enabled" ||
      state === "enabling" ||
      query.data.exposure_enabled) && (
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
              defaultMessage="This restarts the gateway and blocks new connections to all public and protected services once the controller applies the change. OpenShell service declarations remain. Re-enabling exposure requires sign-in by default."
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
  if (!query.isError && (state === "disabled" || state === "enabling")) {
    const busy = state === "enabling" || exposure.isPending;
    return (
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
        {disable}
      </Stack>
    );
  }
  if (!query.isError && state === "unavailable")
    return (
      <Stack hasGutter>
        <Alert
          isInline
          variant="warning"
          title={
            <FormattedMessage
              id="services.unavailable"
              description="Service exposure not configured"
              defaultMessage="Service exposure is unavailable. Check the cluster controller and application ingress configuration."
            />
          }
        />
        {disable}
      </Stack>
    );
  return (
    <Stack hasGutter>
      {!query.isError && (
        <SupervisorWarning
          targets={query.data.missing_listeners ?? []}
          status={query.data.restart}
          restart={api.restart}
          refresh={async () => {
            await query.refetch();
          }}
        />
      )}
      <SandboxServices
        headingAction={disable}
        rows={query.isError ? undefined : query.data.items}
        error={
          forbidden ? "forbidden" : query.isError ? "unavailable" : undefined
        }
        refresh={() => {
          void query.refetch();
        }}
        change={async (row) => {
          try {
            await api.change(row);
          } finally {
            await query.refetch();
          }
        }}
        copy={(url) => navigator.clipboard.writeText(url)}
      />
    </Stack>
  );
}
