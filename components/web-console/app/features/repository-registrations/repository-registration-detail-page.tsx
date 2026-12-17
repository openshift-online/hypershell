import {
  formatDateTime,
  GatewayStatus,
  ResourceRefreshButton,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Button,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  EmptyStateVariant,
  Flex,
  FlexItem,
  List,
  ListItem,
  PageSection,
  Skeleton,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { useId, useRef, useState } from "react";
import { useIntl, type IntlShape, type MessageDescriptor } from "react-intl";
import { Link, useNavigate } from "react-router";

import {
  buildRegistrationGuidance,
  canRequestVerification,
} from "../../application/repository-registrations/registration-guidance";
import {
  isFailedRepositoryCheck,
  type AcceptedRepositoryVerification,
  type RepositoryDeleteEntryPoint,
  type RepositoryRegistration,
} from "../../application/repository-registrations/repository-registration-types";
import {
  RepositoryRegistrationDeleteModal,
  type RepositoryDeleteCloseReason,
} from "./repository-registration-delete-modal";
import { repositoryRegistrationError } from "./repository-registration-errors";
import {
  ExternalLink,
  isHttpsUrl,
  RepositoryPullRequestStatus,
  RepositoryRegistrationGuidance,
} from "./repository-registration-guidance";
import { RepositoryImportSection } from "./repository-registration-import";
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import {
  repositoryLastCheckReasonExplanation,
  repositoryLastCheckReasonLabel,
  repositoryVerificationReasonExplanation,
  repositoryVerificationReasonLabel,
  RepositoryVerificationState,
} from "./repository-registration-status";
import type {
  RepositoryRegistrationToast,
  RepositoryRegistrationToastNavigationState,
} from "./repository-registration-toasts";
import { RepositoryVerifyNow } from "./repository-registration-verify-now";
import { RepositoryRegistrationAccessDenied } from "./require-repository-registration-access";
import {
  useRepositoryDeleteRule,
  useRepositoryRegistrationAccess,
} from "./use-repository-registration-access";
import {
  useRepositoryRegistration,
  useVerifyNow,
  type VerificationRequestStatus,
} from "./use-repository-registrations";

export interface RepositoryRegistrationDetailPageProps {
  collectionHref: string;
  gatewaysHref: string;
  repositoryId: string;
}

const blockMeanings: Readonly<Record<string, MessageDescriptor>> = {
  repository_host_not_supported: messages.blockRepositoryHostNotSupported,
  repository_not_public: messages.blockRepositoryNotPublic,
  repository_not_verified: messages.blockRepositoryNotVerified,
  repository_pending_limit: messages.blockRepositoryPendingLimit,
  repository_url_not_canonical: messages.blockRepositoryUrlNotCanonical,
};

/**
 * A localized date and time with the time zone (WEB-I18N-01). A missing value
 * is `undefined`, so the caller shows the fallback of its field; an invalid
 * value is the localized Unknown value, never the raw API string.
 */
function formatTime(intl: IntlShape, value: string | undefined) {
  return value === undefined || value === ""
    ? undefined
    : formatDateTime(intl, value);
}

/** The one mode and state alert above the Verification section (WEB-REPO-06). */
export function RepositoryModeAlert({
  repository,
}: Readonly<{ repository: RepositoryRegistration }>) {
  const intl = useIntl();
  const state = repository.verificationState;
  if (state === "Superseded" || state === "Expired") {
    const superseded = state === "Superseded";
    return (
      <Alert
        isInline
        title={intl.formatMessage(
          superseded
            ? messages.closedSupersededTitle
            : messages.closedExpiredTitle,
        )}
        variant="info"
      >
        {intl.formatMessage(
          superseded
            ? messages.closedSupersededBody
            : messages.closedExpiredBody,
        )}
      </Alert>
    );
  }
  if (state === "Verified") {
    return null;
  }
  if (repository.verificationMode === "observe") {
    const blocks = repository.enforceWouldBlock;
    return (
      <Alert
        isInline
        title={intl.formatMessage(messages.observeTitle)}
        variant="info"
      >
        {blocks.length === 0 ? (
          intl.formatMessage(messages.observeNothing)
        ) : (
          <>
            <Content component="p">
              {intl.formatMessage(messages.observeBody)}
            </Content>
            <List>
              {blocks.map((value) => {
                const meaning = blockMeanings[value];
                return (
                  <ListItem key={value}>
                    {meaning === undefined
                      ? value
                      : intl.formatMessage(meaning)}
                  </ListItem>
                );
              })}
            </List>
          </>
        )}
      </Alert>
    );
  }
  if (
    repository.verificationMode === "enforce" &&
    (state === "Pending" || state === "Unverified")
  ) {
    const expires =
      state === "Pending"
        ? formatTime(intl, repository.pendingExpiresAt)
        : undefined;
    return (
      <Alert
        isInline
        title={intl.formatMessage(messages.enforceTitle)}
        variant="warning"
      >
        <Content component="p">
          {intl.formatMessage(messages.enforceBody)}
        </Content>
        {expires === undefined ? null : (
          <Content component="p">
            {intl.formatMessage(messages.enforceExpires, { time: expires })}
          </Content>
        )}
      </Alert>
    );
  }
  return null;
}

function importText(intl: IntlShape, repository: RepositoryRegistration) {
  if (repository.importAllowed === undefined) {
    return intl.formatMessage(messages.unknownValue);
  }
  if (!repository.importAllowed) {
    return intl.formatMessage(messages.importBlocked);
  }
  switch (repository.importSource) {
    case "verified_commit":
      return intl.formatMessage(messages.importVerifiedCommit);
    case "legacy":
      return intl.formatMessage(messages.importLegacy);
    case "none":
      return intl.formatMessage(messages.importNone);
    default:
      return intl.formatMessage(messages.unknownValue);
  }
}

/** The Details description list (WEB-REPO-04). No value is ever blank. */
export function RepositoryRegistrationDetails({
  repository,
}: Readonly<{ repository: RepositoryRegistration }>) {
  const intl = useIntl();
  const commitId = useId();
  const unknown = intl.formatMessage(messages.unknownValue);
  const none = intl.formatMessage(messages.noneValue);
  const showExpires =
    repository.verificationState === "Pending" &&
    repository.verificationMode === "enforce";
  const sha = repository.verifiedCommitSha;
  const lastCheckTime = formatTime(intl, repository.lastCheckedAt);
  return (
    <DescriptionList isHorizontal>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldRepositoryUrl)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {isHttpsUrl(repository.url) ? (
            <ExternalLink
              ariaLabel={intl.formatMessage(messages.externalLinkName, {
                label: repository.url,
              })}
              href={repository.url}
            >
              {repository.url}
            </ExternalLink>
          ) : (
            repository.url || unknown
          )}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldForgeRepository)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {repository.forgeFullName ||
            intl.formatMessage(messages.forgeRepositoryUnread)}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldDefaultBranch)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {repository.forgeDefaultBranch || unknown}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldProvider)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {repository.provider || unknown}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldRegistrant)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {repository.registrant || intl.formatMessage(messages.registrantNone)}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldOwners)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {repository.owners.length === 0 ? (
            intl.formatMessage(messages.ownersFromFile)
          ) : (
            <List isPlain>
              {repository.owners.map((owner, index) => (
                <ListItem key={`${owner}-${String(index)}`}>{owner}</ListItem>
              ))}
            </List>
          )}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldCreated)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {formatTime(intl, repository.createdAt) ?? unknown}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldVerified)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {formatTime(intl, repository.verifiedAt) ??
            intl.formatMessage(messages.neverValue)}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldVerifiedCommit)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {sha === "" ? (
            none
          ) : (
            <>
              <code aria-describedby={commitId}>{sha.slice(0, 12)}</code>
              <span className="pf-v6-screen-reader" id={commitId}>
                {intl.formatMessage(messages.verifiedCommitDescription, {
                  sha,
                })}
              </span>
            </>
          )}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldImport)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {importText(intl, repository)}
        </DescriptionListDescription>
      </DescriptionListGroup>
      {showExpires ? (
        <DescriptionListGroup>
          <DescriptionListTerm>
            {intl.formatMessage(messages.fieldExpires)}
          </DescriptionListTerm>
          <DescriptionListDescription>
            {formatTime(intl, repository.pendingExpiresAt) ?? unknown}
          </DescriptionListDescription>
        </DescriptionListGroup>
      ) : null}
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.fieldLastRequest)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {formatTime(intl, repository.verificationRequestedAt) ?? none}
        </DescriptionListDescription>
      </DescriptionListGroup>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.lastCheckTitle)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          {lastCheckTime === undefined
            ? intl.formatMessage(messages.lastCheckNotYet)
            : intl.formatMessage(messages.lastCheckDetailsValue, {
                label: repositoryLastCheckReasonLabel(
                  intl,
                  repository.lastCheckReason,
                ),
                time: lastCheckTime,
              })}
        </DescriptionListDescription>
      </DescriptionListGroup>
    </DescriptionList>
  );
}

