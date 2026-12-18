import {
  Alert,
  Button,
  Content,
  Flex,
  FlexItem,
  MenuToggle,
  Select,
  SelectList,
  SelectOption,
  Spinner,
  Stack,
  StackItem,
  Title,
  type MenuToggleElement,
} from "@patternfly/react-core";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { useIntl } from "react-intl";

import {
  defaultGatewayAccessListRequest,
  gatewayAccessPageSizes,
  gatewayCollectionSearchMaxLength,
  GatewayOperationError,
  type GatewayAccessGrantRecord,
  type GatewayAccessListRequest,
  type GatewayAccessRole,
  type GatewayAccessSortField,
  type GatewayAccessSubjectType,
} from "../application/gateway-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { messages } from "../messages";
import { PlatformServiceAccountLink } from "../shared/host-link";
import { ResourceRefreshButton } from "../shared/resource-refresh-button";
import { ServiceAccountName } from "../shared/service-account-marker";
import {
  ResourceTable,
  type GatewayCollectionStateChangeReason,
  type ResourceTableColumn,
  type ResourceTableState,
  type ResourceTableStateChangeReason,
} from "../shared/resource-table";
import { WorkspaceVisibilityAlert } from "../shared/workspace-visibility-alert";
import { useDebouncedValue } from "../shared/use-debounced-value";
import {
  accessDefaultWorkspaceRefreshMilliseconds,
  accessListQueryKey,
  accessSearchDebounceMilliseconds,
} from "./access-data";
import { AccessRemoveAction, AccessRoleControl } from "./access-row-actions";
import { grantDisplayName, roleLabel, rowDisabledReason } from "./access-role";
import {
  DefaultWorkspaceToasts,
  useDefaultWorkspaceOutcomes,
} from "./default-workspace-outcomes";
import {
  DefaultWorkspaceCell,
  isDefaultWorkspacePending,
} from "./default-workspace-status";
import { GrantAccessDialog } from "./grant-access-dialog";
import { GrantWorkspaceAccessAction } from "./workspace-access-command";

// The access list sorts by grant time (the default, which has no column), name,
// user ID, and role (GTW-ACC-03). The sortable column IDs are the sort fields.
function isAccessSortField(value: string): value is GatewayAccessSortField {
  return ["granted_at", "name", "role", "username"].includes(value);
}

