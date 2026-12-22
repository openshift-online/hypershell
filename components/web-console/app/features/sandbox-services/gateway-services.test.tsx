import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import GatewayServices from "./gateway-services";

const api = vi.hoisted(() => ({
  list: vi.fn(),
  setEnabled: vi.fn(),
  restart: vi.fn(),
  cutover: vi.fn(),
}));
vi.mock("../../composition/sandbox-service-composition", () => ({
  serviceOperations: () => api,
}));

beforeEach(() => {
  api.list.mockReset();
  api.setEnabled.mockReset();
  api.restart.mockReset();
  api.cutover.mockReset();
});

function setup() {
  const client = new QueryClient();
  render(
    <IntlProvider locale="en">
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <GatewayServices gatewayId="owned" />
        </MemoryRouter>
      </QueryClientProvider>
    </IntlProvider>,
  );
  return userEvent.setup();
}

// Verifies: WEB-GLIS-33.04, WEB-GLIS-33.05
it("allows cancellation and confirms shutdown even when the controller is offline", async () => {
  api.list
    .mockResolvedValueOnce({
      state: "unavailable",
      exposure_enabled: true,
      items: [],
    })
    .mockResolvedValueOnce({
      state: "disabled",
      exposure_enabled: false,
      items: [],
    })
    .mockResolvedValue({ state: "enabled", exposure_enabled: true, items: [] });
  api.setEnabled.mockResolvedValue(undefined);
  const user = setup();
  const disable = await screen.findByRole("button", {
    name: "Disable service exposure",
  });
  await user.click(disable);
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  expect(api.setEnabled).not.toHaveBeenCalled();
  await user.click(disable);
  await user.click(screen.getByRole("button", { name: "Disable exposure" }));
  const enable = await screen.findByRole("button", {
    name: "Enable service exposure",
  });
  expect(api.setEnabled.mock.calls[0]?.[0]).toBe(false);
  await user.click(enable);
  await screen.findByText("No exposed services");
  expect(api.setEnabled.mock.calls[1]?.[0]).toBe(true);
});

// Verifies: WEB-GLIS-33.02, SEC-RBAC-40.01
it("withholds management actions when management permission is lost", async () => {
  api.list.mockRejectedValueOnce(
    Object.assign(new Error("denied"), { statusCode: 403 }),
  );
  setup();
  await screen.findByText(/permission to manage services/);
  expect(
    screen.queryByRole("button", { name: "Disable service exposure" }),
  ).toBeNull();
});

// Verifies: WEB-GLIS-33.06
it("reviews downtime and restarts only the confirmed supervisor", async () => {
  const item = {
    sandbox: "docs-site",
    version: "original",
    restart_allowed: true,
  };
  api.list.mockResolvedValue({
    state: "enabled",
    items: [],
    missing_listeners: [item],
  });
  api.restart.mockImplementationOnce(() => {
    api.list.mockResolvedValue({
      state: "enabled",
      items: [],
      restart: { ...item, state: "restarting" },
    });
    return Promise.resolve();
  });
  const user = setup();
  const review = await screen.findByRole("button", {
    name: "Review restart for docs-site",
  });
  await user.click(review);
  expect(screen.getByText("Downtime")).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  expect(api.restart).not.toHaveBeenCalled();
  await user.click(review);
  await user.click(screen.getByRole("button", { name: "Restart sandbox" }));
  await screen.findByText(/Restarting docs-site/);
  expect(api.restart.mock.calls[0]?.[0]).toEqual(item);
});

// Verifies: WEB-GLIS-33.07
it("withholds restart when image compatibility changes during review", async () => {
  const item = { sandbox: "legacy", version: "old", restart_allowed: true };
  const snapshot = {
    state: "enabled",
    items: [],
    missing_listeners: [item, { sandbox: "unknown", version: "other" }],
  };
  api.list.mockResolvedValueOnce(snapshot).mockResolvedValue({
    ...snapshot,
    missing_listeners: [{ ...item, restart_allowed: false }],
  });
  const user = setup();
  await screen.findByText("Service exposure requires a new gateway");
  expect(
    screen.queryByRole("button", { name: "Review restart for unknown" }),
  ).toBeNull();
  await user.click(
    screen.getByRole("button", { name: "Review restart for legacy" }),
  );
  const confirm = screen.getByRole("button", { name: "Restart sandbox" });
  await screen.findByText(/could not be confirmed/i, {}, { timeout: 8000 });
  expect(confirm.hasAttribute("disabled")).toBe(true);
}, 10000);

