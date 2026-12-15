import { expect, test } from "@playwright/test";

import { logIn, withSignedInPage } from "../support/console";
import { pageTimeout, runId } from "../support/settings";
import { showTitleCardsWhenRecording } from "../support/title-card";

// Repository registrations: the registrant deletes a registration from the
// collection page, and its row leaves the table (WEB-REPO-09 to WEB-REPO-16).

const repositoriesPath = "/api/hypershell/ext/repositories";
const registrationName = `e2e-console-repo-${runId}`;
// A repository that does not exist: the registration never imports anything,
// so the delete needs one confirm action.
const repositoryUrl = `https://github.com/hypershell-e2e/delete-${runId}`;

interface CreatedRepository {
  readonly id: string;
}

test.describe.configure({ mode: "serial" });
showTitleCardsWhenRecording();

let repository: CreatedRepository | undefined;

test.afterAll(async ({ browser }) => {
  const id = repository?.id;
  if (id === undefined) {
    return;
  }
  await withSignedInPage(browser, async (page) => {
    const response = await page.request.delete(`${repositoriesPath}/${id}`);
    expect(
      [204, 404],
      `repository registration cleanup failed with HTTP ${String(response.status())}`,
    ).toContain(response.status());
  });
});

test("deletes a repository registration from the collection page", async ({
  page,
}) => {
  // WEB-REPO-09, WEB-REPO-10, WEB-REPO-14.03, WEB-REPO-15.02, WEB-REPO-16.01
  await logIn(page);
  const created = await page.request.post(repositoriesPath, {
    data: { name: registrationName, provider: "github", url: repositoryUrl },
  });
  expect(created.status(), "repository registration create status").toBe(201);
  const { id } = (await created.json()) as CreatedRepository;
  repository = { id };

  await page.goto(
    `/repositories?search=${encodeURIComponent(registrationName)}`,
  );
  const table = page.getByRole("grid");
  await expect(
    table.getByRole("link", { name: registrationName, exact: true }),
  ).toBeVisible({ timeout: pageTimeout });

  await table
    .getByRole("button", { name: `Actions for ${registrationName}` })
    .click();
  await page.getByRole("menuitem", { name: "Delete", exact: true }).click();
  const dialog = page.getByRole("dialog", {
    name: new RegExp(
      `Permanently delete registration ${registrationName}`,
      "u",
    ),
  });
  await expect(dialog).toBeVisible();
  await expect(
    dialog.getByText(/removes only the registration/u),
  ).toBeVisible({ timeout: pageTimeout });

  const deleteResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "DELETE" &&
      new URL(response.url()).pathname === `${repositoriesPath}/${id}`,
  );
  await dialog.getByRole("button", { name: "Delete", exact: true }).click();
  expect((await deleteResponse).status(), "repository delete status").toBe(204);

  await expect(dialog).toBeHidden();
  await expect(
    page.getByText(`Registration ${registrationName} deleted`),
  ).toBeVisible();
  await expect(
    table.getByRole("link", { name: registrationName, exact: true }),
  ).toBeHidden({ timeout: pageTimeout });
  await expect(
    page.getByRole("heading", { level: 1, name: "Repositories" }),
  ).toBeFocused();

  const read = await page.request.get(`${repositoriesPath}/${id}`);
  expect(read.status(), "the deleted registration reads as not found").toBe(
    404,
  );
  repository = undefined;
});
