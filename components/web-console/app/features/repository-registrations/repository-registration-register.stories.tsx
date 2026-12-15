import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter, Route, Routes, useParams } from "react-router";
import { expect, userEvent, within } from "storybook/test";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import {
  defaultRepositoryRegistrationListRequest,
  RepositoryRegistrationOperationError,
  type RepositoryRegistration,
  type RepositoryRegistrationFailureKind,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { sessionQueryKey } from "../shell/use-session";
import {
  pendingRepositoryRegistration,
  repositoryRegistrationFixtures,
} from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationDetailPage } from "./repository-registration-detail-page";
import { RepositoryRegistrationsPage } from "./repository-registrations-page";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

/** The response of the register request in a story (WEB-REPO-13). */
type RegisterScenario =
  | "already-verified"
  | "already-verified-not-visible"
  | "denied"
  | "forge-unavailable"
  | "host-not-supported"
  | "no-response"
  | "not-canonical"
  | "not-public"
  | "pending-limit"
  | "request-failed"
  | "submitting"
  | "success";

const registrations = repositoryRegistrationFixtures(3);

const creatorSession: BrowserSession = {
  authEnabled: true,
  authenticated: true,
  roles: ["gateway:creator"],
  user: { name: "Sam Rivera", preferredUsername: "srivera" },
};

// A `201` registration has no check yet: `last_checked_at` is absent and
// `last_check_reason` is empty (PLAT-DATA-38).
const created: RepositoryRegistration = {
  ...pendingRepositoryRegistration,
  forgeFullName: "acme/app",
  id: "r-new",
  lastCheckReason: "",
  name: "acme/app",
  registrant: "srivera",
  url: "https://github.com/acme/app",
  verificationReason: "AwaitingProof",
  verificationState: "Pending",
};
delete created.lastCheckedAt;

const pending = () => new Promise<never>(() => undefined);

type RefusalOptions = ConstructorParameters<
  typeof RepositoryRegistrationOperationError
>[1];

function refusal(
  kind: RepositoryRegistrationFailureKind,
  options: RefusalOptions,
): Promise<never> {
  return Promise.reject(
    new RepositoryRegistrationOperationError(kind, options),
  );
}

function register(
  scenario: RegisterScenario | undefined,
): Promise<RepositoryRegistration> {
  switch (scenario) {
    case "already-verified":
    case "already-verified-not-visible":
      return refusal("conflicted", {
        code: "repository_url_conflict",
        conflictUrl: "https://github.com/acme/app",
        statusCode: 409,
      });
    case "denied":
      return refusal("denied", { statusCode: 403 });
    case "forge-unavailable":
      return refusal("unavailable", {
        code: "forge_unavailable",
        statusCode: 503,
      });
    case "host-not-supported":
      return refusal("invalid", {
        code: "repository_host_not_supported",
        statusCode: 400,
      });
    case "no-response":
      return refusal("unavailable", { noResponse: true });
    case "not-canonical":
      return refusal("invalid", {
        canonicalUrl: "https://github.com/acme/new-app",
        code: "repository_url_not_canonical",
        statusCode: 400,
      });
    case "not-public":
      return refusal("invalid", {
        code: "repository_not_public",
        statusCode: 400,
      });
    case "pending-limit":
      return refusal("rate-limited", {
        code: "repository_pending_limit",
        statusCode: 429,
      });
    case "request-failed":
      return refusal("unavailable", { statusCode: 503 });
    case "success":
      return Promise.resolve(created);
    case "submitting":
    case undefined:
      return pending();
  }
}

function fakeOperations(
  scenario: RegisterScenario | undefined,
): RepositoryRegistrationOperations {
  return {
    deleteRepositoryRegistration: pending,
    // The lookup finds only a registration that is visible to the user
    // (PLAT-DATA-41).
    findVerifiedRepositoryRegistration: () =>
      Promise.resolve(
        scenario === "already-verified-not-visible"
          ? null
          : { id: "r2", name: "acme-app" },
      ),
    getRepositoryRegistration: () => Promise.resolve(created),
    listRepositoryRegistrations: (request) =>
      Promise.resolve({
        items: registrations,
        page: request.page,
        size: request.size,
        total: registrations.length,
      }),
    recordRepositoryDeleteRequested: () => undefined,
    registerRepository: () => register(scenario),
    requestRepositoryVerification: () => Promise.resolve({}),
  };
}

function DetailRoute() {
  const { repositoryId = "" } = useParams();
  return (
    <RepositoryRegistrationDetailPage
      collectionHref="/repositories"
      gatewaysHref="/gateways"
      repositoryId={repositoryId}
    />
  );
}

function CollectionRoute() {
  const [listState, setListState] = useState(
    defaultRepositoryRegistrationListRequest,
  );
  return (
    <RepositoryRegistrationsPage
      detailHref={(id) => `/repositories/${id}`}
      listState={listState}
      onListStateChange={setListState}
    />
  );
}

