import { describe, expect, it } from "vitest";

import { GatewayOperationError } from "../application/gateway-types";
import { gatewayLoadFailureStatus } from "./gateway-load-state";

describe("gatewayLoadFailureStatus", () => {
  // Verifies: WEB-GLIS-30.01, WEB-GLIS-30.04, WEB-GLIS-30.05, WEB-GLIS-30.06
  it.each([
    ["list", "unavailable", "recoverable"],
    ["list", "denied", "denied"],
    ["list", "not-found", "recoverable"],
    ["detail", "unknown", "recoverable"],
    ["detail", "denied", "denied"],
    ["detail", "not-found", "not-found"],
  ] as const)("maps a %s %s failure to %s", (page, kind, status) => {
    const error = new GatewayOperationError(kind);

    expect(gatewayLoadFailureStatus(page, error)).toBe(status);
  });

  it("treats an untyped failure as recoverable", () => {
    const error = new Error("network");

    expect(gatewayLoadFailureStatus("detail", error)).toBe("recoverable");
  });
});
