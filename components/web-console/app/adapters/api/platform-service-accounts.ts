import { SDKAPIError } from "@openshift-online/hypershell-sdk";

import {
  boundPlatformServiceAccountSearch,
  PlatformServiceAccountOperationError,
  platformServiceAccountCostCenterMaxLength,
  type PlatformServiceAccount,
  type PlatformServiceAccountAddOwnerOutcome,
  type PlatformServiceAccountChangeOutcome,
  type PlatformServiceAccountConnection,
  type PlatformServiceAccountControlPlane,
  type PlatformServiceAccountCreateInput,
  type PlatformServiceAccountCredential,
  type PlatformServiceAccountDeleteOutcome,
  type PlatformServiceAccountDetail,
  type PlatformServiceAccountDirectoryUser,
  type PlatformServiceAccountFailureKind,
  type PlatformServiceAccountFederatedCredential,
  type PlatformServiceAccountFederatedSubjectEntry,
  type PlatformServiceAccountGateway,
  type PlatformServiceAccountGatewayRole,
  type PlatformServiceAccountInvocationContext,
  type PlatformServiceAccountOwner,
  type PlatformServiceAccountSecretResult,
  type PlatformServiceAccountSoleOwnerRefusal,
  type PlatformServiceAccountUpdateInput,
} from "../../application/platform-service-accounts/platform-service-account-types";
import {
  asArray,
  asBoolean,
  asNumber,
  asOptionalString,
  asRecord,
  asString,
  type JsonRecord,
} from "./policy-mapping";
import {
  PolicyTransportError,
  type PolicyRequestMethod,
  type PolicyTransportFactory,
  type PolicyTransportResponse,
} from "./policy-transport";
import { readRepositoryLinkContext } from "./repository-registrations";

/*
 * API adapter for the platform service accounts area (WEB-PSA-22). It maps the
 * PlatformServiceAccount endpoints to application-owned types and transport
 * failures to typed operation errors: 403 to denied, 404 to not found, 409 to
 * conflicted with the API error code, and 400 to invalid with the API message.
 * A request that fails before any response arrives maps to unavailable with
 * `noResponse`, because its outcome is unknown.
 */

const accountsPath = "/api/hypershell/v1/platform_service_accounts";

/** The `409` code whose body lists the solely owned gateways (PLAT-PSA-13). */
export const soleGatewayOwnerErrorCode = "service_account_sole_gateway_owner";

export function platformServiceAccountFailureKindForStatus(
  statusCode: number,
): PlatformServiceAccountFailureKind {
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
  if (statusCode === 408 || statusCode === 429 || statusCode >= 500) {
    return "unavailable";
  }
  return "unknown";
}

function soleOwnerRefusal(
  error: SDKAPIError,
): PlatformServiceAccountSoleOwnerRefusal | undefined {
  if (error.statusCode !== 409 || error.code !== soleGatewayOwnerErrorCode) {
    return undefined;
  }
  const body: JsonRecord =
    error instanceof PolicyTransportError ? error.body : {};
  return {
    gatewayIds: asArray(body.gateway_ids).map(asString).filter(Boolean),
    hiddenCount: asNumber(body.hidden_count),
  };
}

/** A fetch rejection before any response: network failure or timeout. */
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

async function mapFailure<T>(task: () => Promise<T>): Promise<T> {
  try {
    return await task();
  } catch (error) {
    if (error instanceof SDKAPIError) {
      const kind = platformServiceAccountFailureKindForStatus(error.statusCode);
      const refusal = soleOwnerRefusal(error);
      throw new PlatformServiceAccountOperationError(kind, {
        cause: error,
        ...(error.code ? { code: error.code } : {}),
        ...(error.operationId ? { operationId: error.operationId } : {}),
        ...(kind === "invalid" && error.reason ? { reason: error.reason } : {}),
        ...(refusal ? { soleOwnerRefusal: refusal } : {}),
        statusCode: error.statusCode,
      });
    }
    if (isNoResponse(error)) {
      throw new PlatformServiceAccountOperationError("unavailable", {
        cause: error,
        noResponse: true,
      });
    }
    // AbortError and already-typed failures propagate unchanged.
    throw error;
  }
}

