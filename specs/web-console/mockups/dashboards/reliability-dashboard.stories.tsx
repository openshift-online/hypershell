import type { Meta, StoryObj } from "@storybook/react-vite";

import { ReliabilityDashboardMockup } from "./reliability-dashboard";

const meta = {
  title: "Mockups/Dashboards/Reliability dashboard",
  component: ReliabilityDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof ReliabilityDashboardMockup>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
