import { Icon, Spinner } from "@patternfly/react-core";
import {
  BanIcon,
  CheckCircleIcon,
  ExclamationCircleIcon,
  ExclamationTriangleIcon,
  PendingIcon,
  UnknownIcon,
} from "@patternfly/react-icons";

import { type GatewayStatusAppearance } from "./status-appearance";

function StatusIconGlyph({
  appearance,
}: {
  appearance: GatewayStatusAppearance;
}) {
  switch (appearance) {
    case "inactive":
      return (
        <Icon isInline>
          <BanIcon aria-hidden />
        </Icon>
      );
    case "success":
      return (
        <Icon isInline status="success">
          <CheckCircleIcon aria-hidden />
        </Icon>
      );
    case "warning":
      return (
        <Icon isInline status="warning">
          <ExclamationTriangleIcon aria-hidden />
        </Icon>
      );
    case "danger":
      return (
        <Icon isInline status="danger">
          <ExclamationCircleIcon aria-hidden />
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
    case "unknown":
      return (
        <Icon isInline>
          <UnknownIcon aria-hidden />
        </Icon>
      );
  }
}

/**
 * The shared status icon of an appearance (`icon-status-tokens`). Next to
 * visible status text the icon is hidden from assistive technology. Pass
 * `accessibleName` only when no visible text states the status; the icon then
 * has the image role and that localized name.
 */
export function StatusIcon({
  accessibleName,
  appearance,
}: {
  accessibleName?: string;
  appearance: GatewayStatusAppearance;
}) {
  if (accessibleName === undefined) {
    return <StatusIconGlyph appearance={appearance} />;
  }
  return (
    <span aria-label={accessibleName} role="img">
      <StatusIconGlyph appearance={appearance} />
    </span>
  );
}