export function toPlatformServiceAccountOwner(
  value: unknown,
): PlatformServiceAccountOwner {
  const record = asRecord(value);
  const email = asOptionalString(record.email);
  const name = asOptionalString(record.name);
  return {
    createdAt: asString(record.created_at),
    ...(email ? { email } : {}),
    ...(name ? { name } : {}),
    userId: asString(record.user_id),
    username: asString(record.username),
  };
}

function toFederatedSubject(
  value: unknown,
): PlatformServiceAccountFederatedSubjectEntry[] {
  // Keep every key the API sets, also one the console does not know, so no
  // part of the matcher is hidden (WEB-PSA-25). Unset keys are left out.
  return Object.entries(asRecord(value)).flatMap(
    ([key, entry]): PlatformServiceAccountFederatedSubjectEntry[] => {
      if (typeof entry === "boolean") {
        return [{ key, value: entry }];
      }
      if (typeof entry === "string" && entry !== "") {
        return [{ key, value: entry }];
      }
      if (typeof entry === "number" && Number.isFinite(entry)) {
        return [{ key, value: String(entry) }];
      }
      if (Array.isArray(entry)) {
        // A list of names such as `events`, kept in API order.
        const names = entry.filter(
          (name): name is string => typeof name === "string" && name !== "",
        );
        return names.length > 0 ? [{ key, value: names }] : [];
      }
      return [];
    },
  );
}

function toFederatedCredential(
  value: unknown,
): PlatformServiceAccountFederatedCredential {
  const record = asRecord(value);
  return {
    name: asString(record.name),
    provider: asString(record.provider),
    subject: toFederatedSubject(record.subject),
  };
}

export function toPlatformServiceAccount(
  value: unknown,
): PlatformServiceAccount {
  const record = asRecord(value);
  const costCenter = asOptionalString(record.cost_center);
  const description = asOptionalString(record.description);
  const disabledAt = asOptionalString(record.disabled_at);
  const repositoryId = asOptionalString(record.repository_id);
  const repositoryUrl = asOptionalString(record.repository_url);
  const secretGeneratedAt = asOptionalString(record.secret_generated_at);
  const sourceCommitSha = asOptionalString(record.source_commit_sha);
  const sourcePath = asOptionalString(record.source_path);
  return {
    clientId: asString(record.client_id),
    ...(costCenter ? { costCenter } : {}),
    createdAt: asString(record.created_at),
    createdByUserId: asString(record.created_by_user_id),
    ...(description ? { description } : {}),
    ...(disabledAt ? { disabledAt } : {}),
    federatedCredentials: asArray(record.federated_credentials).map(
      toFederatedCredential,
    ),
    id: asString(record.id),
    name: asString(record.name),
    owners: asArray(record.owners).map(toPlatformServiceAccountOwner),
    ...(repositoryId ? { repositoryId } : {}),
    ...(repositoryUrl ? { repositoryUrl } : {}),
    ...(secretGeneratedAt ? { secretGeneratedAt } : {}),
    ...(sourceCommitSha ? { sourceCommitSha } : {}),
    ...(sourcePath ? { sourcePath } : {}),
    status: asString(record.status),
    subject: asString(record.subject),
    updatedAt: asString(record.updated_at),
  };
}

function lifetime(value: unknown): number | undefined {
  return typeof value === "number" && Number.isFinite(value)
    ? value
    : undefined;
}

function toConnection(value: unknown): PlatformServiceAccountConnection {
  const record = asRecord(value);
  const accessTokenLifetimeSeconds = lifetime(
    record.access_token_lifetime_seconds,
  );
  const clientId = asOptionalString(record.client_id);
  const issuer = asOptionalString(record.issuer);
  const managementScope = asOptionalString(record.management_scope);
  const tokenEndpoint = asOptionalString(record.token_endpoint);
  return {
    ...(accessTokenLifetimeSeconds === undefined
      ? {}
      : { accessTokenLifetimeSeconds }),
    ...(clientId ? { clientId } : {}),
    ...(issuer ? { issuer } : {}),
    ...(managementScope ? { managementScope } : {}),
    ...(tokenEndpoint ? { tokenEndpoint } : {}),
  };
}

export function toPlatformServiceAccountDetail(
  value: unknown,
): PlatformServiceAccountDetail {
  return {
    ...toPlatformServiceAccount(value),
    connection: toConnection(asRecord(value).connection),
  };
}

