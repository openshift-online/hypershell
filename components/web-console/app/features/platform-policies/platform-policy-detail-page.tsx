import {
  additionalRules,
  formatDateTime,
  gatewayMessages,
  GatewayStatus,
  policyFindingDetail,
  policyMessages,
  CedarCodeBlock,
  detailTabPanelClassName,
  PolicyCedarRule,
  PolicyModeLabel,
  PolicyModeWithReason,
  PolicyOutcomeLabel,
  policyRuleResources,
  PolicyRulesTable,
  ResourceRefreshButton,
  ResourceTable,
  type PolicyFindingOutcome,
  type PolicyMode,
  type PolicyRolloutCondition,
  type ResourceTableColumn,
  type ResourceTableState,
  type ResourceTableStateChangeReason,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  ActionList,
  ActionListItem,
  Alert,
  AlertActionLink,
  Button,
  Card,
  CardBody,
  CardHeader,
  CardTitle,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  ExpandableSection,
  Flex,
  FlexItem,
  FormSelect,
  FormSelectOption,
  Grid,
  GridItem,
  MenuToggle,
  PageSection,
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
  type MenuToggleElement,
} from "@patternfly/react-core";
import { ExternalLinkAltIcon, TimesIcon } from "@patternfly/react-icons";
import { useId, useState } from "react";
import { useIntl } from "react-intl";

import {
  platformPolicyGatewaySearchMaxLength,
  type PlatformPolicy,
  type PlatformPolicyFinding,
  type PlatformPolicyGatewayStatus,
  type PlatformPolicySettings,
} from "../../application/platform-policies/platform-policy-types";
import type { UrlStateChangeReason } from "../../lib/url-state";
import { platformPoliciesMessages as messages } from "./platform-policies-messages";
import {
  navigationLinkProps,
  PlatformPolicyDialogs,
  PlatformPolicyWriteAlert,
  type PlatformPolicyImpactView,
} from "./platform-policy-dialogs";
import {
  PlatformPolicyLoadState,
  type PlatformPolicyLoadStatus,
} from "./platform-policy-load-state";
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
import {
  platformPolicyDetailTabs,
  platformPolicyGatewaySortFields,
  toPlatformPolicyPageSize,
  type PlatformPolicyDetailTab,
  type PlatformPolicyFindingsState,
  type PlatformPolicyGatewaysState,
} from "./platform-policy-url-state";

/**
 * The load and refresh state of one detail tab's query, with the actions that
 * refetch only that query (WEB-PADM-04, patterns/detail-tab-section.md).
 */
export interface PlatformPolicyTabQueryView {
  /** The query failed, or a Retry refetch after a failure is in flight. */
  isError: boolean;
  isLoading: boolean;
  /** A refetch of the tab's query is in flight. */
  isRefreshing: boolean;
  /** A Retry refetch after a failure is in flight. */
  isRetrying: boolean;
  onRefresh: () => void;
  onRetry: () => void;
}

/** One server page of the policy findings sub-collection (PLAT-PGP-21). */
export interface PlatformPolicyFindingsView extends PlatformPolicyTabQueryView {
  /**
   * The server `total` for the current gateway and outcome filters, shown in
   * the tab title. Undefined while it is not known, so the title shows no
   * count rather than zero (WEB-PADM-04, UIS-PERF-02).
   */
  count: number | undefined;
  items: readonly PlatformPolicyFinding[];
  total: number;
}

