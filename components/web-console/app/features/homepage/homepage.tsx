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
  Flex,
  FlexItem,
  Grid,
  GridItem,
  Icon,
  List,
  ListItem,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  ModalVariant,
  PageSection,
  Progress,
  ProgressMeasureLocation,
  Spinner,
  Split,
  SplitItem,
  Stack,
  StackItem,
  Title,
} from "@patternfly/react-core";
import {
  ArrowRightIcon,
  BookOpenIcon,
  BoltIcon,
  ChartLineIcon,
  CodeIcon,
  CompassIcon,
  CubesIcon,
  HashtagIcon,
  RocketIcon,
  ServerAltIcon,
  TerminalIcon,
} from "@patternfly/react-icons";
import {
  FormattedMessage,
  useIntl,
  type IntlShape,
  type MessageDescriptor,
} from "react-intl";
import { Link, useNavigate } from "react-router";
import { useId, useState } from "react";

import styles from "./homepage.module.css";
import {
  externalLinkUrls,
  GatewayStatus,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  chartStatusColor,
  gatewayStatusAppearance,
  StatusIcon,
  type GatewayStatusAppearance,
} from "@openshift-online/hypershell-gateway-management-ui/status";
import {
  buildSandboxStatusData,
  buildStatusDonutData,
  StatusDonutChart,
  statusDonutDataLabel,
  statusDonutLegendName,
  type StatusDonutDatum,
  type StatusDonutSeries,
} from "@openshift-online/hypershell-operational-dashboard-ui";
import type {
  HomepagePlatformOverview,
  HomepageSummary,
} from "../../adapters/api/homepage";
import { messages } from "../../i18n/messages";
import { gatewayDetailPath, routePaths } from "../../../shared/routes";
import {
  homepageAnnouncement,
  type HomepageAnnouncement,
} from "./announcement";
import {
  useHomepagePlatformOverview,
  useHomepageSummary,
  useQuickCreateGateway,
} from "./use-homepage";
import { isKindQuickCreatePlacement } from "../../application/homepage/quick-create";
import { useSession } from "../shell/use-session";
import { hasDashboardViewerRole } from "../../lib/session-roles";

/** WEB-HOME-06: the Gateway health summary tone. */
type GatewayHealthTone = Extract<
  GatewayStatusAppearance,
  "danger" | "success" | "unknown" | "warning"
>;

interface AvailableGatewayHealth {
  attention: readonly { status: string }[];
  attentionCount: number;
  healthy: number;
  total: number;
}

/**
 * WEB-HOME-06: one tone from the summary, in the `patterns/status-summary.md`
 * precedence danger > warning > good > unknown. Each attention entry takes its
 * appearance from the shared status mapping; an attention entry never makes
 * the tone good.
 */
function getGatewayHealthTone(
  health: AvailableGatewayHealth,
): GatewayHealthTone {
  const appearances = health.attention.map((gateway) =>
    gatewayStatusAppearance(gateway.status),
  );
  if (appearances.includes("danger")) {
    return "danger";
  }
  if (appearances.includes("warning")) {
    return "warning";
  }
  if (
    health.attention.length === 0 &&
    health.attentionCount === 0 &&
    health.healthy === health.total
  ) {
    return "success";
  }
  return "unknown";
}

const statusDonutTextStyle = {
  "--pf-v6-chart-donut--label--subtitle--Fill":
    "var(--pf-t--global--text--color--subtle)",
  "--pf-v6-chart-donut--label--title--Fill":
    "var(--pf-t--global--text--color--regular)",
  "--pf-v6-chart-global--label--Fill":
    "var(--pf-t--global--text--color--regular)",
} as React.CSSProperties;

