import { describe, expect, it } from "vitest";

import {
  parseGatewayListState,
  serializeGatewayListState,
} from "./gateway-list-state";

const defaultState = {
  onlyMine: false,
  page: 1,
  search: "",
  size: 20,
  sortDirection: "desc",
  sortField: "created",
};

describe("gateway list URL state", () => {
  // Verifies: WEB-GLIS-06
  it("round-trips the authoritative collection controls", () => {
    const state = parseGatewayListState(
      new URLSearchParams(
        "q=east&page=3&size=50&sort=owner&direction=asc&owner=mine&unrelated=ignored",
      ),
    );

    expect(state).toEqual({
      onlyMine: true,
      page: 3,
      search: "east",
      size: 50,
      sortDirection: "asc",
      sortField: "owner",
    });
    expect(serializeGatewayListState(state).toString()).toBe(
      "q=east&page=3&size=50&sort=owner&direction=asc&owner=mine",
    );
  });

  // Verifies: WEB-GLIS-06.03
  it("normalizes invalid controls to stable defaults (newest-first)", () => {
    expect(
      parseGatewayListState(
        new URLSearchParams("page=-1&size=999&sort=made-up&direction=sideways"),
      ),
    ).toEqual(defaultState);
  });

  // Verifies: WEB-GLIS-06
  it.each([
    "page=0",
    "page=02",
    "page=1000000000",
    "size=7",
    "size=020",
    "sort=Created",
    "direction=DESC",
    "owner=all",
    "owner=",
  ])("reads %s as the default state", (query) => {
    expect(parseGatewayListState(new URLSearchParams(query))).toEqual(
      defaultState,
    );
  });

  // Verifies: WEB-GLIS-06
  it("accepts the largest page", () => {
    expect(
      parseGatewayListState(new URLSearchParams("page=999999999")).page,
    ).toBe(999_999_999);
  });

  // Verifies: WEB-GLIS-06
  it.each([
    "name",
    "activeSandboxes",
    "status",
    "version",
    "cluster",
    "endpoint",
    "created",
    "owner",
  ])("accepts the %s sort", (sortField) => {
    expect(
      parseGatewayListState(new URLSearchParams({ sort: sortField })).sortField,
    ).toBe(sortField);
  });

  // Verifies: WEB-GLIS-06.04
  it("falls back to no search for a q longer than 32 characters", () => {
    const searchOf = (q: string) =>
      parseGatewayListState(new URLSearchParams({ q })).search;

    expect(searchOf("a".repeat(3000))).toBe("");
    expect(searchOf("a".repeat(33))).toBe("");
    expect(searchOf("a".repeat(32))).toBe("a".repeat(32));
  });

  it("omits the default newest-first sort and the off ownership filter", () => {
    const state = parseGatewayListState(new URLSearchParams(""));

    expect(state).toEqual(defaultState);
    // Default order and an unset ownership filter produce a clean URL.
    expect(serializeGatewayListState(state).toString()).toBe("");
  });

  it("round-trips the active sandbox count sort", () => {
    const state = parseGatewayListState(
      new URLSearchParams("sort=activeSandboxes&direction=desc"),
    );

    expect(state).toEqual({ ...defaultState, sortField: "activeSandboxes" });
    // direction=desc is the default and is omitted from the serialized URL.
    expect(serializeGatewayListState(state).toString()).toBe(
      "sort=activeSandboxes",
    );
  });

  // Verifies: WEB-GLIS-06.05
  it("round-trips the Services sort with search and page", () => {
    const state = parseGatewayListState(
      new URLSearchParams("q=team&sort=exposedServices&direction=desc&page=2"),
    );

    expect(state).toEqual({
      ...defaultState,
      page: 2,
      search: "team",
      sortDirection: "desc",
      sortField: "exposedServices",
    });
    // A Services sort with no direction applies the default, descending.
    expect(
      parseGatewayListState(new URLSearchParams("sort=exposedServices")),
    ).toEqual({ ...defaultState, sortField: "exposedServices" });
    // direction=desc is the default and is omitted from the serialized URL.
    expect(serializeGatewayListState(state).toString()).toBe(
      "q=team&page=2&sort=exposedServices",
    );
    expect(
      serializeGatewayListState({ ...state, sortDirection: "asc" }).toString(),
    ).toBe("q=team&page=2&sort=exposedServices&direction=asc");
  });

  // Verifies: WEB-GLIS-06, WEB-DATA-05
  it("keeps parameters it does not own and drops defaults it owns", () => {
    const previous = new URLSearchParams("page=4&q=east&utm=mail");
    const state = parseGatewayListState(previous);

    expect(
      serializeGatewayListState(
        { ...state, page: 1, search: "west" },
        previous,
      ).toString(),
    ).toBe("q=west&utm=mail");
    // The previous parameters are not changed.
    expect(previous.toString()).toBe("page=4&q=east&utm=mail");
  });
});
