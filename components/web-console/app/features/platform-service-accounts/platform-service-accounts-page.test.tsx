import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider, useLocation } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { createPlatformServiceAccountControlPlaneAdapter } from "../../adapters/api/platform-service-accounts";
import { createPolicyTransport } from "../../adapters/api/policy-transport";
import {
  defaultPlatformServiceAccountListRequest,
  PlatformServiceAccountOperationError,
  platformServiceAccountSearchMaxLength,
  type PlatformServiceAccount,
  type PlatformServiceAccountListRequest,
  type PlatformServiceAccountPage,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { englishMessages } from "../../i18n/catalog";
import { PlatformServiceAccountToastProvider } from "./platform-service-account-toasts";
import { PlatformServiceAccountsPage } from "./platform-service-accounts-page";

const { operations } = vi.hoisted(() => ({
  operations: {
    addPlatformServiceAccountOwner: vi.fn(),
    createPlatformServiceAccount: vi.fn(),
    deletePlatformServiceAccount: vi.fn(),
    disablePlatformServiceAccount: vi.fn(),
    enablePlatformServiceAccount: vi.fn(),
    getPlatformServiceAccount: vi.fn(),
    getPlatformServiceAccountRepositoryLinkContext: vi.fn(),
    listPlatformServiceAccountGateways: vi.fn(),
    listPlatformServiceAccountOwners: vi.fn(),
    listPlatformServiceAccounts: vi.fn(),
    regeneratePlatformServiceAccountSecret: vi.fn(),
    removePlatformServiceAccountOwner: vi.fn(),
    searchPlatformServiceAccountOwnerDirectory: vi.fn(),
    updatePlatformServiceAccount: vi.fn(),
  },
}));

vi.mock("../../composition/platform-service-account-composition", () => ({
  platformServiceAccountOperations: operations,
}));

function account(
  overrides: Partial<PlatformServiceAccount> = {},
): PlatformServiceAccount {
  const id = overrides.id ?? "psa-1";
  return {
    clientId: `client-${id}`,
    costCenter: "cc-1042",
    createdAt: "2026-11-02T10:00:00Z",
    createdByUserId: "user-a",
    federatedCredentials: [],
    id,
    name: "fleet-bot",
    owners: [
      {
        createdAt: "2026-11-02T10:00:00Z",
        name: "Ada Admin",
        userId: "user-a",
        username: "ada",
      },
    ],
    status: "ready",
    subject: `service-account-${id}`,
    updatedAt: "2026-11-02T10:00:00Z",
    ...overrides,
  };
}

function page(
  items: readonly PlatformServiceAccount[],
  total = items.length,
): PlatformServiceAccountPage {
  return { items, page: 1, size: 20, total };
}

function lastListRequest(): PlatformServiceAccountListRequest {
  const call = operations.listPlatformServiceAccounts.mock.calls.at(-1);
  return call?.[0] as PlatformServiceAccountListRequest;
}

function listRequests(): PlatformServiceAccountListRequest[] {
  return operations.listPlatformServiceAccounts.mock.calls.map(
    (call) => call[0] as PlatformServiceAccountListRequest,
  );
}

const initialListState: PlatformServiceAccountListRequest = {
  ...defaultPlatformServiceAccountListRequest,
};

type ListStateChange = (
  next: PlatformServiceAccountListRequest,
  options: { replace: boolean },
) => void;

function Harness({
  initial,
  isPlatformAdmin,
  onListStateChange,
}: {
  initial: PlatformServiceAccountListRequest;
  isPlatformAdmin: boolean;
  onListStateChange?: ListStateChange | undefined;
}) {
  const [listState, setListState] = useState(initial);
  return (
    <PlatformServiceAccountsPage
      detailHref={(id) => `/platform-service-accounts/${id}`}
      gatewaysHref="/gateways"
      isPlatformAdmin={isPlatformAdmin}
      listState={listState}
      onListStateChange={(next, options) => {
        onListStateChange?.(next, options);
        setListState(next);
      }}
    />
  );
}

function LocationProbe() {
  const location = useLocation();
  return (
    <output data-testid="location">
      {location.pathname}
      {location.search}
    </output>
  );
}

function renderPage({
  isPlatformAdmin = false,
  listState = initialListState,
  onListStateChange,
}: {
  isPlatformAdmin?: boolean;
  listState?: PlatformServiceAccountListRequest;
  onListStateChange?: ListStateChange;
} = {}) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: (
          <Harness
            initial={listState}
            isPlatformAdmin={isPlatformAdmin}
            onListStateChange={onListStateChange}
          />
        ),
        path: "/platform-service-accounts",
      },
      { element: <LocationProbe />, path: "/platform-service-accounts/:id" },
      { element: <LocationProbe />, path: "/gateways" },
    ],
    { initialEntries: ["/platform-service-accounts"] },
  );
  render(
    <IntlProvider locale="en" messages={englishMessages} timeZone="UTC">
      <QueryClientProvider client={queryClient}>
        <PlatformServiceAccountToastProvider>
          <RouterProvider router={router} />
        </PlatformServiceAccountToastProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { queryClient, router };
}

