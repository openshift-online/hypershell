import type {
  CiTrustCreateInput,
  CiTrustListRequest,
  CiTrustOptions,
  CiTrustPage,
  CiTrustRecord,
} from "./ci-trust-types";
import type { GatewayEffectivePolicies } from "./policy-types";
import type { RepositoryLinkContext } from "./repository-source-links";

export type ProvisioningConditionStatus =
  "Complete" | "Failed" | "InProgress" | "Pending";

export interface ProvisioningCondition {
  conditionStatus: ProvisioningConditionStatus;
  message: string;
  type: string;
}

export type GatewayClusterType = "AWS VPN" | "IBM Public" | "IBM Public Kata";

export interface GatewayRecord {
  activeSandboxCount?: number;
  exposedServiceCount?: number;
  canDelete?: boolean;
  canEdit?: boolean;
  canManageServices?: boolean;
  clusterId: string;
  clusterType?: GatewayClusterType;
  consoleUrl?: string;
  createdAt?: string;
  createdBy?: string;
  /**
   * The PlatformServiceAccount that created the gateway. Present only for a
   * gateway that a platform service account created; it is the marker that
   * `createdBy` names an account rather than a person (PLAT-DATA-36).
   */
  createdByServiceAccountId?: string;
  externalDns?: string;
  gatewayVersion?: string;
  id: string;
  name: string;
  namespace: string;
  oidcAudience?: string;
  oidcClientId?: string;
  oidcIssuer?: string;
  phase?: string;
  provisioningConditions?: readonly ProvisioningCondition[];
  status?: string;
}

export interface GatewayPlacement {
  /**
   * Registration-owned capability labels of the managed cluster (for example
   * `network/vpn`). Absent when the cluster reports none.
   */
  capabilities?: readonly string[];
  id: string;
  name: string;
  status?: string;
}

export interface GatewayPlacementOptions {
  hasMore: boolean;
  items: readonly GatewayPlacement[];
}

export type GatewaySortDirection = "asc" | "desc";
export type GatewaySortField =
  | "activeSandboxes"
  | "cluster"
  | "created"
  | "endpoint"
  | "exposedServices"
  | "name"
  | "owner"
  | "status"
  | "version";

export interface GatewayListRequest {
  page: number;
  searchCreatedBy?: boolean;
  search: string;
  size: number;
  sortDirection: GatewaySortDirection;
  sortField: GatewaySortField;
  // onlyMine restricts the list to gateways the signed-in user owns. The server
  // applies it before pagination against the authoritative owner bindings
  // (WEB-UIEX-07); the console never filters an already-paginated page. Optional
  // so existing callers default to the full authorized list (off).
  onlyMine?: boolean;
}

export const gatewayListPageSizes = [10, 20, 50, 100] as const;

/**
 * Longest search text that the User access table and the Gateway service
 * accounts table accept and keep in the URL (WEB-GLIS-34, WEB-DATA-05). These
 * tables send the search once, as its own request parameter.
 */
export const gatewayCollectionSearchMaxLength = 128;

/**
 * Longest search text that the gateway list accepts and keeps in the URL
 * (WEB-GLIS-06, WEB-DATA-05). The gateway list repeats the escaped search in
 * one `ilike` clause for each searched field, so a longer limit lets a search
 * of escaped or multi-byte characters build a request URL of 2 KiB or more
 * (UIS-PERF-02 rule 1).
 */
export const gatewayListSearchMaxLength = 32;

export const defaultGatewayListRequest: Readonly<GatewayListRequest> =
  Object.freeze({
    page: 1,
    search: "",
    size: gatewayListPageSizes[1],
    // Default to newest-first ordering: creation time descending. The API
    // applies a stable identifier tiebreak before pagination (WEB-ARCH-02).
    sortDirection: "desc",
    sortField: "created",
    onlyMine: false,
  });

export interface GatewayPage<T> {
  items: readonly T[];
  page: number;
  size: number;
  total: number;
  // hasOtherOwnedGateways reports whether the caller's full authorized list
  // contains at least one gateway owned by someone else, so the UI can decide
  // whether to show the "Show only my gateways" switch (WEB-UIEX-07,
  // WEB-API-01). It reflects the authorized set only (SEC-RBAC-10). Optional so
  // existing page consumers default to hiding the switch.
  hasOtherOwnedGateways?: boolean;
}

