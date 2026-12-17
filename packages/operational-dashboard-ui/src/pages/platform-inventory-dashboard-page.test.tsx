import { fireEvent, render, screen, within } from "@testing-library/react";
import { IntlProvider } from "react-intl";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import type {
  OperationalDashboardMetrics,
  OperationalMetric,
} from "../application/dashboard-types";
import { createDashboardOperations } from "../application/dashboard-operations";
import { DashboardUiProvider } from "../dashboard-ui-provider";
import { messages } from "../messages";
import {
  PlatformInventoryDashboardPage,
  type PlatformInventoryDashboardPageProps,
} from "./platform-inventory-dashboard-page";

const messageCatalog = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);

const managedClusterMetric: OperationalMetric = {
  createdLast7Days: "1",
  createdLast30Days: "2",
  id: "managed-clusters",
  inventoryProviders: { AWS: 4, "IBM Cloud": 3, Other: 1 },
  inventoryRegions: {
    "us-east (AWS)": 3,
    "us-central (IBM Cloud)": 2,
    "eu-west (IBM Cloud)": 2,
    "ap-south (Other)": 1,
  },
  inventoryStatus: { Failed: 1, Ready: 7 },
  value: "8",
};

const metrics: OperationalDashboardMetrics = {
  lastSuccessfulRefresh: new Date("2026-10-13T09:00:00.000Z"),
  metrics: [managedClusterMetric],
};

function renderPage(
  timeRange: 7 | 30 = 7,
  metricsOverride: OperationalDashboardMetrics = metrics,
  pageProps: Partial<PlatformInventoryDashboardPageProps> = {},
) {
  const dashboard = createDashboardOperations({
    controlPlane: {
      getOperationalMetrics: () => Promise.resolve(metrics),
      getReliabilityMetrics: () =>
        Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
      getAdoptionMetrics: () =>
        Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
    },
  });

  window.localStorage.clear();
  function TimeRangeHarness() {
    const [selectedTimeRange, setSelectedTimeRange] = useState(timeRange);

    return (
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
          <PlatformInventoryDashboardPage
            isLoading={false}
            isRefreshing={false}
            metrics={metricsOverride}
            onRefresh={() => undefined}
            onTimeRangeChange={setSelectedTimeRange}
            timeRange={selectedTimeRange}
            {...pageProps}
          />
        </DashboardUiProvider>
      </IntlProvider>
    );
  }

  render(<TimeRangeHarness />);
}

function getSummaryRow(label: string) {
  const row = screen.getByText(label).closest("div");
  expect(row).not.toBeNull();
  return row as HTMLElement;
}

function getSummaryValue(label: string) {
  return within(getSummaryRow(label));
}

