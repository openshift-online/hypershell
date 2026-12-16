import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import {
  chartCategoricalColor,
  chartCategoricalColors,
  chartNeutralColor,
  chartStatusColor,
  chartStatusColors,
  type GatewayStatusAppearance,
  StatusIcon,
} from ".";

const appearances: GatewayStatusAppearance[] = [
  "danger",
  "inactive",
  "pending",
  "progress",
  "success",
  "unknown",
  "warning",
];

describe("shared status module (icon-status-tokens)", () => {
  // Verifies: WEB-OPS-36.01
  it.each([
    ["success", "var(--pf-t--global--color--status--success--default)"],
    ["warning", "var(--pf-t--global--color--status--warning--default)"],
    ["danger", "var(--pf-t--global--color--status--danger--default)"],
    ["pending", "var(--pf-t--global--color--status--info--default)"],
    ["progress", "var(--pf-t--global--color--status--info--default)"],
    ["unknown", "var(--pf-t--chart--color--black--500)"],
    ["inactive", "var(--pf-t--chart--color--black--500)"],
  ] as const)("gives %s the chart color token %s", (appearance, color) => {
    expect(chartStatusColor(appearance)).toBe(color);
    expect(chartStatusColors[appearance]).toBe(color);
  });

  // Verifies: WEB-OPS-36.01
  it("uses only PatternFly tokens, never hex colors", () => {
    const colors = [
      ...Object.values(chartStatusColors),
      ...chartCategoricalColors,
      chartNeutralColor,
    ];
    for (const color of colors) {
      expect(color).toMatch(/^var\(--pf-t--(global|chart)--color--/);
      expect(color).not.toMatch(/#[0-9a-f]{3,8}/i);
    }
  });

  it("uses saturated categorical colors without status hues", () => {
    expect(chartCategoricalColors).toEqual([
      "var(--pf-t--chart--color--blue--300)",
      "var(--pf-t--chart--color--purple--300)",
      "var(--pf-t--chart--color--teal--300)",
      "var(--pf-t--chart--color--black--500)",
    ]);
  });

  // Verifies: WEB-OPS-36.01
  it("repeats the categorical colors in their fixed order", () => {
    const count = chartCategoricalColors.length;
    expect(chartCategoricalColor(0)).toBe(chartCategoricalColors[0]);
    expect(chartCategoricalColor(count)).toBe(chartCategoricalColors[0]);
    expect(chartCategoricalColor(-1)).toBe(chartCategoricalColors[count - 1]);
  });

  it.each(appearances)("renders a decorative %s icon", (appearance) => {
    const { container } = render(<StatusIcon appearance={appearance} />);
    expect(container.firstElementChild).not.toBeNull();
    expect(screen.queryByRole("img")).toBeNull();
  });

  // Verifies: WEB-OPS-36.02
  it("names an icon that has no visible status text", () => {
    render(
      <StatusIcon accessibleName="2 clusters failed" appearance="danger" />,
    );
    expect(screen.getByRole("img", { name: "2 clusters failed" })).toBeTruthy();
  });
});
