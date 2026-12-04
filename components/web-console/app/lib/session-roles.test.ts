import { describe, expect, it } from "vitest";

import { hasDashboardViewerRole, hasPlatformAdminRole } from "./session-roles";

describe("hasDashboardViewerRole", () => {
  it("does not treat legacy hypershell-admins as dashboard access", () => {
    expect(
      hasDashboardViewerRole(["hypershell-users", "hypershell-admins"]),
    ).toBe(false);
  });

  it("grants dashboard access to dashboard:viewer", () => {
    expect(
      hasDashboardViewerRole(["hypershell-users", "dashboard:viewer"]),
    ).toBe(true);
  });

  it("grants dashboard access to platform:admin (it implies dashboard:viewer)", () => {
    expect(hasDashboardViewerRole(["hypershell-users", "platform:admin"])).toBe(
      true,
    );
  });

  it("denies dashboard access to gateway:creator alone", () => {
    expect(
      hasDashboardViewerRole(["hypershell-users", "gateway:creator"]),
    ).toBe(false);
  });
});

describe("hasPlatformAdminRole", () => {
  it("is true for platform:admin", () => {
    expect(hasPlatformAdminRole(["platform:admin"])).toBe(true);
  });

  it("is false for dashboard:viewer alone", () => {
    expect(hasPlatformAdminRole(["dashboard:viewer"])).toBe(false);
  });
});
