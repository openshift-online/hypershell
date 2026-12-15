import { expect, test, type Page, type Request } from "@playwright/test";

/*
 * Browser journeys for the hsctl terminal drawer (WEB-TERM-14) against the
 * Vite dev server with mocked session and API responses. The production-BFF
 * command request, the recording upstream, and the CSP split are covered by
 * the BFF tests (bff/test/auth.test.ts). Journeys that run a real runtime
 * through the built BFF in each browser are not in CI yet (WEB-TERM-14).
 */

// Set HSCTL_RUNTIME_DIR to a built runtime (scripts/build-hsctl-wasm.sh) to
// require it to load (WEB-TERM-14.02); the CI quality gates job does. Without
// it the dev server may serve no runtime, and the journey accepts the load
// error. The directory must be one the Vite dev server may read (inside the
// workspace, or in server.fs.allow).
const builtRuntime = Boolean(process.env.HSCTL_RUNTIME_DIR?.trim());

const gateway = {
  cluster_id: "cluster-east",
  created_at: "2026-08-10T14:30:00Z",
  external_dns: "gateway.example.test",
  href: "/api/hypershell/v1/gateways/openshell-gateway-test",
  id: "openshell-gateway-test",
  kind: "Gateway",
  name: "openshell-gateway-test",
  namespace: "openshell",
  phase: "Running",
  service_type: "",
  status: "Ready",
  tls_mode: "",
  updated_at: null,
};

const runtimeAssetPattern =
  /hsctl-worker|wasm_exec|hsctl(-[A-Za-z0-9_-]+)?\.wasm|\.hsctl-runtime/u;

async function mockConsole(
  page: Page,
  session: "signed-in" | "signed-out",
): Promise<void> {
  await page.route("**/auth/session", async (route) => {
    await route.fulfill({
      body: JSON.stringify(
        session === "signed-in"
          ? {
              authenticated: true,
              expires_at: 4_102_444_800,
              roles: ["hypershell-users"],
              user: { name: "Ada Lovelace", sub: "ada" },
            }
          : { authenticated: false },
      ),
      contentType: "application/json",
      status: 200,
    });
  });
  await page.route("**/api/hypershell/v1/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    const body = path.endsWith("/gateways")
      ? { items: [gateway], kind: "GatewayList", page: 1, size: 100, total: 1 }
      : path.includes("/gateways/")
        ? gateway
        : { items: [], kind: "List", page: 1, size: 0, total: 0 };
    await route.fulfill({
      body: JSON.stringify(body),
      contentType: "application/json",
      status: 200,
    });
  });
}

function recordRuntimeRequests(page: Page): Request[] {
  const requests: Request[] = [];
  page.context().on("request", (request) => {
    const url = new URL(request.url());
    // With a built runtime, the dev server serves the `?url` imports of the
    // runtime module as small JavaScript modules that only export the asset
    // location, and the page loads them with the shell. They download no
    // runtime; a production build inlines the locations instead.
    if (url.searchParams.has("url")) {
      return;
    }
    if (runtimeAssetPattern.test(url.pathname)) {
      requests.push(request);
    }
  });
  return requests;
}

// Verifies: WEB-TERM-09.01, WEB-TERM-14.02
test("requests no runtime asset before the drawer opens, then each at most once", async ({
  page,
}) => {
  // A built runtime is a 25 MB unbundled download through the dev server,
  // then compiled and started in the worker; allow more than the default
  // 30 s test timeout so the 60 s wait below can take effect.
  test.setTimeout(builtRuntime ? 120_000 : 30_000);
  await mockConsole(page, "signed-in");
  const runtimeRequests = recordRuntimeRequests(page);

  await page.goto("/gateways");
  await expect(
    page.getByRole("link", { name: "openshell-gateway-test", exact: true }),
  ).toBeVisible();
  await page.waitForLoadState("networkidle");
  expect(runtimeRequests).toHaveLength(0);

  await page.getByRole("button", { name: "Open hsctl terminal" }).click();
  const region = page.getByRole("region", { name: "hsctl terminal" });
  await expect(region).toBeVisible();
  // A dev server without runtime files shows the localized load error; with
  // them, the input becomes editable once the runtime has started. Match only
  // these end states: the read-only input is visible while the runtime loads
  // and next to the load error.
  const editablePrompt = region.locator(
    'input[aria-label="hsctl command"]:not([readonly])',
  );
  if (builtRuntime) {
    // WEB-TERM-14.02: with a built runtime the load must succeed, so a load
    // error (or zero runtime requests) fails the journey.
    await expect(editablePrompt).toBeVisible({ timeout: 60_000 });
  } else {
    await expect(
      region.getByText("Couldn't load hsctl").or(editablePrompt),
    ).toBeVisible();
  }
  await page.waitForLoadState("networkidle");
  const urls = runtimeRequests.map((request) => request.url());
  if (builtRuntime) {
    expect(urls.length).toBeGreaterThan(0);
  }
  expect(new Set(urls).size).toBe(urls.length);
});

