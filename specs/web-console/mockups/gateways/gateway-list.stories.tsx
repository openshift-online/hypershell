import type { Meta, StoryObj } from "@storybook/react-vite";

import { GatewayListMockup } from "./gateway-list";

const meta = {
  title: "Mockups/Gateways/Gateway list",
  component: GatewayListMockup,
  parameters: {
    layout: "fullscreen",
  },
} satisfies Meta<typeof GatewayListMockup>;

export default meta;
type Story = StoryObj<typeof meta>;

// Non-admin users keep the compact list layout without creator information.
export const Loaded: Story = {
  args: { state: "loaded", isPlatformAdmin: false, ownershipFilterOn: false },
};

// A platform administrator sees the Created by column, which identifies the
// gateway owner to contact when reviewing a large authorized fleet.
export const PlatformAdmin: Story = {
  args: { state: "loaded", isPlatformAdmin: true, ownershipFilterOn: false },
};

// "Show only my gateways" on: the switch is checked and the list shows only the
// signed-in user's gateways. The switch stays visible so the filter can be
// turned off (WEB-UIEX-07).
export const OwnershipFilterOn: Story = {
  args: { state: "loaded", isPlatformAdmin: true, ownershipFilterOn: true },
};

// Row selection active: one eligible gateway is selected, so the table-header
// select-all checkbox is indeterminate and the Delete and Clear selection bulk
// actions appear; with no selection they are not shown. The viewer-only
// "shared-gateway" row keeps a disabled checkbox with an accessible
// explanation (WEB-UIEX-08).
export const SelectionActive: Story = {
  args: { state: "loaded", bulk: "selection" },
};

// Confirmation dialog shown before a bulk delete. It states how many gateways
// will be deleted, identifies them, and explains the consequences; Cancel leaves
// every gateway unchanged (WEB-UIEX-08).
export const BulkDeleteConfirm: Story = {
  args: { state: "loaded", bulk: "confirm" },
};

// Partial-failure result after a bulk delete: accepted deletions are
// distinguished from completed teardown, the failed deletion stays selected, and
// it can be retried without resubmitting the accepted deletions (WEB-UIEX-08).
export const BulkDeletePartialFailure: Story = {
  args: { state: "loaded", bulk: "partial-failure" },
};

export const ConnectionCommand: Story = {
  args: {
    state: "loaded",
    connectionModalGateway: "payments-gateway",
  },
};

// Initial empty: the empty state names the next action, Provision gateway.
export const Empty: Story = {
  args: { state: "empty" },
};

// Load error: the header and toolbar stay, and an inline danger alert with
// Retry takes the place of the table.
export const Error: Story = {
  args: { state: "error" },
};

// Retry in progress: Retry is disabled and shows a spinner until the list
// load finishes.
export const ErrorRetrying: Story = {
  name: "Error retrying",
  args: { state: "error-retrying" },
};