function HomepageCard({
  children,
  footer,
  icon,
  title,
}: Readonly<{
  children: React.ReactNode;
  footer?: React.ReactNode;
  icon: React.ReactNode;
  title: React.ReactNode;
}>) {
  return (
    <Card>
      <CardHeader>
        <Flex
          alignItems={{ default: "alignItemsCenter" }}
          gap={{ default: "gapSm" }}
        >
          <FlexItem>{icon}</FlexItem>
          <FlexItem>
            <CardTitle component="h2">{title}</CardTitle>
          </FlexItem>
        </Flex>
      </CardHeader>
      <CardBody>{children}</CardBody>
      {footer ? <CardFooter>{footer}</CardFooter> : null}
    </Card>
  );
}

function LoadingContent({ label }: Readonly<{ label: MessageDescriptor }>) {
  const intl = useIntl();
  return (
    <Flex
      alignItems={{ default: "alignItemsCenter" }}
      gap={{ default: "gapSm" }}
    >
      <FlexItem>
        <Spinner size="lg" aria-label={intl.formatMessage(label)} />
      </FlexItem>
      <FlexItem>
        <Content>
          <FormattedMessage {...label} />
        </Content>
      </FlexItem>
    </Flex>
  );
}

/**
 * Unavailable state of one homepage section (WEB-HOME-10): an inline warning
 * alert whose Retry refetches the query that feeds the section. Retry is
 * disabled while that query is fetching.
 */
function UnavailableContent({
  isRetrying,
  onRetry,
  title,
}: Readonly<{
  isRetrying: boolean;
  onRetry: () => void;
  title: string;
}>) {
  return (
    <Alert
      actionLinks={
        <AlertActionLink isDisabled={isRetrying} onClick={onRetry}>
          <FormattedMessage {...messages.homepageRetry} />
        </AlertActionLink>
      }
      isInline
      title={title}
      variant="warning"
    />
  );
}

function WelcomeCard({
  quickCreatePlacement,
  onQuickCreate,
  quickCreateError,
  quickCreateIsPending,
  quickCreateOpen,
  setQuickCreateOpen,
}: Readonly<{
  quickCreatePlacement?: HomepageSummary["quickCreate"];
  onQuickCreate: () => void;
  quickCreateError: boolean;
  quickCreateIsPending: boolean;
  quickCreateOpen: boolean;
  setQuickCreateOpen: (open: boolean) => void;
}>) {
  const quickCreateTitleId = useId();
  const placement = quickCreatePlacement?.placement;
  const isKindPlacement =
    placement !== undefined && isKindQuickCreatePlacement(placement);
  return (
    <>
      <Card>
        <CardBody className="pf-v6-u-p-3xl">
          <Split hasGutter>
            <SplitItem isFilled>
              <Content>
                <Title headingLevel="h2" size="xl">
                  <FormattedMessage {...messages.homepageWelcomeTitle} />
                </Title>
                <p className="pf-v6-u-pt-lg pf-v6-u-pb-lg">
                  <FormattedMessage {...messages.homepageWelcomeBody} />
                </p>
              </Content>
              <Flex gap={{ default: "gapMd" }}>
                <FlexItem>
                  <Button
                    component={Link}
                    {...{ to: routePaths.gatewayNew }}
                    icon={<RocketIcon />}
                    size="lg"
                    variant="primary"
                  >
                    <FormattedMessage {...messages.homepageCreateGateway} />
                  </Button>
                </FlexItem>
                <FlexItem>
                  <Button
                    component={Link}
                    {...{ to: routePaths.gatewayList }}
                    icon={<ArrowRightIcon />}
                    size="lg"
                    variant="secondary"
                  >
                    <FormattedMessage {...messages.homepageViewGateways} />
                  </Button>
                </FlexItem>
                {quickCreatePlacement !== undefined ? (
                  <FlexItem>
                    <Button
                      icon={<BoltIcon />}
                      onClick={() => {
                        setQuickCreateOpen(true);
                      }}
                      variant="link"
                    >
                      <FormattedMessage {...messages.homepageQuickCreate} />
                    </Button>
                  </FlexItem>
                ) : null}
              </Flex>
            </SplitItem>
            <SplitItem>
              <Flex
                alignItems={{ default: "alignItemsCenter" }}
                direction={{ default: "column" }}
                gap={{ default: "gapLg" }}
              >
                <FlexItem>
                  <Icon size="2xl">
                    <RocketIcon aria-hidden />
                  </Icon>
                </FlexItem>
                <FlexItem>
                  <Icon size="xl">
                    <CubesIcon aria-hidden />
                  </Icon>
                </FlexItem>
              </Flex>
            </SplitItem>
          </Split>
        </CardBody>
      </Card>
      <Modal
        aria-labelledby={quickCreateTitleId}
        isOpen={quickCreateOpen}
        onClose={() => {
          setQuickCreateOpen(false);
        }}
        variant={ModalVariant.small}
      >
        <ModalHeader
          labelId={quickCreateTitleId}
          title={<FormattedMessage {...messages.homepageQuickCreateTitle} />}
        />
        <ModalBody>
          <Content>
            <FormattedMessage
              {...(isKindPlacement
                ? messages.homepageQuickCreateKindBody
                : messages.homepageQuickCreateBody)}
            />
          </Content>
          {quickCreateError ? (
            <Alert
              className="pf-v6-u-mt-md"
              isInline
              title={
                <FormattedMessage {...messages.homepageQuickCreateError} />
              }
              variant="danger"
            />
          ) : null}
        </ModalBody>
        <ModalFooter>
          <Button
            isDisabled={quickCreateIsPending}
            isLoading={quickCreateIsPending}
            onClick={onQuickCreate}
            variant="primary"
          >
            <FormattedMessage {...messages.homepageQuickCreateSubmit} />
          </Button>
          <Button
            isDisabled={quickCreateIsPending}
            onClick={() => {
              setQuickCreateOpen(false);
            }}
            variant="link"
          >
            <FormattedMessage {...messages.homepageCancel} />
          </Button>
        </ModalFooter>
      </Modal>
    </>
  );
}

