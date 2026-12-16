import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { IntlProvider } from "react-intl";

import { createDashboardOperations } from "../application/dashboard-operations";
import type { OperationalDashboardMetrics } from "../application/dashboard-types";
import { DashboardUiProvider } from "../dashboard-ui-provider";
import { mockOperationalDashboardMetrics } from "../fixtures/mock-operational-dashboard-metrics";
import { messages } from "../messages";
import {
  CertificateHealthCard,
  DashboardMetricUnavailable,
  SystemSummaryCard,
} from "./dashboard-widget";
import { OperationalDashboardPage } from "./operational-dashboard-page";

const messageCatalog = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);

const metrics: OperationalDashboardMetrics = {
  ...mockOperationalDashboardMetrics,
  lastSuccessfulRefresh: new Date("2026-10-27T14:00:00.000Z"),
};

const metricsWithoutReleasesAndCertificates: OperationalDashboardMetrics = {
  ...metrics,
  metrics: metrics.metrics.filter(
    (metric) =>
      metric.id !== "gateway-releases" && metric.id !== "certificate-health",
  ),
};

function deferredMetrics() {
  const pending: {
    resolve?: (value: OperationalDashboardMetrics) => void;
  } = {};
  const promise = new Promise<OperationalDashboardMetrics>((resolve) => {
    pending.resolve = resolve;
  });

  return { pending, promise };
}

function getRetryButton(name: string) {
  return screen.getByRole<HTMLButtonElement>("button", { name });
}

