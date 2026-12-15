import {
  expect,
  test,
  type APIRequestContext,
  type Browser,
  type Page,
} from "@playwright/test";

import {
  accessRow,
  logIn,
  openAccessTab,
  waitForGatewayGone,
  withSignedInPage,
} from "../support/console";
import { requireLiveGateway } from "../support/live-gateway";
import {
  apiUrl,
  devUsername,
  directoryTimeout,
  isOpenShift,
  pageTimeout,
  provisionTimeout,
  runId,
  serviceAccountReadyTimeout,
  username,
} from "../support/settings";
import { selectDirectoryUser } from "../directory-picker";
import { showTitleCardsWhenRecording } from "../support/title-card";

// Platform service accounts: create, edit, regenerate the secret, owners,
// access to the gateway console-setup provisioned, disable and enable, the
// delete-blocked dialog, and delete. Each test builds on the one before.

const serviceAccountName = `e2e-console-psa-${runId}`;
const serviceAccountsPath = "/api/hypershell/v1/platform_service_accounts";
const serviceAccountGatewayName = `e2e-console-psa-gw-${runId}`;
// A well-formed client ID that no account has.
const unknownClientId = `hs-psa-00000000-0000-4000-8000-0000${runId}`;

// The create and regenerate responses carry the one-time client secret. It is
// kept only in memory, for the account to act with its own token, and is
// never logged or put in an assertion message.
interface CreatedServiceAccount {
  readonly id: string;
  readonly client_id: string;
}

interface ServiceAccountCredential {
  readonly clientId: string;
  readonly clientSecret: string;
  readonly tokenEndpoint: string;
}

interface ServiceAccountSecretResponse {
  readonly id: string;
  readonly client_id: string;
  readonly credential?: {
    readonly client_secret?: string;
    readonly token_endpoint?: string;
  };
}

function credentialFrom(
  body: ServiceAccountSecretResponse,
): ServiceAccountCredential {
  const clientSecret = body.credential?.client_secret ?? "";
  const tokenEndpoint = body.credential?.token_endpoint ?? "";
  expect(clientSecret !== "", "the response carries a client secret").toBe(
    true,
  );
  expect(tokenEndpoint, "the response carries a token endpoint").toMatch(
    /^https:\/\//u,
  );
  return { clientId: body.client_id, clientSecret, tokenEndpoint };
}

async function waitForServiceAccountStatus(
  api: APIRequestContext,
  id: string,
  status: string,
) {
  await expect
    .poll(async () => readServiceAccountStatus(api, id), {
      message: `the platform service account must become ${status}`,
      timeout: serviceAccountReadyTimeout,
      intervals: [2_000, 5_000],
    })
    .toBe(status);
}

async function openServiceAccountDetail(page: Page, id: string) {
  await page.goto(`/platform-service-accounts/${id}`);
  await expect(
    page.getByRole("heading", {
      level: 1,
      name: serviceAccountName,
      exact: true,
    }),
  ).toBeVisible({ timeout: pageTimeout });
}

async function chooseServiceAccountAction(page: Page, action: string) {
  await page
    .getByRole("button", { name: `Actions for ${serviceAccountName}` })
    .click();
  await page.getByRole("menuitem", { name: action, exact: true }).click();
}

// The owner picker reads the same realm directory snapshot as the gateway
// access picker, which refreshes on a timer. The search must list the user
// exactly once (GTW-ACC-09): a duplicate would give the picker two options.
async function waitForOwnerDirectoryUser(
  api: APIRequestContext,
  id: string,
  user: string,
) {
  let listed = 0;
  await expect
    .poll(
      async () => {
        const response = await api.get(
          `${serviceAccountsPath}/${id}/owners/directory?search=${encodeURIComponent(user)}`,
        );
        if (!response.ok()) return false;
        const body = (await response.json()) as {
          items?: { username: string }[];
        };
        const items = body.items ?? [];
        listed = items.filter((item) => item.username === user).length;
        return listed > 0;
      },
      {
        message: `Owner directory search did not list ${user}`,
        timeout: directoryTimeout,
        intervals: [2_000, 5_000, 10_000],
      },
    )
    .toBe(true);
  expect(listed, `Owner directory listed ${user} more than once`).toBe(1);
}

async function openServiceAccountGrant(page: Page) {
  await page.getByRole("button", { name: "Grant access" }).click();
  const dialog = page.getByRole("dialog", { name: "Grant access" });
  await dialog
    .getByRole("button", { name: "Platform service account", exact: true })
    .click();
  return dialog;
}

