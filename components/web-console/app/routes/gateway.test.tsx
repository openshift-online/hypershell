import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type * as GatewayUi from "@openshift-online/hypershell-gateway-management-ui";
import type {
  GatewayAccessListRequest,
  GatewayDetailAttention,
  OpenShellGatewayServiceAccountListRequest,
  ServiceAccountLeaveDecision,
  ServiceAccountLeaveGuard,
} from "@openshift-online/hypershell-gateway-management-ui";
import { IntlProvider } from "react-intl";
import { useEffect, useRef, useState } from "react";
import {
  createMemoryRouter,
  Link,
  RouterProvider,
  type InitialEntry,
} from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import GatewayRoute from "./gateway";

// Plain labels kept out of JSX literals so the formatjs lint stays quiet in
// this framework-level test.
const PROTECT = "protect";
const GO_ELSEWHERE = "go elsewhere";
const LEAVE = "leave";
const STAY = "stay";
const FILTER_DEGRADED = "filter degraded";
const CHANGE_CONNECTION = "change connection";
const ELSEWHERE_HEADING = "Elsewhere";
const SA_STATUS_TESTID = "sa-status";
const PROVISIONING_SESSION_TESTID = "provisioning-session";
const ATTENTION_TESTID = "attention";
const DISMISS_ATTENTION = "dismiss attention";
const SORT_ACCESS_BY_NAME = "sort access by name";
const APPLY_ACCESS_STATE = "apply access state";
const ACCESS_STATE_TESTID = "access-state";
const SA_STATE_TESTID = "sa-state";

// Replace GatewayPage with a controllable stub so the test exercises only the
// route-level navigation blocker wiring. The stub owns a leave guard exactly as
// the real service-account dialog does and surfaces it through
// onLeaveGuardChange, plus a link so an in-app navigation can be attempted.
vi.mock(
  "@openshift-online/hypershell-gateway-management-ui",
  async (importOriginal) => {
    const actual = await importOriginal<typeof GatewayUi>();
    function StubGatewayPage({
      accessCollectionState,
      activeTab,
      servicesDenied,
      attention,
      isProvisioningSession,
      onAccessCollectionStateChange,
      onAttentionDismiss,
      onTabChange,
      onLeaveGuardChange,
      onServiceAccountCollectionStateChange,
      serviceAccountCollectionState,
    }: {
      accessCollectionState?: GatewayAccessListRequest;
      activeTab?: string;
      servicesDenied?: React.ReactNode;
      attention?: GatewayDetailAttention;
      isProvisioningSession?: boolean;
      onAccessCollectionStateChange?: (
        state: GatewayAccessListRequest,
        reason: string,
      ) => void;
      onAttentionDismiss?: (attention: GatewayDetailAttention) => void;
      onTabChange?: (tab: string) => void;
      onLeaveGuardChange?: (guard: ServiceAccountLeaveGuard | null) => void;
      onServiceAccountCollectionStateChange?: (
        state: OpenShellGatewayServiceAccountListRequest,
        reason: string,
      ) => void;
      serviceAccountCollectionState?: OpenShellGatewayServiceAccountListRequest;
    }) {
      const [blocking, setBlocking] = useState(false);
      const [pending, setPending] =
        useState<ServiceAccountLeaveDecision | null>(null);
      const blockingRef = useRef(false);
      blockingRef.current = blocking;
      useEffect(() => {
        onLeaveGuardChange?.({
          confirmLeave: (decision) => {
            setPending(decision);
          },
          shouldBlock: () => blockingRef.current,
        });
        return () => {
          onLeaveGuardChange?.(null);
        };
      }, [onLeaveGuardChange]);
      if (activeTab === "services") {
        return servicesDenied;
      }
      return (
        <div>
          <button
            onClick={() => {
              onTabChange?.("connection");
            }}
            type="button"
          >
            {CHANGE_CONNECTION}
          </button>
          <span>{activeTab}</span>
          <span data-testid={PROVISIONING_SESSION_TESTID}>
            {String(isProvisioningSession)}
          </span>
          <span data-testid={ATTENTION_TESTID}>{attention ?? ""}</span>
          <button
            onClick={() => {
              onAttentionDismiss?.("gateway-health");
            }}
            type="button"
          >
            {DISMISS_ATTENTION}
          </button>
          <button
            onClick={() => {
              setBlocking(true);
            }}
            type="button"
          >
            {PROTECT}
          </button>
          <Link to="/elsewhere">{GO_ELSEWHERE}</Link>
          <span data-testid={SA_STATUS_TESTID}>
            {serviceAccountCollectionState?.status ?? ""}
          </span>
          <output data-testid={ACCESS_STATE_TESTID}>
            {JSON.stringify(accessCollectionState ?? null)}
          </output>
          <output data-testid={SA_STATE_TESTID}>
            {JSON.stringify(serviceAccountCollectionState ?? null)}
          </output>
          <button
            onClick={() => {
              if (accessCollectionState) {
                onAccessCollectionStateChange?.(
                  {
                    ...accessCollectionState,
                    order: "asc",
                    page: 1,
                    sort: "name",
                  },
                  "sort",
                );
              }
            }}
            type="button"
          >
            {SORT_ACCESS_BY_NAME}
          </button>
          <button
            onClick={() => {
              if (accessCollectionState) {
                onAccessCollectionStateChange?.(
                  {
                    ...accessCollectionState,
                    order: "asc",
                    page: 2,
                    role: "admin",
                    search: "dana",
                    sort: "name",
                  },
                  "page",
                );
              }
            }}
            type="button"
          >
            {APPLY_ACCESS_STATE}
          </button>
          <button
            onClick={() => {
              onServiceAccountCollectionStateChange?.(
                {
                  ...(serviceAccountCollectionState ??
                    ({} as OpenShellGatewayServiceAccountListRequest)),
                  page: 1,
                  status: "degraded",
                },
                "filter",
              );
            }}
            type="button"
          >
            {FILTER_DEGRADED}
          </button>
          {pending ? (
            <>
              <button
                onClick={() => {
                  const decision = pending;
                  setPending(null);
                  setBlocking(false);
                  decision.onConfirm();
                }}
                type="button"
              >
                {LEAVE}
              </button>
              <button
                onClick={() => {
                  const decision = pending;
                  setPending(null);
                  decision.onCancel();
                }}
                type="button"
              >
                {STAY}
              </button>
            </>
          ) : null}
        </div>
      );
    }
    return { ...actual, GatewayPage: StubGatewayPage };
  },
);

