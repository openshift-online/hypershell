import { describe, expect, it } from "vitest";

import { readUrlState } from "../../lib/url-state";
import {
  baselinePolicy,
  gpuPolicy,
  manyPlatformPolicies,
  platformPolicies,
} from "./fixtures/platform-policy-fixtures";
import { platformPolicyListView } from "./platform-policy-list";
import {
  platformPolicyListUrlSchema,
  type PlatformPolicyListState,
} from "./platform-policy-url-state";

const defaultState: PlatformPolicyListState = {
  order: "asc",
  page: 1,
  query: "",
  size: 20,
  sort: "name",
};

describe("platform policy list view", () => {
  // Verifies: WEB-PADM-02.03
  it("sorts by would reject with enforced policies last and pages the result", () => {
    const policies = manyPlatformPolicies(25, 5);
    const state: PlatformPolicyListState = {
      ...defaultState,
      order: "desc",
      size: 10,
      sort: "would_reject",
    };

    const first = platformPolicyListView(policies, state);

    expect(first.total).toBe(25);
    expect(first.lastPage).toBe(3);
    expect(first.rows.map(({ effectiveMode }) => effectiveMode)).toEqual(
      Array.from({ length: 10 }, () => "audit"),
    );
    expect(
      first.rows.map(({ findingsLast24h }) => findingsLast24h.wouldReject),
    ).toEqual([19, 18, 17, 16, 15, 14, 13, 12, 11, 10]);
    for (const order of ["asc", "desc"] as const) {
      const last = platformPolicyListView(policies, {
        ...state,
        order,
        page: 3,
      });
      expect(last.rows.map(({ name }) => name)).toEqual([
        "policy-21",
        "policy-22",
        "policy-23",
        "policy-24",
        "policy-25",
      ]);
    }
  });

  // Verifies: WEB-PADM-02.03
  it("sorts by enforcement and applied counts with ties by name", () => {
    const policies = manyPlatformPolicies(10, 2);

    const enforcement = platformPolicyListView(policies, {
      ...defaultState,
      order: "desc",
      sort: "enforcement",
    });
    expect(enforcement.rows.map(({ name }) => name)).toEqual([
      "policy-09",
      "policy-10",
      "policy-01",
      "policy-02",
      "policy-03",
      "policy-04",
      "policy-05",
      "policy-06",
      "policy-07",
      "policy-08",
    ]);

    const applied = platformPolicyListView(policies, {
      ...defaultState,
      sort: "applied",
    });
    expect(
      applied.rows.map(({ name, rollout }) => [rollout.applied, name]),
    ).toEqual([
      [0, "policy-01"],
      [0, "policy-07"],
      [1, "policy-02"],
      [1, "policy-08"],
      [2, "policy-03"],
      [2, "policy-09"],
      [3, "policy-04"],
      [3, "policy-10"],
      [4, "policy-05"],
      [5, "policy-06"],
    ]);
  });

  // Verifies: WEB-PADM-02.03
  it("searches names and sorts by name in both directions", () => {
    const policies = platformPolicies();

    expect(
      platformPolicyListView(policies, { ...defaultState, order: "desc" }).rows,
    ).toEqual([baselinePolicy(), gpuPolicy()]);
    const search = platformPolicyListView(policies, {
      ...defaultState,
      query: " GPU ",
    });
    expect(search.rows).toEqual([gpuPolicy()]);
    expect(search.total).toBe(1);
    const none = platformPolicyListView(policies, {
      ...defaultState,
      query: "missing",
    });
    expect(none).toEqual({ lastPage: 1, rows: [], total: 0 });
  });

  // Verifies: WEB-PADM-02.03
  it("returns no rows for a page past the end and reports the last page", () => {
    const view = platformPolicyListView(manyPlatformPolicies(25, 5), {
      ...defaultState,
      page: 9,
      size: 10,
    });

    expect(view.rows).toEqual([]);
    expect(view.lastPage).toBe(3);
  });

  // Verifies: WEB-PADM-02.04
  it("falls back to the default sort, size, and search for invalid URL values", () => {
    const state = readUrlState(
      platformPolicyListUrlSchema,
      new URLSearchParams({ q: "x".repeat(3000), size: "7", sort: "rules" }),
    );

    expect(state).toEqual(defaultState);
    const view = platformPolicyListView(manyPlatformPolicies(25, 5), state);
    expect(view.rows).toHaveLength(20);
    expect(view.rows[0]?.name).toBe("policy-01");
  });
});
