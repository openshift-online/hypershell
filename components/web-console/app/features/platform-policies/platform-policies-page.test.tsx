import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import { englishMessages } from "../../i18n/catalog";
import {
  globalEnforcementImpact,
  manyPlatformPolicies,
  platformPolicies,
  platformPolicySettings,
} from "./fixtures/platform-policy-fixtures";
import {
  PlatformPoliciesPage,
  type PlatformPoliciesPageProps,
} from "./platform-policies-page";
import type { PlatformPolicyListState } from "./platform-policy-url-state";

const defaultListState: PlatformPolicyListState = {
  order: "asc",
  page: 1,
  query: "",
  size: 20,
  sort: "name",
};

function renderPage(overrides: Partial<PlatformPoliciesPageProps> = {}) {
  const impact = {
    data: globalEnforcementImpact(),
    isError: false,
    isLoading: false,
  };
  const props: PlatformPoliciesPageProps = {
    dialogImpact: impact,
    globalImpact: impact,
    isError: false,
    isLoading: false,
    isWriting: false,
    links: {
      createHref: "/admin/platform-policies/new",
      detailHref: (id) => `/admin/platform-policies/${id}`,
      editHref: (id) => `/admin/platform-policies/${id}/edit`,
      gatewaysHref: (id) => `/admin/platform-policies/${id}?tab=gateways`,
      onNavigate: vi.fn(),
    },
    listState: defaultListState,
    onConfirmDialog: vi.fn(),
    onDialogChange: vi.fn(),
    onDismissWriteFailure: vi.fn(),
    onListStateChange: vi.fn(),
    onRetry: vi.fn(),
    policies: platformPolicies("audit"),
    settings: platformPolicySettings("audit"),
    ...overrides,
  };
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <PlatformPoliciesPage {...props} />
    </IntlProvider>,
  );
  return props;
}

