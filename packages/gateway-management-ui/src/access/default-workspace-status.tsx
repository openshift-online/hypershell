import { Content, Stack, StackItem } from "@patternfly/react-core";
import { useIntl, type IntlShape } from "react-intl";

import type {
  GatewayAccessDefaultWorkspace,
  GatewayAccessGrantRecord,
} from "../application/gateway-types";
import { GatewayStatus } from "../gateways/gateway-status";
import { messages } from "../messages";

/**
 * The server's reason for a failed membership, or a localized fallback. The
 * localized message that shows it owns the sentence break, so a final period
 * of the server message is dropped; some server messages have one and some do
 * not ("gateway OIDC client is not ready").
 */
function failedReason(
  formatMessage: IntlShape["formatMessage"],
  state: Extract<GatewayAccessDefaultWorkspace, { status: "failed" }>,
): string {
  const reason = (state.message ?? "").replace(/\.+$/u, "").trim();
  return reason === ""
    ? formatMessage(messages.accessDefaultWorkspaceFailedReasonFallback)
    : reason;
}

/**
 * Whether the access list should refresh to follow a membership that
 * HyperShell is still adding. It stops at `ready` or `failed` (WEB-ACC-05).
 */
export function isDefaultWorkspacePending(
  grant: Pick<GatewayAccessGrantRecord, "defaultWorkspace" | "role">,
): boolean {
  return grant.role === "user" && grant.defaultWorkspace?.status === "pending";
}

/**
 * The inline default-workspace membership status of a `user` row
 * (WEB-ACC-05). It renders nothing when HyperShell does not track the
 * membership.
 */
export function DefaultWorkspaceStatus({
  state,
}: {
  state: GatewayAccessDefaultWorkspace | undefined;
}) {
  const intl = useIntl();
  switch (state?.status) {
    case "pending":
      return (
        <GatewayStatus
          label={intl.formatMessage(messages.accessDefaultWorkspacePending)}
          status="pending"
        />
      );
    case "ready":
      return (
        <GatewayStatus
          label={intl.formatMessage(messages.accessDefaultWorkspaceReady)}
          status="ready"
        />
      );
    case "failed":
      return (
        <Stack>
          <StackItem>
            <GatewayStatus
              label={intl.formatMessage(messages.accessDefaultWorkspaceFailed)}
              status="failed"
            />
          </StackItem>
          <StackItem>
            <Content component="small">
              {intl.formatMessage(messages.accessDefaultWorkspaceFailedDetail, {
                reason: failedReason(intl.formatMessage, state),
              })}
            </Content>
          </StackItem>
        </Stack>
      );
    default:
      return null;
  }
}

/**
 * The result text after a successful `user` grant. It follows the tracked
 * membership state and never says that the default workspace is usable before
 * the state is `ready` (WEB-ACC-05).
 */
export function defaultWorkspaceGrantResult(
  formatMessage: IntlShape["formatMessage"],
  {
    isSkipped,
    serviceAccountName,
    state,
  }: {
    isSkipped: boolean;
    serviceAccountName: string | undefined;
    state: GatewayAccessDefaultWorkspace | undefined;
  },
): string {
  const isAccount = serviceAccountName !== undefined;
  const name = { name: serviceAccountName };
  if (isSkipped) {
    return isAccount
      ? formatMessage(
          messages.accessGrantWithoutDefaultWorkspaceAccountResult,
          name,
        )
      : formatMessage(messages.accessGrantWithoutDefaultWorkspaceResult);
  }
  switch (state?.status) {
    case "pending":
      return isAccount
        ? formatMessage(
            messages.accessGrantDefaultWorkspacePendingAccountResult,
            name,
          )
        : formatMessage(messages.accessGrantDefaultWorkspacePendingResult);
    case "ready":
      return isAccount
        ? formatMessage(messages.accessGrantDefaultWorkspaceAccountResult, name)
        : formatMessage(messages.accessGrantDefaultWorkspaceResult);
    case "failed": {
      const reason = failedReason(formatMessage, state);
      return isAccount
        ? formatMessage(
            messages.accessGrantDefaultWorkspaceFailedAccountResult,
            { ...name, reason },
          )
        : formatMessage(messages.accessGrantDefaultWorkspaceFailedResult, {
            reason,
          });
    }
    default:
      // Not tracked: the gateway has no default-workspace bootstrap, so the
      // result makes no claim about the default workspace.
      return isAccount
        ? formatMessage(messages.accessGrantAccountResult, name)
        : formatMessage(messages.accessGrantResult);
  }
}

/**
 * The default-workspace result of an openshell-user service account. It
 * follows the tracked membership state and never says that the default
 * workspace is usable before the state is `ready` (WEB-GLIS-19).
 */
export function defaultWorkspaceServiceAccountResult(
  formatMessage: IntlShape["formatMessage"],
  {
    isSkipped,
    state,
  }: {
    isSkipped: boolean;
    state: GatewayAccessDefaultWorkspace | undefined;
  },
): string {
  if (isSkipped) {
    return formatMessage(messages.serviceAccountWithoutDefaultWorkspaceResult);
  }
  switch (state?.status) {
    case "pending":
      return formatMessage(
        messages.serviceAccountDefaultWorkspacePendingResult,
      );
    case "ready":
      return formatMessage(messages.serviceAccountDefaultWorkspaceResult);
    case "failed":
      return formatMessage(
        messages.serviceAccountDefaultWorkspaceFailedResult,
        { reason: failedReason(formatMessage, state) },
      );
    default:
      // Not tracked: the account was created without the default workspace,
      // on a gateway without the bootstrap, or before HyperShell tracked it.
      return formatMessage(
        messages.serviceAccountUntrackedDefaultWorkspaceResult,
      );
  }
}
