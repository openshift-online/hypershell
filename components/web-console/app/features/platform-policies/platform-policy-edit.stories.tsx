import type { Meta, StoryObj } from "@storybook/react-vite";

import {
  PlatformPolicyLoadState,
  type PlatformPolicyLoadStatus,
} from "./platform-policy-load-state";

/**
 * The load states of the policy edit route (WEB-PADM-17). The route renders
 * the shared policy load state, the same one the policy detail view shows,
 * until the policy loads and the editor replaces it.
 */
function PlatformPolicyEditLoadPreview({
  status,
}: {
  status: PlatformPolicyLoadStatus;
}) {
  return (
    <PlatformPolicyLoadState
      listHref="/admin/platform-policies"
      onNavigate={() => undefined}
      onRetry={() => undefined}
      status={status}
    />
  );
}

const meta = {
  title: "Production/Administration/Edit platform policy",
  component: PlatformPolicyEditLoadPreview,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof PlatformPolicyEditLoadPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Loading: Story = { args: { status: "loading" } };

// The policy read failed with a kind other than not-found: Retry and a link
// back to the policies list (WEB-PADM-17.02).
export const LoadError: Story = {
  args: { status: "load-error" },
  name: "Load error",
};

// The policy does not exist: no Retry, and a link back to the policies list
// (WEB-PADM-17.01).
export const NotFound: Story = {
  args: { status: "not-found" },
  name: "Not found",
};