function renderRoute(
  initialEntries: InitialEntry[] = ["/gateways/gateway-a"],
  initialIndex = 0,
) {
  const router = createMemoryRouter(
    [
      { element: <GatewayRoute />, path: "/gateways/:gatewayId" },
      { element: <h1>{ELSEWHERE_HEADING}</h1>, path: "/elsewhere" },
    ],
    { initialEntries, initialIndex },
  );
  render(
    <IntlProvider locale="en">
      <RouterProvider router={router} />
    </IntlProvider>,
  );
  return router;
}

describe("GatewayRoute navigation blocker", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  // Verifies: WEB-GLIS-33.03
  it("shows the Services permission gate with a way back to this gateway", async () => {
    const user = userEvent.setup();
    const router = renderRoute(["/gateways/gateway-a?tab=services"]);
    expect(
      screen.getByRole("heading", {
        name: "You don't have access to sandbox services",
      }),
    ).toBeTruthy();
    await user.click(
      screen.getByRole("link", { name: "Back to gateway details" }),
    );
    expect(router.state.location.pathname).toBe("/gateways/gateway-a");
    expect(router.state.location.search).toBe("");
  });

  it("navigates freely when nothing is protected", async () => {
    const user = userEvent.setup();
    renderRoute();

    await user.click(screen.getByRole("link", { name: GO_ELSEWHERE }));

    expect(
      screen.getByRole("heading", { name: ELSEWHERE_HEADING }),
    ).toBeTruthy();
  });

  it("gives the connection tab a unique URL", async () => {
    const user = userEvent.setup();
    const router = renderRoute();

    await user.click(screen.getByRole("button", { name: CHANGE_CONNECTION }));

    await waitFor(() => {
      expect(router.state.location.search).toBe("?tab=connection");
    });
  });

  // Verifies: WEB-GLIS-34, WEB-DATA-05.04
  it("clears attention context and adds history when the user changes tabs", async () => {
    const user = userEvent.setup();
    const router = renderRoute([
      "/gateways/gateway-a?attention=gateway-health&sa-page=2",
    ]);

    await user.click(screen.getByRole("button", { name: CHANGE_CONNECTION }));

    await waitFor(() => {
      expect(router.state.location.search).toBe("?sa-page=2&tab=connection");
    });
    expect(router.state.historyAction).toBe("PUSH");

    await act(async () => {
      await router.navigate(-1);
    });

    expect(router.state.location.search).toBe(
      "?attention=gateway-health&sa-page=2",
    );
  });

  it("passes provision-session navigation state to the gateway page", () => {
    renderRoute([
      {
        pathname: "/gateways/gateway-a",
        state: { gatewayProvisioned: true },
      },
    ]);

    expect(screen.getByTestId(PROVISIONING_SESSION_TESTID).textContent).toBe(
      "true",
    );
  });

  it("parses and dismisses gateway attention context", async () => {
    const user = userEvent.setup();
    const router = renderRoute([
      "/gateways/gateway-a?attention=gateway-health",
    ]);

    expect(screen.getByTestId(ATTENTION_TESTID).textContent).toBe(
      "gateway-health",
    );

    await user.click(screen.getByRole("button", { name: DISMISS_ATTENTION }));

    await waitFor(() => {
      expect(router.state.location.search).toBe("");
      expect(screen.getByTestId(ATTENTION_TESTID).textContent).toBe("");
    });
    // Dismissing attention replaces the history entry (WEB-GLIS-34).
    expect(router.state.historyAction).toBe("REPLACE");
  });

  it("blocks an in-app navigation and stays when the user cancels", async () => {
    const user = userEvent.setup();
    renderRoute();

    await user.click(screen.getByRole("button", { name: PROTECT }));
    await user.click(screen.getByRole("link", { name: GO_ELSEWHERE }));

    // Confirmation surfaced instead of navigating away.
    await user.click(screen.getByRole("button", { name: STAY }));

    expect(
      screen.queryByRole("heading", { name: ELSEWHERE_HEADING }),
    ).toBeNull();
    expect(screen.getByRole("button", { name: PROTECT })).toBeTruthy();
  });

  it("blocks an in-app navigation and proceeds when the user confirms", async () => {
    const user = userEvent.setup();
    renderRoute();

    await user.click(screen.getByRole("button", { name: PROTECT }));
    await user.click(screen.getByRole("link", { name: GO_ELSEWHERE }));
    await user.click(screen.getByRole("button", { name: LEAVE }));

    expect(
      screen.getByRole("heading", { name: ELSEWHERE_HEADING }),
    ).toBeTruthy();
  });

  it("blocks a Back/Forward (POP) navigation until confirmed", async () => {
    const user = userEvent.setup();
    // Start on /elsewhere, then forward-navigate onto the gateway route so a
    // Back navigation (history POP) is available to block.
    const router = renderRoute(["/elsewhere", "/gateways/gateway-a"], 1);

    await user.click(screen.getByRole("button", { name: PROTECT }));
    await act(async () => {
      await router.navigate(-1);
    });

    // POP was intercepted; the guard's confirmation is shown.
    await user.click(await screen.findByRole("button", { name: STAY }));
    expect(
      screen.queryByRole("heading", { name: ELSEWHERE_HEADING }),
    ).toBeNull();

    await act(async () => {
      await router.navigate(-1);
    });
    await user.click(await screen.findByRole("button", { name: LEAVE }));
    expect(
      screen.getByRole("heading", { name: ELSEWHERE_HEADING }),
    ).toBeTruthy();
  });
});

