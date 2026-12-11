import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { englishMessages } from "../i18n/catalog";
import RepositoriesRoute from "./repositories";

/*
 * High-volume fixture (WEB-REPO-11, UIS-PERF-02): 500 registrations. The real
 * adapter and operations run against a recording transport so the test
 * asserts the cold-load request count, the rows transferred, and the longest
 * request URL.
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

vi.mock("../composition/repository-registration-composition", async () => {
  const { createRepositoryRegistrationOperations } =
    await import("../application/repository-registrations/repository-registration-operations");
  const { createRepositoryRegistrationControlPlaneAdapter } =
    await import("../adapters/api/repository-registrations");
  return {
    repositoryRegistrationOperations: createRepositoryRegistrationOperations({
      controlPlane: createRepositoryRegistrationControlPlaneAdapter(
        (correlationId) => transportFactory.current(correlationId),
      ),
      probes: { publish: () => undefined },
      runtime: {
        createCorrelationId: () => "correlation-1",
        createTraceId: () => "0123456789abcdef0123456789abcdef",
        now: () => "2026-12-11T00:00:00.000Z",
      },
    }),
  };
});
vi.mock("../composition/session-composition", () => ({
  sessionGateway: {
    getSession: () =>
      Promise.resolve({
        authEnabled: true,
        authenticated: true,
        roles: ["gateway:creator"],
        user: { preferredUsername: "srivera" },
      }),
  },
}));

const repositoriesPath = "/api/hypershell/ext/repositories";

const registrations = Array.from({ length: 500 }, (_, index) => {
  const number = String(500 - index).padStart(3, "0");
  return {
    challenge_id: `hsreg-${number}`,
    created_at: new Date(
      Date.UTC(2026, 10, 1) + (500 - index) * 60_000,
    ).toISOString(),
    enforce_would_block: ["repository_not_verified"],
    forge_full_name: `acme/service-${number}`,
    id: `r-${number}`,
    instance_url: "https://api.hyp0.infra.hypershell.app",
    kind: "Repository",
    name: `service-${number}`,
    owners: [],
    provider: "github",
    registrant: "srivera",
    url: `https://github.com/acme/service-${number}`,
    verification_mode: "enforce",
    verification_reason: "AwaitingProof",
    verification_state: "Pending",
  };
});

function respond(path: string): { body: unknown; rows: number } {
  const url = new URL(path, "https://console.example");
  if (url.pathname !== repositoriesPath) {
    throw new Error(`unexpected request ${path}`);
  }
  const page = Number(url.searchParams.get("page"));
  const size = Number(url.searchParams.get("size"));
  const items = registrations.slice((page - 1) * size, page * size);
  return {
    body: { items, kind: "RepositoryList", page, size, total: 500 },
    rows: items.length,
  };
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

function renderRoute(initialEntry: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [{ element: <RepositoriesRoute />, path: "/repositories" }],
    { initialEntries: [initialEntry] },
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

describe("repository registrations with 500 registrations", () => {
  // Verifies: WEB-REPO-11.01, UIS-PERF-02.01
  it("cold-loads one bounded page", async () => {
    renderRoute("/repositories");

    expect(
      await screen.findByRole("link", { name: "service-500" }),
    ).toBeTruthy();
    expect(requests).toHaveLength(1);
    const [request] = requests;
    expect(request?.path).toContain("size=20");
    expect(request?.rows).toBeLessThanOrEqual(20);
    expect(request?.path.length).toBeLessThan(2048);
    expect(request?.path).not.toContain("challenge");
  });

  // Verifies: WEB-REPO-02, WEB-REPO-02.01
  it("replaces invalid URL state with the defaults", async () => {
    const router = renderRoute(
      "/repositories?state=Approved&size=7&sort=challenge",
    );

    expect(
      await screen.findByRole("link", { name: "service-500" }),
    ).toBeTruthy();
    await waitFor(() => {
      expect(router.state.location.search).toBe("");
    });
    expect(requests).toHaveLength(1);
    const url = new URL(requests[0]?.path ?? "", "https://console.example");
    expect(url.searchParams.get("size")).toBe("20");
    expect(url.searchParams.get("orderBy")).toBe("created_at desc");
    expect(url.searchParams.get("search")).toBeNull();
  });
});
