import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { IntlProvider } from "react-intl";
import {
  createMemoryRouter,
  Outlet,
  RouterProvider,
  useLocation,
  useParams,
} from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  defaultRepositoryRegistrationListRequest,
  RepositoryRegistrationOperationError,
  type RepositoryRegistration,
  type RepositoryRegistrationFailureKind,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import { useRouteHeadingFocus } from "../shell/route-focus";
import { pendingRepositoryRegistration } from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationDetailPage } from "./repository-registration-detail-page";
import { repositoryRegistrationQueryKeys } from "./repository-registration-query-keys";
import { RepositoryRegistrationsPage } from "./repository-registrations-page";
import { RequireRepositoryRegistrationAccess } from "./require-repository-registration-access";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

/**
 * A `201` registration: the control plane has not checked it yet, so
 * `last_checked_at` is absent and `last_check_reason` is empty (PLAT-DATA-38).
 */
function createdRegistration(
  overrides: Partial<RepositoryRegistration>,
): RepositoryRegistration {
  const repository: RepositoryRegistration = {
    ...pendingRepositoryRegistration,
    lastCheckReason: "",
    ...overrides,
  };
  delete repository.lastCheckedAt;
  return repository;
}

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

const detailHeading = "Registration detail";
const collectionPath = "/repositories";

function Harness() {
  const [listState, setListState] = useState(
    defaultRepositoryRegistrationListRequest,
  );
  return (
    <RequireRepositoryRegistrationAccess gatewaysHref="/gateways">
      <RepositoryRegistrationsPage
        detailHref={(id) => `/repositories/${id}`}
        listState={listState}
        onListStateChange={setListState}
      />
    </RequireRepositoryRegistrationAccess>
  );
}

function DetailRoute() {
  const { repositoryId = "" } = useParams();
  return (
    <RepositoryRegistrationDetailPage
      collectionHref={collectionPath}
      gatewaysHref="/gateways"
      repositoryId={repositoryId}
    />
  );
}

/** The main region of the shell with its route heading focus. */
function ShellMain() {
  const { pathname } = useLocation();
  useRouteHeadingFocus(pathname);
  return (
    <main id="main-content">
      <Outlet />
    </main>
  );
}

/**
 * Renders the collection page; `detail` chooses a stub detail route or the
 * real detail page.
 */
function renderPage(detail: "page" | "stub" = "stub") {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        children: [
          { element: <Harness />, path: collectionPath },
          {
            element:
              detail === "page" ? <DetailRoute /> : <h1>{detailHeading}</h1>,
            path: "/repositories/:repositoryId",
          },
        ],
        element: <ShellMain />,
      },
    ],
    { initialEntries: [collectionPath] },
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

type FailureOptions = ConstructorParameters<
  typeof RepositoryRegistrationOperationError
>[1];

function failure(
  kind: RepositoryRegistrationFailureKind,
  options: FailureOptions,
) {
  return new RepositoryRegistrationOperationError(kind, options);
}

/** The sessions that may register: label, roles, and auth enabled. */
const registerRoles = [
  ["gateway:creator", ["gateway:creator"], true],
  ["platform:admin", ["platform:admin"], true],
  ["no-auth development mode", [], false],
] as const;

/** The conflict text for a registration that is not visible (PLAT-DATA-41). */
const notVisibleConflictBody =
  "It cannot be registered again, so no registration was created. Only the registrant, the owners, and platform administrators see a registration, so it might not be listed for you.";

/** The Empty state title for each register role (WEB-REPO-03, PLAT-DATA-41). */
const emptyTitleByRole: Record<(typeof registerRoles)[number][0], string> = {
  "gateway:creator": "No registrations that you registered or own",
  "no-auth development mode": "No repository is registered",
  "platform:admin": "No repository is registered",
};

interface AlertRow {
  error: RepositoryRegistrationOperationError;
  link?: readonly [string, string];
  retry: boolean;
  texts: readonly string[];
}

