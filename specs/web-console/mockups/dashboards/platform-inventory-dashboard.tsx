import { Button, Content, PageSection, Title } from "@patternfly/react-core";
import { PlusCircleIcon } from "@patternfly/react-icons";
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
import { DashboardDonut, DashboardWidget } from "../common/dashboard-widget";
import {
  chartCategoricalColor,
  chartNeutralColor,
} from "../common/chart-colors";
import { MockupShell } from "../shell/mockup-template";

const Row = ({ label, value }: { label: string; value: string }) => (
  <div
    style={{ display: "flex", fontSize: 12, justifyContent: "space-between" }}
  >
    <span>{label}</span>
    <strong>{value}</strong>
  </div>
);

export function PlatformInventoryDashboardPageSurface({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <>
      <PageSection data-page-region="header" hasBodyWrapper={false}>
        <Content>
          <Title headingLevel="h1" size="2xl">
            Platform inventory
          </Title>
          <p>
            Review the managed clusters available across the HyperShell
            platform.
          </p>
        </Content>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="secondary"
      >
        <DashboardNavigation
          current="Inventory"
          showLayoutActions={false}
          updatedLabel="Updated 2 minutes ago"
        />
        <DashboardPurpose>
          How large is the managed cluster fleet, and where is it distributed?
          Use this system-wide view to understand provider and regional
          coverage.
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
        />
        {state === "partial" ? <DashboardPartialLoadWarning /> : null}
        {state === "loading" ? (
          <DashboardLoading label="Loading platform inventory metrics" />
        ) : state === "loadError" ? (
          <DashboardLoadError
            body="The platform inventory couldn't be loaded. Try again."
            title="Platform inventory metrics are unavailable"
          />
        ) : (
          <div
            style={{
              display: "grid",
              gap: 8,
              gridTemplateColumns: "repeat(4, minmax(0, 1fr))",
              gridTemplateRows: "280px",
            }}
          >
            <DashboardWidget adminOnly title="Inventory summary">
              <div style={{ display: "grid", gap: 18 }}>
                <Row label="Managed clusters" value="8" />
                <Row label="Recently added (30d)" value="2" />
                <Row label="Healthy clusters" value="7" />
                <Row label="Clusters needing attention" value="1" />
                <Content component="small">
                  Counts represent the complete platform inventory.
                </Content>
              </div>
            </DashboardWidget>
            <DashboardWidget adminOnly title="Cluster providers">
              <DashboardDonut
                ariaDesc="Managed cluster count by provider"
                ariaTitle="Managed cluster providers chart"
                label="Providers"
                value="8"
                segments={[
                  { label: "AWS", value: 4, color: chartCategoricalColor(0) },
                  {
                    label: "IBM Cloud",
                    value: 3,
                    color: chartCategoricalColor(1),
                  },
                  { label: "Other", value: 1, color: chartNeutralColor },
                ]}
              />
            </DashboardWidget>
            <DashboardWidget
              adminOnly
              title="Cluster regions"
              style={{ gridColumn: "3 / span 2" }}
            >
              {state === "partial" ? (
                <DashboardMetricUnavailable reason="load-failed" />
              ) : (
                <DashboardDonut
                  ariaDesc="Managed cluster count by region"
                  ariaTitle="Managed cluster regions chart"
                  label="Regions"
                  value="8"
                  segments={[
                    {
                      label: "us-east",
                      value: 3,
                      color: chartCategoricalColor(0),
                    },
                    {
                      label: "us-central",
                      value: 2,
                      color: chartCategoricalColor(1),
                    },
                    {
                      label: "eu-west",
                      value: 2,
                      color: chartCategoricalColor(2),
                    },
                    {
                      label: "ap-south",
                      value: 1,
                      color: chartCategoricalColor(3),
                    },
                  ]}
                />
              )}
            </DashboardWidget>
          </div>
        )}
      </PageSection>
    </>
  );
}

export function PlatformInventoryDashboardMockup({
  state = "default",
}: {
  state?: DashboardMockupState;
}) {
  return (
    <MockupShell activeSection="dashboard">
      <PlatformInventoryDashboardPageSurface state={state} />
    </MockupShell>
  );
}
