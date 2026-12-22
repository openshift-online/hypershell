import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { gatewayEffectivePoliciesQueryKey } from "@openshift-online/hypershell-gateway-management-ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { PlatformPolicyOperationError } from "../application/platform-policies/platform-policy-types";
import {
  baselineEnforcementImpact,
  baselineFindings,
  baselineGatewaysPage,
  baselinePolicy,
  globalEnforcementImpact,
  manyPlatformPolicies,
  platformPolicies,
  platformPolicySettings,
} from "../features/platform-policies/fixtures/platform-policy-fixtures";
import { englishMessages } from "../i18n/catalog";
import PlatformPoliciesRoute from "./admin-platform-policies";
import PlatformPolicyRoute from "./admin-platform-policy";

const { operations, getSession } = vi.hoisted(() => ({
  getSession: vi.fn(),
  operations: {
    checkAccess: vi.fn(),
    confirmModeChange: vi.fn(),
    createPolicy: vi.fn(),
    deletePolicy: vi.fn(),
    evaluatePolicy: vi.fn(),
    getEnforcementImpact: vi.fn(),
    getPolicy: vi.fn(),
    getPolicyEnforcementImpact: vi.fn(),
    getSettings: vi.fn(),
    listFindings: vi.fn(),
    listPolicies: vi.fn(),
    listPolicyGateways: vi.fn(),
    setGlobalMode: vi.fn(),
    updatePolicy: vi.fn(),
  },
}));

vi.mock("../composition/platform-policy-composition", () => ({
  platformPolicyOperations: operations,
}));
vi.mock("../composition/session-composition", () => ({
  sessionGateway: { getSession },
}));

function renderRoute(entry: string | { pathname: string; state: unknown }) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      { element: <PlatformPoliciesRoute />, path: "/admin/platform-policies" },
      {
        element: <PlatformPolicyRoute />,
        path: "/admin/platform-policies/:policyId",
      },
    ],
    { initialEntries: [entry] },
  );
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { queryClient, router };
}

/** Deletes the baseline policy from its detail view. */
async function deleteBaselinePolicy() {
  await userEvent.click(await screen.findByRole("button", { name: "Delete" }));
  await userEvent.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Delete",
    }),
  );
}

afterEach(() => {
  vi.useRealTimers();
});

beforeEach(() => {
  vi.clearAllMocks();
  getSession.mockResolvedValue({
    authEnabled: true,
    authenticated: true,
    roles: [],
  });
  operations.checkAccess.mockResolvedValue("authorized");
  operations.listPolicies.mockResolvedValue(platformPolicies("audit"));
  operations.getSettings.mockResolvedValue(platformPolicySettings("audit"));
  operations.getPolicy.mockResolvedValue(baselinePolicy());
  operations.getEnforcementImpact.mockResolvedValue(globalEnforcementImpact());
  operations.getPolicyEnforcementImpact.mockResolvedValue(
    baselineEnforcementImpact(),
  );
  operations.listPolicyGateways.mockResolvedValue(baselineGatewaysPage());
  operations.listFindings.mockResolvedValue({
    items: baselineFindings,
    page: 1,
    size: 20,
    total: 12,
  });
});

