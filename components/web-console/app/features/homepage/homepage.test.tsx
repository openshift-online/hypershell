import { CheckCircleIcon, UnknownIcon } from "@patternfly/react-icons";
import { render, screen, within } from "@testing-library/react";
import type { ReactElement } from "react";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { describe, expect, it, vi } from "vitest";

import { externalLinkUrls } from "@openshift-online/hypershell-gateway-management-ui";
import { chartStatusColor } from "@openshift-online/hypershell-gateway-management-ui/status";
import type * as OperationalDashboardUi from "@openshift-online/hypershell-operational-dashboard-ui";

import type {
  HomepagePlatformOverview,
  HomepageSummary,
} from "../../adapters/api/homepage";
import { englishMessages } from "../../i18n/catalog";
import {
  homepageAnnouncementExample,
  type HomepageAnnouncement,
} from "./announcement";
import { HomepagePageSurface } from "./homepage";

vi.mock("./use-homepage", () => ({
  useHomepagePlatformOverview: vi.fn(),
  useHomepageSummary: vi.fn(),
  useQuickCreateGateway: vi.fn(),
}));

vi.mock("../shell/use-session", () => ({
  useSession: vi.fn(),
}));

const statusDonutChartProps = vi.hoisted(
  () => [] as OperationalDashboardUi.StatusDonutChartProps[],
);

// Pass-through spy: the real shared chart renders, and the test reads the
// props the homepage gives it (WEB-HOME-07.05).
vi.mock(
  "@openshift-online/hypershell-operational-dashboard-ui",
  async (importOriginal) => {
    const actual = await importOriginal<typeof OperationalDashboardUi>();
    function SpyStatusDonutChart(
      props: OperationalDashboardUi.StatusDonutChartProps,
    ) {
      statusDonutChartProps.push(props);
      return <actual.StatusDonutChart {...props} />;
    }
    return { ...actual, StatusDonutChart: SpyStatusDonutChart };
  },
);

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
        gatewayId: "gateway-17",
        name: "research-gateway",
        reason: "Connection health is degraded",
        status: "Degraded",
      },
    ],
    attentionCount: 1,
    healthy: 4,
    total: 5,
  },
};

const overview: HomepagePlatformOverview = {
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

function renderSurface({
  announcement,
  isAdmin = true,
  platformOverview = overview,
  platformOverviewIsLoading = false,
  sessionIsLoading = false,
  summaryIsLoading = false,
  summaryValue = summary,
  quickCreatePlacement = summary.quickCreate,
  quickCreateOpen = false,
  quickCreateUnavailable = false,
}: {
  announcement?: HomepageAnnouncement | null;
  isAdmin?: boolean;
  platformOverview?: HomepagePlatformOverview;
  platformOverviewIsLoading?: boolean;
  sessionIsLoading?: boolean;
  summaryValue?: HomepageSummary;
  summaryIsLoading?: boolean;
  quickCreatePlacement?: HomepageSummary["quickCreate"];
  quickCreateOpen?: boolean;
  quickCreateUnavailable?: boolean;
} = {}) {
  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <MemoryRouter>
        <HomepagePageSurface
          announcement={announcement}
          isAdmin={isAdmin}
          onRetryPlatformOverview={() => undefined}
          onRetrySummary={() => undefined}
          platformOverview={platformOverview}
          platformOverviewIsLoading={platformOverviewIsLoading}
          platformOverviewIsRetrying={false}
          quickCreatePlacement={
            quickCreateUnavailable ? undefined : quickCreatePlacement
          }
          quickCreate={() => undefined}
          quickCreateError={false}
          quickCreateIsPending={false}
          quickCreateOpen={quickCreateOpen}
          sessionIsLoading={sessionIsLoading}
          setQuickCreateOpen={() => undefined}
          summary={summaryValue}
          summaryIsLoading={summaryIsLoading}
          summaryIsRetrying={false}
        />
      </MemoryRouter>
    </IntlProvider>,
  );
}

/** The SVG path of a PatternFly icon, to tell status icons apart. */
function iconPath(icon: ReactElement): string | null | undefined {
  const { container, unmount } = render(icon);
  const path = container.querySelector("path")?.getAttribute("d");
  unmount();
  return path;
}