function toCredential(value: unknown): PlatformServiceAccountCredential {
  const record = asRecord(value);
  const clientId = asOptionalString(record.client_id);
  const clientSecret = asOptionalString(record.client_secret);
  if (clientId === undefined || clientSecret === undefined) {
    // The one-time credential is unusable; never echo the response content.
    throw new PlatformServiceAccountOperationError("unknown");
  }
  return {
    ...toConnection(record),
    clientId,
    clientSecret,
  };
}

export function toPlatformServiceAccountSecretResult(
  value: unknown,
): PlatformServiceAccountSecretResult {
  return {
    account: toPlatformServiceAccount(value),
    credential: toCredential(asRecord(value).credential),
  };
}

function toGatewayRole(value: unknown): PlatformServiceAccountGatewayRole {
  if (value === "owner") {
    return "owner";
  }
  if (value === "admin") {
    return "admin";
  }
  return "user";
}

function changeOutcome(status: number): PlatformServiceAccountChangeOutcome {
  return status === 202 ? "accepted" : "applied";
}

function deleteOutcome(status: number): PlatformServiceAccountDeleteOutcome {
  return status === 202 ? "accepted" : "deleted";
}

function addOwnerOutcome(
  status: number,
): PlatformServiceAccountAddOwnerOutcome {
  return status === 201 ? "added" : "already-owner";
}

function toGateway(value: unknown): PlatformServiceAccountGateway {
  const record = asRecord(value);
  return {
    id: asString(record.id),
    name: asString(record.name),
    role: toGatewayRole(record.role),
    soleOwner: asBoolean(record.sole_owner),
  };
}

function toDirectoryUser(value: unknown): PlatformServiceAccountDirectoryUser {
  const record = asRecord(value);
  const email = asOptionalString(record.email);
  const name = asOptionalString(record.name);
  return {
    ...(email ? { email } : {}),
    ...(name ? { name } : {}),
    username: asString(record.username),
  };
}

/*
 * Request bodies carry only the named input fields. No body ever contains
 * `federated_credentials`, so no console path can send it (PLAT-PSA-24).
 */
function createBody(input: PlatformServiceAccountCreateInput) {
  return {
    ...(input.costCenter ? { cost_center: input.costCenter } : {}),
    ...(input.description ? { description: input.description } : {}),
    name: input.name,
  };
}

function updateBody(input: PlatformServiceAccountUpdateInput) {
  return {
    ...(input.costCenter === undefined
      ? {}
      : { cost_center: input.costCenter }),
    ...(input.description === undefined
      ? {}
      : { description: input.description }),
    ...(input.name === undefined ? {} : { name: input.name }),
  };
}

function accountPath(accountId: string, suffix = ""): string {
  return `${accountsPath}/${encodeURIComponent(accountId)}${suffix}`;
}

