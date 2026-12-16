import { render, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { describe, expect, it } from "vitest";
import { IntlProvider } from "react-intl";

import type { UsageMetric } from "../application/dashboard-types";
import { messages } from "../messages";
import {
  UsageGatewayActivityCard,
  UsageSandboxLifetimeCard,
  UsageSandboxUtilizationCard,
  UsageTrendCard,
} from "./usage-dashboard-widgets";

const messageCatalog = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);

function renderWithIntl(ui: ReactElement) {
  return render(
    <IntlProvider locale="en" messages={messageCatalog}>
      {ui}
    </IntlProvider>,
  );
}

function expectSummaryRows(container: HTMLElement, count: number) {
  expect(
    container.querySelector(".hypershell-dashboard-summary-list"),
  ).toBeTruthy();
  expect(
    container.querySelectorAll(".hypershell-dashboard-summary-list strong"),
  ).toHaveLength(count);
}

const requestVolumeMetric: UsageMetric = {
  id: "gateway-request-volume",
  trend: {
    isPartial: true,
    points: [
      { label: "2026-10-14", value: 120 },
      { label: "2026-10-15", value: null },
    ],
  },
  unit: "requests",
  value: "1240000",
};

const activeGatewaysMetric: UsageMetric = {
  activeSharePercent: "74.23",
  id: "active-gateways",
  total: "97",
  unit: "gateways",
  value: "72",
};

const sandboxUtilizationMetric: UsageMetric = {
  id: "sandbox-utilization",
  total: "340",
  unit: "sandboxes",
  value: "214",
};

const sandboxLifetimeMetric: UsageMetric = {
  id: "sandbox-lifetime",
  sandboxLifetime: {
    mean: "67320",
    p50: "29520",
    p95: "367200",
  },
  value: "67320",
};

const gatewayRequestVolumeTitle =
  messages.usageWidgetGatewayRequestVolume.defaultMessage;
const gatewayErrorRateTitle =
  messages.usageWidgetGatewayErrorRate.defaultMessage;

describe("usage dashboard widgets", () => {
  it("renders request values and partial-data notices", () => {
    renderWithIntl(
      <UsageTrendCard
        metric={requestVolumeMetric}
        title={gatewayRequestVolumeTitle}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getByText(/1240000 requests/u)).toBeTruthy();
    expect(screen.getByText("Requests in the selected range")).toBeTruthy();
    expect(screen.getByText("Partial data")).toBeTruthy();
  });

  it("renders active gateway inventory details", () => {
    const { container } = renderWithIntl(
      <UsageGatewayActivityCard
        metric={activeGatewaysMetric}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getByText("72 gateways")).toBeTruthy();
    expect(screen.getByText("Provisioned gateways")).toBeTruthy();
    expect(screen.getByText("97")).toBeTruthy();
    expect(screen.getByText("74.23%")).toBeTruthy();
    expectSummaryRows(container, 2);
  });

  it("renders sandbox utilization counts", () => {
    const { container } = renderWithIntl(
      <UsageSandboxUtilizationCard
        metric={sandboxUtilizationMetric}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getByText("Active sandboxes")).toBeTruthy();
    expect(screen.getAllByText("214").length).toBeGreaterThan(0);
    expect(screen.getByText("Provisioned sandboxes")).toBeTruthy();
    expect(screen.getByText("340")).toBeTruthy();
    expectSummaryRows(container, 2);
    expect(
      container.querySelector(
        ".hypershell-dashboard-utilization-chart__donut svg",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-OPS-13.02
  it("shows the utilization level with the shared status icon", () => {
    const { container } = renderWithIntl(
      <UsageSandboxUtilizationCard
        metric={sandboxUtilizationMetric}
        unavailableReason="no-data"
      />,
    );

    // 214 of 340 is 63%, which is at or above the 60% warning threshold.
    expect(screen.getByText("High utilization: 63%")).toBeTruthy();
    expect(
      container.querySelector(
        ".hypershell-dashboard-utilization-chart__status .pf-m-warning",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-OPS-13.02
  it("shows critical utilization at or above 90%", () => {
    const { container } = renderWithIntl(
      <UsageSandboxUtilizationCard
        metric={{ ...sandboxUtilizationMetric, value: "323" }}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getByText("Critical utilization: 95%")).toBeTruthy();
    expect(
      container.querySelector(
        ".hypershell-dashboard-utilization-chart__status .pf-m-danger",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-OPS-13.02
  it("shows normal utilization below 60%", () => {
    const { container } = renderWithIntl(
      <UsageSandboxUtilizationCard
        metric={{ ...sandboxUtilizationMetric, value: "34" }}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getByText("Normal utilization: 10%")).toBeTruthy();
    expect(
      container.querySelector(
        ".hypershell-dashboard-utilization-chart__status .pf-m-success",
      ),
    ).toBeTruthy();
  });

  it("renders sandbox lifetime percentiles", () => {
    const { container } = renderWithIntl(
      <UsageSandboxLifetimeCard
        metric={sandboxLifetimeMetric}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getAllByText("18h 42m").length).toBeGreaterThan(0);
    expect(screen.getByText("P50 lifetime")).toBeTruthy();
    expect(screen.getByText("8h 12m")).toBeTruthy();
    expect(screen.getByText("P95 lifetime")).toBeTruthy();
    expect(screen.getByText("4d 6h")).toBeTruthy();
    expectSummaryRows(container, 2);
  });

  it("renders partial lifetime percentiles without inventing a mean", () => {
    renderWithIntl(
      <UsageSandboxLifetimeCard
        metric={{
          ...sandboxLifetimeMetric,
          sandboxLifetime: { p50: "100", p95: "300" },
          value: "NaN",
        }}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getByText("Metric couldn't be determined")).toBeTruthy();
    expect(screen.getByText("1m 40s")).toBeTruthy();
    expect(screen.getByText("5m 00s")).toBeTruthy();
  });

  // Verifies: WEB-OPS-08
  it("renders unavailable states when metrics are omitted", () => {
    renderWithIntl(
      <UsageTrendCard
        metric={undefined}
        title={gatewayErrorRateTitle}
        unavailableReason="load-failed"
      />,
    );
    renderWithIntl(
      <UsageGatewayActivityCard
        metric={undefined}
        unavailableReason="load-failed"
      />,
    );
    renderWithIntl(
      <UsageSandboxUtilizationCard
        metric={undefined}
        unavailableReason="no-data"
      />,
    );
    renderWithIntl(
      <UsageSandboxLifetimeCard
        metric={undefined}
        unavailableReason="no-data"
      />,
    );

    expect(screen.getAllByText("Metric unavailable")).toHaveLength(4);
    expect(screen.getAllByText("This metric couldn't be loaded.")).toHaveLength(
      2,
    );
    expect(screen.getAllByText("No data is available yet.")).toHaveLength(2);
  });
});
