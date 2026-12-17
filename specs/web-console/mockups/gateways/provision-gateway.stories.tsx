import type { Meta, StoryObj } from "@storybook/react-vite";

import { ProvisionGatewayMockup } from "./provision-gateway";

const meta = {
  title: "Mockups/Gateways/Provision gateway",
  component: ProvisionGatewayMockup,
  parameters: {
    layout: "fullscreen",
  },
} satisfies Meta<typeof ProvisionGatewayMockup>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const LocalDevelopmentOnly: Story = {
  render: () => <ProvisionGatewayMockup localDevelopmentOnly />,
};

// Availability loading: skeleton placeholders take the place and shape of
// the placement choices, with no spinner. The gateway name field stays
// usable, and Provision gateway stays disabled until a placement can be
// chosen (WEB-PLC-04, WEB-PLC-06).
export const AvailabilityLoading: Story = {
  args: { state: "availability-loading" },
};

// Availability error: an inline warning alert explains that cloud placement
// is disabled, and each disabled choice shows that its availability couldn't
// be checked (WEB-PLC-04.07).
export const AvailabilityError: Story = {
  args: { state: "availability-error" },
};

// Validation failure: each missing required field shows its reason in visible
// helper text, and Provision gateway stays disabled until the fields are
// complete (WEB-PLC-06.03).
export const ValidationFailure: Story = {
  args: { state: "validation-failure" },
};

// Submitting: Provision gateway shows its loading state, and the name field
// and actions are disabled until the request settles (WEB-PLC-06.02).
export const Submitting: Story = {
  args: { state: "submitting" },
};

// API failure: the form keeps the entered values and shows the generic
// provision failure alert (WEB-PLC-13.02).
export const ApiFailure: Story = {
  args: { state: "api-failure" },
};

// Permission-denied API failure: the alert says the user can't provision
// gateways and doesn't suggest trying again (WEB-PLC-13.01).
export const PermissionDenied: Story = {
  args: { state: "permission-denied" },
};
