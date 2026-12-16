import { GatewayStatus } from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  Button,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Stack,
} from "@patternfly/react-core";
import { useMutation } from "@tanstack/react-query";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { FormattedMessage, useIntl, type IntlShape } from "react-intl";
import type {
  CutoverPhase,
  CutoverReview,
} from "../../application/sandbox-services/sandbox-service-types";
import type { Service } from "./sandbox-services";

const reasonPattern = /^[a-z][a-z0-9_]{0,63}$/;
// Application ingress reasons the Services tab already describes in words;
// other controller codes for application ingress get a generic sentence.
const describedIngressReasons = new Set([
  "application_ingress_not_configured",
  "application_gateway_not_configured",
  "application_routes_pending",
]);

export function isCutoverActive(phase?: CutoverPhase) {
  return phase === "requested" || phase === "switching";
}

// The 409 reason code of a rejected cutover request (OSG-SVXT-02), or
// undefined for any other failure.
function rejectionCode(error: unknown) {
  if (typeof error !== "object" || error === null) return undefined;
  const { statusCode, body } = error as {
    statusCode?: unknown;
    body?: { code?: unknown };
  };
  if (statusCode !== 409) return undefined;
  return typeof body?.code === "string" && reasonPattern.test(body.code)
    ? body.code
    : "cutover_rejected";
}

/**
 * Reason and recovery step for a cutover that is not available, blocked or
 * rejected (OSG-SVXT-02, OSG-SVXT-05). Exposure reasons the tab already
 * describes come from `describe`; no recovery step renders the old routing
 * on again or upgrades the gateway.
 */
