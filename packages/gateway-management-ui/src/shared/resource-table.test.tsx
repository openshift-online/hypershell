import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ResourceTable, type ResourceTableState } from "./resource-table";

interface TestRow {
  id: string;
  name: string;
}

const rows: readonly TestRow[] = [{ id: "row-1", name: "Test row" }];
const actionLabel = "Open actions";
const selectionLabel = "Select row";
const createLabel = "Create resource";
const statusLabel = "Resources are loading";

function renderTable({
  query = "",
  sortColumnId = "name",
  tableRows = [],
  ...props
}: {
  emptyAction?: React.ReactNode;
  query?: string;
  showBottomPagination?: boolean;
  showPagination?: boolean;
  sortColumnId?: string;
  statusContent?: React.ReactNode;
  tableRows?: readonly TestRow[];
}) {
  return render(
    <ResourceTable
      ariaLabel="Test resources"
      columns={[
        { id: "name", label: "Name", render: ({ name }) => name },
        { id: "id", label: "ID", render: ({ id }) => id },
        {
          id: "note",
          label: "Note",
          render: () => "-",
          sortable: false,
        },
      ]}
      getRowKey={({ id }) => id}
      id="test-resources"
      itemCount={tableRows.length}
      labels={{
        actions: "Actions",
        clearFilters: "Clear filters",
        emptyBody: "Resources you create appear here.",
        emptyTitle: "No resources",
        noResultsBody: "No resources match the filter.",
        noResultsTitle: "No matching resources",
        resultsCountContext: "results",
        searchAriaLabel: "Filter resources",
        searchPlaceholder: "Filter resources",
      }}
      onStateChange={() => undefined}
      pageSizeOptions={[10]}
      primaryAction={<button type="button">{createLabel}</button>}
      rows={tableRows}
      state={{
        page: 1,
        pageSize: 10,
        query,
        sortColumnId,
        sortDirection: "asc",
      }}
      {...props}
    />,
  );
}

