import {
  Button,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  EmptyStateVariant,
  Pagination,
  SearchInput,
  Toolbar,
  ToolbarContent,
  ToolbarGroup,
  ToolbarItem,
} from "@patternfly/react-core";
import {
  Table,
  Tbody,
  Td,
  Th,
  Thead,
  Tr,
  type ThProps,
} from "@patternfly/react-table";

import styles from "./resource-table.module.css";

export interface ResourceTableColumn<Row> {
  id: string;
  label: string;
  render: (row: Row) => React.ReactNode;
  sortable?: boolean;
  width?: ThProps["width"];
}

export interface ResourceTableState {
  page: number;
  pageSize: number;
  query: string;
  sortColumnId: string;
  sortDirection: "asc" | "desc";
}

export type ResourceTableStateChangeReason =
  "filter" | "page" | "page-size" | "sort";

/**
 * Why a gateway collection asks its host to change the collection state. The
 * table reasons come from the user; "page-correction" means the collection
 * moved a page past the last page of results to the last page, so the host
 * replaces the current history entry instead of adding one (WEB-DATA-05).
 */
export type GatewayCollectionStateChangeReason =
  ResourceTableStateChangeReason | "page-correction";

interface ResourceTableLabels {
  actions: string;
  clearFilters: string;
  emptyBody: string;
  emptyTitle: string;
  noResultsBody: string;
  noResultsTitle: string;
  resultsCountContext: string;
  searchAriaLabel: string;
  searchPlaceholder: string;
}

interface ResourceTableProps<Row> {
  ariaLabel: string;
  // Content rendered between the toolbar and the table, e.g. a bulk-action
  // results banner. Rendered in every row state so it survives a refetch.
  banner?: React.ReactNode;
  // Bulk-action controls (e.g. Delete, Clear selection) placed in the primary
  // toolbar row after the filters.
  bulkActions?: React.ReactNode;
  // Header bulk-selection control placed at the start of the primary toolbar
  // row, before the search input.
  bulkSelect?: React.ReactNode;
  columns: readonly ResourceTableColumn<Row>[];
  /**
   * The next step for a list with no items yet, for example a create action
   * (WEB-GLIS-31). Shown in the empty state only when no search or filter is
   * active; a filtered empty result offers Clear all filters instead.
   */
  emptyAction?: React.ReactNode;
  /**
   * Controls rendered inline on the first toolbar row, alongside the search
   * input and the primary action (for example an additional list filter).
   */
  filterControls?: React.ReactNode;
  getRowKey: (row: Row) => React.Key;
  hasActiveFilters?: boolean;
  id: string;
  itemCount: number;
  labels: ResourceTableLabels;
  onStateChange: (
    state: ResourceTableState,
    reason: ResourceTableStateChangeReason,
  ) => void;
  onClearFilters?: () => void;
  pageSizeOptions: readonly number[];
  primaryAction?: React.ReactNode;
  renderRowAction?: (row: Row) => React.ReactNode;
  // When provided, a leading selection column is rendered and this returns the
  // per-row selection control. The caller owns selection state.
  renderRowSelection?: (row: Row) => React.ReactNode;
  rows: readonly Row[];
  /**
   * Longest search text the input accepts. A caller that sends the search in a
   * request URL sets it to keep the URL bounded (UIS-PERF-02 rule 1). Longer
   * input, including pasted text, is cut to this length.
   */
  searchMaxLength?: number;
  /**
   * Controls rendered on a second toolbar row directly below the first row,
   * for a persistent list filter that reads as its own row (for example the
   * gateway ownership switch, per WEB-UIEX-07). The whole row is omitted when
   * this is not provided, so no empty toolbar row remains.
   */
  secondaryFilterControls?: React.ReactNode;
  // Screen-reader heading for the leading selection column.
  selectionColumnLabel?: string;
  /**
   * Whether to show pagination controls below the table. Defaults to true for
   * long lists (WEB-GLIS-02.03). Set to false for tables in space-constrained
   * layouts where only top pagination is desired.
   */
  showBottomPagination?: boolean;
  /**
   * Whether to show any pagination control. Defaults to true. A bounded list
   * that the caller shows unpaged, such as the Owners tab of a platform
   * service account (WEB-PSA-18), sets it to false, which hides both the top
   * and the bottom pagination.
   */
  showPagination?: boolean;
  /**
   * Whether to show the search input. Defaults to true. A collection with no
   * search, such as the CI trusts of one gateway (WEB-CIT-02), sets it to
   * false.
   */
  showSearch?: boolean;
  state: ResourceTableState;
  /**
   * Content that replaces the table region (the table, its pagination, and the
   * empty state) while the rows are not available, for example a loading or
   * load failure state (WEB-GLIS-30). The toolbar and the banner stay
   * rendered, so the page keeps its primary action. Pass `undefined` when
   * there is no status; any other value, including `false`, hides the table.
   */
  statusContent?: React.ReactNode;
}

