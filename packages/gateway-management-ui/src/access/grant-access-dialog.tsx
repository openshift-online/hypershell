import {
  Alert,
  AlertActionLink,
  Button,
  Checkbox,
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
  Radio,
  Select,
  SelectList,
  SelectOption,
  Stack,
  StackItem,
  TextInputGroup,
  TextInputGroupMain,
  TextInputGroupUtilities,
  ToggleGroup,
  ToggleGroupItem,
  type MenuToggleElement,
} from "@patternfly/react-core";
import RhMicronsCloseIcon from "@patternfly/react-icons/dist/esm/icons/rh-microns-close-icon";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useState } from "react";
import { useIntl } from "react-intl";

import {
  defaultGatewayAccessListRequest,
  gatewayAccessPageSizes,
  GatewayOperationError,
  type GatewayAccessCapabilities,
  type GatewayAccessGrantInput,
  type GatewayAccessGrantRecord,
  type GatewayAccessListRequest,
  type GatewayAccessRole,
  type GatewayDirectoryUser,
  type GatewayGrantablePlatformServiceAccount,
} from "../application/gateway-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { messages } from "../messages";
import {
  useDialogTypeahead,
  type DialogTypeaheadOption,
} from "../shared/dialog-typeahead";
import { useDebouncedValue } from "../shared/use-debounced-value";
import {
  accessDefaultWorkspaceRefreshMilliseconds,
  accessDirectoryQueryKey,
  accessListQueryKey,
  accessListQueryRoot,
  accessSearchDebounceMilliseconds,
  accessServiceAccountLookupQueryKey,
  accessServiceAccountQueryRoot,
  pastedClientId,
} from "./access-data";
import {
  actionErrorMessage,
  assignableRoles,
  isGrantableServiceAccountStatus,
  roleDescription,
  roleLabel,
  serviceAccountGrantErrorMessage,
} from "./access-role";
import {
  defaultWorkspaceGrantResult,
  isDefaultWorkspacePending,
} from "./default-workspace-status";
import type { DefaultWorkspaceHandoff } from "./default-workspace-observation";
import {
  PlatformServiceAccountFinder,
  type ServiceAccountLookupView,
} from "./platform-service-account-finder";
import { WorkspaceAccessCommand } from "./workspace-access-command";

const loadingValue = Symbol();
const noResultsValue = Symbol();