// The account acts with its own token, as automation would: it gets a
// management token from Keycloak and calls the API server directly. The console
// BFF cannot carry the token (it sends the browser session's instead), so the
// requests run in a fresh browser context, which resolves the *.localhost
// hosts in both host and container mode. Each request is sent from a page on
// the same origin, so no CORS rule applies.
async function createGatewayAsServiceAccount(
  browser: Browser,
  credential: ServiceAccountCredential,
  name: string,
) {
  const context = await browser.newContext({ ignoreHTTPSErrors: true });
  try {
    const page = await context.newPage();
    const issuer = credential.tokenEndpoint.replace(
      /\/protocol\/openid-connect\/token$/u,
      "",
    );
    await page.goto(issuer);
    const token = await page.evaluate(async (input) => {
      const response = await fetch(input.tokenEndpoint, {
        method: "POST",
        headers: { "content-type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({
          grant_type: "client_credentials",
          client_id: input.clientId,
          client_secret: input.clientSecret,
          scope: "hypershell-api-access",
        }),
      });
      if (!response.ok) return { status: response.status, accessToken: "" };
      const body = (await response.json()) as { access_token?: string };
      return { status: response.status, accessToken: body.access_token ?? "" };
    }, credential);
    expect(token.status, "the account gets a management token").toBe(200);

    await page.goto(`${apiUrl}/api/hypershell/v1/gateways`);
    const selector = isOpenShift
      ? ["network/public", "provider/aws"]
      : ["provider/kind"];
    const created = await page.evaluate(
      async (input) => {
        const response = await fetch("/api/hypershell/v1/gateways", {
          method: "POST",
          headers: {
            authorization: `Bearer ${input.accessToken}`,
            "content-type": "application/json",
          },
          body: JSON.stringify({
            name: input.name,
            placement: { selector: input.selector },
          }),
        });
        const text = await response.text();
        let id = "";
        try {
          id = (JSON.parse(text) as { id?: string }).id ?? "";
        } catch {
          // The status and body below explain the failure.
        }
        return { status: response.status, id, body: text.slice(0, 500) };
      },
      { accessToken: token.accessToken, name, selector },
    );
    expect(
      created.status,
      `the account creates a gateway: ${created.body}`,
    ).toBe(201);
    return created.id;
  } finally {
    await context.close();
  }
}

async function readServiceAccountStatus(api: APIRequestContext, id: string) {
  const response = await api.get(`${serviceAccountsPath}/${id}`);
  if (!response.ok()) return `HTTP ${String(response.status())}`;
  return ((await response.json()) as { status?: string }).status ?? "";
}

async function openServiceAccountRow(page: Page, name: string) {
  await page.goto("/platform-service-accounts");
  await page.getByLabel("Search by name, client ID, or subject").fill(name);
  const row = page
    .getByRole("row")
    .filter({ has: page.getByRole("link", { name, exact: true }) });
  await expect(row).toBeVisible({ timeout: pageTimeout });
  return row;
}

test.describe.configure({ mode: "serial" });
showTitleCardsWhenRecording();

let serviceAccount: CreatedServiceAccount | undefined;
let serviceAccountCredential: ServiceAccountCredential | undefined;
let serviceAccountGatewayId: string | undefined;

// The account is always deleted, even with E2E_SKIP_CLEANUP=1, because it
// holds a live client secret. Its own gateway goes first: the account cannot
// be deleted while it is that gateway's only owner.
test.afterAll(async ({ browser }) => {
  if (serviceAccount === undefined && serviceAccountGatewayId === undefined) {
    return;
  }
  const accountId = serviceAccount?.id;
  const accountGatewayId = serviceAccountGatewayId;
  await withSignedInPage(browser, async (page) => {
    if (accountGatewayId !== undefined) {
      const response = await page.request.delete(
        `/api/hypershell/v1/gateways/${accountGatewayId}`,
      );
      expect(
        [200, 202, 204, 404],
        `account gateway cleanup failed with HTTP ${String(response.status())}`,
      ).toContain(response.status());
      await waitForGatewayGone(page.request, accountGatewayId);
    }
    if (accountId !== undefined) {
      const response = await page.request.delete(
        `${serviceAccountsPath}/${accountId}`,
      );
      expect(
        [202, 204, 404],
        `platform service account cleanup failed with HTTP ${String(response.status())}`,
      ).toContain(response.status());
    }
  });
});

