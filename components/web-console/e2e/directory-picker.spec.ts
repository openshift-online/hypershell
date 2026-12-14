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
  await expect(
    selectDirectoryUser(page, dialog, "developer", 1_500),
  ).rejects.toThrow(
    "Directory picker did not show user developer after repeated searches",
  );
});