function GatewayHealthCard({
  isLoading,
  isRetrying,
  onRetry,
  summary,
}: Readonly<{
  isLoading: boolean;
  isRetrying: boolean;
  onRetry: () => void;
  summary?: HomepageSummary;
}>) {
  const intl = useIntl();
  const health = summary?.gatewayHealth;
  const unavailable = health === undefined || "available" in health;
  const availableHealth = unavailable ? undefined : health;
  const attentionCount = availableHealth?.attentionCount ?? 0;
  const total = availableHealth?.total ?? 0;
  const healthy = availableHealth?.healthy ?? 0;
  // While the summary is loading or unavailable the tone is unknown.
  const tone: GatewayHealthTone =
    isLoading || !availableHealth
      ? "unknown"
      : getGatewayHealthTone(availableHealth);
  const statusTitle =
    attentionCount > 0 ? (
      <FormattedMessage
        {...messages.homepageGatewaysNeedAttention}
        values={{ count: attentionCount }}
      />
    ) : healthy === total ? (
      <FormattedMessage
        {...messages.homepageAllGatewaysHealthy}
        values={{ total }}
      />
    ) : (
      <FormattedMessage
        {...messages.homepageGatewaysPartiallyHealthy}
        values={{ healthy, total }}
      />
    );

  return (
    <HomepageCard
      icon={<StatusIcon appearance={tone} />}
      title={<FormattedMessage {...messages.homepageGatewayHealthTitle} />}
    >
      <Stack hasGutter>
        <StackItem>
          {isLoading ? (
            <LoadingContent label={messages.homepageGatewayHealthLoading} />
          ) : unavailable ? (
            <UnavailableContent
              isRetrying={isRetrying}
              onRetry={onRetry}
              title={intl.formatMessage(
                messages.homepageGatewayHealthUnavailable,
              )}
            />
          ) : (
            <Alert
              className={
                tone === "unknown" ? styles.unknownStatusAlert : undefined
              }
              customIcon={
                tone === "unknown" ? (
                  <StatusIcon appearance="unknown" />
                ) : undefined
              }
              isInline
              title={statusTitle}
              variant={tone === "unknown" ? "custom" : tone}
              variantLabel={
                tone === "unknown"
                  ? intl.formatMessage(messages.homepageUnknownStatusAlertLabel)
                  : undefined
              }
            />
          )}
        </StackItem>
        {!unavailable ? (
          <>
            <StackItem>
              <Progress
                aria-label={intl.formatMessage(
                  messages.homepageGatewayProgress,
                  {
                    healthy,
                    total,
                  },
                )}
                label={intl.formatMessage(messages.homepageGatewayProgress, {
                  healthy,
                  total,
                })}
                max={total}
                measureLocation={ProgressMeasureLocation.outside}
                value={healthy}
                variant={tone === "unknown" ? undefined : tone}
              />
            </StackItem>
            {attentionCount > 0 ? (
              <StackItem>
                <List>
                  {availableHealth?.attention.map((gateway) => (
                    <ListItem key={gateway.gatewayId}>
                      <Flex
                        justifyContent={{
                          default: "justifyContentSpaceBetween",
                        }}
                      >
                        <FlexItem>
                          <Button
                            component={Link}
                            {...{
                              to: `${gatewayDetailPath(
                                gateway.gatewayId,
                              )}?attention=gateway-health`,
                            }}
                            variant="link"
                          >
                            {gateway.name}
                          </Button>
                          <Content component="small">{gateway.reason}</Content>
                        </FlexItem>
                        <FlexItem>
                          <GatewayStatus status={gateway.status} />
                        </FlexItem>
                      </Flex>
                    </ListItem>
                  ))}
                </List>
              </StackItem>
            ) : null}
          </>
        ) : null}
        <StackItem>
          <Button
            component={Link}
            {...{ to: routePaths.gatewayList }}
            icon={<ArrowRightIcon />}
            variant="link"
          >
            <FormattedMessage {...messages.homepageViewMyGateways} />
          </Button>
        </StackItem>
      </Stack>
    </HomepageCard>
  );
}

