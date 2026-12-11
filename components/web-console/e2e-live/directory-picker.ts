import { expect, type Locator, type Page } from "@playwright/test";

const searchSettleMs = 400;
const searchWaitMs = 5_000;
const selectTimeoutMs = 5_000;
const retryIntervalsMs = [2_000, 5_000];
const lastRetryIntervalMs = 10_000;
const colorCode = new RegExp(`${String.fromCharCode(27)}\\[[0-9;]*m`, "g");

// Picks one person in a directory picker
// (specs/platform/e2e-console-browser-testing.spec.md). It searches again
// when the directory briefly returns no one: a control-plane restart can
// replace a populated snapshot with an empty one. It passes only after it
// selects the one option for the person. When the option does not appear
// within the timeout, the error says what the picker showed on the last
// search. A search that shows the person but cannot select the option fails
// at once with that cause.
export async function selectDirectoryUser(
  page: Page,
  dialog: Locator,
  username: string,
  timeout = 45_000,
  searchLabel = "Search the identity directory",
) {
  const search = dialog.getByRole("combobox", { name: searchLabel });
  const options = page.getByRole("option");
  const option = options.filter({
    has: page.getByText(username, { exact: true }),
  });
  const deadline = Date.now() + timeout;

  for (let attempt = 1; ; attempt++) {
    await search.fill("");
    // Let the debounced empty search take effect before entering the name
    // again; otherwise the picker keeps its previous cached query.
    await page.waitForTimeout(searchSettleMs);
    await search.fill(username);

    let locatorError = "";
    try {
      await expect(option.first()).toBeVisible({
        timeout: Math.max(1, Math.min(searchWaitMs, deadline - Date.now())),
      });
    } catch (error) {
      locatorError = errorSummary(error);
    }

    if (!locatorError) {
      const shown = await describePicker(options, dialog);
      const count = await option.count();
      if (count > 1) {
        throw new Error(
          `Directory picker showed ${String(count)} options for user ${username}; expected exactly one. Picker showed: ${shown}`,
        );
      }
      try {
        await option.click({ timeout: selectTimeoutMs });
      } catch (error) {
        throw new Error(
          `Directory picker showed user ${username} but could not select the option: ${errorSummary(error)}. Picker showed: ${shown}`,
        );
      }
      return;
    }

    const lastSearch = `${await describePicker(options, dialog)}; locator error: ${locatorError}`;
    const interval = retryIntervalsMs[attempt - 1] ?? lastRetryIntervalMs;
    if (Date.now() + interval >= deadline) {
      throw new Error(
        `Directory picker did not show user ${username} after repeated searches (${String(attempt)} in ${String(timeout)} ms). Last search showed: ${lastSearch}`,
      );
    }
    await page.waitForTimeout(interval);
  }
}

// Describes the picker state: every option it lists (people, or its loading
// and no-results states) and any alert in the dialog (its error state).
async function describePicker(
  options: Locator,
  dialog: Locator,
): Promise<string> {
  const listed = (await options.allInnerTexts()).map(oneLine);
  const alertLocator = dialog.locator('.pf-v6-c-alert, [role="alert"]');
  const alerts = (await alertLocator.allInnerTexts()).map(oneLine);
  const parts = [listed.length ? `options [${quoted(listed)}]` : "no options"];
  if (alerts.length) parts.push(`alerts [${quoted(alerts)}]`);
  return parts.join(", ");
}

function quoted(texts: string[]): string {
  return texts.map((text) => JSON.stringify(text)).join(", ");
}

function oneLine(text: string): string {
  return text.replace(/\s+/g, " ").trim();
}

// The first lines of a Playwright error, without terminal color codes, so the
// cause (a timeout, or a strict-mode violation) fits in one message.
function errorSummary(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error);
  const plain = message.replace(colorCode, "");
  return plain
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean)
    .slice(0, 3)
    .join(" | ");
}
