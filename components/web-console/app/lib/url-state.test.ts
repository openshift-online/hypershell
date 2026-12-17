import { describe, expect, it } from "vitest";

import {
  enumParameter,
  hasInvalidUrlState,
  lastUrlStatePage,
  optionalEnumParameter,
  optionalTextParameter,
  pageParameter,
  pageSizeParameter,
  prefixUrlStateSchema,
  readUrlState,
  textParameter,
  urlStateMaxPage,
  urlStateNavigateOptions,
  writeUrlState,
  type UrlStateChangeReason,
} from "./url-state";

const dnsLabel = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/u;

describe("enumParameter", () => {
  const sort = enumParameter("sort", ["name", "created"], "created");

  // Verifies: WEB-DATA-05
  it.each([
    ["missing", null, "created"],
    ["valid", "name", "name"],
    ["default", "created", "created"],
    ["unknown", "owner", "created"],
    ["empty", "", "created"],
    ["differently cased", "NAME", "created"],
    ["padded", " name", "created"],
    ["over-long", "n".repeat(3000), "created"],
  ])("reads a %s value", (_label, raw, expected) => {
    expect(sort.parse(raw)).toBe(expected);
  });

  it("declares its name, default, and URL text", () => {
    expect(sort.name).toBe("sort");
    expect(sort.defaultValue).toBe("created");
    expect(sort.serialize("name")).toBe("name");
  });
});

describe("optionalEnumParameter", () => {
  const status = optionalEnumParameter("status", ["ready", "error"]);

  // Verifies: WEB-DATA-05
  it.each([
    ["missing", null, undefined],
    ["valid", "ready", "ready"],
    ["unknown", "active", undefined],
    ["empty", "", undefined],
    ["malformed", "ready,error", undefined],
    ["over-long", "r".repeat(3000), undefined],
  ])("reads a %s value", (_label, raw, expected) => {
    expect(status.parse(raw)).toBe(expected);
  });

  it("writes no value for the default, all values", () => {
    expect(status.defaultValue).toBeUndefined();
    expect(status.serialize(undefined)).toBe("");
    expect(status.serialize("error")).toBe("error");
  });
});

describe("pageParameter", () => {
  const page = pageParameter("page");

  // Verifies: WEB-DATA-05
  it.each([
    ["missing", null, 1],
    ["first", "1", 1],
    ["valid", "2", 2],
    ["largest", "999999999", urlStateMaxPage],
    ["too large", "1000000000", 1],
    ["zero", "0", 1],
    ["negative", "-1", 1],
    ["zero-padded", "02", 1],
    ["fractional", "1.5", 1],
    ["exponent", "1e3", 1],
    ["padded", " 2", 1],
    ["non-numeric", "two", 1],
    ["empty", "", 1],
    ["over-long", "9".repeat(3000), 1],
  ])("reads a %s value", (_label, raw, expected) => {
    expect(page.parse(raw)).toBe(expected);
  });

  it("defaults to page 1 and writes the page number", () => {
    expect(page.defaultValue).toBe(1);
    expect(page.serialize(42)).toBe("42");
  });
});

describe("pageSizeParameter", () => {
  const size = pageSizeParameter("size", [10, 20, 50, 100], 20);

  // Verifies: WEB-DATA-05
  it.each([
    ["missing", null, 20],
    ["smallest option", "10", 10],
    ["largest option", "100", 100],
    ["unlisted", "7", 20],
    ["too large", "500", 20],
    ["zero-padded", "050", 20],
    ["fractional", "50.0", 20],
    ["non-numeric", "fifty", 20],
    ["empty", "", 20],
    ["over-long", "1".repeat(3000), 20],
  ])("reads a %s value", (_label, raw, expected) => {
    expect(size.parse(raw)).toBe(expected);
  });

  it("writes the page size", () => {
    expect(size.serialize(50)).toBe("50");
  });
});

