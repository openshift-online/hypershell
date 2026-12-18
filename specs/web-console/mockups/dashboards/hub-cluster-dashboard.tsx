import { Button, Content, PageSection, Title } from "@patternfly/react-core";
import type { ExtendedTemplateConfig } from "@patternfly/widgetized-dashboard";
import {
  ChartLineIcon,
  CubesIcon,
  HourglassHalfIcon,
  MemoryIcon,
  MicrochipIcon,
  PlusCircleIcon,
  ServerIcon,
  TachometerAltIcon,
} from "@patternfly/react-icons";
import { useState } from "react";
import {
  DashboardFilters,
  DashboardNavigation,
  DashboardPurpose,
} from "../common/dashboard-controls";
import {
  DashboardLoadError,
  DashboardLoading,
  DashboardMetricUnavailable,
  type DashboardMockupState,
} from "../common/dashboard-states";
import { chartNeutralColor, chartStatusColor } from "../common/chart-colors";
import {
  DashboardDonut,
  DashboardSparkline,
  DashboardSummaryList,
  DashboardUtilization,
  DashboardWidget,
  MockupWidgetizedLayout,
} from "../common/dashboard-widget";

// Deliberately mirrors the production dashboard contract without importing
// production layout or widget code. Mockups remain standalone design artifacts.
const provisioningLayout: ExtendedTemplateConfig = {
  xl: [
    {
      h: 8,
      i: "system-summary#1",
      title: "System summary",
      w: 1,
      x: 0,
      y: 0,
      widgetType: "system-summary",
    },
    {
      h: 5,
      i: "memory#1",
      title: "Memory",
      w: 1,
      x: 1,
      y: 0,
      widgetType: "memory",
    },
    {
      h: 5,
      i: "cpu#1",
      title: "CPU",
      w: 1,
      x: 2,
      y: 0,
      widgetType: "cpu",
    },
    {
      h: 5,
      i: "nodes#1",
      title: "Nodes",
      w: 1,
      x: 3,
      y: 0,
      widgetType: "nodes",
    },
    {
      h: 5,
      i: "pods#1",
      title: "Pods",
      w: 1,
      x: 1,
      y: 5,
      widgetType: "pods",
    },
    {
      h: 5,
      i: "provision-time#1",
      title: "Provision time",
      w: 1,
      x: 2,
      y: 5,
      widgetType: "provision-time",
    },
    {
      h: 5,
      i: "provision-reliability#1",
      title: "Provision reliability",
      w: 1,
      x: 3,
      y: 5,
      widgetType: "provision-reliability",
    },
  ],
  lg: [],
  md: [],
  sm: [],
};
provisioningLayout.lg = provisioningLayout.xl;
provisioningLayout.md = provisioningLayout.xl;
let stackedY = 0;
provisioningLayout.sm = provisioningLayout.xl.map((item) => {
  const positioned = { ...item, w: 1, x: 0, y: stackedY };
  stackedY += positioned.h;
  return positioned;
});

