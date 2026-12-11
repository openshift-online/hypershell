import { test } from "@playwright/test";

// E2E_RECORD_VIDEO=1 (the live hub runner, tests/e2e/run-live-hub-console.py)
// opens every test's video with a 2-second card showing the test title. Call
// this at the top level of a test file. The title is set with textContent, so
// it is never parsed as HTML.
export function showTitleCardsWhenRecording() {
  test.beforeEach(async ({ page }, testInfo) => {
    if (process.env.E2E_RECORD_VIDEO !== "1") return;
    await page.setContent(`<!doctype html><html lang="en"><head><title>Console E2E</title>
      <style>body { margin: 0; min-height: 100vh; display: grid; place-items: center;
      background: #151a22; color: white; font: 32px sans-serif; text-align: center; }
      h1 { max-width: 80vw; }</style></head><body><h1></h1></body></html>`);
    await page.locator("h1").evaluate((heading, title) => {
      heading.textContent = title;
    }, testInfo.title);
    await page.waitForTimeout(2000);
  });
}
