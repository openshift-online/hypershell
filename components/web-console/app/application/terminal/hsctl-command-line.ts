/*
 * Command-line parsing for the browser hsctl terminal (WEB-TERM-04).
 *
 * The terminal runs no shell. A line is split into words the way a POSIX shell
 * splits words (single quotes, double quotes, and backslash escapes), and any
 * construct that would make a shell do more than pass words to one program is
 * refused instead of being passed through as text. The one exception is a
 * single here-document operator (WEB-TERM-15), whose body the terminal gives
 * to the command as standard input.
 */

/**
 * Top-level `hsctl` commands, as registered by `components/cli/cmd/hsctl`
 * (generated: completion, config, create, delete, get, list, login, logout,
 * update, version, whoami; hand-written: apply, revoke, secret-source, tui;
 * and cobra's built-in help).
 */
export const hsctlTopLevelCommands = [
  "apply",
  "completion",
  "config",
  "create",
  "delete",
  "get",
  "help",
  "list",
  "login",
  "logout",
  "revoke",
  "secret-source",
  "tui",
  "update",
  "version",
  "whoami",
] as const;

export type HsctlTopLevelCommand = (typeof hsctlTopLevelCommands)[number];

const topLevelCommandSet: ReadonlySet<string> = new Set(hsctlTopLevelCommands);

export function isHsctlTopLevelCommand(
  word: string,
): word is HsctlTopLevelCommand {
  return topLevelCommandSet.has(word);
}

/** The here-document operator of a command line (WEB-TERM-15). */
export interface HereDocumentOperator {
  /** The word that ends the here-document body. */
  readonly delimiter: string;
  /**
   * False for `<<DELIM`: a POSIX shell expands `$`, backticks, and
   * backslashes in that body, so the terminal refuses a body that holds them.
   */
  readonly quoted: boolean;
}

export type CommandLineWords =
  | {
      readonly kind: "words";
      readonly words: readonly string[];
      /** Null when the line opens no here-document. */
      readonly hereDocument: HereDocumentOperator | null;
    }
  /** An unquoted pipe, redirection, `;`, `&`, `$(`, or backtick. */
  | { readonly kind: "shell-operator" }
  /** An unterminated quote or a trailing backslash. */
  | { readonly kind: "incomplete" }
  /**
   * `<<-`, `<<<`, a second here-document, or a delimiter word that matches
   * none of the supported forms (WEB-TERM-15).
   */
  | { readonly kind: "unsupported-here-document" };

const unquotedOperators: ReadonlySet<string> = new Set([
  "|",
  "<",
  ">",
  ";",
  "&",
  "`",
]);

// Inside double quotes a backslash escapes only these characters (POSIX).
const doubleQuoteEscapable: ReadonlySet<string> = new Set([
  "$",
  "`",
  '"',
  "\\",
  "\n",
]);

const whitespace: ReadonlySet<string> = new Set([" ", "\t", "\n", "\r"]);

const unquotedDelimiter = /^[A-Za-z0-9_]$/u;

// A double-quoted delimiter must not hold characters a shell treats specially
// inside double quotes, so its body is literal as with a single-quoted one.
const doubleQuotedDelimiterForbidden: ReadonlySet<string> = new Set([
  "$",
  "`",
  "\\",
]);

/**
 * Reads the delimiter word of a here-document operator whose `<<` ends just
 * before `start`. Returns the operator and the index of the last character
 * of the delimiter word, or null when the word matches none of the forms of
 * WEB-TERM-15.
 */
function readHereDocumentDelimiter(
  characters: readonly string[],
  start: number,
): { end: number; operator: HereDocumentOperator } | null {
  let index = start;
  while (characters[index] === " " || characters[index] === "\t") {
    index += 1;
  }
  const opening = characters[index];
  let delimiter = "";
  let quoted = false;
  if (opening === "'" || opening === '"') {
    quoted = true;
    index += 1;
    while (index < characters.length && characters[index] !== opening) {
      const character = characters[index] ?? "";
      if (opening === '"' && doubleQuotedDelimiterForbidden.has(character)) {
        return null;
      }
      delimiter += character;
      index += 1;
    }
    if (index >= characters.length) {
      return null;
    }
  } else {
    while (unquotedDelimiter.test(characters[index] ?? "")) {
      delimiter += characters[index] ?? "";
      index += 1;
    }
    index -= 1;
  }
  const after = characters[index + 1];
  if (
    delimiter.length === 0 ||
    (after !== undefined && !whitespace.has(after))
  ) {
    return null;
  }
  return { end: index, operator: { delimiter, quoted } };
}

