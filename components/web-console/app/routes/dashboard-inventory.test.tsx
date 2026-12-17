import { act, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type * as DashboardUi from "@openshift-online/hypershell-operational-dashboard-ui";
import type { BrowserSession } from "../adapters/session/session-adapter";

const { getSessionMock, inventoryPageMock, useGetMetricsDataMock } = vi.hoisted(
  () => ({
    getSessionMock: vi.fn(),
    inventoryPageMock: vi.fn(),
    useGetMetricsDataMock: vi.fn(),
  }),
);

vi.mock("../composition/session-composition", () => ({
  sessionGateway: { getSession: getSessionMock },
}));

vi.mock("@openshift-online/hypershell-operational-dashboard-ui", async () => {
  const actual = await vi.importActual<typeof DashboardUi>(
    "@openshift-online/hypershell-operational-dashboard-ui",
  );

  return {
    ...actual,
    PlatformInventoryDashboardPage: (props: unknown) => {
      inventoryPageMock(props);
      return <div data-testid="platform-inventory-page" />;
    },
    useGetMetricsData: useGetMetricsDataMock,
  };
});

import DashboardInventoryRoute from "./dashboard-inventory";
import { englishMessages } from "../i18n/catalog";

const metricsQuery = {
  data: { lastSuccessfulRefresh: new Date(), metrics: [] },
  errorUpdateCount: 0,
  isFetching: false,
  isPending: false,
  refetch: vi.fn(),
};

const OPERATIONAL_DASHBOARD = "Operational dashboard";

function session(roles: string[], authenticated = true): BrowserSession {
  return { authenticated, authEnabled: true, roles };
}

function renderRoute() {
  const router = createMemoryRouter(
    [
      { element: <DashboardInventoryRoute />, path: "/dashboard/inventory" },
      {
        element: <h1>{OPERATIONAL_DASHBOARD}</h1>,
        path: "/dashboard",
      },
    ],
    { initialEntries: ["/dashboard/inventory"] },
  );
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("DashboardInventoryRoute", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useGetMetricsDataMock.mockReturnValue(metricsQuery);
  });

  it("renders for a platform administrator", async () => {
    getSessionMock.mockResolvedValue(session(["platform:admin"]));

    renderRoute();

    expect(await screen.findByTestId("platform-inventory-page")).toBeTruthy();
    expect(useGetMetricsDataMock).toHaveBeenCalled();
  });

  // Verifies: PLAT-INV-08.02
  it("passes the initial-load error and keeps it while a Retry is in flight", async () => {
    getSessionMock.mockResolvedValue(session(["platform:admin"]));
    useGetMetricsDataMock.mockReturnValue({
      ...metricsQuery,
      data: undefined,
      errorUpdateCount: 1,
      isFetching: true,
      isPending: true,
    });

    renderRoute();

    await screen.findByTestId("platform-inventory-page");
    expect(inventoryPageMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        hasInitialLoadError: true,
        isLoading: false,
        isRefreshing: true,
      }),
    );
  });

  // Verifies: PLAT-INV-08
  it("shows the spinner, not the error, on the first request", async () => {
    getSessionMock.mockResolvedValue(session(["platform:admin"]));
    useGetMetricsDataMock.mockReturnValue({
      ...metricsQuery,
      data: undefined,
      isFetching: true,
      isPending: true,
    });

    renderRoute();

    await screen.findByTestId("platform-inventory-page");
    expect(inventoryPageMock).toHaveBeenLastCalledWith(
      expect.objectContaining({
        hasInitialLoadError: false,
        isLoading: true,
      }),
    );
  });

  it("renders for a dashboard viewer without platform:admin", async () => {
    getSessionMock.mockResolvedValue(session(["dashboard:viewer"]));

    renderRoute();

    expect(await screen.findByTestId("platform-inventory-page")).toBeTruthy();
  });

  // Verifies: PLAT-INV-06.02
  it("redirects a signed-in user who is not a dashboard operator to the operational dashboard", async () => {
    getSessionMock.mockResolvedValue(session(["hypershell-users"]));

    renderRoute();

    expect(
      await screen.findByRole("heading", { name: OPERATIONAL_DASHBOARD }),
    ).toBeTruthy();
    expect(screen.queryByTestId("platform-inventory-page")).toBeNull();
    expect(useGetMetricsDataMock).not.toHaveBeenCalled();
  });

  // Verifies: PLAT-INV-06
  it("redirects a signed-out user to the operational dashboard", async () => {
    getSessionMock.mockResolvedValue(session([], false));

    renderRoute();

    expect(
      await screen.findByRole("heading", { name: OPERATIONAL_DASHBOARD }),
    ).toBeTruthy();
    expect(useGetMetricsDataMock).not.toHaveBeenCalled();
  });

  // Verifies: PLAT-INV-06.03
  it("requests no metrics before the session resolves", async () => {
    let resolveSession: (value: BrowserSession) => void = () => undefined;
    getSessionMock.mockReturnValue(
      new Promise<BrowserSession>((resolve) => {
        resolveSession = resolve;
      }),
    );

    renderRoute();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Checking access to the Platform inventory dashboard",
      }),
    ).toBeTruthy();
    expect(screen.queryByTestId("platform-inventory-page")).toBeNull();
    expect(useGetMetricsDataMock).not.toHaveBeenCalled();

    await act(async () => {
      resolveSession(session(["dashboard:viewer"]));
      await Promise.resolve();
    });

    expect(await screen.findByTestId("platform-inventory-page")).toBeTruthy();
    expect(useGetMetricsDataMock).toHaveBeenCalled();
  });

  // Verifies: PLAT-INV-06, WEB-AUTH-05.02
  it("shows Access check failed and requests no metrics when the session request fails", async () => {
    getSessionMock.mockRejectedValue(new Error("session request failed"));

    renderRoute();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Couldn't check your access",
      }),
    ).toBeTruthy();
    expect(screen.queryByTestId("platform-inventory-page")).toBeNull();
    expect(useGetMetricsDataMock).not.toHaveBeenCalled();
  });
});
