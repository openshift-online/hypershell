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
import { useMemo, useState } from "react";
import { useIntl } from "react-intl";

import {
  defaultGatewayAccessListRequest,
  gatewayAccessPageSizes,
  GatewayOperationError,
  type GatewayAccessGrantRecord,
  type GatewayAccessListRequest,
  type GatewayAccessRole,
  type GatewayAccessSubjectType,
} from "../application/gateway-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { messages } from "../messages";
import { PlatformServiceAccountLink } from "../shared/host-link";
import { ResourceRefreshButton } from "../shared/resource-refresh-button";
import { ServiceAccountName } from "../shared/service-account-marker";
import {
  ResourceTable,
  type ResourceTableColumn,
  type ResourceTableState,
  type ResourceTableStateChangeReason,
} from "../shared/resource-table";
import { WorkspaceList } from "../shared/workspace-list";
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
  DefaultWorkspaceStatus,
  isDefaultWorkspacePending,
} from "./default-workspace-status";
import { GrantAccessDialog } from "./grant-access-dialog";
import { GrantWorkspaceAccessAction } from "./workspace-access-command";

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
    reason: ResourceTableStateChangeReason,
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
        page: next.page,
        search: next.query,
        size: next.pageSize,
      },
      reason,
    );
  };

  const columns: readonly ResourceTableColumn<GatewayAccessGrantRecord>[] = [
    {
      id: "name",
      label: intl.formatMessage(messages.accessUserName),
      render: (grant) => <AccessSubjectName grant={grant} />,
      sortable: false,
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
        return intl.formatMessage(messages.notAvailable);
      },
      sortable: false,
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
      sortable: false,
      width: 25,
    },
    {
      id: "workspaces",
      label: intl.formatMessage(messages.accessWorkspacesColumn),
      render: (grant) => {
        if (grant.role !== "user") {
          return intl.formatMessage(messages.adminWorkspaceAccess);
        }
        const workspaces =
          page?.workspaceVisibility.status === "unavailable" ? (
            intl.formatMessage(messages.workspacesUnavailable)
          ) : (
            <WorkspaceList
              emptyLabel={intl.formatMessage(messages.noWorkspaces)}
              workspaces={grant.workspaces}
            />
          );
        // The membership state comes from the database, so it shows even
        // when workspace memberships cannot be read (WEB-ACC-05).
        return grant.defaultWorkspace ? (
          <Stack hasGutter>
            <StackItem>{workspaces}</StackItem>
            <StackItem>
              <DefaultWorkspaceStatus state={grant.defaultWorkspace} />
            </StackItem>
          </Stack>
        ) : (
          workspaces
        );
      },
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
                {page.workspaces.length > 1 ? (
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
            state={tableState}
          />
        </StackItem>
      ) : null}
      {isAddOpen && capabilities ? (
        <GrantAccessDialog
          capabilities={capabilities}
          gatewayId={gatewayId}
          isOpen
          onClose={() => {
            setIsAddOpen(false);
          }}
        />
      ) : null}
    </Stack>
  );
}
