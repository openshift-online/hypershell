import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, userEvent, within } from "storybook/test";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import {
  defaultRepositoryRegistrationListRequest,
  RepositoryRegistrationOperationError,
  type RepositoryImportedResources,
  type RepositoryRegistration,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { sessionQueryKey } from "../shell/use-session";
import {
  deletableRepositoryRegistration,
  importedResourcesWithoutSourceFile,
  noImportedResources,
  pendingRepositoryRegistration,
  refusedImportedResources,
  repositoryInUseReason,
  someImportedResources,
} from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationDeleteModal } from "./repository-registration-delete-modal";
import { RepositoryRegistrationToastProvider } from "./repository-registration-toasts";
import { RepositoryRegistrationsPage } from "./repository-registrations-page";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

/*
 * The "Delete" state vocabulary of WEB-REPO-09 to WEB-REPO-16. Values are
 * synthetic and realistic. The unit tests of the modal prove that API reason
 * text with markup renders as text (WEB-REPO-16.06).
 */

type ImpactScenario = "error" | "loading" | RepositoryImportedResources | null;

type DeleteScenario =
  | "deleted"
  | "denied"
  | "in-use"
  | "incomplete"
  | "no-response"
  | "not-found"
  | "pending"
  | "unknown";

interface Scenario {
  /** The delete response. */
  deletion?: DeleteScenario;
  /** The impact of the detail read, or how its read behaves. */
  impact?: ImpactScenario;
  /** Renders the collection page for this user instead of the modal. */
  pageUser?: string;
  verificationMode?: string;
}

const pending = () => new Promise<never>(() => undefined);

function session(username: string): BrowserSession {
  return {
    authEnabled: true,
    authenticated: true,
    roles: ["gateway:creator"],
    user: { name: "Sam Rivera", preferredUsername: username },
  };
}

function repositoryOf(scenario: Scenario): RepositoryRegistration {
  const impact = scenario.impact;
  return deletableRepositoryRegistration(
    impact === undefined ||
      impact === null ||
      impact === "error" ||
      impact === "loading"
      ? undefined
      : impact,
    scenario.verificationMode === undefined
      ? {}
      : { verificationMode: scenario.verificationMode },
  );
}

function deleteResponse(deletion: DeleteScenario | undefined): Promise<void> {
  switch (deletion) {
    case "pending":
      return pending();
    case "in-use":
      return Promise.reject(
        new RepositoryRegistrationOperationError("conflicted", {
          code: "repository_in_use",
          detail: repositoryInUseReason,
          statusCode: 409,
        }),
      );
    case "denied":
      return Promise.reject(
        new RepositoryRegistrationOperationError("denied", {
          statusCode: 403,
        }),
      );
    case "not-found":
      return Promise.reject(
        new RepositoryRegistrationOperationError("not-found", {
          statusCode: 404,
        }),
      );
    case "incomplete":
      return Promise.reject(
        new RepositoryRegistrationOperationError("unavailable", {
          code: "repository_delete_incomplete",
          detail: "gateway payments-gw-3 could not be removed from its cluster",
          statusCode: 503,
        }),
      );
    case "unknown":
      return Promise.reject(
        new RepositoryRegistrationOperationError("unavailable", {
          statusCode: 500,
        }),
      );
    case "no-response":
      return Promise.reject(
        new RepositoryRegistrationOperationError("unavailable", {
          noResponse: true,
        }),
      );
    case "deleted":
    case undefined:
      return Promise.resolve();
  }
}

function fakeOperations(scenario: Scenario): RepositoryRegistrationOperations {
  const repository = repositoryOf(scenario);
  return {
    deleteRepositoryRegistration: () => deleteResponse(scenario.deletion),
    findVerifiedRepositoryRegistration: pending,
    getRepositoryRegistration: () => {
      if (scenario.impact === "loading") {
        return pending();
      }
      if (scenario.impact === "error") {
        return Promise.reject(
          new RepositoryRegistrationOperationError("unavailable", {
            statusCode: 503,
          }),
        );
      }
      return Promise.resolve(repository);
    },
    listRepositoryRegistrations: () =>
      Promise.resolve({
        items: [pendingRepositoryRegistration, repository],
        page: 1,
        size: 20,
        total: 2,
      }),
    recordRepositoryDeleteRequested: () => undefined,
    registerRepository: pending,
    requestRepositoryVerification: pending,
  };
}