function attentionEntry(name: string): HTMLElement {
  const entry = screen.getByRole("link", { name }).closest("li");
  if (!(entry instanceof HTMLElement)) {
    throw new Error(`No attention entry for ${name}`);
  }
  return entry;
}

function statusIconClass(element: HTMLElement): string | null | undefined {
  return element.querySelector(".pf-v6-c-icon__content")?.getAttribute("class");
}

type GatewayHealthTone = "danger" | "success" | "unknown" | "warning";

const STATUS_TONE_CLASSES = ["pf-m-danger", "pf-m-success", "pf-m-warning"];

function gatewayHealthCard(): HTMLElement {
  const card = screen
    .getByRole("heading", { level: 2, name: "Gateway health" })
    .closest(".pf-v6-c-card");
  if (!(card instanceof HTMLElement)) {
    throw new Error("No Gateway health card");
  }
  return card;
}

/** WEB-HOME-06: the header icon, alert, and progress bar share one tone. */
function expectGatewayHealthTone(tone: GatewayHealthTone) {
  const card = gatewayHealthCard();
  const header = card.querySelector(".pf-v6-c-card__header");
  const alert = card.querySelector(".pf-v6-c-alert");
  const progress = card.querySelector(".pf-v6-c-progress");
  if (
    !(header instanceof HTMLElement) ||
    !(alert instanceof HTMLElement) ||
    !(progress instanceof HTMLElement)
  ) {
    throw new Error("The Gateway health header, alert, and progress render");
  }
  expect(header.querySelector("svg")?.getAttribute("aria-hidden")).toBe("true");

  const headerIcon = statusIconClass(header) ?? "";
  const alertClass = alert.getAttribute("class") ?? "";
  const progressClass = progress.getAttribute("class") ?? "";
  if (tone === "unknown") {
    expect(header.querySelector("path")?.getAttribute("d")).toBe(
      iconPath(<UnknownIcon />),
    );
    expect(alertClass).toContain("pf-m-custom");
    expect(alert.textContent).toContain("Unknown status alert:");
    expect(alert.textContent).not.toContain("Custom alert:");
    expect(
      alert.querySelector(".pf-v6-c-alert__icon path")?.getAttribute("d"),
    ).toBe(iconPath(<UnknownIcon />));
    for (const toneClass of STATUS_TONE_CLASSES) {
      expect(headerIcon).not.toContain(toneClass);
      expect(alertClass).not.toContain(toneClass);
      expect(progressClass).not.toContain(toneClass);
    }
    return;
  }
  expect(headerIcon).toContain(`pf-m-${tone}`);
  expect(alertClass).toContain(`pf-m-${tone}`);
  expect(progressClass).toContain(`pf-m-${tone}`);
}

function attentionGateway(status: string, index: number) {
  return {
    gatewayId: `gateway-${String(index)}`,
    name: `${status.toLowerCase()}-gateway-${String(index)}`,
    reason: `Gateway is ${status.toLowerCase()}`,
    status,
  };
}

