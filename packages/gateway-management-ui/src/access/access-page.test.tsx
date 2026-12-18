import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  defaultGatewayAccessListRequest,
  GatewayOperationError,
  type GatewayAccessCapabilities,
  type GatewayAccessGrantRecord,
  type GatewayAccessListRequest,
  type GatewayAccessPage,
  type GatewayOperations,
} from "../application/gateway-types";
import { GatewayUiProvider } from "../gateway-ui-provider";
import type { GatewayCollectionStateChangeReason } from "../shared/resource-table";
import { AccessPage, type AccessPageProps } from "./access-page";

const creator: GatewayAccessGrantRecord = {
  grantedAt: "2026-08-21T12:00:00Z",
  name: "Olivia Owner",
  role: "owner",
  roleBindingId: "rb-owner",
  userId: "u-owner",
  username: "owner1",
  workspaces: [],
};
const secondOwner: GatewayAccessGrantRecord = {
  grantedAt: "2026-08-21T12:00:00Z",
  name: "Owen Two",
  role: "owner",
  roleBindingId: "rb-owner-2",
  userId: "u-owner-2",
  username: "owner2",
  workspaces: [],
};
const admin: GatewayAccessGrantRecord = {
  grantedAt: "2026-08-21T12:00:00Z",
  name: "Amy Admin",
  role: "admin",
  roleBindingId: "rb-admin",
  userId: "u-admin",
  username: "admin1",
  workspaces: [],
};
const user: GatewayAccessGrantRecord = {
  grantedAt: "2026-08-21T12:00:00Z",
  name: "Uma User",
  role: "user",
  roleBindingId: "rb-user",
  userId: "u-user",
  username: "user1",
  workspaces: ["research", "default"],
};

const fleetBot: GatewayAccessGrantRecord = {
  canViewServiceAccount: true,
  clientId: "hs-psa-35GtY7",
  grantedAt: "2026-11-04T10:20:00Z",
  name: "fleet-bot",
  role: "admin",
  roleBindingId: "rb-fleet-bot",
  serviceAccountId: "35GtY7",
  userId: "u-fleet-bot",
  username: "service-account-hs-psa-35GtY7",
  workspaces: [],
};
const securityScanner: GatewayAccessGrantRecord = {
  canViewServiceAccount: false,
  clientId: "hs-psa-9Wq4Lm",
  grantedAt: "2026-11-12T15:05:00Z",
  name: "security-scanner",
  role: "user",
  roleBindingId: "rb-security-scanner",
  serviceAccountId: "9Wq4Lm",
  userId: "u-security-scanner",
  username: "service-account-hs-psa-9Wq4Lm",
  workspaces: ["default"],
};

const ownerCapabilities: GatewayAccessCapabilities = {
  callerRole: "owner",
  canManageAccess: true,
  canManageOwners: true,
};
const adminCapabilities: GatewayAccessCapabilities = {
  callerRole: "admin",
  canManageAccess: true,
  canManageOwners: false,
};
const viewerCapabilities: GatewayAccessCapabilities = {
  callerRole: "user",
  canManageAccess: false,
  canManageOwners: false,
};

type AccessCollectionStateChange = (
  state: GatewayAccessListRequest,
  reason: GatewayCollectionStateChangeReason,
) => void;

// One page of the access list as the server returns it for a request, with
// `total` grants in all.
function serverAccessPage(
  request: { page: number; size: number },
  total: number,
): GatewayAccessPage {
  const start = (request.page - 1) * request.size;
  const count = Math.max(0, Math.min(request.size, total - start));
  return {
    ...accessPage(
      Array.from({ length: count }, (_unused, index) => {
        const id = `${String(request.page)}-${String(index)}`;
        return {
          ...admin,
          name: `Person ${id}`,
          roleBindingId: `rb-${id}`,
          userId: `u-${id}`,
          username: `person-${id}`,
        };
      }),
      ownerCapabilities,
    ),
    page: request.page,
    size: request.size,
    total,
  };
}

function accessPage(
  items: readonly GatewayAccessGrantRecord[],
  capabilities: GatewayAccessCapabilities,
  workspaces: readonly string[] = ["default", "research"],
): GatewayAccessPage {
  return {
    capabilities,
    items,
    page: 1,
    size: 20,
    total: items.length,
    workspaceVisibility: { status: "available" },
    workspaces,
  };
}

const mocks = vi.hoisted(() => ({
  accountSubject: vi.fn(),
  change: vi.fn(),
  findAccounts: vi.fn(),
  grant: vi.fn(),
  lookup: vi.fn(),
  list: vi.fn(),
  revoke: vi.fn(),
  search: vi.fn(),
}));

const operations: GatewayOperations = {
  changeGatewayAccessRole: mocks.change,
  createOpenShellGatewayServiceAccount: vi.fn(),
  deleteOpenShellGatewayServiceAccount: vi.fn(),
  findGatewayPlacements: vi.fn(),
  getGateway: vi.fn(),
  getGatewayPlacement: vi.fn(),
  getGatewayPlacements: vi.fn(),
  getOpenShellGatewayServiceAccount: vi.fn(),
  grantGatewayAccess: mocks.grant,
  listGatewayAccess: mocks.list,
  listGateways: vi.fn(),
  listOpenShellGatewayServiceAccounts: vi.fn(),
  provisionGateway: vi.fn(),
  removeGateway: vi.fn(),
  renameGateway: vi.fn(),
  revokeGatewayAccess: mocks.revoke,
  revokeOpenShellGatewayServiceAccount: vi.fn(),
  updateOpenShellGatewayServiceAccountRole: vi.fn(),
  searchGatewayDirectory: mocks.search,
  findGrantablePlatformServiceAccounts: mocks.findAccounts,
  lookupGatewayAccessServiceAccount: mocks.lookup,
  getPlatformServiceAccountSubject: mocks.accountSubject,
};

function renderPage(
  currentUser?: { username?: string },
  accessProps: Omit<AccessPageProps, "gatewayId"> = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: {
      mutations: { retry: false },
      queries: { retry: false },
    },
  });
  const navigate = vi.fn();
  const tree = (props: Omit<AccessPageProps, "gatewayId">) => (
    <IntlProvider locale="en">
      <QueryClientProvider client={queryClient}>
        <GatewayUiProvider
          currentUser={currentUser}
          gateways={operations}
          navigation={{
            collectionHref: "/",
            createHref: "/gateways/new",
            detailHref: (id) => `/gateways/${id}`,
            navigate,
            platformServiceAccountDetailHref: (id) =>
              `/platform-service-accounts/${id}`,
            platformServiceAccountsHref: "/platform-service-accounts",
          }}
        >
          <AccessPage gatewayId="gateway-1" {...props} />
        </GatewayUiProvider>
      </QueryClientProvider>
    </IntlProvider>
  );
  const view = render(tree(accessProps));
  /** Renders the page with new props, as the host does after a URL change. */
  const rerenderPage = (props: Omit<AccessPageProps, "gatewayId">) => {
    view.rerender(tree(props));
  };
  return { ...view, queryClient, rerenderPage };
}

/** The header's sort state; a header without `aria-sort` is not sorted. */
function columnSortState(name: string): string {
  return (
    screen.getByRole("columnheader", { name }).getAttribute("aria-sort") ??
    "none"
  );
}

