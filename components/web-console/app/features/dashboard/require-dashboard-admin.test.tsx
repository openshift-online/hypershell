import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { englishMessages } from "../../i18n/catalog";

const { getSessionMock } = vi.hoisted(() => ({
  getSessionMock: vi.fn(),
}));

vi.mock("../../composition/session-composition", () => ({
  sessionGateway: { getSession: getSessionMock },
}));

import {
  RequireAuthenticatedDashboard,
  RequireDashboardAdmin,
} from "./require-dashboard-admin";

function renderGuard(
  Guard: typeof RequireDashboardAdmin | typeof RequireAuthenticatedDashboard,
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <Guard>
          <div data-testid="dashboard-content" />
        </Guard>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("RequireDashboardAdmin", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("renders children when auth is disabled (no-auth mode)", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: false,
      authEnabled: false,
      roles: [],
    });

    renderGuard(RequireDashboardAdmin);

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  it("renders the authenticated dashboard for every authenticated user", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["hypershell-users"],
    });

    renderGuard(RequireAuthenticatedDashboard);

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  // Verifies: WEB-OPS-04
  it("shows access denied when auth is enabled but the session is unauthenticated", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: false,
      authEnabled: true,
      roles: [],
    });

    renderGuard(RequireDashboardAdmin);

    expect(
      await screen.findByRole("heading", { name: "Access denied" }),
    ).toBeTruthy();
    expect(screen.queryByTestId("dashboard-content")).toBeNull();
  });

  // Verifies: WEB-OPS-04
  it("shows access denied for hypershell-admins without platform:admin", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["hypershell-admins"],
    });

    renderGuard(RequireDashboardAdmin);

    expect(
      await screen.findByRole("heading", { name: "Access denied" }),
    ).toBeTruthy();
    expect(screen.queryByTestId("dashboard-content")).toBeNull();
  });

  it("renders children for platform:admin", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["platform:admin"],
    });

    renderGuard(RequireDashboardAdmin);

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  // Verifies: WEB-OPS-04.08
  it("renders children for dashboard:viewer without platform:admin", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["dashboard:viewer"],
    });

    renderGuard(RequireDashboardAdmin);

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  it("shows access denied for authenticated non-admin users", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["hypershell-users"],
    });

    renderGuard(RequireDashboardAdmin);

    expect(
      await screen.findByRole("heading", { name: "Access denied" }),
    ).toBeTruthy();
    expect(screen.queryByTestId("dashboard-content")).toBeNull();
  });
});
