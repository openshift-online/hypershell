import {
  buildRepositorySourceLinks,
  type RepositoryLinkContext,
  type RepositorySourceLinks,
} from "@openshift-online/hypershell-gateway-management-ui";

import type {
  RepositoryDeleteConfirmationKind,
  RepositoryImportedResourceKind,
  RepositoryRegistration,
} from "./repository-registration-types";

/*
 * The delete rule (WEB-REPO-14) and the typed confirmation (WEB-REPO-15) of a
 * repository registration. No React, routing, or transport type enters this
 * module.
 */

/** The session facts that the access port provides (WEB-REPO-14). */
export interface RepositoryDeleteRequester {
  isAuthDisabled: boolean;
  isPlatformAdmin: boolean;
  /** Empty when the session has no username. */
  username: string;
}

/**
 * Whether the console offers the delete action for a registration
 * (WEB-REPO-14, PLAT-DATA-41): in no-auth development mode, to a
 * `platform:admin`, to a user in `owners` (compared exactly), and to the
 * registrant while `owners` is empty. The API server stays authoritative.
 */
export function canDeleteRepositoryRegistration(
  repository: Pick<RepositoryRegistration, "owners" | "registrant">,
  requester: RepositoryDeleteRequester,
): boolean {
  if (requester.isAuthDisabled || requester.isPlatformAdmin) {
    return true;
  }
  const { username } = requester;
  if (username === "") {
    return false;
  }
  if (repository.owners.includes(username)) {
    return true;
  }
  return repository.owners.length === 0 && repository.registrant === username;
}

/**
 * The repository path of a registration (WEB-REPO-03, WEB-REPO-15):
 * `forge_full_name`, otherwise the path of `url` without the leading `/`, or
 * `url` when it does not parse.
 */
export function repositoryRegistrationPath(
  repository: Pick<RepositoryRegistration, "forgeFullName" | "url">,
): string {
  if (repository.forgeFullName !== "") {
    return repository.forgeFullName;
  }
  try {
    return new URL(repository.url).pathname.replace(/^\//u, "");
  } catch {
    return repository.url;
  }
}

/**
 * The kind of the delete confirmation of a loaded registration (WEB-REPO-15):
 * `refused` when `delete_refusal` is present; `typed` when the delete stops
 * more than the registration (imported resources, an unknown impact, or linked
 * CI trusts that the mode `enforce` refuses); otherwise `single`.
 */
export function repositoryDeleteConfirmationKind(
  repository: Pick<
    RepositoryRegistration,
    "importedResources" | "verificationMode"
  >,
): Exclude<RepositoryDeleteConfirmationKind, "unavailable"> {
  const impact = repository.importedResources;
  if (impact?.deleteRefusal !== undefined) {
    return "refused";
  }
  if (
    impact === undefined ||
    impact.total > 0 ||
    (repository.verificationMode === "enforce" && impact.registeredCiTrusts > 0)
  ) {
    return "typed";
  }
  return "single";
}

/**
 * Whether the typed entry matches the repository path (WEB-REPO-15): exactly,
 * letter case included, after leading and trailing whitespace is removed.
 */
export function matchesRepositoryDeleteConfirmation(
  entry: string,
  repositoryPath: string,
): boolean {
  return entry.trim() === repositoryPath;
}

/** The registration fields that the source links read (WEB-UIEX-10). */
type RepositoryLinkField =
  | "forgeDefaultBranch"
  | "forgeFullName"
  | "importPath"
  | "importSource"
  | "provider"
  | "url"
  | "verifiedCommitSha";

/**
 * The `Repository` fields of the source link rules (WEB-UIEX-10), taken from
 * the registration that the detail query already holds, so that the delete
 * confirmation sends no second request.
 */
export function repositoryRegistrationLinkContext(
  repository: Pick<RepositoryRegistration, RepositoryLinkField>,
): RepositoryLinkContext {
  return {
    forgeDefaultBranch: repository.forgeDefaultBranch,
    forgeFullName: repository.forgeFullName,
    importPath: repository.importPath,
    importSource: repository.importSource,
    provider: repository.provider,
    url: repository.url,
    verifiedCommitSha: repository.verifiedCommitSha,
  };
}

/**
 * The source file links of one resource that the delete confirmation names
 * (WEB-REPO-15, WEB-UIEX-10): built from the matching object of
 * `imported_resources.sources` and the registration. A name with no matching
 * object gets no link.
 */
export function repositoryDeleteSourceLinks(
  repository: Pick<
    RepositoryRegistration,
    RepositoryLinkField | "importedResources"
  >,
  kind: RepositoryImportedResourceKind,
  name: string,
): RepositorySourceLinks {
  const source = repository.importedResources?.sources.find(
    (entry) => entry.kind === kind && entry.name === name,
  );
  if (source === undefined) {
    return { kind: "none" };
  }
  return buildRepositorySourceLinks(
    repositoryRegistrationLinkContext(repository),
    source,
  );
}
