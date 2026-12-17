import type { RepositoryLinkContext } from "@openshift-online/hypershell-gateway-management-ui";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, userEvent, within } from "storybook/test";

import {
  PlatformServiceAccountOperationError,
  type PlatformServiceAccountDetail,
  type PlatformServiceAccountGateway,
  type PlatformServiceAccountGatewayPage,
  type PlatformServiceAccountOperations,
  type PlatformServiceAccountOwner,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { PlatformServiceAccountDetailPage } from "./platform-service-account-detail-page";
import { PlatformServiceAccountToastProvider } from "./platform-service-account-toasts";
import type {
  PlatformServiceAccountDetailTab,
  PlatformServiceAccountGatewaysPaging,
} from "./platform-service-account-url-state";
import { PlatformServiceAccountOperationsContext } from "./use-platform-service-account-list";

interface Scenario {
  account?: PlatformServiceAccountDetail;
  gateways?: PlatformServiceAccountGatewayPage;
  notFound?: boolean;
  owners?: readonly PlatformServiceAccountOwner[];
  /**
   * The link fields of the declaring `Repository`; without them its read
   * returns `404`, as for a user without access to it (WEB-PSA-25).
   */
  repositoryLinkContext?: RepositoryLinkContext;
  soleOwner?: PlatformServiceAccountGatewayPage;
  tab: PlatformServiceAccountDetailTab;
}

const readyAccount: PlatformServiceAccountDetail = {
  clientId: "psa-fleet-bot",
  connection: {
    accessTokenLifetimeSeconds: 300,
    clientId: "psa-fleet-bot",
    issuer: "https://sso.example.com/realms/hypershell",
    managementScope: "hypershell-api-access",
    tokenEndpoint:
      "https://sso.example.com/realms/hypershell/protocol/openid-connect/token",
  },
  costCenter: "cc-1042",
  createdAt: "2026-11-02T10:00:00Z",
  createdByUserId: "user-ada",
  description: "Provisions CI gateways for the fleet team.",
  federatedCredentials: [],
  id: "psa-1",
  name: "fleet-bot",
  owners: [],
  secretGeneratedAt: "2026-11-02T10:00:05Z",
  status: "ready",
  subject: "service-account-psa-fleet-bot",
  updatedAt: "2026-11-02T10:00:05Z",
};

const owners: readonly PlatformServiceAccountOwner[] = [
  {
    createdAt: "2026-11-02T10:00:00Z",
    name: "Ada Lovelace",
    userId: "user-ada",
    username: "alovelace",
  },
  {
    createdAt: "2026-11-04T08:30:00Z",
    name: "Lee Okafor",
    userId: "user-lee",
    username: "lokafor",
  },
];

const soleOwnedGateway: PlatformServiceAccountGateway = {
  id: "gw-1",
  name: "gw-ci",
  role: "owner",
  soleOwner: true,
};

const gatewayItems: readonly PlatformServiceAccountGateway[] = [
  soleOwnedGateway,
  { id: "gw-2", name: "gw-team", role: "user", soleOwner: false },
  { id: "gw-3", name: "payments-gateway", role: "admin", soleOwner: false },
  { id: "gw-4", name: "release-gateway", role: "owner", soleOwner: false },
];

function page(
  items: readonly PlatformServiceAccountGateway[],
  hiddenCount = 0,
): PlatformServiceAccountGatewayPage {
  return { hiddenCount, items, page: 1, size: 20, total: items.length };
}

const pending = () => new Promise<never>(() => undefined);

function fakeOperations(scenario: Scenario): PlatformServiceAccountOperations {
  const account = scenario.account;
  return {
    addPlatformServiceAccountOwner: pending,
    createPlatformServiceAccount: pending,
    deletePlatformServiceAccount: pending,
    disablePlatformServiceAccount: pending,
    enablePlatformServiceAccount: pending,
    getPlatformServiceAccount: () => {
      if (scenario.notFound) {
        return Promise.reject(
          new PlatformServiceAccountOperationError("not-found", {
            statusCode: 404,
          }),
        );
      }
      return account ? Promise.resolve(account) : pending();
    },
    getPlatformServiceAccountRepositoryLinkContext: () =>
      scenario.repositoryLinkContext
        ? Promise.resolve(scenario.repositoryLinkContext)
        : Promise.reject(
            new PlatformServiceAccountOperationError("not-found", {
              statusCode: 404,
            }),
          ),
    listPlatformServiceAccountGateways: (_accountId, request) =>
      Promise.resolve(
        request.soleOwner
          ? (scenario.soleOwner ?? page([]))
          : (scenario.gateways ?? page([])),
      ),
    listPlatformServiceAccountOwners: () =>
      Promise.resolve(scenario.owners ?? owners),
    listPlatformServiceAccounts: pending,
    regeneratePlatformServiceAccountSecret: pending,
    removePlatformServiceAccountOwner: pending,
    searchPlatformServiceAccountOwnerDirectory: () =>
      Promise.resolve([{ name: "Dana Diaz", username: "dana" }]),
    updatePlatformServiceAccount: pending,
  };
}

function DetailPreview(scenario: Scenario) {
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          mutations: { retry: false },
          queries: { retry: false },
        },
      }),
  );
  const [operations] = useState(() => fakeOperations(scenario));
  const [tab, setTab] = useState(scenario.tab);
  const [gatewaysPaging, setGatewaysPaging] =
    useState<PlatformServiceAccountGatewaysPaging>({ page: 1, size: 20 });
  return (
    <MemoryRouter initialEntries={["/platform-service-accounts/psa-1"]}>
      <QueryClientProvider client={queryClient}>
        <PlatformServiceAccountOperationsContext value={operations}>
          <PlatformServiceAccountToastProvider>
            <PlatformServiceAccountDetailPage
              accountId="psa-1"
              collectionHref="/platform-service-accounts"
              currentUser={{ isPlatformAdmin: false, username: "alovelace" }}
              gatewayHref={(gatewayId) => `/gateways/${gatewayId}`}
              gatewaysPaging={gatewaysPaging}
              onGatewaysPagingChange={setGatewaysPaging}
              onTabChange={setTab}
              tab={tab}
            />
          </PlatformServiceAccountToastProvider>
        </PlatformServiceAccountOperationsContext>
      </QueryClientProvider>
    </MemoryRouter>
  );
}

