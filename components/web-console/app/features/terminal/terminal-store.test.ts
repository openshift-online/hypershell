import { describe, expect, it, vi } from "vitest";

import type { HsctlRunResult } from "../../application/terminal/terminal-operations";
import {
  createFakeTerminal,
  type FakeRuntimeScript,
} from "../../application/terminal/testing/fake-terminal";
import { createTerminalStore, maxRecalledCommands } from "./terminal-store";

function setup(script: FakeRuntimeScript = {}) {
  const terminal = createFakeTerminal(script);
  const onGatewayStateMayHaveChanged = vi.fn();
  const store = createTerminalStore({
    onGatewayStateMayHaveChanged,
    operations: terminal.operations,
  });
  store.setSession({ identity: "ada", status: "signed-in" });
  return { onGatewayStateMayHaveChanged, store, terminal };
}

async function settle() {
  for (let index = 0; index < 5; index += 1) {
    await Promise.resolve();
  }
}

describe("terminal store", () => {
  // Verifies: WEB-TERM-07
  it("keeps only the most recent lines for recall", async () => {
    const { store } = setup();
    store.open();
    await settle();

    for (let index = 0; index <= maxRecalledCommands; index += 1) {
      expect(store.submit(`get gateway g${String(index)}`)).toBe(true);
      await settle();
    }

    const recall = store.getSnapshot().commandHistory;
    expect(recall).toHaveLength(maxRecalledCommands);
    expect(recall[0]?.line).toBe("get gateway g1");
    expect(recall.at(-1)?.line).toBe(
      `get gateway g${String(maxRecalledCommands)}`,
    );
  });

  // Verifies: WEB-TERM-12
  it("clears the completion announcement when the next command starts", async () => {
    const { store } = setup();
    store.open();
    await settle();

    store.submit("version");
    await settle();
    const first = store.getSnapshot().announcement;
    expect(first).toMatchObject({ exitCode: 0, kind: "finished" });

    store.submit("version");
    expect(store.getSnapshot().announcement).toBeNull();
    await settle();
    const second = store.getSnapshot().announcement;
    expect(second).toMatchObject({ exitCode: 0, kind: "finished" });
    expect(second?.serial).not.toBe(first?.serial);
  });

  // Verifies: WEB-TERM-08, WEB-TERM-07
  it("scrolls to an entry only for an explicit open and forgets it on close", () => {
    const { store } = setup();
    const entry = store.startRunbookEntry("hsctl create gateway --name a");

    store.open({ entryId: entry.entryId });
    expect(store.getSnapshot().scrollRequest).toMatchObject({
      entryId: entry.entryId,
    });
    store.open();
    expect(store.getSnapshot().scrollRequest).toBeNull();

    store.open({ entryId: entry.entryId });
    store.close();
    expect(store.getSnapshot().scrollRequest).toBeNull();
    store.open();
    expect(store.getSnapshot().scrollRequest).toBeNull();
  });

  // Verifies: WEB-TERM-09, WEB-TERM-05.01
  it("reloads the runtime with progress after a cancel and offers Retry when that fails", async () => {
    const script: FakeRuntimeScript = { respond: () => "forever" };
    const { onGatewayStateMayHaveChanged, store, terminal } = setup(script);
    store.open();
    await settle();
    expect(store.getSnapshot().runtime).toEqual({ kind: "ready" });

    script.loadFailure = "crashed";
    store.submit("list gateways");
    store.cancelRunning();
    await settle();

    expect(terminal.runtime.loadCount).toBe(2);
    expect(store.getSnapshot().runtime).toEqual({
      failureKind: "load-failed",
      kind: "failed",
    });
    expect(store.getSnapshot().running).toBeNull();
    expect(onGatewayStateMayHaveChanged).toHaveBeenCalledTimes(1);

    delete script.loadFailure;
    store.retryLoad();
    expect(store.getSnapshot().runtime).toEqual({
      kind: "loading",
      progress: null,
    });
    await settle();
    expect(store.getSnapshot().runtime).toEqual({ kind: "ready" });
  });

  // Verifies: WEB-TERM-09
  it("waits for the next open to reload when the drawer is closed", async () => {
    const { store, terminal } = setup({ respond: () => "forever" });
    store.open();
    await settle();
    store.submit("list gateways");
    store.close();
    store.cancelRunning();
    await settle();

    expect(store.getSnapshot().runtime).toEqual({ kind: "idle" });
    expect(terminal.runtime.loadCount).toBe(1);
    store.open();
    await settle();
    expect(terminal.runtime.loadCount).toBe(2);
  });

  // Verifies: WEB-TERM-09, WEB-TERM-05.01, CLI-WASM-02
  it("reloads the runtime when Ctrl+C arrives during the session check", async () => {
    const { store, terminal } = setup({
      respond: () => ({
        exitCode: 1,
        mutated: false,
        stderr: "request failed",
        stdout: "",
      }),
      sessionCheckForever: true,
    });
    store.open();
    await settle();
    expect(terminal.runtime.loadCount).toBe(1);

    store.submit("list gateways");
    await settle();
    expect(store.getSnapshot().running).not.toBeNull();
    store.cancelRunning();
    await settle();

    expect(terminal.runtime.cancelCount).toBe(1);
    expect(store.getSnapshot().running).toBeNull();
    // The worker was terminated, so the runtime loads again through the
    // normal progress flow instead of staying "ready" with no worker.
    expect(terminal.runtime.loadCount).toBe(2);
    expect(store.getSnapshot().runtime).toEqual({ kind: "ready" });
  });

  // Verifies: WEB-TERM-07
  it("refreshes gateway queries after a runtime error", async () => {
    const script: FakeRuntimeScript = {};
    const { onGatewayStateMayHaveChanged, store, terminal } = setup(script);
    store.open();
    await settle();
    terminal.runtime.run = () => Promise.reject(new Error("worker crashed"));

    store.submit("delete gateway 3f2a --yes");
    await settle();

    expect(store.getSnapshot().announcement).toMatchObject({
      kind: "runtime-error",
    });
    expect(onGatewayStateMayHaveChanged).toHaveBeenCalledTimes(1);
  });
  // Verifies: WEB-TERM-07.04
  it("keeps the history and the running command through a session store outage", async () => {
    const { store, terminal } = setup({
      respond: (argv) =>
        argv[0] === "list"
          ? "forever"
          : { exitCode: 0, mutated: false, stderr: "", stdout: "" },
    });
    store.open();
    await settle();
    store.submit("version");
    await settle();
    store.submit("list gateways");
    await settle();
    const before = store.getSnapshot();
    expect(before.running).not.toBeNull();

    store.setSession({ status: "unavailable" });
    await settle();
    expect(store.getSnapshot().session.status).toBe("unavailable");
    store.setSession({ identity: "ada", status: "signed-in" });
    await settle();

    const after = store.getSnapshot();
    expect(terminal.runtime.cancelCount).toBe(0);
    expect(after.running).not.toBeNull();
    expect(after.history).toBe(before.history);
    expect(after.commandHistory.map((entry) => entry.line)).toEqual([
      "version",
      "list gateways",
    ]);
  });
  // Verifies: WEB-TERM-07.04, WEB-TERM-10.03
  it("records a command that finishes during a session store outage", async () => {
    let finish: (result: HsctlRunResult) => void = () => undefined;
    const { store, terminal } = setup({
      respond: () =>
        new Promise<HsctlRunResult>((resolve) => {
          finish = resolve;
        }),
    });
    store.open();
    await settle();
    store.submit("list gateways");
    await settle();

    store.setSession({ status: "unavailable" });
    finish({
      exitCode: 1,
      mutated: false,
      stderr: "Error: service unavailable\n",
      stdout: "",
    });
    await settle();

    const during = store.getSnapshot();
    expect(during.running).toBeNull();
    const texts = during.history.lines.map((line) =>
      line.kind === "notice" ? line.notice.kind : line.text,
    );
    expect(texts).toContain("Error: service unavailable");
    expect(texts).not.toContain("session-expired");
    expect(terminal.runtime.loadCount).toBe(1);

    store.setSession({ identity: "ada", status: "signed-in" });
    await settle();
    expect(store.getSnapshot().history).toBe(during.history);
    expect(terminal.runtime.loadCount).toBe(1);
  });
});
