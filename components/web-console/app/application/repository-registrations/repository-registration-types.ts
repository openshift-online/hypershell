/*
 * Application-owned types and ports of the repository registrations area
 * (WEB-REPO-09). No React, TanStack Query, routing, SDK, or BFF type enters
 * this module.
 */

/** The verification states of PLAT-DATA-38, in filter order. */
export const repositoryVerificationStates = [
  "Pending",
  "Verified",
  "Unverified",
  "Superseded",
  "Expired",
] as const;

export type RepositoryVerificationState =
  (typeof repositoryVerificationStates)[number];

/** The verification reasons of PLAT-DATA-38 ("Verification fields"). */
export const repositoryVerificationReasons = [
  "AwaitingProof",
  "RegistrationFileMissing",
  "InvalidRegistrationFile",
  "RegistrationEntryMismatch",
  "NoValidOwner",
  "Verified",
  "RepositoryHostNotSupported",
  "RepositoryNotPublic",
  "RepositoryNotFound",
  "RepositoryUrlNotCanonical",
  "RepositoryOwnerChanged",
  "RepositoryAlreadyVerified",
  "PendingExpired",
] as const;

export type RepositoryVerificationReason =
  (typeof repositoryVerificationReasons)[number];

/** The `last_check_reason` values of PLAT-DATA-38 ("Verification fields"). */
export const repositoryLastCheckReasons = [
  "Observed",
  "ForgeUnavailable",
  "ForgeCredentialRejected",
] as const;

export type RepositoryLastCheckReason =
  (typeof repositoryLastCheckReasons)[number];

/** True for a failed check: the control plane could not read the repository. */
export function isFailedRepositoryCheck(reason: string): boolean {
  return reason === "ForgeUnavailable" || reason === "ForgeCredentialRejected";
}

export const repositoryRegistrationSortFields = ["name", "created_at"] as const;
export type RepositoryRegistrationSortField =
  (typeof repositoryRegistrationSortFields)[number];

export const repositoryRegistrationPageSizes = [10, 20, 50, 100] as const;
export type RepositoryRegistrationPageSize =
  (typeof repositoryRegistrationPageSizes)[number];

/** Search text is cut to 50 characters (WEB-REPO-02, UIS-PERF-02 rule 1). */
export const repositoryRegistrationSearchMaxLength = 50;

/** The largest accepted page number (WEB-REPO-02). */
export const repositoryRegistrationMaxPage = 999_999_999;

export interface RepositoryRegistrationListRequest {
  order: "asc" | "desc";
  page: number;
  search: string;
  size: RepositoryRegistrationPageSize;
  sort: RepositoryRegistrationSortField;
  state?: RepositoryVerificationState;
}

export const defaultRepositoryRegistrationListRequest: Readonly<RepositoryRegistrationListRequest> =
  Object.freeze({
    order: "desc",
    page: 1,
    search: "",
    size: 20,
    sort: "created_at",
  });

/**
 * An open pull request that adds the registration file (PLAT-DATA-40).
 * `title` and `author` are untrusted forge text: they are shown only as text
 * and never enter a probe, log, URL, or query key.
 */
export interface RepositoryPullRequest {
  author: string;
  number: number;
  title: string;
  url: string;
}

/** The Kinds that `imported_resources.sources` names (PLAT-DATA-46). */
export type RepositoryImportedResourceKind =
  "Gateway" | "PlatformServiceAccount";

/**
 * The declaration of one listed imported resource (PLAT-DATA-46, PLAT-DATA-11
 * "Source path"). The path and commit are data for the shared link function
 * (WEB-UIEX-10): they never enter a probe, log, URL, or query key.
 */
export interface RepositoryImportedResourceSource {
  kind: RepositoryImportedResourceKind;
  name: string;
  /** `source_commit_sha`; empty when absent. */
  sourceCommitSha: string;
  /** `source_path`; empty when no file of the repository declares it. */
  sourcePath: string;
}

