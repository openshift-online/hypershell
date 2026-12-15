import { describe, expect, it } from "vitest";

import { areaToastFromNavigationState, type AreaToast } from "./area-toasts";

interface InfoToast extends AreaToast {
  variant: "info" | "success";
}

const variants: readonly InfoToast["variant"][] = ["info", "success"];

function read(state: unknown) {
  return areaToastFromNavigationState<InfoToast>(state, "areaToast", variants);
}

describe("areaToastFromNavigationState", () => {
  // Verifies: WEB-REPO-16, WEB-PSA-15
  it("reads a well-formed toast under its key", () => {
    const toast = { body: "Removed.", title: "Deleted", variant: "success" };
    expect(read({ areaToast: toast })).toBe(toast);
  });

  // Verifies: WEB-REPO-16, WEB-PSA-15
  it("ignores missing, malformed, and other-variant state", () => {
    expect(read(null)).toBeUndefined();
    expect(read("toast")).toBeUndefined();
    expect(read({})).toBeUndefined();
    expect(read({ areaToast: "Deleted" })).toBeUndefined();
    expect(read({ areaToast: { variant: "info" } })).toBeUndefined();
    expect(
      read({ areaToast: { body: 1, title: "Deleted", variant: "info" } }),
    ).toBeUndefined();
    expect(
      read({ areaToast: { title: "Deleted", variant: "danger" } }),
    ).toBeUndefined();
    expect(
      read({ otherToast: { title: "Deleted", variant: "info" } }),
    ).toBeUndefined();
  });
});
