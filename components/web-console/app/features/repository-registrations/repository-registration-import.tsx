import { GatewayStatus } from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  Content,
  Label,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { useEffect, useRef } from "react";
import { useIntl, type IntlShape, type MessageDescriptor } from "react-intl";
import { Link, useLocation } from "react-router";

import {
  parseRepositoryImportStatus,
  repositoryImportStatusSeverity,
  type RecognizedRepositoryImportProblem,
  type RepositoryImportProblem,
  type RepositoryImportReasonKey,
} from "../../application/repository-registrations/repository-import-status";
import type { RepositoryRegistration } from "../../application/repository-registrations/repository-registration-types";
import { repositoryImportMessages as messages } from "./repository-registration-import-messages";
import { repositoryRegistrationMessages as registrationMessages } from "./repository-registration-messages";
import styles from "./repository-registration-import.module.css";

/** The element ID of the Import section heading (WEB-REPO-17, WEB-REPO-18). */
export const REPOSITORY_IMPORT_SECTION_ID = "import";

type KnownImportReasonKey = Exclude<RepositoryImportReasonKey, "unknown">;
type ReasonText = readonly [MessageDescriptor, MessageDescriptor];

/**
 * The one mapping from an import reason to its short label and explanation
 * (WEB-REPO-17, "Reasons"). An unknown reason shows its raw value as its label.
 */
const reasonText: Readonly<Record<KnownImportReasonKey, ReasonText>> = {
  event_not_allowed: [
    messages.reasonEventNotAllowedLabel,
    messages.reasonEventNotAllowedExplanation,
  ],
  field_not_supported_by_provider: [
    messages.reasonFieldNotSupportedByProviderLabel,
    messages.reasonFieldNotSupportedByProviderExplanation,
  ],
  foreign_repository: [
    messages.reasonForeignRepositoryLabel,
    messages.reasonForeignRepositoryExplanation,
  ],
  import_error_call: [
    messages.reasonImportErrorLabel,
    messages.reasonImportErrorCallExplanation,
  ],
  import_error_content: [
    messages.reasonImportErrorLabel,
    messages.reasonImportErrorContentExplanation,
  ],
  invalid_content: [
    messages.reasonInvalidContentLabel,
    messages.reasonInvalidContentExplanation,
  ],
  invalid_manifest: [
    messages.reasonInvalidManifestLabel,
    messages.reasonInvalidManifestExplanation,
  ],
  invalid_owner: [
    messages.reasonInvalidOwnerLabel,
    messages.reasonInvalidOwnerExplanation,
  ],
  name_taken: [
    messages.reasonNameTakenLabel,
    messages.reasonNameTakenExplanation,
  ],
  not_default_branch_root: [
    messages.reasonNotDefaultBranchRootLabel,
    messages.reasonNotDefaultBranchRootExplanation,
  ],
  prune_refused: [
    messages.reasonPruneRefusedLabel,
    messages.reasonPruneRefusedExplanation,
  ],
  repository_not_verified: [
    messages.reasonRepositoryNotVerifiedLabel,
    messages.reasonRepositoryNotVerifiedExplanation,
  ],
};

function reasonLabel(
  intl: IntlShape,
  problem: RecognizedRepositoryImportProblem,
): string {
  return problem.reasonKey === "unknown"
    ? problem.reason
    : intl.formatMessage(reasonText[problem.reasonKey][0]);
}

function reasonExplanation(
  intl: IntlShape,
  problem: RecognizedRepositoryImportProblem,
): string {
  return problem.reasonKey === "unknown"
    ? intl.formatMessage(messages.reasonUnknownExplanation)
    : intl.formatMessage(reasonText[problem.reasonKey][1]);
}

/** One import problem as an inline alert with no close action. */
function RepositoryImportProblemAlert({
  problem,
}: Readonly<{ problem: RepositoryImportProblem }>) {
  const intl = useIntl();
  if (!problem.recognized) {
    return (
      <Alert
        className={styles.problem}
        component="h3"
        isInline
        title={intl.formatMessage(messages.unrecognizedTitle)}
        variant={problem.severity}
      >
        <p>{problem.line}</p>
      </Alert>
    );
  }
  return (
    <Alert
      className={styles.problem}
      component="h3"
      isInline
      title={intl.formatMessage(messages.problemTitle, {
        reason: reasonLabel(intl, problem),
        subject: problem.name ?? problem.kind,
      })}
      variant={problem.severity}
    >
      <Stack hasGutter>
        <StackItem>
          <Label isCompact>{problem.reason}</Label>
        </StackItem>
        <StackItem>
          <p>{reasonExplanation(intl, problem)}</p>
        </StackItem>
        <StackItem>
          <p>{problem.detail}</p>
        </StackItem>
      </Stack>
    </Alert>
  );
}