describe("PlatformInventoryDashboardPage", () => {
  it("renders every summary number from the managed-cluster API metric", () => {
    renderPage(7);

    expect(getSummaryValue("Managed clusters").getByText("8")).toBeTruthy();
    expect(getSummaryValue("Recently added (7d)").getByText("1")).toBeTruthy();
    expect(getSummaryValue("Healthy clusters").getByText("7")).toBeTruthy();
    expect(
      getSummaryValue("Clusters needing attention").getByText("1"),
    ).toBeTruthy();
    expect(getSummaryValue("Inventory exceptions").getByText("1")).toBeTruthy();
    expect(
      getSummaryRow("Inventory exceptions").querySelector(
        ".hypershell-dashboard-summary-list__indicator--negative",
      ),
    ).toBeTruthy();
  });

  it("shows warning semantics for degraded and pending inventory buckets", () => {
    renderPage(7, {
      ...metrics,
      metrics: [
        {
          ...managedClusterMetric,
          inventoryStatus: { Degraded: 2, Pending: 3, Ready: 5 },
        },
      ],
    });

    expect(getSummaryValue("Inventory exceptions").getByText("5")).toBeTruthy();
    expect(
      getSummaryRow("Inventory exceptions").querySelector(
        ".hypershell-dashboard-summary-list__indicator--warning",
      ),
    ).toBeTruthy();
    expect(
      getSummaryRow("Inventory exceptions").querySelector(
        ".hypershell-dashboard-summary-list__indicator--negative",
      ),
    ).toBeNull();
  });

  // Verifies: WEB-OPS-36.02
  it("names each inventory exception icon with its severity and count", () => {
    renderPage(7, {
      ...metrics,
      metrics: [
        {
          ...managedClusterMetric,
          inventoryStatus: { Degraded: 2, Failed: 1, Ready: 5 },
        },
      ],
    });

    const row = getSummaryValue("Inventory exceptions");
    expect(row.getByRole("button", { name: "Failed: 1 cluster" })).toBeTruthy();
    expect(
      row.getByRole("button", { name: "Warning: 2 clusters" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-OPS-36.02
  it("omits the danger icon when no inventory cluster has failed", () => {
    renderPage(7, {
      ...metrics,
      metrics: [
        {
          ...managedClusterMetric,
          inventoryStatus: { Pending: 1, Ready: 7 },
        },
      ],
    });

    const row = getSummaryValue("Inventory exceptions");
    expect(
      row.getByRole("button", { name: "Warning: 1 cluster" }),
    ).toBeTruthy();
    expect(row.queryByRole("button", { name: /^Failed/ })).toBeNull();
  });

  it("omits the inventory exception row for healthy-only inventories", () => {
    renderPage(7, {
      ...metrics,
      metrics: [
        {
          ...managedClusterMetric,
          inventoryStatus: { Other: 1, Ready: 7 },
          value: "8",
        },
      ],
    });

    expect(screen.queryByText("Inventory exceptions")).toBeNull();
  });

  it("selects the 30-day API count when that time range is active", () => {
    renderPage(30);

    expect(getSummaryValue("Recently added (30d)").getByText("2")).toBeTruthy();
  });

  it("changes the recently-added count when the user selects 30 days", () => {
    renderPage(7);

    expect(getSummaryValue("Recently added (7d)").getByText("1")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Time range"), {
      target: { value: "30" },
    });

    expect(getSummaryValue("Recently added (30d)").getByText("2")).toBeTruthy();
  });

  // Verifies: WEB-OPS-08
  it("does not synthesize inventory numbers when the metric is unavailable", () => {
    window.localStorage.clear();
    const dashboard = createDashboardOperations({
      controlPlane: {
        getOperationalMetrics: () =>
          Promise.resolve({
            failedSources: ["platform-inventory"],
            lastSuccessfulRefresh: new Date(),
            metrics: [],
          }),
        getReliabilityMetrics: () =>
          Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
        getAdoptionMetrics: () =>
          Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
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
          <PlatformInventoryDashboardPage
            isLoading={false}
            isRefreshing={false}
            metrics={{
              failedSources: ["platform-inventory"],
              lastSuccessfulRefresh: new Date(),
              metrics: [],
            }}
            onRefresh={() => undefined}
            onTimeRangeChange={() => undefined}
            timeRange={7}
          />
        </DashboardUiProvider>
      </IntlProvider>,
    );

    expect(screen.getAllByText("Metric unavailable").length).toBe(3);
    expect(screen.getAllByText("This metric couldn't be loaded.")).toHaveLength(
      3,
    );
    expect(screen.queryByText("Recently added (7d)")).toBeNull();
  });

  // Verifies: PLAT-INV-08.02, WEB-OPS-35
  it("shows the danger alert with Retry and no grid after a total failure", () => {
    const onRefresh = vi.fn();
    renderPage(7, metrics, {
      hasInitialLoadError: true,
      metrics: undefined,
      onRefresh,
    });

    expect(
      screen.getByText("Platform inventory dashboard metrics are unavailable"),
    ).toBeTruthy();
    expect(screen.queryByText("Inventory summary")).toBeNull();
    const retry = screen.getByRole<HTMLButtonElement>("button", {
      name: "Retry",
    });
    expect(retry.disabled).toBe(false);
    fireEvent.click(retry);
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  // Verifies: PLAT-INV-08.02
  it("disables Retry while the metrics refetch", () => {
    renderPage(7, metrics, {
      hasInitialLoadError: true,
      isRefreshing: true,
      metrics: undefined,
    });

    expect(
      screen.getByRole<HTMLButtonElement>("button", { name: "Retry" }).disabled,
    ).toBe(true);
  });

  // Verifies: PLAT-INV-08, WEB-OPS-35.05
  it("shows the partial-load warning when the inventory source fails", () => {
    const onRefresh = vi.fn();
    renderPage(
      7,
      {
        failedSources: ["platform-inventory"],
        lastSuccessfulRefresh: new Date(),
        metrics: [],
      },
      { onRefresh },
    );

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

  // Verifies: PLAT-INV-08.03, WEB-OPS-35.05
  it("raises no warning when only an unrelated source fails", () => {
    renderPage(7, { ...metrics, failedSources: ["cluster-memory"] });

    expect(
      screen.queryByText("Some dashboard metrics are unavailable"),
    ).toBeNull();
    expect(getSummaryValue("Managed clusters").getByText("8")).toBeTruthy();
  });

  // Verifies: PLAT-INV-08.04
  it("shows the data age next to the refresh control", async () => {
    renderPage(7, {
      ...metrics,
      lastSuccessfulRefresh: new Date(Date.now() - 3 * 60000 - 5000),
    });

    expect(await screen.findByText("Updated 3 minutes ago")).toBeTruthy();
  });
});
