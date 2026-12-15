// Verifies: WEB-GLIS-29.01, WEB-GLIS-29.02, WEB-GLIS-29.03, WEB-GLIS-29.04, WEB-GLIS-29.05, WEB-GLIS-29.06
// Isolated Chrome profile. Never capture query strings, tokens, or form data.
const { createRequire } = require("node:module");
const path = require("node:path");
const fs = require("node:fs");
const { chromium, expect } = createRequire(
  path.resolve("components/web-console/package.json"),
)("@playwright/test");
const w = path.join(process.env.XDG_RUNTIME_DIR, "hsfull");
const full = require("./full-console.cjs");
const check =
  process.argv.includes("--check") || process.argv.includes("--managed-check");
const issuer = "https://sso.local-demo.hypershell.localhost:8444";
const gateway = process.argv.includes("--lazy")
  ? "lazy-proof"
  : process.argv.includes("--proof")
    ? "services-proof"
    : "local-demo";
const steps = new Map([
  ["/", "Application"],
  ["/oauth2/start", "OAuth2 Proxy · start"],
  ["/realms/local/protocol/openid-connect/auth", "Keycloak · authorize"],
  ["/realms/local/login-actions/authenticate", "Keycloak · sign in"],
  ["/oauth2/callback", "OAuth2 Proxy · callback"],
]);
let stage = "launch",
  browser;
