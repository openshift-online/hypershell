// Settings of the live console suite, read from the E2E_* variables that
// specs/platform/e2e-console-browser-testing.spec.md documents.

export const consoleUrl =
  process.env.E2E_CONSOLE_URL ?? "https://console.hypershell.localhost";
export const username = process.env.E2E_OIDC_USERNAME ?? "admin";
export const password = process.env.E2E_OIDC_PASSWORD ?? "admin";
export const devUsername = process.env.E2E_DEV_USERNAME ?? "developer";
export const devPassword = process.env.E2E_DEV_PASSWORD ?? "developer";
export const directoryTimeout =
  Number(process.env.E2E_DIRECTORY_TIMEOUT ?? "420") * 1_000;
export const mode = process.env.E2E_MODE ?? "long";
export const provisionTimeout =
  Number(process.env.E2E_PROVISION_TIMEOUT ?? "300") * 1_000;
export const consoleTimeout =
  Number(process.env.E2E_CONSOLE_READY_TIMEOUT ?? "300") * 1_000;
export const gatewayVersionTimeout =
  Number(process.env.E2E_GATEWAY_VERSION_TIMEOUT ?? "300") * 1_000;
export const pageTimeout = Number(
  process.env.E2E_BROWSER_PAGE_TIMEOUT_MS ?? "90000",
);
export const keepGateway = process.env.E2E_SKIP_CLEANUP === "1";
export const serviceAccountReadyTimeout =
  Number(process.env.E2E_SERVICE_ACCOUNT_READY_TIMEOUT ?? "180") * 1_000;
// The HyperShell API server, reached directly (not through the console BFF) when
// the platform service account acts with its own token. e2e-console.sh exports
// it from the driver; the default is the Kind route.
export const apiUrl =
  process.env.E2E_API_URL ?? "https://api.hypershell.localhost";
export const isOpenShift = process.env.E2E_INFRA_DRIVER === "openshift";
// Radio label suffix for the local development placement option. The Kind
// option is offered through the provider/kind availability check and is titled
// "Use Kind" (WEB-PLC-05); it is no longer named after the seed cluster.
export const placementName =
  process.env.E2E_SEED_CLUSTER_NAME ??
  (isOpenShift ? "local-openshift" : "Kind");
// E2E_PLACEMENT_PROVIDER=ibm selects the public IBM placement (the live hub
// runner, tests/e2e/run-live-hub-console.py, sets it).
export const useIbmPlacement = process.env.E2E_PLACEMENT_PROVIDER === "ibm";
/** The accessible name of the placement radio the journey checks. */
export const placementRadioName = useIbmPlacement
  ? /^IBM/u
  : `Use ${placementName}`;

// Unique per worker process, so the names a test file creates do not collide
// with the names an earlier attempt of the same file created (a retry runs in
// a new worker).
export const runId = Math.random().toString(16).slice(2, 10);
// The gateway the console-setup project provisions. The feature files read its
// name from the shared state (live-gateway.ts), not from here.
export const gatewayName =
  process.env.E2E_GATEWAY_NAME ?? `e2e-console-gw-${runId}`;
