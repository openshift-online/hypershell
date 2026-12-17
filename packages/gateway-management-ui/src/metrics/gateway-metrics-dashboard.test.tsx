import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { afterEach, describe, expect, it, vi } from "vitest";

import { GatewayMetricsDashboard } from "./gateway-metrics-dashboard";
import * as gatewayMetricsData from "./gateway-metrics-data";
import { type GatewayPhaseCounts } from "./gateway-metrics-data";

const loadedCounts: GatewayPhaseCounts = {
  Pending: 1,
  Running: 5,
  Provisioning: 2,
  Degraded: 1,
  Failed: 0,
};

function createTestQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
}

function renderDashboard(queryClient = createTestQueryClient()) {
  return render(
    <IntlProvider locale="en">
      <QueryClientProvider client={queryClient}>
        <GatewayMetricsDashboard />
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("GatewayMetricsDashboard", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  // Verifies: OBS-GMD-06.02
  it("shows a loading spinner while metrics are fetching", () => {
    vi.spyOn(gatewayMetricsData, "fetchGatewayMetrics").mockReturnValue(
      new Promise(() => undefined),
    );

    const { container } = renderDashboard();

    expect(screen.getByLabelText("Loading metrics")).toBeTruthy();
    expect(container.querySelector(".pf-v6-c-spinner")).toBeTruthy();
  });

  // Verifies: OBS-GMD-06.03
  it("shows a titled danger empty state with Retry when metrics fail to load", async () => {
    vi.spyOn(gatewayMetricsData, "fetchGatewayMetrics").mockRejectedValue(
      new Error("Metrics unavailable"),
    );

    const { container } = renderDashboard();

    expect(
      await screen.findByRole("heading", {
        level: 2,
        name: "Couldn't load metrics",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText("The metrics couldn't be loaded. Try again."),
    ).toBeTruthy();
    expect(
      container.querySelector(".pf-v6-c-empty-state.pf-m-danger"),
    ).toBeTruthy();
    const retry = screen.getByRole("button", { name: "Retry" });
    expect((retry as HTMLButtonElement).disabled).toBe(false);
    expect(screen.queryByText("Gateway metrics")).toBeNull();
    expect(screen.queryByText("Running")).toBeNull();
    expect(container.textContent).not.toMatch(/prometheus/i);
  });

  // Verifies: OBS-GMD-06.05
  it("disables Retry and shows progress until a retry succeeds", async () => {
    const user = userEvent.setup();
    let resolveRetry: (value: GatewayPhaseCounts) => void = () => undefined;
    const fetchMetrics = vi
      .spyOn(gatewayMetricsData, "fetchGatewayMetrics")
      .mockRejectedValueOnce(new Error("Metrics unavailable"))
      .mockReturnValueOnce(
        new Promise<GatewayPhaseCounts>((resolve) => {
          resolveRetry = resolve;
        }),
      );

    renderDashboard();

    const retry = await screen.findByRole("button", { name: "Retry" });
    await user.click(retry);

    await waitFor(() => {
      expect((retry as HTMLButtonElement).disabled).toBe(true);
    });
    expect(fetchMetrics).toHaveBeenCalledTimes(2);
    expect(within(retry).getByRole("progressbar")).toBeTruthy();

    resolveRetry(loadedCounts);

    expect(await screen.findByText("Gateway metrics")).toBeTruthy();
    expect(screen.getByText("Running")).toBeTruthy();
    expect(screen.queryByText("Couldn't load metrics")).toBeNull();
  });

  // Verifies: OBS-GMD-06.06
  it("keeps the error state with an enabled Retry when a retry fails", async () => {
    const user = userEvent.setup();
    let rejectRetry: (reason: Error) => void = () => undefined;
    const fetchMetrics = vi
      .spyOn(gatewayMetricsData, "fetchGatewayMetrics")
      .mockRejectedValueOnce(new Error("Metrics unavailable"))
      .mockReturnValueOnce(
        new Promise<GatewayPhaseCounts>((_resolve, reject) => {
          rejectRetry = reject;
        }),
      );

    renderDashboard();

    const retry = await screen.findByRole("button", { name: "Retry" });
    await user.click(retry);
    await waitFor(() => {
      expect((retry as HTMLButtonElement).disabled).toBe(true);
    });

    rejectRetry(new Error("Metrics unavailable"));

    await waitFor(() => {
      expect((retry as HTMLButtonElement).disabled).toBe(false);
    });
    expect(fetchMetrics).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("button", { name: "Retry" })).toBe(retry);
    expect(screen.getByText("Couldn't load metrics")).toBeTruthy();
    expect(screen.queryByText("Gateway metrics")).toBeNull();
  });

  // Verifies: OBS-GMD-06.01, GTW-PHS-05.03
  it("renders all five phase cards when metrics load", async () => {
    vi.spyOn(gatewayMetricsData, "fetchGatewayMetrics").mockResolvedValue(
      loadedCounts,
    );

    renderDashboard();

    expect(await screen.findByText("Gateway metrics")).toBeTruthy();
    expect(screen.getByText("Pending")).toBeTruthy();
    expect(screen.getByText("Running")).toBeTruthy();
    expect(screen.getByText("Provisioning")).toBeTruthy();
    expect(screen.getByText("Degraded")).toBeTruthy();
    expect(screen.getByText("Failed")).toBeTruthy();
    expect(screen.getByText("5")).toBeTruthy();
    expect(screen.getByText("2")).toBeTruthy();
    expect(screen.getAllByText("1")).toHaveLength(2);
    expect(screen.getByText("0")).toBeTruthy();
    expect(screen.getByText("5 gateways")).toBeTruthy();
    expect(screen.getAllByText("1 gateway")).toHaveLength(2);
    expect(screen.getByText("0 gateways")).toBeTruthy();
  });

  // Verifies: WEB-OPS-36.01
  it("colors each phase from the shared status mapping", async () => {
    vi.spyOn(gatewayMetricsData, "fetchGatewayMetrics").mockResolvedValue(
      loadedCounts,
    );

    renderDashboard();

    expect(await screen.findByText("Gateway metrics")).toBeTruthy();
    const info = "var(--pf-t--global--color--status--info--default)";
    expect(screen.getByText("Pending").style.color).toBe(info);
    expect(screen.getByText("Provisioning").style.color).toBe(info);
    expect(screen.getByText("Running").style.color).toBe(
      "var(--pf-t--global--color--status--success--default)",
    );
    expect(screen.getByText("Degraded").style.color).toBe(
      "var(--pf-t--global--color--status--warning--default)",
    );
    expect(screen.getByText("Failed").style.color).toBe(
      "var(--pf-t--global--color--status--danger--default)",
    );
  });
});
