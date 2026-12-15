import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { IntlProvider } from "react-intl";

import { createDashboardOperations } from "../application/dashboard-operations";
import type { OperationalDashboardMetrics } from "../application/dashboard-types";
import { DashboardUiProvider } from "../dashboard-ui-provider";
import { mockReliabilityDashboardMetrics } from "../fixtures/mock-reliability-dashboard-metrics";
import { messages } from "../messages";
import { ReliabilityDashboardPage } from "./reliability-dashboard-page";

const messageCatalog = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);

const emptyMetrics: OperationalDashboardMetrics = {
  lastSuccessfulRefresh: new Date(),
  metrics: [],
};

function renderPage(
  getReliabilityMetrics: () => Promise<OperationalDashboardMetrics>,
) {
  const dashboard = createDashboardOperations({
    controlPlane: {
      getAdoptionMetrics: () => Promise.resolve(emptyMetrics),
      getOperationalMetrics: () => Promise.resolve(emptyMetrics),
      getReliabilityMetrics,
    },
  });
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  window.localStorage.clear();

  render(
    <IntlProvider locale="en" messages={messageCatalog}>
      <QueryClientProvider client={queryClient}>
        <DashboardUiProvider
          dashboard={dashboard}
          isAdmin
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
          <ReliabilityDashboardPage />
        </DashboardUiProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

describe("ReliabilityDashboardPage", () => {
  // Verifies: WEB-OPS-35
  it("retries a total load failure from the danger alert", async () => {
    let calls = 0;
    const pending: {
      resolve?: (metrics: OperationalDashboardMetrics) => void;
    } = {};
    renderPage(() => {
      calls += 1;
      if (calls === 1) {
        return Promise.reject(new Error("reliability metrics unavailable"));
      }
      return new Promise((resolve) => {
        pending.resolve = resolve;
      });
    });

    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(
      screen.getByText("Reliability dashboard metrics are unavailable"),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "The reliability metrics couldn't be loaded. Try again.",
      ),
    ).toBeTruthy();
    expect((retry as HTMLButtonElement).disabled).toBe(false);

    fireEvent.click(retry);

    await waitFor(() => {
      expect(
        (screen.getByRole("button", { name: "Retry" }) as HTMLButtonElement)
          .disabled,
      ).toBe(true);
    });
    expect(calls).toBe(2);

    pending.resolve?.(mockReliabilityDashboardMetrics);

    await waitFor(() => {
      expect(
        screen.queryByText("Reliability dashboard metrics are unavailable"),
      ).toBeNull();
    });
    expect(screen.getAllByText("API request rate").length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  // Verifies: WEB-OPS-08, WEB-OPS-35
  it("keeps exactly one Retry on the partial-load warning", async () => {
    renderPage(() =>
      Promise.resolve({
        ...mockReliabilityDashboardMetrics,
        failedSources: ["oidc-client-sync"],
        metrics: mockReliabilityDashboardMetrics.metrics.filter(
          (metric) => metric.id !== "oidc-client-sync",
        ),
      }),
    );

    expect(
      await screen.findAllByRole("button", { name: "Refresh all data now" }),
    ).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(screen.getAllByText("This metric couldn't be loaded.")).toHaveLength(
      1,
    );
  });
});
