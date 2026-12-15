import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import { GatewayConnectionSteps } from "./gateway-connection-steps";
import {
  buildOpenShellInstallCommand,
  type GatewayConnection,
  installDocsUrl,
  shellArgument,
} from "./gateway-connections";

const readyGateway: GatewayConnection = {
  clusterId: "cluster-east",
  clusterName: "local-kind",
  consoleUrl: "https://console.example.test",
  endpoint: "https://gateway.example.test:443",
  gatewayVersion: "0.0.109",
  id: "gateway-1",
  name: "gateway-1",
  oidcAudience: "openshell-cli",
  oidcClientId: "openshell-cli",
  oidcIssuer: "https://issuer.example.test/realms/openshell",
  phase: "Running",
  status: "Running",
};

const stepTitles = [
  "Install the OpenShell CLI",
  "Add this gateway",
  "Create the EnMaaS provider profile",
  "Import the EnMaaS provider profile",
  "Connect this gateway to EnMaaS",
  "Create a Claude sandbox",
  "Open Claude in the sandbox",
] as const;

function renderSteps(
  gateway: GatewayConnection = readyGateway,
  isProvisioning = false,
) {
  return render(
    <IntlProvider locale="en">
      <GatewayConnectionSteps
        gateway={gateway}
        isProvisioning={isProvisioning}
      />
    </IntlProvider>,
  );
}

// The polite live region that follows the Copy all commands button.
function copyAllAnnouncement(copyAll: HTMLElement): Element {
  const region = copyAll.nextElementSibling;
  if (region?.getAttribute("aria-live") !== "polite") {
    throw new Error("Copy all commands has no live region.");
  }
  return region;
}

function expandedToggles() {
  return screen
    .getAllByRole("button")
    .filter((button) => button.getAttribute("aria-expanded") === "true");
}

function getStepToggle(title: string) {
  const escapedTitle = title.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return screen.getByRole("button", {
    name: new RegExp(`^\\d+${escapedTitle}(?:One-time)?$`, "u"),
  });
}

