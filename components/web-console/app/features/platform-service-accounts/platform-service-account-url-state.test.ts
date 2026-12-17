import { describe, expect, it } from "vitest";

import { defaultPlatformServiceAccountListRequest } from "../../application/platform-service-accounts/platform-service-account-types";
import {
  hasActivePlatformServiceAccountFilters,
  parsePlatformServiceAccountDetailTab,
  parsePlatformServiceAccountGatewaysPaging,
  parsePlatformServiceAccountListState,
  writePlatformServiceAccountDetailTab,
  writePlatformServiceAccountGatewaysPaging,
  writePlatformServiceAccountListState,
} from "./platform-service-account-url-state";

describe("platform service account URL state", () => {
  // Verifies: WEB-PSA-02, WEB-DATA-05
  it("reads the collection defaults from an empty URL", () => {
    expect(parsePlatformServiceAccountListState(new URLSearchParams())).toEqual(
      defaultPlatformServiceAccountListRequest,
    );
  });

  // Verifies: WEB-PSA-02.01
  it("round-trips a valid collection state and keeps other parameters", () => {
    const params = new URLSearchParams(
      "search=bot&status=disabled&cost_center=cc-1042&sort=name&order=asc&page=3&size=50&other=1",
    );
    const state = parsePlatformServiceAccountListState(params);
    expect(state).toEqual({
      costCenter: "cc-1042",
      order: "asc",
      page: 3,
      search: "bot",
      size: 50,
      sort: "name",
      status: "disabled",
    });
    const written = writePlatformServiceAccountListState(params, state);
    expect(written.get("other")).toBe("1");
    expect(written.get("status")).toBe("disabled");
    expect(written.get("cost_center")).toBe("cc-1042");
  });

  // Verifies: WEB-PSA-02.02, WEB-PSA-02.04
  it.each([
    "status=error",
    "sort=cost_center",
    "order=up",
    "page=0",
    "page=1000000000",
    "size=7",
    "cost_center=cc%201042",
    `cost_center=${"c".repeat(65)}`,
    `search=${"x".repeat(129)}`,
    "page=1&size=20&sort=created_at&order=desc",
  ])("writes %s back as the defaults", (query) => {
    const params = new URLSearchParams(query);
    expect(
      writePlatformServiceAccountListState(
        params,
        parsePlatformServiceAccountListState(params),
      ).toString(),
    ).toBe("");
  });

  // Verifies: WEB-PSA-02.04
  it("keeps a search and a cost center at their limits", () => {
    const state = parsePlatformServiceAccountListState(
      new URLSearchParams({
        cost_center: "c".repeat(64),
        search: "x".repeat(128),
      }),
    );
    expect(state.costCenter).toBe("c".repeat(64));
    expect(state.search).toBe("x".repeat(128));
  });

  // Verifies: WEB-PSA-06
  it("reports active filters", () => {
    const defaults = defaultPlatformServiceAccountListRequest;
    expect(hasActivePlatformServiceAccountFilters(defaults)).toBe(false);
    expect(
      hasActivePlatformServiceAccountFilters({ ...defaults, search: "a" }),
    ).toBe(true);
    expect(
      hasActivePlatformServiceAccountFilters({ ...defaults, costCenter: "c" }),
    ).toBe(true);
    expect(
      hasActivePlatformServiceAccountFilters({ ...defaults, status: "ready" }),
    ).toBe(true);
  });

  // Verifies: WEB-PSA-02.03
  it.each([
    ["", "details"],
    ["tab=owners", "owners"],
    ["tab=gateways", "gateways"],
    ["tab=secrets", "details"],
  ] as const)("reads the tab from %s", (query, tab) => {
    expect(
      parsePlatformServiceAccountDetailTab(new URLSearchParams(query)),
    ).toBe(tab);
  });

  // Verifies: WEB-PSA-02.03
  it("writes Details as no tab parameter and keeps other parameters", () => {
    const params = new URLSearchParams("tab=owners&gateways-page=2");
    expect(
      writePlatformServiceAccountDetailTab(params, "details").toString(),
    ).toBe("gateways-page=2");
    expect(
      writePlatformServiceAccountDetailTab(params, "gateways").get("tab"),
    ).toBe("gateways");
  });

  // Verifies: WEB-PSA-02.05
  it("reads the Gateways tab page and size with the gateways- prefix", () => {
    expect(
      parsePlatformServiceAccountGatewaysPaging(
        new URLSearchParams("tab=gateways&gateways-page=3&gateways-size=10"),
      ),
    ).toEqual({ page: 3, size: 10 });
    expect(
      parsePlatformServiceAccountGatewaysPaging(new URLSearchParams()),
    ).toEqual({ page: 1, size: 20 });
    // The collection parameters have no prefix and do not page the tab.
    expect(
      parsePlatformServiceAccountGatewaysPaging(
        new URLSearchParams("page=4&size=50"),
      ),
    ).toEqual({ page: 1, size: 20 });
  });

  // Verifies: WEB-PSA-02.05
  it.each([
    ["gateways-size=7", { page: 1, size: 20 }],
    ["gateways-size=25", { page: 1, size: 20 }],
    ["gateways-page=0", { page: 1, size: 20 }],
    ["gateways-page=-2", { page: 1, size: 20 }],
    ["gateways-page=1000000000", { page: 1, size: 20 }],
    ["gateways-page=abc", { page: 1, size: 20 }],
    [
      "gateways-page=999999999&gateways-size=100",
      { page: 999999999, size: 100 },
    ],
  ] as const)("reads %s", (query, paging) => {
    expect(
      parsePlatformServiceAccountGatewaysPaging(new URLSearchParams(query)),
    ).toEqual(paging);
  });

  // Verifies: WEB-PSA-02.05
  it("writes the Gateways tab paging, omits defaults, and keeps the tab", () => {
    const params = new URLSearchParams("tab=gateways&gateways-page=3");
    expect(
      writePlatformServiceAccountGatewaysPaging(params, {
        page: 3,
        size: 10,
      }).toString(),
    ).toBe("tab=gateways&gateways-page=3&gateways-size=10");
    expect(
      writePlatformServiceAccountGatewaysPaging(params, {
        page: 1,
        size: 20,
      }).toString(),
    ).toBe("tab=gateways");
  });
});