async function openRowMenu(name: string) {
  await userEvent.click(
    await screen.findByRole("button", { name: `Actions for ${name}` }),
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  operations.listPlatformServiceAccounts.mockResolvedValue(
    page([
      account(),
      account({ costCenter: undefined, id: "psa-2", name: "release-bot" }),
    ]),
  );
});

describe("PlatformServiceAccountsPage", () => {
  it("shows the header, intro link, and owner columns", async () => {
    renderPage();

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Platform service accounts",
      }),
    ).toBeTruthy();
    const gatewaysLink = screen.getByRole("link", { name: "service accounts" });
    expect(gatewaysLink.getAttribute("href")).toBe("/gateways");
    expect(
      screen.getByRole("button", { name: "Refresh platform service accounts" }),
    ).toBeTruthy();
    const table = await screen.findByRole("grid", {
      name: "Platform service accounts",
    });
    const accountLink = within(table).getByRole("link", { name: "fleet-bot" });
    expect(accountLink.getAttribute("href")).toBe(
      "/platform-service-accounts/psa-1",
    );
    expect(
      within(table).queryByRole("columnheader", { name: "Owners" }),
    ).toBeNull();
    expect(within(table).getByText("Not set")).toBeTruthy();
    expect(operations.listPlatformServiceAccounts).toHaveBeenCalledTimes(1);
    expect(lastListRequest()).toMatchObject({
      order: "desc",
      page: 1,
      size: 20,
      sort: "created_at",
    });
  });

  it("adds Owners for a platform admin without owner requests", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([
        account({
          owners: [
            {
              createdAt: "2026-11-02T10:00:00Z",
              name: "Ada Admin",
              userId: "user-a",
              username: "user-a",
            },
            {
              createdAt: "2026-11-02T10:00:00Z",
              userId: "user-b",
              username: "user-b",
            },
          ],
        }),
      ]),
    );
    renderPage({ isPlatformAdmin: true });

    const table = await screen.findByRole("grid");
    const headers = within(table)
      .getAllByRole("columnheader")
      .map((header) => header.textContent);
    expect(headers.indexOf("Owners")).toBe(headers.indexOf("Cost center") + 1);
    expect(within(table).getByText(/Ada Admin.*user-b/u)).toBeTruthy();
    expect(operations.listPlatformServiceAccountOwners).not.toHaveBeenCalled();
  });

  // Verifies: WEB-I18N-01, WEB-I18N-01.02
  it("shows the created date, or Unknown for an invalid date", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([
        account(),
        account({ createdAt: "not-a-date", id: "psa-2", name: "release-bot" }),
      ]),
    );
    renderPage();

    const table = await screen.findByRole("grid");
    const fleetBot = within(
      within(table)
        .getByRole("link", { name: "fleet-bot" })
        .closest("tr") as HTMLElement,
    );
    expect(fleetBot.getByText("Nov 2, 2026")).toBeTruthy();
    const releaseBot = within(
      within(table)
        .getByRole("link", { name: "release-bot" })
        .closest("tr") as HTMLElement,
    );
    expect(releaseBot.getByText("Unknown")).toBeTruthy();
    expect(within(table).queryByText("not-a-date")).toBeNull();
  });

  it("maps every status to its visible text", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([
        account({
          disabledAt: "2026-11-03T10:00:00Z",
          id: "a",
          name: "a",
          status: "degraded",
        }),
        account({ id: "b", name: "b", status: "degraded" }),
        account({ id: "c", name: "c", status: "disabled" }),
        account({ id: "d", name: "d", status: "error" }),
        account({ id: "e", name: "e", status: "surprising" }),
        account({ id: "f", name: "f", status: "provisioning" }),
      ]),
    );
    renderPage();

    const table = await screen.findByRole("grid");
    expect(within(table).getAllByText("Applying change")).toHaveLength(2);
    expect(within(table).getByText("Disabled")).toBeTruthy();
    expect(within(table).getByText("Failed")).toBeTruthy();
    expect(within(table).getByText("Unknown")).toBeTruthy();
    expect(within(table).getByText("Provisioning")).toBeTruthy();
  });

  it("debounces search into one server request", async () => {
    renderPage();
    await screen.findByRole("grid");

    await userEvent.type(
      screen.getByLabelText("Search by name, client ID, or subject"),
      "fleet",
    );

    await waitFor(() => {
      expect(lastListRequest().search).toBe("fleet");
    });
    const searched = listRequests().filter(({ search }) => search !== "");
    expect(searched).toHaveLength(1);
  });

  it("sends status and cost center filters and shows chips", async () => {
    renderPage();
    await screen.findByRole("grid");

    await userEvent.click(
      screen.getByRole("button", { name: "Filter by status" }),
    );
    await userEvent.click(screen.getByRole("option", { name: "Disabled" }));
    await userEvent.type(
      screen.getByLabelText("Filter by exact cost center"),
      "cc-1042",
    );

    await waitFor(() => {
      expect(lastListRequest()).toMatchObject({
        costCenter: "cc-1042",
        page: 1,
        status: "disabled",
      });
    });
    expect(
      screen.getByRole("button", { name: "Remove filter Disabled" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Remove filter cc-1042" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-DATA-05, WEB-DATA-05.02, WEB-PSA-02
  it("replaces history for filter changes and Clear all, and adds it for a sort", async () => {
    const onListStateChange = vi.fn<ListStateChange>();
    renderPage({ onListStateChange });
    await screen.findByRole("grid");

    await userEvent.click(
      screen.getByRole("button", { name: "Filter by status" }),
    );
    await userEvent.click(screen.getByRole("option", { name: "Disabled" }));
    expect(onListStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 1, status: "disabled" }),
      { replace: true },
    );

    await userEvent.type(
      screen.getByLabelText("Filter by exact cost center"),
      "c",
    );
    expect(onListStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ costCenter: "c", status: "disabled" }),
      { replace: true },
    );

    await userEvent.click(
      screen.getByRole("button", { name: "Remove filter Disabled" }),
    );
    expect(onListStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ costCenter: "c", status: undefined }),
      { replace: true },
    );

    await userEvent.click(
      within(screen.getByRole("group", { name: "Active filters" })).getByRole(
        "button",
        { name: "Clear all filters" },
      ),
    );
    expect(onListStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        costCenter: "",
        search: "",
        status: undefined,
      }),
      { replace: true },
    );

    await userEvent.click(
      within(screen.getByRole("grid")).getByRole("button", { name: "Name" }),
    );
    await waitFor(() => {
      expect(onListStateChange).toHaveBeenLastCalledWith(
        expect.objectContaining({ order: "asc", sort: "name" }),
        { replace: false },
      );
    });
    expect(
      onListStateChange.mock.calls.filter(([, options]) => !options.replace),
    ).toHaveLength(1);
  });

  it("sorts by name on the server", async () => {
    renderPage();
    const table = await screen.findByRole("grid");

    await userEvent.click(within(table).getByRole("button", { name: "Name" }));

    await waitFor(() => {
      expect(lastListRequest()).toMatchObject({ order: "asc", sort: "name" });
    });
    expect(
      within(table).queryByRole("button", { name: "Cost center" }),
    ).toBeNull();
  });

  it("shows the first-use empty state with the create action", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(page([]));
    renderPage();

    expect(
      await screen.findByRole("heading", {
        name: "No platform service accounts yet",
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Create platform service account" }),
    ).toBeTruthy();
  });

  it("shows the filtered empty state and clears every filter", async () => {
    renderPage();
    await screen.findByRole("grid");
    operations.listPlatformServiceAccounts.mockResolvedValue(page([]));

    await userEvent.click(
      screen.getByRole("button", { name: "Filter by status" }),
    );
    await userEvent.click(screen.getByRole("option", { name: "Deleting" }));

    expect(
      await screen.findByRole("heading", {
        name: "No platform service accounts match",
      }),
    ).toBeTruthy();
    await userEvent.click(
      within(screen.getByRole("group", { name: "Active filters" })).getByRole(
        "button",
        { name: "Clear all filters" },
      ),
    );
    await waitFor(() => {
      expect(lastListRequest().status).toBeUndefined();
    });
  });

  // Verifies: WEB-PSA-06.04, WEB-PSA-23
  it("keeps the toolbar while filters clear and focuses search", async () => {
    // Start filtered, so the unfiltered list is not cached yet.
    operations.listPlatformServiceAccounts.mockResolvedValue(page([]));
    renderPage({ listState: { ...initialListState, status: "deleting" } });
    await screen.findByRole("heading", {
      name: "No platform service accounts match",
    });
    // The unfiltered request stays in flight, so the earlier empty result is
    // still on screen.
    operations.listPlatformServiceAccounts.mockReturnValue(
      new Promise(() => undefined),
    );

    await userEvent.click(
      within(screen.getByRole("group", { name: "Active filters" })).getByRole(
        "button",
        { name: "Clear all filters" },
      ),
    );

    await waitFor(() => {
      expect(lastListRequest().status).toBeUndefined();
    });
    expect(
      screen.queryByRole("heading", {
        name: "No platform service accounts yet",
      }),
    ).toBeNull();
    const search = screen.getByLabelText(
      "Search by name, client ID, or subject",
    );
    await waitFor(() => {
      expect(document.activeElement).toBe(search);
    });
  });

  // Verifies: WEB-PSA-06.05
  it("moves a page after the last page to the last page", async () => {
    operations.listPlatformServiceAccounts.mockImplementation(
      (request: PlatformServiceAccountListRequest) =>
        Promise.resolve(
          request.page === 1
            ? page([account()], 1)
            : { items: [], page: request.page, size: 20, total: 1 },
        ),
    );
    renderPage({ listState: { ...initialListState, page: 9 } });

    const table = await screen.findByRole("grid", {
      name: "Platform service accounts",
    });
    expect(within(table).getByRole("link", { name: "fleet-bot" })).toBeTruthy();
    expect(listRequests().map((request) => request.page)).toEqual([9, 1]);
    expect(
      screen.queryByRole("heading", {
        name: "No platform service accounts yet",
      }),
    ).toBeNull();
  });

  it("shows the loading state", () => {
    operations.listPlatformServiceAccounts.mockReturnValue(
      new Promise(() => undefined),
    );
    renderPage();

    expect(
      screen.getByRole("progressbar", {
        name: "Loading platform service accounts",
      }),
    ).toBeTruthy();
  });

  it("keeps the header on a load error and retries", async () => {
    operations.listPlatformServiceAccounts.mockRejectedValue(
      new PlatformServiceAccountOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    renderPage();

    expect(
      await screen.findByText(
        "Couldn't load platform service accounts",
        undefined,
        { timeout: 4000 },
      ),
    ).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1 })).toBeTruthy();
    const calls = operations.listPlatformServiceAccounts.mock.calls.length;
    operations.listPlatformServiceAccounts.mockResolvedValue(page([account()]));

    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(await screen.findByRole("grid")).toBeTruthy();
    expect(
      operations.listPlatformServiceAccounts.mock.calls.length,
    ).toBeGreaterThan(calls);
  });

  it("disables Regenerate and Disable while provisioning", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([account({ status: "provisioning" })]),
    );
    renderPage();

    await openRowMenu("fleet-bot");

    const regenerate = screen.getByRole("menuitem", {
      name: /Regenerate secret/u,
    });
    const disable = screen.getByRole("menuitem", { name: /^Disable/u });
    expect(regenerate.getAttribute("aria-disabled")).toBe("true");
    expect(disable.getAttribute("aria-disabled")).toBe("true");
    expect(
      screen.getAllByText("Available when provisioning finishes"),
    ).toHaveLength(2);
  });

  it("offers Enable for a disabled account without confirmation", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([account({ name: "payments-ci", status: "disabled" })]),
    );
    operations.enablePlatformServiceAccount.mockResolvedValue({
      account: account({ name: "payments-ci" }),
      outcome: "applied",
    });
    renderPage();

    await openRowMenu("payments-ci");
    expect(screen.queryByRole("menuitem", { name: /^Disable/u })).toBeNull();
    await userEvent.click(screen.getByRole("menuitem", { name: /^Enable/u }));

    expect(operations.enablePlatformServiceAccount).toHaveBeenCalledWith(
      "psa-1",
    );
    expect(
      await screen.findByText("Platform service account payments-ci enabled"),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "It can get tokens again with its existing client secret.",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-14
  it("reports each of two quick Enable actions", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([
        account({ name: "payments-ci", status: "disabled" }),
        account({ id: "psa-2", name: "release-bot", status: "disabled" }),
      ]),
    );
    let resolveFirst: (value: unknown) => void = () => undefined;
    operations.enablePlatformServiceAccount
      .mockReturnValueOnce(
        new Promise((resolve) => {
          resolveFirst = resolve;
        }),
      )
      .mockResolvedValueOnce({
        account: account({ id: "psa-2", name: "release-bot" }),
        outcome: "applied",
      });
    renderPage();

    await openRowMenu("payments-ci");
    await userEvent.click(screen.getByRole("menuitem", { name: /^Enable/u }));
    await openRowMenu("release-bot");
    await userEvent.click(screen.getByRole("menuitem", { name: /^Enable/u }));
    expect(
      await screen.findByText("Platform service account release-bot enabled"),
    ).toBeTruthy();

    resolveFirst({
      account: account({ name: "payments-ci" }),
      outcome: "applied",
    });
    expect(
      await screen.findByText("Platform service account payments-ci enabled"),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-05.04, UIS-PERF-02
  it("bounds the search input and keeps only cost center characters", async () => {
    renderPage();
    await screen.findByRole("grid");

    expect(
      screen
        .getByLabelText("Search by name, client ID, or subject")
        .getAttribute("maxlength"),
    ).toBe(String(platformServiceAccountSearchMaxLength));
    const costCenter = screen.getByRole("searchbox", {
      name: "Filter by exact cost center",
    });
    expect(costCenter.getAttribute("maxlength")).toBe("64");
    await userEvent.type(costCenter, " cc 10/42 ");

    await waitFor(() => {
      expect(lastListRequest().costCenter).toBe("cc1042");
    });
    expect((costCenter as HTMLInputElement).value).toBe("cc1042");
  });

  // Verifies: WEB-PSA-23.01
  it("returns focus to the row menu toggle after a dialog", async () => {
    renderPage();
    await openRowMenu("fleet-bot");
    await userEvent.click(screen.getByRole("menuitem", { name: "Edit" }));

    await userEvent.click(
      await screen.findByRole("button", { name: "Cancel" }),
    );

    const toggle = screen.getByRole("button", {
      name: "Actions for fleet-bot",
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(toggle);
    });
  });

  // Verifies: WEB-PSA-23.02
  it("moves focus to the heading when the deleted row leaves", async () => {
    operations.listPlatformServiceAccountGateways.mockResolvedValue({
      hiddenCount: 0,
      items: [],
      page: 1,
      size: 20,
      total: 0,
    });
    operations.deletePlatformServiceAccount.mockResolvedValue("deleted");
    renderPage();
    await openRowMenu("fleet-bot");
    await userEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    // The refetch after the delete no longer returns the deleted row. It
    // completes after the dialog has closed and returned focus to the row's
    // menu toggle, as a real request does.
    operations.listPlatformServiceAccounts.mockImplementation(
      () =>
        new Promise((resolve) => {
          window.setTimeout(() => {
            resolve(page([account({ id: "psa-2", name: "release-bot" })]));
          }, 100);
        }),
    );

    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );

    await waitFor(() => {
      expect(
        screen.queryByRole("button", { name: "Actions for fleet-bot" }),
      ).toBeNull();
    });
    const heading = screen.getByRole("heading", {
      level: 1,
      name: "Platform service accounts",
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(heading);
    });
  });

  it("opens the Owners tab from Manage owners", async () => {
    const { router } = renderPage();

    await openRowMenu("fleet-bot");
    await userEvent.click(
      screen.getByRole("menuitem", { name: "Manage owners" }),
    );

    await waitFor(() => {
      expect(router.state.location.pathname).toBe(
        "/platform-service-accounts/psa-1",
      );
    });
    expect(router.state.location.search).toBe("?tab=owners");
  });

  it("stays bounded with 500 accounts (WEB-PSA-24)", async () => {
    const fixture = Array.from({ length: 500 }, (_, index) =>
      account({ id: `psa-${String(index)}`, name: `bot-${String(index)}` }),
    );
    operations.listPlatformServiceAccounts.mockImplementation(
      (request: PlatformServiceAccountListRequest) => {
        const start = (request.page - 1) * request.size;
        return Promise.resolve({
          items: fixture.slice(start, start + request.size),
          page: request.page,
          size: request.size,
          total: fixture.length,
        });
      },
    );
    // The longest search and cost center the console accepts, in characters
    // with the longest percent-encoding.
    renderPage({
      isPlatformAdmin: true,
      listState: {
        ...initialListState,
        costCenter: "c".repeat(64),
        search: "\u{20AC}".repeat(platformServiceAccountSearchMaxLength),
        status: "provisioning",
      },
    });

    const table = await screen.findByRole("grid");
    expect(operations.listPlatformServiceAccounts).toHaveBeenCalledTimes(1);
    const request = lastListRequest();
    expect(request.size).toBe(20);
    // The header row plus at most one page of rows.
    expect(within(table).getAllByRole("row").length).toBeLessThanOrEqual(21);
    // Send the page's request through the API adapter and measure its URL.
    const fetchImplementation = vi.fn<typeof globalThis.fetch>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ items: [], total: 0 }), {
          headers: { "content-type": "application/json" },
          status: 200,
        }),
      ),
    );
    const adapter = createPlatformServiceAccountControlPlaneAdapter(() =>
      createPolicyTransport(fetchImplementation),
    );
    await adapter.listAccounts(request, { correlationId: "high-volume" });
    const [input] = fetchImplementation.mock.calls[0] ?? [];
    const url = typeof input === "string" ? input : "";
    expect(url).not.toBe("");
    expect(new URLSearchParams(url.split("?")[1]).get("search")).toBe(
      request.search,
    );
    expect(new TextEncoder().encode(url).length).toBeLessThan(2048);
  });
});

