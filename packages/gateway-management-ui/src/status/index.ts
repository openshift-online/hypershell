/**
 * The shared status module (`patterns/foundations/icon-status-tokens.md`):
 * the status mapping, the status icons, and the chart colors. It has no
 * dependency beyond React and PatternFly, so other packages can import it
 * through the `./status` export.
 */
export {
  type GatewayStatusAppearance,
  gatewayStatusAppearance,
} from "./status-appearance";
export {
  chartCategoricalColor,
  chartCategoricalColors,
  chartNeutralColor,
  chartStatusColor,
  chartStatusColors,
} from "./chart-colors";
export { StatusIcon } from "./status-icon";
