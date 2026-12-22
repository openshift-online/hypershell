import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { englishMessages } from "../i18n/catalog";
import PlatformServiceAccountRoute from "./platform-service-account";
import PlatformServiceAccountsRoute from "./platform-service-accounts";

const gatewayListHeading = "Gateway list";
const { operations, getSession } = vi.hoisted(() => ({
  getSession: vi.fn(),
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

vi.mock("../composition/platform-service-account-composition", () => ({
  platformServiceAccountOperations: operations,
}));
vi.mock("../composition/session-composition", () => ({
  sessionGateway: { getSession },
}));

function renderRoute(path: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: <PlatformServiceAccountsRoute />,
        path: "/platform-service-accounts",
      },
      {
        element: <PlatformServiceAccountRoute />,
        path: "/platform-service-accounts/:accountId",
      },
      { element: <h1>{gatewayListHeading}</h1>, path: "/gateways" },
    ],
    { initialEntries: [path] },
  );
  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("platform service account routes", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    operations.listPlatformServiceAccounts.mockResolvedValue({
      items: [],
      page: 1,
      size: 20,
      total: 0,
    });
  });

  // Verifies: WEB-PSA-01.03
  it("renders the No role state for a user with neither role", async () => {
    getSession.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["dashboard:viewer"],
    });
    renderRoute("/platform-service-accounts");

    expect(
      await screen.findByRole("heading", {
        name: "You don't have access to platform service accounts",
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Go to gateways" }).getAttribute("href"),
    ).toBe("/gateways");
    expect(operations.listPlatformServiceAccounts).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-01.03
  it("gates the detail route without requesting the account", async () => {
    getSession.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: [],
    });
    renderRoute("/platform-service-accounts/account-1");

    expect(
      await screen.findByRole("heading", {
        name: "You don't have access to platform service accounts",
      }),
    ).toBeTruthy();
    expect(operations.getPlatformServiceAccount).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-01.01
  it("opens the collection for a gateway creator", async () => {
    getSession.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["gateway:creator"],
    });
    renderRoute("/platform-service-accounts");

    await waitFor(() => {
      expect(operations.listPlatformServiceAccounts).toHaveBeenCalled();
    });
    expect(
      screen.queryByRole("heading", {
        name: "You don't have access to platform service accounts",
      }),
    ).toBeNull();
  });

  // Verifies: WEB-PSA-01.05, WEB-AUTH-05.02
  it("shows Access check failed and requests no accounts when the session request fails", async () => {
    getSession.mockRejectedValue(new Error("session request failed"));
    renderRoute("/platform-service-accounts");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Couldn't check your access",
      }),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
    expect(operations.listPlatformServiceAccounts).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-01.04
  it("opens the collection in no-auth development mode", async () => {
    getSession.mockResolvedValue({
      authEnabled: false,
      authenticated: false,
      roles: [],
    });
    renderRoute("/platform-service-accounts");

    await waitFor(() => {
      expect(operations.listPlatformServiceAccounts).toHaveBeenCalled();
    });
  });

  // Verifies: WEB-PSA-02.02
  it("falls back to defaults for invalid URL parameters", async () => {
    getSession.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["platform:admin"],
    });
    renderRoute(
      "/platform-service-accounts?sort=cost_center&size=7&status=error",
    );

    await waitFor(() => {
      expect(operations.listPlatformServiceAccounts).toHaveBeenCalledWith(
        expect.objectContaining({
          order: "desc",
          page: 1,
          size: 20,
          sort: "created_at",
        }),
        expect.anything(),
      );
    });
    expect(operations.listPlatformServiceAccounts).not.toHaveBeenCalledWith(
      expect.objectContaining({ status: "error" }),
      expect.anything(),
    );
  });

  // Verifies: WEB-PSA-02.04
  it("drops an over-long search, a malformed cost center, and a huge page", async () => {
    getSession.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["platform:admin"],
    });
    const query = new URLSearchParams({
      cost_center: "cc 1042",
      page: "99999999999999999999",
      search: "x".repeat(3000),
    });
    renderRoute(`/platform-service-accounts?${query.toString()}`);

    await waitFor(() => {
      expect(operations.listPlatformServiceAccounts).toHaveBeenCalledWith(
        expect.objectContaining({ costCenter: "", page: 1, search: "" }),
        expect.anything(),
      );
    });
  });

  // Verifies: WEB-PSA-02.04
  it("keeps a search and a cost center within the limits", async () => {
    getSession.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["platform:admin"],
    });
    const query = new URLSearchParams({
      cost_center: "c".repeat(64),
      search: "x".repeat(128),
    });
    renderRoute(`/platform-service-accounts?${query.toString()}`);

    await waitFor(() => {
      expect(operations.listPlatformServiceAccounts).toHaveBeenCalledWith(
        expect.objectContaining({
          costCenter: "c".repeat(64),
          search: "x".repeat(128),
        }),
        expect.anything(),
      );
    });
  });

  // Verifies: WEB-PSA-02.05
  it.each([
    ["gateways-page=3&gateways-size=10", { page: 3, size: 10 }],
    ["gateways-page=0&gateways-size=7", { page: 1, size: 20 }],
  ])(
    "requests the Gateways tab page from %s",
    async (query, expectedRequest) => {
      getSession.mockResolvedValue({
        authEnabled: true,
        authenticated: true,
        roles: ["platform:admin"],
      });
      operations.getPlatformServiceAccount.mockResolvedValue({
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
        status: "ready",
        subject: "service-account-psa-fleet-bot",
        updatedAt: "2026-11-02T10:00:00Z",
      });
      operations.listPlatformServiceAccountGateways.mockResolvedValue({
        hiddenCount: 0,
        items: [{ id: "gw-1", name: "gw-1", role: "user", soleOwner: false }],
        page: expectedRequest.page,
        size: expectedRequest.size,
        total: 45,
      });
      renderRoute(`/platform-service-accounts/psa-1?tab=gateways&${query}`);

      await waitFor(() => {
        expect(
          operations.listPlatformServiceAccountGateways,
        ).toHaveBeenCalledWith("psa-1", expectedRequest, expect.anything());
      });
    },
  );
});
