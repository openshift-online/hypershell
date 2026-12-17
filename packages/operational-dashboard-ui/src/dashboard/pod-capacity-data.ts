import {
  chartNeutralColor,
  chartStatusColor,
  type GatewayStatusAppearance,
} from "@openshift-online/hypershell-gateway-management-ui/status";
import type { IntlShape } from "react-intl";

import type { OperationalMetricPodPhases } from "../application/dashboard-types";
import { messages } from "../messages";
import {
  buildStatusDonutData,
  type StatusDonutDatum,
  type StatusDonutLegendDatum,
  type StatusDonutSeries,
} from "./status-donut-data";

export const POD_CAPACITY_PHASE_ORDER = [
  "running",
  "pending",
  "failed",
  "succeeded",
  "unknown",
  "unused",
] as const;

type PodCapacityPhaseKey = (typeof POD_CAPACITY_PHASE_ORDER)[number];
type PodPhaseKey = Exclude<PodCapacityPhaseKey, "unused">;

export type PodCapacityDatum = StatusDonutDatum;
export type PodCapacityLegendDatum = StatusDonutLegendDatum;

function podCapacityPhaseLabel(
  intl: IntlShape,
  phase: Exclude<PodCapacityPhaseKey, "unused">,
): string {
  switch (phase) {
    case "running":
      return intl.formatMessage(messages.podStatusRunning);
    case "pending":
      return intl.formatMessage(messages.podStatusPending);
    case "failed":
      return intl.formatMessage(messages.podStatusFailed);
    case "succeeded":
      return intl.formatMessage(messages.podStatusSucceeded);
    case "unknown":
      return intl.formatMessage(messages.podStatusUnknown);
  }
}

/**
 * WEB-OPS-17: Running and Succeeded use the success color, because a
 * succeeded pod completed normally; Pending uses the info color; Failed uses
 * the danger color; Unknown uses the gray color.
 */
export const POD_CAPACITY_PHASE_APPEARANCES = {
  failed: "danger",
  pending: "pending",
  running: "success",
  succeeded: "success",
  unknown: "unknown",
} as const satisfies Record<PodPhaseKey, GatewayStatusAppearance>;

export function buildPodCapacityData(
  intl: IntlShape,
  usedPods: number,
  capacityPods: number,
  podPhases: OperationalMetricPodPhases,
): StatusDonutSeries {
  const unusedPods = Math.max(capacityPods - usedPods, 0);
  const phaseCounts: Record<Exclude<PodCapacityPhaseKey, "unused">, number> = {
    failed: podPhases.failed,
    pending: podPhases.pending,
    running: podPhases.running,
    succeeded: podPhases.succeeded,
    unknown: podPhases.unknown,
  };

  const phaseEntries = POD_CAPACITY_PHASE_ORDER.filter(
    (phase): phase is Exclude<PodCapacityPhaseKey, "unused"> =>
      phase !== "unused",
  ).map((phase) => {
    const count = phaseCounts[phase];
    const label = podCapacityPhaseLabel(intl, phase);

    return {
      color: chartStatusColor(POD_CAPACITY_PHASE_APPEARANCES[phase]),
      count,
      label,
      legendName: intl.formatMessage(messages.statusDonutLegend, {
        count,
        status: label,
      }),
    };
  });

  const unusedLabel = intl.formatMessage(messages.podStatusUnused);

  return buildStatusDonutData([
    ...phaseEntries,
    {
      color: chartNeutralColor,
      count: unusedPods,
      label: unusedLabel,
      legendName: intl.formatMessage(messages.statusDonutLegend, {
        count: unusedPods,
        status: unusedLabel,
      }),
    },
  ]);
}
