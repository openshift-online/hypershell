import { buildRegistrationFileLinks } from "@openshift-online/hypershell-gateway-management-ui";

import type { RepositoryRegistration } from "./repository-registration-types";

/*
 * Registration guidance of PLAT-DATA-45 (WEB-REPO-06). One function chooses the
 * guidance kind and builds the file content, the entry, and the commit message
 * from the `Repository` representation and the signed-in username. It takes the
 * new-file, edit, and view links of the registration file from the shared link
 * function (WEB-UIEX-10). It has no React dependency, and its output is data:
 * it is never localized and never enters a probe, log, URL, or query key.
 */

export type RegistrationGuidanceKind =
  | "add_file"
  | "change_file"
  | "closed"
  | "disabled"
  | "hidden"
  | "not_read_yet"
  | "repository_problem"
  | "verified";

export interface RegistrationGuidance {
  commitMessage: string | null;
  /** The edit link of Add the file and Change the file (PLAT-DATA-45). */
  editLink: string | null;
  entry: string | null;
  fileContent: string | null;
  kind: RegistrationGuidanceKind;
  newFileLink: string | null;
  /**
   * The edit link of the kind Verified, on the default branch, where the
   * owners change (PLAT-DATA-45, "View link"). A field of its own, because the
   * shared golden cases keep `editLink` null for every kind other than Add and
   * Change the file.
   */
  verifiedEditLink: string | null;
  /**
   * The view link of the kind Verified: the file at `verified_commit_sha`
   * (PLAT-DATA-45, "View link").
   */
  verifiedViewLink: string | null;
  /**
   * The view link of Add the file and Change the file: the file on the
   * default branch, shown with each edit link (PLAT-DATA-45, "View link").
   */
  viewLink: string | null;
}

/** The input fields that PLAT-DATA-45 reads. */
export type RegistrationGuidanceInput = Pick<
  RepositoryRegistration,
  | "challenge"
  | "challengeId"
  | "forgeDefaultBranch"
  | "forgeFullName"
  | "forgeRepositoryId"
  | "instanceUrl"
  | "owners"
  | "registrant"
  | "verificationReason"
  | "verificationState"
  | "verifiedCommitSha"
>;

export { registrationFilePath } from "@openshift-online/hypershell-gateway-management-ui";

/** Reasons that no file change can fix (PLAT-DATA-45, step 4). */
const repositoryProblemReasons: ReadonlySet<string> = new Set([
  "RepositoryHostNotSupported",
  "RepositoryNotPublic",
  "RepositoryNotFound",
  "RepositoryOwnerChanged",
  "RepositoryAlreadyVerified",
]);

/** A `forge_repository_id` that may be written into the file (step 6). */
const decimalDigits = /^[0-9]+$/u;

/** Reasons whose file exists and does not verify (PLAT-DATA-45, step 7). */
const changeFileReasons: ReadonlySet<string> = new Set([
  "InvalidRegistrationFile",
  "RegistrationEntryMismatch",
  "NoValidOwner",
]);

function hex4(codePoint: number): string {
  return codePoint.toString(16).toUpperCase().padStart(4, "0");
}

/**
 * A YAML double-quoted scalar (PLAT-DATA-45, "File content"): `\` as `\\`,
 * `"` as `\"`, U+0000 to U+001F, U+007F to U+009F, U+2028, and U+2029 as
 * `\uXXXX`, and every other character as itself.
 */
export function yamlDoubleQuoted(value: string): string {
  let out = '"';
  for (const character of value) {
    const codePoint = character.codePointAt(0) ?? 0;
    if (character === "\\") {
      out += "\\\\";
    } else if (character === '"') {
      out += '\\"';
    } else if (
      codePoint <= 0x1f ||
      (codePoint >= 0x7f && codePoint <= 0x9f) ||
      codePoint === 0x2028 ||
      codePoint === 0x2029
    ) {
      out += `\\u${hex4(codePoint)}`;
    } else {
      out += character;
    }
  }
  return `${out}"`;
}

/** The owners of the entry (PLAT-DATA-45, "Owners of the entry"). */
export function registrationEntryOwners(
  repository: Pick<RepositoryRegistration, "owners" | "registrant">,
  username: string,
): readonly string[] {
  if (repository.owners.length > 0) {
    return repository.owners;
  }
  if (repository.registrant !== "") {
    return [repository.registrant];
  }
  return username === "" ? [] : [username];
}

function guidanceWithoutFile(
  kind: RegistrationGuidanceKind,
): RegistrationGuidance {
  return {
    commitMessage: null,
    editLink: null,
    entry: null,
    fileContent: null,
    kind,
    newFileLink: null,
    verifiedEditLink: null,
    verifiedViewLink: null,
    viewLink: null,
  };
}

/**
 * The guidance kind Verified: the view link at `verified_commit_sha` and, when
 * the default branch is known, the edit link where the owners change
 * (PLAT-DATA-45, "View link").
 */
