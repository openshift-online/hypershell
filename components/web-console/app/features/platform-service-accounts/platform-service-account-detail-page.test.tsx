import { detailTabPanelClassName } from "@openshift-online/hypershell-gateway-management-ui";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import {
  createMemoryRouter,
  RouterProvider,
  useSearchParams,
} from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  PlatformServiceAccountOperationError,
  type PlatformServiceAccountDetail,
  type PlatformServiceAccountGateway,
  type PlatformServiceAccountGatewayListRequest,
  type PlatformServiceAccountOwner,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { englishMessages } from "../../i18n/catalog";
import { urlStateNavigateOptions } from "../../lib/url-state";
import { PlatformServiceAccountDetailPage } from "./platform-service-account-detail-page";
import { buildPlatformServiceAccountLoginCommand } from "./platform-service-account-details-tab";
import { platformServiceAccountQueryKeys } from "./platform-service-account-query-keys";
import {
  parsePlatformServiceAccountDetailTab,
  parsePlatformServiceAccountGatewaysPaging,
  writePlatformServiceAccountDetailTab,
  writePlatformServiceAccountGatewaysPaging,
  type PlatformServiceAccountDetailTab,
} from "./platform-service-account-url-state";

const collectionHeading = "Collection page";
const { enable, operations } = vi.hoisted(() => ({
  enable: vi.fn(),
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
vi.mock("./platform-service-account-dialogs", () => ({
  PlatformServiceAccountDialogs: ({
    request,
  }: {
    request: { kind: string } | undefined;
  }) => {
    const text = request ? `dialog:${request.kind}` : "";
    return request ? <div role="dialog">{text}</div> : null;
  },
  useEnablePlatformServiceAccount: () => ({ enable, isPending: false }),
}));

function account(
  overrides: Partial<PlatformServiceAccountDetail> = {},
): PlatformServiceAccountDetail {
  return {
    clientId: "psa-fleet-bot",
    connection: {
      accessTokenLifetimeSeconds: 300,
      clientId: "psa-fleet-bot",
      issuer: "https://sso.example.com/realms/hypershell",
      managementScope: "hypershell-api-access",
      tokenEndpoint:
        "https://sso.example.com/realms/hypershell/protocol/openid-connect/token",
    },
    createdAt: "2026-11-02T10:00:00Z",
    createdByUserId: "user-ada",
    federatedCredentials: [],
    id: "psa-1",
    name: "fleet-bot",
    owners: [],
    secretGeneratedAt: "2026-11-02T10:00:05Z",
    status: "ready",
    subject: "service-account-psa-fleet-bot",
    updatedAt: "2026-11-02T10:00:05Z",
    ...overrides,
  };
}

function owner(
  username: string,
  name: string,
  createdAt = "2026-11-03T09:00:00Z",
): PlatformServiceAccountOwner {
  return { createdAt, name, userId: `id-${username}`, username };
}

function gateway(
  index: number,
  overrides: Partial<PlatformServiceAccountGateway> = {},
): PlatformServiceAccountGateway {
  return {
    id: `gw-id-${String(index)}`,
    name: `gw-${String(index).padStart(3, "0")}`,
    role: "user",
    soleOwner: false,
    ...overrides,
  };
}

function gatewayPage(
  items: readonly PlatformServiceAccountGateway[],
  total = items.length,
  hiddenCount = 0,
) {
  return { hiddenCount, items, page: 1, size: 20, total };
}

/** Keeps the tab and the Gateways tab paging in the URL, as the route does. */
function Harness({ isPlatformAdmin }: { isPlatformAdmin: boolean }) {
  const [searchParams, setSearchParams] = useSearchParams();
  return (
    <PlatformServiceAccountDetailPage
      accountId="psa-1"
      collectionHref="/platform-service-accounts"
      currentUser={{ isPlatformAdmin, username: "alovelace" }}
      gatewayHref={(gatewayId) => `/gateways/${gatewayId}`}
      gatewaysPaging={parsePlatformServiceAccountGatewaysPaging(searchParams)}
      onGatewaysPagingChange={(next, reason) => {
        setSearchParams(
          (previous) =>
            writePlatformServiceAccountGatewaysPaging(previous, next),
          urlStateNavigateOptions(reason),
        );
      }}
      onTabChange={(tab) => {
        setSearchParams(
          (previous) => writePlatformServiceAccountDetailTab(previous, tab),
          urlStateNavigateOptions("tab"),
        );
      }}
      tab={parsePlatformServiceAccountDetailTab(searchParams)}
    />
  );
}

function renderPage(
  tab: PlatformServiceAccountDetailTab = "details",
  { isPlatformAdmin = false, search = "" } = {},
) {
  const query = writePlatformServiceAccountDetailTab(
    new URLSearchParams(search),
    tab,
  ).toString();
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: <Harness isPlatformAdmin={isPlatformAdmin} />,
        path: "/platform-service-accounts/:accountId",
      },
      {
        element: <h1>{collectionHeading}</h1>,
        path: "/platform-service-accounts",
      },
    ],
    {
      initialEntries: [
        `/platform-service-accounts/psa-1${query === "" ? "" : `?${query}`}`,
      ],
    },
  );
  render(
    <IntlProvider locale="en" messages={englishMessages} timeZone="UTC">
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { queryClient, router };
}

/** The search parameters of the current location, in any order. */
function searchOf(router: ReturnType<typeof renderPage>["router"]) {
  return Object.fromEntries(new URLSearchParams(router.state.location.search));
}

/**
 * Types into the Add owner typeahead and picks Dana Diaz. The directory search
 * is debounced by 250 ms and then fetched, so wait past the default timeout.
 * The option is found by role, which skips content the open modal hides from
 * assistive technologies (aria-hidden), so it must be reachable
 * (WEB-PSA-23.03).
 */
async function chooseDirectoryPerson(modal: HTMLElement) {
  await userEvent.type(
    within(modal).getByRole("combobox", { name: "Person" }),
    "da",
  );
  await waitFor(
    () => {
      expect(
        operations.searchPlatformServiceAccountOwnerDirectory,
      ).toHaveBeenCalledWith("psa-1", "da", expect.any(AbortSignal));
    },
    { timeout: 3000 },
  );
  await userEvent.click(
    await screen.findByRole(
      "option",
      { name: /Dana Diaz/u },
      { timeout: 3000 },
    ),
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  operations.getPlatformServiceAccount.mockResolvedValue(account());
  operations.listPlatformServiceAccountOwners.mockResolvedValue([
    owner("alovelace", "Ada Lovelace"),
    owner("lokafor", "Lee Okafor"),
  ]);
  operations.listPlatformServiceAccountGateways.mockResolvedValue(
    gatewayPage([]),
  );
  operations.searchPlatformServiceAccountOwnerDirectory.mockResolvedValue([]);
  operations.getPlatformServiceAccountRepositoryLinkContext.mockRejectedValue(
    new PlatformServiceAccountOperationError("not-found", { statusCode: 404 }),
  );
});

describe("PlatformServiceAccountDetailPage", () => {
  // Verifies: WEB-PSA-16, WEB-PSA-17.01
  it("shows the header and connection values without a secret", async () => {
    renderPage();
    expect(
      await screen.findByRole("heading", { level: 1, name: "fleet-bot" }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "Platform service account. It belongs to the platform, not to one gateway.",
      ),
    ).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Details" })).toBeTruthy();
    expect(screen.getByLabelText("Copy client ID")).toBeTruthy();
    expect(screen.getByText("hypershell-api-access")).toBeTruthy();
    expect(screen.getByText("5 minutes (300 seconds)")).toBeTruthy();
    expect(screen.getByLabelText("Copy hsctl login command")).toBeTruthy();
    expect(document.body.textContent).not.toMatch(/secret-value/u);
    expect(operations.listPlatformServiceAccountOwners).not.toHaveBeenCalled();
    expect(
      operations.listPlatformServiceAccountGateways,
    ).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-16, WEB-I18N-01.01
  it("shows the created and secret generated times with their time zone", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      account({
        createdAt: "2026-10-05T21:35:00Z",
        secretGeneratedAt: "2026-10-06T08:05:00Z",
      }),
    );
    renderPage();
    // Intl may separate the time and the day period with a narrow space.
    expect(
      await screen.findByText(/^Oct 5, 2026, 9:35\sPM UTC$/u),
    ).toBeTruthy();
    expect(screen.getByText(/^Oct 6, 2026, 8:05\sAM UTC$/u)).toBeTruthy();
  });

  // Verifies: WEB-PSA-16, WEB-I18N-01.02
  it("shows Unknown for an invalid created time", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      account({ createdAt: "not-a-date" }),
    );
    renderPage();
    await screen.findByRole("heading", { level: 1, name: "fleet-bot" });
    const created = screen.getByText("Created").closest("div");
    expect(created).not.toBeNull();
    expect(within(created as HTMLElement).getByText("Unknown")).toBeTruthy();
    expect(screen.queryByText("not-a-date")).toBeNull();
  });

  // Verifies: WEB-PSA-11, WEB-PSA-17
  it("builds the login command with a quoted client ID and a fixed file", () => {
    expect(
      buildPlatformServiceAccountLoginCommand(
        "https://api.example.com",
        "psa-fleet-bot",
      ),
    ).toBe(
      "hsctl login --url https://api.example.com --client-id psa-fleet-bot --client-secret-file ./client-secret",
    );
    expect(buildPlatformServiceAccountLoginCommand("URL", "psa bot's id")).toBe(
      `hsctl login --url URL --client-id 'psa bot'"'"'s id' --client-secret-file ./client-secret`,
    );
  });

  // Verifies: WEB-PSA-16
  it("shows the loading state while the account loads", () => {
    operations.getPlatformServiceAccount.mockReturnValue(
      new Promise(() => undefined),
    );
    renderPage();
    expect(
      screen.getByRole("progressbar", {
        name: "Loading platform service account",
      }),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-16.02
  it("shows the not found state with a link to the collection", async () => {
    operations.getPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("not-found", {
        statusCode: 404,
      }),
    );
    renderPage();
    expect(
      await screen.findByRole("heading", {
        name: "Platform service account not found",
      }),
    ).toBeTruthy();
    const link = screen.getByRole("link", {
      name: "Go to platform service accounts",
    });
    expect(link.getAttribute("href")).toBe("/platform-service-accounts");
  });

  // Verifies: WEB-PSA-16
  it("shows a load error with retry", async () => {
    const failure = new PlatformServiceAccountOperationError("unknown", {
      statusCode: 500,
    });
    operations.getPlatformServiceAccount
      .mockRejectedValueOnce(failure)
      .mockRejectedValueOnce(failure);
    renderPage();
    // The query retries once on its own (WEB-PSA-21) before it shows the error.
    await userEvent.click(
      await screen.findByRole("button", { name: "Retry" }, { timeout: 3000 }),
    );
    expect(
      await screen.findByRole("heading", { level: 1, name: "fleet-bot" }),
    ).toBeTruthy();
    expect(operations.getPlatformServiceAccount).toHaveBeenCalledTimes(3);
  });

  // Verifies: WEB-PSA-16
  it("shows the denied state without retry on 403", async () => {
    operations.getPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("denied", { statusCode: 403 }),
    );
    renderPage();
    expect(
      await screen.findByRole("heading", {
        name: "You can't view this platform service account",
      }),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(operations.getPlatformServiceAccount).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-PSA-16.03, WEB-PSA-11
  it("keeps the open dialog and warns when a refetch fails", async () => {
    const { queryClient } = renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for fleet-bot" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: "Regenerate secret" }),
    );
    expect(screen.getByRole("dialog").textContent).toBe("dialog:regenerate");
    operations.getPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    await queryClient.refetchQueries();
    expect(
      await screen.findByText(
        "Couldn't refresh the platform service account",
        undefined,
        { timeout: 3000 },
      ),
    ).toBeTruthy();
    expect(screen.getByRole("dialog").textContent).toBe("dialog:regenerate");
    expect(
      screen.getByRole("heading", { level: 1, name: "fleet-bot" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-16.04
  it("stops polling and disables the actions when the account is gone", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      account({ status: "deleting" }),
    );
    const { queryClient } = renderPage();
    const actions = await screen.findByRole("button", {
      name: "Actions for fleet-bot",
    });
    expect(actions.hasAttribute("disabled")).toBe(false);
    const pollInterval = () => {
      const query = queryClient
        .getQueryCache()
        .find({ queryKey: platformServiceAccountQueryKeys.detail("psa-1") });
      const interval = query?.observers[0]?.options.refetchInterval;
      return typeof interval === "function" && query
        ? interval(query)
        : interval;
    };
    expect(pollInterval()).toBe(5000);
    operations.getPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("not-found", {
        statusCode: 404,
      }),
    );

    await queryClient.refetchQueries();

    expect(
      await screen.findByText("Platform service account not found"),
    ).toBeTruthy();
    expect(pollInterval()).toBe(false);
    await waitFor(() => {
      expect(
        screen
          .getByRole("button", { name: "Actions for fleet-bot" })
          .hasAttribute("disabled"),
      ).toBe(true);
    });
  });

  // Verifies: WEB-PSA-16.01
  it("offers Enable in the disabled alert", async () => {
    const disabled = account({
      disabledAt: "2026-11-05T00:00:00Z",
      status: "disabled",
    });
    operations.getPlatformServiceAccount.mockResolvedValue(disabled);
    renderPage();
    expect(await screen.findByText("fleet-bot is disabled")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Enable" }));
    expect(enable).toHaveBeenCalledWith(disabled);
  });

  // Verifies: WEB-PSA-16, WEB-PSA-17.02
  it("explains provisioning and hides the login command", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      account({ secretGeneratedAt: undefined, status: "provisioning" }),
    );
    renderPage();
    expect(await screen.findByText("Setting up fleet-bot")).toBeTruthy();
    expect(
      screen.getAllByText("Available when provisioning finishes"),
    ).toHaveLength(2);
    expect(screen.queryByLabelText("Copy hsctl login command")).toBeNull();
    expect(operations.getPlatformServiceAccount).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-PSA-07.01, WEB-PSA-16
  it("explains a pending disable and a pending enable", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      account({ disabledAt: "2026-11-05T00:00:00Z", status: "degraded" }),
    );
    renderPage();
    expect(await screen.findByText("A disable is being applied")).toBeTruthy();
    expect(screen.getAllByText("Applying change").length).toBeGreaterThan(0);
  });

  it("explains a pending enable", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      account({ status: "degraded" }),
    );
    renderPage();
    expect(await screen.findByText("An enable is being applied")).toBeTruthy();
  });

  // Verifies: WEB-PSA-08
  it("opens dialogs from the Actions menu", async () => {
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for fleet-bot" }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    expect(screen.getByRole("dialog").textContent).toBe("dialog:delete");
  });

  // Verifies: WEB-PSA-02.03, WEB-PSA-18.01
  it("selects the Owners tab and marks the user's own row", async () => {
    renderPage("owners");
    const table = await screen.findByRole("grid", {
      name: "Owners of fleet-bot",
    });
    expect(within(table).getByText("Ada Lovelace (you)")).toBeTruthy();
    expect(within(table).getByText("lokafor")).toBeTruthy();
    expect(
      operations.listPlatformServiceAccountGateways,
    ).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-18.01
  it("sorts the owners in the browser by Name, User ID, and Added", async () => {
    operations.listPlatformServiceAccountOwners.mockResolvedValue([
      owner("zed", "Ada Zed", "2026-11-05T09:00:00Z"),
      owner("amy", "Cy Amy", "2026-11-01T09:00:00Z"),
      owner("bo", "Bo Bo", "2026-11-03T09:00:00Z"),
    ]);
    const { router } = renderPage("owners");
    const table = await screen.findByRole("grid", {
      name: "Owners of fleet-bot",
    });
    // The User ID cells, in row order.
    const userIds = () =>
      within(table)
        .getAllByText(/^(?:amy|bo|zed)$/u)
        .map((cell) => cell.textContent);
    expect(userIds()).toEqual(["zed", "bo", "amy"]);
    const search = searchOf(router);

    const sortBy = async (column: string) => {
      await userEvent.click(
        within(table).getByRole("button", { name: column }),
      );
    };
    await sortBy("User ID");
    expect(userIds()).toEqual(["amy", "bo", "zed"]);
    await sortBy("User ID");
    expect(userIds()).toEqual(["zed", "bo", "amy"]);
    await sortBy("Added");
    expect(userIds()).toEqual(["amy", "bo", "zed"]);
    // The sort stays in local state, not in the URL.
    expect(searchOf(router)).toEqual(search);
    // The bounded list has no pagination and no search.
    expect(
      screen.queryByRole("navigation", { name: /pagination/u }),
    ).toBeNull();
    expect(screen.queryByRole("searchbox")).toBeNull();
  });

  // Verifies: WEB-PSA-18, WEB-I18N-01.02
  it("shows the Added date, or Unknown for an invalid date", async () => {
    operations.listPlatformServiceAccountOwners.mockResolvedValue([
      owner("alovelace", "Ada Lovelace"),
      owner("lokafor", "Lee Okafor", "not-a-date"),
    ]);
    renderPage("owners");
    const table = await screen.findByRole("grid", {
      name: "Owners of fleet-bot",
    });
    const ada = within(
      within(table)
        .getByText("Ada Lovelace (you)")
        .closest("tr") as HTMLElement,
    );
    expect(ada.getByText("Nov 3, 2026")).toBeTruthy();
    const lee = within(
      within(table).getByText("lokafor").closest("tr") as HTMLElement,
    );
    expect(lee.getByText("Unknown")).toBeTruthy();
    expect(within(table).queryByText("not-a-date")).toBeNull();
  });

  // Verifies: WEB-PSA-18.02
  it("explains the last owner and disables Remove owner", async () => {
    operations.listPlatformServiceAccountOwners.mockResolvedValue([
      owner("lokafor", "Lee Okafor"),
    ]);
    renderPage("owners");
    expect(
      await screen.findByText("Lee Okafor is the only owner"),
    ).toBeTruthy();
    await userEvent.click(
      screen.getByRole("button", { name: "Actions for Lee Okafor" }),
    );
    const item = screen.getByRole("menuitem", { name: /Remove owner/u });
    expect(item.getAttribute("aria-disabled")).toBe("true");
    expect(
      screen.getByText("An account must keep at least one owner."),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-18.03
  it("disables Add owner at the owner maximum", async () => {
    operations.listPlatformServiceAccountOwners.mockResolvedValue(
      Array.from({ length: 20 }, (_, index) =>
        owner(`user${String(index)}`, `User ${String(index)}`),
      ),
    );
    renderPage("owners");
    const add = await screen.findByRole("button", { name: "Add owner" });
    expect(add.getAttribute("aria-disabled")).toBe("true");
    expect(
      screen.getByText("An account can have at most 20 owners."),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-19.01, WEB-PSA-21.01, WEB-PSA-23.03
  it("adds an owner by username and refreshes the owners", async () => {
    operations.searchPlatformServiceAccountOwnerDirectory.mockResolvedValue([
      { name: "Dana Diaz", username: "dana" },
    ]);
    operations.addPlatformServiceAccountOwner.mockResolvedValue({
      outcome: "added",
      owner: owner("dana", "Dana Diaz"),
    });
    renderPage("owners");
    await userEvent.click(
      await screen.findByRole("button", { name: "Add owner" }),
    );
    const modal = screen.getByRole("dialog");
    await chooseDirectoryPerson(modal);
    operations.listPlatformServiceAccountOwners.mockResolvedValue([
      owner("alovelace", "Ada Lovelace"),
      owner("dana", "Dana Diaz"),
      owner("lokafor", "Lee Okafor"),
    ]);
    await userEvent.click(
      within(modal).getByRole("button", { name: "Add owner" }),
    );
    expect(operations.addPlatformServiceAccountOwner).toHaveBeenCalledWith(
      "psa-1",
      "dana",
    );
    const table = screen.getByRole("grid", { name: "Owners of fleet-bot" });
    expect(await within(table).findByText("dana")).toBeTruthy();
    expect(
      operations.searchPlatformServiceAccountOwnerDirectory,
    ).toHaveBeenCalledWith("psa-1", "da", expect.any(AbortSignal));
  });

  // Verifies: WEB-PSA-19.05
  it("says that an owner is missing while Add owner is disabled", async () => {
    operations.searchPlatformServiceAccountOwnerDirectory.mockResolvedValue([
      { name: "Dana Diaz", username: "dana" },
    ]);
    renderPage("owners");
    await userEvent.click(
      await screen.findByRole("button", { name: "Add owner" }),
    );
    const modal = screen.getByRole("dialog");
    const picker = within(modal).getByRole("combobox", { name: "Person" });
    const submit = within(modal).getByRole("button", { name: "Add owner" });
    const ownersHelp = /Owners can edit the account/u;
    expect(submit.hasAttribute("disabled")).toBe(true);
    expect(within(modal).getByText("Select an owner.")).toBeTruthy();
    expect(within(modal).getByText(ownersHelp)).toBeTruthy();
    const describedBy = picker.getAttribute("aria-describedby") ?? "";
    expect(document.getElementById(describedBy)?.textContent).toContain(
      "Select an owner.",
    );

    await chooseDirectoryPerson(modal);
    expect(within(modal).queryByText("Select an owner.")).toBeNull();
    // The helper text about what owners can do stays.
    expect(within(modal).getByText(ownersHelp)).toBeTruthy();
    expect(submit.hasAttribute("disabled")).toBe(false);
    expect(operations.addPlatformServiceAccountOwner).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-23.04, WEB-UIEX-09.02, WEB-UIEX-09.03
  it("chooses an owner with the keyboard without submitting the modal", async () => {
    const user1 = userEvent.setup();
    operations.searchPlatformServiceAccountOwnerDirectory.mockResolvedValue([
      { name: "Dana Diaz", username: "dana" },
      { name: "Dan Ortiz", username: "dortiz" },
    ]);
    renderPage("owners");
    await user1.click(await screen.findByRole("button", { name: "Add owner" }));
    const modal = screen.getByRole("dialog");
    const picker = within(modal).getByRole("combobox", { name: "Person" });
    await user1.type(picker, "da");
    await waitFor(
      () => {
        expect(
          operations.searchPlatformServiceAccountOwnerDirectory,
        ).toHaveBeenCalledWith("psa-1", "da", expect.any(AbortSignal));
      },
      { timeout: 3000 },
    );
    const dana = await screen.findByRole(
      "option",
      { name: /Dana Diaz/u },
      { timeout: 3000 },
    );
    const dan = screen.getByRole("option", { name: /Dan Ortiz/u });
    expect(dana.closest('[aria-hidden="true"]')).toBeNull();
    const submit = within(modal).getByRole("button", { name: "Add owner" });
    expect(submit.hasAttribute("disabled")).toBe(true);

    // Enter with no focused option selects nothing and submits nothing.
    await user1.keyboard("{Enter}");
    expect(picker.getAttribute("aria-activedescendant")).toBeNull();
    expect(submit.hasAttribute("disabled")).toBe(true);

    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).toBe(dana.id);
    expect(dana.textContent).toContain("dana");
    // Focus wraps at each end.
    await user1.keyboard("{ArrowUp}");
    expect(picker.getAttribute("aria-activedescendant")).toBe(dan.id);
    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).toBe(dana.id);
    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).toBe(dan.id);
    await user1.keyboard("{Enter}");

    expect((picker as HTMLInputElement).value).toBe("Dan Ortiz");
    expect(picker.getAttribute("aria-expanded")).toBe("false");
    expect(document.activeElement).toBe(picker);
    expect(submit.hasAttribute("disabled")).toBe(false);
    expect(operations.addPlatformServiceAccountOwner).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBe(modal);

    // The first Escape closes the menu, the second closes the modal.
    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-expanded")).toBe("true");
    await user1.keyboard("{Escape}");
    expect(picker.getAttribute("aria-expanded")).toBe("false");
    expect((picker as HTMLInputElement).value).toBe("Dan Ortiz");
    expect(screen.getByRole("dialog")).toBe(modal);
    await user1.keyboard("{Escape}");
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
    });
    expect(operations.addPlatformServiceAccountOwner).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UIEX-09.05
  it("skips the loading option and does not submit on Enter", async () => {
    const user1 = userEvent.setup();
    operations.searchPlatformServiceAccountOwnerDirectory.mockReturnValue(
      new Promise(() => undefined),
    );
    renderPage("owners");
    await user1.click(await screen.findByRole("button", { name: "Add owner" }));
    const modal = screen.getByRole("dialog");
    const picker = within(modal).getByRole("combobox", { name: "Person" });
    await user1.type(picker, "da");
    await waitFor(
      () => {
        expect(
          operations.searchPlatformServiceAccountOwnerDirectory,
        ).toHaveBeenCalledWith("psa-1", "da", expect.any(AbortSignal));
      },
      { timeout: 3000 },
    );
    expect(picker.getAttribute("aria-expanded")).toBe("true");

    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).toBeNull();
    await user1.keyboard("{Enter}");
    expect(picker.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByRole("dialog")).toBe(modal);
    expect(operations.addPlatformServiceAccountOwner).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UIEX-09.06
  it("closes the owner menu with Tab and moves to the next control", async () => {
    const user1 = userEvent.setup();
    operations.searchPlatformServiceAccountOwnerDirectory.mockResolvedValue([
      { name: "Dana Diaz", username: "dana" },
    ]);
    renderPage("owners");
    await user1.click(await screen.findByRole("button", { name: "Add owner" }));
    const modal = screen.getByRole("dialog");
    const picker = within(modal).getByRole("combobox", { name: "Person" });
    await user1.type(picker, "da");
    await waitFor(
      () => {
        expect(
          operations.searchPlatformServiceAccountOwnerDirectory,
        ).toHaveBeenCalledWith("psa-1", "da", expect.any(AbortSignal));
      },
      { timeout: 3000 },
    );
    await screen.findByRole(
      "option",
      { name: /Dana Diaz/u },
      { timeout: 3000 },
    );
    const submit = within(modal).getByRole("button", { name: "Add owner" });
    await user1.keyboard("{ArrowDown}");
    expect(picker.getAttribute("aria-activedescendant")).not.toBeNull();

    await user1.keyboard("{Tab}");
    expect(picker.getAttribute("aria-expanded")).toBe("false");
    expect(picker.getAttribute("aria-activedescendant")).toBeNull();
    expect((picker as HTMLInputElement).value).toBe("da");
    expect(submit.hasAttribute("disabled")).toBe(true);
    // Focus moves on to a control in the modal, not into the menu.
    expect(document.activeElement).not.toBe(picker);
    expect(modal.contains(document.activeElement)).toBe(true);
    expect(screen.getByRole("dialog")).toBe(modal);
    expect(operations.addPlatformServiceAccountOwner).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-19
  it.each([
    [
      new PlatformServiceAccountOperationError("conflicted", {
        code: "service_account_owner_limit",
        statusCode: 409,
      }),
      "An account can have at most 20 owners.",
    ],
    [
      new PlatformServiceAccountOperationError("not-found", {
        code: "user_not_found",
        statusCode: 404,
      }),
      "The person must exist in the directory.",
    ],
    [
      new PlatformServiceAccountOperationError("not-found", {
        statusCode: 404,
      }),
      "This platform service account no longer exists. It may have been deleted.",
    ],
  ])("keeps the Add owner modal open on %s", async (error, message) => {
    operations.searchPlatformServiceAccountOwnerDirectory.mockResolvedValue([
      { name: "Dana Diaz", username: "dana" },
    ]);
    operations.addPlatformServiceAccountOwner.mockRejectedValue(error);
    renderPage("owners");
    await userEvent.click(
      await screen.findByRole("button", { name: "Add owner" }),
    );
    const modal = screen.getByRole("dialog");
    await chooseDirectoryPerson(modal);
    await userEvent.click(
      within(modal).getByRole("button", { name: "Add owner" }),
    );
    expect(await within(modal).findByText(message)).toBeTruthy();
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  // Verifies: WEB-PSA-19.04
  it("refreshes the owners and the account after a remove owner 404", async () => {
    operations.removePlatformServiceAccountOwner.mockRejectedValue(
      new PlatformServiceAccountOperationError("not-found", {
        statusCode: 404,
      }),
    );
    renderPage("owners");
    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for Lee Okafor" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: "Remove owner" }),
    );
    expect(
      screen.getByRole("button", {
        hidden: true,
        name: "Actions for Lee Okafor",
      }),
    ).toBeTruthy();
    const ownerReads =
      operations.listPlatformServiceAccountOwners.mock.calls.length;
    const accountReads = operations.getPlatformServiceAccount.mock.calls.length;
    // Another session already removed Lee Okafor.
    operations.listPlatformServiceAccountOwners.mockResolvedValue([
      owner("alovelace", "Ada Lovelace"),
    ]);

    await userEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Remove owner",
      }),
    );

    await waitFor(() => {
      expect(
        operations.listPlatformServiceAccountOwners.mock.calls.length,
      ).toBeGreaterThan(ownerReads);
    });
    expect(
      operations.getPlatformServiceAccount.mock.calls.length,
    ).toBeGreaterThan(accountReads);
    // The modal hides the page from the accessibility tree, so include
    // hidden elements to see the Owners table behind it.
    await waitFor(() => {
      expect(
        screen.queryByRole("button", {
          hidden: true,
          name: "Actions for Lee Okafor",
        }),
      ).toBeNull();
    });
  });

  // Verifies: WEB-PSA-19.02
  it("warns on self-removal and returns to the collection", async () => {
    operations.removePlatformServiceAccountOwner.mockResolvedValue(undefined);
    const { router } = renderPage("owners");
    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for Ada Lovelace" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: "Remove owner" }),
    );
    const modal = screen.getByRole("dialog");
    expect(modal.querySelector(".pf-v6-c-modal-box__title-icon")).toBeNull();
    expect(
      within(modal).getByRole("button", { name: "Remove owner" }).className,
    ).toContain("pf-m-primary");
    expect(
      within(modal).getByText(/You are removing your own ability to manage/u),
    ).toBeTruthy();
    expect(
      within(modal).getByText(
        "fleet-bot will no longer appear in your list of platform service accounts.",
      ),
    ).toBeTruthy();
    await userEvent.click(
      within(modal).getByRole("button", { name: "Remove owner" }),
    );
    expect(
      await screen.findByRole("heading", { name: "Collection page" }),
    ).toBeTruthy();
    expect(operations.removePlatformServiceAccountOwner).toHaveBeenCalledWith(
      "psa-1",
      "id-alovelace",
    );
    expect(router.state.location.state).toEqual({
      platformServiceAccountToast: {
        title: "You are no longer an owner of fleet-bot",
        variant: "success",
      },
    });
  });

  // Verifies: WEB-PSA-19.02, WEB-PSA-21
  it("returns to the collection when the account is gone after self-removal", async () => {
    const gone = new PlatformServiceAccountOperationError("not-found", {
      statusCode: 404,
    });
    operations.removePlatformServiceAccountOwner.mockImplementation(() => {
      operations.listPlatformServiceAccountOwners.mockRejectedValue(gone);
      operations.getPlatformServiceAccount.mockRejectedValue(gone);
      return Promise.resolve(undefined);
    });
    const { router } = renderPage("owners");
    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for Ada Lovelace" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: "Remove owner" }),
    );
    const modal = screen.getByRole("dialog");
    await userEvent.click(
      within(modal).getByRole("button", { name: "Remove owner" }),
    );
    expect(
      await screen.findByRole("heading", { name: "Collection page" }),
    ).toBeTruthy();
    expect(router.state.location.pathname).toBe("/platform-service-accounts");
    expect(router.state.location.state).toEqual({
      platformServiceAccountToast: {
        title: "You are no longer an owner of fleet-bot",
        variant: "success",
      },
    });
    expect(operations.listPlatformServiceAccountOwners).toHaveBeenCalledTimes(
      1,
    );
    expect(operations.getPlatformServiceAccount).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-PSA-20.01, WEB-PSA-20.02
  it("shows gateways, the hidden count, and the sole owner notice", async () => {
    operations.listPlatformServiceAccountGateways.mockImplementation(
      (_id: string, request: PlatformServiceAccountGatewayListRequest) =>
        Promise.resolve(
          request.soleOwner
            ? gatewayPage(
                [gateway(1, { role: "owner", soleOwner: true })],
                1,
                1,
              )
            : gatewayPage(
                [
                  gateway(1, {
                    name: "gw-ci",
                    role: "owner",
                    soleOwner: true,
                  }),
                  gateway(2, { role: "owner" }),
                  gateway(3, { role: "admin" }),
                  gateway(4),
                ],
                4,
                2,
              ),
        ),
    );
    renderPage("gateways");
    const table = await screen.findByRole("grid", {
      name: "Gateways of fleet-bot",
    });
    const ci = within(table).getByRole("link", { name: "gw-ci" });
    expect(ci.getAttribute("href")).toBe("/gateways/gw-id-1");
    expect(within(table).getByText("Only owner")).toBeTruthy();
    expect(within(table).getByText("Shared with other owners")).toBeTruthy();
    expect(within(table).getAllByText("Not an owner")).toHaveLength(2);
    expect(
      screen.getByText(
        /This account also has access to 2 other gateways that you can't view\./u,
      ),
    ).toBeTruthy();
    expect(
      await screen.findByText("fleet-bot is the only owner of 2 gateways"),
    ).toBeTruthy();
    expect(
      screen.getByText("You can't view 1 of these gateways."),
    ).toBeTruthy();
    expect(operations.listPlatformServiceAccountOwners).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-20.06, WEB-PSA-02.05
  it("moves a Gateways page after the last page to the last page", async () => {
    let total = 45;
    operations.listPlatformServiceAccountGateways.mockImplementation(
      (_id: string, request: PlatformServiceAccountGatewayListRequest) => {
        if (request.soleOwner) {
          return Promise.resolve(gatewayPage([], 0, 0));
        }
        const start = (request.page - 1) * request.size;
        const count = Math.max(0, Math.min(request.size, total - start));
        return Promise.resolve({
          hiddenCount: 0,
          items: Array.from({ length: count }, (_, index) =>
            gateway(start + index + 1),
          ),
          page: request.page,
          size: request.size,
          total,
        });
      },
    );
    const { router } = renderPage("gateways");
    await screen.findByRole("grid", { name: "Gateways of fleet-bot" });
    for (const expected of ["gw-021", "gw-041"]) {
      await userEvent.click(
        screen.getAllByRole("button", {
          name: "Go to next page",
        })[0] as Element,
      );
      expect(await screen.findByRole("link", { name: expected })).toBeTruthy();
    }
    // A page change adds a history entry and keeps the page in the URL.
    expect(router.state.historyAction).toBe("PUSH");
    expect(searchOf(router)).toEqual({ "gateways-page": "3", tab: "gateways" });
    // Roles were removed meanwhile: only 40 gateways remain.
    total = 40;

    await userEvent.click(
      screen.getByRole("button", { name: "Refresh gateways" }),
    );

    // Page 3 is now past the end, so the tab shows page 2 (here from the
    // cache) instead of an empty table body.
    expect(await screen.findByRole("link", { name: "gw-040" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "gw-041" })).toBeNull();
    const pages = operations.listPlatformServiceAccountGateways.mock.calls
      .map((call) => call[1] as PlatformServiceAccountGatewayListRequest)
      .filter((request) => request.soleOwner !== true)
      .map((request) => request.page);
    expect(pages.at(-1)).toBe(3);
    // The correction replaces the history entry of the page past the end.
    await waitFor(() => {
      expect(searchOf(router)).toEqual({
        "gateways-page": "2",
        tab: "gateways",
      });
    });
    expect(router.state.historyAction).toBe("REPLACE");
  });

  // Verifies: WEB-PSA-02.05, WEB-PSA-20
  it("opens the Gateways page and size from the URL and goes Back", async () => {
    operations.listPlatformServiceAccountGateways.mockImplementation(
      (_id: string, request: PlatformServiceAccountGatewayListRequest) => {
        if (request.soleOwner) {
          return Promise.resolve(gatewayPage([], 0, 0));
        }
        const start = (request.page - 1) * request.size;
        const count = Math.max(0, Math.min(request.size, 45 - start));
        return Promise.resolve({
          hiddenCount: 0,
          items: Array.from({ length: count }, (_, index) =>
            gateway(start + index + 1),
          ),
          page: request.page,
          size: request.size,
          total: 45,
        });
      },
    );
    const { router } = renderPage("gateways", {
      search: "gateways-page=2&gateways-size=10",
    });
    expect(await screen.findByRole("link", { name: "gw-011" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "gw-021" })).toBeNull();
    expect(operations.listPlatformServiceAccountGateways).toHaveBeenCalledWith(
      "psa-1",
      { page: 2, size: 10 },
      expect.anything(),
    );
    expect(
      screen.getByRole("navigation", {
        name: "Gateways of fleet-bot top pagination",
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("navigation", {
        name: "Gateways of fleet-bot bottom pagination",
      }),
    ).toBeTruthy();
    // No column of the API-ordered list is sortable.
    expect(screen.queryByRole("button", { name: "Gateway" })).toBeNull();

    await userEvent.click(
      screen.getAllByRole("button", { name: "Go to next page" })[0] as Element,
    );
    expect(await screen.findByRole("link", { name: "gw-021" })).toBeTruthy();
    expect(router.state.historyAction).toBe("PUSH");
    expect(searchOf(router)).toEqual({
      "gateways-page": "3",
      "gateways-size": "10",
      tab: "gateways",
    });

    await act(async () => {
      await router.navigate(-1);
    });
    expect(await screen.findByRole("link", { name: "gw-011" })).toBeTruthy();
    expect(searchOf(router)).toEqual({
      "gateways-page": "2",
      "gateways-size": "10",
      tab: "gateways",
    });
  });

  // Verifies: WEB-PSA-02.05
  it("reads an invalid Gateways page size as the default", async () => {
    operations.listPlatformServiceAccountGateways.mockResolvedValue(
      gatewayPage([gateway(1)]),
    );
    renderPage("gateways", { search: "gateways-size=7&gateways-page=0" });
    await screen.findByRole("grid", { name: "Gateways of fleet-bot" });
    expect(operations.listPlatformServiceAccountGateways).toHaveBeenCalledWith(
      "psa-1",
      { page: 1, size: 20 },
      expect.anything(),
    );
  });

  // Verifies: WEB-PSA-20.03
  it("shows the empty state without gateway access", async () => {
    renderPage("gateways");
    expect(await screen.findByText("No gateway access yet")).toBeTruthy();
  });

  // Verifies: WEB-PSA-20.04
  it("shows the hidden count instead of the empty state", async () => {
    operations.listPlatformServiceAccountGateways.mockResolvedValue(
      gatewayPage([], 0, 2),
    );
    renderPage("gateways");
    expect(
      await screen.findByText(
        /This account has access to 2 gateways that you can't view\./u,
      ),
    ).toBeTruthy();
    expect(screen.queryByText("No gateway access yet")).toBeNull();
  });

  // Verifies: WEB-PSA-20.05
  it("warns when the sole-owner check fails", async () => {
    operations.listPlatformServiceAccountGateways.mockImplementation(
      (_id: string, request: PlatformServiceAccountGatewayListRequest) =>
        request.soleOwner
          ? Promise.reject(
              new PlatformServiceAccountOperationError("unavailable", {
                statusCode: 503,
              }),
            )
          : Promise.resolve(gatewayPage([gateway(1)])),
    );
    renderPage("gateways");
    expect(
      await screen.findByText(
        "Couldn't check whether fleet-bot is the only owner of a gateway",
        undefined,
        { timeout: 3000 },
      ),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  // Verifies: WEB-PSA-16.05
  it("spaces each tab panel once below the tab bar", async () => {
    renderPage();
    for (const name of ["Details", "Owners", "Gateways"]) {
      await userEvent.click(await screen.findByRole("tab", { name }));
      // The medium top spacer is on the panel's single root element.
      const content = screen.getByRole("tabpanel").children;
      expect(content).toHaveLength(1);
      expect(content[0]?.classList.contains(detailTabPanelClassName)).toBe(
        true,
      );
    }
  });

  // Verifies: WEB-PSA-02.03
  it("loads tab data only when the tab is selected", async () => {
    const { router } = renderPage();
    await userEvent.click(await screen.findByRole("tab", { name: "Owners" }));
    await screen.findByRole("grid", { name: "Owners of fleet-bot" });
    // A tab change adds a history entry.
    expect(router.state.historyAction).toBe("PUSH");
    expect(searchOf(router)).toEqual({ tab: "owners" });
    expect(operations.listPlatformServiceAccountOwners).toHaveBeenCalledTimes(
      1,
    );
    expect(
      operations.listPlatformServiceAccountGateways,
    ).not.toHaveBeenCalled();
  });
});

describe("PlatformServiceAccountDetailPage high volume", () => {
  // Verifies: WEB-PSA-24.01
  it("cold-loads the Gateways tab of 500 gateways with two bounded requests", async () => {
    const all = Array.from({ length: 500 }, (_, index) =>
      gateway(index, { role: "owner", soleOwner: index % 2 === 0 }),
    );
    operations.listPlatformServiceAccountGateways.mockImplementation(
      (_id: string, request: PlatformServiceAccountGatewayListRequest) => {
        const matching = request.soleOwner
          ? all.filter((item) => item.soleOwner)
          : all;
        const start = (request.page - 1) * request.size;
        return Promise.resolve(
          gatewayPage(
            matching.slice(start, start + request.size),
            matching.length,
          ),
        );
      },
    );
    renderPage("gateways");
    const table = await screen.findByRole("grid", {
      name: "Gateways of fleet-bot",
    });
    await waitFor(() => {
      expect(
        operations.listPlatformServiceAccountGateways,
      ).toHaveBeenCalledTimes(2);
    });
    const requests = operations.listPlatformServiceAccountGateways.mock
      .calls as [string, PlatformServiceAccountGatewayListRequest][];
    expect(requests.map(([, request]) => request)).toEqual(
      expect.arrayContaining([
        { page: 1, size: 20 },
        { page: 1, size: 20, soleOwner: true },
      ]),
    );
    expect(within(table).getAllByRole("row").length - 1).toBeLessThanOrEqual(
      20,
    );
    for (const [accountId, request] of requests) {
      const params = new URLSearchParams({
        page: String(request.page),
        size: String(request.size),
        ...(request.soleOwner ? { sole_owner: "true" } : {}),
      });
      const url = `/api/hypershell/v1/platform_service_accounts/${accountId}/gateways?${params.toString()}`;
      expect(url.length).toBeLessThan(2048);
    }
  });
});

describe("PlatformServiceAccountDetailPage repository-managed accounts", () => {
  const repositoryUrl = "https://github.com/openshift-online/hypershell";
  const repositoryLinkName =
    "Repository openshift-online/hypershell (opens in a new tab)";

  function repositoryAccount(
    overrides: Partial<PlatformServiceAccountDetail> = {},
  ): PlatformServiceAccountDetail {
    return account({
      connection: {},
      federatedCredentials: [
        {
          name: "fullsend-main",
          provider: "github-actions",
          subject: [
            { key: "workflow_ref", value: "acme/app/.github/workflows/ci.yml" },
            { key: "environment", value: "production" },
            { key: "repository", value: "openshift-online/hypershell" },
          ],
        },
        {
          name: "gl-main",
          provider: "gitlab-ci",
          subject: [
            { key: "job_kind", value: "deploy" },
            { key: "ref_protected", value: true },
            { key: "project_path", value: "acme/app" },
          ],
        },
      ],
      name: "fullsend-hosted",
      repositoryId: "repo-1",
      repositoryUrl,
      secretGeneratedAt: undefined,
      ...overrides,
    });
  }

  function subjectLines(credentialName: string): string[] {
    const row = screen.getByText(credentialName).closest("tr");
    expect(row).not.toBeNull();
    return within(row as HTMLElement)
      .getAllByRole("listitem")
      .map((item) => item.textContent);
  }

  // Verifies: WEB-PSA-25.02, WEB-PSA-25.08, WEB-PSA-17
  it("lists federated credentials in place of the Connection section", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(repositoryAccount());
    renderPage();

    expect(
      await screen.findByRole("heading", { name: "Federated credentials" }),
    ).toBeTruthy();
    expect(
      screen.getByText(/from the HyperShell CI token broker/u),
    ).toBeTruthy();
    // The intro names the default events of a GitHub credential.
    expect(
      screen.getByText(
        /no event list accepts only push, scheduled, and manually dispatched runs \(push, schedule, workflow_dispatch\)\. pull_request_target runs never get a token\./u,
      ),
    ).toBeTruthy();
    const table = screen.getByLabelText(
      "Federated credentials of fullsend-hosted",
    );
    expect(within(table).getByText("github-actions")).toBeTruthy();
    // Known keys in the order of PLAT-DATA-25, one per line.
    expect(subjectLines("fullsend-main")).toEqual([
      "Repository: openshift-online/hypershell",
      "Requires environment production",
      "Workflow: acme/app/.github/workflows/ci.yml",
    ]);
    // A boolean is a localized yes or no; an unknown key keeps its name;
    // unset keys get no line.
    expect(subjectLines("gl-main")).toEqual([
      "Project path: acme/app",
      "Protected ref: Yes",
      "job_kind: deploy",
    ]);
    expect(within(table).queryByRole("link")).toBeNull();
    expect(screen.queryByRole("heading", { name: "Connection" })).toBeNull();
    expect(screen.queryByLabelText("Copy client ID")).toBeNull();
    expect(screen.queryByLabelText("Copy hsctl login command")).toBeNull();
    expect(document.body.textContent).not.toMatch(/hsctl login/u);
    expect(screen.getByText("This account has no client secret")).toBeTruthy();
  });

  // Verifies: WEB-PSA-25.10
  it("shows the required environment and the listed events", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      repositoryAccount({
        federatedCredentials: [
          {
            name: "fullsend-main",
            provider: "github-actions",
            subject: [
              {
                key: "events",
                value: [
                  "issues",
                  "push",
                  "schedule",
                  "workflow_dispatch",
                  "workflow_run",
                ],
              },
              { key: "environment", value: "fullsend" },
              { key: "repository", value: "openshift-online/hypershell" },
            ],
          },
        ],
      }),
    );
    renderPage();

    await screen.findByText("fullsend-main");
    // Event names are literal, in API order, after the other known keys.
    expect(subjectLines("fullsend-main")).toEqual([
      "Repository: openshift-online/hypershell",
      "Requires environment fullsend",
      "Events: issues, push, schedule, workflow_dispatch, workflow_run",
    ]);
    const row = screen.getByText("fullsend-main").closest("tr");
    expect(row).not.toBeNull();
    // Neither value can be changed from the console.
    expect(within(row as HTMLElement).queryByRole("textbox")).toBeNull();
    expect(within(row as HTMLElement).queryByRole("button")).toBeNull();
    expect(within(row as HTMLElement).queryByRole("link")).toBeNull();
  });

  // Verifies: WEB-PSA-25
  it("shows a protected ref of false as No", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      repositoryAccount({
        federatedCredentials: [
          {
            name: "gl-any",
            provider: "gitlab-ci",
            subject: [{ key: "ref_protected", value: false }],
          },
        ],
      }),
    );
    renderPage();

    await screen.findByText("gl-any");
    expect(subjectLines("gl-any")).toEqual(["Protected ref: No"]);
  });

  // Verifies: WEB-PSA-25
  it("shows the empty state without federated credentials", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      repositoryAccount({ federatedCredentials: [] }),
    );
    renderPage();

    expect(
      await screen.findByRole("heading", { name: "No federated credentials" }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "No CI run can act as this account until the repository declaration lists a federated credential.",
      ),
    ).toBeTruthy();
    expect(
      screen.queryByLabelText("Federated credentials of fullsend-hosted"),
    ).toBeNull();
  });

  // Verifies: WEB-PSA-25.03, WEB-PSA-18
  it("shows the repository alert and disables owner changes", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(repositoryAccount());
    renderPage("owners");

    expect(
      await screen.findByText("fullsend-hosted is managed by a repository"),
    ).toBeTruthy();
    const link = screen.getByRole("link", { name: repositoryLinkName });
    expect(link.getAttribute("href")).toBe(repositoryUrl);
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(
      screen.getByText(
        "The owners come from the repository declaration and change only there. Owners can disable and enable the account. Owning an account gives no access to its gateways.",
      ),
    ).toBeTruthy();
    const add = await screen.findByRole("button", { name: "Add owner" });
    expect(add.getAttribute("aria-disabled")).toBe("true");
    await userEvent.click(
      screen.getByRole("button", { name: "Actions for Lee Okafor" }),
    );
    const remove = screen.getByRole("menuitem", { name: /Remove owner/u });
    expect(remove.getAttribute("aria-disabled")).toBe("true");
    expect(
      screen.getAllByText(
        "The owners come from the repository declaration. Change them there.",
      ),
    ).toHaveLength(2);
  });

  describe("source file links", () => {
    const sourcePath = ".hypershell/base/platform/fullsend-hosted-psa.yaml";
    const sourceCommitSha = "0123456789abcdef0123456789abcdef01234567";
    const viewName =
      "View file .hypershell/base/platform/fullsend-hosted-psa.yaml in the repository (opens in a new tab)";
    const editName =
      "Edit file .hypershell/base/platform/fullsend-hosted-psa.yaml in the repository (opens in a new tab)";

    function sourceAccount() {
      return repositoryAccount({
        federatedCredentials: [],
        sourceCommitSha,
        sourcePath,
      });
    }

    // Verifies: WEB-PSA-25.11, WEB-UIEX-10.01
    it("links the declaring file in the alert, the Owners tab, and the empty state", async () => {
      operations.getPlatformServiceAccount.mockResolvedValue(sourceAccount());
      operations.getPlatformServiceAccountRepositoryLinkContext.mockResolvedValue(
        {
          forgeDefaultBranch: "main",
          forgeFullName: "openshift-online/hypershell",
          importPath: "",
          importSource: "verified_commit",
          provider: "github",
          url: repositoryUrl,
          verifiedCommitSha: sourceCommitSha,
        },
      );
      renderPage("owners");

      // The repository alert and the Owners tab description.
      expect(await screen.findAllByText(sourcePath)).toHaveLength(2);
      const views = screen.getAllByRole("link", { name: viewName });
      const edits = screen.getAllByRole("link", { name: editName });
      expect(views).toHaveLength(2);
      expect(edits).toHaveLength(2);
      for (const view of views) {
        expect(view.getAttribute("href")).toBe(
          `${repositoryUrl}/blob/${sourceCommitSha}/${sourcePath}`,
        );
        expect(view.getAttribute("target")).toBe("_blank");
        expect(view.getAttribute("rel")).toBe("noopener noreferrer");
      }
      for (const edit of edits) {
        expect(edit.getAttribute("href")).toBe(
          `${repositoryUrl}/edit/main/${sourcePath}`,
        );
      }
      // The disabled Add owner reason stays text without a link.
      const add = await screen.findByRole("button", { name: "Add owner" });
      expect(add.getAttribute("aria-disabled")).toBe("true");
      const reasons = screen.getAllByText(
        "The owners come from the repository declaration. Change them there.",
      );
      for (const reason of reasons) {
        expect(within(reason).queryByRole("link")).toBeNull();
      }

      await userEvent.click(screen.getByRole("tab", { name: "Details" }));
      // The repository alert and the empty Federated credentials section.
      await waitFor(() => {
        expect(screen.getAllByText(sourcePath)).toHaveLength(2);
      });
      expect(screen.getAllByRole("link", { name: viewName })).toHaveLength(2);
      // Every place shares one read of the Repository.
      expect(
        operations.getPlatformServiceAccountRepositoryLinkContext,
      ).toHaveBeenCalledTimes(1);
      expect(
        operations.getPlatformServiceAccountRepositoryLinkContext,
      ).toHaveBeenCalledWith("repo-1", expect.anything());
    });

    // Verifies: WEB-PSA-25.12, WEB-UIEX-10.03
    it("shows no source file without access to the repository", async () => {
      operations.getPlatformServiceAccount.mockResolvedValue(sourceAccount());
      renderPage();

      expect(
        await screen.findByText("fullsend-hosted is managed by a repository"),
      ).toBeTruthy();
      await waitFor(() => {
        expect(
          operations.getPlatformServiceAccountRepositoryLinkContext,
        ).toHaveBeenCalled();
      });
      const link = screen.getByRole("link", { name: repositoryLinkName });
      expect(link.getAttribute("href")).toBe(repositoryUrl);
      expect(screen.queryByText(sourcePath)).toBeNull();
      expect(screen.queryByRole("link", { name: /View file/u })).toBeNull();
      expect(screen.queryByRole("link", { name: /Edit file/u })).toBeNull();
      // A `404` is not retried.
      expect(
        operations.getPlatformServiceAccountRepositoryLinkContext,
      ).toHaveBeenCalledTimes(1);
    });
  });

  // Verifies: WEB-PSA-25.04
  it("says that the repository is unknown without a repository URL", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      repositoryAccount({ repositoryUrl: undefined }),
    );
    renderPage();

    expect(
      await screen.findByText(/but the repository is unknown/u),
    ).toBeTruthy();
    expect(screen.queryByRole("link", { name: /Repository/u })).toBeNull();
  });

  // Verifies: WEB-PSA-25
  it("treats a repository URL that is not HTTP as unknown", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      repositoryAccount({ repositoryUrl: "javascript:alert(1)" }),
    );
    renderPage();

    expect(
      await screen.findByText(/but the repository is unknown/u),
    ).toBeTruthy();
    expect(screen.queryByRole("link", { name: /Repository/u })).toBeNull();
  });

  // Verifies: WEB-PSA-25.01, WEB-PSA-08
  it("disables Edit, Regenerate secret, and Delete in the Actions menu", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(repositoryAccount());
    renderPage();

    await userEvent.click(
      await screen.findByRole("button", {
        name: "Actions for fullsend-hosted",
      }),
    );
    for (const name of [/^Edit/u, /Regenerate secret/u, /^Delete/u]) {
      expect(
        screen.getByRole("menuitem", { name }).getAttribute("aria-disabled"),
      ).toBe("true");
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
    expect(
      screen
        .getByRole("menuitem", { name: /^Disable/u })
        .getAttribute("aria-disabled"),
    ).not.toBe("true");
    await userEvent.click(screen.getByRole("menuitem", { name: /^Delete/u }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  // Verifies: WEB-PSA-25.07, WEB-PSA-16
  it("explains a disabled repository-managed account and offers Enable", async () => {
    const disabled = repositoryAccount({
      disabledAt: "2026-11-05T00:00:00Z",
      status: "disabled",
    });
    operations.getPlatformServiceAccount.mockResolvedValue(disabled);
    renderPage();

    expect(await screen.findByText("fullsend-hosted is disabled")).toBeTruthy();
    expect(
      screen.getByText(
        "It can't get new tokens. Its gateway access, owners, and federated credentials are kept. The repository import doesn't enable it again, so only an owner or a platform administrator can enable it.",
      ),
    ).toBeTruthy();
    expect(screen.queryByText(/enabling it needs no new secret/u)).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Enable" }));
    expect(enable).toHaveBeenCalledWith(disabled);
  });

  // Verifies: WEB-PSA-16, WEB-PSA-25.09
  it("explains provisioning of a repository-managed account", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(
      repositoryAccount({ status: "provisioning" }),
    );
    renderPage();

    expect(await screen.findByText("Setting up fullsend-hosted")).toBeTruthy();
    expect(
      screen.getByText(
        "HyperShell is setting up the account's identity. When it is ready, CI runs that match its federated credentials can get tokens.",
      ),
    ).toBeTruthy();
    expect(screen.queryByText(/Connection details appear/u)).toBeNull();
  });

  // Verifies: WEB-PSA-25.05
  it("explains a managed refusal of an owner change and refreshes the account", async () => {
    operations.removePlatformServiceAccountOwner.mockRejectedValue(
      new PlatformServiceAccountOperationError("conflicted", {
        code: "service_account_managed_by_repository",
        statusCode: 409,
      }),
    );
    // The page has not refreshed the account since the import.
    renderPage("owners");
    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for Lee Okafor" }),
    );
    await userEvent.click(
      screen.getByRole("menuitem", { name: "Remove owner" }),
    );
    const accountReads = operations.getPlatformServiceAccount.mock.calls.length;
    operations.getPlatformServiceAccount.mockResolvedValue(repositoryAccount());

    await userEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Remove owner",
      }),
    );

    expect(
      await within(screen.getByRole("dialog")).findByText(
        /This account is managed by its repository/u,
      ),
    ).toBeTruthy();
    await waitFor(() => {
      expect(
        operations.getPlatformServiceAccount.mock.calls.length,
      ).toBeGreaterThan(accountReads);
    });
  });

  // Verifies: WEB-PSA-18, WEB-PSA-25.03
  it("shows no last owner alert for a repository-managed account", async () => {
    operations.getPlatformServiceAccount.mockResolvedValue(repositoryAccount());
    operations.listPlatformServiceAccountOwners.mockResolvedValue([
      owner("lokafor", "Lee Okafor"),
    ]);
    renderPage("owners");

    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for Lee Okafor" }),
    );
    expect(screen.queryByText("Lee Okafor is the only owner")).toBeNull();
    expect(
      screen.queryByText("An account must keep at least one owner."),
    ).toBeNull();
  });

  // Verifies: WEB-PSA-25.06
  it("keeps a REST-created account unchanged", async () => {
    renderPage("owners");

    expect(
      await screen.findByText(
        /Owners can edit the account, regenerate its secret, disable it, and delete it/u,
      ),
    ).toBeTruthy();
    expect(screen.queryByText(/is managed by a repository/u)).toBeNull();
    const add = await screen.findByRole("button", { name: "Add owner" });
    expect(add.getAttribute("aria-disabled")).not.toBe("true");
    await userEvent.click(screen.getByRole("tab", { name: "Details" }));
    expect(
      await screen.findByRole("heading", { name: "Connection" }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("heading", { name: "Federated credentials" }),
    ).toBeNull();
    await userEvent.click(
      screen.getByRole("button", { name: "Actions for fleet-bot" }),
    );
    expect(
      screen
        .getByRole("menuitem", { name: /^Edit/u })
        .getAttribute("aria-disabled"),
    ).not.toBe("true");
  });
});
