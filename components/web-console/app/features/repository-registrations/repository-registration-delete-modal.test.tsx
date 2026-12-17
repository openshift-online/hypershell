import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState } from "react";
import { IntlProvider } from "react-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  defaultRepositoryRegistrationListRequest,
  RepositoryRegistrationOperationError,
  type RepositoryImportedResources,
  type RepositoryRegistration,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import {
  deletableRepositoryRegistration,
  importedResourcesWithoutSourceFile,
  noImportedResources,
  refusedImportedResources,
  someImportedResources,
} from "./fixtures/repository-registration-fixtures";
import {
  RepositoryRegistrationDeleteModal,
  repositoryDeleteFieldId,
  type RepositoryRegistrationDeleteModalProps,
} from "./repository-registration-delete-modal";
import { repositoryRegistrationQueryKeys } from "./repository-registration-query-keys";
import { RepositoryRegistrationToastProvider } from "./repository-registration-toasts";
import { RepositoryRegistrationOperationsContext } from "./use-repository-registrations";

vi.mock("../../composition/repository-registration-composition", () => ({
  repositoryRegistrationOperations: {},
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

function withImpact(
  impact: RepositoryImportedResources | undefined,
  overrides: Partial<RepositoryRegistration> = {},
) {
  const repository = deletableRepositoryRegistration(impact, overrides);
  operations.getRepositoryRegistration.mockResolvedValue(repository);
  return repository;
}

/**
 * Opens the modal as the collection and detail pages do: the host unmounts it
 * when it closes, so a closed modal no longer observes the detail query.
 */
function ModalHost({
  onClose,
  ...props
}: RepositoryRegistrationDeleteModalProps) {
  const [isOpen, setIsOpen] = useState(true);
  if (!isOpen) {
    return null;
  }
  return (
    <RepositoryRegistrationDeleteModal
      {...props}
      onClose={(reason) => {
        onClose(reason);
        setIsOpen(false);
      }}
    />
  );
}

function renderModal(
  repository: RepositoryRegistration,
  props: Partial<RepositoryRegistrationDeleteModalProps> = {},
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const onClose = vi.fn();
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <QueryClientProvider client={queryClient}>
        <RepositoryRegistrationOperationsContext.Provider value={operations}>
          <RepositoryRegistrationToastProvider>
            <ModalHost
              entryPoint="row"
              onClose={onClose}
              repository={repository}
              {...props}
            />
          </RepositoryRegistrationToastProvider>
        </RepositoryRegistrationOperationsContext.Provider>
      </QueryClientProvider>
    </IntlProvider>,
  );
  return { onClose, queryClient };
}

async function openDialog() {
  return screen.findByRole("dialog", {
    name: /Permanently delete registration payments\?/u,
  });
}

/** The confirm action: the danger button, not the impact retry link. */
function confirmButton(dialog: HTMLElement) {
  const button = within(dialog)
    .getAllByRole("button", { name: /^(Delete|Try again)$/u })
    .find((candidate) => candidate.classList.contains("pf-m-danger"));
  if (button === undefined) {
    throw new Error("The confirm action is missing");
  }
  return button;
}

function isAriaDisabled(button: HTMLElement) {
  return button.getAttribute("aria-disabled") === "true";
}

async function confirmSingle() {
  const dialog = await openDialog();
  await within(dialog).findByText(/removes only the registration/u);
  await userEvent.click(confirmButton(dialog));
  return dialog;
}

beforeEach(() => {
  vi.clearAllMocks();
  // Some tests leave the detail read in flight; start each one clean.
  operations.getRepositoryRegistration.mockReset();
  operations.deleteRepositoryRegistration.mockResolvedValue(undefined);
});

describe("RepositoryRegistrationDeleteModal source files", () => {
  const commit = "4f2c9e1b7a3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e";
  const base = "https://github.com/acme/payments";

  function resourceItem(dialog: HTMLElement, name: string): HTMLElement {
    const item = within(dialog).getByText(name).closest("li");
    if (item === null) {
      throw new Error(`The list item of ${name} is missing`);
    }
    return item;
  }

  // Verifies: WEB-REPO-15.07, WEB-UIEX-10.01
  it("follows each named resource with its declaring file", async () => {
    const repository = withImpact(someImportedResources);
    renderModal(repository);
    const dialog = await openDialog();
    await within(dialog).findByText(
      "The 18 resources imported from this repository are removed:",
    );

    const gateway = resourceItem(dialog, "payments-gw-1");
    expect(
      within(gateway).getByText(".hypershell/gateways/payments-gw-1.yaml"),
    ).toBeTruthy();
    const view = within(gateway).getByRole("link", {
      name: "View file .hypershell/gateways/payments-gw-1.yaml in the repository (opens in a new tab)",
    });
    expect(view.getAttribute("href")).toBe(
      `${base}/blob/${commit}/.hypershell/gateways/payments-gw-1.yaml`,
    );
    expect(view.getAttribute("target")).toBe("_blank");
    const edit = within(gateway).getByRole("link", {
      name: "Edit file .hypershell/gateways/payments-gw-1.yaml in the repository (opens in a new tab)",
    });
    expect(edit.getAttribute("href")).toBe(
      `${base}/edit/main/.hypershell/gateways/payments-gw-1.yaml`,
    );
    const account = resourceItem(dialog, "payments-ci");
    expect(
      within(account).getByText(".hypershell/platform/payments-ci-psa.yaml"),
    ).toBeTruthy();
    // The typed confirmation is unchanged, and only the detail is read.
    expect(
      within(dialog).getByRole("textbox", {
        name: "Type the repository path to confirm",
      }),
    ).toBeTruthy();
    expect(operations.getRepositoryRegistration).toHaveBeenCalledTimes(1);
    expect(operations.listRepositoryRegistrations).not.toHaveBeenCalled();
    expect(
      operations.findVerifiedRepositoryRegistration,
    ).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-15.07, WEB-UIEX-10.02
  it("links the import root of a resource that no file declares", async () => {
    const repository = withImpact(importedResourcesWithoutSourceFile);
    renderModal(repository);
    const dialog = await openDialog();
    await within(dialog).findByText(
      "The 18 resources imported from this repository are removed:",
    );

    const account = resourceItem(dialog, "payments-ci");
    expect(
      within(account).getByText(/No file of the repository declares this/u),
    ).toBeTruthy();
    const root = within(account).getByRole("link", {
      name: "View import root .hypershell in the repository (opens in a new tab)",
    });
    expect(root.getAttribute("href")).toBe(
      `${base}/tree/${commit}/.hypershell`,
    );
    expect(
      within(account).queryByRole("link", { name: /Edit file/u }),
    ).toBeNull();
  });

  // Verifies: WEB-REPO-15.07
  it("shows a name without a source entry as text only", async () => {
    const repository = withImpact({ ...someImportedResources, sources: [] });
    renderModal(repository);
    const dialog = await openDialog();
    await within(dialog).findByText(
      "The 18 resources imported from this repository are removed:",
    );

    expect(within(dialog).getByText("payments-gw-1")).toBeTruthy();
    expect(within(dialog).queryByRole("link", { name: /View/u })).toBeNull();
  });
});

describe("RepositoryRegistrationDeleteModal impact", () => {
  // Verifies: WEB-REPO-15.01, WEB-REPO-15.03, WEB-REPO-10
  it("lists the imported resources and needs the typed path", async () => {
    const repository = withImpact(someImportedResources);
    renderModal(repository);
    const dialog = await openDialog();

    expect(
      await within(dialog).findByText(
        "The 18 resources imported from this repository are removed:",
      ),
    ).toBeTruthy();
    expect(within(dialog).getByText("2 agent runtimes")).toBeTruthy();
    expect(within(dialog).getByText("12 gateways")).toBeTruthy();
    expect(within(dialog).getByText("payments-gw-10")).toBeTruthy();
    expect(within(dialog).getByText("and 2 more gateways")).toBeTruthy();
    expect(within(dialog).getByText("payments-ci")).toBeTruthy();

    const field = within(dialog).getByRole("textbox", {
      name: "Type the repository path to confirm",
    });
    await waitFor(() => {
      expect(document.activeElement?.id).toBe(repositoryDeleteFieldId);
    });
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledTimes(1);
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledWith(
      "row",
      "typed",
    );

    await userEvent.type(field, "Acme/Payments");
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
    await userEvent.clear(field);
    await userEvent.type(field, "  acme/payments ");
    expect(isAriaDisabled(confirmButton(dialog))).toBe(false);
  });

  // Verifies: WEB-REPO-15.02
  it("needs one confirm action when nothing else stops", async () => {
    const repository = withImpact(noImportedResources);
    renderModal(repository);
    const dialog = await openDialog();
    await within(dialog).findByText(/removes only the registration/u);
    expect(within(dialog).queryByRole("textbox")).toBeNull();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(false);
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledWith(
      "row",
      "single",
    );
  });

  // Verifies: WEB-REPO-15.04, WEB-REPO-15.05
  it.each([
    ["observe", /keeps working now/u, false],
    ["enforce", /is refused and stops working/u, true],
  ] as const)(
    "explains a linked CI trust in the mode %s",
    async (mode, text, typed) => {
      const repository = withImpact(
        { ...noImportedResources, registeredCiTrusts: 1 },
        { verificationMode: mode },
      );
      renderModal(repository);
      const dialog = await openDialog();
      expect(await within(dialog).findByText(text)).toBeTruthy();
      expect(within(dialog).queryByRole("textbox") !== null).toBe(typed);
    },
  );

  // Verifies: WEB-REPO-15
  it("needs the typed path when the impact is unknown", async () => {
    const repository = withImpact(undefined);
    renderModal(repository);
    const dialog = await openDialog();
    expect(
      await within(dialog).findByText(
        "The console cannot tell which imported resources the delete removes.",
      ),
    ).toBeTruthy();
    expect(within(dialog).getByRole("textbox")).toBeTruthy();
  });

  // Verifies: WEB-REPO-15.06
  it("refuses before confirm and shows delete_refusal as text", async () => {
    const repository = withImpact({
      ...refusedImportedResources,
      deleteRefusal: "<b>payments</b> is referenced by reviewer (ar-1).",
    });
    renderModal(repository);
    const dialog = await openDialog();
    expect(
      await within(dialog).findByText(
        "<b>payments</b> is referenced by reviewer (ar-1).",
      ),
    ).toBeTruthy();
    expect(dialog.querySelector("b")).toBeNull();
    expect(
      within(dialog).getByText(
        "payments cannot be deleted now because it is in use",
      ),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
    expect(within(dialog).queryByRole("textbox")).toBeNull();
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledWith(
      "row",
      "refused",
    );
  });

  // Verifies: WEB-REPO-15.03
  it("shows a named spinner with confirm disabled while the impact loads", async () => {
    operations.getRepositoryRegistration.mockReturnValue(
      new Promise<never>(() => undefined),
    );
    renderModal(deletableRepositoryRegistration(noImportedResources));
    const dialog = await openDialog();
    expect(
      within(dialog).getByRole("progressbar", {
        name: "Loading what the delete removes",
      }),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
    expect(operations.recordRepositoryDeleteRequested).not.toHaveBeenCalled();
  });

  // Verifies: WEB-REPO-15.03
  it("shows a danger alert with retry when the impact fails to load", async () => {
    // The detail query retries once (WEB-REPO-08), so the read fails twice.
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    const repository = deletableRepositoryRegistration(noImportedResources);
    renderModal(repository);
    const dialog = await openDialog();
    expect(
      await within(dialog).findByText(
        "Could not load what the delete removes",
        {},
        { timeout: 4_000 },
      ),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
    operations.getRepositoryRegistration.mockResolvedValue(repository);

    await userEvent.click(
      within(dialog).getByRole("button", { name: "Try again" }),
    );

    expect(
      await within(dialog).findByText(/removes only the registration/u),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(false);
  });

  // Verifies: WEB-REPO-15
  it("keeps confirm disabled while the impact fails to load", async () => {
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        statusCode: 503,
      }),
    );
    renderModal(deletableRepositoryRegistration(undefined));
    const dialog = await openDialog();
    expect(
      await within(dialog).findByText(
        "Could not load what the delete removes",
        {},
        { timeout: 4_000 },
      ),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledWith(
      "row",
      "unavailable",
    );
  });
});

describe("RepositoryRegistrationDeleteModal results", () => {
  // Verifies: WEB-REPO-16.01, WEB-REPO-08
  it("closes, shows a success toast, and forgets the detail after 204", async () => {
    const repository = withImpact(someImportedResources);
    const { onClose, queryClient } = renderModal(repository);
    const dialog = await openDialog();
    const field = await within(dialog).findByRole("textbox");
    await userEvent.type(field, "acme/payments");
    const readsBeforeDelete =
      operations.getRepositoryRegistration.mock.calls.length;
    await userEvent.click(confirmButton(dialog));

    await waitFor(() => {
      expect(onClose).toHaveBeenCalledWith("deleted");
    });
    expect(
      await screen.findByText("Registration payments deleted"),
    ).toBeTruthy();
    expect(
      screen.getByText("Its imported resources were removed."),
    ).toBeTruthy();
    await waitFor(() => {
      expect(
        queryClient.getQueryState(
          repositoryRegistrationQueryKeys.detail(repository.id),
        ),
      ).toBeUndefined();
    });
    // The deleted registration is not read again (WEB-REPO-08).
    expect(operations.getRepositoryRegistration.mock.calls.length).toBe(
      readsBeforeDelete,
    );
  });

  // Verifies: WEB-REPO-16
  it("hands the toast to onDeleted instead of the toast group", async () => {
    const repository = withImpact(noImportedResources);
    const onDeleted = vi.fn(() => Promise.resolve());
    const { onClose } = renderModal(repository, {
      entryPoint: "detail",
      onDeleted,
    });
    await confirmSingle();
    await waitFor(() => {
      expect(onClose).toHaveBeenCalledWith("deleted");
    });
    expect(onDeleted).toHaveBeenCalledWith({
      title: "Registration payments deleted",
      variant: "success",
    });
    expect(screen.queryByText("Registration payments deleted")).toBeNull();
  });

  // Verifies: WEB-REPO-16
  it("treats 404 as already deleted", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("not-found", {
        statusCode: 404,
      }),
    );
    const { onClose, queryClient } = renderModal(repository);
    const listKey = repositoryRegistrationQueryKeys.list(
      defaultRepositoryRegistrationListRequest,
    );
    queryClient.setQueryData(listKey, {
      items: [repository],
      page: 1,
      size: 20,
      total: 1,
    });
    const dialog = await openDialog();
    await within(dialog).findByText(/removes only the registration/u);
    const readsBeforeDelete =
      operations.getRepositoryRegistration.mock.calls.length;
    await userEvent.click(confirmButton(dialog));
    expect(
      await screen.findByText("Registration payments was already deleted"),
    ).toBeTruthy();
    expect(onClose).toHaveBeenCalledWith("deleted");
    await waitFor(() => {
      expect(queryClient.getQueryState(listKey)?.isInvalidated).toBe(true);
    });
    await waitFor(() => {
      expect(
        queryClient.getQueryState(
          repositoryRegistrationQueryKeys.detail(repository.id),
        ),
      ).toBeUndefined();
    });
    // The deleted registration is not read again (WEB-REPO-08).
    expect(operations.getRepositoryRegistration.mock.calls.length).toBe(
      readsBeforeDelete,
    );
  });

  // Verifies: WEB-REPO-16
  it("keeps the modal open for in use and shows the reason as text", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("conflicted", {
        code: "repository_in_use",
        detail: "<img src=x> payments is referenced by reviewer (ar-1).",
        statusCode: 409,
      }),
    );
    const { onClose } = renderModal(repository);
    const dialog = await confirmSingle();
    expect(
      await within(dialog).findByText(
        "payments was not deleted because it is in use",
      ),
    ).toBeTruthy();
    expect(
      within(dialog).getByText(
        "<img src=x> payments is referenced by reviewer (ar-1).",
      ),
    ).toBeTruthy();
    expect(dialog.querySelector("img")).toBeNull();
    expect(within(dialog).getByText("Nothing changed.")).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
    expect(onClose).not.toHaveBeenCalled();
    // The detail refetches, so its impact is current (WEB-REPO-08).
    await waitFor(() => {
      expect(
        operations.getRepositoryRegistration.mock.calls.length,
      ).toBeGreaterThanOrEqual(2);
    });
  });

  // Verifies: WEB-REPO-16
  it("keeps the modal open for 403", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("denied", { statusCode: 403 }),
    );
    renderModal(repository);
    const dialog = await confirmSingle();
    expect(
      await within(dialog).findByText("payments was not deleted"),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
  });

  // Verifies: WEB-REPO-16
  it("keeps the confirmation kind after 403 when the refetch reads no impact", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("denied", { statusCode: 403 }),
    );
    renderModal(repository);
    const dialog = await openDialog();
    await within(dialog).findByText(/removes only the registration/u);
    // A user who may no longer delete reads the registration without its
    // impact, which alone would ask for the typed path.
    const reads = operations.getRepositoryRegistration.mock.calls.length;
    operations.getRepositoryRegistration.mockResolvedValue(
      deletableRepositoryRegistration(undefined),
    );
    await userEvent.click(confirmButton(dialog));
    expect(
      await within(dialog).findByText("payments was not deleted"),
    ).toBeTruthy();
    await waitFor(() => {
      expect(
        operations.getRepositoryRegistration.mock.calls.length,
      ).toBeGreaterThan(reads);
    });
    await waitFor(() => {
      expect(
        within(dialog).queryByText(/removes only the registration/u),
      ).toBeNull();
    });
    expect(within(dialog).queryByRole("textbox")).toBeNull();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(true);
  });

  // Verifies: WEB-REPO-16
  it("treats a 404 refetch after no response as already deleted", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        noResponse: true,
      }),
    );
    const { onClose } = renderModal(repository);
    const dialog = await openDialog();
    await within(dialog).findByText(/removes only the registration/u);
    operations.getRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("not-found", {
        statusCode: 404,
      }),
    );
    await userEvent.click(confirmButton(dialog));
    expect(
      await screen.findByText("Registration payments was already deleted"),
    ).toBeTruthy();
    expect(onClose).toHaveBeenCalledWith("deleted");
    expect(operations.deleteRepositoryRegistration).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-REPO-16.05
  it("keeps the typed entry and offers Try again after an incomplete delete", async () => {
    const repository = withImpact(someImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValueOnce(
      new RepositoryRegistrationOperationError("unavailable", {
        code: "repository_delete_incomplete",
        statusCode: 503,
      }),
    );
    renderModal(repository);
    const dialog = await openDialog();
    const field = await within(dialog).findByRole("textbox");
    await userEvent.type(field, "acme/payments");
    // The refetch after the result stays in flight: the modal keeps the
    // impact, the field, and the retry (WEB-REPO-08, WEB-REPO-16).
    operations.getRepositoryRegistration.mockReturnValue(
      new Promise<never>(() => undefined),
    );
    await userEvent.click(confirmButton(dialog));

    expect(
      await within(dialog).findByText(/possibly removed some/u),
    ).toBeTruthy();
    await waitFor(() => {
      expect(
        operations.getRepositoryRegistration.mock.calls.length,
      ).toBeGreaterThanOrEqual(2);
    });
    expect(within(dialog).getByRole("textbox")).toBe(field);
    expect((field as HTMLInputElement).value).toBe("acme/payments");
    const retry = confirmButton(dialog);
    expect(retry.textContent).toBe("Try again");
    expect(isAriaDisabled(retry)).toBe(false);

    await userEvent.click(retry);
    await waitFor(() => {
      expect(operations.deleteRepositoryRegistration).toHaveBeenCalledTimes(2);
    });
  });

  // Verifies: WEB-REPO-16
  it("offers Try again after an incomplete delete", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValueOnce(
      new RepositoryRegistrationOperationError("unavailable", {
        code: "repository_delete_incomplete",
        detail: "gateway payments-gw-1 could not be removed",
        statusCode: 503,
      }),
    );
    renderModal(repository);
    const dialog = await confirmSingle();
    expect(
      await within(dialog).findByText(/possibly removed some/u),
    ).toBeTruthy();
    expect(
      within(dialog).getByText("gateway payments-gw-1 could not be removed"),
    ).toBeTruthy();
    const retry = within(dialog).getByRole("button", { name: "Try again" });
    expect(isAriaDisabled(retry)).toBe(false);
  });

  // Verifies: WEB-REPO-16
  it("says the outcome is unknown when no response arrives", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        noResponse: true,
      }),
    );
    renderModal(repository);
    const dialog = await openDialog();
    await within(dialog).findByText(/removes only the registration/u);
    // The refetch after the result stays in flight; confirm stays available.
    operations.getRepositoryRegistration.mockReturnValue(
      new Promise<never>(() => undefined),
    );
    await userEvent.click(confirmButton(dialog));
    expect(
      await within(dialog).findByText("The outcome is unknown"),
    ).toBeTruthy();
    await waitFor(() => {
      expect(
        operations.getRepositoryRegistration.mock.calls.length,
      ).toBeGreaterThanOrEqual(2);
    });
    expect(
      within(dialog).getByText(/removes only the registration/u),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(false);
  });

  // Verifies: WEB-REPO-16.05
  it("reports any other failure as a failed request", async () => {
    const repository = withImpact(noImportedResources);
    operations.deleteRepositoryRegistration.mockRejectedValue(
      new RepositoryRegistrationOperationError("unavailable", {
        code: "session_store_unavailable",
        statusCode: 503,
      }),
    );
    renderModal(repository);
    const dialog = await confirmSingle();
    expect(
      await within(dialog).findByText("The delete request failed"),
    ).toBeTruthy();
    expect(
      within(dialog).getByText("payments was not deleted. Try again."),
    ).toBeTruthy();
    expect(within(dialog).queryByText(/possibly removed some/u)).toBeNull();
    expect(confirmButton(dialog).textContent).toBe("Try again");
  });
});
