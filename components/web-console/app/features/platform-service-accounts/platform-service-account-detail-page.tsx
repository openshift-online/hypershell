import { detailTabPanelClassName } from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Button,
  Content,
  Divider,
  Dropdown,
  DropdownItem,
  DropdownList,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  EmptyStateVariant,
  Flex,
  FlexItem,
  MenuToggle,
  PageSection,
  Skeleton,
  Spinner,
  Stack,
  StackItem,
  Tab,
  Tabs,
  TabTitleText,
  Title,
} from "@patternfly/react-core";
import { ExternalLinkAltIcon } from "@patternfly/react-icons";
import { useState } from "react";
import { useIntl } from "react-intl";
import { Link, useLocation, useNavigate } from "react-router";

import {
  isRepositoryManagedPlatformServiceAccount,
  type PlatformServiceAccount,
  type PlatformServiceAccountDeleteOutcome,
  type PlatformServiceAccountDetail,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountActionAvailability } from "./platform-service-account-actions";
import { platformServiceAccountDetailMessages as messages } from "./platform-service-account-detail-messages";
import { PlatformServiceAccountDetailsTab } from "./platform-service-account-details-tab";
import {
  PlatformServiceAccountDialogs,
  useEnablePlatformServiceAccount,
  type PlatformServiceAccountDialogRequest,
} from "./platform-service-account-dialogs";
import {
  isPlatformServiceAccountGone,
  platformServiceAccountError,
} from "./platform-service-account-errors";
import {
  PlatformServiceAccountGatewaysTab,
  type PlatformServiceAccountGatewaysPagingChangeReason,
} from "./platform-service-account-gateways-tab";
import { PlatformServiceAccountOwnersTab } from "./platform-service-account-owners-tab";
import { PlatformServiceAccountSourceFile } from "./platform-service-account-source-file";
import {
  PlatformServiceAccountStatus,
  platformServiceAccountPendingChange,
} from "./platform-service-account-status";
import type { PlatformServiceAccountToastNavigationState } from "./platform-service-account-toasts";
import {
  parsePlatformServiceAccountDetailTab,
  type PlatformServiceAccountDetailTab,
  type PlatformServiceAccountGatewaysPaging,
} from "./platform-service-account-url-state";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import {
  PlatformServiceAccountSourceLinksContext,
  usePlatformServiceAccountDetail,
} from "./use-platform-service-account-detail";

export interface PlatformServiceAccountDetailPageProps {
  accountId: string;
  collectionHref: string;
  costCenterLookupUrl?: string;
  currentUser: { isPlatformAdmin: boolean; username?: string };
  gatewayHref: (gatewayId: string) => string;
  /** The Gateways tab page and page size from the URL (WEB-PSA-02). */
  gatewaysPaging: PlatformServiceAccountGatewaysPaging;
  /**
   * Writes the Gateways tab paging to the URL. A page or page-size change adds
   * a history entry; a past-the-end correction replaces it (WEB-DATA-05).
   */
  onGatewaysPagingChange: (
    next: PlatformServiceAccountGatewaysPaging,
    reason: PlatformServiceAccountGatewaysPagingChangeReason,
  ) => void;
  /** Writes the selected tab to the URL; a tab change adds a history entry. */
  onTabChange: (tab: PlatformServiceAccountDetailTab) => void;
  tab: PlatformServiceAccountDetailTab;
}

function StatusAlert({
  account,
  isEnabling,
  isGone,
  onEnable,
}: {
  account: PlatformServiceAccount;
  isEnabling: boolean;
  /** The account is gone or no longer visible; its actions are disabled. */
  isGone: boolean;
  onEnable: () => void;
}) {
  const intl = useIntl();
  const accountName = account.name;
  const pending = platformServiceAccountPendingChange(account);
  const repositoryManaged = isRepositoryManagedPlatformServiceAccount(account);
  let alert: React.ReactNode = null;
  if (account.status === "disabled") {
    alert = (
      <Alert
        actionLinks={
          <AlertActionLink isDisabled={isEnabling || isGone} onClick={onEnable}>
            {intl.formatMessage(messages.enable)}
          </AlertActionLink>
        }
        isInline
        title={intl.formatMessage(messages.alertDisabledTitle, {
          accountName,
        })}
        variant="info"
      >
        {intl.formatMessage(
          repositoryManaged
            ? messages.alertDisabledRepositoryBody
            : messages.alertDisabledBody,
        )}
      </Alert>
    );
  } else if (account.status === "provisioning") {
    alert = (
      <Alert
        isInline
        title={intl.formatMessage(messages.alertProvisioningTitle, {
          accountName,
        })}
        variant="info"
      >
        {intl.formatMessage(
          repositoryManaged
            ? messages.alertProvisioningRepositoryBody
            : messages.alertProvisioningBody,
        )}
      </Alert>
    );
  } else if (pending === "disable") {
    alert = (
      <Alert
        isInline
        title={intl.formatMessage(messages.alertDisablePendingTitle)}
        variant="info"
      >
        {intl.formatMessage(messages.alertDisablePendingBody)}
      </Alert>
    );
  } else if (pending === "enable") {
    alert = (
      <Alert
        isInline
        title={intl.formatMessage(messages.alertEnablePendingTitle)}
        variant="info"
      >
        {intl.formatMessage(messages.alertEnablePendingBody)}
      </Alert>
    );
  }
  return alert === null ? null : <StackItem>{alert}</StackItem>;
}