function expectPageHeader(container: HTMLElement) {
  const headings = screen.getAllByRole("heading", { level: 1 });
  expect(headings).toHaveLength(1);
  expect(headings[0]?.textContent).toBe("HyperShell homepage");
  expect(container.querySelectorAll("h1")).toHaveLength(1);

  const header = container.querySelector("[data-page-region='header']");
  const body = container.querySelector("[data-page-region='body']");
  if (!(header instanceof HTMLElement) || !(body instanceof HTMLElement)) {
    throw new Error("The homepage header and body sections must render");
  }
  expect(header.contains(headings[0] ?? null)).toBe(true);
  expect(
    within(header).getByText(
      "Gateway health, quick gateway creation, dashboards, support, and learning resources.",
    ),
  ).toBeTruthy();
  expect(
    header.compareDocumentPosition(body) & Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
  expect(body.getAttribute("class")).toContain("pf-m-secondary");
  expect(body.getAttribute("style")).toBeNull();
}

describe("HomepagePageSurface", () => {
  // Verifies: WEB-HOME-03.03
  it("starts with a page header that owns the only h1", () => {
    const { container } = renderSurface();

    expectPageHeader(container);
  });

  // Verifies: WEB-HOME-03.03
  it("keeps the page header while the homepage data loads", () => {
    const { container } = renderSurface({
      platformOverviewIsLoading: true,
      sessionIsLoading: true,
      summaryIsLoading: true,
    });

    expectPageHeader(container);
  });

  // Verifies: WEB-HOME-03.03
  it("keeps the page header when the homepage data is unavailable", () => {
    const { container } = renderSurface({
      platformOverview: {
        clusters: { available: false },
        gatewayStatuses: { available: false },
        sandboxStatuses: { available: false },
      },
      summaryValue: { gatewayHealth: { available: false } },
    });

    expectPageHeader(container);
  });

  // Verifies: WEB-HOME-03.03
  it("renders each card title as an h2 under the page h1", () => {
    renderSurface();

    for (const name of [
      "Gateway health",
      "Platform overview",
      "Learn and explore",
    ]) {
      expect(screen.getByRole("heading", { level: 2, name })).toBeTruthy();
    }
    for (const name of [
      "Gateways",
      "Active sandboxes",
      "Cluster availability",
    ]) {
      expect(screen.getByRole("heading", { level: 3, name })).toBeTruthy();
    }
  });

  // Verifies: WEB-HOME-03.03
  it("renders the Your dashboard card title as an h2", () => {
    renderSurface({ isAdmin: false, platformOverview: undefined });

    expect(
      screen.getByRole("heading", { level: 2, name: "Your dashboard" }),
    ).toBeTruthy();
  });

  it("renders a configured homepage announcement", () => {
    renderSurface({ announcement: homepageAnnouncementExample });

    expect(screen.getByText("Scheduled downtime")).toBeTruthy();
    expect(
      screen.getByText(
        "HyperShell will be unavailable on Oct 24 from 02:00 to 03:00 CT during a platform upgrade.",
      ),
    ).toBeTruthy();
  });

  it("hides the homepage announcement by default", () => {
    renderSurface();

    expect(screen.queryByText("Scheduled downtime")).toBeNull();
  });

  it("renders API-backed summary and platform values", () => {
    renderSurface();

    expect(screen.getByText("research-gateway")).toBeTruthy();
    expect(screen.getByText("Connection health is degraded")).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "research-gateway" })
        .getAttribute("href"),
    ).toBe("/gateways/gateway-17?attention=gateway-health");
    expect(
      screen.getByText("Talk to the team in #forum-hypershell"),
    ).toBeTruthy();
    expect(screen.getByText("Cluster heartbeat is stale")).toBeTruthy();
    expect(screen.getByText("42")).toBeTruthy();
    expect(screen.getByText("128")).toBeTruthy();
  });

  it("renders the non-administrator dashboard card", () => {
    renderSurface({ isAdmin: false, platformOverview: undefined });

    expect(screen.getByText("Your dashboard")).toBeTruthy();
    expect(screen.queryByText("Platform overview")).toBeNull();
  });

  it("hides Quick Create when no placement is available", () => {
    renderSurface({ quickCreateUnavailable: true });

    expect(screen.queryByText("Quick create")).toBeNull();
    expect(screen.getByText("Create a gateway")).toBeTruthy();
  });

  it("describes the Kind Quick Create placement", () => {
    renderSurface({
      quickCreateOpen: true,
      quickCreatePlacement: { placement: { selector: ["provider/kind"] } },
    });

    expect(
      screen.getByText(
        "Quick create makes a gateway on the local Kind cluster with a generated name. You can rename it after it starts.",
      ),
    ).toBeTruthy();
  });

  it("keeps the role card neutral while the session loads", () => {
    renderSurface({ sessionIsLoading: true });

    expect(screen.getByText("Dashboard")).toBeTruthy();
    expect(screen.queryByText("Your dashboard")).toBeNull();
    expect(screen.queryByText("Platform overview")).toBeNull();
  });

  it("isolates a failed platform source", () => {
    renderSurface({
      platformOverview: {
        clusters: overview.clusters,
        gatewayStatuses: overview.gatewayStatuses,
        sandboxStatuses: { available: false },
      },
    });

    expect(screen.getByText("42")).toBeTruthy();
    expect(
      screen.getAllByText("Platform overview is unavailable").length,
    ).toBeGreaterThan(0);
  });

  it("omits zero-value statuses and legends for empty donuts", () => {
    const { container } = renderSurface({
      platformOverview: {
        ...overview,
        gatewayStatuses: {
          available: true,
          counts: { Pending: 0, Provisioning: 0, Running: 0 },
          total: 0,
        },
        sandboxStatuses: {
          available: true,
          counts: { active: 0, expiring: 0 },
          total: 0,
        },
      },
    });

    expect(screen.queryByText("Pending: 0")).toBeNull();
    expect(screen.queryByText("Provisioning: 0")).toBeNull();
    expect(screen.queryByText("Running: 0")).toBeNull();
    expect(screen.queryByText("Active: 0")).toBeNull();
    expect(screen.queryByText("Expiring soon: 0")).toBeNull();
    expect(screen.getByText("0 gateways")).toBeTruthy();
    expect(screen.getByText("0 active sandboxes")).toBeTruthy();
    expect(
      container.querySelector(".hypershell-dashboard-status-donut-chart"),
    ).toBeNull();
    expect(container.querySelector("svg[aria-labelledby]")).toBeNull();
  });

  // Verifies: WEB-HOME-07.05
  it("draws both donuts with the shared chart and status colors", () => {
    statusDonutChartProps.length = 0;
    renderSurface({
      platformOverview: {
        ...overview,
        gatewayStatuses: {
          available: true,
          counts: { Degraded: 1, Failed: 2, Provisioning: 5, Running: 35 },
          total: 43,
        },
      },
    });

    const [gateways, sandboxes] = statusDonutChartProps.slice(-2);
    if (gateways === undefined || sandboxes === undefined) {
      throw new Error("Both donuts render through StatusDonutChart");
    }
    expect(gateways.size).toBe("compact");
    expect(gateways.ariaTitle).toBe("Gateways");
    expect(gateways.ariaDesc).toBe("Gateway count by status");
    expect(gateways.title).toBe("43");
    expect(gateways.colorScale).toEqual([
      chartStatusColor("warning"),
      chartStatusColor("danger"),
      chartStatusColor("pending"),
      chartStatusColor("success"),
    ]);
    expect(sandboxes.size).toBe("compact");
    expect(sandboxes.ariaTitle).toBe("Active sandboxes");
    expect(sandboxes.ariaDesc).toBe("Active sandbox count by status");
    expect(sandboxes.title).toBe("128");
    expect(sandboxes.colorScale).toEqual([
      chartStatusColor("success"),
      chartStatusColor("warning"),
      chartStatusColor("pending"),
      chartStatusColor("danger"),
    ]);
    for (const color of [...gateways.colorScale, ...sandboxes.colorScale]) {
      expect(color).not.toMatch(/#[0-9a-f]{3,8}/i);
    }
  });

  // Verifies: WEB-HOME-07.01, WEB-HOME-07.06
  it("keeps each donut legend consistent with its center total", () => {
    statusDonutChartProps.length = 0;
    renderSurface();

    const [gateways, sandboxes] = statusDonutChartProps.slice(-2);
    if (gateways === undefined || sandboxes === undefined) {
      throw new Error("Both donuts render through StatusDonutChart");
    }
    expect(gateways.legendData).toEqual([
      { name: "Failed: 2" },
      { name: "Provisioning: 5" },
      { name: "Running: 35" },
    ]);
    expect(sandboxes.title).toBe("128");
    expect(sandboxes.legendData).toEqual([
      { name: "Active: 112" },
      { name: "Expiring soon: 9" },
      { name: "Idle: 5" },
      { name: "Orphaned: 2" },
    ]);
    for (const chart of [gateways, sandboxes]) {
      const legendSum = chart.data.reduce((sum, datum) => sum + datum.y, 0);
      expect(String(legendSum)).toBe(chart.title);
    }
  });

  // Verifies: WEB-HOME-07.06
  it("draws the active segment as the remainder of the active total", () => {
    statusDonutChartProps.length = 0;
    renderSurface({
      platformOverview: {
        ...overview,
        sandboxStatuses: {
          available: true,
          counts: { active: 20, expiring: 3, idle: 1 },
          total: 20,
        },
      },
    });

    const sandboxes = statusDonutChartProps.at(-1);
    if (sandboxes === undefined) {
      throw new Error("The sandbox donut renders through StatusDonutChart");
    }
    expect(sandboxes.title).toBe("20");
    expect(sandboxes.data).toEqual([
      { x: "Active", y: 16 },
      { x: "Expiring soon", y: 3 },
      { x: "Idle", y: 1 },
    ]);
    expect(sandboxes.legendData).toEqual([
      { name: "Active: 16" },
      { name: "Expiring soon: 3" },
      { name: "Idle: 1" },
    ]);
  });

  // Verifies: WEB-HOME-06.05
  it("shows attention statuses with the shared status treatment", () => {
    const { container } = renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [
            {
              gatewayId: "gateway-1",
              name: "degraded-gateway",
              reason: "Connection health is degraded",
              status: "Degraded",
            },
            {
              gatewayId: "gateway-2",
              name: "failed-gateway",
              reason: "Provisioning failed",
              status: "Failed",
            },
            {
              gatewayId: "gateway-3",
              name: "initializing-gateway",
              reason: "Gateway is starting",
              status: "Initializing",
            },
          ],
          attentionCount: 3,
          healthy: 2,
          total: 5,
        },
      },
    });

    const degraded = attentionEntry("degraded-gateway");
    expect(statusIconClass(degraded)).toContain("pf-m-warning");
    expect(within(degraded).getByText("Attention required")).toBeTruthy();
    expect(within(degraded).queryByText("Degraded")).toBeNull();

    const failed = attentionEntry("failed-gateway");
    expect(statusIconClass(failed)).toContain("pf-m-danger");
    expect(within(failed).getByText("Attention required")).toBeTruthy();
    expect(within(failed).queryByText("Failed")).toBeNull();

    const initializing = attentionEntry("initializing-gateway");
    const initializingIcon = statusIconClass(initializing);
    expect(initializingIcon).not.toContain("pf-m-success");
    expect(initializingIcon).not.toContain("pf-m-warning");
    expect(initializingIcon).not.toContain("pf-m-danger");
    const initializingPath = initializing
      .querySelector("path")
      ?.getAttribute("d");
    expect(initializingPath).toBe(iconPath(<UnknownIcon />));
    expect(initializingPath).not.toBe(iconPath(<CheckCircleIcon />));
    expect(within(initializing).getAllByText("Initializing")).toHaveLength(1);

    for (const entry of [degraded, failed, initializing]) {
      expect(entry.querySelector("[title]")).toBeNull();
    }
    expect(container.querySelector("li [title]")).toBeNull();
  });

  // Verifies: WEB-HOME-08.02
  it("marks an unhealthy cluster unavailable whatever its API status", () => {
    renderSurface({
      platformOverview: {
        ...overview,
        clusters: {
          healthy: 5,
          total: 6,
          unhealthyClusters: [
            {
              name: "production-central",
              reason: "Cluster heartbeat is stale",
              status: "Ready",
            },
          ],
        },
      },
    });

    const cluster = screen
      .getByText("production-central")
      .closest(".pf-v6-l-stack__item");
    if (!(cluster instanceof HTMLElement)) {
      throw new Error("No unhealthy cluster entry");
    }
    expect(statusIconClass(cluster)).toContain("pf-m-warning");
    expect(cluster.querySelector(".pf-m-success")).toBeNull();
    expect(within(cluster).getByText("Unavailable")).toBeTruthy();
    expect(
      within(cluster).getByText("Cluster heartbeat is stale"),
    ).toBeTruthy();
    expect(within(cluster).queryByText("Ready")).toBeNull();
    expect(cluster.querySelector("[title]")).toBeNull();
  });

  it("links gateway needs attention to the gateway context", () => {
    renderSurface();

    expect(
      screen
        .getByRole("link", { name: "research-gateway" })
        .getAttribute("href"),
    ).toBe("/gateways/gateway-17?attention=gateway-health");
  });

  it("shows the support link when summary data is unavailable", () => {
    renderSurface({
      summaryValue: { gatewayHealth: { available: false } },
    });

    expect(screen.getByText("Gateway status is unavailable")).toBeTruthy();
    expect(
      screen.getByText("Talk to the team in #forum-hypershell"),
    ).toBeTruthy();
    expect(
      screen.getByRole("link", { name: "Open in Slack" }).getAttribute("href"),
    ).toBe(externalLinkUrls.supportSlackChannel);
  });

  it("renders a healthy gateway summary", () => {
    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [],
          attentionCount: 0,
          healthy: 3,
          total: 3,
        },
      },
    });

    expect(screen.getByText("All 3 gateways are healthy")).toBeTruthy();
  });

  it("uses singular and empty-state gateway health messages", () => {
    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [],
          attentionCount: 0,
          healthy: 1,
          total: 1,
        },
      },
    });

    expect(screen.getByText("1 gateway is healthy")).toBeTruthy();

    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [],
          attentionCount: 0,
          healthy: 0,
          total: 0,
        },
      },
    });

    expect(screen.getByText("No gateways yet")).toBeTruthy();
  });

  it("renders a stable gateway-summary loading state", () => {
    renderSurface({ summaryIsLoading: true });

    expect(screen.getByLabelText("Loading gateway health")).toBeTruthy();
    const header = gatewayHealthCard().querySelector(".pf-v6-c-card__header");
    expect(header?.querySelector("path")?.getAttribute("d")).toBe(
      iconPath(<UnknownIcon />),
    );
  });

  // Verifies: WEB-HOME-06.02
  it("uses the success tone when all gateways are healthy", () => {
    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [],
          attentionCount: 0,
          healthy: 5,
          total: 5,
        },
      },
    });

    expect(screen.getByText("All 5 gateways are healthy")).toBeTruthy();
    expectGatewayHealthTone("success");
    expect(gatewayHealthCard().querySelector("li")).toBeNull();
  });

  // Verifies: WEB-HOME-06.03
  it("shows the unknown header icon when the summary is unavailable", () => {
    renderSurface({
      summaryValue: { gatewayHealth: { available: false } },
    });

    const header = gatewayHealthCard().querySelector(".pf-v6-c-card__header");
    expect(header?.querySelector("path")?.getAttribute("d")).toBe(
      iconPath(<UnknownIcon />),
    );
  });

  // Verifies: WEB-HOME-06.06
  it("uses the warning tone for degraded-only attention", () => {
    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [
            attentionGateway("Degraded", 1),
            attentionGateway("Degraded", 2),
          ],
          attentionCount: 2,
          healthy: 3,
          total: 5,
        },
      },
    });

    expect(screen.getByText("2 gateways need attention")).toBeTruthy();
    expectGatewayHealthTone("warning");
  });

  // Verifies: WEB-HOME-06.07
  it("lets a failed gateway take precedence over a degraded one", () => {
    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [
            attentionGateway("Degraded", 1),
            attentionGateway("Failed", 2),
          ],
          attentionCount: 2,
          healthy: 3,
          total: 5,
        },
      },
    });

    expectGatewayHealthTone("danger");
  });

  // Verifies: WEB-HOME-06.08
  it("uses the unknown tone for fewer healthy gateways and no entries", () => {
    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [],
          attentionCount: 0,
          healthy: 3,
          total: 5,
        },
      },
    });

    expect(screen.getByText("3 of 5 gateways are healthy")).toBeTruthy();
    expect(screen.queryByText(/All .* gateways are healthy/)).toBeNull();
    expectGatewayHealthTone("unknown");
  });

  // Verifies: WEB-HOME-06.09
  it("uses the unknown tone for in-progress or unrecognized attention", () => {
    renderSurface({
      summaryValue: {
        gatewayHealth: {
          attention: [
            attentionGateway("Provisioning", 1),
            attentionGateway("Initializing", 2),
          ],
          attentionCount: 2,
          healthy: 3,
          total: 5,
        },
      },
    });

    expect(screen.getByText("2 gateways need attention")).toBeTruthy();
    expectGatewayHealthTone("unknown");
  });
});
