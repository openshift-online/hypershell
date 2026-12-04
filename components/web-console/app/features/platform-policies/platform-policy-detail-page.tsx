import {
  additionalRules,
  formatPolicyTime,
  GatewayStatus,
  policyFindingDetail,
  policyMessages,
  PolicyCedarRule,
  PolicyModeLabel,
  PolicyModeWithReason,
  PolicyOutcomeLabel,
  policyRuleResources,
  PolicyRulesTable,
  type PolicyFindingOutcome,
  type PolicyMode,
  type PolicyRolloutCondition,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  ActionList,
  ActionListItem,
  Button,
  CodeBlock,
  CodeBlockCode,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  ExpandableSection,
  Flex,
  FlexItem,
  FormSelect,
  FormSelectOption,
  Grid,
  GridItem,
  MenuToggle,
  PageSection,
  Pagination,
  SearchInput,
  Select,
  SelectList,
  SelectOption,
  Spinner,
  Stack,
  StackItem,
  Tab,
  Tabs,
  TabTitleText,
  TextInputGroup,
  TextInputGroupMain,
  TextInputGroupUtilities,
  Title,
  ToggleGroup,
  ToggleGroupItem,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
  type MenuToggleElement,
} from "@patternfly/react-core";
import { ExternalLinkAltIcon, TimesIcon } from "@patternfly/react-icons";
import { Table, Tbody, Td, Th, Thead, Tr } from "@patternfly/react-table";
import { useState } from "react";
import { useIntl } from "react-intl";

import type {
  PlatformPolicy,
  PlatformPolicyFinding,
  PlatformPolicyGatewaySortDirection,
  PlatformPolicyGatewaySortField,
  PlatformPolicyGatewayStatus,
  PlatformPolicySettings,
} from "../../application/platform-policies/platform-policy-types";
import { platformPoliciesMessages as messages } from "./platform-policies-messages";
import {
  navigationLinkProps,
  PlatformPolicyDialogs,
  PlatformPolicyWriteAlert,
  type PlatformPolicyImpactView,
} from "./platform-policy-dialogs";
import { platformPolicyPageSizes } from "./platform-policy-query-keys";
import {
  gatewayLabel,
  policyTargetSummary,
  rolloutStatusToken,
  rolloutSummary,
  type PlatformPolicyDialog,
  type PlatformPolicyWriteFailure,
  type RolloutAppearance,
} from "./platform-policy-summary";

export type PlatformPolicyDetailTab = "findings" | "gateways" | "overview";

export function toPlatformPolicyDetailTab(
  value: string | null | undefined,
): PlatformPolicyDetailTab {
  return value === "gateways" || value === "findings" ? value : "overview";
}

export interface PlatformPolicyFindingsFilter {
  gatewayId?: string;
  outcome?: PolicyFindingOutcome;
}

export interface PlatformPolicyFindingsView {
  isError: boolean;
  isLoading: boolean;
  items: readonly PlatformPolicyFinding[];
  page: number;
  size: number;
  total: number;
}

/**
 * URL-addressable state of the Gateways tab (WEB-PADM-04). The route keeps it
 * in the URL and in the query identity; search, filter, sort, and paging run
 * on the server.
 */
export interface PlatformPolicyGatewaysState {
  condition?: PolicyRolloutCondition;
  direction: PlatformPolicyGatewaySortDirection;
  page: number;
  search: string;
  size: number;
  sortField: PlatformPolicyGatewaySortField;
}

/** One server page of the policy gateways sub-collection (PLAT-PGP-23). */
export interface PlatformPolicyGatewaysView {
  isError: boolean;
  isLoading: boolean;
  items: readonly PlatformPolicyGatewayStatus[];
  total: number;
}

/** Matches of the findings gateway-filter typeahead (page size 10). */
export interface PlatformPolicyGatewayOptionsView {
  isLoading: boolean;
  items: readonly PlatformPolicyGatewayStatus[];
}

