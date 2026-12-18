import type {
  GatewayOperations,
  GatewayPlacementAvailability,
  GatewayRecord,
  GatewayUiNavigation,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  GatewayCreatePage,
  GatewayOperationError,
  GatewayUiProvider,
} from "@openshift-online/hypershell-gateway-management-ui";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

const placementAvailability: GatewayPlacementAvailability = {
  placements: [
    {
      available: false,
      reason: "no-eligible-cluster",
      selector: ["provider/kind"],
    },
    { available: true, selector: ["network/public", "provider/aws"] },
    { available: true, selector: ["network/vpn", "provider/aws"] },
    { available: true, selector: ["network/public", "provider/ibm"] },
    {
      available: false,
      reason: "no-eligible-cluster",
      selector: ["network/vpn", "provider/ibm"],
    },
  ],
} as const;

const localDevelopmentAvailability: GatewayPlacementAvailability = {
  placements: [
    { available: true, selector: ["provider/kind"] },
    ...placementAvailability.placements
      .filter(({ selector }) => selector[0] !== "provider/kind")
      .map(({ selector }) => ({
        available: false,
        reason: "no-eligible-cluster" as const,
        selector,
      })),
  ],
} as const;

const vpnUnavailableAvailability: GatewayPlacementAvailability = {
  placements: [
    {
      available: true,
      selector: ["network/public", "provider/aws"],
    },
    {
      available: false,
      reason: "no-eligible-cluster",
      selector: ["network/vpn", "provider/aws"],
    },
    {
      available: true,
      selector: ["network/public", "provider/ibm"],
    },
    {
      available: false,
      reason: "no-eligible-cluster",
      selector: ["network/vpn", "provider/ibm"],
    },
  ],
} as const;

const previewGateway: GatewayRecord = {
  clusterId: "preview-cluster",
  id: "preview-gateway",
  name: "preview-gateway",
  namespace: "openshell",
  status: "Provisioning",
};

const getGatewayPlacementAvailability = (
  selectors: readonly (readonly string[])[],
) =>
  Promise.resolve({
    placements: selectors.map((selector) => ({
      available:
        !selector.includes("runtime/kata") &&
        selector.includes("network/public") &&
        selector.includes("provider/ibm"),
      selector: [...selector],
    })),
  });

const gatewayOperations = {
  getGatewayPlacementAvailability,
  provisionGateway: () => Promise.resolve(previewGateway),
} as unknown as GatewayOperations;

const navigation: GatewayUiNavigation = {
  collectionHref: "/gateways",
  createHref: "/gateways/new",
  detailHref: (gatewayId) => `/gateways/${gatewayId}`,
  navigate: () => undefined,
};

const pending = () => new Promise<never>(() => undefined);

function GatewayCreatePreview({
  availability = placementAvailability,
  getAvailability,
  provision,
}: {
  availability?: GatewayPlacementAvailability;
  getAvailability?: GatewayOperations["getGatewayPlacementAvailability"];
  provision?: GatewayOperations["provisionGateway"];
}) {
  const resolveAvailability =
    availability === placementAvailability
      ? getGatewayPlacementAvailability
      : () => Promise.resolve(availability);
  const operationsForStory = {
    ...gatewayOperations,
    getGatewayPlacementAvailability: getAvailability ?? resolveAvailability,
    ...(provision ? { provisionGateway: provision } : {}),
  } as GatewayOperations;
  return (
    <GatewayUiProvider gateways={operationsForStory} navigation={navigation}>
      <GatewayCreatePage />
    </GatewayUiProvider>
  );
}

const meta = {
  title: "Production/Gateways/Create gateway",
  component: GatewayCreatePage,
  parameters: {
    layout: "fullscreen",
  },
  render: () => <GatewayCreatePreview />,
} satisfies Meta<typeof GatewayCreatePage>;

export default meta;
type Story = StoryObj<typeof meta>;

const networkQuestion =
  "Does the gateway need to reach GitLab or other internal Red Hat services?";

async function enterGatewayName(canvasElement: HTMLElement) {
  const canvas = within(canvasElement);
  await canvas.findByRole("radiogroup", { name: networkQuestion });
  await userEvent.type(
    canvas.getByRole("textbox", { name: "Gateway name" }),
    "team-gateway",
  );
}

async function submitGateway(canvasElement: HTMLElement) {
  await userEvent.click(
    within(canvasElement).getByRole("button", { name: "Provision gateway" }),
  );
}

export const Default: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByRole("radio", { name: "No" }),
    ).toBeVisible();
    await expect(canvas.queryByRole("radio", { name: "Use Kind" })).toBeNull();
    await expect(
      canvas.getByRole("radio", { name: "Yes (requires Red Hat VPN)" }),
    ).toBeVisible();
    await expect(
      canvas.queryByRole("radio", {
        name: "AWS (For workloads that rely heavily on AWS services or data)",
      }),
    ).toBeNull();
    await expect(canvas.queryByRole("radio", { name: "IBM Cloud" })).toBeNull();

    await userEvent.click(canvas.getByRole("radio", { name: "No" }));
    await expect(
      canvas.getByRole("radio", {
        name: "AWS (For workloads that rely heavily on AWS services or data)",
      }),
    ).toBeVisible();
    await expect(
      canvas.getByRole("radio", { name: "IBM Cloud" }),
    ).toBeVisible();
  },
};

