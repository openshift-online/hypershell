import {
  chartCategoricalColors,
  chartNeutralColor,
} from "@openshift-online/hypershell-gateway-management-ui/status";
import { describe, expect, it } from "vitest";

import { getUtilizationColorScale } from "./utilization-chart";

describe("getUtilizationColorScale", () => {
  // Verifies: WEB-OPS-13, WEB-OPS-36.01
  it("fills used capacity with a categorical color and unused with gray", () => {
    expect(getUtilizationColorScale("cpu")).toEqual([
      chartCategoricalColors[0],
      chartNeutralColor,
    ]);
    expect(getUtilizationColorScale("memory")).toEqual([
      chartCategoricalColors[1],
      chartNeutralColor,
    ]);
  });

  // Verifies: WEB-OPS-36.03
  it("uses only PatternFly token colors", () => {
    for (const color of [
      ...getUtilizationColorScale("cpu"),
      ...getUtilizationColorScale("memory"),
    ]) {
      expect(color).toMatch(/^var\(--pf-t--(global|chart)--color--/);
    }
  });
});
