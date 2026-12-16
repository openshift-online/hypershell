import type { Meta, StoryObj } from "@storybook/react-vite";
import { MyCostDashboardMockup } from "./my-cost-dashboard-mockup";
const meta = {
  title: "Mockups/Dashboards/My cost dashboard",
  component: MyCostDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof MyCostDashboardMockup>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
