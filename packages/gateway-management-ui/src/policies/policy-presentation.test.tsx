import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createIntl, IntlProvider } from "react-intl";
import { describe, expect, it } from "vitest";

import {
  formatPolicyTime,
  policyFindingDetail,
  PolicyModeExplanationPopover,
  policyOperationText,
  PolicyRulesTable,
} from "./policy-presentation";

const intl = createIntl({ locale: "en" });

describe("policy presentation", () => {
  it("formats operations and findings without values", () => {
    expect(policyOperationText(intl, "CreateSandbox")).toBe("Create sandbox");
    expect(policyOperationText(intl, "ResumeSandbox")).toBe("ResumeSandbox");
    expect(
      policyFindingDetail(intl, {
        gatewayId: "g",
        id: "f",
        occurredAt: "",
        operation: "CreateSandbox",
        outcome: "would-reject",
        policyNames: ["a", "b"],
        principalSubject: "u",
        requestSummary: { image: 1 },
      }),
    ).toBe("No resource values recorded (a and b)");
  });

  // Verifies: WEB-I18N-01.01, WEB-PADM-11
  it("shows policy times with the time zone", () => {
    const utcIntl = createIntl({ locale: "en", timeZone: "UTC" });
    // ICU may separate the time and day period with a narrow no-break space.
    expect(
      formatPolicyTime(utcIntl, "2026-10-05T21:35:00Z").replace(/\s/g, " "),
    ).toBe("Oct 5, 2026, 9:35 PM UTC");
  });

  // Verifies: WEB-I18N-01.02
  it("shows Unknown, not the raw value, for an invalid policy time", () => {
    expect(formatPolicyTime(intl, "not-a-date")).toBe("Unknown");
    expect(formatPolicyTime(intl, "")).toBe("Unknown");
  });

  it("explains enforcement in a popover", async () => {
    const user = userEvent.setup();
    render(
      <IntlProvider locale="en">
        <PolicyModeExplanationPopover globalMode="enforce" />
      </IntlProvider>,
    );
    await user.click(
      screen.getByRole("button", { name: "How enforcement works" }),
    );
    expect(
      await screen.findByText("Platform enforcement is Enforced."),
    ).toBeTruthy();
  });

  it("shows fleet defaults in a policy's rules table", () => {
    render(
      <IntlProvider locale="en">
        <PolicyRulesTable
          defaults={{ memoryLimit: "4Gi" }}
          name="cap"
          rules={[
            {
              bounds: [
                {
                  display: "32Gi",
                  field: "memoryLimitBytes",
                  label: "Memory limit",
                  op: ">",
                  text: "Memory limit: at most 32Gi",
                  value: 34359738368,
                },
              ],
              cedar: "forbid",
              recognized: true,
              summary: ["Memory limit: at most 32Gi"],
            },
          ]}
        />
      </IntlProvider>,
    );
    expect(screen.getByText("4Gi")).toBeTruthy();
    expect(screen.getByText("32Gi")).toBeTruthy();
    expect(screen.getByText("No rule")).toBeTruthy();
  });
});
