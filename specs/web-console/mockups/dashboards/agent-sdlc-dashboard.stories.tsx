import type { Meta, StoryObj } from "@storybook/react-vite";
import { AgentSdlcDashboardMockup } from "./agent-sdlc-dashboard";
const meta = {
  title: "Mockups/Dashboards/Agent SDLC",
  component: AgentSdlcDashboardMockup,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof AgentSdlcDashboardMockup>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Default: Story = {};
export const Loading: Story = { args: { state: "loading" } };
export const LoadError: Story = { args: { state: "loadError" } };
export const Stale: Story = { args: { state: "stale" } };
export const EmptyEscalationLane: Story = { args: { state: "emptyLane" } };