/**
 * What a delete of the registration removes (PLAT-DATA-46). The API server
 * carries it only for a caller who may delete the registration. The names and
 * `deleteRefusal` are server text: they are shown only as text and never enter
 * a probe, log, URL, or query key.
 */
export interface RepositoryImportedResources {
  /** The number of imported resources by Kind. */
  counts: Readonly<Record<string, number>>;
  /** Why the delete is refused now, when it is known before the request. */
  deleteRefusal?: string;
  gateways: readonly string[];
  platformServiceAccounts: readonly string[];
  /** The CI trusts linked to the registration that were not imported. */
  registeredCiTrusts: number;
  /**
   * The declaration of each listed name, gateways first; empty when the
   * response does not carry `sources` (WEB-REPO-15).
   */
  sources: readonly RepositoryImportedResourceSource[];
  total: number;
}

/** A `Repository` record (PLAT-DATA-10, PLAT-DATA-38) in domain terms. */
export interface RepositoryRegistration {
  /** Absent when the caller may not see it (PLAT-DATA-41). */
  challenge?: string;
  challengeId: string;
  createdAt: string;
  enforceWouldBlock: readonly string[];
  forgeDefaultBranch: string;
  forgeFullName: string;
  forgeOwnerId: string;
  forgeRepositoryId: string;
  id: string;
  importAllowed?: boolean;
  /** Absent when the response does not carry it (PLAT-DATA-46). */
  importedResources?: RepositoryImportedResources;
  /** `import_path`, the import root of a `legacy` import; empty otherwise. */
  importPath: string;
  importSource: string;
  /**
   * The read-only import status of the `Repository` (PLAT-PSA-27, "Status
   * format"); the empty string when the response has no `status` or `null`
   * (WEB-REPO-17).
   */
  importStatus: string;
  instanceUrl: string;
  /** The time of the last accepted observation report; absent before one. */
  lastCheckedAt?: string;
  /**
   * Plain text that the API server builds for a failed check; empty
   * otherwise. It is shown only as text and never enters a probe, log, URL,
   * or query key.
   */
  lastCheckMessage: string;
  /** The outcome of the last check; empty before the first report. */
  lastCheckReason: string;
  name: string;
  owners: readonly string[];
  pendingExpiresAt?: string;
  provider: string;
  pullRequest?: RepositoryPullRequest;
  registrant: string;
  url: string;
  verificationMode: string;
  verificationReason: string;
  /** The check time of the report that answered the last request. */
  verificationRequestAnsweredAt?: string;
  verificationRequestedAt?: string;
  verificationState: string;
  verifiedAt?: string;
  verifiedCommitSha: string;
}

/**
 * The `202 Accepted` result of a verification request (PLAT-DATA-43). An
 * absent `verificationRequestedAt` makes the request count as unanswered.
 */
export interface AcceptedRepositoryVerification {
  verificationRequestedAt?: string;
}

/**
 * An API timestamp as a comparable pair: whole milliseconds since the epoch
 * and the microseconds below them, so that a comparison keeps the
 * microsecond precision of PLAT-DATA-40. Undefined when the value does not
 * parse.
 */
function timestampParts(
  value: string | undefined,
): readonly [number, number] | undefined {
  if (value === undefined || value === "") {
    return undefined;
  }
  const milliseconds = Date.parse(value);
  if (Number.isNaN(milliseconds)) {
    return undefined;
  }
  const fraction = /T\d{2}:\d{2}:\d{2}\.(\d+)/u.exec(value)?.[1] ?? "";
  const micros = Number.parseInt(fraction.slice(3, 6).padEnd(3, "0"), 10);
  return [milliseconds, micros];
}

/**
 * Whether the verification request of `requestedAt` is answered
 * (PLAT-DATA-43, WEB-REPO-07): `verification_request_answered_at` is not
 * earlier than it. A request without a time is never answered.
 */
export function isRepositoryVerificationAnswered(
  repository: Pick<RepositoryRegistration, "verificationRequestAnsweredAt">,
  requestedAt: string | undefined,
): boolean {
  const requested = timestampParts(requestedAt);
  const answered = timestampParts(repository.verificationRequestAnsweredAt);
  if (requested === undefined || answered === undefined) {
    return false;
  }
  return (
    answered[0] > requested[0] ||
    (answered[0] === requested[0] && answered[1] >= requested[1])
  );
}