describe("ResourceTable", () => {
  it("fits selection and action columns to their controls", () => {
    render(
      <ResourceTable
        ariaLabel="Test resources"
        columns={[
          {
            id: "name",
            label: "Name",
            render: ({ name }) => name,
          },
        ]}
        getRowKey={({ id }) => id}
        id="test-resources"
        itemCount={rows.length}
        labels={{
          actions: "Actions",
          clearFilters: "Clear filters",
          emptyBody: "No resources",
          emptyTitle: "No resources",
          noResultsBody: "No matching resources",
          noResultsTitle: "No matching resources",
          resultsCountContext: "results",
          searchAriaLabel: "Filter resources",
          searchPlaceholder: "Filter resources",
        }}
        onStateChange={() => undefined}
        pageSizeOptions={[10]}
        renderRowAction={() => <button type="button">{actionLabel}</button>}
        renderRowSelection={() => (
          <input aria-label={selectionLabel} type="checkbox" />
        )}
        rows={rows}
        selectionColumnLabel="Row selection"
        state={{
          page: 1,
          pageSize: 10,
          query: "",
          sortColumnId: "name",
          sortDirection: "asc",
        }}
      />,
    );

    expect(
      screen
        .getByRole("columnheader", {
          hidden: true,
          name: "Row selection",
        })
        .classList.contains("pf-m-fit-content"),
    ).toBe(true);
    expect(
      screen
        .getByLabelText(selectionLabel)
        .closest("td")
        ?.classList.contains("pf-m-fit-content"),
    ).toBe(true);
    expect(
      screen
        .getByRole("button", { name: actionLabel })
        .closest("td")
        ?.classList.contains("pf-m-fit-content"),
    ).toBe(true);
  });

  it("bounds the search text when a maximum length is set", () => {
    const onStateChange =
      vi.fn<(state: ResourceTableState, reason: string) => void>();
    render(
      <ResourceTable
        ariaLabel="Test resources"
        columns={[{ id: "name", label: "Name", render: ({ name }) => name }]}
        getRowKey={({ id }) => id}
        id="test-resources"
        itemCount={rows.length}
        labels={{
          actions: "Actions",
          clearFilters: "Clear filters",
          emptyBody: "No resources",
          emptyTitle: "No resources",
          noResultsBody: "No matching resources",
          noResultsTitle: "No matching resources",
          resultsCountContext: "results",
          searchAriaLabel: "Filter resources",
          searchPlaceholder: "Filter resources",
        }}
        onStateChange={onStateChange}
        pageSizeOptions={[10]}
        rows={rows}
        searchMaxLength={8}
        state={{
          page: 3,
          pageSize: 10,
          query: "",
          sortColumnId: "name",
          sortDirection: "asc",
        }}
      />,
    );

    const search = screen.getByRole("textbox", { name: "Filter resources" });
    expect(search.getAttribute("maxlength")).toBe("8");
    fireEvent.change(search, { target: { value: "x".repeat(20) } });
    expect(onStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 1, query: "x".repeat(8) }),
      "filter",
    );
  });

  // Verifies: WEB-GLIS-31.01
  it("shows the empty-state action with the toolbar action when no filter is applied", () => {
    renderTable({
      emptyAction: <button type="button">{createLabel}</button>,
    });

    expect(
      screen.getByRole("heading", { level: 2, name: "No resources" }),
    ).toBeTruthy();
    expect(screen.getByText("Resources you create appear here.")).toBeTruthy();
    expect(screen.getAllByRole("button", { name: createLabel })).toHaveLength(
      2,
    );
  });

  // Verifies: WEB-GLIS-31.02
  it("offers only clear filters when a filtered result is empty", () => {
    renderTable({
      emptyAction: <button type="button">{createLabel}</button>,
      query: "zzz",
    });

    expect(
      screen.getByRole("heading", { level: 2, name: "No matching resources" }),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: "Clear filters" })).toBeTruthy();
    expect(screen.getAllByRole("button", { name: createLabel })).toHaveLength(
      1,
    );
  });

  it("shows no empty-state action when none is given", () => {
    renderTable({});

    expect(screen.getByText("Resources you create appear here.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull();
    expect(screen.getAllByRole("button", { name: createLabel })).toHaveLength(
      1,
    );
  });

  it("replaces only the table region with status content", () => {
    renderTable({
      statusContent: <p>{statusLabel}</p>,
      tableRows: rows,
    });

    expect(screen.getByText(statusLabel)).toBeTruthy();
    expect(screen.queryByLabelText("Test resources")).toBeNull();
    expect(screen.queryByText("Test row")).toBeNull();
    expect(screen.queryByText("No resources")).toBeNull();
    expect(
      screen.getByRole("textbox", { name: "Filter resources" }),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: createLabel })).toBeTruthy();
  });

  it("marks the sorted column header as the active sort", () => {
    renderTable({ sortColumnId: "id", tableRows: rows });

    expect(
      screen
        .getByRole("columnheader", { name: "ID" })
        .getAttribute("aria-sort"),
    ).toBe("ascending");
    expect(
      screen
        .getByRole("columnheader", { name: "Name" })
        .getAttribute("aria-sort"),
    ).toBe("none");
  });

  it("marks no column header as active when the sort is not a sortable column", () => {
    renderTable({ sortColumnId: "granted_at", tableRows: rows });

    for (const name of ["Name", "ID"]) {
      expect(
        screen.getByRole("columnheader", { name }).getAttribute("aria-sort"),
      ).toBe("none");
    }
  });

  it("marks no column header as active when the sort names an unsortable column", () => {
    renderTable({ sortColumnId: "note", tableRows: rows });

    for (const name of ["Name", "ID"]) {
      expect(
        screen.getByRole("columnheader", { name }).getAttribute("aria-sort"),
      ).toBe("none");
    }
  });

  it("shows the top and bottom pagination by default", () => {
    renderTable({ tableRows: rows });

    expect(
      screen.getByRole("navigation", {
        name: "Test resources top pagination",
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("navigation", {
        name: "Test resources bottom pagination",
      }),
    ).toBeTruthy();
  });

  it("keeps the top pagination when only the bottom pagination is hidden", () => {
    renderTable({ showBottomPagination: false, tableRows: rows });

    expect(
      screen.getByRole("navigation", {
        name: "Test resources top pagination",
      }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("navigation", {
        name: "Test resources bottom pagination",
      }),
    ).toBeNull();
  });

  it("shows no pagination in unpaged mode", () => {
    renderTable({ showPagination: false, tableRows: rows });

    expect(screen.getByText("Test row")).toBeTruthy();
    expect(screen.queryByRole("navigation")).toBeNull();
  });
});
