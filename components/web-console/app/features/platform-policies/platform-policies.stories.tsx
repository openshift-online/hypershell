import type { PolicyMode } from "@openshift-online/hypershell-gateway-management-ui";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { MemoryRouter } from "react-router";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import { sessionQueryKey } from "../shell/use-session";
import {
  globalEnforcementImpact,
  manyPlatformPolicies,
  platformPolicies,
  platformPolicySettings,
} from "./fixtures/platform-policy-fixtures";
import { PlatformPoliciesPage } from "./platform-policies-page";
import { PlatformPolicyDeleteToast } from "./platform-policy-delete-toast";
import { platformPolicyQueryKeys } from "./platform-policy-query-keys";
import type { PlatformPolicyDialog } from "./platform-policy-summary";
import type { PlatformPolicyListState } from "./platform-policy-url-state";
import { RequirePlatformPolicyAdmin } from "./require-platform-policy-admin";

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

function PlatformPoliciesProductionPreview({
  deletedPolicyName,
  initialDialog,
  isEmpty = false,
  isMany = false,
  load = "loaded",
  mode,
  noAccess = false,
}: {
  deletedPolicyName?: string;
  initialDialog?: PlatformPolicyDialog;
  isEmpty?: boolean;
  /** Shows 45 policies so the list pages (WEB-PADM-02). */
  isMany?: boolean;
  /** The state of the policies and settings reads (WEB-PADM-12). */
  load?: "error" | "loaded" | "loading";
  mode: PolicyMode;
  /** Renders the policy route permission gate for a refused caller. */
  noAccess?: boolean;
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
  const page = (
    <>
      <PlatformPoliciesPage
        dialog={dialog}
        dialogImpact={impact}
        globalImpact={impact}
        isError={load === "error"}
        isLoading={load === "loading"}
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
        policies={
          load === "loaded" ? previewPolicies(mode, isEmpty, isMany) : []
        }
        settings={load === "loaded" ? platformPolicySettings(mode) : undefined}
      />
      <PlatformPolicyDeleteToast
        onClose={() => {
          setToastPolicyName(undefined);
        }}
        policyName={toastPolicyName}
      />
    </>
  );
  return noAccess ? <NoAccessPreview>{page}</NoAccessPreview> : page;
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

export const Loading: Story = { args: { load: "loading", mode: "audit" } };

// The policies read failed: the page offers Retry (WEB-PADM-12.02).
export const LoadError: Story = {
  args: { load: "error", mode: "audit" },
  name: "Load error",
};

// The policy access check refused the caller (WEB-PADM-01, WEB-PADM-12.02).
export const NoAccess: Story = {
  args: { mode: "audit", noAccess: true },
  name: "No access",
};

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
