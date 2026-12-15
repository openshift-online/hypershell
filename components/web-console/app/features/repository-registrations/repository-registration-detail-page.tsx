import { ResourceRefreshButton } from "@openshift-online/hypershell-gateway-management-ui";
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
import type {
  RepositoryDeleteEntryPoint,
  RepositoryRegistration,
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
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import {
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

function formatTime(intl: IntlShape, value: string | undefined) {
  if (value === undefined || value === "") {
    return undefined;
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return intl.formatDate(date, { dateStyle: "medium", timeStyle: "short" });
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
}: Readonly<{
  collectionHref: string;
  /** The entry point of the open delete confirmation; none when closed. */
  deleteEntryPoint: RepositoryDeleteEntryPoint | undefined;
  isRefreshing: boolean;
  onDeleteEntryPointChange: (
    entryPoint: RepositoryDeleteEntryPoint | undefined,
  ) => void;
  onRefresh: () => Promise<unknown>;
  onVerifyAccepted: (baseline: RepositoryRegistration | undefined) => void;
  refreshError: React.ReactNode;
  repository: RepositoryRegistration;
}>) {
  const intl = useIntl();
  const access = useRepositoryRegistrationAccess();
  const verify = useVerifyNow(repository, onVerifyAccepted);
  const guidance = buildRegistrationGuidance(repository, access.username);
  const offersVerifyNow = canRequestVerification(repository, access);
  const verifyNow = offersVerifyNow ? (
    <RepositoryVerifyNow verify={verify} />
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
    setDeleteEntryPoint(undefined);
    // After a delete, the route change focuses the heading of the collection
    // page. Otherwise focus returns to the opener; when it is gone, to the
    // page heading (WEB-REPO-10).
    if (reason === "deleted") {
      return;
    }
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
          </StackItem>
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
            <RepositoryRegistrationGuidance
              deleteAction={guidanceDeleteAction}
              guidance={guidance}
              repository={repository}
              verifyNow={verifyNow}
            />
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
  const { query, startPolling } = useRepositoryRegistration(repositoryId);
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
