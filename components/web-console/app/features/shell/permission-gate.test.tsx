import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import { englishMessages } from "../../i18n/catalog";

const { getSessionMock } = vi.hoisted(() => ({
  getSessionMock: vi.fn(),
}));

vi.mock("../../composition/session-composition", () => ({
  sessionGateway: { getSession: getSessionMock },
}));

import {
  PermissionGate,
  type PermissionGateContent,
  type PermissionGateDecision,
} from "./permission-gate";
import {
  anySignedInUser,
  SessionPermissionGate,
  sessionGateState,
} from "./session-permission-gate";

const routeContent = "Protected route content";

const content: PermissionGateContent = {
  area: "the Reliability dashboard",
  nextAction: { href: "/dashboard", label: "Go to the operational dashboard" },
  noRoleBody: "Ask a platform administrator for the dashboard:viewer role.",
  signedOutBody: "This dashboard is available to dashboard viewers.",
};

const viewerOnly = (roles: readonly string[]) =>
  roles.includes("dashboard:viewer");

function session(overrides: Partial<BrowserSession> = {}): BrowserSession {
  return {
    authEnabled: true,
    authenticated: true,
    roles: ["dashboard:viewer"],
    ...overrides,
  };
}

function renderDecision(
  decision: PermissionGateDecision,
  gateContent: PermissionGateContent = content,
) {
  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <MemoryRouter>
        <PermissionGate content={gateContent} decision={decision}>
          <p>{routeContent}</p>
        </PermissionGate>
      </MemoryRouter>
    </IntlProvider>,
  );
}

function renderSessionGate(path = "/dashboard/reliability") {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[path]}>
          <SessionPermissionGate allows={viewerOnly} content={content}>
            <p>{routeContent}</p>
          </SessionPermissionGate>
        </MemoryRouter>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("PermissionGate", () => {
  // Verifies: WEB-AUTH-05.06
  it("renders the route content only when allowed", () => {
    renderDecision({ state: "allowed" });

    expect(screen.getByText(routeContent)).toBeTruthy();
    expect(screen.queryByRole("heading", { level: 1 })).toBeNull();
  });

  // Verifies: WEB-AUTH-05.01
  it("shows a spinner named for the area while checking", () => {
    renderDecision({ state: "checking" });

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Checking access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("progressbar", {
        name: "Checking access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(screen.queryByText(routeContent)).toBeNull();
  });

  // Verifies: WEB-AUTH-05.02
  it("shows Access check failed with a Try again action that retries", async () => {
    const onRetry = vi.fn();
    renderDecision({ isRetrying: false, onRetry, state: "failed" });

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Couldn't check your access",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "HyperShell couldn't confirm your access to the Reliability dashboard. Try again, or refresh the page if it keeps happening.",
      ),
    ).toBeTruthy();
    expect(screen.queryByText(routeContent)).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: "Try again" }));

    expect(onRetry).toHaveBeenCalledOnce();
  });

  it("disables Try again while the request repeats", () => {
    renderDecision({ isRetrying: true, onRetry: vi.fn(), state: "failed" });

    const tryAgain = screen.getByRole("button", { name: /Try again/ });
    expect(tryAgain.hasAttribute("disabled")).toBe(true);
  });

  // Verifies: WEB-AUTH-05.04
  it("shows the Signed out state with a Log in action", () => {
    renderDecision({
      signInHref: "/auth/login?return_to=%2F",
      state: "signed-out",
    });

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Log in to view the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(screen.getByText(content.signedOutBody)).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Log in" }).getAttribute("href"),
    ).toBe("/auth/login?return_to=%2F");
    expect(screen.queryByRole("link", { name: "Sign in" })).toBeNull();
    expect(screen.queryByText(routeContent)).toBeNull();
  });

  // Verifies: WEB-AUTH-05.05
  it("shows the No role state with a lock icon, guidance, and the next action", () => {
    const { container } = renderDecision({ state: "no-role" });

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "You don't have access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    const icon = container.querySelector(".pf-v6-c-empty-state__icon svg");
    expect(icon).not.toBeNull();
    expect(screen.getByText(content.noRoleBody ?? "")).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "Go to the operational dashboard" })
        .getAttribute("href"),
    ).toBe("/dashboard");
    expect(screen.queryByText(routeContent)).toBeNull();
  });

  it("omits the No role guidance and link when the route has none", () => {
    renderDecision(
      { state: "no-role" },
      { area: content.area, signedOutBody: content.signedOutBody },
    );

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "You don't have access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(screen.queryByRole("link")).toBeNull();
  });
});