describe("platform policy admin routes", () => {
  // Verifies: WEB-PADM-01, WEB-AUTH-05.05
  it("renders the No role state, not policy data, without the role", async () => {
    operations.checkAccess.mockResolvedValue("denied");
    renderRoute("/admin/platform-policies");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "You don't have access to platform policies",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "Ask a platform administrator for the platform-policy:admin role.",
      ),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Go to gateways" }).getAttribute("href"),
    ).toBe("/gateways");
    expect(operations.listPolicies).not.toHaveBeenCalled();
    expect(screen.queryByText("sandbox-resource-baseline")).toBeNull();
  });

  // Verifies: WEB-PADM-01, WEB-AUTH-05.04
  it("renders the Signed out state without checking access when signed out", async () => {
    getSession.mockResolvedValue({
      authEnabled: true,
      authenticated: false,
      roles: [],
    });
    renderRoute("/admin/platform-policies");

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Log in to view platform policies",
      }),
    ).toBeTruthy();
    const returnTo = encodeURIComponent("/admin/platform-policies");
    expect(
      screen.getByRole("link", { name: "Log in" }).getAttribute("href"),
    ).toBe(`/auth/login?return_to=${returnTo}`);
    expect(operations.checkAccess).not.toHaveBeenCalled();
    expect(operations.listPolicies).not.toHaveBeenCalled();
  });

  // Verifies: WEB-AUTH-05.03
  it("offers Try again when the access check fails", async () => {
    operations.checkAccess.mockRejectedValueOnce(
      new PlatformPolicyOperationError("unavailable"),
    );
    renderRoute("/admin/platform-policies");
    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Couldn't check your access",
      }),
    ).toBeTruthy();
    expect(operations.listPolicies).not.toHaveBeenCalled();
    await userEvent.click(
      await screen.findByRole("button", { name: "Try again" }),
    );
    expect(
      await screen.findByRole("link", { name: "sandbox-resource-baseline" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-PADM-03, WEB-PADM-11
  it("applies the global mode only after confirmation and refreshes the views", async () => {
    operations.setGlobalMode.mockResolvedValue(
      platformPolicySettings("enforce"),
    );
    const { queryClient } = renderRoute("/admin/platform-policies");
    queryClient.setQueryData(gatewayEffectivePoliciesQueryKey("gw-1"), {});

    await userEvent.click(
      await screen.findByRole("button", { name: "Switch to Enforced" }),
    );
    expect(operations.setGlobalMode).not.toHaveBeenCalled();
    const dialog = screen.getByRole("dialog");
    operations.listPolicies.mockResolvedValue(platformPolicies("enforce"));
    operations.getSettings.mockResolvedValue(platformPolicySettings("enforce"));
    await userEvent.click(
      await within(dialog).findByRole("button", {
        name: "Enforce on 14 gateways",
      }),
    );

    await waitFor(() => {
      expect(operations.setGlobalMode).toHaveBeenCalledWith("enforce");
    });
    expect(operations.confirmModeChange).toHaveBeenCalledWith(
      "audit",
      "enforce",
    );
    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
    });
    await waitFor(() => {
      expect(operations.listPolicies).toHaveBeenCalledTimes(2);
    });
    await waitFor(() => {
      expect(operations.getEnforcementImpact).toHaveBeenCalledTimes(2);
    });
    expect(
      await screen.findByRole("button", { name: "Switch to Audit only" }),
    ).toBeTruthy();
    expect(
      queryClient.getQueryState(gatewayEffectivePoliciesQueryKey("gw-1"))
        ?.isInvalidated,
    ).toBe(true);
  });

  // Verifies: WEB-PADM-01
  it("surfaces a 403 write as denied and does not retry it", async () => {
    operations.updatePolicy.mockRejectedValue(
      new PlatformPolicyOperationError("denied"),
    );
    renderRoute("/admin/platform-policies");
    const row = (
      await screen.findByRole("link", { name: "sandbox-resource-baseline" })
    ).closest("tr") as HTMLElement;
    await userEvent.click(
      within(row).getByRole("button", { name: "Kebab toggle" }),
    );
    await userEvent.click(
      await screen.findByRole("menuitem", { name: /Start enforcing/u }),
    );
    // The confirm button waits for the policy's impact summary (WEB-PADM-03).
    await screen.findByRole("grid", { name: "Impact by gateway" });
    await userEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Start enforcing",
      }),
    );

    expect(
      await screen.findByText(
        "You don't have permission to change platform policies",
      ),
    ).toBeTruthy();
    expect(operations.updatePolicy).toHaveBeenCalledTimes(1);
    expect(operations.updatePolicy).toHaveBeenCalledWith("policy-baseline", {
      enforcementMode: "enforce",
    });
  });

  it("shows a conflicted alert for a 409 delete", async () => {
    operations.deletePolicy.mockRejectedValue(
      new PlatformPolicyOperationError("conflicted"),
    );
    renderRoute("/admin/platform-policies/policy-baseline");
    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );
    await userEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );
    expect(
      await screen.findByText("This change conflicts with the current policy"),
    ).toBeTruthy();
  });

  // Verifies: WEB-PADM-11
  it("returns to the list after a successful delete", async () => {
    operations.deletePolicy.mockResolvedValue(undefined);
    const { router } = renderRoute("/admin/platform-policies/policy-baseline");
    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );
    await userEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/admin/platform-policies");
    });
    expect(operations.deletePolicy).toHaveBeenCalledWith("policy-baseline");
  });

  // Verifies: WEB-PADM-04.05, WEB-DATA-05.04
  it("keeps detail tabs and findings filters in the URL", async () => {
    const { router } = renderRoute(
      "/admin/platform-policies/policy-baseline?tab=findings",
    );
    await userEvent.click(
      await screen.findByRole("button", { name: "Would add defaults" }),
    );
    await waitFor(() => {
      expect(router.state.location.search).toBe(
        "?tab=findings&findings-outcome=would-add-defaults",
      );
    });
    expect(router.state.historyAction).toBe("REPLACE");
    await waitFor(() => {
      expect(operations.listFindings).toHaveBeenLastCalledWith(
        "policy-baseline",
        { order: "desc", outcome: "would-add-defaults", page: 1, size: 20 },
        expect.anything(),
      );
    });
    await userEvent.click(screen.getByRole("tab", { name: "Gateways" }));
    await waitFor(() => {
      expect(router.state.location.search).toBe(
        "?tab=gateways&findings-outcome=would-add-defaults",
      );
    });
    expect(router.state.historyAction).toBe("PUSH");

    await act(async () => {
      await router.navigate(-1);
    });

    expect(router.state.location.search).toBe(
      "?tab=findings&findings-outcome=would-add-defaults",
    );
    expect(
      await screen.findByRole("grid", {
        name: "Audit findings for this policy",
      }),
    ).toBeTruthy();
  });

  // Verifies: WEB-PADM-04.04
  it("orders the findings by time from the URL and pushes a sort change", async () => {
    const { router } = renderRoute(
      "/admin/platform-policies/policy-baseline?tab=findings&findings-order=asc",
    );
    await screen.findByRole("grid", { name: "Audit findings for this policy" });
    expect(operations.listFindings).toHaveBeenLastCalledWith(
      "policy-baseline",
      { order: "asc", page: 1, size: 20 },
      expect.anything(),
    );

    await userEvent.click(screen.getByRole("button", { name: "Time" }));

    await waitFor(() => {
      expect(router.state.location.search).toBe("?tab=findings");
    });
    expect(router.state.historyAction).toBe("PUSH");
    await waitFor(() => {
      expect(operations.listFindings).toHaveBeenLastCalledWith(
        "policy-baseline",
        { order: "desc", page: 1, size: 20 },
        expect.anything(),
      );
    });
  });

  // Verifies: WEB-PADM-04.05, WEB-DATA-05.04
  it("pushes a Gateways tab page and replaces a Gateways tab search", async () => {
    operations.listPolicyGateways.mockResolvedValue({
      ...baselineGatewaysPage(),
      total: 45,
    });
    const { router } = renderRoute(
      "/admin/platform-policies/policy-baseline?tab=gateways",
    );
    await screen.findByRole("link", { name: "payments-gateway" });
    const [nextPage] = screen.getAllByRole("button", {
      name: "Go to next page",
    });
    expect(nextPage).toBeDefined();
    await userEvent.click(nextPage as Element);

    await waitFor(() => {
      expect(router.state.location.search).toBe(
        "?tab=gateways&gateways-page=2",
      );
    });
    expect(router.state.historyAction).toBe("PUSH");
    await waitFor(() => {
      expect(operations.listPolicyGateways).toHaveBeenLastCalledWith(
        "policy-baseline",
        expect.objectContaining({ page: 2 }),
        expect.anything(),
      );
    });

    await act(async () => {
      await router.navigate(-1);
    });
    expect(router.state.location.search).toBe("?tab=gateways");

    await userEvent.type(
      screen.getByRole("textbox", { name: "Search gateways by name or ID" }),
      "pay",
    );
    await waitFor(() => {
      expect(router.state.location.search).toBe(
        "?tab=gateways&gateways-search=pay",
      );
    });
    expect(router.state.historyAction).toBe("REPLACE");
  });

  // Verifies: WEB-PADM-04.06
  it("replaces a Gateways tab page past the end with the last page", async () => {
    const items = baselineGatewaysPage().items;
    operations.listPolicyGateways.mockImplementation(
      (_policyId: string, request: { page: number; size: number }) =>
        Promise.resolve({
          items: request.page > 3 ? [] : items,
          page: request.page,
          size: request.size,
          total: 45,
        }),
    );
    const { router } = renderRoute(
      "/admin/platform-policies/policy-baseline?tab=gateways&gateways-page=40",
    );

    await waitFor(() => {
      expect(router.state.location.search).toBe(
        "?tab=gateways&gateways-page=3",
      );
    });
    expect(router.state.historyAction).toBe("REPLACE");
    expect(
      await screen.findByRole("link", { name: "payments-gateway" }),
    ).toBeTruthy();
    expect(operations.listPolicyGateways).toHaveBeenLastCalledWith(
      "policy-baseline",
      expect.objectContaining({ page: 3 }),
      expect.anything(),
    );
  });

  // Verifies: WEB-PADM-04.06
  it("replaces an Audit findings tab page past the end with the last page", async () => {
    operations.listFindings.mockImplementation(
      (_policyId: string, request: { page: number; size: number }) =>
        Promise.resolve({
          items: request.page > 1 ? [] : baselineFindings,
          page: request.page,
          size: request.size,
          total: 12,
        }),
    );
    const { router } = renderRoute(
      "/admin/platform-policies/policy-baseline?tab=findings&findings-page=5",
    );

    await waitFor(() => {
      expect(router.state.location.search).toBe("?tab=findings");
    });
    expect(router.state.historyAction).toBe("REPLACE");
    expect(await screen.findByText("lin.chen")).toBeTruthy();
  });

  // Verifies: WEB-PADM-04.08
  it("shows the findings count on the Overview tab and reads gateways only on their tab", async () => {
    operations.listFindings.mockResolvedValue({
      items: baselineFindings,
      page: 1,
      size: 20,
      total: 37,
    });
    renderRoute("/admin/platform-policies/policy-baseline");

    expect(
      await screen.findByRole("tab", { name: "Audit findings (37)" }),
    ).toBeTruthy();
    expect(operations.listFindings).toHaveBeenCalledTimes(1);
    expect(operations.listPolicyGateways).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole("tab", { name: "Gateways" }));

    expect(
      await screen.findByRole("link", { name: "payments-gateway" }),
    ).toBeTruthy();
    expect(operations.listPolicyGateways).toHaveBeenCalledTimes(1);
    expect(operations.listFindings).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-PADM-04.08
  it("shows no findings count until the findings total is known", async () => {
    const resolvers: ((total: number) => void)[] = [];
    operations.listFindings.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolvers.push((total) => {
            resolve({ items: baselineFindings, page: 1, size: 20, total });
          });
        }),
    );
    renderRoute("/admin/platform-policies/policy-baseline");

    expect(
      await screen.findByRole("tab", { name: "Audit findings" }),
    ).toBeTruthy();
    expect(screen.queryByRole("tab", { name: /\(0\)/u })).toBeNull();

    act(() => {
      for (const resolve of resolvers) {
        resolve(37);
      }
    });

    expect(
      await screen.findByRole("tab", { name: "Audit findings (37)" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-PADM-04.07
  it("replaces a Gateways tab load error with the rows after Retry", async () => {
    operations.listPolicyGateways.mockRejectedValueOnce(
      new PlatformPolicyOperationError("unavailable"),
    );
    renderRoute("/admin/platform-policies/policy-baseline?tab=gateways");

    expect(
      await screen.findByText("Couldn't load the gateways of this policy"),
    ).toBeTruthy();
    expect(
      screen.getByRole("heading", { level: 2, name: "Gateways" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Refresh gateways" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("combobox", { name: "Rollout condition" }),
    ).toBeTruthy();

    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(
      await screen.findByRole("link", { name: "payments-gateway" }),
    ).toBeTruthy();
    expect(
      screen.queryByText("Couldn't load the gateways of this policy"),
    ).toBeNull();
    expect(operations.listPolicyGateways).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-PADM-04.07
  it("keeps the Audit findings alert when Retry fails again", async () => {
    const title = "Couldn't load audit findings";
    operations.listFindings.mockRejectedValue(
      new PlatformPolicyOperationError("unavailable"),
    );
    renderRoute("/admin/platform-policies/policy-baseline?tab=findings");
    expect(await screen.findByText(title)).toBeTruthy();

    const rejecters: (() => void)[] = [];
    operations.listFindings.mockImplementation(
      () =>
        new Promise((_resolve, reject) => {
          rejecters.push(() => {
            reject(new PlatformPolicyOperationError("unavailable"));
          });
        }),
    );
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    // The alert stays, with Retry disabled, while the refetch is in flight.
    expect(screen.getByText(title)).toBeTruthy();
    const retrying = screen.getByRole("button", { name: /Retry/u });
    expect(retrying).toHaveProperty("disabled", true);

    act(() => {
      for (const reject of rejecters) {
        reject();
      }
    });

    await waitFor(() => {
      const retry = screen.getByRole("button", { name: "Retry" });
      expect(retry).toHaveProperty("disabled", false);
    });
    expect(screen.getByText(title)).toBeTruthy();
    expect(
      screen.getByRole("heading", { level: 2, name: "Audit findings" }),
    ).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Audit findings" })).toBeTruthy();
  });

  // Verifies: WEB-PADM-14.01
  it("shows a Policy deleted toast on the list after a delete", async () => {
    operations.deletePolicy.mockResolvedValue(undefined);
    const { router } = renderRoute("/admin/platform-policies/policy-baseline");
    await deleteBaselinePolicy();

    const toastTitle = await screen.findByText(
      "Policy sandbox-resource-baseline deleted",
    );
    expect(router.state.location.pathname).toBe("/admin/platform-policies");
    expect(router.state.location.state).toEqual({
      deletedPolicyName: "sandbox-resource-baseline",
    });
    expect(toastTitle.closest('[aria-live="polite"]')).not.toBeNull();
    const closeButton = screen.getByRole("button", {
      name: "Close notification",
    });
    expect(toastTitle.contains(document.activeElement)).toBe(false);
    expect(document.activeElement).not.toBe(closeButton);
    expect(operations.deletePolicy).toHaveBeenCalledWith("policy-baseline");
  });

  // Verifies: WEB-PADM-14.02
  it("clears the delete result from navigation state when the toast closes", async () => {
    operations.deletePolicy.mockResolvedValue(undefined);
    const { router } = renderRoute("/admin/platform-policies/policy-baseline");
    await deleteBaselinePolicy();
    await screen.findByText("Policy sandbox-resource-baseline deleted");

    await userEvent.click(
      screen.getByRole("button", { name: "Close notification" }),
    );

    await waitFor(() => {
      expect(router.state.location.state).toBeNull();
    });
    expect(router.state.location.pathname).toBe("/admin/platform-policies");
    expect(
      screen.queryByText("Policy sandbox-resource-baseline deleted"),
    ).toBeNull();
  });

  // Verifies: WEB-PADM-14.02
  it("clears the delete result from navigation state when the toast times out", async () => {
    vi.useFakeTimers({
      shouldAdvanceTime: true,
      toFake: ["setTimeout", "clearTimeout"],
    });
    const { router } = renderRoute({
      pathname: "/admin/platform-policies",
      state: { deletedPolicyName: "sandbox-resource-baseline" },
    });
    expect(
      await screen.findByText("Policy sandbox-resource-baseline deleted"),
    ).toBeTruthy();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });

    await waitFor(() => {
      expect(router.state.location.state).toBeNull();
    });
    expect(
      screen.queryByText("Policy sandbox-resource-baseline deleted"),
    ).toBeNull();
  });

  // Verifies: WEB-PADM-14.03
  it("stays on the detail view without a toast when a delete is denied", async () => {
    operations.deletePolicy.mockRejectedValue(
      new PlatformPolicyOperationError("denied"),
    );
    const { router } = renderRoute("/admin/platform-policies/policy-baseline");
    await deleteBaselinePolicy();

    expect(
      await screen.findByText(
        "You don't have permission to change platform policies",
      ),
    ).toBeTruthy();
    expect(router.state.location.pathname).toBe(
      "/admin/platform-policies/policy-baseline",
    );
    expect(
      screen.queryByText("Policy sandbox-resource-baseline deleted"),
    ).toBeNull();
  });

  // Verifies: WEB-PADM-02.03
  it("filters the list through the URL", async () => {
    const { router } = renderRoute("/admin/platform-policies");
    await userEvent.type(
      await screen.findByRole("textbox", { name: "Filter policies by name" }),
      "gpu",
    );
    await waitFor(() => {
      expect(router.state.location.search).toBe("?q=gpu");
    });
    expect(router.state.historyAction).toBe("REPLACE");
    expect(
      screen.queryByRole("link", { name: "sandbox-resource-baseline" }),
    ).toBeNull();
    expect(operations.listPolicies).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-PADM-02.03, WEB-PADM-02.04
  it("sorts and pages the list in the browser and pushes each change", async () => {
    operations.listPolicies.mockResolvedValue(manyPlatformPolicies(25, 5));
    const { router } = renderRoute("/admin/platform-policies?size=10");
    const table = await screen.findByRole("grid", {
      name: "Platform policies",
    });
    expect(within(table).getByRole("link", { name: "policy-10" })).toBeTruthy();

    await userEvent.click(
      within(table).getByRole("button", {
        name: "Would reject, last 24 hours",
      }),
    );
    await waitFor(() => {
      expect(router.state.location.search).toBe("?size=10&sort=would_reject");
    });
    expect(router.state.historyAction).toBe("PUSH");

    const [nextPage] = screen.getAllByRole("button", {
      name: "Go to next page",
    });
    expect(nextPage).toBeDefined();
    await userEvent.click(nextPage as Element);
    await waitFor(() => {
      expect(router.state.location.search).toBe(
        "?size=10&sort=would_reject&page=2",
      );
    });
    expect(router.state.historyAction).toBe("PUSH");

    await act(async () => {
      await router.navigate(-1);
    });
    expect(router.state.location.search).toBe("?size=10&sort=would_reject");
    expect(operations.listPolicies).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-PADM-02.03
  it("replaces a list page past the end with the last page", async () => {
    operations.listPolicies.mockResolvedValue(manyPlatformPolicies(25, 5));
    const { router } = renderRoute("/admin/platform-policies?size=10&page=9");

    await waitFor(() => {
      expect(router.state.location.search).toBe("?size=10&page=3");
    });
    expect(router.state.historyAction).toBe("REPLACE");
    expect(await screen.findByRole("link", { name: "policy-25" })).toBeTruthy();
  });
});
