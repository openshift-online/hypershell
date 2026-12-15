import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { beforeEach, expect, it, vi } from "vitest";
import GatewayServices from "./gateway-services";

const api = vi.hoisted(() => ({
  list: vi.fn(),
  setEnabled: vi.fn(),
  restart: vi.fn(),
}));
vi.mock("../../composition/sandbox-service-composition", () => ({
  defaultServiceListRequest: {
    page: 1,
    size: 20,
    search: "",
    orderBy: "name",
    direction: "asc",
  },
  serviceOperations: () => api,
}));

beforeEach(() => {
  api.list.mockReset();
  api.setEnabled.mockReset();
  api.restart.mockReset();
});

function setup() {
  const client = new QueryClient();
  render(
    <IntlProvider locale="en">
      <QueryClientProvider client={client}>
        <GatewayServices gatewayId="owned" />
      </QueryClientProvider>
    </IntlProvider>,
  );
  return userEvent.setup();
}

// Verifies: WEB-GLIS-29.04, WEB-GLIS-29.05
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

// Verifies: WEB-GLIS-29.02, SEC-RBAC-40.01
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

// Verifies: WEB-GLIS-29.06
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

// Verifies: WEB-GLIS-29.07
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

// Verifies: WEB-GLIS-29, OSG-SVCX-16.01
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

// Verifies: WEB-GLIS-29.02, WEB-GLIS-29.04, OSG-SVCX-21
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

// Verifies: WEB-GLIS-29.02, OSG-SVCX-04
it("guides an unsupported gateway to a new compatible gateway", async () => {
  api.list.mockResolvedValue({ state: "unsupported", items: [] });
  setup();
  await screen.findByText(/Create a new compatible gateway/);
  expect(
    screen.queryByRole("button", { name: "Enable service exposure" }),
  ).toBeNull();
});

// Verifies: WEB-GLIS-29.05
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

// Verifies: WEB-GLIS-29.04, OSG-SVCX-02.01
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