function DeletePreview(scenario: Scenario) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      defaultOptions: {
        mutations: { retry: false },
        queries: { retry: false },
      },
    });
    client.setQueryData(
      sessionQueryKey,
      session(scenario.pageUser ?? "srivera"),
    );
    return client;
  });
  const [operations] = useState(() => fakeOperations(scenario));
  const [isOpen, setIsOpen] = useState(true);
  return (
    <MemoryRouter initialEntries={["/repositories"]}>
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext value={operations}>
          <RepositoryRegistrationToastProvider>
            {scenario.pageUser === undefined ? (
              isOpen ? (
                <RepositoryRegistrationDeleteModal
                  entryPoint="row"
                  onClose={() => {
                    setIsOpen(false);
                  }}
                  repository={repositoryOf(scenario)}
                />
              ) : null
            ) : (
              <RepositoryRegistrationsPage
                detailHref={(id) => `/repositories/${id}`}
                listState={defaultRepositoryRegistrationListRequest}
                onListStateChange={() => undefined}
              />
            )}
          </RepositoryRegistrationToastProvider>
        </RepositoryRegistrationOperationsContext>
      </QueryClientProvider>
    </MemoryRouter>
  );
}

const meta = {
  component: DeletePreview,
  parameters: { layout: "fullscreen" },
  title: "Production/Repositories/Delete",
} satisfies Meta<typeof DeletePreview>;

export default meta;

type Story = StoryObj<typeof meta>;

/** The modal is portalled to the document body. */
function screenOf(canvasElement: HTMLElement) {
  return within(canvasElement.ownerDocument.body);
}

async function confirmDelete({
  canvasElement,
}: {
  canvasElement: HTMLElement;
}) {
  const screen = screenOf(canvasElement);
  await screen.findByText(/removes only the registration/u);
  await userEvent.click(screen.getByRole("button", { name: "Delete" }));
}

const single = { impact: noImportedResources };

export const Allowed: Story = {
  args: { pageUser: "srivera" },
  play: async ({ canvasElement }) => {
    const screen = screenOf(canvasElement);
    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for payments" }),
    );
    await expect(
      screen.getByRole("menuitem", { name: "Delete" }),
    ).toBeVisible();
  },
};

export const NotAllowed: Story = {
  args: { pageUser: "user-b" },
  name: "Not allowed",
  play: async ({ canvasElement }) => {
    const screen = screenOf(canvasElement);
    await screen.findByText("payments");
    await expect(
      screen.queryByRole("button", { name: /^Actions for/u }),
    ).toBeNull();
  },
};

export const NoImportedResources: Story = {
  args: single,
  name: "No imported resources",
};

export const ImportedResources: Story = {
  args: { impact: someImportedResources },
  name: "Imported resources",
};

export const ImportedResourcesWithoutSourceFile: Story = {
  args: { impact: importedResourcesWithoutSourceFile },
  name: "Imported resources without a source file",
};

export const LinkedCiTrustsInObserve: Story = {
  args: {
    impact: { ...noImportedResources, registeredCiTrusts: 2 },
    verificationMode: "observe",
  },
  name: "Linked CI trusts in observe",
};

export const LinkedCiTrustsInEnforce: Story = {
  args: {
    impact: { ...noImportedResources, registeredCiTrusts: 2 },
    verificationMode: "enforce",
  },
  name: "Linked CI trusts in enforce",
};

export const RefusedBeforeConfirm: Story = {
  args: { impact: refusedImportedResources },
  name: "Refused before confirm",
};

export const ImpactUnknown: Story = {
  args: { impact: null },
  name: "Impact unknown",
};

export const ImpactLoading: Story = {
  args: { impact: "loading" },
  name: "Impact loading",
};

export const ImpactLoadError: Story = {
  args: { impact: "error" },
  name: "Impact load error",
};

export const Deleting: Story = {
  args: { ...single, deletion: "pending" },
  play: confirmDelete,
};

export const InUse: Story = {
  args: { ...single, deletion: "in-use" },
  name: "In use",
  play: async (context) => {
    await confirmDelete(context);
    const screen = screenOf(context.canvasElement);
    await expect(await screen.findByText(repositoryInUseReason)).toBeVisible();
  },
};

export const Denied: Story = {
  args: { ...single, deletion: "denied" },
  play: confirmDelete,
};

export const AlreadyDeleted: Story = {
  args: { ...single, deletion: "not-found" },
  name: "Already deleted",
  play: confirmDelete,
};

export const Incomplete: Story = {
  args: { ...single, deletion: "incomplete" },
  play: confirmDelete,
};

export const RequestFailed: Story = {
  args: { ...single, deletion: "unknown" },
  name: "Request failed",
  play: confirmDelete,
};

export const NoResponse: Story = {
  args: { ...single, deletion: "no-response" },
  name: "No response",
  play: confirmDelete,
};

export const Deleted: Story = {
  args: { impact: someImportedResources, deletion: "deleted" },
  play: async ({ canvasElement }) => {
    const screen = screenOf(canvasElement);
    await userEvent.type(
      await screen.findByRole("textbox", {
        name: "Type the repository path to confirm",
      }),
      "acme/payments",
    );
    await userEvent.click(screen.getByRole("button", { name: "Delete" }));
    await expect(
      await screen.findByText("Registration payments deleted"),
    ).toBeVisible();
  },
};
