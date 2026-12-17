import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, userEvent, within } from "storybook/test";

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
  /** Signs in a `platform:admin` who is not the registrant. */
  isPlatformAdmin?: boolean;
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

const platformAdminSession: BrowserSession = {
  ...registrantSession,
  roles: ["platform:admin"],
  user: { name: "Grace Hopper", preferredUsername: "ghopper" },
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
    findVerifiedRepositoryRegistration: pending,
    listRepositoryRegistrations: pending,
    recordRepositoryDeleteRequested: () => undefined,
    registerRepository: pending,
    requestRepositoryVerification: () =>
      scenario.verify === "rate-limited"
        ? Promise.reject(
            new RepositoryRegistrationOperationError("rate-limited", {
              retryAfterSeconds: 42,
              statusCode: 429,
            }),
          )
        : Promise.resolve({
            verificationRequestedAt:
              scenario.repository?.verificationRequestedAt ??
              "2026-12-01T09:40:00.123456Z",
          }),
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
    client.setQueryData(
      sessionQueryKey,
      scenario.isPlatformAdmin ? platformAdminSession : registrantSession,
    );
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

export const AddTheFileManually: Story = {
  args: { repository: base },
  name: "Add the file manually",
  play: async ({ canvasElement }) => {
    // Expands the manual alternative, which holds the file content
    // (WEB-REPO-06.06).
    const canvas = within(canvasElement);
    const toggle = await canvas.findByRole("button", {
      name: "Add the file manually",
    });
    await userEvent.click(toggle);
    await expect(toggle.getAttribute("aria-expanded")).toBe("true");
    await expect(
      canvas.getByRole("button", { name: "Copy the file content" }),
    ).toBeVisible();
  },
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
  // Only a platform admin sees a registration that the admin neither
  // registered nor owns; the API sends no challenge (WEB-REPO-06.04).
  args: {
    isPlatformAdmin: true,
    repository: { ...base, challenge: undefined, registrant: "alovelace" },
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText(
        "Only the registrant and the owners see the file content of this registration.",
      ),
    ).toBeVisible();
    await expect(
      canvas.getByRole("button", { name: "Verify now" }),
    ).toBeVisible();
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

/** A registration that the control plane has not reported on yet. */
function notCheckedRepository(): RepositoryRegistration {
  const repository: RepositoryRegistration = { ...base, lastCheckReason: "" };
  delete repository.lastCheckedAt;
  return repository;
}

export const NotCheckedYet: Story = {
  args: { repository: notCheckedRepository() },
  name: "Not checked yet",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const notChecked = await canvas.findAllByText(
      "HyperShell hasn't checked the repository yet.",
    );
    await expect(notChecked[0]).toBeVisible();
  },
};

export const LastCheckFailed: Story = {
  // A failed check keeps the state and the reason of the last check that read
  // the repository (WEB-REPO-05).
  args: {
    repository: {
      ...base,
      lastCheckedAt: "2026-12-01T10:15:00Z",
      lastCheckMessage:
        "HyperShell could not read the default branch commit: the forge answered with a server error.",
      lastCheckReason: "ForgeUnavailable",
    },
  },
  name: "Last check failed",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText(
        "HyperShell couldn't read the repository from the forge.",
      ),
    ).toBeVisible();
  },
};

export const ForgeCredentialRejected: Story = {
  args: {
    repository: {
      ...base,
      lastCheckedAt: "2026-12-01T10:15:00Z",
      lastCheckMessage:
        "The forge rejected the credential that HyperShell uses to read this repository.",
      lastCheckReason: "ForgeCredentialRejected",
    },
  },
  name: "Forge credential rejected",
};

export const RequestNotAnsweredYet: Story = {
  // The request is accepted and the registration never answers it. The
  // success message shows while the page refetches; when the one-minute
  // refetch limit passes, the page says that HyperShell has not answered the
  // request yet (WEB-REPO-07.06).
  args: {
    repository: {
      ...base,
      verificationRequestAnsweredAt: "2026-12-01T09:31:12Z",
    },
    verify: "accepted",
  },
  name: "Request not answered yet",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(
      await canvas.findByRole("button", { name: "Verify now" }),
    );
    await expect(
      await canvas.findByText(
        "Verification requested. The result appears on this page within seconds.",
      ),
    ).toBeVisible();
  },
};