/**
 * Splits one input line into words. Command substitution (`$(` and backtick)
 * is refused inside double quotes too, because a POSIX shell expands it there;
 * passing it through as text would silently differ from what the user typed in
 * a shell.
 */
export function splitCommandLine(line: string): CommandLineWords {
  const words: string[] = [];
  let hereDocument: HereDocumentOperator | null = null;
  let current: string | null = null;
  let quote: "double" | "none" | "single" = "none";
  const characters = Array.from(line);

  for (let index = 0; index < characters.length; index += 1) {
    const character = characters[index] ?? "";
    const next = characters[index + 1];

    if (quote === "single") {
      if (character === "'") {
        quote = "none";
      } else {
        current = `${current ?? ""}${character}`;
      }
      continue;
    }

    if (quote === "double") {
      if (character === '"') {
        quote = "none";
      } else if (character === "`" || (character === "$" && next === "(")) {
        return { kind: "shell-operator" };
      } else if (
        character === "\\" &&
        next !== undefined &&
        doubleQuoteEscapable.has(next)
      ) {
        current = `${current ?? ""}${next === "\n" ? "" : next}`;
        index += 1;
      } else {
        current = `${current ?? ""}${character}`;
      }
      continue;
    }

    if (whitespace.has(character)) {
      if (current !== null) {
        words.push(current);
        current = null;
      }
    } else if (character === "'") {
      quote = "single";
      current ??= "";
    } else if (character === '"') {
      quote = "double";
      current ??= "";
    } else if (character === "\\") {
      if (next === undefined) {
        return { kind: "incomplete" };
      }
      current = `${current ?? ""}${next === "\n" ? "" : next}`;
      index += 1;
    } else if (character === "<" && next === "<") {
      const third = characters[index + 2];
      if (hereDocument !== null || third === "<" || third === "-") {
        return { kind: "unsupported-here-document" };
      }
      const read = readHereDocumentDelimiter(characters, index + 2);
      if (read === null) {
        return { kind: "unsupported-here-document" };
      }
      if (current !== null) {
        words.push(current);
        current = null;
      }
      hereDocument = read.operator;
      index = read.end;
    } else if (
      unquotedOperators.has(character) ||
      (character === "$" && next === "(")
    ) {
      return { kind: "shell-operator" };
    } else {
      current = `${current ?? ""}${character}`;
    }
  }

  if (quote !== "none") {
    return { kind: "incomplete" };
  }
  if (current !== null) {
    words.push(current);
  }
  return { hereDocument, kind: "words", words };
}

export type CommandLineAnalysis =
  | { readonly kind: "empty" }
  | { readonly kind: "clear" }
  | { readonly kind: "shell-operator" }
  | { readonly kind: "incomplete" }
  | { readonly kind: "unsupported-here-document" }
  | { readonly kind: "not-hsctl"; readonly program: string }
  /** `argv` excludes the program name, as the runtime bridge expects. */
  | {
      readonly kind: "run";
      readonly argv: readonly string[];
      /** The here-document whose body becomes standard input, if any. */
      readonly hereDocument: HereDocumentOperator | null;
    };

/**
 * Decides what one input line asks for: nothing, clearing the log, a refusal,
 * or an `hsctl` invocation. A leading `hsctl` word is optional.
 */
export function analyzeCommandLine(line: string): CommandLineAnalysis {
  const split = splitCommandLine(line);
  if (split.kind !== "words") {
    return split;
  }
  const { hereDocument } = split;
  const [first, ...rest] = split.words;
  if (first === undefined) {
    // A lone here-document runs `hsctl` with no arguments, which the browser
    // module refuses because it reads no standard input (CLI-WASM-04).
    return hereDocument === null
      ? { kind: "empty" }
      : { argv: [], hereDocument, kind: "run" };
  }
  if (first === "clear" && rest.length === 0 && hereDocument === null) {
    return { kind: "clear" };
  }
  if (first === "hsctl") {
    return { argv: rest, hereDocument, kind: "run" };
  }
  if (isHsctlTopLevelCommand(first)) {
    return { argv: split.words, hereDocument, kind: "run" };
  }
  return { kind: "not-hsctl", program: first };
}
