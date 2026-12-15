import { describe, expect, it } from "vitest";

import { analyzeCommandLine } from "./hsctl-command-line";
import {
  deleteToLineEnd,
  deleteToLineStart,
  deleteWordBefore,
  initialCommandRecall,
  insertAtSelection,
  pastedTextAsOneLine,
  recallCommand,
} from "./line-editing";

describe("line editing", () => {
  // Verifies: WEB-TERM-05
  it("deletes to the start or end of the line from the cursor", () => {
    expect(deleteToLineStart({ cursor: 5, value: "list gateways" })).toEqual({
      cursor: 0,
      value: "gateways",
    });
    expect(deleteToLineEnd({ cursor: 4, value: "list gateways" })).toEqual({
      cursor: 4,
      value: "list",
    });
    expect(deleteToLineEnd({ cursor: 99, value: "ab" })).toEqual({
      cursor: 2,
      value: "ab",
    });
  });

  // Verifies: WEB-TERM-05
  it("deletes the word before the cursor with trailing whitespace", () => {
    expect(deleteWordBefore({ cursor: 14, value: "list gateways " })).toEqual({
      cursor: 5,
      value: "list ",
    });
    expect(deleteWordBefore({ cursor: 4, value: "list gateways" })).toEqual({
      cursor: 0,
      value: " gateways",
    });
    expect(deleteWordBefore({ cursor: 0, value: "x" })).toEqual({
      cursor: 0,
      value: "x",
    });
  });

  // Verifies: WEB-TERM-05
  it("recalls earlier and later commands and restores the draft", () => {
    const commands = ["one", "two"];
    const up1 = recallCommand(commands, initialCommandRecall, "draft", "older");
    expect(up1?.value).toBe("two");
    if (up1 === null) {
      return;
    }
    const up2 = recallCommand(commands, up1.state, "two", "older");
    expect(up2?.value).toBe("one");
    if (up2 === null) {
      return;
    }
    expect(recallCommand(commands, up2.state, "one", "older")).toBeNull();
    const down1 = recallCommand(commands, up2.state, "one", "newer");
    expect(down1?.value).toBe("two");
    if (down1 === null) {
      return;
    }
    expect(recallCommand(commands, down1.state, "two", "newer")).toEqual({
      state: initialCommandRecall,
      value: "draft",
    });
    expect(
      recallCommand(commands, initialCommandRecall, "x", "newer"),
    ).toBeNull();
    expect(recallCommand([], initialCommandRecall, "x", "older")).toBeNull();
  });

  // Verifies: WEB-TERM-04.03
  it("joins a pasted multi-line command into one line with the same words", () => {
    const pasted =
      "hsctl create gateway \\\n  --name 'docs-gw' \\\r\n  --placement-selector network/public\n";
    const line = pastedTextAsOneLine(pasted);
    expect(line).not.toMatch(/[\r\n]/u);
    expect(analyzeCommandLine(line)).toEqual({
      argv: [
        "create",
        "gateway",
        "--name",
        "docs-gw",
        "--placement-selector",
        "network/public",
      ],
      hereDocument: null,
      kind: "run",
    });
  });

  // Verifies: WEB-TERM-04
  it("keeps quotes and escapes when it joins pasted lines", () => {
    // A continuation inside double quotes joins the line, as in a shell.
    expect(pastedTextAsOneLine('get gateway "a\\\nb"')).toBe(
      'get gateway "ab"',
    );
    // An escaped backslash before a line break does not continue the line.
    expect(pastedTextAsOneLine("get gateway a\\\\\nb")).toBe(
      "get gateway a\\\\ b",
    );
    // A backslash inside single quotes is literal; the line break is a space.
    expect(pastedTextAsOneLine("get gateway 'a\\\nb'")).toBe(
      "get gateway 'a\\ b'",
    );
    // An escaped quote does not open a quote.
    expect(pastedTextAsOneLine("get gateway \\'a \\\n b")).toBe(
      "get gateway \\'a  b",
    );
    expect(pastedTextAsOneLine("list gateways\r\n\r\n")).toBe("list gateways");
    // A paste that ends in a continuation leaves no trailing backslash.
    expect(pastedTextAsOneLine("create gateway \\\n  --name x \\\n")).toBe(
      "create gateway   --name x ",
    );
  });

  // Verifies: WEB-TERM-04
  it("inserts pasted text over the selection", () => {
    expect(insertAtSelection("list x", 5, 6, "gateways")).toEqual({
      cursor: 13,
      value: "list gateways",
    });
    expect(insertAtSelection("", 0, 0, "version")).toEqual({
      cursor: 7,
      value: "version",
    });
  });
});
