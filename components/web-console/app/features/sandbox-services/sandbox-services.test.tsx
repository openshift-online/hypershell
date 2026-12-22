import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { it, expect, vi } from "vitest";
import {
  type AccessChange,
  modeInEffect,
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
const appManaged: Service = { ...service, access: "public" };
const switchLabel = "Switch to application-managed authentication";
const restoreLabel = "Restore HyperShell SSO";

function setup(initial: Service[] = [service]) {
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
      <MemoryRouter>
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
      </MemoryRouter>
    </IntlProvider>
  );
  const { container, rerender } = render(view(initial));
  return {
    user: userEvent.setup(),
    change,
    container,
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
const dialog = () => within(screen.getByRole("dialog"));
const failure = (statusCode: number, code?: string) =>
  Object.assign(new Error("request failed"), {
    statusCode,
    body: code ? { code } : {},
  });

it("derives the mode in effect from the desired mode and applied", () => {
  expect(modeInEffect(service)).toBe("authenticated");
  expect(modeInEffect(appManaged)).toBe("public");
  expect(modeInEffect({ ...appManaged, applied: false })).toBe("authenticated");
  expect(modeInEffect({ ...service, applied: false })).toBe("public");
});

// Verifies: WEB-GLIS-33, WEB-GLIS-33.11
it("names both modes and links the heading to the authentication article", () => {
  const { container } = setup([service, { ...appManaged, host: "b.example" }]);
  expect(screen.getByText(/use HyperShell SSO by default/)).toBeTruthy();
  const article = screen.getByRole("link", {
    name: "Sandbox service authentication",
  });
  expect(article.getAttribute("href")).toBe("/docs/services/authentication");
  expect(article.hasAttribute("target")).toBe(false);
  // The label treatments stay: blue for HyperShell SSO, orange for
  // application-managed authentication.
  expect(
    screen.getByText("HyperShell SSO").closest(".pf-v6-c-label")?.className,
  ).toContain("pf-m-blue");
  expect(
    screen
      .getByText("Application-managed authentication")
      .closest(".pf-v6-c-label")?.className,
  ).toContain("pf-m-orange");
  expect(button(switchLabel)).toBeTruthy();
  expect(button(restoreLabel)).toBeTruthy();
  expect(container.textContent).not.toMatch(/\bpublic\b|sign-in required/iu);
});

// Verifies: WEB-GLIS-33.01, WEB-GLIS-33.09
it("requires confirmation for the observed service and restores HyperShell SSO directly", async () => {
  const { user, change, update } = setup();
  await user.click(button(switchLabel));
  const confirmation = dialog();
  expect(
    confirmation.getByRole("heading", {
      name: /Switch to application-managed authentication\?/,
    }),
  ).toBeTruthy();
  expect(confirmation.getByText(service.name)).toBeTruthy();
  expect(confirmation.getByText(service.url)).toBeTruthy();
  expect(
    confirmation.getByText(/Anyone on the internet can reach this service/),
  ).toBeTruthy();
  expect(
    confirmation.getAllByRole("code").map((node) => node.textContent),
  ).toContain("--authorization-mode bearer-passthrough");
  expect(confirmation.getByText("openshell service list demo")).toBeTruthy();
  expect(
    confirmation.getByText(/is off by default\. HyperShell cannot verify it\./),
  ).toBeTruthy();
  expect(
    confirmation.getByText(/stops receiving HyperShell identity headers/),
  ).toBeTruthy();
  const text = screen.getByRole("dialog").textContent;
  expect(text).not.toMatch(/\bverified\b|\bpublic\b/iu);
  const article = confirmation.getByRole("link", {
    name: "Sandbox service authentication (opens in a new tab)",
  });
  expect(article.getAttribute("href")).toBe("/docs/services/authentication");
  expect(article.getAttribute("target")).toBe("_blank");
  expect(article.getAttribute("rel")).toContain("noopener");
  const confirm = confirmation.getByRole("button", { name: switchLabel });
  expect(confirm.className).toContain("pf-m-danger");
  expect(change).not.toHaveBeenCalled();

  await user.click(confirm);
  expect(change).toHaveBeenCalledWith(service);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.getByRole("status").textContent).toContain(
    "Application-managed authentication is in effect for demo.apps.hypershell.localhost.",
  );

  update([appManaged]);
  await user.click(button(restoreLabel));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(change).toHaveBeenLastCalledWith(appManaged);
  expect(screen.getByRole("status").textContent).toContain(
    "HyperShell SSO is in effect for demo.apps.hypershell.localhost.",
  );
});

// Verifies: WEB-GLIS-33.02
it("disables an open confirmation if a route is replaced or inventory fails", async () => {
  const { user, change, update } = setup();
  await user.click(button(switchLabel));
  update([{ ...service, version: "2" }]);
  const confirm = dialog().getByRole("button", { name: switchLabel });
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
  expect(screen.getByRole("link", { name: service.url })).toBeTruthy();
  expect(screen.getByText("HTTPS")).toBeTruthy();
  await user.click(button("Copy address"));
  expect(copy).toHaveBeenCalledWith(service.url);
});

// Verifies: WEB-GLIS-33.01
it("keeps keyboard focus on the pending switch without submitting twice", async () => {
  const { user, change } = setup();
  const pending = Promise.withResolvers<AccessChange>();
  change.mockReturnValueOnce(pending.promise);
  await user.click(button(switchLabel));
  const confirm = dialog().getByRole("button", { name: switchLabel });
  await user.click(confirm);
  expect(confirm.getAttribute("aria-disabled")).toBe("true");
  expect(document.activeElement).toBe(confirm);
  await user.keyboard("{Enter}");
  expect(change).toHaveBeenCalledOnce();
  pending.reject(failure(403, "forbidden"));
  await dialog().findByText(/You do not have permission to change/);
  expect(document.activeElement).toBe(confirm);
  expect(confirm.hasAttribute("aria-disabled")).toBe(false);
});

// Verifies: WEB-GLIS-33.01
it.each([
  [
    "a stale version",
    failure(409, "stale_version"),
    "The service changed after you reviewed it. Refresh and review the current service.",
  ],
  [
    "a missing permission",
    failure(403, "forbidden"),
    "You do not have permission to change the authentication mode of this service. Ask a gateway owner or administrator.",
  ],
  [
    "a removed service",
    failure(404, "service_not_found"),
    "The service is no longer in the current inventory. Refresh the inventory.",
  ],
  [
    "a disconnected controller",
    failure(409, "inventory_unavailable"),
    "Service exposure is not enabled or the cluster controller is disconnected. Try again when the gateway reports its services.",
  ],
  [
    "an unavailable inventory",
    failure(503, "inventory_unavailable"),
    "The service inventory could not be updated. Try again later.",
  ],
  [
    "another conflict",
    failure(409, "route_conflict"),
    "The authentication mode could not be changed (reason: route_conflict). Refresh and check the current service.",
  ],
  [
    "an unknown failure",
    new Error("network"),
    "The authentication mode could not be changed. Refresh and check the current service.",
  ],
])(
  "keeps the confirmation open with the reason of %s",
  async (_case, rejection, reason) => {
    const { user, change } = setup();
    change.mockRejectedValueOnce(rejection);
    await user.click(button(switchLabel));
    await user.click(dialog().getByRole("button", { name: switchLabel }));
    expect(
      await dialog().findByText(
        "Could not switch demo.apps.hypershell.localhost to application-managed authentication.",
      ),
    ).toBeTruthy();
    expect(
      dialog().getByRole("heading", { level: 2, name: /Could not switch/ }),
    ).toBeTruthy();
    expect(dialog().getByText(reason)).toBeTruthy();
    expect(screen.queryByText(/is in effect|is being applied/)).toBeNull();
    // The reviewed service is unchanged, so the owner can retry.
    const confirm = dialog().getByRole("button", { name: switchLabel });
    expect(confirm.hasAttribute("disabled")).toBe(false);
  },
);

// Verifies: WEB-GLIS-33.10
it("shows an accepted change as being applied and lets the owner reverse it", async () => {
  const { user, change, update } = setup();
  change.mockResolvedValueOnce({ applied: false });
  await user.click(button(switchLabel));
  await user.click(dialog().getByRole("button", { name: switchLabel }));
  expect(screen.getByRole("status").textContent).toContain(
    "The switch to application-managed authentication for demo.apps.hypershell.localhost is being applied. HyperShell SSO stays in effect until the gateway applies it.",
  );
  const pending = { ...appManaged, applied: false };
  update([pending]);
  expect(screen.getByText("HyperShell SSO")).toBeTruthy();
  expect(
    screen.getByText(
      "Switch to application-managed authentication is being applied",
    ),
  ).toBeTruthy();
  const reverse = button(restoreLabel);
  expect(reverse.hasAttribute("disabled")).toBe(false);

  change.mockResolvedValueOnce({ applied: false });
  await user.click(reverse);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(change).toHaveBeenLastCalledWith(pending);
  expect(screen.getByRole("status").textContent).toContain(
    "The switch to HyperShell SSO for demo.apps.hypershell.localhost is being applied. Application-managed authentication stays in effect until the gateway applies it.",
  );
  update([{ ...service, applied: false }]);
  expect(screen.getByText("Application-managed authentication")).toBeTruthy();
  expect(
    screen.getByText("Switch to HyperShell SSO is being applied"),
  ).toBeTruthy();
  expect(button(switchLabel)).toBeTruthy();
});

// Verifies: WEB-GLIS-33.09
it("prevents a duplicate restore and announces its failure with the reason", async () => {
  const { user, change } = setup([appManaged]);
  let reject: (reason: unknown) => void = () => undefined;
  change.mockReturnValueOnce(
    new Promise<AccessChange>((_resolve, rejectChange) => {
      reject = rejectChange;
    }),
  );
  await user.click(button(restoreLabel));
  // A loading button also names its spinner.
  const restoring = screen.getByRole("button", {
    name: /Restore HyperShell SSO/,
  });
  expect(restoring.hasAttribute("disabled")).toBe(true);
  await user.click(restoring);
  expect(change).toHaveBeenCalledOnce();

  reject(failure(503, "inventory_unavailable"));
  const status = screen.getByRole("status");
  expect(
    await within(status).findByRole("heading", {
      level: 3,
      name: /Could not restore/,
    }),
  ).toBeTruthy();
  expect(
    await within(status).findByText(
      "Could not restore HyperShell SSO for demo.apps.hypershell.localhost.",
    ),
  ).toBeTruthy();
  expect(status.textContent).toContain(
    "The service inventory could not be updated. Try again later.",
  );
  expect(button(restoreLabel).hasAttribute("disabled")).toBe(false);
});
