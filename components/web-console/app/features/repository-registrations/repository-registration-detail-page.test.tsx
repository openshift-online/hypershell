import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  RepositoryRegistrationOperationError,
  type RepositoryRegistration,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import { RepositoryRegistrationDetailPage } from "./repository-registration-detail-page";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

const { session } = vi.hoisted(() => ({
  session: {
    authEnabled: true,
    authenticated: true,
    roles: ["gateway:creator"] as string[],
    user: { preferredUsername: "user-a" },
  },
}));

vi.mock("../../composition/repository-registration-composition", () => ({
  repositoryRegistrationOperations: {},
}));
vi.mock("../shell/use-session", () => ({
  useSession: () => ({ data: session, isPending: false }),
}));

function registration(
  overrides: Partial<RepositoryRegistration> = {},
): RepositoryRegistration {
  return {
    challenge: "hsrc_abc",
    challengeId: "hsreg-r1",
    createdAt: "2026-12-01T00:00:00Z",
    enforceWouldBlock: ["repository_not_verified"],
    forgeDefaultBranch: "main",
    forgeFullName: "acme/app",
    forgeOwnerId: "42",
    forgeRepositoryId: "123456789",
    id: "r1",
    importAllowed: false,
    importSource: "none",
    instanceUrl: "https://api.hyp0.infra.hypershell.app",
    name: "app",
    owners: [],
    pendingExpiresAt: "2026-12-25T06:00:00Z",
    provider: "github",
    registrant: "user-a",
    url: "https://github.com/acme/app",
    verificationMode: "enforce",
    verificationReason: "AwaitingProof",
    verificationState: "Pending",
    verifiedCommitSha: "",
    ...overrides,
  };
}

const operations = {
  getRepositoryRegistration: vi.fn<
    RepositoryRegistrationOperations["getRepositoryRegistration"]
  >(),
  listRepositoryRegistrations: vi.fn<
    RepositoryRegistrationOperations["listRepositoryRegistrations"]
  >(),
  requestRepositoryVerification: vi.fn<
    RepositoryRegistrationOperations["requestRepositoryVerification"]
  >(),
};

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: (
          <RepositoryRegistrationDetailPage
            collectionHref="/repositories"
            gatewaysHref="/gateways"
            repositoryId="r1"
          />
        ),
        path: "/repositories/:repositoryId",
      },
      { element: <h1>Collection</h1>, path: "/repositories" },
    ],
    { initialEntries: ["/repositories/r1"] },
  );
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext.Provider value={operations}>
          <RouterProvider router={router} />
        </RepositoryRegistrationOperationsContext.Provider>
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { queryClient };
}

beforeEach(() => {
  vi.clearAllMocks();
  session.authEnabled = true;
  session.roles = ["gateway:creator"];
  session.user = { preferredUsername: "user-a" };
  operations.getRepositoryRegistration.mockResolvedValue(registration());
  operations.requestRepositoryVerification.mockResolvedValue(undefined);
});

describe("RepositoryRegistrationDetailPage", () => {
  // Verifies: WEB-REPO-06, WEB-REPO-10
  it("shows the Add the file steps with new-tab links", async () => {
    renderPage();
    expect(
      await screen.findByRole("heading", { level: 1, name: "app" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Copy the file content" }),
    ).toBeInTheDocument();
    const link = screen.getByRole("link", {
      name: "Create the file on GitHub (opens in a new tab)",
    });
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(link.getAttribute("href")).toMatch(
      /^https:\/\/github\.com\/acme\/app\/new\/main\?filename=/u,
    );
    expect(screen.getByRole("button", { name: "Verify now" })).toBeEnabled();
    expect(
      screen.getByText("This registration is not Verified"),
    ).toBeInTheDocument();
  });

  // Verifies: WEB-REPO-06
  it("renders the pull request title and author as text", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        pullRequest: {
          author: "user-a",
          number: 7,
          title: "<b>Register</b> [link](https://evil.example)",
          url: "https://github.com/acme/app/pull/7",
        },
      }),
    );
    renderPage();
    expect(
      await screen.findByText("<b>Register</b> [link](https://evil.example)"),
    ).toBeInTheDocument();
    expect(document.querySelector("b")).toBeNull();
    expect(
      screen.queryByRole("link", { name: /evil/u }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /Open pull request 7/u }),
    ).toHaveAttribute("href", "https://github.com/acme/app/pull/7");
  });

  // Verifies: WEB-REPO-06
  it("says verification is not enforced in the mode observe", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ verificationMode: "observe" }),
    );
    renderPage();
    expect(
      await screen.findByText("Verification is not enforced on this instance."),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "the import of this registration and the CI trusts that use it, because it is not Verified",
      ),
    ).toBeInTheDocument();
  });

  // Verifies: WEB-REPO-06
  it("shows only the Closed alert for a superseded registration", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        verificationReason: "RepositoryAlreadyVerified",
        verificationState: "Superseded",
      }),
    );
    renderPage();
    expect(
      await screen.findByText("This registration was superseded"),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Verify now" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Copy the file content" }),
    ).not.toBeInTheDocument();
  });

  // Verifies: WEB-REPO-06
  it("hides an entry that needs a username in no-auth mode", async () => {
    session.authEnabled = false;
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ registrant: "" }),
    );
    renderPage();
    expect(
      await screen.findByText(
        "Only the registrant and the owners see the file content of this registration.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Verify now" })).toBeEnabled();
  });

  // Verifies: WEB-REPO-07, WEB-REPO-08
  it("waits for Retry-After after a 429", async () => {
    operations.requestRepositoryVerification.mockRejectedValue(
      new RepositoryRegistrationOperationError("rate-limited", {
        retryAfterSeconds: 17,
        statusCode: 429,
      }),
    );
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Verify now" }),
    );
    const button = await screen.findByRole("button", { name: "Verify now" });
    await waitFor(() => {
      expect(button).toHaveAttribute("aria-disabled", "true");
    });
    expect(
      screen.getAllByText(/Next check possible in 1[67] s/u).length,
    ).toBeGreaterThan(0);
    expect(operations.requestRepositoryVerification).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-REPO-07
  it("confirms an accepted request", async () => {
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Verify now" }),
    );
    expect(
      await screen.findByText(/Verification requested/u),
    ).toBeInTheDocument();
    expect(operations.requestRepositoryVerification).toHaveBeenCalledWith(
      "r1",
      expect.anything(),
    );
  });

  // Verifies: WEB-REPO-04
  it("never shows a blank detail value", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        forgeDefaultBranch: "",
        forgeFullName: "",
        forgeRepositoryId: "",
        registrant: "",
      }),
    );
    renderPage();
    const details = await screen.findByRole("heading", { name: "Details" });
    const list = details.closest("section") ?? document.body;
    for (const value of within(list as HTMLElement).queryAllByRole(
      "definition",
    )) {
      expect(value.textContent?.trim()).not.toBe("");
    }
    expect(
      screen.getByText("Unknown. HyperShell has not read the repository yet."),
    ).toBeInTheDocument();
  });

  // Verifies: WEB-REPO-04
  it("shows the not found state", async () => {
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("not-found", {
        statusCode: 404,
      }),
    );
    renderPage();
    expect(
      await screen.findByRole("heading", { name: "Registration not found" }),
    ).toBeInTheDocument();
  });

  it("shows the access-denied state on 403", async () => {
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("denied", { statusCode: 403 }),
    );
    renderPage();
    expect(
      await screen.findByRole("heading", {
        name: "You do not have access to repository registrations",
      }),
    ).toBeInTheDocument();
  });
});