function DirectoryTypeahead({
  gatewayId,
  helperTextId,
  inputId,
  isDisabled,
  onSelect,
  selected,
}: {
  gatewayId: string;
  /** The id of the helper text that describes the input, if any. */
  helperTextId: string | undefined;
  inputId: string;
  isDisabled: boolean;
  onSelect: (user: GatewayDirectoryUser) => void;
  selected: GatewayDirectoryUser | null;
}) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const [isOpen, setIsOpen] = useState(false);
  const [inputValue, setInputValue] = useState(selected?.username ?? "");
  const [searchValue, setSearchValue] = useState("");
  const normalizedSearch = searchValue.trim();
  const debouncedSearch = useDebouncedValue(
    normalizedSearch,
    accessSearchDebounceMilliseconds,
  );
  const isSearchPending = normalizedSearch !== debouncedSearch;
  const directory = useQuery({
    queryFn: ({ signal }) =>
      gateways.searchGatewayDirectory(gatewayId, debouncedSearch, signal),
    queryKey: accessDirectoryQueryKey(gatewayId, debouncedSearch),
    staleTime: 10_000,
  });

  const candidates = !isSearchPending ? (directory.data ?? []) : [];
  const options = candidates.map((candidate) => ({
    key: candidate.username,
    label: candidate.name?.trim() ? candidate.name : candidate.username,
    user: candidate,
  }));

  const choose = (username: string) => {
    const match = options.find((option) => option.key === username);
    if (!match) {
      return;
    }
    onSelect(match.user);
    setInputValue(match.label);
    setSearchValue("");
    setIsOpen(false);
  };

  const showLoading = isSearchPending || directory.isPending;
  const showNoResults =
    !showLoading && options.length === 0 && !directory.isError;
  const typeaheadOptions: DialogTypeaheadOption[] = showLoading
    ? [{ key: "loading", kind: "status" }]
    : showNoResults
      ? [{ key: "no-results", kind: "status" }]
      : options.map((option) => ({ key: option.key }));
  // Keyboard selection and menu placement in the dialog (WEB-UIEX-09).
  const typeahead = useDialogTypeahead({
    inputId,
    isOpen,
    onChoose: choose,
    onOpenChange: setIsOpen,
    options: typeaheadOptions,
  });

  const toggle = (toggleRef: React.Ref<MenuToggleElement>) => (
    <MenuToggle
      aria-label={intl.formatMessage(messages.accessDirectorySearchLabel)}
      isDisabled={isDisabled}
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
          aria-label={intl.formatMessage(messages.accessDirectorySearchLabel)}
          inputId={inputId}
          inputProps={{
            ...typeahead.inputProps,
            "aria-autocomplete": "list",
            "aria-busy": isSearchPending || directory.isFetching,
            "aria-describedby": helperTextId,
            "aria-required": true,
            autoComplete: "off",
          }}
          isExpanded={isOpen}
          onChange={(_event, value) => {
            setInputValue(value);
            setSearchValue(value);
            setIsOpen(true);
          }}
          onClick={() => {
            setIsOpen(true);
          }}
          placeholder={intl.formatMessage(messages.accessFindPeople)}
          role="combobox"
          value={inputValue}
        />
        {inputValue ? (
          <TextInputGroupUtilities>
            <Button
              aria-label={intl.formatMessage(messages.accessDirectoryClear)}
              icon={<RhMicronsCloseIcon />}
              onClick={() => {
                setInputValue("");
                setSearchValue("");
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
          id="gateway-access-directory-select"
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
                {intl.formatMessage(messages.accessDirectoryLoading)}
              </SelectOption>
            ) : showNoResults ? (
              <SelectOption
                {...typeahead.optionProps(0)}
                isAriaDisabled
                key="no-results"
                value={noResultsValue}
              >
                {intl.formatMessage(messages.accessDirectoryNoResults)}
              </SelectOption>
            ) : (
              options.map((option, index) => (
                <SelectOption
                  {...typeahead.optionProps(index)}
                  description={option.user.username}
                  key={option.key}
                  value={option.key}
                >
                  {option.label}
                </SelectOption>
              ))
            )}
          </SelectList>
        </Select>
      </StackItem>
      {directory.isError && !isSearchPending ? (
        <StackItem>
          <Alert
            actionLinks={
              <AlertActionLink onClick={() => void directory.refetch()}>
                {intl.formatMessage(messages.retry)}
              </AlertActionLink>
            }
            isInline
            title={intl.formatMessage(messages.accessDirectoryError)}
            variant="warning"
          />
        </StackItem>
      ) : null}
    </Stack>
  );
}

type SubjectChoice = "person" | "platform-service-account";

/** The subject a grant succeeded for, kept for the result step. */
interface GrantedSubject {
  addToDefault: boolean;
  /** The grant response, which carries the first membership state. */
  record: GatewayAccessGrantRecord;
  serviceAccountName?: string;
  subject: string | undefined;
}

/**
 * Follows the default-workspace membership of a granted `user` row while it is
 * `pending`, so the grant result follows the state (WEB-ACC-05). It reads one
 * access list page searched by the grantee's username, the newest grant first,
 * and stops when the state is `ready` or `failed`.
 */
function useGrantedMembership(
  gatewayId: string,
  granted: GrantedSubject | undefined,
) {
  const { gateways } = useGatewayUi();
  const record = granted?.record;
  const request: GatewayAccessListRequest = {
    ...defaultGatewayAccessListRequest,
    search: record?.username ?? "",
    size: gatewayAccessPageSizes[0],
  };
  const follow = useQuery({
    enabled: record !== undefined && isDefaultWorkspacePending(record),
    queryFn: ({ signal }) =>
      gateways.listGatewayAccess(gatewayId, request, signal),
    queryKey: accessListQueryKey(gatewayId, request),
    // Stop on a read error or when the row is gone or no longer pending; the
    // access list keeps following the row (WEB-ACC-05).
    refetchInterval: (query) =>
      query.state.status === "error" ||
      query.state.data?.items.some(
        (item) =>
          item.userId === record?.userId && isDefaultWorkspacePending(item),
      ) === false
        ? false
        : accessDefaultWorkspaceRefreshMilliseconds,
    retry: false,
  });
  const current = follow.data?.items.find(
    (item) => item.userId === record?.userId,
  );
  // Until the row is read again, the grant response gives the state.
  return current ? current.defaultWorkspace : record?.defaultWorkspace;
}

/**
 * Looks up the account the finder points at on this gateway: a pasted client
 * ID (debounced, one request per distinct value) or the client ID of a selected
 * option, because the account list does not report access on this gateway
 * (WEB-ACC-12).
 */
function useServiceAccountLookup(
  gatewayId: string,
  enabled: boolean,
  enteredText: string,
  selectedOption: GatewayGrantablePlatformServiceAccount | null,
): ServiceAccountLookupView {
  const { gateways } = useGatewayUi();
  const queryClient = useQueryClient();
  const pasted = pastedClientId(enteredText) ?? "";
  const debouncedPasted = useDebouncedValue(
    pasted,
    accessSearchDebounceMilliseconds,
  );
  const clientId = selectedOption?.clientId ?? debouncedPasted;
  const lookup = useQuery({
    enabled: enabled && clientId !== "",
    queryFn: ({ signal }) =>
      gateways.lookupGatewayAccessServiceAccount(gatewayId, clientId, signal),
    queryKey: accessServiceAccountLookupQueryKey(gatewayId, clientId),
    retry: false,
  });
  const isDenied =
    lookup.error instanceof GatewayOperationError &&
    lookup.error.kind === "denied";
  // A denied lookup means the caller can no longer manage access: refresh the
  // access list so its capabilities remove the management controls (WEB-ACC-07).
  useEffect(() => {
    if (isDenied) {
      void queryClient.invalidateQueries({
        queryKey: accessListQueryRoot(gatewayId),
      });
    }
  }, [gatewayId, isDenied, queryClient]);
  if (!selectedOption && pasted === "") {
    return { kind: "idle" };
  }
  if ((!selectedOption && pasted !== debouncedPasted) || lookup.isPending) {
    return { kind: "checking" };
  }
  if (lookup.isError) {
    const error = lookup.error;
    if (error instanceof GatewayOperationError && error.kind === "not-found") {
      return { clientId, kind: "not-found" };
    }
    if (error instanceof GatewayOperationError && error.kind === "denied") {
      return { kind: "denied" };
    }
    return {
      kind: "error",
      retry: () => {
        void lookup.refetch();
      },
    };
  }
  if (lookup.isFetching) {
    return { kind: "checking" };
  }
  const result = lookup.data;
  // Already having access takes precedence over a status reason.
  if (result.hasAccess) {
    return { kind: "has-access", lookup: result };
  }
  if (!isGrantableServiceAccountStatus(result.status)) {
    return { kind: "unavailable", lookup: result };
  }
  return { kind: "found", lookup: result };
}

/**
 * The Grant access dialog (WEB-ACC-04): one entry point that grants a gateway
 * role to a person from the realm directory or to a platform service account
 * (WEB-ACC-12, WEB-ACC-13).
 */
export function GrantAccessDialog({
  capabilities,
  gatewayId,
  initialSubjectChoice = "person",
  isOpen,
  onClose,
  onMembershipFollow,
}: {
  capabilities: GatewayAccessCapabilities;
  gatewayId: string;
  initialSubjectChoice?: SubjectChoice;
  isOpen: boolean;
  /**
   * Called when the dialog closes. After a `user` grant, `handoff` carries
   * the default-workspace membership state that the result last showed, so
   * the access list does not report the same outcome again (WEB-ACC-05).
   */
  onClose: (handoff?: DefaultWorkspaceHandoff) => void;
  /**
   * Called with the grantee's user ID after a `user` grant, before the list
   * refreshes, so the access list holds back its membership toast while this
   * dialog reports it.
   */
  onMembershipFollow?: (userId: string) => void;
}) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const queryClient = useQueryClient();
  const titleId = useId();
  const directoryHelperId = useId();
  const roles = assignableRoles(capabilities);
  const [subjectChoice, setSubjectChoice] =
    useState<SubjectChoice>(initialSubjectChoice);
  const [selected, setSelected] = useState<GatewayDirectoryUser | null>(null);
  const [accountText, setAccountText] = useState("");
  const [accountOption, setAccountOption] =
    useState<GatewayGrantablePlatformServiceAccount | null>(null);
  const [role, setRole] = useState<GatewayAccessRole>(roles[0] ?? "user");
  const [addToDefaultWorkspace, setAddToDefaultWorkspace] = useState(true);
  const isServiceAccount = subjectChoice === "platform-service-account";
  const accountLookup = useServiceAccountLookup(
    gatewayId,
    isOpen && isServiceAccount,
    accountText,
    accountOption,
  );
  const grantableAccount =
    isServiceAccount && accountLookup.kind === "found"
      ? accountLookup.lookup
      : undefined;
  const hasSubject = isServiceAccount
    ? grantableAccount !== undefined
    : selected !== null;

  // The account options and lookups are discarded when the dialog closes, so
  // a reopened dialog shows the current account status and access (WEB-ACC-10).
  useEffect(
    () => () => {
      queryClient.removeQueries({
        queryKey: accessServiceAccountQueryRoot(gatewayId),
      });
    },
    [gatewayId, queryClient],
  );

  const accountSubject =
    grantableAccount && accountOption?.id === grantableAccount.id
      ? accountOption.subject
      : undefined;

  const mutation = useMutation({
    mutationFn: async (addToDefault: boolean): Promise<GrantedSubject> => {
      const base = { skipDefaultWorkspaceBootstrap: !addToDefault, role };
      if (isServiceAccount) {
        if (!grantableAccount) {
          throw new GatewayOperationError("unknown", {
            cause: new Error("no grantable platform service account"),
          });
        }
        // The grant uses the ID that the lookup returned; it is never derived
        // from the client ID (WEB-ACC-12, WEB-ACC-13).
        const record = await gateways.grantGatewayAccess(gatewayId, {
          ...base,
          serviceAccountId: grantableAccount.id,
        });
        // Keep the granted account so the result does not depend on the
        // lookup cache, which reports has_access once it refetches.
        return {
          addToDefault,
          record,
          serviceAccountName: grantableAccount.name,
          subject: accountSubject,
        };
      }
      if (!selected) {
        throw new GatewayOperationError("unknown", {
          cause: new Error("no person selected"),
        });
      }
      const input: GatewayAccessGrantInput = {
        ...base,
        ...(selected.subject ? { subject: selected.subject } : {}),
        username: selected.username,
      };
      const record = await gateways.grantGatewayAccess(gatewayId, input);
      return { addToDefault, record, subject: selected.subject };
    },
    onSuccess: (granted) => {
      if (role === "user") {
        onMembershipFollow?.(granted.record.userId);
      }
      void queryClient.invalidateQueries({
        queryKey: accessListQueryRoot(gatewayId),
      });
      if (role !== "user") {
        onClose();
      }
    },
    retry: false,
  });
  // After a successful "user" grant, swap the form for the workspace-access
  // command (the directory selection still holds the resolved subject).
  const grantedForWorkspace =
    mutation.isSuccess && role === "user" ? mutation.data : undefined;
  const showWorkspaceStep = grantedForWorkspace !== undefined;
  const membership = useGrantedMembership(gatewayId, grantedForWorkspace);

  const close = () => {
    mutation.reset();
    onClose(
      grantedForWorkspace
        ? {
            key: grantedForWorkspace.record.userId,
            state: membership,
          }
        : undefined,
    );
  };

  const chooseSubject = (choice: SubjectChoice) => {
    if (choice === subjectChoice) {
      return;
    }
    // Changing the choice clears the other choice's subject, its lookup
    // result, and any error, and keeps the dialog open (WEB-ACC-04).
    mutation.reset();
    setSelected(null);
    setAccountText("");
    setAccountOption(null);
    setSubjectChoice(choice);
  };

  // A grant never fails because of the default workspace: HyperShell adds the
  // member after the grant commits (GTW-ACC-19, WEB-ACC-05).
  const failureTitle = isServiceAccount
    ? serviceAccountGrantErrorMessage(
        intl.formatMessage,
        mutation.error,
        grantableAccount?.name ?? "",
      )
    : actionErrorMessage(intl.formatMessage, mutation.error);

  return (
    <Modal
      aria-labelledby={titleId}
      isOpen={isOpen}
      onClose={mutation.isPending ? undefined : close}
      variant={showWorkspaceStep ? ModalVariant.medium : ModalVariant.small}
    >
      <ModalHeader
        labelId={titleId}
        title={intl.formatMessage(
          showWorkspaceStep
            ? messages.accessGrantSuccessTitle
            : messages.accessGrantDialogTitle,
        )}
      />
      <ModalBody>
        {grantedForWorkspace ? (
          <WorkspaceAccessCommand
            result={defaultWorkspaceGrantResult(intl.formatMessage, {
              isSkipped: !grantedForWorkspace.addToDefault,
              serviceAccountName: grantedForWorkspace.serviceAccountName,
              state: membership,
            })}
            serviceAccountName={grantedForWorkspace.serviceAccountName}
            subject={grantedForWorkspace.subject}
          />
        ) : (
          <Form
            // The footer buttons grant access; Enter in a field never
            // submits the dialog (WEB-UIEX-09).
            onSubmit={(event) => {
              event.preventDefault();
            }}
          >
            <ToggleGroup
              aria-label={intl.formatMessage(messages.accessSubjectChoiceLabel)}
            >
              <ToggleGroupItem
                buttonId="gateway-access-subject-person"
                isDisabled={mutation.isPending}
                isSelected={!isServiceAccount}
                onChange={() => {
                  chooseSubject("person");
                }}
                text={intl.formatMessage(messages.accessSubjectPerson)}
              />
              <ToggleGroupItem
                buttonId="gateway-access-subject-service-account"
                isDisabled={mutation.isPending}
                isSelected={isServiceAccount}
                onChange={() => {
                  chooseSubject("platform-service-account");
                }}
                text={intl.formatMessage(
                  messages.accessSubjectPlatformServiceAccount,
                )}
              />
            </ToggleGroup>
            {isServiceAccount ? (
              <FormGroup
                fieldId="gateway-access-service-account"
                isRequired
                label={intl.formatMessage(messages.serviceAccountFinderLabel)}
              >
                <PlatformServiceAccountFinder
                  gatewayId={gatewayId}
                  inputId="gateway-access-service-account"
                  isDisabled={mutation.isPending}
                  lookup={accountLookup}
                  onEnteredTextChange={(text) => {
                    mutation.reset();
                    setAccountText(text);
                  }}
                  onSelectOption={(option) => {
                    mutation.reset();
                    setAccountOption(option);
                  }}
                  selectedOption={accountOption}
                />
              </FormGroup>
            ) : (
              <FormGroup
                fieldId="gateway-access-directory"
                isRequired
                label={intl.formatMessage(messages.accessDirectorySearchLabel)}
              >
                <DirectoryTypeahead
                  gatewayId={gatewayId}
                  helperTextId={selected ? undefined : directoryHelperId}
                  inputId="gateway-access-directory"
                  isDisabled={mutation.isPending}
                  onSelect={setSelected}
                  selected={selected}
                />
                {/* The Grant access action stays disabled until a person is
                    selected; this says what is missing (WEB-ACC-04). */}
                {selected ? null : (
                  <FormHelperText>
                    <HelperText id={directoryHelperId}>
                      <HelperTextItem>
                        {intl.formatMessage(messages.accessDirectoryRequired)}
                      </HelperTextItem>
                    </HelperText>
                  </FormHelperText>
                )}
              </FormGroup>
            )}
            {hasSubject ? (
              <FormGroup
                label={intl.formatMessage(messages.accessSelectRole)}
                role="radiogroup"
              >
                <Stack hasGutter>
                  {roles.map((candidateRole) => (
                    <StackItem key={candidateRole}>
                      <Radio
                        description={roleDescription(
                          intl.formatMessage,
                          candidateRole,
                        )}
                        id={`gateway-access-role-${candidateRole}`}
                        isChecked={role === candidateRole}
                        isDisabled={mutation.isPending}
                        label={roleLabel(intl.formatMessage, candidateRole)}
                        name="gateway-access-role"
                        onChange={() => {
                          setRole(candidateRole);
                        }}
                      />
                    </StackItem>
                  ))}
                </Stack>
              </FormGroup>
            ) : null}
            {role === "user" && (!isServiceAccount || hasSubject) ? (
              <StackItem>
                <Checkbox
                  id="gateway-access-default-workspace"
                  isChecked={addToDefaultWorkspace}
                  isDisabled={mutation.isPending}
                  label={intl.formatMessage(
                    isServiceAccount
                      ? messages.accessDefaultWorkspaceAccountLabel
                      : messages.accessDefaultWorkspaceLabel,
                  )}
                  onChange={(_event, checked) => {
                    setAddToDefaultWorkspace(checked);
                  }}
                />
                <FormHelperText>
                  <HelperText>
                    <HelperTextItem>
                      {intl.formatMessage(messages.defaultWorkspaceHelp)}
                    </HelperTextItem>
                  </HelperText>
                </FormHelperText>
              </StackItem>
            ) : null}
            {mutation.isError ? (
              <Alert isInline title={failureTitle} variant="danger" />
            ) : null}
          </Form>
        )}
      </ModalBody>
      <ModalFooter>
        {showWorkspaceStep ? (
          <Button onClick={close} variant="primary">
            {intl.formatMessage(messages.close)}
          </Button>
        ) : (
          <>
            <Button
              isDisabled={!hasSubject || mutation.isPending}
              isLoading={mutation.isPending}
              onClick={() => {
                mutation.mutate(addToDefaultWorkspace);
              }}
              spinnerAriaValueText={intl.formatMessage(messages.accessGranting)}
              variant="primary"
            >
              {intl.formatMessage(messages.accessGrant)}
            </Button>
            <Button
              isDisabled={mutation.isPending}
              onClick={close}
              variant="link"
            >
              {intl.formatMessage(messages.cancel)}
            </Button>
          </>
        )}
      </ModalFooter>
    </Modal>
  );
}
