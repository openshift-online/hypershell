// TEMPORARY diagnostic: surfaces web-console gate failures as a test failure
// so they appear as CI annotations. Remove before review.
import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { it } from "vitest";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const bin = (name) => path.join(root, "node_modules", ".bin", name);

function run(command, args) {
  try {
    return execFileSync(command, args, {
      cwd: root,
      encoding: "utf8",
      maxBuffer: 64 * 1024 * 1024,
      stdio: "pipe",
    });
  } catch (error) {
    return `${error.stdout ?? ""}`;
  }
}

it("reports web-console gate diagnostics", () => {
  let lint = "";
  try {
    const results = JSON.parse(
      run(bin("eslint"), ["app", "shared", "--format", "json"]),
    );
    lint = results
      .flatMap((result) =>
        result.messages.map(
          (m) =>
            `${path.basename(result.filePath)}:${m.line}:${m.column} ${m.ruleId} ${m.message.slice(0, 80)}`,
        ),
      )
      .slice(0, 25)
      .join("\n");
  } catch (error) {
    lint = `eslint parse failed ${String(error).slice(0, 200)}`;
  }
  run(bin("prettier"), ["--write", "app", "shared"]);
  const diff = run("git", ["diff", "--no-color", "-U0", "--", "app", "shared"])
    .split("\n")
    .filter((line) => !/^(index |--- |\+\+\+ )/u.test(line))
    .map((line) =>
      line.startsWith("diff --git")
        ? `FILE ${line.split(" b/")[1] ?? line}`
        : line,
    )
    .join("\n");
  throw new Error(`GATEDIAG\n${lint}\n=====DIFF=====\n${diff}\n=====END=====`);
}, 900_000);