describe("GatewayRoute service-account status query", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("parses a degraded deep link into the collection state", () => {
    renderRoute(["/gateways/gateway-a?sa-status=degraded"]);

    expect(screen.getByTestId(SA_STATUS_TESTID).textContent).toBe("degraded");
  });

  it("round-trips a degraded status filter through the URL", async () => {
    const user = userEvent.setup();
    const router = renderRoute();

    expect(screen.getByTestId(SA_STATUS_TESTID).textContent).toBe("");

    await user.click(screen.getByRole("button", { name: FILTER_DEGRADED }));

    expect(router.state.location.search).toContain("sa-status=degraded");
    expect(router.state.historyAction).toBe("REPLACE");
    expect(screen.getByTestId(SA_STATUS_TESTID).textContent).toBe("degraded");
  });
});

function renderedState(testId: string): unknown {
  return JSON.parse(screen.getByTestId(testId).textContent) as unknown;
}

describe("GatewayRoute collection URL state", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("reads the default collection states from a bare URL", () => {
    renderRoute();

    expect(renderedState(ACCESS_STATE_TESTID)).toEqual({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "granted_at",
    });
    expect(renderedState(SA_STATE_TESTID)).toEqual({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "created_at",
    });
  });

  // Verifies: WEB-DATA-05.01
  it("requests the access list with no search for a 3000-character access-search", () => {
    renderRoute([
      `/gateways/gateway-a?tab=user-access&access-search=${"a".repeat(3000)}`,
    ]);

    expect(screen.getByText("user-access")).toBeTruthy();
    expect(renderedState(ACCESS_STATE_TESTID)).toMatchObject({ search: "" });
  });

  // Verifies: WEB-GLIS-34
  it("keeps a 128-character access-search and sa-search", () => {
    const search = "a".repeat(128);
    renderRoute([
      `/gateways/gateway-a?access-search=${search}&sa-search=${search}`,
    ]);

    expect(renderedState(ACCESS_STATE_TESTID)).toMatchObject({ search });
    expect(renderedState(SA_STATE_TESTID)).toMatchObject({ search });
  });

  // Verifies: WEB-DATA-05.03
  it("keeps sa-page and drops access-page when the access table is sorted", async () => {
    const user = userEvent.setup();
    const router = renderRoute([
      "/gateways/gateway-a?tab=user-access&sa-page=2&access-page=3",
    ]);

    await user.click(screen.getByRole("button", { name: SORT_ACCESS_BY_NAME }));

    const params = new URLSearchParams(router.state.location.search);
    expect(params.get("sa-page")).toBe("2");
    expect(params.has("access-page")).toBe(false);
    expect(params.get("access-sort")).toBe("name");
    expect(params.get("access-order")).toBe("asc");
    expect(params.get("tab")).toBe("user-access");
    // A sort change adds a history entry (WEB-DATA-05).
    expect(router.state.historyAction).toBe("PUSH");
    expect(renderedState(SA_STATE_TESTID)).toMatchObject({ page: 2 });
    expect(renderedState(ACCESS_STATE_TESTID)).toMatchObject({
      page: 1,
      sort: "name",
    });
  });

  // Verifies: WEB-GLIS-34.01
  it("writes the User access table state to a shareable URL", async () => {
    const user = userEvent.setup();
    const router = renderRoute(["/gateways/gateway-a?tab=user-access"]);

    await user.click(screen.getByRole("button", { name: APPLY_ACCESS_STATE }));

    const params = new URLSearchParams(router.state.location.search);
    expect(Object.fromEntries(params)).toEqual({
      "access-order": "asc",
      "access-page": "2",
      "access-role": "admin",
      "access-search": "dana",
      "access-sort": "name",
      tab: "user-access",
    });
  });

  // Verifies: WEB-GLIS-34.01
  it("restores the User access table state from a shared URL", () => {
    renderRoute([
      "/gateways/gateway-a?tab=user-access&access-role=admin&access-search=dana&access-sort=name&access-order=asc&access-page=2",
    ]);

    expect(screen.getByText("user-access")).toBeTruthy();
    expect(renderedState(ACCESS_STATE_TESTID)).toEqual({
      order: "asc",
      page: 2,
      role: "admin",
      search: "dana",
      size: 20,
      sort: "name",
    });
  });

  // Verifies: WEB-GLIS-34.02
  it("falls back to defaults for invalid access and service account values", () => {
    renderRoute([
      "/gateways/gateway-a?access-size=7&access-role=viewer&sa-size=500&sa-status=active",
    ]);

    expect(renderedState(ACCESS_STATE_TESTID)).toEqual({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "granted_at",
    });
    expect(renderedState(SA_STATE_TESTID)).toEqual({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "created_at",
    });
  });

  // Verifies: WEB-GLIS-34
  it("reads every valid access and service account value", () => {
    renderRoute([
      "/gateways/gateway-a?access-type=service_account&access-workspace=team-a&access-size=50&access-sort=username&sa-status=ready&sa-sort=expires_at&sa-order=asc&sa-page=4&sa-size=100",
    ]);

    expect(renderedState(ACCESS_STATE_TESTID)).toEqual({
      order: "desc",
      page: 1,
      search: "",
      size: 50,
      sort: "username",
      type: "service_account",
      workspace: "team-a",
    });
    expect(renderedState(SA_STATE_TESTID)).toEqual({
      order: "asc",
      page: 4,
      search: "",
      size: 100,
      sort: "expires_at",
      status: "ready",
    });
  });

  // Verifies: WEB-GLIS-34
  it.each([
    "access-workspace=Team_A",
    "access-workspace=-team",
    `access-workspace=${"a".repeat(64)}`,
    "access-type=group",
    "access-sort=created_at",
    "access-order=up",
    "access-page=0",
    "access-page=1000000000",
    "sa-sort=granted_at",
    "sa-page=-2",
  ])("falls back to defaults for %s", (query) => {
    renderRoute([`/gateways/gateway-a?${query}`]);

    expect(renderedState(ACCESS_STATE_TESTID)).toEqual({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "granted_at",
    });
    expect(renderedState(SA_STATE_TESTID)).toEqual({
      order: "desc",
      page: 1,
      search: "",
      size: 20,
      sort: "created_at",
    });
  });

  // Verifies: WEB-GLIS-34
  it("falls back to the Details tab for an unknown tab and attention", () => {
    renderRoute(["/gateways/gateway-a?tab=settings&attention=unknown"]);

    expect(screen.getByText("details")).toBeTruthy();
    expect(screen.getByTestId(ATTENTION_TESTID).textContent).toBe("");
  });
});
