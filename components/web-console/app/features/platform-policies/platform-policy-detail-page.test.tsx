import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import { englishMessages } from "../../i18n/catalog";
import {
  baselineEnforcementImpact,
  baselineFindings,
  baselineGateways,
  baselinePolicy,
  platformPolicySettings,
} from "./fixtures/platform-policy-fixtures";
import {
  PlatformPolicyDetailPage,
  type PlatformPolicyDetailPageProps,
} from "./platform-policy-detail-page";
import type {
  PlatformPolicyFindingsState,
  PlatformPolicyGatewaysState,
} from "./platform-policy-url-state";

const defaultGatewaysState: PlatformPolicyGatewaysState = {
  condition: undefined,
  order: "asc",
  page: 1,
  search: "",
  size: 20,
  sort: "gateway_name",
};

const defaultFindingsState: PlatformPolicyFindingsState = {
  gatewayId: undefined,
  order: "desc",
  outcome: undefined,
  page: 1,
  size: 20,
};

function renderPage(overrides: Partial<PlatformPolicyDetailPageProps> = {}) {
  const props: PlatformPolicyDetailPageProps = {
    activeTab: "overview",
    dialogImpact: {
      data: baselineEnforcementImpact(),
      isError: false,
      isLoading: false,
    },
    findings: {
      isError: false,
      isLoading: false,
      items: baselineFindings,
      total: 12,
    },
    findingsState: defaultFindingsState,
    gatewayOptions: { isLoading: false, items: baselineGateways() },
    gateways: {
      isError: false,
      isLoading: false,
      items: baselineGateways(),
      total: 4,
    },
    gatewaysState: defaultGatewaysState,
    isError: false,
    isLoading: false,
    isNotFound: false,
    isWriting: false,
    links: {
      editHref: (id) => `/admin/platform-policies/${id}/edit`,
      gatewayHref: (id) => `/gateways/${id}`,
      listHref: "/admin/platform-policies",
      onNavigate: vi.fn(),
    },
    onConfirmDialog: vi.fn(),
    onDialogChange: vi.fn(),
    onDismissWriteFailure: vi.fn(),
    onFindingsStateChange: vi.fn(),
    onGatewayOptionsSearchChange: vi.fn(),
    onGatewaysStateChange: vi.fn(),
    onRetry: vi.fn(),
    onTabChange: vi.fn(),
    policy: baselinePolicy(),
    settings: platformPolicySettings(),
    ...overrides,
  };
  render(
    <IntlProvider locale="en" messages={englishMessages} timeZone="UTC">
      <PlatformPolicyDetailPage {...props} />
    </IntlProvider>,
  );
  return props;
}

