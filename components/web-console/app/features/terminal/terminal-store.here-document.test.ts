import { describe, expect, it, vi } from "vitest";

import { hereDocumentBodyByteLimit } from "../../application/terminal/here-document";
import type { TerminalLine } from "../../application/terminal/terminal-history";
import {
  createFakeTerminal,
  type FakeRuntimeScript,
} from "../../application/terminal/testing/fake-terminal";
import {
  addRecallEntry,
  createTerminalStore,
  type TerminalRecallEntry,
} from "./terminal-store";

const manifest = [
  "apiVersion: hypershell.io/v1alpha1",
  "kind: Repository",
  "metadata:",
  "  name: app",
];

async function setup(script: FakeRuntimeScript = {}) {
  const terminal = createFakeTerminal(script);
  const store = createTerminalStore({
    onGatewayStateMayHaveChanged: vi.fn(),
    operations: terminal.operations,
  });
  store.setSession({ identity: "ada", status: "signed-in" });
  store.open();
  await settle();
  return { store, terminal };
}

async function settle() {
  for (let index = 0; index < 5; index += 1) {
    await Promise.resolve();
  }
}

/** The log as `kind:text` strings, with notices as `notice:<kind>`. */
function logLines(lines: readonly TerminalLine[]): string[] {
  return lines.map((line) =>
    line.kind === "notice"
      ? `notice:${line.notice.kind}`
      : `${line.kind}:${line.text}`,
  );
}

function paste(
  store: Awaited<ReturnType<typeof setup>>["store"],
  text: string,
  value = "",
) {
  return store.paste({
    selectionEnd: value.length,
    selectionStart: value.length,
    text,
    value,
  });
}