/**
 * The reason as a short label and a one-sentence explanation (WEB-REPO-05).
 * Not shown for Closed, whose alert says everything, nor for Verified, whose
 * guidance text says the same (WEB-REPO-06).
 */
export function RepositoryVerificationReason({
  reason,
}: Readonly<{ reason: string }>) {
  const intl = useIntl();
  return (
    <DescriptionList isCompact isHorizontal>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.columnReason)}
        </DescriptionListTerm>
        <DescriptionListDescription>
          <Content component="p">
            {repositoryVerificationReasonLabel(intl, reason)}
          </Content>
          <Content component="small">
            {repositoryVerificationReasonExplanation(intl, reason)}
          </Content>
        </DescriptionListDescription>
      </DescriptionListGroup>
    </DescriptionList>
  );
}

/**
 * The last check at the top of the Verification section (WEB-REPO-06,
 * PLAT-DATA-45 "Last check"). A failed check uses the `warning` appearance in
 * both modes, never `danger`: it is a fault of the read, not a state of the
 * registration. `last_check_message` is rendered only as React text.
 */
export function RepositoryLastCheck({
  repository,
}: Readonly<{ repository: RepositoryRegistration }>) {
  const intl = useIntl();
  const reason = repository.lastCheckReason;
  const time = formatTime(intl, repository.lastCheckedAt);
  let content: React.ReactNode;
  if (time === undefined) {
    content = (
      <GatewayStatus
        appearance="pending"
        label={intl.formatMessage(messages.lastCheckNotYet)}
        status="pending"
      />
    );
  } else if (reason === "Observed") {
    content = (
      <Content component="p">
        {intl.formatMessage(messages.lastCheckObservedText, { time })}
      </Content>
    );
  } else {
    const failed = isFailedRepositoryCheck(reason);
    const message = repository.lastCheckMessage;
    content = (
      <Stack>
        <StackItem>
          <GatewayStatus
            appearance={failed ? "warning" : "unknown"}
            label={intl.formatMessage(messages.lastCheckStatus, {
              label: repositoryLastCheckReasonLabel(intl, reason),
              time,
            })}
            status={reason === "" ? "unknown" : reason}
          />
        </StackItem>
        <StackItem>
          <Content component="p">
            {repositoryLastCheckReasonExplanation(intl, reason)}
          </Content>
        </StackItem>
        {failed && message !== "" ? (
          <StackItem>
            <Content component="p">{message}</Content>
          </StackItem>
        ) : null}
        {failed ? (
          <StackItem>
            <Content component="small">
              {intl.formatMessage(messages.lastCheckRetry)}
            </Content>
          </StackItem>
        ) : null}
        {failed ? (
          <StackItem>
            <Content component="small">
              {intl.formatMessage(messages.lastCheckStateSource)}
            </Content>
          </StackItem>
        ) : null}
      </Stack>
    );
  }
  return (
    <DescriptionList isCompact isHorizontal>
      <DescriptionListGroup>
        <DescriptionListTerm>
          {intl.formatMessage(messages.lastCheckTitle)}
        </DescriptionListTerm>
        <DescriptionListDescription>{content}</DescriptionListDescription>
      </DescriptionListGroup>
    </DescriptionList>
  );
}

