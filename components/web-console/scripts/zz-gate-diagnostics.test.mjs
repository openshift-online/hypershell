// TEMPORARY diagnostic: surfaces web-console gate failures as a test failure
// so they appear as CI annotations. Remove before review.
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { it } from "vitest";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const bin = (name) => path.join(root, "node_modules", ".bin", name);
const files = [
  "app/features/platform-service-accounts",
  "app/features/shell/application-shell.tsx",
  "app/features/shell/application-shell.test.tsx",
];

function run(label, command, args) {
  try {
    execFileSync(command, args, {
      cwd: root,
      encoding: "utf8",
      maxBuffer: 64 * 1024 * 1024,
      stdio: "pipe",
    });
    return `### ${label} OK`;
  } catch (error) {
    const text = `${error.stdout ?? ""}\n${error.stderr ?? ""}`;
    return `### ${label} FAILED\n${text.slice(0, 6000)}`;
  }
}

it("reports web-console gate diagnostics", () => {
  const prettier = run("prettier", bin("prettier"), ["--check", ...files]);
  const lint = run("eslint", bin("eslint"), [...files, "--max-warnings=0"]);
  const typegen = run("typegen", bin("react-router"), ["typegen"]);
  const tscApp = run("tsc app", bin("tsc"), [
    "--project",
    "tsconfig.app.json",
    "--noEmit",
  ]);
  const tscTest = run("tsc test", bin("tsc"), [
    "--project",
    "tsconfig.test.json",
    "--noEmit",
  ]);
  throw new Error(
    `GATEDIAG\n${prettier}\n${lint}\n${typegen}\n${tscApp}\n${tscTest}\n=====END=====`,
  );
}, 900_000);
