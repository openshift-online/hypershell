// Browser setup only. The console calls its own BFF and HyperShell API.
const fs = require("node:fs");
const path = require("node:path");

const crypto = require("node:crypto");
const net = require("node:net");
const d = path.join(process.env.XDG_RUNTIME_DIR, "hsfull");
const read = (file) => fs.readFileSync(path.join(d, file), "utf8");
const origin = "https://console.hypershell.localhost";
const keycloak = "https://keycloak.hypershell.localhost";
const ip = read("address").trim();
if (!net.isIPv4(ip)) throw Error("Missing local gateway address");
const target = JSON.parse(read("target.json"));
if (!net.isIPv4(target.ip)) throw Error();
const pin = ["tls.crt", "gateway.crt", "edge.crt"]
  .map((file) =>
    crypto
      .createHash("sha256")
      .update(
        new crypto.X509Certificate(read(file)).publicKey.export({
          type: "spki",
          format: "der",
        }),
      )
      .digest("base64"),
  )
  .join(",");
const mapping = ["console", "keycloak", "api", "health"]
  .map((h) => "MAP " + h + ".hypershell.localhost " + ip)
  .concat(
    "MAP *.gw.localhost " + ip,
    "MAP *.apps.local-demo.hypershell.localhost " + target.ip + ":30445",
    "MAP sso.local-demo.hypershell.localhost " + target.ip + ":30444",
  )
  .join(",");
async function login(page) {
  await page.goto(origin + "/");
  if (new URL(page.url()).origin === keycloak) {
    const form = page.locator("#kc-form-login");
    if (new URL(await form.getAttribute("action")).origin !== keycloak)
      throw Error();
    await form.locator("[name=username]").fill("local-admin");
    await form.locator("[name=password]").fill(read("login"));
    await form.locator("#kc-login").click();
  }
  await page.waitForURL(origin + "/**");
  await page.goto(origin + "/gateways");
  await page
    .getByRole("link", {
      name: process.argv.includes("--exercise-restart")
        ? "restart-proof"
        : process.argv.includes("--lazy")
          ? "lazy-proof"
          : process.argv.includes("--proof")
            ? "services-proof"
            : "local-demo",
      exact: true,
    })
    .click();
  await page.getByRole("tab", { name: "Services", exact: true }).click();
}
module.exports = { target, pin, mapping, login, origin };