function RoleFilter({
  onChange,
  value,
}: {
  onChange: (role: GatewayAccessRole | undefined) => void;
  value: GatewayAccessRole | undefined;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const label = value
    ? roleLabel(intl.formatMessage, value)
    : intl.formatMessage(messages.accessRoleFilterAll);
  const toggle = (toggleRef: React.Ref<MenuToggleElement>) => (
    <MenuToggle
      aria-label={intl.formatMessage(messages.accessRoleFilterLabel)}
      isExpanded={isOpen}
      onClick={() => {
        setIsOpen((open) => !open);
      }}
      ref={toggleRef}
    >
      {label}
    </MenuToggle>
  );
  return (
    <Select
      id="gateway-access-role-filter"
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={(_event, selected) => {
        setIsOpen(false);
        onChange(
          selected === "all" ? undefined : (selected as GatewayAccessRole),
        );
      }}
      selected={value ?? "all"}
      toggle={toggle}
    >
      <SelectList>
        <SelectOption value="all">
          {intl.formatMessage(messages.accessRoleFilterAll)}
        </SelectOption>
        <SelectOption value="owner">
          {intl.formatMessage(messages.accessRoleOwner)}
        </SelectOption>
        <SelectOption value="admin">
          {intl.formatMessage(messages.accessRoleAdmin)}
        </SelectOption>
        <SelectOption value="user">
          {intl.formatMessage(messages.accessRoleUser)}
        </SelectOption>
      </SelectList>
    </Select>
  );
}

const subjectTypeOptions = [
  { label: messages.accessTypeFilterPeople, value: "user" },
  {
    label: messages.accessTypeFilterServiceAccounts,
    value: "service_account",
  },
] as const satisfies readonly {
  label: (typeof messages)[keyof typeof messages];
  value: GatewayAccessSubjectType;
}[];

function SubjectTypeFilter({
  onChange,
  value,
}: {
  onChange: (type: GatewayAccessSubjectType | undefined) => void;
  value: GatewayAccessSubjectType | undefined;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const selected = subjectTypeOptions.find((option) => option.value === value);
  const toggle = (toggleRef: React.Ref<MenuToggleElement>) => (
    <MenuToggle
      aria-label={intl.formatMessage(messages.accessTypeFilterLabel)}
      isExpanded={isOpen}
      onClick={() => {
        setIsOpen((open) => !open);
      }}
      ref={toggleRef}
    >
      {intl.formatMessage(
        selected ? selected.label : messages.accessTypeFilterAll,
      )}
    </MenuToggle>
  );
  return (
    <Select
      id="gateway-access-type-filter"
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={(_event, next) => {
        setIsOpen(false);
        onChange(
          next === "all" ? undefined : (next as GatewayAccessSubjectType),
        );
      }}
      selected={value ?? "all"}
      toggle={toggle}
    >
      <SelectList>
        <SelectOption value="all">
          {intl.formatMessage(messages.accessTypeFilterAll)}
        </SelectOption>
        {subjectTypeOptions.map((option) => (
          <SelectOption key={option.value} value={option.value}>
            {intl.formatMessage(option.label)}
          </SelectOption>
        ))}
      </SelectList>
    </Select>
  );
}

function AccessSubjectName({ grant }: { grant: GatewayAccessGrantRecord }) {
  const name = grantDisplayName(grant);
  if (!grant.serviceAccountId) {
    return <>{name}</>;
  }
  return (
    <ServiceAccountName>
      <PlatformServiceAccountLink
        canView={grant.canViewServiceAccount === true}
        serviceAccountId={grant.serviceAccountId}
      >
        {name}
      </PlatformServiceAccountLink>
    </ServiceAccountName>
  );
}

function WorkspaceFilter({
  onChange,
  value,
  workspaces,
}: {
  onChange: (workspace: string | undefined) => void;
  value: string | undefined;
  workspaces: readonly string[];
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const label = value ?? intl.formatMessage(messages.accessWorkspaceFilterAll);
  const toggle = (toggleRef: React.Ref<MenuToggleElement>) => (
    <MenuToggle
      aria-label={intl.formatMessage(messages.accessWorkspaceFilterLabel)}
      isExpanded={isOpen}
      onClick={() => {
        setIsOpen((open) => !open);
      }}
      ref={toggleRef}
    >
      {label}
    </MenuToggle>
  );
  return (
    <Select
      id="gateway-access-workspace-filter"
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={(_event, selected) => {
        setIsOpen(false);
        onChange(selected === "all" ? undefined : (selected as string));
      }}
      selected={value ?? "all"}
      toggle={toggle}
    >
      <SelectList>
        <SelectOption value="all">
          {intl.formatMessage(messages.accessWorkspaceFilterAll)}
        </SelectOption>
        {workspaces.map((workspace) => (
          <SelectOption key={workspace} value={workspace}>
            {workspace}
          </SelectOption>
        ))}
      </SelectList>
    </Select>
  );
}

export interface AccessPageProps {
  collectionState?: GatewayAccessListRequest;
  gatewayId: string;
  isActive?: boolean;
  onCollectionStateChange?: (
    state: GatewayAccessListRequest,
    reason: GatewayCollectionStateChangeReason,
  ) => void;
}

export function AccessPage({
  collectionState,
  gatewayId,
  isActive = true,
  onCollectionStateChange,
}: AccessPageProps) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const [isAddOpen, setIsAddOpen] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [localState, setLocalState] = useState<GatewayAccessListRequest>({
    ...defaultGatewayAccessListRequest,
  });
  const currentState = collectionState ?? localState;
  const debouncedSearch = useDebouncedValue(
    currentState.search.trim(),
    accessSearchDebounceMilliseconds,
  );
  const request = useMemo(
    () => ({ ...currentState, search: debouncedSearch }),
    [currentState, debouncedSearch],
  );
  const access = useQuery({
    enabled: isActive,
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      gateways.listGatewayAccess(gatewayId, request, signal),
    queryKey: accessListQueryKey(gatewayId, request),
    // Follow default-workspace memberships that HyperShell is still adding;
    // stop when every row on the page is ready, failed, or untracked
    // (WEB-ACC-05). The query is disabled while the tab is not active.
    refetchInterval: (query) =>
      query.state.data?.items.some(isDefaultWorkspacePending)
        ? accessDefaultWorkspaceRefreshMilliseconds
        : false,
    retry: (failureCount, error) =>
      failureCount < 1 &&
      (!(error instanceof GatewayOperationError) ||
        error.kind === "unavailable"),
    staleTime: 5_000,
  });
  const page = access.data;
  const capabilities = page?.capabilities;
  // Report each observed default-workspace outcome once (WEB-ACC-05).
  const membershipOutcomes = useDefaultWorkspaceOutcomes({
    isActive,
    query: access,
    toRow: (grant: GatewayAccessGrantRecord) => ({
      key: grant.userId,
      name: grantDisplayName(grant),
      state: grant.role === "user" ? grant.defaultWorkspace : undefined,
    }),
  });
  const canManage = capabilities?.canManageAccess ?? false;
  // Grant access is the toolbar action and, with no grants yet, the next step
  // in the empty state (WEB-GLIS-31). Users who cannot manage access see
  // neither.
  const grantAccessButton = canManage ? (
    <Button
      onClick={() => {
        setIsAddOpen(true);
      }}
      variant="primary"
    >
      {intl.formatMessage(messages.accessGrantAccessOpen)}
    </Button>
  ) : undefined;
  // A workspace filter from a shared URL keeps its control visible, so the
  // reason for the filtered rows stays on screen.
  const showWorkspaceFilter =
    (page?.workspaces.length ?? 0) > 1 || currentState.workspace !== undefined;
  const ownerCount = useMemo(
    () => (page?.items ?? []).filter((item) => item.role === "owner").length,
    [page],
  );

  const changeState = (
    next: GatewayAccessListRequest,
    reason: ResourceTableStateChangeReason,
  ) => {
    if (onCollectionStateChange) {
      onCollectionStateChange(next, reason);
    } else {
      setLocalState(next);
    }
  };
  // A page past the last page of results, for example after the last row of
  // the last page was removed or from a shared URL, moves to the last page
  // (WEB-ACC-03.05). An empty page with matching rows is a page past the end;
  // it shows loading, not the empty state. The move waits for settled results
  // of the current request, so it never uses the previous page that
  // keepPreviousData keeps while a request is in flight.
  const lastAccessPage = Math.max(
    1,
    Math.ceil((page?.total ?? 0) / currentState.size),
  );
  const isPastLastPage = page?.items.length === 0 && page.total > 0;
  const pageExceedsResults =
    isPastLastPage &&
    !access.isFetching &&
    !access.isPlaceholderData &&
    currentState.page > lastAccessPage;
  // Uncontrolled: adjust own state during render, the React-recommended
  // alternative to a setState-in-effect. The new request makes the condition
  // false on the next render, so it runs once and does not loop.
  if (pageExceedsResults && !onCollectionStateChange) {
    setLocalState((previous) => ({ ...previous, page: lastAccessPage }));
  }
  // Controlled: notify the host after render. The host owns the state and
  // replaces the current history entry for a page correction.
  useEffect(() => {
    if (pageExceedsResults && onCollectionStateChange) {
      onCollectionStateChange(
        { ...currentState, page: lastAccessPage },
        "page-correction",
      );
    }
  }, [
    currentState,
    lastAccessPage,
    onCollectionStateChange,
    pageExceedsResults,
  ]);
  const tableState: ResourceTableState = {
    page: currentState.page,
    pageSize: currentState.size,
    query: currentState.search,
    sortColumnId: currentState.sort,
    sortDirection: currentState.order,
  };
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
        sort: isAccessSortField(next.sortColumnId)
          ? next.sortColumnId
          : currentState.sort,
      },
      reason,
    );
  };

  const columns: readonly ResourceTableColumn<GatewayAccessGrantRecord>[] = [
    {
      id: "name",
      label: intl.formatMessage(messages.accessUserName),
      render: (grant) => <AccessSubjectName grant={grant} />,
      width: 35,
    },
    {
      id: "username",
      label: intl.formatMessage(messages.accessUserId),
      // A platform service account row shows its client ID; the console never
      // builds one from service_account_id (WEB-ACC-02).
      render: (grant) => {
        if (!grant.serviceAccountId) {
          return grant.username;
        }
        const clientId = grant.clientId?.trim();
        if (clientId) {
          return clientId;
        }
        return intl.formatMessage(messages.unknownValue);
      },
      width: 25,
    },
    {
      id: "role",
      label: intl.formatMessage(messages.accessRoleColumn),
      render: (grant) =>
        canManage && capabilities ? (
          <Flex
            alignItems={{ default: "alignItemsCenter" }}
            flexWrap={{ default: "nowrap" }}
            spaceItems={{ default: "spaceItemsSm" }}
          >
            <FlexItem>
              <AccessRoleControl
                capabilities={capabilities}
                disabledReason={rowDisabledReason(
                  intl.formatMessage,
                  grant,
                  capabilities,
                  ownerCount,
                )}
                gatewayId={gatewayId}
                grant={grant}
                onActionError={setActionError}
              />
            </FlexItem>
            {grant.role === "user" ? (
              <FlexItem>
                <GrantWorkspaceAccessAction
                  availableWorkspaces={page.workspaces}
                  gatewayId={gatewayId}
                  grant={grant}
                />
              </FlexItem>
            ) : null}
          </Flex>
        ) : (
          roleLabel(intl.formatMessage, grant.role)
        ),
      width: 25,
    },
    {
      id: "workspaces",
      label: intl.formatMessage(messages.accessWorkspacesColumn),
      render: (grant) =>
        grant.role === "user" ? (
          <DefaultWorkspaceCell
            isVisibilityUnavailable={
              page?.workspaceVisibility.status === "unavailable"
            }
            name={grantDisplayName(grant)}
            state={grant.defaultWorkspace}
            workspaces={grant.workspaces}
          />
        ) : (
          intl.formatMessage(messages.adminWorkspaceAccess)
        ),
      // The access list cannot sort by workspaces (GTW-ACC-03).
      sortable: false,
      width: 50,
    },
  ];

  const hasActiveFilters =
    currentState.search.trim().length > 0 ||
    currentState.role !== undefined ||
    currentState.type !== undefined ||
    currentState.workspace !== undefined;

  return (
    <Stack hasGutter>
      <StackItem>
        <Flex
          alignItems={{ default: "alignItemsFlexStart" }}
          justifyContent={{ default: "justifyContentSpaceBetween" }}
        >
          <FlexItem>
            <Title headingLevel="h2" size="xl">
              {intl.formatMessage(messages.accessHeading)}
            </Title>
            <Content component="p">
              {intl.formatMessage(messages.accessDescription)}
            </Content>
          </FlexItem>
          <FlexItem>
            <ResourceRefreshButton
              ariaLabel={intl.formatMessage(messages.accessRefresh)}
              isRefreshing={access.isFetching}
              onRefresh={() => access.refetch()}
            />
          </FlexItem>
        </Flex>
      </StackItem>
      {capabilities && !canManage ? (
        <StackItem>
          <Alert
            isInline
            title={intl.formatMessage(messages.accessViewerReadOnly)}
            variant="info"
          />
        </StackItem>
      ) : null}
      {actionError ? (
        <StackItem>
          <Alert
            actionClose={
              <Button
                onClick={() => {
                  setActionError(null);
                }}
                variant="plain"
              >
                {intl.formatMessage(messages.cancel)}
              </Button>
            }
            isInline
            title={actionError}
            variant="danger"
          />
        </StackItem>
      ) : null}
      {access.isError ? (
        <StackItem>
          <Alert
            actionLinks={
              <Button
                isInline
                onClick={() => void access.refetch()}
                variant="link"
              >
                {intl.formatMessage(messages.retry)}
              </Button>
            }
            isInline
            title={intl.formatMessage(messages.accessLoadError)}
            variant="danger"
          >
            {intl.formatMessage(messages.accessLoadErrorBody)}
          </Alert>
        </StackItem>
      ) : null}
      {page && page.workspaceVisibility.status === "unavailable" ? (
        <StackItem>
          <WorkspaceVisibilityAlert
            onRetry={() => void access.refetch()}
            visibility={page.workspaceVisibility}
          />
        </StackItem>
      ) : null}
      {!page && access.isPending ? (
        <StackItem>
          <Spinner aria-label={intl.formatMessage(messages.accessLoading)} />
        </StackItem>
      ) : null}
      {page ? (
        <StackItem>
          <ResourceTable
            ariaLabel={intl.formatMessage(messages.accessHeading)}
            columns={columns}
            emptyAction={grantAccessButton}
            filterControls={
              <>
                <RoleFilter
                  onChange={(role) => {
                    changeState({ ...currentState, page: 1, role }, "filter");
                  }}
                  value={currentState.role}
                />
                <SubjectTypeFilter
                  onChange={(type) => {
                    changeState({ ...currentState, page: 1, type }, "filter");
                  }}
                  value={currentState.type}
                />
                {showWorkspaceFilter ? (
                  <WorkspaceFilter
                    onChange={(workspace) => {
                      changeState(
                        { ...currentState, page: 1, workspace },
                        "filter",
                      );
                    }}
                    value={currentState.workspace}
                    workspaces={page.workspaces}
                  />
                ) : null}
              </>
            }
            getRowKey={(grant) => grant.userId}
            hasActiveFilters={hasActiveFilters}
            id="gateway-access"
            itemCount={page.total}
            labels={{
              actions: intl.formatMessage(messages.actions),
              clearFilters: intl.formatMessage(messages.clearFilters),
              emptyBody: intl.formatMessage(messages.accessEmptyBody),
              emptyTitle: intl.formatMessage(messages.accessEmptyTitle),
              noResultsBody: intl.formatMessage(messages.accessNoResultsBody),
              noResultsTitle: intl.formatMessage(messages.accessNoResultsTitle),
              resultsCountContext: intl.formatMessage(messages.results),
              searchAriaLabel: intl.formatMessage(messages.accessFindSubjects),
              searchPlaceholder: intl.formatMessage(
                messages.accessFindSubjects,
              ),
            }}
            onClearFilters={() => {
              changeState(
                {
                  ...currentState,
                  page: 1,
                  role: undefined,
                  search: "",
                  type: undefined,
                  workspace: undefined,
                },
                "filter",
              );
            }}
            onStateChange={changeTableState}
            pageSizeOptions={gatewayAccessPageSizes}
            primaryAction={grantAccessButton}
            renderRowAction={
              canManage && capabilities
                ? (grant) => (
                    <AccessRemoveAction
                      disabledReason={rowDisabledReason(
                        intl.formatMessage,
                        grant,
                        capabilities,
                        ownerCount,
                      )}
                      gatewayId={gatewayId}
                      grant={grant}
                    />
                  )
                : undefined
            }
            rows={page.items}
            searchMaxLength={gatewayCollectionSearchMaxLength}
            state={tableState}
            statusContent={
              isPastLastPage && (access.isFetching || pageExceedsResults) ? (
                <Spinner
                  aria-label={intl.formatMessage(messages.accessLoading)}
                />
              ) : undefined
            }
          />
        </StackItem>
      ) : null}
      {isAddOpen && capabilities ? (
        <GrantAccessDialog
          capabilities={capabilities}
          gatewayId={gatewayId}
          isOpen
          onClose={(handoff) => {
            membershipOutcomes.release(handoff);
            setIsAddOpen(false);
          }}
          onMembershipFollow={membershipOutcomes.hold}
        />
      ) : null}
      <DefaultWorkspaceToasts
        onDismiss={membershipOutcomes.dismiss}
        outcomes={membershipOutcomes.outcomes}
      />
    </Stack>
  );
}
