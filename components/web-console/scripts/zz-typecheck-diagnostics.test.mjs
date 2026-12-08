// TEMPORARY diagnostic: surfaces TypeScript errors as a test failure so
// they appear as CI annotations. Remove before review.
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { it } from "vitest";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const bin = (name) => path.join(root, "node_modules", ".bin", name);

function run(command, args) {
  try {
    execFileSync(command, args, {
      cwd: root,
      encoding: "utf8",
      maxBuffer: 64 * 1024 * 1024,
      stdio: "pipe",
    });
    return "";
  } catch (error) {
    return `${error.stdout ?? ""}\n${error.stderr ?? ""}`;
  }
}

it("reports TypeScript diagnostics", () => {
  const output = [
    run(bin("react-router"), ["typegen"]),
    run(bin("tsc"), ["-p", "tsconfig.app.json", "--noEmit", "--pretty", "false"]),
    run(bin("tsc"), ["-p", "tsconfig.test.json", "--noEmit", "--pretty", "false"]),
  ].join("\n");
  const errors = [
    ...new Set(output.split("\n").filter((line) => line.includes("error"))),
  ];
  if (errors.length > 0) {
    throw new Error(`TSDIAG ${errors.length}\n${errors.join("\n")}`);
  }
}, 600_000);