/** One server page of the policy gateways sub-collection (PLAT-PGP-23). */
export interface PlatformPolicyGatewaysView extends PlatformPolicyTabQueryView {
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
  /** Filters, sort, and page of the Audit findings tab, kept in the URL. */
  findingsState: PlatformPolicyFindingsState;
  gatewayOptions: PlatformPolicyGatewayOptionsView;
  gateways: PlatformPolicyGatewaysView;
  /**
   * Search, filter, sort, and page of the Gateways tab (WEB-PADM-04). The
   * route keeps it in the URL and in the query identity; search, filter,
   * sort, and paging run on the server.
   */
  gatewaysState: PlatformPolicyGatewaysState;
  isError: boolean;
  isLoading: boolean;
  isNotFound: boolean;
  /** A Retry refetch of the failed policy read is in flight. */
  isRetrying?: boolean;
  isWriting: boolean;
  links: PlatformPolicyDetailLinks;
  onConfirmDialog: (dialog: PlatformPolicyDialog) => void;
  onDialogChange: (dialog: PlatformPolicyDialog | undefined) => void;
  onDismissWriteFailure: () => void;
  onFindingsStateChange: (
    state: PlatformPolicyFindingsState,
    reason: UrlStateChangeReason,
  ) => void;
  /** Search text of the findings gateway typeahead (debounced by the route). */
  onGatewayOptionsSearchChange: (text: string) => void;
  onGatewaysStateChange: (
    state: PlatformPolicyGatewaysState,
    reason: UrlStateChangeReason,
  ) => void;
  onRetry: () => void;
  onTabChange: (tab: PlatformPolicyDetailTab) => void;
  policy?: PlatformPolicy;
  settings?: PlatformPolicySettings;
  writeFailure?: PlatformPolicyWriteFailure;
}

function toDetailTab(key: number | string): PlatformPolicyDetailTab {
  return platformPolicyDetailTabs.find((tab) => tab === key) ?? "overview";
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

/**
 * One labeled section card of the Overview tab: an `h2` heading of the same
 * size as the other tab headings in the card header, then its content in the
 * card body (WEB-PADM-18, patterns/detail-page.md).
 */
function OverviewSection({
  children,
  title,
}: {
  children: React.ReactNode;
  title: string;
}) {
  const headingId = useId();
  return (
    <Card aria-labelledby={headingId} component="section">
      <CardHeader>
        <CardTitle>
          <Title headingLevel="h2" id={headingId} size="xl">
            {title}
          </Title>
        </CardTitle>
      </CardHeader>
      <CardBody>
        <Stack hasGutter>{children}</Stack>
      </CardBody>
    </Card>
  );
}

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
  const hasResourceRules = policyRuleResources(policy.rendered).length > 0;
  // Two top-aligned columns of section cards that stack below `lg`, main
  // column first. Main-column cards are one default gutter apart, the same
  // space as between the columns; each card keeps its own height (WEB-PADM-18).
  return (
    <Grid hasGutter>
      <GridItem lg={7}>
        <Flex
          alignItems={{ default: "alignItemsStretch" }}
          direction={{ default: "column" }}
          flexWrap={{ default: "nowrap" }}
          gap={{ default: "gapMd" }}
        >
          <FlexItem>
            <OverviewSection title={intl.formatMessage(messages.rulesTitle)}>
              {hasResourceRules ? (
                <StackItem>
                  <PolicyRulesTable
                    name={policy.name}
                    rules={policy.rendered}
                  />
                </StackItem>
              ) : null}
              {!hasResourceRules && unrecognized.length === 0 ? (
                <StackItem>
                  <Content component="p">
                    {intl.formatMessage(messages.noRecognizedRules)}
                  </Content>
                </StackItem>
              ) : null}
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
                  <CedarCodeBlock source={policy.cedar} />
                </ExpandableSection>
              </StackItem>
            </OverviewSection>
          </FlexItem>
          <FlexItem>
            <OverviewSection
              title={intl.formatMessage(policyMessages.messageForUsers)}
            >
              <StackItem>
                <Content component="blockquote">{policy.userMessage}</Content>
              </StackItem>
              {policy.documentationUrl ? (
                <StackItem>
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
                </StackItem>
              ) : null}
            </OverviewSection>
          </FlexItem>
        </Flex>
      </GridItem>
      <GridItem lg={5}>
        <OverviewSection title={intl.formatMessage(messages.summaryTitle)}>
          <StackItem>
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
              <DescriptionListGroup>
                <DescriptionListTerm>
                  {intl.formatMessage(messages.lastUpdated)}
                </DescriptionListTerm>
                <DescriptionListDescription>
                  {/* A missing or invalid time is the localized Unknown. */}
                  {formatDateTime(intl, policy.updatedAt)}
                </DescriptionListDescription>
              </DescriptionListGroup>
            </DescriptionList>
          </StackItem>
        </OverviewSection>
      </GridItem>
    </Grid>
  );
}

