import { fetchMetrics, type MetricsSource } from "./metrics-source.js";
import {
  apiServerPhaseTotal,
  apiServerPhaseTotals,
} from "./promql-aggregation.js";
import {
  alignDailyIntegerSeries,
  dailyRangeStepSeconds,
  queryPrometheusRangeScalarSamples,
  utcCalendarRange,
} from "./prometheus-range-query.js";

import {
  emptyGatewayPhaseCounts,
  gatewayCanonicalPhaseStrings,
  type GatewayCanonicalPhase,
} from "../../shared/gateway-phases.js";

export type GatewayPhaseCounts = Record<GatewayCanonicalPhase, number>;

export const gatewayPhases = gatewayCanonicalPhaseStrings;

export { emptyGatewayPhaseCounts };

const gatewaysTotalMetric = "hypershell_gateways_total";

/** Unscoped fleet total trend (OBS-GFT-04): dedupe replicas, then sum. */
export const gatewayFleetTotalDailyPromql =
  apiServerPhaseTotal(gatewaysTotalMetric);
export const gatewayFleetTotalDailyStepSeconds = dailyRangeStepSeconds;

export interface DailyFleetTotal {
  date: string;
  total: number;
}

export interface GatewayMetricsResponse {
  counts: GatewayPhaseCounts;
  daily_fleet_totals?: DailyFleetTotal[];
}

function gatewayFleetTotalDailyQuery(namespace?: string): string {
  return apiServerPhaseTotal(gatewaysTotalMetric, {
    instanceNamespace: namespace,
  });
}

interface PrometheusQueryResponse {
  status: string;
  data?: {
    result: {
      metric: { phase?: string };
      value: [string, string];
    }[];
  };
}

function isGatewayMetricPhase(
  value: string,
): value is keyof GatewayPhaseCounts {
  return (gatewayPhases as readonly string[]).includes(value);
}

export async function queryGatewayPhaseCounts(
  prometheusUrl: MetricsSource,
  timeoutMs: number,
  namespace?: string,
): Promise<GatewayPhaseCounts> {
  // API gauges use the scrape target's namespace label. Every API-server replica
  // exports one series per phase and managed cluster, so dedupe the replicas per
  // (managed_cluster, phase) and then sum across managed clusters (GTW-ATTR-04).
  const query = apiServerPhaseTotals(gatewaysTotalMetric, {
    instanceNamespace: namespace,
  });

  const controller = new AbortController();
  const timeoutReason = new Error("Prometheus query timed out");
  const timeout = setTimeout(() => {
    controller.abort(timeoutReason);
  }, timeoutMs);

  try {
    const response = await fetchMetrics(
      prometheusUrl,
      query,
      controller.signal,
    );
    if (!response.ok) {
      throw new Error("Prometheus query request failed");
    }

    const body = (await response.json()) as PrometheusQueryResponse;
    if (body.status !== "success") {
      throw new Error("Prometheus query returned non-success status");
    }

    const counts = emptyGatewayPhaseCounts();
    const samples = body.data?.result ?? [];
    if (namespace && samples.length === 0) {
      throw new Error("No gateway metrics for the configured namespace");
    }
    for (const sample of samples) {
      const phase = sample.metric.phase;
      if (phase === undefined || !isGatewayMetricPhase(phase)) {
        continue;
      }
      const value = Number(sample.value[1]);
      if (!Number.isFinite(value) || value < 0) {
        throw new Error("Prometheus query returned invalid sample");
      }
      counts[phase] = Math.max(counts[phase], Math.round(value));
    }
    return counts;
  } finally {
    clearTimeout(timeout);
  }
}

async function queryGatewayDailyFleetTotals(
  prometheusUrl: MetricsSource,
  timeoutMs: number,
  namespace?: string,
  rangeDays: 7 | 30 = 7,
): Promise<DailyFleetTotal[]> {
  const { end, start } = utcCalendarRange(rangeDays);
  const samples = await queryPrometheusRangeScalarSamples(
    prometheusUrl,
    gatewayFleetTotalDailyQuery(namespace),
    start,
    end,
    `${String(gatewayFleetTotalDailyStepSeconds)}s`,
    timeoutMs,
  );

  return alignDailyIntegerSeries(samples).map(({ date, value }) => ({
    date,
    total: value,
  }));
}

export async function queryGatewayMetrics(
  prometheusUrl: MetricsSource,
  timeoutMs: number,
  namespace?: string,
  rangeDays: 7 | 30 = 7,
): Promise<GatewayMetricsResponse> {
  const counts = await queryGatewayPhaseCounts(
    prometheusUrl,
    timeoutMs,
    namespace,
  );

  try {
    const daily_fleet_totals = await queryGatewayDailyFleetTotals(
      prometheusUrl,
      timeoutMs,
      namespace,
      rangeDays,
    );
    return { counts, daily_fleet_totals };
  } catch {
    return { counts };
  }
}
