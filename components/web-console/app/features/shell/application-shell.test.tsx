import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useGatewayUi } from "@openshift-online/hypershell-gateway-management-ui";
import { useDashboardUi } from "@openshift-online/hypershell-operational-dashboard-ui";
import { IntlProvider } from "react-intl";
import { Link, MemoryRouter, Route, Routes, useLocation } from "react-router";
import { beforeEach, vi } from "vitest";

import { englishMessages } from "../../i18n/catalog";
import { RequirePlatformPolicyAdmin } from "../platform-policies/require-platform-policy-admin";
import { ApplicationShell } from "./application-shell";

const { getGatewayMock } = vi.hoisted(() => ({
  getGatewayMock: vi.fn(),
}));
const { getSessionMock } = vi.hoisted(() => ({
  getSessionMock: vi.fn(),
}));
const { checkAccessMock, getPolicyMock, inPageCheckAccessMock } = vi.hoisted(
  () => ({
    checkAccessMock: vi.fn(),
    getPolicyMock: vi.fn(),
    inPageCheckAccessMock: vi.fn(),
  }),
);
const { getPlatformServiceAccountMock } = vi.hoisted(() => ({
  getPlatformServiceAccountMock: vi.fn(),
}));
const { getRepositoryRegistrationMock } = vi.hoisted(() => ({
  getRepositoryRegistrationMock: vi.fn(),
}));
const navigateToGatewayLabel = "Navigate to gateway";
const openPoliciesLabel = "Open policies";
const policyListHeading = "Policy list";

vi.mock("../../composition/platform-policy-composition", () => ({
  inPagePlatformPolicyAccess: { checkAccess: inPageCheckAccessMock },
  platformPolicyOperations: {
    checkAccess: checkAccessMock,
    getPolicy: getPolicyMock,
  },
}));

vi.mock("../../composition/platform-service-account-composition", () => ({
  platformServiceAccountOperations: {
    getPlatformServiceAccount: getPlatformServiceAccountMock,
  },
}));

vi.mock("../../composition/repository-registration-composition", () => ({
  repositoryRegistrationOperations: {
    getRepositoryRegistration: getRepositoryRegistrationMock,
  },
}));

// The terminal drawer uses a scripted runtime here; no worker is created.
vi.mock("../../composition/terminal-composition", async () => {
  const fake = await import("../../application/terminal/testing/fake-terminal");
  return {
    terminalOperations: fake.createFakeTerminal().operations,
    terminalPreferences: fake.createMemoryTerminalPreferences(),
  };
});

vi.mock("../../composition/gateway-composition", () => ({
  gatewayOperations: {
    findGatewayPlacements: vi.fn(),
    getGateway: getGatewayMock,
    getGatewayPlacement: vi.fn(),
    getGatewayPlacements: vi.fn(),
    listGateways: vi.fn(),
    provisionGateway: vi.fn(),
    removeGateway: vi.fn(),
    renameGateway: vi.fn(),
  },
}));

// The masthead identity menu reads the session; keep it unauthenticated here so
// shell assertions are unaffected. Menu behavior is covered in user-menu.test.
vi.mock("../../composition/session-composition", () => ({
  sessionGateway: {
    getSession: getSessionMock,
  },
}));

function RouteContent() {
  const { pathname } = useLocation();
  const { currentUser, navigation } = useGatewayUi();
  const { isAdmin: isDashboardViewer } = useDashboardUi();

  return (
    <>
      <h1>{pathname}</h1>
      <button
        onClick={() => {
          void navigation.navigate(navigation.detailHref("gateway-b"));
        }}
        type="button"
      >
        {navigateToGatewayLabel}
      </button>
      <div
        data-testid="gateway-current-user-role"
        data-is-platform-admin={currentUser?.isPlatformAdmin ?? false}
      />
      <div
        data-testid="dashboard-viewer-role"
        data-is-dashboard-viewer={isDashboardViewer ?? false}
      />
    </>
  );
}

