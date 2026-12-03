import {
  InputGroup,
  InputGroupItem,
  InputGroupText,
  TextInput,
} from "@patternfly/react-core";
import {
  useId,
  useLayoutEffect,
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
  insertAtSelection,
  pastedTextAsOneLine,
  recallCommand,
  type LineEditState,
} from "../../application/terminal/line-editing";
import { terminalMessages } from "./terminal-messages";
import styles from "./terminal.module.css";

export interface TerminalPromptProps {
  /** False while the runtime loads: Enter does not run a command. */
  acceptsCommands: boolean;
  commandHistory: readonly string[];
  inputRef: RefObject<HTMLInputElement | null>;
  isRunning: boolean;
  onCancel: () => void;
  onChange: (value: string) => void;
  onClear: () => void;
  onFocusChange: (focused: boolean) => void;
  onInterrupt: (line: string) => void;
  /** Returns false when the line was not accepted (a command is running). */
  onSubmit: (line: string) => boolean;
  value: string;
}

/** Shell prompt symbol; a symbol, not translatable text. */
const promptSymbol = "$";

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
  inputRef,
  isRunning,
  onCancel,
  onChange,
  onClear,
  onFocusChange,
  onInterrupt,
  onSubmit,
  value,
}: TerminalPromptProps) {
  const intl = useIntl();
  const helpId = useId();
  const [recall, setRecall] = useState(initialCommandRecall);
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
      const recalled = recallCommand(
        commandHistory,
        recall,
        value,
        event.key === "ArrowUp" ? "older" : "newer",
      );
      if (recalled !== null) {
        event.preventDefault();
        setRecall(recalled.state);
        setLine(input, {
          cursor: recalled.value.length,
          value: recalled.value,
        });
      }
    }
  };

  // The input holds one line, and the browser drops or replaces the line
  // breaks of a pasted multi-line command. A copied command with backslash
  // continuations is joined as a shell would join it, so it runs as written.
  const onPaste = (event: ClipboardEvent<HTMLInputElement>) => {
    const text = event.clipboardData.getData("text/plain");
    if (!acceptsCommands || !/[\r\n]/u.test(text)) {
      return;
    }
    event.preventDefault();
    const input = event.currentTarget;
    edit(
      input,
      insertAtSelection(
        value,
        input.selectionStart ?? value.length,
        input.selectionEnd ?? value.length,
        pastedTextAsOneLine(text),
      ),
    );
  };

  return (
    <div className={styles.promptRow}>
      <InputGroup>
        <InputGroupText aria-hidden="true" className={styles.input}>
          {promptSymbol}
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
        {intl.formatMessage(
          isRunning
            ? terminalMessages.running
            : acceptsCommands
              ? terminalMessages.inputHelp
              : terminalMessages.inputNotReady,
        )}
      </p>
    </div>
  );
}
