import {
  Alert,
  AlertActionLink,
  Bullseye,
  Button,
  Spinner,
  Stack,
  StackItem,
} from "@patternfly/react-core";
import { useIntl } from "react-intl";

import { GatewayOperationError } from "../application/gateway-types";
import { useGatewayLink, useGatewayUi } from "../gateway-ui-provider";
import { messages } from "../messages";

/** The page whose gateway data is not available (WEB-GLIS-30). */
export type GatewayLoadPage = "detail" | "list";

/** The load state of the gateway list or a gateway record (WEB-GLIS-30). */
export type GatewayLoadStatus =
  "denied" | "loading" | "not-found" | "recoverable";

type GatewayLoadFailureStatus = Exclude<GatewayLoadStatus, "loading">;

/**
 * Chooses the state of a failed gateway request from the typed failure kind
 * that the adapter maps (WEB-GLIS-22), never from the transport status or the
 * error text. Not found is its own state on the detail page only; the list
 * page treats it as recoverable (WEB-GLIS-30).
 */
export function gatewayLoadFailureStatus(
  page: GatewayLoadPage,
  error: unknown,
): GatewayLoadFailureStatus {
  const kind = error instanceof GatewayOperationError ? error.kind : "unknown";
  if (kind === "denied") {
    return "denied";
  }
  if (kind === "not-found" && page === "detail") {
    return "not-found";
  }
  return "recoverable";
}

// Approved copy for each failed state (WEB-GLIS-30).
const failureCopy = {
  detail: {
    denied: {
      body: messages.gatewayViewDeniedBody,
      title: messages.gatewayDetailDenied,
    },
    "not-found": {
      body: messages.gatewayDetailNotFoundBody,
      title: messages.gatewayDetailNotFound,
    },
    recoverable: {
      body: messages.gatewayDetailLoadErrorBody,
      title: messages.gatewayDetailLoadError,
    },
  },
  list: {
    denied: {
      body: messages.gatewayViewDeniedBody,
      title: messages.gatewayListDenied,
    },
    // gatewayLoadFailureStatus never selects not found for the list page; it
    // falls back to the recoverable copy.
    "not-found": {
      body: messages.gatewayListLoadErrorBody,
      title: messages.gatewayListLoadError,
    },
    recoverable: {
      body: messages.gatewayListLoadErrorBody,
      title: messages.gatewayListLoadError,
    },
  },
};

interface GatewayLoadStateProps {
  /** Whether a Retry refetch is in flight; Retry is disabled and shows
   * progress until it settles. */
  isRetrying?: boolean;
  /** Repeats the failed request. Offered only in the recoverable state. */
  onRetry?: () => unknown;
  page: GatewayLoadPage;
  status: GatewayLoadStatus;
}

/**
 * The shared gateway list and detail load state (WEB-GLIS-30): a labelled
 * spinner while loading, otherwise an inline danger alert that does not take
 * focus. Only the recoverable state offers Retry. The detail page also links
 * back to the gateway list, because the gateway name is unknown.
 */
export function GatewayLoadState({
  isRetrying = false,
  onRetry,
  page,
  status,
}: GatewayLoadStateProps) {
  const intl = useIntl();
  const { navigation } = useGatewayUi();
  const collectionLink = useGatewayLink(navigation.collectionHref);

  if (status === "loading") {
    return (
      <Bullseye>
        <Spinner
          aria-label={intl.formatMessage(
            page === "list"
              ? messages.loadingGateways
              : messages.loadingGateway,
          )}
          size="xl"
        />
      </Bullseye>
    );
  }

  const copy = failureCopy[page][status];
  const alert = (
    <Alert
      actionLinks={
        status === "recoverable" && onRetry ? (
          <AlertActionLink
            isDisabled={isRetrying}
            onClick={() => {
              onRetry();
            }}
            spinnerAriaValueText={intl.formatMessage(messages.retrying)}
            {...(isRetrying ? { isLoading: true } : {})}
          >
            {intl.formatMessage(messages.retry)}
          </AlertActionLink>
        ) : undefined
      }
      isInline
      role="alert"
      title={intl.formatMessage(copy.title)}
      variant="danger"
    >
      {intl.formatMessage(copy.body)}
    </Alert>
  );

  if (page === "list") {
    return alert;
  }

  return (
    <Stack hasGutter>
      <StackItem>{alert}</StackItem>
      <StackItem>
        <Button component="a" isInline variant="link" {...collectionLink}>
          {intl.formatMessage(messages.goToGateways)}
        </Button>
      </StackItem>
    </Stack>
  );
}
