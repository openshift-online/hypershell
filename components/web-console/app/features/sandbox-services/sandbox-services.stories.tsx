import { Alert } from "@patternfly/react-core";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { FormattedMessage } from "react-intl";
import { SandboxServices } from "./sandbox-services";
const meta = {
  title: "Gateways/Sandbox services",
  component: SandboxServices,
  args: {
    refresh: () => undefined,
    copy: () => Promise.resolve(),
    change: () => Promise.resolve({ applied: true }),
    onStateChange: () => undefined,
    state: {
      query: "",
      page: 1,
      pageSize: 20,
      sortColumnId: "name",
      sortDirection: "asc",
    },
    total: 1,
    rows: [
      {
        url: "https://demo.apps.hypershell.localhost/",
        host: "demo.apps.hypershell.localhost",
        name: "web",
        access: "authenticated",
        workspace: "default",
        gateway: "blue",
        sandbox: "demo",
        version: "1",
      },
    ],
  },
} satisfies Meta<typeof SandboxServices>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Protected: Story = {};
export const Empty: Story = { args: { rows: [] } };
export const Loading: Story = { args: { rows: undefined } };
export const Unavailable: Story = { args: { error: "unavailable" } };
export const Forbidden: Story = { args: { error: "forbidden" } };
export const Applying: Story = {
  args: {
    rows: [
      {
        url: "https://demo.apps.hypershell.localhost/",
        host: "demo.apps.hypershell.localhost",
        name: "web",
        access: "public",
        workspace: "default",
        gateway: "blue",
        sandbox: "demo",
        version: "2",
        protocol: "http",
        applied: false,
      },
    ],
  },
};
export const ExposureUnavailable: Story = {
  args: {
    showInventory: false,
    status: (
      <Alert
        isInline
        variant="warning"
        title={
          <FormattedMessage
            id="services.unavailable"
            description="Service exposure not configured"
            defaultMessage="Service exposure is unavailable."
          />
        }
      >
        <p>
          <FormattedMessage
            id="services.reason.gateway"
            description="Exposure reason, application gateway missing"
            defaultMessage="The application gateway is not configured on this cluster."
          />
        </p>
      </Alert>
    ),
  },
};
