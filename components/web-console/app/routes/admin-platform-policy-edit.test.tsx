import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { PlatformPolicyOperationError } from "../application/platform-policies/platform-policy-types";
import type { CedarCodeEditorProps } from "../features/platform-policies/cedar-code-editor";
import { validEvaluation } from "../features/platform-policies/fixtures/platform-policy-editor-fixtures";
import {
  baselinePolicy,
  platformPolicySettings,
} from "../features/platform-policies/fixtures/platform-policy-fixtures";
import { englishMessages } from "../i18n/catalog";
import EditPlatformPolicyRoute from "./admin-platform-policy-edit";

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
// Monaco cannot run in jsdom; the wrapper is replaced by a plain text area.
vi.mock("../features/platform-policies/cedar-code-editor", () => ({
  CedarCodeEditor: ({ ariaLabel, code, onChange }: CedarCodeEditorProps) => (
    <textarea
      aria-label={ariaLabel}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      value={code}
    />
  ),
}));

const editPath = "/admin/platform-policies/policy-baseline/edit";
const LIST_PAGE = "Platform policies list";

function renderRoute() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: <p>{LIST_PAGE}</p>,
        path: "/admin/platform-policies",
      },
      {
        element: <EditPlatformPolicyRoute />,
        path: "/admin/platform-policies/:policyId/edit",
      },
    ],
    { initialEntries: [editPath] },
  );
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { router };
}

beforeEach(() => {
  vi.clearAllMocks();
  getSession.mockResolvedValue({
    authEnabled: true,
    authenticated: true,
    roles: [],
  });
  operations.checkAccess.mockResolvedValue("authorized");
  operations.getSettings.mockResolvedValue(platformPolicySettings("audit"));
  operations.getPolicy.mockResolvedValue(baselinePolicy());
  operations.evaluatePolicy.mockResolvedValue(validEvaluation);
});

describe("edit platform policy route", () => {
  // Verifies: WEB-PADM-17
  it("shows a labelled spinner while the policy loads", async () => {
    operations.getPolicy.mockReturnValue(new Promise(() => undefined));
    renderRoute();

    expect(
      await screen.findByRole("progressbar", { name: "Loading policy" }),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Save changes" })).toBeNull();
  });

  // Verifies: WEB-PADM-17.01
  it("shows not found without Retry and links back to the list", async () => {
    operations.getPolicy.mockRejectedValue(
      new PlatformPolicyOperationError("not-found"),
    );
    const { router } = renderRoute();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Policy not found",
      }),
    ).toBeTruthy();
    expect(screen.getByText("It may have been deleted.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Save changes" })).toBeNull();

    await userEvent.click(
      screen.getByRole("link", { name: "Back to platform policies" }),
    );

    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/admin/platform-policies");
    });
    expect(screen.getByText(LIST_PAGE)).toBeTruthy();
  });

  // Verifies: WEB-PADM-17.02
  it("offers Retry and a way back on a load error, then shows the editor", async () => {
    operations.getPolicy.mockRejectedValueOnce(
      new PlatformPolicyOperationError("unavailable"),
    );
    renderRoute();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Couldn't load the policy",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText("Check your connection and try again."),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Back to platform policies" }),
    ).toHaveProperty("pathname", "/admin/platform-policies");
    const retry = screen.getByRole("button", { name: "Retry" });
    expect(retry).toHaveProperty("disabled", false);

    await userEvent.click(retry);

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Edit sandbox-resource-baseline",
      }),
    ).toBeTruthy();
    const name = screen.getByRole("textbox", { name: "Name" });
    expect(name).toHaveProperty("value", "sandbox-resource-baseline");
    expect(operations.getPolicy).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-PADM-17.02
  it("keeps the load error on screen while Retry runs", async () => {
    const pending = new Promise<never>(() => undefined);
    operations.getPolicy.mockRejectedValueOnce(
      new PlatformPolicyOperationError("unavailable"),
    );
    operations.getPolicy.mockReturnValueOnce(pending);
    renderRoute();

    await userEvent.click(await screen.findByRole("button", { name: "Retry" }));

    expect(operations.getPolicy).toHaveBeenCalledTimes(2);
    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Couldn't load the policy",
      }),
    ).toBeTruthy();
    // The pending button adds its spinner text to the accessible name.
    const retry = screen.getByRole("button", { name: /Retry/ });
    expect(retry).toHaveProperty("disabled", true);
    expect(
      screen.queryByRole("progressbar", { name: "Loading policy" }),
    ).toBeNull();
  });

  // Verifies: WEB-PADM-17
  it("chooses the state from the failure kind, not the error text", async () => {
    operations.getPolicy.mockRejectedValue(
      new PlatformPolicyOperationError("unknown", { reason: "404 not found" }),
    );
    renderRoute();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "Couldn't load the policy",
      }),
    ).toBeTruthy();
    expect(screen.queryByText("Policy not found")).toBeNull();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  // Verifies: WEB-PADM-01, WEB-PADM-17
  it("keeps the no-access state without reading the policy", async () => {
    operations.checkAccess.mockResolvedValue("denied");
    renderRoute();

    expect(
      await screen.findByRole("heading", {
        level: 1,
        name: "You don't have access to platform policies",
      }),
    ).toBeTruthy();
    expect(operations.getPolicy).not.toHaveBeenCalled();
  });
});
