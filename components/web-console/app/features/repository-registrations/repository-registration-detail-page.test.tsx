import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { createMemoryRouter, RouterProvider, useLocation } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  RepositoryRegistrationOperationError,
  type RepositoryRegistration,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import { noImportedResources } from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationDetailPage } from "./repository-registration-detail-page";
import { repositoryToastFromNavigationState } from "./repository-registration-toasts";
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

type Op<K extends keyof RepositoryRegistrationOperations> =
  RepositoryRegistrationOperations[K];

const operations = {
  deleteRepositoryRegistration: vi.fn<Op<"deleteRepositoryRegistration">>(),
  getRepositoryRegistration: vi.fn<Op<"getRepositoryRegistration">>(),
  listRepositoryRegistrations: vi.fn<Op<"listRepositoryRegistrations">>(),
  recordRepositoryDeleteRequested:
    vi.fn<Op<"recordRepositoryDeleteRequested">>(),
  requestRepositoryVerification: vi.fn<Op<"requestRepositoryVerification">>(),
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
      { element: <CollectionStub />, path: "/repositories" },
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
  return { queryClient, router };
}

afterEach(() => {
  vi.useRealTimers();
});

beforeEach(() => {
  vi.clearAllMocks();
  session.authEnabled = true;
  session.roles = ["gateway:creator"];
  session.user = { preferredUsername: "user-a" };
  operations.getRepositoryRegistration.mockResolvedValue(registration());
  operations.requestRepositoryVerification.mockResolvedValue(undefined);
});

const collectionHeading = "Collection";

/** The collection route, which shows a toast handed over in state. */
function CollectionStub() {
  const location = useLocation();
  const toast = repositoryToastFromNavigationState(location.state);
  return (
    <>
      <h1>{collectionHeading}</h1>
      {toast === undefined ? null : <p>{toast.title}</p>}
    </>
  );
}

/** Enabled and focusable: neither `disabled` nor `aria-disabled`. */
function isEnabled(button: HTMLElement): boolean {
  return (
    !button.hasAttribute("disabled") &&
    button.getAttribute("aria-disabled") !== "true"
  );
}

function isVerifyNowEnabled(): boolean {
  return isEnabled(screen.getByRole("button", { name: "Verify now" }));
}

