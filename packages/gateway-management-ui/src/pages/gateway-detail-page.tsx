import {
  Alert,
  AlertActionCloseButton,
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
  Flex,
  FlexItem,
  Grid,
  GridItem,
  PageSection,
  Stack,
  StackItem,
  Tab,
  Tabs,
  TabTitleText,
  Title,
} from "@patternfly/react-core";
import { ExternalLinkAltIcon, SyncAltIcon } from "@patternfly/react-icons";
import { useQuery } from "@tanstack/react-query";
import { useCallback, useRef, useState } from "react";
import { FormattedMessage, useIntl } from "react-intl";
import {
  defaultOpenShellGatewayServiceAccountListRequest,
  type GatewayAccessListRequest,
  type GatewayRecord,
  type OpenShellGatewayServiceAccountListRequest,
} from "../application/gateway-types";
import { useGatewayUi } from "../gateway-ui-provider";
import { useConsoleWaitTracker } from "../gateways/console-wait-tracker";
import {
  type GatewayConnection,
  gatewayStatusAppearance,
} from "../gateways/gateway-connections";
import { GatewayConnectionSteps } from "../gateways/gateway-connection-steps";
import {
  GatewayDetailHeader,
  GatewayEndpointCopy,
} from "../gateways/gateway-detail-header";
import {
  GatewayProvisioningStepper,
  userFacingProvisioningConditions,
} from "../gateways/gateway-provisioning-stepper";
import {
  deletedGatewayNavigation,
  gatewayNeedsStatusPolling,
  gatewayPlacementDetailQueryKey,
  gatewayPlacementStaleMilliseconds,
  gatewayQueryKey,
  gatewayStatusPollMilliseconds,
  toGatewayConnection,
} from "../gateways/gateway-data";
import {
  gatewayLoadFailureStatus,
  GatewayLoadState,
  type GatewayLoadStatus,
} from "../gateways/gateway-load-state";
import { GatewayStatus } from "../gateways/gateway-status";
import { AccessPage } from "../access/access-page";
import { type GatewayCollectionStateChangeReason } from "../shared/resource-table";
import { ServiceAccountsPage } from "../service-accounts/service-accounts-page";
import { GatewayCreatedBy } from "../shared/service-account-marker";
import { detailTabPanelClassName } from "../shared/detail-tab-panel";
import { useRetry } from "../shared/use-retry";
import { type ServiceAccountLeaveGuard } from "../service-accounts/service-account-create-dialog";
import {
  isServiceAccountExpiringSoon,
  serviceAccountListQueryKey,
} from "../service-accounts/service-account-data";
import { messages } from "../messages";
import {
  GatewayPoliciesTab,
  sandboxResourcesFromDefaults,
} from "../policies/gateway-policies-tab";
import { gatewayPoliciesMessages } from "../policies/gateway-policies-messages";
import {
  gatewayEffectivePoliciesQueryKey,
  gatewayEffectivePoliciesStaleMilliseconds,
} from "../policies/policy-data";
import { ciTrustMessages } from "../ci-trusts/ci-trust-messages";
import { GatewayCiTrustsTab } from "../ci-trusts/gateway-ci-trusts-tab";
import { GatewayCreatedDate, GatewaySuccessAlerts } from "./gateway-page-parts";
import styles from "./gateway-pages.module.css";

function GatewayDetailClusterName({ gateway }: { gateway: GatewayConnection }) {
  const intl = useIntl();
  const { gateways } = useGatewayUi();
  const clusterId = gateway.clusterId;
  const placementQuery = useQuery({
    queryFn: ({ signal }) => gateways.getGatewayPlacement(clusterId, signal),
    queryKey: gatewayPlacementDetailQueryKey(clusterId),
    staleTime: gatewayPlacementStaleMilliseconds,
  });

  if (placementQuery.isPending) {
    return (
      <span role="status">
        {intl.formatMessage(messages.loadingClusterName)}
      </span>
    );
  }
  if (placementQuery.isError) {
    return (
      <>
        {intl.formatMessage(messages.unknownValue)}{" "}
        <Button
          isInline
          onClick={() => void placementQuery.refetch()}
          variant="link"
        >
          {intl.formatMessage(messages.retry)}
        </Button>
      </>
    );
  }
  return placementQuery.data.name;
}

