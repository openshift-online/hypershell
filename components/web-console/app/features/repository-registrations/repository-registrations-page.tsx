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
  Title,
} from "@patternfly/react-core";
import { useEffect, useId, useRef, useState } from "react";
import { useIntl } from "react-intl";
import { Link, useNavigate } from "react-router";

import {
  repositoryRegistrationPageSizes,
  repositoryRegistrationSearchMaxLength,
  repositoryRegistrationSortFields,
  repositoryVerificationStates,
  type RepositoryRegistration,
  type RepositoryRegistrationListRequest,
  type RepositoryVerificationState as VerificationState,
} from "../../application/repository-registrations/repository-registration-types";
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import { RepositoryRegisterDialog } from "./repository-registration-register-dialog";
import { repositoryRegisterMessages as registerMessages } from "./repository-registration-register-messages";
import {
  RepositoryVerificationState,
  repositoryVerificationReasonLabel,
  repositoryVerificationStateLabel,
} from "./repository-registration-status";
import { hasActiveRepositoryRegistrationFilters } from "./repository-registration-url-state";
import { useRepositoryRegistrationAccess } from "./use-repository-registration-access";
import { useRepositoryRegistrationList } from "./use-repository-registrations";

const allStates = "all";
/** The table's search input, which stays mounted when filters clear. */
const searchInputSelector = "#repository-registrations-toolbar input";

export interface RepositoryRegistrationsPageProps {
  detailHref: (id: string) => string;
  listState: RepositoryRegistrationListRequest;
  onListStateChange: (
    next: RepositoryRegistrationListRequest,
    options: { replace: boolean },
  ) => void;
}

