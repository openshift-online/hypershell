import {
  chartCategoricalColor,
  chartNeutralColor,
} from "@openshift-online/hypershell-gateway-management-ui/status";
import type { IntlShape } from "react-intl";

import { messages } from "../messages";
import {
  buildStatusDonutData,
  type StatusDonutSeries,
} from "./status-donut-data";

const unknownBucketKey = "unknown";

export function inventoryDimensionLabel(
  intl: IntlShape,
  dimensionKey: string,
): string {
  if (dimensionKey === unknownBucketKey) {
    return intl.formatMessage(messages.inventoryStatusUnknown);
  }

  return dimensionKey;
}

export function sortInventoryDimensionEntries(
  buckets: Record<string, number>,
): { count: number; label: string }[] {
  return Object.entries(buckets)
    .filter(([, count]) => count > 0)
    .map(([label, count]) => ({ count, label }))
    .sort((left, right) => {
      if (right.count !== left.count) {
        return right.count - left.count;
      }

      return left.label.localeCompare(right.label);
    });
}

export function buildInventoryDimensionDonutData(
  intl: IntlShape,
  buckets: Record<string, number> | undefined,
): StatusDonutSeries {
  if (buckets === undefined) {
    return { colorScale: [], data: [], legendData: [] };
  }

  const sortedEntries = sortInventoryDimensionEntries(buckets);

  return buildStatusDonutData(
    sortedEntries.map(({ label: dimensionKey, count }, index) => {
      const label = inventoryDimensionLabel(intl, dimensionKey);
      const color =
        dimensionKey === unknownBucketKey
          ? chartNeutralColor
          : chartCategoricalColor(index);

      return {
        color,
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
