import { Alert, Button, Content, Flex, FlexItem } from "@patternfly/react-core";
import { useId } from "react";
import { useIntl } from "react-intl";

import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import type {
  VerificationRequestStatus,
  VerifyNowMessage,
  VerifyNowState,
} from "./use-repository-registrations";

const messageVariants = {
  accepted: "success",
  closed: "info",
  denied: "warning",
  failed: "danger",
  "not-answered": "info",
  unavailable: "info",
} as const;

const messageText = {
  accepted: messages.verifyAccepted,
  closed: messages.verifyClosed,
  denied: messages.verifyDenied,
  failed: messages.verifyFailed,
  "not-answered": messages.verifyNotAnswered,
  unavailable: messages.verifyUnavailable,
} as const;

/**
 * The message of the control: after an accepted request, the success message
 * while the page waits for the answer, none once the answer is shown on the
 * page, and the not-answered message when the refetch limit passed without
 * an answer (WEB-REPO-07).
 */
function visibleMessage(
  message: VerifyNowMessage | undefined,
  request: VerificationRequestStatus | undefined,
): keyof typeof messageText | undefined {
  if (message !== "accepted") {
    return message;
  }
  switch (request?.status) {
    case "answered":
      return undefined;
    case "unanswered":
      return "not-answered";
    default:
      return message;
  }
}

/**
 * The Verify now control (WEB-REPO-07). While a wait runs, the button stays
 * focusable (`isAriaDisabled`) and the countdown is its accessible
 * description; the live region announces only the start and the end of the
 * wait. The message region stays mounted so that a new message is announced,
 * also the not-answered message of an accepted request (WEB-REPO-07).
 */
export function RepositoryVerifyNow({
  request,
  verify,
}: Readonly<{
  request?: VerificationRequestStatus | undefined;
  verify: VerifyNowState;
}>) {
  const intl = useIntl();
  const message = visibleMessage(verify.message, request);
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
        {message === undefined ? null : (
          <Alert
            isInline
            isPlain
            title={intl.formatMessage(messageText[message])}
            variant={messageVariants[message]}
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
