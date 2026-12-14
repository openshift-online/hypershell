import {
  InputGroup,
  InputGroupItem,
  InputGroupText,
  TextInput,
} from "@patternfly/react-core";
import {
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ClipboardEvent,
  type KeyboardEvent,
  type RefObject,
} from "react";
import { useIntl } from "react-intl";

import {
  deleteToLineEnd,
  deleteToLineStart,
  deleteWordBefore,
  initialCommandRecall,
  recallCommand,
  type LineEditState,
} from "../../application/terminal/line-editing";
import { terminalMessages } from "./terminal-messages";
import type {
  TerminalHereDocumentState,
  TerminalPaste,
  TerminalPasteOutcome,
  TerminalRecallEntry,
} from "./terminal-store";
import styles from "./terminal.module.css";

export interface TerminalPromptProps {
  /** False while the runtime loads: Enter does not run a command. */
  acceptsCommands: boolean;
  commandHistory: readonly TerminalRecallEntry[];
  /** The here-document being collected or recalled (WEB-TERM-15). */
  hereDocument: TerminalHereDocumentState | null;
  inputRef: RefObject<HTMLInputElement | null>;
  isRunning: boolean;
  onCancel: () => void;
  onChange: (value: string) => void;
  onClear: () => void;
  onFocusChange: (focused: boolean) => void;
  onInterrupt: (line: string) => void;
  /** Pastes text with a line break; the outcome says what the input shows. */
  onPaste: (paste: TerminalPaste) => TerminalPasteOutcome;
  /** ArrowUp/ArrowDown showed this entry, or the unsent draft (null). */
  onRecall: (entry: TerminalRecallEntry | null) => void;
  /** Returns false when the line was not accepted (a command is running). */
  onSubmit: (line: string) => boolean;
  value: string;
}

/** Shell prompt symbol; a symbol, not translatable text. */
const promptSymbol = "$";
/** Shell continuation prompt symbol (WEB-TERM-15); not translatable text. */
const continuationSymbol = ">";

/**
 * The lines above the input: at the continuation prompt the command line and
 * the body lines; for a recalled command the body and the delimiter line.
 * They render as text (WEB-TERM-12).
 */
function PendingBlock({
  hereDocument,
}: {
  hereDocument: TerminalHereDocumentState;
}) {
  const intl = useIntl();
  const lines: { symbol: string; text: string }[] =
    hereDocument.kind === "collecting"
      ? [
          { symbol: promptSymbol, text: hereDocument.commandLine },
          ...hereDocument.bodyLines.map((text) => ({
            symbol: continuationSymbol,
            text,
          })),
        ]
      : [...hereDocument.body.bodyLines, hereDocument.body.delimiter].map(
          (text) => ({ symbol: continuationSymbol, text }),
        );
  const regionRef = useRef<HTMLDivElement | null>(null);
  const lineCount = lines.length;
  useLayoutEffect(() => {
    // Keep the newest line in view as the block grows. Scrolling the region
    // itself leaves the page and the drawer where they are.
    const region = regionRef.current;
    if (region !== null) {
      region.scrollTop = region.scrollHeight;
    }
  }, [lineCount]);
  return (
    <div
      aria-label={intl.formatMessage(terminalMessages.pendingBlockLabel)}
      className={styles.pendingBlock}
      ref={regionRef}
      role="region"
      // A scrollable block must be reachable by keyboard to scroll it (WCAG
      // 2.1.1); jsx-a11y treats the region role as non-interactive.
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
      tabIndex={0}
    >
      {lines.map((line, index) => (
        <div
          className={styles.line}
          // The block only grows or is replaced, so positions are stable.
          key={index}
        >
          <span aria-hidden="true" className={styles.prompt}>
            {line.symbol}
          </span>
          {line.text}
        </div>
      ))}
    </div>
  );
}

function hasOnlyCtrl(event: KeyboardEvent): boolean {
  return event.ctrlKey && !event.altKey && !event.metaKey && !event.shiftKey;
}