/**
 * The outcome of an answered verification request (WEB-REPO-07): verified, a
 * read that did not verify (with its `verification_reason`), a failed check
 * (with its `last_check_reason`), or a check outcome that the console does not
 * know (with the raw `last_check_reason`), which is never reported as a
 * successful read.
 */
export interface RepositoryVerificationAnswer {
  kind: "not-verified" | "read-failed" | "unknown" | "verified";
  reason: string;
}

export function repositoryVerificationAnswer(
  repository: Pick<
    RepositoryRegistration,
    "lastCheckReason" | "verificationReason" | "verificationState"
  >,
): RepositoryVerificationAnswer {
  const lastCheckReason = repository.lastCheckReason;
  if (isFailedRepositoryCheck(lastCheckReason)) {
    return { kind: "read-failed", reason: lastCheckReason };
  }
  if (lastCheckReason !== "Observed") {
    return { kind: "unknown", reason: lastCheckReason };
  }
  return repository.verificationState === "Verified"
    ? { kind: "verified", reason: repository.verificationReason }
    : { kind: "not-verified", reason: repository.verificationReason };
}

export interface RepositoryRegistrationPage {
  items: readonly RepositoryRegistration[];
  page: number;
  size: number;
  total: number;
}

export type RepositoryRegistrationFailureKind =
  | "cancelled"
  | "conflicted"
  | "denied"
  | "invalid"
  | "not-found"
  | "rate-limited"
  | "unavailable"
  | "unknown";

/**
 * The API error codes of a refused register request that a terminal fact may
 * carry (WEB-REPO-09). Any other refusal of a register request is `other`.
 */
export const repositoryRegistrationRegisterRefusals = [
  "invalid_url",
  "repository_not_public",
  "repository_url_not_canonical",
  "repository_host_not_supported",
  "repository_url_conflict",
  "repository_pending_limit",
  "forge_unavailable",
] as const;

export type RepositoryRegistrationRegisterRefusal =
  (typeof repositoryRegistrationRegisterRefusals)[number];

/** The typed refusal of a terminal fact (WEB-REPO-09). */
export type RepositoryRegistrationRefusal =
  | "already_deleted"
  | "delete_incomplete"
  | "denied"
  | "in_use"
  | "other"
  | "rate_limited"
  | RepositoryRegistrationRegisterRefusal;

/** The API error code of a delete refused because the registration is in use. */
export const repositoryInUseCode = "repository_in_use";

/** The API error code of a delete that possibly removed imported resources. */
export const repositoryDeleteIncompleteCode = "repository_delete_incomplete";

/** The entry points that open the delete confirmation (WEB-REPO-09). */
export const repositoryDeleteEntryPoints = [
  "row",
  "detail",
  "guidance",
] as const;

export type RepositoryDeleteEntryPoint =
  (typeof repositoryDeleteEntryPoints)[number];

/** The kinds of an opened delete confirmation (WEB-REPO-09, WEB-REPO-15). */
export const repositoryDeleteConfirmationKinds = [
  "single",
  "typed",
  "refused",
  "unavailable",
] as const;

export type RepositoryDeleteConfirmationKind =
  (typeof repositoryDeleteConfirmationKinds)[number];

/** A typed operation failure that the host adapter raises (WEB-REPO-09). */
export class RepositoryRegistrationOperationError extends Error {
  /**
   * The canonical URL that a `repository_url_not_canonical` refusal names,
   * when its `reason` names one (WEB-REPO-09).
   */
  readonly canonicalUrl?: string;
  readonly code?: string;
  /**
   * The URL of the `Verified` registration that a `repository_url_conflict`
   * refusal names, when its `reason` names one (WEB-REPO-09).
   */
  readonly conflictUrl?: string;
  /**
   * The text of the API `reason` after the code, for `repository_in_use` and
   * `repository_delete_incomplete` (WEB-REPO-09). Shown only as text.
   */
  readonly detail?: string;
  readonly kind: RepositoryRegistrationFailureKind;
  readonly noResponse: boolean;
  readonly operationId?: string;
  /**
   * The API `reason` of a refused register request, shown as text for a
   * `400` without its own message (WEB-REPO-13). Never published in a probe.
   */
  readonly reason?: string;
  /** Whole seconds of `Retry-After` for a rate-limited failure. */
  readonly retryAfterSeconds?: number;
  readonly statusCode?: number;