function DashboardCard() {
  return (
    <HomepageCard
      icon={<ChartLineIcon />}
      title={<FormattedMessage {...messages.homepageYourDashboardTitle} />}
    >
      <Content>
        <FormattedMessage {...messages.homepageYourDashboardBody} />
      </Content>
      <Button
        component={Link}
        {...{ to: routePaths.dashboard }}
        icon={<ArrowRightIcon />}
        variant="link"
      >
        <FormattedMessage {...messages.homepageGoToDashboard} />
      </Button>
    </HomepageCard>
  );
}

/**
 * WEB-HOME-07: the gateway status buckets. Each color comes from the shared
 * status mapping of the API status, and each legend entry is the localized
 * status donut legend text.
 */
function gatewayStatusSeries(
  intl: IntlShape,
  counts: Record<string, number>,
): StatusDonutSeries {
  return buildStatusDonutData(
    Object.entries(counts).map(([status, count]) => ({
      color: chartStatusColor(gatewayStatusAppearance(status)),
      count,
      label: status,
      legendName: statusDonutLegendName(intl, status, count),
    })),
  );
}

/**
 * WEB-HOME-07: the active-sandbox buckets through the shared Sandbox status
 * builder of the operational dashboard (WEB-OPS-16). Expiring, idle, and
 * orphaned sandboxes are part of the active total, so the `active` segment is
 * the remainder and the legend sum equals the center total.
 */
function sandboxStatusSeries(
  intl: IntlShape,
  counts: Record<string, number>,
  total: number,
): StatusDonutSeries {
  return buildSandboxStatusData(intl, {
    expiringSandboxes: counts.expiring,
    idleSandboxes: counts.idle,
    orphanedSandboxes: counts.orphaned,
    value: String(total),
  });
}

/**
 * WEB-HOME-07: a Platform overview status donut through the shared
 * `StatusDonutChart` at its compact size. A zero total draws no chart and
 * shows the localized zero count in text.
 */