function RegisterPreview({ register }: { register?: RegisterScenario }) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      defaultOptions: {
        mutations: { retry: false },
        queries: { retry: false },
      },
    });
    client.setQueryData(sessionQueryKey, creatorSession);
    return client;
  });
  const [operations] = useState(() => fakeOperations(register));
  return (
    <MemoryRouter initialEntries={["/repositories"]}>
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext value={operations}>
          <Routes>
            <Route element={<CollectionRoute />} path="/repositories" />
            <Route
              element={<DetailRoute />}
              path="/repositories/:repositoryId"
            />
          </Routes>
        </RepositoryRegistrationOperationsContext>
      </QueryClientProvider>
    </MemoryRouter>
  );
}

const meta = {
  component: RegisterPreview,
  parameters: { layout: "fullscreen" },
  title: "Production/Repositories/Register",
} satisfies Meta<typeof RegisterPreview>;

export default meta;

type Story = StoryObj<typeof meta>;

async function openForm(canvasElement: HTMLElement) {
  const body = within(canvasElement.ownerDocument.body);
  await userEvent.click(
    await body.findByRole("button", { name: "Register repository" }),
  );
  return body;
}

async function submit(
  canvasElement: HTMLElement,
  url = "https://github.com/acme/app",
) {
  const body = await openForm(canvasElement);
  await userEvent.type(
    await body.findByRole("textbox", { name: /Repository URL/u }),
    url,
  );
  await userEvent.click(body.getByRole("button", { name: "Register" }));
  return body;
}

export const RegisterForm: Story = {
  args: {},
  name: "Register form",
  play: async ({ canvasElement }) => {
    const body = await openForm(canvasElement);
    await expect(
      await body.findByRole("dialog", { name: "Register repository" }),
    ).toBeVisible();
  },
};

export const ValidationError: Story = {
  args: {},
  name: "Validation error",
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement, "https://github.com/acme");
    await expect(
      await body.findByText("Fix 1 field before you continue"),
    ).toBeVisible();
  },
};

export const Submitting: Story = {
  args: { register: "submitting" },
  play: async ({ canvasElement }) => {
    await submit(canvasElement);
  },
};

export const NotPublic: Story = {
  args: { register: "not-public" },
  name: "Not public",
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement);
    await expect(
      await body.findByText(/The repository is not public on GitHub/u),
    ).toBeVisible();
  },
};

export const UrlNotCanonical: Story = {
  args: { register: "not-canonical" },
  name: "URL not canonical",
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement);
    await expect(
      await body.findByRole("button", { name: "Use the current URL" }),
    ).toBeVisible();
  },
};

export const HostNotSupported: Story = {
  args: { register: "host-not-supported" },
  name: "Host not supported",
  play: async ({ canvasElement }) => {
    await submit(canvasElement);
  },
};

export const AlreadyVerified: Story = {
  args: { register: "already-verified" },
  name: "Already verified",
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement);
    await expect(
      await body.findByRole("link", { name: "acme-app" }),
    ).toBeVisible();
  },
};

export const AlreadyVerifiedNotVisible: Story = {
  args: { register: "already-verified-not-visible" },
  name: "Already verified (not visible)",
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement);
    await expect(
      await body.findByRole("link", { name: "See the verified registrations" }),
    ).toBeVisible();
    await expect(
      body.getByText(/Only the registrant, the owners, and platform/u),
    ).toBeVisible();
  },
};

export const PendingLimit: Story = {
  args: { register: "pending-limit" },
  name: "Pending limit",
  play: async ({ canvasElement }) => {
    await submit(canvasElement);
  },
};

export const ForgeUnavailable: Story = {
  args: { register: "forge-unavailable" },
  name: "Forge unavailable",
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement);
    await expect(
      await body.findByRole("button", { name: "Try again" }),
    ).toBeVisible();
  },
};

export const Denied: Story = {
  args: { register: "denied" },
  play: async ({ canvasElement }) => {
    await submit(canvasElement);
  },
};

export const RequestFailed: Story = {
  args: { register: "request-failed" },
  name: "Request failed",
  play: async ({ canvasElement }) => {
    await submit(canvasElement);
  },
};

export const NoResponse: Story = {
  args: { register: "no-response" },
  name: "No response",
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement);
    await expect(
      await body.findByText("The registration may have been created"),
    ).toBeVisible();
  },
};

export const Success: Story = {
  args: { register: "success" },
  play: async ({ canvasElement }) => {
    const body = await submit(canvasElement);
    await expect(
      await body.findByRole("heading", { level: 1, name: "acme/app" }),
    ).toBeVisible();
    const notChecked = await body.findAllByText(
      "HyperShell hasn't checked the repository yet.",
    );
    await expect(notChecked[0]).toBeVisible();
  },
};
