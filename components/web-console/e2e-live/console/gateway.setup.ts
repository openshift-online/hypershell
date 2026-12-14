import { expect, test } from "@playwright/test";

import {
  deleteGateway,
  logIn,
  readGateway,
  requirePlacementAvailability,
  waitForGatewayGone,
  type Gateway,
} from "../support/console";
import {
  clearLiveGateway,
  readLiveGateway,
  requireLiveGateway,
  saveLiveGateway,
} from "../support/live-gateway";
import {
  gatewayName,
  pageTimeout,
  placementRadioName,
  provisionTimeout,
  username,
} from "../support/settings";
import { showTitleCardsWhenRecording } from "../support/title-card";

// The console-setup project: signs in and provisions the gateway that the
// console feature files share, then waits until it is running. The
// console-teardown project deletes it.

test.describe.configure({ mode: "serial" });
showTitleCardsWhenRecording();

test("logs in through Keycloak", async ({ page }) => {
  await logIn(page);
  const session = await page.request.get("/auth/session");
  expect(session.ok()).toBe(true);
  await expect(session.json()).resolves.toMatchObject({
    authenticated: true,
    user: { preferred_username: username },
  });
});

test("provisions a gateway", async ({ page }) => {
  test.setTimeout(2 * provisionTimeout + 30_000);
  await logIn(page);
  // A retry of this file replaces the gateway an earlier attempt created.
  const earlier = readLiveGateway();
  if (earlier !== undefined) {
    await deleteGateway(
      page.request,
      earlier.id,
      "the earlier attempt's gateway",
    );
    await waitForGatewayGone(page.request, earlier.id);
    clearLiveGateway();
  }

  await page.goto("/gateways/new");
  await requirePlacementAvailability(page.request);
  await page.getByLabel("Gateway name").fill(gatewayName);
  await page.getByRole("radio", { name: placementRadioName }).check();
  const createResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      response.url().endsWith("/api/hypershell/v1/gateways"),
  );
  await Promise.all([
    page.waitForURL((url) => {
      const match = /^\/gateways\/([^/]+)$/u.exec(url.pathname);
      return match !== null && match[1] !== "new";
    }),
    page.getByRole("button", { name: "Provision gateway" }).click(),
  ]);
  const created = (await (await createResponse).json()) as Gateway;
  expect(created.id).toBeTruthy();
  // Saved before any further assertion, so console-teardown deletes it.
  saveLiveGateway({ id: created.id, name: gatewayName });
  await expect(
    page.getByRole("heading", { level: 1, name: gatewayName }),
  ).toBeVisible();
});

test("waits for the gateway to become ready", async ({ page }) => {
  test.setTimeout(provisionTimeout + 30_000);
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  let gateway: Gateway | undefined;
  await expect
    .poll(
      async () => {
        gateway = await readGateway(page.request, live.id);
        return gateway.phase;
      },
      { timeout: provisionTimeout, intervals: [2_000, 5_000] },
    )
    .toBe("Running");
  await page.goto(`/gateways/${live.id}`);
  await expect(
    page
      .getByRole("heading", { level: 1, name: live.name })
      .locator("../..")
      .getByText(gateway?.status ?? "Running"),
  ).toBeVisible({ timeout: pageTimeout });
});