export type GatewayDetailTab =
  | "ci-trusts"
  | "connection"
  | "details"
  | "policies"
  | "service-accounts"
  | "services"
  | "user-access";

export type GatewayDetailAttention =
  | "gateway-health"
  | "sandbox-expiring"
  | "sandbox-idle"
  | "service-account-expiring";

const gatewayDetailAttentions: readonly GatewayDetailAttention[] = [
  "gateway-health",
  "sandbox-expiring",
  "sandbox-idle",
  "service-account-expiring",
];

/** Normalizes an attention value so unknown values do not create UI states. */
export function toGatewayDetailAttention(
  value: string | null | undefined,
): GatewayDetailAttention | undefined {
  return value && (gatewayDetailAttentions as readonly string[]).includes(value)
    ? (value as GatewayDetailAttention)
    : undefined;
}

/** Every gateway detail tab, for URL-state schemas (WEB-GLIS-34). */
export const gatewayDetailTabs: readonly GatewayDetailTab[] = [
  "details",
  "connection",
  "services",
  "user-access",
  "service-accounts",
  "policies",
  "ci-trusts",
];

/** Normalizes an arbitrary tab value, defaulting unknown values to Details. */
export function toGatewayDetailTab(
  value: string | null | undefined,
): GatewayDetailTab {
  return value && (gatewayDetailTabs as readonly string[]).includes(value)
    ? (value as GatewayDetailTab)
    : "details";
}

export interface GatewayPageProps {
  services?: React.ReactNode;
  servicesDenied?: React.ReactNode;
  /**
   * User access table state, kept by the host in the `access-` prefixed URL
   * parameters (WEB-GLIS-34). The tab keeps its own state when it is not set.
   */
  accessCollectionState?: GatewayAccessListRequest;
  activeTab?: GatewayDetailTab;
  attention?: GatewayDetailAttention;
  gateway?: GatewayRecord;
  gatewayId: string;
  /** Policy whose details drawer is open when the Policies tab first renders. */
  initialPolicyName?: string;
  isProvisioningSession?: boolean;
  onAccessCollectionStateChange?: (
    collectionState: GatewayAccessListRequest,
    reason: GatewayCollectionStateChangeReason,
  ) => void;
  onAttentionDismiss?: (attention: GatewayDetailAttention) => void;
  onDeleted?: (gatewayName: string) => Promise<void> | void;
  onLeaveGuardChange?: (guard: ServiceAccountLeaveGuard | null) => void;
  onServiceAccountCollectionStateChange?: (
    collectionState: OpenShellGatewayServiceAccountListRequest,
    reason: GatewayCollectionStateChangeReason,
  ) => void;
  onTabChange?: (tab: GatewayDetailTab) => void;
  serviceAccountCollectionState?: OpenShellGatewayServiceAccountListRequest;
}

function servicesTab(
  id: string,
  active: GatewayDetailTab,
  content: React.ReactNode,
) {
  return (
    <Tab
      eventKey="services"
      title={
        <TabTitleText>
          <FormattedMessage
            id="gateway.tab.services"
            description="Services exposed through the selected gateway"
            defaultMessage="Services"
          />
        </TabTitleText>
      }
    >
      <div className={detailTabPanelClassName} key={id}>
        {active === "services" ? content : null}
      </div>
    </Tab>
  );
}

