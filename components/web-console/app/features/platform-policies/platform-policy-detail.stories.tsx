import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";

import {
  baselineEnforcementImpact,
  baselineFindings,
  baselineGateways,
  baselinePolicy,
  platformPolicySettings,
} from "./fixtures/platform-policy-fixtures";
import { PlatformPolicyDetailPage } from "./platform-policy-detail-page";
import type { PlatformPolicyDialog } from "./platform-policy-summary";
import type {
  PlatformPolicyDetailTab,
  PlatformPolicyFindingsState,
  PlatformPolicyGatewaysState,
} from "./platform-policy-url-state";

const links = {
  editHref: (policyId: string) => `/admin/platform-policies/${policyId}/edit`,
  gatewayHref: (gatewayId: string) => `/gateways/${gatewayId}`,
  listHref: "/admin/platform-policies",
  onNavigate: () => undefined,
};

function PlatformPolicyDetailProductionPreview({
  activeTab: initialTab,
}: {
  activeTab: PlatformPolicyDetailTab;
}) {
  const [activeTab, setActiveTab] = useState(initialTab);
  const [dialog, setDialog] = useState<PlatformPolicyDialog>();
  const [findingsState, setFindingsState] =
    useState<PlatformPolicyFindingsState>({
      gatewayId: undefined,
      order: "desc",
      outcome: undefined,
      page: 1,
      size: 20,
    });
  const [gatewaysState, setGatewaysState] =
    useState<PlatformPolicyGatewaysState>({
      condition: undefined,
      order: "asc",
      page: 1,
      search: "",
      size: 20,
      sort: "gateway_name",
    });
  const gateways = baselineGateways().filter(
    (gateway) =>
      (!gatewaysState.condition ||
        gateway.condition === gatewaysState.condition) &&
      gateway.gatewayId.includes(gatewaysState.search.trim()),
  );
  const isFindingsFiltered =
    findingsState.gatewayId !== undefined ||
    findingsState.outcome !== undefined;
  const items = baselineFindings.filter(
    (finding) =>
      (!findingsState.gatewayId ||
        finding.gatewayId === findingsState.gatewayId) &&
      (!findingsState.outcome || finding.outcome === findingsState.outcome),
  );
  return (
    <PlatformPolicyDetailPage
      activeTab={activeTab}
      dialog={dialog}
      dialogImpact={{
        data: baselineEnforcementImpact(),
        isError: false,
        isLoading: false,
      }}
      findings={{
        isError: false,
        isLoading: false,
        items,
        total: isFindingsFiltered ? items.length : 12,
      }}
      findingsState={findingsState}
      gatewayOptions={{ isLoading: false, items: baselineGateways() }}
      gateways={{
        isError: false,
        isLoading: false,
        items: gateways,
        total: gateways.length,
      }}
      gatewaysState={gatewaysState}
      isError={false}
      isLoading={false}
      isNotFound={false}
      isWriting={false}
      links={links}
      onConfirmDialog={() => {
        setDialog(undefined);
      }}
      onDialogChange={setDialog}
      onDismissWriteFailure={() => undefined}
      onFindingsStateChange={(state) => {
        setFindingsState(state);
      }}
      onGatewayOptionsSearchChange={() => undefined}
      onGatewaysStateChange={(state) => {
        setGatewaysState(state);
      }}
      onRetry={() => undefined}
      onTabChange={setActiveTab}
      policy={baselinePolicy()}
      settings={platformPolicySettings()}
    />
  );
}

const meta = {
  title: "Production/Administration/Platform policy detail",
  component: PlatformPolicyDetailProductionPreview,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof PlatformPolicyDetailProductionPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = { args: { activeTab: "overview" } };

export const Gateways: Story = { args: { activeTab: "gateways" } };

export const AuditFindings: Story = { args: { activeTab: "findings" } };
