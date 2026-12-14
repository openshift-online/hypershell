import {
  ProvisioningDashboardPage,
  useGetMetricsData,
  type DashboardTimeRange,
} from "@openshift-online/hypershell-operational-dashboard-ui";
import { useState } from "react";

import { RedirectUnlessDashboardOperator } from "../features/dashboard/require-dashboard-admin";
import { createPageMeta } from "../lib/page-meta";

export const meta = createPageMeta(
  "app.dashboard.title",
  "app.dashboard.description",
);

/** Mounts only once the gate allows the user, so metrics load only then. */
function DashboardProvisioningContent() {
  const [timeRange, setTimeRange] = useState<DashboardTimeRange>(7);
  const metricsQuery = useGetMetricsData({ timeRange });

  return (
    <ProvisioningDashboardPage
      isLoading={metricsQuery.isPending}
      isRefreshing={metricsQuery.isFetching}
      hasInitialLoadError={metricsQuery.isError}
      metrics={metricsQuery.data}
      onRefresh={() => {
        void metricsQuery.refetch();
      }}
      onTimeRangeChange={setTimeRange}
      timeRange={timeRange}
    />
  );
}

// FR-002a, FR-002b: a dashboard operator sees the page; everyone else is
// redirected to /dashboard once the session resolves.
export default function DashboardProvisioningRoute() {
  return (
    <RedirectUnlessDashboardOperator dashboard="provisioning">
      <DashboardProvisioningContent />
    </RedirectUnlessDashboardOperator>
  );
}
