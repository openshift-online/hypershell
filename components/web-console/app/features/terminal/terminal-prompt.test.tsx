import { fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import { englishMessages } from "../../i18n/catalog";
import { TerminalPrompt, type TerminalPromptProps } from "./terminal-prompt";

function renderPrompt(overrides: Partial<TerminalPromptProps> = {}) {
  const props: TerminalPromptProps = {
    acceptsCommands: true,
    commandHistory: ["list gateways"],
    inputRef: createRef<HTMLInputElement>(),
    isRunning: false,
    onCancel: vi.fn(),
    onChange: vi.fn(),
    onClear: vi.fn(),
    onFocusChange: vi.fn(),
    onInterrupt: vi.fn(),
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

describe("TerminalPrompt", () => {
  // Verifies: WEB-TERM-05, WEB-TERM-09
  it("does not edit, recall, or interrupt the line while hsctl is not ready", () => {
    const { input, props } = renderPrompt({ acceptsCommands: false });

    expect((input as HTMLInputElement).readOnly).toBe(true);
    expect(input.getAttribute("aria-describedby")).toBeTruthy();
    expect(
      screen.getByText("hsctl is not ready to run commands."),
    ).toBeTruthy();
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
});
