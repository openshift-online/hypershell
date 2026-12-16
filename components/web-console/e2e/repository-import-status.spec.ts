import { expect, test } from "@playwright/test";

/*
 * The import status of a repository registration (WEB-REPO-17, WEB-REPO-18)
 * with fulfilled API responses. A live environment cannot produce a chosen
 * import status (WEB-REPO-11).
 */

const phaseLine =
  "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)";
const manifestLine =
  "PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required";

const repository = {
  challenge_id: "hsreg-r1",
  created_at: "2026-12-01T00:00:00Z",
  enforce_would_block: [],
  forge_default_branch: "main",
  forge_full_name: "acme/app",
  forge_owner_id: "42",
  forge_repository_id: "123456789",
  href: "/api/hypershell/ext/repositories/r1",
  id: "r1",
  import_allowed: true,
  import_source: "verified_commit",
  instance_url: "https://api.hyp0.infra.hypershell.app",
  kind: "Repository",
  last_check_message: "",
  last_check_reason: "Observed",
  last_checked_at: "2026-12-02T10:00:00Z",
  name: "app",
  owners: ["ada"],
  provider: "github",
  registrant: "ada",
  status: `${phaseLine}\n${manifestLine}`,
  url: "https://github.com/acme/app",
  verification_mode: "enforce",
  verification_reason: "Verified",
  verification_state: "Verified",
  verified_at: "2026-12-02T10:00:00Z",
  verified_commit_sha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
};

test.beforeEach(async ({ page }) => {
  await page.route("**/auth/session", async (route) => {
    await route.fulfill({
      body: JSON.stringify({
        authenticated: true,
        expires_at: 4_102_444_800,
        roles: ["gateway:creator"],
        user: { name: "Ada Lovelace", preferred_username: "ada" },
      }),
      contentType: "application/json",
      status: 200,
    });
  });
  await page.route("**/api/hypershell/ext/repositories**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const body = path.endsWith("/repositories/r1")
      ? repository
      : {
          items: [repository],
          kind: "RepositoryList",
          page: 1,
          size: 20,
          total: 1,
        };
    await route.fulfill({
      body: JSON.stringify(body),
      contentType: "application/json",
      status: 200,
    });
  });
});

// Verifies: WEB-REPO-18.01, WEB-REPO-18.03, WEB-REPO-17.03, WEB-REPO-11
test("opens the Import section from the import problem count", async ({
  page,
}) => {
  await page.goto("/repositories");
  const count = page.getByRole("link", { name: "2 problems, import of app" });
  await expect(count).toBeVisible();
  await expect(count).toHaveText("2 problems");
  await expect(count.locator(".pf-m-danger")).toHaveCount(1);

  await count.focus();
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(/\/repositories\/r1#import$/u);
  const heading = page.getByRole("heading", { level: 2, name: "Import" });
  await expect(heading).toBeFocused();
  await expect(heading).toBeInViewport();

  const alerts = page.locator(".pf-v6-c-alert:has(h3)");
  await expect(alerts).toHaveCount(2);
  await expect(alerts.nth(0)).toHaveClass(/pf-m-danger/u);
  await expect(alerts.nth(0).locator("h3")).toContainText(
    "PlatformServiceAccount: Import error",
  );
  await expect(alerts.nth(0)).toContainText(
    "list CI providers failed (DeadlineExceeded)",
  );
  await expect(alerts.nth(1)).toHaveClass(/pf-m-warning/u);
  await expect(alerts.nth(1).locator("h3")).toContainText(
    "ci-bot: Invalid manifest",
  );
});

/** A `<detail>` of 300 characters with a run of 120 with no space. */
const longDetail = [
  "list CI providers failed for the repository ",
  "0123456789".repeat(12),
  " because the provider answered with an error that HyperShell could not read, so the import tries the call again at the next import pass.",
].join("");

// Verifies: WEB-REPO-17.07
test("wraps a long detail inside a 320 pixel viewport", async ({ page }) => {
  expect(longDetail).toHaveLength(300);
  await page.route("**/api/hypershell/ext/repositories/r1", async (route) => {
    await route.fulfill({
      body: JSON.stringify({
        ...repository,
        status: `PlatformServiceAccount: import_error: ${longDetail}`,
      }),
      contentType: "application/json",
      status: 200,
    });
  });
  await page.setViewportSize({ width: 320, height: 800 });
  await page.goto("/repositories/r1#import");

  const alert = page.locator(".pf-v6-c-alert:has(h3)");
  await expect(alert).toHaveCount(1);
  await expect(alert).toContainText(longDetail);
  const box = await alert.boundingBox();
  expect(box).not.toBeNull();
  expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(320);
  const hasOverflow = await page.evaluate(
    () =>
      document.documentElement.scrollWidth >
      document.documentElement.clientWidth,
  );
  expect(hasOverflow).toBe(false);
});