function verifiedGuidance(
  repository: RegistrationGuidanceInput,
): RegistrationGuidance {
  const links = buildRegistrationFileLinks({
    forgeDefaultBranch: repository.forgeDefaultBranch,
    forgeFullName: repository.forgeFullName,
    verifiedCommitSha: repository.verifiedCommitSha,
  });
  const verifiedViewLink = links.viewAtVerifiedCommitUrl;
  return {
    ...guidanceWithoutFile("verified"),
    verifiedEditLink: verifiedViewLink === null ? null : links.editUrl,
    verifiedViewLink,
  };
}

/**
 * Chooses the guidance kind by the first row of PLAT-DATA-45 "Guidance kind"
 * that holds, and builds the file guidance for Add the file and Change the
 * file. An entry that needs the signed-in username when there is none (for
 * example in no-auth development mode) gets the guidance kind Hidden
 * (WEB-REPO-06).
 */
export function buildRegistrationGuidance(
  repository: RegistrationGuidanceInput,
  username: string,
): RegistrationGuidance {
  const state = repository.verificationState;
  const reason = repository.verificationReason;
  if (state === "Verified") {
    return verifiedGuidance(repository);
  }
  if (state === "Superseded" || state === "Expired") {
    return guidanceWithoutFile("closed");
  }
  if (repository.instanceUrl === "") {
    return guidanceWithoutFile("disabled");
  }
  if (
    repositoryProblemReasons.has(reason) ||
    (reason === "RepositoryUrlNotCanonical" &&
      repository.forgeRepositoryId === "")
  ) {
    return guidanceWithoutFile("repository_problem");
  }
  const challenge = repository.challenge;
  if (challenge === undefined || challenge === "") {
    return guidanceWithoutFile("hidden");
  }
  // A forge_repository_id that is not decimal digits is never written into
  // the file (PLAT-DATA-45, step 6).
  if (
    !decimalDigits.test(repository.forgeRepositoryId) ||
    repository.forgeFullName === "" ||
    repository.forgeDefaultBranch === ""
  ) {
    return guidanceWithoutFile("not_read_yet");
  }
  const owners = registrationEntryOwners(repository, username);
  if (owners.length === 0) {
    return guidanceWithoutFile("hidden");
  }

  const entry =
    `    - instance: ${yamlDoubleQuoted(repository.instanceUrl)}\n` +
    `      repository_id: ${repository.forgeRepositoryId}\n` +
    `      challenge: ${yamlDoubleQuoted(challenge)}\n` +
    `      owners: [${owners.map(yamlDoubleQuoted).join(", ")}]\n`;
  const fileContent =
    "apiVersion: hypershell.redhat.io/v1\n" +
    "kind: RepositoryRegistration\n" +
    "spec:\n" +
    "  registrations:\n" +
    entry;
  const commitMessage = `Register with HyperShell instance ${repository.instanceUrl} (${repository.challengeId})`;
  const links = buildRegistrationFileLinks({
    forgeDefaultBranch: repository.forgeDefaultBranch,
    forgeFullName: repository.forgeFullName,
    newFile: { commitMessage, fileContent },
    verifiedCommitSha: repository.verifiedCommitSha,
  });
  return {
    commitMessage,
    editLink: links.editUrl,
    entry,
    fileContent,
    kind: changeFileReasons.has(reason) ? "change_file" : "add_file",
    newFileLink: links.newFileUrl,
    verifiedEditLink: null,
    verifiedViewLink: null,
    viewLink: links.viewUrl,
  };
}

/** States that accept a verification request (PLAT-DATA-43, PLAT-DATA-45). */
export function acceptsVerificationRequest(
  repository: Pick<RepositoryRegistration, "instanceUrl" | "verificationState">,
): boolean {
  return (
    (repository.verificationState === "Pending" ||
      repository.verificationState === "Unverified") &&
    repository.instanceUrl !== ""
  );
}

export interface VerificationRequester {
  /** No-auth development mode, which has no session (WEB-REPO-07). */
  isAuthDisabled: boolean;
  isPlatformAdmin: boolean;
  username: string;
}

/**
 * Whether the console offers Verify now (WEB-REPO-07): a `Pending` or
 * `Unverified` registration with a non-empty `instance_url`, for its
 * registrant, an owner, a `platform:admin`, or no-auth development mode.
 */
export function canRequestVerification(
  repository: Pick<
    RepositoryRegistration,
    "instanceUrl" | "owners" | "registrant" | "verificationState"
  >,
  requester: VerificationRequester,
): boolean {
  if (!acceptsVerificationRequest(repository)) {
    return false;
  }
  if (requester.isAuthDisabled || requester.isPlatformAdmin) {
    return true;
  }
  const username = requester.username;
  return (
    username !== "" &&
    (repository.registrant === username || repository.owners.includes(username))
  );
}
