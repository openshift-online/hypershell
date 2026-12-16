import { type GatewayStatusAppearance } from "./status-appearance";

const successColor = "var(--pf-t--global--color--status--success--default)";
const warningColor = "var(--pf-t--global--color--status--warning--default)";
const dangerColor = "var(--pf-t--global--color--status--danger--default)";
const infoColor = "var(--pf-t--global--color--status--info--default)";

/**
 * The gray chart color for unknown, inactive, unused, and neutral values
 * (`icon-status-tokens`, "Chart status colors").
 */
export const chartNeutralColor =
  "var(--pf-t--global--color--nonstatus--gray--default)";

/**
 * The chart color of each status appearance. Charts pass these CSS custom
 * properties to the chart library; they are never hex values.
 */
export const chartStatusColors: Readonly<
  Record<GatewayStatusAppearance, string>
> = {
  danger: dangerColor,
  inactive: chartNeutralColor,
  pending: infoColor,
  progress: infoColor,
  success: successColor,
  unknown: chartNeutralColor,
  warning: warningColor,
};

export function chartStatusColor(appearance: GatewayStatusAppearance): string {
  return chartStatusColors[appearance];
}

/**
 * Categorical chart colors, in their fixed order, for a series that is a
 * category and not a status (for example a provider, a region, or a
 * utilization fill).
 */
export const chartCategoricalColors: readonly string[] = [
  "var(--pf-t--global--color--nonstatus--blue--default)",
  "var(--pf-t--global--color--nonstatus--teal--default)",
  "var(--pf-t--global--color--nonstatus--purple--default)",
  "var(--pf-t--global--color--nonstatus--orange--default)",
  "var(--pf-t--global--color--nonstatus--yellow--default)",
  "var(--pf-t--global--color--nonstatus--green--default)",
  "var(--pf-t--global--color--nonstatus--orangered--default)",
  "var(--pf-t--global--color--nonstatus--red--default)",
];

/** The categorical color for the series at `index`, repeating the order. */
export function chartCategoricalColor(index: number): string {
  const count = chartCategoricalColors.length;
  const position = ((Math.trunc(index) % count) + count) % count;
  return chartCategoricalColors[position] ?? chartNeutralColor;
}
