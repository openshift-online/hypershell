import { queryPrometheusInstantScalar } from "./prometheus-instant-query.js";
import {
  alignDailyIntegerSeries,
  dailyRangeStepSeconds,
  hourlyRangeLookbackSeconds,
  hourlyRangeStepSeconds,
  mapHourlyIntegerSeries,
  queryPrometheusRangeScalarSamples,
  rollingHourlyRange,
  utcCalendarRange,
} from "./prometheus-range-query.js";
import {
  controlPlaneMetricsSource,
  type ControlPlaneMetricsSettings,
  type MetricsSource,
} from "./metrics-source.js";
import {
  apiServerPerGatewayTotal,
  controlPlanePerClusterTotal,
} from "./promql-aggregation.js";

export const gatewayActiveSandboxesPromql =
  "hypershell_gateways_active_sandboxes_total";
/** Base control-plane OTLP gauge name (OBS-SBXA-06); fleet PromQL wraps with sum(). */
export const gatewayOrphanedSandboxesPromql = "gateway_sandbox_orphaned";
export const gatewayExpiringSandboxesPromql = "gateway_sandbox_expiring";
export const gatewayIdleSandboxesPromql = "gateway_sandbox_idle";
export const gatewayActiveSandboxesHourlyStepSeconds = hourlyRangeStepSeconds;
export const gatewayActiveSandboxesHourlyLookbackSeconds =
  hourlyRangeLookbackSeconds;
export const gatewayActiveSandboxesDailyStepSeconds = dailyRangeStepSeconds;

/**
 * Fleet sum of a control-plane attention gauge (OBS-SBXA-06, OBS-CPL-13):
 * `max by (hypershell_cluster_id)` dedupes control-plane replicas of one
 * managed cluster before the sum across clusters. Instance scoping is added by
 * the metrics source (`k8s_namespace_name` on PROMETHEUS_URL, or the fleet
 * instance matcher; OBS-GMD-09).
 */
export function attentionFleetQuery(metric: string): string {
  return controlPlanePerClusterTotal(metric);
}

/**
 * Instance active-sandbox total from the API-server per-gateway gauge
 * (GTW-ATTR-04): dedupe the replica copies per gateway, then add the gateways.
 * A `max` over managed clusters alone keeps only the largest gateway of each
 * managed cluster.
 */
export function activeSandboxesFleetQuery(namespace?: string): string {
  return apiServerPerGatewayTotal(gatewayActiveSandboxesPromql, {
    instanceNamespace: namespace,
  });
}

export interface GatewaySandboxesHourlyActive {
  count: number;
  hour: string;
}

export interface GatewaySandboxesDailyActive {
  count: number;
  date: string;
}

export interface GatewaySandboxesCounts {
  active_sandboxes: number;
  orphaned_sandboxes?: number;
  expiring_sandboxes?: number;
  idle_sandboxes?: number;
  daily_active_sandboxes?: GatewaySandboxesDailyActive[];
  hourly_active_sandboxes?: GatewaySandboxesHourlyActive[];
}

async function queryHourlyActiveSandboxes(
  prometheusUrl: MetricsSource,
  timeoutMs: number,
  namespace?: string,
): Promise<GatewaySandboxesHourlyActive[]> {
  const { end, start } = rollingHourlyRange();
  const query = activeSandboxesFleetQuery(namespace);
  const samples = await queryPrometheusRangeScalarSamples(
    prometheusUrl,
    query,
    start,
    end,
    `${String(gatewayActiveSandboxesHourlyStepSeconds)}s`,
    timeoutMs,
  );

  return mapHourlyIntegerSeries(samples).map(({ hour, count }) => ({
    count,
    hour,
  }));
}

async function queryDailyActiveSandboxes(
  prometheusUrl: MetricsSource,
  timeoutMs: number,
  namespace?: string,
  rangeDays: 7 | 30 = 7,
): Promise<GatewaySandboxesDailyActive[]> {
  const { end, start } = utcCalendarRange(rangeDays);
  const query = activeSandboxesFleetQuery(namespace);
  const samples = await queryPrometheusRangeScalarSamples(
    prometheusUrl,
    query,
    start,
    end,
    `${String(gatewayActiveSandboxesDailyStepSeconds)}s`,
    timeoutMs,
  );

  return alignDailyIntegerSeries(samples).map(({ date, value }) => ({
    count: value,
    date,
  }));
}

/**
 * Active sandboxes and trends come from the API-server gauge on PROMETHEUS_URL.
 * Attention gauges come from the metrics source for control-plane series
 * (OBS-GMD-09); a failed or absent attention series omits only its field.
 */
export async function queryGatewaySandboxes(
  settings: ControlPlaneMetricsSettings,
  timeoutMs: number,
  rangeDays: 7 | 30 = 7,
): Promise<GatewaySandboxesCounts> {
  const prometheusUrl: MetricsSource = settings.prometheusUrl;
  const namespace = settings.prometheusNamespace;
  const attentionSource = controlPlaneMetricsSource(settings);
  const activeSandboxes = await queryPrometheusInstantScalar(
    prometheusUrl,
    activeSandboxesFleetQuery(namespace),
    timeoutMs,
  );

  const response: GatewaySandboxesCounts = {
    active_sandboxes: activeSandboxes,
  };

  // Query attention gauges in parallel so worst-case latency is one timeout,
  // not three stacked timeouts. Each failure still omits only that field.
  const [orphaned, expiring, idle] = await Promise.all([
    queryPrometheusInstantScalar(
      attentionSource,
      attentionFleetQuery(gatewayOrphanedSandboxesPromql),
      timeoutMs,
    ).catch(() => undefined),
    queryPrometheusInstantScalar(
      attentionSource,
      attentionFleetQuery(gatewayExpiringSandboxesPromql),
      timeoutMs,
    ).catch(() => undefined),
    queryPrometheusInstantScalar(
      attentionSource,
      attentionFleetQuery(gatewayIdleSandboxesPromql),
      timeoutMs,
    ).catch(() => undefined),
  ]);
  if (orphaned !== undefined) {
    response.orphaned_sandboxes = orphaned;
  }
  if (expiring !== undefined) {
    response.expiring_sandboxes = expiring;
  }
  if (idle !== undefined) {
    response.idle_sandboxes = idle;
  }

  try {
    response.hourly_active_sandboxes = await queryHourlyActiveSandboxes(
      prometheusUrl,
      timeoutMs,
      namespace,
    );
  } catch {
    // Omit hourly trend only.
  }

  try {
    response.daily_active_sandboxes = await queryDailyActiveSandboxes(
      prometheusUrl,
      timeoutMs,
      namespace,
      rangeDays,
    );
  } catch {
    // Omit daily trend only.
  }

  return response;
}