// Verifies: WEB-TERM-01.01
test("toggles with Ctrl+` and returns focus to the gateway list link on Esc", async ({
  page,
}) => {
  await mockConsole(page, "signed-in");
  await page.goto("/gateways");
  const link = page.getByRole("link", {
    name: "openshell-gateway-test",
    exact: true,
  });
  await link.focus();

  await page.keyboard.press("Control+Backquote");

  const input = page.getByRole("textbox", { name: "hsctl command" });
  await expect(input).toBeFocused();
  await expect(
    page.getByRole("button", { name: "Close hsctl terminal" }),
  ).toBeVisible();

  await page.keyboard.press("Escape");

  await expect(
    page.getByRole("region", { name: "hsctl terminal" }),
  ).toHaveCount(0);
  await expect(link).toBeFocused();
});

// Verifies: WEB-TERM-03.01
test("clamps keyboard resizing at 180 px", async ({ page }) => {
  await mockConsole(page, "signed-in");
  await page.addInitScript(() => {
    localStorage.setItem("hypershell.terminal.dock", "bottom");
    localStorage.setItem(
      "hypershell.terminal.sizes",
      JSON.stringify({ bottom: 190, right: 480 }),
    );
  });
  await page.goto("/gateways");
  await page.getByRole("button", { name: "Open hsctl terminal" }).click();

  const handle = page.getByRole("separator", { name: "Resize hsctl terminal" });
  await expect(handle).toHaveAttribute("aria-valuenow", "190");
  await handle.focus();
  await page.keyboard.press("ArrowDown");

  await expect(handle).toHaveAttribute("aria-valuenow", "180");
  const panel = page.getByRole("region", { name: "hsctl terminal" });
  const box = await panel.boundingBox();
  expect(Math.round(box?.height ?? 0)).toBe(180);
});

// Verifies: WEB-TERM-02.01
test("docks right beside the page and reopens docked right after a reload", async ({
  page,
}) => {
  await page.setViewportSize({ height: 900, width: 1440 });
  await mockConsole(page, "signed-in");
  await page.goto("/gateways");
  await page.getByRole("button", { name: "Open hsctl terminal" }).click();
  await page.getByRole("button", { name: "Dock right" }).click();

  const panel = page.getByRole("region", { name: "hsctl terminal" });
  const heading = page.getByRole("heading", { level: 1 });
  const panelBox = await panel.boundingBox();
  const headingBox = await heading.boundingBox();
  expect(panelBox).not.toBeNull();
  expect(headingBox).not.toBeNull();
  if (panelBox && headingBox) {
    expect(headingBox.x + headingBox.width).toBeLessThanOrEqual(panelBox.x);
  }

  await page.reload();
  await page.getByRole("button", { name: "Open hsctl terminal" }).click();
  await expect(page.getByRole("button", { name: "Dock bottom" })).toBeVisible();
});

// Verifies: WEB-TERM-01.02
test("shows a signed-out reader only the sign-in link and loads no runtime", async ({
  page,
}) => {
  await mockConsole(page, "signed-out");
  const runtimeRequests = recordRuntimeRequests(page);
  await page.goto("/docs/runbooks/github-jira?name=team-gateway");

  await page.getByRole("button", { name: "Open hsctl terminal" }).click();

  const region = page.getByRole("region", { name: "hsctl terminal" });
  const signIn = region.getByRole("link", {
    name: "Log in to use the hsctl terminal",
  });
  await expect(signIn).toBeVisible();
  await expect(signIn).toHaveAttribute(
    "href",
    "/auth/login?return_to=%2Fdocs%2Frunbooks%2Fgithub-jira%3Fname%3Dteam-gateway",
  );
  await expect(region.getByRole("textbox")).toHaveCount(0);
  await page.waitForLoadState("networkidle");
  expect(runtimeRequests).toHaveLength(0);
});

