import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  PlatformServiceAccountOperationError,
  type PlatformServiceAccount,
  type PlatformServiceAccountGatewayPage,
} from "../../application/platform-service-accounts/platform-service-account-types";
import { englishMessages } from "../../i18n/catalog";
import {
  PlatformServiceAccountDialogs,
  type PlatformServiceAccountDialogRequest,
} from "./platform-service-account-dialogs";
import { PlatformServiceAccountToastProvider } from "./platform-service-account-toasts";

const { operations } = vi.hoisted(() => ({
  operations: {
    addPlatformServiceAccountOwner: vi.fn(),
    createPlatformServiceAccount: vi.fn(),
    deletePlatformServiceAccount: vi.fn(),
    disablePlatformServiceAccount: vi.fn(),
    enablePlatformServiceAccount: vi.fn(),
    getPlatformServiceAccount: vi.fn(),
    getPlatformServiceAccountRepositoryLinkContext: vi.fn(),
    listPlatformServiceAccountGateways: vi.fn(),
    listPlatformServiceAccountOwners: vi.fn(),
    listPlatformServiceAccounts: vi.fn(),
    regeneratePlatformServiceAccountSecret: vi.fn(),
    removePlatformServiceAccountOwner: vi.fn(),
    searchPlatformServiceAccountOwnerDirectory: vi.fn(),
    updatePlatformServiceAccount: vi.fn(),
  },
}));

vi.mock("../../composition/platform-service-account-composition", () => ({
  platformServiceAccountOperations: operations,
}));

const secret = "pss_super-secret-value-123";

function account(
  overrides: Partial<PlatformServiceAccount> = {},
): PlatformServiceAccount {
  return {
    clientId: "client-psa-1",
    costCenter: "cc-1042",
    createdAt: "2026-11-02T10:00:00Z",
    createdByUserId: "user-a",
    description: "Fleet automation",
    federatedCredentials: [],
    id: "psa-1",
    name: "fleet-bot",
    owners: [],
    status: "ready",
    subject: "service-account-psa-1",
    updatedAt: "2026-11-02T10:00:00Z",
    ...overrides,
  };
}

function secretResult(name: string) {
  return {
    account: account({ name }),
    credential: { clientId: "client-psa-1", clientSecret: secret },
  };
}

function gatewayPage(
  items: PlatformServiceAccountGatewayPage["items"],
  total: number,
  hiddenCount: number,
): PlatformServiceAccountGatewayPage {
  return { hiddenCount, items, page: 1, size: 20, total };
}

function renderDialogs(
  request: PlatformServiceAccountDialogRequest,
  { costCenterLookupUrl }: { costCenterLookupUrl?: string } = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const onClose = vi.fn();
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <PlatformServiceAccountToastProvider>
          <MemoryRouter>
            <PlatformServiceAccountDialogs
              costCenterLookupUrl={costCenterLookupUrl}
              onClose={onClose}
              request={request}
            />
          </MemoryRouter>
        </PlatformServiceAccountToastProvider>
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { onClose, queryClient };
}

async function fillCreate(values: { costCenter?: string; name?: string }) {
  if (values.name !== undefined) {
    await userEvent.type(
      screen.getByRole("textbox", { name: "Name" }),
      values.name,
    );
  }
  if (values.costCenter !== undefined) {
    await userEvent.type(
      screen.getByRole("textbox", { name: "Cost center" }),
      values.costCenter,
    );
  }
}

