import { describe, expect, it } from "vitest";

import { readUrlState, writeUrlState } from "../../lib/url-state";
import {
  platformPolicyDetailTabUrlSchema,
  platformPolicyFindingsUrlSchema,
  platformPolicyGatewaysUrlSchema,
  platformPolicyListUrlSchema,
  platformPolicyPageCorrection,
  toPlatformPolicyPageSize,
} from "./platform-policy-url-state";

describe("platform policy URL state", () => {
  // Verifies: WEB-PADM-02.04
  it("reads the policies list parameters and writes only non-defaults", () => {
    const params = new URLSearchParams(
      "q=gpu&sort=would_reject&order=desc&page=2&size=10",
    );
    const state = readUrlState(platformPolicyListUrlSchema, params);

    expect(state).toEqual({
      order: "desc",
      page: 2,
      query: "gpu",
      size: 10,
      sort: "would_reject",
    });
    expect(
      writeUrlState(platformPolicyListUrlSchema, new URLSearchParams(), {
        ...state,
        order: "asc",
        page: 1,
        size: 20,
        sort: "name",
      }).toString(),
    ).toBe("q=gpu");
    expect(
      readUrlState(
        platformPolicyListUrlSchema,
        new URLSearchParams({ q: "x".repeat(129) }),
      ).query,
    ).toBe("");
  });

  // Verifies: WEB-DATA-05.03
  it("prefixes the gateways and findings parameters of the detail view", () => {
    const params = new URLSearchParams(
      [
        "tab=findings",
        "gateways-search=pay",
        "gateways-condition=pending",
        "gateways-sort=would_reject_24h",
        "gateways-order=desc",
        "gateways-page=3",
        "gateways-size=50",
        "findings-gateway=payments-gateway",
        "findings-outcome=would-reject",
        "findings-order=asc",
        "findings-page=4",
        "findings-size=100",
      ].join("&"),
    );

    expect(readUrlState(platformPolicyDetailTabUrlSchema, params)).toEqual({
      tab: "findings",
    });
    expect(readUrlState(platformPolicyGatewaysUrlSchema, params)).toEqual({
      condition: "pending",
      order: "desc",
      page: 3,
      search: "pay",
      size: 50,
      sort: "would_reject_24h",
    });
    expect(readUrlState(platformPolicyFindingsUrlSchema, params)).toEqual({
      gatewayId: "payments-gateway",
      order: "asc",
      outcome: "would-reject",
      page: 4,
      size: 100,
    });
    const next = writeUrlState(platformPolicyGatewaysUrlSchema, params, {
      condition: undefined,
      order: "asc",
      page: 1,
      search: "",
      size: 20,
      sort: "gateway_name",
    });
    expect(next.toString()).toBe(
      [
        "tab=findings",
        "findings-gateway=payments-gateway",
        "findings-outcome=would-reject",
        "findings-order=asc",
        "findings-page=4",
        "findings-size=100",
      ].join("&"),
    );
  });

  // Verifies: WEB-DATA-05.01
  it("falls back to the defaults for invalid detail parameters", () => {
    const params = new URLSearchParams({
      "findings-gateway": "g".repeat(65),
      "findings-order": "sideways",
      "findings-outcome": "allowed",
      "gateways-condition": "broken",
      "gateways-search": "s".repeat(51),
      "gateways-size": "7",
      "gateways-sort": "revision",
      gpage: "2",
      tab: "rules",
    });

    expect(readUrlState(platformPolicyDetailTabUrlSchema, params).tab).toBe(
      "overview",
    );
    expect(readUrlState(platformPolicyGatewaysUrlSchema, params)).toEqual({
      condition: undefined,
      order: "asc",
      page: 1,
      search: "",
      size: 20,
      sort: "gateway_name",
    });
    expect(readUrlState(platformPolicyFindingsUrlSchema, params)).toEqual({
      gatewayId: undefined,
      order: "desc",
      outcome: undefined,
      page: 1,
      size: 20,
    });
  });

  // Verifies: WEB-PADM-04.06
  it("corrects only a settled empty page past the end of a collection", () => {
    expect(
      platformPolicyPageCorrection(40, 20, { items: [], total: 45 }),
    ).toBe(3);
    expect(
      platformPolicyPageCorrection(2, 20, { items: [], total: 45 }),
    ).toBeUndefined();
    expect(
      platformPolicyPageCorrection(40, 20, { items: [], total: 0 }),
    ).toBeUndefined();
    expect(
      platformPolicyPageCorrection(40, 20, { items: [{}], total: 45 }),
    ).toBeUndefined();
    expect(platformPolicyPageCorrection(40, 20, undefined)).toBeUndefined();
    expect(toPlatformPolicyPageSize(50, 20)).toBe(50);
    expect(toPlatformPolicyPageSize(7, 20)).toBe(20);
  });
});
