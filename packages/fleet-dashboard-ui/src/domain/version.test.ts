import { describe, expect, it } from "vitest";

import { buildEpochMs, shortVersion } from "./version";

describe("shortVersion", () => {
  // Verifies: SDLC-VIS-07.05
  it("shortens a commit SHA to 7 characters", () => {
    expect(shortVersion("3ad06c50e891ff75d87258f7b20bbde0d147e4c7")).toBe(
      "3ad06c5",
    );
  });

  it("keeps a value that is not a commit SHA", () => {
    expect(shortVersion("unknown")).toBe("unknown");
    expect(shortVersion("")).toBe("");
  });
});

describe("buildEpochMs", () => {
  // Verifies: SDLC-VIS-07.05
  it("parses an RFC 3339 compile time", () => {
    expect(buildEpochMs("2026-12-10T07:22:58Z")).toBe(
      Date.UTC(2026, 11, 10, 7, 22, 58),
    );
  });

  it("returns null for a missing or malformed stamp", () => {
    expect(buildEpochMs("unknown")).toBeNull();
    expect(buildEpochMs("not a time")).toBeNull();
  });
});