/**
 * Announces the answer to a verification request once (WEB-REPO-07). The
 * region stays mounted with the loaded page, so that the answer is announced
 * also when it removes Verify now, for example a Verified registration.
 */
function VerificationAnswerAnnouncement({
  request,
}: Readonly<{ request: VerificationRequestStatus | undefined }>) {
  const intl = useIntl();
  let text = "";
  if (request?.status === "answered") {
    const { kind, reason } = request.answer;
    switch (kind) {
      case "verified":
        text = intl.formatMessage(messages.verifyAnswerVerified);
        break;
      case "not-verified":
        text = intl.formatMessage(messages.verifyAnswerNotVerified, {
          reason: repositoryVerificationReasonLabel(intl, reason),
        });
        break;
      case "read-failed":
        text = intl.formatMessage(messages.verifyAnswerReadFailed, {
          reason: repositoryLastCheckReasonLabel(intl, reason),
        });
        break;
      case "unknown":
        text = intl.formatMessage(messages.verifyAnswerUnknown, {
          reason: repositoryLastCheckReasonLabel(intl, reason),
        });
        break;
    }
  }
  return (
    <div aria-live="polite" className="pf-v6-screen-reader">
      {text}
    </div>
  );
}

function DetailHeader({
  deleteAction = null,
  headingId,
  isRefreshing,
  name,
  onRefresh,
  state,
}: Readonly<{
  /** The delete button, after the refresh control (WEB-REPO-14). */
  deleteAction?: React.ReactNode;
  headingId?: string;
  isRefreshing: boolean;
  name: string;
  onRefresh: () => Promise<unknown>;
  state: string;
}>) {
  const intl = useIntl();
  return (
    <PageSection
      data-page-region="header"
      hasBodyWrapper={false}
      variant="default"
    >
      <Flex
        alignItems={{ default: "alignItemsFlexStart" }}
        justifyContent={{ default: "justifyContentSpaceBetween" }}
      >
        <FlexItem>
          <Flex
            alignItems={{ default: "alignItemsCenter" }}
            gap={{ default: "gapMd" }}
          >
            <FlexItem>
              <Title headingLevel="h1" id={headingId} size="2xl" tabIndex={-1}>
                {name}
              </Title>
            </FlexItem>
            <FlexItem>
              <RepositoryVerificationState state={state} />
            </FlexItem>
          </Flex>
        </FlexItem>
        <FlexItem>
          <Flex
            alignItems={{ default: "alignItemsCenter" }}
            gap={{ default: "gapSm" }}
          >
            <FlexItem>
              <ResourceRefreshButton
                ariaLabel={intl.formatMessage(messages.detailRefresh, {
                  name,
                })}
                isRefreshing={isRefreshing}
                onRefresh={onRefresh}
              />
            </FlexItem>
            {deleteAction === null ? null : <FlexItem>{deleteAction}</FlexItem>}
          </Flex>
        </FlexItem>
      </Flex>
    </PageSection>
  );
}