describe("sessionGateState", () => {
  it("checks while the session is unread and fails when the read failed", () => {
    expect(sessionGateState(undefined, false, viewerOnly)).toBe("checking");
    expect(sessionGateState(undefined, true, viewerOnly)).toBe("failed");
  });

  it("fails closed while the session store is unavailable", () => {
    expect(
      sessionGateState(
        session({
          authenticated: false,
          roles: [],
          unavailable: { retryAfterSeconds: 5 },
        }),
        false,
        viewerOnly,
      ),
    ).toBe("failed");
  });

  // Verifies: WEB-AUTH-05.07
  it("allows no-auth development mode without offering a login", () => {
    expect(
      sessionGateState(
        session({ authEnabled: false, authenticated: false, roles: [] }),
        false,
        viewerOnly,
      ),
    ).toBe("allowed");
  });

  it("applies the route's access rule to a signed-in session", () => {
    expect(
      sessionGateState(session({ authenticated: false }), false, viewerOnly),
    ).toBe("signed-out");
    expect(sessionGateState(session(), false, viewerOnly)).toBe("allowed");
    const creator = session({ roles: ["gateway:creator"] });
    expect(sessionGateState(creator, false, viewerOnly)).toBe("no-role");
    expect(
      sessionGateState(session({ roles: [] }), false, anySignedInUser),
    ).toBe("allowed");
  });

  it("keeps deciding from a cached session after a failed refetch", () => {
    expect(sessionGateState(session(), true, viewerOnly)).toBe("allowed");
  });
});

describe("SessionPermissionGate", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  // Verifies: WEB-AUTH-05.01
  it("shows Checking and not the route content while the session request is pending", async () => {
    getSessionMock.mockReturnValue(new Promise(() => undefined));

    renderSessionGate();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Checking access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(screen.queryByText(routeContent)).toBeNull();
  });

  // Verifies: WEB-AUTH-05.02
  it("does not render the route content when the session request fails, and Try again requests the session again", async () => {
    getSessionMock
      .mockRejectedValueOnce(new Error("session request failed"))
      .mockResolvedValueOnce(session());

    renderSessionGate();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Couldn't check your access",
      }),
    ).toBeTruthy();
    expect(screen.queryByText(routeContent)).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: "Try again" }));

    expect(await screen.findByText(routeContent)).toBeTruthy();
    expect(getSessionMock).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-AUTH-05.04
  it("returns a signed-out user to the current path and query after Log in", async () => {
    getSessionMock.mockResolvedValue(
      session({ authenticated: false, roles: [] }),
    );

    renderSessionGate("/dashboard/usage?range=30");

    const logIn = await screen.findByRole("link", { name: "Log in" });
    const returnTo = encodeURIComponent("/dashboard/usage?range=30");
    const loginHref = `/auth/login?return_to=${returnTo}`;
    expect(logIn.getAttribute("href")).toBe(loginHref);
    expect(screen.queryByText(routeContent)).toBeNull();
  });

  // Verifies: WEB-AUTH-05.05
  it("shows No role to a signed-in user without the role", async () => {
    getSessionMock.mockResolvedValue(session({ roles: ["gateway:creator"] }));

    renderSessionGate();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "You don't have access to the Reliability dashboard",
      }),
    ).toBeTruthy();
    expect(screen.queryByText(routeContent)).toBeNull();
  });

  // Verifies: WEB-AUTH-05.06
  it("renders the route content for a user who meets the rule", async () => {
    getSessionMock.mockResolvedValue(session());

    renderSessionGate();

    expect(await screen.findByText(routeContent)).toBeTruthy();
  });

  // Verifies: WEB-AUTH-05.07
  it("renders the route content in no-auth development mode", async () => {
    getSessionMock.mockResolvedValue(
      session({ authEnabled: false, authenticated: false, roles: [] }),
    );

    renderSessionGate();

    expect(await screen.findByText(routeContent)).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Log in" })).toBeNull();
  });

  it("offers no login and no route content while the session store is unavailable", async () => {
    getSessionMock.mockResolvedValue(
      session({
        authenticated: false,
        roles: [],
        unavailable: { retryAfterSeconds: 30 },
      }),
    );

    renderSessionGate();

    await waitFor(() => {
      expect(
        screen.getByRole("heading", {
          level: 1,
          name: "Couldn't check your access",
        }),
      ).toBeTruthy();
    });
    expect(screen.queryByRole("link", { name: "Log in" })).toBeNull();
    expect(screen.queryByText(routeContent)).toBeNull();
  });
});