export function HubClusterDashboardPageSurface({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  const [timeRange, setTimeRange] = useState<7 | 30>(7);
  const rangeLabel = `Last ${String(timeRange)} days`;
  const memoryTrend =
    timeRange === 7
      ? [52, 55, 54, 59, 61, 64, 68]
      : [
          43, 46, 48, 47, 51, 52, 54, 56, 55, 58, 59, 61, 60, 63, 64, 65, 64,
          66, 67, 68, 67, 69, 68, 70, 69, 68, 68, 67, 68, 68,
        ];
  const cpuTrend =
    timeRange === 7
      ? [48, 51, 49, 53, 50, 52, 54]
      : [
          42, 44, 43, 46, 45, 47, 48, 46, 49, 50, 48, 51, 50, 52, 51, 53, 52,
          54, 53, 55, 54, 53, 55, 54, 56, 55, 54, 53, 54, 54,
        ];
  const reliabilityTrend =
    timeRange === 7
      ? [92, 94, 93, 95, 96, 97, 96]
      : [
          89, 91, 90, 92, 91, 93, 94, 92, 93, 94, 95, 94, 96, 95, 96, 97, 95,
          96, 97, 96, 97, 98, 97, 96, 97, 96, 98, 97, 96, 96,
        ];
  const provisionP99Trend =
    timeRange === 7
      ? [11, 13, 12, 15, 14, 16, 14]
      : [
          10, 11, 12, 13, 12, 14, 13, 15, 14, 16, 15, 17, 16, 18, 17, 19, 18,
          20, 19, 21, 20, 22, 21, 23, 22, 24, 23, 25, 24, 26,
        ];

  return (
    <>
      <PageSection
        data-page-region="header"
        hasBodyWrapper={false}
        variant="default"
      >
        <Content>
          <Title headingLevel="h1" size="2xl">
            Provisioning dashboard
          </Title>
          <p>
            Monitor hub-cluster capacity and platform-wide gateway provisioning.
          </p>
        </Content>
      </PageSection>
      <PageSection data-page-region="body" isFilled variant="secondary">
        <DashboardNavigation
          current="Provisioning"
          showLayoutActions={false}
          updatedLabel="Updated 2 minutes ago"
        />
        <DashboardPurpose>
          Is the hub cluster healthy enough to host HyperShell services and
          provision gateways? Review current utilization, node and pod health,
          and provisioning reliability.
        </DashboardPurpose>
        <DashboardFilters
          actions={
            <>
              <Button variant="link" onClick={() => undefined}>
                Reset to default layout
              </Button>
              <Button
                variant="secondary"
                icon={<PlusCircleIcon />}
                onClick={() => undefined}
              >
                Add widgets
              </Button>
            </>
          }
          onTimeRangeChange={(range) => setTimeRange(range === 30 ? 30 : 7)}
          timeRange={timeRange}
          timeRanges={[7, 30]}
        />
        {state === "loading" ? (
          <DashboardLoading label="Loading provisioning dashboard metrics" />
        ) : state === "loadError" ? (
          <DashboardLoadError
            body="The provisioning metrics couldn't be loaded. Try again."
            title="Provisioning dashboard metrics are unavailable"
          />
        ) : (
          <MockupWidgetizedLayout template={provisioningLayout}>
            <DashboardWidget
              adminOnly
              title="System summary"
              icon={<TachometerAltIcon />}
            >
              <DashboardSummaryList
                footnote="Hub-cluster capacity and platform provisioning totals are visible to platform administrators."
                gap={18}
                items={[
                  { label: "Managed clusters", value: "8" },
                  { label: "Nodes", value: "12" },
                  { label: "Pods", value: "184" },
                  {
                    label: "Gateways",
                    trend: { direction: "up", tone: "positive" },
                    value: "42",
                  },
                  {
                    label: "Memory used",
                    trend: { direction: "up", tone: "negative" },
                    value: "68%",
                  },
                  {
                    label: "CPU used",
                    trend: { direction: "down", tone: "positive" },
                    value: "54%",
                  },
                ]}
              />
            </DashboardWidget>
            <DashboardWidget adminOnly title="Memory" icon={<MemoryIcon />}>
              <DashboardUtilization total={237} unit="GiB" value={161} />
              <DashboardSparkline
                caption={`${rangeLabel} - daily used memory (GiB)`}
                data={memoryTrend}
              />
            </DashboardWidget>
            <DashboardWidget adminOnly title="CPU" icon={<MicrochipIcon />}>
              <DashboardUtilization total={60} unit="cores" value={32} />
              <DashboardSparkline
                caption={`${rangeLabel} - daily used CPU (cores)`}
                data={cpuTrend}
              />
            </DashboardWidget>
            <DashboardWidget adminOnly title="Nodes" icon={<ServerIcon />}>
              <DashboardDonut
                ariaDesc="Node count by readiness"
                ariaTitle="Node status chart"
                label="Nodes"
                value="11 / 12"
                segments={[
                  {
                    label: "Ready",
                    value: 11,
                    color: chartStatusColor("success"),
                  },
                  {
                    label: "Not ready",
                    value: 1,
                    color: chartStatusColor("danger"),
                  },
                ]}
              />
            </DashboardWidget>
            <DashboardWidget adminOnly title="Pods" icon={<CubesIcon />}>
              <DashboardDonut
                ariaDesc="Pod count by phase"
                ariaTitle="Pod status chart"
                label="Pods"
                value="184"
                segments={[
                  {
                    label: "Running",
                    value: 164,
                    color: chartStatusColor("success"),
                  },
                  {
                    label: "Pending",
                    value: 8,
                    color: chartStatusColor("pending"),
                  },
                  {
                    label: "Failed",
                    value: 4,
                    color: chartStatusColor("danger"),
                  },
                  {
                    label: "Succeeded",
                    value: 8,
                    color: chartStatusColor("success"),
                  },
                  {
                    label: "Unknown",
                    value: 1,
                    color: chartStatusColor("unknown"),
                  },
                  { label: "Unused", value: 15, color: chartNeutralColor },
                ]}
              />
            </DashboardWidget>
            <DashboardWidget
              adminOnly
              title="Provision time"
              icon={<HourglassHalfIcon />}
            >
              {state === "partial" ? (
                <DashboardMetricUnavailable reason="load-failed" />
              ) : (
                <DashboardSummaryList
                  gap={8}
                  items={[
                    { label: "Average", value: "5m 12s" },
                    { label: "P50", value: "4m 48s" },
                    { label: "P95", value: "12m 06s" },
                    {
                      indicator: "attention",
                      label: "P99",
                      value: "14m 32s",
                    },
                    { label: "Target", value: "5m 00s" },
                  ]}
                  footnote="P99 target is 5 minutes; the warning state appears when P99 exceeds the target."
                >
                  <DashboardSparkline
                    caption={`${rangeLabel} - daily P99 time to ready`}
                    data={provisionP99Trend}
                  />
                </DashboardSummaryList>
              )}
            </DashboardWidget>
            <DashboardWidget
              adminOnly
              title="Provision reliability"
              icon={<ChartLineIcon />}
            >
              <DashboardSummaryList
                gap={8}
                items={[
                  { label: "Success rate (24h)", value: "96.2%" },
                  { label: "Successful", value: "52" },
                  { label: "Failed", value: "2" },
                  {
                    label: "Success rate change",
                    trend: { direction: "up", tone: "positive" },
                    value: "+3%",
                  },
                ]}
              >
                <DashboardSparkline
                  caption={`${rangeLabel} - daily success rate`}
                  data={reliabilityTrend}
                />
              </DashboardSummaryList>
            </DashboardWidget>
          </MockupWidgetizedLayout>
        )}
      </PageSection>
    </>
  );
}
