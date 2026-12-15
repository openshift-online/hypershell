import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  highVolumeGatewayCount,
  highVolumeGatewayId,
} from "../features/platform-policies/fixtures/platform-policy-fixtures";
import { englishMessages } from "../i18n/catalog";
import PlatformPoliciesRoute from "./admin-platform-policies";
import PlatformPolicyRoute from "./admin-platform-policy";

/*
 * High-volume fixture (WEB-PADM-12, UIS-PERF-02): a `target: all` policy on
 * 500 live gateways. The real adapter and operations run against a recording
 * transport so the tests assert cold-load request count, rows transferred, and
 * the longest request URL.
 */

type TransportFactory = (correlationId: string) => {
  request: (method: string, path: string) => Promise<unknown>;
};

const { requests, transportFactory } = vi.hoisted(() => {
  const recorded: { path: string; rows: number }[] = [];
  const current: TransportFactory = () => ({
    request: () => Promise.resolve<unknown>(undefined),
  });
  return { requests: recorded, transportFactory: { current } };
});

vi.mock("../composition/platform-policy-composition", async () => {
  const { createPlatformPolicyOperations } =
    await import("../application/platform-policies/platform-policy-operations");
  const { createPlatformPolicyControlPlaneAdapter } =
    await import("../adapters/api/platform-policies");
  return {
    platformPolicyOperations: createPlatformPolicyOperations({
      controlPlane: createPlatformPolicyControlPlaneAdapter((correlationId) =>
        transportFactory.current(correlationId),
      ),
      probes: { publish: () => undefined },
      runtime: {
        createCorrelationId: () => "correlation-1",
        createTraceId: () => "0123456789abcdef0123456789abcdef",
        now: () => "2026-12-01T00:00:00.000Z",
      },
    }),
  };
});
vi.mock("../composition/session-composition", () => ({
  sessionGateway: {
    getSession: () =>
      Promise.resolve({ authEnabled: true, authenticated: true, roles: [] }),
  },
}));

const policyPath = "/api/hypershell/ext/platform_gateway_policies";

const gateways = Array.from({ length: highVolumeGatewayCount }, (_, index) => ({
  condition: index % 50 === 0 ? "Pending" : "Applied",
  effective_mode: "audit",
  gateway_id: highVolumeGatewayId(index),
  gateway_name: `gateway-${highVolumeGatewayId(index)}`,
  would_reject_24h: index % 7,
}));

const apiPolicy = {
  built_in: false,
  cedar: "forbid (principal, action, resource) when { context.gpuCount > 1 };",
  effective_mode: "audit",
  enforcement_mode: "audit",
  id: "policy-all",
  name: "fleet-wide",
  rendered: [],
  status: {
    findings_last_24h: { would_add_defaults: 900, would_reject: 250 },
    rollout: { applied: 490, pending: 10, total: 500, unsupported: 0 },
  },
  target: { all: true, exclude: [] },
  user_message: "Use one GPU.",
};

const impact = {
  affected_gateways: 37,
  gateways: 500,
  pending_gateways: 10,
  top_gateways: gateways.slice(0, 10).map((gateway) => ({
    condition: gateway.condition,
    gateway_id: gateway.gateway_id,
    would_reject_24h: 6,
  })),
  unsupported_gateways: 0,
  would_add_defaults_24h: 900,
  would_reject_24h: 250,
};

function respond(path: string): { body: unknown; rows: number } {
  const url = new URL(path, "https://console.example");
  if (url.pathname === policyPath) {
    return { body: { items: [apiPolicy], total: 1 }, rows: 1 };
  }
  if (url.pathname.endsWith("/enforcement_impact")) {
    return { body: impact, rows: impact.top_gateways.length };
  }
  if (url.pathname === "/api/hypershell/ext/platform_policy_settings") {
    return {
      body: { defaults: {}, mode: "audit", schema_version: "v1" },
      rows: 1,
    };
  }
  if (url.pathname === `${policyPath}/policy-all`) {
    return { body: apiPolicy, rows: 1 };
  }
  if (url.pathname === `${policyPath}/policy-all/gateways`) {
    const page = Number(url.searchParams.get("page"));
    const size = Number(url.searchParams.get("size"));
    const items = gateways.slice((page - 1) * size, page * size);
    return {
      body: { items, kind: "List", page, size, total: gateways.length },
      rows: items.length,
    };
  }
  if (url.pathname === `${policyPath}/policy-all/findings`) {
    const size = Number(url.searchParams.get("size"));
    const items = Array.from({ length: size }, (_, index) => ({
      gateway_id: highVolumeGatewayId(index),
      gateway_name: `gateway-${highVolumeGatewayId(index)}`,
      id: `finding-${String(index)}`,
      occurred_at: "2026-12-01T00:00:00Z",
      operation: "CreateSandbox",
      outcome: "would_reject",
      principal_subject: "lin.chen",
      request_summary: { gpuCount: 2 },
    }));
    return { body: { items, page: 1, size, total: 5000 }, rows: items.length };
  }
  throw new Error(`unexpected request ${path}`);
}

function renderRoute(path: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      { element: <PlatformPoliciesRoute />, path: "/admin/platform-policies" },
      {
        element: <PlatformPolicyRoute />,
        path: "/admin/platform-policies/:policyId",
      },
    ],
    { initialEntries: [path] },
  );
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </IntlProvider>,
  );
  return router;
}

