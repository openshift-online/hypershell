import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { GatewayOperationError } from "../application/gateway-types";
import { GatewayUiProvider } from "../gateway-ui-provider";
import { GatewayCreatePage } from "./gateway-create";

const { provisionGateway, navigate } = vi.hoisted(() => ({
  provisionGateway: vi.fn(),
  navigate: vi.fn(),
}));

function placementAvailability(available: readonly boolean[], kind = false) {
  const selectors = [
    ["network/public", "provider/aws"],
    ["network/vpn", "provider/aws"],
    ["network/public", "provider/ibm"],
    ["network/vpn", "provider/ibm"],
    ["network/public", "provider/aws", "runtime/kata"],
    ["network/vpn", "provider/aws", "runtime/kata"],
    ["network/public", "provider/ibm", "runtime/kata"],
    ["network/vpn", "provider/ibm", "runtime/kata"],
  ] as const;
  return {
    placements: [
      {
        available: kind,
        ...(!kind ? { reason: "no-eligible-cluster" as const } : {}),
        selector: ["provider/kind"] as const,
      },
      ...selectors.map((selector, index) => ({
        available: available[index] ?? false,
        ...(!available[index]
          ? { reason: "no-eligible-cluster" as const }
          : {}),
        selector,
      })),
    ],
  };
}

const availablePlacement = placementAvailability([
  true,
  true,
  true,
  false,
  false,
  false,
  true,
  false,
]);

const operations = {
  changeGatewayAccessRole: vi.fn(),
  createOpenShellGatewayServiceAccount: vi.fn(),
  grantGatewayAccess: vi.fn(),
  listGatewayAccess: vi.fn(),
  revokeGatewayAccess: vi.fn(),
  searchGatewayDirectory: vi.fn(),
  deleteOpenShellGatewayServiceAccount: vi.fn(),
  findGatewayPlacements: vi.fn(),
  findGrantablePlatformServiceAccounts: vi.fn(),
  lookupGatewayAccessServiceAccount: vi.fn(),
  getPlatformServiceAccountSubject: vi.fn(),
  getGateway: vi.fn(),
  getGatewayPlacement: vi.fn(),
  getGatewayPlacementAvailability: vi.fn(),
  getGatewayPlacements: vi.fn(),
  getOpenShellGatewayServiceAccount: vi.fn(),
  listGateways: vi.fn(),
  listOpenShellGatewayServiceAccounts: vi.fn(),
  provisionGateway,
  removeGateway: vi.fn(),
  renameGateway: vi.fn(),
  revokeOpenShellGatewayServiceAccount: vi.fn(),
  updateOpenShellGatewayServiceAccountRole: vi.fn(),
};

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <IntlProvider locale="en">
      <QueryClientProvider client={client}>
        <GatewayUiProvider
          gateways={operations}
          navigation={{
            collectionHref: "/",
            createHref: "/gateways/new",
            detailHref: (id: string) => `/gateways/${id}`,
            navigate,
          }}
        >
          <GatewayCreatePage />
        </GatewayUiProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
}

const networkQuestion =
  "Does the gateway need to reach GitLab or other internal Red Hat services?";

async function waitForChoices() {
  return screen.findByRole("radiogroup", { name: networkQuestion });
}

async function enterNameAndSelectPublic(
  user: ReturnType<typeof userEvent.setup>,
) {
  await user.type(
    screen.getByRole("textbox", { name: "Gateway name" }),
    "team-gateway",
  );
  await waitForChoices();
  await user.click(screen.getByRole("radio", { name: "No" }));
}

function radio(name: string) {
  const accessibleName =
    name === "IBM Cloud"
      ? "IBM (default)"
      : name === "Amazon Web Services"
        ? "AWS (For workloads that rely heavily on AWS services or data)"
        : name === "Yes"
          ? "Yes (requires Red Hat VPN)"
          : name;
  return screen.getByRole<HTMLInputElement>("radio", { name: accessibleName });
}