describe("PlatformServiceAccountsPage repository-managed accounts", () => {
  const repositoryAccount = (
    overrides: Partial<PlatformServiceAccount> = {},
  ): PlatformServiceAccount =>
    account({
      federatedCredentials: [
        {
          name: "fullsend-main",
          provider: "github-actions",
          subject: [
            { key: "repository", value: "openshift-online/hypershell" },
          ],
        },
      ],
      name: "fullsend-hosted",
      repositoryId: "repo-1",
      repositoryUrl: "https://github.com/openshift-online/hypershell",
      ...overrides,
    });

  // Verifies: WEB-PSA-25.01, WEB-PSA-08, WEB-PSA-25.12
  it("disables Edit, Regenerate secret, and Delete with repository reasons", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([repositoryAccount()]),
    );
    renderPage();

    await openRowMenu("fullsend-hosted");

    const edit = screen.getByRole("menuitem", { name: /^Edit/u });
    const regenerate = screen.getByRole("menuitem", {
      name: /Regenerate secret/u,
    });
    const remove = screen.getByRole("menuitem", { name: /^Delete/u });
    for (const item of [edit, regenerate, remove]) {
      expect(item.getAttribute("aria-disabled")).toBe("true");
      // A disabled item stays focusable (WEB-PSA-08).
      expect(item.hasAttribute("disabled")).toBe(false);
    }
    expect(
      screen.getAllByText(
        "Managed by its repository. Change the account in the repository declaration.",
      ),
    ).toHaveLength(2);
    expect(
      screen.getByText(
        "This account has no client secret. CI uses its federated credentials.",
      ),
    ).toBeTruthy();
    const disable = screen.getByRole("menuitem", { name: /^Disable/u });
    expect(disable.getAttribute("aria-disabled")).not.toBe("true");
    const manageOwners = screen.getByRole("menuitem", {
      name: /Manage owners/u,
    });
    expect(manageOwners.getAttribute("aria-disabled")).not.toBe("true");
    await userEvent.click(edit);
    expect(screen.queryByRole("dialog")).toBeNull();
    // The collection page never reads the Repository for source file links.
    expect(
      operations.getPlatformServiceAccountRepositoryLinkContext,
    ).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-25.06
  it("keeps the existing actions of a REST-created account", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(page([account()]));
    renderPage();

    await openRowMenu("fleet-bot");

    for (const name of [/^Edit/u, /Regenerate secret/u, /^Delete/u]) {
      expect(
        screen.getByRole("menuitem", { name }).getAttribute("aria-disabled"),
      ).not.toBe("true");
    }
    expect(screen.queryByText(/Managed by its repository/u)).toBeNull();
  });

  // Verifies: WEB-PSA-25.07, WEB-PSA-14
  it("reports an Enable of a repository-managed account without a secret", async () => {
    operations.listPlatformServiceAccounts.mockResolvedValue(
      page([
        repositoryAccount({
          disabledAt: "2026-11-05T00:00:00Z",
          status: "disabled",
        }),
      ]),
    );
    operations.enablePlatformServiceAccount.mockResolvedValue({
      account: repositoryAccount(),
      outcome: "applied",
    });
    renderPage();

    await openRowMenu("fullsend-hosted");
    await userEvent.click(screen.getByRole("menuitem", { name: /^Enable/u }));

    expect(
      await screen.findByText(
        "Platform service account fullsend-hosted enabled",
      ),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "CI runs that match its federated credentials can get tokens again.",
      ),
    ).toBeTruthy();
    expect(
      screen.queryByText(
        "It can get tokens again with its existing client secret.",
      ),
    ).toBeNull();
  });
});