// Verifies: OSG-SVCX-26.03
it("offers a restart for a renewed listener certificate", async () => {
  const item = {
    sandbox: "docs-site",
    version: "original",
    restart_allowed: true,
    reason: "listener_certificate_renewed",
  };
  api.list.mockResolvedValue({
    state: "enabled",
    items: [],
    missing_listeners: [item],
  });
  const user = setup();
  await screen.findByText(
    "One sandbox needs a restart to keep its services available",
  );
  expect(
    screen.getByText(/earlier or unverified service certificate/),
  ).toBeTruthy();
  expect(screen.queryByText(/stay offline/)).toBeNull();
  expect(screen.queryByText("Services offline")).toBeNull();
  expect(screen.queryByText(/restart to expose services/)).toBeNull();
  await user.click(
    screen.getByRole("button", { name: "Review restart for docs-site" }),
  );
  expect(screen.getByText("Downtime")).toBeTruthy();
  expect(api.restart).not.toHaveBeenCalled();
});

// Verifies: WEB-GLIS-33.08, OSG-SVCX-26.02
it("marks sandboxes whose service certificate is unverified as offline", async () => {
  api.list.mockResolvedValue({
    state: "enabled",
    items: [],
    missing_listeners: [
      {
        sandbox: "api-runner",
        version: "a",
        restart_allowed: true,
        reason: "listener_certificate_unverified",
      },
      {
        sandbox: "docs-site",
        version: "b",
        restart_allowed: true,
        reason: "listener_certificate_renewed",
      },
    ],
  });
  setup();
  await screen.findByText(
    "2 sandboxes need a restart to keep their services available",
  );
  expect(screen.getAllByText("Services offline")).toHaveLength(1);
  expect(
    screen.getByText(/stay offline until the sandbox restarts/),
  ).toBeTruthy();
  expect(screen.queryByText(/lack(s)? the service listener/)).toBeNull();
  expect(
    screen.getByRole("button", { name: "Review restart for api-runner" }),
  ).toBeTruthy();
  expect(
    screen.getByRole("button", { name: "Review restart for docs-site" }),
  ).toBeTruthy();
  expect(api.restart).not.toHaveBeenCalled();
});

// Verifies: WEB-GLIS-33, OSG-SVCX-16.01
it("requests the first server page sorted by service name", async () => {
  api.list.mockResolvedValue({ state: "enabled", items: [], total: 0 });
  setup();
  await screen.findByText("No exposed services");
  expect(api.list.mock.calls[0]?.[0]).toEqual({
    page: 1,
    size: 20,
    search: "",
    orderBy: "name",
    direction: "asc",
  });
});

// Verifies: WEB-GLIS-33.02, WEB-GLIS-33.04, OSG-SVCX-21
it("shows why exposure is unavailable with a retry and no inventory", async () => {
  api.list.mockResolvedValue({
    state: "unavailable",
    exposure_enabled: true,
    reason: "tls_enforcement_not_approved",
    items: [],
  });
  setup();
  await screen.findByText(/TLS enforcement that service exposure needs/);
  expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  expect(screen.queryByText("No exposed services")).toBeNull();
  expect(
    screen.getByRole("button", { name: "Disable service exposure" }),
  ).toBeTruthy();
});

// Verifies: WEB-GLIS-33.02, OSG-SVCX-04
it("guides an unsupported gateway to a new compatible gateway", async () => {
  api.list.mockResolvedValue({ state: "unsupported", items: [] });
  setup();
  await screen.findByText(/Create a new compatible gateway/);
  expect(
    screen.queryByRole("button", { name: "Enable service exposure" }),
  ).toBeNull();
});

