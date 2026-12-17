import type { Meta, StoryObj } from "@storybook/react-vite";
import {
  AdoptionDashboardPage,
  createDashboardOperations,
  DashboardUiProvider,
  type DashboardControlPlane,
  type DashboardInvocationContext,
  type DashboardOperations,
} from "@openshift-online/hypershell-operational-dashboard-ui";
import {
  mockAdoptionDashboardMetrics,
  mockAdoptionDashboardUnavailableMetrics,
} from "@openshift-online/hypershell-operational-dashboard-ui/fixtures";
import { expect, within } from "storybook/test";

import { routePaths } from "../../../shared/routes";

const navigation = {
  adoptionHref: routePaths.dashboardAdoption,
  collectionHref: routePaths.gatewayList,
  dashboardHref: routePaths.dashboard,
  inventoryHref: routePaths.dashboardInventory,
  provisioningHref: routePaths.dashboardProvisioning,
  reliabilityHref: routePaths.dashboardReliability,
  usageHref: routePaths.dashboardUsage,
  navigate: () => undefined,
};

function emptyMetrics(context: DashboardInvocationContext) {
  context.signal?.throwIfAborted();
  return Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] });
}

function createAdoptionDashboard(
  getAdoptionMetrics: DashboardControlPlane["getAdoptionMetrics"],
): DashboardOperations {
  return createDashboardOperations({
    controlPlane: {
      getAdoptionMetrics,
      getOperationalMetrics: emptyMetrics,
      getReliabilityMetrics: emptyMetrics,
    },
  });
}

const loadingDashboard = createAdoptionDashboard((context) => {
  context.signal?.throwIfAborted();
  return new Promise(() => {
    // Never resolves so Storybook can show the initial loading spinner.
  });
});

const loadErrorDashboard = createAdoptionDashboard((context) => {
  context.signal?.throwIfAborted();
  return Promise.reject(
    new Error("Unable to reach the adoption metrics service."),
  );
});

function AdoptionPreview({
  metrics,
}: Readonly<{
  metrics: typeof mockAdoptionDashboardMetrics;
}>) {
  return (
    <DashboardUiProvider
      dashboard={{
        getOperationalMetrics: () =>
          Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
        getReliabilityMetrics: () =>
          Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
        getUsageMetrics: () =>
          Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
        getAdoptionMetrics: () => Promise.resolve(metrics),
      }}
      isAdmin
      navigation={navigation}
    >
      <AdoptionDashboardPage metrics={metrics} />
    </DashboardUiProvider>
  );
}

/** Loads metrics through the page query, as the production route does. */
function QueryAdoptionPreview({
  dashboard,
}: Readonly<{ dashboard: DashboardOperations }>) {
  return (
    <DashboardUiProvider dashboard={dashboard} isAdmin navigation={navigation}>
      <AdoptionDashboardPage />
    </DashboardUiProvider>
  );
}

const meta = {
  title: "Production/Dashboards/Adoption",
  component: AdoptionDashboardPage,
  parameters: { layout: "fullscreen" },
  render: () => <AdoptionPreview metrics={mockAdoptionDashboardMetrics} />,
} satisfies Meta<typeof AdoptionDashboardPage>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const UnavailableMetrics: Story = {
  render: () => (
    <AdoptionPreview metrics={mockAdoptionDashboardUnavailableMetrics} />
  ),
};

// ADO-DASH-09.02: the initial request is still in flight.
export const Loading: Story = {
  render: () => <QueryAdoptionPreview dashboard={loadingDashboard} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      canvas.getByLabelText("Loading adoption dashboard metrics"),
    ).toBeVisible();
  },
};

// ADO-DASH-09.02: the total initial-load failure offers Retry.
export const LoadError: Story = {
  render: () => <QueryAdoptionPreview dashboard={loadErrorDashboard} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByText("Adoption dashboard metrics are unavailable"),
    ).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Retry" })).toBeVisible();
  },
};
