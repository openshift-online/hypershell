import type {
  CiForge,
  CiSubjectEntry,
  CiTrustCreateInput,
  CiTrustListRequest,
  CiTrustOptions,
  CiTrustPage,
  CiTrustRecord,
  GatewayAccessCapabilities,
  GatewayAccessDefaultWorkspace,
  GatewayAccessGrantRecord,
  GatewayAccessPage,
  GatewayAccessRole,
  GatewayAccessServiceAccountLookup,
  GatewayControlPlane,
  GatewayDirectoryUser,
  GatewayGrantablePlatformServiceAccount,
  GatewayPlatformServiceAccountStatus,
  GatewayFailureCode,
  GatewayFailureKind,
  GatewayInvocationContext,
  GatewayListRequest,
  GatewayPlacement,
  GatewayPlacementAvailability,
  GatewayRecord,
  OpenShellGatewayServiceAccountCapabilities,
  OpenShellGatewayServiceAccountConnection,
  OpenShellGatewayServiceAccountCredential,
  OpenShellGatewayServiceAccountRecord,
  ProvisioningCondition,
  ProvisioningConditionStatus,
  RepositoryLinkContext,
  WorkspaceVisibility,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  defaultGatewayListRequest,
  GatewayOperationError,
  grantablePlatformServiceAccountPageSize,
  normalizeGatewayPlacementClusterIds,
} from "@openshift-online/hypershell-gateway-management-ui";
import {
  SDKAPIError,
  type Gateway,
  type GatewayAccessCapabilities as ApiGatewayAccessCapabilities,
  type GatewayAccessListItem as ApiGatewayAccessListItem,
  type GatewayDirectoryUser as ApiGatewayDirectoryUser,
  type ManagedCluster,
  type OpenShellGatewayServiceAccountCapabilities as ApiServiceAccountCapabilities,
  type OpenShellGatewayServiceAccountConnection as ApiServiceAccountConnection,
  type OpenShellGatewayServiceAccountCreateResponse,
  type OpenShellGatewayServiceAccountCredential as ApiServiceAccountCredential,
  type OpenShellGatewayServiceAccountGetResponse,
  type OpenShellGatewayServiceAccountListItem,
  type SDKClient,
} from "@openshift-online/hypershell-sdk";

import { boundPlatformServiceAccountSearch } from "../../application/platform-service-accounts/platform-service-account-types";
import {
  asArray,
  asBoolean,
  asNumber,
  asOptionalString,
  asRecord,
  asString,
  toGatewayEffectivePolicies,
} from "./policy-mapping";
import type { PolicyTransportFactory } from "./policy-transport";
import { readRepositoryLinkContext } from "./repository-registrations";

type GatewayApi = Pick<
  SDKClient["gateways"],
  "create" | "delete" | "get" | "list" | "update"
> &
  Partial<Pick<SDKClient["gateways"], "placementAvailability">>;
type ManagedClusterApi = Pick<SDKClient["managedClusters"], "get" | "list">;
type ServiceAccountApi = Pick<
  SDKClient["openShellGatewayServiceAccounts"],
  "create" | "delete" | "get" | "list" | "revoke" | "updateRole"
>;
type GatewayAccessApi = Pick<
  SDKClient["gatewayAccesses"],
  "create" | "delete" | "list" | "searchDirectory" | "update"
>;
interface GatewayApiClient {
  gatewayAccesses: GatewayAccessApi;
  gateways: GatewayApi;
  managedClusters: ManagedClusterApi;
  openShellGatewayServiceAccounts: ServiceAccountApi;
}
type GatewayApiFactory = (correlationId: string) => GatewayApiClient;

const placementPageSize = defaultGatewayListRequest.size;

const gatewaySortFields = {
  activeSandboxes: "active_sandbox_count",
  cluster: "cluster_id",
  created: "created_at",
  endpoint: "route_address",
  exposedServices: "exposed_service_count",
  name: "name",
  owner: "created_by",
  status: "status",
  version: "gateway_version",
} as const satisfies Record<GatewayListRequest["sortField"], string>;

/**
 * Declared batch size of the ManagedCluster capability lookup (UIS-PERF-02
 * rule 3, WEB-UDOC-07). 25 quoted ids keep every request URL under 2 KiB, and
 * a gateway page of at most 100 gateways needs at most 4 batches.
 */
export const MANAGED_CLUSTER_LOOKUP_BATCH_SIZE = 25;

function escapeIlikeLiteral(value: string): string {
  // Escape backslashes first so the escapes added for SQL wildcards remain
  // single escapes rather than being escaped again.
  return escapeSearchLiteral(value)
    .replaceAll("\\", "\\\\")
    .replaceAll("%", "\\%")
    .replaceAll("_", "\\_");
}

function escapeSearchLiteral(value: string): string {
  return value.replaceAll("'", "''");
}

function gatewaySearch(
  value: string,
  searchCreatedBy: boolean,
): string | undefined {
  const query = value.trim();
  if (!query) {
    return undefined;
  }
  const literal = escapeIlikeLiteral(query);
  const fields = [
    "name",
    "cluster_id",
    "status",
    "route_address",
    "external_dns",
  ];
  if (searchCreatedBy) {
    fields.push("gateway_creators.username");
  }
  return fields.map((field) => `${field} ilike '%${literal}%'`).join(" or ");
}