export interface GatewayInvocationContext {
  correlationId: string;
  signal?: AbortSignal;
}

export interface GatewayProvisionInput {
  name: string;
  placement?: GatewayPlacementIntent;
  /** @deprecated Kept only for source compatibility with older adapters. */
  clusterId?: string;
}

export type GatewayProvider = "aws" | "ibm";

export const kataRuntimeSelector = "runtime/kata";

export const kindPlacementSelector = "provider/kind";

export interface GatewayPlacementIntent {
  selector: string[];
  excludedSelector?: string[];
}

export type GatewayPlacementUnavailableReason = "no-eligible-cluster";

export interface GatewayPlacementAvailabilityItem {
  available: boolean;
  reason?: GatewayPlacementUnavailableReason;
  selector: readonly string[];
}

export interface GatewayPlacementAvailability {
  placements: readonly GatewayPlacementAvailabilityItem[];
}

export type OpenShellGatewayServiceAccountRole =
  "openshell-admin" | "openshell-user";

export type OpenShellGatewayServiceAccountStatus =
  | "degraded"
  | "deleting"
  | "error"
  | "expired"
  | "provisioning"
  | "ready"
  | "revoked"
  | "revoking";

export interface OpenShellGatewayServiceAccountRecord {
  clientId: string;
  createdAt: string;
  createdByUserId: string;
  /**
   * The default-workspace membership state of an openshell-user account,
   * which HyperShell adds after the account is created (GTW-BOOT-04). Absent
   * when HyperShell does not track it: openshell-admin accounts, an account
   * created without the default workspace, an account on a gateway without
   * the bootstrap, or an account created before HyperShell tracked it.
   */
  defaultWorkspace?: GatewayAccessDefaultWorkspace;
  description?: string;
  expiresAt: string;
  gatewayId: string;
  id: string;
  lastError?: string;
  name: string;
  revokedAt?: string;
  role: OpenShellGatewayServiceAccountRole;
  status: OpenShellGatewayServiceAccountStatus;
  subject: string;
  updatedAt: string;
  workspaces: readonly string[];
}

export interface OpenShellGatewayServiceAccountConnection {
  accessTokenLifetimeSeconds: number;
  audience: string;
  clientId: string;
  gatewayEndpoint?: string;
  gatewayName: string;
  issuer: string;
  tokenEndpoint: string;
}

export interface OpenShellGatewayServiceAccountCredential extends OpenShellGatewayServiceAccountConnection {
  clientSecret: string;
}

export interface OpenShellGatewayServiceAccountExpirationPolicy {
  defaultSeconds: number;
  maximumSeconds: number;
  minimumSeconds: number;
}

export interface OpenShellGatewayServiceAccountCapabilities {
  allowedRoles: readonly OpenShellGatewayServiceAccountRole[];
  canCreate: boolean;
  canManageAll: boolean;
  expirationPolicy: OpenShellGatewayServiceAccountExpirationPolicy;
}

/**
 * Whether per-row workspace lists are real data. When unavailable, the rows
 * are still correct but HyperShell could not read workspace memberships from
 * OpenShell, so every row's workspace list is an empty placeholder.
 */
export type WorkspaceVisibility =
  { status: "available" } | { detail?: string; status: "unavailable" };

export interface OpenShellGatewayServiceAccountPage {
  capabilities: OpenShellGatewayServiceAccountCapabilities;
  items: readonly OpenShellGatewayServiceAccountRecord[];
  page: number;
  size: number;
  total: number;
  workspaceVisibility: WorkspaceVisibility;
}

export interface OpenShellGatewayServiceAccountDetail {
  connection: OpenShellGatewayServiceAccountConnection;
  serviceAccount: OpenShellGatewayServiceAccountRecord;
}

export interface OpenShellGatewayServiceAccountCreateResult {
  credential: OpenShellGatewayServiceAccountCredential;
  serviceAccount: OpenShellGatewayServiceAccountRecord;
}

export interface OpenShellGatewayServiceAccountCreateInput {
  description?: string;
  expiresAt: string;
  name: string;
  role: OpenShellGatewayServiceAccountRole;
  skipDefaultWorkspaceBootstrap?: boolean;
}

export interface OpenShellGatewayServiceAccountRoleUpdateInput {
  description?: string;
  role: OpenShellGatewayServiceAccountRole;
}