function StatusDonut({
  ariaDesc,
  ariaTitle,
  emptyLabel,
  series,
  subTitle,
  total,
}: Readonly<{
  ariaDesc: string;
  ariaTitle: string;
  emptyLabel: string;
  series: StatusDonutSeries;
  subTitle: string;
  total: number;
}>) {
  const intl = useIntl();

  if (total === 0 || series.data.length === 0) {
    return <Content component="p">{emptyLabel}</Content>;
  }

  return (
    <div style={statusDonutTextStyle}>
      <StatusDonutChart
        ariaDesc={ariaDesc}
        ariaTitle={ariaTitle}
        colorScale={series.colorScale}
        data={series.data}
        dataLabel={(datum: StatusDonutDatum) =>
          statusDonutDataLabel(intl, datum.x, datum.y)
        }
        legendData={series.legendData}
        size="compact"
        subTitle={subTitle}
        title={String(total)}
      />
    </div>
  );
}

function PlatformOverviewCard({
  isLoading,
  isRetrying,
  onRetry,
  overview,
}: Readonly<{
  isLoading: boolean;
  isRetrying: boolean;
  onRetry: () => void;
  overview?: HomepagePlatformOverview;
}>) {
  const intl = useIntl();
  const clusters = overview?.clusters;
  const clusterUnavailable = clusters === undefined || "available" in clusters;
  const availableClusters = clusterUnavailable ? undefined : clusters;
  const gatewayStatuses = overview?.gatewayStatuses;
  const sandboxStatuses = overview?.sandboxStatuses;

  return (
    <HomepageCard
      footer={
        <Button
          component={Link}
          {...{ to: routePaths.dashboard }}
          icon={<ArrowRightIcon />}
          variant="link"
        >
          <FormattedMessage {...messages.homepageDashboard} />
        </Button>
      }
      icon={<ServerAltIcon />}
      title={<FormattedMessage {...messages.homepagePlatformOverviewTitle} />}
    >
      <Stack hasGutter>
        {isLoading ? (
          <LoadingContent label={messages.homepagePlatformOverviewLoading} />
        ) : null}
        {!isLoading && gatewayStatuses?.available ? (
          <>
            <StackItem>
              <Title headingLevel="h3" size="md">
                <FormattedMessage {...messages.homepageGatewaysChartTitle} />
              </Title>
            </StackItem>
            <StackItem>
              <StatusDonut
                ariaDesc={intl.formatMessage(
                  messages.homepageGatewaysChartDescription,
                )}
                ariaTitle={intl.formatMessage(
                  messages.homepageGatewaysChartTitle,
                )}
                emptyLabel={intl.formatMessage(
                  messages.homepageGatewaysZeroCount,
                  { count: gatewayStatuses.total },
                )}
                series={gatewayStatusSeries(intl, gatewayStatuses.counts)}
                subTitle={intl.formatMessage(messages.homepageGatewaysSubTitle)}
                total={gatewayStatuses.total}
              />
            </StackItem>
          </>
        ) : null}
        {!isLoading && !gatewayStatuses?.available ? (
          <StackItem>
            <UnavailableContent
              isRetrying={isRetrying}
              onRetry={onRetry}
              title={intl.formatMessage(
                messages.homepagePlatformOverviewUnavailable,
              )}
            />
          </StackItem>
        ) : null}
        {!isLoading && sandboxStatuses?.available ? (
          <>
            <StackItem>
              <Title headingLevel="h3" size="md">
                <FormattedMessage {...messages.homepageSandboxesChartTitle} />
              </Title>
            </StackItem>
            <StackItem>
              <StatusDonut
                ariaDesc={intl.formatMessage(
                  messages.homepageSandboxesChartDescription,
                )}
                ariaTitle={intl.formatMessage(
                  messages.homepageSandboxesChartTitle,
                )}
                emptyLabel={intl.formatMessage(
                  messages.homepageSandboxesZeroCount,
                  { count: sandboxStatuses.total },
                )}
                series={sandboxStatusSeries(
                  intl,
                  sandboxStatuses.counts,
                  sandboxStatuses.total,
                )}
                subTitle={intl.formatMessage(
                  messages.homepageSandboxesSubTitle,
                )}
                total={sandboxStatuses.total}
              />
            </StackItem>
          </>
        ) : null}
        {!isLoading && !sandboxStatuses?.available ? (
          <StackItem>
            <UnavailableContent
              isRetrying={isRetrying}
              onRetry={onRetry}
              title={intl.formatMessage(
                messages.homepagePlatformOverviewUnavailable,
              )}
            />
          </StackItem>
        ) : null}
        <StackItem>
          <Title headingLevel="h3" size="md">
            <FormattedMessage {...messages.homepageClusterAvailabilityTitle} />
          </Title>
        </StackItem>
        {!clusterUnavailable ? (
          <>
            <StackItem>
              <Progress
                aria-label={intl.formatMessage(
                  messages.homepageClusterProgress,
                  {
                    healthy: availableClusters?.healthy ?? 0,
                    total: availableClusters?.total ?? 0,
                  },
                )}
                label={intl.formatMessage(messages.homepageClusterProgress, {
                  healthy: availableClusters?.healthy ?? 0,
                  total: availableClusters?.total ?? 0,
                })}
                max={clusters.total}
                measureLocation={ProgressMeasureLocation.outside}
                value={clusters.healthy}
                variant={
                  availableClusters?.healthy === availableClusters?.total
                    ? "success"
                    : "warning"
                }
              />
            </StackItem>
            {availableClusters?.unhealthyClusters.map((cluster) => (
              <StackItem key={`${cluster.name}-${cluster.status}`}>
                <Flex
                  justifyContent={{ default: "justifyContentSpaceBetween" }}
                >
                  <FlexItem>{cluster.name}</FlexItem>
                  <FlexItem>
                    {/* The BFF lists only clusters whose heartbeat is stale,
                        so every entry is unavailable; the API status string
                        never chooses the icon (WEB-HOME-08). */}
                    <GatewayStatus
                      label={
                        <FormattedMessage
                          {...messages.homepageClusterUnavailableStatus}
                        />
                      }
                      status="unavailable"
                    />
                  </FlexItem>
                </Flex>
                <Content component="small">{cluster.reason}</Content>
              </StackItem>
            ))}
          </>
        ) : isLoading ? null : (
          <StackItem>
            <UnavailableContent
              isRetrying={isRetrying}
              onRetry={onRetry}
              title={intl.formatMessage(
                messages.homepagePlatformOverviewUnavailable,
              )}
            />
          </StackItem>
        )}
      </Stack>
    </HomepageCard>
  );
}

