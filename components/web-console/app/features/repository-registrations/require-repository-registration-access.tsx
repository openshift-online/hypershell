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

import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import { useRepositoryRegistrationAccess } from "./use-repository-registration-access";

/** The permission gate's access-denied state (patterns/permission-gate). */
export function RepositoryRegistrationAccessDenied({
  gatewaysHref,
}: Readonly<{ gatewaysHref: string }>) {
  const intl = useIntl();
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

/**
 * Renders repository registration routes only for a session that opens the
 * area; otherwise the access-denied state replaces registration data and no
 * registration request is made (WEB-REPO-01).
 */
export function RequireRepositoryRegistrationAccess({
  children,
  gatewaysHref,
}: Readonly<{ children: React.ReactNode; gatewaysHref: string }>) {
  const intl = useIntl();
  const access = useRepositoryRegistrationAccess();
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
    return <RepositoryRegistrationAccessDenied gatewaysHref={gatewaysHref} />;
  }
  return children;
}