export function GatewayPage({
  services: panel,
  servicesDenied,
  accessCollectionState,
  activeTab,
  attention,
  gateway,
  gatewayId,
  initialPolicyName,
  isProvisioningSession = false,
  onAccessCollectionStateChange,
  onAttentionDismiss,
  onDeleted,
  onLeaveGuardChange,
  onServiceAccountCollectionStateChange,
  onTabChange,
  serviceAccountCollectionState,
}: GatewayPageProps) {
  const intl = useIntl();
  const { gateways, navigation } = useGatewayUi();
  const trackConsoleWait = useConsoleWaitTracker();
  const [localTab, setLocalTab] = useState<GatewayDetailTab>("details");
  const requested = activeTab ?? localTab;
  // The service-accounts tab may register a guard while it holds an
  // unrecoverable one-time secret. Consulting it here prevents a tab switch from
  // silently unmounting the dialog and discarding that secret. The same guard is
  // forwarded to the host (via onLeaveGuardChange) so a route-level blocker can
  // also intercept SPA route changes and browser Back/Forward.
  const leaveGuardRef = useRef<ServiceAccountLeaveGuard | null>(null);
  const registerLeaveGuard = useCallback(
    (guard: ServiceAccountLeaveGuard | null) => {
      leaveGuardRef.current = guard;
      onLeaveGuardChange?.(guard);
    },
    [onLeaveGuardChange],
  );
  const changeTab = (tab: GatewayDetailTab) => {
    const applyTab = () => {
      if (onTabChange) {
        onTabChange(tab);
      } else {
        setLocalTab(tab);
      }
    };
    const guard = leaveGuardRef.current;
    if (tab !== currentTab && guard?.shouldBlock()) {
      // Cancelling keeps the current tab, so there is nothing to undo.
      const keepCurrentTab = () => undefined;
      guard.confirmLeave({ onCancel: keepCurrentTab, onConfirm: applyTab });
      return;
    }
    applyTab();
  };
  const [renamedGatewayName, setRenamedGatewayName] = useState<string>();
  const serviceAccountAttentionQuery = useQuery({
    enabled: gatewayId.length > 0,
    queryFn: ({ signal }) =>
      gateways.listOpenShellGatewayServiceAccounts(
        gatewayId,
        defaultOpenShellGatewayServiceAccountListRequest,
        signal,
      ),
    queryKey: serviceAccountListQueryKey(
      gatewayId,
      defaultOpenShellGatewayServiceAccountListRequest,
    ),
    refetchIntervalInBackground: false,
    retry: false,
    staleTime: 5_000,
  });
  const gatewayQuery = useQuery({
    enabled: gateway === undefined && gatewayId.length > 0,
    queryFn: ({ signal }) => gateways.getGateway(gatewayId, signal),
    queryKey: gatewayQueryKey(gatewayId),
    refetchInterval: ({ state }) => {
      if (!state.data) {
        return false;
      }
      return gatewayNeedsStatusPolling(
        state.data,
        trackConsoleWait(state.data.id, state.data),
      )
        ? gatewayStatusPollMilliseconds
        : false;
    },
    refetchIntervalInBackground: false,
  });
  const services = (gateway ?? gatewayQuery.data)?.canManageServices
    ? panel
    : undefined;
  const currentTab =
    requested === "services" && !services ? "details" : requested;
  const gatewayRetry = useRetry(() => gatewayQuery.refetch());
  // The Connection tab's sandbox command uses the fleet default resources
  // from the effective policies read (WEB-GLIS-11, WEB-GLIS-26.02).
  const connectionPoliciesQuery = useQuery({
    enabled:
      currentTab === "connection" &&
      gateways.getGatewayEffectivePolicies !== undefined &&
      gatewayId.length > 0,
    queryFn: ({ signal }) => {
      if (!gateways.getGatewayEffectivePolicies) {
        throw new Error("effective policies are unavailable");
      }
      return gateways.getGatewayEffectivePolicies(gatewayId, signal);
    },
    queryKey: gatewayEffectivePoliciesQueryKey(gatewayId),
    retry: false,
    staleTime: gatewayEffectivePoliciesStaleMilliseconds,
  });
  const visibleGateway = gateway ?? gatewayQuery.data;

  // Without the gateway record the page shows only the load state and a link
  // back to the gateway list: no heading, tabs, or actions (WEB-GLIS-30). A
  // Retry refetch resets the query to pending, so the recoverable state stays
  // until the refetch settles; only the first request shows the spinner.
  if (!visibleGateway) {
    let detailLoadStatus: GatewayLoadStatus = "not-found";
    if (gatewayQuery.isError) {
      detailLoadStatus = gatewayLoadFailureStatus("detail", gatewayQuery.error);
    } else if (gatewayRetry.isRetrying) {
      detailLoadStatus = "recoverable";
    } else if (gatewayQuery.isPending) {
      detailLoadStatus = "loading";
    }
    return (
      <PageSection hasBodyWrapper={false} isFilled variant="secondary">
        <GatewayLoadState
          isRetrying={gatewayRetry.isRetrying}
          onRetry={gatewayRetry.retry}
          page="detail"
          status={detailLoadStatus}
        />
      </PageSection>
    );
  }

  if (
    requested === "services" &&
    !visibleGateway.canManageServices &&
    servicesDenied
  ) {
    return <>{servicesDenied}</>;
  }

  const connection = toGatewayConnection(visibleGateway);
  // Anchor the console-ready deadline the detail header shows to when the UI
  // first observed this gateway awaiting its console, matching the polling clock
  // above rather than the gateway's createdAt.
  const consoleWaitStartedAt = trackConsoleWait(
    visibleGateway.id,
    visibleGateway,
  );
  const conditions = userFacingProvisioningConditions(
    visibleGateway.provisioningConditions ?? [],
  );
  const successfullyProvisioned =
    connection.phase?.toLocaleLowerCase() === "running" &&
    gatewayStatusAppearance(connection.status) === "success" &&
    conditions.every((condition) => condition.conditionStatus === "Complete");
  const showProvisioningStepper =
    isProvisioningSession || !successfullyProvisioned;
  const gatewayStatusTone = gatewayStatusAppearance(connection.status);
  const showGatewayHealthAttention =
    gatewayStatusTone === "warning" || gatewayStatusTone === "danger";
  const expiringServiceAccounts = (
    serviceAccountAttentionQuery.data?.items ?? []
  ).filter((account) => isServiceAccountExpiringSoon(account));
  const showServiceAccountAttention = expiringServiceAccounts.length > 0;

  return (
    <>
      <GatewaySuccessAlerts
        onDismissRenamed={() => {
          setRenamedGatewayName(undefined);
        }}
        renamedGatewayName={renamedGatewayName}
      />
      <PageSection
        data-page-region="header"
        hasBodyWrapper={false}
        variant="default"
      >
        <GatewayDetailHeader
          consoleWaitStartedAt={consoleWaitStartedAt}
          description={<FormattedMessage {...messages.gatewayDetailPurpose} />}
          gateway={connection}
          onDeleted={() => {
            if (onDeleted) {
              void onDeleted(connection.name);
            } else {
              void navigation.navigate(
                navigation.collectionHref,
                deletedGatewayNavigation(connection.name),
              );
            }
          }}
          onRenamed={setRenamedGatewayName}
        />
      </PageSection>
      {showProvisioningStepper && (
        <PageSection hasBodyWrapper={false}>
          <div className={styles.provisioningStepper}>
            <GatewayProvisioningStepper
              conditions={visibleGateway.provisioningConditions ?? []}
              consoleReady={Boolean(connection.consoleUrl)}
              phase={visibleGateway.phase}
            />
          </div>
        </PageSection>
      )}
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="default"
      >
        <Tabs
          activeKey={currentTab}
          aria-label={intl.formatMessage(messages.connectionTabsLabel)}
          mountOnEnter
          onSelect={(_event, eventKey) => {
            changeTab(toGatewayDetailTab(String(eventKey)));
          }}
          unmountOnExit
        >
          <Tab
            eventKey="details"
            title={
              <TabTitleText>
                <FormattedMessage {...messages.detailsTab} />
              </TabTitleText>
            }
          >
            <Stack className={detailTabPanelClassName} hasGutter>
              <StackItem>
                {showGatewayHealthAttention ? (
                  <Alert
                    actionClose={
                      attention === "gateway-health" ? (
                        <AlertActionCloseButton
                          aria-label={intl.formatMessage(
                            messages.dismissGatewayAttention,
                          )}
                          onClose={() => {
                            onAttentionDismiss?.("gateway-health");
                          }}
                        />
                      ) : undefined
                    }
                    actionLinks={
                      connection.consoleUrl ? (
                        <Button
                          component="a"
                          href={`${connection.consoleUrl}/sandboxes`}
                          isInline
                          rel="noopener noreferrer"
                          target="_blank"
                          variant="link"
                        >
                          <FormattedMessage {...messages.viewAllSandboxes} />
                        </Button>
                      ) : undefined
                    }
                    isInline
                    title={intl.formatMessage(messages.gatewayNeedsAttention)}
                    variant={
                      gatewayStatusTone === "danger" ? "danger" : "warning"
                    }
                  >
                    {typeof connection.activeSandboxCount === "number" ? (
                      <FormattedMessage
                        {...messages.gatewayHealthAttentionBodyWithCount}
                        values={{
                          activeSandboxCount: connection.activeSandboxCount,
                        }}
                      />
                    ) : (
                      <FormattedMessage
                        {...messages.gatewayHealthAttentionBody}
                      />
                    )}
                  </Alert>
                ) : null}
                {showServiceAccountAttention ? (
                  <Alert
                    actionClose={
                      attention === "service-account-expiring" ? (
                        <AlertActionCloseButton
                          aria-label={intl.formatMessage(
                            messages.dismissGatewayAttention,
                          )}
                          onClose={() => {
                            onAttentionDismiss?.("service-account-expiring");
                          }}
                        />
                      ) : undefined
                    }
                    actionLinks={
                      <Button
                        isInline
                        onClick={() => {
                          changeTab("service-accounts");
                        }}
                        variant="link"
                      >
                        <FormattedMessage {...messages.reviewServiceAccounts} />
                      </Button>
                    }
                    isInline
                    title={intl.formatMessage(
                      messages.serviceAccountExpiringTitle,
                      { count: expiringServiceAccounts.length },
                    )}
                    variant="warning"
                  >
                    <FormattedMessage
                      {...messages.serviceAccountExpiringBody}
                    />
                  </Alert>
                ) : null}
              </StackItem>
              <StackItem>
                <Flex
                  justifyContent={{ default: "justifyContentSpaceBetween" }}
                >
                  <FlexItem>
                    <Title headingLevel="h2" size="xl">
                      <FormattedMessage {...messages.details} />
                    </Title>
                    <Content component="p">
                      <FormattedMessage {...messages.detailsTabDescription} />
                    </Content>
                  </FlexItem>
                  <FlexItem>
                    <Button
                      aria-label={intl.formatMessage(
                        messages.refreshGatewayDetails,
                      )}
                      icon={<SyncAltIcon />}
                      onClick={() => void gatewayQuery.refetch()}
                      variant="plain"
                    />
                  </FlexItem>
                </Flex>
              </StackItem>
              <StackItem>
                <Card>
                  <CardHeader>
                    <CardTitle>
                      <Title headingLevel="h2" size="xl">
                        <FormattedMessage {...messages.overview} />
                      </Title>
                    </CardTitle>
                  </CardHeader>
                  <CardBody>
                    <Grid hasGutter>
                      <GridItem lg={6} span={12}>
                        <DescriptionList>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.status} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              <GatewayStatus status={connection.status} />
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.sandboxes} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              {typeof connection.activeSandboxCount === "number"
                                ? connection.activeSandboxCount
                                : intl.formatMessage(messages.unknownValue)}
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.clusterType} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              {connection.clusterType?.trim() ? (
                                connection.clusterType
                              ) : (
                                <FormattedMessage {...messages.unknownValue} />
                              )}
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                        </DescriptionList>
                      </GridItem>
                      <GridItem lg={6} span={12}>
                        <DescriptionList>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.version} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              {connection.gatewayVersion?.trim() ? (
                                connection.gatewayVersion
                              ) : (
                                <FormattedMessage {...messages.unknownValue} />
                              )}
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.created} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              <GatewayCreatedDate
                                createdAt={connection.createdAt}
                              />
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.createdBy} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              <GatewayCreatedBy
                                createdBy={connection.createdBy}
                                createdByServiceAccountId={
                                  connection.createdByServiceAccountId
                                }
                              />
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                        </DescriptionList>
                      </GridItem>
                      <GridItem span={12}>
                        <Flex
                          alignItems={{ default: "alignItemsFlexEnd" }}
                          flexWrap={{ default: "wrap" }}
                          justifyContent={{
                            default: "justifyContentSpaceBetween",
                          }}
                        >
                          <FlexItem grow={{ default: "grow" }}>
                            <DescriptionList>
                              <DescriptionListGroup>
                                <DescriptionListTerm>
                                  <FormattedMessage
                                    {...messages.gatewayEndpoint}
                                  />
                                </DescriptionListTerm>
                                <DescriptionListDescription>
                                  {connection.endpoint ? (
                                    <GatewayEndpointCopy gateway={connection} />
                                  ) : (
                                    <FormattedMessage
                                      {...messages.unknownValue}
                                    />
                                  )}
                                </DescriptionListDescription>
                              </DescriptionListGroup>
                            </DescriptionList>
                          </FlexItem>
                          {connection.consoleUrl ? (
                            <FlexItem>
                              <Button
                                component="a"
                                href={connection.consoleUrl}
                                icon={<ExternalLinkAltIcon />}
                                iconPosition="end"
                                rel="noopener noreferrer"
                                target="_blank"
                                variant="secondary"
                              >
                                <FormattedMessage
                                  {...messages.openGatewayConsole}
                                />
                              </Button>
                            </FlexItem>
                          ) : null}
                        </Flex>
                      </GridItem>
                    </Grid>
                  </CardBody>
                </Card>
              </StackItem>
              <StackItem>
                <Grid hasGutter>
                  <GridItem lg={6} span={12}>
                    <Card>
                      <CardHeader>
                        <CardTitle>
                          <Title headingLevel="h2" size="xl">
                            <FormattedMessage {...messages.identity} />
                          </Title>
                        </CardTitle>
                      </CardHeader>
                      <CardBody>
                        <DescriptionList>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.gatewayId} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              {visibleGateway.id}
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.namespace} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              {visibleGateway.namespace}
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                        </DescriptionList>
                      </CardBody>
                    </Card>
                  </GridItem>
                  <GridItem lg={6} span={12}>
                    <Card>
                      <CardHeader>
                        <CardTitle>
                          <Title headingLevel="h2" size="xl">
                            <FormattedMessage {...messages.placement} />
                          </Title>
                        </CardTitle>
                      </CardHeader>
                      <CardBody>
                        <DescriptionList>
                          <DescriptionListGroup>
                            <DescriptionListTerm>
                              <FormattedMessage {...messages.cluster} />
                            </DescriptionListTerm>
                            <DescriptionListDescription>
                              <GatewayDetailClusterName gateway={connection} />
                            </DescriptionListDescription>
                          </DescriptionListGroup>
                        </DescriptionList>
                      </CardBody>
                    </Card>
                  </GridItem>
                </Grid>
              </StackItem>
            </Stack>
          </Tab>
          <Tab
            eventKey="connection"
            title={
              <TabTitleText>
                <FormattedMessage {...messages.connectionTab} />
              </TabTitleText>
            }
          >
            <Stack className={detailTabPanelClassName} hasGutter>
              <StackItem>
                <Flex
                  justifyContent={{ default: "justifyContentSpaceBetween" }}
                >
                  <FlexItem>
                    <Title headingLevel="h2" size="xl">
                      <FormattedMessage {...messages.connectionTab} />
                    </Title>
                    <Content component="p">
                      <FormattedMessage
                        {...messages.connectionTabDescription}
                      />
                    </Content>
                  </FlexItem>
                  <FlexItem>
                    <Button
                      aria-label={intl.formatMessage(
                        messages.refreshGatewayDetails,
                      )}
                      icon={<SyncAltIcon />}
                      onClick={() => void gatewayQuery.refetch()}
                      variant="plain"
                    />
                  </FlexItem>
                </Flex>
              </StackItem>
              <StackItem>
                <GatewayConnectionSteps
                  gateway={connection}
                  sandboxResources={
                    connectionPoliciesQuery.data
                      ? sandboxResourcesFromDefaults(
                          connectionPoliciesQuery.data.defaults,
                        )
                      : undefined
                  }
                  isProvisioning={
                    !connection.phase ||
                    connection.phase.toLocaleLowerCase() === "pending" ||
                    connection.phase.toLocaleLowerCase() === "provisioning"
                  }
                />
              </StackItem>
              <StackItem>
                <Card>
                  <CardHeader>
                    <CardTitle>
                      <Title headingLevel="h2" size="xl">
                        <FormattedMessage {...messages.automateThisGateway} />
                      </Title>
                    </CardTitle>
                  </CardHeader>
                  <CardBody>
                    <Content component="p">
                      <FormattedMessage
                        {...messages.automateThisGatewayDescription}
                      />
                    </Content>
                    <Button
                      isInline
                      onClick={() => {
                        changeTab("service-accounts");
                      }}
                      variant="link"
                    >
                      <FormattedMessage {...messages.viewServiceAccounts} />
                    </Button>
                  </CardBody>
                </Card>
              </StackItem>
            </Stack>
          </Tab>
          {!!services && servicesTab(gatewayId, currentTab, services)}
          <Tab
            eventKey="user-access"
            title={
              <TabTitleText>
                <FormattedMessage {...messages.userAccessTab} />
              </TabTitleText>
            }
          >
            <div className={detailTabPanelClassName}>
              <AccessPage
                collectionState={accessCollectionState}
                gatewayId={gatewayId}
                isActive={currentTab === "user-access"}
                key={gatewayId}
                onCollectionStateChange={onAccessCollectionStateChange}
              />
            </div>
          </Tab>
          <Tab
            eventKey="service-accounts"
            title={
              <TabTitleText>
                <FormattedMessage {...messages.serviceAccountsTab} />
              </TabTitleText>
            }
          >
            <div className={detailTabPanelClassName}>
              <ServiceAccountsPage
                collectionState={serviceAccountCollectionState}
                expiringServiceAccounts={expiringServiceAccounts}
                gatewayId={gatewayId}
                isActive={currentTab === "service-accounts"}
                key={gatewayId}
                onCollectionStateChange={onServiceAccountCollectionStateChange}
                registerLeaveGuard={registerLeaveGuard}
              />
            </div>
          </Tab>
          <Tab
            eventKey="policies"
            title={
              <TabTitleText>
                <FormattedMessage {...gatewayPoliciesMessages.tab} />
              </TabTitleText>
            }
          >
            <div className={detailTabPanelClassName}>
              <GatewayPoliciesTab
                gatewayId={gatewayId}
                gatewayName={connection.name}
                initialPolicyName={initialPolicyName}
                isActive={currentTab === "policies"}
                key={gatewayId}
              />
            </div>
          </Tab>
          <Tab
            eventKey="ci-trusts"
            title={
              <TabTitleText>
                <FormattedMessage {...ciTrustMessages.tab} />
              </TabTitleText>
            }
          >
            <div className={detailTabPanelClassName}>
              <GatewayCiTrustsTab
                gatewayId={gatewayId}
                isActive={currentTab === "ci-trusts"}
                key={gatewayId}
              />
            </div>
          </Tab>
        </Tabs>
      </PageSection>
    </>
  );
}
