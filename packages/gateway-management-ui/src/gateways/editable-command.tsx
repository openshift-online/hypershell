import {
  Alert,
  ClipboardCopyButton,
  CodeBlock,
  CodeBlockAction,
  CodeBlockCode,
} from "@patternfly/react-core";
import { type SyntheticEvent, useEffect, useId, useRef, useState } from "react";
import { useIntl } from "react-intl";

import { messages } from "../messages";
import { type CommandPart, highlightTemplate } from "./command-highlight";
import styles from "./gateway-connection-steps.module.css";

// Editable field values are shell identifiers (provider, sandbox, model names),
// so restrict typed/pasted input to the same safe argument charset the command
// builder uses -- this keeps the displayed value copy-paste safe and identical
// to what the copy button emits (no quoting ever needed).
const disallowed = /[^A-Za-z0-9_./:@%+=,-]+/g;
const noLabels: Record<string, string> = {};
const noMarkers: readonly string[] = [];
const noValues: Record<string, string> = {};
// How long the copy success feedback stays before it clears by itself.
const copySuccessDuration = 1500;

function ignoreFieldChange(): void {
  return undefined;
}

export function sanitizeFieldValue(value: string): string {
  return value.replace(disallowed, "");
}

function moveCaretToEnd(element: HTMLElement): void {
  const selection = window.getSelection();
  if (!selection) {
    return;
  }
  try {
    selection.selectAllChildren(element);
    selection.collapseToEnd();
  } catch {
    // Some environments (e.g. jsdom) do not implement Selection ranges; the
    // caret position is a best-effort nicety, so ignore failures here.
  }
}

/** An inline value slot in the command that the operator can edit in place. */
function EditableField({
  colorClassName,
  label,
  onChange,
  value,
}: {
  colorClassName: string;
  label: string;
  onChange: (value: string) => void;
  value: string;
}) {
  const ref = useRef<HTMLSpanElement>(null);
  // Render the text exactly once as the element's initial content; thereafter
  // React must not reconcile the children (that would fight the user's edits),
  // so the DOM is the source of truth and external updates are applied by hand.
  // Captured in state (not a ref) so it can be read during render.
  const [initial] = useState(value);

  // When the value changes elsewhere -- e.g. the mirrored provider slot in the
  // other half of the command -- push it into this field's DOM, but never while
  // it is the one being edited (that would move the caret out from under typing).
  useEffect(() => {
    const element = ref.current;
    if (
      element &&
      document.activeElement !== element &&
      element.textContent !== value
    ) {
      element.textContent = value;
    }
  }, [value]);

  const handleInput = (event: SyntheticEvent<HTMLSpanElement>) => {
    const element = event.currentTarget;
    const raw = element.textContent;
    const clean = sanitizeFieldValue(raw);
    if (clean !== raw) {
      // Rewrite the DOM to drop the rejected character and drop the caret at the
      // end, so what is shown stays exactly what gets copied.
      element.textContent = clean;
      moveCaretToEnd(element);
    }
    onChange(clean);
  };

  return (
    <span
      aria-label={label}
      className={[styles.field, colorClassName].filter(Boolean).join(" ")}
      contentEditable="plaintext-only"
      onInput={handleInput}
      onKeyDown={(event) => {
        // The command is a single logical line per field; a newline would break
        // both the layout and the shell command, so swallow Enter.
        if (event.key === "Enter") {
          event.preventDefault();
        }
      }}
      ref={ref}
      role="textbox"
      spellCheck={false}
      suppressContentEditableWarning
      tabIndex={0}
    >
      {initial}
    </span>
  );
}

function SelectField({
  colorClassName,
  label,
  onChange,
  options,
  value,
}: {
  colorClassName: string;
  label: string;
  onChange: (value: string) => void;
  options: readonly string[];
  value: string;
}) {
  return (
    <select
      aria-label={label}
      className={[styles.selectField, colorClassName].filter(Boolean).join(" ")}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      value={value}
    >
      {options.map((opt) => (
        <option key={opt} value={opt}>
          {opt}
        </option>
      ))}
    </select>
  );
}

/**
 * A copyable and highlighted command block. Marked value slots are editable.
 *
 * `templateCommand` carries optional edit markers and is highlighted once.
 * `copyText` contains the resolved values and supplies the clipboard text.
 * A static command only needs `copyAriaLabel` and `copyText`.
 *
 * It is the only component for a copyable command (`command-output`,
 * WEB-GLIS-29). A successful copy shows feedback on the copy action that clears
 * by itself. A refused write, or a browser with no clipboard API, shows an
 * inline danger alert below the command until the next copy attempt. A polite
 * live region announces both results.
 */
