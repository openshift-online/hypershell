import { Button, Content, PageSection, Title } from "@patternfly/react-core";
import type { ExtendedTemplateConfig } from "@patternfly/widgetized-dashboard";
import {
  ChartLineIcon,
  CheckCircleIcon,
  ExclamationCircleIcon,
  OutlinedClockIcon,
  PlusCircleIcon,
  SyncAltIcon,
  TachometerAltIcon,
} from "@patternfly/react-icons";
import {
  DashboardSummaryList,
  DashboardSparkline,
  DashboardWidget,
  MockupWidgetizedLayout,
} from "../common/dashboard-widget";
import {
  DashboardFilters,
  DashboardNavigation,
  DashboardPurpose,
} from "../common/dashboard-controls";
import {
  DashboardLoadError,
  DashboardLoading,
  DashboardMetricUnavailable,
  DashboardPartialLoadWarning,
  type DashboardMockupState,
} from "../common/dashboard-states";

const reliabilityLayout: ExtendedTemplateConfig = {
  xl: [
    {
      h: 6,
      i: "reliability-summary#1",
      title: "Reliability summary",
      w: 3,
      x: 0,
      y: 0,
      widgetType: "reliability-summary",
    },
    {
      h: 5,
      i: "api-request-rate#1",
      title: "API request rate",
      w: 1,
      x: 0,
      y: 6,
      widgetType: "api-request-rate",
    },
    {
      h: 5,
      i: "api-error-rate#1",
      title: "API error rate",
      w: 1,
      x: 1,
      y: 6,
      widgetType: "api-error-rate",
    },
    {
      h: 5,
      i: "api-latency#1",
      title: "API latency",
      w: 1,
      x: 2,
      y: 6,
      widgetType: "api-latency",
    },
    {
      h: 5,
      i: "api-p95-latency#1",
      title: "API p95 latency",
      w: 1,
      x: 0,
      y: 11,
      widgetType: "api-p95-latency",
    },
    {
      h: 5,
      i: "oidc-client-sync#1",
      title: "OIDC client sync",
      w: 1,
      x: 1,
      y: 11,
      widgetType: "oidc-client-sync",
    },
    {
      h: 5,
      i: "state-accuracy#1",
      title: "State accuracy",
      w: 1,
      x: 2,
      y: 11,
      widgetType: "state-accuracy",
    },
    {
      h: 5,
      i: "reconciliation-failures#1",
      title: "Reconciliation failures",
      w: 1,
      x: 0,
      y: 16,
      widgetType: "reconciliation-failures",
    },
    {
      h: 5,
      i: "reconciliation-retries#1",
      title: "Reconciliation retries",
      w: 1,
      x: 1,
      y: 16,
      widgetType: "reconciliation-retries",
    },
    {
      h: 5,
      i: "reconciliation-lag#1",
      title: "Reconciliation lag",
      w: 1,
      x: 2,
      y: 16,
      widgetType: "reconciliation-lag",
    },
    {
      h: 5,
      i: "stale-resource-status-count#1",
      title: "Stale resource status",
      w: 1,
      x: 0,
      y: 21,
      widgetType: "stale-resource-status-count",
    },
  ],
  lg: [],
  md: [],
  sm: [],
};
reliabilityLayout.lg = reliabilityLayout.xl;
reliabilityLayout.md = reliabilityLayout.xl;
reliabilityLayout.sm = reliabilityLayout.xl.map((item, index) => ({
  ...item,
  h: index === 0 ? 8 : item.h,
  w: 1,
  x: 0,
  y: index === 0 ? 0 : 8 + 5 * (index - 1),
}));