  constructor(
    kind: RepositoryRegistrationFailureKind,
    options: {
      canonicalUrl?: string;
      cause?: unknown;
      code?: string;
      conflictUrl?: string;
      detail?: string;
      noResponse?: boolean;
      operationId?: string;
      reason?: string;
      retryAfterSeconds?: number;
      statusCode?: number;
    } = {},
  ) {
    super(`Repository registration operation failed: ${kind}`, {
      cause: options.cause,
    });
    this.name = "RepositoryRegistrationOperationError";
    this.kind = kind;
    this.noResponse = options.noResponse ?? false;
    if (options.canonicalUrl !== undefined) {
      this.canonicalUrl = options.canonicalUrl;
    }
    if (options.code !== undefined) {
      this.code = options.code;
    }
    if (options.conflictUrl !== undefined) {
      this.conflictUrl = options.conflictUrl;
    }
    if (options.detail !== undefined) {
      this.detail = options.detail;
    }
    if (options.operationId !== undefined) {
      this.operationId = options.operationId;
    }
    if (options.reason !== undefined) {
      this.reason = options.reason;
    }
    if (options.retryAfterSeconds !== undefined) {
      this.retryAfterSeconds = options.retryAfterSeconds;
    }
    if (options.statusCode !== undefined) {
      this.statusCode = options.statusCode;
    }
  }
}

/** The wait after a `429` without a usable `Retry-After` (WEB-REPO-07). */
export const defaultRepositoryVerifyWaitSeconds = 60;

/**
 * Whole seconds of a `Retry-After` header: a non-negative integer, otherwise
 * 60 seconds (WEB-REPO-07).
 */
export function retryAfterSeconds(value: string | null | undefined): number {
  if (value === null || value === undefined) {
    return defaultRepositoryVerifyWaitSeconds;
  }
  const trimmed = value.trim();
  if (!/^\d{1,9}$/u.test(trimmed)) {
    return defaultRepositoryVerifyWaitSeconds;
  }
  return Number.parseInt(trimmed, 10);
}

/**
 * The body of a register request (WEB-REPO-12): the name, the normalized URL,
 * and the provider `github`, and no other field, so that the API server and
 * the import apply their defaults (PLAT-DATA-10).
 */
export interface RepositoryRegistrationCreateRequest {
  name: string;
  provider: "github";
  url: string;
}

/** The ID and the name of a registration that a link names (WEB-REPO-13). */
export interface RepositoryRegistrationReference {
  id: string;
  name: string;
}

/**
 * The longest conflicting URL that `findVerifiedRepositoryRegistration`
 * looks up, so that the request URL stays shorter than 2 KiB (WEB-REPO-09,
 * UIS-PERF-02 rule 1).
 */
export const repositoryRegistrationLookupUrlMaxLength = 200;

export interface RepositoryRegistrationInvocationContext {
  correlationId: string;
  signal?: AbortSignal;
}

/** Driven port implemented by the host API adapter. */
export interface RepositoryRegistrationControlPlane {
  deleteRepository(
    repositoryId: string,
    context: RepositoryRegistrationInvocationContext,
  ): Promise<void>;
  getRepository(
    repositoryId: string,
    context: RepositoryRegistrationInvocationContext,
  ): Promise<RepositoryRegistration>;
  listRepositories(
    request: RepositoryRegistrationListRequest,
    context: RepositoryRegistrationInvocationContext,
  ): Promise<RepositoryRegistrationPage>;
  requestVerification(
    repositoryId: string,
    context: RepositoryRegistrationInvocationContext,
  ): Promise<AcceptedRepositoryVerification>;
  createRepository(
    request: RepositoryRegistrationCreateRequest,
    context: RepositoryRegistrationInvocationContext,
  ): Promise<RepositoryRegistration>;
  findVerifiedRepository(
    url: string,
    context: RepositoryRegistrationInvocationContext,
  ): Promise<RepositoryRegistrationReference | null>;
}

