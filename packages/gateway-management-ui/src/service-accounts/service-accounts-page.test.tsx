import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  defaultOpenShellGatewayServiceAccountListRequest,
  GatewayOperationError,
  type GatewayAccessGrantRecord,
  type GatewayOperations,
  type OpenShellGatewayServiceAccountListRequest,
  type OpenShellGatewayServiceAccountRecord,
} from "../application/gateway-types";
import {
  GatewayUiProvider,
  type GatewayUiCurrentUser,
} from "../gateway-ui-provider";
import {
  ServiceAccountsPage,
  type ServiceAccountsPageProps,
} from "./service-accounts-page";

const account: OpenShellGatewayServiceAccountRecord = {
  clientId: "service-client",
  createdAt: "2026-08-21T12:00:00Z",
  createdByUserId: "user-1",
  description: "Deploys the documentation site",
  expiresAt: "2026-11-19T12:00:00Z",
  gatewayId: "gateway-1",
  id: "account-1",
  name: "deploy-bot",
  role: "openshell-admin",
  status: "ready",
  subject: "service-account-subject",
  updatedAt: "2026-08-21T12:00:00Z",
  workspaces: [],
};
const connection = {
  accessTokenLifetimeSeconds: 300,
  audience: "gateway-audience",
  clientId: "service-client",
  gatewayEndpoint: "https://gateway.example.test:443",
  gatewayName: "team-gateway",
  issuer: "https://issuer.example.test/realms/openshell",
  tokenEndpoint:
    "https://issuer.example.test/realms/openshell/protocol/openid-connect/token",
};
const capabilities = {
  allowedRoles: ["openshell-user", "openshell-admin"] as const,
  canCreate: true,
  canManageAll: true,
  expirationPolicy: {
    defaultSeconds: 7_776_000,
    maximumSeconds: 31_536_000,
    minimumSeconds: 3_600,
  },
};

const mocks = vi.hoisted(() => ({
  create: vi.fn(),
  delete: vi.fn(),
  get: vi.fn(),
  list: vi.fn(),
  listAccess: vi.fn(),
  revoke: vi.fn(),
  updateRole: vi.fn(),
}));

const operations: GatewayOperations = {
  changeGatewayAccessRole: vi.fn(),
  createOpenShellGatewayServiceAccount: mocks.create,
  grantGatewayAccess: vi.fn(),
  listGatewayAccess: mocks.listAccess,
  revokeGatewayAccess: vi.fn(),
  searchGatewayDirectory: vi.fn(),
  deleteOpenShellGatewayServiceAccount: mocks.delete,
  findGatewayPlacements: vi.fn(),
  findGrantablePlatformServiceAccounts: vi.fn(),
  lookupGatewayAccessServiceAccount: vi.fn(),
  getPlatformServiceAccountSubject: vi.fn(),
  getGateway: vi.fn(),
  getGatewayPlacement: vi.fn(),
  getGatewayPlacements: vi.fn(),
  getOpenShellGatewayServiceAccount: mocks.get,
  listGateways: vi.fn(),
  listOpenShellGatewayServiceAccounts: mocks.list,
  provisionGateway: vi.fn(),
  removeGateway: vi.fn(),
  renameGateway: vi.fn(),
  revokeOpenShellGatewayServiceAccount: mocks.revoke,
  updateOpenShellGatewayServiceAccountRole: mocks.updateRole,
};

function page(
  items: readonly OpenShellGatewayServiceAccountRecord[] = [account],
) {
  return {
    capabilities,
    items,
    page: 1,
    size: 20,
    total: items.length,
    workspaceVisibility: { status: "available" } as const,
  };
}

function renderPage(
  currentUser?: GatewayUiCurrentUser,
  props: Partial<ServiceAccountsPageProps> = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: {
      mutations: { retry: false },
      queries: { retry: false },
    },
  });
  const navigate = vi.fn();
  const tree = (pageProps: Partial<ServiceAccountsPageProps>) => (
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
          }}
        >
          <ServiceAccountsPage gatewayId="gateway-1" {...pageProps} />
        </GatewayUiProvider>
      </QueryClientProvider>
    </IntlProvider>
  );
  const view = render(tree(props));
  /** Renders the page with new props, as the host does on a tab change. */
  const rerenderPage = (pageProps: Partial<ServiceAccountsPageProps>) => {
    view.rerender(tree({ ...props, ...pageProps }));
  };
  return { ...view, queryClient, rerenderPage };
}

async function openCreateDialog(user: ReturnType<typeof userEvent.setup>) {
  await user.click(
    screen.getByRole("button", { name: "Create gateway service account" }),
  );
  const createDialog = screen.getByRole("dialog", {
    name: "Create gateway service account",
  });
  await user.type(
    within(createDialog).getByRole("textbox", {
      name: "Service account name",
    }),
    "release-bot",
  );
  return createDialog;
}

// A destructive confirmation shows the warning icon beside its title and a
// danger confirming button; Cancel stays a link button (WEB-GLIS-20).
function expectDestructiveTreatment(dialog: HTMLElement, confirmName: string) {
  const title = dialog.querySelector(".pf-v6-c-modal-box__title");
  expect(title?.className).toContain("pf-m-warning");
  expect(
    title?.querySelector(".pf-v6-c-modal-box__title-icon svg"),
  ).toBeTruthy();
  expect(
    within(dialog).getByRole("button", { name: confirmName }).className,
  ).toContain("pf-m-danger");
  expect(
    within(dialog).getByRole("button", { name: "Cancel" }).className,
  ).toContain("pf-m-link");
}

