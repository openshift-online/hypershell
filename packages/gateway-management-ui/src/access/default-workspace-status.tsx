import { useIntl, type IntlShape } from "react-intl";

import type {
  GatewayAccessDefaultWorkspace,
  GatewayAccessGrantRecord,
} from "../application/gateway-types";
import { messages } from "../messages";
import { WorkspaceList } from "../shared/workspace-list";

/**
 * The server's reason for a failed membership, or a localized fallback. The
 * localized message that shows it owns the sentence break, so a final period
 * of the server message is dropped; some server messages have one and some do
 * not ("gateway OIDC client is not ready").
 */
export function failedReason(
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

/** The gateway's reserved default workspace (GTW-ACC-19). */
export const defaultWorkspaceName = "default";

/**
 * The **Workspaces** cell of a row with a workspace list (WEB-ACC-05,
 * WEB-GLIS-18). While HyperShell is adding the subject to the default
 * workspace, the cell lists `default` once with an inline spinner, also when
 * workspace memberships cannot be read, because the membership state comes
 * from the database. Otherwise it lists only the server-reported names, or
 * **Unavailable**. It never shows a membership status sentence.
 */
export function DefaultWorkspaceCell({
  isVisibilityUnavailable,
  name,
  state,
  workspaces,
}: {
  isVisibilityUnavailable: boolean;
  name: string;
  state: GatewayAccessDefaultWorkspace | undefined;
  workspaces: readonly string[];
}) {
  const intl = useIntl();
  const isPending = state?.status === "pending";
  if (isVisibilityUnavailable && !isPending) {
    return <>{intl.formatMessage(messages.workspacesUnavailable)}</>;
  }
  return (
    <WorkspaceList
      emptyLabel={intl.formatMessage(messages.noWorkspaces)}
      pendingWorkspace={
        isPending
          ? {
              name: defaultWorkspaceName,
              spinnerLabel: intl.formatMessage(
                messages.defaultWorkspacePendingSpinner,
                { name },
              ),
            }
          : undefined
      }
      // A pending row lists only `default` while memberships cannot be read.
      workspaces={isVisibilityUnavailable ? [] : workspaces}
    />
  );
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
