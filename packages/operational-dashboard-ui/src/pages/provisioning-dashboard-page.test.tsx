import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { IntlProvider } from "react-intl";

import { createDashboardOperations } from "../application/dashboard-operations";
import type {
  DashboardFailedSourceId,
  OperationalMetric,
} from "../application/dashboard-types";
import { DashboardUiProvider } from "../dashboard-ui-provider";
import { messages } from "../messages";
import { ProvisioningDashboardPage } from "./provisioning-dashboard-page";

const messageCatalog = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);

function renderProvisioningDashboard(
  metrics: readonly OperationalMetric[] | undefined,
  options: {
    failedSources?: readonly DashboardFailedSourceId[];
    hasInitialLoadError?: boolean;
    isRefreshing?: boolean;
    lastSuccessfulRefresh?: Date;
    onRefresh?: () => void;
    timeRange?: 7 | 30;
  } = {},
) {
  const operationalMetrics = metrics ?? [];
  const dashboard = createDashboardOperations({
    controlPlane: {
      getOperationalMetrics: () =>
        Promise.resolve({
          lastSuccessfulRefresh: new Date(),
          metrics: operationalMetrics,
        }),
      getReliabilityMetrics: () =>
        Promise.resolve({
          lastSuccessfulRefresh: new Date(),
          metrics: [],
        }),
      getAdoptionMetrics: () =>
        Promise.resolve({
          lastSuccessfulRefresh: new Date(),
          metrics: [],
        }),
    },
  });

  render(
    <IntlProvider locale="en" messages={messageCatalog}>
      <DashboardUiProvider
        dashboard={dashboard}
        isAdmin
        navigation={{
          adoptionHref: "/dashboard/adoption",
          collectionHref: "/",
          dashboardHref: "/dashboard",
          inventoryHref: "/dashboard/inventory",
          provisioningHref: "/dashboard/provisioning",
          reliabilityHref: "/dashboard/reliability",
          usageHref: "/dashboard/usage",
          navigate: () => undefined,
        }}
      >
        <ProvisioningDashboardPage
          hasInitialLoadError={options.hasInitialLoadError ?? false}
          isRefreshing={options.isRefreshing ?? false}
          metrics={
            metrics === undefined
              ? undefined
              : {
                  failedSources: options.failedSources,
                  lastSuccessfulRefresh:
                    options.lastSuccessfulRefresh ?? new Date(),
                  metrics: operationalMetrics,
                }
          }
          onRefresh={options.onRefresh ?? (() => undefined)}
          onTimeRangeChange={() => undefined}
          timeRange={options.timeRange ?? 7}
        />
      </DashboardUiProvider>
    </IntlProvider>,
  );
}

function getSuccessRateChangeValue() {
  const row = screen.getByText("Success rate change").closest("div");
  expect(row).not.toBeNull();
  return within(row as HTMLElement);
}

function getSummaryValue(label: string) {
  const row = screen.getByText(label).closest("div");
  expect(row).not.toBeNull();
  return within(row as HTMLElement);
}

function getSummaryTermValue(label: string) {
  const group = screen
    .getAllByText(label)
    .find((element) => element.closest("dt") !== null)
    ?.closest(".pf-v6-c-description-list__group");
  expect(group).toBeTruthy();
  return within(group as HTMLElement);
}

const nodesMetric: readonly OperationalMetric[] = [{ id: "nodes", value: "3" }];

