import { readFileSync, rmSync, writeFileSync } from "node:fs";

import { expect } from "@playwright/test";

// The gateway the console-setup project provisions and the console feature
// files share. Projects run in separate worker processes, so the setup writes
// the gateway's id and name to a file for the run; playwright.live.config.ts
// picks the file (HYPERSHELL_E2E_LIVE_STATE_FILE) and console-teardown removes
// it. Only the id and name are kept: no session cookies or secrets.

export interface LiveGateway {
  readonly id: string;
  readonly name: string;
}

function stateFile() {
  const file = process.env.HYPERSHELL_E2E_LIVE_STATE_FILE;
  if (!file) {
    throw new Error(
      "HYPERSHELL_E2E_LIVE_STATE_FILE is not set; run the suite with playwright.live.config.ts",
    );
  }
  return file;
}

export function saveLiveGateway(gateway: LiveGateway) {
  writeFileSync(stateFile(), JSON.stringify(gateway), { mode: 0o600 });
}

export function readLiveGateway(): LiveGateway | undefined {
  try {
    return JSON.parse(readFileSync(stateFile(), "utf8")) as LiveGateway;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") return undefined;
    throw error;
  }
}

export function clearLiveGateway() {
  rmSync(stateFile(), { force: true });
}

/** The shared gateway; fails the test when console-setup did not provision it. */
export function requireLiveGateway() {
  const gateway = readLiveGateway();
  expect(
    gateway,
    "the console-setup project must provision the gateway",
  ).toBeDefined();
  return gateway;
}
