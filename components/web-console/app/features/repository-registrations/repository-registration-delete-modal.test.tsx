import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { IntlProvider } from "react-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  RepositoryRegistrationOperationError,
  type RepositoryImportedResources,
  type RepositoryRegistration,
  type RepositoryRegistrationOperations,
} from "../../application/repository-registrations/repository-registration-types";
import { englishMessages } from "../../i18n/catalog";
import {
  deletableRepositoryRegistration,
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
  getRepositoryRegistration: vi.fn<Op<"getRepositoryRegistration">>(),
  listRepositoryRegistrations: vi.fn<Op<"listRepositoryRegistrations">>(),
  recordRepositoryDeleteRequested:
    vi.fn<Op<"recordRepositoryDeleteRequested">>(),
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
            <RepositoryRegistrationDeleteModal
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

function confirmButton(dialog: HTMLElement) {
  return within(dialog).getByRole("button", { name: /^(Delete|Try again)$/u });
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
  operations.deleteRepositoryRegistration.mockResolvedValue(undefined);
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
    expect(operations.recordRepositoryDeleteRequested).toHaveBeenCalledTimes(
      1,
    );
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
      await within(dialog).findByText("Could not load what the delete removes"),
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
    const { onClose } = renderModal(repository);
    await confirmSingle();
    expect(
      await screen.findByText("Registration payments was already deleted"),
    ).toBeTruthy();
    expect(onClose).toHaveBeenCalledWith("deleted");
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
    const dialog = await confirmSingle();
    expect(
      await within(dialog).findByText("The outcome is unknown"),
    ).toBeTruthy();
    expect(isAriaDisabled(confirmButton(dialog))).toBe(false);
  });

  // Verifies: WEB-REPO-16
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
      within(dialog).getByRole("button", { name: "Try again" }),
    ).toBeTruthy();
  });
});