function apiClient(
  factory: GatewayApiFactory,
  context: GatewayInvocationContext,
): GatewayApiClient {
  return factory(context.correlationId);
}

function jsonObject(value: string): Record<string, unknown> | undefined {
  try {
    const parsed: unknown = JSON.parse(value);
    return typeof parsed === "object" &&
      parsed !== null &&
      !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : undefined;
  } catch {
    return undefined;
  }
}

function endpointFromRouteAddress(routeAddress: string): string | undefined {
  if (!routeAddress) {
    return undefined;
  }
  return routeAddress.replace(/^grpcs?:\/\//u, "");
}

const validConditionStatuses = new Set<string>([
  "Pending",
  "InProgress",
  "Complete",
  "Failed",
]);

function parseProvisioningConditions(
  raw: unknown,
): readonly ProvisioningCondition[] | undefined {
  if (!raw) {
    return undefined;
  }
  try {
    const parsed: unknown = typeof raw === "string" ? JSON.parse(raw) : raw;
    if (!Array.isArray(parsed)) {
      return undefined;
    }
    const conditions: ProvisioningCondition[] = [];
    for (const item of parsed) {
      if (typeof item !== "object" || item === null) {
        continue;
      }
      const record = item as Record<string, unknown>;
      const type = typeof record.type === "string" ? record.type : "";
      const status =
        typeof record.condition_status === "string"
          ? record.condition_status
          : "";
      if (!type || !validConditionStatuses.has(status)) {
        continue;
      }
      conditions.push({
        conditionStatus: status as ProvisioningConditionStatus,
        message: typeof record.message === "string" ? record.message : "",
        type,
      });
    }
    return conditions.length > 0 ? conditions : undefined;
  } catch {
    return undefined;
  }
}

function toGatewayRecord(gateway: Gateway): GatewayRecord {
  const oidc = jsonObject(gateway.oidc);
  const oidcAudience = optionalString(oidc?.audience);
  const oidcClientId = optionalString(oidc?.client_id);
  const oidcIssuer = optionalString(oidc?.issuer);
  const createdBy = optionalString(gateway.created_by);
  const createdByServiceAccountId = optionalString(
    gateway.created_by_service_account_id,
  );
  const exposedServiceCount =
    "exposed_service_count" in gateway
      ? optionalNumber(gateway.exposed_service_count)
      : undefined;
  const activeSandboxCount = optionalNumber(gateway.active_sandbox_count);
  const consoleUrl = optionalString(gateway.console_address);
  const gatewayVersion = optionalString(gateway.gateway_version);
  const provisioningConditions = parseProvisioningConditions(
    gateway.provisioning_conditions,
  );

  return {
    ...(exposedServiceCount !== undefined ? { exposedServiceCount } : {}),
    ...(activeSandboxCount !== undefined ? { activeSandboxCount } : {}),
    ...("can_manage_services" in gateway &&
    typeof gateway.can_manage_services === "boolean"
      ? { canManageServices: gateway.can_manage_services }
      : {}),
    ...(typeof gateway.can_delete === "boolean"
      ? { canDelete: gateway.can_delete }
      : {}),
    ...(typeof gateway.can_edit === "boolean"
      ? { canEdit: gateway.can_edit }
      : {}),
    clusterId: gateway.cluster_id,
    ...(consoleUrl ? { consoleUrl } : {}),
    ...(gateway.created_at ? { createdAt: gateway.created_at } : {}),
    ...(createdBy ? { createdBy } : {}),
    ...(createdByServiceAccountId ? { createdByServiceAccountId } : {}),
    externalDns:
      gateway.external_dns || endpointFromRouteAddress(gateway.route_address),
    ...(gatewayVersion ? { gatewayVersion } : {}),
    id: gateway.id,
    name: gateway.name,
    namespace: gateway.namespace,
    ...(oidcAudience ? { oidcAudience } : {}),
    ...(oidcClientId ? { oidcClientId } : {}),
    ...(oidcIssuer ? { oidcIssuer } : {}),
    phase: gateway.phase,
    ...(provisioningConditions ? { provisioningConditions } : {}),
    status: gateway.status,
  };
}

function optionalString(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

function workspaceNames(value: unknown): string[] {
  return Array.isArray(value) && value.every((name) => typeof name === "string")
    ? value
    : [];
}

function toWorkspaceVisibility(value: unknown): WorkspaceVisibility {
  if (
    typeof value === "object" &&
    value !== null &&
    "status" in value &&
    value.status === "unavailable"
  ) {
    const detail =
      "message" in value && typeof value.message === "string" && value.message
        ? value.message
        : undefined;
    return detail === undefined
      ? { status: "unavailable" }
      : { detail, status: "unavailable" };
  }
  // An API server that predates workspace_visibility fails the whole list
  // when memberships are unavailable, so a missing value means available.
  return { status: "available" };
}

type ApiServiceAccountRecord =
  | OpenShellGatewayServiceAccountCreateResponse
  | OpenShellGatewayServiceAccountGetResponse
  | OpenShellGatewayServiceAccountListItem;

/**
 * Maps the tracked default-workspace membership of a grant (GTW-ACC-19) or a
 * service account (GTW-BOOT-04). An unrecognized status is left out, so the
 * console never presents it as ready.
 */
function toAccessDefaultWorkspace(
  value:
    | ApiGatewayAccessListItem["default_workspace"]
    | ApiServiceAccountRecord["default_workspace"],
): GatewayAccessDefaultWorkspace | undefined {
  switch (value?.status) {
    case "pending":
      return { status: "pending" };
    case "ready":
      return { status: "ready" };
    case "failed": {
      const message = optionalString(value.message);
      const reason = optionalString(value.reason);
      return {
        ...(message ? { message } : {}),
        ...(reason ? { reason } : {}),
        status: "failed",
      };
    }
    default:
      return undefined;
  }
}

function toAccessGrantRecord(
  item: ApiGatewayAccessListItem,
): GatewayAccessGrantRecord {
  const defaultWorkspace = toAccessDefaultWorkspace(item.default_workspace);
  const email = optionalString(item.email);
  const name = optionalString(item.name);
  const serviceAccountId = optionalString(item.service_account_id);
  const clientId = optionalString(item.client_id);
  return {
    // Platform service account fields are joined by the server; the console
    // issues no per-row account lookup (WEB-ACC-09).
    ...(serviceAccountId
      ? {
          canViewServiceAccount: item.can_view_service_account === true,
          ...(clientId ? { clientId } : {}),
          serviceAccountId,
        }
      : {}),
    ...(defaultWorkspace ? { defaultWorkspace } : {}),
    ...(email ? { email } : {}),
    grantedAt: item.granted_at,
    ...(name ? { name } : {}),
    role: item.role,
    roleBindingId: item.role_binding_id,
    userId: item.user_id,
    username: item.username,
    workspaces: workspaceNames(item.workspaces),
  };
}

const platformServiceAccountStatuses: readonly GatewayPlatformServiceAccountStatus[] =
  ["degraded", "deleting", "disabled", "error", "provisioning", "ready"];

/** An unknown status is treated as not grantable, never as ready. */
function toPlatformServiceAccountStatus(
  value: unknown,
): GatewayPlatformServiceAccountStatus {
  return (
    platformServiceAccountStatuses.find((status) => status === value) ?? "error"
  );
}

function toAccessRole(value: unknown): GatewayAccessRole | undefined {
  return value === "owner" || value === "admin" || value === "user"
    ? value
    : undefined;
}

function toGrantablePlatformServiceAccount(
  value: unknown,
): GatewayGrantablePlatformServiceAccount {
  const record = asRecord(value);
  const subject = optionalString(record.subject);
  // A disabled account may keep its last status, so disabled_at wins.
  const status = optionalString(record.disabled_at)
    ? "disabled"
    : toPlatformServiceAccountStatus(record.status);
  return {
    clientId: asString(record.client_id),
    id: asString(record.id),
    name: asString(record.name),
    status,
    ...(subject ? { subject } : {}),
  };
}

function toServiceAccountLookup(
  value: unknown,
): GatewayAccessServiceAccountLookup {
  const record = asRecord(value);
  const hasAccess = asBoolean(record.has_access);
  const role = toAccessRole(record.role);
  return {
    hasAccess,
    id: asString(record.id),
    name: asString(record.name),
    ...(hasAccess && role ? { role } : {}),
    status: toPlatformServiceAccountStatus(record.status),
  };
}

function toAccessCapabilities(
  capabilities: ApiGatewayAccessCapabilities,
): GatewayAccessCapabilities {
  return {
    ...(capabilities.caller_role
      ? { callerRole: capabilities.caller_role }
      : {}),
    canManageAccess: capabilities.can_manage_access,
    canManageOwners: capabilities.can_manage_owners,
  };
}

function toDirectoryUser(user: ApiGatewayDirectoryUser): GatewayDirectoryUser {
  const email = optionalString(user.email);
  const name = optionalString(user.name);
  const subject = optionalString(user.subject);
  return {
    ...(email ? { email } : {}),
    ...(name ? { name } : {}),
    ...(subject ? { subject } : {}),
    username: user.username,
  };
}

function toServiceAccountRecord(
  account: ApiServiceAccountRecord,
): OpenShellGatewayServiceAccountRecord {
  const defaultWorkspace = toAccessDefaultWorkspace(account.default_workspace);
  const description = optionalString(account.description);
  const lastError = optionalString(account.last_error);
  const revokedAt = optionalString(account.revoked_at);
  return {
    clientId: account.client_id,
    createdAt: account.created_at,
    createdByUserId: account.created_by_user_id,
    ...(defaultWorkspace ? { defaultWorkspace } : {}),
    ...(description ? { description } : {}),
    expiresAt: account.expires_at,
    gatewayId: account.gateway_id,
    id: account.id,
    ...(lastError ? { lastError } : {}),
    name: account.name,
    ...(revokedAt ? { revokedAt } : {}),
    role: account.role,
    status: account.status,
    subject: account.subject,
    updatedAt: account.updated_at,
    workspaces: workspaceNames(account.workspaces),
  };
}

function toServiceAccountConnection(
  connection: ApiServiceAccountConnection,
): OpenShellGatewayServiceAccountConnection {
  return {
    accessTokenLifetimeSeconds: connection.access_token_lifetime_seconds,
    audience: connection.audience,
    clientId: connection.client_id,
    ...(connection.gateway_endpoint
      ? { gatewayEndpoint: connection.gateway_endpoint }
      : {}),
    gatewayName: connection.gateway_name,
    issuer: connection.issuer,
    tokenEndpoint: connection.token_endpoint,
  };
}

function toServiceAccountCredential(
  credential: ApiServiceAccountCredential,
): OpenShellGatewayServiceAccountCredential {
  return {
    ...toServiceAccountConnection(credential),
    clientSecret: credential.client_secret,
  };
}

function toServiceAccountCapabilities(
  capabilities: ApiServiceAccountCapabilities,
): OpenShellGatewayServiceAccountCapabilities {
  return {
    allowedRoles: capabilities.allowed_roles,
    canCreate: capabilities.can_create,
    canManageAll: capabilities.can_manage_all,
    expirationPolicy: {
      defaultSeconds: capabilities.expiration_policy.default_seconds,
      maximumSeconds: capabilities.expiration_policy.maximum_seconds,
      minimumSeconds: capabilities.expiration_policy.minimum_seconds,
    },
  };
}

function optionalNumber(value: unknown): number | undefined {
  return typeof value === "number" ? value : undefined;
}

const registeredPlacementFilter = "oidc_subject <> ''";

function toGatewayPlacement(cluster: ManagedCluster): GatewayPlacement {
  const status = optionalString(cluster.status);
  const capabilities = Array.isArray(cluster.capabilities)
    ? cluster.capabilities.filter(
        (label): label is string => typeof label === "string",
      )
    : [];
  return {
    ...(capabilities.length > 0 ? { capabilities } : {}),
    id: cluster.id,
    name: cluster.name,
    ...(status ? { status } : {}),
  };
}

function gatewayFailureKind(statusCode: number): GatewayFailureKind {
  if (statusCode === 401 || statusCode === 403) {
    return "denied";
  }
  if (statusCode === 404) {
    return "not-found";
  }
  if (statusCode === 409) {
    return "conflict";
  }
  if (statusCode === 408 || statusCode === 429 || statusCode >= 500) {
    return "unavailable";
  }
  return "unknown";
}

function gatewayFailureCode(code: string): GatewayFailureCode | undefined {
  if (code === "service_account_name_exists") {
    return "service-account-name-exists";
  }
  if (code === "role_not_allowed") {
    return "role-not-allowed";
  }
  return undefined;
}

async function mapFailure<T>(task: () => Promise<T>): Promise<T> {
  try {
    return await task();
  } catch (error) {
    if (error instanceof SDKAPIError) {
      const code = gatewayFailureCode(error.code);
      throw new GatewayOperationError(gatewayFailureKind(error.statusCode), {
        cause: error,
        code,
        operationId: error.operationId || undefined,
      });
    }
    throw error;
  }
}

function toCiForge(value: unknown): CiForge | undefined {
  return value === "github" || value === "gitlab" || value === "forgejo"
    ? value
    : undefined;
}

/**
 * Keeps every subject key the API sends, including a key this console does
 * not know, in API order (WEB-CIT-03). A string array (the GitHub `events`
 * list) keeps its order.
 */
function toCiSubject(value: unknown): CiSubjectEntry[] {
  const entries: CiSubjectEntry[] = [];
  for (const [key, raw] of Object.entries(asRecord(value))) {
    if (typeof raw === "boolean") {
      entries.push({ key, value: raw });
    } else if (typeof raw === "string" && raw !== "") {
      entries.push({ key, value: raw });
    } else if (Array.isArray(raw)) {
      const values = raw.filter(
        (item): item is string => typeof item === "string" && item !== "",
      );
      if (values.length > 0) {
        entries.push({ key, value: values });
      }
    }
  }
  return entries;
}

function toCiTrust(value: unknown): CiTrustRecord {
  const record = asRecord(value);
  const status = asRecord(record.status);
  const exchangeEndpoint = asOptionalString(status.exchange_endpoint);
  const workflowHint = asOptionalString(status.workflow_hint);
  const workspace = asOptionalString(status.workspace);
  const registeredRepositoryId = asOptionalString(
    record.registered_repository_id,
  );
  const repositoryId = asOptionalString(record.repository_id);
  const repositoryRegistration = asOptionalString(
    record.repository_registration,
  );
  const sourceCommitSha = asOptionalString(record.source_commit_sha);
  const sourcePath = asOptionalString(record.source_path);
  return {
    ciProviderId: asString(record.ci_provider_id),
    createdAt: asString(record.created_at),
    gatewayId: asString(record.gateway_id),
    id: asString(record.id),
    name: asString(record.name),
    ...(registeredRepositoryId ? { registeredRepositoryId } : {}),
    ...(repositoryId ? { repositoryId } : {}),
    ...(repositoryRegistration ? { repositoryRegistration } : {}),
    role: asString(record.role),
    ...(sourceCommitSha ? { sourceCommitSha } : {}),
    ...(sourcePath ? { sourcePath } : {}),
    status: {
      ...(exchangeEndpoint ? { exchangeEndpoint } : {}),
      ...(workflowHint ? { workflowHint } : {}),
      ...(workspace ? { workspace } : {}),
    },
    subject: toCiSubject(record.subject),
    updatedAt: asString(record.updated_at),
  };
}

function toCiTrustPage(value: unknown): CiTrustPage {
  const record = asRecord(value);
  return {
    items: asArray(record.items).map(toCiTrust),
    page: asNumber(record.page),
    size: asNumber(record.size),
    total: asNumber(record.total),
  };
}

function toCiTrustOptions(value: unknown): CiTrustOptions {
  const record = asRecord(value);
  return {
    allowedRoles: asArray(record.allowed_roles).filter(
      (role): role is string => typeof role === "string" && role !== "",
    ),
    brokerAvailable: asBoolean(record.broker_available),
    canManage: asBoolean(record.can_manage),
    gatewayId: asString(record.gateway_id),
    providers: asArray(record.providers).map((item) => {
      const provider = asRecord(item);
      const forge = toCiForge(provider.forge);
      return {
        ...(forge ? { forge } : {}),
        id: asString(provider.id),
        name: asString(provider.name),
        ready: asBoolean(provider.ready),
      };
    }),
    providersTotal: asNumber(record.providers_total),
  };
}

function toCiTrustCreateBody(input: CiTrustCreateInput) {
  return {
    ci_provider_id: input.ciProviderId,
    gateway_id: input.gatewayId,
    ...(input.name ? { name: input.name } : {}),
    role: input.role,
    subject: input.subject,
  };
}

/**
 * Like `mapFailure`, and a `400` maps to `invalid` with the API reason, whose
 * reason code the CI trust form presents (WEB-CIT-08).
 */
async function mapCiTrustFailure<T>(task: () => Promise<T>): Promise<T> {
  try {
    return await task();
  } catch (error) {
    if (error instanceof SDKAPIError && error.statusCode === 400) {
      throw new GatewayOperationError("invalid", {
        cause: error,
        detail: error.reason,
        operationId: error.operationId || undefined,
      });
    }
    throw error;
  }
}

export function createGatewayControlPlaneAdapter(
  apiFactory: GatewayApiFactory,
  policyTransportFactory?: PolicyTransportFactory,
): GatewayControlPlane {
  return {
    ...(policyTransportFactory
      ? {
          // The accounts the caller can see (PLAT-PSA-06): one page of a
          // declared size, sorted by name; the search is bounded so the URL
          // stays short (UIS-PERF-02 rules 1-2).
          async findGrantablePlatformServiceAccounts(
            search: string,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(async () => {
              const query = new URLSearchParams({
                order: "asc",
                page: "1",
                size: String(grantablePlatformServiceAccountPageSize),
                sort: "name",
              });
              const bounded = boundPlatformServiceAccountSearch(search);
              if (bounded) {
                query.set("search", bounded);
              }
              const record = asRecord(
                await policyTransportFactory(context.correlationId).request(
                  "GET",
                  `/api/hypershell/v1/platform_service_accounts?${query.toString()}`,
                  { signal: context.signal },
                ),
              );
              return {
                items: asArray(record.items).map(
                  toGrantablePlatformServiceAccount,
                ),
                total: asNumber(record.total),
              };
            });
          },
          // The subject of an account the caller may read (PLAT-PSA-06), for
          // the workspace command of one access row.
          async getPlatformServiceAccountSubject(
            serviceAccountId: string,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(async () =>
              asString(
                asRecord(
                  await policyTransportFactory(context.correlationId).request(
                    "GET",
                    `/api/hypershell/v1/platform_service_accounts/${encodeURIComponent(serviceAccountId)}`,
                    { signal: context.signal },
                  ),
                ).subject,
              ),
            );
          },
          // Finds any platform service account by its exact client ID on this
          // gateway (GTW-ACC-16).
          async lookupGatewayAccessServiceAccount(
            gatewayId: string,
            clientId: string,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(async () => {
              const query = new URLSearchParams({ client_id: clientId });
              return toServiceAccountLookup(
                await policyTransportFactory(context.correlationId).request(
                  "GET",
                  `/api/hypershell/v1/gateways/${encodeURIComponent(gatewayId)}/access/service_account?${query.toString()}`,
                  { signal: context.signal },
                ),
              );
            });
          },
          // The CI trusts of one gateway (WEB-CIT-02): one server page,
          // ordered by name (UIS-PERF-02).
          async listCiTrusts(
            gatewayId: string,
            request: CiTrustListRequest,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(async () => {
              const query = new URLSearchParams({
                orderBy: "name asc",
                page: String(request.page),
                search: `gateway_id = '${escapeSearchLiteral(gatewayId)}'`,
                size: String(request.size),
              });
              return toCiTrustPage(
                await policyTransportFactory(context.correlationId).request(
                  "GET",
                  `/api/hypershell/ext/ci_trusts?${query.toString()}`,
                  { signal: context.signal },
                ),
              );
            });
          },
          async getCiTrustOptions(
            gatewayId: string,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(async () => {
              const query = new URLSearchParams({ gateway_id: gatewayId });
              return toCiTrustOptions(
                await policyTransportFactory(context.correlationId).request(
                  "GET",
                  `/api/hypershell/ext/ci_trusts/options?${query.toString()}`,
                  { signal: context.signal },
                ),
              );
            });
          },
          async createCiTrust(
            input: CiTrustCreateInput,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(() =>
              mapCiTrustFailure(async () =>
                toCiTrust(
                  await policyTransportFactory(context.correlationId).request(
                    "POST",
                    "/api/hypershell/ext/ci_trusts",
                    {
                      body: toCiTrustCreateBody(input),
                      signal: context.signal,
                    },
                  ),
                ),
              ),
            );
          },
          async deleteCiTrust(
            ciTrustId: string,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(async () => {
              await policyTransportFactory(context.correlationId).request(
                "DELETE",
                `/api/hypershell/ext/ci_trusts/${encodeURIComponent(ciTrustId)}`,
                { signal: context.signal },
              );
            });
          },
          // The `Repository` fields of the source links of an imported
          // resource (WEB-UIEX-10): one read by ID, mapped to only those
          // fields. `403` and `404` become denied and not found, which the
          // query does not retry.
          async getRepositoryLinkContext(
            repositoryId: string,
            context: GatewayInvocationContext,
          ): Promise<RepositoryLinkContext> {
            return mapFailure(() =>
              readRepositoryLinkContext(
                policyTransportFactory(context.correlationId),
                repositoryId,
                context.signal,
              ),
            );
          },
          async getGatewayEffectivePolicies(
            gatewayId: string,
            context: GatewayInvocationContext,
          ) {
            return mapFailure(async () =>
              toGatewayEffectivePolicies(
                await policyTransportFactory(context.correlationId).request(
                  "GET",
                  `/api/hypershell/v1/gateways/${encodeURIComponent(gatewayId)}/effective_policies`,
                  { signal: context.signal },
                ),
              ),
            );
          },
        }
      : {}),
    async changeGatewayAccessRole(gatewayId, userId, role, context) {
      return mapFailure(async () => {
        const response = await apiClient(
          apiFactory,
          context,
        ).gatewayAccesses.update(
          gatewayId,
          userId,
          { role },
          { signal: context.signal },
        );
        return toAccessGrantRecord(response);
      });
    },
    async grantGatewayAccess(gatewayId, input, context) {
      return mapFailure(async () => {
        const response = await apiClient(
          apiFactory,
          context,
        ).gatewayAccesses.create(
          gatewayId,
          {
            ...(input.skipDefaultWorkspaceBootstrap === undefined
              ? {}
              : {
                  skip_default_workspace_bootstrap:
                    input.skipDefaultWorkspaceBootstrap,
                }),
            role: input.role,
            // A grant names exactly one subject (GTW-ACC-04, WEB-ACC-13).
            ...(input.serviceAccountId === undefined
              ? {
                  ...(input.subject === undefined
                    ? {}
                    : { subject: input.subject }),
                  username: input.username,
                }
              : { service_account_id: input.serviceAccountId }),
          },
          { signal: context.signal },
        );
        return toAccessGrantRecord(response);
      });
    },
    async listGatewayAccess(gatewayId, request, context) {
      return mapFailure(async (): Promise<GatewayAccessPage> => {
        const response = await apiClient(
          apiFactory,
          context,
        ).gatewayAccesses.list(
          gatewayId,
          {
            order: request.order,
            page: request.page,
            ...(request.role ? { role: request.role } : {}),
            ...(request.search ? { search: request.search } : {}),
            size: request.size,
            sort: request.sort,
            ...(request.type ? { type: request.type } : {}),
            ...(request.workspace ? { workspace: request.workspace } : {}),
          },
          { signal: context.signal },
        );
        return {
          capabilities: toAccessCapabilities(response.capabilities),
          items: response.items.map(toAccessGrantRecord),
          page: response.page,
          size: response.size,
          total: response.total,
          workspaceVisibility: toWorkspaceVisibility(
            response.workspace_visibility,
          ),
          workspaces: workspaceNames(response.workspaces),
        };
      });
    },
    async revokeGatewayAccess(gatewayId, userId, context) {
      await mapFailure(() =>
        apiClient(apiFactory, context).gatewayAccesses.delete(
          gatewayId,
          userId,
          { signal: context.signal },
        ),
      );
    },
    async searchGatewayDirectory(gatewayId, search, context) {
      return mapFailure(async () => {
        const response = await apiClient(
          apiFactory,
          context,
        ).gatewayAccesses.searchDirectory(gatewayId, search, {
          signal: context.signal,
        });
        return response.items.map(toDirectoryUser);
      });
    },
    async createOpenShellGatewayServiceAccount(gatewayId, input, context) {
      return mapFailure(async () => {
        const response = await apiClient(
          apiFactory,
          context,
        ).openShellGatewayServiceAccounts.create(
          gatewayId,
          {
            ...(input.description === undefined
              ? {}
              : { description: input.description }),
            expires_at: input.expiresAt,
            name: input.name,
            role: input.role,
            ...(input.skipDefaultWorkspaceBootstrap === undefined
              ? {}
              : {
                  skip_default_workspace_bootstrap:
                    input.skipDefaultWorkspaceBootstrap,
                }),
          },
          { signal: context.signal },
        );
        return {
          credential: toServiceAccountCredential(response.credential),
          serviceAccount: toServiceAccountRecord(response),
        };
      });
    },
    async deleteOpenShellGatewayServiceAccount(
      gatewayId,
      serviceAccountId,
      context,
    ) {
      await mapFailure(() =>
        apiClient(apiFactory, context).openShellGatewayServiceAccounts.delete(
          gatewayId,
          serviceAccountId,
          {
            signal: context.signal,
          },
        ),
      );
    },
    async findGatewayPlacements(search, context) {
      return mapFailure(async () => {
        const normalizedSearch = search.trim();
        const literal = escapeIlikeLiteral(normalizedSearch);
        // Only a cluster whose control plane has self-registered (non-empty
        // oidc_subject) can host a gateway; the API rejects any other
        // cluster_id, so never offer one as a placement.
        const search_ = literal
          ? `${registeredPlacementFilter} and name ilike '%${literal}%'`
          : registeredPlacementFilter;
        const result = await apiClient(
          apiFactory,
          context,
        ).managedClusters.list(
          {
            orderBy: "name asc",
            page: 1,
            search: search_,
            size: placementPageSize,
          },
          { signal: context.signal },
        );
        const expectedItemCount = Math.min(placementPageSize, result.total);
        if (
          result.page !== 1 ||
          result.total < 0 ||
          result.items.length !== expectedItemCount
        ) {
          throw new GatewayOperationError("unavailable");
        }
        return {
          hasMore: result.total > result.items.length,
          items: result.items.map(toGatewayPlacement),
        };
      });
    },
    async getGatewayPlacementAvailability(selectors, context) {
      return mapFailure(async () => {
        const gatewaysApi = apiClient(apiFactory, context).gateways;
        if (!gatewaysApi.placementAvailability) {
          throw new Error("placement availability API is unavailable");
        }
        const availability = await gatewaysApi.placementAvailability(
          { selectors: selectors.map((selector) => [...selector]) },
          { signal: context.signal },
        );
        return {
          placements: availability.placements.map((placement) => ({
            available: placement.available,
            reason: placement.reason,
            selector: placement.selector,
          })),
        } satisfies GatewayPlacementAvailability;
      });
    },
    async getGatewayPlacement(clusterId, context) {
      return mapFailure(async () =>
        toGatewayPlacement(
          await apiClient(apiFactory, context).managedClusters.get(clusterId, {
            signal: context.signal,
          }),
        ),
      );
    },
    async getGatewayPlacements(clusterIds, context) {
      return mapFailure(async () => {
        const normalizedClusterIds =
          normalizeGatewayPlacementClusterIds(clusterIds);
        if (normalizedClusterIds.length === 0) {
          return [];
        }

        // Deduplicated, declared batches (UIS-PERF-02 rule 3, WEB-UDOC-07.02):
        // each request carries at most MANAGED_CLUSTER_LOOKUP_BATCH_SIZE ids
        // and the constant page size, so its URL stays under 2 KiB.
        const uniqueClusterIds = [...new Set(normalizedClusterIds)];
        const batches: string[][] = [];
        for (
          let start = 0;
          start < uniqueClusterIds.length;
          start += MANAGED_CLUSTER_LOOKUP_BATCH_SIZE
        ) {
          batches.push(
            uniqueClusterIds.slice(
              start,
              start + MANAGED_CLUSTER_LOOKUP_BATCH_SIZE,
            ),
          );
        }
        const client = apiClient(apiFactory, context);
        const results = await Promise.all(
          batches.map(async (batch) => {
            const requestedClusterIds = new Set(batch);
            // eslint-disable-next-line no-restricted-syntax -- UIS-PERF-02: the id list is bounded by MANAGED_CLUSTER_LOOKUP_BATCH_SIZE (25).
            const search = `id in (${batch
              .map((clusterId) => `'${escapeSearchLiteral(clusterId)}'`)
              .join(", ")})`;
            const result = await client.managedClusters.list(
              {
                orderBy: "id asc",
                page: 1,
                search,
                size: MANAGED_CLUSTER_LOOKUP_BATCH_SIZE,
              },
              { signal: context.signal },
            );
            const returnedClusterIds = result.items.map(({ id }) => id);
            if (
              result.page !== 1 ||
              result.total < 0 ||
              result.total > batch.length ||
              result.items.length !== result.total ||
              new Set(returnedClusterIds).size !== returnedClusterIds.length ||
              returnedClusterIds.some(
                (clusterId) => !requestedClusterIds.has(clusterId),
              )
            ) {
              throw new GatewayOperationError("unavailable");
            }
            return result.items;
          }),
        );
        return results.flat().map(toGatewayPlacement);
      });
    },
    async getGateway(gatewayId, context) {
      return mapFailure(async () =>
        toGatewayRecord(
          await apiClient(apiFactory, context).gateways.get(gatewayId, {
            signal: context.signal,
          }),
        ),
      );
    },
    async getOpenShellGatewayServiceAccount(
      gatewayId,
      serviceAccountId,
      context,
    ) {
      return mapFailure(async () => {
        const response = await apiClient(
          apiFactory,
          context,
        ).openShellGatewayServiceAccounts.get(gatewayId, serviceAccountId, {
          signal: context.signal,
        });
        return {
          connection: toServiceAccountConnection(response.connection),
          serviceAccount: toServiceAccountRecord(response),
        };
      });
    },
    async listGateways(request, context) {
      return mapFailure(async () => {
        const search = gatewaySearch(
          request.search,
          request.searchCreatedBy ?? false,
        );
        const result = await apiClient(apiFactory, context).gateways.list(
          {
            orderBy: `${gatewaySortFields[request.sortField]} ${request.sortDirection}`,
            page: request.page,
            ...(search === undefined ? {} : { search }),
            size: request.size,
            // Request the ownership filter server-side so it is applied before
            // pagination with accurate totals (WEB-UIEX-07); never filter the
            // already-paginated page on the client.
            ...(request.onlyMine ? { mine: true } : {}),
          },
          { signal: context.signal },
        );
        const pageOffset = (request.page - 1) * request.size;
        const expectedItemCount = Math.max(
          0,
          Math.min(request.size, result.total - pageOffset),
        );
        if (
          result.page !== request.page ||
          result.total < 0 ||
          result.items.length !== expectedItemCount
        ) {
          throw new GatewayOperationError("unavailable");
        }
        return {
          items: result.items.map(toGatewayRecord),
          page: result.page,
          size: request.size,
          total: result.total,
          // The toggle-visibility flag is advertised only over the caller's
          // authorized list (WEB-API-01); default to false when absent.
          hasOtherOwnedGateways: result.has_other_owned_gateways ?? false,
        };
      });
    },
    async listOpenShellGatewayServiceAccounts(gatewayId, request, context) {
      return mapFailure(async () => {
        const result = await apiClient(
          apiFactory,
          context,
        ).openShellGatewayServiceAccounts.list(
          gatewayId,
          {
            order: request.order,
            page: request.page,
            search: request.search,
            size: request.size,
            sort: request.sort,
            ...(request.status === undefined ? {} : { status: request.status }),
          },
          { signal: context.signal },
        );
        const pageOffset = (request.page - 1) * request.size;
        const expectedItemCount = Math.max(
          0,
          Math.min(request.size, result.total - pageOffset),
        );
        if (
          result.page !== request.page ||
          result.total < 0 ||
          result.items.length !== expectedItemCount
        ) {
          throw new GatewayOperationError("unavailable");
        }
        return {
          capabilities: toServiceAccountCapabilities(result.capabilities),
          items: result.items.map(toServiceAccountRecord),
          page: result.page,
          size: result.size,
          total: result.total,
          workspaceVisibility: toWorkspaceVisibility(
            result.workspace_visibility,
          ),
        };
      });
    },
    async provisionGateway(input, context) {
      if (input.placement === undefined) {
        throw new GatewayOperationError("unknown", {
          cause: new Error("gateway placement intent is required"),
        });
      }
      const placement = input.placement;
      return mapFailure(async () =>
        toGatewayRecord(
          await apiClient(apiFactory, context).gateways.create(
            {
              name: input.name,
              placement,
            },
            { signal: context.signal },
          ),
        ),
      );
    },
    async removeGateway(gatewayId, context) {
      await mapFailure(() =>
        apiClient(apiFactory, context).gateways.delete(gatewayId, {
          signal: context.signal,
        }),
      );
    },
    async renameGateway(gatewayId, name, context) {
      return mapFailure(async () =>
        toGatewayRecord(
          await apiClient(apiFactory, context).gateways.update(
            gatewayId,
            { name },
            { signal: context.signal },
          ),
        ),
      );
    },
    async revokeOpenShellGatewayServiceAccount(
      gatewayId,
      serviceAccountId,
      context,
    ) {
      return mapFailure(async () =>
        toServiceAccountRecord(
          await apiClient(
            apiFactory,
            context,
          ).openShellGatewayServiceAccounts.revoke(
            gatewayId,
            serviceAccountId,
            { signal: context.signal },
          ),
        ),
      );
    },
    async updateOpenShellGatewayServiceAccountRole(
      gatewayId,
      serviceAccountId,
      input,
      context,
    ) {
      return mapFailure(async () =>
        toServiceAccountRecord(
          await apiClient(
            apiFactory,
            context,
          ).openShellGatewayServiceAccounts.updateRole(
            gatewayId,
            serviceAccountId,
            {
              role: input.role,
              ...(input.description !== undefined
                ? { description: input.description }
                : {}),
            },
            { signal: context.signal },
          ),
        ),
      );
    },
  };
}