export function createPlatformServiceAccountControlPlaneAdapter(
  transportFor: PolicyTransportFactory,
): PlatformServiceAccountControlPlane {
  const read = (
    context: PlatformServiceAccountInvocationContext,
    method: PolicyRequestMethod,
    path: string,
    body?: unknown,
  ): Promise<unknown> =>
    transportFor(context.correlationId).request(method, path, {
      ...(body === undefined ? {} : { body }),
      signal: context.signal,
    });

  /** For endpoints whose success status carries meaning (200/201/202/204). */
  const send = (
    context: PlatformServiceAccountInvocationContext,
    method: PolicyRequestMethod,
    path: string,
    body?: unknown,
  ): Promise<PolicyTransportResponse> => {
    const transport = transportFor(context.correlationId);
    if (!transport.requestWithStatus) {
      return Promise.reject(
        new PlatformServiceAccountOperationError("unknown"),
      );
    }
    return transport.requestWithStatus(method, path, {
      ...(body === undefined ? {} : { body }),
      signal: context.signal,
    });
  };

  const changeState = (
    accountId: string,
    action: "disable" | "enable",
    context: PlatformServiceAccountInvocationContext,
  ) =>
    mapFailure(async () => {
      const response = await send(
        context,
        "POST",
        accountPath(accountId, `/${action}`),
      );
      return {
        account: toPlatformServiceAccount(response.body),
        outcome: changeOutcome(response.status),
      };
    });

  return {
    addOwner: (accountId, username, context) =>
      mapFailure(async () => {
        const response = await send(
          context,
          "POST",
          accountPath(accountId, "/owners"),
          { username },
        );
        return {
          outcome: addOwnerOutcome(response.status),
          owner: toPlatformServiceAccountOwner(response.body),
        };
      }),
    createAccount: (input, context) =>
      mapFailure(async () =>
        toPlatformServiceAccountSecretResult(
          await read(context, "POST", accountsPath, createBody(input)),
        ),
      ),
    deleteAccount: (accountId, context) =>
      mapFailure(async () => {
        const response = await send(context, "DELETE", accountPath(accountId));
        return deleteOutcome(response.status);
      }),
    disableAccount: (accountId, context) =>
      changeState(accountId, "disable", context),
    enableAccount: (accountId, context) =>
      changeState(accountId, "enable", context),
    getAccount: (accountId, context) =>
      mapFailure(async () =>
        toPlatformServiceAccountDetail(
          await read(context, "GET", accountPath(accountId)),
        ),
      ),
    getRepositoryLinkContext: (repositoryId, context) =>
      mapFailure(() =>
        readRepositoryLinkContext(
          transportFor(context.correlationId),
          repositoryId,
          context.signal,
        ),
      ),
    listAccounts: (request, context) =>
      mapFailure(async () => {
        const query = new URLSearchParams({
          order: request.order,
          page: String(request.page),
          size: String(request.size),
          sort: request.sort,
        });
        // Search and the cost center are bounded so every request URL stays
        // shorter than 2 KiB, whatever the caller passes (UIS-PERF-02 rule 1).
        const search = boundPlatformServiceAccountSearch(request.search);
        const costCenter = request.costCenter.slice(
          0,
          platformServiceAccountCostCenterMaxLength,
        );
        if (search) {
          query.set("search", search);
        }
        if (request.status) {
          query.set("status", request.status);
        }
        if (costCenter) {
          query.set("cost_center", costCenter);
        }
        const record = asRecord(
          await read(context, "GET", `${accountsPath}?${query.toString()}`),
        );
        return {
          items: asArray(record.items).map(toPlatformServiceAccount),
          page: asNumber(record.page) || request.page,
          size: asNumber(record.size) || request.size,
          total: asNumber(record.total),
        };
      }),
    listGateways: (accountId, request, context) =>
      mapFailure(async () => {
        const query = new URLSearchParams({
          page: String(request.page),
          size: String(request.size),
        });
        if (request.soleOwner) {
          query.set("sole_owner", "true");
        }
        const record = asRecord(
          await read(
            context,
            "GET",
            accountPath(accountId, `/gateways?${query.toString()}`),
          ),
        );
        return {
          hiddenCount: asNumber(record.hidden_count),
          items: asArray(record.items).map(toGateway),
          page: asNumber(record.page) || request.page,
          size: asNumber(record.size) || request.size,
          total: asNumber(record.total),
        };
      }),
    listOwners: (accountId, context) =>
      mapFailure(async () => {
        const record = asRecord(
          await read(context, "GET", accountPath(accountId, "/owners")),
        );
        return asArray(record.items).map(toPlatformServiceAccountOwner);
      }),
    regenerateSecret: (accountId, context) =>
      mapFailure(async () =>
        toPlatformServiceAccountSecretResult(
          await read(
            context,
            "POST",
            accountPath(accountId, "/regenerate_secret"),
          ),
        ),
      ),
    removeOwner: (accountId, userId, context) =>
      mapFailure(async () => {
        await read(
          context,
          "DELETE",
          accountPath(accountId, `/owners/${encodeURIComponent(userId)}`),
        );
      }),
    searchOwnerDirectory: (accountId, search, context) =>
      mapFailure(async () => {
        const query = new URLSearchParams({
          search: boundPlatformServiceAccountSearch(search),
        });
        const record = asRecord(
          await read(
            context,
            "GET",
            accountPath(accountId, `/owners/directory?${query.toString()}`),
          ),
        );
        return asArray(record.items).map(toDirectoryUser);
      }),
    updateAccount: (accountId, input, context) =>
      mapFailure(async () => {
        const body = updateBody(input);
        return toPlatformServiceAccount(
          await read(context, "PATCH", accountPath(accountId), body),
        );
      }),
  };
}
