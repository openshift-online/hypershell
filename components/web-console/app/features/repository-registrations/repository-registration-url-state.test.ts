import { describe, expect, it } from "vitest";

import {
  defaultRepositoryRegistrationListRequest,
  repositoryRegistrationMaxPage,
} from "../../application/repository-registrations/repository-registration-types";
import { urlStateMaxPage } from "../../lib/url-state";
import {
  hasActiveRepositoryRegistrationFilters,
  hasInvalidRepositoryRegistrationListState,
  parseRepositoryRegistrationListState,
  writeRepositoryRegistrationListState,
} from "./repository-registration-url-state";

describe("repository registration URL state", () => {
  // Verifies: WEB-REPO-02
  it("reads the defaults from an empty URL", () => {
    expect(parseRepositoryRegistrationListState(new URLSearchParams())).toEqual(
      defaultRepositoryRegistrationListRequest,
    );
  });

  it("round-trips a valid state and keeps unrelated parameters", () => {
    const params = new URLSearchParams(
      "search=app&state=Pending&sort=name&order=asc&page=3&size=50&other=1",
    );
    const state = parseRepositoryRegistrationListState(params);
    expect(state).toEqual({
      order: "asc",
      page: 3,
      search: "app",
      size: 50,
      sort: "name",
      state: "Pending",
    });
    expect(hasInvalidRepositoryRegistrationListState(params)).toBe(false);
    const written = writeRepositoryRegistrationListState(params, state);
    expect(written.get("other")).toBe("1");
    expect(written.get("state")).toBe("Pending");
  });

  // Verifies: WEB-REPO-02.01
  it.each([
    "state=Approved&size=7&sort=challenge",
    "state=Unknown",
    "sort=registrant",
    "order=up",
    "page=0",
    "page=1000000000",
    "size=25",
    "page=1",
    `search=${"a".repeat(51)}`,
  ])("normalizes %s", (query) => {
    const params = new URLSearchParams(query);
    expect(hasInvalidRepositoryRegistrationListState(params)).toBe(true);
    expect(
      writeRepositoryRegistrationListState(
        params,
        parseRepositoryRegistrationListState(params),
      ).toString(),
    ).toBe("");
  });

  // Verifies: WEB-REPO-02
  it("accepts pages up to the shared URL-state page limit", () => {
    const params = new URLSearchParams("page=999999999");

    expect(repositoryRegistrationMaxPage).toBe(urlStateMaxPage);
    expect(parseRepositoryRegistrationListState(params).page).toBe(
      repositoryRegistrationMaxPage,
    );
  });

  // Verifies: WEB-REPO-03
  it("reports active filters", () => {
    expect(hasActiveRepositoryRegistrationFilters({ search: "" })).toBe(false);
    expect(hasActiveRepositoryRegistrationFilters({ search: "a" })).toBe(true);
    expect(
      hasActiveRepositoryRegistrationFilters({ search: "", state: "Expired" }),
    ).toBe(true);
  });
});