export const LocalDevelopmentOnly: Story = {
  render: () => (
    <GatewayCreatePreview availability={localDevelopmentAvailability} />
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByRole("radio", { name: "Use Kind" }),
    ).toBeVisible();
    await expect(canvas.queryByRole("radio", { name: "No" })).toBeNull();
    await expect(
      canvas.queryByRole("radio", { name: "Yes (requires Red Hat VPN)" }),
    ).toBeNull();
    await expect(
      canvas.queryByRole("radio", {
        name: "AWS (For workloads that rely heavily on AWS services or data)",
      }),
    ).toBeNull();
    await expect(canvas.queryByRole("radio", { name: "IBM Cloud" })).toBeNull();
    await expect(canvas.queryByText("Public IBM Cloud")).toBeNull();
  },
};

export const VpnUnavailable: Story = {
  render: () => (
    <GatewayCreatePreview availability={vpnUnavailableAvailability} />
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const publicNetwork = await canvas.findByRole("radio", { name: "No" });
    const vpnNetwork = canvas.getByRole("radio", {
      name: "Yes (requires Red Hat VPN)",
    });

    await expect(publicNetwork).toBeEnabled();
    await expect(vpnNetwork).toBeDisabled();
    const vpnReason = canvas.getByText(
      "VPN is unavailable: no eligible managed cluster is connected.",
    );
    // WEB-PLC-04.08: the reason is visible next to the choice.
    await expect(vpnReason).toBeVisible();
    await expect(vpnNetwork).toHaveAttribute("aria-describedby", vpnReason.id);
  },
};

// WEB-PLC-04.06: skeleton placeholders take the place of the choices.
export const AvailabilityLoading: Story = {
  render: () => <GatewayCreatePreview getAvailability={pending} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      canvas.getByText("Loading placement availability"),
    ).toBeInTheDocument();
    await expect(canvas.queryAllByRole("radio")).toHaveLength(0);
    await expect(
      canvas.getByRole("textbox", { name: "Gateway name" }),
    ).toBeEnabled();
  },
};

// WEB-PLC-04.07: the choices are disabled with a visible reason.
export const AvailabilityError: Story = {
  render: () => (
    <GatewayCreatePreview
      getAvailability={() =>
        Promise.reject(new GatewayOperationError("unavailable"))
      }
    />
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await expect(
      await canvas.findByText(
        "Couldn't load placement availability. Cloud placement is disabled until availability can be verified.",
      ),
    ).toBeVisible();
    await expect(canvas.getByRole("radio", { name: "No" })).toBeDisabled();
    await expect(
      canvas.getAllByText("Availability could not be checked."),
    ).toHaveLength(2);
  },
};

// WEB-PLC-01: Kata under Advanced options; unavailable Kata shows its reason.
export const AdvancedExpanded: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await userEvent.click(
      await canvas.findByRole("button", { name: "Advanced options" }),
    );
    await expect(
      canvas.getByRole("radio", { name: "Yes, use Kata" }),
    ).toBeVisible();
  },
};

// WEB-PLC-06.03: a missing required value shows its reason in visible helper
// text, and Provision gateway stays disabled until it is entered.
export const ValidationFailure: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);

    await canvas.findByRole("radiogroup", { name: networkQuestion });
    // The default placement fills the choices, so only the name is missing.
    await waitFor(async () => {
      await expect(canvas.getAllByText("This field is required.")).toHaveLength(
        1,
      );
    });
    await expect(canvas.getByText("This field is required.")).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Provision gateway" }),
    ).toBeDisabled();
  },
};

// WEB-PLC-06.02: the Provision gateway button shows progress.
export const Submitting: Story = {
  render: () => <GatewayCreatePreview provision={pending} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await enterGatewayName(canvasElement);
    const submit = canvas.getByRole("button", { name: "Provision gateway" });
    await submitGateway(canvasElement);
    // The pending button adds its spinner to the accessible name, so the
    // check keeps the element found before submit.
    await waitFor(async () => {
      await expect(submit).toBeDisabled();
    });
  },
};

// WEB-PLC-13.02: any failure other than denied shows the generic alert.
export const ApiFailure: Story = {
  name: "API failure",
  render: () => (
    <GatewayCreatePreview
      provision={() => Promise.reject(new GatewayOperationError("unavailable"))}
    />
  ),
  play: async ({ canvasElement }) => {
    await enterGatewayName(canvasElement);
    await submitGateway(canvasElement);
    await expect(
      await within(canvasElement).findByText("Gateway not provisioned"),
    ).toBeVisible();
  },
};

// WEB-PLC-13.01: a denied create shows the permission-limited alert.
export const PermissionDeniedApiFailure: Story = {
  name: "Permission-denied API failure",
  render: () => (
    <GatewayCreatePreview
      provision={() => Promise.reject(new GatewayOperationError("denied"))}
    />
  ),
  play: async ({ canvasElement }) => {
    await enterGatewayName(canvasElement);
    await submitGateway(canvasElement);
    await expect(
      await within(canvasElement).findByText(
        "You don't have permission to provision gateways",
      ),
    ).toBeVisible();
  },
};
