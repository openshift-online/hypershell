import { Alert, Stack } from "@patternfly/react-core";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { FormattedMessage } from "react-intl";
import { MemoryRouter } from "react-router";
import { expect, userEvent, within } from "storybook/test";
import type { CutoverReview } from "../../application/sandbox-services/sandbox-service-types";
import { CutoverProgress, LegacyRoutingPanel } from "./legacy-routing";
import {
  SandboxServices,
  type AccessChange,
  type Service,
} from "./sandbox-services";
const demoRow: Service = {
  url: "https://demo.apps.hypershell.localhost/",
  host: "demo.apps.hypershell.localhost",
  name: "web",
  access: "authenticated",
  workspace: "default",
  gateway: "blue",
  sandbox: "demo",
  version: "1",
};
const switchLabel = "Switch to application-managed authentication";
const restoreLabel = "Restore HyperShell SSO";
const meta = {
  title: "Gateways/Sandbox services",
  component: SandboxServices,
  // The heading links to the service authentication article (WEB-GLIS-33).
  decorators: [
    (Story) => (
      <MemoryRouter>
        <main
          style={{
            backgroundColor:
              "var(--pf-t--global--background--color--primary--default)",
          }}
        >
          <h1 className="pf-v6-screen-reader">{demoRow.gateway}</h1>
          <Story />
        </main>
      </MemoryRouter>
    ),
  ],
  args: {
    refresh: () => undefined,
    copy: () => Promise.resolve(),
    change: (): Promise<AccessChange> => Promise.resolve({ applied: true }),
    onStateChange: () => undefined,
    state: {
      query: "",
      page: 1,
      pageSize: 20,
      sortColumnId: "name",
      sortDirection: "asc",
    },
    total: 1,
    rows: [demoRow],
  },
} satisfies Meta<typeof SandboxServices>;
export default meta;
type Story = StoryObj<typeof meta>;
export const HyperShellSso: Story = {};
export const Empty: Story = { args: { rows: [] } };
export const Loading: Story = { args: { rows: undefined } };
export const Unavailable: Story = { args: { error: "unavailable" } };
export const Forbidden: Story = { args: { error: "forbidden" } };
// A switch to application-managed authentication that the gateway has not
// applied yet: HyperShell SSO stays in effect (WEB-GLIS-33.10).
export const Applying: Story = {
  args: {
    rows: [
      {
        ...demoRow,
        access: "public",
        version: "2",
        protocol: "http",
        applied: false,
      },
    ],
  },
};
// A restore of HyperShell SSO that the gateway has not applied yet.
export const RestoringSso: Story = {
  args: { rows: [{ ...demoRow, version: "3", applied: false }] },
};
export const AppManaged: Story = {
  args: { rows: [{ ...demoRow, access: "public", version: "2" }] },
};
// WEB-GLIS-33.01: the confirmation before application-managed authentication.
export const ConfirmSwitch: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: switchLabel }));
    const page = within(canvasElement.ownerDocument.body);
    const dialog = within(await page.findByRole("dialog"));
    await expect(
      dialog.getByRole("link", {
        name: "Sandbox service authentication (opens in a new tab)",
      }),
    ).toBeVisible();
  },
};
// A failed switch keeps the confirmation open with the reason and recovery.
export const SwitchFailed: Story = {
  args: {
    change: () =>
      Promise.reject(
        Object.assign(new Error("forbidden"), {
          statusCode: 403,
          body: { code: "forbidden" },
        }),
      ),
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: switchLabel }));
    const page = within(canvasElement.ownerDocument.body);
    const dialog = within(await page.findByRole("dialog"));
    await userEvent.click(dialog.getByRole("button", { name: switchLabel }));
    await expect(
      await dialog.findByText(/You do not have permission to change/),
    ).toBeVisible();
  },
};
// WEB-GLIS-33.09: a failed restore is announced with its reason.
export const RestoreFailed: Story = {
  args: {
    rows: [{ ...demoRow, access: "public", version: "2" }],
    change: () =>
      Promise.reject(
        Object.assign(new Error("unavailable"), {
          statusCode: 503,
          body: { code: "inventory_unavailable" },
        }),
      ),
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: restoreLabel }));
    await expect(
      await canvas.findByText(/Could not restore HyperShell SSO/),
    ).toBeVisible();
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

const legacyRows: Service[] = [
  {
    url: "https://demo.apps.hypershell.localhost/",
    host: "demo.apps.hypershell.localhost",
    name: "web",
    access: "authenticated",
    workspace: "default",
    gateway: "blue",
    sandbox: "demo",
    version: "1",
    legacy_url: "https://demo--web.gateway.example.com/",
  },
  {
    url: "https://docs.apps.hypershell.localhost/",
    host: "docs.apps.hypershell.localhost",
    name: "docs",
    access: "authenticated",
    workspace: "default",
    gateway: "blue",
    sandbox: "docs-site",
    version: "1",
    legacy_url: "https://docs-site--docs.gateway.example.com/",
  },
];

// The cutover panel as the Services tab renders it (OSG-SVXT-05).
function legacyStatus(review: CutoverReview, reason?: string) {
  return (
    <Stack hasGutter>
      <CutoverProgress phase={review.phase} completedSeen={false} />
      <LegacyRoutingPanel
        gatewayName="blue"
        review={review}
        reason={reason}
        rows={legacyRows}
        describeReason={() => undefined}
        cutover={() => Promise.resolve()}
        refresh={() => Promise.resolve()}
      />
    </Stack>
  );
}

export const LegacyRouting: Story = {
  args: {
    legacy: true,
    total: 2,
    rows: legacyRows,
    status: legacyStatus({
      allowed: true,
      reason: "cutover_available",
      version: "v1",
      affected_services: 2,
      restart_required: ["docs-site"],
    }),
  },
};
export const LegacyCutoverUnavailable: Story = {
  args: {
    legacy: true,
    total: 2,
    rows: legacyRows,
    status: legacyStatus({
      allowed: false,
      reason: "application_ingress_not_ready",
      version: "v1",
      affected_services: 2,
    }),
  },
};
export const LegacyCutoverBlocked: Story = {
  args: {
    legacy: true,
    total: 2,
    rows: legacyRows,
    status: legacyStatus({
      allowed: false,
      reason: "image_digest_changed",
      version: "v2",
      affected_services: 2,
      phase: "blocked",
    }),
  },
};
export const LegacyCutoverInProgress: Story = {
  args: {
    showInventory: false,
    rows: legacyRows,
    status: legacyStatus(
      {
        allowed: false,
        reason: "cutover_in_progress",
        version: "v2",
        affected_services: 2,
        phase: "switching",
      },
      "cutover_switching",
    ),
  },
};
