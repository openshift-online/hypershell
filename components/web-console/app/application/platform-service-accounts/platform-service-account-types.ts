/*
 * Application-owned types and ports for the platform service accounts area
 * (WEB-PSA-22). React, TanStack Query, routing, the generated SDK, and the BFF
 * stay outside these types.
 */

import type { RepositoryLinkContext } from "@openshift-online/hypershell-gateway-management-ui";

export const platformServiceAccountStatuses = [
  "provisioning",
  "ready",
  "degraded",
  "disabled",
  "deleting",
  "error",
] as const;

export type PlatformServiceAccountStatus =
  (typeof platformServiceAccountStatuses)[number];

/** Status values the collection filter offers; `error` is excluded (WEB-PSA-05). */
export const platformServiceAccountFilterStatuses = [
  "ready",
  "provisioning",
  "degraded",
  "disabled",
  "deleting",
] as const;

export type PlatformServiceAccountFilterStatus =
  (typeof platformServiceAccountFilterStatuses)[number];

export const platformServiceAccountSortFields = [
  "name",
  "status",
  "created_at",
] as const;

export type PlatformServiceAccountSortField =
  (typeof platformServiceAccountSortFields)[number];

export type PlatformServiceAccountSortOrder = "asc" | "desc";

export const platformServiceAccountPageSizes = [10, 20, 50, 100] as const;

export type PlatformServiceAccountPageSize =
  (typeof platformServiceAccountPageSizes)[number];

/** The owner maximum of PLAT-PSA-05. */
export const platformServiceAccountOwnerLimit = 20;

/** Page size of the sole-owner and delete-check gateway reads (WEB-PSA-15/20). */
export const platformServiceAccountGatewayCheckPageSize = 20;

/**
 * Longest search text the console sends: the collection search and the owner
 * directory search (WEB-PSA-05, WEB-PSA-19). It equals the account name
 * maximum, so a whole name can be searched. Percent-encoding uses at most 9
 * bytes per UTF-16 code unit, so a search adds at most 1152 bytes and every
 * request URL stays shorter than 2 KiB (UIS-PERF-02 rule 1).
 */
export const platformServiceAccountSearchMaxLength = 128;

/** The cost center maximum length of PLAT-PSA. */
export const platformServiceAccountCostCenterMaxLength = 64;

/** The cost center format of PLAT-PSA: 1 to 64 letters, digits, `.`, `_`, `-`. */
export const platformServiceAccountCostCenterPattern =
  /^[A-Za-z0-9._-]{1,64}$/u;

/**
 * Characters that can never appear in a cost center (PLAT-PSA). The pattern is
 * global, for `String.replace`; do not use it with `test`, which keeps state.
 */
export const platformServiceAccountCostCenterInvalidCharacters =
  /[^A-Za-z0-9._-]/gu;

/** True when the text is a cost center in the PLAT-PSA format. */
export function isPlatformServiceAccountCostCenter(value: string): boolean {
  return platformServiceAccountCostCenterPattern.test(value);
}

/**
 * Bounds a search text to the console maximum (UIS-PERF-02 rule 1). Applied
 * by the inputs and the API adapters. The URL parser does not shorten an
 * over-long value; it falls back to the default (WEB-DATA-05).
 */
export function boundPlatformServiceAccountSearch(value: string): string {
  return value.slice(0, platformServiceAccountSearchMaxLength);
}

export interface PlatformServiceAccountListRequest {
  costCenter: string;
  order: PlatformServiceAccountSortOrder;
  page: number;
  search: string;
  size: PlatformServiceAccountPageSize;
  sort: PlatformServiceAccountSortField;
  status?: PlatformServiceAccountFilterStatus;
}

export const defaultPlatformServiceAccountListRequest: Readonly<PlatformServiceAccountListRequest> =
  Object.freeze({
    costCenter: "",
    order: "desc",
    page: 1,
    search: "",
    size: 20,
    sort: "created_at",
  });

export interface PlatformServiceAccountOwner {
  /** When the person became an owner (ISO 8601). */
  createdAt: string;
  email?: string;
  /** Display name; absent when the user record has none. */
  name?: string;
  userId: string;
  username: string;
}

/**
 * One subject matcher entry: the API key and its text, boolean, or list of
 * names (`events`) value. The API may return keys that the console does not
 * know; they are kept so the view can show every part of the matcher. The
 * shared subject presentation of the gateway management package orders the
 * keys (PLAT-DATA-25, WEB-PSA-25).
 */
export interface PlatformServiceAccountFederatedSubjectEntry {
  key: string;
  value: boolean | string | readonly string[];
}

/**
 * A federated credential of a repository-managed account (WEB-PSA-25). The
 * console only reads it; no input type carries it (PLAT-PSA-24).
 */
export interface PlatformServiceAccountFederatedCredential {
  name: string;
  provider: string;
  /** The keys that `subject` sets, in API order. */
  subject: readonly PlatformServiceAccountFederatedSubjectEntry[];
}

