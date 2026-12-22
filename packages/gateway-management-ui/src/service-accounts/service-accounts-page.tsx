import {
  Alert,
  Button,
  ClipboardCopy,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  ExpandableSection,
  Flex,
  FlexItem,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { useIntl } from "react-intl";

import { accessListQueryKey } from "../access/access-data";
import {
  DefaultWorkspaceToasts,
  useDefaultWorkspaceOutcomes,
} from "../access/default-workspace-outcomes";
import { DefaultWorkspaceCell } from "../access/default-workspace-status";
import {
  defaultGatewayAccessListRequest,
  defaultOpenShellGatewayServiceAccountListRequest,
  gatewayAccessPageSizes,
  gatewayCollectionSearchMaxLength,
  GatewayOperationError,
  openShellGatewayServiceAccountPageSizes,
  type OpenShellGatewayServiceAccountListRequest,
  type OpenShellGatewayServiceAccountRecord,
  type OpenShellGatewayServiceAccountSortField,
  type OpenShellGatewayServiceAccountStatus,
} from "../application/gateway-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { GatewayStatus } from "../gateways/gateway-status";
import { messages } from "../messages";
import { formatDateTime, parseDateValue } from "../shared/date-format";
import {
  ResourceTable,
  type GatewayCollectionStateChangeReason,
  type ResourceTableColumn,
  type ResourceTableState,
  type ResourceTableStateChangeReason,
} from "../shared/resource-table";
import { PlatformServiceAccountsLink } from "../shared/host-link";
import { ResourceRefreshButton } from "../shared/resource-refresh-button";
import { WorkspaceVisibilityAlert } from "../shared/workspace-visibility-alert";
import { useDebouncedValue } from "../shared/use-debounced-value";
import {
  ServiceAccountCreateDialog,
  type ServiceAccountLeaveGuard,
} from "./service-account-create-dialog";
import {
  serviceAccountListQueryKey,
  serviceAccountRefetchInterval,
  serviceAccountSearchDebounceMilliseconds,
} from "./service-account-data";
import { ServiceAccountRowActions } from "./service-account-row-actions";

function isSortField(
  value: string,
): value is OpenShellGatewayServiceAccountSortField {
  return ["created_at", "expires_at", "name", "role", "status"].includes(value);
}

function serviceAccountStatusLabel(
  intl: ReturnType<typeof useIntl>,
  status: OpenShellGatewayServiceAccountStatus,
): string {
  const descriptor = {
    degraded: messages.serviceAccountStatusDegraded,
    deleting: messages.serviceAccountStatusDeleting,
    error: messages.serviceAccountStatusError,
    expired: messages.serviceAccountStatusExpired,
    provisioning: messages.serviceAccountStatusProvisioning,
    ready: messages.serviceAccountStatusReady,
    revoked: messages.serviceAccountStatusRevoked,
    revoking: messages.serviceAccountStatusRevoking,
  }[status];
  return intl.formatMessage(descriptor);
}

function LocalDate({ value }: { value: string }) {
  const intl = useIntl();
  return parseDateValue(value) === undefined ? (
    intl.formatMessage(messages.unknownValue)
  ) : (
    <time dateTime={value}>{formatDateTime(intl, value)}</time>
  );
}

function AccountDetails({
  account,
}: {
  account: OpenShellGatewayServiceAccountRecord;
}) {
  const intl = useIntl();
  const [isExpanded, setIsExpanded] = useState(false);
  return (
    <ExpandableSection
      isExpanded={isExpanded}
      onToggle={(_event, expanded) => {
        setIsExpanded(expanded);
      }}
      toggleText={intl.formatMessage(messages.viewServiceAccountDetails)}
    >
      <DescriptionList isCompact>
        <DescriptionListGroup>
          <DescriptionListTerm>
            {intl.formatMessage(messages.serviceAccountDescription)}
          </DescriptionListTerm>
          <DescriptionListDescription>
            {account.description ?? intl.formatMessage(messages.unknownValue)}
          </DescriptionListDescription>
        </DescriptionListGroup>
        <DescriptionListGroup>
          <DescriptionListTerm>
            {intl.formatMessage(messages.clientId)}
          </DescriptionListTerm>
          <DescriptionListDescription>
            {account.clientId}
          </DescriptionListDescription>
        </DescriptionListGroup>
        <DescriptionListGroup>
          <DescriptionListTerm>
            {intl.formatMessage(messages.subject)}
          </DescriptionListTerm>
          <DescriptionListDescription>
            <Stack hasGutter>
              <StackItem>
                <ClipboardCopy
                  clickTip={intl.formatMessage(messages.copied)}
                  copyAriaLabel={intl.formatMessage(messages.copySubjectOf, {
                    name: account.name,
                  })}
                  hoverTip={intl.formatMessage(messages.copy)}
                  isCode
                  isReadOnly
                  textAriaLabel={intl.formatMessage(messages.subjectOf, {
                    name: account.name,
                  })}
                >
                  {account.subject}
                </ClipboardCopy>
              </StackItem>
              <StackItem>
                <Content component="p">
                  {intl.formatMessage(messages.subjectHelp)}
                </Content>
              </StackItem>
            </Stack>
          </DescriptionListDescription>
        </DescriptionListGroup>
        <DescriptionListGroup>
          <DescriptionListTerm>
            {intl.formatMessage(messages.created)}
          </DescriptionListTerm>
          <DescriptionListDescription>
            <LocalDate value={account.createdAt} />
          </DescriptionListDescription>
        </DescriptionListGroup>
      </DescriptionList>
    </ExpandableSection>
  );
}

export interface ServiceAccountsPageProps {
  collectionState?: OpenShellGatewayServiceAccountListRequest;
  expiringServiceAccounts?: readonly OpenShellGatewayServiceAccountRecord[];
  gatewayId: string;
  isActive?: boolean;
  onCollectionStateChange?: (
    state: OpenShellGatewayServiceAccountListRequest,
    reason: GatewayCollectionStateChangeReason,
  ) => void;
  registerLeaveGuard?: (guard: ServiceAccountLeaveGuard | null) => void;
}

export function ServiceAccountsPage({
  collectionState,
  expiringServiceAccounts = [],
  gatewayId,
  isActive = true,
  onCollectionStateChange,
  registerLeaveGuard,
}: ServiceAccountsPageProps) {
  const intl = useIntl();
  const { currentUser, gateways } = useGatewayUi();
  const [isCreateOpen, setIsCreateOpen] = useState(false);
  const [localState, setLocalState] =
    useState<OpenShellGatewayServiceAccountListRequest>({
      ...defaultOpenShellGatewayServiceAccountListRequest,
    });
  const currentState = collectionState ?? localState;
  const debouncedSearch = useDebouncedValue(
    currentState.search.trim(),
    serviceAccountSearchDebounceMilliseconds,
  );
  const request = useMemo(
    () => ({ ...currentState, search: debouncedSearch }),
    [currentState, debouncedSearch],
  );
  const accounts = useQuery({
    enabled: isActive,
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      gateways.listOpenShellGatewayServiceAccounts(gatewayId, request, signal),
    queryKey: serviceAccountListQueryKey(gatewayId, request),
    // Follow pending default-workspace memberships every 3 seconds and
    // transitional statuses at their interval; stop when no row needs it
    // (WEB-GLIS-18).
    refetchInterval: ({ state }) =>
      isActive ? serviceAccountRefetchInterval(state.data?.items ?? []) : false,
    refetchIntervalInBackground: false,
    retry: (failureCount, error) =>
      failureCount < 1 &&
      (!(error instanceof GatewayOperationError) ||
        error.kind === "unavailable"),
    staleTime: 5_000,
  });
  // The service-account API answers 404 both when the gateway is gone and when
  // the caller has no role on it (existence is hidden; platform:admin alone is
  // not enough). The access list tells the two apart: it is readable by a
  // platform administrator without a gateway role, and lists the caller only
  // when they hold one.
  const callerUsername = currentUser?.username?.trim().toLowerCase() ?? "";
  const accountsNotFound =
    accounts.isError &&
    accounts.error instanceof GatewayOperationError &&
    accounts.error.kind === "not-found";
  const membershipRequest = useMemo(
    () => ({
      ...defaultGatewayAccessListRequest,
      search: callerUsername,
      size: Math.max(...gatewayAccessPageSizes),
    }),
    [callerUsername],
  );
  const membership = useQuery({
    enabled: isActive && accountsNotFound && callerUsername.length > 0,
    queryFn: ({ signal }) =>
      gateways.listGatewayAccess(gatewayId, membershipRequest, signal),
    queryKey: accessListQueryKey(gatewayId, membershipRequest),
    retry: false,
    staleTime: 5_000,
  });
  const membershipChecking =
    accountsNotFound && callerUsername.length > 0 && membership.isPending;
  const hasNoGatewayRole =
    accountsNotFound &&
    membership.isSuccess &&
    !membership.data.items.some(
      (grant) => grant.username.toLowerCase() === callerUsername,
    );
  const page = accounts.data;
  const capabilities = page?.capabilities;
  // Report each observed default-workspace outcome once (WEB-GLIS-18).
  const membershipOutcomes = useDefaultWorkspaceOutcomes({
    isActive,
    query: accounts,
    toRow: (account: OpenShellGatewayServiceAccountRecord) => ({
      key: account.id,
      name: account.name,
      state:
        account.role === "openshell-user"
          ? account.defaultWorkspace
          : undefined,
    }),
  });
  const tableState: ResourceTableState = {
    page: currentState.page,
    pageSize: currentState.size,
    query: currentState.search,
    sortColumnId: currentState.sort,
    sortDirection: currentState.order,
  };
  const changeState = (
    next: OpenShellGatewayServiceAccountListRequest,
    reason: ResourceTableStateChangeReason,
  ) => {
    if (onCollectionStateChange) {
      onCollectionStateChange(next, reason);
    } else {
      setLocalState(next);
    }
  };
  // A page past the last page of results, for example after the last account
  // of the last page was deleted or from a shared URL with a large `sa-page`,
  // moves to the last page (WEB-ACC-03.05, WEB-PSA-06.05). An empty page with
  // matching rows shows loading, not the empty state. The move waits for
  // settled results of the current request, so it never uses the previous page
  // that keepPreviousData keeps while a request is in flight.
  const lastAccountPage = Math.max(
    1,
    Math.ceil((page?.total ?? 0) / currentState.size),
  );
  const isPastLastPage = page?.items.length === 0 && page.total > 0;
  const pageExceedsResults =
    isPastLastPage &&
    !accounts.isFetching &&
    !accounts.isPlaceholderData &&
    currentState.page > lastAccountPage;
  // Uncontrolled: adjust own state during render. The new request makes the
  // condition false on the next render, so it runs once and does not loop.
  if (pageExceedsResults && !onCollectionStateChange) {
    setLocalState((previous) => ({ ...previous, page: lastAccountPage }));
  }
  // Controlled: notify the host after render. The host owns the state and
  // replaces the current history entry for a page correction.
  useEffect(() => {
    if (pageExceedsResults && onCollectionStateChange) {
      onCollectionStateChange(
        { ...currentState, page: lastAccountPage },
        "page-correction",
      );
    }
  }, [
    currentState,
    lastAccountPage,
    onCollectionStateChange,
    pageExceedsResults,
  ]);
  const changeTableState = (
    next: ResourceTableState,
    reason: ResourceTableStateChangeReason,
  ) => {
    changeState(
      {
        ...currentState,
        order: next.sortDirection,
        page: next.page,
        search: next.query,
        size: next.pageSize,
        sort: isSortField(next.sortColumnId) ? next.sortColumnId : "created_at",
      },
      reason,
    );
  };
  const columns: readonly ResourceTableColumn<OpenShellGatewayServiceAccountRecord>[] =
    [
      {
        id: "name",
        label: intl.formatMessage(messages.serviceAccountName),
        render: (account) => (
          <Stack>
            <StackItem>{account.name}</StackItem>
            <StackItem>
              <AccountDetails account={account} />
            </StackItem>
          </Stack>
        ),
        width: 25,
      },
      {
        id: "role",
        label: intl.formatMessage(messages.serviceAccountRole),
        render: ({ role }) => role,
        width: 20,
      },
      {
        id: "status",
        label: intl.formatMessage(messages.status),
        render: ({ status }) => (
          <GatewayStatus
            label={serviceAccountStatusLabel(intl, status)}
            status={status}
          />
        ),
        width: 15,
      },
      {
        id: "expires_at",
        label: intl.formatMessage(messages.expiration),
        render: ({ expiresAt }) => <LocalDate value={expiresAt} />,
        width: 25,
      },
      {
        id: "workspaces",
        label: intl.formatMessage(messages.accessWorkspacesColumn),
        sortable: false,
        render: ({ defaultWorkspace, name, role, workspaces }) =>
          role === "openshell-admin" ? (
            intl.formatMessage(messages.adminWorkspaceAccess)
          ) : (
            <DefaultWorkspaceCell
              isVisibilityUnavailable={
                page?.workspaceVisibility.status === "unavailable"
              }
              name={name}
              state={defaultWorkspace}
              workspaces={workspaces}
            />
          ),
        width: 50,
      },
    ];

  return (
    <Stack hasGutter>
      <StackItem>
        <Flex
          alignItems={{ default: "alignItemsFlexStart" }}
          justifyContent={{ default: "justifyContentSpaceBetween" }}
        >
          <FlexItem>
            <Title headingLevel="h2" size="xl">
              {intl.formatMessage(messages.serviceAccountsHeading)}
            </Title>
            <Content component="p">
              {intl.formatMessage(messages.serviceAccountsDescription, {
                link: (chunks) => (
                  <PlatformServiceAccountsLink>
                    {chunks}
                  </PlatformServiceAccountsLink>
                ),
              })}
            </Content>
          </FlexItem>
          <FlexItem>
            <ResourceRefreshButton
              ariaLabel={intl.formatMessage(messages.refreshServiceAccounts)}
              isRefreshing={accounts.isFetching}
              onRefresh={() => accounts.refetch()}
            />
          </FlexItem>
        </Flex>
      </StackItem>
      {capabilities && !capabilities.canManageAll ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.serviceAccountOwnScope)}
            variant="info"
          />
        </StackItem>
      ) : null}
      {expiringServiceAccounts.length > 0 ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.serviceAccountExpiringTitle, {
              count: expiringServiceAccounts.length,
            })}
            variant="warning"
          >
            {intl.formatMessage(messages.serviceAccountExpiringTabBody)}
          </Alert>
        </StackItem>
      ) : null}
      {capabilities && !capabilities.canCreate ? (
        <StackItem>
          <Alert
            id="service-account-create-denied"
            isInline
            title={intl.formatMessage(messages.serviceAccountCreateDenied)}
            variant="info"
          />
        </StackItem>
      ) : null}
      {hasNoGatewayRole ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.serviceAccountsNoAccess)}
            variant="info"
          >
            {intl.formatMessage(messages.serviceAccountsNoAccessBody)}
          </Alert>
        </StackItem>
      ) : null}
      {accounts.isError && !hasNoGatewayRole && !membershipChecking ? (
        <StackItem>
          <Alert
            actionLinks={
              <Button
                isInline
                onClick={() => void accounts.refetch()}
                variant="link"
              >
                {intl.formatMessage(messages.retry)}
              </Button>
            }
            isInline
            title={intl.formatMessage(messages.serviceAccountsLoadError)}
            variant="danger"
          >
            {intl.formatMessage(messages.serviceAccountsLoadErrorBody)}
          </Alert>
        </StackItem>
      ) : null}
      {page && page.workspaceVisibility.status === "unavailable" ? (
        <StackItem>
          <WorkspaceVisibilityAlert
            onRetry={() => void accounts.refetch()}
            visibility={page.workspaceVisibility}
          />
        </StackItem>
      ) : null}
      {!page && (accounts.isPending || membershipChecking) ? (
        <StackItem>
          <Spinner
            aria-label={intl.formatMessage(messages.loadingServiceAccount)}
          />
        </StackItem>
      ) : null}
      {page ? (
        <StackItem>
          <ResourceTable
            ariaLabel={intl.formatMessage(messages.serviceAccountsHeading)}
            columns={columns}
            emptyAction={
              // With no accounts yet, creating one is the next step for a
              // caller who can; the toolbar's disabled Create explains a
              // denial (WEB-GLIS-31).
              page.capabilities.canCreate ? (
                <Button
                  onClick={() => {
                    setIsCreateOpen(true);
                  }}
                  variant="primary"
                >
                  {intl.formatMessage(messages.createServiceAccount)}
                </Button>
              ) : undefined
            }
            getRowKey={({ id }) => id}
            hasActiveFilters={
              currentState.search.trim().length > 0 ||
              currentState.status !== undefined
            }
            id="gateway-service-accounts"
            itemCount={page.total}
            labels={{
              actions: intl.formatMessage(messages.actions),
              clearFilters: intl.formatMessage(messages.clearFilters),
              emptyBody: intl.formatMessage(messages.serviceAccountsEmptyBody),
              emptyTitle: intl.formatMessage(
                messages.serviceAccountsEmptyTitle,
              ),
              noResultsBody: intl.formatMessage(
                messages.noMatchingServiceAccountsBody,
              ),
              noResultsTitle: intl.formatMessage(
                messages.noMatchingServiceAccounts,
              ),
              resultsCountContext: intl.formatMessage(messages.results),
              searchAriaLabel: intl.formatMessage(
                messages.filterServiceAccounts,
              ),
              searchPlaceholder: intl.formatMessage(
                messages.filterServiceAccounts,
              ),
            }}
            onClearFilters={() => {
              changeState(
                {
                  ...currentState,
                  page: 1,
                  search: "",
                  status: undefined,
                },
                "filter",
              );
            }}
            onStateChange={changeTableState}
            pageSizeOptions={openShellGatewayServiceAccountPageSizes}
            primaryAction={
              <Button
                aria-describedby={
                  page.capabilities.canCreate
                    ? undefined
                    : "service-account-create-denied"
                }
                isDisabled={!page.capabilities.canCreate}
                onClick={() => {
                  setIsCreateOpen(true);
                }}
                variant="primary"
              >
                {intl.formatMessage(messages.createServiceAccount)}
              </Button>
            }
            renderRowAction={(account) => (
              <ServiceAccountRowActions
                account={account}
                capabilities={page.capabilities}
                gatewayId={gatewayId}
              />
            )}
            rows={page.items}
            searchMaxLength={gatewayCollectionSearchMaxLength}
            state={tableState}
            statusContent={
              isPastLastPage && (accounts.isFetching || pageExceedsResults) ? (
                <Spinner
                  aria-label={intl.formatMessage(
                    messages.loadingServiceAccount,
                  )}
                />
              ) : undefined
            }
          />
        </StackItem>
      ) : null}
      {isCreateOpen && capabilities ? (
        <ServiceAccountCreateDialog
          capabilities={capabilities}
          gatewayId={gatewayId}
          isOpen
          onClose={(handoff) => {
            membershipOutcomes.release(handoff);
            setIsCreateOpen(false);
          }}
          onMembershipFollow={membershipOutcomes.hold}
          registerLeaveGuard={registerLeaveGuard}
        />
      ) : null}
      <DefaultWorkspaceToasts
        onDismiss={membershipOutcomes.dismiss}
        outcomes={membershipOutcomes.outcomes}
      />
    </Stack>
  );
}