const textStyle = { fontSize: 11 };
function ReliabilitySummary({
  adminOnly = true,
  icon,
  showHeader = true,
  title = "Reliability summary",
}: {
  adminOnly?: boolean;
  icon?: React.ReactNode;
  showHeader?: boolean;
  title?: string;
}) {
  return (
    <DashboardWidget
      adminOnly={adminOnly}
      icon={icon}
      showHeader={showHeader}
      title={title}
    >
      <div
        style={{
          columnGap: 32,
          display: "grid",
          gridTemplateColumns: "repeat(2, minmax(0, 1fr))",
        }}
      >
        <DashboardSummaryList
          gap={12}
          items={[
            {
              label: "Request rate",
              trend: { direction: "up", tone: "positive" },
              value: "12.500 requests/sec",
            },
            {
              label: "Error rate",
              trend: { direction: "up", tone: "positive" },
              value: "1.250 %",
            },
            {
              label: "Median latency",
              trend: { direction: "up", tone: "positive" },
              value: "0.084 sec",
            },
            {
              label: "API p95 latency",
              trend: { direction: "up", tone: "positive" },
              value: "0.142 sec",
            },
          ]}
        />
        <DashboardSummaryList
          gap={8}
          items={[
            { label: "Reconciliation failures", value: "23 failures" },
            { label: "Reconciliation retries", value: "16 retries" },
            {
              label: "Reconciliation successes",
              trend: { direction: "up", tone: "positive" },
              value: "307 successes",
            },
            { label: "Reconciliation lag", value: "0.047 sec" },
            {
              label: "Stale resource status",
              trend: { direction: "up", tone: "positive" },
              value: "22 count",
            },
            {
              label: "OIDC client sync",
              trend: { direction: "up", tone: "positive" },
              value: "97.6%",
            },
            {
              label: "State accuracy",
              trend: { direction: "up", tone: "positive" },
              value: "94.2%",
            },
          ]}
        />
      </div>
    </DashboardWidget>
  );
}
function MetricWidget({
  adminOnly = true,
  icon,
  showHeader = true,
  title,
  value,
  description,
  children,
}: {
  adminOnly?: boolean;
  icon?: React.ReactNode;
  showHeader?: boolean;
  title: string;
  value: string;
  description: string;
  children?: React.ReactNode;
}) {
  return (
    <DashboardWidget
      adminOnly={adminOnly}
      icon={icon}
      showHeader={showHeader}
      title={title}
    >
      <div style={{ textAlign: "center" }}>
        <Title headingLevel="h3" size="md">
          {value}
        </Title>
        <Content component="small">(last 5 minutes)</Content>
      </div>
      {children ?? <DashboardSparkline caption="Last 24 hours" />}
      <Content
        component="small"
        style={{ display: "block", marginTop: 8, ...textStyle }}
      >
        {description}
      </Content>
    </DashboardWidget>
  );
}
function ReconciliationFailures({
  adminOnly = true,
  icon,
  showHeader = true,
  title = "Reconciliation failures",
}: {
  adminOnly?: boolean;
  icon?: React.ReactNode;
  showHeader?: boolean;
  title?: string;
}) {
  return (
    <DashboardWidget
      adminOnly={adminOnly}
      icon={icon}
      showHeader={showHeader}
      title={title}
    >
      <div
        style={{
          display: "grid",
          gap: 10,
          gridTemplateColumns: "1fr 1fr",
          ...textStyle,
        }}
      >
        <strong>Invalid Config</strong>
        <span>Missing Prerequisite &nbsp; 8</span>
        <strong>Identity Invalid</strong>
        <span>3</span>
      </div>
      <DashboardSparkline
        caption="Last 24 hours"
        data={[2, 8, 3, 11, 4, 8, 2, 5, 3, 7, 4, 6]}
      />
      <Content component="small" style={textStyle}>
        The current value is the number of failed reconciliation attempts during
        the last 24 hours.
      </Content>
    </DashboardWidget>
  );
}
function ReconciliationRetries({
  adminOnly = true,
  icon,
  showHeader = true,
  title = "Reconciliation retries",
}: {
  adminOnly?: boolean;
  icon?: React.ReactNode;
  showHeader?: boolean;
  title?: string;
}) {
  return (
    <DashboardWidget
      adminOnly={adminOnly}
      icon={icon}
      showHeader={showHeader}
      title={title}
    >
      <div style={{ textAlign: "center" }}>
        <Title headingLevel="h3" size="md">
          16 retries
        </Title>
        <Content component="small">(last 24 hours)</Content>
      </div>
      <div
        style={{
          display: "grid",
          gap: 8,
          gridTemplateColumns: "1fr 1fr",
          marginTop: 18,
          ...textStyle,
        }}
      >
        <strong>K8s Conflict</strong>
        <span>Grpc Unavailable &nbsp; 5</span>
        <strong>Keycloak Transient</strong>
        <span>Dependency Not Ready &nbsp; 2</span>
      </div>
      <DashboardSparkline
        caption="Last 24 hours"
        data={[1, 5, 2, 4, 1, 3, 2, 6, 2, 4]}
      />
    </DashboardWidget>
  );
}
export function ReliabilityDashboardPageSurface({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <>
      <PageSection
        data-page-region="header"
        hasBodyWrapper={false}
        variant="default"
      >
        <Content>
          <Title headingLevel="h1" size="2xl">
            Reliability
          </Title>
          <p>
            API request rate, 5xx error rate, median latency, API p95 latency,
            OIDC client sync, and state accuracy with 24-hour hourly trends.
            Metrics refresh every 15 minutes.
          </p>
        </Content>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="secondary"
      >
        <div style={{ display: "grid", gap: 8 }}>
          <DashboardNavigation
            current="Reliability"
            showLayoutActions={false}
            updatedLabel="Updated 2 minutes ago"
          />
          <DashboardPurpose>
            This dashboard answers: Is the platform serving requests reliably?
            Are reconciliations failing, retrying, or falling behind? Are there
            incidents or alerts requiring investigation? These platform-wide
            operational signals are for platform administrators; production
            views should scope them to permitted gateways where supported.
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
            showRange={false}
          />
          {state === "partial" ? <DashboardPartialLoadWarning /> : null}
          {state === "loading" ? (
            <DashboardLoading label="Loading reliability dashboard metrics" />
          ) : state === "loadError" ? (
            <DashboardLoadError
              body="The reliability metrics couldn't be loaded. Try again."
              title="Reliability dashboard metrics are unavailable"
            />
          ) : (
            <MockupWidgetizedLayout
              columns={{ xl: 3, lg: 3, md: 3, sm: 1 }}
              template={reliabilityLayout}
            >
              <ReliabilitySummary
                adminOnly
                icon={<ChartLineIcon />}
                title="Reliability summary"
              />
              <MetricWidget
                adminOnly
                icon={<TachometerAltIcon />}
                title="API request rate"
                value="12.500 requests/sec"
                description="The current API request rate is the average number of requests per second over the last 5 minutes. Each trend point is an hourly sample from the previous 24 hours."
              />
              <MetricWidget
                adminOnly
                icon={<ExclamationCircleIcon />}
                title="API error rate"
                value="1.250 %"
                description="The current API error rate is the percentage of API requests that returned an HTTP 5xx response over the last 5 minutes."
              />
              <MetricWidget
                adminOnly
                icon={<OutlinedClockIcon />}
                title="API latency"
                value="0.084 sec"
                description="The current API latency is the median response time for API requests over the last 5 minutes."
              />
              <MetricWidget
                adminOnly
                icon={<OutlinedClockIcon />}
                title="API p95 latency"
                value="0.142 sec"
                description="The current API p95 latency is the 95th-percentile response time for API requests over the last 5 minutes. Target: 0.500 sec."
              />
              <DashboardWidget
                adminOnly
                icon={<CheckCircleIcon />}
                title="OIDC client sync"
              >
                <DashboardSummaryList
                  gap={8}
                  items={[
                    { label: "Accuracy", value: "97.6%" },
                    { label: "Synced clients", value: "41 / 42" },
                    { label: "Expected clients", value: "42" },
                    { label: "Keycloak status", value: "Connected" },
                  ]}
                  footnote="Shows Unknown when expected clients or Keycloak status can't be determined."
                />
              </DashboardWidget>
              <DashboardWidget
                adminOnly
                icon={<TachometerAltIcon />}
                title="State accuracy"
              >
                {state === "partial" ? (
                  <DashboardMetricUnavailable reason="load-failed" />
                ) : (
                  <DashboardSummaryList
                    gap={8}
                    items={[
                      { label: "Accuracy", value: "94.2%" },
                      {
                        label: "Observed matching desired",
                        value: "290 / 312",
                      },
                      { label: "Stale resources", value: "22" },
                    ]}
                    footnote="The raw stale-resource count remains visible on the Stale resource status widget."
                  />
                )}
              </DashboardWidget>
              <ReconciliationFailures
                adminOnly
                icon={<ExclamationCircleIcon />}
                title="Reconciliation failures"
              />
              <ReconciliationRetries
                adminOnly
                icon={<SyncAltIcon />}
                title="Reconciliation retries"
              />
              <MetricWidget
                adminOnly
                icon={<OutlinedClockIcon />}
                title="Reconciliation lag"
                value="0.047 sec"
                description="The current reconciliation lag is the median time, in seconds, from when a reconciliation becomes eligible to when it completes."
              />
              <MetricWidget
                adminOnly
                icon={<CheckCircleIcon />}
                title="Stale resource status"
                value="22 count"
                description="The current value is the number of resources whose observed status hasn't caught up with their desired state."
              />
            </MockupWidgetizedLayout>
          )}
        </div>
      </PageSection>
    </>
  );
}

export { ReliabilityDashboardMockup } from "./reliability-dashboard-mockup";
