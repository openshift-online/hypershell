import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";
import { IntlProvider } from "react-intl";

import { createDashboardOperations } from "../application/dashboard-operations";
import type { OperationalDashboardMetrics } from "../application/dashboard-types";
import {
  mockAdoptionDashboardMetrics,
  mockAdoptionDashboardUnavailableMetrics,
} from "../fixtures/mock-adoption-dashboard-metrics";
import { messages } from "../messages";
import { DashboardUiProvider } from "../dashboard-ui-provider";
import { AdoptionDashboardPage } from "./adoption-dashboard-page";

const messageCatalog = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);

function renderPage(
  metrics = mockAdoptionDashboardMetrics,
  isAdmin = true,
): ReturnType<typeof render> {
  return renderDashboard({ isAdmin, metrics });
}

function renderDashboard({
  getAdoptionMetrics = () =>
    Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
  isAdmin = true,
  metrics,
}: {
  getAdoptionMetrics?: () => Promise<OperationalDashboardMetrics>;
  isAdmin?: boolean;
  metrics?: OperationalDashboardMetrics;
}): ReturnType<typeof render> {
  const dashboard = createDashboardOperations({
    controlPlane: {
      getOperationalMetrics: () =>
        Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
      getReliabilityMetrics: () =>
        Promise.resolve({ lastSuccessfulRefresh: new Date(), metrics: [] }),
      getAdoptionMetrics,
    },
  });

  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  return render(
    <IntlProvider locale="en" messages={messageCatalog}>
      <QueryClientProvider client={queryClient}>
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
            navigate: vi.fn(),
          }}
        >
          <AdoptionDashboardPage metrics={metrics} />
        </DashboardUiProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

function getValue(label: string): string {
  const term = screen
    .getAllByText(label)
    .find((element) => element.tagName === "SPAN")
    ?.closest("dt");
  expect(term).not.toBeNull();
  return (term?.nextElementSibling?.textContent ?? "").trim();
}

describe("AdoptionDashboardPage", () => {
  it("marks every widget as System data for admins", () => {
    renderPage();

    const systemWidgets = Array.from(
      document.querySelectorAll(".hypershell-dashboard-widget--system"),
    );

    expect(systemWidgets).toHaveLength(3);
    expect(
      systemWidgets.every((widget) =>
        widget.getAttribute("aria-label")?.endsWith("System"),
      ),
    ).toBe(true);
  });

  it("omits System headers for non-admins", () => {
    renderPage(mockAdoptionDashboardMetrics, false);

    expect(
      document.querySelector(".hypershell-dashboard-widget--system"),
    ).toBeNull();
  });

  it("renders aggregate adoption values", () => {
    renderPage();

    expect(
      screen.getByRole("heading", { name: /450 registered users/u }),
    ).toBeTruthy();
    expect(getValue("New registrations (selected period)")).toBe("48");
    expect(getValue("Daily active users")).toBe("186");
    expect(getValue("Weekly active users")).toBe("312");
    expect(getValue("Monthly active users")).toBe("398");
    expect(getValue("Inactive users (30+ days)")).toBe("52");
    expect(getValue("First gateway conversion")).toBe("306");
    expect(screen.getByText("First gateway conversion: 306")).toBeTruthy();
    expect(screen.getByText("Not converted: 144")).toBeTruthy();
    expect(screen.getByText("68.0%")).toBeTruthy();
    expect(screen.queryByText("Organizations and fleets")).toBeNull();
    expect(
      screen.getByRole("heading", { name: "New registrations" }),
    ).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Active users" })).toBeTruthy();
    expect(
      screen.getAllByText("Last 7 days - daily bucket - UTC"),
    ).toHaveLength(2);
    expect(getValue("7-day retention")).toBe("78.0");
    expect(getValue("30-day retention")).toBe("Unknown");
  });

  it("changes the selected registration window without a page reload", () => {
    renderPage();

    fireEvent.change(screen.getByLabelText("Time range"), {
      target: { value: "30" },
    });

    expect(getValue("New registrations (selected period)")).toBe("123");
    expect(
      screen.getAllByText("Last 30 days - daily bucket - UTC"),
    ).toHaveLength(2);
  });

  // Verifies: WEB-OPS-08
  it("renders localized unavailable states for omitted fields", () => {
    renderPage(mockAdoptionDashboardUnavailableMetrics);

    expect(
      screen.getByRole("heading", { name: /450 registered users/u }),
    ).toBeTruthy();
    expect(screen.getAllByText("Metric unavailable")).toHaveLength(3);
    expect(screen.getAllByText("No data is available yet.")).toHaveLength(3);
  });

  // Verifies: ADO-DASH-08.01
  it("shows Unknown, not a hyphen, in summary rows for omitted fields", () => {
    renderPage(mockAdoptionDashboardUnavailableMetrics);

    expect(getValue("Daily active users")).toBe("Unknown");
    expect(getValue("7-day retention")).toBe("Unknown");
    expect(getValue("First gateway conversion")).toBe("Unknown");
    expect(screen.queryByText("-")).toBeNull();
  });

  // Verifies: WEB-OPS-08
  it("names a load failure when the adoption source failed", () => {
    renderPage({
      failedSources: ["adoption"],
      lastSuccessfulRefresh: new Date(),
      metrics: [],
    });

    expect(screen.getAllByText("This metric couldn't be loaded.")).toHaveLength(
      3,
    );
    expect(screen.queryByText("No data is available yet.")).toBeNull();
  });

  // Verifies: WEB-OPS-08
  it("shows no data when the adoption source loaded without the metric", () => {
    renderPage({ lastSuccessfulRefresh: new Date(), metrics: [] });

    expect(screen.getAllByText("No data is available yet.")).toHaveLength(3);
    expect(screen.queryByText("This metric couldn't be loaded.")).toBeNull();
  });

  // Verifies: WEB-OPS-35
  it("retries a total load failure from the danger alert", async () => {
    let calls = 0;
    const pending: {
      resolve?: (metrics: OperationalDashboardMetrics) => void;
    } = {};
    renderDashboard({
      getAdoptionMetrics: () => {
        calls += 1;
        if (calls === 1) {
          return Promise.reject(new Error("adoption metrics unavailable"));
        }
        return new Promise((resolve) => {
          pending.resolve = resolve;
        });
      },
    });

    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(
      screen.getByText("Adoption dashboard metrics are unavailable"),
    ).toBeTruthy();
    expect((retry as HTMLButtonElement).disabled).toBe(false);
    expect(
      screen.queryAllByRole("button", { name: "Refresh all data now" }),
    ).toHaveLength(0);

    fireEvent.click(retry);

    await waitFor(() => {
      expect(
        screen.getByRole<HTMLButtonElement>("button", { name: "Retry" })
          .disabled,
      ).toBe(true);
    });
    expect(calls).toBe(2);

    pending.resolve?.(mockAdoptionDashboardMetrics);

    expect(
      await screen.findByRole("heading", { name: /450 registered users/u }),
    ).toBeTruthy();
    expect(
      screen.queryByText("Adoption dashboard metrics are unavailable"),
    ).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  // Verifies: WEB-OPS-35
  it("keeps exactly one Retry on the partial-load warning", () => {
    renderPage({
      failedSources: ["adoption"],
      lastSuccessfulRefresh: new Date(),
      metrics: [],
    });

    expect(
      screen.getAllByRole("button", { name: "Refresh all data now" }),
    ).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });
});