describe("textParameter", () => {
  const search = textParameter("search", 128);

  // Verifies: WEB-DATA-05
  it.each([
    ["missing", null, ""],
    ["valid", "dana", "dana"],
    ["empty", "", ""],
    ["literal", "a%_b*", "a%_b*"],
    ["maximum-length", "a".repeat(128), "a".repeat(128)],
    ["one character too long", "a".repeat(129), ""],
    ["3000-character", "a".repeat(3000), ""],
  ])("reads a %s value", (_label, raw, expected) => {
    expect(search.parse(raw)).toBe(expected);
  });

  // Verifies: WEB-DATA-05
  it("never shortens an over-long value", () => {
    const short = textParameter("search", 5);

    expect(short.parse("abcde")).toBe("abcde");
    expect(short.parse("abcdef")).toBe("");
  });

  it("falls back for text that does not match the declared pattern", () => {
    const label = textParameter("label", 63, dnsLabel);

    expect(label.parse("team-a")).toBe("team-a");
    expect(label.parse("Team-A")).toBe("");
  });

  // Verifies: WEB-DATA-05
  it.each([129, 0, 1.5])("rejects a declared maximum of %s", (maxLength) => {
    expect(() => textParameter("search", maxLength)).toThrow(RangeError);
  });
});

describe("optionalTextParameter", () => {
  const workspace = optionalTextParameter("workspace", 63, dnsLabel);

  // Verifies: WEB-DATA-05
  it.each([
    ["missing", null, undefined],
    ["valid", "team-a", "team-a"],
    ["empty", "", undefined],
    ["uppercase", "Team-A", undefined],
    ["leading-hyphen", "-team", undefined],
    ["trailing-hyphen", "team-", undefined],
    ["maximum-length", "a".repeat(63), "a".repeat(63)],
    ["one character too long", "a".repeat(64), undefined],
    ["3000-character", "a".repeat(3000), undefined],
  ])("reads a %s value", (_label, raw, expected) => {
    expect(workspace.parse(raw)).toBe(expected);
  });

  it("tests every value the same way with a global pattern", () => {
    const global = optionalTextParameter("workspace", 63, /^[a-z]+$/gu);

    expect(global.parse("team")).toBe("team");
    expect(global.parse("team")).toBe("team");
  });

  it("writes no value for the default", () => {
    expect(workspace.serialize(undefined)).toBe("");
    expect(workspace.serialize("team-a")).toBe("team-a");
  });

  it("rejects a declared maximum over 128 characters", () => {
    expect(() => optionalTextParameter("workspace", 200)).toThrow(RangeError);
  });
});

const collection = {
  page: pageParameter("page"),
  search: textParameter("search", 128),
  size: pageSizeParameter("size", [10, 20, 50, 100], 20),
  sort: enumParameter("sort", ["name", "granted_at"], "granted_at"),
  type: optionalEnumParameter("type", ["user", "service_account"]),
};

describe("prefixUrlStateSchema", () => {
  const access = prefixUrlStateSchema("access", collection);
  const serviceAccounts = prefixUrlStateSchema("sa", collection);

  // Verifies: WEB-DATA-05
  it("prefixes every parameter name and keeps the schema unchanged", () => {
    expect(Object.values(access).map(({ name }) => name)).toEqual([
      "access-page",
      "access-search",
      "access-size",
      "access-sort",
      "access-type",
    ]);
    expect(collection.page.name).toBe("page");
    expect(access.page.defaultValue).toBe(1);
  });

  // Verifies: WEB-DATA-05
  it("reads only the collection's own prefixed parameters", () => {
    const params = new URLSearchParams(
      "access-page=3&sa-page=2&page=5&access-type=user&type=service_account",
    );

    expect(readUrlState(access, params)).toEqual({
      page: 3,
      search: "",
      size: 20,
      sort: "granted_at",
      type: "user",
    });
    expect(readUrlState(serviceAccounts, params).page).toBe(2);
  });

  // Verifies: WEB-DATA-05.03
  it("changes one collection without changing another", () => {
    const params = new URLSearchParams("sa-page=2&access-page=3");
    const state = readUrlState(access, params);

    const next = writeUrlState(access, params, {
      ...state,
      page: 1,
      sort: "name",
    });

    expect(next.toString()).toBe("sa-page=2&access-sort=name");
  });
});

