import { Icon, Spinner } from "@patternfly/react-core";
import {
  BanIcon,
  CheckCircleIcon,
  ExclamationCircleIcon,
  ExclamationTriangleIcon,
  PendingIcon,
  UnknownIcon,
} from "@patternfly/react-icons";

import styles from "./health-status.module.css";

export type HealthStatusAppearance =
  | "danger"
  | "inactive"
  | "pending"
  | "progress"
  | "success"
  | "unknown"
  | "warning";

function HealthStatusGlyph({
  appearance,
}: {
  appearance: HealthStatusAppearance;
}) {
  switch (appearance) {
    case "danger":
      return (
        <Icon isInline status="danger">
          <ExclamationCircleIcon aria-hidden />
        </Icon>
      );
    case "inactive":
      return (
        <Icon isInline>
          <BanIcon aria-hidden />
        </Icon>
      );
    case "pending":
      return (
        <Icon isInline status="info">
          <PendingIcon aria-hidden />
        </Icon>
      );
    case "progress":
      return <Spinner aria-hidden isInline role="presentation" />;
    case "success":
      return (
        <Icon isInline status="success">
          <CheckCircleIcon aria-hidden />
        </Icon>
      );
    case "unknown":
      return (
        <Icon isInline>
          <UnknownIcon aria-hidden />
        </Icon>
      );
    case "warning":
      return (
        <Icon isInline status="warning">
          <ExclamationTriangleIcon aria-hidden />
        </Icon>
      );
  }
}

/**
 * The status icon of an appearance, without a label. Next to visible status
 * text it is hidden from assistive technology. Pass `accessibleName` only when
 * no visible text states the status.
 */
export function HealthStatusIcon({
  accessibleName,
  appearance,
}: {
  accessibleName?: string;
  appearance: HealthStatusAppearance;
}) {
  if (accessibleName === undefined) {
    return <HealthStatusGlyph appearance={appearance} />;
  }
  return (
    <span aria-label={accessibleName} role="img">
      <HealthStatusGlyph appearance={appearance} />
    </span>
  );
}

export function HealthStatus({
  appearance = "success",
  label = "Healthy",
}: {
  appearance?: HealthStatusAppearance;
  label?: React.ReactNode;
}) {
  return (
    <span
      className={
        appearance === "inactive" || appearance === "unknown"
          ? [styles.status, styles.subtle].join(" ")
          : styles.status
      }
    >
      <HealthStatusGlyph appearance={appearance} />
      <span>{label}</span>
    </span>
  );
}
