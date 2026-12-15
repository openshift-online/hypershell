import { SDKAPIError } from "@openshift-online/hypershell-sdk";

import {
  boundRepositoryRegistrationSearch,
  repositoryDeleteIncompleteCode,
  repositoryInUseCode,
  RepositoryRegistrationOperationError,
  repositoryRegistrationTslSearch,
  retryAfterSeconds,
  type AcceptedRepositoryVerification,
  type RepositoryImportedResources,
  type RepositoryPullRequest,
  type RepositoryRegistration,
  type RepositoryRegistrationControlPlane,
  type RepositoryRegistrationFailureKind,
  type RepositoryRegistrationInvocationContext,
  type RepositoryRegistrationListRequest,
} from "../../application/repository-registrations/repository-registration-types";
import {
  asArray,
  asNumber,
  asOptionalString,
  asRecord,
  asString,
} from "./policy-mapping";
import {
  PolicyTransportError,
  type PolicyTransportFactory,
} from "./policy-transport";

/*
 * API adapter for the repository registrations area (WEB-REPO-09). It maps the
 * `Repository` endpoints to application-owned types, reading every field
 * defensively (`pull_request.title` and `pull_request.author` are optional
 * strings, so an older API server degrades to empty text), and maps transport
 * failures to typed operation errors: 403 to denied, 404 to not found, 409 to
 * conflicted with the API error code, 429 to rate limited with the
 * `Retry-After` seconds, and 503 to unavailable with the API error code. The
 * API error code is the `reason` prefix (for example
 * `repository_verify_rate_limited`). For `repository_in_use` and
 * `repository_delete_incomplete` the error also carries the text after the
 * prefix as its detail, which the console shows only as text.
 */

export const repositoriesPath = "/api/hypershell/ext/repositories";

export function repositoryRegistrationFailureKindForStatus(
  statusCode: number,
): RepositoryRegistrationFailureKind {
  if (statusCode === 400 || statusCode === 422) {
    return "invalid";
  }
  if (statusCode === 401 || statusCode === 403) {
    return "denied";
  }
  if (statusCode === 404) {
    return "not-found";
  }
  if (statusCode === 409) {
    return "conflicted";
  }
  if (statusCode === 429) {
    return "rate-limited";
  }
  if (statusCode === 408 || statusCode >= 500) {
    return "unavailable";
  }
  return "unknown";
}

function isNoResponse(error: unknown): boolean {
  if (error instanceof TypeError) {
    return true;
  }
  return (
    typeof error === "object" &&
    error !== null &&
    "name" in error &&
    error.name === "TimeoutError"
  );
}

const reasonCodePattern = /^([a-z][a-z0-9]*(?:_[a-z0-9]+)+):/u;

/** The API error codes whose `reason` text is the error detail. */
const detailCodes: ReadonlySet<string> = new Set([
  repositoryDeleteIncompleteCode,
  repositoryInUseCode,
]);

/**
 * The API error code of a failure and, for the codes of `detailCodes`, its
 * detail. The repository endpoints name the code as the prefix of `reason`
 * before the first `:` (for example `repository_in_use: ...`), because `code`
 * holds the framework's generic code; any other failure keeps `code`. The
 * detail is the text after the prefix with leading whitespace removed.
 */
function apiErrorCode(error: SDKAPIError): { code: string; detail?: string } {
  const { reason } = error;
  const match = reasonCodePattern.exec(reason);
  const prefix = match?.[1];
  if (prefix === undefined) {
    return { code: error.code };
  }
  if (!detailCodes.has(prefix)) {
    return { code: prefix };
  }
  const detail = reason.slice(prefix.length + 1).trimStart();
  return detail === "" ? { code: prefix } : { code: prefix, detail };
}

