import { Alert, Stack } from "@patternfly/react-core";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { FormattedMessage } from "react-intl";
import type { CutoverReview } from "../../application/sandbox-services/sandbox-service-types";
import { CutoverProgress, LegacyRoutingPanel } from "./legacy-routing";
import { SandboxServices, type Service } from "./sandbox-services";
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