/**
 * The heading block of a detail tab: a section heading, a short description,
 * and a refresh action that refetches only the tab's query. It stays visible
 * in every state of the tab (WEB-PADM-04, patterns/detail-tab-section.md).
 */
function TabSectionHeading({
  description,
  query,
  refreshLabel,
  title,
}: {
  description: string;
  query: PlatformPolicyTabQueryView;
  refreshLabel: string;
  title: string;
}) {
  return (
    <Flex
      alignItems={{ default: "alignItemsFlexStart" }}
      flexWrap={{ default: "wrap" }}
      justifyContent={{ default: "justifyContentSpaceBetween" }}
    >
      <FlexItem>
        <Title headingLevel="h2" size="xl">
          {title}
        </Title>
        <Content component="p">{description}</Content>
      </FlexItem>
      <FlexItem>
        <ResourceRefreshButton
          ariaLabel={refreshLabel}
          isRefreshing={query.isRefreshing}
          onRefresh={query.onRefresh}
        />
      </FlexItem>
    </Flex>
  );
}

/**
 * The rows region of a detail tab: a labelled spinner while the first page
 * loads, or an inline danger alert with Retry when the tab's query fails.
 * Retry is disabled and shows progress while its refetch is in flight; a
 * failed refetch keeps the alert (patterns/error-recovery.md).
 */
function TabStatusContent({
  errorTitle,
  loadingLabel,
  query,
}: {
  errorTitle: string;
  loadingLabel: string;
  query: PlatformPolicyTabQueryView;
}) {
  const intl = useIntl();
  if (query.isError) {
    return (
      <Alert
        actionLinks={
          <AlertActionLink
            isDisabled={query.isRetrying}
            onClick={query.onRetry}
            spinnerAriaValueText={intl.formatMessage(gatewayMessages.retrying)}
            {...(query.isRetrying ? { isLoading: true } : {})}
          >
            {intl.formatMessage(gatewayMessages.retry)}
          </AlertActionLink>
        }
        isInline
        title={errorTitle}
        variant="danger"
      >
        {intl.formatMessage(messages.loadErrorBody)}
      </Alert>
    );
  }
  return <Spinner aria-label={loadingLabel} />;
}

