import type { Meta, StoryObj } from "@storybook/react-vite";
import {
  DashboardUiProvider,
  ProvisioningDashboardPage,
  createDashboardOperations,
  type DashboardUiNavigation,
} from "@openshift-online/hypershell-operational-dashboard-ui";
import { mockOperationalDashboardMetrics } from "@openshift-online/hypershell-operational-dashboard-ui/fixtures";
import { IntlProvider } from "react-intl";
import { expect, within } from "storybook/test";

import { englishMessages } from "../../i18n/catalog";
import { routePaths } from "../../../shared/routes";

const navigation: DashboardUiNavigation = {
  adoptionHref: routePaths.dashboardAdoption,
  collectionHref: routePaths.gatewayList,
  dashboardHref: routePaths.dashboard,
  inventoryHref: routePaths.dashboardInventory,
  provisioningHref: routePaths.dashboardProvisioning,
  reliabilityHref: routePaths.dashboardReliability,
  usageHref: routePaths.dashboardUsage,
  navigate: () => undefined,
};

const dashboard = createDashboardOperations({
  controlPlane: {
    getOperationalMetrics: () =>
      Promise.resolve(mockOperationalDashboardMetrics),
    getAdoptionMetrics: () =>
      Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
    getReliabilityMetrics: () =>
      Promise.resolve(mockOperationalDashboardMetrics),
  },
});

const provisioningMetrics = {
  ...mockOperationalDashboardMetrics,
  // FR-025: the toolbar says the data is two minutes old.
  lastSuccessfulRefresh: new Date(Date.now() - 2 * 60 * 1000),
  metrics: mockOperationalDashboardMetrics.metrics.map((metric) => {
    switch (metric.id) {
      case "provisioned-gateways":
        return { ...metric, value: "42" };
      case "memory":
        return { ...metric, total: "237", unit: "GiB", value: "161" };
      case "cpu":
        return { ...metric, total: "60", unit: "cores", value: "32" };
      case "nodes":
        return { ...metric, status: { failed: 1, healthy: 11 }, value: "12" };
      case "pods":
        return {
          ...metric,
          podPhases: {
            failed: 4,
            pending: 8,
            running: 164,
            succeeded: 8,
            unknown: 0,
          },
          total: "184",
          value: "184",
        };
      case "provision-time":
        return {
          ...metric,
          provisionDuration: {
            ...metric.provisionDuration,
            mean: "312",
            p50: "288",
            p95: "726",
            p99: "872",
            target: "300",
          },
        };
      case "provision-reliability":
        return {
          ...metric,
          provisionOutcomes: {
            failureCount24h: "2",
            successCount24h: "52",
            successRatePercent: "96.2",
          },
          successRateTrend: {
            points: [
              { label: "2026-10-27", value: 91 },
              { label: "2026-10-28", value: 96 },
            ],
          },
          value: "96.2",
        };
      default:
        return metric;
    }
  }),
};

const meta = {
  title: "Production/Dashboards/Provisioning",
  component: ProvisioningDashboardPage,
  parameters: { layout: "fullscreen" },
  render: (args) => {
    window.localStorage.removeItem(
      "hypershell.provisioning-dashboard.layout.v1",
    );
    return <ProvisioningDashboardPage {...args} />;
  },
  decorators: [
    (Story) => (
      <IntlProvider locale="en" messages={englishMessages}>
        <DashboardUiProvider
          dashboard={dashboard}
          isAdmin
          navigation={navigation}
        >
          <Story />
        </DashboardUiProvider>
      </IntlProvider>
    ),
  ],
} satisfies Meta<typeof ProvisioningDashboardPage>;

export default meta;
type Story = StoryObj<typeof meta>;

const storyArgs = {
  metrics: provisioningMetrics,
  onRefresh: () => undefined,
  onTimeRangeChange: () => undefined,
  timeRange: 7,
} as const;

// FR-019: the cluster-nodes source failed while every other source loaded, so
// only the Nodes widget shows the metric-unavailable state.
const partialProvisioningMetrics = {
  ...provisioningMetrics,
  failedSources: ["cluster-nodes" as const],
  metrics: provisioningMetrics.metrics.filter(
    (metric) => metric.id !== "nodes",
  ),
};

export const Default: Story = {
  args: storyArgs,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByText("Updated 2 minutes ago"),
    ).toBeVisible();
  },
};

// FR-021: the initial request is still in flight.
export const Loading: Story = {
  args: { ...storyArgs, isLoading: true, metrics: undefined },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      canvas.getByLabelText("Loading operational dashboard metrics"),
    ).toBeVisible();
  },
};

// FR-019, WEB-OPS-35: one widget is in the metric-unavailable state and the
// page shows the partial-load warning for the failed source.
export const PartialLoad: Story = {
  args: { ...storyArgs, metrics: partialProvisioningMetrics },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByText("This metric couldn't be loaded."),
    ).toBeVisible();
    await expect(
      canvas.getByText("Some dashboard metrics are unavailable"),
    ).toBeVisible();
  },
};

// FR-020: the total initial-load failure offers Retry.
export const LoadError: Story = {
  args: { ...storyArgs, hasInitialLoadError: true, metrics: undefined },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      canvas.getByText("Provisioning dashboard metrics are unavailable"),
    ).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Retry" })).toBeVisible();
  },
};
