import { Alert, Button } from "@patternfly/react-core";
import { useIntl } from "react-intl";

import type { WorkspaceVisibility } from "../application/gateway-types";
import { messages } from "../messages";

interface WorkspaceVisibilityAlertProps {
  onRetry: () => void;
  visibility: WorkspaceVisibility;
}

/**
 * Explains that a list loaded without workspace memberships. The rows are
 * still accurate; only the Workspaces column is missing data.
 */
export function WorkspaceVisibilityAlert({
  onRetry,
  visibility,
}: WorkspaceVisibilityAlertProps) {
  const intl = useIntl();
  if (visibility.status !== "unavailable") {
    return null;
  }
  return (
    <Alert
      actionLinks={
        <Button isInline onClick={onRetry} variant="link">
          {intl.formatMessage(messages.retry)}
        </Button>
      }
      isInline
      title={intl.formatMessage(messages.workspaceVisibilityUnavailableTitle)}
      variant="warning"
    >
      {visibility.detail ??
        intl.formatMessage(messages.workspaceVisibilityUnavailableBody)}
    </Alert>
  );
}
