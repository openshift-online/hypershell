import { chartStatusColors } from "@openshift-online/hypershell-gateway-management-ui/status";
import { createIntl, createIntlCache } from "react-intl";
import { describe, expect, it } from "vitest";

import { messages } from "../messages";
import { buildGatewayStatusData } from "./gateway-status-data";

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

describe("buildGatewayStatusData", () => {
  it("omits zero-count buckets from donut data", () => {
    const result = buildGatewayStatusData(intl, {
      degraded: 1,
      failed: 0,
      healthy: 5,
      provisioning: 2,
    });

    expect(result.data).toEqual([
      { x: "Healthy", y: 5 },
      { x: "Provisioning", y: 2 },
      { x: "Degraded", y: 1 },
    ]);
    expect(result.colorScale).toEqual([
      chartStatusColors.success,
      chartStatusColors.progress,
      chartStatusColors.warning,
    ]);
    expect(result.legendData).toHaveLength(3);
  });

  it("takes every bucket color from the shared chart status tokens", () => {
    const result = buildGatewayStatusData(intl, {
      degraded: 1,
      failed: 1,
      healthy: 1,
      provisioning: 1,
    });

    expect(result.colorScale).toEqual([
      "var(--pf-t--global--color--status--success--default)",
      "var(--pf-t--global--color--status--info--default)",
      "var(--pf-t--global--color--status--warning--default)",
      "var(--pf-t--global--color--status--danger--default)",
    ]);
    for (const color of result.colorScale) {
      expect(color).not.toMatch(/#[0-9a-f]{3,8}/iu);
    }
  });

  it("returns empty series when every bucket is zero", () => {
    const result = buildGatewayStatusData(intl, {
      degraded: 0,
      failed: 0,
      healthy: 0,
      provisioning: 0,
    });

    expect(result.data).toEqual([]);
    expect(result.colorScale).toEqual([]);
    expect(result.legendData).toEqual([]);
  });
});
