import { queryPrometheusInstantNumber } from "./prometheus-instant-query.js";
import {
  alignDailyNumericSeriesPreservingGaps,
  dailyRangeStepSeconds,
  queryPrometheusRangeScalarSamples,
  utcCalendarRange,
} from "./prometheus-range-query.js";
import {
  controlPlaneMetricsSource,
  type ControlPlaneMetricsSettings,
  type MetricsSource,
} from "./metrics-source.js";
import {
  apiServerPerGatewayTotal,
  controlPlanePerGatewayTotal,
} from "./promql-aggregation.js";

import type {
  UsageDailyPoint,
  UsageDashboardRange,
} from "./metrics-usage-gateways.js";

export interface UsageSandboxMetricsResponse {
  active_sandboxes?: number;
  coverage_end?: string;
  coverage_start?: string;
  daily_utilization_percent?: UsageDailyPoint[];
  sandbox_utilization_percent?: number;
  total_sandboxes?: number;
}

export interface UsageSandboxMetricsOptions {
  /** Caller scoping: the authorized gateway namespaces of a non-administrator. */
  namespaces?: readonly string[];
}

const activeSandboxesMetric = "hypershell_gateways_active_sandboxes_total";
const totalSandboxesMetric = "gateway_sandbox_total";

/**
 * Active sandboxes from the API-server per-gateway gauge on PROMETHEUS_URL
 * (GTW-ATTR-04), scoped to the instance namespace like the homepage and the
 * operational dashboard (OBS-GMD-10).
 */
export function activeSandboxesUsageQuery(
  namespaces?: readonly string[],
  instanceNamespace?: string,
): string {
  return apiServerPerGatewayTotal(activeSandboxesMetric, {
    instanceNamespace,
    gatewayNamespaces: namespaces,
  });
}

/**
 * Provisioned sandboxes from the control-plane per-gateway gauge
 * (OBS-CPL-13), read from the metrics source for control-plane series.
 */
export function totalSandboxesUsageQuery(
  namespaces?: readonly string[],
): string {
  return controlPlanePerGatewayTotal(totalSandboxesMetric, {
    gatewayNamespaces: namespaces,
  });
}

async function optionalInstantNumber(
  source: MetricsSource,
  query: string,
  timeoutMs: number,
): Promise<number | undefined> {
  try {
    return await queryPrometheusInstantNumber(source, query, timeoutMs);
  } catch {
    return undefined;
  }
}

async function queryDailySamples(
  source: MetricsSource,
  query: string,
  rangeDays: UsageDashboardRange,
  timeoutMs: number,
): Promise<Map<string, number | null> | undefined> {
  const { end, start } = utcCalendarRange(rangeDays);
  try {
    const samples = await queryPrometheusRangeScalarSamples(
      source,
      query,
      start,
      end,
      `${String(dailyRangeStepSeconds)}s`,
      timeoutMs,
    );
    return new Map(
      alignDailyNumericSeriesPreservingGaps(samples, rangeDays).map(
        ({ date, value }) => [date, value],
      ),
    );
  } catch {
    return undefined;
  }
}

function coverage(points: readonly UsageDailyPoint[]): {
  coverage_end?: string;
  coverage_start?: string;
} {
  const available = points.filter((point) => point.value !== null);
  if (available.length === 0) {
    return {};
  }

  return {
    coverage_end: available.at(-1)?.date,
    coverage_start: available[0]?.date,
  };
}

export async function queryUsageSandboxMetrics(
  settings: ControlPlaneMetricsSettings,
  timeoutMs: number,
  rangeDays: UsageDashboardRange = 7,
  options: UsageSandboxMetricsOptions = {},
): Promise<UsageSandboxMetricsResponse> {
  const queryNamespaces = options.namespaces;
  const apiServerSource: MetricsSource = settings.prometheusUrl;
  const controlPlaneSource = controlPlaneMetricsSource(settings);
  const activeQuery = activeSandboxesUsageQuery(
    queryNamespaces,
    settings.prometheusNamespace,
  );

  // A caller authorized for no gateway has no active sandboxes; an empty
  // gateway_namespace selector returns no samples, which would read as
  // unavailable.
  const noGateways = queryNamespaces?.length === 0;
  const [active, total, dailyActive, dailyTotal] = await Promise.all([
    noGateways
      ? Promise.resolve(0)
      : optionalInstantNumber(apiServerSource, activeQuery, timeoutMs),
    optionalInstantNumber(
      controlPlaneSource,
      totalSandboxesUsageQuery(queryNamespaces),
      timeoutMs,
    ),
    queryDailySamples(apiServerSource, activeQuery, rangeDays, timeoutMs),
    queryDailySamples(
      controlPlaneSource,
      totalSandboxesUsageQuery(queryNamespaces),
      rangeDays,
      timeoutMs,
    ),
  ]);

  const response: UsageSandboxMetricsResponse = {};
  if (active !== undefined) {
    response.active_sandboxes = active;
  }
  if (total !== undefined) {
    response.total_sandboxes = total;
  }
  if (active !== undefined && total !== undefined) {
    response.sandbox_utilization_percent =
      total === 0 ? 0 : (active / total) * 100;
  }

  if (dailyActive !== undefined && dailyTotal !== undefined) {
    const points = [...dailyTotal.keys()]
      .sort()
      .map<UsageDailyPoint>((date) => {
        const activeValue = dailyActive.get(date);
        const totalValue = dailyTotal.get(date);
        if (
          activeValue === null ||
          activeValue === undefined ||
          totalValue === null ||
          totalValue === undefined
        ) {
          return { date, value: null };
        }
        return {
          date,
          value: totalValue === 0 ? 0 : (activeValue / totalValue) * 100,
        };
      });
    response.daily_utilization_percent = points;
    Object.assign(response, coverage(points));
  }

  return response;
}
