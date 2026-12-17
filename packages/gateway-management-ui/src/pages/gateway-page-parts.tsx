import {
  Alert,
  AlertActionCloseButton,
  AlertGroup,
} from "@patternfly/react-core";
import type { ReactElement, ReactNode } from "react";
import { useIntl } from "react-intl";

import { messages } from "../messages";
import {
  formatDateTimeWithSeconds,
  parseDateValue,
} from "../shared/date-format";

/**
 * The gateway Created value on the list and the details page (WEB-GLIS-02,
 * WEB-GLIS-09): the localized date and time to the second with the time zone,
 * in a `<time>` element that keeps the API value. Seconds tell apart gateways
 * created within the same minute.
 */
export function GatewayCreatedDate({
  createdAt,
}: {
  createdAt?: string;
}): ReactNode {
  const intl = useIntl();

  if (parseDateValue(createdAt) === undefined) {
    return intl.formatMessage(messages.unknownValue);
  }

  return (
    <time dateTime={createdAt}>
      {formatDateTimeWithSeconds(intl, createdAt)}
    </time>
  );
}

export function GatewaySuccessAlerts({
  deletedGatewayName,
  onDismissDeleted,
  onDismissRenamed,
  renamedGatewayName,
}: {
  deletedGatewayName?: string;
  onDismissDeleted?: () => void;
  onDismissRenamed: () => void;
  renamedGatewayName?: string;
}): ReactElement | null {
  const intl = useIntl();

  if (!deletedGatewayName && !renamedGatewayName) {
    return null;
  }

  return (
    <AlertGroup
      aria-label={intl.formatMessage(messages.notifications)}
      isLiveRegion
      isToast
    >
      {renamedGatewayName ? (
        <Alert
          actionClose={
            <AlertActionCloseButton
              aria-label={intl.formatMessage(messages.close)}
              onClose={onDismissRenamed}
            />
          }
          onTimeout={onDismissRenamed}
          timeout={8000}
          title={intl.formatMessage(messages.gatewayRenamed, {
            gatewayName: renamedGatewayName,
          })}
          variant="success"
        />
      ) : null}
      {deletedGatewayName ? (
        <Alert
          actionClose={
            <AlertActionCloseButton
              aria-label={intl.formatMessage(messages.close)}
              onClose={() => {
                onDismissDeleted?.();
              }}
            />
          }
          onTimeout={() => {
            onDismissDeleted?.();
          }}
          timeout={8000}
          title={intl.formatMessage(messages.gatewayDeleted, {
            gatewayName: deletedGatewayName,
          })}
          variant="success"
        >
          {/* The body says that teardown continues in the background
              (WEB-GLIS-32). */}
          {intl.formatMessage(messages.gatewayDeletedBody)}
        </Alert>
      ) : null}
    </AlertGroup>
  );
}
