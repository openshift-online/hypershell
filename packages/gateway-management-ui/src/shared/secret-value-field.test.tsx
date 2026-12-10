import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { IntlProvider } from "react-intl";
import { describe, expect, it, vi } from "vitest";

import { GatewayStatus } from "../gateways/gateway-status";
import { SecretValueField } from "./secret-value-field";

const secret = "s3cr3t-value";
const applyingChangeLabel = "Applying change";
const disabledLabel = "Disabled";

function renderField() {
  return render(
    <IntlProvider locale="en">
      <SecretValueField secret={secret} />
    </IntlProvider>,
  );
}

describe("SecretValueField", () => {
  it("hides the secret until it is revealed", async () => {
    const user = userEvent.setup();
    renderField();

    const field = screen.getByLabelText("Client secret");
    expect(field.getAttribute("type")).toBe("password");

    await user.click(
      screen.getByRole("button", { name: "Show client secret" }),
    );
    expect(field.getAttribute("type")).toBe("text");

    await user.click(
      screen.getByRole("button", { name: "Hide client secret" }),
    );
    expect(field.getAttribute("type")).toBe("password");
  });

  it("announces a successful copy", async () => {
    const user = userEvent.setup();
    const writeText = vi
      .spyOn(window.navigator.clipboard, "writeText")
      .mockResolvedValue(undefined);
    renderField();

    await user.click(
      screen.getByRole("button", { name: "Copy client secret" }),
    );

    expect(writeText).toHaveBeenCalledWith(secret);
    expect((await screen.findByRole("status")).textContent).toBe("Copied");
  });

  it("explains a failed copy", async () => {
    const user = userEvent.setup();
    vi.spyOn(window.navigator.clipboard, "writeText").mockRejectedValue(
      new Error("denied"),
    );
    renderField();

    await user.click(
      screen.getByRole("button", { name: "Copy client secret" }),
    );

    expect(
      await screen.findByText(
        "Could not copy to the clipboard. Copy the value manually or try again.",
      ),
    ).toBeTruthy();
  });
});

describe("GatewayStatus appearance", () => {
  it("lets a resource override the shared mapping", () => {
    const { container } = render(
      <IntlProvider locale="en">
        <GatewayStatus
          appearance="progress"
          label={applyingChangeLabel}
          status="degraded"
        />
      </IntlProvider>,
    );

    expect(screen.getByText(applyingChangeLabel)).toBeTruthy();
    expect(container.querySelector(".pf-v6-c-spinner")).toBeTruthy();
  });

  it("shows disabled with the inactive treatment", () => {
    const { container } = render(
      <IntlProvider locale="en">
        <GatewayStatus label={disabledLabel} status="disabled" />
      </IntlProvider>,
    );

    expect(container.querySelector(".pf-v6-c-spinner")).toBeNull();
    expect(container.querySelector("svg")).toBeTruthy();
  });
});
