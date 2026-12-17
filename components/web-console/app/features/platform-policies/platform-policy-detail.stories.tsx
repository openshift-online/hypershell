import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { MemoryRouter } from "react-router";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import { sessionQueryKey } from "../shell/use-session";
import {
  baselineEnforcementImpact,
  baselineFindings,
  baselineGateways,
  baselinePolicy,
  platformPolicySettings,
} from "./fixtures/platform-policy-fixtures";
import { PlatformPolicyDetailPage } from "./platform-policy-detail-page";
import { platformPolicyQueryKeys } from "./platform-policy-query-keys";
import type { PlatformPolicyDialog } from "./platform-policy-summary";
import type {
  PlatformPolicyDetailTab,
  PlatformPolicyFindingsState,
  PlatformPolicyGatewaysState,
} from "./platform-policy-url-state";
import { RequirePlatformPolicyAdmin } from "./require-platform-policy-admin";

const links = {
  editHref: (policyId: string) => `/admin/platform-policies/${policyId}/edit`,
  gatewayHref: (gatewayId: string) => `/gateways/${gatewayId}`,
  listHref: "/admin/platform-policies",
  onNavigate: () => undefined,
};

/** A signed-in user without the platform-policy:admin role. */
const gatewayUserSession: BrowserSession = {
  authEnabled: true,
  authenticated: true,
  roles: [],
  user: { name: "Sam Rivera", preferredUsername: "srivera" },
};

/**
 * Renders the route permission gate of the policy routes (WEB-PADM-01) for a
 * caller whose policy access check answered `denied`.
 */
function NoAccessPreview({ children }: { children: ReactNode }) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    client.setQueryData(sessionQueryKey, gatewayUserSession);
    client.setQueryData(platformPolicyQueryKeys.access(), "denied");
    return client;
  });
  return (
    <MemoryRouter>
      <QueryClientProvider client={queryClient}>
        <RequirePlatformPolicyAdmin>{children}</RequirePlatformPolicyAdmin>
      </QueryClientProvider>
    </MemoryRouter>
  );
}

function PlatformPolicyDetailProductionPreview({
  activeTab: initialTab,
  load = "loaded",
  noAccess = false,
}: {
  activeTab: PlatformPolicyDetailTab;
  /** The state of the policy read (WEB-PADM-12). */
  load?: "error" | "loaded" | "loading" | "not-found";
  /** Renders the policy route permission gate for a refused caller. */
  noAccess?: boolean;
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
  const page = (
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
      isError={load === "error" || load === "not-found"}
      isLoading={load === "loading"}
      isNotFound={load === "not-found"}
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
      policy={load === "loaded" ? baselinePolicy() : undefined}
      settings={platformPolicySettings()}
    />
  );
  return noAccess ? <NoAccessPreview>{page}</NoAccessPreview> : page;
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

export const Loading: Story = {
  args: { activeTab: "overview", load: "loading" },
};

// The policy read failed: the page offers Retry (WEB-PADM-12.02).
export const LoadError: Story = {
  args: { activeTab: "overview", load: "error" },
  name: "Load error",
};

// The policy does not exist: no Retry, and a link back to the policies list.
export const NotFound: Story = {
  args: { activeTab: "overview", load: "not-found" },
  name: "Not found",
};

// The policy access check refused the caller (WEB-PADM-01, WEB-PADM-12.02).
export const NoAccess: Story = {
  args: { activeTab: "overview", noAccess: true },
  name: "No access",
};
