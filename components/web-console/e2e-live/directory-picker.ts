import { expect, type Locator, type Page } from "@playwright/test";

// Reissue the search after a transient empty directory result. A control-plane
// restart can replace a previously populated snapshot with an empty one.
export async function selectDirectoryUser(
  page: Page,
  dialog: Locator,
  username: string,
  timeout = 45_000,
  searchLabel = "Search the identity directory",
) {
  const search = dialog.getByRole("combobox", { name: searchLabel });
  const option = page.getByRole("option").filter({
    has: page.getByText(username, { exact: true }),
  });
  await expect
    .poll(
      async () => {
        await search.fill("");
        // Let the debounced empty search take effect before entering the name
        // again; otherwise the picker keeps its previous cached query.
        await page.waitForTimeout(400);
        await search.fill(username);
        try {
          await expect(option).toBeVisible({
            timeout: Math.min(5_000, timeout),
          });
          return true;
        } catch {
          return false;
        }
      },
      {
        message: `Directory picker did not show user ${username} after repeated searches`,
        timeout,
        intervals: [2_000, 5_000, 10_000],
      },
    )
    .toBe(true);
  await option.click({ timeout: 5_000 });
}
