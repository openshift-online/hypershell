import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import type {
  CiTrustCreateInput,
  CiTrustOptions,
  CiTrustPage,
  CiTrustRecord,
} from "../application/ci-trust-types";
import {
  GatewayOperationError,
  type GatewayOperations,
} from "../application/gateway-types";
import type { RepositoryLinkContext } from "../application/repository-source-links";
import { GatewayUiProvider } from "../gateway-ui-provider";
import { GatewayCiTrustsTab } from "./gateway-ci-trusts-tab";

const readyStatus = {
  exchangeEndpoint: "https://broker.example/exchange",
  workflowHint: "uses: hypershell/ci-login@v1",
  workspace: "ci",
};

const directTrust: CiTrustRecord = {
  ciProviderId: "prov-gh",
  createdAt: "2026-12-01T10:00:00Z",
  gatewayId: "gw-1",
  id: "cit-1",
  name: "acme-ci",
  role: "openshell-user",
  status: readyStatus,
  subject: [
    { key: "events", value: ["issues", "push"] },
    { key: "environment", value: "prod" },
    { key: "repository", value: "acme/app" },
  ],
  updatedAt: "2026-12-01T10:00:00Z",
};

const repositoryTrust: CiTrustRecord = {
  ciProviderId: "prov-gh",
  createdAt: "2026-12-01T11:00:00Z",
  gatewayId: "gw-1",
  id: "cit-2",
  name: "fullsend-main",
  repositoryId: "repo-1",
  role: "openshell-admin",
  status: {},
  subject: [{ key: "repository", value: "acme/fullsend" }],
  updatedAt: "2026-12-01T11:00:00Z",
};

const sourceCommit = "0123456789abcdef0123456789abcdef01234567";

const sourceTrust: CiTrustRecord = {
  ...repositoryTrust,
  id: "cit-3",
  name: "ci-main",
  repositoryId: "repo-1",
  sourceCommitSha: sourceCommit,
  sourcePath: ".hypershell/base/platform/ci-trust.yaml",
};

const linkContext: RepositoryLinkContext = {
  forgeDefaultBranch: "main",
  forgeFullName: "openshift-online/hypershell",
  importPath: "",
  importSource: "verified_commit",
  provider: "github",
  url: "https://github.com/openshift-online/hypershell",
  verifiedCommitSha: sourceCommit,
};

function page(items: readonly CiTrustRecord[]): CiTrustPage {
  return { items, page: 1, size: 20, total: items.length };
}

function trustOptions(overrides: Partial<CiTrustOptions> = {}): CiTrustOptions {
  return {
    allowedRoles: ["openshell-user", "openshell-admin"],
    brokerAvailable: true,
    canManage: true,
    gatewayId: "gw-1",
    providers: [
      { forge: "github", id: "prov-gh", name: "github-actions", ready: true },
    ],
    providersTotal: 1,
    ...overrides,
  };
}