export interface PlatformPolicyDetailLinks {
  editHref: (policyId: string) => string;
  gatewayHref: (gatewayId: string) => string;
  listHref: string;
  onNavigate: (href: string) => void;
}

export interface PlatformPolicyDetailPageProps {
  activeTab: PlatformPolicyDetailTab;
  dialog?: PlatformPolicyDialog;
  /** The impact summary of the open confirmation (WEB-PADM-03). */
  dialogImpact: PlatformPolicyImpactView;
  findings: PlatformPolicyFindingsView;
  findingsFilter: PlatformPolicyFindingsFilter;
  gatewayOptions: PlatformPolicyGatewayOptionsView;
  gateways: PlatformPolicyGatewaysView;
  gatewaysState: PlatformPolicyGatewaysState;
  isError: boolean;
  isLoading: boolean;
  isNotFound: boolean;
  isWriting: boolean;
  links: PlatformPolicyDetailLinks;
  onConfirmDialog: (dialog: PlatformPolicyDialog) => void;
  onDialogChange: (dialog: PlatformPolicyDialog | undefined) => void;
  onDismissWriteFailure: () => void;
  onFindingsFilterChange: (filter: PlatformPolicyFindingsFilter) => void;
  onFindingsPageChange: (page: number, size: number) => void;
  /** Search text of the findings gateway typeahead (debounced by the route). */
  onGatewayOptionsSearchChange: (text: string) => void;
  onGatewaysStateChange: (state: Partial<PlatformPolicyGatewaysState>) => void;
  onRetry: () => void;
  onTabChange: (tab: PlatformPolicyDetailTab) => void;
  policy?: PlatformPolicy;
  settings?: PlatformPolicySettings;
  writeFailure?: PlatformPolicyWriteFailure;
}

const conditionPresentation: Readonly<
  Record<
    PolicyRolloutCondition,
    {
      appearance: RolloutAppearance;
      label: keyof typeof messages;
    }
  >
> = {
  applied: { appearance: "good", label: "rolloutApplied" },
  pending: { appearance: "warning", label: "rolloutPending" },
  unsupported: { appearance: "danger", label: "rolloutUnsupported" },
};

function OverviewTab({
  globalMode,
  policy,
}: {
  globalMode: PolicyMode;
  policy: PlatformPolicy;
}) {
  const intl = useIntl();
  const [isCedarExpanded, setIsCedarExpanded] = useState(false);
  const rollout = rolloutSummary(policy);
  const unrecognized = additionalRules(policy.rendered);
  return (
    <Grid hasGutter>
      <GridItem lg={7}>
        <Stack hasGutter>
          <StackItem>
            <Title headingLevel="h2" size="xl">
              {intl.formatMessage(messages.rulesTitle)}
            </Title>
          </StackItem>
          <StackItem>
            {policyRuleResources(policy.rendered).length ? (
              <PolicyRulesTable name={policy.name} rules={policy.rendered} />
            ) : unrecognized.length ? null : (
              <Content component="p">
                {intl.formatMessage(messages.noRecognizedRules)}
              </Content>
            )}
          </StackItem>
          {unrecognized.map((rule, index) => (
            <StackItem key={`${String(index)}-${rule.cedar}`}>
              <PolicyCedarRule rule={rule} />
            </StackItem>
          ))}
          <StackItem>
            <ExpandableSection
              isExpanded={isCedarExpanded}
              onToggle={(_event, expanded) => {
                setIsCedarExpanded(expanded);
              }}
              toggleText={intl.formatMessage(messages.cedarSourceTitle)}
            >
              <CodeBlock>
                <CodeBlockCode>{policy.cedar}</CodeBlockCode>
              </CodeBlock>
            </ExpandableSection>
          </StackItem>
          <StackItem>
            <Title headingLevel="h2" size="xl">
              {intl.formatMessage(policyMessages.messageForUsers)}
            </Title>
            <Content component="blockquote">{policy.userMessage}</Content>
            {policy.documentationUrl ? (
              <Button
                component="a"
                href={policy.documentationUrl}
                icon={<ExternalLinkAltIcon />}
                iconPosition="end"
                isInline
                rel="noopener noreferrer"
                target="_blank"
                variant="link"
              >
                {intl.formatMessage(policyMessages.policyDocumentation)}
              </Button>
            ) : null}
          </StackItem>
        </Stack>
      </GridItem>
      <GridItem lg={5}>
        <DescriptionList>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.columnAppliesTo)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {intl.formatMessage(
                messages.appliesTo,
                policyTargetSummary(policy.target),
              )}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.columnEnforcement)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              {intl.formatMessage(messages.enforcementValue, {
                mode: policy.effectiveMode,
                reason: globalMode === "enforce" ? "platform" : "policy",
              })}
            </DescriptionListDescription>
          </DescriptionListGroup>
          <DescriptionListGroup>
            <DescriptionListTerm>
              {intl.formatMessage(messages.columnApplied)}
            </DescriptionListTerm>
            <DescriptionListDescription>
              <GatewayStatus
                label={intl.formatMessage(messages.appliedOn, {
                  applied: rollout.applied,
                  total: rollout.total,
                })}
                status={rolloutStatusToken[rollout.appearance]}
              />
            </DescriptionListDescription>
          </DescriptionListGroup>
          {policy.updatedAt ? (
            <DescriptionListGroup>
              <DescriptionListTerm>
                {intl.formatMessage(messages.lastUpdated)}
              </DescriptionListTerm>
              <DescriptionListDescription>
                {formatPolicyTime(intl, policy.updatedAt)}
              </DescriptionListDescription>
            </DescriptionListGroup>
          ) : null}
        </DescriptionList>
      </GridItem>
    </Grid>
  );
}

