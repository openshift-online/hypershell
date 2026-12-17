import {
  PlatformInventoryDashboardPage,
  useGetMetricsData,
  type DashboardTimeRange,
} from "@openshift-online/hypershell-operational-dashboard-ui";
import { useState } from "react";

import { RedirectUnlessDashboardOperator } from "../features/dashboard/require-dashboard-admin";
import { createPageMeta } from "../lib/page-meta";

export const meta = createPageMeta(
  "app.dashboard.inventory.title",
  "app.dashboard.inventory.description",
);

/** Mounts only once the gate allows the user, so metrics load only then. */
function DashboardInventoryContent() {
  const [timeRange, setTimeRange] = useState<DashboardTimeRange>(7);
  const metricsQuery = useGetMetricsData({ timeRange });

  return (
    <PlatformInventoryDashboardPage
      // PLAT-INV-08: a Retry refetch resets a query without data to pending,
      // so the danger alert stays and only the first request shows the spinner.
      hasInitialLoadError={
        metricsQuery.data === undefined && metricsQuery.errorUpdateCount > 0
      }
      isLoading={metricsQuery.isPending && metricsQuery.errorUpdateCount === 0}
      isRefreshing={metricsQuery.isFetching}
      metrics={metricsQuery.data}
      onRefresh={() => {
        void metricsQuery.refetch();
      }}
      onTimeRangeChange={setTimeRange}
      timeRange={timeRange}
    />
  );
}

// PLAT-INV-06: a dashboard operator sees the page; everyone else is
// redirected to /dashboard once the session resolves.
export default function DashboardInventoryRoute() {
  return (
    <RedirectUnlessDashboardOperator dashboard="inventory">
      <DashboardInventoryContent />
    </RedirectUnlessDashboardOperator>
  );
}