export type OpenShellGatewayServiceAccountSortField =
  "created_at" | "expires_at" | "name" | "role" | "status";

export interface OpenShellGatewayServiceAccountListRequest {
  order: GatewaySortDirection;
  page: number;
  search: string;
  size: number;
  sort: OpenShellGatewayServiceAccountSortField;
  status?: OpenShellGatewayServiceAccountStatus;
}

export const openShellGatewayServiceAccountPageSizes = [
  10, 20, 50, 100,
] as const;

export const defaultOpenShellGatewayServiceAccountListRequest: Readonly<OpenShellGatewayServiceAccountListRequest> =
  Object.freeze({
    order: "desc",
    page: 1,
    search: "",
    size: openShellGatewayServiceAccountPageSizes[1],
    sort: "created_at",
  });

export type GatewayAccessRole = "admin" | "owner" | "user";

/**
 * The state of a default-workspace membership, which HyperShell adds after a
 * user grant commits (GTW-ACC-19) or an openshell-user service account is
 * created (GTW-BOOT-04). `failed` carries the server's reason; HyperShell
 * retries it.
 */
export type GatewayAccessDefaultWorkspace =
  | { status: "pending" }
  | { status: "ready" }
  | { message?: string; reason?: string; status: "failed" };

export interface GatewayAccessGrantRecord {
  /**
   * Whether the caller may open the platform service account (an owner, a
   * platform admin, or the account itself). Present only on platform service
   * account rows (GTW-ACC-03).
   */
  canViewServiceAccount?: boolean;
  /** The platform service account's client ID; absent for people. */
  clientId?: string;
  /**
   * The default-workspace membership state of a `user` row. Absent when
   * HyperShell does not track it: owner and admin rows, a grant that skipped
   * the default workspace, or a gateway without the bootstrap (GTW-ACC-03).
   */
  defaultWorkspace?: GatewayAccessDefaultWorkspace;
  email?: string;
  grantedAt: string;
  name?: string;
  role: GatewayAccessRole;
  roleBindingId: string;
  /**
   * The PlatformServiceAccount ID. Present only when the grant belongs to a
   * platform service account; it is the service account marker (PLAT-PSA-09).
   */
  serviceAccountId?: string;
  userId: string;
  username: string;
  workspaces: readonly string[];
}

export interface GatewayAccessCapabilities {
  callerRole?: GatewayAccessRole;
  canManageAccess: boolean;
  canManageOwners: boolean;
}

export interface GatewayAccessPage {
  capabilities: GatewayAccessCapabilities;
  items: readonly GatewayAccessGrantRecord[];
  page: number;
  size: number;
  total: number;
  workspaceVisibility: WorkspaceVisibility;
  workspaces: readonly string[];
}

export interface GatewayDirectoryUser {
  email?: string;
  name?: string;
  subject?: string;
  username: string;
}

/**
 * A grant names exactly one subject: a person by directory identity, or a
 * platform service account by its ID (GTW-ACC-04, PLAT-PSA-09).
 */
export type GatewayAccessGrantInput = {
  skipDefaultWorkspaceBootstrap?: boolean;
  role: GatewayAccessRole;
} & (
  | { serviceAccountId?: never; subject?: string; username: string }
  | { serviceAccountId: string; subject?: never; username?: never }
);

/** The subject type filter of the access list (GTW-ACC-03). */
export type GatewayAccessSubjectType = "service_account" | "user";

export type GatewayPlatformServiceAccountStatus =
  "degraded" | "deleting" | "disabled" | "error" | "provisioning" | "ready";

/** Statuses for which the grant API accepts a platform service account. */
export const grantablePlatformServiceAccountStatuses: readonly GatewayPlatformServiceAccountStatus[] =
  Object.freeze(["ready", "degraded"]);

/** A platform service account the caller can see (PLAT-PSA-06). */
export interface GatewayGrantablePlatformServiceAccount {
  clientId: string;
  id: string;
  name: string;
  status: GatewayPlatformServiceAccountStatus;
  /** The OIDC subject of the account user; used for the workspace command. */
  subject?: string;
}

export interface GatewayGrantablePlatformServiceAccountPage {
  items: readonly GatewayGrantablePlatformServiceAccount[];
  total: number;
}

/** Page size of the platform service account finder (WEB-ACC-12). */
export const grantablePlatformServiceAccountPageSize = 20;