function expectBoundedUrls() {
  const longest = Math.max(...requests.map(({ path }) => path.length));
  expect(longest).toBeLessThan(2048);
  for (const { path } of requests) {
    expect(path).not.toMatch(/\/api\/hypershell\/v1\/gateways/u);
  }
}

function requestsTo(fragment: string) {
  return requests.filter(({ path }) => path.includes(fragment));
}

beforeEach(() => {
  requests.length = 0;
  transportFactory.current = () => ({
    request: (_method, path) => {
      const { body, rows } = respond(path);
      requests.push({ path, rows });
      return Promise.resolve(body);
    },
  });
});

describe("platform policy admin on a 500-gateway fleet", () => {
  // Verifies: WEB-PADM-02.02, WEB-PADM-12, UIS-PERF-02.01, UIS-PERF-02.04
  it("loads the list cold without any gateway or rollout request", async () => {
    renderRoute("/admin/platform-policies");

    expect(
      await screen.findByText("Applied on 490 of 500 gateways"),
    ).toBeTruthy();
    expect(await screen.findByText("37 of 500")).toBeTruthy();
    // Declared cold-load bound: the access check (a settings read), the
    // settings read, the policy list page, and the global impact summary.
    await waitFor(() => {
      expect(requests).toHaveLength(4);
    });
    expect(requestsTo("/gateways")).toHaveLength(0);
    expect(requestsTo("/enforcement_impact")).toHaveLength(1);
    expect(requests.reduce((total, { rows }) => total + rows, 0)).toBeLessThan(
      20,
    );
    expectBoundedUrls();
  });

  // Verifies: WEB-PADM-03, WEB-PADM-12
  it("confirms global enforcement from the impact summary, not per-gateway rows", async () => {
    renderRoute("/admin/platform-policies");
    await userEvent.click(
      await screen.findByRole("button", { name: "Switch to Enforced" }),
    );
    const dialog = screen.getByRole("dialog");
    expect(
      await within(dialog).findByText(
        "Enforce every policy on all 500 gateways?",
      ),
    ).toBeTruthy();
    const table = within(dialog).getByRole("grid", {
      name: "Impact by gateway",
    });
    // At most 10 gateways, labelled by id where the summary omits the name.
    expect(within(table).getAllByRole("row")).toHaveLength(11);
    expect(within(table).getByText(highVolumeGatewayId(0))).toBeTruthy();
    expect(requestsTo("/gateways")).toHaveLength(0);
    expectBoundedUrls();
  });

  // Verifies: WEB-PADM-04.02, WEB-PADM-12, UIS-PERF-02.05
  it("pages, searches, and sorts the Gateways tab one server page at a time", async () => {
    const router = renderRoute(
      "/admin/platform-policies/policy-all?tab=gateways",
    );
    const table = await screen.findByRole("grid", {
      name: "Gateways this policy applies to",
    });
    expect(within(table).getAllByRole("row")).toHaveLength(21);
    expect(requestsTo("/gateways?")).toHaveLength(1);
    expect(requestsTo("/gateways?")[0]?.path).toContain("size=20");
    expect(requestsTo("/gateways?")[0]?.rows).toBe(20);
    // The pagination toggle splits "1 - 20 of 500" across elements.
    expect(document.body.textContent).toMatch(/of\s*500/u);

    const [nextPage] = screen.getAllByRole("button", {
      name: "Go to next page",
    });
    expect(nextPage).toBeDefined();
    await userEvent.click(nextPage as HTMLElement);
    await waitFor(() => {
      expect(requestsTo("/gateways?")).toHaveLength(2);
    });
    expect(requestsTo("/gateways?")[1]?.path).toContain("page=2");

    await userEvent.type(
      screen.getByRole("textbox", { name: "Search gateways by name or ID" }),
      "gw-04",
    );
    await waitFor(() => {
      expect(requestsTo("/gateways?")).toHaveLength(3);
    });
    expect(router.state.location.search).toBe(
      "?tab=gateways&gateways-search=gw-04",
    );
    expect(requestsTo("/gateways?")[2]?.path).toContain("search=");

    await userEvent.click(screen.getByRole("button", { name: "Gateway" }));
    await waitFor(() => {
      expect(requestsTo("/gateways?")).toHaveLength(4);
    });
    expect(requestsTo("/gateways?")[3]?.path).toContain(
      "orderBy=gateway_name+desc",
    );
    expectBoundedUrls();
  });

  // Verifies: WEB-PADM-04, WEB-PADM-12
  it("shows server-joined gateway names on the Audit findings tab", async () => {
    renderRoute("/admin/platform-policies/policy-all?tab=findings");
    const table = await screen.findByRole("grid", {
      name: "Audit findings for this policy",
    });
    expect(
      within(table).getByText(`gateway-${highVolumeGatewayId(0)}`),
    ).toBeTruthy();
    expect(requestsTo("/findings?")).toHaveLength(1);
    expect(requestsTo("/findings?")[0]?.rows).toBe(20);
    // The gateway filter typeahead reads one page of 10 matches at most.
    for (const { path } of requestsTo("/gateways?")) {
      expect(path).toContain("size=10");
    }
    expectBoundedUrls();
  });
});
