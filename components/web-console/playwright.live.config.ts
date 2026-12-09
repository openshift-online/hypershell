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
function videoReelSpeed() {
  const speed = Number(process.env.E2E_VIDEO_REEL_SPEED ?? "0.5");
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
    // keeps a video of every test, not only failed ones.
    video:
      process.env.E2E_VIDEO === "on" ||
      process.env.E2E_RECORD_VIDEO === "1" ||
      videoReelMode === "all"
        ? "on"
        : "retain-on-failure",
    launchOptions: hostResolverRules
      ? { args: [`--host-resolver-rules=${hostResolverRules}`] }
      : {},
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