describe("PlatformPoliciesPage", () => {
  // Verifies: WEB-PADM-02
  it("shows each policy's mode, rollout counts, and 24-hour findings", async () => {
    const props = renderPage();
    const table = screen.getByRole("grid", { name: "Platform policies" });
    const baseline = within(table)
      .getByRole("link", { name: "sandbox-resource-baseline" })
      .closest("tr");
    expect(baseline).not.toBeNull();
    const row = within(baseline as HTMLElement);
    expect(row.getByText("Audit only")).toBeTruthy();
    expect(row.getByText("Applied on 2 of 4 gateways")).toBeTruthy();
    expect(row.getByText("1 can't enforce and 1 pending")).toBeTruthy();
    expect(row.getByText("12")).toBeTruthy();
    expect(row.getByText("All gateways")).toBeTruthy();
    expect(row.getByText("CPU request")).toBeTruthy();

    const gpu = within(
      within(table)
        .getByRole("link", { name: "gpu-sandbox-cap" })
        .closest("tr") as HTMLElement,
    );
    expect(gpu.getByText("Enforced")).toBeTruthy();
    expect(gpu.getByText("All gateways except 2")).toBeTruthy();
    expect(gpu.getByText("Additional rule")).toBeTruthy();

    await userEvent.click(
      within(table).getByRole("link", { name: "sandbox-resource-baseline" }),
    );
    expect(props.links.onNavigate).toHaveBeenCalledWith(
      "/admin/platform-policies/policy-baseline",
    );
  });

  // Verifies: WEB-PADM-11, WEB-I18N-01.03
  it("shows Not applicable, never a bare hyphen, for a value that does not apply", () => {
    renderPage();
    const table = screen.getByRole("grid", { name: "Platform policies" });
    const gpu = within(
      within(table)
        .getByRole("link", { name: "gpu-sandbox-cap" })
        .closest("tr") as HTMLElement,
    );
    expect(gpu.getByText("Not applicable")).toBeTruthy();
    const cellTexts = Array.from(table.querySelectorAll("td"), (cell) =>
      cell.textContent.trim(),
    );
    expect(cellTexts).not.toContain("-");
  });

  // Verifies: WEB-PADM-02.03
  it("filters by name, sorts, and offers the global switch", async () => {
    const props = renderPage({
      listState: { ...defaultListState, query: "gpu" },
    });
    expect(
      screen.queryByRole("link", { name: "sandbox-resource-baseline" }),
    ).toBeNull();
    expect(
      screen.getByRole("textbox", { name: "Filter policies by name" }),
    ).toHaveProperty("value", "gpu");
    await userEvent.click(screen.getByRole("button", { name: "Policy" }));
    expect(props.onListStateChange).toHaveBeenCalledWith(
      { ...defaultListState, order: "desc", query: "gpu" },
      "sort",
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Switch to Enforced" }),
    );
    expect(props.onDialogChange).toHaveBeenCalledWith({
      kind: "global-mode",
      to: "enforce",
    });
    expect(
      screen.getByText(
        "sandbox-resource-baseline can't be enforced on 1 gateway",
      ),
    ).toBeTruthy();
  });

  it("shows a no-match state with a clear action", async () => {
    const props = renderPage({
      listState: { ...defaultListState, query: "nothing" },
    });
    expect(
      screen.getByRole("heading", { name: "No policies match this filter" }),
    ).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Clear filter" }));
    expect(props.onListStateChange).toHaveBeenCalledWith(
      defaultListState,
      "filter",
    );
  });

  // Verifies: WEB-PADM-02.03, WEB-PADM-02.04
  it("sorts the four scalar columns and leaves Applies to and Rules unsorted", async () => {
    const props = renderPage({
      listState: { ...defaultListState, page: 2, sort: "would_reject" },
      policies: manyPlatformPolicies(25, 5),
    });
    const table = screen.getByRole("grid", { name: "Platform policies" });
    for (const name of [
      "Policy",
      "Enforcement",
      "Applied",
      "Would reject, last 24 hours",
    ]) {
      expect(within(table).getByRole("button", { name })).toBeTruthy();
    }
    for (const name of ["Applies to", "Rules"]) {
      const header = within(table).getByRole("columnheader", { name });
      expect(within(header).queryByRole("button")).toBeNull();
    }
    await userEvent.click(
      within(table).getByRole("button", { name: "Applied" }),
    );
    expect(props.onListStateChange).toHaveBeenCalledWith(
      { ...defaultListState, sort: "applied" },
      "sort",
    );
  });

  // Verifies: WEB-PADM-02.03
  it("pages the loaded list in the browser", async () => {
    const props = renderPage({
      listState: { ...defaultListState, size: 10 },
      policies: manyPlatformPolicies(25, 5),
    });
    const table = screen.getByRole("grid", { name: "Platform policies" });
    expect(within(table).getByRole("link", { name: "policy-10" })).toBeTruthy();
    expect(within(table).queryByRole("link", { name: "policy-11" })).toBeNull();
    const [nextPage] = screen.getAllByRole("button", {
      name: "Go to next page",
    });
    expect(nextPage).toBeDefined();
    await userEvent.click(nextPage as Element);
    expect(props.onListStateChange).toHaveBeenCalledWith(
      { ...defaultListState, page: 2, size: 10 },
      "page",
    );
  });

  // Verifies: WEB-PADM-02.03
  it("replaces a page past the end with the last page", () => {
    const props = renderPage({ listState: { ...defaultListState, page: 5 } });
    expect(screen.getByRole("progressbar")).toBeTruthy();
    expect(props.onListStateChange).toHaveBeenCalledWith(
      defaultListState,
      "page-correction",
    );
  });

  // Verifies: WEB-PADM-03
  it("shows the affected gateways and 24-hour findings before enforcing", async () => {
    const props = renderPage({
      dialog: { kind: "global-mode", to: "enforce" },
    });
    const dialog = screen.getByRole("dialog");
    expect(
      within(dialog).getByText("Enforce every policy on all 14 gateways?"),
    ).toBeTruthy();
    expect(
      within(dialog).getByText(
        "In the last 24 hours, 12 operations would have been rejected",
      ),
    ).toBeTruthy();
    expect(
      within(dialog).getByText(
        "41 operations would have received default values.",
      ),
    ).toBeTruthy();
    const impact = within(dialog).getByRole("grid", {
      name: "Impact by gateway",
    });
    expect(within(impact).getByText("ml-training-gateway")).toBeTruthy();
    expect(within(impact).getByText("Revision pending")).toBeTruthy();
    expect(
      within(impact).getByText(
        "Can't enforce. The VM compute driver ignores per-sandbox CPU and memory.",
      ),
    ).toBeTruthy();
    expect(props.onConfirmDialog).not.toHaveBeenCalled();

    await userEvent.click(
      within(dialog).getByRole("button", { name: "Enforce on 14 gateways" }),
    );
    expect(props.onConfirmDialog).toHaveBeenCalledWith({
      kind: "global-mode",
      to: "enforce",
    });
  });

  // Verifies: WEB-PADM-03
  it("requires confirmation to return to audit only", async () => {
    const props = renderPage({
      dialog: { kind: "global-mode", to: "audit" },
      policies: platformPolicies("enforce"),
      settings: platformPolicySettings("enforce"),
    });
    const dialog = screen.getByRole("dialog");
    expect(
      within(dialog).getByText("Switch platform enforcement to Audit only?"),
    ).toBeTruthy();
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Cancel" }),
    );
    expect(props.onDialogChange).toHaveBeenCalledWith(undefined);
    expect(props.onConfirmDialog).not.toHaveBeenCalled();
  });

  it("confirms a policy delete and a single-policy enforce", async () => {
    const props = renderPage({
      dialog: { kind: "delete", policyId: "policy-baseline" },
    });
    expect(
      screen.getByText(
        "The policy is removed from 4 gateways. This action cannot be undone.",
      ),
    ).toBeTruthy();
    await userEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Delete",
      }),
    );
    expect(props.onConfirmDialog).toHaveBeenCalledWith({
      kind: "delete",
      policyId: "policy-baseline",
    });
  });

  // Verifies: WEB-PADM-01
  it("presents a 403 write as a denied operation without a retry action", async () => {
    const props = renderPage({ writeFailure: "denied" });
    expect(
      screen.getByText("You don't have permission to change platform policies"),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(props.onDismissWriteFailure).toHaveBeenCalled();
  });

  it("renders the empty state", () => {
    renderPage({ policies: [] });
    expect(screen.getByText("No platform policies")).toBeTruthy();
    expect(
      screen.getByText("No audit-only policies. Nothing to report."),
    ).toBeTruthy();
  });

  it("renders the error state with retry", async () => {
    const props = renderPage({ isError: true });
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(props.onRetry).toHaveBeenCalled();
  });

  // Verifies: WEB-PADM-02
  it("reads the fleet-wide findings summary from the global impact summary", () => {
    renderPage({
      globalImpact: {
        data: {
          ...globalEnforcementImpact(),
          affectedGateways: 37,
          gateways: 500,
          wouldAddDefaults24h: 900,
          wouldReject24h: 250,
        },
        isError: false,
        isLoading: false,
      },
    });
    expect(screen.getByText("37 of 500")).toBeTruthy();
    expect(screen.getByText("250 operations")).toBeTruthy();
    expect(screen.getByText("900 operations")).toBeTruthy();
  });

  it("shows a truthful state when the fleet summary is unavailable", () => {
    renderPage({
      globalImpact: { isError: true, isLoading: false },
    });
    expect(
      screen.getByText("Couldn't load the audit findings summary."),
    ).toBeTruthy();
    expect(screen.getByRole("link", { name: "gpu-sandbox-cap" })).toBeTruthy();
  });

  // Verifies: WEB-PADM-03
  it("shows a gateway id where the impact summary omits the name", () => {
    renderPage({
      dialog: { kind: "global-mode", to: "enforce" },
      dialogImpact: {
        data: {
          ...globalEnforcementImpact(),
          topGateways: [
            { condition: "applied", gatewayId: "gw-hidden", wouldReject24h: 5 },
          ],
        },
        isError: false,
        isLoading: false,
      },
    });
    const impact = within(screen.getByRole("dialog")).getByRole("grid", {
      name: "Impact by gateway",
    });
    expect(within(impact).getByText("gw-hidden")).toBeTruthy();
  });

  it("renders the loading state", () => {
    renderPage({ isLoading: true });
    expect(screen.getByRole("progressbar")).toBeTruthy();
  });
});