const meta = {
  component: DetailPreview,
  parameters: { layout: "fullscreen" },
  title: "Production/Platform service accounts/Detail",
} satisfies Meta<typeof DetailPreview>;

export default meta;

type Story = StoryObj<typeof meta>;

export const DetailsTab: Story = {
  args: { account: readyAccount, tab: "details" },
  name: "Details",
};

export const OwnersTab: Story = {
  args: { account: readyAccount, tab: "owners" },
  name: "Owners",
};

export const GatewaysTab: Story = {
  args: {
    account: readyAccount,
    gateways: page(gatewayItems, 2),
    soleOwner: page([soleOwnedGateway], 1),
    tab: "gateways",
  },
  name: "Gateways",
};

export const LastOwner: Story = {
  args: {
    account: readyAccount,
    owners: owners.slice(0, 1),
    tab: "owners",
  },
};

export const GatewaysEmpty: Story = {
  args: { account: readyAccount, tab: "gateways" },
};

export const Disabled: Story = {
  args: {
    account: {
      ...readyAccount,
      disabledAt: "2026-11-20T12:00:00Z",
      status: "disabled",
    },
    tab: "details",
  },
};

export const Provisioning: Story = {
  args: {
    account: {
      ...readyAccount,
      secretGeneratedAt: undefined,
      status: "provisioning",
    },
    tab: "details",
  },
};

export const ApplyingChange: Story = {
  args: {
    account: {
      ...readyAccount,
      disabledAt: "2026-11-20T12:00:00Z",
      status: "degraded",
    },
    tab: "details",
  },
};

export const Loading: Story = {
  args: { tab: "details" },
};

export const NotFound: Story = {
  args: { notFound: true, tab: "details" },
};

export const AddOwner: Story = {
  args: { account: readyAccount, tab: "owners" },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("button", { name: "Add owner" }),
    );
  },
};

export const RemoveOwner: Story = {
  args: { account: readyAccount, tab: "owners" },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("button", { name: "Actions for Lee Okafor" }),
    );
    await userEvent.click(
      await body.findByRole("menuitem", { name: "Remove owner" }),
    );
  },
};

