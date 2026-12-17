import {
  GatewayStatus,
  policyMessages,
  ResourceTable,
  PolicyModeExplanationPopover,
  PolicyModeLabel,
  PolicyModeWithReason,
  policyResourceLabel,
  policyRuleResources,
  additionalRules,
  type PolicyMode,
  type ResourceTableColumn,
  type ResourceTableState,
  type ResourceTableStateChangeReason,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  Alert,
  AlertActionLink,
  Button,
  Card,
  CardBody,
  CardFooter,
  CardHeader,
  CardTitle,
  Content,
  DescriptionList,
  DescriptionListDescription,
  DescriptionListGroup,
  DescriptionListTerm,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  Flex,
  FlexItem,
  Grid,
  GridItem,
  Label,
  LabelGroup,
  PageSection,
  Spinner,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import { ActionsColumn, type IAction } from "@patternfly/react-table";
import { useEffect } from "react";
import { useIntl } from "react-intl";

import type {
  PlatformPolicy,
  PlatformPolicySettings,
} from "../../application/platform-policies/platform-policy-types";
import type { UrlStateChangeReason } from "../../lib/url-state";
import { platformPoliciesMessages as messages } from "./platform-policies-messages";
import {
  navigationLinkProps,
  PlatformPolicyDialogs,
  PlatformPolicyWriteAlert,
  type PlatformPolicyImpactView,
} from "./platform-policy-dialogs";
import { platformPolicyListView } from "./platform-policy-list";
import { platformPolicyPageSizes } from "./platform-policy-query-keys";
import {
  policyTargetSummary,
  rolloutStatusToken,
  rolloutSummary,
  type PlatformPolicyDialog,
  type PlatformPolicyWriteFailure,
} from "./platform-policy-summary";
import {
  platformPolicyListSortFields,
  platformPolicyNameSearchMaxLength,
  toPlatformPolicyPageSize,
  type PlatformPolicyListState,
} from "./platform-policy-url-state";

export interface PlatformPolicyLinks {
  createHref: string;
  detailHref: (policyId: string) => string;
  editHref: (policyId: string) => string;
  gatewaysHref: (policyId: string) => string;
  onNavigate: (href: string) => void;
}

export interface PlatformPoliciesPageProps {
  dialog?: PlatformPolicyDialog;
  /** The impact summary of the open confirmation (WEB-PADM-03). */
  dialogImpact: PlatformPolicyImpactView;
  /** The global enforcement impact summary (WEB-PADM-02, PLAT-PGP-24). */
  globalImpact: PlatformPolicyImpactView;
  isError: boolean;
  isLoading: boolean;
  isWriting: boolean;
  links: PlatformPolicyLinks;
  /** Search, sort, and paging of the list, kept in the URL (WEB-PADM-02). */
  listState: PlatformPolicyListState;
  onConfirmDialog: (dialog: PlatformPolicyDialog) => void;
  onDialogChange: (dialog: PlatformPolicyDialog | undefined) => void;
  onDismissWriteFailure: () => void;
  onListStateChange: (
    state: PlatformPolicyListState,
    reason: UrlStateChangeReason,
  ) => void;
  onRetry: () => void;
  policies: readonly PlatformPolicy[];
  settings?: PlatformPolicySettings;
  writeFailure?: PlatformPolicyWriteFailure;
}

function RolloutStatus({ policy }: { policy: PlatformPolicy }) {
  const intl = useIntl();
  const rollout = rolloutSummary(policy);
  const problems = [
    rollout.unsupported
      ? intl.formatMessage(messages.cannotEnforceCount, {
          count: rollout.unsupported,
        })
      : undefined,
    rollout.pending
      ? intl.formatMessage(messages.pendingCount, { count: rollout.pending })
      : undefined,
  ].filter((problem): problem is string => problem !== undefined);
  return (
    <Stack>
      <StackItem>
        <GatewayStatus
          label={intl.formatMessage(messages.appliedOn, {
            applied: rollout.applied,
            total: rollout.total,
          })}
          status={rolloutStatusToken[rollout.appearance]}
        />
      </StackItem>
      {problems.length ? (
        <StackItem>
          <Content component="small">{intl.formatList(problems)}</Content>
        </StackItem>
      ) : null}
    </Stack>
  );
}

/** Rule chips: resources a policy bounds plus rules shown as Cedar. */
export function PolicyRuleChips({
  numLabels = 2,
  policy,
}: {
  numLabels?: number;
  policy: Pick<PlatformPolicy, "rendered">;
}): React.ReactNode {
  const intl = useIntl();
  const extra = additionalRules(policy.rendered);
  return (
    <LabelGroup numLabels={numLabels}>
      {policyRuleResources(policy.rendered).map((resource) => (
        <Label isCompact key={resource}>
          {policyResourceLabel(intl, resource)}
        </Label>
      ))}
      {extra.map((rule, index) => (
        <Label
          isCompact
          key={`${String(index)}-${rule.cedar}`}
          variant="outline"
        >
          {intl.formatMessage(policyMessages.additionalRule)}
        </Label>
      ))}
    </LabelGroup>
  );
}

export function policyModeReason(
  globalMode: PolicyMode,
): "platform" | "policy" {
  return globalMode === "enforce" ? "platform" : "policy";
}

function PoliciesTable({
  globalMode,
  links,
  listState,
  onDialogChange,
  onListStateChange,
  policies,
}: {
  globalMode: PolicyMode;
  links: PlatformPolicyLinks;
  listState: PlatformPolicyListState;
  onDialogChange: (dialog: PlatformPolicyDialog) => void;
  onListStateChange: (
    state: PlatformPolicyListState,
    reason: UrlStateChangeReason,
  ) => void;
  policies: readonly PlatformPolicy[];
}) {
  const intl = useIntl();
  const globalEnforced = globalMode === "enforce";
  // Search, sort, and paging run on the loaded list (WEB-PADM-02.03).
  const { lastPage, rows, total } = platformPolicyListView(policies, listState);
  // A page past the end, after a delete or from a shared URL, moves to the
  // last page and replaces the history entry (WEB-PADM-02).
  const isPastLastPage = listState.page > lastPage;
  useEffect(() => {
    if (isPastLastPage) {
      onListStateChange({ ...listState, page: lastPage }, "page-correction");
    }
  }, [isPastLastPage, lastPage, listState, onListStateChange]);

  const actions = (policy: PlatformPolicy): IAction[] => [
    policy.enforcementMode === "enforce"
      ? {
          description: globalEnforced
            ? intl.formatMessage(messages.returnToAuditDisabled)
            : undefined,
          isAriaDisabled: globalEnforced,
          onClick: () => {
            onDialogChange({
              kind: "policy-mode",
              policyId: policy.id,
              to: "audit",
            });
          },
          title: intl.formatMessage(messages.returnToAudit),
        }
      : {
          description: globalEnforced
            ? intl.formatMessage(messages.startEnforcingDisabled)
            : undefined,
          isAriaDisabled: globalEnforced,
          onClick: () => {
            onDialogChange({
              kind: "policy-mode",
              policyId: policy.id,
              to: "enforce",
            });
          },
          title: intl.formatMessage(messages.startEnforcing),
        },
    {
      onClick: () => {
        links.onNavigate(links.editHref(policy.id));
      },
      title: intl.formatMessage(messages.editPolicy),
    },
    { isSeparator: true },
    {
      description: policy.builtIn
        ? intl.formatMessage(messages.builtInCannotDelete)
        : undefined,
      isAriaDisabled: policy.builtIn,
      isDanger: true,
      onClick: () => {
        onDialogChange({ kind: "delete", policyId: policy.id });
      },
      title: intl.formatMessage(messages.deletePolicy),
    },
  ];

  // Applies to and Rules have no scalar order (Approved Departures).
  const columns: ResourceTableColumn<PlatformPolicy>[] = [
    {
      id: "name",
      label: intl.formatMessage(messages.columnPolicy),
      render: (policy) => (
        <Button
          component="a"
          isInline
          variant="link"
          {...navigationLinkProps(
            links.detailHref(policy.id),
            links.onNavigate,
          )}
        >
          {policy.name}
        </Button>
      ),
      width: 20,
    },
    {
      id: "applies_to",
      label: intl.formatMessage(messages.columnAppliesTo),
      render: (policy) =>
        intl.formatMessage(
          messages.appliesTo,
          policyTargetSummary(policy.target),
        ),
      sortable: false,
      width: 15,
    },
    {
      id: "rules",
      label: intl.formatMessage(messages.columnRules),
      render: (policy) => <PolicyRuleChips policy={policy} />,
      sortable: false,
      width: 20,
    },
    {
      id: "enforcement",
      label: intl.formatMessage(messages.columnEnforcement),
      render: (policy) => (
        <PolicyModeWithReason
          enforced={policy.effectiveMode === "enforce"}
          reason={intl.formatMessage(
            globalEnforced
              ? policyMessages.reasonPlatformEnforced
              : policyMessages.reasonPolicySetting,
          )}
        />
      ),
      width: 15,
    },
    {
      id: "applied",
      label: intl.formatMessage(messages.columnApplied),
      render: (policy) => <RolloutStatus policy={policy} />,
      width: 20,
    },
    {
      id: "would_reject",
      label: intl.formatMessage(messages.columnWouldReject),
      render: (policy) =>
        policy.effectiveMode === "enforce"
          ? intl.formatMessage(messages.notApplicable)
          : policy.findingsLast24h.wouldReject,
      width: 10,
    },
  ];

  const tableState: ResourceTableState = {
    page: listState.page,
    pageSize: listState.size,
    query: listState.query,
    sortColumnId: listState.sort,
    sortDirection: listState.order,
  };
  const changeTableState = (
    state: ResourceTableState,
    reason: ResourceTableStateChangeReason,
  ) => {
    onListStateChange(
      {
        order: state.sortDirection,
        page: state.page,
        query: state.query,
        size: toPlatformPolicyPageSize(state.pageSize, listState.size),
        sort:
          platformPolicyListSortFields.find(
            (field) => field === state.sortColumnId,
          ) ?? listState.sort,
      },
      reason,
    );
  };

  return (
    <ResourceTable
      ariaLabel={intl.formatMessage(messages.tableLabel)}
      columns={columns}
      emptyAction={
        <Button
          component="a"
          variant="primary"
          {...navigationLinkProps(links.createHref, links.onNavigate)}
        >
          {intl.formatMessage(messages.createPolicy)}
        </Button>
      }
      getRowKey={(policy) => policy.id}
      id="platform-policies"
      itemCount={total}
      labels={{
        actions: intl.formatMessage(messages.columnActions),
        clearFilters: intl.formatMessage(messages.clearFilter),
        emptyBody: intl.formatMessage(messages.emptyBody),
        emptyTitle: intl.formatMessage(messages.emptyTitle),
        noResultsBody: intl.formatMessage(messages.noMatchesBody),
        noResultsTitle: intl.formatMessage(messages.noMatchesTitle),
        resultsCountContext: intl.formatMessage(messages.resultsCountContext),
        searchAriaLabel: intl.formatMessage(messages.filterLabel),
        searchPlaceholder: intl.formatMessage(messages.filterPlaceholder),
      }}
      onStateChange={changeTableState}
      pageSizeOptions={platformPolicyPageSizes}
      renderRowAction={(policy) => (
        <ActionsColumn
          items={actions(policy)}
          popperProps={{ position: "right" }}
        />
      )}
      rows={rows}
      searchMaxLength={platformPolicyNameSearchMaxLength}
      state={tableState}
      statusContent={
        isPastLastPage ? (
          <Spinner aria-label={intl.formatMessage(messages.loading)} />
        ) : undefined
      }
    />
  );
}

function CardHeading({ children }: { children: React.ReactNode }) {
  return (
    <CardHeader>
      <CardTitle>
        <Flex
          alignItems={{ default: "alignItemsCenter" }}
          gap={{ default: "gapSm" }}
        >
          {children}
        </Flex>
      </CardTitle>
    </CardHeader>
  );
}

/**
 * Platform policies list with the global enforcement toggle (WEB-PADM-02/03).
 * A pure view: the route container supplies loaded data and callbacks.
 */
export function PlatformPoliciesPage({
  dialog,
  dialogImpact,
  globalImpact,
  isError,
  isLoading,
  isWriting,
  links,
  listState,
  onConfirmDialog,
  onDialogChange,
  onDismissWriteFailure,
  onListStateChange,
  onRetry,
  policies,
  settings,
  writeFailure,
}: PlatformPoliciesPageProps): React.ReactNode {
  const intl = useIntl();
  const globalMode: PolicyMode = settings?.mode ?? "audit";
  const globalEnforced = globalMode === "enforce";
  const isEmpty = !isLoading && !isError && policies.length === 0;
  // Rollout problems come from the server-computed counts (UIS-PERF-02 rule 4).
  const unsupported = policies.filter(({ rollout }) => rollout.unsupported > 0);
  const auditPolicies = policies.filter(
    ({ effectiveMode }) => effectiveMode === "audit",
  );
  // The fleet-wide summary comes from the global enforcement impact summary
  // (WEB-PADM-02, PLAT-PGP-24), never from per-gateway rows.
  const fleet = globalImpact.data;
  const wouldReject = fleet?.wouldReject24h ?? 0;
  const noAuditFindings = globalEnforced || auditPolicies.length === 0;

  let body: React.ReactNode;
  if (isLoading) {
    body = <Spinner aria-label={intl.formatMessage(messages.loading)} />;
  } else if (isError) {
    body = (
      <EmptyState
        headingLevel="h2"
        titleText={intl.formatMessage(messages.loadErrorTitle)}
      >
        <EmptyStateBody>
          {intl.formatMessage(messages.loadErrorBody)}
        </EmptyStateBody>
        <EmptyStateFooter>
          <EmptyStateActions>
            <Button onClick={onRetry} variant="primary">
              {intl.formatMessage(messages.retry)}
            </Button>
          </EmptyStateActions>
        </EmptyStateFooter>
      </EmptyState>
    );
  } else {
    body = (
      <Grid hasGutter>
        {writeFailure ? (
          <GridItem>
            <PlatformPolicyWriteAlert
              failure={writeFailure}
              onDismiss={onDismissWriteFailure}
            />
          </GridItem>
        ) : null}
        {unsupported.map((policy) => {
          return (
            <GridItem key={policy.id}>
              <Alert
                actionLinks={
                  <AlertActionLink
                    component="a"
                    {...navigationLinkProps(
                      links.gatewaysHref(policy.id),
                      links.onNavigate,
                    )}
                  >
                    {intl.formatMessage(messages.reviewRollout)}
                  </AlertActionLink>
                }
                isInline
                title={intl.formatMessage(messages.unsupportedAlertTitle, {
                  count: policy.rollout.unsupported,
                  name: policy.name,
                })}
                variant="warning"
              >
                {intl.formatMessage(messages.unsupportedAlertBodyCount)}
              </Alert>
            </GridItem>
          );
        })}
        <GridItem lg={6}>
          <Card isFullHeight>
            <CardHeading>
              <FlexItem>
                <Title headingLevel="h2" size="lg">
                  {intl.formatMessage(policyMessages.platformEnforcement)}
                </Title>
              </FlexItem>
              <FlexItem>
                <PolicyModeLabel enforced={globalEnforced} />
              </FlexItem>
              <FlexItem>
                <PolicyModeExplanationPopover globalMode={globalMode} />
              </FlexItem>
            </CardHeading>
            <CardBody>
              <Stack hasGutter>
                <StackItem>
                  <Content component="p">
                    {intl.formatMessage(
                      globalEnforced
                        ? messages.enforcementDescriptionEnforce
                        : messages.enforcementDescriptionAudit,
                    )}
                  </Content>
                </StackItem>
                {globalEnforced ? null : (
                  <StackItem>
                    <DescriptionList isCompact isHorizontal>
                      <DescriptionListGroup>
                        <DescriptionListTerm>
                          {intl.formatMessage(messages.enforcedByPolicySetting)}
                        </DescriptionListTerm>
                        <DescriptionListDescription>
                          {intl.formatMessage(messages.policiesOfTotal, {
                            count: policies.filter(
                              ({ enforcementMode }) =>
                                enforcementMode === "enforce",
                            ).length,
                            total: policies.length,
                          })}
                        </DescriptionListDescription>
                      </DescriptionListGroup>
                    </DescriptionList>
                  </StackItem>
                )}
              </Stack>
            </CardBody>
            <CardFooter>
              <Button
                isDisabled={!settings}
                onClick={() => {
                  onDialogChange({
                    kind: "global-mode",
                    to: globalEnforced ? "audit" : "enforce",
                  });
                }}
                variant="secondary"
              >
                {intl.formatMessage(
                  globalEnforced
                    ? messages.switchToAudit
                    : messages.switchToEnforced,
                )}
              </Button>
            </CardFooter>
          </Card>
        </GridItem>
        <GridItem lg={6}>
          <Card isFullHeight>
            <CardHeading>
              <FlexItem>
                <Title headingLevel="h2" size="lg">
                  {intl.formatMessage(messages.findingsTitle)}
                </Title>
              </FlexItem>
              {!noAuditFindings && fleet && wouldReject > 0 ? (
                <FlexItem>
                  <GatewayStatus
                    label={intl.formatMessage(
                      messages.findingsWouldBeRejected,
                      { count: wouldReject },
                    )}
                    status="warning"
                  />
                </FlexItem>
              ) : null}
            </CardHeading>
            <CardBody>
              {noAuditFindings ? (
                <Content component="p">
                  {intl.formatMessage(messages.findingsNothing)}
                </Content>
              ) : globalImpact.isLoading ? (
                <Spinner
                  aria-label={intl.formatMessage(
                    messages.findingsSummaryLoading,
                  )}
                  size="lg"
                />
              ) : !fleet ? (
                <Content component="p">
                  {intl.formatMessage(messages.findingsSummaryError)}
                </Content>
              ) : (
                <DescriptionList
                  columnModifier={{ default: "1Col", md: "3Col" }}
                  displaySize="lg"
                >
                  <DescriptionListGroup>
                    <DescriptionListTerm>
                      {intl.formatMessage(messages.findingsWouldReject)}
                    </DescriptionListTerm>
                    <DescriptionListDescription>
                      {intl.formatMessage(messages.operationsCount, {
                        count: wouldReject,
                      })}
                    </DescriptionListDescription>
                  </DescriptionListGroup>
                  <DescriptionListGroup>
                    <DescriptionListTerm>
                      {intl.formatMessage(messages.findingsWouldAddDefaults)}
                    </DescriptionListTerm>
                    <DescriptionListDescription>
                      {intl.formatMessage(messages.operationsCount, {
                        count: fleet.wouldAddDefaults24h,
                      })}
                    </DescriptionListDescription>
                  </DescriptionListGroup>
                  <DescriptionListGroup>
                    <DescriptionListTerm>
                      {intl.formatMessage(messages.findingsGatewaysAffected)}
                    </DescriptionListTerm>
                    <DescriptionListDescription>
                      {intl.formatMessage(messages.countOfTotal, {
                        count: fleet.affectedGateways,
                        total: fleet.gateways,
                      })}
                    </DescriptionListDescription>
                  </DescriptionListGroup>
                </DescriptionList>
              )}
            </CardBody>
          </Card>
        </GridItem>
        <GridItem>
          <Card>
            <CardHeader>
              <CardTitle>
                <Title headingLevel="h2" size="lg">
                  {intl.formatMessage(messages.policiesTitle)}
                </Title>
              </CardTitle>
            </CardHeader>
            <CardBody>
              <PoliciesTable
                globalMode={globalMode}
                links={links}
                listState={listState}
                onDialogChange={onDialogChange}
                onListStateChange={onListStateChange}
                policies={policies}
              />
            </CardBody>
          </Card>
        </GridItem>
      </Grid>
    );
  }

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
            <Title headingLevel="h1" size="2xl">
              {intl.formatMessage(messages.pageTitle)}
            </Title>
            <Content component="p">
              {intl.formatMessage(messages.pageDescription)}
            </Content>
          </FlexItem>
          {isEmpty ? null : (
            <FlexItem>
              <Button
                component="a"
                variant="primary"
                {...navigationLinkProps(links.createHref, links.onNavigate)}
              >
                {intl.formatMessage(messages.createPolicy)}
              </Button>
            </FlexItem>
          )}
        </Flex>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="secondary"
      >
        {body}
      </PageSection>
      <PlatformPolicyDialogs
        dialog={dialog}
        impact={dialogImpact}
        isWriting={isWriting}
        onClose={() => {
          onDialogChange(undefined);
        }}
        onConfirm={onConfirmDialog}
        policies={policies}
      />
    </>
  );
}
