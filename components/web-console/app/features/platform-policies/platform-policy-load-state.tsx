import { gatewayMessages } from "@openshift-online/hypershell-gateway-management-ui";
import {
  Button,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  PageSection,
  Spinner,
} from "@patternfly/react-core";
import { useIntl } from "react-intl";

import { platformPoliciesMessages as messages } from "./platform-policies-messages";
import { navigationLinkProps } from "./platform-policy-dialogs";

/**
 * The load state of one platform policy, chosen from the typed failure kind
 * that the adapter maps, never from the transport status or the error text.
 */
export type PlatformPolicyLoadStatus = "load-error" | "loading" | "not-found";

export interface PlatformPolicyLoadStateProps {
  listHref: string;
  onNavigate: (href: string) => void;
  /**
   * A Retry refetch after a failure is in flight: the load error stays on
   * screen with Retry disabled and showing progress (error-recovery).
   */
  isRetrying?: boolean;
  /** Refetches the policy. Offered only in the load error state. */
  onRetry: () => void;
  status: PlatformPolicyLoadStatus;
}

/**
 * The Loading, Not found, and Load error states of one platform policy,
 * shared by the policy detail view and the policy edit route so that both
 * routes say the same thing (WEB-PADM-04, WEB-PADM-17). Not found offers no
 * Retry; both failure states link back to the platform policies list.
 */
export function PlatformPolicyLoadState({
  isRetrying = false,
  listHref,
  onNavigate,
  onRetry,
  status,
}: PlatformPolicyLoadStateProps) {
  const intl = useIntl();

  if (status === "loading") {
    return (
      <PageSection hasBodyWrapper={false} isFilled>
        <Spinner aria-label={intl.formatMessage(messages.policyLoading)} />
      </PageSection>
    );
  }

  const isNotFound = status === "not-found";
  return (
    <PageSection hasBodyWrapper={false} isFilled>
      <EmptyState
        headingLevel="h1"
        titleText={intl.formatMessage(
          isNotFound ? messages.notFoundTitle : messages.policyLoadErrorTitle,
        )}
      >
        <EmptyStateBody>
          {intl.formatMessage(
            isNotFound ? messages.notFoundBody : messages.loadErrorBody,
          )}
        </EmptyStateBody>
        <EmptyStateFooter>
          <EmptyStateActions>
            {isNotFound ? null : (
              <Button
                isDisabled={isRetrying}
                onClick={onRetry}
                spinnerAriaValueText={intl.formatMessage(
                  gatewayMessages.retrying,
                )}
                variant="primary"
                {...(isRetrying ? { isLoading: true } : {})}
              >
                {intl.formatMessage(gatewayMessages.retry)}
              </Button>
            )}
            <Button
              component="a"
              variant="link"
              {...navigationLinkProps(listHref, onNavigate)}
            >
              {intl.formatMessage(messages.backToPolicies)}
            </Button>
          </EmptyStateActions>
        </EmptyStateFooter>
      </EmptyState>
    </PageSection>
  );
}