/** A platform service account found by its exact client ID (GTW-ACC-16). */
export interface GatewayAccessServiceAccountLookup {
  hasAccess: boolean;
  id: string;
  name: string;
  /** The account's current role on the gateway; set when `hasAccess`. */
  role?: GatewayAccessRole;
  status: GatewayPlatformServiceAccountStatus;
}

export type GatewayAccessSortField =
  "granted_at" | "name" | "role" | "username";

export interface GatewayAccessListRequest {
  order: GatewaySortDirection;
  page: number;
  role?: GatewayAccessRole;
  search: string;
  size: number;
  sort: GatewayAccessSortField;
  type?: GatewayAccessSubjectType;
  workspace?: string;
}

export const gatewayAccessPageSizes = [10, 20, 50, 100] as const;

export const defaultGatewayAccessListRequest: Readonly<GatewayAccessListRequest> =
  Object.freeze({
    order: "desc",
    page: 1,
    search: "",
    size: gatewayAccessPageSizes[1],
    sort: "granted_at",
  });

export type GatewayFailureKind =
  | "cancelled"
  | "conflict"
  | "denied"
  | "invalid"
  | "not-found"
  | "unavailable"
  | "unknown";

export type GatewayFailureCode =
  "role-not-allowed" | "service-account-name-exists";

export class GatewayOperationError extends Error {
  readonly code?: GatewayFailureCode;
  readonly detail?: string;
  readonly kind: GatewayFailureKind;
  readonly operationId?: string;

  constructor(
    kind: GatewayFailureKind,
    options: ErrorOptions & {
      code?: GatewayFailureCode;
      detail?: string;
      operationId?: string;
    } = {},
  ) {
    super(`Gateway operation failed: ${kind}`, options);
    this.name = "GatewayOperationError";
    this.code = options.code;
    this.detail = options.detail;
    this.kind = kind;
    this.operationId = options.operationId;
  }
}