function LoadedDetailPage({
  collectionHref,
  deleteEntryPoint,
  isRefreshing,
  onDeleteEntryPointChange: setDeleteEntryPoint,
  onRefresh,
  onVerifyAccepted,
  refreshError,
  repository,
  request,
}: Readonly<{
  collectionHref: string;
  /** The entry point of the open delete confirmation; none when closed. */
  deleteEntryPoint: RepositoryDeleteEntryPoint | undefined;
  isRefreshing: boolean;
  onDeleteEntryPointChange: (
    entryPoint: RepositoryDeleteEntryPoint | undefined,
  ) => void;
  onRefresh: () => Promise<unknown>;
  onVerifyAccepted: (accepted: AcceptedRepositoryVerification) => void;
  refreshError: React.ReactNode;
  repository: RepositoryRegistration;
  request: VerificationRequestStatus | undefined;
}>) {
  const intl = useIntl();
  const access = useRepositoryRegistrationAccess();
  const verify = useVerifyNow(repository, onVerifyAccepted);
  const guidance = buildRegistrationGuidance(repository, access.username);
  const offersVerifyNow = canRequestVerification(repository, access);
  const verifyNow = offersVerifyNow ? (
    <RepositoryVerifyNow request={request} verify={verify} />
  ) : null;
  const pullRequest = repository.pullRequest;
  const showsReason =
    guidance.kind !== "closed" && guidance.kind !== "verified";
  const navigate = useNavigate();
  const mayDelete = useRepositoryDeleteRule()(repository);
  const headingId = useId();
  const openerRef = useRef<HTMLElement | null>(null);
  const openDelete = (
    entryPoint: RepositoryDeleteEntryPoint,
    opener: HTMLElement,
  ) => {
    openerRef.current = opener;
    setDeleteEntryPoint(entryPoint);
  };
  const closeDelete = (reason?: RepositoryDeleteCloseReason) => {
    // After a delete, the modal stays mounted until the route change unmounts
    // this page with it. The page's detail query observer then unsubscribes
    // before the modal forgets the deleted registration, so the page does not
    // read it again (WEB-REPO-08). The route change focuses the heading of the
    // collection page (WEB-REPO-10).
    if (reason === "deleted") {
      return;
    }
    setDeleteEntryPoint(undefined);
    // Focus returns to the opener; when it is gone, to the page heading
    // (WEB-REPO-10).
    window.setTimeout(() => {
      const opener = openerRef.current;
      if (opener?.isConnected) {
        opener.focus();
      } else {
        document.getElementById(headingId)?.focus();
      }
    }, 0);
  };
  // After `204` or `404`, the detail page moves to the collection page,
  // which shows the toast (WEB-REPO-16).
  const showDeletedOnCollection = (toast: RepositoryRegistrationToast) => {
    const state: RepositoryRegistrationToastNavigationState = {
      repositoryRegistrationToast: toast,
    };
    return navigate(collectionHref, { state });
  };
  const deleteButton = mayDelete ? (
    <Button
      isDanger
      onClick={(event) => {
        openDelete("detail", event.currentTarget);
      }}
      variant="secondary"
    >
      {intl.formatMessage(messages.deleteAction)}
    </Button>
  ) : null;
  const guidanceDeleteAction = mayDelete ? (
    <Button
      isInline
      onClick={(event) => {
        openDelete("guidance", event.currentTarget);
      }}
      variant="link"
    >
      {intl.formatMessage(messages.deleteGuidanceAction)}
    </Button>
  ) : null;
  const showsLastCheck =
    guidance.kind !== "closed" && guidance.kind !== "disabled";
  return (
    <>
      <DetailHeader
        deleteAction={deleteButton}
        headingId={headingId}
        isRefreshing={isRefreshing}
        name={repository.name}
        onRefresh={onRefresh}
        state={repository.verificationState}
      />
      <PageSection hasBodyWrapper={false} isFilled>
        <Stack hasGutter>
          {refreshError === null ? null : <StackItem>{refreshError}</StackItem>}
          <StackItem>
            <RepositoryModeAlert repository={repository} />
          </StackItem>
          <StackItem>
            <Title headingLevel="h2" size="xl">
              {intl.formatMessage(messages.verificationTitle)}
            </Title>
            <VerificationAnswerAnnouncement request={request} />
          </StackItem>
          {showsLastCheck ? (
            <StackItem>
              <RepositoryLastCheck repository={repository} />
            </StackItem>
          ) : null}
          {showsReason ? (
            <StackItem>
              <RepositoryVerificationReason
                reason={repository.verificationReason}
              />
            </StackItem>
          ) : null}
          {pullRequest === undefined ? null : (
            <StackItem>
              <RepositoryPullRequestStatus pullRequest={pullRequest} />
            </StackItem>
          )}
          <StackItem>
            {/* Keyed by registration: the expanded state of its sections
                belongs to one registration (WEB-REPO-06, "Alternatives"). */}
            <RepositoryRegistrationGuidance
              deleteAction={guidanceDeleteAction}
              guidance={guidance}
              key={repository.id}
              repository={repository}
              verifyNow={verifyNow}
            />
          </StackItem>
          <StackItem>
            <RepositoryImportSection repository={repository} />
          </StackItem>
          <StackItem>
            <Title headingLevel="h2" size="xl">
              {intl.formatMessage(messages.detailsTitle)}
            </Title>
          </StackItem>
          <StackItem>
            <RepositoryRegistrationDetails repository={repository} />
          </StackItem>
        </Stack>
      </PageSection>
      {deleteEntryPoint === undefined ? null : (
        <RepositoryRegistrationDeleteModal
          entryPoint={deleteEntryPoint}
          onClose={closeDelete}
          onDeleted={showDeletedOnCollection}
          repository={repository}
        />
      )}
    </>
  );
}