export function CommandBlock({
  copyAriaLabel,
  copyText,
  labels = noLabels,
  markers = noMarkers,
  onFieldChange = ignoreFieldChange,
  selectOptions,
  templateCommand = copyText,
  values = noValues,
}: {
  copyAriaLabel: string;
  copyText: string;
  labels?: Record<string, string>;
  markers?: readonly string[];
  onFieldChange?: (marker: string, value: string) => void;
  selectOptions?: Record<string, readonly string[]>;
  templateCommand?: string;
  values?: Record<string, string>;
}) {
  const intl = useIntl();
  const id = useId();
  const [copyResult, setCopyResult] = useState<"copied" | "failed">();
  const [highlighted, setHighlighted] = useState<{
    parts: CommandPart[];
    template: string;
  }>();
  const copyResetTimer = useRef<number | undefined>(undefined);

  // Highlight asynchronously so the plain command renders immediately and the
  // themed, editable markup swaps in once Shiki resolves. The template (marker
  // form) is stable, so this runs once per command shape.
  useEffect(() => {
    let active = true;
    void highlightTemplate(templateCommand, markers).then((parts) => {
      if (active) {
        setHighlighted({ parts, template: templateCommand });
      }
    });
    return () => {
      active = false;
    };
  }, [templateCommand, markers]);

  useEffect(() => {
    return () => {
      window.clearTimeout(copyResetTimer.current);
    };
  }, []);

  // Highlighted markup from an earlier command is never shown: until the
  // current command is highlighted, the same text renders as plain code.
  const parts =
    highlighted?.template === templateCommand ? highlighted.parts : undefined;

  const handleCopy = async () => {
    window.clearTimeout(copyResetTimer.current);
    // A new attempt removes the previous result, so a repeated failure is
    // announced again.
    setCopyResult(undefined);
    try {
      // A browser with no clipboard API throws here too, so clipboard
      // unavailable shows the copy failure state.
      await navigator.clipboard.writeText(copyText);
      setCopyResult("copied");
      copyResetTimer.current = window.setTimeout(() => {
        setCopyResult(undefined);
      }, copySuccessDuration);
    } catch {
      // Report the failure in a later task, so it replaces the cleared result
      // even when the write throws at once (no clipboard API).
      copyResetTimer.current = window.setTimeout(() => {
        setCopyResult("failed");
      }, 0);
    }
  };

  return (
    <div>
      <CodeBlock
        actions={
          <CodeBlockAction>
            <ClipboardCopyButton
              aria-label={copyAriaLabel}
              exitDelay={copyResult === "copied" ? copySuccessDuration : 600}
              id={`${id}-copy-button`}
              maxWidth="110px"
              onClick={() => {
                void handleCopy();
              }}
              variant="plain"
            >
              {copyResult === "copied"
                ? intl.formatMessage(messages.copied)
                : intl.formatMessage(messages.copy)}
            </ClipboardCopyButton>
            <span
              aria-atomic="true"
              aria-live="polite"
              className="pf-v6-screen-reader"
            >
              {copyResult === "copied"
                ? intl.formatMessage(messages.copied)
                : copyResult === "failed"
                  ? intl.formatMessage(messages.commandCopyFailed)
                  : ""}
            </span>
          </CodeBlockAction>
        }
      >
        {parts ? (
          <div className={styles.highlighted}>
            <pre className="shiki">
              <code>
                {parts.map((part, index) => {
                  if (part.kind === "text") {
                    return (
                      <span className={part.className} key={index}>
                        {part.value}
                      </span>
                    );
                  }

                  const options = selectOptions?.[part.marker];
                  if (options) {
                    return (
                      <SelectField
                        colorClassName={part.className}
                        key={index}
                        label={labels[part.marker] ?? ""}
                        onChange={(value) => {
                          onFieldChange(part.marker, value);
                        }}
                        options={options}
                        value={values[part.marker] ?? ""}
                      />
                    );
                  }

                  return (
                    <EditableField
                      colorClassName={part.className}
                      key={index}
                      label={labels[part.marker] ?? ""}
                      onChange={(value) => {
                        onFieldChange(part.marker, value);
                      }}
                      value={values[part.marker] ?? ""}
                    />
                  );
                })}
              </code>
            </pre>
          </div>
        ) : (
          <CodeBlockCode id={id}>{copyText}</CodeBlockCode>
        )}
      </CodeBlock>
      {copyResult === "failed" ? (
        <Alert
          className={styles.copyFailure}
          isInline
          title={intl.formatMessage(messages.commandCopyFailed)}
          variant="danger"
        />
      ) : null}
    </div>
  );
}