function renderTab({
  create = vi.fn((input: CiTrustCreateInput) =>
    Promise.resolve({
      ...directTrust,
      id: "cit-9",
      name: input.name ?? "acme-app",
      status: {},
    }),
  ),
  getOptions = vi.fn(() => Promise.resolve(trustOptions())),
  list = vi.fn(() => Promise.resolve(page([directTrust, repositoryTrust]))),
  remove = vi.fn(() => Promise.resolve()),
  getLinkContext = vi.fn(() => Promise.resolve(linkContext)),
}: {
  create?: NonNullable<GatewayOperations["createCiTrust"]>;
  getLinkContext?: NonNullable<GatewayOperations["getRepositoryLinkContext"]>;
  getOptions?: NonNullable<GatewayOperations["getCiTrustOptions"]>;
  list?: NonNullable<GatewayOperations["listCiTrusts"]>;
  remove?: NonNullable<GatewayOperations["deleteCiTrust"]>;
} = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const gateways = {
    createCiTrust: create,
    deleteCiTrust: remove,
    getCiTrustOptions: getOptions,
    getRepositoryLinkContext: getLinkContext,
    listCiTrusts: list,
  } as unknown as GatewayOperations;
  render(
    <IntlProvider locale="en">
      <QueryClientProvider client={client}>
        <GatewayUiProvider
          currentUser={{ subject: "ada.lovelace" }}
          gateways={gateways}
          navigation={{
            collectionHref: "/gateways",
            createHref: "/gateways/new",
            detailHref: (id) => `/gateways/${id}`,
            navigate: () => undefined,
          }}
        >
          <GatewayCiTrustsTab gatewayId="gw-1" isActive />
        </GatewayUiProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { create, getLinkContext, getOptions, list, remove };
}

function rowOf(trustName: string): HTMLElement {
  const row = screen.getByText(trustName).closest("tr");
  expect(row).not.toBeNull();
  return row as HTMLElement;
}

function subjectLines(trustName: string): string[] {
  const cell = rowOf(trustName).querySelector('[data-label="Subject"]');
  expect(cell).not.toBeNull();
  return within(cell as HTMLElement)
    .getAllByRole("listitem")
    .map((item) => item.textContent);
}

async function openCreateDialog() {
  await userEvent.click(
    await screen.findByRole("button", { name: "Create CI trust" }),
  );
  return screen.findByRole("dialog");
}

describe("GatewayCiTrustsTab", () => {
  // Verifies: WEB-CIT-01, WEB-CIT-02, WEB-CIT-03.01, WEB-CIT-04, WEB-CIT-06.01, WEB-CIT-11
  it("lists one server page of size 20 with subjects, status, and source", async () => {
    const { list } = renderTab();

    expect(await screen.findByRole("grid", { name: "CI trusts" })).toBeTruthy();
    expect(
      screen.getByText(
        "A GitHub trust with no event list accepts only push, scheduled, and manually dispatched runs (push, schedule, workflow_dispatch). pull_request_target runs never get a token.",
      ),
    ).toBeTruthy();
    expect(subjectLines("acme-ci")).toEqual([
      "Repository: acme/app",
      "Requires environment prod",
      "Events: issues, push",
    ]);
    // A trust whose subject sets only repository shows only that line.
    expect(subjectLines("fullsend-main")).toEqual([
      "Repository: acme/fullsend",
    ]);
    expect(within(rowOf("acme-ci")).getByText("Ready")).toBeTruthy();
    expect(within(rowOf("acme-ci")).getByText("Created directly")).toBeTruthy();
    expect(within(rowOf("fullsend-main")).getByText("Setting up")).toBeTruthy();
    expect(
      within(rowOf("fullsend-main")).getByText("Repository-managed"),
    ).toBeTruthy();
    expect(within(rowOf("acme-ci")).getByText("github-actions")).toBeTruthy();
    expect(within(rowOf("acme-ci")).getByText("GitHub")).toBeTruthy();
    // Only a directly created trust has the actions menu (WEB-CIT-10).
    expect(
      screen.getByRole("button", { name: "Actions for acme-ci" }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Actions for fullsend-main" }),
    ).toBeNull();
    expect(list).toHaveBeenCalledTimes(1);
    expect(list).toHaveBeenCalledWith(
      "gw-1",
      { page: 1, size: 20 },
      expect.anything(),
    );
  });

  // Verifies: WEB-CIT-02.02
  it("shows a provider outside the options as its ID with an Unknown forge", async () => {
    renderTab({
      list: vi.fn(() =>
        Promise.resolve(page([{ ...directTrust, ciProviderId: "prov-9" }])),
      ),
    });

    await screen.findByRole("grid", { name: "CI trusts" });
    const providerCell = rowOf("acme-ci").querySelector(
      '[data-label="Provider"]',
    );
    expect(providerCell?.textContent).toBe("prov-9Unknown");
  });

  // Verifies: WEB-CIT-07.01
  it("shows a viewer the list with a disabled create action and no row actions", async () => {
    renderTab({
      getOptions: vi.fn(() =>
        Promise.resolve(trustOptions({ allowedRoles: [], canManage: false })),
      ),
    });

    await screen.findByRole("grid", { name: "CI trusts" });
    expect(
      screen.getByText(
        "Gateway owners and admins create and delete CI trusts.",
      ),
    ).toBeTruthy();
    const create = screen.getByRole("button", { name: "Create CI trust" });
    expect(create.hasAttribute("disabled")).toBe(true);
    expect(create.getAttribute("aria-describedby")).toBe(
      "ci-trusts-create-read-only",
    );
    expect(screen.queryByRole("button", { name: /^Actions for/u })).toBeNull();
  });

  // Verifies: WEB-CIT-07.02
  it("explains a missing broker and disables create", async () => {
    renderTab({
      getOptions: vi.fn(() =>
        Promise.resolve(trustOptions({ brokerAvailable: false })),
      ),
    });

    expect(
      await screen.findByText(
        "The CI token broker is not available on this HyperShell instance, so CI trusts cannot be created here.",
      ),
    ).toBeTruthy();
    const create = screen.getByRole("button", { name: "Create CI trust" });
    expect(create.hasAttribute("disabled")).toBe(true);
    expect(create.getAttribute("aria-describedby")).toBe(
      "ci-trusts-create-broker-unavailable",
    );
  });

  // Verifies: WEB-CIT-07, WEB-CIT-11
  it("shows no access without reading the list when the options are not found", async () => {
    const { list } = renderTab({
      getOptions: vi.fn(() =>
        Promise.reject(new GatewayOperationError("not-found")),
      ),
    });

    expect(
      await screen.findByText("You cannot view the CI trusts of this gateway"),
    ).toBeTruthy();
    expect(screen.queryByRole("grid")).toBeNull();
    // The list may start before the options answer, but it is never retried.
    expect(vi.mocked(list).mock.calls.length).toBeLessThanOrEqual(1);
  });

  // Verifies: WEB-CIT-07
  it("shows the empty state", async () => {
    renderTab({ list: vi.fn(() => Promise.resolve(page([]))) });

    expect(
      await screen.findByRole("heading", { name: "No CI trusts" }),
    ).toBeTruthy();
    expect(
      screen
        .getByRole("button", { name: "Create CI trust" })
        .hasAttribute("disabled"),
    ).toBe(false);
  });

  // Verifies: WEB-CIT-08.01, WEB-CIT-09
  it("creates a trust with the exact body of the chosen events and environment", async () => {
    const { create, list } = renderTab();
    const dialog = await openCreateDialog();

    await userEvent.selectOptions(
      within(dialog).getByLabelText(/^CI provider/u),
      "prov-gh",
    );
    await userEvent.type(
      within(dialog).getByLabelText(/^Repository/u),
      "acme/app",
    );
    await userEvent.type(
      within(dialog).getByLabelText(/^Required environment/u),
      "prod",
    );
    await userEvent.click(
      within(dialog).getByRole("radio", { name: "Choose events" }),
    );
    const events = within(dialog).getByRole("textbox", { name: "Event name" });
    await userEvent.type(events, "issues,");
    await userEvent.type(events, "workflow_run{Enter}");
    expect(
      within(dialog).getByRole("button", { name: "Remove event issues" }),
    ).toBeTruthy();
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Create CI trust" }),
    );

    await waitFor(() => {
      expect(create).toHaveBeenCalledTimes(1);
    });
    expect(create).toHaveBeenCalledWith({
      ciProviderId: "prov-gh",
      gatewayId: "gw-1",
      role: "openshell-user",
      subject: {
        environment: "prod",
        events: ["issues", "workflow_run"],
        repository: "acme/app",
      },
    });
    expect(await screen.findByText("CI trust acme-app created")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    await waitFor(() => {
      expect(list).toHaveBeenCalledTimes(2);
    });
  });

  // Verifies: WEB-CIT-09.03
  it("sends a typed event name that was not added with Enter", async () => {
    const { create } = renderTab();
    const dialog = await openCreateDialog();

    await userEvent.selectOptions(
      within(dialog).getByLabelText(/^CI provider/u),
      "prov-gh",
    );
    await userEvent.type(
      within(dialog).getByLabelText(/^Repository/u),
      "acme/app",
    );
    await userEvent.click(
      within(dialog).getByRole("radio", { name: "Choose events" }),
    );
    const events = within(dialog).getByRole("textbox", { name: "Event name" });
    await userEvent.type(events, "issues,");
    await userEvent.type(events, "workflow_run");
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Create CI trust" }),
    );

    await waitFor(() => {
      expect(create).toHaveBeenCalledTimes(1);
    });
    expect(create).toHaveBeenCalledWith({
      ciProviderId: "prov-gh",
      gatewayId: "gw-1",
      role: "openshell-user",
      subject: {
        events: ["issues", "workflow_run"],
        repository: "acme/app",
      },
    });
  });

  // Verifies: WEB-CIT-09.01
  it("refuses pull_request_target in the form without a request", async () => {
    const { create } = renderTab();
    const dialog = await openCreateDialog();

    await userEvent.selectOptions(
      within(dialog).getByLabelText(/^CI provider/u),
      "prov-gh",
    );
    await userEvent.type(
      within(dialog).getByLabelText(/^Repository/u),
      "acme/app",
    );
    await userEvent.click(
      within(dialog).getByRole("radio", { name: "Choose events" }),
    );
    await userEvent.type(
      within(dialog).getByRole("textbox", { name: "Event name" }),
      "pull_request_target{Enter}",
    );
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Create CI trust" }),
    );

    expect(
      await within(dialog).findByText(
        "pull_request_target runs can never get a token.",
      ),
    ).toBeTruthy();
    expect(create).not.toHaveBeenCalled();
  });

  // Verifies: WEB-CIT-08.04
  it("asks for a name after a 409 when Name was empty", async () => {
    const { create } = renderTab({
      create: vi.fn(() =>
        Promise.reject(new GatewayOperationError("conflict")),
      ),
    });
    const dialog = await openCreateDialog();

    await userEvent.selectOptions(
      within(dialog).getByLabelText(/^CI provider/u),
      "prov-gh",
    );
    await userEvent.type(
      within(dialog).getByLabelText(/^Repository/u),
      "acme/app",
    );
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Create CI trust" }),
    );

    expect(
      await within(dialog).findByText(
        "The name is already in use: the default name for this provider and role is in use, so enter a name.",
      ),
    ).toBeTruthy();
    expect(create).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("dialog")).toBeTruthy();
  });

  // Verifies: WEB-CIT-10.01
  it("deletes a directly created trust after confirmation", async () => {
    const { list, remove } = renderTab();

    await userEvent.click(
      await screen.findByRole("button", { name: "Actions for acme-ci" }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Delete CI trust acme-ci?")).toBeTruthy();
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Delete CI trust" }),
    );

    await waitFor(() => {
      expect(remove).toHaveBeenCalledWith("cit-1");
    });
    expect(await screen.findByText("CI trust acme-ci deleted")).toBeTruthy();
    await waitFor(() => {
      expect(list).toHaveBeenCalledTimes(2);
    });
  });

  // Verifies: WEB-CIT-06.02, WEB-UIEX-10.01, WEB-UIEX-10.05
  it("reads the repository only for an expanded row, once for its rows", async () => {
    const { getLinkContext } = renderTab({
      list: vi.fn(() =>
        Promise.resolve(
          page([
            sourceTrust,
            { ...sourceTrust, id: "cit-4", name: "ci-release" },
            { ...sourceTrust, id: "cit-5", name: "ci-nightly" },
          ]),
        ),
      ),
    });

    await screen.findByRole("grid", { name: "CI trusts" });
    expect(getLinkContext).not.toHaveBeenCalled();
    expect(screen.queryByRole("link", { name: /^View file/u })).toBeNull();

    for (const trustName of ["ci-main", "ci-release", "ci-nightly"]) {
      await userEvent.click(
        screen.getByRole("button", { name: `Details of ${trustName}` }),
      );
    }

    const viewLinks = await screen.findAllByRole("link", {
      name: "View file .hypershell/base/platform/ci-trust.yaml in the repository (opens in a new tab)",
    });
    expect(viewLinks).toHaveLength(3);
    expect(viewLinks[0]?.getAttribute("href")).toBe(
      `https://github.com/openshift-online/hypershell/blob/${sourceCommit}/.hypershell/base/platform/ci-trust.yaml`,
    );
    const editLinks = screen.getAllByRole("link", {
      name: "Edit file .hypershell/base/platform/ci-trust.yaml in the repository (opens in a new tab)",
    });
    expect(editLinks[0]?.getAttribute("href")).toBe(
      "https://github.com/openshift-online/hypershell/edit/main/.hypershell/base/platform/ci-trust.yaml",
    );
    const row = rowOf("ci-main");
    expect(
      within(row).getByText(
        "The .hypershell declaration of its repository manages this trust. Make changes in that declaration: the next import replaces a change made elsewhere.",
      ),
    ).toBeTruthy();
    expect(row.querySelector("code")?.textContent).toBe(
      ".hypershell/base/platform/ci-trust.yaml",
    );
    expect(getLinkContext).toHaveBeenCalledTimes(1);
    expect(getLinkContext).toHaveBeenCalledWith("repo-1", expect.anything());
  });

  // Verifies: WEB-CIT-06.02, WEB-UIEX-10.02
  it("links the import root of an expanded row without a source path", async () => {
    renderTab({
      list: vi.fn(() =>
        Promise.resolve(page([{ ...sourceTrust, sourcePath: undefined }])),
      ),
    });

    await userEvent.click(
      await screen.findByRole("button", { name: "Details of ci-main" }),
    );

    expect(
      await screen.findByRole("link", {
        name: "View import root .hypershell in the repository (opens in a new tab)",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "No file of the repository declares this resource, for example because a remote base or a generator produces it.",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-CIT-06.02, WEB-UIEX-10.03
  it("shows the message only and does not retry when the repository is not found", async () => {
    const { getLinkContext } = renderTab({
      getLinkContext: vi.fn(() =>
        Promise.reject(new GatewayOperationError("not-found")),
      ),
      list: vi.fn(() => Promise.resolve(page([sourceTrust]))),
    });

    await userEvent.click(
      await screen.findByRole("button", { name: "Details of ci-main" }),
    );

    await waitFor(() => {
      expect(getLinkContext).toHaveBeenCalledTimes(1);
    });
    const row = rowOf("ci-main");
    expect(
      within(row).getByText(
        "The .hypershell declaration of its repository manages this trust. Make changes in that declaration: the next import replaces a change made elsewhere.",
      ),
    ).toBeTruthy();
    expect(row.querySelector("code")).toBeNull();
    expect(
      within(row).queryByRole("link", { name: /in the repository/u }),
    ).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    // The query retries once for other failures, never after 404.
    await new Promise((resolve) => setTimeout(resolve, 1_100));
    expect(getLinkContext).toHaveBeenCalledTimes(1);
  });
});
