import type { Meta, StoryObj } from "@storybook/react-vite";
import { PlatformInventoryDashboardMockup } from "./platform-inventory-dashboard";
const meta = {
  title: "Mockups/Dashboards/Platform inventory",
  component: PlatformInventoryDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof PlatformInventoryDashboardMockup>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
