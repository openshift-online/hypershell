import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import type React from "react";
import { IntlProvider } from "react-intl";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterAll, beforeEach, describe, expect, it, vi } from "vitest";

import type * as ApiClientModule from "../../adapters/api/api.client";
import { englishMessages } from "../../i18n/catalog";

/*
 * Shell-level check of WEB-UDOC-03.03 with the real compositions: the
 * application shell, the terminal, and the runbook page send their real
 * requests through a stubbed `fetch`. Only the sign-in navigation is replaced
 * by a spy, because jsdom cannot navigate. Every API client and policy
 * transport that would navigate on an expired session calls this spy.
 */
const redirect = vi.hoisted(() => ({ toLogin: vi.fn() }));

vi.mock("../../adapters/api/api.client", async (importOriginal) => {
  const original = await importOriginal<typeof ApiClientModule>();
  return {
    ...original,
    createApiClient: (
      correlationId: string,
      onReauthRequired?: Parameters<typeof original.createApiClient>[1],
      traceContext?: Parameters<typeof original.createApiClient>[2],
    ) =>
      original.createApiClient(
        correlationId,
        onReauthRequired === undefined ? redirect.toLogin : onReauthRequired,
        traceContext,
      ),
    redirectToLogin: redirect.toLogin,
  };
});

const reauthRequired = () =>
  new Response(
    JSON.stringify({ error: "reauth_required", login_url: "/auth/login" }),
    { headers: { "content-type": "application/json" }, status: 401 },
  );

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    headers: { "content-type": "application/json" },
    status: 200,
  });

const state = { apiPaths: [] as string[], sessionCleared: false };

// Adapters keep the `fetch` they see when their composition loads, so the stub
// is in place before the shell and page modules are imported.
vi.stubGlobal(
  "fetch",
  vi.fn((input: RequestInfo | URL) => {
    const url = new URL(
      input instanceof Request ? input.url : String(input),
      "http://console.test",
    );
    if (url.pathname === "/auth/session") {
      // `/auth/session` says signed in while the access token is expired;
      // once the API proxy fails to refresh it, the BFF clears the session.
      return Promise.resolve(
        json(
          state.sessionCleared
            ? { authenticated: false }
            : {
                authenticated: true,
                roles: [],
                user: { preferred_username: "reader", sub: "reader-1" },
              },
        ),
      );
    }
    if (url.pathname.startsWith("/api/")) {
      state.apiPaths.push(url.pathname);
      state.sessionCleared = true;
      return Promise.resolve(reauthRequired());
    }
    return Promise.resolve(json({}));
  }),
);
afterAll(() => {
  vi.unstubAllGlobals();
});

const { ApplicationShell } = await import("../shell/application-shell");
const { RunbookPage } = await import("./runbook-page");
const { ResourceLimitsPage } = await import("./resource-limits-page");

// The real shell and page modules render slowly under a full parallel run.
describe("docs pages with an expired session", { timeout: 20_000 }, () => {
  const { apiPaths } = state;

  beforeEach(() => {
    state.sessionCleared = false;
    state.apiPaths.length = 0;
    redirect.toLogin.mockReset();
  });

  function renderDocsRoute(path: string, page: React.ReactNode) {
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    return render(
      <IntlProvider locale="en" messages={englishMessages}>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[path]}>
            <Routes>
              <Route element={<ApplicationShell />}>
                <Route element={page} path={path.split("?")[0]} />
              </Route>
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>
      </IntlProvider>,
    );
  }

  // Verifies: WEB-UDOC-03, WEB-UDOC-03.03
  it("offers the sign-in link in Step 1 and never navigates to sign-in", async () => {
    const path = "/docs/runbooks/github-jira";
    renderDocsRoute(path, <RunbookPage runbook="github-jira" />);

    const signIn = await screen.findByRole(
      "link",
      { name: "Sign in to run this step here" },
      { timeout: 10_000 },
    );
    expect(signIn.getAttribute("href")).toBe(
      `/auth/login?return_to=${encodeURIComponent(path)}`,
    );
    // The shell policy access check ran on the docs page and was denied
    // without navigating to sign-in.
    expect(apiPaths).toContain("/api/hypershell/ext/platform_policy_settings");
    expect(
      screen.queryByRole("link", { name: "Platform policies" }),
    ).toBeNull();
    expect(redirect.toLogin).not.toHaveBeenCalled();
  });

  // Verifies: WEB-UDOC-03, WEB-UDOC-03.04
  it("keeps a refusal link reader on the help page", async () => {
    const path = "/docs/refusals/resource-limits?policy=sandbox-cpu-limit";
    renderDocsRoute(path, <ResourceLimitsPage />);

    // The masthead offers sign-in once the session reads as signed out.
    const signIn = await screen.findByRole(
      "link",
      { name: "Sign in" },
      { timeout: 10_000 },
    );
    expect(signIn.getAttribute("href")).toBe(
      `/auth/login?return_to=${encodeURIComponent(path)}`,
    );
    expect(apiPaths).toEqual(["/api/hypershell/ext/platform_policy_settings"]);
    expect(redirect.toLogin).not.toHaveBeenCalled();
  });
});