async function openForm() {
  await userEvent.click(
    await screen.findByRole("button", { name: "Register repository" }),
  );
  return screen.findByRole("dialog", { name: "Register repository" });
}

function urlField() {
  return screen.getByRole("textbox", { name: /Repository URL/u });
}

function nameField() {
  return screen.getByRole("textbox", { name: "Name" });
}

async function fillAndSubmit(url: string, name = "") {
  await userEvent.type(urlField(), url);
  if (name !== "") {
    await userEvent.type(nameField(), name);
  }
  await userEvent.click(screen.getByRole("button", { name: "Register" }));
}

beforeEach(() => {
  vi.clearAllMocks();
  session.authEnabled = true;
  session.roles = ["gateway:creator"];
  operations.listRepositoryRegistrations.mockResolvedValue({
    items: [pendingRepositoryRegistration],
    page: 1,
    size: 20,
    total: 1,
  });
  operations.findVerifiedRepositoryRegistration.mockResolvedValue(null);
});

describe("register action", () => {
  // Verifies: WEB-REPO-12, WEB-REPO-12.02
  it.each(registerRoles)(
    "is in the toolbar for %s, between the filter and the pagination",
    async (_label, roles, authEnabled) => {
      session.roles = [...roles];
      session.authEnabled = authEnabled;
      renderPage();
      const table = await screen.findByRole("grid");
      const action = screen.getByRole("button", {
        name: "Register repository",
      });
      const filter = screen.getByRole("button", { name: "Filter by state" });
      const toolbar = document.getElementById(
        "repository-registrations-toolbar",
      );
      const pagination = toolbar?.querySelector(".pf-v6-c-pagination");
      expect(table).toBeTruthy();
      expect(
        filter.compareDocumentPosition(action) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
      if (pagination) {
        expect(
          action.compareDocumentPosition(pagination) &
            Node.DOCUMENT_POSITION_FOLLOWING,
        ).toBeTruthy();
      }
      expect(action.hasAttribute("disabled")).toBe(false);
    },
  );

  // Verifies: WEB-REPO-12.02, WEB-REPO-01
  it("is absent with the access-denied state for a user with neither role", async () => {
    session.roles = ["gateway:user"];
    renderPage();
    expect(
      await screen.findByRole("heading", {
        name: "You do not have access to repository registrations",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "Gateway creators and platform admins can see and register repositories. Ask a platform admin for access.",
      ),
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Register repository" }),
    ).toBeNull();
    expect(operations.listRepositoryRegistrations).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-12.01, WEB-REPO-10
  it.each(registerRoles)(
    "is the Empty state action for %s and opens the form with focus in the URL field",
    async (label, roles, authEnabled) => {
      session.roles = [...roles];
      session.authEnabled = authEnabled;
      operations.listRepositoryRegistrations.mockResolvedValue({
        items: [],
        page: 1,
        size: 20,
        total: 0,
      });
      renderPage();
      await screen.findByRole("heading", { name: emptyTitleByRole[label] });

      const dialog = await openForm();

      expect(
        within(dialog).getByText(/Only a public repository on github.com/u),
      ).toBeTruthy();
      await waitFor(() => {
        expect(document.activeElement).toBe(urlField());
      });
      expect(urlField().getAttribute("aria-describedby")).toContain("help");
      expect(urlField().hasAttribute("required")).toBe(true);
      expect(nameField().hasAttribute("required")).toBe(false);
    },
  );

  // Verifies: WEB-REPO-12, WEB-REPO-10
  it("cancels without a request and returns focus to the action", async () => {
    renderPage();
    await openForm();
    await userEvent.type(urlField(), "https://github.com/acme/app");

    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));

    await waitFor(() => {
      expect(screen.queryByRole("dialog")).toBeNull();
    });
    expect(operations.registerRepository).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(document.activeElement).toBe(
        screen.getByRole("button", { name: "Register repository" }),
      );
    });
  });
});