const conditionOptions: readonly PolicyRolloutCondition[] = [
  "applied",
  "pending",
  "unsupported",
];

const sortColumns: readonly (PlatformPolicyGatewaySortField | undefined)[] = [
  "gateway_name",
  "condition",
  undefined,
  undefined,
  "would_reject_24h",
  undefined,
];

const perPageOptions = platformPolicyPageSizes.map((value) => ({
  title: String(value),
  value,
}));

function toRolloutCondition(value: string): PolicyRolloutCondition | undefined {
  return conditionOptions.find((condition) => condition === value);
}

function GatewaysTab({
  gateways,
  globalMode,
  links,
  onStateChange,
  state,
}: {
  gateways: PlatformPolicyGatewaysView;
  globalMode: PolicyMode;
  links: PlatformPolicyDetailLinks;
  onStateChange: (state: Partial<PlatformPolicyGatewaysState>) => void;
  state: PlatformPolicyGatewaysState;
}) {
  const intl = useIntl();
  const heading = {
    applied: intl.formatMessage(messages.columnApplied),
    detail: intl.formatMessage(messages.columnDetail),
    enforcement: intl.formatMessage(messages.columnEnforcement),
    gateway: intl.formatMessage(messages.columnGateway),
    revision: intl.formatMessage(messages.columnRevision),
    wouldReject: intl.formatMessage(messages.columnWouldReject),
  };
  const notApplicable = intl.formatMessage(messages.notApplicable);
  const isFiltered =
    state.search.trim() !== "" || state.condition !== undefined;
  const reason = (gateway: PlatformPolicyGatewayStatus) => {
    if (gateway.condition === "unsupported") {
      return intl.formatMessage(policyMessages.reasonCannotEnforce);
    }
    return intl.formatMessage(
      globalMode === "enforce"
        ? policyMessages.reasonPlatformEnforced
        : policyMessages.reasonPolicySetting,
    );
  };
  const sortProps = (columnIndex: number) => {
    const field = sortColumns[columnIndex];
    if (!field) {
      return undefined;
    }
    const activeIndex = sortColumns.indexOf(state.sortField);
    return {
      columnIndex,
      onSort: (
        _event: unknown,
        _index: number,
        direction: PlatformPolicyGatewaySortDirection,
      ) => {
        onStateChange({ direction, page: 1, sortField: field });
      },
      sortBy: { direction: state.direction, index: activeIndex },
    };
  };

  let content: React.ReactNode;
  if (gateways.isLoading) {
    content = (
      <Spinner aria-label={intl.formatMessage(messages.gatewaysLoading)} />
    );
  } else if (gateways.isError) {
    content = (
      <Content component="p">
        {intl.formatMessage(messages.gatewaysError)}
      </Content>
    );
  } else if (gateways.items.length === 0) {
    content = isFiltered ? (
      <EmptyState
        headingLevel="h3"
        titleText={intl.formatMessage(messages.gatewaysNoMatches)}
        variant="xs"
      >
        <EmptyStateFooter>
          <EmptyStateActions>
            <Button
              onClick={() => {
                onStateChange({ condition: undefined, page: 1, search: "" });
              }}
              variant="link"
            >
              {intl.formatMessage(messages.gatewaysClearFilters)}
            </Button>
          </EmptyStateActions>
        </EmptyStateFooter>
      </EmptyState>
    ) : (
      <Content component="p">{intl.formatMessage(messages.noGateways)}</Content>
    );
  } else {
    content = (
      <Table aria-label={intl.formatMessage(messages.gatewaysTableLabel)}>
        <Thead>
          <Tr>
            <Th sort={sortProps(0)} width={20}>
              {heading.gateway}
            </Th>
            <Th sort={sortProps(1)} width={15}>
              {heading.applied}
            </Th>
            <Th width={10}>{heading.revision}</Th>
            <Th width={20}>{heading.enforcement}</Th>
            <Th modifier="wrap" sort={sortProps(4)} width={10}>
              {heading.wouldReject}
            </Th>
            <Th width={25}>{heading.detail}</Th>
          </Tr>
        </Thead>
        <Tbody>
          {gateways.items.map((gateway) => {
            const presentation = conditionPresentation[gateway.condition];
            const enforced =
              gateway.condition !== "unsupported" &&
              gateway.effectiveMode === "enforce";
            return (
              <Tr key={gateway.gatewayId}>
                <Td dataLabel={heading.gateway}>
                  {gateway.gatewayName ? (
                    <Button
                      component="a"
                      isInline
                      variant="link"
                      {...navigationLinkProps(
                        links.gatewayHref(gateway.gatewayId),
                        links.onNavigate,
                      )}
                    >
                      {gateway.gatewayName}
                    </Button>
                  ) : (
                    gateway.gatewayId
                  )}
                </Td>
                <Td dataLabel={heading.applied}>
                  <GatewayStatus
                    label={intl.formatMessage(messages[presentation.label])}
                    status={rolloutStatusToken[presentation.appearance]}
                  />
                </Td>
                <Td dataLabel={heading.revision}>
                  {gateway.revision ?? notApplicable}
                </Td>
                <Td dataLabel={heading.enforcement}>
                  <PolicyModeWithReason
                    enforced={enforced}
                    reason={reason(gateway)}
                  />
                </Td>
                <Td dataLabel={heading.wouldReject}>
                  {enforced ? notApplicable : gateway.wouldReject24h}
                </Td>
                <Td dataLabel={heading.detail}>
                  {gateway.message ?? notApplicable}
                </Td>
              </Tr>
            );
          })}
        </Tbody>
      </Table>
    );
  }

  return (
    <Stack hasGutter>
      <StackItem>
        <Toolbar>
          <ToolbarContent>
            <ToolbarItem>
              <SearchInput
                aria-label={intl.formatMessage(messages.gatewaysSearchLabel)}
                onChange={(_event, value) => {
                  onStateChange({ page: 1, search: value });
                }}
                onClear={() => {
                  onStateChange({ page: 1, search: "" });
                }}
                placeholder={intl.formatMessage(
                  messages.gatewaysSearchPlaceholder,
                )}
                value={state.search}
              />
            </ToolbarItem>
            <ToolbarItem>
              <FormSelect
                aria-label={intl.formatMessage(
                  messages.gatewaysConditionFilter,
                )}
                id="platform-policy-gateways-condition"
                onChange={(_event, value) => {
                  onStateChange({
                    condition: toRolloutCondition(value),
                    page: 1,
                  });
                }}
                value={state.condition ?? ""}
              >
                <FormSelectOption
                  label={intl.formatMessage(messages.gatewaysAllConditions)}
                  value=""
                />
                {conditionOptions.map((condition) => (
                  <FormSelectOption
                    key={condition}
                    label={intl.formatMessage(
                      messages[conditionPresentation[condition].label],
                    )}
                    value={condition}
                  />
                ))}
              </FormSelect>
            </ToolbarItem>
            <ToolbarItem variant="pagination">
              <Pagination
                isCompact
                itemCount={gateways.total}
                onPerPageSelect={(_event, size) => {
                  onStateChange({ page: 1, size });
                }}
                onSetPage={(_event, page) => {
                  onStateChange({ page });
                }}
                page={state.page}
                perPage={state.size}
                perPageOptions={perPageOptions}
              />
            </ToolbarItem>
          </ToolbarContent>
        </Toolbar>
      </StackItem>
      <StackItem>{content}</StackItem>
    </Stack>
  );
}