const conditionOptions: readonly PolicyRolloutCondition[] = [
  "applied",
  "pending",
  "unsupported",
];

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
  onStateChange: (
    state: PlatformPolicyGatewaysState,
    reason: UrlStateChangeReason,
  ) => void;
  state: PlatformPolicyGatewaysState;
}) {
  const intl = useIntl();
  const notApplicable = intl.formatMessage(messages.notApplicable);
  const isEnforced = (gateway: PlatformPolicyGatewayStatus) =>
    gateway.condition !== "unsupported" && gateway.effectiveMode === "enforce";
  const modeReason = (gateway: PlatformPolicyGatewayStatus) => {
    if (gateway.condition === "unsupported") {
      return intl.formatMessage(policyMessages.reasonCannotEnforce);
    }
    return intl.formatMessage(
      globalMode === "enforce"
        ? policyMessages.reasonPlatformEnforced
        : policyMessages.reasonPolicySetting,
    );
  };

  // The sub-collection orders only by name, id, condition, would-reject
  // count, and update time (Approved Departures, PLAT-PGP-23).
  const columns: ResourceTableColumn<PlatformPolicyGatewayStatus>[] = [
    {
      id: "gateway_name",
      label: intl.formatMessage(messages.columnGateway),
      render: (gateway) =>
        gateway.gatewayName ? (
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
        ),
      width: 20,
    },
    {
      id: "condition",
      label: intl.formatMessage(messages.columnApplied),
      render: (gateway) => {
        const presentation = conditionPresentation[gateway.condition];
        return (
          <GatewayStatus
            label={intl.formatMessage(messages[presentation.label])}
            status={rolloutStatusToken[presentation.appearance]}
          />
        );
      },
      width: 15,
    },
    {
      id: "revision",
      label: intl.formatMessage(messages.columnRevision),
      render: (gateway) => gateway.revision ?? notApplicable,
      sortable: false,
      width: 10,
    },
    {
      id: "enforcement",
      label: intl.formatMessage(messages.columnEnforcement),
      render: (gateway) => (
        <PolicyModeWithReason
          enforced={isEnforced(gateway)}
          reason={modeReason(gateway)}
        />
      ),
      sortable: false,
      width: 20,
    },
    {
      id: "would_reject_24h",
      label: intl.formatMessage(messages.columnWouldReject),
      render: (gateway) =>
        isEnforced(gateway) ? notApplicable : gateway.wouldReject24h,
      width: 10,
    },
    {
      id: "detail",
      label: intl.formatMessage(messages.columnDetail),
      render: (gateway) => gateway.message ?? notApplicable,
      sortable: false,
      width: 25,
    },
  ];

  const tableState: ResourceTableState = {
    page: state.page,
    pageSize: state.size,
    query: state.search,
    sortColumnId: state.sort,
    sortDirection: state.order,
  };
  const changeTableState = (
    next: ResourceTableState,
    reason: ResourceTableStateChangeReason,
  ) => {
    onStateChange(
      {
        ...state,
        order: next.sortDirection,
        page: next.page,
        search: next.query,
        size: toPlatformPolicyPageSize(next.pageSize, state.size),
        sort:
          platformPolicyGatewaySortFields.find(
            (field) => field === next.sortColumnId,
          ) ?? state.sort,
      },
      reason,
    );
  };

  // The toolbar stays while the rows region shows the load state.
  const statusContent =
    gateways.isError || gateways.isLoading ? (
      <TabStatusContent
        errorTitle={intl.formatMessage(messages.gatewaysError)}
        loadingLabel={intl.formatMessage(messages.gatewaysLoading)}
        query={gateways}
      />
    ) : undefined;

  const table = (
    <ResourceTable
      ariaLabel={intl.formatMessage(messages.gatewaysTableLabel)}
      columns={columns}
      filterControls={
        <FormSelect
          aria-label={intl.formatMessage(messages.gatewaysConditionFilter)}
          id="platform-policy-gateways-condition"
          onChange={(_event, value) => {
            onStateChange(
              { ...state, condition: toRolloutCondition(value), page: 1 },
              "filter",
            );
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
      }
      getRowKey={(gateway) => gateway.gatewayId}
      hasActiveFilters={
        state.search.trim() !== "" || state.condition !== undefined
      }
      id="platform-policy-gateways"
      itemCount={gateways.total}
      labels={{
        actions: intl.formatMessage(messages.columnActions),
        clearFilters: intl.formatMessage(messages.gatewaysClearFilters),
        emptyBody: intl.formatMessage(messages.noGateways),
        emptyTitle: intl.formatMessage(messages.gatewaysEmptyTitle),
        noResultsBody: intl.formatMessage(messages.gatewaysNoMatchesBody),
        noResultsTitle: intl.formatMessage(messages.gatewaysNoMatches),
        resultsCountContext: intl.formatMessage(
          messages.gatewaysResultsCountContext,
        ),
        searchAriaLabel: intl.formatMessage(messages.gatewaysSearchLabel),
        searchPlaceholder: intl.formatMessage(
          messages.gatewaysSearchPlaceholder,
        ),
      }}
      onClearFilters={() => {
        onStateChange(
          { ...state, condition: undefined, page: 1, search: "" },
          "filter",
        );
      }}
      onStateChange={changeTableState}
      pageSizeOptions={platformPolicyPageSizes}
      rows={gateways.items}
      searchMaxLength={platformPolicyGatewaySearchMaxLength}
      state={tableState}
      statusContent={statusContent}
    />
  );

  return (
    <Stack hasGutter>
      <StackItem>
        <TabSectionHeading
          description={intl.formatMessage(messages.gatewaysDescription)}
          query={gateways}
          refreshLabel={intl.formatMessage(messages.gatewaysRefresh)}
          title={intl.formatMessage(messages.gatewaysTitle)}
        />
      </StackItem>
      <StackItem>{table}</StackItem>
    </Stack>
  );
}

const findingsSortColumnId = "occurred_at";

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
  gatewayOptions,
  onGatewayOptionsSearchChange,
  onStateChange,
  state,
}: {
  findings: PlatformPolicyFindingsView;
  gatewayOptions: PlatformPolicyGatewayOptionsView;
  onGatewayOptionsSearchChange: (text: string) => void;
  onStateChange: (
    state: PlatformPolicyFindingsState,
    reason: UrlStateChangeReason,
  ) => void;
  state: PlatformPolicyFindingsState;
}) {
  const intl = useIntl();
  // Clear filters remounts the gateway typeahead, so text that was typed but
  // not selected leaves the input with the filter (WEB-PADM-04).
  const [gatewayFilterKey, setGatewayFilterKey] = useState(0);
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
  const tableLabel = intl.formatMessage(messages.findingsTableLabel);

  // The findings sub-collection orders only by `occurred_at` (Approved
  // Departures, PLAT-PGP-21).
  const columns: ResourceTableColumn<PlatformPolicyFinding>[] = [
    {
      id: findingsSortColumnId,
      label: intl.formatMessage(messages.columnTime),
      render: (finding) => formatDateTime(intl, finding.occurredAt),
      width: 20,
    },
    {
      id: "gateway",
      label: intl.formatMessage(messages.columnGateway),
      render: (finding) => gatewayLabel(finding),
      sortable: false,
      width: 20,
    },
    {
      id: "user",
      label: intl.formatMessage(messages.columnUser),
      render: (finding) => finding.principalSubject,
      sortable: false,
      width: 15,
    },
    {
      id: "outcome",
      label: intl.formatMessage(messages.columnOutcome),
      render: (finding) => <PolicyOutcomeLabel outcome={finding.outcome} />,
      sortable: false,
      width: 15,
    },
    {
      id: "detail",
      label: intl.formatMessage(messages.columnDetail),
      render: (finding) => policyFindingDetail(intl, finding),
      sortable: false,
      width: 30,
    },
  ];

  const tableState: ResourceTableState = {
    page: state.page,
    pageSize: state.size,
    query: "",
    sortColumnId: findingsSortColumnId,
    sortDirection: state.order,
  };
  const changeTableState = (
    next: ResourceTableState,
    reason: ResourceTableStateChangeReason,
  ) => {
    onStateChange(
      {
        ...state,
        order: next.sortDirection,
        page: next.page,
        size: toPlatformPolicyPageSize(next.pageSize, state.size),
      },
      reason,
    );
  };

  // The toolbar stays while the rows region shows the load state.
  const statusContent =
    findings.isError || findings.isLoading ? (
      <TabStatusContent
        errorTitle={intl.formatMessage(messages.findingsError)}
        loadingLabel={intl.formatMessage(messages.findingsLoading)}
        query={findings}
      />
    ) : undefined;

  const table = (
    <ResourceTable
      ariaLabel={tableLabel}
      columns={columns}
      filterControls={
        <Flex
          alignItems={{ default: "alignItemsCenter" }}
          gap={{ default: "gapMd" }}
        >
          <FlexItem>
            <FindingsGatewayFilter
              findings={findings}
              gatewayId={state.gatewayId}
              key={gatewayFilterKey}
              onChange={(gatewayId) => {
                onStateChange({ ...state, gatewayId, page: 1 }, "filter");
              }}
              onSearchChange={onGatewayOptionsSearchChange}
              options={gatewayOptions}
            />
          </FlexItem>
          <FlexItem>
            <ToggleGroup
              aria-label={intl.formatMessage(messages.findingsOutcomeFilter)}
            >
              {outcomes.map(([value, label]) => (
                <ToggleGroupItem
                  buttonId={`platform-policy-findings-${value ?? "all"}`}
                  isSelected={state.outcome === value}
                  key={value ?? "all"}
                  onChange={() => {
                    onStateChange(
                      { ...state, outcome: value, page: 1 },
                      "filter",
                    );
                  }}
                  text={label}
                />
              ))}
            </ToggleGroup>
          </FlexItem>
        </Flex>
      }
      getRowKey={(finding) => finding.id}
      hasActiveFilters={
        state.gatewayId !== undefined || state.outcome !== undefined
      }
      id="platform-policy-findings"
      itemCount={findings.total}
      labels={{
        actions: intl.formatMessage(messages.columnActions),
        clearFilters: intl.formatMessage(messages.findingsClearFilters),
        emptyBody: intl.formatMessage(messages.findingsNoneBody),
        emptyTitle: intl.formatMessage(messages.findingsEmptyTitle),
        noResultsBody: intl.formatMessage(messages.findingsEmptyBody),
        noResultsTitle: intl.formatMessage(messages.findingsEmptyTitle),
        // The tab has no search input; the gateway and outcome filters
        // replace it.
        resultsCountContext: tableLabel,
        searchAriaLabel: tableLabel,
        searchPlaceholder: tableLabel,
      }}
      onClearFilters={() => {
        setGatewayFilterKey((key) => key + 1);
        onGatewayOptionsSearchChange("");
        onStateChange(
          { ...state, gatewayId: undefined, outcome: undefined, page: 1 },
          "filter",
        );
      }}
      onStateChange={changeTableState}
      pageSizeOptions={platformPolicyPageSizes}
      rows={findings.items}
      showSearch={false}
      state={tableState}
      statusContent={statusContent}
    />
  );

  return (
    <Stack hasGutter>
      <StackItem>
        <TabSectionHeading
          description={intl.formatMessage(messages.findingsDescription)}
          query={findings}
          refreshLabel={intl.formatMessage(messages.findingsRefresh)}
          title={intl.formatMessage(messages.findingsTabTitle)}
        />
      </StackItem>
      <StackItem>{table}</StackItem>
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
  findingsState,
  gatewayOptions,
  gateways,
  gatewaysState,
  isError,
  isLoading,
  isNotFound,
  isRetrying = false,
  isWriting,
  links,
  onConfirmDialog,
  onDialogChange,
  onDismissWriteFailure,
  onFindingsStateChange,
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

  if (isLoading || !policy || isError) {
    let status: PlatformPolicyLoadStatus = "load-error";
    if (isLoading) {
      status = "loading";
    } else if (isNotFound) {
      status = "not-found";
    }
    return (
      <PlatformPolicyLoadState
        isRetrying={isRetrying}
        listHref={links.listHref}
        onNavigate={links.onNavigate}
        onRetry={onRetry}
        status={status}
      />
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
                onTabChange(toDetailTab(key));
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
                <div className={detailTabPanelClassName}>
                  <OverviewTab globalMode={globalMode} policy={policy} />
                </div>
              </Tab>
              <Tab
                eventKey="gateways"
                title={
                  <TabTitleText>
                    {intl.formatMessage(messages.tabGateways)}
                  </TabTitleText>
                }
              >
                <div className={detailTabPanelClassName}>
                  <GatewaysTab
                    gateways={gateways}
                    globalMode={globalMode}
                    links={links}
                    onStateChange={onGatewaysStateChange}
                    state={gatewaysState}
                  />
                </div>
              </Tab>
              <Tab
                eventKey="findings"
                title={
                  <TabTitleText>
                    {findings.count === undefined
                      ? intl.formatMessage(messages.tabFindingsNoCount)
                      : intl.formatMessage(messages.tabFindings, {
                          count: findings.count,
                        })}
                  </TabTitleText>
                }
              >
                <div className={detailTabPanelClassName}>
                  <FindingsTab
                    findings={findings}
                    gatewayOptions={gatewayOptions}
                    onGatewayOptionsSearchChange={onGatewayOptionsSearchChange}
                    onStateChange={onFindingsStateChange}
                    state={findingsState}
                  />
                </div>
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
