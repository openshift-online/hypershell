import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { Script } from "node:vm";

import { transformWithOxc } from "vite";
import { describe, expect, it } from "vitest";

const workerPath = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  "hsctl-worker.ts",
);

/*
 * The worker is created with `new Worker(new URL(...))` and no `type`, so it is
 * a classic worker. A production build bundles it into one self-contained
 * script, but the Vite dev server serves the transpiled file as is. Module-only
 * syntax (`import`, `export`, even the `export {}` an erased `import type`
 * leaves behind, `import.meta`, top-level `await`) is a syntax error in a
 * classic script, so the worker would fail before it loads the runtime, and
 * the WEB-TERM-14.02 journey (a built runtime in `HSCTL_RUNTIME_DIR` must load)
 * could never pass. Compile the dev server's transform output (Vite's Oxc
 * transform) as a classic script.
 */
async function compileAsClassicScript(source: string): Promise<void> {
  const { code } = await transformWithOxc(source, "hsctl-worker.ts");
  new Script(code, { filename: "hsctl-worker.js" });
}

describe("hsctl worker script", () => {
  // Verifies: WEB-TERM-10, WEB-TERM-14.02
  it("transpiles to a classic script", async () => {
    await expect(
      compileAsClassicScript(readFileSync(workerPath, "utf8")),
    ).resolves.toBeUndefined();
  });

  it.each([
    ["a value import", 'import { b } from "./b";\nconsole.log(b);'],
    ["an erased type import", 'import type { A } from "./a";\nlet a: A;'],
    ["an export", "export const c = 1;"],
    ["import.meta", "console.log(import.meta.url);"],
    ["top-level await", "await Promise.resolve();"],
  ])("rejects %s", async (_label, source) => {
    await expect(compileAsClassicScript(source)).rejects.toThrow(SyntaxError);
  });
});
