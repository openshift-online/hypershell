import { externalLinkUrls } from "@openshift-online/hypershell-gateway-management-ui";

import type { RepositoryRegistration } from "./repository-registration-types";

/*
 * Registration guidance of PLAT-DATA-45 (WEB-REPO-06). One function chooses the
 * guidance kind and builds the file content, the entry, the commit message,
 * the new-file link, and the edit link from the `Repository` representation and
 * the signed-in username. It has no React dependency, and its output is data:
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
  editLink: string | null;
  entry: string | null;
  fileContent: string | null;
  kind: RegistrationGuidanceKind;
  newFileLink: string | null;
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
>;

export const registrationFilePath = ".hypershell/registration.yaml";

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

const utf8 = new TextEncoder();

function isUnreserved(byte: number): boolean {
  return (
    (byte >= 0x41 && byte <= 0x5a) ||
    (byte >= 0x61 && byte <= 0x7a) ||
    (byte >= 0x30 && byte <= 0x39) ||
    byte === 0x2d ||
    byte === 0x2e ||
    byte === 0x5f ||
    byte === 0x7e
  );
}

/**
 * `Encode(v)` of PLAT-DATA-45: each UTF-8 byte other than an RFC 3986
 * unreserved character as `%` and two uppercase hexadecimal digits.
 */
export function encodeGuidanceComponent(value: string): string {
  let out = "";
  for (const byte of utf8.encode(value)) {
    out += isUnreserved(byte)
      ? String.fromCharCode(byte)
      : `%${byte.toString(16).toUpperCase().padStart(2, "0")}`;
  }
  return out;
}

/** `Path(v)` of PLAT-DATA-45: each `/`-separated segment encoded. */
export function encodeGuidancePath(value: string): string {
  return value.split("/").map(encodeGuidanceComponent).join("/");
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
    return guidanceWithoutFile("verified");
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
  const repositoryPath = encodeGuidancePath(repository.forgeFullName);
  const branchPath = encodeGuidancePath(repository.forgeDefaultBranch);
  const newFileLink =
    `${externalLinkUrls.gitHub}${repositoryPath}/new/${branchPath}` +
    `?filename=${encodeGuidanceComponent(registrationFilePath)}` +
    `&value=${encodeGuidanceComponent(fileContent)}` +
    `&message=${encodeGuidanceComponent(commitMessage)}`;
  const editLink = `${externalLinkUrls.gitHub}${repositoryPath}/edit/${branchPath}/${registrationFilePath}`;
  return {
    commitMessage,
    editLink,
    entry,
    fileContent,
    kind: changeFileReasons.has(reason) ? "change_file" : "add_file",
    newFileLink,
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
