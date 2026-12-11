import {
  Button,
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

import { permissionGateMessages as messages } from "./permission-gate-messages";

/**
 * The resolved access decision of a route permission gate (WEB-AUTH-05). Only
 * `allowed` renders the route content; every other state replaces it.
 */
export type PermissionGateDecision =
  | { readonly state: "checking" }
  | {
      readonly state: "failed";
      /** The failed request is being repeated. */
      readonly isRetrying: boolean;
      /** Repeats the failed session request or access check. */
      readonly onRetry: () => void;
    }
  | {
      readonly state: "signed-out";
      /** BFF login that returns the user to the current path and query. */
      readonly signInHref: string;
    }
  | { readonly state: "no-role" }
  | { readonly state: "allowed" };

export type PermissionGateState = PermissionGateDecision["state"];

/** The localized values a route supplies to the shared gate (WEB-AUTH-05). */
export interface PermissionGateContent {
  /** Name of the protected area, for example "the Reliability dashboard". */
  readonly area: string;
  /** Who can open the area, shown to a signed-out user. */
  readonly signedOutBody: string;
  /**
   * Who can open the area and how to get access, shown to a signed-in user
   * without the role. A route open to every signed-in user has none.
   */
  readonly noRoleBody?: string;
  /** Optional next-action link in the No role state. */
  readonly nextAction?: {
    readonly href: string;
    readonly label: string;
  };
}

/**
 * Shared route permission gate presentation (`patterns/permission-gate.md`).
 * It fails closed: the route content renders only for an `allowed` decision,
 * so a pending, failed, or refused decision never mounts the content or starts
 * its data requests. Every other state is a full-size empty state with an h1
 * inside a filled page section.
 */
export function PermissionGate({
  children,
  content,
  decision,
}: Readonly<{
  children: React.ReactNode;
  content: PermissionGateContent;
  decision: PermissionGateDecision;
}>): React.ReactNode {
  const intl = useIntl();
  const { area } = content;

  switch (decision.state) {
    case "allowed":
      return children;
    case "checking": {
      const checking = intl.formatMessage(messages.checking, { area });
      return (
        <PageSection hasBodyWrapper={false} isFilled>
          <EmptyState
            headingLevel="h1"
            titleText={checking}
            variant={EmptyStateVariant.full}
          >
            <EmptyStateBody>
              <Spinner aria-label={checking} size="xl" />
            </EmptyStateBody>
          </EmptyState>
        </PageSection>
      );
    }
    case "failed":
      return (
        <PageSection hasBodyWrapper={false} isFilled>
          <EmptyState
            headingLevel="h1"
            titleText={intl.formatMessage(messages.failedTitle)}
            variant={EmptyStateVariant.full}
          >
            <EmptyStateBody>
              {intl.formatMessage(messages.failedBody, { area })}
            </EmptyStateBody>
            <EmptyStateFooter>
              <EmptyStateActions>
                <Button
                  isDisabled={decision.isRetrying}
                  isLoading={decision.isRetrying}
                  onClick={decision.onRetry}
                  variant="primary"
                >
                  {intl.formatMessage(messages.tryAgain)}
                </Button>
              </EmptyStateActions>
            </EmptyStateFooter>
          </EmptyState>
        </PageSection>
      );
    case "signed-out":
      return (
        <PageSection hasBodyWrapper={false} isFilled>
          <EmptyState
            headingLevel="h1"
            titleText={intl.formatMessage(messages.signedOutTitle, { area })}
            variant={EmptyStateVariant.full}
          >
            <EmptyStateBody>{content.signedOutBody}</EmptyStateBody>
            <EmptyStateFooter>
              <EmptyStateActions>
                <Button
                  component="a"
                  href={decision.signInHref}
                  variant="primary"
                >
                  {intl.formatMessage(messages.logIn)}
                </Button>
              </EmptyStateActions>
            </EmptyStateFooter>
          </EmptyState>
        </PageSection>
      );
    case "no-role":
      return (
        <PageSection hasBodyWrapper={false} isFilled>
          <EmptyState
            headingLevel="h1"
            icon={LockIcon}
            titleText={intl.formatMessage(messages.noRoleTitle, { area })}
            variant={EmptyStateVariant.full}
          >
            {content.noRoleBody === undefined ? null : (
              <EmptyStateBody>{content.noRoleBody}</EmptyStateBody>
            )}
            {content.nextAction === undefined ? null : (
              <EmptyStateFooter>
                <EmptyStateActions>
                  <Link to={content.nextAction.href}>
                    {content.nextAction.label}
                  </Link>
                </EmptyStateActions>
              </EmptyStateFooter>
            )}
          </EmptyState>
        </PageSection>
      );
  }
}
