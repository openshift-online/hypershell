import { render, screen, waitFor, within } from "@testing-library/react";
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
  type RepositoryRegistrationPage,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import {
  noImportedResources,
  pendingRepositoryRegistration,
  verifiedRepositoryRegistration,
} from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationToastProvider } from "./repository-registration-toasts";
import {
  repositoryDisplayName,
  RepositoryRegistrationsPage,
} from "./repository-registrations-page";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

const { session } = vi.hoisted(() => ({
  session: {
    authEnabled: true,
    authenticated: true,
    roles: ["gateway:creator"] as string[],
    user: { preferredUsername: "srivera" },
  },
}));

vi.mock("../../composition/repository-registration-composition", () => ({
  repositoryRegistrationOperations: {},
}));
vi.mock("../shell/use-session", () => ({
  useSession: () => ({ data: session, isPending: false }),
}));

type Op<K extends keyof RepositoryRegistrationOperations> =
  RepositoryRegistrationOperations[K];

const operations = {
  deleteRepositoryRegistration: vi.fn<Op<"deleteRepositoryRegistration">>(),
  findVerifiedRepositoryRegistration:
    vi.fn<Op<"findVerifiedRepositoryRegistration">>(),
  getRepositoryRegistration: vi.fn<Op<"getRepositoryRegistration">>(),
  listRepositoryRegistrations: vi.fn<Op<"listRepositoryRegistrations">>(),
  recordRepositoryDeleteRequested:
    vi.fn<Op<"recordRepositoryDeleteRequested">>(),
  registerRepository: vi.fn<Op<"registerRepository">>(),
  requestRepositoryVerification: vi.fn<Op<"requestRepositoryVerification">>(),
};

const emptyPage: RepositoryRegistrationPage = {
  items: [],
  page: 1,
  size: 20,
  total: 0,
};

function listRequests(): RepositoryRegistrationListRequest[] {
  return operations.listRepositoryRegistrations.mock.calls.map(
    ([request]) => request,
  );
}

function lastListRequest(): RepositoryRegistrationListRequest | undefined {
  return listRequests().at(-1);
}

type ListStateChange = (
  next: RepositoryRegistrationListRequest,
  options: { replace: boolean },
) => void;

function Harness({
  initial,
  onListStateChange,
}: Readonly<{
  initial: RepositoryRegistrationListRequest;
  onListStateChange?: ListStateChange | undefined;
}>) {
  const [listState, setListState] = useState(initial);
  return (
    <RepositoryRegistrationsPage
      detailHref={(id) => `/repositories/${id}`}
      listState={listState}
      onListStateChange={(next, options) => {
        onListStateChange?.(next, options);
        setListState(next);
      }}
    />
  );
}