/** The repository registration detail page (WEB-REPO-04, WEB-REPO-06). */
export function RepositoryRegistrationDetailPage({
  collectionHref,
  gatewaysHref,
  repositoryId,
}: RepositoryRegistrationDetailPageProps) {
  const intl = useIntl();
  const { query, request, startPolling } =
    useRepositoryRegistration(repositoryId);
  // The delete confirmation is owned here, so that a refetch that fails while
  // it is open (`403` or `404` after a delete result) keeps the loaded page and
  // the modal mounted; the modal handles that result (WEB-REPO-16).
  const [deleteEntryPoint, setDeleteEntryPoint] =
    useState<RepositoryDeleteEntryPoint>();
  const keepsDelete =
    deleteEntryPoint !== undefined && query.data !== undefined;
  const errorKind =
    query.isError && !keepsDelete
      ? repositoryRegistrationError(query.error)?.kind
      : undefined;

  if (query.isPending) {
    return (
      <>
        <PageSection
          data-page-region="header"
          hasBodyWrapper={false}
          variant="default"
        >
          <Skeleton
            fontSize="2xl"
            screenreaderText={intl.formatMessage(messages.detailLoading)}
            width="16rem"
          />
        </PageSection>
        <PageSection hasBodyWrapper={false} isFilled>
          <Spinner aria-label={intl.formatMessage(messages.detailLoading)} />
        </PageSection>
      </>
    );
  }
  if (errorKind === "denied") {
    return <RepositoryRegistrationAccessDenied gatewaysHref={gatewaysHref} />;
  }
  if (errorKind === "not-found") {
    return (
      <PageSection hasBodyWrapper={false} isFilled>
        <EmptyState
          headingLevel="h1"
          titleText={intl.formatMessage(messages.notFoundTitle)}
          variant={EmptyStateVariant.full}
        >
          <EmptyStateBody>
            {intl.formatMessage(messages.notFoundBody)}
          </EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>
              <Link to={collectionHref}>
                {intl.formatMessage(messages.notFoundLink)}
              </Link>
            </EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      </PageSection>
    );
  }
  const errorAlert = query.isError ? (
    <Alert
      actionLinks={
        <AlertActionLink
          onClick={() => {
            void query.refetch();
          }}
        >
          {intl.formatMessage(messages.retry)}
        </AlertActionLink>
      }
      isInline
      title={intl.formatMessage(messages.detailLoadErrorTitle)}
      variant="danger"
    />
  ) : null;
  if (query.data !== undefined) {
    return (
      <LoadedDetailPage
        collectionHref={collectionHref}
        deleteEntryPoint={deleteEntryPoint}
        isRefreshing={query.isFetching}
        onDeleteEntryPointChange={setDeleteEntryPoint}
        onRefresh={() => query.refetch()}
        onVerifyAccepted={startPolling}
        refreshError={errorAlert}
        repository={query.data}
        request={request}
      />
    );
  }
  return (
    <>
      <DetailHeader
        isRefreshing={query.isFetching}
        name={repositoryId}
        onRefresh={() => query.refetch()}
        state=""
      />
      <PageSection hasBodyWrapper={false} isFilled>
        {errorAlert}
      </PageSection>
    </>
  );
}