// Verifies: WEB-GLIS-33.05
it("shows a pending opt-out until the inventory reports disabled", async () => {
  api.list.mockResolvedValue({
    state: "disabling",
    exposure_enabled: false,
    pending: true,
    items: [],
  });
  setup();
  await screen.findByText(/Disabling service exposure/);
  expect(
    screen.queryByRole("button", { name: "Disable service exposure" }),
  ).toBeNull();
});

// Verifies: WEB-GLIS-33.04, OSG-SVCX-02.01
it("offers enable for a gateway whose setting was never recorded", async () => {
  api.list.mockResolvedValue({
    state: "not_evaluated",
    exposure_enabled: null,
    reason: "evaluation_pending",
    items: [],
  });
  setup();
  await screen.findByRole("button", { name: "Enable service exposure" });
});

function legacyService(name: string, sandbox: string, id: string) {
  const host = id + ".apps.hypershell.localhost";
  return {
    id,
    gateway_id: "owned",
    gateway: "blue",
    host,
    sandbox,
    workspace: "default",
    name,
    access: "authenticated",
    version: "1",
    applied: true,
    url: "https://" + host + "/",
    legacy_url: "https://" + sandbox + "--" + name + ".gateway.example.com/",
  };
}

function legacySnapshot(cutover: Record<string, unknown>) {
  return {
    state: "legacy_routing",
    exposure_enabled: true,
    total: 2,
    items: [
      legacyService("web", "a", "aaaaaaaaaaaaaaaa"),
      legacyService("api", "b", "bbbbbbbbbbbbbbbb"),
    ],
    cutover: { version: "v1", affected_services: 2, ...cutover },
  };
}

// Verifies: OSG-SVXT-05.01, OSG-SVXT-02.08
it("reviews the cutover, cancels without a request and confirms the reviewed version", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({
      allowed: true,
      reason: "cutover_available",
      restart_required: ["b"],
    }),
  );
  api.cutover.mockImplementationOnce(() => {
    api.list.mockResolvedValue({
      ...legacySnapshot({
        allowed: false,
        reason: "cutover_in_progress",
        phase: "requested",
        restart_required: ["b"],
      }),
      state: "enabling",
      reason: "cutover_requested",
    });
    return Promise.resolve({ accepted: true, phase: "requested" });
  });
  const user = setup();
  const review = await screen.findByRole("button", { name: "Review cutover" });
  expect(
    screen.getByText("This gateway still uses its current gateway addresses"),
  ).toBeTruthy();
  expect(screen.getByText("https://a--web.gateway.example.com/")).toBeTruthy();
  await user.click(review);
  // The warning title icon adds screen-reader text to the dialog name.
  const dialog = screen.getByRole("dialog", {
    name: /Cut over gateway blue\?/,
  });
  const body = within(dialog);
  expect(body.getByText(/2 services are affected/)).toBeTruthy();
  expect(
    body.getByText(/stop working permanently, including in-cluster/),
  ).toBeTruthy();
  expect(
    body.getByText("api: https://b--api.gateway.example.com/"),
  ).toBeTruthy();
  expect(
    body.getByText(/with HyperShell SSO\. The gateway restarts once/),
  ).toBeTruthy();
  expect(body.getByText("You can’t undo this change.")).toBeTruthy();
  expect(
    body.getByText(/1 sandbox needs a restart after the cutover/),
  ).toBeTruthy();
  expect(
    body.getByText(/unreachable until it is restarted after the cutover/),
  ).toBeTruthy();
  expect(body.getByText("b")).toBeTruthy();
  await user.click(body.getByRole("button", { name: "Cancel" }));
  expect(api.cutover).not.toHaveBeenCalled();
  await waitFor(() => {
    expect(document.activeElement).toBe(review);
  });
  await user.click(review);
  await user.click(screen.getByRole("button", { name: "Cut over" }));
  await screen.findByText(/Cutover requested/);
  expect(api.cutover).toHaveBeenCalledTimes(1);
  expect(api.cutover.mock.calls[0]?.[0]).toBe("v1");
  expect(
    screen.getByText("Moving services to the application domain"),
  ).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Review cutover" })).toBeNull();
  // The opener is gone, so focus lands on the cutover panel, not the body.
  await waitFor(() => {
    expect(document.activeElement).toBe(
      screen.getByRole("group", {
        name: "Moving services to the application domain",
      }),
    );
  });
});