function renderPage(
  isAdmin: boolean,
  {
    getOperationalMetrics = () => Promise.resolve(metrics),
    loadFromQuery = false,
    pageMetrics = metrics,
  }: {
    getOperationalMetrics?: () => Promise<OperationalDashboardMetrics>;
    loadFromQuery?: boolean;
    pageMetrics?: OperationalDashboardMetrics;
  } = {},
) {
  const dashboard = createDashboardOperations({
    controlPlane: {
      getOperationalMetrics,
      getReliabilityMetrics: () => Promise.resolve(metrics),
      getAdoptionMetrics: () => Promise.resolve(metrics),
    },
  });

  window.localStorage.clear();

  render(
    <IntlProvider locale="en" messages={messageCatalog}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <DashboardUiProvider
          dashboard={dashboard}
          isAdmin={isAdmin}
          navigation={{
            adoptionHref: "/dashboard/adoption",
            collectionHref: "/",
            dashboardHref: "/dashboard",
            inventoryHref: "/dashboard/inventory",
            provisioningHref: "/dashboard/provisioning",
            reliabilityHref: "/dashboard/reliability",
            usageHref: "/dashboard/usage",
            navigate: () => undefined,
          }}
        >
          <OperationalDashboardPage
            metrics={loadFromQuery ? undefined : pageMetrics}
          />
        </DashboardUiProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("OperationalDashboardPage", () => {
  it("renders certificate health unavailable when no population is mapped", () => {
    render(
      <IntlProvider locale="en" messages={messageCatalog}>
        <CertificateHealthCard
          metric={{ id: "certificate-health", value: "Unavailable" }}
        />
      </IntlProvider>,
    );

    expect(screen.getByText("Metric unavailable")).toBeTruthy();
    expect(screen.getByText("No data is available yet.")).toBeTruthy();
    expect(screen.queryByText("0 / 0")).toBeNull();
  });

  // Verifies: WEB-OPS-08
  it("shows the localized Unknown value in summary rows without data", () => {
    render(
      <IntlProvider locale="en" messages={messageCatalog}>
        <SystemSummaryCard metrics={[]} />
      </IntlProvider>,
    );

    expect(screen.getAllByText("Unknown")).toHaveLength(6);
    expect(screen.queryByText("-")).toBeNull();
  });

  // Verifies: WEB-OPS-36
  it("shows the shared danger status icon for high utilization", () => {
    const { container } = render(
      <IntlProvider locale="en" messages={messageCatalog}>
        <SystemSummaryCard
          metrics={[{ id: "memory", total: "100", unit: "GiB", value: "95" }]}
        />
      </IntlProvider>,
    );

    const icon = container.querySelector(
      ".hypershell-dashboard-summary-utilization-status .pf-v6-c-icon__content",
    );
    expect(icon?.classList.contains("pf-m-danger")).toBe(true);
  });

  // Verifies: WEB-OPS-08
  it.each([
    ["no-data", "No data is available yet."],
    ["not-configured", "This metric isn't configured."],
    ["load-failed", "This metric couldn't be loaded."],
  ] as const)("renders the %s unavailable reason", (reason, body) => {
    render(
      <IntlProvider locale="en" messages={messageCatalog}>
        <DashboardMetricUnavailable reason={reason} />
      </IntlProvider>,
    );

    expect(
      screen.getByRole("heading", { level: 3, name: "Metric unavailable" }),
    ).toBeTruthy();
    expect(screen.getByText(body)).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });

  // Verifies: WEB-OPS-08.02, WEB-OPS-08.03
  it("chooses the unavailable reason from the failed sources", () => {
    renderPage(true, {
      pageMetrics: {
        ...metricsWithoutReleasesAndCertificates,
        failedSources: ["gateway-release-distribution"],
      },
    });

    expect(screen.getAllByText("This metric couldn't be loaded.")).toHaveLength(
      1,
    );
    expect(screen.getAllByText("No data is available yet.")).toHaveLength(1);
  });

  // Verifies: WEB-OPS-35.01, WEB-OPS-35.02
  it("retries a total load failure from the danger alert", async () => {
    let calls = 0;
    const retry = deferredMetrics();
    renderPage(true, {
      getOperationalMetrics: () => {
        calls += 1;
        return calls === 1
          ? Promise.reject(new Error("metrics unavailable"))
          : retry.promise;
      },
      loadFromQuery: true,
    });

    await screen.findByText("Operational dashboard metrics are unavailable");
    expect(getRetryButton("Retry").disabled).toBe(false);
    expect(
      document.querySelector(".hypershell-dashboard-widget-layout"),
    ).toBeNull();

    fireEvent.click(getRetryButton("Retry"));

    await waitFor(() => {
      expect(getRetryButton("Retry").disabled).toBe(true);
    });
    expect(calls).toBe(2);

    retry.pending.resolve?.(metrics);

    await waitFor(() => {
      expect(
        screen.queryByText("Operational dashboard metrics are unavailable"),
      ).toBeNull();
    });
    expect(
      document.querySelector(".hypershell-dashboard-widget-layout"),
    ).not.toBeNull();
  });

  // Verifies: WEB-OPS-35
  it("retries every source from the partial-load warning", async () => {
    let calls = 0;
    const retry = deferredMetrics();
    renderPage(true, {
      getOperationalMetrics: () => {
        calls += 1;
        return calls === 1
          ? Promise.resolve({
              ...metricsWithoutReleasesAndCertificates,
              failedSources: ["gateway-release-distribution"],
            })
          : retry.promise;
      },
      loadFromQuery: true,
    });

    expect(
      await screen.findAllByRole("button", { name: "Refresh all data now" }),
    ).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(screen.getByText("This metric couldn't be loaded.")).toBeTruthy();
    expect(getRetryButton("Refresh all data now").disabled).toBe(false);

    fireEvent.click(getRetryButton("Refresh all data now"));

    await waitFor(() => {
      expect(getRetryButton("Refresh all data now").disabled).toBe(true);
    });
    expect(calls).toBe(2);

    retry.pending.resolve?.(metrics);

    await waitFor(() => {
      expect(
        screen.queryByRole("button", { name: "Refresh all data now" }),
      ).toBeNull();
    });
    expect(screen.queryByText("This metric couldn't be loaded.")).toBeNull();
  });

  it("marks every Overview widget as System data for admins", () => {
    renderPage(true);

    const systemWidgets = Array.from(
      document.querySelectorAll(".hypershell-dashboard-widget--system"),
    );

    expect(systemWidgets).toHaveLength(9);
    expect(
      systemWidgets.every((widget) =>
        widget.getAttribute("aria-label")?.endsWith("System"),
      ),
    ).toBe(true);
    expect(screen.queryByText("Admin")).toBeNull();
  });

  it("omits System widget headers for non-admins", () => {
    renderPage(false);

    expect(
      document.querySelector(".hypershell-dashboard-widget--system"),
    ).toBeNull();
    expect(screen.queryByText("Admin")).toBeNull();
  });
});
