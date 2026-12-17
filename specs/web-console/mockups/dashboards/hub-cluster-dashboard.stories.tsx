import type { Meta, StoryObj } from "@storybook/react-vite";
import { HubClusterDashboardMockup } from "./hub-cluster-dashboard-mockup";
const meta = {
  title: "Mockups/Dashboards/Provisioning",
  component: HubClusterDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof HubClusterDashboardMockup>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
