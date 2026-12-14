import { fireEvent, render, screen } from "@testing-library/react";
import { createRef, useRef, useState } from "react";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import { planPaste } from "../../application/terminal/here-document";
import { analyzeCommandLine } from "../../application/terminal/hsctl-command-line";
import { englishMessages } from "../../i18n/catalog";
import { TerminalPrompt, type TerminalPromptProps } from "./terminal-prompt";
import type { TerminalPaste, TerminalPasteOutcome } from "./terminal-store";

/** The store's paste outcome at the `$` prompt with no here-document. */
function pasteAsLine(paste: TerminalPaste): TerminalPasteOutcome {
  const plan = planPaste(
    paste.value,
    paste.selectionStart,
    paste.selectionEnd,
    paste.text,
    null,
  );
  return plan.kind === "line"
    ? { cursor: plan.cursor, kind: "edit", value: plan.value }
    : { kind: "refused" };
}

function renderPrompt(overrides: Partial<TerminalPromptProps> = {}) {
  const props: TerminalPromptProps = {
    acceptsCommands: true,
    commandHistory: [{ hereDocument: null, line: "list gateways" }],
    hereDocument: null,
    inputRef: createRef<HTMLInputElement>(),
    isRunning: false,
    onCancel: vi.fn(),
    onChange: vi.fn(),
    onClear: vi.fn(),
    onFocusChange: vi.fn(),
    onInterrupt: vi.fn(),
    onPaste: vi.fn(pasteAsLine),
    onRecall: vi.fn(),
    onSubmit: vi.fn(() => true),
    value: "describe gateway g1",
    ...overrides,
  };
  render(
    <IntlProvider locale="en" messages={englishMessages}>
      <TerminalPrompt {...props} />
    </IntlProvider>,
  );
  return {
    input: screen.getByRole("textbox", { name: "hsctl command" }),
    props,
  };
}

/** A prompt whose line follows its own onChange, as in the terminal panel. */
function StatefulPrompt({
  initial,
  onSubmit = () => true,
}: {
  initial: string;
  onSubmit?: (line: string) => boolean;
}) {
  const [value, setValue] = useState(initial);
  const inputRef = useRef<HTMLInputElement>(null);
  return (
    <IntlProvider locale="en" messages={englishMessages}>
      <TerminalPrompt
        acceptsCommands
        commandHistory={[]}
        hereDocument={null}
        inputRef={inputRef}
        isRunning={false}
        onCancel={vi.fn()}
        onChange={setValue}
        onClear={vi.fn()}
        onFocusChange={vi.fn()}
        onInterrupt={vi.fn()}
        onPaste={pasteAsLine}
        onRecall={vi.fn()}
        onSubmit={onSubmit}
        value={value}
      />
    </IntlProvider>
  );
}

/** Types one character at the cursor, as the browser does. */
function typeAtCursor(input: HTMLInputElement, character: string) {
  const cursor = input.selectionStart ?? input.value.length;
  const next =
    input.value.slice(0, cursor) + character + input.value.slice(cursor);
  fireEvent.change(input, { target: { value: next } });
}

