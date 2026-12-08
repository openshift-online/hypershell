import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, userEvent, within } from "storybook/test";

import {
  defaultPlatformServiceAccountListRequest,
  PlatformServiceAccountOperationError,
  type PlatformServiceAccount,
  type PlatformServiceAccountGatewayPage,
  type PlatformServiceAccountListRequest,
  type PlatformServiceAccountOperations,
} from "../../application/platform-service-accounts/platform-service-account-types";
import type { PlatformServiceAccountDialogRequest } from "./platform-service-account-dialogs";
import { PlatformServiceAccountToastProvider } from "./platform-service-account-toasts";
import { PlatformServiceAccountsPage } from "./platform-service-accounts-page";
import { PlatformServiceAccountOperationsContext } from "./use-platform-service-account-list";

function owner(username: string, name?: string) {
  return {
    createdAt: "2026-10-01T09:00:00Z",
    name,
    userId: username,
    username,
  };
}

function account(
  id: string,
  name: string,
  overrides: Partial<PlatformServiceAccount> = {},
): PlatformServiceAccount {
  return {
    clientId: `psa-client-${id}`,
    costCenter: "cc-1042",
    createdAt: "2026-10-01T09:00:00Z",
    createdByUserId: "ada",
    id,
    name,
    owners: [owner("ada", "Ada Lovelace"), owner("grace")],
    status: "ready",
    subject: `service-account:${id}`,
    updatedAt: "2026-10-01T09:00:00Z",
    ...overrides,
  };
}

const fleetBot = account("1", "fleet-bot");
const releasePipeline = account("2", "release-pipeline", {
  costCenter: undefined,
});

const accounts: readonly PlatformServiceAccount[] = [
  fleetBot,
  releasePipeline,
  account("3", "payments-ci", {
    disabledAt: "2026-11-01T09:00:00Z",
    status: "disabled",
  }),
  account("4", "nightly-eval-runner", { status: "provisioning" }),
  account("5", "analytics-sync", {
    disabledAt: "2026-11-02T09:00:00Z",
    status: "degraded",
  }),
];

const noGateways: PlatformServiceAccountGatewayPage = {
  hiddenCount: 0,
  items: [],
  page: 1,
  size: 20,
  total: 0,
};

type ListBehavior = "empty" | "error" | "loaded" | "loading";

interface StoryOptions {
  gateways?: PlatformServiceAccountGatewayPage;
  list: ListBehavior;
  soleOwnerGateways?: PlatformServiceAccountGatewayPage;
}

function fakeOperations({
  gateways = noGateways,
  list,
  soleOwnerGateways = noGateways,
}: StoryOptions): PlatformServiceAccountOperations {
  const unsupported = () => Promise.reject(new Error("Not used in stories"));
  return {
    addPlatformServiceAccountOwner: unsupported,
    createPlatformServiceAccount: (input) =>
      Promise.resolve({
        account: account("9", input.name),
        credential: {
          clientId: "psa-client-9",
          clientSecret: "story-only-secret-value",
        },
      }),
    deletePlatformServiceAccount: () => Promise.resolve("deleted"),
    disablePlatformServiceAccount: (id) =>
      Promise.resolve({
        account: account(id, "fleet-bot"),
        outcome: "applied",
      }),
    enablePlatformServiceAccount: (id) =>
      Promise.resolve({
        account: account(id, "fleet-bot"),
        outcome: "applied",
      }),
    getPlatformServiceAccount: unsupported,
    listPlatformServiceAccountGateways: (_id, request) =>
      Promise.resolve(request.soleOwner ? soleOwnerGateways : gateways),
    listPlatformServiceAccountOwners: unsupported,
    listPlatformServiceAccounts: (request) => {
      if (list === "loading") {
        return new Promise(() => undefined);
      }
      if (list === "error") {
        return Promise.reject(
          new PlatformServiceAccountOperationError("unavailable", {
            statusCode: 503,
          }),
        );
      }
      const items = list === "empty" ? [] : accounts;
      return Promise.resolve({
        items,
        page: request.page,
        size: request.size,
        total: items.length,
      });
    },
    regeneratePlatformServiceAccountSecret: (id) =>
      Promise.resolve({
        account: account(id, "fleet-bot"),
        credential: {
          clientId: `psa-client-${id}`,
          clientSecret: "story-only-secret-value",
        },
      }),
    removePlatformServiceAccountOwner: unsupported,
    searchPlatformServiceAccountOwnerDirectory: unsupported,
    updatePlatformServiceAccount: (id, input) =>
      Promise.resolve(account(id, input.name ?? "fleet-bot")),
  };
}

