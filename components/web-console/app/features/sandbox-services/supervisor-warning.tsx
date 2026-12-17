import {
  Alert,
  Button,
  Flex,
  Label,
  Modal,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Stack,
} from "@patternfly/react-core";
import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { FormattedMessage, useIntl } from "react-intl";
import type {
  RestartStatus,
  RestartTarget,
} from "../../application/sandbox-services/sandbox-service-types";

interface Props {
  // At most the first 100 sandboxes by name (OSG-SVCX-17).
  targets: RestartTarget[];
  // The number of affected sandboxes, when targets lists only the first 100.
  total?: number;
  status: RestartStatus | undefined;
  restart: (target: RestartTarget) => Promise<unknown>;
  refresh: () => Promise<void>;
}

// A supervisor that serves an earlier or unverifiable listener certificate
// needs a same-image restart to load the renewed one (OSG-SVCX-26).
function needsCertificate(target: RestartTarget) {
  return target.reason?.startsWith("listener_certificate_") === true;
}

export function SupervisorWarning({
  targets,
  total,
  status,
  restart,
  refresh,
}: Props) {
  const intl = useIntl();
  const [selected, select] = useState<RestartTarget>();
  const action = useMutation({
    mutationFn: restart,
    retry: false,
    onSuccess: () => {
      select(undefined);
    },
    onSettled: refresh,
  });
  const pending =
    status && status.state !== "failed" && status.state !== "ready";
  const restartable = targets.filter((t) => t.restart_allowed === true);
  const eligible = restartable.filter((t) => !needsCertificate(t));
  const renewals = restartable.filter(needsCertificate);
  const blocked = targets.filter((t) => t.restart_allowed !== true);
  const offline = renewals.some(
    (t) => t.reason === "listener_certificate_unverified",
  );
  const valid = restartable.some(
    (t) => t.sandbox === selected?.sandbox && t.version === selected.version,
  );
  const busy = Boolean(pending) || action.isPending;
  if (!targets.length && !status && !selected) return null;
  const truncated = total !== undefined && total > targets.length;
  const reviewRow = (t: RestartTarget) => (
    <Flex
      key={t.version}
      alignItems={{ default: "alignItemsCenter" }}
      spaceItems={{ default: "spaceItemsMd" }}
    >
      <strong style={{ overflowWrap: "anywhere" }}>{t.sandbox}</strong>
      {t.reason === "listener_certificate_unverified" && (
        <Label isCompact color="orange">
          <FormattedMessage
            id="supervisors.offline"
            description="Services of this sandbox are withheld until it restarts"
            defaultMessage="Services offline"
          />
        </Label>
      )}
      <Button
        variant="secondary"
        size="sm"
        isDisabled={busy}
        aria-label={intl.formatMessage(
          {
            id: "supervisors.reviewLabel",
            description: "Review downtime for one sandbox",
            defaultMessage: "Review restart for {sandbox}",
          },
          { sandbox: t.sandbox },
        )}
        onClick={() => {
          action.reset();
          select(t);
          // Re-read compatibility so a change during review
          // withholds the restart (WEB-GLIS-33.07).
          void refresh();
        }}
      >
        <FormattedMessage
          id="supervisors.review"
          description="Open restart confirmation"
          defaultMessage="Review restart"
        />
      </Button>
    </Flex>
  );
  return (
    <Stack hasGutter>
      {truncated && (
        <p>
          <FormattedMessage
            id="supervisors.truncated"
            description="Only the first sandboxes that need a restart are listed"
            defaultMessage="Showing the first {shown} of {total} sandboxes that need a supervisor restart. Restart these to see the rest."
            values={{ shown: targets.length, total }}
          />
        </p>
      )}
      {status && (
        <Alert
          isInline
          variant={
            pending ? "info" : status.state === "ready" ? "success" : "danger"
          }
          title={
            status.state === "starting" ? (
              <FormattedMessage
                id="supervisors.starting"
                description="Starting one sandbox"
                defaultMessage="Starting {sandbox} with a new supervisor…"
                values={{ sandbox: status.sandbox }}
              />
            ) : status.state === "verifying" ? (
              <FormattedMessage
                id="supervisors.verifying"
                description="Checking the replacement supervisor"
                defaultMessage="Checking the service listener for {sandbox}…"
                values={{ sandbox: status.sandbox }}
              />
            ) : pending ? (
              <FormattedMessage
                id="supervisors.running"
                description="Sandbox restart in progress"
                defaultMessage="Restarting {sandbox} and waiting for its supervisor…"
                values={{ sandbox: status.sandbox }}
              />
            ) : status.state === "ready" ? (
              <FormattedMessage
                id="supervisors.ready"
                description="Supervisor with application listener ready"
                defaultMessage="{sandbox} restarted. Its supervisor is ready for service exposure."
                values={{ sandbox: status.sandbox }}
              />
            ) : (
              <FormattedMessage
                id="supervisors.failed"
                description="Restart recovery"
                defaultMessage="Could not verify the restart of {sandbox}. Check its status in OpenShell. If it stopped, start it before trying again."
                values={{ sandbox: status.sandbox }}
              />
            )
          }
        />
      )}
      {blocked.length > 0 && (
        <Alert
          isInline
          variant="warning"
          title={
            <FormattedMessage
              id="supervisors.incompatible"
              description="Service exposure requires a compatible supervisor"
              defaultMessage="Service exposure requires a new gateway"
            />
          }
        >
          <Stack hasGutter>
            <p>
              <FormattedMessage
                id="supervisors.imageMismatch"
                description="Image compatibility and recovery for affected sandboxes"
                defaultMessage="HyperShell couldn’t verify that these supervisors use the image configured for this gateway. Restarting could change their version. Create a new gateway with service exposure enabled and run the affected workloads there."
              />
            </p>
            <ul>
              {blocked.map((t) => (
                <li key={t.version} style={{ overflowWrap: "anywhere" }}>
                  {t.sandbox}
                </li>
              ))}
            </ul>
          </Stack>
        </Alert>
      )}
      {eligible.length > 0 && (
        <Alert
          isInline
          variant="warning"
          title={
            <FormattedMessage
              id="supervisors.warning"
              description="Preexisting sandbox supervisors"
              defaultMessage="{count, plural, one {One sandbox needs a restart to expose services} other {# sandboxes need a restart to expose services}}"
              values={{ count: eligible.length }}
            />
          }
        >
          <Stack hasGutter>
            <p>
              <FormattedMessage
                id="supervisors.why"
                description="Reason legacy supervisors cannot expose services"
                defaultMessage="These supervisors started without the service listener. Restart each affected sandbox when you can interrupt its work."
              />
            </p>
            {eligible.map(reviewRow)}
          </Stack>
        </Alert>
      )}
      {renewals.length > 0 && (
        <Alert
          isInline
          variant="warning"
          title={
            <FormattedMessage
              id="supervisors.certificateWarning"
              description="Sandboxes whose supervisor serves an earlier service certificate"
              defaultMessage="{count, plural, one {One sandbox needs a restart to keep its services available} other {# sandboxes need a restart to keep their services available}}"
              values={{ count: renewals.length }}
            />
          }
        >
          <Stack hasGutter>
            <p>
              <FormattedMessage
                id="supervisors.certificateWhy"
                description="Why an earlier or unverified service certificate needs a sandbox restart"
                defaultMessage="These supervisors still use an earlier or unverified service certificate. Restart each sandbox with the same image to load the current certificate before the earlier one expires. HyperShell does not restart sandboxes automatically."
              />
            </p>
            {offline && (
              <p>
                <FormattedMessage
                  id="supervisors.certificateOffline"
                  description="Services are withheld while a supervisor certificate cannot be verified"
                  defaultMessage="Some of these supervisors use a certificate that could not be verified. Services in those sandboxes stay offline until the sandbox restarts."
                />
              </p>
            )}
            {renewals.map(reviewRow)}
          </Stack>
        </Alert>
      )}
      {selected && (
        <Modal
          isOpen
          variant="small"
          aria-labelledby="restart-supervisor-title"
          onClose={() => {
            if (!action.isPending) select(undefined);
          }}
        >
          <ModalHeader
            labelId="restart-supervisor-title"
            titleIconVariant="warning"
            title={intl.formatMessage(
              {
                id: "supervisors.title",
                description: "Confirm one sandbox restart",
                defaultMessage: "Restart sandbox {sandbox}?",
              },
              { sandbox: selected.sandbox },
            )}
          />
          <ModalBody>
            <Stack hasGutter>
              {(!valid || action.isError) && (
                <Alert
                  isInline
                  variant="danger"
                  title={
                    <FormattedMessage
                      id="supervisors.stale"
                      description="Restart unavailable"
                      defaultMessage="The restart could not be confirmed. Close this dialog and check the latest sandbox status."
                    />
                  }
                />
              )}
              <p>
                <FormattedMessage
                  id="supervisors.impact"
                  description="Effect of stop and start"
                  defaultMessage="OpenShell will stop this sandbox and start it with a new supervisor. Running processes end, terminal sessions disconnect, and services in this sandbox go offline. Other sandboxes keep running."
                />
              </p>
              <p>
                <strong>
                  <FormattedMessage
                    id="supervisors.downtime"
                    description="Downtime heading"
                    defaultMessage="Downtime"
                  />
                </strong>
              </p>
              <p>
                <FormattedMessage
                  id="supervisors.estimate"
                  description="Restart timing depends on scheduling and application readiness"
                  defaultMessage="Allow several minutes for scheduling and image downloads. You may need to start your application again. If the restart fails, check the sandbox in OpenShell and start it if it is stopped."
                />
              </p>
              <p>
                <FormattedMessage
                  id="supervisors.save"
                  description="What persists across a sandbox restart"
                  defaultMessage="Save your work first. Persistent workspace files are retained. Unsaved work, memory, and temporary files can be lost."
                />
              </p>
            </Stack>
          </ModalBody>
          <ModalFooter>
            <Button
              variant="danger"
              isLoading={action.isPending}
              isDisabled={!valid || busy || action.isError}
              onClick={() => {
                action.mutate(selected);
              }}
            >
              <FormattedMessage
                id="supervisors.restart"
                description="Confirm disruptive restart"
                defaultMessage="Restart sandbox"
              />
            </Button>
            <Button
              variant="link"
              isDisabled={action.isPending}
              onClick={() => {
                select(undefined);
              }}
            >
              <FormattedMessage
                id="supervisors.cancel"
                description="Cancel sandbox restart"
                defaultMessage="Cancel"
              />
            </Button>
          </ModalFooter>
        </Modal>
      )}
    </Stack>
  );
}
