import { describe, expect, it } from "vitest";

import {
  canDeleteRepositoryRegistration,
  matchesRepositoryDeleteConfirmation,
  repositoryDeleteConfirmationKind,
  repositoryRegistrationPath,
} from "./repository-registration-delete";
import type { RepositoryImportedResources } from "./repository-registration-types";

const signedIn = {
  isAuthDisabled: false,
  isPlatformAdmin: false,
  username: "maint-1",
};

const noImports: RepositoryImportedResources = {
  counts: {},
  gateways: [],
  platformServiceAccounts: [],
  registeredCiTrusts: 0,
  sources: [],
  total: 0,
};

describe("canDeleteRepositoryRegistration", () => {
  const owned = { owners: ["maint-1"], registrant: "user-a" };
  const unowned = { owners: [], registrant: "user-a" };

  // Verifies: WEB-REPO-14.01
  it("allows an owner, compared exactly", () => {
    expect(canDeleteRepositoryRegistration(owned, signedIn)).toBe(true);
    expect(
      canDeleteRepositoryRegistration(owned, {
        ...signedIn,
        username: "Maint-1",
      }),
    ).toBe(false);
  });

  // Verifies: WEB-REPO-14.02
  it("allows a platform admin who is not an owner", () => {
    expect(
      canDeleteRepositoryRegistration(owned, {
        ...signedIn,
        isPlatformAdmin: true,
        username: "user-p",
      }),
    ).toBe(true);
  });

  // Verifies: WEB-REPO-14.03
  it("allows the registrant only while there are no owners", () => {
    const registrant = { ...signedIn, username: "user-a" };
    expect(canDeleteRepositoryRegistration(unowned, registrant)).toBe(true);
    expect(canDeleteRepositoryRegistration(owned, registrant)).toBe(false);
    expect(
      canDeleteRepositoryRegistration(unowned, {
        ...signedIn,
        username: "User-A",
      }),
    ).toBe(false);
  });

  // Verifies: WEB-REPO-14.04
  it("hides the action from any other user and from an empty username", () => {
    const other = { ...signedIn, username: "user-b" };
    expect(canDeleteRepositoryRegistration(owned, other)).toBe(false);
    expect(canDeleteRepositoryRegistration(unowned, other)).toBe(false);
    expect(
      canDeleteRepositoryRegistration(
        { owners: [], registrant: "" },
        { ...signedIn, username: "" },
      ),
    ).toBe(false);
  });

  // Verifies: WEB-REPO-14
  it("allows every delete in no-auth development mode", () => {
    expect(
      canDeleteRepositoryRegistration(owned, {
        isAuthDisabled: true,
        isPlatformAdmin: false,
        username: "",
      }),
    ).toBe(true);
  });
});

describe("repositoryDeleteConfirmationKind", () => {
  // Verifies: WEB-REPO-15.02
  it("needs one confirm action when nothing else stops", () => {
    expect(
      repositoryDeleteConfirmationKind({
        importedResources: noImports,
        verificationMode: "enforce",
      }),
    ).toBe("single");
  });

  // Verifies: WEB-REPO-15.01
  it("needs the typed path for imported resources", () => {
    expect(
      repositoryDeleteConfirmationKind({
        importedResources: { ...noImports, total: 3 },
        verificationMode: "observe",
      }),
    ).toBe("typed");
  });

  // Verifies: WEB-REPO-15
  it("needs the typed path when the impact is unknown", () => {
    expect(
      repositoryDeleteConfirmationKind({ verificationMode: "observe" }),
    ).toBe("typed");
  });

  // Verifies: WEB-REPO-15.04, WEB-REPO-15.05
  it("needs the typed path for linked CI trusts only in enforce", () => {
    const linked = { ...noImports, registeredCiTrusts: 2 };
    expect(
      repositoryDeleteConfirmationKind({
        importedResources: linked,
        verificationMode: "observe",
      }),
    ).toBe("single");
    expect(
      repositoryDeleteConfirmationKind({
        importedResources: linked,
        verificationMode: "enforce",
      }),
    ).toBe("typed");
  });

  // Verifies: WEB-REPO-15.06
  it("is refused when delete_refusal is present", () => {
    expect(
      repositoryDeleteConfirmationKind({
        importedResources: {
          ...noImports,
          deleteRefusal: "R1 is referenced by agent runtimes reviewer (ar-1).",
          total: 1,
        },
        verificationMode: "enforce",
      }),
    ).toBe("refused");
  });
});

describe("matchesRepositoryDeleteConfirmation", () => {
  // Verifies: WEB-REPO-15.01
  it("matches exactly after trimming surrounding whitespace", () => {
    const path = "openshift-online/hypershell";
    expect(matchesRepositoryDeleteConfirmation(path, path)).toBe(true);
    expect(matchesRepositoryDeleteConfirmation(`  ${path}\t`, path)).toBe(true);
    expect(
      matchesRepositoryDeleteConfirmation("OpenShift-Online/HyperShell", path),
    ).toBe(false);
    expect(
      matchesRepositoryDeleteConfirmation("openshift-online/ hypershell", path),
    ).toBe(false);
    expect(matchesRepositoryDeleteConfirmation("", path)).toBe(false);
  });
});

describe("repositoryRegistrationPath", () => {
  // Verifies: WEB-REPO-03, WEB-REPO-15
  it("uses forge_full_name, else the URL path", () => {
    expect(
      repositoryRegistrationPath({
        forgeFullName: "acme/app",
        url: "https://github.com/acme/old",
      }),
    ).toBe("acme/app");
    expect(
      repositoryRegistrationPath({
        forgeFullName: "",
        url: "https://github.com/acme/app",
      }),
    ).toBe("acme/app");
  });
});