export interface PlatformServiceAccount {
  clientId: string;
  costCenter?: string;
  createdAt: string;
  createdByUserId: string;
  description?: string;
  /** Set while disabled or while a disable is pending (WEB-PSA-07). */
  disabledAt?: string;
  /** Read-only; empty for a REST-created account (WEB-PSA-25). */
  federatedCredentials: readonly PlatformServiceAccountFederatedCredential[];
  id: string;
  name: string;
  /** Present on list items and on the single-account response. */
  owners: readonly PlatformServiceAccountOwner[];
  /** Set when a registered repository declared the account (WEB-PSA-25). */
  repositoryId?: string;
  /** Web URL of the declaring repository; absent when unknown. */
  repositoryUrl?: string;
  secretGeneratedAt?: string;
  /**
   * The commit that the import read the account from; absent when unknown
   * (PLAT-DATA-11).
   */
  sourceCommitSha?: string;
  /**
   * The repository-relative path of the file that declares the account;
   * absent when no file of the repository declares it (PLAT-DATA-11).
   */
  sourcePath?: string;
  /** Raw API status; an unknown value is kept so the view can show Unknown. */
  status: string;
  subject: string;
  updatedAt: string;
}

/**
 * True when a repository declared the account (WEB-PSA-25). The console
 * decides this from `repository_id` only.
 */
export function isRepositoryManagedPlatformServiceAccount(
  account: Pick<PlatformServiceAccount, "repositoryId">,
): boolean {
  return account.repositoryId !== undefined;
}

export interface PlatformServiceAccountConnection {
  accessTokenLifetimeSeconds?: number;
  clientId?: string;
  issuer?: string;
  managementScope?: string;
  tokenEndpoint?: string;
}

export interface PlatformServiceAccountDetail extends PlatformServiceAccount {
  connection: PlatformServiceAccountConnection;
}

export interface PlatformServiceAccountPage {
  items: readonly PlatformServiceAccount[];
  page: number;
  size: number;
  total: number;
}

/**
 * The one-time credential (WEB-PSA-11). It is returned to the workflow that
 * asked for it and held only in the secret dialog's local component state.
 */
export interface PlatformServiceAccountCredential {
  accessTokenLifetimeSeconds?: number;
  clientId: string;
  clientSecret: string;
  issuer?: string;
  managementScope?: string;
  tokenEndpoint?: string;
}

export interface PlatformServiceAccountSecretResult {
  account: PlatformServiceAccount;
  credential: PlatformServiceAccountCredential;
}

export interface PlatformServiceAccountCreateInput {
  costCenter?: string;
  description?: string;
  name: string;
}

/** Only changed fields are present; an empty string clears the value. */
export interface PlatformServiceAccountUpdateInput {
  costCenter?: string;
  description?: string;
  name?: string;
}

/** `applied` maps `200`; `accepted` maps `202 Accepted` (WEB-PSA-14/15). */
export type PlatformServiceAccountChangeOutcome = "accepted" | "applied";

export interface PlatformServiceAccountStateChangeResult {
  account: PlatformServiceAccount;
  outcome: PlatformServiceAccountChangeOutcome;
}

export type PlatformServiceAccountDeleteOutcome = "accepted" | "deleted";

export type PlatformServiceAccountGatewayRole = "admin" | "owner" | "user";

export interface PlatformServiceAccountGateway {
  id: string;
  name: string;
  role: PlatformServiceAccountGatewayRole;
  soleOwner: boolean;
}

export interface PlatformServiceAccountGatewayListRequest {
  page: number;
  size: number;
  soleOwner?: boolean;
}

export interface PlatformServiceAccountGatewayPage {
  /** Gateways that match and that the caller cannot access (PLAT-PSA-19). */
  hiddenCount: number;
  items: readonly PlatformServiceAccountGateway[];
  page: number;
  size: number;
  /** Visible gateways that match. */
  total: number;
}

export interface PlatformServiceAccountDirectoryUser {
  email?: string;
  name?: string;
  username: string;
}

export type PlatformServiceAccountAddOwnerOutcome = "added" | "already-owner";

export interface PlatformServiceAccountAddOwnerResult {
  outcome: PlatformServiceAccountAddOwnerOutcome;
  owner: PlatformServiceAccountOwner;
}

export type PlatformServiceAccountFailureKind =
  | "cancelled"
  | "conflicted"
  | "denied"
  | "invalid"
  | "not-found"
  | "unavailable"
  | "unknown";

/** The `409 service_account_sole_gateway_owner` body (PLAT-PSA-13). */
export interface PlatformServiceAccountSoleOwnerRefusal {
  gatewayIds: readonly string[];
  hiddenCount: number;
}

/**
 * A typed operation failure. `code` is the API error code (for example
 * `service_account_name_exists`); `reason` is the API message for `400`.
 * `noResponse` is true when the request failed before any response arrived
 * (network failure or timeout), so the outcome is unknown.
 */
