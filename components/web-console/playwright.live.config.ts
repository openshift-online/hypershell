import { randomUUID } from "node:crypto";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { defineConfig, devices } from "@playwright/test";

// Live-cluster e2e configuration. Unlike playwright.config.ts (which serves a
// mocked dev build), this suite runs against a deployed HyperShell environment
// -- a Kind cluster in CI or a developer's local cluster -- and asserts real
// distributed traces reach Jaeger. There is no webServer: the console is the
// deployed BFF, reached over its self-signed gateway TLS.
const consoleUrl =
  process.env.E2E_CONSOLE_URL ?? "https://console.hypershell.localhost";
const pageTimeout = Number(process.env.E2E_BROWSER_PAGE_TIMEOUT_MS ?? "90000");
// Chromium sends *.localhost names to loopback and ignores /etc/hosts. Container
// mode (tests/e2e/e2e-console-container.sh) sets this to map them to the Kind
// gateway address instead, e.g. "MAP *.localhost 10.89.0.5".
const hostResolverRules = process.env.E2E_BROWSER_HOST_RESOLVER_RULES;
const videoManifest = process.env.E2E_VIDEO_MANIFEST;
// E2E_VIDEO_REEL joins the run's test videos into one reel with a title card
// before each test (e2e-live/video-reel-reporter.ts): "all" (or "on") for every
// test, "failed" for failed tests only. CI accepts only "failed": it uses the
// failed-test videos CI already uploads, while "all" would record every test.
const videoReelValue = process.env.E2E_VIDEO_REEL ?? "";
const requestedVideoReelMode =
  videoReelValue === "all" || videoReelValue === "on"
    ? "all"
    : videoReelValue === "failed"
      ? "failed"
      : undefined;
if (videoReelValue !== "" && requestedVideoReelMode === undefined) {
  throw new Error('E2E_VIDEO_REEL must be "all", "on", or "failed"');
}
const videoReelMode =
  process.env.CI && requestedVideoReelMode === "all"
    ? undefined
    : requestedVideoReelMode;
const videoReelReporters = videoReelMode
  ? [
      [
        "./e2e-live/video-reel-reporter.ts",
        { mode: videoReelMode, speed: videoReelSpeed() },
      ] as const,
    ]
  : [];
// The console-setup project writes the shared gateway's id and name here for
// the console feature files and console-teardown (e2e-live/support/
// live-gateway.ts). Workers inherit the variable from the runner process.
process.env.HYPERSHELL_E2E_LIVE_STATE_FILE ??= join(
  tmpdir(),
  `hypershell-e2e-live-${randomUUID()}.json`,
);
const chromium = { ...devices["Desktop Chrome"] };
// Recording on purpose: a video of every test was asked for.
const recordingEveryTest =
  process.env.E2E_VIDEO === "on" ||
  process.env.E2E_RECORD_VIDEO === "1" ||
  videoReelMode === "all";
// The video marks each click and fill with an overlay on the element and the
// action's title. Playwright holds each such action for the overlay's
// duration, so it is off in CI (to keep CI fast) and E2E_VIDEO_SHOW_ACTIONS=off
// turns it off locally.
const showActions =
  !process.env.CI && process.env.E2E_VIDEO_SHOW_ACTIONS !== "off";
const slowMo = slowMoMs();

// E2E_SLOW_MO waits that many milliseconds before every browser action, so a
// video shows each step instead of skipping frames between fast actions. It
// applies only when recording every test (default 500; 0 turns it off), and
// never in CI.
function slowMoMs() {
  if (process.env.CI || !recordingEveryTest) return 0;
  const ms = Number(process.env.E2E_SLOW_MO ?? "500");
  if (!(Number.isInteger(ms) && ms >= 0 && ms <= 5_000)) {
    throw new Error(
      "E2E_SLOW_MO must be a whole number of milliseconds from 0 to 5000",
    );
  }
  return ms;
}

function videoReelSpeed() {
  const speed = Number(process.env.E2E_VIDEO_REEL_SPEED ?? "0.75");
  if (!(Number.isFinite(speed) && speed > 0 && speed <= 4)) {
    throw new Error(
      "E2E_VIDEO_REEL_SPEED must be a number above 0 and up to 4",
    );
  }
  return speed;
}

export default defineConfig({
  testDir: "./e2e-live",
  fullyParallel: false,
  // One worker: the console feature files share one gateway and its access
  // list, so they run one file at a time.
  workers: 1,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 2 : 0,
  reporter: [
    ...(process.env.CI
      ? ([["github"], ["html", { open: "never" }]] as const)
      : ([
          ["list", { printSteps: true }],
          ["html", { open: "never" }],
        ] as const)),
    ...(videoManifest ? ([["./e2e-live/video-reporter.ts"]] as const) : []),
    ...videoReelReporters,
  ],
  // Trace export is asynchronous (batch span processor timer plus flush on page
  // hide), so a single test polls Jaeger and needs a generous ceiling.
  timeout: pageTimeout + 120_000,
  // Assertions wait for a real deployment. In CI the Go suite runs on the
  // same small cluster, so a server round-trip (a filtered list, a toast) can
  // take longer than Playwright's 5 second default. Passing assertions return
  // as soon as they hold; only a failure waits this long.
  expect: { timeout: 30_000 },
  outputDir:
    process.env.E2E_CONSOLE_ARTIFACT_DIR ?? "../../e2e-console-artifacts",
  use: {
    baseURL: consoleUrl,
    // The gateway serves a Kind self-signed certificate for
    // *.hypershell.localhost; trust it the same way the bash e2e curl -k does.
    ignoreHTTPSErrors: true,
    screenshot: "only-on-failure",
    // E2E_TRACE=on keeps a trace of every test, for local debugging only. It
    // is ignored in CI, because traces record session cookies, network bodies,
    // and one-time secrets, and CI uploads its artifacts.
    trace:
      process.env.E2E_TRACE === "on" && !process.env.CI
        ? "on"
        : "retain-on-failure",
    // E2E_VIDEO=on (or E2E_RECORD_VIDEO=1, which the live hub runner uses)
    // keeps a video of every test, not only failed ones. See showActions and
    // slowMo above for the action overlay and pacing.
    video: {
      mode: recordingEveryTest ? "on" : "retain-on-failure",
      ...(showActions ? { show: { actions: { duration: 500 } } } : {}),
    },
    launchOptions: {
      ...(hostResolverRules
        ? { args: [`--host-resolver-rules=${hostResolverRules}`] }
        : {}),
      ...(slowMo > 0 ? { slowMo } : {}),
    },
  },
  // The console journey (specs/platform/e2e-console-browser-testing.spec.md):
  // console-setup provisions the gateway, the console feature files use it,
  // and console-teardown deletes it, even when a feature file fails. Running
  // the console project (or any of its files) runs setup and teardown too.
  projects: [
    {
      name: "console-setup",
      testMatch: /\/console\/gateway\.setup\.ts$/u,
      teardown: "console-teardown",
      use: chromium,
    },
    {
      name: "console-teardown",
      testMatch: /\/console\/gateway\.teardown\.ts$/u,
      use: chromium,
    },
    {
      name: "console",
      testMatch: /\/console\/[^/]+\.live\.spec\.ts$/u,
      dependencies: ["console-setup"],
      use: chromium,
    },
    {
      name: "tracing",
      testMatch: /\/tracing\.live\.spec\.ts$/u,
      use: chromium,
    },
  ],
});