export function cutoverReasonText(
  intl: IntlShape,
  code: string | undefined,
  describe: (code?: string) => string | undefined,
) {
  const ingressRecovery = intl.formatMessage({
    id: "services.cutover.recovery.ingress",
    description: "Cutover recovery, application ingress on the cluster",
    defaultMessage:
      "Ask a platform administrator to finish setting up application ingress on this cluster, then review the cutover again.",
  });
  const newGateway = intl.formatMessage({
    id: "services.cutover.recovery.newGateway",
    description: "Cutover recovery when the gateway cannot be cut over safely",
    defaultMessage:
      "Your current addresses keep working. To use addresses under the application domain, create a new compatible gateway with service exposure enabled.",
  });
  const settle = intl.formatMessage({
    id: "services.cutover.recovery.settle",
    description:
      "Cutover recovery when the deployed gateway configuration cannot be proven",
    defaultMessage:
      "Your current addresses keep working. Wait for pending gateway changes to finish, then review the cutover again.",
  });
  const reviewAgain = intl.formatMessage({
    id: "services.cutover.recovery.reviewAgain",
    description: "Cutover recovery, review again",
    defaultMessage: "Close this dialog and review the cutover again.",
  });
  switch (code) {
    case "cutover_review_stale":
      return {
        reason: intl.formatMessage({
          id: "services.cutover.reason.stale",
          description:
            "Cutover reason, services or configuration changed during review",
          defaultMessage:
            "The services or the gateway configuration changed after you opened this review.",
        }),
        recovery: reviewAgain,
      };
    case "cutover_in_progress":
      return {
        reason: intl.formatMessage({
          id: "services.cutover.reason.inProgress",
          description: "Cutover reason, a cutover is already running",
          defaultMessage: "A cutover is already in progress for this gateway.",
        }),
        recovery: intl.formatMessage({
          id: "services.cutover.recovery.wait",
          description: "Cutover recovery, wait for the running cutover",
          defaultMessage: "Wait for it to finish. Progress shows on this tab.",
        }),
      };
    case "inventory_stale":
    case "controller_disconnected":
    case "evaluation_pending":
      return {
        reason: intl.formatMessage({
          id: "services.cutover.reason.inventory",
          description: "Cutover reason, service inventory out of date",
          defaultMessage:
            "The service inventory of this gateway is out of date, or the cluster controller is not reporting.",
        }),
        recovery: intl.formatMessage({
          id: "services.cutover.recovery.inventory",
          description: "Cutover recovery, wait for a fresh inventory",
          defaultMessage:
            "Wait until the gateway reports its services, then refresh this tab.",
        }),
      };
    case "service_exposure_disabled":
      return {
        reason: intl.formatMessage({
          id: "services.cutover.reason.disabled",
          description: "Cutover reason, exposure turned off",
          defaultMessage: "Service exposure is turned off for this gateway.",
        }),
        recovery: intl.formatMessage({
          id: "services.cutover.recovery.disabled",
          description: "Cutover recovery, exposure turned off",
          defaultMessage:
            "Enable service exposure. Services then use addresses under the application domain.",
        }),
      };
    case "service_routing_not_legacy":
      return {
        reason: intl.formatMessage({
          id: "services.cutover.reason.notLegacy",
          description: "Cutover reason, gateway no longer has legacy routing",
          defaultMessage:
            "This gateway no longer serves services through its previous gateway addresses.",
        }),
        recovery: intl.formatMessage({
          id: "services.cutover.recovery.refresh",
          description: "Cutover recovery, refresh to see the current state",
          defaultMessage: "Refresh this tab to see the current state.",
        }),
      };
    case "image_equivalence_unverified":
    case "image_digest_changed":
      return {
        reason: intl.formatMessage({
          id: "services.cutover.reason.image",
          description: "Cutover reason, gateway images cannot be proven equal",
          defaultMessage:
            "HyperShell couldn’t verify that the gateway keeps the same images during the cutover.",
        }),
        recovery: newGateway,
      };
    case "release_unreadable":
    case "release_changed":
    case "chart_version_mismatch":
    case "rendered_diff_not_routing_only":
    case "routing_not_confirmed_off":
    case "service_routing_state_unknown":
      return {
        reason: intl.formatMessage(
          {
            id: "services.cutover.reason.configuration",
            description:
              "Cutover reason, the change cannot be proven to touch routing only",
            defaultMessage:
              "HyperShell couldn’t prove that the cutover changes only the routing of this gateway (reason: {code}).",
          },
          { code },
        ),
        recovery: settle,
      };
    case "cutover_rejected":
      return {
        reason: intl.formatMessage({
          id: "services.cutover.reason.rejected",
          description: "Cutover reason, the API rejected the request",
          defaultMessage: "The cutover request was rejected.",
        }),
        recovery: reviewAgain,
      };
  }
  const application = code?.startsWith("application_") ?? false;
  if (application && !describedIngressReasons.has(code ?? "")) {
    return {
      reason: intl.formatMessage(
        {
          id: "services.cutover.reason.ingress",
          description:
            "Cutover reason, application ingress on the cluster not ready",
          defaultMessage:
            "Application ingress on this cluster is not ready for the cutover (reason: {code}).",
        },
        { code },
      ),
      recovery: ingressRecovery,
    };
  }
  return {
    reason:
      describe(code) ??
      intl.formatMessage({
        id: "services.cutover.reason.unknown",
        description: "Cutover reason, no reason reported",
        defaultMessage: "A cutover precondition is not met.",
      }),
    recovery: application
      ? ingressRecovery
      : intl.formatMessage({
          id: "services.cutover.recovery.other",
          description: "Cutover recovery, unrecognized reason",
          defaultMessage:
            "Resolve the reported reason, then review the cutover again.",
        }),
  };
}

/**
 * Cutover progress from the API (OSG-SVXT-05). The caller keeps this live
 * region mounted while the inventory carries a cutover review, so a phase
 * change is announced to assistive technology. A completed cutover is
 * announced only when this session saw it in progress.
 */
export function CutoverProgress({
  phase,
  completedSeen,
}: {
  phase?: CutoverPhase;
  completedSeen: boolean;
}) {
  const intl = useIntl();
  let content: ReactNode = null;
  if (phase === "requested") {
    content = (
      <GatewayStatus
        status="requested"
        appearance="progress"
        label={intl.formatMessage({
          id: "services.cutover.requested",
          description: "Cutover progress, intent recorded",
          defaultMessage:
            "Cutover requested. Waiting for the cluster controller to check the cutover.",
        })}
      />
    );
  } else if (phase === "switching") {
    content = (
      <GatewayStatus
        status="switching"
        appearance="progress"
        label={intl.formatMessage({
          id: "services.cutover.switching",
          description: "Cutover progress, routing being switched",
          defaultMessage:
            "Cutover in progress. The gateway is moving its services to the application domain.",
        })}
      />
    );
  } else if (phase === "blocked") {
    content = (
      <GatewayStatus
        status="blocked"
        appearance="danger"
        label={intl.formatMessage({
          id: "services.cutover.blocked",
          description: "Cutover result, blocked before any change",
          defaultMessage:
            "Cutover blocked. Nothing changed, and the current gateway addresses keep working.",
        })}
      />
    );
  } else if (phase === "completed" && completedSeen) {
    content = (
      <GatewayStatus
        status="completed"
        appearance="success"
        label={intl.formatMessage({
          id: "services.cutover.completed",
          description: "Cutover result, completed",
          defaultMessage:
            "Cutover completed. Services use addresses under the application domain with sign-in required.",
        })}
      />
    );
  }
  return (
    <div role="status" aria-live="polite">
      {content}
    </div>
  );
}