export const RemoveSelfOwner: Story = {
  args: { account: readyAccount, tab: "owners" },
  name: "Remove self owner confirmation",
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("button", { name: "Actions for Ada Lovelace" }),
    );
    await userEvent.click(
      await body.findByRole("menuitem", { name: "Remove owner" }),
    );
    const dialog = await body.findByRole("dialog", {
      name: "Remove yourself as an owner of fleet-bot?",
    });
    await expect(
      dialog.querySelector(".pf-v6-c-modal-box__title-icon"),
    ).toBeNull();
    await expect(
      within(dialog).getByRole("button", { name: "Remove owner" }).className,
    ).toContain("pf-m-primary");
  },
};

export const DeleteBlocked: Story = {
  args: {
    account: readyAccount,
    soleOwner: page([soleOwnedGateway], 1),
    tab: "details",
  },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("button", { name: "Actions for fleet-bot" }),
    );
    await userEvent.click(
      await body.findByRole("menuitem", { name: /^Delete/ }),
    );
  },
};

const repositoryManagedAccount: PlatformServiceAccountDetail = {
  ...readyAccount,
  clientId: "psa-fullsend-hosted",
  connection: {},
  costCenter: undefined,
  description: "Runs the hosted Fullsend agents from CI.",
  federatedCredentials: [
    {
      name: "fullsend-main",
      provider: "github-actions",
      subject: [
        { key: "repository", value: "openshift-online/hypershell" },
        { key: "environment", value: "production" },
        {
          key: "workflow_ref",
          value:
            "openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main",
        },
        {
          key: "events",
          value: [
            "issues",
            "push",
            "schedule",
            "workflow_dispatch",
            "workflow_run",
          ],
        },
      ],
    },
    {
      name: "gl-main",
      provider: "gitlab-ci",
      subject: [
        { key: "ref_protected", value: true },
        { key: "project_path", value: "acme/app" },
      ],
    },
  ],
  name: "fullsend-hosted",
  repositoryId: "repo-1",
  repositoryUrl: "https://github.com/openshift-online/hypershell",
  secretGeneratedAt: undefined,
  subject: "service-account-psa-fullsend-hosted",
};

export const RepositoryManaged: Story = {
  args: { account: repositoryManagedAccount, tab: "details" },
  name: "Repository-managed",
};

export const RepositoryManagedDisabled: Story = {
  args: {
    account: {
      ...repositoryManagedAccount,
      disabledAt: "2026-11-20T12:00:00Z",
      status: "disabled",
    },
    tab: "details",
  },
  name: "Repository-managed disabled",
};

export const RepositoryManagedUnknownRepository: Story = {
  args: {
    account: {
      ...repositoryManagedAccount,
      federatedCredentials: [],
      repositoryUrl: undefined,
    },
    tab: "owners",
  },
  name: "Repository-managed unknown repository",
};

const sourceCommitSha = "0123456789abcdef0123456789abcdef01234567";

const repositoryLinkContext: RepositoryLinkContext = {
  forgeDefaultBranch: "main",
  forgeFullName: "openshift-online/hypershell",
  importPath: "",
  importSource: "verified_commit",
  provider: "github",
  url: "https://github.com/openshift-online/hypershell",
  verifiedCommitSha: sourceCommitSha,
};

const sourceFileAccount: PlatformServiceAccountDetail = {
  ...repositoryManagedAccount,
  federatedCredentials: [],
  sourceCommitSha,
  sourcePath: ".hypershell/base/platform/fullsend-hosted-psa.yaml",
};

export const RepositoryManagedSourceFile: Story = {
  args: {
    account: sourceFileAccount,
    repositoryLinkContext,
    tab: "owners",
  },
  name: "Repository-managed source file",
};

export const RepositoryManagedWithoutSourceFile: Story = {
  args: {
    account: { ...sourceFileAccount, sourcePath: "" },
    repositoryLinkContext,
    tab: "details",
  },
  name: "Repository-managed without a source file",
};

export const RepositoryManagedWithoutRepositoryAccess: Story = {
  args: { account: sourceFileAccount, tab: "owners" },
  name: "Repository-managed without repository access",
};
