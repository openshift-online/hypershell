import type { Meta, StoryObj } from "@storybook/react-vite";
import { GatewayListPageSurface } from "./gateway-list";
const meta = {
  title: "Parity/Gateways/Gateway list",
  component: GatewayListPageSurface,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof GatewayListPageSurface>;
export default meta;
export const Loaded: StoryObj<typeof meta> = { args: { state: "loaded" } };
