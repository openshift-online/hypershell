import { useIntl } from "react-intl";

import {
  type GatewayStatusAppearance,
  gatewayStatusAppearance,
} from "../status/status-appearance";
import { StatusIcon } from "../status/status-icon";
import { messages } from "../messages";
import styles from "./gateway-status.module.css";

export function GatewayStatus({
  appearance: appearanceOverride,
  label,
  status,
}: {
  /**
   * Overrides the shared status mapping for a resource-specific status word,
   * for example platform service account `degraded` (WEB-PSA-07).
   */
  appearance?: GatewayStatusAppearance;
  label?: React.ReactNode;
  status: string;
}) {
  const intl = useIntl();
  const appearance = appearanceOverride ?? gatewayStatusAppearance(status);

  // Show "Attention required" for unhealthy states (WEB-GLIS-03), but only
  // when no explicit label was provided - respect caller's label if given
  const displayText =
    label ??
    (appearance === "warning" || appearance === "danger"
      ? intl.formatMessage(messages.attentionRequired)
      : status);

  return (
    <span
      className={
        appearance === "unknown" || appearance === "inactive"
          ? [styles.status, styles.unknown].join(" ")
          : styles.status
      }
    >
      <StatusIcon appearance={appearance} />
      <span>{displayText}</span>
    </span>
  );
}