async function run() {
  browser = await chromium.launch({
    channel: "chrome",
    headless: check || process.argv.includes("--smoke"),
    args: [
      "--ignore-certificate-errors-spki-list=" + full.pin,
      "--host-resolver-rules=" + full.mapping,
      "--no-proxy-server",
      "--disable-quic",
    ],
  });
  const ctx = await browser.newContext({
    viewport:
      check || process.argv.includes("--smoke")
        ? { width: 1440, height: 940 }
        : null,
    serviceWorkers: "block",
  });
  const page = await ctx.newPage();
  let callback = false;
  if (check)
    ctx.on("response", (response) => {
      if (response.request().resourceType() !== "document") return;
      const url = new URL(response.url());
      if (
        url.origin !== issuer &&
        !/^https:\/\/[a-z2-7]{16}\.apps\.local-demo\.hypershell\.localhost$/.test(
          url.origin,
        )
      )
        return;
      if (!steps.has(url.pathname)) return;
      if (url.pathname === "/oauth2/callback" && response.status() === 302)
        callback = true;
      console.log(response.status(), url.host, url.pathname);
    });
  async function fill(login) {
    const form = login.locator("form#kc-form-login");
    await form.waitFor({ timeout: 12000 });
    if (
      new URL(login.url()).origin !== issuer ||
      new URL(await form.getAttribute("action")).origin !==
        new URL(login.url()).origin
    )
      throw Error();
    await form.locator('[name="username"]').fill("tester");
    await form
      .locator('[name="password"]')
      .fill(fs.readFileSync(path.join(w, "test-password"), "utf8"));
  }
  if (!check) {
    ctx.on("page", (tab) =>
      tab.on("domcontentloaded", () => {
        if (new URL(tab.url()).origin === issuer)
          void fill(tab).catch(() => {});
      }),
    );
  }
  stage = "console";
  page.setDefaultTimeout(20000);
  await full.login(page);
  if (process.argv.includes("--restart")) {
    stage = "review restart";
    const execute = process.argv.includes("--exercise-restart");
    const sandbox = execute ? "docs-site" : "demo";
    const review = page.getByRole("button", {
      name: "Review restart for " + sandbox,
      exact: true,
    });
    await review.waitFor({ timeout: 45000 });
    await page.screenshot({
      path: path.join(w, "warning.png"),
      fullPage: true,
    });
    await review.click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toContainText("Downtime");
    await page.waitForTimeout(450);
    await page.screenshot({ path: path.join(w, "restart.png") });
    if (execute) {
      await dialog.getByRole("button", { name: "Cancel" }).click();
      await review.click();
      stage = "confirm restart";
      const started = Date.now();
      const response = page.waitForResponse(
        (r) =>
          new URL(r.url()).pathname.endsWith("/services/restart") &&
          r.request().method() === "POST",
      );
      await dialog
        .getByRole("button", { name: "Restart sandbox", exact: true })
        .click();
      console.log("restart response", (await response).status());
      stage = "restart status";
      await expect(dialog).not.toBeVisible();
      await page
        .getByText(/supervisor is ready|Could not verify the restart/)
        .first()
        .waitFor({ timeout: 195000 });
      console.log(
        "ready",
        await page.getByText(/supervisor is ready/).count(),
        "elapsed seconds",
        (Date.now() - started) / 1000,
      );
      await page.screenshot({ path: path.join(w, "restart-result.png") });
      await expect(page.getByText(/supervisor is ready/)).toBeVisible();
    }
    if (process.argv.includes("--smoke")) await browser.close();
    return;
  }
  stage = "inventory";
  const row = page
    .getByRole("row")

    .filter({ hasText: "web" })
    .first();
  if (process.argv.includes("--disable")) {
    stage = "disable exposure";
    const button = page.getByRole("button", {
      name: "Disable service exposure",
    });
    await button.click();
    await page.getByRole("button", { name: "Cancel", exact: true }).click();
    await button.click();
    await page
      .getByRole("button", { name: "Disable exposure", exact: true })
      .click();
    await page
      .getByRole("button", { name: "Enable service exposure" })
      .waitFor();
    console.log("Exposure disabled");
    await browser.close();
    return;
  }
  if (process.argv.includes("--enable")) {
    stage = "enable discovery";
    const tabs = await page.getByRole("tab").allTextContents();
    console.log(tabs);
    expect(tabs.indexOf("Services")).toBe(tabs.indexOf("Connection") + 1);
    const button = page.getByRole("button", {
      name: "Enable service exposure",
    });
    await button.waitFor();
    await page.screenshot({ path: path.join(w, "enable.png") });
    const result = page.waitForResponse(
      (r) =>
        new URL(r.url()).pathname ===
          new URL(page.url()).pathname.replace(
            "/gateways/",
            "/api/hypershell/v1/gateways/",
          ) && r.request().method() === "PATCH",
      { timeout: 210000 },
    );
    await button.click();
    console.log("Discovery status", (await result).status());
    await expect(
      page.getByText("Sandbox services", { exact: true }),
    ).toBeVisible({ timeout: 120000 });
    await browser.close();
    return;
  }
  if (check || process.argv.includes("--smoke")) await row.waitFor();
  console.log("Full operator console ready");
  if (process.argv.includes("--smoke")) {
    await page.screenshot({ path: path.join(w, "full.png") });
    await browser.close();
    return;
  }
  if (!check) return;
  const publish = row.getByRole("button", { name: "Make public" });
  const shot = async (p, name) =>
    p.screenshot({ path: path.join(w, name + ".png"), fullPage: true });
  if (check) {
    await shot(page, "console");
    stage = "filter";
    const search = page.getByPlaceholder("Search services");
    await search.fill("no-match");
    await expect(page.getByText("No matching services")).toBeVisible();
    await search.fill("");
    stage = "cancel";
    await publish.click();
    await page.getByRole("button", { name: "Cancel" }).click();
    await expect(publish).toBeFocused();
  }
  stage = "protected navigation";
  const popup = page.waitForEvent("popup");
  await row.getByRole("link").click();
  const demo = await popup;
  await fill(demo);
  stage = "sign in";
  await demo.locator("#kc-login").click();
  await expect(demo.getByText("Test User")).toBeVisible();
  stage = "WebSocket echo";
  await demo.getByRole("button", { name: "Send" }).click({ timeout: 8000 });
  await expect(demo.locator("#result")).toHaveText(
    gateway + ":Hello from the browser",
  );
  await shot(demo, "echo");
  await page.bringToFront();
  expect(callback).toBe(true);
  await expect(page.getByText("Browser redirects")).toHaveCount(0);
  stage = "public access";
  await publish.click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Make public" })
    .click();
  const protect = row.getByRole("button", { name: "Require login" });
  await expect(protect).toBeVisible({ timeout: 15000 });
  try {
    await demo.reload();
    await expect(demo.getByText(/Public access/)).toBeVisible();
    await expect(demo.getByText("Test User")).toHaveCount(0);
  } finally {
    await protect.click();
  }
  await expect(publish).toBeVisible({ timeout: 15000 });
  await page.setViewportSize({ width: 390, height: 844 });
  await shot(page, "mobile");
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
  await browser.close();
  console.log(
    "Managed sign-in, redirects, WebSocket, access controls and layout passed",
  );
}
run().catch(async () => {
  console.error("Preview failed during " + stage);
  await browser?.close();
  process.exitCode = 1;
});
