import { describe, expect, it } from "vitest";

import {
  buildRegistrationFileLinks,
  buildRepositorySourceLinks,
  encodeForgeComponent,
  encodeForgePath,
  type RepositoryLinkContext,
  repositoryImportRoot,
} from "./repository-source-links";

const commit = "0123456789abcdef0123456789abcdef01234567";
const base = "https://github.com/openshift-online/hypershell";

const repository: RepositoryLinkContext = {
  forgeDefaultBranch: "main",
  forgeFullName: "openshift-online/hypershell",
  importPath: "",
  importSource: "verified_commit",
  provider: "github",
  url: "https://github.com/openshift-online/hypershell",
  verifiedCommitSha: "",
};

const forgejoRepository: RepositoryLinkContext = {
  ...repository,
  forgeFullName: "acme/app",
  provider: "forgejo",
  url: "https://forge.example.test/acme/app",
};

describe("repository source links", () => {
  // Verifies: WEB-UIEX-10.01
  it("links the declaring file at the imported commit and on the default branch", () => {
    expect(
      buildRepositorySourceLinks(repository, {
        sourceCommitSha: commit,
        sourcePath: ".hypershell/base/platform/fullsend-hosted-psa.yaml",
      }),
    ).toEqual({
      editUrl: `${base}/edit/main/.hypershell/base/platform/fullsend-hosted-psa.yaml`,
      kind: "file",
      path: ".hypershell/base/platform/fullsend-hosted-psa.yaml",
      viewUrl: `${base}/blob/${commit}/.hypershell/base/platform/fullsend-hosted-psa.yaml`,
    });
  });

  // Verifies: WEB-UIEX-10.02
  it("falls back to the tree of the import root when no file declares the resource", () => {
    expect(
      buildRepositorySourceLinks(repository, {
        sourceCommitSha: commit,
        sourcePath: "",
      }),
    ).toEqual({
      importRoot: ".hypershell",
      kind: "import_root",
      viewUrl: `${base}/tree/${commit}/.hypershell`,
    });
  });

  // Verifies: WEB-UIEX-10.02
  it("uses the import path as the import root of a legacy import", () => {
    const legacy: RepositoryLinkContext = {
      ...repository,
      importPath: "deploy/hypershell",
      importSource: "legacy",
    };

    expect(repositoryImportRoot(legacy)).toBe("deploy/hypershell");
    expect(repositoryImportRoot(repository)).toBe(".hypershell");
    expect(
      buildRepositorySourceLinks(legacy, {
        sourceCommitSha: commit,
        sourcePath: "",
      }),
    ).toEqual({
      importRoot: "deploy/hypershell",
      kind: "import_root",
      viewUrl: `${base}/tree/${commit}/deploy/hypershell`,
    });
  });

  // Verifies: WEB-UIEX-10.02
  it("uses .hypershell for a legacy import path that is empty or only slashes", () => {
    for (const importPath of ["", "/", "//"]) {
      expect(
        repositoryImportRoot({
          ...repository,
          importPath,
          importSource: "legacy",
        }),
      ).toBe(".hypershell");
    }
    expect(
      repositoryImportRoot({
        ...repository,
        importPath: "/deploy/hypershell/",
        importSource: "legacy",
      }),
    ).toBe("deploy/hypershell");
  });

  // Verifies: WEB-UIEX-10.04
  it("builds no link from a path with an empty, dot, or dot-dot segment or a backslash", () => {
    const unsafe = [
      "../x.yaml",
      ".hypershell/../../x.yaml",
      "./x.yaml",
      ".hypershell//x.yaml",
      ".hypershell/..",
      "a\\b.yaml",
    ];
    for (const path of unsafe) {
      expect(
        buildRepositorySourceLinks(repository, {
          sourceCommitSha: commit,
          sourcePath: path,
        }),
      ).toEqual({ kind: "none" });
      expect(
        buildRepositorySourceLinks(
          { ...repository, importPath: path, importSource: "legacy" },
          { sourceCommitSha: commit, sourcePath: "" },
        ),
      ).toEqual({ kind: "none" });
      expect(
        buildRepositorySourceLinks(
          { ...repository, forgeDefaultBranch: path },
          { sourceCommitSha: commit, sourcePath: ".hypershell/a.yaml" },
        ),
      ).toEqual({
        editUrl: null,
        kind: "file",
        path: ".hypershell/a.yaml",
        viewUrl: `${base}/blob/${commit}/.hypershell/a.yaml`,
      });
      expect(
        buildRegistrationFileLinks({
          forgeDefaultBranch: path,
          forgeFullName: "openshift-online/hypershell",
          verifiedCommitSha: "",
        }),
      ).toEqual({
        editUrl: null,
        newFileUrl: null,
        viewAtVerifiedCommitUrl: null,
        viewUrl: null,
      });
    }
  });

  // Verifies: WEB-UIEX-10.04
  it("builds no link for a github repository on another host", () => {
    for (const forgeFullName of ["", "acme/app"]) {
      expect(
        buildRepositorySourceLinks(
          { ...repository, forgeFullName, url: "https://example.com/acme/app" },
          { sourceCommitSha: commit, sourcePath: ".hypershell/a.yaml" },
        ),
      ).toEqual({ kind: "none" });
    }
  });

  // Verifies: WEB-UIEX-10.04
  it("builds no link for an unknown provider", () => {
    expect(
      buildRepositorySourceLinks(
        { ...repository, provider: "gitlab" },
        { sourceCommitSha: commit, sourcePath: ".hypershell/a.yaml" },
      ),
    ).toEqual({ kind: "none" });
    expect(
      buildRepositorySourceLinks(
        { ...repository, provider: "gitlab" },
        { sourceCommitSha: commit, sourcePath: "" },
      ),
    ).toEqual({ kind: "none" });
  });

  // Verifies: WEB-UIEX-10.04
  it("encodes each path segment of the source path", () => {
    expect(
      buildRepositorySourceLinks(repository, {
        sourceCommitSha: commit,
        sourcePath: ".hypershell/my file#1.yaml",
      }),
    ).toEqual({
      editUrl: `${base}/edit/main/.hypershell/my%20file%231.yaml`,
      kind: "file",
      path: ".hypershell/my file#1.yaml",
      viewUrl: `${base}/blob/${commit}/.hypershell/my%20file%231.yaml`,
    });
  });

  // Verifies: WEB-UIEX-10.04
  it("builds no link from a repository path that is not owner and name", () => {
    expect(
      buildRepositorySourceLinks(
        { ...repository, forgeFullName: "acme" },
        { sourceCommitSha: commit, sourcePath: ".hypershell/a.yaml" },
      ),
    ).toEqual({ kind: "none" });
    expect(
      buildRepositorySourceLinks(
        { ...repository, forgeFullName: "", url: "not a url" },
        { sourceCommitSha: commit, sourcePath: ".hypershell/a.yaml" },
      ),
    ).toEqual({ kind: "none" });
  });

  // Verifies: WEB-UIEX-10
  it("takes the repository path from the url when the full name is empty", () => {
    expect(
      buildRepositorySourceLinks(
        {
          ...repository,
          forgeFullName: "",
          url: "https://github.com/acme/app.git",
        },
        { sourceCommitSha: commit, sourcePath: ".hypershell/a.yaml" },
      ),
    ).toMatchObject({
      kind: "file",
      viewUrl: `https://github.com/acme/app/blob/${commit}/.hypershell/a.yaml`,
    });
  });

  // Verifies: WEB-UIEX-10
  it("views the file on the default branch when the commit is not a full sha", () => {
    for (const sourceCommitSha of ["", "abc123"]) {
      expect(
        buildRepositorySourceLinks(
          { ...repository, forgeDefaultBranch: "release/2.x" },
          { sourceCommitSha, sourcePath: ".hypershell/a.yaml" },
        ),
      ).toEqual({
        editUrl: `${base}/edit/release/2.x/.hypershell/a.yaml`,
        kind: "file",
        path: ".hypershell/a.yaml",
        viewUrl: `${base}/blob/release/2.x/.hypershell/a.yaml`,
      });
    }
    expect(
      buildRepositorySourceLinks(repository, {
        sourceCommitSha: "",
        sourcePath: "",
      }),
    ).toEqual({
      importRoot: ".hypershell",
      kind: "import_root",
      viewUrl: `${base}/tree/main/.hypershell`,
    });
  });

  // Verifies: WEB-UIEX-10
  it("omits the edit link without a default branch and builds none without any ref", () => {
    const noBranch: RepositoryLinkContext = {
      ...repository,
      forgeDefaultBranch: "",
    };

    expect(
      buildRepositorySourceLinks(noBranch, {
        sourceCommitSha: commit,
        sourcePath: ".hypershell/a.yaml",
      }),
    ).toEqual({
      editUrl: null,
      kind: "file",
      path: ".hypershell/a.yaml",
      viewUrl: `${base}/blob/${commit}/.hypershell/a.yaml`,
    });
    expect(
      buildRepositorySourceLinks(noBranch, {
        sourceCommitSha: "",
        sourcePath: ".hypershell/a.yaml",
      }),
    ).toEqual({ kind: "none" });
    expect(
      buildRepositorySourceLinks(noBranch, {
        sourceCommitSha: "",
        sourcePath: "",
      }),
    ).toEqual({ kind: "none" });
  });

  // Verifies: WEB-UIEX-10
  it("builds the forgejo commit, branch, and edit forms", () => {
    expect(
      buildRepositorySourceLinks(forgejoRepository, {
        sourceCommitSha: commit,
        sourcePath: ".hypershell/a.yaml",
      }),
    ).toEqual({
      editUrl:
        "https://forge.example.test/acme/app/_edit/main/.hypershell/a.yaml",
      kind: "file",
      path: ".hypershell/a.yaml",
      viewUrl: `https://forge.example.test/acme/app/src/commit/${commit}/.hypershell/a.yaml`,
    });
    expect(
      buildRepositorySourceLinks(forgejoRepository, {
        sourceCommitSha: "",
        sourcePath: ".hypershell/a.yaml",
      }),
    ).toMatchObject({
      viewUrl:
        "https://forge.example.test/acme/app/src/branch/main/.hypershell/a.yaml",
    });
    expect(
      buildRepositorySourceLinks(forgejoRepository, {
        sourceCommitSha: commit,
        sourcePath: "",
      }),
    ).toEqual({
      importRoot: ".hypershell",
      kind: "import_root",
      viewUrl: `https://forge.example.test/acme/app/src/commit/${commit}/.hypershell`,
    });
    expect(
      buildRepositorySourceLinks(forgejoRepository, {
        sourceCommitSha: "",
        sourcePath: "",
      }),
    ).toEqual({
      importRoot: ".hypershell",
      kind: "import_root",
      viewUrl:
        "https://forge.example.test/acme/app/src/branch/main/.hypershell",
    });
  });

  // Verifies: WEB-UIEX-10
  it("builds no forgejo link for a url that is not https or has user information", () => {
    for (const url of [
      "http://forge.example.test/acme/app",
      "https://user:secret@forge.example.test/acme/app",
    ]) {
      expect(
        buildRepositorySourceLinks(
          { ...forgejoRepository, url },
          { sourceCommitSha: commit, sourcePath: ".hypershell/a.yaml" },
        ),
      ).toEqual({ kind: "none" });
    }
  });

  // Verifies: WEB-UIEX-10
  it("writes Encode and Path of PLAT-DATA-45", () => {
    expect(encodeForgeComponent("a-b_c.d~e")).toBe("a-b_c.d~e");
    expect(encodeForgeComponent(".hypershell/registration.yaml")).toBe(
      ".hypershell%2Fregistration.yaml",
    );
    expect(encodeForgeComponent("é ?")).toBe("%C3%A9%20%3F");
    expect(encodeForgePath("release/2.x")).toBe("release/2.x");
    expect(encodeForgePath("a b/c#d")).toBe("a%20b/c%23d");
  });
});