describe("terminal store here-documents", () => {
  // Verifies: WEB-TERM-15.01
  it("collects a pasted block and runs it once on Enter with the body as standard input", async () => {
    const { store, terminal } = await setup({
      respond: () => ({
        exitCode: 0,
        mutated: true,
        stderr: "",
        stdout: "repository/app created\n",
      }),
    });

    const outcome = paste(
      store,
      `hsctl apply -f - <<'EOF'\r\n${manifest.join("\r\n")}\r\nEOF\r\n`,
    );

    expect(outcome).toEqual({ cursor: 3, kind: "edit", value: "EOF" });
    expect(store.getSnapshot().hereDocument).toMatchObject({
      bodyLines: manifest,
      commandLine: "hsctl apply -f - <<'EOF'",
      delimiter: "EOF",
      kind: "collecting",
    });
    expect(terminal.runtime.calls).toHaveLength(0);

    expect(store.submit("EOF")).toBe(true);
    await settle();

    expect(terminal.runtime.calls).toEqual([["apply", "-f", "-"]]);
    expect(terminal.runtime.stdins).toEqual([`${manifest.join("\n")}\n`]);
    expect(store.getSnapshot().hereDocument).toBeNull();
    expect(logLines(store.getSnapshot().history.lines)).toEqual([
      "command:hsctl apply -f - <<'EOF'",
      ...manifest.map((line) => `here-document:${line}`),
      "here-document:EOF",
      "output:repository/app created",
    ]);
  });

  // Verifies: WEB-TERM-15.02
  it("runs a typed block only after the delimiter line", async () => {
    const { store, terminal } = await setup();

    expect(store.submit("apply -f - <<EOF")).toBe(true);
    expect(store.getSnapshot().hereDocument).toMatchObject({
      delimiter: "EOF",
      kind: "collecting",
      quoted: false,
    });
    store.submit("kind: Repository");
    store.submit("metadata: {}");
    await settle();
    expect(terminal.runtime.calls).toHaveLength(0);

    store.submit("EOF");
    await settle();
    expect(terminal.runtime.calls).toEqual([["apply", "-f", "-"]]);
    expect(terminal.runtime.stdins).toEqual([
      "kind: Repository\nmetadata: {}\n",
    ]);
  });

  // Verifies: WEB-TERM-15.03, WEB-TERM-13
  it("refuses an unquoted body with expansion characters and runs a quoted one unchanged", async () => {
    const { store, terminal } = await setup();

    store.submit("hsctl apply -f - <<EOF");
    store.submit("name: $NAME");
    store.submit("EOF");
    await settle();

    expect(terminal.runtime.calls).toHaveLength(0);
    expect(logLines(store.getSnapshot().history.lines).at(-1)).toBe(
      "notice:here-document-expansion",
    );
    const refusal = terminal.probes.at(-1);
    expect(refusal?.name).toBe("terminal.command.refused");
    expect(refusal?.fields).toEqual({ reason: "here-document-expansion" });
    // Probes carry only the refusal reason, never the body (WEB-TERM-13).
    expect(JSON.stringify(terminal.probes)).not.toContain("$NAME");
    expect(store.getSnapshot().hereDocument).toBeNull();

    store.submit("hsctl apply -f - <<'EOF'");
    store.submit("name: $NAME");
    store.submit("EOF");
    await settle();
    expect(terminal.runtime.stdins).toEqual(["name: $NAME\n"]);
  });

  // Verifies: WEB-TERM-15.04
  it.each([
    "hsctl apply -f - <<-EOF",
    "hsctl apply -f - <<A <<B",
    "hsctl apply -f - <<<x",
  ])("refuses %s and names the supported forms", async (line) => {
    const { store, terminal } = await setup();

    store.submit(line);
    await settle();

    expect(store.getSnapshot().hereDocument).toBeNull();
    expect(terminal.runtime.calls).toHaveLength(0);
    expect(logLines(store.getSnapshot().history.lines)).toEqual([
      `command:${line}`,
      "notice:here-document-forms",
    ]);
    expect(terminal.probes.at(-1)?.fields).toEqual({
      reason: "unsupported-here-document",
    });
  });

  // Verifies: WEB-TERM-15.05
  it("discards a here-document whose body grows past 256 KiB", async () => {
    const { store, terminal } = await setup();
    store.submit("apply -f - <<'EOF'");

    const outcome = paste(
      store,
      `${"x".repeat(hereDocumentBodyByteLimit)}\nmore\n`,
    );
    await settle();

    expect(outcome).toEqual({ cursor: 0, kind: "edit", value: "" });
    expect(store.getSnapshot().hereDocument).toBeNull();
    expect(terminal.runtime.calls).toHaveLength(0);
    expect(logLines(store.getSnapshot().history.lines)).toEqual([
      "command:apply -f - <<'EOF'",
      "notice:here-document-too-large",
    ]);
    expect(store.getSnapshot().announcement).toMatchObject({
      kind: "paste-refused",
      reason: "too-large",
    });
  });

  // Verifies: WEB-TERM-15.05
  it("discards a typed body line that crosses the limit", async () => {
    const { store, terminal } = await setup();
    store.submit("apply -f - <<'EOF'");

    store.submit("y".repeat(hereDocumentBodyByteLimit));
    await settle();

    expect(store.getSnapshot().hereDocument).toBeNull();
    expect(terminal.runtime.calls).toHaveLength(0);
    expect(logLines(store.getSnapshot().history.lines).at(-1)).toBe(
      "notice:here-document-too-large",
    );
  });

  // Verifies: WEB-TERM-15.06
  it("cancels the here-document with Ctrl+C and sends nothing", async () => {
    const { store, terminal } = await setup();
    store.submit("apply -f - <<'EOF'");
    store.submit("kind: Repository");

    store.interrupt("metadata:");
    await settle();

    expect(store.getSnapshot().hereDocument).toBeNull();
    expect(terminal.runtime.calls).toHaveLength(0);
    expect(logLines(store.getSnapshot().history.lines)).toEqual([
      "command:apply -f - <<'EOF'",
      "here-document:kind: Repository",
      "here-document:metadata:",
      "notice:interrupted",
    ]);
  });

  // Verifies: WEB-TERM-15.07, WEB-TERM-07
  it("recalls the whole block as one entry and runs it again with the same body", async () => {
    const { store, terminal } = await setup();
    store.submit("apply -f - <<'EOF'");
    store.submit("a: 1");
    store.submit("b: 2");
    store.submit("EOF");
    await settle();

    const recall = store.getSnapshot().commandHistory;
    expect(recall).toEqual([
      {
        hereDocument: {
          bodyBytes: 10,
          bodyLines: ["a: 1", "b: 2"],
          delimiter: "EOF",
        },
        line: "apply -f - <<'EOF'",
      },
    ]);

    store.recall(recall[0] ?? null);
    expect(store.getSnapshot().hereDocument).toMatchObject({
      body: { bodyLines: ["a: 1", "b: 2"], delimiter: "EOF" },
      kind: "recalled",
    });
    store.submit("apply -f - <<'EOF'");
    await settle();

    expect(terminal.runtime.calls).toEqual([
      ["apply", "-f", "-"],
      ["apply", "-f", "-"],
    ]);
    expect(terminal.runtime.stdins).toEqual(["a: 1\nb: 2\n", "a: 1\nb: 2\n"]);
    expect(store.getSnapshot().commandHistory).toHaveLength(1);
  });

  // Verifies: WEB-TERM-15.07
  it("discards a recalled body when the line no longer opens that here-document", async () => {
    const { store, terminal } = await setup();
    store.submit("apply -f - <<'EOF'");
    store.submit("a: 1");
    store.submit("EOF");
    await settle();

    store.recall(store.getSnapshot().commandHistory[0] ?? null);
    store.submit("apply -f - <<'END'");
    await settle();

    expect(terminal.runtime.calls).toHaveLength(1);
    expect(store.getSnapshot().hereDocument).toMatchObject({
      bodyLines: [],
      delimiter: "END",
      kind: "collecting",
    });

    store.interrupt("");
    store.recall(store.getSnapshot().commandHistory[0] ?? null);
    store.recall(null);
    expect(store.getSnapshot().hereDocument).toBeNull();
  });

  // Verifies: WEB-TERM-15.08
  it("refuses a paste that holds a second command and keeps the pending block", async () => {
    const { store, terminal } = await setup();
    store.submit("apply -f - <<'EOF'");
    store.submit("a: 1");
    const before = store.getSnapshot().hereDocument;

    const outcome = paste(store, "b: 2\nEOF\nhsctl list gateways\n");

    expect(outcome).toEqual({ kind: "refused" });
    expect(store.getSnapshot().hereDocument).toBe(before);
    expect(terminal.runtime.calls).toHaveLength(0);
    expect(store.getSnapshot().announcement).toMatchObject({
      kind: "paste-refused",
      reason: "multiple-commands",
    });
    expect(logLines(store.getSnapshot().history.lines).at(-1)).toBe(
      "notice:paste-multiple-commands",
    );
  });

  // Verifies: WEB-TERM-15.08
  it("refuses a pasted block at the $ prompt that is followed by a second command", async () => {
    const { store, terminal } = await setup();

    const outcome = paste(
      store,
      "apply -f - <<'EOF'\nx: 1\nEOF\nhsctl list gateways\n",
    );

    expect(outcome).toEqual({ kind: "refused" });
    expect(store.getSnapshot().hereDocument).toBeNull();
    expect(terminal.runtime.calls).toHaveLength(0);
  });

  // Verifies: WEB-TERM-15
  it("stays at the continuation prompt when a paste ends before the delimiter line", async () => {
    const { store } = await setup();

    const outcome = paste(store, "apply -f - <<'EOF'\nline1\nline2");

    expect(outcome).toEqual({ cursor: 0, kind: "edit", value: "" });
    expect(store.getSnapshot().hereDocument).toMatchObject({
      bodyLines: ["line1", "line2"],
      kind: "collecting",
    });
  });

  // Verifies: WEB-TERM-06
  it("clears a pending here-document when the session identity changes", async () => {
    const { store } = await setup();
    store.submit("apply -f - <<'EOF'");
    expect(store.getSnapshot().hereDocument).not.toBeNull();

    store.setSession({ identity: "grace", status: "signed-in" });

    expect(store.getSnapshot().hereDocument).toBeNull();
  });

  // Verifies: WEB-TERM-15
  it("refuses a pasted block while a command runs", async () => {
    const { store, terminal } = await setup({ respond: () => "forever" });
    store.submit("list gateways");
    expect(store.getSnapshot().running).not.toBeNull();

    const outcome = paste(store, "apply -f - <<'EOF'\nkind: Repository\nEOF");

    expect(outcome).toEqual({ kind: "refused" });
    expect(store.getSnapshot().hereDocument).toBeNull();
    expect(terminal.runtime.calls).toEqual([["list", "gateways"]]);
  });
});

describe("addRecallEntry", () => {
  // Verifies: WEB-TERM-07
  it("drops the oldest entries once here-document bodies pass 4 MiB", () => {
    const body = (index: number) => ({
      bodyBytes: 1024 * 1024,
      bodyLines: [String(index)],
      delimiter: "EOF",
    });
    let recall: readonly TerminalRecallEntry[] = [];
    for (let index = 0; index < 6; index += 1) {
      recall = addRecallEntry(recall, {
        hereDocument: body(index),
        line: `apply -f - <<'EOF' # ${String(index)}`,
      });
    }

    const total = recall.reduce(
      (sum, entry) => sum + (entry.hereDocument?.bodyBytes ?? 0),
      0,
    );
    expect(total).toBeLessThanOrEqual(4 * 1024 * 1024);
    expect(recall.at(-1)?.hereDocument?.bodyLines).toEqual(["5"]);
    expect(recall[0]?.hereDocument?.bodyLines).toEqual(["2"]);
  });
});