// Verifies: OSG-SVXT-05.01
it("submits the cutover once while the request is pending", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({ allowed: true, reason: "cutover_available" }),
  );
  api.cutover.mockReturnValue(new Promise(() => undefined));
  const user = setup();
  await user.click(
    await screen.findByRole("button", { name: "Review cutover" }),
  );
  const confirm = screen.getByRole("button", { name: "Cut over" });
  await user.click(confirm);
  await waitFor(() => {
    expect(confirm.hasAttribute("disabled")).toBe(true);
  });
  await user.click(confirm);
  expect(api.cutover).toHaveBeenCalledTimes(1);
});

// Verifies: OSG-SVXT-05.01
it("disables confirmation and asks for a new review after a stale response", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({ allowed: true, reason: "cutover_available" }),
  );
  api.cutover.mockRejectedValue(
    Object.assign(new Error("stale"), {
      statusCode: 409,
      body: { code: "cutover_review_stale" },
    }),
  );
  const user = setup();
  await user.click(
    await screen.findByRole("button", { name: "Review cutover" }),
  );
  const confirm = screen.getByRole("button", { name: "Cut over" });
  await user.click(confirm);
  await screen.findByText(/changed after you opened this review/);
  expect(
    screen.getByText("Close this dialog and review the cutover again."),
  ).toBeTruthy();
  expect(confirm.hasAttribute("disabled")).toBe(true);
});

// Verifies: OSG-SVXT-05.02
it("explains an unavailable cutover and lists current addresses without access actions", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({
      allowed: false,
      reason: "application_ingress_not_configured",
    }),
  );
  setup();
  await screen.findByText(
    "Application ingress is not configured on this cluster.",
  );
  expect(
    screen.getByText(/finish setting up application ingress/),
  ).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Review cutover" })).toBeNull();
  expect(
    screen.getByRole("columnheader", { name: "Current gateway address" }),
  ).toBeTruthy();
  expect(screen.getByText("https://b--api.gateway.example.com/")).toBeTruthy();
  expect(screen.queryByText(/apps\.hypershell\.localhost/)).toBeNull();
  expect(
    screen.queryByRole("button", {
      name: "Switch to application-managed authentication",
    }),
  ).toBeNull();
  expect(
    screen.queryByRole("button", { name: "Restore HyperShell SSO" }),
  ).toBeNull();
});

// Verifies: OSG-SVXT-02.09, OSG-SVXT-05
it("shows a blocked cutover with its reason and recovery, without success", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({
      allowed: false,
      reason: "inventory_stale",
      phase: "blocked",
      cutover_reason: "image_digest_changed",
    }),
  );
  setup();
  await screen.findByText(/Cutover blocked\. Nothing changed/);
  expect(screen.getByText(/keeps the same images/)).toBeTruthy();
  expect(screen.getByText(/create a new compatible gateway/)).toBeTruthy();
  expect(screen.queryByText(/Cutover completed/)).toBeNull();
});

// Verifies: OSG-SVXT-02.09, OSG-SVXT-05
it("shows the reason of a cutover that stalled while switching", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({
      allowed: false,
      reason: "cutover_in_progress",
      phase: "switching",
      cutover_reason: "image_digest_changed",
    }),
  );
  setup();
  await screen.findByText(/Moving services to the application domain/);
  expect(screen.getByText(/keeps the same images/)).toBeTruthy();
  expect(screen.queryByText(/Cutover completed/)).toBeNull();
});

// Verifies: OSG-SVXT-05
it("warns that disabling a legacy gateway ends its current addresses", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({ allowed: true, reason: "cutover_available" }),
  );
  const user = setup();
  await user.click(
    await screen.findByRole("button", { name: "Disable service exposure" }),
  );
  const warning = screen.getByText(/If you enable service exposure again/);
  expect(warning.textContent).toContain(
    "stop working permanently, including in-cluster addresses",
  );
  expect(warning.textContent).toContain(
    "application domain with HyperShell SSO",
  );
});

