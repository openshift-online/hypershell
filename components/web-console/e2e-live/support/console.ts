import {
  expect,
  type APIRequestContext,
  type Browser,
  type BrowserContext,
  type Page,
} from "@playwright/test";

import {
  consoleUrl,
  directoryTimeout,
  isOpenShift,
  pageTimeout,
  password,
  provisionTimeout,
  useIbmPlacement,
  username,
} from "./settings";

export interface Gateway {
  readonly id: string;
  readonly name: string;
  readonly namespace?: string;
  readonly phase?: string;
  readonly status?: string;
  readonly console_address?: string;
  readonly gateway_version?: string;
}

const configuredContexts = new WeakSet<BrowserContext>();

// E2E_LOCAL_KEYCLOAK_ORIGIN (set by the live hub runner) clears the identity
// provider hint on that Keycloak's login redirect, so the local username and
// password form is shown instead of the hub's external identity provider.
async function enableLocalKeycloakLogin(context: BrowserContext) {
  const keycloakOrigin = process.env.E2E_LOCAL_KEYCLOAK_ORIGIN;
  if (!keycloakOrigin || configuredContexts.has(context)) return;
  configuredContexts.add(context);
  await context.route("**/*", async (route) => {
    if (
      !route.request().isNavigationRequest() ||
      route.request().method() !== "GET"
    ) {
      await route.continue();
      return;
    }
    let response = await route.fetch({ maxRedirects: 0 });
    let headers = response.headers();
    let location = headers.location;
    // Playwright routes only the first request in a redirect chain. Follow
    // same-origin login redirects here so the Keycloak redirect can be edited.
    let current = route.request().url();
    for (let redirects = 0; location && redirects < 5; redirects++) {
      const target = new URL(location, current);
      if (target.origin !== new URL(current).origin) break;
      current = target.toString();
      response = await route.fetch({ url: current, maxRedirects: 0 });
      headers = response.headers();
      location = headers.location;
    }
    if (location) {
      const target = new URL(location, current);
      if (
        target.origin === keycloakOrigin &&
        target.pathname === "/realms/hypershell/protocol/openid-connect/auth"
      ) {
        target.searchParams.set("kc_idp_hint", "");
        headers.location = target.toString();
      }
    }
    await route.fulfill({ response, headers });
  });
}

export async function logIn(page: Page) {
  await enableLocalKeycloakLogin(page.context());
  await page.goto("/", { waitUntil: "domcontentloaded" });
  const usernameInput = page.getByLabel(/username/iu);
  const homepageHeading = page.getByRole("heading", {
    level: 2,
    name: "Pick a gateway. Ship your sandboxes.",
  });
  await expect(usernameInput.or(homepageHeading)).toBeVisible({
    timeout: pageTimeout,
  });
  if (await usernameInput.isVisible()) {
    await usernameInput.fill(username);
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByRole("button", { name: /sign in|log in/iu }).click();
  }
  await expect(homepageHeading).toBeVisible({ timeout: pageTimeout });
}

/**
 * Runs `action` with a page signed in to the console in a new browser context,
 * for cleanup hooks, which get no `page` fixture.
 */
export async function withSignedInPage(
  browser: Browser,
  action: (page: Page) => Promise<void>,
) {
  const context = await browser.newContext({
    baseURL: consoleUrl,
    ignoreHTTPSErrors: true,
  });
  try {
    const page = await context.newPage();
    await logIn(page);
    await action(page);
  } finally {
    await context.close();
  }
}

// Opens the per-gateway OpenShell console and signs in through its
// oauth2-proxy when Keycloak asks for credentials (an existing Keycloak session
// in the browser context skips the form).
export async function signInToOpenShellConsole(
  consolePage: Page,
  consoleAddress: string,
  user: string,
  userPassword: string,
) {
  await enableLocalKeycloakLogin(consolePage.context());
  await consolePage.goto(consoleAddress);
  const login = consolePage.getByLabel(/username/iu);
  if (await login.isVisible()) {
    await login.fill(user);
    await consolePage
      .getByLabel("Password", { exact: true })
      .fill(userPassword);
    await consolePage.getByRole("button", { name: /sign in|log in/iu }).click();
  }
}