function PlatformServiceAccountsPreview({
  initialDialogRequest,
  initialListState = defaultPlatformServiceAccountListRequest,
  isPlatformAdmin = false,
  ...options
}: StoryOptions & {
  initialDialogRequest?: PlatformServiceAccountDialogRequest;
  initialListState?: PlatformServiceAccountListRequest;
  isPlatformAdmin?: boolean;
}) {
  const [queryClient] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  );
  const [operations] = useState(() => fakeOperations(options));
  const [listState, setListState] = useState(initialListState);
  return (
    <MemoryRouter>
      <QueryClientProvider client={queryClient}>
        <PlatformServiceAccountOperationsContext.Provider value={operations}>
          <PlatformServiceAccountToastProvider>
            <PlatformServiceAccountsPage
              costCenterLookupUrl="https://finance.example.com/cost-centers"
              detailHref={(id) => `/platform-service-accounts/${id}`}
              gatewaysHref="/gateways"
              initialDialogRequest={initialDialogRequest}
              isPlatformAdmin={isPlatformAdmin}
              listState={listState}
              onListStateChange={setListState}
            />
          </PlatformServiceAccountToastProvider>
        </PlatformServiceAccountOperationsContext.Provider>
      </QueryClientProvider>
    </MemoryRouter>
  );
}

const meta = {
  title: "Production/Platform service accounts/List",
  component: PlatformServiceAccountsPreview,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof PlatformServiceAccountsPreview>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = { args: { list: "loaded" } };

export const PlatformAdmin: Story = {
  args: { isPlatformAdmin: true, list: "loaded" },
};

export const Empty: Story = { args: { list: "empty" } };

export const FilteredEmpty: Story = {
  args: {
    initialListState: {
      ...defaultPlatformServiceAccountListRequest,
      costCenter: "cc-9999",
      status: "deleting",
    },
    list: "empty",
  },
};

export const Loading: Story = { args: { list: "loading" } };

export const LoadError: Story = { args: { list: "error" } };

export const Create: Story = {
  args: { initialDialogRequest: { kind: "create" }, list: "loaded" },
};

export const SecretAfterCreate: Story = {
  args: { initialDialogRequest: { kind: "create" }, list: "loaded" },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.type(
      await body.findByRole("textbox", { name: "Name" }),
      "release-bot",
    );
    await userEvent.click(body.getByRole("button", { name: "Create" }));
    await expect(
      await body.findByRole("heading", { name: "release-bot was created" }),
    ).toBeVisible();
  },
};

export const DeleteBlocked: Story = {
  args: {
    initialDialogRequest: { account: fleetBot, kind: "delete" },
    list: "loaded",
    soleOwnerGateways: {
      hiddenCount: 1,
      items: [{ id: "gw-1", name: "gw-ci", role: "owner", soleOwner: true }],
      page: 1,
      size: 20,
      total: 1,
    },
  },
};

export const DeleteWithGatewayAccess: Story = {
  args: {
    gateways: {
      hiddenCount: 2,
      items: [
        { id: "gw-2", name: "gw-team", role: "user", soleOwner: false },
        {
          id: "gw-3",
          name: "payments-gateway",
          role: "admin",
          soleOwner: false,
        },
      ],
      page: 1,
      size: 20,
      total: 2,
    },
    initialDialogRequest: { account: releasePipeline, kind: "delete" },
    list: "loaded",
  },
};