export class PlatformServiceAccountOperationError extends Error {
  readonly code?: string;
  readonly kind: PlatformServiceAccountFailureKind;
  readonly noResponse: boolean;
  readonly operationId?: string;
  readonly reason?: string;
  readonly soleOwnerRefusal?: PlatformServiceAccountSoleOwnerRefusal;
  readonly statusCode?: number;

  constructor(
    kind: PlatformServiceAccountFailureKind,
    options: {
      cause?: unknown;
      code?: string;
      noResponse?: boolean;
      operationId?: string;
      reason?: string;
      soleOwnerRefusal?: PlatformServiceAccountSoleOwnerRefusal;
      statusCode?: number;
    } = {},
  ) {
    super(`Platform service account operation failed: ${kind}`, {
      cause: options.cause,
    });
    this.name = "PlatformServiceAccountOperationError";
    this.kind = kind;
    this.noResponse = options.noResponse ?? false;
    if (options.code !== undefined) {
      this.code = options.code;
    }
    if (options.operationId !== undefined) {
      this.operationId = options.operationId;
    }
    if (options.reason !== undefined) {
      this.reason = options.reason;
    }
    if (options.soleOwnerRefusal !== undefined) {
      this.soleOwnerRefusal = options.soleOwnerRefusal;
    }
    if (options.statusCode !== undefined) {
      this.statusCode = options.statusCode;
    }
  }
}

export interface PlatformServiceAccountInvocationContext {
  correlationId: string;
  signal?: AbortSignal;
}

/** Driven port implemented by the host API adapter. */
export interface PlatformServiceAccountControlPlane {
  addOwner(
    accountId: string,
    username: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountAddOwnerResult>;
  createAccount(
    input: PlatformServiceAccountCreateInput,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountSecretResult>;
  deleteAccount(
    accountId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountDeleteOutcome>;
  disableAccount(
    accountId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountStateChangeResult>;
  enableAccount(
    accountId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountStateChangeResult>;
  getAccount(
    accountId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountDetail>;
  /** Reads the link fields of the declaring `Repository` (WEB-PSA-25). */
  getRepositoryLinkContext(
    repositoryId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<RepositoryLinkContext>;
  listAccounts(
    request: PlatformServiceAccountListRequest,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountPage>;
  listGateways(
    accountId: string,
    request: PlatformServiceAccountGatewayListRequest,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountGatewayPage>;
  listOwners(
    accountId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<readonly PlatformServiceAccountOwner[]>;
  regenerateSecret(
    accountId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccountSecretResult>;
  removeOwner(
    accountId: string,
    userId: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<void>;
  searchOwnerDirectory(
    accountId: string,
    search: string,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<readonly PlatformServiceAccountDirectoryUser[]>;
  updateAccount(
    accountId: string,
    input: PlatformServiceAccountUpdateInput,
    context: PlatformServiceAccountInvocationContext,
  ): Promise<PlatformServiceAccount>;
}

export interface PlatformServiceAccountRuntime {
  createCorrelationId(): string;
  createTraceId(): string;
  now(): string;
}

/** Driving port used by the feature (WEB-PSA-22). */
export interface PlatformServiceAccountOperations {
  addPlatformServiceAccountOwner(
    accountId: string,
    username: string,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountAddOwnerResult>;
  createPlatformServiceAccount(
    input: PlatformServiceAccountCreateInput,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountSecretResult>;
  deletePlatformServiceAccount(
    accountId: string,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountDeleteOutcome>;
  disablePlatformServiceAccount(
    accountId: string,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountStateChangeResult>;
  enablePlatformServiceAccount(
    accountId: string,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountStateChangeResult>;
  getPlatformServiceAccount(
    accountId: string,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountDetail>;
  /**
   * Reads the link fields of the `Repository` that declares an account, for
   * its source file links (WEB-PSA-25).
   */
  getPlatformServiceAccountRepositoryLinkContext(
    repositoryId: string,
    signal?: AbortSignal,
  ): Promise<RepositoryLinkContext>;
  listPlatformServiceAccountGateways(
    accountId: string,
    request: PlatformServiceAccountGatewayListRequest,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountGatewayPage>;
  listPlatformServiceAccountOwners(
    accountId: string,
    signal?: AbortSignal,
  ): Promise<readonly PlatformServiceAccountOwner[]>;
  listPlatformServiceAccounts(
    request: PlatformServiceAccountListRequest,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountPage>;
  regeneratePlatformServiceAccountSecret(
    accountId: string,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccountSecretResult>;
  removePlatformServiceAccountOwner(
    accountId: string,
    userId: string,
    signal?: AbortSignal,
  ): Promise<void>;
  searchPlatformServiceAccountOwnerDirectory(
    accountId: string,
    search: string,
    signal?: AbortSignal,
  ): Promise<readonly PlatformServiceAccountDirectoryUser[]>;
  updatePlatformServiceAccount(
    accountId: string,
    input: PlatformServiceAccountUpdateInput,
    signal?: AbortSignal,
  ): Promise<PlatformServiceAccount>;
}
