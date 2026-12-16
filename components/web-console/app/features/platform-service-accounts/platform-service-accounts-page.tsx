import {
  ResourceRefreshButton,
  ResourceTable,
  type ResourceTableColumn,
  type ResourceTableState,
  type ResourceTableStateChangeReason,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Button,
  Content,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  Flex,
  FlexItem,
  Label,
  LabelGroup,
  MenuToggle,
  PageSection,
  Select,
  SelectList,
  SelectOption,
  Spinner,
  TextInput,
  Title,
} from "@patternfly/react-core";
import { useEffect, useId, useRef, useState } from "react";
import { useIntl } from "react-intl";
import { Link } from "react-router";

import {
  platformServiceAccountCostCenterInvalidCharacters,
  platformServiceAccountCostCenterMaxLength,
  platformServiceAccountFilterStatuses,
  platformServiceAccountPageSizes,
  platformServiceAccountSearchMaxLength,
  platformServiceAccountSortFields,
  type PlatformServiceAccount,
  type PlatformServiceAccountFilterStatus,
  type PlatformServiceAccountListRequest,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { urlStateNavigateOptions } from "../../lib/url-state";
import {
  PlatformServiceAccountDialogs,
  useEnablePlatformServiceAccount,
  type PlatformServiceAccountDialogCloseReason,
  type PlatformServiceAccountDialogRequest,
} from "./platform-service-account-dialogs";
import { PlatformServiceAccountRowActions } from "./platform-service-account-row-actions";
import {
  PlatformServiceAccountStatus,
  platformServiceAccountStatusLabel,
} from "./platform-service-account-status";
import { hasActivePlatformServiceAccountFilters } from "./platform-service-account-url-state";
import { platformServiceAccountListMessages as messages } from "./platform-service-accounts-list-messages";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import { usePlatformServiceAccountList } from "./use-platform-service-account-list";

const allStatuses = "all";

/** The table's search input, which stays mounted when filters clear. */
const searchInputSelector = "#platform-service-accounts-toolbar input";

export interface PlatformServiceAccountsPageProps {
  costCenterLookupUrl?: string;
  detailHref: (id: string) => string;
  gatewaysHref: string;
  /** Opens a dialog on first render; used by stories. */
  initialDialogRequest?: PlatformServiceAccountDialogRequest;
  isPlatformAdmin: boolean;
  listState: PlatformServiceAccountListRequest;
  onListStateChange: (
    next: PlatformServiceAccountListRequest,
    options: { replace: boolean },
  ) => void;
}

function StatusFilter({
  onChange,
  value,
}: {
  onChange: (status: PlatformServiceAccountFilterStatus | undefined) => void;
  value: PlatformServiceAccountFilterStatus | undefined;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const allLabel = intl.formatMessage(messages.statusFilterAll);
  return (
    <Select
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={(_event, selection) => {
        onChange(
          platformServiceAccountFilterStatuses.find(
            (status) => status === selection,
          ),
        );
        setIsOpen(false);
      }}
      selected={value ?? allStatuses}
      toggle={(toggleRef) => (
        <MenuToggle
          aria-label={intl.formatMessage(messages.statusFilterLabel)}
          isExpanded={isOpen}
          onClick={() => {
            setIsOpen((open) => !open);
          }}
          ref={toggleRef}
        >
          {value ? platformServiceAccountStatusLabel(intl, value) : allLabel}
        </MenuToggle>
      )}
    >
      <SelectList>
        <SelectOption value={allStatuses}>{allLabel}</SelectOption>
        {platformServiceAccountFilterStatuses.map((status) => (
          <SelectOption key={status} value={status}>
            {platformServiceAccountStatusLabel(intl, status)}
          </SelectOption>
        ))}
      </SelectList>
    </Select>
  );
}

/**
 * The platform service account collection page (WEB-PSA-03 to WEB-PSA-06).
 * Search, filters, sort, and paging run on the server through the URL state
 * that the route owns.
 */
export function PlatformServiceAccountsPage({
  costCenterLookupUrl,
  detailHref,
  gatewaysHref,
  initialDialogRequest,
  isPlatformAdmin,
  listState,
  onListStateChange,
}: PlatformServiceAccountsPageProps) {
  const intl = useIntl();
  const headingId = useId();
  const listQuery = usePlatformServiceAccountList(listState);
  const list = listQuery.query;
  const { enable } = useEnablePlatformServiceAccount();
  const [dialogRequest, setDialogRequest] = useState(initialDialogRequest);
  const openerRef = useRef<HTMLElement | null>(null);
  const focusCheckAfterClearRef = useRef(false);
  // The account whose delete closed the dialog; its row leaves the table only
  // when the list refetch completes (WEB-PSA-23).
  const deletedAccountIdRef = useRef<string | undefined>(undefined);
  const hasFilters =
    listState.search !== "" ||
    listState.costCenter !== "" ||
    listState.status !== undefined;
  // The rows on screen can come from an earlier request: previous rows stay
  // while the next request loads, and search waits for the debounce. Show the
  // first-use empty state only when the collection itself is empty, that is
  // the settled result of an unfiltered request has a total of 0 (WEB-PSA-06).
  const showsEarlierResult =
    list.isPlaceholderData ||
    hasActivePlatformServiceAccountFilters(listQuery.request);
  const isEmptyCollection =
    list.data?.total === 0 && !hasFilters && !showsEarlierResult;
  // A page after the last page (a deleted last row, or a shared link) moves to
  // the last page instead of showing an empty table without pagination.
  const total = list.data?.total ?? 0;
  const lastPage = total === 0 ? 1 : Math.ceil(total / listState.size);
  const isPastLastPage =
    !list.isPlaceholderData &&
    list.data?.items.length === 0 &&
    total > 0 &&
    listState.page > lastPage;
  useEffect(() => {
    if (isPastLastPage) {
      onListStateChange(
        { ...listState, page: lastPage },
        urlStateNavigateOptions("page-correction"),
      );
    }
  }, [isPastLastPage, lastPage, listState, onListStateChange]);
  // After clear-all, the unfiltered result can be the empty collection, which
  // removes the toolbar; focus then moves to the page heading (WEB-PSA-23).
  useEffect(() => {
    if (!focusCheckAfterClearRef.current || list.isFetching) {
      return;
    }
    focusCheckAfterClearRef.current = false;
    const active = document.activeElement;
    if (active === null || active === document.body || !active.isConnected) {
      document.getElementById(headingId)?.focus();
    }
  }, [headingId, list.isFetching]);
  // After a row delete, the row and its action menu toggle (the dialog's
  // opener) leave the DOM when the list refetch removes the row, which drops
  // focus to the document body. Then focus moves to the page heading
  // (WEB-PSA-23).
  useEffect(() => {
    const deletedId = deletedAccountIdRef.current;
    if (
      deletedId === undefined ||
      list.isFetching ||
      list.data?.items.some((account) => account.id === deletedId)
    ) {
      return;
    }
    deletedAccountIdRef.current = undefined;
    const active = document.activeElement;
    if (active === null || active === document.body || !active.isConnected) {
      document.getElementById(headingId)?.focus();
    }
  }, [headingId, list.data, list.isFetching]);

  const openDialog = (
    request: PlatformServiceAccountDialogRequest,
    opener?: HTMLElement | null,
  ) => {
    // A row action passes its menu toggle: the menu item that had focus
    // unmounts when the menu closes (WEB-PSA-23.01).
    openerRef.current =
      opener ??
      (document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null);
    setDialogRequest(request);
  };
  const closeDialog = (reason?: PlatformServiceAccountDialogCloseReason) => {
    if (reason === "deleted" && dialogRequest?.kind === "delete") {
      deletedAccountIdRef.current = dialogRequest.account.id;
    }
    setDialogRequest(undefined);
    // Return focus to the opener; when the opener is gone (for example a
    // deleted row), focus the page heading (WEB-PSA-23).
    window.setTimeout(() => {
      const opener = openerRef.current;
      if (opener?.isConnected) {
        opener.focus();
      } else {
        document.getElementById(headingId)?.focus();
      }
    }, 0);
  };
  // A filter change, a chip removal, and Clear all replace the current
  // history entry, so browser Back skips filter edits (WEB-DATA-05).
  const changeFilters = (
    changes: Partial<PlatformServiceAccountListRequest>,
  ) => {
    onListStateChange(
      { ...listState, ...changes, page: 1 },
      urlStateNavigateOptions("filter"),
    );
  };
  const clearFilters = () => {
    onListStateChange(
      { ...listState, costCenter: "", page: 1, search: "", status: undefined },
      urlStateNavigateOptions("filter"),
    );
    // The clear control that had focus can unmount with the filters, so move
    // focus to the search input that stays (WEB-PSA-23).
    focusCheckAfterClearRef.current = true;
    window.setTimeout(() => {
      const search = document.querySelector<HTMLElement>(searchInputSelector);
      search?.focus();
    }, 0);
  };

  const notSet = intl.formatMessage(sharedMessages.notSet);
  const columns: ResourceTableColumn<PlatformServiceAccount>[] = [
    {
      id: "name",
      label: intl.formatMessage(messages.columnName),
      render: (account) => (
        <Link to={detailHref(account.id)}>{account.name}</Link>
      ),
    },
    {
      id: "status",
      label: intl.formatMessage(messages.columnStatus),
      render: (account) => (
        <PlatformServiceAccountStatus status={account.status} />
      ),
    },
    {
      id: "costCenter",
      label: intl.formatMessage(messages.columnCostCenter),
      render: (account) => account.costCenter ?? notSet,
      sortable: false,
    },
    ...(isPlatformAdmin
      ? [
          {
            id: "owners",
            label: intl.formatMessage(messages.columnOwners),
            render: (account: PlatformServiceAccount) =>
              intl.formatList(
                account.owners.map((owner) => owner.name ?? owner.username),
              ),
            sortable: false,
          },
        ]
      : []),
    {
      id: "created_at",
      label: intl.formatMessage(messages.columnCreated),
      render: (account) =>
        Number.isNaN(Date.parse(account.createdAt))
          ? intl.formatMessage(sharedMessages.unknownValue)
          : intl.formatDate(account.createdAt, { dateStyle: "medium" }),
    },
  ];

  const tableState: ResourceTableState = {
    page: listState.page,
    pageSize: listState.size,
    query: listState.search,
    sortColumnId: listState.sort,
    sortDirection: listState.order,
  };
  const changeTableState = (
    state: ResourceTableState,
    reason: ResourceTableStateChangeReason,
  ) => {
    onListStateChange(
      {
        ...listState,
        order: state.sortDirection,
        page: state.page,
        search: state.query,
        size:
          platformServiceAccountPageSizes.find(
            (size) => size === state.pageSize,
          ) ?? listState.size,
        sort:
          platformServiceAccountSortFields.find(
            (field) => field === state.sortColumnId,
          ) ?? listState.sort,
      },
      urlStateNavigateOptions(reason),
    );
  };

  const createButton = (
    <Button
      onClick={() => {
        openDialog({ kind: "create" });
      }}
      variant="primary"
    >
      {intl.formatMessage(messages.createAction)}
    </Button>
  );

  const removeFilterLabel = (value: string) =>
    intl.formatMessage(messages.removeFilter, { value });
  const chips =
    listState.status !== undefined || listState.costCenter !== "" ? (
      <Flex
        alignItems={{ default: "alignItemsCenter" }}
        aria-label={intl.formatMessage(messages.activeFilters)}
        gap={{ default: "gapSm" }}
        role="group"
      >
        {listState.status !== undefined ? (
          <FlexItem>
            <LabelGroup categoryName={intl.formatMessage(messages.chipStatus)}>
              <Label
                closeBtnAriaLabel={removeFilterLabel(
                  platformServiceAccountStatusLabel(intl, listState.status),
                )}
                onClose={() => {
                  changeFilters({ status: undefined });
                }}
              >
                {platformServiceAccountStatusLabel(intl, listState.status)}
              </Label>
            </LabelGroup>
          </FlexItem>
        ) : null}
        {listState.costCenter !== "" ? (
          <FlexItem>
            <LabelGroup
              categoryName={intl.formatMessage(messages.chipCostCenter)}
            >
              <Label
                closeBtnAriaLabel={removeFilterLabel(listState.costCenter)}
                onClose={() => {
                  changeFilters({ costCenter: "" });
                }}
              >
                {listState.costCenter}
              </Label>
            </LabelGroup>
          </FlexItem>
        ) : null}
        <FlexItem>
          <Button isInline onClick={clearFilters} variant="link">
            {intl.formatMessage(messages.clearAllFilters)}
          </Button>
        </FlexItem>
      </Flex>
    ) : undefined;

  const filterControls = (
    <Flex gap={{ default: "gapSm" }} flexWrap={{ default: "wrap" }}>
      <FlexItem>
        <StatusFilter
          onChange={(status) => {
            changeFilters({ status });
          }}
          value={listState.status}
        />
      </FlexItem>
      <FlexItem>
        <TextInput
          aria-label={intl.formatMessage(messages.costCenterFilterLabel)}
          maxLength={platformServiceAccountCostCenterMaxLength}
          onChange={(_event, value) => {
            // A cost center has only letters, digits, `.`, `_`, and `-`
            // (PLAT-PSA), so other characters are dropped as they are typed
            // or pasted, and the value is bounded (UIS-PERF-02 rule 1).
            changeFilters({
              costCenter: value
                .replace(platformServiceAccountCostCenterInvalidCharacters, "")
                .slice(0, platformServiceAccountCostCenterMaxLength),
            });
          }}
          placeholder={intl.formatMessage(messages.costCenterFilterPlaceholder)}
          type="search"
          value={listState.costCenter}
        />
      </FlexItem>
    </Flex>
  );

  const loadError = list.isError ? (
    <Alert
      actionLinks={
        <AlertActionLink
          onClick={() => {
            void list.refetch();
          }}
        >
          {intl.formatMessage(messages.retry)}
        </AlertActionLink>
      }
      isInline
      title={intl.formatMessage(messages.loadErrorTitle)}
      variant="danger"
    >
      {intl.formatMessage(messages.loadErrorBody)}
    </Alert>
  ) : null;

  const loading = (
    <EmptyState
      headingLevel="h2"
      titleText={intl.formatMessage(messages.loading)}
      variant="sm"
    >
      <EmptyStateBody>
        <Spinner aria-label={intl.formatMessage(messages.loading)} />
      </EmptyStateBody>
    </EmptyState>
  );

  let body: React.ReactNode;
  if (list.data === undefined) {
    body = list.isError ? loadError : loading;
  } else if (
    isPastLastPage ||
    (list.isPlaceholderData &&
      list.data.items.length === 0 &&
      list.data.total > 0)
  ) {
    // The effect above is moving to the last page, or the next page of a
    // non-empty collection is loading behind an empty earlier page.
    body = loading;
  } else if (isEmptyCollection) {
    body = (
      <>
        {loadError}
        <EmptyState
          headingLevel="h2"
          titleText={intl.formatMessage(messages.emptyTitle)}
          variant="sm"
        >
          <EmptyStateBody>
            {intl.formatMessage(messages.emptyBody)}
          </EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>{createButton}</EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      </>
    );
  } else {
    const searchLabel = intl.formatMessage(messages.searchLabel);
    body = (
      <>
        {loadError}
        <ResourceTable
          ariaLabel={intl.formatMessage(messages.tableLabel)}
          banner={chips}
          columns={columns}
          filterControls={filterControls}
          getRowKey={(account) => account.id}
          hasActiveFilters={
            hasFilters || (showsEarlierResult && list.data.items.length === 0)
          }
          id="platform-service-accounts"
          itemCount={list.data.total}
          labels={{
            actions: intl.formatMessage(messages.columnActions),
            clearFilters: intl.formatMessage(messages.clearAllFilters),
            emptyBody: intl.formatMessage(messages.emptyBody),
            emptyTitle: intl.formatMessage(messages.emptyTitle),
            noResultsBody: intl.formatMessage(messages.noResultsBody),
            noResultsTitle: intl.formatMessage(messages.noResultsTitle),
            resultsCountContext: intl.formatMessage(
              messages.resultsCountContext,
            ),
            searchAriaLabel: searchLabel,
            searchPlaceholder: searchLabel,
          }}
          onClearFilters={clearFilters}
          onStateChange={changeTableState}
          pageSizeOptions={platformServiceAccountPageSizes}
          primaryAction={createButton}
          renderRowAction={(account) => (
            <PlatformServiceAccountRowActions
              account={account}
              detailHref={detailHref}
              onEnable={enable}
              onRequest={openDialog}
            />
          )}
          rows={list.data.items}
          searchMaxLength={platformServiceAccountSearchMaxLength}
          state={tableState}
        />
      </>
    );
  }

  return (
    <>
      <PageSection>
        <Flex
          alignItems={{ default: "alignItemsCenter" }}
          justifyContent={{ default: "justifyContentSpaceBetween" }}
        >
          <FlexItem>
            <Title headingLevel="h1" id={headingId} tabIndex={-1}>
              {intl.formatMessage(sharedMessages.pageTitle)}
            </Title>
          </FlexItem>
          <FlexItem>
            <ResourceRefreshButton
              ariaLabel={intl.formatMessage(messages.refresh)}
              isRefreshing={list.isFetching}
              onRefresh={() => list.refetch()}
            />
          </FlexItem>
        </Flex>
        <Content component="p">
          {intl.formatMessage(messages.intro, {
            link: (chunks: React.ReactNode) => (
              <Link to={gatewaysHref}>{chunks}</Link>
            ),
          })}
        </Content>
      </PageSection>
      <PageSection isFilled variant="secondary">
        {body}
      </PageSection>
      <PlatformServiceAccountDialogs
        costCenterLookupUrl={costCenterLookupUrl}
        detailHref={detailHref}
        onClose={closeDialog}
        request={dialogRequest}
      />
    </>
  );
}
