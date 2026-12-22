import { describe, expect, it } from "vitest";

import type { PlatformServiceAccountOwner } from "../../application/platform-service-accounts/platform-service-account-types";
import { sortPlatformServiceAccountOwners } from "./platform-service-account-owners-tab";

function owner(
  username: string,
  createdAt: string,
  name?: string,
): PlatformServiceAccountOwner {
  return {
    createdAt,
    userId: `user-${username}`,
    username,
    ...(name === undefined ? {} : { name }),
  };
}

function usernames(owners: readonly PlatformServiceAccountOwner[]): string[] {
  return owners.map(({ username }) => username);
}

describe("sortPlatformServiceAccountOwners", () => {
  // Verifies: WEB-PSA-18
  it("sorts by added time and breaks ties by user ID", () => {
    const owners = [
      owner("casey", "2026-03-01T00:00:00Z"),
      owner("blair", "2026-01-01T00:00:00Z"),
      owner("avery", "2026-03-01T00:00:00Z"),
    ];

    expect(
      usernames(sortPlatformServiceAccountOwners(owners, "added", "asc")),
    ).toEqual(["blair", "avery", "casey"]);
    expect(
      usernames(sortPlatformServiceAccountOwners(owners, "added", "desc")),
    ).toEqual(["avery", "casey", "blair"]);
  });

  // Verifies: WEB-PSA-18
  it("puts an owner with an unreadable added time last in both directions", () => {
    const owners = [
      owner("dana", "not a date"),
      owner("blair", "2026-01-01T00:00:00Z"),
      owner("avery", "2026-03-01T00:00:00Z"),
    ];

    expect(
      usernames(sortPlatformServiceAccountOwners(owners, "added", "asc")),
    ).toEqual(["blair", "avery", "dana"]);
    expect(
      usernames(sortPlatformServiceAccountOwners(owners, "added", "desc")),
    ).toEqual(["avery", "blair", "dana"]);
  });

  // Verifies: WEB-PSA-18
  it("sorts by display name, falling back to the user ID", () => {
    const owners = [
      owner("zed", "2026-01-01T00:00:00Z", "Avery Zed"),
      owner("blair", "2026-01-01T00:00:00Z"),
    ];

    expect(
      usernames(sortPlatformServiceAccountOwners(owners, "name", "asc")),
    ).toEqual(["zed", "blair"]);
  });
});
