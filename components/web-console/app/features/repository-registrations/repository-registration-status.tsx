import {
  GatewayStatus,
  type GatewayStatusAppearance,
} from "@openshift-online/hypershell-gateway-management-ui";
import { useIntl, type IntlShape, type MessageDescriptor } from "react-intl";

import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";

/**
 * The one mapping from `verification_state` to status appearance
 * (WEB-REPO-05). No state uses `danger`: a state that is not Verified is a
 * step of the registration, not a failure.
 */
export function repositoryVerificationStateAppearance(
  state: string,
): GatewayStatusAppearance {
  switch (state) {
    case "Pending":
      return "pending";
    case "Verified":
      return "success";
    case "Unverified":
      return "warning";
    case "Superseded":
    case "Expired":
      return "inactive";
    default:
      return "unknown";
  }
}

const stateLabels: Readonly<Record<string, MessageDescriptor>> = {
  Expired: messages.stateExpired,
  Pending: messages.statePending,
  Superseded: messages.stateSuperseded,
  Unverified: messages.stateUnverified,
  Verified: messages.stateVerified,
};

/** The localized state label; an unknown state shows its raw value. */
export function repositoryVerificationStateLabel(
  intl: IntlShape,
  state: string,
): string {
  const descriptor = stateLabels[state];
  if (descriptor !== undefined) {
    return intl.formatMessage(descriptor);
  }
  return state === "" ? intl.formatMessage(messages.stateUnknown) : state;
}

/** Icon with adjacent visible text (WEB-REPO-05). */
export function RepositoryVerificationState({ state }: { state: string }) {
  const intl = useIntl();
  return (
    <GatewayStatus
      appearance={repositoryVerificationStateAppearance(state)}
      label={repositoryVerificationStateLabel(intl, state)}
      status={state === "" ? "unknown" : state}
    />
  );
}

const reasonText: Readonly<
  Record<string, readonly [MessageDescriptor, MessageDescriptor]>
> = {
  AwaitingProof: [
    messages.reasonAwaitingProofLabel,
    messages.reasonAwaitingProofExplanation,
  ],
  InvalidRegistrationFile: [
    messages.reasonInvalidRegistrationFileLabel,
    messages.reasonInvalidRegistrationFileExplanation,
  ],
  NoValidOwner: [
    messages.reasonNoValidOwnerLabel,
    messages.reasonNoValidOwnerExplanation,
  ],
  PendingExpired: [
    messages.reasonPendingExpiredLabel,
    messages.reasonPendingExpiredExplanation,
  ],
  RegistrationEntryMismatch: [
    messages.reasonRegistrationEntryMismatchLabel,
    messages.reasonRegistrationEntryMismatchExplanation,
  ],
  RegistrationFileMissing: [
    messages.reasonRegistrationFileMissingLabel,
    messages.reasonRegistrationFileMissingExplanation,
  ],
  RepositoryAlreadyVerified: [
    messages.reasonRepositoryAlreadyVerifiedLabel,
    messages.reasonRepositoryAlreadyVerifiedExplanation,
  ],
  RepositoryHostNotSupported: [
    messages.reasonRepositoryHostNotSupportedLabel,
    messages.reasonRepositoryHostNotSupportedExplanation,
  ],
  RepositoryNotFound: [
    messages.reasonRepositoryNotFoundLabel,
    messages.reasonRepositoryNotFoundExplanation,
  ],
  RepositoryNotPublic: [
    messages.reasonRepositoryNotPublicLabel,
    messages.reasonRepositoryNotPublicExplanation,
  ],
  RepositoryOwnerChanged: [
    messages.reasonRepositoryOwnerChangedLabel,
    messages.reasonRepositoryOwnerChangedExplanation,
  ],
  RepositoryUrlNotCanonical: [
    messages.reasonRepositoryUrlNotCanonicalLabel,
    messages.reasonRepositoryUrlNotCanonicalExplanation,
  ],
  Verified: [messages.reasonVerifiedLabel, messages.reasonVerifiedExplanation],
};

/** The localized short label; an unknown reason shows its raw value. */
export function repositoryVerificationReasonLabel(
  intl: IntlShape,
  reason: string,
): string {
  const text = reasonText[reason];
  if (text !== undefined) {
    return intl.formatMessage(text[0]);
  }
  return reason === "" ? intl.formatMessage(messages.reasonNoneLabel) : reason;
}

/** The one-sentence explanation of a reason (WEB-REPO-05). */
export function repositoryVerificationReasonExplanation(
  intl: IntlShape,
  reason: string,
): string {
  const text = reasonText[reason];
  return text === undefined
    ? intl.formatMessage(messages.reasonUnknownExplanation)
    : intl.formatMessage(text[1]);
}

const lastCheckText: Readonly<
  Record<string, readonly [MessageDescriptor, MessageDescriptor]>
> = {
  ForgeCredentialRejected: [
    messages.lastCheckForgeCredentialRejectedLabel,
    messages.lastCheckForgeCredentialRejectedExplanation,
  ],
  ForgeUnavailable: [
    messages.lastCheckForgeUnavailableLabel,
    messages.lastCheckForgeUnavailableExplanation,
  ],
  Observed: [
    messages.lastCheckObservedLabel,
    messages.lastCheckObservedExplanation,
  ],
};

/** Own keys only, so that a raw value such as `constructor` stays unknown. */
function lastCheckTextFor(reason: string) {
  return Object.hasOwn(lastCheckText, reason)
    ? lastCheckText[reason]
    : undefined;
}

/**
 * The localized short label of a `last_check_reason` (WEB-REPO-05); an
 * unknown reason shows its raw value and is never labeled as a read.
 */
export function repositoryLastCheckReasonLabel(
  intl: IntlShape,
  reason: string,
): string {
  const text = lastCheckTextFor(reason);
  if (text !== undefined) {
    return intl.formatMessage(text[0]);
  }
  return reason === ""
    ? intl.formatMessage(messages.lastCheckNoneLabel)
    : reason;
}

/** The one-sentence explanation of a `last_check_reason` (WEB-REPO-05). */
export function repositoryLastCheckReasonExplanation(
  intl: IntlShape,
  reason: string,
): string {
  const text = lastCheckTextFor(reason);
  return text === undefined
    ? intl.formatMessage(messages.lastCheckUnknownExplanation)
    : intl.formatMessage(text[1]);
}
