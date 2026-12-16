import type { RepositoryLinkContext } from "@openshift-online/hypershell-gateway-management-ui";
import { SDKAPIError } from "@openshift-online/hypershell-sdk";

import {
  boundRepositoryRegistrationSearch,
  repositoryDeleteIncompleteCode,
  repositoryInUseCode,
  RepositoryRegistrationOperationError,
  repositoryRegistrationTslSearch,
  retryAfterSeconds,
  verifiedRepositoryRegistrationTslSearch,
  type AcceptedRepositoryVerification,
  type RepositoryImportedResourceSource,
  type RepositoryImportedResources,
  type RepositoryPullRequest,
  type RepositoryRegistration,
  type RepositoryRegistrationControlPlane,
  type RepositoryRegistrationCreateRequest,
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
  type PolicyTransport,
  type PolicyTransportFactory,
} from "./policy-transport";

/*
 * API adapter for the repository registrations area (WEB-REPO-09). It maps the
 * `Repository` endpoints to application-owned types, reading every field
 * defensively (`pull_request.title` and `pull_request.author` are optional
 * strings, so an older API server degrades to empty text), and maps transport
 * failures to typed operation errors: 403 to denied, 404 to not found, 409 to
 * conflicted with the API error code, 429 to rate limited with the
 * `Retry-After` seconds, 503 to unavailable with the API error code, and a
 * 400 of a register request to invalid with the API error code. The API error
 * code is the `reason` prefix (for example `repository_verify_rate_limited`);
 * a register `reason` that starts with `invalid url:` has the code
 * `invalid_url`, and a register refusal also carries the conflicting or the
 * canonical URL that its `reason` names. For `repository_in_use` and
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

const invalidUrlPrefix = "invalid url:";
const conflictPrefix = "repository_url_conflict: ";

/**
 * The API error code of a register failure: a `reason` that starts with
 * `invalid url:` has the code `invalid_url` (WEB-REPO-09).
 */
function registerErrorCode(error: SDKAPIError): string {
  return error.reason.startsWith(invalidUrlPrefix)
    ? "invalid_url"
    : apiErrorCode(error).code;
}

