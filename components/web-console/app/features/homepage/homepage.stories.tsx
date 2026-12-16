import type { Meta, StoryObj } from "@storybook/react-vite";
import { MemoryRouter } from "react-router";
import { useState } from "react";

import type {
  HomepagePlatformOverview,
  HomepageSummary,
} from "../../adapters/api/homepage";
import {
  homepageAnnouncement,
  homepageAnnouncementExample,
  type HomepageAnnouncement,
} from "./announcement";
import { HomepagePageSurface } from "./homepage";

const summary: HomepageSummary = {
  quickCreate: {
    placement: {
      excludedSelector: ["runtime/kata"],
      selector: ["network/public", "provider/ibm"],
    },
  },
  gatewayHealth: {
    attention: [
      {
        gatewayId: "research-gateway",
        name: "research-gateway",
        reason: "Connection health is degraded",
        status: "Degraded",
      },
      {
        gatewayId: "team-gateway",
        name: "team-gateway",
        reason: "Provisioning failed",
        status: "Failed",
      },
    ],
    attentionCount: 2,
    healthy: 3,
    total: 5,
  },
};

const platformOverview: HomepagePlatformOverview = {
  clusters: {
    healthy: 5,
    total: 6,
    unhealthyClusters: [
      {
        name: "production-central",
        reason: "Cluster heartbeat is stale",
        status: "Unavailable",
      },
    ],
  },
  gatewayStatuses: {
    available: true,
    counts: { Failed: 2, Provisioning: 5, Running: 35 },
    total: 42,
  },
  sandboxStatuses: {
    available: true,
    counts: { active: 112, expiring: 9, idle: 5, orphaned: 2 },
    total: 128,
  },
};

const unavailableSummary: HomepageSummary = {
  gatewayHealth: { available: false },
};

function HomepagePreview({
  announcement = homepageAnnouncement,
  isAdmin = true,
  isLoading = false,
  summaryUnavailable = false,
}: Readonly<{
  announcement?: HomepageAnnouncement | null;
  isAdmin?: boolean;
  /** The summary and platform-overview queries have not settled yet. */
  isLoading?: boolean;
  /** The summary query failed, so Gateway health offers Retry. */
  summaryUnavailable?: boolean;
}>) {
  const [quickCreateOpen, setQuickCreateOpen] = useState(false);
  const loadedSummary = summaryUnavailable ? unavailableSummary : summary;
  return (
    <MemoryRouter>
      <HomepagePageSurface
        announcement={announcement}
        isAdmin={isAdmin}
        onRetryPlatformOverview={() => undefined}
        onRetrySummary={() => undefined}
        platformOverview={isLoading ? undefined : platformOverview}
        platformOverviewIsLoading={isLoading}
        platformOverviewIsRetrying={false}
        quickCreate={() => {
          setQuickCreateOpen(false);
        }}
        quickCreateError={false}
        quickCreateIsPending={false}
        quickCreateOpen={quickCreateOpen}
        sessionIsLoading={false}
        setQuickCreateOpen={setQuickCreateOpen}
        summary={isLoading ? undefined : loadedSummary}
        summaryIsLoading={isLoading}
        summaryIsRetrying={false}
      />
    </MemoryRouter>
  );
}

const meta = {
  title: "Production/Homepage",
  component: HomepagePreview,
  parameters: { layout: "fullscreen" },
  render: (args) => <HomepagePreview {...args} />,
} satisfies Meta<typeof HomepagePreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = { args: { isAdmin: true } };

export const Announcement: Story = {
  args: { announcement: homepageAnnouncementExample, isAdmin: true },
};

export const NonAdministrator: Story = {
  args: { isAdmin: false },
};

/** Every data-backed card shows its stable loading state (WEB-HOME-10). */
export const Loading: Story = {
  args: { isAdmin: true, isLoading: true },
};

/**
 * The summary query failed: Gateway health shows its warning alert with Retry
 * while the other cards render (WEB-HOME-10).
 */
export const GatewayHealthUnavailable: Story = {
  args: { isAdmin: true, summaryUnavailable: true },
  name: "Gateway health unavailable",
};

export const PartialPlatformData: Story = {
  render: () => (
    <MemoryRouter>
      <HomepagePageSurface
        isAdmin
        onRetryPlatformOverview={() => undefined}
        onRetrySummary={() => undefined}
        platformOverview={{
          clusters: platformOverview.clusters,
          gatewayStatuses: platformOverview.gatewayStatuses,
          sandboxStatuses: { available: false },
        }}
        platformOverviewIsLoading={false}
        platformOverviewIsRetrying={false}
        quickCreate={() => undefined}
        quickCreateError={false}
        quickCreateIsPending={false}
        quickCreateOpen={false}
        sessionIsLoading={false}
        setQuickCreateOpen={() => undefined}
        summary={summary}
        summaryIsLoading={false}
        summaryIsRetrying={false}
      />
    </MemoryRouter>
  ),
};
