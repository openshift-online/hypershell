import type { PlatformServiceAccount } from "../../application/platform-service-accounts/platform-service-account-types";
import { isPlatformServiceAccountDisabledOrDisabling } from "./platform-service-account-status";

type ActionSource = Pick<PlatformServiceAccount, "disabledAt" | "status">;

export interface PlatformServiceAccountActionAvailability {
  /** Edit and Delete are offered except while `deleting` (WEB-PSA-08). */
  canDelete: boolean;
  canEdit: boolean;
  /** Regenerate is allowed while `ready`, `degraded`, or `disabled`. */
  canRegenerate: boolean;
  /** Disable or Enable is allowed while `ready`, `degraded`, or `disabled`. */
  canToggle: boolean;
  /** Enable on a pending disable cancels the disable still being applied. */
  enableCancelsPendingDisable: boolean;
  /** Enable when disabled or disabling, Disable otherwise. */
  toggleAction: "disable" | "enable";
}

const manageableStatuses = new Set(["degraded", "disabled", "ready"]);

/** Action availability by status (WEB-PSA-08, PLAT-PSA-04, PLAT-PSA-12). */
export function platformServiceAccountActionAvailability(
  account: ActionSource,
): PlatformServiceAccountActionAvailability {
  const disabledOrDisabling =
    isPlatformServiceAccountDisabledOrDisabling(account);
  const manageable = manageableStatuses.has(account.status);
  return {
    canDelete: account.status !== "deleting",
    canEdit: account.status !== "deleting",
    canRegenerate: manageable,
    canToggle: manageable,
    enableCancelsPendingDisable:
      disabledOrDisabling && account.status === "degraded",
    toggleAction: disabledOrDisabling ? "enable" : "disable",
  };
}
