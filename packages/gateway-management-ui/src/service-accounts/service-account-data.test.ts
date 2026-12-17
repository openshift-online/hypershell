import { describe, expect, it } from "vitest";

import { defaultOpenShellGatewayServiceAccountListRequest } from "../application/gateway-types";
import {
  serviceAccountListQueryKey,
  serviceAccountListQueryRoot,
  isServiceAccountDefaultWorkspacePending,
  serviceAccountNeedsPolling,
  serviceAccountQueryKey,
} from "./service-account-data";

describe("service-account query state", () => {
  it.each(["provisioning", "revoking", "deleting"] as const)(
    "polls the collection for %s",
    (status) => {
      expect(
        serviceAccountNeedsPolling({ role: "openshell-admin", status }),
      ).toBe(true);
    },
  );

  it.each(["ready", "revoked", "expired", "error"] as const)(
    "stops polling for %s",
    (status) => {
      expect(
        serviceAccountNeedsPolling({ role: "openshell-admin", status }),
      ).toBe(false);
    },
  );

  // Verifies: WEB-GLIS-18.08
  it("polls the collection while a default-workspace membership is pending", () => {
    expect(
      serviceAccountNeedsPolling({
        defaultWorkspace: { status: "pending" },
        role: "openshell-user",
        status: "ready",
      }),
    ).toBe(true);
    expect(
      serviceAccountNeedsPolling({
        defaultWorkspace: { status: "ready" },
        role: "openshell-user",
        status: "ready",
      }),
    ).toBe(false);
    expect(
      serviceAccountNeedsPolling({
        defaultWorkspace: {
          message: "OpenShell is not reachable",
          reason: "openshell_unavailable",
          status: "failed",
        },
        role: "openshell-user",
        status: "ready",
      }),
    ).toBe(false);
    expect(
      isServiceAccountDefaultWorkspacePending({
        defaultWorkspace: { status: "pending" },
        role: "openshell-admin",
      }),
    ).toBe(false);
  });

  it("scopes list and detail keys to one gateway", () => {
    expect(
      serviceAccountListQueryKey("gateway-1", {
        ...defaultOpenShellGatewayServiceAccountListRequest,
        search: "bot",
        status: "ready",
      }),
    ).toEqual([
      "gateways",
      "detail",
      "gateway-1",
      "service-accounts",
      "list",
      1,
      20,
      "bot",
      "ready",
      "created_at",
      "desc",
    ]);
    expect(serviceAccountListQueryRoot("gateway-1")).toEqual([
      "gateways",
      "detail",
      "gateway-1",
      "service-accounts",
      "list",
    ]);
    expect(serviceAccountQueryKey("gateway-1", "account-1")).toContain(
      "account-1",
    );
  });
});
