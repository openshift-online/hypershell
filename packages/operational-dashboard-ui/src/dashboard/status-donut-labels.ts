import type { IntlShape } from "react-intl";

import { messages } from "../messages";

/**
 * WEB-OPS-16, WEB-HOME-07: the localized legend entry of a status donut
 * segment, for example `Running: 35`, so every surface that draws a status
 * donut shows the same legend text.
 */
export function statusDonutLegendName(
  intl: IntlShape,
  status: string,
  count: number,
): string {
  return intl.formatMessage(messages.statusDonutLegend, { count, status });
}

/**
 * The localized data label of a status donut segment, for example
 * `Running: 35`.
 */
export function statusDonutDataLabel(
  intl: IntlShape,
  status: string,
  count: number,
): string {
  return intl.formatMessage(messages.statusDonutDataLabel, { count, status });
}
