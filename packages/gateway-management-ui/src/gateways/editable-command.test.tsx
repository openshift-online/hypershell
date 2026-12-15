import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import { CommandBlock, sanitizeFieldValue } from "./editable-command";

const marker = "ZMARK";

// A command template with the same marker used twice, mirroring the real setup
// script where the provider name appears in both the create and inference steps.
function Harness() {
  const [value, setValue] = useState("alpha");
  return (
    <IntlProvider locale="en">
      <CommandBlock
        copyAriaLabel="Copy the command"
        copyText={`run --a ${value} --b ${value}`}
        labels={{ [marker]: "Value (editable)" }}
        markers={[marker]}
        onFieldChange={(_fieldMarker, next) => {
          setValue(next);
        }}
        templateCommand={`run --a ${marker} --b ${marker}`}
        values={{ [marker]: value }}
      />
    </IntlProvider>
  );
}

const copyFailedText =
  "Couldn't copy to the clipboard. Select the command and copy it manually, or try again.";

function StaticCommand({ command = "echo ok" }: { command?: string }) {
  return (
    <IntlProvider locale="en">
      <CommandBlock copyAriaLabel="Copy static command" copyText={command} />
    </IntlProvider>
  );
}

function liveRegion(container: HTMLElement): HTMLElement {
  const region = container.querySelector<HTMLElement>(
    '.pf-v6-screen-reader[aria-live="polite"]',
  );
  if (!region) {
    throw new Error("The command block has no live region.");
  }
  return region;
}

function failureAlert(container: HTMLElement): Element | null {
  return container.querySelector(".pf-v6-c-alert.pf-m-danger");
}

async function fields(): Promise<HTMLElement[]> {
  return waitFor(() => {
    const found = screen.getAllByRole("textbox", { name: "Value (editable)" });
    expect(found).toHaveLength(2);
    return found;
  });
}

describe("sanitizeFieldValue", () => {
  it("keeps shell-safe identifier characters", () => {
    expect(sanitizeFieldValue("claude-haiku-4-5")).toBe("claude-haiku-4-5");
    expect(sanitizeFieldValue("my-gcp_1.0")).toBe("my-gcp_1.0");
  });

  it("strips whitespace and shell metacharacters", () => {
    expect(sanitizeFieldValue("a b")).toBe("ab");
    expect(sanitizeFieldValue("na$(me)")).toBe("name");
    expect(sanitizeFieldValue("x\ny")).toBe("xy");
  });
});

describe("CommandBlock", () => {
  it("highlights a static command without editable values", async () => {
    const { container } = render(
      <IntlProvider locale="en">
        <CommandBlock copyAriaLabel="Copy static command" copyText="echo ok" />
      </IntlProvider>,
    );

    await waitFor(() => {
      expect(container.querySelector(".shiki")?.textContent).toBe("echo ok");
    });
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("renders the marked value as inline editable fields", async () => {
    render(<Harness />);

    const [first, second] = await fields();
    expect(first?.textContent).toBe("alpha");
    expect(second?.textContent).toBe("alpha");
  });

  it("mirrors an edit across every slot sharing the marker", async () => {
    render(<Harness />);

    const [first, second] = await fields();
    if (first) {
      first.textContent = "beta";
      fireEvent.input(first);
    }

    await waitFor(() => {
      expect(second?.textContent).toBe("beta");
    });
    expect(first?.textContent).toBe("beta");
  });

  it("rejects characters that are not shell-safe as they are typed", async () => {
    render(<Harness />);

    const [first] = await fields();
    if (first) {
      first.textContent = "b c";
      fireEvent.input(first);
    }

    expect(first?.textContent).toBe("bc");
  });

  it("copies the resolved command with the edited value in place", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    const [first] = await fields();
    if (first) {
      first.textContent = "prod";
      fireEvent.input(first);
    }

    await user.click(screen.getByRole("button", { name: "Copy the command" }));

    expect(await navigator.clipboard.readText()).toBe("run --a prod --b prod");
  });

  // Verifies: WEB-GLIS-29.01
  it("shows and announces copy success, then clears it by itself", async () => {
    const user = userEvent.setup();
    const { container } = render(<StaticCommand />);

    await user.click(
      screen.getByRole("button", { name: "Copy static command" }),
    );

    expect(await navigator.clipboard.readText()).toBe("echo ok");
    await waitFor(() => {
      expect(liveRegion(container).textContent).toBe("Copied");
    });
    expect(failureAlert(container)).toBeNull();
    await waitFor(
      () => {
        expect(liveRegion(container).textContent).toBe("");
      },
      { timeout: 3000 },
    );
  });

  // Verifies: WEB-GLIS-29.02
  it("keeps a failed copy visible and announced until a later copy succeeds", async () => {
    const user = userEvent.setup();
    const clipboardWrite = vi
      .spyOn(navigator.clipboard, "writeText")
      .mockRejectedValueOnce(new Error("denied"));
    const { container } = render(<Harness />);
    const copyButton = screen.getByRole("button", { name: "Copy the command" });

    await user.click(copyButton);

    await waitFor(() => {
      expect(failureAlert(container)?.textContent).toContain(copyFailedText);
    });
    expect(liveRegion(container).textContent).toBe(copyFailedText);
    expect(screen.queryByText("Copied")).toBeNull();
    // The command stays visible for a manual copy.
    expect(container.querySelector("code")?.textContent).toBe(
      "run --a alpha --b alpha",
    );

    await user.click(copyButton);

    await waitFor(() => {
      expect(failureAlert(container)).toBeNull();
      expect(liveRegion(container).textContent).toBe("Copied");
    });
    clipboardWrite.mockRestore();
  });

  // Verifies: WEB-GLIS-29.03
  it("shows the copy failure state when the browser has no clipboard API", async () => {
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: undefined,
    });
    try {
      const { container } = render(<StaticCommand />);

      fireEvent.click(
        screen.getByRole("button", { name: "Copy static command" }),
      );

      await waitFor(() => {
        expect(failureAlert(container)?.textContent).toContain(copyFailedText);
      });
      expect(liveRegion(container).textContent).toBe(copyFailedText);
      expect(screen.queryByText("Copied")).toBeNull();
    } finally {
      if (original) {
        Object.defineProperty(navigator, "clipboard", original);
      } else {
        Reflect.deleteProperty(navigator, "clipboard");
      }
    }
  });

  // Verifies: WEB-GLIS-29.04
  it("shows the same multi-line text before and after highlighting", async () => {
    const user = userEvent.setup();
    const command = "export A=1\nopenshell gateway add \\\n  --name gw";
    const { container } = render(<StaticCommand command={command} />);

    // The plain form renders first, with the same characters and line breaks.
    expect(container.querySelector("code")?.textContent).toBe(command);
    await waitFor(() => {
      expect(container.querySelector(".shiki code")?.textContent).toBe(command);
    });

    await user.click(
      screen.getByRole("button", { name: "Copy static command" }),
    );
    expect(await navigator.clipboard.readText()).toBe(command);
  });

  // Verifies: WEB-GLIS-29.04
  it("never shows highlighted markup from an earlier command", async () => {
    const { container, rerender } = render(<StaticCommand />);
    await waitFor(() => {
      expect(container.querySelector(".shiki")?.textContent).toBe("echo ok");
    });

    rerender(<StaticCommand command="echo changed" />);

    expect(container.querySelector("code")?.textContent).toBe("echo changed");
    await waitFor(() => {
      expect(container.querySelector(".shiki")?.textContent).toBe(
        "echo changed",
      );
    });
  });
});
