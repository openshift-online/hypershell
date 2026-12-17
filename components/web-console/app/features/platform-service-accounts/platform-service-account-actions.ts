import {
  isRepositoryManagedPlatformServiceAccount,
  type PlatformServiceAccount,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { isPlatformServiceAccountDisabledOrDisabling } from "./platform-service-account-status";

type ActionSource = Pick<
  PlatformServiceAccount,
  "disabledAt" | "repositoryId" | "status"
>;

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
  /**
   * The account is repository-managed: Edit, Delete, Regenerate secret, Add
   * owner, and Remove owner are disabled with a repository reason (WEB-PSA-25).
   */
  repositoryManaged: boolean;
  /** Enable when disabled or disabling, Disable otherwise. */
  toggleAction: "disable" | "enable";
}

const manageableStatuses = new Set(["degraded", "disabled", "ready"]);

/**
 * Action availability by status and origin (WEB-PSA-08, WEB-PSA-25,
 * PLAT-PSA-04, PLAT-PSA-12).
 */
export function platformServiceAccountActionAvailability(
  account: ActionSource,
): PlatformServiceAccountActionAvailability {
  const disabledOrDisabling =
    isPlatformServiceAccountDisabledOrDisabling(account);
  const manageable = manageableStatuses.has(account.status);
  const repositoryManaged = isRepositoryManagedPlatformServiceAccount(account);
  return {
    canDelete: account.status !== "deleting" && !repositoryManaged,
    canEdit: account.status !== "deleting" && !repositoryManaged,
    canRegenerate: manageable && !repositoryManaged,
    canToggle: manageable,
    enableCancelsPendingDisable:
      disabledOrDisabling && account.status === "degraded",
    repositoryManaged,
    toggleAction: disabledOrDisabling ? "enable" : "disable",
  };
}