describe("ServiceAccountsPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.list.mockResolvedValue(page());
    mocks.get.mockResolvedValue({ connection, serviceAccount: account });
    mocks.revoke.mockResolvedValue({ ...account, status: "revoking" });
    mocks.delete.mockResolvedValue(undefined);
    mocks.updateRole.mockResolvedValue({
      ...account,
      role: "openshell-admin",
    });
    mocks.create.mockResolvedValue({
      credential: { ...connection, clientSecret: "literal-client-secret" },
      serviceAccount: account,
    });
  });

  it("uses authoritative search and exposes non-secret row details", async () => {
    const user = userEvent.setup();
    renderPage();

    expect(await screen.findByText("deploy-bot")).toBeTruthy();
    expect(screen.getByText("All workspaces")).toBeTruthy();
    await user.click(
      screen.getByRole("button", { name: "View account details" }),
    );
    expect(screen.getByText("Deploys the documentation site")).toBeTruthy();
    expect(screen.getByDisplayValue("service-account-subject")).toBeTruthy();
    expect(screen.getByText("Service account subject")).toBeTruthy();
    // Identifier copy names the value and the account (WEB-GLIS-29).
    expect(
      screen.getByRole("textbox", {
        name: "Service account subject of deploy-bot",
      }),
    ).toHaveProperty("value", "service-account-subject");
    expect(
      screen.getByRole("button", {
        name: "Copy service account subject of deploy-bot",
      }),
    ).toBeTruthy();

    expect(
      screen.queryByRole("combobox", { name: "Filter by status" }),
    ).toBeNull();

    await user.type(
      screen.getByRole("textbox", { name: "Filter by name or client ID" }),
      "deploy",
    );
    await waitFor(
      () => {
        expect(mocks.list).toHaveBeenLastCalledWith(
          "gateway-1",
          expect.objectContaining({ search: "deploy" }),
          expect.any(AbortSignal),
        );
      },
      { timeout: 1_000 },
    );
  });

  // Verifies: WEB-I18N-01
  it("shows expirations with the time zone and Unknown when invalid", async () => {
    mocks.list.mockResolvedValue(
      page([
        account,
        {
          ...account,
          expiresAt: "not-a-date",
          id: "account-2",
          name: "broken-bot",
        },
      ]),
    );
    renderPage();

    expect(await screen.findByText("deploy-bot")).toBeTruthy();
    const validCell = screen
      .getByRole("row", { name: /deploy-bot/u })
      .querySelector("[data-label='Expiration']");
    expect(validCell?.querySelector("time")?.getAttribute("datetime")).toBe(
      "2026-11-19T12:00:00Z",
    );
    // A date, a time of day, and a time zone name, whatever the runner's zone.
    expect(validCell?.textContent).toMatch(
      /^[A-Z][a-z]{2} \d{1,2}, 2026, \d{1,2}:\d{2}\s[AP]M \S+$/u,
    );
    const invalidCell = screen
      .getByRole("row", { name: /broken-bot/u })
      .querySelector("[data-label='Expiration']");
    expect(invalidCell?.textContent).toBe("Unknown");
    expect(screen.queryByText("not-a-date")).toBeNull();
  });

  // Verifies: GTW-BOOT-08.03
  // Verifies: WEB-ACC-03.05, WEB-GLIS-34
  it("asks the host to replace a page past the last page with the last page", async () => {
    const onCollectionStateChange =
      vi.fn<NonNullable<ServiceAccountsPageProps["onCollectionStateChange"]>>();
    const collectionState: OpenShellGatewayServiceAccountListRequest = {
      ...defaultOpenShellGatewayServiceAccountListRequest,
      page: 5,
      search: "bot",
    };
    mocks.list.mockResolvedValue({ ...page([]), page: 5, total: 25 });
    renderPage(undefined, { collectionState, onCollectionStateChange });

    await waitFor(() => {
      expect(onCollectionStateChange).toHaveBeenCalledWith(
        { ...collectionState, page: 2 },
        "page-correction",
      );
    });
    // The empty page past the end shows loading, not the empty state.
    expect(
      screen.getByRole("progressbar", { name: "Loading service account" }),
    ).toBeTruthy();
    expect(
      screen.queryByText("No matching gateway service accounts"),
    ).toBeNull();
  });

  it("does not offer a sort on the Workspaces column", async () => {
    renderPage();
    await screen.findByText("deploy-bot");

    const workspacesHeader = screen.getByRole("columnheader", {
      name: "Workspaces",
    });
    expect(within(workspacesHeader).queryByRole("button")).toBeNull();
    const expirationHeader = screen.getByRole("columnheader", {
      name: "Expiration",
    });
    expect(within(expirationHeader).getByRole("button")).toBeTruthy();
  });

  it("shows service accounts with a warning when workspace memberships are unavailable", async () => {
    mocks.list.mockResolvedValue({
      ...page([
        { ...account, name: "admin-bot" },
        {
          ...account,
          id: "account-2",
          name: "user-bot",
          role: "openshell-user",
          workspaces: [],
        },
      ]),
      workspaceVisibility: { status: "unavailable" },
    });
    renderPage();

    expect(await screen.findByText("user-bot")).toBeTruthy();
    expect(screen.getByText("admin-bot")).toBeTruthy();
    expect(
      screen.getByText("Workspace memberships can't be shown right now"),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "The list is accurate, but the Workspaces column can't be filled in. Try again in a moment.",
      ),
    ).toBeTruthy();
    expect(screen.getByText("Unavailable")).toBeTruthy();
    expect(screen.getByText("All workspaces")).toBeTruthy();
    expect(screen.queryByText("None")).toBeNull();
    expect(
      screen.queryByText("Couldn't load gateway service accounts"),
    ).toBeNull();
  });

  it("renders workspace memberships for user service accounts only", async () => {
    mocks.list.mockResolvedValue(
      page([
        { ...account, name: "admin-bot" },
        {
          ...account,
          id: "account-2",
          name: "user-bot",
          role: "openshell-user",
          workspaces: ["billing", "default"],
        },
      ]),
    );
    renderPage();

    expect(await screen.findByText("admin-bot")).toBeTruthy();
    expect(screen.getByText("user-bot")).toBeTruthy();
    expect(screen.getByText("All workspaces")).toBeTruthy();
    expect(
      screen.getAllByRole("listitem").map((item) => item.textContent),
    ).toEqual(["billing", "default"]);
    expect(screen.queryByText("None")).toBeNull();
    expect(
      screen.getAllByRole("columnheader").map((header) => header.textContent),
    ).toEqual([
      "Service account name",
      "OpenShell role",
      "Status",
      "Expiration",
      "Workspaces",
      "Actions",
    ]);
    const expectedWidths: Record<string, string> = {
      "Service account name": "25",
      Status: "15",
      Workspaces: "50",
    };
    Object.entries(expectedWidths).forEach(([name, width]) => {
      expect(screen.getByRole("columnheader", { name }).className).toContain(
        `pf-m-width-${width}`,
      );
    });
  });

  // Verifies: WEB-GLIS-19.08
  it("allows a user service account to opt out of default-workspace membership", async () => {
    const userAccount = { ...account, role: "openshell-user" as const };
    mocks.create.mockResolvedValue({
      credential: { ...connection, clientSecret: "literal-client-secret" },
      serviceAccount: userAccount,
    });
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    const createDialog = await openCreateDialog(user);
    const defaultWorkspace = within(createDialog).getByRole("checkbox", {
      name: "Automatically add this service account to the default workspace",
    });
    const roleButton = within(createDialog).getByRole("button", {
      name: "OpenShell role",
    });
    expect(
      roleButton.compareDocumentPosition(defaultWorkspace) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect((defaultWorkspace as HTMLInputElement).checked).toBe(true);
    await user.click(defaultWorkspace);
    await user.click(
      within(createDialog).getByRole("button", {
        name: "Create gateway service account",
      }),
    );

    await waitFor(() => {
      expect(mocks.create).toHaveBeenCalledWith(
        "gateway-1",
        expect.objectContaining({
          name: "release-bot",
          role: "openshell-user",
          skipDefaultWorkspaceBootstrap: true,
        }),
      );
    });
    const setupDialog = await screen.findByRole("dialog", {
      name: "Set up deploy-bot",
    });
    expect(setupDialog.textContent).toContain(
      "Service account created without default-workspace access.",
    );
    expect(mocks.get).not.toHaveBeenCalled();
  });

  // Verifies: WEB-GLIS-19.11
  it("follows a pending default-workspace membership until it is ready", async () => {
    const pendingAccount: OpenShellGatewayServiceAccountRecord = {
      ...account,
      defaultWorkspace: { status: "pending" },
      role: "openshell-user",
    };
    mocks.create.mockResolvedValue({
      credential: { ...connection, clientSecret: "literal-client-secret" },
      serviceAccount: pendingAccount,
    });
    let resolveRead: (value: unknown) => void = () => undefined;
    mocks.get.mockReturnValue(
      new Promise((resolve) => {
        resolveRead = resolve;
      }),
    );
    const user = userEvent.setup();
    const { queryClient } = renderPage();
    await screen.findByText("deploy-bot");

    const createDialog = await openCreateDialog(user);
    await user.click(
      within(createDialog).getByRole("button", {
        name: "Create gateway service account",
      }),
    );

    const setupDialog = await screen.findByRole("dialog", {
      name: "Set up deploy-bot",
    });
    expect(setupDialog.textContent).toContain(
      "Service account created. Adding it to the default workspace.",
    );
    expect(setupDialog.textContent).not.toContain("can now use");
    resolveRead({
      connection,
      serviceAccount: {
        ...pendingAccount,
        defaultWorkspace: { status: "ready" },
      },
    });
    await waitFor(() => {
      expect(setupDialog.textContent).toContain(
        "Service account created. It can now use the default workspace.",
      );
    });
    expect(mocks.get).toHaveBeenCalledWith(
      "gateway-1",
      "account-1",
      expect.anything(),
    );
    const secret =
      within(setupDialog).getByLabelText<HTMLInputElement>("Client secret");
    expect(secret.value).toBe("literal-client-secret");
    expect(
      JSON.stringify(
        queryClient
          .getQueryCache()
          .getAll()
          .map(({ state }) => state.data),
      ),
    ).not.toContain("literal-client-secret");
  });

  // Verifies: WEB-GLIS-19.12
  it("shows the reason when HyperShell couldn't add the account yet", async () => {
    mocks.create.mockResolvedValue({
      credential: { ...connection, clientSecret: "literal-client-secret" },
      serviceAccount: {
        ...account,
        defaultWorkspace: {
          message: "OpenShell is not reachable.",
          reason: "openshell_unavailable",
          status: "failed",
        },
        role: "openshell-user",
      },
    });
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    const createDialog = await openCreateDialog(user);
    await user.click(
      within(createDialog).getByRole("button", {
        name: "Create gateway service account",
      }),
    );

    const setupDialog = await screen.findByRole("dialog", {
      name: "Set up deploy-bot",
    });
    expect(setupDialog.textContent).toContain(
      "HyperShell couldn't add it to the default workspace yet. Reason: OpenShell is not reachable. HyperShell retries automatically.",
    );
    expect(setupDialog.textContent).not.toContain("can now use");
    expect(mocks.get).not.toHaveBeenCalled();
  });

  describe("default-workspace membership", () => {
    const ciPipeline: OpenShellGatewayServiceAccountRecord = {
      ...account,
      id: "account-ci",
      name: "ci-pipeline",
      role: "openshell-user",
      workspaces: [],
    };
    const failure: OpenShellGatewayServiceAccountRecord["defaultWorkspace"] = {
      message: "OpenShell is not reachable",
      reason: "openshell_unavailable",
      status: "failed",
    };

    /** The `<tr>` of the row that shows `text`. */
    function rowOf(text: string): HTMLElement {
      const row = screen.getByText(text).closest("tr");
      if (!row) {
        throw new Error(`no table row shows ${text}`);
      }
      return row;
    }

    function listedWorkspaces(text: string): string[] {
      return within(rowOf(text))
        .queryAllByRole("listitem")
        .map((item) => item.textContent.trim());
    }

    function spinnerOf(name: string) {
      return within(rowOf(name)).queryByRole("progressbar", {
        name: `Adding ${name} to the default workspace`,
      });
    }

    function toast(title: string): HTMLElement | null {
      return (
        screen.queryByText(title)?.closest<HTMLElement>(".pf-v6-c-alert") ??
        null
      );
    }

    async function findToast(title: string): Promise<HTMLElement> {
      const titleElement = await screen.findByText(title);
      const alert = titleElement.closest<HTMLElement>(".pf-v6-c-alert");
      if (!alert) {
        throw new Error(`${title} is not a toast`);
      }
      return alert;
    }

    /** Serves the list from a page that the test changes. */
    function serveAccounts(
      initial: readonly OpenShellGatewayServiceAccountRecord[],
    ) {
      let items = initial;
      mocks.list.mockImplementation(() => Promise.resolve(page(items)));
      return (next: readonly OpenShellGatewayServiceAccountRecord[]) => {
        items = next;
      };
    }

    /** Reads the list again with the toolbar refresh action. */
    async function refreshAccounts(user: ReturnType<typeof userEvent.setup>) {
      const button = screen.getByRole<HTMLButtonElement>("button", {
        name: "Refresh gateway service accounts",
      });
      await waitFor(() => {
        expect(button.disabled).toBe(false);
      });
      const calls = mocks.list.mock.calls.length;
      await user.click(button);
      await waitFor(() => {
        expect(mocks.list.mock.calls.length).toBeGreaterThan(calls);
        expect(button.disabled).toBe(false);
      });
    }

    // Verifies: WEB-GLIS-18.08
    it("lists default with an inline spinner for a pending row only", async () => {
      mocks.list.mockResolvedValue(
        page([
          account,
          { ...ciPipeline, defaultWorkspace: { status: "pending" } },
          {
            ...ciPipeline,
            defaultWorkspace: { status: "ready" },
            id: "account-release",
            name: "release-bot",
            workspaces: ["default"],
          },
          {
            ...ciPipeline,
            defaultWorkspace: failure,
            id: "account-scanner",
            name: "scanner",
          },
          { ...ciPipeline, id: "account-nightly", name: "nightly" },
        ]),
      );
      renderPage();

      await screen.findByText("ci-pipeline");
      expect(listedWorkspaces("ci-pipeline")).toEqual(["default"]);
      expect(spinnerOf("ci-pipeline")).not.toBeNull();
      expect(listedWorkspaces("release-bot")).toEqual(["default"]);
      expect(spinnerOf("release-bot")).toBeNull();
      expect(listedWorkspaces("scanner")).toEqual([]);
      expect(spinnerOf("scanner")).toBeNull();
      expect(spinnerOf("nightly")).toBeNull();
      expect(
        within(rowOf("deploy-bot")).getByText("All workspaces"),
      ).toBeTruthy();
      expect(screen.queryByText(/to the default workspace/u)).toBeNull();
      expect(screen.queryByText(/HyperShell retries/u)).toBeNull();
      const toasts = screen.getByRole("list", { name: "Notifications" });
      expect(toasts.className).toContain("pf-m-toast");
      expect(toasts.getAttribute("aria-live")).toBe("polite");
      expect(within(toasts).queryAllByRole("listitem")).toHaveLength(0);
    });

    // Verifies: WEB-GLIS-18.08, WEB-GLIS-18.09
    it("refreshes every 3 seconds while pending and shows one success toast", async () => {
      const user = userEvent.setup();
      const serve = serveAccounts([
        { ...ciPipeline, defaultWorkspace: { status: "pending" } },
      ]);
      renderPage();
      await screen.findByText("ci-pipeline");
      const firstCalls = mocks.list.mock.calls.length;

      serve([
        {
          ...ciPipeline,
          defaultWorkspace: { status: "ready" },
          workspaces: ["default"],
        },
      ]);
      // The 3-second refresh, not the 5-second transitional one, reads it.
      await new Promise((resolve) => setTimeout(resolve, 3_600));
      expect(mocks.list.mock.calls.length).toBeGreaterThan(firstCalls);
      const alert = await findToast(
        "ci-pipeline added to the default workspace",
      );
      expect(alert.className).toContain("pf-m-success");
      expect(spinnerOf("ci-pipeline")).toBeNull();
      expect(listedWorkspaces("ci-pipeline")).toEqual(["default"]);

      await refreshAccounts(user);
      expect(
        screen.getAllByText("ci-pipeline added to the default workspace"),
      ).toHaveLength(1);
      const calls = mocks.list.mock.calls.length;
      await new Promise((resolve) => setTimeout(resolve, 5_500));
      expect(mocks.list.mock.calls.length).toBe(calls);
      // The success toast timed out after 3 seconds.
      expect(toast("ci-pipeline added to the default workspace")).toBeNull();
    }, 25_000);

    // Verifies: WEB-GLIS-18.10
    it("shows one danger toast for an observed failed membership", async () => {
      const user = userEvent.setup();
      const serve = serveAccounts([
        { ...ciPipeline, defaultWorkspace: { status: "pending" } },
      ]);
      renderPage();
      await screen.findByText("ci-pipeline");

      serve([{ ...ciPipeline, defaultWorkspace: failure }]);
      await refreshAccounts(user);
      const alert = await findToast(
        "HyperShell couldn't add ci-pipeline to the default workspace",
      );
      expect(alert.className).toContain("pf-m-danger");
      expect(alert.textContent).toContain(
        "OpenShell is not reachable. HyperShell retries automatically.",
      );
      expect(
        within(alert).queryByRole("button", { name: /Retry/u }),
      ).toBeNull();
      expect(listedWorkspaces("ci-pipeline")).toEqual([]);

      await refreshAccounts(user);
      expect(
        screen.getAllByText(
          "HyperShell couldn't add ci-pipeline to the default workspace",
        ),
      ).toHaveLength(1);
      await user.click(within(alert).getByRole("button", { name: "Close" }));
      await waitFor(() => {
        expect(
          toast("HyperShell couldn't add ci-pipeline to the default workspace"),
        ).toBeNull();
      });
    });

    // Verifies: WEB-GLIS-18.11
    it("does not replay an outcome after a return, and follows a pending row after one", async () => {
      const user = userEvent.setup();
      const serve = serveAccounts([
        { ...ciPipeline, defaultWorkspace: { status: "pending" } },
      ]);
      const view = renderPage();
      await screen.findByText("ci-pipeline");

      // Leave and return while pending; the later ready read shows a toast.
      view.rerenderPage({ isActive: false });
      view.rerenderPage({ isActive: true });
      await refreshAccounts(user);
      serve([{ ...ciPipeline, defaultWorkspace: { status: "ready" } }]);
      await refreshAccounts(user);
      await findToast("ci-pipeline added to the default workspace");

      // Leaving removes the toast, and the return shows none.
      view.rerenderPage({ isActive: false });
      expect(toast("ci-pipeline added to the default workspace")).toBeNull();
      view.rerenderPage({ isActive: true });
      await refreshAccounts(user);
      expect(screen.queryByText(/to the default workspace/u)).toBeNull();
    });

    // Verifies: WEB-GLIS-18.12
    it("shows no toast for an outcome that the setup modal showed", async () => {
      const created: OpenShellGatewayServiceAccountRecord = {
        ...ciPipeline,
        defaultWorkspace: { status: "pending" },
      };
      let state: OpenShellGatewayServiceAccountRecord["defaultWorkspace"] = {
        status: "pending",
      };
      let isCreated = false;
      mocks.create.mockImplementation(() => {
        isCreated = true;
        return Promise.resolve({
          credential: { ...connection, clientSecret: "literal-client-secret" },
          serviceAccount: created,
        });
      });
      mocks.list.mockImplementation(() =>
        Promise.resolve(
          page(
            isCreated
              ? [account, { ...created, defaultWorkspace: state }]
              : [account],
          ),
        ),
      );
      mocks.get.mockImplementation(() =>
        Promise.resolve({
          connection,
          serviceAccount: { ...created, defaultWorkspace: state },
        }),
      );
      const user = userEvent.setup();
      renderPage();
      await screen.findByText("deploy-bot");

      const createDialog = await openCreateDialog(user);
      await user.click(
        within(createDialog).getByRole("button", {
          name: "Create gateway service account",
        }),
      );
      const setupDialog = await screen.findByRole("dialog", {
        name: "Set up ci-pipeline",
      });
      state = { status: "ready" };
      await waitFor(
        () => {
          expect(setupDialog.textContent).toContain(
            "Service account created. It can now use the default workspace.",
          );
        },
        { timeout: 8_000 },
      );
      expect(toast("ci-pipeline added to the default workspace")).toBeNull();

      await user.click(
        within(setupDialog).getByRole("checkbox", {
          name: "I saved the client secret in a secure secret manager.",
        }),
      );
      await user.click(
        within(setupDialog).getByRole("button", { name: "Finish setup" }),
      );
      await waitFor(() => {
        expect(screen.queryByRole("dialog")).toBeNull();
      });
      await refreshAccounts(user);
      expect(toast("ci-pipeline added to the default workspace")).toBeNull();
    }, 20_000);

    // Verifies: WEB-GLIS-18.12
    it("shows the toast for an outcome observed after the setup modal closed while pending", async () => {
      const created: OpenShellGatewayServiceAccountRecord = {
        ...ciPipeline,
        defaultWorkspace: { status: "pending" },
      };
      let state: OpenShellGatewayServiceAccountRecord["defaultWorkspace"] = {
        status: "pending",
      };
      let isCreated = false;
      mocks.create.mockImplementation(() => {
        isCreated = true;
        return Promise.resolve({
          credential: { ...connection, clientSecret: "literal-client-secret" },
          serviceAccount: created,
        });
      });
      mocks.list.mockImplementation(() =>
        Promise.resolve(
          page(
            isCreated
              ? [account, { ...created, defaultWorkspace: state }]
              : [account],
          ),
        ),
      );
      mocks.get.mockImplementation(() =>
        Promise.resolve({
          connection,
          serviceAccount: { ...created, defaultWorkspace: state },
        }),
      );
      const user = userEvent.setup();
      renderPage();
      await screen.findByText("deploy-bot");

      const createDialog = await openCreateDialog(user);
      await user.click(
        within(createDialog).getByRole("button", {
          name: "Create gateway service account",
        }),
      );
      const setupDialog = await screen.findByRole("dialog", {
        name: "Set up ci-pipeline",
      });
      await user.click(
        within(setupDialog).getByRole("checkbox", {
          name: "I saved the client secret in a secure secret manager.",
        }),
      );
      await user.click(
        within(setupDialog).getByRole("button", { name: "Finish setup" }),
      );
      await waitFor(() => {
        expect(screen.queryByRole("dialog")).toBeNull();
      });
      expect(screen.queryByText(/to the default workspace/u)).toBeNull();

      state = failure;
      await refreshAccounts(user);
      await findToast(
        "HyperShell couldn't add ci-pipeline to the default workspace",
      );
    }, 20_000);

    // Verifies: WEB-GLIS-18.13
    it("follows a role update to openshell-user", async () => {
      const user = userEvent.setup();
      const serve = serveAccounts([account]);
      renderPage();
      await screen.findByText("deploy-bot");

      serve([
        {
          ...account,
          defaultWorkspace: { status: "pending" },
          role: "openshell-user",
        },
      ]);
      await refreshAccounts(user);
      await waitFor(() => {
        expect(spinnerOf("deploy-bot")).not.toBeNull();
      });
      serve([
        {
          ...account,
          defaultWorkspace: { status: "ready" },
          role: "openshell-user",
          workspaces: ["default"],
        },
      ]);
      await refreshAccounts(user);
      await findToast("deploy-bot added to the default workspace");
    });

    // Verifies: WEB-GLIS-18.14
    it("shows default with the spinner when workspace memberships are unavailable", async () => {
      mocks.list.mockResolvedValue({
        ...page([
          { ...ciPipeline, defaultWorkspace: { status: "pending" } },
          {
            ...ciPipeline,
            defaultWorkspace: { status: "ready" },
            id: "account-release",
            name: "release-bot",
          },
          account,
        ]),
        workspaceVisibility: { status: "unavailable" },
      });
      renderPage();

      await screen.findByText("ci-pipeline");
      expect(listedWorkspaces("ci-pipeline")).toEqual(["default"]);
      expect(spinnerOf("ci-pipeline")).not.toBeNull();
      expect(
        within(rowOf("release-bot")).getByText("Unavailable"),
      ).toBeTruthy();
      expect(
        within(rowOf("deploy-bot")).getByText("All workspaces"),
      ).toBeTruthy();
    });
  });

  // Verifies: OSG-SACC-11.03
  it("keeps the one-time secret local while completing setup", async () => {
    const user = userEvent.setup();
    const { queryClient } = renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    const createDialog = screen.getByRole("dialog", {
      name: "Create gateway service account",
    });
    await user.type(
      within(createDialog).getByRole("textbox", {
        name: "Service account name",
      }),
      "release-bot",
    );
    await user.type(
      within(createDialog).getByRole("textbox", {
        name: "Description (optional)",
      }),
      "Publishes releases",
    );
    await user.click(
      within(createDialog).getByRole("button", { name: "OpenShell role" }),
    );
    expect(
      screen.getByText(
        "Can authenticate as openshell-user. Choose whether to add it to the default workspace.",
      ),
    ).toBeTruthy();
    const adminDescription = screen.getByText(
      "Can perform OpenShell administrative operations on this gateway.",
    );
    expect(adminDescription).toBeTruthy();
    const adminOption = adminDescription.closest("button");
    if (!adminOption) {
      throw new Error("OpenShell admin option was not rendered as a button");
    }
    await user.click(adminOption);
    const expiration = within(createDialog).getByRole("button", {
      name: "Expiration",
    });
    expect(expiration.textContent).toBe("90 days");
    await user.click(expiration);
    expect(screen.getByText("30 days")).toBeTruthy();
    expect(screen.getByText("60 days")).toBeTruthy();
    expect(screen.getAllByText("90 days")).toHaveLength(2);
    await user.click(screen.getByText("60 days"));
    expect(expiration.textContent).toBe("60 days");
    await user.click(
      within(createDialog).getByRole("button", {
        name: "Create gateway service account",
      }),
    );

    await waitFor(() => {
      expect(mocks.create).toHaveBeenCalledWith(
        "gateway-1",
        expect.objectContaining({
          description: "Publishes releases",
          name: "release-bot",
          role: "openshell-admin",
          skipDefaultWorkspaceBootstrap: false,
        }),
      );
    });
    const setupDialog = await screen.findByRole("dialog", {
      name: "Set up deploy-bot",
    });
    expect(within(setupDialog).queryByText("Issuer")).toBeNull();
    expect(within(setupDialog).queryByText("Token endpoint")).toBeNull();
    expect(within(setupDialog).queryByText("Gateway audience")).toBeNull();
    expect(within(setupDialog).queryByText("Gateway endpoint")).toBeNull();
    expect(
      within(setupDialog).queryByRole("button", {
        name: "Download credential bundle",
      }),
    ).toBeNull();
    const secret =
      within(setupDialog).getByLabelText<HTMLInputElement>("Client secret");
    const clientId = within(setupDialog).getByRole<HTMLInputElement>(
      "textbox",
      { name: "Client ID" },
    );
    const subject = within(setupDialog).getByRole<HTMLInputElement>("textbox", {
      name: "Service account subject",
    });
    expect(clientId.readOnly).toBe(true);
    expect(secret.readOnly).toBe(true);
    expect(subject.readOnly).toBe(true);
    expect(secret.type).toBe("password");
    expect(secret.value).toBe("literal-client-secret");
    expect(setupDialog.textContent).not.toContain("literal-client-secret");
    expect(
      JSON.stringify(
        queryClient
          .getQueryCache()
          .getAll()
          .map(({ state }) => state.data),
      ),
    ).not.toContain("literal-client-secret");
    expect(
      queryClient
        .getMutationCache()
        .getAll()
        .every(({ state }) => state.data === undefined),
    ).toBe(true);
    expect(setupDialog.textContent).toContain("openshell gateway add");
    expect(setupDialog.textContent).toContain("OPENSHELL_OIDC_CLIENT_SECRET");

    await user.click(
      within(setupDialog).getByRole("button", {
        name: "Exchange credentials for a JWT",
      }),
    );
    expect(setupDialog.textContent).toContain(
      "--data-urlencode client_secret@-",
    );
    await waitFor(() => {
      expect(setupDialog.querySelectorAll(".shiki")).toHaveLength(2);
    });
    await user.click(
      within(setupDialog).getByRole("button", { name: "Close" }),
    );
    const lossDialog = screen.getByRole("dialog", {
      name: /Leave without saving the client secret\?$/u,
    });
    expect(
      lossDialog.querySelector(".pf-v6-c-modal-box__title-icon"),
    ).not.toBeNull();
    expect(lossDialog.textContent).toContain("create a replacement");
    await user.click(
      within(lossDialog).getByRole("button", { name: "Return to setup" }),
    );
    await user.click(
      within(
        screen.getByRole("dialog", { name: "Set up deploy-bot" }),
      ).getByRole("checkbox", {
        name: "I saved the client secret in a secure secret manager.",
      }),
    );
    await user.click(
      within(
        screen.getByRole("dialog", { name: "Set up deploy-bot" }),
      ).getByRole("button", { name: "Finish setup" }),
    );
    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: "Set up deploy-bot" }),
      ).toBeNull();
    });
  });

  // Verifies: WEB-GLIS-29.02
  it("shows recovery guidance when credential copy fails", async () => {
    const user = userEvent.setup();
    vi.spyOn(window.navigator.clipboard, "writeText").mockRejectedValue(
      new Error("denied"),
    );
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    await user.type(
      screen.getByRole("textbox", { name: "Service account name" }),
      "release-bot",
    );
    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    const setupDialog = await screen.findByRole("dialog", {
      name: "Set up deploy-bot",
    });

    await user.click(
      within(setupDialog).getByRole("button", { name: "Copy client secret" }),
    );
    expect(
      await within(setupDialog).findByText(
        "Couldn't copy to the clipboard. Copy the value manually or try again.",
      ),
    ).toBeTruthy();

    await user.click(
      within(setupDialog).getByRole("button", {
        name: "Copy OpenShell CLI setup commands",
      }),
    );
    // The shared command block shows its inline alert and announces it.
    expect(
      await within(setupDialog).findAllByText(
        "Couldn't copy to the clipboard. Select the command and copy it manually, or try again.",
      ),
    ).toHaveLength(2);
    expect(within(setupDialog).queryByText("Copied")).toBeNull();
  });

  it("keeps form input and explains an uncertain create result", async () => {
    mocks.create.mockRejectedValue(new GatewayOperationError("unavailable"));
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: "Create gateway service account",
    });
    const name = within(dialog).getByRole("textbox", {
      name: "Service account name",
    });
    await user.type(name, "release-bot");
    await user.click(
      within(dialog).getByRole("button", {
        name: "Create gateway service account",
      }),
    );

    expect(
      await within(dialog).findByText("The create result is uncertain"),
    ).toBeTruthy();
    expect(within(dialog).getByDisplayValue("release-bot")).toBeTruthy();
    expect(dialog.textContent).toContain("delete it and create a replacement");
    expect(mocks.create).toHaveBeenCalledOnce();
  });

  it("disables create until the required name is complete", async () => {
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: "Create gateway service account",
    });
    const submit = within(dialog).getByRole<HTMLButtonElement>("button", {
      name: "Create gateway service account",
    });
    const name = within(dialog).getByRole("textbox", {
      name: "Service account name",
    });

    expect(submit.disabled).toBe(true);
    expect(within(dialog).getByText("This field is required.")).toBeTruthy();
    await user.type(name, "release-bot");
    expect(submit.disabled).toBe(false);
    await user.clear(name);
    expect(submit.disabled).toBe(true);
    expect(mocks.create).not.toHaveBeenCalled();
  });

  // Verifies: OSG-SACC-11
  it("explains a denied create and keeps create disabled", async () => {
    mocks.create.mockRejectedValue(new GatewayOperationError("denied"));
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: "Create gateway service account",
    });
    const submit = within(dialog).getByRole<HTMLButtonElement>("button", {
      name: "Create gateway service account",
    });
    await user.type(
      within(dialog).getByRole("textbox", { name: "Service account name" }),
      "release-bot",
    );
    await user.click(submit);

    expect(
      await within(dialog).findByText(
        "You don't have permission to create a gateway service account for this gateway.",
      ),
    ).toBeTruthy();
    expect(dialog.textContent).not.toContain(
      "Review the values and try again.",
    );
    expect(submit.disabled).toBe(true);
    expect(within(dialog).getByDisplayValue("release-bot")).toBeTruthy();
    expect(mocks.create).toHaveBeenCalledOnce();
  });

  it("explains how to recover when a service-account name exists", async () => {
    mocks.create.mockRejectedValue(
      new GatewayOperationError("conflict", {
        code: "service-account-name-exists",
      }),
    );
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: "Create gateway service account",
    });
    const name = within(dialog).getByRole("textbox", {
      name: "Service account name",
    });
    await user.type(name, "deploy-bot");
    await user.click(
      within(dialog).getByRole("button", {
        name: "Create gateway service account",
      }),
    );

    expect(
      await within(dialog).findByText(
        "A service account with this name already exists",
      ),
    ).toBeTruthy();
    expect(dialog.textContent).toContain(
      "Choose a different name, or delete the active service account before reusing this name.",
    );
    expect(within(dialog).getByDisplayValue("deploy-bot")).toBeTruthy();
  });

  // Verifies: OSG-SACC-11.06
  it("edits a ready service account's role in place and refetches", async () => {
    const user = userEvent.setup();
    const userAccount = { ...account, role: "openshell-user" as const };
    mocks.list.mockResolvedValue(page([userAccount]));
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", {
        name: "Actions for service account deploy-bot",
      }),
    );
    await user.click(screen.getByRole("menuitem", { name: "Edit role" }));
    const editDialog = await screen.findByRole("dialog", {
      name: "Edit deploy-bot",
    });
    expect(
      within(editDialog).getByText(/client credentials are unchanged/u),
    ).toBeTruthy();
    expect(
      within(editDialog).getByText("When the change takes effect"),
    ).toBeTruthy();
    await user.click(
      within(editDialog).getByRole("button", { name: "OpenShell role" }),
    );
    const adminDescription = screen.getByText(
      "Can perform OpenShell administrative operations on this gateway.",
    );
    const adminOption = adminDescription.closest("button");
    if (!adminOption) {
      throw new Error("OpenShell admin option was not rendered as a button");
    }
    await user.click(adminOption);
    await user.click(
      within(editDialog).getByRole("button", { name: "Save changes" }),
    );

    await waitFor(() => {
      expect(mocks.updateRole).toHaveBeenCalledWith("gateway-1", "account-1", {
        role: "openshell-admin",
      });
    });
    await waitFor(() => {
      expect(mocks.list.mock.calls.length).toBeGreaterThan(1);
    });
  });

  // Verifies: OSG-SACC-11
  it("offers the edit action only for ready or degraded accounts", async () => {
    const user = userEvent.setup();
    mocks.list.mockResolvedValue(
      page([{ ...account, status: "revoked" as const }]),
    );
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", {
        name: "Actions for service account deploy-bot",
      }),
    );
    expect(screen.queryByRole("menuitem", { name: "Edit role" })).toBeNull();
  });

  // Verifies: OSG-SACC-11.04, WEB-GLIS-29.06, WEB-GLIS-20.02, WEB-GLIS-20.03, WEB-GLIS-25.04
  it("loads repeatable setup and confirms revoke and delete separately", async () => {
    const user = userEvent.setup();
    const userAccount: OpenShellGatewayServiceAccountRecord = {
      ...account,
      defaultWorkspace: { status: "ready" },
      role: "openshell-user",
    };
    mocks.list.mockResolvedValue(page([userAccount]));
    mocks.get.mockResolvedValue({ connection, serviceAccount: userAccount });
    renderPage();
    await screen.findByText("deploy-bot");

    const openActions = async () => {
      await user.click(
        screen.getByRole("button", {
          name: "Actions for service account deploy-bot",
        }),
      );
    };
    await openActions();
    await user.click(
      screen.getByRole("menuitem", { name: "View setup instructions" }),
    );
    const setupDialog = await screen.findByRole("dialog", {
      name: "Set up deploy-bot",
    });
    expect(within(setupDialog).getByText(/no longer available/u)).toBeTruthy();
    // Each setup command is in the shared, highlighted command block, and
    // its copy action names the command.
    for (const name of [
      "Copy workspace access command",
      "Copy OpenShell CLI setup commands",
      "Copy JWT exchange commands",
    ]) {
      expect(
        within(setupDialog).getByRole("button", { hidden: true, name }),
      ).toBeTruthy();
    }
    await waitFor(() => {
      expect(setupDialog.querySelectorAll(".shiki")).toHaveLength(3);
    });
    expect(
      within(setupDialog).getByText("Service account subject"),
    ).toBeTruthy();
    expect(setupDialog.textContent).toContain(
      "This stable ID is the JWT subject (sub).",
    );
    expect(setupDialog.textContent).toContain(
      "Service account created. It can now use the default workspace.",
    );
    const collapsedCommand = setupDialog.querySelector("[hidden]");
    expect(collapsedCommand?.textContent).toContain(
      "openshell workspace member add",
    );
    await user.click(
      within(setupDialog).getByRole("button", {
        name: "Advanced: add to another workspace",
      }),
    );
    expect(setupDialog.textContent).toContain("openshell workspace member add");
    expect(setupDialog.textContent).toContain(
      "--subject service-account-subject",
    );
    expect(mocks.get).toHaveBeenCalledWith(
      "gateway-1",
      "account-1",
      expect.any(AbortSignal),
    );
    await user.click(
      within(setupDialog).getByRole("button", {
        name: "Close setup instructions",
      }),
    );

    await openActions();
    await user.click(
      screen.getByRole("menuitem", { name: "Revoke service account" }),
    );
    const revokeDialog = screen.getByRole("dialog", {
      name: "Warning alert:Revoke deploy-bot?",
    });
    expect(revokeDialog.textContent).toContain("Tokens already issued");
    expectDestructiveTreatment(revokeDialog, "Revoke");
    await user.click(
      within(revokeDialog).getByRole("button", { name: "Revoke" }),
    );
    await waitFor(() => {
      expect(mocks.revoke).toHaveBeenCalledWith("gateway-1", "account-1");
    });

    await openActions();
    await user.click(
      screen.getByRole("menuitem", { name: "Delete service account" }),
    );
    const deleteDialog = screen.getByRole("dialog", {
      name: "Warning alert:Permanently delete deploy-bot?",
    });
    expect(deleteDialog.textContent).toContain("removes the Keycloak identity");
    expectDestructiveTreatment(deleteDialog, "Delete");
    await user.click(
      within(deleteDialog).getByRole("button", { name: "Delete" }),
    );
    await waitFor(() => {
      expect(mocks.delete).toHaveBeenCalledWith("gateway-1", "account-1");
    });
  });

  it("keeps the create action visible but disabled for a creator without permission", async () => {
    mocks.list.mockResolvedValue({
      ...page([]),
      capabilities: {
        ...capabilities,
        allowedRoles: ["openshell-user"],
        canCreate: false,
        canManageAll: false,
      },
    });
    renderPage();

    expect(await screen.findByText("No gateway service accounts")).toBeTruthy();
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: "Create gateway service account",
      }).disabled,
    ).toBe(true);
    expect(
      screen.getByText(
        "This list contains only gateway service accounts that you created.",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-GLIS-31.04
  it("offers Create in the empty state only to a caller who can create", async () => {
    const user = userEvent.setup();
    mocks.list.mockResolvedValue(page([]));
    const { unmount } = renderPage();

    expect(await screen.findByText("No gateway service accounts")).toBeTruthy();
    const createButtons = screen.getAllByRole<HTMLButtonElement>("button", {
      name: "Create gateway service account",
    });
    expect(createButtons).toHaveLength(2);
    expect(createButtons.every((button) => !button.disabled)).toBe(true);
    const emptyStateCreate = createButtons[1];
    if (!emptyStateCreate) {
      throw new Error("The empty state has no Create action.");
    }
    await user.click(emptyStateCreate);
    expect(
      screen.getByRole("dialog", { name: "Create gateway service account" }),
    ).toBeTruthy();
    unmount();

    mocks.list.mockResolvedValue({
      ...page([]),
      capabilities: { ...capabilities, canCreate: false },
    });
    renderPage();

    expect(await screen.findByText("No gateway service accounts")).toBeTruthy();
    const toolbarCreate = screen.getByRole<HTMLButtonElement>("button", {
      name: "Create gateway service account",
    });
    expect(toolbarCreate.disabled).toBe(true);
    expect(toolbarCreate.getAttribute("aria-describedby")).toBe(
      "service-account-create-denied",
    );
  });

  it("arms the browser leave prompt until the secret is acknowledged", async () => {
    const addSpy = vi.spyOn(window, "addEventListener");
    const removeSpy = vi.spyOn(window, "removeEventListener");
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    await user.type(
      screen.getByRole("textbox", { name: "Service account name" }),
      "release-bot",
    );
    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    await screen.findByLabelText("Client secret");

    const registration = addSpy.mock.calls.find(
      ([type]) => type === "beforeunload",
    );
    expect(registration).toBeTruthy();
    const handler = registration?.[1] as (event: Event) => void;
    const event = new Event("beforeunload", { cancelable: true });
    const preventDefault = vi.spyOn(event, "preventDefault");
    handler(event);
    expect(preventDefault).toHaveBeenCalled();

    await user.click(
      screen.getByRole("checkbox", {
        name: "I saved the client secret in a secure secret manager.",
      }),
    );
    // Acknowledging the secret removes the risk, so the guard must disarm.
    expect(removeSpy.mock.calls.some(([type]) => type === "beforeunload")).toBe(
      true,
    );

    await user.click(screen.getByRole("button", { name: "Finish setup" }));
    await waitFor(() => {
      expect(
        screen.queryByRole("dialog", { name: "Set up deploy-bot" }),
      ).toBeNull();
    });

    addSpy.mockRestore();
    removeSpy.mockRestore();
  });

  it("arms the browser leave prompt while a create request is pending", async () => {
    let resolveCreate: (value: unknown) => void = () => undefined;
    mocks.create.mockReturnValue(
      new Promise((resolve) => {
        resolveCreate = resolve;
      }),
    );
    const addSpy = vi.spyOn(window, "addEventListener");
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("deploy-bot");

    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );
    await user.type(
      screen.getByRole("textbox", { name: "Service account name" }),
      "release-bot",
    );
    await user.click(
      screen.getByRole("button", { name: "Create gateway service account" }),
    );

    await waitFor(() => {
      expect(addSpy.mock.calls.some(([type]) => type === "beforeunload")).toBe(
        true,
      );
    });

    resolveCreate({
      credential: { ...connection, clientSecret: "literal-client-secret" },
      serviceAccount: account,
    });
    addSpy.mockRestore();
  });

  describe("when the service-account list returns not found", () => {
    const ownerGrant: GatewayAccessGrantRecord = {
      grantedAt: "2026-08-21T12:00:00Z",
      role: "owner",
      roleBindingId: "binding-1",
      userId: "user-2",
      username: "gateway-owner",
      workspaces: [],
    };
    function accessPage(items: readonly GatewayAccessGrantRecord[]) {
      return {
        capabilities: {
          callerRole: "owner" as const,
          canManageAccess: true,
          canManageOwners: true,
        },
        items,
        page: 1,
        size: 100,
        total: items.length,
        workspaceVisibility: { status: "available" } as const,
        workspaces: [],
      };
    }

    beforeEach(() => {
      mocks.list.mockRejectedValue(new GatewayOperationError("not-found"));
    });

    // Verifies: WEB-GLIS-27.01
    it("explains that the caller needs a gateway role when they hold none", async () => {
      mocks.listAccess.mockResolvedValue(accessPage([ownerGrant]));

      renderPage({ isPlatformAdmin: true, username: "Platform-Admin" });

      expect(
        await screen.findByText(
          "You don't have access to the gateway service accounts on this gateway",
        ),
      ).toBeTruthy();
      expect(mocks.listAccess).toHaveBeenCalledWith(
        "gateway-1",
        expect.objectContaining({ page: 1, search: "platform-admin" }),
        expect.anything(),
      );
      expect(
        screen.queryByText("Couldn't load gateway service accounts"),
      ).toBeNull();
    });

    // Verifies: WEB-GLIS-27.02
    it("keeps the load error when the caller holds a gateway role", async () => {
      mocks.listAccess.mockResolvedValue(
        accessPage([{ ...ownerGrant, username: "platform-admin" }]),
      );

      renderPage({ isPlatformAdmin: true, username: "platform-admin" });

      expect(
        await screen.findByText("Couldn't load gateway service accounts"),
      ).toBeTruthy();
      expect(
        screen.queryByText(
          "You don't have access to the gateway service accounts on this gateway",
        ),
      ).toBeNull();
    });

    // Verifies: WEB-GLIS-27.03
    it("keeps the load error when the access check fails", async () => {
      mocks.listAccess.mockRejectedValue(
        new GatewayOperationError("not-found"),
      );

      renderPage({ username: "someone" });

      expect(
        await screen.findByText("Couldn't load gateway service accounts"),
      ).toBeTruthy();
    });

    // Verifies: WEB-GLIS-27.03
    it("keeps the load error without a signed-in username", async () => {
      renderPage();

      expect(
        await screen.findByText("Couldn't load gateway service accounts"),
      ).toBeTruthy();
      expect(mocks.listAccess).not.toHaveBeenCalled();
    });
  });
});