export async function openAccessTab(page: Page, id: string) {
  await page.goto(`/gateways/${id}`);
  const tab = page.getByRole("tab", { name: "User access" });
  // Fail at once, with the reason, when the page could not load the gateway,
  // instead of waiting out the test timeout for a tab that never appears.
  // The detail load states are the recoverable error, denied, and not found
  // (WEB-GLIS-30).
  const loadError = page.getByText(
    /^(Couldn't load the gateway|You can't view this gateway|Gateway not found)$/u,
  );
  await expect(tab.or(loadError)).toBeVisible({ timeout: pageTimeout });
  if (await loadError.isVisible()) {
    const state = await loadError.textContent();
    throw new Error(
      `The page of gateway ${id} showed "${state}": the console could not get the gateway from the API server`,
    );
  }
  await tab.click();
  await expect(page.getByRole("button", { name: "Grant access" })).toBeVisible({
    timeout: pageTimeout,
  });
}

export function accessRow(page: Page, user: string) {
  return page
    .getByRole("row")
    .filter({ has: page.getByRole("gridcell", { name: user, exact: true }) });
}

// The picker reads a control-plane snapshot of the realm that refreshes on a
// timer (GTW-ACC-09), so wait until the seeded user is searchable.
export async function waitForDirectoryUser(
  api: APIRequestContext,
  id: string,
  user: string,
) {
  await expect
    .poll(
      async () => {
        const response = await api.get(
          `/api/hypershell/v1/gateways/${id}/access/directory?search=${encodeURIComponent(user)}`,
        );
        if (!response.ok()) return [];
        const body = (await response.json()) as {
          items?: { username: string }[];
        };
        return (body.items ?? []).map((item) => item.username);
      },
      { timeout: directoryTimeout, intervals: [2_000, 5_000, 10_000] },
    )
    .toContain(user);
}

export async function readGateway(api: APIRequestContext, id: string) {
  const response = await api.get(`/api/hypershell/v1/gateways/${id}`);
  const body = await response.text();
  expect(response.status(), `gateway read failed: ${body}`).toBe(200);
  return JSON.parse(body) as Gateway;
}

export async function gatewayStatus(api: APIRequestContext, id: string) {
  return (await api.get(`/api/hypershell/v1/gateways/${id}`)).status();
}

/** Deletes a gateway through the API (a platform admin can delete any). */
export async function deleteGateway(
  api: APIRequestContext,
  id: string,
  which: string,
) {
  const response = await api.delete(`/api/hypershell/v1/gateways/${id}`);
  expect(
    [200, 202, 204, 404],
    `${which} delete failed with HTTP ${String(response.status())}`,
  ).toContain(response.status());
}

export async function waitForGatewayGone(api: APIRequestContext, id: string) {
  await expect
    .poll(async () => gatewayStatus(api, id), {
      timeout: provisionTimeout,
      intervals: [2_000, 5_000],
    })
    .toBe(404);
}

export async function requirePlacementAvailability(api: APIRequestContext) {
  // The journey checks the local development radio on the kind driver and a
  // managed placement otherwise. Assert the matching selector is available so
  // a missing option fails here with a clear message instead of a radio
  // locator timeout.
  const selector = useIbmPlacement
    ? ["network/public", "provider/ibm"]
    : isOpenShift
      ? ["provider/aws"]
      : ["provider/kind"];
  const response = await api.post(
    "/api/hypershell/v1/gateways/placement-availability",
    { data: { selectors: [selector] } },
  );
  const body = await response.text();
  expect(
    response.status(),
    `placement availability must be provided by the deployed API: ${body}`,
  ).toBe(200);
  const availability = JSON.parse(body) as {
    placements?: { selector: string[]; available: boolean }[];
  };
  expect(
    availability.placements?.find(
      (placement) =>
        placement.selector.length === selector.length &&
        placement.selector.every((label, index) => label === selector[index]),
    ),
    `placement availability for ${selector.join(",")}: ${body}`,
  ).toMatchObject({ available: true });
}