describe("AccessPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.list.mockResolvedValue(
      accessPage([creator, secondOwner, admin, user], ownerCapabilities),
    );
    mocks.search.mockResolvedValue([]);
    mocks.grant.mockResolvedValue(user);
    mocks.change.mockResolvedValue({ ...user, role: "admin" });
    mocks.revoke.mockResolvedValue(undefined);
  });

  // Verifies: WEB-ACC-02.01
  it("renders names, user IDs, and roles", async () => {
    renderPage();
    expect(await screen.findByText("Olivia Owner")).toBeTruthy();
    expect(screen.getByText("owner1")).toBeTruthy();
    expect(screen.getByText("Amy Admin")).toBeTruthy();
    expect(screen.getByText("Uma User")).toBeTruthy();
    expect(screen.getAllByText("Admin").length).toBeGreaterThanOrEqual(1);
    const expectedWidths: Record<string, string> = {
      "User ID": "25",
      "Gateway role": "25",
      Workspaces: "50",
    };
    Object.entries(expectedWidths).forEach(([name, width]) => {
      expect(screen.getByRole("columnheader", { name }).className).toContain(
        `pf-m-width-${width}`,
      );
    });
    expect(
      screen.getAllByRole("listitem").map((item) => item.textContent),
    ).toEqual(["default", "research"]);
  });

  it("filters by workspace server-side", async () => {
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("Uma User");

    await user.click(
      screen.getByRole("button", { name: "Filter by workspace" }),
    );
    await user.click(screen.getByRole("option", { name: "research" }));

    await waitFor(() => {
      expect(mocks.list).toHaveBeenLastCalledWith(
        "gateway-1",
        expect.objectContaining({ page: 1, workspace: "research" }),
        expect.any(AbortSignal),
      );
    });
  });

  // Verifies: GTW-BOOT-08.03
  it("shows access rows with a warning when workspace memberships are unavailable", async () => {
    mocks.list.mockResolvedValue({
      ...accessPage([creator, user], ownerCapabilities, []),
      items: [creator, { ...user, workspaces: [] }],
      workspaceVisibility: {
        detail:
          "HyperShell could not connect to the OpenShell gateway to read workspace memberships.",
        status: "unavailable",
      },
    });
    renderPage();

    expect(await screen.findByText("Uma User")).toBeTruthy();
    expect(screen.getByText("Olivia Owner")).toBeTruthy();
    expect(
      screen.getByText("Workspace memberships can't be shown right now"),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "HyperShell could not connect to the OpenShell gateway to read workspace memberships.",
      ),
    ).toBeTruthy();
    expect(screen.getByText("Unavailable")).toBeTruthy();
    expect(screen.getByText("All workspaces")).toBeTruthy();
    expect(screen.queryByText("None")).toBeNull();
    expect(screen.queryByText("Couldn't load access")).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Filter by workspace" }),
    ).toBeNull();

    mocks.list.mockClear();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => {
      expect(mocks.list).toHaveBeenCalled();
    });
  });

  it("hides the workspace filter when the gateway has one workspace", async () => {
    mocks.list.mockResolvedValue(
      accessPage([user], ownerCapabilities, ["default"]),
    );
    renderPage();
    await screen.findByText("Uma User");
    expect(
      screen.queryByRole("button", { name: "Filter by workspace" }),
    ).toBeNull();
  });

  // Verifies: WEB-ACC-03.06
  it("keeps a workspace filter from the URL visible when workspace memberships are unavailable", async () => {
    const user1 = userEvent.setup();
    const onCollectionStateChange = vi.fn<AccessCollectionStateChange>();
    const collectionState: GatewayAccessListRequest = {
      ...defaultGatewayAccessListRequest,
      workspace: "team-a",
    };
    mocks.list.mockResolvedValue({
      ...accessPage([creator, user], ownerCapabilities, []),
      items: [creator, { ...user, workspaces: [] }],
      workspaceVisibility: { status: "unavailable" },
    });
    const { rerenderPage } = renderPage(undefined, {
      collectionState,
      onCollectionStateChange,
    });
    await screen.findByText("Uma User");

    expect(mocks.list).toHaveBeenCalledWith(
      "gateway-1",
      collectionState,
      expect.any(AbortSignal),
    );
    const workspaceFilter = screen.getByRole("button", {
      name: "Filter by workspace",
    });
    expect(workspaceFilter.textContent).toContain("team-a");

    await user1.click(workspaceFilter);
    await user1.click(screen.getByRole("option", { name: "All workspaces" }));
    const cleared: GatewayAccessListRequest = {
      ...collectionState,
      page: 1,
      workspace: undefined,
    };
    expect(onCollectionStateChange).toHaveBeenLastCalledWith(cleared, "filter");

    rerenderPage({ collectionState: cleared, onCollectionStateChange });
    await waitFor(() => {
      expect(mocks.list).toHaveBeenLastCalledWith(
        "gateway-1",
        cleared,
        expect.any(AbortSignal),
      );
    });
    expect(await screen.findByText("Uma User")).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Filter by workspace" }),
    ).toBeNull();
  });

  // Verifies: WEB-ACC-03.06
  it("keeps a workspace filter from the URL visible when the gateway has one workspace", async () => {
    mocks.list.mockResolvedValue(
      accessPage([user], ownerCapabilities, ["default"]),
    );
    renderPage(undefined, {
      collectionState: {
        ...defaultGatewayAccessListRequest,
        workspace: "default",
      },
      onCollectionStateChange: vi.fn<AccessCollectionStateChange>(),
    });
    await screen.findByText("Uma User");

    expect(
      screen.getByRole("button", { name: "Filter by workspace" }).textContent,
    ).toContain("default");
  });

  // Verifies: WEB-ACC-08.01
  it("disables the sole owner's controls", async () => {
    mocks.list.mockResolvedValue(accessPage([creator], ownerCapabilities));
    renderPage();
    await screen.findByText("Olivia Owner");
    // Both the inline role control and the remove action carry the reason.
    const controls = screen.getAllByRole<HTMLButtonElement>("button", {
      name: "A gateway must keep at least one owner.",
    });
    expect(controls.length).toBeGreaterThanOrEqual(1);
    controls.forEach((control) => {
      expect(control.getAttribute("aria-disabled")).toBe("true");
    });
  });

  // Verifies: WEB-ACC-07.02
  it("disables owner rows for a non-owner admin", async () => {
    mocks.list.mockResolvedValue(
      accessPage([creator, user], adminCapabilities),
    );
    renderPage();
    await screen.findByText("Olivia Owner");
    // The owner row's controls are disabled with the owner-only reason.
    const ownerControls = screen.getAllByRole<HTMLButtonElement>("button", {
      name: "Only owners can change or remove an owner.",
    });
    expect(ownerControls.length).toBeGreaterThanOrEqual(1);
    ownerControls.forEach((control) => {
      expect(control.getAttribute("aria-disabled")).toBe("true");
    });
    // The user row remains actionable.
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: "Remove access: Uma User",
      }).disabled,
    ).toBe(false);
  });

  it("filters by search text and role", async () => {
    const user1 = userEvent.setup();
    renderPage();
    await screen.findByText("Olivia Owner");

    await user1.type(
      screen.getByRole("textbox", {
        name: "Find people or service accounts",
      }),
      "ali",
    );
    await waitFor(
      () => {
        expect(mocks.list).toHaveBeenLastCalledWith(
          "gateway-1",
          expect.objectContaining({ search: "ali" }),
          expect.any(AbortSignal),
        );
      },
      { timeout: 2_000 },
    );

    await user1.click(
      screen.getByRole("button", { name: "Filter by gateway role" }),
    );
    await user1.click(screen.getByRole("option", { name: "User" }));
    await waitFor(() => {
      expect(mocks.list).toHaveBeenLastCalledWith(
        "gateway-1",
        expect.objectContaining({ role: "user" }),
        expect.any(AbortSignal),
      );
    });
  });

  // Verifies: WEB-ACC-03, WEB-GLIS-34
  it("accepts at most 128 search characters", async () => {
    renderPage();
    await screen.findByText("Olivia Owner");

    expect(
      screen
        .getByRole("textbox", { name: "Find people or service accounts" })
        .getAttribute("maxlength"),
    ).toBe("128");
  });

  // Verifies: WEB-GLIS-34, WEB-ACC-03
  it("sorts by name, user ID, and role on the server", async () => {
    const user1 = userEvent.setup();
    renderPage();
    await screen.findByText("Olivia Owner");

    // The default sort, newest grant first, has no column, so no column header
    // is the active sort. Workspaces cannot be sorted (WEB-ACC-03).
    for (const name of ["Name", "User ID", "Gateway role"]) {
      expect(columnSortState(name)).toBe("none");
    }
    const workspacesHeader = screen.getByRole("columnheader", {
      name: "Workspaces",
    });
    expect(within(workspacesHeader).queryByRole("button")).toBeNull();

    const sortBy = async (name: string) => {
      const header = screen.getByRole("columnheader", { name });
      await user1.click(within(header).getByRole("button"));
    };
    await sortBy("Name");
    await waitFor(() => {
      expect(mocks.list).toHaveBeenLastCalledWith(
        "gateway-1",
        expect.objectContaining({ order: "asc", page: 1, sort: "name" }),
        expect.any(AbortSignal),
      );
    });
    expect(
      screen
        .getByRole("columnheader", { name: "Name" })
        .getAttribute("aria-sort"),
    ).toBe("ascending");

    await sortBy("Name");
    await waitFor(() => {
      expect(mocks.list).toHaveBeenLastCalledWith(
        "gateway-1",
        expect.objectContaining({ order: "desc", sort: "name" }),
        expect.any(AbortSignal),
      );
    });

    await sortBy("User ID");
    await waitFor(() => {
      expect(mocks.list).toHaveBeenLastCalledWith(
        "gateway-1",
        expect.objectContaining({ order: "asc", sort: "username" }),
        expect.any(AbortSignal),
      );
    });

    await sortBy("Gateway role");
    await waitFor(() => {
      expect(mocks.list).toHaveBeenLastCalledWith(
        "gateway-1",
        expect.objectContaining({ order: "asc", sort: "role" }),
        expect.any(AbortSignal),
      );
    });
  });

  // Verifies: WEB-GLIS-34.01
  it("shows the host's table state and reports a sort change on the first page", async () => {
    const user1 = userEvent.setup();
    const onCollectionStateChange = vi.fn<AccessCollectionStateChange>();
    const collectionState: GatewayAccessListRequest = {
      ...defaultGatewayAccessListRequest,
      order: "asc",
      page: 2,
      role: "admin",
      search: "dana",
      sort: "name",
    };
    mocks.list.mockImplementation(
      (_gatewayId: string, request: GatewayAccessListRequest) =>
        Promise.resolve(serverAccessPage(request, 21)),
    );
    renderPage(undefined, { collectionState, onCollectionStateChange });
    await screen.findByText("Person 2-0");

    expect(mocks.list).toHaveBeenCalledWith(
      "gateway-1",
      collectionState,
      expect.any(AbortSignal),
    );
    expect(
      screen
        .getByRole("columnheader", { name: "Name" })
        .getAttribute("aria-sort"),
    ).toBe("ascending");
    const search = screen.getByRole<HTMLInputElement>("textbox", {
      name: "Find people or service accounts",
    });
    expect(search.value).toBe("dana");

    const userIdHeader = screen.getByRole("columnheader", { name: "User ID" });
    await user1.click(within(userIdHeader).getByRole("button"));
    expect(onCollectionStateChange).toHaveBeenLastCalledWith(
      { ...collectionState, order: "asc", page: 1, sort: "username" },
      "sort",
    );
  });

  // Verifies: WEB-GLIS-34
  it("asks the host to replace a page past the last page with the last page", async () => {
    const onCollectionStateChange = vi.fn<AccessCollectionStateChange>();
    const collectionState: GatewayAccessListRequest = {
      ...defaultGatewayAccessListRequest,
      page: 5,
      role: "admin",
    };
    mocks.list.mockImplementation(
      (_gatewayId: string, request: GatewayAccessListRequest) =>
        Promise.resolve(serverAccessPage(request, 25)),
    );
    renderPage(undefined, { collectionState, onCollectionStateChange });

    await waitFor(() => {
      expect(onCollectionStateChange).toHaveBeenCalledWith(
        { ...collectionState, page: 2 },
        "page-correction",
      );
    });
    // The empty page past the end shows loading, not the empty state.
    expect(
      screen.getByRole("progressbar", { name: "Loading access" }),
    ).toBeTruthy();
    expect(screen.queryByText("No matching people")).toBeNull();
    expect(screen.queryByText("No access grants")).toBeNull();
  });

  // Verifies: WEB-GLIS-34
  it("moves to the last page when the current page no longer has rows", async () => {
    const user1 = userEvent.setup();
    // 21 grants over a page size of 20: page 2 holds one grant until the
    // server reports that it was removed.
    let total = 21;
    mocks.list.mockImplementation(
      (_gatewayId: string, request: GatewayAccessListRequest) =>
        Promise.resolve(serverAccessPage(request, total)),
    );
    renderPage();
    await screen.findByText("Person 1-0");

    const nextPageButton = screen.getAllByRole("button", {
      name: "Go to next page",
    })[0];
    if (!nextPageButton) {
      throw new Error("Expected the next-page button");
    }
    await user1.click(nextPageButton);
    await screen.findByText("Person 2-0");

    total = 20;
    await user1.click(
      screen.getByRole("button", { name: "Refresh access list" }),
    );

    expect(await screen.findByText("Person 1-0")).toBeTruthy();
    expect(screen.queryByText("Person 2-0")).toBeNull();
    expect(screen.queryByText("No access grants")).toBeNull();
  });

  it("changes a role inline", async () => {
    const user1 = userEvent.setup();
    mocks.list.mockResolvedValue(accessPage([user], ownerCapabilities));
    renderPage();
    await screen.findByText("Uma User");

    await user1.click(
      screen.getByRole("button", { name: "Change gateway role: Uma User" }),
    );
    await user1.click(screen.getByRole("option", { name: "Admin" }));
    await waitFor(() => {
      expect(mocks.change).toHaveBeenCalledWith("gateway-1", "u-user", "admin");
    });
  });

  // Verifies: WEB-ACC-05.03, WEB-GLIS-20.05, WEB-GLIS-25.04
  it("confirms before a user changes their own role", async () => {
    const user1 = userEvent.setup();
    // Two owners so the self owner row is editable (not the last owner), and the
    // caller is the second owner.
    mocks.list.mockResolvedValue(
      accessPage([creator, secondOwner], ownerCapabilities),
    );
    renderPage({ username: "owner2" });
    await screen.findByText("Owen Two");

    await user1.click(
      screen.getByRole("button", { name: "Change gateway role: Owen Two" }),
    );
    await user1.click(screen.getByRole("option", { name: "Admin" }));

    // The change is held until the user confirms in the modal.
    const dialog = await screen.findByRole("dialog", {
      name: "Change your own gateway role?",
    });
    expect(mocks.change).not.toHaveBeenCalled();
    // Change your own gateway role: a primary confirming button and a plain
    // title with no warning icon (WEB-GLIS-20.05).
    const confirm = within(dialog).getByRole("button", {
      name: "Change my gateway role",
    });
    expect(confirm.className).toContain("pf-m-primary");
    expect(confirm.className).not.toContain("pf-m-danger");
    expect(
      within(dialog).getByRole("button", { name: "Cancel" }).className,
    ).toContain("pf-m-link");
    expect(dialog.querySelector(".pf-v6-c-modal-box__title-icon")).toBeNull();
    expect(
      dialog.querySelector(".pf-v6-c-modal-box__title")?.className,
    ).not.toContain("pf-m-warning");

    await user1.click(confirm);
    await waitFor(() => {
      expect(mocks.change).toHaveBeenCalledWith(
        "gateway-1",
        "u-owner-2",
        "admin",
      );
    });
  });

  // Verifies: WEB-ACC-05.04
  it("changes another user's role without a confirmation modal", async () => {
    const user1 = userEvent.setup();
    mocks.list.mockResolvedValue(accessPage([user], ownerCapabilities));
    // The caller is someone other than the row being edited.
    renderPage({ username: "owner2" });
    await screen.findByText("Uma User");

    await user1.click(
      screen.getByRole("button", { name: "Change gateway role: Uma User" }),
    );
    await user1.click(screen.getByRole("option", { name: "Admin" }));
    await waitFor(() => {
      expect(mocks.change).toHaveBeenCalledWith("gateway-1", "u-user", "admin");
    });
    expect(
      screen.queryByRole("dialog", { name: "Change your own gateway role?" }),
    ).toBeNull();
  });

  // Verifies: WEB-ACC-06.01, WEB-GLIS-20.04, WEB-GLIS-25.04
  it("removes access with confirmation", async () => {
    const user1 = userEvent.setup();
    mocks.list.mockResolvedValue(accessPage([user], ownerCapabilities));
    renderPage();
    await screen.findByText("Uma User");

    await user1.click(
      screen.getByRole("button", { name: "Remove access: Uma User" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: "Warning alert:Remove access for Uma User?",
    });
    // Remove access: a danger confirming button and a warning icon beside the
    // title, because the subject loses access at once (WEB-GLIS-20.04).
    expect(
      within(dialog).getByRole("button", { name: "Remove access" }).className,
    ).toContain("pf-m-danger");
    expect(
      within(dialog).getByRole("button", { name: "Cancel" }).className,
    ).toContain("pf-m-link");
    const title = dialog.querySelector(".pf-v6-c-modal-box__title");
    expect(title?.className).toContain("pf-m-warning");
    expect(
      title?.querySelector(".pf-v6-c-modal-box__title-icon svg"),
    ).toBeTruthy();
    await user1.click(
      within(dialog).getByRole("button", { name: "Remove access" }),
    );
    await waitFor(() => {
      expect(mocks.revoke).toHaveBeenCalledWith("gateway-1", "u-user");
    });
  });

  it("adds a directory user with the owner-only Owner option", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([{ name: "Dana Scully", username: "dana" }]);
    renderPage();
    await screen.findByText("Olivia Owner");

    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    await user1.click(
      within(dialog).getByRole("combobox", {
        name: "Search the identity directory",
      }),
    );
    await user1.click(await screen.findByText(/Dana Scully/u));
    // A pointer selection keeps focus in the input (WEB-UIEX-09).
    expect(document.activeElement).toBe(
      within(dialog).getByRole("combobox", {
        name: "Search the identity directory",
      }),
    );

    // Owner is offered to owner callers.
    expect(within(dialog).getByRole("radio", { name: /Owner/u })).toBeTruthy();
    await user1.click(within(dialog).getByRole("radio", { name: /Owner/u }));
    await user1.click(
      within(dialog).getByRole("button", { name: "Grant access" }),
    );
    await waitFor(() => {
      expect(mocks.grant).toHaveBeenCalledWith("gateway-1", {
        role: "owner",
        skipDefaultWorkspaceBootstrap: false,
        username: "dana",
      });
    });
  });

  // Verifies: WEB-ACC-04.04
  it("says that a person is missing while Grant access is disabled", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([{ name: "Dana Scully", username: "dana" }]);
    renderPage();
    await screen.findByText("Olivia Owner");

    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    const picker = within(dialog).getByRole("combobox", {
      name: "Search the identity directory",
    });
    const confirm = within(dialog).getByRole("button", {
      name: "Grant access",
    });
    const label = dialog.querySelector('label[for="gateway-access-directory"]');
    // The required marker of the form group label.
    expect(label?.textContent).toContain("*");
    expect(picker.getAttribute("aria-required")).toBe("true");
    expect(confirm.hasAttribute("disabled")).toBe(true);
    expect(within(dialog).getByText("Select a person.")).toBeTruthy();
    const describedBy = picker.getAttribute("aria-describedby") ?? "";
    expect(document.getElementById(describedBy)?.textContent).toContain(
      "Select a person.",
    );

    await user1.click(picker);
    await user1.click(await screen.findByText(/Dana Scully/u));
    expect(within(dialog).queryByText("Select a person.")).toBeNull();
    expect(picker.getAttribute("aria-describedby")).toBeNull();
    expect(confirm.hasAttribute("disabled")).toBe(false);
    expect(mocks.grant).not.toHaveBeenCalled();
  });

  /** Types into the Person picker and waits for the people it lists. */
  async function searchPeople(user1: ReturnType<typeof userEvent.setup>) {
    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    const picker = within(dialog).getByRole("combobox", {
      name: "Search the identity directory",
    });
    await user1.type(picker, "da");
    await waitFor(
      () => {
        expect(mocks.search).toHaveBeenCalledWith(
          "gateway-1",
          "da",
          expect.any(AbortSignal),
        );
      },
      { timeout: 2_000 },
    );
    // Found by role, so an option the modal hides from assistive
    // technologies is not found (WEB-UIEX-09).
    const dana = await screen.findByRole("option", { name: /Dana Scully/u });
    return { dana, dialog, picker };
  }

  // Verifies: WEB-ACC-04.03, WEB-UIEX-09.02
  it("selects a person with the keyboard without submitting the dialog", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([
      { name: "Dana Scully", username: "dana" },
      { name: "Dan Ortiz", username: "dortiz" },
    ]);
    renderPage();
    await screen.findByText("Olivia Owner");
    const { dana, dialog, picker } = await searchPeople(user1);
    const dan = screen.getByRole("option", { name: /Dan Ortiz/u });
    expect(dana.closest('[aria-hidden="true"]')).toBeNull();
    expect(picker.getAttribute("aria-activedescendant")).toBeNull();

    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).toBe(dana.id);
    expect(dana.textContent).toContain("dana");
    // Focus wraps at each end.
    await user1.keyboard("{ArrowUp}");
    expect(picker.getAttribute("aria-activedescendant")).toBe(dan.id);
    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).toBe(dana.id);

    await user1.keyboard("{Enter}");
    expect(
      await within(dialog).findByRole("radio", { name: /Owner/u }),
    ).toBeTruthy();
    expect((picker as HTMLInputElement).value).toBe("Dana Scully");
    expect(document.activeElement).toBe(picker);
    expect(picker.getAttribute("aria-expanded")).toBe("false");
    expect(screen.getByRole("dialog", { name: "Grant access" })).toBe(dialog);
    expect(mocks.grant).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UIEX-09.03
  it("closes the person menu with the first Escape and the dialog with the second", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([{ name: "Dana Scully", username: "dana" }]);
    renderPage();
    await screen.findByText("Olivia Owner");
    const { dialog, picker } = await searchPeople(user1);

    // Enter with no focused option selects nothing and submits nothing.
    await user1.keyboard("{Enter}");
    expect(screen.getByRole("option", { name: /Dana Scully/u })).toBeTruthy();
    expect(within(dialog).queryByRole("radio", { name: /Owner/u })).toBeNull();
    expect(mocks.grant).not.toHaveBeenCalled();

    await user1.keyboard("{Escape}");
    expect(picker.getAttribute("aria-expanded")).toBe("false");
    expect((picker as HTMLInputElement).value).toBe("da");
    expect(document.activeElement).toBe(picker);
    expect(screen.getByRole("dialog", { name: "Grant access" })).toBe(dialog);

    await user1.keyboard("{Escape}");
    await waitFor(() => {
      expect(screen.queryByRole("dialog", { name: "Grant access" })).toBeNull();
    });
  });

  // Verifies: WEB-UIEX-09.06
  it("closes the person menu with Tab and moves to the next control", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([{ name: "Dana Scully", username: "dana" }]);
    renderPage();
    await screen.findByText("Olivia Owner");
    const { dialog, picker } = await searchPeople(user1);
    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).not.toBeNull();

    await user1.keyboard("{Tab}");
    expect(picker.getAttribute("aria-expanded")).toBe("false");
    expect(picker.getAttribute("aria-activedescendant")).toBeNull();
    expect((picker as HTMLInputElement).value).toBe("da");
    expect(within(dialog).queryByRole("radio", { name: /Owner/u })).toBeNull();
    // Focus moves on to a control in the dialog, not into the menu.
    expect(document.activeElement).not.toBe(picker);
    expect(dialog.contains(document.activeElement)).toBe(true);
    expect(screen.getByRole("dialog", { name: "Grant access" })).toBe(dialog);
    expect(mocks.grant).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UIEX-09.05
  it("skips the person loading option and does not submit on Enter", async () => {
    const user1 = userEvent.setup();
    renderPage();
    await screen.findByText("Olivia Owner");
    mocks.search.mockReturnValue(new Promise(() => undefined));
    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    const picker = within(dialog).getByRole("combobox", {
      name: "Search the identity directory",
    });
    await user1.type(picker, "da");
    await waitFor(
      () => {
        expect(mocks.search).toHaveBeenCalledWith(
          "gateway-1",
          "da",
          expect.any(AbortSignal),
        );
      },
      { timeout: 2_000 },
    );
    expect(picker.getAttribute("aria-expanded")).toBe("true");

    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).toBeNull();
    await user1.keyboard("{ArrowUp}");
    expect(picker.getAttribute("aria-activedescendant")).toBeNull();
    await user1.keyboard("{Enter}");
    expect(picker.getAttribute("aria-expanded")).toBe("true");
    expect(within(dialog).queryByRole("radio", { name: /Owner/u })).toBeNull();
    expect(screen.getByRole("dialog", { name: "Grant access" })).toBe(dialog);
    expect(mocks.grant).not.toHaveBeenCalled();
  });

  // Verifies: WEB-ACC-05.12
  it("shows the workspace-access command after granting the user role", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([
      { name: "Dana Scully", subject: "sub-dana", username: "dana" },
    ]);
    renderPage();
    await screen.findByText("Olivia Owner");

    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    await user1.click(
      within(dialog).getByRole("combobox", {
        name: "Search the identity directory",
      }),
    );
    await user1.click(await screen.findByText(/Dana Scully/u));
    await user1.click(within(dialog).getByRole("radio", { name: /User/u }));
    await user1.click(
      within(dialog).getByRole("button", { name: "Grant access" }),
    );

    await waitFor(() => {
      expect(mocks.grant).toHaveBeenCalledWith("gateway-1", {
        role: "user",
        skipDefaultWorkspaceBootstrap: false,
        subject: "sub-dana",
        username: "dana",
      });
    });
    // The dialog stays open with the result and a collapsed advanced command
    // for adding the user to another workspace. The grant response tracks no
    // membership, so the result makes no default-workspace claim.
    const resultDialog = screen.getByRole("dialog", { name: "Access granted" });
    expect(within(resultDialog).getByText("Access granted.")).toBeTruthy();
    expect(resultDialog.textContent).not.toContain("can now use");
    // The command text may be split into highlighted tokens, so the tests
    // locate the block by its copy action and read the text content.
    const collapsedCommand = within(resultDialog).getByRole("button", {
      hidden: true,
      name: "Copy workspace access command",
    });
    expect(collapsedCommand.closest("[hidden]")).toBeTruthy();
    await user1.click(
      within(resultDialog).getByRole("button", {
        name: "Advanced: add to another workspace",
      }),
    );
    expect(resultDialog.textContent).toContain(
      "openshell workspace member add",
    );
    expect(resultDialog.textContent).toContain("--subject sub-dana");
    expect(resultDialog.textContent).toContain("WORKSPACE_NAME='default'");
  });

  it("shows grant success while the access list refresh is pending", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([
      { name: "Dana Scully", subject: "sub-dana", username: "dana" },
    ]);
    renderPage();
    await screen.findByText("Olivia Owner");
    mocks.list.mockImplementationOnce(() => new Promise(() => undefined));

    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    await user1.click(
      within(dialog).getByRole("combobox", {
        name: "Search the identity directory",
      }),
    );
    await user1.click(await screen.findByText(/Dana Scully/u));
    await user1.click(within(dialog).getByRole("radio", { name: /User/u }));
    await user1.click(
      within(dialog).getByRole("button", { name: "Grant access" }),
    );

    expect(
      await screen.findByRole("dialog", { name: "Access granted" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-ACC-05.06
  it("allows a user grant to opt out of default-workspace membership", async () => {
    const user1 = userEvent.setup();
    mocks.search.mockResolvedValue([
      { name: "Dana Scully", subject: "sub-dana", username: "dana" },
    ]);
    renderPage();
    await screen.findByText("Olivia Owner");

    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    await user1.click(
      within(dialog).getByRole("combobox", {
        name: "Search the identity directory",
      }),
    );
    await user1.click(await screen.findByText(/Dana Scully/u));
    await user1.click(within(dialog).getByRole("radio", { name: /User/u }));
    const defaultWorkspace = within(dialog).getByRole("checkbox", {
      name: "Automatically add this person to the default workspace",
    });
    expect((defaultWorkspace as HTMLInputElement).checked).toBe(true);
    await user1.click(defaultWorkspace);
    await user1.click(
      within(dialog).getByRole("button", { name: "Grant access" }),
    );

    await waitFor(() => {
      expect(mocks.grant).toHaveBeenCalledWith("gateway-1", {
        role: "user",
        skipDefaultWorkspaceBootstrap: true,
        subject: "sub-dana",
        username: "dana",
      });
    });
    expect(
      screen.getByText("Access granted without default-workspace access."),
    ).toBeTruthy();
  });

  describe("default-workspace membership state", () => {
    const dana: GatewayAccessGrantRecord = {
      grantedAt: "2026-12-01T09:00:00Z",
      name: "Dana Scully",
      role: "user",
      roleBindingId: "rb-dana",
      userId: "u-dana",
      username: "dana",
      workspaces: [],
    };

    async function grantDana() {
      const user1 = userEvent.setup();
      mocks.search.mockResolvedValue([
        { name: "Dana Scully", subject: "sub-dana", username: "dana" },
      ]);
      renderPage();
      await screen.findByText("Olivia Owner");
      await user1.click(screen.getByRole("button", { name: "Grant access" }));
      const dialog = screen.getByRole("dialog", { name: "Grant access" });
      await user1.click(
        within(dialog).getByRole("combobox", {
          name: "Search the identity directory",
        }),
      );
      await user1.click(await screen.findByText(/Dana Scully/u));
      await user1.click(within(dialog).getByRole("radio", { name: /User/u }));
      await user1.click(
        within(dialog).getByRole("button", { name: "Grant access" }),
      );
      return screen.findByRole("dialog", { name: "Access granted" });
    }

    /** The `<tr>` of the row that shows `text`. */
    function rowOf(text: string): HTMLElement {
      const row = screen.getByText(text).closest("tr");
      if (!row) {
        throw new Error(`no table row shows ${text}`);
      }
      return row;
    }

    /** The workspace names that a row's Workspaces cell lists. */
    function listedWorkspaces(text: string): string[] {
      return within(rowOf(text))
        .queryAllByRole("listitem")
        .map((item) => item.textContent.trim());
    }

    function spinnerOf(text: string, name: string) {
      return within(rowOf(text)).queryByRole("progressbar", {
        name: `Adding ${name} to the default workspace`,
      });
    }

    /** The toast with this title, or null. */
    function toast(title: string): HTMLElement | null {
      const titleElement = screen.queryByText(title);
      const alert = titleElement?.closest<HTMLElement>(".pf-v6-c-alert");
      return alert ?? null;
    }

    /** Waits for the toast with this title. */
    async function findToast(title: string): Promise<HTMLElement> {
      const titleElement = await screen.findByText(title);
      const alert = titleElement.closest<HTMLElement>(".pf-v6-c-alert");
      if (!alert) {
        throw new Error(`${title} is not a toast`);
      }
      return alert;
    }

    function readyToast(name: string) {
      return toast(`${name} added to the default workspace`);
    }

    function failedToast(name: string) {
      return toast(`HyperShell couldn't add ${name} to the default workspace`);
    }

    /** Closes a dialog with one of its Close buttons. */
    async function closeDialog(
      user1: ReturnType<typeof userEvent.setup>,
      dialog: HTMLElement,
    ) {
      const [close] = within(dialog).getAllByRole("button", { name: "Close" });
      if (!close) {
        throw new Error("the dialog has no Close button");
      }
      await user1.click(close);
    }

    /** Reads the access list again with the toolbar refresh action. */
    async function refreshAccess(user1: ReturnType<typeof userEvent.setup>) {
      const button = screen.getByRole<HTMLButtonElement>("button", {
        name: "Refresh access list",
      });
      await waitFor(() => {
        expect(button.disabled).toBe(false);
      });
      const calls = mocks.list.mock.calls.length;
      await user1.click(button);
      await waitFor(() => {
        expect(mocks.list.mock.calls.length).toBeGreaterThan(calls);
        expect(button.disabled).toBe(false);
      });
    }

    /** Serves the access list from a page that the test changes. */
    function serveAccess(initial: readonly GatewayAccessGrantRecord[]) {
      let items = initial;
      mocks.list.mockImplementation(() =>
        Promise.resolve(accessPage(items, ownerCapabilities)),
      );
      return (next: readonly GatewayAccessGrantRecord[]) => {
        items = next;
      };
    }

    const oidcFailure: GatewayAccessGrantRecord["defaultWorkspace"] = {
      message: "gateway OIDC client is not ready",
      reason: "gateway_oidc_not_ready",
      status: "failed",
    };

    // Verifies: WEB-ACC-05.08
    it("lists default with an inline spinner for a pending row only", async () => {
      mocks.list.mockResolvedValue(
        accessPage(
          [
            creator,
            admin,
            { ...dana, defaultWorkspace: { status: "pending" } },
            {
              ...user,
              defaultWorkspace: { status: "ready" },
              name: "Ella Ready",
              roleBindingId: "rb-ella",
              userId: "u-ella",
              username: "ella",
              workspaces: ["default", "billing"],
            },
            {
              ...user,
              defaultWorkspace: oidcFailure,
              name: "Finn Failed",
              roleBindingId: "rb-finn",
              userId: "u-finn",
              username: "finn",
              workspaces: ["billing"],
            },
          ],
          ownerCapabilities,
        ),
      );
      renderPage();

      await screen.findByText("Dana Scully");
      expect(listedWorkspaces("Dana Scully")).toEqual(["default"]);
      expect(spinnerOf("Dana Scully", "Dana Scully")).not.toBeNull();
      expect(listedWorkspaces("Ella Ready")).toEqual(["billing", "default"]);
      expect(spinnerOf("Ella Ready", "Ella Ready")).toBeNull();
      // A failed row lists only what the server reports; no `default` is added.
      expect(listedWorkspaces("Finn Failed")).toEqual(["billing"]);
      expect(spinnerOf("Finn Failed", "Finn Failed")).toBeNull();
      expect(
        within(rowOf("Amy Admin")).getByText("All workspaces"),
      ).toBeTruthy();
      expect(screen.queryAllByRole("progressbar")).toHaveLength(1);
      // No status sentence and no toast for a first observation.
      expect(screen.queryByText(/to the default workspace/u)).toBeNull();
      expect(screen.queryByText(/HyperShell retries/u)).toBeNull();
      const toasts = screen.getByRole("list", { name: "Notifications" });
      expect(toasts.className).toContain("pf-m-toast");
      expect(toasts.getAttribute("aria-live")).toBe("polite");
      expect(within(toasts).queryAllByRole("listitem")).toHaveLength(0);
    });

    // Verifies: WEB-ACC-05.08
    it("lists default once, before the other names, while pending", async () => {
      mocks.list.mockResolvedValue(
        accessPage(
          [
            {
              ...dana,
              defaultWorkspace: { status: "pending" },
              workspaces: ["research", "default"],
            },
          ],
          ownerCapabilities,
        ),
      );
      renderPage();

      await screen.findByText("Dana Scully");
      expect(listedWorkspaces("Dana Scully")).toEqual(["default", "research"]);
    });

    // Verifies: WEB-ACC-05.09
    it("shows one success toast for an observed ready membership and stops refreshing", async () => {
      const user1 = userEvent.setup();
      const serve = serveAccess([
        creator,
        { ...dana, defaultWorkspace: { status: "pending" } },
      ]);
      renderPage();
      await screen.findByText("Dana Scully");
      expect(spinnerOf("Dana Scully", "Dana Scully")).not.toBeNull();

      serve([
        creator,
        {
          ...dana,
          defaultWorkspace: { status: "ready" },
          workspaces: ["default"],
        },
      ]);
      // The 3-second refresh follows the pending row.
      await waitFor(
        () => {
          expect(readyToast("Dana Scully")).not.toBeNull();
        },
        { timeout: 8_000 },
      );
      const alert = readyToast("Dana Scully");
      expect(alert?.className).toContain("pf-m-success");
      expect(alert?.textContent).not.toContain("successfully");
      expect(spinnerOf("Dana Scully", "Dana Scully")).toBeNull();
      expect(listedWorkspaces("Dana Scully")).toEqual(["default"]);

      // Later reads of the same state show no further toast.
      await refreshAccess(user1);
      expect(
        screen.getAllByText("Dana Scully added to the default workspace"),
      ).toHaveLength(1);

      // The toast times out after 3 seconds.
      await waitFor(
        () => {
          expect(readyToast("Dana Scully")).toBeNull();
        },
        { timeout: 5_000 },
      );
      const calls = mocks.list.mock.calls.length;
      await new Promise((resolve) => setTimeout(resolve, 3_500));
      expect(mocks.list.mock.calls.length).toBe(calls);
      expect(screen.queryByText(/added to the default workspace/u)).toBeNull();
    }, 25_000);

    // Verifies: WEB-ACC-05.09
    it("closes a toast with its close button", async () => {
      const user1 = userEvent.setup();
      const serve = serveAccess([
        { ...dana, defaultWorkspace: { status: "pending" } },
      ]);
      renderPage();
      await screen.findByText("Dana Scully");

      serve([{ ...dana, defaultWorkspace: { status: "ready" } }]);
      await refreshAccess(user1);
      const alert = await findToast(
        "Dana Scully added to the default workspace",
      );
      const close = within(alert).getByRole("button", { name: "Close" });
      await user1.click(close);
      await waitFor(() => {
        expect(readyToast("Dana Scully")).toBeNull();
      });
    });

    // Verifies: WEB-ACC-05.13
    it("shows one danger toast for an observed failed membership", async () => {
      const user1 = userEvent.setup();
      const serve = serveAccess([
        { ...dana, defaultWorkspace: { status: "pending" } },
        {
          ...user,
          defaultWorkspace: { status: "pending" },
          name: "Fay Fallback",
          roleBindingId: "rb-fay",
          userId: "u-fay",
          username: "fay",
          workspaces: [],
        },
      ]);
      renderPage();
      await screen.findByText("Dana Scully");

      serve([
        { ...dana, defaultWorkspace: oidcFailure },
        {
          ...user,
          defaultWorkspace: { status: "failed" },
          name: "Fay Fallback",
          roleBindingId: "rb-fay",
          userId: "u-fay",
          username: "fay",
          workspaces: [],
        },
      ]);
      await refreshAccess(user1);

      // Outcomes observed at the same time stack as one toast each.
      const alert = await findToast(
        "HyperShell couldn't add Dana Scully to the default workspace",
      );
      expect(alert.className).toContain("pf-m-danger");
      expect(alert.textContent).toContain(
        "gateway OIDC client is not ready. HyperShell retries automatically.",
      );
      expect(
        within(alert).queryByRole("button", { name: /Retry/u }),
      ).toBeNull();
      expect(failedToast("Fay Fallback")?.textContent).toContain(
        "The gateway did not accept the request. HyperShell retries automatically.",
      );
      const toasts = screen.getByRole("list", { name: "Notifications" });
      expect(within(toasts).getAllByRole("listitem")).toHaveLength(2);
      expect(listedWorkspaces("Dana Scully")).toEqual([]);
      expect(within(rowOf("Dana Scully")).getByText("None")).toBeTruthy();
      // Focus stays where it was.
      expect(alert.contains(document.activeElement)).toBe(false);

      await refreshAccess(user1);
      expect(
        screen.getAllByText(
          "HyperShell couldn't add Dana Scully to the default workspace",
        ),
      ).toHaveLength(1);
      // The danger toast stays longer than the success timeout, then times out
      // after 5 seconds.
      await new Promise((resolve) => setTimeout(resolve, 3_500));
      expect(failedToast("Dana Scully")).not.toBeNull();
      await waitFor(
        () => {
          expect(failedToast("Dana Scully")).toBeNull();
        },
        { timeout: 4_000 },
      );
    }, 25_000);

    // Verifies: WEB-ACC-05.09
    it("shows no toast when a pending row leaves the user tier or the page", async () => {
      const user1 = userEvent.setup();
      const serve = serveAccess([
        creator,
        { ...dana, defaultWorkspace: { status: "pending" } },
        {
          ...user,
          defaultWorkspace: { status: "pending" },
          name: "Ella Gone",
          roleBindingId: "rb-ella",
          userId: "u-ella",
          username: "ella",
        },
      ]);
      renderPage();
      await screen.findByText("Dana Scully");

      serve([creator, { ...dana, role: "admin" }]);
      await refreshAccess(user1);
      await waitFor(() => {
        expect(screen.queryByText("Ella Gone")).toBeNull();
      });
      expect(
        within(rowOf("Dana Scully")).getByText("All workspaces"),
      ).toBeTruthy();
      expect(screen.queryByText(/to the default workspace/u)).toBeNull();
    });

    // Verifies: WEB-ACC-05.14
    it("does not replay an outcome after a remount or a return to the tab", async () => {
      const user1 = userEvent.setup();
      const serve = serveAccess([
        { ...dana, defaultWorkspace: { status: "pending" } },
      ]);
      const view = renderPage();
      await screen.findByText("Dana Scully");
      serve([{ ...dana, defaultWorkspace: { status: "ready" } }]);
      await refreshAccess(user1);
      await waitFor(() => {
        expect(readyToast("Dana Scully")).not.toBeNull();
      });

      // Another tab of the gateway removes the toast; the return shows none.
      view.rerenderPage({ isActive: false });
      expect(readyToast("Dana Scully")).toBeNull();
      view.rerenderPage({ isActive: true });
      await refreshAccess(user1);
      expect(readyToast("Dana Scully")).toBeNull();

      // A remount with the cached ready row (a browser refresh reads it
      // first) shows no toast either.
      view.unmount();
      renderPage();
      await screen.findByText("Dana Scully");
      await refreshAccess(user1);
      expect(screen.queryByText(/to the default workspace/u)).toBeNull();
      expect(listedWorkspaces("Dana Scully")).toEqual([]);
    });

    // Verifies: WEB-ACC-05.15
    it("follows a pending row after a return, but not a change made while away", async () => {
      const user1 = userEvent.setup();
      const serve = serveAccess([
        { ...dana, defaultWorkspace: { status: "pending" } },
      ]);
      const view = renderPage();
      await screen.findByText("Dana Scully");

      view.rerenderPage({ isActive: false });
      view.rerenderPage({ isActive: true });
      await refreshAccess(user1);
      serve([{ ...dana, defaultWorkspace: { status: "ready" } }]);
      await refreshAccess(user1);
      await waitFor(() => {
        expect(readyToast("Dana Scully")).not.toBeNull();
      });

      // The membership becomes ready while the user is on another tab.
      serve([
        {
          ...dana,
          defaultWorkspace: { status: "pending" },
          name: "Dan Away",
          userId: "u-dan",
          username: "dan",
        },
      ]);
      await refreshAccess(user1);
      await screen.findByText("Dan Away");
      view.rerenderPage({ isActive: false });
      serve([
        {
          ...dana,
          defaultWorkspace: { status: "ready" },
          name: "Dan Away",
          userId: "u-dan",
          username: "dan",
        },
      ]);
      view.rerenderPage({ isActive: true });
      await refreshAccess(user1);
      await waitFor(() => {
        expect(spinnerOf("Dan Away", "Dan Away")).toBeNull();
      });
      expect(readyToast("Dan Away")).toBeNull();
    }, 20_000);

    // Verifies: WEB-ACC-05.16
    it("shows no toast for an outcome that the Grant access dialog showed", async () => {
      const user1 = userEvent.setup();
      let state: GatewayAccessGrantRecord["defaultWorkspace"] = {
        status: "pending",
      };
      let granted = false;
      mocks.grant.mockImplementation(() => {
        granted = true;
        return Promise.resolve({ ...dana, defaultWorkspace: state });
      });
      mocks.list.mockImplementation(() =>
        Promise.resolve(
          accessPage(
            granted
              ? [creator, { ...dana, defaultWorkspace: state }]
              : [creator],
            ownerCapabilities,
          ),
        ),
      );

      const result = await grantDana();
      state = { status: "ready" };
      expect(
        await within(result).findByText(
          "Access granted. This person can now use the default workspace. The default workspace is shared with other gateway users.",
          undefined,
          { timeout: 8_000 },
        ),
      ).toBeTruthy();
      expect(readyToast("Dana Scully")).toBeNull();

      await closeDialog(user1, result);
      await waitFor(() => {
        expect(screen.queryByRole("dialog")).toBeNull();
      });
      await refreshAccess(user1);
      expect(readyToast("Dana Scully")).toBeNull();
    }, 20_000);

    // Verifies: WEB-ACC-05.16
    it("shows the toast for an outcome observed after the dialog closed while pending", async () => {
      const user1 = userEvent.setup();
      let state: GatewayAccessGrantRecord["defaultWorkspace"] = {
        status: "pending",
      };
      let granted = false;
      mocks.grant.mockImplementation(() => {
        granted = true;
        return Promise.resolve({ ...dana, defaultWorkspace: state });
      });
      mocks.list.mockImplementation(() =>
        Promise.resolve(
          accessPage(
            granted
              ? [creator, { ...dana, defaultWorkspace: state }]
              : [creator],
            ownerCapabilities,
          ),
        ),
      );

      const result = await grantDana();
      expect(
        within(result).getByText(
          "Access granted. Adding this person to the default workspace. The default workspace is shared with other gateway users.",
        ),
      ).toBeTruthy();
      await closeDialog(user1, result);
      await waitFor(() => {
        expect(screen.queryByRole("dialog")).toBeNull();
      });
      await screen.findByText("Dana Scully");
      expect(readyToast("Dana Scully")).toBeNull();

      state = { status: "ready" };
      await refreshAccess(user1);
      await waitFor(() => {
        expect(readyToast("Dana Scully")).not.toBeNull();
      });
    }, 20_000);

    // Verifies: WEB-ACC-05.17
    it("follows a role change to User and re-arms the toast", async () => {
      const user1 = userEvent.setup();
      const erin: GatewayAccessGrantRecord = {
        ...admin,
        name: "Erin Admin",
        roleBindingId: "rb-erin",
        userId: "u-erin",
        username: "erin",
      };
      const serve = serveAccess([creator, erin]);
      renderPage();
      await screen.findByText("Erin Admin");
      expect(
        within(rowOf("Erin Admin")).getByText("All workspaces"),
      ).toBeTruthy();

      serve([
        creator,
        { ...erin, defaultWorkspace: { status: "pending" }, role: "user" },
      ]);
      await refreshAccess(user1);
      await waitFor(() => {
        expect(spinnerOf("Erin Admin", "Erin Admin")).not.toBeNull();
      });
      serve([
        creator,
        {
          ...erin,
          defaultWorkspace: { status: "ready" },
          role: "user",
          workspaces: ["default"],
        },
      ]);
      await refreshAccess(user1);
      await waitFor(() => {
        expect(readyToast("Erin Admin")).not.toBeNull();
      });

      serve([creator, erin]);
      await refreshAccess(user1);
      serve([
        creator,
        { ...erin, defaultWorkspace: { status: "pending" }, role: "user" },
      ]);
      await refreshAccess(user1);
      serve([
        creator,
        { ...erin, defaultWorkspace: oidcFailure, role: "user" },
      ]);
      await refreshAccess(user1);
      await waitFor(() => {
        expect(failedToast("Erin Admin")).not.toBeNull();
      });
    }, 20_000);

    // Verifies: WEB-ACC-05.18
    it("shows default with the spinner when workspace memberships are unavailable", async () => {
      mocks.list.mockResolvedValue({
        ...accessPage(
          [
            { ...dana, defaultWorkspace: { status: "pending" } },
            {
              ...user,
              defaultWorkspace: { status: "ready" },
              name: "Ella Ready",
              roleBindingId: "rb-ella",
              userId: "u-ella",
              username: "ella",
              workspaces: [],
            },
          ],
          ownerCapabilities,
          [],
        ),
        workspaceVisibility: { status: "unavailable" },
      });
      renderPage();

      await screen.findByText("Dana Scully");
      expect(listedWorkspaces("Dana Scully")).toEqual(["default"]);
      expect(spinnerOf("Dana Scully", "Dana Scully")).not.toBeNull();
      expect(within(rowOf("Ella Ready")).getByText("Unavailable")).toBeTruthy();
    });

    // Verifies: WEB-ACC-05.19
    it("shows no spinner or toast for rows without a tracked membership", async () => {
      const user1 = userEvent.setup();
      mocks.list.mockResolvedValue(
        accessPage(
          [
            creator,
            admin,
            { ...dana, workspaces: [] },
            {
              ...user,
              // An unknown status maps to no tracked membership in the adapter.
              defaultWorkspace: undefined,
              name: "Uri Unknown",
              roleBindingId: "rb-uri",
              userId: "u-uri",
              username: "uri",
            },
          ],
          ownerCapabilities,
        ),
      );
      renderPage();
      await screen.findByText("Dana Scully");
      await refreshAccess(user1);
      await refreshAccess(user1);

      expect(screen.queryAllByRole("progressbar")).toHaveLength(0);
      expect(screen.queryByText(/to the default workspace/u)).toBeNull();
      for (const name of ["Olivia Owner", "Amy Admin"]) {
        expect(within(rowOf(name)).getByText("All workspaces")).toBeTruthy();
      }
      expect(within(rowOf("Dana Scully")).getByText("None")).toBeTruthy();
      const calls = mocks.list.mock.calls.length;
      await new Promise((resolve) => setTimeout(resolve, 3_500));
      expect(mocks.list.mock.calls.length).toBe(calls);
    }, 20_000);

    // Verifies: WEB-ACC-05.10
    it("says the user is being added while the membership is pending, then ready", async () => {
      let resolveFollow: (page: GatewayAccessPage) => void = () => undefined;
      mocks.grant.mockResolvedValue({
        ...dana,
        defaultWorkspace: { status: "pending" },
      });
      mocks.list.mockImplementation(
        (_gatewayId: string, request: { search: string }) =>
          request.search === "dana"
            ? new Promise<GatewayAccessPage>((resolve) => {
                resolveFollow = resolve;
              })
            : Promise.resolve(accessPage([creator], ownerCapabilities)),
      );

      const result = await grantDana();
      expect(
        within(result).getByText(
          "Access granted. Adding this person to the default workspace. The default workspace is shared with other gateway users.",
        ),
      ).toBeTruthy();
      expect(result.textContent).not.toContain("can now use");
      await waitFor(() => {
        expect(mocks.list).toHaveBeenCalledWith(
          "gateway-1",
          expect.objectContaining({ search: "dana", size: 10 }),
          expect.any(AbortSignal),
        );
      });

      resolveFollow(
        accessPage(
          [{ ...dana, defaultWorkspace: { status: "ready" } }],
          ownerCapabilities,
        ),
      );
      expect(
        await within(result).findByText(
          "Access granted. This person can now use the default workspace. The default workspace is shared with other gateway users.",
        ),
      ).toBeTruthy();
    });

    // Verifies: WEB-ACC-05.11
    it("explains a failed membership and says HyperShell retries", async () => {
      mocks.grant.mockResolvedValue({
        ...dana,
        defaultWorkspace: { status: "pending" },
      });
      mocks.list.mockImplementation(
        (_gatewayId: string, request: { search: string }) =>
          Promise.resolve(
            request.search === "dana"
              ? accessPage(
                  [
                    {
                      ...dana,
                      defaultWorkspace: {
                        message: "The gateway refused the member.",
                        reason: "default_workspace_bootstrap_failed",
                        status: "failed",
                      },
                    },
                  ],
                  ownerCapabilities,
                )
              : accessPage([creator], ownerCapabilities),
          ),
      );

      const result = await grantDana();
      expect(
        await within(result).findByText(
          "Access granted. HyperShell couldn't add this person to the default workspace yet. Reason: The gateway refused the member. HyperShell retries automatically.",
        ),
      ).toBeTruthy();
      expect(
        within(result).queryByRole("button", { name: /Retry/u }),
      ).toBeNull();
    });

    // Verifies: WEB-ACC-05.10
    it.each(["the row is not in the result", "the read fails"])(
      "stops reading the access list when %s",
      async (when) => {
        mocks.grant.mockResolvedValue({
          ...dana,
          defaultWorkspace: { status: "pending" },
        });
        mocks.list.mockImplementation(
          (_gatewayId: string, request: { search: string }) => {
            if (request.search !== "dana") {
              return Promise.resolve(accessPage([creator], ownerCapabilities));
            }
            return when === "the read fails"
              ? Promise.reject(new GatewayOperationError("unavailable"))
              : Promise.resolve(accessPage([], ownerCapabilities));
          },
        );
        const isFollow = (call: unknown[]) =>
          (call[1] as { search: string }).search === "dana";
        const followCalls = () => mocks.list.mock.calls.filter(isFollow).length;

        const result = await grantDana();
        await waitFor(() => {
          expect(followCalls()).toBe(1);
        });
        await new Promise((resolve) => setTimeout(resolve, 3_500));
        expect(followCalls()).toBe(1);
        // The result keeps the state that the grant answered.
        expect(
          within(result).getByText(
            "Access granted. Adding this person to the default workspace. The default workspace is shared with other gateway users.",
          ),
        ).toBeTruthy();
      },
      20_000,
    );

    // Verifies: WEB-ACC-05.10
    it("shows a ready grant response without reading the list again", async () => {
      mocks.grant.mockResolvedValue({
        ...dana,
        defaultWorkspace: { status: "ready" },
      });

      const result = await grantDana();
      expect(
        within(result).getByText(
          "Access granted. This person can now use the default workspace. The default workspace is shared with other gateway users.",
        ),
      ).toBeTruthy();
      expect(mocks.list).not.toHaveBeenCalledWith(
        "gateway-1",
        expect.objectContaining({ search: "dana" }),
        expect.any(AbortSignal),
      );
    });
  });

  // Verifies: WEB-GLIS-29.05
  it("reports a refused clipboard write for the workspace-access command", async () => {
    const user1 = userEvent.setup();
    const clipboardWrite = vi
      .spyOn(navigator.clipboard, "writeText")
      .mockRejectedValue(new Error("denied"));
    mocks.list.mockResolvedValue(
      accessPage([creator, admin, user], ownerCapabilities, ["default"]),
    );
    mocks.search.mockResolvedValue([
      { name: "Uma User", subject: "sub-uma", username: "user1" },
    ]);
    renderPage();
    await user1.click(
      await screen.findByRole("button", {
        name: "Copy workspace access command",
      }),
    );
    const commandDialog = screen.getByRole("dialog", {
      name: "Add workspace access",
    });
    await user1.click(
      await within(commandDialog).findByRole("button", {
        name: "Copy workspace access command",
      }),
    );

    // The shared command block shows the inline failure alert and announces
    // the same text, and never claims success.
    expect(
      await within(commandDialog).findAllByText(
        "Couldn't copy to the clipboard. Select the command and copy it manually, or try again.",
      ),
    ).toHaveLength(2);
    expect(within(commandDialog).queryByText("Copied")).toBeNull();
    expect(clipboardWrite).toHaveBeenCalledWith(
      expect.stringContaining("--subject sub-uma"),
    );
    clipboardWrite.mockRestore();
  });

  it("re-opens the workspace-access command from a row icon", async () => {
    const user1 = userEvent.setup();
    mocks.list.mockResolvedValue(
      accessPage([creator, admin, user], ownerCapabilities, [
        "research",
        "default",
      ]),
    );
    mocks.search.mockResolvedValue([
      { name: "Uma User", subject: "sub-uma", username: "user1" },
    ]);
    renderPage();
    await screen.findByText("Uma User");

    // The copy icon only appears on rows with the user role (owner/admin rows
    // are management-plane and do not need workspace membership).
    expect(
      screen.getAllByRole("button", {
        name: "Copy workspace access command",
      }),
    ).toHaveLength(1);

    await user1.click(
      screen.getByRole("button", { name: "Copy workspace access command" }),
    );
    const commandDialog = screen.getByRole("dialog", {
      name: "Add workspace access",
    });
    expect(commandDialog.textContent).toContain(
      "Run this command to add this person to a workspace:",
    );
    expect(commandDialog.textContent).toContain(
      "Available workspaces: default, research",
    );
    expect(commandDialog.textContent).toContain(
      "openshell workspace member add",
    );
    expect(commandDialog.textContent).toContain("--subject sub-uma");
    expect(mocks.search).toHaveBeenCalledWith(
      "gateway-1",
      "user1",
      expect.any(AbortSignal),
    );
  });

  // Verifies: WEB-ACC-05.02
  it("hides the Owner option from a non-owner admin", async () => {
    const user1 = userEvent.setup();
    mocks.list.mockResolvedValue(accessPage([admin], adminCapabilities));
    mocks.search.mockResolvedValue([{ name: "Dee", username: "dee" }]);
    renderPage();
    await screen.findByText("Amy Admin");

    await user1.click(screen.getByRole("button", { name: "Grant access" }));
    const dialog = screen.getByRole("dialog", { name: "Grant access" });
    await user1.click(
      within(dialog).getByRole("combobox", {
        name: "Search the identity directory",
      }),
    );
    await user1.click(await screen.findByText(/Dee/u));
    expect(within(dialog).queryByRole("radio", { name: /Owner/u })).toBeNull();
    expect(within(dialog).getByRole("radio", { name: /Admin/u })).toBeTruthy();
    expect(within(dialog).getByRole("radio", { name: /User/u })).toBeTruthy();
  });

  // Verifies: WEB-GLIS-31.03
  it("offers Grant access in the empty state only to a manager", async () => {
    const user1 = userEvent.setup();
    mocks.list.mockResolvedValue(accessPage([], ownerCapabilities));
    const { unmount } = renderPage();

    expect(await screen.findByText("No access grants")).toBeTruthy();
    const grantButtons = screen.getAllByRole("button", {
      name: "Grant access",
    });
    expect(grantButtons).toHaveLength(2);
    const emptyStateGrant = grantButtons[1];
    if (!emptyStateGrant) {
      throw new Error("The empty state has no Grant access action.");
    }
    await user1.click(emptyStateGrant);
    expect(screen.getByRole("dialog", { name: "Grant access" })).toBeTruthy();
    unmount();

    mocks.list.mockResolvedValue(accessPage([], viewerCapabilities));
    renderPage();

    expect(await screen.findByText("No access grants")).toBeTruthy();
    expect(
      screen.getByText("No one has access to this gateway yet."),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Grant access" })).toBeNull();
  });

  // Verifies: WEB-ACC-07.01
  it("shows viewers a read-only list", async () => {
    mocks.list.mockResolvedValue(
      accessPage([creator, user], viewerCapabilities),
    );
    renderPage();
    await screen.findByText("Olivia Owner");

    expect(
      screen.getByText("You have read-only access to this list."),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Grant access" })).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Remove access: Uma User" }),
    ).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Change gateway role: Uma User" }),
    ).toBeNull();
    // Role shows as plain text for viewers.
    expect(screen.getByText("User")).toBeTruthy();
  });

  describe("platform service accounts", () => {
    const ownedAccounts = {
      items: [
        {
          clientId: "hs-psa-Rp1",
          id: "Rp1",
          name: "release-pipeline",
          status: "ready",
          subject: "sub-release-pipeline",
        },
        {
          clientId: "hs-psa-Pc2",
          id: "Pc2",
          name: "payments-ci",
          status: "disabled",
        },
        {
          clientId: "hs-psa-Dp3",
          id: "Dp3",
          name: "docs-preview-bot",
          status: "provisioning",
        },
      ],
      total: 3,
    } as const;

    beforeEach(() => {
      mocks.list.mockResolvedValue(
        accessPage(
          [creator, secondOwner, user, fleetBot, securityScanner],
          ownerCapabilities,
        ),
      );
      mocks.findAccounts.mockResolvedValue(ownedAccounts);
      mocks.lookup.mockResolvedValue({
        hasAccess: false,
        id: "Rp1",
        name: "release-pipeline",
        status: "ready",
      });
    });

    async function openAccountChoice() {
      const user1 = userEvent.setup();
      const { queryClient } = renderPage();
      await screen.findByText("Olivia Owner");
      await user1.click(screen.getByRole("button", { name: "Grant access" }));
      const dialog = screen.getByRole("dialog", { name: "Grant access" });
      await user1.click(
        within(dialog).getByRole("button", {
          name: "Platform service account",
        }),
      );
      const finder = within(dialog).getByRole("combobox", {
        name: "Find a platform service account",
      });
      return { dialog, finder, queryClient, user1 };
    }

    // Verifies: WEB-ACC-02.02, WEB-ACC-02.03
    it("marks account rows, shows client IDs, and links only viewable accounts", async () => {
      renderPage();
      const fleetLink = await screen.findByRole("link", { name: "fleet-bot" });
      expect(fleetLink.getAttribute("href")).toBe(
        "/platform-service-accounts/35GtY7",
      );
      expect(screen.queryByRole("link", { name: "security-scanner" })).toBe(
        null,
      );
      expect(screen.getByText("security-scanner")).toBeTruthy();
      expect(screen.getAllByText("Service account")).toHaveLength(2);
      expect(screen.getByText("hs-psa-35GtY7")).toBeTruthy();
      expect(screen.getByText("hs-psa-9Wq4Lm")).toBeTruthy();
      expect(screen.queryByText("service-account-hs-psa-35GtY7")).toBeNull();
      // Same row controls as a person with the same role.
      expect(
        screen.getByRole("button", { name: "Change gateway role: fleet-bot" }),
      ).toBeTruthy();
      expect(
        screen.getByRole("button", { name: "Remove access: fleet-bot" }),
      ).toBeTruthy();
    });

    it("shows Unknown when an account row has no client ID", async () => {
      mocks.list.mockResolvedValue(
        accessPage(
          [creator, { ...fleetBot, clientId: undefined }],
          ownerCapabilities,
        ),
      );
      renderPage();
      await screen.findByText("fleet-bot");
      const row = screen.getByRole("row", { name: /fleet-bot/u });
      expect(row.querySelector("[data-label='User ID']")?.textContent).toBe(
        "Unknown",
      );
      expect(screen.queryByText("hs-psa-35GtY7")).toBeNull();
    });

    // Verifies: WEB-ACC-03.03
    it("searches by client ID on the server", async () => {
      const user1 = userEvent.setup();
      renderPage();
      await screen.findByText("Olivia Owner");
      mocks.list.mockImplementation(
        (_gatewayId: string, request: { search?: string }) =>
          Promise.resolve(
            accessPage(
              request.search === "hs-psa-35GtY7" ? [fleetBot] : [creator],
              ownerCapabilities,
            ),
          ),
      );

      await user1.type(
        screen.getByRole("textbox", {
          name: "Find people or service accounts",
        }),
        "hs-psa-35GtY7",
      );
      await waitFor(
        () => {
          expect(mocks.list).toHaveBeenLastCalledWith(
            "gateway-1",
            expect.objectContaining({ search: "hs-psa-35GtY7" }),
            expect.any(AbortSignal),
          );
        },
        { timeout: 2_000 },
      );
      expect(await screen.findByText("fleet-bot")).toBeTruthy();
    });

    // Verifies: WEB-ACC-03.02
    it("filters platform service accounts on the server", async () => {
      const user1 = userEvent.setup();
      renderPage();
      await screen.findByText("Olivia Owner");

      await user1.click(screen.getByRole("button", { name: "Filter by type" }));
      await user1.click(
        screen.getByRole("option", { name: "Platform service accounts" }),
      );
      await waitFor(() => {
        expect(mocks.list).toHaveBeenLastCalledWith(
          "gateway-1",
          expect.objectContaining({ page: 1, type: "service_account" }),
          expect.any(AbortSignal),
        );
      });
    });

    // Verifies: WEB-ACC-03.02
    it("filters people on the server and returns to all types", async () => {
      const user1 = userEvent.setup();
      renderPage();
      await screen.findByText("Olivia Owner");

      await user1.click(screen.getByRole("button", { name: "Filter by type" }));
      await user1.click(screen.getByRole("option", { name: "People" }));
      await waitFor(() => {
        expect(mocks.list).toHaveBeenLastCalledWith(
          "gateway-1",
          expect.objectContaining({ type: "user" }),
          expect.any(AbortSignal),
        );
      });

      await user1.click(screen.getByRole("button", { name: "Filter by type" }));
      await user1.click(screen.getByRole("option", { name: "All types" }));
      // All types omits `type`; the first page for it is already cached.
      expect(
        screen.getByRole("button", { name: "Filter by type" }).textContent,
      ).toBe("All types");
      const firstRequest: unknown = mocks.list.mock.calls[0]?.[1];
      expect(firstRequest).not.toHaveProperty("type");
    });

    // Verifies: WEB-ACC-04.02
    it("clears the person selection when the subject choice changes", async () => {
      const user1 = userEvent.setup();
      mocks.search.mockResolvedValue([
        { name: "Dana Scully", username: "dana" },
      ]);
      renderPage();
      await screen.findByText("Olivia Owner");
      await user1.click(screen.getByRole("button", { name: "Grant access" }));
      const dialog = screen.getByRole("dialog", { name: "Grant access" });
      await user1.click(
        within(dialog).getByRole("combobox", {
          name: "Search the identity directory",
        }),
      );
      await user1.click(await screen.findByText(/Dana Scully/u));
      expect(
        within(dialog).getByRole("radio", { name: /Owner/u }),
      ).toBeTruthy();

      await user1.click(
        within(dialog).getByRole("button", {
          name: "Platform service account",
        }),
      );
      await user1.click(within(dialog).getByRole("button", { name: "Person" }));

      expect(
        within(dialog).queryByRole("radio", { name: /Owner/u }),
      ).toBeNull();
      const confirm = within(dialog).getByRole("button", {
        name: "Grant access",
      });
      expect(confirm.hasAttribute("disabled")).toBe(true);
    });

    // Verifies: WEB-ACC-12.01
    it("lists owned accounts with client IDs and unavailable reasons", async () => {
      const { dialog, finder, user1 } = await openAccountChoice();
      expect(
        within(dialog).getByText(
          /The list shows the platform service accounts you own/u,
        ),
      ).toBeTruthy();
      await user1.click(finder);

      const ready = await screen.findByRole("option", {
        name: /release-pipeline/u,
      });
      expect(ready.textContent).toContain("hs-psa-Rp1");
      expect(ready.getAttribute("aria-disabled")).not.toBe("true");
      const disabled = screen.getByRole("option", { name: /payments-ci/u });
      expect(disabled.textContent).toContain(
        "Disabled - enable it before granting access",
      );
      expect(disabled.getAttribute("aria-disabled")).toBe("true");
      const provisioning = screen.getByRole("option", {
        name: /docs-preview-bot/u,
      });
      expect(provisioning.textContent).toContain(
        "Provisioning - grant access when it is ready",
      );
      expect(provisioning.getAttribute("aria-disabled")).toBe("true");
      expect(mocks.findAccounts).toHaveBeenCalledWith(
        "",
        expect.any(AbortSignal),
      );
    });

    it("asks to refine the search when more accounts match", async () => {
      mocks.findAccounts.mockResolvedValue({ ...ownedAccounts, total: 42 });
      const { finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      expect(
        await screen.findByText(
          "More accounts match. Refine your search to see them.",
        ),
      ).toBeTruthy();
    });

    // Verifies: WEB-ACC-12.07, WEB-UIEX-09.01, WEB-UIEX-09.04
    it("finds and selects an account with the keyboard", async () => {
      mocks.findAccounts.mockResolvedValue({ ...ownedAccounts, total: 42 });
      const { dialog, finder, user1 } = await openAccountChoice();

      // Each typed character renders the dialog again while the menu is open.
      await user1.type(finder, "rel");
      await waitFor(
        () => {
          expect(mocks.findAccounts).toHaveBeenCalledWith(
            "rel",
            expect.any(AbortSignal),
          );
        },
        { timeout: 2_000 },
      );
      const ready = await screen.findByRole("option", {
        name: /release-pipeline/u,
      });
      const disabled = screen.getByRole("option", { name: /payments-ci/u });
      const provisioning = screen.getByRole("option", {
        name: /docs-preview-bot/u,
      });
      for (const option of [ready, disabled, provisioning]) {
        expect(option.closest('[aria-hidden="true"]')).toBeNull();
      }
      expect(
        screen.getByText(
          "More accounts match. Refine your search to see them.",
        ),
      ).toBeTruthy();

      // Enter with no focused option selects nothing.
      await user1.keyboard("{Enter}");
      expect(mocks.lookup).not.toHaveBeenCalled();

      await user1.keyboard("{ArrowDown}");
      expect(finder.getAttribute("aria-activedescendant")).toBe(ready.id);
      await user1.keyboard("{ArrowDown}");
      expect(finder.getAttribute("aria-activedescendant")).toBe(disabled.id);
      expect(disabled.getAttribute("aria-disabled")).toBe("true");
      expect(disabled.textContent).toContain(
        "Disabled - enable it before granting access",
      );
      // An unavailable account is reached but Enter does not select it.
      await user1.keyboard("{Enter}");
      expect(screen.getByRole("option", { name: /payments-ci/u })).toBe(
        disabled,
      );
      expect(mocks.lookup).not.toHaveBeenCalled();

      // The "more accounts match" status option is skipped in both directions.
      await user1.keyboard("{ArrowDown}");
      expect(finder.getAttribute("aria-activedescendant")).toBe(
        provisioning.id,
      );
      await user1.keyboard("{ArrowDown}");
      expect(finder.getAttribute("aria-activedescendant")).toBe(ready.id);
      await user1.keyboard("{ArrowUp}");
      expect(finder.getAttribute("aria-activedescendant")).toBe(
        provisioning.id,
      );

      // Enter selects as a pointer selection does: the client ID lookup runs.
      await user1.keyboard("{ArrowDown}{Enter}");
      await waitFor(() => {
        expect(mocks.lookup).toHaveBeenCalledWith(
          "gateway-1",
          "hs-psa-Rp1",
          expect.any(AbortSignal),
        );
      });
      expect((finder as HTMLInputElement).value).toBe("release-pipeline");
      expect(document.activeElement).toBe(finder);
      expect(mocks.grant).not.toHaveBeenCalled();

      // The first Escape closes the menu, the second closes the dialog.
      await user1.keyboard("{ArrowDown}");
      expect(finder.getAttribute("aria-expanded")).toBe("true");
      await user1.keyboard("{Escape}");
      expect(finder.getAttribute("aria-expanded")).toBe("false");
      expect(screen.getByRole("dialog", { name: "Grant access" })).toBe(dialog);
      await user1.keyboard("{Escape}");
      await waitFor(() => {
        expect(
          screen.queryByRole("dialog", { name: "Grant access" }),
        ).toBeNull();
      });
    });

    // Verifies: WEB-UIEX-09.06
    it("closes the account menu with Tab and moves to the next control", async () => {
      mocks.findAccounts.mockResolvedValue(ownedAccounts);
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.type(finder, "rel");
      await waitFor(
        () => {
          expect(mocks.findAccounts).toHaveBeenCalledWith(
            "rel",
            expect.any(AbortSignal),
          );
        },
        { timeout: 2_000 },
      );
      await screen.findByRole("option", { name: /release-pipeline/u });
      await user1.keyboard("{ArrowDown}");
      expect(finder.getAttribute("aria-activedescendant")).not.toBeNull();

      await user1.keyboard("{Tab}");
      expect(finder.getAttribute("aria-expanded")).toBe("false");
      expect(finder.getAttribute("aria-activedescendant")).toBeNull();
      expect((finder as HTMLInputElement).value).toBe("rel");
      expect(mocks.lookup).not.toHaveBeenCalled();
      // Focus moves on to a control in the dialog, not into the menu.
      expect(document.activeElement).not.toBe(finder);
      expect(dialog.contains(document.activeElement)).toBe(true);
      expect(screen.getByRole("dialog", { name: "Grant access" })).toBe(dialog);
    });

    // Verifies: WEB-ACC-12.02
    it("keeps the menu closed for a pasted client ID on ArrowDown", async () => {
      const { finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.paste("hs-psa-Ml9");
      await user1.keyboard("{ArrowDown}");
      await user1.keyboard("{ArrowUp}");
      expect(finder.getAttribute("aria-expanded")).toBe("false");
      await waitFor(() => {
        expect(
          screen.queryByRole("option", { name: /release-pipeline/u }),
        ).toBeNull();
      });
    });

    // Verifies: WEB-ACC-12.02
    it("looks up a pasted client ID instead of searching the list", async () => {
      mocks.lookup.mockResolvedValue({
        hasAccess: false,
        id: "Ml9",
        name: "ml-training-scheduler",
        status: "ready",
      });
      const { dialog, finder, user1 } = await openAccountChoice();
      mocks.findAccounts.mockClear();

      await user1.click(finder);
      await user1.paste("hs-psa-Ml9");

      expect(
        await within(dialog).findByText("Found ml-training-scheduler"),
      ).toBeTruthy();
      expect(mocks.lookup).toHaveBeenCalledWith(
        "gateway-1",
        "hs-psa-Ml9",
        expect.any(AbortSignal),
      );
      expect(mocks.findAccounts).not.toHaveBeenCalledWith(
        "hs-psa-Ml9",
        expect.anything(),
      );
      expect(within(dialog).getByRole("radio", { name: /User/u })).toBeTruthy();
      expect(
        within(dialog)
          .getByRole("button", { name: "Grant access" })
          .hasAttribute("disabled"),
      ).toBe(false);
    });

    // Verifies: WEB-ACC-12.03
    it("explains that a pasted account already has access", async () => {
      mocks.lookup.mockResolvedValue({
        hasAccess: true,
        id: "9Wq4Lm",
        name: "security-scanner",
        role: "user",
        status: "disabled",
      });
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.paste("hs-psa-9Wq4Lm");

      expect(
        await within(dialog).findByText(
          "Found security-scanner. It already has access to this gateway (User). To change its role, use the access list.",
        ),
      ).toBeTruthy();
      expect(within(dialog).queryByRole("radio", { name: /User/u })).toBeNull();
      expect(
        within(dialog)
          .getByRole("button", { name: "Grant access" })
          .hasAttribute("disabled"),
      ).toBe(true);
    });

    it("gives the status reason for a pasted account that cannot be granted", async () => {
      mocks.lookup.mockResolvedValue({
        hasAccess: false,
        id: "Pc2",
        name: "payments-ci",
        status: "disabled",
      });
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.paste("hs-psa-Pc2");

      expect(
        await within(dialog).findByText(
          "Found payments-ci. Disabled - enable it before granting access",
        ),
      ).toBeTruthy();
      expect(
        within(dialog)
          .getByRole("button", { name: "Grant access" })
          .hasAttribute("disabled"),
      ).toBe(true);
    });

    // Verifies: WEB-ACC-12.04
    it("explains when no account has the pasted client ID", async () => {
      mocks.lookup.mockRejectedValue(new GatewayOperationError("not-found"));
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.paste("hs-psa-8Kq2WzRt5YbN");

      expect(
        await within(dialog).findByText(
          "No platform service account has the client ID hs-psa-8Kq2WzRt5YbN. Check the ID with the account's owner.",
        ),
      ).toBeTruthy();
      expect(
        within(dialog)
          .getByRole("button", { name: "Grant access" })
          .hasAttribute("disabled"),
      ).toBe(true);
    });

    // Verifies: WEB-ACC-04.04
    it("says that an account is missing while Grant access is disabled", async () => {
      mocks.lookup.mockResolvedValue({
        hasAccess: false,
        id: "Pc2",
        name: "payments-ci",
        status: "disabled",
      });
      const { dialog, finder, user1 } = await openAccountChoice();
      const required = "Select or paste a platform service account.";
      const confirm = within(dialog).getByRole("button", {
        name: "Grant access",
      });
      const label = dialog.querySelector(
        'label[for="gateway-access-service-account"]',
      );
      // The required marker of the form group label.
      expect(label?.textContent).toContain("*");
      expect(finder.getAttribute("aria-required")).toBe("true");
      expect(confirm.hasAttribute("disabled")).toBe(true);
      expect(within(dialog).getByText(required)).toBeTruthy();
      const describedBy = finder.getAttribute("aria-describedby") ?? "";
      expect(document.getElementById(describedBy)?.textContent).toContain(
        required,
      );

      // The lookup result is the reason; the missing-account text goes away.
      await user1.click(finder);
      await user1.paste("hs-psa-Pc2");
      expect(
        await within(dialog).findByText(
          "Found payments-ci. Disabled - enable it before granting access",
        ),
      ).toBeTruthy();
      expect(within(dialog).queryByText(required)).toBeNull();
      expect(confirm.hasAttribute("disabled")).toBe(true);

      mocks.lookup.mockResolvedValue({
        hasAccess: false,
        id: "Rp1",
        name: "release-pipeline",
        status: "ready",
      });
      await user1.click(
        within(dialog).getByRole("button", {
          name: "Clear platform service account search",
        }),
      );
      expect(within(dialog).getByText(required)).toBeTruthy();
      await user1.click(finder);
      await user1.click(
        await screen.findByRole("option", { name: /release-pipeline/u }),
      );
      expect(
        await within(dialog).findByText("Client ID hs-psa-Rp1"),
      ).toBeTruthy();
      expect(within(dialog).queryByText(required)).toBeNull();
      expect(confirm.hasAttribute("disabled")).toBe(false);
    });

    // Verifies: WEB-ACC-12.05
    it("checks a selected owned account on this gateway", async () => {
      mocks.findAccounts.mockResolvedValue({
        items: [
          {
            clientId: "hs-psa-35GtY7",
            id: "35GtY7",
            name: "fleet-bot",
            status: "ready",
          },
        ],
        total: 1,
      });
      mocks.lookup.mockResolvedValue({
        hasAccess: true,
        id: "35GtY7",
        name: "fleet-bot",
        role: "admin",
        status: "ready",
      });
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.click(
        await screen.findByRole("option", { name: /fleet-bot/u }),
      );

      expect(
        await within(dialog).findByText(
          "Found fleet-bot. It already has access to this gateway (Admin). To change its role, use the access list.",
        ),
      ).toBeTruthy();
      expect(mocks.lookup).toHaveBeenCalledWith(
        "gateway-1",
        "hs-psa-35GtY7",
        expect.any(AbortSignal),
      );
      expect(
        within(dialog)
          .getByRole("button", { name: "Grant access" })
          .hasAttribute("disabled"),
      ).toBe(true);
    });

    // Verifies: WEB-ACC-12.06
    it("offers a non-owner admin only the User and Admin roles", async () => {
      mocks.list.mockResolvedValue(
        accessPage([creator, secondOwner, admin], adminCapabilities),
      );
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.click(
        await screen.findByRole("option", { name: /release-pipeline/u }),
      );
      expect(
        await within(dialog).findByText("Client ID hs-psa-Rp1"),
      ).toBeTruthy();
      expect(
        within(dialog).queryByRole("radio", { name: /Owner/u }),
      ).toBeNull();
      expect(
        within(dialog).getByRole("radio", { name: /Admin/u }),
      ).toBeTruthy();
    });

    // Verifies: WEB-ACC-13.01
    it("grants with the looked-up ID and shows the account result", async () => {
      mocks.grant.mockResolvedValue({
        ...securityScanner,
        defaultWorkspace: { status: "ready" },
      });
      mocks.lookup.mockResolvedValue({
        hasAccess: false,
        id: "psa-8Tr5",
        name: "ml-training-scheduler",
        status: "ready",
      });
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.paste("hs-psa-8Tr5xx");
      await within(dialog).findByText("Found ml-training-scheduler");

      expect(
        within(dialog).getByRole("checkbox", {
          name: "Automatically add this account to the default workspace",
        }),
      ).toBeTruthy();
      await user1.click(
        within(dialog).getByRole("button", { name: "Grant access" }),
      );
      await waitFor(() => {
        expect(mocks.grant).toHaveBeenCalledWith("gateway-1", {
          role: "user",
          serviceAccountId: "psa-8Tr5",
          skipDefaultWorkspaceBootstrap: false,
        });
      });
      const result = await screen.findByRole("dialog", {
        name: "Access granted",
      });
      expect(
        within(result).getByText(
          "Access granted. The account ml-training-scheduler can now use the default workspace. The default workspace is shared with other gateway users.",
        ),
      ).toBeTruthy();
    });

    // Verifies: WEB-ACC-13.01
    it("keeps the account result when the lookup refetches after the grant", async () => {
      mocks.grant.mockResolvedValue({
        ...securityScanner,
        defaultWorkspace: { status: "ready" },
      });
      mocks.lookup.mockResolvedValue({
        hasAccess: false,
        id: "psa-8Tr5",
        name: "ml-training-scheduler",
        status: "ready",
      });
      const { dialog, finder, queryClient, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.paste("hs-psa-8Tr5xx");
      await within(dialog).findByText("Found ml-training-scheduler");
      await user1.click(
        within(dialog).getByRole("button", { name: "Grant access" }),
      );
      const result = await screen.findByRole("dialog", {
        name: "Access granted",
      });

      // The account now has access; a refetch (for example on reconnect)
      // must not turn the result into the person wording.
      mocks.lookup.mockResolvedValue({
        hasAccess: true,
        id: "psa-8Tr5",
        name: "ml-training-scheduler",
        role: "user",
        status: "ready",
      });
      await queryClient.invalidateQueries();
      await waitFor(() => {
        expect(mocks.lookup).toHaveBeenCalledTimes(2);
      });
      expect(
        within(result).getByText(
          "Access granted. The account ml-training-scheduler can now use the default workspace. The default workspace is shared with other gateway users.",
        ),
      ).toBeTruthy();
      expect(within(result).queryByText(/This person can now use/u)).toBeNull();
    });

    const accountResults = [
      {
        name: "pending",
        state: { status: "pending" },
        text: "Access granted. Adding the account ml-training-scheduler to the default workspace. The default workspace is shared with other gateway users.",
      },
      {
        name: "failed",
        state: {
          message: "gateway OIDC client is not ready",
          status: "failed",
        },
        text: "Access granted. HyperShell couldn't add the account ml-training-scheduler to the default workspace yet. Reason: gateway OIDC client is not ready. HyperShell retries automatically.",
      },
      {
        name: "untracked",
        state: undefined,
        text: "Access granted to the account ml-training-scheduler.",
      },
    ];

    // Verifies: WEB-ACC-13.01
    it.each(accountResults)(
      "shows the account result when the membership is $name",
      async ({ state, text }) => {
        mocks.lookup.mockResolvedValue({
          hasAccess: false,
          id: "psa-8Tr5",
          name: "ml-training-scheduler",
          status: "ready",
        });
        // The account is not on the access list page, so a pending result
        // keeps the state of the grant response.
        mocks.grant.mockResolvedValue({
          ...securityScanner,
          clientId: "hs-psa-8Tr5xx",
          defaultWorkspace: state,
          name: "ml-training-scheduler",
          roleBindingId: "rb-ml-training-scheduler",
          serviceAccountId: "psa-8Tr5",
          userId: "u-ml-training-scheduler",
          username: "service-account-hs-psa-8Tr5xx",
        });
        const { dialog, finder, user1 } = await openAccountChoice();
        await user1.click(finder);
        await user1.paste("hs-psa-8Tr5xx");
        await within(dialog).findByText("Found ml-training-scheduler");
        await user1.click(
          within(dialog).getByRole("button", { name: "Grant access" }),
        );

        const result = await screen.findByRole("dialog", {
          name: "Access granted",
        });
        expect(within(result).getByText(text)).toBeTruthy();
        expect(result.textContent).not.toContain("can now use");
      },
    );

    // Verifies: WEB-ACC-13.02
    it("keeps the selection and explains a 409 grant refusal", async () => {
      mocks.grant.mockRejectedValue(new GatewayOperationError("conflict"));
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.click(
        await screen.findByRole("option", { name: /release-pipeline/u }),
      );
      await within(dialog).findByText("Client ID hs-psa-Rp1");
      await user1.click(within(dialog).getByRole("radio", { name: /Admin/u }));
      await user1.click(
        within(dialog).getByRole("button", { name: "Grant access" }),
      );

      expect(
        await within(dialog).findByText(
          "release-pipeline isn't ready or is disabled. An owner of the account must make it ready before it can be granted access.",
        ),
      ).toBeTruthy();
      expect(
        within(dialog).getByRole("radio", { name: /Admin/u }),
      ).toHaveProperty("checked", true);
      expect(
        within(dialog).getByRole("combobox", {
          name: "Find a platform service account",
        }),
      ).toHaveProperty("value", "release-pipeline");
    });

    // Verifies: WEB-ACC-06.02
    it("explains what removing a platform service account's access does", async () => {
      const user1 = userEvent.setup();
      renderPage();
      await screen.findByRole("link", { name: "fleet-bot" });
      await user1.click(
        screen.getByRole("button", { name: "Remove access: fleet-bot" }),
      );
      const dialog = screen.getByRole("dialog", {
        name: "Warning alert:Remove access for fleet-bot?",
      });
      expect(
        within(dialog).getByText(
          "fleet-bot is a platform service account. Automation that uses it will no longer be able to manage or use this gateway.",
        ),
      ).toBeTruthy();
      expect(
        within(dialog).getByText(
          "The account itself isn't changed, and it keeps its access to other gateways.",
        ),
      ).toBeTruthy();
      const confirm = within(dialog).getByRole("button", {
        name: "Remove access",
      });
      expect(confirm.className).toContain("pf-m-danger");
      await user1.click(confirm);
      await waitFor(() => {
        expect(mocks.revoke).toHaveBeenCalledWith("gateway-1", "u-fleet-bot");
      });
    });

    // Verifies: WEB-ACC-02, WEB-ACC-02.04
    it("reads a viewable account's subject for its workspace command", async () => {
      const user1 = userEvent.setup();
      const viewableUserAccount: GatewayAccessGrantRecord = {
        ...securityScanner,
        canViewServiceAccount: true,
        name: "nightly-eval-runner",
        roleBindingId: "rb-nightly",
        serviceAccountId: "Ne4Qz2",
        userId: "u-nightly",
      };
      mocks.list.mockResolvedValue(
        accessPage(
          [creator, secondOwner, viewableUserAccount, securityScanner],
          ownerCapabilities,
        ),
      );
      mocks.accountSubject.mockResolvedValue("sub-nightly");
      renderPage();
      await screen.findByRole("link", { name: "nightly-eval-runner" });

      const icons = screen.getAllByRole("button", {
        name: "Copy workspace access command",
      });
      expect(icons).toHaveLength(2);
      const [viewableIcon, hiddenIcon] = icons;
      if (!viewableIcon || !hiddenIcon) {
        throw new Error("expected two workspace command icons");
      }
      await user1.click(viewableIcon);
      const viewable = await screen.findByRole("dialog");
      await waitFor(() => {
        expect(viewable.textContent).toContain("sub-nightly");
      });
      expect(mocks.accountSubject).toHaveBeenCalledWith(
        "Ne4Qz2",
        expect.any(AbortSignal),
      );
      expect(mocks.search).not.toHaveBeenCalled();
      await user1.keyboard("{Escape}");
      await waitFor(() => {
        expect(screen.queryByRole("dialog")).toBeNull();
      });

      await user1.click(hiddenIcon);
      const hidden = await screen.findByRole("dialog");
      expect(
        within(hidden).getByText(
          "The workspace command isn't available for this account. An owner of the account can find its subject on the account page.",
        ),
      ).toBeTruthy();
      expect(mocks.accountSubject).toHaveBeenCalledTimes(1);
      expect(mocks.search).not.toHaveBeenCalled();
    });

    // Verifies: WEB-ACC-12
    it("looks up typed client ID text once, after the debounce", async () => {
      const { dialog, finder, user1 } = await openAccountChoice();
      mocks.lookup.mockClear();
      await user1.click(finder);
      await user1.type(finder, "hs-psa-Rp1");

      expect(
        await within(dialog).findByText("Found release-pipeline"),
      ).toBeTruthy();
      expect(mocks.lookup).toHaveBeenCalledTimes(1);
      expect(mocks.lookup).toHaveBeenCalledWith(
        "gateway-1",
        "hs-psa-Rp1",
        expect.any(AbortSignal),
      );
    });

    // Verifies: WEB-ACC-10
    it("discards account lookups when the dialog closes", async () => {
      const { dialog, finder, user1 } = await openAccountChoice();
      await user1.click(finder);
      await user1.paste("hs-psa-Rp1");
      await within(dialog).findByText("Found release-pipeline");
      expect(mocks.lookup).toHaveBeenCalledTimes(1);
      await user1.click(within(dialog).getByRole("button", { name: "Cancel" }));

      await user1.click(screen.getByRole("button", { name: "Grant access" }));
      const reopened = screen.getByRole("dialog", { name: "Grant access" });
      await user1.click(
        within(reopened).getByRole("button", {
          name: "Platform service account",
        }),
      );
      await user1.click(
        within(reopened).getByRole("combobox", {
          name: "Find a platform service account",
        }),
      );
      await user1.paste("hs-psa-Rp1");
      await within(reopened).findByText("Found release-pipeline");
      expect(mocks.lookup).toHaveBeenCalledTimes(2);
    });

    it("refreshes the access list when a lookup is denied", async () => {
      mocks.lookup.mockRejectedValue(new GatewayOperationError("denied"));
      const { dialog, finder, user1 } = await openAccountChoice();
      const listCalls = mocks.list.mock.calls.length;
      await user1.click(finder);
      await user1.paste("hs-psa-Rp1");

      expect(
        await within(dialog).findByText(
          "You don't have permission to make this change. Ask a gateway owner for help.",
        ),
      ).toBeTruthy();
      await waitFor(() => {
        expect(mocks.list.mock.calls.length).toBeGreaterThan(listCalls);
      });
    });
  });
});