describe("TerminalPrompt", () => {
  // Verifies: WEB-TERM-05, WEB-TERM-09
  it("does not edit, recall, or interrupt the line while hsctl is not ready", () => {
    const { input, props } = renderPrompt({ acceptsCommands: false });

    expect((input as HTMLInputElement).readOnly).toBe(true);
    expect(input.getAttribute("aria-describedby")).toBeTruthy();
    expect(screen.getByText("hsctl isn't ready to run commands.")).toBeTruthy();
    expect(screen.queryByText(/Enter an hsctl command/u)).toBeNull();

    // Line-editing shortcuts keep the browser default blocked (WEB-TERM-05):
    // fireEvent returns false when the handler called preventDefault.
    for (const init of [
      { ctrlKey: true, key: "u" },
      { ctrlKey: true, key: "k" },
      { ctrlKey: true, key: "w" },
      { ctrlKey: true, key: "c" },
      { ctrlKey: true, key: "Backspace" },
      { altKey: true, key: "Backspace" },
      { key: "Enter" },
    ]) {
      expect(fireEvent.keyDown(input, init)).toBe(false);
    }
    for (const init of [{ key: "ArrowUp" }, { key: "ArrowDown" }]) {
      fireEvent.keyDown(input, init);
    }
    expect(props.onChange).not.toHaveBeenCalled();
    expect(props.onInterrupt).not.toHaveBeenCalled();
    expect(props.onSubmit).not.toHaveBeenCalled();

    fireEvent.keyDown(input, { ctrlKey: true, key: "l" });
    expect(props.onClear).toHaveBeenCalledTimes(1);
  });

  // Verifies: WEB-TERM-05
  it("edits and recalls the line once hsctl is ready", () => {
    const { input, props } = renderPrompt();

    expect(screen.getByText(/Enter an hsctl command/u)).toBeTruthy();
    fireEvent.keyDown(input, { ctrlKey: true, key: "u" });
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(props.onChange).toHaveBeenCalledWith("list gateways");
    expect(props.onChange).toHaveBeenCalledTimes(2);
  });

  // Verifies: WEB-TERM-05
  it("leaves Ctrl+Shift shortcuts to the browser", () => {
    const { input, props } = renderPrompt();

    for (const key of ["c", "k", "a", "l", "u", "e", "w"]) {
      // fireEvent returns true when no handler called preventDefault.
      expect(
        fireEvent.keyDown(input, { ctrlKey: true, key, shiftKey: true }),
      ).toBe(true);
    }
    expect(props.onChange).not.toHaveBeenCalled();
    expect(props.onClear).not.toHaveBeenCalled();
    expect(props.onInterrupt).not.toHaveBeenCalled();
    expect(props.onCancel).not.toHaveBeenCalled();
  });

  // Verifies: WEB-TERM-05
  it("keeps the cursor at the typed text after an edit that changes nothing", () => {
    render(<StatefulPrompt initial="" />);
    const input = screen.getByRole<HTMLInputElement>("textbox", {
      name: "hsctl command",
    });

    // Ctrl+W, Ctrl+U, and Alt+Backspace on an empty line change nothing.
    fireEvent.keyDown(input, { ctrlKey: true, key: "w" });
    fireEvent.keyDown(input, { ctrlKey: true, key: "u" });
    fireEvent.keyDown(input, { altKey: true, key: "Backspace" });
    typeAtCursor(input, "l");
    expect(input.selectionStart).toBe(1);
    typeAtCursor(input, "s");
    expect(input.value).toBe("ls");
    expect(input.selectionStart).toBe(2);
  });

  // Verifies: WEB-TERM-05
  it("keeps the cursor at the typed text after Ctrl+K at the line end", () => {
    render(<StatefulPrompt initial="abc" />);
    const input = screen.getByRole<HTMLInputElement>("textbox", {
      name: "hsctl command",
    });
    input.setSelectionRange(3, 3);

    fireEvent.keyDown(input, { ctrlKey: true, key: "k" });
    expect(input.selectionStart).toBe(3);
    typeAtCursor(input, "x");
    typeAtCursor(input, "y");
    expect(input.value).toBe("abcxy");
    expect(input.selectionStart).toBe(5);
  });

  // Verifies: WEB-TERM-05
  it("puts the cursor at the edit after an edit that changes the line", () => {
    render(<StatefulPrompt initial="describe gateway g1" />);
    const input = screen.getByRole<HTMLInputElement>("textbox", {
      name: "hsctl command",
    });
    input.setSelectionRange(9, 9);

    fireEvent.keyDown(input, { ctrlKey: true, key: "w" });
    expect(input.value).toBe("gateway g1");
    expect(input.selectionStart).toBe(0);
  });

  // Verifies: WEB-TERM-04.03
  it("pastes a multi-line runbook command as one line and runs it on Enter", () => {
    const onSubmit = vi.fn<(line: string) => boolean>(() => true);
    render(<StatefulPrompt initial="" onSubmit={onSubmit} />);
    const input = screen.getByRole<HTMLInputElement>("textbox", {
      name: "hsctl command",
    });
    // The shape of a copied runbook create command (WEB-UDOC-05).
    const copied = [
      "hsctl create gateway",
      "--name docs-gw",
      "--placement-selector network/public",
      "--placement-selector provider/ibm",
      "--placement-exclude-selector runtime/kata",
    ].join(" \\\n  ");

    // fireEvent returns false when the handler called preventDefault.
    expect(
      fireEvent.paste(input, {
        clipboardData: { getData: () => `${copied}\n` },
      }),
    ).toBe(false);
    expect(input.value).not.toMatch(/[\r\n]/u);
    expect(input.selectionStart).toBe(input.value.length);
    expect(analyzeCommandLine(input.value)).toEqual({
      argv: [
        "create",
        "gateway",
        "--name",
        "docs-gw",
        "--placement-selector",
        "network/public",
        "--placement-selector",
        "provider/ibm",
        "--placement-exclude-selector",
        "runtime/kata",
      ],
      hereDocument: null,
      kind: "run",
    });

    // A paste never runs the line; Enter runs the joined line.
    expect(onSubmit).not.toHaveBeenCalled();
    const joined = input.value;
    fireEvent.keyDown(input, { key: "Enter" });
    expect(onSubmit).toHaveBeenCalledWith(joined);
  });

  // Verifies: WEB-TERM-04
  it("leaves a one-line paste to the browser", () => {
    render(<StatefulPrompt initial="" />);
    const input = screen.getByRole<HTMLInputElement>("textbox", {
      name: "hsctl command",
    });
    expect(
      fireEvent.paste(input, {
        clipboardData: { getData: () => "list gateways" },
      }),
    ).toBe(true);
  });

  // Verifies: WEB-TERM-15.02, WEB-TERM-12
  it("shows the continuation prompt, the pending block, and the delimiter in the description", () => {
    const { input, props } = renderPrompt({
      hereDocument: {
        argv: ["apply", "-f", "-"],
        bodyBytes: 29,
        bodyLines: ["kind: Repository", "<b>bold</b>"],
        commandLine: "apply -f - <<EOF",
        delimiter: "EOF",
        kind: "collecting",
        quoted: false,
      },
      value: "",
    });

    const block = screen.getByRole("region", { name: "Here-document lines" });
    // The input shows the continuation prompt in place of $.
    const inputSymbols = screen
      .getAllByText(">")
      .filter((element) => !block.contains(element));
    expect(inputSymbols).toHaveLength(1);
    // Only the command line in the pending block keeps the $ prompt.
    expect(
      screen.getAllByText("$").every((element) => block.contains(element)),
    ).toBe(true);
    expect(block.textContent).toContain("apply -f - <<EOF");
    expect(block.textContent).toContain("kind: Repository");
    // Body text renders as text, never as markup (WEB-TERM-12).
    expect(block.textContent).toContain("<b>bold</b>");
    expect(block.querySelector("b")).toBeNull();

    const describedBy = input.getAttribute("aria-describedby") ?? "";
    const description = document.getElementById(describedBy)?.textContent;
    expect(description).toContain("EOF");
    expect(description).toContain("Ctrl+C");

    // Recall does nothing at the continuation prompt (WEB-TERM-05).
    expect(fireEvent.keyDown(input, { key: "ArrowUp" })).toBe(false);
    expect(props.onChange).not.toHaveBeenCalled();
    expect(props.onRecall).not.toHaveBeenCalled();
  });

  // Verifies: WEB-TERM-15.07
  it("recalls a here-document entry and shows its body and delimiter", () => {
    const entry = {
      hereDocument: {
        bodyBytes: 5,
        bodyLines: ["a: 1"],
        delimiter: "EOF",
      },
      line: "apply -f - <<'EOF'",
    };
    const { input, props } = renderPrompt({
      commandHistory: [entry],
      value: "",
    });

    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(props.onRecall).toHaveBeenCalledWith(entry);
    expect(props.onChange).toHaveBeenCalledWith("apply -f - <<'EOF'");
  });

  // Verifies: WEB-TERM-15.07
  it("shows a recalled body with its delimiter line and describes Enter", () => {
    const { input } = renderPrompt({
      hereDocument: {
        body: { bodyBytes: 5, bodyLines: ["a: 1"], delimiter: "EOF" },
        kind: "recalled",
      },
      value: "apply -f - <<'EOF'",
    });

    const block = screen.getByRole("region", { name: "Here-document lines" });
    expect(block.textContent).toContain("a: 1");
    expect(block.textContent).toContain("EOF");
    const describedBy = input.getAttribute("aria-describedby") ?? "";
    expect(document.getElementById(describedBy)?.textContent).toContain(
      "Recalled command",
    );
  });

  // Verifies: WEB-TERM-15.01, WEB-TERM-15.08
  it("hands a multi-line paste to the store and keeps the line when it is refused", () => {
    const onPaste = vi.fn<(paste: TerminalPaste) => TerminalPasteOutcome>(
      () => ({ kind: "refused" }),
    );
    const { input, props } = renderPrompt({ onPaste, value: "" });

    expect(
      fireEvent.paste(input, {
        clipboardData: {
          getData: () => "apply -f - <<'EOF'\nx\nEOF\nversion",
        },
      }),
    ).toBe(false);
    expect(onPaste).toHaveBeenCalledWith({
      selectionEnd: 0,
      selectionStart: 0,
      text: "apply -f - <<'EOF'\nx\nEOF\nversion",
      value: "",
    });
    expect(props.onChange).not.toHaveBeenCalled();
    expect(props.onSubmit).not.toHaveBeenCalled();
  });
});

