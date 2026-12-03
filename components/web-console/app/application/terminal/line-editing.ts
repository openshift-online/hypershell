/*
 * Pure line-editing operations for the terminal prompt (WEB-TERM-05). Each
 * takes the input value and cursor position and returns the edited value and
 * the new cursor position.
 */

export interface LineEditState {
  readonly cursor: number;
  readonly value: string;
}

function clampCursor(value: string, cursor: number): number {
  return Math.min(value.length, Math.max(0, cursor));
}

/** Ctrl+U: delete from the cursor to the start of the line. */
export function deleteToLineStart({ cursor, value }: LineEditState) {
  const at = clampCursor(value, cursor);
  return { cursor: 0, value: value.slice(at) };
}

/** Ctrl+K: delete from the cursor to the end of the line. */
export function deleteToLineEnd({ cursor, value }: LineEditState) {
  const at = clampCursor(value, cursor);
  return { cursor: at, value: value.slice(0, at) };
}

/**
 * Ctrl+W, Alt+Backspace, Ctrl+Backspace: delete the word before the cursor,
 * with any whitespace between it and the cursor.
 */
export function deleteWordBefore({ cursor, value }: LineEditState) {
  const at = clampCursor(value, cursor);
  let start = at;
  while (start > 0 && /\s/u.test(value.charAt(start - 1))) {
    start -= 1;
  }
  while (start > 0 && !/\s/u.test(value.charAt(start - 1))) {
    start -= 1;
  }
  return { cursor: start, value: value.slice(0, start) + value.slice(at) };
}

export interface CommandRecallState {
  /** Draft typed before recall started, restored after the newest entry. */
  readonly draft: string;
  /** Index into the recall list, or null when editing the draft. */
  readonly index: number | null;
}

export const initialCommandRecall: CommandRecallState = Object.freeze({
  draft: "",
  index: null,
});

/**
 * ArrowUp/ArrowDown: moves through earlier commands (oldest first in
 * `commands`). Returns the new recall state and the value to show, or null
 * when there is nothing to recall in that direction.
 */
export function recallCommand(
  commands: readonly string[],
  state: CommandRecallState,
  currentValue: string,
  direction: "newer" | "older",
): { state: CommandRecallState; value: string } | null {
  if (commands.length === 0) {
    return null;
  }
  if (direction === "older") {
    if (state.index === 0) {
      return null;
    }
    const index = state.index === null ? commands.length - 1 : state.index - 1;
    const draft = state.index === null ? currentValue : state.draft;
    return { state: { draft, index }, value: commands[index] ?? "" };
  }
  if (state.index === null) {
    return null;
  }
  if (state.index >= commands.length - 1) {
    return { state: initialCommandRecall, value: state.draft };
  }
  const index = state.index + 1;
  return { state: { draft: state.draft, index }, value: commands[index] ?? "" };
}

/**
 * Paste into the single-line prompt: turns pasted multi-line text into one
 * line that `splitCommandLine` splits into the same words. A backslash before
 * a line break continues the line, as in a shell, so both are removed
 * (outside single quotes, where a backslash is literal). Any other line break
 * becomes a space, because the input holds one line; trailing line breaks are
 * dropped. A copied runbook command such as `hsctl create gateway \` followed
 * by `  --name n` thus runs as written (WEB-TERM-04).
 */
export function pastedTextAsOneLine(text: string): string {
  const characters = Array.from(text.replace(/\r\n?/gu, "\n"));
  let line = "";
  let quote: "double" | "none" | "single" = "none";
  for (let index = 0; index < characters.length; index += 1) {
    const character = characters[index] ?? "";
    const next = characters[index + 1];
    if (character === "\n") {
      line += "\n";
    } else if (quote === "single") {
      if (character === "'") {
        quote = "none";
      }
      line += character;
    } else if (character === "\\" && next === "\n") {
      index += 1;
    } else if (character === "\\" && next !== undefined) {
      // An escaped character is copied with its backslash and never opens
      // or closes a quote.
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
  // Line breaks are dropped at the end only after continuations are joined,
  // so a paste that ends in a continuation leaves no trailing backslash.
  return line.replace(/\n+$/u, "").replace(/\n/gu, " ");
}

/** Inserts `text` over the selection and puts the cursor after it. */
export function insertAtSelection(
  value: string,
  selectionStart: number,
  selectionEnd: number,
  text: string,
): LineEditState {
  const start = clampCursor(value, Math.min(selectionStart, selectionEnd));
  const end = clampCursor(value, Math.max(selectionStart, selectionEnd));
  return {
    cursor: start + text.length,
    value: value.slice(0, start) + text + value.slice(end),
  };
}
