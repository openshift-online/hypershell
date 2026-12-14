import { expect, test } from "@playwright/test";
import { selectDirectoryUser } from "../e2e-live/directory-picker";

test("retries the picker when the directory is temporarily empty", async ({
  page,
}) => {
  await page.setContent(`
    <div role="dialog" aria-label="Grant access">
      <input role="combobox" aria-label="Search the identity directory">
      <div id="results"></div>
    </div>
    <script>
      let searches = 0;
      const input = document.querySelector('input');
      input.addEventListener('input', () => {
        document.querySelector('#results').replaceChildren();
        if (input.value === 'developer' && ++searches === 2) {
          const option = document.createElement('button');
          option.setAttribute('role', 'option');
          option.textContent = 'developer';
          option.addEventListener('click', () => input.value = 'selected');
          document.querySelector('#results').append(option);
        }
      });
    </script>
  `);
  const dialog = page.getByRole("dialog", { name: "Grant access" });
  await selectDirectoryUser(page, dialog, "developer", 15_000);
  await expect(dialog.getByRole("combobox")).toHaveValue("selected");
});

test("reports a missing directory user within a bounded wait", async ({
  page,
}) => {
  await page.setContent(`
    <div role="dialog" aria-label="Grant access">
      <input role="combobox" aria-label="Search the identity directory">
    </div>
  `);
  const dialog = page.getByRole("dialog", { name: "Grant access" });
  let error: unknown;
  try {
    await selectDirectoryUser(page, dialog, "developer", 1_500);
  } catch (reason) {
    error = reason;
  }
  expect(error).toBeInstanceOf(Error);
  const message = (error as Error).message;
  expect(message).toContain(
    "Directory picker did not show user developer after repeated searches",
  );
  expect(message).toContain("Last search showed: no options");
  expect(message).toContain("locator error:");
});

// The picker renders the search result after each input, the way the owner
// typeahead does: a fixed set of options and an optional alert.
function pickerFixture(results: string, alert = "") {
  return `
    <div role="dialog" aria-label="Add owner">
      <input role="combobox" aria-label="Person">
      ${alert}
    </div>
    <div id="results"></div>
    <template id="found">${results}</template>
    <script>
      const input = document.querySelector('input');
      input.addEventListener('input', () => {
        const target = document.querySelector('#results');
        target.replaceChildren();
        if (input.value === 'developer') {
          target.append(document.querySelector('#found').content.cloneNode(true));
          for (const option of target.querySelectorAll('[role="option"]')) {
            option.addEventListener('click', () => (input.value = 'selected'));
          }
        }
      });
    </script>
  `;
}

test("selects the one option for the person with its name shown", async ({
  page,
}) => {
  await page.setContent(
    pickerFixture(
      '<button role="option">Other Person <span>other</span></button>' +
        '<button role="option">Dev Eloper <span>developer</span></button>',
    ),
  );
  const dialog = page.getByRole("dialog", { name: "Add owner" });
  await selectDirectoryUser(page, dialog, "developer", 5_000, "Person");
  await expect(dialog.getByRole("combobox")).toHaveValue("selected");
});

test("fails at once when the picker shows the person twice", async ({
  page,
}) => {
  await page.setContent(
    pickerFixture(
      '<button role="option">developer</button><button role="option">developer</button>',
    ),
  );
  const dialog = page.getByRole("dialog", { name: "Add owner" });
  const started = Date.now();
  await expect(
    selectDirectoryUser(page, dialog, "developer", 30_000, "Person"),
  ).rejects.toThrow(
    'Directory picker showed 2 options for user developer; expected exactly one. Picker showed: options ["developer", "developer"]',
  );
  expect(Date.now() - started).toBeLessThan(10_000);
});

test("fails with the cause when the option cannot be selected", async ({
  page,
}) => {
  await page.setContent(
    pickerFixture('<button role="option" disabled>developer</button>'),
  );
  const dialog = page.getByRole("dialog", { name: "Add owner" });
  await expect(
    selectDirectoryUser(page, dialog, "developer", 30_000, "Person"),
  ).rejects.toThrow(
    "Directory picker showed user developer but could not select the option",
  );
});

test("reports the no-results state of the last search", async ({ page }) => {
  await page.setContent(
    pickerFixture(
      '<div role="option" aria-disabled="true">No results found</div>',
    ),
  );
  const dialog = page.getByRole("dialog", { name: "Add owner" });
  await expect(
    selectDirectoryUser(page, dialog, "developer", 1_500, "Person"),
  ).rejects.toThrow('Last search showed: options ["No results found"]');
});

test("reports the error alert of the last search", async ({ page }) => {
  await page.setContent(
    pickerFixture(
      "",
      '<div class="pf-v6-c-alert">Could not search the directory. Retry</div>',
    ),
  );
  const dialog = page.getByRole("dialog", { name: "Add owner" });
  await expect(
    selectDirectoryUser(page, dialog, "developer", 1_500, "Person"),
  ).rejects.toThrow(
    'Last search showed: no options, alerts ["Could not search the directory. Retry"]',
  );
});