/**
 * The repository as a link target and display name, or undefined when the URL
 * is missing or is not an HTTP(S) URL, which the console treats as unknown.
 */
export function platformServiceAccountRepositoryLink(
  repositoryUrl: string | undefined,
): { href: string; name: string } | undefined {
  if (repositoryUrl === undefined) {
    return undefined;
  }
  let url: URL;
  try {
    url = new URL(repositoryUrl);
  } catch {
    return undefined;
  }
  if (url.protocol !== "https:" && url.protocol !== "http:") {
    return undefined;
  }
  const path = url.pathname.replace(/^\/+|\/+$/gu, "").replace(/\.git$/u, "");
  return { href: url.href, name: path === "" ? url.host : path };
}

/** The info alert of a repository-managed account (WEB-PSA-25). */
function RepositoryAlert({ account }: { account: PlatformServiceAccount }) {
  const intl = useIntl();
  if (!isRepositoryManagedPlatformServiceAccount(account)) {
    return null;
  }
  const repository = platformServiceAccountRepositoryLink(
    account.repositoryUrl,
  );
  return (
    <StackItem>
      <Alert
        isInline
        title={intl.formatMessage(messages.repositoryAlertTitle, {
          accountName: account.name,
        })}
        variant="info"
      >
        {repository
          ? intl.formatMessage(messages.repositoryAlertBody, {
              repository: (
                <Button
                  aria-label={intl.formatMessage(messages.repositoryLinkLabel, {
                    repository: repository.name,
                  })}
                  component="a"
                  href={repository.href}
                  icon={<ExternalLinkAltIcon />}
                  iconPosition="end"
                  isInline
                  key="repository"
                  rel="noopener noreferrer"
                  target="_blank"
                  variant="link"
                >
                  {repository.name}
                </Button>
              ),
            })
          : intl.formatMessage(messages.repositoryAlertUnknownBody)}
        <PlatformServiceAccountSourceFile account={account} />
      </Alert>
    </StackItem>
  );
}

