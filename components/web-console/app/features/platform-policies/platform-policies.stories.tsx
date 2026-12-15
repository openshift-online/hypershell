import type { PolicyMode } from "@openshift-online/hypershell-gateway-management-ui";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";

import {
  globalEnforcementImpact,
  manyPlatformPolicies,
  platformPolicies,
  platformPolicySettings,
} from "./fixtures/platform-policy-fixtures";
import { PlatformPoliciesPage } from "./platform-policies-page";
import { PlatformPolicyDeleteToast } from "./platform-policy-delete-toast";
import type { PlatformPolicyDialog } from "./platform-policy-summary";
import type { PlatformPolicyListState } from "./platform-policy-url-state";

const links = {
  createHref: "/admin/platform-policies/new",
  detailHref: (policyId: string) => `/admin/platform-policies/${policyId}`,
  editHref: (policyId: string) => `/admin/platform-policies/${policyId}/edit`,
  gatewaysHref: (policyId: string) =>
    `/admin/platform-policies/${policyId}?tab=gateways`,
  onNavigate: () => undefined,
};

function previewPolicies(mode: PolicyMode, isEmpty: boolean, isMany: boolean) {
  if (isEmpty) {
    return [];
  }
  return isMany ? manyPlatformPolicies(45, 5) : platformPolicies(mode);
}

function PlatformPoliciesProductionPreview({
  deletedPolicyName,
  initialDialog,
  isEmpty = false,
  isMany = false,
  mode,
}: {
  deletedPolicyName?: string;
  initialDialog?: PlatformPolicyDialog;
  isEmpty?: boolean;
  /** Shows 45 policies so the list pages (WEB-PADM-02). */
  isMany?: boolean;
  mode: PolicyMode;
}) {
  const [dialog, setDialog] = useState(initialDialog);
  const [toastPolicyName, setToastPolicyName] = useState(deletedPolicyName);
  const [listState, setListState] = useState<PlatformPolicyListState>({
    order: "asc",
    page: 1,
    query: "",
    size: 20,
    sort: "name",
  });
  const impact = {
    data: globalEnforcementImpact(),
    isError: false,
    isLoading: false,
  };
  return (
    <>
      <PlatformPoliciesPage
        dialog={dialog}
        dialogImpact={impact}
        globalImpact={impact}
        isError={false}
        isLoading={false}
        isWriting={false}
        links={links}
        listState={listState}
        onConfirmDialog={() => {
          setDialog(undefined);
        }}
        onDialogChange={setDialog}
        onDismissWriteFailure={() => undefined}
        onListStateChange={(state) => {
          setListState(state);
        }}
        onRetry={() => undefined}
        policies={previewPolicies(mode, isEmpty, isMany)}
        settings={platformPolicySettings(mode)}
      />
      <PlatformPolicyDeleteToast
        onClose={() => {
          setToastPolicyName(undefined);
        }}
        policyName={toastPolicyName}
      />
    </>
  );
}

const meta = {
  title: "Production/Administration/Platform policies",
  component: PlatformPoliciesProductionPreview,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof PlatformPoliciesProductionPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const AuditOnly: Story = { args: { mode: "audit" } };

export const Enforced: Story = { args: { mode: "enforce" } };

export const Empty: Story = { args: { isEmpty: true, mode: "audit" } };

export const ManyPolicies: Story = { args: { isMany: true, mode: "audit" } };

export const SwitchToEnforced: Story = {
  args: {
    initialDialog: { kind: "global-mode", to: "enforce" },
    mode: "audit",
  },
};

export const SwitchToAuditOnly: Story = {
  args: {
    initialDialog: { kind: "global-mode", to: "audit" },
    mode: "enforce",
  },
};

export const StartEnforcingPolicy: Story = {
  args: {
    initialDialog: {
      kind: "policy-mode",
      policyId: "policy-baseline",
      to: "enforce",
    },
    mode: "audit",
  },
};

export const DeletePolicy: Story = {
  args: {
    initialDialog: { kind: "delete", policyId: "policy-baseline" },
    mode: "audit",
  },
};

export const PolicyDeleted: Story = {
  args: { deletedPolicyName: "sandbox-resource-baseline", mode: "audit" },
};
