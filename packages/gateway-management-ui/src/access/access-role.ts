import type { useIntl } from "react-intl";

import {
  GatewayOperationError,
  grantablePlatformServiceAccountStatuses,
  type GatewayAccessCapabilities,
  type GatewayAccessGrantRecord,
  type GatewayAccessRole,
  type GatewayPlatformServiceAccountStatus,
} from "../application/gateway-types";
import { messages } from "../messages";

type FormatMessage = ReturnType<typeof useIntl>["formatMessage"];

/** Ascending-privilege order used to render role pickers. */
export const accessRoleOrder: readonly GatewayAccessRole[] = [
  "user",
  "admin",
  "owner",
];

export function roleLabel(
  formatMessage: FormatMessage,
  role: GatewayAccessRole,
): string {
  const descriptor = {
    admin: messages.accessRoleAdmin,
    owner: messages.accessRoleOwner,
    user: messages.accessRoleUser,
  }[role];
  return formatMessage(descriptor);
}

export function roleDescription(
  formatMessage: FormatMessage,
  role: GatewayAccessRole,
): string {
  const descriptor = {
    admin: messages.accessRoleAdminDescription,
    owner: messages.accessRoleOwnerDescription,
    user: messages.accessRoleUserDescription,
  }[role];
  return formatMessage(descriptor);
}

/** Roles the caller may assign given their capabilities (GTW-ACC-08). */
export function assignableRoles(
  capabilities: GatewayAccessCapabilities,
): readonly GatewayAccessRole[] {
  if (!capabilities.canManageAccess) {
    return [];
  }
  return capabilities.canManageOwners
    ? accessRoleOrder
    : accessRoleOrder.filter((role) => role !== "owner");
}

/**
 * The accessible reason a row's management controls are disabled, or null when
 * the caller may act on the row. Mirrors the server guarantee (WEB-ACC-08); the
 * server stays authoritative.
 *
 * ponytail: ownerCount is counted from the current page, so last-owner disabling
 * is best-effort when owners span pages; the server 409 is the backstop.
 */
export function rowDisabledReason(
  formatMessage: FormatMessage,
  grant: GatewayAccessGrantRecord,
  capabilities: GatewayAccessCapabilities,
  ownerCount: number,
): string | null {
  if (grant.role === "owner" && !capabilities.canManageOwners) {
    return formatMessage(messages.accessOwnerOnlyDisabled);
  }
  if (grant.role === "owner" && ownerCount <= 1) {
    return formatMessage(messages.accessLastOwnerDisabled);
  }
  return null;
}

/** Maps a failed access mutation to a localized, actionable message. */
export function actionErrorMessage(
  formatMessage: FormatMessage,
  error: unknown,
): string {
  if (error instanceof GatewayOperationError) {
    if (error.kind === "conflict") {
      return formatMessage(messages.accessActionErrorLastOwner);
    }
    if (error.kind === "denied") {
      return formatMessage(messages.accessActionErrorDenied);
    }
    if (error.kind === "not-found") {
      return formatMessage(messages.accessGrantErrorNotFound);
    }
  }
  return formatMessage(messages.accessActionErrorGeneric);
}

/** The name a row shows: the display name, or the username when it is empty. */
export function grantDisplayName(grant: GatewayAccessGrantRecord): string {
  return grant.name?.trim() ? grant.name : grant.username;
}

/** Whether the grant API accepts an account with this status (PLAT-PSA-09). */
export function isGrantableServiceAccountStatus(
  status: GatewayPlatformServiceAccountStatus,
): boolean {
  return grantablePlatformServiceAccountStatuses.includes(status);
}

/**
 * Why a platform service account cannot be granted access, or null when its
 * status is grantable. The finder options and the lookup result share these
 * reasons (WEB-ACC-12).
 */
export function serviceAccountUnavailableReason(
  formatMessage: FormatMessage,
  status: GatewayPlatformServiceAccountStatus,
): string | null {
  switch (status) {
    case "provisioning":
      return formatMessage(messages.serviceAccountUnavailableProvisioning);
    case "disabled":
      return formatMessage(messages.serviceAccountUnavailableDisabled);
    case "deleting":
      return formatMessage(messages.serviceAccountUnavailableDeleting);
    case "error":
      return formatMessage(messages.serviceAccountUnavailableError);
    default:
      return null;
  }
}

/** Maps a failed platform service account grant to a localized message
 * (WEB-ACC-13). */
export function serviceAccountGrantErrorMessage(
  formatMessage: FormatMessage,
  error: unknown,
  name: string,
): string {
  if (error instanceof GatewayOperationError) {
    if (error.kind === "conflict") {
      return formatMessage(messages.serviceAccountGrantConflict, { name });
    }
    if (error.kind === "not-found") {
      return formatMessage(messages.serviceAccountGrantNotFound);
    }
  }
  return actionErrorMessage(formatMessage, error);
}