function LearnCard() {
  return (
    <HomepageCard
      icon={<CompassIcon />}
      title={<FormattedMessage {...messages.homepageLearnTitle} />}
    >
      <List isPlain>
        <ListItem>
          <Flex
            alignItems={{ default: "alignItemsFlexStart" }}
            gap={{ default: "gapMd" }}
          >
            <FlexItem className={styles.learnIcon}>
              <CodeIcon />
            </FlexItem>
            <FlexItem flex={{ default: "flex_1" }}>
              <Button
                component="a"
                href={externalLinkUrls.hyperShellRepository}
                target="_blank"
                rel="noreferrer"
                variant="link"
              >
                <FormattedMessage {...messages.homepageHyperShellRepository} />
              </Button>
              <Content className={styles.learnDescription} component="small">
                <FormattedMessage
                  {...messages.homepageHyperShellRepositoryDescription}
                />
              </Content>
            </FlexItem>
          </Flex>
        </ListItem>
        <ListItem>
          <Flex
            alignItems={{ default: "alignItemsFlexStart" }}
            gap={{ default: "gapMd" }}
          >
            <FlexItem className={styles.learnIcon}>
              <BookOpenIcon />
            </FlexItem>
            <FlexItem flex={{ default: "flex_1" }}>
              <Button
                component="a"
                href={externalLinkUrls.openShellDocs}
                target="_blank"
                rel="noreferrer"
                variant="link"
              >
                <FormattedMessage {...messages.homepageOpenShellDocs} />
              </Button>
              <Content className={styles.learnDescription} component="small">
                <FormattedMessage
                  {...messages.homepageOpenShellDocsDescription}
                />
              </Content>
            </FlexItem>
          </Flex>
        </ListItem>
        <ListItem>
          <Flex
            alignItems={{ default: "alignItemsFlexStart" }}
            gap={{ default: "gapMd" }}
          >
            <FlexItem className={styles.learnIcon}>
              <TerminalIcon />
            </FlexItem>
            <FlexItem flex={{ default: "flex_1" }}>
              <Button
                component="a"
                href={externalLinkUrls.openShellCliInstallation}
                target="_blank"
                rel="noreferrer"
                variant="link"
              >
                <FormattedMessage {...messages.homepageOpenShellCli} />
              </Button>
              <Content className={styles.learnDescription} component="small">
                <FormattedMessage
                  {...messages.homepageOpenShellCliDescription}
                />
              </Content>
            </FlexItem>
          </Flex>
        </ListItem>
      </List>
    </HomepageCard>
  );
}