/** Whether text is an absolute `https` URL with a host and no whitespace. */
function isAbsoluteHttpsUrl(text: string): boolean {
  return /^https:\/\/[^/\s?#@]+(?:\/\S*)?$/u.test(text);
}

/**
 * The conflicting URL of a `repository_url_conflict` reason: the text after
 * the prefix, when it is an absolute `https` URL (WEB-REPO-09).
 */
export function conflictUrlOfReason(reason: string): string | undefined {
  if (!reason.startsWith(conflictPrefix)) {
    return undefined;
  }
  const url = reason.slice(conflictPrefix.length).trim();
  return isAbsoluteHttpsUrl(url) ? url : undefined;
}

/**
 * The canonical URL of a `repository_url_not_canonical` reason: its last
 * whitespace-separated word, when that is an absolute `https` URL with the
 * host `github.com` and a path of two segments (WEB-REPO-09).
 */
export function canonicalUrlOfReason(reason: string): string | undefined {
  const words = reason.trim().split(/\s+/u);
  const last = words.at(-1) ?? "";
  return /^https:\/\/github\.com\/[^/\s?#]+\/[^/\s?#]+$/u.test(last)
    ? last
    : undefined;
}

function registerRefusalDetails(
  error: SDKAPIError,
  code: string,
): { canonicalUrl?: string; conflictUrl?: string } {
  if (code === "repository_url_conflict") {
    const conflictUrl = conflictUrlOfReason(error.reason);
    return conflictUrl === undefined ? {} : { conflictUrl };
  }
  if (code === "repository_url_not_canonical") {
    const canonicalUrl = canonicalUrlOfReason(error.reason);
    return canonicalUrl === undefined ? {} : { canonicalUrl };
  }
  return {};
}

async function mapFailure<T>(
  task: () => Promise<T>,
  options: { register?: boolean } = {},
): Promise<T> {
  try {
    return await task();
  } catch (error) {
    if (error instanceof SDKAPIError) {
      const kind = repositoryRegistrationFailureKindForStatus(error.statusCode);
      const { code: apiCode, detail } = apiErrorCode(error);
      const code = options.register ? registerErrorCode(error) : apiCode;
      throw new RepositoryRegistrationOperationError(kind, {
        cause: error,
        ...(code ? { code } : {}),
        ...(detail === undefined ? {} : { detail }),
        ...(options.register
          ? {
              ...registerRefusalDetails(error, code),
              ...(error.reason === "" ? {} : { reason: error.reason }),
            }
          : {}),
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
 * Maps one object of `imported_resources.sources` (PLAT-DATA-46), or none for
 * an object without a known Kind or a name.
 */
function toImportedResourceSource(
  value: unknown,
): RepositoryImportedResourceSource | undefined {
  const record = asRecord(value);
  const kind = record.kind;
  const name = asString(record.name);
  if ((kind !== "Gateway" && kind !== "PlatformServiceAccount") || !name) {
    return undefined;
  }
  return {
    kind,
    name,
    sourceCommitSha: asString(record.source_commit_sha),
    sourcePath: asString(record.source_path),
  };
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
    sources: asArray(record.sources).flatMap((entry) => {
      const source = toImportedResourceSource(entry);
      return source === undefined ? [] : [source];
    }),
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
    importPath: asString(record.import_path),
    importSource: asString(record.import_source),
    importStatus: asString(record.status),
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

/**
 * Maps a `Repository` representation to only the fields that the source link
 * rules read (WEB-UIEX-10, "Repository read"), with empty text for a missing
 * value. No other field of the registration leaves this function.
 */
export function toRepositoryLinkContext(value: unknown): RepositoryLinkContext {
  const record = asRecord(value);
  return {
    forgeDefaultBranch: asString(record.forge_default_branch),
    forgeFullName: asString(record.forge_full_name),
    importPath: asString(record.import_path),
    importSource: asString(record.import_source),
    provider: asString(record.provider),
    url: asString(record.url),
    verifiedCommitSha: asString(record.verified_commit_sha),
  };
}

/**
 * Reads the link context of one `Repository` with
 * `GET /api/hypershell/ext/repositories/{id}` (WEB-UIEX-10). The caller maps
 * a transport failure to its own typed error, so that `403` and `404` stay
 * recognizable for the retry rule. The request URL carries only the ID.
 */
export async function readRepositoryLinkContext(
  transport: PolicyTransport,
  repositoryId: string,
  signal?: AbortSignal,
): Promise<RepositoryLinkContext> {
  return toRepositoryLinkContext(
    await transport.request("GET", repositoryPath(repositoryId), { signal }),
  );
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
    createRepository: (request: RepositoryRegistrationCreateRequest, context) =>
      mapFailure(
        async () =>
          toRepositoryRegistration(
            await transportFor(context.correlationId).request(
              "POST",
              repositoriesPath,
              {
                // Only these fields, so that the API server and the import
                // apply their defaults (WEB-REPO-12, PLAT-DATA-10).
                body: {
                  name: request.name,
                  provider: request.provider,
                  url: request.url,
                },
                signal: context.signal,
              },
            ),
          ),
        { register: true },
      ),
    findVerifiedRepository: (url, context) =>
      mapFailure(async () => {
        const query = new URLSearchParams({
          page: "1",
          search: verifiedRepositoryRegistrationTslSearch(url),
          size: "1",
        });
        const record = asRecord(
          await read(context, `${repositoriesPath}?${query.toString()}`),
        );
        const first = asArray(record.items)[0];
        if (first === undefined) {
          return null;
        }
        const registration = toRepositoryRegistration(first);
        return registration.id === ""
          ? null
          : { id: registration.id, name: registration.name };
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
