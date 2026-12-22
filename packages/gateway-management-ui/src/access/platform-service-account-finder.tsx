import {
  Alert,
  AlertActionLink,
  Button,
  Flex,
  FlexItem,
  FormHelperText,
  HelperText,
  HelperTextItem,
  MenuToggle,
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
import RhMicronsCloseIcon from "@patternfly/react-icons/dist/esm/icons/rh-microns-close-icon";
import { useQuery } from "@tanstack/react-query";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import type {
  GatewayAccessServiceAccountLookup,
  GatewayGrantablePlatformServiceAccount,
} from "../application/gateway-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { messages } from "../messages";
import {
  useDialogTypeahead,
  type DialogTypeaheadOption,
  type DialogTypeaheadOptionKind,
} from "../shared/dialog-typeahead";
import { useDebouncedValue } from "../shared/use-debounced-value";
import {
  accessSearchDebounceMilliseconds,
  accessServiceAccountOptionsQueryKey,
  pastedClientId,
} from "./access-data";
import { roleLabel, serviceAccountUnavailableReason } from "./access-role";

const loadingValue = Symbol();
const noResultsValue = Symbol();
const moreValue = Symbol();

/** The state of the account the finder points at (WEB-ACC-12 lookup table). */
export type ServiceAccountLookupView =
  | { kind: "idle" }
  | { kind: "checking" }
  | {
      kind: "found" | "has-access" | "unavailable";
      lookup: GatewayAccessServiceAccountLookup;
    }
  | { clientId: string; kind: "not-found" }
  | { kind: "denied" }
  | { kind: "error"; retry: () => void };

function HelperMessage({
  helperId,
  lookup,
  selectedClientId,
}: {
  helperId: string;
  lookup: ServiceAccountLookupView;
  selectedClientId: string | undefined;
}) {
  const intl = useIntl();
  let item;
  switch (lookup.kind) {
    case "checking":
      item = (
        <HelperTextItem>
          {intl.formatMessage(messages.serviceAccountLookupChecking)}
        </HelperTextItem>
      );
      break;
    case "found":
      item = (
        <HelperTextItem variant="success">
          {selectedClientId
            ? intl.formatMessage(messages.serviceAccountLookupSelected, {
                clientId: selectedClientId,
              })
            : intl.formatMessage(messages.serviceAccountLookupFound, {
                name: lookup.lookup.name,
              })}
        </HelperTextItem>
      );
      break;
    case "has-access":
      item = (
        <HelperTextItem variant="warning">
          {intl.formatMessage(messages.serviceAccountLookupHasAccess, {
            name: lookup.lookup.name,
            role: lookup.lookup.role
              ? roleLabel(intl.formatMessage, lookup.lookup.role)
              : "",
          })}
        </HelperTextItem>
      );
      break;
    case "unavailable":
      item = (
        <HelperTextItem variant="warning">
          {intl.formatMessage(messages.serviceAccountLookupUnavailable, {
            name: lookup.lookup.name,
            reason:
              serviceAccountUnavailableReason(
                intl.formatMessage,
                lookup.lookup.status,
              ) ?? "",
          })}
        </HelperTextItem>
      );
      break;
    case "not-found":
      item = (
        <HelperTextItem variant="error">
          {intl.formatMessage(messages.serviceAccountLookupNotFound, {
            clientId: lookup.clientId,
          })}
        </HelperTextItem>
      );
      break;
    case "denied":
      item = (
        <HelperTextItem variant="error">
          {intl.formatMessage(messages.accessActionErrorDenied)}
        </HelperTextItem>
      );
      break;
    case "error":
      item = (
        <HelperTextItem variant="error">
          <Flex
            display={{ default: "inlineFlex" }}
            spaceItems={{ default: "spaceItemsSm" }}
          >
            <FlexItem>
              {intl.formatMessage(messages.serviceAccountLookupError)}
            </FlexItem>
            <FlexItem>
              <Button isInline onClick={lookup.retry} variant="link">
                {intl.formatMessage(messages.retry)}
              </Button>
            </FlexItem>
          </Flex>
        </HelperTextItem>
      );
      break;
    default:
      // No account is entered, so the Grant access action stays disabled; say
      // what is missing (WEB-ACC-04).
      item = (
        <>
          <HelperTextItem>
            {intl.formatMessage(messages.serviceAccountFinderRequired)}
          </HelperTextItem>
          <HelperTextItem>
            {intl.formatMessage(messages.serviceAccountFinderHelp)}
          </HelperTextItem>
        </>
      );
  }
  return (
    <FormHelperText>
      <HelperText id={helperId} isLiveRegion>
        {item}
      </HelperText>
    </FormHelperText>
  );
}

function toggleStatus(lookup: ServiceAccountLookupView) {
  if (lookup.kind === "has-access" || lookup.kind === "unavailable") {
    return "warning" as const;
  }
  if (
    lookup.kind === "not-found" ||
    lookup.kind === "denied" ||
    lookup.kind === "error"
  ) {
    return "danger" as const;
  }
  return undefined;
}

/**
 * The account finder of the Grant access dialog (WEB-ACC-12). Typed text lists
 * the accounts the caller can see; text in the client ID form is not searched
 * and is reported through `onEnteredTextChange`, so the dialog can look it up.
 * The dialog owns the lookup and passes its state back as `lookup`.
 */
export function PlatformServiceAccountFinder({
  gatewayId,
  inputId,
  isDisabled,
  lookup,
  onEnteredTextChange,
  onSelectOption,
  selectedOption,
}: {
  gatewayId: string;
  /** The id of the input, so the form group's label names it. */
  inputId: string;
  isDisabled: boolean;
  lookup: ServiceAccountLookupView;
  onEnteredTextChange: (text: string) => void;
  onSelectOption: (
    option: GatewayGrantablePlatformServiceAccount | null,
  ) => void;
  selectedOption: GatewayGrantablePlatformServiceAccount | null;
}) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const helperId = useId();
  const [isOpen, setIsOpen] = useState(false);
  const [inputValue, setInputValue] = useState(selectedOption?.name ?? "");
  const [searchValue, setSearchValue] = useState("");
  const normalizedSearch = searchValue.trim();
  const isPasted = pastedClientId(searchValue) !== undefined;
  const debouncedSearch = useDebouncedValue(
    normalizedSearch,
    accessSearchDebounceMilliseconds,
  );
  const isSearchPending = normalizedSearch !== debouncedSearch;
  const accounts = useQuery({
    enabled: !isPasted && pastedClientId(debouncedSearch) === undefined,
    queryFn: ({ signal }) =>
      gateways.findGrantablePlatformServiceAccounts(debouncedSearch, signal),
    queryKey: accessServiceAccountOptionsQueryKey(gatewayId, debouncedSearch),
    retry: false,
  });

  const items = !isSearchPending ? (accounts.data?.items ?? []) : [];
  const hasMore =
    !isSearchPending &&
    accounts.data !== undefined &&
    accounts.data.total > accounts.data.items.length;

  const choose = (clientId: string) => {
    const match = items.find((item) => item.clientId === clientId);
    if (
      !match ||
      serviceAccountUnavailableReason(intl.formatMessage, match.status)
    ) {
      return;
    }
    onSelectOption(match);
    onEnteredTextChange("");
    setInputValue(match.name);
    setSearchValue("");
    setIsOpen(false);
  };

  const enter = (value: string) => {
    setInputValue(value);
    setSearchValue(value);
    onSelectOption(null);
    onEnteredTextChange(value);
    setIsOpen(pastedClientId(value) === undefined);
  };

  const showLoading = isSearchPending || accounts.isPending;
  const showNoResults = !showLoading && items.length === 0 && !accounts.isError;
  const options = items.map((item) => {
    const reason = serviceAccountUnavailableReason(
      intl.formatMessage,
      item.status,
    );
    const kind: DialogTypeaheadOptionKind =
      reason === null ? "selectable" : "unavailable";
    return { item, kind, reason };
  });
  const typeaheadOptions: DialogTypeaheadOption[] = showLoading
    ? [{ key: "loading", kind: "status" }]
    : showNoResults
      ? [{ key: "no-results", kind: "status" }]
      : [
          ...options.map((option) => ({
            key: option.item.clientId,
            kind: option.kind,
          })),
          ...(hasMore ? [{ key: "more", kind: "status" } as const] : []),
        ];
  // A pasted client ID keeps the menu closed, also on ArrowDown and ArrowUp
  // (WEB-ACC-12). Keyboard selection and menu placement: WEB-UIEX-09.
  const isMenuOpen = isOpen && !isPasted;
  const typeahead = useDialogTypeahead({
    inputId,
    isOpen: isMenuOpen,
    onChoose: choose,
    onOpenChange: setIsOpen,
    options: typeaheadOptions,
  });

  const toggle = (toggleRef: React.Ref<MenuToggleElement>) => (
    <MenuToggle
      aria-label={intl.formatMessage(messages.serviceAccountFinderLabel)}
      isDisabled={isDisabled}
      isExpanded={isMenuOpen}
      isFullWidth
      onClick={() => {
        setIsOpen((open) => !open && !isPasted);
      }}
      ref={toggleRef}
      status={toggleStatus(lookup)}
      variant="typeahead"
    >
      <TextInputGroup isPlain>
        <TextInputGroupMain
          aria-label={intl.formatMessage(messages.serviceAccountFinderLabel)}
          inputId={inputId}
          inputProps={{
            ...typeahead.inputProps,
            "aria-autocomplete": "list",
            "aria-busy": isSearchPending || accounts.isFetching,
            "aria-describedby": helperId,
            "aria-required": true,
            autoComplete: "off",
          }}
          isExpanded={isMenuOpen}
          onChange={(_event, value) => {
            enter(value);
          }}
          onClick={() => {
            setIsOpen(!isPasted);
          }}
          placeholder={intl.formatMessage(
            messages.serviceAccountFinderPlaceholder,
          )}
          role="combobox"
          value={inputValue}
        />
        {inputValue ? (
          <TextInputGroupUtilities>
            <Button
              aria-label={intl.formatMessage(
                messages.serviceAccountFinderClear,
              )}
              icon={<RhMicronsCloseIcon />}
              onClick={() => {
                enter("");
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
          id="gateway-access-service-account-select"
          isOpen={isMenuOpen}
          maxMenuHeight="min(20rem, 40vh)"
          selected={selectedOption?.clientId}
          toggle={toggle}
          variant="typeahead"
        >
          <SelectList
            aria-label={intl.formatMessage(
              messages.serviceAccountFinderOptions,
            )}
            id={typeahead.listId}
          >
            {showLoading ? (
              <SelectOption
                {...typeahead.optionProps(0)}
                isAriaDisabled
                key="loading"
                value={loadingValue}
              >
                {intl.formatMessage(messages.serviceAccountFinderLoading)}
              </SelectOption>
            ) : showNoResults ? (
              <SelectOption
                {...typeahead.optionProps(0)}
                isAriaDisabled
                key="no-results"
                value={noResultsValue}
              >
                {intl.formatMessage(messages.serviceAccountFinderNoResults)}
              </SelectOption>
            ) : (
              <>
                {options.map(({ item, reason }, index) => (
                  <SelectOption
                    {...typeahead.optionProps(index)}
                    description={reason ?? item.clientId}
                    isAriaDisabled={reason !== null}
                    key={item.clientId}
                    value={item.clientId}
                  >
                    {item.name}
                  </SelectOption>
                ))}
                {hasMore ? (
                  <SelectOption
                    {...typeahead.optionProps(options.length)}
                    isAriaDisabled
                    key="more"
                    value={moreValue}
                  >
                    {intl.formatMessage(messages.serviceAccountFinderMore)}
                  </SelectOption>
                ) : null}
              </>
            )}
          </SelectList>
        </Select>
        <HelperMessage
          helperId={helperId}
          lookup={lookup}
          selectedClientId={selectedOption?.clientId}
        />
      </StackItem>
      {accounts.isError && !isSearchPending && !isPasted ? (
        <StackItem>
          <Alert
            actionLinks={
              <AlertActionLink onClick={() => void accounts.refetch()}>
                {intl.formatMessage(messages.retry)}
              </AlertActionLink>
            }
            isInline
            title={intl.formatMessage(messages.serviceAccountFinderError)}
            variant="warning"
          />
        </StackItem>
      ) : null}
    </Stack>
  );
}
