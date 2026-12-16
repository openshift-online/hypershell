/**
 * The shared status vocabulary (`patterns/foundations/icon-status-tokens.md`).
 * Every production status icon, status color, and chart status color comes
 * from this one mapping.
 */
export type GatewayStatusAppearance =
  | "danger"
  | "inactive"
  | "pending"
  | "progress"
  | "success"
  | "unknown"
  | "warning";

export function gatewayStatusAppearance(
  status: string,
): GatewayStatusAppearance {
  switch (status.trim().toLocaleLowerCase()) {
    case "active":
    case "available":
    case "healthy":
    case "ready":
    case "running":
    case "succeeded":
      return "success";
    case "degraded":
    case "unavailable":
    case "warning":
      return "warning";
    case "disabled":
    case "expired":
    case "revoked":
      return "inactive";
    case "pending":
      return "pending";
    case "provisioning":
    case "reconciling":
    case "revoking":
    case "deleting":
    case "updating":
      return "progress";
    case "error":
    case "failed":
      return "danger";
    default:
      return "unknown";
  }
}