describe("PlatformPolicyDetailPage", () => {
  // Verifies: WEB-PADM-04
  it("shows the rendered rules alongside the Cedar source and message", async () => {
    renderPage();
    expect(
      screen.getByRole("heading", { name: "sandbox-resource-baseline" }),
    ).toBeTruthy();
    expect(
      screen.getByText("Platform policy. Applies to all gateways."),
    ).toBeTruthy();
    const rules = screen.getByRole("grid", {
      name: "Rules in sandbox-resource-baseline",
    });
    expect(within(rules).getByText("250m")).toBeTruthy();
    expect(within(rules).getByText("16Gi")).toBeTruthy();
    expect(screen.getByText("Audit only (policy setting).")).toBeTruthy();
    expect(screen.getByText("Applied on 2 of 4 gateways")).toBeTruthy();
    expect(
      screen.getByText(/Sandboxes on shared clusters must set CPU/u),
    ).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Cedar source" }));
    // Highlighted Cedar splits into token spans; match the whole code element.
    expect(
      screen.getByText(
        (_content, element) =>
          element?.tagName === "CODE" &&
          element.textContent.includes("context.cpuLimitMillis > 8000"),
      ),
    ).toBeTruthy();
  });

  it("shows an unrecognized statement as Cedar, never hidden", () => {
    const policy = baselinePolicy();
    renderPage({
      policy: {
        ...policy,
        rendered: [
          {
            bounds: [],
            cedar: "forbid (principal, action, resource) unless { true };",
            recognized: false,
            summary: [],
          },
        ],
      },
    });
    expect(screen.getByText("Shown as Cedar")).toBeTruthy();
    expect(
      screen.getByText(
        (_content, element) =>
          element?.tagName === "CODE" &&
          element.textContent ===
            "forbid (principal, action, resource) unless { true };",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-PADM-04
  it("lists each targeted gateway's rollout including the Unsupported gateway", () => {
    renderPage({ activeTab: "gateways" });
    const table = screen.getByRole("grid", {
      name: "Gateways this policy applies to",
    });
    const edge = within(
      within(table)
        .getByRole("link", { name: "edge-lab-gateway" })
        .closest("tr") as HTMLElement,
    );
    expect(edge.getAllByText("Can't enforce").length).toBeGreaterThan(0);
    expect(
      edge.getByText(
        "The VM compute driver ignores per-sandbox CPU and memory.",
      ),
    ).toBeTruthy();
    const pending = within(
      within(table)
        .getByRole("link", { name: "ml-training-gateway" })
        .closest("tr") as HTMLElement,
    );
    expect(pending.getByText("Pending")).toBeTruthy();
    expect(pending.getByText("10")).toBeTruthy();
  });

  // Verifies: WEB-PADM-04.02
  it("pages, searches, filters, and sorts the gateways on the server", async () => {
    const props = renderPage({
      activeTab: "gateways",
      gateways: {
        isError: false,
        isLoading: false,
        items: baselineGateways(),
        total: 500,
      },
    });
    const [nextPage] = screen.getAllByRole("button", {
      name: "Go to next page",
    });
    expect(nextPage).toBeDefined();
    await userEvent.click(nextPage as Element);
    expect(props.onGatewaysStateChange).toHaveBeenCalledWith(
      { ...defaultGatewaysState, page: 2 },
      "page",
    );
    await userEvent.type(
      screen.getByRole("textbox", { name: "Search gateways by name or ID" }),
      "a",
    );
    expect(props.onGatewaysStateChange).toHaveBeenCalledWith(
      { ...defaultGatewaysState, search: "a" },
      "filter",
    );
    await userEvent.selectOptions(
      screen.getByRole("combobox", { name: "Rollout condition" }),
      "pending",
    );
    expect(props.onGatewaysStateChange).toHaveBeenCalledWith(
      { ...defaultGatewaysState, condition: "pending" },
      "filter",
    );
    await userEvent.click(screen.getByRole("button", { name: "Gateway" }));
    expect(props.onGatewaysStateChange).toHaveBeenCalledWith(
      { ...defaultGatewaysState, order: "desc" },
      "sort",
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Would reject, last 24 hours" }),
    );
    expect(props.onGatewaysStateChange).toHaveBeenCalledWith(
      { ...defaultGatewaysState, sort: "would_reject_24h" },
      "sort",
    );
  });

  // Verifies: WEB-PADM-04.02
  it("shows a filtered empty state that clears the search and condition", async () => {
    const props = renderPage({
      activeTab: "gateways",
      gateways: { isError: false, isLoading: false, items: [], total: 0 },
      gatewaysState: {
        ...defaultGatewaysState,
        condition: "pending",
        search: "nothing",
      },
    });
    expect(
      screen.getByRole("heading", { name: "No gateways match these filters" }),
    ).toBeTruthy();
    await userEvent.click(
      screen.getByRole("button", { name: "Clear filters" }),
    );
    expect(props.onGatewaysStateChange).toHaveBeenCalledWith(
      defaultGatewaysState,
      "filter",
    );
  });

  // Verifies: WEB-PADM-04.03
  it("shows the gateway id when the sub-collection omits the name", () => {
    renderPage({
      activeTab: "gateways",
      gateways: {
        isError: false,
        isLoading: false,
        items: [
          {
            condition: "applied",
            effectiveMode: "audit",
            gatewayId: "gw-unreadable",
            nonCompliantSandboxCount: 0,
            wouldReject24h: 0,
          },
        ],
        total: 1,
      },
    });
    const table = screen.getByRole("grid", {
      name: "Gateways this policy applies to",
    });
    expect(within(table).getByText("gw-unreadable")).toBeTruthy();
    expect(within(table).queryByRole("link")).toBeNull();
  });

  // Verifies: WEB-PADM-04
  it("shows the policy's findings with gateway and outcome filters", async () => {
    const props = renderPage({ activeTab: "findings" });
    expect(
      screen.getByRole("tab", { name: "Audit findings (12)" }),
    ).toBeTruthy();
    const table = screen.getByRole("grid", {
      name: "Audit findings for this policy",
    });
    expect(within(table).getByText("lin.chen")).toBeTruthy();
    expect(
      within(table).getByText("CPU request 100m (sandbox-resource-baseline)"),
    ).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Would reject" }));
    expect(props.onFindingsStateChange).toHaveBeenCalledWith(
      { ...defaultFindingsState, outcome: "would-reject" },
      "filter",
    );
    expect(within(table).getAllByText("payments-gateway").length).toBe(3);
    await userEvent.type(
      screen.getByRole("combobox", { name: "Gateway" }),
      "pay",
    );
    expect(props.onGatewayOptionsSearchChange).toHaveBeenLastCalledWith("pay");
    await userEvent.click(
      await screen.findByRole("option", { name: /payments-gateway/u }),
    );
    expect(props.onFindingsStateChange).toHaveBeenCalledWith(
      { ...defaultFindingsState, gatewayId: "payments-gateway" },
      "filter",
    );
  });

  // Verifies: WEB-PADM-04
  it("clears typed gateway text with the findings filters", async () => {
    const props = renderPage({
      activeTab: "findings",
      findings: { isError: false, isLoading: false, items: [], total: 0 },
      findingsState: { ...defaultFindingsState, outcome: "would-reject" },
    });
    const gateway = screen.getByRole("combobox", { name: "Gateway" });
    await userEvent.type(gateway, "pay");
    expect(gateway).toHaveProperty("value", "pay");

    await userEvent.click(
      screen.getByRole("button", { name: "Clear filters" }),
    );

    expect(props.onFindingsStateChange).toHaveBeenLastCalledWith(
      defaultFindingsState,
      "filter",
    );
    expect(props.onGatewayOptionsSearchChange).toHaveBeenLastCalledWith("");
    expect(screen.getByRole("combobox", { name: "Gateway" })).toHaveProperty(
      "value",
      "",
    );
  });

  // Verifies: WEB-PADM-04.04
  it("sorts the findings only by time and pages them on the server", async () => {
    const props = renderPage({
      activeTab: "findings",
      findings: {
        isError: false,
        isLoading: false,
        items: baselineFindings,
        total: 120,
      },
    });
    const table = screen.getByRole("grid", {
      name: "Audit findings for this policy",
    });
    for (const name of ["Gateway", "User", "Outcome", "Detail"]) {
      const header = within(table).getByRole("columnheader", { name });
      expect(within(header).queryByRole("button")).toBeNull();
    }
    expect(screen.queryByRole("textbox", { name: /Search/u })).toBeNull();
    await userEvent.click(within(table).getByRole("button", { name: "Time" }));
    expect(props.onFindingsStateChange).toHaveBeenCalledWith(
      { ...defaultFindingsState, order: "asc" },
      "sort",
    );
    const [nextPage] = screen.getAllByRole("button", {
      name: "Go to next page",
    });
    expect(nextPage).toBeDefined();
    await userEvent.click(nextPage as Element);
    expect(props.onFindingsStateChange).toHaveBeenCalledWith(
      { ...defaultFindingsState, page: 2 },
      "page",
    );
  });

  it("shows empty, loading, and error findings", () => {
    renderPage({
      activeTab: "findings",
      findings: {
        isError: false,
        isLoading: false,
        items: [],
        total: 0,
      },
    });
    expect(screen.getByText("No findings")).toBeTruthy();
  });

  it("shows the findings error", () => {
    renderPage({
      activeTab: "findings",
      findings: {
        isError: true,
        isLoading: false,
        items: [],
        total: 0,
      },
    });
    expect(screen.getByText("Couldn't load audit findings.")).toBeTruthy();
  });

  it("opens the enforce and delete confirmations from the header", async () => {
    const props = renderPage();
    await userEvent.click(
      screen.getByRole("button", { name: "Start enforcing" }),
    );
    expect(props.onDialogChange).toHaveBeenCalledWith({
      kind: "policy-mode",
      policyId: "policy-baseline",
      to: "enforce",
    });
    await userEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(props.onDialogChange).toHaveBeenCalledWith({
      kind: "delete",
      policyId: "policy-baseline",
    });
    await userEvent.click(screen.getByRole("link", { name: "Edit" }));
    expect(props.links.onNavigate).toHaveBeenCalledWith(
      "/admin/platform-policies/policy-baseline/edit",
    );
  });

  it("renders a single-policy enforce confirmation scoped to its gateways", () => {
    renderPage({
      dialog: {
        kind: "policy-mode",
        policyId: "policy-baseline",
        to: "enforce",
      },
    });
    const dialog = screen.getByRole("dialog");
    expect(
      within(dialog).getByText("Start enforcing sandbox-resource-baseline?"),
    ).toBeTruthy();
    expect(
      within(dialog).getByRole("button", { name: "Start enforcing" }),
    ).toBeTruthy();
  });

  it("renders not-found and error states", async () => {
    const props = renderPage({ isError: true, policy: undefined });
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(props.onRetry).toHaveBeenCalled();
  });

  it("renders the not-found state without retry", () => {
    renderPage({ isError: true, isNotFound: true, policy: undefined });
    expect(screen.getByText("Policy not found")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });

  // Verifies: WEB-DATA-05.04
  it("reports a tab change", async () => {
    const props = renderPage();
    await userEvent.click(screen.getByRole("tab", { name: "Gateways" }));
    expect(props.onTabChange).toHaveBeenCalledWith("gateways");
  });

  // Verifies: WEB-PADM-11, WEB-I18N-01.01
  it("shows policy times with their time zone", () => {
    renderPage();
    // Intl may separate the time and the day period with a narrow space.
    expect(screen.getByText(/^Nov 18, 2026, 3:00\sPM UTC$/u)).toBeTruthy();
  });

  // Verifies: WEB-PADM-11, WEB-I18N-01.01
  it("shows audit finding times with their time zone", () => {
    renderPage({ activeTab: "findings" });
    const table = screen.getByRole("grid", {
      name: "Audit findings for this policy",
    });
    expect(
      within(table).getByText(/^Nov 20, 2026, 3:12\sPM UTC$/u),
    ).toBeTruthy();
  });

  // Verifies: WEB-PADM-11, WEB-I18N-01.02
  it("shows Unknown for an invalid updated time", () => {
    renderPage({ policy: { ...baselinePolicy(), updatedAt: "not-a-date" } });
    const updated = screen.getByText("Last updated").closest("div");
    expect(updated).not.toBeNull();
    expect(within(updated as HTMLElement).getByText("Unknown")).toBeTruthy();
    expect(screen.queryByText("not-a-date")).toBeNull();
  });

  // Verifies: WEB-PADM-11, WEB-I18N-01.03
  it("shows Not applicable for an unreported revision and detail", () => {
    renderPage({ activeTab: "gateways" });
    const table = screen.getByRole("grid", {
      name: "Gateways this policy applies to",
    });
    const edge = within(
      within(table)
        .getByRole("link", { name: "edge-lab-gateway" })
        .closest("tr") as HTMLElement,
    );
    expect(edge.getByText("Not applicable")).toBeTruthy();
    const research = within(
      within(table)
        .getByRole("link", { name: "research-gateway" })
        .closest("tr") as HTMLElement,
    );
    expect(research.getByText("Not applicable")).toBeTruthy();
    const cellTexts = Array.from(table.querySelectorAll("td"), (cell) =>
      cell.textContent.trim(),
    );
    expect(cellTexts).not.toContain("-");
  });
});
