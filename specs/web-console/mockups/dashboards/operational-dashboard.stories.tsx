import type { Meta, StoryObj } from "@storybook/react-vite";

import { OperationalDashboardMockup } from "./operational-dashboard";

const meta = {
  title: "Mockups/Dashboards/Operational dashboard",
  component: OperationalDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof OperationalDashboardMockup>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