function ActionsMenu({
  account,
  isDisabled,
  onEnable,
  onRequest,
}: {
  account: PlatformServiceAccount;
  /** Disables the whole menu, for an account that is gone (WEB-PSA-16). */
  isDisabled: boolean;
  onEnable: () => void;
  onRequest: (request: PlatformServiceAccountDialogRequest) => void;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const availability = platformServiceAccountActionAvailability(account);
  const reason =
    account.status === "provisioning"
      ? intl.formatMessage(messages.reasonProvisioning)
      : account.status === "deleting"
        ? intl.formatMessage(messages.reasonDeleting)
        : intl.formatMessage(messages.reasonStatus);
  const reasonUnless = (available: boolean) => (available ? undefined : reason);
  // A repository-managed account explains Edit, Delete, and Regenerate secret
  // by its origin, not by its status (WEB-PSA-25).
  const repositoryReason = (
    available: boolean,
    repositoryMessage: typeof sharedMessages.repositoryManagedReason,
  ) =>
    availability.repositoryManaged
      ? intl.formatMessage(repositoryMessage)
      : reasonUnless(available);
  const enabling = availability.toggleAction === "enable";
  const toggleDescription = !availability.canToggle
    ? reason
    : enabling && availability.enableCancelsPendingDisable
      ? intl.formatMessage(messages.enableCancelsDisable)
      : undefined;

  return (
    <Dropdown
      isOpen={isOpen && !isDisabled}
      onOpenChange={setIsOpen}
      onSelect={() => {
        setIsOpen(false);
      }}
      popperProps={{ position: "right" }}
      shouldFocusToggleOnSelect
      toggle={(toggleRef) => (
        <MenuToggle
          aria-label={intl.formatMessage(messages.actionsLabel, {
            accountName: account.name,
          })}
          isDisabled={isDisabled}
          isExpanded={isOpen}
          onClick={() => {
            setIsOpen((open) => !open);
          }}
          ref={toggleRef}
        >
          {intl.formatMessage(messages.actions)}
        </MenuToggle>
      )}
    >
      <DropdownList>
        <DropdownItem
          description={repositoryReason(
            availability.canEdit,
            sharedMessages.repositoryManagedReason,
          )}
          isAriaDisabled={!availability.canEdit}
          onClick={() => {
            onRequest({ account, kind: "edit" });
          }}
        >
          {intl.formatMessage(messages.edit)}
        </DropdownItem>
        <DropdownItem
          description={repositoryReason(
            availability.canRegenerate,
            sharedMessages.repositoryNoSecretReason,
          )}
          isAriaDisabled={!availability.canRegenerate}
          onClick={() => {
            onRequest({ account, kind: "regenerate" });
          }}
        >
          {intl.formatMessage(messages.regenerate)}
        </DropdownItem>
        <DropdownItem
          description={toggleDescription}
          isAriaDisabled={!availability.canToggle}
          onClick={() => {
            if (enabling) {
              onEnable();
            } else {
              onRequest({ account, kind: "disable" });
            }
          }}
        >
          {intl.formatMessage(enabling ? messages.enable : messages.disable)}
        </DropdownItem>
        <Divider component="li" />
        <DropdownItem
          description={repositoryReason(
            availability.canDelete,
            sharedMessages.repositoryManagedReason,
          )}
          isAriaDisabled={!availability.canDelete}
          isDanger
          onClick={() => {
            onRequest({ account, kind: "delete" });
          }}
        >
          {intl.formatMessage(messages.delete)}
        </DropdownItem>
      </DropdownList>
    </Dropdown>
  );
}

/**
 * Inline alert for a failed refresh of an account that is already on screen.
 * A `404` means the account was deleted meanwhile; any other failure keeps the
 * last values and offers a retry.
 */
function RefreshErrorAlert({
  error,
  onRetry,
}: {
  error: unknown;
  onRetry: () => void;
}) {
  const intl = useIntl();
  const kind = platformServiceAccountError(error)?.kind;
  if (kind === "not-found") {
    return (
      <Alert
        isInline
        title={intl.formatMessage(messages.notFoundTitle)}
        variant="warning"
      >
        {intl.formatMessage(messages.notFoundBody)}
      </Alert>
    );
  }
  return (
    <Alert
      actionLinks={
        kind === "denied" ? undefined : (
          <AlertActionLink onClick={onRetry}>
            {intl.formatMessage(messages.retry)}
          </AlertActionLink>
        )
      }
      isInline
      title={intl.formatMessage(
        kind === "denied" ? messages.deniedTitle : messages.refreshErrorTitle,
      )}
      variant="warning"
    >
      {intl.formatMessage(
        kind === "denied"
          ? sharedMessages.deniedOperation
          : messages.refreshErrorBody,
      )}
    </Alert>
  );
}

function LoadedDetailPage({
  account,
  collectionHref,
  costCenterLookupUrl,
  currentUser,
  gatewayHref,
  gatewaysPaging,
  isGone,
  onGatewaysPagingChange,
  onTabChange,
  refreshError,
  tab,
}: Omit<PlatformServiceAccountDetailPageProps, "accountId"> & {
  account: PlatformServiceAccountDetail;
  /** A refetch returned `404` or `403`: the actions are disabled. */
  isGone: boolean;
  refreshError: React.ReactNode;
}) {
  const intl = useIntl();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [request, setRequest] = useState<PlatformServiceAccountDialogRequest>();
  const { enable, isPending: isEnabling } = useEnablePlatformServiceAccount();

  const onDeleted = (
    deleted: PlatformServiceAccount,
    outcome: PlatformServiceAccountDeleteOutcome,
  ) => {
    const values = { accountName: deleted.name };
    const state: PlatformServiceAccountToastNavigationState = {
      platformServiceAccountToast:
        outcome === "deleted"
          ? {
              body: intl.formatMessage(messages.deletedToastBody),
              title: intl.formatMessage(messages.deletedToastTitle, values),
              variant: "success",
            }
          : {
              body: intl.formatMessage(messages.deletingToastBody),
              title: intl.formatMessage(messages.deletingToastTitle, values),
              variant: "info",
            },
    };
    // The dialog waits for the navigation before it settles the cache.
    return navigate(collectionHref, { state });
  };

  return (
    <PlatformServiceAccountSourceLinksContext value={true}>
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
                <Title headingLevel="h1" size="2xl" tabIndex={-1}>
                  {account.name}
                </Title>
              </FlexItem>
              <FlexItem>
                <PlatformServiceAccountStatus status={account.status} />
              </FlexItem>
            </Flex>
            <Content component="p">
              {intl.formatMessage(messages.platformLine)}
            </Content>
          </FlexItem>
          <FlexItem>
            <ActionsMenu
              account={account}
              isDisabled={isGone}
              onEnable={() => {
                enable(account);
              }}
              onRequest={setRequest}
            />
          </FlexItem>
        </Flex>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="default"
      >
        <Stack hasGutter>
          {refreshError === null ? null : <StackItem>{refreshError}</StackItem>}
          <StatusAlert
            account={account}
            isEnabling={isEnabling}
            isGone={isGone}
            onEnable={() => {
              enable(account);
            }}
          />
          <RepositoryAlert account={account} />
          <StackItem>
            <Tabs
              activeKey={tab}
              aria-label={intl.formatMessage(messages.tabsLabel)}
              mountOnEnter
              onSelect={(_event, key) => {
                onTabChange(
                  parsePlatformServiceAccountDetailTab(
                    new URLSearchParams({ tab: String(key) }),
                  ),
                );
              }}
              unmountOnExit
            >
              <Tab
                eventKey="details"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabDetails)}
                  </TabTitleText>
                }
              >
                <div className={detailTabPanelClassName}>
                  <PlatformServiceAccountDetailsTab account={account} />
                </div>
              </Tab>
              <Tab
                eventKey="owners"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabOwners)}
                  </TabTitleText>
                }
              >
                <div className={detailTabPanelClassName}>
                  <PlatformServiceAccountOwnersTab
                    account={account}
                    collectionHref={collectionHref}
                    currentUser={currentUser}
                  />
                </div>
              </Tab>
              <Tab
                eventKey="gateways"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabGateways)}
                  </TabTitleText>
                }
              >
                <div className={detailTabPanelClassName}>
                  <PlatformServiceAccountGatewaysTab
                    account={account}
                    gatewayHref={gatewayHref}
                    onPagingChange={onGatewaysPagingChange}
                    paging={gatewaysPaging}
                  />
                </div>
              </Tab>
            </Tabs>
          </StackItem>
        </Stack>
      </PageSection>
      <PlatformServiceAccountDialogs
        costCenterLookupUrl={costCenterLookupUrl}
        detailHref={() => pathname}
        onClose={() => {
          setRequest(undefined);
        }}
        onDeleted={onDeleted}
        request={request}
      />
    </PlatformServiceAccountSourceLinksContext>
  );
}