test("creates a platform service account", async ({ page }) => {
  // WEB-PSA-09.01, WEB-PSA-11, PLAT-PSA-01
  test.setTimeout(serviceAccountReadyTimeout + 2 * pageTimeout + 30_000);
  await logIn(page);
  await page.goto("/platform-service-accounts");
  await page
    .getByRole("button", { name: "Create platform service account" })
    .click();
  const dialog = page.getByRole("dialog", {
    name: "Create platform service account",
  });
  // getByLabel would match the label text, which includes the required
  // asterisk; the accessible name does not.
  await dialog
    .getByRole("textbox", { name: "Name", exact: true })
    .fill(serviceAccountName);
  await dialog
    .getByRole("textbox", { name: "Description", exact: true })
    .fill("Created by the live console e2e suite.");
  const createResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      new URL(response.url()).pathname === serviceAccountsPath,
  );
  await dialog.getByRole("button", { name: "Create", exact: true }).click();
  const response = await createResponse;
  expect(response.status(), "platform service account create status").toBe(201);
  const created = (await response.json()) as ServiceAccountSecretResponse;
  const { id, client_id } = created;
  serviceAccount = { id, client_id };
  serviceAccountCredential = credentialFrom(created);
  expect(client_id).toMatch(/^hs-psa-/u);

  // The one-time secret dialog shows the client ID the API returned.
  const secretDialog = page.getByRole("dialog", {
    name: `Platform service account ${serviceAccountName} created`,
  });
  await expect(secretDialog).toBeVisible();
  await expect(
    secretDialog.getByRole("textbox", { name: "Client ID" }),
  ).toHaveValue(client_id);
  await secretDialog.getByRole("button", { name: "Done" }).click();
  await expect(secretDialog).toBeHidden();

  // Granting needs a ready account (PLAT-PSA-09).
  await expect
    .poll(async () => readServiceAccountStatus(page.request, id), {
      message: `${serviceAccountName} must become ready`,
      timeout: serviceAccountReadyTimeout,
      intervals: [2_000, 5_000],
    })
    .toBe("ready");
  const row = await openServiceAccountRow(page, serviceAccountName);
  await expect(row.getByText("Ready", { exact: true })).toBeVisible({
    timeout: pageTimeout,
  });
});