describe("GatewayCreatePage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      availablePlacement,
    );
    provisionGateway.mockResolvedValue({
      id: "gateway-1",
      name: "team-gateway",
    });
  });

  // Verifies: WEB-PLC-03.01, WEB-PLC-01.03
  it("defaults public placement to IBM Cloud", async () => {
    const user = userEvent.setup();
    renderPage();
    await enterNameAndSelectPublic(user);

    expect(radio("IBM Cloud").checked).toBe(true);
    expect(radio("Amazon Web Services").checked).toBe(false);
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    await waitFor(() => {
      expect(provisionGateway).toHaveBeenCalledWith({
        name: "team-gateway",
        placement: {
          excludedSelector: ["runtime/kata"],
          selector: ["network/public", "provider/ibm"],
        },
      });
    });
  });

  it("navigates to the connection tab after provisioning", async () => {
    const user = userEvent.setup();
    renderPage();
    await enterNameAndSelectPublic(user);
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    await waitFor(() => {
      expect(navigate).toHaveBeenCalledWith(
        "/gateways/gateway-1?tab=connection",
        {
          state: { gatewayProvisioned: true },
        },
      );
    });
  });

  it("submits an explicit Kata request when Kata is selected", async () => {
    const user = userEvent.setup();
    renderPage();
    await enterNameAndSelectPublic(user);
    await user.click(screen.getByRole("button", { name: "Advanced options" }));
    await user.click(screen.getByRole("radio", { name: "Yes, use Kata" }));
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    await waitFor(() => {
      expect(provisionGateway).toHaveBeenCalledWith({
        name: "team-gateway",
        placement: {
          selector: ["network/public", "provider/ibm", "runtime/kata"],
        },
      });
    });
  });

  // Verifies: WEB-PLC-03.01
  it("defaults multiple available options to Public and IBM Cloud", async () => {
    renderPage();

    await waitFor(() => {
      expect(radio("No").checked).toBe(true);
      expect(radio("IBM Cloud").checked).toBe(true);
    });
  });

  // Verifies: WEB-PLC-01.04, WEB-PLC-03.02
  it("forces AWS for VPN and disables IBM Cloud", async () => {
    const user = userEvent.setup();
    renderPage();
    await user.type(
      screen.getByRole("textbox", { name: "Gateway name" }),
      "team-gateway",
    );
    await waitForChoices();
    await user.click(radio("Yes"));

    expect(radio("Amazon Web Services").checked).toBe(true);
    expect(radio("IBM Cloud").disabled).toBe(true);
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    await waitFor(() => {
      expect(provisionGateway).toHaveBeenCalledWith({
        name: "team-gateway",
        placement: {
          excludedSelector: ["runtime/kata"],
          selector: ["network/vpn", "provider/aws"],
        },
      });
    });
  });

  it("allows IBM Cloud for VPN when its selector is available", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([true, true, true, true]),
    );
    const user = userEvent.setup();
    renderPage();

    await user.type(
      screen.getByRole("textbox", { name: "Gateway name" }),
      "team-gateway",
    );
    await waitForChoices();
    await user.click(radio("Yes"));

    expect(radio("IBM Cloud").disabled).toBe(false);
    expect(radio("IBM Cloud").checked).toBe(true);
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    await waitFor(() => {
      expect(provisionGateway).toHaveBeenCalledWith({
        name: "team-gateway",
        placement: {
          excludedSelector: ["runtime/kata"],
          selector: ["network/vpn", "provider/ibm"],
        },
      });
    });
  });

  it("loads all rendered placement selectors in one batch", async () => {
    renderPage();

    await waitFor(() => {
      expect(operations.getGatewayPlacementAvailability).toHaveBeenCalledTimes(
        1,
      );
    });
    expect(operations.getGatewayPlacementAvailability).toHaveBeenCalledWith(
      [
        ["provider/kind"],
        ["network/public", "provider/aws"],
        ["network/vpn", "provider/aws"],
        ["network/public", "provider/ibm"],
        ["network/vpn", "provider/ibm"],
        ["network/public", "provider/aws", "runtime/kata"],
        ["network/vpn", "provider/aws", "runtime/kata"],
        ["network/public", "provider/ibm", "runtime/kata"],
        ["network/vpn", "provider/ibm", "runtime/kata"],
      ],
      expect.any(AbortSignal),
    );
  });

  it("selects the only available network and provider", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([false, true, false, false]),
    );
    renderPage();

    await waitFor(() => {
      expect(radio("Yes").checked).toBe(true);
      expect(radio("Amazon Web Services").checked).toBe(true);
    });
  });

  it("selects the only available provider for public placement", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([false, false, true, false]),
    );
    renderPage();

    await waitFor(() => {
      expect(radio("No").checked).toBe(true);
      expect(radio("IBM Cloud").checked).toBe(true);
    });
  });

  // Verifies: WEB-PLC-02.02
  it("uses accessible radio groups with mutually exclusive choices", async () => {
    const user = userEvent.setup();
    renderPage();

    expect(await waitForChoices()).toBeTruthy();
    await user.click(screen.getByRole("radio", { name: "No" }));
    expect(radio("No").checked).toBe(true);
    await user.click(radio("Yes"));
    expect(radio("Yes").checked).toBe(true);
    expect(radio("No").checked).toBe(false);
  });

  // Verifies: WEB-PLC-06.01
  it("shows required placement and name errors without disabling submit", async () => {
    const user = userEvent.setup();
    renderPage();
    await waitFor(() => {
      expect(radio("IBM Cloud").checked).toBe(true);
    });
    const submit = screen.getByRole("button", { name: "Provision gateway" });
    await user.click(submit);

    expect((submit as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getAllByText("This field is required.")).toHaveLength(1);
    expect(provisionGateway).not.toHaveBeenCalled();
  });

  it("shows progress only while provisioning is pending", async () => {
    const user = userEvent.setup();
    let resolveProvision:
      ((gateway: { id: string; name: string }) => void) | undefined;
    provisionGateway.mockReturnValue(
      new Promise((resolve) => {
        resolveProvision = resolve;
      }),
    );
    renderPage();
    await enterNameAndSelectPublic(user);
    const submit = screen.getByRole("button", { name: "Provision gateway" });
    await user.click(submit);

    await waitFor(() => {
      expect((submit as HTMLButtonElement).disabled).toBe(true);
    });
    expect(submit.classList.contains("pf-m-progress")).toBe(true);
    resolveProvision?.({ id: "gateway-1", name: "team-gateway" });
    await waitFor(() => {
      expect(navigate).toHaveBeenCalledWith(
        "/gateways/gateway-1?tab=connection",
        { state: { gatewayProvisioned: true } },
      );
    });
  });

  // Verifies: WEB-PLC-05.01
  it("offers and defaults Kind when it is the only available placement", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([false, false, false, false], true),
    );
    const user = userEvent.setup();
    renderPage();

    expect(
      (
        await screen.findByRole<HTMLInputElement>("radio", {
          name: "Use Kind",
        })
      ).checked,
    ).toBe(true);
    expect(screen.queryByRole("radio", { name: "No" })).toBeNull();
    expect(
      screen.queryByRole("radio", { name: "Yes (requires Red Hat VPN)" }),
    ).toBeNull();
    expect(screen.queryByText("Public IBM Cloud")).toBeNull();
    await user.type(
      screen.getByRole("textbox", { name: "Gateway name" }),
      "team-gateway",
    );
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));
    await waitFor(() => {
      expect(provisionGateway).toHaveBeenCalledWith({
        name: "team-gateway",
        placement: { selector: ["provider/kind"] },
      });
    });
  });

  // Verifies: WEB-PLC-05.02
  it("keeps Kind visible when managed placement is also available", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([true, true, true, false], true),
    );
    renderPage();

    await waitFor(() => {
      expect(screen.getByRole("radio", { name: "Use Kind" })).toBeTruthy();
    });
    await waitFor(() => {
      expect(radio("No").checked).toBe(true);
    });
    expect(radio("Yes").checked).toBe(false);
  });

  it("does not show a default preview while availability loads", async () => {
    let resolveAvailability:
      ((value: ReturnType<typeof placementAvailability>) => void) | undefined;
    operations.getGatewayPlacementAvailability.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveAvailability = resolve;
        }),
    );
    renderPage();

    expect(screen.queryByText("Public IBM Cloud")).toBeNull();

    resolveAvailability?.(
      placementAvailability([false, false, false, false], true),
    );
    const kind = await screen.findByRole<HTMLInputElement>("radio", {
      name: "Use Kind",
    });
    expect(kind.checked).toBe(true);
    expect(screen.queryByText("Public IBM Cloud")).toBeNull();
  });

  it("fails closed when placement availability cannot be loaded", async () => {
    operations.getGatewayPlacementAvailability.mockRejectedValue(
      new Error("unavailable"),
    );
    renderPage();

    expect(
      await screen.findByText(
        "Couldn't load placement availability. Cloud placement is disabled until availability can be verified.",
      ),
    ).toBeTruthy();
    expect(radio("No").disabled).toBe(true);
    expect(radio("Yes").disabled).toBe(true);

    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  // Verifies: WEB-PLC-04.07
  it("explains that availability could not be checked on each disabled choice", async () => {
    operations.getGatewayPlacementAvailability.mockRejectedValue(
      new Error("unavailable"),
    );
    renderPage();

    await screen.findByText(
      "Couldn't load placement availability. Cloud placement is disabled until availability can be verified.",
    );
    const reasons = screen.getAllByText("Availability could not be checked.");
    expect(reasons).toHaveLength(2);
    expect(reasons.map((reason) => reason.id)).toEqual([
      "internal-services-no-description",
      "internal-services-yes-description",
    ]);
    expect(radio("No").getAttribute("aria-describedby")).toBe(
      "internal-services-no-description",
    );
    expect(radio("Yes").getAttribute("aria-describedby")).toBe(
      "internal-services-yes-description",
    );
    expect(
      screen.queryByText(
        "This option isn't available for the selected placement.",
      ),
    ).toBeNull();
  });

  // Verifies: WEB-PLC-04.06, WEB-PLC-10
  it("shows skeleton choices while availability loads", async () => {
    let resolveAvailability:
      ((value: ReturnType<typeof placementAvailability>) => void) | undefined;
    operations.getGatewayPlacementAvailability.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveAvailability = resolve;
        }),
    );
    const user = userEvent.setup();
    renderPage();

    expect(screen.getByText("Loading placement availability")).toBeTruthy();
    expect(screen.queryAllByRole("radio")).toHaveLength(0);
    expect(screen.queryByRole("progressbar")).toBeNull();
    const name = screen.getByRole<HTMLInputElement>("textbox", {
      name: "Gateway name",
    });
    await user.type(name, "team-gateway");
    expect(name.value).toBe("team-gateway");
    const submit = screen.getByRole("button", { name: "Provision gateway" });
    expect((submit as HTMLButtonElement).disabled).toBe(false);

    resolveAvailability?.(availablePlacement);
    expect(await waitForChoices()).toBeTruthy();
    expect(screen.queryByText("Loading placement availability")).toBeNull();
  });

  // Verifies: WEB-PLC-10.01
  it("uses network-specific availability and explains the backend reason", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([true, false, false, false]),
    );
    const user = userEvent.setup();
    renderPage();
    const vpn = await screen.findByRole<HTMLInputElement>("radio", {
      name: "Yes (requires Red Hat VPN)",
    });
    expect(vpn.disabled).toBe(true);
    expect(vpn.getAttribute("aria-describedby")).toBe(
      "internal-services-yes-description",
    );
    const vpnReason = await screen.findByText(
      "VPN is unavailable: no eligible managed cluster is connected.",
    );
    // WEB-PLC-04.08: the reason is visible text beside the choice, not a
    // tooltip or visually hidden text.
    expect(vpnReason.className).not.toContain("visuallyHidden");
    expect(vpn.closest(".pf-v6-c-radio")?.contains(vpnReason)).toBe(true);
    expect(screen.queryByRole("tooltip")).toBeNull();
    expect(vpnReason.id).toBe("internal-services-yes-description");
    expect(vpn.getAttribute("aria-describedby")).toBe(
      "internal-services-yes-description",
    );
    await user.click(screen.getByRole("radio", { name: "No" }));

    expect(radio("IBM Cloud").disabled).toBe(true);
    expect(radio("IBM Cloud").getAttribute("aria-describedby")).toBe(
      "cloud-provider-ibm-description",
    );
    const ibmReason = screen.getByText(
      "IBM Cloud is unavailable: no eligible managed cluster is connected.",
    );
    expect(ibmReason.id).toBe("cloud-provider-ibm-description");
    expect(
      radio("IBM Cloud").closest(".pf-v6-c-radio")?.contains(ibmReason),
    ).toBe(true);
  });

  // Verifies: WEB-PLC-06.03
  it("summarizes invalid fields with links and focuses the first one", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([false, false, false, false]),
    );
    const user = userEvent.setup();
    renderPage();
    await screen.findByText("No managed placement is currently available.");

    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    expect(
      await screen.findByText("Fix 2 fields before you continue"),
    ).toBeTruthy();
    const nameInput = screen.getByRole("textbox", { name: "Gateway name" });
    expect(document.activeElement).toBe(nameInput);
    expect(provisionGateway).not.toHaveBeenCalled();
    const nameLink = screen.getByRole("link", {
      name: "Gateway name: This field is required.",
    });
    expect(nameLink.getAttribute("href")).toBe("#gateway-name");
    await user.click(
      screen.getByRole("link", {
        name: "Network access: This field is required.",
      }),
    );
    expect(document.activeElement).toBe(
      screen.getByRole("radiogroup", { name: networkQuestion }),
    );

    await user.type(
      screen.getByRole("textbox", { name: "Gateway name" }),
      "team-gateway",
    );
    expect(
      await screen.findByText("Fix 1 field before you continue"),
    ).toBeTruthy();
    expect(
      screen.queryByRole("link", {
        name: "Gateway name: This field is required.",
      }),
    ).toBeNull();
  });

  // Verifies: WEB-PLC-06.03
  it("removes the summary when no field is invalid", async () => {
    const user = userEvent.setup();
    renderPage();
    await waitFor(() => {
      expect(radio("IBM Cloud").checked).toBe(true);
    });
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));
    expect(
      await screen.findByText("Fix 1 field before you continue"),
    ).toBeTruthy();

    await user.type(
      screen.getByRole("textbox", { name: "Gateway name" }),
      "team-gateway",
    );
    await waitFor(() => {
      expect(screen.queryByText("Fix 1 field before you continue")).toBeNull();
    });
  });

  // Verifies: WEB-PLC-06.04
  it("trims the name and requires a non-blank value", async () => {
    const user = userEvent.setup();
    renderPage();
    await waitFor(() => {
      expect(radio("IBM Cloud").checked).toBe(true);
    });
    await user.type(
      screen.getByRole("textbox", { name: "Gateway name" }),
      "   ",
    );
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    expect(await screen.findByText("This field is required.")).toBeTruthy();
    expect(provisionGateway).not.toHaveBeenCalled();
  });

  // Verifies: WEB-PLC-13.01
  it("shows the permission-limited alert when the create is denied", async () => {
    provisionGateway.mockRejectedValue(new GatewayOperationError("denied"));
    const user = userEvent.setup();
    renderPage();
    await enterNameAndSelectPublic(user);
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    expect(
      await screen.findByText(
        "You don't have permission to provision gateways",
      ),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "You do not have permission to do this. Ask a platform admin for help.",
      ),
    ).toBeTruthy();
    expect(screen.queryByText("Check the values and try again.")).toBeNull();
    const nameInput = screen.getByRole<HTMLInputElement>("textbox", {
      name: "Gateway name",
    });
    expect(nameInput.value).toBe("team-gateway");
    expect(radio("IBM Cloud").checked).toBe(true);
    expect(document.activeElement).not.toBe(nameInput);
  });

  // Verifies: WEB-PLC-13.02
  it("keeps the generic alert for other create failures", async () => {
    provisionGateway.mockRejectedValue(
      new GatewayOperationError("unavailable"),
    );
    const user = userEvent.setup();
    renderPage();
    await enterNameAndSelectPublic(user);
    await user.click(screen.getByRole("button", { name: "Provision gateway" }));

    expect(await screen.findByText("Gateway not provisioned")).toBeTruthy();
    expect(screen.getByText("Check the values and try again.")).toBeTruthy();
    expect(
      screen.queryByText("You don't have permission to provision gateways"),
    ).toBeNull();
    const submit = screen.getByRole("button", { name: "Provision gateway" });
    expect((submit as HTMLButtonElement).disabled).toBe(false);
    const nameInput = screen.getByRole<HTMLInputElement>("textbox", {
      name: "Gateway name",
    });
    expect(nameInput.value).toBe("team-gateway");
  });

  // Verifies: WEB-PLC-12.01, WEB-PLC-12.02
  it("stacks the preview card below the form under the md breakpoint", async () => {
    const user = userEvent.setup();
    renderPage();
    await enterNameAndSelectPublic(user);

    const form = screen.getByRole("form", { name: "Provision gateway" });
    const formClasses = form.parentElement?.className.split(" ") ?? [];
    const preview = screen.getByText("Public IBM Cloud");
    const previewColumn = preview.closest(".pf-v6-l-grid__item");
    const previewClasses = previewColumn?.className.split(" ") ?? [];
    // Below md each column takes the full width, so the preview stacks.
    expect(formClasses).toContain("pf-m-7-col-on-md");
    expect(formClasses).not.toContain("pf-m-7-col");
    expect(previewClasses).toContain("pf-m-5-col-on-md");
    expect(previewClasses).not.toContain("pf-m-5-col");
  });

  it("explains when neither managed nor local placement is available", async () => {
    operations.getGatewayPlacementAvailability.mockResolvedValue(
      placementAvailability([false, false, false, false]),
    );
    renderPage();

    expect(
      await screen.findByText("No managed placement is currently available."),
    ).toBeTruthy();
    expect(screen.queryByRole("radio", { name: "Kind" })).toBeNull();
    expect(screen.queryByText("Public IBM Cloud")).toBeNull();
  });
});
