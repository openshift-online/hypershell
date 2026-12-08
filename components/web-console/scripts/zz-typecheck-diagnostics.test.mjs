// TEMPORARY diagnostic: surfaces web-console gate failures as a test failure
// so they appear as CI annotations. Remove before review.
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { it } from "vitest";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const bin = (name) => path.join(root, "node_modules", ".bin", name);

function run(label, command, args) {
  try {
    return execFileSync(command, args, {
      cwd: root,
      encoding: "utf8",
      maxBuffer: 64 * 1024 * 1024,
      stdio: "pipe",
    });
  } catch (error) {
    return `### ${label} FAILED\n${error.stdout ?? ""}\n${error.stderr ?? ""}`;
  }
}

it("reports web-console gate diagnostics", () => {
  const lint = run("eslint", bin("eslint"), [
    "app",
    "bff",
    "shared",
    "--max-warnings=0",
  ]);
  run("prettier write", bin("prettier"), ["--write", "app", "shared"]);
  const diff = run("git diff", "git", [
    "diff",
    "--no-color",
    "-U0",
    "--",
    "app",
    "shared",
  ]);
  throw new Error(`GATEDIAG\n${lint}\n=====DIFF=====\n${diff}\n=====END=====`);
}, 900_000);