async function mapFailure<T>(task: () => Promise<T>): Promise<T> {
  try {
    return await task();
  } catch (error) {
    if (error instanceof SDKAPIError) {
      const kind = repositoryRegistrationFailureKindForStatus(error.statusCode);
      const { code, detail } = apiErrorCode(error);
      throw new RepositoryRegistrationOperationError(kind, {
        cause: error,
        ...(code ? { code } : {}),
        ...(detail === undefined ? {} : { detail }),
        ...(error.operationId ? { operationId: error.operationId } : {}),
        ...(kind === "rate-limited"
          ? {
              retryAfterSeconds: retryAfterSeconds(
                error instanceof PolicyTransportError
                  ? error.retryAfter
                  : undefined,
              ),
            }
          : {}),
        statusCode: error.statusCode,
      });
    }
    if (isNoResponse(error)) {
      throw new RepositoryRegistrationOperationError("unavailable", {
        cause: error,
        noResponse: true,
      });
    }
    // AbortError and already-typed failures propagate unchanged.
    throw error;
  }
}

/** A JSON number or a decimal string, as text (forge IDs are 64-bit). */
function asIdText(value: unknown): string {
  if (typeof value === "number" && Number.isSafeInteger(value)) {
    return String(value);
  }
  return asString(value);
}

function toPullRequest(value: unknown): RepositoryPullRequest | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return undefined;
  }
  const record = asRecord(value);
  return {
    author: asString(record.author),
    number: asNumber(record.number),
    title: asString(record.title),
    url: asString(record.url),
  };
}

