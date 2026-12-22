import { expect, test } from "@playwright/test";

import {
  deleteGateway,
  gatewayStatus,
  logIn,
  withSignedInPage,
} from "../support/console";
import { clearLiveGateway, readLiveGateway } from "../support/live-gateway";
import { keepGateway, pageTimeout } from "../support/settings";
import { showTitleCardsWhenRecording } from "../support/title-card";

// The console-teardown project: runs after the console feature files, even
// when they fail, and deletes the shared gateway through its actions menu. If
// that fails, the cleanup below deletes it through the API.

showTitleCardsWhenRecording();

test.afterAll(async ({ browser }) => {
  const live = readLiveGateway();
  try {
    if (keepGateway || live === undefined) return;
    await withSignedInPage(browser, async (page) => {
      if ((await gatewayStatus(page.request, live.id)) === 404) return;
      await deleteGateway(page.request, live.id, "gateway cleanup");
    });
  } finally {
    clearLiveGateway();
  }
});

test("deletes the gateway from its actions menu", async ({ page }) => {
  test.skip(keepGateway, "E2E_SKIP_CLEANUP=1 preserves the gateway");
  const live = readLiveGateway();
  test.skip(live === undefined, "console-setup did not provision a gateway");
  if (live === undefined) return;
  await logIn(page);
  await expect
    .poll(async () => gatewayStatus(page.request, live.id), {
      timeout: pageTimeout,
      intervals: [2_000, 5_000],
    })
    .toBe(200);
  await page.goto(`/gateways/${live.id}`);
  await expect(
    page.getByRole("heading", { name: live.name, exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Actions" }).click();
  await page.getByRole("menuitem", { name: "Delete gateway" }).click();
  const dialog = page.getByRole("dialog", {
    name: `Permanently delete ${live.name}?`,
  });
  await dialog.getByRole("button", { name: "Delete" }).click();
  await expect(page.getByText(`Gateway ${live.name} deleted`)).toBeVisible();
  await expect
    .poll(async () => gatewayStatus(page.request, live.id), {
      timeout: 60_000,
      intervals: [2_000, 5_000],
    })
    .toBe(404);
});
