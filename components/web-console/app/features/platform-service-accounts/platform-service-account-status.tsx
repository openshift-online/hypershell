import {
  GatewayStatus,
  type GatewayStatusAppearance,
} from "@openshift-online/hypershell-gateway-management-ui";
import { useIntl, type IntlShape } from "react-intl";

import type { PlatformServiceAccount } from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountsMessages as messages } from "./platform-service-accounts-messages";

/** Refetch interval while a shown account is transitional (WEB-PSA-07). */
export const platformServiceAccountPollMilliseconds = 5_000;

type StatusSource = Pick<PlatformServiceAccount, "disabledAt" | "status">;

/**
 * The one mapping from API status to status appearance (WEB-PSA-07). A
 * platform service account `degraded` only means that a disable or enable is
 * still being applied, so it is a progress status, not a warning.
 */
export function platformServiceAccountStatusAppearance(
  status: string,
): GatewayStatusAppearance {
  switch (status) {
    case "provisioning":
    case "degraded":
    case "deleting":
      return "progress";
    case "ready":
      return "success";
    case "disabled":
      return "inactive";
    case "error":
      return "danger";
    default:
      return "unknown";
  }
}

/** The pending change of a `degraded` account, from `disabledAt`. */
export function platformServiceAccountPendingChange(
  account: StatusSource,
): "disable" | "enable" | undefined {
  if (account.status !== "degraded") {
    return undefined;
  }
  return account.disabledAt === undefined ? "enable" : "disable";
}

/** True while the status is transitional and the view should poll. */
export function isPlatformServiceAccountTransitional(status: string): boolean {
  return (
    status === "provisioning" || status === "degraded" || status === "deleting"
  );
}

/** True when the account is disabled or a disable is still being applied. */
export function isPlatformServiceAccountDisabledOrDisabling(
  account: StatusSource,
): boolean {
  return (
    account.status === "disabled" ||
    platformServiceAccountPendingChange(account) === "disable"
  );
}

/** The localized status label shared by the table, filter, and header. */
export function platformServiceAccountStatusLabel(
  intl: IntlShape,
  status: string,
): string {
  switch (status) {
    case "provisioning":
      return intl.formatMessage(messages.statusProvisioning);
    case "ready":
      return intl.formatMessage(messages.statusReady);
    case "degraded":
      return intl.formatMessage(messages.statusApplyingChange);
    case "disabled":
      return intl.formatMessage(messages.statusDisabled);
    case "deleting":
      return intl.formatMessage(messages.statusDeleting);
    case "error":
      return intl.formatMessage(messages.statusFailed);
    default:
      return intl.formatMessage(messages.statusUnknown);
  }
}

/** Icon or spinner with adjacent visible text (WEB-PSA-07). */
export function PlatformServiceAccountStatus({ status }: { status: string }) {
  const intl = useIntl();
  return (
    <GatewayStatus
      appearance={platformServiceAccountStatusAppearance(status)}
      label={platformServiceAccountStatusLabel(intl, status)}
      status={status}
    />
  );
}
