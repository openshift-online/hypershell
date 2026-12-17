import { render, screen } from "@testing-library/react";
import { IntlProvider } from "react-intl";
import { describe, expect, it } from "vitest";

import { englishMessages } from "../../i18n/catalog";
import {
  PlatformServiceAccountStatus,
  platformServiceAccountStatusAppearanceOverride,
} from "./platform-service-account-status";

function renderStatus(status: string) {
  return render(
    <IntlProvider locale="en" messages={englishMessages}>
      <PlatformServiceAccountStatus status={status} />
    </IntlProvider>,
  );
}

const spinner = ".pf-v6-c-spinner";
const statusIcon = (tone: string) => `.pf-v6-c-icon__content.pf-m-${tone} svg`;

describe("PlatformServiceAccountStatus", () => {
  // Verifies: WEB-PSA-07
  it("overrides only degraded", () => {
    expect(platformServiceAccountStatusAppearanceOverride("degraded")).toBe(
      "progress",
    );
    for (const status of [
      "provisioning",
      "ready",
      "disabled",
      "deleting",
      "error",
    ]) {
      expect(
        platformServiceAccountStatusAppearanceOverride(status),
      ).toBeUndefined();
    }
  });

  // Verifies: WEB-PSA-07
  it.each(["future", "active", "failed", "pending", "revoked"])(
    "gives the unknown appearance to %s, which is not a platform service account status",
    (status) => {
      expect(platformServiceAccountStatusAppearanceOverride(status)).toBe(
        "unknown",
      );
    },
  );

  // Verifies: WEB-PSA-07.04
  it.each(["active", "failed"])(
    "shows %s as Unknown without the tone the shared mapping gives it",
    (status) => {
      const { container } = renderStatus(status);
      expect(screen.getByText("Unknown")).toBeTruthy();
      expect(container.querySelector(spinner)).toBeNull();
      expect(container.querySelector(statusIcon("success"))).toBeNull();
      expect(container.querySelector(statusIcon("danger"))).toBeNull();
      expect(
        container.querySelector(".pf-v6-c-icon__content svg"),
      ).toBeTruthy();
    },
  );

  // Verifies: WEB-PSA-07
  it("shows degraded as a change being applied, not as a warning", () => {
    const { container } = renderStatus("degraded");
    expect(screen.getByText("Applying change")).toBeTruthy();
    expect(container.querySelector(spinner)).toBeTruthy();
    expect(container.querySelector(statusIcon("warning"))).toBeNull();
  });

  // Verifies: WEB-PSA-07
  it.each([
    ["provisioning", "Provisioning"],
    ["deleting", "Deleting"],
  ])("shows %s with the shared progress appearance", (status, label) => {
    const { container } = renderStatus(status);
    expect(screen.getByText(label)).toBeTruthy();
    expect(container.querySelector(spinner)).toBeTruthy();
  });

  // Verifies: WEB-PSA-07
  it("shows ready with the shared success appearance", () => {
    const { container } = renderStatus("ready");
    expect(screen.getByText("Ready")).toBeTruthy();
    expect(container.querySelector(statusIcon("success"))).toBeTruthy();
  });

  // Verifies: WEB-PSA-07
  it("shows error with the shared danger appearance", () => {
    const { container } = renderStatus("error");
    expect(screen.getByText("Failed")).toBeTruthy();
    expect(container.querySelector(statusIcon("danger"))).toBeTruthy();
  });

  // Verifies: WEB-PSA-07
  it.each([
    ["disabled", "Disabled"],
    ["future", "Unknown"],
  ])("shows %s without a tone or a spinner", (status, label) => {
    const { container } = renderStatus(status);
    expect(screen.getByText(label)).toBeTruthy();
    expect(container.querySelector(spinner)).toBeNull();
    expect(container.querySelector(".pf-v6-c-icon__content svg")).toBeTruthy();
    expect(
      container.querySelector(".pf-v6-c-icon__content.pf-m-success"),
    ).toBeNull();
  });
});
