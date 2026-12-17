import { describe, expect, it } from "vitest";

import { serviceSearchExpression } from "./sandbox-service-search";

// Verifies: OSG-SVCX-16, OSG-SVCX-16.04
describe("serviceSearchExpression", () => {
  it("matches the text in every searchable field with the search language", () => {
    expect(serviceSearchExpression("  web  ")).toBe(
      "name ilike '%web%' or sandbox ilike '%web%' or workspace ilike '%web%' or host ilike '%web%'",
    );
  });

  it("sends no search for blank text", () => {
    expect(serviceSearchExpression("   ")).toBeUndefined();
  });

  it("quotes and escapes the text so it matches literally", () => {
    expect(serviceSearchExpression("o'k_1%\\")).toContain(
      "name ilike '%o''k\\_1\\%\\\\%'",
    );
  });

  it("shortens long text to keep the request URL under 2 KiB", () => {
    for (const char of ["%", "'", "(", "!", "a", "\u{1F600}"]) {
      const expression = serviceSearchExpression(char.repeat(256));
      const encoded = new URLSearchParams({ search: expression ?? "" });
      expect(expression).toBeDefined();
      expect(encoded.toString().length).toBeLessThanOrEqual(1600);
    }
  });

  it("never splits a character when it shortens the text", () => {
    const expression = serviceSearchExpression("a" + "\u{1F600}".repeat(200));
    expect(expression).toBeDefined();
    expect(() => encodeURIComponent(expression ?? "")).not.toThrow();
  });
});
