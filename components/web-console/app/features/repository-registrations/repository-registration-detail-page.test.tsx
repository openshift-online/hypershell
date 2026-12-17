import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import {
  createMemoryRouter,
  RouterProvider,
  useLocation,
  useParams,
} from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  RepositoryRegistrationOperationError,
  type RepositoryRegistration,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import { noImportedResources } from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationDetailPage } from "./repository-registration-detail-page";
import { repositoryRegistrationQueryKeys } from "./repository-registration-query-keys";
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
    importPath: "",
    importSource: "none",
    importStatus: "",
    instanceUrl: "https://api.hyp0.infra.hypershell.app",
    lastCheckedAt: "2026-12-01T00:00:05Z",
    lastCheckMessage: "",
    lastCheckReason: "Observed",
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
  findVerifiedRepositoryRegistration:
    vi.fn<Op<"findVerifiedRepositoryRegistration">>(),
  getRepositoryRegistration: vi.fn<Op<"getRepositoryRegistration">>(),
  listRepositoryRegistrations: vi.fn<Op<"listRepositoryRegistrations">>(),
  recordRepositoryDeleteRequested:
    vi.fn<Op<"recordRepositoryDeleteRequested">>(),
  registerRepository: vi.fn<Op<"registerRepository">>(),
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
    <IntlProvider locale="en" messages={englishMessages} timeZone="UTC">
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext.Provider value={operations}>
          <RouterProvider router={router} />
        </RepositoryRegistrationOperationsContext.Provider>
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { queryClient, router };
}

/** The detail page that takes its ID from the route, as the app route does. */
function RoutedDetailPage() {
  const { repositoryId = "" } = useParams();
  return (
    <RepositoryRegistrationDetailPage
      collectionHref="/repositories"
      gatewaysHref="/gateways"
      repositoryId={repositoryId}
    />
  );
}

function renderRoutedPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [{ element: <RoutedDetailPage />, path: "/repositories/:repositoryId" }],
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

/** The file content of PLAT-DATA-45.01 for `registration()`. */
const fileContent = [
  "apiVersion: hypershell.redhat.io/v1",
  "kind: RepositoryRegistration",
  "spec:",
  "  registrations:",
  '    - instance: "https://api.hyp0.infra.hypershell.app"',
  "      repository_id: 123456789",
  '      challenge: "hsrc_abc"',
  '      owners: ["user-a"]',
  "",
].join("\n");

const ownersNote =
  "The users that the entry lists become the owners of this registration. Before you commit it, you can change the list to 1 to 20 HyperShell usernames.";

function newFileLink(): HTMLElement {
  return screen.getByRole("link", {
    name: "Create the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
  });
}

/** The two Add the file steps, in order. */
function guidanceSteps(): [HTMLElement, HTMLElement] {
  const steps = newFileLink().closest("ol");
  if (steps === null) {
    throw new Error("the guidance steps are not an ordered list");
  }
  const items = within(steps).getAllByRole("listitem");
  expect(items).toHaveLength(2);
  return items as [HTMLElement, HTMLElement];
}

/**
 * The first node of a list item below inline wrappers such as the text span
 * of PatternFly `ListItem`. A block or flex container here would put the list
 * marker on an empty line (WEB-REPO-06, "Steps").
 */
function firstStepNode(item: HTMLElement): ChildNode | null {
  let node = item.firstChild;
  while (node instanceof HTMLSpanElement) {
    node = node.firstChild;
  }
  return node;
}

function manualToggle(): HTMLElement {
  return screen.getByRole("button", { name: "Add the file manually" });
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
  operations.requestRepositoryVerification.mockResolvedValue({
    verificationRequestedAt: requestedAt,
  });
});

const collectionHeading = "Collection";
/** The `verification_requested_at` of the `202` response. */
const requestedAt = "2026-12-11T20:53:27Z";
const notAnswered =
  "HyperShell hasn't answered the verification request yet. This page shows the result when it arrives.";