describe("readUrlState", () => {
  // Verifies: WEB-DATA-05
  it("reads the defaults from an empty URL", () => {
    expect(readUrlState(collection, new URLSearchParams())).toEqual({
      page: 1,
      search: "",
      size: 20,
      sort: "granted_at",
      type: undefined,
    });
  });

  // Verifies: WEB-DATA-05
  it("falls back for each invalid value independently", () => {
    const params = new URLSearchParams(
      `page=2&size=7&sort=role&type=user&search=${"x".repeat(3000)}`,
    );

    expect(readUrlState(collection, params)).toEqual({
      page: 2,
      search: "",
      size: 20,
      sort: "granted_at",
      type: "user",
    });
  });
});

describe("writeUrlState", () => {
  // Verifies: WEB-DATA-05
  it("omits every value that equals its default", () => {
    const params = new URLSearchParams(
      "page=1&size=20&sort=granted_at&search=",
    );

    expect(
      writeUrlState(collection, params, {
        page: 1,
        search: "",
        size: 20,
        sort: "granted_at",
        type: undefined,
      }).toString(),
    ).toBe("");
  });

  // Verifies: WEB-DATA-05
  it("writes non-default values and keeps foreign parameters", () => {
    const params = new URLSearchParams("tab=user-access&sa-page=4&page=9");

    const next = writeUrlState(collection, params, {
      page: 2,
      search: "dana",
      size: 50,
      sort: "name",
      type: "service_account",
    });

    expect(next.get("tab")).toBe("user-access");
    expect(next.get("sa-page")).toBe("4");
    expect(readUrlState(collection, next)).toEqual({
      page: 2,
      search: "dana",
      size: 50,
      sort: "name",
      type: "service_account",
    });
  });

  it("does not change the previous parameters", () => {
    const params = new URLSearchParams("page=3");

    writeUrlState(collection, params, {
      page: 1,
      search: "",
      size: 20,
      sort: "granted_at",
      type: undefined,
    });

    expect(params.toString()).toBe("page=3");
  });

  // Verifies: WEB-DATA-05
  it("keeps every written request URL shorter than 2 KiB", () => {
    const next = writeUrlState(collection, new URLSearchParams(), {
      page: urlStateMaxPage,
      search: "%".repeat(128),
      size: 100,
      sort: "name",
      type: "service_account",
    });

    expect(`/api/access?${next.toString()}`.length).toBeLessThan(2048);
  });
});

describe("hasInvalidUrlState", () => {
  // Verifies: WEB-DATA-05
  it.each([
    ["no parameters", "", false],
    ["valid values", "page=2&size=50&sort=name&type=user", false],
    ["foreign parameters", "tab=details&other=1", false],
    ["an unknown value", "sort=role", true],
    ["a malformed page", "page=two", true],
    ["an unlisted page size", "size=7", true],
    ["a default value", "page=1", true],
    ["an empty search", "search=", true],
    ["an over-long search", `search=${"a".repeat(129)}`, true],
  ])("reports %s", (_label, query, expected) => {
    expect(hasInvalidUrlState(collection, new URLSearchParams(query))).toBe(
      expected,
    );
  });
});

describe("urlStateNavigateOptions", () => {
  const cases: [UrlStateChangeReason, boolean][] = [
    ["filter", true],
    ["page-correction", true],
    ["tab", false],
    ["sort", false],
    ["page", false],
    ["page-size", false],
  ];

  // Verifies: WEB-DATA-05
  it.each(cases)("a %s change replaces history: %s", (reason, replace) => {
    expect(urlStateNavigateOptions(reason)).toEqual({ replace });
  });
});

describe("lastUrlStatePage", () => {
  it.each([
    [0, 20, 1],
    [-5, 20, 1],
    [20, 0, 1],
    [20, 20, 1],
    [21, 20, 2],
    [45, 10, 5],
    [Number.MAX_SAFE_INTEGER, 10, urlStateMaxPage],
  ])("is the last page of %s rows at %s per page", (total, size, expected) => {
    expect(lastUrlStatePage(total, size)).toBe(expected);
  });
});
