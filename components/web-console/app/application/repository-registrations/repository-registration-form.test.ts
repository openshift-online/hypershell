import { describe, expect, it } from "vitest";

import {
  normalizeRepositoryUrl,
  repositoryRegistrationCreateRequest,
  repositoryUrlPath,
} from "./repository-registration-form";

// The cases of components/api-server/pkg/repourl and components/cli/pkg/repourl
// (PLAT-DATA-10, "Accepted URL forms" and "Normalized URL").
const accepted: readonly (readonly [string, string])[] = [
  [
    "https://github.com/openshift-online/hypershell",
    "https://github.com/openshift-online/hypershell",
  ],
  [
    "https://GitHub.com/OpenShift-Online/HyperShell.git/",
    "https://github.com/OpenShift-Online/HyperShell",
  ],
  ["HTTPS://github.com/acme/app", "https://github.com/acme/app"],
  ["https://github.com/acme/app//", "https://github.com/acme/app"],
  ["https://github.com/acme/app.git.git", "https://github.com/acme/app.git"],
  [
    "https://gitlab.example.com/group/sub/app",
    "https://gitlab.example.com/group/sub/app",
  ],
  [
    "https://git.example.com:8443/acme/app",
    "https://git.example.com:8443/acme/app",
  ],
  ["  https://github.com/acme/app  ", "https://github.com/acme/app"],
  [
    "git@github.com:openshift-online/hypershell.git",
    "https://github.com/openshift-online/hypershell",
  ],
  ["git@GitHub.com:acme/app.git", "https://github.com/acme/app"],
  [" git@GitHub.com:acme/app.git ", "https://github.com/acme/app"],
  ["git@github.com:acme/app", "https://github.com/acme/app"],
];

const refused: readonly string[] = [
  "http://github.com/acme/app",
  "ssh://git@github.com/acme/app.git",
  "https://token@github.com/acme/app",
  "https://user:pw@github.com/acme/app",
  "https://github.com",
  "https://github.com/",
  "https://github.com/acme",
  "https://github.com/acme.git",
  "https://github.com/acme/app?ref=main",
  "https://github.com/acme/app?",
  "https://github.com/acme/app#readme",
  "https://github.com/acme/app#",
  "https://github.com/acme//app",
  "https://github.com/acme/../app",
  "https://github.com/acme/%61pp",
  "https://github.com./acme/app",
  "https://github.com/acme/.git.git",
  // A URL with no host.
  "https:" + "///acme/app",
  "https:github.com/acme/app",
  "https://github.com/acme/my app",
  "https://git hub.com/acme/app",
  "https://github.com/acme/app\u0000",
  "git@:acme/app",
  "git@github.com:acme",
  "git@github.com:/acme/app",
  "git@github.com:acme/app?x=1",
  "git@github.com/acme/app",
  "",
  "acme/app",
  "u",
];

describe("register form functions", () => {
  // Verifies: WEB-REPO-12, WEB-REPO-11
  it.each(accepted)("normalizes %j", (raw, normalized) => {
    expect(normalizeRepositoryUrl(raw)).toBe(normalized);
  });

  // Verifies: WEB-REPO-12, WEB-REPO-12.03, WEB-REPO-11
  it.each(refused)("refuses %j", (raw) => {
    expect(normalizeRepositoryUrl(raw)).toBeNull();
  });

  // Verifies: WEB-REPO-12
  it("does not refuse a host other than github.com", () => {
    expect(normalizeRepositoryUrl("https://gitlab.com/acme/app")).toBe(
      "https://gitlab.com/acme/app",
    );
  });

  // Verifies: WEB-REPO-12
  it("takes the repository path without the leading slash", () => {
    expect(repositoryUrlPath("https://github.com/acme/app")).toBe("acme/app");
    expect(repositoryUrlPath("https://gitlab.example.com/group/sub/app")).toBe(
      "group/sub/app",
    );
  });

  // Verifies: WEB-REPO-12, WEB-REPO-12.04, WEB-REPO-11
  it("builds the request with the normalized URL and the default name", () => {
    expect(
      repositoryRegistrationCreateRequest({
        name: "",
        url: " git@GitHub.com:acme/app.git ",
      }),
    ).toEqual({
      name: "acme/app",
      provider: "github",
      url: "https://github.com/acme/app",
    });
    expect(
      repositoryRegistrationCreateRequest({
        name: "  App repo  ",
        url: "https://github.com/acme/app",
      }),
    ).toEqual({
      name: "App repo",
      provider: "github",
      url: "https://github.com/acme/app",
    });
    expect(
      repositoryRegistrationCreateRequest({
        name: "App",
        url: "https://github.com/acme",
      }),
    ).toBeNull();
  });
});
