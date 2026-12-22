import {
  Alert,
  AlertActionLink,
  Button,
  Form,
  FormGroup,
  FormHelperText,
  HelperText,
  HelperTextItem,
  MenuToggle,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
  Select,
  SelectList,
  SelectOption,
  Stack,
  StackItem,
  TextInputGroup,
  TextInputGroupMain,
  TextInputGroupUtilities,
  type MenuToggleElement,
} from "@patternfly/react-core";
import { TimesIcon } from "@patternfly/react-icons";
import {
  useDialogTypeahead,
  type DialogTypeaheadOption,
} from "@openshift-online/hypershell-gateway-management-ui";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";
import { useIntl, type IntlShape } from "react-intl";
import { useNavigate } from "react-router";

import {
  boundPlatformServiceAccountSearch,
  platformServiceAccountOwnerLimit,
  platformServiceAccountSearchMaxLength,
  type PlatformServiceAccount,
  type PlatformServiceAccountDirectoryUser,
  type PlatformServiceAccountOwner,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  hasPlatformServiceAccountErrorCode,
  platformServiceAccountError,
  platformServiceAccountManagedByRepositoryCode,
} from "./platform-service-account-errors";
import { platformServiceAccountOwnerMessages as messages } from "./platform-service-account-owner-messages";
import { platformServiceAccountQueryKeys } from "./platform-service-account-query-keys";
import { PlatformServiceAccountSourceFile } from "./platform-service-account-source-file";
import {
  usePlatformServiceAccountToasts,
  type PlatformServiceAccountToastNavigationState,
} from "./platform-service-account-toasts";
import { platformServiceAccountsMessages as sharedMessages } from "./platform-service-accounts-messages";
import {
  usePlatformServiceAccountOwnerDirectory,
  usePlatformServiceAccountOwnerMutations,
} from "./use-platform-service-account-detail";
import { useForgetPlatformServiceAccount } from "./use-platform-service-account-mutations";

const loadingValue = "__loading__";
const noResultsValue = "__no-results__";
const personInputId = "platform-service-account-owner-person";

/** The display name of a person: the name, or the username without one. */
export function platformServiceAccountPersonName(person: {
  name?: string;
  username: string;
}): string {
  return person.name?.trim() ? person.name : person.username;
}

interface OwnerFailure {
  /** True when the account no longer exists (404 other than user_not_found). */
  accountGone: boolean;
  message: string;
  /** True when the failure offers a retry (directory not available). */
  retryable: boolean;
}

/** The Add owner response mapping (WEB-PSA-19). */
function addOwnerFailure(intl: IntlShape, error: unknown): OwnerFailure {
  const failure = platformServiceAccountError(error);
  const result = (message: string, extra: Partial<OwnerFailure> = {}) => ({
    accountGone: false,
    message,
    retryable: false,
    ...extra,
  });
  if (!failure) {
    return result(intl.formatMessage(messages.addError));
  }
  switch (failure.kind) {
    case "invalid":
      return result(
        failure.reason ?? intl.formatMessage(messages.serviceAccountCannotOwn),
      );
    case "not-found":
      return failure.code === "user_not_found"
        ? result(intl.formatMessage(messages.userNotFound))
        : result(intl.formatMessage(sharedMessages.accountGone), {
            accountGone: true,
          });
    case "conflicted":
      if (failure.code === platformServiceAccountManagedByRepositoryCode) {
        return result(
          intl.formatMessage(sharedMessages.repositoryManagedRefusal),
        );
      }
      return failure.code === "service_account_owner_limit"
        ? result(
            intl.formatMessage(messages.ownerLimitError, {
              limit: platformServiceAccountOwnerLimit,
            }),
          )
        : result(intl.formatMessage(messages.addError));
    case "unavailable":
      return result(intl.formatMessage(messages.directoryUnavailable), {
        retryable: true,
      });
    case "denied":
      return result(intl.formatMessage(sharedMessages.deniedOperation));
    default:
      return result(intl.formatMessage(messages.addError));
  }
}