/** Application-owned driven port for the HyperShell gateway control plane. */
export interface GatewayControlPlane {
  changeGatewayAccessRole(
    gatewayId: string,
    userId: string,
    role: GatewayAccessRole,
    context: GatewayInvocationContext,
  ): Promise<GatewayAccessGrantRecord>;
  createOpenShellGatewayServiceAccount(
    gatewayId: string,
    input: OpenShellGatewayServiceAccountCreateInput,
    context: GatewayInvocationContext,
  ): Promise<OpenShellGatewayServiceAccountCreateResult>;
  grantGatewayAccess(
    gatewayId: string,
    input: GatewayAccessGrantInput,
    context: GatewayInvocationContext,
  ): Promise<GatewayAccessGrantRecord>;
  listGatewayAccess(
    gatewayId: string,
    request: GatewayAccessListRequest,
    context: GatewayInvocationContext,
  ): Promise<GatewayAccessPage>;
  revokeGatewayAccess(
    gatewayId: string,
    userId: string,
    context: GatewayInvocationContext,
  ): Promise<void>;
  searchGatewayDirectory(
    gatewayId: string,
    search: string,
    context: GatewayInvocationContext,
  ): Promise<readonly GatewayDirectoryUser[]>;
  /** Lists the platform service accounts the caller can see (PLAT-PSA-06). */
  findGrantablePlatformServiceAccounts?(
    search: string,
    context: GatewayInvocationContext,
  ): Promise<GatewayGrantablePlatformServiceAccountPage>;
  /** Finds any platform service account by its exact client ID (GTW-ACC-16). */
  lookupGatewayAccessServiceAccount?(
    gatewayId: string,
    clientId: string,
    context: GatewayInvocationContext,
  ): Promise<GatewayAccessServiceAccountLookup>;
  /**
   * Reads the OIDC subject of a platform service account the caller may read
   * (PLAT-PSA-06), for the workspace command of an account row.
   */
  getPlatformServiceAccountSubject?(
    serviceAccountId: string,
    context: GatewayInvocationContext,
  ): Promise<string>;
  deleteOpenShellGatewayServiceAccount(
    gatewayId: string,
    serviceAccountId: string,
    context: GatewayInvocationContext,
  ): Promise<void>;
  findGatewayPlacements(
    search: string,
    context: GatewayInvocationContext,
  ): Promise<GatewayPlacementOptions>;
  getGatewayPlacementAvailability?(
    selectors: readonly (readonly string[])[],
    context: GatewayInvocationContext,
  ): Promise<GatewayPlacementAvailability>;
  getGatewayPlacement(
    clusterId: string,
    context: GatewayInvocationContext,
  ): Promise<GatewayPlacement>;
  getGatewayPlacements(
    clusterIds: readonly string[],
    context: GatewayInvocationContext,
  ): Promise<readonly GatewayPlacement[]>;
  getGateway(
    gatewayId: string,
    context: GatewayInvocationContext,
  ): Promise<GatewayRecord>;
  /** Reads the platform policies in effect on one gateway (PLAT-PGP-19). */
  getGatewayEffectivePolicies?(
    gatewayId: string,
    context: GatewayInvocationContext,
  ): Promise<GatewayEffectivePolicies>;
  /** Lists one page of a gateway's CI trusts, by name (WEB-CIT-02). */
  listCiTrusts?(
    gatewayId: string,
    request: CiTrustListRequest,
    context: GatewayInvocationContext,
  ): Promise<CiTrustPage>;
  /** Reads the CI trust options of a gateway (PLAT-CITR-27). */
  getCiTrustOptions?(
    gatewayId: string,
    context: GatewayInvocationContext,
  ): Promise<CiTrustOptions>;
  createCiTrust?(
    input: CiTrustCreateInput,
    context: GatewayInvocationContext,
  ): Promise<CiTrustRecord>;
  deleteCiTrust?(
    ciTrustId: string,
    context: GatewayInvocationContext,
  ): Promise<void>;
  /**
   * Reads the `Repository` fields of the source links of an imported resource
   * (WEB-UIEX-10), mapped to only those fields.
   */
  getRepositoryLinkContext?(
    repositoryId: string,
    context: GatewayInvocationContext,
  ): Promise<RepositoryLinkContext>;
  getOpenShellGatewayServiceAccount(
    gatewayId: string,
    serviceAccountId: string,
    context: GatewayInvocationContext,
  ): Promise<OpenShellGatewayServiceAccountDetail>;
  listGateways(
    request: GatewayListRequest,
    context: GatewayInvocationContext,
  ): Promise<GatewayPage<GatewayRecord>>;
  listOpenShellGatewayServiceAccounts(
    gatewayId: string,
    request: OpenShellGatewayServiceAccountListRequest,
    context: GatewayInvocationContext,
  ): Promise<OpenShellGatewayServiceAccountPage>;
  provisionGateway(
    input: GatewayProvisionInput,
    context: GatewayInvocationContext,
  ): Promise<GatewayRecord>;
  removeGateway(
    gatewayId: string,
    context: GatewayInvocationContext,
  ): Promise<void>;
  renameGateway(
    gatewayId: string,
    name: string,
    context: GatewayInvocationContext,
  ): Promise<GatewayRecord>;
  revokeOpenShellGatewayServiceAccount(
    gatewayId: string,
    serviceAccountId: string,
    context: GatewayInvocationContext,
  ): Promise<OpenShellGatewayServiceAccountRecord>;
  updateOpenShellGatewayServiceAccountRole(
    gatewayId: string,
    serviceAccountId: string,
    input: OpenShellGatewayServiceAccountRoleUpdateInput,
    context: GatewayInvocationContext,
  ): Promise<OpenShellGatewayServiceAccountRecord>;
}