function SupportCard() {
  return (
    <Card>
      <CardBody>
        <Flex
          alignItems={{ default: "alignItemsCenter" }}
          gap={{ default: "gapLg" }}
          justifyContent={{ default: "justifyContentSpaceBetween" }}
        >
          <FlexItem>
            <HashtagIcon />
          </FlexItem>
          <FlexItem flex={{ default: "flex_1" }}>
            <Title headingLevel="h2" size="lg">
              <FormattedMessage {...messages.homepageSupportTitle} />
            </Title>
            <Content>
              <FormattedMessage {...messages.homepageSupportDescription} />
            </Content>
          </FlexItem>
          <FlexItem>
            <Button
              component="a"
              href={externalLinkUrls.supportSlackChannel}
              target="_blank"
              rel="noreferrer"
              variant="primary"
            >
              <FormattedMessage {...messages.homepageSupportOpenAction} />
            </Button>
          </FlexItem>
        </Flex>
      </CardBody>
    </Card>
  );
}

export function HomepagePageSurface({
  announcement = homepageAnnouncement,
  isAdmin,
  onRetryPlatformOverview,
  onRetrySummary,
  platformOverview,
  platformOverviewIsLoading,
  platformOverviewIsRetrying,
  quickCreatePlacement,
  quickCreate,
  quickCreateError,
  quickCreateIsPending,
  quickCreateOpen,
  sessionIsLoading,
  setQuickCreateOpen,
  summary,
  summaryIsLoading,
  summaryIsRetrying,
}: Readonly<{
  announcement?: HomepageAnnouncement | null;
  isAdmin: boolean;
  onRetryPlatformOverview: () => void;
  onRetrySummary: () => void;
  platformOverview?: HomepagePlatformOverview;
  platformOverviewIsLoading: boolean;
  platformOverviewIsRetrying: boolean;
  quickCreatePlacement?: HomepageSummary["quickCreate"];
  quickCreate: () => void;
  quickCreateError: boolean;
  quickCreateIsPending: boolean;
  quickCreateOpen: boolean;
  sessionIsLoading: boolean;
  setQuickCreateOpen: (open: boolean) => void;
  summary?: HomepageSummary;
  summaryIsLoading: boolean;
  summaryIsRetrying: boolean;
}>) {
  return (
    <>
      <PageSection
        data-page-region="header"
        hasBodyWrapper={false}
        variant="default"
      >
        <Title headingLevel="h1" size="2xl">
          <FormattedMessage {...messages.homepageTitle} />
        </Title>
        <Content component="p">
          <FormattedMessage {...messages.homepageMetaDescription} />
        </Content>
      </PageSection>
      <PageSection
        data-page-region="body"
        hasBodyWrapper={false}
        isFilled
        variant="secondary"
      >
        {announcement ? (
          <Alert
            className="pf-v6-u-mb-lg"
            isInline
            title={<FormattedMessage {...announcement.title} />}
            variant="info"
          >
            <FormattedMessage {...announcement.body} />
          </Alert>
        ) : null}
        <Grid hasGutter>
          <GridItem xl={8}>
            <Stack hasGutter>
              <StackItem>
                <WelcomeCard
                  onQuickCreate={quickCreate}
                  quickCreatePlacement={quickCreatePlacement}
                  quickCreateError={quickCreateError}
                  quickCreateIsPending={quickCreateIsPending}
                  quickCreateOpen={quickCreateOpen}
                  setQuickCreateOpen={setQuickCreateOpen}
                />
              </StackItem>
              <StackItem>
                <GatewayHealthCard
                  isLoading={summaryIsLoading}
                  isRetrying={summaryIsRetrying}
                  onRetry={onRetrySummary}
                  summary={summary}
                />
              </StackItem>
              <StackItem>
                <SupportCard />
              </StackItem>
            </Stack>
          </GridItem>
          <GridItem xl={4}>
            <Stack hasGutter>
              <StackItem>
                {sessionIsLoading ? (
                  <HomepageCard
                    icon={<ChartLineIcon />}
                    title={
                      <FormattedMessage
                        {...messages.homepageRoleLoadingTitle}
                      />
                    }
                  >
                    <LoadingContent label={messages.homepageRoleLoading} />
                  </HomepageCard>
                ) : isAdmin ? (
                  <PlatformOverviewCard
                    isLoading={platformOverviewIsLoading}
                    isRetrying={platformOverviewIsRetrying}
                    onRetry={onRetryPlatformOverview}
                    overview={platformOverview}
                  />
                ) : (
                  <DashboardCard />
                )}
              </StackItem>
              <StackItem>
                <LearnCard />
              </StackItem>
            </Stack>
          </GridItem>
        </Grid>
      </PageSection>
    </>
  );
}

