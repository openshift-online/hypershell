import { Alert, Button, Content, Flex, FlexItem } from "@patternfly/react-core";
import { useId } from "react";
import { useIntl } from "react-intl";

import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import type { VerifyNowState } from "./use-repository-registrations";

const messageVariants = {
  accepted: "success",
  closed: "info",
  denied: "warning",
  failed: "danger",
  unavailable: "info",
} as const;

const messageText = {
  accepted: messages.verifyAccepted,
  closed: messages.verifyClosed,
  denied: messages.verifyDenied,
  failed: messages.verifyFailed,
  unavailable: messages.verifyUnavailable,
} as const;

/**
 * The Verify now control (WEB-REPO-07). While a wait runs, the button stays
 * focusable (`isAriaDisabled`) and the countdown is its accessible
 * description; the live region announces only the start and the end of the
 * wait. The message region stays mounted so that a new message is announced.
 */
export function RepositoryVerifyNow({ verify }: { verify: VerifyNowState }) {
  const intl = useIntl();
  const waitId = useId();
  const isWaiting = verify.waitSeconds > 0;
  let announcement = "";
  if (verify.announcement === "wait-started" && isWaiting) {
    announcement = intl.formatMessage(messages.verifyWaitStarted, {
      seconds: verify.waitStartSeconds,
    });
  } else if (verify.announcement === "available" && !isWaiting) {
    announcement = intl.formatMessage(messages.verifyAvailable);
  }
  return (
    <Flex direction={{ default: "column" }} gap={{ default: "gapSm" }}>
      <FlexItem aria-live="polite">
        {verify.message === undefined ? null : (
          <Alert
            isInline
            isPlain
            title={intl.formatMessage(messageText[verify.message])}
            variant={messageVariants[verify.message]}
          />
        )}
      </FlexItem>
      <FlexItem>
        <Flex
          alignItems={{ default: "alignItemsCenter" }}
          direction={{ default: "column", md: "row" }}
          gap={{ default: "gapMd" }}
        >
          <FlexItem>
            <Button
              {...(isWaiting ? { "aria-describedby": waitId } : {})}
              isAriaDisabled={isWaiting || verify.isPending}
              isLoading={verify.isPending}
              onClick={verify.request}
              variant="secondary"
            >
              {intl.formatMessage(messages.verifyNow)}
            </Button>
          </FlexItem>
          {isWaiting ? (
            <FlexItem>
              <span id={waitId}>
                {intl.formatMessage(messages.verifyWait, {
                  seconds: verify.waitSeconds,
                })}
              </span>
            </FlexItem>
          ) : null}
        </Flex>
      </FlexItem>
      <FlexItem>
        <Content component="small">
          {intl.formatMessage(messages.verifyHourNote)}
        </Content>
      </FlexItem>
      <div aria-live="polite" className="pf-v6-screen-reader" role="status">
        {announcement}
      </div>
    </Flex>
  );
}
