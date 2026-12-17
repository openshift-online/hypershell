import type { Meta, StoryObj } from "@storybook/react-vite";
import {
  createDashboardOperations,
  DashboardUiProvider,
  PlatformInventoryDashboardPage,
  useGetMetricsData,
  type DashboardInvocationContext,
  type DashboardOperations,
  type DashboardUiNavigation,
} from "@openshift-online/hypershell-operational-dashboard-ui";
import { mockOperationalDashboardMetrics } from "@openshift-online/hypershell-operational-dashboard-ui/fixtures";
import { IntlProvider } from "react-intl";
import { expect, within } from "storybook/test";

import { englishMessages } from "../../i18n/catalog";
import { routePaths } from "../../../shared/routes";

const stubNavigation: DashboardUiNavigation = {
  adoptionHref: routePaths.dashboardAdoption,
  collectionHref: routePaths.gatewayList,
  dashboardHref: routePaths.dashboard,
  inventoryHref: routePaths.dashboardInventory,
  provisioningHref: routePaths.dashboardProvisioning,
  reliabilityHref: routePaths.dashboardReliability,
  usageHref: routePaths.dashboardUsage,
  navigate: () => undefined,
};

/** PLAT-INV-09.02: the toolbar says the data is two minutes old. */
const twoMinutesAgo = () => new Date(Date.now() - 2 * 60 * 1000);

const deterministicMetrics = {
  lastSuccessfulRefresh: twoMinutesAgo(),
  metrics: [
    {
      createdLast7Days: "1",
      createdLast30Days: "2",
      id: "managed-clusters",
      inventoryProviders: {
        AWS: 4,
        "IBM Cloud": 3,
        Other: 1,
      },
      inventoryRegions: {
        "us-east (AWS)": 3,
        "us-central (IBM Cloud)": 2,
        "eu-west (IBM Cloud)": 2,
        "ap-south (Other)": 1,
      },
      inventoryStatus: {
        Failed: 1,
        Ready: 7,
      },
      value: "8",
    },
  ],
};

const deterministicDashboard = createDashboardOperations({
  controlPlane: {
    getOperationalMetrics: () => Promise.resolve(deterministicMetrics),
    getAdoptionMetrics: () =>
      Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
    getReliabilityMetrics: () =>
      Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
  },
});

function emptyMetrics(context: DashboardInvocationContext) {
  context.signal?.throwIfAborted();
  return Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] });
}

// PLAT-INV-08: every metric source failed, so the metrics request throws.
const loadErrorDashboard = createDashboardOperations({
  controlPlane: {
    getAdoptionMetrics: emptyMetrics,
    getOperationalMetrics: (context) => {
      context.signal?.throwIfAborted();
      return Promise.reject(
        new Error("Unable to reach the operational metrics service."),
      );
    },
    getReliabilityMetrics: emptyMetrics,
  },
});

// PLAT-INV-08: the platform-inventory source failed while the other metric
// sources succeeded.
const partialFailureDashboard = createDashboardOperations({
  controlPlane: {
    getAdoptionMetrics: emptyMetrics,
    getOperationalMetrics: (context) => {
      context.signal?.throwIfAborted();
      return Promise.resolve({
        failedSources: ["platform-inventory"],
        lastSuccessfulRefresh: twoMinutesAgo(),
        metrics: mockOperationalDashboardMetrics.metrics.filter(
          (metric) => metric.id !== "managed-clusters",
        ),
      });
    },
    getReliabilityMetrics: emptyMetrics,
  },
});

/** Loads metrics through the shared metrics query, as the route does. */
function QueryInventoryContent() {
  const metricsQuery = useGetMetricsData({ timeRange: 7 });

  return (
    <PlatformInventoryDashboardPage
      hasInitialLoadError={
        metricsQuery.data === undefined && metricsQuery.errorUpdateCount > 0
      }
      isLoading={metricsQuery.isPending && metricsQuery.errorUpdateCount === 0}
      isRefreshing={metricsQuery.isFetching}
      metrics={metricsQuery.data}
      onRefresh={() => {
        void metricsQuery.refetch();
      }}
      onTimeRangeChange={() => undefined}
      timeRange={7}
    />
  );
}

function QueryInventoryPreview({
  dashboard,
}: Readonly<{ dashboard: DashboardOperations }>) {
  return (
    <IntlProvider locale="en" messages={englishMessages}>
      <DashboardUiProvider
        dashboard={dashboard}
        isAdmin
        navigation={stubNavigation}
      >
        <QueryInventoryContent />
      </DashboardUiProvider>
    </IntlProvider>
  );
}

function InventoryPreview({
  isLoading = false,
  timeRange,
}: Readonly<{
  isLoading?: boolean;
  timeRange: 7 | 30;
}>) {
  return (
    <IntlProvider locale="en" messages={englishMessages}>
      <DashboardUiProvider
        dashboard={deterministicDashboard}
        isAdmin
        navigation={stubNavigation}
      >
        <PlatformInventoryDashboardPage
          isLoading={isLoading}
          isRefreshing={false}
          metrics={isLoading ? undefined : deterministicMetrics}
          onRefresh={() => undefined}
          onTimeRangeChange={() => undefined}
          timeRange={timeRange}
        />
      </DashboardUiProvider>
    </IntlProvider>
  );
}

const meta = {
  title: "Production/Dashboards/Platform inventory",
  component: PlatformInventoryDashboardPage,
  parameters: { layout: "fullscreen" },
  render: () => <InventoryPreview timeRange={30} />,
} satisfies Meta<typeof PlatformInventoryDashboardPage>;

export default meta;
type Story = StoryObj<typeof meta>;

const storyArgs = {
  isLoading: false,
  isRefreshing: false,
  onRefresh: () => undefined,
  onTimeRangeChange: () => undefined,
  timeRange: 30,
} as const;

export const Default: Story = {
  args: storyArgs,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByText("Updated 2 minutes ago"),
    ).toBeInTheDocument();
  },
};

export const Last7Days: Story = {
  args: { ...storyArgs, timeRange: 7 },
  render: () => <InventoryPreview timeRange={7} />,
};

export const Loading: Story = {
  args: { ...storyArgs, isLoading: true, timeRange: 7 },
  render: () => <InventoryPreview isLoading timeRange={7} />,
};

// PLAT-INV-09.02: every metric source failed on the initial load. The page
// shows the inventory error alert with Retry and no widgets (#1357).
export const LoadError: Story = {
  args: { ...storyArgs, timeRange: 7 },
  render: () => <QueryInventoryPreview dashboard={loadErrorDashboard} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByText(
        "Platform inventory dashboard metrics are unavailable",
      ),
    ).toBeInTheDocument();
    await expect(canvas.getByRole("button", { name: "Retry" })).toBeEnabled();
  },
};

// PLAT-INV-09.02, WEB-OPS-35: the platform-inventory source failed, so the
// page shows the partial-load warning and the inventory widgets show the
// metric-unavailable state.
export const PartialFailure: Story = {
  args: { ...storyArgs, timeRange: 7 },
  render: () => <QueryInventoryPreview dashboard={partialFailureDashboard} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findAllByText("This metric couldn't be loaded."),
    ).toHaveLength(3);
    await expect(
      canvas.getByText("Some dashboard metrics are unavailable"),
    ).toBeInTheDocument();
  },
};
