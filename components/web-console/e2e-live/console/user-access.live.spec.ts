import { expect, test, type BrowserContext } from "@playwright/test";

import {
  accessRow,
  logIn,
  openAccessTab,
  readGateway,
  signInToOpenShellConsole,
  waitForDirectoryUser,
} from "../support/console";
import { requireLiveGateway } from "../support/live-gateway";
import {
  consoleTimeout,
  devPassword,
  devUsername,
  directoryTimeout,
  mode,
  pageTimeout,
  runId,
} from "../support/settings";
import { selectDirectoryUser } from "../directory-picker";
import { showTitleCardsWhenRecording } from "../support/title-card";

// Granting a realm user access to the gateway console-setup provisioned, and
// what that user can do. Each test builds on the one before.

test.describe.configure({ mode: "serial" });
showTitleCardsWhenRecording();

test("grants a realm user access through Grant access", async ({ page }) => {
  // GTW-ACC-03, GTW-ACC-04.01, GTW-ACC-04.02, GTW-ACC-09.01
  test.setTimeout(directoryTimeout + pageTimeout + 60_000);
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  await waitForDirectoryUser(page.request, live.id, devUsername);
  await openAccessTab(page, live.id);

  await page.getByRole("button", { name: "Grant access" }).click();
  const dialog = page.getByRole("dialog", { name: "Grant access" });
  await selectDirectoryUser(page, dialog, devUsername);
  await dialog.getByRole("radio", { name: /^User/u }).check();
  const grantResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      response.url().endsWith(`/gateways/${live.id}/access`),
  );
  await dialog.getByRole("button", { name: "Grant access" }).click();
  expect((await grantResponse).ok()).toBe(true);

  // A "user" grant keeps the dialog open on the workspace-access step.
  const workspaceStep = page.getByRole("dialog", {
    name: "Access granted",
  });
  await expect(workspaceStep).toBeVisible();
  await workspaceStep.getByRole("button", { name: "Close" }).first().click();
  await expect(workspaceStep).toBeHidden();

  const row = accessRow(page, devUsername);
  await expect(row).toBeVisible({ timeout: pageTimeout });
  await expect(
    row.getByRole("button", { name: /^Change gateway role:/u }),
  ).toHaveText("User");
});

test("lets a non-admin member use the OpenShell console", async ({
  browser,
  page,
}) => {
  // OSG-CON-10.01: the previous test granted the second realm user the
  // "user" role, so that user holds only openshell-user on this gateway. The
  // OpenShell console must give standard-user access and not show its
  // unentitled page (it does when USER_ROLE is not set to openshell-user).
  // Runs before the long-mode test that changes the user to admin.
  test.setTimeout(consoleTimeout + 2 * pageTimeout + 60_000);
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  const consoleAddress =
    (await readGateway(page.request, live.id)).console_address ?? "";
  expect(consoleAddress, "the gateway must publish a console address").not.toBe(
    "",
  );

  // The control plane writes the Keycloak role after the grant, and a token
  // keeps the roles it was issued with. Log in again in a new browser
  // context until the role is in the token. The unentitled page is the
  // failure this test catches, so a timeout here reports the last state.
  let memberContext: BrowserContext | undefined;
  try {
    await expect
      .poll(
        async () => {
          await memberContext?.close();
          memberContext = await browser.newContext({
            ignoreHTTPSErrors: true,
          });
          const consolePage = await memberContext.newPage();
          await signInToOpenShellConsole(
            consolePage,
            consoleAddress,
            devUsername,
            devPassword,
          );
          await consolePage.goto(`${consoleAddress}/workspaces`);
          const workspaces = consolePage.getByRole("heading", {
            name: /workspaces/iu,
          });
          const unentitled = consolePage.getByRole("heading", {
            name: "Your account has no OpenShell role",
          });
          try {
            await expect(workspaces.or(unentitled)).toBeVisible({
              timeout: pageTimeout,
            });
          } catch {
            return "no workspaces view and no unentitled page";
          }
          return (await unentitled.isVisible())
            ? "unentitled page shown"
            : "entitled";
        },
        {
          message: `${devUsername} (openshell-user only) must reach the OpenShell console workspaces view`,
          timeout: consoleTimeout,
          intervals: [5_000, 10_000],
        },
      )
      .toBe("entitled");

    // Standard-user access, not admin: an admin-only page sends the member
    // back to the workspaces view.
    const consolePage = memberContext?.pages()[0];
    expect(consolePage, "the member console page must stay open").toBeDefined();
    if (consolePage === undefined) return;
    await consolePage.goto(`${consoleAddress}/settings`);
    await expect(consolePage).toHaveURL(/\/workspaces(?:[/?#]|$)/u, {
      timeout: pageTimeout,
    });
    await expect(
      consolePage.getByRole("heading", {
        name: "Your account has no OpenShell role",
      }),
    ).toBeHidden();
  } finally {
    await memberContext?.close();
  }
});

test("changes and revokes a granted user", async ({ page }) => {
  // GTW-ACC-05.01, GTW-ACC-06.01
  test.skip(mode !== "long", "role change and revoke run in long mode");
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  await openAccessTab(page, live.id);

  const row = accessRow(page, devUsername);
  await expect(row).toBeVisible({ timeout: pageTimeout });
  const roleControl = row.getByRole("button", {
    name: /^Change gateway role:/u,
  });
  await roleControl.click();
  await page.getByRole("option", { name: "Admin" }).click();
  await expect(roleControl).toHaveText("Admin", { timeout: pageTimeout });

  await row.getByRole("button", { name: /^Remove access:/u }).click();
  const confirm = page.getByRole("dialog", { name: /^Remove access for/u });
  await confirm.getByRole("button", { name: "Remove access" }).click();
  await expect(confirm).toBeHidden();
  await expect(accessRow(page, devUsername)).toHaveCount(0, {
    timeout: pageTimeout,
  });
});

test("shows no results for an unknown directory user", async ({ page }) => {
  // GTW-ACC-04.06, GTW-ACC-09.01: the picker cannot select a missing user.
  test.skip(mode !== "long", "negative picker case runs in long mode");
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  await openAccessTab(page, live.id);

  await page.getByRole("button", { name: "Grant access" }).click();
  const dialog = page.getByRole("dialog", { name: "Grant access" });
  await dialog
    .getByRole("combobox", { name: "Search the identity directory" })
    .fill(`ghost-${runId}`);
  await expect(page.getByText("No matching people")).toBeVisible({
    timeout: pageTimeout,
  });
  await expect(
    dialog.getByRole("button", { name: "Grant access" }),
  ).toBeDisabled();
  // Close the open results list (it overlaps the footer) before cancelling.
  await dialog.getByRole("heading", { name: "Grant access" }).click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
});
