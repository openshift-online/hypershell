import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  defaultRepositoryRegistrationListRequest,
  RepositoryRegistrationOperationError,
  type RepositoryRegistrationListRequest,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import {
  pendingRepositoryRegistration,
  verifiedRepositoryRegistration,
} from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationsPage } from "./repository-registrations-page";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

vi.mock("../../composition/repository-registration-composition", () => ({
  repositoryRegistrationOperations: {},
}));

const operations = {
  getRepositoryRegistration: vi.fn<
    RepositoryRegistrationOperations["getRepositoryRegistration"]
  >(),
  listRepositoryRegistrations: vi.fn<
    RepositoryRegistrationOperations["listRepositoryRegistrations"]
  >(),
  requestRepositoryVerification: vi.fn<
    RepositoryRegistrationOperations["requestRepositoryVerification"]
  >(),
};

function Harness({
  initial,
}: Readonly<{ initial: RepositoryRegistrationListRequest }>) {
  const [listState, setListState] = useState(initial);
  return (
    <RepositoryRegistrationsPage
      detailHref={(id) => `/repositories/${id}`}
      listState={listState}
      onListStateChange={setListState}
    />
  );
}

function renderPage(initial = defaultRepositoryRegistrationListRequest) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext.Provider value={operations}>
          <MemoryRouter>
            <Harness initial={initial} />
          </MemoryRouter>
        </RepositoryRegistrationOperationsContext.Provider>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  operations.listRepositoryRegistrations.mockResolvedValue({
    items: [
      pendingRepositoryRegistration,
      verifiedRepositoryRegistration,
      {
        ...pendingRepositoryRegistration,
        id: "r3",
        name: "future",
        verificationReason: "SomethingNew",
        verificationState: "Quarantined",
      },
    ],
    page: 1,
    size: 20,
    total: 3,
  });
});

describe("RepositoryRegistrationsPage", () => {
  // Verifies: WEB-REPO-03, WEB-REPO-05
  it("lists registrations with links, states, and unknown values", async () => {
    renderPage();
    expect(await screen.findByRole("link", { name: "app" })).toHaveAttribute(
      "href",
      "/repositories/r1",
    );
    expect(screen.getByRole("link", { name: "payments" })).toBeInTheDocument();
    expect(screen.getAllByText("Pending").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Verified").length).toBeGreaterThan(0);
    expect(screen.getByText("Quarantined")).toBeInTheDocument();
    expect(screen.getByText("SomethingNew")).toBeInTheDocument();
    expect(operations.listRepositoryRegistrations).toHaveBeenCalledWith(
      defaultRepositoryRegistrationListRequest,
      expect.anything(),
    );
  });

  // Verifies: WEB-REPO-03
  it("searches with the literal text after the debounce", async () => {
    renderPage();
    await screen.findByRole("link", { name: "app" });
    await userEvent.type(
      screen.getByLabelText("Search by name or URL"),
      "my_app%",
    );
    await waitFor(() => {
      expect(operations.listRepositoryRegistrations).toHaveBeenLastCalledWith(
        expect.objectContaining({ page: 1, search: "my_app%" }),
        expect.anything(),
      );
    });
  });

  it("shows the Empty state for an empty collection", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [],
      page: 1,
      size: 20,
      total: 0,
    });
    renderPage();
    expect(
      await screen.findByText("No repository is registered"),
    ).toBeInTheDocument();
  });

  it("shows the filtered empty state with clear all", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [],
      page: 1,
      size: 20,
      total: 0,
    });
    renderPage({ ...defaultRepositoryRegistrationListRequest, search: "x" });
    expect(
      await screen.findByText("No registration matches"),
    ).toBeInTheDocument();
    expect(
      screen.getAllByRole("button", { name: "Clear all filters" }).length,
    ).toBeGreaterThan(0);
  });

  it("shows the load error with a retry", async () => {
    operations.listRepositoryRegistrations.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    renderPage();
    expect(
      await screen.findByText("The registrations could not be loaded"),
    ).toBeInTheDocument();
  });
});