const optionsLoadingValue = "__loading__";
const optionsNoneValue = "__none__";

/**
 * Findings gateway filter: a typeahead over the policy gateways sub-collection
 * (page size 10, debounced by the route), not a list of every targeted
 * gateway (WEB-PADM-04).
 */
function FindingsGatewayFilter({
  findings,
  gatewayId,
  onChange,
  onSearchChange,
  options,
}: {
  findings: PlatformPolicyFindingsView;
  gatewayId?: string;
  onChange: (gatewayId: string | undefined) => void;
  onSearchChange: (text: string) => void;
  options: PlatformPolicyGatewayOptionsView;
}) {
  const intl = useIntl();
  const [isOpen, setIsOpen] = useState(false);
  const [inputValue, setInputValue] = useState<string>();
  const selectedLabel = gatewayId
    ? (findings.items.find((finding) => finding.gatewayId === gatewayId)
        ?.gatewayName ?? gatewayId)
    : "";
  const shown = inputValue ?? selectedLabel;
  const label = intl.formatMessage(messages.findingsGatewayFilter);

  const toggle = (toggleRef: React.Ref<MenuToggleElement>) => (
    <MenuToggle
      aria-label={label}
      isExpanded={isOpen}
      onClick={() => {
        setIsOpen((open) => !open);
      }}
      ref={toggleRef}
      variant="typeahead"
    >
      <TextInputGroup isPlain>
        <TextInputGroupMain
          aria-label={label}
          inputProps={{
            "aria-autocomplete": "list",
            "aria-busy": options.isLoading,
            autoComplete: "off",
          }}
          isExpanded={isOpen}
          onChange={(_event, value) => {
            setInputValue(value);
            onSearchChange(value);
            setIsOpen(true);
          }}
          onClick={() => {
            setIsOpen(true);
          }}
          placeholder={intl.formatMessage(messages.findingsAllGateways)}
          role="combobox"
          value={shown}
        />
        {shown ? (
          <TextInputGroupUtilities>
            <Button
              aria-label={intl.formatMessage(messages.findingsGatewayClear)}
              icon={<TimesIcon />}
              onClick={() => {
                setInputValue(undefined);
                onSearchChange("");
                onChange(undefined);
              }}
              variant="plain"
            />
          </TextInputGroupUtilities>
        ) : null}
      </TextInputGroup>
    </MenuToggle>
  );

  return (
    <Select
      id="platform-policy-findings-gateway"
      isOpen={isOpen}
      onOpenChange={setIsOpen}
      onSelect={(_event, value) => {
        const match = options.items.find(
          (gateway) => gateway.gatewayId === value,
        );
        if (!match) {
          return;
        }
        setInputValue(undefined);
        onSearchChange("");
        onChange(match.gatewayId);
        setIsOpen(false);
      }}
      selected={gatewayId}
      shouldFocusFirstItemOnOpen={false}
      toggle={toggle}
      variant="typeahead"
    >
      <SelectList>
        {options.isLoading ? (
          <SelectOption isAriaDisabled value={optionsLoadingValue}>
            {intl.formatMessage(messages.findingsGatewayOptionsLoading)}
          </SelectOption>
        ) : options.items.length === 0 ? (
          <SelectOption isAriaDisabled value={optionsNoneValue}>
            {intl.formatMessage(messages.findingsGatewayOptionsNone)}
          </SelectOption>
        ) : (
          options.items.map((gateway) => (
            <SelectOption
              description={gateway.gatewayName ? gateway.gatewayId : undefined}
              key={gateway.gatewayId}
              value={gateway.gatewayId}
            >
              {gatewayLabel(gateway)}
            </SelectOption>
          ))
        )}
      </SelectList>
    </Select>
  );
}

