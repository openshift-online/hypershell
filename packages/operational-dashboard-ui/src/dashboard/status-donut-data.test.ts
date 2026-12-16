import { describe, expect, it } from "vitest";

import { buildStatusDonutData } from "./status-donut-data";

const successColor = "var(--pf-t--global--color--status--success--default)";
const dangerColor = "var(--pf-t--global--color--status--danger--default)";

describe("buildStatusDonutData", () => {
  it("omits zero-count entries", () => {
    const result = buildStatusDonutData([
      {
        color: successColor,
        count: 5,
        label: "Ready",
        legendName: "Ready: 5",
      },
      {
        color: dangerColor,
        count: 0,
        label: "Not ready",
        legendName: "Not ready: 0",
      },
    ]);

    expect(result).toEqual({
      colorScale: [successColor],
      data: [{ x: "Ready", y: 5 }],
      legendData: [{ name: "Ready: 5" }],
    });
  });

  it("returns empty series when every entry is zero", () => {
    const result = buildStatusDonutData([
      {
        color: successColor,
        count: 0,
        label: "Ready",
        legendName: "Ready: 0",
      },
    ]);

    expect(result).toEqual({
      colorScale: [],
      data: [],
      legendData: [],
    });
  });
});