// Verifies: OSG-SVCX-17.05
it("states how many sandboxes needing a restart are not listed", async () => {
  api.list.mockResolvedValue({
    state: "enabled",
    items: [],
    missing_listeners: [
      { sandbox: "docs-site", version: "original", restart_allowed: true },
    ],
    missing_listeners_total: 120,
  });
  setup();
  expect(
    await screen.findByText(
      "Showing the first 1 of 120 sandboxes that need a supervisor restart. Restart these to see the rest.",
    ),
  ).toBeTruthy();
});

// Verifies: OSG-SVXT-02.10
it("states the total of a cut restart list in the cutover review", async () => {
  api.list.mockResolvedValue(
    legacySnapshot({
      allowed: true,
      reason: "cutover_available",
      restart_required: ["b"],
      restart_required_total: 120,
    }),
  );
  const user = setup();
  await user.click(
    await screen.findByRole("button", { name: "Review cutover" }),
  );
  const dialog = screen.getByRole("dialog", {
    name: /Cut over gateway blue\?/,
  });
  const body = within(dialog);
  expect(
    body.getByText(/120 sandboxes need a restart after the cutover/),
  ).toBeTruthy();
  expect(body.getByText("119 more")).toBeTruthy();
});

// Verifies: WEB-GLIS-07, WEB-GLIS-33.12
it("keeps the heading block while the services load", () => {
  api.list.mockReturnValue(new Promise(() => undefined));
  setup();
  expect(
    screen.getByRole("heading", { level: 2, name: "Sandbox services" }),
  ).toBeTruthy();
  expect(
    screen.getByText(
      /Services exposed through OpenShell use HyperShell SSO by default\./,
    ),
  ).toBeTruthy();
  expect(
    screen.getByRole("progressbar", { name: "Loading services" }),
  ).toBeTruthy();
  // The heading refresh is in progress while the first read is pending.
  const refresh = screen.getByRole("button", { name: "Refresh services" });
  expect(refresh.hasAttribute("disabled")).toBe(true);
});

// Verifies: WEB-GLIS-07, WEB-GLIS-33.12
it("keeps the heading block after a load error and retries the services", async () => {
  let settle: (value: unknown) => void = () => undefined;
  const pending = new Promise((resolve) => {
    settle = resolve;
  });
  api.list
    .mockRejectedValueOnce(new Error("unavailable"))
    .mockReturnValueOnce(pending);
  const user = setup();
  const alertTitle = await screen.findByText("Service inventory unavailable.");
  expect(
    screen.getByRole("heading", { level: 2, name: "Sandbox services" }),
  ).toBeTruthy();
  const alert = alertTitle.closest(".pf-v6-c-alert");
  expect(alert?.classList.contains("pf-m-danger")).toBe(true);
  const refresh = screen.getByRole("button", { name: "Refresh services" });
  expect(refresh.hasAttribute("disabled")).toBe(false);
  await user.click(screen.getByRole("button", { name: "Retry" }));
  // The alert stays on screen, with Retry in progress, until the read settles.
  expect(screen.getByText("Service inventory unavailable.")).toBeTruthy();
  expect(
    screen.queryByRole("progressbar", { name: "Loading services" }),
  ).toBeNull();
  await waitFor(() => {
    expect(
      screen.getByRole("button", { name: /Retry/ }).hasAttribute("disabled"),
    ).toBe(true);
  });
  settle({ state: "enabled", exposure_enabled: true, items: [] });
  await screen.findByText("No exposed services");
  expect(api.list).toHaveBeenCalledTimes(2);
  // With the table shown, its toolbar holds the refresh action instead.
  expect(screen.queryByRole("button", { name: "Refresh services" })).toBeNull();
  expect(
    screen.getAllByRole("button", { name: "Refresh" }).length,
  ).toBeGreaterThan(0);
});

// Verifies: WEB-GLIS-33.12
it("refreshes the services from the heading after a load error", async () => {
  api.list
    .mockRejectedValueOnce(new Error("unavailable"))
    .mockResolvedValue({ state: "enabled", exposure_enabled: true, items: [] });
  const user = setup();
  await screen.findByText("Service inventory unavailable.");
  await user.click(screen.getByRole("button", { name: "Refresh services" }));
  await screen.findByText("No exposed services");
  expect(api.list).toHaveBeenCalledTimes(2);
});