function DirectoryTypeahead({
  accountId,
  helperTextId,
  onSelect,
  selected,
}: {
  accountId: string;
  /** The id of the helper text that describes the input. */
  helperTextId: string;
  onSelect: (user: PlatformServiceAccountDirectoryUser | undefined) => void;
  selected: PlatformServiceAccountDirectoryUser | undefined;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const [inputValue, setInputValue] = useState("");
  const [searchValue, setSearchValue] = useState("");
  const { isSearchPending, query } = usePlatformServiceAccountOwnerDirectory(
    accountId,
    searchValue,
    true,
  );
  const candidates = isSearchPending ? [] : (query.data ?? []);
  const showLoading = isSearchPending || query.isPending;
  const showNoResults =
    !showLoading && candidates.length === 0 && !query.isError;

  const choose = (username: string) => {
    const match = candidates.find(
      (candidate) => candidate.username === username,
    );
    if (!match) {
      return;
    }
    onSelect(match);
    setInputValue(platformServiceAccountPersonName(match));
    setSearchValue("");
    setIsOpen(false);
  };

  const typeaheadOptions: DialogTypeaheadOption[] = showLoading
    ? [{ key: loadingValue, kind: "status" }]
    : showNoResults
      ? [{ key: noResultsValue, kind: "status" }]
      : candidates.map((candidate) => ({ key: candidate.username }));
  // The shared dialog typeahead behavior (WEB-UIEX-09, WEB-PSA-23): keyboard
  // selection, and the menu rendered next to the dialog, where screen readers
  // can reach the people it lists and the dialog does not clip them.
  const typeahead = useDialogTypeahead({
    inputId: personInputId,
    isOpen,
    onChoose: choose,
    onOpenChange: setIsOpen,
    options: typeaheadOptions,
  });

  const toggle = (toggleRef: React.Ref<MenuToggleElement>) => (
    <MenuToggle
      aria-label={intl.formatMessage(messages.personLabel)}
      isExpanded={isOpen}
      isFullWidth
      onClick={() => {
        setIsOpen((open) => !open);
      }}
      ref={toggleRef}
      variant="typeahead"
    >
      <TextInputGroup isPlain>
        <TextInputGroupMain
          aria-label={intl.formatMessage(messages.personLabel)}
          inputId={personInputId}
          inputProps={{
            ...typeahead.inputProps,
            "aria-autocomplete": "list",
            "aria-busy": isSearchPending || query.isFetching,
            "aria-describedby": helperTextId,
            "aria-required": true,
            autoComplete: "off",
            maxLength: platformServiceAccountSearchMaxLength,
          }}
          isExpanded={isOpen}
          onChange={(_event, value) => {
            // The search is bounded so the directory request URL stays
            // shorter than 2 KiB (UIS-PERF-02 rule 1).
            const bounded = boundPlatformServiceAccountSearch(value);
            setInputValue(bounded);
            setSearchValue(bounded);
            onSelect(undefined);
            setIsOpen(true);
          }}
          onClick={() => {
            setIsOpen(true);
          }}
          placeholder={intl.formatMessage(messages.personPlaceholder)}
          role="combobox"
          value={inputValue}
        />
        {inputValue ? (
          <TextInputGroupUtilities>
            <Button
              aria-label={intl.formatMessage(messages.directoryClear)}
              icon={<TimesIcon />}
              onClick={() => {
                setInputValue("");
                setSearchValue("");
                onSelect(undefined);
              }}
              variant="plain"
            />
          </TextInputGroupUtilities>
        ) : null}
      </TextInputGroup>
    </MenuToggle>
  );

  return (
    <Stack hasGutter>
      <StackItem>
        <Select
          {...typeahead.selectProps}
          id="platform-service-account-owner-select"
          isOpen={isOpen}
          maxMenuHeight="min(20rem, 40vh)"
          selected={selected?.username}
          toggle={toggle}
          variant="typeahead"
        >
          <SelectList id={typeahead.listId}>
            {showLoading ? (
              <SelectOption
                {...typeahead.optionProps(0)}
                isAriaDisabled
                key="loading"
                value={loadingValue}
              >
                {intl.formatMessage(messages.directoryLoading)}
              </SelectOption>
            ) : showNoResults ? (
              <SelectOption
                {...typeahead.optionProps(0)}
                isAriaDisabled
                key="no-results"
                value={noResultsValue}
              >
                {intl.formatMessage(messages.directoryNoResults)}
              </SelectOption>
            ) : (
              candidates.map((candidate, index) => (
                <SelectOption
                  {...typeahead.optionProps(index)}
                  description={candidate.username}
                  key={candidate.username}
                  value={candidate.username}
                >
                  {platformServiceAccountPersonName(candidate)}
                </SelectOption>
              ))
            )}
          </SelectList>
        </Select>
      </StackItem>
      {query.isError && !isSearchPending ? (
        <StackItem>
          <Alert
            actionLinks={
              <AlertActionLink onClick={() => void query.refetch()}>
                {intl.formatMessage(messages.retry)}
              </AlertActionLink>
            }
            isInline
            title={intl.formatMessage(messages.directoryError)}
            variant="warning"
          />
        </StackItem>
      ) : null}
    </Stack>
  );
}

/** Add owner (WEB-PSA-19): a typeahead over the owner directory. */
export function AddPlatformServiceAccountOwnerDialog({
  account,
  onClose,
}: {
  account: PlatformServiceAccount;
  onClose: () => void;
}) {
  const intl = useIntl();
  const titleId = useId();
  const personHelperId = useId();
  const queryClient = useQueryClient();
  const pushToast = usePlatformServiceAccountToasts();
  const { add } = usePlatformServiceAccountOwnerMutations(account.id);
  const [selected, setSelected] = useState<
    PlatformServiceAccountDirectoryUser | undefined
  >();
  const failure = add.isError ? addOwnerFailure(intl, add.error) : undefined;

  const submit = () => {
    if (!selected) {
      return;
    }
    const personName = platformServiceAccountPersonName(selected);
    add.mutate(selected.username, {
      onError: (error) => {
        const mapped = addOwnerFailure(intl, error);
        const code = platformServiceAccountError(error)?.code;
        if (code === "service_account_owner_limit") {
          void queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.owners(account.id),
          });
        }
        if (code === platformServiceAccountManagedByRepositoryCode) {
          // Refresh the account and its owners (WEB-PSA-25).
          void queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.detail(account.id),
          });
        }
        if (mapped.accountGone) {
          void queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.lists(),
          });
        }
      },
      onSuccess: (result) => {
        pushToast(
          result.outcome === "added"
            ? {
                title: intl.formatMessage(messages.addedToast, {
                  accountName: account.name,
                  personName,
                }),
                variant: "success",
              }
            : {
                title: intl.formatMessage(messages.alreadyOwnerToast, {
                  accountName: account.name,
                  personName,
                }),
                variant: "info",
              },
        );
        onClose();
      },
    });
  };

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen
      onClose={add.isPending ? undefined : onClose}
      variant={ModalVariant.small}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(messages.addTitle, {
          accountName: account.name,
        })}
      />
      <ModalBody>
        <Form
          id="platform-service-account-add-owner"
          onSubmit={(event) => {
            event.preventDefault();
            submit();
          }}
        >
          <FormGroup
            fieldId={personInputId}
            isRequired
            label={intl.formatMessage(messages.personLabel)}
          >
            <DirectoryTypeahead
              accountId={account.id}
              helperTextId={personHelperId}
              onSelect={(user) => {
                setSelected(user);
                add.reset();
              }}
              selected={selected}
            />
            <FormHelperText>
              <HelperText id={personHelperId}>
                {/* Add owner stays disabled until a person is selected; this
                    says what is missing (WEB-PSA-19). */}
                {selected ? null : (
                  <HelperTextItem>
                    {intl.formatMessage(messages.personRequired)}
                  </HelperTextItem>
                )}
                <HelperTextItem>
                  {intl.formatMessage(messages.personHelp)}
                </HelperTextItem>
              </HelperText>
            </FormHelperText>
          </FormGroup>
          {failure ? (
            <Alert
              actionLinks={
                failure.retryable ? (
                  <AlertActionLink onClick={submit}>
                    {intl.formatMessage(messages.retry)}
                  </AlertActionLink>
                ) : undefined
              }
              isInline
              title={failure.message}
              variant="danger"
            >
              <ManagedRefusalSourceFile account={account} error={add.error} />
            </Alert>
          ) : null}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button
          form="platform-service-account-add-owner"
          isDisabled={!selected || add.isPending}
          isLoading={add.isPending}
          spinnerAriaValueText={intl.formatMessage(messages.adding)}
          type="submit"
          variant="primary"
        >
          {intl.formatMessage(messages.submitAdd)}
        </Button>
        <Button isDisabled={add.isPending} onClick={onClose} variant="link">
          {intl.formatMessage(messages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}

/**
 * The source file links after the `409 service_account_managed_by_repository`
 * refusal (WEB-PSA-25); nothing for any other failure.
 */
function ManagedRefusalSourceFile({
  account,
  error,
}: {
  account: PlatformServiceAccount;
  error: unknown;
}) {
  return hasPlatformServiceAccountErrorCode(
    error,
    platformServiceAccountManagedByRepositoryCode,
  ) ? (
    <PlatformServiceAccountSourceFile account={account} />
  ) : null;
}

/** The Remove owner response mapping (WEB-PSA-19). */
function removeOwnerFailure(intl: IntlShape, error: unknown): string {
  const failure = platformServiceAccountError(error);
  if (failure?.kind === "denied") {
    return intl.formatMessage(sharedMessages.deniedOperation);
  }
  if (failure?.code === "service_account_last_owner") {
    return intl.formatMessage(messages.lastOwnerError);
  }
  if (failure?.code === platformServiceAccountManagedByRepositoryCode) {
    return intl.formatMessage(sharedMessages.repositoryManagedRefusal);
  }
  if (failure?.kind === "not-found") {
    return intl.formatMessage(sharedMessages.accountGone);
  }
  return intl.formatMessage(messages.removeError);
}

/**
 * Remove owner confirmation (WEB-PSA-19). Removing oneself warns first; a
 * user who is not a platform admin then goes to the collection page.
 */
export function RemovePlatformServiceAccountOwnerDialog({
  account,
  collectionHref,
  isPlatformAdmin,
  isSelf,
  onClose,
  owner,
}: {
  account: PlatformServiceAccount;
  collectionHref: string;
  isPlatformAdmin: boolean;
  isSelf: boolean;
  onClose: () => void;
  owner: PlatformServiceAccountOwner;
}) {
  const intl = useIntl();
  const titleId = useId();
  const descriptionId = useId();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const pushToast = usePlatformServiceAccountToasts();
  const { invalidate, remove } = usePlatformServiceAccountOwnerMutations(
    account.id,
  );
  const forget = useForgetPlatformServiceAccount();
  const personName = platformServiceAccountPersonName(owner);
  const values = { accountName: account.name, personName };

  const confirm = async () => {
    try {
      await remove.mutateAsync(owner.userId);
    } catch (error) {
      const failure = platformServiceAccountError(error);
      if (failure?.code === "service_account_last_owner") {
        void queryClient.invalidateQueries({
          queryKey: platformServiceAccountQueryKeys.owners(account.id),
        });
      } else if (
        failure?.code === platformServiceAccountManagedByRepositoryCode
      ) {
        // Refresh the account, its owners, and the list (WEB-PSA-25).
        void Promise.all([
          queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.lists(),
          }),
          queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.detail(account.id),
          }),
        ]);
      } else if (failure?.kind === "not-found") {
        // The API answers `404` both for a deleted account and for a person
        // who is no longer an owner, so refresh the account (whose key
        // prefixes its owners key) as well as the list (WEB-PSA-19).
        void Promise.all([
          queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.lists(),
          }),
          queryClient.invalidateQueries({
            queryKey: platformServiceAccountQueryKeys.detail(account.id),
          }),
        ]);
      }
      return;
    }
    if (isSelf && !isPlatformAdmin) {
      // The user no longer has access, so the account's queries would fail.
      // Leave first, then refresh the list without refetching the detail.
      const state: PlatformServiceAccountToastNavigationState = {
        platformServiceAccountToast: {
          title: intl.formatMessage(messages.removedSelfToast, values),
          variant: "success",
        },
      };
      await navigate(collectionHref, { state });
      void forget(account.id);
      return;
    }
    pushToast({
      title: intl.formatMessage(
        isSelf ? messages.removedSelfToast : messages.removedToast,
        values,
      ),
      variant: "success",
    });
    onClose();
    void invalidate();
  };

  return (
    <Modal
      aria-describedby={descriptionId}
      aria-labelledby={titleId}
      isOpen
      onClose={remove.isPending ? undefined : onClose}
      variant={ModalVariant.small}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(
          isSelf ? messages.removeSelfTitle : messages.removeTitle,
          values,
        )}
      />
      <ModalBody>
        <Stack hasGutter id={descriptionId}>
          <StackItem>
            {intl.formatMessage(
              isSelf ? messages.removeSelfBody : messages.removeBody,
              values,
            )}
          </StackItem>
          {isSelf && !isPlatformAdmin ? (
            <StackItem>
              {intl.formatMessage(messages.removeSelfLeavesList, values)}
            </StackItem>
          ) : null}
        </Stack>
        {remove.isError ? (
          <Alert
            isInline
            title={removeOwnerFailure(intl, remove.error)}
            variant="danger"
          >
            <ManagedRefusalSourceFile account={account} error={remove.error} />
          </Alert>
        ) : null}
      </ModalBody>
      <ModalFooter>
        <Button
          isDisabled={remove.isPending}
          isLoading={remove.isPending}
          onClick={() => {
            void confirm();
          }}
          spinnerAriaValueText={intl.formatMessage(messages.removing)}
          variant="primary"
        >
          {intl.formatMessage(messages.removeOwner)}
        </Button>
        <Button isDisabled={remove.isPending} onClick={onClose} variant="link">
          {intl.formatMessage(messages.cancel)}
        </Button>
      </ModalFooter>
    </Modal>
  );
}