describe("GatewayConnectionSteps", () => {
  it("renders the mockup's seven guided setup steps", () => {
    renderSteps();

    stepTitles.forEach((title) => {
      expect(getStepToggle(title)).toBeTruthy();
    });
    expect(screen.getAllByText("One-time")).toHaveLength(5);
    expect(
      screen.getByRole("button", { name: "Copy all commands" }),
    ).toBeTruthy();
    expect(screen.getByText("Before you begin")).toBeTruthy();
    const installDocs = screen.getByRole("link", {
      name: "View installation documentation (opens in a new tab)",
    });
    expect(installDocs.getAttribute("href")).toBe(installDocsUrl);
    expect(installDocs.getAttribute("target")).toBe("_blank");
    expect(installDocs.getAttribute("rel")).toContain("noopener");
  });

  it("expands only one connection step at a time", async () => {
    const user = userEvent.setup();
    renderSteps();

    expect(expandedToggles()).toHaveLength(0);
    await user.click(getStepToggle("Add this gateway"));
    expect(expandedToggles()).toHaveLength(1);
    expect(
      getStepToggle("Add this gateway").getAttribute("aria-expanded"),
    ).toBe("true");
    expect(
      getStepToggle("Install the OpenShell CLI").getAttribute("aria-expanded"),
    ).toBe("false");
    await user.click(getStepToggle("Add this gateway"));
    expect(expandedToggles()).toHaveLength(0);
  });

  it("copies every resolved command from the guided setup", async () => {
    const user = userEvent.setup();
    renderSteps();

    await user.click(screen.getByRole("button", { name: "Copy all commands" }));

    const copied = await navigator.clipboard.readText();
    expect(copied).toContain(buildOpenShellInstallCommand(readyGateway));
    expect(copied).toContain("openshell gateway add");
    expect(copied).toContain("openshell gateway select gateway-1");
    expect(copied).toContain("cat > enmaas.yaml <<'YAML'");
    expect(copied).toContain(
      "openshell profile import -f enmaas.yaml --global",
    );
    expect(copied).toContain("openshell provider create");
    expect(copied).toContain("--type enmaas");
    expect(copied).toContain("openshell sandbox create");
    expect(copied).toContain("openshell sandbox connect enmaas-claude");
  });

  // Verifies: WEB-GLIS-26, WEB-GLIS-11
  it("uses the fleet default resources in the sandbox command", async () => {
    const user = userEvent.setup();
    const { unmount } = render(
      <IntlProvider locale="en">
        <GatewayConnectionSteps
          gateway={readyGateway}
          sandboxResources={{ cpu: "2", memory: "4Gi" }}
        />
      </IntlProvider>,
    );

    await user.click(screen.getByRole("button", { name: "Copy all commands" }));
    const withDefaults = await navigator.clipboard.readText();
    expect(withDefaults).toContain("  --cpu 2 \\\n");
    expect(withDefaults).toContain("  --memory 4Gi \\\n");
    expect(withDefaults).not.toContain("--cpu 500m");
    expect(withDefaults).not.toContain("--memory 512Mi");
    unmount();

    renderSteps();
    await user.click(screen.getByRole("button", { name: "Copy all commands" }));
    const withoutDefaults = await navigator.clipboard.readText();
    expect(withoutDefaults).not.toContain("--cpu");
    expect(withoutDefaults).not.toContain("--memory");
  });

  it("keeps multiline provider and sandbox commands executable", async () => {
    const user = userEvent.setup();
    renderSteps();

    await user.click(screen.getByRole("button", { name: "Copy all commands" }));

    const copied = await navigator.clipboard.readText();
    expect(copied).toContain("openshell provider create \\\n");
    expect(copied).not.toContain("openshell provider create\n");
    expect(copied).toContain("openshell sandbox create \\\n");
    expect(copied).not.toContain("openshell sandbox create\n");
    expect(copied).toContain("--global-profile \\\n    --from-existing\n");
  });

  it("escapes the Claude settings JSON inside the sandbox startup command", async () => {
    const user = userEvent.setup();
    renderSteps();

    await user.click(screen.getByRole("button", { name: "Copy all commands" }));

    const copied = await navigator.clipboard.readText();
    expect(copied).toContain(
      `-- bash -lc "claude --bare --settings '{\\"modelPicker\\":{\\"options\\":[{\\"model\\":`,
    );
    expect(copied).toContain(`; exec bash -l"`);
  });

  it("safely encodes a gateway name in the gateway lookup command", async () => {
    const user = userEvent.setup();
    const unsafeGatewayName = 'gateway"; touch compromised; #';
    renderSteps({ ...readyGateway, name: unsafeGatewayName });

    await user.click(screen.getByRole("button", { name: "Copy all commands" }));

    const copied = await navigator.clipboard.readText();
    expect(copied).toContain(
      `grep -qF -- ${shellArgument(`"name": "${unsafeGatewayName}"`)}`,
    );
    expect(copied).toContain(
      `openshell gateway select ${shellArgument(unsafeGatewayName)}`,
    );
  });

  // Verifies: WEB-GLIS-11.06
  it("announces a successful copy-all operation", async () => {
    const user = userEvent.setup();
    renderSteps();
    const copyAll = screen.getByRole("button", { name: "Copy all commands" });

    await user.click(copyAll);

    await waitFor(() => {
      expect(copyAll.textContent).toContain("Copied");
      expect(copyAllAnnouncement(copyAll).textContent).toBe("Copied");
    });
  });

  // Verifies: WEB-GLIS-11.07
  it("reports and announces a failed copy-all operation", async () => {
    const user = userEvent.setup();
    const clipboardWrite = vi
      .spyOn(navigator.clipboard, "writeText")
      .mockRejectedValue(new Error("denied"));
    renderSteps();
    const copyAll = screen.getByRole("button", { name: "Copy all commands" });

    await user.click(copyAll);

    expect(await screen.findByText("Copy failed")).toBeTruthy();
    expect(copyAllAnnouncement(copyAll).textContent).toBe(
      "Couldn't copy to the clipboard. Copy each command manually, or try again.",
    );
    expect(copyAll.textContent).not.toContain("Copied");
    clipboardWrite.mockRestore();
  });

  // Verifies: WEB-GLIS-11.07
  it("shows the copy-all failure state when the browser has no clipboard API", async () => {
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: undefined,
    });
    try {
      renderSteps();
      const copyAll = screen.getByRole("button", { name: "Copy all commands" });

      fireEvent.click(copyAll);

      expect(await screen.findByText("Copy failed")).toBeTruthy();
      expect(copyAllAnnouncement(copyAll).textContent).toBe(
        "Couldn't copy to the clipboard. Copy each command manually, or try again.",
      );
    } finally {
      if (original) {
        Object.defineProperty(navigator, "clipboard", original);
      } else {
        Reflect.deleteProperty(navigator, "clipboard");
      }
    }
  });

  it("uses form values in the provider and sandbox commands", async () => {
    const user = userEvent.setup();
    renderSteps();

    await user.click(getStepToggle("Connect this gateway to EnMaaS"));
    fireEvent.change(screen.getByLabelText("Provider name"), {
      target: { value: "acme" },
    });
    await user.click(
      screen.getByRole("button", {
        name: "Copy command for step 5, Connect this gateway to EnMaaS",
      }),
    );
    const providerCommand = await navigator.clipboard.readText();
    expect(providerCommand).toContain("--name acme");
    expect(providerCommand).toContain("openshell provider create");
    // The macOS CLI wrapper runs OpenShell in a container and forwards only
    // the variables it is told about, so the key must be named explicitly.
    expect(providerCommand).toContain(
      'ANTHROPIC_API_KEY="$ENMAAS_KEY" OPENSHELL_FORWARD_ENV=ANTHROPIC_API_KEY openshell provider create',
    );

    await user.click(getStepToggle("Create a Claude sandbox"));
    fireEvent.change(screen.getByLabelText("Sandbox name"), {
      target: { value: "scratch" },
    });
    fireEvent.change(screen.getByLabelText("Claude model"), {
      target: { value: "acme-model" },
    });
    await user.click(
      screen.getByRole("button", {
        name: "Copy command for step 6, Create a Claude sandbox",
      }),
    );
    const sandboxCommand = await navigator.clipboard.readText();
    expect(sandboxCommand).toContain("--name scratch");
    expect(sandboxCommand).toContain("--provider acme");
    expect(sandboxCommand).toContain("--model acme-model");

    await user.click(getStepToggle("Open Claude in the sandbox"));
    await user.click(
      screen.getByRole("button", {
        name: "Copy command for step 7, Open Claude in the sandbox",
      }),
    );
    expect(await navigator.clipboard.readText()).toBe(
      "openshell sandbox connect scratch",
    );
  });

  it("keeps the gateway step pending while provisioning", async () => {
    const user = userEvent.setup();
    renderSteps(readyGateway, true);

    await user.click(getStepToggle("Add this gateway"));

    expect(screen.getByText("Waiting for gateway provisioning")).toBeTruthy();
    expect(
      screen.queryByRole("button", {
        name: "Copy command for step 2, Add this gateway",
      }),
    ).toBeNull();
  });

  it("withholds gateway-dependent commands until provisioning completes", async () => {
    const user = userEvent.setup();
    renderSteps({ ...readyGateway, phase: "Provisioning" }, true);

    const gatewayDependentSteps = [
      { number: 4, title: "Import the EnMaaS provider profile" },
      { number: 5, title: "Connect this gateway to EnMaaS" },
      { number: 6, title: "Create a Claude sandbox" },
      { number: 7, title: "Open Claude in the sandbox" },
    ];

    for (const { number, title } of gatewayDependentSteps) {
      await user.click(getStepToggle(title));
      expect(screen.getByText("Waiting for gateway provisioning")).toBeTruthy();
      expect(
        screen.queryByRole("button", {
          name: `Copy command for step ${String(number)}, ${title}`,
        }),
      ).toBeNull();
    }

    expect(screen.queryByLabelText("Provider name")).toBeNull();
    expect(screen.queryByLabelText("Sandbox name")).toBeNull();
  });

  it("omits unavailable commands from copy-all", async () => {
    const user = userEvent.setup();
    renderSteps({ ...readyGateway, gatewayVersion: undefined });

    await user.click(screen.getByRole("button", { name: "Copy all commands" }));

    const copied = await navigator.clipboard.readText();
    expect(copied).not.toContain("OPENSHELL_VERSION=");
    expect(copied).toContain("openshell gateway add");
    await waitFor(() => {
      expect(getStepToggle("Install the OpenShell CLI")).toBeTruthy();
    });
  });
});
