import { describe, expect, it } from "vitest";

import {
  hasDashboardViewerRole,
  hasPlatformAdminRole,
  hasPlatformServiceAccountAccess,
  hasRepositoryRegistrationAccess,
} from "./session-roles";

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

describe("hasPlatformServiceAccountAccess", () => {
  it("opens the area to gateway:creator (WEB-PSA-01.01)", () => {
    expect(hasPlatformServiceAccountAccess(["gateway:creator"])).toBe(true);
  });

  it("opens the area to platform:admin (WEB-PSA-01.02)", () => {
    expect(hasPlatformServiceAccountAccess(["platform:admin"])).toBe(true);
  });

  it("gates a user with neither role (WEB-PSA-01.03)", () => {
    expect(
      hasPlatformServiceAccountAccess(["hypershell-users", "dashboard:viewer"]),
    ).toBe(false);
  });
});

describe("hasRepositoryRegistrationAccess", () => {
  // Verifies: WEB-REPO-01
  it("opens the area to gateway:creator and platform:admin", () => {
    expect(hasRepositoryRegistrationAccess(["gateway:creator"])).toBe(true);
    expect(hasRepositoryRegistrationAccess(["platform:admin"])).toBe(true);
  });

  it("gates a user with neither role", () => {
    expect(
      hasRepositoryRegistrationAccess(["hypershell-users", "dashboard:viewer"]),
    ).toBe(false);
  });
});
