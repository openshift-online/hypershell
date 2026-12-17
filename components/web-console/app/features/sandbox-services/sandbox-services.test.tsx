import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { it, expect, vi } from "vitest";
import {
  type AccessChange,
  SandboxServices,
  type Service,
} from "./sandbox-services";

const service: Service = {
  host: "demo.apps.hypershell.localhost",
  url: "https://demo.apps.hypershell.localhost/",
  name: "web",
  workspace: "default",
  gateway: "blue",
  sandbox: "demo",
  access: "authenticated",
  version: "1",
};
function setup() {
  const change = vi
    .fn<(row: Service) => Promise<AccessChange>>()
    .mockResolvedValue({ applied: true });
  const copy = vi
    .fn<(url: string) => Promise<void>>()
    .mockResolvedValue(undefined);
  const refresh = vi.fn();
  const onStateChange = vi.fn();
  const view = (
    rows: Service[] | undefined,
    error?: "forbidden" | "unavailable",
  ) => (
    <IntlProvider locale="en">
      <SandboxServices
        rows={rows}
        total={rows?.length}
        state={{
          query: "",
          page: 1,
          pageSize: 20,
          sortColumnId: "name",
          sortDirection: "asc",
        }}
        onStateChange={onStateChange}
        error={error}
        change={change}
        copy={copy}
        refresh={refresh}
      />
    </IntlProvider>
  );
  const { rerender } = render(view([service]));
  return {
    user: userEvent.setup(),
    change,
    copy,
    refresh,
    onStateChange,
    update: (
      rows: Service[] | undefined,
      error?: "forbidden" | "unavailable",
    ) => {
      rerender(view(rows, error));
    },
  };
}
const button = (name: string) => screen.getByRole("button", { name });
// Verifies: WEB-GLIS-33.01
it("requires confirmation for the observed service and restores login directly", async () => {
  const { user, change, update } = setup();
  await user.click(button("Make public"));
  const dialog = within(screen.getByRole("dialog"));
  expect(dialog.getByText(service.name)).toBeTruthy();
  expect(dialog.getByText(service.url)).toBeTruthy();
  expect(dialog.getByText(/identity headers/)).toBeTruthy();
  expect(change).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "Make public" }));
  expect(change).toHaveBeenCalledWith(service);
  const open = { ...service, access: "public" as const };
  update([open]);
  expect(screen.getByRole("status").textContent).toContain(
    "Public access enabled",
  );
  await user.click(button("Require sign-in"));
  expect(change).toHaveBeenLastCalledWith(open);
});
// Verifies: WEB-GLIS-33.02
it("disables an open confirmation if a route is replaced or inventory fails", async () => {
  const { user, change, update } = setup();
  await user.click(button("Make public"));
  update([{ ...service, version: "2" }]);
  const confirm = within(screen.getByRole("dialog")).getByRole("button", {
    name: "Make public",
  });
  expect(confirm.hasAttribute("disabled")).toBe(true);
  update([service], "unavailable");
  expect(confirm.hasAttribute("disabled")).toBe(true);
  await user.click(button("Cancel"));
  expect(change).not.toHaveBeenCalled();
});
it("distinguishes inventory states and does not infer protocol from a service name", async () => {
  const { user, copy, refresh, update } = setup();
  update(undefined);
  expect(screen.getByLabelText("Loading services")).toBeTruthy();
  update(undefined, "forbidden");
  expect(screen.getByText(/permission to manage services/)).toBeTruthy();
  await user.click(button("Retry"));
  expect(refresh).toHaveBeenCalledOnce();
  update([]);
  expect(screen.getByText("No exposed services")).toBeTruthy();
  update([{ ...service, name: "rpc" }]);
  expect(screen.getByRole("link")).toBeTruthy();
  await user.click(button("Copy address"));
  expect(copy).toHaveBeenCalledWith(service.url);
});
// Verifies: WEB-GLIS-33.01
it("reports a stale version without claiming success", async () => {
  const { user, change } = setup();
  change.mockRejectedValueOnce(
    Object.assign(new Error("conflict"), {
      statusCode: 409,
      body: { code: "stale_version" },
    }),
  );
  await user.click(button("Make public"));
  await user.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Make public",
    }),
  );
  const status = await screen.findByText(/changed after you reviewed it/);
  expect(status).toBeTruthy();
  expect(screen.queryByText(/Public access enabled/)).toBeNull();
});
// Verifies: WEB-GLIS-33
it("shows an accepted change as applying and keeps the server page", async () => {
  const { user, change, update } = setup();
  change.mockResolvedValueOnce({ applied: false });
  await user.click(button("Make public"));
  await user.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Make public",
    }),
  );
  await screen.findByText(/shows as applying/);
  update([{ ...service, applied: false }]);
  expect(screen.getByText("Applying change…")).toBeTruthy();
  expect(button("Make public").hasAttribute("disabled")).toBe(true);
});