/** The repository shown in the table: the forge name, else the URL path. */
export function repositoryDisplayName(
  repository: Pick<RepositoryRegistration, "forgeFullName" | "url">,
): string {
  if (repository.forgeFullName !== "") {
    return repository.forgeFullName;
  }
  try {
    return new URL(repository.url).pathname.replace(/^\//u, "");
  } catch {
    return repository.url;
  }
}

function StateFilter({
  onChange,
  value,
}: {
  onChange: (state: VerificationState | undefined) => void;
  value: VerificationState | undefined;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const allLabel = intl.formatMessage(messages.stateFilterAll);
  return (
    <Select
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={(_event, selection) => {
        onChange(
          repositoryVerificationStates.find((state) => state === selection),
        );
        setIsOpen(false);
      }}
      selected={value ?? allStates}
      toggle={(toggleRef) => (
        <MenuToggle
          aria-label={intl.formatMessage(messages.stateFilterLabel)}
          isExpanded={isOpen}
          onClick={() => {
            setIsOpen((open) => !open);
          }}
          ref={toggleRef}
        >
          {value ? repositoryVerificationStateLabel(intl, value) : allLabel}
        </MenuToggle>
      )}
    >
      <SelectList>
        <SelectOption value={allStates}>{allLabel}</SelectOption>
        {repositoryVerificationStates.map((state) => (
          <SelectOption key={state} value={state}>
            {repositoryVerificationStateLabel(intl, state)}
          </SelectOption>
        ))}
      </SelectList>
    </Select>
  );
}

/**
 * The repository registrations collection page (WEB-REPO-03). Search, the
 * state filter, sort, and paging run on the server through the URL state that
 * the route owns. Collection states follow WEB-PSA-06. The rows and the total
 * are those of the API response, which has only the registrations visible to
 * the user (PLAT-DATA-41); the page never hides or counts rows itself.
 */
export function RepositoryRegistrationsPage({
  detailHref,
  listState,
  onListStateChange,
}: RepositoryRegistrationsPageProps) {
  const intl = useIntl();
  const headingId = useId();
  const access = useRepositoryRegistrationAccess();
  const listQuery = useRepositoryRegistrationList(listState);
  const list = listQuery.query;
  const focusCheckAfterClearRef = useRef(false);
  const navigate = useNavigate();
  const [isRegisterOpen, setIsRegisterOpen] = useState(false);
  const registerOpenerRef = useRef<HTMLElement | null>(null);
  const hasFilters = hasActiveRepositoryRegistrationFilters(listState);
  // The rows on screen can come from an earlier request: previous rows stay
  // while the next request loads, and search waits for the debounce. Show the
  // Empty state only for the settled result of an unfiltered request whose
  // total is 0 (WEB-PSA-06).
  const showsEarlierResult =
    list.isPlaceholderData ||
    hasActiveRepositoryRegistrationFilters(listQuery.request);
  const isEmptyCollection =
    list.data?.total === 0 && !hasFilters && !showsEarlierResult;
  // A page after the last page moves to the last page that has rows
  // (WEB-REPO-03.03, WEB-PSA-06).
  const total = list.data?.total ?? 0;
  const lastPage = total === 0 ? 1 : Math.ceil(total / listState.size);
  const isPastLastPage =
    !list.isPlaceholderData &&
    list.data?.items.length === 0 &&
    total > 0 &&
    listState.page > lastPage;
  useEffect(() => {
    if (isPastLastPage) {
      onListStateChange({ ...listState, page: lastPage }, { replace: true });
    }
  }, [isPastLastPage, lastPage, listState, onListStateChange]);
  // After clear-all, the unfiltered result can be the Empty state, which
  // removes the toolbar; focus then moves to the page heading (WEB-PSA-06).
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

  const changeFilters = (
    changes: Partial<RepositoryRegistrationListRequest>,
    replace: boolean,
  ) => {
    onListStateChange({ ...listState, ...changes, page: 1 }, { replace });
  };
  const clearFilters = () => {
    onListStateChange(
      { ...listState, page: 1, search: "", state: undefined },
      { replace: false },
    );
    focusCheckAfterClearRef.current = true;
    window.setTimeout(() => {
      document.querySelector<HTMLElement>(searchInputSelector)?.focus();
    }, 0);
  };

  // The register action (WEB-REPO-12). The page renders only behind the
  // access gate of WEB-REPO-01, whose session-role function is also the
  // create rule (PLAT-DATA-41), so every user who sees the page sees the
  // action. The API server stays the authorization boundary.
  const registerButton = (
    <Button
      onClick={(event) => {
        registerOpenerRef.current = event.currentTarget;
        setIsRegisterOpen(true);
      }}
      variant="primary"
    >
      {intl.formatMessage(registerMessages.action)}
    </Button>
  );
  const closeRegister = () => {
    setIsRegisterOpen(false);
    // Return focus to the action that opened the form; when it is gone (for
    // example the Empty state became the table), focus the page heading.
    window.setTimeout(() => {
      const opener = registerOpenerRef.current;
      if (opener?.isConnected) {
        opener.focus();
      } else {
        document.getElementById(headingId)?.focus();
      }
    }, 0);
  };
  const openRegistration = (repository: RepositoryRegistration) => {
    // The route change moves focus to the detail page heading (UIS-A11Y-03).
    setIsRegisterOpen(false);
    void navigate(detailHref(repository.id));
  };
  // A platform admin, and no-auth development mode, see every registration;
  // any other user sees only the registrations that the user registered or
  // owns, so the Empty state says so (WEB-REPO-03, WEB-REPO-03.04).
  const seesEveryRegistration = access.isPlatformAdmin || access.isAuthDisabled;
  const emptyTitle = intl.formatMessage(
    seesEveryRegistration ? messages.emptyTitle : messages.emptyOwnTitle,
  );
  const emptyBody = intl.formatMessage(
    seesEveryRegistration ? messages.emptyBody : messages.emptyOwnBody,
  );

  const unknown = intl.formatMessage(messages.unknownValue);
  const columns: ResourceTableColumn<RepositoryRegistration>[] = [
    {
      id: "name",
      label: intl.formatMessage(messages.columnName),
      render: (repository) => (
        <Link to={detailHref(repository.id)}>{repository.name}</Link>
      ),
    },
    {
      id: "repository",
      label: intl.formatMessage(messages.columnRepository),
      render: repositoryDisplayName,
      sortable: false,
    },
    {
      id: "state",
      label: intl.formatMessage(messages.columnState),
      render: (repository) => (
        <RepositoryVerificationState state={repository.verificationState} />
      ),
      sortable: false,
    },
    {
      id: "reason",
      label: intl.formatMessage(messages.columnReason),
      render: (repository) =>
        repository.verificationReason === ""
          ? unknown
          : repositoryVerificationReasonLabel(
              intl,
              repository.verificationReason,
            ),
      sortable: false,
    },
    {
      id: "registrant",
      label: intl.formatMessage(messages.columnRegistrant),
      render: (repository) =>
        repository.registrant === ""
          ? intl.formatMessage(messages.registrantNone)
          : repository.registrant,
      sortable: false,
    },
    {
      id: "created_at",
      label: intl.formatMessage(messages.columnCreated),
      render: (repository) =>
        Number.isNaN(Date.parse(repository.createdAt))
          ? unknown
          : intl.formatDate(repository.createdAt, { dateStyle: "medium" }),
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
    const search = state.query.slice(0, repositoryRegistrationSearchMaxLength);
    onListStateChange(
      {
        ...listState,
        order: state.sortDirection,
        page: search === listState.search ? state.page : 1,
        search,
        size:
          repositoryRegistrationPageSizes.find(
            (size) => size === state.pageSize,
          ) ?? listState.size,
        sort:
          repositoryRegistrationSortFields.find(
            (field) => field === state.sortColumnId,
          ) ?? listState.sort,
      },
      { replace: reason === "filter" },
    );
  };

  const chips =
    listState.state !== undefined ? (
      <Flex
        alignItems={{ default: "alignItemsCenter" }}
        aria-label={intl.formatMessage(messages.activeFilters)}
        gap={{ default: "gapSm" }}
        role="group"
      >
        <FlexItem>
          <LabelGroup categoryName={intl.formatMessage(messages.chipState)}>
            <Label
              closeBtnAriaLabel={intl.formatMessage(messages.removeFilter, {
                value: repositoryVerificationStateLabel(intl, listState.state),
              })}
              onClose={() => {
                changeFilters({ state: undefined }, false);
              }}
            >
              {repositoryVerificationStateLabel(intl, listState.state)}
            </Label>
          </LabelGroup>
        </FlexItem>
        <FlexItem>
          <Button isInline onClick={clearFilters} variant="link">
            {intl.formatMessage(messages.clearAllFilters)}
          </Button>
        </FlexItem>
      </Flex>
    ) : undefined;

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
    body = loading;
  } else if (isEmptyCollection) {
    body = (
      <>
        {loadError}
        <EmptyState headingLevel="h2" titleText={emptyTitle} variant="sm">
          <EmptyStateBody>{emptyBody}</EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>{registerButton}</EmptyStateActions>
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
          filterControls={
            <StateFilter
              onChange={(state) => {
                changeFilters({ state }, false);
              }}
              value={listState.state}
            />
          }
          getRowKey={(repository) => repository.id}
          hasActiveFilters={
            hasFilters || (showsEarlierResult && list.data.items.length === 0)
          }
          id="repository-registrations"
          itemCount={list.data.total}
          labels={{
            actions: intl.formatMessage(messages.columnActions),
            clearFilters: intl.formatMessage(messages.clearAllFilters),
            emptyBody,
            emptyTitle,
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
          pageSizeOptions={repositoryRegistrationPageSizes}
          primaryAction={registerButton}
          rows={list.data.items}
          searchMaxLength={repositoryRegistrationSearchMaxLength}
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
              {intl.formatMessage(messages.pageTitle)}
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
        <Content component="p">{intl.formatMessage(messages.intro)}</Content>
      </PageSection>
      <PageSection isFilled variant="secondary">
        {body}
      </PageSection>
      {isRegisterOpen ? (
        <RepositoryRegisterDialog
          detailHref={detailHref}
          onClose={closeRegister}
          onRegistered={openRegistration}
        />
      ) : null}
    </>
  );
}