function renderPage(
  initial = defaultRepositoryRegistrationListRequest,
  onListStateChange?: ListStateChange,
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <IntlProvider locale="en" messages={englishMessages} timeZone="UTC">
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext.Provider value={operations}>
          <RepositoryRegistrationToastProvider>
            <MemoryRouter>
              <Harness
                initial={initial}
                onListStateChange={onListStateChange}
              />
            </MemoryRouter>
          </RepositoryRegistrationToastProvider>
        </RepositoryRegistrationOperationsContext.Provider>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

const ownEmptyTitle = "No registrations that you registered or own";
const ownEmptyBody =
  "Registrations of other people aren't listed. Register a public GitHub repository to connect it to HyperShell. You can also register one with hsctl register repository.";
const allEmptyTitle = "No repository is registered";
const allEmptyBody =
  "Register a public GitHub repository to connect it to HyperShell. You can also register one with hsctl register repository.";

beforeEach(() => {
  vi.clearAllMocks();
  session.authEnabled = true;
  session.roles = ["gateway:creator"];
  session.user = { preferredUsername: "srivera" };
  operations.listRepositoryRegistrations.mockResolvedValue({
    items: [
      pendingRepositoryRegistration,
      verifiedRepositoryRegistration,
      {
        ...pendingRepositoryRegistration,
        createdAt: "",
        forgeFullName: "",
        id: "r3",
        name: "future",
        registrant: "",
        url: "https://gitlab.example.com/group/sub/future",
        verificationReason: "SomethingNew",
        verificationState: "Quarantined",
      },
    ],
    page: 1,
    size: 20,
    total: 3,
  });
});

describe("repositoryDisplayName", () => {
  // Verifies: WEB-REPO-03
  it("uses the forge name, else the URL path", () => {
    expect(
      repositoryDisplayName({ forgeFullName: "acme/app", url: "https://x/y" }),
    ).toBe("acme/app");
    expect(
      repositoryDisplayName({
        forgeFullName: "",
        url: "https://gitlab.example.com/group/sub/project",
      }),
    ).toBe("group/sub/project");
    expect(repositoryDisplayName({ forgeFullName: "", url: "not a url" })).toBe(
      "not a url",
    );
  });
});

const importProblemsCell = 'td[data-label="Import problems"]';

describe("RepositoryRegistrationsPage", () => {
  // Verifies: WEB-I18N-01.02
  it("shows Unknown, never the raw value, for an invalid created date", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [{ ...pendingRepositoryRegistration, createdAt: "not-a-date" }],
      page: 1,
      size: 20,
      total: 1,
    });
    renderPage();
    const table = await screen.findByRole("grid", {
      name: "Repository registrations",
    });
    expect(within(table).getByText("Unknown")).toBeTruthy();
    expect(within(table).queryByText("not-a-date")).toBeNull();
  });

  // Verifies: WEB-REPO-03, WEB-REPO-03.01, WEB-REPO-05
  // The session user srivera registered `app` and owns `payments`.
  it("lists registrations with links, states, and unknown values", async () => {
    renderPage();
    const table = await screen.findByRole("grid", {
      name: "Repository registrations",
    });
    expect(
      within(table).getByRole("link", { name: "app" }).getAttribute("href"),
    ).toBe("/repositories/r1");
    expect(within(table).getByRole("link", { name: "payments" })).toBeTruthy();
    expect(within(table).getByText("acme/app")).toBeTruthy();
    expect(within(table).getByText("group/sub/future")).toBeTruthy();
    expect(within(table).getAllByText("Pending").length).toBeGreaterThan(0);
    expect(within(table).getAllByText("Verified").length).toBeGreaterThan(0);
    expect(within(table).getByText("Quarantined")).toBeTruthy();
    expect(within(table).getByText("SomethingNew")).toBeTruthy();
    expect(
      within(table).getByText("None (created before verification)"),
    ).toBeTruthy();
    expect(within(table).getByText("Unknown")).toBeTruthy();
    expect(within(table).getAllByText("Dec 1, 2026")).toHaveLength(2);
    expect(listRequests()).toEqual([defaultRepositoryRegistrationListRequest]);
    expect(operations.listRepositoryRegistrations).toHaveBeenCalledWith(
      defaultRepositoryRegistrationListRequest,
      expect.anything(),
    );
  });

  // Verifies: WEB-REPO-18, WEB-REPO-18.01, WEB-REPO-18.02, WEB-REPO-10
  it("counts the import problems of each row and links them", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [
        {
          ...verifiedRepositoryRegistration,
          id: "r1",
          importStatus: [
            "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)",
            "PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required",
          ].join("\n"),
          name: "app",
        },
        {
          ...verifiedRepositoryRegistration,
          id: "r2",
          importStatus: "",
          name: "tools",
        },
        {
          ...verifiedRepositoryRegistration,
          id: "r3",
          importStatus: "PlatformServiceAccount/ci-bot: name_taken: taken",
          name: "docs",
        },
      ],
      page: 1,
      size: 20,
      total: 3,
    });
    renderPage();
    const table = await screen.findByRole("grid", {
      name: "Repository registrations",
    });
    const headers = within(table)
      .getAllByRole("columnheader")
      .map((header) => header.textContent);
    const column = headers.indexOf("Import problems");
    expect(column).toBe(headers.indexOf("Reason") + 1);
    expect(headers.indexOf("Registrant")).toBe(column + 1);
    expect(
      within(table).queryByRole("button", { name: "Import problems" }),
    ).toBeNull();

    const app = within(table).getByRole("link", {
      name: "2 problems, import of app",
    });
    expect(app.getAttribute("href")).toBe("/repositories/r1#import");
    expect(app.textContent).toBe("2 problems");
    expect(app.querySelector(".pf-m-danger")).not.toBeNull();

    const docs = within(table).getByRole("link", {
      name: "1 problem, import of docs",
    });
    expect(docs.getAttribute("href")).toBe("/repositories/r3#import");
    expect(docs.querySelector(".pf-m-warning")).not.toBeNull();
    expect(docs.querySelector(".pf-m-danger")).toBeNull();

    const tools = within(table).getByRole("link", { name: "tools" });
    const toolsCell = tools.closest("tr")?.querySelector(importProblemsCell);
    expect(toolsCell?.textContent).toBe("None");
    expect(toolsCell?.querySelector("svg")).toBeNull();
    expect(toolsCell?.querySelector("a")).toBeNull();
    expect(operations.listRepositoryRegistrations).toHaveBeenCalledTimes(1);
    expect(operations.getRepositoryRegistration).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-18.04
  it("adds no state of its own to an empty collection", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue(emptyPage);
    renderPage();
    expect(
      await screen.findByRole("heading", { name: ownEmptyTitle }),
    ).toBeTruthy();
    expect(document.querySelector(importProblemsCell)).toBeNull();
    expect(operations.getRepositoryRegistration).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-18.04
  it("adds no state of its own to a failed collection", async () => {
    operations.listRepositoryRegistrations.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    renderPage();
    expect(
      await screen.findByText(
        "The registrations could not be loaded",
        undefined,
        { timeout: 4000 },
      ),
    ).toBeTruthy();
    expect(document.querySelector(importProblemsCell)).toBeNull();
    expect(operations.getRepositoryRegistration).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-03
  it("says in the intro which registrations the list shows", async () => {
    renderPage();
    await screen.findByRole("grid", { name: "Repository registrations" });
    expect(
      screen.getByText(
        /Register a repository here or with hsctl register repository\. This list shows the registrations that you registered or own, and a platform administrator sees every registration\./u,
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-03, WEB-REPO-03.02
  it("searches once with the literal text after the debounce", async () => {
    renderPage();
    await screen.findByRole("link", { name: "app" });
    await userEvent.type(
      screen.getByLabelText("Search by name or URL"),
      "my_app%",
    );
    await waitFor(() => {
      expect(lastListRequest()).toMatchObject({ page: 1, search: "my_app%" });
    });
    const searched = listRequests().filter(({ search }) => search !== "");
    expect(searched).toHaveLength(1);
  });

  // Verifies: WEB-REPO-03
  it("filters by state and shows a removable chip", async () => {
    renderPage({ ...defaultRepositoryRegistrationListRequest, page: 2 });
    await screen.findByRole("grid");

    await userEvent.click(
      screen.getByRole("button", { name: "Filter by state" }),
    );
    await userEvent.click(screen.getByRole("option", { name: "Expired" }));

    await waitFor(() => {
      expect(lastListRequest()).toMatchObject({ page: 1, state: "Expired" });
    });
    await userEvent.click(
      screen.getByRole("button", { name: "Remove filter Expired" }),
    );
    await waitFor(() => {
      expect(lastListRequest()?.state).toBeUndefined();
    });
  });

  // Verifies: WEB-DATA-05, WEB-DATA-05.02, WEB-REPO-02
  it("replaces history for filter changes and Clear all, and adds it for a sort", async () => {
    const onListStateChange = vi.fn<ListStateChange>();
    renderPage(defaultRepositoryRegistrationListRequest, onListStateChange);
    await screen.findByRole("grid");

    await userEvent.click(
      screen.getByRole("button", { name: "Filter by state" }),
    );
    await userEvent.click(screen.getByRole("option", { name: "Expired" }));
    expect(onListStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 1, state: "Expired" }),
      { replace: true },
    );

    await userEvent.click(
      screen.getByRole("button", { name: "Remove filter Expired" }),
    );
    expect(onListStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ state: undefined }),
      { replace: true },
    );

    await userEvent.click(
      screen.getByRole("button", { name: "Filter by state" }),
    );
    await userEvent.click(screen.getByRole("option", { name: "Expired" }));
    await userEvent.click(
      within(screen.getByRole("group", { name: "Active filters" })).getByRole(
        "button",
        { name: "Clear all filters" },
      ),
    );
    expect(onListStateChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 1, search: "", state: undefined }),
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

  // Verifies: WEB-REPO-03
  it("sorts by name on the server and only Name and Created sort", async () => {
    renderPage();
    const table = await screen.findByRole("grid");

    await userEvent.click(within(table).getByRole("button", { name: "Name" }));

    await waitFor(() => {
      expect(lastListRequest()).toMatchObject({ order: "asc", sort: "name" });
    });
    expect(within(table).getByRole("button", { name: "Created" })).toBeTruthy();
    for (const name of [
      "Repository",
      "State",
      "Reason",
      "Import problems",
      "Registrant",
    ]) {
      expect(within(table).queryByRole("button", { name })).toBeNull();
    }
  });

  // Verifies: WEB-REPO-03.03
  it("moves a page after the last page to the last page", async () => {
    operations.listRepositoryRegistrations.mockImplementation((request) =>
      Promise.resolve(
        request.page === 2
          ? {
              items: [pendingRepositoryRegistration],
              page: 2,
              size: 20,
              total: 21,
            }
          : { items: [], page: request.page, size: 20, total: 21 },
      ),
    );
    renderPage({ ...defaultRepositoryRegistrationListRequest, page: 9 });

    const table = await screen.findByRole("grid");
    expect(within(table).getByRole("link", { name: "app" })).toBeTruthy();
    expect(listRequests().map(({ page }) => page)).toEqual([9, 2]);
    expect(screen.queryByRole("heading", { name: ownEmptyTitle })).toBeNull();
  });

  it("shows the loading state", () => {
    operations.listRepositoryRegistrations.mockReturnValue(
      new Promise(() => undefined),
    );
    renderPage();
    expect(
      screen.getByRole("progressbar", {
        name: "Loading repository registrations",
      }),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-03, WEB-REPO-03.04
  it("says a user without platform:admin has no own registration", async () => {
    session.user = { preferredUsername: "user-b" };
    operations.listRepositoryRegistrations.mockResolvedValue(emptyPage);
    renderPage();
    expect(
      await screen.findByRole("heading", { name: ownEmptyTitle }),
    ).toBeTruthy();
    expect(screen.getByText(ownEmptyBody)).toBeTruthy();
    expect(screen.queryByRole("heading", { name: allEmptyTitle })).toBeNull();
    expect(screen.queryByRole("grid")).toBeNull();
    expect(screen.queryByLabelText("Search by name or URL")).toBeNull();
  });

  // Verifies: WEB-REPO-03, WEB-REPO-03.04
  it.each<[string, boolean, string[]]>([
    ["a platform admin", true, ["platform:admin"]],
    ["no-auth development mode", false, []],
  ])(
    "says no repository is registered for %s",
    async (_audience, authEnabled, roles) => {
      session.authEnabled = authEnabled;
      session.roles = roles;
      session.user = { preferredUsername: authEnabled ? "admin-a" : "" };
      operations.listRepositoryRegistrations.mockResolvedValue(emptyPage);
      renderPage();
      expect(
        await screen.findByRole("heading", { name: allEmptyTitle }),
      ).toBeTruthy();
      expect(screen.getByText(allEmptyBody)).toBeTruthy();
      expect(screen.queryByRole("heading", { name: ownEmptyTitle })).toBeNull();
    },
  );

  // Verifies: WEB-REPO-03, WEB-REPO-03.04
  it("shows the rows and the total of the API response to a platform admin", async () => {
    session.roles = ["platform:admin"];
    session.user = { preferredUsername: "admin-a" };
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [
        { ...pendingRepositoryRegistration, registrant: "user-a" },
        { ...verifiedRepositoryRegistration, owners: ["user-c"] },
      ],
      page: 1,
      size: 20,
      total: 2,
    });
    renderPage();
    const table = await screen.findByRole("grid", {
      name: "Repository registrations",
    });
    expect(within(table).getByRole("link", { name: "app" })).toBeTruthy();
    expect(within(table).getByRole("link", { name: "payments" })).toBeTruthy();
    expect(within(table).getByText("user-a")).toBeTruthy();
  });

  // Verifies: WEB-REPO-03
  it("takes the rows and the total from the API without client-side counting", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [{ ...pendingRepositoryRegistration, registrant: "user-a" }],
      page: 1,
      size: 20,
      total: 45,
    });
    renderPage();
    const table = await screen.findByRole("grid", {
      name: "Repository registrations",
    });
    // A row whose registrant is not the session user is still shown: the API
    // decides visibility (PLAT-DATA-41). Paging follows the API's total of
    // 45, not the one row on screen.
    expect(within(table).getAllByRole("link")).toHaveLength(1);
    expect(within(table).getByText("user-a")).toBeTruthy();
    const nextPage = screen.getAllByRole("button", { name: "Go to next page" });
    expect(nextPage.length).toBeGreaterThan(0);
    for (const button of nextPage) {
      expect(button.hasAttribute("disabled")).toBe(false);
    }
  });

  it("shows the filtered empty state with clear all", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue(emptyPage);
    renderPage({ ...defaultRepositoryRegistrationListRequest, search: "x" });
    expect(
      await screen.findByRole("heading", { name: "No registration matches" }),
    ).toBeTruthy();
    expect(
      screen.getAllByRole("button", { name: "Clear all filters" }).length,
    ).toBeGreaterThan(0);
  });

  // Verifies: WEB-REPO-03.03
  it("focuses the heading when clearing filters reaches the Empty state", async () => {
    operations.listRepositoryRegistrations.mockResolvedValue(emptyPage);
    renderPage({
      ...defaultRepositoryRegistrationListRequest,
      state: "Expired",
    });
    await screen.findByRole("heading", { name: "No registration matches" });

    await userEvent.click(
      within(screen.getByRole("group", { name: "Active filters" })).getByRole(
        "button",
        { name: "Clear all filters" },
      ),
    );

    await screen.findByRole("heading", { name: ownEmptyTitle });
    const heading = screen.getByRole("heading", {
      level: 1,
      name: "Repositories",
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(heading);
    });
  });

  it("shows the load error and retries", async () => {
    operations.listRepositoryRegistrations.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    renderPage();
    // The query retries once before it fails (WEB-REPO-08).
    expect(
      await screen.findByText(
        "The registrations could not be loaded",
        undefined,
        { timeout: 4000 },
      ),
    ).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1 })).toBeTruthy();
    const calls = operations.listRepositoryRegistrations.mock.calls.length;
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [pendingRepositoryRegistration],
      page: 1,
      size: 20,
      total: 1,
    });

    await userEvent.click(screen.getByRole("button", { name: "Try again" }));

    expect(await screen.findByRole("grid")).toBeTruthy();
    expect(
      operations.listRepositoryRegistrations.mock.calls.length,
    ).toBeGreaterThan(calls);
  });
});