export function HomepagePage() {
  const navigate = useNavigate();
  const sessionQuery = useSession();
  const summaryQuery = useHomepageSummary();
  const quickCreatePlacement = summaryQuery.data?.quickCreate;
  const platformOverviewQuery = useHomepagePlatformOverview();
  const [quickCreateOpen, setQuickCreateOpen] = useState(false);
  const quickCreate = useQuickCreateGateway(
    (gatewayId) => {
      setQuickCreateOpen(false);
      void navigate(gatewayDetailPath(gatewayId));
    },
    quickCreateOpen,
    quickCreatePlacement?.placement,
  );

  return (
    <HomepagePageSurface
      announcement={homepageAnnouncement}
      isAdmin={hasDashboardViewerRole(sessionQuery.data?.roles ?? [])}
      onRetryPlatformOverview={() => {
        void platformOverviewQuery.refetch();
      }}
      onRetrySummary={() => {
        void summaryQuery.refetch();
      }}
      platformOverview={platformOverviewQuery.data}
      // Only the first request shows the loading state. A Retry refetch resets
      // a query that has no data to pending, so the unavailable sections stay
      // on screen, with Retry disabled, until it settles (WEB-HOME-10).
      platformOverviewIsLoading={
        platformOverviewQuery.isPending &&
        platformOverviewQuery.errorUpdateCount === 0
      }
      platformOverviewIsRetrying={platformOverviewQuery.isFetching}
      quickCreatePlacement={quickCreatePlacement}
      quickCreate={() => {
        quickCreate.mutate();
      }}
      quickCreateError={quickCreate.isError}
      quickCreateIsPending={quickCreate.isPending}
      quickCreateOpen={quickCreateOpen}
      sessionIsLoading={sessionQuery.isPending}
      setQuickCreateOpen={setQuickCreateOpen}
      summary={summaryQuery.data}
      summaryIsLoading={
        summaryQuery.isPending && summaryQuery.errorUpdateCount === 0
      }
      summaryIsRetrying={summaryQuery.isFetching}
    />
  );
}