describe("registration file links", () => {
  // Verifies: PLAT-DATA-45.02
  it("views and edits the registration file on the default branch", () => {
    expect(
      buildRegistrationFileLinks({
        forgeDefaultBranch: "release/2.x",
        forgeFullName: "acme/app",
        verifiedCommitSha: "",
      }),
    ).toEqual({
      editUrl:
        "https://github.com/acme/app/edit/release/2.x/.hypershell/registration.yaml",
      newFileUrl: null,
      viewAtVerifiedCommitUrl: null,
      viewUrl:
        "https://github.com/acme/app/blob/release/2.x/.hypershell/registration.yaml",
    });
  });

  // Verifies: PLAT-DATA-45.10
  it("views the registration file at the verified commit", () => {
    expect(
      buildRegistrationFileLinks({
        forgeDefaultBranch: "main",
        forgeFullName: "acme/app",
        verifiedCommitSha: commit,
      }),
    ).toEqual({
      editUrl:
        "https://github.com/acme/app/edit/main/.hypershell/registration.yaml",
      newFileUrl: null,
      viewAtVerifiedCommitUrl: `https://github.com/acme/app/blob/${commit}/.hypershell/registration.yaml`,
      viewUrl:
        "https://github.com/acme/app/blob/main/.hypershell/registration.yaml",
    });
    expect(
      buildRegistrationFileLinks({
        forgeDefaultBranch: "",
        forgeFullName: "acme/app",
        verifiedCommitSha: commit,
      }),
    ).toEqual({
      editUrl: null,
      newFileUrl: null,
      viewAtVerifiedCommitUrl: `https://github.com/acme/app/blob/${commit}/.hypershell/registration.yaml`,
      viewUrl: null,
    });
  });

  // Verifies: PLAT-DATA-45.01
  it("builds the new-file link with the encoded file content and commit message", () => {
    const fileContent = [
      "apiVersion: hypershell.redhat.io/v1",
      "kind: RepositoryRegistration",
      "spec:",
      "  registrations:",
      '    - instance: "https://api.hyp0.infra.hypershell.app"',
      "      repository_id: 123456789",
      '      challenge: "hsrc_abc"',
      '      owners: ["user-a"]',
      "",
    ].join("\n");

    const links = buildRegistrationFileLinks({
      forgeDefaultBranch: "main",
      forgeFullName: "acme/app",
      newFile: {
        commitMessage:
          "Register with HyperShell instance https://api.hyp0.infra.hypershell.app (hsreg-r1)",
        fileContent,
      },
      verifiedCommitSha: "",
    });

    expect(links.newFileUrl).toBe(
      "https://github.com/acme/app/new/main?filename=.hypershell%2Fregistration.yaml&value=apiVersion%3A%20hypershell.redhat.io%2Fv1%0Akind%3A%20RepositoryRegistration%0Aspec%3A%0A%20%20registrations%3A%0A%20%20%20%20-%20instance%3A%20%22https%3A%2F%2Fapi.hyp0.infra.hypershell.app%22%0A%20%20%20%20%20%20repository_id%3A%20123456789%0A%20%20%20%20%20%20challenge%3A%20%22hsrc_abc%22%0A%20%20%20%20%20%20owners%3A%20%5B%22user-a%22%5D%0A&message=Register%20with%20HyperShell%20instance%20https%3A%2F%2Fapi.hyp0.infra.hypershell.app%20%28hsreg-r1%29",
    );
    expect(links.editUrl).toBe(
      "https://github.com/acme/app/edit/main/.hypershell/registration.yaml",
    );
    expect(links.viewAtVerifiedCommitUrl).toBeNull();
  });

  // Verifies: PLAT-DATA-45
  it("builds no link for a full name that is not owner and name", () => {
    expect(
      buildRegistrationFileLinks({
        forgeDefaultBranch: "main",
        forgeFullName: "acme",
        verifiedCommitSha: commit,
      }),
    ).toEqual({
      editUrl: null,
      newFileUrl: null,
      viewAtVerifiedCommitUrl: null,
      viewUrl: null,
    });
  });
});
