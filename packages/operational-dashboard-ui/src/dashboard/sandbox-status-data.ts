import {
  chartStatusColor,
  type GatewayStatusAppearance,
} from "@openshift-online/hypershell-gateway-management-ui/status";
import type { IntlShape } from "react-intl";

import type { OperationalMetricStatus } from "../application/dashboard-types";
import { messages } from "../messages";
import {
  GATEWAY_STATUS_APPEARANCES,
  GATEWAY_STATUS_ORDER,
} from "./gateway-status-data";
import {
  buildStatusDonutData,
  type StatusDonutDatum,
  type StatusDonutLegendDatum,
  type StatusDonutSeries,
} from "./status-donut-data";

export const SANDBOX_STATUS_ORDER = GATEWAY_STATUS_ORDER;

/**
 * WEB-OPS-12: sandbox lifecycle buckets and their status appearances. Active
 * uses the success color, Expiring the warning color, Orphaned the danger
 * color, and Idle the info color.
 */
export const SANDBOX_LIFECYCLE_APPEARANCES = {
  active: "success",
  expiring: "warning",
  idle: "pending",
  orphaned: "danger",
} as const satisfies Record<string, GatewayStatusAppearance>;

export type SandboxLifecycleBucket = keyof typeof SANDBOX_LIFECYCLE_APPEARANCES;

/**
 * WEB-OPS-16: the status appearance of a sandbox lifecycle bucket, so other
 * surfaces (the web console homepage, WEB-HOME-07) use the same sandbox
 * vocabulary. An unrecognized bucket is unknown.
 */
export function sandboxLifecycleAppearance(
  bucket: string,
): GatewayStatusAppearance {
  return Object.hasOwn(SANDBOX_LIFECYCLE_APPEARANCES, bucket)
    ? SANDBOX_LIFECYCLE_APPEARANCES[bucket as SandboxLifecycleBucket]
    : "unknown";
}

export type SandboxStatusKey = (typeof SANDBOX_STATUS_ORDER)[number];

export type SandboxStatusDatum = StatusDonutDatum;
export type SandboxStatusLegendDatum = StatusDonutLegendDatum;

function sandboxStatusLabel(intl: IntlShape, status: SandboxStatusKey): string {
  switch (status) {
    case "healthy":
      return intl.formatMessage(messages.sandboxStatusActive);
    case "provisioning":
      return intl.formatMessage(messages.gatewayStatusProvisioning);
    case "degraded":
      return intl.formatMessage(messages.gatewayStatusDegraded);
    case "failed":
      return intl.formatMessage(messages.gatewayStatusFailed);
  }
}

function buildSandboxStatusBreakdownData(
  intl: IntlShape,
  status: OperationalMetricStatus,
): StatusDonutSeries {
  return buildStatusDonutData(
    SANDBOX_STATUS_ORDER.map((key) => {
      const count = status[key] ?? 0;
      const label = sandboxStatusLabel(intl, key);

      return {
        color: chartStatusColor(GATEWAY_STATUS_APPEARANCES[key]),
        count,
        label,
        legendName: intl.formatMessage(messages.statusDonutLegend, {
          count,
          status: label,
        }),
      };
    }),
  );
}

function buildSandboxActiveTotalData(
  intl: IntlShape,
  activeCount: number,
): StatusDonutSeries {
  const label = intl.formatMessage(messages.sandboxStatusActive);

  return buildStatusDonutData([
    {
      color: chartStatusColor(SANDBOX_LIFECYCLE_APPEARANCES.active),
      count: activeCount,
      label,
      legendName: intl.formatMessage(messages.statusDonutLegend, {
        count: activeCount,
        status: label,
      }),
    },
  ]);
}

function buildSandboxLifecycleData(
  intl: IntlShape,
  metric: {
    expiringSandboxes?: number;
    idleSandboxes?: number;
    orphanedSandboxes?: number;
    value: string;
  },
): StatusDonutSeries {
  const total = Number(metric.value);
  const expiring = metric.expiringSandboxes ?? 0;
  const idle = metric.idleSandboxes ?? 0;
  const orphaned = metric.orphanedSandboxes ?? 0;
  const active = Math.max(0, total - expiring - idle - orphaned);
  const entries = [
    [
      messages.sandboxStatusActive,
      active,
      SANDBOX_LIFECYCLE_APPEARANCES.active,
    ],
    [
      messages.sandboxAttentionExpiringSoon,
      expiring,
      SANDBOX_LIFECYCLE_APPEARANCES.expiring,
    ],
    [messages.sandboxAttentionIdle, idle, SANDBOX_LIFECYCLE_APPEARANCES.idle],
    [
      messages.sandboxAttentionOrphaned,
      orphaned,
      SANDBOX_LIFECYCLE_APPEARANCES.orphaned,
    ],
  ] as const;

  return buildStatusDonutData(
    entries.map(([message, count, appearance]) => {
      const label = intl
        .formatMessage(message, { count })
        .replace(/^\d+\s*/, "");
      return {
        color: chartStatusColor(appearance),
        count,
        label,
        legendName: intl.formatMessage(messages.statusDonutLegend, {
          count,
          status: label,
        }),
      };
    }),
  );
}

export function buildSandboxStatusData(
  intl: IntlShape,
  metric: {
    expiringSandboxes?: number;
    idleSandboxes?: number;
    orphanedSandboxes?: number;
    status?: OperationalMetricStatus;
    value: string;
  },
): StatusDonutSeries {
  if (metric.status !== undefined) {
    return buildSandboxStatusBreakdownData(intl, metric.status);
  }

  if (
    metric.expiringSandboxes !== undefined ||
    metric.idleSandboxes !== undefined ||
    metric.orphanedSandboxes !== undefined
  ) {
    return buildSandboxLifecycleData(intl, metric);
  }

  const parsed = Number(metric.value);
  const activeCount = Number.isFinite(parsed) ? Math.max(0, parsed) : 0;

  return buildSandboxActiveTotalData(intl, activeCount);
}
