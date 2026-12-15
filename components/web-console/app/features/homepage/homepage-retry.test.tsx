import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type * as HomepageAdapterModule from "../../adapters/api/homepage";
import { englishMessages } from "../../i18n/catalog";
import { HomepagePage } from "./homepage";

/*
 * Retry on the homepage unavailable states (WEB-HOME-10) with the real query
 * hooks and the real homepage adapter. Only `fetch` and the session are
 * replaced, so each assertion about a request names the BFF route.
 */
const { fetchMock, sessionMock } = vi.hoisted(() => ({
  fetchMock: vi.fn<typeof globalThis.fetch>(),
  sessionMock: vi.fn(),
}));

vi.mock("../../adapters/api/homepage", async (importOriginal) => {
  const original = await importOriginal<typeof HomepageAdapterModule>();
  return {
    ...original,
    createHomepageAdapter: () => original.createHomepageAdapter(fetchMock),
  };
});

vi.mock("../../adapters/security/browser-random", () => ({
  createBrowserRandomSource: () => ({
    nextHex: (digits: number) => "0".repeat(digits),
    nextInt: () => 0,
  }),
}));

vi.mock("../../composition/gateway-composition", () => ({
  gatewayOperations: {
    listGateways: vi.fn(),
    provisionGateway: vi.fn(),
  },
}));

vi.mock("../shell/use-session", () => ({
  useSession: sessionMock,
}));

const summaryPath = "/api/homepage/summary";
const platformOverviewPath = "/api/homepage/platform-overview";

const summary: HomepageAdapterModule.HomepageSummary = {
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

const overview: HomepageAdapterModule.HomepagePlatformOverview = {
  clusters: { healthy: 6, total: 6, unhealthyClusters: [] },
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

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    headers: { "content-type": "application/json" },
    status: 200,
  });
}

function unavailableResponse(): Response {
  return new Response(null, { status: 503 });
}

interface Deferred {
  promise: Promise<Response>;
  resolve: (response: Response) => void;
}

function deferredResponse(): Deferred {
  let resolve: (response: Response) => void = () => undefined;
  const promise = new Promise<Response>((settle) => {
    resolve = settle;
  });
  return { promise, resolve };
}

/** Answers each BFF route with its queued responses, in order. */
function serve(responses: Record<string, Promise<Response>[]>) {
  const queues = new Map(Object.entries(responses));
  fetchMock.mockImplementation((input) => {
    const path = typeof input === "string" ? input : "";
    const next = queues.get(path)?.shift();
    return next ?? Promise.reject(new Error(`Unexpected request ${path}`));
  });
}

function requestsTo(path: string): number {
  return fetchMock.mock.calls.filter(([input]) => input === path).length;
}

function signInWith(roles: string[]) {
  sessionMock.mockReturnValue({
    data: { authenticated: true, roles },
    isPending: false,
    isSuccess: true,
  });
}

function renderHomepage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <HomepagePage />
        </MemoryRouter>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("homepage unavailable states", () => {
  // Verifies: WEB-HOME-10.02
  it("refetches the summary from the Gateway health Retry", async () => {
    signInWith([]);
    const retry = deferredResponse();
    serve({
      [summaryPath]: [Promise.resolve(unavailableResponse()), retry.promise],
    });
    renderHomepage();

    expect(
      await screen.findByText("Gateway status is unavailable"),
    ).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: "Retry" }).hasAttribute("disabled"),
      ).toBe(true);
    });
    expect(requestsTo(summaryPath)).toBe(2);

    retry.resolve(jsonResponse(summary));

    expect(
      await screen.findByRole("link", { name: "research-gateway" }),
    ).toBeTruthy();
    expect(screen.queryByText("Gateway status is unavailable")).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  // Verifies: WEB-HOME-10.01, WEB-HOME-10.03
  it("refetches the platform overview once from any of its Retry actions", async () => {
    signInWith(["platform:admin"]);
    const retry = deferredResponse();
    serve({
      [platformOverviewPath]: [
        Promise.resolve(unavailableResponse()),
        retry.promise,
      ],
      [summaryPath]: [Promise.resolve(jsonResponse(summary))],
    });
    renderHomepage();

    expect(
      await screen.findByRole("link", { name: "research-gateway" }),
    ).toBeTruthy();
    await waitFor(() => {
      expect(screen.getAllByRole("button", { name: "Retry" })).toHaveLength(3);
    });
    expect(
      screen.getAllByText("Platform overview is unavailable"),
    ).toHaveLength(3);
    expect(screen.queryByText(/refresh the page/iu)).toBeNull();

    const [firstRetry] = screen.getAllByRole("button", { name: "Retry" });
    if (firstRetry === undefined) {
      throw new Error("Expected a platform overview Retry action");
    }
    await userEvent.click(firstRetry);

    await waitFor(() => {
      const retryActions = screen.getAllByRole("button", { name: "Retry" });
      expect(
        retryActions.filter((button) => button.hasAttribute("disabled")),
      ).toHaveLength(3);
    });
    expect(requestsTo(platformOverviewPath)).toBe(2);
    expect(requestsTo(summaryPath)).toBe(1);

    retry.resolve(jsonResponse(overview));

    expect(await screen.findByText("42")).toBeTruthy();
    expect(screen.getByText("128")).toBeTruthy();
    expect(screen.queryByText("Platform overview is unavailable")).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(requestsTo(platformOverviewPath)).toBe(2);
  });

  // Verifies: WEB-HOME-10.04
  it("shows no platform overview Retry to a user without platform:admin", async () => {
    signInWith(["gateway:creator"]);
    serve({ [summaryPath]: [Promise.resolve(jsonResponse(summary))] });
    renderHomepage();

    expect(
      await screen.findByRole("link", { name: "research-gateway" }),
    ).toBeTruthy();
    expect(screen.getByText("Your dashboard")).toBeTruthy();
    expect(screen.queryByText("Platform overview")).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(requestsTo(platformOverviewPath)).toBe(0);
  });
});