describe("ProvisioningDashboardPage", () => {
  it("does not invent a success-rate change when trend data is unavailable", () => {
    renderProvisioningDashboard([
      {
        id: "provision-reliability",
        provisionOutcomes: {
          failureCount24h: "0",
          successCount24h: "1",
          successRatePercent: "100",
        },
        value: "100",
      },
    ]);

    const successfulValue = getSummaryValue("Successful").getByText("1");
    expect(screen.getByText("Successful").tagName).not.toBe("STRONG");
    expect(successfulValue.tagName).toBe("STRONG");
    expect(getSuccessRateChangeValue().getByText("Unknown")).toBeTruthy();
    expect(screen.queryByText("+3%")).toBeNull();
  });

  it("derives the success-rate change from the API trend", () => {
    renderProvisioningDashboard([
      {
        id: "provision-reliability",
        provisionOutcomes: {
          failureCount24h: "1",
          successCount24h: "54",
          successRatePercent: "98.2",
        },
        successRateTrend: {
          points: [
            { label: "2026-10-06", value: 90 },
            { label: "2026-10-13", value: 99 },
          ],
        },
        value: "98.2",
      },
    ]);

    expect(getSuccessRateChangeValue().getByText("+10%")).toBeTruthy();
  });

  it("derives memory and CPU utilization and trend direction from API metrics", () => {
    renderProvisioningDashboard([
      {
        id: "memory",
        total: "100",
        trend: {
          points: [
            { label: "2026-10-06", value: 4 },
            { label: "2026-10-13", value: 5 },
          ],
        },
        unit: "GiB",
        value: "5",
      },
      {
        id: "cpu",
        total: "100",
        trend: {
          points: [
            { label: "2026-10-06", value: 2 },
            { label: "2026-10-13", value: 1 },
          ],
        },
        unit: "cores",
        value: "1",
      },
    ]);

    const memoryRow = screen.getByText("Memory used").closest("div");
    const cpuRow = screen.getByText("CPU used").closest("div");
    expect(memoryRow).not.toBeNull();
    expect(cpuRow).not.toBeNull();
    expect(within(memoryRow as HTMLElement).getByText("5%")).toBeTruthy();
    expect(within(cpuRow as HTMLElement).getByText("1%")).toBeTruthy();
    expect(
      memoryRow?.querySelector(
        ".hypershell-dashboard-summary-list__indicator--negative",
      ),
    ).toBeTruthy();
    expect(
      cpuRow?.querySelector(
        ".hypershell-dashboard-summary-list__indicator--positive",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-OPS-08
  it("shows a no-data unavailable state when provision duration data is missing", () => {
    renderProvisioningDashboard([
      {
        id: "provision-time",
        value: "0",
      },
    ]);

    expect(screen.getAllByText("Metric unavailable").length).toBeGreaterThan(0);
    expect(
      screen.getAllByText("No data is available yet.").length,
    ).toBeGreaterThan(0);
  });

  it("shows the seven-day P99, target, warning, and trend", () => {
    renderProvisioningDashboard([
      {
        id: "provision-time",
        provisionDuration: {
          mean: "312",
          p50: "288",
          p95: "726",
          p99: "872",
          target: "300",
          p99Trend: {
            points: [
              { label: "2026-10-27", value: 800 },
              { label: "2026-10-28", value: 872 },
            ],
          },
        },
        unit: "sec",
        value: "312",
      },
    ]);

    const p99Value = screen.getByText("14m 32s");
    expect(p99Value).toBeTruthy();
    expect(getSummaryValue("Target").getByText("5m 00s")).toBeTruthy();
    expect(
      p99Value
        .closest(".pf-v6-c-description-list__group")
        ?.querySelector(
          ".hypershell-dashboard-summary-list__indicator--warning",
        ),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "P99 exceeds the 5-minute target" }),
    ).toBeTruthy();
    expect(
      screen.getByText("Last 7 days - daily P99 time to ready"),
    ).toBeTruthy();
  });

  it("keeps the target and hides unavailable P99 details at 30 days", () => {
    renderProvisioningDashboard(
      [
        {
          id: "provision-time",
          provisionDuration: {
            mean: "312",
            p50: "288",
            p95: "726",
            target: "300",
            p99Trend: {
              points: [
                { label: "2026-10-27", value: 800 },
                { label: "2026-10-28", value: 872 },
              ],
            },
          },
          unit: "sec",
          value: "312",
        },
      ],
      { timeRange: 30 },
    );

    expect(getSummaryValue("Target").getByText("5m 00s")).toBeTruthy();
    expect(screen.queryByText("P99")).toBeNull();
    expect(screen.queryByText(/daily P99 time to ready/)).toBeNull();
  });

  // Verifies: WEB-OPS-08
  it("shows a no-data unavailable state when the provision time metric is absent", () => {
    renderProvisioningDashboard([]);

    expect(screen.getAllByText("Metric unavailable").length).toBeGreaterThan(0);
    expect(
      screen.getAllByText("No data is available yet.").length,
    ).toBeGreaterThan(0);
    expect(screen.queryByText("This metric couldn't be loaded.")).toBeNull();
  });

  // Verifies: WEB-OPS-08
  it("shows a load-failed unavailable state for metrics whose source failed", () => {
    renderProvisioningDashboard([], { failedSources: ["gateway-metrics"] });

    // provision-time and provision-reliability come from gateway-metrics.
    expect(screen.getAllByText("This metric couldn't be loaded.")).toHaveLength(
      2,
    );
    // memory, CPU, nodes, and pods come from sources that did not fail.
    expect(screen.getAllByText("No data is available yet.")).toHaveLength(4);
  });

  // Provisioning FR-022.
  // Verifies: WEB-OPS-08
  it("shows a no-data unavailable state instead of non-finite values", () => {
    renderProvisioningDashboard(
      [
        { id: "memory", total: "100", unit: "GiB", value: "NaN" },
        { id: "cpu", total: "Infinity", unit: "cores", value: "1" },
        { id: "nodes", value: "-Infinity" },
        { id: "pods", total: "100", unit: "pods", value: "NaN" },
        { id: "provision-reliability", value: "Infinity" },
      ],
      { failedSources: ["cluster-memory"] },
    );

    expect(screen.getAllByText("No data is available yet.")).toHaveLength(6);
    expect(screen.queryByText("This metric couldn't be loaded.")).toBeNull();
    expect(screen.queryByText(/NaN|Infinity/u)).toBeNull();
    expect(getSummaryTermValue("Nodes").getByText("Unknown")).toBeTruthy();
    expect(getSummaryTermValue("Pods").getByText("Unknown")).toBeTruthy();
  });

  // Verifies: WEB-OPS-08
  it("renders a zero metric value as zero", () => {
    renderProvisioningDashboard([{ id: "nodes", value: "0" }]);

    expect(getSummaryTermValue("Nodes").getByText("0")).toBeTruthy();
  });

  it("uses the selected range for memory, CPU, and reliability captions", () => {
    renderProvisioningDashboard(
      [
        {
          id: "memory",
          total: "100",
          trend: {
            points: [
              { label: "2026-10-01", value: 4 },
              { label: "2026-10-02", value: 5 },
            ],
          },
          unit: "GiB",
          value: "5",
        },
        {
          id: "cpu",
          total: "100",
          trend: {
            points: [
              { label: "2026-10-01", value: 2 },
              { label: "2026-10-02", value: 1 },
            ],
          },
          unit: "cores",
          value: "1",
        },
        {
          id: "provision-reliability",
          provisionOutcomes: {
            failureCount24h: "1",
            successCount24h: "54",
            successRatePercent: "98.2",
          },
          successRateTrend: {
            points: [
              { label: "2026-10-01", value: 90 },
              { label: "2026-10-02", value: 99 },
            ],
          },
          value: "98.2",
        },
      ],
      { timeRange: 30 },
    );

    expect(screen.getAllByText("Last 30 days")).toHaveLength(3);
  });

  // Verifies: WEB-OPS-17.03
  it("does not render a historical trend in the pods widget", () => {
    renderProvisioningDashboard([
      {
        id: "pods",
        podPhases: {
          failed: 0,
          pending: 1,
          running: 8,
          succeeded: 1,
          unknown: 0,
        },
        total: "100",
        trend: {
          points: [
            { label: "2026-10-01", value: 8 },
            { label: "2026-10-02", value: 10 },
          ],
        },
        unit: "pods",
        value: "10",
      },
    ]);

    expect(screen.getByText("of 100 pods")).toBeTruthy();
    expect(
      document.querySelector(".hypershell-dashboard-sparkline-chart__caption"),
    ).toBeNull();
  });

  // Provisioning FR-020.
  // Verifies: WEB-OPS-35
  it("shows a danger recovery state when the initial metric load fails", () => {
    renderProvisioningDashboard(undefined, { hasInitialLoadError: true });

    expect(
      screen.getByText("Provisioning dashboard metrics are unavailable"),
    ).toBeTruthy();
    expect(
      screen.queryByText("Operational dashboard metrics are unavailable"),
    ).toBeNull();
    expect(
      screen.getByText("The dashboard metrics couldn't be loaded. Try again."),
    ).toBeTruthy();
  });

  // Verifies: WEB-OPS-35
  it("retries the initial metric load from the total-failure alert", () => {
    const onRefresh = vi.fn();
    renderProvisioningDashboard(undefined, {
      hasInitialLoadError: true,
      onRefresh,
    });

    const retry = screen.getByRole("button", { name: "Retry" });
    expect((retry as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(retry);
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-OPS-35
  it("disables the total-failure Retry while metrics refetch", () => {
    renderProvisioningDashboard(undefined, {
      hasInitialLoadError: true,
      isRefreshing: true,
    });

    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Retry" }).disabled,
    ).toBe(true);
  });

  // Provisioning FR-034.
  // Verifies: WEB-OPS-35.05
  it("shows the partial-load warning when a source of its widgets fails", () => {
    const onRefresh = vi.fn();
    renderProvisioningDashboard(nodesMetric, {
      failedSources: ["cluster-memory"],
      onRefresh,
    });

    expect(
      screen.getByText("Some dashboard metrics are unavailable"),
    ).toBeTruthy();
    const refreshButtons = screen.getAllByRole("button", {
      name: "Refresh all data now",
    });
    expect(refreshButtons).toHaveLength(1);
    fireEvent.click(
      screen.getByRole("button", { name: "Refresh all data now" }),
    );
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  // Provisioning FR-034.
  // Verifies: WEB-OPS-35.05
  it("disables the partial-load retry while metrics refetch", () => {
    renderProvisioningDashboard(nodesMetric, {
      failedSources: ["cluster-cpu"],
      isRefreshing: true,
    });

    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: "Refresh all data now",
      }).disabled,
    ).toBe(true);
  });

  // Provisioning FR-034.
  // Verifies: WEB-OPS-35.05
  it("raises no warning for a failed source that feeds none of its widgets", () => {
    renderProvisioningDashboard(nodesMetric, {
      failedSources: ["adoption", "certificate-health"],
    });

    expect(
      screen.queryByText("Some dashboard metrics are unavailable"),
    ).toBeNull();
  });

  // Provisioning FR-034.
  // Verifies: WEB-OPS-10
  it("shows the data age from the last successful refresh", async () => {
    renderProvisioningDashboard(nodesMetric, {
      lastSuccessfulRefresh: new Date(Date.now() - 3 * 60000 - 5000),
    });

    expect(await screen.findByText("Updated 3 minutes ago")).toBeTruthy();
  });

  // Provisioning FR-034.
  it("shows no update label before the first successful load", () => {
    renderProvisioningDashboard(undefined, { hasInitialLoadError: true });

    expect(screen.queryByText(/^Updated/)).toBeNull();
  });
});
