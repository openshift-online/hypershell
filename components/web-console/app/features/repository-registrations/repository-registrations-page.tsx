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

import { repositoryRegistrationPath } from "../../application/repository-registrations/repository-registration-delete";
import {
  repositoryRegistrationPageSizes,
  repositoryRegistrationSearchMaxLength,
  repositoryRegistrationSortFields,
  repositoryVerificationStates,
  type RepositoryRegistration,
  type RepositoryRegistrationListRequest,
  type RepositoryVerificationState as VerificationState,
} from "../../application/repository-registrations/repository-registration-types";
import { urlStateNavigateOptions } from "../../lib/url-state";
import { RepositoryImportProblemsCell } from "./repository-registration-import";
import { repositoryImportMessages as importMessages } from "./repository-registration-import-messages";
import { repositoryRegistrationMessages as messages } from "./repository-registration-messages";
import { RepositoryRegisterDialog } from "./repository-registration-register-dialog";
import { repositoryRegisterMessages as registerMessages } from "./repository-registration-register-messages";
import {
  RepositoryVerificationState,
  repositoryVerificationReasonLabel,
  repositoryVerificationStateLabel,
} from "./repository-registration-status";
import { hasActiveRepositoryRegistrationFilters } from "./repository-registration-url-state";
import {
  RepositoryRegistrationDeleteModal,
  type RepositoryDeleteCloseReason,
} from "./repository-registration-delete-modal";
import { RepositoryRegistrationRowActions } from "./repository-registration-row-actions";
import {
  useRepositoryDeleteRule,
  useRepositoryRegistrationAccess,
} from "./use-repository-registration-access";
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
  return repositoryRegistrationPath(repository);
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
  const mayDelete = useRepositoryDeleteRule();
  const [deleting, setDeleting] = useState<RepositoryRegistration>();
  const openerRef = useRef<HTMLElement | null>(null);
  // The registration whose delete closed the modal; its row leaves the table
  // only when the list refetch completes (WEB-REPO-10).
  const deletedIdRef = useRef<string | undefined>(undefined);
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
      onListStateChange(
        { ...listState, page: lastPage },
        urlStateNavigateOptions("page-correction"),
      );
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
  // After a row delete, the row and its menu toggle (the opener) leave the
  // DOM when the list refetch removes the row, which drops focus to the
  // document body. Then focus moves to the page heading (WEB-REPO-10).
  useEffect(() => {
    const deletedId = deletedIdRef.current;
    if (
      deletedId === undefined ||
      list.isFetching ||
      list.data?.items.some((repository) => repository.id === deletedId)
    ) {
      return;
    }
    deletedIdRef.current = undefined;
    const active = document.activeElement;
    if (active === null || active === document.body || !active.isConnected) {
      document.getElementById(headingId)?.focus();
    }
  }, [headingId, list.data, list.isFetching]);

  const openDelete = (
    repository: RepositoryRegistration,
    opener: HTMLElement | null,
  ) => {
    // The menu item that had focus unmounts when the menu closes, so the
    // opener is the row's menu toggle (WEB-REPO-10).
    openerRef.current = opener;
    setDeleting(repository);
  };
  const closeDelete = (reason?: RepositoryDeleteCloseReason) => {
    if (reason === "deleted" && deleting !== undefined) {
      deletedIdRef.current = deleting.id;
    }
    setDeleting(undefined);
    // Return focus to the opener; when the opener is gone, focus the page
    // heading (WEB-REPO-10).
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
    changes: Partial<RepositoryRegistrationListRequest>,
  ) => {
    onListStateChange(
      { ...listState, ...changes, page: 1 },
      urlStateNavigateOptions("filter"),
    );
  };
  const clearFilters = () => {
    onListStateChange(
      { ...listState, page: 1, search: "", state: undefined },
      urlStateNavigateOptions("filter"),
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
      id: "import_problems",
      label: intl.formatMessage(importMessages.columnImportProblems),
      render: (repository) => (
        <RepositoryImportProblemsCell
          detailHref={detailHref(repository.id)}
          repository={repository}
        />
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
      urlStateNavigateOptions(reason),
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
                changeFilters({ state: undefined });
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
                changeFilters({ state });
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
          renderRowAction={(repository) =>
            mayDelete(repository) ? (
              <RepositoryRegistrationRowActions
                name={repository.name}
                onRequest={openDelete}
                repository={repository}
              />
            ) : null
          }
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
      {deleting === undefined ? null : (
        <RepositoryRegistrationDeleteModal
          entryPoint="row"
          key={deleting.id}
          onClose={closeDelete}
          repository={deleting}
        />
      )}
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
