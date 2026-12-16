import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, userEvent, within } from "storybook/test";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import {
  defaultPlatformServiceAccountListRequest,
  PlatformServiceAccountOperationError,
  type PlatformServiceAccount,
  type PlatformServiceAccountGatewayPage,
  type PlatformServiceAccountListRequest,
  type PlatformServiceAccountOperations,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { sessionQueryKey } from "../shell/use-session";
import type { PlatformServiceAccountDialogRequest } from "./platform-service-account-dialogs";
import { PlatformServiceAccountToastProvider } from "./platform-service-account-toasts";
import { PlatformServiceAccountsPage } from "./platform-service-accounts-page";
import { RequirePlatformServiceAccountAccess } from "./require-platform-service-account-access";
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
    federatedCredentials: [],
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

/** A repository-managed account (WEB-PSA-25). */
const fullsendHosted = account("6", "fullsend-hosted", {
  costCenter: undefined,
  federatedCredentials: [
    {
      name: "fullsend-main",
      provider: "github-actions",
      subject: [{ key: "repository", value: "openshift-online/hypershell" }],
    },
  ],
  repositoryId: "repo-1",
  repositoryUrl: "https://github.com/openshift-online/hypershell",
});

const noGateways: PlatformServiceAccountGatewayPage = {
  hiddenCount: 0,
  items: [],
  page: 1,
  size: 20,
  total: 0,
};

type ListBehavior = "empty" | "error" | "loaded" | "loading";

interface StoryOptions {
  /** The API refuses create with a `400` the form did not catch. */
  createFailure?: "invalid-cost-center";
  /** Accounts listed after the default ones. */
  extraAccounts?: readonly PlatformServiceAccount[];
  gateways?: PlatformServiceAccountGatewayPage;
  list: ListBehavior;
  soleOwnerGateways?: PlatformServiceAccountGatewayPage;
  /** The API refuses edit with `409 service_account_name_exists`. */
  updateFailure?: "name-exists";
}

/** A signed-in user with neither `gateway:creator` nor `platform:admin`. */
const gatewayUserSession: BrowserSession = {
  authEnabled: true,
  authenticated: true,
  roles: [],
  user: { name: "Sam Rivera", preferredUsername: "srivera" },
};

function fakeOperations({
  createFailure,
  extraAccounts = [],
  gateways = noGateways,
  list,
  soleOwnerGateways = noGateways,
  updateFailure,
}: StoryOptions): PlatformServiceAccountOperations {
  const unsupported = () => Promise.reject(new Error("Not used in stories"));
  return {
    addPlatformServiceAccountOwner: unsupported,
    createPlatformServiceAccount: (input) =>
      createFailure === "invalid-cost-center"
        ? Promise.reject(
            new PlatformServiceAccountOperationError("invalid", {
              code: "bad_request",
              reason: "cost_center has an invalid format",
              statusCode: 400,
            }),
          )
        : Promise.resolve({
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
    getPlatformServiceAccountRepositoryLinkContext: unsupported,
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
      const items = list === "empty" ? [] : [...accounts, ...extraAccounts];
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
      updateFailure === "name-exists"
        ? Promise.reject(
            new PlatformServiceAccountOperationError("conflicted", {
              code: "service_account_name_exists",
              statusCode: 409,
            }),
          )
        : Promise.resolve(account(id, input.name ?? "fleet-bot")),
  };
}

function PlatformServiceAccountsPreview({
  initialDialogRequest,
  initialListState = defaultPlatformServiceAccountListRequest,
  isPlatformAdmin = false,
  noAccess = false,
  ...options
}: StoryOptions & {
  initialDialogRequest?: PlatformServiceAccountDialogRequest;
  initialListState?: PlatformServiceAccountListRequest;
  isPlatformAdmin?: boolean;
  /** Renders the area's permission gate for a session it refuses. */
  noAccess?: boolean;
}) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    if (noAccess) {
      client.setQueryData(sessionQueryKey, gatewayUserSession);
    }
    return client;
  });
  const [operations] = useState(() => fakeOperations(options));
  const [listState, setListState] = useState(initialListState);
  const page = (
    <PlatformServiceAccountsPage
      costCenterLookupUrl="https://finance.example.com/cost-centers"
      detailHref={(id) => `/platform-service-accounts/${id}`}
      gatewaysHref="/gateways"
      initialDialogRequest={initialDialogRequest}
      isPlatformAdmin={isPlatformAdmin}
      listState={listState}
      onListStateChange={setListState}
    />
  );
  return (
    <MemoryRouter>
      <QueryClientProvider client={queryClient}>
        <PlatformServiceAccountOperationsContext.Provider value={operations}>
          <PlatformServiceAccountToastProvider>
            {noAccess ? (
              <RequirePlatformServiceAccountAccess gatewaysHref="/gateways">
                {page}
              </RequirePlatformServiceAccountAccess>
            ) : (
              page
            )}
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
      await body.findByRole("heading", {
        name: "Platform service account release-bot created",
      }),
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

export const NoAccess: Story = { args: { list: "loaded", noAccess: true } };

export const CreateValidationError: Story = {
  args: { initialDialogRequest: { kind: "create" }, list: "loaded" },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole("button", { name: "Create" }));
  },
};

export const CreateApiError: Story = {
  args: {
    createFailure: "invalid-cost-center",
    initialDialogRequest: { kind: "create" },
    list: "loaded",
  },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.type(
      await body.findByRole("textbox", { name: "Name" }),
      "release-bot",
    );
    await userEvent.click(body.getByRole("button", { name: "Create" }));
  },
};

export const Edit: Story = {
  args: {
    initialDialogRequest: { account: fleetBot, kind: "edit" },
    list: "loaded",
  },
};

export const EditValidationError: Story = {
  args: {
    initialDialogRequest: { account: fleetBot, kind: "edit" },
    list: "loaded",
    updateFailure: "name-exists",
  },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    const name = await body.findByRole("textbox", { name: "Name" });
    await userEvent.clear(name);
    await userEvent.type(name, "release-pipeline");
    await userEvent.click(body.getByRole("button", { name: "Save" }));
  },
};

export const RegenerateSecret: Story = {
  args: {
    initialDialogRequest: { account: fleetBot, kind: "regenerate" },
    list: "loaded",
  },
};

export const RegeneratedSecret: Story = {
  args: {
    initialDialogRequest: { account: fleetBot, kind: "regenerate" },
    list: "loaded",
  },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("button", { name: "Regenerate secret" }),
    );
  },
};

export const Disable: Story = {
  args: {
    initialDialogRequest: { account: fleetBot, kind: "disable" },
    list: "loaded",
  },
};

export const Enabled: Story = {
  args: { list: "loaded" },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("button", { name: "Actions for payments-ci" }),
    );
    await userEvent.click(
      await body.findByRole("menuitem", { name: "Enable" }),
    );
  },
};

export const Delete: Story = {
  args: {
    initialDialogRequest: { account: releasePipeline, kind: "delete" },
    list: "loaded",
  },
};

export const Deleted: Story = {
  args: {
    initialDialogRequest: { account: releasePipeline, kind: "delete" },
    list: "loaded",
  },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole("button", { name: "Delete" }));
  },
};

export const RepositoryManagedRowActions: Story = {
  args: { extraAccounts: [fullsendHosted], list: "loaded" },
  name: "Repository-managed row actions",
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(
      await body.findByRole("button", { name: "Actions for fullsend-hosted" }),
    );
  },
};