/**
 * The text before the alerts (WEB-REPO-17, "Presentation"), or none when the
 * registration may import, or may not be known to, and has problems.
 */
function RepositoryImportSummary({
  hasProblems,
  importAllowed,
}: Readonly<{ hasProblems: boolean; importAllowed: boolean | undefined }>) {
  const intl = useIntl();
  if (importAllowed === false) {
    return (
      <StackItem>
        <Content component="p">{intl.formatMessage(messages.refused)}</Content>
      </StackItem>
    );
  }
  if (hasProblems) {
    return null;
  }
  if (importAllowed === true) {
    return (
      <StackItem>
        <Content component="p">
          {intl.formatMessage(messages.noProblem)}
        </Content>
      </StackItem>
    );
  }
  return (
    <StackItem>
      <Stack>
        <StackItem>
          <GatewayStatus
            appearance="unknown"
            label={intl.formatMessage(messages.unknownStatus)}
            status="unknown"
          />
        </StackItem>
        <StackItem>
          <Content component="p">
            {intl.formatMessage(messages.unknownText)}
          </Content>
        </StackItem>
      </Stack>
    </StackItem>
  );
}

/**
 * The Import section of the detail page (WEB-REPO-17). It reads the import
 * status of the detail query and makes no other request. When the page opens
 * with `#import`, it scrolls the section into view and focuses its heading
 * once, after the registration first renders; a refetch does not move focus.
 */
export function RepositoryImportSection({
  repository,
}: Readonly<{ repository: RepositoryRegistration }>) {
  const intl = useIntl();
  const { hash } = useLocation();
  const openedWithFragment = useRef(
    hash === `#${REPOSITORY_IMPORT_SECTION_ID}`,
  );
  useEffect(() => {
    if (!openedWithFragment.current) {
      return;
    }
    // After the route change moves focus to the page heading (WEB-REPO-10).
    // Focus scrolls the heading into view.
    const timer = window.setTimeout(() => {
      openedWithFragment.current = false;
      document.getElementById(REPOSITORY_IMPORT_SECTION_ID)?.focus();
    }, 0);
    return () => {
      window.clearTimeout(timer);
    };
  }, []);
  const problems = parseRepositoryImportStatus(repository.importStatus);
  return (
    <Stack hasGutter>
      <StackItem>
        <Title
          headingLevel="h2"
          id={REPOSITORY_IMPORT_SECTION_ID}
          size="xl"
          tabIndex={-1}
        >
          {intl.formatMessage(messages.sectionTitle)}
        </Title>
      </StackItem>
      <RepositoryImportSummary
        hasProblems={problems.length > 0}
        importAllowed={repository.importAllowed}
      />
      {problems.map((problem, index) => (
        // A line has no identity other than its position in the value.
        <StackItem key={`${String(index)}:${problem.line}`}>
          <RepositoryImportProblemAlert problem={problem} />
        </StackItem>
      ))}
    </Stack>
  );
}

/**
 * The Import problems cell of a collection row (WEB-REPO-18): the number of
 * lines of the import status, with the highest severity, as a link to the
 * Import section of the detail page.
 */
export function RepositoryImportProblemsCell({
  detailHref,
  repository,
}: Readonly<{ detailHref: string; repository: RepositoryRegistration }>) {
  const intl = useIntl();
  const problems = parseRepositoryImportStatus(repository.importStatus);
  const severity = repositoryImportStatusSeverity(problems);
  if (severity === undefined) {
    return <>{intl.formatMessage(registrationMessages.noneValue)}</>;
  }
  const count = problems.length;
  return (
    <Link
      aria-label={intl.formatMessage(messages.problemCountLink, {
        count,
        name: repository.name,
      })}
      to={`${detailHref}#${REPOSITORY_IMPORT_SECTION_ID}`}
    >
      <GatewayStatus
        appearance={severity}
        label={intl.formatMessage(messages.problemCount, { count })}
        status={severity}
      />
    </Link>
  );
}
