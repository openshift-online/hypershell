import { describe, expect, it } from "vitest";

import {
  parseRepositoryImportStatus,
  repositoryImportStatusSeverity,
} from "./repository-import-status";

describe("parseRepositoryImportStatus", () => {
  // Verifies: WEB-REPO-17.01
  it("returns no line for an empty value", () => {
    expect(parseRepositoryImportStatus("")).toEqual([]);
  });

  // Verifies: WEB-REPO-17.02
  it("recognizes an account line", () => {
    const line =
      'PlatformServiceAccount/ci-bot: invalid_owner: spec.owners entry "ghost" is not a user in the realm directory';
    expect(parseRepositoryImportStatus(line)).toEqual([
      {
        detail:
          'spec.owners entry "ghost" is not a user in the realm directory',
        kind: "PlatformServiceAccount",
        line,
        name: "ci-bot",
        reason: "invalid_owner",
        reasonKey: "invalid_owner",
        recognized: true,
        severity: "warning",
      },
    ]);
  });

  // Verifies: WEB-REPO-17.03
  it("recognizes a phase line and keeps the order of several lines", () => {
    const value = [
      "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)",
      "PlatformServiceAccount/ci-bot: invalid_manifest: spec.owners is required",
    ].join("\n");
    const problems = parseRepositoryImportStatus(value);
    expect(problems).toHaveLength(2);
    expect(problems[0]).toEqual({
      detail: "list CI providers failed (DeadlineExceeded)",
      kind: "PlatformServiceAccount",
      line:
        "PlatformServiceAccount: import_error: list CI providers failed (DeadlineExceeded)",
      reason: "import_error",
      reasonKey: "import_error_call",
      recognized: true,
      severity: "danger",
    });
    expect(problems[1]).toMatchObject({
      name: "ci-bot",
      reason: "invalid_manifest",
      reasonKey: "invalid_manifest",
      severity: "warning",
    });
  });

  // Verifies: WEB-REPO-17.04
  it("recognizes a content line with a detail that contains ': '", () => {
    const value =
      'Repository: import_error: fetch failed at 4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39: no files found under import path ".hypershell" in acme/app@[redacted]';
    expect(parseRepositoryImportStatus(value)).toEqual([
      {
        detail:
          'fetch failed at 4f2a9c1e8b7d6a5f4e3d2c1b0a9f8e7d6c5b4a39: no files found under import path ".hypershell" in acme/app@[redacted]',
        kind: "Repository",
        line: value,
        reason: "import_error",
        reasonKey: "import_error_content",
        recognized: true,
        severity: "danger",
      },
    ]);
  });

  it("gives a named Repository subject the call explanation", () => {
    const value = "Repository/app: import_error: failed";
    expect(parseRepositoryImportStatus(value)).toEqual([
      expect.objectContaining({ reasonKey: "import_error_call" }),
    ]);
  });

  it("removes one carriage return and skips blank lines", () => {
    const value =
      "\r\nPlatformServiceAccount/a: name_taken: taken\r\n   \n\t\r\nPlatformServiceAccount/b: prune_refused: kept\r\r\n";
    const problems = parseRepositoryImportStatus(value);
    expect(problems.map((problem) => problem.line)).toEqual([
      "PlatformServiceAccount/a: name_taken: taken",
      "PlatformServiceAccount/b: prune_refused: kept\r",
    ]);
    expect(problems[0]).toMatchObject({ detail: "taken", recognized: true });
    expect(problems[1]).toMatchObject({ detail: "kept\r", recognized: true });
  });

  it("maps each known reason to its own key", () => {
    for (const reason of [
      "event_not_allowed",
      "field_not_supported_by_provider",
      "foreign_repository",
      "invalid_content",
      "invalid_manifest",
      "invalid_owner",
      "name_taken",
      "not_default_branch_root",
      "prune_refused",
      "repository_not_verified",
    ]) {
      const value = `PlatformServiceAccount/a: ${reason}: d`;
      expect(parseRepositoryImportStatus(value)).toEqual([
        expect.objectContaining({ reasonKey: reason }),
      ]);
    }
  });

  // Verifies: WEB-REPO-17.05
  it("keeps a reason that the console does not know as a warning", () => {
    const value =
      "PlatformServiceAccount/ci-bot: quota_exceeded: too many accounts";
    expect(parseRepositoryImportStatus(value)).toEqual([
      expect.objectContaining({
        reason: "quota_exceeded",
        reasonKey: "unknown",
        recognized: true,
        severity: "warning",
      }),
    ]);
    const ownKey = "PlatformServiceAccount/a: constructor: x";
    expect(parseRepositoryImportStatus(ownKey)).toEqual([
      expect.objectContaining({ reasonKey: "unknown" }),
    ]);
  });

  // Verifies: WEB-REPO-17.05
  it.each([
    ["no subject", "import paused by an operator"],
    ["a subject with white space", "Platform Service: invalid_owner: x"],
    ["a name with white space", "PlatformServiceAccount/ci bot: name_taken: x"],
    ["an empty name", "PlatformServiceAccount/: name_taken: x"],
    ["a name with a slash", "PlatformServiceAccount/a/b: name_taken: x"],
    ["a kind that starts with a digit", "9Account: name_taken: x"],
    ["an upper-case reason", "PlatformServiceAccount/a: Invalid_Owner: x"],
    ["a reason that starts with a digit", "PlatformServiceAccount/a: 1bad: x"],
    ["an empty detail", "PlatformServiceAccount/a: invalid_owner: "],
    ["no detail separator", "PlatformServiceAccount/a: invalid_owner"],
    ["a colon with no space", "PlatformServiceAccount/a:invalid_owner: x"],
  ])("keeps a line with %s whole as an unrecognized warning", (_, line) => {
    expect(parseRepositoryImportStatus(line)).toEqual([
      { line, recognized: false, severity: "warning" },
    ]);
  });
});

describe("repositoryImportStatusSeverity", () => {
  // Verifies: WEB-REPO-18.01, WEB-REPO-18.02
  it("is the highest severity of the lines", () => {
    const refusal = "PlatformServiceAccount/a: name_taken: d";
    const withError = `unrecognized\n${refusal}\nRepository: import_error: d`;
    expect(repositoryImportStatusSeverity([])).toBeUndefined();
    const refusals = parseRepositoryImportStatus(refusal);
    expect(repositoryImportStatusSeverity(refusals)).toBe("warning");
    const errors = parseRepositoryImportStatus(withError);
    expect(repositoryImportStatusSeverity(errors)).toBe("danger");
  });
});
