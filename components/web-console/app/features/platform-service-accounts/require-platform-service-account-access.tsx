import {
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  EmptyStateVariant,
  PageSection,
  Spinner,
} from "@patternfly/react-core";
import { LockIcon } from "@patternfly/react-icons";
import { useIntl } from "react-intl";
import { Link } from "react-router";

import { platformServiceAccountsMessages as messages } from "./platform-service-accounts-messages";
import { usePlatformServiceAccountAccess } from "./use-platform-service-account-access";

/**
 * Renders platform service account routes only for a session that opens the
 * area; otherwise the permission gate's access-denied state replaces account
 * data and no account request is made (WEB-PSA-01, patterns/permission-gate).
 */
export function RequirePlatformServiceAccountAccess({
  children,
  gatewaysHref,
}: Readonly<{ children: React.ReactNode; gatewaysHref: string }>) {
  const intl = useIntl();
  const access = usePlatformServiceAccountAccess();

  if (access.isPending) {
    return (
      <PageSection hasBodyWrapper={false} isFilled>
        <Spinner
          aria-label={intl.formatMessage(messages.accessCheckingSession)}
        />
      </PageSection>
    );
  }
  if (!access.isAllowed) {
    return (
      <PageSection hasBodyWrapper={false} isFilled>
        <EmptyState
          headingLevel="h1"
          icon={LockIcon}
          titleText={intl.formatMessage(messages.accessDeniedTitle)}
          variant={EmptyStateVariant.full}
        >
          <EmptyStateBody>
            {intl.formatMessage(messages.accessDeniedBody)}
          </EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>
              <Link to={gatewaysHref}>
                {intl.formatMessage(messages.accessDeniedGatewaysLink)}
              </Link>
            </EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      </PageSection>
    );
  }
  return children;
}