describe("register form", () => {
  // Verifies: WEB-REPO-12.03, WEB-REPO-10
  it("catches an invalid URL before the request", async () => {
    renderPage();
    await openForm();

    await fillAndSubmit("https://github.com/acme");

    const summary = await screen.findByText("Fix 1 field before you continue");
    const link = within(
      summary.closest(".pf-v6-c-alert") ?? document.body,
    ).getByRole("link", { name: /^Repository URL: Enter the repository URL/u });
    expect(link.getAttribute("href")).toBe("#repository-register-url");
    expect(urlField().getAttribute("aria-invalid")).toBe("true");
    expect(urlField().getAttribute("aria-describedby")).toContain(
      "repository-register-url-error",
    );
    expect(
      screen.getAllByText(
        "Enter the repository URL as https://github.com/owner/repository or git@github.com:owner/repository.git.",
      ).length,
    ).toBeGreaterThan(0);
    expect(document.activeElement).toBe(urlField());
    expect(operations.registerRepository).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-12.04
  it("sends the normalized URL and the default name", async () => {
    operations.registerRepository.mockReturnValue(new Promise(() => undefined));
    renderPage();
    await openForm();

    await fillAndSubmit(" git@GitHub.com:acme/app.git ");

    await waitFor(() => {
      expect(operations.registerRepository).toHaveBeenCalledTimes(1);
    });
    const [request] = operations.registerRepository.mock.calls[0] ?? [];
    expect(request).toEqual({
      name: "acme/app",
      provider: "github",
      url: "https://github.com/acme/app",
    });
  });

  // Verifies: WEB-REPO-12
  it("shows progress, accepts no other submission, and stays open in flight", async () => {
    operations.registerRepository.mockReturnValue(new Promise(() => undefined));
    renderPage();
    await openForm();

    await fillAndSubmit("https://github.com/acme/app", "my app");

    await waitFor(() => {
      expect(
        within(screen.getByRole("dialog"))
          .getByRole("button", { name: /^Register/u })
          .hasAttribute("disabled"),
      ).toBe(true);
    });
    expect(
      screen.getByRole("button", { name: "Cancel" }).hasAttribute("disabled"),
    ).toBe(true);
    await userEvent.type(urlField(), "{Enter}");
    expect(operations.registerRepository).toHaveBeenCalledTimes(1);
    expect(operations.registerRepository.mock.calls[0]?.[0].name).toBe(
      "my app",
    );
    expect(screen.getByRole("dialog")).toBeTruthy();
  });
});

describe("register result", () => {
  // Verifies: WEB-REPO-13
  it("caches the new registration and opens its detail page", async () => {
    const created = createdRegistration({ id: "r9" });
    operations.registerRepository.mockResolvedValue(created);
    const { queryClient, router } = renderPage();
    await openForm();

    await fillAndSubmit("https://github.com/acme/app");

    expect(
      await screen.findByRole("heading", { name: detailHeading }),
    ).toBeTruthy();
    expect(router.state.location.pathname).toBe("/repositories/r9");
    expect(
      queryClient.getQueryData(repositoryRegistrationQueryKeys.detail("r9")),
    ).toEqual(created);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  // Verifies: WEB-REPO-13.01, WEB-REPO-08.02, WEB-REPO-06.01, WEB-REPO-10
  it("opens the enforce guidance from the 201 response and focuses its heading", async () => {
    const created = createdRegistration({ id: "r9", registrant: "user-a" });
    operations.registerRepository.mockResolvedValue(created);
    const { queryClient } = renderPage("page");
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    await openForm();

    await fillAndSubmit("https://github.com/acme/app");

    const heading = await screen.findByRole("heading", {
      level: 1,
      name: "app",
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(heading);
    });
    const enforceTitle = screen.getByText("This registration is not Verified");
    expect(
      enforceTitle.closest(".pf-v6-c-alert")?.getAttribute("class"),
    ).toContain("pf-m-warning");
    expect(
      screen.getByText(/^A Pending registration expires at /u),
    ).toBeTruthy();
    const manual = screen.getByRole("button", {
      name: "Add the file manually",
    });
    expect(manual.getAttribute("aria-expanded")).toBe("false");
    expect(
      screen.queryByRole("button", { name: "Copy the file content" }),
    ).toBeNull();
    expect(
      screen.getAllByText("HyperShell hasn't checked the repository yet."),
    ).not.toHaveLength(0);
    const link = screen.getByRole("link", {
      name: "Create the file on GitHub: .hypershell/registration.yaml (opens in a new tab)",
    });
    expect(link.getAttribute("href")).toMatch(
      /^https:\/\/github\.com\/acme\/app\/new\/main\?filename=/u,
    );
    expect(operations.getRepositoryRegistration).not.toHaveBeenCalled();
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: repositoryRegistrationQueryKeys.lists(),
    });
  });

  // Verifies: WEB-REPO-13.06
  it("opens the observe alert and the repository problem guidance", async () => {
    operations.registerRepository.mockResolvedValue(
      createdRegistration({
        forgeFullName: "acme/secret",
        id: "r8",
        name: "secret",
        registrant: "user-a",
        url: "https://github.com/acme/secret",
        verificationMode: "observe",
        verificationReason: "RepositoryNotPublic",
      }),
    );
    renderPage("page");
    await openForm();

    await fillAndSubmit("https://github.com/acme/secret");

    expect(
      await screen.findByRole("heading", { level: 1, name: "secret" }),
    ).toBeTruthy();
    const observeTitle = screen.getByText(
      "Verification is not enforced on this instance.",
    );
    expect(
      observeTitle.closest(".pf-v6-c-alert")?.getAttribute("class"),
    ).toContain("pf-m-info");
    expect(
      screen.getByText(
        "Only a public repository can verify. Make the repository public, then request a verification.",
      ),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Copy/u })).toBeNull();
  });

  // Verifies: WEB-REPO-13, WEB-REPO-13.04
  it.each([
    [
      "repository_not_public",
      "The repository is not public on GitHub, or it cannot be read without signing in. Only a public repository can be registered on this instance. No registration was created.",
    ],
    [
      "repository_host_not_supported",
      "Only repositories on github.com can be registered on this instance. No registration was created.",
    ],
    [
      "invalid_url",
      "Enter the repository URL as https://github.com/owner/repository or git@github.com:owner/repository.git. No registration was created.",
    ],
  ])("shows %s on the URL field and keeps the entries", async (code, text) => {
    operations.registerRepository.mockRejectedValue(
      failure("invalid", { code, reason: `${code}: x`, statusCode: 400 }),
    );
    const { router } = renderPage();
    await openForm();

    await fillAndSubmit("https://github.com/acme/secret", "secret");

    expect(await screen.findByText(text)).toBeTruthy();
    expect(urlField().getAttribute("aria-invalid")).toBe("true");
    expect(document.activeElement).toBe(urlField());
    expect(urlField()).toHaveProperty(
      "value",
      "https://github.com/acme/secret",
    );
    expect(nameField()).toHaveProperty("value", "secret");
    expect(router.state.location.pathname).toBe(collectionPath);
    expect(screen.queryByText("Fix 1 field before you continue")).toBeNull();
  });

  // Verifies: WEB-REPO-13, WEB-REPO-13.02, WEB-REPO-10
  it("offers the canonical URL of a moved repository", async () => {
    operations.registerRepository.mockRejectedValue(
      failure("invalid", {
        canonicalUrl: "https://github.com/acme/new",
        code: "repository_url_not_canonical",
        reason:
          "repository_url_not_canonical: https://github.com/acme/old: register the canonical url https://github.com/acme/new",
        statusCode: 400,
      }),
    );
    renderPage();
    await openForm();
    await fillAndSubmit("https://github.com/acme/old", "kept");

    expect(
      await screen.findByText(
        "The repository has moved. Its current URL is https://github.com/acme/new. No registration was created.",
      ),
    ).toBeTruthy();
    await userEvent.click(
      screen.getByRole("button", { name: "Use the current URL" }),
    );

    expect(urlField()).toHaveProperty("value", "https://github.com/acme/new");
    expect(document.activeElement).toBe(urlField());
    expect(urlField().getAttribute("aria-invalid")).not.toBe("true");
    expect(screen.queryByText(/The repository has moved/u)).toBeNull();
    expect(nameField()).toHaveProperty("value", "kept");
    expect(operations.registerRepository).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-REPO-13
  it("says that a moved repository moved when the error names no URL", async () => {
    operations.registerRepository.mockRejectedValue(
      failure("invalid", {
        code: "repository_url_not_canonical",
        statusCode: 400,
      }),
    );
    renderPage();
    await openForm();
    await fillAndSubmit("https://github.com/acme/old");

    expect(
      await screen.findByText(
        "The repository has moved. Register its current URL. No registration was created.",
      ),
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Use the current URL" }),
    ).toBeNull();
  });

  // Verifies: WEB-REPO-13, WEB-REPO-13.03
  it("links a conflict to the verified registration", async () => {
    operations.registerRepository.mockRejectedValue(
      failure("conflicted", {
        code: "repository_url_conflict",
        conflictUrl: "https://github.com/acme/tools",
        statusCode: 409,
      }),
    );
    operations.findVerifiedRepositoryRegistration.mockResolvedValue({
      id: "r-7",
      name: "tools",
    });
    renderPage();
    await openForm();
    await fillAndSubmit("https://github.com/acme/tools");

    const link = await screen.findByRole("link", { name: "tools" });
    expect(link.getAttribute("href")).toBe("/repositories/r-7");
    expect(
      screen.getByText("The repository already has a verified registration"),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "It cannot be registered again, so no registration was created.",
      ),
    ).toBeTruthy();
    expect(screen.queryByText(notVisibleConflictBody)).toBeNull();
    expect(operations.findVerifiedRepositoryRegistration).toHaveBeenCalledTimes(
      1,
    );
    expect(
      operations.findVerifiedRepositoryRegistration.mock.calls[0]?.[0],
    ).toBe("https://github.com/acme/tools");
  });

  // Verifies: WEB-REPO-13, WEB-REPO-13.03
  it.each([
    ["the lookup fails", "https://github.com/acme/tools", "fails"],
    [
      "the lookup finds none, because it is not visible",
      "https://github.com/acme/tools",
      "none",
    ],
    ["the error names no URL", undefined, "none"],
  ] as const)(
    "links a conflict to the verified registrations when %s",
    async (_label, conflictUrl, lookup) => {
      operations.registerRepository.mockRejectedValue(
        failure("conflicted", {
          code: "repository_url_conflict",
          ...(conflictUrl === undefined ? {} : { conflictUrl }),
          statusCode: 409,
        }),
      );
      if (lookup === "fails") {
        operations.findVerifiedRepositoryRegistration.mockRejectedValue(
          failure("unavailable", { statusCode: 503 }),
        );
      }
      renderPage();
      await openForm();
      await fillAndSubmit("https://github.com/acme/tools");

      const link = await screen.findByRole("link", {
        name: "See the verified registrations",
      });
      expect(link.getAttribute("href")).toBe("/repositories?state=Verified");
      expect(screen.getByText(notVisibleConflictBody)).toBeTruthy();
      expect(
        operations.findVerifiedRepositoryRegistration,
      ).toHaveBeenCalledTimes(conflictUrl === undefined ? 0 : 1);
    },
  );

  // Verifies: WEB-REPO-13, WEB-REPO-13.05
  it.each<AlertRow>([
    {
      error: failure("invalid", {
        code: "repository_bad_name",
        reason: "name: <b>too long</b>",
        statusCode: 400,
      }),
      retry: false,
      texts: ["No registration was created", "name: <b>too long</b>"],
    },
    {
      error: failure("rate-limited", {
        code: "repository_pending_limit",
        statusCode: 429,
      }),
      link: ["See your pending registrations", "/repositories?state=Pending"],
      retry: false,
      texts: [
        "You hold the most pending registrations that are allowed",
        "Delete a pending registration or verify it before you register another repository. No registration was created.",
      ],
    },
    {
      error: failure("unavailable", {
        code: "forge_unavailable",
        statusCode: 503,
      }),
      retry: true,
      texts: [
        "GitHub did not answer",
        "GitHub did not answer the check that the repository is public. Try again later. No registration was created.",
      ],
    },
    {
      error: failure("denied", { statusCode: 403 }),
      retry: false,
      texts: [
        "You cannot register repositories",
        "Gateway creators and platform admins register repositories. No registration was created.",
      ],
    },
    {
      error: failure("unavailable", {
        code: "session_store_unavailable",
        statusCode: 503,
      }),
      retry: true,
      texts: [
        "The registration request failed",
        "Try again. No registration was created.",
      ],
    },
    {
      error: failure("unknown", { statusCode: 500 }),
      retry: true,
      texts: ["The registration request failed"],
    },
    {
      error: failure("unavailable", { noResponse: true }),
      link: ["Check the repository registrations", "/repositories"],
      retry: false,
      texts: [
        "The registration may have been created",
        "The API server did not answer. Check the repository registrations before you register again.",
      ],
    },
  ])(
    "shows $texts in the form alert",
    async ({ error, link, retry, texts }) => {
      operations.registerRepository.mockRejectedValue(error);
      const { router } = renderPage();
      await openForm();
      await fillAndSubmit("https://github.com/acme/app", "kept");

      for (const text of texts) {
        expect(await screen.findByText(text)).toBeTruthy();
      }
      if (link) {
        expect(
          screen.getByRole("link", { name: link[0] }).getAttribute("href"),
        ).toBe(link[1]);
      }
      if (error.code !== "forge_unavailable") {
        expect(screen.queryByText(/GitHub did not answer/u)).toBeNull();
      }
      expect(
        screen.getByRole("button", { name: retry ? "Try again" : "Register" }),
      ).toBeTruthy();
      expect(urlField()).toHaveProperty("value", "https://github.com/acme/app");
      expect(nameField()).toHaveProperty("value", "kept");
      expect(router.state.location.pathname).toBe(collectionPath);
      expect(screen.getByRole("dialog")).toBeTruthy();
    },
  );

  // Verifies: WEB-REPO-13.05
  it("retries after a forge outage", async () => {
    operations.registerRepository
      .mockRejectedValueOnce(
        failure("unavailable", { code: "forge_unavailable", statusCode: 503 }),
      )
      .mockResolvedValueOnce(createdRegistration({ id: "r3" }));
    const { router } = renderPage();
    await openForm();
    await fillAndSubmit("https://github.com/acme/app");

    await userEvent.click(
      await screen.findByRole("button", { name: "Try again" }),
    );

    await screen.findByRole("heading", { name: detailHeading });
    expect(router.state.location.pathname).toBe("/repositories/r3");
    expect(operations.registerRepository).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-REPO-13.05
  it("makes a changed entry a new request instead of a retry", async () => {
    operations.registerRepository.mockRejectedValue(
      failure("unavailable", { code: "forge_unavailable", statusCode: 503 }),
    );
    renderPage();
    await openForm();
    await fillAndSubmit("https://github.com/acme/app");
    await screen.findByRole("button", { name: "Try again" });

    await userEvent.type(nameField(), "x");

    expect(screen.getByRole("button", { name: "Register" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });
});