export interface RepositoryRegistrationRuntime {
  createCorrelationId(): string;
  createTraceId(): string;
  now(): string;
}

/** Driving port used by the feature (WEB-REPO-09). */
export interface RepositoryRegistrationOperations {
  deleteRepositoryRegistration(
    repositoryId: string,
    signal?: AbortSignal,
  ): Promise<void>;
  getRepositoryRegistration(
    repositoryId: string,
    signal?: AbortSignal,
  ): Promise<RepositoryRegistration>;
  listRepositoryRegistrations(
    request: RepositoryRegistrationListRequest,
    signal?: AbortSignal,
  ): Promise<RepositoryRegistrationPage>;
  /**
   * Records one opened delete confirmation once its impact is known or its
   * load fails (WEB-REPO-09). Only the bounded entry point and kind are kept.
   */
  recordRepositoryDeleteRequested(
    entryPoint: RepositoryDeleteEntryPoint,
    confirmation: RepositoryDeleteConfirmationKind,
  ): void;
  requestRepositoryVerification(
    repositoryId: string,
    signal?: AbortSignal,
  ): Promise<AcceptedRepositoryVerification>;
  /** Creates a registration with one request (WEB-REPO-12, WEB-REPO-13). */
  registerRepository(
    request: RepositoryRegistrationCreateRequest,
    signal?: AbortSignal,
  ): Promise<RepositoryRegistration>;
  /**
   * The `Verified` registration of a URL that a `repository_url_conflict`
   * names, or `null`; no request for a URL longer than
   * `repositoryRegistrationLookupUrlMaxLength` (WEB-REPO-09).
   */
  findVerifiedRepositoryRegistration(
    url: string,
    signal?: AbortSignal,
  ): Promise<RepositoryRegistrationReference | null>;
}

/**
 * Escapes text so it is a literal inside a TSL `ilike` pattern: `'` doubled,
 * and `\`, `%`, and `_` escaped with `\` (WEB-REPO-03).
 */
function tslLiteral(text: string): string {
  return text
    .replaceAll("\\", "\\\\")
    .replaceAll("%", "\\%")
    .replaceAll("_", "\\_")
    .replaceAll("'", "''");
}

/** The trimmed search text cut to the maximum length (WEB-REPO-03). */
export function boundRepositoryRegistrationSearch(search: string): string {
  return search.trim().slice(0, repositoryRegistrationSearchMaxLength);
}

/**
 * The TSL `search` of a list request (WEB-REPO-03): a literal name or URL
 * match and the state filter, joined with `and`. It never names `challenge`.
 */
export function repositoryRegistrationTslSearch(
  request: Pick<RepositoryRegistrationListRequest, "search" | "state">,
): string {
  const clauses: string[] = [];
  const text = boundRepositoryRegistrationSearch(request.search);
  if (text !== "") {
    const pattern = `'%${tslLiteral(text)}%'`;
    clauses.push(`(name ilike ${pattern} or url ilike ${pattern})`);
  }
  if (
    request.state !== undefined &&
    (repositoryVerificationStates as readonly string[]).includes(request.state)
  ) {
    clauses.push(`verification_state = '${request.state}'`);
  }
  return clauses.join(" and ");
}

/**
 * The TSL `search` of the lookup of the `Verified` registration of a URL
 * (WEB-REPO-09, WEB-REPO-13): a literal URL match without letter case and
 * the state `Verified`.
 */
export function verifiedRepositoryRegistrationTslSearch(url: string): string {
  return `url ilike '${tslLiteral(url)}' and verification_state = 'Verified'`;
}
