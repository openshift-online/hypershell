import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { expect, test } from "@playwright/test";

import {
  logIn,
  readGateway,
  signInToOpenShellConsole,
} from "../support/console";
import { requireLiveGateway } from "../support/live-gateway";
import {
  consoleTimeout,
  gatewayVersionTimeout,
  mode,
  pageTimeout,
  password,
  placementRadioName,
  username,
} from "../support/settings";
import { showTitleCardsWhenRecording } from "../support/title-card";

// The provisioning form, the published OpenShell console, and the placement
// and CLI choices of the gateway console-setup provisioned.

showTitleCardsWhenRecording();

test("validates required provisioning fields", async ({ page }) => {
  test.skip(mode !== "long", "extended form validation runs in long mode");
  await logIn(page);
  await page.getByRole("link", { name: "Create a gateway" }).click();
  // WEB-PLC-06: the required helpers show before submit, and Provision gateway
  // stays disabled until the required values are entered.
  await expect(page.getByText("This field is required.").first()).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Provision gateway" }),
  ).toBeDisabled();
});

test("opens the published OpenShell console", async ({ page }) => {
  test.setTimeout(consoleTimeout + 60_000);
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  let consoleAddress = "";
  await expect
    .poll(
      async () => {
        consoleAddress =
          (await readGateway(page.request, live.id)).console_address ?? "";
        return consoleAddress;
      },
      { timeout: consoleTimeout, intervals: [2_000, 5_000] },
    )
    .not.toBe("");

  await page.goto(`/gateways/${live.id}`);
  await expect(
    page.getByRole("link", {
      name: `Open console for ${live.name} in a new tab`,
    }),
  ).toHaveAttribute("href", consoleAddress);

  const consolePage = await page.context().newPage();
  await signInToOpenShellConsole(
    consolePage,
    consoleAddress,
    username,
    password,
  );
  await expect(
    consolePage.getByText("Cannot reach the OpenShell gateway"),
  ).toBeHidden();
  await consolePage.goto(`${consoleAddress}/workspaces`);
  await expect(
    consolePage.getByRole("heading", { name: /workspaces/iu }),
  ).toBeVisible();
  await consolePage.close();
});

test("shows placement and CLI installation choices", async ({ page }) => {
  test.setTimeout(gatewayVersionTimeout + pageTimeout + 30_000);
  const live = requireLiveGateway();
  if (live === undefined) return;
  await logIn(page);
  await page.goto("/gateways/new");
  await expect(
    page.getByRole("radio", { name: placementRadioName }),
  ).toBeVisible();
  await page.goto(`/gateways/${live.id}`);
  let installVersion = "";
  await expect
    .poll(
      async () => {
        installVersion =
          (await readGateway(page.request, live.id)).gateway_version ?? "";
        return installVersion;
      },
      {
        timeout: gatewayVersionTimeout,
        intervals: [2_000, 5_000],
      },
    )
    .not.toBe("");
  await page.getByRole("tab", { name: "Connection" }).click();
  const docs = page.getByRole("link", {
    name: /^View installation documentation/iu,
  });
  await expect(docs).toHaveAttribute("href", /^https:\/\//u, {
    timeout: pageTimeout,
  });
  await expect(docs).toHaveAttribute("target", "_blank");
  await expect(docs).toHaveAttribute("rel", /noopener/u);
  const installStep = page.getByRole("button", {
    name: /^1 Install the OpenShell CLI/u,
  });
  await installStep.click();
  await expect(installStep).toHaveAttribute("aria-expanded", "true");

  // E2E-COV-05.01/05.04: the console must render the REAL, version-derived install
  // command, not a pinned constant. Scrape the exact text the UI hands the operator
  // by reading the copy button's clipboard payload, then assert it equals the shared
  // fixture (the same file the Go merge-gate phase asserts against) with the live
  // installer version substituted. This reads the actual rendered command, so UI
  // drift (unlike a Go-to-Go comparison) is caught here.
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  expect(installVersion, "gateway reported a reconciled version").not.toBe("");
  const expectedInstallerVersion = installVersion.startsWith("v")
    ? installVersion
    : `v${installVersion}`;
  const copyInstall = page.getByRole("button", {
    name: "Copy command for step 1, Install the OpenShell CLI",
  });
  await expect(copyInstall).toBeVisible({ timeout: pageTimeout });
  await copyInstall.click();
  const renderedInstall = await page.evaluate(() =>
    navigator.clipboard.readText(),
  );
  const fixture = readFileSync(
    fileURLToPath(
      new URL(
        "../../../../packages/gateway-management-ui/src/gateways/ui-install-command.golden",
        import.meta.url,
      ),
    ),
    "utf8",
  ).replace(/\n$/u, "");
  const expectedCommand = fixture.replaceAll(
    "__OPENSHELL_INSTALLER_VERSION__",
    expectedInstallerVersion,
  );
  expect(renderedInstall).toBe(expectedCommand);
});
