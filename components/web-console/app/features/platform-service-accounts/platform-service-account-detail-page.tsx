import {
  Alert,
  AlertActionLink,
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
import { useState } from "react";
import { useIntl } from "react-intl";
import { Link, useLocation, useNavigate } from "react-router";

import type {
  PlatformServiceAccount,
  PlatformServiceAccountDeleteOutcome,
  PlatformServiceAccountDetail,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { platformServiceAccountActionAvailability } from "./platform-service-account-actions";
import { platformServiceAccountDetailMessages as messages } from "./platform-service-account-detail-messages";
import { PlatformServiceAccountDetailsTab } from "./platform-service-account-details-tab";
import {
  PlatformServiceAccountDialogs,
  useEnablePlatformServiceAccount,
  type PlatformServiceAccountDialogRequest,
} from "./platform-service-account-dialogs";
import { platformServiceAccountError } from "./platform-service-account-errors";
import { PlatformServiceAccountGatewaysTab } from "./platform-service-account-gateways-tab";
import { PlatformServiceAccountOwnersTab } from "./platform-service-account-owners-tab";
import {
  PlatformServiceAccountStatus,
  platformServiceAccountPendingChange,
} from "./platform-service-account-status";
import type { PlatformServiceAccountToastNavigationState } from "./platform-service-account-toasts";
import {
  parsePlatformServiceAccountDetailTab,
  type PlatformServiceAccountDetailTab,
} from "./platform-service-account-url-state";
import { usePlatformServiceAccountDetail } from "./use-platform-service-account-detail";

export interface PlatformServiceAccountDetailPageProps {
  accountId: string;
  collectionHref: string;
  costCenterLookupUrl?: string;
  currentUser: { isPlatformAdmin: boolean; username?: string };
  gatewayHref: (gatewayId: string) => string;
  onTabChange: (tab: PlatformServiceAccountDetailTab) => void;
  tab: PlatformServiceAccountDetailTab;
}

function StatusAlert({
  account,
  isEnabling,
  onEnable,
}: {
  account: PlatformServiceAccount;
  isEnabling: boolean;
  onEnable: () => void;
}) {
  const intl = useIntl();
  const accountName = account.name;
  const pending = platformServiceAccountPendingChange(account);
  let alert: React.ReactNode = null;
  if (account.status === "disabled") {
    alert = (
      <Alert
        actionLinks={
          <AlertActionLink isDisabled={isEnabling} onClick={onEnable}>
            {intl.formatMessage(messages.enable)}
          </AlertActionLink>
        }
        isInline
        title={intl.formatMessage(messages.alertDisabledTitle, {
          accountName,
        })}
        variant="info"
      >
        {intl.formatMessage(messages.alertDisabledBody)}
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
        {intl.formatMessage(messages.alertProvisioningBody)}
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

function ActionsMenu({
  account,
  onEnable,
  onRequest,
}: {
  account: PlatformServiceAccount;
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
  const reasonUnless = (available: boolean) =>
    available ? undefined : reason;
  const enabling = availability.toggleAction === "enable";
  const toggleDescription = !availability.canToggle
    ? reason
    : enabling && availability.enableCancelsPendingDisable
      ? intl.formatMessage(messages.enableCancelsDisable)
      : undefined;

  return (
    <Dropdown
      isOpen={isOpen}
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
          description={reasonUnless(availability.canEdit)}
          isAriaDisabled={!availability.canEdit}
          onClick={() => {
            onRequest({ account, kind: "edit" });
          }}
        >
          {intl.formatMessage(messages.edit)}
        </DropdownItem>
        <DropdownItem
          description={reasonUnless(availability.canRegenerate)}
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
          description={reasonUnless(availability.canDelete)}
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

function LoadedDetailPage({
  account,
  collectionHref,
  costCenterLookupUrl,
  currentUser,
  gatewayHref,
  onTabChange,
  tab,
}: Omit<PlatformServiceAccountDetailPageProps, "accountId"> & {
  account: PlatformServiceAccountDetail;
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
    <>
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
          <StatusAlert
            account={account}
            isEnabling={isEnabling}
            onEnable={() => {
              enable(account);
            }}
          />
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
                <PlatformServiceAccountDetailsTab account={account} />
              </Tab>
              <Tab
                eventKey="owners"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabOwners)}
                  </TabTitleText>
                }
              >
                <PlatformServiceAccountOwnersTab
                  account={account}
                  collectionHref={collectionHref}
                  currentUser={currentUser}
                />
              </Tab>
              <Tab
                eventKey="gateways"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabGateways)}
                  </TabTitleText>
                }
              >
                <PlatformServiceAccountGatewaysTab
                  account={account}
                  gatewayHref={gatewayHref}
                />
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
    </>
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
  if (detail.isError) {
    if (platformServiceAccountError(detail.error)?.kind === "not-found") {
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
  return <LoadedDetailPage account={detail.data} {...props} />;
}