function FindingsTab({
  findings,
  filter,
  gatewayOptions,
  onFilterChange,
  onGatewayOptionsSearchChange,
  onPageChange,
}: {
  filter: PlatformPolicyFindingsFilter;
  findings: PlatformPolicyFindingsView;
  gatewayOptions: PlatformPolicyGatewayOptionsView;
  onFilterChange: (filter: PlatformPolicyFindingsFilter) => void;
  onGatewayOptionsSearchChange: (text: string) => void;
  onPageChange: (page: number, size: number) => void;
}) {
  const intl = useIntl();
  const heading = {
    detail: intl.formatMessage(messages.columnDetail),
    gateway: intl.formatMessage(messages.columnGateway),
    outcome: intl.formatMessage(messages.columnOutcome),
    time: intl.formatMessage(messages.columnTime),
    user: intl.formatMessage(messages.columnUser),
  };
  const outcomes: readonly (readonly [
    PolicyFindingOutcome | undefined,
    string,
  ])[] = [
    [undefined, intl.formatMessage(messages.findingsAllOutcomes)],
    ["would-reject", intl.formatMessage(policyMessages.outcomeWouldReject)],
    [
      "would-add-defaults",
      intl.formatMessage(policyMessages.outcomeWouldAddDefaults),
    ],
  ];

  let content: React.ReactNode;
  if (findings.isLoading) {
    content = (
      <Spinner aria-label={intl.formatMessage(messages.findingsLoading)} />
    );
  } else if (findings.isError) {
    content = (
      <Content component="p">
        {intl.formatMessage(messages.findingsError)}
      </Content>
    );
  } else if (findings.items.length === 0) {
    content = (
      <EmptyState
        headingLevel="h3"
        titleText={intl.formatMessage(messages.findingsEmptyTitle)}
        variant="xs"
      >
        <EmptyStateBody>
          {intl.formatMessage(messages.findingsEmptyBody)}
        </EmptyStateBody>
      </EmptyState>
    );
  } else {
    content = (
      <Table aria-label={intl.formatMessage(messages.findingsTableLabel)}>
        <Thead>
          <Tr>
            <Th width={20}>{heading.time}</Th>
            <Th width={20}>{heading.gateway}</Th>
            <Th width={15}>{heading.user}</Th>
            <Th width={15}>{heading.outcome}</Th>
            <Th width={30}>{heading.detail}</Th>
          </Tr>
        </Thead>
        <Tbody>
          {findings.items.map((finding) => (
            <Tr key={finding.id}>
              <Td dataLabel={heading.time}>
                {formatPolicyTime(intl, finding.occurredAt)}
              </Td>
              <Td dataLabel={heading.gateway}>{gatewayLabel(finding)}</Td>
              <Td dataLabel={heading.user}>{finding.principalSubject}</Td>
              <Td dataLabel={heading.outcome}>
                <PolicyOutcomeLabel outcome={finding.outcome} />
              </Td>
              <Td dataLabel={heading.detail}>
                {policyFindingDetail(intl, finding)}
              </Td>
            </Tr>
          ))}
        </Tbody>
      </Table>
    );
  }

  return (
    <Stack hasGutter>
      <StackItem>
        <Toolbar>
          <ToolbarContent>
            <ToolbarItem>
              <FindingsGatewayFilter
                findings={findings}
                gatewayId={filter.gatewayId}
                onChange={(gatewayId) => {
                  onFilterChange({ ...filter, gatewayId });
                }}
                onSearchChange={onGatewayOptionsSearchChange}
                options={gatewayOptions}
              />
            </ToolbarItem>
            <ToolbarItem>
              <ToggleGroup
                aria-label={intl.formatMessage(messages.findingsOutcomeFilter)}
              >
                {outcomes.map(([value, label]) => (
                  <ToggleGroupItem
                    buttonId={`platform-policy-findings-${value ?? "all"}`}
                    isSelected={filter.outcome === value}
                    key={value ?? "all"}
                    onChange={() => {
                      onFilterChange({ ...filter, outcome: value });
                    }}
                    text={label}
                  />
                ))}
              </ToggleGroup>
            </ToolbarItem>
            {findings.total > 0 ? (
              <ToolbarItem variant="pagination">
                <Pagination
                  isCompact
                  itemCount={findings.total}
                  onPerPageSelect={(_event, size) => {
                    onPageChange(1, size);
                  }}
                  onSetPage={(_event, page) => {
                    onPageChange(page, findings.size);
                  }}
                  page={findings.page}
                  perPage={findings.size}
                  perPageOptions={perPageOptions}
                />
              </ToolbarItem>
            ) : null}
          </ToolbarContent>
        </Toolbar>
      </StackItem>
      <StackItem>{content}</StackItem>
    </Stack>
  );
}

