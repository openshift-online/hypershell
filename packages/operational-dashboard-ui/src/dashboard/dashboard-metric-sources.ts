import type {
  DashboardMetricSourceId,
  DashboardMetricUnavailableReason,
  OperationalDashboardMetrics,
  ReliabilityMetricSourceId,
  UsageDashboardMetrics,
  UsageMetricSourceId,
} from "../application/dashboard-types";

export type { DashboardMetricSourceId };

export const DASHBOARD_METRIC_SOURCE_METRIC_IDS: Readonly<
  Record<DashboardMetricSourceId, readonly string[]>
> = {
  adoption: ["adoption"],
  "gateway-metrics": [
    "provisioned-gateways",
    "provisioned-sandboxes",
    "provision-time",
    "provision-reliability",
  ],
  "gateway-release-distribution": ["gateway-releases"],
  "registered-users": ["registered-users"],
  "platform-inventory": ["managed-clusters"],
  "cluster-memory": ["memory"],
  "cluster-cpu": ["cpu"],
  "cluster-pods": ["pods"],
  "cluster-nodes": ["nodes"],
  "resource-readiness": ["pod-and-sandbox-readiness"],
  "certificate-health": ["certificate-health"],
};

export const RELIABILITY_METRIC_SOURCE_METRIC_IDS: Readonly<
  Record<ReliabilityMetricSourceId, readonly string[]>
> = {
  "api-reliability": [
    "api-request-rate",
    "api-error-rate",
    "api-latency",
    "api-p95-latency",
  ],
  "oidc-client-sync": ["oidc-client-sync"],
  "control-plane-reconciliation": [
    "reconciliation-failures",
    "reconciliation-retries",
    "reconciliation-successes",
    "reconciliation-lag",
    "stale-resource-status-count",
    "state-accuracy",
  ],
};

export const USAGE_METRIC_SOURCE_METRIC_IDS: Readonly<
  Record<UsageMetricSourceId, readonly string[]>
> = {
  "usage-gateways": [
    "gateway-request-volume",
    "gateway-error-rate",
    "active-gateways",
    "unused-gateways",
  ],
  "usage-sandboxes": ["sandbox-utilization"],
  "usage-sandbox-lifetime": ["sandbox-lifetime"],
};

/**
 * Returns the WEB-OPS-08 reason for a missing metric on a dashboard whose
 * sources never report "not configured": `load-failed` when a failed source
 * owns the metric, otherwise `no-data`.
 */
export function getMissingMetricReason(
  metricId: string,
  failedSources: readonly string[] | undefined,
  sourceMetricIds: Readonly<Record<string, readonly string[]>>,
): DashboardMetricUnavailableReason {
  const sourceFailed = (failedSources ?? []).some(
    (sourceId) => sourceMetricIds[sourceId]?.includes(metricId) === true,
  );

  return sourceFailed ? "load-failed" : "no-data";
}

/**
 * WEB-OPS-35: on a page that shows only some of the shared metrics, a failed
 * source raises the partial-load warning only when it feeds one of the
 * metrics that the page shows.
 */
export function hasFailedSourceForMetrics(
  metricIds: readonly string[],
  failedSources: readonly string[] | undefined,
  sourceMetricIds: Readonly<Record<string, readonly string[]>>,
): boolean {
  return (failedSources ?? []).some((sourceId) =>
    (sourceMetricIds[sourceId] ?? []).some((metricId) =>
      metricIds.includes(metricId),
    ),
  );
}

function mergeDashboardMetricsBySourceMap(
  previous: OperationalDashboardMetrics | undefined,
  next: OperationalDashboardMetrics,
  sourceMetricIds: Readonly<Record<string, readonly string[]>>,
): OperationalDashboardMetrics {
  if (
    previous === undefined ||
    next.failedSources === undefined ||
    next.failedSources.length === 0
  ) {
    return next;
  }

  const mergedById = new Map(next.metrics.map((metric) => [metric.id, metric]));
  const staleMetricIds = new Set(
    next.failedSources.flatMap((sourceId) => sourceMetricIds[sourceId] ?? []),
  );

  for (const metric of previous.metrics) {
    if (staleMetricIds.has(metric.id) && !mergedById.has(metric.id)) {
      mergedById.set(metric.id, metric);
    }
  }

  return {
    ...next,
    metrics: [...mergedById.values()],
  };
}

export function mergeOperationalDashboardMetrics(
  previous: OperationalDashboardMetrics | undefined,
  next: OperationalDashboardMetrics,
): OperationalDashboardMetrics {
  return mergeDashboardMetricsBySourceMap(
    previous,
    next,
    DASHBOARD_METRIC_SOURCE_METRIC_IDS,
  );
}

export function mergeReliabilityDashboardMetrics(
  previous: OperationalDashboardMetrics | undefined,
  next: OperationalDashboardMetrics,
): OperationalDashboardMetrics {
  return mergeDashboardMetricsBySourceMap(
    previous,
    next,
    RELIABILITY_METRIC_SOURCE_METRIC_IDS,
  );
}

export function mergeUsageDashboardMetrics(
  previous: UsageDashboardMetrics | undefined,
  next: UsageDashboardMetrics,
): UsageDashboardMetrics {
  if (
    previous === undefined ||
    next.failedSources === undefined ||
    next.failedSources.length === 0
  ) {
    return next;
  }

  const mergedById = new Map(next.metrics.map((metric) => [metric.id, metric]));
  const staleMetricIds = new Set(
    next.failedSources.flatMap(
      (sourceId) => USAGE_METRIC_SOURCE_METRIC_IDS[sourceId],
    ),
  );

  for (const metric of previous.metrics) {
    if (staleMetricIds.has(metric.id) && !mergedById.has(metric.id)) {
      mergedById.set(metric.id, metric);
    }
  }

  return {
    ...next,
    metrics: [...mergedById.values()],
  };
}

export function mergeAdoptionDashboardMetrics(
  previous: OperationalDashboardMetrics | undefined,
  next: OperationalDashboardMetrics,
): OperationalDashboardMetrics {
  return mergeDashboardMetricsBySourceMap(
    previous,
    next,
    DASHBOARD_METRIC_SOURCE_METRIC_IDS,
  );
}