const repositoryManifest = [
  "apiVersion: hypershell.redhat.io/v1",
  "kind: Repository",
  "metadata:",
  "  name: app",
  "spec:",
  "  url: https://github.com/acme/app",
  "  provider: github",
];

const createdRepository = {
  challenge: "hsrc_abc",
  challenge_id: "hsreg-r1",
  enforce_would_block: ["repository_not_verified"],
  forge_default_branch: "main",
  forge_full_name: "acme/app",
  forge_owner_id: "42",
  forge_repository_id: "123456789",
  href: "/api/hypershell/ext/repositories/r1",
  id: "r1",
  instance_url: "https://api.hyp0.infra.hypershell.app",
  kind: "Repository",
  name: "app",
  owners: [],
  pending_expires_at: "2026-12-25T06:00:00Z",
  provider: "github",
  pull_request: null,
  registrant: "user-a",
  url: "https://github.com/acme/app",
  verification_mode: "enforce",
  verification_reason: "AwaitingProof",
  verification_state: "Pending",
  verified_at: null,
  verified_commit_sha: "",
};

// Verifies: WEB-TERM-14.03, WEB-TERM-15.01
test("runs a pasted here-document block once and shows the block and the apply output", async ({
  page,
}) => {
  test.skip(
    !builtRuntime,
    "needs a built runtime (HSCTL_RUNTIME_DIR) to run hsctl apply",
  );
  test.setTimeout(120_000);
  await mockConsole(page, "signed-in");
  // The runtime sends its API requests from the worker, so route them on the
  // context, which also sees worker requests.
  const repositoryWrites: unknown[] = [];
  const repositories = "**/api/hypershell/ext/repositories**";
  await page.context().route(repositories, async (route) => {
    const request = route.request();
    if (request.method() === "POST") {
      repositoryWrites.push(request.postDataJSON());
      await route.fulfill({
        body: JSON.stringify(createdRepository),
        contentType: "application/json",
        status: 201,
      });
      return;
    }
    await route.fulfill({
      body: JSON.stringify({
        items: [],
        kind: "RepositoryList",
        page: 1,
        size: 0,
        total: 0,
      }),
      contentType: "application/json",
      status: 200,
    });
  });

  await page.goto("/gateways");
  await page.getByRole("button", { name: "Open hsctl terminal" }).click();
  const region = page.getByRole("region", { name: "hsctl terminal" });
  const input = region.locator(
    'input[aria-label="hsctl command"]:not([readonly])',
  );
  await expect(input).toBeVisible({ timeout: 60_000 });

  const block = [
    "hsctl apply -f - <<'EOF'",
    ...repositoryManifest,
    "EOF",
    "",
  ].join("\n");
  await input.focus();
  await input.evaluate((element, text) => {
    const data = new DataTransfer();
    data.setData("text/plain", text);
    element.dispatchEvent(
      new ClipboardEvent("paste", {
        bubbles: true,
        cancelable: true,
        clipboardData: data,
      }),
    );
  }, block);

  // A paste never runs a command: the delimiter waits in the input.
  await expect(input).toHaveValue("EOF");
  const pending = region.getByRole("region", { name: "Here-document lines" });
  await expect(pending).toContainText("hsctl apply -f - <<'EOF'");
  await expect(pending).toContainText("kind: Repository");
  expect(repositoryWrites).toHaveLength(0);

  await input.press("Enter");

  const log = region.getByRole("log", { name: "hsctl output" });
  await expect(log).toContainText("repository/app created", {
    timeout: 30_000,
  });
  expect(repositoryWrites).toHaveLength(1);
  expect(repositoryWrites[0]).toMatchObject({
    name: "app",
    provider: "github",
    url: "https://github.com/acme/app",
  });
  await expect(log).toContainText("hsctl apply -f - <<'EOF'");
  await expect(log).toContainText("  name: app");
  await expect(log).toContainText("verification state");
  await expect(pending).toHaveCount(0);
});