/**
 * Policy detail: rendered rules beside the Cedar source, message, per-gateway
 * rollout including Unsupported gateways, and filtered audit findings
 * (WEB-PADM-04). A pure view: the route container supplies data and callbacks.
 */
export function PlatformPolicyDetailPage({
  activeTab,
  dialog,
  dialogImpact,
  findings,
  findingsFilter,
  gatewayOptions,
  gateways,
  gatewaysState,
  isError,
  isLoading,
  isNotFound,
  isWriting,
  links,
  onConfirmDialog,
  onDialogChange,
  onDismissWriteFailure,
  onFindingsFilterChange,
  onFindingsPageChange,
  onGatewayOptionsSearchChange,
  onGatewaysStateChange,
  onRetry,
  onTabChange,
  policy,
  settings,
  writeFailure,
}: PlatformPolicyDetailPageProps) {
  const intl = useIntl();
  const globalMode: PolicyMode = settings?.mode ?? "audit";

  if (isLoading) {
    return (
      <PageSection hasBodyWrapper={false} isFilled>
        <Spinner aria-label={intl.formatMessage(messages.loading)} />
      </PageSection>
    );
  }
  if (!policy || isError) {
    return (
      <PageSection hasBodyWrapper={false} isFilled>
        <EmptyState
          headingLevel="h1"
          titleText={intl.formatMessage(
            isNotFound ? messages.notFoundTitle : messages.loadErrorTitle,
          )}
        >
          <EmptyStateBody>
            {intl.formatMessage(
              isNotFound ? messages.notFoundBody : messages.loadErrorBody,
            )}
          </EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>
              {isNotFound ? null : (
                <Button onClick={onRetry} variant="primary">
                  {intl.formatMessage(messages.retry)}
                </Button>
              )}
              <Button
                component="a"
                variant="link"
                {...navigationLinkProps(links.listHref, links.onNavigate)}
              >
                {intl.formatMessage(messages.backToPolicies)}
              </Button>
            </EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      </PageSection>
    );
  }

  const globalEnforced = globalMode === "enforce";
  const policyEnforcing = policy.enforcementMode === "enforce";

  return (
    <>
      <PageSection
        data-page-region="header"
        hasBodyWrapper={false}
        variant="default"
      >
        <Flex
          alignItems={{ default: "alignItemsFlexStart" }}
          justifyContent={{ default: "justifyContentSpaceBetween" }}
        >
          <FlexItem>
            <Flex
              alignItems={{ default: "alignItemsCenter" }}
              gap={{ default: "gapMd" }}
            >
              <FlexItem>
                <Title headingLevel="h1" size="2xl">
                  {policy.name}
                </Title>
              </FlexItem>
              <FlexItem>
                <PolicyModeLabel
                  enforced={policy.effectiveMode === "enforce"}
                />
              </FlexItem>
            </Flex>
            <Content component="p">
              {intl.formatMessage(
                messages.appliesToSentence,
                policyTargetSummary(policy.target),
              )}
            </Content>
          </FlexItem>
          <FlexItem>
            <ActionList>
              <ActionListItem>
                <Button
                  isAriaDisabled={globalEnforced}
                  onClick={() => {
                    onDialogChange({
                      kind: "policy-mode",
                      policyId: policy.id,
                      to: policyEnforcing ? "audit" : "enforce",
                    });
                  }}
                  variant="primary"
                >
                  {intl.formatMessage(
                    policyEnforcing
                      ? messages.returnToAudit
                      : messages.startEnforcing,
                  )}
                </Button>
              </ActionListItem>
              <ActionListItem>
                <Button
                  component="a"
                  variant="secondary"
                  {...navigationLinkProps(
                    links.editHref(policy.id),
                    links.onNavigate,
                  )}
                >
                  {intl.formatMessage(messages.edit)}
                </Button>
              </ActionListItem>
              <ActionListItem>
                <Button
                  isAriaDisabled={policy.builtIn}
                  isDanger
                  onClick={() => {
                    onDialogChange({ kind: "delete", policyId: policy.id });
                  }}
                  variant="secondary"
                >
                  {intl.formatMessage(messages.delete)}
                </Button>
              </ActionListItem>
            </ActionList>
          </FlexItem>
        </Flex>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="default"
      >
        <Stack hasGutter>
          {writeFailure ? (
            <StackItem>
              <PlatformPolicyWriteAlert
                failure={writeFailure}
                onDismiss={onDismissWriteFailure}
              />
            </StackItem>
          ) : null}
          <StackItem>
            <Tabs
              activeKey={activeTab}
              aria-label={intl.formatMessage(messages.detailTabsLabel)}
              mountOnEnter
              onSelect={(_event, key) => {
                onTabChange(toPlatformPolicyDetailTab(String(key)));
              }}
              unmountOnExit
            >
              <Tab
                eventKey="overview"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabOverview)}
                  </TabTitleText>
                }
              >
                <OverviewTab globalMode={globalMode} policy={policy} />
              </Tab>
              <Tab
                eventKey="gateways"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabGateways)}
                  </TabTitleText>
                }
              >
                <GatewaysTab
                  gateways={gateways}
                  globalMode={globalMode}
                  links={links}
                  onStateChange={onGatewaysStateChange}
                  state={gatewaysState}
                />
              </Tab>
              <Tab
                eventKey="findings"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabFindings, {
                      count: findings.total,
                    })}
                  </TabTitleText>
                }
              >
                <FindingsTab
                  filter={findingsFilter}
                  findings={findings}
                  gatewayOptions={gatewayOptions}
                  onFilterChange={onFindingsFilterChange}
                  onGatewayOptionsSearchChange={onGatewayOptionsSearchChange}
                  onPageChange={onFindingsPageChange}
                />
              </Tab>
            </Tabs>
          </StackItem>
        </Stack>
      </PageSection>
      <PlatformPolicyDialogs
        dialog={dialog}
        impact={dialogImpact}
        isWriting={isWriting}
        onClose={() => {
          onDialogChange(undefined);
        }}
        onConfirm={onConfirmDialog}
        policies={[policy]}
      />
    </>
  );
}