function isObject(value: unknown): boolean {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** A non-negative whole count, otherwise `0`. */
function asCount(value: unknown): number {
  const count = asNumber(value);
  return Number.isSafeInteger(count) && count > 0 ? count : 0;
}

/**
 * Maps `imported_resources` (PLAT-DATA-46), or none when the response does not
 * carry it as an object.
 */
export function toImportedResources(
  value: unknown,
): RepositoryImportedResources | undefined {
  if (!isObject(value)) {
    return undefined;
  }
  const record = asRecord(value);
  const counts: Record<string, number> = {};
  for (const [kind, count] of Object.entries(asRecord(record.counts))) {
    const whole = asCount(count);
    if (kind !== "" && whole > 0) {
      counts[kind] = whole;
    }
  }
  const deleteRefusal = asOptionalString(record.delete_refusal);
  return {
    counts: Object.freeze(counts),
    ...(deleteRefusal === undefined ? {} : { deleteRefusal }),
    gateways: asArray(record.gateways).map(asString).filter(Boolean),
    platformServiceAccounts: asArray(record.platform_service_accounts)
      .map(asString)
      .filter(Boolean),
    registeredCiTrusts: asCount(record.registered_ci_trusts),
    total: asCount(record.total),
  };
}

/** Maps one REST `Repository` representation (PLAT-DATA-10, PLAT-DATA-38). */
export function toRepositoryRegistration(
  value: unknown,
): RepositoryRegistration {
  const record = asRecord(value);
  const challenge =
    typeof record.challenge === "string" ? record.challenge : undefined;
  const pendingExpiresAt = asOptionalString(record.pending_expires_at);
  const importedResources = toImportedResources(record.imported_resources);
  const pullRequest = toPullRequest(record.pull_request);
  const verificationRequestedAt = asOptionalString(
    record.verification_requested_at,
  );
  const verifiedAt = asOptionalString(record.verified_at);
  const lastCheckedAt = asOptionalString(record.last_checked_at);
  const verificationRequestAnsweredAt = asOptionalString(
    record.verification_request_answered_at,
  );
  return {
    ...(challenge === undefined || challenge === "" ? {} : { challenge }),
    challengeId: asString(record.challenge_id),
    createdAt: asString(record.created_at),
    enforceWouldBlock: asArray(record.enforce_would_block)
      .map(asString)
      .filter(Boolean),
    forgeDefaultBranch: asString(record.forge_default_branch),
    forgeFullName: asString(record.forge_full_name),
    forgeOwnerId: asIdText(record.forge_owner_id),
    forgeRepositoryId: asIdText(record.forge_repository_id),
    id: asString(record.id),
    ...(typeof record.import_allowed === "boolean"
      ? { importAllowed: record.import_allowed }
      : {}),
    ...(importedResources === undefined ? {} : { importedResources }),
    importSource: asString(record.import_source),
    instanceUrl: asString(record.instance_url),
    ...(lastCheckedAt === undefined ? {} : { lastCheckedAt }),
    lastCheckMessage: asString(record.last_check_message),
    lastCheckReason: asString(record.last_check_reason),
    name: asString(record.name),
    owners: asArray(record.owners).map(asString).filter(Boolean),
    ...(pendingExpiresAt === undefined ? {} : { pendingExpiresAt }),
    provider: asString(record.provider),
    ...(pullRequest === undefined ? {} : { pullRequest }),
    registrant: asString(record.registrant),
    url: asString(record.url),
    verificationMode: asString(record.verification_mode),
    verificationReason: asString(record.verification_reason),
    ...(verificationRequestAnsweredAt === undefined
      ? {}
      : { verificationRequestAnsweredAt }),
    ...(verificationRequestedAt === undefined
      ? {}
      : { verificationRequestedAt }),
    verificationState: asString(record.verification_state),
    ...(verifiedAt === undefined ? {} : { verifiedAt }),
    verifiedCommitSha: asString(record.verified_commit_sha),
  };
}

/**
 * The `202 Accepted` body of a verification request (PLAT-DATA-43). Only
 * `verification_requested_at` is kept: it identifies the request whose
 * answer the page waits for (WEB-REPO-07). A body without it leaves the
 * request unanswered.
 */
export function toAcceptedRepositoryVerification(
  value: unknown,
): AcceptedRepositoryVerification {
  const verificationRequestedAt = asOptionalString(
    asRecord(value).verification_requested_at,
  );
  return verificationRequestedAt === undefined
    ? {}
    : { verificationRequestedAt };
}

/** The list query string (WEB-REPO-03); it never names `challenge`. */
export function repositoryListQuery(
  request: RepositoryRegistrationListRequest,
): URLSearchParams {
  const query = new URLSearchParams({
    orderBy: `${request.sort} ${request.order}`,
    page: String(request.page),
    size: String(request.size),
  });
  const search = repositoryRegistrationTslSearch({
    search: boundRepositoryRegistrationSearch(request.search),
    ...(request.state === undefined ? {} : { state: request.state }),
  });
  if (search !== "") {
    query.set("search", search);
  }
  return query;
}

function repositoryPath(repositoryId: string, suffix = ""): string {
  return `${repositoriesPath}/${encodeURIComponent(repositoryId)}${suffix}`;
}

export function createRepositoryRegistrationControlPlaneAdapter(
  transportFor: PolicyTransportFactory,
): RepositoryRegistrationControlPlane {
  const read = (
    context: RepositoryRegistrationInvocationContext,
    path: string,
  ): Promise<unknown> =>
    transportFor(context.correlationId).request("GET", path, {
      signal: context.signal,
    });

  return {
    deleteRepository: (repositoryId, context) =>
      mapFailure(async () => {
        // `204 No Content` carries no body.
        await transportFor(context.correlationId).request(
          "DELETE",
          repositoryPath(repositoryId),
          { signal: context.signal },
        );
      }),
    getRepository: (repositoryId, context) =>
      mapFailure(async () =>
        toRepositoryRegistration(
          await read(context, repositoryPath(repositoryId)),
        ),
      ),
    listRepositories: (request, context) =>
      mapFailure(async () => {
        const record = asRecord(
          await read(
            context,
            `${repositoriesPath}?${repositoryListQuery(request).toString()}`,
          ),
        );
        return {
          items: asArray(record.items).map(toRepositoryRegistration),
          page: asNumber(record.page) || request.page,
          size: asNumber(record.size) || request.size,
          total: asNumber(record.total),
        };
      }),
    requestVerification: (repositoryId, context) =>
      mapFailure(async () =>
        // `202 Accepted` returns the registration; the page refetches it and
        // waits for the answer to `verification_requested_at`.
        toAcceptedRepositoryVerification(
          await transportFor(context.correlationId).request(
            "POST",
            repositoryPath(repositoryId, "/verify"),
            { signal: context.signal },
          ),
        ),
      ),
  };
}
