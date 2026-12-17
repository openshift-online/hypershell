/*
 * Here-document input for the browser hsctl terminal (WEB-TERM-15).
 *
 * Pure rules for the body that a command with a here-document gives to the
 * runtime as standard input, and for a paste that holds such a command. The
 * terminal store applies them; nothing here touches React or the runtime.
 */

import {
  analyzeCommandLine,
  type HereDocumentOperator,
} from "./hsctl-command-line";
import { insertAtSelection, pastedTextAsOneLine } from "./line-editing";

/** A here-document body holds at most this many UTF-8 bytes (WEB-TERM-15). */
export const hereDocumentBodyByteLimit = 256 * 1024;

/**
 * The recall list keeps at most this many UTF-8 bytes of here-document
 * bodies in total; older entries drop first (WEB-TERM-07).
 */
export const recalledHereDocumentByteLimit = 4 * 1024 * 1024;

const encoder = new TextEncoder();

/** UTF-8 byte length of a text. */
export function utf8ByteLength(text: string): number {
  return encoder.encode(text).length;
}

/** Bytes one body line adds to the body: the line and its line feed. */
export function bodyLineByteLength(line: string): number {
  return utf8ByteLength(line) + 1;
}

/** Removes a carriage return that came before a line feed. */
function withoutCarriageReturn(line: string): string {
  return line.endsWith("\r") ? line.slice(0, -1) : line;
}

/**
 * The standard input of a completed here-document: each body line followed
 * by a line feed, with no carriage return before it (WEB-TERM-15).
 */
export function hereDocumentBody(bodyLines: readonly string[]): string {
  return bodyLines.map((line) => `${withoutCarriageReturn(line)}\n`).join("");
}

