import type { Meta, StoryObj } from "@storybook/react-vite";
import { AdoptionDashboardMockup } from "./adoption-dashboard-mockup";
const meta = {
  title: "Mockups/Dashboards/Adoption dashboard",
  component: AdoptionDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof AdoptionDashboardMockup>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const PartialLoad: Story = { args: { state: "partial" } };
export const LoadError: Story = { args: { state: "loadError" } };