/**
 * The platform service account detail page (WEB-PSA-16 to WEB-PSA-20): header
 * with status and Actions menu, status alerts, and the Details, Owners, and
 * Gateways tabs. The detail query polls while the account is transitional.
 */
export function PlatformServiceAccountDetailPage({
  accountId,
  ...props
}: PlatformServiceAccountDetailPageProps) {
  const intl = useIntl();
  const detail = usePlatformServiceAccountDetail(accountId);

  if (detail.isPending) {
    return (
      <>
        <PageSection
          data-page-region="header"
          hasBodyWrapper={false}
          variant="default"
        >
          <Skeleton
            fontSize="2xl"
            screenreaderText={intl.formatMessage(messages.headingLoading)}
            width="16rem"
          />
        </PageSection>
        <PageSection hasBodyWrapper={false} isFilled>
          <Spinner aria-label={intl.formatMessage(messages.loading)} />
        </PageSection>
      </>
    );
  }
  // A failed background refetch keeps the cached account on screen, so an
  // open dialog (for example the one-time secret) is never unmounted
  // (WEB-PSA-11, WEB-PSA-13). Only a first load without data shows the
  // full-page states below.
  if (detail.data !== undefined) {
    return (
      <LoadedDetailPage
        account={detail.data}
        isGone={detail.isError && isPlatformServiceAccountGone(detail.error)}
        refreshError={
          detail.isError ? (
            <RefreshErrorAlert
              error={detail.error}
              onRetry={() => void detail.refetch()}
            />
          ) : null
        }
        {...props}
      />
    );
  }
  const errorKind = platformServiceAccountError(detail.error)?.kind;
  if (errorKind === "denied") {
    return (
      <PageSection hasBodyWrapper={false} isFilled>
        <EmptyState
          headingLevel="h1"
          titleText={intl.formatMessage(messages.deniedTitle)}
          variant={EmptyStateVariant.full}
        >
          <EmptyStateBody>
            {intl.formatMessage(sharedMessages.deniedOperation)}
          </EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>
              <Link to={props.collectionHref}>
                {intl.formatMessage(messages.backToList)}
              </Link>
            </EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      </PageSection>
    );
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
              <Link to={props.collectionHref}>
                {intl.formatMessage(messages.backToList)}
              </Link>
            </EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      </PageSection>
    );
  }
  return (
    <PageSection hasBodyWrapper={false} isFilled>
      <Alert
        actionLinks={
          <AlertActionLink onClick={() => void detail.refetch()}>
            {intl.formatMessage(messages.retry)}
          </AlertActionLink>
        }
        isInline
        title={intl.formatMessage(messages.loadErrorTitle)}
        variant="danger"
      />
    </PageSection>
  );
}
