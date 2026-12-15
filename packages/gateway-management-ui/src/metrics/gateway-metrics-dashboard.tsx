import {
  Button,
  Card,
  CardBody,
  CardTitle,
  EmptyState,
  EmptyStateActions,
  EmptyStateBody,
  EmptyStateFooter,
  EmptyStateVariant,
  Gallery,
  PageSection,
  Spinner,
  Title,
} from "@patternfly/react-core";
import { useQuery } from "@tanstack/react-query";
import { defineMessages, FormattedMessage, useIntl } from "react-intl";

import {
  fetchGatewayMetrics,
  gatewayMetricsQueryKey,
  gatewayPhases,
  type GatewayPhaseCounts,
} from "./gateway-metrics-data";

const messages = defineMessages({
  dashboardTitle: {
    id: "app.metrics.dashboard.title",
    defaultMessage: "Gateway metrics",
    description: "Heading for the gateway metrics dashboard page.",
  },
  loadError: {
    id: "app.metrics.dashboard.loadError",
    defaultMessage: "Couldn't load metrics",
    description: "Shown when the metrics endpoint returns an error.",
  },
  loadErrorBody: {
    id: "app.metrics.dashboard.loadErrorBody",
    defaultMessage: "The metrics couldn't be loaded. Try again.",
    description: "Recovery guidance shown below the metrics load error title.",
  },
  loadingAriaLabel: {
    id: "app.metrics.dashboard.loading",
    defaultMessage: "Loading metrics",
    description: "Accessible label for the metrics loading spinner.",
  },
  retry: {
    id: "app.metrics.dashboard.retry",
    defaultMessage: "Retry",
    description: "Button that loads the gateway metrics again after an error.",
  },
  retrying: {
    id: "app.metrics.dashboard.retrying",
    defaultMessage: "Retrying",
    description:
      "Accessible progress text for the metrics Retry button while it loads.",
  },
  phasePending: {
    id: "app.metrics.phase.pending",
    defaultMessage: "Pending",
    description: "Label for the Pending gateway phase metric card.",
  },
  phaseRunning: {
    id: "app.metrics.phase.running",
    defaultMessage: "Running",
    description: "Label for the Running gateway phase metric card.",
  },
  phaseProvisioning: {
    id: "app.metrics.phase.provisioning",
    defaultMessage: "Provisioning",
    description: "Label for the Provisioning gateway phase metric card.",
  },
  phaseDegraded: {
    id: "app.metrics.phase.degraded",
    defaultMessage: "Degraded",
    description: "Label for the Degraded gateway phase metric card.",
  },
  phaseFailed: {
    id: "app.metrics.phase.failed",
    defaultMessage: "Failed",
    description: "Label for the Failed gateway phase metric card.",
  },
  gateways: {
    id: "app.metrics.phase.gateways",
    defaultMessage: "{count, plural, one {# gateway} other {# gateways}}",
    description: "Pluralized gateway count shown inside each phase card.",
  },
});

const phaseMessageKey = {
  Pending: messages.phasePending,
  Running: messages.phaseRunning,
  Provisioning: messages.phaseProvisioning,
  Degraded: messages.phaseDegraded,
  Failed: messages.phaseFailed,
} as const satisfies Record<keyof GatewayPhaseCounts, { id: string }>;

const phaseColor: Record<keyof GatewayPhaseCounts, string> = {
  Pending: "var(--pf-t--global--color--status--info--default)",
  Running: "var(--pf-t--global--color--status--success--default)",
  Provisioning: "var(--pf-t--global--color--status--info--default)",
  Degraded: "var(--pf-t--global--color--status--warning--default)",
  Failed: "var(--pf-t--global--color--status--danger--default)",
};

function PhaseCard({
  phase,
  count,
}: {
  phase: keyof GatewayPhaseCounts;
  count: number;
}) {
  const intl = useIntl();
  return (
    <Card>
      <CardTitle>
        <span style={{ color: phaseColor[phase] }}>
          {intl.formatMessage(phaseMessageKey[phase])}
        </span>
      </CardTitle>
      <CardBody>
        <Title headingLevel="h3" size="4xl">
          {count}
        </Title>
        <FormattedMessage {...messages.gateways} values={{ count }} />
      </CardBody>
    </Card>
  );
}

export function GatewayMetricsDashboard() {
  const intl = useIntl();
  const { data, errorUpdateCount, isError, isFetching, isLoading, refetch } =
    useQuery({
      queryKey: gatewayMetricsQueryKey,
      queryFn: ({ signal }) => fetchGatewayMetrics(signal),
      refetchInterval: 30_000,
    });

  // Only the first request shows the spinner. A refetch after a failure resets
  // a query that has no data to pending, so the error state stays on screen,
  // with Retry disabled, until the refetch settles (OBS-GMD-06).
  if (isLoading && errorUpdateCount === 0) {
    return (
      <PageSection>
        <Spinner aria-label={intl.formatMessage(messages.loadingAriaLabel)} />
      </PageSection>
    );
  }

  if (isError || !data) {
    return (
      <PageSection>
        <EmptyState
          headingLevel="h2"
          status="danger"
          titleText={intl.formatMessage(messages.loadError)}
          variant={EmptyStateVariant.sm}
        >
          <EmptyStateBody>
            {intl.formatMessage(messages.loadErrorBody)}
          </EmptyStateBody>
          <EmptyStateFooter>
            <EmptyStateActions>
              {/* Retry is disabled and shows progress while the request is in
                  flight (OBS-GMD-06). */}
              <Button
                isDisabled={isFetching}
                onClick={() => void refetch()}
                spinnerAriaValueText={intl.formatMessage(messages.retrying)}
                variant="primary"
                {...(isFetching ? { isLoading: true } : {})}
              >
                {intl.formatMessage(messages.retry)}
              </Button>
            </EmptyStateActions>
          </EmptyStateFooter>
        </EmptyState>
      </PageSection>
    );
  }

  return (
    <PageSection>
      <Title headingLevel="h1" size="xl">
        <FormattedMessage {...messages.dashboardTitle} />
      </Title>
      <Gallery hasGutter minWidths={{ default: "200px" }}>
        {gatewayPhases.map((phase) => (
          <PhaseCard key={phase} phase={phase} count={data[phase]} />
        ))}
      </Gallery>
    </PageSection>
  );
}