describe("RepositoryRegistrationsPage delete entry point", () => {
  // Verifies: WEB-REPO-14.04
  it("leaves the action cells empty for a user who may not delete", async () => {
    // user-b neither registered nor owns any row of the page.
    session.user = { preferredUsername: "user-b" };
    renderPage();
    const table = await screen.findByRole("grid");
    await within(table).findByText("payments");
    expect(
      within(table).queryByRole("button", { name: /^Actions for/u }),
    ).toBeNull();
  });

  // Verifies: WEB-REPO-14.01, WEB-REPO-14.03
  it("offers Delete to an owner and to the registrant of an unowned row", async () => {
    session.user = { preferredUsername: "srivera" };
    renderPage();
    const table = await screen.findByRole("grid");
    expect(
      await within(table).findByRole("button", { name: "Actions for app" }),
    ).toBeTruthy();
    expect(
      within(table).getByRole("button", { name: "Actions for payments" }),
    ).toBeTruthy();
    // r3 has no registrant and no owners, so srivera may not delete it.
    expect(
      within(table).queryByRole("button", { name: "Actions for future" }),
    ).toBeNull();
  });

  // Verifies: WEB-REPO-09, WEB-REPO-10, WEB-REPO-15.02, WEB-REPO-16.01
  it("deletes a row after one confirm action and focuses the heading", async () => {
    session.user = { preferredUsername: "srivera" };
    operations.getRepositoryRegistration.mockResolvedValue({
      ...verifiedRepositoryRegistration,
      importedResources: noImportedResources,
    });
    operations.deleteRepositoryRegistration.mockResolvedValue(undefined);
    renderPage();
    const table = await screen.findByRole("grid");
    await userEvent.click(
      await within(table).findByRole("button", {
        name: "Actions for payments",
      }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Delete" }));

    const dialog = await screen.findByRole("dialog", {
      name: /Permanently delete registration payments\?/u,
    });
    expect(
      await within(dialog).findByText(/removes only the registration/u),
    ).toBeTruthy();
    expect(within(dialog).queryByRole("textbox")).toBeNull();
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledWith(
      "row",
      "single",
    );
    operations.listRepositoryRegistrations.mockResolvedValue({
      items: [pendingRepositoryRegistration],
      page: 1,
      size: 20,
      total: 1,
    });

    await userEvent.click(
      within(dialog).getByRole("button", { name: "Delete" }),
    );

    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
    });
    expect(operations.deleteRepositoryRegistration).toHaveBeenCalledWith("r2");
    await waitFor(() => {
      expect(within(table).queryByText("payments")).toBeNull();
    });
    const heading = screen.getByRole("heading", {
      level: 1,
      name: "Repositories",
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(heading);
    });
    expect(screen.getByText("Registration payments deleted")).toBeTruthy();
  });

  // Verifies: WEB-REPO-10
  it("returns focus to the row menu toggle after Cancel", async () => {
    session.user = { preferredUsername: "srivera" };
    operations.getRepositoryRegistration.mockResolvedValue({
      ...verifiedRepositoryRegistration,
      importedResources: noImportedResources,
    });
    renderPage();
    const table = await screen.findByRole("grid");
    const toggle = await within(table).findByRole("button", {
      name: "Actions for payments",
    });
    await userEvent.click(toggle);
    await userEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog", {
      name: /Permanently delete registration payments\?/u,
    });
    await within(dialog).findByText(/removes only the registration/u);

    await userEvent.click(
      within(dialog).getByRole("button", { name: "Cancel" }),
    );

    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(toggle);
    });
    expect(operations.deleteRepositoryRegistration).not.toHaveBeenCalled();
  });
});