describe("RepositoryRegistrationDetailPage", () => {
  // Verifies: WEB-REPO-06, WEB-REPO-10
  it("shows the Add the file steps with new-tab links", async () => {
    renderPage();
    expect(
      await screen.findByRole("heading", { level: 1, name: "app" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Copy the file content" }),
    ).toBeTruthy();
    const link = screen.getByRole("link", {
      name: "Create the file on GitHub (opens in a new tab)",
    });
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(link.getAttribute("href")).toMatch(
      /^https:\/\/github\.com\/acme\/app\/new\/main\?filename=/u,
    );
    expect(isVerifyNowEnabled()).toBe(true);
    expect(screen.getByText("This registration is not Verified")).toBeTruthy();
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
    ).toBeTruthy();
    expect(document.querySelector("b")).toBeNull();
    expect(screen.queryByRole("link", { name: /evil/u })).toBeNull();
    const pullRequestLink = screen.getByRole("link", {
      name: "https://github.com/acme/app/pull/7 (opens in a new tab)",
    });
    expect(pullRequestLink.getAttribute("href")).toBe(
      "https://github.com/acme/app/pull/7",
    );
  });

  // Verifies: WEB-REPO-06
  it("says verification is not enforced in the mode observe", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ verificationMode: "observe" }),
    );
    renderPage();
    expect(
      await screen.findByText("Verification is not enforced on this instance."),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "the import of this registration and the CI trusts that use it, because it is not Verified",
      ),
    ).toBeTruthy();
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
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Copy the file content" }),
    ).toBeNull();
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
    ).toBeTruthy();
    expect(isVerifyNowEnabled()).toBe(true);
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
      expect(button.getAttribute("aria-disabled")).toBe("true");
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
    expect(await screen.findByText(/Verification requested/u)).toBeTruthy();
    expect(operations.requestRepositoryVerification).toHaveBeenCalledTimes(1);
    const calls = operations.requestRepositoryVerification.mock.calls;
    expect(calls[0]?.[0]).toBe("r1");
  });

  // Verifies: WEB-REPO-04, WEB-REPO-04.01
  it("never shows a blank detail value", async () => {
    // Only a platform admin sees a registration that has no registrant and
    // no owners (PLAT-DATA-41).
    session.roles = ["platform:admin"];
    session.user = { preferredUsername: "admin-a" };
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        challenge: undefined,
        forgeDefaultBranch: "",
        forgeFullName: "",
        forgeOwnerId: "",
        forgeRepositoryId: "",
        owners: [],
        registrant: "",
      }),
    );
    renderPage();
    const details = await screen.findByRole("heading", { name: "Details" });
    const list = details.closest("section") ?? document.body;
    for (const value of within(list).queryAllByRole("definition")) {
      expect(value.textContent.trim()).not.toBe("");
    }
    expect(
      within(list).getByText("None (created before verification)"),
    ).toBeTruthy();
    expect(
      within(list).getByText(
        "The owners come from the registration file once it verifies.",
      ),
    ).toBeTruthy();
    expect(
      screen.getByText("Unknown. HyperShell has not read the repository yet."),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-04, WEB-REPO-10
  it("names the repository link by its visible URL", async () => {
    renderPage();
    const link = await screen.findByRole("link", {
      name: "https://github.com/acme/app (opens in a new tab)",
    });
    expect(link.textContent).toContain("https://github.com/acme/app");
    expect(link.getAttribute("href")).toBe("https://github.com/acme/app");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
  });

  // Verifies: WEB-REPO-04, WEB-REPO-04.02, WEB-REPO-07.03
  it.each([
    ["an ID that names no registration", "user-a"],
    ["a registration of another user", "user-b"],
  ])("shows the same not found state for %s", async (_case, username) => {
    session.user = { preferredUsername: username };
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("not-found", {
        statusCode: 404,
      }),
    );
    renderPage();
    expect(
      await screen.findByRole("heading", { name: "Registration not found" }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "The registration doesn't exist, was deleted, or isn't visible to you. Only its registrant, its owners, and platform administrators see a registration.",
      ),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("link", { name: "Go to repositories" })
        .getAttribute("href"),
    ).toBe("/repositories");
    expect(screen.queryByRole("heading", { name: "Details" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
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
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-04
  it("shows the loading state with a named spinner", async () => {
    operations.getRepositoryRegistration.mockReturnValue(
      new Promise<never>(() => undefined),
    );
    renderPage();
    expect(
      await screen.findByRole("progressbar", { name: "Loading registration" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-04, WEB-REPO-08
  it("keeps the header on a load error and retries on request", async () => {
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        statusCode: 502,
      }),
    );
    renderPage();
    expect(
      await screen.findByText(
        "The registration could not be loaded",
        {},
        { timeout: 4_000 },
      ),
    ).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1, name: "r1" })).toBeTruthy();
    operations.getRepositoryRegistration.mockResolvedValue(registration());
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(
      await screen.findByRole("heading", { level: 1, name: "app" }),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-05
  it("shows an unknown state and reason as raw text", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        verificationReason: "SomethingNew",
        verificationState: "Paused",
      }),
    );
    renderPage();
    await screen.findByRole("heading", { level: 1, name: "app" });
    expect(screen.getAllByText("Paused").length).toBeGreaterThan(0);
    expect(screen.getByText("SomethingNew")).toBeTruthy();
    expect(
      screen.getByText("The console does not know this reason."),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
  });

  // Verifies: WEB-REPO-06
  it("shows the Change the file entry and edit link", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        verificationReason: "InvalidRegistrationFile",
        verificationState: "Unverified",
      }),
    );
    renderPage();
    expect(await screen.findByText("Invalid file")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Copy the entry" })).toBeTruthy();
    const editLink = screen.getByRole("link", {
      name: "Edit the file on GitHub (opens in a new tab)",
    });
    expect(editLink.getAttribute("href")).toBe(
      "https://github.com/acme/app/edit/main/.hypershell/registration.yaml",
    );
    const example = screen.getByRole("button", {
      name: "Example of a valid file",
    });
    expect(example.getAttribute("aria-expanded")).toBe("false");
    expect(isVerifyNowEnabled()).toBe(true);
  });

  // Verifies: WEB-REPO-06, WEB-REPO-07
  it("shows the next step of a repository problem with Verify now", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        verificationReason: "RepositoryNotPublic",
        verificationState: "Unverified",
      }),
    );
    renderPage();
    expect(
      await screen.findByText(
        "Only a public repository can verify. Make the repository public, then request a verification.",
      ),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Copy/u })).toBeNull();
    expect(screen.queryByRole("link", { name: /on GitHub/u })).toBeNull();
    expect(isVerifyNowEnabled()).toBe(true);
  });

  // Verifies: WEB-REPO-06, WEB-REPO-07
  it("offers no Verify now when verification is disabled", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ instanceUrl: "" }),
    );
    renderPage();
    expect(
      await screen.findByText("Verification is disabled on this instance."),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
  });

  // Verifies: WEB-REPO-06
  it("shows the owners and the verified commit of a Verified registration", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        enforceWouldBlock: [],
        owners: ["user-a", "user-c"],
        verificationReason: "Verified",
        verificationState: "Verified",
        verifiedAt: "2026-12-02T10:00:00Z",
        verifiedCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
      }),
    );
    renderPage();
    expect(
      await screen.findByText("The repository verified this registration."),
    ).toBeTruthy();
    expect(screen.getByText("Owners: user-a and user-c")).toBeTruthy();
    expect(screen.getByText("Verified commit: 4f2c9e1b7a3d")).toBeTruthy();
    expect(screen.queryByText("This registration is not Verified")).toBeNull();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
  });

  // Verifies: WEB-REPO-06, WEB-REPO-07
  // The API returns 404 to such a user (WEB-REPO-04.02); this guards the
  // console if a representation without `challenge` still reaches the user.
  it("shows no file and no Verify now to another user", async () => {
    session.user = { preferredUsername: "user-b" };
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ challenge: undefined }),
    );
    renderPage();
    expect(
      await screen.findByText(
        "Only the registrant and the owners see the file content of this registration.",
      ),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Copy/u })).toBeNull();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
  });

  // Verifies: WEB-REPO-06, WEB-REPO-06.04, WEB-REPO-07, WEB-REPO-07.03
  it("offers Verify now and no file to a platform admin who is not the registrant", async () => {
    session.roles = ["platform:admin"];
    session.user = { preferredUsername: "admin-a" };
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ challenge: undefined }),
    );
    renderPage();
    const button = await screen.findByRole("button", { name: "Verify now" });
    expect(isEnabled(button)).toBe(true);
    expect(
      screen.getByText(
        "Only the registrant and the owners see the file content of this registration.",
      ),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Copy/u })).toBeNull();
    const githubLinks = screen
      .getAllByRole("link")
      .map((link) => link.getAttribute("href") ?? "")
      .filter((href) => href.startsWith("https://github.com/"));
    expect(githubLinks).toEqual(["https://github.com/acme/app"]);
  });

  // Verifies: WEB-REPO-07, WEB-REPO-07.04
  it.each([
    [
      "conflicted",
      409,
      "repository_registration_closed",
      "This registration can no longer verify.",
    ],
    [
      "unavailable",
      503,
      "repository_verification_unavailable",
      "Verification is disabled on this instance.",
    ],
    [
      "denied",
      403,
      "forbidden",
      "Only the registrant, an owner, or a platform admin can request a verification.",
    ],
    [
      "unknown",
      500,
      "internal_error",
      "The verification request failed. Try again.",
    ],
    // A 503 or 409 with any other code is a plain failure, for example a BFF
    // session store outage or a router during a restart.
    [
      "unavailable",
      503,
      "session_store_unavailable",
      "The verification request failed. Try again.",
    ],
    [
      "unavailable",
      503,
      undefined,
      "The verification request failed. Try again.",
    ],
    [
      "conflicted",
      409,
      "conflict",
      "The verification request failed. Try again.",
    ],
  ] as const)(
    "shows the %s message after a %i with code %s",
    async (kind, statusCode, code, text) => {
      operations.requestRepositoryVerification.mockRejectedValue(
        new RepositoryRegistrationOperationError(kind, {
          ...(code === undefined ? {} : { code }),
          statusCode,
        }),
      );
      renderPage();
      await userEvent.click(
        await screen.findByRole("button", { name: "Verify now" }),
      );
      expect(await screen.findByText(text)).toBeTruthy();
      expect(isVerifyNowEnabled()).toBe(true);
      expect(operations.requestRepositoryVerification).toHaveBeenCalledTimes(1);
    },
  );

  // Verifies: WEB-REPO-07
  it("counts down and announces when Verify now is available again", async () => {
    vi.useFakeTimers({
      shouldAdvanceTime: true,
      toFake: ["Date", "setInterval", "clearInterval"],
    });
    operations.requestRepositoryVerification.mockRejectedValue(
      new RepositoryRegistrationOperationError("rate-limited", {
        retryAfterSeconds: 2,
        statusCode: 429,
      }),
    );
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Verify now" }),
    );
    expect(
      await screen.findByText(/^Next check possible in [12] seconds?$/u),
    ).toBeTruthy();
    expect(screen.getByRole("status").textContent).toBe(
      "The next check is possible in 2 seconds.",
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2_000);
    });
    await waitFor(() => {
      expect(isVerifyNowEnabled()).toBe(true);
    });
    expect(screen.getByRole("status").textContent).toBe(
      "You can request a verification again.",
    );
  });

  // Verifies: WEB-REPO-07, WEB-REPO-08
  it("refetches every 5 seconds after a request until the state changes", async () => {
    vi.useFakeTimers({
      shouldAdvanceTime: true,
      toFake: ["Date", "setInterval", "clearInterval"],
    });
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Verify now" }),
    );
    expect(await screen.findByText(/Verification requested/u)).toBeTruthy();
    await waitFor(() => {
      expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(2);
    });
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        verificationReason: "Verified",
        verificationState: "Verified",
        verifiedCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
      }),
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5_000);
    });
    expect(
      await screen.findByText("The repository verified this registration."),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
    const calls = operations.getRepositoryRegistration.mock.calls.length;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });
    expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(calls);
  });
});

