import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, within } from "storybook/test";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import {
  defaultRepositoryRegistrationListRequest,
  RepositoryRegistrationOperationError,
  type RepositoryRegistrationListRequest,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { sessionQueryKey } from "../shell/use-session";
import { repositoryRegistrationFixtures } from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationsPage } from "./repository-registrations-page";
import { RequireRepositoryRegistrationAccess } from "./require-repository-registration-access";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

type ListScenario = "empty" | "error" | "loaded" | "loading";

const registrations = repositoryRegistrationFixtures(45);

const creatorSession: BrowserSession = {
  authEnabled: true,
  authenticated: true,
  roles: ["gateway:creator"],
  user: { name: "Sam Rivera", preferredUsername: "srivera" },
};

const noRoleSession: BrowserSession = { ...creatorSession, roles: [] };

const pending = () => new Promise<never>(() => undefined);

function fakeOperations(list: ListScenario): RepositoryRegistrationOperations {
  return {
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
      const matching =
        list === "empty"
          ? []
          : registrations.filter(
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
    registerRepository: pending,
    requestRepositoryVerification: pending,
  };
}

function ListPreview({
  initialListState = defaultRepositoryRegistrationListRequest,
  list,
  noAccess = false,
}: {
  initialListState?: RepositoryRegistrationListRequest;
  list: ListScenario;
  /** Renders the area's permission gate for a session it refuses. */
  noAccess?: boolean;
}) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    client.setQueryData(
      sessionQueryKey,
      noAccess ? noRoleSession : creatorSession,
    );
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
      await canvas.findByRole("button", { name: "Register repository" }),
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