/** Driving entry port used by the Gateway UI presentation adapters. */
export interface GatewayOperations {
  changeGatewayAccessRole(
    gatewayId: string,
    userId: string,
    role: GatewayAccessRole,
    signal?: AbortSignal,
  ): Promise<GatewayAccessGrantRecord>;
  createOpenShellGatewayServiceAccount(
    gatewayId: string,
    input: OpenShellGatewayServiceAccountCreateInput,
    signal?: AbortSignal,
  ): Promise<OpenShellGatewayServiceAccountCreateResult>;
  grantGatewayAccess(
    gatewayId: string,
    input: GatewayAccessGrantInput,
    signal?: AbortSignal,
  ): Promise<GatewayAccessGrantRecord>;
  listGatewayAccess(
    gatewayId: string,
    request: GatewayAccessListRequest,
    signal?: AbortSignal,
  ): Promise<GatewayAccessPage>;
  revokeGatewayAccess(
    gatewayId: string,
    userId: string,
    signal?: AbortSignal,
  ): Promise<void>;
  searchGatewayDirectory(
    gatewayId: string,
    search: string,
    signal?: AbortSignal,
  ): Promise<readonly GatewayDirectoryUser[]>;
  findGrantablePlatformServiceAccounts(
    search: string,
    signal?: AbortSignal,
  ): Promise<GatewayGrantablePlatformServiceAccountPage>;
  lookupGatewayAccessServiceAccount(
    gatewayId: string,
    clientId: string,
    signal?: AbortSignal,
  ): Promise<GatewayAccessServiceAccountLookup>;
  getPlatformServiceAccountSubject(
    serviceAccountId: string,
    signal?: AbortSignal,
  ): Promise<string>;
  deleteOpenShellGatewayServiceAccount(
    gatewayId: string,
    serviceAccountId: string,
    signal?: AbortSignal,
  ): Promise<void>;
  findGatewayPlacements(
    search: string,
    signal?: AbortSignal,
  ): Promise<GatewayPlacementOptions>;
  getGatewayPlacementAvailability?(
    selectors: readonly (readonly string[])[],
    signal?: AbortSignal,
  ): Promise<GatewayPlacementAvailability>;
  getGatewayPlacement(
    clusterId: string,
    signal?: AbortSignal,
  ): Promise<GatewayPlacement>;
  getGatewayPlacements(
    clusterIds: readonly string[],
    signal?: AbortSignal,
  ): Promise<readonly GatewayPlacement[]>;
  getGateway(gatewayId: string, signal?: AbortSignal): Promise<GatewayRecord>;
  getGatewayEffectivePolicies?(
    gatewayId: string,
    signal?: AbortSignal,
  ): Promise<GatewayEffectivePolicies>;
  listCiTrusts?(
    gatewayId: string,
    request: CiTrustListRequest,
    signal?: AbortSignal,
  ): Promise<CiTrustPage>;
  getCiTrustOptions?(
    gatewayId: string,
    signal?: AbortSignal,
  ): Promise<CiTrustOptions>;
  createCiTrust?(
    input: CiTrustCreateInput,
    signal?: AbortSignal,
  ): Promise<CiTrustRecord>;
  deleteCiTrust?(ciTrustId: string, signal?: AbortSignal): Promise<void>;
  getRepositoryLinkContext?(
    repositoryId: string,
    signal?: AbortSignal,
  ): Promise<RepositoryLinkContext>;
  getOpenShellGatewayServiceAccount(
    gatewayId: string,
    serviceAccountId: string,
    signal?: AbortSignal,
  ): Promise<OpenShellGatewayServiceAccountDetail>;
  listGateways(
    request: GatewayListRequest,
    signal?: AbortSignal,
  ): Promise<GatewayPage<GatewayRecord>>;
  listOpenShellGatewayServiceAccounts(
    gatewayId: string,
    request: OpenShellGatewayServiceAccountListRequest,
    signal?: AbortSignal,
  ): Promise<OpenShellGatewayServiceAccountPage>;
  provisionGateway(
    input: GatewayProvisionInput,
    signal?: AbortSignal,
  ): Promise<GatewayRecord>;
  removeGateway(gatewayId: string, signal?: AbortSignal): Promise<void>;
  renameGateway(
    gatewayId: string,
    name: string,
    signal?: AbortSignal,
  ): Promise<GatewayRecord>;
  revokeOpenShellGatewayServiceAccount(
    gatewayId: string,
    serviceAccountId: string,
    signal?: AbortSignal,
  ): Promise<OpenShellGatewayServiceAccountRecord>;
  updateOpenShellGatewayServiceAccountRole(
    gatewayId: string,
    serviceAccountId: string,
    input: OpenShellGatewayServiceAccountRoleUpdateInput,
    signal?: AbortSignal,
  ): Promise<OpenShellGatewayServiceAccountRecord>;
}

/** Application-owned port for nondeterministic workflow context. */
export interface GatewayWorkflowRuntime {
  createCorrelationId(): string;
  /**
   * Creates the W3C trace identifier (16-byte value as 32 lowercase hex
   * digits) that identifies one workflow invocation across the browser, the
   * BFF, and the API. A trace sink adopts this value as the span trace id, so
   * probe consumers can join a workflow to its trace.
   */
  createTraceId(): string;
  now(): string;
}
