import {
  Alert,
  AlertActionCloseButton,
  AlertGroup,
} from "@patternfly/react-core";
import { useIntl } from "react-intl";

import { platformPoliciesMessages as messages } from "./platform-policies-messages";

/** How long the delete toast stays before it closes by itself. */
const deleteToastTimeoutMs = 8000;

/**
 * Navigation state that carries a policy delete result from the detail view
 * to the policies list (WEB-PADM-14), as the platform service account delete
 * does (WEB-PSA-15). The result never goes into the URL.
 */
export interface PlatformPolicyDeleteNavigationState {
  deletedPolicyName?: string;
}

/** Reads the deleted policy name from navigation state, if it is present. */
export function deletedPolicyNameFromNavigationState(
  state: unknown,
): string | undefined {
  if (typeof state !== "object" || state === null) {
    return undefined;
  }
  const { deletedPolicyName } = state as PlatformPolicyDeleteNavigationState;
  return typeof deletedPolicyName === "string" && deletedPolicyName.length > 0
    ? deletedPolicyName
    : undefined;
}

/**
 * Operation-result toast for a policy delete (WEB-PADM-14): a live region that
 * never takes focus, with a named close action and a timeout. The group stays
 * mounted so that screen readers announce the toast when it appears.
 */
export function PlatformPolicyDeleteToast({
  onClose,
  policyName,
}: Readonly<{
  onClose: () => void;
  policyName?: string;
}>) {
  const intl = useIntl();
  return (
    <AlertGroup
      aria-label={intl.formatMessage(messages.notifications)}
      isLiveRegion
      isToast
    >
      {policyName === undefined ? null : (
        <Alert
          actionClose={
            <AlertActionCloseButton
              aria-label={intl.formatMessage(messages.closeNotification)}
              onClose={onClose}
            />
          }
          onTimeout={onClose}
          timeout={deleteToastTimeoutMs}
          title={intl.formatMessage(messages.deletedToastTitle, {
            name: policyName,
          })}
          variant="success"
        />
      )}
    </AlertGroup>
  );
}