const stateSource =
  /The state and the reason on this page come from the last check that read the repository\./u;

/** A registration whose last check could not read the forge. */
function failedCheck(
  overrides: Partial<RepositoryRegistration> = {},
): RepositoryRegistration {
  return registration({
    lastCheckMessage:
      "Reading the default branch failed: the forge returned a server error.",
    lastCheckReason: "ForgeUnavailable",
    lastCheckedAt: "2026-12-11T20:53:29Z",
    verificationReason: "RegistrationFileMissing",
    ...overrides,
  });
}

/** Advances fake time in steps, so that each refetch can settle. */
async function advance(milliseconds: number) {
  for (let elapsed = 0; elapsed < milliseconds; elapsed += 1_000) {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_000);
    });
  }
}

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
  // Verifies: WEB-REPO-06, WEB-REPO-06.01, WEB-REPO-10, WEB-REPO-11
  it("shows the Add the file steps with the new-file link first", async () => {
    renderPage();
    expect(
      await screen.findByRole("heading", { level: 1, name: "app" }),
    ).toBeTruthy();
    const link = newFileLink();
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(link.getAttribute("href")).toMatch(
      /^https:\/\/github\.com\/acme\/app\/new\/main\?filename=/u,
    );
    expect(link.classList.contains("pf-m-primary")).toBe(true);

    const items = guidanceSteps();
    // Each step starts with its title as text, so that the list marker aligns
    // with the first line of the step (WEB-REPO-06, "Steps").
    const titles = items.map((item) => {
      const first = firstStepNode(item);
      expect(first?.nodeType).toBe(Node.TEXT_NODE);
      return first?.textContent;
    });
    expect(titles).toEqual([
      "Create the registration file on GitHub.",
      "Request a verification.",
    ]);
    const [createStep, verifyStep] = items;
    expect(within(createStep).getByRole("link")).toBe(link);
    expect(
      within(createStep).getByText(
        "GitHub opens a new .hypershell/registration.yaml on the default branch with the file content filled in. Commit the file.",
      ),
    ).toBeTruthy();
    expect(
      within(createStep).getByText(
        "If you cannot push to the repository, GitHub proposes the change as a pull request from your fork. It verifies the registration only when it is merged.",
      ),
    ).toBeTruthy();
    expect(within(createStep).getByText(ownersNote)).toBeTruthy();
    const verifyNow = within(verifyStep).getByRole("button", {
      name: "Verify now",
    });
    expect(isEnabled(verifyNow)).toBe(true);

    // The manual alternative and the existing-file section start collapsed.
    expect(manualToggle().getAttribute("aria-expanded")).toBe("false");
    expect(
      screen.queryByRole("button", { name: "Copy the file content" }),
    ).toBeNull();
    expect(
      screen
        .getByRole("button", {
          name: "The repository already has a registration file",
        })
        .getAttribute("aria-expanded"),
    ).toBe("false");
    expect(screen.getByText("This registration is not Verified")).toBeTruthy();
  });

  // Verifies: WEB-REPO-06.06, WEB-REPO-10, WEB-REPO-10.01, WEB-REPO-11
  it("holds the file content in the manual alternative", async () => {
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("heading", { level: 1, name: "app" });
    manualToggle().focus();
    await user.keyboard("{Enter}");
    expect(manualToggle().getAttribute("aria-expanded")).toBe("true");
    const copy = screen.getByRole("button", { name: "Copy the file content" });
    const section = copy.closest(".pf-v6-c-expandable-section");
    if (!(section instanceof HTMLElement)) {
      throw new Error("the file content is outside the manual alternative");
    }
    expect(within(section).getByText(ownersNote)).toBeTruthy();
    await user.click(copy);
    expect(await navigator.clipboard.readText()).toBe(fileContent);

    // The steps keep their order and the new-file link stays primary.
    const [createStep, verifyStep] = guidanceSteps();
    expect(within(createStep).getByRole("link")).toBe(newFileLink());
    expect(newFileLink().classList.contains("pf-m-primary")).toBe(true);
    expect(
      within(verifyStep).getByRole("button", { name: "Verify now" }),
    ).toBeTruthy();

    // A refetch of the same registration keeps the section expanded.
    await user.click(
      screen.getByRole("button", { name: "Refresh registration app" }),
    );
    await waitFor(() => {
      expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(2);
    });
    expect(manualToggle().getAttribute("aria-expanded")).toBe("true");
  });

  // Verifies: WEB-REPO-06.07, WEB-REPO-11
  it("starts the sections collapsed for another registration", async () => {
    const second = registration({ id: "r2", name: "web" });
    operations.getRepositoryRegistration.mockImplementation((repositoryId) =>
      Promise.resolve(repositoryId === "r2" ? second : registration()),
    );
    const user = userEvent.setup();
    const { queryClient, router } = renderRoutedPage();
    await screen.findByRole("heading", { level: 1, name: "app" });
    await user.click(manualToggle());
    expect(manualToggle().getAttribute("aria-expanded")).toBe("true");

    // R2 is already cached, so the page shows it without a loading state.
    queryClient.setQueryData(
      repositoryRegistrationQueryKeys.detail("r2"),
      second,
    );
    await act(async () => {
      await router.navigate("/repositories/r2");
    });
    expect(
      await screen.findByRole("heading", { level: 1, name: "web" }),
    ).toBeTruthy();
    expect(manualToggle().getAttribute("aria-expanded")).toBe("false");
    expect(
      screen.queryByRole("button", { name: "Copy the file content" }),
    ).toBeNull();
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

  // Verifies: WEB-REPO-04, WEB-I18N-01.01
  it("shows detail times with their time zone", async () => {
    renderPage();
    const details = await screen.findByRole("heading", { name: "Details" });
    const list = details.closest("section") ?? document.body;
    const created = within(list).getByText("Created").closest("div");
    expect(created).not.toBeNull();
    // Intl may separate the time and the day period with a narrow space.
    expect(
      within(created as HTMLElement).getByText(/^Dec 1, 2026, 12:00\sAM UTC$/u),
    ).toBeTruthy();
    const expires = within(list).getByText("Expires").closest("div");
    expect(expires).not.toBeNull();
    expect(
      within(expires as HTMLElement).getByText(/^Dec 25, 2026, 6:00\sAM UTC$/u),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-04, WEB-I18N-01.02
  it("shows Unknown, never the raw value, for an invalid time", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ createdAt: "not-a-date", verifiedAt: "not-a-date" }),
    );
    renderPage();
    const details = await screen.findByRole("heading", { name: "Details" });
    const list = details.closest("section") ?? document.body;
    for (const term of ["Created", "Verified"]) {
      const group = within(list).getByText(term).closest("div");
      expect(group).not.toBeNull();
      expect(within(group as HTMLElement).getByText("Unknown")).toBeTruthy();
    }
    expect(screen.queryByText(/not-a-date/u)).toBeNull();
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
      name: "Edit the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
    });
    expect(editLink.getAttribute("href")).toBe(
      "https://github.com/acme/app/edit/main/.hypershell/registration.yaml",
    );
    expect(editLink.classList.contains("pf-m-secondary")).toBe(true);
    const example = screen.getByRole("button", {
      name: "Example of a valid file",
    });
    expect(example.getAttribute("aria-expanded")).toBe("false");
    expect(isVerifyNowEnabled()).toBe(true);
  });

  // Verifies: WEB-REPO-06.08, PLAT-DATA-45.02
  it("shows the view link before the edit link of Change the file", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        forgeDefaultBranch: "release/2.x",
        verificationReason: "RegistrationEntryMismatch",
        verificationState: "Unverified",
      }),
    );
    renderPage();
    const viewLink = await screen.findByRole("link", {
      name: "View the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
    });
    expect(viewLink.getAttribute("href")).toBe(
      "https://github.com/acme/app/blob/release/2.x/.hypershell/registration.yaml",
    );
    expect(viewLink.getAttribute("target")).toBe("_blank");
    expect(viewLink.getAttribute("rel")).toBe("noopener noreferrer");
    const editLink = screen.getByRole("link", {
      name: "Edit the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
    });
    expect(editLink.getAttribute("href")).toBe(
      "https://github.com/acme/app/edit/release/2.x/.hypershell/registration.yaml",
    );
    expect(
      viewLink.compareDocumentPosition(editLink) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-06.08, PLAT-DATA-45.10
  it("links a Verified registration to the file that verified it", async () => {
    const commit = "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e";
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        enforceWouldBlock: [],
        owners: ["user-a"],
        verificationReason: "Verified",
        verificationState: "Verified",
        verifiedAt: "2026-12-02T10:00:00Z",
        verifiedCommitSha: commit,
      }),
    );
    renderPage();
    expect(
      await screen.findByText(
        /The owners are listed in the registration file/u,
      ),
    ).toBeTruthy();
    expect(screen.getByText(".hypershell/registration.yaml")).toBeTruthy();
    const viewLink = screen.getByRole("link", {
      name: "View the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
    });
    expect(viewLink.getAttribute("href")).toBe(
      `https://github.com/acme/app/blob/${commit}/.hypershell/registration.yaml`,
    );
    const editLink = screen.getByRole("link", {
      name: "Edit the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
    });
    expect(editLink.getAttribute("href")).toBe(
      "https://github.com/acme/app/edit/main/.hypershell/registration.yaml",
    );
  });

  // Verifies: WEB-REPO-06.08, PLAT-DATA-45.10
  it("shows no view link when the registration file is missing", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ verificationReason: "RegistrationFileMissing" }),
    );
    renderPage();
    expect(
      await screen.findByRole("link", {
        name: "Create the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
      }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("link", { name: /View the file on GitHub/u }),
    ).toBeNull();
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
  it("refetches every 5 seconds after a request until it is answered", async () => {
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
    // A change of state alone does not answer the request.
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ verificationReason: "RegistrationFileMissing" }),
    );
    await advance(5_000);
    await waitFor(() => {
      expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(3);
    });
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        lastCheckedAt: "2026-12-11T20:53:29Z",
        verificationReason: "Verified",
        verificationRequestAnsweredAt: "2026-12-11T20:53:29Z",
        verificationState: "Verified",
        verifiedCommitSha: "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
      }),
    );
    await advance(5_000);
    expect(
      await screen.findByText("The repository verified this registration."),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "HyperShell checked the repository. The registration is Verified.",
      ),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Verify now" })).toBeNull();
    const calls = operations.getRepositoryRegistration.mock.calls.length;
    await advance(15_000);
    expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(calls);
  });

  // Verifies: WEB-REPO-06, WEB-REPO-06.05, WEB-REPO-10
  it("shows a failed check above the unchanged guidance", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      failedCheck({
        lastCheckMessage:
          "The forge rejected the credential: <b>Bad credentials</b> [link](https://evil.example)",
        lastCheckReason: "ForgeCredentialRejected",
        lastCheckedAt: "2026-12-11T20:54:02Z",
        verificationMode: "observe",
      }),
    );
    renderPage();
    expect(
      await screen.findByText(/^Forge credential rejected at .+/u),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "The forge rejected the HyperShell forge credential, HyperShell couldn't read the repository without it, and a platform operator needs to replace the credential.",
      ),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "The forge rejected the credential: <b>Bad credentials</b> [link](https://evil.example)",
      ),
    ).toBeTruthy();
    expect(document.querySelector("b")).toBeNull();
    expect(screen.queryByRole("link", { name: /evil/u })).toBeNull();
    expect(screen.getByText(stateSource)).toBeTruthy();
    expect(
      screen.getByText(/HyperShell tries again at the next check/u),
    ).toBeTruthy();
    // The mode alert stays the info alert of observe; nothing is danger.
    expect(
      screen.getByText("Verification is not enforced on this instance."),
    ).toBeTruthy();
    expect(document.querySelector(".pf-v6-c-alert.pf-m-danger")).toBeNull();
    expect(document.querySelector(".pf-m-warning")).not.toBeNull();
    // The guidance kind still comes from verification_reason: Add the file.
    expect(newFileLink()).toBeTruthy();
    expect(manualToggle().getAttribute("aria-expanded")).toBe("false");
    expect(screen.getByText("File missing")).toBeTruthy();
    // Details: Last check with the time and the outcome.
    expect(screen.getAllByText("Last check")).toHaveLength(2);
    expect(
      screen.getByText(/^.+ \(Forge credential rejected\)$/u),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-06.05, WEB-REPO-04
  it("says HyperShell has not checked a repository yet", async () => {
    const unchecked = registration({ lastCheckReason: "" });
    delete unchecked.lastCheckedAt;
    operations.getRepositoryRegistration.mockResolvedValue(unchecked);
    renderPage();
    await screen.findByRole("heading", { level: 1, name: "app" });
    // At the top of the Verification section and in the Details list.
    expect(
      screen.getAllByText("HyperShell hasn't checked the repository yet."),
    ).toHaveLength(2);
    expect(screen.queryByText(stateSource)).toBeNull();
  });

  // Verifies: WEB-REPO-06
  it("shows a check that read the repository with its time and no warning", async () => {
    renderPage();
    expect(
      await screen.findByText(/^HyperShell read the repository at .+\.$/u),
    ).toBeTruthy();
    expect(screen.getByText(/^.+ \(Repository read\)$/u)).toBeTruthy();
    expect(screen.queryByText(stateSource)).toBeNull();
    expect(document.querySelector(".pf-v6-c-alert.pf-m-danger")).toBeNull();
  });

  // Verifies: WEB-REPO-05, WEB-REPO-06
  it("shows an unknown check outcome as raw text, never as a read", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({
        lastCheckMessage: "Not shown",
        lastCheckReason: "constructor",
        lastCheckedAt: "2026-12-11T20:53:29Z",
      }),
    );
    renderPage();
    expect(await screen.findByText(/^constructor at .+/u)).toBeTruthy();
    expect(
      screen.getByText("The console doesn't know the outcome of this check."),
    ).toBeTruthy();
    expect(screen.queryByText(/^HyperShell read the repository/u)).toBeNull();
    expect(screen.queryByText("Repository read")).toBeNull();
    expect(screen.queryByText("Not shown")).toBeNull();
    expect(document.querySelector(".pf-v6-c-alert.pf-m-danger")).toBeNull();
  });

  // Verifies: WEB-REPO-06
  it.each([
    ["disabled", { instanceUrl: "" }],
    [
      "closed",
      {
        verificationReason: "RepositoryAlreadyVerified",
        verificationState: "Superseded",
      },
    ],
  ] as const)(
    "shows no last check at the top of a %s registration",
    async (_kind, overrides) => {
      operations.getRepositoryRegistration.mockResolvedValue(
        failedCheck(overrides),
      );
      renderPage();
      await screen.findByRole("heading", { level: 1, name: "app" });
      expect(screen.queryByText(/^Forge unavailable at /u)).toBeNull();
      expect(screen.queryByText(stateSource)).toBeNull();
      // Only the Details item remains.
      expect(screen.getAllByText("Last check")).toHaveLength(1);
    },
  );

  // Verifies: WEB-REPO-07, WEB-REPO-07.05, WEB-REPO-10
  it("answers a request whose check fails on the page", async () => {
    vi.useFakeTimers({
      shouldAdvanceTime: true,
      toFake: ["Date", "setInterval", "clearInterval"],
    });
    const before = failedCheck({
      lastCheckMessage: "",
      lastCheckReason: "Observed",
      lastCheckedAt: "2026-12-11T20:00:00Z",
    });
    operations.getRepositoryRegistration.mockResolvedValue(before);
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Verify now" }),
    );
    expect(await screen.findByText(/Verification requested/u)).toBeTruthy();
    await waitFor(() => {
      expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(2);
    });
    operations.getRepositoryRegistration.mockResolvedValue(
      failedCheck({
        verificationRequestAnsweredAt: "2026-12-11T20:53:29Z",
        verificationRequestedAt: requestedAt,
      }),
    );
    await advance(5_000);
    const announcement =
      "HyperShell couldn't read the repository: Forge unavailable.";
    expect(await screen.findByText(announcement)).toBeTruthy();
    expect(screen.getByText(/^Forge unavailable at .+/u)).toBeTruthy();
    expect(
      screen.getByText(
        "Reading the default branch failed: the forge returned a server error.",
      ),
    ).toBeTruthy();
    expect(screen.getByText(stateSource)).toBeTruthy();
    expect(screen.getByText("File missing")).toBeTruthy();
    expect(screen.queryByText(/Verification requested/u)).toBeNull();
    expect(document.querySelector(".pf-v6-c-alert.pf-m-danger")).toBeNull();
    // The refetch stops.
    const calls = operations.getRepositoryRegistration.mock.calls.length;
    await advance(15_000);
    expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(calls);
    // A later read does not announce again.
    operations.getRepositoryRegistration.mockResolvedValue(
      failedCheck({
        lastCheckReason: "Observed",
        lastCheckedAt: "2026-12-11T21:00:00Z",
        verificationRequestAnsweredAt: "2026-12-11T20:53:29Z",
        verificationRequestedAt: requestedAt,
      }),
    );
    await userEvent.click(
      screen.getByRole("button", { name: "Refresh registration app" }),
    );
    expect(
      await screen.findByText(/^HyperShell read the repository at .+\.$/u),
    ).toBeTruthy();
    expect(screen.getAllByText(announcement)).toHaveLength(1);
    // Verify now is available again 60 seconds after the request.
    expect(isVerifyNowEnabled()).toBe(false);
    await advance(40_000);
    await waitFor(() => {
      expect(isVerifyNowEnabled()).toBe(true);
    });
  });

  // Verifies: WEB-REPO-07, WEB-REPO-07.06, WEB-REPO-10
  it("says the request is not answered after a minute", async () => {
    vi.useFakeTimers({
      shouldAdvanceTime: true,
      toFake: ["Date", "setInterval", "clearInterval"],
    });
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Verify now" }),
    );
    expect(await screen.findByText(/Verification requested/u)).toBeTruthy();
    await advance(30_000);
    expect(screen.queryByText(notAnswered)).toBeNull();
    await advance(31_000);
    expect(await screen.findByText(notAnswered)).toBeTruthy();
    expect(screen.queryByText(/Verification requested/u)).toBeNull();
    await waitFor(() => {
      expect(isVerifyNowEnabled()).toBe(true);
    });
    // The refetch stopped after 60 seconds.
    const calls = operations.getRepositoryRegistration.mock.calls.length;
    await advance(15_000);
    expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(calls);
  });

  // Verifies: WEB-REPO-07
  it("counts a 202 without a request time as unanswered", async () => {
    vi.useFakeTimers({
      shouldAdvanceTime: true,
      toFake: ["Date", "setInterval", "clearInterval"],
    });
    operations.requestRepositoryVerification.mockResolvedValue({});
    operations.getRepositoryRegistration.mockResolvedValue(
      registration({ verificationRequestAnsweredAt: "2026-12-11T20:53:29Z" }),
    );
    renderPage();
    await userEvent.click(
      await screen.findByRole("button", { name: "Verify now" }),
    );
    expect(await screen.findByText(/Verification requested/u)).toBeTruthy();
    await advance(15_000);
    expect(
      operations.getRepositoryRegistration.mock.calls.length,
    ).toBeGreaterThanOrEqual(4);
    await advance(46_000);
    expect(await screen.findByText(notAnswered)).toBeTruthy();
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
