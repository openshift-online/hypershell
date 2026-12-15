import { act, render, screen, waitFor, within } from "@testing-library/react";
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
import {
  pendingRepositoryRegistration,
  verifiedRepositoryRegistration,
} from "./fixtures/repository-registration-fixtures";
import { RepositoryRegistrationDetailPage } from "./repository-registration-detail-page";
import { repositoryRegistrationQueryKeys } from "./repository-registration-query-keys";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

const { session } = vi.hoisted(() => ({
  session: {
    authEnabled: true,
    authenticated: true,
    roles: ["gateway:creator"] as string[],
    user: { preferredUsername: "srivera" },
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

const phaseLine =
  "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)";
const manifestLine =
  "PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required";
const contentDetail =
  'fetch failed at 4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39: no files found under import path ".hypershell" in acme/app@[redacted]';
const noProblem = "No import problem is reported.";
const refused =
  "This registration does not import now. The Verification section above says what it needs.";
const unknownReason = "The console does not know this reason.";

function verified(
  overrides: Partial<RepositoryRegistration> = {},
): RepositoryRegistration {
  return { ...verifiedRepositoryRegistration, id: "r1", ...overrides };
}

/** A response with no `import_allowed`, as from an older API server. */
function withoutImportAllowed(
  repository: RepositoryRegistration,
): RepositoryRegistration {
  const copy = { ...repository };
  delete copy.importAllowed;
  return copy;
}

function renderPage(entry = "/repositories/r1") {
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
    ],
    { initialEntries: [entry] },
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

/** The Import section: its heading and the content up to the next section. */
async function importSection(): Promise<HTMLElement> {
  const heading = await screen.findByRole("heading", {
    level: 2,
    name: "Import",
  });
  const section = heading.closest(".pf-v6-l-stack");
  if (!(section instanceof HTMLElement)) {
    throw new Error("the Import section is not a stack");
  }
  return section;
}

function alerts(section: HTMLElement): HTMLElement[] {
  return Array.from(section.querySelectorAll<HTMLElement>(".pf-v6-c-alert"));
}

function alertTitle(alert: HTMLElement): string {
  return alert.querySelector("h3")?.textContent ?? "";
}

beforeEach(() => {
  vi.clearAllMocks();
  operations.getRepositoryRegistration.mockResolvedValue(verified());
});

describe("RepositoryImportSection", () => {
  // Verifies: WEB-REPO-17, WEB-REPO-04
  it("is placed between the Verification and the Details sections", async () => {
    renderPage();
    await importSection();
    const headings = screen
      .getAllByRole("heading", { level: 2 })
      .map((heading) => heading.textContent);
    const position = headings.indexOf("Import");
    expect(position).toBeGreaterThan(headings.indexOf("Verification"));
    expect(headings.indexOf("Details")).toBe(position + 1);
    expect(screen.getByRole("heading", { name: "Import" }).id).toBe("import");
  });

  // Verifies: WEB-REPO-17.01
  it("says that no import problem is reported for an empty status", async () => {
    renderPage();
    const section = await importSection();
    expect(within(section).getByText(noProblem)).toBeTruthy();
    expect(alerts(section)).toEqual([]);
    expect(section.textContent).not.toMatch(/imported|4f2c9e1b/u);
    expect(within(section).queryByText(refused)).toBeNull();
  });

  // Verifies: WEB-REPO-17.02, WEB-REPO-10
  it("shows one refusal as a warning alert with its reason", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      verified({
        importStatus:
          'PlatformServiceAccount/ci-bot: invalid_owner: spec.owners entry "ghost" is not a user in the realm directory',
      }),
    );
    renderPage();
    const section = await importSection();
    const [alert, ...rest] = alerts(section);
    expect(rest).toEqual([]);
    if (alert === undefined) {
      throw new Error("no alert");
    }
    expect(alert.classList.contains("pf-m-warning")).toBe(true);
    expect(alert.classList.contains("pf-m-inline")).toBe(true);
    expect(alertTitle(alert)).toContain("ci-bot: Invalid owner");
    expect(within(alert).getByText("Warning alert:")).toBeTruthy();
    expect(within(alert).getByText("invalid_owner")).toBeTruthy();
    expect(
      within(alert).getByText(
        "An entry of spec.owners is not a HyperShell user, or is the user of an account.",
      ),
    ).toBeTruthy();
    expect(
      within(alert).getByText(
        'spec.owners entry "ghost" is not a user in the realm directory',
      ),
    ).toBeTruthy();
    expect(within(alert).queryByRole("button")).toBeNull();
    expect(alert.getAttribute("aria-live")).toBeNull();
    expect(within(section).queryByText(noProblem)).toBeNull();
  });

  // Verifies: WEB-REPO-17.03
  it("keeps the order of several lines with their severity", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      verified({ importStatus: `${phaseLine}\r\n\n${manifestLine}\n` }),
    );
    renderPage();
    const section = await importSection();
    const [first, second, ...rest] = alerts(section);
    expect(rest).toEqual([]);
    if (first === undefined || second === undefined) {
      throw new Error("missing alerts");
    }
    expect(first.classList.contains("pf-m-danger")).toBe(true);
    expect(alertTitle(first)).toContain("PlatformServiceAccount: Import error");
    expect(
      within(first).getByText("list CI providers failed (DeadlineExceeded)"),
    ).toBeTruthy();
    expect(
      within(first).getByText(
        "A call of the import failed; HyperShell tries again at the next import pass.",
      ),
    ).toBeTruthy();
    expect(second.classList.contains("pf-m-warning")).toBe(true);
    expect(alertTitle(second)).toContain("ci-bot: Invalid manifest");
  });

  // Verifies: WEB-REPO-17.04
  it("explains a content line that the import could not read", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      verified({ importStatus: `Repository: import_error: ${contentDetail}` }),
    );
    renderPage();
    const section = await importSection();
    const [alert] = alerts(section);
    if (alert === undefined) {
      throw new Error("no alert");
    }
    expect(alert.classList.contains("pf-m-danger")).toBe(true);
    expect(alertTitle(alert)).toContain("Repository: Import error");
    expect(
      within(alert).getByText(
        "HyperShell could not read or render the content of the repository, so the import pass imported and removed nothing; HyperShell reads the content again at the next import pass.",
      ),
    ).toBeTruthy();
    expect(within(alert).getByText(contentDetail)).toBeTruthy();
  });

  // Verifies: WEB-REPO-17.05
  it("keeps an unknown reason and an unrecognized line as text", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      verified({
        importStatus: [
          "PlatformServiceAccount/ci-bot: quota_exceeded: too many accounts",
          "import paused by an operator",
        ].join("\n"),
      }),
    );
    renderPage();
    const section = await importSection();
    const [first, second, ...rest] = alerts(section);
    expect(rest).toEqual([]);
    if (first === undefined || second === undefined) {
      throw new Error("missing alerts");
    }
    expect(first.classList.contains("pf-m-warning")).toBe(true);
    expect(alertTitle(first)).toContain("ci-bot: quota_exceeded");
    expect(within(first).getByText("quota_exceeded")).toBeTruthy();
    expect(within(first).getByText(unknownReason)).toBeTruthy();
    expect(within(first).getByText("too many accounts")).toBeTruthy();
    expect(second.classList.contains("pf-m-warning")).toBe(true);
    expect(alertTitle(second)).toContain(
      "The console does not recognize the form of this line",
    );
    expect(
      within(second).getByText("import paused by an operator"),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-17.06, WEB-REPO-09
  it("shows a detail with markup as text", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      verified({
        importStatus:
          "PlatformServiceAccount/ci-bot: invalid_content: <img src=x onerror=alert(1)> is not valid",
      }),
    );
    renderPage();
    const section = await importSection();
    expect(
      within(section).getByText("<img src=x onerror=alert(1)> is not valid"),
    ).toBeTruthy();
    expect(section.querySelector("img")).toBeNull();
  });

  // Verifies: WEB-REPO-17.08
  it("says that a refused import does not import, before the alerts", async () => {
    operations.getRepositoryRegistration.mockResolvedValue({
      ...pendingRepositoryRegistration,
      importStatus:
        "PlatformServiceAccount/ci-bot: repository_not_verified: Repository acme/app is not verified",
    });
    renderPage();
    const section = await importSection();
    const text = within(section).getByText(refused);
    const [alert, ...rest] = alerts(section);
    expect(rest).toEqual([]);
    if (alert === undefined) {
      throw new Error("no alert");
    }
    expect(
      text.compareDocumentPosition(alert) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(alertTitle(alert)).toContain("ci-bot: Import not allowed");
    expect(
      within(alert).getByText(
        "This registration may not import, so HyperShell imports none of its accounts.",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-REPO-17.08
  it("shows only the refused text for a refused import with no line", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      pendingRepositoryRegistration,
    );
    renderPage();
    const section = await importSection();
    expect(within(section).getByText(refused)).toBeTruthy();
    expect(within(section).queryByText(noProblem)).toBeNull();
    expect(alerts(section)).toEqual([]);
  });

  // Verifies: WEB-REPO-17
  it("says the console cannot tell when import_allowed is absent", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      withoutImportAllowed(verified()),
    );
    renderPage();
    const section = await importSection();
    expect(within(section).getByText("Unknown")).toBeTruthy();
    expect(
      within(section).getByText(
        "The console cannot tell whether this registration imports.",
      ),
    ).toBeTruthy();
    expect(within(section).queryByText(noProblem)).toBeNull();
    expect(alerts(section)).toEqual([]);
  });

  // Verifies: WEB-REPO-17
  it("shows the alerts and no summary when import_allowed is absent", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      withoutImportAllowed(verified({ importStatus: manifestLine })),
    );
    renderPage();
    const section = await importSection();
    expect(alerts(section)).toHaveLength(1);
    expect(within(section).queryByText("Unknown")).toBeNull();
    expect(within(section).queryByText(refused)).toBeNull();
  });

  // Verifies: WEB-REPO-17, WEB-REPO-18.03, WEB-REPO-10
  it("focuses the Import heading once when the page opens with #import", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      verified({ importStatus: `${phaseLine}\n${manifestLine}` }),
    );
    const { queryClient } = renderPage("/repositories/r1#import");
    const heading = await screen.findByRole("heading", {
      level: 2,
      name: "Import",
    });
    await waitFor(() => {
      expect(document.activeElement).toBe(heading);
    });

    const other = screen.getByRole("heading", { level: 1, name: "payments" });
    act(() => {
      other.focus();
    });
    const detailKey = repositoryRegistrationQueryKeys.detail("r1");
    await act(async () => {
      await queryClient.refetchQueries({ queryKey: detailKey });
    });
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(2);
    expect(document.activeElement).toBe(other);
  });

  // Verifies: WEB-REPO-17
  it("leaves focus alone without the fragment", async () => {
    renderPage();
    const heading = await screen.findByRole("heading", {
      level: 2,
      name: "Import",
    });
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(document.activeElement).not.toBe(heading);
  });

  // Verifies: WEB-REPO-17.09
  it("reads the import status from the detail request only", async () => {
    operations.getRepositoryRegistration.mockResolvedValue(
      verified({ importStatus: manifestLine }),
    );
    renderPage();
    const section = await importSection();
    expect(alerts(section)).toHaveLength(1);
    expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(1);
    expect(operations.listRepositoryRegistrations).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-17.09
  it("shows no Import section while the registration loads", async () => {
    operations.getRepositoryRegistration.mockReturnValue(
      new Promise<never>(() => undefined),
    );
    renderPage("/repositories/r1#import");
    expect(
      await screen.findByRole("progressbar", { name: "Loading registration" }),
    ).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Import" })).toBeNull();
  });

  // Verifies: WEB-REPO-17.09
  it("shows no Import section for a registration that is not found", async () => {
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("not-found", {
        statusCode: 404,
      }),
    );
    renderPage("/repositories/r1#import");
    expect(
      await screen.findByRole("heading", { name: "Registration not found" }),
    ).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Import" })).toBeNull();
  });

  // Verifies: WEB-REPO-17.09
  it("shows no Import section on a load error", async () => {
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    renderPage("/repositories/r1#import");
    expect(
      await screen.findByText(
        "The registration could not be loaded",
        {},
        { timeout: 4_000 },
      ),
    ).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Import" })).toBeNull();
  });
});