// A POSIX shell expands these characters in the body of `<<DELIM`, and the
// terminal does not, so such a body is refused instead of sent as written.
const expansionCharacters = /[$`\\]/u;

/** True when an unquoted here-document body would differ from a shell's. */
export function needsQuotedDelimiter(
  operator: HereDocumentOperator,
  bodyLines: readonly string[],
): boolean {
  return (
    !operator.quoted && bodyLines.some((line) => expansionCharacters.test(line))
  );
}

/**
 * The first line of pasted text, with backslash continuations joined as in a
 * shell (WEB-TERM-04), and the text after its line break. Quotes are tracked
 * so that a backslash inside single quotes stays literal.
 */
export function splitFirstLogicalLine(text: string): {
  readonly first: string;
  readonly rest: string | null;
} {
  const characters = Array.from(text);
  let line = "";
  let quote: "double" | "none" | "single" = "none";
  for (let index = 0; index < characters.length; index += 1) {
    const character = characters[index] ?? "";
    const next = characters[index + 1];
    if (character === "\n") {
      return { first: line, rest: characters.slice(index + 1).join("") };
    }
    if (quote === "single") {
      if (character === "'") {
        quote = "none";
      }
      line += character;
    } else if (character === "\\" && next === "\n") {
      index += 1;
    } else if (character === "\\" && next !== undefined) {
      line += character + next;
      index += 1;
    } else {
      if (character === "'" && quote === "none") {
        quote = "single";
      } else if (character === '"') {
        quote = quote === "double" ? "none" : "double";
      }
      line += character;
    }
  }
  return { first: line, rest: null };
}

/** True when a pasted command line opens a here-document that can run. */
function opensHereDocument(line: string): HereDocumentOperator | null {
  const analysis = analyzeCommandLine(line);
  return analysis.kind === "run" ? analysis.hereDocument : null;
}

/** The here-document a paste lands in, when one is being collected. */
export interface PasteCollection {
  readonly bodyBytes: number;
  readonly delimiter: string;
}

export type PastePlan =
  /** The input takes one line; no here-document state changes. */
  | { readonly kind: "line"; readonly cursor: number; readonly value: string }
  /**
   * Body lines for the here-document being collected, or for the one that
   * `commandLine` opens. `input` is the delimiter line when the paste held
   * it, otherwise empty.
   */
  | {
      readonly kind: "body";
      readonly bodyLines: readonly string[];
      /** The command line that opens the here-document, at the `$` prompt. */
      readonly commandLine: string | null;
      readonly input: string;
    }
  /** The paste is refused; the input and the pending block stay as they were. */
  | { readonly kind: "refused"; readonly reason: "multiple-commands" }
  /** The body would be larger than the limit; the here-document is discarded. */
  | {
      readonly kind: "too-large";
      /** The command line of the discarded here-document. */
      readonly commandLine: string | null;
    };

function trailingLineBreaksRemoved(text: string): string {
  return text.replace(/\n+$/u, "");
}

/**
 * Splits pasted body text at the delimiter line. A non-empty line after the
 * delimiter line is a second command, which a paste must not hold.
 */
function bodyFromPaste(
  text: string,
  delimiter: string,
  bodyBytes: number,
): PastePlan | { kind: "split"; bodyLines: string[]; input: string } {
  const lines = trailingLineBreaksRemoved(text).split("\n");
  const end = lines.indexOf(delimiter);
  const bodyLines = end === -1 ? lines : lines.slice(0, end);
  if (end !== -1 && lines.slice(end + 1).some((line) => line.trim() !== "")) {
    return { kind: "refused", reason: "multiple-commands" };
  }
  let bytes = bodyBytes;
  for (const line of bodyLines) {
    bytes += bodyLineByteLength(line);
  }
  if (bytes > hereDocumentBodyByteLimit) {
    return { commandLine: null, kind: "too-large" };
  }
  return { bodyLines, input: end === -1 ? "" : delimiter, kind: "split" };
}

/**
 * Plans a paste of text that holds a line break (WEB-TERM-04, WEB-TERM-15).
 * The paste is inserted at the cursor. At the continuation prompt each pasted
 * line is a body line. At the `$` prompt, a first line that opens a
 * here-document makes the following lines body lines; otherwise the text
 * becomes one line, unless a later line opens a here-document, which would be
 * a second command. A paste never runs a command.
 */
export function planPaste(
  value: string,
  selectionStart: number,
  selectionEnd: number,
  pasted: string,
  collecting: PasteCollection | null,
): PastePlan {
  const text = pasted.replace(/\r\n?/gu, "\n");
  const inserted = insertAtSelection(value, selectionStart, selectionEnd, text);
  const combined = inserted.value;
  if (collecting !== null) {
    const split = bodyFromPaste(
      combined,
      collecting.delimiter,
      collecting.bodyBytes,
    );
    if (split.kind !== "split") {
      return split;
    }
    return {
      bodyLines: split.bodyLines,
      commandLine: null,
      input: split.input,
      kind: "body",
    };
  }
  const trimmed = trailingLineBreaksRemoved(combined);
  const { first, rest } = splitFirstLogicalLine(trimmed);
  const operator = rest === null ? null : opensHereDocument(first);
  if (rest !== null && operator !== null) {
    const split = bodyFromPaste(rest, operator.delimiter, 0);
    if (split.kind === "too-large") {
      return { commandLine: first, kind: "too-large" };
    }
    if (split.kind !== "split") {
      return split;
    }
    return {
      bodyLines: split.bodyLines,
      commandLine: first,
      input: split.input,
      kind: "body",
    };
  }
  // Joining the lines would make a later here-document part of the first
  // command, so a paste of more than one command is refused.
  let remaining = rest;
  while (remaining !== null) {
    const next = splitFirstLogicalLine(remaining);
    if (opensHereDocument(next.first) !== null) {
      return { kind: "refused", reason: "multiple-commands" };
    }
    remaining = next.rest;
  }
  const line = pastedTextAsOneLine(text);
  return {
    kind: "line",
    ...insertAtSelection(value, selectionStart, selectionEnd, line),
  };
}
