import type { Meta, StoryObj } from "@storybook/react-vite";
import { UsageDashboardMockup } from "./usage-dashboard";
const meta = {
  title: "Mockups/Dashboards/Usage dashboard",
  component: UsageDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof UsageDashboardMockup>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Administrator: Story = {};
export const NonAdministrator: Story = {
  args: { isAdmin: false },
};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