export const Loading: Story = {
  args: {},
};

export const NotFound: Story = {
  args: { notFound: true },
  name: "Not found",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText(
        "The registration doesn't exist, was deleted, or isn't visible to you. Only its registrant, its owners, and platform administrators see a registration.",
      ),
    ).toBeVisible();
    await expect(
      canvas.getByRole("link", { name: "Go to repositories" }),
    ).toBeVisible();
  },
};

/*
 * The Import section (WEB-REPO-17). The import status is API data, so the
 * stories set it on a verified registration that may import, unless the story
 * says otherwise.
 */

const verified = verifiedRepositoryRegistration;

const ownerRefusal =
  'PlatformServiceAccount/ci-bot: invalid_owner: spec.owners entry "ghost" is not a user in the realm directory';

/** A `<detail>` of 300 characters with a run of 120 with no space. */
const longDetail = [
  "spec.federatedCredentials[0].subject names the repository ",
  "0123456789".repeat(12),
  " that is not the repository of this registration, so HyperShell does not import the credential at the current import pass.",
].join("");

/** A registration whose response has no `import_allowed`. */
function importUnknownRepository(importStatus: string): RepositoryRegistration {
  const repository: RepositoryRegistration = { ...verified, importStatus };
  delete repository.importAllowed;
  return repository;
}

export const ImportNoProblems: Story = {
  args: { repository: { ...verified, importAllowed: true, importStatus: "" } },
  name: "Import no problems",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText("No import problem is reported."),
    ).toBeVisible();
  },
};

export const ImportNotAllowed: Story = {
  args: {
    repository: {
      ...base,
      importAllowed: false,
      importStatus:
        "PlatformServiceAccount/ci-bot: repository_not_verified: the registration acme/app is not Verified",
    },
  },
  name: "Import not allowed",
};

export const ImportRefusal: Story = {
  args: {
    repository: {
      ...verified,
      importAllowed: true,
      importStatus: ownerRefusal,
    },
  },
  name: "Import refusal",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("heading", {
        level: 3,
        name: /ci-bot: Invalid owner$/u,
      }),
    ).toBeVisible();
  },
};

export const ImportSeveralProblems: Story = {
  args: {
    repository: {
      ...verified,
      importAllowed: true,
      importStatus: [
        "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)",
        ownerRefusal,
        "PlatformServiceAccount/release-bot: name_taken: an account with this name exists that this registration did not import",
      ].join("\n"),
    },
  },
  name: "Import several problems",
};

export const ImportError: Story = {
  args: {
    repository: {
      ...verified,
      importAllowed: true,
      importStatus:
        'Repository: import_error: fetch failed at 4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39: no files found under import path ".hypershell" in acme/app@[redacted]',
    },
  },
  name: "Import error",
};

export const ImportUnknownLine: Story = {
  args: {
    repository: {
      ...verified,
      importAllowed: true,
      importStatus: [
        "PlatformServiceAccount/ci-bot: quota_exceeded: too many accounts",
        "import paused by an operator <b>now</b>",
      ].join("\n"),
    },
  },
  name: "Import unknown line",
};

export const ImportLongDetail: Story = {
  args: {
    repository: {
      ...verified,
      importAllowed: true,
      importStatus: `PlatformServiceAccount/ci-bot: foreign_repository: ${longDetail}`,
    },
  },
  name: "Import long detail",
};

export const ImportLongDetailNarrow: Story = {
  // The detail wraps inside the alert at 320 CSS pixels (WEB-REPO-17.07).
  args: ImportLongDetail.args,
  decorators: [
    (StoryComponent) => (
      <div style={{ inlineSize: "320px" }}>
        <StoryComponent />
      </div>
    ),
  ],
  name: "Import long detail at 320 pixels",
};

export const ImportUnknown: Story = {
  args: { repository: importUnknownRepository("") },
  name: "Import unknown",
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText(
        "The console cannot tell whether this registration imports.",
      ),
    ).toBeVisible();
  },
};