describe("RepositoryRegistrationDetailPage delete entry points", () => {
  // Verifies: WEB-REPO-14.01, WEB-REPO-14.03
  it("shows the delete button to the registrant of an unowned registration", async () => {
    renderPage();
    expect(await screen.findByRole("button", { name: "Delete" })).toBeTruthy();
  });

  // Verifies: WEB-REPO-14.03, WEB-REPO-14.04
  it("hides the delete button from a user who may not delete", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ owners: ["maint-1"] }),
    );
    renderPage();
    expect(
      await screen.findByRole("heading", { level: 1, name: "app" }),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  });

  // Verifies: WEB-REPO-14.02
  it("shows the delete button to a platform admin who is not an owner", async () => {
    session.roles = ["platform:admin"];
    session.user = { preferredUsername: "user-p" };
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ owners: ["maint-1"] }),
    );
    renderPage();
    expect(await screen.findByRole("button", { name: "Delete" })).toBeTruthy();
  });

  // Verifies: WEB-REPO-14.05
  it("offers the delete action in the RepositoryNotFound next step", async () => {
    session.user = { preferredUsername: "maint-1" };
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        owners: ["maint-1"],
        verificationReason: "RepositoryNotFound",
        verificationState: "Unverified",
      }),
    );
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Delete this registration" }),
    );
    expect(
      await screen.findByRole("dialog", {
        name: /Permanently delete registration app\?/u,
      }),
    ).toBeTruthy();
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledWith(
      "guidance",
      expect.any(String),
    );
  });

  // Verifies: WEB-REPO-14.05
  it("shows the RepositoryNotFound next step as text to another user", async () => {
    session.user = { preferredUsername: "user-b" };
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        owners: ["maint-1"],
        verificationReason: "RepositoryNotFound",
        verificationState: "Unverified",
      }),
    );
    renderPage();
    expect(
      await screen.findByText(/Delete this registration, and register/u),
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Delete this registration" }),
    ).toBeNull();
  });

  // Verifies: WEB-REPO-08, WEB-REPO-10, WEB-REPO-16.01, WEB-REPO-16.02
  it("moves to the collection page with the toast after a delete", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ importedResources: noImportedResources }),
    );
    operations.deleteRepositoryRegistration.mockResolvedValue(undefined);
    const { queryClient, router } = renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );
    const dialog = await screen.findByRole("dialog");
    await within(dialog).findByText(/removes only the registration/u);
    const readsBeforeDelete =
      operations.getRepositoryRegistration.mock.calls.length;
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Delete" }),
    );

    expect(
      await screen.findByRole("heading", { level: 1, name: collectionHeading }),
    ).toBeTruthy();
    expect(screen.getByText("Registration app deleted")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    await waitFor(() => {
      expect(
        queryClient.getQueryState(["repository-registrations", "detail", "r1"]),
      ).toBeUndefined();
    });
    expect(router.state.location.pathname).toBe("/repositories");
    // The deleted registration is not read again (WEB-REPO-08).
    expect(operations.getRepositoryRegistration.mock.calls.length).toBe(
      readsBeforeDelete,
    );
  });

  // Verifies: WEB-REPO-16
  it("keeps the modal through a 404 refetch after 403 and shows already deleted", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ importedResources: noImportedResources }),
    );
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("denied", { statusCode: 403 }),
    );
    const { router } = renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );
    const dialog = await screen.findByRole("dialog");
    await within(dialog).findByText(/removes only the registration/u);
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("not-found", {
        statusCode: 404,
      }),
    );
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Delete" }),
    );

    expect(
      await screen.findByRole("heading", { level: 1, name: collectionHeading }),
    ).toBeTruthy();
    expect(
      screen.getByText("Registration app was already deleted"),
    ).toBeTruthy();
    expect(router.state.location.pathname).toBe("/repositories");
    expect(screen.queryByText(/doesn't exist, was deleted/u)).toBeNull();
  });
});