function hasNoModifier(event: KeyboardEvent): boolean {
  return !event.ctrlKey && !event.altKey && !event.metaKey && !event.shiftKey;
}

/**
 * The terminal's single text input with line-editing keys (WEB-TERM-05).
 * Keys are handled only while this input has focus, and each handled key
 * prevents the browser default when the browser delivers it to the page.
 */
/** Ctrl shortcuts of WEB-TERM-05 whose browser default stays blocked while read-only. */
const readOnlyBlockedCtrlKeys: ReadonlySet<string> = new Set([
  "l",
  "u",
  "k",
  "a",
  "e",
  "c",
  "w",
  "Backspace",
]);

export function TerminalPrompt({
  acceptsCommands,
  commandHistory,
  hereDocument,
  inputRef,
  isRunning,
  onCancel,
  onChange,
  onClear,
  onFocusChange,
  onInterrupt,
  onPaste: onPasteText,
  onRecall,
  onSubmit,
  value,
}: TerminalPromptProps) {
  const intl = useIntl();
  const helpId = useId();
  const [recall, setRecall] = useState(initialCommandRecall);
  const recallLines = useMemo(
    () => commandHistory.map((entry) => entry.line),
    [commandHistory],
  );
  const collecting = hereDocument?.kind === "collecting";
  const pendingCursorRef = useRef<number | null>(null);

  useLayoutEffect(() => {
    const cursor = pendingCursorRef.current;
    const input = inputRef.current;
    if (cursor !== null && input !== null) {
      pendingCursorRef.current = null;
      input.setSelectionRange(cursor, cursor);
    }
  }, [inputRef, value]);

  // Moves the cursor after a line change. The layout effect applies the
  // cursor only when the value changes, so an edit that leaves the value as
  // it is (Ctrl+W on an empty line, Ctrl+K at the end) sets the cursor now
  // and leaves no stale cursor for the next keystroke (WEB-TERM-05).
  const setLine = (input: HTMLInputElement, next: LineEditState) => {
    if (next.value === value) {
      pendingCursorRef.current = null;
      input.setSelectionRange(next.cursor, next.cursor);
      return;
    }
    pendingCursorRef.current = next.cursor;
    onChange(next.value);
  };

  const edit = (input: HTMLInputElement, state: LineEditState) => {
    setRecall(initialCommandRecall);
    setLine(input, state);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    const input = event.currentTarget;
    const cursor = input.selectionStart ?? value.length;
    const state = { cursor, value };
    const key = event.key.length === 1 ? event.key.toLowerCase() : event.key;

    if (event.key === "Enter" && hasNoModifier(event)) {
      event.preventDefault();
      if (acceptsCommands && onSubmit(value)) {
        setRecall(initialCommandRecall);
        onChange("");
      }
      return;
    }
    if (!acceptsCommands) {
      // The input is read-only while the runtime loads or after it failed.
      // The line-editing shortcuts still block the browser default
      // (WEB-TERM-05), but only Ctrl+L and the cursor keys act: no key edits,
      // recalls, or interrupts the line.
      if (hasOnlyCtrl(event) && readOnlyBlockedCtrlKeys.has(key)) {
        event.preventDefault();
        if (key === "l") {
          onClear();
        } else if (key === "a" || key === "e") {
          const position = key === "a" ? 0 : value.length;
          input.setSelectionRange(position, position);
        }
      } else if (
        event.altKey &&
        !event.ctrlKey &&
        !event.metaKey &&
        event.key === "Backspace"
      ) {
        event.preventDefault();
      }
      return;
    }
    if (hasOnlyCtrl(event)) {
      switch (key) {
        case "l":
          event.preventDefault();
          onClear();
          return;
        case "u":
          event.preventDefault();
          edit(input, deleteToLineStart(state));
          return;
        case "k":
          event.preventDefault();
          edit(input, deleteToLineEnd(state));
          return;
        case "a":
          event.preventDefault();
          input.setSelectionRange(0, 0);
          return;
        case "e":
          event.preventDefault();
          input.setSelectionRange(value.length, value.length);
          return;
        case "c":
          event.preventDefault();
          if (isRunning) {
            onCancel();
          } else {
            onInterrupt(value);
            setRecall(initialCommandRecall);
            onChange("");
          }
          return;
        case "w":
        case "Backspace":
          event.preventDefault();
          edit(input, deleteWordBefore(state));
          return;
        default:
          return;
      }
    }
    if (
      event.altKey &&
      !event.ctrlKey &&
      !event.metaKey &&
      event.key === "Backspace"
    ) {
      event.preventDefault();
      edit(input, deleteWordBefore(state));
      return;
    }
    if (
      (event.key === "ArrowUp" || event.key === "ArrowDown") &&
      hasNoModifier(event)
    ) {
      if (collecting) {
        // Recall does nothing at the continuation prompt (WEB-TERM-05).
        event.preventDefault();
        return;
      }
      const recalled = recallCommand(
        recallLines,
        recall,
        value,
        event.key === "ArrowUp" ? "older" : "newer",
      );
      if (recalled !== null) {
        event.preventDefault();
        setRecall(recalled.state);
        onRecall(
          recalled.state.index === null
            ? null
            : (commandHistory[recalled.state.index] ?? null),
        );
        setLine(input, {
          cursor: recalled.value.length,
          value: recalled.value,
        });
      }
    }
  };

  // The input holds one line, and the browser drops or replaces the line
  // breaks of a pasted multi-line command. A copied command with backslash
  // continuations is joined as a shell would join it, so it runs as written;
  // the lines after a line that opens a here-document become its lines
  // (WEB-TERM-04, WEB-TERM-15). A paste never runs a command.
  const onPaste = (event: ClipboardEvent<HTMLInputElement>) => {
    const text = event.clipboardData.getData("text/plain");
    if (!acceptsCommands || !/[\r\n]/u.test(text)) {
      return;
    }
    event.preventDefault();
    const input = event.currentTarget;
    const outcome = onPasteText({
      selectionEnd: input.selectionEnd ?? value.length,
      selectionStart: input.selectionStart ?? value.length,
      text,
      value,
    });
    if (outcome.kind === "edit") {
      edit(input, { cursor: outcome.cursor, value: outcome.value });
    }
  };

  let help: string;
  if (isRunning) {
    help = intl.formatMessage(terminalMessages.running);
  } else if (!acceptsCommands) {
    help = intl.formatMessage(terminalMessages.inputNotReady);
  } else if (hereDocument?.kind === "collecting") {
    help = intl.formatMessage(terminalMessages.hereDocumentHelp, {
      delimiter: hereDocument.delimiter,
    });
  } else if (hereDocument?.kind === "recalled") {
    help = intl.formatMessage(terminalMessages.recalledHereDocumentHelp, {
      delimiter: hereDocument.body.delimiter,
    });
  } else {
    help = intl.formatMessage(terminalMessages.inputHelp);
  }

  return (
    <div className={styles.promptRow}>
      {hereDocument === null ? null : (
        <PendingBlock hereDocument={hereDocument} />
      )}
      <InputGroup>
        <InputGroupText aria-hidden="true" className={styles.input}>
          {collecting ? continuationSymbol : promptSymbol}
        </InputGroupText>
        <InputGroupItem isFill>
          <TextInput
            aria-describedby={helpId}
            aria-label={intl.formatMessage(terminalMessages.inputLabel)}
            autoCapitalize="off"
            autoComplete="off"
            className={styles.input}
            onBlur={() => {
              onFocusChange(false);
            }}
            onChange={(_event, next) => {
              setRecall(initialCommandRecall);
              onChange(next);
            }}
            onFocus={() => {
              onFocusChange(true);
            }}
            onKeyDown={onKeyDown}
            onPaste={onPaste}
            readOnly={!acceptsCommands}
            ref={inputRef}
            spellCheck={false}
            type="text"
            value={value}
          />
        </InputGroupItem>
      </InputGroup>
      <p className={styles.hint} id={helpId}>
        {help}
      </p>
    </div>
  );
}
