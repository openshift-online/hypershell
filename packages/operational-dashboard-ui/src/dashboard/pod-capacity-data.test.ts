import {
  chartNeutralColor,
  chartStatusColors,
} from "@openshift-online/hypershell-gateway-management-ui/status";
import { createIntl, createIntlCache } from "react-intl";
import { describe, expect, it } from "vitest";

import { messages } from "../messages";
import {
  buildPodCapacityData,
  POD_CAPACITY_PHASE_ORDER,
} from "./pod-capacity-data";

const intlMessages = Object.fromEntries(
  Object.values(messages).map((message) => [
    message.id,
    message.defaultMessage,
  ]),
);
const intl = createIntl(
  { locale: "en", messages: intlMessages },
  createIntlCache(),
);

describe("buildPodCapacityData", () => {
  it("includes phase segments and unused capacity", () => {
    const result = buildPodCapacityData(intl, 548, 2000, {
      failed: 16,
      pending: 12,
      running: 500,
      succeeded: 20,
      unknown: 0,
    });

    expect(result.data).toEqual([
      { x: "Running", y: 500 },
      { x: "Pending", y: 12 },
      { x: "Failed", y: 16 },
      { x: "Succeeded", y: 20 },
      { x: "Unused", y: 1452 },
    ]);
    expect(result.colorScale).toEqual([
      chartStatusColors.success,
      chartStatusColors.pending,
      chartStatusColors.danger,
      chartStatusColors.success,
      chartNeutralColor,
    ]);
  });

  it("uses success for succeeded pods and gray for unknown and unused (WEB-OPS-17.04)", () => {
    const result = buildPodCapacityData(intl, 551, 2000, {
      failed: 16,
      pending: 12,
      running: 500,
      succeeded: 20,
      unknown: 3,
    });
    const colorByLabel = new Map(
      result.data.map((datum, index) => [datum.x, result.colorScale[index]]),
    );

    expect(colorByLabel.get("Running")).toBe(
      "var(--pf-t--global--color--status--success--default)",
    );
    expect(colorByLabel.get("Succeeded")).toBe(
      "var(--pf-t--global--color--status--success--default)",
    );
    expect(colorByLabel.get("Pending")).toBe(
      "var(--pf-t--global--color--status--info--default)",
    );
    expect(colorByLabel.get("Failed")).toBe(
      "var(--pf-t--global--color--status--danger--default)",
    );
    expect(colorByLabel.get("Unknown")).toBe(chartNeutralColor);
    expect(colorByLabel.get("Unused")).toBe(chartNeutralColor);
    expect(result.colorScale).not.toContain(chartStatusColors.warning);
  });

  it("omits zero-count phase buckets but keeps unused when positive", () => {
    const result = buildPodCapacityData(intl, 8, 10, {
      failed: 0,
      pending: 0,
      running: 8,
      succeeded: 0,
      unknown: 0,
    });

    expect(result.data).toEqual([
      { x: "Running", y: 8 },
      { x: "Unused", y: 2 },
    ]);
  });

  it("orders phases before unused capacity", () => {
    expect(POD_CAPACITY_PHASE_ORDER).toEqual([
      "running",
      "pending",
      "failed",
      "succeeded",
      "unknown",
      "unused",
    ]);
  });
});