test("edits the platform service account", async ({ page }) => {
  // WEB-PSA-12
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (serviceAccount === undefined) return;
  const description = `Edited by the live console e2e suite ${runId}.`;
  const costCenter = `cc-e2e-${runId}`;
  await logIn(page);
  await openServiceAccountDetail(page, serviceAccount.id);
  await chooseServiceAccountAction(page, "Edit");
  const dialog = page.getByRole("dialog", {
    name: `Edit ${serviceAccountName}`,
  });
  await dialog
    .getByRole("textbox", { name: "Description", exact: true })
    .fill(description);
  await dialog
    .getByRole("textbox", { name: "Cost center", exact: true })
    .fill(costCenter);
  await dialog.getByRole("button", { name: "Save", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(
    page.getByText(`Platform service account ${serviceAccountName} updated`),
  ).toBeVisible();
  // The Details tab shows the new values.
  await expect(page.getByText(description, { exact: true })).toBeVisible();
  await expect(page.getByText(costCenter, { exact: true })).toBeVisible();
});

test("regenerates the platform service account's secret", async ({ page }) => {
  // WEB-PSA-13.01, WEB-PSA-13.02, WEB-PSA-11.04
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (serviceAccount === undefined) return;
  const { id, client_id: clientId } = serviceAccount;
  await logIn(page);
  await openServiceAccountDetail(page, id);
  await chooseServiceAccountAction(page, "Regenerate secret");
  // The title also carries a hidden "Warning alert:" prefix.
  const confirm = page.getByRole("dialog", {
    name: `Regenerate the secret of ${serviceAccountName}?`,
  });
  await expect(
    confirm.getByText(/The current secret stops working immediately/u),
  ).toBeVisible();
  const regenerateResponse = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      new URL(response.url()).pathname ===
        `${serviceAccountsPath}/${id}/regenerate_secret`,
  );
  await confirm
    .getByRole("button", { name: "Regenerate secret", exact: true })
    .click();
  const response = await regenerateResponse;
  expect(response.status(), "regenerate secret status").toBe(200);
  // The old secret stopped working; later tests use the new one.
  serviceAccountCredential = credentialFrom(
    (await response.json()) as ServiceAccountSecretResponse,
  );

  const secretDialog = page.getByRole("dialog", {
    name: `New client secret for ${serviceAccountName}`,
  });
  await expect(secretDialog).toBeVisible();
  await expect(
    secretDialog.getByText(/The previous secret has stopped working/u),
  ).toBeVisible();
  await expect(
    secretDialog.getByRole("textbox", { name: "Client ID" }),
  ).toHaveValue(clientId);
  await secretDialog.getByRole("button", { name: "Done" }).click();
  await expect(secretDialog).toBeHidden();
});

test("adds and removes an owner of the platform service account", async ({
  page,
}) => {
  // WEB-PSA-18, WEB-PSA-19
  test.setTimeout(directoryTimeout + 2 * pageTimeout + 30_000);
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (serviceAccount === undefined) return;
  const { id } = serviceAccount;
  await logIn(page);
  await waitForOwnerDirectoryUser(page.request, id, devUsername);
  await openServiceAccountDetail(page, id);
  await page.getByRole("tab", { name: "Owners" }).click();

  await page.getByRole("button", { name: "Add owner" }).click();
  const dialog = page.getByRole("dialog", {
    name: `Add an owner to ${serviceAccountName}`,
  });
  await selectDirectoryUser(page, dialog, devUsername, undefined, "Person");
  await dialog.getByRole("button", { name: "Add owner" }).click();
  await expect(dialog).toBeHidden();
  await expect(
    page.getByText(`is now an owner of ${serviceAccountName}`),
  ).toBeVisible();
  const ownerRow = page
    .getByRole("row")
    .filter({ has: page.getByText(devUsername, { exact: true }) });
  await expect(ownerRow).toBeVisible({ timeout: pageTimeout });

  await ownerRow.getByRole("button", { name: /^Actions for /u }).click();
  await page.getByRole("menuitem", { name: "Remove owner" }).click();
  const confirm = page.getByRole("dialog", {
    name: new RegExp(`as an owner of ${serviceAccountName}\\?$`, "u"),
  });
  await confirm.getByRole("button", { name: "Remove owner" }).click();
  await expect(confirm).toBeHidden();
  await expect(
    page.getByText(`is no longer an owner of ${serviceAccountName}`),
  ).toBeVisible();
  await expect(ownerRow).toHaveCount(0, { timeout: pageTimeout });
});

test("grants a platform service account access by client ID", async ({
  page,
}) => {
  // WEB-ACC-02.02, WEB-ACC-04, WEB-ACC-12.02, WEB-ACC-13.01
  test.setTimeout(2 * pageTimeout + 60_000);
  const live = requireLiveGateway();
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (live === undefined || serviceAccount === undefined) return;
  const { client_id: clientId } = serviceAccount;
  await logIn(page);
  await openAccessTab(page, live.id);

  await page.getByRole("button", { name: "Grant access" }).click();
  const dialog = page.getByRole("dialog", { name: "Grant access" });
  await dialog
    .getByRole("button", { name: "Platform service account", exact: true })
    .click();
  // A pasted client ID is looked up directly instead of searched.
  await dialog
    .getByRole("combobox", { name: "Find a platform service account" })
    .fill(clientId);
  await expect(
    // Substring match: the success helper text also carries a hidden
    // status prefix for screen readers.
    dialog.getByText(`Found ${serviceAccountName}`),
  ).toBeVisible({ timeout: pageTimeout });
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

  // The row shows the account name with the marker, and the client ID.
  const row = accessRow(page, clientId);
  await expect(row).toBeVisible({ timeout: pageTimeout });
  await expect(row.getByText(serviceAccountName)).toBeVisible();
  await expect(row.getByText("Service account", { exact: true })).toBeVisible();
  await expect(
    row.getByRole("button", { name: /^Change gateway role:/u }),
  ).toHaveText("User");
});

test("filters the access table by subject type", async ({ page }) => {
  // WEB-ACC-02, WEB-ACC-03
  const live = requireLiveGateway();
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (live === undefined || serviceAccount === undefined) return;
  const { client_id: clientId } = serviceAccount;
  await logIn(page);
  await openAccessTab(page, live.id);
  const accountRow = accessRow(page, clientId);
  const ownerRow = accessRow(page, username);
  await expect(accountRow).toBeVisible({ timeout: pageTimeout });
  await expect(ownerRow).toBeVisible();

  const filterBy = async (choice: string) => {
    await page.getByRole("button", { name: "Filter by type" }).click();
    await page.getByRole("option", { name: choice, exact: true }).click();
  };
  await filterBy("Platform service accounts");
  await expect(accountRow).toBeVisible({ timeout: pageTimeout });
  await expect(ownerRow).toHaveCount(0);
  await filterBy("People");
  await expect(ownerRow).toBeVisible({ timeout: pageTimeout });
  await expect(accountRow).toHaveCount(0);
  await filterBy("All types");
  await expect(accountRow).toBeVisible({ timeout: pageTimeout });
  await expect(ownerRow).toBeVisible();
});

test("changes the platform service account's gateway role", async ({
  page,
}) => {
  // WEB-ACC-05
  const live = requireLiveGateway();
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (live === undefined || serviceAccount === undefined) return;
  const { client_id: clientId } = serviceAccount;
  await logIn(page);
  await openAccessTab(page, live.id);
  const row = accessRow(page, clientId);
  await expect(row).toBeVisible({ timeout: pageTimeout });
  const roleControl = row.getByRole("button", {
    name: `Change gateway role: ${serviceAccountName}`,
  });
  for (const role of ["Admin", "Owner"]) {
    await roleControl.click();
    await page.getByRole("option", { name: role, exact: true }).click();
    await expect(roleControl).toHaveText(role, { timeout: pageTimeout });
  }
});

test("removes the platform service account's access", async ({ page }) => {
  // WEB-ACC-06.02
  const live = requireLiveGateway();
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (live === undefined || serviceAccount === undefined) return;
  const { client_id: clientId } = serviceAccount;
  await logIn(page);
  await openAccessTab(page, live.id);

  const row = accessRow(page, clientId);
  await expect(row).toBeVisible({ timeout: pageTimeout });
  await row.getByRole("button", { name: /^Remove access:/u }).click();
  const confirm = page.getByRole("dialog", {
    name: `Remove access for ${serviceAccountName}?`,
  });
  await expect(
    confirm.getByText(/is a platform service account\./u),
  ).toBeVisible();
  await confirm.getByRole("button", { name: "Remove access" }).click();
  await expect(confirm).toBeHidden();
  await expect(accessRow(page, clientId)).toHaveCount(0, {
    timeout: pageTimeout,
  });
});

test("reports an unknown client ID in Grant access", async ({ page }) => {
  // WEB-ACC-12.04
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  await openAccessTab(page, live.id);
  const dialog = await openServiceAccountGrant(page);
  await dialog
    .getByRole("combobox", { name: "Find a platform service account" })
    .fill(unknownClientId);
  await expect(
    dialog.getByText(
      `No platform service account has the client ID ${unknownClientId}`,
    ),
  ).toBeVisible({ timeout: pageTimeout });
  await expect(
    dialog.getByRole("button", { name: "Grant access" }),
  ).toBeDisabled();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
});

test("disables the platform service account, refuses to grant it, and enables it", async ({
  page,
}) => {
  // WEB-PSA-14, WEB-ACC-12 (an account that is not ready cannot be granted)
  test.setTimeout(2 * serviceAccountReadyTimeout + 4 * pageTimeout);
  const live = requireLiveGateway();
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (live === undefined || serviceAccount === undefined) return;
  const { id, client_id: clientId } = serviceAccount;
  await logIn(page);
  await openServiceAccountDetail(page, id);
  await chooseServiceAccountAction(page, "Disable");
  const confirm = page.getByRole("dialog", {
    name: `Disable ${serviceAccountName}?`,
  });
  await confirm.getByRole("button", { name: "Disable", exact: true }).click();
  await expect(confirm).toBeHidden();
  // 200 reports the change as done; 202 as still being applied.
  await expect(
    page
      .getByText(`Platform service account ${serviceAccountName} disabled`)
      .or(page.getByText(`Disabling ${serviceAccountName} was accepted`))
      .first(),
  ).toBeVisible();
  await waitForServiceAccountStatus(page.request, id, "disabled");
  await openServiceAccountDetail(page, id);
  await expect(
    page.getByText(/It can't get new tokens\. Its gateway access/u),
  ).toBeVisible({ timeout: pageTimeout });

  // A disabled account is found but cannot be granted access.
  await openAccessTab(page, live.id);
  const dialog = await openServiceAccountGrant(page);
  await dialog
    .getByRole("combobox", { name: "Find a platform service account" })
    .fill(clientId);
  await expect(
    dialog.getByText("Disabled - enable it before granting access"),
  ).toBeVisible({ timeout: pageTimeout });
  await expect(
    dialog.getByRole("button", { name: "Grant access" }),
  ).toBeDisabled();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();

  // Enable has no confirmation.
  await openServiceAccountDetail(page, id);
  await chooseServiceAccountAction(page, "Enable");
  await expect(
    page
      .getByText(`Platform service account ${serviceAccountName} enabled`)
      .or(page.getByText(`Enabling ${serviceAccountName} was accepted`))
      .first(),
  ).toBeVisible();
  await waitForServiceAccountStatus(page.request, id, "ready");
});

test("refuses to delete the only owner of a gateway", async ({
  browser,
  page,
}) => {
  // WEB-PSA-15.01, PLAT-PSA-13
  test.setTimeout(provisionTimeout + 3 * pageTimeout + 60_000);
  expect(
    serviceAccountCredential,
    "the create test must keep the account's credential",
  ).toBeDefined();
  if (serviceAccountCredential === undefined) return;
  // A gateway the account creates has the account as its only owner.
  serviceAccountGatewayId = await createGatewayAsServiceAccount(
    browser,
    serviceAccountCredential,
    serviceAccountGatewayName,
  );
  expect(serviceAccountGatewayId).toBeTruthy();

  await logIn(page);
  const row = await openServiceAccountRow(page, serviceAccountName);
  await row
    .getByRole("button", { name: `Actions for ${serviceAccountName}` })
    .click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  const blocked = page.getByRole("dialog", {
    name: `${serviceAccountName} can't be deleted yet`,
  });
  await expect(blocked).toBeVisible({ timeout: pageTimeout });
  await expect(
    blocked.getByText(`${serviceAccountName} is the only owner of 1 gateway`),
  ).toBeVisible();
  await expect(
    blocked.getByText(serviceAccountGatewayName, { exact: true }),
  ).toBeVisible();
  await expect(
    blocked.getByRole("button", { name: "Delete", exact: true }),
  ).toHaveCount(0);
  // The header X is also named Close; the footer action is the last one.
  await blocked.getByRole("button", { name: "Close" }).last().click();
  await expect(blocked).toBeHidden();

  // Remove the account's gateway so the account can be deleted next. A
  // platform admin can delete any gateway.
  const response = await page.request.delete(
    `/api/hypershell/v1/gateways/${serviceAccountGatewayId}`,
  );
  expect(
    [200, 202, 204, 404],
    `account gateway delete failed with HTTP ${String(response.status())}`,
  ).toContain(response.status());
  await waitForGatewayGone(page.request, serviceAccountGatewayId);
  serviceAccountGatewayId = undefined;
});

test("deletes the platform service account", async ({ page }) => {
  // WEB-PSA-15.03
  test.setTimeout(serviceAccountReadyTimeout + 2 * pageTimeout + 30_000);
  expect(
    serviceAccount,
    "the create test must create a platform service account",
  ).toBeDefined();
  if (serviceAccount === undefined) return;
  const { id } = serviceAccount;
  await logIn(page);
  const row = await openServiceAccountRow(page, serviceAccountName);
  await row
    .getByRole("button", { name: `Actions for ${serviceAccountName}` })
    .click();
  await page.getByRole("menuitem", { name: "Delete" }).click();

  // With no gateway role left, the account gets the plain confirmation.
  const dialog = page.getByRole("dialog", {
    name: `Permanently delete ${serviceAccountName}?`,
  });
  const confirm = dialog.getByRole("button", {
    name: "Delete",
    exact: true,
  });
  await expect(confirm).toBeEnabled({ timeout: pageTimeout });
  await confirm.click();
  await expect(dialog).toBeHidden();
  // 204 reports the deletion as done; 202 reports it as in progress.
  await expect(
    page
      .getByText(`Platform service account ${serviceAccountName} deleted`)
      .or(page.getByText(`${serviceAccountName} is being deleted`)),
  ).toBeVisible({ timeout: pageTimeout });
  await expect
    .poll(async () => readServiceAccountStatus(page.request, id), {
      message: `${serviceAccountName} must be gone after the deletion`,
      timeout: serviceAccountReadyTimeout,
      intervals: [2_000, 5_000],
    })
    .toBe("HTTP 404");
  serviceAccount = undefined;
});