async function submitCreate() {
  await userEvent.click(screen.getByRole("button", { name: "Create" }));
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("create", () => {
  it("catches an invalid cost center before the request", async () => {
    renderDialogs({ kind: "create" });

    await fillCreate({ costCenter: "cc 1042/eu", name: "release-bot" });
    await submitCreate();

    expect(operations.createPlatformServiceAccount).not.toHaveBeenCalled();
    expect(screen.getByText("Fix 1 field before you continue")).toBeTruthy();
    expect(screen.getByRole("link", { name: /^Cost center:/u })).toBeTruthy();
    const costCenter = screen.getByRole("textbox", { name: "Cost center" });
    expect(document.activeElement).toBe(costCenter);
    expect(costCenter.getAttribute("aria-invalid")).toBe("true");
  });

  it("opens the secret dialog and keeps the secret out of caches", async () => {
    operations.createPlatformServiceAccount.mockResolvedValue(
      secretResult("release-bot"),
    );
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    const { queryClient } = renderDialogs({ kind: "create" });

    await fillCreate({ costCenter: "cc-2000", name: "release-bot" });
    await submitCreate();

    expect(
      await screen.findByRole("heading", {
        name: "Platform service account release-bot created",
      }),
    ).toBeTruthy();
    expect(operations.createPlatformServiceAccount).toHaveBeenCalledWith({
      costCenter: "cc-2000",
      name: "release-bot",
    });
    const secretInput = screen.getByLabelText("Client secret", {
      selector: "input",
    });
    expect(secretInput.getAttribute("type")).toBe("password");
    await userEvent.click(
      screen.getByRole("button", { name: "Show client secret" }),
    );
    expect(secretInput.getAttribute("type")).toBe("text");
    await userEvent.click(
      screen.getByRole("button", { name: /copy client secret/iu }),
    );
    expect(writeText).toHaveBeenCalledWith(secret);
    expect(
      screen.getByText(/the only time HyperShell shows the client secret/u),
    ).toBeTruthy();
    expect(screen.queryByRole("checkbox")).toBeNull();
    const commands = Array.from(document.querySelectorAll("pre, code"))
      .map((element) => element.textContent)
      .join("\n");
    expect(commands).toContain("--client-secret-file");
    expect(commands).toContain("client-psa-1");
    expect(commands).not.toContain(secret);

    const cached = JSON.stringify([
      queryClient
        .getQueryCache()
        .getAll()
        .map((query) => query.state.data),
      queryClient
        .getMutationCache()
        .getAll()
        .map((mutation) => [mutation.state.data, mutation.state.variables]),
    ]);
    expect(cached).not.toContain(secret);
  });

  it("marks Name when the name is already used", async () => {
    operations.createPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("conflicted", {
        code: "service_account_name_exists",
        statusCode: 409,
      }),
    );
    renderDialogs({ kind: "create" });

    await fillCreate({ costCenter: "cc-2000", name: "Fleet-Bot" });
    await submitCreate();

    expect(await screen.findByText(/This name is already used/u)).toBeTruthy();
    const costCenterInput = screen.getByRole("textbox", {
      name: "Cost center",
    });
    expect((costCenterInput as HTMLInputElement).value).toBe("cc-2000");
  });

  it("shows a 400 validation message on the matching field", async () => {
    operations.createPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("invalid", {
        reason: "cost_center is not allowed",
        statusCode: 400,
      }),
    );
    renderDialogs({ kind: "create" });

    await fillCreate({ costCenter: "cc-2000", name: "release-bot" });
    await submitCreate();

    expect(await screen.findByText("cost_center is not allowed")).toBeTruthy();
  });

  it("turns submit into a retry after a 503", async () => {
    operations.createPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    renderDialogs({ kind: "create" });

    await fillCreate({ name: "release-bot" });
    await submitCreate();

    expect(await screen.findByText("Nothing was created")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  it("warns that the outcome is unknown without a response", async () => {
    operations.createPlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("unknown", { noResponse: true }),
    );
    renderDialogs({ kind: "create" });

    await fillCreate({ name: "release-bot" });
    await submitCreate();

    expect(
      await screen.findByText("The account may have been created"),
    ).toBeTruthy();
    expect(screen.getByText(/Regenerate secret/u)).toBeTruthy();
  });

  it("links to the cost center lookup only when configured", () => {
    renderDialogs(
      { kind: "create" },
      { costCenterLookupUrl: "https://finance.example.com/cost-centers" },
    );

    const link = screen.getByRole("link", {
      name: "Find a cost center (opens in a new tab)",
    });
    expect(link.getAttribute("href")).toBe(
      "https://finance.example.com/cost-centers",
    );
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
  });

  it("shows the cost center help without a lookup link by default", () => {
    renderDialogs({ account: account(), kind: "edit" });

    expect(screen.getByText(/Groups the costs of every gateway/u)).toBeTruthy();
    expect(
      screen.queryByRole("link", { name: /Find a cost center/u }),
    ).toBeNull();
  });
});

describe("edit, regenerate, and disable", () => {
  it("sends only changed fields and clears with an empty string", async () => {
    operations.updatePlatformServiceAccount.mockResolvedValue(
      account({ costCenter: undefined }),
    );
    const { onClose } = renderDialogs({ account: account(), kind: "edit" });

    expect(
      screen.getByText(/A cost center change applies from now on/u),
    ).toBeTruthy();
    await userEvent.clear(screen.getByRole("textbox", { name: "Cost center" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => {
      expect(onClose).toHaveBeenCalled();
    });
    expect(operations.updatePlatformServiceAccount).toHaveBeenCalledWith(
      "psa-1",
      { costCenter: "" },
    );
    expect(
      await screen.findByText("Platform service account fleet-bot updated"),
    ).toBeTruthy();
  });

  it("warns before regenerate and shows the new secret", async () => {
    operations.regeneratePlatformServiceAccountSecret.mockResolvedValue(
      secretResult("fleet-bot"),
    );
    renderDialogs({ account: account(), kind: "regenerate" });

    expect(
      screen.getByText(/stops working immediately. There is no overlap/u),
    ).toBeTruthy();
    await userEvent.click(
      screen.getByRole("button", { name: "Regenerate secret" }),
    );

    expect(
      await screen.findByRole("heading", {
        name: "New client secret for fleet-bot",
      }),
    ).toBeTruthy();
    expect(
      screen.getByText(/The previous secret has stopped working/u),
    ).toBeTruthy();
    // Verifies: WEB-PSA-11.05
    expect(
      screen.getByRole("button", { name: "Copy client ID for fleet-bot" }),
    ).toBeTruthy();
    expect(
      screen.getByRole("textbox", { name: "Client ID for fleet-bot" }),
    ).toHaveProperty("value", "client-psa-1");
  });

  it("explains a 404 on regenerate", async () => {
    operations.regeneratePlatformServiceAccountSecret.mockRejectedValue(
      new PlatformServiceAccountOperationError("not-found", {
        statusCode: 404,
      }),
    );
    renderDialogs({ account: account(), kind: "regenerate" });

    await userEvent.click(
      screen.getByRole("button", { name: "Regenerate secret" }),
    );

    expect(
      await screen.findByText(/platform service account no longer exists/u),
    ).toBeTruthy();
  });

  it.each([
    ["applied", "Platform service account fleet-bot disabled"],
    ["accepted", "Disabling fleet-bot was accepted"],
  ] as const)("reports a disable that is %s", async (outcome, text) => {
    operations.disablePlatformServiceAccount.mockResolvedValue({
      account: account(),
      outcome,
    });
    renderDialogs({ account: account(), kind: "disable" });

    await userEvent.click(screen.getByRole("button", { name: "Disable" }));

    expect(await screen.findByText(text)).toBeTruthy();
  });

  it("explains a 404 on disable", async () => {
    operations.disablePlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("not-found", {
        statusCode: 404,
      }),
    );
    renderDialogs({ account: account(), kind: "disable" });

    await userEvent.click(screen.getByRole("button", { name: "Disable" }));

    expect(
      await screen.findByText(/platform service account no longer exists/u),
    ).toBeTruthy();
  });
});

describe("delete", () => {
  it("blocks deletion while the account is a sole owner", async () => {
    operations.listPlatformServiceAccountGateways.mockResolvedValue(
      gatewayPage(
        [{ id: "gw-1", name: "gw-ci", role: "owner", soleOwner: true }],
        1,
        1,
      ),
    );
    renderDialogs({ account: account(), kind: "delete" });

    expect(
      await screen.findByText(/fleet-bot is the only owner of 2 gateways/u),
    ).toBeTruthy();
    expect(screen.getByText("gw-ci")).toBeTruthy();
    expect(screen.getByText("1 gateway is not viewable to you.")).toBeTruthy();
    expect(screen.getByText(/ask a platform admin/u)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
    expect(operations.listPlatformServiceAccountGateways).toHaveBeenCalledWith(
      "psa-1",
      { page: 1, size: 20, soleOwner: true },
      expect.anything(),
    );
  });

  it("warns about lost gateway access", async () => {
    operations.listPlatformServiceAccountGateways
      .mockResolvedValueOnce(gatewayPage([], 0, 0))
      .mockResolvedValueOnce(
        gatewayPage(
          [
            { id: "gw-2", name: "gw-team", role: "user", soleOwner: false },
            {
              id: "gw-3",
              name: "payments-gateway",
              role: "admin",
              soleOwner: false,
            },
          ],
          2,
          2,
        ),
      );
    renderDialogs({
      account: account({ name: "release-pipeline" }),
      kind: "delete",
    });

    expect(
      await screen.findByText("release-pipeline loses access to 4 gateways"),
    ).toBeTruthy();
    const table = screen.getByRole("grid", {
      name: "Gateways of release-pipeline",
    });
    expect(within(table).getByText("gw-team")).toBeTruthy();
    expect(within(table).getByText("User")).toBeTruthy();
    expect(within(table).getByText("Admin")).toBeTruthy();
    expect(
      screen.getByText("2 gateways are not viewable to you."),
    ).toBeTruthy();
  });

  it("deletes after a plain confirmation", async () => {
    operations.listPlatformServiceAccountGateways.mockResolvedValue(
      gatewayPage([], 0, 0),
    );
    operations.deletePlatformServiceAccount.mockResolvedValue("deleted");
    const { onClose } = renderDialogs({
      account: account({ name: "nightly-eval-runner" }),
      kind: "delete",
    });

    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );

    expect(
      await screen.findByText(
        "Platform service account nightly-eval-runner deleted",
      ),
    ).toBeTruthy();
    expect(onClose).toHaveBeenCalledWith("deleted");
  });

  it("rebuilds the blocked content from a 409 refusal", async () => {
    operations.listPlatformServiceAccountGateways
      .mockResolvedValueOnce(gatewayPage([], 0, 0))
      .mockResolvedValueOnce(
        gatewayPage(
          [{ id: "gw-2", name: "gw-team", role: "user", soleOwner: false }],
          1,
          0,
        ),
      );
    operations.deletePlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("conflicted", {
        code: "service_account_sole_gateway_owner",
        soleOwnerRefusal: { gatewayIds: ["gw-2", "gw-9"], hiddenCount: 0 },
        statusCode: 409,
      }),
    );
    renderDialogs({
      account: account({ name: "release-pipeline" }),
      kind: "delete",
    });

    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );

    expect(
      await screen.findByText("release-pipeline can't be deleted yet"),
    ).toBeTruthy();
    expect(screen.getByText("gw-team")).toBeTruthy();
    expect(screen.getByText("gw-9")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
  });

  it("keeps the modal open with a retry after a 503", async () => {
    operations.listPlatformServiceAccountGateways.mockResolvedValue(
      gatewayPage([], 0, 0),
    );
    operations.deletePlatformServiceAccount.mockRejectedValue(
      new PlatformServiceAccountOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    const { onClose } = renderDialogs({ account: account(), kind: "delete" });

    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );

    expect(await screen.findByText("Nothing was deleted")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("offers a retry when a check fails", async () => {
    operations.listPlatformServiceAccountGateways.mockRejectedValueOnce(
      new PlatformServiceAccountOperationError("denied", { statusCode: 403 }),
    );
    renderDialogs({ account: account(), kind: "delete" });

    expect(
      await screen.findByText("Couldn't check the gateways of this account"),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
    operations.listPlatformServiceAccountGateways.mockResolvedValue(
      gatewayPage([], 0, 0),
    );
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(await screen.findByRole("button", { name: "Delete" })).toBeTruthy();
  });
});

describe("repository-managed accounts", () => {
  const repositoryAccount = account({
    federatedCredentials: [
      {
        name: "fullsend-main",
        provider: "github-actions",
        subject: [{ key: "repository", value: "openshift-online/hypershell" }],
      },
    ],
    name: "fullsend-hosted",
    repositoryId: "repo-1",
    repositoryUrl: "https://github.com/openshift-online/hypershell",
  });

  function managedRefusal() {
    return new PlatformServiceAccountOperationError("conflicted", {
      code: "service_account_managed_by_repository",
      statusCode: 409,
    });
  }

  // Verifies: WEB-PSA-25.07, WEB-PSA-14
  it("uses the repository content in the Disable modal", async () => {
    operations.disablePlatformServiceAccount.mockResolvedValue({
      account: repositoryAccount,
      outcome: "applied",
    });
    renderDialogs({ account: repositoryAccount, kind: "disable" });

    const modal = screen.getByRole("dialog");
    expect(
      within(modal).getByText(
        /CI runs of the declaring repository get no new tokens for it/u,
      ),
    ).toBeTruthy();
    expect(
      within(modal).getByText(
        /Its owners, gateway access, and federated credentials stay unchanged/u,
      ),
    ).toBeTruthy();
    expect(
      within(modal).getByText(/The repository import doesn't enable it again/u),
    ).toBeTruthy();
    expect(modal.textContent).not.toMatch(/secret/u);
    await userEvent.click(
      within(modal).getByRole("button", { name: "Disable" }),
    );
    expect(
      await screen.findByText(
        "Platform service account fullsend-hosted disabled",
      ),
    ).toBeTruthy();
  });

  // Verifies: WEB-PSA-25.06, WEB-PSA-14
  it("keeps the client secret statement for a REST-created account", () => {
    renderDialogs({ account: account(), kind: "disable" });

    expect(screen.getByText(/client secret stay unchanged/u)).toBeTruthy();
    expect(screen.queryByText(/federated credentials/u)).toBeNull();
  });

  // Verifies: WEB-PSA-25.05
  it("explains a managed refusal of an edit and refreshes the account", async () => {
    operations.updatePlatformServiceAccount.mockRejectedValue(managedRefusal());
    const { onClose, queryClient } = renderDialogs({
      account: account(),
      kind: "edit",
    });
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");

    await userEvent.type(
      screen.getByRole("textbox", { name: "Description" }),
      " updated",
    );
    await userEvent.click(screen.getByRole("button", { name: "Save" }));

    expect(
      await screen.findByText(
        /This account is managed by its repository, so this change isn't allowed here/u,
      ),
    ).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
    expect(invalidate).toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-25.05
  it("explains a managed refusal of a delete", async () => {
    operations.listPlatformServiceAccountGateways.mockResolvedValue(
      gatewayPage([], 0, 0),
    );
    operations.deletePlatformServiceAccount.mockRejectedValue(managedRefusal());
    const { onClose, queryClient } = renderDialogs({
      account: account(),
      kind: "delete",
    });
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");

    await userEvent.click(
      await screen.findByRole("button", { name: "Delete" }),
    );

    expect(
      await screen.findByText(/This account is managed by its repository/u),
    ).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
    expect(invalidate).toHaveBeenCalled();
  });

  // Verifies: WEB-PSA-25
  it("explains a federation-only refusal of a regenerate", async () => {
    operations.regeneratePlatformServiceAccountSecret.mockRejectedValue(
      new PlatformServiceAccountOperationError("conflicted", {
        code: "service_account_federation_only",
        statusCode: 409,
      }),
    );
    const { queryClient } = renderDialogs({
      account: account(),
      kind: "regenerate",
    });
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");

    await userEvent.click(
      screen.getByRole("button", { name: "Regenerate secret" }),
    );

    expect(
      await screen.findByText(
        "This account is managed by its repository and has no client secret. CI uses its federated credentials.",
      ),
    ).toBeTruthy();
    expect(invalidate).toHaveBeenCalled();
    expect(
      screen.queryByRole("heading", { name: /New client secret/u }),
    ).toBeNull();
  });
});
