import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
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

function renderGuard(guard: "admin" | "authenticated") {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const content = <div data-testid="dashboard-content" />;

  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={["/dashboard/reliability"]}>
          {guard === "admin" ? (
            <RequireDashboardAdmin dashboard="reliability">
              {content}
            </RequireDashboardAdmin>
          ) : (
            <RequireAuthenticatedDashboard dashboard="cost">
              {content}
            </RequireAuthenticatedDashboard>
          )}
        </MemoryRouter>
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

    renderGuard("admin");

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  it("renders the authenticated dashboard for every authenticated user", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["hypershell-users"],
    });

    renderGuard("authenticated");

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  // Verifies: WEB-OPS-04, WEB-AUTH-05.04
  it("shows the Signed out state when auth is enabled but the session is unauthenticated", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: false,
      authEnabled: true,
      roles: [],
    });

    renderGuard("admin");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Log in to view the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "This dashboard is available to platform administrators and dashboard viewers.",
      ),
    ).toBeTruthy();
    const returnTo = encodeURIComponent("/dashboard/reliability");
    expect(
      screen.getByRole("link", { name: "Log in" }).getAttribute("href"),
    ).toBe(`/auth/login?return_to=${returnTo}`);
    expect(screen.queryByTestId("dashboard-content")).toBeNull();
  });

  // Verifies: WEB-OPS-04, WEB-AUTH-05.05
  it("shows the No role state for hypershell-admins without platform:admin", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["hypershell-admins"],
    });

    renderGuard("admin");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "You don't have access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(screen.queryByTestId("dashboard-content")).toBeNull();
  });

  it("renders children for platform:admin", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["platform:admin"],
    });

    renderGuard("admin");

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  // Verifies: WEB-OPS-04.08
  it("renders children for dashboard:viewer without platform:admin", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["dashboard:viewer"],
    });

    renderGuard("admin");

    expect(await screen.findByTestId("dashboard-content")).toBeTruthy();
  });

  // Verifies: WEB-AUTH-05.05
  it("shows the No role state with guidance for authenticated non-admin users", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      authEnabled: true,
      roles: ["hypershell-users"],
    });

    renderGuard("admin");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "You don't have access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "It's available to platform administrators and dashboard viewers. Ask a platform administrator for the dashboard:viewer role.",
      ),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "Go to the operational dashboard" })
        .getAttribute("href"),
    ).toBe("/dashboard");
    expect(screen.queryByTestId("dashboard-content")).toBeNull();
  });

  // Verifies: WEB-AUTH-05.02
  it("shows Access check failed and not the dashboard when the session request fails", async () => {
    getSessionMock.mockRejectedValue(new Error("session unavailable"));

    renderGuard("admin");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Couldn't check your access",
      }),
    ).toBeTruthy();
    expect(screen.queryByTestId("dashboard-content")).toBeNull();
  });
});