interface PanelProps {
  gatewayName: string;
  review: CutoverReview;
  /** Exposure reason of the inventory, for example the current cutover step. */
  reason?: string;
  /** The current page of services; their current addresses are reviewed. */
  rows: Service[];
  describeReason: (code?: string) => string | undefined;
  cutover: (version: string) => Promise<unknown>;
  refresh: () => Promise<void>;
}

/**
 * The cutover panel above the service table of a gateway with legacy routing,
 * and its confirmation (OSG-SVXT-05).
 */
export function LegacyRoutingPanel({
  gatewayName,
  review,
  reason,
  rows,
  describeReason,
  cutover,
  refresh,
}: PanelProps) {
  const intl = useIntl();
  const opener = useRef<HTMLButtonElement>(null);
  // The panel stays mounted while the cutover moves from the review to its
  // progress, so focus can land on it when the dialog closes without Cancel.
  const panel = useRef<HTMLDivElement>(null);
  const titleId = useId();
  // The review version the user opened; undefined while the dialog is closed.
  const [reviewed, setReviewed] = useState<string>();
  // Set when the dialog closed because the cutover was accepted or started
  // elsewhere; the opener then unmounts, so focus moves to the panel.
  const [focusPanel, setFocusPanel] = useState(false);
  const action = useMutation({
    mutationFn: cutover,
    retry: false,
    onSuccess: () => {
      setReviewed(undefined);
      setFocusPanel(true);
    },
    onSettled: refresh,
  });
  const active = isCutoverActive(review.phase);
  // Discard the open review before rendering a cutover started elsewhere.
  if (active && reviewed !== undefined && !action.isPending) {
    setReviewed(undefined);
    setFocusPanel(true);
  }
  useEffect(() => {
    if (!focusPanel || reviewed !== undefined) return undefined;
    // After the dialog's own focus return, like close() below.
    const timer = window.setTimeout(() => {
      setFocusPanel(false);
      panel.current?.focus();
    }, 0);
    return () => {
      window.clearTimeout(timer);
    };
  }, [focusPanel, reviewed]);
  // At most the first 100 names; the total counts all of them (OSG-SVXT-02).
  const restart = review.restart_required ?? [];
  const restartTotal = Math.max(
    review.restart_required_total ?? 0,
    restart.length,
  );
  const restartNames =
    restartTotal > restart.length
      ? [
          ...restart,
          intl.formatMessage(
            {
              id: "services.cutover.restartMore",
              description:
                "Cutover panel, the number of further sandboxes that need a restart and are not named",
              defaultMessage: "{count, plural, one {# more} other {# more}}",
            },
            { count: restartTotal - restart.length },
          ),
        ]
      : restart;
  const affected = review.affected_services;
  const close = () => {
    setReviewed(undefined);
    // Return focus to the review action (destructive-action pattern).
    window.setTimeout(() => {
      opener.current?.focus();
    }, 0);
  };
  const summary = (
    <>
      <p>
        <FormattedMessage
          id="services.cutover.affected"
          description="Cutover panel, number of services the cutover affects"
          defaultMessage="{count, plural, one {# discovered service uses a current gateway address.} other {# discovered services use current gateway addresses.}}"
          values={{ count: affected }}
        />
      </p>
      {restart.length > 0 && (
        <p>
          <FormattedMessage
            id="services.cutover.restartSummary"
            description="Cutover panel, sandboxes that need a restart after the cutover"
            defaultMessage="{count, plural, one {# sandbox needs a restart after the cutover before its services can be reached: {names}.} other {# sandboxes need a restart after the cutover before their services can be reached: {names}.}}"
            values={{
              count: restartTotal,
              names: intl.formatList(restartNames, { type: "conjunction" }),
            }}
          />
        </p>
      )}
    </>
  );
  // The same container wraps the review and the progress, so it keeps focus
  // when the cutover starts (focusPanel above).
  const panelProps = {
    ref: panel,
    tabIndex: -1,
    role: "group",
    "aria-labelledby": titleId,
  } as const;
  if (active) {
    // The controller's stall reason, or a step reason other than the step
    // itself, is a stalled precondition.
    const stallCode = review.cutover_reason ?? reason;
    const stalled =
      stallCode &&
      stallCode !== "cutover_requested" &&
      stallCode !== "cutover_switching"
        ? cutoverReasonText(intl, stallCode, describeReason)
        : undefined;
    return (
      <div {...panelProps}>
        <Alert
          isInline
          variant={stalled ? "warning" : "info"}
          title={
            <span id={titleId}>
              <FormattedMessage
                id="services.cutover.activeTitle"
                description="Cutover panel title while the cutover runs"
                defaultMessage="Moving services to the application domain"
              />
            </span>
          }
        >
          <Stack hasGutter>
            <p>
              <FormattedMessage
                id="services.cutover.activeBody"
                description="Cutover panel while the cutover runs"
                defaultMessage="The current gateway addresses stop working when the switch starts. The gateway restarts once, and its services then get addresses under the application domain with sign-in required. This can take several minutes."
              />
            </p>
            {stalled && (
              <p>
                {stalled.reason} {stalled.recovery}
              </p>
            )}
          </Stack>
        </Alert>
      </div>
    );
  }
  // A blocked cutover names the controller's reason (OSG-SVXT-05).
  const unavailableCode =
    review.phase === "blocked"
      ? (review.cutover_reason ?? review.reason)
      : review.reason;
  const unavailable = review.allowed
    ? undefined
    : cutoverReasonText(intl, unavailableCode, describeReason);
  const rejected = rejectionCode(action.error);
  // The review changed while the dialog was open (WEB-GLIS-33.07 pattern).
  const stale =
    reviewed !== undefined && (reviewed !== review.version || !review.allowed);
  const failureCode = rejected ?? (stale ? "cutover_review_stale" : undefined);
  const failure = failureCode
    ? cutoverReasonText(intl, failureCode, describeReason)
    : undefined;
  const addresses = rows.filter((r) => r.legacy_url);
  return (
    <div {...panelProps}>
      <Alert
        isInline
        variant={unavailable || review.phase === "blocked" ? "warning" : "info"}
        title={
          <span id={titleId}>
            <FormattedMessage
              id="services.cutover.title"
              description="Cutover panel title for a gateway with legacy routing"
              defaultMessage="This gateway still uses its current gateway addresses"
            />
          </span>
        }
      >
        <Stack hasGutter>
          <p>
            <FormattedMessage
              id="services.cutover.body"
              description="Cutover panel, what legacy routing means and what the cutover does"
              defaultMessage="It serves its services through the gateway addresses it used before service exposure. A cutover permanently turns off those addresses and moves the services to addresses under the application domain with sign-in required."
            />
          </p>
          {summary}
          {unavailable ? (
            <div>
              <p>
                <strong>
                  <FormattedMessage
                    id="services.cutover.unavailable"
                    description="Cutover panel, cutover cannot be requested now"
                    defaultMessage="Cutover is not available"
                  />
                </strong>
              </p>
              <p>{unavailable.reason}</p>
              <p>{unavailable.recovery}</p>
            </div>
          ) : (
            <div>
              <Button
                ref={opener}
                variant="secondary"
                isDisabled={action.isPending}
                onClick={() => {
                  action.reset();
                  setReviewed(review.version);
                  // Re-read the review so a change during review withholds
                  // the cutover.
                  void refresh();
                }}
              >
                <FormattedMessage
                  id="services.cutover.review"
                  description="Open the cutover confirmation"
                  defaultMessage="Review cutover"
                />
              </Button>
            </div>
          )}
        </Stack>
      </Alert>
      {reviewed !== undefined && (
        <Modal
          isOpen
          variant="small"
          aria-labelledby="cutover-title"
          onClose={() => {
            if (!action.isPending) close();
          }}
        >
          <ModalHeader
            labelId="cutover-title"
            titleIconVariant="warning"
            title={intl.formatMessage(
              {
                id: "services.cutover.dialogTitle",
                description: "Cutover confirmation title naming the gateway",
                defaultMessage: "Cut over gateway {gateway}?",
              },
              { gateway: gatewayName },
            )}
          />
          <ModalBody>
            <Stack hasGutter>
              {failure ? (
                <Alert isInline variant="danger" title={failure.reason}>
                  <p>{failure.recovery}</p>
                </Alert>
              ) : (
                action.isError && (
                  <Alert
                    isInline
                    variant="danger"
                    title={
                      <FormattedMessage
                        id="services.cutover.error"
                        description="Cutover request failure"
                        defaultMessage="Could not request the cutover. Try again."
                      />
                    }
                  />
                )
              )}
              <p>
                <FormattedMessage
                  id="services.cutover.loss"
                  description="Cutover confirmation, permanent loss of the current addresses"
                  defaultMessage="{count, plural, one {# service is affected.} other {# services are affected.}} The current gateway addresses of this gateway stop working permanently, including in-cluster addresses under openshell.localhost."
                  values={{ count: affected }}
                />
              </p>
              {addresses.length > 0 && (
                <div>
                  <p>
                    <strong>
                      <FormattedMessage
                        id="services.cutover.addresses"
                        description="Cutover confirmation, heading of the current addresses"
                        defaultMessage="Current addresses"
                      />
                    </strong>
                  </p>
                  <ul>
                    {addresses.map((r) => (
                      <li key={r.host} style={{ overflowWrap: "anywhere" }}>
                        <FormattedMessage
                          id="services.cutover.currentAddress"
                          description="Service name and current address in the cutover confirmation"
                          defaultMessage="{name}: {address}"
                          values={{ name: r.name, address: r.legacy_url }}
                        />
                      </li>
                    ))}
                  </ul>
                  {addresses.length < affected && (
                    <p>
                      <FormattedMessage
                        id="services.cutover.addressesPartial"
                        description="Cutover confirmation, only one page of addresses is listed"
                        defaultMessage="Showing {shown} of {count}. The service table lists every current address."
                        values={{ shown: addresses.length, count: affected }}
                      />
                    </p>
                  )}
                </div>
              )}
              <p>
                <FormattedMessage
                  id="services.cutover.effect"
                  description="Cutover confirmation, new addresses and gateway restart"
                  defaultMessage="Each service gets a new address under the application domain with sign-in required. The gateway restarts once."
                />
              </p>
              {restart.length > 0 && (
                <Alert
                  isInline
                  variant="warning"
                  title={
                    <FormattedMessage
                      id="services.cutover.restartTitle"
                      description="Cutover confirmation, sandboxes that need a restart after the cutover"
                      defaultMessage="{count, plural, one {# sandbox needs a restart after the cutover} other {# sandboxes need a restart after the cutover}}"
                      values={{ count: restartTotal }}
                    />
                  }
                >
                  <Stack hasGutter>
                    <p>
                      <FormattedMessage
                        id="services.cutover.restartBody"
                        description="Cutover confirmation, services of sandboxes without the service listener"
                        defaultMessage="{count, plural, one {Its supervisor started without the service listener. Its services stay unreachable until it is restarted after the cutover completes.} other {Their supervisors started without the service listener. Their services stay unreachable until each one is restarted after the cutover completes.}}"
                        values={{ count: restartTotal }}
                      />
                    </p>
                    <ul>
                      {restartNames.map((name) => (
                        <li key={name} style={{ overflowWrap: "anywhere" }}>
                          {name}
                        </li>
                      ))}
                    </ul>
                  </Stack>
                </Alert>
              )}
              <p>
                <strong>
                  <FormattedMessage
                    id="services.cutover.permanent"
                    description="Cutover confirmation, the change cannot be undone"
                    defaultMessage="You can’t undo this change."
                  />
                </strong>
              </p>
            </Stack>
          </ModalBody>
          <ModalFooter>
            <Button
              variant="danger"
              isLoading={action.isPending}
              isDisabled={action.isPending || failure !== undefined}
              onClick={() => {
                if (!action.isPending) action.mutate(reviewed);
              }}
            >
              <FormattedMessage
                id="services.cutover.confirm"
                description="Confirm the cutover"
                defaultMessage="Cut over"
              />
            </Button>
            <Button
              variant="link"
              isDisabled={action.isPending}
              onClick={close}
            >
              <FormattedMessage
                id="services.cutover.cancel"
                description="Cancel the cutover"
                defaultMessage="Cancel"
              />
            </Button>
          </ModalFooter>
        </Modal>
      )}
    </div>
  );
}
