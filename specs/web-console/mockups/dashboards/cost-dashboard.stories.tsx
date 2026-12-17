import type { Meta, StoryObj } from "@storybook/react-vite";
import { CostDashboardMockup } from "./cost-dashboard-mockup";
const meta = {
  title: "Mockups/Dashboards/Cost dashboard",
  component: CostDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof CostDashboardMockup>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
