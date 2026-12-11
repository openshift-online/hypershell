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
  importSource: string;
  instanceUrl: string;
  name: string;
  owners: readonly string[];
  pendingExpiresAt?: string;
  provider: string;
  pullRequest?: RepositoryPullRequest;
  registrant: string;
  url: string;
  verificationMode: string;
  verificationReason: string;
  verificationRequestedAt?: string;
  verificationState: string;
  verifiedAt?: string;
  verifiedCommitSha: string;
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

/** The typed refusal of a terminal fact (WEB-REPO-09). */
export type RepositoryRegistrationRefusal = "rate_limited";

/** A typed operation failure that the host adapter raises (WEB-REPO-09). */
export class RepositoryRegistrationOperationError extends Error {
  readonly code?: string;
  readonly kind: RepositoryRegistrationFailureKind;
  readonly noResponse: boolean;
  readonly operationId?: string;
  /** Whole seconds of `Retry-After` for a rate-limited failure. */
  readonly retryAfterSeconds?: number;
  readonly statusCode?: number;

  constructor(
    kind: RepositoryRegistrationFailureKind,
    options: {
      cause?: unknown;
      code?: string;
      noResponse?: boolean;
      operationId?: string;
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
    if (options.code !== undefined) {
      this.code = options.code;
    }
    if (options.operationId !== undefined) {
      this.operationId = options.operationId;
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

export interface RepositoryRegistrationInvocationContext {
  correlationId: string;
  signal?: AbortSignal;
}

/** Driven port implemented by the host API adapter. */
export interface RepositoryRegistrationControlPlane {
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
  ): Promise<void>;
}

export interface RepositoryRegistrationRuntime {
  createCorrelationId(): string;
  createTraceId(): string;
  now(): string;
}

/** Driving port used by the feature (WEB-REPO-09). */
export interface RepositoryRegistrationOperations {
  getRepositoryRegistration(
    repositoryId: string,
    signal?: AbortSignal,
  ): Promise<RepositoryRegistration>;
  listRepositoryRegistrations(
    request: RepositoryRegistrationListRequest,
    signal?: AbortSignal,
  ): Promise<RepositoryRegistrationPage>;
  requestRepositoryVerification(
    repositoryId: string,
    signal?: AbortSignal,
  ): Promise<void>;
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
