// TEMPORARY diagnostic: surfaces web-console gate failures as a test failure
// so they appear as CI annotations. Remove before review.
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { it } from "vitest";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const bin = (name) => path.join(root, "node_modules", ".bin", name);

function run(label, command, args, env = {}) {
  try {
    execFileSync(command, args, {
      cwd: root,
      encoding: "utf8",
      env: { ...process.env, ...env },
      maxBuffer: 64 * 1024 * 1024,
      stdio: "pipe",
    });
    return "";
  } catch (error) {
    const text = `${error.message ?? ""}\n${error.stdout ?? ""}\n${error.stderr ?? ""}`;
    const lines = text.split("\n").filter((line) => line.trim().length > 0);
    return `### ${label} FAILED\n${lines.slice(-60).join("\n")}`;
  }
}

function i18nDiff() {
  const out = "/tmp/hypershell-diag-en.json";
  const failed = run("formatjs extract", bin("formatjs"), [
    "extract",
    "app/**/*.{ts,tsx}",
    "../../packages/gateway-management-ui/src/**/*.{ts,tsx}",
    "../../packages/operational-dashboard-ui/src/**/*.{ts,tsx}",
    "--out-file",
    out,
  ]);
  if (failed) {
    return failed;
  }
  const expected = readFileSync(out, "utf8");
  const actual = readFileSync(path.join(root, "locales/en.json"), "utf8");
  if (expected === actual) {
    return "";
  }
  const a = JSON.parse(actual);
  const e = JSON.parse(expected);
  const keys = new Set([...Object.keys(a), ...Object.keys(e)]);
  const diffs = [...keys]
    .filter((key) => JSON.stringify(a[key]) !== JSON.stringify(e[key]))
    .slice(0, 30)
    .map(
      (key) =>
        `${key}\n  catalog:   ${JSON.stringify(a[key])}\n  extracted: ${JSON.stringify(e[key])}`,
    );
  const firstLine = expected
    .split("\n")
    .findIndex((line, index) => line !== actual.split("\n")[index]);
  return `### i18n FAILED (first differing line ${firstLine + 1}: ${JSON.stringify(expected.split("\n")[firstLine])})\n${diffs.join("\n")}`;
}

it("reports web-console gate diagnostics", () => {
  const reports = [
    run("prettier", bin("prettier"), ["--check", "."]),
    run("eslint", bin("eslint"), [".", "--max-warnings=0", "-f", "unix"]),
    run("tsc mockups", bin("tsc"), [
      "--project",
      "../../specs/web-console/mockups/tsconfig.json",
      "--noEmit",
      "--pretty",
      "false",
    ]),
    i18nDiff(),
    run("build", bin("react-router"), ["build"]),
    run("storybook", bin("storybook"), [
      "build",
      "--output-dir",
      "/tmp/hypershell-diag-storybook",
    ], { STORYBOOK: "true" }),
  ].filter(Boolean);
  if (reports.length > 0) {
    throw new Error(`GATEDIAG\n${reports.join("\n")}`);
  }
}, 900_000);