export function ResourceTable<Row>({
  ariaLabel,
  banner,
  bulkActions,
  bulkSelect,
  columns,
  emptyAction,
  filterControls,
  getRowKey,
  hasActiveFilters,
  id,
  itemCount,
  labels,
  onStateChange,
  onClearFilters,
  pageSizeOptions,
  primaryAction,
  renderRowAction,
  renderRowSelection,
  rows,
  searchMaxLength,
  secondaryFilterControls,
  selectionColumnLabel,
  showBottomPagination = true,
  showPagination = true,
  showSearch = true,
  state,
  statusContent,
}: ResourceTableProps<Row>) {
  // A sort that is not a sortable column, such as a default server sort with
  // no column, marks no column header as the active sort.
  const sortColumnIndex = columns.findIndex(
    ({ id: columnId, sortable }) =>
      sortable !== false && columnId === state.sortColumnId,
  );
  const activeSortIndex = sortColumnIndex === -1 ? undefined : sortColumnIndex;
  const hasFilter = hasActiveFilters ?? state.query.trim().length > 0;

  const getSortParams = (columnIndex: number): ThProps["sort"] => ({
    columnIndex,
    onSort: (_event, index, direction) => {
      const column = columns[index];
      if (column) {
        onStateChange(
          {
            ...state,
            page: 1,
            sortColumnId: column.id,
            sortDirection: direction,
          },
          "sort",
        );
      }
    },
    sortBy: {
      direction: state.sortDirection,
      index: activeSortIndex,
    },
  });

  const clearFilter = () => {
    if (onClearFilters) {
      onClearFilters();
    } else {
      onStateChange({ ...state, page: 1, query: "" }, "filter");
    }
  };

  const topPagination = showPagination ? (
    <ToolbarItem
      align={{ default: "alignStart", md: "alignEnd" }}
      variant="pagination"
    >
      <Pagination
        isCompact
        itemCount={itemCount}
        onSetPage={(_event, nextPage) => {
          onStateChange({ ...state, page: nextPage }, "page");
        }}
        onPerPageSelect={(_event, nextPageSize) => {
          onStateChange(
            { ...state, page: 1, pageSize: nextPageSize },
            "page-size",
          );
        }}
        page={state.page}
        perPage={state.pageSize}
        perPageOptions={pageSizeOptions.map((value) => ({
          title: String(value),
          value,
        }))}
        titles={{
          paginationAriaLabel: `${ariaLabel} top pagination`,
        }}
        widgetId={`${id}-pagination`}
      />
    </ToolbarItem>
  ) : null;

  return (
    <>
      <Toolbar id={`${id}-toolbar`}>
        <ToolbarContent rowWrap={{ default: "wrap", md: "nowrap" }}>
          {bulkSelect ? <ToolbarItem>{bulkSelect}</ToolbarItem> : null}
          {showSearch ? (
            <ToolbarItem>
              <SearchInput
                aria-label={labels.searchAriaLabel}
                inputProps={
                  searchMaxLength === undefined
                    ? undefined
                    : { maxLength: searchMaxLength }
                }
                onChange={(_event, value) => {
                  onStateChange(
                    {
                      ...state,
                      page: 1,
                      query:
                        searchMaxLength === undefined
                          ? value
                          : value.slice(0, searchMaxLength),
                    },
                    "filter",
                  );
                }}
                onClear={clearFilter}
                placeholder={labels.searchPlaceholder}
                resultsCount={hasFilter ? itemCount : undefined}
                resultsCountContext={labels.resultsCountContext}
                value={state.query}
              />
            </ToolbarItem>
          ) : null}
          {filterControls ? <ToolbarItem>{filterControls}</ToolbarItem> : null}
          {bulkActions ? <ToolbarGroup>{bulkActions}</ToolbarGroup> : null}
          {primaryAction ? <ToolbarItem>{primaryAction}</ToolbarItem> : null}
          {secondaryFilterControls ? null : topPagination}
        </ToolbarContent>
        {/* Secondary toolbar row rendered directly below the filtering
            controls. It uses PatternFly toolbar layout (a second
            ToolbarContent) so the row aligns with the first-row controls and
            the surrounding list content without manual offsets. The whole row
            is omitted when no secondary controls are provided, so no empty
            toolbar row remains (WEB-UIEX-07). */}
        {secondaryFilterControls ? (
          <ToolbarContent>
            <ToolbarItem>{secondaryFilterControls}</ToolbarItem>
            {topPagination}
          </ToolbarContent>
        ) : null}
      </Toolbar>

      {banner}

      {statusContent ??
        (rows.length > 0 ? (
          <>
            <Table aria-label={ariaLabel} variant="compact">
              <Thead>
                <Tr>
                  {renderRowSelection ? (
                    <Th
                      modifier="fitContent"
                      screenReaderText={selectionColumnLabel}
                    />
                  ) : null}
                  {columns.map((column, columnIndex) => (
                    <Th
                      key={column.id}
                      sort={
                        column.sortable === false
                          ? undefined
                          : getSortParams(columnIndex)
                      }
                      width={column.width}
                    >
                      {column.label}
                    </Th>
                  ))}
                  {renderRowAction ? (
                    <Th screenReaderText={labels.actions} />
                  ) : null}
                </Tr>
              </Thead>
              <Tbody>
                {rows.map((row) => (
                  <Tr key={getRowKey(row)}>
                    {renderRowSelection ? (
                      <Td
                        dataLabel={selectionColumnLabel}
                        modifier="fitContent"
                      >
                        {renderRowSelection(row)}
                      </Td>
                    ) : null}
                    {columns.map((column) => (
                      <Td dataLabel={column.label} key={column.id}>
                        {column.render(row)}
                      </Td>
                    ))}
                    {renderRowAction ? (
                      <Td isActionCell modifier="fitContent">
                        {renderRowAction(row)}
                      </Td>
                    ) : null}
                  </Tr>
                ))}
              </Tbody>
            </Table>
            {/* Bottom pagination for long lists (WEB-GLIS-02.03) */}
            {showPagination && showBottomPagination ? (
              <div className={styles.bottomPagination}>
                <Pagination
                  isCompact
                  itemCount={itemCount}
                  onSetPage={(_event, nextPage) => {
                    onStateChange({ ...state, page: nextPage }, "page");
                  }}
                  onPerPageSelect={(_event, nextPageSize) => {
                    onStateChange(
                      { ...state, page: 1, pageSize: nextPageSize },
                      "page-size",
                    );
                  }}
                  page={state.page}
                  perPage={state.pageSize}
                  perPageOptions={pageSizeOptions.map((value) => ({
                    title: String(value),
                    value,
                  }))}
                  titles={{
                    paginationAriaLabel: `${ariaLabel} bottom pagination`,
                  }}
                  variant="bottom"
                  widgetId={`${id}-bottom-pagination`}
                />
              </div>
            ) : null}
          </>
        ) : (
          <EmptyState
            headingLevel="h2"
            titleText={hasFilter ? labels.noResultsTitle : labels.emptyTitle}
            variant={EmptyStateVariant.sm}
          >
            <EmptyStateBody>
              {hasFilter ? labels.noResultsBody : labels.emptyBody}
            </EmptyStateBody>
            {hasFilter ? (
              <Button onClick={clearFilter} variant="link">
                {labels.clearFilters}
              </Button>
            ) : emptyAction ? (
              <EmptyStateFooter>
                <EmptyStateActions>{emptyAction}</EmptyStateActions>
              </EmptyStateFooter>
            ) : null}
          </EmptyState>
        ))}
    </>
  );
}
