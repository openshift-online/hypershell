import {
  Button,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  EmptyStateVariant,
  PageSection,
} from "@patternfly/react-core";
import { ExclamationTriangleIcon } from "@patternfly/react-icons";
import { useIntl } from "react-intl";

import { messages } from "../../i18n/messages";

/**
 * Retryable state shown while the BFF session store is unavailable
 * (SEC-OIDC-16.03). The session is unknown rather than signed out, so this
 * never offers or starts a sign-in; recovery is a retry of `/auth/session`.
 */
export function SessionUnavailable({
  isRetrying,
  onRetry,
}: Readonly<{
  isRetrying: boolean;
  onRetry: () => void;
}>) {
  const intl = useIntl();

  return (
    <PageSection hasBodyWrapper={false} isFilled>
      <EmptyState
        headingLevel="h1"
        icon={ExclamationTriangleIcon}
        status="warning"
        titleText={intl.formatMessage(messages.sessionUnavailableTitle)}
        variant={EmptyStateVariant.full}
      >
        <EmptyStateBody>
          {intl.formatMessage(messages.sessionUnavailableBody)}
        </EmptyStateBody>
        <EmptyStateFooter>
          <EmptyStateActions>
            <Button
              isDisabled={isRetrying}
              isLoading={isRetrying}
              onClick={onRetry}
              variant="primary"
            >
              {intl.formatMessage(messages.sessionUnavailableRetry)}
            </Button>
          </EmptyStateActions>
        </EmptyStateFooter>
      </EmptyState>
    </PageSection>
  );
}
