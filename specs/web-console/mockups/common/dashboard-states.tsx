import {
  Alert,
  AlertActionLink,
  Bullseye,
  EmptyState,
  EmptyStateBody,
  EmptyStateVariant,
  Spinner,
  Title,
} from "@patternfly/react-core";

// Shared load states for the dashboard mockups
// (`specs/web-console/patterns/foundations/state-coverage.md`,
// `patterns/error-recovery.md`, and `patterns/metric-unavailable.md`). The copy
// mirrors the production operational dashboard package.

/** The page state a dashboard mockup story renders. */
export type DashboardMockupState =
  | "default"
  | "loading"
  | "loadError"
  | "partial";

export type DashboardMetricUnavailableReason =
  | "load-failed"
  | "no-data"
  | "not-configured";

const metricUnavailableBodies: Readonly<
  Record<DashboardMetricUnavailableReason, string>
> = {
  "load-failed": "This metric couldn't be loaded.",
  "no-data": "No data is available yet.",
  "not-configured": "This metric isn't configured.",
};

const alertSpacing: React.CSSProperties = {
  marginBlock: "var(--pf-t--global--spacer--sm)",
};

/** The initial loading state, before any metric is available. */
export function DashboardLoading({ label }: { label: string }) {
  return (
    <Bullseye style={{ minHeight: 320 }}>
      <Spinner aria-label={label} size="xl" />
    </Bullseye>
  );
}

/** The total initial-load error: a danger alert with one Retry action. */
export function DashboardLoadError({
  body,
  title,
}: {
  body: string;
  title: string;
}) {
  return (
    <Alert
      actionLinks={
        <AlertActionLink onClick={() => undefined}>Retry</AlertActionLink>
      }
      isInline
      style={alertSpacing}
      title={title}
      variant="danger"
    >
      {body}
    </Alert>
  );
}

/** The partial initial-load warning shown above the remaining widgets. */
export function DashboardPartialLoadWarning() {
  return (
    <Alert
      actionLinks={
        <AlertActionLink onClick={() => undefined}>
          Refresh all data now
        </AlertActionLink>
      }
      isInline
      style={alertSpacing}
      title="Some dashboard metrics are unavailable"
      variant="warning"
    >
      Some dashboard metrics couldn't be loaded. Available data is shown
      below; missing areas may be incomplete.
    </Alert>
  );
}

/** A widget body for one metric that is missing while other widgets work. */
export function DashboardMetricUnavailable({
  reason,
}: {
  reason: DashboardMetricUnavailableReason;
}) {
  return (
    <Bullseye>
      <EmptyState headingLevel="h3" variant={EmptyStateVariant.sm}>
        <Title headingLevel="h3">Metric unavailable</Title>
        <EmptyStateBody>{metricUnavailableBodies[reason]}</EmptyStateBody>
      </EmptyState>
    </Bullseye>
  );
}
