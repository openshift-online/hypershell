import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, within } from "storybook/test";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import {
  defaultRepositoryRegistrationListRequest,
  RepositoryRegistrationOperationError,
  type RepositoryRegistration,
  type RepositoryRegistrationListRequest,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { sessionQueryKey } from "../shell/use-session";
import {
  pendingRepositoryRegistration,
  repositoryRegistrationFixtures,
} from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationsPage } from "./repository-registrations-page";
import { RequireRepositoryRegistrationAccess } from "./require-repository-registration-access";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

type ListScenario =
  | "empty"
  | "error"
  | "import-problems"
  | "loaded"
  | "loading";

const registrations = repositoryRegistrationFixtures(45);

/** Rows with no line, one refusal, and an import error (WEB-REPO-18). */
const importStatuses = [
  "",
  'PlatformServiceAccount/ci-bot: invalid_owner: spec.owners entry "ghost" is not a user in the realm directory',
  [
    "Repository: import_error: render failed: .hypershell/accounts.yaml: line 4: mapping values are not allowed here",
    "PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required",
  ].join("\n"),
];

function withImportStatus(
  importStatus: string,
  index: number,
): RepositoryRegistration {
  return {
    ...(registrations[index] ?? pendingRepositoryRegistration),
    importAllowed: true,
    importStatus,
  };
}

const importProblemRegistrations = importStatuses.map(withImportStatus);

const creatorSession: BrowserSession = {
  authEnabled: true,
  authenticated: true,
  roles: ["gateway:creator"],
  user: { name: "Sam Rivera", preferredUsername: "srivera" },
};

const noRoleSession: BrowserSession = { ...creatorSession, roles: [] };

const platformAdminSession: BrowserSession = {
  ...creatorSession,
  roles: ["platform:admin"],
  user: { name: "Ada Lovelace", preferredUsername: "alovelace" },
};

const pending = () => new Promise<never>(() => undefined);

function fakeOperations(list: ListScenario): RepositoryRegistrationOperations {
  return {
    deleteRepositoryRegistration: pending,
    findVerifiedRepositoryRegistration: pending,
    getRepositoryRegistration: pending,
    listRepositoryRegistrations: (request) => {
      if (list === "loading") {
        return pending();
      }
      if (list === "error") {
        return Promise.reject(
          new RepositoryRegistrationOperationError("unavailable", {
            statusCode: 503,
          }),
        );
      }
      const search = request.search.toLowerCase();
      const source =
        list === "import-problems" ? importProblemRegistrations : registrations;
      const matching =
        list === "empty"
          ? []
          : source.filter(
              (item) =>
                (search === "" || item.name.includes(search)) &&
                (request.state === undefined ||
                  item.verificationState === request.state),
            );
      const start = (request.page - 1) * request.size;
      return Promise.resolve({
        items: matching.slice(start, start + request.size),
        page: request.page,
        size: request.size,
        total: matching.length,
      });
    },
    recordRepositoryDeleteRequested: () => undefined,
    registerRepository: pending,
    requestRepositoryVerification: pending,
  };
}

function ListPreview({
  initialListState = defaultRepositoryRegistrationListRequest,
  isPlatformAdmin = false,
  list,
  noAccess = false,
}: {
  initialListState?: RepositoryRegistrationListRequest;
  /** Signs in a `platform:admin`, who sees every registration. */
  isPlatformAdmin?: boolean;
  list: ListScenario;
  /** Renders the area's permission gate for a session it refuses. */
  noAccess?: boolean;
}) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    let session = creatorSession;
    if (noAccess) {
      session = noRoleSession;
    } else if (isPlatformAdmin) {
      session = platformAdminSession;
    }
    client.setQueryData(sessionQueryKey, session);
    return client;
  });
  const [operations] = useState(() => fakeOperations(list));
  const [listState, setListState] = useState(initialListState);
  return (
    <MemoryRouter>
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext value={operations}>
          <RequireRepositoryRegistrationAccess gatewaysHref="/gateways">
            <RepositoryRegistrationsPage
              detailHref={(id) => `/repositories/${id}`}
              listState={listState}
              onListStateChange={setListState}
            />
          </RequireRepositoryRegistrationAccess>
        </RepositoryRegistrationOperationsContext>
      </QueryClientProvider>
    </MemoryRouter>
  );
}

const meta = {
  component: ListPreview,
  parameters: { layout: "fullscreen" },
  title: "Production/Repositories/List",
} satisfies Meta<typeof ListPreview>;

export default meta;

type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: { list: "loaded" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const table = await canvas.findByRole("grid", {
      name: "Repository registrations",
    });
    await expect(
      within(table).getByRole("link", { name: "service-001" }),
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Register repository" }),
    ).toBeVisible();
  },
};

export const Empty: Story = {
  args: { list: "empty" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("heading", {
        name: "No registrations that you registered or own",
      }),
    ).toBeVisible();
    await expect(
      canvas.getByText(
        "Registrations of other people aren't listed. Register a public GitHub repository to connect it to HyperShell. You can also register one with hsctl register repository.",
      ),
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Register repository" }),
    ).toBeVisible();
  },
};

export const EmptyForAPlatformAdmin: Story = {
  args: { isPlatformAdmin: true, list: "empty" },
  name: "Empty for a platform admin",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("heading", {
        name: "No repository is registered",
      }),
    ).toBeVisible();
    await expect(
      canvas.getByText(
        "Register a public GitHub repository to connect it to HyperShell. You can also register one with hsctl register repository.",
      ),
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Register repository" }),
    ).toBeVisible();
  },
};

export const FilteredEmpty: Story = {
  args: {
    initialListState: {
      ...defaultRepositoryRegistrationListRequest,
      search: "no-such-repository",
    },
    list: "loaded",
  },
  name: "Filtered empty",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("heading", { name: "No registration matches" }),
    ).toBeVisible();
  },
};

export const Loading: Story = { args: { list: "loading" } };

export const LoadError: Story = {
  args: { list: "error" },
  name: "Load error",
};

export const NoAccess: Story = {
  args: { list: "loaded", noAccess: true },
  name: "No access",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("heading", {
        name: "You do not have access to repository registrations",
      }),
    ).toBeVisible();
    await expect(canvas.queryByRole("grid")).toBeNull();
    await expect(
      canvas.queryByRole("button", { name: "Register repository" }),
    ).toBeNull();
  },
};

export const ImportProblems: Story = {
  args: { list: "import-problems" },
  name: "Import problems",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("link", {
        name: "2 problems, import of service-003",
      }),
    ).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "1 problem, import of service-002" }),
    ).toBeVisible();
  },
};
