import { describe, expect, it } from "vitest";

import {
  hereDocumentBody,
  hereDocumentBodyByteLimit,
  needsQuotedDelimiter,
  planPaste,
  splitFirstLogicalLine,
  utf8ByteLength,
} from "./here-document";

describe("hereDocumentBody", () => {
  // Verifies: WEB-TERM-15
  it("ends each line with a line feed and removes a carriage return before it", () => {
    expect(hereDocumentBody(["a: 1\r", "b: 2"])).toBe("a: 1\nb: 2\n");
    expect(hereDocumentBody([])).toBe("");
  });

  // Verifies: WEB-TERM-15
  it("counts UTF-8 bytes", () => {
    expect(utf8ByteLength("é")).toBe(2);
    expect(hereDocumentBodyByteLimit).toBe(256 * 1024);
  });
});

describe("needsQuotedDelimiter", () => {
  // Verifies: WEB-TERM-15.03
  it("refuses $, backticks, and backslashes only in an unquoted body", () => {
    const unquoted = { delimiter: "EOF", quoted: false };
    const quoted = { delimiter: "EOF", quoted: true };
    for (const line of ["name: $NAME", "x: `id`", "path: a\\b"]) {
      expect(needsQuotedDelimiter(unquoted, [line])).toBe(true);
      expect(needsQuotedDelimiter(quoted, [line])).toBe(false);
    }
    expect(needsQuotedDelimiter(unquoted, ["name: app"])).toBe(false);
  });
});

describe("splitFirstLogicalLine", () => {
  // Verifies: WEB-TERM-04
  it("joins backslash continuations outside single quotes", () => {
    expect(splitFirstLogicalLine("apply \\\n-f - <<'EOF'\nbody")).toEqual({
      first: "apply -f - <<'EOF'",
      rest: "body",
    });
    expect(splitFirstLogicalLine("echo 'a\\\nb'")).toEqual({
      first: "echo 'a\\",
      rest: "b'",
    });
    expect(splitFirstLogicalLine("version")).toEqual({
      first: "version",
      rest: null,
    });
  });
});

describe("planPaste", () => {
  // Verifies: WEB-TERM-15.01
  it("turns the lines after a here-document line into body lines and puts the delimiter in the input", () => {
    expect(
      planPaste(
        "",
        0,
        0,
        "apply -f - <<'EOF'\r\nkind: Repository\r\nEOF\r\n",
        null,
      ),
    ).toEqual({
      bodyLines: ["kind: Repository"],
      commandLine: "apply -f - <<'EOF'",
      input: "EOF",
      kind: "body",
    });
  });

  // Verifies: WEB-TERM-15
  it("inserts the paste at the cursor before reading the first line", () => {
    expect(planPaste("hsctl ", 6, 6, "apply -f - <<'EOF'\nx: 1", null)).toEqual(
      {
        bodyLines: ["x: 1"],
        commandLine: "hsctl apply -f - <<'EOF'",
        input: "",
        kind: "body",
      },
    );
  });

  // Verifies: WEB-TERM-15
  it("adds pasted lines to the here-document being collected", () => {
    expect(
      planPaste("", 0, 0, "a: 1\nb: 2\nEND\n", {
        bodyBytes: 0,
        delimiter: "END",
      }),
    ).toEqual({
      bodyLines: ["a: 1", "b: 2"],
      commandLine: null,
      input: "END",
      kind: "body",
    });
  });

  // Verifies: WEB-TERM-15.08
  it("refuses a paste with a command after the delimiter line", () => {
    expect(
      planPaste("", 0, 0, "apply -f - <<'EOF'\nx\nEOF\nlist gateways", null),
    ).toEqual({ kind: "refused", reason: "multiple-commands" });
    expect(
      planPaste("", 0, 0, "x\nEOF\nversion\n", {
        bodyBytes: 0,
        delimiter: "EOF",
      }),
    ).toEqual({ kind: "refused", reason: "multiple-commands" });
  });

  // Verifies: WEB-TERM-15.08
  it("treats a line of only blanks after the delimiter line as empty", () => {
    expect(
      planPaste("", 0, 0, "apply -f - <<'EOF'\nx\nEOF\n  \t\n", null),
    ).toEqual({
      bodyLines: ["x"],
      commandLine: "apply -f - <<'EOF'",
      input: "EOF",
      kind: "body",
    });
  });

  // Verifies: WEB-TERM-15.09
  it("refuses a paste whose later line opens a here-document", () => {
    expect(
      planPaste("", 0, 0, "list gateways\napply -f - <<'EOF'\nx\nEOF", null),
    ).toEqual({ kind: "refused", reason: "multiple-commands" });
  });

  // Verifies: WEB-TERM-15.05
  it("reports a body larger than the limit", () => {
    const big = "x".repeat(hereDocumentBodyByteLimit);
    expect(planPaste("", 0, 0, `apply -f - <<'EOF'\n${big}`, null)).toEqual({
      commandLine: "apply -f - <<'EOF'",
      kind: "too-large",
    });
    expect(
      planPaste("", 0, 0, "ab\n", {
        bodyBytes: hereDocumentBodyByteLimit - 2,
        delimiter: "EOF",
      }),
    ).toEqual({ commandLine: null, kind: "too-large" });
  });

  // Verifies: WEB-TERM-04.03
  it("joins a multi-line command without a here-document into one line", () => {
    expect(
      planPaste("", 0, 0, "create gateway \\\n  --name docs-gw\n", null),
    ).toMatchObject({ kind: "line" });
  });
});