function renderShell(initialPath = "/") {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[initialPath]}>
          <Routes>
            <Route element={<ApplicationShell />}>
              <Route path="*" element={<RouteContent />} />
            </Route>
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("ApplicationShell", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    getSessionMock.mockResolvedValue({ authenticated: false, roles: [] });
    checkAccessMock.mockResolvedValue("denied");
    inPageCheckAccessMock.mockResolvedValue("denied");
    getPolicyMock.mockResolvedValue({ id: "policy-1", name: "gpu-cap" });
    getGatewayMock.mockResolvedValue({
      id: "gateway-b",
      name: "Friendly gateway",
    });
    getPlatformServiceAccountMock.mockResolvedValue({
      id: "account-1",
      name: "fleet-bot",
    });
    getRepositoryRegistrationMock.mockResolvedValue({
      id: "repository-1",
      name: "app-registration",
    });
  });

  // Verifies: WEB-PSA-01.01
  it("shows platform service accounts to a gateway creator after Gateways", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["gateway:creator"],
    });
    renderShell("/platform-service-accounts/account-1");

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    const primaryNavigation = screen.getByRole("navigation", {
      name: "Primary navigation",
    });
    const entry = await within(primaryNavigation).findByRole("link", {
      name: "Platform service accounts",
    });
    expect(entry.getAttribute("href")).toBe("/platform-service-accounts");
    expect(entry.className).toContain("pf-m-current");
    const names = within(primaryNavigation)
      .getAllByRole("link")
      .map((link) => link.textContent);
    expect(names.indexOf("Platform service accounts")).toBe(
      names.indexOf("OpenShell Gateways") + 1,
    );
    expect(names.indexOf("Repositories")).toBe(
      names.indexOf("Platform service accounts") + 1,
    );
    const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(await within(breadcrumb).findByText("fleet-bot")).toBeTruthy();
  });

  // Verifies: WEB-REPO-01.01
  it("shows repositories to a gateway creator after platform service accounts", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["gateway:creator"],
    });
    renderShell("/repositories/repository-1");

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    const primaryNavigation = screen.getByRole("navigation", {
      name: "Primary navigation",
    });
    const entry = await within(primaryNavigation).findByRole("link", {
      name: "Repositories",
    });
    expect(entry.getAttribute("href")).toBe("/repositories");
    expect(entry.className).toContain("pf-m-current");
    const names = within(primaryNavigation)
      .getAllByRole("link")
      .map((link) => link.textContent);
    expect(names.indexOf("Repositories")).toBe(
      names.indexOf("Platform service accounts") + 1,
    );
    expect(names.indexOf("Dashboard")).toBe(names.indexOf("Repositories") + 1);
    const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    const crumb = await within(breadcrumb).findByText("app-registration");
    expect(crumb).toBeTruthy();
    expect(getRepositoryRegistrationMock).toHaveBeenCalledWith(
      "repository-1",
      expect.anything(),
    );
  });

  // Verifies: WEB-REPO-01
  it("shows repositories to a platform admin", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["platform:admin"],
    });
    renderShell();

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    expect(
      await screen.findByRole("link", { name: "Repositories" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-01
  it("shows repositories in no-auth development mode", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: false,
      authenticated: false,
      roles: [],
    });
    renderShell();

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    expect(
      await screen.findByRole("link", { name: "Repositories" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-01.02
  it("hides repositories from a user with neither role", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["dashboard:viewer"],
    });
    renderShell("/repositories/repository-1");

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    await waitFor(() => {
      expect(getSessionMock).toHaveBeenCalled();
    });
    expect(screen.queryByRole("link", { name: "Repositories" })).toBeNull();
    expect(getRepositoryRegistrationMock).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-02
  it("leaves the loading breadcrumb when the account fails to load", async () => {
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["gateway:creator"],
    });
    getPlatformServiceAccountMock.mockRejectedValue(new Error("unavailable"));
    renderShell("/platform-service-accounts/account-1");

    // The query retries once on its own before it reports the error.
    await waitFor(
      () => {
        const breadcrumb = screen.getByRole("navigation", {
          name: "Breadcrumb",
        });
        expect(
          within(breadcrumb).getByText("Platform service account"),
        ).toBeTruthy();
      },
      { timeout: 3000 },
    );
    expect(screen.queryByText("Loading platform service account")).toBeNull();
  });

  // Verifies: WEB-PSA-01.02
  it("shows platform service accounts to a platform admin", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["platform:admin"],
    });
    renderShell();

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    expect(
      await screen.findByRole("link", { name: "Platform service accounts" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-01.03
  it("hides platform service accounts from a user with neither role", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: ["dashboard:viewer"],
    });
    renderShell("/platform-service-accounts/account-1");

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    await waitFor(() => {
      expect(getSessionMock).toHaveBeenCalled();
    });
    expect(
      screen.queryByRole("link", { name: "Platform service accounts" }),
    ).toBeNull();
    expect(getPlatformServiceAccountMock).not.toHaveBeenCalled();
  });

  it("supplies the session platform-admin role to gateway UI consumers", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      roles: ["platform:admin"],
    });

    renderShell();

    await waitFor(() => {
      expect(
        screen
          .getByTestId("gateway-current-user-role")
          .getAttribute("data-is-platform-admin"),
      ).toBe("true");
    });
  });

  // Verifies: WEB-OPS-04.08
  it("grants dashboard:viewer the dashboard without gateway platform-admin affordances", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      roles: ["dashboard:viewer"],
    });

    renderShell();

    await waitFor(() => {
      expect(
        screen
          .getByTestId("dashboard-viewer-role")
          .getAttribute("data-is-dashboard-viewer"),
      ).toBe("true");
    });
    expect(
      screen
        .getByTestId("gateway-current-user-role")
        .getAttribute("data-is-platform-admin"),
    ).toBe("false");
  });

  it("grants platform:admin dashboard access too", async () => {
    getSessionMock.mockResolvedValue({
      authenticated: true,
      roles: ["platform:admin"],
    });

    renderShell();

    await waitFor(() => {
      expect(
        screen
          .getByTestId("dashboard-viewer-role")
          .getAttribute("data-is-dashboard-viewer"),
      ).toBe("true");
    });
  });

  // Verifies: WEB-PADM-01
  it("hides the platform policy entry unless the API authorizes the caller", async () => {
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: [],
    });
    renderShell();

    await waitFor(() => {
      expect(checkAccessMock).toHaveBeenCalled();
    });
    expect(screen.queryByText("Administration")).toBeNull();
    expect(
      screen.queryByRole("link", { name: "Platform policies" }),
    ).toBeNull();
  });

  // Verifies: WEB-UDOC-03, WEB-UDOC-03.03
  it("checks policy access on docs pages without navigating to sign-in", async () => {
    getSessionMock
      .mockResolvedValueOnce({
        authEnabled: true,
        authenticated: true,
        roles: [],
      })
      .mockResolvedValue({
        authEnabled: true,
        authenticated: false,
        roles: [],
      });
    renderShell("/docs/refusals/resource-limits");

    // The docs page offers its own sign-in link, so the shell uses the check
    // that answers denied for an expired session, and reads the session again.
    await waitFor(() => {
      expect(getSessionMock).toHaveBeenCalledTimes(2);
    });
    expect(inPageCheckAccessMock).toHaveBeenCalledOnce();
    expect(checkAccessMock).not.toHaveBeenCalled();
    expect(
      screen.queryByRole("link", { name: "Platform policies" }),
    ).toBeNull();
  });

  // Verifies: WEB-UDOC-03, WEB-PADM-01.01
  it("does not reuse a docs-page denied access answer on the policy admin route", async () => {
    const user = userEvent.setup();
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: [],
    });
    // The docs-page check answers denied for a 401; the standard check, which
    // would start sign-in on a 401, authorizes this policy administrator.
    inPageCheckAccessMock.mockResolvedValue("denied");
    checkAccessMock.mockResolvedValue("authorized");
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    render(
      <IntlProvider locale="en" messages={englishMessages}>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={["/docs/refusals/resource-limits"]}>
            <Routes>
              <Route element={<ApplicationShell />}>
                <Route
                  path="/admin/platform-policies"
                  element={
                    <RequirePlatformPolicyAdmin>
                      <h1>{policyListHeading}</h1>
                    </RequirePlatformPolicyAdmin>
                  }
                />
                <Route
                  path="*"
                  element={
                    <Link to="/admin/platform-policies">
                      {openPoliciesLabel}
                    </Link>
                  }
                />
              </Route>
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>
      </IntlProvider>,
    );

    await waitFor(() => {
      expect(inPageCheckAccessMock).toHaveBeenCalledOnce();
    });
    await user.click(screen.getByRole("link", { name: openPoliciesLabel }));

    expect(
      await screen.findByRole("heading", { level: 1, name: policyListHeading }),
    ).toBeTruthy();
    expect(checkAccessMock).toHaveBeenCalled();
    expect(
      screen.queryByText("You do not have access to platform policies"),
    ).toBeNull();
  });

  it("keeps the sign-in redirect for the policy access check outside docs", async () => {
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: [],
    });
    renderShell("/gateways");

    await waitFor(() => {
      expect(checkAccessMock).toHaveBeenCalledOnce();
    });
    expect(inPageCheckAccessMock).not.toHaveBeenCalled();
    expect(getSessionMock).toHaveBeenCalledOnce();
  });

  // Verifies: WEB-PADM-01
  it("shows the Administration group and policy breadcrumbs to policy admins", async () => {
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: true,
      roles: [],
    });
    checkAccessMock.mockResolvedValue("authorized");
    renderShell("/admin/platform-policies/policy-1/edit");

    const link = await screen.findByRole("link", { name: "Platform policies" });
    expect(link.getAttribute("href")).toBe("/admin/platform-policies");
    expect(screen.getByText("Administration")).toBeTruthy();
    const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(await within(breadcrumb).findByText("gpu-cap")).toBeTruthy();
    expect(within(breadcrumb).getByText("Edit")).toBeTruthy();
    expect(getPolicyMock).toHaveBeenCalledWith("policy-1", expect.anything());
  });

  it("labels the create policy breadcrumb", async () => {
    getSessionMock.mockResolvedValue({ authEnabled: false, roles: [] });
    checkAccessMock.mockResolvedValue("authorized");
    renderShell("/admin/platform-policies/new");

    expect(await screen.findByText("Create platform policy")).toBeTruthy();
    expect(getPolicyMock).not.toHaveBeenCalled();
  });

  it("provides the focused HyperShell gateway shell", async () => {
    const user = userEvent.setup();
    const { container } = renderShell();

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));

    expect(
      screen
        .getByRole("link", { name: "Skip to content" })
        .getAttribute("href"),
    ).toBe("#main-content");
    expect(screen.getByRole("link", { name: "HyperShell" })).toBeTruthy();
    expect(container.querySelector('img[src*="logo.png"]')).toBeTruthy();
    expect(screen.queryByText("Administration")).toBeNull();

    const primaryNavigation = screen.getByRole("navigation", {
      name: "Primary navigation",
    });
    expect(
      within(primaryNavigation)
        .getByRole("link", { name: "Overview" })
        .getAttribute("href"),
    ).toBe("/");
    expect(
      within(primaryNavigation)
        .getByRole("link", { name: "OpenShell Gateways" })
        .getAttribute("href"),
    ).toBe("/gateways");
    expect(
      within(primaryNavigation)
        .getByRole("link", { name: "Dashboard" })
        .getAttribute("href"),
    ).toBe("/dashboard");
    expect(screen.queryByText("Connect with the CLI")).toBeNull();
  });

  it("navigates from the primary sidebar and marks the current page", async () => {
    const user = userEvent.setup();
    renderShell();

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));

    const primaryNavigation = screen.getByRole("navigation", {
      name: "Primary navigation",
    });
    const overviewLink = within(primaryNavigation).getByRole("link", {
      name: "Overview",
    });
    const gatewaysLink = within(primaryNavigation).getByRole("link", {
      name: "OpenShell Gateways",
    });

    expect(overviewLink.className).toContain("pf-m-current");
    expect(gatewaysLink.className).not.toContain("pf-m-current");

    await user.click(gatewaysLink);

    expect(
      screen.getByRole("heading", { level: 1, name: "/gateways" }),
    ).toBeTruthy();
    expect(gatewaysLink.className).toContain("pf-m-current");
    expect(overviewLink.className).not.toContain("pf-m-current");
  });

  // Verifies: WEB-UDOC-03
  it("shows a sign-in action for a signed-out docs reader that returns to the page", async () => {
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: false,
      roles: [],
    });
    renderShell("/docs/refusals/resource-limits?policy=sandbox-cpu-limit");

    const signIn = await screen.findByRole("link", { name: "Sign in" });
    expect(signIn.getAttribute("href")).toBe(
      "/auth/login?return_to=%2Fdocs%2Frefusals%2Fresource-limits%3Fpolicy%3Dsandbox-cpu-limit",
    );
    expect(checkAccessMock).not.toHaveBeenCalled();
  });

  it("hides the sign-in action in no-auth mode and links the docs from the sidebar", async () => {
    const user = userEvent.setup();
    renderShell("/docs");

    await user.click(screen.getByRole("button", { name: "Toggle navigation" }));
    const docsLink = within(
      screen.getByRole("navigation", { name: "Primary navigation" }),
    ).getByRole("link", { name: "Documentation" });
    expect(docsLink.getAttribute("href")).toBe("/docs");
    expect(docsLink.className).toContain("pf-m-current");
    expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull();
  });

  it("uses the gateway name for a gateway deep link", async () => {
    renderShell("/gateways/gateway-b");

    const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(
      within(breadcrumb)
        .getByRole("link", { name: "OpenShell Gateways" })
        .getAttribute("href"),
    ).toBe("/gateways");
    expect(
      await within(breadcrumb).findByText("Friendly gateway"),
    ).toBeTruthy();
    expect(within(breadcrumb).queryByText("Gateway gateway-b")).toBeNull();
  });

  it("identifies the gateway provisioning route", () => {
    renderShell("/gateways/new");

    const breadcrumb = screen.getByRole("navigation", { name: "Breadcrumb" });
    expect(within(breadcrumb).getByText("OpenShell Gateways")).toBeTruthy();
    expect(within(breadcrumb).getByText("Provision gateway")).toBeTruthy();
  });

  it("provides host navigation to the gateway package", async () => {
    const user = userEvent.setup();
    renderShell();

    await user.click(
      screen.getByRole("button", { name: "Navigate to gateway" }),
    );

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "/gateways/gateway-b",
      }),
    ).toBeTruthy();
  });

  it("moves focus after shell navigation", async () => {
    const user = userEvent.setup();
    renderShell("/gateways/gateway-b");

    await user.click(screen.getByRole("link", { name: "HyperShell" }));

    expect(document.activeElement).toBe(
      screen.getByRole("heading", { level: 1, name: "/" }),
    );
  });
  // Verifies: WEB-TERM-01
  it("puts the hsctl terminal trigger in the masthead and opens the drawer around the page", async () => {
    const user = userEvent.setup();
    renderShell("/gateways");

    const trigger = await screen.findByRole("button", {
      name: "Open hsctl terminal",
    });
    expect(trigger.closest("header")).not.toBeNull();
    expect(screen.queryByRole("region", { name: "hsctl terminal" })).toBeNull();

    await user.click(trigger);

    expect(screen.getByRole("region", { name: "hsctl terminal" })).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1 })).toBeTruthy();
    // Rendering the whole shell and the drawer is slow under parallel load.
  }, 30_000);

  // Verifies: SEC-OIDC-16
  it("shows a retryable unavailable state instead of route content when the session store is down", async () => {
    const user = userEvent.setup();
    getSessionMock
      .mockResolvedValueOnce({
        authEnabled: true,
        authenticated: false,
        roles: [],
        unavailable: { retryAfterSeconds: 60 },
      })
      .mockResolvedValue({
        authEnabled: true,
        authenticated: true,
        roles: [],
      });
    renderShell("/gateways");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Service temporarily unavailable",
      }),
    ).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "/gateways" })).toBeNull();
    expect(checkAccessMock).not.toHaveBeenCalled();
    // SEC-OIDC-16.02: no sign-in is offered while the session is unknown.
    expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "Retry" }));

    expect(
      await screen.findByRole("heading", { level: 1, name: "/gateways" }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("heading", {
        name: "Service temporarily unavailable",
      }),
    ).toBeNull();
    expect(getSessionMock).toHaveBeenCalledTimes(2);
  });

  // Verifies: SEC-OIDC-16
  it("re-reads the session after Retry-After and recovers on its own", async () => {
    getSessionMock
      .mockResolvedValueOnce({
        authEnabled: true,
        authenticated: false,
        roles: [],
        unavailable: { retryAfterSeconds: 1 },
      })
      .mockResolvedValue({
        authEnabled: true,
        authenticated: true,
        roles: [],
      });
    renderShell("/gateways");

    expect(
      await screen.findByRole("heading", {
        name: "Service temporarily unavailable",
      }),
    ).toBeTruthy();
    expect(
      await screen.findByRole(
        "heading",
        { level: 1, name: "/gateways" },
        { timeout: 3000 },
      ),
    ).toBeTruthy();
    expect(getSessionMock).toHaveBeenCalledTimes(2);
  });

  // Verifies: SEC-OIDC-16, WEB-UDOC-03
  it("keeps rendering a public docs page when the session store is down", async () => {
    getSessionMock.mockResolvedValue({
      authEnabled: true,
      authenticated: false,
      roles: [],
      unavailable: { retryAfterSeconds: 60 },
    });
    renderShell("/docs");

    expect(
      await screen.findByRole("heading", { level: 1, name: "/docs" }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("heading", {
        name: "Service temporarily unavailable",
      }),
    ).toBeNull();
    // The docs page renders as signed out, so its masthead keeps the action.
    expect(await screen.findByRole("link", { name: "Sign in" })).toBeTruthy();
  });
});
