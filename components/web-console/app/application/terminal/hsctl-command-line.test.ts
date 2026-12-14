import { describe, expect, it } from "vitest";

import {
  analyzeCommandLine,
  hsctlTopLevelCommands,
  splitCommandLine,
} from "./hsctl-command-line";

describe("splitCommandLine", () => {
  // Verifies: WEB-TERM-04
  it("splits words with single quotes, double quotes, and backslash escapes", () => {
    expect(
      splitCommandLine(
        `list gateways --search "name like 'prod%'" a\\ b 'it''s' "x\\"y" ""`,
      ),
    ).toEqual({
      hereDocument: null,
      kind: "words",
      words: [
        "list",
        "gateways",
        "--search",
        "name like 'prod%'",
        "a b",
        "its",
        'x"y',
        "",
      ],
    });
  });

  // Verifies: WEB-TERM-04
  it("keeps backslashes inside single quotes and before ordinary characters in double quotes", () => {
    expect(splitCommandLine(`'a\\b' "c\\d" "\\$" \\|`)).toEqual({
      hereDocument: null,
      kind: "words",
      words: ["a\\b", "c\\d", "$", "|"],
    });
  });

  // Verifies: WEB-TERM-04
  it("collapses whitespace and returns no words for a blank line", () => {
    expect(splitCommandLine("  \t ")).toEqual({
      hereDocument: null,
      hereDocument: null,
      kind: "words",
      words: [],
    });
    expect(splitCommandLine(" get   gateway\tg1 ")).toEqual({
      hereDocument: null,
      kind: "words",
      words: ["get", "gateway", "g1"],
    });
  });

  // Verifies: WEB-TERM-04.02
  it.each([
    "hsctl list gateways | grep prod",
    "list gateways > out.txt",
    "list gateways < in.txt",
    "list gateways; rm -rf /",
    "list gateways &",
    "get gateway $(whoami)",
    "get gateway `whoami`",
    'get gateway "$(whoami)"',
    'get gateway "`whoami`"',
  ])("refuses unquoted shell operators in %s", (line) => {
    expect(splitCommandLine(line)).toEqual({ kind: "shell-operator" });
  });

  // Verifies: WEB-TERM-04
  it("treats quoted or escaped operators as text", () => {
    expect(splitCommandLine(`get gateway '|;&<>' "a|b" \\; '$(x)'`)).toEqual({
      hereDocument: null,
      kind: "words",
      words: ["get", "gateway", "|;&<>", "a|b", ";", "$(x)"],
    });
  });

  // Verifies: WEB-TERM-04
  it("reports an unterminated quote or trailing backslash as incomplete", () => {
    expect(splitCommandLine(`get 'gateway`)).toEqual({ kind: "incomplete" });
    expect(splitCommandLine(`get "gateway`)).toEqual({ kind: "incomplete" });
    expect(splitCommandLine(`get gateway\\`)).toEqual({ kind: "incomplete" });
  });
});

describe("analyzeCommandLine", () => {
  // Verifies: WEB-TERM-04.01
  it("drops an optional leading hsctl word", () => {
    expect(analyzeCommandLine("hsctl list gateways")).toEqual({
      argv: ["list", "gateways"],
      hereDocument: null,
      kind: "run",
    });
    expect(analyzeCommandLine("list gateways")).toEqual({
      argv: ["list", "gateways"],
      hereDocument: null,
      kind: "run",
    });
    expect(analyzeCommandLine("hsctl")).toEqual({
      argv: [],
      hereDocument: null,
      hereDocument: null,
      kind: "run",
    });
    expect(analyzeCommandLine("hsctl --help")).toEqual({
      argv: ["--help"],
      hereDocument: null,
      kind: "run",
    });
  });

  // Verifies: WEB-TERM-04
  it("accepts every top-level hsctl command without the hsctl word", () => {
    for (const command of hsctlTopLevelCommands) {
      expect(analyzeCommandLine(command)).toEqual({
        argv: [command],
        hereDocument: null,
        kind: "run",
      });
    }
  });

  // Verifies: WEB-TERM-04
  it("names other programs, which must run in a local terminal", () => {
    expect(analyzeCommandLine("kubectl get pods")).toEqual({
      kind: "not-hsctl",
      program: "kubectl",
    });
    expect(analyzeCommandLine("openshell gateway add x")).toEqual({
      kind: "not-hsctl",
      program: "openshell",
    });
  });

  // Verifies: WEB-TERM-04
  it("recognizes clear, empty lines, refusals, and incomplete lines", () => {
    expect(analyzeCommandLine("clear")).toEqual({ kind: "clear" });
    expect(analyzeCommandLine("clear now")).toEqual({
      kind: "not-hsctl",
      program: "clear",
    });
    expect(analyzeCommandLine("   ")).toEqual({ kind: "empty" });
    expect(analyzeCommandLine("kubectl get pods | wc")).toEqual({
      kind: "shell-operator",
    });
    expect(analyzeCommandLine("get 'x")).toEqual({ kind: "incomplete" });
  });
});

describe("here-document operators", () => {
  // Verifies: WEB-TERM-15
  it.each([
    ["apply -f - <<'EOF'", "EOF", true],
    ["apply -f - << 'END OF'", "END OF", true],
    ['apply -f - <<"EOF"', "EOF", true],
    ["apply -f - <<EOF", "EOF", false],
    ["apply -f - <<\tmy_doc1", "my_doc1", false],
    ["apply <<'EOF' -f -", "EOF", true],
  ])("opens a here-document in %s", (line, delimiter, quoted) => {
    expect(analyzeCommandLine(line)).toEqual({
      argv: ["apply", "-f", "-"],
      hereDocument: { delimiter, quoted },
      kind: "run",
    });
  });

  // Verifies: WEB-TERM-15
  it("drops the leading hsctl word and passes no operator words", () => {
    expect(analyzeCommandLine("hsctl apply -f - <<'EOF'")).toEqual({
      argv: ["apply", "-f", "-"],
      hereDocument: { delimiter: "EOF", quoted: true },
      kind: "run",
    });
  });

  // Verifies: WEB-TERM-15
  it("treats a quoted << as text", () => {
    expect(analyzeCommandLine("get gateway '<<EOF'")).toEqual({
      argv: ["get", "gateway", "<<EOF"],
      hereDocument: null,
      kind: "run",
    });
  });

  // Verifies: WEB-TERM-15.04
  it.each([
    "hsctl apply -f - <<-EOF",
    "hsctl apply -f - <<A <<B",
    "hsctl apply -f - <<<x",
    "apply -f - <<''",
    "apply -f - <<",
    'apply -f - <<"$X"',
    'apply -f - <<"a\\b"',
    "apply -f - <<E-OF",
    "apply -f - <<'EOF'x",
  ])("refuses the unsupported form %s", (line) => {
    expect(analyzeCommandLine(line)).toEqual({
      kind: "unsupported-here-document",
    });
  });

  // Verifies: WEB-TERM-04.02
  it("keeps a single < and other operators refused", () => {
    expect(analyzeCommandLine("apply -f - < in.yaml")).toEqual({
      kind: "shell-operator",
    });
    expect(analyzeCommandLine("apply -f - <<'EOF' | cat")).toEqual({
      kind: "shell-operator",
    });
  });

  // Verifies: WEB-TERM-04
  it("does not treat clear with a here-document as the clear command", () => {
    expect(analyzeCommandLine("clear <<'EOF'")).toEqual({
      kind: "not-hsctl",
      program: "clear",
    });
  });
});
