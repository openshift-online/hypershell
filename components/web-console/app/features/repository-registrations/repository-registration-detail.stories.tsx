import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { userEvent, within } from "storybook/test";

import type { BrowserSession } from "../../adapters/session/session-adapter";
import {
  RepositoryRegistrationOperationError,
  type RepositoryRegistration,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { sessionQueryKey } from "../shell/use-session";
import { RepositoryRegistrationDetailPage } from "./repository-registration-detail-page";
import {
  pendingRepositoryRegistration,
  verifiedRepositoryRegistration,
} from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

interface Scenario {
  notFound?: boolean;
  repository?: RepositoryRegistration;
  /** The Verify now response. */
  verify?: "accepted" | "rate-limited";
}

const registrantSession: BrowserSession = {
  authEnabled: true,
  authenticated: true,
  roles: ["gateway:creator"],
  user: { name: "Sam Rivera", preferredUsername: "srivera" },
};

const pending = () => new Promise<never>(() => undefined);

function fakeOperations(scenario: Scenario): RepositoryRegistrationOperations {
  return {
    deleteRepositoryRegistration: pending,
    getRepositoryRegistration: () => {
      if (scenario.notFound) {
        return Promise.reject(
          new RepositoryRegistrationOperationError("not-found", {
            statusCode: 404,
          }),
        );
      }
      return scenario.repository
        ? Promise.resolve(scenario.repository)
        : pending();
    },
    listRepositoryRegistrations: pending,
    recordRepositoryDeleteRequested: () => undefined,
    requestRepositoryVerification: () =>
      scenario.verify === "rate-limited"
        ? Promise.reject(
            new RepositoryRegistrationOperationError("rate-limited", {
              retryAfterSeconds: 42,
              statusCode: 429,
            }),
          )
        : Promise.resolve(),
  };
}

function DetailPreview(scenario: Scenario) {
  const [queryClient] = useState(() => {
    const client = new QueryClient({
      defaultOptions: {
        mutations: { retry: false },
        queries: { retry: false },
      },
    });
    client.setQueryData(sessionQueryKey, registrantSession);
    return client;
  });
  const [operations] = useState(() => fakeOperations(scenario));
  return (
    <MemoryRouter initialEntries={["/repositories/r1"]}>
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext value={operations}>
          <RepositoryRegistrationDetailPage
            collectionHref="/repositories"
            gatewaysHref="/gateways"
            repositoryId="r1"
          />
        </RepositoryRegistrationOperationsContext>
      </QueryClientProvider>
    </MemoryRouter>
  );
}

const meta = {
  component: DetailPreview,
  parameters: { layout: "fullscreen" },
  title: "Production/Repositories/Detail",
} satisfies Meta<typeof DetailPreview>;

export default meta;

type Story = StoryObj<typeof meta>;

const base = pendingRepositoryRegistration;

export const AddTheFile: Story = {
  args: { repository: base },
  name: "Add the file",
};

export const AddTheFileInObserve: Story = {
  args: {
    repository: {
      ...base,
      enforceWouldBlock: [
        "repository_pending_limit",
        "repository_not_verified",
      ],
      importAllowed: true,
      importSource: "legacy",
      verificationMode: "observe",
    },
  },
  name: "Add the file in observe",
};

export const ChangeTheFile: Story = {
  args: {
    repository: {
      ...base,
      verificationReason: "RegistrationEntryMismatch",
      verificationState: "Unverified",
    },
  },
  name: "Change the file",
};

export const InvalidFile: Story = {
  args: {
    repository: {
      ...base,
      verificationReason: "InvalidRegistrationFile",
      verificationState: "Unverified",
    },
  },
  name: "Invalid file",
};

export const NoValidOwner: Story = {
  args: {
    repository: {
      ...base,
      verificationReason: "NoValidOwner",
      verificationState: "Unverified",
    },
  },
  name: "No valid owner",
};

export const PullRequestOpen: Story = {
  args: {
    repository: {
      ...base,
      pullRequest: {
        author: "srivera",
        number: 128,
        title: "Register with HyperShell <b>now</b>",
        url: "https://github.com/acme/app/pull/128",
      },
    },
  },
  name: "Pull request open",
};

export const Hidden: Story = {
  args: {
    repository: { ...base, challenge: undefined, registrant: "alovelace" },
  },
};

export const NotReadYet: Story = {
  args: {
    repository: {
      ...base,
      forgeDefaultBranch: "",
      forgeFullName: "",
      forgeOwnerId: "",
      forgeRepositoryId: "",
    },
  },
  name: "Not read yet",
};

export const RepositoryProblem: Story = {
  args: {
    repository: {
      ...base,
      enforceWouldBlock: ["repository_not_public", "repository_not_verified"],
      verificationReason: "RepositoryNotPublic",
      verificationState: "Unverified",
    },
  },
  name: "Repository problem",
};

export const Disabled: Story = {
  args: { repository: { ...base, instanceUrl: "" } },
};

export const Closed: Story = {
  args: {
    repository: {
      ...base,
      verificationReason: "RepositoryAlreadyVerified",
      verificationState: "Superseded",
    },
  },
};

export const Verified: Story = {
  args: { repository: verifiedRepositoryRegistration },
};

export const VerificationRequested: Story = {
  args: { repository: base, verify: "accepted" },
  name: "Verification requested",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Verify now" }),
    );
  },
};

export const RateLimited: Story = {
  args: { repository: base, verify: "rate-limited" },
  name: "Rate limited",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Verify now" }),
    );
  },
};

export const Loading: Story = {
  args: {},
};

export const NotFound: Story = {
  args: { notFound: true },
  name: "Not found",
};
